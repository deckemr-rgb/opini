package external

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/accounts"
	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/browserslot"
)

// AccountPool pool akun generik (dipenuhi *accounts.Store).
type AccountPool interface {
	Lease(ctx context.Context, platform string, ttl time.Duration) (*accounts.Lease, error)
	Release(ctx context.Context, l *accounts.Lease, o accounts.Outcome) error
	NextAvailable(ctx context.Context, platform string) (time.Time, bool, error)
}

var _ AccountPool = (*accounts.Store)(nil)

// pauseState jeda kanal setelah exit 12 (platform berubah), dibagi antar salinan WithPool.
type pauseState struct {
	mu     sync.Mutex
	until  time.Time
	reason string
}

// Collector worker eksternal sebagai collect.Collector.
type Collector struct {
	spec    Spec
	pool    AccountPool
	log     *slog.Logger
	pause   *pauseState
	pauseDB *pgxpool.Pool
	browser *TikTokBrowser
}

var _ collect.Collector = (*Collector)(nil)

// New membuat collector dari spec. pool boleh nil bila spec tidak butuh akun (atau diisi kemudian lewat WithPool).
func New(spec Spec, pool AccountPool, log *slog.Logger) (*Collector, error) {
	if err := spec.Validate(); err != nil {
		return nil, err
	}
	if log == nil {
		log = slog.Default()
	}
	return &Collector{spec: spec, pool: pool, log: log.With("collector", spec.Name), pause: &pauseState{}}, nil
}

// WithPool salinan collector dengan pool akun & logger (status jeda kanal tetap dibagi). pool nil = pool lama
// dipertahankan; log nil = logger lama.
func (c *Collector) WithPool(pool AccountPool, log *slog.Logger) *Collector {
	cp := *c
	if pool != nil {
		cp.pool = pool
	}
	if log != nil {
		cp.log = log.With("collector", c.spec.Name)
	}
	return &cp
}

// WithPauseDB shares channel pauses between worker processes using the same database.
func (c *Collector) WithPauseDB(db *pgxpool.Pool) *Collector {
	cp := *c
	cp.pauseDB = db
	return &cp
}

func (c *Collector) WithTikTokBrowser(browser *TikTokBrowser) *Collector {
	cp := *c
	cp.browser = browser
	return &cp
}

func (c *Collector) activePause(ctx context.Context) (time.Time, string, error) {
	if c.pauseDB == nil {
		until, reason, _ := c.Paused()
		return until, reason, nil
	}
	var until time.Time
	err := c.pauseDB.QueryRow(ctx, `SELECT paused_until FROM channel_pauses
        WHERE platform=$1 AND paused_until > now()`, c.Platform()).Scan(&until)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, "", nil
	}
	return until, "platform berubah (exit 12)", err
}

// NeedsPool collector butuh pool akun tetapi belum punya.
func (c *Collector) NeedsPool() bool { return c.spec.NeedsAccount && c.pool == nil }

// Spec salinan konfigurasi.
func (c *Collector) Spec() Spec { return c.spec }

func (c *Collector) Platform() string           { return c.spec.Platform }
func (c *Collector) Name() string               { return c.spec.Name }
func (c *Collector) Capabilities() collect.Caps { return c.spec.Caps() }

// Paused apakah kanal sedang dijeda (exit 12) dan alasannya.
func (c *Collector) Paused() (time.Time, string, bool) {
	c.pause.mu.Lock()
	defer c.pause.mu.Unlock()
	if time.Now().Before(c.pause.until) {
		return c.pause.until, c.pause.reason, true
	}
	return time.Time{}, "", false
}

func (c *Collector) setPause(d time.Duration, reason string) {
	c.pause.mu.Lock()
	defer c.pause.mu.Unlock()
	c.pause.until = time.Now().Add(d)
	c.pause.reason = reason
}

// RateLimitError rate limit dengan perkiraan jeda (dibaca jobs lewat RetryAfter()).
type RateLimitError struct {
	Wait time.Duration
	Msg  string
}

func (e *RateLimitError) Error() string             { return e.Msg }
func (e *RateLimitError) RetryAfter() time.Duration { return e.Wait }

// Pesan langkah aktivasi.
func msgNoAccount(platform string) string {
	return fmt.Sprintf("Kanal %s belum aktif: tambahkan akun di terminal — opini account add --platform %s --label <nama> (cookie/sesi dibaca dari stdin atau --file)", platform, platform)
}

// Collect menjalankan worker; exit 11 → akun ditandai checkpoint lalu run pindah ke akun lain (melanjutkan dari
// checkpoint terakhir), maksimal MaxAccountSwitch kali.
func (c *Collector) Collect(ctx context.Context, req collect.Request, out chan<- collect.RawItem) (string, error) {
	until, reason, err := c.activePause(ctx)
	if err != nil {
		return req.Cursor, &collect.Error{Kind: collect.ErrRetry, Err: fmt.Errorf("baca jeda kanal: %w", err)}
	}
	if !until.IsZero() {
		return req.Cursor, &collect.Error{Kind: collect.ErrPlatformChanged,
			Err: fmt.Errorf("kanal %s dijeda sampai %s: %s", c.spec.Platform, until.Format("15:04"), reason)}
	}
	if c.spec.Platform == collect.TikTok {
		release, err := browserslot.Acquire(ctx)
		if err != nil {
			return req.Cursor, err
		}
		defer release()
	}
	cursor := req.Cursor
	switches := c.spec.MaxAccountSwitch
	if switches <= 0 {
		switches = DefaultAccountSwitch
	}
	for attempt := 0; ; attempt++ {
		var lease *accounts.Lease
		if c.spec.NeedsAccount {
			l, err := c.lease(ctx)
			if err != nil {
				return cursor, err
			}
			lease = l
		}
		res := c.runOnce(ctx, req, cursor, lease, out)
		if lease != nil {
			clear(lease.Secret)
		}
		if res.cursor != "" {
			cursor = res.cursor
		}
		outcome, err := c.classify(ctx, res)
		if lease != nil {
			rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			if rerr := c.pool.Release(rctx, lease, outcome); rerr != nil {
				c.log.Warn("lepas akun gagal", "akun", lease.ID, "err", rerr)
			}
			cancel()
		}
		if res.exitCode == collect.ExitBanned && lease != nil && attempt < switches && ctx.Err() == nil {
			c.log.Warn("akun diblokir/checkpoint, pindah akun", "run", req.RunID, "akun", lease.ID, "percobaan", attempt+1)
			continue
		}
		return cursor, err
	}
}

// lease meminjam akun; membedakan "belum ada akun" (permanen + langkah aktivasi) dari "semua jeda" (rate limit).
func (c *Collector) lease(ctx context.Context) (*accounts.Lease, error) {
	if c.pool == nil {
		return nil, &collect.Error{Kind: collect.ErrPermanent, Err: errors.New(msgNoAccount(c.spec.Platform))}
	}
	ttl := or(c.spec.Timeout, DefaultTimeout) + or(c.spec.WaitDelay, DefaultWaitDelay) + time.Minute
	l, err := c.pool.Lease(ctx, c.spec.Platform, ttl)
	if err == nil {
		return l, nil
	}
	if !errors.Is(err, accounts.ErrNoAccount) {
		return nil, &collect.Error{Kind: collect.ErrRetry, Err: err}
	}
	at, ok, aerr := c.pool.NextAvailable(ctx, c.spec.Platform)
	if aerr != nil {
		return nil, &collect.Error{Kind: collect.ErrRetry, Err: aerr}
	}
	if !ok {
		return nil, &collect.Error{Kind: collect.ErrPermanent, Err: errors.New(msgNoAccount(c.spec.Platform))}
	}
	wait := max(time.Until(at), 5*time.Second)
	return nil, &collect.Error{Kind: collect.ErrRateLimit, Err: &RateLimitError{Wait: wait,
		Msg: fmt.Sprintf("semua akun %s sedang jeda/dipakai; tersedia lagi ±%s", c.spec.Platform, wait.Round(time.Second))}}
}

// classify memetakan hasil proses ke galat collect + hasil akun.
func (c *Collector) classify(ctx context.Context, r result) (accounts.Outcome, error) {
	reason := r.reason()
	wrap := func(kind collect.ErrKind, format string, args ...any) error {
		return &collect.Error{Kind: kind, Err: fmt.Errorf(format, args...)}
	}
	if r.canceled && ctx.Err() != nil {
		return accounts.Outcome{}, ctx.Err()
	}
	if r.err != nil {
		return accounts.Outcome{}, wrap(collect.ErrRetry, "worker %s: %w", c.spec.Name, r.err)
	}
	switch r.exitCode {
	case collect.ExitOK:
		o := accounts.Outcome{Status: accounts.StatusAktif}
		if rest := time.Duration(c.spec.AccountRest); rest > 0 {
			o = accounts.Outcome{Status: accounts.StatusCooldown, Until: time.Now().Add(rest)}
		}
		if !r.done {
			return o, wrap(collect.ErrRetry, "worker %s keluar 0 tanpa baris done%s", c.spec.Name, reason)
		}
		return o, nil
	case collect.ExitRateLimited:
		cd := or(c.spec.AccountCooldown, DefaultAccountCooldown)
		o := accounts.Outcome{Status: accounts.StatusCooldown, Until: time.Now().Add(cd)}
		wait := 90 * time.Second
		if c.spec.Platform == collect.TikTok {
			return o, &collect.Error{Kind: collect.ErrRateLimit, Err: &RateLimitError{Wait: cd,
				Msg: fmt.Sprintf("worker %s: kanal dapat dicoba lagi setelah %s%s", c.spec.Name, o.Until.Format("15:04:05 MST"), reason)}}
		}
		if !c.spec.NeedsAccount {
			wait = cd
		}
		return o, &collect.Error{Kind: collect.ErrRateLimit, Err: &RateLimitError{Wait: wait,
			Msg: fmt.Sprintf("worker %s: rate limit (exit 10)%s", c.spec.Name, reason)}}
	case collect.ExitBanned:
		return accounts.Outcome{Status: accounts.StatusCheckpoint},
			wrap(collect.ErrBanned, "worker %s: akun diblokir/checkpoint (exit 11)%s", c.spec.Name, reason)
	case collect.ExitPlatform:
		p := or(c.spec.PlatformPause, DefaultPlatformPause)
		if c.pauseDB == nil {
			c.setPause(p, "platform berubah (exit 12)"+reason)
		} else {
			saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_, err := c.pauseDB.Exec(saveCtx, `INSERT INTO channel_pauses(platform, paused_until)
                VALUES ($1, now() + $2::bigint * interval '1 microsecond')
                ON CONFLICT (platform) DO UPDATE SET paused_until=GREATEST(channel_pauses.paused_until, EXCLUDED.paused_until)`, c.Platform(), p.Microseconds())
			if err != nil {
				return accounts.Outcome{}, wrap(collect.ErrRetry, "simpan jeda kanal %s: %w", c.Platform(), err)
			}
		}
		c.log.Error("ALARM: platform berubah, kanal dijeda", "platform", c.spec.Platform, "jeda", p, "alasan", strings.TrimPrefix(reason, ": "))
		return accounts.Outcome{}, wrap(collect.ErrPlatformChanged, "worker %s: platform berubah (exit 12), kanal dijeda %s%s",
			c.spec.Name, p, reason)
	case collect.ExitEmpty:
		// An empty payload is not evidence of an invalid account or a rate limit.
		return accounts.Outcome{}, wrap(collect.ErrEmptyResponse, "worker %s: respons sumber kosong%s", c.spec.Name, reason)
	case collect.ExitBadInput:
		return accounts.Outcome{}, wrap(collect.ErrPermanent, "worker %s: input tidak valid (exit 13)%s", c.spec.Name, reason)
	}
	if r.killed != "" {
		return accounts.Outcome{}, wrap(collect.ErrRetry, "worker %s dihentikan: %s%s", c.spec.Name, r.killed, reason)
	}
	return accounts.Outcome{}, wrap(collect.ErrRetry, "worker %s keluar dengan kode %d%s", c.spec.Name, r.exitCode, reason)
}

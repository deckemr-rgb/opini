// Package telegram: collector Telegram (gotd, MTProto) untuk daftar kanal publik yang dikurasi (PROMPT M1,
// ADR-009). Sesi akun dibuat pengguna sendiri lewat `opini account add --platform telegram` (OTP diketik
// pengguna) dan disimpan terenkripsi di accounts.secret_enc. Collector hanya membaca: messages.search per
// kanal — tidak pernah bergabung ke kanal atau mengirim pesan.
package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/gotd/td/tg"

	"github.com/opini-riset/opini/internal/accounts"
	"github.com/opini-riset/opini/internal/collect"
)

// Name nilai kolom collection_runs.collector.
const Name = "telegram"

const (
	pageSize   = 50  // batas messages.search per halaman
	minPerChan = 10  // jatah minimal per kanal
	maxLimit   = 500 // batas item per run
)

// Store akses akun & kanal (dipenuhi *accounts.Store).
type Store interface {
	Acquire(ctx context.Context, platform string) (*accounts.Lease, error)
	Channels(ctx context.Context, onlyActive bool) ([]accounts.Channel, error)
	SaveResolved(ctx context.Context, username string, accountID, channelID, accessHash int64, title string) error
	SetChannelError(ctx context.Context, username, msg string) error
	UpdateSecret(ctx context.Context, id int64, secret []byte) error
	SetStatus(ctx context.Context, id int64, status string, until *time.Time) error
}

// peer kanal ter-resolve.
type peer struct {
	ID, AccessHash int64
	Title          string
}

// api operasi Telegram yang dipakai collector (dipenuhi klien gotd; test memakai versi palsu).
type api interface {
	Resolve(ctx context.Context, username string) (peer, error)
	Search(ctx context.Context, p peer, q string, minDate, maxDate, offsetID, limit int) ([]*tg.Message, error)
}

// runner membuka koneksi Telegram dengan sesi st lalu memanggil fn.
type runner func(ctx context.Context, sec accounts.TelegramSecret, st *memStorage, fn func(context.Context, api) error) error

// Collector implementasi collect.Collector untuk Telegram.
type Collector struct {
	store Store
	log   *slog.Logger
	run   runner
}

// New membuat collector Telegram. log nil = slog.Default().
func New(store Store, log *slog.Logger) *Collector {
	if log == nil {
		log = slog.Default()
	}
	return &Collector{store: store, log: log, run: gotdRun}
}

// sem membatasi satu sesi Telegram aktif per proses (mengurangi FLOOD_WAIT & koneksi ganda per auth key).
var sem = make(chan struct{}, 1)

func (c *Collector) Platform() string { return collect.Telegram }
func (c *Collector) Name() string     { return Name }
func (c *Collector) Capabilities() collect.Caps {
	return collect.Caps{DateFilter: true, SortModes: []string{"latest"}, MaxPerQuery: maxLimit}
}

// errUnauthorized sesi tidak lagi sah (dicabut/kedaluwarsa).
var errUnauthorized = errors.New("sesi telegram tidak sah — login ulang: opini account add --platform telegram --label <nama>")

// Collect mencari pesan berisi kata kunci di setiap kanal kurasi aktif dalam rentang since/until.
func (c *Collector) Collect(ctx context.Context, req collect.Request, out chan<- collect.RawItem) (string, error) {
	q := strings.TrimSpace(req.Query)
	if v := strings.TrimSpace(req.Variant); v != "" {
		q = v
	}
	if q == "" {
		return "", &collect.Error{Kind: collect.ErrPermanent, Err: errors.New("telegram: query kosong")}
	}
	if c.store == nil {
		return "", &collect.Error{Kind: collect.ErrPermanent, Err: errors.New("telegram: store akun nil")}
	}
	select {
	case sem <- struct{}{}:
		defer func() { <-sem }()
	case <-ctx.Done():
		return "", ctx.Err()
	}

	chans, err := c.store.Channels(ctx, true)
	if err != nil {
		return "", &collect.Error{Kind: collect.ErrRetry, Err: err}
	}
	if len(chans) == 0 {
		return "", &collect.Error{Kind: collect.ErrPermanent, Err: fmt.Errorf("%s", accounts.MsgTelegramNoChannels)} // pesan langkah aktivasi untuk pengguna
	}
	lease, err := c.store.Acquire(ctx, collect.Telegram)
	if errors.Is(err, accounts.ErrNoAccount) {
		return "", &collect.Error{Kind: collect.ErrPermanent, Err: fmt.Errorf("%s", accounts.MsgTelegramNoAccount)} // pesan langkah aktivasi untuk pengguna
	}
	if err != nil {
		return "", &collect.Error{Kind: collect.ErrRetry, Err: err}
	}
	sec, err := accounts.UnmarshalTelegram(lease.Secret)
	clear(lease.Secret)
	if err != nil {
		c.markStatus(ctx, lease.ID, accounts.StatusCheckpoint, nil)
		return "", &collect.Error{Kind: collect.ErrPermanent, Err: fmt.Errorf("akun telegram %d: %w", lease.ID, err)}
	}
	if len(sec.Session) == 0 {
		c.markStatus(ctx, lease.ID, accounts.StatusCheckpoint, nil)
		return "", &collect.Error{Kind: collect.ErrBanned, Err: errUnauthorized}
	}

	limit := req.Limit
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, maxLimit)
	st := newMemStorage(sec.Session)
	runErr := c.run(ctx, sec, st, func(ctx context.Context, a api) error {
		return c.collectAll(ctx, a, lease.ID, chans, q, req.Since, req.Until, limit, out)
	})
	// sesi gotd bisa diperbarui (mis. migrasi DC/salt): simpan kembali terenkripsi.
	if data, changed := st.snapshot(); changed && len(data) > 0 {
		sec.Session = data
		if b, err := accounts.MarshalTelegram(sec); err == nil {
			wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			if err := c.store.UpdateSecret(wctx, lease.ID, b); err != nil {
				c.log.Warn("telegram: simpan sesi diperbarui gagal", "akun", lease.ID, "err", err)
			}
			cancel()
			clear(b)
		}
	}
	clear(sec.Session)
	if runErr == nil {
		return "", nil
	}
	return "", c.classify(ctx, lease.ID, runErr)
}

// classify memetakan galat Telegram ke collect.Error dan memperbarui status akun bila perlu.
func (c *Collector) classify(ctx context.Context, accID int64, err error) error {
	if ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
		return err
	}
	var fe *FloodError
	if errors.As(err, &fe) {
		until := time.Now().Add(fe.Wait)
		c.markStatus(ctx, accID, accounts.StatusCooldown, &until)
		return &collect.Error{Kind: collect.ErrRateLimit, Err: fmt.Errorf("telegram FLOOD_WAIT %s: %w", fe.Wait, err)}
	}
	if errors.Is(err, errUnauthorized) || isAuthError(err) {
		status := accounts.StatusCheckpoint
		if isBanError(err) {
			status = accounts.StatusBanned
		}
		c.markStatus(ctx, accID, status, nil)
		return &collect.Error{Kind: collect.ErrBanned, Err: fmt.Errorf("%w (%v)", errUnauthorized, err)}
	}
	return &collect.Error{Kind: collect.ErrRetry, Err: fmt.Errorf("telegram: %w", err)}
}

func (c *Collector) markStatus(ctx context.Context, id int64, status string, until *time.Time) {
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := c.store.SetStatus(wctx, id, status, until); err != nil {
		c.log.Warn("telegram: ubah status akun gagal", "akun", id, "status", status, "err", err)
	}
}

// collectAll mengiterasi kanal kurasi; jatah per kanal = ceil(limit/n) (min minPerChan), total ≤ limit.
func (c *Collector) collectAll(ctx context.Context, a api, accID int64, chans []accounts.Channel, q string,
	since, until time.Time, limit int, out chan<- collect.RawItem) error {
	per := max((limit+len(chans)-1)/len(chans), minPerChan)
	total := 0
	var firstErr error
	for _, ch := range chans {
		if total >= limit {
			break
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := c.collectChannel(ctx, a, accID, ch, q, since, until, min(per, limit-total), out)
		total += n
		if err == nil {
			continue
		}
		if isChannelError(err) {
			c.log.Warn("telegram: kanal dilewati", "kanal", ch.Username, "err", err)
			wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			_ = c.store.SetChannelError(wctx, ch.Username, err.Error())
			cancel()
			continue
		}
		var fe *FloodError
		if errors.As(err, &fe) || isAuthError(err) || errors.Is(err, errUnauthorized) || ctx.Err() != nil {
			return err // hentikan semua kanal: akun perlu jeda/login ulang
		}
		c.log.Warn("telegram: galat kanal", "kanal", ch.Username, "err", err)
		if firstErr == nil {
			firstErr = fmt.Errorf("kanal %s: %w", ch.Username, err)
		}
	}
	if total == 0 && firstErr != nil {
		return firstErr
	}
	return nil
}

// collectChannel me-resolve kanal (pakai cache DB bila access_hash milik akun ini), lalu mencari.
func (c *Collector) collectChannel(ctx context.Context, a api, accID int64, ch accounts.Channel, q string,
	since, until time.Time, limit int, out chan<- collect.RawItem) (int, error) {
	cached := ch.ChannelID != 0 && ch.ResolvedBy == accID
	p := peer{ID: ch.ChannelID, AccessHash: ch.AccessHash, Title: ch.Title}
	if !cached {
		var err error
		if p, err = c.resolve(ctx, a, accID, ch.Username); err != nil {
			return 0, err
		}
	}
	n, err := searchChannel(ctx, a, p, ch.Username, q, since, until, limit, out)
	if err != nil && cached && n == 0 && isStalePeer(err) {
		// access_hash usang: resolve ulang sekali
		if p, err = c.resolve(ctx, a, accID, ch.Username); err != nil {
			return 0, err
		}
		return searchChannel(ctx, a, p, ch.Username, q, since, until, limit, out)
	}
	return n, err
}

func (c *Collector) resolve(ctx context.Context, a api, accID int64, username string) (peer, error) {
	p, err := a.Resolve(ctx, username)
	if err != nil {
		return p, fmt.Errorf("resolve @%s: %w", username, err)
	}
	if err := c.store.SaveResolved(ctx, username, accID, p.ID, p.AccessHash, p.Title); err != nil {
		c.log.Warn("telegram: simpan resolve gagal", "kanal", username, "err", err)
	}
	return p, nil
}

// searchChannel memanggil messages.search berhalaman (terbaru dulu) sampai limit/rentang habis.
func searchChannel(ctx context.Context, a api, p peer, username, q string, since, until time.Time, limit int,
	out chan<- collect.RawItem) (int, error) {
	var minDate, maxDate int
	if !since.IsZero() {
		minDate = int(since.Unix())
	}
	if !until.IsZero() {
		maxDate = int(until.Unix())
	}
	sent, offset := 0, 0
	for sent < limit {
		prev, want := offset, min(pageSize, limit-sent)
		msgs, err := a.Search(ctx, p, q, minDate, maxDate, offset, want)
		if err != nil {
			return sent, err
		}
		if len(msgs) == 0 {
			return sent, nil
		}
		older := false
		for _, m := range msgs {
			if m == nil {
				continue
			}
			if offset == 0 || m.ID < offset {
				offset = m.ID
			}
			if minDate > 0 && m.Date < minDate {
				older = true
				continue
			}
			if maxDate > 0 && m.Date > maxDate {
				continue
			}
			it, ok := MapMessage(p.ID, username, p.Title, m)
			if !ok {
				continue
			}
			select {
			case out <- it:
				sent++
			case <-ctx.Done():
				return sent, ctx.Err()
			}
			if sent >= limit {
				return sent, nil
			}
		}
		// halaman terakhir, sudah melewati since, atau offset tidak maju (cegah putaran tanpa akhir)
		if older || len(msgs) < want || (prev != 0 && offset >= prev) {
			return sent, nil
		}
	}
	return sent, nil
}

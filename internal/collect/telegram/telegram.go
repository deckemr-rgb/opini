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
	"math/rand/v2"
	"strings"
	"time"

	"github.com/gotd/td/tg"

	"github.com/opini-riset/opini/internal/accounts"
	"github.com/opini-riset/opini/internal/collect"
)

// Name nilai kolom collection_runs.collector.
const Name = "telegram"

const (
	pageSize = 50  // batas messages.search per halaman
	maxLimit = 500 // batas item per run

	busySnooze = 15 * time.Second // snooze job bila sesi Telegram lain sedang berjalan di proses ini
	busyJitter = 10 * time.Second
)

// Store akses akun & kanal (dipenuhi *accounts.Store).
type Store interface {
	Acquire(ctx context.Context, platform string) (*accounts.Lease, error)
	NextCooldown(ctx context.Context, platform string) (time.Time, error)
	Channels(ctx context.Context, onlyActive bool) ([]accounts.Channel, error)
	ChannelPeers(ctx context.Context, accountID int64) (map[int64]accounts.Peer, error)
	SaveResolved(ctx context.Context, username string, accountID, channelID, accessHash int64, title string) error
	SetChannelError(ctx context.Context, username, msg string) error
	DisableChannel(ctx context.Context, username, msg string) error
	UpdateSecret(ctx context.Context, id int64, prevEnc, secret []byte) ([]byte, error)
	SetStatusIfSecret(ctx context.Context, id int64, prevEnc []byte, status string, until *time.Time) error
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

// BusyError sesi Telegram lain sedang berjalan di proses ini (semafor 1). Job collect sebaiknya di-snooze
// selama SnoozeFor() alih-alih menunggu sambil memegang slot antrean dan jatah timeout job (paket jobs
// membacanya lewat errors.As dengan antarmuka struktural).
type BusyError struct{ Wait time.Duration }

func (e *BusyError) Error() string {
	return fmt.Sprintf("telegram: sesi lain sedang berjalan, dicoba lagi dalam %s", e.Wait.Round(time.Second))
}

// SnoozeFor durasi tunda job.
func (e *BusyError) SnoozeFor() time.Duration { return e.Wait }

// CooldownError semua akun Telegram yang ada sedang jeda FLOOD_WAIT sampai Until.
type CooldownError struct{ Until time.Time }

func (e *CooldownError) Error() string {
	return fmt.Sprintf("akun telegram sedang jeda FLOOD_WAIT sampai %s (sisa %s)",
		e.Until.Local().Format(time.TimeOnly), time.Until(e.Until).Round(time.Second))
}

// RetryAfter sisa jeda sebelum akun bisa dipakai lagi.
func (e *CooldownError) RetryAfter() time.Duration { return time.Until(e.Until) }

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
	// Semafor sibuk → jangan menunggu sambil memegang slot antrean collect & jatah timeout job: minta snooze.
	// (Kind ErrRetry: worker yang belum mengenal SnoozeFor tetap mencoba ulang, tidak menggagalkan run.)
	select {
	case sem <- struct{}{}:
		defer func() { <-sem }()
	default:
		return "", &collect.Error{Kind: collect.ErrRetry, Err: &BusyError{Wait: busySnooze + rand.N(busyJitter)}}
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
		// Akun ada tetapi sedang jeda FLOOD_WAIT → rate limit (job di-snooze sampai jeda usai), BUKAN "tambahkan
		// akun": mengikuti pesan itu (login ulang) mereset cooldown dan memicu flood lagi.
		until, cerr := c.store.NextCooldown(ctx, collect.Telegram)
		if cerr != nil {
			// galat DB sementara: belum tahu apakah ada akun yang jeda → coba lagi, jangan vonis "tambahkan akun"
			return "", &collect.Error{Kind: collect.ErrRetry, Err: fmt.Errorf("telegram: cek jeda akun: %w", cerr)}
		}
		if time.Until(until) > 0 {
			return "", &collect.Error{Kind: collect.ErrRateLimit, Err: &CooldownError{Until: until}}
		}
		return "", &collect.Error{Kind: collect.ErrPermanent, Err: fmt.Errorf("%s", accounts.MsgTelegramNoAccount)} // pesan langkah aktivasi untuk pengguna
	}
	if err != nil {
		return "", &collect.Error{Kind: collect.ErrRetry, Err: err}
	}
	ls := &leaseState{id: lease.ID, enc: lease.Enc}
	sec, err := accounts.UnmarshalTelegram(lease.Secret)
	clear(lease.Secret)
	if err != nil {
		c.markStatus(ctx, ls, accounts.StatusCheckpoint, nil)
		return "", &collect.Error{Kind: collect.ErrPermanent, Err: fmt.Errorf("akun telegram %d: %w", lease.ID, err)}
	}
	if len(sec.Session) == 0 {
		c.markStatus(ctx, ls, accounts.StatusCheckpoint, nil)
		return "", &collect.Error{Kind: collect.ErrBanned, Err: errUnauthorized}
	}
	peers, err := c.store.ChannelPeers(ctx, lease.ID)
	if err != nil {
		c.log.Warn("telegram: baca cache kanal gagal, kanal di-resolve ulang", "akun", lease.ID, "err", err)
		peers = nil
	}

	limit := req.Limit
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, maxLimit)
	st := newMemStorage(sec.Session)
	runErr := c.run(ctx, sec, st, func(ctx context.Context, a api) error {
		return c.collectAll(ctx, a, lease.ID, peers, rotate(chans, req.RunID), q, req.Since, req.Until, limit, out)
	})
	// Sesi gotd bisa diperbarui (mis. migrasi DC/salt): simpan kembali terenkripsi — secara optimistik, agar sesi
	// hasil login ulang yang terjadi di tengah run tidak ditimpa sesi lama.
	if data, changed := st.snapshot(); changed && len(data) > 0 {
		sec.Session = data
		if b, err := accounts.MarshalTelegram(sec); err == nil {
			wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			enc, err := c.store.UpdateSecret(wctx, lease.ID, ls.enc, b)
			switch {
			case errors.Is(err, accounts.ErrSecretChanged):
				ls.replaced = true
				c.log.Info("telegram: akun login ulang selama run; sesi lama tidak disimpan", "akun", lease.ID)
			case err != nil:
				c.log.Warn("telegram: simpan sesi diperbarui gagal", "akun", lease.ID, "err", err)
			default:
				ls.enc = enc
			}
			cancel()
			clear(b)
		}
	}
	clear(sec.Session)
	if runErr == nil {
		return "", nil
	}
	return "", c.classify(ctx, ls, runErr)
}

// leaseState akun yang sedang dipakai run: enc = versi secret_enc terakhir yang diketahui (tulis optimistik).
type leaseState struct {
	id       int64
	enc      []byte
	replaced bool // secret_enc diganti pihak lain (login ulang) selama run
}

// classify memetakan galat Telegram ke collect.Error dan memperbarui status akun bila perlu.
func (c *Collector) classify(ctx context.Context, ls *leaseState, err error) error {
	if ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
		return err
	}
	var fe *FloodError
	if errors.As(err, &fe) {
		until := time.Now().Add(fe.Wait)
		c.markStatus(ctx, ls, accounts.StatusCooldown, &until)
		return &collect.Error{Kind: collect.ErrRateLimit, Err: fmt.Errorf("telegram FLOOD_WAIT %s: %w", fe.Wait, err)}
	}
	if errors.Is(err, errUnauthorized) || isAuthError(err) {
		status := accounts.StatusCheckpoint
		if isBanError(err) {
			status = accounts.StatusBanned
		}
		c.markStatus(ctx, ls, status, nil)
		return &collect.Error{Kind: collect.ErrBanned, Err: fmt.Errorf("%w (%v)", errUnauthorized, err)}
	}
	return &collect.Error{Kind: collect.ErrRetry, Err: fmt.Errorf("telegram: %w", err)}
}

// markStatus mengubah status akun hanya bila secret_enc belum diganti login ulang: status hasil login ulang
// ('aktif') tidak boleh ditimpa galat dari sesi lama.
func (c *Collector) markStatus(ctx context.Context, ls *leaseState, status string, until *time.Time) {
	if ls.replaced {
		return
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	err := c.store.SetStatusIfSecret(wctx, ls.id, ls.enc, status, until)
	switch {
	case errors.Is(err, accounts.ErrSecretChanged):
		ls.replaced = true
		c.log.Info("telegram: akun login ulang selama run; status tidak diubah", "akun", ls.id, "status", status)
	case err != nil:
		c.log.Warn("telegram: ubah status akun gagal", "akun", ls.id, "status", status, "err", err)
	}
}

// rotate memutar urutan kanal per run (titik awal dari hash RunID; RunID 0 = acak) agar kanal di belakang
// alfabet tidak selalu kalah bila target lebih kecil dari jumlah kanal.
func rotate(chans []accounts.Channel, runID int64) []accounts.Channel {
	n := len(chans)
	if n < 2 {
		return chans
	}
	var start int
	if runID == 0 {
		start = rand.N(n)
	} else {
		start = int(splitmix64(uint64(runID)) % uint64(n))
	}
	out := make([]accounts.Channel, 0, n)
	out = append(out, chans[start:]...)
	return append(out, chans[:start]...)
}

// splitmix64 hash bilangan bulat (sebaran merata untuk RunID yang berurutan).
func splitmix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// chanState progres satu kanal di dalam run.
type chanState struct {
	ch     accounts.Channel
	p      peer
	ok     bool // peer sudah didapat (cache/resolve)
	cached bool // peer dari cache DB dan belum terbukti sah (boleh resolve ulang sekali bila usang)
	offset int  // offset_id lanjutan (0 = dari terbaru)
}

// collectAll membagi target secara adil ke kanal kurasi (water-filling): putaran 1 setiap kanal mendapat
// ceil(sisa/n) — tanpa jatah minimum yang bisa menghabiskan target di kanal-kanal awal — lalu sisa target dibagi
// ulang ke kanal yang masih punya hasil. Total ≤ limit. Tiap putaran selesai atau minimal satu kanal habis,
// jadi jumlah putaran ≤ n+1.
func (c *Collector) collectAll(ctx context.Context, a api, accID int64, peers map[int64]accounts.Peer, chans []accounts.Channel,
	q string, since, until time.Time, limit int, out chan<- collect.RawItem) error {
	active := make([]*chanState, 0, len(chans))
	for _, ch := range chans {
		cs := &chanState{ch: ch}
		if pp, ok := peers[ch.ID]; ok && pp.ChannelID != 0 {
			cs.p, cs.ok, cs.cached = peer{ID: pp.ChannelID, AccessHash: pp.AccessHash, Title: ch.Title}, true, true
		}
		active = append(active, cs)
	}
	total := 0
	var firstErr error
	for len(active) > 0 && total < limit {
		share := (limit - total + len(active) - 1) / len(active)
		var next []*chanState
		for _, cs := range active {
			if total >= limit {
				break
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			n, more, err := c.collectChannel(ctx, a, accID, cs, q, since, until, min(share, limit-total), out)
			total += n
			if err == nil {
				if more {
					next = append(next, cs)
				}
				continue
			}
			if isChannelError(err) {
				wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				if errorsIsNotChannel(err) {
					// supergrup/grup tidak akan pernah diterima: nonaktifkan agar run berikutnya tidak me-resolve
					// ulang (contacts.resolveUsername berbatas ketat). Aktifkan lagi: opini telegram channel add.
					c.log.Warn("telegram: kanal dinonaktifkan (bukan kanal siaran)", "kanal", cs.ch.Username, "err", err)
					if derr := c.store.DisableChannel(wctx, cs.ch.Username, msgNotChannel(err)); derr != nil {
						c.log.Warn("telegram: nonaktifkan kanal gagal", "kanal", cs.ch.Username, "err", derr)
					}
				} else {
					c.log.Warn("telegram: kanal dilewati", "kanal", cs.ch.Username, "err", err)
					_ = c.store.SetChannelError(wctx, cs.ch.Username, err.Error())
				}
				cancel()
				continue
			}
			var fe *FloodError
			if errors.As(err, &fe) || isAuthError(err) || errors.Is(err, errUnauthorized) || ctx.Err() != nil {
				return err // hentikan semua kanal: akun perlu jeda/login ulang
			}
			c.log.Warn("telegram: galat kanal", "kanal", cs.ch.Username, "err", err)
			if firstErr == nil {
				firstErr = fmt.Errorf("kanal %s: %w", cs.ch.Username, err)
			}
		}
		active = next
	}
	if total == 0 && firstErr != nil {
		return firstErr
	}
	return nil
}

// msgNotChannel catatan last_error untuk kanal yang dinonaktifkan karena bukan kanal siaran.
func msgNotChannel(err error) string {
	return fmt.Sprintf("dinonaktifkan otomatis: %v — hapus (opini telegram channel remove) atau aktifkan lagi "+
		"(opini telegram channel add) bila username kini kanal siaran", err)
}

// collectChannel me-resolve kanal bila akun ini belum punya peer-nya (cache per (kanal, akun)), lalu mencari
// lanjutan dari offset terakhir. more = kanal mungkin masih punya hasil (berhenti karena jatah).
func (c *Collector) collectChannel(ctx context.Context, a api, accID int64, cs *chanState, q string,
	since, until time.Time, limit int, out chan<- collect.RawItem) (int, bool, error) {
	if !cs.ok {
		p, err := c.resolve(ctx, a, accID, cs.ch.Username)
		if err != nil {
			return 0, false, err
		}
		cs.p, cs.ok = p, true
	}
	n, off, more, err := searchChannel(ctx, a, cs.p, cs.ch.Username, q, since, until, cs.offset, limit, out)
	if err != nil && cs.cached && n == 0 && cs.offset == 0 && isStalePeer(err) {
		// access_hash usang: resolve ulang sekali
		cs.cached = false
		p, rerr := c.resolve(ctx, a, accID, cs.ch.Username)
		if rerr != nil {
			return 0, false, rerr
		}
		cs.p = p
		n, off, more, err = searchChannel(ctx, a, cs.p, cs.ch.Username, q, since, until, 0, limit, out)
	}
	cs.cached = false
	cs.offset = off
	return n, more && err == nil, err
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

// searchChannel memanggil messages.search berhalaman (terbaru dulu, mulai offset) sampai limit/rentang habis.
// Mengembalikan jumlah terkirim, offset lanjutan, dan apakah berhenti karena limit (mungkin masih ada hasil).
func searchChannel(ctx context.Context, a api, p peer, username, q string, since, until time.Time, offset, limit int,
	out chan<- collect.RawItem) (int, int, bool, error) {
	var minDate, maxDate int
	if !since.IsZero() {
		minDate = int(since.Unix())
	}
	if !until.IsZero() {
		maxDate = int(until.Unix())
	}
	sent := 0
	for sent < limit {
		prev, want := offset, min(pageSize, limit-sent)
		msgs, err := a.Search(ctx, p, q, minDate, maxDate, offset, want)
		if err != nil {
			return sent, offset, false, err
		}
		if len(msgs) == 0 {
			return sent, offset, false, nil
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
				return sent, offset, false, ctx.Err()
			}
			if sent >= limit {
				return sent, offset, !older, nil
			}
		}
		// halaman terakhir, sudah melewati since, atau offset tidak maju (cegah putaran tanpa akhir)
		if older || len(msgs) < want || (prev != 0 && offset >= prev) {
			return sent, offset, false, nil
		}
	}
	return sent, offset, true, nil
}

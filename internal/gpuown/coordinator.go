package gpuown

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// DB antarmuka minimal (dipenuhi *pgxpool.Pool).
type DB interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Hook aksi pelepasan/persiapan VRAM (tutup sesi ORT, unload Ollama, hentikan whisper-server).
type Hook func(ctx context.Context) error

// Waktu bawaan.
const (
	DefaultLeaseTTL  = 15 * time.Second // lease kedaluwarsa bila pemilik mati (tidak diperpanjang Run)
	DefaultWaiterTTL = 45 * time.Second // penunggu dianggap pergi bila tidak mendaftar ulang (> WaitSnooze)
	DefaultIdleGrace = 3 * time.Second  // pemilik menganggur selama ini melepas GPU ke penunggu
	DefaultPoll      = time.Second
)

// SessionActiveSQL: sesi pencarian live aktif = sesi berstatus berjalan (≤ 30 menit, sisa macet
// diabaikan) ATAU masih ada job antrean gpu priority 1 (sentimen sesi) yang belum selesai — sentimen
// kartu sesi yang baru selesai mengumpulkan tetap diprioritaskan.
const SessionActiveSQL = `SELECT EXISTS (SELECT 1 FROM search_sessions
		WHERE status = 'berjalan' AND created_at > now() - interval '30 minutes')
	OR EXISTS (SELECT 1 FROM river_job
		WHERE queue = 'gpu' AND priority = 1 AND state IN ('available','running','retryable','scheduled','pending')
		  AND created_at > now() - interval '30 minutes')`

// InstanceID identitas proses untuk lease: peran@host#pid.
func InstanceID(role string) string {
	h, _ := os.Hostname()
	return fmt.Sprintf("%s@%s#%d", role, h, os.Getpid())
}

// Coordinator pemilik VRAM per proses. Satu Coordinator per proses; Run wajib berjalan selama
// proses memakai GPU (memperpanjang lease, melepas ke penunggu, meminta pekerjaan berhenti).
type Coordinator struct {
	DB       DB
	Instance string
	Log      *slog.Logger
	// Probe membaca VRAM saat GPU berpindah tangan. nil = tanpa cek (device CPU).
	Probe Probe
	// BudgetMB anggaran pemakaian seluruh GPU; ReserveMB cadangan bebas. 0 = bawaan.
	BudgetMB, ReserveMB int
	// Prepare dijalankan sebelum jenis ini mengambil alih GPU (mis. encoder: unload Ollama).
	Prepare map[Kind]Hook
	// Release melepas VRAM jenis ini di proses ini sebelum lease dilepas (encoder: tutup sesi ORT;
	// llm: unload Ollama; whisper: hentikan whisper-server).
	Release map[Kind]Hook
	// SessionActive nil = SessionActiveSQL.
	SessionActive func(ctx context.Context) (bool, error)
	// LeaseTTL, WaiterTTL, IdleGrace, Poll: 0 = bawaan (Default*).
	LeaseTTL, WaiterTTL, IdleGrace, Poll time.Duration

	mu        sync.Mutex
	held      Kind
	active    int
	idleSince time.Time
	preempt   chan struct{}
	preempted bool
	kick      chan struct{}
	ticks     int
}

func (c *Coordinator) log() *slog.Logger {
	if c.Log == nil {
		return slog.Default()
	}
	return c.Log
}

func orDur(v, def time.Duration) time.Duration {
	if v <= 0 {
		return def
	}
	return v
}

func (c *Coordinator) leaseTTL() time.Duration  { return orDur(c.LeaseTTL, DefaultLeaseTTL) }
func (c *Coordinator) waiterTTL() time.Duration { return orDur(c.WaiterTTL, DefaultWaiterTTL) }
func (c *Coordinator) idleGrace() time.Duration { return orDur(c.IdleGrace, DefaultIdleGrace) }
func (c *Coordinator) poll() time.Duration      { return orDur(c.Poll, DefaultPoll) }

func (c *Coordinator) budget() int {
	if c.BudgetMB <= 0 {
		return DefaultBudgetMB
	}
	return c.BudgetMB
}

func (c *Coordinator) reserve() int {
	if c.ReserveMB <= 0 {
		return DefaultReserveMB
	}
	return c.ReserveMB
}

func (c *Coordinator) kickCh() chan struct{} {
	if c.kick == nil {
		c.kick = make(chan struct{}, 1)
	}
	return c.kick
}

func (c *Coordinator) sessionActive(ctx context.Context) (bool, error) {
	if c.SessionActive != nil {
		return c.SessionActive(ctx)
	}
	var b bool
	if err := c.DB.QueryRow(ctx, SessionActiveSQL).Scan(&b); err != nil {
		return false, fmt.Errorf("cek sesi live: %w", err)
	}
	return b, nil
}

// Work satu pekerjaan yang sedang memakai GPU. End wajib dipanggil.
type Work struct {
	c       *Coordinator
	kind    Kind
	preempt chan struct{}
	once    sync.Once
}

// Kind jenis pemakai.
func (w *Work) Kind() Kind { return w.kind }

// Preempted tertutup saat pemilik diminta berhenti (penunggu lebih berhak, sesi live untuk LLM/whisper,
// atau lease hilang). Pekerjaan panjang (whisper, LLM) sebaiknya berhenti lalu di-snooze.
func (w *Work) Preempted() <-chan struct{} { return w.preempt }

// Context turunan parent yang dibatalkan saat Preempted.
func (w *Work) Context(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	go func() {
		select {
		case <-w.preempt:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

// End menandai pekerjaan selesai. Lease tetap dipegang (lengket) sampai ada penunggu.
func (w *Work) End() {
	w.once.Do(func() {
		c := w.c
		c.mu.Lock()
		if c.active > 0 {
			c.active--
		}
		idle := c.active == 0
		if idle {
			c.idleSince = time.Now()
		}
		yield := idle && c.preempted
		kick := c.kickCh()
		c.mu.Unlock()
		if yield {
			// pemilik sedang melepas: bangunkan Run agar GPU segera berpindah tangan
			select {
			case kick <- struct{}{}:
			default:
			}
		}
	})
}

func (c *Coordinator) newWorkLocked() *Work {
	if c.preempt == nil {
		c.preempt = make(chan struct{})
	}
	c.active++
	return &Work{c: c, kind: c.held, preempt: c.preempt}
}

type waiter struct {
	kind     Kind
	instance string
	priority int
}

// bestWaiter penunggu paling berhak selain (exclKind, exclInst). sess=true: penunggu LLM/whisper
// diabaikan (mereka tidak boleh mengambil GPU selama sesi live).
func (c *Coordinator) bestWaiter(ctx context.Context, q interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, exclKind Kind, exclInst string, sess bool) (*waiter, error) {
	var w waiter
	var k string
	err := q.QueryRow(ctx, `SELECT kind, instance, priority FROM gpu_waiters
WHERE seen_at > now() - make_interval(secs => $1) AND NOT (kind = $2 AND instance = $3)
  AND (NOT $4 OR kind = 'encoder')
ORDER BY priority, CASE kind WHEN 'encoder' THEN 0 WHEN 'llm' THEN 1 ELSE 2 END, first_at
LIMIT 1`, c.waiterTTL().Seconds(), string(exclKind), exclInst, sess).Scan(&k, &w.instance, &w.priority)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("baca penunggu GPU: %w", err)
	}
	w.kind = Kind(k)
	return &w, nil
}

func (c *Coordinator) registerWaiter(ctx context.Context, tx pgx.Tx, r Request) error {
	_, err := tx.Exec(ctx, `INSERT INTO gpu_waiters (kind, instance, priority, need_mb) VALUES ($1, $2, $3, $4)
ON CONFLICT (kind, instance) DO UPDATE SET
  priority = CASE WHEN gpu_waiters.seen_at > now() - make_interval(secs => $5)
                  THEN LEAST(gpu_waiters.priority, EXCLUDED.priority) ELSE EXCLUDED.priority END,
  first_at = CASE WHEN gpu_waiters.seen_at > now() - make_interval(secs => $5)
                  THEN gpu_waiters.first_at ELSE now() END,
  need_mb = EXCLUDED.need_mb,
  seen_at = now()`, string(r.Kind), c.Instance, normPriority(r.Priority), r.NeedMB, c.waiterTTL().Seconds())
	if err != nil {
		return fmt.Errorf("daftar penunggu GPU: %w", err)
	}
	return nil
}

// Acquire memastikan proses ini memiliki GPU untuk r.Kind lalu mengembalikan Work. Galat tunda
// (ErrSesiAktif, *WaitError, ErrVRAMKurang, ErrVRAMTakDiketahui) dipetakan SnoozeFor ke snooze River.
func (c *Coordinator) Acquire(ctx context.Context, r Request) (*Work, error) {
	if !r.Kind.Valid() {
		return nil, fmt.Errorf("jenis pemakai GPU tidak dikenal: %q", r.Kind)
	}
	if c.DB == nil || c.Instance == "" {
		return nil, errors.New("koordinator GPU belum dikonfigurasi (DB/Instance kosong)")
	}
	r.Priority = normPriority(r.Priority)
	if r.NeedMB > 0 && r.NeedMB+c.reserve() > c.budget() {
		return nil, fmt.Errorf("%w: %s butuh %d + cadangan %d MB > anggaran %d MB", ErrMelebihiAnggaran,
			r.Kind, r.NeedMB, c.reserve(), c.budget())
	}
	if r.Kind.blockedBySession() {
		act, err := c.sessionActive(ctx)
		if err != nil {
			return nil, fmt.Errorf("%w (status sesi tidak terbaca, ditunda): %w", ErrSesiAktif, err)
		}
		if act {
			return nil, fmt.Errorf("%w: %s ditunda", ErrSesiAktif, r.Kind)
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	// jalur cepat: lease lengket milik proses ini untuk jenis yang sama
	if c.held == r.Kind {
		if c.preempted {
			return nil, &WaitError{Holder: r.Kind, Instance: c.Instance, Preempting: true, Snooze: PreemptSnooze,
				Reason: "pemilik sedang melepas GPU"}
		}
		tag, err := c.DB.Exec(ctx, `UPDATE gpu_lease SET expires_at = now() + make_interval(secs => $3),
  priority = CASE WHEN $4 THEN $5 ELSE LEAST(priority, $5) END
WHERE id = 1 AND holder = $1 AND instance = $2`, string(r.Kind), c.Instance, c.leaseTTL().Seconds(), c.active == 0, r.Priority)
		if err != nil {
			return nil, fmt.Errorf("perpanjang lease GPU: %w", err)
		}
		if tag.RowsAffected() == 1 {
			return c.newWorkLocked(), nil
		}
		// lease direbut (kita sempat tidak memperpanjang): lepaskan VRAM lokal dulu
		c.log().Warn("lease GPU hilang, VRAM lokal dilepas", "jenis", c.held)
		c.resetLocked(ctx)
	}

	tx, err := c.DB.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("mulai transaksi lease GPU: %w", err)
	}
	// mustCommit: lease lokal sudah dilepas (hook Release jalan) di transaksi ini → pengosongan lease
	// wajib di-commit walau Acquire akhirnya gagal, agar DB tidak menunjuk VRAM yang sudah bebas.
	mustCommit := false
	defer func() {
		if mustCommit {
			_ = tx.Commit(context.WithoutCancel(ctx))
			return
		}
		_ = tx.Rollback(context.WithoutCancel(ctx))
	}()

	var holder *string
	var inst string
	var hprio int
	var live bool
	err = tx.QueryRow(ctx, `SELECT holder, instance, priority, holder IS NOT NULL AND expires_at > now()
FROM gpu_lease WHERE id = 1 FOR UPDATE`).Scan(&holder, &inst, &hprio, &live)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := tx.Exec(ctx, `INSERT INTO gpu_lease (id) VALUES (1) ON CONFLICT DO NOTHING`); err != nil {
			return nil, fmt.Errorf("buat baris lease GPU: %w", err)
		}
		err = tx.QueryRow(ctx, `SELECT holder, instance, priority, false FROM gpu_lease WHERE id = 1 FOR UPDATE`).
			Scan(&holder, &inst, &hprio, &live)
	}
	if err != nil {
		return nil, fmt.Errorf("baca lease GPU: %w", err)
	}
	var hk Kind
	if holder != nil {
		hk = Kind(*holder)
	}
	prev := hk

	if live {
		switch {
		case inst == c.Instance && c.held == hk && hk != r.Kind && c.active == 0:
			// perpindahan di proses yang sama (mis. encoder → llm di opini-gpu): lepas VRAM jenis lama
			c.log().Info("GPU berpindah jenis di proses yang sama", "dari", hk, "ke", r.Kind)
			c.resetLocked(ctx)
			if _, err := tx.Exec(ctx, `UPDATE gpu_lease SET holder = NULL, expires_at = NULL WHERE id = 1`); err != nil {
				return nil, fmt.Errorf("kosongkan lease GPU: %w", err)
			}
			mustCommit = true
		case inst == c.Instance && hk == r.Kind && c.held == "":
			// sisa lease proses ini (mis. setelah reset lokal) — ambil kembali
		default:
			if err := c.registerWaiter(ctx, tx, r); err != nil {
				return nil, err
			}
			mustCommit = false
			if err := tx.Commit(ctx); err != nil {
				return nil, fmt.Errorf("commit penunggu GPU: %w", err)
			}
			pre := hk != r.Kind && Outranks(r.Kind, r.Priority, hk, hprio)
			snz := WaitSnooze
			if pre {
				snz = PreemptSnooze
			}
			return nil, &WaitError{Holder: hk, Instance: inst, Preempting: pre, Snooze: snz, Reason: "GPU sedang dipakai"}
		}
	}

	// Lease kedaluwarsa (mis. Tick sempat gagal memperpanjang) tetapi proses ini masih memuat jenis lain:
	// VRAM jenis lama wajib dilepas dulu (hook Release), jangan langsung ditimpa jenis baru.
	if !live && c.held != "" && c.held != r.Kind {
		if c.active > 0 {
			c.signalLocked()
			return nil, &WaitError{Holder: c.held, Instance: c.Instance, Preempting: true, Snooze: PreemptSnooze,
				Reason: "pekerjaan jenis lama di proses ini belum selesai"}
		}
		c.log().Info("lease kedaluwarsa, VRAM jenis lama dilepas sebelum berpindah", "dari", c.held, "ke", r.Kind)
		c.resetLocked(ctx)
	}

	// GPU bebas (atau lease kedaluwarsa): beri jalan bila ada penunggu yang lebih berhak
	sess := false
	if r.Kind == KindEncoder {
		// penunggu LLM/whisper tidak berhak selama sesi live; galat baca = anggap aktif (aman)
		if act, err := c.sessionActive(ctx); err != nil || act {
			sess = true
		}
	}
	best, err := c.bestWaiter(ctx, tx, r.Kind, c.Instance, sess)
	if err != nil {
		return nil, err
	}
	if best != nil && Outranks(best.kind, best.priority, r.Kind, r.Priority) {
		if err := c.registerWaiter(ctx, tx, r); err != nil {
			return nil, err
		}
		mustCommit = false
		if err := tx.Commit(ctx); err != nil {
			return nil, fmt.Errorf("commit penunggu GPU: %w", err)
		}
		return nil, &WaitError{Holder: best.kind, Instance: best.instance, Snooze: WaitSnooze,
			Reason: "memberi jalan ke penunggu yang lebih berhak"}
	}

	// ambil alih: persiapan (unload Ollama dsb.) lalu cek VRAM, fail-closed
	if h := c.Prepare[r.Kind]; h != nil {
		if err := h(ctx); err != nil {
			return nil, fmt.Errorf("%w: persiapan %s: %w", ErrVRAMKurang, r.Kind, err)
		}
	}
	if c.Probe != nil && r.NeedMB > 0 {
		v, err := c.Probe(ctx)
		if err != nil {
			if !errors.Is(err, ErrVRAMTakDiketahui) {
				err = fmt.Errorf("%w: %w", ErrVRAMTakDiketahui, err)
			}
			c.log().Warn("cek VRAM gagal, GPU tidak diambil", "jenis", r.Kind, "err", err)
			return nil, err
		}
		if err := CheckFit(v, r.NeedMB, c.budget(), c.reserve()); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE gpu_lease SET holder = $1, instance = $2, priority = $3, need_mb = $4,
  acquired_at = now(), expires_at = now() + make_interval(secs => $5) WHERE id = 1`,
		string(r.Kind), c.Instance, r.Priority, r.NeedMB, c.leaseTTL().Seconds()); err != nil {
		return nil, fmt.Errorf("ambil lease GPU: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM gpu_waiters WHERE kind = $1 AND instance = $2`, string(r.Kind), c.Instance); err != nil {
		return nil, fmt.Errorf("hapus penunggu GPU: %w", err)
	}
	mustCommit = false
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit lease GPU: %w", err)
	}
	c.held, c.preempted, c.preempt = r.Kind, false, nil
	c.log().Info("GPU diambil alih", "jenis", r.Kind, "priority", r.Priority, "pemilik_lama", prev, "instans_lama", inst)
	return c.newWorkLocked(), nil
}

// resetLocked menjalankan hook Release jenis yang dipegang dan menghapus status lokal (tanpa DB).
func (c *Coordinator) resetLocked(ctx context.Context) {
	if c.held == "" {
		return
	}
	if h := c.Release[c.held]; h != nil {
		if err := h(context.WithoutCancel(ctx)); err != nil {
			c.log().Warn("hook pelepasan VRAM gagal", "jenis", c.held, "err", err)
		}
	}
	c.signalLocked()
	c.held, c.preempted, c.preempt = "", false, nil
}

// signalLocked menutup kanal preempt pekerjaan aktif (sekali).
func (c *Coordinator) signalLocked() {
	if !c.preempted && c.preempt != nil {
		close(c.preempt)
	}
	c.preempted = true
}

// releaseLocked melepas VRAM lalu mengosongkan lease di DB (urutan ini: GPU baru berpindah setelah
// VRAM benar-benar bebas).
func (c *Coordinator) releaseLocked(ctx context.Context, why string) {
	k := c.held
	c.resetLocked(ctx)
	if _, err := c.DB.Exec(context.WithoutCancel(ctx), `UPDATE gpu_lease SET holder = NULL, expires_at = NULL
WHERE id = 1 AND holder = $1 AND instance = $2`, string(k), c.Instance); err != nil {
		c.log().Warn("kosongkan lease GPU", "err", err)
	}
	c.log().Info("GPU dilepas", "jenis", k, "alasan", why)
}

// Tick satu putaran Run (diekspor untuk test): perpanjang lease, lalu minta berhenti/lepas bila perlu.
func (c *Coordinator) Tick(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ticks++
	if c.ticks%60 == 1 {
		_, _ = c.DB.Exec(ctx, `DELETE FROM gpu_waiters WHERE seen_at < now() - interval '1 hour'`)
	}
	if c.held == "" {
		return
	}
	var hprio int
	err := c.DB.QueryRow(ctx, `UPDATE gpu_lease SET expires_at = now() + make_interval(secs => $3)
WHERE id = 1 AND holder = $1 AND instance = $2 RETURNING priority`, string(c.held), c.Instance, c.leaseTTL().Seconds()).Scan(&hprio)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		c.log().Warn("perpanjang lease GPU gagal", "err", err)
		return
	}
	if err != nil {
		c.log().Warn("lease GPU hilang, pekerjaan diminta berhenti", "jenis", c.held, "aktif", c.active)
		c.signalLocked()
		if c.active == 0 {
			c.resetLocked(ctx)
		}
		return
	}
	sess, err := c.sessionActive(ctx)
	if err != nil {
		c.log().Warn("cek sesi live gagal, dianggap aktif", "err", err)
		sess = true
	}
	best, err := c.bestWaiter(ctx, c.DB, c.held, c.Instance, sess)
	if err != nil {
		c.log().Warn("baca penunggu GPU gagal", "err", err)
		return
	}
	why := ""
	switch {
	case c.held.blockedBySession() && sess:
		why = "sesi pencarian live aktif"
	case best != nil && best.kind != c.held && Outranks(best.kind, best.priority, c.held, hprio):
		why = fmt.Sprintf("penunggu lebih berhak: %s priority %d", best.kind, best.priority)
	}
	switch {
	case why != "" && c.active > 0:
		if !c.preempted {
			c.log().Info("pemilik GPU diminta berhenti", "jenis", c.held, "alasan", why)
		}
		c.signalLocked()
	case why != "":
		c.releaseLocked(ctx, why)
	case best != nil && c.active == 0 && time.Since(c.idleSince) >= c.idleGrace():
		c.releaseLocked(ctx, fmt.Sprintf("menganggur, penunggu %s", best.kind))
	case c.preempted && c.active == 0:
		// alasan berhenti sudah hilang (penunggu pergi): lanjutkan memegang
		c.preempted, c.preempt = false, nil
	}
}

// Run memanggil Tick tiap Poll sampai ctx selesai. Run TIDAK melepas GPU saat berhenti: pemanggil
// menghentikan pekerjaan GPU dulu (mis. River Stop), lalu memanggil Close — jika tidak, lease kosong
// selagi job terakhir masih memakai VRAM, atau proses keluar sebelum lease dilepas.
func (c *Coordinator) Run(ctx context.Context) {
	t := time.NewTicker(c.poll())
	defer t.Stop()
	c.mu.Lock()
	kick := c.kickCh()
	c.mu.Unlock()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-kick:
		}
		c.Tick(ctx)
	}
}

// Close melepas GPU milik proses ini dan menghapus pendaftaran penunggunya (shutdown).
func (c *Coordinator) Close(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.held != "" {
		c.releaseLocked(ctx, "proses berhenti")
	}
	if c.DB != nil {
		_, _ = c.DB.Exec(ctx, `DELETE FROM gpu_waiters WHERE instance = $1`, c.Instance)
	}
}

// Held jenis yang sedang dipegang proses ini ("" = tidak ada) dan jumlah pekerjaan aktif.
func (c *Coordinator) Held() (Kind, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.held, c.active
}

// Status keadaan pemilik GPU (untuk `opini gpu status` / Operasional).
type Status struct {
	Holder        Kind
	Instance      string
	Priority      int
	Live          bool
	ExpiresInMS   int64
	Waiters       []WaiterStatus
	SessionActive bool
	SessionErr    string
}

// WaiterStatus satu penunggu.
type WaiterStatus struct {
	Kind     Kind
	Instance string
	Priority int
	WaitMS   int64
}

// ReadStatus membaca lease dan penunggu yang masih berlaku.
func ReadStatus(ctx context.Context, db DB, sessionActive func(context.Context) (bool, error)) (Status, error) {
	var st Status
	var holder *string
	var exp *int64
	err := db.QueryRow(ctx, `SELECT holder, instance, priority, holder IS NOT NULL AND expires_at > now(),
  (extract(epoch FROM expires_at - now()) * 1000)::bigint FROM gpu_lease WHERE id = 1`).
		Scan(&holder, &st.Instance, &st.Priority, &st.Live, &exp)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return st, fmt.Errorf("baca lease GPU: %w", err)
	}
	if holder != nil {
		st.Holder = Kind(*holder)
	}
	if exp != nil {
		st.ExpiresInMS = *exp
	}
	rows, err := db.Query(ctx, `SELECT kind, instance, priority, (extract(epoch FROM now() - first_at) * 1000)::bigint
FROM gpu_waiters WHERE seen_at > now() - make_interval(secs => $1)
ORDER BY priority, CASE kind WHEN 'encoder' THEN 0 WHEN 'llm' THEN 1 ELSE 2 END, first_at`, DefaultWaiterTTL.Seconds())
	if err != nil {
		return st, fmt.Errorf("baca penunggu GPU: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var w WaiterStatus
		var k string
		if err := rows.Scan(&k, &w.Instance, &w.Priority, &w.WaitMS); err != nil {
			return st, fmt.Errorf("scan penunggu GPU: %w", err)
		}
		w.Kind = Kind(k)
		st.Waiters = append(st.Waiters, w)
	}
	if err := rows.Err(); err != nil {
		return st, fmt.Errorf("baca penunggu GPU: %w", err)
	}
	if sessionActive == nil {
		sessionActive = func(ctx context.Context) (bool, error) {
			var b bool
			err := db.QueryRow(ctx, SessionActiveSQL).Scan(&b)
			return b, err
		}
	}
	if b, err := sessionActive(ctx); err != nil {
		st.SessionErr = err.Error()
	} else {
		st.SessionActive = b
	}
	return st, nil
}

// Ready true bila tabel lease sudah dimigrasi (opini-gpu tidak memigrasi skema utama; bila opini.exe
// belum diperbarui, opini-gpu berjalan tanpa koordinator dengan cek VRAM saja).
func Ready(ctx context.Context, db DB) (bool, error) {
	var ok bool
	if err := db.QueryRow(ctx, `SELECT to_regclass('gpu_lease') IS NOT NULL AND to_regclass('gpu_waiters') IS NOT NULL`).Scan(&ok); err != nil {
		return false, fmt.Errorf("cek tabel lease GPU: %w", err)
	}
	return ok, nil
}

package search

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Kanal NOTIFY Postgres yang didengarkan hub.
const (
	ChanSearchEvents = "search_events"
	ChanPostUpdates  = "post_updates"
)

// Pending kumpulan perubahan yang menunggu diproses satu koneksi SSE (sudah di-coalesce).
type Pending struct {
	New       []int64 // post_pk baru di sesi (bisa sudah terkirim; penyaringan di koneksi)
	Updated   []int64 // post_pk yang diperbarui (enrich/thumbs/sentimen)
	Progress  bool    // status run berubah
	Done      bool    // sesi selesai
	Reconcile bool    // rekonsiliasi penuh (jaring pengaman 15 s)
}

// Sub pelanggan satu sesi. Hub tidak pernah memblokir: perubahan digabung di bawah mutex dan
// sinyal dikirim non-blocking ke C (kapasitas 1).
type Sub struct {
	SID string
	C   chan struct{}

	mu        sync.Mutex
	newPKs    map[int64]struct{}
	updPKs    map[int64]struct{}
	progress  bool
	done      bool
	reconcile bool
}

// maxPendingPKs batas set pk tertunda per pelanggan; lewat batas → reconcile saja (coalesce).
const maxPendingPKs = 2000

func newSub(sid string) *Sub {
	return &Sub{SID: sid, C: make(chan struct{}, 1), newPKs: map[int64]struct{}{}, updPKs: map[int64]struct{}{}}
}

func (s *Sub) signal() {
	select {
	case s.C <- struct{}{}:
	default:
	}
}

func (s *Sub) add(newPKs, upd []int64, progress, done, reconcile bool) {
	s.mu.Lock()
	for _, pk := range newPKs {
		if len(s.newPKs) >= maxPendingPKs {
			s.reconcile = true
			break
		}
		s.newPKs[pk] = struct{}{}
	}
	for _, pk := range upd {
		if len(s.updPKs) >= maxPendingPKs {
			break
		}
		s.updPKs[pk] = struct{}{}
	}
	s.progress = s.progress || progress
	s.done = s.done || done
	s.reconcile = s.reconcile || reconcile
	s.mu.Unlock()
	s.signal()
}

// Take mengambil dan mengosongkan perubahan tertunda.
func (s *Sub) Take() Pending {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := Pending{Progress: s.progress, Done: s.done, Reconcile: s.reconcile}
	for pk := range s.newPKs {
		p.New = append(p.New, pk)
	}
	for pk := range s.updPKs {
		p.Updated = append(p.Updated, pk)
	}
	clear(s.newPKs)
	clear(s.updPKs)
	s.progress, s.done, s.reconcile = false, false, false
	return p
}

// Hub satu koneksi LISTEN (search_events + post_updates) yang menyebar ke pelanggan per sesi,
// plus jaring pengaman polling run_items dan rekonsiliasi berkala. Aman bila worker berjalan di
// proses lain karena semua sinyal lewat DB.
type Hub struct {
	DB  *pgxpool.Pool
	Log *slog.Logger

	PollEvery      time.Duration // default 2 s
	ReconcileEvery time.Duration // default 15 s

	mu      sync.Mutex
	subs    map[string]map[*Sub]struct{}
	cursors map[string]time.Time

	statsMu sync.Mutex
	stats   map[string]*statsEntry

	startOnce sync.Once
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	listening chan struct{} // ditutup saat LISTEN pertama aktif (untuk test)
}

type statsEntry struct {
	mu    sync.Mutex
	json  []byte
	at    time.Time
	dirty bool
}

// NewHub membuat hub (belum berjalan; panggil Start).
func NewHub(db *pgxpool.Pool, log *slog.Logger) *Hub {
	if log == nil {
		log = slog.Default()
	}
	return &Hub{DB: db, Log: log, subs: map[string]map[*Sub]struct{}{}, cursors: map[string]time.Time{},
		stats: map[string]*statsEntry{}, listening: make(chan struct{})}
}

// Start menjalankan goroutine LISTEN dan polling (sekali).
func (h *Hub) Start(ctx context.Context) {
	h.startOnce.Do(func() {
		if h.PollEvery <= 0 {
			h.PollEvery = 2 * time.Second
		}
		if h.ReconcileEvery <= 0 {
			h.ReconcileEvery = 15 * time.Second
		}
		ctx, h.cancel = context.WithCancel(ctx)
		h.wg.Add(2)
		go func() { defer h.wg.Done(); h.listenLoop(ctx) }()
		go func() { defer h.wg.Done(); h.pollLoop(ctx) }()
	})
}

// Close menghentikan hub dan menunggu goroutine selesai.
func (h *Hub) Close() {
	if h.cancel != nil {
		h.cancel()
	}
	h.wg.Wait()
}

// Listening ditutup setelah LISTEN pertama berhasil.
func (h *Hub) Listening() <-chan struct{} { return h.listening }

// Subscribe mendaftarkan pelanggan sesi sid.
func (h *Hub) Subscribe(sid string) *Sub {
	s := newSub(sid)
	h.mu.Lock()
	m := h.subs[sid]
	if m == nil {
		m = map[*Sub]struct{}{}
		h.subs[sid] = m
	}
	m[s] = struct{}{}
	if _, ok := h.cursors[sid]; !ok {
		// item sebelum koneksi sudah tercakup snapshot; polling mulai dari sekarang (−10 s tumpang-tindih)
		h.cursors[sid] = time.Now()
	}
	h.mu.Unlock()
	return s
}

// Unsubscribe melepas pelanggan.
func (h *Hub) Unsubscribe(s *Sub) {
	h.mu.Lock()
	if m := h.subs[s.SID]; m != nil {
		delete(m, s)
		if len(m) == 0 {
			delete(h.subs, s.SID)
			delete(h.cursors, s.SID)
		}
	}
	h.mu.Unlock()
}

func (h *Hub) forSID(sid string, f func(*Sub)) {
	h.mu.Lock()
	list := make([]*Sub, 0, len(h.subs[sid]))
	for s := range h.subs[sid] {
		list = append(list, s)
	}
	h.mu.Unlock()
	for _, s := range list {
		f(s)
	}
}

func (h *Hub) forAll(f func(*Sub)) {
	h.mu.Lock()
	var list []*Sub
	for _, m := range h.subs {
		for s := range m {
			list = append(list, s)
		}
	}
	h.mu.Unlock()
	for _, s := range list {
		f(s)
	}
}

// eventPayload bentuk payload NOTIFY (ID saja).
type eventPayload struct {
	SID  string  `json:"sid"`
	Ch   string  `json:"ch"`
	Type string  `json:"type"`
	PKs  []int64 `json:"pks"`
}

// Dispatch memproses satu notifikasi (diekspor untuk test unit tanpa DB).
func (h *Hub) Dispatch(channel, payload string) {
	var p eventPayload
	if err := json.Unmarshal([]byte(payload), &p); err != nil {
		h.Log.Warn("hub: payload notify tidak valid", "channel", channel, "err", err)
		return
	}
	switch channel {
	case ChanSearchEvents:
		if p.SID == "" {
			return
		}
		h.MarkStatsDirty(p.SID)
		done := p.Type == "done"
		progress := p.Type == "progress" || done || len(p.PKs) > 0
		h.forSID(p.SID, func(s *Sub) { s.add(p.PKs, nil, progress, done, false) })
	case ChanPostUpdates:
		if len(p.PKs) == 0 {
			return
		}
		h.markAllStatsDirty()
		h.forAll(func(s *Sub) { s.add(nil, p.PKs, false, false, false) })
	}
}

func (h *Hub) listenLoop(ctx context.Context) {
	backoff := 500 * time.Millisecond
	first := true
	for ctx.Err() == nil {
		err := h.listenOnce(ctx, &first)
		if ctx.Err() != nil {
			return
		}
		h.Log.Warn("hub: koneksi LISTEN terputus, menyambung ulang", "err", err, "tunggu", backoff.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
		// setelah sambung ulang, minta rekonsiliasi agar notifikasi yang terlewat tertangkap
		h.forAll(func(s *Sub) { s.add(nil, nil, true, false, true) })
	}
}

func (h *Hub) listenOnce(ctx context.Context, first *bool) error {
	pc, err := h.DB.Acquire(ctx)
	if err != nil {
		return err
	}
	// Koneksi berstatus LISTEN tidak dikembalikan ke pool: dibajak lalu ditutup.
	conn := pc.Hijack()
	defer func() {
		cctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = conn.Close(cctx)
		cancel()
	}()
	if _, err := conn.Exec(ctx, "LISTEN "+ChanSearchEvents+"; LISTEN "+ChanPostUpdates); err != nil {
		return err
	}
	if *first {
		*first = false
		close(h.listening)
	}
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		h.Dispatch(n.Channel, n.Payload)
	}
}

func (h *Hub) pollLoop(ctx context.Context) {
	t := time.NewTicker(h.PollEvery)
	defer t.Stop()
	lastRec := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		rec := time.Since(lastRec) >= h.ReconcileEvery
		if rec {
			lastRec = time.Now()
		}
		h.mu.Lock()
		sids := make([]string, 0, len(h.subs))
		for sid := range h.subs {
			sids = append(sids, sid)
		}
		h.mu.Unlock()
		for _, sid := range sids {
			if err := h.pollSession(ctx, sid, rec); err != nil && !errors.Is(err, context.Canceled) {
				h.Log.Warn("hub: polling sesi gagal", "sid", sid, "err", err)
			}
		}
	}
}

// pollSession mencari run_items baru sejak cursor (dengan tumpang-tindih 10 s karena first_seen_at
// = waktu mulai transaksi, bukan waktu commit). Duplikat disaring per koneksi.
func (h *Hub) pollSession(ctx context.Context, sid string, reconcile bool) error {
	h.mu.Lock()
	cur, ok := h.cursors[sid]
	h.mu.Unlock()
	if !ok {
		return nil
	}
	qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rows, err := h.DB.Query(qctx, `
SELECT ri.post_pk, ri.first_seen_at FROM run_items ri
JOIN collection_runs cr ON cr.id = ri.run_id
WHERE cr.search_session_id = $1 AND ri.first_seen_at > $2
ORDER BY ri.first_seen_at LIMIT 500`, sid, cur.Add(-10*time.Second))
	if err != nil {
		return err
	}
	defer rows.Close()
	var pks []int64
	maxT := cur
	for rows.Next() {
		var pk int64
		var at time.Time
		if err := rows.Scan(&pk, &at); err != nil {
			return err
		}
		pks = append(pks, pk)
		if at.After(maxT) {
			maxT = at
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	h.mu.Lock()
	if _, ok := h.cursors[sid]; ok {
		h.cursors[sid] = maxT
	}
	h.mu.Unlock()
	if maxT.After(cur) {
		h.MarkStatsDirty(sid)
	}
	h.forSID(sid, func(s *Sub) { s.add(pks, nil, true, false, reconcile) })
	return nil
}

// ---- cache stats per sesi ----

// MarkStatsDirty menandai stats sesi perlu dihitung ulang.
func (h *Hub) MarkStatsDirty(sid string) {
	h.statsMu.Lock()
	if e := h.stats[sid]; e != nil {
		e.mu.Lock()
		e.dirty = true
		e.mu.Unlock()
	}
	h.statsMu.Unlock()
}

func (h *Hub) markAllStatsDirty() {
	h.statsMu.Lock()
	for _, e := range h.stats {
		e.mu.Lock()
		e.dirty = true
		e.mu.Unlock()
	}
	h.statsMu.Unlock()
}

// StatsJSON mengembalikan JSON stats sesi dari cache; dihitung ulang paling sering tiap 2 detik
// dan hanya bila ditandai berubah (atau cache kosong).
func (h *Hub) StatsJSON(ctx context.Context, sid string, compute func(context.Context, string) ([]byte, error)) ([]byte, error) {
	h.statsMu.Lock()
	e := h.stats[sid]
	if e == nil {
		e = &statsEntry{dirty: true}
		h.stats[sid] = e
	}
	if len(h.stats) > 64 { // buang entri lama tanpa pelanggan
		h.mu.Lock()
		for k := range h.stats {
			if _, ok := h.subs[k]; !ok && k != sid {
				delete(h.stats, k)
			}
		}
		h.mu.Unlock()
	}
	h.statsMu.Unlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.json != nil && (!e.dirty || time.Since(e.at) < 2*time.Second) {
		return e.json, nil
	}
	b, err := compute(ctx, sid)
	if err != nil {
		if e.json != nil {
			return e.json, nil
		}
		return nil, err
	}
	e.json, e.at, e.dirty = b, time.Now(), false
	return b, nil
}

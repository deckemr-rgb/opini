package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Kanal NOTIFY Postgres yang didengarkan hub.
const (
	ChanSearchEvents = "search_events"
	ChanPostUpdates  = "post_updates"
)

// Pending kumpulan perubahan yang menunggu diproses satu koneksi SSE (sudah di-coalesce).
type Pending struct {
	New        []int64 // post_pk baru di sesi (bisa sudah terkirim; penyaringan di koneksi)
	Updated    []int64 // post_pk yang diperbarui (enrich/thumbs/sentimen)
	Progress   bool    // status run berubah
	Done       bool    // sesi selesai
	Reconcile  bool    // rekonsiliasi penuh (jaring pengaman 15 s)
	RefreshAll bool    // set pembaruan meluap: kirim ulang semua kartu yang tampil
	Stats      bool    // hitung stats latar (RequestStats) selesai: ambil dari cache (CachedStats)
}

// Sub pelanggan satu sesi. Hub tidak pernah memblokir: perubahan digabung di bawah mutex dan
// sinyal dikirim non-blocking ke C (kapasitas 1).
type Sub struct {
	SID string
	C   chan struct{}

	mu         sync.Mutex
	newPKs     map[int64]struct{}
	updPKs     map[int64]struct{}
	progress   bool
	done       bool
	reconcile  bool
	refreshAll bool
	stats      bool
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
			// pembaruan yang meluap tidak dibuang diam-diam: koneksi mengirim ulang semua kartu tampil
			s.reconcile = true
			s.refreshAll = true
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

// addStats menandai hasil hitung stats latar siap.
func (s *Sub) addStats() {
	s.mu.Lock()
	s.stats = true
	s.mu.Unlock()
	s.signal()
}

// Take mengambil dan mengosongkan perubahan tertunda.
func (s *Sub) Take() Pending {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := Pending{Progress: s.progress, Done: s.done, Reconcile: s.reconcile, RefreshAll: s.refreshAll, Stats: s.stats}
	for pk := range s.newPKs {
		p.New = append(p.New, pk)
	}
	for pk := range s.updPKs {
		p.Updated = append(p.Updated, pk)
	}
	clear(s.newPKs)
	clear(s.updPKs)
	s.progress, s.done, s.reconcile, s.refreshAll, s.stats = false, false, false, false, false
	return p
}

// Parameter polling run_items (kursor keyset).
const (
	pollOverlap    = 10 * time.Second // first_seen_at = waktu mulai transaksi, bukan commit → jendela tumpang-tindih
	pollPageSize   = 500              // baris per halaman keyset
	pollMaxPages   = 20               // halaman maks per putaran (sisanya diteruskan putaran berikut)
	finalPollEvery = 30 * time.Second // sesi final tanpa perubahan: polling jarang
)

// pollState kursor polling satu sesi. Hanya disentuh goroutine pollLoop (dibuat di Subscribe di bawah mu).
type pollState struct {
	at      time.Time           // first_seen_at baris terakhir yang DIPROSES
	pk      int64               // post_pk baris terakhir yang diproses (pemutus seri)
	seen    map[int64]time.Time // pk yang sudah disebar dalam jendela tumpang-tindih
	version string              // sidik status run (berubah → sinyal progress)
	final   bool                // sesi sudah tidak berjalan
	polled  time.Time           // waktu polling terakhir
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
	cursors map[string]*pollState

	statsMu sync.Mutex
	stats   map[string]*statsEntry

	// goroutine hitung stats latar (RequestStats): ctx dibatalkan Close, statsWG ditunggu Close.
	bgMu     sync.Mutex
	bgCtx    context.Context
	bgCancel context.CancelFunc
	bgClosed bool
	statsWG  sync.WaitGroup

	startOnce sync.Once
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	listening chan struct{} // ditutup saat LISTEN pertama aktif (untuk test)

	shutMu sync.Mutex
	shut   map[*http.Server]chan struct{}
}

type statsEntry struct {
	comp  sync.Mutex // single-flight perhitungan (tidak pernah dipegang saat menandai kotor)
	mu    sync.Mutex // melindungi json/at/dirty/running/again*; hanya dipegang sebentar
	json  []byte
	at    time.Time
	dirty bool
	// hitung latar (RequestStats): satu goroutine per sesi; permintaan selama berjalan digabung.
	running    bool
	again      bool
	againForce bool
}

// NewHub membuat hub (belum berjalan; panggil Start).
func NewHub(db *pgxpool.Pool, log *slog.Logger) *Hub {
	if log == nil {
		log = slog.Default()
	}
	return &Hub{DB: db, Log: log, subs: map[string]map[*Sub]struct{}{}, cursors: map[string]*pollState{},
		stats: map[string]*statsEntry{}, listening: make(chan struct{}), shut: map[*http.Server]chan struct{}{}}
}

// Start menjalankan goroutine LISTEN dan polling (sekali). ctx sebaiknya context server: dibatalkan
// saat shutdown sehingga goroutine berhenti sebelum pool ditutup.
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

// Close menghentikan hub dan menunggu goroutine selesai (aman dipanggil berulang).
func (h *Hub) Close() {
	h.startOnce.Do(func() {}) // Start setelah Close tidak lagi menyalakan goroutine
	if h.cancel != nil {
		h.cancel()
	}
	h.bgMu.Lock()
	h.bgClosed = true
	if h.bgCancel != nil {
		h.bgCancel()
	}
	h.bgMu.Unlock()
	h.wg.Wait()
	h.statsWG.Wait()
}

// ShutdownSignal kanal yang ditutup saat http.Server yang melayani r memulai Shutdown. Kait
// RegisterOnShutdown dipasang sekali per server dan sekaligus menutup hub (goroutine LISTEN/polling
// berhenti sebelum pool ditutup). Koneksi SSE memilih kanal ini agar Shutdown tidak menunggu.
// nil (tidak pernah siap) bila request tidak dilayani http.Server.
func (h *Hub) ShutdownSignal(r *http.Request) <-chan struct{} {
	srv, _ := r.Context().Value(http.ServerContextKey).(*http.Server)
	if srv == nil {
		return nil
	}
	h.shutMu.Lock()
	defer h.shutMu.Unlock()
	if ch, ok := h.shut[srv]; ok {
		return ch
	}
	ch := make(chan struct{})
	h.shut[srv] = ch
	srv.RegisterOnShutdown(func() {
		close(ch)
		h.Close()
	})
	return ch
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
		h.cursors[sid] = &pollState{at: time.Now(), pk: -1, seen: map[int64]time.Time{}}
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

// runItemKey kunci keyset run_items: (first_seen_at, post_pk).
type runItemKey struct {
	At time.Time
	PK int64
}

func (k runItemKey) after(o runItemKey) bool {
	return k.At.After(o.At) || (k.At.Equal(o.At) && k.PK > o.PK)
}

// scanRunItems membaca run_items sesi dengan kunci > from, berhalaman keyset (urut first_seen_at,
// post_pk) sampai habis atau pollMaxPages halaman. fn dipanggil per baris (pk bisa berulang bila
// post masuk lewat beberapa run). Mengembalikan kunci baris terakhir yang diproses (= from bila kosong).
func scanRunItems(ctx context.Context, db *pgxpool.Pool, sid string, from runItemKey, fn func(runItemKey)) (runItemKey, error) {
	last := from
	for page := 0; page < pollMaxPages; page++ {
		rows, err := db.Query(ctx, `
SELECT ri.first_seen_at, ri.post_pk FROM run_items ri
JOIN collection_runs cr ON cr.id = ri.run_id
WHERE cr.search_session_id = $1::uuid AND (ri.first_seen_at, ri.post_pk) > ($2, $3)
ORDER BY ri.first_seen_at, ri.post_pk LIMIT $4`, sid, last.At, last.PK, pollPageSize)
		if err != nil {
			return last, fmt.Errorf("baca run_items: %w", err)
		}
		n := 0
		for rows.Next() {
			var k runItemKey
			if err := rows.Scan(&k.At, &k.PK); err != nil {
				rows.Close()
				return last, fmt.Errorf("scan run_items: %w", err)
			}
			n++
			last = k
			fn(k)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return last, fmt.Errorf("baca run_items: %w", err)
		}
		if n < pollPageSize {
			break
		}
	}
	return last, nil
}

// runVersion sidik status run sesi (status/jumlah per run) + status sesi.
func (h *Hub) runVersion(ctx context.Context, sid string) (version, status string, err error) {
	err = h.DB.QueryRow(ctx, `
SELECT s.status, COALESCE(md5(string_agg(cr.id::text || ':' || cr.status || ':' || cr.items_found::text, ',' ORDER BY cr.id)), '')
FROM search_sessions s LEFT JOIN collection_runs cr ON cr.search_session_id = s.id
WHERE s.id = $1::uuid GROUP BY s.status`, sid).Scan(&status, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "hilang", nil // sesi dihapus: diperlakukan final
	}
	if err != nil {
		return "", "", fmt.Errorf("versi run: %w", err)
	}
	return version, status, nil
}

// pollSession jaring pengaman bila NOTIFY hilang: membaca run_items baru sejak kursor (dengan
// tumpang-tindih 10 s karena first_seen_at = waktu mulai transaksi, bukan commit; pk yang sudah
// disebar dalam jendela itu tidak disebar ulang) dan memeriksa sidik status run. Sinyal progress
// hanya dikirim bila ada pk baru atau status run berubah. Sesi final tanpa perubahan dipolling
// tiap 30 s saja.
func (h *Hub) pollSession(ctx context.Context, sid string, reconcile bool) error {
	h.mu.Lock()
	st := h.cursors[sid]
	h.mu.Unlock()
	if st == nil {
		return nil
	}
	if st.final && time.Since(st.polled) < finalPollEvery {
		return nil
	}
	st.polled = time.Now()
	qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	ver, status, err := h.runVersion(qctx, sid)
	if err != nil {
		return err
	}
	progress := ver != st.version
	st.version = ver
	if progress {
		h.MarkStatsDirty(sid)
	}
	st.final = status != "berjalan"

	cur := runItemKey{At: st.at, PK: st.pk}
	var pks []int64
	last, err := scanRunItems(qctx, h.DB, sid, runItemKey{At: st.at.Add(-pollOverlap), PK: -1}, func(k runItemKey) {
		if _, ok := st.seen[k.PK]; ok {
			return
		}
		st.seen[k.PK] = k.At
		pks = append(pks, k.PK)
	})
	if last.after(cur) {
		st.at, st.pk = last.At, last.PK
	}
	cut := st.at.Add(-2 * pollOverlap)
	for pk, at := range st.seen {
		if at.Before(cut) {
			delete(st.seen, pk)
		}
	}
	if err != nil {
		return err
	}
	if len(pks) > 0 {
		h.MarkStatsDirty(sid)
		progress = true
		st.final = false // item masih berdatangan
	}
	if !progress && !reconcile {
		return nil
	}
	h.forSID(sid, func(s *Sub) { s.add(pks, nil, progress, false, reconcile) })
	return nil
}

// ---- cache stats per sesi (satu-satunya lapis cache; ComputeStats tidak dipakai di jalur live) ----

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
// dan hanya bila ditandai berubah (atau cache kosong). force melewati throttle 2 detik (mis. saat
// sesi selesai) tetapi tetap memakai cache yang tidak kotor. stale = true bila yang dikembalikan
// adalah cache yang masih kotor (pemanggil sebaiknya mencoba lagi nanti).
func (h *Hub) StatsJSON(ctx context.Context, sid string, force bool, compute func(context.Context, string) ([]byte, error)) (b []byte, stale bool, err error) {
	e := h.statsEntry(sid)
	e.comp.Lock()
	defer e.comp.Unlock()
	e.mu.Lock()
	if e.json != nil && (!e.dirty || (!force && time.Since(e.at) < 2*time.Second)) {
		b, stale = e.json, e.dirty
		e.mu.Unlock()
		return b, stale, nil
	}
	// tanda kotor dihapus SEBELUM menghitung: perubahan yang datang selama perhitungan menandainya lagi
	e.dirty = false
	e.mu.Unlock()

	out, err := compute(ctx, sid)

	e.mu.Lock()
	defer e.mu.Unlock()
	if err != nil {
		e.dirty = true
		if e.json != nil {
			return e.json, true, nil
		}
		return nil, true, err
	}
	e.json, e.at = out, time.Now()
	return out, e.dirty, nil
}

// statsEntry entri cache stats sesi (dibuat bila belum ada). Lewat maxStatsEntries entri, entri tanpa
// pelanggan dibuang — KECUALI entri yang goroutine hitung latarnya (RequestStats) masih berjalan: membuangnya
// menghilangkan tanda running sehingga RequestStats berikutnya membuat entri baru dan goroutine kedua
// untuk sesi yang sama (hitung berat ganda; hasil goroutine lama ditulis ke entri yatim).
func (h *Hub) statsEntry(sid string) *statsEntry {
	h.statsMu.Lock()
	defer h.statsMu.Unlock()
	e := h.stats[sid]
	if e == nil {
		e = &statsEntry{dirty: true}
		h.stats[sid] = e
	}
	if len(h.stats) > maxStatsEntries {
		h.mu.Lock()
		for k, x := range h.stats {
			if _, ok := h.subs[k]; ok || k == sid {
				continue
			}
			x.mu.Lock()
			busy := x.running
			x.mu.Unlock()
			if !busy {
				delete(h.stats, k)
			}
		}
		h.mu.Unlock()
	}
	return e
}

// maxStatsEntries batas lunak entri cache stats sebelum entri sesi tanpa pelanggan dipangkas.
const maxStatsEntries = 64

// CachedStats JSON stats sesi dari cache TANPA menghitung (nil bila belum pernah berhasil dihitung).
// stale = cache masih kotor (sudah ada perubahan sejak dihitung).
func (h *Hub) CachedStats(sid string) (b []byte, stale bool) {
	e := h.statsEntry(sid)
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.json, e.dirty || e.json == nil
}

// statsContextLocked ctx goroutine hitung latar (nil bila hub sudah ditutup). Dipanggil di bawah bgMu.
func (h *Hub) statsContextLocked() context.Context {
	if h.bgClosed {
		return nil
	}
	if h.bgCtx == nil {
		h.bgCtx, h.bgCancel = context.WithCancel(context.Background())
	}
	return h.bgCtx
}

// RequestStats meminta stats sesi dihitung ulang di goroutine hub (satu per sesi, review M1 r2
// F/P-10): TIDAK PERNAH memblokir pemanggil (loop SSE tetap melayani kartu baru & heartbeat selama
// hitung berat). Throttle/force sama dengan StatsJSON. Permintaan saat hitung masih berjalan digabung
// menjadi satu putaran lagi setelahnya. Selesai tiap putaran, semua pelanggan sesi diberi sinyal
// Pending.Stats dan mengambil hasilnya lewat CachedStats.
func (h *Hub) RequestStats(sid string, force bool, compute func(context.Context, string) ([]byte, error)) {
	e := h.statsEntry(sid)
	e.mu.Lock()
	if e.running {
		e.again = true
		e.againForce = e.againForce || force
		e.mu.Unlock()
		return
	}
	e.running = true
	e.mu.Unlock()

	h.bgMu.Lock()
	ctx := h.statsContextLocked()
	if ctx != nil {
		h.statsWG.Add(1)
	}
	h.bgMu.Unlock()
	if ctx == nil { // hub ditutup
		e.mu.Lock()
		e.running = false
		e.mu.Unlock()
		return
	}
	go func() {
		defer h.statsWG.Done()
		for {
			if _, _, err := h.StatsJSON(ctx, sid, force, compute); err != nil && ctx.Err() == nil {
				h.Log.Warn("hub: hitung stats", "sid", sid, "err", err)
			}
			h.forSID(sid, func(s *Sub) { s.addStats() })
			e.mu.Lock()
			if !e.again || ctx.Err() != nil {
				e.running, e.again, e.againForce = false, false, false
				e.mu.Unlock()
				return
			}
			force = e.againForce
			e.again, e.againForce = false, false
			e.mu.Unlock()
		}
	}()
}

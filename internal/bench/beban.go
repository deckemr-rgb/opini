package bench

// Pembangkit beban (M0b(6) puncak RAM, M0b(7) uji berkelanjutan): membuat sesi pencarian NYATA lewat HTTP
// pada instans uji `opini serve --with-worker` (login → POST /api/search JSON → SSE /api/search/{id}/stream
// sampai event `done`), menurut jadwal (ledakan awal + sesi baru tiap interval, campuran mode Cepat/Riset),
// sambil mencatat antrean River berkala. Di akhir: status sesi, error rate per collector, antrean tersisa.
// DB yang diberikan HARUS DB uji (pemanggil memeriksa dengan checkTestDB).

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// LoadSpec satu jenis sesi dalam rencana bergilir.
type LoadSpec struct {
	Mode     string   `json:"mode"`  // cepat | riset
	Range    string   `json:"range"` // 24h | 7d | 30d
	Channels []string `json:"channels"`
}

// ParseLoadPlan "cepat:7d,riset:7d,cepat:24h" (kanal sama untuk semua) → []LoadSpec.
func ParseLoadPlan(s string, channels []string) ([]LoadSpec, error) {
	var out []LoadSpec
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		mode, rng, _ := strings.Cut(part, ":")
		mode = strings.ToLower(strings.TrimSpace(mode))
		if mode != "cepat" && mode != "riset" {
			return nil, fmt.Errorf("rencana %q: mode harus cepat atau riset", part)
		}
		rng = strings.TrimSpace(rng)
		if rng == "" {
			rng = "7d"
		}
		if !slices.Contains([]string{"24h", "7d", "30d"}, rng) {
			return nil, fmt.Errorf("rencana %q: rentang harus 24h, 7d, atau 30d", part)
		}
		out = append(out, LoadSpec{Mode: mode, Range: rng, Channels: slices.Clone(channels)})
	}
	if len(out) == 0 {
		return nil, errors.New("rencana sesi kosong")
	}
	return out, nil
}

// LoadConfig parameter pembangkit beban.
type LoadConfig struct {
	Base       string          // http://127.0.0.1:<port> instans uji
	User, Pass string          // pengguna instans uji
	Duration   time.Duration   // lama fase pembuatan sesi
	Burst      int             // sesi yang dibuat sekaligus di awal (M0b(6))
	Every      []time.Duration // jeda antar-sesi setelah ledakan, bergilir (mis. 2m,3m,2m30s); kosong = tanpa sesi lanjutan
	Plan       []LoadSpec      // jenis sesi bergilir
	Queries    []string        // kata kunci bergilir
	SSEMax     time.Duration   // batas satu koneksi SSE (default 20 menit)
	QueueEvery time.Duration   // jarak sampel antrean River (default 30 s)
	Drain      time.Duration   // setelah Duration: tunggu SSE terbuka selesai paling lama selama ini
	Log        io.Writer       // progres (baris teks)
	QueueCSV   io.Writer       // CSV antrean River berkala (boleh nil)
}

// SessionResult satu sesi beban.
type SessionResult struct {
	ID           string         `json:"id"`
	Seq          int            `json:"seq"`
	Query        string         `json:"query"`
	Mode         string         `json:"mode"`
	Range        string         `json:"range"`
	StartMin     float64        `json:"start_min"`     // menit sejak mulai
	CreateMS     float64        `json:"create_ms"`     // latensi POST /api/search
	FirstItemsS  float64        `json:"first_items_s"` // detik sampai event items-* pertama (0 = tidak ada)
	DoneS        float64        `json:"done_s"`        // detik sampai event done (0 = tidak sampai)
	DoneStatus   string         `json:"done_status"`   // status di event done
	DoneTotal    int64          `json:"done_total"`    // total item di event done
	Events       map[string]int `json:"events"`        // jumlah event SSE per nama (items-* digabung per kanal)
	ChannelError []string       `json:"channel_error"` // pesan event channel_error
	Err          string         `json:"err,omitempty"` // galat pembuatan/stream
}

// QueueCount jumlah job River per antrean+state.
type QueueCount struct {
	Queue string `json:"queue"`
	State string `json:"state"`
	N     int64  `json:"n"`
}

// CollectorStat run per collector di DB uji.
type CollectorStat struct {
	Collector string         `json:"collector"`
	Runs      int            `json:"runs"`
	Status    map[string]int `json:"status"`
	Items     int64          `json:"items_found"`
	ErrRate   float64        `json:"error_rate"` // (gagal+ratelimit) / run yang sudah berakhir
	TopErrors []string       `json:"top_errors"`
}

// LoadResult hasil keseluruhan.
type LoadResult struct {
	Started       time.Time        `json:"started"`
	Seconds       float64          `json:"seconds"`
	Sessions      []SessionResult  `json:"sessions"`
	HealthFail    int              `json:"health_fail"` // /healthz gagal selama uji
	HealthOK      int              `json:"health_ok"`
	QueueEnd      []QueueCount     `json:"queue_end"`           // tepat saat Duration habis
	QueueDrained  []QueueCount     `json:"queue_drained"`       // setelah Drain
	QueueMaxAvail map[string]int64 `json:"queue_max_available"` // puncak available+retryable+scheduled per antrean selama uji
	JobsByKind    []KindState      `json:"jobs_by_kind"`
	Collectors    []CollectorStat  `json:"collectors"`
	SessionState  map[string]int   `json:"session_status"`
	Posts         map[string]int64 `json:"posts"`
	Labels        int64            `json:"labels_sentiment"`
	ImgCache      map[string]int64 `json:"img_cache"`
}

// KindState job River per kind+state (akhir uji).
type KindState struct {
	Kind  string `json:"kind"`
	State string `json:"state"`
	N     int64  `json:"n"`
}

// loadClient klien HTTP dengan cookie sesi + token CSRF.
type loadClient struct {
	base string
	hc   *http.Client
	csrf string
}

var csrfInputRe = regexp.MustCompile(`name="csrf"\s+value="([^"]+)"`)

// extractCSRF token CSRF dari HTML halaman (input tersembunyi name="csrf").
func extractCSRF(page string) (string, error) {
	m := csrfInputRe.FindStringSubmatch(page)
	if m == nil {
		return "", errors.New("token csrf tidak ditemukan di halaman")
	}
	return html.UnescapeString(m[1]), nil
}

func newLoadClient(ctx context.Context, base, user, pass string) (*loadClient, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	c := &loadClient{base: strings.TrimRight(base, "/"), hc: &http.Client{Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	page, err := c.get(ctx, "/login")
	if err != nil {
		return nil, fmt.Errorf("halaman login: %w", err)
	}
	pre, err := extractCSRF(page)
	if err != nil {
		return nil, fmt.Errorf("halaman login: %w", err)
	}
	form := url.Values{"username": {user}, "password": {pass}, "csrf": {pre}, "next": {"/pencarian"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/login", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("login: %w", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		return nil, fmt.Errorf("login ditolak: HTTP %d", resp.StatusCode)
	}
	page, err = c.get(ctx, "/pencarian")
	if err != nil {
		return nil, fmt.Errorf("halaman pencarian: %w", err)
	}
	if c.csrf, err = extractCSRF(page); err != nil {
		return nil, fmt.Errorf("halaman pencarian: %w", err)
	}
	return c, nil
}

func (c *loadClient) get(ctx context.Context, path string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s: HTTP %d", path, resp.StatusCode)
	}
	return string(b), nil
}

// create POST /api/search (JSON) → id sesi.
func (c *loadClient) create(ctx context.Context, q string, sp LoadSpec) (string, error) {
	body, _ := json.Marshal(map[string]any{"query": q, "channels": sp.Channels, "mode": sp.Mode, "range": sp.Range})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/api/search", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", c.csrf)
	resp, err := c.hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("POST /api/search: HTTP %d: %s", resp.StatusCode, oneLine(string(b)))
	}
	var out struct {
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(b, &out); err != nil || out.SessionID == "" {
		return "", fmt.Errorf("respons pembuatan sesi tidak dikenal: %s", oneLine(string(b)))
	}
	return out.SessionID, nil
}

// sseEvent satu event SSE.
type sseEvent struct {
	Name string
	Data string
}

// readSSE mengurai stream SSE dan memanggil fn per event; berhenti bila fn mengembalikan false.
func readSSE(r io.Reader, fn func(sseEvent) bool) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	var ev sseEvent
	var data []string
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if ev.Name != "" || len(data) > 0 {
				ev.Data = strings.Join(data, "\n")
				if ev.Name == "" {
					ev.Name = "message"
				}
				if !fn(ev) {
					return nil
				}
			}
			ev, data = sseEvent{}, nil
		case strings.HasPrefix(line, ":"):
		case strings.HasPrefix(line, "event:"):
			ev.Name = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	return sc.Err()
}

// stream membaca SSE sesi sampai done / batas waktu; mengisi res.
func (c *loadClient) stream(ctx context.Context, res *SessionResult, max time.Duration, t0 time.Time) {
	sctx, cancel := context.WithTimeout(ctx, max)
	defer cancel()
	req, err := http.NewRequestWithContext(sctx, http.MethodGet, c.base+"/api/search/"+res.ID+"/stream", nil)
	if err != nil {
		res.Err = err.Error()
		return
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.hc.Do(req)
	if err != nil {
		res.Err = "sse: " + err.Error()
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		res.Err = fmt.Sprintf("sse: HTTP %d", resp.StatusCode)
		return
	}
	res.Events = map[string]int{}
	err = readSSE(resp.Body, func(ev sseEvent) bool {
		res.Events[ev.Name]++
		el := time.Since(t0).Seconds()
		switch {
		case strings.HasPrefix(ev.Name, "items-"):
			if res.FirstItemsS == 0 {
				res.FirstItemsS = el
			}
		case ev.Name == "channel_error":
			var m map[string]string
			if json.Unmarshal([]byte(ev.Data), &m) == nil {
				res.ChannelError = append(res.ChannelError, m["channel"]+": "+oneLine(m["message"]))
			}
		case ev.Name == "done":
			var d struct {
				Status string `json:"status"`
				Total  int64  `json:"total"`
			}
			_ = json.Unmarshal([]byte(ev.Data), &d)
			res.DoneS, res.DoneStatus, res.DoneTotal = el, d.Status, d.Total
			return false
		}
		return true
	})
	if res.DoneS == 0 {
		switch {
		case errors.Is(sctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil:
			res.Err = fmt.Sprintf("sse: belum done setelah %s", max)
		case ctx.Err() != nil:
			res.Err = "sse: dihentikan di akhir uji sebelum done"
		case err != nil:
			res.Err = "sse: " + err.Error()
		default:
			res.Err = "sse: stream ditutup sebelum done"
		}
	}
}

// RunLoad menjalankan pembangkit beban. pool = DB uji (statistik antrean & akhir).
func RunLoad(ctx context.Context, cfg LoadConfig, pool *pgxpool.Pool) (*LoadResult, error) {
	if len(cfg.Plan) == 0 || len(cfg.Queries) == 0 {
		return nil, errors.New("rencana dan kata kunci wajib diisi")
	}
	if cfg.SSEMax <= 0 {
		cfg.SSEMax = 20 * time.Minute
	}
	if cfg.QueueEvery <= 0 {
		cfg.QueueEvery = 30 * time.Second
	}
	if cfg.Log == nil {
		cfg.Log = io.Discard
	}
	say := func(format string, a ...any) {
		fmt.Fprintf(cfg.Log, time.Now().Format("15:04:05")+" "+format+"\n", a...)
	}
	cl, err := newLoadClient(ctx, cfg.Base, cfg.User, cfg.Pass)
	if err != nil {
		return nil, err
	}
	t0 := time.Now()
	res := &LoadResult{Started: t0, QueueMaxAvail: map[string]int64{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	// streamCtx hidup sampai akhir Drain; runCtx = fase pembuatan sesi.
	streamCtx, stopStreams := context.WithCancel(ctx)
	defer stopStreams()
	runCtx, stopRun := context.WithTimeout(ctx, cfg.Duration)
	defer stopRun()

	var qw *csv.Writer
	if cfg.QueueCSV != nil {
		qw = csv.NewWriter(cfg.QueueCSV)
		_ = qw.Write([]string{"ts", "t_s", "queue", "state", "n"})
	}
	sampleQueue := func() []QueueCount {
		qc, err := riverCounts(ctx, pool)
		if err != nil {
			say("antrean: %v", err)
			return nil
		}
		now := time.Now()
		avail := map[string]int64{}
		for _, q := range qc {
			if q.State == "available" || q.State == "retryable" || q.State == "scheduled" {
				avail[q.Queue] += q.N
			}
			if qw != nil {
				_ = qw.Write([]string{now.Format(time.RFC3339), strconv.FormatFloat(now.Sub(t0).Seconds(), 'f', 0, 64), q.Queue, q.State, strconv.FormatInt(q.N, 10)})
			}
		}
		if qw != nil {
			qw.Flush()
		}
		mu.Lock()
		for q, n := range avail {
			res.QueueMaxAvail[q] = max(res.QueueMaxAvail[q], n)
		}
		mu.Unlock()
		return qc
	}
	// sampler antrean + health probe sampai akhir Drain
	bgDone := make(chan struct{})
	go func() {
		defer close(bgDone)
		qt := time.NewTicker(cfg.QueueEvery)
		ht := time.NewTicker(10 * time.Second)
		defer qt.Stop()
		defer ht.Stop()
		sampleQueue()
		for {
			select {
			case <-streamCtx.Done():
				return
			case <-qt.C:
				sampleQueue()
			case <-ht.C:
				hctx, cancel := context.WithTimeout(streamCtx, 5*time.Second)
				_, err := cl.get(hctx, "/healthz")
				cancel()
				mu.Lock()
				if err != nil && streamCtx.Err() == nil {
					res.HealthFail++
					mu.Unlock()
					say("healthz GAGAL: %v", err)
				} else {
					res.HealthOK++
					mu.Unlock()
				}
			}
		}
	}()

	seq := 0
	launch := func() {
		sp := cfg.Plan[seq%len(cfg.Plan)]
		q := cfg.Queries[seq%len(cfg.Queries)]
		seq++
		sr := SessionResult{Seq: seq, Query: q, Mode: sp.Mode, Range: sp.Range, StartMin: time.Since(t0).Minutes()}
		ts := time.Now()
		id, err := cl.create(runCtx, q, sp)
		sr.CreateMS = float64(time.Since(ts).Microseconds()) / 1000
		if err != nil {
			sr.Err = "buat sesi: " + err.Error()
			say("sesi #%d %s %q GAGAL dibuat: %v", seq, sp.Mode, q, err)
			mu.Lock()
			res.Sessions = append(res.Sessions, sr)
			mu.Unlock()
			return
		}
		sr.ID = id
		say("sesi #%d %s/%s %q dibuat: %s (%.0f ms)", seq, sp.Mode, sp.Range, q, id, sr.CreateMS)
		wg.Add(1)
		go func(sr SessionResult) {
			defer wg.Done()
			cl.stream(streamCtx, &sr, cfg.SSEMax, ts)
			if sr.DoneS > 0 {
				say("sesi #%d done %s total=%d dalam %.0f s (item pertama %.1f s)", sr.Seq, sr.DoneStatus, sr.DoneTotal, sr.DoneS, sr.FirstItemsS)
			} else {
				say("sesi #%d tanpa done: %s", sr.Seq, sr.Err)
			}
			mu.Lock()
			res.Sessions = append(res.Sessions, sr)
			mu.Unlock()
		}(sr)
	}
	for range max(cfg.Burst, 0) {
		launch()
	}
	if len(cfg.Every) > 0 {
		for i := 0; ; i++ {
			select {
			case <-runCtx.Done():
			case <-time.After(cfg.Every[i%len(cfg.Every)]):
				launch()
				continue
			}
			break
		}
	} else {
		<-runCtx.Done()
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	say("fase pembuatan sesi selesai (%s); antrean akhir diukur", cfg.Duration)
	res.QueueEnd = sampleQueue()
	if cfg.Drain > 0 {
		say("menunggu SSE terbuka selesai, paling lama %s", cfg.Drain)
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(cfg.Drain):
		case <-ctx.Done():
		}
	}
	stopStreams()
	wg.Wait()
	<-bgDone
	res.QueueDrained = sampleQueue()
	res.Seconds = time.Since(t0).Seconds()
	sort.Slice(res.Sessions, func(i, j int) bool { return res.Sessions[i].Seq < res.Sessions[j].Seq })
	if err := finalStats(ctx, pool, res); err != nil {
		return res, err
	}
	return res, nil
}

func riverCounts(ctx context.Context, pool *pgxpool.Pool) ([]QueueCount, error) {
	rows, err := pool.Query(ctx, `SELECT queue, state::text, count(*) FROM river_job GROUP BY 1, 2 ORDER BY 1, 2`)
	if err != nil {
		return nil, fmt.Errorf("hitung river_job: %w", err)
	}
	defer rows.Close()
	var out []QueueCount
	for rows.Next() {
		var q QueueCount
		if err := rows.Scan(&q.Queue, &q.State, &q.N); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// ErrorRate (gagal + ratelimit) / run yang sudah berakhir (selesai+gagal+ratelimit+jeda).
func ErrorRate(status map[string]int) float64 {
	ended := status["selesai"] + status["gagal"] + status["ratelimit"] + status["jeda"]
	if ended == 0 {
		return 0
	}
	return float64(status["gagal"]+status["ratelimit"]) / float64(ended)
}

func finalStats(ctx context.Context, pool *pgxpool.Pool, res *LoadResult) error {
	rows, err := pool.Query(ctx, `SELECT collector, status, count(*), coalesce(sum(items_found), 0) FROM collection_runs
		WHERE search_session_id IS NOT NULL GROUP BY 1, 2 ORDER BY 1, 2`)
	if err != nil {
		return fmt.Errorf("statistik collector: %w", err)
	}
	byCol := map[string]*CollectorStat{}
	var order []string
	for rows.Next() {
		var col, st string
		var n int
		var items int64
		if err := rows.Scan(&col, &st, &n, &items); err != nil {
			rows.Close()
			return err
		}
		cs, ok := byCol[col]
		if !ok {
			cs = &CollectorStat{Collector: col, Status: map[string]int{}}
			byCol[col] = cs
			order = append(order, col)
		}
		cs.Runs += n
		cs.Status[st] += n
		cs.Items += items
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, col := range order {
		cs := byCol[col]
		cs.ErrRate = ErrorRate(cs.Status)
		er, err := pool.Query(ctx, `SELECT coalesce(error_code, '') || ': ' || left(regexp_replace(coalesce(error_msg, ''), 'https?://[^ "]+', '<url>', 'g'), 160), count(*)
			FROM collection_runs WHERE collector = $1 AND status IN ('gagal','ratelimit') AND search_session_id IS NOT NULL
			GROUP BY 1 ORDER BY 2 DESC LIMIT 3`, col)
		if err != nil {
			return fmt.Errorf("galat collector: %w", err)
		}
		for er.Next() {
			var msg string
			var n int
			if er.Scan(&msg, &n) == nil {
				cs.TopErrors = append(cs.TopErrors, fmt.Sprintf("%d× %s", n, oneLine(msg)))
			}
		}
		er.Close()
		res.Collectors = append(res.Collectors, *cs)
	}
	res.SessionState = map[string]int{}
	if err := scanMap(ctx, pool, `SELECT mode || '/' || status, count(*) FROM search_sessions GROUP BY 1`, func(k string, n int64) {
		res.SessionState[k] = int(n)
	}); err != nil {
		return err
	}
	res.Posts = map[string]int64{}
	if err := scanMap(ctx, pool, `SELECT platform, count(*) FROM posts GROUP BY 1`, func(k string, n int64) { res.Posts[k] = n }); err != nil {
		return err
	}
	res.ImgCache = map[string]int64{}
	if err := scanMap(ctx, pool, `SELECT status, count(*) FROM img_cache GROUP BY 1`, func(k string, n int64) { res.ImgCache[k] = n }); err != nil {
		return err
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM labels WHERE task = 'sentiment'`).Scan(&res.Labels); err != nil {
		return fmt.Errorf("hitung label: %w", err)
	}
	kr, err := pool.Query(ctx, `SELECT kind, state::text, count(*) FROM river_job GROUP BY 1, 2 ORDER BY 1, 2`)
	if err != nil {
		return fmt.Errorf("job per kind: %w", err)
	}
	defer kr.Close()
	for kr.Next() {
		var k KindState
		if err := kr.Scan(&k.Kind, &k.State, &k.N); err != nil {
			return err
		}
		res.JobsByKind = append(res.JobsByKind, k)
	}
	return kr.Err()
}

func scanMap(ctx context.Context, pool *pgxpool.Pool, sql string, fn func(string, int64)) error {
	rows, err := pool.Query(ctx, sql)
	if err != nil {
		return fmt.Errorf("%s: %w", oneLine(sql), err)
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var n int64
		if err := rows.Scan(&k, &n); err != nil {
			return err
		}
		fn(k, n)
	}
	return rows.Err()
}

// WriteLoadSummary ringkasan teks (sesi, collector, antrean).
func WriteLoadSummary(w io.Writer, r *LoadResult) error {
	var b strings.Builder
	fmt.Fprintf(&b, "BEBAN mulai %s durasi %.0f s, healthz ok=%d gagal=%d\n", r.Started.Format("2006-01-02 15:04:05"), r.Seconds, r.HealthOK, r.HealthFail)
	fmt.Fprintln(&b, "seq\tmnt\tmode\trentang\tkueri\tbuat_ms\titem1_s\tdone_s\tstatus\ttotal\tgalat")
	for _, s := range r.Sessions {
		fmt.Fprintf(&b, "%d\t%.1f\t%s\t%s\t%s\t%.0f\t%.1f\t%.0f\t%s\t%d\t%s\n", s.Seq, s.StartMin, s.Mode, s.Range, s.Query,
			s.CreateMS, s.FirstItemsS, s.DoneS, s.DoneStatus, s.DoneTotal, s.Err)
	}
	fmt.Fprintln(&b, "collector\truns\tstatus\titem\terror_rate\tgalat teratas")
	for _, c := range r.Collectors {
		keys := make([]string, 0, len(c.Status))
		for k := range c.Status {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var st []string
		for _, k := range keys {
			st = append(st, fmt.Sprintf("%s=%d", k, c.Status[k]))
		}
		fmt.Fprintf(&b, "%s\t%d\t%s\t%d\t%.1f%%\t%s\n", c.Collector, c.Runs, strings.Join(st, ","), c.Items, c.ErrRate*100, strings.Join(c.TopErrors, " | "))
	}
	q := func(title string, qs []QueueCount) {
		fmt.Fprintf(&b, "%s:", title)
		for _, x := range qs {
			if x.State != "completed" {
				fmt.Fprintf(&b, " %s/%s=%d", x.Queue, x.State, x.N)
			}
		}
		fmt.Fprintln(&b)
	}
	q("antrean saat durasi habis (selain completed)", r.QueueEnd)
	q("antrean setelah drain (selain completed)", r.QueueDrained)
	fmt.Fprintf(&b, "puncak available+retryable+scheduled per antrean: %v\n", r.QueueMaxAvail)
	fmt.Fprintf(&b, "sesi: %v; post: %v; label sentimen: %d; img_cache: %v\n", r.SessionState, r.Posts, r.Labels, r.ImgCache)
	_, err := io.WriteString(w, b.String())
	return err
}

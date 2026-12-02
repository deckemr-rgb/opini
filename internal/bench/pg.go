package bench

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/geo"
	"github.com/opini-riset/opini/internal/ingest"
	"github.com/opini-riset/opini/internal/pseudo"
)

// Bench Postgres M0b(5): muat N post sintetis ke DB UJI lalu ukur throughput upsert (jalur ingest
// sungguhan), waktu muat massal (COPY), ukuran tabel/indeks, dan latensi FTS Explorer.
//
// Urutan: (1) muat massal N−UpsertN post lewat COPY (baris dihitung dengan fungsi ingest yang sama:
// NormalizeText, Signature, StoredURLs, geoparse, ExtractLinks, enkripsi penulis + HMAC scope);
// (2) ANALYZE; (3) UpsertN post lewat ingest.Upsert dalam transaksi 25 item seperti jobs.ingestBatch —
// diukur di atas tabel yang sudah berisi muatan massal (kondisi tunak, bukan tabel kosong);
// (4) ulang-upsert ReupsertN post (jalur UPDATE); (5) VACUUM ANALYZE; (6) ukuran; (7) FTS.

// PGParams mengatur bench Postgres.
type PGParams struct {
	N           int // total post (massal + ingest)
	UpsertN     int // post yang lewat ingest.Upsert (bagian dari N)
	ReupsertN   int // post ingest yang di-upsert ulang (jalur UPDATE)
	IngestBatch int // item per transaksi ingest (25 = jobs.batchSize)
	CopyBatch   int // post per transaksi COPY (= satu sesi pencarian sintetis)
	Workers     int // goroutine penyiap baris massal (0 = min(6, NumCPU−1))
	Gen         GenParams
	FTSRuns     int // putaran FTS: putaran 1 = dingin, sisanya hangat
	Queries     []string
	RowsSQL     string // kueri kartu Explorer (search.ExplorerSQL)
	CountSQL    string // kueri total Explorer
	// ExecMode mode eksekusi pgx kueri Explorer, sama dengan halaman (search.ExplorerExecMode);
	// 0 = bawaan pool (statement di-cache).
	ExecMode pgx.QueryExecMode
	PageSize int
	SkipLoad bool // hanya ukuran + FTS pada data yang sudah ada
	// AddToExisting: tambahkan post sintetis ke DB uji yang sudah berisi (mis. pelengkap koleksi nyata
	// untuk uji terima M3). Hanya jalur ingest (UpsertN = N, tanpa COPY massal yang memakai id run sendiri).
	AddToExisting bool
}

// Validate memeriksa parameter.
func (p *PGParams) Validate() error {
	if p.IngestBatch <= 0 {
		p.IngestBatch = 25
	}
	if p.CopyBatch <= 0 {
		p.CopyBatch = 2000
	}
	if p.Workers <= 0 {
		p.Workers = max(1, min(6, runtime.NumCPU()-1))
	}
	if p.FTSRuns <= 0 {
		p.FTSRuns = 5
	}
	if p.PageSize <= 0 {
		p.PageSize = 100
	}
	if len(p.Queries) == 0 {
		p.Queries = FTSQueries
	}
	if p.RowsSQL == "" || p.CountSQL == "" {
		return errors.New("bench pg: kueri Explorer kosong")
	}
	if p.SkipLoad {
		return nil
	}
	if p.N <= 0 {
		return errors.New("bench pg: --n harus > 0")
	}
	if p.UpsertN < 0 || p.UpsertN > p.N {
		return errors.New("bench pg: --upsert harus 0..n")
	}
	if p.ReupsertN < 0 || p.ReupsertN > p.UpsertN {
		return errors.New("bench pg: --reupsert harus 0..upsert")
	}
	if p.AddToExisting && p.UpsertN != p.N {
		return errors.New("bench pg: --tambah hanya untuk jalur ingest (--upsert = --n)")
	}
	return nil
}

// Dist ringkasan latensi (ms).
type Dist struct {
	N   int     `json:"n"`
	P50 float64 `json:"p50_ms"`
	P95 float64 `json:"p95_ms"`
	Max float64 `json:"max_ms"`
}

func distOf(d []time.Duration) Dist {
	if len(d) == 0 {
		return Dist{}
	}
	s := append([]time.Duration(nil), d...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	q := func(f float64) float64 {
		return float64(s[int(f*float64(len(s)-1)+0.5)].Microseconds()) / 1000
	}
	return Dist{N: len(s), P50: q(0.5), P95: q(0.95), Max: float64(s[len(s)-1].Microseconds()) / 1000}
}

// PhaseResult hasil satu fase tulis.
type PhaseResult struct {
	Posts       int     `json:"posts"`
	Seconds     float64 `json:"seconds"`
	PostsPerSec float64 `json:"posts_per_sec"`
	DBSeconds   float64 `json:"db_seconds,omitempty"` // massal: waktu di transaksi COPY saja
	Batch       Dist    `json:"batch"`                // latensi per transaksi
}

// RelSize ukuran satu tabel.
type RelSize struct {
	Name       string `json:"name"`
	Rows       int64  `json:"rows"`
	TotalBytes int64  `json:"total_bytes"` // pg_total_relation_size (heap+TOAST+indeks)
	HeapBytes  int64  `json:"heap_bytes"`  // pg_relation_size
	ToastBytes int64  `json:"toast_bytes"`
	IndexBytes int64  `json:"index_bytes"` // pg_indexes_size
}

// IdxSize ukuran satu indeks.
type IdxSize struct {
	Name   string `json:"name"`
	Table  string `json:"table"`
	Method string `json:"method"`
	Bytes  int64  `json:"bytes"`
}

// FTSQuery hasil per kueri.
type FTSQuery struct {
	Q        string  `json:"q"`
	Hits     int64   `json:"hits"`
	ColdMS   float64 `json:"cold_ms"`     // kartu + total, putaran 1
	WarmP50  float64 `json:"warm_p50_ms"` // kartu + total, median putaran hangat
	RowsCold float64 `json:"rows_cold_ms"`
	CntCold  float64 `json:"count_cold_ms"`
}

// FTSResult ringkasan FTS.
type FTSResult struct {
	Queries   int        `json:"queries"`
	Runs      int        `json:"runs"`
	ColdRows  Dist       `json:"cold_rows"`
	ColdCount Dist       `json:"cold_count"`
	ColdTotal Dist       `json:"cold_total"`
	WarmRows  Dist       `json:"warm_rows"`
	WarmCount Dist       `json:"warm_count"`
	WarmTotal Dist       `json:"warm_total"`
	PerQuery  []FTSQuery `json:"per_query"`
	Slowest   string     `json:"slowest_q"`
	Plan      string     `json:"plan,omitempty"` // EXPLAIN (ANALYZE, BUFFERS) kueri total terlambat (hangat)
}

// PGResult hasil bench Postgres.
type PGResult struct {
	Server       map[string]string `json:"server"`
	RTT          Dist              `json:"rtt_select1"` // latensi pulang-pergi klien→Postgres (200× SELECT 1)
	Params       map[string]any    `json:"params"`
	Bulk         *PhaseResult      `json:"bulk,omitempty"`
	Analyze1Sec  float64           `json:"analyze_after_bulk_sec,omitempty"`
	Upsert       *PhaseResult      `json:"upsert,omitempty"`
	Reupsert     *PhaseResult      `json:"reupsert,omitempty"`
	VacuumSec    float64           `json:"vacuum_analyze_sec,omitempty"`
	DBBytes      int64             `json:"db_bytes"`
	Tables       []RelSize         `json:"tables"`
	Indexes      []IdxSize         `json:"indexes"`
	PlatformRows map[string]int64  `json:"platform_rows"`
	FTS          FTSResult         `json:"fts"`
}

// Tabel yang diukur ukurannya.
var sizeTables = []string{"posts", "post_versions", "run_items", "post_regions", "post_metrics", "post_links",
	"authors_private", "survey_authors", "collection_runs", "search_sessions", "img_cache", "scope_keys", "embeddings"}

// RunPG menjalankan seluruh bench pada pool (DB UJI yang sudah dimigrasi).
func RunPG(ctx context.Context, pool *pgxpool.Pool, keys *pseudo.Keys, p PGParams, log *slog.Logger) (PGResult, error) {
	if err := p.Validate(); err != nil {
		return PGResult{}, err
	}
	if log == nil {
		log = slog.Default()
	}
	res := PGResult{Server: map[string]string{}, Params: map[string]any{
		"fts_runs": p.FTSRuns, "queries": len(p.Queries), "skip_load": p.SkipLoad,
	}}
	if !p.SkipLoad {
		for k, v := range map[string]any{"n": p.N, "upsert": p.UpsertN, "reupsert": p.ReupsertN, "ingest_batch": p.IngestBatch,
			"copy_batch": p.CopyBatch, "workers": p.Workers, "seed": p.Gen.Seed} {
			res.Params[k] = v
		}
	}
	for _, s := range []string{"server_version", "shared_buffers", "work_mem", "effective_cache_size", "maintenance_work_mem", "max_wal_size"} {
		var v string
		if err := pool.QueryRow(ctx, "SELECT current_setting($1)", s).Scan(&v); err == nil {
			res.Server[s] = v
		}
	}
	var vv string
	if err := pool.QueryRow(ctx, `SELECT extversion FROM pg_extension WHERE extname = 'vector'`).Scan(&vv); err == nil {
		res.Server["pgvector"] = vv
	}
	// RTT: jalur ingest melakukan ~10 perintah SQL per item, jadi throughput-nya dibatasi latensi ini
	// (Docker Desktop meneruskan port 127.0.0.1 → VM WSL2).
	var rtt []time.Duration
	for k := 0; k < 200; k++ {
		t0 := time.Now()
		if _, err := pool.Exec(ctx, `SELECT 1`); err != nil {
			return res, fmt.Errorf("ukur rtt: %w", err)
		}
		rtt = append(rtt, time.Since(t0))
	}
	res.RTT = distOf(rtt)

	if !p.SkipLoad {
		var n int64
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM posts`).Scan(&n); err != nil {
			return res, fmt.Errorf("hitung posts: %w", err)
		}
		if n > 0 && !p.AddToExisting {
			return res, fmt.Errorf("bench pg: DB uji sudah berisi %d post; pakai container baru atau --skip-load", n)
		}
		bulkN := p.N - p.UpsertN
		if bulkN > 0 {
			log.Info("muat massal mulai", "post", bulkN, "batch", p.CopyBatch, "workers", p.Workers)
			b, err := bulkLoad(ctx, pool, keys, p, 0, bulkN, log)
			if err != nil {
				return res, err
			}
			res.Bulk = &b
			t0 := time.Now()
			if _, err := pool.Exec(ctx, `ANALYZE`); err != nil {
				return res, fmt.Errorf("analyze: %w", err)
			}
			res.Analyze1Sec = time.Since(t0).Seconds()
		}
		if p.UpsertN > 0 {
			log.Info("upsert jalur ingest mulai", "post", p.UpsertN, "batch", p.IngestBatch)
			u, err := ingestPhase(ctx, pool, keys, p, bulkN, p.N, false, log)
			if err != nil {
				return res, err
			}
			res.Upsert = &u
		}
		if p.ReupsertN > 0 {
			log.Info("ulang-upsert (jalur update) mulai", "post", p.ReupsertN)
			u, err := ingestPhase(ctx, pool, keys, p, bulkN, bulkN+p.ReupsertN, true, log)
			if err != nil {
				return res, err
			}
			res.Reupsert = &u
		}
		t0 := time.Now()
		if _, err := pool.Exec(ctx, `VACUUM (ANALYZE)`); err != nil {
			return res, fmt.Errorf("vacuum analyze: %w", err)
		}
		res.VacuumSec = time.Since(t0).Seconds()
	}

	if err := measureSizes(ctx, pool, &res); err != nil {
		return res, err
	}
	fts, err := runFTS(ctx, pool, p, log)
	if err != nil {
		return res, err
	}
	res.FTS = fts
	return res, nil
}

// ---------- muat massal ----------

type authorRef struct {
	row      int // indeks baris di posts
	platform string
	a        collect.Author
}

type bulkBatch struct {
	no       int
	postRows [][]any
	authors  []authorRef
	versions [][]any
	metrics  [][]any
	links    [][]any
	regions  [][]any
	items    [][]any
	imgs     [][]any
	runs     map[string]int64 // platform → run id
	firstAt  time.Time
	lastAt   time.Time
	prepDur  time.Duration
}

// platformIdx untuk id run yang deterministik.
var platformIdx = func() map[string]int64 {
	m := map[string]int64{}
	for i, s := range PlatformShare {
		m[s.Platform] = int64(i)
	}
	return m
}()

const runsPerBatch = 16

func batchSessionID(seed uint64, no int) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("bench-sesi:%d:%d", seed, no)))
	h[6] = (h[6] & 0x0f) | 0x40
	h[8] = (h[8] & 0x3f) | 0x80
	x := hex.EncodeToString(h[:16])
	return x[:8] + "-" + x[8:12] + "-" + x[12:16] + "-" + x[16:20] + "-" + x[20:32]
}

func sha256b(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

func nz(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// prepBatch menyiapkan baris COPY untuk indeks [from,to) — kolom diturunkan persis seperti ingest.Upsert.
func prepBatch(p PGParams, no, from, to int, runBase int64) (*bulkBatch, error) {
	t0 := time.Now()
	g := p.Gen.withDefaults()
	b := &bulkBatch{no: no, runs: map[string]int64{}}
	rank := map[string]int{}
	gz := geo.Default()
	for i := from; i < to; i++ {
		it := GenPost(g, i)
		pk := int64(i + 1)
		runID, ok := b.runs[it.Platform]
		if !ok {
			runID = runBase + int64(no)*runsPerBatch + platformIdx[it.Platform] + 1
			b.runs[it.Platform] = runID
		}
		rank[it.Platform]++
		textNorm := ingest.NormalizeText(it.Text)
		var contentHash []byte
		var minhash []int64
		if textNorm != "" {
			contentHash = sha256b(textNorm)
			minhash = ingest.Signature(textNorm)
		}
		outlet := it.Outlet
		if outlet == "" && it.Platform == collect.News {
			outlet = ingest.DomainOf(it.URL)
		}
		src, pub, canon := ingest.StoredURLs(it)
		img := ingest.ImageOf(it)
		metrics := "{}"
		if len(it.Metrics) > 0 {
			mb, err := json.Marshal(it.Metrics)
			if err != nil {
				return nil, fmt.Errorf("marshal metrik: %w", err)
			}
			metrics = string(mb)
		}
		origin := it.TextOrigin
		if origin == "" {
			origin = "post"
		}
		collected := it.CreatedAt.Add(time.Duration(i%129600) * time.Second)
		if end := g.End; collected.After(end) {
			collected = end
		}
		if b.firstAt.IsZero() || collected.Before(b.firstAt) {
			b.firstAt = collected
		}
		if collected.After(b.lastAt) {
			b.lastAt = collected
		}
		var dur any
		if it.DurationS > 0 {
			dur = it.DurationS
		}
		row := len(b.postRows)
		b.postRows = append(b.postRows, []any{pk, it.Platform, it.NativeID, src, pub, nz(canon), true, nil, nz(outlet),
			nz(strings.TrimSpace(it.Title)), it.Text, textNorm, origin, nz(it.Lang), it.CreatedAt, it.CreatedAtPrecision,
			collected, contentHash, minhash, nz(img), nz(ingest.ImageHash(img)), dur, metrics, it.Collector})
		if h := strings.TrimPrefix(strings.TrimSpace(it.Author.Handle), "@"); h != "" {
			b.authors = append(b.authors, authorRef{row: row, platform: it.Platform, a: it.Author})
		}
		if it.Text != "" {
			b.versions = append(b.versions, []any{pk, sha256b(it.Text), it.Text, collected, runID})
		}
		if len(it.Metrics) > 0 {
			b.metrics = append(b.metrics, []any{pk, collected, metrics})
		}
		seenL := map[string]bool{}
		for _, l := range ingest.ExtractLinks(it.Text) {
			if seenL[l.URL] {
				continue
			}
			seenL[l.URL] = true
			b.links = append(b.links, []any{pk, l.URL, nz(l.Canonical), l.Domain, l.Kind, nz(l.VideoID), l.Resolved})
		}
		seenR := map[string]bool{}
		for _, m := range gz.Find(it.Title + " . " + it.Text) {
			if seenR[m.Code] {
				continue
			}
			seenR[m.Code] = true
			b.regions = append(b.regions, []any{pk, m.Code, "teks", m.Confidence})
		}
		mt := "keyword_match"
		if i%10 == 0 {
			mt = "weak_match"
		}
		b.items = append(b.items, []any{runID, pk, int32(rank[it.Platform]), mt, nil, collected})
		if img != "" {
			b.imgs = append(b.imgs, []any{ingest.ImageHash(img), img, "ok", int32(20000 + i%90000), collected, collected, it.Platform})
		}
	}
	b.prepDur = time.Since(t0)
	return b, nil
}

var postCols = []string{"post_pk", "platform", "native_id", "source_url", "url_public", "canonical_url", "url_resolved",
	"author_pk", "outlet", "title", "text", "text_norm", "text_origin", "lang", "created_at", "created_at_precision",
	"first_collected_at", "content_hash", "minhash", "image_url", "image_hash", "duration_s", "metrics", "collector"}

type authorWriter struct {
	keys *pseudo.Keys
	pks  map[string]int64 // platform|lookup-hex → author_pk
	next int64
}

func bulkLoad(ctx context.Context, pool *pgxpool.Pool, keys *pseudo.Keys, p PGParams, from, to int, log *slog.Logger) (PhaseResult, error) {
	var runBase, authorBase int64
	if err := pool.QueryRow(ctx, `SELECT COALESCE(max(id),0) FROM collection_runs`).Scan(&runBase); err != nil {
		return PhaseResult{}, fmt.Errorf("max run: %w", err)
	}
	if err := pool.QueryRow(ctx, `SELECT COALESCE(max(author_pk),0) FROM authors_private`).Scan(&authorBase); err != nil {
		return PhaseResult{}, fmt.Errorf("max author: %w", err)
	}
	type job struct{ no, from, to int }
	nb := (to - from + p.CopyBatch - 1) / p.CopyBatch
	jobs := make(chan job)
	out := make(chan *bulkBatch, p.Workers)
	gctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var prepErr error
	var errOnce sync.Once
	for w := 0; w < p.Workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				b, err := prepBatch(p, j.no, j.from, j.to, runBase)
				if err != nil {
					errOnce.Do(func() { prepErr = err; cancel() })
					return
				}
				select {
				case out <- b:
				case <-gctx.Done():
					return
				}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for k := 0; k < nb; k++ {
			lo := from + k*p.CopyBatch
			select {
			case jobs <- job{k, lo, min(lo+p.CopyBatch, to)}:
			case <-gctx.Done():
				return
			}
		}
	}()
	go func() { wg.Wait(); close(out) }()

	aw := &authorWriter{keys: keys, pks: map[string]int64{}, next: authorBase}
	var lat []time.Duration
	var dbDur, prepSum time.Duration
	start := time.Now()
	done := 0
	lastLog := start
	var maxRun int64
	for b := range out {
		t0 := time.Now()
		if err := writeBatch(gctx, pool, aw, p, b); err != nil {
			cancel()
			for range out { // kuras kanal agar goroutine penyiap berhenti
			}
			return PhaseResult{}, fmt.Errorf("batch massal %d: %w", b.no, err)
		}
		d := time.Since(t0)
		lat = append(lat, d)
		dbDur += d
		prepSum += b.prepDur
		done += len(b.postRows)
		for _, id := range b.runs {
			maxRun = max(maxRun, id)
		}
		if time.Since(lastLog) > 15*time.Second {
			el := time.Since(start).Seconds()
			log.Info("muat massal", "post", done, "dari", to-from, "post_per_detik", int(float64(done)/el))
			lastLog = time.Now()
		}
	}
	if prepErr != nil {
		return PhaseResult{}, fmt.Errorf("siapkan batch: %w", prepErr)
	}
	if err := ctx.Err(); err != nil {
		return PhaseResult{}, err
	}
	el := time.Since(start)
	// sinkronkan sequence dengan id eksplisit
	for _, q := range []string{
		`SELECT setval(pg_get_serial_sequence('posts','post_pk'), GREATEST((SELECT max(post_pk) FROM posts), 1))`,
		`SELECT setval(pg_get_serial_sequence('authors_private','author_pk'), GREATEST((SELECT max(author_pk) FROM authors_private), 1))`,
		`SELECT setval(pg_get_serial_sequence('collection_runs','id'), GREATEST((SELECT max(id) FROM collection_runs), 1))`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			return PhaseResult{}, fmt.Errorf("setval: %w", err)
		}
	}
	log.Info("muat massal selesai", "post", done, "detik", el.Seconds(), "waktu_db", dbDur.Seconds(), "waktu_siap_total_cpu", prepSum.Seconds())
	r := PhaseResult{Posts: done, Seconds: el.Seconds(), DBSeconds: dbDur.Seconds(), Batch: distOf(lat)}
	if el > 0 {
		r.PostsPerSec = float64(done) / el.Seconds()
	}
	return r, nil
}

func copyRows(ctx context.Context, tx pgx.Tx, table string, cols []string, rows [][]any) error {
	if len(rows) == 0 {
		return nil
	}
	n, err := tx.CopyFrom(ctx, pgx.Identifier{table}, cols, pgx.CopyFromRows(rows))
	if err != nil {
		return fmt.Errorf("copy %s: %w", table, err)
	}
	if int(n) != len(rows) {
		return fmt.Errorf("copy %s: %d dari %d baris", table, n, len(rows))
	}
	return nil
}

// writeBatch menulis satu batch dalam satu transaksi: sesi + run, penulis baru, survey_authors, post & anaknya.
func writeBatch(ctx context.Context, pool *pgxpool.Pool, aw *authorWriter, p PGParams, b *bulkBatch) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	sid := batchSessionID(p.Gen.Seed, b.no)
	q := FTSQueries[b.no%len(FTSQueries)]
	if _, err := tx.Exec(ctx, `INSERT INTO search_sessions (id, query, channels, since, until, mode, status, created_at, finished_at)
		VALUES ($1,$2,$3,$4,$5,'cepat','selesai',$4,$5)`, sid, q, platformsOf(b.runs), b.firstAt, b.lastAt); err != nil {
		return fmt.Errorf("sesi: %w", err)
	}
	var runRows [][]any
	for pf, id := range b.runs {
		runRows = append(runRows, []any{id, sid, q, pf, b.firstAt, b.lastAt, "bench", "selesai", b.firstAt, b.lastAt})
	}
	if err := copyRows(ctx, tx, "collection_runs", []string{"id", "search_session_id", "query_text", "platform", "since", "until",
		"collector", "status", "started_at", "finished_at"}, runRows); err != nil {
		return err
	}
	scope := "session:" + sid
	sk, err := aw.keys.ScopeKey(ctx, tx, scope)
	if err != nil {
		return fmt.Errorf("kunci scope: %w", err)
	}
	var newAuthors, scopeRows [][]any
	inScope := map[int64]bool{}
	for _, ar := range b.authors {
		h := strings.TrimPrefix(strings.TrimSpace(ar.a.Handle), "@")
		lookup := aw.keys.Lookup(ar.platform, h)
		key := ar.platform + "|" + hex.EncodeToString(lookup)
		pk, ok := aw.pks[key]
		if !ok {
			aw.next++
			pk = aw.next
			aw.pks[key] = pk
			hEnc, err := aw.keys.SealString(h)
			if err != nil {
				return fmt.Errorf("enkripsi handle: %w", err)
			}
			nEnc, err := aw.keys.SealString(ar.a.Name)
			if err != nil {
				return fmt.Errorf("enkripsi nama: %w", err)
			}
			uEnc, err := aw.keys.SealString(ar.a.URL)
			if err != nil {
				return fmt.Errorf("enkripsi url: %w", err)
			}
			lEnc, err := aw.keys.SealString(ar.a.Location)
			if err != nil {
				return fmt.Errorf("enkripsi lokasi: %w", err)
			}
			newAuthors = append(newAuthors, []any{pk, ar.platform, hEnc, lookup, uEnc, lEnc, nEnc, nz(ingest.FollowersBucket(ar.a.Followers)), b.firstAt, b.lastAt})
		}
		b.postRows[ar.row][7] = pk
		if !inScope[pk] {
			inScope[pk] = true
			scopeRows = append(scopeRows, []any{scope, pk, pseudo.AuthorHash(sk, ar.platform, h)})
		}
	}
	if err := copyRows(ctx, tx, "authors_private", []string{"author_pk", "platform", "handle_enc", "handle_lookup", "profile_url_enc",
		"location_text_enc", "display_name_enc", "followers_bucket", "first_seen", "last_seen"}, newAuthors); err != nil {
		return err
	}
	if err := copyRows(ctx, tx, "survey_authors", []string{"scope_id", "author_pk", "author_hash"}, scopeRows); err != nil {
		return err
	}
	if err := copyRows(ctx, tx, "posts", postCols, b.postRows); err != nil {
		return err
	}
	if err := copyRows(ctx, tx, "post_versions", []string{"post_pk", "text_hash", "text", "observed_at", "run_id"}, b.versions); err != nil {
		return err
	}
	if err := copyRows(ctx, tx, "post_metrics", []string{"post_pk", "observed_at", "metrics"}, b.metrics); err != nil {
		return err
	}
	if err := copyRows(ctx, tx, "post_links", []string{"post_pk", "url", "canonical_url", "domain", "kind", "video_id", "resolved"}, b.links); err != nil {
		return err
	}
	if err := copyRows(ctx, tx, "post_regions", []string{"post_pk", "region_code", "metode", "confidence"}, b.regions); err != nil {
		return err
	}
	if err := copyRows(ctx, tx, "run_items", []string{"run_id", "post_pk", "rank", "match_type", "matched_variant", "first_seen_at"}, b.items); err != nil {
		return err
	}
	if err := copyRows(ctx, tx, "img_cache", []string{"hash", "url", "status", "bytes", "fetched_at", "last_access", "platform"}, b.imgs); err != nil {
		return err
	}
	for pf, id := range b.runs {
		if _, err := tx.Exec(ctx, `UPDATE collection_runs SET items_found = (SELECT count(*) FROM run_items WHERE run_id = $1),
			items_new = (SELECT count(*) FROM run_items WHERE run_id = $1) WHERE id = $1`, id); err != nil {
			return fmt.Errorf("hitungan run %s: %w", pf, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func platformsOf(m map[string]int64) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ---------- jalur ingest ----------

// ingestPhase meng-upsert post [from,to) lewat ingest.Upsert, IngestBatch item per transaksi, mengikuti
// jobs.ingestBatch (Upsert per item + UPDATE hitungan run + SELECT info post). Enqueue job lanjutan River
// (thumbs/enrich) tidak termasuk. update=true: metrik diubah agar jalur UPDATE + post_metrics baru teruji.
func ingestPhase(ctx context.Context, pool *pgxpool.Pool, keys *pseudo.Keys, p PGParams, from, to int, update bool, log *slog.Logger) (PhaseResult, error) {
	g := p.Gen.withDefaults()
	type runKey struct {
		sess int
		pf   string
	}
	runs := map[runKey]int64{}
	sids := map[int]string{}
	var lat []time.Duration
	start := time.Now()
	lastLog := start
	done := 0
	// sesi sintetis per CopyBatch post (sama dengan muat massal); run per platform di dalam sesi
	for lo := from; lo < to; {
		sess := lo / p.CopyBatch
		hi := min(to, (sess+1)*p.CopyBatch)
		sid, ok := sids[sess]
		if !ok {
			sid = batchSessionID(p.Gen.Seed, sess)
			q := FTSQueries[sess%len(FTSQueries)]
			if _, err := pool.Exec(ctx, `INSERT INTO search_sessions (id, query, mode, status) VALUES ($1,$2,'cepat','selesai')
				ON CONFLICT (id) DO NOTHING`, sid, q); err != nil {
				return PhaseResult{}, fmt.Errorf("sesi ingest: %w", err)
			}
			sids[sess] = sid
		}
		scope := "session:" + sid
		terms := strings.Fields(strings.ReplaceAll(FTSQueries[sess%len(FTSQueries)], `"`, ""))
		items := make([]collect.RawItem, 0, hi-lo)
		for i := lo; i < hi; i++ {
			it := GenPost(g, i)
			if update {
				for k := range it.Metrics {
					it.Metrics[k] += 7
				}
			}
			items = append(items, it)
		}
		// kelompokkan per platform → run
		byPF := map[string][]collect.RawItem{}
		var order []string
		for _, it := range items {
			if _, ok := byPF[it.Platform]; !ok {
				order = append(order, it.Platform)
			}
			byPF[it.Platform] = append(byPF[it.Platform], it)
		}
		for _, pf := range order {
			rk := runKey{sess, pf}
			runID, ok := runs[rk]
			if !ok {
				if err := pool.QueryRow(ctx, `INSERT INTO collection_runs (search_session_id, query_text, platform, collector, status, started_at)
					VALUES ($1,$2,$3,'bench','berjalan',now()) RETURNING id`, sid, FTSQueries[sess%len(FTSQueries)], pf).Scan(&runID); err != nil {
					return PhaseResult{}, fmt.Errorf("run ingest: %w", err)
				}
				runs[rk] = runID
			}
			list := byPF[pf]
			for off := 0; off < len(list); off += p.IngestBatch {
				batch := list[off:min(off+p.IngestBatch, len(list))]
				t0 := time.Now()
				if err := ingestTx(ctx, pool, keys, scope, runID, off, batch, terms); err != nil {
					return PhaseResult{}, err
				}
				lat = append(lat, time.Since(t0))
				done += len(batch)
			}
		}
		if time.Since(lastLog) > 15*time.Second {
			log.Info("upsert ingest", "post", done, "dari", to-from, "post_per_detik", int(float64(done)/time.Since(start).Seconds()))
			lastLog = time.Now()
		}
		lo = hi
	}
	el := time.Since(start)
	r := PhaseResult{Posts: done, Seconds: el.Seconds(), Batch: distOf(lat)}
	if el > 0 {
		r.PostsPerSec = float64(done) / el.Seconds()
	}
	log.Info("upsert ingest selesai", "update", update, "post", done, "detik", el.Seconds(), "post_per_detik", r.PostsPerSec)
	return r, nil
}

func ingestTx(ctx context.Context, pool *pgxpool.Pool, keys *pseudo.Keys, scope string, runID int64, rank0 int, items []collect.RawItem, terms []string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	pks := make([]int64, 0, len(items))
	newN := 0
	for i, it := range items {
		res, err := ingest.Upsert(ctx, tx, keys, scope, it, runID, rank0+i+1, "", terms)
		if err != nil {
			return fmt.Errorf("ingest.Upsert: %w", err)
		}
		pks = append(pks, res.PostPK)
		if res.IsNew {
			newN++
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE collection_runs SET
		items_found = (SELECT count(*) FROM run_items WHERE run_id = $1),
		items_new = items_new + $2 WHERE id = $1`, runID, newN); err != nil {
		return fmt.Errorf("update hitungan run: %w", err)
	}
	rows, err := tx.Query(ctx, `SELECT post_pk, COALESCE(image_url,''), COALESCE(image_hash,''), url_resolved, platform
		FROM posts WHERE post_pk = ANY($1)`, pks)
	if err != nil {
		return fmt.Errorf("baca post batch: %w", err)
	}
	for rows.Next() {
		var pk int64
		var a, b, c string
		var ok bool
		if err := rows.Scan(&pk, &a, &b, &ok, &c); err != nil {
			rows.Close()
			return fmt.Errorf("scan post batch: %w", err)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("baca post batch: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// ---------- ukuran ----------

func measureSizes(ctx context.Context, pool *pgxpool.Pool, res *PGResult) error {
	if err := pool.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&res.DBBytes); err != nil {
		return fmt.Errorf("ukuran db: %w", err)
	}
	rows, err := pool.Query(ctx, `
SELECT c.relname, pg_total_relation_size(c.oid), pg_relation_size(c.oid),
  COALESCE(pg_total_relation_size(NULLIF(c.reltoastrelid, 0)), 0), pg_indexes_size(c.oid)
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = 'public' AND c.relkind = 'r' AND c.relname = ANY($1)
ORDER BY pg_total_relation_size(c.oid) DESC`, sizeTables)
	if err != nil {
		return fmt.Errorf("ukuran tabel: %w", err)
	}
	for rows.Next() {
		var r RelSize
		if err := rows.Scan(&r.Name, &r.TotalBytes, &r.HeapBytes, &r.ToastBytes, &r.IndexBytes); err != nil {
			rows.Close()
			return fmt.Errorf("scan ukuran: %w", err)
		}
		res.Tables = append(res.Tables, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("ukuran tabel: %w", err)
	}
	for i := range res.Tables {
		// nama tabel dari daftar tetap sizeTables (bukan input pengguna)
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+pgx.Identifier{res.Tables[i].Name}.Sanitize()).Scan(&res.Tables[i].Rows); err != nil {
			return fmt.Errorf("hitung %s: %w", res.Tables[i].Name, err)
		}
	}
	rows, err = pool.Query(ctx, `
SELECT ic.relname, t.relname, am.amname, pg_relation_size(ic.oid)
FROM pg_index i
JOIN pg_class t ON t.oid = i.indrelid
JOIN pg_class ic ON ic.oid = i.indexrelid
JOIN pg_am am ON am.oid = ic.relam
JOIN pg_namespace n ON n.oid = t.relnamespace
WHERE n.nspname = 'public' AND t.relname = ANY($1)
ORDER BY pg_relation_size(ic.oid) DESC`, sizeTables)
	if err != nil {
		return fmt.Errorf("ukuran indeks: %w", err)
	}
	for rows.Next() {
		var x IdxSize
		if err := rows.Scan(&x.Name, &x.Table, &x.Method, &x.Bytes); err != nil {
			rows.Close()
			return fmt.Errorf("scan indeks: %w", err)
		}
		res.Indexes = append(res.Indexes, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("ukuran indeks: %w", err)
	}
	res.PlatformRows = map[string]int64{}
	rows, err = pool.Query(ctx, `SELECT platform, count(*) FROM posts GROUP BY platform`)
	if err != nil {
		return fmt.Errorf("hitung per platform: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var pf string
		var n int64
		if err := rows.Scan(&pf, &n); err != nil {
			return fmt.Errorf("scan platform: %w", err)
		}
		res.PlatformRows[pf] = n
	}
	return rows.Err()
}

// ---------- FTS ----------

// args argumen kueri Explorer, diawali ExecMode bila diisi.
func (p PGParams) args(a ...any) []any {
	if p.ExecMode == 0 {
		return a
	}
	return append([]any{p.ExecMode}, a...)
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func runFTS(ctx context.Context, pool *pgxpool.Pool, p PGParams, log *slog.Logger) (FTSResult, error) {
	res := FTSResult{Queries: len(p.Queries), Runs: p.FTSRuns}
	nq := len(p.Queries)
	rowsLat := make([][]time.Duration, nq)
	cntLat := make([][]time.Duration, nq)
	hits := make([]int64, nq)
	for run := 0; run < p.FTSRuns; run++ {
		for qi, q := range p.Queries {
			t0 := time.Now()
			rows, err := pool.Query(ctx, p.RowsSQL, p.args("", "", q, "", int64(0), p.PageSize)...)
			if err != nil {
				return res, fmt.Errorf("fts kartu %q: %w", q, err)
			}
			for rows.Next() {
				if _, err := rows.Values(); err != nil {
					rows.Close()
					return res, fmt.Errorf("fts kartu %q: %w", q, err)
				}
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return res, fmt.Errorf("fts kartu %q: %w", q, err)
			}
			d1 := time.Since(t0)
			t1 := time.Now()
			if err := pool.QueryRow(ctx, p.CountSQL, p.args(int64(0), "", q, "")...).Scan(&hits[qi]); err != nil {
				return res, fmt.Errorf("fts total %q: %w", q, err)
			}
			d2 := time.Since(t1)
			rowsLat[qi] = append(rowsLat[qi], d1)
			cntLat[qi] = append(cntLat[qi], d2)
		}
		log.Info("putaran FTS selesai", "putaran", run+1, "dari", p.FTSRuns)
	}
	var cr, cc, ct, wr, wc, wt []time.Duration
	slowest, slowMS := 0, -1.0
	for qi, q := range p.Queries {
		cr = append(cr, rowsLat[qi][0])
		cc = append(cc, cntLat[qi][0])
		ct = append(ct, rowsLat[qi][0]+cntLat[qi][0])
		var tot []time.Duration
		for k := 1; k < len(rowsLat[qi]); k++ {
			wr = append(wr, rowsLat[qi][k])
			wc = append(wc, cntLat[qi][k])
			wt = append(wt, rowsLat[qi][k]+cntLat[qi][k])
			tot = append(tot, rowsLat[qi][k]+cntLat[qi][k])
		}
		fq := FTSQuery{Q: q, Hits: hits[qi], ColdMS: ms(rowsLat[qi][0] + cntLat[qi][0]), RowsCold: ms(rowsLat[qi][0]), CntCold: ms(cntLat[qi][0])}
		if len(tot) > 0 {
			fq.WarmP50 = distOf(tot).P50
		} else {
			fq.WarmP50 = fq.ColdMS
		}
		if fq.WarmP50 > slowMS {
			slowest, slowMS = qi, fq.WarmP50
		}
		res.PerQuery = append(res.PerQuery, fq)
	}
	res.ColdRows, res.ColdCount, res.ColdTotal = distOf(cr), distOf(cc), distOf(ct)
	res.WarmRows, res.WarmCount, res.WarmTotal = distOf(wr), distOf(wc), distOf(wt)
	if nq > 0 {
		res.Slowest = p.Queries[slowest]
		plan, err := explain(ctx, pool, p.CountSQL, p.args(int64(0), "", res.Slowest, "")...)
		if err != nil {
			log.Warn("explain kueri terlambat", "err", err)
		}
		res.Plan = plan
	}
	return res, nil
}

func explain(ctx context.Context, pool *pgxpool.Pool, sql string, args ...any) (string, error) {
	rows, err := pool.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS) "+sql, args...)
	if err != nil {
		return "", fmt.Errorf("explain: %w", err)
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return "", fmt.Errorf("explain scan: %w", err)
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String(), rows.Err()
}

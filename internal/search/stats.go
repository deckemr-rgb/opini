package search

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"

	"github.com/opini-riset/opini/internal/ingest"
	"github.com/opini-riset/opini/internal/isu"
)

// Sentiment proporsi label sentimen (pos/neu/neg = pecahan dari post berlabel) + jumlah pending.
type Sentiment struct {
	Pos     float64 `json:"pos"`
	Neu     float64 `json:"neu"`
	Neg     float64 `json:"neg"`
	Pending int     `json:"pending"`
}

// Pair [label, n] (serialisasi JSON sebagai array).
type Pair [2]any

// TopLink tautan paling banyak dibagikan.
type TopLink struct {
	URL    string `json:"url"`
	Title  string `json:"title"`
	Shares int    `json:"shares"`
	Img    string `json:"img,omitempty"`
}

// TopVideo video paling banyak dirujuk.
type TopVideo struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Refs  int    `json:"refs"`
	Img   string `json:"img,omitempty"`
}

// Stats bentuk PROMPT §7 + perluasan opsional (timeline_by_channel, sentiment_by_channel,
// unique_sources, engagement) yang dibaca charts.js/live.js.
type Stats struct {
	Total              int                  `json:"total"`
	ByChannel          map[string]int       `json:"by_channel"`
	Sentiment          Sentiment            `json:"sentiment"`
	SentimentByChannel map[string]Sentiment `json:"sentiment_by_channel"`
	// Emotion distribusi emosi + status ("belum_tersedia" sampai model multihead terpasang, M3).
	Emotion EmotionStats `json:"emotion"`
	// Timeline total per jam WIB: [["2026-11-30T08:00", 42], ...].
	Timeline []Pair `json:"timeline"`
	// TimelineByChannel per kanal untuk area bertumpuk: {"news": [[ts, n], ...]}.
	TimelineByChannel map[string][]Pair `json:"timeline_by_channel"`
	TopTerms          []Pair            `json:"top_terms"`
	TopHashtags       []Pair            `json:"top_hashtags"`
	TopEntities       []Pair            `json:"top_entities"`
	// TopEntitiesTyped entitas teratas beserta tipe (PER/ORG/NOR/GPE/LOC/…) untuk pewarnaan chart (M3).
	TopEntitiesTyped []TopEntity `json:"top_entities_typed"`
	// EntityCoverage pecahan post sesi yang sudah diproses NER (0–1).
	EntityCoverage float64        `json:"entity_coverage"`
	TopDomains     []Pair         `json:"top_domains"`
	TopLinks       []TopLink      `json:"top_links"`
	TopVideos      []TopVideo     `json:"top_videos"`
	Regions        map[string]int `json:"regions"`
	GeoCoverage    float64        `json:"geo_coverage"`
	// Hours [[ISODOW 1-7, jam 0-23 WIB, n], ...].
	Hours         [][3]int `json:"hours"`
	UniqueSources int      `json:"unique_sources"`
	Engagement    int64    `json:"engagement"`
	// Klaster isu (M4): isu teratas run topik global aktif untuk post sesi; IssuesPending post sesi yang
	// belum ditugaskan (menunggu embedding/penugasan centroid); IssuesActive false = belum ada run aktif.
	Issues        []isu.IssueCount `json:"issues"`
	IssuesPending int              `json:"issues_pending"`
	IssuesActive  bool             `json:"issues_active"`
}

// sessionPosts CTE: post unik sesi (run_items → collection_runs.search_session_id).
const sessionPosts = `sp AS (SELECT DISTINCT ri.post_pk FROM run_items ri
  JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = $1::uuid)`

const statsCacheTTL = 2 * time.Second

// isuStatsLimit jumlah isu teratas di stats.issues (kartu "Klaster isu").
const isuStatsLimit = 12

type cachedStats struct {
	at time.Time
	s  Stats
}

var (
	statsMu    sync.Mutex
	statsCache = map[string]cachedStats{}
	statsSF    = map[string]*sync.Mutex{}
)

// ComputeStats menghitung statistik sesi. Hasil di-cache per sesi di memori; dihitung ulang maks
// tiap 2 detik (pemanggil bersamaan untuk sesi sama menunggu satu perhitungan).
func ComputeStats(ctx context.Context, db *pgxpool.Pool, sid string) (Stats, error) {
	statsMu.Lock()
	if c, ok := statsCache[sid]; ok && time.Since(c.at) < statsCacheTTL {
		statsMu.Unlock()
		return c.s, nil
	}
	m, ok := statsSF[sid]
	if !ok {
		m = &sync.Mutex{}
		statsSF[sid] = m
	}
	statsMu.Unlock()

	m.Lock()
	defer m.Unlock()
	statsMu.Lock()
	if c, ok := statsCache[sid]; ok && time.Since(c.at) < statsCacheTTL {
		statsMu.Unlock()
		return c.s, nil
	}
	statsMu.Unlock()

	s, err := computeStats(ctx, db, sid)
	if err != nil {
		return s, err
	}
	statsMu.Lock()
	now := time.Now()
	statsCache[sid] = cachedStats{at: now, s: s}
	// buang entri basi agar peta tidak tumbuh tanpa batas
	if len(statsCache) > 64 {
		for k, v := range statsCache {
			if now.Sub(v.at) > time.Minute {
				delete(statsCache, k)
				delete(statsSF, k)
			}
		}
	}
	statsMu.Unlock()
	return s, nil
}

func sentimentClass(label string) string {
	l := strings.ToLower(strings.TrimSpace(label))
	switch {
	case strings.HasPrefix(l, "pos"):
		return "pos"
	case strings.HasPrefix(l, "neg"):
		return "neg"
	case strings.HasPrefix(l, "neu"), strings.HasPrefix(l, "net"):
		return "neu"
	}
	return ""
}

type sentCount struct{ pos, neu, neg, total int }

func (c sentCount) toSentiment() Sentiment {
	lab := c.pos + c.neu + c.neg
	s := Sentiment{Pending: max(c.total-lab, 0)}
	if lab > 0 {
		s.Pos = round3(float64(c.pos) / float64(lab))
		s.Neu = round3(float64(c.neu) / float64(lab))
		s.Neg = round3(float64(c.neg) / float64(lab))
	}
	return s
}

func round3(f float64) float64 { return float64(int(f*1000+0.5)) / 1000 }

func pairsQuery(ctx context.Context, db *pgxpool.Pool, sql string, args ...any) ([]Pair, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Pair{}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out = append(out, Pair{k, n})
	}
	return out, rows.Err()
}

// ---- R20: stats ringan untuk sesi besar ----
//
// Dulu computeStats menjalankan 10 query berurutan (masing-masing mengulang CTE sessionPosts),
// meregex teks penuh semua post sesi, dan menarik + menormalisasi 2000 teks penuh setiap hitung.
// Sekarang (keluaran identik, diuji terhadap salinan versi lama di stats_besar_test.go):
//   - Query yang selalu perlu (ringkasan, sumber unik, video, daftar post sesi + xmin, sidik
//     post_links) berjalan PARALEL dalam satu errgroup.
//   - Bagian berat (timeline, jam, domain, tautan, hashtag, istilah) di-cache per sesi dan hanya
//     dihitung ulang bila sidik sesi berubah: himpunan (post_pk, xmin) post sesi + (post_pk, url,
//     xmin) post_links-nya. xmin berubah pada SETIAP UPDATE baris, jadi post baru, enrich teks,
//     thumbnail, metrik — semuanya membatalkan cache; label sentimen tidak (ringkasan selalu dihitung).
//   - Hashtag & istilah teratas inkremental per post: hanya post baru/berubah yang teksnya diambil
//     dan diproses; kontribusi post lama dikurangkan saat post keluar jendela/berubah.

const (
	termWindowSize  = 2000 // = LIMIT 2000 versi lama
	statsSesiMax    = 8    // sesi yang cache inkrementalnya disimpan (LRU)
	statsSesiMaxIdl = 15 * time.Minute
)

// statsSesi cache inkremental satu sesi. mu memegang seluruh perhitungan (satu hitung per sesi).
type statsSesi struct {
	mu   sync.Mutex
	used time.Time

	heavyOK          bool
	fpPosts, fpLinks string
	heavy            heavyStats

	tags  map[int64]postTags // semua post sesi → hashtag (unik, sudah lower) + xmin saat diproses
	terms *termWindow
}

type postTags struct {
	xmin int64
	tags []string
}

// heavyStats bagian stats yang hanya bergantung pada posts + post_links sesi. Wilayah (post_regions)
// ikut di sini: post_regions metode 'teks' hanya ditulis ingest.Upsert dalam transaksi yang sama dengan
// UPSERT posts, jadi setiap perubahannya juga mengubah xmin post (sidik).
type heavyStats struct {
	Regions           map[string]int // kode provinsi → jumlah post berbeda
	Mapped            int            // post sesi yang punya ≥ 1 wilayah
	Timeline          []Pair
	TimelineByChannel map[string][]Pair
	Hours             [][3]int
	TopTerms          []Pair
	TopHashtags       []Pair
	TopDomains        []Pair
	TopLinks          []TopLink
}

var (
	sesiMu   sync.Mutex
	sesiPeta = map[string]*statsSesi{}
)

func ambilSesi(sid string) *statsSesi {
	sesiMu.Lock()
	defer sesiMu.Unlock()
	now := time.Now()
	c := sesiPeta[sid]
	if c == nil {
		c = &statsSesi{tags: map[int64]postTags{}, terms: newTermWindow()}
		sesiPeta[sid] = c
	}
	c.used = now
	// buang sesi menganggur, lalu yang paling lama tidak dipakai bila masih kebanyakan
	for k, v := range sesiPeta {
		if k != sid && now.Sub(v.used) > statsSesiMaxIdl {
			delete(sesiPeta, k)
		}
	}
	for len(sesiPeta) > statsSesiMax {
		var tua string
		var t time.Time
		for k, v := range sesiPeta {
			if k != sid && (tua == "" || v.used.Before(t)) {
				tua, t = k, v.used
			}
		}
		delete(sesiPeta, tua)
	}
	return c
}

// postSesi satu baris daftar post sesi.
type postSesi struct {
	pk      int64
	xmin    int64
	created *time.Time
}

func computeStats(ctx context.Context, db *pgxpool.Pool, sid string) (Stats, error) {
	s := Stats{
		ByChannel: map[string]int{}, SentimentByChannel: map[string]Sentiment{}, Timeline: []Pair{},
		TimelineByChannel: map[string][]Pair{}, TopTerms: []Pair{}, TopHashtags: []Pair{}, TopEntities: []Pair{},
		TopEntitiesTyped: []TopEntity{}, TopDomains: []Pair{}, TopLinks: []TopLink{}, TopVideos: []TopVideo{}, Regions: map[string]int{}, Hours: [][3]int{},
		Issues: []isu.IssueCount{},
	}
	wrap := func(what string, err error) error { return fmt.Errorf("stats %s sesi %s: %w", what, sid, err) }

	c := ambilSesi(sid)
	c.mu.Lock()
	defer c.mu.Unlock()

	// Tahap 1 (paralel): yang selalu dihitung + sidik.
	var (
		posts   []postSesi
		fpLinks string
		uniq    int
		videos  = []TopVideo{}
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		if err := statsRingkasan(gctx, db, sid, &s); err != nil {
			return wrap("ringkasan", err)
		}
		e, err := statsEmosi(gctx, db, sid, s.Total)
		if err != nil {
			return wrap("emosi", err)
		}
		s.Emotion = e
		return nil
	})
	g.Go(func() error {
		rows, err := db.Query(gctx, `WITH `+sessionPosts+`
SELECT p.post_pk, p.xmin::text::bigint, p.created_at FROM sp JOIN posts p USING (post_pk)`, sid)
		if err != nil {
			return wrap("daftar post", err)
		}
		defer rows.Close()
		for rows.Next() {
			var p postSesi
			if err := rows.Scan(&p.pk, &p.xmin, &p.created); err != nil {
				return wrap("scan daftar post", err)
			}
			posts = append(posts, p)
		}
		if err := rows.Err(); err != nil {
			return wrap("daftar post", err)
		}
		return nil
	})
	g.Go(func() error {
		if err := db.QueryRow(gctx, `WITH `+sessionPosts+`
SELECT count(*)::text || '/' || COALESCE(md5(string_agg(pl.post_pk::text || ' ' || pl.url || ' ' || pl.xmin::text,
  E'\n' ORDER BY pl.post_pk, pl.url)), '')
FROM sp JOIN post_links pl USING (post_pk)`, sid).Scan(&fpLinks); err != nil {
			return wrap("sidik tautan", err)
		}
		return nil
	})
	// sumber unik: outlet berita, atau author_hash per scope sesi (ADR-001: analisis tidak pernah memakai
	// author_pk, agar crypto-shredding scope memutus keterkaitan penulis lintas scope).
	g.Go(func() error {
		if err := db.QueryRow(gctx, `WITH `+sessionPosts+`
SELECT count(DISTINCT COALESCE(NULLIF(p.outlet, ''), 'a:' || encode(sa.author_hash, 'hex'), p.platform || ':' || p.native_id))
FROM sp JOIN posts p USING (post_pk)
LEFT JOIN survey_authors sa ON sa.scope_id = $2 AND sa.author_pk = p.author_pk`, sid, scopeOf(sid)).Scan(&uniq); err != nil {
			return wrap("sumber unik", err)
		}
		return nil
	})
	// entitas (job ner menulis tabel entities tanpa mengubah xmin posts) → selalu dihitung
	var ent Stats
	g.Go(func() error {
		if err := statsEntitas(gctx, db, sid, &ent); err != nil {
			return wrap("entitas", err)
		}
		return nil
	})
	// klaster isu (M4): murah (indeks post_topics_run_topic_idx), selalu dihitung karena penugasan
	// centroid berjalan di latar dan bisa berubah tanpa post sesi berubah.
	g.Go(func() error {
		is, pending, active, err := isu.SessionIssues(gctx, db, sid, isuStatsLimit)
		if err != nil {
			return wrap("isu", err)
		}
		if is != nil {
			s.Issues = is
		}
		s.IssuesPending, s.IssuesActive = pending, active
		return nil
	})
	// video: bergantung juga pada post YouTube DI LUAR sesi (judul/gambar/view) → selalu dihitung
	g.Go(func() error {
		v, err := statsVideo(gctx, db, sid)
		if err != nil {
			return wrap("video", err)
		}
		videos = v
		return nil
	})
	if err := g.Wait(); err != nil {
		return s, err
	}
	if s.Total == 0 {
		return s, nil
	}
	s.UniqueSources = uniq
	s.TopVideos = videos
	s.TopEntities, s.TopEntitiesTyped, s.EntityCoverage = ent.TopEntities, ent.TopEntitiesTyped, ent.EntityCoverage

	// Tahap 2: bagian berat, hanya bila sidik berubah.
	fpPosts := sidikPosts(posts)
	if !c.heavyOK || c.fpPosts != fpPosts || c.fpLinks != fpLinks {
		c.heavyOK = false
		h, err := c.hitungBerat(ctx, db, sid, posts, wrap)
		if err != nil {
			return s, err
		}
		c.heavy, c.fpPosts, c.fpLinks, c.heavyOK = h, fpPosts, fpLinks, true
	}
	h := c.heavy
	s.Timeline, s.Hours, s.TopTerms, s.TopHashtags, s.TopDomains, s.TopLinks =
		h.Timeline, h.Hours, h.TopTerms, h.TopHashtags, h.TopDomains, h.TopLinks
	for k, v := range h.TimelineByChannel {
		s.TimelineByChannel[k] = v
	}
	for k, v := range h.Regions {
		s.Regions[k] = v
	}
	if len(posts) > 0 {
		s.GeoCoverage = round3(float64(h.Mapped) / float64(len(posts)))
	}
	return s, nil
}

// sidikPosts sidik himpunan (post_pk, xmin) post sesi.
func sidikPosts(posts []postSesi) string {
	ps := make([]postSesi, len(posts))
	copy(ps, posts)
	sort.Slice(ps, func(i, j int) bool { return ps[i].pk < ps[j].pk })
	hs := sha256.New()
	var b [16]byte
	for _, p := range ps {
		binary.LittleEndian.PutUint64(b[:8], uint64(p.pk))
		binary.LittleEndian.PutUint64(b[8:], uint64(p.xmin))
		hs.Write(b[:])
	}
	return hex.EncodeToString(hs.Sum(nil))
}

// statsRingkasan: total, per kanal, sentimen (label terbaru per post), engagement.
func statsRingkasan(ctx context.Context, db *pgxpool.Pool, sid string, s *Stats) error {
	rows, err := db.Query(ctx, `WITH `+sessionPosts+`,
lab AS (SELECT DISTINCT ON (l.post_pk) l.post_pk, l.label FROM labels l JOIN sp USING (post_pk)
        WHERE l.task = 'sentiment' ORDER BY l.post_pk, l.created_at DESC)
SELECT p.platform, count(*), COALESCE(lab.label, ''),
  COALESCE(sum(COALESCE((p.metrics->>'like')::bigint,0) + COALESCE((p.metrics->>'comment')::bigint,0)
    + COALESCE((p.metrics->>'share')::bigint,0)), 0)
FROM sp JOIN posts p USING (post_pk) LEFT JOIN lab USING (post_pk)
GROUP BY p.platform, COALESCE(lab.label, '')`, sid)
	if err != nil {
		return err
	}
	defer rows.Close()
	all := sentCount{}
	per := map[string]*sentCount{}
	for rows.Next() {
		var ch, label string
		var n int
		var eng int64
		if err := rows.Scan(&ch, &n, &label, &eng); err != nil {
			return fmt.Errorf("scan: %w", err)
		}
		s.Total += n
		s.ByChannel[ch] += n
		s.Engagement += eng
		pc := per[ch]
		if pc == nil {
			pc = &sentCount{}
			per[ch] = pc
		}
		pc.total += n
		all.total += n
		switch sentimentClass(label) {
		case "pos":
			pc.pos += n
			all.pos += n
		case "neu":
			pc.neu += n
			all.neu += n
		case "neg":
			pc.neg += n
			all.neg += n
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	s.Sentiment = all.toSentiment()
	for ch, c := range per {
		s.SentimentByChannel[ch] = c.toSentiment()
	}
	return nil
}

// statsVideo: post youtube sesi + video yang dirujuk post sesi.
func statsVideo(ctx context.Context, db *pgxpool.Pool, sid string) ([]TopVideo, error) {
	rows, err := db.Query(ctx, `WITH `+sessionPosts+`,
v AS (SELECT p.post_pk, p.native_id AS vid FROM sp JOIN posts p USING (post_pk) WHERE p.platform = 'youtube'
      UNION ALL SELECT pl.post_pk, pl.video_id FROM sp JOIN post_links pl USING (post_pk)
      WHERE pl.video_id IS NOT NULL AND pl.kind = 'youtube'),
top AS (SELECT vid, count(DISTINCT post_pk) AS n FROM v GROUP BY vid)
SELECT top.vid, top.n, COALESCE(y.title, ''), COALESCE(y.image_hash, '')
FROM top LEFT JOIN posts y ON y.platform = 'youtube' AND y.native_id = top.vid
ORDER BY top.n DESC, COALESCE((y.metrics->>'view')::bigint, 0) DESC, top.vid LIMIT 10`, sid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TopVideo{}
	for rows.Next() {
		var v TopVideo
		var h string
		if err := rows.Scan(&v.ID, &v.Refs, &v.Title, &h); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		if h != "" {
			v.Img = "/img/" + h
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// hitungBerat menghitung bagian berat secara paralel; hashtag & istilah memakai cache per post.
func (c *statsSesi) hitungBerat(ctx context.Context, db *pgxpool.Pool, sid string, posts []postSesi,
	wrap func(string, error) error) (heavyStats, error) {
	h := heavyStats{Timeline: []Pair{}, TimelineByChannel: map[string][]Pair{}, Hours: [][3]int{},
		TopTerms: []Pair{}, TopHashtags: []Pair{}, TopDomains: []Pair{}, TopLinks: []TopLink{},
		Regions: map[string]int{}}
	g, gctx := errgroup.WithContext(ctx)

	// peta provinsi: post berbeda per provinsi (kab/kota digulung ke provinsinya) + jumlah post terpetakan
	// (baris GROUPING SETS () dengan prov NULL).
	g.Go(func() error {
		rows, err := db.Query(gctx, `WITH `+sessionPosts+`,
r AS (SELECT DISTINCT pr.post_pk, left(pr.region_code, 2) AS prov FROM sp JOIN post_regions pr USING (post_pk))
SELECT prov, count(DISTINCT post_pk) FROM r GROUP BY GROUPING SETS ((prov), ())`, sid)
		if err != nil {
			return wrap("wilayah", err)
		}
		defer rows.Close()
		for rows.Next() {
			var prov *string
			var n int
			if err := rows.Scan(&prov, &n); err != nil {
				return wrap("scan wilayah", err)
			}
			if prov == nil {
				h.Mapped = n
			} else {
				h.Regions[*prov] = n
			}
		}
		if err := rows.Err(); err != nil {
			return wrap("wilayah", err)
		}
		return nil
	})

	// timeline per jam WIB per kanal
	g.Go(func() error {
		rows, err := db.Query(gctx, `WITH `+sessionPosts+`
SELECT p.platform, to_char(date_trunc('hour', COALESCE(p.created_at, p.first_collected_at) AT TIME ZONE 'Asia/Jakarta'),
  'YYYY-MM-DD"T"HH24:MI') AS ts, count(*)
FROM sp JOIN posts p USING (post_pk) GROUP BY 1, 2 ORDER BY 2`, sid)
		if err != nil {
			return wrap("timeline", err)
		}
		defer rows.Close()
		tot := map[string]int{}
		for rows.Next() {
			var ch, ts string
			var n int
			if err := rows.Scan(&ch, &ts, &n); err != nil {
				return wrap("scan timeline", err)
			}
			h.TimelineByChannel[ch] = append(h.TimelineByChannel[ch], Pair{ts, n})
			tot[ts] += n
		}
		if err := rows.Err(); err != nil {
			return wrap("timeline", err)
		}
		keys := make([]string, 0, len(tot))
		for k := range tot {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			h.Timeline = append(h.Timeline, Pair{k, tot[k]})
		}
		return nil
	})

	// jam × hari (WIB)
	g.Go(func() error {
		rows, err := db.Query(gctx, `WITH `+sessionPosts+`
SELECT extract(isodow FROM p.created_at AT TIME ZONE 'Asia/Jakarta')::int,
  extract(hour FROM p.created_at AT TIME ZONE 'Asia/Jakarta')::int, count(*)
FROM sp JOIN posts p USING (post_pk) WHERE p.created_at IS NOT NULL AND p.created_at_precision IN ('exact','relative')
GROUP BY 1, 2 ORDER BY 1, 2`, sid)
		if err != nil {
			return wrap("jam", err)
		}
		defer rows.Close()
		for rows.Next() {
			var x [3]int
			if err := rows.Scan(&x[0], &x[1], &x[2]); err != nil {
				return wrap("scan jam", err)
			}
			h.Hours = append(h.Hours, x)
		}
		if err := rows.Err(); err != nil {
			return wrap("jam", err)
		}
		return nil
	})

	g.Go(func() error {
		var err error
		if h.TopDomains, err = pairsQuery(gctx, db, `WITH `+sessionPosts+`,
d AS (SELECT p.post_pk, lower(p.outlet) AS dom FROM sp JOIN posts p USING (post_pk) WHERE COALESCE(p.outlet, '') <> ''
      UNION SELECT pl.post_pk, lower(pl.domain) FROM sp JOIN post_links pl USING (post_pk) WHERE pl.domain <> '')
SELECT dom, count(DISTINCT post_pk) FROM d WHERE dom NOT IN ('news.google.com') GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 15`, sid); err != nil {
			return wrap("domain", err)
		}
		return nil
	})

	// tautan: artikel berita sesi + tautan berita/lain yang dibagikan post sesi
	g.Go(func() error {
		rows, err := db.Query(gctx, `WITH `+sessionPosts+`,
l AS (SELECT p.post_pk, COALESCE(p.canonical_url, p.url_public) AS u FROM sp JOIN posts p USING (post_pk)
      WHERE p.platform = 'news' AND p.text_origin <> 'comment' AND p.url_resolved
      UNION ALL SELECT pl.post_pk, COALESCE(pl.canonical_url, pl.url) FROM sp JOIN post_links pl USING (post_pk)
      WHERE pl.kind IN ('news', 'other')),
top AS (SELECT u, count(DISTINCT post_pk) AS n FROM l WHERE u IS NOT NULL GROUP BY u ORDER BY n DESC, u LIMIT 10)
SELECT top.u, top.n, COALESCE(meta.title, ''), COALESCE(meta.image_hash, '')
FROM top LEFT JOIN LATERAL (
  SELECT p.title, p.image_hash FROM sp JOIN posts p USING (post_pk)
  WHERE p.platform = 'news' AND p.text_origin <> 'comment' AND COALESCE(p.canonical_url, p.url_public) = top.u
  ORDER BY p.image_hash IS NULL, p.post_pk LIMIT 1) meta ON true
ORDER BY top.n DESC, top.u`, sid)
		if err != nil {
			return wrap("tautan", err)
		}
		defer rows.Close()
		for rows.Next() {
			var l TopLink
			var hh string
			if err := rows.Scan(&l.URL, &l.Shares, &l.Title, &hh); err != nil {
				return wrap("scan tautan", err)
			}
			if hh != "" {
				l.Img = "/img/" + hh
			}
			h.TopLinks = append(h.TopLinks, l)
		}
		if err := rows.Err(); err != nil {
			return wrap("tautan", err)
		}
		return nil
	})

	g.Go(func() error {
		p, err := c.hashtag(gctx, db, posts)
		if err != nil {
			return wrap("hashtag", err)
		}
		h.TopHashtags = p
		return nil
	})
	g.Go(func() error {
		p, err := c.terms.update(gctx, db, posts)
		if err != nil {
			return wrap("teks", err)
		}
		h.TopTerms = p
		return nil
	})
	if err := g.Wait(); err != nil {
		return h, err
	}
	return h, nil
}

// statsFetchChunk ukuran potongan post_pk per query pengambilan teks (paralel bila banyak).
const statsFetchChunk = 1000

// fetchParalel memecah pks per statsFetchChunk dan menjalankan f per potongan (maks 4 sekaligus).
func fetchParalel(ctx context.Context, pks []int64, f func(context.Context, []int64) error) error {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(4)
	for i := 0; i < len(pks); i += statsFetchChunk {
		part := pks[i:min(i+statsFetchChunk, len(pks))]
		g.Go(func() error { return f(gctx, part) })
	}
	return g.Wait()
}

// hashtag teratas: '#'+lower(tag), jumlah post berbeda; regex hanya untuk post baru/berubah.
func (c *statsSesi) hashtag(ctx context.Context, db *pgxpool.Pool, posts []postSesi) ([]Pair, error) {
	ada := make(map[int64]struct{}, len(posts))
	var perlu []int64
	for _, p := range posts {
		ada[p.pk] = struct{}{}
		if e, ok := c.tags[p.pk]; !ok || e.xmin != p.xmin {
			perlu = append(perlu, p.pk)
		}
	}
	for pk := range c.tags {
		if _, ok := ada[pk]; !ok {
			delete(c.tags, pk)
		}
	}
	var mu sync.Mutex
	err := fetchParalel(ctx, perlu, func(ctx context.Context, pks []int64) error {
		rows, err := db.Query(ctx, `
SELECT p.post_pk, p.xmin::text::bigint,
  COALESCE(array_agg(DISTINCT '#' || lower(m[1])) FILTER (WHERE m IS NOT NULL), '{}')
FROM posts p LEFT JOIN LATERAL regexp_matches(p.text, '#([[:alnum:]_]{2,60})', 'g') m ON true
WHERE p.post_pk = ANY($1) GROUP BY p.post_pk, p.xmin`, pks)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var pk, xmin int64
			var tags []string
			if err := rows.Scan(&pk, &xmin, &tags); err != nil {
				return fmt.Errorf("scan: %w", err)
			}
			mu.Lock()
			c.tags[pk] = postTags{xmin: xmin, tags: tags}
			mu.Unlock()
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	count := map[string]int{}
	for _, p := range posts {
		for _, t := range c.tags[p.pk].tags {
			count[t]++
		}
	}
	// Urutan akhir (jumlah turun, lalu tag menurut collation DB) diserahkan ke Postgres agar persis
	// sama dengan versi lama; yang dikirim hanya kandidat yang bisa masuk 20 besar.
	ts, ns := kandidatTeratas(count, 20)
	if len(ts) == 0 {
		return []Pair{}, nil
	}
	return pairsQuery(ctx, db, `SELECT t, n FROM unnest($1::text[], $2::int[]) AS x(t, n) ORDER BY 2 DESC, 1 LIMIT 20`, ts, ns)
}

// kandidatTeratas entri dengan jumlah ≥ jumlah terbesar ke-n (termasuk seri).
func kandidatTeratas(count map[string]int, n int) ([]string, []int32) {
	if len(count) == 0 {
		return nil, nil
	}
	vals := make([]int, 0, len(count))
	for _, v := range count {
		vals = append(vals, v)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(vals)))
	batas := vals[min(n, len(vals))-1]
	var ts []string
	var ns []int32
	for k, v := range count {
		if v >= batas {
			ts = append(ts, k)
			ns = append(ns, int32(v))
		}
	}
	return ts, ns
}

// ---- istilah teratas inkremental (setara ingest.TopTerms atas 2000 post terbaru) ----

// termWindow menyimpan, untuk tiap post di jendela 2000 post terbaru, deret id kata konten
// (0 = pemisah: kata non-konten), dan agregat hitungan unigram/bigram jendela. Kata diinternir per
// sesi; hanya kata konten yang diinternir (token non-konten langsung menjadi 0 tanpa disimpan), dan
// kamus dibangun ulang dari post jendela (rapikan) bila kata yang tidak lagi dipakai jendela menumpuk —
// tanpa itu ids/words tumbuh sebesar seluruh kosakata yang pernah masuk jendela selama sesi hidup.
// Catatan: kamus stopword/slang dimuat sekali saat startup (ingest.LoadDict), jadi status kata konten
// tetap.
type termWindow struct {
	ids    map[string]uint32
	words  []string // id → kata (indeks 0 tidak dipakai)
	posts  map[int64]termPost
	counts map[uint64]int32 // unigram: id; bigram: id1<<32 | id2
}

type termPost struct {
	xmin int64
	seq  []uint32
}

func newTermWindow() *termWindow {
	return &termWindow{ids: map[string]uint32{}, words: []string{""},
		posts: map[int64]termPost{}, counts: map[uint64]int32{}}
}

func isNumericWord(w string) bool {
	for _, r := range w {
		if !unicode.IsNumber(r) && r != '-' {
			return false
		}
	}
	return true
}

// isContentWord salinan ingest.contentWord (tidak diekspor); kesetaraan dijaga test pembanding.
func isContentWord(w string) bool {
	return utf8.RuneCountInString(w) >= 2 && !isNumericWord(w) && !ingest.IsStopword(w)
}

// seqOf mengubah teks ternormalisasi menjadi deret id (0 berurutan dipadatkan menjadi satu).
func (w *termWindow) seqOf(textNorm string) []uint32 {
	toks := ingest.Tokens(textNorm)
	seq := make([]uint32, 0, len(toks))
	for _, t := range toks {
		id, ok := w.ids[t]
		if !ok && isContentWord(t) { // non-konten: id 0, tidak diinternir
			id = uint32(len(w.words))
			w.words = append(w.words, t)
			w.ids[t] = id
		}
		if id == 0 && len(seq) > 0 && seq[len(seq)-1] == 0 {
			continue
		}
		seq = append(seq, id)
	}
	return seq
}

func (w *termWindow) apply(seq []uint32, d int32) {
	for i, id := range seq {
		if id == 0 {
			continue
		}
		w.counts[uint64(id)] += d
		if i+1 < len(seq) && seq[i+1] != 0 {
			w.counts[uint64(id)<<32|uint64(seq[i+1])] += d
		}
	}
}

func (w *termWindow) term(k uint64) string {
	if k>>32 == 0 {
		return w.words[k]
	}
	return w.words[k>>32] + " " + w.words[k&0xffffffff]
}

// update menyelaraskan jendela dengan daftar post sesi lalu mengembalikan 20 istilah teratas.
func (w *termWindow) update(ctx context.Context, db *pgxpool.Pool, posts []postSesi) ([]Pair, error) {
	win := make([]postSesi, len(posts))
	copy(win, posts)
	// = ORDER BY created_at DESC NULLS LAST (seri diputus post_pk menurun) LIMIT 2000
	sort.Slice(win, func(i, j int) bool {
		a, b := win[i].created, win[j].created
		switch {
		case a == nil && b == nil:
			return win[i].pk > win[j].pk
		case a == nil:
			return false
		case b == nil:
			return true
		case !a.Equal(*b):
			return a.After(*b)
		}
		return win[i].pk > win[j].pk
	})
	if len(win) > termWindowSize {
		win = win[:termWindowSize]
	}
	inWin := make(map[int64]int64, len(win))
	for _, p := range win {
		inWin[p.pk] = p.xmin
	}
	for pk, tp := range w.posts {
		if x, ok := inWin[pk]; !ok || x != tp.xmin {
			w.apply(tp.seq, -1)
			delete(w.posts, pk)
		}
	}
	var perlu []int64
	for _, p := range win {
		if _, ok := w.posts[p.pk]; !ok {
			perlu = append(perlu, p.pk)
		}
	}
	type hasil struct {
		pk, xmin int64
		norm     string
	}
	var mu sync.Mutex
	var baru []hasil
	err := fetchParalel(ctx, perlu, func(ctx context.Context, pks []int64) error {
		rows, err := db.Query(ctx, `SELECT p.post_pk, p.xmin::text::bigint,
  COALESCE(lower(p.title), '') || ' ' || p.text_norm FROM posts p WHERE p.post_pk = ANY($1)`, pks)
		if err != nil {
			return err
		}
		defer rows.Close()
		var part []hasil
		for rows.Next() {
			var r hasil
			var txt string
			if err := rows.Scan(&r.pk, &r.xmin, &txt); err != nil {
				return fmt.Errorf("scan: %w", err)
			}
			r.norm = ingest.NormalizeText(txt) // judul sudah di-lower tapi belum dinormalisasi
			part = append(part, r)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		mu.Lock()
		baru = append(baru, part...)
		mu.Unlock()
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, r := range baru {
		seq := w.seqOf(r.norm)
		w.apply(seq, 1)
		w.posts[r.pk] = termPost{xmin: r.xmin, seq: seq}
	}
	for k, v := range w.counts {
		if v == 0 {
			delete(w.counts, k)
		}
	}
	w.rapikan()
	return w.top(20), nil
}

// termKamusMin ukuran kamus minimum sebelum pemangkasan dipertimbangkan (hindari bangun ulang sering
// untuk sesi kecil).
const termKamusMin = 1 << 14

// rapikan membangun ulang kamus (ids/words) hanya dari kata yang masih dipakai post jendela, bila kata
// mati (tak lagi dipakai jendela) sudah > 3× kata hidup. Id dipetakan ulang di deret post dan kunci
// counts; hasil top() tidak berubah. Biaya O(isi jendela), teramortisasi karena hanya terjadi setelah
// kamus tumbuh ≥ 4× kata hidup.
func (w *termWindow) rapikan() {
	if len(w.words) <= termKamusMin {
		return
	}
	hidup := 0
	for k := range w.counts {
		if k>>32 == 0 {
			hidup++ // setiap kata yang dipakai jendela punya hitungan unigram > 0
		}
	}
	if len(w.words)-1 <= 4*hidup {
		return
	}
	baru := make([]uint32, len(w.words)) // id lama → id baru (0 = dibuang)
	words := make([]string, 1, hidup+1)
	ids := make(map[string]uint32, hidup)
	peta := func(id uint32) uint32 {
		if id == 0 {
			return 0
		}
		if baru[id] == 0 {
			baru[id] = uint32(len(words))
			words = append(words, w.words[id])
			ids[w.words[id]] = baru[id]
		}
		return baru[id]
	}
	for pk, tp := range w.posts {
		for i, id := range tp.seq {
			tp.seq[i] = peta(id)
		}
		w.posts[pk] = tp
	}
	counts := make(map[uint64]int32, len(w.counts))
	for k, v := range w.counts {
		if k>>32 == 0 {
			counts[uint64(peta(uint32(k)))] = v
		} else {
			counts[uint64(peta(uint32(k>>32)))<<32|uint64(peta(uint32(k)))] = v
		}
	}
	w.ids, w.words, w.counts = ids, words, counts
}

// top n istilah: jumlah turun lalu alfabet (urutan byte Go, sama dengan ingest.TopTerms); bigram
// berjumlah < 2 dibuang.
func (w *termWindow) top(n int) []Pair {
	vals := make([]int32, 0, len(w.counts))
	for k, v := range w.counts {
		if k>>32 != 0 && v < 2 {
			continue
		}
		vals = append(vals, v)
	}
	out := []Pair{}
	if len(vals) == 0 {
		return out
	}
	sort.Slice(vals, func(i, j int) bool { return vals[i] > vals[j] })
	batas := vals[min(n, len(vals))-1]
	type tc struct {
		t string
		c int32
	}
	var cand []tc
	for k, v := range w.counts {
		if v < batas || (k>>32 != 0 && v < 2) {
			continue
		}
		cand = append(cand, tc{w.term(k), v})
	}
	sort.Slice(cand, func(i, j int) bool {
		if cand[i].c != cand[j].c {
			return cand[i].c > cand[j].c
		}
		return cand[i].t < cand[j].t
	})
	for i := 0; i < len(cand) && i < n; i++ {
		out = append(out, Pair{cand[i].t, int(cand[i].c)})
	}
	return out
}

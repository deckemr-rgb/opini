package search

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/ingest"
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
	// Timeline total per jam WIB: [["2026-11-30T08:00", 42], ...].
	Timeline []Pair `json:"timeline"`
	// TimelineByChannel per kanal untuk area bertumpuk: {"news": [[ts, n], ...]}.
	TimelineByChannel map[string][]Pair `json:"timeline_by_channel"`
	TopTerms          []Pair            `json:"top_terms"`
	TopHashtags       []Pair            `json:"top_hashtags"`
	TopEntities       []Pair            `json:"top_entities"`
	TopDomains        []Pair            `json:"top_domains"`
	TopLinks          []TopLink         `json:"top_links"`
	TopVideos         []TopVideo        `json:"top_videos"`
	Regions           map[string]int    `json:"regions"`
	GeoCoverage       float64           `json:"geo_coverage"`
	// Hours [[ISODOW 1-7, jam 0-23 WIB, n], ...].
	Hours         [][3]int `json:"hours"`
	UniqueSources int      `json:"unique_sources"`
	Engagement    int64    `json:"engagement"`
}

// sessionPosts CTE: post unik sesi (run_items → collection_runs.search_session_id).
const sessionPosts = `sp AS (SELECT DISTINCT ri.post_pk FROM run_items ri
  JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = $1::uuid)`

const statsCacheTTL = 2 * time.Second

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

func computeStats(ctx context.Context, db *pgxpool.Pool, sid string) (Stats, error) {
	s := Stats{
		ByChannel: map[string]int{}, SentimentByChannel: map[string]Sentiment{}, Timeline: []Pair{},
		TimelineByChannel: map[string][]Pair{}, TopTerms: []Pair{}, TopHashtags: []Pair{}, TopEntities: []Pair{},
		TopDomains: []Pair{}, TopLinks: []TopLink{}, TopVideos: []TopVideo{}, Regions: map[string]int{}, Hours: [][3]int{},
	}
	wrap := func(what string, err error) error { return fmt.Errorf("stats %s sesi %s: %w", what, sid, err) }

	// total, per kanal, sentimen (label terbaru per post), sumber unik, engagement
	rows, err := db.Query(ctx, `WITH `+sessionPosts+`,
lab AS (SELECT DISTINCT ON (l.post_pk) l.post_pk, l.label FROM labels l JOIN sp USING (post_pk)
        WHERE l.task = 'sentiment' ORDER BY l.post_pk, l.created_at DESC)
SELECT p.platform, count(*), COALESCE(lab.label, ''),
  COALESCE(sum(COALESCE((p.metrics->>'like')::bigint,0) + COALESCE((p.metrics->>'comment')::bigint,0)
    + COALESCE((p.metrics->>'share')::bigint,0)), 0)
FROM sp JOIN posts p USING (post_pk) LEFT JOIN lab USING (post_pk)
GROUP BY p.platform, COALESCE(lab.label, '')`, sid)
	if err != nil {
		return s, wrap("ringkasan", err)
	}
	all := sentCount{}
	per := map[string]*sentCount{}
	for rows.Next() {
		var ch, label string
		var n int
		var eng int64
		if err := rows.Scan(&ch, &n, &label, &eng); err != nil {
			rows.Close()
			return s, wrap("scan ringkasan", err)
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
	rows.Close()
	if err := rows.Err(); err != nil {
		return s, wrap("ringkasan", err)
	}
	s.Sentiment = all.toSentiment()
	for ch, c := range per {
		s.SentimentByChannel[ch] = c.toSentiment()
	}
	if s.Total == 0 {
		return s, nil
	}

	// sumber unik: outlet berita, atau author_hash per scope sesi (ADR-001: analisis tidak pernah memakai
	// author_pk, agar crypto-shredding scope memutus keterkaitan penulis lintas scope).
	if err := db.QueryRow(ctx, `WITH `+sessionPosts+`
SELECT count(DISTINCT COALESCE(NULLIF(p.outlet, ''), 'a:' || encode(sa.author_hash, 'hex'), p.platform || ':' || p.native_id))
FROM sp JOIN posts p USING (post_pk)
LEFT JOIN survey_authors sa ON sa.scope_id = $2 AND sa.author_pk = p.author_pk`, sid, scopeOf(sid)).Scan(&s.UniqueSources); err != nil {
		return s, wrap("sumber unik", err)
	}

	// timeline per jam WIB per kanal
	rows, err = db.Query(ctx, `WITH `+sessionPosts+`
SELECT p.platform, to_char(date_trunc('hour', COALESCE(p.created_at, p.first_collected_at) AT TIME ZONE 'Asia/Jakarta'),
  'YYYY-MM-DD"T"HH24:MI') AS ts, count(*)
FROM sp JOIN posts p USING (post_pk) GROUP BY 1, 2 ORDER BY 2`, sid)
	if err != nil {
		return s, wrap("timeline", err)
	}
	tot := map[string]int{}
	for rows.Next() {
		var ch, ts string
		var n int
		if err := rows.Scan(&ch, &ts, &n); err != nil {
			rows.Close()
			return s, wrap("scan timeline", err)
		}
		s.TimelineByChannel[ch] = append(s.TimelineByChannel[ch], Pair{ts, n})
		tot[ts] += n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return s, wrap("timeline", err)
	}
	keys := make([]string, 0, len(tot))
	for k := range tot {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		s.Timeline = append(s.Timeline, Pair{k, tot[k]})
	}

	// jam × hari (WIB)
	rows, err = db.Query(ctx, `WITH `+sessionPosts+`
SELECT extract(isodow FROM p.created_at AT TIME ZONE 'Asia/Jakarta')::int,
  extract(hour FROM p.created_at AT TIME ZONE 'Asia/Jakarta')::int, count(*)
FROM sp JOIN posts p USING (post_pk) WHERE p.created_at IS NOT NULL AND p.created_at_precision IN ('exact','relative')
GROUP BY 1, 2 ORDER BY 1, 2`, sid)
	if err != nil {
		return s, wrap("jam", err)
	}
	for rows.Next() {
		var h [3]int
		if err := rows.Scan(&h[0], &h[1], &h[2]); err != nil {
			rows.Close()
			return s, wrap("scan jam", err)
		}
		s.Hours = append(s.Hours, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return s, wrap("jam", err)
	}

	// istilah teratas dari text_norm (+ judul) 2000 post terbaru
	rows, err = db.Query(ctx, `WITH `+sessionPosts+`
SELECT COALESCE(lower(p.title), '') || ' ' || p.text_norm FROM sp JOIN posts p USING (post_pk)
ORDER BY p.created_at DESC NULLS LAST LIMIT 2000`, sid)
	if err != nil {
		return s, wrap("teks", err)
	}
	texts, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return s, wrap("teks", err)
	}
	for _, tc := range ingest.TopTerms(normalizeAll(texts), 20) {
		s.TopTerms = append(s.TopTerms, Pair{tc.Term, tc.Count})
	}

	if s.TopHashtags, err = pairsQuery(ctx, db, `WITH `+sessionPosts+`
SELECT '#' || lower(m[1]), count(DISTINCT p.post_pk) FROM sp JOIN posts p USING (post_pk),
  LATERAL regexp_matches(p.text, '#([[:alnum:]_]{2,60})', 'g') m
GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 20`, sid); err != nil {
		return s, wrap("hashtag", err)
	}

	if s.TopDomains, err = pairsQuery(ctx, db, `WITH `+sessionPosts+`,
d AS (SELECT p.post_pk, lower(p.outlet) AS dom FROM sp JOIN posts p USING (post_pk) WHERE COALESCE(p.outlet, '') <> ''
      UNION SELECT pl.post_pk, lower(pl.domain) FROM sp JOIN post_links pl USING (post_pk) WHERE pl.domain <> '')
SELECT dom, count(DISTINCT post_pk) FROM d WHERE dom NOT IN ('news.google.com') GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 15`, sid); err != nil {
		return s, wrap("domain", err)
	}

	// tautan: artikel berita sesi + tautan berita/lain yang dibagikan post sesi
	rows, err = db.Query(ctx, `WITH `+sessionPosts+`,
l AS (SELECT p.post_pk, COALESCE(p.canonical_url, p.url_public) AS u FROM sp JOIN posts p USING (post_pk)
      WHERE p.platform = 'news' AND p.url_resolved
      UNION ALL SELECT pl.post_pk, COALESCE(pl.canonical_url, pl.url) FROM sp JOIN post_links pl USING (post_pk)
      WHERE pl.kind IN ('news', 'other')),
top AS (SELECT u, count(DISTINCT post_pk) AS n FROM l WHERE u IS NOT NULL GROUP BY u ORDER BY n DESC, u LIMIT 10)
SELECT top.u, top.n, COALESCE(meta.title, ''), COALESCE(meta.image_hash, '')
FROM top LEFT JOIN LATERAL (
  SELECT p.title, p.image_hash FROM sp JOIN posts p USING (post_pk)
  WHERE p.platform = 'news' AND COALESCE(p.canonical_url, p.url_public) = top.u
  ORDER BY p.image_hash IS NULL, p.post_pk LIMIT 1) meta ON true
ORDER BY top.n DESC, top.u`, sid)
	if err != nil {
		return s, wrap("tautan", err)
	}
	for rows.Next() {
		var l TopLink
		var h string
		if err := rows.Scan(&l.URL, &l.Shares, &l.Title, &h); err != nil {
			rows.Close()
			return s, wrap("scan tautan", err)
		}
		if h != "" {
			l.Img = "/img/" + h
		}
		s.TopLinks = append(s.TopLinks, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return s, wrap("tautan", err)
	}

	// video: post youtube sesi + video yang dirujuk post sesi
	rows, err = db.Query(ctx, `WITH `+sessionPosts+`,
v AS (SELECT p.post_pk, p.native_id AS vid FROM sp JOIN posts p USING (post_pk) WHERE p.platform = 'youtube'
      UNION ALL SELECT pl.post_pk, pl.video_id FROM sp JOIN post_links pl USING (post_pk)
      WHERE pl.video_id IS NOT NULL AND pl.kind = 'youtube'),
top AS (SELECT vid, count(DISTINCT post_pk) AS n FROM v GROUP BY vid)
SELECT top.vid, top.n, COALESCE(y.title, ''), COALESCE(y.image_hash, '')
FROM top LEFT JOIN posts y ON y.platform = 'youtube' AND y.native_id = top.vid
ORDER BY top.n DESC, COALESCE((y.metrics->>'view')::bigint, 0) DESC, top.vid LIMIT 10`, sid)
	if err != nil {
		return s, wrap("video", err)
	}
	for rows.Next() {
		var v TopVideo
		var h string
		if err := rows.Scan(&v.ID, &v.Refs, &v.Title, &h); err != nil {
			rows.Close()
			return s, wrap("scan video", err)
		}
		if h != "" {
			v.Img = "/img/" + h
		}
		s.TopVideos = append(s.TopVideos, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return s, wrap("video", err)
	}
	return s, nil
}

// normalizeAll: judul sudah di-lower tapi belum dinormalisasi seperti text_norm.
func normalizeAll(texts []string) []string {
	out := make([]string, len(texts))
	for i, t := range texts {
		out[i] = ingest.NormalizeText(t)
	}
	return out
}

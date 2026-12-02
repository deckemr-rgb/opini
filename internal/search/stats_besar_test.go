package search

// Uji R20: stats sesi besar. computeStatsLama = salinan persis computeStats sebelum optimasi
// (10 query, tiap query mengulang CTE sessionPosts) — dipakai sebagai pembanding keluaran.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/ingest"
	"github.com/opini-riset/opini/internal/isu"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

func computeStatsLama(ctx context.Context, db *pgxpool.Pool, sid string) (Stats, error) {
	s := Stats{
		ByChannel: map[string]int{}, SentimentByChannel: map[string]Sentiment{}, Timeline: []Pair{},
		TimelineByChannel: map[string][]Pair{}, TopTerms: []Pair{}, TopHashtags: []Pair{}, TopEntities: []Pair{},
		TopEntitiesTyped: []TopEntity{}, TopDomains: []Pair{}, TopLinks: []TopLink{}, TopVideos: []TopVideo{}, Regions: map[string]int{}, Hours: [][3]int{},
		Issues: []isu.IssueCount{},
	}
	wrap := func(what string, err error) error { return fmt.Errorf("stats %s sesi %s: %w", what, sid, err) }
	// klaster isu (M4) tidak ada di implementasi lama; disamakan agar pembanding tetap utuh.
	is, pending, active, err := isu.SessionIssues(ctx, db, sid, isuStatsLimit)
	if err != nil {
		return s, wrap("isu", err)
	}
	if is != nil {
		s.Issues = is
	}
	s.IssuesPending, s.IssuesActive = pending, active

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

const sidBesar = "6f1c2b3a-0000-4000-8000-000000000001"

// seedSesiBesar membuat sesi sintetis berisi n post (campuran berita ber-artikel ~3 KB, YouTube, X)
// beserta post_links, label sentimen, dan penulis ber-scope sesi. Mengembalikan id sesi.
func seedSesiBesar(t testing.TB, ctx context.Context, pool *pgxpool.Pool, n int) string {
	t.Helper()
	sid := sidBesar
	_, err := pool.Exec(ctx, fmt.Sprintf(`
INSERT INTO search_sessions (id, query, mode) VALUES ('%[1]s', 'banjir jakarta', 'cepat');
INSERT INTO collection_runs (search_session_id, query_text, platform, collector) VALUES
  ('%[1]s', 'banjir jakarta', 'news', 'gdelt'), ('%[1]s', 'banjir jakarta', 'news', 'gnews'),
  ('%[1]s', 'banjir jakarta', 'youtube', 'ytdlp'), ('%[1]s', 'banjir jakarta', 'x', 'x');
INSERT INTO authors_private (platform, handle_lookup, handle_enc)
SELECT 'youtube', decode(md5('h' || g), 'hex'), decode('00', 'hex') FROM generate_series(1, 300) g;
INSERT INTO survey_authors (scope_id, author_pk, author_hash)
SELECT 'session:%[1]s', author_pk, decode(md5('s' || author_pk), 'hex') FROM authors_private;
CREATE TEMP TABLE kata AS SELECT unnest(string_to_array(
  'banjir jakarta hujan deras warga mengungsi pemprov dki tanggul jebol sungai ciliwung pompa air ' ||
  'genangan macet tol kampung melayu bantuan logistik bnpb cuaca ekstrem bmkg peringatan dini ' ||
  'gubernur kebijakan normalisasi waduk drainase sampah kali krukut pesanggrahan evakuasi korban', ' ')) AS w;
CREATE TEMP TABLE kalimat AS
SELECT g AS i, (SELECT string_agg(w, ' ') FROM (SELECT w FROM kata ORDER BY md5(w || g) LIMIT 12) x) AS s
FROM generate_series(0, 299) g;
INSERT INTO posts (platform, native_id, source_url, url_public, canonical_url, url_resolved, author_pk, outlet,
  title, text, text_norm, created_at, created_at_precision, image_hash, metrics, collector)
SELECT pl, nid, src, src, CASE WHEN pl = 'news' THEN src END, g %% 7 <> 0,
  CASE WHEN pl <> 'news' THEN 1 + g %% 300 END,
  CASE WHEN pl = 'news' THEN (ARRAY['kompas.com','detik.com','tempo.co','cnnindonesia.com','tribunnews.com'])[1 + g %% 5] END,
  CASE WHEN pl <> 'x' THEN 'Judul ' || (SELECT s FROM kalimat WHERE i = g %% 300) END,
  body, lower(body),
  timestamptz '2026-11-30 00:00+07' + (g || ' seconds')::interval * 37,
  (ARRAY['exact','relative','day'])[1 + g %% 3],
  CASE WHEN g %% 3 = 0 THEN md5('img' || g) END,
  jsonb_build_object('like', g %% 50, 'comment', g %% 7, 'share', g %% 3, 'view', g * 11),
  'sintetis'
FROM (SELECT g,
  CASE WHEN g %% 10 < 6 THEN 'news' WHEN g %% 10 < 8 THEN 'youtube' ELSE 'x' END AS pl,
  CASE WHEN g %% 10 BETWEEN 6 AND 7 THEN 'vid' ELSE 'n' END || g AS nid,
  CASE WHEN g %% 10 < 6 THEN 'https://berita.example/' || g WHEN g %% 10 < 8 THEN 'https://www.youtube.com/watch?v=vid' || g
       ELSE 'https://x.com/i/status/' || g END AS src,
  (SELECT string_agg(s, '. ') FROM kalimat WHERE i BETWEEN g %% 270 AND g %% 270 + CASE WHEN g %% 10 < 6 THEN 30 ELSE 2 END)
    || ' #BanjirJakarta #dki' || (g %% 13) || CASE WHEN g %% 4 = 0 THEN ' #Ciliwung' ELSE '' END AS body
  FROM generate_series(1, %[2]d) g) x;
INSERT INTO run_items (run_id, post_pk, rank)
SELECT cr.id, p.post_pk, 1 FROM posts p JOIN collection_runs cr ON cr.platform = p.platform AND cr.collector <> 'gnews';
INSERT INTO run_items (run_id, post_pk, rank)
SELECT (SELECT id FROM collection_runs WHERE collector = 'gnews'), post_pk, 2 FROM posts WHERE platform = 'news' AND post_pk %% 5 = 0;
INSERT INTO post_links (post_pk, url, canonical_url, domain, kind, video_id)
SELECT post_pk, 'https://berita.example/' || (post_pk %% 40), CASE WHEN post_pk %% 2 = 0 THEN 'https://berita.example/' || (post_pk %% 40) END,
  (ARRAY['kompas.com','detik.com','news.google.com','bit.ly'])[1 + post_pk %% 4], CASE WHEN post_pk %% 3 = 0 THEN 'other' ELSE 'news' END, NULL
FROM posts WHERE platform = 'x';
INSERT INTO post_links (post_pk, url, domain, kind, video_id)
SELECT post_pk, 'https://youtu.be/vid' || (post_pk %% 25 * 10 + 6), 'youtube.com', 'youtube', 'vid' || (post_pk %% 25 * 10 + 6)
FROM posts WHERE platform = 'x' AND post_pk %% 2 = 1;
INSERT INTO labels (post_pk, task, label, model_id, model_version, created_at)
SELECT post_pk, 'sentiment', (ARRAY['positif','netral','negatif'])[1 + post_pk %% 3], 'm', 'v1', now() - interval '1 hour'
FROM posts WHERE post_pk %% 2 = 0;
INSERT INTO labels (post_pk, task, label, model_id, model_version)
SELECT post_pk, 'sentiment', 'negatif', 'm', 'v2' FROM posts WHERE post_pk %% 10 = 0;
ANALYZE;`, sid, n))
	if err != nil {
		t.Fatalf("seed sesi besar: %v", err)
	}
	return sid
}

func setupBesar(t testing.TB, n int) (*pgxpool.Pool, string) {
	t.Helper()
	u := testpg.Start(t)
	ctx := context.Background()
	pool, err := store.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool, seedSesiBesar(t, ctx, pool, n)
}

func samaStats(t *testing.T, lama, baru Stats, tahap string) {
	t.Helper()
	lama.Emotion = baru.Emotion // emosi (M3) di luar cakupan R20; diuji di stats_emosi_test.go
	a, _ := json.Marshal(lama)
	b, _ := json.Marshal(baru)
	if !reflect.DeepEqual(lama, baru) || string(a) != string(b) {
		t.Fatalf("%s: keluaran stats berubah\nlama: %s\nbaru: %s", tahap, a, b)
	}
}

// waktuP95 menjalankan f n kali dan mengembalikan p50/p95.
func waktuP95(t *testing.T, n int, f func() error) (p50, p95 time.Duration) {
	t.Helper()
	d := make([]time.Duration, 0, n)
	for range n {
		t0 := time.Now()
		if err := f(); err != nil {
			t.Fatal(err)
		}
		d = append(d, time.Since(t0))
	}
	sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
	return d[n/2], d[(n*95+99)/100-1]
}

func tambahPost(ctx context.Context, pool *pgxpool.Pool, i int, teks string) error {
	id := fmt.Sprint(i)
	_, err := pool.Exec(ctx, `WITH p AS (INSERT INTO posts (platform, native_id, source_url, url_public, text, text_norm, created_at)
VALUES ('x', 'baru' || $1::text, 'https://x.com/i/status/b' || $1::text, 'https://x.com/i/status/b' || $1::text,
        $2, lower($2), now()) RETURNING post_pk)
INSERT INTO run_items (run_id, post_pk) SELECT (SELECT id FROM collection_runs WHERE collector = 'x'), post_pk FROM p`, id, teks)
	if err != nil {
		return fmt.Errorf("tambah post: %w", err)
	}
	return nil
}

// TestStatsBesarWaktu mengukur stats lama vs baru pada sesi 10.000 post sintetis. Target p95 < 150 ms
// hanya ditegakkan bila OPINI_STATS_TARGET=1 (waktu bergantung mesin; jangan bikin CI rapuh).
func TestStatsBesarWaktu(t *testing.T) {
	if testing.Short() {
		t.Skip("lambat")
	}
	n := 10000
	pool, sid := setupBesar(t, n)
	ctx := context.Background()
	var total int
	if err := pool.QueryRow(ctx, `SELECT count(DISTINCT post_pk) FROM run_items`).Scan(&total); err != nil || total != n {
		t.Fatalf("seed: %d post, err %v", total, err)
	}
	if _, err := computeStatsLama(ctx, pool, sid); err != nil { // pemanasan
		t.Fatal(err)
	}
	l50, l95 := waktuP95(t, 20, func() error { _, err := computeStatsLama(ctx, pool, sid); return err })
	t.Logf("LAMA  (%d post): p50 %v  p95 %v", n, l50.Round(time.Millisecond), l95.Round(time.Millisecond))
	if _, err := computeStats(ctx, pool, sid); err != nil {
		t.Fatal(err)
	}
	b50, b95 := waktuP95(t, 20, func() error { _, err := computeStats(ctx, pool, sid); return err })
	t.Logf("BARU  (%d post, sesi tak berubah): p50 %v  p95 %v", n, b50.Round(time.Millisecond), b95.Round(time.Millisecond))
	i := 0
	a50, a95 := waktuP95(t, 20, func() error {
		i++
		if err := tambahPost(ctx, pool, i, "post baru #BanjirJakarta"); err != nil {
			return err
		}
		_, err := computeStats(ctx, pool, sid)
		return err
	})
	t.Logf("BARU  (sesi aktif, +1 post tiap hitung): p50 %v  p95 %v", a50.Round(time.Millisecond), a95.Round(time.Millisecond))
	if os.Getenv("OPINI_STATS_TARGET") == "1" && b95 >= 150*time.Millisecond {
		t.Fatalf("p95 stats baru %v ≥ 150 ms", b95)
	}
}

// normalizeAll (versi lama): judul sudah di-lower tapi belum dinormalisasi seperti text_norm.
func normalizeAll(texts []string) []string {
	out := make([]string, len(texts))
	for i, t := range texts {
		out[i] = ingest.NormalizeText(t)
	}
	return out
}

// TestStatsSamaLamaBaru: keluaran computeStats (cache + inkremental) harus identik dengan versi lama
// pada sesi besar, termasuk setelah tiap jenis perubahan yang membatalkan (atau tidak) cache.
func TestStatsSamaLamaBaru(t *testing.T) {
	pool, sid := setupBesar(t, 3000)
	ctx := context.Background()
	banding := func(tahap string) {
		t.Helper()
		lama, err := computeStatsLama(ctx, pool, sid)
		if err != nil {
			t.Fatal(err)
		}
		baru, err := computeStats(ctx, pool, sid)
		if err != nil {
			t.Fatal(err)
		}
		samaStats(t, lama, baru, tahap)
		if len(baru.TopTerms) != 20 || len(baru.TopHashtags) == 0 || len(baru.TopLinks) == 0 || len(baru.TopVideos) == 0 {
			t.Fatalf("%s: data uji terlalu tipis: %+v", tahap, baru)
		}
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	banding("awal (dingin)")
	banding("cache panas")
	for i := range 5 {
		if err := tambahPost(ctx, pool, i, fmt.Sprintf("Waduk Pluit meluap lagi #PluitMeluap #BanjirJakarta %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	banding("post baru")
	// enrich: teks artikel penuh menggantikan cuplikan (top_terms & hashtag berubah)
	exec(`UPDATE posts SET text = text || ' #Enrich pompa pompa pompa air waduk', text_norm = text_norm || ' pompa pompa pompa air waduk'
WHERE platform = 'news' AND post_pk % 4 = 1`)
	banding("enrich teks")
	exec(`UPDATE posts SET title = 'Judul diganti total pompa jebol' WHERE post_pk IN (SELECT post_pk FROM posts WHERE platform = 'news' ORDER BY created_at DESC LIMIT 50)`)
	banding("judul berubah")
	exec(`UPDATE posts SET image_hash = md5('baru' || post_pk) WHERE platform = 'news' AND image_hash IS NULL AND post_pk % 2 = 0`)
	banding("thumbnail")
	exec(`UPDATE posts SET created_at = NULL WHERE post_pk % 97 = 0`)
	banding("created_at null")
	exec(`DELETE FROM post_links WHERE post_pk % 5 = 0`)
	banding("tautan dihapus")
	exec(`INSERT INTO post_links (post_pk, url, domain, kind) SELECT post_pk, 'https://baru.example/a', 'baru.example', 'news' FROM posts WHERE platform = 'x' AND post_pk % 3 = 1`)
	banding("tautan baru")
	exec(`INSERT INTO labels (post_pk, task, label, model_id, model_version) SELECT post_pk, 'sentiment', 'positif', 'm', 'v3' FROM posts WHERE post_pk % 3 = 0`)
	banding("label sentimen")
	exec(`UPDATE posts SET metrics = metrics || '{"view": 999999}', title = 'Video paling ditonton' WHERE platform = 'youtube' AND post_pk % 50 = 7`)
	banding("metrik video")
	exec(`DELETE FROM survey_authors WHERE author_pk % 2 = 0`)
	banding("crypto-shredding penulis")
	exec(`DELETE FROM run_items WHERE post_pk % 11 = 0`)
	banding("post keluar dari sesi")
	exec(`DELETE FROM posts WHERE post_pk % 13 = 0`)
	banding("post dihapus")

	// sesi kosong
	kosong := "6f1c2b3a-0000-4000-8000-0000000000ff"
	exec(`INSERT INTO search_sessions (id, query, mode) VALUES ($1, 'kosong', 'cepat')`, kosong)
	lama, err := computeStatsLama(ctx, pool, kosong)
	if err != nil {
		t.Fatal(err)
	}
	baru, err := computeStats(ctx, pool, kosong)
	if err != nil {
		t.Fatal(err)
	}
	samaStats(t, lama, baru, "sesi kosong")
}

// TestTopTermsSetara: jendela inkremental = ingest.TopTerms atas teks yang sama.
func TestTopTermsSetara(t *testing.T) {
	texts := []string{"banjir jakarta banjir jakarta di dki", "warga dki mengungsi banjir jakarta", "2026 12 x y banjir-banjir"}
	w := newTermWindow()
	for _, tx := range texts {
		w.apply(w.seqOf(ingest.NormalizeText(tx)), 1)
	}
	want := []Pair{}
	for _, tc := range ingest.TopTerms(normalizeAll(texts), 20) {
		want = append(want, Pair{tc.Term, tc.Count})
	}
	if got := w.top(20); !reflect.DeepEqual(got, want) {
		t.Fatalf("top terms\n got %v\nwant %v", got, want)
	}
}

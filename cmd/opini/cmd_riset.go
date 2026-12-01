package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/ingest"
	"github.com/opini-riset/opini/internal/jobs"
	"github.com/opini-riset/opini/internal/search"
	"github.com/opini-riset/opini/internal/store"
)

func init() {
	cli.Register(&cli.Command{
		Name: "riset-bukti",
		Usage: "bukti Mode Riset: buat satu sesi riset di DB UJI, jalankan worker collect, tunggu selesai, cetak query SQL bukti " +
			"--db <url DB uji> [--q banjir] [--days 7 | --since 2026-10-01 --until 2026-10-07] [--channels news,youtube] " +
			"[--wait 30m] [--sid <uuid sesi yang ada>]",
		Run: runRisetBukti,
	})
}

func runRisetBukti(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("riset-bukti", flag.ContinueOnError)
	dbURL := fs.String("db", "", "URL Postgres UJI (container opini-test-*); DB utama port 5433 ditolak")
	q := fs.String("q", "banjir", "kata kunci")
	days := fs.Int("days", 7, "rentang hari ke belakang (diabaikan bila --since diisi)")
	sinceS := fs.String("since", "", "tanggal mulai YYYY-MM-DD (WIB) untuk rentang lampau")
	untilS := fs.String("until", "", "tanggal akhir YYYY-MM-DD (WIB, inklusif); kosong = sekarang")
	channels := fs.String("channels", "news,youtube", "kanal dipisah koma")
	wait := fs.Duration("wait", 30*time.Minute, "batas waktu menunggu sesi selesai")
	sid := fs.String("sid", "", "hanya cetak bukti untuk sesi yang sudah ada (tanpa membuat sesi/worker)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*dbURL) == "" {
		return errors.New("--db wajib (URL DB uji, mis. postgres://opini:test@127.0.0.1:<port>/opini?sslmode=disable)")
	}
	// URL DB utama dari konfigurasi (bila dapat dimuat) untuk pengaman host:port.
	cfg, cfgErr := config.Load()
	mainURL := ""
	if cfgErr == nil {
		mainURL = cfg.DBURL
	}
	if err := checkTestDB(*dbURL, mainURL); err != nil {
		return err
	}
	now := time.Now()
	since, until, err := risetRange(*days, *sinceS, *untilS, now)
	if err != nil {
		return err
	}
	pool, err := store.Open(ctx, *dbURL)
	if err != nil {
		return fmt.Errorf("buka db uji: %w", err)
	}
	defer pool.Close()
	if *sid != "" {
		return printEvidence(ctx, os.Stdout, pool, *sid)
	}

	if cfgErr != nil {
		return fmt.Errorf("muat konfigurasi: %w", cfgErr)
	}
	cfg.DBURL = *dbURL
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	if err := store.MigrateUp(ctx, *dbURL); err != nil {
		return fmt.Errorf("migrasi db uji: %w", err)
	}
	rc, err := jobs.NewClient(ctx, pool, cfg, log, false)
	if err != nil {
		return err
	}
	// Worker hanya antrean collect (+ collect_riset untuk run Riset deep): thumbs/enrich/linkresolve tidak
	// dibutuhkan untuk bukti jumlah & dedup (dan tidak menulis thumbnail uji ke folder data utama).
	wctx, stopWorker := context.WithCancel(ctx)
	defer stopWorker()
	werr := make(chan error, 1)
	go func() {
		werr <- jobs.StartQueues(wctx, cfg, pool, log, map[string]int{jobs.QueueCollect: jobs.DefaultQueues[jobs.QueueCollect],
			jobs.QueueCollectRiset: jobs.DefaultQueues[jobs.QueueCollectRiset]})
	}()

	req := search.CreateReq{
		Query:    strings.Join(strings.Fields(*q), " "),
		Channels: splitComma(*channels),
		Since:    since,
		Until:    until,
		Mode:     search.ModeRiset,
	}
	id, err := search.CreateSession(ctx, pool, rc, 0, req)
	if err != nil {
		return fmt.Errorf("buat sesi riset: %w", err)
	}
	fmt.Printf("sesi riset %s dibuat: q=%q rentang=%s..%s kanal=%v\n", id, req.Query,
		req.Since.In(search.WIB).Format("2006-01-02 15:04"), req.Until.In(search.WIB).Format("2006-01-02 15:04"), req.Channels)
	start := time.Now()
	deadline := time.After(*wait)
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for done := false; !done; {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-werr:
			return fmt.Errorf("worker berhenti: %w", err)
		case <-deadline:
			fmt.Printf("batas waktu %s habis — bukti dicetak apa adanya\n", *wait)
			done = true
		case <-tick.C:
			var status string
			var items int
			if err := pool.QueryRow(ctx, `SELECT s.status, (SELECT count(DISTINCT ri.post_pk) FROM run_items ri
				JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = s.id)
				FROM search_sessions s WHERE s.id = $1::uuid`, id).Scan(&status, &items); err != nil {
				return fmt.Errorf("progres sesi: %w", err)
			}
			fmt.Printf("  %5.0fs status=%s item=%d\n", time.Since(start).Seconds(), status, items)
			done = status == "selesai"
		}
	}
	fmt.Printf("durasi sesi: %s\n\n", time.Since(start).Round(time.Second))
	stopWorker()
	return printEvidence(ctx, os.Stdout, pool, id)
}

// checkTestDB menolak DB utama (K-11): URL diurai dengan pgx.ParseConfig (URL maupun DSN key=value),
// lalu ditolak bila port 5433 (port DB utama, deploy/docker-compose.yml) atau host:port sama dengan
// DB utama dari konfigurasi. Host fallback (multi-host) ikut diperiksa.
func checkTestDB(testURL, mainURL string) error {
	tc, err := pgx.ParseConfig(testURL)
	if err != nil {
		return fmt.Errorf("--db tidak valid: %w", err)
	}
	type hp struct {
		host string
		port uint16
	}
	norm := func(h string) string {
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "localhost" || h == "::1" || h == "[::1]" {
			return "127.0.0.1"
		}
		return h
	}
	targets := []hp{{norm(tc.Host), tc.Port}}
	for _, f := range tc.Fallbacks {
		targets = append(targets, hp{norm(f.Host), f.Port})
	}
	var mains []hp
	if strings.TrimSpace(mainURL) != "" {
		if mc, err := pgx.ParseConfig(mainURL); err == nil {
			mains = append(mains, hp{norm(mc.Host), mc.Port})
			for _, f := range mc.Fallbacks {
				mains = append(mains, hp{norm(f.Host), f.Port})
			}
		}
	}
	for _, t := range targets {
		if t.port == 5433 {
			return errors.New("riset-bukti menolak DB utama (port 5433): pakai container uji opini-test-*")
		}
		for _, m := range mains {
			if t == m {
				return fmt.Errorf("riset-bukti menolak DB utama (%s:%d sama dengan OPINI_DB_URL): pakai container uji opini-test-*", t.host, t.port)
			}
		}
	}
	return nil
}

// risetRange rentang sesi bukti: --since/--until (tanggal WIB; until inklusif sampai 23:59:59, maks now)
// atau --days ke belakang dari now.
func risetRange(days int, sinceS, untilS string, now time.Time) (time.Time, time.Time, error) {
	if strings.TrimSpace(sinceS) == "" {
		if strings.TrimSpace(untilS) != "" {
			return time.Time{}, time.Time{}, errors.New("--until butuh --since")
		}
		if days < 1 || days > search.MaxRisetDays {
			return time.Time{}, time.Time{}, fmt.Errorf("--days harus 1..%d", search.MaxRisetDays)
		}
		return now.Add(-time.Duration(days) * 24 * time.Hour), now, nil
	}
	since, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(sinceS), search.WIB)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("--since tidak valid: %w", err)
	}
	until := now
	if strings.TrimSpace(untilS) != "" {
		u, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(untilS), search.WIB)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("--until tidak valid: %w", err)
		}
		until = u.Add(24*time.Hour - time.Second)
	}
	if until.After(now) {
		until = now
	}
	if !since.Before(until) {
		return time.Time{}, time.Time{}, errors.New("--since harus sebelum --until")
	}
	if until.Sub(since) > time.Duration(search.MaxRisetDays)*24*time.Hour {
		return time.Time{}, time.Time{}, fmt.Errorf("rentang maksimal %d hari", search.MaxRisetDays)
	}
	return since, until, nil
}

func splitComma(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// sessionPosts CTE post milik sesi ($1 = id sesi).
const sessionPosts = `WITH sp AS (SELECT DISTINCT ri.post_pk FROM run_items ri
  JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = $1::uuid)
`

// rangeClass ekspresi SQL kelas tanggal satu post terhadap rentang sesi s (alias p = posts):
//   - 'tak_terverifikasi': created_at kosong / presisi unknown (mis. video YouTube rentang lampau yang tanggal
//     perkiraannya berbutir bulan — dropCoarseDates); TIDAK dihitung sebagai item dalam rentang;
//   - 'dalam_rentang': exact/relative di dalam [since, until], day dalam toleransi ±1 hari;
//   - 'luar_rentang': selebihnya.
const rangeClass = `CASE
    WHEN p.created_at IS NULL OR p.created_at_precision NOT IN ('exact','relative','day') THEN 'tak_terverifikasi'
    WHEN (p.created_at_precision IN ('exact','relative') AND p.created_at BETWEEN s.since AND s.until)
      OR (p.created_at_precision = 'day' AND p.created_at BETWEEN s.since - interval '1 day' AND s.until + interval '1 day')
      THEN 'dalam_rentang'
    ELSE 'luar_rentang' END`

// rangeByCollector item per collector menurut kelas tanggal ($1 = id sesi).
const rangeByCollector = sessionPosts + `, k AS (SELECT p.platform, p.collector, ` + rangeClass + ` AS kelas
  FROM posts p JOIN sp USING (post_pk), search_sessions s WHERE s.id = $1::uuid)
SELECT platform, collector, count(*) FILTER (WHERE kelas = 'dalam_rentang') AS dalam_rentang,
  count(*) FILTER (WHERE kelas = 'tak_terverifikasi') AS tanggal_tak_terverifikasi,
  count(*) FILTER (WHERE kelas = 'luar_rentang') AS luar_rentang, count(*) AS total
FROM k GROUP BY ROLLUP (platform, collector) ORDER BY 1, 2`

// rangeTotals jumlah item sesi per kelas tanggal (lihat rangeClass).
func rangeTotals(ctx context.Context, pool *pgxpool.Pool, sid string) (inRange, unverified, outRange int, err error) {
	err = pool.QueryRow(ctx, sessionPosts+`, k AS (SELECT `+rangeClass+` AS kelas
  FROM posts p JOIN sp USING (post_pk), search_sessions s WHERE s.id = $1::uuid)
SELECT count(*) FILTER (WHERE kelas = 'dalam_rentang'), count(*) FILTER (WHERE kelas = 'tak_terverifikasi'),
  count(*) FILTER (WHERE kelas = 'luar_rentang') FROM k`, sid).Scan(&inRange, &unverified, &outRange)
	if err != nil {
		err = fmt.Errorf("hitung kelas tanggal: %w", err)
	}
	return inRange, unverified, outRange, err
}

// evidenceQueries query SQL bukti (parameter $1 = id sesi). Semua dibatasi ke post milik sesi.
// key dipakai test; mustBeEmpty = kriteria lulus "0 baris".
var evidenceQueries = []struct {
	key, title, sql string
	mustBeEmpty     bool
}{
	{"runs", "Run per collector (status, item)", `SELECT collector, count(*) AS runs, string_agg(DISTINCT status, ',') AS status,
  sum(items_found) AS items_found
FROM collection_runs WHERE search_session_id = $1::uuid GROUP BY collector ORDER BY collector`, false},
	{"total", "Total item unik per platform/collector", sessionPosts + `SELECT p.platform, p.collector, count(*) AS items, min(p.created_at) AS published_min, max(p.created_at) AS published_max
FROM posts p JOIN sp USING (post_pk) GROUP BY ROLLUP (p.platform, p.collector) ORDER BY 1, 2`, false},
	{"precision", "Presisi tanggal per platform", sessionPosts + `SELECT p.platform, p.created_at_precision, count(*) FROM posts p JOIN sp USING (post_pk) GROUP BY 1, 2 ORDER BY 1, 2`, false},
	{"dup_native", "Duplikat (platform, native_id) — sanity UNIQUE constraint (tautologis: selalu 0)", sessionPosts + `SELECT p.platform, p.native_id, count(*) FROM posts p JOIN sp USING (post_pk)
GROUP BY p.platform, p.native_id HAVING count(*) > 1`, true},
	{"dup_url_norm", "Duplikat URL berita ternormalisasi agresif (host tanpa www./m./amp., tanpa query/fragmen, tanpa /amp & '/' akhir) — harus 0 baris", sessionPosts + `SELECT x.norm, count(*), string_agg(DISTINCT x.collector, ',') AS collector FROM (
  SELECT regexp_replace(regexp_replace(lower(split_part(split_part(COALESCE(p.canonical_url, p.source_url), '#', 1), '?', 1)),
    '^https?://(www\.|m\.|amp\.)?', ''), '(/amp)?/*$', '') AS norm, p.collector
  FROM posts p JOIN sp USING (post_pk) WHERE p.platform = 'news') x
GROUP BY 1 HAVING count(*) > 1 ORDER BY 2 DESC LIMIT 20`, true},
	{"dup_title", "Judul identik (berita, lintas outlet) — baris ganda", sessionPosts + `SELECT lower(p.title) AS judul, count(*), string_agg(DISTINCT p.outlet, ',') AS outlet FROM posts p JOIN sp USING (post_pk)
WHERE p.platform = 'news' GROUP BY 1 HAVING count(*) > 1 ORDER BY 2 DESC LIMIT 20`, true},
	{"out_of_range", "Item di luar rentang sesi (exact/relative ketat; day ±1 hari) — harus 0 baris", sessionPosts + `SELECT p.platform, p.created_at_precision, count(*) FROM posts p JOIN sp USING (post_pk), search_sessions s
WHERE s.id = $1::uuid AND (
  (p.created_at_precision IN ('exact','relative') AND (p.created_at < s.since OR p.created_at > s.until))
  OR (p.created_at_precision = 'day' AND (p.created_at < s.since - interval '1 day' OR p.created_at > s.until + interval '1 day')))
GROUP BY 1, 2`, true},
	{"range_collector", "Item per collector menurut tanggal: dalam rentang (terverifikasi) / tanggal tak terverifikasi (TIDAK dihitung dalam rentang) / luar rentang", rangeByCollector, false},
	{"undated", "Item tanpa tanggal (presisi unknown / created_at kosong) — tidak bisa dicek rentangnya", sessionPosts + `SELECT p.platform, p.collector, count(*) FROM posts p JOIN sp USING (post_pk)
WHERE p.created_at IS NULL OR p.created_at_precision = 'unknown' GROUP BY 1, 2`, false},
}

// printEvidence menjalankan evidenceQueries dan menghitung near-duplikat MinHash (LSH + Jaccard ≥ 0,8).
func printEvidence(ctx context.Context, w io.Writer, pool *pgxpool.Pool, sid string) error {
	fmt.Fprintf(w, "== Bukti sesi riset %s ==\n", sid)
	var failed []string
	for _, eq := range evidenceQueries {
		fmt.Fprintf(w, "\n-- %s\n%s;\n", eq.title, strings.ReplaceAll(eq.sql, "$1::uuid", "'"+sid+"'::uuid"))
		n, err := printQuery(ctx, w, pool, eq.sql, sid)
		if err != nil {
			return fmt.Errorf("%s: %w", eq.title, err)
		}
		if eq.mustBeEmpty && n > 0 {
			failed = append(failed, eq.key)
		}
	}
	pairs, clusters, members, n, err := nearDups(ctx, pool, sid, 0.8)
	if err != nil {
		return err
	}
	var total int
	if err := pool.QueryRow(ctx, sessionPosts+`SELECT count(*) FROM sp`, sid).Scan(&total); err != nil {
		return fmt.Errorf("hitung item sesi: %w", err)
	}
	fmt.Fprintf(w, "\n-- Near-duplikat MinHash (LSH 32×4, Jaccard ≥ 0,8) atas %d post bertanda tangan\n", n)
	fmt.Fprintf(w, "pasangan=%d klaster=%d anggota_klaster=%d\n", pairs, clusters, members)
	fmt.Fprintf(w, "item unik (baris) = %d; item unik setelah klaster near-dup digabung (1 per klaster) = %d\n",
		total, total-members+clusters)
	inRange, unverified, outRange, err := rangeTotals(ctx, pool, sid)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "item dalam rentang (tanggal terverifikasi) = %d; tanggal tak terverifikasi (tidak dihitung dalam rentang) = %d; luar rentang = %d\n",
		inRange, unverified, outRange)
	if len(failed) > 0 {
		fmt.Fprintf(w, "\nKRITERIA GAGAL (harus 0 baris): %s\n", strings.Join(failed, ", "))
	} else {
		fmt.Fprintf(w, "\nsemua kriteria '0 baris' terpenuhi\n")
	}
	return nil
}

func printQuery(ctx context.Context, w io.Writer, pool *pgxpool.Pool, sql, sid string) (int, error) {
	rows, err := pool.Query(ctx, sql, sid)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	var head []string
	for _, f := range rows.FieldDescriptions() {
		head = append(head, f.Name)
	}
	fmt.Fprintln(tw, strings.Join(head, "\t"))
	n := 0
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			return n, err
		}
		cells := make([]string, len(vals))
		for i, v := range vals {
			switch x := v.(type) {
			case nil:
				cells[i] = "∅"
			case time.Time:
				cells[i] = x.In(search.WIB).Format("2006-01-02 15:04 MST")
			default:
				s := fmt.Sprint(x)
				if r := []rune(s); len(r) > 70 {
					s = string(r[:70]) + "…"
				}
				cells[i] = s
			}
		}
		fmt.Fprintln(tw, strings.Join(cells, "\t"))
		n++
	}
	if err := rows.Err(); err != nil {
		return n, err
	}
	if err := tw.Flush(); err != nil {
		return n, err
	}
	fmt.Fprintf(w, "(%d baris)\n", n)
	return n, nil
}

// nearDups menghitung pasangan & klaster near-duplikat di antara post sesi (union-find atas kandidat LSH).
func nearDups(ctx context.Context, pool *pgxpool.Pool, sid string, thr float64) (pairs, clusters, members, n int, err error) {
	rows, err := pool.Query(ctx, `SELECT DISTINCT p.post_pk, p.minhash FROM posts p JOIN run_items ri ON ri.post_pk = p.post_pk
		JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = $1::uuid AND p.minhash IS NOT NULL
		AND p.platform IN ($2, $3)`, sid, collect.News, collect.YouTube)
	if err != nil {
		return 0, 0, 0, 0, fmt.Errorf("muat minhash: %w", err)
	}
	var pks []int64
	var sigs [][]int64
	for rows.Next() {
		var pk int64
		var sig []int64
		if err := rows.Scan(&pk, &sig); err != nil {
			rows.Close()
			return 0, 0, 0, 0, fmt.Errorf("scan minhash: %w", err)
		}
		if len(sig) == ingest.NumHashes {
			pks = append(pks, pk)
			sigs = append(sigs, sig)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, 0, 0, fmt.Errorf("baca minhash: %w", err)
	}
	parent := make([]int, len(pks))
	for i := range parent {
		parent[i] = i
	}
	find := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	buckets := map[string][]int{}
	for i, s := range sigs {
		for _, k := range ingest.BandKeys(s) {
			buckets[k] = append(buckets[k], i)
		}
	}
	seen := map[[2]int]bool{}
	for _, idx := range buckets {
		for a := 0; a < len(idx); a++ {
			for b := a + 1; b < len(idx); b++ {
				key := [2]int{idx[a], idx[b]}
				if seen[key] {
					continue
				}
				seen[key] = true
				if ingest.Jaccard(sigs[idx[a]], sigs[idx[b]]) >= thr {
					pairs++
					parent[find(idx[a])] = find(idx[b])
				}
			}
		}
	}
	size := map[int]int{}
	for i := range pks {
		size[find(i)]++
	}
	for _, s := range size {
		if s > 1 {
			clusters++
			members += s
		}
	}
	return pairs, clusters, members, len(pks), nil
}

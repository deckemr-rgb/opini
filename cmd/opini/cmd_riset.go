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
			"--db <url DB uji> [--q banjir] [--days 7] [--channels news,youtube] [--wait 30m] [--sid <uuid sesi yang ada>]",
		Run: runRisetBukti,
	})
}

func runRisetBukti(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("riset-bukti", flag.ContinueOnError)
	dbURL := fs.String("db", "", "URL Postgres UJI (container opini-test-*); DB utama port 5433 ditolak")
	q := fs.String("q", "banjir", "kata kunci")
	days := fs.Int("days", 7, "rentang hari ke belakang")
	channels := fs.String("channels", "news,youtube", "kanal dipisah koma")
	wait := fs.Duration("wait", 30*time.Minute, "batas waktu menunggu sesi selesai")
	sid := fs.String("sid", "", "hanya cetak bukti untuk sesi yang sudah ada (tanpa membuat sesi/worker)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*dbURL) == "" {
		return errors.New("--db wajib (URL DB uji, mis. postgres://opini:test@127.0.0.1:<port>/opini?sslmode=disable)")
	}
	if strings.Contains(*dbURL, ":5433/") {
		return errors.New("riset-bukti menolak DB utama (port 5433): pakai container uji opini-test-*")
	}
	if *days < 1 || *days > search.MaxRisetDays {
		return fmt.Errorf("--days harus 1..%d", search.MaxRisetDays)
	}
	pool, err := store.Open(ctx, *dbURL)
	if err != nil {
		return fmt.Errorf("buka db uji: %w", err)
	}
	defer pool.Close()
	if *sid != "" {
		return printEvidence(ctx, os.Stdout, pool, *sid)
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("muat konfigurasi: %w", err)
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
	// Worker hanya antrean collect: thumbs/enrich/linkresolve tidak dibutuhkan untuk bukti jumlah & dedup
	// (dan tidak menulis thumbnail uji ke folder data utama).
	wctx, stopWorker := context.WithCancel(ctx)
	defer stopWorker()
	werr := make(chan error, 1)
	go func() {
		werr <- jobs.StartQueues(wctx, cfg, pool, log, map[string]int{jobs.QueueCollect: jobs.DefaultQueues[jobs.QueueCollect]})
	}()

	now := time.Now()
	req := search.CreateReq{
		Query:    strings.Join(strings.Fields(*q), " "),
		Channels: splitComma(*channels),
		Since:    now.Add(-time.Duration(*days) * 24 * time.Hour),
		Until:    now,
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

func splitComma(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// evidenceQueries query SQL bukti (parameter $1 = id sesi). Semua dibatasi ke post milik sesi.
var evidenceQueries = []struct{ title, sql string }{
	{"Run per collector (status, item)", `SELECT collector, count(*) AS runs, string_agg(DISTINCT status, ',') AS status,
  sum(items_found) AS items_found
FROM collection_runs WHERE search_session_id = $1::uuid GROUP BY collector ORDER BY collector`},
	{"Total item unik per platform/collector", `WITH sp AS (SELECT DISTINCT ri.post_pk FROM run_items ri
  JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = $1::uuid)
SELECT p.platform, p.collector, count(*) AS items, min(p.created_at) AS published_min, max(p.created_at) AS published_max
FROM posts p JOIN sp USING (post_pk) GROUP BY ROLLUP (p.platform, p.collector) ORDER BY 1, 2`},
	{"Presisi tanggal per platform", `WITH sp AS (SELECT DISTINCT ri.post_pk FROM run_items ri
  JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = $1::uuid)
SELECT p.platform, p.created_at_precision, count(*) FROM posts p JOIN sp USING (post_pk) GROUP BY 1, 2 ORDER BY 1, 2`},
	{"Duplikat (platform, native_id) — harus 0 baris", `WITH sp AS (SELECT DISTINCT ri.post_pk FROM run_items ri
  JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = $1::uuid)
SELECT p.platform, p.native_id, count(*) FROM posts p JOIN sp USING (post_pk)
GROUP BY p.platform, p.native_id HAVING count(*) > 1`},
	{"Duplikat URL kanonik (COALESCE(canonical_url, source_url)) — harus 0 baris", `WITH sp AS (SELECT DISTINCT ri.post_pk FROM run_items ri
  JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = $1::uuid)
SELECT COALESCE(p.canonical_url, p.source_url) AS url, count(*) FROM posts p JOIN sp USING (post_pk)
GROUP BY 1 HAVING count(*) > 1`},
	{"Judul identik antar-outlet (berita) — baris ganda", `WITH sp AS (SELECT DISTINCT ri.post_pk FROM run_items ri
  JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = $1::uuid)
SELECT lower(p.title) AS judul, count(*), string_agg(DISTINCT p.outlet, ',') AS outlet FROM posts p JOIN sp USING (post_pk)
WHERE p.platform = 'news' GROUP BY 1 HAVING count(*) > 1 ORDER BY 2 DESC LIMIT 20`},
	{"Item di luar rentang sesi (presisi exact/relative)", `WITH sp AS (SELECT DISTINCT ri.post_pk FROM run_items ri
  JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = $1::uuid)
SELECT p.platform, count(*) FROM posts p JOIN sp USING (post_pk), search_sessions s
WHERE s.id = $1::uuid AND p.created_at_precision IN ('exact','relative')
  AND (p.created_at < s.since OR p.created_at > s.until) GROUP BY 1`},
}

// printEvidence menjalankan evidenceQueries dan menghitung near-duplikat MinHash (LSH + Jaccard ≥ 0,8).
func printEvidence(ctx context.Context, w io.Writer, pool *pgxpool.Pool, sid string) error {
	fmt.Fprintf(w, "== Bukti sesi riset %s ==\n", sid)
	for _, eq := range evidenceQueries {
		fmt.Fprintf(w, "\n-- %s\n%s;\n", eq.title, strings.ReplaceAll(eq.sql, "$1::uuid", "'"+sid+"'::uuid"))
		if err := printQuery(ctx, w, pool, eq.sql, sid); err != nil {
			return fmt.Errorf("%s: %w", eq.title, err)
		}
	}
	pairs, clusters, n, err := nearDups(ctx, pool, sid, 0.8)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "\n-- Near-duplikat MinHash (LSH 32×4, Jaccard ≥ 0,8) atas %d post bertanda tangan\n", n)
	fmt.Fprintf(w, "pasangan=%d klaster=%d (baris tetap unik; near-dup dihitung sebagai klaster, bukan baris ganda)\n", pairs, clusters)
	return nil
}

func printQuery(ctx context.Context, w io.Writer, pool *pgxpool.Pool, sql, sid string) error {
	rows, err := pool.Query(ctx, sql, sid)
	if err != nil {
		return err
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
			return err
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
		return err
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(w, "(%d baris)\n", n)
	return nil
}

// nearDups menghitung pasangan & klaster near-duplikat di antara post sesi (union-find atas kandidat LSH).
func nearDups(ctx context.Context, pool *pgxpool.Pool, sid string, thr float64) (pairs, clusters, n int, err error) {
	rows, err := pool.Query(ctx, `SELECT DISTINCT p.post_pk, p.minhash FROM posts p JOIN run_items ri ON ri.post_pk = p.post_pk
		JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = $1::uuid AND p.minhash IS NOT NULL
		AND p.platform IN ($2, $3)`, sid, collect.News, collect.YouTube)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("muat minhash: %w", err)
	}
	var pks []int64
	var sigs [][]int64
	for rows.Next() {
		var pk int64
		var sig []int64
		if err := rows.Scan(&pk, &sig); err != nil {
			rows.Close()
			return 0, 0, 0, fmt.Errorf("scan minhash: %w", err)
		}
		if len(sig) == ingest.NumHashes {
			pks = append(pks, pk)
			sigs = append(sigs, sig)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, 0, fmt.Errorf("baca minhash: %w", err)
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
		}
	}
	return pairs, clusters, len(pks), nil
}

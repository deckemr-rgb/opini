package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/opini-riset/opini/internal/bench"
	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/nlp"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/search"
	"github.com/opini-riset/opini/internal/store"
)

func init() {
	cli.Register(&cli.Command{
		Name:  "bench encoder",
		Usage: "ukur throughput encoder ONNX (build gpu): --device cpu|cuda --n 2000 --batch 64",
		Run:   runBenchEncoder,
	})
	cli.Register(&cli.Command{
		Name: "bench pg",
		Usage: "bench Postgres M0b(5) di DB UJI: muat N post sintetis (COPY + jalur ingest), ukur upsert/ukuran/FTS " +
			"--db <url DB uji> [--n 1000000] [--upsert 50000] [--reupsert 10000] [--fts-runs 5] [--skip-load] [--json]",
		Run: runBenchPG,
	})
}

func runBenchPG(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bench pg", flag.ContinueOnError)
	dbURL := fs.String("db", "", "URL Postgres UJI (container opini-test-*); DB utama port 5433 ditolak")
	n := fs.Int("n", 1_000_000, "total post sintetis (muat massal + jalur ingest)")
	upsertN := fs.Int("upsert", 50_000, "post yang dimuat lewat ingest.Upsert (bagian dari --n)")
	reupsertN := fs.Int("reupsert", 10_000, "post ingest yang di-upsert ulang (jalur UPDATE)")
	copyBatch := fs.Int("copy-batch", 2000, "post per transaksi COPY (= satu sesi sintetis)")
	workers := fs.Int("workers", 0, "goroutine penyiap baris massal (0 = min(6, NumCPU-1))")
	seed := fs.Uint64("seed", 42, "seed generator")
	ftsRuns := fs.Int("fts-runs", 5, "putaran FTS (putaran 1 = dingin, sisanya hangat)")
	skipLoad := fs.Bool("skip-load", false, "lewati pemuatan: ukur ukuran + FTS data yang ada (mis. setelah restart container)")
	asJSON := fs.Bool("json", false, "keluaran JSON lengkap")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("bench pg: %w", err)
	}
	if strings.TrimSpace(*dbURL) == "" {
		return errors.New("bench pg: --db wajib (URL DB uji, mis. postgres://opini:test@127.0.0.1:<port>/opini?sslmode=disable)")
	}
	mainURL := ""
	if cfg, err := config.Load(); err == nil {
		mainURL = cfg.DBURL
	}
	if err := checkTestDB(*dbURL, mainURL); err != nil {
		return fmt.Errorf("bench pg: %w", err)
	}
	rowsSQL, countSQL, page := search.ExplorerSQL()
	p := bench.PGParams{N: *n, UpsertN: *upsertN, ReupsertN: *reupsertN, CopyBatch: *copyBatch, Workers: *workers,
		Gen: bench.GenParams{Seed: *seed}, FTSRuns: *ftsRuns, RowsSQL: rowsSQL, CountSQL: countSQL, PageSize: page, SkipLoad: *skipLoad}
	if err := p.Validate(); err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if !*skipLoad {
		if err := store.MigrateUp(ctx, *dbURL); err != nil {
			return fmt.Errorf("bench pg: migrasi db uji: %w", err)
		}
	}
	pool, err := store.Open(ctx, *dbURL)
	if err != nil {
		return fmt.Errorf("bench pg: buka db uji: %w", err)
	}
	defer pool.Close()
	// kunci instans acak sekali pakai: DB uji tidak boleh memakai kunci asli di secrets\
	kb := make([]byte, pseudo.KeySize)
	if _, err := rand.Read(kb); err != nil {
		return fmt.Errorf("bench pg: kunci acak: %w", err)
	}
	keys, err := pseudo.NewKeys(base64.StdEncoding.EncodeToString(kb))
	if err != nil {
		return fmt.Errorf("bench pg: %w", err)
	}
	t0 := time.Now()
	res, err := bench.RunPG(ctx, pool, keys, p, log)
	if err != nil {
		return fmt.Errorf("bench pg: %w", err)
	}
	log.Info("bench pg selesai", "detik", time.Since(t0).Seconds())
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	return printBenchPG(os.Stdout, res)
}

func mib(b int64) string { return fmt.Sprintf("%.1f MiB", float64(b)/(1<<20)) }

func printBenchPG(w io.Writer, r bench.PGResult) error {
	fmt.Fprintf(w, "BENCH pg server=%s shared_buffers=%s work_mem=%s pgvector=%s params=%v\n",
		r.Server["server_version"], r.Server["shared_buffers"], r.Server["work_mem"], r.Server["pgvector"], r.Params)
	fmt.Fprintf(w, "RTT SELECT 1: p50=%.2fms p95=%.2fms\n", r.RTT.P50, r.RTT.P95)
	phase := func(name string, ph *bench.PhaseResult) {
		if ph == nil {
			return
		}
		fmt.Fprintf(w, "%-22s post=%d detik=%.1f post/detik=%.0f batch_p50=%.1fms batch_p95=%.1fms",
			name, ph.Posts, ph.Seconds, ph.PostsPerSec, ph.Batch.P50, ph.Batch.P95)
		if ph.DBSeconds > 0 {
			fmt.Fprintf(w, " waktu_db=%.1fs", ph.DBSeconds)
		}
		fmt.Fprintln(w)
	}
	phase("muat massal (COPY)", r.Bulk)
	phase("upsert ingest (baru)", r.Upsert)
	phase("upsert ingest (ulang)", r.Reupsert)
	if r.VacuumSec > 0 {
		fmt.Fprintf(w, "ANALYZE pasca-massal=%.1fs VACUUM ANALYZE akhir=%.1fs\n", r.Analyze1Sec, r.VacuumSec)
	}
	fmt.Fprintf(w, "ukuran DB=%s per platform=%v\n", mib(r.DBBytes), r.PlatformRows)
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "tabel\tbaris\ttotal\theap\ttoast\tindeks")
	for _, t := range r.Tables {
		fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\t%s\n", t.Name, t.Rows, mib(t.TotalBytes), mib(t.HeapBytes), mib(t.ToastBytes), mib(t.IndexBytes))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	tw = tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "indeks\ttabel\tmetode\tukuran")
	for _, x := range r.Indexes {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", x.Name, x.Table, x.Method, mib(x.Bytes))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	f := r.FTS
	fmt.Fprintf(w, "FTS %d kueri x %d putaran (kartu LIMIT 100 + total count)\n", f.Queries, f.Runs)
	fmt.Fprintf(w, "  dingin: kartu p50=%.1f p95=%.1f | total p50=%.1f p95=%.1f | gabungan p50=%.1f p95=%.1f ms\n",
		f.ColdRows.P50, f.ColdRows.P95, f.ColdCount.P50, f.ColdCount.P95, f.ColdTotal.P50, f.ColdTotal.P95)
	fmt.Fprintf(w, "  hangat: kartu p50=%.1f p95=%.1f | total p50=%.1f p95=%.1f | gabungan p50=%.1f p95=%.1f ms (n=%d)\n",
		f.WarmRows.P50, f.WarmRows.P95, f.WarmCount.P50, f.WarmCount.P95, f.WarmTotal.P50, f.WarmTotal.P95, f.WarmTotal.N)
	tw = tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "kueri\thit\tdingin_ms\thangat_p50_ms")
	for _, q := range f.PerQuery {
		fmt.Fprintf(tw, "%s\t%d\t%.1f\t%.1f\n", q.Q, q.Hits, q.ColdMS, q.WarmP50)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "kueri terlambat (hangat): %q\n%s", f.Slowest, f.Plan)
	return err
}

// defaultModelDir: di container opini-gpu model di-mount ke /models; di Windows pakai OPINI_DATA.
func defaultModelDir() string { return modelDir("indonesian-roberta-sentiment") }

// modelDir mengembalikan folder model ONNX bernama name.
func modelDir(name string) string {
	if v := os.Getenv("OPINI_MODELS_DIR"); v != "" {
		return filepath.Join(v, "onnx", name)
	}
	if fi, err := os.Stat("/models"); err == nil && fi.IsDir() {
		return "/models/onnx/" + name
	}
	return `E:\opini-data\models\onnx\` + name
}

func runBenchEncoder(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bench encoder", flag.ContinueOnError)
	device := fs.String("device", "cpu", "cpu|cuda")
	n := fs.Int("n", 2000, "jumlah post")
	batch := fs.Int("batch", 64, "ukuran batch")
	warmup := fs.Int("warmup", 3, "batch pemanasan (tidak diukur)")
	model := fs.String("model", defaultModelDir(), "folder model ONNX (model.onnx + tokenizer.json)")
	ortLib := fs.String("ort-lib", os.Getenv("OPINI_ORT_LIB"), "path libonnxruntime.so (kosong = /usr/lib)")
	verbose := fs.Bool("ort-verbose", false, "log ORT VERBOSE (bukti penempatan node ke CUDAExecutionProvider)")
	threads := fs.Int("threads", 0, "intra-op threads ORT (0 = default)")
	asJSON := fs.Bool("json", false, "keluaran JSON satu baris")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("bench encoder: %w", err)
	}
	dev, err := nlp.ParseDevice(*device)
	if err != nil {
		return err
	}
	p := bench.EncoderParams{N: *n, Batch: *batch, Warmup: *warmup, Seed: 42}
	if err := p.Validate(); err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	t0 := time.Now()
	clf, err := nlp.New(ctx, nlp.Options{ModelPath: *model, Device: dev, OrtLibPath: *ortLib, OrtVerbose: *verbose, IntraThread: *threads})
	if err != nil {
		if errors.Is(err, nlp.ErrButuhBuildGPU) {
			return fmt.Errorf("bench encoder: %w — jalankan lewat image opini-gpu (lihat docs/BENCH.md)", err)
		}
		return fmt.Errorf("bench encoder: %w", err)
	}
	defer func() {
		if cerr := clf.Close(); cerr != nil {
			log.Warn("tutup classifier", "err", cerr)
		}
	}()
	log.Info("sesi ORT siap", "device", dev, "model", *model, "muat_detik", time.Since(t0).Seconds())

	counts := map[string]int{}
	res, err := bench.RunEncoder(bench.ClassifierFunc(func(texts []string) (int, error) {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		labels, err := clf.ClassifyBatch(texts)
		for _, l := range labels {
			counts[l.Label]++
		}
		return len(labels), err
	}), p)
	if err != nil {
		return fmt.Errorf("bench encoder: %w", err)
	}
	res.Device = string(dev)
	res.LabelCounts = counts
	return printBench(os.Stdout, res, *asJSON)
}

func printBench(w io.Writer, r bench.EncoderResult, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(r)
	}
	_, err := fmt.Fprintf(w, "BENCH encoder device=%s n=%d batch=%d detik=%.2f post/detik=%.1f p50_batch=%.1fms p95_batch=%.1fms rata2_karakter=%.0f label=%v\n",
		r.Device, r.N, r.Batch, r.Seconds, r.PostsPerSec, r.P50BatchMS, r.P95BatchMS, r.AvgChars, r.LabelCounts)
	return err
}

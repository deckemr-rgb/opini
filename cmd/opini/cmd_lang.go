package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/jobs"
	"github.com/opini-riset/opini/internal/lang"
	"github.com/opini-riset/opini/internal/logx"
	"github.com/opini-riset/opini/internal/store"
)

func init() {
	cli.Register(&cli.Command{Name: "lang glotlid", Usage: "GlotLID batch untuk post yang ragu bahasanya [--batch 2000] [--limit N] [--download]", Run: runLangGlotLID})
	cli.Register(&cli.Command{Name: "lang lingua", Usage: "prefilter bahasa (lingua) untuk post lama tanpa lang_method [--batch 2000] [--limit N]", Run: runLangLingua})
	cli.Register(&cli.Command{Name: "embed backfill", Usage: "enqueue embedding e5 (antrean gpu) untuk post tanpa embedding [--limit 10000]", Run: runEmbedBackfill})
}

// cmdEnv konfigurasi + log + pool (+ migrasi skema & River) untuk perintah batch.
func cmdEnv(ctx context.Context, name string) (*config.Config, *slog.Logger, *pgxpool.Pool, func(), error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("muat konfigurasi: %w", err)
	}
	log, closer, err := logx.Setup(cfg.LogDir, name, cfg.Dev)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if err := store.MigrateUp(ctx, cfg.DBURL); err != nil {
		closer.Close()
		return nil, nil, nil, nil, fmt.Errorf("migrasi: %w", err)
	}
	pool, err := store.Open(ctx, cfg.DBURL)
	if err != nil {
		closer.Close()
		return nil, nil, nil, nil, fmt.Errorf("buka db: %w", err)
	}
	// tabel River dibutuhkan untuk enqueue (embed/sentimen) dan saringan job tertunda.
	if err := jobs.MigrateRiver(ctx, pool, log); err != nil {
		pool.Close()
		closer.Close()
		return nil, nil, nil, nil, fmt.Errorf("migrasi river: %w", err)
	}
	return cfg, log, pool, func() { pool.Close(); closer.Close() }, nil
}

func printLangStats(w io.Writer, what string, st lang.BatchStats, dur time.Duration) {
	keys := make([]string, 0, len(st.ByLang))
	for k := range st.ByLang {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return st.ByLang[keys[i]] > st.ByLang[keys[j]] })
	var parts []string
	for _, k := range keys {
		name := k
		if name == "" {
			name = "(kosong)"
		}
		parts = append(parts, fmt.Sprintf("%s=%d", name, st.ByLang[k]))
	}
	fmt.Fprintf(w, "%s: dibaca %d, diperbarui %d, dilewati %d, jadi-id %d, non-id %d, %.1fs\nbahasa: %s\n",
		what, st.Read, st.Updated, st.Skipped, st.ToID, st.NotID, dur.Seconds(), strings.Join(parts, " "))
}

func runLangLingua(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("lang lingua", flag.ContinueOnError)
	batch := fs.Int("batch", 2000, "post per batch")
	limit := fs.Int("limit", 0, "maks post (0 = semua)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, log, pool, done, err := cmdEnv(ctx, "lang")
	if err != nil {
		return err
	}
	defer done()
	start := time.Now()
	st, err := lang.RunBackfill(ctx, pool, lang.BatchOptions{Batch: *batch, Limit: *limit, Log: log, OnRoute: jobs.LangRouter(pool)})
	printLangStats(os.Stdout, "lingua", st, time.Since(start))
	return err
}

// glotlidEnv env proses uv/worker: cache & venv di E:\ (tidak pernah C:), Python UTF-8.
func glotlidEnv(cfg *config.Config, venv string) []string {
	env := []string{"UV_PROJECT_ENVIRONMENT=" + venv, "PYTHONUTF8=1", "PYTHONIOENCODING=utf-8", "PYTHONDONTWRITEBYTECODE=1"}
	if os.Getenv("UV_CACHE_DIR") == "" {
		env = append(env, "UV_CACHE_DIR="+filepath.Join(filepath.Dir(cfg.DataDir), "uv", "cache"))
	}
	return env
}

func runLangGlotLID(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("lang glotlid", flag.ContinueOnError)
	batch := fs.Int("batch", 2000, "post per batch")
	limit := fs.Int("limit", 0, "maks post (0 = semua yang ragu)")
	model := fs.String("model", "", "path model GlotLID (kosong = <models>\\glotlid\\<rev>\\"+lang.GlotLIDFile+")")
	download := fs.Bool("download", false, "unduh model (revisi dipin, sha256 diverifikasi) bila belum ada")
	workerDir := fs.String("worker-dir", "", "folder workers/glotlid (kosong = dicari dari lokasi binari/direktori kerja)")
	uvBin := fs.String("uv", "uv", "perintah uv")
	venv := fs.String("venv", "", "venv worker (kosong = <data>\\venv\\glotlid)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, log, pool, done, err := cmdEnv(ctx, "lang")
	if err != nil {
		return err
	}
	defer done()

	mp := *model
	if mp == "" {
		mp = lang.GlotLIDModelPath(cfg.ModelsDir)
	}
	if *download {
		log.Info("glotlid: memastikan model", "url", lang.GlotLIDURL(), "ke", mp)
		if err := lang.Download(ctx, &http.Client{Timeout: 30 * time.Minute}, lang.GlotLIDURL(), mp, lang.GlotLIDSHA256); err != nil {
			return err
		}
	}
	if *model == "" {
		// model bawaan wajib persis revisi yang dipin (docs/VERSIONS.md)
		if err := lang.VerifySHA256(mp, lang.GlotLIDSHA256); err != nil {
			return fmt.Errorf("model GlotLID: %w (jalankan dengan --download)", err)
		}
	}
	dir, err := lang.FindWorkerDir(*workerDir)
	if err != nil {
		return err
	}
	vdir := *venv
	if vdir == "" {
		vdir = filepath.Join(cfg.DataDir, "venv", "glotlid")
	}
	env := glotlidEnv(cfg, vdir)
	// venv dari uv.lock (frozen, tanpa dev): cepat bila sudah sinkron.
	sync := exec.CommandContext(ctx, *uvBin, "sync", "--project", dir, "--frozen", "--no-dev")
	sync.Env = append(os.Environ(), env...)
	if out, err := sync.CombinedOutput(); err != nil {
		return fmt.Errorf("uv sync workers/glotlid: %w\n%s", err, out)
	}
	proc, err := lang.StartProc(ctx, lang.ProcSpec{
		Command: lang.VenvPython(vdir),
		Args:    []string{"-I", filepath.Join(dir, "glotlid_worker.py"), "--model", mp},
		Env:     env,
		Dir:     dir,
		Stderr:  logWriter{log},
	})
	if err != nil {
		return err
	}
	log.Info("glotlid: worker siap", "model", proc.Model, "label", proc.Labels)
	start := time.Now()
	st, runErr := lang.RunGlotLID(ctx, pool, proc, lang.BatchOptions{Batch: *batch, Limit: *limit, Log: log, OnRoute: jobs.LangRouter(pool)})
	closeErr := proc.Close()
	printLangStats(os.Stdout, "glotlid", st, time.Since(start))
	if runErr != nil {
		return runErr
	}
	return closeErr
}

// logWriter meneruskan stderr worker ke log (per baris, level INFO).
type logWriter struct{ log *slog.Logger }

func (w logWriter) Write(p []byte) (int, error) {
	for _, l := range strings.Split(strings.TrimRight(string(p), "\r\n"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			w.log.Info("glotlid worker", "stderr", l)
		}
	}
	return len(p), nil
}

func runEmbedBackfill(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("embed backfill", flag.ContinueOnError)
	limit := fs.Int("limit", 10000, "maks post yang di-enqueue (terbaru dulu)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *limit <= 0 {
		return fmt.Errorf("--limit harus > 0")
	}
	_, _, pool, done, err := cmdEnv(ctx, "embed")
	if err != nil {
		return err
	}
	defer done()
	n, err := jobs.EnqueueEmbedBackfill(ctx, pool, *limit)
	fmt.Printf("embed backfill: %d post di-enqueue ke antrean gpu (priority %d)\n", n, jobs.PriorityBackfill)
	return err
}

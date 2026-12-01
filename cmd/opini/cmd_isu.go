package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/isu"
	"github.com/opini-riset/opini/internal/store"
)

func init() {
	cli.Register(&cli.Command{Name: "isu fit", Usage: "fit BERTopic (ml/bertopic_fit.py) dari embedding e5 → run topik + isu [--survey N --seed 42 --sample 200000]", Run: runIsuFit})
	cli.Register(&cli.Command{Name: "isu assign", Usage: "tugaskan semua post ber-embedding ke centroid run aktif [--run N]", Run: runIsuAssign})
	cli.Register(&cli.Command{Name: "isu list", Usage: "daftar run topik dan isu run aktif [--run N]", Run: runIsuList})
	cli.Register(&cli.Command{Name: "isu aktifkan", Usage: "jadikan run topik aktif untuk cakupannya: isu aktifkan --run N", Run: runIsuAktifkan})
}

func isuPool(ctx context.Context) (*config.Config, *pgxpool.Pool, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, fmt.Errorf("muat konfigurasi: %w", err)
	}
	pool, err := store.Open(ctx, cfg.DBURL)
	if err != nil {
		return nil, nil, fmt.Errorf("buka db: %w", err)
	}
	return cfg, pool, nil
}

// defaultFitScript: OPINI_ML_DIR → <exe>\..\ml → .\ml.
func defaultFitScript() string {
	if d := os.Getenv("OPINI_ML_DIR"); d != "" {
		return filepath.Join(d, "bertopic_fit.py")
	}
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(filepath.Dir(exe)), "ml", "bertopic_fit.py")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return filepath.Join("ml", "bertopic_fit.py")
}

// defaultUV: E:\uv\bin\uv.exe bila ada, selain itu uv di PATH.
func defaultUV() string {
	for _, p := range []string{`E:\uv\bin\uv.exe`} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "uv"
}

func runIsuFit(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("isu fit", flag.ContinueOnError)
	survey := fs.Int64("survey", 0, "id survei (0 = run global untuk halaman Pencarian)")
	model := fs.String("model", "", "model_id embedding (kosong = terbanyak di tabel embeddings)")
	seed := fs.Int64("seed", 42, "seed sampel + UMAP (dicatat di topic_runs)")
	sample := fs.Int("sample", isu.MaxSample, "ukuran sampel maks (≤ 200000)")
	minTopic := fs.Int("min-topic-size", 0, "min_cluster_size HDBSCAN (0 = default skrip 15)")
	script := fs.String("script", defaultFitScript(), "path ml/bertopic_fit.py")
	uv := fs.String("uv", defaultUV(), "path uv")
	noActivate := fs.Bool("no-activate", false, "simpan run sebagai arsip (tidak menggantikan run aktif)")
	keep := fs.Bool("keep", false, "simpan berkas sampel/keluaran di tmp\\isu")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *sample < 1 || *sample > isu.MaxSample {
		return fmt.Errorf("--sample harus 1..%d", isu.MaxSample)
	}
	cfg, pool, err := isuPool(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := store.MigrateUp(ctx, cfg.DBURL); err != nil {
		return fmt.Errorf("migrasi: %w", err)
	}
	var sid *int64
	if *survey > 0 {
		sid = survey
	}
	fmt.Fprintln(os.Stderr, "Profil berat: BERTopic memakai 6–10 GB RAM untuk 200 rb post; jeda profil berat lain (opini pause) bila perlu.")
	res, err := isu.RunFit(ctx, pool, isu.FitOpts{
		Export:       isu.ExportOpts{SurveyID: sid, ModelID: *model, Seed: *seed, Max: *sample},
		TmpDir:       filepath.Join(cfg.TmpDir, "isu"),
		Script:       *script,
		UV:           *uv,
		NoActivate:   *noActivate,
		KeepFiles:    *keep,
		MinTopicSize: *minTopic,
	})
	if err != nil {
		if errors.Is(err, isu.ErrNoEmbeddings) {
			return fmt.Errorf("%w — embedding e5 diisi oleh pengayaan GPU (M3)", err)
		}
		return err
	}
	status := "aktif"
	if *noActivate {
		status = "arsip"
	}
	fmt.Printf("run topik %d (%s): %d topik dari %d post sampel, seed %d, model %s\n",
		res.RunID, status, res.Topics, res.SampleN, res.Seed, res.ModelID)
	if !*noActivate {
		n, err := isu.AssignAll(ctx, pool, res.RunID, 0)
		if err != nil {
			return fmt.Errorf("penugasan centroid: %w", err)
		}
		fmt.Printf("%d post lain ditugaskan ke centroid terdekat (cosine)\n", n)
	}
	return nil
}

func runIsuAssign(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("isu assign", flag.ContinueOnError)
	run := fs.Int64("run", 0, "id run (0 = semua run aktif)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, pool, err := isuPool(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	ids := []int64{*run}
	if *run == 0 {
		if ids, err = isu.ActiveRunIDs(ctx, pool); err != nil {
			return err
		}
		if len(ids) == 0 {
			return errors.New("belum ada run topik aktif (jalankan: opini isu fit)")
		}
	}
	for _, id := range ids {
		n, err := isu.AssignAll(ctx, pool, id, 0)
		if err != nil {
			return err
		}
		fmt.Printf("run %d: %d post ditugaskan\n", id, n)
	}
	return nil
}

func runIsuList(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("isu list", flag.ContinueOnError)
	run := fs.Int64("run", 0, "id run untuk daftar isu (0 = run aktif global)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, pool, err := isuPool(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	runs, err := isu.Runs(ctx, pool)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "RUN\tSTATUS\tSURVEI\tTOPIK\tDITUGASKAN\tSEED\tSAMPEL\tMODEL")
	for _, r := range runs {
		sv := "global"
		if r.SurveyID != nil {
			sv = fmt.Sprintf("%d %s", *r.SurveyID, r.Survey)
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%d\t%d\t%d\t%d\t%s\n", r.ID, r.Status, sv, r.Topics, r.Assigned, r.Seed, r.SampleN, r.ModelID)
		if *run == 0 && r.Status == "aktif" && r.SurveyID == nil {
			*run = r.ID
		}
	}
	_ = tw.Flush()
	if *run == 0 {
		return nil
	}
	rows, err := isu.Issues(ctx, pool, *run, false)
	if err != nil {
		return err
	}
	fmt.Printf("\nIsu run %d:\n", *run)
	tw = tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tPOST\tSTATUS\tJUDUL\tKATA KUNCI")
	for _, r := range rows {
		st := "tampil"
		if r.Hidden {
			st = "tersembunyi"
		}
		fmt.Fprintf(tw, "%d\t%d\t%s\t%s\t%s\n", r.ID, r.Posts, st, r.Judul, strings.Join(r.Keywords, ", "))
	}
	return tw.Flush()
}

func runIsuAktifkan(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("isu aktifkan", flag.ContinueOnError)
	run := fs.Int64("run", 0, "id run")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *run <= 0 {
		return errors.New("--run wajib")
	}
	_, pool, err := isuPool(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := isu.Activate(ctx, pool, nil, *run); err != nil {
		return err
	}
	fmt.Printf("run %d aktif\n", *run)
	return nil
}

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/e2e"
)

func init() {
	cli.Register(&cli.Command{Name: "e2e", Usage: "uji end-to-end Chrome + pengukuran [--live] [--gpu] [--headful] [--out docs/screenshots]", Run: runE2E})
}

func runE2E(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("e2e", flag.ContinueOnError)
	var o e2e.Options
	fs.BoolVar(&o.Live, "live", false, "pakai collector nyata (internet), bukan fixture testdata")
	fs.BoolVar(&o.GPU, "gpu", false, "worker gpu uji (opini-gpu:dev) pada DB uji + cek sentimen live ≤15 s; opini-gpu utama dihentikan sementara")
	fs.StringVar(&o.GPUImage, "gpu-image", "opini-gpu:dev", "image worker gpu untuk --gpu")
	fs.BoolVar(&o.Headful, "headful", false, "tampilkan jendela Chrome")
	fs.StringVar(&o.OutDir, "out", filepath.Join("docs", "screenshots"), "folder screenshot m1-*.png")
	doc := fs.String("doc", filepath.Join("docs", "E2E.md"), "file hasil Markdown (kosong = tidak ditulis)")
	fs.StringVar(&o.Query, "query", "banjir Jakarta", "kueri pencarian")
	fs.DurationVar(&o.StreamFor, "stream", 60*time.Second, "jendela streaming untuk CLS")
	fs.DurationVar(&o.ScrollFor, "scroll", 10*time.Second, "jendela scroll untuk p95 frame & long task")
	fs.DurationVar(&o.FixtureDelay, "fixture-delay", 400*time.Millisecond, "jeda antar-item collector fixture")
	fs.StringVar(&o.ChromePath, "chrome", `C:\Program Files\Google\Chrome\Application\chrome.exe`, "path chrome.exe")
	fs.StringVar(&o.TmpRoot, "tmp", `E:\opini-data\tmp`, "akar file sementara (profil Chrome, DB kerja, log)")
	fs.StringVar(&o.TestdataDir, "testdata", "", "folder testdata (default: cari ke atas dari cwd)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	o.Stdout = os.Stdout
	rep, err := e2e.Run(ctx, o)
	if rep != nil && len(rep.Checks) > 0 {
		fmt.Println()
		fmt.Print(rep.Text())
		if *doc != "" {
			if werr := e2e.WriteDoc(*doc, rep, o); werr != nil {
				fmt.Fprintln(os.Stderr, "tulis", *doc+":", werr)
			} else {
				fmt.Println("hasil ditulis ke", *doc)
			}
		}
	}
	if err != nil {
		return fmt.Errorf("e2e: %w", err)
	}
	if rep.Failed() {
		return errors.New("e2e: ada pemeriksaan yang gagal")
	}
	return nil
}

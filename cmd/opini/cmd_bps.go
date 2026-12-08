package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/jobs"
	"github.com/opini-riset/opini/internal/store"
	"os"
	"path/filepath"
	"time"
)

func init() {
	cli.Register(&cli.Command{Name: "bps", Usage: "ambil tabel statistik resmi Kabupaten Kendal melalui River", Run: runBPS})
}
func runBPS(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bps", flag.ContinueOnError)
	dest := fs.String("output", "hasil-bps/kendal/2021-2025", "direktori arsip paket tiap job")
	if err := fs.Parse(args); err != nil {
		return err
	}
	abs, err := filepath.Abs(*dest)
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	pool, err := store.Open(ctx, cfg.DBURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err = jobs.MigrateRiver(ctx, pool, nil); err != nil {
		return err
	}
	id, err := jobs.StartBPS(ctx, pool, abs, fmt.Sprintf("bps_%d_%d", os.Getpid(), time.Now().UnixNano()))
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"job_id": id, "manifest": filepath.Join(abs, fmt.Sprintf("%d", id), "manifest.json")})
}

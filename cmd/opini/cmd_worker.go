package main

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/jobs"
	"github.com/opini-riset/opini/internal/logx"
	"github.com/opini-riset/opini/internal/store"
)

func init() {
	cli.Register(&cli.Command{Name: "worker", Usage: "jalankan worker River tanpa web [--queues collect,thumbs,enrich_article,linkresolve,ingest]", Run: runWorker})
}

func runWorker(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("worker", flag.ContinueOnError)
	queues := fs.String("queues", "", "daftar antrean dipisah koma (kosong = semua kecuali gpu)")
	dev := fs.Bool("dev", false, "log debug")
	if err := fs.Parse(args); err != nil {
		return err
	}
	q, err := jobs.ParseQueues(*queues)
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("muat konfigurasi: %w", err)
	}
	if *dev {
		cfg.Dev = true
	}
	log, closer, err := logx.Setup(cfg.LogDir, "worker", cfg.Dev)
	if err != nil {
		return err
	}
	defer closer.Close()
	pool, err := store.Open(ctx, cfg.DBURL)
	if err != nil {
		return fmt.Errorf("buka db: %w", err)
	}
	defer pool.Close()
	if err := store.MigrateUp(ctx, cfg.DBURL); err != nil {
		return fmt.Errorf("migrasi: %w", err)
	}
	if err := jobs.StartQueues(ctx, cfg, pool, log, q); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

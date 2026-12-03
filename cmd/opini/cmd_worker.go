package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/jobs"
	"github.com/opini-riset/opini/internal/logx"
	"github.com/opini-riset/opini/internal/store"
)

func init() {
	cli.Register(&cli.Command{Name: "worker", Usage: "jalankan worker River tanpa web [--team --queues=collect:*] [--queues collect,thumbs,enrich_article,linkresolve,ingest | gpu (hanya opini-gpu)]", Run: runWorker})
}

func runWorker(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("worker", flag.ContinueOnError)
	queues := fs.String("queues", "", "daftar antrean dipisah koma (kosong = semua kecuali gpu; 'gpu' hanya di build opini-gpu)")
	team := fs.Bool("team", false, "S2: kolektor pada laptop tim melalui IP Tailscale laptop utama")
	dev := fs.Bool("dev", false, "log debug")
	if err := fs.Parse(args); err != nil {
		return err
	}
	teamMode := *team || strings.TrimSpace(*queues) == "collect:*"
	if teamMode {
		switch strings.TrimSpace(*queues) {
		case "", "collect", "collect:*":
			*queues = jobs.QueueCollect
		default:
			return errors.New("worker tim S2 hanya menerima antrean collect:*")
		}
	}
	// Antrean gpu: hanya build ber-tag gpu (container opini-gpu) yang mengisi jobs.GPUStarter.
	gpu := strings.TrimSpace(*queues) == jobs.QueueGPU
	var q map[string]int
	if gpu {
		if jobs.GPUStarter == nil {
			return errors.New("antrean gpu hanya dikonsumsi opini-gpu (build -tags gpu,ORT; jalankan .\tasks.ps1 gpu-up)")
		}
	} else {
		var err error
		if q, err = jobs.ParseQueues(*queues); err != nil {
			return err
		}
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("muat konfigurasi: %w", err)
	}
	if teamMode {
		if err := verifyTeamPeer(ctx, cfg.DBURL); err != nil {
			return err
		}
	}
	if !teamMode {
		if err := primaryWorkerDB(cfg.DBURL); err != nil {
			return err
		}
	}
	if *dev {
		cfg.Dev = true
	}
	logName := "worker"
	if gpu {
		logName = "worker-gpu"
	}
	log, closer, err := logx.Setup(cfg.LogDir, logName, cfg.Dev)
	if err != nil {
		return err
	}
	defer closer.Close()
	pool, err := store.Open(ctx, cfg.DBURL)
	if err != nil {
		return fmt.Errorf("buka db: %w", err)
	}
	defer pool.Close()
	if gpu {
		// skema utama dimigrasi oleh opini.exe; worker gpu hanya memakai tabel labels/posts + River.
		if err := jobs.GPUStarter(ctx, cfg, pool, log); err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
		return nil
	}
	if teamMode {
		if err := jobs.StartTeamCollector(ctx, cfg, pool, log); err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
		return nil
	}
	if err := store.MigrateUp(ctx, cfg.DBURL); err != nil {
		return fmt.Errorf("migrasi: %w", err)
	}
	if err := jobs.StartQueues(ctx, cfg, pool, log, q); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

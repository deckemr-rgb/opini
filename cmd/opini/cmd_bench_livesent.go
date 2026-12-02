package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/opini-riset/opini/internal/bench"
	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/store"
)

func init() {
	cli.Register(&cli.Command{
		Name: "bench sentimen-live",
		Usage: "latensi post→label sentimen post baru dari sesi Cepat sejak --since (RFC3339) di DB UJI, " +
			"untuk diukur saat batch survei berjalan: --db <url> --since 2026-12-02T07:00:00+07:00 [--batas 15s] [--json]",
		Run: runBenchLiveSent,
	})
}

func runBenchLiveSent(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bench sentimen-live", flag.ContinueOnError)
	dbURL := fs.String("db", "", "URL Postgres UJI")
	sinceS := fs.String("since", "", "awal jendela (RFC3339)")
	limit := fs.Duration("batas", 15*time.Second, "batas latensi")
	asJSON := fs.Bool("json", false, "keluaran JSON")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("bench sentimen-live: %w", err)
	}
	if strings.TrimSpace(*dbURL) == "" {
		return errors.New("bench sentimen-live: --db wajib (DB uji)")
	}
	since, err := time.Parse(time.RFC3339, strings.TrimSpace(*sinceS))
	if err != nil {
		return fmt.Errorf("bench sentimen-live: --since: %w", err)
	}
	mainURL := ""
	if cfg, err := config.Load(); err == nil {
		mainURL = cfg.DBURL
	}
	if err := checkTestDB(*dbURL, mainURL); err != nil {
		return fmt.Errorf("bench sentimen-live: %w", err)
	}
	pool, err := store.Open(ctx, *dbURL)
	if err != nil {
		return fmt.Errorf("bench sentimen-live: buka db uji: %w", err)
	}
	defer pool.Close()
	r, err := bench.LiveSentimentLatency(ctx, pool, since, *limit)
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(r); err != nil {
			return err
		}
	} else {
		fmt.Print(r.Text())
	}
	if !r.Pass() {
		return errors.New("bench sentimen-live: kriteria tidak terpenuhi")
	}
	return nil
}

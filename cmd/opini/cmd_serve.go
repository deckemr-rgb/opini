package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/logx"
	"github.com/opini-riset/opini/internal/server"
	"github.com/opini-riset/opini/internal/store"
)

const defaultListen = "127.0.0.1:8080"

func init() {
	cli.Register(&cli.Command{Name: "serve", Usage: "jalankan web UI [--with-worker] [--listen ADDR] [--dev]", Run: runServe})
}

func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func runServe(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	withWorker := fs.Bool("with-worker", false, "jalankan worker River di proses yang sama")
	listen := fs.String("listen", "", "alamat listen (default 127.0.0.1:8080)")
	dev := fs.Bool("dev", false, "mode pengembangan (/dev/komponen, log debug)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("muat konfigurasi: %w", err)
	}
	if *withWorker {
		if err := primaryWorkerDB(cfg.DBURL); err != nil {
			return err
		}
	}
	if *dev {
		cfg.Dev = true
	}
	log, closer, err := logx.Setup(cfg.LogDir, "serve", cfg.Dev)
	if err != nil {
		return err
	}
	defer closer.Close()

	addr := defaultListen
	if *listen != "" {
		addr = *listen
		if !isLoopback(addr) {
			log.Warn("PERINGATAN: listen pada alamat non-loopback; UI dapat diakses dari jaringan", "listen", addr)
		}
	} else if cfg.Listen != "" && isLoopback(cfg.Listen) {
		addr = cfg.Listen
	} else if cfg.Listen != "" && cfg.Listen != defaultListen {
		log.Warn("OPINI_LISTEN non-loopback diabaikan; pakai --listen secara eksplisit", "listen", defaultListen)
	}
	cfg.Listen = addr

	pool, err := store.Open(ctx, cfg.DBURL)
	if err != nil {
		return fmt.Errorf("buka db: %w", err)
	}
	defer pool.Close()
	if err := store.MigrateUp(ctx, cfg.DBURL); err != nil {
		return fmt.Errorf("migrasi: %w", err)
	}
	if v, err := store.Version(ctx, cfg.DBURL); err == nil {
		log.Info("migrasi terpasang", "versi", v)
	} else {
		log.Warn("versi migrasi tidak terbaca", "err", err)
	}

	srv := server.New(cfg, pool, log)
	hs := srv.HTTPServer(addr)

	wctx, wcancel := context.WithCancel(ctx)
	defer wcancel()
	if *withWorker {
		if server.WorkerStarter == nil {
			log.Warn("worker belum tersedia")
		} else {
			go func() {
				if err := server.WorkerStarter(wctx, cfg, pool, log); err != nil && !errors.Is(err, context.Canceled) {
					log.Error("worker berhenti dengan galat", "err", err)
				}
			}()
		}
	}

	errc := make(chan error, 1)
	go func() {
		log.Info("opini serve mulai", "listen", "http://"+addr, "versi", config.Version, "dev", cfg.Dev)
		errc <- hs.ListenAndServe()
	}()
	select {
	case err := <-errc:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("listen %s: %w", addr, err)
		}
		return nil
	case <-ctx.Done():
	}
	log.Info("mematikan server…")
	wcancel()
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := hs.Shutdown(sctx); err != nil {
		log.Warn("shutdown tidak bersih, menutup paksa", "err", err)
		_ = hs.Close()
	}
	return nil
}

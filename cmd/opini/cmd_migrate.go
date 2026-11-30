package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/store"
)

func init() {
	cli.Register(&cli.Command{
		Name:  "migrate",
		Usage: "migrasi skema DB: up | status | down-to N --yes-i-know (butuh OPINI_ALLOW_DOWN=1)",
		Run:   runMigrate,
	})
}

// errDownDitolak dikembalikan bila down-to tidak disertai dua kunci pengaman.
var errDownDitolak = errors.New("down-to ditolak: tindakan destruktif di DB utama butuh flag --yes-i-know DAN env OPINI_ALLOW_DOWN=1 (dengan persetujuan eksplisit pengguna)")

// izinDown memeriksa dua kunci pengaman untuk migrasi turun.
func izinDown(args []string, allowEnv string) bool {
	yes := false
	for _, a := range args {
		if a == "--yes-i-know" {
			yes = true
		}
	}
	return yes && allowEnv == "1"
}

func runMigrate(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("pemakaian: opini migrate up|status|down-to N --yes-i-know")
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("muat config: %w", err)
	}
	switch args[0] {
	case "up":
		if err := store.MigrateUp(ctx, cfg.DBURL); err != nil {
			return err
		}
		v, err := store.Version(ctx, cfg.DBURL)
		if err != nil {
			return fmt.Errorf("baca versi: %w", err)
		}
		fmt.Printf("migrasi selesai, versi skema: %d\n", v)
		return nil
	case "status":
		v, err := store.Version(ctx, cfg.DBURL)
		if err != nil {
			return fmt.Errorf("baca versi: %w", err)
		}
		fmt.Printf("versi skema saat ini: %d\n", v)
		return nil
	case "down-to":
		if len(args) < 2 {
			return fmt.Errorf("pemakaian: opini migrate down-to N --yes-i-know")
		}
		n, err := strconv.ParseInt(args[1], 10, 64)
		if err != nil || n < 0 {
			return fmt.Errorf("versi tujuan tidak valid: %q", args[1])
		}
		if !izinDown(args[2:], os.Getenv("OPINI_ALLOW_DOWN")) {
			return errDownDitolak
		}
		if err := store.MigrateDownTo(ctx, cfg.DBURL, n); err != nil {
			return err
		}
		fmt.Printf("skema diturunkan ke versi %d\n", n)
		return nil
	default:
		return fmt.Errorf("sub-perintah migrate tidak dikenal: %s (up|status|down-to N)", args[0])
	}
}

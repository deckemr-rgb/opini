package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/retention"
)

func init() {
	cli.Register(&cli.Command{Name: "retensi replay", Usage: "terapkan kembali ledger aktif pada database yang dipilih", Run: func(ctx context.Context, args []string) error {
		if len(args) != 0 {
			return errors.New("perintah tanpa argumen")
		}
		cfg, p, err := isuPool(ctx)
		if err != nil {
			return err
		}
		defer p.Close()
		if err := retention.Replay(ctx, p, cfg.DataDir); err != nil {
			return err
		}
		if _, err := retention.Expire(ctx, p, cfg.DataDir); err != nil {
			return err
		}
		return retention.Drain(ctx, p, cfg.DataDir)
	}})
	cli.Register(&cli.Command{Name: "delete", Usage: "takedown global --author-hash HEX --scope survey:ID", Run: func(ctx context.Context, args []string) error {
		fs := flag.NewFlagSet("delete", flag.ContinueOnError)
		hash := fs.String("author-hash", "", "HMAC penulis")
		scope := fs.String("scope", "", "scope asal hash")
		if err := fs.Parse(args); err != nil {
			return err
		}
		cfg, p, err := isuPool(ctx)
		if err != nil {
			return err
		}
		defer p.Close()
		n, err := retention.DeleteAuthor(ctx, p, cfg.DataDir, *scope, *hash)
		if err != nil {
			return err
		}
		fmt.Printf("%d post dicabut.\n", n)
		return retention.Drain(ctx, p, cfg.DataDir)
	}})
	cli.Register(&cli.Command{Name: "retensi jalankan", Usage: "proses jadwal jatuh tempo dan ulang penghapusan salinan", Run: func(ctx context.Context, args []string) error {
		if len(args) != 0 {
			return errors.New("perintah tanpa argumen")
		}
		cfg, p, err := isuPool(ctx)
		if err != nil {
			return err
		}
		defer p.Close()
		n, err := retention.Expire(ctx, p, cfg.DataDir)
		if err != nil {
			return err
		}
		fmt.Printf("%d survei melewati masa simpan.\n", n)
		return retention.Drain(ctx, p, cfg.DataDir)
	}})
	cli.Register(&cli.Command{Name: "retensi musnahkan", Usage: "--scope SCOPE --konfirmasi SCOPE", Run: func(ctx context.Context, args []string) error {
		fs := flag.NewFlagSet("retensi musnahkan", flag.ContinueOnError)
		scope := fs.String("scope", "", "scope")
		confirm := fs.String("konfirmasi", "", "ulangi scope")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if *scope == "" || *scope != *confirm {
			return errors.New("konfirmasi harus sama dengan scope")
		}
		cfg, p, err := isuPool(ctx)
		if err != nil {
			return err
		}
		defer p.Close()
		if err := retention.Shred(ctx, p, cfg.DataDir, *scope); err != nil {
			return err
		}
		return retention.Drain(ctx, p, cfg.DataDir)
	}})
}

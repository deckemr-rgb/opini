package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/snapshot"
	"os"
)

func init() {
	cli.Register(&cli.Command{Name: "snapshot buat", Usage: "bekukan anggota survei dan cetak manifest SHA-256: --survey ID", Run: func(ctx context.Context, args []string) error {
		fs := flag.NewFlagSet("snapshot buat", flag.ContinueOnError)
		id := fs.Int64("survey", 0, "ID survei")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if *id < 1 {
			return errors.New("--survey wajib")
		}
		_, _, pool, done, err := cmdEnv(ctx, "snapshot")
		if err != nil {
			return err
		}
		defer done()
		m, err := snapshot.Create(ctx, pool, *id)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(m)
	}})
	cli.Register(&cli.Command{Name: "snapshot cek", Usage: "periksa checksum setiap post dan manifest: --id ID", Run: func(ctx context.Context, args []string) error {
		fs := flag.NewFlagSet("snapshot cek", flag.ContinueOnError)
		id := fs.Int64("id", 0, "ID snapshot")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if *id < 1 {
			return errors.New("--id wajib")
		}
		_, _, pool, done, err := cmdEnv(ctx, "snapshot")
		if err != nil {
			return err
		}
		defer done()
		if err := snapshot.Walk(ctx, pool, *id, func(snapshot.Row) error { return nil }); err != nil {
			return err
		}
		m, err := snapshot.Get(ctx, pool, *id)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(m)
	}})
}

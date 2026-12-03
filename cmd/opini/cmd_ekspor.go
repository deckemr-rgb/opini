package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/collect/external"
	"github.com/opini-riset/opini/internal/ekspor"
	"github.com/opini-riset/opini/internal/retention"
)

func init() {
	cli.Register(&cli.Command{Name: "ekspor paket", Usage: "arsip data akademik: --snapshot ID [--out FILE.zip]", Run: runEksporPaket})
}
func runEksporPaket(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("ekspor paket", flag.ContinueOnError)
	id := fs.Int64("snapshot", 0, "id snapshot")
	dest := fs.String("out", "", "berkas ZIP baru (bawaan: folder exports)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id <= 0 {
		return fmt.Errorf("--snapshot harus positif")
	}
	cfg, pool, err := isuPool(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	if *dest == "" {
		*dest = filepath.Join(cfg.DataDir, "exports", fmt.Sprintf("opini-snapshot-%d.zip", *id))
	}
	return retention.WithLedgerLock(ctx, pool, func() error {
		dir := filepath.Dir(*dest)
		if err = os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		path, cleanup, err := ekspor.Bundle(ctx, pool, *id, cfg.TmpDir, filepath.Join(external.WorkersDir(), "readstat", "export.py"))
		if err != nil {
			return err
		}
		defer cleanup()
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		defer src.Close()
		out, err := os.CreateTemp(dir, ".opini-*.zip")
		if err != nil {
			return err
		}
		defer os.Remove(out.Name())
		_, copyErr := io.Copy(out, src)
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if err = os.Link(out.Name(), *dest); err != nil {
			return fmt.Errorf("simpan paket baru: %w", err)
		}
		if rel, err := filepath.Rel(filepath.Join(cfg.DataDir, "exports"), *dest); err == nil && filepath.IsLocal(rel) {
			if _, err := pool.Exec(ctx, "INSERT INTO audit_log(action,target,detail) VALUES('export.managed',$1,jsonb_build_object('name',$2::text))", fmt.Sprint(*id), filepath.ToSlash(rel)); err != nil {
				_ = os.Remove(*dest)
				return err
			}
		}
		fmt.Println(*dest)
		return nil
	})
}

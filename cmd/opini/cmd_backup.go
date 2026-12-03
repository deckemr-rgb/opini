package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/opini-riset/opini/internal/backup"
	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/store"
)

func init() {
	cli.Register(&cli.Command{Name: "backup init", Usage: "inisialisasi repositori restic lokal", Run: func(c context.Context, a []string) error { return runBackup(c, "init", a) }})
	cli.Register(&cli.Command{Name: "backup buat", Usage: "terapkan retensi dan buat cadangan terenkripsi", Run: func(c context.Context, a []string) error { return runBackup(c, "buat", a) }})
	cli.Register(&cli.Command{Name: "backup pulihkan", Usage: "pulihkan snapshot ke direktori dan basis data terpisah", Run: func(c context.Context, a []string) error { return runBackup(c, "pulihkan", a) }})
}
func runBackup(ctx context.Context, mode string, args []string) error {
	f := flag.NewFlagSet("backup "+mode, flag.ContinueOnError)
	dataDefault := os.Getenv("OPINI_DATA")
	if dataDefault == "" {
		dataDefault = `E:\opini-data`
	}
	data := f.String("data", dataDefault, "direktori data di E:")
	repo := f.String("repo", "", "repositori, bawaan <data>/backup/restic")
	password := f.String("password-file", os.Getenv("RESTIC_PASSWORD_FILE"), "file sandi, bawaan <data>/secrets/restic.password")
	restic := f.String("restic", "restic", "program restic")
	var stage, snap *string
	var offline bool
	if mode == "pulihkan" {
		f.BoolVar(&offline, "sumber-offline", false, "sumber telah berhenti dan ledger tidak memiliki penulis aktif")
		stage = f.String("target", "", "direktori staging baru di E:")
		snap = f.String("snapshot", "latest", "ID snapshot penuh atau latest")
	}
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("argumen backup tidak dikenal")
	}
	cfg := &config.Config{DataDir: *data, SecretsDir: filepath.Join(*data, "secrets")}
	var err error
	if !offline {
		cfg, err = config.LoadAt(*data)
		if err != nil {
			return err
		}
	}
	if *repo == "" {
		*repo = filepath.Join(cfg.DataDir, "backup", "restic")
	}
	if *password == "" {
		*password = filepath.Join(cfg.SecretsDir, "restic.password")
	}
	s := backup.Service{Data: cfg.DataDir, Repo: *repo, PasswordFile: *password, Restic: *restic, DBURL: cfg.DBURL, OfflineRestore: offline}
	release, err := backup.KeepAwake()
	if err != nil {
		return err
	}
	defer release()
	if mode == "pulihkan" {
		err = s.Restore(ctx, *stage, os.Getenv("OPINI_RESTORE_DB_URL"), *snap)
	} else {
		db, e := store.Open(ctx, cfg.DBURL)
		if e != nil {
			return e
		}
		defer db.Close()
		if mode == "init" {
			err = s.Init(ctx, db)
		} else {
			err = s.Run(ctx, db)
		}
	}
	if err != nil {
		return err
	}
	fmt.Printf("Backup %s selesai.\n", mode)
	return nil
}

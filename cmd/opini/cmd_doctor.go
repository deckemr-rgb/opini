package main

import (
	"context"
	"errors"
	"os"

	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/doctor"
)

func init() {
	cli.Register(&cli.Command{
		Name:  "doctor",
		Usage: "periksa lingkungan: path E:, disk, Docker, Postgres, tool, GPU, Ollama [--fast]",
		Run:   runDoctor,
	})
}

func runDoctor(ctx context.Context, args []string) error {
	o := doctor.Options{}
	for _, a := range args {
		if a == "--fast" {
			o.SkipSlow = true
		}
	}
	cfg, err := config.Load()
	if err != nil {
		o.DBURLErr = err
	} else {
		o.DBURL = cfg.DBURL
	}
	if wd, err := os.Getwd(); err == nil {
		o.RepoRoot = wd
	}
	rs := doctor.Run(ctx, doctor.Checks(o))
	doctor.Print(os.Stdout, rs)
	if doctor.HasRequiredFail(rs) {
		return errors.New("doctor: ada butir wajib [X]")
	}
	return nil
}

package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/config"
)

func init() {
	cli.Register(&cli.Command{Name: "version", Usage: "tampilkan versi", Run: func(context.Context, []string) error {
		fmt.Println("opini", config.Version)
		return nil
	}})
}

func main() {
	// SIGTERM: `docker stop` opini-gpu → shutdown bersih (River Stop, lease GPU dilepas, sesi ORT ditutup).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := cli.Dispatch(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "galat:", err)
		os.Exit(1)
	}
}

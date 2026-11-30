package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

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
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := cli.Dispatch(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "galat:", err)
		os.Exit(1)
	}
}

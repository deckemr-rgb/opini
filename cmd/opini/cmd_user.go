package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"golang.org/x/term"

	"github.com/opini-riset/opini/internal/auth"
	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/store"
)

func init() {
	cli.Register(&cli.Command{Name: "user add", Usage: "tambah pengguna --username U --role admin|peneliti|coder [--name N]", Run: runUserAdd})
	cli.Register(&cli.Command{Name: "user list", Usage: "daftar pengguna", Run: runUserList})
}

func openAuth(ctx context.Context) (*auth.Service, func(), error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, fmt.Errorf("muat konfigurasi: %w", err)
	}
	pool, err := store.Open(ctx, cfg.DBURL)
	if err != nil {
		return nil, nil, fmt.Errorf("buka db: %w", err)
	}
	if err := store.MigrateUp(ctx, cfg.DBURL); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("migrasi: %w", err)
	}
	return auth.NewService(pool, nil), pool.Close, nil
}

// readPassword membaca kata sandi tersembunyi dari terminal (tidak di-echo, tidak di-log).
func readPassword(prompt string) ([]byte, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return nil, errors.New("kata sandi harus diketik di terminal interaktif")
	}
	fmt.Fprint(os.Stderr, prompt)
	b, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return nil, fmt.Errorf("baca kata sandi: %w", err)
	}
	return b, nil
}

func runUserAdd(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("user add", flag.ContinueOnError)
	username := fs.String("username", "", "nama pengguna (wajib)")
	role := fs.String("role", "", "peran: admin|peneliti|coder (wajib)")
	name := fs.String("name", "", "nama tampilan")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *username == "" || *role == "" {
		fs.Usage()
		return errors.New("--username dan --role wajib diisi")
	}
	switch *role {
	case "admin", "peneliti", "coder":
	default:
		return fmt.Errorf("peran tidak valid %q (admin|peneliti|coder)", *role)
	}
	p1, err := readPassword("Kata sandi (min 12 karakter): ")
	if err != nil {
		return err
	}
	defer clear(p1)
	if len([]rune(string(p1))) < auth.MinPasswordLen {
		return fmt.Errorf("kata sandi minimal %d karakter", auth.MinPasswordLen)
	}
	p2, err := readPassword("Ulangi kata sandi: ")
	if err != nil {
		return err
	}
	defer clear(p2)
	if subtle.ConstantTimeCompare(p1, p2) != 1 {
		return errors.New("kata sandi tidak sama")
	}
	svc, closeFn, err := openAuth(ctx)
	if err != nil {
		return err
	}
	defer closeFn()
	id, err := svc.CreateUser(ctx, *username, *name, *role, string(p1))
	if err != nil {
		return err
	}
	fmt.Printf("Pengguna %q (peran %s) dibuat, id=%d\n", *username, *role, id)
	return nil
}

func runUserList(ctx context.Context, _ []string) error {
	svc, closeFn, err := openAuth(ctx)
	if err != nil {
		return err
	}
	defer closeFn()
	users, err := svc.ListUsers(ctx)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tUSERNAME\tNAMA\tPERAN\tSTATUS\tLOGIN TERAKHIR")
	for _, u := range users {
		st := "aktif"
		if u.Disabled {
			st = "nonaktif"
		}
		last := "-"
		if u.LastLoginAt != nil {
			last = u.LastLoginAt.Local().Format(time.DateTime)
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\n", u.ID, u.Username, u.DisplayName, u.Role, st, last)
	}
	return tw.Flush()
}

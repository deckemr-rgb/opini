// Package cli adalah registri subcommand opini. Setiap fitur mendaftarkan perintahnya sendiri lewat
// init() di file cmd/opini/cmd_<nama>.go, sehingga agen paralel tidak menyentuh main.go.
package cli

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
)

type Command struct {
	Name  string // boleh dua kata: "user add"
	Usage string
	Run   func(ctx context.Context, args []string) error
}

var cmds = map[string]*Command{}

func Register(c *Command) {
	if _, dup := cmds[c.Name]; dup {
		panic("cli: perintah ganda " + c.Name) // hanya saat init, bukan jalur request
	}
	cmds[c.Name] = c
}

// Dispatch mencari perintah dua kata dulu ("user add"), lalu satu kata.
func Dispatch(ctx context.Context, argv []string) error {
	if len(argv) >= 2 {
		if c, ok := cmds[argv[0]+" "+argv[1]]; ok {
			return c.Run(ctx, argv[2:])
		}
	}
	if len(argv) >= 1 {
		if c, ok := cmds[argv[0]]; ok {
			return c.Run(ctx, argv[1:])
		}
	}
	Help()
	if len(argv) == 0 {
		return nil
	}
	return fmt.Errorf("perintah tidak dikenal: %s", strings.Join(argv, " "))
}

func Help() {
	names := make([]string, 0, len(cmds))
	for n := range cmds {
		names = append(names, n)
	}
	sort.Strings(names)
	fmt.Fprintln(os.Stderr, "opini — Platform Riset Opini Publik\n\nPerintah:")
	for _, n := range names {
		fmt.Fprintf(os.Stderr, "  %-16s %s\n", n, cmds[n].Usage)
	}
}

package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/opini-riset/opini/internal/accounts"
)

// readGenericSecret membaca cookie/sesi: dari --file, dari stdin bila dipipakan, atau input tersembunyi satu baris
// bila stdin terminal. Isi TIDAK PERNAH dicetak ulang atau di-log.
func readGenericSecret(file string, stdin io.Reader, isTerminal bool, ask func(string) (string, error)) ([]byte, error) {
	var b []byte
	var err error
	switch {
	case file != "":
		f, oerr := os.Open(file)
		if oerr != nil {
			return nil, fmt.Errorf("buka berkas sesi: %w", oerr)
		}
		b, err = io.ReadAll(io.LimitReader(f, accounts.MaxGenericSecret+1))
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("baca berkas sesi: %w", err)
		}
	case !isTerminal:
		b, err = io.ReadAll(io.LimitReader(stdin, accounts.MaxGenericSecret+1))
		if err != nil {
			return nil, fmt.Errorf("baca stdin: %w", err)
		}
	default:
		s, aerr := ask("Tempel cookie/sesi (JSON satu baris atau header Cookie; tersembunyi): ")
		if aerr != nil {
			return nil, aerr
		}
		b = []byte(s)
	}
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	b = bytes.TrimSpace(b)
	return b, nil
}

func runAccountAddGeneric(ctx context.Context, aa accountAddArgs) error {
	secret, err := readGenericSecret(aa.file, os.Stdin, term.IsTerminal(int(os.Stdin.Fd())), askHidden)
	if err != nil {
		return err
	}
	defer clear(secret)
	missing, err := accounts.ValidateGenericSecret(aa.platform, secret)
	if err != nil {
		return err
	}
	st, closeFn, err := openAccounts(ctx, true)
	if err != nil {
		return err
	}
	defer closeFn()
	exists, err := st.Exists(ctx, aa.platform, aa.label)
	if err != nil {
		return err
	}
	if exists {
		fmt.Fprintf(os.Stderr, "Akun %s/%s sudah ada — sesi diganti dengan yang baru.\n", aa.platform, aa.label)
	}
	if len(missing) > 0 {
		// hanya NAMA cookie yang lazim, tidak pernah nilainya
		fmt.Fprintf(os.Stderr, "Peringatan: sesi tidak memuat %s — pastikan ekspor cookie dari browser yang sudah login.\n",
			strings.Join(missing, ", "))
	}
	id, inserted, err := st.Upsert(ctx, aa.platform, aa.label, secret)
	if err != nil {
		return err
	}
	verb := "diperbarui"
	if inserted {
		verb = "disimpan"
	}
	fmt.Printf("Akun %s %q %s (id=%d, %d byte), sesi terenkripsi AES-GCM di basis data.\n", aa.platform, aa.label, verb, id, len(secret))
	if aa.file != "" {
		fmt.Fprintln(os.Stderr, "Saran: hapus berkas sesi asli setelah diimpor (salinan terenkripsi sudah di basis data).")
	}
	return nil
}

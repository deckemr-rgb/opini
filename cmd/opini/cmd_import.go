package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/fourcat"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/store"
)

func init() {
	cli.Register(&cli.Command{
		Name: "import",
		Usage: "impor NDJSON 4CAT/Zeeschuimer: --format 4cat|zeeschuimer|auto <berkas.ndjson> [--query TEKS] " +
			"[--session UUID | --survey ID] [--platform P] [--dry-run] [--out kontrak.jsonl]",
		Run: runImport,
	})
}

type importArgs struct {
	format   fourcat.Format
	file     string
	platform string
	query    string
	session  string
	survey   int64
	dryRun   bool
	out      string
	db       string
}

// parseImportArgs menerima berkas di posisi mana pun (flag sebelum atau sesudahnya).
func parseImportArgs(args []string) (importArgs, error) {
	var a importArgs
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	format := fs.String("format", "auto", "4cat|zeeschuimer|auto")
	fs.StringVar(&a.platform, "platform", "", "platform untuk item hasil map_item 4CAT yang URL-nya tidak dikenali")
	fs.StringVar(&a.query, "query", "", "query yang dicatat di sesi/run (juga untuk tanda weak_match)")
	fs.StringVar(&a.session, "session", "", "masukkan ke sesi pencarian yang sudah ada (uuid)")
	fs.Int64Var(&a.survey, "survey", 0, "masukkan ke survei (id)")
	fs.BoolVar(&a.dryRun, "dry-run", false, "hanya baca & petakan, tanpa DB")
	fs.StringVar(&a.out, "out", "", "tulis item kontrak JSONL ke berkas ini (- = stdout)")
	fs.StringVar(&a.db, "db", "", "URL Postgres lain (mis. DB uji); kosong = DB konfigurasi")
	var files []string
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			return a, fmt.Errorf("argumen tidak valid: %w", err)
		}
		if fs.NArg() == 0 {
			break
		}
		files = append(files, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	if len(files) != 1 {
		return a, errors.New("pakai: opini import --format 4cat|zeeschuimer <berkas.ndjson> (tepat satu berkas)")
	}
	a.file = files[0]
	f, err := fourcat.ParseFormat(*format)
	if err != nil {
		return a, err
	}
	a.format = f
	a.platform = strings.ToLower(strings.TrimSpace(a.platform))
	if a.platform != "" && !validPlatform(a.platform) {
		return a, fmt.Errorf("--platform %q tidak dikenal", a.platform)
	}
	if a.session != "" && a.survey != 0 {
		return a, errors.New("pilih salah satu: --session atau --survey")
	}
	if a.dryRun && (a.session != "" || a.survey != 0) {
		return a, errors.New("--dry-run tidak menulis DB; --session/--survey tidak dipakai")
	}
	return a, nil
}

func validPlatform(p string) bool {
	switch p {
	case collect.News, collect.YouTube, collect.X, collect.TikTok, collect.Instagram, collect.Facebook,
		collect.Telegram, collect.Kaskus, collect.PlayStore, collect.Threads:
		return true
	}
	return false
}

func runImport(ctx context.Context, args []string) error {
	a, err := parseImportArgs(args)
	if err != nil {
		return err
	}
	in, err := os.Open(a.file)
	if err != nil {
		return fmt.Errorf("buka berkas impor: %w", err)
	}
	defer in.Close()
	opt := fourcat.Options{Format: a.format, Platform: a.platform}

	var cw *fourcat.ContractWriter
	var outF *os.File
	if a.out != "" {
		if a.out == "-" {
			cw = fourcat.NewContractWriter(os.Stdout)
		} else {
			if outF, err = os.Create(a.out); err != nil {
				return fmt.Errorf("buat berkas --out: %w", err)
			}
			defer outF.Close()
			cw = fourcat.NewContractWriter(outF)
		}
	}

	if a.dryRun {
		st, err := fourcat.Read(in, opt, func(it fourcat.Item) error {
			if cw != nil {
				return cw.Item(it)
			}
			return nil
		})
		if cw != nil {
			if derr := cw.Done(false); derr != nil && err == nil {
				err = derr
			}
		}
		printImportStats(os.Stderr, st)
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("muat konfigurasi: %w", err)
	}
	sec, err := cfg.Secret("OPINI_INSTANCE_KEY")
	if err != nil {
		return fmt.Errorf("kunci instans: %w", err)
	}
	keys, err := pseudo.NewKeys(sec)
	if err != nil {
		return fmt.Errorf("kunci instans: %w", err)
	}
	dbURL := cfg.DBURL
	if a.db != "" {
		dbURL = a.db
	}
	if err := store.MigrateUp(ctx, dbURL); err != nil {
		return fmt.Errorf("migrasi: %w", err)
	}
	pool, err := store.Open(ctx, dbURL)
	if err != nil {
		return fmt.Errorf("buka db: %w", err)
	}
	defer pool.Close()

	iopt := fourcat.ImportOptions{Options: opt, Query: a.query, Label: filepath.Base(a.file),
		SessionID: a.session, SurveyID: a.survey}
	if cw != nil {
		iopt.Tee = cw.Item // salinan kontrak dari item yang sama yang di-ingest
	}
	res, err := fourcat.Import(ctx, pool, keys, in, iopt)
	if cw != nil {
		if derr := cw.Done(false); derr != nil && err == nil {
			err = derr
		}
	}
	printImportStats(os.Stderr, res.Stats)
	target := "sesi " + res.SessionID
	if res.SurveyID != 0 {
		target = fmt.Sprintf("survei %d", res.SurveyID)
	}
	fmt.Fprintf(os.Stderr, "masuk DB: %d item (%d baru, %d ditolak ingest) ke %s\n", res.Ingested, res.New, res.Invalid, target)
	for _, pf := range sortedRunKeys(res.Runs) {
		fmt.Fprintf(os.Stderr, "  run %d  %s\n", res.Runs[pf], pf)
	}
	return err
}

func sortedRunKeys(m map[string]int64) []string {
	c := map[string]int{}
	for k := range m {
		c[k] = 1
	}
	return fourcat.SortedKeys(c)
}

func printImportStats(w io.Writer, st fourcat.Stats) {
	fmt.Fprintf(w, "baris: %d  item: %d  rusak: %d  iklan dilewati: %d\n", st.Lines, st.Items, st.Bad, st.Ads)
	for _, pf := range fourcat.SortedKeys(st.PerPlatform) {
		fmt.Fprintf(w, "  %-10s %d\n", pf, st.PerPlatform[pf])
	}
	for _, m := range fourcat.SortedKeys(st.Unsupported) {
		fmt.Fprintf(w, "  tidak didukung: %s (%d baris)\n", m, st.Unsupported[m])
	}
	for i, e := range st.Errors {
		if i == 10 {
			fmt.Fprintf(w, "  … %d galat lain\n", len(st.Errors)-10)
			break
		}
		fmt.Fprintln(w, "  "+e)
	}
}

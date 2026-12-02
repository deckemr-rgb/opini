package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/config"
	ls "github.com/opini-riset/opini/internal/labelstudio"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/validasi"
)

func init() {
	cli.Register(&cli.Command{Name: "validasi sampel",
		Usage: "buat batch sampel validasi: --survey ID --batch NAMA [--task sentiment] [--acak 150] " +
			"[--per-strata 100 | --total N [--min-per-strata M]] [--seed S] [--model ID] [--labels pos,neu,neg] [--kodebuku v1]",
		Run: runValidasiSampel})
	cli.Register(&cli.Command{Name: "validasi kirim", Usage: "kirim batch ke Label Studio lokal: --batch NAMA [--overlap 2]", Run: runValidasiKirim})
	cli.Register(&cli.Command{Name: "validasi ambil", Usage: "ambil anotasi batch dari Label Studio: --batch NAMA", Run: runValidasiAmbil})
	cli.Register(&cli.Command{Name: "validasi coder", Usage: "daftar/petakan coder: [--user NAMA --peran coder|adjudikator --ls-user-id N]", Run: runValidasiCoder})
	cli.Register(&cli.Command{Name: "validasi ls-users", Usage: "daftar pengguna Label Studio lokal (id, email) untuk pemetaan coder", Run: runValidasiLSUsers})
}

// sampelOpts hasil parsing flag `validasi sampel`.
type sampelOpts struct {
	spec validasi.BatchSpec
}

func parseSampelFlags(args []string, randSeed func() uint64) (*sampelOpts, error) {
	fs := flag.NewFlagSet("validasi sampel", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	survey := fs.Int64("survey", 0, "id survei")
	batch := fs.String("batch", "", "id batch (huruf/angka/._-)")
	task := fs.String("task", "sentiment", "task anotasi; kelas strata = label model untuk task ini")
	acak := fs.Int("acak", 150, "n sampel acak prevalensi (0 = tanpa)")
	per := fs.Int("per-strata", 0, "alokasi sama: n per stratum")
	total := fs.Int("total", 0, "alokasi proporsional: total n strata")
	minPer := fs.Int("min-per-strata", 0, "alokasi proporsional: minimum per stratum")
	seed := fs.String("seed", "", "seed (bawaan: acak kriptografis, dicetak & disimpan)")
	model := fs.String("model", "", "model_id sumber kelas (bawaan: label terbaru)")
	labels := fs.String("labels", "pos,neu,neg", "label kodebuku, dipisah koma")
	kodebuku := fs.String("kodebuku", "v1", "versi kodebuku/guideline")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *survey <= 0 || *batch == "" {
		return nil, errors.New("--survey dan --batch wajib")
	}
	if *per > 0 && *total > 0 {
		return nil, errors.New("pilih salah satu: --per-strata (alokasi sama) atau --total (proporsional)")
	}
	d := validasi.Design{Acak: *acak, PerStrata: *per, Total: *total, MinPerStrata: *minPer}
	switch {
	case *per > 0:
		d.Mode = validasi.AlokasiSama
	case *total > 0:
		d.Mode = validasi.AlokasiProporsional
	}
	if *seed == "" {
		d.Seed = randSeed()
	} else {
		s, err := strconv.ParseUint(*seed, 10, 63)
		if err != nil {
			return nil, fmt.Errorf("--seed harus bilangan bulat ≥ 0 (< 2^63): %w", err)
		}
		d.Seed = s
	}
	var lbls []string
	for _, l := range strings.Split(*labels, ",") {
		if l = strings.TrimSpace(l); l != "" {
			lbls = append(lbls, l)
		}
	}
	return &sampelOpts{spec: validasi.BatchSpec{BatchID: *batch, SurveyID: *survey, Task: *task, ModelID: *model,
		Guideline: *kodebuku, Labels: lbls, Design: d}}, nil
}

// cryptoSeed seed acak < 2^63 (muat di kolom bigint).
func cryptoSeed() uint64 {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return binary.LittleEndian.Uint64(b[:]) >> 1
}

func openValidasiDB(ctx context.Context) (*config.Config, *pgxpool.Pool, error) {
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
	return cfg, pool, nil
}

func lsClient(cfg *config.Config) (*ls.Client, error) {
	tok, err := ls.LoadToken(cfg.SecretsDir)
	if err != nil {
		return nil, err
	}
	return ls.New(ls.URLFromEnv(), tok, ls.Options{})
}

func runValidasiSampel(ctx context.Context, args []string) error {
	o, err := parseSampelFlags(args, cryptoSeed)
	if err != nil {
		return err
	}
	_, pool, err := openValidasiDB(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	res, err := validasi.CreateBatch(ctx, pool, o.spec)
	if err != nil {
		return err
	}
	printSampel(os.Stdout, o.spec, res)
	return nil
}

func printSampel(w io.Writer, spec validasi.BatchSpec, res *validasi.Result) {
	fmt.Fprintf(w, "Batch %s · survei %d · task %s · seed %d · kerangka N=%d\n", spec.BatchID, spec.SurveyID, spec.Task, spec.Design.Seed, res.FrameN)
	if res.AcakN > 0 {
		fmt.Fprintf(w, "Prevalensi (acak): n=%d π=%.6f\n", res.AcakN, res.AcakProb)
	}
	if len(res.Strata) > 0 {
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "STRATUM (kanal|bahasa|kelas)\tN\tn\tπ")
		for _, s := range res.Strata {
			fmt.Fprintf(tw, "%s\t%d\t%d\t%.6f\n", s.Stratum, s.N, s.SampleN, s.Prob)
		}
		_ = tw.Flush()
	}
	fmt.Fprintf(w, "Total pick %d (tumpang-tindih acak∩strata %d → satu tugas anotasi per post)\n", len(res.Picks), res.Duplicates)
}

func runValidasiKirim(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("validasi kirim", flag.ContinueOnError)
	batch := fs.String("batch", "", "id batch")
	overlap := fs.Int("overlap", 2, "jumlah coder per tugas (maximum_annotations)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *batch == "" {
		return errors.New("--batch wajib")
	}
	cfg, pool, err := openValidasiDB(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	c, err := lsClient(cfg)
	if err != nil {
		return err
	}
	st, err := validasi.Push(ctx, pool, c, *batch, *overlap)
	if st != nil {
		fmt.Printf("Proyek Label Studio %d (baru: %v): %d tugas diimpor, %d sudah ada\n", st.ProjectID, st.ProjectBaru, st.Imported, st.Existing)
	}
	return err
}

func runValidasiAmbil(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("validasi ambil", flag.ContinueOnError)
	batch := fs.String("batch", "", "id batch")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *batch == "" {
		return errors.New("--batch wajib")
	}
	cfg, pool, err := openValidasiDB(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	c, err := lsClient(cfg)
	if err != nil {
		return err
	}
	st, err := validasi.Pull(ctx, pool, c, *batch)
	if st != nil {
		fmt.Printf("%d tugas beranotasi: %d anotasi disimpan, %d dilewati (skip), %d label di luar kodebuku, %d tugas asing\n",
			st.Tasks, st.Saved, st.Cancelled, st.BadLabel, st.ForeignTask)
		if st.UnknownCoder > 0 {
			fmt.Printf("PERINGATAN: %d anotasi dari pengguna Label Studio yang belum dipetakan (id %v): "+
				"jalankan `opini validasi coder --user <nama> --ls-user-id <id>` lalu ambil ulang\n", st.UnknownCoder, st.UnknownCoderID)
		}
	}
	return err
}

func runValidasiCoder(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("validasi coder", flag.ContinueOnError)
	user := fs.String("user", "", "username Opini")
	peran := fs.String("peran", "coder", "coder | adjudikator")
	lsID := fs.Int64("ls-user-id", 0, "id pengguna Label Studio lokal (lihat `opini validasi ls-users`)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, pool, err := openValidasiDB(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	if *user != "" {
		var id *int64
		if *lsID > 0 {
			id = lsID
		}
		if _, err := validasi.UpsertCoder(ctx, pool, *user, *peran, id); err != nil {
			return err
		}
	}
	cs, err := validasi.ListCoders(ctx, pool)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "USER\tPERAN\tLS_USER_ID\tAKTIF")
	for _, c := range cs {
		lsv := "-"
		if c.LSUserID != nil {
			lsv = strconv.FormatInt(*c.LSUserID, 10)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%v\n", c.Username, c.Peran, lsv, c.Aktif)
	}
	return tw.Flush()
}

func runValidasiLSUsers(ctx context.Context, _ []string) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("muat konfigurasi: %w", err)
	}
	c, err := lsClient(cfg)
	if err != nil {
		return err
	}
	us, err := c.Users(ctx)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tEMAIL")
	for _, u := range us {
		fmt.Fprintf(tw, "%d\t%s\n", u.ID, u.Email)
	}
	return tw.Flush()
}

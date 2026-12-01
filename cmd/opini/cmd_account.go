package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/accounts"
	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/telegram"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/store"
)

func init() {
	cli.Register(&cli.Command{Name: "account add", Usage: "tambah/login ulang akun: --platform telegram|x|tiktok|instagram|facebook|threads --label NAMA [--file BERKAS] (rahasia tidak pernah lewat argumen)", Run: runAccountAdd})
	cli.Register(&cli.Command{Name: "account list", Usage: "daftar akun platform (tanpa rahasia) [--platform P]", Run: runAccountList})
	cli.Register(&cli.Command{Name: "account disable", Usage: "nonaktifkan akun: <id> | --platform P --label NAMA", Run: runAccountDisable})
	cli.Register(&cli.Command{Name: "account enable", Usage: "aktifkan kembali akun: <id> | --platform P --label NAMA", Run: runAccountEnable})
	cli.Register(&cli.Command{Name: "telegram channel", Usage: "kanal Telegram kurasi: add <username> | list | remove <username>", Run: runTelegramChannel})
}

// accountPlatforms platform yang didukung `account add`: telegram (login interaktif) + pool akun generik
// (x, tiktok, instagram, facebook, threads: cookie/sesi dibaca dari stdin atau --file).
var accountPlatforms = func() map[string]bool {
	m := map[string]bool{collect.Telegram: true}
	for _, p := range accounts.GenericPlatforms {
		m[p] = true
	}
	return m
}()

const accountAddUsage = "pakai: opini account add --platform <telegram|x|tiktok|instagram|facebook|threads> --label <nama> [--file <berkas-cookie>]"

// openAccounts membuka DB (+migrasi). withKeys=true juga memuat kunci instans dari secrets/opini.env.
func openAccounts(ctx context.Context, withKeys bool) (*accounts.Store, func(), error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, fmt.Errorf("muat konfigurasi: %w", err)
	}
	var keys *pseudo.Keys
	if withKeys {
		sec, err := cfg.Secret("OPINI_INSTANCE_KEY")
		if err != nil {
			return nil, nil, fmt.Errorf("kunci instans: %w", err)
		}
		if keys, err = pseudo.NewKeys(sec); err != nil {
			return nil, nil, fmt.Errorf("kunci instans: %w", err)
		}
	}
	pool, err := store.Open(ctx, cfg.DBURL)
	if err != nil {
		return nil, nil, fmt.Errorf("buka db: %w", err)
	}
	if err := store.MigrateUp(ctx, cfg.DBURL); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("migrasi: %w", err)
	}
	return accounts.New(pool, keys), pool.Close, nil
}

var _ accounts.DB = (*pgxpool.Pool)(nil)

// accountAddArgs argumen `account add`.
type accountAddArgs struct {
	platform, label string
	file            string // berkas cookie/sesi (platform generik); kosong = stdin
}

// parseAccountAddArgs hanya menerima --platform, --label, dan --file (PATH berkas, bukan isi). Rahasia
// (api_id, api_hash, nomor, OTP, 2FA, cookie) SENGAJA tidak punya flag: flag tak dikenal → galat, agar rahasia
// tidak pernah masuk riwayat shell/argumen.
func parseAccountAddArgs(args []string) (accountAddArgs, error) {
	var a accountAddArgs
	fs := flag.NewFlagSet("account add", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	p := fs.String("platform", "", "platform")
	l := fs.String("label", "", "nama akun (bebas, mis. riset1)")
	f := fs.String("file", "", "berkas cookie/sesi (platform generik)")
	if err := fs.Parse(args); err != nil {
		return a, fmt.Errorf("argumen tidak valid (%v). Rahasia TIDAK diterima lewat flag/env/argumen — ditanyakan tersembunyi atau dibaca dari stdin/berkas; %s", err, accountAddUsage)
	}
	if fs.NArg() > 0 {
		return a, errors.New("argumen posisi tidak diterima (rahasia tidak boleh lewat argumen); " + accountAddUsage)
	}
	a.platform, a.label, a.file = strings.ToLower(strings.TrimSpace(*p)), strings.TrimSpace(*l), strings.TrimSpace(*f)
	if a.platform == "" || a.label == "" {
		return a, errors.New("--platform dan --label wajib diisi; " + accountAddUsage)
	}
	if !accountPlatforms[a.platform] {
		return a, fmt.Errorf("platform %q belum didukung `account add` (tersedia: telegram, %s)", a.platform,
			strings.Join(accounts.GenericPlatforms, ", "))
	}
	if a.file != "" && a.platform == collect.Telegram {
		return a, errors.New("--file hanya untuk platform cookie/sesi (telegram memakai login interaktif)")
	}
	if len(a.label) > 64 || strings.ContainsAny(a.label, " \t\r\n") {
		return a, errors.New("label maksimal 64 karakter tanpa spasi")
	}
	return a, nil
}

// askHidden membaca input tersembunyi (tidak di-echo, tidak di-log) memakai readPassword (cmd_user.go).
func askHidden(prompt string) (string, error) {
	b, err := readPassword(prompt)
	if err != nil {
		return "", err
	}
	s := strings.TrimSpace(string(b))
	clear(b)
	return s, nil
}

func runAccountAdd(ctx context.Context, args []string) error {
	aa, err := parseAccountAddArgs(args)
	if err != nil {
		return err
	}
	if accounts.IsGeneric(aa.platform) {
		return runAccountAddGeneric(ctx, aa)
	}
	platform, label := aa.platform, aa.label
	st, closeFn, err := openAccounts(ctx, true)
	if err != nil {
		return err
	}
	defer closeFn()
	exists, err := st.Exists(ctx, platform, label)
	if err != nil {
		return err
	}
	if exists {
		fmt.Fprintf(os.Stderr, "Akun %s/%s sudah ada — sesi akan diganti dengan login baru.\n", platform, label)
	}
	fmt.Fprintln(os.Stderr, "Ambil api_id & api_hash di https://my.telegram.org → API development tools (lihat docs/SETUP-MANUAL.md).")
	fmt.Fprintln(os.Stderr, "Semua isian di bawah tersembunyi (tidak tampil di layar) dan tidak dicatat di log.")
	idStr, err := askHidden("api_id: ")
	if err != nil {
		return err
	}
	apiID, err := strconv.Atoi(idStr)
	if err != nil || apiID <= 0 {
		return errors.New("api_id harus berupa angka positif")
	}
	apiHash, err := askHidden("api_hash: ")
	if err != nil {
		return err
	}
	if len(apiHash) < 16 {
		return errors.New("api_hash terlalu pendek (cek kembali di my.telegram.org)")
	}
	lctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	sess, err := telegram.Login(lctx, apiID, apiHash, askHidden)
	if err != nil {
		return err
	}
	secret, err := accounts.MarshalTelegram(accounts.TelegramSecret{APIID: apiID, APIHash: apiHash, Session: sess})
	clear(sess)
	if err != nil {
		return err
	}
	id, inserted, err := st.Upsert(ctx, platform, label, secret)
	clear(secret)
	if err != nil {
		return err
	}
	verb := "diperbarui"
	if inserted {
		verb = "disimpan"
	}
	fmt.Printf("Akun %s %q %s (id=%d), sesi terenkripsi AES-GCM di basis data.\n", platform, label, verb, id)
	if chans, err := st.Channels(ctx, true); err == nil && len(chans) == 0 {
		fmt.Println("Langkah berikutnya: daftarkan kanal publik — opini telegram channel add <username>")
	}
	return nil
}

func runAccountList(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("account list", flag.ContinueOnError)
	platform := fs.String("platform", "", "saring platform")
	if err := fs.Parse(args); err != nil {
		return err
	}
	st, closeFn, err := openAccounts(ctx, false)
	if err != nil {
		return err
	}
	defer closeFn()
	list, err := st.List(ctx, strings.ToLower(strings.TrimSpace(*platform)))
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Println("Belum ada akun. Tambah: opini account add --platform telegram --label <nama>")
		return nil
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tPLATFORM\tLABEL\tSTATUS\tJEDA SAMPAI\tTERAKHIR DIPAKAI\tGAGAL\tDIBUAT")
	ft := func(t *time.Time) string {
		if t == nil {
			return "-"
		}
		return t.Local().Format(time.DateTime)
	}
	for _, a := range list {
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%d\t%s\n", a.ID, a.Platform, a.Label, a.Status, ft(a.CooldownUntil),
			ft(a.LastUsedAt), a.FailCount, a.CreatedAt.Local().Format(time.DateTime))
	}
	return tw.Flush()
}

// resolveAccountID membaca "<id>" atau "--platform P --label L".
func resolveAccountID(ctx context.Context, st *accounts.Store, name string, args []string) (int64, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	platform := fs.String("platform", "", "platform")
	label := fs.String("label", "", "label akun")
	if err := fs.Parse(args); err != nil {
		return 0, err
	}
	if fs.NArg() == 1 && *platform == "" && *label == "" {
		id, err := strconv.ParseInt(fs.Arg(0), 10, 64)
		if err != nil || id <= 0 {
			return 0, fmt.Errorf("id akun tidak valid %q", fs.Arg(0))
		}
		return id, nil
	}
	if fs.NArg() == 0 && *platform != "" && *label != "" {
		return st.FindID(ctx, strings.ToLower(*platform), *label)
	}
	return 0, fmt.Errorf("pakai: opini %s <id> | --platform P --label NAMA", name)
}

func setAccountStatus(ctx context.Context, name, status string, args []string) error {
	st, closeFn, err := openAccounts(ctx, false)
	if err != nil {
		return err
	}
	defer closeFn()
	id, err := resolveAccountID(ctx, st, name, args)
	if err != nil {
		return err
	}
	if err := st.SetStatus(ctx, id, status, nil); err != nil {
		return err
	}
	fmt.Printf("Akun id=%d sekarang berstatus %s.\n", id, status)
	return nil
}

func runAccountDisable(ctx context.Context, args []string) error {
	return setAccountStatus(ctx, "account disable", accounts.StatusNonaktif, args)
}

func runAccountEnable(ctx context.Context, args []string) error {
	return setAccountStatus(ctx, "account enable", accounts.StatusAktif, args)
}

func runTelegramChannel(ctx context.Context, args []string) error {
	usage := errors.New("pakai: opini telegram channel add <username> | list | remove <username>")
	if len(args) == 0 {
		return usage
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "add", "remove":
		if len(rest) != 1 {
			return usage
		}
		if _, err := accounts.NormalizeUsername(rest[0]); err != nil {
			return err
		}
	case "list":
		if len(rest) != 0 {
			return usage
		}
	default:
		return usage
	}
	st, closeFn, err := openAccounts(ctx, false)
	if err != nil {
		return err
	}
	defer closeFn()
	switch sub {
	case "add":
		u, _ := accounts.NormalizeUsername(rest[0])
		inserted, err := st.AddChannel(ctx, u)
		if err != nil {
			return err
		}
		if inserted {
			fmt.Printf("Kanal @%s ditambahkan ke daftar kurasi.\n", u)
		} else {
			fmt.Printf("Kanal @%s sudah ada (diaktifkan).\n", u)
		}
	case "remove":
		u, _ := accounts.NormalizeUsername(rest[0])
		if err := st.RemoveChannel(ctx, u); err != nil {
			return err
		}
		fmt.Printf("Kanal @%s dihapus dari daftar kurasi.\n", u)
	case "list":
		chans, err := st.Channels(ctx, false)
		if err != nil {
			return err
		}
		if len(chans) == 0 {
			fmt.Println("Belum ada kanal kurasi. Tambah: opini telegram channel add <username>")
			return nil
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "USERNAME\tJUDUL\tAKTIF\tTER-RESOLVE\tGALAT TERAKHIR")
		for _, c := range chans {
			res := "belum"
			if c.ChannelID != 0 {
				res = "ya"
			}
			aktif := "ya"
			if !c.Active {
				aktif = "tidak"
			}
			fmt.Fprintf(tw, "@%s\t%s\t%s\t%s\t%s\n", c.Username, dash(c.Title), aktif, res, dash(c.LastError))
		}
		return tw.Flush()
	}
	return nil
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

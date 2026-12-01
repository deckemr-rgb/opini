package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/opini-riset/opini/internal/auth"
	"github.com/opini-riset/opini/internal/bench"
	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/store"
)

func init() {
	cli.Register(&cli.Command{
		Name: "bench ram",
		Usage: "sampler RAM/CPU/GPU M0b(6)/(7) ke CSV: --csv <berkas> [--interval 2s] [--duration 30m] " +
			"[--name opini.exe,vmmemWSL] [--tree uji=<pid>] [--docker opini-] [--gpu] [--stop-when-exit]",
		Run: runBenchRAM,
	})
	cli.Register(&cli.Command{
		Name:  "bench ram-ringkas",
		Usage: "ringkas CSV `bench ram`: --csv <berkas> [--marks 0,5,10,20,30] [--window 30s] [--slope-from 5] [--json]",
		Run:   runBenchRAMSummary,
	})
	cli.Register(&cli.Command{
		Name: "bench beban",
		Usage: "pembangkit beban sesi pencarian nyata ke instans UJI: --base http://127.0.0.1:<port> --db <url DB uji> " +
			"[--duration 30m] [--burst 4] [--every 2m,3m,2m30s] [--plan cepat:7d,riset:7d] [--channels news,youtube] " +
			"[--queries ...] [--drain 5m] [--json <berkas>] [--queue-csv <berkas>]",
		Run: runBenchBeban,
	})
}

// csvList "a, b,,c" → [a b c].
func csvList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// parseTrees "uji=123,demo=456" → map label→pid.
func parseTrees(s string) (map[string]uint32, error) {
	out := map[string]uint32{}
	for _, p := range csvList(s) {
		label, pidS, ok := strings.Cut(p, "=")
		if !ok || strings.TrimSpace(label) == "" {
			return nil, fmt.Errorf("--tree %q: format label=pid", p)
		}
		pid, err := strconv.ParseUint(strings.TrimSpace(pidS), 10, 32)
		if err != nil || pid == 0 {
			return nil, fmt.Errorf("--tree %q: pid tidak valid", p)
		}
		out[strings.TrimSpace(label)] = uint32(pid)
	}
	return out, nil
}

// parseDurations "2m,3m,2m30s" → []time.Duration (masing-masing > 0).
func parseDurations(s string) ([]time.Duration, error) {
	var out []time.Duration
	for _, p := range csvList(s) {
		d, err := time.ParseDuration(p)
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("durasi %q tidak valid", p)
		}
		out = append(out, d)
	}
	return out, nil
}

func parseMarks(s string) ([]float64, error) {
	var out []float64
	for _, p := range csvList(s) {
		v, err := strconv.ParseFloat(p, 64)
		if err != nil || v < 0 {
			return nil, fmt.Errorf("menit %q tidak valid", p)
		}
		out = append(out, v)
	}
	return out, nil
}

func runBenchRAM(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bench ram", flag.ContinueOnError)
	out := fs.String("csv", "", "berkas CSV keluaran (wajib)")
	interval := fs.Duration("interval", 2*time.Second, "jarak sampel")
	duration := fs.Duration("duration", 0, "lama sampling (0 = sampai Ctrl+C / semua akar --tree keluar bila --stop-when-exit)")
	names := fs.String("name", "opini.exe,vmmemWSL,vmmem", "nama image proses yang dijumlahkan (dipisah koma)")
	trees := fs.String("tree", "", "label=pid: pid + semua turunannya (mis. opini.exe uji + yt-dlp anaknya)")
	docker := fs.String("docker", "opini-", "prefiks nama container untuk docker stats (kosong = tidak; * = semua)")
	gpu := fs.Bool("gpu", true, "sampel nvidia-smi (suhu, clock SM, daya, VRAM, utilisasi)")
	stop := fs.Bool("stop-when-exit", false, "berhenti bila semua akar --tree sudah keluar")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("bench ram: %w", err)
	}
	if strings.TrimSpace(*out) == "" {
		return errors.New("bench ram: --csv wajib")
	}
	tr, err := parseTrees(*trees)
	if err != nil {
		return fmt.Errorf("bench ram: %w", err)
	}
	if *interval < 200*time.Millisecond {
		return errors.New("bench ram: --interval minimal 200ms")
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return fmt.Errorf("bench ram: %w", err)
	}
	f, err := os.Create(*out)
	if err != nil {
		return fmt.Errorf("bench ram: %w", err)
	}
	cfg := bench.RAMConfig{Names: csvList(*names), Trees: tr, Interval: *interval, Duration: *duration,
		Docker: csvList(*docker), GPU: *gpu, StopWhenTreesExit: *stop}
	fmt.Fprintf(os.Stderr, "bench ram: sampling tiap %s ke %s (nama=%v pohon=%v docker=%v gpu=%v)\n", *interval, *out, cfg.Names, tr, cfg.Docker, *gpu)
	n, err := bench.RunRAM(ctx, cfg, f)
	if cerr := f.Close(); err == nil && cerr != nil {
		err = cerr
	}
	fmt.Fprintf(os.Stderr, "bench ram: %d baris ditulis\n", n)
	if err != nil {
		return fmt.Errorf("bench ram: %w", err)
	}
	return nil
}

func runBenchRAMSummary(_ context.Context, args []string) error {
	fs := flag.NewFlagSet("bench ram-ringkas", flag.ContinueOnError)
	in := fs.String("csv", "", "CSV dari `opini bench ram`")
	marksS := fs.String("marks", "0,5,10,20,30", "menit titik tabel")
	window := fs.Duration("window", 30*time.Second, "rata-rata sampel ±window di sekitar titik")
	slopeFrom := fs.Float64("slope-from", 5, "menit awal regresi kemiringan memori")
	kinds := fs.String("kinds", "sum,sys,docker,gpu", "jenis baris yang diringkas")
	asJSON := fs.Bool("json", false, "keluaran JSON")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("bench ram-ringkas: %w", err)
	}
	marks, err := parseMarks(*marksS)
	if err != nil {
		return fmt.Errorf("bench ram-ringkas: %w", err)
	}
	f, err := os.Open(*in)
	if err != nil {
		return fmt.Errorf("bench ram-ringkas: %w", err)
	}
	defer f.Close()
	ss, err := bench.SummarizeRAM(f, bench.RAMSummaryOpts{Marks: marks, Window: *window, SlopeFrom: *slopeFrom, Kinds: csvList(*kinds)})
	if err != nil {
		return fmt.Errorf("bench ram-ringkas: %w", err)
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(ss)
	}
	return bench.WriteRAMMarkdown(os.Stdout, ss, marks)
}

// defaultBebanQueries kata kunci isu Indonesia yang bergilir (topik berita & YouTube yang ramai).
const defaultBebanQueries = "banjir Jakarta,harga beras,kenaikan BBM,makan bergizi gratis,PHK pabrik,judi online," +
	"pilkada,gempa,demo mahasiswa,harga cabai,tarif listrik,korupsi"

func runBenchBeban(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bench beban", flag.ContinueOnError)
	base := fs.String("base", "", "URL instans uji `opini serve --with-worker`, mis. http://127.0.0.1:<port>")
	dbURL := fs.String("db", "", "URL Postgres UJI instans itu (DB utama port 5433 ditolak)")
	duration := fs.Duration("duration", 30*time.Minute, "lama fase pembuatan sesi")
	burst := fs.Int("burst", 4, "sesi yang dibuat sekaligus di awal")
	every := fs.String("every", "2m,3m,2m30s", "jeda antar-sesi setelah ledakan, bergilir (kosong = tanpa sesi lanjutan)")
	plan := fs.String("plan", "cepat:7d,riset:7d,cepat:24h", "jenis sesi bergilir mode:rentang (rentang 24h|7d|30d)")
	channels := fs.String("channels", "news,youtube", "kanal setiap sesi")
	queries := fs.String("queries", defaultBebanQueries, "kata kunci bergilir (dipisah koma)")
	sseMax := fs.Duration("sse-max", 20*time.Minute, "batas satu koneksi SSE")
	queueEvery := fs.Duration("queue-every", 30*time.Second, "jarak sampel antrean River")
	drain := fs.Duration("drain", 0, "setelah --duration: tunggu SSE terbuka selesai paling lama selama ini")
	jsonOut := fs.String("json", "", "berkas JSON hasil lengkap (kosong = tidak)")
	queueCSV := fs.String("queue-csv", "", "berkas CSV antrean River berkala (kosong = tidak)")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("bench beban: %w", err)
	}
	if strings.TrimSpace(*base) == "" || strings.TrimSpace(*dbURL) == "" {
		return errors.New("bench beban: --base dan --db wajib (instans & DB uji)")
	}
	mainURL := ""
	if cfg, err := config.Load(); err == nil {
		mainURL = cfg.DBURL
	}
	if err := checkTestDB(*dbURL, mainURL); err != nil {
		return fmt.Errorf("bench beban: %w", err)
	}
	if *base == "http://"+defaultListen || *base == "http://localhost:8080" {
		return errors.New("bench beban: menolak instans demo 127.0.0.1:8080; pakai instans uji di port acak")
	}
	pl, err := bench.ParseLoadPlan(*plan, csvList(*channels))
	if err != nil {
		return fmt.Errorf("bench beban: %w", err)
	}
	ev, err := parseDurations(*every)
	if err != nil {
		return fmt.Errorf("bench beban: %w", err)
	}
	pool, err := store.Open(ctx, *dbURL)
	if err != nil {
		return fmt.Errorf("bench beban: buka db uji: %w", err)
	}
	defer pool.Close()
	// pengguna sekali pakai dengan kata sandi acak (hanya di memori)
	rb := make([]byte, 18)
	if _, err := rand.Read(rb); err != nil {
		return fmt.Errorf("bench beban: kata sandi acak: %w", err)
	}
	pass := base64.RawURLEncoding.EncodeToString(rb)
	user := "beban-" + hex.EncodeToString(rb[:3])
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	if _, err := auth.NewService(pool, log).CreateUser(ctx, user, "Uji beban", "admin", pass); err != nil {
		return fmt.Errorf("bench beban: buat pengguna uji: %w", err)
	}
	var qw io.Writer
	if *queueCSV != "" {
		f, err := os.Create(*queueCSV)
		if err != nil {
			return fmt.Errorf("bench beban: %w", err)
		}
		defer f.Close()
		qw = f
	}
	res, err := bench.RunLoad(ctx, bench.LoadConfig{Base: *base, User: user, Pass: pass, Duration: *duration, Burst: *burst,
		Every: ev, Plan: pl, Queries: csvList(*queries), SSEMax: *sseMax, QueueEvery: *queueEvery, Drain: *drain,
		Log: os.Stderr, QueueCSV: qw}, pool)
	if res != nil && *jsonOut != "" {
		b, jerr := json.MarshalIndent(res, "", "  ")
		if jerr == nil {
			jerr = os.WriteFile(*jsonOut, b, 0o644)
		}
		if jerr != nil {
			fmt.Fprintln(os.Stderr, "bench beban: tulis json:", jerr)
		}
	}
	if res != nil {
		if werr := bench.WriteLoadSummary(os.Stdout, res); werr != nil && err == nil {
			err = werr
		}
	}
	if err != nil {
		return fmt.Errorf("bench beban: %w", err)
	}
	return nil
}

// Package e2e: harness `opini e2e` — Postgres uji sekali-pakai, server + worker in-process di port acak,
// collector fixture, lalu skenario Chrome (chromedp) dengan pengukuran PROMPT §3.9. Hasil berupa tabel
// lulus/gagal (stdout + docs/E2E.md) dan screenshot docs/screenshots/m1-*.png.
package e2e

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/auth"
	"github.com/opini-riset/opini/internal/collect/fixture"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/server"
	"github.com/opini-riset/opini/internal/store"
)

// Options konfigurasi satu kali jalan.
type Options struct {
	Live         bool          // pakai collector nyata (internet) alih-alih fixture
	GPU          bool          // jalankan worker gpu uji (opini-gpu:dev) pada DB uji + cek sentimen live
	GPUImage     string        // image worker gpu (default opini-gpu:dev)
	ModelsHost   string        // folder model di host untuk /models (default E:/opini-data/models)
	Headful      bool          // tampilkan jendela Chrome
	OutDir       string        // folder screenshot (docs/screenshots)
	Query        string        // kueri pencarian
	StreamFor    time.Duration // jendela streaming untuk CLS (default 60 s)
	ScrollFor    time.Duration // jendela scroll untuk frame/long task (default 10 s)
	FixtureDelay time.Duration // jeda antar-item fixture
	ChromePath   string
	UserDataDir  string
	TmpRoot      string // akar file sementara (E:\opini-data\tmp)
	TestdataDir  string // kosong = cari "testdata" ke atas dari cwd
	Stdout       io.Writer
}

// Defaults mengisi nilai kosong.
func (o *Options) Defaults() {
	if o.OutDir == "" {
		o.OutDir = filepath.Join("docs", "screenshots")
	}
	if o.Query == "" {
		o.Query = "banjir Jakarta"
	}
	if o.StreamFor <= 0 {
		o.StreamFor = 60 * time.Second
	}
	if o.ScrollFor <= 0 {
		o.ScrollFor = 10 * time.Second
	}
	if o.FixtureDelay <= 0 {
		o.FixtureDelay = 400 * time.Millisecond
	}
	if o.ChromePath == "" {
		o.ChromePath = `C:\Program Files\Google\Chrome\Application\chrome.exe`
	}
	if o.TmpRoot == "" {
		o.TmpRoot = `E:\opini-data\tmp`
	}
	if o.UserDataDir == "" {
		o.UserDataDir = filepath.Join(o.TmpRoot, "chrome-e2e")
	}
	if o.GPUImage == "" {
		o.GPUImage = "opini-gpu:dev"
	}
	if o.ModelsHost == "" {
		o.ModelsHost = "E:/opini-data/models"
	}
	if o.Stdout == nil {
		o.Stdout = os.Stdout
	}
}

// cred kredensial e2e (hanya di memori, tidak pernah di-log).
type cred struct {
	User, Pass, Role string
	ID               int64
}

// env lingkungan berjalan.
type env struct {
	opt    Options
	log    *slog.Logger
	pool   *pgxpool.Pool
	base   string
	admin  cred
	coder  cred
	report *Report
	worker bool
	gpu    *GPUWorker
}

func (e *env) say(format string, a ...any) {
	fmt.Fprintf(e.opt.Stdout, "e2e: "+format+"\n", a...)
}

// Run menjalankan seluruh harness. Galat = infrastruktur gagal disiapkan; kegagalan uji ada di Report.
func Run(ctx context.Context, opt Options) (*Report, error) {
	opt.Defaults()
	rep := &Report{Started: time.Now(), Mode: "fixture"}
	if opt.Live {
		rep.Mode = "live"
	}
	if opt.GPU {
		rep.Mode += "+gpu"
	}
	defer func() { rep.Duration = time.Since(rep.Started) }()

	if err := os.MkdirAll(opt.TmpRoot, 0o755); err != nil {
		return rep, fmt.Errorf("buat folder tmp: %w", err)
	}
	work, err := os.MkdirTemp(opt.TmpRoot, "e2e-")
	if err != nil {
		return rep, fmt.Errorf("buat folder kerja: %w", err)
	}
	defer os.RemoveAll(work)
	logDir := filepath.Join(opt.TmpRoot, "e2e-logs")
	log, closer, err := fileLogger(logDir)
	if err != nil {
		return rep, err
	}
	defer closer.Close()

	e := &env{opt: opt, log: log, report: rep}
	e.say("log server/worker → %s", logDir)

	// 1. Postgres uji.
	e.say("menyalakan Postgres uji (docker)…")
	pg, err := StartPG(ctx)
	if err != nil {
		return rep, err
	}
	defer pg.Close()
	e.say("Postgres siap: container %s", pg.Name)

	// 2. Konfigurasi terisolasi (rahasia acak di folder kerja, bukan secrets produksi).
	cfg, err := isolatedConfig(work, pg.URL)
	if err != nil {
		return rep, err
	}
	pool, err := store.Open(ctx, pg.URL)
	if err != nil {
		return rep, fmt.Errorf("buka db uji: %w", err)
	}
	defer pool.Close()
	e.pool = pool

	// 2b. Worker gpu uji (opsional) pada DB uji yang sama; opini-gpu utama dihentikan sementara.
	if opt.GPU {
		// skema River lebih dulu: container dan worker in-process sama-sama memigrasi (hindari balapan)
		if err := migrateRiver(ctx, pool, log); err != nil {
			return rep, fmt.Errorf("migrasi river: %w", err)
		}
		e.say("menyalakan worker gpu uji (%s), opini-gpu utama dihentikan sementara…", opt.GPUImage)
		g, err := StartGPU(ctx, pg.URL, opt.GPUImage, opt.ModelsHost)
		defer func() {
			if cerr := g.Close(); cerr != nil {
				e.say("PERINGATAN: %v", cerr)
			}
		}()
		if err != nil {
			rep.Add("worker gpu uji siap", false, "", "", err.Error())
			return rep, err
		}
		e.gpu = g
		rep.Add("worker gpu uji siap", true, fmt.Sprintf("%.1f s", g.Ready.Seconds()), "", g.Name+" (sesi ORT CUDA, DB uji sama)")
		e.say("worker gpu uji siap: %s (%.1f s)", g.Name, g.Ready.Seconds())
	}

	// 3. Pengguna e2e dengan kata sandi acak.
	as := auth.NewService(pool, log)
	if e.admin, err = newUser(ctx, as, "e2e-admin", "admin"); err != nil {
		return rep, err
	}
	if e.coder, err = newUser(ctx, as, "e2e-coder", "coder"); err != nil {
		return rep, err
	}

	// 4. Collector fixture.
	if !opt.Live {
		dir := opt.TestdataDir
		if dir == "" {
			if dir, err = fixture.FindDir("."); err != nil {
				return rep, err
			}
		}
		cols, err := fixture.Load(dir, time.Now(), opt.FixtureDelay)
		if err != nil {
			return rep, err
		}
		for _, c := range cols {
			overrideCollector(c.Name(), c)
		}
		e.say("collector fixture terpasang: %v (jeda %s)", fixture.Names(cols), opt.FixtureDelay)
	}

	// 5. Server + worker in-process di port acak.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return rep, fmt.Errorf("listen: %w", err)
	}
	srv := server.New(cfg, pool, log)
	hs := srv.HTTPServer(ln.Addr().String())
	go func() {
		if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server e2e berhenti", "err", err)
		}
	}()
	defer func() {
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := hs.Shutdown(sctx); err != nil {
			_ = hs.Close()
		}
	}()
	e.base = "http://" + ln.Addr().String()
	rep.BaseURL = e.base

	wctx, wcancel := context.WithCancel(ctx)
	defer wcancel()
	if server.WorkerStarter != nil {
		e.worker = true
		go func() {
			if err := server.WorkerStarter(wctx, cfg, pool, log); err != nil && !errors.Is(err, context.Canceled) {
				log.Error("worker e2e berhenti", "err", err)
			}
		}()
	}
	rep.Add("worker River in-process", e.worker, boolStr(e.worker, "aktif", "tidak ada"), "", "server.WorkerStarter dari paket jobs")
	e.say("server %s (worker: %v)", e.base, e.worker)

	// 6. Skenario browser.
	if err := os.MkdirAll(opt.OutDir, 0o755); err != nil {
		return rep, fmt.Errorf("buat folder screenshot: %w", err)
	}
	if err := e.browse(ctx); err != nil {
		rep.Add("skenario browser selesai", false, "", "", err.Error())
	}
	return rep, nil
}

func isolatedConfig(work, dbURL string) (*config.Config, error) {
	cfg := &config.Config{
		DataDir: work, SecretsDir: filepath.Join(work, "secrets"), LogDir: filepath.Join(work, "logs"),
		TmpDir: filepath.Join(work, "tmp"), ThumbsDir: filepath.Join(work, "thumbs"), ModelsDir: filepath.Join(work, "models"),
		Listen: "127.0.0.1:0", DBURL: dbURL, OllamaURL: "http://127.0.0.1:1", ThumbQuotaBytes: 256 << 20,
	}
	for _, d := range []string{cfg.SecretsDir, cfg.LogDir, cfg.TmpDir, cfg.ThumbsDir, cfg.ModelsDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, fmt.Errorf("buat %s: %w", d, err)
		}
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("kunci instans acak: %w", err)
	}
	env := "OPINI_DB_URL=" + dbURL + "\nOPINI_INSTANCE_KEY=" + base64.StdEncoding.EncodeToString(key) + "\n"
	if err := os.WriteFile(filepath.Join(cfg.SecretsDir, "opini.env"), []byte(env), 0o600); err != nil {
		return nil, fmt.Errorf("tulis opini.env uji: %w", err)
	}
	return cfg, nil
}

func newUser(ctx context.Context, as *auth.Service, username, role string) (cred, error) {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return cred{}, fmt.Errorf("kata sandi acak: %w", err)
	}
	c := cred{User: username, Pass: base64.RawURLEncoding.EncodeToString(b), Role: role}
	id, err := as.CreateUser(ctx, username, "E2E "+role, role, c.Pass)
	if err != nil {
		return cred{}, fmt.Errorf("buat pengguna %s: %w", username, err)
	}
	c.ID = id
	return c, nil
}

func boolStr(b bool, y, n string) string {
	if b {
		return y
	}
	return n
}

// fileLogger log JSON server/worker ke berkas (stdout tetap bersih untuk tabel hasil); slog default ikut
// diarahkan ke berkas yang sama.
func fileLogger(dir string) (*slog.Logger, io.Closer, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, fmt.Errorf("buat folder log e2e: %w", err)
	}
	p := filepath.Join(dir, "e2e-"+time.Now().Format("20060102-150405")+".log")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, nil, fmt.Errorf("buka log e2e %s: %w", p, err)
	}
	l := slog.New(slog.NewJSONHandler(f, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(l)
	return l, f, nil
}

package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/external"
	"github.com/opini-riset/opini/internal/collect/kaskus"
	"github.com/opini-riset/opini/internal/collect/news"
	"github.com/opini-riset/opini/internal/collect/tiktokresearch"
	"github.com/opini-riset/opini/internal/collect/youtube"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/gpuown"
	"github.com/opini-riset/opini/internal/imgproxy"
	"github.com/opini-riset/opini/internal/isu"
	"github.com/opini-riset/opini/internal/netsafe"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/server"
)

func init() {
	registerDefaults()
	server.WorkerStarter = Start
}

var defaultsOnce sync.Once

// registerDefaults mendaftarkan collector bawaan (gdelt, gnews, ytdlp) dengan klien netsafe.
// Collector `portal` (portal.Multi: detik, kompas, antara, republika, sindonews) dibungkus newPortal.
func registerDefaults() {
	defaultsOnce.Do(func() {
		hc := netsafe.NewClient(netsafe.Options{})
		// GDELT sering lambat (>10 dtk) — klien netsafe sama dengan batas waktu total lebih longgar.
		slow := *hc
		slow.Timeout = 30 * time.Second
		collect.Register(news.NewGDELT(&slow))
		collect.Register(news.NewGNews(hc))
		collect.Register(youtube.New())
		collect.Register(newPortal(hc))
		collect.Register(kaskus.New(hc))
		dataDir := os.Getenv("OPINI_DATA")
		if dataDir == "" {
			dataDir = `E:\opini-data`
		}
		tokenFile := filepath.Join(dataDir, "secrets", tiktokresearch.TokenFile)
		if info, err := os.Stat(tokenFile); err == nil && info.Mode().IsRegular() {
			collect.Register(tiktokresearch.New(tokenFile, hc))
		}
		registerExternal(slog.Default())
	})
}

// Deps dependensi worker.
type Deps struct {
	DataDir       string
	TeamCollector bool // S2 fetches jobs without taking leadership from the primary laptop.
	DB            *pgxpool.Pool
	Keys          *pseudo.Keys
	Images        *imgproxy.Service // nil = tanpa job thumbs
	HTTP          *http.Client      // klien netsafe untuk enrich/linkresolve
	Log           *slog.Logger
	// Transcriber job transkrip (nil = job transcript dibatalkan).
	Transcriber *Transcriber
	// ModelsDir folder models (config.ModelsDir): bila model multihead terpasang di sana, post berlabel
	// baseline saja di-enqueue ulang untuk sentimen + emosi (UnlabeledSentimentFor). Kosong = tidak dicek.
	ModelsDir     string
	tiktokBrowser *external.TikTokBrowser
	// Insert klien River untuk meng-enqueue job lanjutan dari dalam worker (diisi NewClientWith).
	river *river.Client[pgx.Tx]
}

// MigrateRiver menjalankan migrasi skema River (rivermigrate, arah up) — idempoten.
func MigrateRiver(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) error {
	m, err := rivermigrate.New(riverpgxv5.New(pool), &rivermigrate.Config{Logger: quietLogger(log)})
	if err != nil {
		return fmt.Errorf("rivermigrate: %w", err)
	}
	res, err := m.Migrate(ctx, rivermigrate.DirectionUp, nil)
	if err != nil {
		return fmt.Errorf("migrasi river: %w", err)
	}
	if log != nil && len(res.Versions) > 0 {
		log.Info("migrasi river diterapkan", "jumlah", len(res.Versions))
	}
	return nil
}

func quietLogger(log *slog.Logger) *slog.Logger {
	if log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return log
}

// NewClient membuat klien River. withWorkers=false → klien insert-only (proses serve tanpa worker).
// withWorkers=true → klien dengan semua worker & antrean default (butuh OPINI_INSTANCE_KEY).
// Migrasi skema River dijalankan lebih dulu.
func NewClient(ctx context.Context, pool *pgxpool.Pool, cfg *config.Config, log *slog.Logger, withWorkers bool) (*river.Client[pgx.Tx], error) {
	if log == nil {
		log = slog.Default()
	}
	if err := MigrateRiver(ctx, pool, log); err != nil {
		return nil, err
	}
	if !withWorkers {
		c, err := river.NewClient(riverpgxv5.New(pool), &river.Config{Logger: riverLogger(log)})
		if err != nil {
			return nil, fmt.Errorf("klien river insert-only: %w", err)
		}
		return c, nil
	}
	deps, err := DepsFromConfig(pool, cfg, log)
	if err != nil {
		return nil, err
	}
	return NewClientWith(deps, nil)
}

// DepsFromConfig menyusun Deps dari konfigurasi (kunci instans dari secrets).
func DepsFromConfig(pool *pgxpool.Pool, cfg *config.Config, log *slog.Logger) (*Deps, error) {
	if cfg == nil {
		return nil, errors.New("konfigurasi nil")
	}
	sec, err := cfg.Secret("OPINI_INSTANCE_KEY")
	if err != nil {
		return nil, fmt.Errorf("kunci instans: %w", err)
	}
	keys, err := pseudo.NewKeys(sec)
	if err != nil {
		return nil, fmt.Errorf("kunci instans: %w", err)
	}
	hc := netsafe.NewClient(netsafe.Options{})
	img := &imgproxy.Service{DB: pool, Dir: cfg.ThumbsDir, Client: hc, QuotaBytes: cfg.ThumbQuotaBytes, Log: log}
	return &Deps{DataDir: cfg.DataDir, DB: pool, Keys: keys, Images: img, HTTP: hc, Log: log, ModelsDir: cfg.ModelsDir,
		Transcriber: NewTranscriber(cfg, pool, log)}, nil
}

// riverLogger: River cukup bising di level info; teruskan hanya warn+.
func riverLogger(log *slog.Logger) *slog.Logger {
	return slog.New(levelFilter{h: log.Handler(), min: slog.LevelWarn})
}

type levelFilter struct {
	h   slog.Handler
	min slog.Level
}

func (l levelFilter) Enabled(ctx context.Context, lv slog.Level) bool {
	return lv >= l.min && l.h.Enabled(ctx, lv)
}
func (l levelFilter) Handle(ctx context.Context, r slog.Record) error { return l.h.Handle(ctx, r) }
func (l levelFilter) WithAttrs(a []slog.Attr) slog.Handler {
	return levelFilter{h: l.h.WithAttrs(a), min: l.min}
}
func (l levelFilter) WithGroup(n string) slog.Handler {
	return levelFilter{h: l.h.WithGroup(n), min: l.min}
}

// ParseQueues mengurai "collect,thumbs" → map antrean→MaxWorkers (nilai default). Kosong = semua default.
func ParseQueues(s string) (map[string]int, error) {
	out := map[string]int{}
	s = strings.TrimSpace(s)
	if s == "" {
		for k, v := range DefaultQueues {
			out[k] = v
		}
		return out, nil
	}
	for _, q := range strings.Split(s, ",") {
		q = strings.TrimSpace(q)
		if q == "" {
			continue
		}
		if q == "gpu" {
			return nil, errors.New("antrean gpu hanya dikonsumsi opini-gpu")
		}
		n, ok := DefaultQueues[q]
		if !ok {
			known := make([]string, 0, len(DefaultQueues))
			for k := range DefaultQueues {
				known = append(known, k)
			}
			slices.Sort(known)
			return nil, fmt.Errorf("antrean tidak dikenal %q (pilihan: %s)", q, strings.Join(known, ","))
		}
		out[q] = n
		if q == QueueCollect {
			// run Riset (collect_riset) bagian dari tugas collect: worker "collect" juga mengonsumsinya.
			out[QueueCollectRiset] = DefaultQueues[QueueCollectRiset]
		}
	}
	return out, nil
}

// NewClientWith membuat klien River dengan worker untuk antrean queues (nil = DefaultQueues).
func NewClientWith(deps *Deps, queues map[string]int) (*river.Client[pgx.Tx], error) {
	if deps == nil || deps.DB == nil {
		return nil, errors.New("deps/DB nil")
	}
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	if deps.HTTP == nil {
		deps.HTTP = netsafe.NewClient(netsafe.Options{})
	}
	if queues == nil {
		queues = DefaultQueues
	}
	// Semua kind terdaftar (sentiment sebagai stub) agar rescuer leader tidak membuang job opini-gpu
	// yang macet (workers_stub.go, P/K-02).
	workers := mainWorkers(deps)
	qc := map[string]river.QueueConfig{}
	for q, n := range queues {
		qc[q] = river.QueueConfig{MaxWorkers: n}
	}
	c, err := river.NewClient(riverpgxv5.New(deps.DB), &river.Config{
		LeaderElectionDisabled: deps.TeamCollector,
		Logger:                 riverLogger(deps.Log),
		Workers:                workers,
		Queues:                 qc,
		JobTimeout:             10 * time.Minute,
		PeriodicJobs:           maintenanceSchedule(deps),
		// Job kolektor bisa lama (yt-dlp); jangan diselamatkan terlalu cepat.
		RescueStuckJobsAfter: 15 * time.Minute,
	})
	if err != nil {
		return nil, fmt.Errorf("klien river: %w", err)
	}
	deps.river = c
	return c, nil
}

// Start menjalankan worker (semua antrean default) sampai ctx selesai. Didaftarkan ke server.WorkerStarter.
func Start(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, log *slog.Logger) error {
	return StartQueues(ctx, cfg, pool, log, nil)
}

// StartQueues seperti Start dengan antrean pilihan (nil = default).
func StartQueues(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, log *slog.Logger, queues map[string]int) error {
	return startQueues(ctx, cfg, pool, log, queues, false)
}

// StartTeamCollector consumes only collection jobs from the primary laptop.
func StartTeamCollector(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, log *slog.Logger) error {
	queues := map[string]int{QueueCollect: DefaultQueues[QueueCollect], QueueCollectRiset: DefaultQueues[QueueCollectRiset]}
	return startQueues(ctx, cfg, pool, log, queues, true)
}
func startQueues(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, log *slog.Logger, queues map[string]int, team bool) error {
	if log == nil {
		log = slog.Default()
	}
	if !team {
		if err := MigrateRiver(ctx, pool, log); err != nil {
			return err
		}
	}
	deps, err := DepsFromConfig(pool, cfg, log)
	if err != nil {
		return err
	}
	deps.TeamCollector = team
	deps.tiktokBrowser = external.NewTikTokBrowser(cfg.DataDir)
	defer deps.tiktokBrowser.Close()
	c, err := NewClientWith(deps, queues)
	if err != nil {
		return err
	}
	// pemilik tunggal GPU (ADR-023): whisper-server di host berbagi lease dengan opini-gpu.
	var own *gpuown.Coordinator
	if _, ok := queues[QueueTranscript]; ok || queues == nil {
		if own, err = NewHostGPUOwner(ctx, pool, deps.Transcriber, log); err != nil {
			return err
		}
	}
	ownDone := make(chan struct{})
	if own != nil {
		go func() { defer close(ownDone); own.Run(ctx) }()
	} else {
		close(ownDone)
	}
	if err := c.Start(ctx); err != nil {
		return fmt.Errorf("start river: %w", err)
	}
	names := make([]string, 0, len(queues))
	for q := range queues {
		names = append(names, q)
	}
	if queues == nil {
		for q := range DefaultQueues {
			names = append(names, q)
		}
	}
	slices.Sort(names)
	log.Info("worker river berjalan", "antrean", strings.Join(names, ","), "collector", strings.Join(collect.Registered(), ","))
	if team {
		host, _ := os.Hostname()
		go RunHeartbeat(ctx, pool, "collect-team:"+host, log)
	} else {
		go deps.sweepLoop(ctx)
		go RunHeartbeat(ctx, pool, "worker", log)
		// M4: penugasan centroid isu untuk post baru ber-embedding (CPU, advisory lock antarproses).
		go (&isu.Loop{Pool: pool, Log: log}).Run(ctx)
	}
	<-ctx.Done()
	sctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := c.Stop(sctx); err != nil {
		log.Warn("stop river tidak bersih", "err", err)
	}
	// lepas lease GPU (hook Release whisper → server dimatikan) agar opini-gpu tidak menunggu TTL.
	<-ownDone
	if own != nil {
		own.Close(sctx)
	}
	// whisper-server (proses anak on-demand) tidak boleh tertinggal memegang VRAM.
	deps.Transcriber.Close()
	return ctx.Err()
}

// DB antarmuka minimal Exec+QueryRow.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// FinishSessionIfDone menandai sesi 'selesai' bila tidak ada run antri/berjalan/ratelimit, lalu
// mengirim notify done. Mengembalikan true bila sesi baru saja ditutup.
func FinishSessionIfDone(ctx context.Context, db DB, sid string) (bool, error) {
	var closed bool
	err := db.QueryRow(ctx, `
WITH upd AS (
  UPDATE search_sessions SET status = 'selesai', finished_at = now()
  WHERE id = $1::uuid AND status = 'berjalan'
    AND NOT EXISTS (SELECT 1 FROM collection_runs
                    WHERE search_session_id = $1::uuid AND status IN ('antri','berjalan','ratelimit'))
  RETURNING 1)
SELECT EXISTS (SELECT 1 FROM upd)`, sid).Scan(&closed)
	if err != nil {
		return false, fmt.Errorf("tutup sesi %s: %w", sid, err)
	}
	if closed {
		if err := NotifyType(ctx, db, sid, "done", ""); err != nil {
			return true, err
		}
	}
	return closed, nil
}

// sweepLoop jaring pengaman: run yang macet 'berjalan'/'antri' > 30 menit ditandai gagal dan sesi ditutup.
func (d *Deps) sweepLoop(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		rows, err := d.DB.Query(ctx, `
UPDATE collection_runs SET status = 'gagal', error_code = 'macet', error_msg = 'run tidak selesai dalam 30 menit',
  finished_at = now()
WHERE search_session_id IS NOT NULL AND status IN ('antri','berjalan','ratelimit')
  AND COALESCE(started_at, (SELECT created_at FROM search_sessions s WHERE s.id = search_session_id)) < now() - interval '30 minutes'
RETURNING search_session_id::text`)
		if err != nil {
			d.Log.Warn("sweep run macet", "err", err)
			continue
		}
		sids := map[string]bool{}
		for rows.Next() {
			var s string
			if rows.Scan(&s) == nil {
				sids[s] = true
			}
		}
		rows.Close()
		for s := range sids {
			if _, err := FinishSessionIfDone(ctx, d.DB, s); err != nil {
				d.Log.Warn("sweep tutup sesi", "sid", s, "err", err)
			}
		}
	}
}

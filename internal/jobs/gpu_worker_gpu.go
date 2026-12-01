//go:build gpu

package jobs

// Worker antrean `gpu` untuk opini-gpu (linux/amd64, -tags gpu,ORT). opini.exe tidak pernah
// menautkan file ini, jadi tidak pernah mengonsumsi antrean gpu.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/nlp"
)

func init() { GPUStarter = startGPU }

type sentimentWorker struct {
	river.WorkerDefaults[SentimentArgs]
	p   *SentimentProcessor
	log *slog.Logger
}

func (w *sentimentWorker) Timeout(*river.Job[SentimentArgs]) time.Duration { return sentimentTimeout }

// jobSnoozes membaca jumlah snooze job dari metadata River (`snoozes`).
func jobSnoozes(meta []byte) int {
	var m struct {
		Snoozes int `json:"snoozes"`
	}
	_ = json.Unmarshal(meta, &m)
	return m.Snoozes
}

func (w *sentimentWorker) Work(ctx context.Context, job *river.Job[SentimentArgs]) error {
	if SentimentExpired(job.CreatedAt, time.Now()) {
		// backlog lama (opini-gpu sempat mati): selesaikan tanpa klasifikasi (F/P-3).
		w.log.Info("job sentimen kedaluwarsa, dilewati", "job", job.ID, "sid", job.Args.SessionID,
			"post", len(job.Args.PostPKs), "umur", time.Since(job.CreatedAt).Round(time.Second))
		return nil
	}
	res, err := w.p.Process(ctx, job.Args)
	if err != nil {
		if d, ok := SentimentSnooze(err, jobSnoozes(job.Metadata)); ok {
			w.log.Warn("sentimen ditunda", "job", job.ID, "err", err)
			return river.JobSnooze(d)
		}
		return fmt.Errorf("job sentiment %d: %w", job.ID, err)
	}
	w.log.Info("sentimen dilabeli", "job", job.ID, "sid", job.Args.SessionID, "post", len(job.Args.PostPKs),
		"berlabel", res.Labeled, "dilewati", res.Skipped, "pos", res.Counts["pos"], "neu", res.Counts["neu"],
		"neg", res.Counts["neg"], "ms", res.Duration.Milliseconds(),
		"antre_ms", time.Since(job.CreatedAt).Milliseconds())
	return nil
}

type nerWorker struct {
	river.WorkerDefaults[NERArgs]
	p   *NERProcessor
	log *slog.Logger
}

func (w *nerWorker) Timeout(*river.Job[NERArgs]) time.Duration { return nerTimeout }

func (w *nerWorker) Work(ctx context.Context, job *river.Job[NERArgs]) error {
	if NERExpired(job.CreatedAt, time.Now()) {
		w.log.Info("job NER kedaluwarsa, dilewati", "job", job.ID, "sid", job.Args.SessionID,
			"post", len(job.Args.PostPKs), "umur", time.Since(job.CreatedAt).Round(time.Second))
		return nil
	}
	res, err := w.p.Process(ctx, job.Args)
	if err != nil {
		if d, ok := SentimentSnooze(err, jobSnoozes(job.Metadata)); ok {
			w.log.Warn("NER ditunda", "job", job.ID, "err", err)
			return river.JobSnooze(d)
		}
		return fmt.Errorf("job ner %d: %w", job.ID, err)
	}
	w.log.Info("NER selesai", "job", job.ID, "sid", job.Args.SessionID, "post", res.Posts,
		"entitas", res.Entities, "dilewati", res.Skipped, "per_tipe", res.ByType, "ms", res.Duration.Milliseconds(),
		"antre_ms", time.Since(job.CreatedAt).Milliseconds())
	return nil
}

func envInt(k string, def int) int {
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv(k))); err == nil && v > 0 {
		return v
	}
	return def
}

// nvidiaFreeMB membaca VRAM bebas GPU 0 lewat nvidia-smi (di-mount runtime NVIDIA, kapabilitas utility).
func nvidiaFreeMB(ctx context.Context) (int, error) {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "nvidia-smi", "--query-gpu=memory.free", "--format=csv,noheader,nounits", "-i", "0").Output()
	if err != nil {
		return 0, fmt.Errorf("nvidia-smi: %w", err)
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	n, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		return 0, fmt.Errorf("parse nvidia-smi %q: %w", line, err)
	}
	return n, nil
}

// unloadOllama meminta Ollama melepas semua model dari VRAM (keep_alive:0). Galat diabaikan
// (Ollama tidak terpasang/tidak berjalan).
func unloadOllama(ctx context.Context, base string, log *slog.Logger) {
	if base == "" {
		return
	}
	hc := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/api/ps", nil)
	if err != nil {
		return
	}
	resp, err := hc.Do(req)
	if err != nil {
		log.Info("Ollama tidak terjangkau, unload dilewati", "err", err)
		return
	}
	var ps struct {
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	err = json.NewDecoder(resp.Body).Decode(&ps)
	resp.Body.Close()
	if err != nil {
		log.Warn("Ollama /api/ps tidak valid", "err", err)
		return
	}
	for _, m := range ps.Models {
		name := firstNonEmpty(m.Model, m.Name)
		body, _ := json.Marshal(map[string]any{"model": name, "keep_alive": 0})
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/generate", bytes.NewReader(body))
		if err != nil {
			continue
		}
		r.Header.Set("Content-Type", "application/json")
		if resp, err := hc.Do(r); err == nil {
			resp.Body.Close()
			log.Info("model Ollama di-unload sebelum sesi ORT", "model", name)
		} else {
			log.Warn("unload Ollama gagal", "model", name, "err", err)
		}
	}
}

// startGPU menjalankan worker antrean gpu (MaxWorkers 1) sampai ctx selesai.
func startGPU(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, log *slog.Logger) error {
	if log == nil {
		log = slog.Default()
	}
	if err := MigrateRiver(ctx, pool, log); err != nil {
		return err
	}
	modelsDir := firstNonEmpty(os.Getenv("OPINI_MODELS_DIR"), cfg.ModelsDir)
	model := firstNonEmpty(os.Getenv("OPINI_SENTIMENT_MODEL"), filepath.Join(modelsDir, "onnx", "indonesian-roberta-sentiment"))
	dev, err := nlp.ParseDevice(firstNonEmpty(os.Getenv("OPINI_GPU_DEVICE"), "cuda"))
	if err != nil {
		return err
	}
	ortLib := os.Getenv("OPINI_ORT_LIB")
	p := &SentimentProcessor{
		DB:  pool,
		Log: log,
		NewClassifier: func(context.Context) (nlp.Classifier, error) {
			// ctx worker (bukan ctx job): sesi hidup sepanjang proses.
			return nlp.New(ctx, nlp.Options{ModelPath: model, Device: dev, OrtLibPath: ortLib, MaxTokens: SentimentMaxTokens})
		},
		BeforeSession: func(c context.Context) { unloadOllama(c, cfg.OllamaURL, log) },
		NeedSessionMB: envInt("OPINI_GPU_NEED_SESSION_MB", 1500),
		NeedBatchMB:   envInt("OPINI_GPU_NEED_BATCH_MB", 300),
	}
	if dev == nlp.DeviceCUDA {
		p.FreeVRAM = nvidiaFreeMB
	}
	defer func() {
		if err := p.Close(); err != nil {
			log.Warn("tutup sesi ORT", "err", err)
		}
	}()

	// NER (M3): pipeline kedua di sesi ORT bersama. Model belum diekspor → worker ner tidak aktif
	// (nerUnavailableWorker: job ditunda, yang kedaluwarsa diselesaikan) dan sentimen tetap berjalan.
	var ner river.Worker[NERArgs]
	nerModel := firstNonEmpty(os.Getenv("OPINI_NER_MODEL"), filepath.Join(modelsDir, "onnx", "indonesian-ner"))
	var np *NERProcessor
	if _, err := os.Stat(filepath.Join(nerModel, "model.onnx")); err != nil {
		log.Warn("model NER tidak ditemukan, job ner ditunda sampai model tersedia", "model", nerModel, "err", err)
	} else {
		np = &NERProcessor{
			DB:  pool,
			Log: log,
			NewTagger: func(context.Context) (nlp.TokenTagger, error) {
				return nlp.NewTokenTagger(ctx, nlp.Options{ModelPath: nerModel, Device: dev, OrtLibPath: ortLib})
			},
			BeforeSession: func(c context.Context) { unloadOllama(c, cfg.OllamaURL, log) },
			NeedSessionMB: envInt("OPINI_GPU_NEED_NER_MB", 1200),
			NeedBatchMB:   envInt("OPINI_GPU_NEED_NER_BATCH_MB", 600),
		}
		if dev == nlp.DeviceCUDA {
			np.FreeVRAM = nvidiaFreeMB
		}
		ner = &nerWorker{p: np, log: log}
		defer func() {
			if err := np.Close(); err != nil {
				log.Warn("tutup pipeline NER", "err", err)
			}
		}()
	}

	if os.Getenv("OPINI_GPU_WARM") != "0" {
		if err := p.Warm(ctx); err != nil {
			// tidak fatal: sesi dicoba lagi saat job pertama (VRAM bisa saja sedang dipakai)
			log.Warn("pemanasan sesi ORT gagal, dicoba saat job pertama", "err", err)
		}
		if np != nil {
			if err := np.Warm(ctx); err != nil {
				log.Warn("pemanasan pipeline NER gagal, dicoba saat job pertama", "err", err)
			}
		}
	}

	// Semua kind terdaftar (collect/thumbs/enrich/linkresolve sebagai stub) agar rescuer leader tidak
	// membuang job opini.exe yang macet (workers_stub.go, P/K-02).
	workers := gpuWorkers(&sentimentWorker{p: p, log: log}, ner, log)
	c, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Logger:     riverLogger(log),
		Workers:    workers,
		Queues:     map[string]river.QueueConfig{QueueGPU: {MaxWorkers: 1}},
		JobTimeout: sentimentTimeout,
		// sama dengan opini.exe: siapa pun leader-nya, job macet diselamatkan pada horizon yang sama.
		RescueStuckJobsAfter: 15 * time.Minute,
		FetchCooldown:        50 * time.Millisecond,
		FetchPollInterval:    500 * time.Millisecond,
	})
	if err != nil {
		return fmt.Errorf("klien river gpu: %w", err)
	}
	if err := c.Start(ctx); err != nil {
		return fmt.Errorf("start river gpu: %w", err)
	}
	log.Info("worker gpu berjalan", "antrean", QueueGPU, "model", model, "ner", ner != nil, "device", dev)
	go RunHeartbeat(ctx, pool, "gpu", log)
	<-ctx.Done()
	sctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := c.Stop(sctx); err != nil {
		log.Warn("stop river gpu tidak bersih", "err", err)
	}
	return ctx.Err()
}

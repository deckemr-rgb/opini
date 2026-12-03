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
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/gpuown"
	"github.com/opini-riset/opini/internal/llm"
	"github.com/opini-riset/opini/internal/nlp"
)

func init() { GPUStarter = startGPU }

type sentimentWorker struct {
	river.WorkerDefaults[SentimentArgs]
	p   *SentimentProcessor
	log *slog.Logger
}

func (w *sentimentWorker) Timeout(*river.Job[SentimentArgs]) time.Duration { return sentimentTimeout }

func (w *sentimentWorker) Work(ctx context.Context, job *river.Job[SentimentArgs]) error {
	if SentimentExpired(job.CreatedAt, time.Now()) {
		// backlog lama (opini-gpu sempat mati): selesaikan tanpa klasifikasi (F/P-3).
		w.log.Info("job sentimen kedaluwarsa, dilewati", "job", job.ID, "sid", job.Args.SessionID,
			"post", len(job.Args.PostPKs), "umur", time.Since(job.CreatedAt).Round(time.Second))
		return nil
	}
	res, err := w.p.ProcessPriority(ctx, job.Args, job.Priority)
	if err != nil {
		if d, ok := SentimentSnooze(err, jobSnoozes(job.Metadata)); ok {
			w.log.Warn("sentimen ditunda", "job", job.ID, "err", err)
			return river.JobSnooze(d)
		}
		return fmt.Errorf("job sentiment %d: %w", job.ID, err)
	}
	w.log.Info("sentimen dilabeli", "job", job.ID, "sid", job.Args.SessionID, "post", len(job.Args.PostPKs),
		"berlabel", res.Labeled, "dilewati", res.Skipped, "pos", res.Counts["pos"], "neu", res.Counts["neu"],
		"neg", res.Counts["neg"], "emosi", res.Emotions, "ms", res.Duration.Milliseconds(),
		"antre_ms", time.Since(job.CreatedAt).Milliseconds())
	return nil
}

type embedWorker struct {
	river.WorkerDefaults[EmbedArgs]
	p   *EmbedProcessor
	log *slog.Logger
}

func (w *embedWorker) Timeout(*river.Job[EmbedArgs]) time.Duration { return embedTimeout }

func (w *embedWorker) Work(ctx context.Context, job *river.Job[EmbedArgs]) error {
	res, err := w.p.ProcessPriority(ctx, job.Args, job.Priority)
	if err != nil {
		if d, ok := SentimentSnooze(err, jobSnoozes(job.Metadata)); ok {
			w.log.Warn("embedding ditunda", "job", job.ID, "err", err)
			return river.JobSnooze(d)
		}
		return fmt.Errorf("job embed %d: %w", job.ID, err)
	}
	w.log.Info("embedding dibuat", "job", job.ID, "sid", job.Args.SessionID, "post", len(job.Args.PostPKs),
		"embedded", res.Embedded, "dilewati", res.Skipped, "ms", res.Duration.Milliseconds(),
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
	res, err := w.p.ProcessPriority(ctx, job.Args, job.Priority)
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

// nvidiaFreeMB mengecek ruang fisik dan anggaran proses untuk tiap pipeline,
// termasuk saat lease encoder dipakai kembali tanpa probe koordinator.
func nvidiaFreeMB(ctx context.Context) (int, error) {
	v, err := gpuown.NvidiaSMI(ctx)
	if err != nil {
		return 0, err
	}
	// checkVRAM mengurangi cadangan fisik dari nilai ini sebelum membandingkan need.
	return min(v.FreeMB, gpuown.BudgetFromEnv()-v.UsedMB+VRAMReserveMB), nil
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
	// Model multihead hasil fine-tune (sentimen + emosi) dipakai bila foldernya ada; selain itu baseline.
	choice := ChooseSentimentModel(modelsDir, os.Getenv("OPINI_MULTIHEAD_MODEL"), os.Getenv("OPINI_SENTIMENT_MODEL"), log)
	model := choice.Path
	dev, err := nlp.ParseDevice(firstNonEmpty(os.Getenv("OPINI_GPU_DEVICE"), "cuda"))
	if err != nil {
		return err
	}
	ortLib := os.Getenv("OPINI_ORT_LIB")
	embedModel := firstNonEmpty(os.Getenv("OPINI_EMBED_MODEL"), filepath.Join(modelsDir, "onnx", "multilingual-e5-small"))
	// satu sesi ORT per proses (hugot): sentimen, embedding & NER bergantian memegang slot GPU. Pipeline
	// ketiganya hidup bersama di sesi bersama (Coexist, uji terima M3: pergantian model membuat sentimen
	// live p95 24,6 s); pipeline lain baru ditutup bila VRAM kurang. OPINI_GPU_ORT_SWAP=1 = perilaku lama
	// (pipeline pemilik lama selalu ditutup). Mode swap hanya memanaskan sentimen saat start.
	slot := &ORTSlot{Log: log, Coexist: os.Getenv("OPINI_GPU_ORT_SWAP") != "1",
		EvictOrder: []string{EmbedTask, NERTask, SentimentTask},
		SessionActive: func(ctx context.Context) (bool, error) {
			var active bool
			err := pool.QueryRow(ctx, gpuown.SessionActiveSQL).Scan(&active)
			return active, err
		}}
	p := &SentimentProcessor{
		Slot: slot,
		DB:   pool,
		Log:  log,
		NewClassifier: func(context.Context) (nlp.Classifier, error) {
			// ctx worker (bukan ctx job): sesi hidup sepanjang proses.
			if choice.Multihead != nil {
				return nlp.NewMultihead(ctx, nlp.Options{Device: dev, OrtLibPath: ortLib, MaxTokens: SentimentMaxTokens}, choice.Multihead)
			}
			return nlp.New(ctx, nlp.Options{ModelPath: model, Device: dev, OrtLibPath: ortLib, MaxTokens: SentimentMaxTokens})
		},
		ModelID:       choice.ModelID,
		ModelVersion:  choice.ModelVersion,
		BeforeSession: func(c context.Context) { unloadOllama(c, cfg.OllamaURL, log) },
		NeedSessionMB: envInt("OPINI_GPU_NEED_SESSION_MB", 1500),
		NeedBatchMB:   envInt("OPINI_GPU_NEED_BATCH_MB", 300),
	}
	ep := &EmbedProcessor{
		DB:   pool,
		Log:  log,
		Slot: slot,
		NewEmbedder: func(context.Context) (nlp.Embedder, error) {
			return nlp.NewEmbedder(ctx, nlp.Options{ModelPath: embedModel, Device: dev, OrtLibPath: ortLib, MaxTokens: nlp.E5MaxTokens})
		},
		BeforeSession: func(c context.Context) { unloadOllama(c, cfg.OllamaURL, log) },
		NeedSessionMB: envInt("OPINI_GPU_EMBED_NEED_SESSION_MB", 1300),
		NeedBatchMB:   envInt("OPINI_GPU_EMBED_NEED_BATCH_MB", 300),
		SubBatch:      envInt("OPINI_GPU_EMBED_SUB_BATCH", EmbedSubBatch),
	}
	// NER (M3): pipeline di sesi ORT bersama, bergantian dengan sentimen/embedding lewat slot. Model belum
	// diekspor → worker ner tidak aktif (nerUnavailableWorker: job ditunda, yang kedaluwarsa diselesaikan)
	// dan sentimen tetap berjalan.
	var ner river.Worker[NERArgs]
	nerModel := firstNonEmpty(os.Getenv("OPINI_NER_MODEL"), filepath.Join(modelsDir, "onnx", "indonesian-ner"))
	var np *NERProcessor
	encoders := []GPUEncoder{ep}
	if _, err := os.Stat(filepath.Join(nerModel, "model.onnx")); err != nil {
		log.Warn("model NER tidak ditemukan, job ner ditunda sampai model tersedia", "model", nerModel, "err", err)
	} else {
		np = &NERProcessor{
			DB:   pool,
			Log:  log,
			Slot: slot,
			NewTagger: func(context.Context) (nlp.TokenTagger, error) {
				return nlp.NewTokenTagger(ctx, nlp.Options{ModelPath: nerModel, Device: dev, OrtLibPath: ortLib})
			},
			BeforeSession: func(c context.Context) { unloadOllama(c, cfg.OllamaURL, log) },
			NeedSessionMB: envInt("OPINI_GPU_NEED_NER_MB", 1200),
			NeedBatchMB:   envInt("OPINI_GPU_NEED_NER_BATCH_MB", 600),
		}
		ner = &nerWorker{p: np, log: log}
		encoders = append(encoders, np)
	}
	var probe gpuown.Probe
	if dev == nlp.DeviceCUDA {
		p.FreeVRAM = nvidiaFreeMB
		ep.FreeVRAM = nvidiaFreeMB
		if np != nil {
			np.FreeVRAM = nvidiaFreeMB
		}
		probe = gpuown.NvidiaSMI
	}
	// pemilik tunggal GPU (§2.3): lease di Postgres bersama opini.exe (whisper) dan job LLM. Semua
	// processor encoder (sentimen, embedding, NER) memegang GPU lewat koordinator yang sama; hook Release
	// encoder menutup sesi ORT mereka semua.
	own, err := NewGPUOwner(ctx, GPUOwnerOptions{Pool: pool, Log: log, OllamaURL: cfg.OllamaURL, Probe: probe,
		Sentiment: p, Encoders: encoders})
	if err != nil {
		return err
	}
	ownDone := make(chan struct{})
	if own != nil {
		go func() { defer close(ownDone); own.Run(ctx) }()
	} else {
		close(ownDone)
	}
	defer func() {
		if err := p.Close(); err != nil {
			log.Warn("tutup sesi ORT", "err", err)
		}
		if err := ep.Close(); err != nil {
			log.Warn("tutup sesi ORT embedding", "err", err)
		}
		if np != nil {
			if err := np.Close(); err != nil {
				log.Warn("tutup pipeline NER", "err", err)
			}
		}
	}()

	if os.Getenv("OPINI_GPU_WARM") != "0" {
		if err := p.Warm(ctx); err != nil {
			// tidak fatal: sesi dicoba lagi saat job pertama (VRAM bisa saja sedang dipakai)
			log.Warn("pemanasan sesi ORT gagal, dicoba saat job pertama", "err", err)
		}
		// Coexist: NER dan e5 ikut dipanaskan agar pemuatan dingin tidak terjadi di tengah sesi live.
		if slot.Coexist {
			if np != nil {
				if err := np.Warm(ctx); err != nil {
					log.Warn("pemanasan pipeline NER gagal, dicoba saat job pertama", "err", err)
				}
			}
			if err := ep.Warm(ctx); err != nil {
				log.Warn("pemanasan sesi e5 gagal, dicoba saat job pertama", "err", err)
			}
		}
	}

	// Semua kind terdaftar (collect/thumbs/enrich/linkresolve sebagai stub) agar rescuer leader tidak
	// membuang job opini.exe yang macet (workers_stub.go, P/K-02).
	brief := &briefWorker{pool: pool, owner: own, slot: slot, log: log,
		opts:     nlp.Options{ModelPath: filepath.Join(modelsDir, "onnx", "mdeberta-xnli"), Device: dev, OrtLibPath: ortLib},
		endpoint: cfg.OllamaURL, model: cfg.LLMModel}
	opinion := &opinionWorker{db: pool, client: llm.New(cfg.OllamaURL, 100*time.Second), probe: probe}
	if own != nil {
		opinion.gate = own
	}
	workers := gpuWorkers(&sentimentWorker{p: p, log: log}, &embedWorker{p: ep, log: log}, ner, log, brief, opinion)
	c, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		LeaderElectionDisabled: true, // Periodic maintenance belongs to the primary general worker.
		Logger:                 riverLogger(log),
		Workers:                workers,
		Queues:                 map[string]river.QueueConfig{QueueGPU: {MaxWorkers: 1}},
		JobTimeout:             sentimentTimeout,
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
	log.Info("worker gpu berjalan", "antrean", QueueGPU, "model", model, "embed_model", embedModel, "ner", ner != nil, "device", dev)
	go RunHeartbeat(ctx, pool, "gpu", log)
	<-ctx.Done()
	sctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := c.Stop(sctx); err != nil {
		log.Warn("stop river gpu tidak bersih", "err", err)
	}
	// job GPU sudah berhenti: lepas lease (hook Release → sesi ORT ditutup) sebelum proses keluar,
	// agar whisper/LLM tidak menunggu lease kedaluwarsa.
	<-ownDone
	if own != nil {
		own.Close(sctx)
	}
	return ctx.Err()
}

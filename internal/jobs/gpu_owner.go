package jobs

// Perakitan koordinator pemilik tunggal GPU untuk opini-gpu (PROMPT §2.3, ADR-M3-pemilik-gpu).
// Tanpa build tag agar diuji di Windows dengan GPU tiruan; dipanggil startGPU (gpu_worker_gpu.go).

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/gpuown"
	"github.com/opini-riset/opini/internal/llm"
)

// GPUOwnerOptions masukan NewGPUOwner.
type GPUOwnerOptions struct {
	Pool      *pgxpool.Pool
	Log       *slog.Logger
	OllamaURL string
	// Probe pembaca VRAM (gpuown.NvidiaSMI untuk device CUDA; nil = tanpa cek).
	Probe gpuown.Probe
	// Sentiment processor encoder; hook Release encoder menutup sesi ORT-nya.
	Sentiment *SentimentProcessor
	// Encoders processor encoder ORT lain di proses yang sama (embedding, NER). Koordinator dipasang
	// ke masing-masing (SetGPU) dan hook Release encoder ikut menutup sesi mereka.
	Encoders []GPUEncoder
	// Role awalan InstanceID (bawaan "opini-gpu").
	Role string
}

// GPUEncoder processor encoder ORT selain sentimen yang memegang GPU lewat koordinator.
type GPUEncoder interface {
	Close() error
	SetGPU(GPUGate)
}

// NewGPUOwner merakit koordinator opini-gpu dan memasangnya ke SentimentProcessor:
//   - Prepare encoder: unload semua model Ollama (keep_alive:0) sebelum VRAM diukur.
//   - Release encoder: tutup sesi ORT semua processor encoder (VRAM kembali sebelum LLM/whisper mengambil alih).
//   - Release llm: unload Ollama (job LLM M5 memakai Acquire(KindLLM)).
//
// Mengembalikan nil (tanpa galat) bila tabel lease belum dimigrasi: opini-gpu tetap berjalan dengan
// cek VRAM per batch seperti sebelumnya, dengan WARN.
func NewGPUOwner(ctx context.Context, o GPUOwnerOptions) (*gpuown.Coordinator, error) {
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	ok, err := gpuown.Ready(ctx, o.Pool)
	if err != nil {
		return nil, err
	}
	if !ok {
		log.Warn("tabel gpu_lease belum ada (jalankan `opini migrate` di host); koordinator pemilik GPU nonaktif")
		return nil, nil
	}
	role := o.Role
	if role == "" {
		role = "opini-gpu"
	}
	unload := gpuown.OllamaUnloader(llm.New(o.OllamaURL, 10*time.Second), log)
	c := &gpuown.Coordinator{
		DB:       o.Pool,
		Instance: gpuown.InstanceID(role),
		Log:      log,
		Probe:    o.Probe,
		BudgetMB: gpuown.BudgetFromEnv(),
		Prepare:  map[gpuown.Kind]gpuown.Hook{gpuown.KindEncoder: unload},
		Release:  map[gpuown.Kind]gpuown.Hook{gpuown.KindLLM: unload},
	}
	var closers []func() error
	if p := o.Sentiment; p != nil {
		closers = append(closers, p.Close)
		p.GPU = c
	}
	for _, e := range o.Encoders {
		if e == nil {
			continue
		}
		closers = append(closers, e.Close)
		e.SetGPU(c)
	}
	if len(closers) > 0 {
		c.Release[gpuown.KindEncoder] = func(context.Context) error {
			var errs []error
			for _, f := range closers {
				errs = append(errs, f())
			}
			return errors.Join(errs...)
		}
	}
	return c, nil
}

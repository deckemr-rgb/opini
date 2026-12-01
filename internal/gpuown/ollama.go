package gpuown

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/opini-riset/opini/internal/llm"
)

// ollamaUnloadWait batas menunggu /api/ps kosong setelah keep_alive:0.
var ollamaUnloadWait = 10 * time.Second

// OllamaUnloader mengembalikan hook yang melepas SEMUA model Ollama dari VRAM (keep_alive:0, setara
// `ollama stop`) lalu menunggu sampai /api/ps kosong. Ollama yang tidak terjangkau dianggap tidak
// memegang VRAM (tidak terpasang/mati) → nil. Model yang masih termuat setelah batas tunggu → galat
// (pengambilalihan GPU ditunda oleh pemanggil).
func OllamaUnloader(c *llm.Client, log *slog.Logger) func(ctx context.Context) error {
	if log == nil {
		log = slog.Default()
	}
	return func(ctx context.Context) error {
		if c == nil || c.BaseURL == "" {
			return nil
		}
		models, err := c.Ps(ctx)
		if err != nil {
			log.Info("Ollama tidak terjangkau, unload dilewati", "err", err)
			return nil
		}
		if len(models) == 0 {
			return nil
		}
		for _, m := range models {
			name := m.Model
			if name == "" {
				name = m.Name
			}
			if err := c.Unload(ctx, name); err != nil {
				log.Warn("unload Ollama gagal", "model", name, "err", err)
				continue
			}
			log.Info("model Ollama di-unload (keep_alive:0)", "model", name, "vram_mb", m.SizeVRAM>>20)
		}
		deadline := time.Now().Add(ollamaUnloadWait)
		for {
			left, err := c.Ps(ctx)
			if err == nil && len(left) == 0 {
				return nil
			}
			if time.Now().After(deadline) {
				if err != nil {
					return fmt.Errorf("cek Ollama setelah unload: %w", err)
				}
				return fmt.Errorf("model Ollama masih termuat setelah unload: %s", left[0].Name)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(200 * time.Millisecond):
			}
		}
	}
}

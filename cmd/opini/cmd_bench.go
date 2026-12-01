package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/opini-riset/opini/internal/bench"
	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/llm"
	"github.com/opini-riset/opini/internal/nlp"
)

func init() {
	cli.Register(&cli.Command{
		Name:  "bench encoder",
		Usage: "ukur throughput encoder ONNX (build gpu): --device cpu|cuda --n 2000 --batch 64",
		Run:   runBenchEncoder,
	})
	cli.Register(&cli.Command{
		Name:  "bench llm",
		Usage: "ukur LLM Ollama (klasifikasi JSON schema): --model <tag> --prompts 20 --warmup 2 --posts 8 --num-ctx 4096",
		Run:   runBenchLLM,
	})
}

// defaultModelDir: di container opini-gpu model di-mount ke /models; di Windows pakai OPINI_DATA.
func defaultModelDir() string {
	if v := os.Getenv("OPINI_MODELS_DIR"); v != "" {
		return filepath.Join(v, "onnx", "indonesian-roberta-sentiment")
	}
	if fi, err := os.Stat("/models"); err == nil && fi.IsDir() {
		return "/models/onnx/indonesian-roberta-sentiment"
	}
	return `E:\opini-data\models\onnx\indonesian-roberta-sentiment`
}

func runBenchEncoder(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bench encoder", flag.ContinueOnError)
	device := fs.String("device", "cpu", "cpu|cuda")
	n := fs.Int("n", 2000, "jumlah post")
	batch := fs.Int("batch", 64, "ukuran batch")
	warmup := fs.Int("warmup", 3, "batch pemanasan (tidak diukur)")
	model := fs.String("model", defaultModelDir(), "folder model ONNX (model.onnx + tokenizer.json)")
	ortLib := fs.String("ort-lib", os.Getenv("OPINI_ORT_LIB"), "path libonnxruntime.so (kosong = /usr/lib)")
	verbose := fs.Bool("ort-verbose", false, "log ORT VERBOSE (bukti penempatan node ke CUDAExecutionProvider)")
	threads := fs.Int("threads", 0, "intra-op threads ORT (0 = default)")
	asJSON := fs.Bool("json", false, "keluaran JSON satu baris")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("bench encoder: %w", err)
	}
	dev, err := nlp.ParseDevice(*device)
	if err != nil {
		return err
	}
	p := bench.EncoderParams{N: *n, Batch: *batch, Warmup: *warmup, Seed: 42}
	if err := p.Validate(); err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	t0 := time.Now()
	clf, err := nlp.New(ctx, nlp.Options{ModelPath: *model, Device: dev, OrtLibPath: *ortLib, OrtVerbose: *verbose, IntraThread: *threads})
	if err != nil {
		if errors.Is(err, nlp.ErrButuhBuildGPU) {
			return fmt.Errorf("bench encoder: %w — jalankan lewat image opini-gpu (lihat docs/BENCH.md)", err)
		}
		return fmt.Errorf("bench encoder: %w", err)
	}
	defer func() {
		if cerr := clf.Close(); cerr != nil {
			log.Warn("tutup classifier", "err", cerr)
		}
	}()
	log.Info("sesi ORT siap", "device", dev, "model", *model, "muat_detik", time.Since(t0).Seconds())

	counts := map[string]int{}
	res, err := bench.RunEncoder(bench.ClassifierFunc(func(texts []string) (int, error) {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		labels, err := clf.ClassifyBatch(texts)
		for _, l := range labels {
			counts[l.Label]++
		}
		return len(labels), err
	}), p)
	if err != nil {
		return fmt.Errorf("bench encoder: %w", err)
	}
	res.Device = string(dev)
	res.LabelCounts = counts
	return printBench(os.Stdout, res, *asJSON)
}

func printBench(w io.Writer, r bench.EncoderResult, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(r)
	}
	_, err := fmt.Fprintf(w, "BENCH encoder device=%s n=%d batch=%d detik=%.2f post/detik=%.1f p50_batch=%.1fms p95_batch=%.1fms rata2_karakter=%.0f label=%v\n",
		r.Device, r.N, r.Batch, r.Seconds, r.PostsPerSec, r.P50BatchMS, r.P95BatchMS, r.AvgChars, r.LabelCounts)
	return err
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func runBenchLLM(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bench llm", flag.ContinueOnError)
	model := fs.String("model", envOr("OPINI_LLM_MODEL", config.DefaultLLMModel), "tag model Ollama")
	url := fs.String("url", envOr("OPINI_OLLAMA_URL", config.DefaultOllamaURL), "URL server Ollama")
	prompts := fs.Int("prompts", 20, "jumlah prompt terukur")
	warmup := fs.Int("warmup", 2, "prompt pemanasan (yang pertama memuat model dari keadaan dilepas)")
	posts := fs.Int("posts", 8, "post per prompt (5–10)")
	numCtx := fs.Int("num-ctx", 4096, "options.num_ctx")
	numPredict := fs.Int("num-predict", 1024, "options.num_predict (batas token keluaran)")
	timeout := fs.Duration("timeout", 10*time.Minute, "batas waktu per prompt")
	smi := fs.String("nvidia-smi", "nvidia-smi", "path nvidia-smi (kosong = tanpa sampling VRAM)")
	sampleMS := fs.Int("sample-ms", 500, "interval sampling nvidia-smi (ms)")
	keep := fs.Bool("keep-loaded", false, "jangan lepas model dari VRAM setelah selesai")
	seed := fs.Uint64("seed", 42, "seed urutan post")
	asJSON := fs.Bool("json", false, "keluaran JSON satu baris")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("bench llm: %w", err)
	}
	p := bench.LLMParams{Model: *model, Prompts: *prompts, Warmup: *warmup, PostsPerPrompt: *posts,
		NumCtx: *numCtx, NumPredict: *numPredict, Seed: *seed}
	if err := p.Validate(); err != nil {
		return err
	}
	if p.Warmup < 1 {
		return fmt.Errorf("bench llm: --warmup minimal 1 (prompt pertama mengukur waktu muat)")
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	c := llm.New(*url, *timeout)

	// Lepas model yang sedang dimuat agar prompt pertama mengukur waktu muat dingin.
	running, err := c.Ps(ctx)
	if err != nil {
		return fmt.Errorf("bench llm: Ollama tidak terjangkau di %s: %w", *url, err)
	}
	for _, m := range running {
		if err := c.Unload(ctx, m.Model); err != nil {
			log.Warn("lepas model", "model", m.Model, "err", err)
		}
	}
	if len(running) > 0 {
		time.Sleep(3 * time.Second) // beri waktu runner keluar dan VRAM dibebaskan
	}
	base := 0
	var sampler *bench.Sampler
	if *smi != "" {
		if g, err := gpuOnce(ctx, *smi); err != nil {
			log.Warn("nvidia-smi gagal, VRAM tidak diukur", "err", err)
		} else {
			base = g.MemUsedMiB
			s, err := bench.StartSampler(ctx, *smi, time.Duration(*sampleMS)*time.Millisecond)
			if err != nil {
				log.Warn("sampler nvidia-smi gagal", "err", err)
			} else {
				sampler = s
			}
		}
	}
	ramBefore, _ := bench.AvailRAMMiB()
	log.Info("bench llm mulai", "model", p.Model, "prompts", p.Prompts, "warmup", p.Warmup, "posts", p.PostsPerPrompt, "vram_base_mib", base)

	res, runErr := bench.RunLLM(ctx, c, p)
	if runErr == nil {
		if running, err := c.Ps(ctx); err == nil {
			for _, m := range running {
				if m.Model == p.Model || m.Name == p.Model {
					res.GPUPercent = m.GPUPercent()
					res.ModelSizeMiB = float64(m.Size) / (1 << 20)
					res.ModelVRAMMiB = float64(m.SizeVRAM) / (1 << 20)
				}
			}
		} else {
			log.Warn("ollama ps", "err", err)
		}
	}
	if sampler != nil {
		sampler.Stop()
		pk, n, ramMin := sampler.Peak()
		res.VRAMBaseMiB, res.VRAMPeakMiB, res.VRAMSamples = base, pk.MemUsedMiB, n
		res.GPUTempMaxC, res.GPUPowerMaxW, res.GPUClockMaxMHz = pk.TempC, pk.PowerW, pk.ClockMHz
		res.AvailRAMMinM = ramMin
	}
	res.AvailRAMBeforeM = ramBefore
	if !*keep {
		uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		if err := c.Unload(uctx, p.Model); err != nil {
			log.Warn("lepas model setelah bench", "err", err)
		}
		cancel()
	}
	if runErr != nil {
		return runErr
	}
	return printBenchLLM(os.Stdout, res, *asJSON)
}

// gpuOnce mengambil satu sampel nvidia-smi (VRAM dasar sebelum model dimuat).
func gpuOnce(ctx context.Context, bin string) (bench.GPUSample, error) {
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, bin, "--query-gpu=memory.used,temperature.gpu,clocks.sm,power.draw",
		"--format=csv,noheader,nounits").Output()
	if err != nil {
		return bench.GPUSample{}, fmt.Errorf("nvidia-smi: %w", err)
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return bench.ParseGPUSample(line)
}

func printBenchLLM(w io.Writer, r bench.LLMResult, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(r)
	}
	_, err := fmt.Fprintf(w, "BENCH llm model=%s prompts=%d post/prompt=%d num_ctx=%d muat_dingin=%.1fs prompt_pertama=%.1fs\n"+
		"  eval=%.1f tok/s prompt=%.1f tok/s rata2_token_keluar=%.0f rata2_token_prompt=%.0f p50=%.0fms p95=%.0fms\n"+
		"  klasifikasi/jam=%.0f (mentah %.0f) json_valid=%.1f%% skema_valid=%.1f%% terpotong=%d bocor_penalaran=%d sentimen=%v opini_publik=%d\n"+
		"  gpu=%s%% model=%.0fMiB di_vram=%.0fMiB vram_dasar=%dMiB vram_puncak=%dMiB sampel=%d suhu_maks=%dC daya_maks=%.1fW clock_maks=%dMHz ram_tersedia=%d->min %dMiB\n",
		r.Model, r.Prompts, r.PostsPerPrompt, r.NumCtx, r.ColdLoadSec, r.ColdFirstSec,
		r.EvalTokPerSec, r.PromptTokPerSec, r.AvgEvalTokens, r.AvgPromptTokens, r.P50LatencyMS, r.P95LatencyMS,
		r.ClassPerHour, r.PostsPerHourRaw, r.JSONValidPct, r.SchemaValidPct, r.DoneLength, r.ThinkLeaks, r.SentimentCounts, r.OpiniPublikCount,
		strconv.FormatFloat(r.GPUPercent, 'f', 0, 64), r.ModelSizeMiB, r.ModelVRAMMiB, r.VRAMBaseMiB, r.VRAMPeakMiB, r.VRAMSamples,
		r.GPUTempMaxC, r.GPUPowerMaxW, r.GPUClockMaxMHz, r.AvailRAMBeforeM, r.AvailRAMMinM)
	if err != nil {
		return err
	}
	for _, e := range r.Errors {
		if _, err := fmt.Fprintf(w, "  galat: %s\n", e); err != nil {
			return err
		}
	}
	return nil
}

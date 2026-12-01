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
	"path/filepath"
	"time"

	"github.com/opini-riset/opini/internal/bench"
	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/nlp"
)

func init() {
	cli.Register(&cli.Command{
		Name:  "bench encoder",
		Usage: "ukur throughput encoder ONNX (build gpu): --device cpu|cuda --n 2000 --batch 64",
		Run:   runBenchEncoder,
	})
}

// defaultModelDir: di container opini-gpu model di-mount ke /models; di Windows pakai OPINI_DATA.
func defaultModelDir() string { return modelDir("indonesian-roberta-sentiment") }

// modelDir mengembalikan folder model ONNX bernama name.
func modelDir(name string) string {
	if v := os.Getenv("OPINI_MODELS_DIR"); v != "" {
		return filepath.Join(v, "onnx", name)
	}
	if fi, err := os.Stat("/models"); err == nil && fi.IsDir() {
		return "/models/onnx/" + name
	}
	return `E:\opini-data\models\onnx\` + name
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

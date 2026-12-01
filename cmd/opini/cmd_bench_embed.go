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
	"time"

	"github.com/opini-riset/opini/internal/bench"
	"github.com/opini-riset/opini/internal/cli"
	"github.com/opini-riset/opini/internal/nlp"
)

func init() {
	cli.Register(&cli.Command{
		Name:  "bench embed",
		Usage: "ukur throughput embedding e5 ONNX + sanity check (build gpu): --device cpu|cuda --n 2000 --batch 64",
		Run:   runBenchEmbed,
	})
}

// errSanityGagal dikembalikan bila sanity check embedding tidak lulus (angka tetap dicetak).
var errSanityGagal = errors.New("bench embed: sanity check GAGAL")

func runBenchEmbed(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bench embed", flag.ContinueOnError)
	device := fs.String("device", "cpu", "cpu|cuda")
	n := fs.Int("n", 2000, "jumlah post")
	batch := fs.Int("batch", 64, "ukuran batch")
	warmup := fs.Int("warmup", 3, "batch pemanasan (tidak diukur)")
	model := fs.String("model", modelDir("multilingual-e5-small"), "folder model ONNX (model.onnx + tokenizer.json)")
	ortLib := fs.String("ort-lib", os.Getenv("OPINI_ORT_LIB"), "path libonnxruntime.so (kosong = /usr/lib)")
	verbose := fs.Bool("ort-verbose", false, "log ORT VERBOSE (bukti penempatan node ke CUDAExecutionProvider)")
	threads := fs.Int("threads", 0, "intra-op threads ORT (0 = default)")
	maxTok := fs.Int("max-tokens", nlp.E5MaxTokens, "potong teks ke N token (termasuk token khusus)")
	refPath := fs.String("ref", "", "JSON referensi Python (kosong = referensi e5-small tersemat)")
	tol := fs.Float64("tol", 1e-3, "toleransi selisih cosine vs referensi")
	dim := fs.Int("dim", nlp.E5SmallDim, "dimensi embedding yang diharapkan (0 = tidak dicek)")
	asJSON := fs.Bool("json", false, "keluaran JSON satu baris")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("bench embed: %w", err)
	}
	dev, err := nlp.ParseDevice(*device)
	if err != nil {
		return err
	}
	p := bench.EncoderParams{N: *n, Batch: *batch, Warmup: *warmup, Seed: 42}
	if err := p.Validate(); err != nil {
		return err
	}
	ref, err := loadReference(*refPath)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	t0 := time.Now()
	emb, err := nlp.NewEmbedder(ctx, nlp.Options{ModelPath: *model, Device: dev, OrtLibPath: *ortLib,
		OrtVerbose: *verbose, IntraThread: *threads, MaxTokens: *maxTok})
	if err != nil {
		if errors.Is(err, nlp.ErrButuhBuildGPU) {
			return fmt.Errorf("bench embed: %w — jalankan lewat image opini-gpu (lihat docs/BENCH.md)", err)
		}
		return fmt.Errorf("bench embed: %w", err)
	}
	defer func() {
		if cerr := emb.Close(); cerr != nil {
			log.Warn("tutup embedder", "err", cerr)
		}
	}()
	log.Info("sesi ORT siap", "device", dev, "model", *model, "muat_detik", time.Since(t0).Seconds())

	embedFn := func(texts []string) ([][]float32, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return emb.EmbedBatch(texts)
	}
	san, err := bench.Sanity(embedFn, ref, *tol, *dim)
	if err != nil {
		return fmt.Errorf("bench embed: %w", err)
	}
	enc, err := bench.RunEncoder(bench.ClassifierFunc(func(texts []string) (int, error) {
		v, err := embedFn(bench.PassagePrefix(texts))
		return len(v), err
	}), p)
	if err != nil {
		return fmt.Errorf("bench embed: %w", err)
	}
	enc.Device = string(dev)
	res := bench.EmbedResult{EncoderResult: enc, SanityResult: san}
	if err := printBenchEmbed(os.Stdout, res, *asJSON); err != nil {
		return err
	}
	if !res.Pass {
		return errSanityGagal
	}
	return nil
}

func loadReference(path string) (bench.Reference, error) {
	if path == "" {
		return bench.DefaultReference()
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return bench.Reference{}, fmt.Errorf("bench embed: baca referensi: %w", err)
	}
	return bench.ParseReference(b)
}

func printBenchEmbed(w io.Writer, r bench.EmbedResult, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(r)
	}
	if _, err := fmt.Fprintf(w, "BENCH embed device=%s n=%d batch=%d dim=%d detik=%.2f post/detik=%.1f p50_batch=%.1fms p95_batch=%.1fms rata2_karakter=%.0f\n",
		r.Device, r.N, r.Batch, r.Dim, r.Seconds, r.PostsPerSec, r.P50BatchMS, r.P95BatchMS, r.AvgChars); err != nil {
		return err
	}
	for _, p := range r.Pairs {
		if _, err := fmt.Fprintf(w, "SANITY relevansi %-32q cos_relevan=%.4f cos_tidak=%.4f lulus=%v\n",
			p.Query, p.CosRelevant, p.CosIrrelev, p.Pass); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(w, "SANITY referensi teks=%d min_cos(go,py)=%.6f max_selisih_cos_pasangan=%.2e max_selisih_elemen=%.2e max_dev_norma=%.2e tol=%.0e lulus=%v\n",
		r.Ref.Texts, r.Ref.MinSelfCos, r.Ref.MaxPairCosDiff, r.Ref.MaxAbsDiff, r.MaxNormDev, r.Ref.Tol, r.Pass)
	return err
}

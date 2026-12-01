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
		Name: "bench ner",
		Usage: "cek silang NER Go vs Python (20 kalimat, id token + entitas + skor) lalu ukur throughput (build gpu): " +
			"--device cpu|cuda --n 500 --batch 32 [--ref file.json] [--tol 1e-3] [--json]",
		Run: runBenchNER,
	})
}

// errNERCekGagal dikembalikan bila keluaran Go tidak sama dengan referensi Python (angka tetap dicetak).
var errNERCekGagal = errors.New("bench ner: cek silang Go vs Python GAGAL")

// NERBenchResult keluaran `opini bench ner`.
type NERBenchResult struct {
	Check   bench.NERCheck      `json:"check"`
	Encoder bench.EncoderResult `json:"throughput"`
	// EntitiesPerPost rata-rata entitas bernama per post sintetis.
	EntitiesPerPost float64 `json:"entities_per_post"`
}

// nerCaseResults mengubah keluaran Go (id token, entitas ber-offset byte) menjadi bentuk banding
// referensi (offset karakter).
func nerCaseResults(texts []string, ids [][]int, ents [][]nlp.Entity) []bench.NERCaseResult {
	out := make([]bench.NERCaseResult, len(texts))
	for i, t := range texts {
		if i < len(ids) {
			out[i].InputIDs = ids[i]
		}
		if i >= len(ents) {
			continue
		}
		for _, e := range ents[i] {
			s, en := nlp.RuneOffsets(t, e.Start, e.End)
			out[i].Entities = append(out[i].Entities, bench.NERRefEntity{Type: e.Type, Start: s, End: en, Text: e.Text, Score: float64(e.Score)})
		}
	}
	return out
}

func runBenchNER(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bench ner", flag.ContinueOnError)
	device := fs.String("device", "cpu", "cpu|cuda")
	n := fs.Int("n", 500, "jumlah post sintetis untuk throughput")
	batch := fs.Int("batch", 32, "ukuran batch")
	warmup := fs.Int("warmup", 2, "batch pemanasan (tidak diukur)")
	model := fs.String("model", modelDir("indonesian-ner"), "folder model ONNX NER (model.onnx + tokenizer.json + config.json)")
	ortLib := fs.String("ort-lib", os.Getenv("OPINI_ORT_LIB"), "path libonnxruntime.so (kosong = /usr/lib)")
	verbose := fs.Bool("ort-verbose", false, "log ORT VERBOSE")
	refPath := fs.String("ref", "", "JSON referensi Python (kosong = referensi tersemat, ml/ner_reference.py)")
	tol := fs.Float64("tol", 1e-3, "toleransi selisih skor entitas vs referensi")
	asJSON := fs.Bool("json", false, "keluaran JSON satu baris")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("bench ner: %w", err)
	}
	dev, err := nlp.ParseDevice(*device)
	if err != nil {
		return err
	}
	p := bench.EncoderParams{N: *n, Batch: *batch, Warmup: *warmup, Seed: 42}
	if err := p.Validate(); err != nil {
		return err
	}
	var raw []byte
	if *refPath != "" {
		if raw, err = os.ReadFile(*refPath); err != nil {
			return fmt.Errorf("bench ner: baca referensi: %w", err)
		}
	}
	ref, err := bench.LoadNERReference(raw)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	t0 := time.Now()
	tg, err := nlp.NewTokenTagger(ctx, nlp.Options{ModelPath: *model, Device: dev, OrtLibPath: *ortLib, OrtVerbose: *verbose})
	if err != nil {
		if errors.Is(err, nlp.ErrButuhBuildGPU) {
			return fmt.Errorf("bench ner: %w — jalankan lewat image opini-gpu (lihat docs/BENCH.md)", err)
		}
		return fmt.Errorf("bench ner: %w", err)
	}
	defer func() {
		if cerr := tg.Close(); cerr != nil {
			log.Warn("tutup tagger NER", "err", cerr)
		}
	}()
	log.Info("pipeline NER siap", "device", dev, "model", *model, "muat_detik", time.Since(t0).Seconds())

	texts := make([]string, len(ref.Cases))
	for i, c := range ref.Cases {
		texts[i] = c.Text
	}
	ids, err := nlp.TokenIDs(*model, texts)
	if err != nil {
		return fmt.Errorf("bench ner: %w", err)
	}
	// referensi Python memuat SEMUA tipe (termasuk DAT/CRD/…) dan tanpa pemotongan
	ents, err := nlp.ExtractEntities(tg, texts, 1<<20, 1, false)
	if err != nil {
		return fmt.Errorf("bench ner: %w", err)
	}
	chk, err := bench.CompareNER(ref, nerCaseResults(texts, ids, ents), *tol)
	if err != nil {
		return err
	}

	var nEnt, nPost int
	enc, err := bench.RunEncoder(bench.ClassifierFunc(func(texts []string) (int, error) {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		es, err := nlp.ExtractEntities(tg, texts, nlp.NERChunkBytes, nlp.NERMaxChunks, true)
		for _, e := range es {
			nEnt += len(e)
		}
		nPost += len(es)
		return len(es), err
	}), p)
	if err != nil {
		return fmt.Errorf("bench ner: %w", err)
	}
	enc.Device = string(dev)
	res := NERBenchResult{Check: chk, Encoder: enc}
	if nPost > 0 {
		res.EntitiesPerPost = float64(nEnt) / float64(nPost)
	}
	if err := printBenchNER(os.Stdout, res, *asJSON); err != nil {
		return err
	}
	if !chk.Pass {
		return errNERCekGagal
	}
	return nil
}

func printBenchNER(w io.Writer, r NERBenchResult, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(r)
	}
	e := r.Encoder
	if _, err := fmt.Fprintf(w, "BENCH ner device=%s n=%d batch=%d detik=%.2f post/detik=%.1f p50_batch=%.1fms p95_batch=%.1fms entitas/post=%.2f\n",
		e.Device, e.N, e.Batch, e.Seconds, e.PostsPerSec, e.P50BatchMS, e.P95BatchMS, r.EntitiesPerPost); err != nil {
		return err
	}
	c := r.Check
	if _, err := fmt.Fprintf(w, "CEK ner kalimat=%d id_token_sama=%d entitas_py=%d entitas_go=%d cocok=%d max_selisih_skor=%.2e tol=%.0e lulus=%v\n",
		c.Cases, c.IDsMatch, c.EntitiesRef, c.EntitiesGo, c.EntitiesMatch, c.MaxScoreDiff, c.ScoreTolerance, c.Pass); err != nil {
		return err
	}
	for _, m := range c.Mismatches {
		if _, err := fmt.Fprintln(w, "  BEDA", m); err != nil {
			return err
		}
	}
	return nil
}

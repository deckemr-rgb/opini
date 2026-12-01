//go:build gpu

package nlp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/gomlx/go-huggingface/tokenizers/api"
	"github.com/gomlx/go-huggingface/tokenizers/hftokenizer"
	"github.com/knights-analytics/hugot"
	"github.com/knights-analytics/hugot/pipelines"
)

// ignoreNothing label yang tidak pernah muncul: hugot mengganti IgnoreLabels kosong dengan ["O"],
// padahal agregasi "first" (ner.go) butuh SEMUA token, termasuk subword berlabel O.
const ignoreNothing = "\x00tanpa-abaikan"

type hugotTagger struct {
	ctx      context.Context
	name     string
	pipeline *pipelines.TokenClassificationPipeline
}

// NewTokenTagger membuat pipeline token-classification hugot (aggregation NONE: label + skor softmax per
// token, rentang byte) di sesi ORT bersama. Agregasi menjadi entitas dilakukan ExtractEntities/
// AggregateFirst. Tokenizer hugot memotong input pada max_position_embeddings (512) token.
func NewTokenTagger(ctx context.Context, o Options) (TokenTagger, error) {
	session, name, err := acquireSession(ctx, o, "ner")
	if err != nil {
		return nil, err
	}
	cfg := hugot.TokenClassificationConfig{
		ModelPath:    o.ModelPath,
		Name:         name,
		OnnxFilename: o.OnnxFile,
		Options: []hugot.TokenClassificationOption{
			pipelines.WithoutAggregation(),
			pipelines.WithIgnoreLabels([]string{ignoreNothing}),
		},
	}
	p, err := session.NewPipeline(cfg)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("nlp: buat pipeline NER dari %s: %w", o.ModelPath, err), releaseSession(name))
	}
	return &hugotTagger{ctx: ctx, name: name, pipeline: p}, nil
}

// TagTokens menjalankan model dan mengembalikan label per token (tanpa token khusus).
func (t *hugotTagger) TagTokens(texts []string) ([][]TokenTag, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	out, err := t.pipeline.RunPipeline(t.ctx, texts)
	if err != nil {
		return nil, fmt.Errorf("nlp: jalankan pipeline NER (%d teks): %w", len(texts), err)
	}
	if len(out.Entities) != len(texts) {
		return nil, fmt.Errorf("nlp: jumlah keluaran NER %d != input %d", len(out.Entities), len(texts))
	}
	res := make([][]TokenTag, len(texts))
	for i, ents := range out.Entities {
		tags := make([]TokenTag, 0, len(ents))
		for _, e := range ents {
			tags = append(tags, TokenTag{Token: e.Word, Label: e.Entity, Score: e.Score, Start: int(e.Start), End: int(e.End)})
		}
		res[i] = tags
	}
	return res, nil
}

// Close menutup pipeline; sesi ORT bersama dihancurkan bila tidak ada pipeline lain.
func (t *hugotTagger) Close() error {
	if t.name == "" {
		return nil
	}
	err := releaseSession(t.name)
	t.name = ""
	return err
}

// TokenIDs men-tokenisasi texts dengan tokenizer.json di modelPath (tokenizer Go yang sama dengan
// pipeline hugot, dengan token khusus) — untuk cek silang id token terhadap Python.
func TokenIDs(modelPath string, texts []string) ([][]int, error) {
	b, err := os.ReadFile(filepath.Join(modelPath, "tokenizer.json"))
	if err != nil {
		return nil, fmt.Errorf("nlp: baca tokenizer.json: %w", err)
	}
	tk, err := hftokenizer.NewFromContent(nil, b)
	if err != nil {
		return nil, fmt.Errorf("nlp: muat tokenizer: %w", err)
	}
	if err := tk.With(api.EncodeOptions{AddSpecialTokens: true}); err != nil {
		return nil, fmt.Errorf("nlp: opsi tokenizer: %w", err)
	}
	out := make([][]int, len(texts))
	for i, t := range texts {
		out[i] = tk.EncodeWithAnnotations(t).IDs
	}
	return out, nil
}

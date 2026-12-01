//go:build gpu

package nlp

import (
	"context"
	"errors"
	"fmt"

	"github.com/knights-analytics/hugot"
	"github.com/knights-analytics/hugot/pipelines"
)

type hugotMultihead struct {
	ctx      context.Context
	name     string // nama pipeline di sesi ORT bersama ("" = sudah ditutup)
	pipeline *pipelines.TextClassificationPipeline
	tr       truncator
	spec     *MultiheadSpec
}

// NewMultihead memuat model multihead (folder spec.Dir) sebagai pipeline klasifikasi teks hugot dengan
// softmax global + keluaran semua label (multiLabel); skor dipecah per head oleh SplitHeads.
// o.ModelPath/OnnxFile diabaikan (diambil dari spec). o.MaxTokens 0 = spec.MaxTokens (0 → 128).
// Pipeline memakai sesi ORT bersama ber-refcount (shared_gpu.go, satu sesi per proses); tutup dengan Close.
func NewMultihead(ctx context.Context, o Options, spec *MultiheadSpec) (HeadsClassifier, error) {
	if spec == nil {
		return nil, errors.New("nlp: spec multihead nil")
	}
	o.ModelPath, o.OnnxFile = spec.Dir, spec.OnnxFile
	session, name, err := acquireSession(ctx, o, "multihead")
	if err != nil {
		return nil, err
	}
	cfg := hugot.TextClassificationConfig{
		ModelPath:    spec.Dir,
		Name:         name,
		OnnxFilename: spec.OnnxFile,
		Options:      []hugot.TextClassificationOption{pipelines.WithSoftmax(), pipelines.WithMultiLabel()},
	}
	p, err := session.NewPipeline(cfg)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("nlp: buat pipeline multihead dari %s: %w", spec.Dir, err), releaseSession(name))
	}
	maxTok := o.MaxTokens
	if maxTok == 0 {
		maxTok = spec.MaxTokens
	}
	if maxTok == 0 {
		maxTok = 128
	}
	tr, err := newTruncator(spec.Dir, maxTok, PreCutBytes)
	if err != nil {
		return nil, errors.Join(err, releaseSession(name))
	}
	return &hugotMultihead{ctx: ctx, name: name, pipeline: p, tr: tr, spec: spec}, nil
}

func (c *hugotMultihead) Spec() *MultiheadSpec { return c.spec }

// ClassifyHeads mengembalikan label teratas setiap head untuk setiap teks (urutan sama dengan input).
func (c *hugotMultihead) ClassifyHeads(texts []string) ([]map[string]Label, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	in := make([]string, len(texts))
	for i, t := range texts {
		in[i] = c.tr.truncate(NormalizeTweet(t))
	}
	out, err := c.pipeline.RunPipeline(c.ctx, in)
	if err != nil {
		return nil, fmt.Errorf("nlp: jalankan pipeline multihead (%d teks): %w", len(texts), err)
	}
	if len(out.ClassificationOutputs) != len(texts) {
		return nil, fmt.Errorf("nlp: jumlah keluaran %d != input %d", len(out.ClassificationOutputs), len(texts))
	}
	res := make([]map[string]Label, len(texts))
	probs := make([]float32, c.spec.NumLabels())
	for i, co := range out.ClassificationOutputs {
		if len(co) != len(probs) {
			return nil, fmt.Errorf("nlp: teks ke-%d: %d skor, ingin %d", i, len(co), len(probs))
		}
		for j := range co {
			probs[j] = co[j].Score
		}
		m, err := c.spec.SplitHeads(probs)
		if err != nil {
			return nil, fmt.Errorf("nlp: teks ke-%d: %w", i, err)
		}
		res[i] = m
	}
	return res, nil
}

// ClassifyBatch (Classifier) mengembalikan label head sentimen.
func (c *hugotMultihead) ClassifyBatch(texts []string) ([]Label, error) {
	hs, err := c.ClassifyHeads(texts)
	if err != nil {
		return nil, err
	}
	out := make([]Label, len(hs))
	for i, h := range hs {
		out[i] = h[HeadSentiment]
	}
	return out, nil
}

// Close menutup pipeline; sesi ORT bersama dihancurkan (VRAM bebas) bila tidak ada pipeline lain.
func (c *hugotMultihead) Close() error {
	if c.name == "" {
		return nil
	}
	err := releaseSession(c.name)
	c.name = ""
	return err
}

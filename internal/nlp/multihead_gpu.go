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
	session  *hugot.Session
	pipeline *pipelines.TextClassificationPipeline
	tr       truncator
	spec     *MultiheadSpec
}

// NewMultihead memuat model multihead (folder spec.Dir) sebagai pipeline klasifikasi teks hugot dengan
// softmax global + keluaran semua label (multiLabel); skor dipecah per head oleh SplitHeads.
// o.ModelPath/OnnxFile diabaikan (diambil dari spec). o.MaxTokens 0 = spec.MaxTokens (0 → 128).
// Hanya satu sesi ORT boleh aktif per proses; tutup dengan Close.
func NewMultihead(ctx context.Context, o Options, spec *MultiheadSpec) (HeadsClassifier, error) {
	if spec == nil {
		return nil, errors.New("nlp: spec multihead nil")
	}
	o.ModelPath, o.OnnxFile = spec.Dir, spec.OnnxFile
	session, err := newORTSession(ctx, o)
	if err != nil {
		return nil, err
	}
	cfg := hugot.TextClassificationConfig{
		ModelPath:    spec.Dir,
		Name:         "multihead",
		OnnxFilename: spec.OnnxFile,
		Options:      []hugot.TextClassificationOption{pipelines.WithSoftmax(), pipelines.WithMultiLabel()},
	}
	p, err := session.NewPipeline(cfg)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("nlp: buat pipeline multihead dari %s: %w", spec.Dir, err), session.Destroy())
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
		return nil, errors.Join(err, session.Destroy())
	}
	return &hugotMultihead{ctx: ctx, session: session, pipeline: p, tr: tr, spec: spec}, nil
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

// Close menutup sesi ORT (membebaskan VRAM).
func (c *hugotMultihead) Close() error {
	if c.session == nil {
		return nil
	}
	err := c.session.Destroy()
	c.session = nil
	if err != nil {
		return fmt.Errorf("nlp: tutup sesi ORT multihead: %w", err)
	}
	return nil
}

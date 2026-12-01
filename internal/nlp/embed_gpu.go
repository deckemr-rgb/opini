//go:build gpu

package nlp

import (
	"context"
	"errors"
	"fmt"

	"github.com/knights-analytics/hugot"
	"github.com/knights-analytics/hugot/pipelines"
)

// EmbedPreCutBytes batas pra-potong teks untuk embedder: 512 token e5 bisa mencapai ±2.500 byte teks
// Indonesia, jadi lebih longgar daripada PreCutBytes klasifikasi (128 token).
const EmbedPreCutBytes = 4096

type hugotEmbedder struct {
	ctx      context.Context
	name     string // nama pipeline di sesi bersama ("" = sudah ditutup)
	pipeline *pipelines.FeatureExtractionPipeline
	tr       truncator
}

// NewEmbedder membuat sesi ORT dan pipeline feature-extraction hugot untuk model embedding kalimat
// (mis. multilingual-e5-small). Keluaran rank-3 (last_hidden_state) di-mean-pool oleh hugot dengan
// attention mask lalu dinormalisasi L2 (WithNormalization), sama dengan resep model card e5.
// o.MaxTokens 0 berarti E5MaxTokens. Hanya satu sesi ORT boleh aktif per proses; tutup dengan Close.
func NewEmbedder(ctx context.Context, o Options) (Embedder, error) {
	session, name, err := acquireSession(ctx, o, "embed")
	if err != nil {
		return nil, err
	}
	cfg := hugot.FeatureExtractionConfig{
		ModelPath:    o.ModelPath,
		Name:         name,
		OnnxFilename: o.OnnxFile,
		Options:      []hugot.FeatureExtractionOption{pipelines.WithNormalization()},
	}
	p, err := session.NewPipeline(cfg)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("nlp: buat pipeline embedding dari %s: %w", o.ModelPath, err), releaseSession(name))
	}
	if r := len(p.Output.Dimensions); r != 2 && r != 3 {
		return nil, errors.Join(fmt.Errorf("nlp: keluaran %q rank %d, ingin 2 atau 3", p.Output.Name, r), releaseSession(name))
	}
	maxTok := o.MaxTokens
	if maxTok == 0 {
		maxTok = E5MaxTokens
	}
	tr, err := newTruncator(o.ModelPath, maxTok, EmbedPreCutBytes)
	if err != nil {
		return nil, errors.Join(err, releaseSession(name))
	}
	return &hugotEmbedder{ctx: ctx, name: name, pipeline: p, tr: tr}, nil
}

// EmbedBatch mengembalikan embedding ternormalisasi L2 untuk setiap teks.
func (e *hugotEmbedder) EmbedBatch(texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	in := make([]string, len(texts))
	for i, t := range texts {
		in[i] = e.tr.truncate(t)
	}
	out, err := e.pipeline.RunPipeline(e.ctx, in)
	if err != nil {
		return nil, fmt.Errorf("nlp: jalankan pipeline embedding (%d teks): %w", len(texts), err)
	}
	if len(out.Embeddings) != len(texts) {
		return nil, fmt.Errorf("nlp: jumlah embedding %d != input %d", len(out.Embeddings), len(texts))
	}
	dim := len(out.Embeddings[0])
	for i, v := range out.Embeddings {
		if len(v) == 0 || len(v) != dim {
			return nil, fmt.Errorf("nlp: dimensi embedding ke-%d = %d, ingin %d", i, len(v), dim)
		}
	}
	return out.Embeddings, nil
}

// Close menutup pipeline; sesi ORT bersama dihancurkan bila tidak ada pipeline lain.
func (e *hugotEmbedder) Close() error {
	if e.name == "" {
		return nil
	}
	err := releaseSession(e.name)
	e.name = ""
	return err
}

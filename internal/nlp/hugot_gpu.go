//go:build gpu

package nlp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/gomlx/go-huggingface/tokenizers/api"
	"github.com/gomlx/go-huggingface/tokenizers/hftokenizer"

	"github.com/knights-analytics/hugot"
	"github.com/knights-analytics/hugot/options"
	"github.com/knights-analytics/hugot/pipelines"
)

// Available melaporkan apakah build ini berisi backend ONNX Runtime.
const Available = true

type hugotClassifier struct {
	ctx      context.Context
	name     string // nama pipeline di sesi bersama ("" = sudah ditutup)
	pipeline *pipelines.TextClassificationPipeline
	tr       truncator
}

// truncator memotong teks ke maxTokens token memakai tokenizer terpisah (tanpa token khusus, dengan
// span). Tokenizer Go hugot tidak menerapkan MaxLen, jadi pemotongan dilakukan di sini.
type truncator struct {
	tk        *hftokenizer.Tokenizer // nil = hanya pra-potong byte
	maxTokens int
	preCut    int
}

// newTruncator memuat tokenizer.json dari modelPath bila maxTokens > 0.
func newTruncator(modelPath string, maxTokens, preCut int) (truncator, error) {
	t := truncator{preCut: preCut}
	if maxTokens <= 0 {
		return t, nil
	}
	if maxTokens < 3 {
		return t, fmt.Errorf("nlp: MaxTokens %d terlalu kecil", maxTokens)
	}
	b, err := os.ReadFile(filepath.Join(modelPath, "tokenizer.json"))
	if err != nil {
		return t, fmt.Errorf("nlp: baca tokenizer.json: %w", err)
	}
	tk, err := hftokenizer.NewFromContent(nil, b)
	if err != nil {
		return t, fmt.Errorf("nlp: muat tokenizer pemotong: %w", err)
	}
	if err := tk.With(api.EncodeOptions{IncludeSpans: true}); err != nil {
		return t, fmt.Errorf("nlp: opsi tokenizer pemotong: %w", err)
	}
	t.tk, t.maxTokens = tk, maxTokens
	return t, nil
}

// newORTSession membuat sesi ORT hugot (CPU atau CUDA EP) sesuai Options.
func newORTSession(ctx context.Context, o Options) (*hugot.Session, error) {
	if o.ModelPath == "" {
		return nil, errors.New("nlp: ModelPath kosong")
	}
	var opts []options.WithOption
	if o.OrtLibPath != "" {
		opts = append(opts, options.WithOnnxLibraryPath(filepath.Dir(o.OrtLibPath)))
	}
	if o.OrtVerbose {
		opts = append(opts, options.WithLogSeverityLevel(options.LoggingLevelVerbose))
	}
	if o.IntraThread > 0 {
		opts = append(opts, options.WithIntraOpNumThreads(o.IntraThread))
	}
	switch o.Device {
	case DeviceCUDA:
		opts = append(opts, options.WithCuda(map[string]string{
			"device_id": strconv.Itoa(o.DeviceID),
		}))
	case DeviceCPU, "":
	default:
		return nil, fmt.Errorf("nlp: device tidak dikenal %q", o.Device)
	}
	session, err := hugot.NewORTSession(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("nlp: buat sesi ORT (%s): %w", o.Device, err)
	}
	return session, nil
}

// New membuat (atau memakai bersama) sesi ORT dan pipeline klasifikasi teks hugot.
// Hanya satu sesi ORT boleh aktif per proses (batasan hugot): semua pipeline (sentimen, NER,
// embedding) memakai sesi bersama ber-refcount (shared.go); tutup dengan Close.
func New(ctx context.Context, o Options) (Classifier, error) {
	session, name, err := acquireSession(ctx, o, "sentimen")
	if err != nil {
		return nil, err
	}
	cfg := hugot.TextClassificationConfig{
		ModelPath:    o.ModelPath,
		Name:         name,
		OnnxFilename: o.OnnxFile,
		Options:      []hugot.TextClassificationOption{pipelines.WithSoftmax(), pipelines.WithSingleLabel()},
	}
	p, err := session.NewPipeline(cfg)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("nlp: buat pipeline dari %s: %w", o.ModelPath, err), releaseSession(name))
	}
	tr, err := newTruncator(o.ModelPath, o.MaxTokens, PreCutBytes)
	if err != nil {
		return nil, errors.Join(err, releaseSession(name))
	}
	return &hugotClassifier{ctx: ctx, name: name, pipeline: p, tr: tr}, nil
}

// ClassifyBatch mengembalikan label teratas (softmax) untuk setiap teks, urutan sama dengan input.
func (c *hugotClassifier) ClassifyBatch(texts []string) ([]Label, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	in := make([]string, len(texts))
	for i, t := range texts {
		in[i] = c.tr.truncate(t)
	}
	out, err := c.pipeline.RunPipeline(c.ctx, in)
	if err != nil {
		return nil, fmt.Errorf("nlp: jalankan pipeline (%d teks): %w", len(texts), err)
	}
	if len(out.ClassificationOutputs) != len(texts) {
		return nil, fmt.Errorf("nlp: jumlah keluaran %d != input %d", len(out.ClassificationOutputs), len(texts))
	}
	labels := make([]Label, len(texts))
	for i, co := range out.ClassificationOutputs {
		if len(co) == 0 {
			return nil, fmt.Errorf("nlp: keluaran kosong untuk teks ke-%d", i)
		}
		labels[i] = Label{Label: co[0].Label, Score: co[0].Score}
	}
	return labels, nil
}

// Close menutup pipeline; sesi ORT bersama dihancurkan (VRAM bebas) bila tidak ada pipeline lain.
func (c *hugotClassifier) Close() error {
	if c.name == "" {
		return nil
	}
	err := releaseSession(c.name)
	c.name = ""
	return err
}

// truncate memotong teks ke maxTokens token (2 slot disisakan untuk <s> dan </s>) memakai span byte
// tokenizer, setelah pra-potong preCut byte. Tanpa pemotong aktif hanya pra-potong yang berlaku.
func (t truncator) truncate(s string) string {
	s = PreCut(s, t.preCut)
	if t.tk == nil {
		return s
	}
	limit := t.maxTokens - 2
	enc := t.tk.EncodeWithAnnotations(s)
	if len(enc.IDs) <= limit || len(enc.Spans) < limit {
		return s
	}
	end := enc.Spans[limit-1].End
	if end <= 0 || end > len(s) {
		return s
	}
	return s[:end]
}

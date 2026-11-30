//go:build gpu

package nlp

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"

	"github.com/knights-analytics/hugot"
	"github.com/knights-analytics/hugot/options"
	"github.com/knights-analytics/hugot/pipelines"
)

// Available melaporkan apakah build ini berisi backend ONNX Runtime.
const Available = true

type hugotClassifier struct {
	ctx      context.Context
	session  *hugot.Session
	pipeline *pipelines.TextClassificationPipeline
}

// New membuat sesi ORT (CPU atau CUDA EP) dan pipeline klasifikasi teks hugot.
// Hanya satu sesi ORT boleh aktif per proses (batasan hugot); tutup dengan Close.
func New(ctx context.Context, o Options) (Classifier, error) {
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
	cfg := hugot.TextClassificationConfig{
		ModelPath:    o.ModelPath,
		Name:         "sentimen",
		OnnxFilename: o.OnnxFile,
		Options:      []hugot.TextClassificationOption{pipelines.WithSoftmax(), pipelines.WithSingleLabel()},
	}
	p, err := session.NewPipeline(cfg)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("nlp: buat pipeline dari %s: %w", o.ModelPath, err), session.Destroy())
	}
	return &hugotClassifier{ctx: ctx, session: session, pipeline: p}, nil
}

// ClassifyBatch mengembalikan label teratas (softmax) untuk setiap teks, urutan sama dengan input.
func (c *hugotClassifier) ClassifyBatch(texts []string) ([]Label, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	out, err := c.pipeline.RunPipeline(c.ctx, texts)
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

// Close menutup pipeline dan sesi ORT (membebaskan VRAM).
func (c *hugotClassifier) Close() error {
	if c.session == nil {
		return nil
	}
	err := c.session.Destroy()
	c.session = nil
	if err != nil {
		return fmt.Errorf("nlp: tutup sesi ORT: %w", err)
	}
	return nil
}

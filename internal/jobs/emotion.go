package jobs

// Emosi (M3, KONSEP §7 langkah 7): dihasilkan model multihead IndoBERTweet hasil fine-tune
// (ml/finetune_multihead.ipynb) dalam pass yang sama dengan sentimen. Selama folder
// <models>/onnx/indobertweet-multihead belum ada, worker memakai baseline sentimen w11wo dan tidak
// menulis label emosi sama sekali (UI: "belum tersedia", search.EmotionStats).

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/opini-riset/opini/internal/nlp"
)

// EmotionTask nilai labels.task untuk emosi.
const EmotionTask = "emotion"

// EmotionLabels label emosi kanonis (kelas EmoT IndoNLU).
var EmotionLabels = []string{"anger", "fear", "happy", "love", "sadness"}

// MapEmotionLabel memetakan label model (EmoT, juga padanan Indonesia) ke label kanonis.
func MapEmotionLabel(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "anger", "marah":
		return "anger", true
	case "fear", "takut":
		return "fear", true
	case "happy", "joy", "senang", "bahagia":
		return "happy", true
	case "love", "cinta":
		return "love", true
	case "sadness", "sad", "sedih":
		return "sadness", true
	}
	return "", false
}

// modelID / modelVersion label sentimen yang ditulis processor (baseline bila kosong).
func (p *SentimentProcessor) modelID() string {
	if p.ModelID != "" {
		return p.ModelID
	}
	return SentimentModelID
}

func (p *SentimentProcessor) modelVersion() string {
	if p.ModelVersion != "" {
		return p.ModelVersion
	}
	return SentimentModelVersion
}

// classifyAll menjalankan classifier: multihead (nlp.HeadsClassifier) → label sentimen + semua head
// dalam satu pass; classifier biasa → hanya sentimen (heads nil).
func classifyAll(cls nlp.Classifier, texts []string) ([]nlp.Label, []map[string]nlp.Label, error) {
	hc, ok := cls.(nlp.HeadsClassifier)
	if !ok {
		labels, err := cls.ClassifyBatch(texts)
		return labels, nil, err
	}
	heads, err := hc.ClassifyHeads(texts)
	if err != nil {
		return nil, nil, err
	}
	if len(heads) != len(texts) {
		return nil, nil, fmt.Errorf("jumlah keluaran multihead %d != teks %d", len(heads), len(texts))
	}
	labels := make([]nlp.Label, len(heads))
	for i, h := range heads {
		labels[i] = h[nlp.HeadSentiment]
	}
	return labels, heads, nil
}

// upsertEmotion menulis label emosi (head "emotion") untuk pks[i] ↔ heads[i]. Idempoten (ON CONFLICT).
// Mengembalikan jumlah baris tertulis dan hitungan per label.
func (p *SentimentProcessor) upsertEmotion(ctx context.Context, pks []int64, heads []map[string]nlp.Label) (int, map[string]int, error) {
	counts := map[string]int{}
	outPK := make([]int64, 0, len(pks))
	outLabel := make([]string, 0, len(pks))
	outScore := make([]float32, 0, len(pks))
	for i, h := range heads {
		l, ok := h[nlp.HeadEmotion]
		if !ok {
			continue
		}
		m, ok := MapEmotionLabel(l.Label)
		if !ok {
			p.log().Warn("label emosi tidak dikenal, dilewati", "post", pks[i], "label", l.Label)
			continue
		}
		outPK = append(outPK, pks[i])
		outLabel = append(outLabel, m)
		outScore = append(outScore, l.Score)
		counts[m]++
	}
	if len(outPK) == 0 {
		return 0, counts, nil
	}
	tag, err := p.DB.Exec(ctx, `
INSERT INTO labels (post_pk, task, label, score, model_id, model_version)
SELECT u.pk, $4, u.label, u.score, $5, $6
FROM unnest($1::bigint[], $2::text[], $3::real[]) AS u(pk, label, score)
JOIN posts ON posts.post_pk = u.pk
ON CONFLICT (post_pk, task, model_id, model_version)
DO UPDATE SET label = EXCLUDED.label, score = EXCLUDED.score, created_at = now()`,
		outPK, outLabel, outScore, EmotionTask, p.modelID(), p.modelVersion())
	if err != nil {
		return 0, counts, fmt.Errorf("upsert labels emosi (%d): %w", len(outPK), err)
	}
	return int(tag.RowsAffected()), counts, nil
}

// multiheadCekTTL jarak minimal antar-deteksi folder model multihead oleh enqueueSentiment.
const multiheadCekTTL = 30 * time.Second

var multiheadCek struct {
	sync.Mutex
	dir string
	at  time.Time
	ok  bool
}

// multiheadInstalled true bila <modelsDir>/onnx/indobertweet-multihead lengkap dan valid (di-cache
// multiheadCekTTL agar tiap batch collect tidak men-stat berkas). modelsDir kosong = false.
func multiheadInstalled(modelsDir string) bool {
	if modelsDir == "" {
		return false
	}
	multiheadCek.Lock()
	defer multiheadCek.Unlock()
	if multiheadCek.dir == modelsDir && time.Since(multiheadCek.at) < multiheadCekTTL {
		return multiheadCek.ok
	}
	_, err := nlp.DetectMultihead(nlp.MultiheadDir(modelsDir))
	multiheadCek.dir, multiheadCek.at, multiheadCek.ok = modelsDir, time.Now(), err == nil
	return multiheadCek.ok
}

// SentimentModel pilihan model untuk job sentiment di opini-gpu.
type SentimentModel struct {
	// Multihead spec model fine-tune (sentimen + emosi); nil = baseline sentimen w11wo saja.
	Multihead *nlp.MultiheadSpec
	// Path folder model (multihead atau baseline).
	Path                  string
	ModelID, ModelVersion string
}

// ChooseSentimentModel memilih model multihead bila folder-nya ada dan valid, selain itu baseline.
// multiheadDir kosong = <modelsDir>/onnx/indobertweet-multihead; "off" = paksa baseline.
// baselineDir kosong = <modelsDir>/onnx/indonesian-roberta-sentiment. Folder multihead yang rusak
// tidak menghentikan worker: WARN lalu baseline (emosi tetap "belum tersedia").
func ChooseSentimentModel(modelsDir, multiheadDir, baselineDir string, log *slog.Logger) SentimentModel {
	if log == nil {
		log = slog.Default()
	}
	base := SentimentModel{
		Path:    firstNonEmpty(baselineDir, filepath.Join(modelsDir, "onnx", "indonesian-roberta-sentiment")),
		ModelID: SentimentModelID, ModelVersion: SentimentModelVersion,
	}
	if strings.EqualFold(strings.TrimSpace(multiheadDir), "off") {
		log.Info("model multihead dimatikan (OPINI_MULTIHEAD_MODEL=off), emosi belum tersedia")
		return base
	}
	dir := firstNonEmpty(multiheadDir, nlp.MultiheadDir(modelsDir))
	spec, err := nlp.DetectMultihead(dir)
	switch {
	case errors.Is(err, nlp.ErrMultiheadTidakAda):
		log.Info("model multihead belum ada, memakai baseline sentimen; emosi belum tersedia", "dir", dir)
		return base
	case err != nil:
		log.Warn("model multihead tidak valid, memakai baseline sentimen", "dir", dir, "err", err)
		return base
	}
	log.Info("model multihead dipakai (sentimen + emosi)", "dir", dir, "versi", spec.ModelVersion)
	return SentimentModel{Multihead: spec, Path: dir, ModelID: spec.ModelID, ModelVersion: spec.ModelVersion}
}

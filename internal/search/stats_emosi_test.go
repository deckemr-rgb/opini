package search

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/opini-riset/opini/internal/nlp"
)

// modelsMultihead folder models sementara berisi fixture onnx/indobertweet-multihead.
func modelsMultihead(t *testing.T) string {
	t.Helper()
	models := t.TempDir()
	dst := nlp.MultiheadDir(models)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join("..", "..", "testdata", "multihead", nlp.MultiheadDirName)
	ents, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return models
}

func TestEmotionStatus(t *testing.T) {
	cases := []struct {
		labeled int
		ready   bool
		want    string
	}{
		{0, false, EmosiBelumTersedia},
		{0, true, EmosiMenunggu},
		{5, true, EmosiTersedia},
		{5, false, EmosiTersedia}, // label lama tetap ditampilkan walau model dilepas
	}
	for _, c := range cases {
		if got := emotionStatus(c.labeled, c.ready); got != c.want {
			t.Errorf("emotionStatus(%d,%v) = %q, ingin %q", c.labeled, c.ready, got, c.want)
		}
	}
}

func TestEmotionModelReadyDeteksiFolder(t *testing.T) {
	t.Cleanup(func() { SetEmotionModelsDir("") })
	SetEmotionModelsDir("")
	if emotionModelReady() {
		t.Fatal("tanpa folder models seharusnya tidak siap")
	}
	SetEmotionModelsDir(t.TempDir())
	if emotionModelReady() {
		t.Fatal("folder models tanpa multihead seharusnya tidak siap")
	}
	models := modelsMultihead(t)
	SetEmotionModelsDir(models)
	if !emotionModelReady() {
		t.Fatal("fixture multihead seharusnya terdeteksi")
	}
	// hasil di-cache: menghapus folder tidak langsung terlihat sampai Set/TTL
	if err := os.RemoveAll(nlp.MultiheadDir(models)); err != nil {
		t.Fatal(err)
	}
	if !emotionModelReady() {
		t.Fatal("hasil deteksi seharusnya di-cache")
	}
	SetEmotionModelsDir(models) // reset cache
	if emotionModelReady() {
		t.Fatal("folder dihapus seharusnya tidak siap setelah reset")
	}
}

// TestStatsEmosiStatus: sesi tanpa model → "belum_tersedia" (stats tetap sukses, JSON berisi status);
// model terpasang tanpa label → "menunggu"; ada label → distribusi.
func TestStatsEmosiStatus(t *testing.T) {
	t.Cleanup(func() { SetEmotionModelsDir("") })
	pool, sid := setupBesar(t, 40)
	ctx := context.Background()

	SetEmotionModelsDir(t.TempDir())
	s, err := computeStats(ctx, pool, sid)
	if err != nil {
		t.Fatalf("stats tanpa model emosi galat: %v", err)
	}
	if s.Total == 0 || s.Emotion.Status != EmosiBelumTersedia || s.Emotion.Labeled != 0 || s.Emotion.Pending != 0 {
		t.Fatalf("tanpa model: total %d, emosi %+v", s.Total, s.Emotion)
	}
	b, _ := json.Marshal(s)
	if !strings.Contains(string(b), `"emotion":{"status":"belum_tersedia","counts":{},"share":{}`) {
		t.Fatalf("JSON emosi: %s", b)
	}

	SetEmotionModelsDir(modelsMultihead(t))
	s, err = computeStats(ctx, pool, sid)
	if err != nil {
		t.Fatal(err)
	}
	if s.Emotion.Status != EmosiMenunggu || s.Emotion.Pending != s.Total {
		t.Fatalf("model terpasang: %+v (total %d)", s.Emotion, s.Total)
	}

	// 4 post berlabel: 3 anger, 1 sadness; satu post punya 2 versi → pakai terbaru
	if _, err := pool.Exec(ctx, `
WITH sp AS (SELECT DISTINCT ri.post_pk FROM run_items ri JOIN collection_runs cr ON cr.id = ri.run_id
            WHERE cr.search_session_id = $1::uuid ORDER BY ri.post_pk LIMIT 4),
x AS (SELECT post_pk, row_number() OVER (ORDER BY post_pk) rn FROM sp)
INSERT INTO labels (post_pk, task, label, score, model_id, model_version, created_at)
SELECT post_pk, 'emotion', CASE WHEN rn <= 3 THEN 'anger' ELSE 'happy' END, 0.9, $2, 'v1', now() - interval '1 hour' FROM x;
`, sid, nlp.MultiheadModelID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO labels (post_pk, task, label, score, model_id, model_version)
SELECT post_pk, 'emotion', 'sadness', 0.8, $1, 'v2' FROM labels
WHERE task = 'emotion' AND label = 'happy'`, nlp.MultiheadModelID); err != nil {
		t.Fatal(err)
	}
	s, err = computeStats(ctx, pool, sid)
	if err != nil {
		t.Fatal(err)
	}
	e := s.Emotion
	if e.Status != EmosiTersedia || e.Labeled != 4 || e.Counts["anger"] != 3 || e.Counts["sadness"] != 1 ||
		e.Counts["happy"] != 0 || e.Share["anger"] != 0.75 || e.Pending != s.Total-4 {
		t.Fatalf("emosi berlabel: %+v (total %d)", e, s.Total)
	}
}

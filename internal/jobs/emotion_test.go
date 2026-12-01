package jobs

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/opini-riset/opini/internal/nlp"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

// fixtureModels folder models tiruan: onnx/indobertweet-multihead lengkap (testdata/multihead).
const fixtureModels = "../../testdata/multihead"

// modelsDenganMultihead membuat <tmp>/onnx/indobertweet-multihead berisi fixture.
func modelsDenganMultihead(t *testing.T) string {
	t.Helper()
	models := t.TempDir()
	dst := nlp.MultiheadDir(models)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(fixtureModels, nlp.MultiheadDirName)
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

func TestMapEmotionLabel(t *testing.T) {
	for in, want := range map[string]string{"anger": "anger", " Sadness ": "sadness", "marah": "anger", "HAPPY": "happy", "love": "love", "takut": "fear"} {
		if got, ok := MapEmotionLabel(in); !ok || got != want {
			t.Errorf("MapEmotionLabel(%q) = %q, %v; ingin %q", in, got, ok, want)
		}
	}
	if _, ok := MapEmotionLabel("surprise"); ok {
		t.Error("surprise bukan kelas EmoT")
	}
	for _, l := range EmotionLabels {
		if got, ok := MapEmotionLabel(l); !ok || got != l {
			t.Errorf("label kanonis %q tidak dipetakan ke dirinya", l)
		}
	}
}

func TestChooseSentimentModel(t *testing.T) {
	log := slog.New(slog.DiscardHandler)

	// tanpa folder multihead → baseline w11wo, emosi belum tersedia
	kosong := t.TempDir()
	c := ChooseSentimentModel(kosong, "", "", log)
	if c.Multihead != nil || c.ModelID != SentimentModelID || c.ModelVersion != SentimentModelVersion ||
		c.Path != filepath.Join(kosong, "onnx", "indonesian-roberta-sentiment") {
		t.Fatalf("tanpa multihead: %+v", c)
	}
	if c := ChooseSentimentModel(kosong, "", "/models/lain", log); c.Path != "/models/lain" {
		t.Fatalf("override baseline diabaikan: %+v", c)
	}

	// folder multihead ada → dipakai, model_id/versi dari heads.json
	models := modelsDenganMultihead(t)
	c = ChooseSentimentModel(models, "", "", log)
	if c.Multihead == nil || c.Path != nlp.MultiheadDir(models) || c.ModelID != nlp.MultiheadModelID ||
		c.ModelVersion != "uji-20261202-000000000000" {
		t.Fatalf("dengan multihead: %+v", c)
	}
	// override folder eksplisit
	if c := ChooseSentimentModel(kosong, nlp.MultiheadDir(models), "", log); c.Multihead == nil {
		t.Fatal("override folder multihead tidak dipakai")
	}
	// dimatikan eksplisit
	if c := ChooseSentimentModel(models, "OFF", "", log); c.Multihead != nil || c.ModelID != SentimentModelID {
		t.Fatalf("off: %+v", c)
	}
	// folder rusak (onnx hilang) → baseline, bukan galat fatal
	if err := os.Remove(filepath.Join(nlp.MultiheadDir(models), "model.onnx")); err != nil {
		t.Fatal(err)
	}
	if c := ChooseSentimentModel(models, "", "", log); c.Multihead != nil || c.ModelID != SentimentModelID {
		t.Fatalf("rusak: %+v", c)
	}
}

// fakeHeads classifier multihead tiruan: sentimen seperti fakeClassifier, emosi dari kata kunci.
type fakeHeads struct {
	fakeClassifier
	spec     *nlp.MultiheadSpec
	emoAsing bool // kembalikan label emosi di luar EmoT
	heads    int
}

func (f *fakeHeads) Spec() *nlp.MultiheadSpec { return f.spec }

func (f *fakeHeads) ClassifyHeads(texts []string) ([]map[string]nlp.Label, error) {
	f.heads++
	sent, err := f.fakeClassifier.ClassifyBatch(texts)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]nlp.Label, len(texts))
	for i, s := range texts {
		emo := nlp.Label{Label: "happy", Score: 0.6}
		switch {
		case f.emoAsing:
			emo.Label = "surprise"
		case strings.Contains(s, "buruk"):
			emo = nlp.Label{Label: "anger", Score: 0.75}
		case strings.Contains(s, "lutut"):
			emo = nlp.Label{Label: "fear", Score: 0.55}
		}
		out[i] = map[string]nlp.Label{nlp.HeadSentiment: sent[i], nlp.HeadEmotion: emo}
	}
	return out, nil
}

func TestClassifyAll(t *testing.T) {
	// classifier biasa: heads nil (tidak ada emosi)
	l, h, err := classifyAll(&fakeClassifier{}, []string{"bagus"})
	if err != nil || h != nil || len(l) != 1 || l[0].Label != "positive" {
		t.Fatalf("biasa: %v %v %v", l, h, err)
	}
	f := &fakeHeads{}
	l, h, err = classifyAll(f, []string{"buruk", "air selutut"})
	if err != nil || len(h) != 2 || l[0].Label != "negative" || h[0][nlp.HeadEmotion].Label != "anger" || f.heads != 1 || f.calls != 1 {
		t.Fatalf("multihead: %v %v %v (heads %d, calls %d)", l, h, err, f.heads, f.calls)
	}
}

func TestSentimentProcessorMultiheadDB(t *testing.T) {
	u := testpg.Start(t)
	ctx := context.Background()
	pool, err := store.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := MigrateRiver(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	ins := func(id, text string) int64 {
		var pk int64
		if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, text, text_norm, collector)
			VALUES ('news', $1, $1, $1, $2, lower($2), 'gdelt') RETURNING post_pk`, "https://x.test/"+id, text).Scan(&pk); err != nil {
			t.Fatal(err)
		}
		return pk
	}
	pPos := ins("a", "penanganan bagus")
	pNeg := ins("b", "pelayanan buruk sekali")
	pNeu := ins("c", "air setinggi lutut")
	pBaru := ins("d", "belum dilabeli")

	spec, err := nlp.DetectMultihead(filepath.Join(fixtureModels, nlp.MultiheadDirName))
	if err != nil {
		t.Fatal(err)
	}
	fh := &fakeHeads{spec: spec}
	p := &SentimentProcessor{
		DB: pool, Log: slog.New(slog.DiscardHandler),
		NewClassifier: func(context.Context) (nlp.Classifier, error) { return fh, nil },
		ModelID:       spec.ModelID, ModelVersion: spec.ModelVersion,
	}
	args := SentimentArgs{PostPKs: []int64{pPos, pNeg, pNeu}}
	res, err := p.Process(ctx, args)
	if err != nil {
		t.Fatal(err)
	}
	if res.Labeled != 3 || res.Emotions != 3 || res.EmotionCounts["anger"] != 1 || res.EmotionCounts["fear"] != 1 || res.EmotionCounts["happy"] != 1 {
		t.Fatalf("hasil %+v", res)
	}
	if fh.heads != 1 {
		t.Fatalf("ClassifyHeads dipanggil %d×, ingin 1 (satu pass)", fh.heads)
	}
	type row struct{ task, label, mid, mv string }
	rows, err := pool.Query(ctx, `SELECT post_pk, task, label, model_id, model_version FROM labels ORDER BY post_pk, task`)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64][]row{}
	for rows.Next() {
		var pk int64
		var r row
		if err := rows.Scan(&pk, &r.task, &r.label, &r.mid, &r.mv); err != nil {
			t.Fatal(err)
		}
		if r.mid != nlp.MultiheadModelID || r.mv != spec.ModelVersion {
			t.Fatalf("model label %+v", r)
		}
		got[pk] = append(got[pk], r)
	}
	rows.Close()
	if len(got[pNeg]) != 2 || got[pNeg][0].task != EmotionTask || got[pNeg][0].label != "anger" ||
		got[pNeg][1].task != SentimentTask || got[pNeg][1].label != "neg" || len(got) != 3 {
		t.Fatalf("labels %+v", got)
	}

	// idempoten: ulang → tetap 6 baris
	if _, err := p.Process(ctx, args); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM labels`).Scan(&n); err != nil || n != 6 {
		t.Fatalf("idempoten: %d baris, %v", n, err)
	}

	// post berlabel multihead tidak di-enqueue ulang; post baru tetap
	todo, err := UnlabeledSentiment(ctx, pool, []int64{pPos, pNeg, pBaru})
	if err != nil {
		t.Fatal(err)
	}
	if len(todo) != 1 || todo[0] != pBaru {
		t.Fatalf("UnlabeledSentiment = %v, ingin [%d]", todo, pBaru)
	}

	// label emosi asing dilewati (bukan galat), sentimen tetap ditulis
	fh.emoAsing = true
	res, err = p.Process(ctx, SentimentArgs{PostPKs: []int64{pBaru}})
	if err != nil || res.Labeled != 1 || res.Emotions != 0 {
		t.Fatalf("emosi asing: %+v %v", res, err)
	}

	// classifier baseline (tanpa head): tidak ada label emosi, model baseline
	p2 := &SentimentProcessor{DB: pool, Log: slog.New(slog.DiscardHandler),
		NewClassifier: func(context.Context) (nlp.Classifier, error) { return &fakeClassifier{}, nil }}
	pLain := ins("e", "kabar bagus")
	if res, err := p2.Process(ctx, SentimentArgs{PostPKs: []int64{pLain}}); err != nil || res.Emotions != 0 || res.Labeled != 1 {
		t.Fatalf("baseline: %+v %v", res, err)
	}
	var mid string
	if err := pool.QueryRow(ctx, `SELECT model_id FROM labels WHERE post_pk = $1 AND task = 'sentiment'`, pLain).Scan(&mid); err != nil || mid != SentimentModelID {
		t.Fatalf("baseline model_id %q %v", mid, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM labels WHERE post_pk = $1 AND task = 'emotion'`, pLain).Scan(&n); err != nil || n != 0 {
		t.Fatalf("baseline menulis emosi: %d %v", n, err)
	}

	// post berlabel baseline saja: tidak di-enqueue selama model multihead belum terpasang, di-enqueue
	// ulang (untuk emosi) setelah terpasang; post berlabel multihead tetap tidak.
	if todo, err := UnlabeledSentimentFor(ctx, pool, []int64{pLain, pPos}, false); err != nil || len(todo) != 0 {
		t.Fatalf("tanpa multihead: %v %v", todo, err)
	}
	if todo, err := UnlabeledSentimentFor(ctx, pool, []int64{pLain, pPos}, true); err != nil || len(todo) != 1 || todo[0] != pLain {
		t.Fatalf("dengan multihead: %v %v, ingin [%d]", todo, err, pLain)
	}
}

func TestMultiheadInstalled(t *testing.T) {
	if multiheadInstalled("") {
		t.Fatal("modelsDir kosong dianggap terpasang")
	}
	if multiheadInstalled(t.TempDir()) {
		t.Fatal("folder tanpa model dianggap terpasang")
	}
	models := modelsDenganMultihead(t)
	if !multiheadInstalled(models) {
		t.Fatal("fixture lengkap tidak terdeteksi")
	}
	// cache per folder: folder lain dicek ulang, bukan memakai hasil folder sebelumnya
	if multiheadInstalled(t.TempDir()) {
		t.Fatal("cache bocor antar-folder")
	}
}

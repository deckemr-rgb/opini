package nlp

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixtureMultihead folder tiruan lengkap (heads.json + config.json + model.onnx/tokenizer.json tiruan).
const fixtureMultihead = "../../testdata/multihead/" + MultiheadDirName

// salinFixture menyalin fixture ke folder sementara agar kasus negatif bisa mengubahnya.
func salinFixture(t *testing.T) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), MultiheadDirName)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	ents, err := os.ReadDir(fixtureMultihead)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join(fixtureMultihead, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dst
}

func TestMultiheadDir(t *testing.T) {
	got := MultiheadDir(filepath.Join("E:", "opini-data", "models"))
	want := filepath.Join("E:", "opini-data", "models", "onnx", "indobertweet-multihead")
	if got != want {
		t.Fatalf("MultiheadDir = %q, ingin %q", got, want)
	}
}

func TestDetectMultiheadLengkap(t *testing.T) {
	s, err := DetectMultihead(fixtureMultihead)
	if err != nil {
		t.Fatalf("fixture lengkap ditolak: %v", err)
	}
	if s.ModelID != MultiheadModelID || s.ModelVersion == "" || s.OnnxFile != "model.onnx" || s.Dir != fixtureMultihead {
		t.Fatalf("spec tidak sesuai: %+v", s)
	}
	if s.NumLabels() != 8 || s.Head(HeadSentiment) == nil || s.Head(HeadEmotion) == nil || s.Head("stance") != nil {
		t.Fatalf("head tidak sesuai: %+v", s.Heads)
	}
}

func TestDetectMultiheadTidakAda(t *testing.T) {
	for name, dir := range map[string]string{
		"kosong":      "",
		"tidak ada":   filepath.Join(t.TempDir(), "tidak-ada"),
		"tanpa heads": t.TempDir(), // folder ada tetapi belum disalin (heads.json tidak ada)
	} {
		_, err := DetectMultihead(dir)
		if !errors.Is(err, ErrMultiheadTidakAda) || errors.Is(err, ErrMultiheadRusak) {
			t.Errorf("%s: ingin ErrMultiheadTidakAda, dapat %v", name, err)
		}
	}
}

func TestDetectMultiheadRusak(t *testing.T) {
	ubah := map[string]func(dir string) error{
		"onnx hilang":      func(d string) error { return os.Remove(filepath.Join(d, "model.onnx")) },
		"tokenizer hilang": func(d string) error { return os.Remove(filepath.Join(d, "tokenizer.json")) },
		"onnx kosong":      func(d string) error { return os.WriteFile(filepath.Join(d, "model.onnx"), nil, 0o644) },
		"heads bukan json": func(d string) error { return os.WriteFile(filepath.Join(d, "heads.json"), []byte("{"), 0o644) },
		"id2label salah urut": func(d string) error {
			p := filepath.Join(d, "config.json")
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			s := strings.Replace(string(b), `"0": "sentiment:positive", "1": "sentiment:neutral"`, `"0": "sentiment:neutral", "1": "sentiment:positive"`, 1)
			return os.WriteFile(p, []byte(s), 0o644)
		},
		"tanpa head emosi": func(d string) error {
			return gantiHeads(d, func(m map[string]any) { m["heads"] = m["heads"].([]any)[:1] })
		},
		"format lain":   func(d string) error { return gantiHeads(d, func(m map[string]any) { m["format"] = "lain/9" }) },
		"model_id lain": func(d string) error { return gantiHeads(d, func(m map[string]any) { m["model_id"] = "x/y" }) },
		"versi kosong":  func(d string) error { return gantiHeads(d, func(m map[string]any) { m["model_version"] = " " }) },
		"onnx path": func(d string) error {
			return gantiHeads(d, func(m map[string]any) { m["onnx_file"] = "../model.onnx" })
		},
		"normalisasi asing": func(d string) error {
			return gantiHeads(d, func(m map[string]any) { m["normalize"] = "lain" })
		},
	}
	for name, f := range ubah {
		dir := salinFixture(t)
		if err := f(dir); err != nil {
			t.Fatal(err)
		}
		if _, err := DetectMultihead(dir); !errors.Is(err, ErrMultiheadRusak) {
			t.Errorf("%s: ingin ErrMultiheadRusak, dapat %v", name, err)
		}
	}
	// bukan folder
	f := filepath.Join(t.TempDir(), "berkas")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := DetectMultihead(f); !errors.Is(err, ErrMultiheadRusak) {
		t.Errorf("berkas: ingin ErrMultiheadRusak, dapat %v", err)
	}
}

func gantiHeads(dir string, f func(map[string]any)) error {
	p := filepath.Join(dir, "heads.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	f(m)
	b, err = json.Marshal(m)
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}

func softmax(x []float64) []float32 {
	mx := x[0]
	for _, v := range x {
		mx = math.Max(mx, v)
	}
	var s float64
	for _, v := range x {
		s += math.Exp(v - mx)
	}
	out := make([]float32, len(x))
	for i, v := range x {
		out[i] = float32(math.Exp(v-mx) / s)
	}
	return out
}

// TestSplitHeadsSamaDenganSoftmaxPerHead: normalisasi ulang irisan softmax global = softmax per head.
func TestSplitHeadsSamaDenganSoftmaxPerHead(t *testing.T) {
	s, err := DetectMultihead(fixtureMultihead)
	if err != nil {
		t.Fatal(err)
	}
	logits := []float64{-1.2, 0.3, 2.5, 4.0, -3.0, 1.0, 0.5, 3.9}
	got, err := s.SplitHeads(softmax(logits))
	if err != nil {
		t.Fatal(err)
	}
	sent := softmax(logits[:3])
	emo := softmax(logits[3:])
	if l := got[HeadSentiment]; l.Label != "negative" || math.Abs(float64(l.Score-sent[2])) > 1e-5 {
		t.Fatalf("sentimen = %+v, ingin negative %.5f", l, sent[2])
	}
	if l := got[HeadEmotion]; l.Label != "anger" || math.Abs(float64(l.Score-emo[0])) > 1e-5 {
		t.Fatalf("emosi = %+v, ingin anger %.5f", l, emo[0])
	}
	if _, err := s.SplitHeads(softmax(logits[:7])); err == nil {
		t.Fatal("panjang salah seharusnya galat")
	}
	nol := make([]float32, 8)
	nol[0] = 1
	if _, err := s.SplitHeads(nol); err == nil {
		t.Fatal("head emosi nol semua seharusnya galat")
	}
	nan := softmax(logits)
	nan[5] = float32(math.NaN())
	if _, err := s.SplitHeads(nan); err == nil {
		t.Fatal("NaN seharusnya galat")
	}
}

// TestNormalizeTweetKasusBersama memakai kasus yang sama dengan sel verifikasi notebook
// (ml/testdata/normalize_cases.json, dicek juga oleh ml/check_notebook.py).
func TestNormalizeTweetKasusBersama(t *testing.T) {
	b, err := os.ReadFile("../../ml/testdata/normalize_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ In, Out string }
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 5 {
		t.Fatalf("kasus terlalu sedikit: %d", len(cases))
	}
	for _, c := range cases {
		if got := NormalizeTweet(c.In); got != c.Out {
			t.Errorf("NormalizeTweet(%q) = %q, ingin %q", c.In, got, c.Out)
		}
	}
}

func TestStubMultiheadButuhGPU(t *testing.T) {
	if Available {
		t.Skip("build gpu")
	}
	s, err := DetectMultihead(fixtureMultihead)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewMultihead(context.Background(), Options{}, s); !errors.Is(err, ErrButuhBuildGPU) {
		t.Fatalf("ingin ErrButuhBuildGPU, dapat %v", err)
	}
}

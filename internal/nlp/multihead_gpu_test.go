//go:build gpu

package nlp

import (
	"context"
	"os"
	"testing"
)

// TestMultiheadSmoke memuat folder multihead nyata (OPINI_MULTIHEAD_SMOKE_DIR, mis. model ONNX tiruan kecil
// + tokenizer.json IndoBERTweet) lewat hugot/ORT di CPU dan memastikan setiap teks mendapat label untuk
// kedua head dengan skor per head ternormalisasi. Dilewati bila variabel tidak diisi.
func TestMultiheadSmoke(t *testing.T) {
	dir := os.Getenv("OPINI_MULTIHEAD_SMOKE_DIR")
	if dir == "" {
		t.Skip("OPINI_MULTIHEAD_SMOKE_DIR kosong")
	}
	spec, err := DetectMultihead(dir)
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewMultihead(context.Background(), Options{Device: DeviceCPU, OrtLibPath: os.Getenv("OPINI_ORT_LIB"), MaxTokens: 128}, spec)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	texts := []string{"Pelayanan BPJS lambat, kecewa! @bpjs https://t.co/x", "alhamdulillah banjir surut", "ok"}
	hs, err := c.ClassifyHeads(texts)
	if err != nil {
		t.Fatal(err)
	}
	if len(hs) != len(texts) {
		t.Fatalf("%d hasil", len(hs))
	}
	for i, h := range hs {
		for _, head := range spec.Heads {
			l, ok := h[head.Task]
			if !ok || l.Label == "" || l.Score <= 0 || l.Score > 1.0001 {
				t.Fatalf("teks %d head %s: %+v", i, head.Task, l)
			}
		}
		t.Logf("%q -> %+v", texts[i], h)
	}
	ls, err := c.ClassifyBatch(texts)
	if err != nil || len(ls) != len(texts) || ls[0] != hs[0][HeadSentiment] {
		t.Fatalf("ClassifyBatch %v %v", ls, err)
	}
}

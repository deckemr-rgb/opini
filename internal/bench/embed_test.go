package bench

import (
	"errors"
	"hash/fnv"
	"math"
	"strings"
	"testing"
)

// fakeEmbed: bag-of-words ter-hash 1024 dimensi, dinormalisasi L2. Kata yang sama → arah mirip.
func fakeEmbed(texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, t := range texts {
		t = strings.TrimPrefix(strings.TrimPrefix(t, queryPrefix), passagePrefix)
		v := make([]float32, 1024)
		for _, w := range strings.Fields(strings.ToLower(t)) {
			h := fnv.New32a()
			_, _ = h.Write([]byte(strings.Trim(w, ".,!?")))
			v[h.Sum32()%1024]++
		}
		n := float32(L2Norm(v))
		for k := range v {
			v[k] /= n
		}
		out[i] = v
	}
	return out, nil
}

func TestCosine(t *testing.T) {
	c, err := Cosine([]float32{1, 2, 3}, []float32{2, 4, 6})
	if err != nil || math.Abs(c-1) > 1e-12 {
		t.Fatalf("searah: %v %v", c, err)
	}
	c, err = Cosine([]float32{1, 0}, []float32{0, 5})
	if err != nil || c != 0 {
		t.Fatalf("ortogonal: %v %v", c, err)
	}
	if _, err := Cosine([]float32{1}, []float32{1, 2}); err == nil {
		t.Fatal("dimensi beda seharusnya galat")
	}
	if _, err := Cosine([]float32{0, 0}, []float32{1, 2}); err == nil {
		t.Fatal("vektor nol seharusnya galat")
	}
}

func TestCheckRelevance(t *testing.T) {
	res, err := CheckRelevance(fakeEmbed, SanityPairs)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 3 {
		t.Fatalf("ingin 3 pasangan, dapat %d", len(res))
	}
	for _, r := range res {
		if !r.Pass || r.CosRelevant <= r.CosIrrelev {
			t.Fatalf("pasangan %q tidak lulus: %+v", r.Query, r)
		}
	}
	// embedder yang mengembalikan vektor sama untuk semua teks → relevan == tidak relevan → gagal.
	same := func(texts []string) ([][]float32, error) {
		out := make([][]float32, len(texts))
		for i := range out {
			out[i] = []float32{1, 0}
		}
		return out, nil
	}
	res, err = CheckRelevance(same, SanityPairs)
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Pass {
		t.Fatal("vektor identik seharusnya tidak lulus")
	}
	// jumlah vektor salah → galat
	short := func(texts []string) ([][]float32, error) { return [][]float32{{1}}, nil }
	if _, err := CheckRelevance(short, SanityPairs); err == nil {
		t.Fatal("jumlah vektor salah seharusnya galat")
	}
	boom := errors.New("boom")
	if _, err := CheckRelevance(func([]string) ([][]float32, error) { return nil, boom }, SanityPairs); !errors.Is(err, boom) {
		t.Fatalf("galat embedder tidak diteruskan: %v", err)
	}
}

func TestCompareVecs(t *testing.T) {
	want := [][]float32{{1, 0, 0}, {0.6, 0.8, 0}, {0, 0, 1}}
	r, err := compareVecs(want, want, 1e-3)
	if err != nil || !r.Pass || r.MaxAbsDiff != 0 || math.Abs(r.MinSelfCos-1) > 1e-12 || r.MaxPairCosDiff != 0 {
		t.Fatalf("identik: %+v %v", r, err)
	}
	// gangguan kecil (< tol) lulus
	small := [][]float32{{1, 1e-4, 0}, {0.6, 0.8, 0}, {0, 0, 1}}
	if r, _ := compareVecs(small, want, 1e-3); !r.Pass {
		t.Fatalf("gangguan kecil seharusnya lulus: %+v", r)
	}
	// gangguan besar gagal
	big := [][]float32{{1, 0.2, 0}, {0.6, 0.8, 0}, {0, 0, 1}}
	if r, _ := compareVecs(big, want, 1e-3); r.Pass {
		t.Fatalf("gangguan besar seharusnya gagal: %+v", r)
	}
	if _, err := compareVecs(want[:2], want, 1e-3); err == nil {
		t.Fatal("jumlah beda seharusnya galat")
	}
	if _, err := compareVecs([][]float32{{1}, {1}, {1}}, want, 1e-3); err == nil {
		t.Fatal("dimensi beda seharusnya galat")
	}
}

func TestDefaultReference(t *testing.T) {
	ref, err := DefaultReference()
	if err != nil {
		t.Fatal(err)
	}
	if len(ref.Texts) != 3 || len(ref.Embeddings[0]) != 384 {
		t.Fatalf("referensi: %d teks, dim %d", len(ref.Texts), len(ref.Embeddings[0]))
	}
	if ref.Revision == "" || ref.Model != "intfloat/multilingual-e5-small" {
		t.Fatalf("metadata referensi: %q @ %q", ref.Model, ref.Revision)
	}
	for i, v := range ref.Embeddings {
		if d := math.Abs(L2Norm(v) - 1); d > 1e-5 {
			t.Fatalf("embedding referensi ke-%d tidak ternormalisasi: dev %g", i, d)
		}
		if !strings.HasPrefix(ref.Texts[i], queryPrefix) && !strings.HasPrefix(ref.Texts[i], passagePrefix) {
			t.Fatalf("teks referensi ke-%d tanpa prefiks e5: %q", i, ref.Texts[i])
		}
	}
}

func TestParseReferenceInvalid(t *testing.T) {
	for _, s := range []string{`{`, `{"texts":["a"],"embeddings":[]}`, `{"texts":["a","b"],"embeddings":[[1],[1,2]]}`} {
		if _, err := ParseReference([]byte(s)); err == nil {
			t.Fatalf("seharusnya galat: %s", s)
		}
	}
}

func TestSanity(t *testing.T) {
	texts := []string{"query: banjir", "passage: banjir di kota", "passage: harga beras"}
	embs, _ := fakeEmbed(texts)
	ref := Reference{Model: "palsu", Texts: texts, Embeddings: embs}
	res, err := Sanity(fakeEmbed, ref, 1e-3, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Pass || res.Dim != 1024 || res.MaxNormDev > 1e-6 || len(res.Pairs) != 3 || !res.Ref.Pass {
		t.Fatalf("sanity palsu seharusnya lulus: %+v", res)
	}
	if res, _ := Sanity(fakeEmbed, ref, 1e-3, 384); res.Pass {
		t.Fatal("dimensi salah seharusnya tidak lulus")
	}
	// embedder tanpa normalisasi L2 → gagal
	unnorm := func(texts []string) ([][]float32, error) {
		v, err := fakeEmbed(texts)
		for _, x := range v {
			for k := range x {
				x[k] *= 2
			}
		}
		return v, err
	}
	if res, _ := Sanity(unnorm, ref, 1e-3, 0); res.Pass {
		t.Fatalf("tanpa normalisasi seharusnya tidak lulus: %+v", res)
	}
}

func TestPassagePrefix(t *testing.T) {
	in := []string{"a", "b"}
	out := PassagePrefix(in)
	if out[0] != "passage: a" || out[1] != "passage: b" || in[0] != "a" {
		t.Fatalf("%q %q", out, in)
	}
}

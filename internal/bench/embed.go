package bench

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

// EmbedFunc menghitung embedding untuk batch teks (teks sudah berprefiks bila perlu).
type EmbedFunc func(texts []string) ([][]float32, error)

// Prefiks e5 (duplikat konstanta nlp agar paket bench tetap bebas dependensi).
const (
	queryPrefix   = "query: "
	passagePrefix = "passage: "
)

// SanityPair adalah satu kueri dengan passage relevan dan tidak relevan (tanpa prefiks).
type SanityPair struct {
	Query      string `json:"query"`
	Relevant   string `json:"relevant"`
	Irrelevant string `json:"irrelevant"`
}

// SanityPairs: 3 pasangan kalimat Indonesia untuk uji retrieval e5.
var SanityPairs = []SanityPair{
	{
		Query:      "banjir di Jakarta",
		Relevant:   "Hujan deras sejak semalam membuat sejumlah ruas jalan di Jakarta Timur tergenang hingga 50 sentimeter.",
		Irrelevant: "Timnas Indonesia menang 2-0 atas Vietnam dalam laga kualifikasi Piala Dunia tadi malam.",
	},
	{
		Query:      "harga beras naik",
		Relevant:   "Pedagang di pasar tradisional mengeluhkan harga beras medium yang terus merangkak naik sepekan terakhir.",
		Irrelevant: "Pemerintah meresmikan jalur kereta cepat baru yang menghubungkan dua kota besar di Jawa.",
	},
	{
		Query:      "keluhan layanan BPJS Kesehatan",
		Relevant:   "Banyak pasien mengaku harus antre berjam-jam di rumah sakit karena sistem rujukan BPJS sering error.",
		Irrelevant: "Festival kuliner nusantara di Bandung menghadirkan lebih dari seratus stan makanan khas daerah.",
	},
}

// PairResult adalah hasil satu pasangan sanity check.
type PairResult struct {
	Query       string  `json:"query"`
	CosRelevant float64 `json:"cos_relevant"`
	CosIrrelev  float64 `json:"cos_irrelevant"`
	Pass        bool    `json:"pass"`
}

// CheckRelevance memeriksa cosine(query, relevan) > cosine(query, tidak relevan) untuk setiap pasangan.
// Prefiks e5 ditambahkan di sini. Semua teks diproses dalam satu batch.
func CheckRelevance(f EmbedFunc, pairs []SanityPair) ([]PairResult, error) {
	if len(pairs) == 0 {
		return nil, errors.New("bench: pasangan sanity kosong")
	}
	texts := make([]string, 0, 3*len(pairs))
	for _, p := range pairs {
		texts = append(texts, queryPrefix+p.Query, passagePrefix+p.Relevant, passagePrefix+p.Irrelevant)
	}
	vecs, err := f(texts)
	if err != nil {
		return nil, fmt.Errorf("bench: embedding sanity: %w", err)
	}
	if len(vecs) != len(texts) {
		return nil, fmt.Errorf("bench: embedding sanity %d vektor, ingin %d", len(vecs), len(texts))
	}
	out := make([]PairResult, len(pairs))
	for i, p := range pairs {
		q, r, n := vecs[3*i], vecs[3*i+1], vecs[3*i+2]
		cr, err := Cosine(q, r)
		if err != nil {
			return nil, err
		}
		cn, err := Cosine(q, n)
		if err != nil {
			return nil, err
		}
		out[i] = PairResult{Query: p.Query, CosRelevant: cr, CosIrrelev: cn, Pass: cr > cn}
	}
	return out, nil
}

// Reference adalah embedding referensi Python (ml/e5_reference.py). Teks sudah berprefiks.
type Reference struct {
	Model      string      `json:"model"`
	Revision   string      `json:"revision"`
	Generator  string      `json:"generator"`
	Texts      []string    `json:"texts"`
	Embeddings [][]float32 `json:"embeddings"`
}

//go:embed e5ref/reference.json
var e5Reference []byte

// DefaultReference mengembalikan referensi e5-small yang disematkan.
func DefaultReference() (Reference, error) { return ParseReference(e5Reference) }

// ParseReference membaca dan memvalidasi JSON referensi.
func ParseReference(b []byte) (Reference, error) {
	var r Reference
	if err := json.Unmarshal(b, &r); err != nil {
		return r, fmt.Errorf("bench: baca referensi: %w", err)
	}
	if len(r.Texts) == 0 || len(r.Texts) != len(r.Embeddings) {
		return r, fmt.Errorf("bench: referensi %d teks vs %d embedding", len(r.Texts), len(r.Embeddings))
	}
	dim := len(r.Embeddings[0])
	for i, v := range r.Embeddings {
		if len(v) == 0 || len(v) != dim {
			return r, fmt.Errorf("bench: referensi embedding ke-%d berdimensi %d, ingin %d", i, len(v), dim)
		}
	}
	return r, nil
}

// RefResult membandingkan embedding Go dengan referensi Python.
type RefResult struct {
	Texts int `json:"texts"`
	Dim   int `json:"dim"`
	// MinSelfCos = min_i cos(go_i, py_i): 1 berarti vektor identik arah.
	MinSelfCos float64 `json:"min_self_cos"`
	// MaxAbsDiff = selisih elemen terbesar |go - py| di seluruh vektor.
	MaxAbsDiff float64 `json:"max_abs_diff"`
	// MaxPairCosDiff = max_{i<j} |cos(go_i, go_j) - cos(py_i, py_j)|.
	MaxPairCosDiff float64 `json:"max_pair_cos_diff"`
	Tol            float64 `json:"tol"`
	Pass           bool    `json:"pass"`
}

// CompareReference menghitung embedding untuk teks referensi lalu membandingkan dengan nilai Python.
// Lulus bila 1-MinSelfCos < tol dan MaxPairCosDiff < tol.
func CompareReference(f EmbedFunc, ref Reference, tol float64) (RefResult, error) {
	vecs, err := f(ref.Texts)
	if err != nil {
		return RefResult{}, fmt.Errorf("bench: embedding referensi: %w", err)
	}
	return compareVecs(vecs, ref.Embeddings, tol)
}

func compareVecs(got, want [][]float32, tol float64) (RefResult, error) {
	if len(got) != len(want) || len(want) == 0 {
		return RefResult{}, fmt.Errorf("bench: %d vektor Go vs %d referensi", len(got), len(want))
	}
	res := RefResult{Texts: len(want), Dim: len(want[0]), MinSelfCos: math.Inf(1), Tol: tol}
	for i := range want {
		if len(got[i]) != len(want[i]) {
			return RefResult{}, fmt.Errorf("bench: dimensi Go %d vs referensi %d (teks ke-%d)", len(got[i]), len(want[i]), i)
		}
		c, err := Cosine(got[i], want[i])
		if err != nil {
			return RefResult{}, err
		}
		res.MinSelfCos = math.Min(res.MinSelfCos, c)
		for k := range want[i] {
			res.MaxAbsDiff = math.Max(res.MaxAbsDiff, math.Abs(float64(got[i][k])-float64(want[i][k])))
		}
		for j := i + 1; j < len(want); j++ {
			cg, err := Cosine(got[i], got[j])
			if err != nil {
				return RefResult{}, err
			}
			cw, err := Cosine(want[i], want[j])
			if err != nil {
				return RefResult{}, err
			}
			res.MaxPairCosDiff = math.Max(res.MaxPairCosDiff, math.Abs(cg-cw))
		}
	}
	res.Pass = 1-res.MinSelfCos < tol && res.MaxPairCosDiff < tol
	return res, nil
}

// Cosine menghitung kemiripan cosine dua vektor (float64 untuk akumulasi).
func Cosine(a, b []float32) (float64, error) {
	if len(a) != len(b) || len(a) == 0 {
		return 0, fmt.Errorf("bench: cosine dimensi %d vs %d", len(a), len(b))
	}
	var dot, na, nb float64
	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		dot += x * y
		na += x * x
		nb += y * y
	}
	if na == 0 || nb == 0 {
		return 0, errors.New("bench: cosine vektor nol")
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb)), nil
}

// L2Norm mengembalikan panjang Euclid vektor (untuk memeriksa normalisasi).
func L2Norm(v []float32) float64 {
	var s float64
	for _, x := range v {
		s += float64(x) * float64(x)
	}
	return math.Sqrt(s)
}

// SanityResult menggabungkan seluruh sanity check embedding.
type SanityResult struct {
	Dim        int          `json:"dim"`
	MaxNormDev float64      `json:"max_norm_dev"` // max |‖v‖₂ - 1| atas embedding sanity (cek normalisasi L2)
	Pairs      []PairResult `json:"pairs"`
	Ref        RefResult    `json:"ref"`
	Pass       bool         `json:"pass"`
}

// Sanity menjalankan uji relevansi (SanityPairs), cek normalisasi L2, dan perbandingan referensi.
// wantDim 0 = dimensi tidak diperiksa.
func Sanity(f EmbedFunc, ref Reference, tol float64, wantDim int) (SanityResult, error) {
	var res SanityResult
	var vecs [][]float32
	rec := func(texts []string) ([][]float32, error) {
		v, err := f(texts)
		vecs = append(vecs, v...)
		return v, err
	}
	pairs, err := CheckRelevance(rec, SanityPairs)
	if err != nil {
		return res, err
	}
	rr, err := CompareReference(rec, ref, tol)
	if err != nil {
		return res, err
	}
	res.Pairs, res.Ref, res.Dim = pairs, rr, len(vecs[0])
	for _, v := range vecs {
		res.MaxNormDev = math.Max(res.MaxNormDev, math.Abs(L2Norm(v)-1))
	}
	res.Pass = rr.Pass && res.MaxNormDev < tol && (wantDim == 0 || res.Dim == wantDim)
	for _, p := range pairs {
		res.Pass = res.Pass && p.Pass
	}
	return res, nil
}

// EmbedResult adalah hasil `opini bench embed`.
type EmbedResult struct {
	EncoderResult
	SanityResult
}

// PassagePrefix menambahkan prefiks "passage: " ke setiap teks (salinan baru).
func PassagePrefix(texts []string) []string {
	out := make([]string, len(texts))
	for i, t := range texts {
		out[i] = passagePrefix + t
	}
	return out
}

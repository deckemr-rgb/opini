// Package isu: topik BERTopic → isu (PROMPT M4, KONSEP §7 langkah 8).
//
// Alur: `opini isu fit` mengekspor sampel post ber-embedding e5 (M3) → ml/bertopic_fit.py (uv) →
// hasil (centroid + label) diimpor ke topic_runs/topics, satu isu per topik. Post lain/baru
// ditugaskan ke CENTROID terdekat (cosine) di Go — deterministik, tanpa GPU — oleh loop latar di
// worker (assign.go). Peneliti mengurasi isu (gabung/ubah nama/sembunyikan) dan setiap perubahan
// tercatat di audit_log (curate.go).
package isu

import (
	"errors"
	"fmt"
	"math"
	"sort"
)

// Outlier topic_id untuk post yang tidak cukup mirip dengan centroid mana pun (setara BERTopic -1).
const Outlier = -1

// AssignMethod nilai topic_runs.assign_method.
const AssignMethod = "centroid_cosine"

// Centroid satu topik: vektor di ruang embedding e5 (tidak harus ter-normalisasi) + ambang.
type Centroid struct {
	TopicID int
	Vec     []float32
	// MinSim ambang kemiripan cosine; di bawahnya post dianggap outlier. 0 = tanpa ambang.
	MinSim float32
}

// Assigner penugasan centroid terdekat. Aman dipakai bersamaan (hanya baca setelah dibuat).
type Assigner struct {
	ids  []int
	mins []float64
	mat  [][]float64 // centroid ter-normalisasi L2, urut TopicID naik
	dim  int
}

// NewAssigner memvalidasi & menormalisasi centroid. Urutan masukan tidak berpengaruh.
func NewAssigner(cs []Centroid) (*Assigner, error) {
	if len(cs) == 0 {
		return nil, errors.New("isu: tidak ada centroid")
	}
	sorted := make([]Centroid, len(cs))
	copy(sorted, cs)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].TopicID < sorted[j].TopicID })
	a := &Assigner{dim: len(sorted[0].Vec)}
	if a.dim == 0 {
		return nil, errors.New("isu: centroid berdimensi 0")
	}
	for i, c := range sorted {
		if c.TopicID < 0 {
			return nil, fmt.Errorf("isu: topic_id %d tidak valid (outlier bukan centroid)", c.TopicID)
		}
		if i > 0 && sorted[i-1].TopicID == c.TopicID {
			return nil, fmt.Errorf("isu: topic_id %d ganda", c.TopicID)
		}
		if len(c.Vec) != a.dim {
			return nil, fmt.Errorf("isu: dimensi centroid %d = %d, harus %d", c.TopicID, len(c.Vec), a.dim)
		}
		n, ok := normalize(c.Vec)
		if !ok {
			return nil, fmt.Errorf("isu: centroid %d bernorma nol/tidak hingga", c.TopicID)
		}
		a.ids = append(a.ids, c.TopicID)
		a.mins = append(a.mins, float64(c.MinSim))
		a.mat = append(a.mat, n)
	}
	return a, nil
}

// Dim dimensi embedding yang diharapkan.
func (a *Assigner) Dim() int { return a.dim }

// Len jumlah centroid.
func (a *Assigner) Len() int { return len(a.ids) }

// Assign mengembalikan topik dengan kemiripan cosine tertinggi. Seri → topic_id terkecil (deterministik).
// Kemiripan di bawah MinSim topik terpilih, vektor nol/berdimensi salah → (Outlier, sim).
func (a *Assigner) Assign(v []float32) (topicID int, sim float32) {
	if len(v) != a.dim {
		return Outlier, 0
	}
	n, ok := normalize(v)
	if !ok {
		return Outlier, 0
	}
	best, bestSim := -1, math.Inf(-1)
	for i, c := range a.mat {
		var s float64
		for k, x := range c {
			s += x * n[k]
		}
		if s > bestSim { // ketat: seri mempertahankan indeks (topic_id) terkecil
			best, bestSim = i, s
		}
	}
	sim = float32(bestSim)
	if bestSim < a.mins[best] {
		return Outlier, sim
	}
	return a.ids[best], sim
}

func normalize(v []float32) ([]float64, bool) {
	var ss float64
	for _, x := range v {
		f := float64(x)
		ss += f * f
	}
	if ss == 0 || math.IsInf(ss, 0) || math.IsNaN(ss) {
		return nil, false
	}
	inv := 1 / math.Sqrt(ss)
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = float64(x) * inv
	}
	return out, true
}

package analysis

import (
	"math"
	"math/rand/v2"
	"sort"
	"strconv"
)

// DefaultB jumlah replikasi bootstrap baku. DefaultSeed dicatat agar hasil dapat direproduksi.
const (
	DefaultB    = 1000
	DefaultSeed = 20261202
)

// CI interval kepercayaan persentil 95%.
type CI struct {
	Low, High float64
	B         int    // replikasi diminta
	BValid    int    // replikasi yang menghasilkan nilai terdefinisi
	Seed      uint64 // seed PCG
}

func nan() float64 { return math.NaN() }

func itoaInt(i int) string { return strconv.Itoa(i) }

// newRand PCG deterministik untuk seed.
func newRand(seed uint64) *rand.Rand {
	return rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
}

// BootstrapClusters bootstrap klaster (per penulis): setiap replikasi mengambil len(clusters)
// klaster dengan pengembalian, lalu menghitung stat. CI = persentil 2,5% dan 97,5% (metode
// persentil, Efron & Tibshirani 1993) dari replikasi yang tidak NaN. Bila < 2 replikasi valid → NaN.
// Klaster utuh diambil sehingga korelasi antar-post dari penulis yang sama ikut diperhitungkan
// (satu akun aktif tidak membuat CI tampak sempit palsu).
func BootstrapClusters[T any](clusters []T, b int, seed uint64, stat func([]T) float64) CI {
	ci := CI{Low: nan(), High: nan(), B: b, Seed: seed}
	if b <= 0 || len(clusters) == 0 {
		return ci
	}
	r := newRand(seed)
	reps := make([]float64, 0, b)
	sample := make([]T, len(clusters))
	for i := 0; i < b; i++ {
		for j := range sample {
			sample[j] = clusters[r.IntN(len(clusters))]
		}
		v := stat(sample)
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			reps = append(reps, v)
		}
	}
	ci.BValid = len(reps)
	if len(reps) < 2 {
		return ci
	}
	ci.Low, ci.High = percentileCI(reps)
	return ci
}

// percentileCI persentil 2,5 dan 97,5 dengan interpolasi linear (tipe 7, sama dengan numpy default).
func percentileCI(reps []float64) (float64, float64) {
	sort.Float64s(reps)
	return quantile(reps, 0.025), quantile(reps, 0.975)
}

// quantile kuantil tipe 7 (Hyndman & Fan) dari data terurut.
func quantile(sorted []float64, q float64) float64 {
	n := len(sorted)
	if n == 0 {
		return nan()
	}
	h := (float64(n) - 1) * q
	lo := math.Floor(h)
	i := int(lo)
	if i+1 >= n {
		return sorted[n-1]
	}
	return sorted[i] + (h-lo)*(sorted[i+1]-sorted[i])
}

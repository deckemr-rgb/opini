// Package analysis berisi statistik validasi akademik (KONSEP §8, PROMPT M4): α Krippendorff,
// F1 per kanal/bahasa, koreksi kuantifikasi ACC/PACC, bootstrap per penulis, dan gerbang publikasi.
// Semua fungsi di sini murni (tanpa DB) dan deterministik untuk seed yang sama.
package analysis

import (
	"errors"
	"fmt"
	"math"
	"sort"
)

// Level tingkat pengukuran α.
type Level int

const (
	// Nominal: δ² = 0 bila sama, 1 bila beda.
	Nominal Level = iota
	// Ordinal: δ²(c,k) = (Σ_{g=c..k} n_g − (n_c+n_k)/2)² (Krippendorff 2011, §4).
	Ordinal
)

func (l Level) String() string {
	if l == Ordinal {
		return "ordinal"
	}
	return "nominal"
}

// ErrAlphaTakTerdefinisi: tidak ada unit yang dapat dipasangkan (n < 2) atau variasi harapan nol
// (semua nilai sama sehingga D_e = 0). α tidak didefinisikan; jangan ditampilkan sebagai angka.
var ErrAlphaTakTerdefinisi = errors.New("α tidak terdefinisi (data tidak cukup atau tanpa variasi)")

// AlphaResult hasil α beserta ukuran data yang benar-benar dipakai.
type AlphaResult struct {
	Alpha  float64
	Units  int // unit yang dapat dipasangkan (≥2 nilai)
	Values int // n: total nilai yang dapat dipasangkan
	Do, De float64
}

// KrippendorffAlpha menghitung α dari data reliabilitas per unit. Setiap elemen units adalah
// daftar nilai yang diberikan para coder pada unit itu (nilai hilang cukup tidak dicantumkan).
// order wajib untuk Ordinal (urutan kategori dari rendah ke tinggi) dan opsional untuk Nominal.
// Nilai yang tidak ada di order (bila order diberikan) adalah galat.
//
// Rumus mengikuti Krippendorff, K. (2011). Computing Krippendorff's Alpha-Reliability.
// Matriks koinsidensi o_ck = Σ_u Σ_{i≠j} [v_ui=c][v_uj=k]/(m_u−1); α = 1 − (n−1)·Σo·δ² / Σ n_c n_k δ².
func KrippendorffAlpha(units [][]string, level Level, order []string) (AlphaResult, error) {
	idx := map[string]int{}
	var cats []string
	if len(order) > 0 {
		for _, c := range order {
			if _, dup := idx[c]; dup {
				return AlphaResult{}, fmt.Errorf("kategori ganda di urutan: %q", c)
			}
			idx[c] = len(cats)
			cats = append(cats, c)
		}
	} else if level == Ordinal {
		return AlphaResult{}, errors.New("α ordinal butuh urutan kategori")
	} else {
		seen := map[string]bool{}
		for _, u := range units {
			for _, v := range u {
				seen[v] = true
			}
		}
		for v := range seen {
			cats = append(cats, v)
		}
		sort.Strings(cats)
		for i, c := range cats {
			idx[c] = i
		}
	}
	k := len(cats)
	o := make([][]float64, k)
	for i := range o {
		o[i] = make([]float64, k)
	}
	res := AlphaResult{}
	for ui, u := range units {
		m := len(u)
		if m < 2 {
			continue
		}
		ids := make([]int, m)
		for i, v := range u {
			c, ok := idx[v]
			if !ok {
				return AlphaResult{}, fmt.Errorf("unit %d: nilai %q tidak ada di urutan kategori", ui, v)
			}
			ids[i] = c
		}
		w := 1 / float64(m-1)
		for i := 0; i < m; i++ {
			for j := 0; j < m; j++ {
				if i != j {
					o[ids[i]][ids[j]] += w
				}
			}
		}
		res.Units++
		res.Values += m
	}
	nc := make([]float64, k)
	n := 0.0
	for c := 0; c < k; c++ {
		for d := 0; d < k; d++ {
			nc[c] += o[c][d]
		}
		n += nc[c]
	}
	if n < 2 {
		return res, ErrAlphaTakTerdefinisi
	}
	delta := func(c, d int) float64 {
		if c == d {
			return 0
		}
		if level == Nominal {
			return 1
		}
		lo, hi := c, d
		if lo > hi {
			lo, hi = hi, lo
		}
		s := 0.0
		for g := lo; g <= hi; g++ {
			s += nc[g]
		}
		s -= (nc[c] + nc[d]) / 2
		return s * s
	}
	var num, den float64
	for c := 0; c < k; c++ {
		for d := 0; d < k; d++ {
			if c == d {
				continue
			}
			dl := delta(c, d)
			num += o[c][d] * dl
			den += nc[c] * nc[d] * dl
		}
	}
	if den == 0 {
		return res, ErrAlphaTakTerdefinisi
	}
	res.Do = num / n
	res.De = den / (n * (n - 1))
	res.Alpha = 1 - (n-1)*num/den
	if math.IsNaN(res.Alpha) {
		return res, ErrAlphaTakTerdefinisi
	}
	return res, nil
}

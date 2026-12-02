package analysis

import (
	"errors"
	"fmt"
	"math"
	"sort"
)

// Method metode koreksi kuantifikasi.
type Method int

const (
	// ACC Adjusted Classify & Count (Forman 2005/2008): q = Mᵀp dengan M[i][j] = P(pred=j | emas=i)
	// diestimasi dari data validasi; p diselesaikan dari proporsi prediksi q.
	ACC Method = iota
	// PACC Probabilistic ACC (Bella dkk. 2010): sama dengan ACC tetapi memakai rata-rata vektor
	// probabilitas posterior, bukan hitungan label keras.
	PACC
)

func (m Method) String() string {
	if m == PACC {
		return "PACC"
	}
	return "ACC"
}

// ValItem satu post tervalidasi: label emas + prediksi model (keras, dan opsional posterior Probs
// selaras dengan urutan classes untuk PACC).
type ValItem struct {
	Gold   string
	Pred   string
	Probs  []float64
	Author string
}

// TestItem satu post berlabel model di populasi yang dikoreksi.
type TestItem struct {
	Pred   string
	Probs  []float64
	Author string
}

// Prevalence hasil koreksi kuantifikasi.
type Prevalence struct {
	Method    string
	Classes   []string
	Raw       []float64 // proporsi mentah (classify & count / rata-rata posterior)
	Corrected []float64 // proporsi terkoreksi (simpleks)
	Low, High []float64 // CI 95% bootstrap per penulis (NaN bila tak tersedia)
	B, BValid int
	Seed      uint64
	NTest     int
	NVal      int
	Authors   int  // klaster penulis di populasi
	Clipped   bool // solusi inversi di luar simpleks → kuadrat terkecil terkendala
}

// ErrValidasiKurang data validasi tidak cukup untuk mengestimasi matriks kebingungan.
var ErrValidasiKurang = errors.New("data validasi tidak cukup untuk koreksi")

// vec vektor prediksi sebuah item (one-hot untuk ACC; posterior untuk PACC).
func vec(pred string, probs []float64, idx map[string]int, k int, m Method) ([]float64, bool) {
	if m == PACC {
		if len(probs) != k {
			return nil, false
		}
		s := 0.0
		for _, p := range probs {
			if p < 0 || math.IsNaN(p) {
				return nil, false
			}
			s += p
		}
		if s <= 0 {
			return nil, false
		}
		out := make([]float64, k)
		for i, p := range probs {
			out[i] = p / s
		}
		return out, true
	}
	j, ok := idx[pred]
	if !ok {
		return nil, false
	}
	out := make([]float64, k)
	out[j] = 1
	return out, true
}

type valRow struct {
	gold int
	v    []float64
}

type testCluster struct {
	sum []float64
	n   int
}

// Quantify mengoreksi proporsi kelas populasi test memakai data validasi val, lalu menghitung CI 95%
// dengan bootstrap per penulis (test dan validasi diresampel per penulis secara independen di setiap
// replikasi; b ≤ 0 → tanpa CI).
func Quantify(test []TestItem, val []ValItem, classes []string, m Method, b int, seed uint64) (Prevalence, error) {
	k := len(classes)
	if k < 2 {
		return Prevalence{}, errors.New("koreksi butuh ≥2 kelas")
	}
	idx := map[string]int{}
	for i, c := range classes {
		idx[c] = i
	}
	// validasi per penulis
	vIdx := map[string]int{}
	var vClusters [][]valRow
	nVal := 0
	for i, it := range val {
		g, ok := idx[it.Gold]
		if !ok {
			continue
		}
		v, ok := vec(it.Pred, it.Probs, idx, k, m)
		if !ok {
			continue
		}
		key := it.Author
		if key == "" {
			key = fmt.Sprintf("\x00v%d", i)
		}
		j, ok := vIdx[key]
		if !ok {
			j = len(vClusters)
			vIdx[key] = j
			vClusters = append(vClusters, nil)
		}
		vClusters[j] = append(vClusters[j], valRow{g, v})
		nVal++
	}
	// populasi per penulis
	tIdx := map[string]int{}
	var tClusters []testCluster
	nTest := 0
	for i, it := range test {
		v, ok := vec(it.Pred, it.Probs, idx, k, m)
		if !ok {
			continue
		}
		key := it.Author
		if key == "" {
			key = fmt.Sprintf("\x00t%d", i)
		}
		j, ok := tIdx[key]
		if !ok {
			j = len(tClusters)
			tIdx[key] = j
			tClusters = append(tClusters, testCluster{sum: make([]float64, k)})
		}
		for c := range v {
			tClusters[j].sum[c] += v[c]
		}
		tClusters[j].n++
		nTest++
	}
	if nTest == 0 {
		return Prevalence{}, errors.New("populasi tanpa label model")
	}
	res := Prevalence{Method: m.String(), Classes: classes, B: b, Seed: seed, NTest: nTest, NVal: nVal, Authors: len(tClusters)}
	q := testProportions(tClusters, k)
	res.Raw = q
	M, err := condMatrix(vClusters, k)
	if err != nil {
		return res, err
	}
	p, clipped, err := solveSimplex(M, q)
	if err != nil {
		return res, err
	}
	res.Corrected, res.Clipped = p, clipped
	res.Low, res.High = make([]float64, k), make([]float64, k)
	for i := range res.Low {
		res.Low[i], res.High[i] = nan(), nan()
	}
	if b <= 0 {
		return res, nil
	}
	r := newRand(seed)
	reps := make([][]float64, k)
	ts := make([]testCluster, len(tClusters))
	vs := make([][]valRow, len(vClusters))
	for rep := 0; rep < b; rep++ {
		for j := range ts {
			ts[j] = tClusters[r.IntN(len(tClusters))]
		}
		for j := range vs {
			vs[j] = vClusters[r.IntN(len(vClusters))]
		}
		Mb, err := condMatrix(vs, k)
		if err != nil {
			continue // replikasi tanpa contoh untuk suatu kelas: tidak terdefinisi
		}
		pb, _, err := solveSimplex(Mb, testProportions(ts, k))
		if err != nil {
			continue
		}
		for c := range pb {
			reps[c] = append(reps[c], pb[c])
		}
	}
	res.BValid = len(reps[0])
	if res.BValid >= 2 {
		for c := 0; c < k; c++ {
			res.Low[c], res.High[c] = percentileCI(reps[c])
		}
	}
	return res, nil
}

func testProportions(ts []testCluster, k int) []float64 {
	q := make([]float64, k)
	n := 0
	for _, t := range ts {
		for c := range q {
			q[c] += t.sum[c]
		}
		n += t.n
	}
	for c := range q {
		q[c] /= float64(n)
	}
	return q
}

// condMatrix M[i][j] = rata-rata v_j untuk item emas i. Kelas emas tanpa contoh → ErrValidasiKurang.
func condMatrix(vs [][]valRow, k int) ([][]float64, error) {
	M := make([][]float64, k)
	cnt := make([]int, k)
	for i := range M {
		M[i] = make([]float64, k)
	}
	for _, cl := range vs {
		for _, r := range cl {
			for j := range r.v {
				M[r.gold][j] += r.v[j]
			}
			cnt[r.gold]++
		}
	}
	for i := range M {
		if cnt[i] == 0 {
			return nil, fmt.Errorf("%w: kelas ke-%d tanpa contoh emas", ErrValidasiKurang, i)
		}
		for j := range M[i] {
			M[i][j] /= float64(cnt[i])
		}
	}
	return M, nil
}

// solveSimplex menyelesaikan Σ_i p_i M[i][j] = q_j. Pertama dengan inversi eksak (eliminasi Gauss
// berpivot); bila matriks singular atau solusi keluar dari simpleks, memakai kuadrat terkecil terkendala
// pada simpleks (gradien terproyeksi), yaitu varian ACC yang dipakai QuaPy ("optim").
func solveSimplex(M [][]float64, q []float64) ([]float64, bool, error) {
	k := len(q)
	// A = Mᵀ
	A := make([][]float64, k)
	for j := 0; j < k; j++ {
		A[j] = make([]float64, k+1)
		for i := 0; i < k; i++ {
			A[j][i] = M[i][j]
		}
		A[j][k] = q[j]
	}
	if p, ok := gauss(A); ok {
		in := true
		s := 0.0
		for _, v := range p {
			if v < -1e-9 || v > 1+1e-9 {
				in = false
			}
			s += v
		}
		if in && math.Abs(s-1) < 1e-6 {
			for i := range p {
				p[i] = math.Min(1, math.Max(0, p[i]/s))
			}
			return p, false, nil
		}
	}
	return projectedLS(M, q), true, nil
}

// gauss eliminasi Gauss dengan pivot parsial pada matriks augmentasi k×(k+1).
func gauss(A [][]float64) ([]float64, bool) {
	k := len(A)
	for c := 0; c < k; c++ {
		piv := c
		for r := c + 1; r < k; r++ {
			if math.Abs(A[r][c]) > math.Abs(A[piv][c]) {
				piv = r
			}
		}
		if math.Abs(A[piv][c]) < 1e-12 {
			return nil, false
		}
		A[c], A[piv] = A[piv], A[c]
		for r := 0; r < k; r++ {
			if r == c {
				continue
			}
			f := A[r][c] / A[c][c]
			for j := c; j <= k; j++ {
				A[r][j] -= f * A[c][j]
			}
		}
	}
	p := make([]float64, k)
	for i := 0; i < k; i++ {
		p[i] = A[i][k] / A[i][i]
	}
	return p, true
}

// projectedLS min ||Mᵀp − q||² s.t. p ∈ simpleks, dengan gradien terproyeksi (langkah 1/L).
func projectedLS(M [][]float64, q []float64) []float64 {
	k := len(q)
	// H = M Mᵀ (k×k), g0 = M q
	H := make([][]float64, k)
	g0 := make([]float64, k)
	for a := 0; a < k; a++ {
		H[a] = make([]float64, k)
		for b := 0; b < k; b++ {
			for j := 0; j < k; j++ {
				H[a][b] += M[a][j] * M[b][j]
			}
		}
		for j := 0; j < k; j++ {
			g0[a] += M[a][j] * q[j]
		}
	}
	// L ≤ jejak H (batas atas nilai eigen terbesar)
	L := 0.0
	for a := 0; a < k; a++ {
		L += H[a][a]
	}
	if L <= 0 {
		L = 1
	}
	p := make([]float64, k)
	for i := range p {
		p[i] = 1 / float64(k)
	}
	g := make([]float64, k)
	for it := 0; it < 5000; it++ {
		for a := 0; a < k; a++ {
			g[a] = -g0[a]
			for b := 0; b < k; b++ {
				g[a] += H[a][b] * p[b]
			}
		}
		next := make([]float64, k)
		for a := range p {
			next[a] = p[a] - g[a]/L
		}
		next = projectSimplex(next)
		d := 0.0
		for a := range p {
			d += math.Abs(next[a] - p[a])
		}
		p = next
		if d < 1e-13 {
			break
		}
	}
	return p
}

// projectSimplex proyeksi Euclidean ke simpleks probabilitas (Duchi dkk. 2008).
func projectSimplex(v []float64) []float64 {
	u := append([]float64(nil), v...)
	sort.Sort(sort.Reverse(sort.Float64Slice(u)))
	css, theta := 0.0, 0.0
	for i, x := range u {
		css += x
		t := (css - 1) / float64(i+1)
		if x-t > 0 {
			theta = t
		}
	}
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = math.Max(0, x-theta)
	}
	return out
}

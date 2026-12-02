package validasi

import (
	"fmt"
	"math"
	"slices"
	"testing"
)

// kerangka buatan: 3 kanal × 2 bahasa × 3 kelas dengan ukuran berbeda-beda.
func frameUji() []Unit {
	var us []Unit
	pk := int64(1)
	ukuran := map[string]int{}
	for ci, ch := range []string{"news", "youtube", "x"} {
		for li, lang := range []string{"id", "en"} {
			for ki, cls := range []string{"pos", "neu", "neg"} {
				n := 40*(ci+1) + 15*li + 7*ki // 40..117 per stratum
				ukuran[ch+lang+cls] = n
				for i := 0; i < n; i++ {
					us = append(us, Unit{PostPK: pk, Channel: ch, Lang: lang, Class: cls})
					pk += 3 // post_pk tidak rapat
				}
			}
		}
	}
	// unit dengan bahasa/kelas kosong → stratum baku
	us = append(us, Unit{PostPK: pk, Channel: "news"}, Unit{PostPK: pk + 1, Channel: "news"})
	return us
}

func TestStratumKeyBaku(t *testing.T) {
	if got := StratumKey("news", "", ""); got != "news|und|tanpa_label" {
		t.Fatalf("got %q", got)
	}
	if got := (Unit{Channel: "x", Lang: "id", Class: "neg"}).Stratum(); got != "x|id|neg" {
		t.Fatalf("got %q", got)
	}
}

func TestDrawAcakInclusionProb(t *testing.T) {
	us := frameUji()
	N := len(us)
	res, err := Draw(us, Design{Seed: 7, Acak: 150})
	if err != nil {
		t.Fatal(err)
	}
	if res.AcakN != 150 || len(res.Picks) != 150 {
		t.Fatalf("n acak = %d, picks %d", res.AcakN, len(res.Picks))
	}
	want := 150.0 / float64(N)
	seen := map[int64]bool{}
	for _, p := range res.Picks {
		if p.Tujuan != TujuanPrevalensi || math.Abs(p.InclusionProb-want) > 1e-12 {
			t.Fatalf("pick %+v, π mau %v", p, want)
		}
		if seen[p.PostPK] {
			t.Fatalf("post_pk %d terpilih dua kali (harus tanpa pengembalian)", p.PostPK)
		}
		seen[p.PostPK] = true
	}
	// Σ 1/π = N (Horvitz–Thompson tepat untuk SRSWOR)
	var tot float64
	for _, v := range HTTotals(res.Picks, TujuanPrevalensi) {
		tot += v
	}
	if math.Abs(tot-float64(N)) > 1e-6 {
		t.Fatalf("Σ1/π = %v, mau %d", tot, N)
	}
}

func TestDrawStrataSama(t *testing.T) {
	us := frameUji()
	res, err := Draw(us, Design{Seed: 42, Mode: AlokasiSama, PerStrata: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Strata) != 19 { // 18 strata + news|und|tanpa_label
		t.Fatalf("jumlah strata %d", len(res.Strata))
	}
	perStratum := map[string]int{}
	for _, p := range res.Picks {
		perStratum[p.Stratum]++
	}
	ht := HTTotals(res.Picks, TujuanStrata)
	for _, s := range res.Strata {
		wantN := min(50, s.N)
		if s.SampleN != wantN || perStratum[s.Stratum] != wantN {
			t.Fatalf("stratum %s: n=%d picks=%d mau %d", s.Stratum, s.SampleN, perStratum[s.Stratum], wantN)
		}
		if math.Abs(s.Prob-float64(wantN)/float64(s.N)) > 1e-12 {
			t.Fatalf("stratum %s: π=%v", s.Stratum, s.Prob)
		}
		if math.Abs(ht[s.Stratum]-float64(s.N)) > 1e-6 {
			t.Fatalf("stratum %s: Σ1/π=%v mau N=%d", s.Stratum, ht[s.Stratum], s.N)
		}
	}
	// Stratum kecil (2 unit) diambil semua → π = 1.
	for _, s := range res.Strata {
		if s.Stratum == "news|und|tanpa_label" && (s.SampleN != 2 || s.Prob != 1) {
			t.Fatalf("stratum kecil: %+v", s)
		}
	}
	// Setiap pick benar-benar anggota stratumnya.
	byPK := map[int64]Unit{}
	for _, u := range us {
		byPK[u.PostPK] = u
	}
	for _, p := range res.Picks {
		if byPK[p.PostPK].Stratum() != p.Stratum {
			t.Fatalf("pick %d di stratum salah", p.PostPK)
		}
	}
}

func TestDrawStrataProporsional(t *testing.T) {
	us := frameUji()
	N := len(us)
	const total = 300
	res, err := Draw(us, Design{Seed: 3, Mode: AlokasiProporsional, Total: total})
	if err != nil {
		t.Fatal(err)
	}
	sum := 0
	for _, s := range res.Strata {
		sum += s.SampleN
		exact := float64(total) * float64(s.N) / float64(N)
		if math.Abs(float64(s.SampleN)-exact) >= 1 {
			t.Fatalf("stratum %s: n=%d, kuota proporsional %.3f (selisih ≥ 1)", s.Stratum, s.SampleN, exact)
		}
	}
	if sum != total || len(res.Picks) != total {
		t.Fatalf("Σn_h = %d, picks %d, mau %d", sum, len(res.Picks), total)
	}
	// Proporsi strata di sampel ≈ proporsi di populasi (≤ 1/total per stratum).
	for _, s := range res.Strata {
		pp := float64(s.N) / float64(N)
		ps := float64(s.SampleN) / total
		if math.Abs(pp-ps) > 1.0/total+1e-12 {
			t.Fatalf("stratum %s: proporsi populasi %.4f vs sampel %.4f", s.Stratum, pp, ps)
		}
	}
	// Dengan alokasi proporsional π_h hampir sama untuk semua strata (≈ total/N).
	for _, s := range res.Strata {
		if s.SampleN > 0 && math.Abs(s.Prob-float64(total)/float64(N)) > 1/float64(s.N)+1e-12 {
			t.Fatalf("stratum %s: π=%v jauh dari %v", s.Stratum, s.Prob, float64(total)/float64(N))
		}
	}
}

func TestDrawProporsionalMinimum(t *testing.T) {
	us := frameUji()
	res, err := Draw(us, Design{Seed: 3, Mode: AlokasiProporsional, Total: 100, MinPerStrata: 10})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range res.Strata {
		if s.SampleN < min(10, s.N) {
			t.Fatalf("stratum %s di bawah minimum: %d", s.Stratum, s.SampleN)
		}
		if math.Abs(s.Prob-float64(s.SampleN)/float64(s.N)) > 1e-12 {
			t.Fatalf("π salah setelah minimum: %+v", s)
		}
	}
}

func TestProportionalHamilton(t *testing.T) {
	cases := []struct {
		sizes []int
		total int
		want  []int
	}{
		{[]int{50, 30, 20}, 10, []int{5, 3, 2}},
		{[]int{1, 1, 1}, 2, []int{1, 1, 0}}, // seri → indeks lebih kecil
		{[]int{10, 5}, 100, []int{10, 5}},   // total > N → semua
		{[]int{7, 3, 1}, 5, []int{3, 1, 1}}, // kuota 3.18, 1.36, 0.45 → sisa ke pecahan terbesar (0.45)
		{[]int{0, 4}, 2, []int{0, 2}},
		{nil, 5, []int{}},
	}
	for _, c := range cases {
		got := Proportional(c.sizes, c.total)
		if !slices.Equal(got, c.want) {
			t.Errorf("Proportional(%v,%d) = %v, mau %v", c.sizes, c.total, got, c.want)
		}
	}
}

// Frekuensi inklusi empiris tiap unit di banyak seed ≈ π (memastikan π yang disimpan memang peluang
// inklusi sebenarnya, bukan sekadar n/N di atas kertas).
func TestInclusionProbEmpiris(t *testing.T) {
	var us []Unit
	for i := 0; i < 30; i++ {
		us = append(us, Unit{PostPK: int64(i + 1), Channel: "news", Lang: "id", Class: "pos"})
	}
	for i := 0; i < 10; i++ {
		us = append(us, Unit{PostPK: int64(100 + i), Channel: "x", Lang: "id", Class: "neg"})
	}
	const R = 4000
	hits := map[int64]int{}
	var prob = map[int64]float64{}
	for s := 0; s < R; s++ {
		res, err := Draw(us, Design{Seed: uint64(s) + 1, Mode: AlokasiSama, PerStrata: 6})
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range res.Picks {
			hits[p.PostPK]++
			prob[p.PostPK] = p.InclusionProb
		}
	}
	for _, u := range us {
		pi := 6.0 / 30
		if u.Channel == "x" {
			pi = 6.0 / 10
		}
		if math.Abs(prob[u.PostPK]-pi) > 1e-12 {
			t.Fatalf("π tersimpan %v mau %v", prob[u.PostPK], pi)
		}
		freq := float64(hits[u.PostPK]) / R
		se := math.Sqrt(pi * (1 - pi) / R)
		if math.Abs(freq-pi) > 5*se {
			t.Fatalf("unit %d: frekuensi %.4f vs π %.4f (5σ=%.4f)", u.PostPK, freq, pi, 5*se)
		}
	}
}

func TestDrawDeterministikDanStabil(t *testing.T) {
	us := frameUji()
	d := Design{Seed: 99, Acak: 40, Mode: AlokasiSama, PerStrata: 12}
	a, _ := Draw(us, d)
	// urutan masukan berbeda → sampel sama
	rev := slices.Clone(us)
	slices.Reverse(rev)
	b, _ := Draw(rev, d)
	if fmt.Sprint(a.Picks) != fmt.Sprint(b.Picks) {
		t.Fatal("sampel bergantung pada urutan masukan")
	}
	c, _ := Draw(us, Design{Seed: 100, Acak: 40, Mode: AlokasiSama, PerStrata: 12})
	if fmt.Sprint(a.Picks) == fmt.Sprint(c.Picks) {
		t.Fatal("seed berbeda menghasilkan sampel identik")
	}
	// Menambah stratum baru tidak menggeser sampel stratum lain.
	extra := append(slices.Clone(us), Unit{PostPK: 9_999_999, Channel: "tiktok", Lang: "id", Class: "pos"})
	e, _ := Draw(extra, Design{Seed: 99, Mode: AlokasiSama, PerStrata: 12})
	only := func(r *Result, st string) []int64 {
		var o []int64
		for _, p := range r.Picks {
			if p.Tujuan == TujuanStrata && p.Stratum == st {
				o = append(o, p.PostPK)
			}
		}
		return o
	}
	if !slices.Equal(only(a, "news|id|pos"), only(e, "news|id|pos")) {
		t.Fatal("stratum baru menggeser sampel stratum lain")
	}
}

func TestDrawValidasiDanDuplikat(t *testing.T) {
	if _, err := Draw(nil, Design{}); err == nil {
		t.Fatal("desain kosong harus ditolak")
	}
	if _, err := Draw(nil, Design{Mode: "neyman", Total: 3}); err == nil {
		t.Fatal("mode tak dikenal harus ditolak")
	}
	if _, err := Draw(nil, Design{Mode: AlokasiSama}); err == nil {
		t.Fatal("per_strata 0 harus ditolak")
	}
	if _, err := Draw([]Unit{{PostPK: 1}, {PostPK: 1}}, Design{Acak: 1}); err == nil {
		t.Fatal("post_pk ganda harus ditolak")
	}
	res, err := Draw(nil, Design{Acak: 5})
	if err != nil || res.FrameN != 0 || len(res.Picks) != 0 {
		t.Fatalf("kerangka kosong: %+v %v", res, err)
	}
	// Acak = N dan strata semua → setiap unit muncul di keduanya.
	us := []Unit{{PostPK: 1, Channel: "news"}, {PostPK: 2, Channel: "x"}}
	res, err = Draw(us, Design{Acak: 10, Mode: AlokasiSama, PerStrata: 5})
	if err != nil {
		t.Fatal(err)
	}
	if res.AcakN != 2 || res.AcakProb != 1 || res.Duplicates != 2 || len(res.Picks) != 4 {
		t.Fatalf("hasil: %+v", res)
	}
}

func TestSampleIdxBesar(t *testing.T) {
	idx := sampleIdx(2_000_000, 150, rng(1, "x"))
	if len(idx) != 150 || !slices.IsSorted(idx) {
		t.Fatal("indeks harus 150 dan terurut")
	}
	for i := 1; i < len(idx); i++ {
		if idx[i] == idx[i-1] || idx[i] < 0 || idx[i] >= 2_000_000 {
			t.Fatal("indeks ganda/di luar rentang")
		}
	}
}

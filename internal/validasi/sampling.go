// Package validasi: sampling validasi manusia (KONSEP §8 langkah 10, PROMPT M4) — sampel acak untuk
// prevalensi + sampel berstrata kanal × bahasa × kelas, masing-masing dengan inclusion_prob (π) tersimpan,
// lalu jembatan ke Label Studio (impor tugas, ekspor anotasi) dan tabel anotasi + coder.
//
// Desain sampel (ADR-M4-sampling-validasi):
//   - Prevalensi: acak sederhana tanpa pengembalian (SRSWOR) n dari kerangka N → π = n/N untuk setiap unit.
//   - Strata: SRSWOR di dalam setiap stratum h. n_h ditentukan alokasi "sama" (n_h = min(m, N_h)) atau
//     "proporsional" (n_h ∝ N_h dengan pembulatan sisa-terbesar, total tepat n) → π = n_h/N_h.
//   - Deterministik: kerangka diurutkan menurut post_pk, lalu PCG(seed, hash(stream)). Seed yang sama +
//     kerangka yang sama = sampel yang sama (reproduksi akademik).
package validasi

import (
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"slices"
	"sort"
	"strings"
)

// Tujuan sampel, sama dengan CHECK validation_samples.tujuan.
const (
	TujuanPrevalensi = "prevalensi"
	TujuanStrata     = "strata"
)

// Mode alokasi sampel berstrata.
const (
	AlokasiSama         = "sama"
	AlokasiProporsional = "proporsional"
)

// Nilai pengganti untuk dimensi strata yang kosong.
const (
	BahasaTakDikenal = "und"
	KelasTanpaLabel  = "tanpa_label"
)

// Unit satu post di kerangka sampel.
type Unit struct {
	PostPK  int64
	Channel string // posts.platform
	Lang    string // posts.lang (kosong → "und")
	Class   string // label model untuk task (kosong → "tanpa_label")
}

// Stratum kunci strata "kanal|bahasa|kelas".
func (u Unit) Stratum() string { return StratumKey(u.Channel, u.Lang, u.Class) }

// StratumKey merakit kunci strata; dimensi kosong diganti nilai baku agar tidak ada stratum "||".
func StratumKey(channel, lang, class string) string {
	channel = strings.TrimSpace(channel)
	if channel == "" {
		channel = "lainnya"
	}
	lang = strings.TrimSpace(lang)
	if lang == "" {
		lang = BahasaTakDikenal
	}
	class = strings.TrimSpace(class)
	if class == "" {
		class = KelasTanpaLabel
	}
	return channel + "|" + lang + "|" + class
}

// Design parameter sampel satu batch.
type Design struct {
	Seed         uint64 `json:"seed"`
	Acak         int    `json:"acak"`           // n sampel acak prevalensi (0 = tidak ada)
	Mode         string `json:"mode"`           // sama | proporsional ("" = tanpa sampel strata)
	PerStrata    int    `json:"per_strata"`     // mode sama: n_h = min(PerStrata, N_h)
	Total        int    `json:"total"`          // mode proporsional: Σ n_h
	MinPerStrata int    `json:"min_per_strata"` // mode proporsional: n_h dinaikkan ke min(Min, N_h)
}

// Validate memeriksa parameter desain.
func (d Design) Validate() error {
	if d.Acak < 0 || d.PerStrata < 0 || d.Total < 0 || d.MinPerStrata < 0 {
		return errors.New("ukuran sampel tidak boleh negatif")
	}
	switch d.Mode {
	case "":
		if d.Acak == 0 {
			return errors.New("desain kosong: isi --acak dan/atau --per-strata/--total")
		}
	case AlokasiSama:
		if d.PerStrata == 0 {
			return errors.New("alokasi 'sama' butuh per_strata > 0")
		}
	case AlokasiProporsional:
		if d.Total == 0 {
			return errors.New("alokasi 'proporsional' butuh total > 0")
		}
	default:
		return fmt.Errorf("mode alokasi tidak dikenal: %q (sama|proporsional)", d.Mode)
	}
	return nil
}

// Pick satu unit terpilih beserta peluang inklusinya.
type Pick struct {
	PostPK        int64
	Stratum       string
	InclusionProb float64
	Tujuan        string
}

// StratumInfo ringkasan satu stratum: ukuran populasi N, ukuran sampel n, π = n/N.
type StratumInfo struct {
	Stratum string  `json:"stratum"`
	N       int     `json:"N"`
	SampleN int     `json:"n"`
	Prob    float64 `json:"prob"`
}

// Result hasil sampling: daftar pick (prevalensi dulu, lalu strata) + ringkasan.
type Result struct {
	FrameN     int           `json:"frame_n"`
	AcakN      int           `json:"acak_n"`
	AcakProb   float64       `json:"acak_prob"`
	Strata     []StratumInfo `json:"strata"`
	Picks      []Pick        `json:"-"`
	Duplicates int           `json:"-"` // unit yang terpilih di kedua sampel (satu tugas anotasi)
}

// Draw menarik sampel prevalensi + berstrata dari kerangka units sesuai desain.
// units boleh berurutan apa pun; post_pk ganda ditolak.
func Draw(units []Unit, d Design) (*Result, error) {
	if err := d.Validate(); err != nil {
		return nil, err
	}
	frame := slices.Clone(units)
	sort.Slice(frame, func(i, j int) bool { return frame[i].PostPK < frame[j].PostPK })
	for i := 1; i < len(frame); i++ {
		if frame[i].PostPK == frame[i-1].PostPK {
			return nil, fmt.Errorf("post_pk ganda di kerangka: %d", frame[i].PostPK)
		}
	}
	N := len(frame)
	res := &Result{FrameN: N}
	if N == 0 {
		return res, nil
	}

	// Prevalensi: SRSWOR dari seluruh kerangka.
	if d.Acak > 0 {
		n := min(d.Acak, N)
		res.AcakN = n
		res.AcakProb = float64(n) / float64(N)
		idx := sampleIdx(N, n, rng(d.Seed, TujuanPrevalensi))
		for _, i := range idx {
			u := frame[i]
			res.Picks = append(res.Picks, Pick{PostPK: u.PostPK, Stratum: u.Stratum(), InclusionProb: res.AcakProb, Tujuan: TujuanPrevalensi})
		}
	}

	if d.Mode == "" {
		return res, nil
	}
	// Kelompokkan per stratum (urutan post_pk dipertahankan).
	groups := map[string][]int64{}
	for _, u := range frame {
		k := u.Stratum()
		groups[k] = append(groups[k], u.PostPK)
	}
	keys := make([]string, 0, len(groups))
	sizes := make([]int, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		sizes = append(sizes, len(groups[k]))
	}
	var alloc []int
	switch d.Mode {
	case AlokasiSama:
		alloc = make([]int, len(keys))
		for i, s := range sizes {
			alloc[i] = min(d.PerStrata, s)
		}
	case AlokasiProporsional:
		alloc = Proportional(sizes, d.Total)
		for i, s := range sizes {
			if lo := min(d.MinPerStrata, s); alloc[i] < lo {
				alloc[i] = lo
			}
		}
	}
	inAcak := map[int64]bool{}
	for _, p := range res.Picks {
		inAcak[p.PostPK] = true
	}
	for i, k := range keys {
		Nh, nh := sizes[i], alloc[i]
		info := StratumInfo{Stratum: k, N: Nh, SampleN: nh}
		if nh > 0 {
			info.Prob = float64(nh) / float64(Nh)
			idx := sampleIdx(Nh, nh, rng(d.Seed, TujuanStrata+":"+k))
			for _, j := range idx {
				pk := groups[k][j]
				if inAcak[pk] {
					res.Duplicates++
				}
				res.Picks = append(res.Picks, Pick{PostPK: pk, Stratum: k, InclusionProb: info.Prob, Tujuan: TujuanStrata})
			}
		}
		res.Strata = append(res.Strata, info)
	}
	return res, nil
}

// Proportional membagi total ke strata berukuran sizes secara proporsional (metode sisa terbesar / Hamilton):
// n_h = floor(total·N_h/N) lalu sisa dibagikan ke pecahan terbesar (seri → stratum lebih besar, lalu indeks
// lebih kecil). Σ n_h = min(total, N) dan n_h ≤ N_h.
func Proportional(sizes []int, total int) []int {
	out := make([]int, len(sizes))
	N := 0
	for _, s := range sizes {
		N += s
	}
	if N == 0 || total <= 0 {
		return out
	}
	if total >= N {
		copy(out, sizes)
		return out
	}
	type rem struct {
		i    int
		frac float64
	}
	rems := make([]rem, len(sizes))
	given := 0
	for i, s := range sizes {
		q := float64(total) * float64(s) / float64(N)
		f := math.Floor(q)
		out[i] = int(f)
		given += out[i]
		rems[i] = rem{i, q - f}
	}
	sort.SliceStable(rems, func(a, b int) bool {
		if rems[a].frac != rems[b].frac {
			return rems[a].frac > rems[b].frac
		}
		return sizes[rems[a].i] > sizes[rems[b].i]
	})
	for k := 0; given < total && k < len(rems)*2; k++ {
		i := rems[k%len(rems)].i
		if out[i] < sizes[i] {
			out[i]++
			given++
		}
	}
	return out
}

// HTTotals estimator Horvitz–Thompson ukuran populasi per stratum dari pick bertujuan tertentu:
// Σ 1/π. Untuk SRSWOR di dalam stratum hasilnya tepat N_h — dipakai test dan pemeriksaan konsistensi.
func HTTotals(picks []Pick, tujuan string) map[string]float64 {
	out := map[string]float64{}
	for _, p := range picks {
		if p.Tujuan == tujuan && p.InclusionProb > 0 {
			out[p.Stratum] += 1 / p.InclusionProb
		}
	}
	return out
}

// rng PCG deterministik per aliran (prevalensi / strata:<kunci>) agar menambah stratum baru tidak
// menggeser sampel stratum lain.
func rng(seed uint64, stream string) *rand.Rand {
	h := fnv.New64a()
	_, _ = h.Write([]byte(stream))
	return rand.New(rand.NewPCG(seed, h.Sum64()))
}

// sampleIdx memilih n indeks berbeda dari [0,N) (Fisher–Yates parsial), dikembalikan terurut naik.
func sampleIdx(N, n int, r *rand.Rand) []int {
	if n >= N {
		out := make([]int, N)
		for i := range out {
			out[i] = i
		}
		return out
	}
	// Peta sparse agar memori O(n), bukan O(N), untuk kerangka jutaan post.
	swap := make(map[int]int, n)
	get := func(i int) int {
		if v, ok := swap[i]; ok {
			return v
		}
		return i
	}
	out := make([]int, n)
	for i := 0; i < n; i++ {
		j := i + r.IntN(N-i)
		vi, vj := get(i), get(j)
		swap[i], swap[j] = vj, vi
		out[i] = vj
	}
	sort.Ints(out)
	return out
}

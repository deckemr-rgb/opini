package analysis

import (
	"sort"
)

// Pair satu post tervalidasi: label emas manusia vs prediksi model, beserta kunci kelompok.
type Pair struct {
	Gold, Pred string
	Channel    string
	Lang       string
	Author     string // kunci klaster bootstrap (author_hash hex scope); kosong → per post
}

// Confusion matriks kebingungan: M[i][j] = jumlah emas kelas i yang diprediksi kelas j.
type Confusion struct {
	Classes []string
	M       [][]int
}

// NewConfusion membangun matriks dari pasangan. Pasangan dengan label di luar classes diabaikan
// (dihitung di Skipped).
func NewConfusion(pairs []Pair, classes []string) (Confusion, int) {
	idx := map[string]int{}
	for i, c := range classes {
		idx[c] = i
	}
	m := make([][]int, len(classes))
	for i := range m {
		m[i] = make([]int, len(classes))
	}
	skipped := 0
	for _, p := range pairs {
		g, ok1 := idx[p.Gold]
		q, ok2 := idx[p.Pred]
		if !ok1 || !ok2 {
			skipped++
			continue
		}
		m[g][q]++
	}
	return Confusion{Classes: classes, M: m}, skipped
}

// N total sel.
func (c Confusion) N() int {
	t := 0
	for _, r := range c.M {
		for _, v := range r {
			t += v
		}
	}
	return t
}

// ClassF1 presisi/recall/F1 satu kelas.
type ClassF1 struct {
	Class                 string
	Precision, Recall, F1 float64
	Support               int
}

// PerClass presisi, recall, F1 per kelas. Pembagian nol → 0 (konvensi sklearn zero_division=0).
func (c Confusion) PerClass() []ClassF1 {
	out := make([]ClassF1, len(c.Classes))
	for i, cl := range c.Classes {
		tp := c.M[i][i]
		var colSum, rowSum int
		for j := range c.Classes {
			colSum += c.M[j][i]
			rowSum += c.M[i][j]
		}
		r := ClassF1{Class: cl, Support: rowSum}
		if colSum > 0 {
			r.Precision = float64(tp) / float64(colSum)
		}
		if rowSum > 0 {
			r.Recall = float64(tp) / float64(rowSum)
		}
		if r.Precision+r.Recall > 0 {
			r.F1 = 2 * r.Precision * r.Recall / (r.Precision + r.Recall)
		}
		out[i] = r
	}
	return out
}

// MacroF1 rata-rata F1 atas kelas yang muncul di label emas ATAU prediksi (sama dengan sklearn
// f1_score(average="macro", labels=None, zero_division=0)). Kelas yang tidak muncul sama sekali di
// suatu kelompok (mis. kanal tanpa post netral) tidak dihitung, sehingga tidak menghukum model secara
// semu. Kelas yang diprediksi tetapi tidak ada di emas (atau sebaliknya) tetap dihitung dengan F1 = 0.
func (c Confusion) MacroF1() float64 {
	s, k := 0.0, 0
	for i, r := range c.PerClass() {
		pred := 0
		for j := range c.Classes {
			pred += c.M[j][i]
		}
		if r.Support == 0 && pred == 0 {
			continue
		}
		s += r.F1
		k++
	}
	if k == 0 {
		return 0
	}
	return s / float64(k)
}

// Accuracy proporsi diagonal.
func (c Confusion) Accuracy() float64 {
	n := c.N()
	if n == 0 {
		return 0
	}
	d := 0
	for i := range c.Classes {
		d += c.M[i][i]
	}
	return float64(d) / float64(n)
}

// GroupEval evaluasi model untuk satu kelompok (kanal × bahasa, atau "semua").
type GroupEval struct {
	Channel, Lang string
	N             int
	MacroF1       float64
	CILow, CIHigh float64 // bootstrap per penulis; NaN bila tidak dihitung
	Confusion     Confusion
}

// EvalByGroup F1 per kanal, per bahasa, dan per kanal×bahasa ("*" = semua). Diurutkan stabil.
// CI 95% dihitung dengan bootstrap per penulis bila b > 0.
func EvalByGroup(pairs []Pair, classes []string, b int, seed uint64) []GroupEval {
	type key struct{ ch, lang string }
	groups := map[key][]Pair{}
	add := func(k key, p Pair) { groups[k] = append(groups[k], p) }
	for _, p := range pairs {
		add(key{"*", "*"}, p)
		add(key{p.Channel, "*"}, p)
		add(key{"*", p.Lang}, p)
		add(key{p.Channel, p.Lang}, p)
	}
	keys := make([]key, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].ch != keys[j].ch {
			return keys[i].ch < keys[j].ch
		}
		return keys[i].lang < keys[j].lang
	})
	out := make([]GroupEval, 0, len(keys))
	for _, k := range keys {
		ps := groups[k]
		cm, _ := NewConfusion(ps, classes)
		g := GroupEval{Channel: k.ch, Lang: k.lang, N: cm.N(), MacroF1: cm.MacroF1(), Confusion: cm, CILow: nan(), CIHigh: nan()}
		if b > 0 && g.N > 0 {
			ci := BootstrapClusters(clusterPairs(ps), b, seed, func(sample [][]Pair) float64 {
				var flat []Pair
				for _, s := range sample {
					flat = append(flat, s...)
				}
				c, _ := NewConfusion(flat, classes)
				return c.MacroF1()
			})
			g.CILow, g.CIHigh = ci.Low, ci.High
		}
		out = append(out, g)
	}
	return out
}

// clusterPairs mengelompokkan pasangan per penulis (urutan stabil).
func clusterPairs(ps []Pair) [][]Pair {
	idx := map[string]int{}
	var out [][]Pair
	for i, p := range ps {
		k := p.Author
		if k == "" {
			k = "\x00post" + itoaInt(i)
		}
		j, ok := idx[k]
		if !ok {
			j = len(out)
			idx[k] = j
			out = append(out, nil)
		}
		out[j] = append(out[j], p)
	}
	return out
}

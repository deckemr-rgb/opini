package analysis

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"strconv"
	"testing"
)

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

// matrixToUnits mengubah data reliabilitas coder×unit (nil = hilang) ke daftar nilai per unit.
func matrixToUnits(d [][]*int) [][]string {
	if len(d) == 0 {
		return nil
	}
	units := make([][]string, len(d[0]))
	for _, row := range d {
		for u, v := range row {
			if v != nil {
				units[u] = append(units[u], strconv.Itoa(*v))
			}
		}
	}
	return units
}

func iv(v int) *int { return &v }

// Contoh baku Krippendorff (2011), "Computing Krippendorff's Alpha-Reliability", §C: 4 coder, 12 unit,
// nilai hilang. Nilai publikasi: nominal .743, ordinal .815 (interval .849, ratio .797).
// Dicocokkan juga dengan paket Python krippendorff==0.8.1: nominal 0.743421052631579,
// ordinal 0.8153875037548814.
func krippendorff2011() [][]*int {
	n := (*int)(nil)
	return [][]*int{
		{iv(1), iv(2), iv(3), iv(3), iv(2), iv(1), iv(4), iv(1), iv(2), n, n, n},
		{iv(1), iv(2), iv(3), iv(3), iv(2), iv(2), iv(4), iv(1), iv(2), iv(5), n, iv(3)},
		{n, iv(3), iv(3), iv(3), iv(2), iv(3), iv(4), iv(2), iv(2), iv(5), iv(1), n},
		{iv(1), iv(2), iv(3), iv(3), iv(2), iv(4), iv(4), iv(1), iv(2), iv(5), iv(1), n},
	}
}

func TestAlphaReferensiKrippendorff2011(t *testing.T) {
	units := matrixToUnits(krippendorff2011())
	order := []string{"1", "2", "3", "4", "5"}
	nom, err := KrippendorffAlpha(units, Nominal, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !near(nom.Alpha, 0.743421052631579, 1e-12) || nom.Values != 40 || nom.Units != 11 {
		t.Errorf("nominal = %+v; mau α 0.743421052631579, n 40, 11 unit", nom)
	}
	ord, err := KrippendorffAlpha(units, Ordinal, order)
	if err != nil {
		t.Fatal(err)
	}
	if !near(ord.Alpha, 0.8153875037548814, 1e-12) {
		t.Errorf("ordinal = %.16f; mau 0.8153875037548814 (publikasi .815)", ord.Alpha)
	}
}

// Contoh biner 2 coder, 10 unit (Krippendorff 2011, §A): α = 0.095.
func TestAlphaReferensiBiner(t *testing.T) {
	a := []int{0, 1, 0, 0, 0, 0, 0, 0, 1, 0}
	b := []int{1, 1, 1, 0, 0, 1, 0, 0, 0, 0}
	units := make([][]string, len(a))
	for i := range a {
		units[i] = []string{strconv.Itoa(a[i]), strconv.Itoa(b[i])}
	}
	r, err := KrippendorffAlpha(units, Nominal, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 1 − (n−1)·o01·2 / (2·n0·n1) = 1 − 19·8/(2·14·6) = 0.0952380952…
	if !near(r.Alpha, 1-19.0*8/(2*14*6), 1e-12) || math.Round(r.Alpha*1000)/1000 != 0.095 {
		t.Errorf("α biner = %v; mau 0.095", r.Alpha)
	}
}

// Kasus acak dibangkitkan dengan paket Python krippendorff==0.8.1 (skrip & seed di berkas fixture).
func TestAlphaReferensiPython(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/krippendorff_ref.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Kasus []struct {
			Name    string   `json:"name"`
			K       int      `json:"k"`
			Data    [][]*int `json:"data"`
			Nominal *float64 `json:"nominal"`
			Ordinal *float64 `json:"ordinal"`
		} `json:"kasus"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Kasus) < 10 {
		t.Fatalf("fixture terlalu sedikit: %d", len(f.Kasus))
	}
	for _, c := range f.Kasus {
		units := matrixToUnits(c.Data)
		var order []string
		for i := 1; i <= c.K; i++ {
			order = append(order, strconv.Itoa(i))
		}
		for _, lv := range []struct {
			l    Level
			want *float64
		}{{Nominal, c.Nominal}, {Ordinal, c.Ordinal}} {
			got, err := KrippendorffAlpha(units, lv.l, order)
			if lv.want == nil {
				if err == nil {
					t.Errorf("%s %s: mau galat tak terdefinisi, dapat %v", c.Name, lv.l, got.Alpha)
				}
				continue
			}
			if err != nil || !near(got.Alpha, *lv.want, 1e-9) {
				t.Errorf("%s %s: α = %v (%v); referensi %v", c.Name, lv.l, got.Alpha, err, *lv.want)
			}
		}
	}
}

func TestAlphaKasusTepi(t *testing.T) {
	// sepakat sempurna dengan variasi → 1
	r, err := KrippendorffAlpha([][]string{{"a", "a"}, {"b", "b", "b"}, {"c", "c"}}, Nominal, nil)
	if err != nil || !near(r.Alpha, 1, 1e-12) {
		t.Errorf("sepakat sempurna: %v %v", r.Alpha, err)
	}
	// tanpa variasi → tak terdefinisi
	if _, err := KrippendorffAlpha([][]string{{"a", "a"}, {"a", "a"}}, Nominal, nil); !errors.Is(err, ErrAlphaTakTerdefinisi) {
		t.Errorf("tanpa variasi: err = %v", err)
	}
	// satu coder per unit → tak terdefinisi
	if _, err := KrippendorffAlpha([][]string{{"a"}, {"b"}}, Nominal, nil); !errors.Is(err, ErrAlphaTakTerdefinisi) {
		t.Errorf("satu coder: err = %v", err)
	}
	if _, err := KrippendorffAlpha([][]string{{"a", "b"}}, Ordinal, nil); err == nil {
		t.Error("ordinal tanpa urutan harus galat")
	}
	if _, err := KrippendorffAlpha([][]string{{"a", "x"}}, Ordinal, []string{"a", "b"}); err == nil {
		t.Error("nilai di luar urutan harus galat")
	}
}

// Referensi sklearn (dok. precision_recall_fscore_support): y_true=[cat,dog,pig,cat,dog,pig],
// y_pred=[cat,pig,dog,cat,cat,dog] → macro P 0.2222, R 0.3333, F1 0.26666….
func TestMacroF1ReferensiSklearn(t *testing.T) {
	gold := []string{"cat", "dog", "pig", "cat", "dog", "pig"}
	pred := []string{"cat", "pig", "dog", "cat", "cat", "dog"}
	var ps []Pair
	for i := range gold {
		ps = append(ps, Pair{Gold: gold[i], Pred: pred[i]})
	}
	cm, skip := NewConfusion(ps, []string{"cat", "dog", "pig"})
	if skip != 0 || cm.N() != 6 {
		t.Fatalf("confusion %+v skip %d", cm, skip)
	}
	if !near(cm.MacroF1(), 0.26666666666666666, 1e-12) {
		t.Errorf("macro-F1 = %v; mau 0.26666…", cm.MacroF1())
	}
	pc := cm.PerClass()
	if !near(pc[0].F1, 0.8, 1e-12) || pc[1].F1 != 0 || pc[2].F1 != 0 || !near(pc[0].Precision, 2.0/3, 1e-12) || pc[0].Recall != 1 {
		t.Errorf("per kelas = %+v", pc)
	}
	if !near(cm.Accuracy(), 2.0/6, 1e-12) {
		t.Errorf("akurasi %v", cm.Accuracy())
	}
}

func TestEvalByGroupKanalBahasa(t *testing.T) {
	cls := []string{"neg", "neu", "pos"}
	ps := []Pair{
		{Gold: "pos", Pred: "pos", Channel: "x", Lang: "id", Author: "a"},
		{Gold: "neg", Pred: "neg", Channel: "x", Lang: "id", Author: "b"},
		{Gold: "neu", Pred: "neu", Channel: "x", Lang: "en", Author: "c"},
		{Gold: "pos", Pred: "neg", Channel: "news", Lang: "id", Author: "d"},
		{Gold: "neg", Pred: "pos", Channel: "news", Lang: "id", Author: "e"},
	}
	ev := EvalByGroup(ps, cls, 200, 7)
	got := map[string]GroupEval{}
	for _, g := range ev {
		got[g.Channel+"/"+g.Lang] = g
	}
	for _, k := range []string{"*/*", "x/*", "news/*", "*/id", "*/en", "x/id", "x/en", "news/id"} {
		if _, ok := got[k]; !ok {
			t.Errorf("kelompok %s tidak ada", k)
		}
	}
	if g := got["x/*"]; g.N != 3 || !near(g.MacroF1, 1, 1e-12) {
		t.Errorf("x: %+v", g)
	}
	if g := got["news/*"]; g.N != 2 || g.MacroF1 != 0 {
		t.Errorf("news: %+v", g)
	}
	all := got["*/*"]
	if math.IsNaN(all.CILow) || all.CILow > all.MacroF1 || all.CIHigh < all.CILow {
		t.Errorf("CI semua: %+v", all)
	}
	// deterministik untuk seed sama
	ev2 := EvalByGroup(ps, cls, 200, 7)
	for i := range ev {
		if ev[i].CILow != ev2[i].CILow && !(math.IsNaN(ev[i].CILow) && math.IsNaN(ev2[i].CILow)) {
			t.Fatalf("bootstrap tidak deterministik: %v vs %v", ev[i].CILow, ev2[i].CILow)
		}
	}
}

// Kuantil tipe 7 = numpy.percentile default: percentile(1..10, [2.5, 97.5]) = [1.225, 9.775].
func TestPersentilReferensiNumpy(t *testing.T) {
	v := []float64{10, 9, 8, 7, 6, 5, 4, 3, 2, 1}
	lo, hi := percentileCI(v)
	if !near(lo, 1.225, 1e-12) || !near(hi, 9.775, 1e-12) {
		t.Errorf("persentil = %v, %v", lo, hi)
	}
}

func TestBootstrapPerPenulis(t *testing.T) {
	// 50 penulis; setiap penulis memposting 20 post yang identik (semua 1 atau semua 0), proporsi 0.4.
	type cl struct{ n, pos int }
	var cs []cl
	for i := 0; i < 50; i++ {
		p := 0
		if i < 20 {
			p = 20
		}
		cs = append(cs, cl{20, p})
	}
	stat := func(s []cl) float64 {
		n, p := 0, 0
		for _, c := range s {
			n += c.n
			p += c.pos
		}
		return float64(p) / float64(n)
	}
	ci := BootstrapClusters(cs, 2000, 1, stat)
	if ci.BValid != 2000 || !(ci.Low < 0.4 && ci.High > 0.4) {
		t.Fatalf("CI klaster = %+v", ci)
	}
	// Bila diperlakukan sebagai 1000 post independen CI jauh lebih sempit: bootstrap per penulis
	// harus lebih lebar (efek desain ≈ 20).
	var flat []cl
	for _, c := range cs {
		for j := 0; j < c.n; j++ {
			v := 0
			if c.pos > 0 {
				v = 1
			}
			flat = append(flat, cl{1, v})
		}
	}
	iid := BootstrapClusters(flat, 2000, 1, stat)
	if (ci.High - ci.Low) < 3*(iid.High-iid.Low) {
		t.Errorf("CI per penulis %v tidak lebih lebar dari CI iid %v", ci.High-ci.Low, iid.High-iid.Low)
	}
	// reproduksibel
	if again := BootstrapClusters(cs, 2000, 1, stat); again != ci {
		t.Errorf("tidak reproduksibel: %+v vs %+v", again, ci)
	}
	if e := BootstrapClusters([]cl{}, 10, 1, stat); !math.IsNaN(e.Low) {
		t.Error("kosong harus NaN")
	}
}

// ACC biner = rumus Forman (2008): p = (q − fpr)/(tpr − fpr). tpr .8, fpr .1, prevalensi benar .3
// → q = .3·.8 + .7·.1 = .31 → ACC memulihkan .3.
func TestACCReferensiFormanBiner(t *testing.T) {
	cls := []string{"neg", "pos"}
	var val []ValItem
	// 10 pos emas: 8 diprediksi pos; 10 neg emas: 1 diprediksi pos
	for i := 0; i < 10; i++ {
		pp := "neg"
		if i < 8 {
			pp = "pos"
		}
		val = append(val, ValItem{Gold: "pos", Pred: pp, Author: "vp" + strconv.Itoa(i)})
		pn := "neg"
		if i < 1 {
			pn = "pos"
		}
		val = append(val, ValItem{Gold: "neg", Pred: pn, Author: "vn" + strconv.Itoa(i)})
	}
	var test []TestItem
	for i := 0; i < 100; i++ {
		p := "neg"
		if i < 31 {
			p = "pos"
		}
		test = append(test, TestItem{Pred: p, Author: "t" + strconv.Itoa(i)})
	}
	r, err := Quantify(test, val, cls, ACC, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !near(r.Raw[1], 0.31, 1e-12) || !near(r.Corrected[1], (0.31-0.1)/(0.8-0.1), 1e-9) || !near(r.Corrected[1], 0.3, 1e-9) || r.Clipped {
		t.Errorf("ACC = %+v; mau pos 0.3", r)
	}
	if !near(r.Corrected[0]+r.Corrected[1], 1, 1e-12) {
		t.Error("tidak di simpleks")
	}
	// q < fpr → dipotong ke 0 (Forman: clip ke [0,1])
	low := make([]TestItem, 100)
	for i := range low {
		low[i] = TestItem{Pred: "neg"}
		if i < 5 {
			low[i].Pred = "pos"
		}
	}
	r2, err := Quantify(low, val, cls, ACC, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !r2.Clipped || !near(r2.Corrected[1], 0, 1e-9) || !near(r2.Corrected[0], 1, 1e-9) {
		t.Errorf("clip = %+v", r2)
	}
}

// ACC 3 kelas: q = Mᵀp dengan p benar (.5,.3,.2) → dipulihkan persis; CI memuat nilai benar.
func TestACCMultikelasDanCI(t *testing.T) {
	cls := []string{"neg", "neu", "pos"}
	// M baris emas: neg → (.8,.15,.05), neu → (.2,.6,.2), pos → (.05,.15,.8); 20 contoh per kelas.
	rows := map[string][]int{"neg": {16, 3, 1}, "neu": {4, 12, 4}, "pos": {1, 3, 16}}
	var val []ValItem
	a := 0
	for g, cnt := range rows {
		for j, c := range cnt {
			for x := 0; x < c; x++ {
				val = append(val, ValItem{Gold: g, Pred: cls[j], Author: "v" + strconv.Itoa(a)})
				a++
			}
		}
	}
	p := []float64{0.5, 0.3, 0.2}
	M := [][]float64{{.8, .15, .05}, {.2, .6, .2}, {.05, .15, .8}}
	q := make([]float64, 3)
	for j := 0; j < 3; j++ {
		for i := 0; i < 3; i++ {
			q[j] += p[i] * M[i][j]
		}
	}
	// q = (.47, .29, .24) → 1000 post dari 250 penulis (4 post per penulis, label sama per penulis)
	var test []TestItem
	counts := []int{int(math.Round(q[0] * 1000)), int(math.Round(q[1] * 1000)), int(math.Round(q[2] * 1000))}
	k := 0
	for j, c := range counts {
		for x := 0; x < c; x++ {
			test = append(test, TestItem{Pred: cls[j], Author: "t" + strconv.Itoa(k/4)})
			k++
		}
	}
	r, err := Quantify(test, val, cls, ACC, 500, DefaultSeed)
	if err != nil {
		t.Fatal(err)
	}
	for i := range p {
		if !near(r.Corrected[i], p[i], 1e-9) {
			t.Errorf("kelas %s: %v; mau %v", cls[i], r.Corrected[i], p[i])
		}
		if !(r.Low[i] <= p[i] && p[i] <= r.High[i]) {
			t.Errorf("CI kelas %s [%v,%v] tidak memuat %v", cls[i], r.Low[i], r.High[i], p[i])
		}
	}
	if r.BValid < 450 || r.Authors != 250 || r.NTest != 1000 || r.NVal != 60 {
		t.Errorf("meta: %+v", r)
	}
	r2, _ := Quantify(test, val, cls, ACC, 500, DefaultSeed)
	if r2.Low[0] != r.Low[0] || r2.High[2] != r.High[2] {
		t.Error("CI tidak reproduksibel untuk seed sama")
	}
}

// PACC: posterior rata-rata menggantikan hitungan. Dengan posterior one-hot hasilnya = ACC; dengan
// posterior lunak q̃ = M̃ᵀp dipulihkan.
func TestPACC(t *testing.T) {
	cls := []string{"neg", "pos"}
	// validasi: emas pos → posterior pos rata-rata .7; emas neg → .2
	var val []ValItem
	for i := 0; i < 10; i++ {
		val = append(val, ValItem{Gold: "pos", Probs: []float64{.3, .7}}, ValItem{Gold: "neg", Probs: []float64{.8, .2}})
	}
	// prevalensi benar .4 → q̃_pos = .4·.7 + .6·.2 = .40
	var test []TestItem
	for i := 0; i < 100; i++ {
		test = append(test, TestItem{Probs: []float64{.6, .4}})
	}
	r, err := Quantify(test, val, cls, PACC, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if r.Method != "PACC" || !near(r.Corrected[1], 0.4, 1e-9) {
		t.Errorf("PACC = %+v", r)
	}
	// posterior yang tidak selaras jumlah kelas diabaikan
	if _, err := Quantify([]TestItem{{Probs: []float64{1}}}, val, cls, PACC, 0, 0); err == nil {
		t.Error("tanpa posterior valid harus galat")
	}
}

func TestQuantifyValidasiKurang(t *testing.T) {
	cls := []string{"neg", "neu", "pos"}
	val := []ValItem{{Gold: "neg", Pred: "neg"}, {Gold: "pos", Pred: "pos"}}
	_, err := Quantify([]TestItem{{Pred: "neg"}}, val, cls, ACC, 0, 0)
	if !errors.Is(err, ErrValidasiKurang) {
		t.Errorf("err = %v; mau ErrValidasiKurang", err)
	}
}

func TestProjectSimplex(t *testing.T) {
	p := projectSimplex([]float64{0.5, 0.8, -0.3})
	s := 0.0
	for _, v := range p {
		if v < 0 {
			t.Fatal("negatif")
		}
		s += v
	}
	if !near(s, 1, 1e-12) || !near(p[0], 0.35, 1e-12) || !near(p[1], 0.65, 1e-12) || p[2] != 0 {
		t.Errorf("proyeksi = %v", p)
	}
}

func TestGerbangAmbang(t *testing.T) {
	cases := []struct {
		a    float64
		want GateStatus
	}{
		{0.95, GateTerbit}, {0.800, GateTerbit}, {0.7999, GateTentatif}, {0.667, GateTentatif},
		{0.6669, GateBlokir}, {0.2, GateBlokir}, {-0.3, GateBlokir}, {math.NaN(), GateBelum},
	}
	for _, c := range cases {
		if got := AlphaGate(c.a); got != c.want {
			t.Errorf("AlphaGate(%v) = %s; mau %s", c.a, got, c.want)
		}
	}
	ok := map[string]int{"x": 150, "news": 120}
	if g := Gate(GateInput{Annotated: 300, Alpha: 0.85, MacroF1: 0.75, PerStratum: ok}); g.Status != GateTerbit || len(g.Reasons) != 0 {
		t.Errorf("terbit: %+v", g)
	}
	if g := Gate(GateInput{Annotated: 300, Alpha: 0.72, MacroF1: 0.75, PerStratum: ok}); g.Status != GateTentatif || g.Label() != "Tentatif" {
		t.Errorf("tentatif: %+v", g)
	}
	if g := Gate(GateInput{Annotated: 300, Alpha: 0.5, MacroF1: 0.9, PerStratum: ok}); g.Status != GateBlokir || g.Label() != "Diblokir" {
		t.Errorf("blokir: %+v", g)
	}
	// syarat lain menurunkan terbit → tentatif, tidak pernah menaikkan
	if g := Gate(GateInput{Annotated: 300, Alpha: 0.9, MacroF1: 0.6, PerStratum: ok}); g.Status != GateTentatif || len(g.Reasons) != 1 {
		t.Errorf("F1 rendah: %+v", g)
	}
	if g := Gate(GateInput{Annotated: 300, Alpha: 0.9, MacroF1: 0.8, PerStratum: map[string]int{"x": 40}}); g.Status != GateTentatif {
		t.Errorf("sampel kurang: %+v", g)
	}
	if g := Gate(GateInput{Annotated: 300, Alpha: 0.9, MacroF1: 0.8, F1PerKanal: map[string]float64{"x": 0.9, "news": 0.5}, PerStratum: ok}); g.Status != GateTentatif || len(g.Reasons) != 1 || g.Reasons[0] != "Macro-F1 kanal news 0,500 di bawah target 0,70." {
		t.Errorf("F1 per kanal: %+v", g)
	}
	if g := Gate(GateInput{Annotated: 300, Alpha: 0.9, MacroF1: math.NaN(), PerStratum: ok}); g.Status != GateTentatif {
		t.Errorf("F1 NaN: %+v", g)
	}
	if g := Gate(GateInput{Annotated: 0, Alpha: math.NaN()}); g.Status != GateBelum || g.Label() != "Belum divalidasi" {
		t.Errorf("belum: %+v", g)
	}
	if g := Gate(GateInput{Annotated: 10, Alpha: math.NaN()}); g.Status != GateBelum {
		t.Errorf("α NaN: %+v", g)
	}
}

// Kelas yang tidak muncul di emas maupun prediksi tidak dihitung (sklearn labels=None):
// y_true=[pos,neg,pos], y_pred=[pos,neg,neg] → F1 pos 2/3, neg 2/3 → macro 0.6667 (bukan /3).
func TestMacroF1KelasAbsen(t *testing.T) {
	cm, _ := NewConfusion([]Pair{{Gold: "pos", Pred: "pos"}, {Gold: "neg", Pred: "neg"}, {Gold: "pos", Pred: "neg"}}, []string{"neg", "neu", "pos"})
	if !near(cm.MacroF1(), 2.0/3, 1e-12) {
		t.Errorf("macro-F1 = %v; mau 0.6667", cm.MacroF1())
	}
	// kelas diprediksi tetapi tidak ada di emas tetap dihitung (F1 0)
	cm2, _ := NewConfusion([]Pair{{Gold: "pos", Pred: "pos"}, {Gold: "pos", Pred: "neu"}}, []string{"neg", "neu", "pos"})
	if !near(cm2.MacroF1(), (2.0/3+0)/2, 1e-12) {
		t.Errorf("macro-F1 = %v", cm2.MacroF1())
	}
	if (Confusion{}).MacroF1() != 0 {
		t.Error("kosong")
	}
}

func TestGerbangAlasanBerkomaDesimal(t *testing.T) {
	g := Gate(GateInput{Annotated: 10, Alpha: 0.5, MacroF1: 0.9})
	if len(g.Reasons) != 1 || g.Reasons[0] != "α = 0,500 < 0,667: reliabilitas anotasi tidak memadai." {
		t.Errorf("alasan blokir: %q", g.Reasons)
	}
	g = Gate(GateInput{Annotated: 10, Alpha: 0.7, MacroF1: 0.9})
	if g.Reasons[0] != "α = 0,700 di antara 0,667 dan 0,800." {
		t.Errorf("alasan tentatif: %q", g.Reasons)
	}
}

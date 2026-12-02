package validasi

import (
	"math"
	"strconv"
	"strings"

	"github.com/opini-riset/opini/internal/analysis"
	"github.com/opini-riset/opini/internal/web"
	"github.com/opini-riset/opini/internal/web/views"
)

var labelKelas = map[string]string{"pos": "Positif", "neu": "Netral", "neg": "Negatif"}

// urutan tampilan: positif, netral, negatif (sama dengan donut KPI).
var urutTampil = []string{"pos", "neu", "neg"}

// Desimal format angka dengan koma desimal ("0,812"); NaN → "—".
func Desimal(x float64, digit int) string {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return "—"
	}
	s := strconv.FormatFloat(x, 'f', digit, 64)
	if s == "-"+strconv.FormatFloat(0, 'f', digit, 64) {
		s = s[1:]
	}
	return strings.Replace(s, ".", ",", 1)
}

// Persen proporsi 0..1 → "33,3%".
func Persen(p float64) string {
	if math.IsNaN(p) {
		return "—"
	}
	return Desimal(p*100, 1) + "%"
}

func pctInt(p float64) int {
	if math.IsNaN(p) {
		return 0
	}
	return int(math.Round(p * 100))
}

// VM view-model panel validasi. Angka terkoreksi hanya diisi bila gerbang terbit/tentatif.
func (r Ringkasan) VM() views.ValidasiVM {
	v := views.ValidasiVM{
		Status: string(r.Gate.Status), Label: r.Gate.Label(), Reasons: r.Gate.Reasons,
		Alpha: Desimal(r.Alpha, 3), MacroF1: Desimal(r.MacroF1, 2), Annotated: r.Annotated, Gold: r.Gold,
		AlphaInfo: r.AlphaLevel + " · " + strconv.Itoa(r.Coders) + " coder · " + strconv.Itoa(r.AlphaUnits) + " unit",
	}
	if r.Gate.Status == analysis.GateBelum {
		v.Reasons = nil // teks penjelas "belum divalidasi" sudah ada di panel
		if r.Annotated > 0 {
			v.Reasons = r.Gate.Reasons
		}
		return v
	}
	for _, g := range r.Eval {
		if g.Channel == "*" && g.Lang == "*" && !math.IsNaN(g.CILow) {
			v.F1CI = Desimal(g.CILow, 2) + "–" + Desimal(g.CIHigh, 2)
		}
	}
	if r.Gate.Status == analysis.GateBlokir {
		return v
	}
	if r.Prev == nil {
		v.Catatan = r.PrevErr
		return v
	}
	p := r.Prev
	v.Method = p.Method
	idx := map[string]int{}
	for i, c := range p.Classes {
		idx[c] = i
	}
	for _, k := range urutTampil {
		i, ok := idx[k]
		if !ok {
			continue
		}
		row := views.ValidasiKelasVM{Key: k, Label: labelKelas[k], Corrected: Persen(p.Corrected[i]), Raw: Persen(p.Raw[i]), Pct: pctInt(p.Corrected[i])}
		if !math.IsNaN(p.Low[i]) {
			row.CI = Desimal(p.Low[i]*100, 1) + "–" + Persen(p.High[i])
			row.CILo, row.CIHi = pctInt(p.Low[i]), pctInt(p.High[i])
		}
		v.Rows = append(v.Rows, row)
	}
	meta := p.Method + " · " + web.FormatPenuh(int64(p.NTest)) + " post berlabel dari " + web.FormatPenuh(int64(p.Authors)) +
		" penulis · " + web.FormatPenuh(int64(p.NVal)) + " label emas"
	if p.B > 0 {
		meta += " · bootstrap per penulis B = " + web.FormatPenuh(int64(p.B)) + ", seed " + strconv.FormatUint(p.Seed, 10)
	}
	if p.Clipped {
		meta += " · solusi dibatasi ke simpleks"
	}
	v.Meta = meta
	return v
}

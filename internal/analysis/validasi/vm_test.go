package validasi

import (
	"math"
	"testing"

	"github.com/opini-riset/opini/internal/analysis"
)

func TestFormatDesimal(t *testing.T) {
	cases := map[string]string{
		Desimal(0.8124, 3): "0,812", Desimal(math.NaN(), 2): "—", Desimal(-0.0001, 2): "0,00", Desimal(-0.25, 3): "-0,250",
		Persen(0.3333): "33,3%", Persen(1): "100,0%", Persen(math.NaN()): "—",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("dapat %q; mau %q", got, want)
		}
	}
}

func ringkasanContoh(st analysis.GateStatus) Ringkasan {
	nan := math.NaN()
	return Ringkasan{
		Annotated: 200, Coders: 2, AlphaUnits: 200, AlphaLevel: "nominal", Alpha: 0.8123, MacroF1: 0.781,
		Eval: []analysis.GroupEval{{Channel: "*", Lang: "*", MacroF1: 0.781, CILow: 0.70, CIHigh: 0.85}, {Channel: "x", Lang: "*", CILow: nan, CIHigh: nan}},
		Prev: &analysis.Prevalence{Method: "ACC", Classes: KelasSentimen, Raw: []float64{0.4, 0.3, 0.3}, Corrected: []float64{0.45, 0.25, 0.30},
			Low: []float64{0.40, nan, 0.26}, High: []float64{0.50, nan, 0.35}, B: 1000, Seed: 42, NTest: 1234, NVal: 200, Authors: 456},
		Gate: analysis.GateResult{Status: st},
	}
}

func TestRingkasanVM(t *testing.T) {
	v := ringkasanContoh(analysis.GateTerbit).VM()
	if v.Status != "terbit" || v.Alpha != "0,812" || v.MacroF1 != "0,78" || v.F1CI != "0,70–0,85" || v.AlphaInfo != "nominal · 2 coder · 200 unit" {
		t.Errorf("ringkas: %+v", v)
	}
	if len(v.Rows) != 3 || v.Rows[0].Key != "pos" || v.Rows[2].Key != "neg" {
		t.Fatalf("urutan baris: %+v", v.Rows)
	}
	pos := v.Rows[0]
	if pos.Corrected != "30,0%" || pos.Raw != "30,0%" || pos.CI != "26,0–35,0%" || pos.CILo != 26 || pos.CIHi != 35 || pos.Pct != 30 {
		t.Errorf("pos: %+v", pos)
	}
	neg := v.Rows[2]
	if neg.Corrected != "45,0%" || neg.CI != "40,0–50,0%" {
		t.Errorf("neg: %+v", neg)
	}
	if v.Rows[1].CI != "" {
		t.Error("CI NaN harus kosong")
	}
	if v.Meta != "ACC · 1.234 post berlabel dari 456 penulis · 200 label emas · bootstrap per penulis B = 1.000, seed 42" {
		t.Errorf("meta: %q", v.Meta)
	}
	// blokir: tanpa baris terkoreksi
	if b := ringkasanContoh(analysis.GateBlokir).VM(); len(b.Rows) != 0 || b.Label != "Diblokir" {
		t.Errorf("blokir: %+v", b)
	}
	// belum tanpa anotasi: tanpa alasan tambahan
	r := Ringkasan{Gate: analysis.Gate(analysis.GateInput{Alpha: math.NaN()}), Alpha: math.NaN(), MacroF1: math.NaN()}
	if b := r.VM(); b.Status != "belum" || len(b.Reasons) != 0 || b.Label != "Belum divalidasi" {
		t.Errorf("belum: %+v", b)
	}
	// tentatif tanpa prevalensi: catatan galat
	tc := ringkasanContoh(analysis.GateTentatif)
	tc.Prev, tc.PrevErr = nil, "kelas ke-1 tanpa contoh emas"
	if b := tc.VM(); len(b.Rows) != 0 || b.Catatan != "kelas ke-1 tanpa contoh emas" {
		t.Errorf("tentatif tanpa prev: %+v", b)
	}
}

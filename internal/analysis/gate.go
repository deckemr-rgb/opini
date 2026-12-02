package analysis

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Ambang gerbang publikasi (KONSEP §8, PROMPT M4; Krippendorff 2004: α ≥ .800 untuk kesimpulan,
// .667 ≤ α < .800 hanya untuk kesimpulan tentatif).
const (
	AlphaTerbit   = 0.800
	AlphaTentatif = 0.667
	// MinPerStratum sampel validasi minimum per strata kanal (KONSEP §8: ≥ 100–150; dipakai batas bawah).
	MinPerStratum = 100
	// F1TargetBaku target macro-F1 bila kodebuku belum menetapkan (ADR-M4-gerbang-validasi).
	F1TargetBaku = 0.70
)

// GateStatus status gerbang.
type GateStatus string

const (
	GateBelum    GateStatus = "belum"    // belum divalidasi (tanpa anotasi / α belum dapat dihitung)
	GateTerbit   GateStatus = "terbit"   // boleh terbit
	GateTentatif GateStatus = "tentatif" // tampil berlabel tentatif
	GateBlokir   GateStatus = "blokir"   // diblokir
)

// AlphaGate status murni dari α (tanpa syarat lain). Toleransi 1e-9 untuk galat pembulatan.
func AlphaGate(alpha float64) GateStatus {
	switch {
	case math.IsNaN(alpha):
		return GateBelum
	case alpha >= AlphaTerbit-1e-9:
		return GateTerbit
	case alpha >= AlphaTentatif-1e-9:
		return GateTentatif
	default:
		return GateBlokir
	}
}

// GateInput bahan keputusan gerbang.
type GateInput struct {
	Annotated  int                // post beranotasi manusia (task terkait)
	Alpha      float64            // NaN bila belum terdefinisi
	MacroF1    float64            // NaN bila belum ada pasangan emas×prediksi
	F1Target   float64            // 0 → F1TargetBaku
	F1PerKanal map[string]float64 // macro-F1 per kanal (KONSEP §8: target berlaku per kanal)
	PerStratum map[string]int     // jumlah sampel tervalidasi per strata kanal
	MinStratum int                // 0 → MinPerStratum
}

// GateResult keputusan + alasan yang ditampilkan apa adanya di UI.
type GateResult struct {
	Status  GateStatus
	Reasons []string
}

// Label teks badge Bahasa Indonesia.
func (g GateResult) Label() string {
	switch g.Status {
	case GateTerbit:
		return "Lolos gerbang · boleh terbit"
	case GateTentatif:
		return "Tentatif"
	case GateBlokir:
		return "Diblokir"
	default:
		return "Belum divalidasi"
	}
}

// Gate menerapkan gerbang: α menentukan status dasar (terbit/tentatif/blokir). Syarat wajib lain
// (macro-F1 ≥ target, sampel per strata kanal ≥ minimum) yang belum terpenuhi menurunkan "terbit"
// menjadi "tentatif" dan dicatat sebagai alasan; tidak pernah menaikkan status.
func Gate(in GateInput) GateResult {
	if in.Annotated == 0 {
		return GateResult{Status: GateBelum, Reasons: []string{"Belum ada anotasi manusia untuk data ini."}}
	}
	if math.IsNaN(in.Alpha) {
		return GateResult{Status: GateBelum, Reasons: []string{"α belum dapat dihitung: butuh ≥ 2 coder pada unit yang sama dan variasi label."}}
	}
	st := AlphaGate(in.Alpha)
	var rs []string
	switch st {
	case GateBlokir:
		rs = append(rs, "α = "+des(in.Alpha, 3)+" < "+des(AlphaTentatif, 3)+": reliabilitas anotasi tidak memadai.")
		return GateResult{Status: st, Reasons: rs}
	case GateTentatif:
		rs = append(rs, "α = "+des(in.Alpha, 3)+" di antara "+des(AlphaTentatif, 3)+" dan "+des(AlphaTerbit, 3)+".")
	}
	target := in.F1Target
	if target <= 0 {
		target = F1TargetBaku
	}
	if math.IsNaN(in.MacroF1) {
		rs = append(rs, "Macro-F1 model belum dapat dihitung (belum ada label emas yang cocok dengan prediksi).")
		st = downgrade(st)
	} else if in.MacroF1 < target {
		rs = append(rs, "Macro-F1 model "+des(in.MacroF1, 3)+" di bawah target "+des(target, 2)+".")
		st = downgrade(st)
	}
	kanal := make([]string, 0, len(in.F1PerKanal))
	for k := range in.F1PerKanal {
		kanal = append(kanal, k)
	}
	sort.Strings(kanal)
	for _, k := range kanal {
		if f := in.F1PerKanal[k]; !math.IsNaN(f) && f < target {
			rs = append(rs, "Macro-F1 kanal "+k+" "+des(f, 3)+" di bawah target "+des(target, 2)+".")
			st = downgrade(st)
		}
	}
	minN := in.MinStratum
	if minN <= 0 {
		minN = MinPerStratum
	}
	keys := make([]string, 0, len(in.PerStratum))
	for k := range in.PerStratum {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if n := in.PerStratum[k]; n < minN {
			rs = append(rs, fmt.Sprintf("Sampel validasi %s = %d < %d.", k, n, minN))
			st = downgrade(st)
		}
	}
	return GateResult{Status: st, Reasons: rs}
}

func downgrade(s GateStatus) GateStatus {
	if s == GateTerbit {
		return GateTentatif
	}
	return s
}

// des angka berkoma desimal Indonesia ("0,742").
func des(x float64, digit int) string {
	return strings.Replace(strconv.FormatFloat(x, 'f', digit, 64), ".", ",", 1)
}

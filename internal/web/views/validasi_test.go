package views

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func renderVal(t *testing.T, v ValidasiVM) string {
	t.Helper()
	var b bytes.Buffer
	if err := ValidasiPanel(v).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestValidasiPanelState(t *testing.T) {
	// nilai nol = belum divalidasi, tanpa angka terkoreksi
	s := renderVal(t, ValidasiVM{})
	for _, want := range []string{`data-gate="belum"`, "Belum divalidasi", "gate-belum", "data-validasi-kosong", "keluaran model mentah"} {
		if !strings.Contains(s, want) {
			t.Errorf("belum: tidak memuat %q", want)
		}
	}
	if strings.Contains(s, "data-corrected") || strings.Contains(s, "α ") {
		t.Error("belum: tidak boleh ada angka terkoreksi/α")
	}

	rows := []ValidasiKelasVM{
		{Key: "pos", Label: "Positif", Corrected: "30,5%", Raw: "33,0%", CI: "25,1–36,2%", Pct: 31, CILo: 25, CIHi: 36},
		{Key: "neg", Label: "Negatif", Corrected: "45,0%", Raw: "40,0%", Pct: 45},
	}
	s = renderVal(t, ValidasiVM{Status: "terbit", Label: "Lolos gerbang · boleh terbit", Alpha: "0,851", MacroF1: "0,78", F1CI: "0,70–0,85", Rows: rows, Meta: "ACC · B = 1.000"})
	for _, want := range []string{`data-gate="terbit"`, "gate-terbit", "α 0,851", "F1 0,78", "(0,70–0,85)", `data-kelas="pos"`, "30,5%", "CI 95% 25,1–36,2%",
		"mentah 33,0%", `style="width:31%;"`, `style="left:25%;width:11%;"`, "ACC · B = 1.000"} {
		if !strings.Contains(s, want) {
			t.Errorf("terbit: tidak memuat %q", want)
		}
	}
	if strings.Count(s, `class="val-ci"`) != 1 {
		t.Error("CI hanya digambar bila tersedia")
	}
	if strings.Contains(s, "Tentatif:") {
		t.Error("terbit tidak berlabel tentatif")
	}

	s = renderVal(t, ValidasiVM{Status: "tentatif", Label: "Tentatif", Alpha: "0,720", Rows: rows, Reasons: []string{"α = 0,720 di antara 0,667 dan 0,800."}})
	for _, want := range []string{"gate-tentatif", "Tentatif:", "α = 0,720 di antara", "data-corrected"} {
		if !strings.Contains(s, want) {
			t.Errorf("tentatif: tidak memuat %q", want)
		}
	}

	s = renderVal(t, ValidasiVM{Status: "blokir", Label: "Diblokir", Alpha: "0,512", Rows: rows, Reasons: []string{"α rendah <x>"}})
	if !strings.Contains(s, "gate-blokir") || strings.Contains(s, "data-corrected") || !strings.Contains(s, "tidak boleh dikutip") {
		t.Errorf("blokir harus menyembunyikan angka terkoreksi: %s", s)
	}
	if strings.Contains(s, "<x>") {
		t.Error("alasan tidak di-escape")
	}

	// tentatif tanpa baris (koreksi gagal) menampilkan catatan
	s = renderVal(t, ValidasiVM{Status: "tentatif", Label: "Tentatif", Catatan: "kelas neu tanpa contoh emas"})
	if !strings.Contains(s, "Koreksi belum dapat dihitung. kelas neu tanpa contoh emas") {
		t.Errorf("catatan: %s", s)
	}
}

func TestHasilPageMemuatPanelValidasi(t *testing.T) {
	var b bytes.Buffer
	vm := HasilVM{ID: "11111111-2222-4333-8444-555555555555", Query: "ppn"}
	if err := HasilPage(contohPage("Hasil pencarian", "", "pencarian"), vm).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	s := b.String()
	if !strings.Contains(s, "Sentimen terkoreksi") || !strings.Contains(s, `id="validasi-panel"`) || !strings.Contains(s, "Belum divalidasi") {
		t.Error("halaman hasil tidak memuat panel validasi")
	}
}

// contohHasilValidasi halaman hasil dengan panel validasi tentatif (juga dipakai screenshot UI).
func contohHasilValidasi() HasilVM {
	return HasilVM{
		ID: "11111111-2222-4333-8444-555555555555", Query: "kenaikan PPN 12%", Mode: "cepat", Status: "selesai", StatusLabel: "Selesai",
		Channels: []HasilChannelVM{{Key: "news", Label: "Berita", Status: "selesai", Found: 180, Target: 200, Total: 180},
			{Key: "youtube", Label: "YouTube", Status: "selesai", Found: 95, Target: 100, Total: 95}},
		KPI: HasilKPIVM{Total: "275", Sources: "88", Engagement: "12,4rb", SentNet: "-9", Pos: 31, Neu: 29, Neg: 40},
		Validasi: ValidasiVM{
			Status: "tentatif", Label: "Tentatif", Alpha: "0,742", AlphaInfo: "nominal · 2 coder · 240 unit", MacroF1: "0,76", F1CI: "0,69–0,82",
			Rows: []ValidasiKelasVM{
				{Key: "pos", Label: "Positif", Corrected: "27,4%", Raw: "31,0%", CI: "22,9–32,1%", Pct: 27, CILo: 23, CIHi: 32},
				{Key: "neu", Label: "Netral", Corrected: "30,1%", Raw: "29,0%", CI: "24,8–35,7%", Pct: 30, CILo: 25, CIHi: 36},
				{Key: "neg", Label: "Negatif", Corrected: "42,5%", Raw: "40,0%", CI: "36,6–48,8%", Pct: 43, CILo: 37, CIHi: 49},
			},
			Reasons: []string{"α = 0,742 di antara 0,667 dan 0,800.", "Sampel validasi youtube = 80 < 100."},
			Meta:    "ACC · 275 post berlabel dari 141 penulis · 240 label emas · bootstrap per penulis B = 1.000, seed 20261202",
		},
	}
}

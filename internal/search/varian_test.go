package search

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/opini-riset/opini/data"
)

func TestKamusVarianCukupDanValid(t *testing.T) {
	ents := parseKamusVarian(data.VarianTSV)
	if len(ents) < 150 {
		t.Fatalf("kamus varian %d entri, mau ≥150", len(ents))
	}
	baris := 0
	for _, ln := range strings.Split(data.VarianTSV, "\n") {
		ln = strings.TrimRight(ln, "\r")
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		baris++
	}
	if baris != len(ents) {
		t.Errorf("%d baris data tetapi %d entri valid (ada baris rusak)", baris, len(ents))
	}
	for _, e := range ents {
		if e.jenis == "hashtag" && !strings.HasPrefix(e.varian, "#") {
			t.Errorf("hashtag tanpa #: %q", e.varian)
		}
	}
}

func TestGantiFrasaBatasKata(t *testing.T) {
	cases := []struct {
		q, k, v, want string
		ok            bool
	}{
		{"kenaikan ppn 12%", "ppn", "pajak pertambahan nilai", "kenaikan pajak pertambahan nilai 12%", true},
		{"ppnbm mobil", "ppn", "x", "ppnbm mobil", false},
		{"harga bbm", "bbm", "bahan bakar minyak", "harga bahan bakar minyak", true},
		{"banjir jakarta, banjir bekasi", "banjir", "genangan", "genangan jakarta, genangan bekasi", true},
		{"makan bergizi gratis", "makan bergizi gratis", "mbg", "mbg", true},
		{"pembanjiran", "banjir", "x", "pembanjiran", false},
	}
	for _, c := range cases {
		got, ok := gantiFrasa(c.q, c.k, c.v)
		if got != c.want || ok != c.ok {
			t.Errorf("gantiFrasa(%q,%q)=%q,%v mau %q,%v", c.q, c.k, got, ok, c.want, c.ok)
		}
	}
}

func TestSaranVarian(t *testing.T) {
	got := SaranVarian("Kenaikan PPN 12%", MaxVariants)
	if len(got) == 0 || len(got) > MaxVariants {
		t.Fatalf("jumlah saran %d", len(got))
	}
	var teks []string
	tag := 0
	for _, v := range got {
		teks = append(teks, v.Teks)
		if v.Jenis == "hashtag" {
			tag++
		}
		if normVarian(v.Teks) == "kenaikan ppn 12%" {
			t.Errorf("saran sama dengan kueri: %q", v.Teks)
		}
	}
	all := strings.Join(teks, "|")
	for _, want := range []string{"kenaikan pajak pertambahan nilai 12%", "naik ppn 12%", "#tolakppn12persen"} {
		if !strings.Contains(all, want) {
			t.Errorf("saran %q tidak ada di %v", want, teks)
		}
	}
	if tag == 0 || tag > 2 {
		t.Errorf("hashtag %d, mau 1..2", tag)
	}
	if s := SaranVarian("   ", 8); s != nil {
		t.Errorf("kueri kosong → %v", s)
	}
	if s := SaranVarian("zzqx tidakdikenal", 8); len(s) != 0 {
		t.Errorf("kueri tak dikenal → %v", s)
	}
}

func TestHandleVarian(t *testing.T) {
	// HTML (htmx): chip checkbox name=variants, teks ter-escape, centangan dipertahankan.
	req := httptest.NewRequest(http.MethodGet, "/api/varian?query=harga+bbm&variants=%3Cb%3Ebbm+naik%3C%2Fb%3E", nil)
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	handleVarian(rec, req)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("kode %d ct %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(body, `name="variants"`) || !strings.Contains(body, "harga bahan bakar minyak") {
		t.Errorf("chip tidak lengkap: %s", body)
	}
	if strings.Contains(body, "<b>") || !strings.Contains(body, "&lt;b&gt;bbm naik") {
		t.Errorf("varian tercentang tidak di-escape: %s", body)
	}
	if !strings.Contains(body, "checked") {
		t.Errorf("varian tercentang hilang: %s", body)
	}

	// JSON
	req = httptest.NewRequest(http.MethodGet, "/api/varian?q=judi+online", nil)
	rec = httptest.NewRecorder()
	handleVarian(rec, req)
	var out struct {
		Query    string `json:"query"`
		Variants []struct{ Teks, Jenis string }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("json: %v (%s)", err, rec.Body.String())
	}
	if out.Query != "judi online" || len(out.Variants) == 0 || out.Variants[0].Teks != "judol" {
		t.Errorf("json tak sesuai: %+v", out)
	}

	// kosong → petunjuk
	req = httptest.NewRequest(http.MethodGet, "/api/varian?query=", nil)
	req.Header.Set("HX-Request", "true")
	rec = httptest.NewRecorder()
	handleVarian(rec, req)
	if !strings.Contains(rec.Body.String(), "Ketik kata kunci") {
		t.Errorf("petunjuk kosong hilang: %s", rec.Body.String())
	}
}

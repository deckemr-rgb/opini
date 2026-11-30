package search

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"unicode"

	"github.com/opini-riset/opini/data"
	"github.com/opini-riset/opini/internal/server"
	"github.com/opini-riset/opini/internal/web/views"
)

// Saran varian kata kunci (PROMPT §5.4A): GET /api/varian?q= → chip yang bisa dicentang (field `variants`).
// Sumber saat ini: kamus lokal data/varian_id.tsv (sinonim/slang/hashtag). LLM lokal menyusul di M5.

func init() {
	server.Extras = append(server.Extras, func(s *server.Server) {
		s.Mux().Handle("GET /api/varian", s.Protected(http.HandlerFunc(handleVarian)))
	})
}

// MaxQueryVarian panjang kueri maksimum yang diproses untuk saran (rune).
const MaxQueryVarian = 200

type varianEntri struct {
	kunci, varian, jenis string
}

var (
	kamusVarianOnce sync.Once
	kamusVarian     []varianEntri
)

// parseKamusVarian membaca TSV kunci<TAB>varian<TAB>jenis; baris rusak/komentar dilewati.
func parseKamusVarian(tsv string) []varianEntri {
	var out []varianEntri
	for _, ln := range strings.Split(tsv, "\n") {
		ln = strings.TrimRight(ln, "\r")
		if ln == "" || (strings.HasPrefix(ln, "#") && !strings.Contains(ln, "\t")) {
			continue
		}
		f := strings.Split(ln, "\t")
		if len(f) != 3 {
			continue
		}
		k, v, j := normVarian(f[0]), strings.TrimSpace(f[1]), strings.TrimSpace(f[2])
		if k == "" || v == "" {
			continue
		}
		switch j {
		case "sinonim", "slang", "hashtag":
		default:
			continue
		}
		out = append(out, varianEntri{kunci: k, varian: v, jenis: j})
	}
	return out
}

func kamus() []varianEntri {
	kamusVarianOnce.Do(func() { kamusVarian = parseKamusVarian(data.VarianTSV) })
	return kamusVarian
}

// normVarian huruf kecil + spasi tunggal.
func normVarian(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// gantiFrasa mengganti kemunculan frasa utuh `k` di `q` (keduanya ternormalisasi) dengan `v`.
// Batas kata: awal/akhir string atau karakter bukan huruf/angka. ok=false bila tidak ada kemunculan.
func gantiFrasa(q, k, v string) (string, bool) {
	var b strings.Builder
	ok := false
	i := 0
	for i <= len(q)-len(k) {
		j := strings.Index(q[i:], k)
		if j < 0 {
			break
		}
		a := i + j
		e := a + len(k)
		if batasKata(q, a-1) && batasKata(q, e) {
			b.WriteString(q[i:a])
			b.WriteString(v)
			i = e
			ok = true
			continue
		}
		b.WriteString(q[i : a+1])
		i = a + 1
	}
	if !ok {
		return q, false
	}
	b.WriteString(q[i:])
	return b.String(), true
}

func batasKata(s string, i int) bool {
	if i < 0 || i >= len(s) {
		return true
	}
	r := rune(s[i])
	if r >= 0x80 { // byte non-ASCII (bagian rune UTF-8) dianggap huruf
		return false
	}
	return !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

// SaranVarian menyusun maksimal `max` saran untuk kueri: sinonim/slang mengganti frasa kunci di kueri,
// hashtag disarankan apa adanya. Saran sama dengan kueri atau duplikat dibuang.
func SaranVarian(query string, max int) []views.VarianVM {
	q := normVarian(query)
	if q == "" || max <= 0 {
		return nil
	}
	if r := []rune(q); len(r) > MaxQueryVarian {
		q = string(r[:MaxQueryVarian])
	}
	seen := map[string]bool{q: true}
	var teks, tag []views.VarianVM
	for _, e := range kamus() {
		var s string
		if e.jenis == "hashtag" {
			if _, ok := gantiFrasa(q, e.kunci, e.kunci); !ok {
				continue
			}
			s = e.varian
		} else {
			r, ok := gantiFrasa(q, e.kunci, e.varian)
			if !ok {
				continue
			}
			s = r
		}
		key := normVarian(s)
		if seen[key] {
			continue
		}
		seen[key] = true
		v := views.VarianVM{Teks: s, Jenis: e.jenis}
		if e.jenis == "hashtag" {
			tag = append(tag, v)
		} else {
			teks = append(teks, v)
		}
	}
	// Campuran: utamakan varian teks, sisakan tempat untuk ≤2 hashtag.
	nTag := min(len(tag), 2)
	nTeks := min(len(teks), max-nTag)
	out := append(teks[:nTeks:nTeks], tag[:min(len(tag), max-nTeks)]...)
	return out
}

// handleVarian GET /api/varian?q= (atau ?query=, nama field input hero). Varian yang sudah dicentang
// (`variants`) dipertahankan di depan. HX-Request → potongan HTML chip; selain itu JSON.
func handleVarian(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := q.Get("q")
	if query == "" {
		query = q.Get("query")
	}
	var items []views.VarianVM
	seen := map[string]bool{}
	for _, v := range q["variants"] {
		v = strings.TrimSpace(v)
		if v == "" || len([]rune(v)) > MaxQueryVarian || seen[normVarian(v)] || len(items) >= MaxVariants {
			continue
		}
		seen[normVarian(v)] = true
		items = append(items, views.VarianVM{Teks: v, Jenis: "sinonim", Checked: true})
	}
	nCentang := len(items)
	for _, v := range SaranVarian(query, MaxVariants) {
		if len(items) >= nCentang+MaxVariants || seen[normVarian(v.Teks)] {
			continue
		}
		seen[normVarian(v.Teks)] = true
		items = append(items, v)
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = views.VarianChips(items, strings.TrimSpace(query) != "").Render(r.Context(), w)
		return
	}
	type saran struct {
		Teks    string `json:"teks"`
		Jenis   string `json:"jenis"`
		Checked bool   `json:"checked,omitempty"`
	}
	out := struct {
		Query    string  `json:"query"`
		Variants []saran `json:"variants"`
	}{Query: query, Variants: []saran{}}
	for _, v := range items {
		out.Variants = append(out.Variants, saran{v.Teks, v.Jenis, v.Checked})
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(out)
}

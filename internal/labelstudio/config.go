package labelstudio

import (
	"encoding/xml"
	"errors"
	"strings"
)

// Choice satu pilihan label: Value = label kanonis yang tersimpan (mis. "neg"), Display = teks di UI.
type Choice struct {
	Value   string
	Display string
}

// FieldLabel/FieldText nama elemen di konfigurasi label (dipakai saat membaca hasil ekspor).
const (
	FieldLabel = "label"
	FieldText  = "text"
)

// ChoicesConfig merakit XML konfigurasi label satu pilihan (Choices) untuk teks post. Tugas memuat data
// $text (dimasking), $meta (kanal · bahasa), dan $url_public (tanpa handle). Pilihan memakai atribut alias
// sehingga hasil ekspor berisi nilai kanonis, bukan teks tampilan.
func ChoicesConfig(instruksi string, choices []Choice) (string, error) {
	if len(choices) < 2 {
		return "", errors.New("butuh ≥ 2 pilihan label")
	}
	var b strings.Builder
	b.WriteString("<View>\n")
	if s := strings.TrimSpace(instruksi); s != "" {
		b.WriteString(`  <Header value="` + attr(s) + `" size="5"/>` + "\n")
	}
	b.WriteString(`  <Text name="meta" value="$meta"/>` + "\n")
	b.WriteString(`  <Text name="` + FieldText + `" value="$text"/>` + "\n")
	b.WriteString(`  <Text name="url" value="$url_public"/>` + "\n")
	b.WriteString(`  <Choices name="` + FieldLabel + `" toName="` + FieldText + `" choice="single-radio" required="true" showInline="true">` + "\n")
	seen := map[string]bool{}
	for _, c := range choices {
		v := strings.TrimSpace(c.Value)
		if v == "" || seen[v] {
			return "", errors.New("nilai pilihan kosong atau ganda: " + v)
		}
		seen[v] = true
		d := strings.TrimSpace(c.Display)
		if d == "" {
			d = v
		}
		b.WriteString(`    <Choice value="` + attr(d) + `" alias="` + attr(v) + `"/>` + "\n")
	}
	b.WriteString("  </Choices>\n</View>")
	return b.String(), nil
}

func attr(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	// EscapeText tidak meloloskan petik ganda dengan entitas bernama; pastikan aman di atribut.
	return strings.ReplaceAll(b.String(), `"`, "&#34;")
}

// SentimentChoices pilihan baku task sentiment (label kanonis sama dengan labels.label: pos/neu/neg).
var SentimentChoices = []Choice{{"pos", "Positif"}, {"neu", "Netral"}, {"neg", "Negatif"}}

package views

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// Total Explorer jujur (ADR-015): angka persis, "lebih dari 10.000" bila dipotong, dan bila total gagal
// dihitung tidak ada angka palsu ("0 hasil"), melainkan keterangan tidak tersedia.
func TestExplorerTotalJujur(t *testing.T) {
	for total, want := range map[string]string{
		"1.234":             ">1.234 hasil<",
		"lebih dari 10.000": ">lebih dari 10.000 hasil<",
		"":                  ">Jumlah hasil tidak tersedia<",
	} {
		var b bytes.Buffer
		if err := ExplorerPage(contohPage("Explorer", "", "explorer"), ExplorerVM{Query: "banjir", Total: total}).Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		s := b.String()
		if !strings.Contains(s, want) {
			i := strings.Index(s, `class="hint" role="status"`)
			t.Errorf("Total %q: harap %q; status: %q", total, want, s[max(0, i):min(len(s), max(0, i)+80)])
		}
		if total == "" && strings.Contains(s, "> hasil<") {
			t.Error("total kosong tetap ditulis sebagai angka kosong + hasil")
		}
	}
}

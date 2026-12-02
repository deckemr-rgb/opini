package pseudo

import "testing"

func TestPublicExportFields(t *testing.T) {
	for _, s := range []string{"=2+2", "  @SUM(A1)", "\tfoo", "\n+123"} {
		if CSVCell(s) != "'"+s {
			t.Fatalf("formula: %q", s)
		}
	}
	for _, s := range []string{"https://user@example.org/berita", "/relatif", "file:///private", "https://example.org/uji%40contoh.id", "https://example.org/?kontak=081234567890"} {
		if ExportURL(s) != "" {
			t.Fatalf("URL pribadi diekspor: %q", s)
		}
	}
	const safe = "https://example.org/riset"
	if ExportURL(safe) != safe {
		t.Fatal("tautan publik hilang")
	}
}

package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestVersionsMencatatAsetDilayani (review M1 r2 P/K-10): sha256 setiap aset vendor & font yang
// di-embed dan dilayani (web/static/vendor, web/static/fonts) tercatat di docs/VERSIONS.md — termasuk
// aset turunan (sprite Lucide subset) yang namanya sama dengan berkas upstream.
func TestVersionsMencatatAsetDilayani(t *testing.T) {
	root := filepath.Join("..", "..")
	vb, err := os.ReadFile(filepath.Join(root, "docs", "VERSIONS.md"))
	if err != nil {
		t.Fatal(err)
	}
	versions := string(vb)
	n := 0
	for _, dir := range []string{"vendor", "fonts"} {
		ents, err := os.ReadDir(filepath.Join(root, "web", "static", dir))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range ents {
			if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			b, err := os.ReadFile(filepath.Join(root, "web", "static", dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			h := sha256.Sum256(b)
			n++
			if !strings.Contains(versions, hex.EncodeToString(h[:])) {
				t.Errorf("web/static/%s/%s: sha256 %x tidak tercatat di docs/VERSIONS.md", dir, e.Name(), h)
			}
		}
	}
	if n == 0 {
		t.Fatal("tidak ada aset diperiksa")
	}
}

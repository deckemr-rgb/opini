package main

import (
	"strings"
	"testing"
)

const mini = `<?xml version="1.0" encoding="utf-8"?>
<!-- @license lucide-static v1.84.0 - ISC -->
<svg xmlns="http://www.w3.org/2000/svg" version="1.1">
  <defs>
    <symbol id="a" viewBox="0 0 24 24">
      <path d="M1" />
    </symbol>
    <symbol id="b" viewBox="0 0 24 24">
      <path d="M2" />
    </symbol>
    <symbol id="c-alias" viewBox="0 0 24 24">
      <use href="#b" />
    </symbol>
  </defs>
</svg>
`

func TestSubset(t *testing.T) {
	out, kept, total, err := Subset([]byte(mini), map[string]bool{"c-alias": true, "tidak-ada": true})
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 || strings.Join(kept, ",") != "b,c-alias" {
		t.Fatalf("kept=%v total=%d", kept, total)
	}
	s := string(out)
	if strings.Contains(s, `id="a"`) || !strings.Contains(s, "@license") || !strings.HasSuffix(s, "  </defs>\n</svg>\n") {
		t.Fatalf("keluaran:\n%s", s)
	}
	// semua simbol diminta → identik dengan sumber
	all, _, _, _ := Subset([]byte(mini), map[string]bool{"a": true, "b": true, "c-alias": true})
	if string(all) != mini {
		t.Fatal("subset penuh harus identik dengan sumber")
	}
}

// TestSpriteMutakhir: sprite ter-commit = hasil subset atas kode saat ini (ikon baru → jalankan ulang alat).
func TestSpriteMutakhir(t *testing.T) {
	t.Chdir("../../..")
	if err := run(true, ""); err != nil {
		t.Fatal(err)
	}
}

package e2e

import (
	"strings"
	"testing"

	"github.com/opini-riset/opini/internal/collect/fixture"
)

func TestCompareRawURLs(t *testing.T) {
	raw := map[string]*rawURL{
		rawKey("youtube", "abc123"):   {urls: []string{"https://www.youtube.com/watch?v=abc123"}},
		rawKey("news", "n1"):          {urls: []string{"https://kompas.com/a?x=1"}},
		rawKey("news", "g1"):          {urls: []string{"https://news.google.com/rss/articles/CBM"}, unresolved: true},
		rawKey("news", "tdk-resolve"): {urls: []string{"https://kompas.com/b"}},
	}
	db := map[int64]dbPost{
		1: {platform: "youtube", nativeID: "abc123", sourceURL: "https://www.youtube.com/watch?v=abc123", resolved: true},
		2: {platform: "news", nativeID: "n1", sourceURL: "https://kompas.com/a?x=1", resolved: true},
		3: {platform: "news", nativeID: "g1", sourceURL: "https://detik.com/artikel", resolved: true},
		4: {platform: "news", nativeID: "tdk-resolve", sourceURL: "https://kompas.com/c", resolved: true},
	}
	ok := []cardInfo{
		{ID: "card-1", Href: "https://www.youtube.com/watch?v=abc123"},
		{ID: "card-2", Href: "https://kompas.com/a?x=1"},
		{ID: "card-3", Href: "https://detik.com/artikel"},
	}
	if r := compareRawURLs(ok, db, raw); !r.pass() || r.resolved != 1 || r.checked != 3 {
		t.Fatalf("harus lulus: %+v", r)
	}
	// Regresi R3: upsert membuang ?v= → DB dan kartu sama-sama https://www.youtube.com/watch (cek DB lolos).
	db[1] = dbPost{platform: "youtube", nativeID: "abc123", sourceURL: "https://www.youtube.com/watch", resolved: true}
	r3 := append([]cardInfo{{ID: "card-1", Href: "https://www.youtube.com/watch"}}, ok[1:]...)
	if r := compareRawURLs(r3, db, raw); r.pass() || len(r.bad) != 1 || !strings.Contains(r.bad[0], "watch?v=abc123") {
		t.Fatalf("regresi R3 harus tertangkap: %+v", r)
	}
	// URL mentah final (bukan redirect) tidak boleh diganti walau DB berkata lain.
	if r := compareRawURLs([]cardInfo{{ID: "card-4", Href: "https://kompas.com/c"}}, db, raw); len(r.bad) != 1 {
		t.Fatalf("pengecualian resolve hanya untuk URL mentah belum final: %+v", r)
	}
	// Hampa: tanpa kartu YouTube → gagal.
	if r := compareRawURLs(ok[1:], db, raw); r.pass() {
		t.Fatal("tanpa kartu YouTube tidak boleh lulus")
	}
	// Kartu tanpa padanan fixture → gagal.
	db[9] = dbPost{platform: "news", nativeID: "asing"}
	if r := compareRawURLs([]cardInfo{{ID: "card-9", Href: "https://x.example"}}, db, raw); len(r.bad) != 1 {
		t.Fatalf("kartu asing: %+v", r)
	}
}

// TestFixtureRawURLs: URL mentah fixture YouTube memuat ?v=<native_id> (sumber kebenaran pemeriksaan).
func TestFixtureRawURLs(t *testing.T) {
	dir, err := fixture.FindDir(".")
	if err != nil {
		t.Skip(err)
	}
	raw, err := fixtureRawURLs(dir)
	if err != nil {
		t.Fatal(err)
	}
	yt := 0
	for k, r := range raw {
		if strings.HasPrefix(k, "youtube\x00") {
			yt++
			id := strings.TrimPrefix(k, "youtube\x00")
			if r.urls[0] != "https://www.youtube.com/watch?v="+id {
				t.Fatalf("URL mentah youtube %q", r.urls[0])
			}
		}
	}
	if yt == 0 || raw[rawKey("news", fixture.XSSNativeID)] == nil {
		t.Fatalf("fixture tidak lengkap: youtube=%d", yt)
	}
}

package e2e

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/collect/fixture"
	"github.com/opini-riset/opini/internal/collect/news"
)

func TestCompareRawURLs(t *testing.T) {
	const (
		ytURL     = "https://www.youtube.com/watch?v=abc123"
		gdeltURL  = "https://kompas.com/a?x=1"
		gnewsURL  = "https://news.google.com/rss/articles/CBM"
		portalURL = "https://www.detik.com/berita/d-1/banjir"
	)
	golden := []goldenURL{
		{Collector: "ytdlp", URL: ytURL},
		{Collector: "gdelt", URL: gdeltURL},
		{Collector: "gnews", URL: gnewsURL, Unresolved: true},
		{Collector: "gdelt", URL: "https://kompas.com/b"},
		{Collector: "portal", URL: portalURL},
	}
	db := map[int64]dbPost{
		1: {platform: "youtube", collector: "ytdlp", nativeID: "abc123", sourceURL: ytURL, resolved: true},
		2: {platform: "news", collector: "gdelt", nativeID: news.NativeID(gdeltURL), sourceURL: gdeltURL, resolved: true},
		3: {platform: "news", collector: "gnews", nativeID: news.NativeID(gnewsURL), sourceURL: "https://detik.com/artikel", resolved: true},
		4: {platform: "news", collector: "gdelt", nativeID: news.NativeID("https://kompas.com/b"), sourceURL: "https://kompas.com/c", resolved: true},
		5: {platform: "news", collector: "portal", nativeID: news.NativeID(portalURL), sourceURL: portalURL, resolved: true},
	}
	ok := []cardInfo{
		{ID: "card-1", Href: ytURL},
		{ID: "card-2", Href: gdeltURL},
		{ID: "card-3", Href: "https://detik.com/artikel"},
		{ID: "card-5", Href: portalURL},
	}
	if r := compareRawURLs(ok, db, golden); !r.pass() || r.resolved != 1 || r.checked != 4 {
		t.Fatalf("harus lulus: %+v", r)
	}
	// Regresi R3: upsert membuang ?v= → DB dan kartu sama-sama https://www.youtube.com/watch (cek DB lolos).
	db[1] = dbPost{platform: "youtube", collector: "ytdlp", nativeID: "abc123", sourceURL: "https://www.youtube.com/watch", resolved: true}
	r3 := append([]cardInfo{{ID: "card-1", Href: "https://www.youtube.com/watch"}}, ok[1:]...)
	if r := compareRawURLs(r3, db, golden); r.pass() || len(r.bad) != 1 || !strings.Contains(r.bad[0], "card-1") {
		t.Fatalf("regresi R3 harus tertangkap: %+v", r)
	}
	// P/K-06: regresi PARSER portal (path artikel terbuang → halaman indeks): DB, kartu, dan keluaran
	// parser sama-sama menunjuk indeks — tetap tertangkap karena oracle-nya golden, bukan parser.
	idx := "https://www.detik.com/"
	db[6] = dbPost{platform: "news", collector: "portal", nativeID: news.NativeID(idx), sourceURL: idx, resolved: true}
	if r := compareRawURLs([]cardInfo{{ID: "card-6", Href: idx}}, db, golden); len(r.bad) != 1 {
		t.Fatalf("regresi parser portal harus tertangkap: %+v", r)
	}
	// href golden tetapi milik item lain (kartu menunjuk artikel post lain) → gagal.
	if r := compareRawURLs([]cardInfo{{ID: "card-2", Href: "https://kompas.com/b"}}, db, golden); len(r.bad) != 1 {
		t.Fatalf("href milik item lain harus gagal: %+v", r)
	}
	// URL golden final (bukan redirect) tidak boleh diganti walau DB berkata lain.
	if r := compareRawURLs([]cardInfo{{ID: "card-4", Href: "https://kompas.com/c"}}, db, golden); len(r.bad) != 1 {
		t.Fatalf("pengecualian resolve hanya untuk URL golden belum final: %+v", r)
	}
	// Hampa: tanpa kartu YouTube / tanpa kartu portal → gagal.
	db[1] = dbPost{platform: "youtube", collector: "ytdlp", nativeID: "abc123", sourceURL: ytURL, resolved: true}
	if r := compareRawURLs(ok[1:], db, golden); r.pass() {
		t.Fatal("tanpa kartu YouTube tidak boleh lulus")
	}
	if r := compareRawURLs(ok[:3], db, golden); r.pass() {
		t.Fatal("tanpa kartu portal tidak boleh lulus")
	}
	// Kartu tanpa padanan golden → gagal.
	db[9] = dbPost{platform: "news", collector: "gdelt", nativeID: "asing"}
	if r := compareRawURLs([]cardInfo{{ID: "card-9", Href: "https://x.example"}}, db, golden); len(r.bad) != 1 {
		t.Fatalf("kartu asing: %+v", r)
	}
}

// TestGoldenCocokFixture: keluaran parser produksi atas testdata (fixture.Load) = daftar golden tulisan
// tangan, per collector, termasuk item portal. Regresi parser (portal membuang path artikel, youtube
// kehilangan ?v=, gdelt mengubah URL) gagal di sini tanpa perlu browser.
func TestGoldenCocokFixture(t *testing.T) {
	dir, err := fixture.FindDir(".")
	if err != nil {
		t.Skip(err)
	}
	cols, err := fixture.Load(dir, time.Now(), 0)
	if err != nil {
		t.Fatal(err)
	}
	var got, want []string
	for _, c := range cols {
		for _, it := range c.Items {
			got = append(got, c.Name()+" "+it.URL)
		}
	}
	for _, g := range goldenURLs {
		want = append(want, g.Collector+" "+g.URL)
	}
	slices.Sort(got)
	slices.Sort(want)
	for _, w := range want {
		if _, ok := slices.BinarySearch(got, w); !ok {
			t.Errorf("golden tidak dihasilkan fixture: %s", w)
		}
	}
	for _, g := range got {
		if _, ok := slices.BinarySearch(want, g); !ok {
			t.Errorf("item fixture tanpa golden: %s", g)
		}
	}
	per := map[string]int{}
	for _, g := range goldenURLs {
		per[g.Collector]++
	}
	if per["portal"] < 6 || per["gdelt"] == 0 || per["gnews"] == 0 || per["ytdlp"] == 0 {
		t.Fatalf("golden tidak mencakup semua sumber: %v", per)
	}
}

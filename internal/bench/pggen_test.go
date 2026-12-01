package bench

import (
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/ingest"
)

func TestGenPostDeterministik(t *testing.T) {
	p := GenParams{Seed: 42}
	for _, i := range []int{0, 1, 17, 999, 123456} {
		a, b := GenPost(p, i), GenPost(p, i)
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("post %d tidak deterministik:\n%+v\n%+v", i, a, b)
		}
	}
	// urutan pembuatan tidak berpengaruh (per indeks)
	x := GenPost(p, 500)
	_ = GenPost(p, 3)
	if y := GenPost(p, 500); !reflect.DeepEqual(x, y) {
		t.Fatal("post 500 berubah setelah membuat post lain")
	}
	if reflect.DeepEqual(GenPost(GenParams{Seed: 42}, 7), GenPost(GenParams{Seed: 43}, 7)) {
		t.Fatal("seed berbeda menghasilkan post identik")
	}
}

func TestGenPostDistribusi(t *testing.T) {
	const n = 20000
	p := GenParams{Seed: 42}.withDefaults()
	count := map[string]int{}
	ids := map[string]bool{}
	lens := map[string][]int{}
	var minT, maxT time.Time
	links, artikel, newsN := 0, 0, 0
	for i := 0; i < n; i++ {
		it := GenPost(p, i)
		count[it.Platform]++
		key := it.Platform + "|" + it.NativeID
		if ids[key] {
			t.Fatalf("native_id ganda: %s (post %d)", key, i)
		}
		ids[key] = true
		if it.NativeID == "" || it.URL == "" || it.Text == "" {
			t.Fatalf("post %d tidak lengkap: %+v", i, it)
		}
		src, pub, _ := ingest.StoredURLs(it)
		if src == "" || pub == "" {
			t.Fatalf("post %d (%s) tanpa URL publik/sumber aman: %q", i, it.Platform, it.URL)
		}
		if it.Platform != collect.News && it.Author.Handle != "" && strings.Contains(src, it.Author.Handle) {
			t.Fatalf("post %d: source_url memuat handle: %s", i, src)
		}
		if it.Platform == collect.YouTube && ingest.YouTubeID(it.URL) != it.NativeID {
			t.Fatalf("ID YouTube tidak valid: %s", it.URL)
		}
		lens[it.Platform] = append(lens[it.Platform], utf8.RuneCountInString(it.Text))
		if minT.IsZero() || it.CreatedAt.Before(minT) {
			minT = it.CreatedAt
		}
		if it.CreatedAt.After(maxT) {
			maxT = it.CreatedAt
		}
		if len(ingest.ExtractLinks(it.Text)) > 0 {
			links++
		}
		if it.Platform == collect.News {
			newsN++
			if it.TextOrigin == "article" {
				artikel++
			}
		}
	}
	for _, s := range PlatformShare {
		got := float64(count[s.Platform]) / n * 100
		if got < float64(s.Pct)*0.85-0.5 || got > float64(s.Pct)*1.15+0.5 {
			t.Errorf("porsi %s = %.1f%%, harapan ≈%d%%", s.Platform, got, s.Pct)
		}
	}
	// rentang 90 hari sebelum End
	if minT.Before(p.End.Add(-91*24*time.Hour)) || !maxT.Before(p.End) {
		t.Errorf("tanggal di luar rentang: %v .. %v (End %v)", minT, maxT, p.End)
	}
	if span := maxT.Sub(minT); span < 85*24*time.Hour {
		t.Errorf("rentang tanggal terlalu sempit: %v", span)
	}
	for _, l := range lens[collect.X] {
		if l > 280 {
			t.Fatalf("post X %d karakter > 280", l)
		}
	}
	avg := func(xs []int) float64 {
		s := 0
		for _, x := range xs {
			s += x
		}
		return float64(s) / float64(len(xs))
	}
	if a := avg(lens[collect.X]); a < 60 || a > 280 {
		t.Errorf("rata-rata panjang X %.0f tidak realistis", a)
	}
	if a := avg(lens[collect.News]); a < 800 {
		t.Errorf("rata-rata panjang berita %.0f terlalu pendek (campuran cuplikan + artikel penuh)", a)
	}
	if fr := float64(artikel) / float64(newsN); fr < 0.35 || fr > 0.55 {
		t.Errorf("porsi artikel penuh %.2f, harapan ≈0,45", fr)
	}
	if links == 0 {
		t.Error("tidak ada post bertautan (post_links tidak teruji)")
	}
}

func TestGenTopikZipf(t *testing.T) {
	// kueri umum harus jauh lebih sering muncul daripada kueri jarang → selektivitas FTS bervariasi
	p := GenParams{Seed: 42}
	banjir, timnas := 0, 0
	for i := 0; i < 5000; i++ {
		it := strings.ToLower(GenPost(p, i).Title + " " + GenPost(p, i).Text)
		if strings.Contains(it, "banjir") {
			banjir++
		}
		if strings.Contains(it, "timnas") {
			timnas++
		}
	}
	if banjir < 4*timnas || timnas == 0 {
		t.Errorf("distribusi topik tidak Zipf: banjir=%d timnas=%d", banjir, timnas)
	}
}

func TestFTSQueries(t *testing.T) {
	if len(FTSQueries) != 50 {
		t.Fatalf("kueri FTS = %d, harus 50", len(FTSQueries))
	}
	seen := map[string]bool{}
	for _, q := range FTSQueries {
		if strings.TrimSpace(q) == "" || seen[q] {
			t.Fatalf("kueri kosong/ganda: %q", q)
		}
		seen[q] = true
	}
}

func TestIDUnik(t *testing.T) {
	seen := map[string]bool{}
	r := genRand(1, 1)
	for i := 0; i < 200000; i++ {
		id := idUnik(r, i, 11, b62+"-_")
		if len(id) != 11 {
			t.Fatalf("panjang ID %d", len(id))
		}
		if seen[id] {
			t.Fatalf("ID ganda pada %d: %s", i, id)
		}
		seen[id] = true
	}
	if got := idUnik(r, 5, 4, b62[:10]); len(got) != 10 {
		t.Fatalf("ID desimal harus lebar 10 (2^32), dapat %q", got)
	}
}

func TestDistOf(t *testing.T) {
	var d []time.Duration
	for i := 1; i <= 100; i++ {
		d = append(d, time.Duration(i)*time.Millisecond)
	}
	got := distOf(d)
	if got.N != 100 || got.P50 < 50 || got.P50 > 51 || got.P95 < 95 || got.P95 > 96 || got.Max != 100 {
		t.Fatalf("distOf salah: %+v", got)
	}
	if (distOf(nil) != Dist{}) {
		t.Fatal("distOf(nil) harus nol")
	}
}

func TestPGParamsValidate(t *testing.T) {
	ok := PGParams{N: 100, UpsertN: 10, ReupsertN: 5, RowsSQL: "x", CountSQL: "y"}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	if ok.IngestBatch != 25 || ok.FTSRuns != 5 || len(ok.Queries) != 50 {
		t.Fatalf("default salah: %+v", ok)
	}
	for _, bad := range []PGParams{
		{N: 0, RowsSQL: "x", CountSQL: "y"},
		{N: 10, UpsertN: 11, RowsSQL: "x", CountSQL: "y"},
		{N: 10, UpsertN: 5, ReupsertN: 6, RowsSQL: "x", CountSQL: "y"},
		{N: 10},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("parameter %+v seharusnya ditolak", bad)
		}
	}
}

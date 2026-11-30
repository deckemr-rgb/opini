package portal

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/news"
)

// fixtureNow waktu pengambilan fixture (2026-12-01 01:50 WIB).
var fixtureNow = time.Date(2026, 12, 1, 1, 50, 0, 0, WIB)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "portal", name+".html"))
	if err != nil {
		t.Fatalf("baca fixture: %v", err)
	}
	return b
}

func TestParseFixtures(t *testing.T) {
	cases := []struct {
		site     Site
		minItems int
		minImg   int
		minDated int
	}{
		{Detik, 10, 10, 10},
		{Kompas, 15, 15, 15},
		{Antara, 12, 12, 12},
		{Republika, 20, 20, 20},
		{Sindonews, 9, 9, 9},
	}
	for _, tc := range cases {
		t.Run(tc.site.Name, func(t *testing.T) {
			items, err := ParseHTML(tc.site, tc.site.SearchURL("banjir jakarta", 1), readFixture(t, tc.site.Name), fixtureNow)
			if err != nil {
				t.Fatalf("ParseHTML: %v", err)
			}
			img, dated := 0, 0
			for _, it := range items {
				if !strings.HasPrefix(it.URL, "https://") || strings.Contains(strings.TrimPrefix(it.URL, "https://"), "//") {
					t.Errorf("URL tidak absolut/bersih: %q", it.URL)
				}
				if it.Title == "" || it.Text == "" {
					t.Errorf("judul/teks kosong: %+v", it)
				}
				if it.NativeID != news.NativeID(it.URL) || len(it.NativeID) != 64 {
					t.Errorf("NativeID salah untuk %q", it.URL)
				}
				if it.Collector != "portal:"+tc.site.Name || it.Platform != collect.News || it.TextOrigin != "article" {
					t.Errorf("metadata salah: %+v", it)
				}
				if !strings.HasSuffix(it.Outlet, tc.site.Domain) {
					t.Errorf("outlet %q bukan domain %q", it.Outlet, tc.site.Domain)
				}
				if it.ImageURL != "" {
					if !strings.HasPrefix(it.ImageURL, "http") || isPlaceholder(it.ImageURL) {
						t.Errorf("gambar tidak valid: %q", it.ImageURL)
					}
					img++
				}
				if !it.CreatedAt.IsZero() {
					if it.CreatedAt.After(fixtureNow.Add(time.Hour)) || it.CreatedAt.Year() < 2000 {
						t.Errorf("tanggal tidak masuk akal: %v (%q)", it.CreatedAt, it.URL)
					}
					dated++
				}
			}
			t.Logf("%s: item=%d gambar=%d bertanggal=%d contoh=%q %q %v %s", tc.site.Name, len(items), img, dated,
				first(items).Title, first(items).ImageURL, first(items).CreatedAt, first(items).CreatedAtPrecision)
			if len(items) < tc.minItems || img < tc.minImg || dated < tc.minDated {
				t.Fatalf("item=%d (min %d) gambar=%d (min %d) bertanggal=%d (min %d)", len(items), tc.minItems, img, tc.minImg, dated, tc.minDated)
			}
		})
	}
}

func first(items []collect.RawItem) collect.RawItem {
	if len(items) == 0 {
		return collect.RawItem{}
	}
	return items[0]
}

func TestParseSpecifics(t *testing.T) {
	items, err := ParseHTML(Kompas, Kompas.SearchURL("banjir jakarta", 1), readFixture(t, "kompas"), fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, it := range items {
		if strings.HasSuffix(it.URL, "/17151681/jakarta-selatan-siaga-banjir-kali-dan-saluran-air-dikeruk") {
			found = true
			want := time.Date(2026, 11, 26, 17, 15, 0, 0, WIB)
			if !it.CreatedAt.Equal(want) || it.CreatedAtPrecision != PrecExact {
				t.Errorf("tanggal kompas dari URL: %v %s", it.CreatedAt, it.CreatedAtPrecision)
			}
			if it.Outlet != "megapolitan.kompas.com" {
				t.Errorf("outlet: %q", it.Outlet)
			}
		}
	}
	if !found {
		t.Error("artikel kompas contoh tidak ditemukan")
	}

	items, err = ParseHTML(Republika, Republika.SearchURL("banjir jakarta", 1), readFixture(t, "republika"), fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if strings.Contains(it.URL, "berita//") {
			t.Errorf("double slash tidak dirapikan: %q", it.URL)
		}
	}

	items, err = ParseHTML(Sindonews, Sindonews.SearchURL("banjir jakarta", 1), readFixture(t, "sindonews"), fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if strings.Contains(it.ImageURL, "pre-images") {
			t.Errorf("placeholder dipakai sebagai gambar: %q", it.ImageURL)
		}
	}
	if it := first(items); it.CreatedAtPrecision != PrecExact {
		t.Errorf("sindonews presisi: %+v", it)
	}
}

func TestParseIndoDate(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, WIB)
	cases := []struct {
		in   string
		want time.Time
		prec string
	}{
		{"Senin, 30 Nov 2026 14:05 WIB", time.Date(2026, 11, 30, 14, 5, 0, 0, WIB), PrecExact},
		{"Senin, 30 November 2026 - 15:16 WIB", time.Date(2026, 11, 30, 15, 16, 0, 0, WIB), PrecExact},
		{"29 November 2026, 23:00", time.Date(2026, 11, 29, 23, 0, 0, 0, WIB), PrecExact},
		{"Kamis, 3 Desember 2026 | 08:15 WITA", time.Date(2026, 12, 3, 8, 15, 0, 0, WITA), PrecExact},
		{"1 Agt 2026 07.30 WIT", time.Date(2026, 8, 1, 7, 30, 0, 0, WIT), PrecExact},
		{"26 November 2026", time.Date(2026, 11, 26, 0, 0, 0, 0, WIB), PrecDay},
		{"30/11/2026 14:05", time.Date(2026, 11, 30, 14, 5, 0, 0, WIB), PrecExact},
		{"2 jam yang lalu", now.Add(-2 * time.Hour), PrecRelative},
		{"4 jam lalu", now.Add(-4 * time.Hour), PrecRelative},
		{"15 menit yang lalu", now.Add(-15 * time.Minute), PrecRelative},
		{"3 hari lalu", now.Add(-72 * time.Hour), PrecRelative},
		{"sejam yang lalu", now.Add(-time.Hour), PrecRelative},
		{"Baru saja", now, PrecRelative},
	}
	for _, tc := range cases {
		got, prec, ok := ParseIndoDate(tc.in, now)
		if !ok || !got.Equal(tc.want) || prec != tc.prec {
			t.Errorf("%q: got %v %s %v, want %v %s", tc.in, got, prec, ok, tc.want, tc.prec)
		}
	}
	for _, bad := range []string{"", "detikNews", "30 Foo 2026"} {
		if _, p, ok := ParseIndoDate(bad, now); ok || p != PrecUnknown {
			t.Errorf("%q seharusnya tidak dikenali", bad)
		}
	}
}

func TestNativeIDSameAsGDELT(t *testing.T) {
	gdeltURL := "https://Megapolitan.Kompas.com/read/2026/11/26/17151681/jakarta-selatan-siaga-banjir-kali-dan-saluran-air-dikeruk?utm_source=gdelt"
	items, err := ParseHTML(Kompas, Kompas.SearchURL("banjir jakarta", 1), readFixture(t, "kompas"), fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	want := news.NativeID(gdeltURL)
	for _, it := range items {
		if it.NativeID == want {
			return
		}
	}
	t.Fatalf("tidak ada item dengan NativeID GDELT %s", want)
}

// fakeCollector collector uji untuk Multi.
type fakeCollector struct {
	name  string
	items []collect.RawItem
	err   error
}

func (f *fakeCollector) Platform() string           { return collect.News }
func (f *fakeCollector) Name() string               { return f.name }
func (f *fakeCollector) Capabilities() collect.Caps { return collect.Caps{MaxPerQuery: 10} }
func (f *fakeCollector) Collect(ctx context.Context, _ collect.Request, out chan<- collect.RawItem) (string, error) {
	for _, it := range f.items {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case out <- it:
		}
	}
	return "", f.err
}

func collectAll(t *testing.T, c collect.Collector, req collect.Request) ([]collect.RawItem, error) {
	t.Helper()
	out := make(chan collect.RawItem)
	done := make(chan struct{})
	var got []collect.RawItem
	go func() {
		for it := range out {
			got = append(got, it)
		}
		close(done)
	}()
	_, err := c.Collect(context.Background(), req, out)
	close(out)
	<-done
	return got, err
}

func TestMultiOnePortalFails(t *testing.T) {
	a := &fakeCollector{name: "portal:a", items: []collect.RawItem{{NativeID: "1"}, {NativeID: "2"}}}
	b := &fakeCollector{name: "portal:b", err: &collect.Error{Kind: collect.ErrBanned, Err: errors.New("403")}}
	c := &fakeCollector{name: "portal:c", items: []collect.RawItem{{NativeID: "2"}, {NativeID: "3"}}}
	m := &Multi{Collectors: []collect.Collector{a, b, c}}
	if m.Name() != "portal" || m.Platform() != collect.News {
		t.Fatal("nama/platform Multi salah")
	}
	got, err := collectAll(t, m, collect.Request{Query: "x"})
	if err != nil {
		t.Fatalf("satu portal gagal tidak boleh menggagalkan Multi: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("dedup: %d item, want 3", len(got))
	}
	if f := m.Failed(); len(f) != 1 || f[0].Portal != "portal:b" {
		t.Fatalf("Failed: %+v", f)
	}

	all := &Multi{Collectors: []collect.Collector{b, &fakeCollector{name: "portal:d", err: errors.New("x")}}}
	_, err = collectAll(t, all, collect.Request{Query: "x"})
	var me *MultiError
	if err == nil || !errors.As(err, &me) || len(me.Errs) != 2 {
		t.Fatalf("semua gagal harus MultiError: %v", err)
	}
	var ce *collect.Error
	if !errors.As(err, &ce) || ce.Kind != collect.ErrRetry {
		t.Fatalf("kind: %v", err)
	}
}

// TestCollectorHTTP menguji Collector penuh (paginasi, limit, dedup, galat HTTP) lewat server lokal.
func TestCollectorHTTP(t *testing.T) {
	body := readFixture(t, "detik")
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Query().Get("query") == "blokir" {
			http.Error(w, "nope", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(body) // halaman yang sama untuk semua page → berhenti setelah page 2 (tak ada item baru)
	}))
	defer srv.Close()
	site := Detik
	site.SearchURL = func(q string, page int) string {
		return srv.URL + "/search/searchall?query=" + q + "&page=" + string(rune('0'+page))
	}
	c := New(site, Options{Client: srv.Client(), Interval: time.Millisecond, Now: func() time.Time { return fixtureNow }})
	if c.Name() != "portal:detik" {
		t.Fatal(c.Name())
	}
	got, err := collectAll(t, c, collect.Request{Query: "banjir"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) < 10 || hits.Load() != 2 {
		t.Fatalf("item=%d hits=%d", len(got), hits.Load())
	}
	got, _ = collectAll(t, c, collect.Request{Query: "banjir", Limit: 5})
	if len(got) != 5 {
		t.Fatalf("limit: %d", len(got))
	}
	_, err = collectAll(t, c, collect.Request{Query: "blokir"})
	var ce *collect.Error
	if !errors.As(err, &ce) || ce.Kind != collect.ErrBanned {
		t.Fatalf("403 → ErrBanned: %v", err)
	}
}

func TestStructureChanged(t *testing.T) {
	big := "<html><body>" + strings.Repeat("<p>berita lain</p>", 3000) + "</body></html>"
	_, err := ParseHTML(Detik, "https://www.detik.com/search/searchall?query=x", []byte(big), fixtureNow)
	var ce *collect.Error
	if !errors.As(err, &ce) || ce.Kind != collect.ErrPlatformChanged {
		t.Fatalf("want ErrPlatformChanged: %v", err)
	}
}

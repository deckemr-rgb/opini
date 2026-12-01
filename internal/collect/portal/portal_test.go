package portal

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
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

func TestPagesFor(t *testing.T) {
	c := New(Detik, Options{})
	if got := c.pagesFor(40, true); got != DefaultMaxPages {
		t.Fatalf("cepat: %d", got)
	}
	if got := c.pagesFor(400, true); got != 400/12+1+3 {
		t.Fatalf("riset: %d", got)
	}
	if got := c.pagesFor(5000, true); got != RisetMaxPages {
		t.Fatalf("maks: %d", got)
	}
}

func TestFilterPage(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, WIB)
	since := now.AddDate(0, 0, -7)
	it := func(id string, d int) collect.RawItem {
		r := collect.RawItem{NativeID: id}
		if d >= 0 {
			r.CreatedAt = now.AddDate(0, 0, -d)
		}
		return r
	}
	ids := func(xs []collect.RawItem) string {
		var s []string
		for _, x := range xs {
			s = append(s, x.NativeID)
		}
		return strings.Join(s, ",")
	}
	// halaman campuran: item dalam rentang + tanpa tanggal dipertahankan
	if got := ids(FilterPage([]collect.RawItem{it("a", 1), it("x", -1), it("b", 20)}, since, now)); got != "a,x" {
		t.Fatalf("campuran: %s", got)
	}
	// halaman yang seluruh item bertanggalnya di luar rentang: item tanpa tanggal ikut dibuang
	if got := ids(FilterPage([]collect.RawItem{it("b", 20), it("x", -1), it("c", 40)}, since, now)); got != "" {
		t.Fatalf("di luar rentang: %s", got)
	}
	// halaman tanpa tanggal sama sekali: dipertahankan
	if got := ids(FilterPage([]collect.RawItem{it("x", -1), it("y", -1)}, since, now)); got != "x,y" {
		t.Fatalf("tanpa tanggal: %s", got)
	}
}

// TestCollectorDeepPaging: Limit ≥ DeepLimit → paging melewati MaxPages sampai halaman keluar rentang.
func TestCollectorDeepPaging(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, WIB)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		p, _ := strconv.Atoi(r.URL.Query().Get("page"))
		var b strings.Builder
		b.WriteString("<html><body>")
		for i := 0; i < 10; i++ {
			// tiap halaman ≈ 1 hari lebih tua; halaman 9 dst. di luar rentang 7 hari
			ts := now.Add(-time.Duration(p-1)*24*time.Hour - time.Duration(i)*time.Hour).Unix()
			fmt.Fprintf(&b, `<article class="list-content__item"><h3 class="media__title"><a href="https://news.detik.com/berita/d-%d%02d/x">Judul %d-%d</a></h3><div class="media__date"><span d-time="%d"></span></div></article>`, p, i, p, i, ts)
		}
		b.WriteString("</body></html>")
		_, _ = w.Write([]byte(b.String()))
	}))
	defer srv.Close()
	site := Detik
	site.SearchURL = func(q string, page int) string { return srv.URL + "/s?q=" + q + "&page=" + strconv.Itoa(page) }
	c := New(site, Options{Client: srv.Client(), Interval: time.Millisecond, Now: func() time.Time { return now }})
	req := collect.Request{Query: "banjir", Limit: 400, Since: now.AddDate(0, 0, -7), Until: now, Deep: true}
	got, err := collectAll(t, c, req)
	if err != nil {
		t.Fatal(err)
	}
	// halaman 1..8 berisi item dalam rentang (sebagian halaman 8 terpotong), halaman 9 tidak → berhenti.
	if len(got) < 71 || len(got) > 80 || hits.Load() != 9 {
		t.Fatalf("item=%d hits=%d", len(got), hits.Load())
	}
	// mode cepat (Limit kecil) tetap berhenti di MaxPages
	hits.Store(0)
	req.Limit = 40
	got, _ = collectAll(t, c, req)
	if len(got) != 30 || hits.Load() != int32(DefaultMaxPages) {
		t.Fatalf("cepat: item=%d hits=%d", len(got), hits.Load())
	}
}

// TestPagesForCepat (K-07/P-11): mode Cepat (Deep=false) tetap MaxPages berapa pun Limit-nya.
func TestPagesForCepat(t *testing.T) {
	c := New(Detik, Options{})
	if got := c.pagesFor(400, false); got != DefaultMaxPages {
		t.Fatalf("cepat limit besar: %d halaman, mau %d", got, DefaultMaxPages)
	}
}

// pagedServer melayani halaman pencarian detik palsu: halaman p berisi 10 kartu, tiap halaman ≈1 hari
// lebih tua (halaman 1 = hari ini). total = jumlah halaman berisi (selebihnya kosong).
func pagedServer(t *testing.T, now time.Time, total int, hits *atomic.Int32) (*httptest.Server, Site) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		p, _ := strconv.Atoi(r.URL.Query().Get("page"))
		var b strings.Builder
		b.WriteString("<html><body>")
		for i := 0; i < 10 && p <= total; i++ {
			ts := now.Add(-time.Duration(p-1)*24*time.Hour - time.Duration(i)*time.Hour).Unix()
			fmt.Fprintf(&b, `<article class="list-content__item"><h3 class="media__title"><a href="https://news.detik.com/berita/d-%d%02d/x">Judul %d-%d</a></h3><div class="media__date"><span d-time="%d"></span></div></article>`, p, i, p, i, ts)
		}
		b.WriteString("</body></html>")
		_, _ = w.Write([]byte(b.String()))
	}))
	t.Cleanup(srv.Close)
	site := Detik
	site.SearchURL = func(q string, page int) string { return srv.URL + "/s?q=" + q + "&page=" + strconv.Itoa(page) }
	return srv, site
}

// TestCollectorPastRange (K-1): rentang di masa lalu — halaman yang seluruhnya LEBIH BARU dari Until
// dilewati (bukan berhenti), item dalam rentang tetap terkumpul.
func TestCollectorPastRange(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, WIB)
	var hits atomic.Int32
	srv, site := pagedServer(t, now, 80, &hits)
	c := New(site, Options{Client: srv.Client(), Interval: time.Millisecond, Now: func() time.Time { return now }})
	// rentang 30..37 hari lalu: halaman 31..38 (kurang-lebih) berisi item dalam rentang
	req := collect.Request{Query: "banjir", Limit: 400, Deep: true,
		Since: now.AddDate(0, 0, -37), Until: now.AddDate(0, 0, -30)}
	got, err := collectAll(t, c, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) < 60 {
		t.Fatalf("rentang lampau: hanya %d item (hits=%d)", len(got), hits.Load())
	}
	for _, it := range got {
		if it.CreatedAt.Before(req.Since) || it.CreatedAt.After(req.Until) {
			t.Fatalf("item di luar rentang: %s %v", it.NativeID, it.CreatedAt)
		}
	}
	// berhenti setelah halaman pertama yang lebih tua dari Since (tidak sampai RisetMaxPages)
	if h := hits.Load(); h > 40 {
		t.Fatalf("paging tidak berhenti setelah rentang terlewati: hits=%d", h)
	}
}

// TestCollectorPastRangeUnreachable (K-1): rentang lebih tua dari halaman yang bisa dijangkau → galat
// eksplisit, bukan 'selesai' diam-diam dengan 0 item.
func TestCollectorPastRangeUnreachable(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, WIB)
	var hits atomic.Int32
	srv, site := pagedServer(t, now, 1000, &hits)
	c := New(site, Options{Client: srv.Client(), Interval: time.Millisecond, Now: func() time.Time { return now }})
	req := collect.Request{Query: "banjir", Limit: 400, Deep: true,
		Since: now.AddDate(0, 0, -307), Until: now.AddDate(0, 0, -300)}
	got, err := collectAll(t, c, req)
	var ce *collect.Error
	if len(got) != 0 || !errors.As(err, &ce) || ce.Kind != collect.ErrPermanent {
		t.Fatalf("item=%d err=%v", len(got), err)
	}
	if h := hits.Load(); h != RisetMaxPages {
		t.Fatalf("hits=%d, mau %d", h, RisetMaxPages)
	}
}

// TestCollectorCepatLargeLimit (K-07/P-11): mode Cepat dengan Limit besar tidak paging dalam.
func TestCollectorCepatLargeLimit(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, WIB)
	var hits atomic.Int32
	srv, site := pagedServer(t, now, 80, &hits)
	c := New(site, Options{Client: srv.Client(), Interval: time.Millisecond, Now: func() time.Time { return now }})
	req := collect.Request{Query: "banjir", Limit: 400, Since: now.AddDate(0, 0, -30), Until: now}
	got, err := collectAll(t, c, req)
	if err != nil {
		t.Fatal(err)
	}
	if hits.Load() != DefaultMaxPages || len(got) != 10*DefaultMaxPages {
		t.Fatalf("cepat: item=%d hits=%d", len(got), hits.Load())
	}
}

// TestCollector429Breaker (P-5): 429 → limiter bersama ditunda & circuit breaker terbuka; run lain
// (varian/sesi lain) tidak lagi memukul portal dan langsung mendapat ErrRateLimit.
func TestCollector429Breaker(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	site := Detik
	site.SearchURL = func(q string, page int) string { return srv.URL + "/s?page=" + strconv.Itoa(page) }
	c := New(site, Options{Client: srv.Client(), Interval: time.Millisecond})
	_, err := collectAll(t, c, collect.Request{Query: "a"})
	var ce *collect.Error
	if !errors.As(err, &ce) || ce.Kind != collect.ErrRateLimit {
		t.Fatalf("run 1: %v", err)
	}
	// run kedua: breaker terbuka → tidak ada request ke portal. Limiter juga ditunda 120 s, jadi pakai ctx
	// pendek untuk membuktikan run tidak menembak portal (Wait diblok penalti, lalu ctx habis).
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	out := make(chan collect.RawItem, 10)
	_, err = c.Collect(ctx, collect.Request{Query: "b"}, out)
	if err == nil || hits.Load() != 1 {
		t.Fatalf("run 2: err=%v hits=%d (mau 1 request total)", err, hits.Load())
	}
	// setelah penalti limiter habis, breaker tetap menahan run berikutnya tanpa request
	c.limiter = news.NewLimiter(time.Millisecond)
	_, err = collectAll(t, c, collect.Request{Query: "c"})
	if !errors.As(err, &ce) || ce.Kind != collect.ErrRateLimit || hits.Load() != 1 {
		t.Fatalf("run 3: err=%v hits=%d", err, hits.Load())
	}
	if d := retryAfter("Wed, 21 Oct 2099 07:28:00 GMT", time.Now()); d <= 0 {
		t.Fatalf("Retry-After tanggal: %v", d)
	}
}

// TestNewerThanOutlier (K-1): halaman urut terbaru dengan satu artikel lama (pencilan relevansi, mis. detik)
// tetap dianggap "lebih baru dari rentang" sehingga paging menuju rentang lampau tidak berhenti.
func TestNewerThanOutlier(t *testing.T) {
	until := time.Date(2026, 10, 7, 23, 0, 0, 0, WIB)
	var items []collect.RawItem
	for i := 0; i < 11; i++ {
		items = append(items, collect.RawItem{NativeID: strconv.Itoa(i), CreatedAt: until.AddDate(0, 0, 40+i)})
	}
	items = append(items, collect.RawItem{NativeID: "lama", CreatedAt: until.AddDate(0, -3, 0)})
	if !newerThan(items, until) {
		t.Fatal("halaman dengan satu pencilan lama dianggap sudah keluar rentang")
	}
	old := []collect.RawItem{{NativeID: "a", CreatedAt: until.AddDate(0, 0, -30)}, {NativeID: "b", CreatedAt: until.AddDate(0, 0, 3)}}
	if newerThan(old, until) {
		t.Fatal("halaman yang separuh lebih tua dianggap lebih baru")
	}
}

// TestCollector403BreakerBanned (P-5, review r2): breaker yang dibuka oleh HTTP 403 menahan run berikutnya
// dengan ErrBanned (bukan ErrRateLimit) tanpa request baru; 429 sesudahnya tidak menurunkan jenisnya.
func TestCollector403BreakerBanned(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	site := Detik
	site.SearchURL = func(q string, page int) string { return srv.URL + "/s?page=" + strconv.Itoa(page) }
	c := New(site, Options{Client: srv.Client(), Interval: time.Millisecond})
	_, err := collectAll(t, c, collect.Request{Query: "a"})
	var ce *collect.Error
	if !errors.As(err, &ce) || ce.Kind != collect.ErrBanned {
		t.Fatalf("run 1: %v", err)
	}
	c.limiter = news.NewLimiter(time.Millisecond) // lewati penalti limiter; breaker tetap terbuka
	_, err = collectAll(t, c, collect.Request{Query: "b"})
	if !errors.As(err, &ce) || ce.Kind != collect.ErrBanned || hits.Load() != 1 {
		t.Fatalf("run 2 (breaker 403): err=%v kind=%v hits=%d (mau ErrBanned, 1 request total)", err, kindOf(err), hits.Load())
	}
	c.trip(collect.ErrRateLimit, errors.New("HTTP 429"), 0)
	c.limiter = news.NewLimiter(time.Millisecond)
	_, err = collectAll(t, c, collect.Request{Query: "c"})
	if !errors.As(err, &ce) || ce.Kind != collect.ErrBanned {
		t.Fatalf("run 3: 429 menurunkan breaker 403 menjadi %v", kindOf(err))
	}
}

func kindOf(err error) any {
	var ce *collect.Error
	if errors.As(err, &ce) {
		return ce.Kind
	}
	return nil
}

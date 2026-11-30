package news

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

func readFixture(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile("../../../testdata/" + p)
	if err != nil {
		t.Fatalf("baca fixture %s: %v", p, err)
	}
	return b
}

func TestBuildGDELTQuery(t *testing.T) {
	cases := []struct {
		in      []string
		country string
		want    string
	}{
		{[]string{"banjir jakarta", ""}, "indonesia", `"banjir jakarta" sourcecountry:indonesia`},
		{[]string{"banjir", ""}, "indonesia", `banjir sourcecountry:indonesia`},
		{[]string{"banjir jakarta", "banjir  dki"}, "ID", `("banjir jakarta" OR "banjir dki") sourcecountry:ID`},
		{[]string{"banjir jakarta", "Banjir Jakarta"}, "-", `"banjir jakarta"`},
		{[]string{`"kutip" lagi`, ""}, "", `"kutip lagi"`},
	}
	for _, c := range cases {
		if got := BuildGDELTQuery(c.in, c.country); got != c.want {
			t.Errorf("BuildGDELTQuery(%q,%q)=%q, mau %q", c.in, c.country, got, c.want)
		}
	}
}

func TestBuildGDELTURL(t *testing.T) {
	g := &GDELT{Now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }}
	u, _ := url.Parse(g.BuildGDELTURL(collect.Request{Query: "banjir jakarta", Limit: 999}))
	q := u.Query()
	if q.Get("query") != `"banjir jakarta" sourcecountry:indonesia` || q.Get("mode") != "artlist" ||
		q.Get("format") != "json" || q.Get("sort") != "datedesc" || q.Get("maxrecords") != "250" || q.Get("timespan") != "7d" {
		t.Fatalf("URL salah: %s", u)
	}
	since := time.Date(2026, 11, 24, 7, 30, 0, 0, time.FixedZone("WIB", 7*3600))
	u, _ = url.Parse(g.BuildGDELTURL(collect.Request{Query: "banjir", Since: since}))
	q = u.Query()
	if q.Get("startdatetime") != "20261124003000" || q.Get("enddatetime") != "20261201000000" || q.Has("timespan") {
		t.Fatalf("rentang tanggal salah: %s", u)
	}
	if q.Get("maxrecords") != "75" {
		t.Fatalf("maxrecords default salah: %s", q.Get("maxrecords"))
	}
}

func TestParseGDELTFixture(t *testing.T) {
	items, err := ParseGDELT(readFixture(t, "gdelt/artlist_sample.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Fatal("tidak ada item")
	}
	it := items[0]
	if it.Platform != collect.News || it.Collector != "gdelt" || it.TextOrigin != "article" {
		t.Fatalf("field dasar salah: %+v", it)
	}
	if it.CreatedAtPrecision != "exact" || it.CreatedAt.Location() != time.UTC || it.CreatedAt.IsZero() {
		t.Fatalf("tanggal salah: %v %s", it.CreatedAt, it.CreatedAtPrecision)
	}
	if it.Text != it.Title || it.Title == "" || it.Outlet == "" || it.NativeID != NativeID(it.URL) || len(it.NativeID) != 64 {
		t.Fatalf("mapping salah: %+v", it)
	}
	if it.Lang != "id" {
		t.Fatalf("lang = %q", it.Lang)
	}
}

func TestParseGDELTEmpty(t *testing.T) {
	items, err := ParseGDELT(readFixture(t, "gdelt/empty_ID.json"))
	if err != nil || len(items) != 0 {
		t.Fatalf("respons {} harus 0 item tanpa galat: %v %d", err, len(items))
	}
}

func TestGDELTRateLimitDetection(t *testing.T) {
	rl := readFixture(t, "gdelt/error_rate_limit.txt")
	cases := []struct {
		status int
		body   []byte
		kind   collect.ErrKind
	}{
		{200, rl, collect.ErrRateLimit},
		{429, rl, collect.ErrRateLimit},
		{429, []byte("{}"), collect.ErrRateLimit},
		{200, []byte("<html>oops</html>"), collect.ErrRateLimit},
		{200, readFixture(t, "gdelt/error_invalid_country.txt"), collect.ErrPermanent},
		{503, nil, collect.ErrRetry},
	}
	for i, c := range cases {
		err := classifyGDELTBody(c.status, c.body)
		var ce *collect.Error
		if !errors.As(err, &ce) || ce.Kind != c.kind {
			t.Errorf("kasus %d: err=%v, mau kind %d", i, err, c.kind)
		}
	}
	if err := classifyGDELTBody(200, []byte(` {"articles":[]}`)); err != nil {
		t.Fatalf("JSON valid dianggap galat: %v", err)
	}
}

func TestLimiterConcurrent(t *testing.T) {
	const iv = 150 * time.Millisecond
	l := NewLimiter(iv)
	var mu sync.Mutex
	var times []time.Time
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := l.Wait(context.Background()); err != nil {
				t.Error(err)
			}
			mu.Lock()
			times = append(times, time.Now())
			mu.Unlock()
		}()
	}
	wg.Wait()
	sortTimes(times)
	for i := 1; i < len(times); i++ {
		if d := times[i].Sub(times[i-1]); d < iv-10*time.Millisecond {
			t.Fatalf("jarak %d = %v < %v", i, d, iv)
		}
	}
}

func TestLimiterCtxCancel(t *testing.T) {
	l := NewLimiter(time.Hour)
	_ = l.Wait(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := l.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

func sortTimes(ts []time.Time) {
	for i := 1; i < len(ts); i++ {
		for j := i; j > 0 && ts[j].Before(ts[j-1]); j-- {
			ts[j], ts[j-1] = ts[j-1], ts[j]
		}
	}
}

func TestGDELTCollectCacheAndLimiter(t *testing.T) {
	body := readFixture(t, "gdelt/artlist_sample.json")
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	dir := t.TempDir()
	g := &GDELT{Client: srv.Client(), Endpoint: srv.URL, CacheDir: dir, Limiter: NewLimiter(time.Millisecond)}
	run := func(g *GDELT) int {
		out := make(chan collect.RawItem, 300)
		if _, err := g.Collect(context.Background(), collect.Request{Query: "banjir jakarta", Limit: 5}, out); err != nil {
			t.Fatal(err)
		}
		close(out)
		n := 0
		for range out {
			n++
		}
		return n
	}
	if n := run(g); n != 5 {
		t.Fatalf("limit tidak dihormati: %d", n)
	}
	run(g)
	if hits.Load() != 1 {
		t.Fatalf("cache memori tidak dipakai: hits=%d", hits.Load())
	}
	// Instance baru → cache disk.
	g2 := &GDELT{Client: srv.Client(), Endpoint: srv.URL, CacheDir: dir, Limiter: NewLimiter(time.Millisecond)}
	run(g2)
	if hits.Load() != 1 {
		t.Fatalf("cache disk tidak dipakai: hits=%d", hits.Load())
	}
	// TTL habis → request ulang.
	g3 := &GDELT{Client: srv.Client(), Endpoint: srv.URL, CacheDir: dir, Limiter: NewLimiter(time.Millisecond),
		Now: func() time.Time { return time.Now().Add(11 * time.Minute) }}
	run(g3)
	if hits.Load() != 2 {
		t.Fatalf("TTL tidak dihormati: hits=%d", hits.Load())
	}
}

func TestGDELTCollect429(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte("Please limit requests to one every 5 seconds"))
	}))
	defer srv.Close()
	g := &GDELT{Client: srv.Client(), Endpoint: srv.URL, Limiter: NewLimiter(time.Millisecond)}
	_, err := g.Collect(context.Background(), collect.Request{Query: "x"}, make(chan collect.RawItem, 1))
	var ce *collect.Error
	if !errors.As(err, &ce) || ce.Kind != collect.ErrRateLimit {
		t.Fatalf("err = %v", err)
	}
}

func TestNativeIDStable(t *testing.T) {
	a := NativeID("https://WWW.Detik.com/news/a-1?utm_source=x&id=3#top")
	b := NativeID("https://www.detik.com/news/a-1?id=3&utm_medium=y")
	if a != b || len(a) != 64 {
		t.Fatalf("NativeID tidak stabil: %s vs %s", a, b)
	}
	if NativeID("https://www.detik.com/news/a-2") == a {
		t.Fatal("URL berbeda menghasilkan ID sama")
	}
}

func TestCleanGNewsTitle(t *testing.T) {
	cases := [][3]string{
		{"Kementerian PU Siapkan 2 Bendungan - Bisnis.com - Ekonomi", "Bisnis.com - Ekonomi", "Kementerian PU Siapkan 2 Bendungan"},
		{"Judul - dengan - strip - Kompas.com", "Kompas.com", "Judul - dengan - strip"},
		{"Tanpa akhiran", "Detik", "Tanpa akhiran"},
		{"Jakarta Timur - Jakarta Timur", "Jakarta Timur", "Jakarta Timur"},
	}
	for _, c := range cases {
		if got := CleanGNewsTitle(c[0], c[1]); got != c[2] {
			t.Errorf("CleanGNewsTitle(%q)=%q, mau %q", c[0], got, c[2])
		}
	}
}

func TestParseGNewsFixture(t *testing.T) {
	items, err := ParseGNews(readFixture(t, "gnews/banjir_jakarta.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 30 {
		t.Fatalf("jumlah item = %d", len(items))
	}
	seen := map[string]bool{}
	for _, it := range items {
		if it.URLResolved == nil || *it.URLResolved {
			t.Fatal("url_resolved harus false")
		}
		if !strings.HasPrefix(it.URL, "https://news.google.com/rss/articles/") || it.NativeID != NativeID(it.URL) {
			t.Fatalf("URL/NativeID salah: %s", it.URL)
		}
		if it.Outlet == "" || strings.HasPrefix(it.Outlet, "www.") || it.CreatedAtPrecision != "exact" || it.Collector != "gnews" {
			t.Fatalf("item salah: %+v", it)
		}
		if seen[it.NativeID] {
			t.Fatalf("NativeID duplikat")
		}
		seen[it.NativeID] = true
	}
	if items[1].Title != "Video: Pramono Ungkap Jakarta Dilanda 5 Kali Banjir Selama November" || items[1].Outlet != "20.detik.com" {
		t.Fatalf("item[1] = %q / %q", items[1].Title, items[1].Outlet)
	}
	want := time.Date(2026, 11, 30, 6, 50, 45, 0, time.UTC)
	if !items[0].CreatedAt.Equal(want) {
		t.Fatalf("pubDate = %v", items[0].CreatedAt)
	}
}

func TestFilterByDate(t *testing.T) {
	mk := func(d time.Time) collect.RawItem { return collect.RawItem{CreatedAt: d} }
	base := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	items := []collect.RawItem{mk(base.AddDate(0, 0, -5)), mk(base), mk(base.AddDate(0, 0, 5)), mk(time.Time{})}
	got := FilterByDate(items, base.AddDate(0, 0, -1), base.AddDate(0, 0, 1))
	if len(got) != 2 || !got[0].CreatedAt.Equal(base) || !got[1].CreatedAt.IsZero() {
		t.Fatalf("hasil filter salah: %+v", got)
	}
	if len(FilterByDate(items, time.Time{}, time.Time{})) != 4 {
		t.Fatal("tanpa rentang harus utuh")
	}
}

func TestGNewsCollectFilter(t *testing.T) {
	body := readFixture(t, "gnews/banjir_jakarta.xml")
	var gotQ string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQ = r.URL.RawQuery
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	g := &GNews{Client: srv.Client(), Endpoint: srv.URL}
	out := make(chan collect.RawItem, 100)
	if _, err := g.Collect(context.Background(), collect.Request{Query: "banjir jakarta", Limit: 7}, out); err != nil {
		t.Fatal(err)
	}
	close(out)
	if len(out) != 7 {
		t.Fatalf("limit: %d", len(out))
	}
	if !strings.Contains(gotQ, "q=banjir+jakarta") || !strings.Contains(gotQ, "ceid=ID%3Aid") {
		t.Fatalf("query: %s", gotQ)
	}
}

func TestResolveGoogleNews(t *testing.T) {
	// (a) redirect langsung ke artikel.
	art := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) }))
	defer art.Close()
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, art.URL+"/berita/1", http.StatusFound)
	}))
	defer redir.Close()
	u, err := ResolveGoogleNews(context.Background(), redir.Client(), redir.URL+"/rss/articles/xyz")
	if err != nil || u != art.URL+"/berita/1" {
		t.Fatalf("redirect: %q %v", u, err)
	}
	// (b) halaman perantara memuat URL artikel; (c) halaman tanpa URL → ErrNotResolved.
	for _, c := range []struct {
		html, want string
	}{
		{`<html><a href="https://www.w3.org/x">x</a><a href="https://www.kompas.com/read/2026/11/30/banjir">b</a></html>`, "https://www.kompas.com/read/2026/11/30/banjir"},
		{`<html><c-wiz data-n-a-id="CBMi" data-n-a-ts="1" data-n-a-sg="x"></c-wiz><a href="https://news.google.com/x">g</a></html>`, ""},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(c.html)) }))
		got, err := resolveVia(srv, "/rss/articles/AAA")
		srv.Close()
		if c.want == "" {
			if !errors.Is(err, ErrNotResolved) {
				t.Fatalf("harus ErrNotResolved: %q %v", got, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Fatalf("perantara: %q %v", got, err)
		}
	}
}

// resolveVia menguji ResolveGoogleNews pada server lokal yang dianggap host Google.
func resolveVia(srv *httptest.Server, path string) (string, error) {
	client := srv.Client()
	tr := &http.Transport{DialContext: (&rewriteDialer{addr: srv.Listener.Addr().String()}).dial}
	client.Transport = tr
	return ResolveGoogleNews(context.Background(), client, "http://news.google.com"+path)
}

func TestDecodeGNewsIDOldFormat(t *testing.T) {
	// ID format lama: protobuf ber-base64 yang memuat URL langsung.
	raw := append([]byte{0x08, 0x13, 0x22, 0x2a}, []byte("https://www.tempo.co/read/123/banjir-jakarta")...)
	raw = append(raw, 0xd2, 0x01, 0x00)
	id := b64(raw)
	if got := decodeGNewsID("https://news.google.com/rss/articles/" + id + "?oc=5"); got != "https://www.tempo.co/read/123/banjir-jakarta" {
		t.Fatalf("decode = %q", got)
	}
	// Format baru (fixture live) tidak bisa di-decode lokal.
	items, _ := ParseGNews(readFixture(t, "gnews/banjir_jakarta.xml"))
	if got := decodeGNewsID(items[0].URL); got != "" {
		t.Fatalf("format baru tidak boleh menghasilkan URL: %q", got)
	}
}

func TestExtractArticle(t *testing.T) {
	html := `<!doctype html><html lang="id"><head><title>Banjir Rob Rendam Jakarta Utara</title>
<meta property="og:title" content="Banjir Rob Rendam Jakarta Utara">
<meta property="og:image" content="/img/rob.jpg">
<link rel="canonical" href="https://contoh.id/berita/banjir-rob">
<meta property="article:published_time" content="2026-11-30T08:00:00+07:00"></head>
<body><article><h1>Banjir Rob Rendam Jakarta Utara</h1>
<p>Banjir rob kembali merendam permukiman warga di pesisir Jakarta Utara pada Senin pagi. Ketinggian air mencapai lima puluh sentimeter di beberapa titik.</p>
<p>Warga mengeluhkan aktivitas yang terganggu karena air laut pasang bersamaan dengan bulan purnama. Petugas BPBD DKI telah menyiagakan pompa.</p>
<p>Pemerintah provinsi menyatakan pembangunan tanggul laut akan dipercepat untuk mencegah kejadian serupa di masa mendatang.</p>
</article></body></html>`
	info, err := ExtractArticle([]byte(html), "https://contoh.id/berita/banjir-rob?utm_source=x")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(info.Text, "merendam permukiman") || info.Image != "https://contoh.id/img/rob.jpg" ||
		info.Canonical != "https://contoh.id/berita/banjir-rob" || info.Title != "Banjir Rob Rendam Jakarta Utara" || info.Published.IsZero() {
		t.Fatalf("info = %+v", info)
	}
}

func TestEnrichArticleLimitsAndStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/404":
			w.WriteHeader(404)
		case "/pdf":
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write([]byte("%PDF"))
		case "/slow":
			select {
			case <-r.Context().Done():
			case <-time.After(10 * time.Second):
			}
		default:
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html><head><title>T</title></head><body><article><p>" + strings.Repeat("kata ", 200) + "</p></article></body></html>"))
		}
	}))
	defer srv.Close()
	if _, err := EnrichArticle(context.Background(), srv.Client(), srv.URL+"/404"); err == nil {
		t.Fatal("404 harus galat")
	}
	if _, err := EnrichArticle(context.Background(), srv.Client(), srv.URL+"/pdf"); err == nil {
		t.Fatal("PDF harus galat")
	}
	start := time.Now()
	if _, err := EnrichArticle(context.Background(), srv.Client(), srv.URL+"/slow"); err == nil || time.Since(start) > 7*time.Second {
		t.Fatalf("timeout 5 dtk tidak dihormati: %v %v", err, time.Since(start))
	}
	info, err := EnrichArticle(context.Background(), srv.Client(), srv.URL+"/ok")
	if err != nil || !strings.Contains(info.Text, "kata") {
		t.Fatalf("ok: %+v %v", info, err)
	}
}

type rewriteDialer struct{ addr string }

func (d *rewriteDialer) dial(ctx context.Context, network, _ string) (net.Conn, error) {
	var nd net.Dialer
	return nd.DialContext(ctx, network, d.addr)
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

package news

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Fixture respons nyata Google News 2026-12-01 (testdata/gnews):
//   - article_page_kumparan.html: halaman perantara /rss/articles/<id> (dipangkas: <head> awal + elemen
//     data-n-a-* utuh);
//   - batchexecute_kumparan.txt: respons RPC Fbv4je untuk artikel itu;
//   - batchexecute_ditolak.txt: respons RPC dengan signature salah (payload null, kode [3]).
const (
	fixtureKumparanID  = "CBMitwFBVV95cUxPdEZBODN0QmFqMU52YnVRYTZyUTVSaG4za1dlMExGQTk5QmstcjdBemRZNE9HNHFFVUtNUkdKWXNYZ1I0QXN6VWREX2llOUJ3Nk9KS05NdGRsX2FfZW42Zjd5X1ZNOURldE9RU3p3YzlFRzZVLTY5X2h5SFJadC1Ra0V0elhzaTFBeEgwcjFRVlBSX25GdXkyWlAtVF9fVnlhdm9RVHVwZjRvWDVZdHJqb00yRDdCWkXSAb8BQVVfeXFMUHJUMzFLeGpuVjcyYlFoR1F0Mk9GWDl1ZjQ1SXN0MWo1bFZmSkxqME1ZTlVOYXg5V25DZmM4eXJaYzhmaHU5Z0RheGh3akFPTllBWEFNSlhPYm9PNnYwY1NtOHgxYmFBVkFXYjc3SVNqelVDMnQxNjAwd3lmeUVqVWdDbE1oRExTWEZ2dEZSWlJXUWNtT2ZMdXdqa0d6cklScGp2bGs4bm9ydGs2VnhkNUt6MnBLaEdDck5ObnZ3cDg"
	fixtureKumparanURL = "https://kumparan.com/kumparannews/antisipasi-banjir-susulan-satgas-prr-siagakan-faskes-dan-gizi-sumatera-28gHmU3JqO6"
	fixtureKumparanTS  = "1796140599"
	fixtureKumparanSG  = "AdwtSYPUOOp6L6xZvQb8ZJh-1BYP"
)

// gnewsFake server tiruan news.google.com yang menyajikan fixture nyata dan mencatat request.
type gnewsFake struct {
	page, rpc     []byte
	pageN, rpcN   atomic.Int32
	pageStatus    int
	rpcStatus     int
	lastFReq      atomic.Value // string
	lastPageQuery atomic.Value // string
}

func (f *gnewsFake) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/rss/articles/"):
			f.pageN.Add(1)
			f.lastPageQuery.Store(r.URL.RawQuery)
			if f.pageStatus != 0 {
				w.WriteHeader(f.pageStatus)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(f.page)
		case r.Method == http.MethodPost && r.URL.Path == "/_/DotsSplashUi/data/batchexecute":
			f.rpcN.Add(1)
			if err := r.ParseForm(); err != nil {
				t.Errorf("form RPC: %v", err)
			}
			f.lastFReq.Store(r.PostForm.Get("f.req"))
			if f.rpcStatus != 0 {
				w.WriteHeader(f.rpcStatus)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_, _ = w.Write(f.rpc)
		default:
			http.NotFound(w, r)
		}
	})
}

func newGNewsFake(t *testing.T) (*gnewsFake, *httptest.Server) {
	f := &gnewsFake{page: readFixture(t, "gnews/article_page_kumparan.html"), rpc: readFixture(t, "gnews/batchexecute_kumparan.txt")}
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	return f, srv
}

// TestResolveGoogleNewsCurrentFormat regresi M0b(7): linkresolve 314/314 batal karena halaman perantara
// format sekarang tidak memuat <a href> artikel. API publik ResolveGoogleNews (dipakai worker linkresolve)
// harus me-resolve tautan RSS nyata lewat signature halaman + RPC batchexecute. Server TLS lokal dipetakan
// sebagai news.google.com sehingga uji ini berlaku untuk implementasi lama maupun baru.
func TestResolveGoogleNewsCurrentFormat(t *testing.T) {
	f := &gnewsFake{page: readFixture(t, "gnews/article_page_kumparan.html"), rpc: readFixture(t, "gnews/batchexecute_kumparan.txt")}
	srv := httptest.NewTLSServer(f.handler(t))
	defer srv.Close()
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		DialContext:     (&rewriteDialer{addr: srv.Listener.Addr().String()}).dial,
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // hanya test lokal
	}}
	link := "https://news.google.com/rss/articles/" + fixtureKumparanID + "?oc=5"
	u, err := ResolveGoogleNews(context.Background(), client, link)
	if err != nil || u != fixtureKumparanURL {
		t.Fatalf("resolve = %q, %v; ingin %q", u, err, fixtureKumparanURL)
	}
}

func TestGNewsResolverFixture(t *testing.T) {
	f, srv := newGNewsFake(t)
	r := &GNewsResolver{Client: srv.Client(), Base: srv.URL, Cache: NewResolveCache(16, time.Hour, time.Hour)}
	link := "https://news.google.com/rss/articles/" + fixtureKumparanID + "?oc=5"
	u, err := r.Resolve(context.Background(), link)
	if err != nil || u != fixtureKumparanURL {
		t.Fatalf("resolve = %q, %v", u, err)
	}
	if q, _ := f.lastPageQuery.Load().(string); !strings.Contains(q, "hl=id") || !strings.Contains(q, "ceid=ID:id") {
		t.Fatalf("query halaman perantara: %q", q)
	}
	// f.req harus memuat ID, timestamp dan signature dari halaman, dalam struktur RPC Fbv4je.
	freq, _ := f.lastFReq.Load().(string)
	var outer [][][]any
	if err := json.Unmarshal([]byte(freq), &outer); err != nil || len(outer) != 1 || len(outer[0]) != 1 || len(outer[0][0]) != 4 {
		t.Fatalf("f.req tak terurai: %v %q", err, freq)
	}
	if outer[0][0][0] != "Fbv4je" || outer[0][0][3] != "generic" {
		t.Fatalf("rpc: %v", outer[0][0])
	}
	inner, _ := outer[0][0][1].(string)
	for _, want := range []string{`"garturlreq"`, `"` + fixtureKumparanID + `"`, fixtureKumparanTS, `"` + fixtureKumparanSG + `"`} {
		if !strings.Contains(inner, want) {
			t.Fatalf("payload RPC tanpa %s: %s", want, inner)
		}
	}
	// Panggilan kedua (link tanpa ?oc, varian path /articles/) dilayani cache: tidak ada request baru.
	u2, err := r.Resolve(context.Background(), "https://news.google.com/articles/"+fixtureKumparanID)
	if err != nil || u2 != fixtureKumparanURL || f.pageN.Load() != 1 || f.rpcN.Load() != 1 {
		t.Fatalf("cache: %q %v page=%d rpc=%d", u2, err, f.pageN.Load(), f.rpcN.Load())
	}
}

func TestParseGNewsBatchExecute(t *testing.T) {
	u, err := ParseGNewsBatchExecute(readFixture(t, "gnews/batchexecute_kumparan.txt"))
	if err != nil || u != fixtureKumparanURL {
		t.Fatalf("ok: %q %v", u, err)
	}
	for name, body := range map[string]string{
		"ditolak":      string(readFixture(t, "gnews/batchexecute_ditolak.txt")),
		"kosong":       ")]}'\n",
		"html":         "<html>bukan json</html>",
		"tanpa rpc":    `)]}'` + "\n\n" + `[["di",9],["af.httprm",9,"1",2]]`,
		"url google":   `)]}'` + "\n" + `[["wrb.fr","Fbv4je","[\"garturlres\",\"https://news.google.com/x\",1]",null,null,null,"generic"]]`,
		"payload lain": `)]}'` + "\n" + `[["wrb.fr","Fbv4je","[\"lain\",1]",null,null,null,"generic"]]`,
	} {
		if u, err := ParseGNewsBatchExecute([]byte(body)); !errors.Is(err, ErrNotResolved) {
			t.Fatalf("%s: harus ErrNotResolved: %q %v", name, u, err)
		}
	}
	_, err = ParseGNewsBatchExecute(readFixture(t, "gnews/batchexecute_ditolak.txt"))
	if err == nil || !strings.Contains(err.Error(), "[3]") {
		t.Fatalf("galat penolakan harus menyebut kode: %v", err)
	}
}

func TestParseGNewsArticlePage(t *testing.T) {
	art, ok := parseGNewsArticlePage(readFixture(t, "gnews/article_page_kumparan.html"))
	if !ok || art.id != fixtureKumparanID || art.sg != fixtureKumparanSG || art.ts != 1796140599 {
		t.Fatalf("art = %+v ok=%v", art, ok)
	}
	if _, ok := parseGNewsArticlePage([]byte(`<div data-n-a-id="X" data-n-a-ts="abc" data-n-a-sg="y">`)); ok {
		t.Fatal("ts bukan angka harus ditolak")
	}
}

// Penolakan RPC (signature ditolak) → ErrNotResolved permanen, di-cache negatif (tidak diulang).
func TestGNewsResolverRejectedIsPermanent(t *testing.T) {
	f, srv := newGNewsFake(t)
	f.rpc = readFixture(t, "gnews/batchexecute_ditolak.txt")
	r := &GNewsResolver{Client: srv.Client(), Base: srv.URL, Cache: NewResolveCache(16, time.Hour, time.Hour)}
	link := "https://news.google.com/rss/articles/" + fixtureKumparanID
	for i := 0; i < 2; i++ {
		if _, err := r.Resolve(context.Background(), link); !errors.Is(err, ErrNotResolved) || errors.Is(err, ErrResolveRateLimited) {
			t.Fatalf("percobaan %d: %v", i, err)
		}
	}
	if f.pageN.Load() != 1 || f.rpcN.Load() != 1 {
		t.Fatalf("gagal permanen harus di-cache: page=%d rpc=%d", f.pageN.Load(), f.rpcN.Load())
	}
	// Halaman tanpa atribut signature dan tanpa tautan → permanen.
	f2, srv2 := newGNewsFake(t)
	f2.page = []byte(`<!doctype html><html><head><link rel="canonical" href="https://news.google.com/rss/articles/x"></head><body></body></html>`)
	r2 := &GNewsResolver{Client: srv2.Client(), Base: srv2.URL}
	if _, err := r2.Resolve(context.Background(), link); !errors.Is(err, ErrNotResolved) || f2.rpcN.Load() != 0 {
		t.Fatalf("tanpa signature: %v rpc=%d", err, f2.rpcN.Load())
	}
	// Bukan tautan artikel Google News → permanen tanpa request.
	if _, err := r2.Resolve(context.Background(), "https://news.google.com/search?q=banjir"); !errors.Is(err, ErrNotResolved) {
		t.Fatalf("bukan artikel: %v", err)
	}
	// 404 halaman → permanen.
	f2.pageStatus = http.StatusNotFound
	if _, err := r2.Resolve(context.Background(), link); !errors.Is(err, ErrNotResolved) {
		t.Fatalf("404: %v", err)
	}
}

// HTTP 429 → ErrResolveRateLimited (sementara, bukan ErrNotResolved), limiter ditunda, tidak di-cache.
func TestGNewsResolverRateLimited(t *testing.T) {
	for _, where := range []string{"page", "rpc"} {
		f, srv := newGNewsFake(t)
		if where == "page" {
			f.pageStatus = http.StatusTooManyRequests
		} else {
			f.rpcStatus = http.StatusTooManyRequests
		}
		lim := NewLimiter(time.Millisecond)
		r := &GNewsResolver{Client: srv.Client(), Base: srv.URL, Limiter: lim, Cache: NewResolveCache(16, time.Hour, time.Hour)}
		link := "https://news.google.com/rss/articles/" + fixtureKumparanID
		_, err := r.Resolve(context.Background(), link)
		if !errors.Is(err, ErrResolveRateLimited) || errors.Is(err, ErrNotResolved) {
			t.Fatalf("%s: %v", where, err)
		}
		lim.mu.Lock()
		next := lim.next
		lim.mu.Unlock()
		if time.Until(next) < gnewsResolvePenalty-5*time.Second {
			t.Fatalf("%s: limiter tidak ditunda (%v)", where, time.Until(next))
		}
		// Penalti melewati batas waktu → gagal cepat (tanpa menunggu); tidak di-cache: setelah pulih berhasil.
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		_, err = r.Resolve(ctx, link)
		cancel()
		if !errors.Is(err, ErrResolveRateLimited) || errors.Is(err, ErrNotResolved) {
			t.Fatalf("%s: saat ditunda harus gagal cepat sebagai rate limit: %v", where, err)
		}
		f.pageStatus, f.rpcStatus = 0, 0
		r.Limiter = nil
		if u, err := r.Resolve(context.Background(), link); err != nil || u != fixtureKumparanURL {
			t.Fatalf("%s: setelah pulih: %q %v", where, u, err)
		}
	}
}

// Redirect ke halaman /sorry Google dianggap pembatasan laju (bukan galat permanen).
func TestGNewsResolverSorryPage(t *testing.T) {
	var sorryURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sorry/index" {
			_, _ = io.WriteString(w, "<html>unusual traffic</html>")
			return
		}
		http.Redirect(w, r, sorryURL, http.StatusFound)
	}))
	defer srv.Close()
	// Semua host di-dial ke server lokal, sehingga redirect ke www.google.com/sorry tetap terlayani.
	u, _ := url.Parse(srv.URL)
	sorryURL = "http://www.google.com:" + u.Port() + "/sorry/index?continue=x"
	client := &http.Client{Transport: &http.Transport{DialContext: (&rewriteDialer{addr: srv.Listener.Addr().String()}).dial}}
	r := &GNewsResolver{Client: client, Base: srv.URL}
	_, err := r.Resolve(context.Background(), "https://news.google.com/rss/articles/"+fixtureKumparanID)
	if !errors.Is(err, ErrResolveRateLimited) || errors.Is(err, ErrNotResolved) {
		t.Fatalf("sorry: %v", err)
	}
}

func TestResolveCacheLRUAndTTL(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	c := NewResolveCache(2, time.Hour, time.Minute)
	c.now = func() time.Time { return now }
	c.put("a", "https://a.id/1", nil)
	c.put("b", "", ErrNotResolved)
	if u, ok, err := c.get("a"); !ok || err != nil || u != "https://a.id/1" {
		t.Fatalf("a: %q %v %v", u, ok, err)
	}
	if _, ok, err := c.get("b"); !ok || !errors.Is(err, ErrNotResolved) {
		t.Fatalf("b: %v %v", ok, err)
	}
	c.put("c", "https://c.id/1", nil) // kapasitas 2: urutan pakai b, a → "a" paling lama dipakai, dibuang
	if _, ok, _ := c.get("a"); ok {
		t.Fatal("a (paling lama dipakai) harus terbuang")
	}
	now = now.Add(2 * time.Minute) // TTL gagal 1 menit habis, TTL sukses belum
	if _, ok, _ := c.get("b"); ok {
		t.Fatal("entri gagal harus kedaluwarsa")
	}
	if _, ok, _ := c.get("c"); !ok {
		t.Fatal("entri sukses masih berlaku")
	}
	var nilCache *ResolveCache
	nilCache.put("x", "y", nil)
	if _, ok, _ := nilCache.get("x"); ok {
		t.Fatal("cache nil tidak menyimpan")
	}
}

func TestGNewsArticleID(t *testing.T) {
	for in, want := range map[string]string{
		"https://news.google.com/rss/articles/CBMiAB_c-1?oc=5":     "CBMiAB_c-1",
		"https://news.google.com/articles/CBMiAB":                  "CBMiAB",
		"https://news.google.com/__i/rss/rd/articles/CBMiAB?hl=id": "CBMiAB",
		"https://news.google.com/search?q=x":                       "",
		"https://news.google.com/rss/articles/":                    "",
		"https://news.google.com/rss/articles/a%2Fb":               "",
		"::bukan url": "",
	} {
		if got := gnewsArticleID(in); got != want {
			t.Errorf("%s → %q, ingin %q", in, got, want)
		}
	}
}

// Tautan dengan path /articles/ di host selain news.google.com bukan tautan Google News: jangan kirim ID-nya ke
// Google (dan jangan "me-resolve" ke artikel lain). Permanen, tanpa request.
func TestGNewsResolverRejectsNonGoogleHost(t *testing.T) {
	f, srv := newGNewsFake(t)
	r := &GNewsResolver{Client: srv.Client(), Base: srv.URL}
	for _, link := range []string{
		"https://example.com/articles/" + fixtureKumparanID,
		"https://news.google.com.evil.id/rss/articles/" + fixtureKumparanID,
	} {
		u, err := r.Resolve(context.Background(), link)
		if !errors.Is(err, ErrNotResolved) || u != "" {
			t.Fatalf("%s: harus ErrNotResolved: %q %v", link, u, err)
		}
	}
	if f.pageN.Load() != 0 || f.rpcN.Load() != 0 {
		t.Fatalf("tidak boleh ada request: page=%d rpc=%d", f.pageN.Load(), f.rpcN.Load())
	}
}

// Format lama: halaman perantara me-redirect ke penerbit. Status penerbit (mis. 403 anti-bot) tidak relevan —
// URL akhir adalah artikelnya (perilaku kode lama).
func TestGNewsResolverRedirectToPublisherNon200(t *testing.T) {
	pub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer pub.Close()
	gn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, pub.URL+"/berita/2", http.StatusFound)
	}))
	defer gn.Close()
	r := &GNewsResolver{Client: gn.Client(), Base: gn.URL}
	u, err := r.Resolve(context.Background(), "https://news.google.com/rss/articles/xyz")
	if err != nil || u != pub.URL+"/berita/2" {
		t.Fatalf("redirect penerbit 403: %q %v", u, err)
	}
}

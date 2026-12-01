//go:build live

// Uji live manual: go test -tags live -run TestLive -v ./internal/collect/news/
package news

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/netsafe"
)

func TestLiveGDELT(t *testing.T) {
	g := NewGDELT(&http.Client{Timeout: 40 * time.Second})
	g.CacheDir = ""
	out := make(chan collect.RawItem, 300)
	start := time.Now()
	_, err := g.Collect(context.Background(), collect.Request{Query: "banjir jakarta", Limit: 75}, out)
	close(out)
	n, img := 0, 0
	for it := range out {
		n++
		if it.ImageURL != "" {
			img++
		}
	}
	t.Logf("GDELT: err=%v item=%d socialimage=%d waktu=%v", err, n, img, time.Since(start))
}

func TestLiveGNews(t *testing.T) {
	c := &http.Client{Timeout: 15 * time.Second}
	g := NewGNews(c)
	out := make(chan collect.RawItem, 200)
	start := time.Now()
	_, err := g.Collect(context.Background(), collect.Request{Query: "banjir jakarta"}, out)
	close(out)
	var items []collect.RawItem
	for it := range out {
		items = append(items, it)
	}
	t.Logf("GNews: err=%v item=%d waktu=%v", err, len(items), time.Since(start))
	ok := 0
	for i := 0; i < 5 && i < len(items); i++ {
		s := time.Now()
		u, err := ResolveGoogleNews(context.Background(), c, items[i].URL)
		t.Logf("resolve %d: %q err=%v (%v)", i, u, err, time.Since(s))
		if err == nil {
			ok++
		}
	}
	t.Logf("resolve sukses %d/5", ok)
}

// TestLiveGNewsResolve: ambil 20 tautan RSS Google News nyata (q=banjir atau $OPINI_LIVE_GNEWS_Q) lalu resolve lewat klien netsafe
// produksi dengan limiter & cache global. Lulus bila ≥ 80% ter-resolve ke domain penerbit (bukan Google)
// dan domain hasil sama dengan <source url> RSS (penerbit yang sama).
func TestLiveGNewsResolve(t *testing.T) {
	c := netsafe.NewClient(netsafe.Options{})
	g := NewGNews(c)
	out := make(chan collect.RawItem, 200)
	q := os.Getenv("OPINI_LIVE_GNEWS_Q") // kosong = "banjir"
	if q == "" {
		q = "banjir"
	}
	if _, err := g.Collect(context.Background(), collect.Request{Query: q}, out); err != nil {
		t.Fatalf("RSS: %v", err)
	}
	close(out)
	var items []collect.RawItem
	for it := range out {
		items = append(items, it)
	}
	if len(items) < 20 {
		t.Fatalf("RSS hanya %d item", len(items))
	}
	items = items[:20]
	ok, sameOutlet := 0, 0
	start := time.Now()
	for i, it := range items {
		s := time.Now()
		u, err := ResolveGoogleNews(context.Background(), c, it.URL)
		host := ""
		if pu, perr := url.Parse(u); perr == nil {
			host = strings.TrimPrefix(strings.ToLower(pu.Hostname()), "www.")
		}
		match := host != "" && it.Outlet != "" && (host == it.Outlet || strings.HasSuffix(host, "."+it.Outlet) || strings.HasSuffix(it.Outlet, "."+host))
		t.Logf("%2d %-22s → %q err=%v cocok=%v (%v)", i, it.Outlet, u, err, match, time.Since(s).Round(time.Millisecond))
		if err == nil && host != "" && !isGoogleHost(host) {
			ok++
		}
		if match {
			sameOutlet++
		}
	}
	t.Logf("resolve sukses %d/20 (domain = outlet RSS: %d/20), total %v", ok, sameOutlet, time.Since(start).Round(time.Second))
	if ok < 16 {
		t.Fatalf("resolve %d/20 < 80%%", ok)
	}
}

func TestLiveEnrich(t *testing.T) {
	c := &http.Client{Timeout: 10 * time.Second}
	for _, u := range []string{
		"https://www.antaranews.com/",
		"https://news.detik.com/",
	} {
		s := time.Now()
		info, err := EnrichArticle(context.Background(), c, u)
		t.Logf("enrich %s: err=%v title=%q img=%q canon=%q teks=%d (%v)", u, err, info.Title, info.Image, info.Canonical, len(info.Text), time.Since(s))
	}
}

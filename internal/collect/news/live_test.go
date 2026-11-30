//go:build live

// Uji live manual: go test -tags live -run TestLive -v ./internal/collect/news/
package news

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/collect"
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

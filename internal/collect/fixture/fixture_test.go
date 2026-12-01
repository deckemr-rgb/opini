package fixture

import (
	"context"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

func TestLoadDanAlir(t *testing.T) {
	dir, err := FindDir(".")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	cs, err := Load(dir, now, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*Collector{}
	for _, c := range cs {
		got[c.Name()] = c
	}
	for _, n := range []string{"gdelt", "gnews", "ytdlp", "portal"} {
		if got[n] == nil {
			t.Fatalf("collector %s tidak ada", n)
		}
	}
	if len(got["gdelt"].Items) < 2 || len(got["gnews"].Items) < 5 || len(got["ytdlp"].Items) < 5 {
		t.Fatalf("item terlalu sedikit: gdelt=%d gnews=%d yt=%d", len(got["gdelt"].Items), len(got["gnews"].Items), len(got["ytdlp"].Items))
	}
	// post XSS = item portal PERTAMA (prioritas tampilan tertinggi) dan bertanggal terbaru; sisanya item
	// nyata testdata/portal (≤ PortalPerSite per situs, href diperiksa E2E terhadap golden).
	p := got["portal"].Items
	if len(p) < 6 || p[0].Title != XSSTitle || p[0].NativeID != XSSNativeID || !p[0].CreatedAt.Equal(now.Add(-time.Hour)) {
		t.Fatalf("post XSS tidak di depan collector portal / item portal kurang: %d item, pertama %+v", len(p), p[0])
	}
	perHost := map[string]int{}
	for _, it := range p[1:] {
		if it.Title == XSSTitle || !it.CreatedAt.Before(p[0].CreatedAt) {
			t.Errorf("item portal %s: XSS ganda / tidak lebih tua dari post XSS", it.URL)
		}
		perHost[it.Outlet]++
	}
	for h, n := range perHost {
		if n > PortalPerSite {
			t.Errorf("portal %s: %d item > %d", h, n, PortalPerSite)
		}
	}
	if len(perHost) < 5 {
		t.Errorf("item portal hanya dari %d situs: %v", len(perHost), perHost)
	}
	for _, it := range got["gdelt"].Items {
		if it.Title == XSSTitle {
			t.Error("post XSS masih di aliran gdelt")
		}
	}
	for _, c := range cs {
		var newest time.Time
		for _, it := range c.Items {
			if it.Collector != c.Name() {
				t.Errorf("%s: collector item %q", c.Name(), it.Collector)
			}
			if it.Platform != c.Platform() {
				t.Errorf("%s: platform item %q", c.Name(), it.Platform)
			}
			if it.CreatedAt.IsZero() || it.CreatedAt.After(now) {
				t.Errorf("%s: created_at %v di luar rentang", c.Name(), it.CreatedAt)
			}
			if it.CreatedAt.After(newest) {
				newest = it.CreatedAt
			}
		}
		if len(c.Items) > 0 && !newest.Equal(now.Add(-time.Hour)) {
			t.Errorf("%s: item terbaru %v, mau %v", c.Name(), newest, now.Add(-time.Hour))
		}
	}

	// Limit + jeda + pembatalan.
	c := &Collector{PlatformKey: collect.News, NameKey: "gnews", Items: got["gnews"].Items, Delay: 5 * time.Millisecond}
	out := make(chan collect.RawItem, 100)
	start := time.Now()
	if _, err := c.Collect(context.Background(), collect.Request{Limit: 3}, out); err != nil {
		t.Fatal(err)
	}
	if len(out) != 3 {
		t.Errorf("limit: dapat %d item", len(out))
	}
	if time.Since(start) < 15*time.Millisecond {
		t.Errorf("jeda tidak diterapkan")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Collect(ctx, collect.Request{}, make(chan collect.RawItem)); err == nil {
		t.Errorf("ctx batal harus galat")
	}
}

func TestRebaseTanpaTanggal(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := []collect.RawItem{{}, {}}
	Rebase(l, now)
	if !l[0].CreatedAt.Equal(now.Add(-time.Hour)) || !l[1].CreatedAt.Equal(now.Add(-time.Hour-7*time.Minute)) {
		t.Errorf("rebase: %v %v", l[0].CreatedAt, l[1].CreatedAt)
	}
}

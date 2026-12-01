// Package fixture: collector palsu untuk E2E. Membaca contoh respons nyata di testdata/gdelt, testdata/gnews,
// testdata/youtube, testdata/portal (parser produksi yang sama: news.ParseGDELT, news.ParseGNews,
// youtube.Parse, portal.ParseHTML), menggeser tanggal agar "baru", lalu mengalirkan item satu per satu
// dengan jeda kecil agar halaman hasil terasa live.
package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/news"
	"github.com/opini-riset/opini/internal/collect/portal"
	"github.com/opini-riset/opini/internal/collect/youtube"
)

// XSSTitle judul berbahaya yang disuntikkan ke aliran berita; harus selalu dirender ter-escape.
const XSSTitle = `<img src=x onerror=alert(1)>`

// XSSNativeID native_id post XSS (dipakai E2E untuk mencarinya di DB).
const XSSNativeID = "e2e-xss-judul"

// Collector mengalirkan Items yang sudah dimuat. Aman dipakai bersamaan (Items tidak diubah).
type Collector struct {
	PlatformKey string
	NameKey     string
	Items       []collect.RawItem
	// Delay jeda antar-item (0 = tanpa jeda).
	Delay time.Duration
}

func (c *Collector) Platform() string { return c.PlatformKey }
func (c *Collector) Name() string     { return c.NameKey }

// Offline menandai collector fixture: worker collect tidak meng-enqueue job lanjutan yang mengambil
// halaman/gambar asli (enrich_article, thumbs, linkresolve) untuk item-nya. Item portal fixture memakai
// URL artikel nyata (diperiksa golden E2E) — tanpa tanda ini E2E fixture mengunduh halaman & gambar
// detik/kompas/antara/... sungguhan. Mode --live memakai collector asli sehingga pipeline lengkap.
func (c *Collector) Offline() bool { return true }
func (c *Collector) Capabilities() collect.Caps {
	return collect.Caps{DateFilter: false, SortModes: []string{"relevance"}, MaxPerQuery: len(c.Items)}
}

// Collect mengirim item (maks req.Limit bila >0) dengan jeda Delay; berhenti bila ctx batal.
func (c *Collector) Collect(ctx context.Context, req collect.Request, out chan<- collect.RawItem) (string, error) {
	for i, it := range c.Items {
		if req.Limit > 0 && i >= req.Limit {
			break
		}
		if c.Delay > 0 {
			t := time.NewTimer(c.Delay)
			select {
			case <-ctx.Done():
				t.Stop()
				return "", ctx.Err()
			case <-t.C:
			}
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case out <- it:
		}
	}
	return "", nil
}

// FindDir mencari folder testdata (berisi gdelt/, gnews/, youtube/) mulai dari start ke atas.
func FindDir(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", fmt.Errorf("path absolut %s: %w", start, err)
	}
	for {
		cand := filepath.Join(dir, "testdata")
		if st, err := os.Stat(filepath.Join(cand, "gdelt")); err == nil && st.IsDir() {
			return cand, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("folder testdata (gdelt/gnews/youtube) tidak ditemukan; jalankan dari root repo")
		}
		dir = parent
	}
}

// PortalCapturedAt waktu pengambilan testdata/portal/*.html (acuan tanggal relatif "4 jam lalu"), sama
// dengan fixtureNow di uji paket portal. Tetap (bukan jam dinding) agar pilihan item portal deterministik.
var PortalCapturedAt = time.Date(2026, 12, 1, 1, 50, 0, 0, portal.WIB)

// PortalPerSite jumlah item portal per situs yang dialirkan E2E (dua item terbaru dalam PortalWindow).
// Sedikit saja agar kartu GDELT/Google News tetap muat di track berita (24 teratas).
const PortalPerSite = 2

// PortalWindow item portal lebih tua dari ini (relatif item portal terbaru) tidak dialirkan.
const PortalWindow = 7 * 24 * time.Hour

// Load memuat collector fixture (gdelt, gnews, ytdlp, portal) dari dir testdata. Tanggal digeser sehingga
// item terbaru = now-1 jam (urutan relatif dipertahankan). Collector "portal" berisi post XSS (item
// pertama, tanggal terbaru: prioritas tampilan tertinggi portal › GDELT › Google News, sehingga kartunya
// PASTI dirender di track berita (24 teratas) dan rail — uji XSS E2E tidak lulus secara hampa) lalu
// PortalPerSite item nyata per situs dari testdata/portal (href kartunya diperiksa E2E terhadap golden).
func Load(dir string, now time.Time, delay time.Duration) ([]*Collector, error) {
	read := func(rel string) ([]byte, error) {
		b, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			return nil, fmt.Errorf("baca fixture %s: %w", rel, err)
		}
		return b, nil
	}
	b, err := read(filepath.Join("gdelt", "artlist_sample.json"))
	if err != nil {
		return nil, err
	}
	gd, err := news.ParseGDELT(b)
	if err != nil {
		return nil, fmt.Errorf("parse fixture gdelt: %w", err)
	}
	pt, err := portalItems(dir)
	if err != nil {
		return nil, err
	}
	if b, err = read(filepath.Join("gnews", "banjir_jakarta.xml")); err != nil {
		return nil, err
	}
	gn, err := news.ParseGNews(b)
	if err != nil {
		return nil, fmt.Errorf("parse fixture gnews: %w", err)
	}
	if b, err = read(filepath.Join("youtube", "ytsearch20_banjir_jakarta.json")); err != nil {
		return nil, err
	}
	yt, err := youtube.Parse(b)
	if err != nil {
		return nil, fmt.Errorf("parse fixture youtube: %w", err)
	}
	for _, l := range [][]collect.RawItem{gd, gn, yt, pt} {
		Rebase(l, now)
	}
	setCollector(gd, "gdelt")
	setCollector(gn, "gnews")
	setCollector(yt, "ytdlp")
	setCollector(pt, "portal")
	return []*Collector{
		{PlatformKey: collect.News, NameKey: "gdelt", Items: gd, Delay: delay},
		{PlatformKey: collect.News, NameKey: "gnews", Items: gn, Delay: delay},
		{PlatformKey: collect.YouTube, NameKey: "ytdlp", Items: yt, Delay: delay},
		// portal: post XSS + item testdata/portal (collector portal asli tidak menyentuh internet saat E2E).
		{PlatformKey: collect.News, NameKey: "portal", Items: pt, Delay: delay},
	}, nil
}

// portalItems: post XSS (pertama, tanggal terbaru) + PortalPerSite item per situs dari testdata/portal.
func portalItems(dir string) ([]collect.RawItem, error) {
	var real []collect.RawItem
	var newest time.Time
	per := map[string][]collect.RawItem{}
	sites := portal.Sites()
	for _, s := range sites {
		b, err := os.ReadFile(filepath.Join(dir, "portal", s.Name+".html"))
		if err != nil {
			return nil, fmt.Errorf("baca fixture portal %s: %w", s.Name, err)
		}
		items, err := portal.ParseHTML(s, s.SearchURL("banjir jakarta", 1), b, PortalCapturedAt)
		if err != nil {
			return nil, fmt.Errorf("parse fixture portal %s: %w", s.Name, err)
		}
		per[s.Name] = items
		for _, it := range items {
			if it.CreatedAt.After(newest) {
				newest = it.CreatedAt
			}
		}
	}
	for _, s := range sites {
		n := 0
		for _, it := range per[s.Name] {
			if n == PortalPerSite {
				break
			}
			if it.CreatedAt.IsZero() || newest.Sub(it.CreatedAt) > PortalWindow {
				continue
			}
			real = append(real, it)
			n++
		}
	}
	x := XSSItem()
	x.CreatedAt = newest.Add(time.Minute)
	return append([]collect.RawItem{x}, real...), nil
}

// XSSItem post berita berjudul XSSTitle (URL .invalid agar pengayaan gagal cepat tanpa menyentuh internet).
func XSSItem() collect.RawItem {
	return collect.RawItem{
		Platform:           collect.News,
		NativeID:           XSSNativeID,
		URL:                "https://uji-xss.invalid/berita/banjir-jakarta",
		Outlet:             "uji-xss.invalid",
		Title:              XSSTitle,
		Text:               XSSTitle + " banjir Jakarta (post uji XSS E2E)",
		TextOrigin:         "article",
		Lang:               "id",
		Collector:          "portal",
		CreatedAtPrecision: "exact",
	}
}

func setCollector(l []collect.RawItem, name string) {
	for i := range l {
		l[i].Collector = name
	}
}

// Rebase menggeser CreatedAt agar item terbaru = now-1 jam; item tanpa tanggal diberi now-1 jam-i*7 menit.
func Rebase(l []collect.RawItem, now time.Time) {
	var newest time.Time
	for _, it := range l {
		if it.CreatedAt.After(newest) {
			newest = it.CreatedAt
		}
	}
	anchor := now.Add(-time.Hour).UTC().Truncate(time.Second)
	shift := anchor.Sub(newest)
	for i := range l {
		if l[i].CreatedAt.IsZero() || newest.IsZero() {
			l[i].CreatedAt = anchor.Add(-time.Duration(i) * 7 * time.Minute)
			l[i].CreatedAtPrecision = "exact"
			continue
		}
		l[i].CreatedAt = l[i].CreatedAt.Add(shift)
	}
}

// Names nama collector fixture terurut (untuk log).
func Names(cs []*Collector) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.NameKey)
	}
	sort.Strings(out)
	return out
}

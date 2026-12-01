// Package portal: collector halaman pencarian portal berita Indonesia (server-rendered) lewat Colly.
// Satu Site per portal (URL pencarian + selector + ekstraktor); Collector menjalankan satu Site,
// Multi menjalankan semua Site paralel sebagai satu collector "portal" untuk kanal news.
// Verifikasi live & catatan per portal: docs/sources-portal.md.
package portal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gocolly/colly/v2"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/news"
)

const (
	// DefaultUserAgent UA browser generik (beberapa portal menolak UA bot).
	DefaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36"
	// DefaultMaxPages batas halaman per portal (mode cepat).
	DefaultMaxPages = 3
	// DefaultLimit jumlah item per portal bila Request.Limit = 0.
	DefaultLimit = 40
	// DefaultInterval jeda minimum antar-request ke portal yang sama.
	DefaultInterval = time.Second
	defaultTimeout  = 15 * time.Second
	// DeepLimit ambang Limit per portal yang mengaktifkan paging dalam (mode Riset): halaman ke-2..N
	// diambil sampai Limit terpenuhi, halaman keluar rentang tanggal, atau RisetMaxPages.
	// Limit di bawah ambang (mode Cepat) tetap memakai MaxPages — Cepat tidak melambat.
	DeepLimit = 100
	// RisetMaxPages batas atas halaman per portal pada paging dalam.
	RisetMaxPages = 60
)

// Options konfigurasi bersama collector portal.
type Options struct {
	Client    *http.Client // dari pemanggil (netsafe/proxy); nil = http.Client baru dengan timeout 15 dtk
	UserAgent string       // kosong = DefaultUserAgent
	MaxPages  int          // 0 = DefaultMaxPages
	Interval  time.Duration
	Now       func() time.Time
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

// Entry hasil ekstraksi satu kartu hasil pencarian (sebelum jadi RawItem).
type Entry struct {
	URL, Title, Image, Snippet string
	Section                    string
	CreatedAt                  time.Time
	Precision                  string
}

// Site definisi satu portal.
type Site struct {
	Name     string // kunci pendek: detik, kompas, ...
	Domain   string // domain outlet tanpa www
	PerPage  int    // perkiraan item per halaman
	Selector string // selector goquery satu kartu hasil
	// SearchURL membangun URL halaman ke-page (mulai 1).
	SearchURL func(q string, page int) string
	// Extract mengubah elemen kartu menjadi Entry; ok=false = lewati (iklan/kartu tanpa tautan).
	Extract func(e *colly.HTMLElement, now time.Time) (Entry, bool)
}

// Collector collector satu portal; Name() = "portal:<nama>".
type Collector struct {
	Site    Site
	Opts    Options
	limiter *news.Limiter
}

// New membuat collector satu portal.
func New(site Site, opts Options) *Collector {
	iv := opts.Interval
	if iv <= 0 {
		iv = DefaultInterval
	}
	return &Collector{Site: site, Opts: opts, limiter: news.NewLimiter(iv)}
}

func (c *Collector) Platform() string { return collect.News }
func (c *Collector) Name() string     { return "portal:" + c.Site.Name }
func (c *Collector) Capabilities() collect.Caps {
	return collect.Caps{DateFilter: false, SortModes: []string{"latest"}, MaxPerQuery: c.maxPages() * max(c.Site.PerPage, 10)}
}

func (c *Collector) maxPages() int {
	if c.Opts.MaxPages > 0 {
		return c.Opts.MaxPages
	}
	return DefaultMaxPages
}

// pagesFor jumlah halaman maksimum untuk limit tertentu: paging dalam bila limit ≥ DeepLimit.
func (c *Collector) pagesFor(limit int) int {
	base := c.maxPages()
	if limit < DeepLimit {
		return base
	}
	per := max(c.Site.PerPage, 5)
	// +3 halaman cadangan untuk kartu yang terlewat (bukan artikel, duplikat, tanpa tanggal di luar rentang).
	return min(max(base, (limit+per-1)/per+3), RisetMaxPages)
}

// SearchTerm kata kunci yang dikirim ke portal: varian bila ada, selain itu query utama.
func SearchTerm(req collect.Request) string {
	if v := strings.TrimSpace(req.Variant); v != "" {
		return v
	}
	return strings.TrimSpace(req.Query)
}

// Collect mengambil halaman pencarian 1..N sampai Limit, mengirim item baru ke out. N = MaxPages
// (mode Cepat) atau, bila Limit ≥ DeepLimit, cukup halaman untuk Limit (maks RisetMaxPages).
// Paging berhenti bila satu halaman tidak menghasilkan item baru dalam rentang tanggal (hasil urut
// terbaru → halaman berikutnya sudah keluar rentang) atau halaman kosong/berulang.
func (c *Collector) Collect(ctx context.Context, req collect.Request, out chan<- collect.RawItem) (string, error) {
	q := SearchTerm(req)
	if q == "" {
		return "", &collect.Error{Kind: collect.ErrPermanent, Err: errors.New("portal: query kosong")}
	}
	limit := req.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	seen := map[string]bool{}
	sent := 0
	pages := c.pagesFor(limit)
	for page := 1; page <= pages; page++ {
		if err := c.limiter.Wait(ctx); err != nil {
			return "", err
		}
		u := c.Site.SearchURL(q, page)
		body, final, err := c.fetch(ctx, u)
		if err != nil {
			if page > 1 && sent > 0 {
				// halaman lanjutan gagal: hasil yang sudah terkirim tetap berlaku.
				return "", nil
			}
			return "", err
		}
		items, err := ParseHTML(c.Site, final, body, c.Opts.now())
		if err != nil {
			return "", err
		}
		fresh := 0
		for _, it := range FilterPage(items, req.Since, req.Until) {
			if seen[it.NativeID] {
				continue
			}
			seen[it.NativeID] = true
			fresh++
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case out <- it:
			}
			sent++
			if sent >= limit {
				return "", nil
			}
		}
		if len(items) == 0 || fresh == 0 {
			return "", nil // halaman kosong / berulang: berhenti
		}
	}
	return "", nil
}

// FilterPage menyaring satu halaman hasil menurut rentang tanggal. Item bertanggal di luar rentang
// dibuang; item TANPA tanggal dipertahankan hanya bila halaman itu tidak seluruhnya di luar rentang
// (halaman hasil portal urut terbaru: kartu tanpa tanggal di halaman yang semua kartu bertanggalnya sudah
// keluar rentang hampir pasti juga di luar rentang — mencegah artikel lama ikut masuk saat paging dalam).
func FilterPage(items []collect.RawItem, since, until time.Time) []collect.RawItem {
	if since.IsZero() && until.IsZero() {
		return items
	}
	dated, inRange := 0, 0
	for _, it := range items {
		if it.CreatedAt.IsZero() {
			continue
		}
		dated++
		if (since.IsZero() || !it.CreatedAt.Before(since)) && (until.IsZero() || !it.CreatedAt.After(until)) {
			inRange++
		}
	}
	kept := news.FilterByDate(items, since, until)
	if dated == 0 || inRange > 0 {
		return kept
	}
	out := kept[:0:0]
	for _, it := range kept {
		if !it.CreatedAt.IsZero() {
			out = append(out, it)
		}
	}
	return out
}

// fetch mengambil satu halaman lewat net/http milik pemanggil; galat dipetakan ke collect.Error.
func (c *Collector) fetch(ctx context.Context, u string) ([]byte, string, error) {
	client := c.Opts.Client
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", &collect.Error{Kind: collect.ErrPermanent, Err: fmt.Errorf("portal %s: url: %w", c.Site.Name, err)}
	}
	ua := c.Opts.UserAgent
	if ua == "" {
		ua = DefaultUserAgent
	}
	r.Header.Set("User-Agent", ua)
	r.Header.Set("Accept", "text/html,application/xhtml+xml")
	r.Header.Set("Accept-Language", "id-ID,id;q=0.9,en;q=0.5")
	resp, err := client.Do(r)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		return nil, "", &collect.Error{Kind: collect.ErrRetry, Err: fmt.Errorf("portal %s: %w", c.Site.Name, err)}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, "", &collect.Error{Kind: collect.ErrRetry, Err: fmt.Errorf("portal %s: baca body: %w", c.Site.Name, err)}
	}
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, "", &collect.Error{Kind: collect.ErrRateLimit, Err: fmt.Errorf("portal %s: HTTP 429", c.Site.Name)}
	case resp.StatusCode == http.StatusForbidden:
		return nil, "", &collect.Error{Kind: collect.ErrBanned, Err: fmt.Errorf("portal %s: HTTP 403 (diblokir/anti-bot)", c.Site.Name)}
	case resp.StatusCode >= 500:
		return nil, "", &collect.Error{Kind: collect.ErrRetry, Err: fmt.Errorf("portal %s: HTTP %d", c.Site.Name, resp.StatusCode)}
	case resp.StatusCode >= 300:
		return nil, "", &collect.Error{Kind: collect.ErrPlatformChanged, Err: fmt.Errorf("portal %s: HTTP %d", c.Site.Name, resp.StatusCode)}
	}
	final := u
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	return body, final, nil
}

// fixedTransport melayani satu body HTML untuk request apa pun (dipakai ParseHTML: Colly tanpa jaringan).
type fixedTransport struct{ body []byte }

func (f fixedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Status:     "200 OK",
		Header:     http.Header{"Content-Type": {"text/html; charset=utf-8"}},
		Body:       io.NopCloser(bytes.NewReader(f.body)),
		Request:    r,
	}, nil
}

// ParseHTML mengurai halaman hasil pencarian site (body dari pageURL) menjadi RawItem memakai Colly
// HTMLElement. Tidak menyentuh jaringan. Galat ErrPlatformChanged bila halaman berisi HTML tetapi
// tidak satu pun kartu dikenali DAN halaman tampak bukan halaman "tidak ada hasil".
func ParseHTML(site Site, pageURL string, body []byte, now time.Time) ([]collect.RawItem, error) {
	c := colly.NewCollector(colly.AllowURLRevisit())
	c.WithTransport(fixedTransport{body: body})
	var items []collect.RawItem
	seen := map[string]bool{}
	cards := 0
	c.OnHTML(site.Selector, func(e *colly.HTMLElement) {
		cards++
		en, ok := site.Extract(e, now)
		if !ok {
			return
		}
		it, ok := toRawItem(site, e, en)
		if !ok || seen[it.NativeID] {
			return
		}
		seen[it.NativeID] = true
		items = append(items, it)
	})
	if err := c.Visit(pageURL); err != nil {
		return nil, &collect.Error{Kind: collect.ErrPermanent, Err: fmt.Errorf("portal %s: parse: %w", site.Name, err)}
	}
	if cards == 0 && looksLikeResultsMissing(body) {
		return nil, &collect.Error{Kind: collect.ErrPlatformChanged, Err: fmt.Errorf("portal %s: selector %q tidak menemukan kartu (struktur halaman berubah?)", site.Name, site.Selector)}
	}
	return items, nil
}

// looksLikeResultsMissing: halaman besar tanpa penanda "tidak ditemukan" → kemungkinan struktur berubah.
func looksLikeResultsMissing(body []byte) bool {
	low := bytes.ToLower(body)
	for _, s := range []string{"tidak ditemukan", "tidak ada hasil", "no result", "tidak menemukan", "0 hasil"} {
		if bytes.Contains(low, []byte(s)) {
			return false
		}
	}
	return len(body) > 20000
}

func toRawItem(site Site, e *colly.HTMLElement, en Entry) (collect.RawItem, bool) {
	link := absURL(e, en.URL)
	if link == "" {
		return collect.RawItem{}, false
	}
	title := clean(en.Title)
	if title == "" {
		return collect.RawItem{}, false
	}
	canon := news.CanonicalURL(link)
	prec := en.Precision
	if en.CreatedAt.IsZero() {
		prec = PrecUnknown
	}
	it := collect.RawItem{
		Platform:           collect.News,
		NativeID:           news.NativeID(canon),
		URL:                canon,
		URLPublic:          canon,
		Author:             collect.Author{Handle: site.Domain, Name: site.Domain},
		Outlet:             outletOf(canon, site.Domain),
		Title:              title,
		Text:               clean(en.Snippet),
		TextOrigin:         "article",
		CreatedAt:          en.CreatedAt,
		CreatedAtPrecision: prec,
		MatchType:          "keyword_match",
		Lang:               "id",
		Collector:          "portal:" + site.Name,
	}
	if it.Text == "" {
		it.Text = title
	}
	if img := absURL(e, en.Image); img != "" {
		it.ImageURL = img
		it.Media = []collect.Media{{Type: "thumbnail", URL: img}}
	}
	return it, true
}

// outletOf domain artikel (tanpa www); jatuh ke domain site bila URL tak valid.
func outletOf(link, fallback string) string {
	u, err := url.Parse(link)
	if err != nil || u.Hostname() == "" {
		return fallback
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

// absURL menjadikan URL absolut terhadap halaman, membuang skema non-http dan merapikan "//" di path.
func absURL(e *colly.HTMLElement, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "data:") || strings.HasPrefix(raw, "javascript:") || raw == "#" {
		return ""
	}
	abs := e.Request.AbsoluteURL(raw)
	u, err := url.Parse(abs)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	for strings.Contains(u.Path, "//") {
		u.Path = strings.ReplaceAll(u.Path, "//", "/")
	}
	u.RawPath = ""
	return u.String()
}

// clean merapikan spasi.
func clean(s string) string { return strings.Join(strings.Fields(s), " ") }

// imgOf mengambil URL gambar dari elemen img pertama yang cocok sel (atau elemen itu sendiri bila sel = ""),
// mendahulukan atribut lazy-load; placeholder dilewati.
func imgOf(e *colly.HTMLElement, sel string) string {
	attr := func(name string) string {
		if sel == "" {
			return e.Attr(name)
		}
		return e.ChildAttr(sel, name)
	}
	for _, name := range []string{"data-src", "data-original", "data-lazy-src", "data-srcset", "srcset", "src"} {
		v := strings.TrimSpace(attr(name))
		if strings.HasSuffix(name, "srcset") {
			v = firstSrcset(v)
		}
		if v == "" || isPlaceholder(v) {
			continue
		}
		return v
	}
	return ""
}

func firstSrcset(v string) string {
	v = strings.TrimSpace(strings.Split(v, ",")[0])
	if f := strings.Fields(v); len(f) > 0 {
		return f[0]
	}
	return ""
}

func isPlaceholder(v string) bool {
	l := strings.ToLower(v)
	return strings.HasPrefix(l, "data:") || strings.Contains(l, "placeholder") || strings.Contains(l, "pre-images") ||
		strings.Contains(l, "blank.gif") || strings.Contains(l, "lazy.png") || strings.Contains(l, "default-img")
}

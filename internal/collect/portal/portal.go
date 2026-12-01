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
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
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
	// DeepLimit ambang Limit per portal minimum untuk paging dalam. Paging dalam hanya aktif bila
	// Request.Deep (mode Riset, ADR-013) DAN Limit ≥ DeepLimit: halaman ke-2..N diambil sampai Limit
	// terpenuhi, halaman lebih tua dari rentang, atau RisetMaxPages. Mode Cepat selalu memakai MaxPages
	// berapa pun Limit-nya — Cepat tidak melambat.
	DeepLimit = 100
	// RisetMaxPages batas atas halaman per portal pada paging dalam (termasuk halaman yang dilewati
	// karena seluruhnya LEBIH BARU dari rentang, mis. sesi Riset rentang lampau).
	RisetMaxPages = 60
	// PenaltyDefault jeda limiter bila portal membalas 429/403 tanpa Retry-After.
	PenaltyDefault = 60 * time.Second
	// BreakerCooldown lama circuit breaker portal terbuka setelah 429/403: semua run (varian, sesi lain)
	// berhenti mencoba portal itu selama jeda ini.
	BreakerCooldown = 5 * time.Minute
	maxPenalty      = 15 * time.Minute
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

	mu        sync.Mutex
	openUntil time.Time       // circuit breaker: portal tidak dicoba sampai waktu ini (setelah 429/403)
	openErr   error           // galat pemicu (untuk pesan)
	openKind  collect.ErrKind // jenis galat pemicu: ErrRateLimit (429) atau ErrBanned (403)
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

// pagesFor jumlah halaman maksimum untuk limit tertentu: paging dalam hanya bila deep (mode Riset)
// dan limit ≥ DeepLimit; selain itu MaxPages.
func (c *Collector) pagesFor(limit int, deep bool) int {
	base := c.maxPages()
	if !deep || limit < DeepLimit {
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

// breakerErr galat bila circuit breaker portal sedang terbuka (nil bila tertutup). Jenis galatnya sama
// dengan pemicu breaker: dibuka oleh 429 → ErrRateLimit, dibuka oleh 403 → ErrBanned — run yang tertahan
// breaker 403 diperlakukan sama dengan run yang menerima 403 langsung (tidak dicoba ulang sebagai rate limit).
func (c *Collector) breakerErr() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.openUntil.IsZero() || !time.Now().Before(c.openUntil) {
		return nil
	}
	return &collect.Error{Kind: c.openKind, Err: fmt.Errorf("portal %s: dijeda sampai %s setelah %v",
		c.Site.Name, c.openUntil.Format("15:04:05"), c.openErr)}
}

// trip membuka circuit breaker & menunda limiter bersama setelah 429/403 (P-5). kind = jenis galat yang
// dikembalikan breakerErr selama breaker terbuka; 403 (ErrBanned) tidak diturunkan oleh 429 berikutnya.
func (c *Collector) trip(kind collect.ErrKind, err error, retryAfter time.Duration) {
	pen := PenaltyDefault
	if retryAfter > 0 {
		pen = min(retryAfter, maxPenalty)
	}
	c.limiter.Penalize(pen)
	c.mu.Lock()
	if until := time.Now().Add(max(pen, BreakerCooldown)); until.After(c.openUntil) {
		c.openUntil, c.openErr = until, err
	}
	if kind == collect.ErrBanned || c.openKind != collect.ErrBanned {
		c.openKind = kind
	}
	c.mu.Unlock()
}

// Collect mengambil halaman pencarian 1..N sampai Limit, mengirim item baru ke out. N = MaxPages
// (mode Cepat) atau, bila req.Deep dan Limit ≥ DeepLimit, cukup halaman untuk Limit (maks RisetMaxPages).
// Hasil portal urut terbaru dulu, jadi arah keluar rentang dibedakan (K-1):
//   - halaman tanpa item dalam rentang yang mayoritas kartunya LEBIH BARU dari Until → dilewati, paging lanjut (paging
//     dalam: tidak memakan jatah halaman, dibatasi RisetMaxPages);
//   - halaman tanpa item baru dalam rentang selain itu (lebih tua dari Since, kosong, berulang) → berhenti.
//
// Bila rentang tidak tercapai sama sekali (semua halaman yang diambil lebih baru dari Until), galat
// ErrPermanent dikembalikan agar run tidak 'selesai' diam-diam dengan 0 item.
// 429/403 → limiter bersama ditunda & circuit breaker portal dibuka (run lain ikut berhenti mencoba).
func (c *Collector) Collect(ctx context.Context, req collect.Request, out chan<- collect.RawItem) (string, error) {
	q := SearchTerm(req)
	if q == "" {
		return "", &collect.Error{Kind: collect.ErrPermanent, Err: errors.New("portal: query kosong")}
	}
	limit := req.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	wait := c.limiter.Wait
	if req.Deep {
		wait = c.limiter.WaitLow // paging Riset tidak boleh menahan run Cepat (F/P-2)
	}
	seen := map[string]bool{}     // item yang sudah dikirim
	pageSeen := map[string]bool{} // semua kartu yang pernah muncul (deteksi halaman berulang)
	sent := 0
	pages := c.pagesFor(limit, req.Deep)
	allNewer := false
	page := 1
	for ; page <= pages; page++ {
		if err := wait(ctx); err != nil {
			return "", err
		}
		if err := c.breakerErr(); err != nil {
			if sent > 0 {
				slog.Warn("portal: paging berhenti, circuit breaker terbuka", "portal", c.Site.Name, "halaman", page,
					"terkirim", sent, "err", err)
				return "", nil
			}
			return "", err
		}
		u := c.Site.SearchURL(q, page)
		body, final, err := c.fetch(ctx, u)
		if err != nil {
			if page > 1 && sent > 0 && ctx.Err() == nil {
				// halaman lanjutan gagal: hasil yang sudah terkirim tetap berlaku (dicatat agar terlihat).
				slog.Warn("portal: paging berhenti karena galat halaman lanjutan", "portal", c.Site.Name,
					"halaman", page, "terkirim", sent, "err", err)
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
		allNewer = false
		if len(items) == 0 {
			return "", nil // halaman kosong: berhenti
		}
		repeated := true // portal yang mengabaikan parameter halaman mengulang halaman yang sama
		for _, it := range items {
			if !pageSeen[it.NativeID] {
				repeated = false
				pageSeen[it.NativeID] = true
			}
		}
		if fresh == 0 {
			if repeated || !newerThan(items, req.Until) {
				return "", nil // halaman sudah lebih tua dari rentang / berulang: berhenti
			}
			// kartu bertanggal (mayoritas) masih lebih baru dari Until: rentang ada di halaman berikutnya.
			allNewer = true
			if req.Deep && limit >= DeepLimit && pages < RisetMaxPages {
				pages++ // halaman yang dilewati tidak memakan jatah halaman paging dalam
			}
		}
	}
	if allNewer && sent == 0 {
		return "", &collect.Error{Kind: collect.ErrPermanent, Err: fmt.Errorf(
			"portal %s: rentang tanggal tidak tercapai dalam %d halaman (semua hasil lebih baru dari %s)",
			c.Site.Name, page-1, req.Until.Format("2006-01-02"))}
	}
	return "", nil
}

// newerThan: halaman punya kartu bertanggal dan MAYORITAS-nya lebih baru dari until (dipanggil hanya bila
// halaman tidak berisi item baru dalam rentang). Mayoritas, bukan semua: hasil pencarian detik dkk. urut
// terbaru tetapi tiap halaman bisa memuat satu-dua artikel lama (pencilan relevansi) — pencilan itu tidak
// boleh menghentikan paging menuju rentang lampau.
func newerThan(items []collect.RawItem, until time.Time) bool {
	if until.IsZero() {
		return false
	}
	dated, newer := 0, 0
	for _, it := range items {
		if it.CreatedAt.IsZero() {
			continue
		}
		dated++
		if it.CreatedAt.After(until) {
			newer++
		}
	}
	return dated > 0 && newer*2 > dated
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
		c.trip(collect.ErrRateLimit, errors.New("HTTP 429"), retryAfter(resp.Header.Get("Retry-After"), time.Now()))
		return nil, "", &collect.Error{Kind: collect.ErrRateLimit, Err: fmt.Errorf("portal %s: HTTP 429", c.Site.Name)}
	case resp.StatusCode == http.StatusForbidden:
		c.trip(collect.ErrBanned, errors.New("HTTP 403"), retryAfter(resp.Header.Get("Retry-After"), time.Now()))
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

// retryAfter mengurai header Retry-After (detik atau tanggal HTTP); 0 = tidak ada/tidak valid.
func retryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil {
		if n <= 0 {
			return 0
		}
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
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

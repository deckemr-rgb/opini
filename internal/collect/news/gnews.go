package news

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

const (
	gnewsEndpoint = "https://news.google.com/rss/search"
	gnewsMaxBody  = 4 << 20
)

// GNews collector Google News RSS search (hl=id, gl=ID).
type GNews struct {
	Client   *http.Client
	Endpoint string // kosong = gnewsEndpoint
}

// NewGNews membuat collector Google News RSS.
func NewGNews(client *http.Client) *GNews { return &GNews{Client: client} }

func (g *GNews) Platform() string { return collect.News }
func (g *GNews) Name() string     { return "gnews" }
func (g *GNews) Capabilities() collect.Caps {
	// Feed membatasi 100 item; operator when:/after: tidak dijamin → filter tanggal pasca-ambil.
	return collect.Caps{DateFilter: false, SortModes: []string{"relevance"}, MaxPerQuery: 100}
}

// BuildGNewsURL menyusun URL RSS search. Varian digabung dengan OR.
func (g *GNews) BuildGNewsURL(req collect.Request) string {
	var parts []string
	for _, v := range []string{req.Query, req.Variant} {
		if p := quotePhrase(v); p != "" && !containsFold(parts, p) {
			parts = append(parts, p)
		}
	}
	q := strings.Join(parts, " OR ")
	// Satu frasa: tanpa kutip agar hasil sama dengan pencarian biasa (diverifikasi live).
	if len(parts) == 1 {
		q = strings.Trim(parts[0], `"`)
	}
	vals := url.Values{}
	vals.Set("q", q)
	vals.Set("hl", "id")
	vals.Set("gl", "ID")
	vals.Set("ceid", "ID:id")
	ep := g.Endpoint
	if ep == "" {
		ep = gnewsEndpoint
	}
	return ep + "?" + vals.Encode()
}

func containsFold(xs []string, s string) bool {
	for _, x := range xs {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

type rssDoc struct {
	Channel struct {
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	PubDate     string `xml:"pubDate"`
	Description string `xml:"description"`
	Source      struct {
		URL  string `xml:"url,attr"`
		Name string `xml:",chardata"`
	} `xml:"source"`
}

// CleanGNewsTitle membuang akhiran " - Nama Outlet" yang ditambahkan Google News.
func CleanGNewsTitle(title, source string) string {
	title = strings.TrimSpace(title)
	source = strings.TrimSpace(source)
	if source != "" {
		if s := strings.TrimSuffix(title, " - "+source); s != title {
			return strings.TrimSpace(s)
		}
	}
	return title
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

// ParseGNews mengurai feed RSS Google News.
func ParseGNews(body []byte) ([]collect.RawItem, error) {
	var doc rssDoc
	dec := xml.NewDecoder(bytes.NewReader(body))
	dec.Strict = false
	if err := dec.Decode(&doc); err != nil {
		return nil, &collect.Error{Kind: collect.ErrPlatformChanged, Err: fmt.Errorf("gnews: decode RSS: %w", err)}
	}
	f := false
	items := make([]collect.RawItem, 0, len(doc.Channel.Items))
	for _, r := range doc.Channel.Items {
		link := strings.TrimSpace(r.Link)
		if link == "" {
			continue
		}
		title := CleanGNewsTitle(html.UnescapeString(r.Title), r.Source.Name)
		it := collect.RawItem{
			Platform:           collect.News,
			NativeID:           NativeID(link),
			URL:                link,
			URLResolved:        &f,
			Outlet:             hostOf(r.Source.URL),
			Title:              title,
			Text:               title,
			TextOrigin:         "article",
			Collector:          "gnews",
			Lang:               "id",
			CreatedAtPrecision: "unknown",
		}
		if t, err := time.Parse(time.RFC1123, strings.TrimSpace(r.PubDate)); err == nil {
			it.CreatedAt = t.UTC()
			it.CreatedAtPrecision = "exact"
		} else if t, err := time.Parse(time.RFC1123Z, strings.TrimSpace(r.PubDate)); err == nil {
			it.CreatedAt = t.UTC()
			it.CreatedAtPrecision = "exact"
		}
		desc := strings.TrimSpace(html.UnescapeString(tagRe.ReplaceAllString(html.UnescapeString(r.Description), " ")))
		raw := map[string]string{"source_name": r.Source.Name, "source_url": r.Source.URL, "guid": r.GUID, "description": strings.Join(strings.Fields(desc), " ")}
		if b, err := jsonMarshal(raw); err == nil {
			it.Raw = b
		}
		items = append(items, it)
	}
	return items, nil
}

// Collect mengambil feed RSS lalu menyaring tanggal setelah ambil (feed tidak punya filter tanggal).
func (g *GNews) Collect(ctx context.Context, req collect.Request, out chan<- collect.RawItem) (string, error) {
	if g.Client == nil {
		return "", errors.New("gnews: http client nil")
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodGet, g.BuildGNewsURL(req), nil)
	if err != nil {
		return "", fmt.Errorf("gnews: buat request: %w", err)
	}
	hreq.Header.Set("User-Agent", "Mozilla/5.0 (compatible; opini-riset/1.0)")
	resp, err := g.Client.Do(hreq)
	if err != nil {
		return "", &collect.Error{Kind: collect.ErrRetry, Err: fmt.Errorf("gnews: request: %w", err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
		return "", &collect.Error{Kind: collect.ErrRateLimit, Err: fmt.Errorf("gnews: HTTP %d", resp.StatusCode)}
	}
	if resp.StatusCode != http.StatusOK {
		return "", &collect.Error{Kind: collect.ErrRetry, Err: fmt.Errorf("gnews: HTTP %d", resp.StatusCode)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, gnewsMaxBody))
	if err != nil {
		return "", &collect.Error{Kind: collect.ErrRetry, Err: fmt.Errorf("gnews: baca body: %w", err)}
	}
	items, err := ParseGNews(body)
	if err != nil {
		return "", err
	}
	return "", emit(ctx, FilterByDate(items, req.Since, req.Until), req.Limit, out)
}

// FilterByDate membuang item yang tanggalnya diketahui dan berada di luar [since, until].
// Item tanpa tanggal (precision unknown) dipertahankan.
func FilterByDate(items []collect.RawItem, since, until time.Time) []collect.RawItem {
	if since.IsZero() && until.IsZero() {
		return items
	}
	out := items[:0:0]
	for _, it := range items {
		if !it.CreatedAt.IsZero() {
			if !since.IsZero() && it.CreatedAt.Before(since) {
				continue
			}
			if !until.IsZero() && it.CreatedAt.After(until) {
				continue
			}
		}
		out = append(out, it)
	}
	return out
}

// ErrNotResolved dikembalikan bila URL artikel asli tidak bisa ditemukan.
var ErrNotResolved = errors.New("gnews: URL artikel tidak dapat di-resolve")

var (
	// Hanya tautan <a href> dan atribut data-n-au (URL artikel di halaman perantara Google News).
	hrefRe = regexp.MustCompile(`(?i)(?:<a\s[^>]*?href|data-n-au)\s*=\s*["'](https?://[^"'<>\s]+)["']`)
	// Hanya karakter URL ASCII (byte protobuf setelah URL tidak ikut).
	urlRe = regexp.MustCompile(`https?://[A-Za-z0-9\-._~:/?#@!$&()*+,;=%]+`)
)

// ResolveGoogleNews mencoba mendapatkan URL artikel asli dari link news.google.com/rss/articles/...:
// (0) decode base64 ID format lama yang memuat URL langsung, (a) ikuti redirect HTTP,
// (b) cari URL artikel di HTML halaman perantara. Gagal → ErrNotResolved (tidak memalsukan URL).
func ResolveGoogleNews(ctx context.Context, client *http.Client, link string) (string, error) {
	if u := decodeGNewsID(link); u != "" {
		return u, nil
	}
	if client == nil {
		return "", errors.New("gnews: http client nil")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	hreq, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return "", fmt.Errorf("gnews resolve: buat request: %w", err)
	}
	hreq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	resp, err := client.Do(hreq)
	if err != nil {
		return "", fmt.Errorf("gnews resolve: request: %w", err)
	}
	defer resp.Body.Close()
	if final := resp.Request.URL; final != nil && !isGoogleHost(final.Hostname()) {
		return final.String(), nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 3<<20))
	if err != nil {
		return "", fmt.Errorf("gnews resolve: baca body: %w", err)
	}
	if u := findArticleURL(body); u != "" {
		return u, nil
	}
	return "", ErrNotResolved
}

// findArticleURL mencari URL non-Google pertama yang tampak seperti artikel di HTML perantara.
func findArticleURL(body []byte) string {
	for _, m := range hrefRe.FindAllSubmatch(body, -1) {
		if u := candidateURL(string(m[1])); u != "" {
			return u
		}
	}
	return ""
}

func candidateURL(s string) string {
	s = html.UnescapeString(s)
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	if isGoogleHost(h) {
		return ""
	}
	lp := strings.ToLower(u.Path)
	for _, ext := range []string{".js", ".css", ".png", ".jpg", ".gif", ".svg", ".ico", ".woff2", ".json"} {
		if strings.HasSuffix(lp, ext) {
			return ""
		}
	}
	for _, bad := range []string{"w3.org", "schema.org", "angular.dev", "ogp.me", "youtube.com", "ytimg.com", "doubleclick.net"} {
		if h == bad || strings.HasSuffix(h, "."+bad) {
			return ""
		}
	}
	if u.Path == "" || u.Path == "/" {
		return ""
	}
	return u.String()
}

func isGoogleHost(h string) bool {
	h = strings.ToLower(h)
	// Semua domain milik Google (google.*, google-analytics, googletagmanager, gstatic, googleusercontent, ...).
	return strings.Contains(h, "google") || strings.Contains(h, "gstatic") || strings.HasSuffix(h, "goo.gl")
}

// decodeGNewsID menangani ID artikel format lama (protobuf ber-base64 yang memuat URL langsung).
// Format baru (payload diawali "AU_yqL") ter-enkripsi dan mengembalikan "".
func decodeGNewsID(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	i := strings.LastIndex(u.Path, "/articles/")
	if i < 0 {
		return ""
	}
	id := u.Path[i+len("/articles/"):]
	var raw []byte
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding} {
		if b, err := enc.DecodeString(id); err == nil {
			raw = b
			break
		}
	}
	if raw == nil {
		return ""
	}
	if bytes.Contains(raw, []byte("AU_yqL")) {
		return ""
	}
	if m := urlRe.Find(raw); m != nil {
		return candidateURL(string(m))
	}
	return ""
}

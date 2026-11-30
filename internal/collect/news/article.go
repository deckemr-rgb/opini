package news

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/markusmobius/go-trafilatura"
)

const (
	articleTimeout = 5 * time.Second
	articleMaxBody = 3 << 20
)

// ArticleInfo hasil pengayaan artikel (job enrich:article).
type ArticleInfo struct {
	Text      string
	Image     string
	Canonical string
	Published time.Time
	Title     string
}

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }

// EnrichArticle mengunduh artikel (timeout 5 dtk, body ≤ 3 MB) lalu mengekstrak teks penuh,
// og:image, URL kanonik, tanggal terbit, dan judul dengan go-trafilatura.
func EnrichArticle(ctx context.Context, client *http.Client, rawURL string) (ArticleInfo, error) {
	if client == nil {
		return ArticleInfo{}, errors.New("enrich: http client nil")
	}
	ctx, cancel := context.WithTimeout(ctx, articleTimeout)
	defer cancel()
	hreq, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return ArticleInfo{}, fmt.Errorf("enrich: buat request: %w", err)
	}
	hreq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36")
	hreq.Header.Set("Accept", "text/html,application/xhtml+xml")
	resp, err := client.Do(hreq)
	if err != nil {
		return ArticleInfo{}, fmt.Errorf("enrich: request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ArticleInfo{}, fmt.Errorf("enrich: HTTP %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" && !strings.Contains(ct, "html") {
		return ArticleInfo{}, fmt.Errorf("enrich: content-type bukan HTML: %s", ct)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, articleMaxBody))
	if err != nil {
		return ArticleInfo{}, fmt.Errorf("enrich: baca body: %w", err)
	}
	final := rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	return ExtractArticle(body, final)
}

// ExtractArticle mengekstrak ArticleInfo dari HTML (terpisah dari jaringan agar mudah diuji).
func ExtractArticle(body []byte, pageURL string) (ArticleInfo, error) {
	opts := trafilatura.Options{
		EnableFallback:  true,
		ExcludeComments: true,
		ExcludeTables:   true,
	}
	base, perr := url.Parse(pageURL)
	if perr == nil {
		opts.OriginalURL = base
	}
	res, err := trafilatura.Extract(bytes.NewReader(body), opts)
	if err != nil {
		return ArticleInfo{}, fmt.Errorf("enrich: ekstraksi trafilatura: %w", err)
	}
	info := ArticleInfo{
		Text:      strings.TrimSpace(res.ContentText),
		Image:     absURL(base, res.Metadata.Image),
		Canonical: absURL(base, res.Metadata.URL),
		Published: res.Metadata.Date,
		Title:     strings.TrimSpace(res.Metadata.Title),
	}
	if info.Canonical == "" {
		info.Canonical = CanonicalURL(pageURL)
	}
	return info, nil
}

func absURL(base *url.URL, s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return u.String()
}

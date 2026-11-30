package news

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

const (
	gdeltEndpoint   = "https://api.gdeltproject.org/api/v2/doc/doc"
	gdeltMaxRecords = 250
	gdeltDefRecords = 75
	// DefaultGDELTCacheDir lokasi cache disk respons GDELT.
	DefaultGDELTCacheDir = `E:\opini-data\tmp\gdelt-cache`
	// DefaultGDELTCountry nilai operator sourcecountry. Verifikasi live 2026-12-01: kode ISO3 "IDN"
	// ditolak ("Invalid/Unsupported Country."); GDELT menerima nama negara atau kode FIPS.
	DefaultGDELTCountry = "indonesia"
	gdeltMaxBody        = 8 << 20
)

// GDELT collector GDELT DOC 2.0 API (mode artlist).
type GDELT struct {
	Client   *http.Client
	Endpoint string        // kosong = gdeltEndpoint
	Country  string        // kosong = DefaultGDELTCountry; "-" = tanpa filter negara
	CacheDir string        // kosong = tanpa cache disk
	CacheTTL time.Duration // 0 = 10 menit
	Limiter  *Limiter      // nil = limiter global 1 req/5 dtk
	Now      func() time.Time

	mu  sync.Mutex
	mem map[string]cacheEntry
}

type cacheEntry struct {
	at   time.Time
	body []byte
}

// NewGDELT membuat collector dengan cache disk default dan limiter global.
func NewGDELT(client *http.Client) *GDELT {
	return &GDELT{Client: client, CacheDir: DefaultGDELTCacheDir}
}

func (g *GDELT) Platform() string { return collect.News }
func (g *GDELT) Name() string     { return "gdelt" }
func (g *GDELT) Capabilities() collect.Caps {
	return collect.Caps{DateFilter: true, SortModes: []string{"latest"}, MaxPerQuery: gdeltMaxRecords}
}

func (g *GDELT) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

func (g *GDELT) ttl() time.Duration {
	if g.CacheTTL > 0 {
		return g.CacheTTL
	}
	return 10 * time.Minute
}

func (g *GDELT) limiter() *Limiter {
	if g.Limiter != nil {
		return g.Limiter
	}
	return gdeltLimiter
}

// quotePhrase mengutip frasa multi-kata; kata tunggal dibiarkan.
func quotePhrase(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, `"`, ""))
	if s == "" {
		return ""
	}
	if strings.ContainsAny(s, " \t") {
		return `"` + strings.Join(strings.Fields(s), " ") + `"`
	}
	return s
}

// BuildGDELTQuery menyusun nilai parameter query: satu varian → `"a b" sourcecountry:X`,
// >1 varian → `("a" OR "b") sourcecountry:X`. country "-" atau kosong = tanpa filter negara.
func BuildGDELTQuery(variants []string, country string) string {
	seen := map[string]bool{}
	var parts []string
	for _, v := range variants {
		p := quotePhrase(v)
		if p == "" || seen[strings.ToLower(p)] {
			continue
		}
		seen[strings.ToLower(p)] = true
		parts = append(parts, p)
	}
	q := strings.Join(parts, " OR ")
	if len(parts) > 1 {
		q = "(" + q + ")"
	}
	if country != "" && country != "-" {
		q += " sourcecountry:" + country
	}
	return q
}

// BuildGDELTURL menyusun URL request lengkap.
func (g *GDELT) BuildGDELTURL(req collect.Request) string {
	country := g.Country
	if country == "" {
		country = DefaultGDELTCountry
	}
	vals := url.Values{}
	vals.Set("query", BuildGDELTQuery([]string{req.Query, req.Variant}, country))
	vals.Set("mode", "artlist")
	vals.Set("format", "json")
	vals.Set("sort", "datedesc")
	n := req.Limit
	if n <= 0 {
		n = gdeltDefRecords
	}
	if n > gdeltMaxRecords {
		n = gdeltMaxRecords
	}
	vals.Set("maxrecords", strconv.Itoa(n))
	const layout = "20060102150405"
	switch {
	case !req.Since.IsZero() || !req.Until.IsZero():
		if !req.Since.IsZero() {
			vals.Set("startdatetime", req.Since.UTC().Format(layout))
		}
		until := req.Until
		if until.IsZero() {
			until = g.now()
		}
		vals.Set("enddatetime", until.UTC().Format(layout))
	default:
		vals.Set("timespan", "7d")
	}
	ep := g.Endpoint
	if ep == "" {
		ep = gdeltEndpoint
	}
	return ep + "?" + vals.Encode()
}

// gdeltResponse bentuk JSON mode artlist (diverifikasi 2026-12-01; respons kosong = `{}`).
type gdeltResponse struct {
	Articles []gdeltArticle `json:"articles"`
}

type gdeltArticle struct {
	URL           string `json:"url"`
	URLMobile     string `json:"url_mobile"`
	Title         string `json:"title"`
	SeenDate      string `json:"seendate"`
	SocialImage   string `json:"socialimage"`
	Domain        string `json:"domain"`
	Language      string `json:"language"`
	SourceCountry string `json:"sourcecountry"`
}

// classifyGDELTBody memeriksa body non-JSON. GDELT mengembalikan teks polos untuk galat,
// termasuk pesan rate-limit ("Please limit requests to one every 5 seconds...").
func classifyGDELTBody(status int, body []byte) error {
	trim := bytes.TrimSpace(body)
	if status == http.StatusTooManyRequests {
		return &collect.Error{Kind: collect.ErrRateLimit, Err: fmt.Errorf("gdelt: HTTP 429: %s", snippet(trim))}
	}
	if status >= 500 {
		return &collect.Error{Kind: collect.ErrRetry, Err: fmt.Errorf("gdelt: HTTP %d", status)}
	}
	if status != http.StatusOK {
		return &collect.Error{Kind: collect.ErrRateLimit, Err: fmt.Errorf("gdelt: HTTP %d: %s", status, snippet(trim))}
	}
	if len(trim) > 0 && trim[0] == '{' {
		return nil
	}
	low := strings.ToLower(string(trim))
	// Masukan tidak valid → permanen (retry tidak menolong).
	for _, k := range []string{"invalid", "too short", "too long", "too common", "unsupported"} {
		if strings.Contains(low, k) && !strings.Contains(low, "limit requests") {
			return &collect.Error{Kind: collect.ErrPermanent, Err: fmt.Errorf("gdelt: query ditolak: %s", snippet(trim))}
		}
	}
	return &collect.Error{Kind: collect.ErrRateLimit, Err: fmt.Errorf("gdelt: respons bukan JSON: %s", snippet(trim))}
}

func snippet(b []byte) string {
	s := string(b)
	if len(s) > 120 {
		s = s[:120] + "…"
	}
	return s
}

// ParseGDELT mengurai body JSON artlist menjadi RawItem.
func ParseGDELT(body []byte) ([]collect.RawItem, error) {
	if err := classifyGDELTBody(http.StatusOK, body); err != nil {
		return nil, err
	}
	var r gdeltResponse
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, &collect.Error{Kind: collect.ErrPlatformChanged, Err: fmt.Errorf("gdelt: decode JSON: %w", err)}
	}
	items := make([]collect.RawItem, 0, len(r.Articles))
	for _, a := range r.Articles {
		if a.URL == "" {
			continue
		}
		it := collect.RawItem{
			Platform:           collect.News,
			NativeID:           NativeID(a.URL),
			URL:                a.URL,
			Outlet:             strings.ToLower(a.Domain),
			Title:              strings.TrimSpace(a.Title),
			Text:               strings.TrimSpace(a.Title),
			TextOrigin:         "article",
			ImageURL:           a.SocialImage,
			Lang:               langCode(a.Language),
			Collector:          "gdelt",
			CreatedAtPrecision: "unknown",
		}
		if it.Outlet == "" {
			it.Outlet = hostOf(a.URL)
		}
		if t, err := time.Parse("20060102T150405Z", a.SeenDate); err == nil {
			it.CreatedAt = t.UTC()
			it.CreatedAtPrecision = "exact"
		}
		if raw, err := json.Marshal(a); err == nil {
			it.Raw = raw
		}
		items = append(items, it)
	}
	return items, nil
}

// langCode memetakan nama bahasa GDELT ("Indonesian") ke kode ISO 639-1.
func langCode(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "indonesian":
		return "id"
	case "english":
		return "en"
	case "malay":
		return "ms"
	case "javanese":
		return "jv"
	case "sundanese":
		return "su"
	case "":
		return ""
	default:
		return strings.ToLower(name)
	}
}

// fetch mengambil URL dengan cache memori+disk lalu limiter global.
func (g *GDELT) fetch(ctx context.Context, u string) ([]byte, error) {
	if b, ok := g.cacheGet(u); ok {
		return b, nil
	}
	if err := g.limiter().Wait(ctx); err != nil {
		return nil, fmt.Errorf("gdelt: menunggu limiter: %w", err)
	}
	client := g.Client
	if client == nil {
		return nil, errors.New("gdelt: http client nil")
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("gdelt: buat request: %w", err)
	}
	hreq.Header.Set("User-Agent", "Mozilla/5.0 (compatible; opini-riset/1.0)")
	resp, err := client.Do(hreq)
	if err != nil {
		return nil, &collect.Error{Kind: collect.ErrRetry, Err: fmt.Errorf("gdelt: request: %w", err)}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, gdeltMaxBody))
	if err != nil {
		return nil, &collect.Error{Kind: collect.ErrRetry, Err: fmt.Errorf("gdelt: baca body: %w", err)}
	}
	if err := classifyGDELTBody(resp.StatusCode, body); err != nil {
		var ce *collect.Error
		if errors.As(err, &ce) && ce.Kind == collect.ErrRateLimit {
			g.limiter().Penalize(10 * time.Second)
		}
		return nil, err
	}
	g.cachePut(u, body)
	return body, nil
}

func (g *GDELT) cacheFile(u string) string {
	sum := sha256.Sum256([]byte(u))
	return filepath.Join(g.CacheDir, hex.EncodeToString(sum[:])+".json")
}

func (g *GDELT) cacheGet(u string) ([]byte, bool) {
	now := g.now()
	g.mu.Lock()
	if e, ok := g.mem[u]; ok && now.Sub(e.at) < g.ttl() {
		g.mu.Unlock()
		return e.body, true
	}
	g.mu.Unlock()
	if g.CacheDir == "" {
		return nil, false
	}
	f := g.cacheFile(u)
	st, err := os.Stat(f)
	if err != nil || now.Sub(st.ModTime()) >= g.ttl() {
		return nil, false
	}
	b, err := os.ReadFile(f)
	if err != nil {
		return nil, false
	}
	g.mu.Lock()
	if g.mem == nil {
		g.mem = map[string]cacheEntry{}
	}
	g.mem[u] = cacheEntry{at: st.ModTime(), body: b}
	g.mu.Unlock()
	return b, true
}

func (g *GDELT) cachePut(u string, body []byte) {
	g.mu.Lock()
	if g.mem == nil {
		g.mem = map[string]cacheEntry{}
	}
	// Buang entri kedaluwarsa agar map tidak tumbuh tanpa batas.
	for k, e := range g.mem {
		if g.now().Sub(e.at) >= g.ttl() {
			delete(g.mem, k)
		}
	}
	g.mem[u] = cacheEntry{at: g.now(), body: body}
	g.mu.Unlock()
	if g.CacheDir == "" {
		return
	}
	if err := os.MkdirAll(g.CacheDir, 0o755); err != nil {
		slog.Warn("gdelt: buat dir cache gagal", "err", err)
		return
	}
	tmp := g.cacheFile(u) + ".tmp"
	if err := os.WriteFile(tmp, body, 0o644); err != nil {
		slog.Warn("gdelt: tulis cache gagal", "err", err)
		return
	}
	if err := os.Rename(tmp, g.cacheFile(u)); err != nil {
		slog.Warn("gdelt: rename cache gagal", "err", err)
	}
}

// Collect mengambil satu halaman artlist dan mengirim item ke out.
func (g *GDELT) Collect(ctx context.Context, req collect.Request, out chan<- collect.RawItem) (string, error) {
	u := g.BuildGDELTURL(req)
	body, err := g.fetch(ctx, u)
	if err != nil {
		return "", err
	}
	items, err := ParseGDELT(body)
	if err != nil {
		return "", err
	}
	return "", emit(ctx, items, req.Limit, out)
}

// emit mengirim item ke out sampai limit (0 = semua) atau ctx batal.
func emit(ctx context.Context, items []collect.RawItem, limit int, out chan<- collect.RawItem) error {
	for i, it := range items {
		if limit > 0 && i >= limit {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case out <- it:
		}
	}
	return nil
}

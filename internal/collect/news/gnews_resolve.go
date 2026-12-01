package news

import (
	"bytes"
	"container/list"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Resolusi tautan perantara Google News (news.google.com/rss/articles/<id>) ke URL artikel penerbit.
//
// Sejak pertengahan 2024 ID artikel (diawali "CBMi…" dengan payload "AU_yqL…") tidak lagi memuat URL asli,
// dan halaman perantara tidak berisi tautan <a href> ke artikel (URL asli dimuat oleh JavaScript). Satu-satunya
// cara yang bekerja (diverifikasi live 2026-12-01) adalah dua langkah:
//  1. GET https://news.google.com/rss/articles/<id>?hl=id&gl=ID&ceid=ID:id → HTML ±600 KB (±125 KB gzip) yang
//     memuat elemen dengan atribut data-n-a-id (ID kanonis), data-n-a-ts (timestamp) dan data-n-a-sg (signature);
//  2. POST https://news.google.com/_/DotsSplashUi/data/batchexecute dengan RPC "Fbv4je" (garturlreq) berisi
//     ID+timestamp+signature → respons JSON ")]}'" yang memuat ["garturlres","<URL artikel>",1,…].
//
// Kedua request lewat limiter global (gnewsResolveLimiter) dan hasilnya di-cache di memori.

var (
	// ErrNotResolved: URL artikel asli tidak dapat ditemukan dan percobaan ulang tidak akan membantu
	// (format halaman berubah, ditolak Google, tautan bukan artikel Google News). Job linkresolve dibatalkan,
	// kartu tetap memakai URL perantara.
	ErrNotResolved = errors.New("gnews: URL artikel tidak dapat di-resolve")
	// ErrResolveRateLimited: Google News membatasi laju (HTTP 429/503 atau halaman /sorry). Sementara;
	// limiter global ditunda sehingga request berikutnya ikut menunggu.
	ErrResolveRateLimited = errors.New("gnews: resolve dibatasi laju oleh Google News")
)

const (
	gnewsBase = "https://news.google.com"
	// gnewsResolveInterval jarak minimum antar-request ke news.google.com untuk resolusi (satu artikel = 2 request,
	// ±3 detik/artikel). Uji live 1 detik: ±280 request dalam 6 menit memicu HTTP 429.
	gnewsResolveInterval = 1500 * time.Millisecond
	// gnewsResolvePenalty penundaan limiter setelah Google membalas 429/503/sorry.
	gnewsResolvePenalty = time.Minute
	// gnewsResolveTimeout batas waktu satu resolusi (termasuk antre limiter); job linkresolve 30 detik.
	gnewsResolveTimeout = 25 * time.Second
	gnewsPageMaxBody    = 4 << 20
	gnewsRPCMaxBody     = 256 << 10
)

var (
	// Hanya tautan <a href> dan atribut data-n-au (format halaman perantara lama).
	hrefRe = regexp.MustCompile(`(?i)(?:<a\s[^>]*?href|data-n-au)\s*=\s*["'](https?://[^"'<>\s]+)["']`)
	// Hanya karakter URL ASCII (byte protobuf setelah URL tidak ikut).
	urlRe = regexp.MustCompile(`https?://[A-Za-z0-9\-._~:/?#@!$&()*+,;=%]+`)

	gnewsIDAttrRe = regexp.MustCompile(`data-n-a-id="([A-Za-z0-9_-]+)"`)
	gnewsTSAttrRe = regexp.MustCompile(`data-n-a-ts="([0-9]{1,12})"`)
	gnewsSGAttrRe = regexp.MustCompile(`data-n-a-sg="([A-Za-z0-9_-]+)"`)
)

// Limiter & cache global proses: semua job linkresolve berbagi jatah laju ke news.google.com.
var (
	gnewsResolveLimiter = NewLimiter(gnewsResolveInterval)
	gnewsResolveCache   = NewResolveCache(4096, 24*time.Hour, time.Hour)
)

// GNewsResolver me-resolve tautan Google News. Nilai nol tidak siap dipakai: gunakan ResolveGoogleNews
// atau isi Client (Limiter/Cache nil = tanpa batas laju/tanpa cache, Base kosong = news.google.com).
type GNewsResolver struct {
	Client  *http.Client
	Limiter *Limiter
	Cache   *ResolveCache
	Base    string        // basis URL news.google.com (test memakai httptest)
	Timeout time.Duration // 0 = gnewsResolveTimeout
}

// ResolveGoogleNews me-resolve link news.google.com/rss/articles/... ke URL artikel penerbit dengan limiter
// dan cache global. Galat yang dibungkus ErrNotResolved bersifat permanen; ErrResolveRateLimited dan galat
// jaringan bersifat sementara.
func ResolveGoogleNews(ctx context.Context, client *http.Client, link string) (string, error) {
	r := &GNewsResolver{Client: client, Limiter: gnewsResolveLimiter, Cache: gnewsResolveCache}
	return r.Resolve(ctx, link)
}

// Resolve: (0) cache, (1) decode ID format lama, (2) halaman perantara → signature (atau redirect/tautan
// langsung pada format lama), (3) RPC batchexecute → URL artikel. Tidak pernah memalsukan URL.
func (r *GNewsResolver) Resolve(ctx context.Context, link string) (string, error) {
	id := gnewsArticleID(link)
	if id == "" {
		return "", fmt.Errorf("%w: bukan tautan artikel Google News", ErrNotResolved)
	}
	if u, ok, err := r.Cache.get(id); ok {
		return u, err
	}
	if u := decodeGNewsID(link); u != "" {
		r.Cache.put(id, u, nil)
		return u, nil
	}
	if r.Client == nil {
		return "", errors.New("gnews resolve: http client nil")
	}
	to := r.Timeout
	if to <= 0 {
		to = gnewsResolveTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, to)
	defer cancel()
	u, err := r.resolve(ctx, id)
	if err == nil {
		r.Cache.put(id, u, nil)
	} else if errors.Is(err, ErrNotResolved) {
		r.Cache.put(id, "", err)
	}
	return u, err
}

func (r *GNewsResolver) base() string {
	if r.Base != "" {
		return strings.TrimRight(r.Base, "/")
	}
	return gnewsBase
}

func (r *GNewsResolver) wait(ctx context.Context) error {
	if r.Limiter == nil {
		return ctx.Err()
	}
	// Limiter sedang ditunda (penalti 429) melewati batas waktu: gagal cepat sebagai rate limit, jangan
	// menghabiskan waktu job menunggu slot yang pasti tidak terjangkau.
	if dl, ok := ctx.Deadline(); ok {
		if d := r.Limiter.Delay(); d > 0 && time.Now().Add(d).After(dl) {
			return fmt.Errorf("%w: jatah laju tertunda %v (melewati batas waktu)", ErrResolveRateLimited, d.Round(time.Second))
		}
	}
	if err := r.Limiter.Wait(ctx); err != nil {
		return fmt.Errorf("gnews resolve: menunggu jatah laju: %w", err)
	}
	return nil
}

func (r *GNewsResolver) penalize() {
	if r.Limiter != nil {
		r.Limiter.Penalize(gnewsResolvePenalty)
	}
}

func (r *GNewsResolver) resolve(ctx context.Context, id string) (string, error) {
	art, err := r.fetchArticlePage(ctx, id)
	if err != nil {
		return "", err
	}
	if art.direct != "" {
		return art.direct, nil
	}
	if err := r.wait(ctx); err != nil {
		return "", err
	}
	body, err := r.post(ctx, r.base()+"/_/DotsSplashUi/data/batchexecute", gnewsRPCForm(art.id, art.ts, art.sg))
	if err != nil {
		return "", err
	}
	return ParseGNewsBatchExecute(body)
}

type gnewsArticle struct {
	id, sg string
	ts     int64
	direct string // URL artikel bila halaman langsung me-redirect/menautkan (format lama)
}

// fetchArticlePage mengambil halaman perantara dan mengekstrak signature.
func (r *GNewsResolver) fetchArticlePage(ctx context.Context, id string) (gnewsArticle, error) {
	if err := r.wait(ctx); err != nil {
		return gnewsArticle{}, err
	}
	pageURL := r.base() + "/rss/articles/" + id + "?hl=id&gl=ID&ceid=ID:id"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return gnewsArticle{}, fmt.Errorf("gnews resolve: buat request: %w", err)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	req.Header.Set("Accept-Language", "id-ID,id;q=0.9")
	resp, err := r.Client.Do(req)
	if err != nil {
		return gnewsArticle{}, fmt.Errorf("gnews resolve: halaman perantara: %w", err)
	}
	defer resp.Body.Close()
	// Redirect ke penerbit (format lama): URL akhir adalah artikelnya, apa pun status penerbit (mis. 403 anti-bot).
	if final := resp.Request.URL; final != nil && !isGoogleHost(final.Hostname()) && final.Host != req.URL.Host {
		if u := candidateURL(final.String()); u != "" {
			return gnewsArticle{direct: u}, nil
		}
	}
	if err := r.checkStatus(resp, "halaman perantara"); err != nil {
		return gnewsArticle{}, err
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, gnewsPageMaxBody))
	if err != nil {
		return gnewsArticle{}, fmt.Errorf("gnews resolve: baca halaman perantara: %w", err)
	}
	art, ok := parseGNewsArticlePage(body)
	if ok {
		if art.id == "" {
			art.id = id
		}
		return art, nil
	}
	if u := findArticleURL(body); u != "" {
		return gnewsArticle{direct: u}, nil
	}
	return gnewsArticle{}, fmt.Errorf("%w: halaman perantara tanpa data-n-a-ts/data-n-a-sg (format berubah?, %d byte)", ErrNotResolved, len(body))
}

// checkStatus memetakan status HTTP Google: 429/503/halaman sorry → rate limit, 404/410 → permanen.
func (r *GNewsResolver) checkStatus(resp *http.Response, what string) error {
	if fu := resp.Request.URL; fu != nil && isGoogleHost(fu.Hostname()) && strings.HasPrefix(fu.Path, "/sorry") {
		r.penalize()
		return fmt.Errorf("%w: %s dialihkan ke halaman /sorry", ErrResolveRateLimited, what)
	}
	switch {
	case resp.StatusCode == http.StatusOK:
		return nil
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable:
		r.penalize()
		return fmt.Errorf("%w: %s HTTP %d", ErrResolveRateLimited, what, resp.StatusCode)
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone || resp.StatusCode == http.StatusBadRequest:
		return fmt.Errorf("%w: %s HTTP %d", ErrNotResolved, what, resp.StatusCode)
	default:
		return fmt.Errorf("gnews resolve: %s HTTP %d", what, resp.StatusCode)
	}
}

func (r *GNewsResolver) post(ctx context.Context, endpoint string, form url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("gnews resolve: buat request RPC: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=UTF-8")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	resp, err := r.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("gnews resolve: RPC batchexecute: %w", err)
	}
	defer resp.Body.Close()
	if err := r.checkStatus(resp, "RPC batchexecute"); err != nil {
		return nil, err
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, gnewsRPCMaxBody))
	if err != nil {
		return nil, fmt.Errorf("gnews resolve: baca respons RPC: %w", err)
	}
	return body, nil
}

// parseGNewsArticlePage mengekstrak ID kanonis, timestamp dan signature dari halaman perantara.
func parseGNewsArticlePage(body []byte) (gnewsArticle, bool) {
	ts := gnewsTSAttrRe.FindSubmatch(body)
	sg := gnewsSGAttrRe.FindSubmatch(body)
	if ts == nil || sg == nil {
		return gnewsArticle{}, false
	}
	n, err := strconv.ParseInt(string(ts[1]), 10, 64)
	if err != nil || n <= 0 {
		return gnewsArticle{}, false
	}
	art := gnewsArticle{ts: n, sg: string(sg[1])}
	if m := gnewsIDAttrRe.FindSubmatch(body); m != nil {
		art.id = string(m[1])
	}
	return art, true
}

// gnewsRPCForm menyusun body form RPC Fbv4je (garturlreq). Bentuk array mengikuti permintaan yang dikirim
// web app Google News; nilai "X" adalah placeholder yang diterima server.
func gnewsRPCForm(id string, ts int64, sg string) url.Values {
	inner := []any{"garturlreq",
		[]any{[]any{"X", "X", []any{"X", "X"}, nil, nil, 1, 1, "US:en", nil, 1, nil, nil, nil, nil, nil, 0, 1},
			"X", "X", 1, []any{1, 1, 1}, 1, 1, nil, 0, 0, nil, 0},
		id, ts, sg}
	ib, _ := json.Marshal(inner) // tipe tetap: tidak bisa gagal
	outer := [][][]any{{{"Fbv4je", string(ib), nil, "generic"}}}
	ob, _ := json.Marshal(outer)
	return url.Values{"f.req": {string(ob)}}
}

// ParseGNewsBatchExecute mengurai respons batchexecute RPC Fbv4je. Payload null (kode galat, mis. [3]) atau
// struktur tak dikenal → ErrNotResolved (permanen, tidak diulang).
func ParseGNewsBatchExecute(body []byte) (string, error) {
	i := bytes.IndexByte(body, '[')
	if i < 0 {
		return "", fmt.Errorf("%w: respons batchexecute kosong/tak dikenal", ErrNotResolved)
	}
	var entries []json.RawMessage
	if err := json.NewDecoder(bytes.NewReader(body[i:])).Decode(&entries); err != nil {
		return "", fmt.Errorf("%w: respons batchexecute tak terurai: %v", ErrNotResolved, err)
	}
	for _, raw := range entries {
		var e []json.RawMessage
		if json.Unmarshal(raw, &e) != nil || len(e) < 3 {
			continue
		}
		var tag, rpc string
		if json.Unmarshal(e[0], &tag) != nil || tag != "wrb.fr" || json.Unmarshal(e[1], &rpc) != nil || rpc != "Fbv4je" {
			continue
		}
		var payload *string
		if json.Unmarshal(e[2], &payload) != nil || payload == nil {
			code := "?"
			if len(e) > 5 {
				code = string(e[5])
			}
			return "", fmt.Errorf("%w: Google menolak RPC Fbv4je (payload null, kode %s)", ErrNotResolved, code)
		}
		var res []json.RawMessage
		if err := json.Unmarshal([]byte(*payload), &res); err != nil || len(res) < 2 {
			return "", fmt.Errorf("%w: payload Fbv4je tak dikenal", ErrNotResolved)
		}
		var kind, u string
		if json.Unmarshal(res[0], &kind) != nil || kind != "garturlres" || json.Unmarshal(res[1], &u) != nil {
			return "", fmt.Errorf("%w: payload Fbv4je tak dikenal", ErrNotResolved)
		}
		if c := candidateURL(u); c != "" {
			return c, nil
		}
		return "", fmt.Errorf("%w: URL hasil RPC bukan artikel (%q)", ErrNotResolved, u)
	}
	return "", fmt.Errorf("%w: respons batchexecute tanpa entri Fbv4je", ErrNotResolved)
}

// gnewsArticleID mengambil ID dari path ".../articles/<id>" (rss/articles, articles, read, __i/rss/rd/articles)
// pada host news.google.com. Host lain → "" (ID-nya tidak boleh dikirim ke Google sebagai artikel Google News).
func gnewsArticleID(link string) string {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || !strings.EqualFold(u.Hostname(), "news.google.com") {
		return ""
	}
	p := u.Path
	i := strings.LastIndex(p, "/articles/")
	if i < 0 {
		return ""
	}
	id := strings.Trim(p[i+len("/articles/"):], "/")
	if id == "" || strings.ContainsAny(id, "/?#") {
		return ""
	}
	for _, c := range id {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return ""
		}
	}
	return id
}

// findArticleURL mencari URL non-Google pertama yang tampak seperti artikel di HTML perantara (format lama).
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

// ---- cache ----

// ResolveCache cache LRU in-memory hasil resolusi per ID artikel: sukses (okTTL) dan gagal permanen (failTTL).
// Galat sementara tidak di-cache. Aman dipakai konkuren; receiver nil = tanpa cache.
type ResolveCache struct {
	mu      sync.Mutex
	max     int
	okTTL   time.Duration
	failTTL time.Duration
	ll      *list.List
	m       map[string]*list.Element
	now     func() time.Time
}

type resolveEntry struct {
	key string
	url string
	err error
	exp time.Time
}

// NewResolveCache membuat cache LRU berkapasitas max dengan TTL sukses okTTL dan TTL gagal permanen failTTL.
func NewResolveCache(max int, okTTL, failTTL time.Duration) *ResolveCache {
	return &ResolveCache{max: max, okTTL: okTTL, failTTL: failTTL, ll: list.New(), m: make(map[string]*list.Element), now: time.Now}
}

func (c *ResolveCache) get(key string) (string, bool, error) {
	if c == nil {
		return "", false, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.m[key]
	if !ok {
		return "", false, nil
	}
	e := el.Value.(*resolveEntry)
	if c.now().After(e.exp) {
		c.ll.Remove(el)
		delete(c.m, key)
		return "", false, nil
	}
	c.ll.MoveToFront(el)
	if e.err != nil {
		return "", true, fmt.Errorf("%w (cache)", e.err)
	}
	return e.url, true, nil
}

func (c *ResolveCache) put(key, u string, err error) {
	if c == nil || c.max <= 0 {
		return
	}
	ttl := c.okTTL
	if err != nil {
		ttl = c.failTTL
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.m[key]; ok {
		c.ll.Remove(el)
		delete(c.m, key)
	}
	c.m[key] = c.ll.PushFront(&resolveEntry{key: key, url: u, err: err, exp: c.now().Add(ttl)})
	for c.ll.Len() > c.max {
		el := c.ll.Back()
		c.ll.Remove(el)
		delete(c.m, el.Value.(*resolveEntry).key)
	}
}

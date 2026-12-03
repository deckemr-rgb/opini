// Package publicweb reads public, same-site resources without session credentials.
package publicweb

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/news"
	"github.com/temoto/robotstxt"
)

const Agent = "OpiniResearch/1.0"
const MaxPage = 2 << 20

type hostRules struct {
	mu      sync.Mutex
	group   *robotstxt.Group
	expires time.Time
	pace    *news.Limiter
}

type Reader struct {
	client  http.Client
	domains []string
	hosts   sync.Map
}

func New(hc *http.Client, domains ...string) *Reader {
	c := *hc
	c.Jar = nil
	// A redirect is a new target with its own robots rules. Never follow implicitly.
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Reader{client: c, domains: domains}
}

func (r *Reader) Allowed(raw string) bool {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	if strings.Contains(u.Path, "\\") || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") {
		return false
	}
	for _, part := range strings.Split(u.Path, "/") {
		if part == "." || part == ".." {
			return false
		}
	}
	h := strings.ToLower(u.Hostname())
	for _, d := range r.domains {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

func (r *Reader) request(ctx context.Context, raw string, maxBytes int64) ([]byte, http.Header, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, nil, 0, err
	}
	req.Header.Set("User-Agent", Agent)
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, nil, 0, err
	}
	defer resp.Body.Close()
	code := resp.StatusCode
	if code != 200 {
		return nil, resp.Header, code, nil
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if int64(len(b)) > maxBytes {
		return nil, nil, code, errors.New("respons publik terlalu besar")
	}
	return b, resp.Header, code, err
}

func status(code int) error {
	kind := collect.ErrPermanent
	switch {
	case code == 429:
		kind = collect.ErrRateLimit
	case code == 401 || code == 403:
		kind = collect.ErrBanned
	case code >= 500:
		kind = collect.ErrRetry
	}
	return &collect.Error{Kind: kind, Err: fmt.Errorf("sumber publik HTTP %d", code)}
}

func (r *Reader) rules(ctx context.Context, u *url.URL) (*news.Limiter, error) {
	v, _ := r.hosts.LoadOrStore(u.Host, &hostRules{})
	h := v.(*hostRules)
	h.mu.Lock()
	defer h.mu.Unlock()
	if time.Now().After(h.expires) {
		data, hdr, code, e := r.request(ctx, "https://"+u.Host+"/robots.txt", 500<<10)
		if e != nil {
			return nil, e
		}
		if code == 404 || code == 410 {
			data = nil
		} else if code != 200 {
			return nil, status(code)
		}
		if len(data) > 0 && (strings.Contains(strings.ToLower(hdr.Get("Content-Type")), "html") || bytes.HasPrefix(bytes.TrimSpace(data), []byte("<"))) {
			return nil, &collect.Error{Kind: collect.ErrPlatformChanged, Err: errors.New("robots.txt tidak dapat dibaca sebagai teks")}
		}
		robots, e := robotstxt.FromBytes(data)
		if e != nil {
			return nil, e
		}
		h.group = robots.FindGroup("OpiniResearch")
		h.pace = news.NewLimiter(max(time.Second, h.group.CrawlDelay))
		h.expires = time.Now().Add(15 * time.Minute)
	}
	if !h.group.Test(u.RequestURI()) {
		return nil, &collect.Error{Kind: collect.ErrBanned, Err: errors.New("robots.txt melarang jalur ini")}
	}
	return h.pace, nil
}

func (r *Reader) Get(ctx context.Context, raw string) ([]byte, http.Header, error) {
	if !r.Allowed(raw) {
		return nil, nil, &collect.Error{Kind: collect.ErrPermanent, Err: errors.New("URL di luar situs publik collector")}
	}
	u, _ := url.Parse(raw)
	pace, e := r.rules(ctx, u)
	if e != nil {
		return nil, nil, e
	}
	if e = pace.WaitLow(ctx); e != nil {
		return nil, nil, e
	}
	data, h, code, e := r.request(ctx, raw, MaxPage)
	if e != nil {
		return nil, nil, e
	}
	if code != 200 {
		if code == 429 || code == 403 {
			delay := 5 * time.Minute
			raw := h.Get("Retry-After")
			if seconds, err := strconv.ParseInt(raw, 10, 32); err == nil {
				delay = max(delay, time.Duration(seconds)*time.Second)
			} else if when, err := http.ParseTime(raw); err == nil {
				delay = max(delay, time.Until(when))
			}
			pace.Penalize(delay)
		}
		return nil, nil, status(code)
	}
	return data, h, nil
}

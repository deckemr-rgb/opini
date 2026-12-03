package kaskus

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/portal"
)

var forumPath = regexp.MustCompile(`^/(forum|komunitas)(/[0-9]+(/[a-zA-Z0-9-]+)?)?$`)

type seed struct {
	uri  *url.URL
	term string
}

func parseSeed(input string) (seed, error) {
	var s seed
	var words []string
	for _, part := range strings.Fields(input) {
		if !strings.Contains(part, "://") {
			words = append(words, part)
			continue
		}
		u := resolve(origin, part)
		if u == nil || s.uri != nil {
			return s, errors.New("gunakan satu URL thread atau forum Kaskus publik")
		}
		u.Path = strings.TrimSuffix(u.Path, "/")
		u.RawPath = ""
		u.RawQuery = ""
		if !threadPath.MatchString(u.Path) && !forumPath.MatchString(u.Path) {
			return s, errors.New("URL seed harus mengarah ke thread, forum, atau komunitas Kaskus")
		}
		// The public legacy /forum/<id> links redirect to /komunitas/<id>.
		if strings.HasPrefix(u.Path, "/forum/") {
			u.Path = "/komunitas/" + strings.TrimPrefix(u.Path, "/forum/")
		}
		s.uri = u
	}
	s.term = strings.Join(words, " ")
	return s, nil
}

type threadLink struct {
	id, title string
	u         *url.URL
}

func discover(d *goquery.Document, raw string, forum bool) []threadLink {
	root := d.Find("[data-search-results],.search-results").First()
	if root.Length() == 0 {
		root = d.Find("main").First()
	}
	if forum && root.Length() == 0 {
		root = d.Selection
	}
	sel := "a[href]"
	if forum {
		sel = ".jsThreadCard a[href*='/thread/'], article a[href*='/thread/'], [data-thread-id] a[href*='/thread/']"
	}
	var out []threadLink
	seen := map[string]bool{}
	root.Find(sel).Each(func(_ int, a *goquery.Selection) {
		u := resolve(raw, a.AttrOr("href", ""))
		if u == nil {
			return
		}
		m := threadPath.FindStringSubmatch(u.Path)
		if m == nil || seen[m[1]] {
			return
		}
		title := clean(a.Text())
		if title == "" {
			return
		}
		u.Path = strings.TrimSuffix(u.Path, "/")
		u.RawPath = ""
		u.RawQuery = ""
		seen[m[1]] = true
		out = append(out, threadLink{m[1], title, u})
	})
	return out
}

func matches(text, term string) bool {
	text = strings.ToLower(text)
	for _, word := range strings.Fields(strings.ToLower(term)) {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

func unavailable(msg string) error {
	return &collect.Error{Kind: collect.ErrPlatformChanged, Err: errors.New(msg)}
}

func (c *Collector) Collect(ctx context.Context, req collect.Request, out chan<- collect.RawItem) (string, error) {
	input := portal.SearchTerm(req)
	if input == "" {
		return "", &collect.Error{Kind: collect.ErrPermanent, Err: errors.New("keyword Kaskus kosong")}
	}
	s, e := parseSeed(req.Query)
	if e == nil && req.Variant != "" {
		var v seed
		v, e = parseSeed(req.Variant)
		if e == nil {
			if v.uri == nil {
				v.uri = s.uri
			}
			s = v
		}
	}
	if e != nil {
		return "", &collect.Error{Kind: collect.ErrPermanent, Err: e}
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 40
	}
	limit = min(limit, 1000)
	maxPages, maxThreads := 3, 12
	if req.Deep {
		maxPages, maxThreads = 8, 60
	}
	sent, visited := 0, 0
	send := func(items []collect.RawItem) error {
		for _, it := range portal.FilterPage(items, req.Since, req.Until) {
			if sent == limit {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case out <- it:
				sent++
			}
		}
		return nil
	}
	if s.uri != nil {
		if m := threadPath.FindStringSubmatch(s.uri.Path); m != nil {
			d, e := c.page(ctx, s.uri.String())
			if e != nil {
				return "", e
			}
			items := readThread(d, m[1])
			if len(items) == 0 {
				return "", unavailable("Kaskus: isi thread pada seed publik tidak tersedia")
			}
			if !matches(items[0].Title+" "+items[0].Text, s.term) {
				return "", nil
			}
			return "", send(items)
		}
	}
	uri := origin + "/search?" + url.Values{"q": {s.term}}.Encode()
	forum := s.uri != nil
	if forum {
		uri = s.uri.String()
	}
	seen := map[string]bool{}
	pages := map[string]bool{}
	limited := false
	for len(pages) < maxPages && uri != "" && !pages[uri] && visited < maxThreads && sent < limit {
		pages[uri] = true
		d, e := c.page(ctx, uri)
		if e != nil {
			return "", e
		}
		links := discover(d, uri, forum)
		if len(links) == 0 {
			if !forum {
				msg := strings.ToLower(clean(d.Find("main").Text()))
				if strings.Contains(msg, "tidak ada hasil") || strings.Contains(msg, "tidak ditemukan hasil") {
					break
				}
				// The native index often renders only a JS shell. Search the titles actually
				// visible on the public landing page, and disclose this narrower coverage.
				forum = true
				limited = true
				uri = origin + "/forum"
				continue
			}
			return "", unavailable("Kaskus: halaman forum publik tidak memuat tautan thread yang dapat dibaca")
		}
		for _, l := range links {
			if visited >= maxThreads || sent >= limit {
				break
			}
			if seen[l.id] || (forum && !matches(l.title, s.term)) {
				continue
			}
			seen[l.id] = true
			visited++
			detail, e := c.page(ctx, l.u.String())
			if e != nil {
				return "", e
			}
			items := readThread(detail, l.id)
			if len(items) == 0 {
				// A public card establishes the title and permalink only. Keep the full
				// text blank so subsequent analysis can distinguish a discovery record.
				limited = true
				items = []collect.RawItem{{Platform: collect.Kaskus, NativeID: l.id, Title: l.title, URL: origin + "/thread/" + l.id, Collector: "kaskus:judul", TextOrigin: "post", CreatedAtPrecision: "unknown"}}
			}
			if e = send(items); e != nil {
				return "", e
			}
		}
		href := d.Find("a[rel=next]").First().AttrOr("href", "")
		next := resolve(uri, href)
		uri = ""
		if href != "" && next != nil && ((!forum && next.Path == "/search" && next.Query().Get("q") == s.term) || (forum && forumPath.MatchString(next.Path))) {
			uri = next.String()
		}
	}
	if limited {
		return "", unavailable("cakupan Kaskus terbatas: indeks pencarian atau isi thread hanya merender shell; hasil judul bersumber dari kartu publik")
	}
	return "", nil
}

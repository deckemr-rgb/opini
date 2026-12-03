// Package kaskus follows public search results to Kaskus forum threads.
package kaskus

import (
	"bytes"
	"context"

	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/opini-riset/opini/internal/collect"

	"github.com/opini-riset/opini/internal/collect/news"
	"github.com/opini-riset/opini/internal/collect/publicweb"
)

const origin = "https://m.kaskus.co.id"

var threadPath = regexp.MustCompile(`^/thread/([0-9a-fA-F]{24})(/[^/]+)?/?$`)
var postID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

type Collector struct{ web *publicweb.Reader }

func New(h *http.Client) *Collector { return &Collector{publicweb.New(h, "kaskus.co.id")} }
func (*Collector) Platform() string { return collect.Kaskus }
func (*Collector) Name() string     { return "kaskus" }
func (*Collector) Capabilities() collect.Caps {
	return collect.Caps{DateFilter: false, SortModes: []string{"relevance"}, MaxPerQuery: 1000}
}

func (c *Collector) page(ctx context.Context, raw string) (*goquery.Document, error) {
	b, h, e := c.web.Get(ctx, raw)
	if e != nil {
		return nil, e
	}
	if !strings.Contains(strings.ToLower(h.Get("Content-Type")), "html") {
		return nil, fmt.Errorf("respons Kaskus tidak memuat HTML")
	}
	return goquery.NewDocumentFromReader(bytes.NewReader(b))
}

func clean(s string) string { return strings.Join(strings.Fields(s), " ") }
func value(el *goquery.Selection, sel string) string {
	v := el.Find(sel).First()
	v.Find("script, style, form, blockquote, .signature").Remove()
	return clean(v.Text())
}
func makeItem(el *goquery.Selection, uri, id, title, body, parent string) collect.RawItem {
	timeEl := el.Find("time[datetime], [itemprop=datePublished]").First()
	date := timeEl.AttrOr("datetime", timeEl.AttrOr("content", ""))
	t, e := time.Parse(time.RFC3339, date)
	precision := "exact"
	if e != nil {
		precision = "unknown"
	}
	it := collect.RawItem{Platform: collect.Kaskus, URL: uri, NativeID: id, Title: title, Text: body, Collector: "kaskus", TextOrigin: "post", CreatedAt: t, CreatedAtPrecision: precision}
	if parent != "" {
		it.ParentID = parent
		it.MatchType = "reply_context"
		it.TextOrigin = "comment"
	}
	return it
}

func readThread(d *goquery.Document, id string) []collect.RawItem {
	// Public ID-only permalinks keep author names and tracking parameters out of exports.
	uri := origin + "/thread/" + id
	root := d.Find("main, #content").First()
	if root.Length() == 0 {
		root = d.Selection
	}
	title := clean(root.Find("h1").First().Text())
	orig := root.Find("[itemtype$='/DiscussionForumPosting'], article.thread, .thread-content, #thread-content, article").First()
	body := value(orig, "[itemprop=articleBody], .entry-content, .thread-body, .post-content")
	if body == "" && orig.Is(".thread-content,#thread-content") {
		copy := orig.Clone()
		copy.Find("script, style, form, blockquote, .signature, [data-post-id]").Remove()
		body = clean(copy.Text())
	}
	if body == "" && orig.Length() > 0 {
		fragment, _ := orig.Html()
		if article, e := news.ExtractArticle([]byte(fragment), uri); e == nil {
			body = article.Text
		}
	}
	if title == "" || body == "" {
		return nil
	}
	out := []collect.RawItem{makeItem(orig, uri, id, title, body, "")}
	seen := map[string]bool{}
	root.Find("[data-post-id], [itemtype$='/Comment'][id]").EachWithBreak(func(_ int, el *goquery.Selection) bool {
		pid := el.AttrOr("data-post-id", el.AttrOr("id", ""))
		if pid == id || !postID.MatchString(pid) || seen[pid] {
			return true
		}
		txt := value(el, "[itemprop=text], .post-content, .comment-content")
		if txt == "" {
			return true
		}
		seen[pid] = true
		out = append(out, makeItem(el, uri, id+":"+pid, "", txt, id))
		return len(out) < 101
	})
	return out
}

func resolve(raw, href string) *url.URL {
	base, _ := url.Parse(raw)
	u, e := base.Parse(href)
	if e != nil || u.User != nil || u.Port() != "" || u.Scheme != "https" {
		return nil
	}
	switch u.Hostname() {
	case "m.kaskus.co.id", "www.kaskus.co.id", "kaskus.co.id":
	default:
		return nil
	}
	u.Host = "m.kaskus.co.id"
	u.Fragment = ""
	return u
}

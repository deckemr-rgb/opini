// Package comments reads public reader replies embedded in a small sample of
// articles already found by the portal collector.
package comments

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/news"
	"github.com/opini-riset/opini/internal/collect/portal"
	"github.com/opini-riset/opini/internal/collect/publicweb"
)

type site struct{ name, domain, root, rows, body string }

var sites = []site{
	{"detik", "detik.com", "#thecomment2", ".komentar-iframe-min-comment-list-item, .komentar-iframe-min-comment-item, [data-comment-id]", ".komentar-iframe-min-comment-content, .komentar-iframe-min-comment-text, [itemprop=text]"},
	{"antara", "antaranews.com", "#comments", ".comment-body", ".comment-content, .comment-text, [itemprop=text]"},
}

type row struct{ ID, Text, Date string }
type result struct {
	Found bool
	Rows  []row
}

func (s site) expression() string {
	params, _ := json.Marshal([]string{s.root, s.rows, s.body})
	return fmt.Sprintf(`(async () => {
 const [rootSelector, rowSelector, bodySelector] = %s;
 const stop = Date.now()+1600;
 do {
  const root=document.querySelector(rootSelector);
  const rows=[];
  if(root) for(const el of root.querySelectorAll(rowSelector)){
   const body=el.querySelector(bodySelector);
   const text=body?.innerText?.trim();
   if(!text) continue;
   const id=el.dataset.commentId || el.id || el.querySelector(".reply[data-id]")?.dataset.id || "";
   const date=el.querySelector("time")?.getAttribute("datetime") || "";
   rows.push({id,text:text.slice(0,12000),date});
   if(rows.length>=40) break;
  }
  if(rows.length||Date.now()>=stop)return {found:!!root,rows};
  await new Promise(resolve=>setTimeout(resolve,100));
 }while(true);
 })()`, params)
}

// Detik publishes a short reader preview in an inline fetch. Bind the URL
// to the current article before accepting a comment as its child.
var detikArticle = regexp.MustCompile(`/d-([0-9]+)(?:/|$)`)
var detikPreview = regexp.MustCompile(`["'](https://apicomment\.detik\.com/detail-article/sneak-peek/\?article_id=([0-9]+)&channel_id=[0-9]+&site=dtk)["']`)

func previewURL(uri string, doc *goquery.Document) string {
	u, err := url.Parse(uri)
	if err != nil {
		return ""
	}
	id := detikArticle.FindStringSubmatch(u.Path)
	if id == nil {
		return ""
	}
	var endpoint string
	doc.Find("script:not([src])").EachWithBreak(func(_ int, script *goquery.Selection) bool {
		for _, m := range detikPreview.FindAllStringSubmatch(script.Text(), -1) {
			if m[2] == id[1] {
				endpoint = m[1]
				return false
			}
		}
		return true
	})
	return endpoint
}

func decodePreview(payload []byte) ([]row, error) {
	type entry struct{ Comment string }
	var preview struct {
		Status bool
		Data   entry
		V2     struct {
			List []entry `json:"list_comment"`
		} `json:"data_v2"`
	}
	if err := json.Unmarshal(payload, &preview); err != nil {
		return nil, err
	}
	if !preview.Status {
		return nil, fmt.Errorf("status pratinjau gagal")
	}
	var rows []row
	for _, item := range append(preview.V2.List, preview.Data) {
		text := []rune(strings.TrimSpace(item.Comment))
		if len(text) == 0 {
			continue
		}
		rows = append(rows, row{Text: string(text[:min(len(text), 12000)])})
		if len(rows) == 40 {
			break
		}
	}
	return rows, nil
}

type Collector struct{ web *publicweb.Reader }

func New(client *http.Client) *Collector {
	return &Collector{publicweb.New(client, "detik.com", "detik.net.id", "antaranews.com")}
}
func source(article string) (site, bool) {
	u, e := url.Parse(article)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return site{}, false
	}
	host := strings.ToLower(u.Hostname())
	for _, s := range sites {
		if host == s.domain || strings.HasSuffix(host, "."+s.domain) {
			return s, true
		}
	}
	return site{}, false
}
func SiteName(article string) string { s, _ := source(article); return s.name }

func (c *Collector) Replies(ctx context.Context, article collect.RawItem, req collect.Request) ([]collect.RawItem, error) {
	s, ok := source(article.URL)
	if !ok {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	uri := news.CanonicalURL(article.URL)
	b, h, e := c.web.Get(ctx, uri)
	if e != nil {
		return nil, e
	}
	doc, e := goquery.NewDocumentFromReader(bytes.NewReader(b))
	if e != nil {
		return nil, e
	}
	if doc.Find(s.root).Length() == 0 {
		return nil, fmt.Errorf("%s: widget komentar publik tidak ditemukan", s.name)
	}
	res, e := render(ctx, c.web, s, uri, b, h)
	if e != nil {
		return nil, e
	}
	if !res.Found {
		return nil, fmt.Errorf("%s: widget komentar tidak dapat dibaca", s.name)
	}
	if s.name == "detik" && len(res.Rows) == 0 {
		if endpoint := previewURL(uri, doc); endpoint != "" {
			payload, _, err := c.web.Get(ctx, endpoint)
			if err != nil {
				return nil, err
			}
			res.Rows, err = decodePreview(payload)
			if err != nil {
				return nil, fmt.Errorf("pratinjau Detik: %w", err)
			}
		}
	}
	var items []collect.RawItem
	seen := map[string]bool{}
	for _, v := range res.Rows {
		txt := strings.TrimSpace(v.Text)
		if txt == "" {
			continue
		}
		key := v.ID
		if key == "" {
			key = txt + "\x00" + v.Date
		}
		id := news.NativeID(article.NativeID + "\x00comment\x00" + key)
		if seen[id] {
			continue
		}
		seen[id] = true
		t, e := time.Parse(time.RFC3339, v.Date)
		precision := "exact"
		if e != nil {
			precision = "unknown"
		}
		items = append(items, collect.RawItem{Platform: collect.News, NativeID: id, ParentID: article.NativeID, URL: uri, Outlet: article.Outlet, Text: txt, CreatedAt: t, CreatedAtPrecision: precision, TextOrigin: "comment", MatchType: "reply_context", Collector: "comments:" + s.name})
	}
	return portal.FilterPage(items, req.Since, req.Until), nil
}

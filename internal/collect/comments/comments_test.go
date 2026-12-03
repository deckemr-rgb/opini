package comments

import (
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/netsafe"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestRenderedReplies(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows Job Object")
	}
	for _, s := range sites {
		t.Run(s.name, func(t *testing.T) {
			var n atomic.Int32
			host := "www." + s.domain
			uri := "https://" + host + "/berita/123"
			cls := "comment-body"
			content := "comment-content"
			if s.name == "detik" {
				cls = "komentar-iframe-min-comment-item"
				content = "komentar-iframe-min-comment-text"
			}
			// An inline timer adds the public reply after the initial HTML parse.
			page := "<div id='" + s.root[1:] + "'></div><script>setTimeout(()=>document.querySelector('" + s.root + "').innerHTML=\"<div class='" + cls + "' data-comment-id='2'><time datetime='2026-12-01T00:00:00Z'></time><div class='" + content + "'>Tanggapan sintetis</div></div>\",100)</script><img src='https://other.test/tracker'>"
			hc := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				n.Add(1)
				txt := page
				typ := "text/html"
				if r.URL.Path == "/robots.txt" {
					txt = "User-agent: *\nAllow: /"
					typ = "text/plain"
				} else if r.URL.String() != uri {
					t.Errorf("unexpected URL %s", r.URL)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {typ}}, Body: io.NopCloser(strings.NewReader(txt))}, nil
			})}
			items, err := New(hc).Replies(t.Context(), collect.RawItem{NativeID: "article-123", URL: uri, Outlet: s.domain}, collect.Request{})
			if err != nil {
				t.Fatal(err)
			}
			if len(items) != 1 {
				t.Fatalf("rows = %d", len(items))
			}
			v := items[0]
			if v.ParentID != "article-123" || v.Text != "Tanggapan sintetis" || v.MatchType != "reply_context" || v.TextOrigin != "comment" || v.CreatedAt.IsZero() || n.Load() != 2 {
				t.Fatalf("reply/requests: %+v, %d", v, n.Load())
			}
		})
	}
}
func TestLive(t *testing.T) {
	uri := os.Getenv("OPINI_LIVE_COMMENT_URL")
	if uri == "" {
		t.Skip("URL publik opt-in")
	}
	c := New(netsafe.NewClient(netsafe.Options{}))
	items, e := c.Replies(t.Context(), collect.RawItem{Platform: "news", NativeID: "live", URL: uri}, collect.Request{})
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("komentar dengan isi publik: %d", len(items))
}

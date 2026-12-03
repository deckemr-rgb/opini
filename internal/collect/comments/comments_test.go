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

func TestDetikPreview(t *testing.T) {
	const endpoint = "https://apicomment.detik.com/detail-article/sneak-peek/?article_id=123&channel_id=10&site=dtk"
	if runtime.GOOS != "windows" {
		t.Skip("Chrome Windows")
	}
	uri := "https://news.detik.com/berita/d-123/uji"
	hc := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch {
		case r.URL.Path == "/robots.txt":
			body = "User-agent: *\nAllow: /"
		case r.URL.String() == uri:
			body = "<div id='thecomment2'></div><script>const a='" + strings.Replace(endpoint, "article_id=123", "article_id=124", 1) + "'; const b='" + endpoint + "';</script>"
		case r.URL.String() == endpoint:
			body = `{"status":true,"data":{"comment":"Satu"},"data_v2":{"list_comment":[{"comment":"Satu","name":"Nama"},{"comment":"Dua"}]}}`
		default:
			t.Errorf("URL tidak sesuai %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	items, err := New(hc).Replies(t.Context(), collect.RawItem{NativeID: "induk", URL: uri}, collect.Request{})
	if err != nil || len(items) != 2 {
		t.Fatalf("items=%d err=%v", len(items), err)
	}
	for i, item := range items {
		if item.Text != []string{"Satu", "Dua"}[i] || item.ParentID != "induk" || item.CreatedAtPrecision != "unknown" {
			t.Fatalf("item: %+v", item)
		}
	}
}

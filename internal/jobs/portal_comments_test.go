package jobs

import (
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"testing"

	"github.com/opini-riset/opini/internal/collect"
)

type portalHTTP func(*http.Request) (*http.Response, error)

func (f portalHTTP) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPortalSearchWithComment(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows Job Object")
	}
	const article = "https://news.detik.com/berita/d-123/simulasi"
	hc := &http.Client{Transport: portalHTTP(func(r *http.Request) (*http.Response, error) {
		body := "<main></main>"
		ct := "text/html"
		switch {
		case r.URL.Path == "/robots.txt":
			body = "User-agent: *\nAllow: /"
			ct = "text/plain"
		case r.URL.Hostname() == "www.detik.com":
			body = fmt.Sprintf("<article class='list-content__item'><h3 class='media__title'><a href='%s'>Simulasi</a></h3></article>", article)
		case r.URL.String() == article:
			body = "<div id='thecomment2'><div data-comment-id='c1'><div itemprop='text'>Balasan sintetis</div></div></div>"
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {ct}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
	c := newPortal(hc)
	out := make(chan collect.RawItem, 10)
	_, err := c.Collect(t.Context(), collect.Request{Query: "simulasi", Limit: 2}, out)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 {
		t.Fatalf("jumlah hasil = %d", len(out))
	}
	p, r := <-out, <-out
	if r.ParentID != p.NativeID || r.TextOrigin != "comment" || r.Text != "Balasan sintetis" || p.TextOrigin != "article" {
		t.Fatalf("parent/reply: %+v %+v", p, r)
	}
}

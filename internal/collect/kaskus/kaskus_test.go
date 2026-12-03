package kaskus

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/netsafe"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const testID = "0123456789abcdef01234567"

func TestSpider(t *testing.T) {
	hits := 0
	hc := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		hits++
		if r.Header.Get("Cookie") != "" || r.URL.Host != "m.kaskus.co.id" {
			t.Fatal("sumber tidak diizinkan")
		}
		var body string
		switch r.URL.Path {
		case "/robots.txt":
			body = "User-agent: *\nDisallow: /api/"
		case "/search":
			if r.URL.Query().Get("q") != "angkutan kota" {
				t.Fatal(r.URL)
			}
			body = "<main><div class='search-results'><a href='/thread/" + testID + "/angkutan'>Hasil</a><a href='/thread/" + testID + "/duplikat'>Salinan</a><a href='https://outside.test/thread/" + testID + "'>lain</a></div></main>"
		case "/thread/" + testID + "/angkutan":
			body = "<main><h1>Angkutan kota</h1><article><time datetime='2026-11-10T00:00:00Z'></time><p itemprop='articleBody'>Trayek bus</p></article><div data-post-id='reply2'><p itemprop='text'>Jadwal baru</p></div></main>"
		default:
			t.Fatal(r.URL)
		}
		typ := "text/html"
		if r.URL.Path == "/robots.txt" {
			typ = "text/plain"
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {typ}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	c := New(hc)
	out := make(chan collect.RawItem, 4)
	_, err := c.Collect(t.Context(), collect.Request{Query: "utama", Variant: "angkutan kota"}, out)
	if err != nil {
		t.Fatal(err)
	}
	if hits != 3 || len(out) != 2 {
		t.Fatalf("requests %d, rows %d", hits, len(out))
	}
	thread, reply := <-out, <-out
	if thread.NativeID != testID || thread.Text != "Trayek bus" || thread.CreatedAt.IsZero() || reply.ParentID != thread.NativeID || reply.MatchType != "reply_context" || thread.URL != origin+"/thread/"+testID {
		t.Fatal(thread, reply)
	}
}
func TestLive(t *testing.T) {
	if os.Getenv("OPINI_LIVE_KASKUS") == "" {
		t.Skip("opt-in")
	}
	c := New(netsafe.NewClient(netsafe.Options{}))
	out := make(chan collect.RawItem, 3)
	_, e := c.Collect(context.Background(), collect.Request{Query: "ONE https://m.kaskus.co.id/forum", Limit: 2}, out)
	if e != nil {
		var ce *collect.Error
		if !errors.As(e, &ce) {
			t.Fatal(e)
		}
		t.Logf("status sumber: %s; item publik %d", e, len(out))
		return
	}
	t.Logf("item publik: %d", len(out))
}

package publicweb

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/opini-riset/opini/internal/collect"
)

type fakeHTTP func(*http.Request) (*http.Response, error)

func (f fakeHTTP) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPublicOnly(t *testing.T) {
	var calls []string
	hc := &http.Client{Transport: fakeHTTP(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.Path)
		h := make(http.Header)
		status := 200
		body := "User-agent: *\nDisallow: /private/"
		if r.URL.Path == "/moved" {
			status = 302
			h.Set("Location", "https://example.test/private/data")
		}
		if r.URL.Path == "/error/robots.txt" {
			status = 503
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	w := New(hc, "example.test")
	for _, s := range []string{"https://example.test/private/data", "https://example.test.evil.test/", "http://example.test/", "https://name:password@example.test/", "https://example.test:443/", "https://example.test/moved"} {
		if _, _, err := w.Get(context.Background(), s); err == nil {
			t.Errorf("allowed %s", s)
		}
	}
	if len(calls) != 2 || calls[0] != "/robots.txt" || calls[1] != "/moved" {
		t.Fatal(calls)
	}
}
func TestAccessDenialDuringRobots(t *testing.T) {
	hc := &http.Client{Transport: fakeHTTP(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/robots.txt" {
			t.Error("page fetched")
		}
		return &http.Response{StatusCode: 403, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	_, _, err := New(hc, "example.test").Get(t.Context(), "https://example.test/ok")
	var e *collect.Error
	if !errors.As(err, &e) || e.Kind != collect.ErrBanned {
		t.Fatal(err)
	}
}

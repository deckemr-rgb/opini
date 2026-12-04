package tiktokresearch

import (
	"errors"
	"github.com/opini-riset/opini/internal/collect"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestResearchErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		kind   collect.ErrKind
	}{
		{200, "", collect.ErrEmptyResponse}, {200, "truncated", collect.ErrPermanent}, {401, "", collect.ErrPermanent}, {403, "", collect.ErrPermanent}, {429, "", collect.ErrRateLimit}, {503, "", collect.ErrRetry}, {307, "", collect.ErrPermanent},
	} {
		t.Run(strconv.Itoa(tc.status), func(t *testing.T) {
			c := New("", &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "open.tiktokapis.com" {
					t.Fatal("bearer token forwarded")
				}
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {"https://another.test/"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})})
			_, err := c.page(t.Context(), "fixture", map[string]any{})
			var ce *collect.Error
			if !errors.As(err, &ce) || ce.Kind != tc.kind || strings.Contains(err.Error(), "fixture") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

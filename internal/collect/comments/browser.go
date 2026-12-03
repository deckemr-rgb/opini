package comments

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"
	"github.com/opini-riset/opini/internal/collect/browserslot"
	"github.com/opini-riset/opini/internal/collect/publicweb"
)

func browserURL(ctx context.Context, profile string) (string, error) {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-tick.C:
			b, e := os.ReadFile(filepath.Join(profile, "DevToolsActivePort"))
			if e != nil {
				continue
			}
			lines := strings.Fields(string(b))
			if len(lines) != 2 || !strings.HasPrefix(lines[1], "/devtools/browser/") {
				continue
			}
			n, e := strconv.Atoi(lines[0])
			if e == nil && n > 0 && n < 65536 {
				return fmt.Sprintf("ws://127.0.0.1:%d%s", n, lines[1]), nil
			}
		}
	}
}

// The browser has no direct network route. Fulfil a bounded set of read-only
// widget requests through the credential-free netsafe client, including robots checks.
func render(ctx context.Context, web *publicweb.Reader, s site, article string, body []byte, hdr http.Header) (result, error) {
	var empty result
	release, e := browserslot.Acquire(ctx)
	if e != nil {
		return empty, e
	}
	defer release()
	data := os.Getenv("OPINI_DATA")
	if data == "" {
		data = "E:/opini-data"
	}
	if !filepath.IsAbs(data) || !strings.EqualFold(filepath.VolumeName(data), "E:") {
		return empty, errors.New("profil Chrome membutuhkan OPINI_DATA absolut di drive E")
	}
	base := filepath.Join(data, "tmp", "chrome-komentar")
	if e = os.MkdirAll(base, 0700); e != nil {
		return empty, e
	}
	profile, e := os.MkdirTemp(base, s.name+"-")
	if e != nil {
		return empty, e
	}
	defer os.RemoveAll(profile) // exclusively owned, created above
	stop, e := startChrome([]string{"--headless=new", "--user-data-dir=" + profile, "--remote-debugging-port=0", "--remote-debugging-address=127.0.0.1", "--disable-gpu", "--disable-quic", "--disable-background-networking", "--disable-component-update", "--disable-extensions", "--no-first-run", "--no-default-browser-check", "--disable-sync", "--proxy-server=http://127.0.0.1:0", "--proxy-bypass-list=<-loopback>", "--force-webrtc-ip-handling-policy=disable_non_proxied_udp", "about:blank"})
	if e != nil {
		return empty, e
	}
	defer stop()
	ws, e := browserURL(ctx, profile)
	if e != nil {
		return empty, e
	}
	alloc, closeAlloc := remote.NewAllocator(ctx, ws, remote.NoModifyURL)
	defer closeAlloc()
	tab, closeTab := chromedp.NewContext(alloc)
	defer closeTab()
	if e = chromedp.Do(tab); e != nil {
		return empty, e
	}
	if _, e = chromedp.Call(tab, fetch.Enable, fetch.EnableParams{}); e != nil {
		return empty, e
	}
	events := chromedp.Events(tab, fetch.RequestPaused)
	go func() {
		document := true
		budget := 8
		for ev, err := range events {
			if err != nil {
				return
			}
			var payload []byte
			var headers http.Header
			if document && ev.ResourceType == network.ResourceTypeDocument && ev.Request.URL == article {
				document = false
				payload = body
				headers = hdr
			} else if ev.Request.Method == "GET" && budget > 0 && s.widgetURL(ev.Request.URL, ev.ResourceType) {
				budget--
				payload, headers, _ = web.Get(tab, ev.Request.URL)
			}
			if payload == nil {
				_, _ = chromedp.Call(tab, fetch.FailRequest, fetch.FailRequestParams{RequestID: ev.RequestID, ErrorReason: network.ErrorReasonBlockedByClient})
				continue
			}
			var pass []*fetch.HeaderEntry
			for _, name := range []string{"Content-Type", "Content-Security-Policy", "Access-Control-Allow-Origin", "X-Content-Type-Options"} {
				for _, value := range headers.Values(name) {
					pass = append(pass, &fetch.HeaderEntry{Name: name, Value: value})
				}
			}
			_, _ = chromedp.Call(tab, fetch.FulfillRequest, fetch.FulfillRequestParams{RequestID: ev.RequestID, ResponseCode: 200, ResponseHeaders: pass, Body: payload})
		}
	}()
	if e = chromedp.Do(tab, chromedp.Navigate(article)); e != nil {
		return empty, e
	}
	// Give deferred widgets a bounded opportunity to paint.
	return chromedp.Run(tab, chromedp.Evaluate[result](s.expression(), chromedp.EvalAwaitPromise))
}

func (s site) widgetURL(raw string, kind network.ResourceType) bool {
	u, e := url.Parse(raw)
	if e != nil {
		return false
	}
	if s.name == "detik" {
		return (kind == network.ResourceTypeScript && u.Host == "cdn.detik.net.id" && strings.HasPrefix(u.Path, "/libs/comment/")) ||
			((kind == network.ResourceTypeFetch || kind == network.ResourceTypeXHR) && u.Host == "apicomment.detik.com" && strings.HasPrefix(u.Path, "/detail-article/sneak-peek/"))
	}
	return false // Antara exposes its public comment list in the article HTML.
}

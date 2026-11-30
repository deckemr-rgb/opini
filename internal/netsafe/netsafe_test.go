package netsafe

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestBlockedAddrs(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "127.1.2.3", "10.0.0.1", "172.16.5.4", "192.168.1.1", "169.254.169.254",
		"100.64.0.1", "0.0.0.0", "0.1.2.3", "255.255.255.255", "224.0.0.1", "::1", "::",
		"fe80::1", "fc00::1", "fd12:3456::1", "ff02::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1",
		"::ffff:8.8.8.8", "64:ff9b::a00:1",
	}
	for _, s := range blocked {
		if !IsBlocked(netip.MustParseAddr(s)) {
			t.Errorf("%s seharusnya diblokir", s)
		}
	}
	allowed := []string{"8.8.8.8", "1.1.1.1", "142.250.4.100", "2606:4700:4700::1111", "100.128.0.1"}
	for _, s := range allowed {
		if IsBlocked(netip.MustParseAddr(s)) {
			t.Errorf("%s seharusnya diizinkan", s)
		}
	}
}

func TestTestModeOnlyAllowsLoopback(t *testing.T) {
	o := Options{AllowLoopbackForTest: true}
	if blockedAddr(netip.MustParseAddr("127.0.0.1"), o) || blockedAddr(netip.MustParseAddr("::1"), o) {
		t.Fatal("loopback harus diizinkan di mode test")
	}
	for _, s := range []string{"169.254.169.254", "10.0.0.1", "::ffff:127.0.0.1", "192.168.0.1"} {
		if !blockedAddr(netip.MustParseAddr(s), o) {
			t.Errorf("%s tetap harus diblokir di mode test", s)
		}
	}
}

// Request nyata lewat klien produksi: semuanya harus gagal tanpa menyentuh jaringan internal.
func TestClientRejectsInternalTargets(t *testing.T) {
	c := NewClient(Options{})
	cases := []struct {
		url  string
		want error
	}{
		{"http://127.0.0.1/", ErrBlockedIP},
		{"http://10.0.0.1/", ErrBlockedIP},
		{"http://169.254.169.254/latest/meta-data/", ErrBlockedIP},
		{"http://[::1]/", ErrBlockedIP},
		{"http://[::ffff:127.0.0.1]/", ErrBlockedIP},
		{"http://localhost/", ErrBlockedIP}, // lewat DNS → dicek di dial
		{"http://example.com:8080/", ErrBlockedPort},
		{"ftp://example.com/", ErrBlockedScheme},
		{"file:///etc/passwd", ErrBlockedScheme},
		{"http://user:pw@example.com/", ErrBadURL},
	}
	for _, tc := range cases {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, tc.url, nil)
		if err != nil {
			cancel()
			t.Fatalf("%s: %v", tc.url, err)
		}
		resp, err := c.Do(req)
		cancel()
		if err == nil {
			_ = resp.Body.Close()
			t.Errorf("%s: seharusnya ditolak", tc.url)
			continue
		}
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: error %v, mau %v", tc.url, err, tc.want)
		}
	}
}

func TestDialControlRejectsPort8080(t *testing.T) {
	// DNS rebinding / host yang resolve ke IP publik di port non-standar tetap ditolak di dial.
	if err := checkDialAddress("tcp", "93.184.216.34:8080", Options{}); !errors.Is(err, ErrBlockedPort) {
		t.Fatalf("port 8080 harus ditolak, dapat %v", err)
	}
	if err := checkDialAddress("tcp", "93.184.216.34:443", Options{}); err != nil {
		t.Fatalf("443 publik harus lolos: %v", err)
	}
	if err := checkDialAddress("tcp", "127.0.0.1:80", Options{}); !errors.Is(err, ErrBlockedIP) {
		t.Fatalf("loopback harus ditolak di dial, dapat %v", err)
	}
	if err := checkDialAddress("udp", "8.8.8.8:53", Options{}); err == nil {
		t.Fatal("udp harus ditolak")
	}
}

func TestRedirectToMetadataRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer srv.Close()
	c := NewClient(Options{AllowLoopbackForTest: true})
	resp, err := c.Get(srv.URL)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("redirect ke 169.254.169.254 seharusnya ditolak")
	}
	if !errors.Is(err, ErrBlockedIP) {
		t.Fatalf("error %v, mau ErrBlockedIP", err)
	}
}

func TestRedirectLimitAndNoReferer(t *testing.T) {
	var gotUA, gotRef []string
	mux := http.NewServeMux()
	mux.HandleFunc("/r/", func(w http.ResponseWriter, r *http.Request) {
		gotUA = append(gotUA, r.UserAgent())
		gotRef = append(gotRef, r.Referer())
		n := len(strings.TrimPrefix(r.URL.Path, "/r/"))
		if n >= 5 {
			_, _ = w.Write([]byte("ok"))
			return
		}
		http.Redirect(w, r, r.URL.Path+"x", http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := NewClient(Options{AllowLoopbackForTest: true})

	// 3 redirect: /r/xx → xxx → xxxx → xxxxx (OK)
	resp, err := c.Get(srv.URL + "/r/xx")
	if err != nil {
		t.Fatalf("3 redirect harus lolos: %v", err)
	}
	_ = resp.Body.Close()
	for i := range gotUA {
		if gotUA[i] != UserAgent {
			t.Errorf("UA hop %d = %q", i, gotUA[i])
		}
		if gotRef[i] != "" {
			t.Errorf("Referer hop %d = %q, harus kosong", i, gotRef[i])
		}
	}
	// 4 redirect: ditolak
	resp, err = c.Get(srv.URL + "/r/x")
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("4 redirect seharusnya ditolak")
	}
	if !errors.Is(err, ErrTooManyRedirect) {
		t.Fatalf("error %v", err)
	}
}

func TestClientConfig(t *testing.T) {
	c := NewClient(Options{})
	if c.Timeout != 10*time.Second {
		t.Fatalf("timeout %v", c.Timeout)
	}
	st, ok := c.Transport.(*safeTransport)
	if !ok {
		t.Fatal("transport bukan safeTransport")
	}
	tr := st.base.(*http.Transport)
	if tr.Proxy != nil {
		t.Fatal("Proxy harus nil")
	}
	if tr.ResponseHeaderTimeout != 5*time.Second {
		t.Fatalf("ResponseHeaderTimeout %v", tr.ResponseHeaderTimeout)
	}
}

func TestValidateURL(t *testing.T) {
	ok := []string{"https://example.com/a.jpg", "http://example.com:80/", "https://example.com:443/x"}
	for _, s := range ok {
		u, _ := url.Parse(s)
		if err := ValidateURL(u, Options{}); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	bad := []string{"http://example.com:8080/", "gopher://x/", "http:///nohost", "http://10.1.1.1/"}
	for _, s := range bad {
		u, _ := url.Parse(s)
		if err := ValidateURL(u, Options{}); err == nil {
			t.Errorf("%s seharusnya ditolak", s)
		}
	}
}

func TestExpandURL(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/short", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/mid", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/mid", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/final?id=7", http.StatusFound)
	})
	mux.HandleFunc("/final", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed) // paksa fallback GET
			return
		}
		_, _ = w.Write([]byte("hai"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := NewClient(Options{AllowLoopbackForTest: true})
	got, err := ExpandURL(context.Background(), c, srv.URL+"/short")
	if err != nil {
		t.Fatal(err)
	}
	if got != srv.URL+"/final?id=7" {
		t.Fatalf("final %q", got)
	}
	if _, err := ExpandURL(context.Background(), NewClient(Options{}), "http://127.0.0.1/x"); !errors.Is(err, ErrBlockedIP) {
		t.Fatalf("expand ke loopback harus ditolak: %v", err)
	}
}

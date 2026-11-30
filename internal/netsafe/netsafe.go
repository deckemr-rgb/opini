// Package netsafe menyediakan klien HTTP keluar yang aman dari SSRF (PROMPT §5.4C):
// hanya http/https port 80/443, IP tujuan diperiksa di tingkat dial (menahan DNS rebinding),
// tanpa proxy env, redirect maksimal 3 dengan validasi ulang tiap hop, tanpa Referer, UA generik.
package netsafe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// UserAgent generik untuk semua request keluar.
const UserAgent = "Mozilla/5.0 (compatible; OpiniResearch/0.1)"

const (
	// MaxRedirects jumlah redirect maksimal yang diikuti.
	MaxRedirects          = 3
	totalTimeout          = 10 * time.Second
	responseHeaderTimeout = 5 * time.Second
	dialTimeout           = 5 * time.Second
)

// Kesalahan yang dapat diperiksa dengan errors.Is.
var (
	ErrBlockedIP       = errors.New("netsafe: alamat IP tujuan diblokir")
	ErrBlockedScheme   = errors.New("netsafe: skema URL tidak diizinkan")
	ErrBlockedPort     = errors.New("netsafe: port tidak diizinkan")
	ErrTooManyRedirect = errors.New("netsafe: terlalu banyak redirect")
	ErrBadURL          = errors.New("netsafe: URL tidak valid")
)

// Options mengatur klien. Nilai nol = mode produksi (paling ketat).
type Options struct {
	// AllowLoopbackForTest HANYA untuk test: mengizinkan IP loopback (127.0.0.0/8, ::1) dan port
	// apa pun (httptest memakai port acak). Rentang terlarang lain tetap ditolak.
	// Field ini sengaja tidak dipetakan dari config produksi.
	AllowLoopbackForTest bool
}

// NewClient membuat *http.Client aman.
func NewClient(opts Options) *http.Client {
	d := &net.Dialer{
		Timeout:   dialTimeout,
		KeepAlive: 30 * time.Second,
		Control: func(network, address string, _ syscall.RawConn) error {
			return checkDialAddress(network, address, opts)
		},
	}
	tr := &http.Transport{
		Proxy:                 nil, // proxy env tidak dipakai
		DialContext:           d.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: responseHeaderTimeout,
		ExpectContinueTimeout: time.Second,
	}
	return &http.Client{
		Transport: &safeTransport{base: tr, opts: opts},
		Timeout:   totalTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > MaxRedirects {
				return fmt.Errorf("%w (> %d)", ErrTooManyRedirect, MaxRedirects)
			}
			req.Header.Del("Referer")
			return ValidateURL(req.URL, opts)
		},
	}
}

// safeTransport memvalidasi setiap request (hop pertama maupun redirect), membuang Referer,
// dan memasang UA generik.
type safeTransport struct {
	base http.RoundTripper
	opts Options
}

func (t *safeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := ValidateURL(req.URL, t.opts); err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	r2 := req.Clone(req.Context())
	r2.Header.Del("Referer")
	r2.Header.Set("User-Agent", UserAgent)
	return t.base.RoundTrip(r2)
}

// ValidateURL memeriksa skema (http/https), host, userinfo, port (80/443) dan IP literal.
func ValidateURL(u *url.URL, opts Options) error {
	if u == nil {
		return ErrBadURL
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	default:
		return fmt.Errorf("%w: %q", ErrBlockedScheme, u.Scheme)
	}
	if u.User != nil {
		return fmt.Errorf("%w: userinfo tidak diizinkan", ErrBadURL)
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("%w: host kosong", ErrBadURL)
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n <= 0 || n > 65535 {
			return fmt.Errorf("%w: port %q", ErrBlockedPort, p)
		}
		if !opts.AllowLoopbackForTest && n != 80 && n != 443 {
			return fmt.Errorf("%w: %d", ErrBlockedPort, n)
		}
	}
	if a, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		if blockedAddr(a, opts) {
			return fmt.Errorf("%w: %s", ErrBlockedIP, a)
		}
	}
	return nil
}

// checkDialAddress dipanggil oleh net.Dialer.Control setelah resolusi DNS: address = "ip:port".
func checkDialAddress(network, address string, opts Options) error {
	switch network {
	case "tcp", "tcp4", "tcp6":
	default:
		return fmt.Errorf("%w: jaringan %q", ErrBlockedIP, network)
	}
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: alamat dial %q: %v", ErrBlockedIP, address, err)
	}
	if blockedAddr(ap.Addr(), opts) {
		return fmt.Errorf("%w: %s", ErrBlockedIP, ap.Addr())
	}
	if !opts.AllowLoopbackForTest && ap.Port() != 80 && ap.Port() != 443 {
		return fmt.Errorf("%w: %d", ErrBlockedPort, ap.Port())
	}
	return nil
}

var blockedPrefixes = func() []netip.Prefix {
	ss := []string{
		"0.0.0.0/8",       // "this network"
		"10.0.0.0/8",      // privat
		"100.64.0.0/10",   // CGNAT
		"127.0.0.0/8",     // loopback
		"169.254.0.0/16",  // link-local (metadata cloud)
		"172.16.0.0/12",   // privat
		"192.0.0.0/24",    // IETF protocol assignments
		"192.0.2.0/24",    // TEST-NET-1
		"192.88.99.0/24",  // 6to4 relay
		"192.168.0.0/16",  // privat
		"198.18.0.0/15",   // benchmark
		"198.51.100.0/24", // TEST-NET-2
		"203.0.113.0/24",  // TEST-NET-3
		"224.0.0.0/4",     // multicast
		"240.0.0.0/4",     // reserved + broadcast 255.255.255.255
		"::/128",          // unspecified
		"::1/128",         // loopback
		"::ffff:0:0/96",   // IPv4-mapped
		"64:ff9b::/96",    // NAT64 (dapat memetakan ke IPv4 internal)
		"64:ff9b:1::/48",  // NAT64 lokal
		"100::/64",        // discard
		"2001:db8::/32",   // dokumentasi
		"2002::/16",       // 6to4 (menyematkan IPv4)
		"fc00::/7",        // ULA
		"fe80::/10",       // link-local
		"fec0::/10",       // site-local (usang)
		"ff00::/8",        // multicast
	}
	out := make([]netip.Prefix, 0, len(ss))
	for _, s := range ss {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// IsBlocked melaporkan apakah IP termasuk rentang terlarang (mode produksi).
func IsBlocked(a netip.Addr) bool { return blockedAddr(a, Options{}) }

func blockedAddr(a netip.Addr, opts Options) bool {
	if !a.IsValid() {
		return true
	}
	a = a.WithZone("")
	if opts.AllowLoopbackForTest && a.IsLoopback() && !a.Is4In6() {
		return false
	}
	if a.Is4In6() {
		// IPv4-mapped (::ffff:a.b.c.d) selalu ditolak, apa pun IPv4 setelah Unmap().
		return true
	}
	if a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsInterfaceLocalMulticast() || a.IsMulticast() || a.IsUnspecified() {
		return true
	}
	for _, p := range blockedPrefixes {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// ExpandURL mengikuti redirect (≤3) untuk resolusi tautan pendek: HEAD dulu, fallback GET bila HEAD
// gagal atau berstatus ≥400. Mengembalikan URL final. Body tidak dibaca.
func ExpandURL(ctx context.Context, client *http.Client, rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrBadURL, err)
	}
	final, herr := doFinal(ctx, client, http.MethodHead, u.String())
	if herr == nil {
		return final, nil
	}
	if isPolicyErr(herr) {
		return "", fmt.Errorf("expand HEAD %s: %w", rawURL, herr)
	}
	final, gerr := doFinal(ctx, client, http.MethodGet, u.String())
	if gerr != nil {
		return "", fmt.Errorf("expand GET %s: %w", rawURL, gerr)
	}
	return final, nil
}

func isPolicyErr(err error) bool {
	return errors.Is(err, ErrBlockedIP) || errors.Is(err, ErrBlockedPort) ||
		errors.Is(err, ErrBlockedScheme) || errors.Is(err, ErrTooManyRedirect) || errors.Is(err, ErrBadURL)
}

func doFinal(ctx context.Context, client *http.Client, method, u string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return "", fmt.Errorf("buat request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	return resp.Request.URL.String(), nil
}

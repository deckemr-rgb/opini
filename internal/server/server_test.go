package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/auth"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/snapshot"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func newTestServer(t *testing.T) *Server {
	t.Helper()
	s := New(&config.Config{}, nil, quietLog())
	s.Extra = append(s.Extra, func(s *Server) {
		s.Mux().HandleFunc("GET /x/stream", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(strings.Repeat("data ", 200)))
		})
		s.Mux().HandleFunc("GET /x/page", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(strings.Repeat("halo ", 200)))
		})
		s.Mux().HandleFunc("GET /x/csp", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", "default-src 'none'")
			_, _ = w.Write([]byte("x"))
		})
		s.Mux().HandleFunc("GET /x/panic", func(w http.ResponseWriter, r *http.Request) {
			panic("uji panic")
		})
	})
	return s
}

func do(t *testing.T, h http.Handler, method, path string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, nil)
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHealthzNoAuthAndHeaders(t *testing.T) {
	h := newTestServer(t).Handler()
	w := do(t, h, "GET", "/healthz", nil)
	if w.Code != 200 || w.Body.String() != "ok" {
		t.Fatalf("healthz: %d %q", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Security-Policy"); got != CSP {
		t.Fatalf("CSP tidak persis: %q", got)
	}
	want := "default-src 'self'; img-src 'self' data:; frame-src https://www.youtube-nocookie.com; connect-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self'; object-src 'none'; base-uri 'self'"
	if CSP != want {
		t.Fatal("konstanta CSP berubah")
	}
	for k, v := range map[string]string{
		"Referrer-Policy":        "strict-origin-when-cross-origin",
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Permissions-Policy":     "camera=(), microphone=(), geolocation=()",
	} {
		if w.Header().Get(k) != v {
			t.Errorf("header %s = %q", k, w.Header().Get(k))
		}
	}
}

func TestHandlerCSPNotOverwritten(t *testing.T) {
	h := newTestServer(t).Handler()
	w := do(t, h, "GET", "/x/csp", nil)
	if got := w.Header().Get("Content-Security-Policy"); got != "default-src 'none'" {
		t.Fatalf("CSP handler tertimpa: %q", got)
	}
}

func TestRedirectWithoutLogin(t *testing.T) {
	h := newTestServer(t).Handler()
	w := do(t, h, "GET", "/pencarian", nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/login?next=%2Fpencarian" {
		t.Fatalf("redirect: %d %q", w.Code, w.Header().Get("Location"))
	}
	w = do(t, h, "GET", "/survei", map[string]string{"HX-Request": "true", "HX-Current-URL": "http://127.0.0.1:8080/explorer?a=1"})
	if w.Header().Get("HX-Redirect") != "/login?next=%2Fexplorer%3Fa%3D1" {
		t.Fatalf("HX-Redirect: %q", w.Header().Get("HX-Redirect"))
	}
}

func TestPostWithoutCSRFForbidden(t *testing.T) {
	s := newTestServer(t)
	// Login form tanpa token pra-login → 403.
	r := httptest.NewRequest("POST", "/login", strings.NewReader("username=a&password=b"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("POST /login tanpa csrf: %d", w.Code)
	}
	// Handler terlindung dengan sesi tetapi tanpa token → 403.
	h := s.Auth.CSRF(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	r = httptest.NewRequest("POST", "/x", nil)
	r = r.WithContext(auth.WithSession(r.Context(), &auth.Session{CSRF: "abc"}))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("POST tanpa token: %d", w.Code)
	}
}

func TestGzip(t *testing.T) {
	h := newTestServer(t).Handler()
	ae := map[string]string{"Accept-Encoding": "gzip"}
	w := do(t, h, "GET", "/x/stream", ae)
	if w.Header().Get("Content-Encoding") != "" {
		t.Fatal("gzip aktif untuk /stream")
	}
	if !strings.HasPrefix(w.Body.String(), "data ") {
		t.Fatal("body stream rusak")
	}
	w = do(t, h, "GET", "/x/page", ae)
	if w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatal("gzip tidak aktif untuk html")
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(zr)
	if !strings.HasPrefix(string(b), "halo ") {
		t.Fatal("isi gzip salah")
	}
	w = do(t, h, "GET", "/x/page", nil)
	if w.Header().Get("Content-Encoding") != "" {
		t.Fatal("gzip tanpa Accept-Encoding")
	}
}

func TestPanicRecovered(t *testing.T) {
	h := newTestServer(t).Handler()
	w := do(t, h, "GET", "/x/panic", nil)
	if w.Code != 500 {
		t.Fatalf("panic: %d", w.Code)
	}
	if w.Header().Get("Content-Security-Policy") != CSP {
		t.Fatal("header keamanan hilang pada 500")
	}
}

func TestStaticNoAuth(t *testing.T) {
	h := newTestServer(t).Handler()
	w := do(t, h, "GET", "/static/tidak-ada.js", nil)
	if w.Code != 404 {
		t.Fatalf("static: %d", w.Code)
	}
}

var csrfRe = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

// TestIntegrationLoginFlow alur penuh terhadap Postgres uji (Docker).
func TestIntegrationLoginFlow(t *testing.T) {
	if testing.Short() {
		t.Skip("integrasi")
	}
	dbURL := testpg.Start(t)
	ctx := context.Background()
	pool, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s := New(&config.Config{TmpDir: t.TempDir()}, pool, quietLog())
	if _, err := s.Auth.CreateUser(ctx, "peneliti1", "Peneliti Satu", "peneliti", "kata-sandi-uji-12"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Auth.CreateUser(ctx, "pendek", "", "coder", "pendek"); err == nil {
		t.Fatal("kata sandi pendek harus ditolak")
	}
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	// readyz
	resp, err := cl.Get(ts.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	latest, err := store.LatestVersion()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || !strings.Contains(string(body), fmt.Sprintf(`"migration":%d`, latest)) {
		t.Fatalf("readyz: %d %s", resp.StatusCode, body)
	}

	// GET /login: cookie pra-login. Template stub tidak memuat token, jadi ambil dari cookie
	// (double-submit: nilai form = nilai cookie).
	resp, err = cl.Get(ts.URL + "/login?next=/pencarian")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	var pre string
	for _, c := range resp.Cookies() {
		if c.Name == auth.PreCSRFCookie {
			pre = c.Value
			if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
				t.Fatal("cookie pra-login harus HttpOnly+Strict")
			}
		}
	}
	if m := csrfRe.FindSubmatch(body); m != nil {
		pre = string(m[1])
	}
	if pre == "" {
		t.Fatal("token pra-login tidak ada")
	}

	post := func(user, pass string) *http.Response {
		r, err := cl.PostForm(ts.URL+"/login", url.Values{"username": {user}, "password": {pass}, "csrf": {pre}, "next": {"/pencarian"}})
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r
	}
	// Salah kata sandi → 401, cookie pra-login diperbarui.
	r := post("peneliti1", "salah-salah-salah")
	if r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("login salah: %d", r.StatusCode)
	}
	for _, c := range r.Cookies() {
		if c.Name == auth.PreCSRFCookie {
			pre = c.Value
		}
	}
	r = post("peneliti1", "kata-sandi-uji-12")
	if r.StatusCode != http.StatusSeeOther || r.Header.Get("Location") != "/pencarian" {
		t.Fatalf("login: %d %q", r.StatusCode, r.Header.Get("Location"))
	}
	var sess *http.Cookie
	for _, c := range r.Cookies() {
		if c.Name == auth.SessionCookie {
			sess = c
		}
	}
	if sess == nil || !sess.HttpOnly || sess.SameSite != http.SameSiteStrictMode || sess.Path != "/" {
		t.Fatalf("cookie sesi salah: %+v", sess)
	}
	// Token mentah tidak tersimpan di DB.
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM web_sessions WHERE token_hash = convert_to($1,'UTF8')`, sess.Value).Scan(&n); err != nil || n != 0 {
		t.Fatalf("token mentah di DB? n=%d err=%v", n, err)
	}
	var last *time.Time
	_ = pool.QueryRow(ctx, `SELECT last_login_at FROM users WHERE username='peneliti1'`).Scan(&last)
	if last == nil {
		t.Fatal("last_login_at tidak diperbarui")
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action IN ('login','login_gagal')`).Scan(&n); err != nil || n < 2 {
		t.Fatalf("audit: %d %v", n, err)
	}

	for _, p := range []string{"/", "/pencarian", "/survei", "/ekspor", "/pengaturan"} {
		resp, err = cl.Get(ts.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("GET %s login: %d", p, resp.StatusCode)
		}
	}
	resp, _ = cl.Get(ts.URL + "/tidak-ada")
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("404: %d", resp.StatusCode)
	}
	resp, _ = cl.Get(ts.URL + "/dev/komponen")
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("/dev/komponen tanpa dev: %d", resp.StatusCode)
	}

	// CSRF sesi dari DB (template stub tidak mencetaknya).
	var csrf string
	if err := pool.QueryRow(ctx, `SELECT csrf_token FROM web_sessions LIMIT 1`).Scan(&csrf); err != nil {
		t.Fatal(err)
	}
	// Unduhan HTTP memakai sesi peneliti, CSRF, snapshot uji dan worker statistik lokal.
	if _, lookupErr := exec.LookPath("uv"); lookupErr == nil {
		workerDir, err := filepath.Abs("../../workers")
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("OPINI_WORKERS_DIR", workerDir)
		if _, err = pool.Exec(ctx, "INSERT INTO surveys (id,title) VALUES (303,'Survei ekspor UI')"); err != nil {
			t.Fatal(err)
		}
		manifest, err := snapshot.Create(ctx, pool, 303)
		if err != nil {
			t.Fatal(err)
		}
		page, err := cl.Get(ts.URL + "/ekspor")
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(page.Body)
		page.Body.Close()
		if err != nil || !strings.Contains(string(body), "Survei ekspor UI") {
			t.Fatal("snapshot tidak tercantum", err)
		}
		target := fmt.Sprintf("%s/ekspor/%d/paket.zip", ts.URL, manifest.ID)
		file, err := cl.PostForm(target, url.Values{"csrf": {csrf}})
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(file.Body)
		file.Body.Close()
		if err != nil || file.StatusCode != 200 || file.Header.Get("Content-Type") != "application/zip" || !bytes.HasPrefix(b, []byte("PK")) {
			t.Fatalf("paket status=%d type=%s err=%v", file.StatusCode, file.Header.Get("Content-Type"), err)
		}
	}
	// Logout tanpa token → 403.
	resp, _ = cl.PostForm(ts.URL+"/logout", url.Values{})
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatalf("logout tanpa csrf: %d", resp.StatusCode)
	}
	req, _ := http.NewRequest("POST", ts.URL+"/logout", nil)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err = cl.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("logout: %d", resp.StatusCode)
	}
	// Pakai cookie lama secara langsung: sesi sudah dihapus di DB.
	req, _ = http.NewRequest("GET", ts.URL+"/", nil)
	req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: sess.Value})
	resp, err = (&http.Client{CheckRedirect: cl.CheckRedirect}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(resp.Header.Get("Location"), "/login") {
		t.Fatalf("setelah logout: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	users, err := s.Auth.ListUsers(ctx)
	if err != nil || len(users) != 1 || users[0].Username != "peneliti1" {
		t.Fatalf("ListUsers: %+v %v", users, err)
	}
}

func TestRelTime(t *testing.T) {
	now := time.Now()
	if RelTime(now, now.Add(-2*time.Hour)) != "2 jam lalu" {
		t.Fatal(RelTime(now, now.Add(-2*time.Hour)))
	}
}

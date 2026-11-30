package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestHashVerify(t *testing.T) {
	h, err := HashPassword("rahasia-panjang-123")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h, "rahasia-panjang-123") {
		t.Fatal("hash memuat plaintext")
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Fatalf("format PHC salah: %s", h)
	}
	p, err := ParseHash(h)
	if err != nil {
		t.Fatal(err)
	}
	if p.Memory != 65536 || p.Time != 3 || p.Threads != 2 || len(p.Salt) != 16 || len(p.Hash) != 32 {
		t.Fatalf("parameter salah: %+v", p)
	}
	ok, err := VerifyPassword("rahasia-panjang-123", h)
	if err != nil || !ok {
		t.Fatalf("verify benar gagal: %v %v", ok, err)
	}
	ok, err = VerifyPassword("rahasia-panjang-124", h)
	if err != nil || ok {
		t.Fatalf("verify salah lolos: %v %v", ok, err)
	}
	h2, _ := HashPassword("rahasia-panjang-123")
	if h2 == h {
		t.Fatal("salt tidak acak")
	}
	if _, err := VerifyPassword("x", "$argon2i$v=19$m=1,t=1,p=1$YQ$YQ"); err == nil {
		t.Fatal("format salah harus galat")
	}
}

func TestCSRFMiddleware(t *testing.T) {
	s := NewService(nil, nil)
	h := s.CSRF(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	ctx := WithSession(context.Background(), &Session{User: User{ID: 1}, CSRF: "tok123"})

	cases := []struct {
		name   string
		method string
		header string
		form   string
		want   int
	}{
		{"GET tanpa token", "GET", "", "", 200},
		{"POST tanpa token", "POST", "", "", 403},
		{"POST token salah", "POST", "salah", "", 403},
		{"POST header benar", "POST", "tok123", "", 200},
		{"POST form benar", "POST", "", "tok123", 200},
		{"DELETE tanpa token", "DELETE", "", "", 403},
	}
	for _, c := range cases {
		var body *strings.Reader
		if c.form != "" {
			body = strings.NewReader(url.Values{"csrf": {c.form}}.Encode())
		} else {
			body = strings.NewReader("")
		}
		r := httptest.NewRequest(c.method, "/x", body).WithContext(ctx)
		if c.form != "" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if c.header != "" {
			r.Header.Set("X-CSRF-Token", c.header)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s: kode %d, mau %d", c.name, w.Code, c.want)
		}
	}
	// Tanpa sesi: token kosong tidak pernah cocok.
	r := httptest.NewRequest("POST", "/x", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Errorf("tanpa sesi: %d", w.Code)
	}
}

func TestRequireRole(t *testing.T) {
	s := NewService(nil, nil)
	h := s.RequireRole("admin")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	for role, want := range map[string]int{"admin": 200, "coder": 403} {
		r := httptest.NewRequest("GET", "/", nil)
		r = r.WithContext(WithSession(r.Context(), &Session{User: User{Role: role}}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("peran %s: %d mau %d", role, w.Code, want)
		}
	}
}

func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{
		"":                  "/",
		"/pencarian?q=a":    "/pencarian?q=a",
		"//evil.com":        "/",
		"/\\evil.com":       "/",
		"https://evil.com/": "/",
		"pencarian":         "/",
	} {
		if got := SafeNext(in); got != want {
			t.Errorf("SafeNext(%q)=%q mau %q", in, got, want)
		}
	}
}

func TestRateLimit(t *testing.T) {
	s := NewService(nil, nil)
	now := time.Now()
	s.now = func() time.Time { return now }
	k := s.rateKey("1.2.3.4", "Budi")
	for i := 0; i < rateMaxFail; i++ {
		if s.limited(k) {
			t.Fatalf("terbatas terlalu cepat di %d", i)
		}
		s.recordFail(k)
	}
	if !s.limited(k) {
		t.Fatal("harus terbatas")
	}
	now = now.Add(rateWindow + time.Second)
	if s.limited(k) {
		t.Fatal("jendela harus kedaluwarsa")
	}
}

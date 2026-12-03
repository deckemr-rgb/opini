package server

import (
	"context"
	"github.com/opini-riset/opini/internal/auth"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestRetentionAdminAndArchiveRole(t *testing.T) {
	ctx := context.Background()
	pool, err := store.Open(ctx, testpg.Start(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	dir := t.TempDir()
	s := New(&config.Config{DataDir: dir, TmpDir: dir}, pool, quietLog())
	router := s.Handler()
	if _, err := pool.Exec(ctx, "INSERT INTO surveys(id,title) VALUES(1,'Uji administrasi');INSERT INTO scope_keys(scope_id,key_enc) VALUES('survey:1','x')"); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"coder", "peneliti", "admin"} {
		if _, err := s.Auth.CreateUser(ctx, "uji-"+role, role, role, "kata-sandi-uji-12"); err != nil {
			t.Fatal(err)
		}
		ss, err := s.Auth.Login(ctx, "uji-"+role, "kata-sandi-uji-12", "127.0.0.1", "fixture")
		if err != nil {
			t.Fatal(err)
		}
		check := func(path string, form url.Values, want int) string {
			t.Helper()
			method := "GET"
			if form != nil {
				method = "POST"
			}
			r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: ss.Token})
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, r)
			if rec.Code != want {
				t.Fatalf("%s %s: %d, ingin %d", role, path, rec.Code, want)
			}
			return rec.Body.String()
		}
		settings := check("/pengaturan", nil, 200)
		if strings.Contains(settings, "Uji administrasi") != (role == "admin") {
			t.Fatal("daftar survei salah peran")
		}
		session, err := s.Auth.Lookup(ctx, ss.Token)
		if err != nil {
			t.Fatal(err)
		}
		form := url.Values{"scope": {"survey:1"}, "confirm": {"survey:1"}, "csrf": {session.CSRF}}
		if role == "coder" {
			check("/arsip/1", nil, 403)
		} else {
			check("/arsip/1", nil, 404)
		}
		if role != "admin" {
			check("/pengaturan/musnahkan", form, 403)
			continue
		}
		check("/pengaturan/musnahkan", form, 422)
		form.Set("ack", "yes")
		form.Set("csrf", "salah")
		check("/pengaturan/musnahkan", form, 403)
		form.Set("csrf", session.CSRF)
		check("/pengaturan/musnahkan", form, 303)
		var shredded bool
		if err := pool.QueryRow(ctx, "SELECT key_enc IS NULL FROM scope_keys WHERE scope_id='survey:1'").Scan(&shredded); err != nil || !shredded {
			t.Fatal("kunci fixture masih hidup", err)
		}
	}
}

package server

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
	"github.com/opini-riset/opini/web/static"
)

// R29: aset besar dilayani dari varian gzip pra-kompres, isi identik dengan berkas asli.
func TestStaticPrecompressedGzip(t *testing.T) {
	h := newTestServer(t).Handler()
	for _, name := range []string{"vendor/echarts-6.1.0.min.js", "vendor/lucide-sprite-1.84.0.svg"} {
		raw, err := static.FS.ReadFile(name)
		if err != nil {
			t.Fatalf("baca %s: %v", name, err)
		}
		u := static.URL(name)
		if u == "/static/"+name {
			t.Fatalf("%s tidak mendapat nama ber-hash", name)
		}

		w := do(t, h, "GET", u, map[string]string{"Accept-Encoding": "gzip, deflate, br"})
		if w.Code != 200 {
			t.Fatalf("%s: status %d", name, w.Code)
		}
		if ce := w.Header().Get("Content-Encoding"); ce != "gzip" {
			t.Fatalf("%s: Content-Encoding = %q, mau gzip", name, ce)
		}
		if !strings.Contains(w.Header().Get("Vary"), "Accept-Encoding") {
			t.Errorf("%s: Vary tanpa Accept-Encoding", name)
		}
		if cl, _ := strconv.Atoi(w.Header().Get("Content-Length")); cl != w.Body.Len() || cl >= len(raw) {
			t.Errorf("%s: Content-Length %d, body %d, asli %d", name, cl, w.Body.Len(), len(raw))
		}
		zr, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
		if err != nil {
			t.Fatalf("%s: gzip reader: %v", name, err)
		}
		got, err := io.ReadAll(zr)
		if err != nil || !bytes.Equal(got, raw) {
			t.Fatalf("%s: isi hasil dekompresi berbeda (err=%v)", name, err)
		}
		if w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Errorf("%s: Cache-Control %q", name, w.Header().Get("Cache-Control"))
		}

		// Tanpa Accept-Encoding / dengan q=0 → isi mentah.
		for _, ae := range []string{"", "gzip;q=0", "identity"} {
			w := do(t, h, "GET", u, map[string]string{"Accept-Encoding": ae})
			if w.Header().Get("Content-Encoding") != "" || !bytes.Equal(w.Body.Bytes(), raw) {
				t.Fatalf("%s AE=%q: harus isi mentah tanpa Content-Encoding", name, ae)
			}
		}
	}
	// Berkas kecil (< 1 KB) tidak dikompres, juga tidak oleh gzipMW.
	w := do(t, h, "GET", static.URL("img/logo.svg"), map[string]string{"Accept-Encoding": "gzip"})
	if w.Code != 200 || w.Header().Get("Content-Encoding") != "" {
		t.Fatalf("logo.svg: status %d, CE %q", w.Code, w.Header().Get("Content-Encoding"))
	}
	// HEAD: header ada, tanpa body.
	w = do(t, h, "HEAD", static.URL("vendor/echarts-6.1.0.min.js"), map[string]string{"Accept-Encoding": "gzip"})
	if w.Code != 200 || w.Body.Len() != 0 || w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("HEAD: status %d, body %d, CE %q", w.Code, w.Body.Len(), w.Header().Get("Content-Encoding"))
	}
}

func TestAcceptsGzip(t *testing.T) {
	cases := map[string]bool{
		"":                    false,
		"gzip":                true,
		"GZIP":                true,
		"br, gzip;q=0.5":      true,
		"gzip;q=0":            false,
		"gzip; q=0.0":         false,
		"gzip;q=0.001":        true,
		"*":                   true,
		"*;q=0":               false,
		"gzip;q=0, *":         false,
		"x-gzip":              true,
		"deflate, br":         false,
		"identity;q=1, *;q=0": false,
	}
	for ae, want := range cases {
		if got := acceptsGzip(ae); got != want {
			t.Errorf("acceptsGzip(%q) = %v, mau %v", ae, got, want)
		}
	}
}

func TestCompressibleSVGJSONCSV(t *testing.T) {
	for _, ct := range []string{"image/svg+xml", "application/json", "text/csv; charset=utf-8"} {
		if !compressible(ct) {
			t.Errorf("%s harus compressible", ct)
		}
	}
	if compressible("image/png") || compressible("font/woff2") {
		t.Error("biner tidak boleh compressible")
	}
}

// R22: ekspor .csv tidak lewat TimeoutHandler — writer mendukung Flush, punya batas waktu
// ExportTimeout, dan byte pertama sampai ke klien sebelum handler selesai.
func TestExportStreamsWithoutBuffering(t *testing.T) {
	release := make(chan struct{})
	gotFlusher := make(chan bool, 1)
	gotDeadline := make(chan time.Duration, 1)
	s := New(&config.Config{}, nil, quietLog())
	s.Extra = append(s.Extra, func(s *Server) {
		s.Mux().HandleFunc("GET /x/export.csv", func(w http.ResponseWriter, r *http.Request) {
			dl, ok := r.Context().Deadline()
			if ok {
				gotDeadline <- time.Until(dl)
			} else {
				gotDeadline <- 0
			}
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			_, _ = io.WriteString(w, "a,b\n")
			f, ok := w.(http.Flusher)
			gotFlusher <- ok
			if ok {
				f.Flush()
			}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			_, _ = io.WriteString(w, "1,2\n")
		})
	})
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	for _, ae := range []string{"identity", "gzip"} {
		req, _ := http.NewRequest("GET", ts.URL+"/x/export.csv", nil)
		req.Header.Set("Accept-Encoding", ae)
		tr := &http.Transport{DisableCompression: true}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		resp, err := tr.RoundTrip(req.WithContext(ctx))
		if err != nil {
			cancel()
			t.Fatalf("AE=%s: %v", ae, err)
		}
		if !<-gotFlusher {
			t.Fatalf("AE=%s: writer ekspor tidak mendukung Flush (masih di-buffer TimeoutHandler)", ae)
		}
		if d := <-gotDeadline; d <= HandlerTimeout || d > ExportTimeout {
			t.Errorf("AE=%s: sisa batas waktu %v, mau (%v, %v]", ae, d, HandlerTimeout, ExportTimeout)
		}
		var body io.Reader = resp.Body
		if ae == "gzip" {
			if resp.Header.Get("Content-Encoding") != "gzip" {
				t.Fatalf("CSV tidak di-gzip saat diminta")
			}
			zr, err := gzip.NewReader(resp.Body)
			if err != nil {
				t.Fatalf("gzip reader: %v", err)
			}
			body = zr
		}
		// Baris pertama harus terbaca SEBELUM handler dilepas.
		line, err := bufio.NewReader(body).ReadString('\n')
		if err != nil || line != "a,b\n" {
			t.Fatalf("AE=%s: baris pertama %q (%v) — ekspor ter-buffer", ae, line, err)
		}
		release <- struct{}{}
		_ = resp.Body.Close()
		cancel()
	}
}

// Rute biasa tetap di bawah TimeoutHandler (tanpa Flusher).
func TestRegularRouteStillTimeoutWrapped(t *testing.T) {
	gotFlusher := make(chan bool, 1)
	s := New(&config.Config{}, nil, quietLog())
	s.Extra = append(s.Extra, func(s *Server) {
		s.Mux().HandleFunc("GET /x/biasa", func(w http.ResponseWriter, r *http.Request) {
			_, ok := w.(http.Flusher)
			gotFlusher <- ok
			_, _ = io.WriteString(w, "ok")
		})
	})
	w := do(t, s.Handler(), "GET", "/x/biasa", nil)
	if w.Code != 200 || <-gotFlusher {
		t.Fatalf("rute biasa harus lewat TimeoutHandler (status %d)", w.Code)
	}
}

// Migrasi 00002: indeks performa terbentuk (valid) saat up dan hilang saat turun ke versi 1.
func TestMigrasi00002Indeks(t *testing.T) {
	url := testpg.StartRaw(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := store.MigrateUp(ctx, url); err != nil {
		t.Fatalf("MigrateUp: %v", err)
	}
	if v, err := store.Version(ctx, url); err != nil || v < 2 {
		t.Fatalf("versi %d (%v), mau >= 2", v, err)
	}
	c, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("konek: %v", err)
	}
	defer c.Close(ctx)
	idx := []string{"posts_image_hash_idx", "posts_canonical_url_hidx", "posts_source_url_hidx"}
	cek := func(want bool) {
		t.Helper()
		for _, n := range idx {
			var ada, valid bool
			err := c.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_class WHERE relname=$1),
				COALESCE((SELECT i.indisvalid FROM pg_index i JOIN pg_class c ON c.oid=i.indexrelid WHERE c.relname=$1), false)`,
				n).Scan(&ada, &valid)
			if err != nil {
				t.Fatalf("cek indeks %s: %v", n, err)
			}
			if ada != want || (want && !valid) {
				t.Errorf("indeks %s: ada=%v valid=%v, mau ada=%v", n, ada, valid, want)
			}
		}
	}
	cek(true)

	// Planner memakai indeks image_hash untuk lookup kesamaan (tabel kecil → paksa tanpa seqscan).
	if _, err := c.Exec(ctx, `SET enable_seqscan = off`); err != nil {
		t.Fatalf("set: %v", err)
	}
	var plan strings.Builder
	rows, err := c.Query(ctx, `EXPLAIN SELECT post_pk FROM posts WHERE image_hash = 'x' LIMIT 500`)
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	for rows.Next() {
		var l string
		_ = rows.Scan(&l)
		plan.WriteString(l + "\n")
	}
	rows.Close()
	if !strings.Contains(plan.String(), "posts_image_hash_idx") {
		t.Errorf("rencana tidak memakai posts_image_hash_idx:\n%s", plan.String())
	}
	_, _ = c.Exec(ctx, `RESET enable_seqscan`)

	if err := store.MigrateDownTo(ctx, url, 1); err != nil {
		t.Fatalf("MigrateDownTo 1: %v", err)
	}
	cek(false)
	if err := store.MigrateUp(ctx, url); err != nil {
		t.Fatalf("MigrateUp ulang: %v", err)
	}
	cek(true)
}

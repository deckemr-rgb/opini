package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/search"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

// TestCheckTestDB (K-11): DB utama ditolak dalam bentuk URL apa pun, termasuk tanpa path, DSN key=value,
// alias host, dan host:port yang sama dengan OPINI_DB_URL.
func TestCheckTestDB(t *testing.T) {
	main := "postgres://opini:x@127.0.0.1:5433/opini?sslmode=disable"
	reject := []string{
		"postgres://opini:x@127.0.0.1:5433/opini?sslmode=disable",
		"postgres://opini:x@127.0.0.1:5433?sslmode=disable",
		"host=127.0.0.1 port=5433 user=opini dbname=opini",
		"postgres://opini:x@host.docker.internal:5433",
		"postgres://opini:x@localhost:5433",
	}
	for _, u := range reject {
		if err := checkTestDB(u, main); err == nil {
			t.Errorf("DB utama lolos: %q", u)
		}
	}
	// DB utama di port lain (dari konfigurasi) juga ditolak lewat host:port
	if err := checkTestDB("host=localhost port=6543 user=opini", "postgres://opini:x@127.0.0.1:6543/opini"); err == nil {
		t.Error("host:port OPINI_DB_URL lolos")
	}
	if err := checkTestDB("postgres://opini:test@127.0.0.1:55001/opini?sslmode=disable", main); err != nil {
		t.Errorf("DB uji ditolak: %v", err)
	}
	if err := checkTestDB("::bukan url::", main); err == nil {
		t.Error("URL tidak valid diterima")
	}
}

func TestRisetRange(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, search.WIB)
	s, u, err := risetRange(7, "2026-10-01", "2026-10-07", now)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Equal(time.Date(2026, 10, 1, 0, 0, 0, 0, search.WIB)) || !u.Equal(time.Date(2026, 10, 7, 23, 59, 59, 0, search.WIB)) {
		t.Fatalf("%v..%v", s, u)
	}
	if s, u, _ = risetRange(7, "", "", now); !u.Equal(now) || u.Sub(s) != 7*24*time.Hour {
		t.Fatalf("days: %v..%v", s, u)
	}
	if _, _, err := risetRange(7, "2026-01-01", "2026-03-01", now); err == nil {
		t.Fatal("rentang > 31 hari diterima")
	}
}

// TestEvidenceQueries (K-04): cek rentang juga memeriksa presisi 'day' (toleransi ±1 hari), dan duplikat
// URL ternormalisasi menangkap varian amp/m./query yang lolos UNIQUE(platform, native_id).
func TestEvidenceQueries(t *testing.T) {
	u := testpg.Start(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	pool, err := store.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	since := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	until := time.Date(2026, 10, 7, 23, 59, 59, 0, time.UTC)
	var sid string
	if err := pool.QueryRow(ctx, `INSERT INTO search_sessions (id, query, mode, since, until) VALUES (gen_random_uuid(), 'banjir', 'riset', $1, $2)
		RETURNING id::text`, since, until).Scan(&sid); err != nil {
		t.Fatal(err)
	}
	var run int64
	if err := pool.QueryRow(ctx, `INSERT INTO collection_runs (search_session_id, query_text, platform, collector)
		VALUES ($1::uuid, 'banjir', 'news', 'portal') RETURNING id`, sid).Scan(&run); err != nil {
		t.Fatal(err)
	}
	add := func(nid, url string, at time.Time, prec string) {
		t.Helper()
		var pk int64
		if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, created_at, created_at_precision, title)
			VALUES ('news', $1, $2, $2, $3, $4, $1) RETURNING post_pk`, nid, url, at, prec).Scan(&pk); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO run_items (run_id, post_pk) VALUES ($1, $2)`, run, pk); err != nil {
			t.Fatal(err)
		}
	}
	add("a", "https://news.detik.com/berita/d-1/banjir", since.Add(24*time.Hour), "exact")
	add("b", "https://m.news.detik.com/berita/d-1/banjir/amp/?utm_x=1", since.Add(25*time.Hour), "exact") // duplikat a
	add("c", "https://kompas.com/read/2", since.Add(-12*time.Hour), "day")                                // dalam toleransi
	add("d", "https://kompas.com/read/3", since.Add(-72*time.Hour), "day")                                // di luar rentang
	q := func(key string) (int, string) {
		t.Helper()
		for _, eq := range evidenceQueries {
			if eq.key != key {
				continue
			}
			var b strings.Builder
			n, err := printQuery(ctx, &b, pool, eq.sql, sid)
			if err != nil {
				t.Fatalf("%s: %v", key, err)
			}
			return n, b.String()
		}
		t.Fatalf("query %s tidak ada", key)
		return 0, ""
	}
	if n, out := q("out_of_range"); n != 1 || !strings.Contains(out, "day") {
		t.Fatalf("di luar rentang (presisi day): %d baris\n%s", n, out)
	}
	if n, out := q("dup_url_norm"); n != 1 || !strings.Contains(out, "detik.com/berita/d-1/banjir") {
		t.Fatalf("duplikat URL ternormalisasi: %d baris\n%s", n, out)
	}
	if n, _ := q("dup_native"); n != 0 {
		t.Fatalf("dup_native = %d", n)
	}
	// review r2: video YouTube rentang lampau bertanggal tak pasti (unknown, created_at kosong) dihitung
	// terpisah sebagai "tanggal tak terverifikasi", bukan sebagai item dalam rentang.
	if _, err := pool.Exec(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, created_at_precision, title, collector)
		VALUES ('youtube', 'yt1', 'https://youtu.be/yt1', 'https://youtu.be/yt1', 'unknown', 'yt1', 'ytdlp')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO run_items (run_id, post_pk) SELECT $1, post_pk FROM posts WHERE native_id = 'yt1'`, run); err != nil {
		t.Fatal(err)
	}
	in, unv, outR, err := rangeTotals(ctx, pool, sid)
	if err != nil {
		t.Fatal(err)
	}
	if in != 3 || unv != 1 || outR != 1 {
		t.Fatalf("kelas tanggal: dalam=%d tak_terverifikasi=%d luar=%d (mau 3/1/1)", in, unv, outR)
	}
	if n, out := q("range_collector"); n == 0 || !strings.Contains(out, "tanggal_tak_terverifikasi") || !strings.Contains(out, "ytdlp") {
		t.Fatalf("range_collector: %d baris\n%s", n, out)
	}
}

package imgproxy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/netsafe"
	"github.com/opini-riset/opini/internal/testpg"
)

func TestIntegrationImgCachePostgres(t *testing.T) {
	if testing.Short() {
		t.Skip("integrasi dilewati di -short")
	}
	dbURL := testpg.Start(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	img := encJPEG(t, 960, 540)
	var missHits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/ok.jpg", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(img) })
	mux.HandleFunc("/hilang.jpg", func(w http.ResponseWriter, r *http.Request) {
		missHits.Add(1)
		http.NotFound(w, r)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	s := &Service{
		DB:     pool,
		Dir:    t.TempDir(),
		Client: netsafe.NewClient(netsafe.Options{AllowLoopbackForTest: true}),
	}

	// Enqueue → pending; idempoten
	key, err := s.Enqueue(ctx, srv.URL+"/ok.jpg", "news")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enqueue(ctx, srv.URL+"/ok.jpg", "youtube"); err != nil {
		t.Fatal(err)
	}
	var status, platform string
	if err := pool.QueryRow(ctx, `SELECT status, platform FROM img_cache WHERE hash=$1`, key).Scan(&status, &platform); err != nil {
		t.Fatal(err)
	}
	if status != "pending" || platform != "news" {
		t.Fatalf("setelah enqueue: %s %s", status, platform)
	}

	// Fetch → ok, bytes, fetched_at
	if err := s.Fetch(ctx, key); err != nil {
		t.Fatal(err)
	}
	var n int64
	var fetched *time.Time
	if err := pool.QueryRow(ctx, `SELECT status, bytes, fetched_at FROM img_cache WHERE hash=$1`, key).Scan(&status, &n, &fetched); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(s.Path(key))
	if err != nil {
		t.Fatal(err)
	}
	if status != "ok" || n != fi.Size() || fetched == nil {
		t.Fatalf("setelah fetch: %s bytes=%d file=%d fetched=%v", status, n, fi.Size(), fetched)
	}

	// Gagal → failed + error; negative cache 24 jam tanpa jaringan
	bad, _ := s.Enqueue(ctx, srv.URL+"/hilang.jpg", "news")
	if err := s.Fetch(ctx, bad); !errors.Is(err, ErrBadStatus) {
		t.Fatalf("fetch gagal: %v", err)
	}
	var errMsg string
	if err := pool.QueryRow(ctx, `SELECT status, error FROM img_cache WHERE hash=$1`, bad).Scan(&status, &errMsg); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || errMsg == "" {
		t.Fatalf("status gagal: %s %q", status, errMsg)
	}
	if err := s.Fetch(ctx, bad); !errors.Is(err, ErrNegative) || missHits.Load() != 1 {
		t.Fatalf("negative cache: %v hits=%d", err, missHits.Load())
	}
	s.now = func() time.Time { return time.Now().Add(25 * time.Hour) }
	_ = s.Fetch(ctx, bad)
	if missHits.Load() != 2 {
		t.Fatalf("setelah 24 jam harus mencoba ulang, hits=%d", missHits.Load())
	}
	s.now = nil

	// Handler: hash tak dikenal → placeholder generik; hash dikenal + file → JPEG
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/img/"+Key("tak-ada"), nil))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("hash tak dikenal: %d %v", rec.Code, rec.Header())
	}
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/img/"+key, nil))
	if rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("hash dikenal: %v", rec.Header())
	}

	// Evict LRU di Postgres: 3 entri ok; yang last_access tertua dihapus.
	var keys []string
	for i, p := range []string{"/e1.jpg", "/e2.jpg", "/e3.jpg"} {
		mux.HandleFunc(p, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(img) })
		k, _ := s.Enqueue(ctx, srv.URL+p, "news")
		if err := s.Fetch(ctx, k); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `UPDATE img_cache SET last_access = now() - make_interval(days => $2) WHERE hash=$1`, k, 10-i); err != nil {
			t.Fatal(err)
		}
		keys = append(keys, k)
	}
	// key pertama (ok.jpg) diakses paling baru; kuota = 2 file
	if _, err := pool.Exec(ctx, `UPDATE img_cache SET last_access = now() WHERE hash=$1`, key); err != nil {
		t.Fatal(err)
	}
	s.QuotaBytes = 2*n + n/2
	if err := s.Evict(ctx); err != nil {
		t.Fatal(err)
	}
	for i, k := range keys {
		_, err := os.Stat(s.Path(k))
		if i < 2 && err == nil {
			t.Errorf("e%d (tertua) seharusnya dihapus", i+1)
		}
		if i == 2 && err != nil {
			t.Errorf("e3 seharusnya tetap: %v", err)
		}
	}
	if _, err := os.Stat(s.Path(key)); err != nil {
		t.Fatal("entri terbaru tidak boleh dihapus")
	}
	if err := pool.QueryRow(ctx, `SELECT status FROM img_cache WHERE hash=$1`, keys[0]).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "pending" {
		t.Fatalf("status setelah evict %s", status)
	}
}

package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/opini-riset/opini/internal/netsafe"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

// Regresi (review M1 r2, P/K-01): enrich artikel mengganti teks post → post_regions metode 'teks'
// harus di-geoparse ulang dari judul+teks baru (wilayah 'teks' lama yang tak disebut lagi dihapus,
// metode lain dipertahankan). Sebelumnya teks artikel tidak pernah di-geoparse.
func TestEnrichGeoparseRegions(t *testing.T) {
	u := testpg.Start(t)
	ctx := context.Background()
	pool, err := store.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprintf(w, articleHTML, "", "")
	}))
	defer ts.Close()
	hc := netsafe.NewClient(netsafe.Options{AllowLoopbackForTest: true})
	d := &Deps{DB: pool, HTTP: hc, Log: slog.New(slog.DiscardHandler)}

	var pk int64
	if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, url_resolved, title, text, text_norm, collector)
		VALUES ('news', $1, $1, $1, true, 'Banjir lagi', 'Banjir', 'banjir', 'gdelt') RETURNING post_pk`, ts.URL+"/artikel/banjir").Scan(&pk); err != nil {
		t.Fatal(err)
	}
	// wilayah 'teks' basi (tidak disebut artikel) + wilayah metode lain
	if _, err := pool.Exec(ctx, `INSERT INTO post_regions (post_pk, region_code, metode) VALUES ($1, '51', 'teks'), ($1, '51', 'outlet')`, pk); err != nil {
		t.Fatal(err)
	}
	ew := &enrichWorker{d: d}
	job := &river.Job[EnrichArticleArgs]{JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 2}, Args: EnrichArticleArgs{PostPK: pk}}
	if err := ew.Work(ctx, job); err != nil {
		t.Fatal(err)
	}
	var origin string
	if err := pool.QueryRow(ctx, `SELECT text_origin FROM posts WHERE post_pk=$1`, pk).Scan(&origin); err != nil || origin != "article" {
		t.Fatalf("teks tidak diperkaya: %q (%v)", origin, err)
	}
	rows, err := pool.Query(ctx, `SELECT region_code || ':' || metode FROM post_regions WHERE post_pk=$1 ORDER BY 1`, pk)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	// artikel menyebut "Jakarta Timur" (31.75) dan "DKI Jakarta" (31)
	for _, want := range []string{"31.75:teks", "31:teks", "51:outlet"} {
		if !slices.Contains(got, want) {
			t.Fatalf("post_regions %v tidak memuat %s", got, want)
		}
	}
	if slices.Contains(got, "51:teks") {
		t.Fatalf("wilayah 'teks' basi tidak dihapus: %v", got)
	}
}

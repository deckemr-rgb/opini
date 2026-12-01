package fourcat

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

// TestImportDB: impor Zeeschuimer + 4CAT ke Postgres uji (container opini-test-pg-*): sesi & run per platform,
// idempoten saat diulang, handle tidak tersimpan polos di URL post.
func TestImportDB(t *testing.T) {
	dbURL := testpg.Start(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	pool, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	kb := make([]byte, 32)
	_, _ = rand.Read(kb)
	keys, err := pseudo.NewKeys(base64.StdEncoding.EncodeToString(kb))
	if err != nil {
		t.Fatal(err)
	}
	root := repoRoot(t)
	open := func(name string) *os.File {
		f, err := os.Open(filepath.Join(root, "testdata", filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}

	var teed int
	res, err := Import(ctx, pool, keys, open("zeeschuimer/x.ndjson"), ImportOptions{Options: Options{Format: Zeeschuimer},
		Label: "x.ndjson", Batch: 3, Tee: func(Item) error { teed++; return nil }})
	if err != nil {
		t.Fatal(err)
	}
	if res.Ingested != 4 || res.New != 4 || teed != 4 || len(res.Runs) != 1 || res.SessionID == "" {
		t.Fatalf("impor pertama: %+v teed=%d", res, teed)
	}
	var status, query string
	var channels []string
	if err := pool.QueryRow(ctx, `SELECT status, query, channels FROM search_sessions WHERE id = $1::uuid`, res.SessionID).
		Scan(&status, &query, &channels); err != nil {
		t.Fatal(err)
	}
	if status != "selesai" || query != "impor zeeschuimer: x.ndjson" || strings.Join(channels, ",") != "x" {
		t.Errorf("sesi: %s %q %v", status, query, channels)
	}
	var found int
	var collector, rstatus string
	if err := pool.QueryRow(ctx, `SELECT items_found, collector, status FROM collection_runs WHERE id = $1`, res.Runs["x"]).
		Scan(&found, &collector, &rstatus); err != nil {
		t.Fatal(err)
	}
	if found != 4 || collector != "zeeschuimer" || rstatus != "selesai" {
		t.Errorf("run: found=%d collector=%s status=%s", found, collector, rstatus)
	}

	// 4CAT berisi post X & TikTok yang sama (hasil impor Zeeschuimer di 4CAT) → tidak membuat post baru untuk X,
	// masuk ke sesi yang sama dengan query pengguna
	res2, err := Import(ctx, pool, keys, open("4cat/zeeschuimer-import.ndjson"), ImportOptions{Options: Options{Format: FourCAT},
		SessionID: res.SessionID, Query: "banjir"})
	if err != nil {
		t.Fatal(err)
	}
	if res2.Ingested != 8 || res2.New != 6 || len(res2.Runs) != 4 {
		t.Fatalf("impor 4CAT: %+v", res2)
	}
	// ulang → idempoten
	res3, err := Import(ctx, pool, keys, open("4cat/zeeschuimer-import.ndjson"), ImportOptions{Options: Options{Format: FourCAT},
		SessionID: res.SessionID, Query: "banjir"})
	if err != nil || res3.New != 0 || res3.Ingested != 8 {
		t.Fatalf("impor ulang: %+v %v", res3, err)
	}
	var leak int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM posts WHERE source_url LIKE '%akun_%' OR url_public LIKE '%akun_%'
		OR canonical_url LIKE '%akun_%'`).Scan(&leak); err != nil {
		t.Fatal(err)
	}
	if leak != 0 {
		t.Errorf("%d post menyimpan handle di URL", leak)
	}
	// url_public harus tautan yang bisa dibuka: IG native_id = pk angka tidak boleh jadi /p/<pk>/,
	// komentar TikTok memakai /@_/video/<aweme_id> (bukan /video/<id> tanpa segmen @).
	var badPub int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM posts WHERE
		(platform = 'instagram' AND url_public ~ '/p/[0-9]+/?$')
		OR (platform = 'tiktok' AND url_public NOT LIKE 'https://www.tiktok.com/@\_/%')`).Scan(&badPub); err != nil {
		t.Fatal(err)
	}
	if badPub != 0 {
		t.Errorf("%d post dengan url_public rusak (IG /p/<pk> atau TikTok tanpa @_)", badPub)
	}
	var comment string
	if err := pool.QueryRow(ctx, `SELECT text_origin FROM posts WHERE platform = 'tiktok' AND native_id = 'c7440000000000009001'`).
		Scan(&comment); err != nil || comment != "comment" {
		t.Errorf("komentar TikTok: %q %v", comment, err)
	}
	var mt string
	if err := pool.QueryRow(ctx, `SELECT ri.match_type FROM run_items ri JOIN posts p USING (post_pk)
		WHERE ri.run_id = $1 AND p.native_id = 'c7440000000000009001'`, res2.Runs["tiktok"]).Scan(&mt); err != nil || mt != "reply_context" {
		t.Errorf("match_type komentar: %q %v", mt, err)
	}

	// survei tak ada → galat
	if _, err := Import(ctx, pool, keys, strings.NewReader(""), ImportOptions{SurveyID: 999999}); err == nil {
		t.Error("survei tak ada harus galat")
	}
}

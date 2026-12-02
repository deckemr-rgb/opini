package bench

import (
	"context"
	"encoding/base64"
	"log/slog"
	"os"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/search"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

// TestRunPGKecil menjalankan seluruh alur bench pg (massal + ingest + ulang + ukuran + FTS) pada N kecil
// di container opini-test-pg-* dan memeriksa kebenaran baris yang dimuat.
func TestRunPGKecil(t *testing.T) {
	if testing.Short() {
		t.Skip("butuh Docker")
	}
	url := testpg.Start(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	pool, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	keys, err := pseudo.NewKeys(base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")))
	if err != nil {
		t.Fatal(err)
	}
	rowsSQL, countSQL, page := search.ExplorerSQL()
	p := PGParams{N: 1300, UpsertN: 300, ReupsertN: 50, CopyBatch: 400, Workers: 2, Gen: GenParams{Seed: 42},
		FTSRuns: 2, RowsSQL: rowsSQL, CountSQL: countSQL, ExecMode: search.ExplorerExecMode, PageSize: page}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	res, err := RunPG(ctx, pool, keys, p, log)
	if err != nil {
		t.Fatal(err)
	}
	if res.Bulk == nil || res.Bulk.Posts != 1000 || res.Upsert == nil || res.Upsert.Posts != 300 || res.Reupsert == nil || res.Reupsert.Posts != 50 {
		t.Fatalf("fase salah: bulk=%+v upsert=%+v reupsert=%+v", res.Bulk, res.Upsert, res.Reupsert)
	}
	rows := map[string]int64{}
	for _, tb := range res.Tables {
		rows[tb.Name] = tb.Rows
	}
	if rows["posts"] != 1300 || rows["post_versions"] != 1300 {
		t.Fatalf("baris posts/post_versions salah: %v", rows)
	}
	// run_items: 1300 dari muatan + 50 dari run ulang-upsert (run baru)
	if rows["run_items"] != 1350 {
		t.Fatalf("run_items = %d, harap 1350", rows["run_items"])
	}
	if rows["post_regions"] == 0 || rows["authors_private"] == 0 || rows["survey_authors"] == 0 || rows["post_links"] == 0 {
		t.Fatalf("tabel turunan kosong: %v", rows)
	}
	if len(res.Indexes) == 0 || res.DBBytes <= 0 {
		t.Fatal("ukuran indeks/DB kosong")
	}
	// baris massal identik dengan jalur ingest: post yang dimuat lewat ingest.Upsert (indeks 1200, di luar
	// rentang ulang-upsert) dibandingkan dengan baris yang disiapkan prepBatch untuk indeks yang sama.
	for _, i := range []int{1200, 1201, 1202, 1203, 1204, 1205} {
		b, err := prepBatch(p, 0, i, i+1, 0)
		if err != nil {
			t.Fatal(err)
		}
		want := b.postRows[0]
		var src, pub, outlet, title, norm, imgHash, metrics, origin, prec *string
		var canon *string
		var ch []byte
		var mh []int64
		var created time.Time
		if err := pool.QueryRow(ctx, `SELECT source_url, url_public, canonical_url, outlet, title, text_norm, content_hash, minhash,
			image_hash, metrics::text, text_origin, created_at_precision, created_at FROM posts WHERE platform=$1 AND native_id=$2`,
			want[1], want[2]).Scan(&src, &pub, &canon, &outlet, &title, &norm, &ch, &mh, &imgHash, &metrics, &origin, &prec, &created); err != nil {
			t.Fatalf("post %d: %v", i, err)
		}
		str := func(v any) string {
			if v == nil {
				return "<nil>"
			}
			return v.(string)
		}
		deref := func(v *string) string {
			if v == nil {
				return "<nil>"
			}
			return *v
		}
		pairs := [][2]string{{str(want[3]), deref(src)}, {str(want[4]), deref(pub)}, {str(want[5]), deref(canon)},
			{str(want[8]), deref(outlet)}, {str(want[9]), deref(title)}, {str(want[11]), deref(norm)},
			{str(want[12]), deref(origin)}, {str(want[15]), deref(prec)}, {str(want[20]), deref(imgHash)}}
		for k, pr := range pairs {
			if pr[0] != pr[1] {
				t.Errorf("post %d kolom #%d: massal %q, ingest %q", i, k, pr[0], pr[1])
			}
		}
		if !reflect.DeepEqual(want[18], mh) && !(want[18] == nil && mh == nil) {
			t.Errorf("post %d minhash beda", i)
		}
		if !created.Equal(want[14].(time.Time)) {
			t.Errorf("post %d created_at %v vs %v", i, want[14], created)
		}
		var regs []string
		if err := pool.QueryRow(ctx, `SELECT COALESCE(array_agg(pr.region_code ORDER BY pr.region_code), '{}') FROM post_regions pr
			JOIN posts p ON p.post_pk = pr.post_pk WHERE p.platform=$1 AND p.native_id=$2`, want[1], want[2]).Scan(&regs); err != nil {
			t.Fatal(err)
		}
		var wantRegs []string
		for _, r := range b.regions {
			wantRegs = append(wantRegs, r[1].(string))
		}
		sort.Strings(wantRegs)
		if len(regs) != len(wantRegs) || (len(regs) > 0 && !reflect.DeepEqual(regs, wantRegs)) {
			t.Errorf("post %d wilayah massal %v vs ingest %v", i, wantRegs, regs)
		}
	}
	if res.FTS.Queries != 50 || res.FTS.WarmTotal.N != 50 || res.FTS.ColdTotal.N != 50 {
		t.Fatalf("FTS: %+v", res.FTS)
	}
	var hit int64
	for _, q := range res.FTS.PerQuery {
		if q.Q == "banjir" {
			hit = q.Hits
		}
	}
	if hit == 0 {
		t.Fatal("kueri 'banjir' tidak menemukan apa pun")
	}
	// --skip-load pada DB yang sama
	p.SkipLoad = true
	res2, err := RunPG(ctx, pool, keys, p, log)
	if err != nil {
		t.Fatal(err)
	}
	if res2.Bulk != nil || res2.FTS.Queries != 50 {
		t.Fatalf("skip-load salah: %+v", res2.Bulk)
	}
	// muat ke DB yang sudah berisi harus ditolak
	p.SkipLoad = false
	if _, err := RunPG(ctx, pool, keys, p, log); err == nil {
		t.Fatal("muat ke DB berisi seharusnya ditolak")
	}
}

// TestRunPGTambah: --tambah menambahkan post sintetis (jalur ingest) ke DB uji yang sudah berisi.
func TestRunPGTambah(t *testing.T) {
	rowsSQL, countSQL, page := search.ExplorerSQL()
	base := PGParams{N: 100, UpsertN: 100, Gen: GenParams{Seed: 1}, FTSRuns: 1, RowsSQL: rowsSQL, CountSQL: countSQL,
		ExecMode: search.ExplorerExecMode, PageSize: page}
	bad := base
	bad.UpsertN, bad.AddToExisting = 50, true
	if err := bad.Validate(); err == nil {
		t.Fatal("--tambah dengan muat massal COPY harus ditolak")
	}
	if testing.Short() {
		t.Skip("butuh Docker")
	}
	url := testpg.Start(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	pool, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	keys, err := pseudo.NewKeys(base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	if _, err := RunPG(ctx, pool, keys, base, log); err != nil {
		t.Fatal(err)
	}
	again := base
	again.N, again.UpsertN, again.Gen.Seed = 50, 50, 2
	if _, err := RunPG(ctx, pool, keys, again, log); err == nil {
		t.Fatal("DB berisi tanpa --tambah harus ditolak")
	}
	again.AddToExisting = true
	if _, err := RunPG(ctx, pool, keys, again, log); err != nil {
		t.Fatal(err)
	}
	var n, sess int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM posts), (SELECT count(*) FROM search_sessions)`).Scan(&n, &sess); err != nil {
		t.Fatal(err)
	}
	if n != 150 || sess < 2 {
		t.Fatalf("posts %d sesi %d, harap 150 post dari ≥2 sesi", n, sess)
	}
}

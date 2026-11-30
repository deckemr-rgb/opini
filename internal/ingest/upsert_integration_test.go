package ingest

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/testpg"
)

const secretHandle = "RahasiaHandle_77"

func newKeys(t *testing.T) *pseudo.Keys {
	t.Helper()
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	k, err := pseudo.NewKeys(base64.StdEncoding.EncodeToString(b))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func sampleItem() collect.RawItem {
	return collect.RawItem{
		Platform: collect.X,
		NativeID: "1830000000000000001",
		URL:      "https://x.com/" + secretHandle + "/status/1830000000000000001?s=20",
		Author: collect.Author{Handle: secretHandle, Name: "Nama Asli Rahasia", Followers: 1500,
			Created: "2019-01-02", AvatarURL: "https://pbs.twimg.com/" + secretHandle + ".jpg", Location: "Bandung"},
		Text:      "Harga beras naik lagi gak kuat bgt, cek https://news.detik.com/berita/d-1?utm_source=x dan https://youtu.be/dQw4w9WgXcQ",
		CreatedAt: time.Date(2026, 11, 30, 8, 12, 0, 0, time.UTC),
		Metrics:   map[string]int64{"like": 12, "view": 900},
		ImageURL:  "https://pbs.twimg.com/media/abc.jpg",
		Collector: "twscrape",
	}
}

func TestUpsertIntegration(t *testing.T) {
	dbURL := testpg.Start(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	keys := newKeys(t)

	var surveyID, runID int64
	if err := conn.QueryRow(ctx, `INSERT INTO surveys (title) VALUES ('uji') RETURNING id`).Scan(&surveyID); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, `INSERT INTO collection_runs (survey_id, query_text, platform, collector)
		VALUES ($1, 'harga beras', 'x', 'twscrape') RETURNING id`, surveyID).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	scopeA, scopeB := "survey:1", "session:2b1f"
	terms := []string{"harga beras"}

	upsert := func(scope string, it collect.RawItem, run int64) Result {
		t.Helper()
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		r, err := Upsert(ctx, tx, keys, scope, it, run, 1, "harga beras", terms)
		if err != nil {
			t.Fatalf("Upsert: %v", err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		return r
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := conn.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}

	it := sampleItem()
	r1 := upsert(scopeA, it, runID)
	r2 := upsert(scopeA, it, runID)
	if !r1.IsNew || r2.IsNew || r1.PostPK != r2.PostPK {
		t.Fatalf("idempotensi: %+v %+v", r1, r2)
	}
	if n := count(`SELECT count(*) FROM posts`); n != 1 {
		t.Fatalf("posts = %d", n)
	}
	if n := count(`SELECT count(*) FROM post_versions WHERE post_pk=$1`, r1.PostPK); n != 1 {
		t.Fatalf("post_versions = %d", n)
	}
	if n := count(`SELECT count(*) FROM post_metrics WHERE post_pk=$1`, r1.PostPK); n != 1 {
		t.Fatalf("post_metrics = %d (metrik sama tidak boleh dobel)", n)
	}
	if n := count(`SELECT count(*) FROM post_links WHERE post_pk=$1`, r1.PostPK); n != 2 {
		t.Fatalf("post_links = %d", n)
	}
	if n := count(`SELECT count(*) FROM post_links WHERE post_pk=$1 AND kind='youtube' AND video_id='dQw4w9WgXcQ'`, r1.PostPK); n != 1 {
		t.Fatal("link youtube tidak tersimpan")
	}
	if n := count(`SELECT count(*) FROM run_items WHERE run_id=$1 AND match_type='keyword_match' AND matched_variant='harga beras' AND rank=1`, runID); n != 1 {
		t.Fatalf("run_items = %d", n)
	}
	if n := count(`SELECT count(*) FROM authors_private`); n != 1 {
		t.Fatalf("authors_private = %d", n)
	}

	var urlPublic, sourceURL, textNorm, imageHash, precision string
	if err := conn.QueryRow(ctx, `SELECT url_public, source_url, text_norm, image_hash, created_at_precision FROM posts WHERE post_pk=$1`, r1.PostPK).
		Scan(&urlPublic, &sourceURL, &textNorm, &imageHash, &precision); err != nil {
		t.Fatal(err)
	}
	if urlPublic != "https://x.com/i/status/1830000000000000001" || precision != "exact" || len(imageHash) != 64 {
		t.Errorf("kolom post: %q %q %q", urlPublic, precision, imageHash)
	}
	if !strings.Contains(textNorm, "tidak kuat banget") || strings.Contains(textNorm, "http") {
		t.Errorf("text_norm = %q", textNorm)
	}

	// Teks berubah → versi kedua; metrik berubah → baris metrik kedua.
	it2 := it
	it2.Text = "Harga beras naik lagi (diedit)"
	it2.Metrics = map[string]int64{"like": 20, "view": 1500}
	upsert(scopeA, it2, runID)
	if n := count(`SELECT count(*) FROM post_versions WHERE post_pk=$1`, r1.PostPK); n != 2 {
		t.Fatalf("post_versions setelah edit = %d", n)
	}
	if n := count(`SELECT count(*) FROM post_metrics WHERE post_pk=$1`, r1.PostPK); n != 2 {
		t.Fatalf("post_metrics setelah berubah = %d", n)
	}
	if n := count(`SELECT count(*) FROM posts WHERE post_pk=$1 AND metrics->>'like' = '20' AND text LIKE '%diedit%'`, r1.PostPK); n != 1 {
		t.Fatal("posts tidak diperbarui")
	}

	// Dua scope → author_hash berbeda untuk penulis yang sama.
	upsert(scopeB, it, 0)
	var hA, hB []byte
	if err := conn.QueryRow(ctx, `SELECT author_hash FROM survey_authors WHERE scope_id=$1`, scopeA).Scan(&hA); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, `SELECT author_hash FROM survey_authors WHERE scope_id=$1`, scopeB).Scan(&hB); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(hA, hB) || len(hA) != 32 {
		t.Fatal("author_hash harus berbeda antar scope")
	}
	skA, err := keys.ScopeKey(ctx, conn, scopeA)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pseudo.AuthorHash(skA, "x", strings.ToUpper(secretHandle)), hA) {
		t.Fatal("author_hash tidak bisa direproduksi dari kunci scope")
	}

	// Weak match: tidak mengandung term.
	weak := sampleItem()
	weak.NativeID = "1830000000000000099"
	weak.URL = "https://x.com/i/status/1830000000000000099"
	weak.Text = "Timnas menang lagi malam ini"
	weak.Metrics = nil
	weak.CreatedAt = time.Time{}
	rw := upsert(scopeA, weak, runID)
	var mt, prec string
	if err := conn.QueryRow(ctx, `SELECT ri.match_type, p.created_at_precision FROM run_items ri JOIN posts p USING (post_pk)
		WHERE ri.run_id=$1 AND ri.post_pk=$2`, runID, rw.PostPK).Scan(&mt, &prec); err != nil {
		t.Fatal(err)
	}
	if mt != "weak_match" || prec != "unknown" {
		t.Errorf("weak: match_type=%q precision=%q", mt, prec)
	}
	if n := count(`SELECT count(*) FROM authors_private`); n != 1 {
		t.Fatalf("penulis sama harus 1 baris authors_private, dapat %d", n)
	}

	// Handle tidak boleh muncul sebagai plaintext di kolom teks mana pun di posts/authors_private.
	for _, tbl := range []string{"posts", "authors_private", "post_versions", "run_items", "survey_authors", "scope_keys"} {
		n := count(`SELECT count(*) FROM `+tbl+` t WHERE position(lower($1) in lower(t::text)) > 0`, secretHandle)
		if n != 0 {
			t.Errorf("handle plaintext ditemukan di %s (%d baris)", tbl, n)
		}
		if n := count(`SELECT count(*) FROM ` + tbl + ` t WHERE position(lower('Nama Asli Rahasia') in lower(t::text)) > 0`); n != 0 {
			t.Errorf("nama asli plaintext ditemukan di %s", tbl)
		}
	}
	// Enkripsi bisa dibuka kembali (admin).
	var enc []byte
	if err := conn.QueryRow(ctx, `SELECT handle_enc FROM authors_private LIMIT 1`).Scan(&enc); err != nil {
		t.Fatal(err)
	}
	if plain, err := keys.Open(enc); err != nil || string(plain) != secretHandle {
		t.Fatalf("handle_enc = %q, %v", plain, err)
	}

	// Validasi item.
	tx, _ := conn.Begin(ctx)
	bad := sampleItem()
	bad.Platform = "myspace"
	if _, err := Upsert(ctx, tx, keys, scopeA, bad, runID, 0, "", nil); !errors.Is(err, ErrInvalidItem) {
		t.Errorf("platform tak dikenal harus ErrInvalidItem: %v", err)
	}
	bad = sampleItem()
	bad.URL = ""
	if _, err := Upsert(ctx, tx, keys, scopeA, bad, runID, 0, "", nil); !errors.Is(err, ErrInvalidItem) {
		t.Errorf("url kosong harus ErrInvalidItem: %v", err)
	}
	_ = tx.Rollback(ctx)

	// DestroyScope: survey_authors scope A hilang, scope B tetap, ScopeKey A berikutnya gagal.
	if err := pseudo.DestroyScope(ctx, conn, scopeA); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM survey_authors WHERE scope_id=$1`, scopeA); n != 0 {
		t.Fatalf("survey_authors scope A tersisa %d", n)
	}
	if n := count(`SELECT count(*) FROM survey_authors WHERE scope_id=$1`, scopeB); n != 1 {
		t.Fatal("scope B tidak boleh terhapus")
	}
	if n := count(`SELECT count(*) FROM scope_keys WHERE scope_id=$1 AND key_enc IS NULL AND destroyed_at IS NOT NULL`, scopeA); n != 1 {
		t.Fatal("scope_keys A belum dimusnahkan")
	}
	if _, err := keys.ScopeKey(ctx, conn, scopeA); !errors.Is(err, pseudo.ErrScopeDestroyed) {
		t.Fatalf("ScopeKey setelah destroy harus ErrScopeDestroyed: %v", err)
	}
	tx, _ = conn.Begin(ctx)
	if _, err := Upsert(ctx, tx, keys, scopeA, sampleItem(), runID, 0, "", nil); !errors.Is(err, pseudo.ErrScopeDestroyed) {
		t.Errorf("Upsert ke scope dimusnahkan harus gagal: %v", err)
	}
	_ = tx.Rollback(ctx)
}

func TestUpsertNewsAndJSONLIntegration(t *testing.T) {
	dbURL := testpg.Start(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	keys := newKeys(t)

	// Item berita tanpa penulis.
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	news := collect.RawItem{Platform: collect.News, NativeID: "detik-1", URL: "https://News.Detik.com/berita/d-1/harga-beras?utm_medium=x#top",
		Title: "Harga Beras Naik", Text: "Isi artikel tentang harga beras.", TextOrigin: "article"}
	r, err := Upsert(ctx, tx, keys, "", news, 0, 0, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var pub, outlet, origin string
	if err := conn.QueryRow(ctx, `SELECT url_public, outlet, text_origin FROM posts WHERE post_pk=$1`, r.PostPK).Scan(&pub, &outlet, &origin); err != nil {
		t.Fatal(err)
	}
	if pub != "https://news.detik.com/berita/d-1/harga-beras" || outlet != "detik.com" || origin != "article" {
		t.Errorf("berita: %q %q %q", pub, outlet, origin)
	}

	// Alur JSONL → Upsert dengan fixture.
	f := strings.NewReader(`{"type":"item","platform":"tiktok","native_id":"7300000000000000001","url":"https://www.tiktok.com/@` + secretHandle + `/video/7300000000000000001","author":{"handle":"` + secretHandle + `"},"text":"beras 😭 ꦲꦏ꧀ꦱꦫ","created_at":"2026-11-30T08:12:00Z"}
{"type":"done","count":1,"truncated":false}
`)
	tx, _ = conn.Begin(ctx)
	st, err := collect.ReadJSONL(f, collect.Handlers{OnItem: func(it collect.RawItem) error {
		_, err := Upsert(ctx, tx, keys, "session:x", it, 0, 0, "", nil)
		return err
	}})
	if err != nil || st.Items != 1 {
		t.Fatalf("jsonl: %v %+v", err, st)
	}
	_ = tx.Commit(ctx)
	var tpub, tsrc, ttext string
	if err := conn.QueryRow(ctx, `SELECT url_public, source_url, text FROM posts WHERE platform='tiktok'`).Scan(&tpub, &tsrc, &ttext); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(tpub+tsrc), strings.ToLower(secretHandle)) || ttext != "beras 😭 ꦲꦏ꧀ꦱꦫ" {
		t.Errorf("tiktok: %q %q %q", tpub, tsrc, ttext)
	}
}

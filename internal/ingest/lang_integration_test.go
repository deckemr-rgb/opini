package ingest

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/testpg"
)

// M3: prefilter bahasa lingua di ingest + aturan deteksi ulang saat upsert.
func TestUpsertBahasa(t *testing.T) {
	dbURL := testpg.Start(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	keys := newKeys(t)

	upsert := func(it collect.RawItem) int64 {
		t.Helper()
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		r, err := Upsert(ctx, tx, keys, "", it, 0, 0, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		return r.PostPK
	}
	type row struct {
		lang, method *string
		conf         *float32
		pending      bool
	}
	get := func(pk int64) row {
		t.Helper()
		var r row
		if err := conn.QueryRow(ctx, `SELECT lang, lang_method, lang_conf, lang_pending FROM posts WHERE post_pk = $1`, pk).
			Scan(&r.lang, &r.method, &r.conf, &r.pending); err != nil {
			t.Fatal(err)
		}
		return r
	}
	s := func(p *string) string {
		if p == nil {
			return "<nil>"
		}
		return *p
	}
	item := func(id, text, lng string) collect.RawItem {
		return collect.RawItem{Platform: collect.X, NativeID: id, URL: "https://x.com/i/status/" + id, Text: text, Lang: lng, Collector: "t"}
	}

	pID := upsert(item("1", "Harga beras naik lagi gak kuat banget, pemerintah harus segera turun tangan mengatasi ini.", "en"))
	if r := get(pID); s(r.lang) != "id" || s(r.method) != "lingua" || r.pending || r.conf == nil || *r.conf < 0.8 {
		t.Fatalf("id: lang=%s method=%s conf=%v pending=%v (metadata sumber 'en' tidak menang atas teks)", s(r.lang), s(r.method), r.conf, r.pending)
	}
	pJV := upsert(item("2", "Aku ora ngerti kenapa reregan beras saiki mundhak terus, wong cilik tambah susah.", ""))
	if r := get(pJV); !r.pending || s(r.method) != "lingua" {
		t.Fatalf("jawa mestinya ragu: %+v", r)
	}
	pVid := upsert(item("3", "", "en"))
	if r := get(pVid); s(r.lang) != "en" || s(r.method) != "sumber" || r.pending {
		t.Fatalf("tanpa teks: lang=%s method=%s", s(r.lang), s(r.method))
	}

	// GlotLID sudah memutuskan → upsert ulang teks SAMA tidak menimpa
	if _, err := conn.Exec(ctx, `UPDATE posts SET lang = 'jv', lang_conf = 0.97, lang_method = 'glotlid', lang_pending = false WHERE post_pk = $1`, pJV); err != nil {
		t.Fatal(err)
	}
	upsert(item("2", "Aku ora ngerti kenapa reregan beras saiki mundhak terus, wong cilik tambah susah.", ""))
	if r := get(pJV); s(r.lang) != "jv" || s(r.method) != "glotlid" || r.pending {
		t.Fatalf("hasil glotlid tertimpa: lang=%s method=%s", s(r.lang), s(r.method))
	}
	// teks berganti → dideteksi ulang
	upsert(item("2", "The government finally lowered fuel prices after weeks of student protests in many cities.", ""))
	if r := get(pJV); s(r.lang) != "en" || s(r.method) != "lingua" {
		t.Fatalf("teks baru mestinya dideteksi ulang: lang=%s method=%s", s(r.lang), s(r.method))
	}
	// metadata sumber diganti deteksi teks bila teks datang belakangan
	upsert(item("3", "Video ini membahas kenaikan harga beras di pasar tradisional dan dampaknya bagi warga.", "en"))
	if r := get(pVid); s(r.lang) != "id" || s(r.method) != "lingua" {
		t.Fatalf("sumber → lingua: lang=%s method=%s", s(r.lang), s(r.method))
	}
	// upsert tanpa teks tidak menghapus bahasa yang ada
	upsert(item("1", "", ""))
	if r := get(pID); s(r.lang) != "id" || s(r.method) != "lingua" {
		t.Fatalf("upsert kosong menghapus bahasa: lang=%s", s(r.lang))
	}

	// embedding: teks sama/kosong → embedding tetap; teks berganti → embedding basi dihapus (dibuat ulang job embed)
	nEmb := func(pk int64) int {
		t.Helper()
		var n int
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM embeddings WHERE post_pk = $1`, pk).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if _, err := conn.Exec(ctx, `INSERT INTO embeddings (post_pk, model_id, vec)
		SELECT $1, 'e5', array_fill(0.1::real, ARRAY[384])::vector::halfvec(384)`, pID); err != nil {
		t.Fatal(err)
	}
	upsert(item("1", "Harga beras naik lagi gak kuat banget, pemerintah harus segera turun tangan mengatasi ini.", ""))
	upsert(item("1", "", ""))
	if n := nEmb(pID); n != 1 {
		t.Fatalf("teks sama/kosong menghapus embedding: %d", n)
	}
	upsert(item("1", "Harga beras sudah turun, terima kasih pemerintah atas operasi pasarnya di banyak kota.", ""))
	if n := nEmb(pID); n != 0 {
		t.Fatalf("embedding teks lama tidak dihapus: %d", n)
	}
}

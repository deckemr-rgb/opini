package lang_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/lang"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

// predictor palsu: "ora" → jav, "kerajaan" → zsm, "the" → eng, lainnya ind. failOn = galat per baris.
type fakePred struct {
	calls  int
	seen   []int64
	failOn int64
	onCall func(items []lang.GlotItem)
}

func (f *fakePred) Predict(_ context.Context, items []lang.GlotItem) ([]lang.GlotResult, error) {
	f.calls++
	if f.onCall != nil {
		f.onCall(items)
	}
	out := make([]lang.GlotResult, len(items))
	for i, it := range items {
		f.seen = append(f.seen, it.ID)
		lbl := "ind_Latn"
		switch t := strings.ToLower(it.Text); {
		case strings.Contains(t, "ora"):
			lbl = "jav_Latn"
		case strings.Contains(t, "kerajaan"):
			lbl = "zsm_Latn"
		case strings.Contains(t, "the "):
			lbl = "eng_Latn"
		}
		out[i] = lang.GlotResult{ID: it.ID, Labels: []lang.GlotLabel{{Label: lbl, Score: 0.95}}}
		if it.ID == f.failOn {
			out[i] = lang.GlotResult{ID: it.ID, Err: "rusak"}
		}
	}
	return out, nil
}

type postRow struct {
	lang, method *string
	conf         *float32
	pending      bool
}

func getPost(t *testing.T, pool *pgxpool.Pool, pk int64) postRow {
	t.Helper()
	var r postRow
	if err := pool.QueryRow(context.Background(), `SELECT lang, lang_method, lang_conf, lang_pending FROM posts WHERE post_pk = $1`, pk).
		Scan(&r.lang, &r.method, &r.conf, &r.pending); err != nil {
		t.Fatal(err)
	}
	return r
}

func str(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func TestBatchBahasaDB(t *testing.T) {
	u := testpg.Start(t)
	ctx := context.Background()
	pool, err := store.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	n := 0
	insert := func(text, lng, method string, pending bool) int64 {
		t.Helper()
		n++
		h := sha256.Sum256([]byte(text))
		var pk int64
		var l, m any
		if lng != "" {
			l = lng
		}
		if method != "" {
			m = method
		}
		if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, text, text_norm, content_hash,
			lang, lang_method, lang_pending, collector) VALUES ('x', $1, 'https://x.com/i/status/'||$1, 'https://x.com/i/status/'||$1,
			$2, $2, $3, $4, $5, $6, 't') RETURNING post_pk`, strings.Repeat("9", n), text, h[:], l, m, pending).Scan(&pk); err != nil {
			t.Fatal(err)
		}
		return pk
	}

	// migrasi: kolom & CHECK
	dummy := insert("dummy", "", "", false)
	if _, err := pool.Exec(ctx, `UPDATE posts SET lang_method = 'tebakan' WHERE post_pk = $1`, dummy); err == nil {
		t.Fatal("CHECK lang_method mestinya menolak nilai asing")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM posts WHERE post_pk = $1`, dummy); err != nil {
		t.Fatal(err)
	}

	t.Run("glotlid", func(t *testing.T) {
		pJawa := insert("aku ora ngerti reregan saiki", "id", "lingua", true)
		pMelayu := insert("kerajaan umum harga minyak", "ms", "lingua", true)
		pID := insert("harga cabai naik lagi", "id", "lingua", true)
		pFinal := insert("the price of rice", "en", "lingua", false)
		pRusak := insert("baris rusak", "id", "lingua", true)
		pGanti := insert("teks lama", "id", "lingua", true)
		var routes []lang.RouteChange
		pred := &fakePred{failOn: pRusak, onCall: func(items []lang.GlotItem) {
			if !slices.ContainsFunc(items, func(it lang.GlotItem) bool { return it.ID == pGanti }) {
				return
			}
			// teks berubah setelah dibaca: penjaga content_hash melewati post ini
			if _, err := pool.Exec(ctx, `UPDATE posts SET text = 'teks baru', content_hash = 'x' WHERE post_pk = $1`, pGanti); err != nil {
				t.Error(err)
			}
		}}
		st, err := lang.RunGlotLID(ctx, pool, pred, lang.BatchOptions{Batch: 2, Log: slog.New(slog.DiscardHandler),
			OnRoute: func(_ context.Context, c lang.RouteChange) error { routes = append(routes, c); return nil }})
		if err != nil {
			t.Fatal(err)
		}
		if pred.calls != 3 || slices.Contains(pred.seen, pFinal) {
			t.Fatalf("batch: %d panggilan, dilihat %v (post final tidak boleh dikirim)", pred.calls, pred.seen)
		}
		if st.Read != 5 || st.Updated != 3 || st.Skipped != 1 || st.ByLang["jv"] != 1 || st.ByLang["ms"] != 1 || st.ByLang["id"] != 1 {
			t.Fatalf("statistik %+v", st)
		}
		for pk, want := range map[int64]string{pJawa: "jv", pMelayu: "ms", pID: "id"} {
			r := getPost(t, pool, pk)
			if str(r.lang) != want || str(r.method) != "glotlid" || r.pending || r.conf == nil || *r.conf < 0.9 {
				t.Errorf("post %d: %s %s %v pending=%v, ingin %s", pk, str(r.lang), str(r.method), r.conf, r.pending, want)
			}
		}
		for _, pk := range []int64{pRusak, pGanti} {
			if r := getPost(t, pool, pk); !r.pending || str(r.method) != "lingua" {
				t.Errorf("post %d mestinya tetap ragu: %+v", pk, r)
			}
		}
		var notID, toID []int64
		for _, c := range routes {
			notID = append(notID, c.NotIndonesian...)
			toID = append(toID, c.ToIndonesian...)
		}
		slices.Sort(notID)
		if !slices.Equal(notID, []int64{pJawa, pMelayu}) || len(toID) != 0 {
			t.Fatalf("jalur: non-id %v, jadi-id %v", notID, toID)
		}
		// idempoten: jalankan ulang → hanya sisa ragu yang dikirim lagi
		pred2 := &fakePred{}
		st, err = lang.RunGlotLID(ctx, pool, pred2, lang.BatchOptions{Log: slog.New(slog.DiscardHandler)})
		if err != nil || st.Read != 2 || st.Updated != 2 {
			t.Fatalf("ulang: %+v %v", st, err)
		}
	})

	t.Run("ms ragu jadi id", func(t *testing.T) {
		p := insert("warga mengeluh harga minyak", "ms", "lingua", true)
		var got lang.RouteChange
		_, err := lang.RunGlotLID(ctx, pool, &fakePred{}, lang.BatchOptions{Log: slog.New(slog.DiscardHandler),
			OnRoute: func(_ context.Context, c lang.RouteChange) error { got = c; return nil }})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.ToIndonesian, []int64{p}) || len(got.NotIndonesian) != 0 {
			t.Fatalf("ms → id mestinya ToIndonesian: %+v", got)
		}
	})

	t.Run("galat OnRoute menghentikan batch", func(t *testing.T) {
		insert("aku ora iso turu", "id", "lingua", true)
		_, err := lang.RunGlotLID(ctx, pool, &fakePred{}, lang.BatchOptions{Log: slog.New(slog.DiscardHandler),
			OnRoute: func(context.Context, lang.RouteChange) error { return errors.New("db mati") }})
		if err == nil || !strings.Contains(err.Error(), "db mati") {
			t.Fatalf("galat OnRoute: %v", err)
		}
	})

	t.Run("backfill lingua", func(t *testing.T) {
		if _, err := pool.Exec(ctx, `UPDATE posts SET lang_method = 'glotlid', lang_pending = false`); err != nil {
			t.Fatal(err)
		}
		pID := insert("Pemerintah akhirnya menurunkan harga bahan bakar minyak setelah gelombang protes mahasiswa.", "", "", false)
		pEN := insert("The government finally lowered fuel prices after weeks of student protests across cities.", "", "", false)
		pEnSumber := insert("Warga desa gotong royong membersihkan saluran air setelah banjir besar melanda kampung.", "en", "", false)
		pKosong := insert("", "", "", false)
		pJawa := insert("Aku ora ngerti kenapa reregan beras saiki mundhak terus, wong cilik tambah susah.", "", "", false)
		var routes []lang.RouteChange
		st, err := lang.RunBackfill(ctx, pool, lang.BatchOptions{Batch: 2, Log: slog.New(slog.DiscardHandler),
			OnRoute: func(_ context.Context, c lang.RouteChange) error { routes = append(routes, c); return nil }})
		if err != nil {
			t.Fatal(err)
		}
		if st.Read != 5 || st.Updated != 4 || st.Skipped != 1 {
			t.Fatalf("statistik %+v", st)
		}
		if r := getPost(t, pool, pID); str(r.lang) != "id" || str(r.method) != "lingua" || r.pending {
			t.Errorf("id: %+v %s", r, str(r.lang))
		}
		if r := getPost(t, pool, pEN); str(r.lang) != "en" || r.pending {
			t.Errorf("en: %s", str(r.lang))
		}
		if r := getPost(t, pool, pJawa); !r.pending || str(r.method) != "lingua" {
			t.Errorf("jawa mestinya ragu: %+v", r)
		}
		if r := getPost(t, pool, pKosong); r.method != nil || r.lang != nil {
			t.Errorf("tanpa teks tetap NULL: %+v", r)
		}
		var notID, toID []int64
		for _, c := range routes {
			notID = append(notID, c.NotIndonesian...)
			toID = append(toID, c.ToIndonesian...)
		}
		if !slices.Equal(notID, []int64{pEN}) || !slices.Equal(toID, []int64{pEnSumber}) {
			t.Fatalf("jalur backfill: non-id %v jadi-id %v", notID, toID)
		}
		// Limit dihormati
		st, err = lang.RunBackfill(ctx, pool, lang.BatchOptions{Limit: 1, Log: slog.New(slog.DiscardHandler)})
		if err != nil || st.Read > 1 {
			t.Fatalf("limit: %+v %v", st, err)
		}
	})
}

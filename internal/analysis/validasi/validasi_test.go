package validasi

import (
	"context"
	"fmt"
	"math"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/analysis"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

func TestNormSentimenDanMayoritas(t *testing.T) {
	for in, want := range map[string]string{"Positive": "pos", "positif": "pos", "NEGATIF": "neg", "neutral": "neu", "netral": "neu", "x": ""} {
		if got := NormSentimen(in); got != want {
			t.Errorf("NormSentimen(%q) = %q; mau %q", in, got, want)
		}
	}
	if mayoritas([]string{"pos", "neg", "pos"}) != "pos" || mayoritas([]string{"pos", "neg"}) != "" || mayoritas(nil) != "" || mayoritas([]string{"neu"}) != "neu" {
		t.Error("mayoritas salah")
	}
	if (Scope{SurveyID: 7}).scopeID() != "survey:7" || (Scope{SessionID: "abc"}).scopeID() != "session:abc" {
		t.Error("scopeID salah")
	}
}

const sid = "6f1c2c0e-2222-4a2b-9c3d-0123456789ab"

type fx struct {
	pool   *pgxpool.Pool
	posts  []int64
	coders [3]int64
}

// siapkan 120 post (x & news) dari 40 penulis di satu sesi, semuanya berlabel model.
func siapkan(t *testing.T) fx {
	t.Helper()
	url := testpg.Start(t)
	ctx := context.Background()
	pool, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	f := fx{pool: pool}
	for i, u := range []string{"coder-a", "coder-b", "adjudikator"} {
		if err := pool.QueryRow(ctx, `INSERT INTO users (username, role, password_hash) VALUES ($1, 'coder', 'x') RETURNING id`, u).Scan(&f.coders[i]); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(t, pool, `INSERT INTO search_sessions (id, query, channels, mode) VALUES ($1, 'ppn', '{x,news}', 'cepat')`, sid)
	runs := map[string]int64{}
	for _, ch := range []string{"x", "news"} {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO collection_runs (search_session_id, query_text, platform, collector, status)
			VALUES ($1, 'ppn', $2, $2, 'selesai') RETURNING id`, sid, ch).Scan(&id); err != nil {
			t.Fatal(err)
		}
		runs[ch] = id
	}
	authors := make([]int64, 40)
	for i := range authors {
		if err := pool.QueryRow(ctx, `INSERT INTO authors_private (platform, handle_enc, handle_lookup) VALUES ('x', $1, $1) RETURNING author_pk`,
			[]byte(fmt.Sprintf("h%02d", i))).Scan(&authors[i]); err != nil {
			t.Fatal(err)
		}
		mustExec(t, pool, `INSERT INTO survey_authors (scope_id, author_pk, author_hash) VALUES ($1, $2, $3)`,
			"session:"+sid, authors[i], []byte(fmt.Sprintf("hash-%02d", i)))
	}
	preds := []string{"positive", "neutral", "negative"}
	for i := 0; i < 120; i++ {
		ch := "x"
		if i%3 == 0 {
			ch = "news"
		}
		var pk int64
		if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, author_pk, lang)
			VALUES ($1, $2, 'https://contoh.test/s', 'https://contoh.test/p', $3, 'id') RETURNING post_pk`,
			ch, fmt.Sprint(i), authors[i%40]).Scan(&pk); err != nil {
			t.Fatal(err)
		}
		mustExec(t, pool, `INSERT INTO run_items (run_id, post_pk) VALUES ($1, $2)`, runs[ch], pk)
		mustExec(t, pool, `INSERT INTO labels (post_pk, task, label, model_id, model_version) VALUES ($1, 'sentiment', $2, 'm', 'v1')`, pk, preds[i%3])
		f.posts = append(f.posts, pk)
	}
	return f
}

func mustExec(t *testing.T, p *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := p.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func TestHitungIntegrasi(t *testing.T) {
	f := siapkan(t)
	ctx := context.Background()

	// anotasi di luar scope tidak ikut (dan tidak memicu perhitungan penuh scope ini)
	mustExec(t, f.pool, `INSERT INTO posts (platform, native_id, source_url, url_public) VALUES ('x', 'luar', 'a', 'b')`)
	mustExec(t, f.pool, `INSERT INTO annotations (post_pk, task, coder_id, label, guideline_versi)
		SELECT post_pk, 'sentiment', $1, 'pos', 'g1' FROM posts WHERE native_id = 'luar'`, f.coders[0])

	// 1) tanpa anotasi di scope → "belum divalidasi", tanpa koreksi, kembali cepat
	r, err := Hitung(ctx, f.pool, Scope{SessionID: sid}, Opsi{B: 200})
	if err != nil {
		t.Fatal(err)
	}
	if r.Gate.Status != analysis.GateBelum || r.Annotated != 0 || r.Prev != nil || !math.IsNaN(r.Alpha) || r.PrevErr != "" {
		t.Fatalf("tanpa anotasi: %+v", r)
	}

	// 2) 60 post dianotasi 2 coder. Coder A = prediksi model; coder B setuju kecuali tiap post ke-6.
	cls := []string{"pos", "neu", "neg"}
	var units [][]string
	for i := 0; i < 60; i++ {
		a := cls[i%3]
		b := a
		if i%10 == 9 {
			b = cls[(i+1)%3]
		}
		mustExec(t, f.pool, `INSERT INTO annotations (post_pk, task, coder_id, label, guideline_versi) VALUES ($1, 'sentiment', $2, $3, 'g1'), ($1, 'sentiment', $4, $5, 'g1')`,
			f.posts[i], f.coders[0], a, f.coders[1], b)
		units = append(units, []string{a, b})
	}
	// adjudikasi untuk post yang tidak disepakati: label = label coder A (= prediksi)
	for i := 9; i < 60; i += 10 {
		mustExec(t, f.pool, `INSERT INTO annotations (post_pk, task, coder_id, label, guideline_versi, is_adjudicated) VALUES ($1, 'sentiment', $2, $3, 'g1', true)`,
			f.posts[i], f.coders[2], cls[i%3])
	}

	// Hanya 30 dari 60 post emas ditarik acak untuk prevalensi.
	mustExec(t, f.pool, `INSERT INTO surveys(id,title) VALUES(801,'uji sampling')`)
	mustExec(t, f.pool, `UPDATE search_sessions SET promoted_survey_id=801 WHERE id=$1`, sid)
	mustExec(t, f.pool, `INSERT INTO validation_batches(batch_id,survey_id,task,seed,design,frame_n) VALUES('p1',801,'sentiment',1,'{}',120)`)
	for i, pk := range f.posts[:60] {
		tujuan := "strata"
		if i < 30 {
			tujuan = "prevalensi"
		}
		mustExec(t, f.pool, `INSERT INTO validation_samples(batch_id,post_pk,stratum,inclusion_prob,tujuan) VALUES('p1',$1,'s',0.25,$2)`, pk, tujuan)
	}
	r, err = Hitung(ctx, f.pool, Scope{SessionID: sid}, Opsi{B: 200})
	if err != nil {
		t.Fatal(err)
	}
	want, err := analysis.KrippendorffAlpha(units, analysis.Nominal, KelasSentimen)
	if err != nil {
		t.Fatal(err)
	}
	if r.Annotated != 60 || r.Coders != 2 || r.Gold != 60 || !near(r.Alpha, want.Alpha) || r.AlphaUnits != 60 {
		t.Fatalf("ringkasan: annotated %d coders %d gold %d α %v (mau %v)", r.Annotated, r.Coders, r.Gold, r.Alpha, want.Alpha)
	}
	// emas = prediksi untuk semua post → F1 1, koreksi = proporsi mentah (1/3 masing-masing)
	if !near(r.MacroF1, 1) {
		t.Errorf("macro-F1 = %v", r.MacroF1)
	}
	if r.Prev == nil || r.Prev.NVal != 30 || r.Prev.NTest != 120 || r.Prev.Authors != 40 || r.Prev.B != 200 {
		t.Fatalf("prevalensi: %+v (%s)", r.Prev, r.PrevErr)
	}
	for i, c := range r.Prev.Classes {
		if !near(r.Prev.Corrected[i], 1.0/3) || math.IsNaN(r.Prev.Low[i]) || r.Prev.Low[i] > r.Prev.Corrected[i]+1e-9 {
			t.Errorf("kelas %s: %v [%v,%v]", c, r.Prev.Corrected[i], r.Prev.Low[i], r.Prev.High[i])
		}
	}
	// α ≈ 0.85 → terbit secara α, tetapi sampel per kanal < 100 → tentatif dengan alasan
	if want.Alpha < analysis.AlphaTerbit || r.Gate.Status != analysis.GateTentatif || len(r.Gate.Reasons) != 2 {
		t.Errorf("gerbang: α %v → %+v", want.Alpha, r.Gate)
	}
	kanal := map[string]bool{}
	for _, g := range r.Eval {
		kanal[g.Channel+"/"+g.Lang] = true
	}
	if !kanal["x/*"] || !kanal["news/*"] || !kanal["*/id"] || !kanal["*/*"] {
		t.Errorf("kelompok F1: %v", kanal)
	}

	// 2b) kanal youtube berlabel model tetapi tanpa satu pun label emas tetap dinilai: 0 < 100
	var ytRun int64
	if err := f.pool.QueryRow(ctx, `INSERT INTO collection_runs (search_session_id, query_text, platform, collector, status)
		VALUES ($1, 'ppn', 'youtube', 'youtube', 'selesai') RETURNING id`, sid).Scan(&ytRun); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		var pk int64
		if err := f.pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, lang)
			VALUES ('youtube', $1, 'https://contoh.test/s', 'https://contoh.test/p', 'id') RETURNING post_pk`, fmt.Sprint("yt", i)).Scan(&pk); err != nil {
			t.Fatal(err)
		}
		mustExec(t, f.pool, `INSERT INTO run_items (run_id, post_pk) VALUES ($1, $2)`, ytRun, pk)
		mustExec(t, f.pool, `INSERT INTO labels (post_pk, task, label, model_id, model_version) VALUES ($1, 'sentiment', 'positive', 'm', 'v1')`, pk)
	}
	r, err = Hitung(ctx, f.pool, Scope{SessionID: sid}, Opsi{B: -1})
	if err != nil {
		t.Fatal(err)
	}
	adaYT := false
	for _, s := range r.Gate.Reasons {
		if s == "Sampel validasi youtube = 0 < 100." {
			adaYT = true
		}
	}
	if !adaYT || r.Gate.Status != analysis.GateTentatif || len(r.Gate.Reasons) != 3 {
		t.Errorf("kanal tanpa emas: %+v", r.Gate)
	}

	// 3) scope survei: hanya post yang 'masuk' dihitung; author_hash survei tidak ada → klaster per post
	var survey int64
	if err := f.pool.QueryRow(ctx, `INSERT INTO surveys (title) VALUES ('uji') RETURNING id`).Scan(&survey); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		st := "masuk"
		if i >= 24 {
			st = "dikecualikan"
		}
		mustExec(t, f.pool, `INSERT INTO survey_posts (survey_id, post_pk, inclusion_status) VALUES ($1, $2, $3)`, survey, f.posts[i], st)
	}
	rs, err := Hitung(ctx, f.pool, Scope{SurveyID: survey}, Opsi{B: -1})
	if err != nil {
		t.Fatal(err)
	}
	if rs.Annotated != 24 || rs.Prev != nil || rs.PrevErr == "" {
		t.Errorf("survei: annotated %d prev %+v", rs.Annotated, rs.Prev)
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestIsolasiAnotasiBatchSurvei(t *testing.T) {
	f := siapkan(t)
	for i, id := range []int64{901, 902} {
		mustExec(t, f.pool, "INSERT INTO surveys (id,title) VALUES ($1,'survei')", id)
		mustExec(t, f.pool, "INSERT INTO survey_posts (survey_id,post_pk) VALUES ($1,$2)", id, f.posts[0])
		batch := fmt.Sprintf("batch-%d", id)
		mustExec(t, f.pool, "INSERT INTO validation_batches (batch_id,survey_id,task,seed,design,frame_n) VALUES ($1,$2,'sentiment',42,'{}',1)", batch, id)
		mustExec(t, f.pool, "INSERT INTO annotations (post_pk,task,coder_id,label,guideline_versi,batch_id,source) VALUES ($1,'sentiment',$2,'pos','g1',$3,'labelstudio')", f.posts[0], f.coders[0], batch)
		r, err := Hitung(context.Background(), f.pool, Scope{SessionID: sid}, Opsi{})
		if err != nil || r.Annotated != 0 {
			t.Fatalf("sesi tanpa promosi: %+v %v", r, err)
		}
		if i == 1 {
			mustExec(t, f.pool, "DELETE FROM validation_batches WHERE batch_id=$1", batch)
			r, err = Hitung(context.Background(), f.pool, Scope{SurveyID: id}, Opsi{})
			if err != nil || r.Annotated != 0 {
				t.Fatalf("anotasi bocor dari survei lain: %+v %v", r, err)
			}
		}
	}
	mustExec(t, f.pool, "UPDATE search_sessions SET promoted_survey_id=901 WHERE id=$1", sid)
	r, err := Hitung(context.Background(), f.pool, Scope{SessionID: sid}, Opsi{})
	if err != nil || r.Annotated != 1 {
		t.Fatalf("anotasi survei yang dipromosikan: %+v %v", r, err)
	}
}

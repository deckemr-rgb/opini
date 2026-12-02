package search

import (
	"context"
	"strings"
	"testing"
)

// TestHasilPanelValidasi M4: halaman hasil menampilkan badge jujur "Belum divalidasi" tanpa anotasi,
// lalu sentimen terkoreksi + CI + status gerbang setelah ada anotasi 2 coder.
func TestHasilPanelValidasi(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	pks := e.bulkNews(t, "val", 30)
	labels := []string{"positive", "neutral", "negative"}
	for i, pk := range pks {
		if _, err := e.pool.Exec(ctx, `INSERT INTO labels (post_pk, task, label, model_id, model_version) VALUES ($1, 'sentiment', $2, 'm', 'v1')`, pk, labels[i%3]); err != nil {
			t.Fatal(err)
		}
	}
	code, body := e.get(t, e.admin, "/pencarian/"+e.sid)
	if code != 200 {
		t.Fatalf("status %d", code)
	}
	for _, want := range []string{`id="validasi-panel"`, `data-gate="belum"`, "Belum divalidasi", "data-validasi-kosong"} {
		if !strings.Contains(body, want) {
			t.Errorf("tanpa anotasi: halaman tidak memuat %q", want)
		}
	}
	if strings.Contains(body, "data-corrected") {
		t.Error("tanpa anotasi tidak boleh ada angka terkoreksi")
	}

	var coders [2]int64
	for i, u := range []string{"anot-a", "anot-b"} {
		if err := e.pool.QueryRow(ctx, `INSERT INTO users (username, role, password_hash) VALUES ($1, 'coder', 'x') RETURNING id`, u).Scan(&coders[i]); err != nil {
			t.Fatal(err)
		}
	}
	// Sampel prevalensi merupakan sensus atas kerangka uji 30 post.
	var survey int64
	if err := e.pool.QueryRow(ctx, `INSERT INTO surveys(title) VALUES('uji validasi') RETURNING id`).Scan(&survey); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE search_sessions SET promoted_survey_id=$2 WHERE id=$1`, e.sid, survey); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO validation_batches(batch_id,survey_id,task,seed,design,frame_n) VALUES('p', $1,'sentiment',1,'{}',30)`, survey); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO survey_posts(survey_id,post_pk) SELECT $1,pk FROM unnest($2::bigint[]) AS u(pk)`, survey, pks); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO validation_samples(batch_id,post_pk,stratum,inclusion_prob,tujuan) SELECT 'p',pk,'news',1,'prevalensi' FROM unnest($1::bigint[]) AS u(pk)`, pks); err != nil {
		t.Fatal(err)
	}
	// emas = prediksi; coder B tidak sepakat pada 1 dari 30 → α tinggi, sampel < 100 → tentatif
	for i, pk := range pks {
		b := []string{"pos", "neu", "neg"}[i%3]
		if i == 7 {
			b = "pos"
		}
		if _, err := e.pool.Exec(ctx, `INSERT INTO annotations (post_pk, task, coder_id, label, guideline_versi, batch_id)
			VALUES ($1, 'sentiment', $2, $3, 'g1','p'), ($1, 'sentiment', $4, $5, 'g1','p')`,
			pk, coders[0], []string{"pos", "neu", "neg"}[i%3], coders[1], b); err != nil {
			t.Fatal(err)
		}
	}
	code, body = e.get(t, e.admin, "/pencarian/"+e.sid)
	if code != 200 {
		t.Fatalf("status %d", code)
	}
	for _, want := range []string{`data-gate="tentatif"`, `data-kelas="pos"`, "data-corrected", "CI 95%", "Sampel validasi news = 29 &lt; 100.", "bootstrap per penulis"} {
		if !strings.Contains(body, want) {
			t.Errorf("dengan anotasi: halaman tidak memuat %q", want)
		}
	}
	if strings.Contains(body, "data-validasi-kosong") {
		t.Error("masih menampilkan state belum divalidasi")
	}
}

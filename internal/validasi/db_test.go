package validasi_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	ls "github.com/opini-riset/opini/internal/labelstudio"
	"github.com/opini-riset/opini/internal/labelstudio/lstest"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
	"github.com/opini-riset/opini/internal/validasi"
)

// siapkanDB: 1 survei, 3 kanal × (id/en) × label sentimen, sebagian post tanpa label/bahasa, satu
// post dikecualikan, satu post tanpa teks, satu post milik survei lain. Mengembalikan survey id.
func siapkanDB(t *testing.T, ctx context.Context, db *pgxpool.Pool) int64 {
	t.Helper()
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	mustExec(`INSERT INTO users (username, role, password_hash) VALUES ('peneliti1','peneliti','x'),
	  ('coder1','coder','x'), ('coder2','coder','x'), ('adj1','coder','x'), ('mati','coder','x')`)
	mustExec(`UPDATE users SET disabled = true WHERE username = 'mati'`)
	var sid, sid2 int64
	if err := db.QueryRow(ctx, `INSERT INTO surveys (title) VALUES ('uji') RETURNING id`).Scan(&sid); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO surveys (title) VALUES ('lain') RETURNING id`).Scan(&sid2); err != nil {
		t.Fatal(err)
	}
	n := 0
	for ci, ch := range []string{"news", "youtube", "x"} {
		for li, lang := range []string{"id", "en"} {
			for ki, cls := range []string{"pos", "neu", "neg"} {
				cnt := 10 + 5*ci + 3*li + 2*ki
				for i := 0; i < cnt; i++ {
					n++
					text := fmt.Sprintf("post %d hubungi 081234567890 atau @budi_s soal PPN", n)
					var pk int64
					if err := db.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, text, text_norm, lang)
VALUES ($1, $2, 'https://contoh/' || $2, 'https://contoh/p/' || $2, $3, lower($3), $4) RETURNING post_pk`,
						ch, fmt.Sprint(n), text, lang).Scan(&pk); err != nil {
						t.Fatal(err)
					}
					mustExec(`INSERT INTO survey_posts (survey_id, post_pk) VALUES ($1, $2)`, sid, pk)
					// label lama (model lama) lalu label baru → kelas = label terbaru
					mustExec(`INSERT INTO labels (post_pk, task, label, model_id, model_version, created_at)
VALUES ($1, 'sentiment', 'neu', 'm', 'v0', now() - interval '1 day'), ($1, 'sentiment', $2, 'm', 'v1', now())`, pk, cls)
				}
			}
		}
	}
	// tanpa bahasa & label
	for i := 0; i < 4; i++ {
		var pk int64
		if err := db.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, text)
VALUES ('news', $1, 'u', 'u', 'teks tanpa label') RETURNING post_pk`, fmt.Sprint("nl", i)).Scan(&pk); err != nil {
			t.Fatal(err)
		}
		mustExec(`INSERT INTO survey_posts (survey_id, post_pk) VALUES ($1, $2)`, sid, pk)
	}
	// dikecualikan, tanpa teks, survei lain → tidak masuk kerangka
	var pk int64
	_ = db.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, text) VALUES ('x','ex','u','u','abc') RETURNING post_pk`).Scan(&pk)
	mustExec(`INSERT INTO survey_posts (survey_id, post_pk, inclusion_status) VALUES ($1, $2, 'dikecualikan')`, sid, pk)
	_ = db.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, text) VALUES ('x','kosong','u','u','') RETURNING post_pk`).Scan(&pk)
	mustExec(`INSERT INTO survey_posts (survey_id, post_pk) VALUES ($1, $2)`, sid, pk)
	_ = db.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, text) VALUES ('x','lain','u','u','abc') RETURNING post_pk`).Scan(&pk)
	mustExec(`INSERT INTO survey_posts (survey_id, post_pk) VALUES ($1, $2)`, sid2, pk)
	return sid
}

func TestValidasiDB(t *testing.T) {
	url := testpg.Start(t)
	ctx := context.Background()
	db, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sid := siapkanDB(t, ctx, db)

	units, err := validasi.LoadFrame(ctx, db, sid, "sentiment", "")
	if err != nil {
		t.Fatal(err)
	}
	// 3 kanal: Σ_{ci,li,ki} (10+5ci+3li+2ki) = 18·10 + 6·5·3 + 9·3·1 + 6·2·3 = 180+90+27+36 = 333, + 4 tanpa label
	if len(units) != 337 {
		t.Fatalf("kerangka %d, mau 337", len(units))
	}
	strata := map[string]int{}
	for _, u := range units {
		strata[u.Stratum()]++
	}
	if strata["news|und|tanpa_label"] != 4 || strata["x|en|neg"] != 10+10+3+4 {
		t.Fatalf("strata: %v", strata)
	}
	// label terbaru (v1) dipakai, bukan neu lama: news|id|pos ada
	if strata["news|id|pos"] != 10 {
		t.Fatalf("kelas harus dari label terbaru: %v", strata)
	}

	var uid int64
	_ = db.QueryRow(ctx, `SELECT id FROM users WHERE username='peneliti1'`).Scan(&uid)
	spec := validasi.BatchSpec{BatchID: "b1", SurveyID: sid, Task: "sentiment", Guideline: "v1",
		Labels: []string{"pos", "neu", "neg"}, CreatedBy: &uid,
		Design: validasi.Design{Seed: 2026, Acak: 40, Mode: validasi.AlokasiSama, PerStrata: 8}}
	res, err := validasi.CreateBatch(ctx, db, spec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validasi.CreateBatch(ctx, db, spec); !errors.Is(err, validasi.ErrBatchAda) {
		t.Fatalf("batch ganda harus ErrBatchAda: %v", err)
	}
	if _, err := validasi.CreateBatch(ctx, db, validasi.BatchSpec{BatchID: "bad id!", SurveyID: sid, Task: "sentiment",
		Labels: []string{"a", "b"}, Design: validasi.Design{Acak: 1}}); err == nil {
		t.Fatal("batch id tidak sah harus ditolak")
	}

	// π tersimpan = n_h/N_h per stratum; Σ1/π per stratum = N_h; prevalensi π = 40/337.
	rows, err := db.Query(ctx, `SELECT tujuan, stratum, count(*), min(inclusion_prob), max(inclusion_prob), sum(1/inclusion_prob)
FROM validation_samples WHERE batch_id='b1' GROUP BY 1,2`)
	if err != nil {
		t.Fatal(err)
	}
	totalStrata, totalAcak := 0, 0
	var htAcak float64
	for rows.Next() {
		var tujuan, stratum string
		var cnt int
		var lo, hi, ht float64
		if err := rows.Scan(&tujuan, &stratum, &cnt, &lo, &hi, &ht); err != nil {
			t.Fatal(err)
		}
		if lo != hi {
			t.Fatalf("π tidak seragam di %s/%s", tujuan, stratum)
		}
		switch tujuan {
		case validasi.TujuanStrata:
			Nh := strata[stratum]
			if cnt != min(8, Nh) || math.Abs(lo-float64(cnt)/float64(Nh)) > 1e-12 || math.Abs(ht-float64(Nh)) > 1e-9 {
				t.Fatalf("stratum %s: n=%d π=%v Σ1/π=%v N=%d", stratum, cnt, lo, ht, Nh)
			}
			totalStrata += cnt
		case validasi.TujuanPrevalensi:
			if math.Abs(lo-40.0/337) > 1e-12 {
				t.Fatalf("π prevalensi %v", lo)
			}
			totalAcak += cnt
			htAcak += ht
		}
	}
	rows.Close()
	if totalAcak != 40 || math.Abs(htAcak-337) > 1e-9 || totalStrata != 18*8+4 {
		t.Fatalf("acak %d (Σ1/π %v), strata %d", totalAcak, htAcak, totalStrata)
	}
	if len(res.Picks) != totalAcak+totalStrata {
		t.Fatal("jumlah pick ≠ baris tersimpan")
	}
	b, err := validasi.GetBatch(ctx, db, "b1")
	if err != nil || b.FrameN != 337 || len(b.Strata) != 19 || b.Status != "dibuat" || len(b.Labels) != 3 {
		t.Fatalf("batch: %+v %v", b, err)
	}
	var seed int64
	_ = db.QueryRow(ctx, `SELECT seed FROM validation_batches WHERE batch_id='b1'`).Scan(&seed)
	if seed != 2026 {
		t.Fatalf("seed tersimpan %d", seed)
	}

	// Sampel siap-coder: unik per post, teks dimasking, handle disamarkan.
	samples, err := validasi.BatchSamples(ctx, db, "b1")
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != totalAcak+totalStrata-res.Duplicates {
		t.Fatalf("sampel unik %d, mau %d", len(samples), totalAcak+totalStrata-res.Duplicates)
	}
	for _, s := range samples {
		if strings.Contains(s.Text, "081234567890") || strings.Contains(s.Text, "@budi_s") {
			t.Fatalf("PII/handle tidak dimasking: %q", s.Text)
		}
	}

	// Coder
	ls1, ls2, ls3 := int64(11), int64(12), int64(13)
	for _, c := range []struct {
		u, p string
		id   *int64
	}{{"coder1", "coder", &ls1}, {"coder2", "coder", &ls2}, {"adj1", "adjudikator", &ls3}} {
		if _, err := validasi.UpsertCoder(ctx, db, c.u, c.p, c.id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := validasi.UpsertCoder(ctx, db, "mati", "coder", nil); err == nil {
		t.Fatal("pengguna nonaktif harus ditolak")
	}
	if _, err := validasi.UpsertCoder(ctx, db, "coder1", "raja", nil); err == nil {
		t.Fatal("peran tak sah harus ditolak")
	}
	if _, err := validasi.UpsertCoder(ctx, db, "peneliti1", "coder", &ls1); err == nil {
		t.Fatal("ls_user_id ganda harus ditolak")
	}
	cs, err := validasi.ListCoders(ctx, db)
	if err != nil || len(cs) != 3 {
		t.Fatalf("coder: %+v %v", cs, err)
	}

	// ===== Label Studio tiruan: kirim, anotasi, ambil =====
	f := lstest.NewFake("tokenlokal123456")
	srv := httptest.NewServer(f)
	defer srv.Close()
	c, err := ls.New(srv.URL, "tokenlokal123456", ls.Options{HTTP: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validasi.Pull(ctx, db, c, "b1"); err == nil {
		t.Fatal("pull sebelum kirim harus galat")
	}
	ps, err := validasi.Push(ctx, db, c, "b1", 2)
	if err != nil {
		t.Fatal(err)
	}
	if !ps.ProjectBaru || ps.Imported != len(samples) || ps.Existing != 0 {
		t.Fatalf("push: %+v", ps)
	}
	pr := f.Projects[ps.ProjectID]
	if pr.MaximumAnnotations != 2 || !strings.Contains(pr.LabelConfig, `alias="neg"`) {
		t.Fatalf("proyek: %+v", pr)
	}
	for _, task := range f.Tasks[ps.ProjectID] {
		txt := task.Data["text"].(string)
		if strings.Contains(txt, "081234567890") || strings.Contains(txt, "@budi_s") {
			t.Fatal("teks ke Label Studio tidak dimasking")
		}
		if _, ada := task.Data["handle"]; ada {
			t.Fatal("handle terkirim ke Label Studio")
		}
	}
	var nullTask int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM validation_samples WHERE batch_id='b1' AND ls_task_id IS NULL`).Scan(&nullTask)
	if nullTask != 0 {
		t.Fatalf("%d sampel tanpa ls_task_id", nullTask)
	}
	// Push ulang: idempoten, tidak ada impor ganda (termasuk bila ls_task_id hilang = kirim terputus).
	_, _ = db.Exec(ctx, `UPDATE validation_samples SET ls_task_id = NULL WHERE batch_id='b1'`)
	ps2, err := validasi.Push(ctx, db, c, "b1", 2)
	if err != nil || ps2.ProjectBaru || ps2.Imported != 0 || ps2.Existing != len(samples) || len(f.Tasks[ps.ProjectID]) != len(samples) {
		t.Fatalf("push ulang: %+v %v (tugas %d)", ps2, err, len(f.Tasks[ps.ProjectID]))
	}
	_ = db.QueryRow(ctx, `SELECT count(*) FROM validation_samples WHERE batch_id='b1' AND ls_task_id IS NULL`).Scan(&nullTask)
	if nullTask != 0 {
		t.Fatal("push ulang tidak memetakan ulang ls_task_id")
	}

	tasks := f.Tasks[ps.ProjectID]
	t0, t1, t2 := tasks[0].ID, tasks[1].ID, tasks[2].ID
	f.Annotate(ps.ProjectID, t0, ls1, "neg", false)
	f.Annotate(ps.ProjectID, t0, ls2, "neu", false)
	f.Annotate(ps.ProjectID, t0, ls3, "neg", false) // adjudikasi
	f.Annotate(ps.ProjectID, t1, ls1, "pos", false)
	f.Annotate(ps.ProjectID, t1, ls2, "", true)        // skip
	f.Annotate(ps.ProjectID, t1, 99, "pos", false)     // coder belum dipetakan
	f.Annotate(ps.ProjectID, t2, ls1, "sarkas", false) // label di luar kodebuku
	pl, err := validasi.Pull(ctx, db, c, "b1")
	if err != nil {
		t.Fatal(err)
	}
	if pl.Saved != 4 || pl.Cancelled != 1 || pl.UnknownCoder != 1 || pl.UnknownCoderID[0] != 99 || pl.BadLabel != 1 {
		t.Fatalf("pull: %+v", pl)
	}
	var nAnn, nAdj int
	_ = db.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE is_adjudicated) FROM annotations
WHERE batch_id='b1' AND source='labelstudio' AND task='sentiment' AND ls_annotation_id IS NOT NULL AND lead_time_s = 12.5`).Scan(&nAnn, &nAdj)
	if nAnn != 4 || nAdj != 1 {
		t.Fatalf("anotasi tersimpan %d (adjudikasi %d)", nAnn, nAdj)
	}
	// Pull ulang idempoten; coder mengubah jawaban → label diperbarui.
	f.Tasks[ps.ProjectID][0].Annotations[1].Result[0].Value = []byte(`{"choices":["neg"]}`)
	if _, err := validasi.Pull(ctx, db, c, "b1"); err != nil {
		t.Fatal(err)
	}
	var lbl string
	_ = db.QueryRow(ctx, `SELECT count(*) FROM annotations WHERE batch_id='b1'`).Scan(&nAnn)
	_ = db.QueryRow(ctx, `SELECT a.label FROM annotations a JOIN users u ON u.id=a.coder_id WHERE u.username='coder2'`).Scan(&lbl)
	if nAnn != 4 || lbl != "neg" {
		t.Fatalf("pull ulang: %d anotasi, label coder2 %q", nAnn, lbl)
	}
	// Peran coder1 diganti → adjudikator: pull ulang tidak boleh gagal pada indeks unik ls_annotation_id;
	// baris lama pindah kunci (is_adjudicated = true), jumlah anotasi tetap. Lalu dikembalikan.
	for _, peran := range []string{"adjudikator", "coder"} {
		if _, err := validasi.UpsertCoder(ctx, db, "coder1", peran, &ls1); err != nil {
			t.Fatal(err)
		}
		if _, err := validasi.Pull(ctx, db, c, "b1"); err != nil {
			t.Fatalf("pull setelah peran %s: %v", peran, err)
		}
		var nC1, nAdjC1 int
		_ = db.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE a.is_adjudicated) FROM annotations a
JOIN users u ON u.id=a.coder_id WHERE u.username='coder1'`).Scan(&nC1, &nAdjC1)
		want := 0
		if peran == "adjudikator" {
			want = 2
		}
		if nC1 != 2 || nAdjC1 != want {
			t.Fatalf("peran %s: coder1 %d anotasi, %d adjudikasi (mau 2, %d)", peran, nC1, nAdjC1, want)
		}
	}
	_ = db.QueryRow(ctx, `SELECT count(*) FROM annotations WHERE batch_id='b1'`).Scan(&nAnn)
	if nAnn != 4 {
		t.Fatalf("setelah ganti peran: %d anotasi, mau 4", nAnn)
	}
	b, _ = validasi.GetBatch(ctx, db, "b1")
	if b.Status != "beranotasi" || b.LSProjectID == nil || *b.LSProjectID != ps.ProjectID {
		t.Fatalf("status batch: %+v", b)
	}
	// Pembatalan dan penghapusan di Label Studio harus menarik kedua suara lama.
	f.Tasks[ps.ProjectID][0].Annotations[0].WasCancelled = true
	f.Tasks[ps.ProjectID][0].Annotations = f.Tasks[ps.ProjectID][0].Annotations[:2]
	if _, err := validasi.Pull(ctx, db, c, "b1"); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM annotations WHERE batch_id='b1'`).Scan(&nAnn); err != nil || nAnn != 2 {
		t.Fatalf("setelah penarikan: %d %v", nAnn, err)
	}
	for _, task := range f.Tasks[ps.ProjectID] {
		task.Annotations = nil
	}
	if _, err := validasi.Pull(ctx, db, c, "b1"); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := db.QueryRow(ctx, `SELECT status FROM validation_batches WHERE batch_id='b1'`).Scan(&status); err != nil || status != "dikirim" {
		t.Fatalf("batch tanpa suara: %q %v", status, err)
	}
	// FK: hapus batch → sampel ikut terhapus, anotasi tetap (batch_id NULL).
	if _, err := db.Exec(ctx, `DELETE FROM validation_batches WHERE batch_id='b1'`); err != nil {
		t.Fatal(err)
	}
	var nS int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM validation_samples WHERE batch_id='b1'`).Scan(&nS)
	_ = db.QueryRow(ctx, `SELECT count(*) FROM annotations WHERE batch_id IS NULL`).Scan(&nAnn)
	if nS != 0 || nAnn != 0 {
		t.Fatalf("setelah hapus batch: sampel %d, anotasi %d", nS, nAnn)
	}
	// CHECK π ∈ (0,1]
	if _, err := db.Exec(ctx, `INSERT INTO validation_batches (batch_id, task, seed, design, frame_n) VALUES ('b2','sentiment',1,'{}',1)`); err != nil {
		t.Fatal(err)
	}
	var anyPK int64
	_ = db.QueryRow(ctx, `SELECT post_pk FROM posts LIMIT 1`).Scan(&anyPK)
	if _, err := db.Exec(ctx, `INSERT INTO validation_samples (batch_id, post_pk, stratum, inclusion_prob, tujuan) VALUES ('b2',$1,'s',0,'strata')`, anyPK); err == nil {
		t.Fatal("π = 0 harus ditolak CHECK")
	}
}

func TestTeksCoder(t *testing.T) {
	got := validasi.TeksCoder("Judul", "Kata @andi: email a@b.co, NIK 3201234567890123.")
	for _, bad := range []string{"@andi", "a@b.co", "3201234567890123"} {
		if strings.Contains(got, bad) {
			t.Fatalf("%q masih memuat %q", got, bad)
		}
	}
	if !strings.HasPrefix(got, "Judul\n\n") || !strings.Contains(got, "@[akun]") {
		t.Fatalf("hasil: %q", got)
	}
	long := strings.Repeat("é", 5000)
	if r := []rune(validasi.TeksCoder("", long)); len(r) > 4002 {
		t.Fatalf("tidak dipotong: %d", len(r))
	}
}

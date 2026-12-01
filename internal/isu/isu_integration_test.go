package isu

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"

	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

const testModel = "intfloat/multilingual-e5-small"

// basis vektor topik k: sumbu 10k dominan (mirip data sintetis smoke test Python).
func topicVec(r *rand.Rand, k int) []float32 {
	v := make([]float32, Dim)
	for i := range v {
		v[i] = float32(r.NormFloat64() * 0.05)
	}
	v[10*k] += 1
	v[10*k+1] += 0.5
	return v
}

type fixture struct {
	pool *pgxpool.Pool
	user int64
	sid  string
	pks  map[int][]int64 // topik → post_pk
}

func setup(t *testing.T) *fixture {
	t.Helper()
	url := testpg.Start(t)
	ctx := context.Background()
	pool, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	f := &fixture{pool: pool, pks: map[int][]int64{}, sid: "6f1d2c3b-0000-4000-8000-000000000001"}
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, role, password_hash) VALUES ('peneliti1','peneliti','x') RETURNING id`).Scan(&f.user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO search_sessions (id, query, mode) VALUES ($1, 'ppn', 'cepat')`, f.sid); err != nil {
		t.Fatal(err)
	}
	var runID int64
	if err := pool.QueryRow(ctx, `INSERT INTO collection_runs (search_session_id, query_text, platform, collector)
VALUES ($1, 'ppn', 'news', 'gdelt') RETURNING id`, f.sid).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewSource(3))
	words := [][]string{{"ppn", "pajak", "naik"}, {"banjir", "jakarta", "hujan"}, {"pilkada", "debat", "calon"}}
	for k := 0; k < 3; k++ {
		for i := 0; i < 40; i++ {
			var pk int64
			txt := strings.Repeat(words[k][i%3]+" ", 4) + "hubungi 081234567890"
			if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, text, text_norm)
VALUES ('news', $1, 'https://x.test/'||$1, 'https://x.test/'||$1, $2, $2) RETURNING post_pk`,
				fmt.Sprintf("t%d-%d", k, i), txt).Scan(&pk); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `INSERT INTO embeddings (post_pk, model_id, vec) VALUES ($1, $2, $3)`,
				pk, testModel, pgvector.NewHalfVector(topicVec(r, k))); err != nil {
				t.Fatal(err)
			}
			if i%2 == 0 { // separuh post masuk sesi pencarian
				if _, err := pool.Exec(ctx, `INSERT INTO run_items (run_id, post_pk) VALUES ($1, $2)`, runID, pk); err != nil {
					t.Fatal(err)
				}
			}
			f.pks[k] = append(f.pks[k], pk)
		}
	}
	return f
}

// fitPalsu keluaran bertopic_fit.py sintetis: centroid = basis topik, sampel = 10 post pertama per topik.
func (f *fixture) fitPalsu() *FitOutput {
	fo := &FitOutput{Meta: FitMeta{Seed: 42, SampleN: 30, InputN: 120, Params: json.RawMessage(`{"palsu":true}`),
		Versions: json.RawMessage(`{"bertopic":"0.17.4"}`)}}
	labels := []string{"ppn · pajak · naik", "banjir · jakarta · hujan", "pilkada · debat · calon"}
	for k := 0; k < 3; k++ {
		c := make([]float32, Dim)
		c[10*k], c[10*k+1] = 1, 0.5
		fo.Topics = append(fo.Topics, FitTopic{TopicID: k, Label: labels[k], Keywords: strings.Split(labels[k], " · "),
			Size: 10, Centroid: c, MinSim: 0.3})
		for _, pk := range f.pks[k][:10] {
			fo.Assigns = append(fo.Assigns, FitAssign{PostPK: pk, TopicID: k, Similarity: 0.9})
		}
	}
	return fo
}

func TestImportAssignKurasi(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	runID, err := ImportFit(ctx, f.pool, f.fitPalsu(), ImportOpts{ModelID: testModel, Actor: &f.user, Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	ids, err := ActiveRunIDs(ctx, f.pool)
	if err != nil || len(ids) != 1 || ids[0] != runID {
		t.Fatalf("run aktif = %v %v, mau [%d]", ids, err, runID)
	}

	// --- penugasan centroid: semua post sisa → topik yang benar, deterministik & idempoten
	n, err := AssignAll(ctx, f.pool, runID, 7)
	if err != nil {
		t.Fatal(err)
	}
	if n != 90 {
		t.Fatalf("ditugaskan %d, mau 90 (120 - 30 sampel)", n)
	}
	for k, pks := range f.pks {
		for _, pk := range pks {
			var tid int
			if err := f.pool.QueryRow(ctx, `SELECT topic_id FROM post_topics WHERE post_pk=$1 AND topic_run_id=$2`, pk, runID).Scan(&tid); err != nil {
				t.Fatal(err)
			}
			if tid != k {
				t.Fatalf("post %d → topik %d, mau %d", pk, tid, k)
			}
		}
	}
	snap := func() string {
		var s string
		_ = f.pool.QueryRow(ctx, `SELECT md5(string_agg(post_pk||':'||topic_id||':'||similarity, ',' ORDER BY post_pk)) FROM post_topics WHERE topic_run_id=$1`, runID).Scan(&s)
		return s
	}
	before := snap()
	// ulang dari nol: hapus penugasan non-sampel lalu tugaskan lagi → hasil identik (deterministik)
	if _, err := f.pool.Exec(ctx, `DELETE FROM post_topics WHERE topic_run_id=$1 AND similarity <> 0.9::real`, runID); err != nil {
		t.Fatal(err)
	}
	if n, err := AssignAll(ctx, f.pool, runID, 1000); err != nil || n != 90 {
		t.Fatalf("ulang: %d %v", n, err)
	}
	if after := snap(); after != before {
		t.Fatalf("penugasan tidak deterministik: %s vs %s", before, after)
	}
	if n, err := AssignAll(ctx, f.pool, runID, 1000); err != nil || n != 0 {
		t.Fatalf("idempoten: %d %v", n, err)
	}

	// --- isu sesi
	iss, pending, active, err := SessionIssues(ctx, f.pool, f.sid, 10)
	if err != nil || !active || pending != 0 || len(iss) != 3 || iss[0].N != 20 {
		t.Fatalf("SessionIssues = %+v pending=%d active=%v err=%v", iss, pending, active, err)
	}
	rows, err := Issues(ctx, f.pool, runID, false)
	if err != nil || len(rows) != 3 {
		t.Fatalf("Issues = %+v %v", rows, err)
	}
	byTopic := map[int]int64{}
	for _, r := range rows {
		byTopic[r.Topics[0]] = r.ID
		if r.Posts != 40 || len(r.Keywords) != 3 {
			t.Fatalf("isu %+v: mau 40 post & 3 kata kunci", r)
		}
	}

	// --- kurasi: ubah nama, sembunyikan, gabung — setiap aksi tercatat di audit_log
	ppn, banjir, pilkada := byTopic[0], byTopic[1], byTopic[2]
	if err := Rename(ctx, f.pool, &f.user, ppn, "  Kenaikan   PPN 12% "); err != nil {
		t.Fatal(err)
	}
	if err := Rename(ctx, f.pool, &f.user, ppn, "Kenaikan PPN 12%"); err != nil { // sama → tanpa audit
		t.Fatal(err)
	}
	if err := Rename(ctx, f.pool, &f.user, ppn, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nama kosong: %v", err)
	}
	if err := SetHidden(ctx, f.pool, &f.user, pilkada, true); err != nil {
		t.Fatal(err)
	}
	if err := Merge(ctx, f.pool, &f.user, ppn, []int64{banjir}); err != nil {
		t.Fatal(err)
	}
	if err := Merge(ctx, f.pool, &f.user, ppn, []int64{ppn}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("gabung ke diri sendiri: %v", err)
	}
	if err := Merge(ctx, f.pool, &f.user, pilkada, []int64{banjir}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("gabung isu yang sudah digabung: %v", err)
	}
	if err := Rename(ctx, f.pool, &f.user, 999999, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("isu tidak ada: %v", err)
	}

	type auditRow struct {
		user   int64
		action string
		target string
		detail map[string]any
	}
	ar, err := f.pool.Query(ctx, `SELECT user_id, action, target, detail FROM audit_log WHERE action LIKE 'isu.%' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var log []auditRow
	for ar.Next() {
		var a auditRow
		if err := ar.Scan(&a.user, &a.action, &a.target, &a.detail); err != nil {
			t.Fatal(err)
		}
		log = append(log, a)
	}
	ar.Close()
	want := []struct{ action, target string }{
		{"isu.fit_impor", fmt.Sprintf("topic_run:%d", runID)},
		{ActRename, fmt.Sprintf("issue:%d", ppn)},
		{ActHide, fmt.Sprintf("issue:%d", pilkada)},
		{ActMerge, fmt.Sprintf("issue:%d", ppn)},
	}
	if len(log) != len(want) {
		t.Fatalf("audit_log %d baris, mau %d: %+v", len(log), len(want), log)
	}
	for i, w := range want {
		if log[i].action != w.action || log[i].target != w.target || log[i].user != f.user {
			t.Errorf("audit %d = %+v, mau %+v", i, log[i], w)
		}
	}
	if log[1].detail["lama"] != "ppn · pajak · naik" || log[1].detail["baru"] != "Kenaikan PPN 12%" {
		t.Errorf("detail ubah nama: %v", log[1].detail)
	}
	if d := log[3].detail; fmt.Sprint(d["dari"]) != fmt.Sprintf("[%d]", banjir) || d["judul_dari"] == nil {
		t.Errorf("detail gabung: %v", d)
	}
	hist, err := History(ctx, f.pool, runID, 50)
	if err != nil || len(hist) != 4 || hist[0].Action != ActMerge || hist[0].User != "peneliti1" {
		t.Fatalf("History = %+v %v", hist, err)
	}

	// setelah kurasi: sesi hanya melihat isu gabungan (ppn+banjir = 40 post sesi), pilkada tersembunyi
	iss, _, _, err = SessionIssues(ctx, f.pool, f.sid, 10)
	if err != nil || len(iss) != 1 || iss[0].ID != ppn || iss[0].N != 40 || iss[0].Label != "Kenaikan PPN 12%" {
		t.Fatalf("SessionIssues setelah kurasi = %+v %v", iss, err)
	}
	pks, err := SessionIssuePKs(ctx, f.pool, f.sid, ppn, 100)
	if err != nil || len(pks) != 40 {
		t.Fatalf("SessionIssuePKs = %d %v", len(pks), err)
	}
	if _, err := IssueTitle(ctx, f.pool, pilkada); !errors.Is(err, ErrNotFound) {
		t.Fatalf("isu tersembunyi harus tidak ditemukan: %v", err)
	}
	if err := SetHidden(ctx, f.pool, &f.user, pilkada, false); err != nil {
		t.Fatal(err)
	}
	if j, err := IssueTitle(ctx, f.pool, pilkada); err != nil || j == "" {
		t.Fatalf("tampilkan lagi: %q %v", j, err)
	}
}

func TestLoopTickSesiDanSapuan(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	runID, err := ImportFit(ctx, f.pool, f.fitPalsu(), ImportOpts{ModelID: testModel, Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	// Batch kecil: tick pertama mendahulukan post sesi
	l := &Loop{Pool: f.pool, Batch: 1000, Span: 1 << 40}
	n, err := l.Tick(ctx)
	if err != nil || n != 90 {
		t.Fatalf("tick: %d %v", n, err)
	}
	if n, err := l.Tick(ctx); err != nil || n != 0 {
		t.Fatalf("tick kedua: %d %v", n, err)
	}
	// run baru diaktifkan → run lama diarsipkan, loop beralih
	run2, err := ImportFit(ctx, f.pool, f.fitPalsu(), ImportOpts{ModelID: testModel, Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	var st string
	_ = f.pool.QueryRow(ctx, `SELECT status FROM topic_runs WHERE id=$1`, runID).Scan(&st)
	if st != "arsip" {
		t.Fatalf("run lama status %q", st)
	}
	if n, err := l.Tick(ctx); err != nil || n != 90 {
		t.Fatalf("tick run2: %d %v", n, err)
	}
	if len(l.runs) != 1 || l.runs[run2] == nil {
		t.Fatalf("cache run: %v", l.runs)
	}
}

func TestExportSampleDeterministikDanTermasking(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	read := func(seed int64, max int) []exportLine {
		var b strings.Builder
		n, model, err := ExportSample(ctx, f.pool, &b, ExportOpts{Seed: seed, Max: max})
		if err != nil || model != testModel || n != wantN(max) {
			t.Fatalf("ekspor: n=%d model=%q err=%v", n, model, err)
		}
		var out []exportLine
		sc := bufio.NewScanner(strings.NewReader(b.String()))
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			var l exportLine
			if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
				t.Fatal(err)
			}
			if len(l.Vec) != Dim {
				t.Fatalf("vec %d dimensi", len(l.Vec))
			}
			if strings.Contains(l.Text, "081234567890") {
				t.Fatalf("telepon tidak dimasking: %q", l.Text)
			}
			out = append(out, l)
		}
		return out
	}
	a, b, c := read(7, 25), read(7, 25), read(8, 25)
	pk := func(ls []exportLine) string {
		s := make([]string, len(ls))
		for i, l := range ls {
			s[i] = fmt.Sprint(l.PostPK)
		}
		return strings.Join(s, ",")
	}
	if pk(a) != pk(b) || pk(a) == pk(c) {
		t.Fatalf("sampel tidak deterministik per seed: %s | %s | %s", pk(a), pk(b), pk(c))
	}
	if all := read(1, 0); len(all) != 120 {
		t.Fatalf("Max 0 → semua (≤200 rb): %d", len(all))
	}
}

// TestHelperBertopic proses palsu bertopic_fit.py (dipanggil lewat os.Args[0] -test.run).
func TestHelperBertopic(t *testing.T) {
	if os.Getenv("OPINI_ISU_HELPER") != "1" {
		t.Skip("hanya sebagai proses pembantu")
	}
	args := os.Args
	var in, out string
	for i, a := range args {
		switch a {
		case "--in":
			in = args[i+1]
		case "--out":
			out = args[i+1]
		}
	}
	if os.Getenv("OPINI_ISU_HELPER_MODE") == "invalid" {
		fmt.Fprintln(os.Stderr, "hanya 3 post ber-embedding")
		os.Exit(ExitInvalid)
	}
	rf, _ := os.Open(in)
	sc := bufio.NewScanner(rf)
	sc.Buffer(nil, 1<<22)
	wf, _ := os.Create(out)
	w := bufio.NewWriter(wf)
	enc := json.NewEncoder(w)
	var lines []exportLine
	for sc.Scan() {
		var l exportLine
		_ = json.Unmarshal(sc.Bytes(), &l)
		lines = append(lines, l)
	}
	_ = enc.Encode(map[string]any{"type": "meta", "seed": 42, "sample_n": len(lines), "input_n": len(lines), "params": map[string]any{}, "versions": map[string]any{}})
	for k := 0; k < 3; k++ {
		c := make([]float32, Dim)
		c[10*k] = 1
		_ = enc.Encode(map[string]any{"type": "topic", "topic_id": k, "label": fmt.Sprintf("topik %d", k), "keywords": []string{"a"}, "size": 1, "centroid": c, "min_similarity": 0.2})
	}
	_ = enc.Encode(map[string]any{"type": "done", "topics": 3, "outliers": 0})
	_ = w.Flush()
	_ = wf.Close()
	os.Exit(0)
}

func helperCmd(mode string) func(ctx context.Context, in, out string, args []string) *exec.Cmd {
	return func(ctx context.Context, in, out string, args []string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestHelperBertopic$", "--", "--in", in, "--out", out}, args...)...)
		cmd.Env = append(os.Environ(), "OPINI_ISU_HELPER=1", "OPINI_ISU_HELPER_MODE="+mode)
		return cmd
	}
}

func TestRunFitSkripPalsu(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	dir := t.TempDir()
	res, err := RunFit(ctx, f.pool, FitOpts{Export: ExportOpts{Seed: 42}, TmpDir: dir, Command: helperCmd("ok"),
		Stderr: io.Discard, Actor: &f.user, Timeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if res.Topics != 3 || res.SampleN != 120 || res.ModelID != testModel || res.RunID == 0 {
		t.Fatalf("hasil fit = %+v", res)
	}
	var issues int
	_ = f.pool.QueryRow(ctx, `SELECT count(*) FROM issues WHERE topic_run_id=$1`, res.RunID).Scan(&issues)
	if issues != 3 {
		t.Fatalf("isu dibuat %d, mau 3", issues)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Fatalf("berkas sementara tidak dihapus: %d", len(ents))
	}
	_, err = RunFit(ctx, f.pool, FitOpts{Export: ExportOpts{Seed: 42}, TmpDir: dir, Command: helperCmd("invalid"), Stderr: io.Discard})
	if !errors.Is(err, ErrScriptInvalid) || !strings.Contains(err.Error(), "hanya 3 post") {
		t.Fatalf("exit 13: %v", err)
	}
}

func wantN(max int) int {
	if max <= 0 {
		return 120
	}
	return min(max, 120)
}

// Run survei: penugasan centroid hanya untuk post survei yang tidak 'dikecualikan' (sama dengan sampel
// fit), dan isu run survei/arsip tidak bisa dibuka lewat filter isu halaman Pencarian (IssueTitle).
func TestCakupanSurveiDanJudulRunGlobal(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	var sv int64
	if err := f.pool.QueryRow(ctx, `INSERT INTO surveys (title) VALUES ('PPN') RETURNING id`).Scan(&sv); err != nil {
		t.Fatal(err)
	}
	for i, pk := range f.pks[0] {
		st := "masuk"
		if i >= 20 {
			st = "dikecualikan"
		}
		if _, err := f.pool.Exec(ctx, `INSERT INTO survey_posts (survey_id, post_pk, inclusion_status) VALUES ($1,$2,$3)`, sv, pk, st); err != nil {
			t.Fatal(err)
		}
	}
	svRun, err := ImportFit(ctx, f.pool, f.fitPalsu(), ImportOpts{SurveyID: &sv, ModelID: testModel, Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	// sampel sudah memuat pks[0][:10]; sisa yang sah hanya pks[0][10:20]
	if n, err := AssignAll(ctx, f.pool, svRun, 0); err != nil || n != 10 {
		t.Fatalf("assign run survei = %d %v, mau 10 (post dikecualikan dilewati)", n, err)
	}
	var ex int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM post_topics WHERE topic_run_id=$1 AND post_pk = ANY($2)`,
		svRun, f.pks[0][20:]).Scan(&ex); err != nil || ex != 0 {
		t.Fatalf("post dikecualikan ditugaskan: %d %v", ex, err)
	}
	issueOf := func(run int64) int64 {
		var id int64
		if err := f.pool.QueryRow(ctx, `SELECT issue_id FROM issue_topics WHERE topic_run_id=$1 AND topic_id=0`, run).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	if _, err := IssueTitle(ctx, f.pool, issueOf(svRun)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("isu run survei lewat filter Pencarian: %v, mau ErrNotFound", err)
	}
	g1, err := ImportFit(ctx, f.pool, f.fitPalsu(), ImportOpts{ModelID: testModel, Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	if j, err := IssueTitle(ctx, f.pool, issueOf(g1)); err != nil || j == "" {
		t.Fatalf("isu run global aktif: %q %v", j, err)
	}
	if _, err := ImportFit(ctx, f.pool, f.fitPalsu(), ImportOpts{ModelID: testModel, Activate: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := IssueTitle(ctx, f.pool, issueOf(g1)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("isu run global yang diarsipkan: %v, mau ErrNotFound", err)
	}
}

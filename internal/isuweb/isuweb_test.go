package isuweb

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/isu"
	"github.com/opini-riset/opini/internal/server"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

func TestHistoryText(t *testing.T) {
	cases := []struct {
		a    isu.AuditRow
		want string
	}{
		{isu.AuditRow{Action: isu.ActRename, Detail: map[string]any{"lama": "A", "baru": "B"}}, "mengubah nama “A” → “B”"},
		{isu.AuditRow{Action: isu.ActHide, Detail: map[string]any{"judul": "A"}}, "menyembunyikan “A”"},
		{isu.AuditRow{Action: isu.ActShow, Detail: map[string]any{"judul": "A"}}, "menampilkan “A”"},
		{isu.AuditRow{Action: isu.ActMerge, Detail: map[string]any{"judul_ke": "C", "judul_dari": []any{"A", "B"}}}, "menggabungkan “A”, “B” ke “C”"},
		{isu.AuditRow{Action: "isu.run_aktif"}, "menjadikan run ini aktif"},
		{isu.AuditRow{Action: "lain"}, "lain"},
	}
	for _, c := range cases {
		if got := HistoryText(c.a); got != c.want {
			t.Errorf("%s: %q, mau %q", c.a.Action, got, c.want)
		}
	}
}

func TestUserMsg(t *testing.T) {
	err := fmt.Errorf("%w: nama isu wajib 1–120 karakter", isu.ErrInvalid)
	if got := userMsg(err); got != "Nama isu wajib 1–120 karakter." {
		t.Fatalf("userMsg = %q", got)
	}
}

type env struct {
	ts       *httptest.Server
	srv      *server.Server
	tok      map[string]string
	csrf     map[string]string
	uid      map[string]int64
	runID    int64
	issues   []int64
	noFollow *http.Client
}

func setup(t *testing.T) *env {
	t.Helper()
	dbURL := testpg.Start(t)
	ctx := context.Background()
	pool, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	srv := server.New(&config.Config{}, pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	e := &env{srv: srv, tok: map[string]string{}, csrf: map[string]string{}, uid: map[string]int64{},
		noFollow: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	e.ts = httptest.NewServer(srv.Handler())
	t.Cleanup(e.ts.Close)
	for _, role := range []string{"peneliti", "coder"} {
		id, err := srv.Auth.CreateUser(ctx, role+"1", role, role, "katasandi-panjang-123")
		if err != nil {
			t.Fatal(err)
		}
		res, err := srv.Auth.Login(ctx, role+"1", "katasandi-panjang-123", "127.0.0.1", "test")
		if err != nil {
			t.Fatal(err)
		}
		ss, err := srv.Auth.Lookup(ctx, res.Token)
		if err != nil {
			t.Fatal(err)
		}
		e.tok[role], e.csrf[role], e.uid[role] = res.Token, ss.CSRF, id
	}
	fo := &isu.FitOutput{Meta: isu.FitMeta{Seed: 42, SampleN: 10, InputN: 10}}
	for k := 0; k < 3; k++ {
		c := make([]float32, isu.Dim)
		c[k] = 1
		fo.Topics = append(fo.Topics, isu.FitTopic{TopicID: k, Label: fmt.Sprintf("Topik awal %d", k), Keywords: []string{"kata", fmt.Sprintf("k%d", k)}, Size: 3, Centroid: c})
	}
	if e.runID, err = isu.ImportFit(ctx, pool, fo, isu.ImportOpts{ModelID: "m", Activate: true}); err != nil {
		t.Fatal(err)
	}
	rows, _ := pool.Query(ctx, `SELECT issue_id FROM issue_topics WHERE topic_run_id = $1 ORDER BY topic_id`, e.runID)
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		e.issues = append(e.issues, id)
	}
	rows.Close()
	return e
}

func (e *env) do(t *testing.T, role, method, path string, form url.Values) (int, string, string) {
	t.Helper()
	var body io.Reader
	if form != nil {
		if form.Get("csrf") == "" {
			form.Set("csrf", e.csrf[role])
		}
		body = strings.NewReader(form.Encode())
	}
	req, _ := http.NewRequest(method, e.ts.URL+path, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.AddCookie(&http.Cookie{Name: "opini_sesi", Value: e.tok[role]})
	resp, err := e.noFollow.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get("Location"), string(b)
}

func (e *env) audit(t *testing.T) []string {
	t.Helper()
	rows, err := e.srv.DB.Query(context.Background(), `SELECT COALESCE(user_id, 0), action, target FROM audit_log
WHERE action LIKE 'isu.%' AND action <> 'isu.fit_impor' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var uid int64
		var a, tg string
		_ = rows.Scan(&uid, &a, &tg)
		out = append(out, fmt.Sprintf("%d %s %s", uid, a, tg))
	}
	return out
}

// TestKurasiIsuHTTP: coder hanya membaca; peneliti mengubah nama/menyembunyikan/menggabung; setiap
// perubahan tercatat di audit_log dengan user_id pelaku; masukan tidak valid → 400 tanpa audit.
func TestKurasiIsuHTTP(t *testing.T) {
	e := setup(t)
	run := fmt.Sprint(e.runID)

	code, _, body := e.do(t, "coder", "GET", "/isu", nil)
	if code != 200 || !strings.Contains(body, "Topik awal 0") || strings.Contains(body, `action="/isu/gabung"`) {
		t.Fatalf("coder GET /isu: %d (form kurasi tidak boleh tampil)", code)
	}
	code, _, _ = e.do(t, "coder", "POST", fmt.Sprintf("/isu/%d/nama", e.issues[0]), url.Values{"judul": {"Coba"}, "run": {run}})
	if code != http.StatusForbidden {
		t.Fatalf("coder ubah nama: %d, mau 403", code)
	}
	if got := e.audit(t); len(got) != 0 {
		t.Fatalf("audit setelah ditolak: %v", got)
	}

	code, _, body = e.do(t, "peneliti", "GET", "/isu", nil)
	if code != 200 || !strings.Contains(body, `action="/isu/gabung"`) {
		t.Fatalf("peneliti GET /isu: %d", code)
	}
	// CSRF salah → 403
	code, _, _ = e.do(t, "peneliti", "POST", fmt.Sprintf("/isu/%d/nama", e.issues[0]), url.Values{"judul": {"X"}, "csrf": {"salah"}})
	if code != http.StatusForbidden {
		t.Fatalf("csrf salah: %d", code)
	}

	code, loc, _ := e.do(t, "peneliti", "POST", fmt.Sprintf("/isu/%d/nama", e.issues[0]), url.Values{"judul": {"  Kenaikan   PPN "}, "run": {run}})
	if code != http.StatusSeeOther || loc != "/isu?ok=nama&run="+run {
		t.Fatalf("ubah nama: %d %q", code, loc)
	}
	code, _, body = e.do(t, "peneliti", "GET", loc, nil)
	if code != 200 || !strings.Contains(body, "Nama isu disimpan.") || !strings.Contains(body, `value="Kenaikan PPN"`) ||
		!strings.Contains(body, "mengubah nama “Topik awal 0” → “Kenaikan PPN”") {
		t.Fatalf("halaman setelah ubah nama: %d", code)
	}
	code, _, body = e.do(t, "peneliti", "POST", fmt.Sprintf("/isu/%d/nama", e.issues[0]), url.Values{"judul": {"   "}, "run": {run}})
	if code != http.StatusBadRequest || !strings.Contains(body, "Nama isu wajib") {
		t.Fatalf("nama kosong: %d", code)
	}
	code, _, _ = e.do(t, "peneliti", "POST", "/isu/999999/nama", url.Values{"judul": {"X"}, "run": {run}})
	if code != http.StatusNotFound {
		t.Fatalf("isu tidak ada: %d", code)
	}

	code, loc, _ = e.do(t, "peneliti", "POST", fmt.Sprintf("/isu/%d/sembunyikan", e.issues[2]), url.Values{"hidden": {"1"}, "run": {run}})
	if code != http.StatusSeeOther || !strings.Contains(loc, "ok=sembunyi") {
		t.Fatalf("sembunyikan: %d %q", code, loc)
	}
	code, loc, _ = e.do(t, "peneliti", "POST", "/isu/gabung", url.Values{"ke": {fmt.Sprint(e.issues[0])}, "dari": {fmt.Sprint(e.issues[1])}, "run": {run}})
	if code != http.StatusSeeOther || !strings.Contains(loc, "ok=gabung") {
		t.Fatalf("gabung: %d %q", code, loc)
	}
	code, _, _ = e.do(t, "peneliti", "POST", "/isu/gabung", url.Values{"ke": {fmt.Sprint(e.issues[0])}, "run": {run}})
	if code != http.StatusBadRequest {
		t.Fatalf("gabung tanpa asal: %d", code)
	}

	uid := e.uid["peneliti"]
	want := []string{
		fmt.Sprintf("%d %s issue:%d", uid, isu.ActRename, e.issues[0]),
		fmt.Sprintf("%d %s issue:%d", uid, isu.ActHide, e.issues[2]),
		fmt.Sprintf("%d %s issue:%d", uid, isu.ActMerge, e.issues[0]),
	}
	got := e.audit(t)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("audit_log:\n%v\nmau\n%v", got, want)
	}
	// isu tergabung tidak tampil; isu tujuan memuat kedua topik
	_, _, body = e.do(t, "peneliti", "GET", "/isu?run="+run, nil)
	if strings.Contains(body, "Topik awal 1</") || !strings.Contains(body, "topik 0, 1") {
		t.Fatal("tabel isu setelah gabung salah")
	}
}

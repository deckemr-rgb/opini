package ops

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/server"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
	"github.com/opini-riset/opini/internal/web/views"
)

var t0 = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) // 17.00 WIB

func TestDeriveWorker(t *testing.T) {
	spec := WorkerSpec{Name: "twscrape", Platform: "x", NeedsAccount: true, Installed: true}
	cases := []struct {
		name  string
		in    workerInput
		state string
		want  []string // potongan yang wajib ada di Detail/LastRun/LastError/Accounts
	}{
		{"belum terpasang", workerInput{Spec: WorkerSpec{Name: "gplay", Platform: "playstore"}}, "belum_terpasang", []string{"tanpa akun"}},
		{"butuh akun", workerInput{Spec: spec}, "butuh_akun", []string{"0 siap dari 0"}},
		{"akun jeda", workerInput{Spec: spec, Acc: accountStat{Usable: 2, NextFree: t0.Add(40 * time.Minute)}}, "akun_jeda", []string{"17.40", "0 siap dari 2"}},
		{"siap", workerInput{Spec: spec, Acc: accountStat{Usable: 2, Ready: 1}}, "siap", []string{"1 siap dari 2", "belum pernah"}},
		{"platform berubah masih jeda", workerInput{Spec: spec, PauseUntil: t0.Add(20 * time.Minute), Acc: accountStat{Usable: 1, Ready: 1},
			Last: &lastRun{Status: "gagal", Code: "platform_berubah", Msg: "skema berubah", At: t0.Add(-10 * time.Minute)}},
			"jeda", []string{"17.20", "skema berubah", "gagal · 10 menit lalu"}},
		{"platform berubah sudah lewat", workerInput{Spec: spec, Acc: accountStat{Usable: 1, Ready: 1},
			Last: &lastRun{Status: "gagal", Code: "platform_berubah", At: t0.Add(-7 * time.Hour)}}, "siap", nil},
		{"rate limit", workerInput{Spec: spec, Acc: accountStat{Usable: 1, Ready: 1},
			Last: &lastRun{Status: "ratelimit", Code: "ratelimit", At: t0.Add(-5 * time.Minute)}}, "ratelimit", []string{"ratelimit"}},
		{"galat baru", workerInput{Spec: spec, Acc: accountStat{Usable: 1, Ready: 1}, Count: runCount{Total: 4, Failed: 1},
			Last: &lastRun{Status: "gagal", Code: "galat", Msg: strings.Repeat("x", 400), At: t0.Add(-time.Hour)}}, "galat",
			[]string{"4 run · 1 gagal", "…"}},
	}
	for _, c := range cases {
		c.in.Now = t0
		w := deriveWorker(c.in)
		if w.State != c.state {
			t.Errorf("%s: state %q, mau %q", c.name, w.State, c.state)
		}
		all := w.Detail + "|" + w.LastRun + "|" + w.LastError + "|" + w.Accounts + "|" + w.Runs24
		for _, s := range c.want {
			if !strings.Contains(all, s) {
				t.Errorf("%s: %q tidak memuat %q", c.name, all, s)
			}
		}
		if len([]rune(w.LastError)) > maxErrLen {
			t.Errorf("%s: LastError tidak dipangkas (%d)", c.name, len(w.LastError))
		}
	}
}

func TestHealthRows(t *testing.T) {
	hb := map[string]time.Time{"worker": t0.Add(-10 * time.Second), "gpu": t0.Add(-5 * time.Minute)}
	sys := SysInfo{RAMTotal: 16 << 30, RAMAvail: 512 << 20, Disks: []DiskInfo{
		{Root: `C:\`, Free: 3 << 30, WarnBelow: 5 << 30, Readable: true},
		{Root: `E:\`, Free: 300 << 30, WarnBelow: 20 << 30, Readable: true},
	}}
	rows := healthRows(t0, true, hb, nil, sys)
	got := map[string]string{}
	for _, r := range rows {
		got[r.Label] = r.State + ":" + r.StateLabel + ":" + r.Detail
	}
	want := map[string]string{
		"Basis data":    "ok:",
		"Runner worker": "ok:Aktif:detak baru saja",
		"Worker GPU":    "bad:Mati:detak terakhir 5 menit lalu",
		"Antrean River": "ok:",
		"RAM":           "warn:Rendah:0,5 GB bebas dari 16,0 GB",
		"Disk C:":       "warn:Rendah:3,0 GB kosong",
		"Disk E:":       "ok:Cukup:300,0 GB kosong",
	}
	for k, v := range want {
		if !strings.HasPrefix(got[k], v) {
			t.Errorf("%s = %q, mau berawalan %q", k, got[k], v)
		}
	}
	rows = healthRows(t0, false, nil, nil, SysInfo{})
	if len(rows) != 3 || rows[0].State != "bad" {
		t.Errorf("DB mati: %+v", rows)
	}
}

func TestFlashFromQuery(t *testing.T) {
	f, w := flashFromQuery(url.Values{"ok": {"baru"}, "akun": {"x/riset1"}, "warn": {"auth_token,ct0,<script>"}})
	if !strings.Contains(f, "x/riset1") || !strings.Contains(w, "auth_token, ct0") || strings.Contains(w, "script") {
		t.Errorf("flash=%q warn=%q", f, w)
	}
	if f, w := flashFromQuery(url.Values{"ok": {"lain"}, "warn": {"ct0"}}); f != "" || w != "" {
		t.Errorf("kunci tak dikenal harus kosong: %q %q", f, w)
	}
	// content spoofing: kalimat bebas di parameter akun ditolak
	for _, akun := range []string{"x/riset1 dihapus. Hubungi admin di evil.example", "", "riset1", "x/" + strings.Repeat("a", 65)} {
		if f, _ := flashFromQuery(url.Values{"ok": {"baru"}, "akun": {akun}}); f != "" {
			t.Errorf("akun %q harus ditolak, flash=%q", akun, f)
		}
	}
	if f, _ := flashFromQuery(url.Values{"ok": {"nonaktif"}, "akun": {"facebook/akun.riset/2"}}); !strings.Contains(f, "facebook/akun.riset/2") {
		t.Errorf("label bergaris miring ditolak: %q", f)
	}
}

func TestScrubSecrets(t *testing.T) {
	for _, in := range []string{
		"403 Forbidden; cookies={'sessionid': 'abcd1234efgh'}",
		`request failed Cookie: auth_token=abcd1234efgh; ct0=zzzz9999yyyy`,
		`[{"name":"c_user","value":"abcd1234efgh"}]`,
		"Authorization: Bearer abcd1234efgh",
		"xs=abcd1234efgh",
	} {
		out := scrubSecrets(in)
		if strings.Contains(out, "abcd1234efgh") || strings.Contains(out, "zzzz9999yyyy") || !strings.Contains(out, "[RAHASIA]") {
			t.Errorf("scrub(%q) = %q", in, out)
		}
	}
	for _, in := range []string{"skema GraphQL berubah", "rate limit (exit 10): HTTP 429", "token sesi kedaluwarsa"} {
		if out := scrubSecrets(in); out != in {
			t.Errorf("pesan biasa diubah: %q → %q", in, out)
		}
	}
	w := deriveWorker(workerInput{Spec: WorkerSpec{Name: "twscrape", Platform: "x", NeedsAccount: true, Installed: true},
		Acc: accountStat{Usable: 1, Ready: 1}, Now: t0,
		Last: &lastRun{Status: "gagal", Code: "galat", Msg: "worker gagal: Cookie: auth_token=abcd1234efgh", At: t0}})
	if strings.Contains(w.LastError, "abcd1234efgh") {
		t.Errorf("LastError bocor: %q", w.LastError)
	}
}

func TestAccountRow(t *testing.T) {
	cd := t0.Add(30 * time.Minute)
	used := t0.Add(-2 * time.Hour)
	a := accountRow(views.OpsAkunVM{Status: "cooldown"}, &cd, &used, t0.Add(-48*time.Hour), t0)
	if a.StatusLabel != "Cooldown" || a.Cooldown != "sampai 17.30" || a.LastUsed != "2 jam lalu" {
		t.Errorf("%+v", a)
	}
	a = accountRow(views.OpsAkunVM{Status: "aktif"}, nil, nil, t0, t0)
	if a.LastUsed != "belum pernah" || a.Cooldown != "" {
		t.Errorf("%+v", a)
	}
}

func contohVM() views.OpsVM {
	in := workerInput{Spec: WorkerSpec{Name: "twscrape", Platform: "x", NeedsAccount: true, Installed: true},
		Acc: accountStat{Usable: 1, Ready: 1}, Now: t0,
		Last: &lastRun{Status: "gagal", Code: "galat", Msg: `<script>alert(1)</script>`, At: t0.Add(-time.Minute)}}
	return views.OpsVM{
		CanEdit: true, Platforms: platformOpts(), Error: "Label maksimal 64 karakter tanpa spasi.",
		Form: views.OpsFormVM{Platform: "tiktok", Label: `"><img src=x>`},
		Live: views.OpsLiveVM{UpdatedAt: "17.00.00", Workers: []views.OpsWorkerVM{deriveWorker(in),
			deriveWorker(workerInput{Spec: WorkerSpec{Name: "gplay", Platform: "playstore"}, Now: t0})},
			Health: healthRows(t0, true, map[string]time.Time{"worker": t0}, nil, SysInfo{}),
			Queues: []views.OpsQueueVM{{Queue: "collect", Available: "3", Running: "1", Retryable: "0", Scheduled: "0"}},
			KPI:    []views.KpiVM{{ID: "k1", Icon: "bot", Tone: "red", Label: "Worker terpasang", Value: "1/6"}}},
		Accounts: []views.OpsAkunVM{
			accountRow(views.OpsAkunVM{ID: 7, Platform: "x", Label: "riset1", Status: "aktif"}, nil, nil, t0, t0),
			accountRow(views.OpsAkunVM{ID: 8, Platform: "tiktok", Label: "cadangan", Status: "checkpoint", FailCount: 2}, nil, nil, t0, t0),
		},
	}
}

func TestRenderOperasional(t *testing.T) {
	var b bytes.Buffer
	p := views.PageVM{Title: "Operasional", Active: "operasional", CSRF: "tok", User: views.UserVM{Role: "admin"}}
	if err := views.Operasional(p, contohVM()).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	s := b.String()
	for _, bad := range []string{"<script>alert(1)", `"><img src=x>`, " onclick=", "hx-on"} {
		if strings.Contains(s, bad) {
			t.Errorf("render memuat %q", bad)
		}
	}
	for _, want := range []string{`hx-get="/operasional/status"`, `hx-trigger="every 20s"`, `enctype="multipart/form-data"`,
		`name="secret"`, `name="secret_file"`, `action="/operasional/akun/7/status"`, `value="nonaktifkan"`,
		`value="aktifkan"`, `<option value="tiktok" selected`, "Belum terpasang", "Pool akun", "Kesehatan runner"} {
		if !strings.Contains(s, want) {
			t.Errorf("render tidak memuat %q", want)
		}
	}
	// textarea rahasia selalu kosong
	i := strings.Index(s, `id="ops-secret"`)
	if i < 0 || !strings.Contains(s[i:i+400], "></textarea>") {
		t.Errorf("textarea rahasia tidak kosong")
	}
	// non-admin: tanpa form & tombol aksi
	v := contohVM()
	v.CanEdit = false
	b.Reset()
	_ = views.Operasional(p, v).Render(context.Background(), &b)
	if strings.Contains(b.String(), `name="secret"`) || strings.Contains(b.String(), "nonaktifkan") {
		t.Error("non-admin melihat form/aksi akun")
	}
}

// ---- integrasi (Postgres uji opini-test-pg-*) ----

type env struct {
	ts                     *httptest.Server
	pool                   *pgxpool.Pool
	keys                   *pseudo.Keys
	admin, peneliti, coder string
	csrf                   map[string]string
	logs                   *bytes.Buffer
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
	logs := &bytes.Buffer{}
	srv := server.New(&config.Config{}, pool, slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	h := srv.Handler()
	o := Of(srv)
	if o == nil {
		t.Fatal("Ops tidak terpasang")
	}
	kb := make([]byte, 32)
	_, _ = rand.Read(kb)
	keys, err := pseudo.NewKeys(base64.StdEncoding.EncodeToString(kb))
	if err != nil {
		t.Fatal(err)
	}
	o.Keys = keys
	o.Sys = func() SysInfo { return SysInfo{} }
	o.Specs = func() []WorkerSpec {
		return []WorkerSpec{{Name: "twscrape", Platform: "x", NeedsAccount: true, Installed: true},
			{Name: "gplay", Platform: "playstore"}}
	}
	e := &env{pool: pool, keys: keys, csrf: map[string]string{}, logs: logs}
	e.ts = httptest.NewServer(h)
	t.Cleanup(e.ts.Close)
	for _, role := range []string{"admin", "peneliti", "coder"} {
		name := role + "1"
		if _, err := srv.Auth.CreateUser(ctx, name, name, role, "katasandi-panjang-123"); err != nil {
			t.Fatal(err)
		}
		res, err := srv.Auth.Login(ctx, name, "katasandi-panjang-123", "127.0.0.1", "test")
		if err != nil {
			t.Fatal(err)
		}
		var csrf string
		if err := pool.QueryRow(ctx, `SELECT s.csrf_token FROM web_sessions s JOIN users u ON u.id = s.user_id WHERE u.username = $1`, name).Scan(&csrf); err != nil {
			t.Fatal(err)
		}
		e.csrf[res.Token] = csrf
		switch role {
		case "admin":
			e.admin = res.Token
		case "peneliti":
			e.peneliti = res.Token
		default:
			e.coder = res.Token
		}
	}
	return e
}

var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (e *env) do(t *testing.T, req *http.Request, tok string) (int, string, http.Header) {
	t.Helper()
	req.AddCookie(&http.Cookie{Name: "opini_sesi", Value: tok})
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), res.Header
}

func (e *env) get(t *testing.T, tok, path string) (int, string) {
	req, _ := http.NewRequest(http.MethodGet, e.ts.URL+path, nil)
	c, b, _ := e.do(t, req, tok)
	return c, b
}

// postAkun mengirim form multipart; file != "" → dikirim sebagai berkas secret_file.
func (e *env) postAkun(t *testing.T, tok string, fields map[string]string, file string) (int, string, http.Header) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if _, ok := fields["csrf"]; !ok {
		_ = mw.WriteField("csrf", e.csrf[tok])
	}
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	if file != "" {
		fw, _ := mw.CreateFormFile("secret_file", "cookies.json")
		_, _ = fw.Write([]byte(file))
	}
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, e.ts.URL+"/operasional/akun", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return e.do(t, req, tok)
}

func (e *env) postStatus(t *testing.T, tok string, id int64, aksi string) (int, string, http.Header) {
	form := url.Values{"csrf": {e.csrf[tok]}, "aksi": {aksi}}
	req, _ := http.NewRequest(http.MethodPost, e.ts.URL+"/operasional/akun/"+itoa(id)+"/status", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return e.do(t, req, tok)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

const rahasia = `[{"name":"auth_token","value":"RAHASIA-SANGAT-01"},{"name":"ct0","value":"RAHASIA-CT0-02"}]`

func TestOperasionalIntegrasi(t *testing.T) {
	e := setup(t)
	ctx := context.Background()

	// akses: coder ditolak, peneliti boleh lihat tanpa form
	if c, _ := e.get(t, e.coder, "/operasional"); c != http.StatusForbidden {
		t.Errorf("coder GET = %d", c)
	}
	c, body := e.get(t, e.peneliti, "/operasional")
	if c != 200 || !strings.Contains(body, "Status worker per kanal") || strings.Contains(body, `name="secret"`) {
		t.Errorf("peneliti GET = %d (form tampil=%v)", c, strings.Contains(body, `name="secret"`))
	}
	if c, _, _ := e.postAkun(t, e.peneliti, map[string]string{"platform": "x", "label": "p1", "secret": rahasia}, ""); c != http.StatusForbidden {
		t.Errorf("peneliti POST = %d", c)
	}
	// CSRF salah
	if c, _, _ := e.postAkun(t, e.admin, map[string]string{"csrf": "salah", "platform": "x", "label": "a1", "secret": rahasia}, ""); c != http.StatusForbidden {
		t.Errorf("csrf salah = %d", c)
	}

	// validasi: label berspasi → 422, rahasia TIDAK dipantulkan, label dipertahankan
	c, body, _ = e.postAkun(t, e.admin, map[string]string{"platform": "x", "label": "ada spasi", "secret": rahasia}, "")
	if c != http.StatusUnprocessableEntity || strings.Contains(body, "RAHASIA") || !strings.Contains(body, "tanpa spasi") ||
		!strings.Contains(body, `value="ada spasi"`) {
		t.Errorf("label tidak valid = %d, rahasia terpantul=%v", c, strings.Contains(body, "RAHASIA"))
	}
	if c, body, _ = e.postAkun(t, e.admin, map[string]string{"platform": "telegram", "label": "tg", "secret": rahasia}, ""); c != http.StatusUnprocessableEntity || !strings.Contains(body, "OTP") {
		t.Errorf("telegram = %d", c)
	}
	if c, _, _ = e.postAkun(t, e.admin, map[string]string{"platform": "x", "label": "kosong", "secret": "  "}, ""); c != http.StatusUnprocessableEntity {
		t.Errorf("rahasia kosong = %d", c)
	}

	// sukses lewat textarea → 303 PRG, terenkripsi, tidak pernah tampil
	c, _, hdr := e.postAkun(t, e.admin, map[string]string{"platform": "x", "label": "riset1", "secret": rahasia}, "")
	if c != http.StatusSeeOther || !strings.Contains(hdr.Get("Location"), "ok=baru") {
		t.Fatalf("tambah = %d %q", c, hdr.Get("Location"))
	}
	var id int64
	var enc []byte
	if err := e.pool.QueryRow(ctx, `SELECT id, secret_enc FROM accounts WHERE platform='x' AND label='riset1'`).Scan(&id, &enc); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(enc, []byte("RAHASIA")) {
		t.Fatal("secret_enc tidak terenkripsi")
	}
	if pt, err := e.keys.Open(enc); err != nil || string(pt) != rahasia {
		t.Fatalf("dekripsi: %v", err)
	}
	c, body = e.get(t, e.admin, hdr.Get("Location"))
	if c != 200 || !strings.Contains(body, "Akun x/riset1 ditambahkan") || !strings.Contains(body, "riset1") || strings.Contains(body, "RAHASIA") {
		t.Errorf("halaman setelah tambah = %d", c)
	}
	if strings.Contains(body, "tidak ditemukan di isian") {
		t.Error("peringatan cookie muncul padahal auth_token+ct0 ada")
	}

	// login ulang lewat berkas (label sama) → ganti, peringatan cookie hilang
	if err := e.pool.QueryRow(ctx, `UPDATE accounts SET status='checkpoint' WHERE id=$1 RETURNING id`, id).Scan(&id); err != nil {
		t.Fatal(err)
	}
	c, _, hdr = e.postAkun(t, e.admin, map[string]string{"platform": "x", "label": "riset1"}, `{"cookies":"RAHASIA-BERKAS-03"}`)
	if c != http.StatusSeeOther || !strings.Contains(hdr.Get("Location"), "ok=ganti") || !strings.Contains(hdr.Get("Location"), "warn=auth_token") {
		t.Fatalf("ganti = %d %q", c, hdr.Get("Location"))
	}
	var st string
	if err := e.pool.QueryRow(ctx, `SELECT status, secret_enc FROM accounts WHERE id=$1`, id).Scan(&st, &enc); err != nil {
		t.Fatal(err)
	}
	if pt, _ := e.keys.Open(enc); st != "aktif" || string(pt) != `{"cookies":"RAHASIA-BERKAS-03"}` {
		t.Errorf("login ulang: status %s", st)
	}

	// nonaktifkan memutus lease; aktifkan memulihkan
	if _, err := e.pool.Exec(ctx, `UPDATE accounts SET leased_until = now() + interval '5 minutes', lease_token = 'tok' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if c, _, _ = e.postStatus(t, e.admin, id, "nonaktifkan"); c != http.StatusSeeOther {
		t.Fatalf("nonaktifkan = %d", c)
	}
	var lt *string
	if err := e.pool.QueryRow(ctx, `SELECT status, lease_token FROM accounts WHERE id=$1`, id).Scan(&st, &lt); err != nil || st != "nonaktif" || lt != nil {
		t.Errorf("nonaktif: %s %v %v", st, lt, err)
	}
	if c, _, _ = e.postStatus(t, e.peneliti, id, "aktifkan"); c != http.StatusForbidden {
		t.Errorf("peneliti aktifkan = %d", c)
	}
	if c, _, _ = e.postStatus(t, e.admin, id, "hapus"); c != http.StatusBadRequest {
		t.Errorf("aksi tak dikenal = %d", c)
	}
	if c, _, _ = e.postStatus(t, e.admin, 99999, "aktifkan"); c != http.StatusNotFound {
		t.Errorf("akun tak ada = %d", c)
	}
	if c, _, _ = e.postStatus(t, e.admin, id, "aktifkan"); c != http.StatusSeeOther {
		t.Errorf("aktifkan = %d", c)
	}

	// status worker: run gagal platform_berubah → Dijeda; fragmen polling
	if _, err := e.pool.Exec(ctx, `INSERT INTO search_sessions (id, query, channels, mode) VALUES ('6f1c2c0e-1111-4a2b-9c3d-0123456789ab', 'banjir', '{x}', 'cepat')`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO collection_runs (search_session_id, query_text, platform, collector, status, error_code, error_msg, started_at, finished_at)
		VALUES ('6f1c2c0e-1111-4a2b-9c3d-0123456789ab', 'banjir', 'x', 'twscrape', 'gagal', 'platform_berubah', 'skema GraphQL berubah', now() - interval '2 minutes', now() - interval '1 minute')`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO channel_pauses VALUES ('x', now() + interval '30 minutes')`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO worker_heartbeat (name, host) VALUES ('worker', 'uji') ON CONFLICT (name) DO UPDATE SET seen_at = now()`); err != nil {
		t.Fatal(err)
	}
	c, body = e.get(t, e.peneliti, "/operasional/status")
	if c != 200 || !strings.Contains(body, `id="ops-workers"`) || !strings.Contains(body, `hx-swap-oob="true"`) || !strings.Contains(body, "Dijeda") ||
		!strings.Contains(body, "skema GraphQL berubah") || !strings.Contains(body, "Belum terpasang") || strings.Contains(body, "<html") {
		t.Errorf("fragmen status = %d\n%s", c, body)
	}
	if !strings.Contains(body, "1 run · 1 gagal") || !strings.Contains(body, "1 siap dari 1") {
		t.Errorf("statistik worker tidak sesuai")
	}

	// audit tercatat tanpa rahasia
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action LIKE 'akun_%' AND detail::text NOT LIKE '%RAHASIA%'`).Scan(&n); err != nil || n < 4 {
		t.Errorf("audit = %d (%v)", n, err)
	}
	if strings.Contains(e.logs.String(), "RAHASIA") {
		t.Error("rahasia bocor ke log")
	}
}

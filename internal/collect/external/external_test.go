package external

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/accounts"
	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/external/externaltest"
)

var fakeExe string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "opini-fakeworker-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fakeExe, err = externaltest.Build(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func spec(t *testing.T, mode string, extra ...string) Spec {
	t.Helper()
	return Spec{Name: "palsu", Platform: collect.X, Command: fakeExe, Args: append([]string{"-mode", mode}, extra...),
		Timeout: Duration(30 * time.Second), StallTimeout: Duration(20 * time.Second), WaitDelay: Duration(2 * time.Second),
		TmpDir: t.TempDir(), LogDir: t.TempDir()}
}

func newC(t *testing.T, s Spec, pool AccountPool) *Collector {
	t.Helper()
	c, err := New(s, pool, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

type runOut struct {
	items  []collect.RawItem
	cursor string
	err    error
	dur    time.Duration
}

// run menjalankan Collect; onItem (opsional) dipanggil per item (mis. untuk membatalkan ctx).
func run(ctx context.Context, c *Collector, req collect.Request, onItem func(collect.RawItem)) runOut {
	out := make(chan collect.RawItem, 4)
	var r runOut
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for it := range out {
			r.items = append(r.items, it)
			if onItem != nil {
				onItem(it)
			}
		}
	}()
	start := time.Now()
	r.cursor, r.err = c.Collect(ctx, req, out)
	r.dur = time.Since(start)
	close(out)
	wg.Wait()
	return r
}

func kindOf(err error) (collect.ErrKind, bool) {
	var ce *collect.Error
	if errors.As(err, &ce) {
		return ce.Kind, true
	}
	return 0, false
}

func TestTikTokRateLimitUsesAccountCooldown(t *testing.T) {
	settings := spec(t, "exit10")
	settings.Platform = collect.TikTok
	settings.NeedsAccount = true
	settings.AccountCooldown = Duration(15 * time.Minute)
	c := newC(t, settings, nil)
	outcome, err := c.classify(context.Background(), result{exitCode: collect.ExitRateLimited})
	var rate *RateLimitError
	if !errors.As(err, &rate) || rate.Wait != 15*time.Minute || outcome.Status != accounts.StatusCooldown {
		t.Fatalf("rate limit: outcome=%v err=%v", outcome, err)
	}
}

func TestExitCodes(t *testing.T) {
	cases := []struct {
		mode string
		kind collect.ErrKind
		ok   bool
	}{
		{"ok", 0, true},
		{"exit10", collect.ErrRateLimit, false},
		{"exit11", collect.ErrBanned, false},
		{"exit12", collect.ErrPlatformChanged, false},
		{"exit13", collect.ErrPermanent, false},
		{"exit14", collect.ErrEmptyResponse, false},
		{"exit3", collect.ErrRetry, false},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			c := newC(t, spec(t, tc.mode), nil)
			r := run(context.Background(), c, collect.Request{RunID: 1, Query: "banjir", Limit: 10}, nil)
			if tc.ok {
				if r.err != nil || len(r.items) != 3 || r.cursor != "c2" {
					t.Fatalf("ok: err=%v item=%d cursor=%q", r.err, len(r.items), r.cursor)
				}
				return
			}
			k, isCE := kindOf(r.err)
			if !isCE || k != tc.kind {
				t.Fatalf("%s: galat %v (kind %d), mau kind %d", tc.mode, r.err, k, tc.kind)
			}
			if !strings.Contains(r.err.Error(), "galat uji") {
				t.Fatalf("pesan tanpa alasan dari worker: %v", r.err)
			}
			if tc.mode == "exit10" {
				var ra interface{ RetryAfter() time.Duration }
				if !errors.As(r.err, &ra) || ra.RetryAfter() <= 0 {
					t.Fatalf("exit 10 tanpa RetryAfter: %v", r.err)
				}
			}
			if tc.mode == "exit12" {
				if _, _, paused := c.Paused(); !paused {
					t.Fatal("exit 12 mestinya menjeda kanal")
				}
				r2 := run(context.Background(), c, collect.Request{RunID: 2, Query: "banjir"}, nil)
				if k, _ := kindOf(r2.err); k != collect.ErrPlatformChanged || r2.dur > time.Second {
					t.Fatalf("kanal dijeda mestinya langsung ErrPlatformChanged: %v (%s)", r2.err, r2.dur)
				}
			}
		})
	}
}

func TestUTF8DanNormalisasi(t *testing.T) {
	t.Setenv("OPINI_TEST_RAHASIA", "jangan-bocor")
	c := newC(t, spec(t, "utf8", "-n", "2"), nil)
	r := run(context.Background(), c, collect.Request{RunID: 7, Query: "banjir"}, nil)
	if r.err != nil || len(r.items) != 2 {
		t.Fatalf("err=%v item=%d", r.err, len(r.items))
	}
	it := r.items[0]
	if !strings.Contains(it.Text, "ꦗꦮ") || !strings.Contains(it.Text, "🌧️🔥") || !strings.Contains(it.Text, "«uji»") {
		t.Fatalf("UTF-8 rusak: %q", it.Text)
	}
	if strings.ContainsRune(it.Text, '\r') {
		t.Fatal("\\r tidak dipangkas")
	}
	if it.Platform != collect.X || it.Collector != "palsu" || it.MatchType != "keyword_match" || it.CreatedAtPrecision != "exact" {
		t.Fatalf("field wajib: %+v", it)
	}
	if it.Author.Handle == "" || it.Author.Followers != 120 || it.Author.Created != "2019-01-02" {
		t.Fatalf("atribut akun: %+v", it.Author)
	}
	if len(it.Media) != 1 || !strings.HasPrefix(it.Media[0].URL, "https://pbs.twimg.com/media/") {
		t.Fatalf("media: %+v", it.Media)
	}
	var raw map[string]any
	if err := json.Unmarshal(it.Raw, &raw); err != nil {
		t.Fatal(err)
	}
	if raw["pyutf8"] != "1" || raw["opini_env"] != "" {
		t.Fatalf("env worker: pyutf8=%v opini_env=%v", raw["pyutf8"], raw["opini_env"])
	}
	if tmp, _ := raw["tmp_dir"].(string); tmp == "" || raw["temp"] != tmp {
		t.Fatalf("TEMP worker %v ≠ tmp_dir %v", raw["temp"], raw["tmp_dir"])
	}
	if _, err := os.Stat(raw["tmp_dir"].(string)); !os.IsNotExist(err) {
		t.Fatal("tmp run tidak dihapus")
	}

	// worker menulis platform lain / match_type kosong / presisi ngawur → dinormalkan
	c = newC(t, spec(t, "nomatch"), nil)
	r = run(context.Background(), c, collect.Request{RunID: 8, Query: "banjir"}, nil)
	if r.err != nil || len(r.items) != 1 {
		t.Fatalf("err=%v", r.err)
	}
	if it := r.items[0]; it.Platform != collect.X || it.MatchType != "keyword_match" || it.CreatedAtPrecision != "unknown" {
		t.Fatalf("normalisasi: %+v", it)
	}
}

func TestBarisPanjangStderrDerasBarisRusak(t *testing.T) {
	c := newC(t, spec(t, "long"), nil)
	r := run(context.Background(), c, collect.Request{RunID: 1, Query: "q"}, nil)
	if r.err != nil || len(r.items) != 1 || len(r.items[0].Text) < 4_000_000 {
		t.Fatalf("baris panjang: err=%v item=%d", r.err, len(r.items))
	}

	s := spec(t, "stderrflood")
	c = newC(t, s, nil)
	r = run(context.Background(), c, collect.Request{RunID: 2, Query: "q"}, nil)
	if r.err != nil || len(r.items) != 10 {
		t.Fatalf("stderr deras: err=%v item=%d dur=%s", r.err, len(r.items), r.dur)
	}
	logs, _ := filepath.Glob(filepath.Join(s.LogDir, "palsu-run2-*.log"))
	if len(logs) != 1 {
		t.Fatalf("berkas log stderr: %v", logs)
	}
	if st, _ := os.Stat(logs[0]); st == nil || st.Size() < 1_000_000 {
		t.Fatal("stderr tidak dikuras ke log run")
	}

	c = newC(t, spec(t, "badlines"), nil)
	if r = run(context.Background(), c, collect.Request{RunID: 3, Query: "q"}, nil); r.err != nil || len(r.items) != 1 {
		t.Fatalf("baris rusak: err=%v item=%d", r.err, len(r.items))
	}
	c = newC(t, spec(t, "nodone"), nil)
	if r = run(context.Background(), c, collect.Request{RunID: 4, Query: "q"}, nil); len(r.items) != 1 {
		t.Fatalf("nodone item=%d", len(r.items))
	} else if k, _ := kindOf(r.err); k != collect.ErrRetry || r.err == nil {
		t.Fatalf("exit 0 tanpa done mestinya ErrRetry: %v", r.err)
	}
}

func TestStallDanTimeout(t *testing.T) {
	s := spec(t, "stall")
	s.StallTimeout = Duration(time.Second)
	r := run(context.Background(), newC(t, s, nil), collect.Request{RunID: 1, Query: "q"}, nil)
	if k, _ := kindOf(r.err); k != collect.ErrRetry || !strings.Contains(fmt.Sprint(r.err), "diam") || r.dur > 20*time.Second {
		t.Fatalf("stall: %v (%s)", r.err, r.dur)
	}
	s = spec(t, "ignorecancel")
	s.Timeout = Duration(time.Second)
	s.WaitDelay = Duration(time.Second)
	r = run(context.Background(), newC(t, s, nil), collect.Request{RunID: 2, Query: "q"}, nil)
	if k, _ := kindOf(r.err); k != collect.ErrRetry || !strings.Contains(fmt.Sprint(r.err), "batas waktu") || r.dur > 20*time.Second {
		t.Fatalf("timeout: %v (%s)", r.err, r.dur)
	}
}

func TestCancelLewatStdin(t *testing.T) {
	c := newC(t, spec(t, "cancel"), nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := run(ctx, c, collect.Request{RunID: 1, Query: "q"}, func(collect.RawItem) { cancel() })
	if !errors.Is(r.err, context.Canceled) {
		t.Fatalf("cancel: %v", r.err)
	}
	if r.cursor != "dibatalkan" {
		t.Fatalf("worker mestinya keluar rapi setelah cancel (checkpoint), cursor=%q", r.cursor)
	}

	// worker mengabaikan cancel → dimatikan setelah WaitDelay
	c = newC(t, spec(t, "ignorecancel"), nil)
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	r = run(ctx2, c, collect.Request{RunID: 2, Query: "q"}, func(collect.RawItem) { cancel2() })
	if !errors.Is(r.err, context.Canceled) || r.dur > 20*time.Second {
		t.Fatalf("abaikan cancel: %v (%s)", r.err, r.dur)
	}
}

// processAlive memeriksa proses lewat Get-Process (Windows) atau kill -0.
func processAlive(t *testing.T, pid int) bool {
	t.Helper()
	if runtime.GOOS != "windows" {
		return exec.Command("kill", "-0", strconv.Itoa(pid)).Run() == nil
	}
	out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command",
		fmt.Sprintf("if (Get-Process -Id %d -ErrorAction SilentlyContinue) { 'ADA' } else { 'TIDAK' }", pid)).Output()
	if err != nil {
		t.Fatalf("Get-Process: %v", err)
	}
	return strings.TrimSpace(string(out)) == "ADA"
}

func childPID(t *testing.T, items []collect.RawItem) int {
	t.Helper()
	for _, it := range items {
		if p, ok := strings.CutPrefix(it.NativeID, "child-"); ok {
			n, err := strconv.Atoi(p)
			if err == nil {
				return n
			}
		}
	}
	t.Fatal("pid cucu tidak dilaporkan worker")
	return 0
}

func waitDead(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for processAlive(t, pid) {
		if time.Now().After(deadline) {
			_ = exec.Command("taskkill", "/F", "/PID", strconv.Itoa(pid)).Run()
			t.Fatalf("proses cucu %d masih hidup", pid)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func TestJobObjectMembunuhCucu(t *testing.T) {
	// batal: worker + cucu (yang mewarisi pipe stdout) dimatikan lewat Job Object
	c := newC(t, spec(t, "spawn"), nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var pid int
	r := run(ctx, c, collect.Request{RunID: 1, Query: "q"}, func(it collect.RawItem) {
		if strings.HasPrefix(it.NativeID, "child-") {
			pid, _ = strconv.Atoi(strings.TrimPrefix(it.NativeID, "child-"))
			if !processAlive(t, pid) {
				t.Errorf("cucu %d belum hidup?", pid)
			}
			cancel()
		}
	})
	if !errors.Is(r.err, context.Canceled) {
		t.Fatalf("spawn: %v", r.err)
	}
	waitDead(t, childPID(t, r.items))

	// worker selesai normal tetapi meninggalkan cucu yatim yang memegang stdout: runner tidak boleh macet
	// menunggu EOF, dan cucu mati saat job ditutup (KILL_ON_JOB_CLOSE).
	c = newC(t, spec(t, "orphan"), nil)
	r = run(context.Background(), c, collect.Request{RunID: 2, Query: "q"}, nil)
	if r.err != nil || r.dur > 20*time.Second {
		t.Fatalf("orphan: %v (%s)", r.err, r.dur)
	}
	waitDead(t, childPID(t, r.items))
}

// fakePool pool akun di memori.
type fakePool struct {
	mu       sync.Mutex
	accs     []*fakeAcc
	released []string // "label:status"
}

type fakeAcc struct {
	id     int64
	label  string
	secret string
	status string
	leased bool
}

func (p *fakePool) Lease(_ context.Context, _ string, _ time.Duration) (*accounts.Lease, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, a := range p.accs {
		if !a.leased && (a.status == "" || a.status == accounts.StatusAktif) {
			a.leased = true
			return &accounts.Lease{ID: a.id, Label: a.label, Secret: []byte(a.secret), Token: "t" + a.label}, nil
		}
	}
	return nil, accounts.ErrNoAccount
}

func (p *fakePool) Release(_ context.Context, l *accounts.Lease, o accounts.Outcome) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, a := range p.accs {
		if a.id == l.ID {
			a.leased = false
			if o.Status != "" {
				a.status = o.Status
			}
		}
	}
	p.released = append(p.released, l.Label+":"+o.Status)
	return nil
}

func (p *fakePool) NextAvailable(context.Context, string) (time.Time, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, a := range p.accs {
		if a.status == accounts.StatusCooldown {
			return time.Now().Add(time.Minute), true, nil
		}
	}
	return time.Time{}, false, nil
}

func TestAkunLewatStdinDanPindahAkun(t *testing.T) {
	secret := `[{"name":"auth_token","value":"RAHASIA-cookie-123"},{"name":"ct0","value":"abc"}]`
	pool := &fakePool{accs: []*fakeAcc{{id: 1, label: "a1", secret: "sesi-a1-rahasia"}, {id: 2, label: "a2", secret: secret}}}
	s := spec(t, "ok", "-n", "1")
	s.NeedsAccount = true
	c := newC(t, s, pool)
	r := run(context.Background(), c, collect.Request{RunID: 1, Query: "q"}, nil)
	if r.err != nil || len(r.items) != 1 {
		t.Fatalf("err=%v", r.err)
	}
	var raw map[string]any
	_ = json.Unmarshal(r.items[0].Raw, &raw)
	h := sha256.Sum256([]byte("sesi-a1-rahasia"))
	if raw["label"] != "a1" || raw["secret_sha"] != hex.EncodeToString(h[:]) {
		t.Fatalf("sesi akun tidak sampai utuh lewat stdin: %v", raw)
	}
	if raw["env_has_secret"] != false || strings.Contains(fmt.Sprint(raw["args"]), "rahasia") {
		t.Fatal("rahasia bocor ke env/argumen worker")
	}

	// exit 11 dengan akun a1 → a1 checkpoint, run pindah ke a2 dan melanjutkan dari checkpoint terakhir
	pool = &fakePool{accs: []*fakeAcc{{id: 1, label: "a1", secret: "sesi-a1"}, {id: 2, label: "a2", secret: secret}}}
	s = spec(t, "ban-a1")
	s.NeedsAccount = true
	c = newC(t, s, pool)
	r = run(context.Background(), c, collect.Request{RunID: 2, Query: "q"}, nil)
	if r.err != nil || len(r.items) != 2 {
		t.Fatalf("pindah akun: err=%v item=%d", r.err, len(r.items))
	}
	_ = json.Unmarshal(r.items[1].Raw, &raw)
	if raw["label"] != "a2" || raw["cursor_in"] != "setelah-ban0" {
		t.Fatalf("akun kedua/cursor: %v", raw)
	}
	if got := strings.Join(pool.released, ","); got != "a1:checkpoint,a2:aktif" {
		t.Fatalf("hasil akun: %s", got)
	}

	// semua akun diblokir → tidak ada akun → permanen dengan langkah aktivasi
	pool.accs[1].status = accounts.StatusBanned
	r = run(context.Background(), c, collect.Request{RunID: 4, Query: "q"}, nil)
	if k, _ := kindOf(r.err); k != collect.ErrPermanent || !strings.Contains(r.err.Error(), "opini account add --platform x") {
		t.Fatalf("tanpa akun: %v", r.err)
	}
	// akun sedang jeda → rate limit (snooze), bukan "tambahkan akun"
	pool.accs[1].status = accounts.StatusCooldown
	r = run(context.Background(), c, collect.Request{RunID: 5, Query: "q"}, nil)
	var ra interface{ RetryAfter() time.Duration }
	if k, _ := kindOf(r.err); k != collect.ErrRateLimit || !errors.As(r.err, &ra) {
		t.Fatalf("akun jeda: %v", r.err)
	}
	// rahasia tidak muncul di pesan galat
	if strings.Contains(fmt.Sprint(r.err), "RAHASIA") {
		t.Fatal("rahasia di pesan galat")
	}
}

func TestLoadSpecs(t *testing.T) {
	p := filepath.Join(t.TempDir(), "workers.json")
	if err := os.WriteFile(p, []byte(`[{"name":"twscrape","timeout":"2m","args":["-m","x"]},
		{"name":"baru","platform":"kaskus","command":"node","timeout":30}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	specs, err := LoadSpecs(p)
	if err != nil {
		t.Fatal(err)
	}
	var tw, baru *Spec
	for i := range specs {
		switch specs[i].Name {
		case "twscrape":
			tw = &specs[i]
		case "baru":
			baru = &specs[i]
		}
	}
	if tw == nil || time.Duration(tw.Timeout) != 2*time.Minute || tw.Platform != collect.X || !tw.NeedsAccount || tw.Args[0] != "-m" {
		t.Fatalf("override twscrape: %+v", tw)
	}
	if baru == nil || time.Duration(baru.Timeout) != 30*time.Second {
		t.Fatalf("spec baru: %+v", baru)
	}
	if specs, err := LoadSpecs(filepath.Join(t.TempDir(), "tidak-ada.json")); err != nil || len(specs) != len(DefaultSpecs()) {
		t.Fatalf("tanpa berkas: %d %v", len(specs), err)
	}
	for _, s := range DefaultSpecs() {
		if err := s.Validate(); err != nil {
			t.Fatal(err)
		}
		if ChannelCollector[s.Platform] != s.Name {
			t.Fatalf("ChannelCollector %s ≠ %s", s.Platform, s.Name)
		}
	}
}

func TestWorkerEnvMembuangRahasia(t *testing.T) {
	env := workerEnv([]string{"PATH=x", "OPINI_DB_URL=postgres://rahasia", "POSTGRES_PASSWORD=p", "PGPASSWORD=q", "PYTHONUTF8=0"},
		`E:\opini-data\tmp\w`, []string{"EXTRA=1"})
	j := strings.Join(env, ";")
	if strings.Contains(j, "rahasia") || strings.Contains(j, "POSTGRES_PASSWORD") || strings.Contains(j, "PGPASSWORD") ||
		strings.Contains(j, "PYTHONUTF8=0") {
		t.Fatalf("env: %s", j)
	}
	for _, want := range []string{"PYTHONUTF8=1", "PYTHONIOENCODING=utf-8", "PYTHONUNBUFFERED=1", `TEMP=E:\opini-data\tmp\w`, "EXTRA=1", "PATH=x"} {
		if !strings.Contains(j, want) {
			t.Fatalf("env tanpa %s: %s", want, j)
		}
	}
}

func TestRedaksiPotonganCookie(t *testing.T) {
	tok := "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678"
	secret := `[{"name":"auth_token","value":"` + tok + `","domain":".twitter.com"},{"name":"ct0","value":"ffee99887766554433"},{"name":"lang","value":"id"}]`
	r := newRedactor(secret)
	got := r.apply("Cookie: auth_token=" + tok + "; ct0=ffee99887766554433; domain .twitter.com lang id")
	if strings.Contains(got, tok) || strings.Contains(got, "ffee99887766554433") {
		t.Fatalf("potongan rahasia lolos: %s", got)
	}
	if !strings.Contains(got, ".twitter.com") || !strings.Contains(got, "auth_token=[RAHASIA]") {
		t.Fatalf("redaksi berlebihan: %s", got)
	}
	if newRedactor("pendek").apply("pendek") != "pendek" || (*redactor)(nil).apply("x") != "x" {
		t.Fatal("redactor kosong/nil")
	}

	// end-to-end: worker mencetak satu cookie ke stderr dan log error → tidak ada di galat run maupun berkas log
	pool := &fakePool{accs: []*fakeAcc{{id: 1, label: "a1", secret: secret}}}
	s := spec(t, "leak")
	s.NeedsAccount = true
	c := newC(t, s, pool)
	res := run(context.Background(), c, collect.Request{RunID: 1, Query: "q"}, nil)
	if k, _ := kindOf(res.err); k != collect.ErrPermanent {
		t.Fatalf("leak: %v", res.err)
	}
	if strings.Contains(res.err.Error(), tok) || !strings.Contains(res.err.Error(), "[RAHASIA]") {
		t.Fatalf("rahasia di pesan galat: %v", res.err)
	}
	logs, _ := filepath.Glob(filepath.Join(s.LogDir, "*.log"))
	if len(logs) == 0 {
		t.Fatal("berkas log stderr tidak ada")
	}
	for _, f := range logs {
		b, _ := os.ReadFile(f)
		if strings.Contains(string(b), tok) {
			t.Fatalf("rahasia di berkas log %s", f)
		}
	}
}

func TestKonsumenLambatBukanStall(t *testing.T) {
	// ingest lambat menahan kanal out: stdout tidak dibaca, tetapi worker tidak boleh dianggap macet
	// (worker tetap hidup karena pipe stdout penuh, jadi deteksi stall benar-benar diuji)
	s := spec(t, "ok", "-n", "600")
	s.StallTimeout = Duration(time.Second)
	c := newC(t, s, nil)
	first := true
	r := run(context.Background(), c, collect.Request{RunID: 1, Query: "q"}, func(collect.RawItem) {
		if first {
			first = false
			time.Sleep(3 * time.Second)
		}
	})
	if r.err != nil || len(r.items) != 600 {
		t.Fatalf("konsumen lambat: err=%v item=%d", r.err, len(r.items))
	}
}

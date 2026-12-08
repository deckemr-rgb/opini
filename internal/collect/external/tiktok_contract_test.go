package external

// Test kontrak worker TikTok (workers/tiktok, Python, TikTokApi + yt-dlp) terhadap KONSEP §5:
//  1. fixture rekaman testdata/tiktok/*.jsonl (struktur respons TikTok web yang dianonimkan, dihasilkan
//     worker sungguhan dengan klien tiruan) dibaca collect.ReadJSONL dan setiap item divalidasi;
//  2. bila venv E:\opini-data\venv\tiktok ada, worker dijalankan LEWAT RUNNER (Collector + pool akun palsu)
//     dengan klien tiruan (env OPINI_TIKTOK_FAKE lewat Spec.Env) untuk exit 0/10/11/12/13 dan cancel.
//     Tanpa venv → dilewati. Tanpa jaringan, tanpa login.

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

func tiktokRepoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller gagal")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

var (
	tiktokMediaTypes = map[string]bool{"image": true, "video": true, "audio": true, "thumbnail": true}
	tiktokAnonHandle = regexp.MustCompile(`^pengguna_[0-9a-f]{8}$`)
	tiktokPostPath   = regexp.MustCompile(`^/@([^/]+)/(video|photo)/([0-9]+)$`)
)

// validateTikTokItem memeriksa satu item TikTok terhadap kontrak (setelah dibaca ReadJSONL).
func validateTikTokItem(it collect.RawItem) error {
	var errs []error
	add := func(s string) { errs = append(errs, errors.New(s)) }
	u, err := url.Parse(it.URL)
	if err != nil || u.Scheme != "https" || u.Host != "www.tiktok.com" {
		add("url bukan https://www.tiktok.com: " + it.URL)
	} else if m := tiktokPostPath.FindStringSubmatch(u.Path); m == nil || m[3] != it.NativeID || m[1] != it.Author.Handle {
		add("path url tidak cocok @handle/video|photo/native_id: " + u.Path)
	}
	if !strings.HasPrefix(it.URLPublic, "https://www.tiktok.com/@_/") || !strings.HasSuffix(it.URLPublic, "/"+it.NativeID) {
		add("url_public tidak tanpa handle: " + it.URLPublic)
	}
	if it.Author.Handle == "" {
		add("author.handle kosong")
	}
	if it.CreatedAt.IsZero() && it.CreatedAtPrecision != "unknown" {
		add("created_at kosong tetapi presisi bukan unknown")
	}
	if it.CreatedAt.After(time.Now().Add(24 * time.Hour)) {
		add("created_at di masa depan")
	}
	if !validPrecision[it.CreatedAtPrecision] {
		add("created_at_precision tidak sah: " + it.CreatedAtPrecision)
	}
	if !validMatch[it.MatchType] {
		add("match_type tidak sah: " + it.MatchType)
	}
	if it.TextOrigin != "caption" {
		add("text_origin bukan caption: " + it.TextOrigin)
	}
	if len(it.Media) == 0 {
		add("media kosong")
	}
	for _, m := range it.Media {
		mu, err := url.Parse(m.URL)
		if !tiktokMediaTypes[m.Type] || err != nil || !mu.IsAbs() || mu.Scheme != "https" {
			add("media tidak sah: " + m.Type + " " + m.URL)
		}
	}
	if it.ImageURL == "" || !strings.HasPrefix(it.ImageURL, "https://") {
		add("image_url (cover) kosong/tidak absolut")
	}
	for k, v := range it.Metrics {
		if v < 0 || !map[string]bool{"like": true, "comment": true, "share": true, "view": true, "save": true}[k] {
			add("metrik tidak sah: " + k)
		}
	}
	if it.Collector != "tiktokapi" {
		add("collector bukan tiktokapi: " + it.Collector)
	}
	low := strings.ToLower(string(it.Raw))
	for _, bad := range []string{"sessionid", "mstoken", "cookie", "x-bogus"} {
		if strings.Contains(low, bad) {
			add("raw memuat " + bad)
		}
	}
	return errors.Join(errs...)
}

func TestTikTokFixtureContract(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(tiktokRepoRoot(t), "testdata", "tiktok", "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 3 {
		t.Fatalf("butuh ≥3 fixture, ada %d", len(files))
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			var items []collect.RawItem
			st, err := collect.ReadJSONL(strings.NewReader(string(b)), collect.Handlers{OnItem: func(it collect.RawItem) error {
				items = append(items, it)
				return nil
			}})
			if err != nil || st.BadLines != 0 {
				t.Fatalf("ReadJSONL: %v %v", err, st.Errors)
			}
			lines := strings.Split(strings.TrimSpace(string(b)), "\n")
			if !strings.HasPrefix(lines[len(lines)-1], `{"type":"done"`) {
				t.Fatal("baris terakhir bukan done")
			}
			if !st.Done || st.DoneCount != st.Items || st.Items == 0 {
				t.Fatalf("done=%v count=%d items=%d", st.Done, st.DoneCount, st.Items)
			}
			if st.Checkpoints == 0 || st.LastCursor == "" {
				t.Fatal("tidak ada checkpoint")
			}
			seen := map[string]bool{}
			photo, javanese := false, false
			for _, it := range items {
				if err := validateTikTokItem(it); err != nil {
					t.Errorf("%s: %v", it.NativeID, err)
				}
				if seen[it.NativeID] {
					t.Errorf("native_id ganda %s", it.NativeID)
				}
				seen[it.NativeID] = true
				if !tiktokAnonHandle.MatchString(it.Author.Handle) {
					t.Errorf("%s: handle belum dianonimkan (%q)", it.NativeID, it.Author.Handle)
				}
				photo = photo || strings.Contains(it.URL, "/photo/")
				javanese = javanese || strings.Contains(it.Text, "ꦧꦚ꧀ꦗꦶꦂ")
			}
			low := strings.ToLower(string(b))
			if strings.Contains(low, "anon_token") || strings.Contains(low, "0000000000anon") {
				t.Fatal("nilai cookie fixture bocor ke JSONL")
			}
			if filepath.Base(f) == "search_banjir.jsonl" && (!photo || !javanese) {
				t.Errorf("fixture pencarian mestinya memuat post foto (%v) dan aksara Jawa (%v)", photo, javanese)
			}
		})
	}
}

// tiktokSpec spec worker TikTok bawaan dengan klien tiruan; dilewati bila venv belum dipasang.
func tiktokSpec(t *testing.T, mode string) Spec {
	t.Helper()
	root := tiktokRepoRoot(t)
	t.Setenv("OPINI_WORKERS_DIR", filepath.Join(root, "workers"))
	var s Spec
	for _, d := range DefaultSpecs() {
		if d.Name == "tiktokapi" {
			s = d
		}
	}
	if s.Name == "" {
		t.Fatal("spec tiktokapi tidak ada di DefaultSpecs")
	}
	if py := os.Getenv("OPINI_TEST_TIKTOK_PYTHON"); py != "" {
		s.Command = py
	}
	if !s.Installed() {
		t.Skipf("worker TikTok belum terpasang (%s %v): uv sync di workers/tiktok", s.Command, s.Args)
	}
	s.Env = []string{"OPINI_TIKTOK_FAKE=" + filepath.Join(root, "workers", "tiktok", "tests", "fake_client.py"),
		"FAKE_TIKTOK_MODE=" + mode}
	s.Timeout, s.StallTimeout, s.WaitDelay = Duration(60*time.Second), Duration(30*time.Second), Duration(5*time.Second)
	s.TmpDir, s.LogDir = t.TempDir(), t.TempDir()
	return s
}

const tiktokTestSecret = `[{"name":"sessionid","value":"RAHASIA-sesi-tiktok-123","domain":".tiktok.com"},` +
	`{"name":"msToken","value":"RAHASIA-mstoken-456","domain":".tiktok.com"}]`

func TestTikTokBrowserServiceLivesAcrossRunsAndStopsWithOwner(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("sesi Chromium desktop hanya berjalan pada Windows")
	}
	spec := tiktokSpec(t, "ok")
	spec.Env = nil
	service := NewTikTokBrowser(t.TempDir())
	t.Cleanup(service.Close)
	first, err := service.workerEnv(context.Background(), spec, "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.workerEnv(context.Background(), spec, "")
	if err != nil || len(first) != 2 || len(second) != 2 || first[0] != second[0] || first[1] != second[1] {
		t.Fatalf("sesi lokal tidak digunakan kembali: %v", err)
	}
	addr := "127.0.0.1:" + strings.TrimPrefix(first[0], "OPINI_TIKTOK_SESSION_PORT=")
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	service.Close()
	if conn, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		_ = conn.Close()
		t.Fatal("layanan browser masih menerima koneksi setelah worker berhenti")
	}
}

func TestTikTokWorkerLewatRunner(t *testing.T) {
	cases := []struct {
		mode     string
		kind     collect.ErrKind
		ok       bool
		released string
	}{
		{"ok", 0, true, "a1:aktif"},
		{"ratelimit", collect.ErrRateLimit, false, "a1:cooldown"},
		{"captcha", collect.ErrRateLimit, false, "a1:cooldown"},
		{"login", collect.ErrPermanent, false, "a1:checkpoint"}, // satu-satunya akun checkpoint → tidak ada akun lagi
		{"schema", collect.ErrPlatformChanged, false, "a1:"},    // akun tidak disalahkan (status tetap)
		{"nobrowser", collect.ErrPermanent, false, "a1:"},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			s := tiktokSpec(t, tc.mode)
			pool := &fakePool{accs: []*fakeAcc{{id: 1, label: "a1", secret: tiktokTestSecret}}}
			c := newC(t, s, pool)
			r := run(context.Background(), c, collect.Request{RunID: 9, Query: "banjir", Limit: 50}, nil)
			if got := strings.Join(pool.released, ","); !strings.HasPrefix(got, tc.released) {
				t.Errorf("akun dilepas %q, mau awalan %q", got, tc.released)
			}
			if strings.Contains(fmt2(r.err), "RAHASIA") {
				t.Fatal("rahasia di pesan galat")
			}
			logs, _ := filepath.Glob(filepath.Join(s.LogDir, "*"))
			for _, lf := range logs {
				if b, _ := os.ReadFile(lf); strings.Contains(string(b), "RAHASIA") {
					t.Fatalf("rahasia bocor ke log stderr %s", lf)
				}
			}
			if tc.ok {
				if r.err != nil || len(r.items) != 11 || r.cursor == "" {
					t.Fatalf("ok: err=%v item=%d cursor=%q", r.err, len(r.items), r.cursor)
				}
				for _, it := range r.items {
					if it.Platform != collect.TikTok {
						t.Errorf("platform %q", it.Platform)
					}
					if err := validateTikTokItem(it); err != nil {
						t.Errorf("%s: %v", it.NativeID, err)
					}
					if strings.Contains(string(it.Raw), "RAHASIA") {
						t.Fatal("rahasia di raw item")
					}
				}
				return
			}
			if k, isCE := kindOf(r.err); !isCE || k != tc.kind {
				t.Fatalf("%s: galat %v (kind %d), mau kind %d", tc.mode, r.err, k, tc.kind)
			}
			if tc.mode == "schema" {
				if _, _, paused := c.Paused(); !paused {
					t.Fatal("exit 12 mestinya menjeda kanal TikTok")
				}
			}
		})
	}
}

func TestTikTokWorkerCancel(t *testing.T) {
	s := tiktokSpec(t, "slow")
	pool := &fakePool{accs: []*fakeAcc{{id: 1, label: "a1", secret: tiktokTestSecret}}}
	c := newC(t, s, pool)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := run(ctx, c, collect.Request{RunID: 10, Query: "banjir", Limit: 1000}, func(collect.RawItem) { cancel() })
	if len(r.items) == 0 {
		t.Fatalf("tidak ada item sebelum cancel: %v", r.err)
	}
	if r.dur > 20*time.Second {
		t.Fatalf("cancel terlalu lama: %s", r.dur)
	}
	if got := strings.Join(pool.released, ","); got == "" {
		t.Fatal("akun tidak dilepas setelah cancel")
	}
}

func fmt2(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

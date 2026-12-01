package external

// Test kontrak worker Facebook (workers/facebook, facebook-gql-scraper) — KONTRAK-WORKER §7:
//  1. fixture rekaman testdata/facebook/*.jsonl (stdout asli worker atas respons GraphQL anonim yang diurai
//     parser asli pustaka) dibaca lewat collect.ReadJSONL dan setiap item divalidasi;
//  2. bila venv E:\opini-data\venv\facebook ada, worker Python dijalankan LEWAT RUNNER ini (Collector asli,
//     pool akun tiruan) dengan klien tiruan (OPINI_FB_FAKE via Spec.Env) untuk kode exit 0/10/11/12/13 dan
//     dampaknya ke akun. Tanpa venv → dilewati. Tidak ada jaringan/login.

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/accounts"
	"github.com/opini-riset/opini/internal/collect"
)

func fbRepoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller gagal")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func validateFBItem(t *testing.T, name string, it collect.RawItem) {
	t.Helper()
	fail := func(f string, a ...any) { t.Errorf("%s %s: "+f, append([]any{name, it.NativeID}, a...)...) }
	u, err := url.Parse(it.URL)
	if err != nil || u.Scheme != "https" || u.Host != "www.facebook.com" {
		fail("url tidak sah: %s", it.URL)
	}
	if it.URLPublic != it.URL {
		fail("url_public != url")
	}
	if it.NativeID == "" || strings.TrimSpace(it.Text) == "" {
		fail("native_id/text kosong")
	}
	if it.Author.Handle == "" || it.Author.ID == "" || !strings.HasPrefix(it.Author.ID, "9000000000") {
		fail("author tidak lengkap/tidak anonim: %+v", it.Author)
	}
	if it.CreatedAt.IsZero() || it.CreatedAt.After(time.Now().Add(24*time.Hour)) {
		fail("created_at kosong/masa depan")
	}
	if !validPrecision[it.CreatedAtPrecision] || !validMatch[it.MatchType] {
		fail("precision/match_type tidak sah: %q %q", it.CreatedAtPrecision, it.MatchType)
	}
	switch it.MatchType {
	case "reply_context":
		if it.ParentID == "" || u.Query().Get("comment_id") != it.NativeID {
			fail("reply_context tanpa parent_id/url komentar")
		}
	default:
		if it.ParentID != "" {
			fail("post dengan parent_id")
		}
	}
	for _, m := range it.Media {
		mu, err := url.Parse(m.URL)
		if !map[string]bool{"image": true, "video": true, "thumbnail": true}[m.Type] || err != nil || !mu.IsAbs() {
			fail("media tidak sah: %s %s", m.Type, m.URL)
		}
	}
	if it.Collector != "fbgql" {
		fail("collector %q", it.Collector)
	}
	if bytes.Contains(it.Raw, []byte(`"author"`)) || bytes.Contains(it.Raw, []byte("feedback_id")) {
		fail("raw membawa identitas akun/token feedback")
	}
}

func TestFacebookFixtureKontrak(t *testing.T) {
	dir := filepath.Join(fbRepoRoot(t), "testdata", "facebook")
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if len(files) < 4 {
		t.Fatalf("fixture facebook kurang: %v", files)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"c_user", "xs=", "fb_dtsg", "datr", "anonAnonAnonXs", "900000000099"} {
			if bytes.Contains(b, []byte(bad)) {
				t.Fatalf("%s memuat %q (rahasia)", f, bad)
			}
		}
		name := filepath.Base(f)
		seen := map[string]bool{}
		var reply int
		st, err := collect.ReadJSONL(bytes.NewReader(b), collect.Handlers{OnItem: func(it collect.RawItem) error {
			validateFBItem(t, name, it)
			if seen[it.NativeID] {
				t.Errorf("%s: native_id ganda %s", name, it.NativeID)
			}
			seen[it.NativeID] = true
			if it.MatchType == "reply_context" {
				reply++
			}
			return nil
		}})
		if err != nil || st.BadLines > 0 || !st.Done || st.DoneCount != st.Items || st.Items == 0 {
			t.Fatalf("%s: err=%v stats=%+v", name, err, st)
		}
		lines := bytes.Split(bytes.TrimSpace(b), []byte("\n"))
		if !bytes.Contains(lines[len(lines)-1], []byte(`"type":"done"`)) {
			t.Fatalf("%s: baris terakhir bukan done", name)
		}
		switch name {
		case "limit_truncated.jsonl":
			if !st.Truncated || st.LastCursor == "" || st.Items != 2 {
				t.Fatalf("%s: harus truncated 2 item dengan checkpoint: %+v", name, st)
			}
		case "deep_comments.jsonl":
			if reply == 0 {
				t.Fatalf("%s: mode deep tanpa reply_context", name)
			}
		case "search_latest.jsonl":
			if !bytes.ContainsRune(b, 'ꦧ') || !bytes.Contains(b, []byte("🌧️")) {
				t.Fatalf("%s: aksara Jawa/emoji hilang", name)
			}
			if !bytes.Contains(b, []byte(`"type":"video"`)) || !bytes.Contains(b, []byte(`"duration_s":31`)) {
				t.Fatalf("%s: media video/durasi hilang", name)
			}
		case "search_since.jsonl":
			if seen["900100000000007"] {
				t.Fatalf("%s: post sebelum since lolos", name)
			}
		}
	}
}

func fbSpec(t *testing.T, scenario string) Spec {
	t.Helper()
	root := fbRepoRoot(t)
	var s Spec
	for _, d := range DefaultSpecs() {
		if d.Name == "fbgql" {
			s = d
		}
	}
	if s.Name == "" || !s.NeedsAccount || s.Platform != collect.Facebook || s.DateFilter {
		t.Fatalf("spec fbgql bawaan tidak ada/salah: %+v", s)
	}
	if !strings.HasSuffix(s.Args[len(s.Args)-1], filepath.Join("facebook", "facebook.py")) {
		t.Fatalf("spec fbgql tidak menunjuk workers/facebook/facebook.py: %v", s.Args)
	}
	if _, err := os.Stat(s.Command); err != nil {
		t.Skipf("venv facebook belum dipasang (%s) — lihat workers/facebook/README.md", s.Command)
	}
	s.Args = pythonArgs(filepath.Join(root, "workers", "facebook", "facebook.py"))
	s.Env = []string{"OPINI_FB_FAKE=" + filepath.Join(root, "workers", "facebook", "tests", "scenarios", scenario)}
	s.Timeout, s.StallTimeout, s.WaitDelay = Duration(90*time.Second), Duration(60*time.Second), Duration(3*time.Second)
	s.TmpDir, s.LogDir = t.TempDir(), t.TempDir()
	s.AccountRest = 0
	return s
}

const fbSecret = "Cookie: c_user=900000000099; xs=12%3AanonAnonAnonXs%3A2%3A1700000000%3A-1%3A-1; fr=0anonFrAnon"

func TestFacebookWorkerLewatRunner(t *testing.T) {
	pool := func() *fakePool {
		return &fakePool{accs: []*fakeAcc{{id: 1, label: "fb1", secret: fbSecret}, {id: 2, label: "fb2", secret: fbSecret}}}
	}

	// sukses: item lewat normalisasi runner, akun kembali aktif
	p := pool()
	r := run(context.Background(), newC(t, fbSpec(t, "search.json"), p), collect.Request{RunID: 1, Query: "banjir jakarta", Limit: 100}, nil)
	if r.err != nil || len(r.items) != 6 {
		t.Fatalf("ok: err=%v item=%d", r.err, len(r.items))
	}
	for _, it := range r.items {
		if it.Platform != collect.Facebook {
			t.Fatalf("platform %q", it.Platform)
		}
		validateFBItem(t, "runner", it)
	}
	if got := strings.Join(p.released, ","); got != "fb1:aktif" {
		t.Fatalf("akun: %s", got)
	}

	// limit → cursor lanjutan; deep → reply_context
	r = run(context.Background(), newC(t, fbSpec(t, "search.json"), pool()), collect.Request{RunID: 2, Query: "banjir jakarta", Limit: 2}, nil)
	if r.err != nil || len(r.items) != 2 || r.cursor == "" {
		t.Fatalf("limit: err=%v item=%d cursor=%q", r.err, len(r.items), r.cursor)
	}
	r = run(context.Background(), newC(t, fbSpec(t, "deep.json"), pool()), collect.Request{RunID: 3, Query: "banjir jakarta", Limit: 100, Deep: true}, nil)
	if r.err != nil || len(r.items) != 5 {
		t.Fatalf("deep: err=%v item=%d", r.err, len(r.items))
	}

	cases := []struct {
		scen   string
		kind   collect.ErrKind
		status string
	}{
		{"ratelimit.json", collect.ErrRateLimit, accounts.StatusCooldown},
		// exit 11 → akun checkpoint, runner pindah ke fb2 (juga 11) → pool habis → permanen "tambahkan akun"
		{"checkpoint.json", collect.ErrPermanent, accounts.StatusCheckpoint},
		{"schema.json", collect.ErrPlatformChanged, ""},
	}
	for _, c := range cases {
		p := pool()
		r := run(context.Background(), newC(t, fbSpec(t, c.scen), p), collect.Request{RunID: 4, Query: "banjir jakarta", Limit: 100}, nil)
		if k, ok := kindOf(r.err); !ok || k != c.kind {
			t.Fatalf("%s: err=%v kind=%v", c.scen, r.err, k)
		}
		if c.status != "" && !strings.HasPrefix(strings.Join(p.released, ","), "fb1:"+c.status) {
			t.Fatalf("%s: status akun %v", c.scen, p.released)
		}
		if c.scen == "checkpoint.json" && strings.Join(p.released, ",") != "fb1:checkpoint,fb2:checkpoint" {
			t.Fatalf("pindah akun: %v", p.released)
		}
		for _, bad := range []string{"900000000099", "anonAnonAnonXs", "0anonFrAnon"} {
			if strings.Contains(r.err.Error(), bad) {
				t.Fatalf("%s: rahasia di pesan galat", c.scen)
			}
		}
	}

	// halaman login di tengah run (halaman 2) → exit 11 → pindah ke fb2 dan lanjut dari checkpoint → sukses
	p = pool()
	r = run(context.Background(), newC(t, fbSpec(t, "loginpage.json"), p), collect.Request{RunID: 6, Query: "banjir jakarta", Limit: 100}, nil)
	if r.err != nil || strings.Join(p.released, ",") != "fb1:checkpoint,fb2:aktif" {
		t.Fatalf("pindah akun + lanjut checkpoint: err=%v akun=%v", r.err, p.released)
	}
	ids := map[string]bool{}
	for _, it := range r.items {
		ids[it.NativeID] = true
	}
	if !ids["900100000000001"] || !ids["900100000000006"] || !ids["900100000000007"] {
		t.Fatalf("item halaman 1 (akun lama) + halaman 2 (akun baru) harus ada: %v", ids)
	}

	// query tidak sah → permanen (13)
	r = run(context.Background(), newC(t, fbSpec(t, "search.json"), pool()), collect.Request{RunID: 5, Query: "!!!"}, nil)
	if k, _ := kindOf(r.err); k != collect.ErrPermanent {
		t.Fatalf("input buruk: %v", r.err)
	}
}

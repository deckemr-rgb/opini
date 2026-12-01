package external

// Test kontrak worker Instagram (workers/instagram, instagrapi) — KONTRAK-WORKER §7:
//  1. fixture rekaman testdata/instagram/*.jsonl (stdout asli worker atas respons anonim) dibaca lewat
//     collect.ReadJSONL dan setiap item divalidasi;
//  2. bila venv E:\opini-data\venv\instagram ada, worker Python dijalankan LEWAT RUNNER ini (Collector asli,
//     pool akun tiruan) dengan klien instagrapi tiruan (OPINI_IG_FAKE via Spec.Env) untuk kode exit
//     0/10/11/12/13 dan dampaknya ke akun. Tanpa venv → dilewati. Tidak ada jaringan/login.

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

func igRepoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller gagal")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func validateIGItem(t *testing.T, name string, it collect.RawItem) {
	t.Helper()
	fail := func(f string, a ...any) { t.Errorf("%s %s: "+f, append([]any{name, it.NativeID}, a...)...) }
	u, err := url.Parse(it.URL)
	if err != nil || u.Scheme != "https" || u.Host != "www.instagram.com" || !strings.HasPrefix(u.Path, "/p/") {
		fail("url tidak sah: %s", it.URL)
	}
	if it.URLPublic != it.URL {
		fail("url_public != url")
	}
	if it.Author.Handle == "" || !strings.HasPrefix(it.Author.Handle, "akun_ig_") {
		fail("author.handle kosong/tidak anonim: %q", it.Author.Handle)
	}
	if it.CreatedAt.IsZero() || it.CreatedAt.After(time.Now().Add(24*time.Hour)) {
		fail("created_at kosong/masa depan")
	}
	if !validPrecision[it.CreatedAtPrecision] || !validMatch[it.MatchType] {
		fail("precision/match_type tidak sah: %q %q", it.CreatedAtPrecision, it.MatchType)
	}
	switch it.MatchType {
	case "reply_context":
		if it.ParentID == "" || !strings.Contains(u.Path, "/c/") {
			fail("reply_context tanpa parent_id/url komentar")
		}
	default:
		if it.ParentID != "" || it.TextOrigin != "caption" {
			fail("post: parent_id/text_origin salah")
		}
	}
	for _, m := range it.Media {
		mu, err := url.Parse(m.URL)
		if !map[string]bool{"image": true, "video": true, "thumbnail": true}[m.Type] || err != nil || !mu.IsAbs() {
			fail("media tidak sah: %s %s", m.Type, m.URL)
		}
	}
	if it.Collector != "instagrapi" {
		fail("collector %q", it.Collector)
	}
	if bytes.Contains(it.Raw, []byte("akun_ig_")) || bytes.Contains(it.Raw, []byte(`"user"`)) {
		fail("raw membawa identitas akun")
	}
}

func TestInstagramFixtureKontrak(t *testing.T) {
	dir := filepath.Join(igRepoRoot(t), "testdata", "instagram")
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if len(files) < 3 {
		t.Fatalf("fixture instagram kurang: %v", files)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"sessionid", "AYanon", "IGT:", "csrftoken", "Bearer"} {
			if bytes.Contains(b, []byte(bad)) {
				t.Fatalf("%s memuat %q (rahasia)", f, bad)
			}
		}
		name := filepath.Base(f)
		seen := map[string]bool{}
		var reply int
		st, err := collect.ReadJSONL(bytes.NewReader(b), collect.Handlers{OnItem: func(it collect.RawItem) error {
			validateIGItem(t, name, it)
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
			if !st.Truncated || st.LastCursor == "" {
				t.Fatalf("%s: harus truncated dengan checkpoint", name)
			}
		case "hashtag_deep.jsonl":
			if reply == 0 {
				t.Fatalf("%s: mode deep tanpa reply_context", name)
			}
		}
		if !bytes.ContainsRune(b, 'ꦧ') && name == "hashtag_recent.jsonl" {
			t.Fatalf("%s: aksara Jawa hilang", name)
		}
	}
}

func igSpec(t *testing.T, scenario string) Spec {
	t.Helper()
	root := igRepoRoot(t)
	var s Spec
	for _, d := range DefaultSpecs() {
		if d.Name == "instagrapi" {
			s = d
		}
	}
	if s.Name == "" || !s.NeedsAccount || s.Platform != collect.Instagram {
		t.Fatalf("spec instagrapi bawaan tidak ada/salah: %+v", s)
	}
	if !strings.HasSuffix(s.Args[len(s.Args)-1], filepath.Join("instagram", "instagram.py")) {
		t.Fatalf("spec instagrapi tidak menunjuk workers/instagram/instagram.py: %v", s.Args)
	}
	if _, err := os.Stat(s.Command); err != nil {
		t.Skipf("venv instagram belum dipasang (%s) — lihat workers/instagram/README.md", s.Command)
	}
	s.Args = pythonArgs(filepath.Join(root, "workers", "instagram", "instagram.py"))
	s.Env = []string{"OPINI_IG_FAKE=" + filepath.Join(root, "workers", "instagram", "tests", "scenarios", scenario)}
	s.Timeout, s.StallTimeout, s.WaitDelay = Duration(90*time.Second), Duration(60*time.Second), Duration(3*time.Second)
	s.TmpDir, s.LogDir = t.TempDir(), t.TempDir()
	s.AccountRest = 0
	return s
}

const igSecret = "Cookie: sessionid=1234567890%3AanonAnonAnon%3A12%3AAYanonAnonAnon; csrftoken=anonCsrfAnon1"

func TestInstagramWorkerLewatRunner(t *testing.T) {
	pool := func() *fakePool {
		return &fakePool{accs: []*fakeAcc{{id: 1, label: "ig1", secret: igSecret}, {id: 2, label: "ig2", secret: igSecret}}}
	}

	// sukses: item lewat normalisasi runner, akun kembali aktif
	p := pool()
	r := run(context.Background(), newC(t, igSpec(t, "hashtag.json"), p), collect.Request{RunID: 1, Query: "#banjirjakarta", Limit: 100}, nil)
	if r.err != nil || len(r.items) != 5 {
		t.Fatalf("ok: err=%v item=%d", r.err, len(r.items))
	}
	for _, it := range r.items {
		if it.Platform != collect.Instagram {
			t.Fatalf("platform %q", it.Platform)
		}
		validateIGItem(t, "runner", it)
	}
	if got := strings.Join(p.released, ","); got != "ig1:aktif" {
		t.Fatalf("akun: %s", got)
	}

	// kata kunci → reels + hashtag gabungan, limit → cursor lanjutan
	r = run(context.Background(), newC(t, igSpec(t, "reels.json"), pool()), collect.Request{RunID: 2, Query: "banjir jakarta", Limit: 2}, nil)
	if r.err != nil || len(r.items) != 2 || r.cursor == "" {
		t.Fatalf("limit: err=%v item=%d cursor=%q", r.err, len(r.items), r.cursor)
	}

	cases := []struct {
		scen   string
		kind   collect.ErrKind
		status string
	}{
		{"ratelimit.json", collect.ErrRateLimit, accounts.StatusCooldown},
		// exit 11 → akun checkpoint, runner pindah ke ig2 (juga 11) → pool habis → permanen "tambahkan akun"
		{"checkpoint.json", collect.ErrPermanent, accounts.StatusCheckpoint},
		{"schema.json", collect.ErrPlatformChanged, ""},
	}
	for _, c := range cases {
		p := pool()
		r := run(context.Background(), newC(t, igSpec(t, c.scen), p), collect.Request{RunID: 3, Query: "#banjirjakarta", Limit: 10}, nil)
		if k, ok := kindOf(r.err); !ok || k != c.kind {
			t.Fatalf("%s: err=%v kind=%v", c.scen, r.err, k)
		}
		if c.status != "" && !strings.HasPrefix(strings.Join(p.released, ","), "ig1:"+c.status) {
			t.Fatalf("%s: status akun %v", c.scen, p.released)
		}
		if c.scen == "checkpoint.json" && strings.Join(p.released, ",") != "ig1:checkpoint,ig2:checkpoint" {
			t.Fatalf("pindah akun: %v", p.released)
		}
		if strings.Contains(r.err.Error(), "AYanon") || strings.Contains(r.err.Error(), "sessionid=") {
			t.Fatalf("%s: rahasia di pesan galat", c.scen)
		}
	}

	// query tidak sah → permanen (13)
	r = run(context.Background(), newC(t, igSpec(t, "hashtag.json"), pool()), collect.Request{RunID: 4, Query: "#!!"}, nil)
	if k, _ := kindOf(r.err); k != collect.ErrPermanent {
		t.Fatalf("input buruk: %v", r.err)
	}
}

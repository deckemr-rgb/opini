package external_test

// Test kontrak worker Play Store (workers/playstore, Node) terhadap skema JSONL KONSEP §5:
//  1. fixture rekaman nyata testdata/playstore/*.jsonl dibaca lewat collect.ReadJSONL dan setiap item
//     divalidasi (field wajib, enum, URL, anonimisasi);
//  2. bila `node` tersedia, worker dijalankan dengan klien gplay palsu (OPINI_GPLAY_MODULE) untuk kode
//     keluar 0/10/12/13 dan UTF-8 (emoji + aksara Jawa). Tanpa node → dilewati (t.Skip).

import (
	"bytes"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller gagal")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

var (
	playMatch     = map[string]bool{"keyword_match": true, "reply_context": true, "weak_match": true}
	playPrecision = map[string]bool{"exact": true, "relative": true, "day": true, "unknown": true}
	playMedia     = map[string]bool{"image": true, "video": true, "audio": true, "thumbnail": true}
	anonHandle    = regexp.MustCompile(`^pengulas_[0-9a-f]{10}$`)
)

// validatePlayItem memeriksa satu item Play Store terhadap kontrak.
func validatePlayItem(it collect.RawItem) error {
	var errs []error
	if it.Platform != collect.PlayStore {
		errs = append(errs, errors.New("platform bukan playstore: "+it.Platform))
	}
	u, err := url.Parse(it.URL)
	if err != nil || u.Scheme != "https" || u.Host != "play.google.com" || u.Query().Get("id") == "" ||
		u.Query().Get("reviewId") != it.NativeID {
		errs = append(errs, errors.New("url ulasan tidak sah: "+it.URL))
	}
	if it.URLPublic != it.URL {
		errs = append(errs, errors.New("url_public harus sama dengan url (tanpa handle)"))
	}
	if it.CreatedAt.IsZero() || it.CreatedAt.After(time.Now().Add(24*time.Hour)) {
		errs = append(errs, errors.New("created_at kosong/di masa depan"))
	}
	if !playPrecision[it.CreatedAtPrecision] {
		errs = append(errs, errors.New("created_at_precision tidak sah: "+it.CreatedAtPrecision))
	}
	if !playMatch[it.MatchType] {
		errs = append(errs, errors.New("match_type tidak sah: "+it.MatchType))
	}
	if it.Author.Handle == "" {
		errs = append(errs, errors.New("author.handle kosong"))
	}
	if r, ok := it.Metrics["rating_x10"]; !ok || r < 10 || r > 50 {
		errs = append(errs, errors.New("metrics.rating_x10 di luar 10..50"))
	}
	for _, m := range it.Media {
		if !playMedia[m.Type] || !strings.HasPrefix(m.URL, "https://") {
			errs = append(errs, errors.New("media tidak sah: "+m.Type+" "+m.URL))
		}
	}
	if it.Collector != "gplay" {
		errs = append(errs, errors.New("collector bukan gplay: "+it.Collector))
	}
	return errors.Join(errs...)
}

func TestPlayStoreFixtureContract(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(repoRoot(t), "testdata", "playstore", "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 2 {
		t.Fatalf("butuh ≥2 fixture, ada %d", len(files))
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			fh, err := os.Open(f)
			if err != nil {
				t.Fatal(err)
			}
			defer fh.Close()
			var items []collect.RawItem
			st, err := collect.ReadJSONL(fh, collect.Handlers{OnItem: func(it collect.RawItem) error {
				items = append(items, it)
				return nil
			}})
			if err != nil {
				t.Fatalf("ReadJSONL: %v", err)
			}
			if st.BadLines != 0 {
				t.Fatalf("baris rusak: %v", st.Errors)
			}
			if !st.Done || st.DoneCount != st.Items {
				t.Fatalf("done=%v count=%d items=%d", st.Done, st.DoneCount, st.Items)
			}
			if st.Items == 0 || st.Items > 50 {
				t.Fatalf("jumlah item %d di luar 1..50", st.Items)
			}
			if st.Checkpoints == 0 || st.LastCursor == "" {
				t.Fatal("tidak ada checkpoint")
			}
			seen := map[string]bool{}
			for _, it := range items {
				if err := validatePlayItem(it); err != nil {
					t.Errorf("%s: %v", it.NativeID, err)
				}
				if seen[it.NativeID] {
					t.Errorf("native_id ganda %s", it.NativeID)
				}
				seen[it.NativeID] = true
				if !anonHandle.MatchString(it.Author.Handle) || it.Author.AvatarURL != "" {
					t.Errorf("%s: pengulas belum dianonimkan (%q)", it.NativeID, it.Author.Handle)
				}
				if it.Lang != "id" {
					t.Errorf("%s: lang %q", it.NativeID, it.Lang)
				}
			}
		})
	}
}

// runPlayWorker menjalankan worker Node dengan klien palsu; mengembalikan exit code dan item.
func runPlayWorker(t *testing.T, node, stdin, mode string) (int, []collect.RawItem, collect.Stats) {
	t.Helper()
	dir := filepath.Join(repoRoot(t), "workers", "playstore")
	cmd := exec.Command(node, filepath.Join(dir, "playstore.mjs"))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"OPINI_GPLAY_MODULE="+filepath.Join(dir, "test", "fake-gplay.mjs"),
		"OPINI_PAUSE_MS=0", "FAKE_GPLAY_MODE="+mode)
	cmd.Stdin = strings.NewReader(stdin)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("jalankan worker: %v", err)
	}
	var items []collect.RawItem
	st, rerr := collect.ReadJSONL(&out, collect.Handlers{OnItem: func(it collect.RawItem) error {
		items = append(items, it)
		return nil
	}})
	if rerr != nil || st.BadLines != 0 {
		t.Fatalf("stdout worker tidak sesuai kontrak: %v %v (stderr: %s)", rerr, st.Errors, stderr.String())
	}
	return code, items, st
}

func TestPlayStoreWorkerExitCodes(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node tidak ada di PATH")
	}
	if _, err := os.Stat(filepath.Join(repoRoot(t), "workers", "playstore", "node_modules", "google-play-scraper")); err != nil {
		t.Skip("node_modules belum dipasang (npm ci di workers/playstore)")
	}
	wire := `{"type":"request","contract":1,"platform":"playstore","collector":"gplay","run_id":1,"query":"bpjs","since":"2026-11-30T00:00:00Z","limit":8,"tmp_dir":"x"}` + "\r\n"

	code, items, st := runPlayWorker(t, node, wire, "ok")
	if code != collect.ExitOK || len(items) != 8 || !st.Done || st.DoneCount != 8 || !st.Truncated {
		t.Fatalf("ok: code=%d items=%d done=%v count=%d trunc=%v", code, len(items), st.Done, st.DoneCount, st.Truncated)
	}
	utf := false
	for _, it := range items {
		if err := validatePlayItem(it); err != nil {
			t.Errorf("item %s: %v", it.NativeID, err)
		}
		if strings.Contains(it.Text, "😭") && strings.Contains(it.Text, "ꦲꦏ꧀ꦱꦫ") {
			utf = true
		}
	}
	if !utf {
		t.Error("teks UTF-8 (emoji + aksara Jawa) tidak utuh")
	}

	cases := []struct {
		name, stdin, mode string
		want              int
	}{
		{"rate-limit", wire, "429", collect.ExitRateLimited},
		{"platform-berubah", wire, "parse", collect.ExitPlatform},
		{"json-rusak", "bukan json\n", "ok", collect.ExitBadInput},
		{"query-kosong", `{"type":"request","contract":1,"query":""}` + "\n", "ok", collect.ExitBadInput},
		{"stdin-kosong", "", "ok", collect.ExitBadInput},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, _, _ := runPlayWorker(t, node, c.stdin, c.mode)
			if code != c.want {
				t.Fatalf("exit %d, mau %d", code, c.want)
			}
		})
	}
}

package external

// Test kontrak worker X (workers/x, twscrape) terhadap kontrak JSONL v1 (docs/KONTRAK-WORKER.md):
//  1. fixture rekaman testdata/x/*.jsonl (respons SearchTimeline asli pustaka yang dianonimkan, diputar ulang
//     lewat worker) dibaca dengan validator runner collect.ReadJSONL dan setiap item diperiksa;
//  2. bila venv E:\opini-data\venv\x ada, worker Python dijalankan LEWAT RUNNER (Collector + pool akun palsu)
//     dalam mode replay (XWORKER_REPLAY, tanpa jaringan/akun nyata) untuk kode exit 0/10/11/12/13 & lainnya.
//     Tanpa venv → dilewati (t.Skip).

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/accounts"
	"github.com/opini-riset/opini/internal/collect"
)

func xRepoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller gagal")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

var (
	xAnonHandle = regexp.MustCompile(`^akun_[0-9a-f]{8}$`)
	xDigits     = regexp.MustCompile(`^[0-9]{5,20}$`)
	xMetricKeys = map[string]bool{"like": true, "comment": true, "share": true, "view": true, "quote": true, "save": true}
	xMediaTypes = map[string]bool{"image": true, "video": true, "thumbnail": true}
)

// validateXItem memeriksa satu item X terhadap kontrak (field wajib, enum, URL absolut, atribut akun).
func validateXItem(it collect.RawItem) error {
	var errs []error
	if !xDigits.MatchString(it.NativeID) {
		errs = append(errs, errors.New("native_id bukan ID numerik: "+it.NativeID))
	}
	if it.URL != "https://x.com/i/status/"+it.NativeID || it.URLPublic != it.URL {
		errs = append(errs, errors.New("url bukan URL kanonik per ID: "+it.URL))
	}
	if it.Author.Handle == "" || !xDigits.MatchString(it.Author.ID) {
		errs = append(errs, errors.New("author.handle/id kosong"))
	}
	if it.Author.URL != "https://x.com/"+it.Author.Handle {
		errs = append(errs, errors.New("author.url tidak cocok: "+it.Author.URL))
	}
	if it.Author.Created == "" {
		errs = append(errs, errors.New("author.created (atribut akun) kosong"))
	}
	if strings.TrimSpace(it.Text) == "" {
		errs = append(errs, errors.New("text kosong"))
	}
	if it.CreatedAt.IsZero() || it.CreatedAt.Location() != time.UTC && it.CreatedAt.UTC() != it.CreatedAt {
		errs = append(errs, errors.New("created_at kosong/bukan UTC"))
	}
	if it.CreatedAtPrecision != "exact" {
		errs = append(errs, errors.New("created_at_precision mestinya exact: "+it.CreatedAtPrecision))
	}
	if it.MatchType != "keyword_match" {
		errs = append(errs, errors.New("match_type tidak sah: "+it.MatchType))
	}
	for k := range it.Metrics {
		if !xMetricKeys[k] {
			errs = append(errs, errors.New("kunci metrics tak dikenal: "+k))
		}
	}
	if _, ok := it.Metrics["like"]; !ok {
		errs = append(errs, errors.New("metrics.like tidak ada"))
	}
	for _, m := range it.Media {
		u, err := url.Parse(m.URL)
		if !xMediaTypes[m.Type] || err != nil || u.Scheme != "https" || u.Host == "" {
			errs = append(errs, errors.New("media tidak sah: "+m.Type+" "+m.URL))
		}
	}
	if it.ImageURL != "" && !strings.HasPrefix(it.ImageURL, "https://") {
		errs = append(errs, errors.New("image_url tidak absolut: "+it.ImageURL))
	}
	if it.Collector != "twscrape" {
		errs = append(errs, errors.New("collector bukan twscrape: "+it.Collector))
	}
	if it.Lang != "id" {
		errs = append(errs, errors.New("lang mestinya id (X 'in' dinormalkan): "+it.Lang))
	}
	return errors.Join(errs...)
}

func readXJSONL(t *testing.T, path string) ([]collect.RawItem, collect.Stats) {
	t.Helper()
	fh, err := os.Open(path)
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
	return items, st
}

func TestXFixtureContract(t *testing.T) {
	want := map[string]struct {
		items     int
		truncated bool
		cps       int
	}{
		"banjir_latest.jsonl": {30, true, 1}, // limit di tengah halaman 2 → hanya checkpoint halaman 1
		"rentang_top.jsonl":   {11, false, 1},
	}
	files, err := filepath.Glob(filepath.Join(xRepoRoot(t), "testdata", "x", "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(want) {
		t.Fatalf("fixture X: ada %d, mau %d", len(files), len(want))
	}
	for _, f := range files {
		name := filepath.Base(f)
		t.Run(name, func(t *testing.T) {
			items, st := readXJSONL(t, f)
			w := want[name]
			if st.BadLines != 0 {
				t.Fatalf("baris rusak: %v", st.Errors)
			}
			if !st.Done || st.DoneCount != st.Items || st.Items != w.items || st.Truncated != w.truncated {
				t.Fatalf("done=%v count=%d items=%d truncated=%v", st.Done, st.DoneCount, st.Items, st.Truncated)
			}
			if st.Checkpoints != w.cps || st.LastCursor == "" {
				t.Fatalf("checkpoint %d (mau %d), cursor %q", st.Checkpoints, w.cps, st.LastCursor)
			}
			seen := map[string]bool{}
			video, jawa := false, false
			for _, it := range items {
				if err := validateXItem(it); err != nil {
					t.Errorf("%s: %v", it.NativeID, err)
				}
				if seen[it.NativeID] {
					t.Errorf("native_id ganda %s", it.NativeID)
				}
				seen[it.NativeID] = true
				if !xAnonHandle.MatchString(it.Author.Handle) || !strings.HasPrefix(it.Author.Name, "Nama Anon ") {
					t.Errorf("%s: penulis belum dianonimkan (%q)", it.NativeID, it.Author.Handle)
				}
				for _, m := range it.Media {
					if m.Type == "video" {
						video = video || it.DurationS > 0
					}
				}
				jawa = jawa || strings.Contains(it.Text, "ꦱꦸꦒꦼꦁ")
				var raw map[string]any
				if err := json.Unmarshal(it.Raw, &raw); err != nil || raw["id"] != it.NativeID {
					t.Errorf("%s: raw tidak sah: %v", it.NativeID, err)
				}
			}
			if name == "banjir_latest.jsonl" && (!video || !jawa) {
				t.Errorf("fixture mestinya memuat video (durasi) dan aksara Jawa: video=%v jawa=%v", video, jawa)
			}
			if name == "rentang_top.jsonl" {
				lo, hi := time.Date(2026, 10, 24, 6, 0, 0, 0, time.UTC), time.Date(2026, 10, 24, 18, 0, 0, 0, time.UTC)
				for _, it := range items {
					if it.CreatedAt.Before(lo) || !it.CreatedAt.Before(hi) {
						t.Errorf("%s di luar rentang: %s", it.NativeID, it.CreatedAt)
					}
				}
			}
		})
	}
}

// xSpec spec runner untuk worker X asli (venv bawaan) dalam mode replay.
func xSpec(t *testing.T, scenario map[string]any) Spec {
	t.Helper()
	root := xRepoRoot(t)
	t.Setenv("OPINI_WORKERS_DIR", filepath.Join(root, "workers"))
	var s Spec
	for _, d := range DefaultSpecs() {
		if d.Name == "twscrape" {
			s = d
		}
	}
	if s.Name == "" {
		t.Fatal("spec twscrape tidak ada di DefaultSpecs")
	}
	if want := filepath.Join(root, "workers", "x", "x.py"); !strings.Contains(strings.Join(s.Args, " "), want) {
		t.Fatalf("spec twscrape tidak menunjuk %s: %v", want, s.Args)
	}
	if !s.Installed() {
		t.Skipf("worker X belum terpasang (venv %s; jalankan `uv sync` di workers/x)", s.Command)
	}
	s.Timeout, s.StallTimeout, s.WaitDelay = Duration(90*time.Second), Duration(60*time.Second), Duration(5*time.Second)
	s.TmpDir, s.LogDir = t.TempDir(), t.TempDir()
	if scenario != nil {
		data := filepath.Join(root, "workers", "x", "tests", "data")
		var pages []string
		for _, p := range scenario["pages"].([]string) {
			pages = append(pages, filepath.Join(data, p))
		}
		scenario["pages"] = pages
		b, _ := json.Marshal(scenario)
		sc := filepath.Join(t.TempDir(), "skenario.json")
		if err := os.WriteFile(sc, b, 0o600); err != nil {
			t.Fatal(err)
		}
		s.Env = append(s.Env, "XWORKER_REPLAY="+sc)
	}
	return s
}

const xCookie = `[{"name":"auth_token","value":"RAHASIA-TOKEN-UJI-0123456789","domain":".x.com"},{"name":"ct0","value":"ct0uji","domain":".x.com"}]`

func xPool(n int) *fakePool {
	p := &fakePool{}
	for i := 1; i <= n; i++ {
		p.accs = append(p.accs, &fakeAcc{id: int64(i), label: "a" + string(rune('0'+i)), secret: xCookie})
	}
	return p
}

func TestXWorkerLewatRunner(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	ctx := context.Background()

	t.Run("ok", func(t *testing.T) {
		pool := xPool(1)
		c := newC(t, xSpec(t, map[string]any{"pages": []string{"search_p1.json", "search_p2.json"}}), pool)
		r := run(ctx, c, collect.Request{RunID: 1, Query: "banjir jakarta", SortMode: "latest", Limit: 30,
			Since: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}, nil)
		if r.err != nil || len(r.items) != 30 || r.cursor == "" {
			t.Fatalf("err=%v item=%d cursor=%q", r.err, len(r.items), r.cursor)
		}
		for _, it := range r.items {
			if err := validateXItem(it); err != nil {
				t.Errorf("%s: %v", it.NativeID, err)
			}
			if it.Platform != collect.X {
				t.Errorf("platform %q", it.Platform)
			}
		}
		if len(pool.released) != 1 || pool.released[0] != "a1:"+accounts.StatusAktif {
			t.Fatalf("akun tidak dilepas aktif: %v", pool.released)
		}
	})

	t.Run("rate-limit", func(t *testing.T) {
		pool := xPool(1)
		c := newC(t, xSpec(t, map[string]any{"pages": []string{"search_p1.json"}, "error": "rate_limit", "after": 1}), pool)
		r := run(ctx, c, collect.Request{RunID: 2, Query: "banjir", Limit: 100}, nil)
		if k, _ := kindOf(r.err); k != collect.ErrRateLimit {
			t.Fatalf("mau ErrRateLimit: %v", r.err)
		}
		if len(r.items) != 20 {
			t.Fatalf("item sebelum rate limit mestinya tetap tersimpan: %d", len(r.items))
		}
		if pool.accs[0].status != accounts.StatusCooldown {
			t.Fatalf("akun mestinya cooldown: %q", pool.accs[0].status)
		}
	})

	t.Run("akun-diblokir-pindah-akun", func(t *testing.T) {
		pool := xPool(2)
		c := newC(t, xSpec(t, map[string]any{"pages": []string{"search_p1.json"}, "error": "banned"}), pool)
		r := run(ctx, c, collect.Request{RunID: 3, Query: "banjir"}, nil)
		// Exit 11 → akun checkpoint, run pindah ke akun berikutnya; setelah semua akun habis runner melapor
		// kanal belum punya akun aktif.
		if r.err == nil || len(pool.released) != 2 {
			t.Fatalf("mau gagal setelah 2 akun: %v %v", r.err, pool.released)
		}
		for _, a := range pool.accs {
			if a.status != accounts.StatusCheckpoint {
				t.Fatalf("akun %s mestinya checkpoint (pindah akun): %q %v", a.label, a.status, pool.released)
			}
		}
		if strings.Contains(r.err.Error(), "RAHASIA") {
			t.Fatal("rahasia bocor ke pesan galat")
		}
	})

	for _, tc := range []struct{ mode string }{{"features"}, {"xclid"}} {
		t.Run("platform-berubah-"+tc.mode, func(t *testing.T) {
			c := newC(t, xSpec(t, map[string]any{"pages": []string{"search_p1.json"}, "error": tc.mode}), xPool(1))
			r := run(ctx, c, collect.Request{RunID: 4, Query: "banjir"}, nil)
			if k, _ := kindOf(r.err); k != collect.ErrPlatformChanged {
				t.Fatalf("mau ErrPlatformChanged: %v", r.err)
			}
			if _, _, paused := c.Paused(); !paused {
				t.Fatal("exit 12 mestinya menjeda kanal")
			}
		})
	}

	t.Run("crash-boleh-diulang", func(t *testing.T) {
		c := newC(t, xSpec(t, map[string]any{"pages": []string{"search_p1.json"}, "error": "crash"}), xPool(1))
		r := run(ctx, c, collect.Request{RunID: 5, Query: "banjir"}, nil)
		if k, ok := kindOf(r.err); !ok || k != collect.ErrRetry {
			t.Fatalf("mau ErrRetry: %v", r.err)
		}
	})

	t.Run("input-buruk", func(t *testing.T) {
		c := newC(t, xSpec(t, map[string]any{"pages": []string{"search_p1.json"}}), xPool(1))
		r := run(ctx, c, collect.Request{RunID: 6, Query: strings.Repeat("banjir ", 100)}, nil)
		if k, _ := kindOf(r.err); k != collect.ErrPermanent {
			t.Fatalf("mau ErrPermanent: %v", r.err)
		}
	})

	t.Run("sesi-tanpa-ct0-tanpa-jaringan", func(t *testing.T) {
		pool := &fakePool{accs: []*fakeAcc{{id: 1, label: "a1", secret: "auth_token=RAHASIA-SESI-RUSAK"}}}
		s := xSpec(t, nil)
		c := newC(t, s, pool)
		r := run(ctx, c, collect.Request{RunID: 7, Query: "banjir"}, nil)
		if r.err == nil || strings.Contains(r.err.Error(), "RAHASIA") || pool.accs[0].status != accounts.StatusCheckpoint {
			t.Fatalf("sesi rusak mestinya exit 11 (akun checkpoint) tanpa rahasia: %v %v", r.err, pool.released)
		}
		logs, _ := filepath.Glob(filepath.Join(s.LogDir, "*"))
		for _, l := range logs {
			if b, _ := os.ReadFile(l); strings.Contains(string(b), "RAHASIA") {
				t.Fatalf("rahasia tertulis di log %s", l)
			}
		}
	})
}

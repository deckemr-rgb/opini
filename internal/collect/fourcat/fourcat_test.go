package fourcat

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

var update = flag.Bool("update", false, "tulis ulang golden testdata/import/*.jsonl")

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller gagal")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

var (
	okPlatforms  = map[string]bool{collect.X: true, collect.TikTok: true, collect.Instagram: true, collect.Threads: true}
	okPrecision  = map[string]bool{"exact": true, "relative": true, "day": true, "unknown": true}
	okMatch      = map[string]bool{"keyword_match": true, "reply_context": true}
	okMetricKeys = map[string]bool{"like": true, "comment": true, "share": true, "view": true, "quote": true, "save": true, "rating_x10": true}
	okMediaTypes = map[string]bool{"image": true, "video": true, "audio": true, "thumbnail": true}
)

func absHTTP(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http")
}

// validateItem memeriksa satu item terhadap kontrak JSONL v1 (docs/KONTRAK-WORKER.md §3.1).
func validateItem(it collect.RawItem) error {
	var errs []error
	if it.NativeID == "" {
		errs = append(errs, errors.New("native_id kosong"))
	}
	if !absHTTP(it.URL) {
		errs = append(errs, fmt.Errorf("url tidak absolut: %q", it.URL))
	}
	if it.URLPublic != "" && !absHTTP(it.URLPublic) {
		errs = append(errs, fmt.Errorf("url_public tidak absolut: %q", it.URLPublic))
	}
	if !okPlatforms[it.Platform] {
		errs = append(errs, fmt.Errorf("platform %q", it.Platform))
	}
	if it.Author.Handle == "" {
		errs = append(errs, errors.New("author.handle kosong"))
	}
	if strings.Contains(it.URLPublic, it.Author.Handle) && it.Author.Handle != "" {
		errs = append(errs, fmt.Errorf("url_public memuat handle: %s", it.URLPublic))
	}
	if !okPrecision[it.CreatedAtPrecision] {
		errs = append(errs, fmt.Errorf("created_at_precision %q", it.CreatedAtPrecision))
	}
	if it.CreatedAtPrecision != "unknown" && (it.CreatedAt.IsZero() || it.CreatedAt.Location() != time.UTC) {
		errs = append(errs, fmt.Errorf("created_at bukan UTC: %v", it.CreatedAt))
	}
	if !okMatch[it.MatchType] {
		errs = append(errs, fmt.Errorf("match_type %q", it.MatchType))
	}
	if it.MatchType == "reply_context" && it.ParentID == "" {
		errs = append(errs, errors.New("reply_context tanpa parent_id"))
	}
	for k, v := range it.Metrics {
		if !okMetricKeys[k] || v < 0 {
			errs = append(errs, fmt.Errorf("metrics %s=%d", k, v))
		}
	}
	for _, m := range it.Media {
		if !okMediaTypes[m.Type] || !absHTTP(m.URL) {
			errs = append(errs, fmt.Errorf("media %s %q", m.Type, m.URL))
		}
	}
	if it.ImageURL != "" && !absHTTP(it.ImageURL) {
		errs = append(errs, fmt.Errorf("image_url %q", it.ImageURL))
	}
	if it.Author.AvatarURL != "" && !absHTTP(it.Author.AvatarURL) {
		errs = append(errs, fmt.Errorf("avatar_url %q", it.Author.AvatarURL))
	}
	if it.Author.Created != "" {
		if _, err := time.Parse(time.RFC3339, it.Author.Created); err != nil {
			errs = append(errs, fmt.Errorf("author.created %q", it.Author.Created))
		}
	}
	if it.Collector != "4cat" && it.Collector != "zeeschuimer" {
		errs = append(errs, fmt.Errorf("collector %q", it.Collector))
	}
	// metadata Zeeschuimer yang bisa memuat identitas peneliti/akun tidak boleh ikut ke raw
	for _, bad := range []string{"user_agent", "source_platform_url", "source_url", "nav_index"} {
		if bytes.Contains(it.Raw, []byte(bad)) {
			errs = append(errs, fmt.Errorf("raw memuat %s", bad))
		}
	}
	return errors.Join(errs...)
}

type fixtureWant struct {
	items, bad, ads int
	unsupported     map[string]int
	perPlatform     map[string]int
}

var fixtures = map[string]fixtureWant{
	"zeeschuimer/x.ndjson":               {items: 4, perPlatform: map[string]int{"x": 4}},
	"zeeschuimer/tiktok.ndjson":          {items: 2, perPlatform: map[string]int{"tiktok": 2}},
	"zeeschuimer/tiktok-comments.ndjson": {items: 2, perPlatform: map[string]int{"tiktok": 2}},
	"zeeschuimer/instagram.ndjson":       {items: 3, ads: 1, perPlatform: map[string]int{"instagram": 3}},
	"zeeschuimer/threads.ndjson":         {items: 1, perPlatform: map[string]int{"threads": 1}},
	"zeeschuimer/campuran-rusak.ndjson": {items: 1, bad: 2, unsupported: map[string]int{"9gag.com": 1, "linkedin.com": 1},
		perPlatform: map[string]int{"x": 1}},
	"4cat/zeeschuimer-import.ndjson": {items: 8, perPlatform: map[string]int{"tiktok": 3, "x": 2, "instagram": 2, "threads": 1}},
	"4cat/raw-tanpa-meta.ndjson":     {items: 2, perPlatform: map[string]int{"x": 1, "instagram": 1}},
	"4cat/mapped.ndjson":             {items: 2, bad: 1, perPlatform: map[string]int{"x": 2}},
}

// TestFixtureKontrak: setiap fixture dipetakan, ditulis sebagai JSONL kontrak, lalu dibaca ulang dengan
// validator runner (collect.ReadJSONL) dan diperiksa per item; keluaran dibandingkan dengan golden.
func TestFixtureKontrak(t *testing.T) {
	root := repoRoot(t)
	for name, want := range fixtures {
		t.Run(name, func(t *testing.T) {
			f, err := os.Open(filepath.Join(root, "testdata", filepath.FromSlash(name)))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			var buf bytes.Buffer
			cw := NewContractWriter(&buf)
			st, err := Read(f, Options{Format: Auto}, cw.Item)
			if err != nil {
				t.Fatal(err)
			}
			if err := cw.Done(false); err != nil {
				t.Fatal(err)
			}
			if st.Items != want.items || st.Bad != want.bad || st.Ads != want.ads {
				t.Fatalf("stats item=%d rusak=%d iklan=%d, mau %d/%d/%d; galat: %v", st.Items, st.Bad, st.Ads,
					want.items, want.bad, want.ads, st.Errors)
			}
			if fmt.Sprint(st.Unsupported) != fmt.Sprint(nonNil(want.unsupported)) {
				t.Errorf("tidak didukung %v, mau %v", st.Unsupported, want.unsupported)
			}
			if fmt.Sprint(st.PerPlatform) != fmt.Sprint(want.perPlatform) {
				t.Errorf("per platform %v, mau %v", st.PerPlatform, want.perPlatform)
			}

			// validator kontrak runner
			var items []collect.RawItem
			rs, err := collect.ReadJSONL(bytes.NewReader(buf.Bytes()), collect.Handlers{OnItem: func(it collect.RawItem) error {
				items = append(items, it)
				return nil
			}})
			if err != nil {
				t.Fatal(err)
			}
			if rs.BadLines != 0 || !rs.Done || rs.DoneCount != want.items || rs.Items != want.items {
				t.Fatalf("ReadJSONL: %+v", rs)
			}
			for _, it := range items {
				if err := validateItem(it); err != nil {
					t.Errorf("item %s/%s: %v", it.Platform, it.NativeID, err)
				}
			}

			golden := filepath.Join(root, "testdata", "import", strings.NewReplacer("/", "_", ".ndjson", ".jsonl").Replace(name))
			if *update {
				if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(golden, buf.Bytes(), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			g, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("golden %s: %v (jalankan dengan -update)", golden, err)
			}
			g = bytes.ReplaceAll(g, []byte("\r\n"), []byte("\n"))
			if !bytes.Equal(g, buf.Bytes()) {
				t.Errorf("keluaran berbeda dari golden %s (jalankan -update bila disengaja)\n--- dapat:\n%s", golden, buf.String())
			}
		})
	}
}

func nonNil(m map[string]int) map[string]int {
	if m == nil {
		return map[string]int{}
	}
	return m
}

func mapFile(t *testing.T, name string) map[string]collect.RawItem {
	t.Helper()
	f, err := os.Open(filepath.Join(repoRoot(t), "testdata", filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out := map[string]collect.RawItem{}
	if _, err := Read(f, Options{}, func(it Item) error { out[it.NativeID] = it; return nil }); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPemetaanX(t *testing.T) {
	m := mapFile(t, "zeeschuimer/x.ndjson")
	a := m["1864000000000000001"]
	if a.Text != "Banjir lagi di Kemang 🌧️ ꦧꦚ꧀ꦗꦶꦂ #banjirjakarta" || a.Lang != "id" || a.Metrics["view"] != 900 ||
		a.Author.Followers != 120 || a.Author.Created != "2019-01-02T03:04:05Z" ||
		!a.CreatedAt.Equal(time.Date(2026, 11, 30, 8, 12, 0, 0, time.UTC)) {
		t.Errorf("post dasar: %+v", a)
	}
	if b := m["1864000000000000002"]; b.ParentID != "1864000000000000001" || len(b.Media) != 1 || b.Media[0].Type != "image" {
		t.Errorf("balasan + foto: %+v", b)
	}
	c := m["1864000000000000003"] // TweetWithVisibilityResults + note_tweet + video
	if !strings.HasPrefix(c.Text, "Teks panjang lebih dari 280") || c.Author.Handle != "akun_0b9e44aa" || c.Author.Followers != 4500 {
		t.Errorf("note_tweet/user lama: %q %+v", c.Text, c.Author)
	}
	var vid string
	for _, md := range c.Media {
		if md.Type == "video" {
			vid = md.URL
		}
	}
	if !strings.Contains(vid, "1280x720") || c.DurationS != 31 || c.ImageURL == "" {
		t.Errorf("video bitrate tertinggi: %q dur=%d img=%q", vid, c.DurationS, c.ImageURL)
	}
	if d := m["1864000000000000004"]; !strings.HasPrefix(d.Text, "RT @akun_7f3a2c1d: Banjir lagi di Kemang") || d.Lang != "" {
		t.Errorf("retweet: %q lang=%q", d.Text, d.Lang)
	}
}

func TestPemetaanTikTokDanKomentar(t *testing.T) {
	m := mapFile(t, "zeeschuimer/tiktok.ndjson")
	v := m["7440000000000000001"]
	if v.DurationS != 31 || v.Metrics["view"] != 52000 || v.Metrics["save"] != 77 || v.URLPublic != "https://www.tiktok.com/@_/video/7440000000000000001" {
		t.Errorf("video: %+v", v)
	}
	p := m["7440000000000000002"]
	if p.Metrics["like"] != 1500 || !strings.Contains(p.URL, "/photo/") || len(p.Media) < 2 {
		t.Errorf("foto (statsV2 teks): %+v", p)
	}
	c := mapFile(t, "zeeschuimer/tiktok-comments.ndjson")
	top, rep := c["c7440000000000009001"], c["c7440000000000009002"]
	if top.ParentID != "7440000000000000001" || top.MatchType != "reply_context" || top.TextOrigin != "comment" {
		t.Errorf("komentar: %+v", top)
	}
	if rep.ParentID != "c7440000000000009001" {
		t.Errorf("balasan komentar parent %q", rep.ParentID)
	}
	// baris map_item 4CAT tiktok_comments (id = cid, thread_id = aweme_id): native_id sama dengan jalur Zeeschuimer
	g, err := MapLine([]byte(`{"id":"7440000000000009001","thread_id":"7440000000000000001","body":"komentar","author":"akun_x",`+
		`"timestamp":"2026-11-30 08:00:00","post_url":"https://www.tiktok.com/@akun_x/video/7440000000000000001"}`), Options{Format: FourCAT})
	if err != nil || g.NativeID != "c7440000000000009001" || g.ParentID != "7440000000000000001" || g.TextOrigin != "comment" {
		t.Errorf("komentar 4CAT mapped: %+v %v", g, err)
	}
}

func TestPemetaanInstagram(t *testing.T) {
	m := mapFile(t, "zeeschuimer/instagram.ndjson")
	if len(m) != 3 {
		t.Fatalf("mau 3 item (iklan dilewati), dapat %d", len(m))
	}
	for id, it := range m {
		if it.URL != it.URLPublic || !strings.HasPrefix(it.URL, "https://www.instagram.com/p/") {
			t.Errorf("%s url %q", id, it.URL)
		}
	}
	// item grid tanpa taken_at & tanpa user: waktu dari ID media, penulis dari owner
	var grid collect.RawItem
	for _, it := range m {
		if strings.Contains(it.URL, "AnonCode04") {
			grid = it
		}
	}
	if !grid.CreatedAt.Equal(time.Date(2026, 11, 26, 6, 15, 0, 0, time.UTC)) || grid.Author.Handle != "akun_5e6f7a8b" {
		t.Errorf("grid: %v %+v", grid.CreatedAt, grid.Author)
	}
}

func TestFormatKetat(t *testing.T) {
	line := []byte(`{"id":"1","body":"x","timestamp":"2026-11-30 01:02:03","link":"https://x.com/a/status/1","author":"a"}`)
	if _, err := MapLine(line, Options{Format: Zeeschuimer}); err == nil {
		t.Error("baris 4CAT harus ditolak --format zeeschuimer")
	}
	if it, err := MapLine(line, Options{Format: FourCAT}); err != nil || it.Platform != "x" || it.CreatedAtPrecision != "day" {
		t.Errorf("4cat generik: %+v %v", it, err)
	}
	noURL := []byte(`{"id":"9","body":"x","timestamp":"2026-11-30 01:02:03","url":"https://contoh.id/a","author":"a"}`)
	if _, err := MapLine(noURL, Options{}); err == nil {
		t.Error("platform tak tertebak harus galat")
	}
	if it, err := MapLine(noURL, Options{Platform: collect.News}); err != nil || it.Platform != collect.News {
		t.Errorf("--platform news: %+v %v", it, err)
	}
	for _, s := range []string{"4cat", "zeeschuimer", "auto", ""} {
		if _, err := ParseFormat(s); err != nil {
			t.Error(s, err)
		}
	}
	if _, err := ParseFormat("csv"); err == nil {
		t.Error("format csv harus ditolak")
	}
}

func TestBarisPanjangDanBOM(t *testing.T) {
	old := MaxLine
	MaxLine = 1 << 10
	defer func() { MaxLine = old }()
	long := `{"x":"` + strings.Repeat("a", 4<<10) + `"}`
	in := "\xef\xbb\xbf" + `{"id":"1","body":"ok","unix_timestamp":1764500000,"link":"https://x.com/a/status/1","author":"a"}` + "\r\n" +
		long + "\n\n" + `{"id":"2","body":"ok","unix_timestamp":1764500000,"link":"https://x.com/a/status/2","author":"a"}`
	st, err := Read(strings.NewReader(in), Options{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st.Items != 2 || st.Bad != 1 || st.Lines != 3 || !strings.Contains(st.Errors[0], "baris 2") {
		t.Errorf("%+v", st)
	}
}

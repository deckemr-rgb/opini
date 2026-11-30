package youtube

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

const fixture = "../../../testdata/youtube/ytsearch20_banjir_jakarta.json"

func TestBuildArgs(t *testing.T) {
	got := strings.Join(BuildArgs("  banjir   jakarta ", 0), "|")
	if got != "ytsearch20:banjir jakarta|--flat-playlist|-J|--no-warnings" {
		t.Fatalf("args = %s", got)
	}
	if a := BuildArgs("x", 500)[0]; a != "ytsearch100:x" {
		t.Fatalf("maks 100: %s", a)
	}
}

func TestParseFixture(t *testing.T) {
	b, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	items, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 20 {
		t.Fatalf("jumlah = %d", len(items))
	}
	it := items[0]
	if it.NativeID != "Gm8OTGW3-QU" || it.URL != "https://www.youtube.com/watch?v=Gm8OTGW3-QU" || it.Platform != collect.YouTube || it.Collector != "ytdlp" {
		t.Fatalf("mapping salah: %+v", it)
	}
	if it.Author.Handle != "UC-d3NDAskbQLtVUr-iwMaHw" || it.Author.Name != "Alex Xa Gokil News" {
		t.Fatalf("author: %+v", it.Author)
	}
	if it.Metrics["view"] != 239783 || it.DurationS != 1878 {
		t.Fatalf("metrics/durasi: %v %d", it.Metrics, it.DurationS)
	}
	if !strings.HasPrefix(it.ImageURL, "https://i.ytimg.com/vi/Gm8OTGW3-QU/") || !strings.Contains(it.Text, "\n\n") {
		t.Fatalf("thumb/text: %s | %q", it.ImageURL, it.Text)
	}
	if !it.CreatedAt.IsZero() || it.CreatedAtPrecision != "unknown" {
		t.Fatalf("flat-playlist tanpa tanggal harus unknown: %v %s", it.CreatedAt, it.CreatedAtPrecision)
	}
	// Thumbnail 720 lebar dilewati → pilih 360.
	if strings.Contains(it.ImageURL, "CNAFEJQD") {
		t.Fatalf("thumbnail > 480 terpilih: %s", it.ImageURL)
	}
}

func TestParseTimestampShortsAndFallbackThumb(t *testing.T) {
	js := `{"entries":[
	 {"id":"abc","url":"https://www.youtube.com/shorts/abc","title":"S","timestamp":1764500000,"thumbnails":[]},
	 {"id":"def","title":"V","release_timestamp":1764400000.0,"uploader_id":"@u","uploader":"U","thumbnails":[{"url":"https://i.ytimg.com/vi/def/x.jpg","width":480,"height":270}]},
	 {"title":"tanpa id"}]}`
	items, err := Parse([]byte(js))
	if err != nil || len(items) != 2 {
		t.Fatalf("%v %d", err, len(items))
	}
	if !strings.Contains(string(items[0].Raw), `"vertical":true`) || !strings.Contains(string(items[0].Raw), `"kind":"short"`) {
		t.Fatalf("shorts tidak ditandai: %s", items[0].Raw)
	}
	if items[0].ImageURL != "https://i.ytimg.com/vi/abc/hqdefault.jpg" || items[0].CreatedAtPrecision != "exact" || items[0].CreatedAt.Unix() != 1764500000 {
		t.Fatalf("item0: %+v", items[0])
	}
	if items[1].Author.Handle != "@u" || items[1].ImageURL != "https://i.ytimg.com/vi/def/x.jpg" || items[1].CreatedAt.Unix() != 1764400000 {
		t.Fatalf("item1: %+v", items[1])
	}
	if _, err := Parse([]byte("bukan json")); err == nil {
		t.Fatal("harus galat")
	}
}

func TestFilterByDate(t *testing.T) {
	d := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	items := []collect.RawItem{{NativeID: "lama", CreatedAt: d.AddDate(0, 0, -30)}, {NativeID: "baru", CreatedAt: d}, {NativeID: "nodate"}}
	got := FilterByDate(items, d.AddDate(0, 0, -7), time.Time{})
	if len(got) != 2 || got[0].NativeID != "baru" || got[1].NativeID != "nodate" {
		t.Fatalf("%+v", got)
	}
}

// TestHelperProcess berperan sebagai yt-dlp palsu saat dipanggil dengan GO_WANT_HELPER_PROCESS=1.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	args := os.Args
	for i, a := range args {
		if a == "--" {
			args = args[i+1:]
			break
		}
	}
	if os.Getenv("PYTHONUTF8") != "1" || os.Getenv("PYTHONIOENCODING") != "utf-8" || os.Getenv("TEMP") == "" {
		fmt.Fprint(os.Stderr, "env salah")
		os.Exit(3)
	}
	switch os.Getenv("HELPER_MODE") {
	case "429":
		fmt.Fprint(os.Stderr, "ERROR: HTTP Error 429: Too Many Requests")
		os.Exit(1)
	}
	if len(args) < 2 || !strings.HasPrefix(args[0], "ytsearch") || args[1] != "--flat-playlist" {
		fmt.Fprintf(os.Stderr, "argumen salah: %q", args)
		os.Exit(2)
	}
	b, _ := os.ReadFile(fixture)
	_, _ = os.Stdout.Write(b)
	os.Exit(0)
}

func helperRunner(mode string) Runner {
	return func(ctx context.Context, bin string, args, env []string) ([]byte, []byte, error) {
		cs := append([]string{"-test.run=TestHelperProcess", "--"}, args...)
		env = append(env, "GO_WANT_HELPER_PROCESS=1", "HELPER_MODE="+mode)
		return execRunner(ctx, os.Args[0], cs, env)
	}
}

func TestCollectWithFakeYtDlp(t *testing.T) {
	y := &YtDlp{Bin: "yt-dlp-palsu", TempDir: t.TempDir(), Run: helperRunner("ok")}
	out := make(chan collect.RawItem, 50)
	if _, err := y.Collect(context.Background(), collect.Request{Query: "banjir jakarta", Limit: 5}, out); err != nil {
		t.Fatal(err)
	}
	close(out)
	if len(out) != 5 {
		t.Fatalf("limit: %d", len(out))
	}
	y.Run = helperRunner("429")
	_, err := y.Collect(context.Background(), collect.Request{Query: "x"}, make(chan collect.RawItem, 1))
	var ce *collect.Error
	if !errors.As(err, &ce) || ce.Kind != collect.ErrRateLimit {
		t.Fatalf("err = %v", err)
	}
	if y.Capabilities().DateFilter {
		t.Fatal("DateFilter harus false")
	}
}

func TestExecRunnerNotFound(t *testing.T) {
	y := &YtDlp{Bin: `E:\tidak\ada\yt-dlp.exe`, TempDir: t.TempDir()}
	_, err := y.Collect(context.Background(), collect.Request{Query: "x"}, make(chan collect.RawItem, 1))
	var ce *collect.Error
	if !errors.As(err, &ce) || !errors.Is(err, exec.ErrNotFound) && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v", err)
	}
}

func TestResolveBinEnv(t *testing.T) {
	t.Setenv("OPINI_YTDLP", `E:\custom\yt-dlp.exe`)
	if ResolveBin() != `E:\custom\yt-dlp.exe` {
		t.Fatal("env OPINI_YTDLP diabaikan")
	}
}

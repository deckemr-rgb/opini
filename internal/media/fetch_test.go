package media

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeYt meniru yt-dlp/ffmpeg: menulis berkas ke folder dari argumen -o (atau keluaran ffmpeg).
type fakeYt struct {
	info   map[string]any
	subs   map[string]string // kode bahasa → isi vtt
	audio  bool
	stderr string
	calls  [][]string
}

func (f *fakeYt) run(_ context.Context, bin string, args, _ []string) ([]byte, []byte, error) {
	f.calls = append(f.calls, append([]string{bin}, args...))
	if f.stderr != "" {
		return nil, []byte(f.stderr), errors.New("exit status 1")
	}
	if strings.Contains(bin, "ffmpeg") {
		out := args[len(args)-1]
		wav := append([]byte("RIFF"), make([]byte, 100)...)
		return nil, nil, os.WriteFile(out, wav, 0o644)
	}
	o := args[slices.Index(args, "-o")+1]
	dir := filepath.Dir(o)
	if slices.Contains(args, "--skip-download") {
		b, _ := json.Marshal(f.info)
		if err := os.WriteFile(filepath.Join(dir, "v.info.json"), b, 0o644); err != nil {
			return nil, nil, err
		}
		for l, s := range f.subs {
			if err := os.WriteFile(filepath.Join(dir, "v."+l+".vtt"), []byte(s), 0o644); err != nil {
				return nil, nil, err
			}
		}
		return nil, nil, nil
	}
	if f.audio {
		return nil, nil, os.WriteFile(filepath.Join(dir, "a.opus"), []byte("opus"), 0o644)
	}
	return nil, nil, nil
}

const vttHalo = "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nhalo\n"

func TestProbeMemilihSubtitle(t *testing.T) {
	cases := []struct {
		name   string
		info   map[string]any
		subs   []string
		ok     bool
		source string
		lang   string
	}{
		{"manual menang", map[string]any{"subtitles": map[string]any{"id": []any{}},
			"automatic_captions": map[string]any{"id-orig": []any{}, "id": []any{}}, "language": "id"},
			[]string{"id", "id-orig"}, true, SourceSubtitleManual, "id"},
		{"otomatis asli", map[string]any{"automatic_captions": map[string]any{"id-orig": []any{}, "id": []any{}}},
			[]string{"id", "id-orig"}, true, SourceSubtitleAuto, "id-orig"},
		{"otomatis id video indonesia", map[string]any{"automatic_captions": map[string]any{"id": []any{}}, "language": "id"},
			[]string{"id"}, true, SourceSubtitleAuto, "id"},
		{"terjemahan mesin ditolak", map[string]any{"automatic_captions": map[string]any{"id": []any{}, "en-orig": []any{}}, "language": "en"},
			[]string{"id"}, false, "", ""},
		{"tiktok ind-ID manual", map[string]any{"subtitles": map[string]any{"ind-ID": []any{}}},
			[]string{"ind-ID"}, true, SourceSubtitleManual, "ind-ID"},
		{"tanpa subtitle", map[string]any{"duration": 300.0}, nil, false, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fy := &fakeYt{info: c.info, subs: map[string]string{}}
			for _, l := range c.subs {
				fy.subs[l] = vttHalo
			}
			f := &Fetcher{YtDlp: "yt-dlp", Run: fy.run}
			_, sub, ok, err := f.Probe(context.Background(), "https://www.youtube.com/watch?v=abc", t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if ok != c.ok || sub.Source != c.source || sub.Lang != c.lang {
				t.Fatalf("got ok=%v %+v", ok, sub)
			}
			if ok && !strings.HasSuffix(sub.Path, "v."+c.lang+".vtt") {
				t.Fatalf("path %s", sub.Path)
			}
			args := fy.calls[0]
			// tanpa unduh video; URL setelah "--" (tidak bisa dibaca sebagai opsi)
			if !slices.Contains(args, "--skip-download") || args[len(args)-2] != "--" {
				t.Fatalf("argumen probe: %v", args)
			}
		})
	}
}

func TestProbeGalat(t *testing.T) {
	fy := &fakeYt{stderr: "WARNING: x\nERROR: [youtube] abc: Private video. Sign in if you've been granted access"}
	f := &Fetcher{YtDlp: "yt-dlp", Run: fy.run}
	_, _, _, err := f.Probe(context.Background(), "u", t.TempDir())
	if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "ERROR: [youtube]") {
		t.Fatalf("privat → %v", err)
	}
	fy = &fakeYt{stderr: "ERROR: HTTP Error 429: Too Many Requests"}
	f.Run = fy.run
	_, _, _, err = f.Probe(context.Background(), "u", t.TempDir())
	if err == nil || errors.Is(err, ErrUnavailable) {
		t.Fatalf("429 mestinya galat sementara: %v", err)
	}
}

func TestDownloadAudio(t *testing.T) {
	fy := &fakeYt{audio: true}
	f := &Fetcher{YtDlp: "yt-dlp", FFmpeg: `E:\ff\ffmpeg.exe`, Run: fy.run}
	dir := t.TempDir()
	wav, err := f.DownloadAudio(context.Background(), "https://www.youtube.com/watch?v=abc", dir, 1200)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(wav) != "audio.wav" {
		t.Fatal(wav)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.opus")); !os.IsNotExist(err) {
		t.Fatal("audio asli mestinya dihapus setelah konversi")
	}
	yt, ff := fy.calls[0], fy.calls[1]
	for _, want := range []string{"-x", "--match-filter", "duration <= 1200", "--ffmpeg-location"} {
		if !slices.Contains(yt, want) {
			t.Fatalf("argumen yt-dlp tanpa %q: %v", want, yt)
		}
	}
	if slices.Contains(yt, "--skip-download") {
		t.Fatal("unduh audio tidak boleh skip-download")
	}
	j := strings.Join(ff, " ")
	if !strings.Contains(j, "-ac 1 -ar 16000 -c:a pcm_s16le") {
		t.Fatalf("argumen ffmpeg: %s", j)
	}
	// match-filter menolak (tidak ada berkas audio) → ErrUnavailable
	fy2 := &fakeYt{}
	f.Run = fy2.run
	if _, err := f.DownloadAudio(context.Background(), "u", t.TempDir(), 60); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("tanpa audio → %v", err)
	}
}

func TestIsIndoDanLive(t *testing.T) {
	for _, c := range []string{"id", "ID", "id-orig", "id-ID", "ind-ID", "in"} {
		if !IsIndo(c) {
			t.Fatal(c)
		}
	}
	for _, c := range []string{"", "en", "ja", "ind2", "jv"} {
		if IsIndo(c) {
			t.Fatal(c)
		}
	}
	if !(Info{LiveStatus: "is_upcoming"}).Live() || (Info{LiveStatus: "was_live"}).Live() {
		t.Fatal("live")
	}
}

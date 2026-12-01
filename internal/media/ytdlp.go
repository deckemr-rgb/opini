package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Sumber transkrip (kolom transcripts.source).
const (
	SourceSubtitleManual = "subtitle_manual"
	SourceSubtitleAuto   = "subtitle_auto"
	SourceWhisper        = "whisper"
)

// SubLangs bahasa subtitle yang diminta ke yt-dlp: Indonesia (YouTube "id", caption otomatis asli
// "id-orig"; TikTok "ind-ID"/"id-ID").
var SubLangs = []string{"id", "id-orig", "id-ID", "in", "ind-ID", "ind"}

// Runner menjalankan biner dengan argumen & env, mengembalikan stdout/stderr. Bisa diganti di test.
type Runner func(ctx context.Context, bin string, args, env []string) (stdout, stderr []byte, err error)

// ExecRunner menjalankan proses sungguhan (tanpa shell).
func ExecRunner(ctx context.Context, bin string, args, env []string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	return out.Bytes(), errb.Bytes(), err
}

// ErrUnavailable: video tidak bisa diambil secara permanen (privat, dihapus, siaran langsung, tanpa audio).
var ErrUnavailable = errors.New("video tidak tersedia")

// Info subset info.json yt-dlp yang dipakai.
type Info struct {
	ID                string                     `json:"id"`
	Duration          float64                    `json:"duration"`
	Language          string                     `json:"language"`
	LiveStatus        string                     `json:"live_status"`
	IsLive            bool                       `json:"is_live"`
	Subtitles         map[string]json.RawMessage `json:"subtitles"`
	AutomaticCaptions map[string]json.RawMessage `json:"automatic_captions"`
}

// Live true bila siaran langsung sedang/akan berlangsung (tidak ada rekaman utuh).
func (i Info) Live() bool {
	return i.IsLive || i.LiveStatus == "is_live" || i.LiveStatus == "is_upcoming"
}

// IsIndo true bila kode bahasa subtitle adalah bahasa Indonesia (id, id-ID, id-orig, in, ind, ind-ID).
func IsIndo(code string) bool {
	c := strings.ToLower(strings.TrimSpace(code))
	for _, p := range []string{"id", "in", "ind"} {
		if c == p || strings.HasPrefix(c, p+"-") || strings.HasPrefix(c, p+"_") {
			return true
		}
	}
	return false
}

// Subtitle hasil pemilihan subtitle.
type Subtitle struct {
	Source string // SourceSubtitleManual | SourceSubtitleAuto
	Lang   string // kode bahasa trek (mis. "id", "id-orig")
	Path   string
}

// ChooseSubtitle memilih berkas subtitle terbaik dari hasil yt-dlp:
//  1. subtitle manual berbahasa Indonesia;
//  2. caption otomatis bahasa asli ("id-orig"), atau "id" bila bahasa video memang Indonesia —
//     caption otomatis "id" untuk video berbahasa lain adalah TERJEMAHAN mesin, jadi ditolak.
//
// files = peta kode bahasa → path berkas .vtt yang benar-benar ada.
func ChooseSubtitle(info Info, files map[string]string) (Subtitle, bool) {
	langs := make([]string, 0, len(files))
	for l := range files {
		langs = append(langs, l)
	}
	slices.Sort(langs) // deterministik
	for _, l := range langs {
		if _, ok := info.Subtitles[l]; ok && IsIndo(l) && !strings.HasSuffix(l, "-orig") {
			return Subtitle{Source: SourceSubtitleManual, Lang: l, Path: files[l]}, true
		}
	}
	videoIndo := IsIndo(info.Language)
	for _, l := range langs {
		if _, ok := info.AutomaticCaptions[l]; !ok || !IsIndo(l) {
			continue
		}
		if strings.HasSuffix(l, "-orig") {
			return Subtitle{Source: SourceSubtitleAuto, Lang: l, Path: files[l]}, true
		}
	}
	if videoIndo {
		for _, l := range langs {
			if _, ok := info.AutomaticCaptions[l]; ok && IsIndo(l) {
				return Subtitle{Source: SourceSubtitleAuto, Lang: l, Path: files[l]}, true
			}
		}
	}
	return Subtitle{}, false
}

// Fetcher mengambil subtitle/audio video lewat yt-dlp dan ffmpeg. Semua berkas ditulis di dir kerja
// per job di bawah E:\opini-data\tmp (dihapus pemanggil).
type Fetcher struct {
	YtDlp   string // path yt-dlp.exe
	FFmpeg  string // path ffmpeg(.exe); kosong = "ffmpeg" dari PATH
	TempDir string // TEMP untuk proses (jangan C:)
	Run     Runner // nil = ExecRunner
	// ProbeTimeout batas info + subtitle; AudioTimeout batas unduh audio + konversi.
	ProbeTimeout, AudioTimeout time.Duration
}

func (f *Fetcher) run() Runner {
	if f.Run != nil {
		return f.Run
	}
	return ExecRunner
}

func (f *Fetcher) ffmpeg() string {
	if f.FFmpeg != "" {
		return f.FFmpeg
	}
	return "ffmpeg"
}

// Env proses anak: mewarisi env lalu menimpa TEMP/TMP (E:) dan encoding Python.
func (f *Fetcher) env() []string {
	over := map[string]string{"PYTHONUTF8": "1", "PYTHONIOENCODING": "utf-8"}
	if f.TempDir != "" {
		over["TEMP"], over["TMP"] = f.TempDir, f.TempDir
	}
	env := make([]string, 0, len(os.Environ())+len(over))
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if _, ok := over[strings.ToUpper(k)]; ok {
			continue
		}
		env = append(env, kv)
	}
	for k, v := range over {
		env = append(env, k+"="+v)
	}
	return env
}

// ProbeArgs argumen yt-dlp untuk info.json + subtitle Indonesia (manual & otomatis) TANPA unduh video.
func ProbeArgs(url, dir string) []string {
	return []string{
		"--skip-download", "--no-playlist", "--no-warnings", "--no-progress",
		"--write-info-json", "--write-subs", "--write-auto-subs",
		"--sub-langs", strings.Join(SubLangs, ","), "--sub-format", "vtt",
		"-o", filepath.Join(dir, "v.%(ext)s"),
		"--", url,
	}
}

// Probe menjalankan yt-dlp sekali: info.json + subtitle Indonesia bila ada. Mengembalikan info dan
// subtitle terpilih (ok=false bila tidak ada subtitle yang layak).
func (f *Fetcher) Probe(ctx context.Context, url, dir string) (Info, Subtitle, bool, error) {
	if f.ProbeTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, f.ProbeTimeout)
		defer cancel()
	}
	_, stderr, err := f.run()(ctx, f.YtDlp, ProbeArgs(url, dir), f.env())
	if err != nil {
		return Info{}, Subtitle{}, false, classifyYtErr(ctx, err, stderr)
	}
	b, err := os.ReadFile(filepath.Join(dir, "v.info.json"))
	if err != nil {
		return Info{}, Subtitle{}, false, fmt.Errorf("yt-dlp: info.json tidak ditulis: %w", err)
	}
	var info Info
	if err := json.Unmarshal(b, &info); err != nil {
		return Info{}, Subtitle{}, false, fmt.Errorf("yt-dlp: info.json rusak: %w", err)
	}
	files := map[string]string{}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return info, Subtitle{}, false, fmt.Errorf("baca dir kerja: %w", err)
	}
	for _, e := range ents {
		n := e.Name()
		if !e.Type().IsRegular() || !strings.HasPrefix(n, "v.") || !strings.HasSuffix(strings.ToLower(n), ".vtt") {
			continue
		}
		lang := strings.TrimSuffix(strings.TrimPrefix(n, "v."), filepath.Ext(n))
		files[lang] = filepath.Join(dir, n)
	}
	sub, ok := ChooseSubtitle(info, files)
	return info, sub, ok, nil
}

// AudioArgs argumen yt-dlp untuk audio saja (-x, format audio terbaik, tanpa video).
func AudioArgs(url, dir, ffmpeg string, maxSec int) []string {
	args := []string{
		"--no-playlist", "--no-warnings", "--no-progress",
		"-f", "bestaudio/best", "-x",
		"-o", filepath.Join(dir, "a.%(ext)s"),
	}
	if maxSec > 0 {
		args = append(args, "--match-filter", "duration <= "+strconv.Itoa(maxSec))
	}
	if ffmpeg != "" && ffmpeg != "ffmpeg" {
		args = append(args, "--ffmpeg-location", ffmpeg)
	}
	return append(args, "--", url)
}

// FFmpegArgs argumen konversi ke WAV PCM 16-bit, 16 kHz, mono (format masukan whisper.cpp).
func FFmpegArgs(in, out string) []string {
	return []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y", "-i", in,
		"-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", out}
}

// DownloadAudio mengunduh audio saja lalu mengonversinya ke dir/audio.wav (16 kHz mono).
// maxSec > 0 = tolak video lebih panjang (yt-dlp --match-filter, lapis kedua setelah cek info).
func (f *Fetcher) DownloadAudio(ctx context.Context, url, dir string, maxSec int) (string, error) {
	if f.AudioTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, f.AudioTimeout)
		defer cancel()
	}
	ff := f.FFmpeg
	_, stderr, err := f.run()(ctx, f.YtDlp, AudioArgs(url, dir, ff, maxSec), f.env())
	if err != nil {
		return "", classifyYtErr(ctx, err, stderr)
	}
	var in string
	ents, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("baca dir kerja: %w", err)
	}
	for _, e := range ents {
		n := e.Name()
		if e.Type().IsRegular() && strings.HasPrefix(n, "a.") && !strings.HasSuffix(n, ".part") {
			in = filepath.Join(dir, n)
			break
		}
	}
	if in == "" {
		// --match-filter menolak (durasi) atau tidak ada format audio
		return "", fmt.Errorf("%w: yt-dlp tidak menghasilkan berkas audio", ErrUnavailable)
	}
	out := filepath.Join(dir, "audio.wav")
	if _, stderr, err := f.run()(ctx, f.ffmpeg(), FFmpegArgs(in, out), f.env()); err != nil {
		return "", fmt.Errorf("ffmpeg: %w: %s", err, firstLine(stderr))
	}
	// audio asli tidak diperlukan lagi; hemat disk selama transkripsi
	_ = os.Remove(in)
	if st, err := os.Stat(out); err != nil || st.Size() <= 44 {
		return "", fmt.Errorf("ffmpeg: WAV kosong/tidak ada")
	}
	return out, nil
}

// classifyYtErr: pesan permanen (privat, dihapus, live, geo/umur) → ErrUnavailable; selain itu galat biasa.
func classifyYtErr(ctx context.Context, err error, stderr []byte) error {
	if ctx.Err() != nil {
		return fmt.Errorf("yt-dlp: batas waktu/dibatalkan: %w", ctx.Err())
	}
	msg := strings.ToLower(string(stderr))
	for _, p := range []string{"private video", "video unavailable", "has been removed", "is not available",
		"this live event", "premieres in", "members-only", "sign in to confirm your age", "copyright",
		"account associated with this video has been terminated", "unsupported url", "not available in your country"} {
		if strings.Contains(msg, p) {
			return fmt.Errorf("%w: %s", ErrUnavailable, firstLine(stderr))
		}
	}
	return fmt.Errorf("yt-dlp: %w: %s", err, firstLine(stderr))
}

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	// ambil baris ERROR pertama bila ada (yt-dlp menulis peringatan dulu)
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "ERROR") {
			s = strings.TrimSpace(l)
			break
		}
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

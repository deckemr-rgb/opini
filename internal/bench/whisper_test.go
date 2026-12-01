package bench

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// makeWAV membuat WAV PCM 16-bit dengan chunk tambahan opsional sebelum data.
func makeWAV(t *testing.T, rate uint32, ch uint16, samples int, extra ...[]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	dataLen := uint32(samples) * uint32(ch) * 2
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(0)) // ukuran RIFF tidak dipakai parser
	b.WriteString("WAVE")
	b.WriteString("fmt ")
	_ = binary.Write(&b, binary.LittleEndian, uint32(16))
	_ = binary.Write(&b, binary.LittleEndian, uint16(1))
	_ = binary.Write(&b, binary.LittleEndian, ch)
	_ = binary.Write(&b, binary.LittleEndian, rate)
	_ = binary.Write(&b, binary.LittleEndian, rate*uint32(ch)*2)
	_ = binary.Write(&b, binary.LittleEndian, ch*2)
	_ = binary.Write(&b, binary.LittleEndian, uint16(16))
	for _, e := range extra {
		b.Write(e)
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, dataLen)
	b.Write(make([]byte, dataLen))
	return b.Bytes()
}

func chunk(id string, payload []byte) []byte {
	var b bytes.Buffer
	b.WriteString(id)
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(payload)))
	b.Write(payload)
	if len(payload)%2 == 1 {
		b.WriteByte(0) // padding RIFF
	}
	return b.Bytes()
}

func TestParseWAVDurasi(t *testing.T) {
	w := makeWAV(t, 16000, 1, 16000*90) // 90 detik mono 16 kHz
	info, err := ParseWAV(bytes.NewReader(w))
	if err != nil {
		t.Fatal(err)
	}
	if info.SampleRate != 16000 || info.Channels != 1 || info.BitsPerSample != 16 || info.Format != 1 {
		t.Fatalf("header salah: %+v", info)
	}
	if math.Abs(info.Seconds-90) > 1e-9 {
		t.Fatalf("durasi %v, mau 90", info.Seconds)
	}
}

func TestParseWAVLewatiChunkLainDenganPadding(t *testing.T) {
	// LIST berukuran ganjil (3 byte + 1 padding) harus dilewati dengan benar; stereo 44,1 kHz 2 detik.
	w := makeWAV(t, 44100, 2, 44100*2, chunk("LIST", []byte("abc")), chunk("fact", []byte{1, 2, 3, 4}))
	// io.Reader murni (tanpa Seeker) juga harus berfungsi.
	info, err := ParseWAV(io.MultiReader(bytes.NewReader(w)))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(info.Seconds-2) > 1e-9 || info.Channels != 2 {
		t.Fatalf("info salah: %+v", info)
	}
}

func TestParseWAVGalat(t *testing.T) {
	cases := map[string][]byte{
		"bukan riff":   []byte("RIFX\x00\x00\x00\x00WAVEfmt "),
		"pendek":       []byte("RIFF"),
		"tanpa data":   makeWAV(t, 16000, 1, 0)[:36],
		"data dulu":    append([]byte("RIFF\x00\x00\x00\x00WAVE"), chunk("data", []byte{0, 0})...),
		"fmt terlalu ": append([]byte("RIFF\x00\x00\x00\x00WAVE"), chunk("fmt ", []byte{1, 0})...),
	}
	for name, b := range cases {
		if _, err := ParseWAV(bytes.NewReader(b)); err == nil {
			t.Errorf("%s: harus galat", name)
		}
	}
}

func TestParseInference(t *testing.T) {
	r, err := ParseInference(200, []byte(`{"text":"  Selamat malam, pemirsa.\n"}`))
	if err != nil || r.Text != "Selamat malam, pemirsa." {
		t.Fatalf("r=%+v err=%v", r, err)
	}
	r, err = ParseInference(200, []byte(`{"text":"halo","language":"id","duration":12.5,"segments":[]}`))
	if err != nil || r.Language != "id" || r.Duration != 12.5 {
		t.Fatalf("verbose_json: r=%+v err=%v", r, err)
	}
	if _, err := ParseInference(200, []byte(`{"error":"failed to read audio"}`)); err == nil || !strings.Contains(err.Error(), "failed to read audio") {
		t.Fatalf("error JSON harus galat, dapat %v", err)
	}
	if _, err := ParseInference(500, []byte(`{"error":"model belum dimuat"}`)); err == nil || !strings.Contains(err.Error(), "HTTP 500") || !strings.Contains(err.Error(), "model belum dimuat") {
		t.Fatalf("HTTP 500: %v", err)
	}
	if _, err := ParseInference(503, []byte("Service Unavailable")); err == nil || !strings.Contains(err.Error(), "Service Unavailable") {
		t.Fatalf("HTTP 503 teks: %v", err)
	}
	if _, err := ParseInference(200, []byte("halo dunia")); err == nil {
		t.Fatal("balasan teks biasa harus galat")
	}
}

func TestXRealtimeDanSummarize(t *testing.T) {
	if XRealtime(60, 3) != 20 || XRealtime(60, 0) != 0 {
		t.Fatal("XRealtime salah")
	}
	s := Summarize([]ClipResult{
		{Clip: "a.wav", Run: 1, AudioSec: 60, WallSec: 3, XRealtime: 20},
		{Clip: "b.wav", Run: 1, AudioSec: 90, WallSec: 9, XRealtime: 10},
		{Clip: "a.wav", Run: 2, AudioSec: 60, WallSec: 2, XRealtime: 30},
	})
	if s.Clips != 2 || s.Runs != 2 || s.AudioSec != 210 || s.WallSec != 14 {
		t.Fatalf("ringkasan salah: %+v", s)
	}
	if s.XRealtime != 15 || s.MinXRealtime != 10 || s.MaxXRealtime != 30 {
		t.Fatalf("kelipatan salah: %+v", s)
	}
	if CountWords("  satu dua\ttiga\n") != 3 {
		t.Fatal("CountWords salah")
	}
}

func TestNormalizeServerURL(t *testing.T) {
	u, err := NormalizeServerURL(" http://127.0.0.1:8178/ ")
	if err != nil || u != "http://127.0.0.1:8178" {
		t.Fatalf("u=%q err=%v", u, err)
	}
	for _, bad := range []string{"127.0.0.1:8178", "ftp://x", "http://", "http://h:1/?a=b"} {
		if _, err := NormalizeServerURL(bad); err == nil {
			t.Errorf("%q harus ditolak", bad)
		}
	}
}

func writeClip(t *testing.T, dir, name string, seconds int) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, makeWAV(t, 16000, 1, 16000*seconds), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestListClips(t *testing.T) {
	dir := t.TempDir()
	writeClip(t, dir, "b.wav", 1)
	writeClip(t, dir, "a.WAV", 1)
	_ = os.WriteFile(filepath.Join(dir, "catatan.txt"), []byte("x"), 0o600)
	_ = os.Mkdir(filepath.Join(dir, "sub.wav"), 0o700)
	got, err := ListClips(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || filepath.Base(got[0]) != "a.WAV" || filepath.Base(got[1]) != "b.wav" {
		t.Fatalf("got %v", got)
	}
	if _, err := ListClips(t.TempDir()); err == nil {
		t.Fatal("folder kosong harus galat")
	}
}

// Server palsu yang meniru examples/server whisper.cpp: memeriksa field multipart.
func fakeWhisperServer(t *testing.T, delay time.Duration) (*httptest.Server, *int) {
	t.Helper()
	calls := 0
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("POST /inference", func(w http.ResponseWriter, r *http.Request) {
		calls++
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			http.Error(w, `{"error":"multipart"}`, http.StatusBadRequest)
			return
		}
		f, fh, err := r.FormFile("file")
		if err != nil {
			http.Error(w, `{"error":"no file"}`, http.StatusBadRequest)
			return
		}
		defer f.Close()
		if _, err := ParseWAV(f); err != nil {
			_, _ = w.Write([]byte(`{"error":"failed to read WAV"}`))
			return
		}
		if r.FormValue("response_format") != "json" || r.FormValue("temperature") != "0.0" || r.FormValue("language") != "id" {
			http.Error(w, `{"error":"field salah"}`, http.StatusBadRequest)
			return
		}
		time.Sleep(delay)
		_, _ = w.Write([]byte(`{"text":" Berita ` + fh.Filename + ` hari ini."}`))
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts, &calls
}

func TestRunWhisperDenganServerPalsu(t *testing.T) {
	ts, calls := fakeWhisperServer(t, 20*time.Millisecond)
	dir := t.TempDir()
	clips := []string{writeClip(t, dir, "k1.wav", 3), writeClip(t, dir, "k2.wav", 2)}
	c := &WhisperClient{BaseURL: ts.URL, Language: "id"}
	ctx := context.Background()
	if err := c.WaitHealthy(ctx, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	s, err := RunWhisper(ctx, c, WhisperParams{Clips: clips, Runs: 2, Warmup: true, Transcript: true})
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 1+2*2 {
		t.Fatalf("panggilan %d, mau 5 (1 pemanasan + 4 terukur)", *calls)
	}
	if s.Clips != 2 || s.Runs != 2 || len(s.Results) != 4 || math.Abs(s.AudioSec-10) > 1e-9 {
		t.Fatalf("ringkasan salah: %+v", s)
	}
	if s.WarmupWallSec <= 0 || s.XRealtime <= 0 || s.MinXRealtime > s.MaxXRealtime {
		t.Fatalf("statistik aneh: %+v", s)
	}
	r := s.Results[0]
	if r.Clip != "k1.wav" || r.Transcript != "Berita k1.wav hari ini." || r.Words != 4 || r.WallSec < 0.02 {
		t.Fatalf("hasil klip: %+v", r)
	}
}

func TestRunWhisperGalat(t *testing.T) {
	ts, _ := fakeWhisperServer(t, 0)
	dir := t.TempDir()
	rusak := filepath.Join(dir, "rusak.wav")
	_ = os.WriteFile(rusak, []byte("bukan wav"), 0o600)
	c := &WhisperClient{BaseURL: ts.URL, Language: "id"}
	if _, err := RunWhisper(context.Background(), c, WhisperParams{Clips: []string{rusak}, Runs: 1}); err == nil {
		t.Fatal("WAV rusak harus galat sebelum request")
	}
	if _, err := RunWhisper(context.Background(), c, WhisperParams{Runs: 1}); err == nil {
		t.Fatal("tanpa klip harus galat")
	}
	ok := writeClip(t, dir, "ok.wav", 1)
	if _, err := RunWhisper(context.Background(), c, WhisperParams{Clips: []string{ok}, Runs: 0}); err == nil {
		t.Fatal("runs 0 harus galat")
	}
	boom := errors.New("boom")
	_, err := RunWhisper(context.Background(), transcriberFunc(func(context.Context, string) (InferenceResponse, error) {
		return InferenceResponse{}, boom
	}), WhisperParams{Clips: []string{ok}, Runs: 1})
	if !errors.Is(err, boom) {
		t.Fatalf("galat transkripsi harus dibungkus: %v", err)
	}
	// Server yang mati: health gagal dalam batas waktu.
	dead := &WhisperClient{BaseURL: "http://127.0.0.1:1"}
	if err := dead.WaitHealthy(context.Background(), 600*time.Millisecond); err == nil {
		t.Fatal("server mati harus galat")
	}
}

type transcriberFunc func(context.Context, string) (InferenceResponse, error)

func (f transcriberFunc) Transcribe(ctx context.Context, p string) (InferenceResponse, error) {
	return f(ctx, p)
}

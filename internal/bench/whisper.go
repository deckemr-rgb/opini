package bench

// Bench whisper-server (M0b(4)): kirim klip WAV ke endpoint /inference whisper.cpp, ukur waktu
// dinding vs durasi audio. "Kelipatan real-time" (x_realtime) = detik audio / detik proses;
// 20× berarti 1 menit audio ditranskripsi dalam 3 detik.

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// WAVInfo adalah ringkasan header RIFF/WAVE.
type WAVInfo struct {
	Format        uint16  `json:"format"` // 1 = PCM, 3 = float, 0xFFFE = extensible
	Channels      uint16  `json:"channels"`
	SampleRate    uint32  `json:"sample_rate"`
	BitsPerSample uint16  `json:"bits_per_sample"`
	DataBytes     uint32  `json:"data_bytes"`
	Seconds       float64 `json:"seconds"`
}

// ParseWAV membaca header RIFF/WAVE dan menghitung durasi dari ukuran chunk data / byte rate.
// Chunk lain (LIST, fact, …) dilewati; ukuran chunk ganjil diberi padding 1 byte sesuai spesifikasi RIFF.
func ParseWAV(r io.Reader) (WAVInfo, error) {
	var hdr [12]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return WAVInfo{}, fmt.Errorf("wav: header RIFF: %w", err)
	}
	if string(hdr[0:4]) != "RIFF" || string(hdr[8:12]) != "WAVE" {
		return WAVInfo{}, errors.New("wav: bukan berkas RIFF/WAVE")
	}
	var info WAVInfo
	var byteRate uint32
	gotFmt := false
	for {
		var ch [8]byte
		if _, err := io.ReadFull(r, ch[:]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return WAVInfo{}, errors.New("wav: chunk data tidak ditemukan")
			}
			return WAVInfo{}, fmt.Errorf("wav: header chunk: %w", err)
		}
		id := string(ch[0:4])
		size := binary.LittleEndian.Uint32(ch[4:8])
		switch id {
		case "fmt ":
			if size < 16 {
				return WAVInfo{}, fmt.Errorf("wav: chunk fmt terlalu pendek (%d byte)", size)
			}
			var f [16]byte
			if _, err := io.ReadFull(r, f[:]); err != nil {
				return WAVInfo{}, fmt.Errorf("wav: chunk fmt: %w", err)
			}
			info.Format = binary.LittleEndian.Uint16(f[0:2])
			info.Channels = binary.LittleEndian.Uint16(f[2:4])
			info.SampleRate = binary.LittleEndian.Uint32(f[4:8])
			byteRate = binary.LittleEndian.Uint32(f[8:12])
			info.BitsPerSample = binary.LittleEndian.Uint16(f[14:16])
			if err := skip(r, int64(size-16)+int64(size&1)); err != nil {
				return WAVInfo{}, fmt.Errorf("wav: sisa chunk fmt: %w", err)
			}
			gotFmt = true
		case "data":
			if !gotFmt {
				return WAVInfo{}, errors.New("wav: chunk data muncul sebelum fmt")
			}
			if byteRate == 0 {
				return WAVInfo{}, errors.New("wav: byte rate 0")
			}
			info.DataBytes = size
			info.Seconds = float64(size) / float64(byteRate)
			return info, nil
		default:
			if err := skip(r, int64(size)+int64(size&1)); err != nil {
				return WAVInfo{}, fmt.Errorf("wav: lewati chunk %q: %w", id, err)
			}
		}
	}
}

func skip(r io.Reader, n int64) error {
	if n <= 0 {
		return nil
	}
	if s, ok := r.(io.Seeker); ok {
		_, err := s.Seek(n, io.SeekCurrent)
		return err
	}
	_, err := io.CopyN(io.Discard, r, n)
	return err
}

// WAVFileInfo membaca header WAV dari berkas.
func WAVFileInfo(path string) (WAVInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return WAVInfo{}, fmt.Errorf("wav: %w", err)
	}
	defer f.Close()
	info, err := ParseWAV(f)
	if err != nil {
		return WAVInfo{}, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return info, nil
}

// ListClips mengembalikan berkas *.wav di dir (tidak rekursif), terurut nama.
func ListClips(dir string) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("bench whisper: baca folder klip: %w", err)
	}
	var out []string
	for _, e := range ents {
		if e.Type().IsRegular() && strings.EqualFold(filepath.Ext(e.Name()), ".wav") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	slices.Sort(out)
	if len(out) == 0 {
		return nil, fmt.Errorf("bench whisper: tidak ada berkas .wav di %s", dir)
	}
	return out, nil
}

// InferenceResponse adalah subset JSON balasan /inference (response_format=json atau verbose_json).
type InferenceResponse struct {
	Text     string  `json:"text"`
	Language string  `json:"language,omitempty"`
	Duration float64 `json:"duration,omitempty"`
	Error    string  `json:"error,omitempty"`
}

// ParseInference mengurai balasan /inference. Balasan {"error": …} atau status non-2xx menjadi galat.
func ParseInference(status int, body []byte) (InferenceResponse, error) {
	var r InferenceResponse
	jerr := json.Unmarshal(body, &r)
	if status < 200 || status > 299 {
		msg := strings.TrimSpace(r.Error)
		if jerr != nil || msg == "" {
			msg = strings.TrimSpace(string(truncate(body, 200)))
		}
		return InferenceResponse{}, fmt.Errorf("whisper-server: HTTP %d: %s", status, msg)
	}
	if jerr != nil {
		return InferenceResponse{}, fmt.Errorf("whisper-server: balasan bukan JSON (%q): %w", truncate(body, 80), jerr)
	}
	if r.Error != "" {
		return InferenceResponse{}, fmt.Errorf("whisper-server: %s", r.Error)
	}
	r.Text = strings.TrimSpace(r.Text)
	return r, nil
}

func truncate(b []byte, n int) []byte {
	if len(b) > n {
		return b[:n]
	}
	return b
}

// WhisperClient memanggil whisper-server (examples/server whisper.cpp).
type WhisperClient struct {
	BaseURL  string // mis. http://127.0.0.1:8178
	Language string // kode ISO, mis. "id"; kosong = auto
	HTTP     *http.Client
}

// NormalizeServerURL memvalidasi URL dasar whisper-server (http/https, tanpa query).
func NormalizeServerURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("bench whisper: --server: %w", err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("bench whisper: --server harus http(s)://host:port, dapat %q", raw)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("bench whisper: --server tidak boleh memuat query/fragment")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// Health mengembalikan nil bila GET /health berstatus 200 (server sudah memuat model).
func (c *WhisperClient) Health(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/health", nil)
	if err != nil {
		return fmt.Errorf("whisper-server: %w", err)
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return fmt.Errorf("whisper-server: health: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("whisper-server: health HTTP %d", resp.StatusCode)
	}
	return nil
}

// WaitHealthy menunggu /health 200 hingga timeout (model besar butuh beberapa detik untuk dimuat).
func (c *WhisperClient) WaitHealthy(ctx context.Context, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var last error
	for {
		if last = c.Health(ctx); last == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("whisper-server belum siap setelah %s: %w", timeout, last)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (c *WhisperClient) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// Transcribe mengirim satu berkas WAV ke /inference (temperature 0, response_format json).
func (c *WhisperClient) Transcribe(ctx context.Context, path string) (InferenceResponse, error) {
	audio, err := os.ReadFile(path)
	if err != nil {
		return InferenceResponse{}, fmt.Errorf("bench whisper: %w", err)
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filepath.Base(path))
	if err != nil {
		return InferenceResponse{}, fmt.Errorf("bench whisper: multipart: %w", err)
	}
	if _, err := fw.Write(audio); err != nil {
		return InferenceResponse{}, fmt.Errorf("bench whisper: multipart: %w", err)
	}
	fields := [][2]string{{"temperature", "0.0"}, {"temperature_inc", "0.0"}, {"response_format", "json"}}
	if c.Language != "" {
		fields = append(fields, [2]string{"language", c.Language})
	}
	for _, f := range fields {
		if err := mw.WriteField(f[0], f[1]); err != nil {
			return InferenceResponse{}, fmt.Errorf("bench whisper: multipart: %w", err)
		}
	}
	if err := mw.Close(); err != nil {
		return InferenceResponse{}, fmt.Errorf("bench whisper: multipart: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/inference", &body)
	if err != nil {
		return InferenceResponse{}, fmt.Errorf("bench whisper: %w", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := c.client().Do(req)
	if err != nil {
		return InferenceResponse{}, fmt.Errorf("whisper-server: inference: %w", err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return InferenceResponse{}, fmt.Errorf("whisper-server: baca balasan: %w", err)
	}
	return ParseInference(resp.StatusCode, b)
}

// ClipResult adalah hasil satu klip pada satu putaran.
type ClipResult struct {
	Clip       string  `json:"clip"`
	Run        int     `json:"run"`
	AudioSec   float64 `json:"audio_sec"`
	WallSec    float64 `json:"wall_sec"`
	XRealtime  float64 `json:"x_realtime"`
	Words      int     `json:"words"`
	Chars      int     `json:"chars"`
	Transcript string  `json:"transcript,omitempty"`
}

// WhisperSummary merangkum semua klip terukur.
type WhisperSummary struct {
	Server        string       `json:"server"`
	Language      string       `json:"language"`
	Clips         int          `json:"clips"`
	Runs          int          `json:"runs"`
	AudioSec      float64      `json:"audio_sec"`
	WallSec       float64      `json:"wall_sec"`
	XRealtime     float64      `json:"x_realtime"`     // total audio / total proses
	MinXRealtime  float64      `json:"min_x_realtime"` // klip terlambat (terburuk)
	MaxXRealtime  float64      `json:"max_x_realtime"`
	WarmupWallSec float64      `json:"warmup_wall_sec,omitempty"`
	Results       []ClipResult `json:"results"`
}

// XRealtime menghitung kelipatan real-time; 0 bila waktu proses tidak positif.
func XRealtime(audioSec, wallSec float64) float64 {
	if wallSec <= 0 {
		return 0
	}
	return audioSec / wallSec
}

// CountWords menghitung kata (dipisah spasi) pada transkrip.
func CountWords(s string) int { return len(strings.Fields(s)) }

// Summarize menjumlah hasil per klip menjadi ringkasan.
func Summarize(results []ClipResult) WhisperSummary {
	s := WhisperSummary{Results: results}
	clips := map[string]bool{}
	for i, r := range results {
		clips[r.Clip] = true
		s.Runs = max(s.Runs, r.Run)
		s.AudioSec += r.AudioSec
		s.WallSec += r.WallSec
		if i == 0 || r.XRealtime < s.MinXRealtime {
			s.MinXRealtime = r.XRealtime
		}
		if r.XRealtime > s.MaxXRealtime {
			s.MaxXRealtime = r.XRealtime
		}
	}
	s.Clips = len(clips)
	s.XRealtime = XRealtime(s.AudioSec, s.WallSec)
	return s
}

// WhisperParams mengatur RunWhisper.
type WhisperParams struct {
	Clips      []string
	Runs       int  // putaran terukur per klip (≥ 1)
	Warmup     bool // kirim klip pertama sekali tanpa diukur (memuat kernel CUDA)
	Transcript bool // sertakan transkrip di hasil
}

// Transcriber adalah subset WhisperClient untuk pengujian.
type Transcriber interface {
	Transcribe(ctx context.Context, path string) (InferenceResponse, error)
}

// RunWhisper mengukur setiap klip secara berurutan (whisper-server memproses satu permintaan sekaligus).
func RunWhisper(ctx context.Context, t Transcriber, p WhisperParams) (WhisperSummary, error) {
	if len(p.Clips) == 0 {
		return WhisperSummary{}, errors.New("bench whisper: tidak ada klip")
	}
	if p.Runs < 1 {
		return WhisperSummary{}, errors.New("bench whisper: --runs harus ≥ 1")
	}
	infos := make([]WAVInfo, len(p.Clips))
	for i, c := range p.Clips {
		info, err := WAVFileInfo(c)
		if err != nil {
			return WhisperSummary{}, fmt.Errorf("bench whisper: %w", err)
		}
		if info.Seconds <= 0 {
			return WhisperSummary{}, fmt.Errorf("bench whisper: %s: durasi 0", filepath.Base(c))
		}
		infos[i] = info
	}
	var warm float64
	if p.Warmup {
		t0 := time.Now()
		if _, err := t.Transcribe(ctx, p.Clips[0]); err != nil {
			return WhisperSummary{}, fmt.Errorf("bench whisper: pemanasan: %w", err)
		}
		warm = time.Since(t0).Seconds()
	}
	var results []ClipResult
	for run := 1; run <= p.Runs; run++ {
		for i, c := range p.Clips {
			if err := ctx.Err(); err != nil {
				return WhisperSummary{}, fmt.Errorf("bench whisper: %w", err)
			}
			t0 := time.Now()
			r, err := t.Transcribe(ctx, c)
			wall := time.Since(t0).Seconds()
			if err != nil {
				return WhisperSummary{}, fmt.Errorf("bench whisper: %s: %w", filepath.Base(c), err)
			}
			cr := ClipResult{
				Clip:      filepath.Base(c),
				Run:       run,
				AudioSec:  infos[i].Seconds,
				WallSec:   wall,
				XRealtime: XRealtime(infos[i].Seconds, wall),
				Words:     CountWords(r.Text),
				Chars:     len([]rune(r.Text)),
			}
			if p.Transcript {
				cr.Transcript = r.Text
			}
			results = append(results, cr)
		}
	}
	s := Summarize(results)
	s.WarmupWallSec = warm
	return s, nil
}

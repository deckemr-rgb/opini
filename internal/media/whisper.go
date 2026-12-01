package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// WhisperResult hasil transkripsi satu berkas audio.
type WhisperResult struct {
	Text     string
	Language string
	Duration float64 // detik audio menurut server (0 bila tidak dilaporkan)
}

// whisperResp subset balasan /inference whisper.cpp (response_format=verbose_json).
type whisperResp struct {
	Text     string  `json:"text"`
	Language string  `json:"language"`
	Duration float64 `json:"duration"`
	Error    string  `json:"error"`
	Segments []struct {
		Text string `json:"text"`
	} `json:"segments"`
}

// WhisperClient memanggil whisper-server (examples/server whisper.cpp) lewat HTTP.
type WhisperClient struct {
	BaseURL  string // http://127.0.0.1:<port>
	Language string // "id"; kosong/"auto" = deteksi otomatis
	HTTP     *http.Client
}

func (c *WhisperClient) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 15 * time.Minute}
}

// Health nil bila GET /health = 200 (model sudah dimuat).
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

// Transcribe mengirim WAV ke /inference (temperature 0, verbose_json). Berkas di-stream (tidak dimuat
// utuh ke RAM; WAV 20 menit 16 kHz mono ≈ 38 MB).
func (c *WhisperClient) Transcribe(ctx context.Context, wavPath string) (WhisperResult, error) {
	f, err := os.Open(wavPath)
	if err != nil {
		return WhisperResult{}, fmt.Errorf("whisper: buka audio: %w", err)
	}
	defer f.Close()
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		err := writeForm(mw, f, filepath.Base(wavPath), c.Language)
		if err == nil {
			err = mw.Close()
		}
		_ = pw.CloseWithError(err)
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/inference", pr)
	if err != nil {
		_ = pr.CloseWithError(err)
		return WhisperResult{}, fmt.Errorf("whisper: %w", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := c.client().Do(req)
	if err != nil {
		_ = pr.CloseWithError(err)
		return WhisperResult{}, fmt.Errorf("whisper-server: inference: %w", err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return WhisperResult{}, fmt.Errorf("whisper-server: baca balasan: %w", err)
	}
	return parseWhisper(resp.StatusCode, b)
}

func writeForm(mw *multipart.Writer, audio io.Reader, name, lang string) error {
	fields := [][2]string{{"temperature", "0.0"}, {"temperature_inc", "0.0"}, {"response_format", "verbose_json"}}
	if l := strings.TrimSpace(lang); l != "" {
		fields = append(fields, [2]string{"language", l})
	}
	for _, kv := range fields {
		if err := mw.WriteField(kv[0], kv[1]); err != nil {
			return err
		}
	}
	fw, err := mw.CreateFormFile("file", name)
	if err != nil {
		return err
	}
	_, err = io.Copy(fw, audio)
	return err
}

func parseWhisper(status int, body []byte) (WhisperResult, error) {
	var r whisperResp
	jerr := json.Unmarshal(body, &r)
	if status < 200 || status > 299 {
		msg := strings.TrimSpace(r.Error)
		if jerr != nil || msg == "" {
			msg = strings.TrimSpace(firstLine(body))
		}
		return WhisperResult{}, fmt.Errorf("whisper-server: HTTP %d: %s", status, msg)
	}
	if jerr != nil {
		return WhisperResult{}, fmt.Errorf("whisper-server: balasan bukan JSON: %w", jerr)
	}
	if r.Error != "" {
		return WhisperResult{}, errors.New("whisper-server: " + r.Error)
	}
	var text string
	if len(r.Segments) > 0 {
		segs := make([]string, len(r.Segments))
		for i, s := range r.Segments {
			segs[i] = s.Text
		}
		text = JoinSegments(segs)
	} else {
		text = JoinSegments([]string{strings.ReplaceAll(r.Text, "\n", " ")})
	}
	return WhisperResult{Text: LimitRunes(text, MaxTranscriptRunes), Language: r.Language, Duration: r.Duration}, nil
}

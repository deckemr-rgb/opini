// Package llm adalah klien Ollama minimal (stdlib saja) untuk LLM lokal SEA-LION:
// /api/chat (non-streaming, think:false, format = JSON schema), /api/ps, dan pelepasan model.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client memanggil server Ollama di BaseURL (mis. http://127.0.0.1:11434).
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// New membuat klien dengan batas waktu per permintaan.
func New(baseURL string, timeout time.Duration) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), HTTP: &http.Client{Timeout: timeout}}
}

// Message adalah satu pesan percakapan.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	// Thinking diisi model penalar bila think tidak dimatikan; bench memakai think:false.
	Thinking string `json:"thinking,omitempty"`
}

// ChatRequest adalah badan POST /api/chat. KeepAlive nil = mengikuti OLLAMA_KEEP_ALIVE server.
type ChatRequest struct {
	Model     string          `json:"model"`
	Messages  []Message       `json:"messages"`
	Stream    bool            `json:"stream"`
	Think     *bool           `json:"think,omitempty"`
	Format    json.RawMessage `json:"format,omitempty"`
	Options   map[string]any  `json:"options,omitempty"`
	KeepAlive *string         `json:"keep_alive,omitempty"`
}

// ChatResponse adalah jawaban non-streaming /api/chat. Durasi dalam nanodetik.
type ChatResponse struct {
	Model              string  `json:"model"`
	Message            Message `json:"message"`
	Done               bool    `json:"done"`
	DoneReason         string  `json:"done_reason"`
	TotalDuration      int64   `json:"total_duration"`
	LoadDuration       int64   `json:"load_duration"`
	PromptEvalCount    int     `json:"prompt_eval_count"`
	PromptEvalDuration int64   `json:"prompt_eval_duration"`
	EvalCount          int     `json:"eval_count"`
	EvalDuration       int64   `json:"eval_duration"`
}

// RunningModel adalah satu baris /api/ps.
type RunningModel struct {
	Name          string    `json:"name"`
	Model         string    `json:"model"`
	Size          int64     `json:"size"`
	SizeVRAM      int64     `json:"size_vram"`
	Digest        string    `json:"digest"`
	ExpiresAt     time.Time `json:"expires_at"`
	ContextLength int       `json:"context_length"`
}

// GPUPercent mengembalikan porsi model di VRAM (100 = seluruhnya di GPU), seperti kolom PROCESSOR `ollama ps`.
func (m RunningModel) GPUPercent() float64 {
	if m.Size <= 0 {
		return 0
	}
	return 100 * float64(m.SizeVRAM) / float64(m.Size)
}

// Chat mengirim satu permintaan non-streaming.
func (c *Client) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	req.Stream = false
	var out ChatResponse
	if err := c.post(ctx, "/api/chat", req, &out); err != nil {
		return ChatResponse{}, fmt.Errorf("ollama chat %s: %w", req.Model, err)
	}
	return out, nil
}

// Ps mengembalikan model yang sedang dimuat.
func (c *Client) Ps(ctx context.Context) ([]RunningModel, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/ps", nil)
	if err != nil {
		return nil, fmt.Errorf("ollama ps: %w", err)
	}
	resp, err := c.HTTP.Do(r)
	if err != nil {
		return nil, fmt.Errorf("ollama ps: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ollama ps: %w", statusErr(resp))
	}
	var ps struct {
		Models []RunningModel `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ps); err != nil {
		return nil, fmt.Errorf("ollama ps: dekode: %w", err)
	}
	return ps.Models, nil
}

// Unload melepas model dari memori (setara `ollama stop <model>`: generate kosong dengan keep_alive 0).
func (c *Client) Unload(ctx context.Context, model string) error {
	body := map[string]any{"model": model, "keep_alive": 0}
	var sink json.RawMessage
	if err := c.post(ctx, "/api/generate", body, &sink); err != nil {
		return fmt.Errorf("ollama unload %s: %w", model, err)
	}
	return nil
}

func (c *Client) post(ctx context.Context, path string, in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("encode: %w", err)
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(r)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return statusErr(resp)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("dekode jawaban: %w", err)
	}
	return nil
}

func statusErr(resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil && e.Error != "" {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, e.Error)
	}
	if len(b) == 0 {
		return errors.New(resp.Status)
	}
	return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
}

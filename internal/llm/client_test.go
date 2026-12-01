package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClientChatPsUnload(t *testing.T) {
	var gotChat map[string]any
	var unloaded string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/chat":
			if err := json.NewDecoder(r.Body).Decode(&gotChat); err != nil {
				t.Error(err)
			}
			_, _ = w.Write([]byte(`{"model":"m","message":{"role":"assistant","content":"{}"},"done":true,"done_reason":"stop",
				"load_duration":5,"prompt_eval_count":10,"prompt_eval_duration":20,"eval_count":30,"eval_duration":40}`))
		case "/api/ps":
			_, _ = w.Write([]byte(`{"models":[{"name":"m","model":"m","size":100,"size_vram":100,"digest":"abc","context_length":4096}]}`))
		case "/api/generate":
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			if b["keep_alive"] != float64(0) {
				t.Errorf("unload keep_alive=%v", b["keep_alive"])
			}
			unloaded, _ = b["model"].(string)
			_, _ = w.Write([]byte(`{"model":"m","done":true,"done_reason":"unload"}`))
		default:
			http.Error(w, `{"error":"model 'x' not found"}`, http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c := New(srv.URL+"/", 5*time.Second)
	ctx := context.Background()

	think := false
	resp, err := c.Chat(ctx, ChatRequest{Model: "m", Messages: BuildMessages([]string{"a"}), Think: &think,
		Format: ClassifySchema(1), Options: map[string]any{"num_ctx": 4096}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.EvalCount != 30 || resp.EvalDuration != 40 || resp.LoadDuration != 5 || resp.DoneReason != "stop" {
		t.Errorf("jawaban: %+v", resp)
	}
	if gotChat["stream"] != false || gotChat["think"] != false {
		t.Errorf("stream/think: %v %v", gotChat["stream"], gotChat["think"])
	}
	if _, ok := gotChat["keep_alive"]; ok {
		t.Error("keep_alive dikirim padahal harus mengikuti setelan server")
	}
	if f, ok := gotChat["format"].(map[string]any); !ok || f["type"] != "object" {
		t.Errorf("format bukan JSON schema: %v", gotChat["format"])
	}
	if o, _ := gotChat["options"].(map[string]any); o["num_ctx"] != float64(4096) {
		t.Errorf("num_ctx: %v", gotChat["options"])
	}

	ps, err := c.Ps(ctx)
	if err != nil || len(ps) != 1 || ps[0].GPUPercent() != 100 || ps[0].ContextLength != 4096 {
		t.Fatalf("ps: %v %+v", err, ps)
	}
	if err := c.Unload(ctx, "m"); err != nil || unloaded != "m" {
		t.Fatalf("unload: %v %q", err, unloaded)
	}

	c2 := New(srv.URL+"/tidak-ada", time.Second)
	if _, err := c2.Chat(ctx, ChatRequest{Model: "x"}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("galat HTTP tidak diteruskan: %v", err)
	}
}

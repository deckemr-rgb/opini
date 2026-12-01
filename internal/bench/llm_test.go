package bench

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/llm"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6*math.Max(1, math.Abs(b)) }

func TestLLMParamsValidateAndRequest(t *testing.T) {
	p := LLMParams{Model: "m", Prompts: 20, Warmup: 2, PostsPerPrompt: 8, NumCtx: 4096, NumPredict: 1024}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []LLMParams{
		{Prompts: 1, PostsPerPrompt: 5, NumCtx: 1},
		{Model: "m", Prompts: 1, PostsPerPrompt: 4, NumCtx: 1},
		{Model: "m", Prompts: 1, PostsPerPrompt: 11, NumCtx: 1},
		{Model: "m", Prompts: 0, PostsPerPrompt: 5, NumCtx: 1},
		{Model: "m", Prompts: 1, PostsPerPrompt: 5, NumCtx: 0},
	} {
		if bad.Validate() == nil {
			t.Errorf("parameter salah lolos: %+v", bad)
		}
	}
	req := p.Request(LLMPosts(8, 1))
	if req.Think == nil || *req.Think || req.KeepAlive != nil || req.Options["num_ctx"] != 4096 || req.Options["num_predict"] != 1024 {
		t.Errorf("permintaan: %+v", req)
	}
	if !strings.Contains(string(req.Format), `"minItems":8`) {
		t.Errorf("format tidak memuat jumlah item: %s", req.Format)
	}
}

func TestLLMPostsDeterministic(t *testing.T) {
	a, b := LLMPosts(100, 7), LLMPosts(100, 7)
	if len(a) != 100 || strings.Join(a, "|") != strings.Join(b, "|") {
		t.Fatal("LLMPosts tidak deterministik")
	}
	seen := map[string]bool{}
	for _, s := range a[:len(llmPosts)] {
		seen[s] = true
	}
	if len(seen) != len(llmPosts) {
		t.Errorf("satu putaran pertama harus memuat semua post unik: %d/%d", len(seen), len(llmPosts))
	}
}

func TestSummarizeLLM(t *testing.T) {
	var samples []LLMSample
	for i := 1; i <= 20; i++ {
		s := LLMSample{
			Latency: time.Duration(i) * 100 * time.Millisecond, Posts: 8,
			PromptEvalCount: 400, PromptEvalDuration: 200 * time.Millisecond,
			EvalCount: 300, EvalDuration: 3 * time.Second, DoneReason: "stop",
			JSONOK: i != 20, SchemaOK: i <= 18,
		}
		if s.SchemaOK {
			s.Labels = []llm.Classification{{ID: 1, Sentimen: "negatif", OpiniPublik: true}, {ID: 2, Sentimen: "netral"}}
		} else {
			s.Err = fmt.Sprintf("rusak %d", i)
		}
		if i == 20 {
			s.DoneReason = "length"
			s.ThinkLeak = true
		}
		samples = append(samples, s)
	}
	r := SummarizeLLM(samples, 30*time.Minute)
	checks := []struct {
		name      string
		got, want float64
	}{
		{"eval tok/s", r.EvalTokPerSec, 100},
		{"prompt tok/s", r.PromptTokPerSec, 2000},
		{"rata2 token keluar", r.AvgEvalTokens, 300},
		{"p50", r.P50LatencyMS, 1100}, // indeks round(0.5*19)=10 → 1,1 s
		{"p95", r.P95LatencyMS, 1900}, // indeks round(0.95*19)=18 → 1,9 s
		{"json valid", r.JSONValidPct, 95},
		{"skema valid", r.SchemaValidPct, 90},
		{"klasifikasi/jam", r.ClassPerHour, 18 * 8 * 2},
		{"post/jam mentah", r.PostsPerHourRaw, 20 * 8 * 2},
	}
	for _, c := range checks {
		if !near(c.got, c.want) {
			t.Errorf("%s = %v, mau %v", c.name, c.got, c.want)
		}
	}
	if r.DoneLength != 1 || r.ThinkLeaks != 1 || r.SentimentCounts["negatif"] != 18 || r.OpiniPublikCount != 18 || len(r.Errors) != 2 {
		t.Errorf("hitungan: length=%d sent=%v opini=%d errors=%v", r.DoneLength, r.SentimentCounts, r.OpiniPublikCount, r.Errors)
	}
	if z := SummarizeLLM(nil, 0); z.Prompts != 0 || z.EvalTokPerSec != 0 {
		t.Errorf("kosong: %+v", z)
	}
}

// fakeOllama menjawab /api/chat dengan klasifikasi sah untuk tiap post, kecuali permintaan ke-k
// yang diatur rusak (JSON terpotong) atau melanggar aturan isi (alasan > 15 kata).
func fakeOllama(t *testing.T, brokenAt, ruleAt int64) (*httptest.Server, *atomic.Int64) {
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			http.NotFound(w, r)
			return
		}
		var req llm.ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		k := calls.Add(1)
		n := strings.Count(req.Messages[1].Content, "\n[")
		items := make([]llm.Classification, n)
		for i := range items {
			items[i] = llm.Classification{ID: i + 1, Sentimen: "netral", Topik: "layanan publik", OpiniPublik: i%2 == 0, Alasan: "contoh alasan singkat"}
		}
		if k == ruleAt {
			items[0].Alasan = strings.Repeat("panjang ", 20)
		}
		content, _ := json.Marshal(map[string]any{"hasil": items})
		if k == brokenAt {
			content = content[:len(content)/2]
		}
		load := int64(0)
		if k == 1 {
			load = 2_500_000_000
		}
		_ = json.NewEncoder(w).Encode(llm.ChatResponse{
			Model: req.Model, Message: llm.Message{Role: "assistant", Content: string(content)}, Done: true, DoneReason: "stop",
			LoadDuration: load, PromptEvalCount: 500, PromptEvalDuration: 250_000_000, EvalCount: 200, EvalDuration: 2_000_000_000,
		})
	}))
	return srv, &calls
}

func TestRunLLMWithFakeServer(t *testing.T) {
	// 2 pemanasan + 10 terukur; permintaan ke-4 rusak JSON, ke-6 melanggar batas kata.
	srv, calls := fakeOllama(t, 4, 6)
	defer srv.Close()
	p := LLMParams{Model: "m", Prompts: 10, Warmup: 2, PostsPerPrompt: 6, NumCtx: 4096, Seed: 42}
	r, err := RunLLM(context.Background(), llm.New(srv.URL, 5*time.Second), p)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 12 {
		t.Errorf("jumlah panggilan %d, mau 12", calls.Load())
	}
	if r.Prompts != 10 || r.Model != "m" || r.PostsPerPrompt != 6 || r.NumCtx != 4096 {
		t.Errorf("metadata: %+v", r)
	}
	if !near(r.ColdLoadSec, 2.5) {
		t.Errorf("waktu muat dingin %v, mau 2.5", r.ColdLoadSec)
	}
	if !near(r.EvalTokPerSec, 100) || !near(r.PromptTokPerSec, 2000) {
		t.Errorf("tok/s eval=%v prompt=%v", r.EvalTokPerSec, r.PromptTokPerSec)
	}
	if !near(r.JSONValidPct, 90) || !near(r.SchemaValidPct, 80) {
		t.Errorf("valid json=%v skema=%v", r.JSONValidPct, r.SchemaValidPct)
	}
	if r.SentimentCounts["netral"] != 8*6 || r.OpiniPublikCount != 8*3 {
		t.Errorf("label: %v opini=%d", r.SentimentCounts, r.OpiniPublikCount)
	}
	if r.ClassPerHour <= 0 || r.ClassPerHour >= r.PostsPerHourRaw {
		t.Errorf("klasifikasi/jam %v harus < mentah %v", r.ClassPerHour, r.PostsPerHourRaw)
	}
	if len(r.Errors) != 2 {
		t.Errorf("galat tercatat: %v", r.Errors)
	}
}

func TestRunLLMWarmupFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"model not found"}`, http.StatusNotFound)
	}))
	defer srv.Close()
	p := LLMParams{Model: "m", Prompts: 3, Warmup: 1, PostsPerPrompt: 5, NumCtx: 4096}
	if _, err := RunLLM(context.Background(), llm.New(srv.URL, time.Second), p); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("galat pemanasan tidak diteruskan: %v", err)
	}
}

func TestParseGPUSampleAndPeak(t *testing.T) {
	g, err := ParseGPUSample("2431, 63, 2625, 32.41")
	if err != nil || g.MemUsedMiB != 2431 || g.TempC != 63 || g.ClockMHz != 2625 || g.PowerW != 32.41 {
		t.Fatalf("parse: %v %+v", err, g)
	}
	if g, err := ParseGPUSample("1500, 60, 210, [N/A]"); err != nil || g.PowerW != 0 {
		t.Errorf("N/A: %v %+v", err, g)
	}
	for _, bad := range []string{"", "x, 1, 2, 3", "1, 2"} {
		if _, err := ParseGPUSample(bad); err == nil {
			t.Errorf("%q seharusnya galat", bad)
		}
	}
	var s Sampler
	s.Observe(GPUSample{MemUsedMiB: 3000, TempC: 70, ClockMHz: 1000, PowerW: 10})
	s.Observe(GPUSample{MemUsedMiB: 5000, TempC: 65, ClockMHz: 2600, PowerW: 40})
	s.observeRAM(9000)
	s.observeRAM(7000)
	s.observeRAM(8000)
	pk, n, ram := s.Peak()
	if n != 2 || pk.MemUsedMiB != 5000 || pk.TempC != 70 || pk.ClockMHz != 2600 || pk.PowerW != 40 || ram != 7000 {
		t.Errorf("puncak: %+v n=%d ram=%d", pk, n, ram)
	}
}

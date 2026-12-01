package bench

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/opini-riset/opini/internal/llm"
)

// Chatter adalah subset llm.Client yang dibutuhkan bench LLM (server httptest di uji).
type Chatter interface {
	Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatResponse, error)
}

// LLMParams mengatur bench klasifikasi LLM.
type LLMParams struct {
	Model          string
	Prompts        int // jumlah prompt yang diukur
	Warmup         int // prompt pemanasan (tidak diukur; yang pertama memuat model)
	PostsPerPrompt int // 5–10
	NumCtx         int // options.num_ctx
	NumPredict     int // options.num_predict (0 = bawaan server)
	Seed           uint64
}

// Validate memeriksa parameter.
func (p LLMParams) Validate() error {
	switch {
	case p.Model == "":
		return errors.New("bench llm: --model wajib")
	case p.Prompts <= 0:
		return errors.New("bench llm: --prompts harus > 0")
	case p.Warmup < 0:
		return errors.New("bench llm: --warmup tidak boleh negatif")
	case p.PostsPerPrompt < 5 || p.PostsPerPrompt > 10:
		return errors.New("bench llm: --posts harus 5–10")
	case p.NumCtx <= 0:
		return errors.New("bench llm: --num-ctx harus > 0")
	}
	return nil
}

// Request menyusun permintaan /api/chat untuk sekumpulan post. keep_alive sengaja tidak diisi
// sehingga mengikuti OLLAMA_KEEP_ALIVE server.
func (p LLMParams) Request(posts []string) llm.ChatRequest {
	think := false
	opts := map[string]any{"num_ctx": p.NumCtx, "temperature": 0}
	if p.NumPredict > 0 {
		opts["num_predict"] = p.NumPredict
	}
	return llm.ChatRequest{
		Model:    p.Model,
		Messages: llm.BuildMessages(posts),
		Think:    &think,
		Format:   llm.ClassifySchema(len(posts)),
		Options:  opts,
	}
}

// LLMSample adalah ukuran satu prompt.
type LLMSample struct {
	Latency            time.Duration
	Posts              int
	PromptEvalCount    int
	PromptEvalDuration time.Duration
	EvalCount          int
	EvalDuration       time.Duration
	LoadDuration       time.Duration
	DoneReason         string
	JSONOK             bool // JSON terurai dengan struktur skema
	SchemaOK           bool // plus aturan isi (jumlah item, id, enum, batas kata)
	Err                string
	CallFailed         bool // permintaan HTTP sendiri gagal (bukan keluaran tidak valid)
	ThinkLeak          bool // ada blok penalaran (field thinking atau <think> di content) walau think:false
	Labels             []llm.Classification
}

// LLMResult adalah ringkasan bench LLM.
type LLMResult struct {
	Model            string         `json:"model"`
	Prompts          int            `json:"prompts"`
	PostsPerPrompt   int            `json:"posts_per_prompt"`
	NumCtx           int            `json:"num_ctx"`
	ColdLoadSec      float64        `json:"cold_load_sec"`      // load_duration prompt pemanasan pertama
	ColdFirstSec     float64        `json:"cold_first_sec"`     // latensi dinding prompt pertama (muat + jawab)
	WallSec          float64        `json:"wall_sec"`           // durasi dinding prompt terukur
	EvalTokPerSec    float64        `json:"eval_tok_per_sec"`   // Σeval_count / Σeval_duration
	PromptTokPerSec  float64        `json:"prompt_tok_per_sec"` // Σprompt_eval_count / Σprompt_eval_duration
	AvgPromptTokens  float64        `json:"avg_prompt_tokens"`
	AvgEvalTokens    float64        `json:"avg_eval_tokens"`
	P50LatencyMS     float64        `json:"p50_latency_ms"`
	P95LatencyMS     float64        `json:"p95_latency_ms"`
	ClassPerHour     float64        `json:"class_per_hour"`     // post di keluaran valid-skema per jam dinding
	PostsPerHourRaw  float64        `json:"posts_per_hour_raw"` // semua post yang dikirim per jam dinding
	JSONValidPct     float64        `json:"json_valid_pct"`
	SchemaValidPct   float64        `json:"schema_valid_pct"`
	DoneLength       int            `json:"done_length"` // prompt yang terpotong num_predict
	ThinkLeaks       int            `json:"think_leaks"` // prompt yang tetap membawa penalaran walau think:false
	Errors           []string       `json:"errors,omitempty"`
	SentimentCounts  map[string]int `json:"sentiment_counts"`
	OpiniPublikCount int            `json:"opini_publik_count"`
	// Diisi pemanggil (cmd) dari /api/ps dan nvidia-smi.
	GPUPercent      float64 `json:"gpu_percent"`
	ModelSizeMiB    float64 `json:"model_size_mib"`
	ModelVRAMMiB    float64 `json:"model_vram_mib"`
	VRAMBaseMiB     int     `json:"vram_base_mib"`
	VRAMPeakMiB     int     `json:"vram_peak_mib"`
	GPUTempMaxC     int     `json:"gpu_temp_max_c"`
	GPUPowerMaxW    float64 `json:"gpu_power_max_w"`
	GPUClockMaxMHz  int     `json:"gpu_clock_max_mhz"`
	VRAMSamples     int     `json:"vram_samples"`
	AvailRAMBeforeM int     `json:"avail_ram_before_mib,omitempty"`
	AvailRAMMinM    int     `json:"avail_ram_min_mib,omitempty"`
}

// RunLLM menjalankan pemanasan lalu mengukur Prompts prompt berurutan.
// Prompt yang galat (HTTP/timeout) dihitung sebagai tidak valid, bukan menghentikan bench.
func RunLLM(ctx context.Context, c Chatter, p LLMParams) (LLMResult, error) {
	if err := p.Validate(); err != nil {
		return LLMResult{}, err
	}
	posts := LLMPosts((p.Warmup+p.Prompts)*p.PostsPerPrompt, p.Seed)
	batch := func(i int) []string { return posts[i*p.PostsPerPrompt : (i+1)*p.PostsPerPrompt] }

	var cold LLMSample
	for i := 0; i < p.Warmup; i++ {
		s := runOne(ctx, c, p, batch(i))
		if i == 0 {
			cold = s
		}
		if i == 0 && s.CallFailed {
			return LLMResult{}, fmt.Errorf("bench llm: pemanasan pertama gagal: %s", s.Err)
		}
	}
	samples := make([]LLMSample, 0, p.Prompts)
	start := time.Now()
	for i := 0; i < p.Prompts; i++ {
		if err := ctx.Err(); err != nil {
			return LLMResult{}, err
		}
		samples = append(samples, runOne(ctx, c, p, batch(p.Warmup+i)))
	}
	res := SummarizeLLM(samples, time.Since(start))
	res.Model, res.PostsPerPrompt, res.NumCtx = p.Model, p.PostsPerPrompt, p.NumCtx
	res.ColdLoadSec = cold.LoadDuration.Seconds()
	res.ColdFirstSec = cold.Latency.Seconds()
	return res, nil
}

func runOne(ctx context.Context, c Chatter, p LLMParams, posts []string) LLMSample {
	t0 := time.Now()
	resp, err := c.Chat(ctx, p.Request(posts))
	s := LLMSample{Latency: time.Since(t0), Posts: len(posts)}
	if err != nil {
		s.Err, s.CallFailed = err.Error(), true
		return s
	}
	s.PromptEvalCount, s.PromptEvalDuration = resp.PromptEvalCount, time.Duration(resp.PromptEvalDuration)
	s.EvalCount, s.EvalDuration = resp.EvalCount, time.Duration(resp.EvalDuration)
	s.LoadDuration, s.DoneReason = time.Duration(resp.LoadDuration), resp.DoneReason
	s.ThinkLeak = resp.Message.Thinking != "" || strings.Contains(resp.Message.Content, "<think>")
	labels, verr := llm.ValidateClassification(resp.Message.Content, len(posts))
	s.Labels = labels
	switch {
	case verr == nil:
		s.JSONOK, s.SchemaOK = true, true
	case errors.Is(verr, llm.ErrJSON):
		s.Err = verr.Error()
	default:
		s.JSONOK = true
		s.Err = verr.Error()
	}
	return s
}

// SummarizeLLM menghitung statistik dari sampel terukur. wall = durasi dinding seluruh sampel.
func SummarizeLLM(samples []LLMSample, wall time.Duration) LLMResult {
	r := LLMResult{Prompts: len(samples), WallSec: wall.Seconds(), SentimentCounts: map[string]int{}}
	if len(samples) == 0 {
		return r
	}
	var evalN, promptN, postsAll, postsValid, jsonOK, schemaOK int
	var evalD, promptD time.Duration
	lat := make([]time.Duration, 0, len(samples))
	for _, s := range samples {
		lat = append(lat, s.Latency)
		evalN += s.EvalCount
		evalD += s.EvalDuration
		promptN += s.PromptEvalCount
		promptD += s.PromptEvalDuration
		postsAll += s.Posts
		if s.DoneReason == "length" {
			r.DoneLength++
		}
		if s.ThinkLeak {
			r.ThinkLeaks++
		}
		if s.JSONOK {
			jsonOK++
		}
		if s.SchemaOK {
			schemaOK++
			postsValid += s.Posts
			for _, l := range s.Labels {
				r.SentimentCounts[l.Sentimen]++
				if l.OpiniPublik {
					r.OpiniPublikCount++
				}
			}
		}
		if s.Err != "" && len(r.Errors) < 5 {
			r.Errors = append(r.Errors, s.Err)
		}
	}
	n := float64(len(samples))
	if evalD > 0 {
		r.EvalTokPerSec = float64(evalN) / evalD.Seconds()
	}
	if promptD > 0 {
		r.PromptTokPerSec = float64(promptN) / promptD.Seconds()
	}
	r.AvgEvalTokens = float64(evalN) / n
	r.AvgPromptTokens = float64(promptN) / n
	r.P50LatencyMS = percentileMS(lat, 0.50)
	r.P95LatencyMS = percentileMS(lat, 0.95)
	r.JSONValidPct = 100 * float64(jsonOK) / n
	r.SchemaValidPct = 100 * float64(schemaOK) / n
	if w := wall.Hours(); w > 0 {
		r.ClassPerHour = float64(postsValid) / w
		r.PostsPerHourRaw = float64(postsAll) / w
	}
	return r
}

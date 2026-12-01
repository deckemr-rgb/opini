package gpuown

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/llm"
)

func TestOutranks(t *testing.T) {
	cases := []struct {
		ka   Kind
		pa   int
		kb   Kind
		pb   int
		want bool
	}{
		{KindEncoder, 1, KindWhisper, 4, true},  // sentimen sesi live > whisper
		{KindEncoder, 4, KindWhisper, 4, true},  // priority sama: encoder > whisper
		{KindEncoder, 4, KindLLM, 4, true},      // encoder > llm
		{KindLLM, 4, KindWhisper, 4, true},      // llm > whisper
		{KindWhisper, 4, KindEncoder, 4, false}, // whisper tidak merebut encoder
		{KindEncoder, 4, KindLLM, 3, false},     // priority lebih kecil menang
		{KindEncoder, 1, KindEncoder, 1, false}, // tidak lebih berhak dari dirinya
		{KindEncoder, 0, KindWhisper, 4, true},  // priority tidak valid → 4
	}
	for _, c := range cases {
		if got := Outranks(c.ka, c.pa, c.kb, c.pb); got != c.want {
			t.Errorf("Outranks(%s,%d,%s,%d) = %v, ingin %v", c.ka, c.pa, c.kb, c.pb, got, c.want)
		}
	}
}

func TestSnoozeFor(t *testing.T) {
	cases := []struct {
		err     error
		snoozes int
		d       time.Duration
		ok      bool
	}{
		{ErrSesiAktif, 0, SessionSnooze, true},
		{&WaitError{Holder: KindWhisper, Preempting: true, Snooze: PreemptSnooze}, 0, PreemptSnooze, true},
		{&WaitError{Holder: KindLLM}, 0, WaitSnooze, true},
		{errors.Join(errors.New("x"), ErrVRAMKurang), 999, VRAMSnooze, true},
		{ErrVRAMTakDiketahui, VRAMUnknownMaxSnoozes - 1, VRAMSnooze, true},
		{ErrVRAMTakDiketahui, VRAMUnknownMaxSnoozes, 0, false},
		{ErrMelebihiAnggaran, 0, 0, false},
		{errors.New("lain"), 0, 0, false},
		{nil, 0, 0, false},
	}
	for i, c := range cases {
		d, ok := SnoozeFor(c.err, c.snoozes)
		if d != c.d || ok != c.ok {
			t.Errorf("kasus %d (%v): dapat %v %v, ingin %v %v", i, c.err, d, ok, c.d, c.ok)
		}
	}
	var we *WaitError
	if !errors.As(error(&WaitError{}), &we) || !errors.Is(&WaitError{}, ErrGPUDipakai) {
		t.Fatal("WaitError harus membungkus ErrGPUDipakai")
	}
}

func TestParseSMIDanCheckFit(t *testing.T) {
	v, err := ParseSMI("8188, 2544, 5462\n")
	if err != nil || v != (VRAM{TotalMB: 8188, UsedMB: 2544, FreeMB: 5462}) {
		t.Fatalf("ParseSMI: %+v %v", v, err)
	}
	for _, bad := range []string{"", "N/A, N/A, N/A", "8188, 2544", "0, 0, 0", "8000, 9000, 5000", "8188, -1, 5000"} {
		if _, err := ParseSMI(bad); err == nil {
			t.Errorf("ParseSMI(%q) mestinya galat", bad)
		}
	}
	// encoder 1.500 MB di GPU desktop 2,5 GB: muat
	if err := CheckFit(v, 1500, DefaultBudgetMB, DefaultReserveMB); err != nil {
		t.Fatalf("mestinya muat: %v", err)
	}
	// bebas cukup tapi pemakaian total melewati anggaran 7 GB (LLM 9B: ADR-014)
	if err := CheckFit(VRAM{TotalMB: 8188, UsedMB: 2900, FreeMB: 5288}, 4900, DefaultBudgetMB, DefaultReserveMB); !errors.Is(err, ErrVRAMKurang) {
		t.Fatalf("melewati anggaran mestinya ErrVRAMKurang, dapat %v", err)
	}
	// cadangan 500 MB wajib
	if err := CheckFit(VRAM{TotalMB: 8188, UsedMB: 6300, FreeMB: 1888}, 1500, 0, DefaultReserveMB); !errors.Is(err, ErrVRAMKurang) {
		t.Fatalf("cadangan kurang mestinya ErrVRAMKurang, dapat %v", err)
	}
	// hanya FreeMB diketahui: anggaran dilewati, cadangan tetap dicek
	if err := CheckFit(VRAM{FreeMB: 2100}, 1500, DefaultBudgetMB, DefaultReserveMB); err != nil {
		t.Fatalf("FreeMB saja: %v", err)
	}
}

func TestNvidiaSMIProbe(t *testing.T) {
	orig := smiRun
	defer func() { smiRun = orig }()
	smiRun = func(context.Context) (string, error) { return "8188, 3000, 5188", nil }
	v, err := NvidiaSMI(context.Background())
	if err != nil || v.FreeMB != 5188 {
		t.Fatalf("probe: %+v %v", v, err)
	}
	smiRun = func(context.Context) (string, error) { return "", errors.New("exit status 9") }
	if _, err := NvidiaSMI(context.Background()); !errors.Is(err, ErrVRAMTakDiketahui) {
		t.Fatalf("nvidia-smi gagal mestinya ErrVRAMTakDiketahui, dapat %v", err)
	}
	smiRun = func(context.Context) (string, error) { return "[N/A]", nil }
	if _, err := NvidiaSMI(context.Background()); !errors.Is(err, ErrVRAMTakDiketahui) {
		t.Fatalf("keluaran rusak mestinya ErrVRAMTakDiketahui, dapat %v", err)
	}
}

func TestBudgetFromEnv(t *testing.T) {
	for in, want := range map[string]int{"": DefaultBudgetMB, "abc": DefaultBudgetMB, "4000": DefaultBudgetMB,
		"6656": 6656, "7000": 7000, "20000": 8192} {
		t.Setenv("OPINI_GPU_BUDGET_MB", in)
		if got := BudgetFromEnv(); got != want {
			t.Errorf("OPINI_GPU_BUDGET_MB=%q → %d, ingin %d", in, got, want)
		}
	}
}

// fakeOllama /api/ps + /api/generate keep_alive:0 (melepas model setelah `delay` panggilan ps).
type fakeOllama struct {
	mu       sync.Mutex
	loaded   []string
	unloaded []string
	stuck    bool // model tidak pernah lepas
}

func (f *fakeOllama) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/ps", func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		ms := []map[string]any{}
		for _, m := range f.loaded {
			ms = append(ms, map[string]any{"name": m, "model": m, "size_vram": 5 << 30})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"models": ms})
	})
	mux.HandleFunc("/api/generate", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model     string `json:"model"`
			KeepAlive *int   `json:"keep_alive"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		defer f.mu.Unlock()
		if body.KeepAlive == nil || *body.KeepAlive != 0 {
			http.Error(w, "keep_alive harus 0", 400)
			return
		}
		f.unloaded = append(f.unloaded, body.Model)
		if !f.stuck {
			out := f.loaded[:0]
			for _, m := range f.loaded {
				if m != body.Model {
					out = append(out, m)
				}
			}
			f.loaded = out
		}
		_, _ = w.Write([]byte(`{"done":true}`))
	})
	return mux
}

func TestOllamaUnloader(t *testing.T) {
	ctx := context.Background()
	fo := &fakeOllama{loaded: []string{"sealion-e2b:q4_k_m"}}
	srv := httptest.NewServer(fo.handler())
	defer srv.Close()
	h := OllamaUnloader(llm.New(srv.URL, 2*time.Second), nil)
	if err := h(ctx); err != nil {
		t.Fatalf("unload: %v", err)
	}
	if len(fo.unloaded) != 1 || fo.unloaded[0] != "sealion-e2b:q4_k_m" || len(fo.loaded) != 0 {
		t.Fatalf("unloaded=%v loaded=%v", fo.unloaded, fo.loaded)
	}
	// tidak ada model: tanpa permintaan unload
	if err := h(ctx); err != nil || len(fo.unloaded) != 1 {
		t.Fatalf("tanpa model: %v %v", err, fo.unloaded)
	}
	// model macet → galat setelah batas tunggu (pengambilalihan ditunda)
	orig := ollamaUnloadWait
	ollamaUnloadWait = 300 * time.Millisecond
	defer func() { ollamaUnloadWait = orig }()
	fo.loaded, fo.stuck = []string{"sealion-9b:q4_k_m"}, true
	if err := h(ctx); err == nil {
		t.Fatal("model yang tidak lepas mestinya galat")
	}
	// Ollama mati: bukan galat
	srv.Close()
	if err := h(ctx); err != nil {
		t.Fatalf("Ollama mati mestinya nil, dapat %v", err)
	}
}

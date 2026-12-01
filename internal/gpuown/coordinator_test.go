package gpuown

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

// fakeGPU GPU tiruan: VRAM terpakai bertambah saat pemakai memuat model dan berkurang saat hook
// pelepasan berjalan. Probe membacanya seperti nvidia-smi.
type fakeGPU struct {
	mu      sync.Mutex
	total   int
	base    int // desktop
	loaded  map[string]int
	fail    bool
	probes  int
	journal []string
}

func newFakeGPU() *fakeGPU {
	return &fakeGPU{total: 8188, base: 2500, loaded: map[string]int{}}
}

func (g *fakeGPU) probe(context.Context) (VRAM, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.probes++
	if g.fail {
		return VRAM{}, errors.New("nvidia-smi: exit status 9")
	}
	used := g.base
	for _, mb := range g.loaded {
		used += mb
	}
	return VRAM{TotalMB: g.total, UsedMB: used, FreeMB: g.total - used}, nil
}

func (g *fakeGPU) load(name string, mb int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.loaded[name] = mb
	g.journal = append(g.journal, "muat "+name)
}

func (g *fakeGPU) hook(name string) Hook {
	return func(context.Context) error {
		g.mu.Lock()
		defer g.mu.Unlock()
		delete(g.loaded, name)
		g.journal = append(g.journal, "lepas "+name)
		return nil
	}
}

func (g *fakeGPU) log() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.journal...)
}

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	u := testpg.Start(t)
	pool, err := store.Open(context.Background(), u)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

type sess struct{ v atomic.Bool }

func (s *sess) fn(context.Context) (bool, error) { return s.v.Load(), nil }

func newCoord(pool *pgxpool.Pool, inst string, g *fakeGPU, s *sess) *Coordinator {
	return &Coordinator{
		DB: pool, Instance: inst, Log: slog.New(slog.DiscardHandler), Probe: g.probe,
		SessionActive: s.fn, IdleGrace: 50 * time.Millisecond, Poll: 50 * time.Millisecond,
		Release: map[Kind]Hook{}, Prepare: map[Kind]Hook{},
	}
}

func readHolder(t *testing.T, pool *pgxpool.Pool) (Kind, string, bool) {
	t.Helper()
	st, err := ReadStatus(context.Background(), pool, func(context.Context) (bool, error) { return false, nil })
	if err != nil {
		t.Fatal(err)
	}
	if !st.Live {
		return "", "", false
	}
	return st.Holder, st.Instance, true
}

// Satu skenario utuh dengan dua proses (opini-gpu: encoder + llm; opini.exe: whisper) di DB yang sama.
func TestPemilikTunggalGPU(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	g := newFakeGPU()
	s := &sess{}

	gpu := newCoord(pool, "opini-gpu@test#1", g, s)
	gpu.Release[KindEncoder] = g.hook("ort")
	gpu.Release[KindLLM] = g.hook("ollama")
	gpu.Prepare[KindEncoder] = g.hook("ollama") // unload Ollama sebelum VRAM diukur
	host := newCoord(pool, "opini.exe@test#2", g, s)
	host.Release[KindWhisper] = g.hook("whisper")

	t.Run("whisper memegang, encoder sesi live merebut", func(t *testing.T) {
		ww, err := host.Acquire(ctx, Request{Kind: KindWhisper, Priority: 4, NeedMB: 1300})
		if err != nil {
			t.Fatalf("whisper acquire: %v", err)
		}
		g.load("whisper", 1100)
		if k, inst, ok := readHolder(t, pool); !ok || k != KindWhisper || inst != host.Instance {
			t.Fatalf("holder %q %q %v", k, inst, ok)
		}

		_, err = gpu.Acquire(ctx, Request{Kind: KindEncoder, Priority: 1, NeedMB: 1500})
		var we *WaitError
		if !errors.As(err, &we) || !we.Preempting || we.Holder != KindWhisper {
			t.Fatalf("encoder sesi mestinya menunggu sambil meminta whisper melepas, dapat %v", err)
		}
		if d, ok := SnoozeFor(err, 0); !ok || d != PreemptSnooze {
			t.Fatalf("snooze %v %v", d, ok)
		}
		// opini.exe melihat penunggu lebih berhak → pekerjaan whisper diminta berhenti
		host.Tick(ctx)
		select {
		case <-ww.Preempted():
		default:
			t.Fatal("whisper aktif mestinya diminta berhenti")
		}
		// selama whisper masih aktif, lease belum berpindah dan VRAM whisper belum dilepas
		if k, _, _ := readHolder(t, pool); k != KindWhisper {
			t.Fatalf("lease berpindah sebelum whisper selesai: %q", k)
		}
		wctx, cancel := ww.Context(ctx)
		<-wctx.Done() // pekerjaan whisper membatalkan dirinya
		cancel()
		ww.End()
		host.Tick(ctx)
		if k, _, ok := readHolder(t, pool); ok {
			t.Fatalf("lease mestinya bebas setelah whisper berhenti, dapat %q", k)
		}
		// proses whisper yang sama tidak boleh langsung mengambil lagi: encoder sesi lebih berhak
		if _, err := host.Acquire(ctx, Request{Kind: KindWhisper, Priority: 4, NeedMB: 1300}); !errors.Is(err, ErrGPUDipakai) {
			t.Fatalf("whisper mestinya memberi jalan, dapat %v", err)
		}
		w, err := gpu.Acquire(ctx, Request{Kind: KindEncoder, Priority: 1, NeedMB: 1500})
		if err != nil {
			t.Fatalf("encoder setelah whisper lepas: %v", err)
		}
		g.load("ort", 1100)
		w.End()
		j := g.log()
		want := []string{"muat whisper", "lepas whisper", "lepas ollama", "muat ort"}
		if len(j) != len(want) {
			t.Fatalf("urutan VRAM %v, ingin %v", j, want)
		}
		for i := range want {
			if j[i] != want[i] {
				t.Fatalf("urutan VRAM %v, ingin %v", j, want)
			}
		}
	})

	t.Run("encoder lengket, melepas ke whisper hanya saat menganggur", func(t *testing.T) {
		// encoder memegang (dari subtest sebelumnya) dan sedang bekerja
		w, err := gpu.Acquire(ctx, Request{Kind: KindEncoder, Priority: 4, NeedMB: 300})
		if err != nil {
			t.Fatal(err)
		}
		probes := g.probes
		_, err = host.Acquire(ctx, Request{Kind: KindWhisper, Priority: 4, NeedMB: 1300})
		var we *WaitError
		if !errors.As(err, &we) || we.Preempting || we.Snooze != WaitSnooze {
			t.Fatalf("whisper mestinya menunggu tanpa merebut, dapat %v", err)
		}
		gpu.Tick(ctx)
		select {
		case <-w.Preempted():
			t.Fatal("encoder tidak boleh diminta berhenti oleh whisper")
		default:
		}
		w.End()
		gpu.Tick(ctx) // baru menganggur < IdleGrace
		if k, _, _ := readHolder(t, pool); k != KindEncoder {
			t.Fatalf("encoder melepas terlalu cepat: %q", k)
		}
		time.Sleep(80 * time.Millisecond)
		gpu.Tick(ctx)
		if _, _, ok := readHolder(t, pool); ok {
			t.Fatal("encoder menganggur mestinya melepas ke penunggu")
		}
		if g.probes != probes {
			t.Fatal("jalur lengket tidak boleh memanggil nvidia-smi")
		}
		ww, err := host.Acquire(ctx, Request{Kind: KindWhisper, Priority: 4, NeedMB: 1300})
		if err != nil {
			t.Fatalf("whisper setelah encoder lepas: %v", err)
		}
		g.load("whisper", 1100)
		ww.End()
	})

	t.Run("sesi live: whisper dan LLM ditolak, pemilik whisper melepas", func(t *testing.T) {
		s.v.Store(true)
		defer s.v.Store(false)
		if _, err := gpu.Acquire(ctx, Request{Kind: KindLLM, Priority: 4, NeedMB: 2400}); !errors.Is(err, ErrSesiAktif) {
			t.Fatalf("LLM saat sesi aktif: %v", err)
		}
		if d, ok := SnoozeFor(ErrSesiAktif, 0); !ok || d != 60*time.Second {
			t.Fatal("snooze sesi 60 s")
		}
		if _, err := host.Acquire(ctx, Request{Kind: KindWhisper, Priority: 4, NeedMB: 1300}); !errors.Is(err, ErrSesiAktif) {
			t.Fatalf("whisper saat sesi aktif: %v", err)
		}
		// whisper masih memegang (menganggur) dari subtest sebelumnya → dilepas tanpa penunggu
		host.Tick(ctx)
		if _, _, ok := readHolder(t, pool); ok {
			t.Fatal("whisper menganggur mestinya melepas GPU saat sesi live aktif")
		}
		if _, ok := g.loaded["whisper"]; ok {
			t.Fatal("whisper-server mestinya dihentikan")
		}
		// encoder tetap boleh
		w, err := gpu.Acquire(ctx, Request{Kind: KindEncoder, Priority: 1, NeedMB: 1500})
		if err != nil {
			t.Fatalf("encoder saat sesi aktif: %v", err)
		}
		w.End()
	})

	t.Run("perpindahan encoder ke LLM di proses yang sama menutup sesi ORT", func(t *testing.T) {
		g.load("ort", 1100)
		w, err := gpu.Acquire(ctx, Request{Kind: KindLLM, Priority: 4, NeedMB: 2400})
		if err != nil {
			t.Fatalf("LLM: %v", err)
		}
		if _, ok := g.loaded["ort"]; ok {
			t.Fatal("sesi ORT mestinya ditutup sebelum LLM")
		}
		if k, _, _ := readHolder(t, pool); k != KindLLM {
			t.Fatalf("holder %q", k)
		}
		g.load("ollama", 2300)
		w.End()
		// encoder batch kembali: Ollama di-unload (hook Release llm) sebelum sesi ORT
		w, err = gpu.Acquire(ctx, Request{Kind: KindEncoder, Priority: 4, NeedMB: 1500})
		if err != nil {
			t.Fatalf("encoder setelah LLM: %v", err)
		}
		if _, ok := g.loaded["ollama"]; ok {
			t.Fatal("Ollama mestinya di-unload sebelum encoder")
		}
		w.End()
	})

	t.Run("VRAM fail-closed dan anggaran", func(t *testing.T) {
		gpu.Close(ctx)
		g.mu.Lock()
		g.fail = true
		g.mu.Unlock()
		_, err := gpu.Acquire(ctx, Request{Kind: KindEncoder, Priority: 1, NeedMB: 1500})
		if !errors.Is(err, ErrVRAMTakDiketahui) {
			t.Fatalf("nvidia-smi gagal mestinya ErrVRAMTakDiketahui, dapat %v", err)
		}
		if _, _, ok := readHolder(t, pool); ok {
			t.Fatal("GPU tidak boleh diambil tanpa tahu VRAM")
		}
		g.mu.Lock()
		g.fail = false
		g.base = 6000 // aplikasi lain memakai VRAM
		g.mu.Unlock()
		if _, err := gpu.Acquire(ctx, Request{Kind: KindEncoder, Priority: 1, NeedMB: 1500}); !errors.Is(err, ErrVRAMKurang) {
			t.Fatalf("VRAM kurang: %v", err)
		}
		if _, err := gpu.Acquire(ctx, Request{Kind: KindLLM, Priority: 4, NeedMB: 7000}); !errors.Is(err, ErrMelebihiAnggaran) {
			t.Fatalf("melebihi anggaran: %v", err)
		} else if _, ok := SnoozeFor(err, 0); ok {
			t.Fatal("melebihi anggaran bukan galat tunda")
		}
		g.mu.Lock()
		g.base = 2500
		g.mu.Unlock()
	})

	t.Run("lease kedaluwarsa saat pemilik mati", func(t *testing.T) {
		dead := newCoord(pool, "opini-gpu@mati#3", g, s)
		dead.LeaseTTL = 300 * time.Millisecond
		dead.Release[KindEncoder] = g.hook("ort-mati")
		w, err := dead.Acquire(ctx, Request{Kind: KindEncoder, Priority: 4, NeedMB: 1500})
		if err != nil {
			t.Fatal(err)
		}
		g.load("ort-mati", 1100)
		if _, err := host.Acquire(ctx, Request{Kind: KindWhisper, Priority: 4, NeedMB: 1300}); !errors.Is(err, ErrGPUDipakai) {
			t.Fatalf("whisper mestinya menunggu, dapat %v", err)
		}
		time.Sleep(450 * time.Millisecond) // pemilik tidak memperpanjang (mati)
		ww, err := host.Acquire(ctx, Request{Kind: KindWhisper, Priority: 4, NeedMB: 1300})
		if err != nil {
			t.Fatalf("whisper setelah lease kedaluwarsa: %v", err)
		}
		// pemilik lama hidup lagi: sadar lease hilang → pekerjaan diminta berhenti, VRAM lokal dilepas
		dead.Tick(ctx)
		select {
		case <-w.Preempted():
		default:
			t.Fatal("pekerjaan pemilik lama mestinya diminta berhenti")
		}
		w.End()
		dead.Tick(ctx)
		if _, ok := g.loaded["ort-mati"]; ok {
			t.Fatal("VRAM pemilik lama mestinya dilepas")
		}
		if k, inst, _ := readHolder(t, pool); k != KindWhisper || inst != host.Instance {
			t.Fatalf("lease whisper tidak boleh terganggu: %q %q", k, inst)
		}
		ww.End()
		host.Close(ctx)
	})
}

// Run: pemilik yang diminta berhenti melepas GPU segera setelah End (tanpa menunggu Poll).
func TestRunMelepasSegera(t *testing.T) {
	pool := testPool(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g := newFakeGPU()
	s := &sess{}
	host := newCoord(pool, "opini.exe@run#1", g, s)
	host.Poll = 200 * time.Millisecond
	host.Release[KindWhisper] = g.hook("whisper")
	gpu := newCoord(pool, "opini-gpu@run#2", g, s)
	done := make(chan struct{})
	go func() { host.Run(ctx); close(done) }()

	ww, err := host.Acquire(ctx, Request{Kind: KindWhisper, Priority: 4, NeedMB: 1300})
	if err != nil {
		t.Fatal(err)
	}
	g.load("whisper", 1100)
	start := time.Now()
	if _, err := gpu.Acquire(ctx, Request{Kind: KindEncoder, Priority: 1, NeedMB: 1500}); !errors.Is(err, ErrGPUDipakai) {
		t.Fatalf("mestinya menunggu: %v", err)
	}
	select {
	case <-ww.Preempted():
	case <-time.After(2 * time.Second):
		t.Fatal("Run tidak meminta whisper berhenti")
	}
	ww.End()
	deadline := time.Now().Add(2 * time.Second)
	var w *Work
	for time.Now().Before(deadline) {
		if w, err = gpu.Acquire(ctx, Request{Kind: KindEncoder, Priority: 1, NeedMB: 1500}); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if w == nil {
		t.Fatalf("encoder tidak memperoleh GPU: %v", err)
	}
	if d := time.Since(start); d > 1500*time.Millisecond {
		t.Fatalf("perpindahan terlalu lama: %v", d)
	}
	w.End()
	gpu.Close(context.Background())
	// whisper memegang lagi, lalu proses berhenti: Run selesai, Close melepas lease + hook
	ww, err = host.Acquire(context.Background(), Request{Kind: KindWhisper, Priority: 4, NeedMB: 1300})
	if err != nil {
		t.Fatal(err)
	}
	ww.End()
	cancel()
	<-done
	host.Close(context.Background())
	if k, _ := host.Held(); k != "" {
		t.Fatalf("host masih memegang %q setelah Close", k)
	}
	if _, _, ok := readHolder(t, pool); ok {
		t.Fatal("lease mestinya kosong setelah Close")
	}
}

// Lease milik proses ini kedaluwarsa (Tick sempat tidak memperpanjang) selagi sesi ORT masih termuat:
// Acquire jenis lain di proses yang sama wajib menjalankan hook Release jenis lama dulu, bukan menimpa
// c.held (dua pemakai VRAM sekaligus melanggar §2.3).
func TestLeaseSendiriKedaluwarsaPindahJenis(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	g := newFakeGPU()
	s := &sess{}
	gpu := newCoord(pool, "opini-gpu@exp#1", g, s)
	gpu.LeaseTTL = 200 * time.Millisecond
	gpu.Release[KindEncoder] = g.hook("ort")
	gpu.Release[KindLLM] = g.hook("ollama")

	w, err := gpu.Acquire(ctx, Request{Kind: KindEncoder, Priority: 4, NeedMB: 1500})
	if err != nil {
		t.Fatal(err)
	}
	g.load("ort", 1100)
	w.End()
	time.Sleep(350 * time.Millisecond) // Run tidak memperpanjang: lease kedaluwarsa
	if _, _, ok := readHolder(t, pool); ok {
		t.Fatal("lease mestinya sudah kedaluwarsa")
	}
	wl, err := gpu.Acquire(ctx, Request{Kind: KindLLM, Priority: 4, NeedMB: 2400})
	if err != nil {
		t.Fatalf("LLM: %v", err)
	}
	defer wl.End()
	if _, ok := g.loaded["ort"]; ok {
		t.Fatalf("sesi ORT mestinya ditutup sebelum LLM mengambil GPU (jurnal %v)", g.log())
	}
	if k, _ := gpu.Held(); k != KindLLM {
		t.Fatalf("held %q", k)
	}
}

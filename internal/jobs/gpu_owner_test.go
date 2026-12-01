package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/opini-riset/opini/internal/gpuown"
	"github.com/opini-riset/opini/internal/nlp"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

// eventLog jurnal urutan kejadian GPU tiruan.
type eventLog struct {
	mu sync.Mutex
	ev []string
}

func (l *eventLog) add(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ev = append(l.ev, s)
}

func (l *eventLog) list() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.ev...)
}

func (l *eventLog) index(s string) int { return slices.Index(l.list(), s) }

// ownerTestWorker meniru sentimentWorker (gpu_worker_gpu.go): priority job + pemetaan snooze.
type ownerTestWorker struct {
	river.WorkerDefaults[SentimentArgs]
	p *SentimentProcessor
}

func (w *ownerTestWorker) Work(ctx context.Context, job *river.Job[SentimentArgs]) error {
	_, err := w.p.ProcessPriority(ctx, job.Args, job.Priority)
	if err != nil {
		var m struct {
			Snoozes int `json:"snoozes"`
		}
		_ = json.Unmarshal(job.Metadata, &m)
		if d, ok := SentimentSnooze(err, m.Snoozes); ok {
			return river.JobSnooze(d)
		}
	}
	return err
}

// Uji integrasi GPU tiruan (PROMPT §2.3 + §5.4): whisper-server (opini.exe) sedang mentranskrip saat sesi
// pencarian live meng-enqueue sentimen priority 1. Koordinator harus: menunda sentimen, meminta whisper
// berhenti, menghentikan whisper-server, unload Ollama, baru membuat sesi ORT — dan label muncul ≤ 15 s.
// Selama job sesi belum selesai, whisper ditolak (sesi aktif). Perilaku r2 tetap: snooze tanpa attempt.
func TestSentimenSesiMerebutGPUDariWhisper(t *testing.T) {
	u := testpg.Start(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pool, err := store.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := MigrateRiver(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	ev := &eventLog{}

	// GPU tiruan: desktop 2.500 MiB + model yang termuat
	var gmu sync.Mutex
	loaded := map[string]int{"ollama": 2300}
	probe := func(context.Context) (gpuown.VRAM, error) {
		gmu.Lock()
		defer gmu.Unlock()
		used := 2500
		for _, mb := range loaded {
			used += mb
		}
		return gpuown.VRAM{TotalMB: 8188, UsedMB: used, FreeMB: 8188 - used}, nil
	}
	setLoaded := func(name string, mb int) {
		gmu.Lock()
		defer gmu.Unlock()
		if mb == 0 {
			delete(loaded, name)
		} else {
			loaded[name] = mb
		}
	}

	// Ollama tiruan: satu model termuat sampai keep_alive:0
	var omu sync.Mutex
	ollamaModels := []string{"sealion-e2b:q4_k_m"}
	oll := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		omu.Lock()
		defer omu.Unlock()
		switch r.URL.Path {
		case "/api/ps":
			ms := []map[string]any{}
			for _, m := range ollamaModels {
				ms = append(ms, map[string]any{"name": m, "model": m})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"models": ms})
		case "/api/generate":
			var b struct {
				KeepAlive *int `json:"keep_alive"`
			}
			_ = json.NewDecoder(r.Body).Decode(&b)
			if b.KeepAlive != nil && *b.KeepAlive == 0 {
				ollamaModels = nil
				setLoaded("ollama", 0)
				ev.add("unload ollama")
			}
			_, _ = w.Write([]byte(`{"done":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer oll.Close()

	fc := &fakeClassifier{}
	p := &SentimentProcessor{
		DB: pool, Log: log,
		NewClassifier: func(context.Context) (nlp.Classifier, error) {
			ev.add("sesi ort")
			setLoaded("ort", 1100)
			return fc, nil
		},
		FreeVRAM: func(ctx context.Context) (int, error) {
			v, err := probe(ctx)
			return v.FreeMB, err
		},
		NeedSessionMB: 1500, NeedBatchMB: 300,
	}
	own, err := NewGPUOwner(ctx, GPUOwnerOptions{Pool: pool, Log: log, OllamaURL: oll.URL, Probe: probe, Sentiment: p})
	if err != nil || own == nil {
		t.Fatalf("NewGPUOwner: %v %v", own, err)
	}
	own.Poll, own.IdleGrace = 100*time.Millisecond, 200*time.Millisecond
	if p.GPU == nil {
		t.Fatal("processor mestinya terpasang ke koordinator")
	}

	// opini.exe: whisper-server sedang mentranskrip (SessionActive = SQL bawaan)
	host := &gpuown.Coordinator{DB: pool, Instance: "opini.exe@uji#1", Log: log, Probe: probe, Poll: 100 * time.Millisecond,
		Release: map[gpuown.Kind]gpuown.Hook{gpuown.KindWhisper: func(context.Context) error {
			ev.add("stop whisper")
			setLoaded("whisper", 0)
			return nil
		}}}
	ww, err := host.Acquire(ctx, gpuown.Request{Kind: gpuown.KindWhisper, Priority: 4, NeedMB: 1300})
	if err != nil {
		t.Fatalf("whisper acquire: %v", err)
	}
	setLoaded("whisper", 1100)
	transcribeDone := make(chan struct{})
	go func() {
		defer close(transcribeDone)
		wctx, wcancel := ww.Context(ctx)
		defer wcancel()
		<-wctx.Done() // transkripsi panjang, berhenti hanya bila diminta
		ev.add("whisper dibatalkan")
		ww.End()
	}()
	go host.Run(ctx)
	go own.Run(ctx)

	ws := river.NewWorkers()
	river.AddWorker(ws, &ownerTestWorker{p: p})
	rc, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Logger: log, Workers: ws, Queues: map[string]river.QueueConfig{QueueGPU: {MaxWorkers: 1}},
		FetchCooldown: 50 * time.Millisecond, FetchPollInterval: 100 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := rc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		sctx, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		_ = rc.Stop(sctx)
	}()

	var pks []int64
	for _, s := range []string{"bagus", "buruk", "biasa"} {
		var pk int64
		if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, title, text, text_norm, collector)
			VALUES ('news', $1, $1, $1, '', $2, $2, 'gdelt') RETURNING post_pk`, "https://x.test/"+s, "pelayanan "+s).Scan(&pk); err != nil {
			t.Fatal(err)
		}
		pks = append(pks, pk)
	}
	start := time.Now()
	if err := EnqueueSentiment(ctx, pool, "22222222-2222-2222-2222-222222222222", pks, PrioritySession); err != nil {
		t.Fatal(err)
	}

	// selama job sesi menunggu, whisper/LLM ditolak (SessionActiveSQL: job gpu priority 1 belum selesai)
	if _, err := host.Acquire(ctx, gpuown.Request{Kind: gpuown.KindWhisper, Priority: 4, NeedMB: 1300}); !errors.Is(err, gpuown.ErrSesiAktif) {
		t.Fatalf("whisper saat sentimen sesi antre mestinya ErrSesiAktif, dapat %v", err)
	}

	deadline := time.Now().Add(15 * time.Second)
	var n int
	for time.Now().Before(deadline) {
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM labels WHERE task = $1 AND post_pk = ANY($2)`, SentimentTask, pks).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == len(pks) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	elapsed := time.Since(start)
	if n != len(pks) {
		t.Fatalf("label sentimen sesi %d/%d setelah %v (kejadian %v)", n, len(pks), elapsed, ev.list())
	}
	t.Logf("sentimen sesi berlabel dalam %v; kejadian: %v", elapsed.Round(time.Millisecond), ev.list())
	<-transcribeDone

	// urutan wajib: whisper berhenti → whisper-server mati → Ollama unload → sesi ORT
	order := []string{"whisper dibatalkan", "stop whisper", "unload ollama", "sesi ort"}
	prev := -1
	for _, e := range order {
		i := ev.index(e)
		if i < 0 || i < prev {
			t.Fatalf("urutan kejadian %v, ingin %v", ev.list(), order)
		}
		prev = i
	}
	if k, _ := own.Held(); k != gpuown.KindEncoder {
		t.Fatalf("opini-gpu mestinya memegang GPU sebagai encoder, dapat %q", k)
	}
	// snooze tidak memakai attempt (r2): job selesai pada attempt 1
	var attempt int
	var state string
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if err := pool.QueryRow(ctx, `SELECT attempt, state FROM river_job WHERE kind = 'sentiment' ORDER BY id DESC LIMIT 1`).Scan(&attempt, &state); err != nil {
			t.Fatal(err)
		}
		if state != "running" {
			break
		}
	}
	if state != "completed" || attempt != 1 {
		t.Fatalf("job sentimen state=%s attempt=%d", state, attempt)
	}

	// sesi pencarian berjalan juga menahan whisper (SQL bawaan)
	if _, err := pool.Exec(ctx, `INSERT INTO search_sessions (id, query, mode) VALUES (gen_random_uuid(), 'banjir', 'cepat')`); err != nil {
		t.Fatal(err)
	}
	if _, err := host.Acquire(ctx, gpuown.Request{Kind: gpuown.KindWhisper, Priority: 4, NeedMB: 1300}); !errors.Is(err, gpuown.ErrSesiAktif) {
		t.Fatalf("whisper saat sesi berjalan: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE search_sessions SET status = 'selesai'`); err != nil {
		t.Fatal(err)
	}
	// sesi selesai: whisper boleh mengantre lagi; encoder yang menganggur melepas GPU (sesi ORT ditutup)
	var got bool
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		w, err := host.Acquire(ctx, gpuown.Request{Kind: gpuown.KindWhisper, Priority: 4, NeedMB: 1300})
		if err == nil {
			w.End()
			got = true
			break
		}
		if !errors.Is(err, gpuown.ErrGPUDipakai) {
			t.Fatalf("whisper setelah sesi selesai: %v", err)
		}
	}
	if !got {
		t.Fatal("whisper tidak memperoleh GPU setelah encoder menganggur")
	}
	if !fc.closed {
		t.Fatal("sesi ORT mestinya ditutup sebelum whisper memakai GPU")
	}
}

// Tanpa tabel lease (opini.exe belum dimigrasi): koordinator nonaktif, processor tetap jalan seperti r2.
func TestNewGPUOwnerTanpaTabel(t *testing.T) {
	u := testpg.StartRaw(t)
	ctx := context.Background()
	pool, err := store.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	p := &SentimentProcessor{}
	own, err := NewGPUOwner(ctx, GPUOwnerOptions{Pool: pool, Log: slog.New(slog.DiscardHandler), Sentiment: p})
	if err != nil || own != nil || p.GPU != nil {
		t.Fatalf("tanpa tabel: own=%v err=%v gpu=%v", own, err, p.GPU)
	}
}

// Ollama yang masih termuat (keep_alive) dilepas SEBELUM cek VRAM sesi ORT: dulu cek lebih dulu sehingga
// job tertunda terus tanpa pernah meng-unload.
func TestBeforeSessionSebelumCekVRAM(t *testing.T) {
	free := 1200 // Ollama memakai VRAM
	p := &SentimentProcessor{
		Log:           slog.New(slog.DiscardHandler),
		NewClassifier: func(context.Context) (nlp.Classifier, error) { return &fakeClassifier{}, nil },
		BeforeSession: func(context.Context) { free = 5000 },
		FreeVRAM:      func(context.Context) (int, error) { return free, nil },
		NeedSessionMB: 1500, NeedBatchMB: 300,
	}
	if err := p.Warm(context.Background()); err != nil {
		t.Fatalf("Warm mestinya berhasil setelah Ollama di-unload: %v", err)
	}
}

// Galat koordinator dipetakan ke snooze River (tanpa memakai attempt).
func TestSentimentSnoozeKoordinator(t *testing.T) {
	if d, ok := SentimentSnooze(&gpuown.WaitError{Holder: gpuown.KindWhisper, Preempting: true, Snooze: gpuown.PreemptSnooze}, 0); !ok || d != gpuown.PreemptSnooze {
		t.Fatalf("WaitError: %v %v", d, ok)
	}
	if !errors.Is(ErrVRAMKurang, gpuown.ErrVRAMKurang) || !errors.Is(ErrVRAMTakDiketahui, gpuown.ErrVRAMTakDiketahui) {
		t.Fatal("galat VRAM jobs dan gpuown harus sama")
	}
	if _, ok := SentimentSnooze(gpuown.ErrMelebihiAnggaran, 0); ok {
		t.Fatal("melebihi anggaran bukan snooze")
	}
}

// Hook Release encoder menutup sesi SEMUA processor encoder (sentimen + Encoders), dan koordinator
// terpasang ke masing-masing (merge M3: embedding/NER ikut pemilik tunggal GPU).
func TestNewGPUOwnerBanyakEncoder(t *testing.T) {
	u := testpg.Start(t)
	ctx := context.Background()
	pool, err := store.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	fc, fe, ft := &fakeClassifier{}, &fakeEmbedder{}, &fakeTagger{}
	p := &SentimentProcessor{cls: fc}
	ep := &EmbedProcessor{emb: fe}
	np := &NERProcessor{tg: ft}
	own, err := NewGPUOwner(ctx, GPUOwnerOptions{Pool: pool, Log: slog.New(slog.DiscardHandler), Sentiment: p,
		Encoders: []GPUEncoder{ep, np}})
	if err != nil || own == nil {
		t.Fatalf("NewGPUOwner: %v %v", own, err)
	}
	if p.GPU == nil || ep.GPU == nil || np.GPU == nil {
		t.Fatal("koordinator mestinya terpasang ke semua encoder")
	}
	if err := own.Release[gpuown.KindEncoder](ctx); err != nil {
		t.Fatal(err)
	}
	if !fc.closed || !fe.closed || !ft.closed || p.cls != nil || ep.emb != nil || np.tg != nil {
		t.Fatalf("semua sesi mestinya ditutup: sentimen=%v embed=%v ner=%v", fc.closed, fe.closed, ft.closed)
	}
}

// Sentimen, embedding, dan NER bergantian di satu ORTSlot: processor yang mengambil slot menutup
// pipeline pemilik lama (VRAM satu model saja pada satu waktu).
func TestORTSlotNERBergantian(t *testing.T) {
	slot := &ORTSlot{}
	fc, ft := &fakeClassifier{}, &fakeTagger{}
	p := &SentimentProcessor{Slot: slot, NewClassifier: func(context.Context) (nlp.Classifier, error) { return fc, nil }}
	np := &NERProcessor{Slot: slot, NewTagger: func(context.Context) (nlp.TokenTagger, error) { return ft, nil }}
	ctx := context.Background()
	if err := p.Warm(ctx); err != nil {
		t.Fatal(err)
	}
	if err := np.Warm(ctx); err != nil {
		t.Fatal(err)
	}
	if !fc.closed || p.cls != nil || slot.Owner() != NERTask {
		t.Fatalf("sesi sentimen mestinya ditutup saat NER mengambil slot (closed=%v owner=%q)", fc.closed, slot.Owner())
	}
	if err := p.Warm(ctx); err != nil {
		t.Fatal(err)
	}
	if !ft.closed || np.tg != nil || slot.Owner() != SentimentTask {
		t.Fatalf("pipeline NER mestinya ditutup saat sentimen mengambil slot (closed=%v owner=%q)", ft.closed, slot.Owner())
	}
}

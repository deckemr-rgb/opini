package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestMain: bila OPINI_FAKE_WHISPER=1, biner test ini berperan sebagai whisper-server tiruan
// (argumen sama dengan whisper-server.exe: -m <model> --host <h> --port <p> -l <lang>).
func TestMain(m *testing.M) {
	if os.Getenv("OPINI_FAKE_WHISPER") == "1" {
		fakeWhisperMain(os.Args[1:])
		return
	}
	os.Exit(m.Run())
}

func fakeWhisperMain(args []string) {
	host, port := "127.0.0.1", ""
	for i := 0; i+1 < len(args); i++ {
		switch args[i] {
		case "--host":
			host = args[i+1]
		case "--port":
			port = args[i+1]
		}
	}
	if os.Getenv("OPINI_FAKE_WHISPER_CRASH") == "1" {
		os.Exit(3)
	}
	ready := time.Now().Add(300 * time.Millisecond) // meniru waktu muat model
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		if time.Now().Before(ready) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, `{"status":"ok"}`)
	})
	mux.HandleFunc("/inference", fakeInference)
	l, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	_ = http.Serve(l, mux)
}

// fakeInference memeriksa form multipart lalu membalas verbose_json bersegmen.
func fakeInference(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		http.Error(w, `{"error":"form"}`, http.StatusBadRequest)
		return
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		http.Error(w, `{"error":"no file"}`, http.StatusBadRequest)
		return
	}
	b, _ := io.ReadAll(f)
	if !strings.HasPrefix(string(b), "RIFF") {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"failed to read audio data"}`)
		return
	}
	if r.FormValue("response_format") != "verbose_json" || r.FormValue("temperature") != "0.0" {
		http.Error(w, `{"error":"param"}`, http.StatusBadRequest)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"task": "transcribe", "language": r.FormValue("language"), "duration": 12.5,
		"text":     " Banjir di Bat\nangboru meluas.",
		"segments": []map[string]any{{"id": 0, "text": " Banjir di Bat"}, {"id": 1, "text": "angboru meluas."}},
	})
}

func writeWAV(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "audio.wav")
	if err := os.WriteFile(p, append([]byte("RIFF"), make([]byte, 64)...), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestWhisperClientTranscribe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(fakeInference))
	defer srv.Close()
	c := &WhisperClient{BaseURL: srv.URL, Language: "id"}
	res, err := c.Transcribe(context.Background(), writeWAV(t))
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "Banjir di Batangboru meluas." || res.Language != "id" || res.Duration != 12.5 {
		t.Fatalf("%+v", res)
	}
	// galat server → galat dengan pesan dari JSON
	bad := filepath.Join(t.TempDir(), "x.wav")
	_ = os.WriteFile(bad, []byte("bukan wav"), 0o644)
	if _, err := c.Transcribe(context.Background(), bad); err == nil || !strings.Contains(err.Error(), "failed to read audio") {
		t.Fatalf("galat: %v", err)
	}
}

func TestParseWhisperTanpaSegmen(t *testing.T) {
	r, err := parseWhisper(200, []byte(`{"text":" satu\n dua\n"}`))
	if err != nil || r.Text != "satu dua" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := parseWhisper(200, []byte(`{"error":"model belum siap"}`)); err == nil {
		t.Fatal("error JSON mestinya galat")
	}
	if _, err := parseWhisper(500, []byte(`internal`)); err == nil {
		t.Fatal("HTTP 500 mestinya galat")
	}
}

// helperManager: manager yang menjalankan biner test ini sebagai whisper-server tiruan (proses sungguhan).
func helperManager(t *testing.T, crash bool) *WhisperManager {
	t.Helper()
	dir := t.TempDir()
	model := filepath.Join(dir, "ggml-tiruan.bin")
	if err := os.WriteFile(model, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPINI_FAKE_WHISPER", "1")
	if crash {
		t.Setenv("OPINI_FAKE_WHISPER_CRASH", "1")
	}
	m := &WhisperManager{Exe: exe, Model: model, Lang: "id", LogPath: filepath.Join(dir, "whisper.log"),
		StartTimeout: 20 * time.Second}
	t.Cleanup(m.Stop)
	return m
}

func TestWhisperManagerProsesSungguhan(t *testing.T) {
	m := helperManager(t, false)
	m.IdleStop = 300 * time.Millisecond
	if m.Running() {
		t.Fatal("belum dinyalakan")
	}
	ctx := context.Background()
	c, release, err := m.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Running() || !strings.HasPrefix(c.BaseURL, "http://127.0.0.1:") {
		t.Fatalf("running=%v url=%s", m.Running(), c.BaseURL)
	}
	res, err := c.Transcribe(ctx, writeWAV(t))
	if err != nil || res.Text != "Banjir di Batangboru meluas." {
		t.Fatalf("%+v %v", res, err)
	}
	release(false)
	release(false) // idempoten
	// dipakai lagi sebelum idle habis → proses sama (tanpa muat ulang)
	c2, release2, err := m.Acquire(ctx)
	if err != nil || c2.BaseURL != c.BaseURL {
		t.Fatalf("pakai ulang: %v %s", err, c2.BaseURL)
	}
	release2(false)
	// mati sendiri setelah IdleStop
	deadline := time.Now().Add(10 * time.Second)
	for m.Running() && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if m.Running() {
		t.Fatal("whisper-server tidak dimatikan setelah menganggur")
	}
	if err := c.Health(ctx); err == nil {
		t.Fatal("server lama masih menjawab")
	}
	// stopNow mematikan segera
	_, release3, err := m.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	release3(true)
	if m.Running() {
		t.Fatal("stopNow tidak mematikan server")
	}
}

func TestWhisperManagerGagalMuat(t *testing.T) {
	m := helperManager(t, true)
	if _, _, err := m.Acquire(context.Background()); err == nil || !strings.Contains(err.Error(), "berhenti saat memuat") {
		t.Fatalf("crash → %v", err)
	}
	m2 := &WhisperManager{Exe: filepath.Join(t.TempDir(), "tidak-ada.exe"), Model: "x"}
	if _, _, err := m2.Acquire(context.Background()); !errors.Is(err, ErrWhisperMissing) {
		t.Fatalf("biner hilang → %v", err)
	}
}

func TestWhisperManagerLauncherTiruan(t *testing.T) {
	// Launcher palsu (tanpa proses): memastikan argumen & alur health/kill.
	var killed atomic.Int32
	var gotArgs []string
	dir := t.TempDir()
	exe, model := filepath.Join(dir, "whisper-server.exe"), filepath.Join(dir, "m.bin")
	_ = os.WriteFile(exe, nil, 0o644)
	_ = os.WriteFile(model, nil, 0o644)
	m := &WhisperManager{Exe: exe, Model: model, Lang: "id", Threads: 4,
		Launch: func(_ string, args []string, _ string) (Proc, error) {
			gotArgs = args
			port := args[len(args)-5] // ... --port P -l id -t 4
			l, err := net.Listen("tcp", "127.0.0.1:"+port)
			if err != nil {
				return nil, err
			}
			srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {})}
			p := &fakeProc{done: make(chan struct{}), kill: func() { killed.Add(1); _ = srv.Close() }}
			go func() { _ = srv.Serve(l); close(p.done) }()
			return p, nil
		}}
	_, release, err := m.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	j := strings.Join(gotArgs, " ")
	if !strings.Contains(j, "--host 127.0.0.1") || !strings.Contains(j, "-l id") || !strings.Contains(j, "-t 4") ||
		!strings.HasPrefix(j, "-m "+model) {
		t.Fatalf("argumen: %s", j)
	}
	release(false) // IdleStop 0 → mati segera
	if killed.Load() != 1 || m.Running() {
		t.Fatalf("kill=%d running=%v", killed.Load(), m.Running())
	}
}

type fakeProc struct {
	done chan struct{}
	kill func()
}

func (p *fakeProc) Kill() error           { p.kill(); return nil }
func (p *fakeProc) Done() <-chan struct{} { return p.done }

package media

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// Proc proses whisper-server yang berjalan.
type Proc interface {
	Kill() error
	Done() <-chan struct{} // ditutup saat proses berhenti
}

// Launcher menjalankan exe dengan args (tanpa shell). Diganti di test.
type Launcher func(exe string, args []string, logPath string) (Proc, error)

// WhisperManager pengelola proses whisper-server (PROMPT §2.3: dinyalakan HANYA saat dibutuhkan).
// Acquire menyalakan server bila belum berjalan dan menunggu /health; Release menandai selesai dipakai.
// Server dimatikan setelah IdleStop tanpa pemakaian, atau segera bila Release(stopNow=true) — dipakai
// saat antrean GPU (ONNX/LLM) sedang menunggu, agar VRAM kembali ke pemilik GPU.
type WhisperManager struct {
	Exe, Model string
	Lang       string // bahasa default server (-l), mis. "id"
	Host       string // "" = 127.0.0.1 (tidak pernah 0.0.0.0)
	Port       int    // 0 = port bebas acak
	Threads    int    // 0 = bawaan whisper-server (4)
	// IdleStop jeda tanpa pemakaian sebelum server dimatikan (0 = segera setelah Release).
	IdleStop time.Duration
	// StartTimeout batas muat model sampai /health 200 (0 = 3 menit).
	StartTimeout time.Duration
	LogPath      string   // stdout/stderr whisper-server (E:\opini-data\logs\whisper-server.log)
	Launch       Launcher // nil = execLauncher
	Log          *slog.Logger

	mu    sync.Mutex
	proc  Proc
	url   string
	busy  int
	timer *time.Timer
	gen   int // naik tiap start/stop; timer idle lama tidak mematikan proses baru
}

func (m *WhisperManager) log() *slog.Logger {
	if m.Log == nil {
		return slog.Default()
	}
	return m.Log
}

// Args argumen whisper-server (sama dengan bench M0b(4)).
func (m *WhisperManager) Args(port int) []string {
	host := m.Host
	if host == "" {
		host = "127.0.0.1"
	}
	args := []string{"-m", m.Model, "--host", host, "--port", strconv.Itoa(port)}
	if m.Lang != "" {
		args = append(args, "-l", m.Lang)
	}
	if m.Threads > 0 {
		args = append(args, "-t", strconv.Itoa(m.Threads))
	}
	return args
}

// Running true bila proses whisper-server sedang hidup.
func (m *WhisperManager) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.aliveLocked()
}

func (m *WhisperManager) aliveLocked() bool {
	if m.proc == nil {
		return false
	}
	select {
	case <-m.proc.Done():
		m.proc, m.url = nil, ""
		return false
	default:
		return true
	}
}

// ErrWhisperMissing: biner atau model whisper tidak ada (belum dipasang: .\tasks.ps1 bench-whisper).
var ErrWhisperMissing = errors.New("whisper-server/model tidak terpasang")

// Acquire memastikan server berjalan dan sehat, lalu mengembalikan klien beserta fungsi release.
// release(stopNow) WAJIB dipanggil sekali.
func (m *WhisperManager) Acquire(ctx context.Context) (*WhisperClient, func(stopNow bool), error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
	if !m.aliveLocked() {
		if err := m.startLocked(ctx); err != nil {
			return nil, nil, err
		}
	}
	m.busy++
	c := &WhisperClient{BaseURL: m.url, Language: m.Lang}
	var once sync.Once
	return c, func(stopNow bool) { once.Do(func() { m.release(stopNow) }) }, nil
}

func (m *WhisperManager) release(stopNow bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busy > 0 {
		m.busy--
	}
	if m.busy > 0 {
		return
	}
	if stopNow || m.IdleStop <= 0 {
		m.stopLocked("dilepas")
		return
	}
	gen := m.gen
	m.timer = time.AfterFunc(m.IdleStop, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.gen == gen && m.busy == 0 {
			m.stopLocked("menganggur")
		}
	})
}

// Stop mematikan server (mis. saat worker berhenti).
func (m *WhisperManager) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
	m.stopLocked("berhenti")
}

func (m *WhisperManager) stopLocked(why string) {
	m.gen++
	if m.proc == nil {
		return
	}
	p := m.proc
	m.proc, m.url = nil, ""
	if err := p.Kill(); err != nil {
		select {
		case <-p.Done():
		default:
			m.log().Warn("matikan whisper-server gagal", "err", err)
		}
	}
	select {
	case <-p.Done():
	case <-time.After(10 * time.Second):
		m.log().Warn("whisper-server belum berhenti 10 s setelah kill")
	}
	m.log().Info("whisper-server dimatikan", "alasan", why)
}

func (m *WhisperManager) startLocked(ctx context.Context) error {
	if _, err := os.Stat(m.Exe); err != nil {
		return fmt.Errorf("%w: %s", ErrWhisperMissing, m.Exe)
	}
	if _, err := os.Stat(m.Model); err != nil {
		return fmt.Errorf("%w: %s", ErrWhisperMissing, m.Model)
	}
	port := m.Port
	if port == 0 {
		p, err := freePort()
		if err != nil {
			return err
		}
		port = p
	}
	if port == 8080 {
		return errors.New("port 8080 dipakai server opini")
	}
	launch := m.Launch
	if launch == nil {
		launch = execLauncher
	}
	start := time.Now()
	p, err := launch(m.Exe, m.Args(port), m.LogPath)
	if err != nil {
		return fmt.Errorf("jalankan whisper-server: %w", err)
	}
	m.gen++
	host := m.Host
	if host == "" {
		host = "127.0.0.1"
	}
	url := "http://" + net.JoinHostPort(host, strconv.Itoa(port))
	c := &WhisperClient{BaseURL: url, HTTP: shortHTTP}
	to := m.StartTimeout
	if to <= 0 {
		to = 3 * time.Minute
	}
	wctx, cancel := context.WithTimeout(ctx, to)
	defer cancel()
	for {
		if err := c.Health(wctx); err == nil {
			break
		}
		select {
		case <-p.Done():
			return errors.New("whisper-server berhenti saat memuat model (lihat log whisper-server)")
		case <-wctx.Done():
			_ = p.Kill()
			return fmt.Errorf("whisper-server tidak sehat dalam %s: %w", to, wctx.Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
	m.proc, m.url = p, url
	m.log().Info("whisper-server dinyalakan", "url", url, "model", filepath.Base(m.Model),
		"muat_ms", time.Since(start).Milliseconds())
	return nil
}

// shortHTTP klien cek /health saat menunggu model dimuat.
var shortHTTP = &http.Client{Timeout: 2 * time.Second}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("cari port bebas: %w", err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

type execProc struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func (p *execProc) Kill() error           { return p.cmd.Process.Kill() }
func (p *execProc) Done() <-chan struct{} { return p.done }

// execLauncher menjalankan proses tanpa shell; stdout+stderr ditambahkan ke logPath (bila ada).
func execLauncher(exe string, args []string, logPath string) (Proc, error) {
	cmd := exec.Command(exe, args...)
	cmd.Dir = filepath.Dir(exe) // DLL CUDA dibundel di folder yang sama
	var lf *os.File
	if logPath != "" {
		f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return nil, fmt.Errorf("log whisper-server: %w", err)
		}
		lf = f
		cmd.Stdout, cmd.Stderr = f, f
	}
	if err := cmd.Start(); err != nil {
		if lf != nil {
			lf.Close()
		}
		return nil, err
	}
	p := &execProc{cmd: cmd, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		if lf != nil {
			lf.Close()
		}
		close(p.done)
	}()
	return p, nil
}

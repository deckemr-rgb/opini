package external

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// TikTokBrowser owns the optional Chromium service for the lifetime of an Opini worker.
// Only the built-in desktop collector receives the local endpoint and its ephemeral key.
type TikTokBrowser struct {
	dataDir string
	mu      sync.Mutex
	proc    *tiktokBrowserProcess
	closed  bool
}

type tiktokBrowserProcess struct {
	stdin io.WriteCloser
	job   *procJob
	done  chan struct{}
	port  string
	key   string
}

func NewTikTokBrowser(dataDir string) *TikTokBrowser {
	return &TikTokBrowser{dataDir: dataDir}
}

func (b *TikTokBrowser) workerEnv(ctx context.Context, spec Spec, cursor string) ([]string, error) {
	if b == nil || runtime.GOOS != "windows" || spec.Name != "tiktokapi" || cursor != "" ||
		slices.Contains(spec.Env, "OPINI_TIKTOK_MODE=api") ||
		slices.ContainsFunc(spec.Env, func(value string) bool { return strings.HasPrefix(value, "OPINI_TIKTOK_FAKE=") }) {
		return nil, nil
	}
	script := filepath.Join(WorkersDir(), "tiktok", "tiktok.py")
	if len(spec.Args) == 0 || !strings.EqualFold(filepath.Clean(spec.Args[len(spec.Args)-1]), script) {
		return nil, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil, errors.New("sesi Chromium telah dihentikan")
	}
	if b.proc != nil {
		select {
		case <-b.proc.done:
			_ = b.proc.stdin.Close()
			b.proc = nil
		default:
		}
	}
	if b.proc == nil {
		var err error
		b.proc, err = startTikTokBrowser(ctx, spec.Command, filepath.Dir(script), b.dataDir)
		if err != nil {
			return nil, err
		}
	}
	return []string{"OPINI_TIKTOK_SESSION_PORT=" + b.proc.port, "OPINI_TIKTOK_SESSION_KEY=" + b.proc.key}, nil
}

func startTikTokBrowser(ctx context.Context, python, dir, dataDir string) (*tiktokBrowserProcess, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tmp := filepath.Join(dataDir, "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return nil, err
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return nil, err
	}
	process := &tiktokBrowserProcess{done: make(chan struct{}), key: hex.EncodeToString(secret[:])}
	cmd := exec.Command(python, "-I", "-X", "utf8", "-u", filepath.Join(dir, "tiktok_browser_service.py"),
		filepath.Join(dataDir, "secrets", "tiktok-browser-profiles"))
	cmd.Dir = dir
	cmd.Env = workerEnv(os.Environ(), tmp, nil)
	cmd.SysProcAttr = sysProcAttr()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	job, err := attachJob(cmd.Process)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, err
	}
	process.stdin, process.job = stdin, job
	ports := make(chan string, 1)
	go func() {
		port, _ := bufio.NewReader(io.LimitReader(stdout, 32)).ReadString('\n')
		ports <- strings.TrimSpace(port)
		_ = cmd.Wait()
		job.close()
		close(process.done)
	}()
	if _, err := io.WriteString(stdin, process.key+"\n"); err != nil {
		process.close()
		return nil, err
	}
	select {
	case port := <-ports:
		if value, err := strconv.ParseUint(port, 10, 16); err == nil && value != 0 {
			process.port = port
			return process, nil
		}
	case <-ctx.Done():
		process.close()
		return nil, ctx.Err()
	case <-time.After(10 * time.Second):
	}
	process.close()
	return nil, errors.New("layanan sesi Chromium TikTok gagal memulai")
}

func (p *tiktokBrowserProcess) close() {
	_ = p.stdin.Close()
	select {
	case <-p.done:
	case <-time.After(3 * time.Second):
		p.job.terminate(exitKilled)
		<-p.done
	}
}

func (b *TikTokBrowser) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	if b.proc != nil {
		b.proc.close()
		b.proc = nil
	}
}

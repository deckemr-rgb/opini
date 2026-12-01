package lang

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// GlotLID: model cis-lmu/glotlid (Apache-2.0 plus notices) dijalankan worker Python
// workers/glotlid/glotlid_worker.py lewat kontrak JSONL (lihat docstring skrip itu).
const (
	GlotLIDModelID  = "cis-lmu/glotlid"
	GlotLIDRevision = "e9592e0a9bc3b6f2a946de94faaa188d1dd6f522"
	GlotLIDFile     = "model_v4.ftz"
	GlotLIDSHA256   = "42039e8e9d18a1f75ce334c8aa0b47e8de4b74b887538f0bc7780ab9ae52eab3"
	// GlotMinConf skor GlotLID minimum agar label teratas dipakai apa adanya; di bawahnya bahasa
	// prefilter dipertahankan bila ia ada di antara label teratas (teks pendek/campur).
	GlotMinConf = 0.5
	// GlotMaxRunes panjang teks (rune) yang dikirim ke worker.
	GlotMaxRunes = 2000
)

// GlotItem satu baris masukan worker.
type GlotItem struct {
	ID   int64  `json:"id"`
	Text string `json:"text"`
}

// GlotLabel satu label keluaran (mis. "ind_Latn", 0.98).
type GlotLabel struct {
	Label string  `json:"label"`
	Score float64 `json:"score"`
}

// GlotResult satu baris keluaran worker. Err tidak kosong = baris itu gagal (post dilewati).
type GlotResult struct {
	ID     int64       `json:"id"`
	Labels []GlotLabel `json:"labels"`
	Err    string      `json:"error,omitempty"`
}

// Predictor memprediksi bahasa sekumpulan teks (proses GlotLID atau palsu di test).
type Predictor interface {
	Predict(ctx context.Context, items []GlotItem) ([]GlotResult, error)
}

// DecideGlotLID memilih bahasa dari label GlotLID. prior = bahasa prefilter (boleh kosong).
func DecideGlotLID(labels []GlotLabel, prior string) Result {
	if len(labels) == 0 {
		return Result{Lang: Undetermined, Method: MethodGlotLID}
	}
	top := labels[0]
	r := Result{Lang: Normalize(top.Label), Conf: float32(top.Score), Method: MethodGlotLID}
	if r.Lang == "" {
		r.Lang = Undetermined
	}
	if top.Score >= GlotMinConf || prior == "" || prior == Undetermined || prior == r.Lang {
		return r
	}
	for _, l := range labels[1:] {
		if Normalize(l.Label) == prior {
			return Result{Lang: prior, Conf: float32(l.Score), Method: MethodGlotLID}
		}
	}
	return r
}

// GlotText menyusun teks yang dikirim ke GlotLID (judul + teks, dipotong GlotMaxRunes).
func GlotText(title, text string) string {
	return cut(strings.TrimSpace(strings.TrimSpace(title)+"\n"+strings.TrimSpace(text)), GlotMaxRunes)
}

// Proc proses worker GlotLID yang hidup sepanjang satu perintah batch (model dimuat sekali).
type Proc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	out    *bufio.Reader
	mu     sync.Mutex
	stderr *tailBuffer
	// Model nama berkas model yang dilaporkan worker pada baris "ready".
	Model string
	// Labels jumlah label model.
	Labels int
}

// ProcSpec cara menjalankan worker.
type ProcSpec struct {
	Command string
	Args    []string
	Env     []string // ditambahkan ke env proses ini
	Dir     string
	// Stderr tujuan log stderr worker (boleh nil). Ekor stderr selalu disertakan dalam pesan galat.
	Stderr io.Writer
	// ReadyTimeout batas menunggu baris "ready" (muat model). 0 = 2 menit.
	ReadyTimeout time.Duration
}

// tailBuffer menyimpan ±4 KB stderr terakhir untuk pesan galat.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	w   io.Writer
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 4096 {
		t.buf = t.buf[len(t.buf)-4096:]
	}
	if t.w != nil {
		_, _ = t.w.Write(p)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.buf))
}

// StartProc menjalankan worker dan menunggu baris {"type":"ready"}.
func StartProc(ctx context.Context, spec ProcSpec) (*Proc, error) {
	if spec.Command == "" {
		return nil, errors.New("glotlid: perintah worker kosong")
	}
	cmd := exec.CommandContext(ctx, spec.Command, spec.Args...)
	cmd.Dir = spec.Dir
	if len(spec.Env) > 0 {
		cmd.Env = append(cmd.Environ(), spec.Env...)
	}
	cmd.WaitDelay = 5 * time.Second
	tb := &tailBuffer{w: spec.Stderr}
	cmd.Stderr = tb
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("glotlid: stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("glotlid: stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("glotlid: jalankan %s: %w", spec.Command, err)
	}
	p := &Proc{cmd: cmd, stdin: stdin, out: bufio.NewReaderSize(stdout, 1<<16), stderr: tb}
	timeout := spec.ReadyTimeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	type ready struct {
		Type   string `json:"type"`
		Model  string `json:"model"`
		Labels int    `json:"labels"`
	}
	ch := make(chan error, 1)
	var rd ready
	go func() {
		line, err := p.out.ReadBytes('\n')
		if err != nil {
			ch <- fmt.Errorf("baca baris ready: %w", err)
			return
		}
		if err := json.Unmarshal(line, &rd); err != nil || rd.Type != "ready" {
			ch <- fmt.Errorf("baris pertama bukan ready: %.200q", line)
			return
		}
		ch <- nil
	}()
	select {
	case err = <-ch:
	case <-time.After(timeout):
		err = fmt.Errorf("tidak siap dalam %s", timeout)
	case <-ctx.Done():
		err = ctx.Err()
	}
	if err != nil {
		_ = p.kill()
		return nil, fmt.Errorf("glotlid: %w (stderr: %s)", err, tb.String())
	}
	p.Model, p.Labels = rd.Model, rd.Labels
	return p, nil
}

func (p *Proc) kill() error {
	_ = p.stdin.Close()
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
	return p.cmd.Wait()
}

// Predict mengirim items dan membaca satu baris hasil per item (urutan sama). Penulisan berjalan di
// goroutine terpisah agar pipa stdout tidak penuh saat batch besar.
func (p *Proc) Predict(ctx context.Context, items []GlotItem) (res []GlotResult, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(items) == 0 {
		return nil, nil
	}
	defer func() {
		if err != nil && p.cmd.Process != nil {
			// proses tak lagi sinkron dengan kontrak: matikan agar goroutine penulis tidak macet.
			_ = p.cmd.Process.Kill()
		}
	}()
	werr := make(chan error, 1)
	go func() {
		bw := bufio.NewWriterSize(p.stdin, 1<<16)
		enc := json.NewEncoder(bw)
		enc.SetEscapeHTML(false)
		for _, it := range items {
			if err := enc.Encode(it); err != nil {
				werr <- err
				return
			}
		}
		werr <- bw.Flush()
	}()
	out := make([]GlotResult, 0, len(items))
	for len(out) < len(items) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		line, err := p.out.ReadBytes('\n')
		if err != nil {
			return nil, fmt.Errorf("glotlid: baca hasil ke-%d/%d: %w (stderr: %s)", len(out)+1, len(items), err, p.stderr.String())
		}
		var r GlotResult
		if err := json.Unmarshal(line, &r); err != nil {
			return nil, fmt.Errorf("glotlid: hasil bukan JSON: %.200q", line)
		}
		want := items[len(out)].ID
		if r.ID != want {
			// baris rusak (id null) atau urutan salah: kontrak dilanggar → hentikan batch
			return nil, fmt.Errorf("glotlid: id hasil %d != %d (err worker: %s)", r.ID, want, r.Err)
		}
		out = append(out, r)
	}
	if err := <-werr; err != nil {
		return nil, fmt.Errorf("glotlid: tulis stdin: %w", err)
	}
	return out, nil
}

// Close menutup stdin (worker keluar normal) dan menunggu prosesnya.
func (p *Proc) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	_ = p.stdin.Close()
	done := make(chan error, 1)
	go func() { done <- p.cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("glotlid: worker keluar: %w (stderr: %s)", err, p.stderr.String())
		}
		return nil
	case <-time.After(30 * time.Second):
		_ = p.cmd.Process.Kill()
		return errors.New("glotlid: worker tidak keluar 30 s setelah stdin ditutup, dibunuh")
	}
}

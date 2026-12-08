package external

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/opini-riset/opini/internal/accounts"
	"github.com/opini-riset/opini/internal/collect"
)

// Batas pembacaan.
const (
	// MaxLine batas satu baris stdout (item dengan raw besar tetap muat; mencegah OOM oleh worker rusak).
	MaxLine = 32 << 20
	// stdoutBuf buffer bufio.Reader stdout.
	stdoutBuf = 1 << 20
	// maxLogBytes batas berkas log stderr per run; sisanya tetap dikuras tetapi dibuang.
	maxLogBytes = 8 << 20
	// tailLines baris stderr terakhir yang disimpan untuk pesan galat.
	tailLines = 8
	// exitKilled exit code yang dipakai saat Job Object di-terminate runner.
	exitKilled = 0xC0DE
)

// result hasil satu proses worker.
type result struct {
	items      int
	cursor     string
	done       bool
	doneCount  int
	truncated  bool
	exitCode   int
	killed     string // alasan runner mematikan worker ("" = tidak)
	canceled   bool   // ctx run berakhir
	err        error  // galat infrastruktur (start/baca/baris rusak)
	lastError  string // pesan log level error terakhir dari worker
	stderrTail string
}

// reason ringkasan alasan untuk pesan galat (log error worker, kalau tidak ada: ekor stderr).
func (r result) reason() string {
	s := r.lastError
	if s == "" {
		s = r.stderrTail
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if len(s) > 300 {
		s = s[len(s)-300:]
	}
	return ": " + s
}

// workerEnv env proses worker: env proses tanpa variabel rahasia opini (OPINI_*, POSTGRES_*, PG*), ditambah
// kewajiban UTF-8/unbuffered dan TEMP/TMP ke tmp.
func workerEnv(base []string, tmp string, extra []string) []string {
	out := make([]string, 0, len(base)+8)
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		ku := strings.ToUpper(k)
		switch {
		case strings.HasPrefix(ku, "OPINI_"), strings.HasPrefix(ku, "POSTGRES_"), strings.HasPrefix(ku, "PG"),
			ku == "PYTHONUTF8", ku == "PYTHONIOENCODING", ku == "PYTHONUNBUFFERED", ku == "TEMP", ku == "TMP", ku == "TMPDIR":
			continue
		}
		out = append(out, kv)
	}
	out = append(out, "PYTHONUTF8=1", "PYTHONIOENCODING=utf-8", "PYTHONUNBUFFERED=1",
		"TEMP="+tmp, "TMP="+tmp, "TMPDIR="+tmp, "OPINI_WORKER_CONTRACT="+fmt.Sprint(ContractVersion))
	return append(out, extra...)
}

// lineLimiter galat bila satu baris melebihi max byte.
type lineLimiter struct {
	r   io.Reader
	max int
	cur int
}

var errLineTooLong = errors.New("baris stdout worker melebihi batas")

func (l *lineLimiter) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	b := p[:n]
	for len(b) > 0 {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			l.cur += len(b)
			break
		}
		l.cur = 0
		b = b[i+1:]
	}
	if l.cur > l.max {
		return n, fmt.Errorf("%w (%d MB)", errLineTooLong, l.max>>20)
	}
	return n, err
}

// activityReader mencatat waktu data terakhir dari stdout (deteksi macet).
type activityReader struct {
	r    io.Reader
	last *atomic.Int64
}

func (a activityReader) Read(p []byte) (int, error) {
	n, err := a.r.Read(p)
	if n > 0 {
		a.last.Store(time.Now().UnixNano())
	}
	return n, err
}

// stderrSink menulis stderr ke berkas log run (dibatasi) + menyimpan ekor; rahasia akun diredaksi.
type stderrSink struct {
	mu      sync.Mutex
	f       *os.File
	written int64
	tail    []string
	red     *redactor
}

func (s *stderrSink) line(b []byte) {
	line := s.red.apply(strings.TrimRight(string(b), "\r\n"))
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f != nil && s.written < maxLogBytes {
		n, _ := s.f.WriteString(line + "\n")
		s.written += int64(n)
		if s.written >= maxLogBytes {
			_, _ = s.f.WriteString("[log dipotong: melebihi batas]\n")
		}
	}
	if strings.TrimSpace(line) != "" {
		if len(line) > 400 {
			line = line[:400]
		}
		s.tail = append(s.tail, line)
		if len(s.tail) > tailLines {
			s.tail = s.tail[1:]
		}
	}
}

func (s *stderrSink) drain(r io.Reader) {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		b, err := br.ReadSlice('\n')
		if len(b) > 0 {
			if errors.Is(err, bufio.ErrBufferFull) {
				// baris sangat panjang: tulis potongan ini, lanjutkan (tetap dikuras)
				s.line(b)
				continue
			}
			s.line(b)
		}
		if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
			return
		}
	}
}

func (s *stderrSink) tailString() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.tail, " | ")
}

func (s *stderrSink) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f != nil {
		_ = s.f.Close()
		s.f = nil
	}
}

// normalizeItem menegakkan field wajib kontrak pada item worker.
func (c *Collector) normalizeItem(it *collect.RawItem) {
	it.Platform = c.spec.Platform // worker tidak boleh menulis ke platform lain
	if it.Collector == "" {
		it.Collector = c.spec.Name
	}
	if !validMatch[it.MatchType] {
		it.MatchType = "keyword_match"
	}
	if it.CreatedAt.IsZero() {
		it.CreatedAtPrecision = "unknown"
	} else if !validPrecision[it.CreatedAtPrecision] {
		it.CreatedAtPrecision = "unknown"
	}
}

// runOnce menjalankan satu proses worker sampai selesai/dibatalkan.
func (c *Collector) runOnce(ctx context.Context, req collect.Request, cursor string, lease *accounts.Lease,
	out chan<- collect.RawItem) (res result) {
	spec := c.spec
	timeout := or(spec.Timeout, DefaultTimeout)
	stall := or(spec.StallTimeout, DefaultStall)
	waitDelay := or(spec.WaitDelay, DefaultWaitDelay)

	tmpRoot := spec.TmpDir
	if tmpRoot == "" {
		tmpRoot = DefaultTmpDir
	}
	if err := os.MkdirAll(tmpRoot, 0o700); err != nil {
		res.err = fmt.Errorf("buat tmp: %w", err)
		return res
	}
	tmp, err := os.MkdirTemp(tmpRoot, "w-"+spec.Name+"-")
	if err != nil {
		res.err = fmt.Errorf("buat tmp run: %w", err)
		return res
	}
	defer os.RemoveAll(tmp)

	wreq := buildWire(spec, req, cursor, tmp)
	if lease != nil {
		wreq.Account = &WireAccount{ID: lease.ID, Label: lease.Label, Secret: string(lease.Secret)}
	}
	reqLine, err := json.Marshal(wreq)
	if err != nil {
		res.err = fmt.Errorf("marshal request: %w", err)
		return res
	}
	reqLine = append(reqLine, '\n')
	defer clear(reqLine)

	sink := &stderrSink{}
	if lease != nil {
		sink.red = newRedactor(string(lease.Secret))
	}
	logDir := spec.LogDir
	if logDir == "" {
		logDir = DefaultLogDir
	}
	if err := os.MkdirAll(logDir, 0o700); err == nil {
		name := fmt.Sprintf("%s-run%d-%s.log", spec.Name, req.RunID, time.Now().Format("20060102-150405.000"))
		if f, err := os.OpenFile(filepath.Join(logDir, strings.ReplaceAll(name, ":", "")), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			sink.f = f
		}
	}
	defer sink.close()

	browserEnv, err := c.browser.workerEnv(ctx, spec, cursor)
	if err != nil {
		res.err = fmt.Errorf("mulai sesi browser TikTok: %w", err)
		return res
	}
	cmd := exec.Command(spec.Command, spec.Args...)
	cmd.Dir = spec.Dir
	if cmd.Dir == "" {
		cmd.Dir = spec.scriptDir()
	}
	cmd.Env = append(workerEnv(os.Environ(), tmp, spec.Env), browserEnv...)
	cmd.SysProcAttr = sysProcAttr()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		res.err = fmt.Errorf("stdin pipe: %w", err)
		return res
	}
	// stdout/stderr = *os.File langsung (tanpa goroutine salin dari os/exec): cmd.Wait kembali saat worker exit
	// walau proses cucu masih memegang pipe; job ditutup lalu → cucu mati → EOF.
	outR, outW, err := os.Pipe()
	if err != nil {
		res.err = fmt.Errorf("stdout pipe: %w", err)
		return res
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		outR.Close()
		outW.Close()
		res.err = fmt.Errorf("stderr pipe: %w", err)
		return res
	}
	cmd.Stdout, cmd.Stderr = outW, errW
	if err := cmd.Start(); err != nil {
		outR.Close()
		outW.Close()
		errR.Close()
		errW.Close()
		res.err = fmt.Errorf("jalankan %s: %w", filepath.Base(spec.Command), err)
		return res
	}
	job, jerr := attachJob(cmd.Process)
	outW.Close()
	errW.Close()
	if jerr != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		outR.Close()
		errR.Close()
		res.err = fmt.Errorf("pasang Job Object: %w", jerr)
		return res
	}
	defer job.close()
	c.log.Debug("worker mulai", "run", req.RunID, "pid", cmd.Process.Pid)

	// stdin: request lalu (saat batal) baris cancel, kemudian ditutup.
	cancelCh := make(chan struct{})
	var cancelOnce sync.Once
	sendCancel := func() { cancelOnce.Do(func() { close(cancelCh) }) }
	stdinDone := make(chan struct{})
	go func() {
		defer close(stdinDone)
		defer stdin.Close()
		if _, err := stdin.Write(reqLine); err != nil {
			return
		}
		<-cancelCh
		_, _ = stdin.Write(wireCancel)
	}()

	errDone := make(chan struct{})
	go func() {
		defer close(errDone)
		sink.drain(errR)
		errR.Close()
	}()

	var last atomic.Int64
	var sending atomic.Bool
	last.Store(time.Now().UnixNano())
	var (
		mu        sync.Mutex
		items     int
		cursorOut string
		lastErr   string
	)
	// rctx: OnItem berhenti mengirim saat ctx run berakhir.
	rctx, rcancel := context.WithCancel(ctx)
	defer rcancel()
	type readOut struct {
		st  collect.Stats
		err error
	}
	readDone := make(chan readOut, 1)
	go func() {
		lr := &lineLimiter{r: activityReader{r: outR, last: &last}, max: MaxLine}
		st, err := collect.ReadJSONL(bufio.NewReaderSize(lr, stdoutBuf), collect.Handlers{
			OnItem: func(it collect.RawItem) error {
				c.normalizeItem(&it)
				// selama menunggu konsumen (ingest lambat) stdout memang tidak dibaca: itu bukan worker macet.
				sending.Store(true)
				defer func() {
					sending.Store(false)
					last.Store(time.Now().UnixNano())
				}()
				select {
				case out <- it:
					mu.Lock()
					items++
					mu.Unlock()
					return nil
				case <-rctx.Done():
					return rctx.Err()
				}
			},
			OnCheckpoint: func(cur string) {
				mu.Lock()
				cursorOut = cur
				mu.Unlock()
			},
			OnLog: func(msg string) {
				if strings.HasPrefix(msg, "error: ") || strings.HasPrefix(msg, "fatal: ") {
					mu.Lock()
					// pesan ini masuk ke galat run (DB/UI): rahasia wajib diredaksi juga di sini
					lastErr = sink.red.apply(msg)
					mu.Unlock()
				}
				sink.line([]byte("[log] " + msg))
			},
		})
		outR.Close()
		readDone <- readOut{st: st, err: err}
	}()

	waitDone := make(chan error, 1)
	go func() { waitDone <- cmd.Wait() }()

	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	tick := time.NewTicker(min(stall/4, 5*time.Second))
	defer tick.Stop()
	var (
		killTimer <-chan time.Time
		exited    bool
		readFin   bool
		rd        readOut
		waitErr   error
	)
	kill := func(why string) {
		if res.killed == "" {
			res.killed = why
		}
		job.terminate(exitKilled)
	}
	beginCancel := func(why string) {
		if killTimer != nil {
			return
		}
		if res.killed == "" && why != "" {
			res.killed = why
		}
		sendCancel()
		killTimer = time.After(waitDelay)
	}
	for !(exited && readFin) {
		select {
		case <-ctx.Done():
			res.canceled = true
			beginCancel("")
			ctx = context.Background() // jangan pilih kasus ini lagi
		case <-deadline.C:
			beginCancel(fmt.Sprintf("melewati batas waktu %s", timeout))
		case <-tick.C:
			if !exited && !sending.Load() && time.Since(time.Unix(0, last.Load())) > stall {
				kill(fmt.Sprintf("stdout diam lebih dari %s", stall))
			}
		case <-killTimer:
			kill("tidak berhenti dalam " + waitDelay.String() + " setelah cancel")
		case waitErr = <-waitDone:
			exited = true
			// worker selesai: tutup job → proses cucu yang tersisa mati → pipe stdout/stderr EOF.
			job.close()
		case rd = <-readDone:
			readFin = true
			if rd.err != nil && !exited {
				// pembacaan berhenti (baris rusak/terlalu panjang, atau ctx batal di OnItem): worker bisa macet
				// menulis ke pipe penuh → hentikan.
				if errors.Is(rd.err, context.Canceled) && res.canceled {
					beginCancel("")
				} else {
					kill("pembacaan stdout berhenti: " + rd.err.Error())
				}
			} else if !exited && killTimer == nil {
				// stdout ditutup tetapi proses belum keluar: beri WaitDelay lalu matikan.
				killTimer = time.After(waitDelay)
			}
		}
	}
	sendCancel()
	<-stdinDone
	<-errDone

	mu.Lock()
	res.items, res.cursor, res.lastError = items, cursorOut, lastErr
	mu.Unlock()
	res.done, res.doneCount, res.truncated = rd.st.Done, rd.st.DoneCount, rd.st.Truncated
	res.stderrTail = sink.tailString()
	res.exitCode = -1
	if cmd.ProcessState != nil {
		res.exitCode = cmd.ProcessState.ExitCode()
	}
	if res.exitCode == exitKilled && res.killed == "" {
		res.killed = "dimatikan runner"
	}
	if rd.err != nil && !(res.canceled && errors.Is(rd.err, context.Canceled)) {
		res.err = fmt.Errorf("baca stdout: %w", rd.err)
	} else if rd.st.BadLines > 0 {
		c.log.Warn("baris JSONL rusak dari worker", "run", req.RunID, "jumlah", rd.st.BadLines, "contoh", sink.red.apply(rd.st.Errors[0]))
	}
	if waitErr != nil && cmd.ProcessState == nil {
		res.err = errors.Join(res.err, fmt.Errorf("tunggu worker: %w", waitErr))
	}
	c.log.Info("worker selesai", "run", req.RunID, "exit", res.exitCode, "item", res.items, "done", res.done,
		"truncated", res.truncated, "dihentikan", res.killed)
	return res
}

package bench

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// GPUSample adalah satu baris `nvidia-smi --query-gpu=memory.used,temperature.gpu,clocks.sm,power.draw`.
type GPUSample struct {
	MemUsedMiB int
	TempC      int
	ClockMHz   int
	PowerW     float64
}

// ParseGPUSample mengurai satu baris CSV noheader,nounits. Nilai "[N/A]" menjadi 0.
func ParseGPUSample(line string) (GPUSample, error) {
	f := strings.Split(line, ",")
	if len(f) < 4 {
		return GPUSample{}, fmt.Errorf("baris nvidia-smi tidak dikenal: %q", line)
	}
	num := func(s string) float64 {
		v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil {
			return 0
		}
		return v
	}
	mem := strings.TrimSpace(f[0])
	m, err := strconv.Atoi(mem)
	if err != nil {
		return GPUSample{}, fmt.Errorf("memory.used %q: %w", mem, err)
	}
	return GPUSample{MemUsedMiB: m, TempC: int(num(f[1])), ClockMHz: int(num(f[2])), PowerW: num(f[3])}, nil
}

// Sampler mencatat puncak VRAM/suhu/daya/clock GPU (nvidia-smi -lms) dan RAM tersedia minimum.
type Sampler struct {
	mu        sync.Mutex
	peak      GPUSample // tiap field = maksimum masing-masing
	n         int
	availMin  int
	cmd       *exec.Cmd
	stopRAM   chan struct{}
	done      chan struct{}
	ramDone   chan struct{}
	interval  time.Duration
	availFunc func() (int, error)
}

// Observe memasukkan satu sampel GPU (dipakai juga oleh uji).
func (s *Sampler) Observe(g GPUSample) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	s.peak.MemUsedMiB = max(s.peak.MemUsedMiB, g.MemUsedMiB)
	s.peak.TempC = max(s.peak.TempC, g.TempC)
	s.peak.ClockMHz = max(s.peak.ClockMHz, g.ClockMHz)
	s.peak.PowerW = max(s.peak.PowerW, g.PowerW)
}

func (s *Sampler) observeRAM(mib int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.availMin == 0 || mib < s.availMin {
		s.availMin = mib
	}
}

// Peak mengembalikan puncak per field, jumlah sampel GPU, dan RAM tersedia minimum (MiB, 0 = tidak diukur).
func (s *Sampler) Peak() (GPUSample, int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.peak, s.n, s.availMin
}

// StartSampler menjalankan nvidia-smi dengan interval (mis. 500 ms) sampai Stop dipanggil.
func StartSampler(ctx context.Context, bin string, interval time.Duration) (*Sampler, error) {
	s := &Sampler{interval: interval, stopRAM: make(chan struct{}), done: make(chan struct{}), ramDone: make(chan struct{}), availFunc: AvailRAMMiB}
	s.cmd = exec.CommandContext(ctx, bin,
		"--query-gpu=memory.used,temperature.gpu,clocks.sm,power.draw",
		"--format=csv,noheader,nounits", "-lms", strconv.Itoa(int(interval/time.Millisecond)))
	out, err := s.cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("sampler nvidia-smi: %w", err)
	}
	if err := s.cmd.Start(); err != nil {
		return nil, fmt.Errorf("sampler nvidia-smi: %w", err)
	}
	go s.readLoop(out)
	go s.ramLoop()
	return s, nil
}

func (s *Sampler) readLoop(r io.Reader) {
	defer close(s.done)
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		if g, err := ParseGPUSample(sc.Text()); err == nil {
			s.Observe(g)
		}
	}
}

func (s *Sampler) ramLoop() {
	defer close(s.ramDone)
	t := time.NewTicker(s.interval)
	defer t.Stop()
	for {
		if v, err := s.availFunc(); err == nil && v > 0 {
			s.observeRAM(v)
		}
		select {
		case <-s.stopRAM:
			return
		case <-t.C:
		}
	}
}

// Stop menghentikan nvidia-smi dan menunggu pembacaan selesai.
func (s *Sampler) Stop() {
	close(s.stopRAM)
	if s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
	<-s.done
	<-s.ramDone
	_ = s.cmd.Wait() // keluar karena di-kill: galatnya tidak bermakna
}

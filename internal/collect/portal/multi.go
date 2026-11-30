package portal

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/opini-riset/opini/internal/collect"
)

// All membuat satu collector per portal yang didukung.
func All(opts Options) []collect.Collector {
	sites := Sites()
	out := make([]collect.Collector, 0, len(sites))
	for _, s := range sites {
		out = append(out, New(s, opts))
	}
	return out
}

// PortalError galat satu portal di dalam Multi.
type PortalError struct {
	Portal string
	Err    error
}

func (e *PortalError) Error() string { return "portal " + e.Portal + ": " + e.Err.Error() }
func (e *PortalError) Unwrap() error { return e.Err }

// MultiError dikembalikan Multi.Collect bila SEMUA portal gagal.
type MultiError struct{ Errs []*PortalError }

func (e *MultiError) Error() string {
	parts := make([]string, len(e.Errs))
	for i, pe := range e.Errs {
		parts[i] = pe.Error()
	}
	return "semua portal gagal: " + strings.Join(parts, "; ")
}

// Unwrap mengembalikan galat per portal (errors.Is/As menelusuri semuanya).
func (e *MultiError) Unwrap() []error {
	out := make([]error, len(e.Errs))
	for i, pe := range e.Errs {
		out[i] = pe
	}
	return out
}

// Multi menjalankan beberapa collector portal paralel sebagai satu collector "portal" (kanal news).
// Item digabung & di-dedup per NativeID. Satu portal gagal → dicatat (log + Failed) dan lanjut;
// galat hanya dikembalikan bila semua portal gagal tanpa satu item pun.
type Multi struct {
	Collectors []collect.Collector

	mu     sync.Mutex
	failed []*PortalError
}

// NewMulti membuat Multi berisi semua portal (All(opts)).
func NewMulti(opts Options) *Multi { return &Multi{Collectors: All(opts)} }

func (m *Multi) Platform() string { return collect.News }
func (m *Multi) Name() string     { return "portal" }
func (m *Multi) Capabilities() collect.Caps {
	n := 0
	for _, c := range m.Collectors {
		n += c.Capabilities().MaxPerQuery
	}
	return collect.Caps{DateFilter: false, SortModes: []string{"latest"}, MaxPerQuery: n}
}

// Failed galat per portal dari Collect terakhir (untuk dilaporkan sebagai channel_error parsial).
func (m *Multi) Failed() []*PortalError {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]*PortalError(nil), m.failed...)
}

// Collect menjalankan semua portal paralel. req.Limit berlaku PER PORTAL (0 = DefaultLimit),
// sehingga total maksimum ≈ Limit × jumlah portal.
func (m *Multi) Collect(ctx context.Context, req collect.Request, out chan<- collect.RawItem) (string, error) {
	if len(m.Collectors) == 0 {
		return "", &collect.Error{Kind: collect.ErrPermanent, Err: errors.New("portal: tidak ada collector")}
	}
	merged := make(chan collect.RawItem, 32)
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		failed []*PortalError
	)
	for _, c := range m.Collectors {
		wg.Add(1)
		go func(c collect.Collector) {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					mu.Lock()
					failed = append(failed, &PortalError{Portal: c.Name(), Err: fmt.Errorf("panic: %v", r)})
					mu.Unlock()
				}
			}()
			if _, err := c.Collect(ctx, req, merged); err != nil && ctx.Err() == nil {
				slog.Warn("portal gagal", "collector", c.Name(), "err", err)
				mu.Lock()
				failed = append(failed, &PortalError{Portal: c.Name(), Err: err})
				mu.Unlock()
			}
		}(c)
	}
	go func() { wg.Wait(); close(merged) }()

	seen := map[string]bool{}
	sent := 0
	var sendErr error
	for it := range merged {
		if sendErr != nil || seen[it.NativeID] {
			continue // kuras sampai semua goroutine selesai
		}
		seen[it.NativeID] = true
		select {
		case <-ctx.Done():
			sendErr = ctx.Err()
		case out <- it:
			sent++
		}
	}
	m.mu.Lock()
	m.failed = failed
	m.mu.Unlock()
	if sendErr != nil {
		return "", sendErr
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(failed) == len(m.Collectors) && sent == 0 {
		me := &MultiError{Errs: failed}
		return "", &collect.Error{Kind: worstKind(failed), Err: me}
	}
	return "", nil
}

// worstKind memilih jenis galat untuk keputusan retry saat semua portal gagal.
func worstKind(errs []*PortalError) collect.ErrKind {
	kind := collect.ErrPermanent
	for _, pe := range errs {
		var ce *collect.Error
		if errors.As(pe.Err, &ce) {
			if ce.Kind == collect.ErrRetry || ce.Kind == collect.ErrRateLimit {
				return ce.Kind
			}
			continue
		}
		return collect.ErrRetry
	}
	return kind
}

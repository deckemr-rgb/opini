// Package news: collector berita berbasis keyword (GDELT DOC 2.0, Google News RSS) dan
// pengayaan artikel (go-trafilatura). Semua fungsi jaringan menerima *http.Client dari pemanggil.
package news

import (
	"context"
	"sync"
	"time"
)

// Limiter membatasi laju request menjadi satu per Interval, aman dipakai konkuren.
// Slot dipesan saat Wait dipanggil sehingga dua pemanggil konkuren dijamin berjarak ≥ Interval.
type Limiter struct {
	mu       sync.Mutex
	interval time.Duration
	next     time.Time
}

// NewLimiter membuat limiter dengan jarak minimum antar-request.
func NewLimiter(interval time.Duration) *Limiter {
	return &Limiter{interval: interval}
}

// Wait memblok sampai slot request berikutnya tersedia atau ctx batal.
func (l *Limiter) Wait(ctx context.Context) error {
	l.mu.Lock()
	now := time.Now()
	slot := l.next
	if slot.Before(now) {
		slot = now
	}
	l.next = slot.Add(l.interval)
	l.mu.Unlock()

	d := time.Until(slot)
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Penalize menunda slot berikutnya (dipakai setelah HTTP 429).
func (l *Limiter) Penalize(d time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if t := time.Now().Add(d); t.After(l.next) {
		l.next = t
	}
}

// gdeltLimiter limiter GLOBAL untuk seluruh proses: GDELT meminta ≤ 1 request / 5 detik per IP.
var gdeltLimiter = NewLimiter(5 * time.Second)

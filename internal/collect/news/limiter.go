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
//
// Dua kelas pemanggil: Wait (prioritas normal, mis. run mode Cepat) memesan slot FIFO; WaitLow (prioritas
// rendah, mis. paging dalam mode Riset) tidak memesan di muka — ia hanya mengambil slot yang sudah bebas
// dan tidak sedang ditunggu pemanggil Wait. Akibatnya pemanggil Wait paling lama menunggu satu Interval
// di belakang pemanggil WaitLow, berapa pun banyaknya pemanggil WaitLow yang antre.
type Limiter struct {
	mu       sync.Mutex
	interval time.Duration
	next     time.Time
	high     int           // jumlah pemanggil Wait yang sedang menunggu slot pesanannya
	wake     chan struct{} // ditutup & diganti setiap kali slot/kelas berubah (membangunkan WaitLow)
}

// NewLimiter membuat limiter dengan jarak minimum antar-request.
func NewLimiter(interval time.Duration) *Limiter {
	return &Limiter{interval: interval, wake: make(chan struct{})}
}

// signal membangunkan semua WaitLow (dipanggil dengan mu terkunci).
func (l *Limiter) signal() {
	if l.wake == nil {
		l.wake = make(chan struct{})
		return
	}
	close(l.wake)
	l.wake = make(chan struct{})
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
	d := time.Until(slot)
	if d <= 0 {
		l.mu.Unlock()
		return ctx.Err()
	}
	l.high++
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.high--
		l.signal()
		l.mu.Unlock()
	}()

	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// WaitLow seperti Wait dengan prioritas rendah: menunggu sampai tidak ada pemanggil Wait yang antre
// dan slot berikutnya sudah tiba, lalu mengambilnya.
func (l *Limiter) WaitLow(ctx context.Context) error {
	for {
		l.mu.Lock()
		if l.wake == nil {
			l.wake = make(chan struct{})
		}
		now := time.Now()
		if l.high == 0 && !l.next.After(now) {
			l.next = now.Add(l.interval)
			l.mu.Unlock()
			return ctx.Err()
		}
		d := l.next.Sub(now)
		if d <= 0 {
			d = l.interval // pemanggil Wait sedang menunggu slot yang sudah lewat: cek ulang setelah ia selesai
		}
		wake := l.wake
		l.mu.Unlock()

		t := time.NewTimer(d)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		case <-wake:
			t.Stop()
		}
	}
}

// Delay lama tunggu sampai slot bebas berikutnya (0 bila tersedia sekarang); tidak memesan slot.
func (l *Limiter) Delay() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if d := time.Until(l.next); d > 0 {
		return d
	}
	return 0
}

// Penalize menunda slot berikutnya (dipakai setelah HTTP 429/403).
func (l *Limiter) Penalize(d time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if t := time.Now().Add(d); t.After(l.next) {
		l.next = t
	}
	l.signal()
}

// gdeltLimiter limiter GLOBAL untuk seluruh proses: GDELT meminta ≤ 1 request / 5 detik per IP.
var gdeltLimiter = NewLimiter(5 * time.Second)

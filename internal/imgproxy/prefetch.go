package imgproxy

import (
	"context"
	"errors"
	"net/url"
	"sort"
	"strings"
	"sync"
)

// Prioritas prefetch: nilai kecil = lebih dulu.
const (
	PrioHigh   = 0 // sesi pencarian aktif, atau kanal IG/FB/TikTok (URL CDN cepat kedaluwarsa)
	PrioNormal = 1
)

// Job satu permintaan prefetch.
type Job struct {
	Key      string
	URL      string
	Platform string
	Active   bool // berasal dari sesi pencarian aktif
}

// Priority menghitung prioritas job.
func (j Job) Priority() int {
	if j.Active {
		return PrioHigh
	}
	switch strings.ToLower(j.Platform) {
	case "instagram", "facebook", "tiktok":
		return PrioHigh
	}
	return PrioNormal
}

type queued struct {
	Job
	prio int
	seq  uint64
	host string
}

// Prefetcher mengunduh thumbnail di latar: konkurensi 8, maksimal 2 per host, singleflight per URL,
// antrean prioritas sederhana.
type Prefetcher struct {
	S           *Service
	Concurrency int // default 8
	PerHost     int // default 2

	fetch func(ctx context.Context, key string) error // override test

	mu       sync.Mutex
	cond     *sync.Cond
	queue    []queued // urut (prio, seq)
	queuedKs map[string]bool
	inflight map[string]int // per host
	seq      uint64
	closed   bool
}

// NewPrefetcher membuat prefetcher untuk service.
func NewPrefetcher(s *Service) *Prefetcher {
	p := &Prefetcher{S: s, Concurrency: 8, PerHost: 2}
	p.init()
	return p
}

func (p *Prefetcher) init() {
	if p.cond == nil {
		p.cond = sync.NewCond(&p.mu)
		p.queuedKs = make(map[string]bool)
		p.inflight = make(map[string]int)
	}
}

// Prefetch mencatat URL di img_cache lalu memasukkannya ke antrean. Mengembalikan kunci.
func (p *Prefetcher) Prefetch(ctx context.Context, rawURL, platform string, active bool) (string, error) {
	key, err := p.S.Enqueue(ctx, rawURL, platform)
	if err != nil {
		return "", err
	}
	p.Add(Job{Key: key, URL: rawURL, Platform: platform, Active: active})
	return key, nil
}

// Add memasukkan job ke antrean (duplikat kunci yang masih antre diabaikan; prioritas dinaikkan bila perlu).
func (p *Prefetcher) Add(j Job) {
	host := ""
	if u, err := url.Parse(j.URL); err == nil {
		host = strings.ToLower(u.Hostname())
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.init()
	if p.closed {
		return
	}
	prio := j.Priority()
	if p.queuedKs[j.Key] {
		for i := range p.queue {
			if p.queue[i].Key == j.Key && p.queue[i].prio > prio {
				q := p.queue[i]
				p.queue = append(p.queue[:i], p.queue[i+1:]...)
				q.prio = prio
				p.insert(q)
				break
			}
		}
		return
	}
	p.seq++
	p.insert(queued{Job: j, prio: prio, seq: p.seq, host: host})
	p.queuedKs[j.Key] = true
	p.cond.Signal()
}

func (p *Prefetcher) insert(q queued) {
	i := sort.Search(len(p.queue), func(i int) bool {
		a := p.queue[i]
		return a.prio > q.prio || (a.prio == q.prio && a.seq > q.seq)
	})
	p.queue = append(p.queue, queued{})
	copy(p.queue[i+1:], p.queue[i:])
	p.queue[i] = q
}

// Len jumlah job yang masih antre.
func (p *Prefetcher) Len() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.queue)
}

// next mengambil job prioritas tertinggi yang host-nya belum penuh; blok sampai ada atau ctx selesai.
func (p *Prefetcher) next(ctx context.Context) (queued, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for {
		if ctx.Err() != nil || p.closed {
			return queued{}, false
		}
		for i, q := range p.queue {
			if p.inflight[q.host] < p.perHost() {
				p.queue = append(p.queue[:i], p.queue[i+1:]...)
				delete(p.queuedKs, q.Key)
				p.inflight[q.host]++
				return q, true
			}
		}
		p.cond.Wait()
	}
}

func (p *Prefetcher) done(host string) {
	p.mu.Lock()
	p.inflight[host]--
	if p.inflight[host] <= 0 {
		delete(p.inflight, host)
	}
	p.mu.Unlock()
	p.cond.Broadcast()
}

func (p *Prefetcher) perHost() int {
	if p.PerHost > 0 {
		return p.PerHost
	}
	return 2
}

// Run menjalankan worker sampai ctx selesai.
func (p *Prefetcher) Run(ctx context.Context) {
	p.mu.Lock()
	p.init()
	p.mu.Unlock()
	stop := context.AfterFunc(ctx, func() {
		p.mu.Lock()
		p.cond.Broadcast()
		p.mu.Unlock()
	})
	defer stop()
	n := p.Concurrency
	if n <= 0 {
		n = 8
	}
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				q, ok := p.next(ctx)
				if !ok {
					return
				}
				err := p.run(ctx, q.Key)
				p.done(q.host)
				if err != nil && !errors.Is(err, ErrNegative) && p.S != nil {
					p.S.log().Debug("imgproxy: prefetch gagal", "hash", q.Key, "err", err)
				}
			}
		}()
	}
	wg.Wait()
}

func (p *Prefetcher) run(ctx context.Context, key string) error {
	if p.fetch != nil {
		return p.fetch(ctx, key)
	}
	select {
	case res := <-p.S.fetchShared(key):
		return res.Err
	case <-ctx.Done():
		return ctx.Err()
	}
}

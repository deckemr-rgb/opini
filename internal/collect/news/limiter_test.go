package news

import (
	"context"
	"sync"
	"testing"
	"time"
)

// TestLimiterPriority (F/P-2): pemanggil Wait (run Cepat) tidak antre di belakang banyak pemanggil
// WaitLow (paging Riset); jarak antar-request tetap ≥ interval untuk kedua kelas.
func TestLimiterPriority(t *testing.T) {
	const iv = 60 * time.Millisecond
	l := NewLimiter(iv)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := l.WaitLow(ctx); err != nil { // slot pertama terpakai → yang berikut harus menunggu
		t.Fatal(err)
	}
	var mu sync.Mutex
	var times []time.Time
	stamp := func() {
		mu.Lock()
		times = append(times, time.Now())
		mu.Unlock()
	}
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := l.WaitLow(ctx); err != nil {
				t.Error(err)
			}
			stamp()
		}()
	}
	time.Sleep(10 * time.Millisecond) // semua WaitLow sudah antre
	start := time.Now()
	if err := l.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	stamp()
	if d := time.Since(start); d > 2*iv {
		t.Fatalf("Wait prioritas normal menunggu %v di belakang WaitLow (maks ≈%v)", d, iv)
	}
	wg.Wait()
	sortTimes(times)
	for i := 1; i < len(times); i++ {
		if d := times[i].Sub(times[i-1]); d < iv-15*time.Millisecond {
			t.Fatalf("jarak %d = %v < %v", i, d, iv)
		}
	}
}

// TestLimiterPenalizeLow: Penalize juga menahan WaitLow.
func TestLimiterPenalizeLow(t *testing.T) {
	l := NewLimiter(time.Millisecond)
	l.Penalize(80 * time.Millisecond)
	start := time.Now()
	if err := l.WaitLow(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 70*time.Millisecond {
		t.Fatalf("WaitLow tidak menghormati Penalize: %v", d)
	}
}

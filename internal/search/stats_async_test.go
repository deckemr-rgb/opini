package search

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

// F/P-10 (unit, tanpa DB): RequestStats tidak memblokir, hitung berjalan di goroutine hub, permintaan
// selama hitung digabung jadi satu putaran lagi, dan pelanggan menerima Pending.Stats.
func TestHubRequestStatsAsync(t *testing.T) {
	h := NewHub(nil, quietLog())
	sub := h.Subscribe("s")
	release := make(chan struct{})
	var calls atomic.Int32
	compute := func(ctx context.Context, _ string) ([]byte, error) {
		n := calls.Add(1)
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return []byte(fmt.Sprint(n)), nil
	}
	t0 := time.Now()
	h.RequestStats("s", false, compute)
	for calls.Load() == 0 { // hitung pertama sudah mulai
		time.Sleep(5 * time.Millisecond)
	}
	h.MarkStatsDirty("s")              // perubahan selama hitung → perlu satu putaran lagi
	h.RequestStats("s", true, compute) // digabung (hitung pertama masih berjalan)
	h.RequestStats("s", true, compute)
	if d := time.Since(t0); d > 200*time.Millisecond {
		t.Fatalf("RequestStats memblokir %s", d)
	}
	if b, stale := h.CachedStats("s"); b != nil || !stale {
		t.Fatalf("cache sebelum hitung selesai: %q %v", b, stale)
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for {
		select {
		case <-sub.C:
		case <-time.After(100 * time.Millisecond):
		}
		_ = sub.Take()
		if b, stale := h.CachedStats("s"); string(b) == "2" && !stale {
			break
		}
		if time.Now().After(deadline) {
			b, stale := h.CachedStats("s")
			t.Fatalf("hasil akhir %q stale=%v, hitung %d×", b, stale, calls.Load())
		}
	}
	h.Close()
	if n := calls.Load(); n != 2 {
		t.Fatalf("hitung %d×, ingin 2 (permintaan selama hitung digabung)", n)
	}
	// setelah Close: tidak ada goroutine baru
	h.RequestStats("s", true, compute)
	time.Sleep(50 * time.Millisecond)
	if n := calls.Load(); n != 2 {
		t.Fatalf("RequestStats setelah Close masih menghitung (%d×)", n)
	}
}

// F/P-10 (integrasi SSE): selama hitung stats lambat, snapshot/progress/kartu baru/heartbeat tetap
// mengalir; event `stats` menyusul setelah hitung selesai.
func TestSSETidakMenungguStats(t *testing.T) {
	release := make(chan struct{})
	var released atomic.Bool
	statsComputeOverride = func(ctx context.Context, _ string) ([]byte, error) {
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return []byte(`{"total":1}`), nil
	}
	t.Cleanup(func() {
		if !released.Load() {
			close(release)
		}
		statsComputeOverride = nil
	})
	e := setup(t)
	ctx := context.Background()
	evs, stop := e.openSSE(t, e.coder)
	defer stop()

	// snapshot + progress tanpa menunggu stats
	_, seen := waitFor(t, evs, "progress", 3*time.Second)
	for _, x := range seen {
		if x.name == "stats" {
			t.Fatal("stats terkirim sebelum hitung selesai")
		}
	}
	// kartu baru tetap terkirim selama hitung berjalan
	pk := e.upsert(t, collectItem("n-async"))
	if _, err := e.pool.Exec(ctx, `SELECT pg_notify('search_events', $1)`,
		fmt.Sprintf(`{"sid":"%s","ch":"news","pks":[%d]}`, e.sid, pk)); err != nil {
		t.Fatal(err)
	}
	x, seen := waitFor(t, evs, "items-news", 4*time.Second)
	if !strings.Contains(x.data, fmt.Sprintf(`id="card-%d"`, pk)) {
		t.Fatalf("items-news tanpa kartu baru: %s", x.data)
	}
	for _, y := range seen {
		if y.name == "stats" {
			t.Fatal("stats terkirim sebelum hitung selesai")
		}
	}
	released.Store(true)
	close(release)
	st, _ := waitFor(t, evs, "stats", 5*time.Second)
	if st.data != `{"total":1}` {
		t.Fatalf("stats %s", st.data)
	}
}

func collectItem(id string) collect.RawItem {
	return collect.RawItem{Platform: "news", NativeID: id, URL: "https://detik.com/" + id,
		Title: "Banjir " + id, Text: "banjir", Outlet: "detik.com", Collector: "gdelt"}
}

// Review r2 (pemangkasan cache): entri sesi tanpa pelanggan yang hitung latarnya MASIH berjalan tidak
// boleh dibuang saat cache melewati maxStatsEntries. Dulu entri dibuang → tanda running hilang →
// RequestStats berikutnya membuat entri baru dan goroutine hitung kedua untuk sesi yang sama.
func TestHubPruneKeepsRunningStats(t *testing.T) {
	h := NewHub(nil, quietLog())
	defer h.Close()
	release := make(chan struct{})
	var calls atomic.Int32
	compute := func(ctx context.Context, _ string) ([]byte, error) {
		calls.Add(1)
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return []byte("ok"), nil
	}
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	h.RequestStats("lama", false, compute) // tanpa pelanggan, hitung tertahan
	for calls.Load() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	h.statsMu.Lock()
	before := h.stats["lama"]
	h.statsMu.Unlock()
	for i := range maxStatsEntries + 8 { // paksa pemangkasan
		h.CachedStats(fmt.Sprintf("lain-%d", i))
	}
	h.statsMu.Lock()
	after, n := h.stats["lama"], len(h.stats)
	h.statsMu.Unlock()
	if after != before {
		t.Fatal("entri sesi yang hitungnya masih berjalan dibuang saat pemangkasan")
	}
	if n > maxStatsEntries+1 {
		t.Fatalf("pemangkasan tidak berjalan: %d entri", n)
	}
	// permintaan baru selama hitung berjalan harus digabung, bukan memulai goroutine kedua
	h.RequestStats("lama", true, compute)
	time.Sleep(50 * time.Millisecond)
	if c := calls.Load(); c != 1 {
		t.Fatalf("hitung paralel kedua untuk sesi yang sama (%d×)", c)
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if b, _ := h.CachedStats("lama"); string(b) == "ok" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("hasil hitung tidak masuk cache entri sesi")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

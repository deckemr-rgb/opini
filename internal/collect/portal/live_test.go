//go:build live

package portal

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

// go test -tags live -run TestLive -v ./internal/collect/portal/
func TestLive(t *testing.T) {
	client := &http.Client{Timeout: 20 * time.Second}
	req := collect.Request{Query: "banjir jakarta", Limit: 40}
	total := 0
	for _, c := range All(Options{Client: client}) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		start := time.Now()
		out := make(chan collect.RawItem, 64)
		var items []collect.RawItem
		done := make(chan struct{})
		go func() {
			for it := range out {
				items = append(items, it)
			}
			close(done)
		}()
		_, err := c.Collect(ctx, req, out)
		close(out)
		<-done
		cancel()
		img, dated := 0, 0
		for _, it := range items {
			if it.ImageURL != "" {
				img++
			}
			if !it.CreatedAt.IsZero() {
				dated++
			}
		}
		pct := 0
		if len(items) > 0 {
			pct = img * 100 / len(items)
		}
		total += len(items)
		t.Logf("%-18s item=%3d gambar=%3d%% bertanggal=%3d waktu=%v err=%v", c.Name(), len(items), pct, dated, time.Since(start).Round(10*time.Millisecond), err)
		if len(items) > 0 {
			t.Logf("   contoh: %s | %s | %s", items[0].Title, items[0].URL, items[0].ImageURL)
		}
	}

	start := time.Now()
	m := NewMulti(Options{Client: client})
	out := make(chan collect.RawItem, 64)
	n := 0
	var firstAt time.Duration
	done := make(chan struct{})
	go func() {
		for range out {
			if n == 0 {
				firstAt = time.Since(start)
			}
			n++
		}
		close(done)
	}()
	_, err := m.Collect(context.Background(), collect.Request{Query: "banjir jakarta", Limit: 24}, out)
	close(out)
	<-done
	t.Logf("Multi: item=%d kartu-pertama=%v total=%v err=%v gagal=%v", n, firstAt.Round(10*time.Millisecond), time.Since(start).Round(10*time.Millisecond), err, m.Failed())
}

// go test -tags live -run TestLiveDeep -v ./internal/collect/portal/  (paging dalam mode Riset, 7 hari)
func TestLiveDeep(t *testing.T) {
	client := &http.Client{Timeout: 20 * time.Second}
	now := time.Now()
	req := collect.Request{Query: "banjir", Limit: 400, Since: now.Add(-7 * 24 * time.Hour), Until: now, Deep: true}
	total := 0
	for _, c := range All(Options{Client: client}) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		start := time.Now()
		out := make(chan collect.RawItem, 64)
		var items []collect.RawItem
		done := make(chan struct{})
		go func() {
			for it := range out {
				items = append(items, it)
			}
			close(done)
		}()
		_, err := c.Collect(ctx, req, out)
		close(out)
		<-done
		cancel()
		var oldest, newest time.Time
		undated := 0
		for _, it := range items {
			if it.CreatedAt.IsZero() {
				undated++
				continue
			}
			if oldest.IsZero() || it.CreatedAt.Before(oldest) {
				oldest = it.CreatedAt
			}
			if it.CreatedAt.After(newest) {
				newest = it.CreatedAt
			}
		}
		total += len(items)
		t.Logf("%-18s item=%3d tanpa_tanggal=%d rentang=%s..%s waktu=%v err=%v", c.Name(), len(items), undated,
			oldest.Format("01-02 15:04"), newest.Format("01-02 15:04"), time.Since(start).Round(time.Second), err)
	}
	t.Logf("total %d", total)
}

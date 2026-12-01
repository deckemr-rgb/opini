//go:build live

// Uji live manual: go test -tags live -run TestLive -v ./internal/collect/youtube/
package youtube

import (
	"context"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

func TestLiveYtDlp(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out := make(chan collect.RawItem, 100)
	start := time.Now()
	_, err := New().Collect(ctx, collect.Request{Query: "banjir jakarta", Limit: 20}, out)
	close(out)
	n := 0
	for it := range out {
		if n < 2 {
			t.Logf("contoh: %s | %s | thumb=%s | view=%d dur=%d", it.NativeID, it.Title, it.ImageURL, it.Metrics["view"], it.DurationS)
		}
		n++
	}
	t.Logf("yt-dlp: err=%v video=%d waktu=%v", err, n, time.Since(start))
}

// go test -tags live -run TestLiveRiset -v ./internal/collect/youtube/  (mode Riset: 7 hari, Limit 1500)
func TestLiveRiset(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	now := time.Now()
	out := make(chan collect.RawItem, 64)
	start := time.Now()
	n := 0
	done := make(chan struct{})
	go func() {
		for range out {
			n++
		}
		close(done)
	}()
	_, err := New().Collect(ctx, collect.Request{Query: "banjir", Limit: 1500, Since: now.Add(-7 * 24 * time.Hour), Until: now}, out)
	close(out)
	<-done
	t.Logf("yt-dlp riset: err=%v video=%d waktu=%v", err, n, time.Since(start).Round(time.Second))
}

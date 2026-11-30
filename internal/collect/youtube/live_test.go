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

package jobs

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/opini-riset/opini/internal/collect/news"
)

// Galat resolusi Google News: permanen → batal di percobaan pertama; sementara (429, jaringan) → diulang
// sekali dengan jeda > penalti limiter, lalu batal di percobaan terakhir. Pesan menyebut URL perantara tetap dipakai.
func TestLinkResolveOutcome(t *testing.T) {
	isCancel := func(err error) bool {
		var ce *rivertype.JobCancelError
		return errors.As(err, &ce)
	}
	perm := fmt.Errorf("%w: Google menolak RPC Fbv4je", news.ErrNotResolved)
	if err := linkResolveOutcome(7, 1, 2, perm); !isCancel(err) || !errors.Is(err, news.ErrNotResolved) {
		t.Fatalf("permanen harus batal: %v", err)
	}
	rl := fmt.Errorf("%w: HTTP 429", news.ErrResolveRateLimited)
	if err := linkResolveOutcome(7, 1, 2, rl); isCancel(err) || !errors.Is(err, news.ErrResolveRateLimited) {
		t.Fatalf("rate limit percobaan 1 harus diulang: %v", err)
	}
	if err := linkResolveOutcome(7, 2, 2, rl); !isCancel(err) {
		t.Fatalf("percobaan terakhir harus batal: %v", err)
	}
	if err := linkResolveOutcome(7, 1, 2, context.DeadlineExceeded); isCancel(err) {
		t.Fatalf("timeout percobaan 1 harus diulang: %v", err)
	}
	w := &linkResolveWorker{}
	if d := time.Until(w.NextRetry(&river.Job[LinkResolveArgs]{})); d < time.Minute+30*time.Second {
		t.Fatalf("jeda retry %v harus > penalti limiter 1 menit", d)
	}
}

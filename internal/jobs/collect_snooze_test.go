package jobs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/telegram"
)

// errCollector langsung mengembalikan galat tertentu tanpa item.
type errCollector struct {
	name string
	err  error
}

func (s *errCollector) Platform() string           { return collect.News }
func (s *errCollector) Name() string               { return s.name }
func (s *errCollector) Capabilities() collect.Caps { return collect.Caps{} }
func (s *errCollector) Collect(context.Context, collect.Request, chan<- collect.RawItem) (string, error) {
	return "", s.err
}

func (e *stateEnv) errRun(t *testing.T, c *errCollector) int64 {
	t.Helper()
	ctx := context.Background()
	e.n++
	sid := fmt.Sprintf("7a1c2c0e-3333-4a2b-9c3d-%012d", e.n)
	collect.Override(c.name, c)
	t.Cleanup(func() { collect.Override(c.name, nil) })
	if _, err := e.pool.Exec(ctx, `INSERT INTO search_sessions (id, query, channels, mode) VALUES ($1, 'banjir', '{news}', 'cepat')`, sid); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := e.pool.QueryRow(ctx, `INSERT INTO collection_runs (search_session_id, query_text, platform, collector, status)
		VALUES ($1, 'banjir', 'news', $2, 'antri') RETURNING id`, sid, c.name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func snoozeDur(err error) (time.Duration, bool) {
	var se *river.JobSnoozeError
	if errors.As(err, &se) {
		return se.Duration, true
	}
	return 0, false
}

// Regresi F/P-7 dan F-1 (review M1 r2): collector sibuk → snooze tanpa memakan attempt dan run kembali antri;
// rate limit dengan sisa jeda diketahui → snooze sampai jeda usai, atau gagal 'ratelimit' bila melewati batas.
func TestCollectSnoozeHints(t *testing.T) {
	e := newStateEnv(t)

	t.Run("sibuk → snooze sesuai SnoozeFor, run antri", func(t *testing.T) {
		id := e.errRun(t, &errCollector{name: "stub-sibuk",
			err: &collect.Error{Kind: collect.ErrRetry, Err: &telegram.BusyError{Wait: 17 * time.Second}}})
		err := e.w.Work(context.Background(), job(id, 1, 3))
		if d, ok := snoozeDur(err); !ok || d != 17*time.Second {
			t.Fatalf("mau snooze 17s, dapat %v", err)
		}
		if st, _, _ := e.state(t, id); st != "antri" {
			t.Fatalf("status %s, mau antri", st)
		}
	})

	t.Run("sibuk melewati busyGiveUp → gagal 'sibuk' dengan pesan final (bukan 'dicoba lagi')", func(t *testing.T) {
		id := e.errRun(t, &errCollector{name: "stub-sibuk-lama",
			err: &collect.Error{Kind: collect.ErrRetry, Err: &telegram.BusyError{Wait: 17 * time.Second}}})
		if _, err := e.pool.Exec(context.Background(), `UPDATE search_sessions SET created_at = now() - interval '25 minutes'
			WHERE id = (SELECT search_session_id FROM collection_runs WHERE id = $1)`, id); err != nil {
			t.Fatal(err)
		}
		err := e.w.Work(context.Background(), job(id, 1, 3))
		if _, ok := snoozeDur(err); ok {
			t.Fatal("melewati busyGiveUp tidak boleh di-snooze")
		}
		var msg string
		if err := e.pool.QueryRow(context.Background(), `SELECT COALESCE(error_msg,'') FROM collection_runs WHERE id=$1`, id).Scan(&msg); err != nil {
			t.Fatal(err)
		}
		if st, code, _ := e.state(t, id); st != "gagal" || code != "sibuk" {
			t.Fatalf("status %s/%s", st, code)
		}
		if strings.Contains(msg, "dicoba lagi") || !strings.Contains(msg, "lebih dari 20 menit") || !strings.Contains(msg, "run dihentikan") {
			t.Fatalf("pesan tidak final/jujur: %q", msg)
		}
	})

	t.Run("cooldown 5 menit → snooze sampai jeda usai", func(t *testing.T) {
		id := e.errRun(t, &errCollector{name: "stub-cooldown",
			err: &collect.Error{Kind: collect.ErrRateLimit, Err: &telegram.CooldownError{Until: time.Now().Add(5 * time.Minute)}}})
		err := e.w.Work(context.Background(), job(id, 1, 3))
		if d, ok := snoozeDur(err); !ok || d < 4*time.Minute || d > 6*time.Minute {
			t.Fatalf("mau snooze ±5m, dapat %v", err)
		}
		if st, code, _ := e.state(t, id); st != "ratelimit" || code != "ratelimit" {
			t.Fatalf("status %s/%s", st, code)
		}
	})

	t.Run("FLOOD_WAIT 1 jam → gagal ratelimit (bukan snooze sia-sia, bukan 'tambahkan akun')", func(t *testing.T) {
		fe := &telegram.FloodError{Wait: time.Hour, Err: errors.New("FLOOD_WAIT_3600")}
		id := e.errRun(t, &errCollector{name: "stub-flood",
			err: &collect.Error{Kind: collect.ErrRateLimit, Err: fmt.Errorf("telegram FLOOD_WAIT: %w", fe)}})
		err := e.w.Work(context.Background(), job(id, 1, 3))
		if _, ok := snoozeDur(err); ok {
			t.Fatal("jeda melewati batas tidak boleh di-snooze")
		}
		var msg string
		if err := e.pool.QueryRow(context.Background(), `SELECT COALESCE(error_msg,'') FROM collection_runs WHERE id=$1`, id).Scan(&msg); err != nil {
			t.Fatal(err)
		}
		if st, code, _ := e.state(t, id); st != "gagal" || code != "ratelimit" || strings.Contains(msg, "tambahkan akun") {
			t.Fatalf("status %s/%s pesan %q", st, code, msg)
		}
	})
}

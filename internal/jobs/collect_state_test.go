package jobs

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

// stubCollector mengirim items lalu (opsional) menunggu ctx berakhir — meniru collector lambat
// (yt-dlp/GDELT) yang tidak selesai sebelum batas waktu job.
type stubCollector struct {
	name  string
	items []collect.RawItem
	block bool
}

func (s *stubCollector) Platform() string           { return collect.News }
func (s *stubCollector) Name() string               { return s.name }
func (s *stubCollector) Capabilities() collect.Caps { return collect.Caps{} }
func (s *stubCollector) Collect(ctx context.Context, _ collect.Request, out chan<- collect.RawItem) (string, error) {
	for _, it := range s.items {
		select {
		case out <- it:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	if s.block {
		<-ctx.Done()
		return "", ctx.Err()
	}
	return "", nil
}

type stateEnv struct {
	pool *pgxpool.Pool
	w    *collectWorker
	n    int
}

func newStateEnv(t *testing.T) *stateEnv {
	t.Helper()
	u := testpg.Start(t)
	pool, err := store.Open(context.Background(), u)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	keys, err := pseudo.NewKeys(base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")))
	if err != nil {
		t.Fatal(err)
	}
	return &stateEnv{pool: pool, w: &collectWorker{d: &Deps{DB: pool, Keys: keys, Log: slog.New(slog.DiscardHandler)}}}
}

// run membuat sesi + satu run berstatus status dengan collector c (didaftarkan via Override).
func (e *stateEnv) run(t *testing.T, c *stubCollector, status string) (string, int64) {
	t.Helper()
	ctx := context.Background()
	e.n++
	sid := fmt.Sprintf("7a1c2c0e-2222-4a2b-9c3d-%012d", e.n)
	collect.Override(c.name, c)
	t.Cleanup(func() { collect.Override(c.name, nil) })
	if _, err := e.pool.Exec(ctx, `INSERT INTO search_sessions (id, query, channels, mode) VALUES ($1, 'banjir', '{news}', 'cepat')`, sid); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := e.pool.QueryRow(ctx, `INSERT INTO collection_runs (search_session_id, query_text, platform, collector, status)
		VALUES ($1, 'banjir', 'news', $2, $3) RETURNING id`, sid, c.name, status).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return sid, id
}

func job(runID int64, attempt, max int) *river.Job[CollectArgs] {
	return &river.Job[CollectArgs]{JobRow: &rivertype.JobRow{Attempt: attempt, MaxAttempts: max}, Args: CollectArgs{RunID: runID}}
}

func (e *stateEnv) state(t *testing.T, runID int64) (status, code string, found int) {
	t.Helper()
	if err := e.pool.QueryRow(context.Background(), `SELECT status, COALESCE(error_code,''), items_found FROM collection_runs WHERE id=$1`, runID).
		Scan(&status, &code, &found); err != nil {
		t.Fatal(err)
	}
	return
}

func (e *stateEnv) sessionStatus(t *testing.T, sid string) string {
	t.Helper()
	var st string
	if err := e.pool.QueryRow(context.Background(), `SELECT status FROM search_sessions WHERE id=$1`, sid).Scan(&st); err != nil {
		t.Fatal(err)
	}
	return st
}

func newsItem(i int) collect.RawItem {
	return collect.RawItem{Platform: collect.News, NativeID: fmt.Sprintf("n%d", i), URL: fmt.Sprintf("https://kompas.com/banjir-%d", i),
		Title: "Banjir Jakarta", Text: "banjir melanda", Outlet: "kompas.com", CreatedAt: time.Now().Add(-time.Hour)}
}

func isCancel(err error) bool {
	var ce *river.JobCancelError
	return errors.As(err, &ce)
}

func isSnooze(err error) bool {
	var se *river.JobSnoozeError
	return errors.As(err, &se)
}

func TestCollectRunStateMachine(t *testing.T) {
	e := newStateEnv(t)

	t.Run("run selesai/gagal → JobCancel tanpa menghidupkan kembali", func(t *testing.T) {
		for _, st := range []string{"selesai", "gagal"} {
			c := &stubCollector{name: "stub-closed-" + st, items: []collect.RawItem{newsItem(1)}}
			_, id := e.run(t, c, st)
			err := e.w.Work(context.Background(), job(id, 1, 3))
			if !isCancel(err) {
				t.Fatalf("%s: mau JobCancel, dapat %v", st, err)
			}
			if got, _, n := e.state(t, id); got != st || n != 0 {
				t.Fatalf("%s: status berubah menjadi %s (item %d)", st, got, n)
			}
		}
	})

	t.Run("timeout job tanpa item → gagal (bukan snooze)", func(t *testing.T) {
		c := &stubCollector{name: "stub-timeout-kosong", block: true}
		sid, id := e.run(t, c, "antri")
		ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
		defer cancel()
		err := e.w.Work(ctx, job(id, 1, 3))
		if isSnooze(err) {
			t.Fatal("timeout job tidak boleh snooze (berulang tanpa batas)")
		}
		if err != nil {
			t.Fatalf("mau nil setelah failRun, dapat %v", err)
		}
		if st, code, _ := e.state(t, id); st != "gagal" || code != "timeout" {
			t.Fatalf("status %s/%s", st, code)
		}
		if e.sessionStatus(t, sid) != "selesai" {
			t.Fatal("sesi harus tertutup setelah run terakhir gagal")
		}
	})

	t.Run("timeout job dengan item → selesai sebagian", func(t *testing.T) {
		c := &stubCollector{name: "stub-timeout-isi", items: []collect.RawItem{newsItem(10), newsItem(11), newsItem(12)}, block: true}
		sid, id := e.run(t, c, "antri")
		// batch < batchSize: item hanya di-flush oleh timer (1,5 s) atau flush akhir setelah deadline
		ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
		defer cancel()
		if err := e.w.Work(ctx, job(id, 1, 3)); err != nil {
			t.Fatalf("mau nil, dapat %v", err)
		}
		st, code, n := e.state(t, id)
		if st != "selesai" || code != "timeout" || n != 3 {
			t.Fatalf("status %s/%s item %d", st, code, n)
		}
		if e.sessionStatus(t, sid) != "selesai" {
			t.Fatal("sesi harus selesai")
		}
	})

	t.Run("shutdown worker → snooze, run tetap terbuka", func(t *testing.T) {
		c := &stubCollector{name: "stub-shutdown", block: true}
		_, id := e.run(t, c, "antri")
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(300*time.Millisecond, cancel)
		err := e.w.Work(ctx, job(id, 1, 3))
		if !isSnooze(err) {
			t.Fatalf("mau JobSnooze, dapat %v", err)
		}
		if st, _, _ := e.state(t, id); st != "berjalan" {
			t.Fatalf("status %s", st)
		}
	})

	t.Run("galat ingest pada attempt terakhir → run gagal & sesi tertutup", func(t *testing.T) {
		bad := newsItem(20)
		bad.Text = "teks dengan NUL \x00 ditolak Postgres"
		bad.Title = "judul \x00"
		c := &stubCollector{name: "stub-ingest", items: []collect.RawItem{bad}}
		sid, id := e.run(t, c, "antri")
		err := e.w.Work(context.Background(), job(id, 2, 3))
		if err == nil || isCancel(err) {
			t.Fatalf("attempt belum terakhir: mau galat biasa (retry), dapat %v", err)
		}
		if st, _, _ := e.state(t, id); st != "berjalan" {
			t.Fatalf("attempt 2: status %s", st)
		}
		err = e.w.Work(context.Background(), job(id, 3, 3))
		if !isCancel(err) {
			t.Fatalf("attempt terakhir: mau JobCancel, dapat %v", err)
		}
		if st, code, _ := e.state(t, id); st != "gagal" || code != "ingest" {
			t.Fatalf("status %s/%s", st, code)
		}
		if e.sessionStatus(t, sid) != "selesai" {
			t.Fatal("sesi harus tertutup")
		}
	})
}

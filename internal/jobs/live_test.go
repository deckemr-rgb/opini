package jobs_test

import (
	"context"
	"encoding/base64"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/jobs"
	"github.com/opini-riset/opini/internal/netsafe"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/search"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

// TestLiveBanjirJakarta uji live singkat dengan collector nyata (gdelt, gnews, ytdlp) mode cepat.
// Jalankan: OPINI_LIVE=1 go test -run TestLive -v ./internal/jobs/
func TestLiveBanjirJakarta(t *testing.T) {
	if os.Getenv("OPINI_LIVE") != "1" {
		t.Skip("set OPINI_LIVE=1 untuk uji live")
	}
	u := testpg.Start(t)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	pool, err := store.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := jobs.MigrateRiver(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	keys, _ := pseudo.NewKeys(base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")))
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	deps := &jobs.Deps{DB: pool, Keys: keys, HTTP: netsafe.NewClient(netsafe.Options{}), Log: log}
	rc, err := jobs.NewClientWith(deps, map[string]int{jobs.QueueCollect: 6})
	if err != nil {
		t.Fatal(err)
	}
	if err := rc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { sc, c := context.WithTimeout(context.Background(), 10*time.Second); defer c(); _ = rc.Stop(sc) }()
	now := time.Now()
	start := time.Now()
	sid, err := search.CreateSession(ctx, pool, rc, 0, search.CreateReq{Query: "banjir jakarta", Channels: []string{"news", "youtube"},
		Since: now.Add(-7 * 24 * time.Hour), Until: now, Mode: search.ModeCepat})
	if err != nil {
		t.Fatal(err)
	}
	var first time.Duration
	for {
		var n int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM run_items`).Scan(&n)
		if n > 0 && first == 0 {
			first = time.Since(start)
		}
		var st string
		_ = pool.QueryRow(ctx, `SELECT status FROM search_sessions WHERE id=$1::uuid`, sid).Scan(&st)
		if st == "selesai" || ctx.Err() != nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	rows, err := pool.Query(ctx, `SELECT collector, status, items_found, COALESCE(error_code,''), COALESCE(left(error_msg,120),''),
		extract(epoch FROM finished_at - started_at)::int FROM collection_runs WHERE search_session_id=$1::uuid ORDER BY id`, sid)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var col, st, code, msg string
		var n int
		var dur *int
		_ = rows.Scan(&col, &st, &n, &code, &msg, &dur)
		d := -1
		if dur != nil {
			d = *dur
		}
		t.Logf("run %-6s status=%-9s item=%-4d durasi=%ds %s %s", col, st, n, d, code, msg)
	}
	rows.Close()
	ps, st, _ := search.Progress(ctx, pool, sid)
	t.Logf("sesi %s status=%s; item pertama ter-upsert setelah %s; total waktu %s", sid, st, first.Round(time.Millisecond), time.Since(start).Round(time.Second))
	for _, p := range ps {
		t.Logf("kanal %-8s %-9s %d/%d %s", p.Channel, p.Status, p.Found, p.Target, p.Error)
	}
	s, err := search.ComputeStats(ctx, pool, sid)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("stats total=%d by_channel=%v top_domains=%v", s.Total, s.ByChannel, s.TopDomains)
}

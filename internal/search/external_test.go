package search

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/external"
	"github.com/opini-riset/opini/internal/collect/external/externaltest"
	"github.com/opini-riset/opini/internal/jobs"
)

// Kriteria terima M2: pencarian tetap berhasil walau satu kanal (worker eksternal) keluar dengan exit 12
// (platform berubah). Worker palsu dijalankan lewat runner eksternal sungguhan (proses + Job Object).
func TestPencarianTetapBerhasilWalauSatuKanalExit12(t *testing.T) {
	e := setupDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	exe, err := externaltest.Build(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	mk := func(name, platform string, args ...string) *external.Collector {
		c, err := external.New(external.Spec{Name: name, Platform: platform, Command: exe, Args: args,
			Timeout: external.Duration(30 * time.Second), TmpDir: t.TempDir(), LogDir: t.TempDir()}, nil, log)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	xw := mk("twscrape", collect.X, "-mode", "exit12")
	tw := mk("tiktokapi", collect.TikTok, "-mode", "ok", "-n", "3")
	gd := &fakeCollector{name: "gdelt", platform: collect.News, items: newsItems(5)}
	over := map[string]collect.Collector{"gdelt": gd, "gnews": &fakeCollector{name: "gnews", platform: collect.News},
		"portal": &fakeCollector{name: "portal", platform: collect.News}, "twscrape": xw, "tiktokapi": tw}
	for n, c := range over {
		collect.Override(n, c)
	}
	t.Cleanup(func() {
		for n := range over {
			collect.Override(n, nil)
		}
	})

	deps := &jobs.Deps{DB: e.pool, Keys: testKeys(t), Log: log}
	rc, err := jobs.NewClientWith(deps, map[string]int{jobs.QueueCollect: 3})
	if err != nil {
		t.Fatal(err)
	}
	var uid int64
	if err := e.pool.QueryRow(ctx, `INSERT INTO users (username, role, password_hash) VALUES ('peneliti1','peneliti','x') RETURNING id`).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	sid, err := CreateSession(ctx, e.pool, rc, uid, CreateReq{Query: "banjir jakarta", Channels: []string{"news", "x", "tiktok"},
		Since: now.Add(-7 * 24 * time.Hour), Until: now, Mode: ModeCepat})
	if err != nil {
		t.Fatal(err)
	}
	if err := rc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		sctx, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		_ = rc.Stop(sctx)
	}()
	waitForDB(t, 90*time.Second, "sesi selesai", func() bool {
		return count(t, e.pool, `SELECT count(*) FROM search_sessions WHERE id = $1::uuid AND status = 'selesai'`, sid) == 1
	})
	if n := count(t, e.pool, `SELECT count(*) FROM collection_runs WHERE search_session_id = $1::uuid AND platform = 'x'
		AND collector = 'twscrape' AND status = 'gagal' AND error_code = 'platform_berubah'`, sid); n != 1 {
		t.Fatalf("run x mestinya gagal platform_berubah (%d)", n)
	}
	if n := count(t, e.pool, `SELECT count(*) FROM collection_runs WHERE search_session_id = $1::uuid AND platform = 'x'
		AND error_msg LIKE '%galat uji 12%'`, sid); n != 1 {
		t.Fatal("pesan galat run x tidak memuat alasan dari worker")
	}
	if n := count(t, e.pool, `SELECT items_found FROM collection_runs WHERE search_session_id = $1::uuid AND collector = 'tiktokapi'
		AND status = 'selesai'`, sid); n != 3 {
		t.Fatalf("tiktok items_found = %d, mau 3", n)
	}
	if n := count(t, e.pool, `SELECT items_found FROM collection_runs WHERE search_session_id = $1::uuid AND collector = 'gdelt'`, sid); n != 5 {
		t.Fatalf("gdelt items_found = %d, mau 5", n)
	}
	if n := count(t, e.pool, `SELECT count(*) FROM posts WHERE platform = 'tiktok' AND text LIKE '%ꦗꦮ%'`); n != 3 {
		t.Fatalf("post tiktok (UTF-8 aksara Jawa) = %d, mau 3", n)
	}
	if n := count(t, e.pool, `SELECT count(*) FROM posts`); n != 8 {
		t.Fatalf("posts = %d, mau 8", n)
	}
	// A newly constructed worker must consult the shared pause before starting its executable.
	restarted := mk("twscrape", collect.X, "-mode", "ok", "-n", "1").WithPauseDB(e.pool)
	out := make(chan collect.RawItem, 2)
	_, err = restarted.Collect(ctx, collect.Request{}, out)
	var ce *collect.Error
	if !errors.As(err, &ce) || ce.Kind != collect.ErrPlatformChanged || len(out) != 0 {
		t.Fatalf("worker baru, items=%d err=%v", len(out), err)
	}
	if _, err = e.pool.Exec(ctx, `UPDATE channel_pauses SET paused_until=now()-interval '1 second' WHERE platform='x'`); err != nil {
		t.Fatal(err)
	}
	if _, err = restarted.Collect(ctx, collect.Request{Query: "uji"}, out); err != nil || len(out) != 1 {
		t.Fatalf("setelah jeda, items=%d err=%v", len(out), err)
	}
}

// Kanal worker eksternal yang belum terpasang langsung gagal 'belum_tersedia' (tanpa job).
func TestPlanRunsWorkerBelumTerpasang(t *testing.T) {
	collect.Override("gplay", nil)
	runs := planRuns(CreateReq{Query: "q", Channels: []string{collect.PlayStore}})
	if len(runs) != 1 || runs[0].failCode != "belum_tersedia" || runs[0].collector != "gplay" {
		t.Fatalf("runs: %+v", runs)
	}
}

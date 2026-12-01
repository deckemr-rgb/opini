package search

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/jobs"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

// ---- unit: ParseCreateForm ----

func TestParseCreateFormForm(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, WIB)
	f := url.Values{"query": {"  banjir   jakarta "}, "channels": {"news", "youtube"}, "range": {"24h"},
		"mode": {"cepat"}, "target_news": {"5000"}, "target_youtube": {"30"}, "variants": {"banjir dki, rob jakarta"}}
	r := httptest.NewRequest("POST", "/api/search", strings.NewReader(f.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req, err := parseCreate(r, now)
	if err != nil {
		t.Fatal(err)
	}
	if req.Query != "banjir jakarta" || req.Mode != ModeCepat {
		t.Fatalf("query/mode: %+v", req)
	}
	if len(req.Variants) != 2 || req.Variants[1] != "rob jakarta" {
		t.Fatalf("varian: %v", req.Variants)
	}
	if req.Targets["news"] != MaxTarget || req.Targets["youtube"] != 30 {
		t.Fatalf("target: %v", req.Targets)
	}
	if !req.Until.Equal(now) || req.Until.Sub(req.Since) != 24*time.Hour {
		t.Fatalf("rentang: %v - %v", req.Since, req.Until)
	}
}

func TestParseCreateFormJSON(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, WIB)
	body := `{"query":"ppn 12%","channels":["news","telegram"],"since":"2026-11-20","until":"2026-11-22","mode":"riset","targets":{"news":300}}`
	r := httptest.NewRequest("POST", "/api/search", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json; charset=utf-8")
	req, err := parseCreate(r, now)
	if err != nil {
		t.Fatal(err)
	}
	// mode riset: target news dinaikkan ke minimum RisetTargets (2000); kanal tanpa minimum tetap.
	if req.Mode != ModeRiset || req.Targets["news"] != MaxTarget || req.Targets["telegram"] != 200 {
		t.Fatalf("%+v", req)
	}
	if got := req.Since.In(WIB).Format("2006-01-02 15:04"); got != "2026-11-20 00:00" {
		t.Fatalf("since %s", got)
	}
	days := splitDays(req.Since, req.Until)
	if len(days) != 3 {
		t.Fatalf("splitDays = %d hari, mau 3: %v", len(days), days)
	}
	runs := planRuns(req)
	gd, tg := 0, 0
	for _, rs := range runs {
		if rs.collector == "gdelt" {
			gd++
		}
		if rs.platform == "telegram" && rs.failCode == "belum_tersedia" {
			tg++
		}
	}
	if gd != 3 || tg != 1 {
		t.Fatalf("rencana run riset: gdelt=%d telegram=%d", gd, tg)
	}
}

func TestParseCreateFormInvalid(t *testing.T) {
	for _, body := range []string{`{"query":""}`, `{"query":"x","channels":["myspace"]}`, `{"query":"x","mode":"kilat"}`,
		`{"query":"x","range":"custom","since":"2026-11-30","until":"2026-11-01"}`} {
		r := httptest.NewRequest("POST", "/api/search", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if _, err := ParseCreateForm(r); err == nil {
			t.Errorf("mau galat untuk %s", body)
		}
	}
}

// ---- integrasi ----

type fakeCollector struct {
	name, platform string
	items          []collect.RawItem
	err            error
	mu             sync.Mutex
	calls          int
}

func (f *fakeCollector) Platform() string           { return f.platform }
func (f *fakeCollector) Name() string               { return f.name }
func (f *fakeCollector) Capabilities() collect.Caps { return collect.Caps{} }
func (f *fakeCollector) Collect(ctx context.Context, req collect.Request, out chan<- collect.RawItem) (string, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	for _, it := range f.items {
		select {
		case out <- it:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return "", f.err
}

func newsItems(n int) []collect.RawItem {
	base := time.Date(2026, 11, 30, 1, 0, 0, 0, time.UTC) // 08:00 WIB, Senin
	var out []collect.RawItem
	for i := range n {
		dom := "kompas.com"
		if i%3 == 0 {
			dom = "detik.com"
		}
		u := fmt.Sprintf("https://%s/read/2026/11/30/%d/banjir-jakarta-%d", dom, i, i)
		out = append(out, collect.RawItem{Platform: collect.News, NativeID: u, URL: u, Outlet: dom,
			Title: fmt.Sprintf("Banjir Jakarta rendam %d RT di Kampung Melayu", i), Text: "Banjir Jakarta meluas, warga mengungsi #banjirjakarta",
			CreatedAt: base.Add(time.Duration(i%3) * time.Hour), ImageURL: fmt.Sprintf("https://%s/img/%d.jpg", dom, i), Collector: "gdelt"})
	}
	return out
}

func ytItems() []collect.RawItem {
	base := time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC)
	var out []collect.RawItem
	for i, id := range []string{"vidAAAAAAA1", "vidAAAAAAA2", "vidAAAAAAA3"} {
		out = append(out, collect.RawItem{Platform: collect.YouTube, NativeID: id, URL: "https://www.youtube.com/watch?v=" + id,
			Author: collect.Author{Handle: "@budisantoso", Name: "Budi Santoso"},
			Title:  "Banjir Jakarta live " + id, Text: "Hubungi posko banjir 0812-3456-7890 atau budi@contoh.id https://www.youtube.com/watch?v=vidAAAAAAA1",
			CreatedAt: base, Metrics: map[string]int64{"view": int64(100 * (i + 1)), "like": 10}, Collector: "ytdlp"})
	}
	return out
}

type dbEnv struct {
	pool *pgxpool.Pool
	url  string
}

func setupDB(t *testing.T) dbEnv {
	t.Helper()
	u := testpg.Start(t)
	ctx := context.Background()
	pool, err := store.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := jobs.MigrateRiver(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	return dbEnv{pool: pool, url: u}
}

func testKeys(t *testing.T) *pseudo.Keys {
	k, err := pseudo.NewKeys(base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func waitForDB(t *testing.T, d time.Duration, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout menunggu %s", what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func count(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func TestSessionEndToEnd(t *testing.T) {
	e := setupDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	gd := &fakeCollector{name: "gdelt", platform: collect.News, items: newsItems(30)}
	gn := &fakeCollector{name: "gnews", platform: collect.News, err: &collect.Error{Kind: collect.ErrPermanent, Err: fmt.Errorf("gnews: diblokir uji")}}
	yt := &fakeCollector{name: "ytdlp", platform: collect.YouTube, items: ytItems()}
	collect.Override("gdelt", gd)
	collect.Override("gnews", gn)
	collect.Override("ytdlp", yt)
	collect.Override("portal", &fakeCollector{name: "portal", platform: collect.News})
	t.Cleanup(func() {
		collect.Override("gdelt", nil)
		collect.Override("gnews", nil)
		collect.Override("ytdlp", nil)
		collect.Override("portal", nil)
	})

	// LISTEN search_events + post_updates
	lc, err := pgx.Connect(ctx, e.url)
	if err != nil {
		t.Fatal(err)
	}
	defer lc.Close(context.Background())
	if _, err := lc.Exec(ctx, `LISTEN search_events`); err != nil {
		t.Fatal(err)
	}
	var evMu sync.Mutex
	var events []jobs.SearchEvent
	lctx, lcancel := context.WithCancel(ctx)
	ldone := make(chan struct{})
	go func() {
		defer close(ldone)
		for {
			n, err := lc.WaitForNotification(lctx)
			if err != nil {
				return
			}
			var ev jobs.SearchEvent
			if json.Unmarshal([]byte(n.Payload), &ev) == nil {
				evMu.Lock()
				events = append(events, ev)
				evMu.Unlock()
			}
		}
	}()

	log := slog.New(slog.DiscardHandler)
	deps := &jobs.Deps{DB: e.pool, Keys: testKeys(t), Log: log}
	rc, err := jobs.NewClientWith(deps, map[string]int{jobs.QueueCollect: 2})
	if err != nil {
		t.Fatal(err)
	}

	var uid int64
	if err := e.pool.QueryRow(ctx, `INSERT INTO users (username, role, password_hash) VALUES ('peneliti1','peneliti','x') RETURNING id`).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	sid, err := CreateSession(ctx, e.pool, rc, uid, CreateReq{Query: "banjir jakarta", Channels: []string{"news", "youtube", "telegram"},
		Since: now.Add(-7 * 24 * time.Hour), Until: now, Mode: ModeCepat})
	if err != nil {
		t.Fatal(err)
	}
	// portal (palsu, kosong) + gdelt + gnews (news), ytdlp, telegram (gagal langsung)
	if n := count(t, e.pool, `SELECT count(*) FROM collection_runs WHERE search_session_id = $1::uuid`, sid); n != 5 {
		t.Fatalf("run = %d, mau 5", n)
	}
	if n := count(t, e.pool, `SELECT count(*) FROM river_job WHERE kind = 'collect' AND priority = 1`); n != 4 {
		t.Fatalf("job collect = %d, mau 4", n)
	}
	if n := count(t, e.pool, `SELECT count(*) FROM collection_runs WHERE search_session_id = $1::uuid AND platform='telegram'
		AND status='gagal' AND error_code='belum_tersedia'`, sid); n != 1 {
		t.Fatal("run telegram tidak ditandai gagal belum_tersedia")
	}

	if err := rc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		sctx, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		_ = rc.Stop(sctx)
	}()
	waitForDB(t, 60*time.Second, "sesi selesai", func() bool {
		return count(t, e.pool, `SELECT count(*) FROM search_sessions WHERE id = $1::uuid AND status = 'selesai'`, sid) == 1
	})
	if n := count(t, e.pool, `SELECT count(*) FROM posts`); n != 33 {
		t.Fatalf("posts = %d, mau 33", n)
	}
	if n := count(t, e.pool, `SELECT count(*) FROM run_items`); n != 33 {
		t.Fatalf("run_items = %d, mau 33", n)
	}
	if n := count(t, e.pool, `SELECT items_found FROM collection_runs WHERE search_session_id = $1::uuid AND collector='gdelt'`, sid); n != 30 {
		t.Fatalf("items_found gdelt = %d", n)
	}
	if n := count(t, e.pool, `SELECT count(*) FROM collection_runs WHERE search_session_id = $1::uuid AND collector='gnews'
		AND status='gagal' AND error_code='permanen'`, sid); n != 1 {
		t.Fatal("run gnews mestinya gagal permanen")
	}
	// enrich_article di-enqueue untuk berita baru
	if n := count(t, e.pool, `SELECT count(*) FROM river_job WHERE kind = 'enrich_article'`); n != 30 {
		t.Fatalf("job enrich_article = %d, mau 30", n)
	}

	// NOTIFY: item per kanal (pk), progress, done
	waitForDB(t, 10*time.Second, "notify done", func() bool {
		evMu.Lock()
		defer evMu.Unlock()
		for _, ev := range events {
			if ev.Type == "done" && ev.SID == sid {
				return true
			}
		}
		return false
	})
	evMu.Lock()
	pkNews, pkYT, prog, chErr := 0, 0, 0, 0
	for _, ev := range events {
		if ev.SID != sid {
			t.Errorf("sid asing di notify: %s", ev.SID)
		}
		switch {
		case ev.Type == "" && ev.Ch == "news":
			pkNews += len(ev.PKs)
		case ev.Type == "" && ev.Ch == "youtube":
			pkYT += len(ev.PKs)
		case ev.Type == "progress":
			prog++
		case ev.Type == "channel_error":
			chErr++
		}
	}
	evMu.Unlock()
	if pkNews != 30 || pkYT != 3 || prog == 0 || chErr == 0 {
		t.Fatalf("notify: news=%d yt=%d progress=%d channel_error=%d", pkNews, pkYT, prog, chErr)
	}
	lcancel()
	<-ldone

	// Progress
	ps, st, err := Progress(ctx, e.pool, sid)
	if err != nil {
		t.Fatal(err)
	}
	if st != "selesai" || len(ps) != 3 {
		t.Fatalf("progress: %s %+v", st, ps)
	}
	if ps[0].Channel != "news" || ps[0].Status != "selesai" || ps[0].Found != 30 || ps[0].Target != 200 {
		t.Fatalf("progress news: %+v", ps[0])
	}
	if ps[2].Channel != "telegram" || ps[2].Status != "gagal" || ps[2].Error != jobs.MsgTelegram {
		t.Fatalf("progress telegram: %+v", ps[2])
	}

	// Idempoten: jalankan job collect gdelt sekali lagi → tanpa duplikat
	var gdRun int64
	if err := e.pool.QueryRow(ctx, `SELECT id FROM collection_runs WHERE search_session_id = $1::uuid AND collector='gdelt'`, sid).Scan(&gdRun); err != nil {
		t.Fatal(err)
	}
	// R2: run yang sudah 'selesai' tidak boleh dihidupkan kembali → job dibatalkan, collector tidak dipanggil.
	res, err := rc.Insert(ctx, jobs.CollectArgs{RunID: gdRun}, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitForDB(t, 30*time.Second, "job run selesai dibatalkan", func() bool {
		return count(t, e.pool, `SELECT count(*) FROM river_job WHERE id = $1 AND state = 'cancelled'`, res.Job.ID) == 1
	})
	if gd.calls != 1 {
		t.Fatalf("collector gdelt dipanggil ulang untuk run selesai (%d)", gd.calls)
	}
	// Ulang setelah crash (run masih terbuka) → ingest idempoten, tanpa duplikat.
	if _, err := e.pool.Exec(ctx, `UPDATE collection_runs SET status = 'berjalan' WHERE id = $1`, gdRun); err != nil {
		t.Fatal(err)
	}
	res, err = rc.Insert(ctx, jobs.CollectArgs{RunID: gdRun}, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitForDB(t, 30*time.Second, "job ulang selesai", func() bool {
		return count(t, e.pool, `SELECT count(*) FROM river_job WHERE id = $1 AND state = 'completed'`, res.Job.ID) == 1
	})
	if gd.calls != 2 {
		t.Fatalf("collector gdelt dipanggil %d kali", gd.calls)
	}
	if n := count(t, e.pool, `SELECT count(*) FROM posts`); n != 33 {
		t.Fatalf("posts setelah ulang = %d", n)
	}
	if n := count(t, e.pool, `SELECT count(*) FROM run_items WHERE run_id = $1`, gdRun); n != 30 {
		t.Fatalf("run_items setelah ulang = %d", n)
	}
	if n := count(t, e.pool, `SELECT items_found FROM collection_runs WHERE id = $1`, gdRun); n != 30 {
		t.Fatalf("items_found setelah ulang = %d", n)
	}
	if n := count(t, e.pool, `SELECT count(*) FROM river_job WHERE kind = 'enrich_article'`); n != 30 {
		t.Fatalf("job enrich ganda setelah ulang: %d", n)
	}

	checkStats(t, e.pool, sid)
	checkExport(t, e.pool, sid)
}

func TestRisetTargets(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, WIB)
	for _, tc := range []struct {
		mode         string
		news, yt     int
		wantN, wantY int
	}{
		{"cepat", 200, 50, 200, 50},
		{"riset", 200, 50, MaxTarget, 1500},
		{"riset", MaxTarget, 1800, MaxTarget, 1800},
	} {
		req, err := normalize(jsonReq{Query: "banjir", Mode: tc.mode, Range: "7d",
			Targets: map[string]int{"news": tc.news, "youtube": tc.yt}}, now)
		if err != nil {
			t.Fatal(err)
		}
		if req.Targets["news"] != tc.wantN || req.Targets["youtube"] != tc.wantY {
			t.Errorf("%s %d/%d → %v", tc.mode, tc.news, tc.yt, req.Targets)
		}
	}
}

// TestPlanRunsRisetGNews: mode riset melewati gnews bila portal tersedia; mode cepat tetap memakainya.
func TestPlanRunsRisetGNews(t *testing.T) {
	collect.Override("portal", &fakeCollector{name: "portal", platform: collect.News})
	t.Cleanup(func() { collect.Override("portal", nil) })
	now := time.Now()
	has := func(mode string) (gnews, portal bool) {
		for _, rs := range planRuns(CreateReq{Query: "banjir", Channels: []string{"news"}, Mode: mode,
			Since: now.Add(-48 * time.Hour), Until: now}) {
			gnews = gnews || rs.collector == "gnews"
			portal = portal || rs.collector == "portal"
		}
		return
	}
	if g, p := has(ModeRiset); g || !p {
		t.Fatalf("riset: gnews=%v portal=%v", g, p)
	}
	if g, p := has(ModeCepat); !g || !p {
		t.Fatalf("cepat: gnews=%v portal=%v", g, p)
	}
}

// TestPlanRunsDeep (K-07/P-11, F/P-1): kedalaman Riset ditentukan mode (bukan target) dan hanya untuk
// query utama portal/ytdlp; run varian & GDELT per hari dangkal; mode Cepat target besar tetap dangkal.
func TestPlanRunsDeep(t *testing.T) {
	collect.Override("portal", &fakeCollector{name: "portal", platform: collect.News})
	t.Cleanup(func() { collect.Override("portal", nil) })
	now := time.Now()
	plan := func(mode string) []runSpec {
		return planRuns(CreateReq{Query: "banjir", Variants: []string{"banjir bandang", "rob"}, Mode: mode,
			Channels: []string{"news", "youtube"}, Since: now.Add(-48 * time.Hour), Until: now,
			Targets: map[string]int{"news": MaxTarget, "youtube": 1500}})
	}
	deep := map[string]int{}
	for _, rs := range plan(ModeRiset) {
		if rs.deep {
			deep[rs.collector]++
			if rs.variant != "" {
				t.Fatalf("run varian %q deep", rs.variant)
			}
		}
	}
	if deep["portal"] != 1 || deep["ytdlp"] != 1 || len(deep) != 2 {
		t.Fatalf("riset deep = %v, mau satu portal + satu ytdlp", deep)
	}
	for _, rs := range plan(ModeCepat) {
		if rs.deep {
			t.Fatalf("cepat target besar: run %s deep", rs.collector)
		}
	}
}

// TestCreateSessionRisetQueue (F/P-2, K-07): CreateSession mode Riset meneruskan Deep ke job dan
// menaruh run deep di antrean collect_riset; run lain (varian, gdelt) di collect.
func TestCreateSessionRisetQueue(t *testing.T) {
	e := setupDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	collect.Override("portal", &fakeCollector{name: "portal", platform: collect.News})
	t.Cleanup(func() { collect.Override("portal", nil) })
	rc, err := jobs.NewClientWith(&jobs.Deps{DB: e.pool, Keys: testKeys(t)}, map[string]int{jobs.QueueCollect: 1})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	sid, err := CreateSession(ctx, e.pool, rc, 0, CreateReq{Query: "banjir", Variants: []string{"rob"}, Mode: ModeRiset,
		Channels: []string{"news", "youtube"}, Since: now.Add(-24 * time.Hour), Until: now})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := e.pool.Query(ctx, `SELECT cr.collector, COALESCE(cr.variant,''), j.queue, COALESCE((j.args->>'deep')::bool, false)
		FROM river_job j JOIN collection_runs cr ON cr.id = (j.args->>'run_id')::bigint
		WHERE cr.search_session_id = $1::uuid`, sid)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	deepQ := 0
	for rows.Next() {
		var col, variant, queue string
		var deep bool
		if err := rows.Scan(&col, &variant, &queue, &deep); err != nil {
			t.Fatal(err)
		}
		wantDeep := variant == "" && (col == "portal" || col == "ytdlp")
		if deep != wantDeep || (queue == jobs.QueueCollectRiset) != wantDeep {
			t.Errorf("%s varian=%q: deep=%v antrean=%s", col, variant, deep, queue)
		}
		if deep {
			deepQ++
		}
	}
	if deepQ != 2 {
		t.Fatalf("run deep = %d, mau 2 (portal + ytdlp query utama)", deepQ)
	}
}

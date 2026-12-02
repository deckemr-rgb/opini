package search

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/ingest"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/server"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// ---- unit: hub tanpa DB ----

func TestHubDispatchRoutesBySession(t *testing.T) {
	h := NewHub(nil, quietLog())
	a := h.Subscribe("A")
	b := h.Subscribe("B")
	h.Dispatch(ChanSearchEvents, `{"sid":"A","ch":"news","pks":[1,2,3]}`)
	select {
	case <-a.C:
	default:
		t.Fatal("pelanggan A tidak diberi sinyal")
	}
	if p := a.Take(); len(p.New) != 3 || !p.Progress {
		t.Fatalf("A pending = %+v", p)
	}
	select {
	case <-b.C:
		t.Fatal("pelanggan B tidak boleh menerima event sesi A")
	default:
	}
	h.Dispatch(ChanSearchEvents, `{"sid":"B","type":"done"}`)
	if p := b.Take(); !p.Done {
		t.Fatalf("B done tidak diteruskan: %+v", p)
	}
	h.Dispatch(ChanPostUpdates, `{"pks":[9]}`)
	if pa, pb := a.Take(), b.Take(); len(pa.Updated) != 1 || len(pb.Updated) != 1 {
		t.Fatalf("post_updates harus ke semua pelanggan: %+v %+v", pa, pb)
	}
	h.Dispatch(ChanSearchEvents, `bukan json`) // tidak panic
	h.Unsubscribe(a)
	h.Unsubscribe(b)
}

func TestSubCoalesceNeverBlocks(t *testing.T) {
	s := newSub("X")
	done := make(chan struct{})
	go func() {
		for i := 0; i < 5000; i++ {
			s.add([]int64{int64(i)}, nil, true, false, false)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("hub terblokir oleh pelanggan lambat")
	}
	p := s.Take()
	if len(p.New) > maxPendingPKs || !p.Reconcile {
		t.Fatalf("coalesce: %d pk, reconcile=%v", len(p.New), p.Reconcile)
	}
}

func TestWriteEventMultiline(t *testing.T) {
	rec := httptest.NewRecorder()
	c := &sseConn{w: rec, rc: http.NewResponseController(rec)}
	if err := c.writeEvent("items-news", []byte("<a>\n<b>\r\n<c>")); err != nil {
		t.Fatal(err)
	}
	want := "event: items-news\ndata: <a>\ndata: <b>\ndata: <c>\n\n"
	if rec.Body.String() != want {
		t.Fatalf("format SSE:\n%q\nwant\n%q", rec.Body.String(), want)
	}
}

// ---- integrasi (Docker/testpg) ----

type env struct {
	pool  *pgxpool.Pool
	srv   *server.Server
	ts    *httptest.Server
	keys  *pseudo.Keys
	sid   string
	runs  map[string]int64
	admin string // token cookie
	coder string
}

func setup(t *testing.T) *env {
	t.Helper()
	url := testpg.Start(t)
	ctx := context.Background()
	pool, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	srv := server.New(&config.Config{}, pool, quietLog())
	h := srv.Handler()
	l := LiveOf(srv)
	if l == nil || l.Hub == nil {
		t.Fatal("Live tidak terpasang")
	}
	t.Cleanup(l.Hub.Close)
	kb := make([]byte, 32)
	_, _ = rand.Read(kb)
	keys, err := pseudo.NewKeys(base64.StdEncoding.EncodeToString(kb))
	if err != nil {
		t.Fatal(err)
	}
	l.Keys = keys
	select {
	case <-l.Hub.Listening():
	case <-time.After(10 * time.Second):
		t.Fatal("hub tidak mulai LISTEN")
	}
	e := &env{pool: pool, srv: srv, keys: keys, runs: map[string]int64{}}
	e.ts = httptest.NewServer(h)
	t.Cleanup(e.ts.Close)

	for _, u := range []struct{ name, role string }{{"admin1", "admin"}, {"coder1", "coder"}} {
		if _, err := srv.Auth.CreateUser(ctx, u.name, u.name, u.role, "katasandi-panjang-123"); err != nil {
			t.Fatal(err)
		}
		res, err := srv.Auth.Login(ctx, u.name, "katasandi-panjang-123", "127.0.0.1", "test")
		if err != nil {
			t.Fatal(err)
		}
		if u.role == "admin" {
			e.admin = res.Token
		} else {
			e.coder = res.Token
		}
	}
	e.sid = "6f1c2c0e-1111-4a2b-9c3d-0123456789ab"
	if _, err := pool.Exec(ctx, `INSERT INTO search_sessions (id, query, channels, mode) VALUES ($1, 'banjir', '{news,youtube,x}', 'cepat')`, e.sid); err != nil {
		t.Fatal(err)
	}
	for _, ch := range []string{"news", "youtube", "x"} {
		var id int64
		col := map[string]string{"news": "gdelt", "youtube": "ytdlp", "x": "x"}[ch]
		if err := pool.QueryRow(ctx, `INSERT INTO collection_runs (search_session_id, query_text, platform, collector, status)
			VALUES ($1, 'banjir', $2, $3, 'berjalan') RETURNING id`, e.sid, ch, col).Scan(&id); err != nil {
			t.Fatal(err)
		}
		e.runs[ch] = id
	}
	return e
}

func (e *env) upsert(t *testing.T, it collect.RawItem) int64 {
	t.Helper()
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if it.CreatedAt.IsZero() {
		it.CreatedAt = time.Now().Add(-time.Hour)
	}
	res, err := ingest.Upsert(ctx, tx, e.keys, "session:"+e.sid, it, e.runs[it.Platform], 1, "", []string{"banjir"})
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return res.PostPK
}

func (e *env) get(t *testing.T, token, path string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", e.ts.URL+path, nil)
	req.AddCookie(&http.Cookie{Name: "opini_sesi", Value: token})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

type ev struct{ name, data string }

// openSSE membuka stream dan mengalirkan event (komentar diabaikan).
func (e *env) openSSE(t *testing.T, token string) (<-chan ev, func()) {
	t.Helper()
	return e.openSSEAt(t, e.ts.URL, token)
}

// openSSEAt seperti openSSE tetapi ke server base tertentu.
func (e *env) openSSEAt(t *testing.T, base, token string) (<-chan ev, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "GET", base+"/api/search/"+e.sid+"/stream", nil)
	req.AddCookie(&http.Cookie{Name: "opini_sesi", Value: token})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		cancel()
		t.Fatalf("stream: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if resp.Header.Get("Content-Encoding") != "" || resp.Header.Get("X-Accel-Buffering") != "no" || resp.Header.Get("Cache-Control") != "no-cache" {
		cancel()
		t.Fatalf("header SSE salah: %v", resp.Header)
	}
	out := make(chan ev, 256)
	go func() {
		defer close(out)
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 8<<20)
		var cur ev
		var data []string
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				if cur.name != "" {
					cur.data = strings.Join(data, "\n")
					out <- cur
				}
				cur, data = ev{}, nil
			case strings.HasPrefix(line, ":"):
			case strings.HasPrefix(line, "event: "):
				cur.name = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				data = append(data, strings.TrimPrefix(line, "data: "))
			}
		}
	}()
	return out, cancel
}

func next(t *testing.T, ch <-chan ev, d time.Duration) (ev, bool) {
	t.Helper()
	select {
	case x, ok := <-ch:
		return x, ok
	case <-time.After(d):
		return ev{}, false
	}
}

// waitFor membaca event sampai nama cocok; event lain dikumpulkan.
func waitFor(t *testing.T, ch <-chan ev, name string, d time.Duration) (ev, []ev) {
	t.Helper()
	deadline := time.Now().Add(d)
	var seen []ev
	for time.Now().Before(deadline) {
		x, ok := next(t, ch, time.Until(deadline))
		if !ok {
			break
		}
		if x.name == name {
			return x, seen
		}
		seen = append(seen, x)
	}
	t.Fatalf("event %q tidak diterima dalam %s; terlihat: %v", name, d, names(seen))
	return ev{}, nil
}

func names(es []ev) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.name)
	}
	return out
}

func TestLiveIntegration(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	xss := `<img src=x onerror=alert(1)>`
	newsPK := e.upsert(t, collect.RawItem{Platform: "news", NativeID: "n1", URL: "https://kompas.com/banjir-1",
		Title: "Banjir Jakarta " + xss, Text: "banjir melanda", Outlet: "kompas.com", Collector: "gdelt",
		ImageURL: "https://kompas.com/img.jpg"})
	ytPK := e.upsert(t, collect.RawItem{Platform: "youtube", NativeID: "abcdefghijk", URL: "https://www.youtube.com/watch?v=abcdefghijk",
		Title: "Video banjir", Text: "banjir", Collector: "ytdlp", DurationS: 125,
		Author: collect.Author{Handle: "KanalRahasia", Name: "Nama Asli Kanal"}, Metrics: map[string]int64{"view": 12000, "like": 300}})
	xPK := e.upsert(t, collect.RawItem{Platform: "x", NativeID: "777", URL: "https://x.com/HandleRahasia/status/777",
		Text: "banjir lagi di kampung", Collector: "x", Author: collect.Author{Handle: "HandleRahasia", Name: "Nama Asli Orang"}})
	if _, err := e.pool.Exec(ctx, `UPDATE posts SET source_url = 'https://contoh.test/sumber-rahasia', url_public = 'https://contoh.test/publik' WHERE post_pk = $1`, xPK); err != nil {
		t.Fatal(err)
	}

	t.Run("halaman admin vs coder + XSS", func(t *testing.T) {
		code, admin := e.get(t, e.admin, "/pencarian/"+e.sid)
		if code != 200 {
			t.Fatalf("admin halaman: %d %s", code, admin[:min(300, len(admin))])
		}
		for _, want := range []string{`sse-connect="/api/search/` + e.sid + `/stream"`, `id="track-news"`, `sse-swap="items-news"`,
			`id="stats-sink"`, `card-` + fmt.Sprint(newsPK), `card-` + fmt.Sprint(ytPK), "Nama Asli Orang", "sumber-rahasia",
			`id="live-announcer"`, `aria-live="polite"`, "Simpan sebagai Survei", "export.csv"} {
			if !strings.Contains(admin, want) {
				t.Errorf("halaman admin tidak memuat %q", want)
			}
		}
		if strings.Contains(admin, xss) || !strings.Contains(admin, "&lt;img src=x onerror=alert(1)&gt;") {
			t.Error("judul XSS tidak ter-escape di halaman")
		}
		code, coder := e.get(t, e.coder, "/pencarian/"+e.sid)
		if code != 200 {
			t.Fatalf("coder halaman: %d", code)
		}
		for _, bad := range []string{"Nama Asli", "HandleRahasia", "KanalRahasia", "sumber-rahasia"} {
			if strings.Contains(coder, bad) {
				t.Errorf("coder melihat data identitas %q", bad)
			}
		}
		if !strings.Contains(coder, "contoh.test/publik") || !strings.Contains(coder, "Akun #") {
			t.Error("coder seharusnya melihat url_public dan pseudonim")
		}
		_, list := e.get(t, e.coder, "/api/search/"+e.sid+"/list")
		if strings.Contains(list, "sumber-rahasia") || strings.Contains(list, "Nama Asli") || strings.Contains(list, xss) {
			t.Error("daftar padat coder membocorkan identitas / XSS")
		}
		// judul tautan & video diambil lewat JOIN (bukan subquery berkorelasi)
		if code, body := e.get(t, e.admin, "/api/search/"+e.sid+"/links"); code != 200 ||
			!strings.Contains(body, "Banjir Jakarta") || !strings.Contains(body, "Video banjir") || strings.Contains(body, xss) {
			t.Errorf("links: %d %s", code, body[:min(400, len(body))])
		}
		if code, _ := e.get(t, e.admin, "/api/search/"+e.sid+"/timeline"); code != 200 {
			t.Errorf("timeline: %d", code)
		}
		if code, body := e.get(t, e.admin, "/api/posts?q=banjir&sid="+e.sid+"&format=json"); code != 200 || !strings.Contains(body, `"items"`) {
			t.Errorf("api posts: %d %s", code, body)
		}
		// tanpa sesi: sessionPKs dengan $2 = '' tidak boleh gagal cast uuid
		if code, body := e.get(t, e.admin, "/api/posts?q=banjir&format=json"); code != 200 || !strings.Contains(body, `"items"`) {
			t.Errorf("api posts tanpa sid: %d %s", code, body)
		}
		if code, _ := e.get(t, e.admin, "/api/search/00000000-0000-4000-8000-000000000000/stream"); code != 404 {
			t.Errorf("sesi tak dikenal harus 404, dapat %d", code)
		}
	})

	t.Run("SSE snapshot→stats→progress→inkremen tanpa duplikat", func(t *testing.T) {
		evs, stop := e.openSSE(t, e.coder)
		defer stop()
		var order []string
		var snapNews string
		for len(order) < 5 {
			x, ok := next(t, evs, 10*time.Second)
			if !ok {
				t.Fatalf("stream berakhir; urutan %v", order)
			}
			order = append(order, x.name)
			if x.name == "snapshot-news" {
				snapNews = x.data
			}
		}
		// stats dihitung di goroutine hub (F/P-10): boleh sebelum (cache) atau sesudah progress.
		want := []string{"snapshot-news", "snapshot-youtube", "snapshot-x", "progress", "stats"}
		got := strings.Join(order, ",")
		alt := "snapshot-news,snapshot-youtube,snapshot-x,stats,progress"
		if got != strings.Join(want, ",") && got != alt {
			t.Fatalf("urutan awal %v, ingin %v (atau stats sebelum progress)", order, want)
		}
		if !strings.Contains(snapNews, fmt.Sprintf(`id="card-%d"`, newsPK)) || strings.Contains(snapNews, xss) {
			t.Fatal("snapshot berita salah / tidak ter-escape")
		}

		// item baru + NOTIFY dua kali (dan polling) → tepat satu items-news berisi kartu itu
		pk := e.upsert(t, collect.RawItem{Platform: "news", NativeID: "n2", URL: "https://detik.com/banjir-2",
			Title: "Banjir susulan", Text: "banjir", Outlet: "detik.com", Collector: "gdelt"})
		payload := fmt.Sprintf(`{"sid":"%s","ch":"news","pks":[%d]}`, e.sid, pk)
		for i := 0; i < 2; i++ {
			if _, err := e.pool.Exec(ctx, `SELECT pg_notify('search_events', $1)`, payload); err != nil {
				t.Fatal(err)
			}
		}
		x, _ := waitFor(t, evs, "items-news", 8*time.Second)
		if strings.Count(x.data, fmt.Sprintf(`id="card-%d"`, pk)) != 1 {
			t.Fatalf("items-news tidak memuat kartu baru tepat sekali: %s", x.data)
		}
		// selama 4,5 detik (melewati 2 siklus polling) tidak boleh ada duplikat kartu itu
		deadline := time.Now().Add(4500 * time.Millisecond)
		for time.Now().Before(deadline) {
			y, ok := next(t, evs, time.Until(deadline))
			if !ok {
				break
			}
			if strings.HasPrefix(y.name, "items-") && strings.Contains(y.data, fmt.Sprintf(`id="card-%d"`, pk)) {
				t.Fatal("kartu terkirim dua kali")
			}
		}

		// post_updates untuk post terkirim → card-update oob
		if _, err := e.pool.Exec(ctx, `SELECT pg_notify('post_updates', $1)`, fmt.Sprintf(`{"pks":[%d]}`, pk)); err != nil {
			t.Fatal(err)
		}
		u, _ := waitFor(t, evs, "card-update", 5*time.Second)
		if !strings.Contains(u.data, `hx-swap-oob="outerHTML"`) || !strings.Contains(u.data, fmt.Sprintf(`id="card-%d"`, pk)) {
			t.Fatalf("card-update salah: %s", u.data)
		}

		// sesi selesai → done
		if _, err := e.pool.Exec(ctx, `UPDATE collection_runs SET status='selesai' WHERE search_session_id=$1`, e.sid); err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(ctx, `UPDATE search_sessions SET status='selesai', finished_at=now() WHERE id=$1`, e.sid); err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(ctx, `SELECT pg_notify('search_events', $1)`, fmt.Sprintf(`{"sid":"%s","type":"done"}`, e.sid)); err != nil {
			t.Fatal(err)
		}
		waitFor(t, evs, "done", 5*time.Second)
		stop()

		// reconnect → snapshot lagi (memuat item baru)
		evs2, stop2 := e.openSSE(t, e.coder)
		defer stop2()
		s2, _ := waitFor(t, evs2, "snapshot-news", 10*time.Second)
		if !strings.Contains(s2.data, fmt.Sprintf(`id="card-%d"`, pk)) {
			t.Fatal("snapshot setelah reconnect tidak memuat item baru")
		}
		if strings.Contains(s2.data, "sumber-rahasia") {
			t.Fatal("snapshot coder membocorkan source_url")
		}
		waitFor(t, evs2, "stats", 5*time.Second)
	})

	t.Run("polling keyset melewati 500 baris + progress hanya bila berubah (R18/R24)", func(t *testing.T) {
		e2 := e.newSession(t, "6f1c2c0e-2222-4a2b-9c3d-0123456789ab", "news")
		h := NewHub(e.pool, quietLog()) // tanpa Start: pollSession dipanggil langsung (tanpa balapan)
		sub := h.Subscribe(e2.sid)
		since := time.Now().Add(-5 * time.Second)
		bulk := e2.bulkNews(t, "bulk", 1200) // satu transaksi → first_seen_at sama untuk 1200 baris
		got := map[int64]bool{}
		if err := h.pollSession(ctx, e2.sid, false); err != nil {
			t.Fatal(err)
		}
		p := sub.Take()
		for _, pk := range p.New {
			got[pk] = true
		}
		if len(got) != len(bulk) || !p.Progress {
			t.Fatalf("polling pertama: %d pk unik dari %d, progress=%v", len(got), len(bulk), p.Progress)
		}
		drain(sub)
		if err := h.pollSession(ctx, e2.sid, false); err != nil {
			t.Fatal(err)
		}
		select {
		case <-sub.C:
			t.Fatalf("polling tanpa perubahan tetap memberi sinyal: %+v", sub.Take())
		default:
		}
		more := e2.bulkNews(t, "lagi", 3)
		if err := h.pollSession(ctx, e2.sid, false); err != nil {
			t.Fatal(err)
		}
		p = sub.Take()
		if len(p.New) != 3 || !p.Progress {
			t.Fatalf("item setelah 1200 baris tidak tertangkap polling: %+v (ingin %v)", p.New, more)
		}

		// rekonsiliasi per koneksi juga tidak berhenti di 500
		c := &sseConn{sent: map[int64]struct{}{}, rec: runItemKey{At: since, PK: -1}}
		pks, err := LiveOf(e.srv).reconcilePKs(ctx, c, e2.sid)
		if err != nil {
			t.Fatal(err)
		}
		if len(pks) != len(bulk)+3 {
			t.Fatalf("rekonsiliasi: %d pk, ingin %d", len(pks), len(bulk)+3)
		}
		for _, pk := range pks {
			c.sent[pk] = struct{}{}
		}
		if pks, _ := LiveOf(e.srv).reconcilePKs(ctx, c, e2.sid); len(pks) != 0 {
			t.Fatalf("rekonsiliasi kedua mengulang %d pk", len(pks))
		}
	})

	t.Run("SSE: track penuh → penanda hitung; kartu baru terbaru dulu (R23/R6)", func(t *testing.T) {
		e3 := e.newSession(t, "6f1c2c0e-3333-4a2b-9c3d-0123456789ab", "news", "youtube")
		e3.bulkNews(t, "penuh", MaxTrack+6)
		evs, stop := e3.openSSE(t, e.admin)
		defer stop()
		waitFor(t, evs, "progress", 10*time.Second)

		// satu transaksi (polling atau NOTIFY mengantar semuanya sekaligus); first_seen_at naik per baris
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var all, yt []int64
		for i, pl := range []string{"news", "news", "youtube", "youtube", "youtube"} {
			var pk int64
			nid := fmt.Sprintf("mix%08d", i)
			if err := tx.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, title, text, collector, created_at)
				VALUES ($1, $2, 'https://contoh.test/mix/' || $2, 'https://contoh.test/mix/' || $2, 'Banjir campur ' || $2, 'banjir', 'x', now())
				RETURNING post_pk`, pl, nid).Scan(&pk); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO run_items (run_id, post_pk, first_seen_at) VALUES ($1, $2, now() - ($3::int * interval '1 ms'))`,
				e3.runs[pl], pk, 10-i); err != nil {
				t.Fatal(err)
			}
			all = append(all, pk)
			if pl == "youtube" {
				yt = append(yt, pk)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		js := strings.Trim(strings.ReplaceAll(fmt.Sprint(all), " ", ","), "[]")
		if _, err := e.pool.Exec(ctx, `SELECT pg_notify('search_events', $1)`, fmt.Sprintf(`{"sid":"%s","pks":[%s]}`, e3.sid, js)); err != nil {
			t.Fatal(err)
		}
		var news, ytData string
		deadline := time.Now().Add(8 * time.Second)
		for (news == "" || ytData == "") && time.Now().Before(deadline) {
			x, ok := next(t, evs, time.Until(deadline))
			if !ok {
				break
			}
			switch x.name {
			case "items-news":
				news = x.data
			case "items-youtube":
				ytData = x.data
			}
		}
		if news == "" || ytData == "" {
			t.Fatalf("items-news=%q items-youtube=%q", news, ytData)
		}
		if strings.Contains(news, "<article") || strings.Count(news, `<template id="card-`) != 2 {
			t.Fatalf("track berita penuh: seharusnya 2 penanda tanpa kartu, dapat %s", news)
		}
		if strings.Count(ytData, "<article") != 3 {
			t.Fatalf("items-youtube harus 3 kartu: %s", ytData)
		}
		i2 := strings.Index(ytData, fmt.Sprintf(`id="card-%d"`, yt[2]))
		i0 := strings.Index(ytData, fmt.Sprintf(`id="card-%d"`, yt[0]))
		if i2 < 0 || i0 < 0 || i2 > i0 {
			t.Fatalf("kartu terbaru harus di depan (card-%d sebelum card-%d)", yt[2], yt[0])
		}
	})

	t.Run("promosi memerlukan CSRF dan ekspor admin", func(t *testing.T) {
		req, _ := http.NewRequest("POST", e.ts.URL+"/api/search/"+e.sid+"/promote", nil)
		req.AddCookie(&http.Cookie{Name: "opini_sesi", Value: e.admin})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden { // tanpa CSRF → 403 (route terlindung)
			t.Fatalf("promote tanpa CSRF: %d", resp.StatusCode)
		}
		code, body := e.get(t, e.admin, "/api/search/"+e.sid+"/export.csv")
		if code != 200 || !strings.Contains(body, "url_public") {
			t.Fatalf("ekspor: %d %s", code, body)
		}
	})

	// HARUS terakhir: Shutdown menutup hub milik server ini.
	t.Run("Shutdown membatalkan SSE segera & menutup hub (R28)", func(t *testing.T) {
		hs := &http.Server{Handler: e.srv.Handler(), ReadHeaderTimeout: 5 * time.Second}
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go func() { _ = hs.Serve(ln) }()
		evs, stop := e.openSSEAt(t, "http://"+ln.Addr().String(), e.admin)
		defer stop()
		waitFor(t, evs, "progress", 10*time.Second)
		sctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		t0 := time.Now()
		if err := hs.Shutdown(sctx); err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
		if d := time.Since(t0); d > 3*time.Second {
			t.Fatalf("Shutdown menunggu SSE %s", d)
		}
		// hub sudah berhenti: NOTIFY tidak lagi diteruskan
		h := LiveOf(e.srv).Hub
		sub := h.Subscribe(e.sid)
		defer h.Unsubscribe(sub)
		if _, err := e.pool.Exec(ctx, `SELECT pg_notify('search_events', $1)`, fmt.Sprintf(`{"sid":"%s","pks":[1]}`, e.sid)); err != nil {
			t.Fatal(err)
		}
		select {
		case <-sub.C:
			t.Fatal("hub masih meneruskan NOTIFY setelah Shutdown")
		case <-time.After(time.Second):
		}
	})
}

// newSession sesi baru (berjalan) di DB yang sama dengan run per kanal; env salinan memakai sid itu.
func (e *env) newSession(t *testing.T, sid string, channels ...string) *env {
	t.Helper()
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx, `INSERT INTO search_sessions (id, query, channels, mode) VALUES ($1, 'banjir', $2, 'cepat')`, sid, channels); err != nil {
		t.Fatal(err)
	}
	c := *e
	c.sid = sid
	c.runs = map[string]int64{}
	for _, ch := range channels {
		col := map[string]string{"news": "gdelt", "youtube": "ytdlp"}[ch]
		var id int64
		if err := e.pool.QueryRow(ctx, `INSERT INTO collection_runs (search_session_id, query_text, platform, collector, status)
			VALUES ($1, 'banjir', $2, $3, 'berjalan') RETURNING id`, sid, ch, col).Scan(&id); err != nil {
			t.Fatal(err)
		}
		c.runs[ch] = id
	}
	return &c
}

// bulkNews menyisipkan n post berita + run_items dalam SATU transaksi (first_seen_at sama).
func (e *env) bulkNews(t *testing.T, prefix string, n int) []int64 {
	t.Helper()
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
INSERT INTO posts (platform, native_id, source_url, url_public, title, text, collector, created_at)
SELECT 'news', $1 || '-' || $2::text || '-' || g, 'https://contoh.test/' || $1 || '/' || g, 'https://contoh.test/' || $1 || '/' || g,
       'Banjir ' || $1 || ' ' || g, 'banjir', 'gdelt', now() - interval '1 hour'
FROM generate_series(1, $3::int) g RETURNING post_pk`, prefix, e.sid[:8], n)
	if err != nil {
		t.Fatal(err)
	}
	var pks []int64
	for rows.Next() {
		var pk int64
		if err := rows.Scan(&pk); err != nil {
			t.Fatal(err)
		}
		pks = append(pks, pk)
	}
	rows.Close()
	if _, err := tx.Exec(ctx, `INSERT INTO run_items (run_id, post_pk) SELECT $1, unnest($2::bigint[])`, e.runs["news"], pks); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return pks
}

func drain(s *Sub) {
	select {
	case <-s.C:
	default:
	}
}

func TestSubUpdateOverflowRefreshes(t *testing.T) {
	s := newSub("A")
	upd := make([]int64, maxPendingPKs+5)
	for i := range upd {
		upd[i] = int64(i + 1)
	}
	s.add(nil, upd, false, false, false)
	p := s.Take()
	if !p.RefreshAll || !p.Reconcile || len(p.Updated) != maxPendingPKs {
		t.Fatalf("luapan pembaruan: refresh=%v reconcile=%v n=%d", p.RefreshAll, p.Reconcile, len(p.Updated))
	}
	if p := s.Take(); p.RefreshAll || p.Reconcile {
		t.Fatal("flag tidak direset setelah Take")
	}
}

func TestHubStatsJSONForceAndStale(t *testing.T) {
	h := NewHub(nil, quietLog())
	n := 0
	compute := func(context.Context, string) ([]byte, error) { n++; return []byte(fmt.Sprint(n)), nil }
	ctx := context.Background()
	if b, stale, _ := h.StatsJSON(ctx, "s", false, compute); string(b) != "1" || stale {
		t.Fatalf("hitung pertama: %s stale=%v", b, stale)
	}
	h.MarkStatsDirty("s")
	if b, stale, _ := h.StatsJSON(ctx, "s", false, compute); string(b) != "1" || !stale {
		t.Fatalf("throttle harus mengembalikan cache kotor (stale): %s %v", b, stale)
	}
	if b, stale, _ := h.StatsJSON(ctx, "s", true, compute); string(b) != "2" || stale {
		t.Fatalf("force harus menghitung ulang: %s %v", b, stale)
	}
	if b, _, _ := h.StatsJSON(ctx, "s", true, compute); string(b) != "2" {
		t.Fatalf("force pada cache bersih tidak perlu menghitung ulang: %s", b)
	}
}

func TestShutdownSignalWithoutServer(t *testing.T) {
	h := NewHub(nil, quietLog())
	r := httptest.NewRequest("GET", "/", nil)
	if h.ShutdownSignal(r) != nil {
		t.Fatal("tanpa http.Server harus nil")
	}
	h.Close() // tanpa Start: tidak macet
}

func TestHubListenIntegration(t *testing.T) {
	url := testpg.Start(t)
	ctx := context.Background()
	pool, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	h := NewHub(pool, quietLog())
	h.Start(ctx)
	defer h.Close()
	select {
	case <-h.Listening():
	case <-time.After(10 * time.Second):
		t.Fatal("LISTEN tidak aktif")
	}
	a := h.Subscribe("aaaaaaaa-0000-4000-8000-000000000001")
	b := h.Subscribe("bbbbbbbb-0000-4000-8000-000000000002")
	if _, err := pool.Exec(ctx, `SELECT pg_notify('search_events', '{"sid":"aaaaaaaa-0000-4000-8000-000000000001","ch":"news","pks":[5,6]}')`); err != nil {
		t.Fatal(err)
	}
	select {
	case <-a.C:
	case <-time.After(5 * time.Second):
		t.Fatal("NOTIFY tidak diteruskan ke pelanggan sesi")
	}
	if p := a.Take(); len(p.New) != 2 {
		t.Fatalf("pk diterima: %+v", p)
	}
	// B hanya boleh menerima sinyal polling (tanpa pk baru)
	select {
	case <-b.C:
		if p := b.Take(); len(p.New) != 0 {
			t.Fatalf("sesi lain menerima pk: %+v", p)
		}
	case <-time.After(300 * time.Millisecond):
	}
}

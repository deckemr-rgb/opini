package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/opini-riset/opini/internal/nlp"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

func TestSentimentArgsInsert(t *testing.T) {
	a := SentimentArgs{PostPKs: []int64{1, 2}, SessionID: "sid"}
	if a.Kind() != "sentiment" {
		t.Fatal(a.Kind())
	}
	o := a.InsertOpts()
	if o.Queue != QueueGPU || o.Priority != 1 {
		t.Fatalf("insert opts %+v", o)
	}
	b, _ := json.Marshal(a)
	if string(b) != `{"post_pks":[1,2],"session_id":"sid"}` {
		t.Fatalf("json args %s", b)
	}
	pks := make([]int64, 600)
	for i := range pks {
		pks[i] = int64(i + 1)
	}
	ps := SentimentJobs("s1", pks, 0)
	if len(ps) != 3 {
		t.Fatalf("jumlah job %d", len(ps))
	}
	sizes := []int{256, 256, 88}
	var all []int64
	for i, p := range ps {
		sa := p.Args.(SentimentArgs)
		if len(sa.PostPKs) != sizes[i] || sa.SessionID != "s1" || p.InsertOpts.Queue != QueueGPU || p.InsertOpts.Priority != 1 {
			t.Fatalf("job %d: %d pk, opts %+v", i, len(sa.PostPKs), p.InsertOpts)
		}
		all = append(all, sa.PostPKs...)
	}
	for i := range all {
		if all[i] != int64(i+1) {
			t.Fatal("urutan/isi pk berubah")
		}
	}
	if p := SentimentJobs("", pks[:1], 3); p[0].InsertOpts.Priority != 3 {
		t.Fatal("priority survei")
	}
}

func TestMapSentimentLabel(t *testing.T) {
	cases := map[string]string{"positive": "pos", "NEUTRAL": "neu", " negative ": "neg", "pos": "pos", "neu": "neu", "neg": "neg"}
	for in, want := range cases {
		if got, ok := MapSentimentLabel(in); !ok || got != want {
			t.Fatalf("%q → %q %v", in, got, ok)
		}
	}
	if _, ok := MapSentimentLabel("LABEL_7"); ok {
		t.Fatal("label asing mestinya ditolak")
	}
}

func TestSentimentText(t *testing.T) {
	if got := sentimentText("Banjir Jakarta", "Warga mengungsi"); got != "Banjir Jakarta. Warga mengungsi" {
		t.Fatal(got)
	}
	if got := sentimentText("Banjir Jakarta", "Banjir Jakarta merendam"); got != "Banjir Jakarta merendam" {
		t.Fatal(got)
	}
	if got := sentimentText(" ", " teks "); got != "teks" {
		t.Fatal(got)
	}
	if got := sentimentText("judul", ""); got != "judul" {
		t.Fatal(got)
	}
}

type captureExec struct{ calls [][]any }

func (c *captureExec) Exec(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
	c.calls = append(c.calls, args)
	return pgconn.CommandTag{}, nil
}

func TestNotifyPostUpdatesPayload(t *testing.T) {
	ce := &captureExec{}
	pks := make([]int64, 650)
	for i := range pks {
		pks[i] = 9_000_000_000 + int64(i)
	}
	if err := NotifyPostUpdates(context.Background(), ce, pks); err != nil {
		t.Fatal(err)
	}
	if len(ce.calls) != 3 {
		t.Fatalf("jumlah notify %d", len(ce.calls))
	}
	n := 0
	for _, c := range ce.calls {
		if c[0] != ChanPostUpdates {
			t.Fatalf("kanal %v", c[0])
		}
		var p struct {
			PKs []int64 `json:"pks"`
		}
		if err := json.Unmarshal([]byte(c[1].(string)), &p); err != nil || len(p.PKs) == 0 {
			t.Fatalf("payload %v %v", c[1], err)
		}
		n += len(p.PKs)
	}
	if n != 650 {
		t.Fatalf("pk ternotifikasi %d", n)
	}
}

// fakeClassifier: kata "bagus" → positive, "buruk" → negative, lainnya neutral.
type fakeClassifier struct {
	calls  int
	closed bool
	seen   []string
}

func (f *fakeClassifier) ClassifyBatch(texts []string) ([]nlp.Label, error) {
	f.calls++
	f.seen = append(f.seen, texts...)
	out := make([]nlp.Label, len(texts))
	for i, s := range texts {
		switch {
		case strings.Contains(s, "bagus"):
			out[i] = nlp.Label{Label: "positive", Score: 0.9}
		case strings.Contains(s, "buruk"):
			out[i] = nlp.Label{Label: "negative", Score: 0.8}
		default:
			out[i] = nlp.Label{Label: "neutral", Score: 0.7}
		}
	}
	return out, nil
}

func (f *fakeClassifier) Close() error { f.closed = true; return nil }

func TestSentimentProcessorDB(t *testing.T) {
	u := testpg.Start(t)
	ctx := context.Background()
	pool, err := store.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := MigrateRiver(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	ins := func(id, title, text string) int64 {
		var pk int64
		if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, title, text, text_norm, collector)
			VALUES ('news', $1, $1, $1, NULLIF($2,''), $3, lower($3), 'gdelt') RETURNING post_pk`, "https://x.test/"+id, title, text).Scan(&pk); err != nil {
			t.Fatal(err)
		}
		return pk
	}
	pPos := ins("a", "Banjir Jakarta", "penanganan bagus")
	pNeg := ins("b", "", "pelayanan buruk sekali")
	pNeu := ins("c", "Banjir", "air setinggi lutut")
	pKosong := ins("d", "", "")

	// LISTEN post_updates di koneksi terpisah
	lc, err := pgx.Connect(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer lc.Close(ctx)
	if _, err := lc.Exec(ctx, "LISTEN "+ChanPostUpdates); err != nil {
		t.Fatal(err)
	}

	fc := &fakeClassifier{}
	created := 0
	free := 4000
	beforeCalled := 0
	p := &SentimentProcessor{
		DB:            pool,
		Log:           slog.New(slog.DiscardHandler),
		NewClassifier: func(context.Context) (nlp.Classifier, error) { created++; return fc, nil },
		BeforeSession: func(context.Context) { beforeCalled++ },
		FreeVRAM:      func(context.Context) (int, error) { return free, nil },
		NeedSessionMB: 1500, NeedBatchMB: 300,
	}

	// VRAM kurang sebelum sesi → ErrVRAMKurang, sesi tidak dibuat
	free = 1900
	args := SentimentArgs{PostPKs: []int64{pPos, pNeg, pNeu, pKosong, 999999}, SessionID: "s"}
	if _, err := p.Process(ctx, args); !errors.Is(err, ErrVRAMKurang) {
		t.Fatalf("ingin ErrVRAMKurang, dapat %v", err)
	}
	// Ollama di-unload DULU (PROMPT §2.3: sebelum job ONNX), baru VRAM dicek; tetap kurang → sesi tidak dibuat
	if created != 0 || beforeCalled != 1 {
		t.Fatalf("sesi tidak boleh dibuat saat VRAM kurang (sesi %d×, unload %d×)", created, beforeCalled)
	}

	free = 4000
	res, err := p.Process(ctx, args)
	if err != nil {
		t.Fatal(err)
	}
	if res.Labeled != 3 || res.Skipped != 2 || res.Counts["pos"] != 1 || res.Counts["neg"] != 1 || res.Counts["neu"] != 1 {
		t.Fatalf("hasil %+v", res)
	}
	if created != 1 || beforeCalled != 2 {
		t.Fatalf("sesi dibuat %d×, unload ollama %d×", created, beforeCalled)
	}
	if fc.seen[0] != "Banjir Jakarta. penanganan bagus" {
		t.Fatalf("teks input %q", fc.seen[0])
	}
	rows, err := pool.Query(ctx, `SELECT post_pk, label, score, model_id, model_version FROM labels WHERE task='sentiment' ORDER BY post_pk`)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]string{}
	for rows.Next() {
		var pk int64
		var l, mid, mv string
		var sc float32
		if err := rows.Scan(&pk, &l, &sc, &mid, &mv); err != nil {
			t.Fatal(err)
		}
		if mid != SentimentModelID || mv != SentimentModelVersion || sc <= 0 {
			t.Fatalf("baris label %d %s %v %s %s", pk, l, sc, mid, mv)
		}
		got[pk] = l
	}
	rows.Close()
	if got[pPos] != "pos" || got[pNeg] != "neg" || got[pNeu] != "neu" || len(got) != 3 {
		t.Fatalf("labels %v", got)
	}

	// notify post_updates berisi pk berlabel
	wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	n, err := lc.WaitForNotification(wctx)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	var pl struct {
		PKs []int64 `json:"pks"`
	}
	if n.Channel != ChanPostUpdates || json.Unmarshal([]byte(n.Payload), &pl) != nil || len(pl.PKs) != 3 {
		t.Fatalf("notify %s %s", n.Channel, n.Payload)
	}

	// idempoten: ulang dengan label berubah → tetap 3 baris, label diperbarui; sesi tidak dibuat ulang
	if _, err := pool.Exec(ctx, `UPDATE posts SET text = 'kini buruk' WHERE post_pk = $1`, pPos); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Process(ctx, args); err != nil {
		t.Fatal(err)
	}
	var cnt int
	var lp string
	if err := pool.QueryRow(ctx, `SELECT count(*), max(label) FILTER (WHERE post_pk = $1) FROM labels WHERE task='sentiment'`, pPos).Scan(&cnt, &lp); err != nil {
		t.Fatal(err)
	}
	if cnt != 3 || lp != "neg" || created != 1 {
		t.Fatalf("idempoten: %d baris, label %s, sesi %d×", cnt, lp, created)
	}
	// VRAM kurang saat sesi sudah ada (butuh batch 300 + 500)
	free = 700
	if _, err := p.Process(ctx, args); !errors.Is(err, ErrVRAMKurang) {
		t.Fatalf("ingin ErrVRAMKurang (batch), dapat %v", err)
	}
	if err := p.Close(); err != nil || !fc.closed {
		t.Fatal("Close mestinya menutup classifier")
	}

	// enqueue dari klien worker opini.exe (punya Workers, tanpa worker sentiment) tetap berhasil
	d := &Deps{DB: pool, Log: slog.New(slog.DiscardHandler)}
	if _, err := NewClientWith(d, map[string]int{QueueThumbs: 1}); err != nil {
		t.Fatal(err)
	}
	many := make([]int64, 300)
	for i := range many {
		many[i] = int64(i + 1)
	}
	d.enqueueSentiment(ctx, "11111111-1111-1111-1111-111111111111", many)
	var nj, prio int
	var q string
	if err := pool.QueryRow(ctx, `SELECT count(*), min(priority), min(queue) FROM river_job WHERE kind='sentiment'`).Scan(&nj, &prio, &q); err != nil {
		t.Fatal(err)
	}
	if nj != 2 || prio != 1 || q != QueueGPU {
		t.Fatalf("job sentiment: %d job, priority %d, antrean %s", nj, prio, q)
	}
}

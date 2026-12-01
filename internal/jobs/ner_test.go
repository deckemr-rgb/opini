package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/opini-riset/opini/internal/nlp"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

func TestNERArgsInsert(t *testing.T) {
	a := NERArgs{PostPKs: []int64{1, 2}, SessionID: "sid"}
	if a.Kind() != "ner" {
		t.Fatal(a.Kind())
	}
	if o := a.InsertOpts(); o.Queue != QueueGPU || o.Priority != PriorityNER {
		t.Fatalf("insert opts %+v", o)
	}
	b, _ := json.Marshal(a)
	if string(b) != `{"post_pks":[1,2],"session_id":"sid"}` {
		t.Fatalf("json args %s", b)
	}
	pks := make([]int64, 300)
	for i := range pks {
		pks[i] = int64(i + 1)
	}
	ps := NERJobs("s1", pks, 0)
	if len(ps) != 3 {
		t.Fatalf("jumlah job %d", len(ps))
	}
	var all []int64
	for i, p := range ps {
		na := p.Args.(NERArgs)
		if len(na.PostPKs) > NERBatchMax || p.InsertOpts.Queue != QueueGPU || p.InsertOpts.Priority != PriorityNER {
			t.Fatalf("job %d: %d pk, opts %+v", i, len(na.PostPKs), p.InsertOpts)
		}
		all = append(all, na.PostPKs...)
	}
	if len(all) != 300 || all[0] != 1 || all[299] != 300 {
		t.Fatal("urutan/isi pk berubah")
	}
	if p := NERJobs("", pks[:1], 4); p[0].InsertOpts.Priority != 4 {
		t.Fatal("priority survei")
	}
	now := time.Now()
	if NERExpired(now.Add(-time.Hour), now) || !NERExpired(now.Add(-NERJobTTL-time.Minute), now) || NERExpired(time.Time{}, now) {
		t.Fatal("NERExpired")
	}
}

func TestBuildNERRows(t *testing.T) {
	text := "Éva bertemu Pak Jokowi di Jakarta."
	at := func(s string) (int, int) { i := strings.Index(text, s); return i, i + len(s) }
	s1, e1 := at("Pak Jokowi")
	s2, e2 := at("Jakarta")
	s0, e0 := at("Éva")
	ents := []nlp.Entity{
		{Type: "PER", Text: "Éva", Start: s0, End: e0, Score: 0.9},
		{Type: "PER", Text: "Pak Jokowi", Start: s1, End: e1, Score: 0.8},
		{Type: "PER", Text: "Pak Jokowi", Start: s1, End: e1, Score: 0.8}, // duplikat PK
		{Type: "GPE", Text: "Jakarta", Start: s2, End: e2, Score: 0.95},
		{Type: "PER", Text: "-", Start: 0, End: 1, Score: 0.5}, // nama tidak layak
	}
	rows := BuildNERRows(7, text, ents)
	if len(rows) != 3 {
		t.Fatalf("dapat %d baris %+v", len(rows), rows)
	}
	if rows[0].start != 0 || rows[0].end != 3 || rows[0].norm != "eva" {
		t.Fatalf("offset karakter/norm Éva: %+v", rows[0])
	}
	if rows[1].norm != "jokowi" || rows[1].text != "Pak Jokowi" || rows[1].start != utf8.RuneCountInString(text[:s1]) {
		t.Fatalf("Pak Jokowi: %+v", rows[1])
	}
	if rows[2].typ != "GPE" || rows[2].pk != 7 {
		t.Fatalf("Jakarta: %+v", rows[2])
	}
}

// fakeTagger: kata berhuruf besar → B-PER (kata huruf besar berurutan → I-PER), "Bandung" → B-GPE.
type fakeTagger struct {
	calls  int
	closed bool
	seen   []string
}

func (f *fakeTagger) TagTokens(texts []string) ([][]nlp.TokenTag, error) {
	f.calls++
	f.seen = append(f.seen, texts...)
	out := make([][]nlp.TokenTag, len(texts))
	for i, t := range texts {
		off := 0
		prevUpper := false
		for _, w := range strings.Fields(t) {
			s := off + strings.Index(t[off:], w)
			off = s + len(w)
			w = strings.TrimRight(w, ".,")
			r, _ := utf8.DecodeRuneInString(w)
			l := "O"
			switch {
			case w == "Bandung":
				l = "B-GPE"
			case unicode.IsUpper(r) && prevUpper:
				l = "I-PER"
			case unicode.IsUpper(r):
				l = "B-PER"
			}
			prevUpper = l == "B-PER" || l == "I-PER"
			out[i] = append(out[i], nlp.TokenTag{Token: strings.ToLower(w), Label: l, Score: 0.9, Start: s, End: s + len(w)})
		}
	}
	return out, nil
}

func (f *fakeTagger) Close() error { f.closed = true; return nil }

func TestNERProcessorDB(t *testing.T) {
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
	pA := ins("a", "banjir Bandung", "warga bertemu Ridwan Kamil di posko.")
	pB := ins("b", "", "pagi ini hujan deras sekali")
	pC := ins("c", "", "Pak Ridwan Kamil meninjau lokasi")

	ft := &fakeTagger{}
	created, before := 0, 0
	free := 4000
	p := &NERProcessor{
		DB:            pool,
		Log:           slog.New(slog.DiscardHandler),
		NewTagger:     func(context.Context) (nlp.TokenTagger, error) { created++; return ft, nil },
		BeforeSession: func(context.Context) { before++ },
		FreeVRAM:      func(context.Context) (int, error) { return free, nil },
		NeedSessionMB: 1200, NeedBatchMB: 600,
	}
	args := NERArgs{PostPKs: []int64{pA, pB, pC, 999999}, SessionID: "s"}

	// VRAM kurang sebelum pipeline dibuat
	free = 1500
	if _, err := p.Process(ctx, args); !errors.Is(err, ErrVRAMKurang) {
		t.Fatalf("ingin ErrVRAMKurang, dapat %v", err)
	}
	// VRAM tidak terbaca: fail-closed
	p.FreeVRAM = func(context.Context) (int, error) { return 0, errors.New("nvidia-smi mati") }
	if _, err := p.Process(ctx, args); !errors.Is(err, ErrVRAMTakDiketahui) {
		t.Fatalf("ingin ErrVRAMTakDiketahui, dapat %v", err)
	}
	// Ollama di-unload SEBELUM cek VRAM (sama dengan sentimen, TestBeforeSessionSebelumCekVRAM), tetapi
	// pipeline tidak dibuat.
	if created != 0 || before != 2 {
		t.Fatalf("pipeline tidak boleh dibuat saat VRAM kurang/tidak diketahui (dibuat=%d unload=%d)", created, before)
	}
	p.FreeVRAM = func(context.Context) (int, error) { return free, nil }

	free = 4000
	res, err := p.Process(ctx, args)
	if err != nil {
		t.Fatal(err)
	}
	if res.Posts != 3 || res.Skipped != 1 || res.Entities != 3 || res.ByType["PER"] != 2 || res.ByType["GPE"] != 1 {
		t.Fatalf("hasil %+v", res)
	}
	if created != 1 || before != 3 || ft.calls != 1 {
		t.Fatalf("pipeline dibuat %d×, unload %d×, panggilan %d", created, before, ft.calls)
	}
	type row struct {
		pk        int64
		s, e      int
		typ, text string
		norm      string
	}
	read := func() []row {
		rs, err := pool.Query(ctx, `SELECT post_pk, start_pos, end_pos, type, text, norm FROM entities WHERE model_version = $1 ORDER BY post_pk, start_pos`, nlp.NERModelVersion)
		if err != nil {
			t.Fatal(err)
		}
		defer rs.Close()
		var out []row
		for rs.Next() {
			var r row
			if err := rs.Scan(&r.pk, &r.s, &r.e, &r.typ, &r.text, &r.norm); err != nil {
				t.Fatal(err)
			}
			out = append(out, r)
		}
		return out
	}
	got := read()
	inA := nerText("banjir Bandung", "warga bertemu Ridwan Kamil di posko.")
	rk := utf8.RuneCountInString(inA[:strings.Index(inA, "Ridwan")])
	want := []row{
		{pA, 7, 14, "GPE", "Bandung", "bandung"},
		{pA, rk, rk + 12, "PER", "Ridwan Kamil", "ridwan kamil"},
		{pC, 0, 16, "PER", "Pak Ridwan Kamil", "ridwan kamil"},
	}
	if len(got) != len(want) {
		t.Fatalf("entities %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("#%d dapat %+v, ingin %+v", i, got[i], want[i])
		}
	}
	if inA != "banjir Bandung. warga bertemu Ridwan Kamil di posko." {
		t.Fatalf("teks input NER %q", inA)
	}
	var runs, nB int
	if err := pool.QueryRow(ctx, `SELECT count(*), max(n_entities) FILTER (WHERE post_pk = $2) FROM entity_runs WHERE model_version = $1`,
		nlp.NERModelVersion, pB).Scan(&runs, &nB); err != nil {
		t.Fatal(err)
	}
	if runs != 3 || nB != 0 {
		t.Fatalf("entity_runs %d baris, n post tanpa entitas %d", runs, nB)
	}

	// sudah diproses → tidak di-enqueue lagi; post baru ya
	pD := ins("d", "", "Bandung lagi")
	todo, err := UnprocessedNER(ctx, pool, []int64{pD, pA, pB})
	if err != nil {
		t.Fatal(err)
	}
	if len(todo) != 1 || todo[0] != pD {
		t.Fatalf("UnprocessedNER %v", todo)
	}

	// idempoten + entitas basi dibuang saat teks berubah; pipeline tidak dibuat ulang
	if _, err := pool.Exec(ctx, `UPDATE posts SET text = 'warga di posko.' WHERE post_pk = $1`, pA); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Process(ctx, args); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Process(ctx, args); err != nil {
		t.Fatal(err)
	}
	got = read()
	if len(got) != 2 || got[0].typ != "GPE" || got[1].pk != pC || created != 1 {
		t.Fatalf("setelah ulang: %+v (pipeline %d×)", got, created)
	}
	// VRAM kurang untuk batch saat pipeline sudah ada
	free = 1000
	if _, err := p.Process(ctx, args); !errors.Is(err, ErrVRAMKurang) {
		t.Fatalf("ingin ErrVRAMKurang (batch), dapat %v", err)
	}
	if err := p.Close(); err != nil || !ft.closed {
		t.Fatal("Close mestinya menutup tagger")
	}
	// post terhapus: entitas ikut terhapus (cascade)
	if _, err := pool.Exec(ctx, `DELETE FROM posts WHERE post_pk = $1`, pC); err != nil {
		t.Fatal(err)
	}
	if got := read(); len(got) != 1 {
		t.Fatalf("cascade: %+v", got)
	}

	// enqueue dari klien opini.exe: hanya post belum diproses, tidak dobel dengan job tertunda
	d := &Deps{DB: pool, Log: slog.New(slog.DiscardHandler)}
	if _, err := NewClientWith(d, map[string]int{QueueThumbs: 1}); err != nil {
		t.Fatal(err)
	}
	d.enqueueNER(ctx, "11111111-1111-1111-1111-111111111111", []int64{pA, pB, pD})
	d.enqueueNER(ctx, "11111111-1111-1111-1111-111111111111", []int64{pA, pB, pD})
	var nj, prio int
	var q, argsJSON string
	if err := pool.QueryRow(ctx, `SELECT count(*), min(priority), min(queue), min(args::text) FROM river_job WHERE kind='ner'`).Scan(&nj, &prio, &q, &argsJSON); err != nil {
		t.Fatal(err)
	}
	var ja NERArgs
	_ = json.Unmarshal([]byte(argsJSON), &ja)
	if nj != 1 || prio != PriorityNER || q != QueueGPU || len(ja.PostPKs) != 1 || ja.PostPKs[0] != pD {
		t.Fatalf("job ner: %d job, priority %d, antrean %s, args %s", nj, prio, q, argsJSON)
	}
}

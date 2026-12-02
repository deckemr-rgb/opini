package jobs

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/gpuown"

	"github.com/opini-riset/opini/internal/lang"
	"github.com/opini-riset/opini/internal/nlp"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

func TestEmbedArgsInsert(t *testing.T) {
	a := EmbedArgs{PostPKs: []int64{1}}
	if a.Kind() != "embed" {
		t.Fatal(a.Kind())
	}
	if o := a.InsertOpts(); o.Queue != QueueGPU || o.Priority != PriorityEmbedSession {
		t.Fatalf("insert opts %+v", o)
	}
	pks := make([]int64, 1100)
	for i := range pks {
		pks[i] = int64(i + 1)
	}
	ps := EmbedJobs("s", pks, 0)
	if len(ps) != 3 || len(ps[0].Args.(EmbedArgs).PostPKs) != EmbedBatchMax || len(ps[2].Args.(EmbedArgs).PostPKs) != 76 {
		t.Fatalf("pecahan job salah: %d", len(ps))
	}
	if ps[0].InsertOpts.Priority != PriorityEmbedSession || EmbedJobs("", pks[:1], 4)[0].InsertOpts.Priority != 4 {
		t.Fatal("priority")
	}
	// embed selalu di belakang sentimen sesi
	if PriorityEmbedSession <= PrioritySession {
		t.Fatal("embed tidak boleh mendahului sentimen live")
	}
}

func TestHalfvecLiteral(t *testing.T) {
	s, err := HalfvecLiteral([]float32{0.5, -0.25, 1e-3}, 3)
	if err != nil || s != "[0.5,-0.25,0.001]" {
		t.Fatalf("%q %v", s, err)
	}
	if _, err := HalfvecLiteral([]float32{1, 2}, 3); err == nil {
		t.Fatal("dimensi salah mestinya ditolak")
	}
	for _, bad := range []float32{float32(math.NaN()), float32(math.Inf(1)), 70000} {
		if _, err := HalfvecLiteral([]float32{bad}, 1); err == nil {
			t.Fatalf("%v mestinya ditolak", bad)
		}
	}
}

func TestEmbedText(t *testing.T) {
	if got := EmbedText("Banjir", "warga mengungsi"); got != "passage: Banjir. warga mengungsi" {
		t.Fatal(got)
	}
	if EmbedText(" ", "") != "" {
		t.Fatal("post kosong mestinya tanpa teks")
	}
}

type closerFake struct{ closed int }

func langChange(toID, notID []int64) lang.RouteChange {
	return lang.RouteChange{ToIndonesian: toID, NotIndonesian: notID}
}

func TestORTSlotGantiPemilik(t *testing.T) {
	s := &ORTSlot{Log: slog.New(slog.DiscardHandler)}
	a, b := &closerFake{}, &closerFake{}
	relA := func() error { a.closed++; return nil }
	relB := func() error { b.closed++; return errors.New("gagal tutup") }
	s.Acquire("a", relA)()
	s.Acquire("a", relA)() // pemilik sama: tidak menutup apa pun
	if a.closed != 0 || s.Swaps != 0 || s.Owner() != "a" {
		t.Fatalf("pemilik sama: %+v swaps %d", a, s.Swaps)
	}
	s.Acquire("b", relB)()
	if a.closed != 1 || s.Swaps != 1 || s.Owner() != "b" {
		t.Fatalf("ganti ke b: a ditutup %d, swaps %d", a.closed, s.Swaps)
	}
	s.Acquire("a", relA)() // galat release b hanya di-log
	if b.closed != 1 || s.Owner() != "a" {
		t.Fatal("ganti ke a")
	}
	s.Forget("b") // bukan pemilik: tidak berubah
	if s.Owner() != "a" {
		t.Fatal("Forget pemilik lain")
	}
	s.Forget("a")
	s.Acquire("b", relB)()
	if a.closed != 1 {
		t.Fatal("setelah Forget, release pemilik lama tidak boleh dipanggil lagi")
	}
}

// TestORTSlotCoexist: mode Coexist tidak menutup pipeline pemilik lama saat berganti; sessionVRAM
// menutup pipeline pemilik lain satu per satu (EvictOrder, sentimen terakhir) hanya bila VRAM kurang.
func TestORTSlotCoexist(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	s := &ORTSlot{Log: log, Coexist: true, EvictOrder: []string{"embed", "ner", "sentiment"}}
	closed := map[string]int{}
	rel := func(o string) func() error {
		return func() error {
			closed[o]++
			if o == "embed" {
				return errors.New("gagal tutup") // hanya di-log
			}
			return nil
		}
	}
	for _, o := range []string{"sentiment", "embed", "ner", "sentiment"} {
		s.Acquire(o, rel(o))()
	}
	if len(closed) != 0 || s.Swaps != 3 || s.Owner() != "sentiment" {
		t.Fatalf("coexist tidak boleh menutup: %v swaps=%d", closed, s.Swaps)
	}
	ctx := context.Background()
	free := 4000
	freeFn := func(context.Context) (int, error) {
		// setiap pipeline yang ditutup membebaskan 800 MB
		n := 0
		for _, c := range closed {
			n += c
		}
		return free + 800*n, nil
	}
	unlock := s.Acquire("ner", rel("ner"))
	if err := sessionVRAM(ctx, s, "ner", freeFn, 1300, log, false); err != nil || len(closed) != 0 {
		t.Fatalf("VRAM cukup: %v %v", err, closed)
	}
	// kurang 1 pipeline: hanya embed (urutan pertama) yang ditutup, sentimen tetap
	free = 1000
	if err := sessionVRAM(ctx, s, "ner", freeFn, 1300, log, false); err != nil || closed["embed"] != 1 || closed["sentiment"] != 0 {
		t.Fatalf("evict embed saja: %v %v", err, closed)
	}
	// sangat kurang: sentimen ikut ditutup, lalu tidak ada lagi → galat
	free = -5000
	if err := sessionVRAM(ctx, s, "ner", freeFn, 1300, log, false); !errors.Is(err, ErrVRAMKurang) || closed["sentiment"] != 1 || closed["ner"] != 0 {
		t.Fatalf("evict sentimen lalu galat: %v %v", err, closed)
	}
	if v := s.EvictOne("ner"); v != "" {
		t.Fatalf("tidak ada lagi yang bisa ditutup, dapat %q", v)
	}
	unlock()
	// Forget menghapus pemilik dari daftar tutup
	s.Acquire("embed", rel("embed"))()
	s.Forget("embed")
	unlock = s.Acquire("ner", rel("ner"))
	if v := s.EvictOne("ner"); v != "" || closed["embed"] != 1 {
		t.Fatalf("setelah Forget: %q %v", v, closed)
	}
	unlock()
	// tanpa slot / mode lama: sessionVRAM = checkVRAM
	free = 0
	if err := sessionVRAM(ctx, nil, "ner", freeFn, 1300, log, false); !errors.Is(err, ErrVRAMKurang) {
		t.Fatalf("slot nil: %v", err)
	}
}

// fakeEmbedder: vektor 384 dimensi deterministik (nilai = panjang teks / 1000).
type fakeEmbedder struct {
	calls  []int
	seen   []string
	closed bool
	bad    string // teks yang menghasilkan NaN
}

func (f *fakeEmbedder) EmbedBatch(texts []string) ([][]float32, error) {
	f.calls = append(f.calls, len(texts))
	f.seen = append(f.seen, texts...)
	out := make([][]float32, len(texts))
	for i, s := range texts {
		v := make([]float32, nlp.E5SmallDim)
		for j := range v {
			v[j] = float32(len(s)) / 1000
		}
		if f.bad != "" && strings.Contains(s, f.bad) {
			v[0] = float32(math.NaN())
		}
		out[i] = v
	}
	return out, nil
}

func (f *fakeEmbedder) Close() error { f.closed = true; return nil }

func TestEmbedDanBahasaDB(t *testing.T) {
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
	ins := func(id, title, text, lng string) int64 {
		var pk int64
		if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, title, text, text_norm, lang, collector)
			VALUES ('news', $1, $1, $1, NULLIF($2,''), $3, lower($3), NULLIF($4,''), 'gdelt') RETURNING post_pk`,
			"https://x.test/"+id, title, text, lng).Scan(&pk); err != nil {
			t.Fatal(err)
		}
		return pk
	}
	pID := ins("a", "Banjir Jakarta", "penanganan bagus", "id")
	pEN := ins("b", "", "the response was bad", "en")
	pJV := ins("c", "", "pelayanan buruk ora karuan", "jv")
	pNull := ins("d", "", "post lama tanpa bahasa", "")
	pKosong := ins("e", "", "", "")
	pNaN := ins("f", "", "vektor rusak NAN", "id")

	t.Run("sentimen hanya bahasa Indonesia", func(t *testing.T) {
		got, err := UnlabeledSentiment(ctx, pool, []int64{pID, pEN, pJV, pNull, 999999})
		if err != nil {
			t.Fatal(err)
		}
		// pk tak dikenal tetap lolos (perilaku lama; Process melewatinya)
		if !slices.Equal(got, []int64{pID, pNull, 999999}) {
			t.Fatalf("saring bahasa: %v", got)
		}
		fc := &fakeClassifier{}
		sp := &SentimentProcessor{DB: pool, Log: slog.New(slog.DiscardHandler),
			NewClassifier: func(context.Context) (nlp.Classifier, error) { return fc, nil }}
		// post en/jv di job lama (di-enqueue sebelum GlotLID) tetap dilewati saat proses
		res, err := sp.Process(ctx, SentimentArgs{PostPKs: []int64{pID, pEN, pJV, pNull}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Labeled != 2 || res.Skipped != 2 || slices.ContainsFunc(fc.seen, func(s string) bool { return strings.Contains(s, "ora") }) {
			t.Fatalf("proses: %+v seen %v", res, fc.seen)
		}
		// label sementara lalu GlotLID memutuskan Jawa → label dihapus
		if _, err := pool.Exec(ctx, `UPDATE posts SET lang = 'jv' WHERE post_pk = $1`, pID); err != nil {
			t.Fatal(err)
		}
		// label model multihead (sentimen + emosi) untuk post yang sama juga dihapus
		if _, err := pool.Exec(ctx, `INSERT INTO labels (post_pk, task, label, score, model_id, model_version) VALUES
			($1, 'sentiment', 'pos', .9, 'uji/multihead', 'v1'), ($1, $2, 'senang', .8, 'uji/multihead', 'v1')`, pID, EmotionTask); err != nil {
			t.Fatal(err)
		}
		n, err := DeleteNonIndonesianSentiment(ctx, pool, []int64{pID, pNull})
		if err != nil || n != 3 {
			t.Fatalf("hapus label non-id: %d %v", n, err)
		}
		var left int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM labels WHERE task='sentiment'`).Scan(&left); err != nil || left != 1 {
			t.Fatalf("sisa label %d %v (post tanpa bahasa harus tetap)", left, err)
		}
		// LangRouter: post jadi Indonesia → job sentiment priority batch
		if _, err := pool.Exec(ctx, `UPDATE posts SET lang = 'id' WHERE post_pk = $1`, pEN); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM river_job`); err != nil {
			t.Fatal(err)
		}
		if err := LangRouter(pool)(ctx, langChange([]int64{pEN}, []int64{pID})); err != nil {
			t.Fatal(err)
		}
		var nj, prio int
		if err := pool.QueryRow(ctx, `SELECT count(*), COALESCE(min(priority),0) FROM river_job WHERE kind='sentiment'
			AND args->'post_pks' @> to_jsonb($1::bigint)`, pEN).Scan(&nj, &prio); err != nil || nj != 1 || prio != PriorityBackfill {
			t.Fatalf("job sentimen re-routing: %d job prio %d %v", nj, prio, err)
		}
		if err := sp.Close(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("embedding", func(t *testing.T) {
		todo, err := Unembedded(ctx, pool, []int64{pID, pEN, pJV, pKosong, pNaN})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(todo, []int64{pID, pEN, pJV, pNaN}) {
			t.Fatalf("unembedded (post kosong dibuang): %v", todo)
		}
		fe := &fakeEmbedder{bad: "NAN"}
		fc := &fakeClassifier{}
		slot := &ORTSlot{Log: slog.New(slog.DiscardHandler)}
		sp := &SentimentProcessor{DB: pool, Log: slog.New(slog.DiscardHandler), Slot: slot,
			NewClassifier: func(context.Context) (nlp.Classifier, error) { fc.closed = false; return fc, nil }}
		free := 4000
		created := 0
		ep := &EmbedProcessor{DB: pool, Log: slog.New(slog.DiscardHandler), Slot: slot, SubBatch: 2,
			NewEmbedder:   func(context.Context) (nlp.Embedder, error) { created++; fe.closed = false; return fe, nil },
			FreeVRAM:      func(context.Context) (int, error) { return free, nil },
			NeedSessionMB: 1300, NeedBatchMB: 300}
		if err := sp.Warm(ctx); err != nil {
			t.Fatal(err)
		}
		free = 1000
		if _, err := ep.Process(ctx, EmbedArgs{PostPKs: todo}); !errors.Is(err, ErrVRAMKurang) {
			t.Fatalf("VRAM kurang mestinya ditunda: %v", err)
		}
		free = 4000
		res, err := ep.Process(ctx, EmbedArgs{PostPKs: append(todo, pKosong, 999999)})
		if err != nil {
			t.Fatal(err)
		}
		if res.Embedded != 3 || res.Skipped != 3 {
			t.Fatalf("hasil embed %+v", res)
		}
		// satu sesi ORT per proses: sesi sentimen ditutup sebelum sesi embed dibuat
		if !fc.closed || slot.Swaps != 1 || created != 1 || slot.Owner() != EmbedTask {
			t.Fatalf("slot: sentimen ditutup=%v swaps=%d embed dibuat=%d pemilik=%s", fc.closed, slot.Swaps, created, slot.Owner())
		}
		if !slices.Equal(fe.calls, []int{2, 2}) || !strings.HasPrefix(fe.seen[0], nlp.E5PassagePrefix) {
			t.Fatalf("sub-batch %v, teks %q", fe.calls, fe.seen[0])
		}
		var n, dims int
		var mv string
		if err := pool.QueryRow(ctx, `SELECT count(*), min(vector_dims(vec)), min(model_version) FROM embeddings WHERE model_id = $1`,
			EmbedModelID).Scan(&n, &dims, &mv); err != nil {
			t.Fatal(err)
		}
		if n != 3 || dims != 384 || mv != EmbedModelVersion {
			t.Fatalf("embeddings: %d baris, dim %d, versi %s", n, dims, mv)
		}
		// idempoten + sudah ada → tidak di-enqueue lagi
		if _, err := ep.Process(ctx, EmbedArgs{PostPKs: todo}); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM embeddings`).Scan(&n); err != nil || n != 3 {
			t.Fatalf("idempoten: %d", n)
		}
		todo, err = Unembedded(ctx, pool, []int64{pID, pEN, pJV, pNaN})
		if err != nil || !slices.Equal(todo, []int64{pNaN}) {
			t.Fatalf("setelah embed: %v %v", todo, err)
		}
		// sentimen mengambil slot lagi → sesi embed ditutup
		if _, err := sp.Process(ctx, SentimentArgs{PostPKs: []int64{pNull}}); err != nil {
			t.Fatal(err)
		}
		if !fe.closed || slot.Owner() != SentimentTask {
			t.Fatal("sesi embed mestinya ditutup saat sentimen memakai GPU")
		}
		// tidak ada HNSW global pada embeddings (KONSEP §6)
		var hnsw int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_indexes WHERE tablename = 'embeddings' AND indexdef ILIKE '%hnsw%'`).Scan(&hnsw); err != nil || hnsw != 0 {
			t.Fatalf("indeks hnsw: %d %v", hnsw, err)
		}

		// enqueue dari collect + backfill: job tertunda tidak digandakan
		if _, err := pool.Exec(ctx, `DELETE FROM river_job; DELETE FROM embeddings`); err != nil {
			t.Fatal(err)
		}
		d := &Deps{DB: pool, Log: slog.New(slog.DiscardHandler)}
		d.enqueueEmbed(ctx, "11111111-1111-1111-1111-111111111111", []int64{pID, pEN, pKosong})
		nb, err := EnqueueEmbedBackfill(ctx, pool, 100)
		if err != nil {
			t.Fatal(err)
		}
		if nb != 3 { // pJV, pNull, pNaN (pID & pEN sudah menunggu di job sesi)
			t.Fatalf("backfill %d", nb)
		}
		var nj, minP, maxP int
		if err := pool.QueryRow(ctx, `SELECT count(*), min(priority), max(priority) FROM river_job WHERE kind='embed' AND queue=$1`, QueueGPU).
			Scan(&nj, &minP, &maxP); err != nil || nj != 2 || minP != PriorityEmbedSession || maxP != PriorityBackfill {
			t.Fatalf("job embed: %d prio %d..%d %v", nj, minP, maxP, err)
		}
		_ = ep.Close()
		_ = sp.Close()
	})
}

func TestORTSlotLiveSentimentPriority(t *testing.T) {
	active := true
	slot := &ORTSlot{Coexist: true, SessionActive: func(context.Context) (bool, error) { return active, nil }}
	free := func(context.Context) (int, error) { return 4096, nil }
	ctx := context.Background()
	log := slog.Default()
	for _, owner := range []string{EmbedTask, NERTask} {
		if err := sessionVRAM(ctx, slot, owner, free, 1200, log, true); !errors.Is(err, gpuown.ErrSesiAktif) {
			t.Fatalf("muat dingin %s saat sesi: %v", owner, err)
		}
		if err := sessionVRAM(ctx, slot, owner, free, 600, log, false); err != nil {
			t.Fatalf("batch hangat %s: %v", owner, err)
		}
		slot.deferredSince[owner] = time.Now().Add(-6 * time.Minute)
		if err := sessionVRAM(ctx, slot, owner, free, 1200, log, true); err != nil {
			t.Fatalf("pencarian terus berjalan, %s harus mendapat giliran: %v", owner, err)
		}
	}
	closed := false
	slot.Acquire(SentimentTask, func() error { closed = true; return nil })()
	unlock := slot.Acquire(EmbedTask, nil)
	low := func(context.Context) (int, error) { return 700, nil }
	err := sessionVRAM(ctx, slot, EmbedTask, low, 600, log, false)
	unlock()
	if !errors.Is(err, gpuown.ErrSesiAktif) || closed {
		t.Fatalf("batch hangat dengan VRAM rendah harus mempertahankan sentimen: %v, ditutup=%t", err, closed)
	}
	if err := sessionVRAM(ctx, slot, SentimentTask, free, 1500, log, true); err != nil {
		t.Fatal(err)
	}
	active = false
	if err := sessionVRAM(ctx, slot, EmbedTask, free, 1200, log, true); err != nil {
		t.Fatal(err)
	}
}

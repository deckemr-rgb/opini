package jobs

// Job `ner` (M3): ekstraksi entitas bernama di antrean gpu (hanya dikonsumsi opini-gpu, MaxWorkers 1,
// satu sesi ORT bersama dengan sentimen — nlp/shared_gpu.go). Pola sama dengan job `sentiment`:
// di-insert oleh job collect untuk post yang BELUM diproses model NER kini (entity_runs) dan belum
// menunggu di job ner yang masih berlaku; logika DB di NERProcessor diuji di Windows dengan tagger palsu.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/opini-riset/opini/internal/gpuown"
	"github.com/opini-riset/opini/internal/nlp"
)

const (
	// NERBatchMax jumlah post maksimal per job ner.
	NERBatchMax = 128
	// PriorityNER prioritas job ner sesi pencarian: setelah sentimen (1) agar label sentimen live tidak
	// antre di belakang NER, tetapi sebelum survei (3–4).
	PriorityNER = 2
	// NERJobTTL umur maksimal job ner. NER tidak dibutuhkan live sekritis sentimen, jadi backlog lebih
	// lama tetap diproses; job yang lebih tua dilewati (post-nya di-enqueue ulang bila terlihat lagi).
	NERJobTTL  = 6 * time.Hour
	nerTimeout = 3 * time.Minute
)

// NERArgs mengekstrak entitas sekumpulan post.
type NERArgs struct {
	PostPKs   []int64 `json:"post_pks"`
	SessionID string  `json:"session_id,omitempty"`
}

func (NERArgs) Kind() string { return "ner" }

// InsertOpts default: antrean gpu, prioritas PriorityNER.
func (NERArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueGPU, MaxAttempts: 5, Priority: PriorityNER}
}

// NERJobs memecah pks menjadi parameter insert ≤ NERBatchMax post per job.
func NERJobs(sid string, pks []int64, priority int) []river.InsertManyParams {
	if priority < 1 || priority > 4 {
		priority = PriorityNER
	}
	var out []river.InsertManyParams
	for i := 0; i < len(pks); i += NERBatchMax {
		j := min(i+NERBatchMax, len(pks))
		out = append(out, river.InsertManyParams{
			Args:       NERArgs{PostPKs: append([]int64(nil), pks[i:j]...), SessionID: sid},
			InsertOpts: &river.InsertOpts{Queue: QueueGPU, Priority: priority, MaxAttempts: 5},
		})
	}
	return out
}

// EnqueueNER meng-insert job ner (≤ NERBatchMax post/job) ke antrean gpu.
func EnqueueNER(ctx context.Context, pool *pgxpool.Pool, sid string, pks []int64, priority int) error {
	if pool == nil || len(pks) == 0 {
		return nil
	}
	c, err := gpuInserter(pool)
	if err != nil {
		return err
	}
	if _, err := c.InsertMany(ctx, NERJobs(sid, pks, priority)); err != nil {
		return fmt.Errorf("insert job ner (%d post): %w", len(pks), err)
	}
	return nil
}

// enqueueNER dipanggil job collect setelah batch upsert sukses (setelah enqueueSentiment). Galat hanya di-log.
func (d *Deps) enqueueNER(ctx context.Context, sid string, pks []int64) {
	todo, err := UnprocessedNER(ctx, d.DB, pks)
	if err != nil {
		d.Log.Warn("saring post NER", "jumlah", len(pks), "err", err)
		return
	}
	if err := EnqueueNER(ctx, d.DB, sid, todo, PriorityNER); err != nil {
		d.Log.Warn("enqueue NER", "jumlah", len(todo), "err", err)
	}
}

// UnprocessedNER menyaring pks: buang yang sudah diproses model NER kini (entity_runs) dan yang sudah
// ada di job ner tertunda yang belum kedaluwarsa. Urutan pks dipertahankan.
func UnprocessedNER(ctx context.Context, db GPUDB, pks []int64) ([]int64, error) {
	if len(pks) == 0 {
		return nil, nil
	}
	rows, err := db.Query(ctx, `
SELECT u.pk FROM unnest($1::bigint[]) WITH ORDINALITY AS u(pk, ord)
WHERE NOT EXISTS (SELECT 1 FROM entity_runs r WHERE r.post_pk = u.pk AND r.model_version = $2)
  AND NOT EXISTS (SELECT 1 FROM river_job j
                  WHERE j.kind = $3 AND j.state IN ('available','scheduled','retryable','running','pending')
                    AND j.created_at > now() - make_interval(secs => $4)
                    AND j.args->'post_pks' @> to_jsonb(u.pk))
ORDER BY u.ord`, pks, nlp.NERModelVersion, NERArgs{}.Kind(), NERJobTTL.Seconds())
	if err != nil {
		return nil, fmt.Errorf("saring post belum NER: %w", err)
	}
	defer rows.Close()
	out := make([]int64, 0, len(pks))
	for rows.Next() {
		var pk int64
		if err := rows.Scan(&pk); err != nil {
			return nil, fmt.Errorf("scan post belum NER: %w", err)
		}
		out = append(out, pk)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("baca post belum NER: %w", err)
	}
	return out, nil
}

// NERExpired true bila job yang dibuat pada created sudah kedaluwarsa pada now.
func NERExpired(created, now time.Time) bool {
	return !created.IsZero() && now.Sub(created) > NERJobTTL
}

// nerUnavailableSnooze jeda tunda job ner saat opini-gpu berjalan tanpa model NER.
const nerUnavailableSnooze = 10 * time.Minute

// nerUnavailableWorker worker ner opini-gpu bila model NER belum ada. Stub generik menunda job tanpa
// batas, sehingga job ner dari setiap collect menumpuk dan terus berputar di antrean gpu (MaxWorkers 1).
// Di sini job yang lebih tua dari NERJobTTL diselesaikan tanpa kerja (sama dengan worker asli; post-nya
// di-enqueue ulang oleh collect bila terlihat lagi), sisanya ditunda nerUnavailableSnooze.
type nerUnavailableWorker struct {
	river.WorkerDefaults[NERArgs]
	log *slog.Logger
}

func (w *nerUnavailableWorker) Timeout(*river.Job[NERArgs]) time.Duration { return nerTimeout }

func (w *nerUnavailableWorker) Work(_ context.Context, job *river.Job[NERArgs]) error {
	l := w.log
	if l == nil {
		l = slog.Default()
	}
	if NERExpired(job.CreatedAt, time.Now()) {
		l.Info("job NER kedaluwarsa (model NER tidak tersedia), dilewati", "job", job.ID, "post", len(job.Args.PostPKs))
		return nil
	}
	l.Warn("model NER tidak tersedia, job ner ditunda", "job", job.ID)
	return river.JobSnooze(nerUnavailableSnooze)
}

// nerText teks input NER = teks input sentimen (judul + ". " + teks, judul tidak diulang).
// entities.start_pos/end_pos adalah offset karakter pada string ini.
func nerText(title, text string) string { return sentimentText(title, text) }

// NERProcessor logika job ner: muat teks → cek VRAM → tag → agregasi + normalisasi → tulis entities +
// entity_runs. Satu TokenTagger (pipeline di sesi ORT bersama) dibuat sekali lalu dipakai ulang.
type NERProcessor struct {
	DB  GPUDB
	Log *slog.Logger
	// NewTagger membuat pipeline NER (dipanggil sekali, saat pertama dibutuhkan atau Warm).
	NewTagger func(ctx context.Context) (nlp.TokenTagger, error)
	// BeforeSession dipanggil tepat sebelum pipeline dibuat (unload Ollama keep_alive:0). Opsional.
	BeforeSession func(ctx context.Context)
	// FreeVRAM lihat SentimentProcessor.FreeVRAM.
	FreeVRAM func(ctx context.Context) (int, error)
	// NeedSessionMB kebutuhan VRAM untuk memuat model NER; NeedBatchMB untuk satu batch.
	NeedSessionMB, NeedBatchMB int
	// ChunkBytes/MaxChunks pemotongan teks panjang (0 = nlp.NERChunkBytes / nlp.NERMaxChunks).
	ChunkBytes, MaxChunks int
	// Slot kunci GPU bersama processor ORT lain (ORTSlot: sentimen/embedding/NER bergantian, pipeline
	// pemilik lama ditutup saat berganti). nil = pemakai ORT tunggal.
	Slot *ORTSlot
	// GPU koordinator pemilik VRAM (lihat SentimentProcessor.GPU). nil = tanpa koordinasi.
	GPU GPUGate

	mu sync.Mutex
	tg nlp.TokenTagger
}

// NERTask nama pemilik ORTSlot untuk NER.
const NERTask = "ner"

// SetGPU memasang koordinator pemilik GPU (GPUEncoder).
func (p *NERProcessor) SetGPU(g GPUGate) { p.GPU = g }

// gpuNeedMB kebutuhan VRAM encoder saat GPU diambil alih: pipeline baru bila belum ada.
func (p *NERProcessor) gpuNeedMB() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tg == nil {
		return p.NeedSessionMB
	}
	return p.NeedBatchMB
}

// lockGPU mengunci slot GPU (bila ada; menutup pipeline pemilik lain) lalu mutex processor.
func (p *NERProcessor) lockGPU() func() {
	var unlockSlot func()
	if p.Slot != nil {
		unlockSlot = p.Slot.Acquire(NERTask, p.releaseSession)
	}
	p.mu.Lock()
	return func() {
		p.mu.Unlock()
		if unlockSlot != nil {
			unlockSlot()
		}
	}
}

// releaseSession menutup pipeline NER (dipanggil ORTSlot saat processor lain mengambil GPU).
func (p *NERProcessor) releaseSession() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closeLocked()
}

func (p *NERProcessor) closeLocked() error {
	if p.tg == nil {
		return nil
	}
	err := p.tg.Close()
	p.tg = nil
	return err
}

// NERResult ringkasan satu pemrosesan.
type NERResult struct {
	Posts    int
	Entities int
	Skipped  int
	ByType   map[string]int
	Duration time.Duration
}

func (p *NERProcessor) log() *slog.Logger {
	if p.Log == nil {
		return slog.Default()
	}
	return p.Log
}

func (p *NERProcessor) tagger(ctx context.Context) (nlp.TokenTagger, error) {
	if p.tg != nil {
		return p.tg, sessionVRAM(ctx, p.Slot, NERTask, p.FreeVRAM, p.NeedBatchMB, p.log(), false)
	}
	if p.NewTagger == nil {
		return nil, errors.New("NewTagger nil")
	}
	// unload Ollama DULU, baru cek VRAM (sama dengan SentimentProcessor.classifier).
	if p.BeforeSession != nil {
		p.BeforeSession(ctx)
	}
	if err := sessionVRAM(ctx, p.Slot, NERTask, p.FreeVRAM, p.NeedSessionMB, p.log(), true); err != nil {
		return nil, err
	}
	start := time.Now()
	t, err := p.NewTagger(ctx)
	if err != nil {
		return nil, fmt.Errorf("buat tagger NER: %w", err)
	}
	p.log().Info("pipeline NER dibuat", "durasi", time.Since(start).Round(time.Millisecond))
	p.tg = t
	return t, nil
}

// Warm memuat model NER lebih awal (saat worker start).
func (p *NERProcessor) Warm(ctx context.Context) error {
	if p.GPU != nil {
		w, err := p.GPU.Acquire(ctx, gpuown.Request{Kind: gpuown.KindEncoder, Priority: gpuown.PriorityBatch, NeedMB: p.NeedSessionMB})
		if err != nil {
			return err
		}
		defer w.End()
	}
	defer p.lockGPU()()
	_, err := p.tagger(ctx)
	return err
}

// Close menutup pipeline NER (sesi ORT bersama ikut hancur bila tidak ada pemakai lain).
func (p *NERProcessor) Close() error {
	p.mu.Lock()
	err := p.closeLocked()
	p.mu.Unlock()
	if p.Slot != nil {
		p.Slot.Forget(NERTask)
	}
	return err
}

// nerRow satu baris entities siap tulis.
type nerRow struct {
	pk         int64
	start, end int
	typ, text  string
	norm       string
	score      float32
}

// BuildNERRows mengubah entitas (offset byte) menjadi baris entities (offset karakter), membuang
// entitas tanpa nama normal yang layak, dan menghapus duplikat (post, start, type) — PK tabel.
func BuildNERRows(pk int64, text string, ents []nlp.Entity) []nerRow {
	type kunci struct {
		start int
		typ   string
	}
	seen := map[kunci]bool{}
	var out []nerRow
	for _, e := range ents {
		norm := nlp.NormalizeEntity(e.Type, e.Text)
		if norm == "" {
			continue
		}
		s, en := nlp.RuneOffsets(text, e.Start, e.End)
		k := kunci{s, e.Type}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, nerRow{pk: pk, start: s, end: en, typ: e.Type, text: e.Text, norm: norm, score: e.Score})
	}
	return out
}

// Process mengekstrak entitas post args.PostPKs dengan priority bawaan job ner. Lihat ProcessPriority.
func (p *NERProcessor) Process(ctx context.Context, args NERArgs) (NERResult, error) {
	return p.ProcessPriority(ctx, args, PriorityNER)
}

// ProcessPriority mengekstrak entitas post args.PostPKs; priority = priority job River (dipakai
// koordinator GPU). Idempoten: entities di-upsert, entitas lama versi model
// yang sama yang tidak muncul lagi dihapus, lalu entity_runs ditandai (terakhir — post baru dianggap
// selesai setelah entitasnya tertulis).
func (p *NERProcessor) ProcessPriority(ctx context.Context, args NERArgs, priority int) (NERResult, error) {
	start := time.Now()
	res := NERResult{ByType: map[string]int{}}
	if len(args.PostPKs) == 0 {
		return res, nil
	}
	if p.DB == nil {
		return res, errors.New("DB nil")
	}
	rows, err := p.DB.Query(ctx, `SELECT post_pk, COALESCE(title,''), text FROM posts WHERE post_pk = ANY($1) ORDER BY post_pk`, args.PostPKs)
	if err != nil {
		return res, fmt.Errorf("muat teks post NER: %w", err)
	}
	var pks []int64
	var texts []string
	for rows.Next() {
		var pk int64
		var title, text string
		if err := rows.Scan(&pk, &title, &text); err != nil {
			rows.Close()
			return res, fmt.Errorf("scan teks post NER: %w", err)
		}
		pks = append(pks, pk)
		texts = append(texts, nerText(title, text))
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, fmt.Errorf("baca teks post NER: %w", err)
	}
	res.Skipped = len(args.PostPKs) - len(pks) // post terhapus
	if len(pks) == 0 {
		return res, nil
	}

	chunk, maxChunks := p.ChunkBytes, p.MaxChunks
	if chunk <= 0 {
		chunk = nlp.NERChunkBytes
	}
	if maxChunks <= 0 {
		maxChunks = nlp.NERMaxChunks
	}
	if p.GPU != nil {
		// pemilik tunggal GPU: JANGAN memegang p.mu/slot di sini — hook Release encoder (Close)
		// dipanggil koordinator dan mengunci keduanya.
		w, err := p.GPU.Acquire(ctx, gpuown.Request{Kind: gpuown.KindEncoder, Priority: priority, NeedMB: p.gpuNeedMB()})
		if err != nil {
			return res, err
		}
		defer w.End()
	}
	unlock := p.lockGPU()
	tg, err := p.tagger(ctx)
	var ents [][]nlp.Entity
	if err == nil {
		ents, err = nlp.ExtractEntities(tg, texts, chunk, maxChunks, true)
	}
	unlock()
	if err != nil {
		return res, err
	}
	if len(ents) != len(texts) {
		return res, fmt.Errorf("jumlah hasil NER %d != teks %d", len(ents), len(texts))
	}

	var all []nerRow
	counts := make([]int32, len(pks))
	for i, es := range ents {
		r := BuildNERRows(pks[i], texts[i], es)
		counts[i] = int32(len(r))
		all = append(all, r...)
		for _, x := range r {
			res.ByType[x.typ]++
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].pk != all[j].pk {
			return all[i].pk < all[j].pk
		}
		return all[i].start < all[j].start
	})
	if err := writeNER(ctx, p.DB, pks, counts, all); err != nil {
		return res, err
	}
	res.Posts = len(pks)
	res.Entities = len(all)
	res.Duration = time.Since(start)
	return res, nil
}

// writeNER menulis entities + entity_runs untuk pks (JOIN posts: post yang terhapus di antara muat &
// tulis dilewati, bukan galat FK).
func writeNER(ctx context.Context, db GPUDB, pks []int64, counts []int32, rows []nerRow) error {
	n := len(rows)
	rp := make([]int64, n)
	rs := make([]int32, n)
	re := make([]int32, n)
	rt := make([]string, n)
	rx := make([]string, n)
	rn := make([]string, n)
	rsc := make([]float32, n)
	for i, r := range rows {
		// ToValidUTF8: lapis kedua setelah nlp.snapRunes — satu entitas tak valid menggagalkan seluruh job.
		rp[i], rs[i], re[i], rt[i], rx[i], rn[i], rsc[i] = r.pk, int32(r.start), int32(r.end), r.typ,
			strings.ToValidUTF8(r.text, ""), strings.ToValidUTF8(r.norm, ""), r.score
	}
	if n > 0 {
		if _, err := db.Exec(ctx, `
INSERT INTO entities (post_pk, start_pos, end_pos, type, text, norm, score, model_version)
SELECT u.pk, u.s, u.e, u.t, u.x, u.n, u.sc, $8
FROM unnest($1::bigint[], $2::int[], $3::int[], $4::text[], $5::text[], $6::text[], $7::real[]) AS u(pk, s, e, t, x, n, sc)
JOIN posts ON posts.post_pk = u.pk
ON CONFLICT (post_pk, start_pos, type, model_version)
DO UPDATE SET end_pos = EXCLUDED.end_pos, text = EXCLUDED.text, norm = EXCLUDED.norm, score = EXCLUDED.score`,
			rp, rs, re, rt, rx, rn, rsc, nlp.NERModelVersion); err != nil {
			return fmt.Errorf("upsert entities (%d): %w", n, err)
		}
	}
	// entitas lama versi sama yang tidak dihasilkan lagi (mis. teks post berubah) dibuang
	if _, err := db.Exec(ctx, `
DELETE FROM entities e
WHERE e.post_pk = ANY($1) AND e.model_version = $2
  AND NOT EXISTS (SELECT 1 FROM unnest($3::bigint[], $4::int[], $5::text[]) AS k(pk, s, t)
                  WHERE k.pk = e.post_pk AND k.s = e.start_pos AND k.t = e.type)`,
		pks, nlp.NERModelVersion, rp, rs, rt); err != nil {
		return fmt.Errorf("hapus entities basi: %w", err)
	}
	if _, err := db.Exec(ctx, `
INSERT INTO entity_runs (post_pk, model_version, n_entities)
SELECT u.pk, $3, u.n FROM unnest($1::bigint[], $2::int[]) AS u(pk, n)
JOIN posts ON posts.post_pk = u.pk
ON CONFLICT (post_pk, model_version) DO UPDATE SET n_entities = EXCLUDED.n_entities, created_at = now()`,
		pks, counts, nlp.NERModelVersion); err != nil {
		return fmt.Errorf("tandai entity_runs (%d): %w", len(pks), err)
	}
	return nil
}

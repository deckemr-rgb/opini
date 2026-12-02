package jobs

// Job `embed` (M3, KONSEP §6–§7): embedding e5-small (halfvec(384)) untuk post baru, di antrean gpu
// (hanya opini-gpu). File tanpa build tag: args, enqueue, dan logika DB (EmbedProcessor) diuji di Windows
// dengan Embedder palsu; worker River-nya ada di gpu_worker_gpu.go.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/opini-riset/opini/internal/gpuown"
	"github.com/opini-riset/opini/internal/nlp"
)

// Model embedding (docs/VERSIONS.md: revisi HF & sha256 ONNX diverifikasi di M0b(2)).
const (
	EmbedTask         = "embed"
	EmbedModelID      = "intfloat/multilingual-e5-small"
	EmbedModelVersion = "614241f622f53c4eeff9890bdc4f31cfecc418b3"
	// EmbedBatchMax post maksimal per job embed. Lebih besar dari sentimen: embedding tidak tampil live,
	// dan job besar mengurangi pergantian sesi ORT sentimen↔embed (ORTSlot).
	EmbedBatchMax = 512
	// EmbedSubBatch teks per panggilan EmbedBatch (sama dengan bench M0b(2): batch 64 → VRAM ±1,1 GB).
	EmbedSubBatch = 64
	// PriorityEmbedSession prioritas embed untuk post sesi pencarian: setelah sentimen (1) agar sentimen
	// live tidak antre di belakang embedding. Survei/backfill memakai 4.
	PriorityEmbedSession = 3
	// PriorityBackfill prioritas pekerjaan GPU batch (backfill embedding, sentimen hasil re-routing bahasa).
	PriorityBackfill = 4
	embedTimeout     = 5 * time.Minute
)

// EmbedArgs membuat embedding sekumpulan post.
type EmbedArgs struct {
	PostPKs   []int64 `json:"post_pks"`
	SessionID string  `json:"session_id,omitempty"`
}

func (EmbedArgs) Kind() string { return "embed" }

// InsertOpts default: antrean gpu, priority 3 (di belakang sentimen sesi).
func (EmbedArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueGPU, MaxAttempts: 5, Priority: PriorityEmbedSession}
}

// EmbedJobs memecah pks menjadi parameter insert ≤ EmbedBatchMax post per job.
func EmbedJobs(sid string, pks []int64, priority int) []river.InsertManyParams {
	if priority < 1 || priority > 4 {
		priority = PriorityEmbedSession
	}
	var out []river.InsertManyParams
	for i := 0; i < len(pks); i += EmbedBatchMax {
		j := min(i+EmbedBatchMax, len(pks))
		chunk := append([]int64(nil), pks[i:j]...)
		out = append(out, river.InsertManyParams{
			Args:       EmbedArgs{PostPKs: chunk, SessionID: sid},
			InsertOpts: &river.InsertOpts{Queue: QueueGPU, Priority: priority},
		})
	}
	return out
}

// EnqueueEmbed meng-insert job embed (≤512 post/job) ke antrean gpu.
func EnqueueEmbed(ctx context.Context, pool *pgxpool.Pool, sid string, pks []int64, priority int) error {
	if pool == nil || len(pks) == 0 {
		return nil
	}
	c, err := gpuInserter(pool)
	if err != nil {
		return err
	}
	if _, err := c.InsertMany(ctx, EmbedJobs(sid, pks, priority)); err != nil {
		return fmt.Errorf("insert job embed (%d post): %w", len(pks), err)
	}
	return nil
}

// enqueueEmbed dipanggil job collect setelah batch upsert sukses (semua bahasa: e5 multibahasa).
// Galat hanya di-log.
func (d *Deps) enqueueEmbed(ctx context.Context, sid string, pks []int64) {
	todo, err := Unembedded(ctx, d.DB, pks)
	if err != nil {
		d.Log.Warn("saring post embedding", "jumlah", len(pks), "err", err)
		return
	}
	if err := EnqueueEmbed(ctx, d.DB, sid, todo, PriorityEmbedSession); err != nil {
		d.Log.Warn("enqueue embedding", "jumlah", len(todo), "err", err)
	}
}

// Unembedded menyaring pks: buang post yang sudah punya embedding model+versi kini, yang teksnya kosong,
// dan yang sudah menunggu di job embed tertunda. Urutan dipertahankan.
func Unembedded(ctx context.Context, db GPUDB, pks []int64) ([]int64, error) {
	if len(pks) == 0 {
		return nil, nil
	}
	rows, err := db.Query(ctx, `
SELECT u.pk FROM unnest($1::bigint[]) WITH ORDINALITY AS u(pk, ord)
JOIN posts p ON p.post_pk = u.pk
WHERE (p.text <> '' OR COALESCE(p.title,'') <> '')
  AND NOT EXISTS (SELECT 1 FROM embeddings e
                  WHERE e.post_pk = u.pk AND e.model_id = $2 AND e.model_version = $3)
  AND NOT EXISTS (SELECT 1 FROM river_job j
                  WHERE j.kind = $4 AND j.state IN ('available','scheduled','retryable','running','pending')
                    AND j.args->'post_pks' @> to_jsonb(u.pk))
ORDER BY u.ord`, pks, EmbedModelID, EmbedModelVersion, EmbedArgs{}.Kind())
	if err != nil {
		return nil, fmt.Errorf("saring post belum ber-embedding: %w", err)
	}
	defer rows.Close()
	out := make([]int64, 0, len(pks))
	for rows.Next() {
		var pk int64
		if err := rows.Scan(&pk); err != nil {
			return nil, fmt.Errorf("scan post belum ber-embedding: %w", err)
		}
		out = append(out, pk)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("baca post belum ber-embedding: %w", err)
	}
	return out, nil
}

// EmbedText menyusun input e5 untuk satu post: prefiks "passage: " + judul/teks (sama dengan input
// sentimen). "" bila post tanpa teks.
func EmbedText(title, text string) string {
	t := sentimentText(title, text)
	if t == "" {
		return ""
	}
	return nlp.E5PassagePrefix + t
}

// HalfvecLiteral mengubah vektor menjadi literal teks pgvector ("[0.1,-0.2,…]") untuk cast ::halfvec.
// Galat bila dimensi salah atau ada nilai tak hingga/NaN/di luar rentang float16 (±65504).
func HalfvecLiteral(v []float32, dim int) (string, error) {
	if len(v) != dim {
		return "", fmt.Errorf("dimensi %d, ingin %d", len(v), dim)
	}
	var b strings.Builder
	b.Grow(dim * 10)
	b.WriteByte('[')
	for i, x := range v {
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) > 65504 {
			return "", fmt.Errorf("nilai ke-%d tidak valid untuk halfvec: %v", i, x)
		}
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(f, 'g', 6, 32))
	}
	b.WriteByte(']')
	return b.String(), nil
}

// EmbedProcessor logika job embed: muat teks → (slot GPU) cek VRAM → embed → upsert embeddings.
// Satu Embedder (sesi ORT) dibuat malas lalu dipakai ulang sampai processor lain mengambil slot.
type EmbedProcessor struct {
	DB  GPUDB
	Log *slog.Logger
	// NewEmbedder membuat sesi ORT e5.
	NewEmbedder func(ctx context.Context) (nlp.Embedder, error)
	// BeforeSession dipanggil tepat sebelum sesi ORT dibuat (unload Ollama keep_alive:0). Opsional.
	BeforeSession func(ctx context.Context)
	// FreeVRAM lihat SentimentProcessor.FreeVRAM.
	FreeVRAM func(ctx context.Context) (int, error)
	// NeedSessionMB / NeedBatchMB kebutuhan VRAM (lihat SentimentProcessor).
	NeedSessionMB, NeedBatchMB int
	// SubBatch teks per panggilan EmbedBatch (0 = EmbedSubBatch).
	SubBatch int
	// Slot kunci GPU bersama (satu sesi ORT per proses). nil = pemakai ORT tunggal.
	Slot *ORTSlot
	// GPU koordinator pemilik VRAM (lihat SentimentProcessor.GPU). nil = tanpa koordinasi.
	GPU GPUGate

	mu  sync.Mutex
	emb nlp.Embedder
}

// SetGPU memasang koordinator pemilik GPU (GPUEncoder).
func (p *EmbedProcessor) SetGPU(g GPUGate) { p.GPU = g }

// gpuNeedMB kebutuhan VRAM encoder saat GPU diambil alih: sesi ORT baru bila belum ada.
func (p *EmbedProcessor) gpuNeedMB() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.emb == nil {
		return p.NeedSessionMB
	}
	return p.NeedBatchMB
}

// EmbedResult ringkasan satu pemrosesan.
type EmbedResult struct {
	Embedded int
	Skipped  int
	Duration time.Duration
}

func (p *EmbedProcessor) log() *slog.Logger {
	if p.Log == nil {
		return slog.Default()
	}
	return p.Log
}

func (p *EmbedProcessor) lockGPU() func() {
	var unlockSlot func()
	if p.Slot != nil {
		unlockSlot = p.Slot.Acquire(EmbedTask, p.releaseSession)
	}
	p.mu.Lock()
	return func() {
		p.mu.Unlock()
		if unlockSlot != nil {
			unlockSlot()
		}
	}
}

func (p *EmbedProcessor) releaseSession() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closeLocked()
}

func (p *EmbedProcessor) closeLocked() error {
	if p.emb == nil {
		return nil
	}
	err := p.emb.Close()
	p.emb = nil
	return err
}

// Close menutup sesi ORT embedding.
func (p *EmbedProcessor) Close() error {
	p.mu.Lock()
	err := p.closeLocked()
	p.mu.Unlock()
	if p.Slot != nil {
		p.Slot.Forget(EmbedTask)
	}
	return err
}

// embedder mengembalikan sesi (membuatnya bila perlu). Dipanggil dengan GPU terkunci.
func (p *EmbedProcessor) embedder(ctx context.Context) (nlp.Embedder, error) {
	if p.emb != nil {
		return p.emb, sessionVRAM(ctx, p.Slot, EmbedTask, p.FreeVRAM, p.NeedBatchMB, p.log(), false)
	}
	if p.NewEmbedder == nil {
		return nil, errors.New("NewEmbedder nil")
	}
	// unload Ollama DULU, baru cek VRAM (sama dengan SentimentProcessor.classifier).
	if p.BeforeSession != nil {
		p.BeforeSession(ctx)
	}
	if err := sessionVRAM(ctx, p.Slot, EmbedTask, p.FreeVRAM, p.NeedSessionMB, p.log(), true); err != nil {
		return nil, err
	}
	start := time.Now()
	e, err := p.NewEmbedder(ctx)
	if err != nil {
		return nil, fmt.Errorf("buat embedder e5: %w", err)
	}
	p.log().Info("sesi ORT embedding dibuat", "durasi", time.Since(start).Round(time.Millisecond))
	p.emb = e
	return e, nil
}

// Warm memuat model e5 lebih awal (saat worker start, mode ORTSlot Coexist): pembuatan sesi dingin
// 6–16 s memegang slot GPU dan menahan sentimen live bila terjadi saat sesi berjalan.
func (p *EmbedProcessor) Warm(ctx context.Context) error {
	if p.GPU != nil {
		w, err := p.GPU.Acquire(ctx, gpuown.Request{Kind: gpuown.KindEncoder, Priority: gpuown.PriorityBatch, NeedMB: p.NeedSessionMB})
		if err != nil {
			return err
		}
		defer w.End()
	}
	defer p.lockGPU()()
	_, err := p.embedder(ctx)
	return err
}

// Process membuat embedding untuk args.PostPKs dengan priority bawaan job embed. Lihat ProcessPriority.
func (p *EmbedProcessor) Process(ctx context.Context, args EmbedArgs) (EmbedResult, error) {
	return p.ProcessPriority(ctx, args, PriorityEmbedSession)
}

// ProcessPriority membuat embedding untuk args.PostPKs; priority = priority job River (dipakai
// koordinator GPU). Idempoten: embeddings ON CONFLICT DO UPDATE.
func (p *EmbedProcessor) ProcessPriority(ctx context.Context, args EmbedArgs, priority int) (EmbedResult, error) {
	start := time.Now()
	var res EmbedResult
	if len(args.PostPKs) == 0 {
		return res, nil
	}
	if p.DB == nil {
		return res, errors.New("DB nil")
	}
	rows, err := p.DB.Query(ctx, `SELECT post_pk, COALESCE(title,''), text, content_hash FROM posts WHERE post_pk = ANY($1) ORDER BY post_pk`, args.PostPKs)
	if err != nil {
		return res, fmt.Errorf("muat teks post: %w", err)
	}
	var pks []int64
	var texts []string
	hashOf := map[int64][]byte{}
	for rows.Next() {
		var pk int64
		var title, text string
		var ch []byte
		if err := rows.Scan(&pk, &title, &text, &ch); err != nil {
			rows.Close()
			return res, fmt.Errorf("scan teks post: %w", err)
		}
		if t := EmbedText(title, text); t != "" {
			pks = append(pks, pk)
			texts = append(texts, t)
			hashOf[pk] = ch
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, fmt.Errorf("baca teks post: %w", err)
	}
	res.Skipped = len(args.PostPKs) - len(pks)
	if len(pks) == 0 {
		return res, nil
	}
	sub := p.SubBatch
	if sub <= 0 {
		sub = EmbedSubBatch
	}
	vecs := make([][]float32, 0, len(texts))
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
	for i := 0; i < len(texts) && err == nil; i += sub {
		var emb nlp.Embedder
		// VRAM dicek sebelum SETIAP sub-batch (PROMPT §2.3).
		if emb, err = p.embedder(ctx); err != nil {
			break
		}
		var out [][]float32
		out, err = emb.EmbedBatch(texts[i:min(i+sub, len(texts))])
		if err == nil && len(out) != min(i+sub, len(texts))-i {
			err = fmt.Errorf("jumlah embedding %d != teks %d", len(out), min(i+sub, len(texts))-i)
		}
		vecs = append(vecs, out...)
	}
	unlock()
	if err != nil {
		return res, err
	}
	outPK := make([]int64, 0, len(pks))
	outVec := make([]string, 0, len(pks))
	outHash := make([][]byte, 0, len(pks))
	for i, v := range vecs {
		lit, err := HalfvecLiteral(v, nlp.E5SmallDim)
		if err != nil {
			p.log().Warn("embedding tidak valid, dilewati", "post", pks[i], "err", err)
			res.Skipped++
			continue
		}
		outPK = append(outPK, pks[i])
		outVec = append(outVec, lit)
		outHash = append(outHash, hashOf[pks[i]])
	}
	if len(outPK) == 0 {
		return res, nil
	}
	// JOIN posts: post yang terhapus di antara muat & tulis dilewati (bukan galat FK). Penjaga content_hash:
	// post yang teksnya berganti selama embedding (mis. enrich artikel) dilewati — job berikutnya membuatnya
	// dari teks baru, vektor teks lama tidak ditulis.
	tag, err := p.DB.Exec(ctx, `
INSERT INTO embeddings (post_pk, model_id, model_version, vec)
SELECT u.pk, $3, $4, u.v::halfvec(384)
FROM unnest($1::bigint[], $2::text[], $5::bytea[]) AS u(pk, v, ch)
JOIN posts ON posts.post_pk = u.pk AND posts.content_hash IS NOT DISTINCT FROM u.ch
ON CONFLICT (post_pk, model_id)
DO UPDATE SET vec = EXCLUDED.vec, model_version = EXCLUDED.model_version, created_at = now()`,
		outPK, outVec, EmbedModelID, EmbedModelVersion, outHash)
	if err != nil {
		return res, fmt.Errorf("upsert embeddings (%d): %w", len(outPK), err)
	}
	res.Embedded = int(tag.RowsAffected())
	res.Duration = time.Since(start)
	return res, nil
}

// EnqueueEmbedBackfill meng-enqueue embedding (priority batch) untuk paling banyak limit post terbaru
// yang belum punya embedding model+versi kini. Mengembalikan jumlah post yang di-enqueue.
func EnqueueEmbedBackfill(ctx context.Context, pool *pgxpool.Pool, limit int) (int, error) {
	rows, err := pool.Query(ctx, `SELECT p.post_pk FROM posts p
WHERE (p.text <> '' OR COALESCE(p.title,'') <> '')
  AND NOT EXISTS (SELECT 1 FROM embeddings e WHERE e.post_pk = p.post_pk AND e.model_id = $1 AND e.model_version = $2)
ORDER BY p.post_pk DESC LIMIT $3`, EmbedModelID, EmbedModelVersion, limit)
	if err != nil {
		return 0, fmt.Errorf("cari post tanpa embedding: %w", err)
	}
	var pks []int64
	for rows.Next() {
		var pk int64
		if err := rows.Scan(&pk); err != nil {
			rows.Close()
			return 0, fmt.Errorf("scan post tanpa embedding: %w", err)
		}
		pks = append(pks, pk)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("baca post tanpa embedding: %w", err)
	}
	todo, err := Unembedded(ctx, pool, pks)
	if err != nil {
		return 0, err
	}
	if err := EnqueueEmbed(ctx, pool, "", todo, PriorityBackfill); err != nil {
		return 0, err
	}
	return len(todo), nil
}

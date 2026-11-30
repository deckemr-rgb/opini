package jobs

// Antrean `gpu` (PROMPT §2.3, §5.4C "Sentimen live"): job `sentiment` di-insert oleh opini.exe
// (job collect) tetapi HANYA dikonsumsi container opini-gpu (`opini worker --queues gpu`, build tag gpu).
// File ini tanpa build tag: berisi args, insert, pemetaan label, dan logika DB (SentimentProcessor)
// yang diuji di Windows dengan Classifier palsu. Worker River-nya ada di gpu_worker_gpu.go.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/nlp"
)

// QueueGPU antrean pemilik tunggal GPU (MaxWorkers 1, hanya opini-gpu).
const QueueGPU = "gpu"

// Model sentimen (docs/tasks/gpu-hasil.md: revisi HF dicek lewat API HF).
const (
	SentimentTask         = "sentiment"
	SentimentModelID      = "w11wo/indonesian-roberta-base-sentiment-classifier"
	SentimentModelVersion = "ac452dcb0f4966130bba44f4ee0013bb5d52c282"
	// SentimentBatchMax jumlah post maksimal per job sentiment dari collect.
	SentimentBatchMax = 256
	// SentimentMaxTokens panjang input model (termasuk <s></s>).
	SentimentMaxTokens = 128
	// PrioritySession prioritas job GPU untuk sesi pencarian (survei memakai 3–4).
	PrioritySession = 1
)

// SentimentArgs melabeli sentimen sekumpulan post.
type SentimentArgs struct {
	PostPKs   []int64 `json:"post_pks"`
	SessionID string  `json:"session_id,omitempty"`
}

func (SentimentArgs) Kind() string { return "sentiment" }

// InsertOpts default: antrean gpu, priority 1 (sesi pencarian). Snooze (VRAM kurang / GPU mati) tidak
// memakai jatah attempt, jadi job tetap antre sampai opini-gpu menyala.
func (SentimentArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueGPU, MaxAttempts: 5, Priority: PrioritySession}
}

// SentimentJobs memecah pks menjadi parameter insert ≤ SentimentBatchMax post per job.
func SentimentJobs(sid string, pks []int64, priority int) []river.InsertManyParams {
	if priority < 1 || priority > 4 {
		priority = PrioritySession
	}
	var out []river.InsertManyParams
	for i := 0; i < len(pks); i += SentimentBatchMax {
		j := min(i+SentimentBatchMax, len(pks))
		chunk := append([]int64(nil), pks[i:j]...)
		out = append(out, river.InsertManyParams{
			Args:       SentimentArgs{PostPKs: chunk, SessionID: sid},
			InsertOpts: &river.InsertOpts{Queue: QueueGPU, Priority: priority},
		})
	}
	return out
}

// gpuInserters klien River insert-only per pool. Klien worker opini.exe memvalidasi kind terdaftar,
// sedangkan worker `sentiment` sengaja TIDAK terdaftar di build non-gpu — jadi insert lewat klien
// tanpa Workers (validasi kind dilewati oleh River untuk klien insert-only).
var gpuInserters sync.Map // *pgxpool.Pool → *river.Client[pgx.Tx]

func gpuInserter(pool *pgxpool.Pool) (*river.Client[pgx.Tx], error) {
	if c, ok := gpuInserters.Load(pool); ok {
		return c.(*river.Client[pgx.Tx]), nil
	}
	c, err := river.NewClient(riverpgxv5.New(pool), &river.Config{Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		return nil, fmt.Errorf("klien river insert gpu: %w", err)
	}
	actual, _ := gpuInserters.LoadOrStore(pool, c)
	return actual.(*river.Client[pgx.Tx]), nil
}

// EnqueueSentiment meng-insert job sentiment (≤256 post/job) ke antrean gpu.
func EnqueueSentiment(ctx context.Context, pool *pgxpool.Pool, sid string, pks []int64, priority int) error {
	if pool == nil || len(pks) == 0 {
		return nil
	}
	c, err := gpuInserter(pool)
	if err != nil {
		return err
	}
	if _, err := c.InsertMany(ctx, SentimentJobs(sid, pks, priority)); err != nil {
		return fmt.Errorf("insert job sentiment (%d post): %w", len(pks), err)
	}
	return nil
}

// enqueueSentiment dipanggil job collect setelah batch upsert sukses. Galat hanya di-log.
func (d *Deps) enqueueSentiment(ctx context.Context, sid string, pks []int64) {
	if err := EnqueueSentiment(ctx, d.DB, sid, pks, PrioritySession); err != nil {
		d.Log.Warn("enqueue sentimen", "jumlah", len(pks), "err", err)
	}
}

// MapSentimentLabel memetakan label model (positive|neutral|negative, juga pos/neu/neg) ke pos|neu|neg.
func MapSentimentLabel(s string) (string, bool) {
	switch l := strings.ToLower(strings.TrimSpace(s)); {
	case strings.HasPrefix(l, "pos"):
		return "pos", true
	case strings.HasPrefix(l, "neg"):
		return "neg", true
	case strings.HasPrefix(l, "neu"):
		return "neu", true
	}
	return "", false
}

// sentimentText menyusun input model: title + text (judul tidak diulang bila teks sudah diawali judul).
func sentimentText(title, text string) string {
	title, text = strings.TrimSpace(title), strings.TrimSpace(text)
	switch {
	case title == "":
		return text
	case text == "" || strings.HasPrefix(text, title):
		return firstNonEmpty(text, title)
	}
	return title + ". " + text
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// ErrVRAMKurang: VRAM bebas di bawah kebutuhan+cadangan; worker men-snooze job 10 s.
var ErrVRAMKurang = errors.New("VRAM bebas kurang")

// VRAMReserveMB cadangan VRAM yang wajib tersisa (CLAUDE.md §3: butuh + 500 MB).
const VRAMReserveMB = 500

// GPUDB antarmuka DB minimal untuk SentimentProcessor.
type GPUDB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// SentimentProcessor logika job sentiment: muat teks → cek VRAM → klasifikasi → upsert labels → notify.
// Satu Classifier (sesi ORT) dibuat sekali lalu dipakai ulang; aman dipanggil serial (MaxWorkers 1).
type SentimentProcessor struct {
	DB  GPUDB
	Log *slog.Logger
	// NewClassifier membuat sesi ORT (dipanggil sekali, saat pertama dibutuhkan atau Warm).
	NewClassifier func(ctx context.Context) (nlp.Classifier, error)
	// BeforeSession dipanggil tepat sebelum sesi ORT dibuat (unload Ollama keep_alive:0). Opsional.
	BeforeSession func(ctx context.Context)
	// FreeVRAM mengembalikan VRAM bebas (MB). nil = tanpa pengecekan; galat = dicatat lalu dilanjutkan.
	FreeVRAM func(ctx context.Context) (int, error)
	// NeedSessionMB kebutuhan VRAM untuk membuat sesi (model + arena), NeedBatchMB untuk satu batch
	// saat sesi sudah ada. Pengecekan: bebas ≥ butuh + VRAMReserveMB.
	NeedSessionMB, NeedBatchMB int

	mu  sync.Mutex
	cls nlp.Classifier
}

// SentimentResult ringkasan satu pemrosesan.
type SentimentResult struct {
	Labeled  int
	Skipped  int
	Counts   map[string]int
	Duration time.Duration
}

func (p *SentimentProcessor) log() *slog.Logger {
	if p.Log == nil {
		return slog.Default()
	}
	return p.Log
}

// checkVRAM mengembalikan ErrVRAMKurang bila VRAM bebas < need + cadangan.
func (p *SentimentProcessor) checkVRAM(ctx context.Context, need int) error {
	if p.FreeVRAM == nil {
		return nil
	}
	free, err := p.FreeVRAM(ctx)
	if err != nil {
		p.log().Warn("cek VRAM gagal, dilanjutkan tanpa cek", "err", err)
		return nil
	}
	if free < need+VRAMReserveMB {
		return fmt.Errorf("%w: bebas %d MB < butuh %d + %d MB", ErrVRAMKurang, free, need, VRAMReserveMB)
	}
	return nil
}

// classifier mengembalikan sesi bersama, membuatnya bila belum ada (dengan cek VRAM + unload Ollama).
func (p *SentimentProcessor) classifier(ctx context.Context) (nlp.Classifier, error) {
	if p.cls != nil {
		return p.cls, p.checkVRAM(ctx, p.NeedBatchMB)
	}
	if p.NewClassifier == nil {
		return nil, errors.New("NewClassifier nil")
	}
	if err := p.checkVRAM(ctx, p.NeedSessionMB); err != nil {
		return nil, err
	}
	if p.BeforeSession != nil {
		p.BeforeSession(ctx)
	}
	start := time.Now()
	c, err := p.NewClassifier(ctx)
	if err != nil {
		return nil, fmt.Errorf("buat classifier sentimen: %w", err)
	}
	p.log().Info("sesi ORT sentimen dibuat", "durasi", time.Since(start).Round(time.Millisecond))
	p.cls = c
	return c, nil
}

// Warm membuat sesi ORT lebih awal (saat worker start) agar label pertama tidak menunggu pemuatan model.
func (p *SentimentProcessor) Warm(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, err := p.classifier(ctx)
	return err
}

// Close menutup sesi ORT (membebaskan VRAM), mis. sebelum job LLM atau saat shutdown.
func (p *SentimentProcessor) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cls == nil {
		return nil
	}
	err := p.cls.Close()
	p.cls = nil
	return err
}

// Process melabeli post args.PostPKs. Idempoten: labels ON CONFLICT DO UPDATE.
func (p *SentimentProcessor) Process(ctx context.Context, args SentimentArgs) (SentimentResult, error) {
	start := time.Now()
	res := SentimentResult{Counts: map[string]int{}}
	if len(args.PostPKs) == 0 {
		return res, nil
	}
	if p.DB == nil {
		return res, errors.New("DB nil")
	}
	rows, err := p.DB.Query(ctx, `SELECT post_pk, COALESCE(title,''), text FROM posts WHERE post_pk = ANY($1) ORDER BY post_pk`, args.PostPKs)
	if err != nil {
		return res, fmt.Errorf("muat teks post: %w", err)
	}
	var pks []int64
	var texts []string
	for rows.Next() {
		var pk int64
		var title, text string
		if err := rows.Scan(&pk, &title, &text); err != nil {
			rows.Close()
			return res, fmt.Errorf("scan teks post: %w", err)
		}
		t := sentimentText(title, text)
		if t == "" {
			continue
		}
		pks = append(pks, pk)
		texts = append(texts, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, fmt.Errorf("baca teks post: %w", err)
	}
	// post terhapus atau tanpa teks tidak dilabeli
	res.Skipped = len(args.PostPKs) - len(pks)
	if len(pks) == 0 {
		return res, nil
	}

	p.mu.Lock()
	cls, err := p.classifier(ctx)
	var labels []nlp.Label
	if err == nil {
		labels, err = cls.ClassifyBatch(texts)
	}
	p.mu.Unlock()
	if err != nil {
		return res, err
	}
	if len(labels) != len(texts) {
		return res, fmt.Errorf("jumlah label %d != teks %d", len(labels), len(texts))
	}
	outPK := make([]int64, 0, len(pks))
	outLabel := make([]string, 0, len(pks))
	outScore := make([]float32, 0, len(pks))
	for i, l := range labels {
		m, ok := MapSentimentLabel(l.Label)
		if !ok {
			p.log().Warn("label sentimen tidak dikenal, dilewati", "post", pks[i], "label", l.Label)
			res.Skipped++
			continue
		}
		outPK = append(outPK, pks[i])
		outLabel = append(outLabel, m)
		outScore = append(outScore, l.Score)
		res.Counts[m]++
	}
	if len(outPK) == 0 {
		return res, nil
	}
	// JOIN posts: post yang terhapus di antara muat & tulis dilewati (bukan galat FK).
	tag, err := p.DB.Exec(ctx, `
INSERT INTO labels (post_pk, task, label, score, model_id, model_version)
SELECT u.pk, $4, u.label, u.score, $5, $6
FROM unnest($1::bigint[], $2::text[], $3::real[]) AS u(pk, label, score)
JOIN posts ON posts.post_pk = u.pk
ON CONFLICT (post_pk, task, model_id, model_version)
DO UPDATE SET label = EXCLUDED.label, score = EXCLUDED.score, created_at = now()`,
		outPK, outLabel, outScore, SentimentTask, SentimentModelID, SentimentModelVersion)
	if err != nil {
		return res, fmt.Errorf("upsert labels sentimen (%d): %w", len(outPK), err)
	}
	res.Labeled = int(tag.RowsAffected())
	if err := NotifyPostUpdates(ctx, p.DB, outPK); err != nil {
		p.log().Warn("notify post_updates sentimen", "err", err)
	}
	res.Duration = time.Since(start)
	return res, nil
}

// GPUStarter diisi oleh build ber-tag gpu (gpu_worker_gpu.go). nil di opini.exe: antrean gpu ditolak.
var GPUStarter func(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, log *slog.Logger) error

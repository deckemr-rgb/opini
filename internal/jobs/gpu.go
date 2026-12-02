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
	"github.com/opini-riset/opini/internal/gpuown"
	"github.com/opini-riset/opini/internal/lang"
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

// enqueueSentiment dipanggil job collect setelah batch upsert sukses. Hanya post yang belum berlabel
// untuk model_version kini (dan belum menunggu di job sentiment yang masih berlaku) yang di-enqueue
// (F/P-3). Galat hanya di-log.
func (d *Deps) enqueueSentiment(ctx context.Context, sid string, pks []int64) {
	todo, err := UnlabeledSentimentFor(ctx, d.DB, pks, multiheadInstalled(d.ModelsDir))
	if err != nil {
		d.Log.Warn("saring post sentimen", "jumlah", len(pks), "err", err)
		return
	}
	if err := EnqueueSentiment(ctx, d.DB, sid, todo, PrioritySession); err != nil {
		d.Log.Warn("enqueue sentimen", "jumlah", len(todo), "err", err)
	}
}

// UnlabeledSentiment menyaring pks: buang post yang bahasanya tidak layak sentimen Indonesia (KONSEP §7,
// lang.SentimentEligibleSQL), yang sudah punya label sentimen untuk model kini, dan yang sudah ada di job
// sentiment tertunda yang belum kedaluwarsa (run varian lain melihat post yang sama). Urutan pks dipertahankan.
// Setara UnlabeledSentimentFor(..., false).
func UnlabeledSentiment(ctx context.Context, db GPUDB, pks []int64) ([]int64, error) {
	return UnlabeledSentimentFor(ctx, db, pks, false)
}

// UnlabeledSentimentFor seperti UnlabeledSentiment. multihead=true (model multihead terpasang): hanya label
// multihead (versi apa pun) yang dihitung, sehingga post lama yang baru berlabel baseline w11wo di-enqueue
// ulang dan mendapat emosi. Tanpa ini status emosi sesi berisi post lama tertahan di "menunggu" selamanya.
// multihead=false: label baseline versi kini atau label multihead versi apa pun dihitung.
func UnlabeledSentimentFor(ctx context.Context, db GPUDB, pks []int64, multihead bool) ([]int64, error) {
	if len(pks) == 0 {
		return nil, nil
	}
	rows, err := db.Query(ctx, `
SELECT u.pk FROM unnest($1::bigint[]) WITH ORDINALITY AS u(pk, ord)
WHERE NOT EXISTS (SELECT 1 FROM posts p WHERE p.post_pk = u.pk AND NOT `+lang.SentimentEligibleSQL+`)
  AND NOT EXISTS (SELECT 1 FROM labels l
                  WHERE l.post_pk = u.pk AND l.task = $2
                    AND ((NOT $8 AND l.model_id = $3 AND l.model_version = $4) OR l.model_id = $7))
  AND NOT EXISTS (SELECT 1 FROM river_job j
                  WHERE j.kind = $5 AND j.state IN ('available','scheduled','retryable','running','pending')
                    AND j.created_at > now() - make_interval(secs => $6)
                    AND j.args->'post_pks' @> to_jsonb(u.pk))
ORDER BY u.ord`, pks, SentimentTask, SentimentModelID, SentimentModelVersion,
		SentimentArgs{}.Kind(), SentimentJobTTL.Seconds(), nlp.MultiheadModelID, multihead)
	if err != nil {
		return nil, fmt.Errorf("saring post belum berlabel: %w", err)
	}
	defer rows.Close()
	out := make([]int64, 0, len(pks))
	for rows.Next() {
		var pk int64
		if err := rows.Scan(&pk); err != nil {
			return nil, fmt.Errorf("scan post belum berlabel: %w", err)
		}
		out = append(out, pk)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("baca post belum berlabel: %w", err)
	}
	return out, nil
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
// Sama dengan gpuown.ErrVRAMKurang (koordinator pemilik GPU) agar errors.Is konsisten.
var ErrVRAMKurang = gpuown.ErrVRAMKurang

// ErrVRAMTakDiketahui: VRAM bebas tidak dapat dibaca (nvidia-smi gagal/timeout/keluaran rusak).
// PROMPT §2.3 mewajibkan menunda bila VRAM tidak cukup — saat tidak diketahui, kita juga menunda
// (fail-closed), dengan batas jumlah snooze (SentimentSnooze) agar job tidak macet selamanya.
var ErrVRAMTakDiketahui = gpuown.ErrVRAMTakDiketahui

// vramSnooze jeda bila VRAM bebas kurang/tidak diketahui.
const vramSnooze = gpuown.VRAMSnooze

// VRAMUnknownMaxSnoozes batas snooze job (metadata River `snoozes`) saat VRAM tidak diketahui
// (±5 menit dengan jeda 10 s). Lewat batas → galat biasa: River memakai jatah attempt + backoff.
const VRAMUnknownMaxSnoozes = gpuown.VRAMUnknownMaxSnoozes

// SentimentSnooze memutuskan penanganan galat Process: (jeda, true) = snooze tanpa memakai attempt.
// snoozes = jumlah snooze job sejauh ini (metadata River). Selain VRAM, galat koordinator pemilik GPU
// (GPU dipegang LLM/whisper → 2–10 s sambil meminta pemilik melepas) juga di-snooze.
func SentimentSnooze(err error, snoozes int) (time.Duration, bool) {
	return gpuown.SnoozeFor(err, snoozes)
}

// SentimentJobTTL umur maksimal job sentiment. Job lebih tua (backlog saat opini-gpu mati)
// diselesaikan tanpa klasifikasi agar sesi yang sedang dibuka tidak antre di belakangnya; post-nya
// tetap tanpa label sehingga dienqueue ulang bila terlihat lagi oleh sesi baru (filter NOT EXISTS).
const SentimentJobTTL = 30 * time.Minute

// SentimentExpired true bila job yang dibuat pada created sudah kedaluwarsa pada now.
func SentimentExpired(created, now time.Time) bool {
	return !created.IsZero() && now.Sub(created) > SentimentJobTTL
}

// VRAMReserveMB cadangan VRAM yang wajib tersisa (CLAUDE.md §3: butuh + 500 MB).
const VRAMReserveMB = gpuown.DefaultReserveMB

// GPUGate koordinator pemilik tunggal GPU (*gpuown.Coordinator; PROMPT §2.3).
type GPUGate interface {
	Acquire(ctx context.Context, r gpuown.Request) (*gpuown.Work, error)
}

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
	// FreeVRAM mengembalikan VRAM bebas (MB). nil = tanpa pengecekan (mis. device CPU);
	// galat = WARN lalu ErrVRAMTakDiketahui (job ditunda, bukan dilanjutkan tanpa cek).
	FreeVRAM func(ctx context.Context) (int, error)
	// NeedSessionMB kebutuhan VRAM untuk membuat sesi (model + arena), NeedBatchMB untuk satu batch
	// saat sesi sudah ada. Pengecekan: bebas ≥ butuh + VRAMReserveMB.
	NeedSessionMB, NeedBatchMB int
	// GPU koordinator pemilik VRAM. nil = tanpa koordinasi (perilaku lama: cek VRAM saja). Bila diisi,
	// setiap batch memegang GPU sebagai encoder dengan priority job (sesi live = 1 mengalahkan batch,
	// LLM, dan whisper); hook Release encoder koordinator wajib memanggil Close.
	GPU GPUGate

	// Slot kunci GPU bersama processor ORT lain di proses yang sama (satu sesi ORT per proses). nil =
	// processor ini satu-satunya pemakai ORT.
	Slot *ORTSlot
	// ModelID/ModelVersion untuk label yang ditulis; kosong = baseline (SentimentModelID/Version).
	// Diisi dari heads.json saat model multihead dipakai (emotion.go).
	ModelID, ModelVersion string

	mu  sync.Mutex
	cls nlp.Classifier
}

// lockGPU mengunci slot GPU (bila ada; menutup sesi pemilik lain) lalu mutex processor.
func (p *SentimentProcessor) lockGPU() func() {
	var unlockSlot func()
	if p.Slot != nil {
		unlockSlot = p.Slot.Acquire(SentimentTask, p.releaseSession)
	}
	p.mu.Lock()
	return func() {
		p.mu.Unlock()
		if unlockSlot != nil {
			unlockSlot()
		}
	}
}

// releaseSession menutup sesi ORT sentimen (dipanggil ORTSlot saat processor lain mengambil GPU).
func (p *SentimentProcessor) releaseSession() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closeLocked()
}

func (p *SentimentProcessor) closeLocked() error {
	if p.cls == nil {
		return nil
	}
	err := p.cls.Close()
	p.cls = nil
	return err
}

// SentimentResult ringkasan satu pemrosesan.
type SentimentResult struct {
	Labeled int
	Skipped int
	Counts  map[string]int
	// Emotions label emosi tertulis (0 bila classifier bukan multihead) + hitungan per label.
	Emotions      int
	EmotionCounts map[string]int
	Duration      time.Duration
}

func (p *SentimentProcessor) log() *slog.Logger {
	if p.Log == nil {
		return slog.Default()
	}
	return p.Log
}

// checkVRAM (PROMPT §2.3): VRAM bebas wajib ≥ need + VRAMReserveMB sebelum sesi/batch. free nil = tanpa
// pengecekan (device CPU). Galat baca = fail-closed (P/K-09): ErrVRAMTakDiketahui, job ditunda.
func checkVRAM(ctx context.Context, free func(context.Context) (int, error), need int, log *slog.Logger, what string) error {
	if free == nil {
		return nil
	}
	mb, err := free(ctx)
	if err != nil {
		log.Warn("cek VRAM gagal, job ditunda", "job", what, "err", err)
		return fmt.Errorf("%w: %w", ErrVRAMTakDiketahui, err)
	}
	if mb < need+VRAMReserveMB {
		return fmt.Errorf("%w: bebas %d MB < butuh %d + %d MB", ErrVRAMKurang, mb, need, VRAMReserveMB)
	}
	return nil
}

// deferForLive memberi sentimen kesempatan memakai slot sebelum operasi lambat.
func (s *ORTSlot) deferForLive(ctx context.Context, owner string) error {
	if s == nil || !s.Coexist || owner == SentimentTask || s.SessionActive == nil {
		return nil
	}
	active, err := s.SessionActive(ctx)
	if err != nil {
		return fmt.Errorf("%w: cek sesi live: %w", gpuown.ErrSesiAktif, err)
	}
	if !active {
		delete(s.deferredSince, owner)
		return nil
	}
	// Saat pencarian beruntun, setiap model mendapat kesempatan paling sedikit
	// sekali per lima menit untuk memuat sesi atau membebaskan VRAM.
	if s.deferredSince == nil {
		s.deferredSince = make(map[string]time.Time)
	}
	if since, ok := s.deferredSince[owner]; !ok {
		s.deferredSince[owner] = time.Now()
	} else if time.Since(since) >= 5*time.Minute {
		delete(s.deferredSince, owner)
		return nil
	}
	return gpuown.ErrSesiAktif
}

// sessionVRAM = checkVRAM; bila VRAM kurang dan slot berbagi sesi (Coexist), pipeline pemilik lain
// ditutup SATU per satu (urutan EvictOrder, sentimen terakhir) sampai VRAM cukup. Dipanggil pemegang
// slot owner.
func sessionVRAM(ctx context.Context, slot *ORTSlot, owner string, free func(context.Context) (int, error), need int, log *slog.Logger, cold bool) error {
	err := checkVRAM(ctx, free, need, log, owner)
	if slot == nil || !slot.Coexist {
		return err
	}
	if (cold && err == nil) || errors.Is(err, ErrVRAMKurang) {
		if wait := slot.deferForLive(ctx, owner); wait != nil {
			return wait
		}
	}
	for errors.Is(err, ErrVRAMKurang) {
		victim := slot.EvictOne(owner)
		if victim == "" {
			break
		}
		log.Info("VRAM kurang: pipeline ORT lain ditutup", "peminta", owner, "ditutup", victim)
		err = checkVRAM(ctx, free, need, log, owner)
	}
	return err
}

// classifier mengembalikan sesi bersama, membuatnya bila belum ada (dengan cek VRAM + unload Ollama).
func (p *SentimentProcessor) classifier(ctx context.Context) (nlp.Classifier, error) {
	if p.cls != nil {
		return p.cls, sessionVRAM(ctx, p.Slot, SentimentTask, p.FreeVRAM, p.NeedBatchMB, p.log(), false)
	}
	if p.NewClassifier == nil {
		return nil, errors.New("NewClassifier nil")
	}
	// unload Ollama DULU, baru cek VRAM: model Ollama yang masih termuat (keep_alive) memakai VRAM
	// yang justru hendak dibebaskan — cek lebih dulu akan menunda job tanpa pernah melepasnya.
	if p.BeforeSession != nil {
		p.BeforeSession(ctx)
	}
	if err := sessionVRAM(ctx, p.Slot, SentimentTask, p.FreeVRAM, p.NeedSessionMB, p.log(), true); err != nil {
		return nil, err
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
	if p.GPU != nil {
		w, err := p.GPU.Acquire(ctx, gpuown.Request{Kind: gpuown.KindEncoder, Priority: gpuown.PriorityBatch, NeedMB: p.NeedSessionMB})
		if err != nil {
			return err
		}
		defer w.End()
	}
	defer p.lockGPU()()
	_, err := p.classifier(ctx)
	return err
}

// Close menutup sesi ORT (membebaskan VRAM), mis. sebelum job LLM atau saat shutdown.
func (p *SentimentProcessor) Close() error {
	p.mu.Lock()
	err := p.closeLocked()
	p.mu.Unlock()
	if p.Slot != nil {
		p.Slot.Forget(SentimentTask)
	}
	return err
}

// Process melabeli post args.PostPKs dengan priority sesi (bawaan InsertOpts). Lihat ProcessPriority.
func (p *SentimentProcessor) Process(ctx context.Context, args SentimentArgs) (SentimentResult, error) {
	return p.ProcessPriority(ctx, args, PrioritySession)
}

// gpuNeedMB kebutuhan VRAM encoder saat GPU diambil alih: sesi ORT baru bila belum ada.
func (p *SentimentProcessor) gpuNeedMB() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cls == nil {
		return p.NeedSessionMB
	}
	return p.NeedBatchMB
}

// ProcessPriority melabeli post args.PostPKs; priority = priority job River (dipakai koordinator GPU).
// Idempoten: labels ON CONFLICT DO UPDATE.
func (p *SentimentProcessor) ProcessPriority(ctx context.Context, args SentimentArgs, priority int) (SentimentResult, error) {
	start := time.Now()
	res := SentimentResult{Counts: map[string]int{}}
	if len(args.PostPKs) == 0 {
		return res, nil
	}
	if p.DB == nil {
		return res, errors.New("DB nil")
	}
	// bahasa dicek ulang saat proses: GlotLID bisa memindahkan post ke bahasa lain setelah job di-enqueue.
	rows, err := p.DB.Query(ctx, `SELECT post_pk, COALESCE(title,''), text FROM posts p
WHERE post_pk = ANY($1) AND `+lang.SentimentEligibleSQL+` ORDER BY post_pk`, args.PostPKs)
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
	// post terhapus, tanpa teks, atau berbahasa non-Indonesia tidak dilabeli
	res.Skipped = len(args.PostPKs) - len(pks)
	if len(pks) == 0 {
		return res, nil
	}

	if p.GPU != nil {
		// pemilik tunggal GPU: ambil (atau pertahankan) VRAM sebagai encoder. JANGAN memegang p.mu di
		// sini — hook Release encoder (Close) dipanggil koordinator dan mengunci p.mu.
		w, err := p.GPU.Acquire(ctx, gpuown.Request{Kind: gpuown.KindEncoder, Priority: priority, NeedMB: p.gpuNeedMB()})
		if err != nil {
			return res, err
		}
		defer w.End()
	}
	unlock := p.lockGPU()
	cls, err := p.classifier(ctx)
	var labels []nlp.Label
	var heads []map[string]nlp.Label
	if err == nil {
		labels, heads, err = classifyAll(cls, texts)
	}
	unlock()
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
		outPK, outLabel, outScore, SentimentTask, p.modelID(), p.modelVersion())
	if err != nil {
		return res, fmt.Errorf("upsert labels sentimen (%d): %w", len(outPK), err)
	}
	res.Labeled = int(tag.RowsAffected())
	if heads != nil {
		if res.Emotions, res.EmotionCounts, err = p.upsertEmotion(ctx, pks, heads); err != nil {
			return res, err
		}
	}
	if err := NotifyPostUpdates(ctx, p.DB, outPK); err != nil {
		p.log().Warn("notify post_updates sentimen", "err", err)
	}
	res.Duration = time.Since(start)
	return res, nil
}

// GPUStarter diisi oleh build ber-tag gpu (gpu_worker_gpu.go). nil di opini.exe: antrean gpu ditolak.
var GPUStarter func(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, log *slog.Logger) error

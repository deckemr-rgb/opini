package jobs

// Antrean `transcript` (M3, KONSEP §7 langkah 7, PROMPT §6 M3 "Transkrip: subtitle dulu, baru
// whisper-server"). Dikonsumsi opini.exe (native Windows: yt-dlp, ffmpeg, whisper-server.exe), MaxWorkers 1.
//
// Alur satu job (satu post video YouTube/TikTok):
//  1. Ada sesi pencarian aktif → snooze 60 s (prioritas sesi, PROMPT §5.4).
//  2. yt-dlp --skip-download: info.json + subtitle Indonesia (manual, lalu caption otomatis bahasa asli).
//     Ada → simpan (subtitle_manual / subtitle_auto). Selesai.
//  3. Tidak ada: durasi > batas (OPINI_TRANSCRIPT_MAX_MIN, default 20 menit) → 'terlalu_panjang'.
//     Selain itu status 'perlu_whisper' dicatat (percobaan berikut tidak mem-probe ulang).
//  4. Gerbang GPU (§2.3, ADR-M3-transkrip-gpu): antrean gpu (ONNX/LLM) sedang berisi job → snooze 30 s;
//     whisper-server belum hidup dan VRAM bebas < butuh + 500 MB → snooze 10 s.
//  5. Audio saja (yt-dlp -x → ffmpeg WAV 16 kHz mono di E:\opini-data\tmp\transkrip\..., dihapus setelahnya),
//     whisper-server dinyalakan sesuai permintaan oleh media.WhisperManager, /inference, lalu server
//     dilepas: dimatikan segera bila antrean gpu menunggu, selain itu setelah menganggur (default 60 s).
//  6. Simpan: post anak '<id>#transkrip' (text_origin subtitle|transcript → FTS, MinHash, geoparse),
//     media.transcript_post_pk, baris transcripts (sumber, bahasa, model, versi), notify post_updates
//     untuk video, dan job sentimen (antrean gpu, priority 3) untuk post transkrip.
//
// Idempoten: status final di transcripts ('ok','terlalu_panjang','tidak_tersedia','kosong','gagal')
// membuat job berikutnya langsung selesai; post transkrip di-upsert ON CONFLICT (platform, native_id).

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/collect/youtube"
	"github.com/opini-riset/opini/internal/config"
	"github.com/opini-riset/opini/internal/gpuown"
	"github.com/opini-riset/opini/internal/ingest"
	"github.com/opini-riset/opini/internal/media"
)

// QueueTranscript antrean transkrip (opini.exe, MaxWorkers 1: satu yt-dlp/whisper sekaligus).
const QueueTranscript = "transcript"

// Model & versi whisper bawaan (BENCH M0b(4), VERSIONS.md).
const (
	DefaultWhisperModel   = "ggml-large-v3-turbo-q5_0.bin"
	DefaultWhisperVersion = "whisper.cpp v1.9.2; HF ggerganov/whisper.cpp@5359861c739e955e79d9a303bcbc70fb988958b1"
	// ModelYouTubeASR nilai transcripts.model untuk caption otomatis YouTube/TikTok.
	ModelYouTubeASR = "youtube-asr"
	// TranscriptPriority prioritas job transkrip (paling rendah; pengayaan latar).
	TranscriptPriority = 4
	// TranscriptSentimentPriority prioritas job sentimen untuk post transkrip (survei, bukan sesi live).
	TranscriptSentimentPriority = 3
	// TranscriptNativeSuffix akhiran native_id post transkrip.
	TranscriptNativeSuffix = "#transkrip"
)

// Jeda snooze job transkrip.
const (
	transcriptSessionSnooze = 60 * time.Second // PROMPT §5.4: whisper di-snooze 60 s saat sesi aktif
	transcriptGPUBusySnooze = 30 * time.Second
	transcriptTimeout       = 30 * time.Minute
)

// TranscriptArgs mentranskripsi satu post video.
type TranscriptArgs struct {
	PostPK int64 `json:"post_pk"`
}

func (TranscriptArgs) Kind() string { return "transcript" }

// InsertOpts: antrean transcript, priority 4, unik per post (job ganda dari run varian lain diabaikan).
func (TranscriptArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueTranscript, MaxAttempts: 3, Priority: TranscriptPriority,
		UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// TranscriptEnabled false bila OPINI_TRANSCRIPT=0 (job transkrip tidak di-enqueue otomatis).
func TranscriptEnabled() bool { return strings.TrimSpace(os.Getenv("OPINI_TRANSCRIPT")) != "0" }

// transcribable: kanal video yang ditranskripsi.
func transcribable(platform string) bool {
	return platform == collect.YouTube || platform == collect.TikTok
}

// Fetcher sumber subtitle/audio (media.Fetcher; diganti di test).
type Fetcher interface {
	Probe(ctx context.Context, url, dir string) (media.Info, media.Subtitle, bool, error)
	DownloadAudio(ctx context.Context, url, dir string, maxSec int) (string, error)
}

// AudioTranscriber satu klien whisper yang sudah siap.
type AudioTranscriber interface {
	Transcribe(ctx context.Context, wavPath string) (media.WhisperResult, error)
}

// WhisperPool pengelola whisper-server (media.WhisperManager lewat ManagedWhisper).
type WhisperPool interface {
	Running() bool
	Acquire(ctx context.Context) (AudioTranscriber, func(stopNow bool), error)
	Stop()
}

// ManagedWhisper membungkus media.WhisperManager sebagai WhisperPool.
type ManagedWhisper struct{ M *media.WhisperManager }

func (w ManagedWhisper) Running() bool { return w.M.Running() }
func (w ManagedWhisper) Stop()         { w.M.Stop() }
func (w ManagedWhisper) Acquire(ctx context.Context) (AudioTranscriber, func(bool), error) {
	c, rel, err := w.M.Acquire(ctx)
	if err != nil {
		return nil, nil, err
	}
	return c, rel, nil
}

// Transcriber logika job transkrip.
type Transcriber struct {
	DB      *pgxpool.Pool
	Log     *slog.Logger
	Fetch   Fetcher
	Whisper WhisperPool
	// FreeVRAM VRAM bebas (MB) di host; nil = tanpa cek.
	FreeVRAM func(ctx context.Context) (int, error)
	// VRAMNeedMB kebutuhan whisper-server (turbo q5_0 +0,9–1,1 GB di BENCH M0b(4)).
	VRAMNeedMB int
	// MaxDuration batas durasi video untuk jalur whisper (subtitle tidak dibatasi).
	MaxDuration time.Duration
	// WorkDir folder kerja (E:\opini-data\tmp\transkrip); subfolder per job dihapus setelahnya.
	WorkDir                  string
	WhisperModel, WhisperVer string
	WhisperLang              string
	SentimentPriority        int
	// GPU koordinator pemilik tunggal VRAM (ADR pemilik GPU): whisper-server mengambil GPU sebagai
	// KindWhisper sebelum dinyalakan, transkripsi dibatalkan bila direbut encoder/sesi live, dan hook
	// Release whisper mematikan server. nil = gerbang antrean/VRAM saja (perilaku awal M3).
	GPU                        GPUGate
	skipSentiment, skipSession bool // test
}

func (t *Transcriber) log() *slog.Logger {
	if t.Log == nil {
		return slog.Default()
	}
	return t.Log
}

// snoozeErr meminta job ditunda tanpa memakai jatah attempt.
type snoozeErr struct {
	d      time.Duration
	reason string
}

func (e *snoozeErr) Error() string { return "ditunda " + e.d.String() + ": " + e.reason }

// AsSnooze mengembalikan jeda bila err adalah permintaan snooze.
func AsSnooze(err error) (time.Duration, bool) {
	var s *snoozeErr
	if errors.As(err, &s) {
		return s.d, true
	}
	return 0, false
}

// TranscriptOutcome ringkasan pemrosesan (status akhir & sumber).
type TranscriptOutcome struct {
	Status, Source string
	TranscriptPK   int64
	Chars          int
}

type videoRow struct {
	pk         int64
	platform   string
	nativeID   string
	url        string
	durationS  int
	status     string
	statusDurS int
}

func (t *Transcriber) loadVideo(ctx context.Context, pk int64) (videoRow, error) {
	var v videoRow
	var dur, tdur *int
	var st *string
	err := t.DB.QueryRow(ctx, `
SELECT p.post_pk, p.platform, p.native_id, p.source_url, p.duration_s, tr.status, tr.duration_s
FROM posts p LEFT JOIN transcripts tr ON tr.post_pk = p.post_pk
WHERE p.post_pk = $1`, pk).Scan(&v.pk, &v.platform, &v.nativeID, &v.url, &dur, &st, &tdur)
	if err != nil {
		return v, err
	}
	if dur != nil {
		v.durationS = *dur
	}
	if st != nil {
		v.status = *st
	}
	if tdur != nil {
		v.statusDurS = *tdur
	}
	return v, nil
}

// finalStatus status transkrip yang tidak dikerjakan ulang.
func finalStatus(s string) bool {
	switch s {
	case "ok", "terlalu_panjang", "tidak_tersedia", "kosong", "gagal":
		return true
	}
	return false
}

// sessionActive true bila ada sesi pencarian yang sedang berjalan (bukan sisa macet > 30 menit).
func sessionActive(ctx context.Context, db *pgxpool.Pool) (bool, error) {
	var b bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM search_sessions
		WHERE status = 'berjalan' AND created_at > now() - interval '30 minutes')`).Scan(&b)
	if err != nil {
		return false, fmt.Errorf("cek sesi aktif: %w", err)
	}
	return b, nil
}

// gpuQueueBusy true bila antrean gpu (ONNX/LLM milik opini-gpu) berisi job siap/berjalan.
func gpuQueueBusy(ctx context.Context, db *pgxpool.Pool) (bool, error) {
	var b bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM river_job
		WHERE queue = $1 AND state IN ('available','running') AND scheduled_at <= now())`, QueueGPU).Scan(&b)
	if err != nil {
		return false, fmt.Errorf("cek antrean gpu: %w", err)
	}
	return b, nil
}

// Process mengerjakan satu job. snoozes = jumlah snooze job sejauh ini (metadata River).
func (t *Transcriber) Process(ctx context.Context, pk int64, snoozes int) (TranscriptOutcome, error) {
	var out TranscriptOutcome
	v, err := t.loadVideo(ctx, pk)
	if errors.Is(err, pgx.ErrNoRows) {
		out.Status = "post_hilang"
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("muat post %d: %w", pk, err)
	}
	if !transcribable(v.platform) || strings.HasSuffix(v.nativeID, TranscriptNativeSuffix) {
		out.Status = "bukan_video"
		return out, nil
	}
	if finalStatus(v.status) {
		out.Status = v.status
		return out, nil
	}
	if !t.skipSession {
		if busy, err := sessionActive(ctx, t.DB); err != nil {
			return out, err
		} else if busy {
			return out, &snoozeErr{transcriptSessionSnooze, "sesi pencarian aktif"}
		}
	}
	if t.WorkDir != "" {
		// <tmp>\transkrip belum tentu ada: config tidak membuatnya (hanya CLI `transkrip uji` yang membuat).
		if err := os.MkdirAll(t.WorkDir, 0o755); err != nil {
			return out, fmt.Errorf("buat folder kerja: %w", err)
		}
	}
	dir, err := os.MkdirTemp(t.WorkDir, "v"+strconv.FormatInt(pk, 10)+"-")
	if err != nil {
		return out, fmt.Errorf("buat folder kerja: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			t.log().Warn("hapus folder kerja transkrip", "dir", dir, "err", err)
		}
	}()

	durS := v.statusDurS
	if v.status != "perlu_whisper" {
		info, sub, ok, err := t.Fetch.Probe(ctx, v.url, dir)
		if errors.Is(err, media.ErrUnavailable) {
			return t.finish(ctx, pk, "tidak_tersedia", err.Error(), v.durationS)
		}
		if err != nil {
			return out, err
		}
		if info.Live() {
			return t.finish(ctx, pk, "tidak_tersedia", "siaran langsung", v.durationS)
		}
		durS = int(info.Duration + 0.5)
		if durS <= 0 {
			durS = v.durationS
		}
		if ok {
			text, err := readVTT(sub.Path)
			if err != nil {
				t.log().Warn("subtitle tidak terbaca, coba whisper", "post", pk, "err", err)
			} else if text != "" {
				model := ""
				if sub.Source == media.SourceSubtitleAuto {
					model = ModelYouTubeASR
				}
				return t.save(ctx, pk, transcriptDoc{source: sub.Source, lang: langCode(sub.Lang), model: model,
					text: text, durS: durS})
			}
		}
		if t.MaxDuration > 0 && durS > int(t.MaxDuration.Seconds()) {
			return t.finish(ctx, pk, "terlalu_panjang",
				fmt.Sprintf("durasi %d s > batas %d s, tanpa subtitle", durS, int(t.MaxDuration.Seconds())), durS)
		}
		if durS <= 0 {
			return t.finish(ctx, pk, "tidak_tersedia", "durasi video tidak diketahui", 0)
		}
		if _, err := t.DB.Exec(ctx, `
INSERT INTO transcripts (post_pk, status, duration_s) VALUES ($1, 'perlu_whisper', $2)
ON CONFLICT (post_pk) DO UPDATE SET status = 'perlu_whisper', duration_s = EXCLUDED.duration_s, updated_at = now()`,
			pk, durS); err != nil {
			return out, fmt.Errorf("catat perlu_whisper: %w", err)
		}
	}
	if err := t.gpuGate(ctx, snoozes); err != nil {
		return out, err
	}
	maxS := 0
	if t.MaxDuration > 0 {
		maxS = int(t.MaxDuration.Seconds())
	}
	wav, err := t.Fetch.DownloadAudio(ctx, v.url, dir, maxS)
	if errors.Is(err, media.ErrUnavailable) {
		return t.finish(ctx, pk, "tidak_tersedia", err.Error(), durS)
	}
	if err != nil {
		return out, err
	}
	// Unduh audio bisa memakan menit: periksa ulang gerbang sesi & GPU tepat sebelum whisper-server
	// dinyalakan (§2.3 "cek VRAM sebelum setiap batch"), agar whisper tidak dinyalakan di atas job
	// ONNX/LLM atau sesi pencarian yang mulai selama unduhan.
	if !t.skipSession {
		if busy, err := sessionActive(ctx, t.DB); err != nil {
			return out, err
		} else if busy {
			return out, &snoozeErr{transcriptSessionSnooze, "sesi pencarian aktif"}
		}
	}
	if err := t.gpuGate(ctx, snoozes); err != nil {
		return out, err
	}
	tctx := ctx
	if t.GPU != nil {
		need := t.VRAMNeedMB
		if t.Whisper.Running() {
			need = 0
		}
		w, err := t.GPU.Acquire(ctx, gpuown.Request{Kind: gpuown.KindWhisper, Priority: TranscriptPriority, NeedMB: need})
		if err != nil {
			if d, ok := gpuown.SnoozeFor(err, snoozes); ok {
				return out, &snoozeErr{d, err.Error()}
			}
			return out, err
		}
		defer w.End()
		var cancel context.CancelFunc
		tctx, cancel = w.Context(ctx)
		defer cancel()
	}
	cl, release, err := t.Whisper.Acquire(tctx)
	if errors.Is(err, media.ErrWhisperMissing) {
		return t.finish(ctx, pk, "gagal", err.Error(), durS)
	}
	if err != nil {
		return out, err
	}
	start := time.Now()
	res, err := cl.Transcribe(tctx, wav)
	// antrean gpu menunggu → kembalikan VRAM segera (§2.3); galat cek = matikan juga (aman).
	busy, berr := gpuQueueBusy(context.WithoutCancel(ctx), t.DB)
	preempted := tctx.Err() != nil && ctx.Err() == nil
	release(busy || berr != nil || preempted)
	if preempted {
		// direbut pemakai GPU yang lebih berhak (sesi live/encoder): ulangi nanti tanpa memakai attempt.
		return out, &snoozeErr{transcriptGPUBusySnooze, "whisper direbut pemakai GPU lain"}
	}
	if err != nil {
		return out, err
	}
	_ = os.Remove(wav)
	t.log().Info("whisper selesai", "post", pk, "audio_s", durS, "ms", time.Since(start).Milliseconds(),
		"bahasa", res.Language)
	if strings.TrimSpace(res.Text) == "" {
		return t.finish(ctx, pk, "kosong", "whisper tidak menghasilkan teks", durS)
	}
	lang := langCode(res.Language)
	if lang == "" {
		lang = langCode(t.WhisperLang)
	}
	return t.save(ctx, pk, transcriptDoc{source: media.SourceWhisper, lang: lang, model: t.WhisperModel,
		version: t.WhisperVer, text: res.Text, durS: durS})
}

// gpuGate menunda jalur whisper bila antrean gpu sibuk atau VRAM tidak cukup (§2.3).
func (t *Transcriber) gpuGate(ctx context.Context, snoozes int) error {
	busy, err := gpuQueueBusy(ctx, t.DB)
	if err != nil {
		return err
	}
	if busy {
		return &snoozeErr{transcriptGPUBusySnooze, "antrean gpu berisi job"}
	}
	// dengan koordinator, VRAM dicek koordinator SETELAH pemilik lama melepas (sesi ORT yang lengket
	// baru dilepas bila whisper terdaftar menunggu) — cek di sini akan menunda whisper selamanya.
	if t.FreeVRAM == nil || t.Whisper.Running() || t.GPU != nil {
		return nil
	}
	free, err := t.FreeVRAM(ctx)
	if err != nil {
		if snoozes < VRAMUnknownMaxSnoozes {
			return &snoozeErr{vramSnooze, "VRAM bebas tidak diketahui: " + err.Error()}
		}
		return fmt.Errorf("%w: %w", ErrVRAMTakDiketahui, err)
	}
	if free < t.VRAMNeedMB+VRAMReserveMB {
		return &snoozeErr{vramSnooze, fmt.Sprintf("VRAM bebas %d MB < %d + %d MB", free, t.VRAMNeedMB, VRAMReserveMB)}
	}
	return nil
}

func readVTT(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return media.ParseVTT(f)
}

// whisperLangNames nama bahasa dari whisper-server (verbose_json "language": "indonesian") → kode ISO.
var whisperLangNames = map[string]string{
	"indonesian": "id", "english": "en", "malay": "ms", "javanese": "jv", "sundanese": "su",
	"arabic": "ar", "chinese": "zh", "japanese": "ja", "korean": "ko",
}

// langCode "id-orig"/"ind-ID"/"in"/"indonesian" → "id"; kode lain dipotong ke bagian utama; nama bahasa
// yang tidak dikenal → "" (pemanggil memakai bahasa yang dikonfigurasi).
func langCode(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || s == "auto" {
		return ""
	}
	if c, ok := whisperLangNames[s]; ok {
		return c
	}
	if media.IsIndo(s) {
		return "id"
	}
	l, _, _ := strings.Cut(s, "-")
	if len(l) > 3 {
		return ""
	}
	return l
}

// finish mencatat status non-ok (final) tanpa post transkrip.
func (t *Transcriber) finish(ctx context.Context, pk int64, status, msg string, durS int) (TranscriptOutcome, error) {
	var dur any
	if durS > 0 {
		dur = durS
	}
	if len(msg) > 500 {
		msg = msg[:500]
	}
	if _, err := t.DB.Exec(ctx, `
INSERT INTO transcripts (post_pk, status, error, duration_s) VALUES ($1, $2, $3, $4)
ON CONFLICT (post_pk) DO UPDATE SET status = EXCLUDED.status, error = EXCLUDED.error,
  duration_s = COALESCE(EXCLUDED.duration_s, transcripts.duration_s), updated_at = now()`,
		pk, status, msg, dur); err != nil {
		return TranscriptOutcome{}, fmt.Errorf("catat status transkrip %s: %w", status, err)
	}
	t.log().Info("transkrip tidak dibuat", "post", pk, "status", status, "alasan", msg)
	return TranscriptOutcome{Status: status}, nil
}

type transcriptDoc struct {
	source, lang, model, version, text string
	durS                               int
}

// save menulis post transkrip + media + transcripts dalam satu transaksi, lalu notify & sentimen.
func (t *Transcriber) save(ctx context.Context, pk int64, d transcriptDoc) (TranscriptOutcome, error) {
	text := media.LimitRunes(strings.TrimSpace(d.text), media.MaxTranscriptRunes)
	origin := "subtitle"
	if d.source == media.SourceWhisper {
		origin = "transcript"
	}
	norm := ingest.NormalizeText(text)
	var ch []byte
	var mh []int64
	if norm != "" {
		h := sha256.Sum256([]byte(norm))
		ch, mh = h[:], ingest.Signature(norm)
	}
	var dur any
	if d.durS > 0 {
		dur = d.durS
	}
	tx, err := t.DB.Begin(ctx)
	if err != nil {
		return TranscriptOutcome{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	var tpk int64
	err = tx.QueryRow(ctx, `
INSERT INTO posts (platform, native_id, source_url, url_public, canonical_url, url_resolved, author_pk, outlet,
  title, text, text_norm, text_origin, lang, created_at, created_at_precision, parent_pk, thread_root_pk,
  content_hash, minhash, duration_s, collector)
SELECT v.platform, v.native_id || $8, v.source_url, v.url_public, v.canonical_url, v.url_resolved, v.author_pk, v.outlet,
  v.title, $2, $3, $4, NULLIF($5, ''), v.created_at, v.created_at_precision, v.post_pk, COALESCE(v.thread_root_pk, v.post_pk),
  $6, $7, v.duration_s, 'transkrip:' || $9
FROM posts v WHERE v.post_pk = $1
ON CONFLICT (platform, native_id) DO UPDATE SET
  text = EXCLUDED.text, text_norm = EXCLUDED.text_norm, text_origin = EXCLUDED.text_origin,
  lang = COALESCE(EXCLUDED.lang, posts.lang), content_hash = EXCLUDED.content_hash, minhash = EXCLUDED.minhash,
  title = EXCLUDED.title, collector = EXCLUDED.collector
RETURNING post_pk`, pk, text, norm, origin, d.lang, ch, mh, TranscriptNativeSuffix, d.source).Scan(&tpk)
	if errors.Is(err, pgx.ErrNoRows) {
		return TranscriptOutcome{Status: "post_hilang"}, nil
	}
	if err != nil {
		return TranscriptOutcome{}, fmt.Errorf("upsert post transkrip %d: %w", pk, err)
	}
	th := sha256.Sum256([]byte(text))
	if _, err := tx.Exec(ctx, `INSERT INTO post_versions (post_pk, text_hash, text) VALUES ($1,$2,$3)
		ON CONFLICT (post_pk, text_hash) DO NOTHING`, tpk, th[:], text); err != nil {
		return TranscriptOutcome{}, fmt.Errorf("post_versions transkrip: %w", err)
	}
	if err := ingest.RefreshRegions(ctx, tx, tpk); err != nil {
		return TranscriptOutcome{}, err
	}
	tag, err := tx.Exec(ctx, `UPDATE media SET transcript_post_pk = $2 WHERE post_pk = $1 AND type IN ('video','audio')`, pk, tpk)
	if err != nil {
		return TranscriptOutcome{}, fmt.Errorf("update media transkrip: %w", err)
	}
	if tag.RowsAffected() == 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO media (post_pk, type, url_private, transcript_post_pk)
			SELECT post_pk, 'video', source_url, $2 FROM posts WHERE post_pk = $1`, pk, tpk); err != nil {
			return TranscriptOutcome{}, fmt.Errorf("insert media transkrip: %w", err)
		}
	}
	nchars := len([]rune(text))
	if _, err := tx.Exec(ctx, `
INSERT INTO transcripts (post_pk, transcript_post_pk, status, source, lang, model, model_version, duration_s, chars, error)
VALUES ($1, $2, 'ok', $3, NULLIF($4, ''), $5, $6, $7, $8, NULL)
ON CONFLICT (post_pk) DO UPDATE SET transcript_post_pk = EXCLUDED.transcript_post_pk, status = 'ok',
  source = EXCLUDED.source, lang = EXCLUDED.lang, model = EXCLUDED.model, model_version = EXCLUDED.model_version,
  duration_s = COALESCE(EXCLUDED.duration_s, transcripts.duration_s), chars = EXCLUDED.chars, error = NULL,
  updated_at = now()`, pk, tpk, d.source, d.lang, d.model, d.version, dur, nchars); err != nil {
		return TranscriptOutcome{}, fmt.Errorf("upsert transcripts: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return TranscriptOutcome{}, fmt.Errorf("commit transkrip: %w", err)
	}
	if err := NotifyPostUpdates(ctx, t.DB, []int64{pk, tpk}); err != nil {
		t.log().Warn("notify post_updates transkrip", "err", err)
	}
	if !t.skipSentiment {
		todo, err := UnlabeledSentiment(ctx, t.DB, []int64{tpk})
		if err == nil {
			err = EnqueueSentiment(ctx, t.DB, "", todo, t.SentimentPriority)
		}
		if err != nil {
			t.log().Warn("enqueue sentimen transkrip", "post", tpk, "err", err)
		}
	}
	t.log().Info("transkrip disimpan", "post", pk, "transkrip", tpk, "sumber", d.source, "bahasa", d.lang,
		"karakter", nchars)
	return TranscriptOutcome{Status: "ok", Source: d.source, TranscriptPK: tpk, Chars: nchars}, nil
}

// Close mematikan whisper-server bila masih hidup.
func (t *Transcriber) Close() {
	if t != nil && t.Whisper != nil {
		t.Whisper.Stop()
	}
}

// ---- worker River ----

type transcriptWorker struct {
	river.WorkerDefaults[TranscriptArgs]
	d *Deps
}

func (w *transcriptWorker) Timeout(*river.Job[TranscriptArgs]) time.Duration {
	return transcriptTimeout
}

// metaSnoozes jumlah snooze job dari metadata River (`snoozes`).
func metaSnoozes(meta []byte) int {
	var m struct {
		Snoozes int `json:"snoozes"`
	}
	_ = json.Unmarshal(meta, &m)
	return m.Snoozes
}

func (w *transcriptWorker) Work(ctx context.Context, job *river.Job[TranscriptArgs]) error {
	t := w.d.Transcriber
	if t == nil {
		return river.JobCancel(errors.New("transkrip tidak dikonfigurasi"))
	}
	res, err := t.Process(ctx, job.Args.PostPK, metaSnoozes(job.Metadata))
	if d, ok := AsSnooze(err); ok {
		w.d.Log.Debug("transkrip ditunda", "job", job.ID, "post", job.Args.PostPK, "alasan", err)
		return river.JobSnooze(d)
	}
	if err != nil {
		if job.Attempt >= job.MaxAttempts {
			if _, ferr := t.finish(context.WithoutCancel(ctx), job.Args.PostPK, "gagal", err.Error(), 0); ferr != nil {
				w.d.Log.Warn("catat transkrip gagal", "post", job.Args.PostPK, "err", ferr)
			}
		}
		return fmt.Errorf("transkrip post %d: %w", job.Args.PostPK, err)
	}
	w.d.Log.Debug("job transkrip selesai", "job", job.ID, "post", job.Args.PostPK, "status", res.Status,
		"sumber", res.Source)
	return nil
}

// ---- konfigurasi ----

func envPositive(k string, def int) int {
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv(k))); err == nil && v > 0 {
		return v
	}
	return def
}

func envOr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

// resolveFFmpeg: env OPINI_FFMPEG → PATH → "ffmpeg".
func resolveFFmpeg() string {
	if p := strings.TrimSpace(os.Getenv("OPINI_FFMPEG")); p != "" {
		return p
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p
	}
	return "ffmpeg"
}

// NewTranscriber menyusun Transcriber dari konfigurasi + env:
//
//	OPINI_TRANSCRIPT_MAX_MIN (20)  batas durasi video jalur whisper
//	OPINI_WHISPER_EXE              default <data>\tools\whisper\v1.9.2\cublas-12.4.0\Release\whisper-server.exe
//	OPINI_WHISPER_MODEL            default <models>\whisper\ggml-large-v3-turbo-q5_0.bin
//	OPINI_WHISPER_MODEL_VERSION    versi tercatat (default DefaultWhisperVersion)
//	OPINI_WHISPER_LANG (id)        bahasa whisper; "auto" = deteksi
//	OPINI_WHISPER_IDLE_S (60)      server dimatikan setelah menganggur
//	OPINI_WHISPER_NEED_MB (1300)   kebutuhan VRAM whisper-server
//	OPINI_FFMPEG, OPINI_YTDLP      lokasi biner
func NewTranscriber(cfg *config.Config, pool *pgxpool.Pool, log *slog.Logger) *Transcriber {
	work := filepath.Join(cfg.TmpDir, "transkrip")
	model := envOr("OPINI_WHISPER_MODEL", filepath.Join(cfg.ModelsDir, "whisper", DefaultWhisperModel))
	lang := envOr("OPINI_WHISPER_LANG", "id")
	if strings.EqualFold(lang, "auto") {
		lang = "auto"
	}
	mgr := &media.WhisperManager{
		Exe:      envOr("OPINI_WHISPER_EXE", filepath.Join(cfg.DataDir, `tools\whisper\v1.9.2\cublas-12.4.0\Release\whisper-server.exe`)),
		Model:    model,
		Lang:     lang,
		IdleStop: time.Duration(envPositive("OPINI_WHISPER_IDLE_S", 60)) * time.Second,
		LogPath:  filepath.Join(cfg.LogDir, "whisper-server.log"),
		Log:      log,
	}
	return &Transcriber{
		DB:  pool,
		Log: log,
		Fetch: &media.Fetcher{YtDlp: youtube.ResolveBin(), FFmpeg: resolveFFmpeg(), TempDir: cfg.TmpDir,
			ProbeTimeout: 2 * time.Minute, AudioTimeout: 15 * time.Minute},
		Whisper:           ManagedWhisper{M: mgr},
		FreeVRAM:          smiFreeMB,
		VRAMNeedMB:        envPositive("OPINI_WHISPER_NEED_MB", 1300),
		MaxDuration:       time.Duration(envPositive("OPINI_TRANSCRIPT_MAX_MIN", 20)) * time.Minute,
		WorkDir:           work,
		WhisperModel:      filepath.Base(model),
		WhisperVer:        envOr("OPINI_WHISPER_MODEL_VERSION", DefaultWhisperVersion),
		WhisperLang:       lang,
		SentimentPriority: TranscriptSentimentPriority,
	}
}

// NewHostGPUOwner merakit koordinator pemilik GPU untuk opini.exe (whisper-server) dan memasangnya ke t:
// hook Release whisper mematikan whisper-server. nil tanpa galat bila t nil atau tabel lease belum
// dimigrasi (gerbang lama tetap berlaku). Pemanggil menjalankan Run dan Close.
func NewHostGPUOwner(ctx context.Context, pool *pgxpool.Pool, t *Transcriber, log *slog.Logger) (*gpuown.Coordinator, error) {
	if t == nil || pool == nil {
		return nil, nil
	}
	if log == nil {
		log = slog.Default()
	}
	ok, err := gpuown.Ready(ctx, pool)
	if err != nil {
		return nil, err
	}
	if !ok {
		log.Warn("tabel gpu_lease belum ada; koordinator pemilik GPU opini.exe nonaktif")
		return nil, nil
	}
	c := &gpuown.Coordinator{
		DB:       pool,
		Instance: gpuown.InstanceID("opini.exe"),
		Log:      log,
		Probe:    gpuown.NvidiaSMI,
		BudgetMB: gpuown.BudgetFromEnv(),
		Release: map[gpuown.Kind]gpuown.Hook{gpuown.KindWhisper: func(context.Context) error {
			if t.Whisper != nil {
				t.Whisper.Stop()
			}
			return nil
		}},
	}
	t.GPU = c
	return c, nil
}

// smiFreeMB VRAM bebas GPU 0 di host lewat nvidia-smi.
func smiFreeMB(ctx context.Context) (int, error) {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "nvidia-smi", "--query-gpu=memory.free", "--format=csv,noheader,nounits", "-i", "0").Output()
	if err != nil {
		return 0, fmt.Errorf("nvidia-smi: %w", err)
	}
	return parseSMIFree(out)
}

func parseSMIFree(out []byte) (int, error) {
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	n, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		return 0, fmt.Errorf("parse nvidia-smi %q: %w", line, err)
	}
	return n, nil
}

// EnqueueTranscripts meng-insert job transkrip untuk pks (insert-only, dipakai CLI/backfill).
func EnqueueTranscripts(ctx context.Context, pool *pgxpool.Pool, pks []int64) (int, error) {
	if len(pks) == 0 {
		return 0, nil
	}
	c, err := gpuInserter(pool)
	if err != nil {
		return 0, err
	}
	params := make([]river.InsertManyParams, 0, len(pks))
	for _, pk := range pks {
		params = append(params, river.InsertManyParams{Args: TranscriptArgs{PostPK: pk}})
	}
	res, err := c.InsertMany(ctx, params)
	if err != nil {
		return 0, fmt.Errorf("insert job transkrip (%d): %w", len(pks), err)
	}
	n := 0
	for _, r := range res {
		if !r.UniqueSkippedAsDuplicate {
			n++
		}
	}
	return n, nil
}

// PendingTranscriptPosts post video (YouTube/TikTok, bukan post transkrip) yang belum punya baris
// transcripts final, terbaru dulu.
func PendingTranscriptPosts(ctx context.Context, pool *pgxpool.Pool, limit int) ([]int64, error) {
	rows, err := pool.Query(ctx, `
SELECT p.post_pk FROM posts p LEFT JOIN transcripts tr ON tr.post_pk = p.post_pk
WHERE p.platform IN ('youtube','tiktok') AND p.native_id NOT LIKE '%' || $2
  AND p.availability = 'active' AND (tr.post_pk IS NULL OR tr.status = 'perlu_whisper')
ORDER BY p.first_collected_at DESC LIMIT $1`, limit, TranscriptNativeSuffix)
	if err != nil {
		return nil, fmt.Errorf("cari post tanpa transkrip: %w", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var pk int64
		if err := rows.Scan(&pk); err != nil {
			return nil, err
		}
		out = append(out, pk)
	}
	return out, rows.Err()
}

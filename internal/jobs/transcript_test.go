package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/opini-riset/opini/internal/gpuown"
	"github.com/opini-riset/opini/internal/media"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

// ytTiruan meniru yt-dlp + ffmpeg untuk media.Fetcher: probe menulis info.json + subtitle fixture,
// unduh audio menulis berkas a.opus, ffmpeg menulis WAV.
type ytTiruan struct {
	mu      sync.Mutex
	info    map[string]any
	subs    map[string]string // kode bahasa → path fixture VTT
	stderr  string
	probes  int
	audios  int
	ffmpegs int
	// onAudio (opsional) dipanggil saat audio "diunduh" (meniru kejadian selama unduhan).
	onAudio func()
}

func (y *ytTiruan) run(_ context.Context, bin string, args, _ []string) ([]byte, []byte, error) {
	y.mu.Lock()
	defer y.mu.Unlock()
	if strings.Contains(bin, "ffmpeg") {
		y.ffmpegs++
		return nil, nil, os.WriteFile(args[len(args)-1], append([]byte("RIFF"), make([]byte, 64)...), 0o644)
	}
	if y.stderr != "" {
		return nil, []byte(y.stderr), errors.New("exit status 1")
	}
	dir := filepath.Dir(args[slices.Index(args, "-o")+1])
	if slices.Contains(args, "--skip-download") {
		y.probes++
		b, _ := json.Marshal(y.info)
		if err := os.WriteFile(filepath.Join(dir, "v.info.json"), b, 0o644); err != nil {
			return nil, nil, err
		}
		for l, src := range y.subs {
			b, err := os.ReadFile(src)
			if err != nil {
				return nil, nil, err
			}
			if err := os.WriteFile(filepath.Join(dir, "v."+l+".vtt"), b, 0o644); err != nil {
				return nil, nil, err
			}
		}
		return nil, nil, nil
	}
	y.audios++
	if y.onAudio != nil {
		y.onAudio()
	}
	return nil, nil, os.WriteFile(filepath.Join(dir, "a.webm"), []byte("audio"), 0o644)
}

// whisperTiruan WhisperPool di atas server whisper tiruan (httptest).
type whisperTiruan struct {
	url      string
	running  bool
	acquires int
	releases []bool
	err      error
}

func (w *whisperTiruan) Running() bool { return w.running }
func (w *whisperTiruan) Stop()         { w.running = false }
func (w *whisperTiruan) Acquire(context.Context) (AudioTranscriber, func(bool), error) {
	if w.err != nil {
		return nil, nil, w.err
	}
	w.acquires++
	w.running = true
	return &media.WhisperClient{BaseURL: w.url, Language: "id"}, func(stop bool) {
		w.releases = append(w.releases, stop)
		if stop {
			w.running = false
		}
	}, nil
}

// serverWhisperTiruan meniru /inference whisper.cpp (verbose_json bersegmen).
// onReq (opsional) dipanggil saat permintaan /inference diterima.
func serverWhisperTiruan(t *testing.T, onReq *func()) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if onReq != nil && *onReq != nil {
			(*onReq)()
		}
		if r.URL.Path != "/inference" {
			http.NotFound(w, r)
			return
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, `{"error":"no file"}`, http.StatusBadRequest)
			return
		}
		b, _ := io.ReadAll(f)
		if !strings.HasPrefix(string(b), "RIFF") || r.FormValue("language") != "id" {
			http.Error(w, `{"error":"bad"}`, http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"language": "id", "duration": 300,
			"segments": []map[string]any{{"text": " Warga Batang"}, {"text": "toru menolak tambang"}, {"text": " emas di hulu sungai."}}})
	}))
	t.Cleanup(srv.Close)
	return srv
}

type transkripEnv struct {
	pool *pgxpool.Pool
	yt   *ytTiruan
	wh   *whisperTiruan
	// onInference dipanggil server whisper tiruan saat transkripsi berjalan.
	onInference func()
	tr          *Transcriber
	work        string
	free        int
}

func newTranskripEnv(t *testing.T, pool *pgxpool.Pool) *transkripEnv {
	e := &transkripEnv{pool: pool, yt: &ytTiruan{}, work: t.TempDir(), free: 6000}
	e.wh = &whisperTiruan{url: serverWhisperTiruan(t, &e.onInference).URL}
	e.tr = &Transcriber{
		DB: pool, Log: slog.New(slog.DiscardHandler),
		Fetch:      &media.Fetcher{YtDlp: "yt-dlp", FFmpeg: "ffmpeg", Run: e.yt.run},
		Whisper:    e.wh,
		FreeVRAM:   func(context.Context) (int, error) { return e.free, nil },
		VRAMNeedMB: 1300, MaxDuration: 20 * time.Minute, WorkDir: e.work,
		WhisperModel: DefaultWhisperModel, WhisperVer: DefaultWhisperVersion, WhisperLang: "id",
		SentimentPriority: TranscriptSentimentPriority,
	}
	return e
}

func insertVideo(t *testing.T, ctx context.Context, pool *pgxpool.Pool, platform, id string) int64 {
	t.Helper()
	var pk int64
	u := "https://www.youtube.com/watch?v=" + id
	if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, title, text, text_norm,
		duration_s, created_at, collector) VALUES ($1, $2, $3, $3, 'Video ' || $2, 'deskripsi', 'deskripsi', 300, now(), 'ytdlp')
		RETURNING post_pk`, platform, id, u).Scan(&pk); err != nil {
		t.Fatal(err)
	}
	return pk
}

type trRow struct {
	status, source, lang, model, version string
	tpk                                  int64
	dur, chars                           int
}

func readTranscript(t *testing.T, ctx context.Context, pool *pgxpool.Pool, pk int64) trRow {
	t.Helper()
	var r trRow
	var src, lang *string
	var tpk *int64
	var dur *int
	if err := pool.QueryRow(ctx, `SELECT status, source, lang, model, model_version, transcript_post_pk, duration_s, chars
		FROM transcripts WHERE post_pk = $1`, pk).Scan(&r.status, &src, &lang, &r.model, &r.version, &tpk, &dur, &r.chars); err != nil {
		t.Fatalf("transcripts %d: %v", pk, err)
	}
	if src != nil {
		r.source = *src
	}
	if lang != nil {
		r.lang = *lang
	}
	if tpk != nil {
		r.tpk = *tpk
	}
	if dur != nil {
		r.dur = *dur
	}
	return r
}

func dirKosong(t *testing.T, dir string) {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 0 {
		t.Fatalf("folder kerja tidak dibersihkan: %d entri", len(ents))
	}
}

func TestTranskripDB(t *testing.T) {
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
	fixture := func(n string) string { return filepath.Join("..", "media", "testdata", n) }
	// antrean gpu dikosongkan (job sentimen dari subtest sebelumnya membuat gerbang GPU menunda whisper)
	clearGPU := func(t *testing.T) {
		if _, err := pool.Exec(ctx, `DELETE FROM river_job WHERE queue = 'gpu'`); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("subtitle manual", func(t *testing.T) {
		e := newTranskripEnv(t, pool)
		pk := insertVideo(t, ctx, pool, "youtube", "manual01")
		e.yt.info = map[string]any{"id": "manual01", "duration": 95.4, "language": "id",
			"subtitles": map[string]any{"id": []any{}}, "automatic_captions": map[string]any{"id-orig": []any{}}}
		e.yt.subs = map[string]string{"id": fixture("manual.id.vtt"), "id-orig": fixture("auto.id.vtt")}
		out, err := e.tr.Process(ctx, pk, 0)
		if err != nil {
			t.Fatal(err)
		}
		if out.Status != "ok" || out.Source != media.SourceSubtitleManual {
			t.Fatalf("%+v", out)
		}
		r := readTranscript(t, ctx, pool, pk)
		if r.status != "ok" || r.source != "subtitle_manual" || r.lang != "id" || r.model != "" || r.dur != 95 || r.tpk != out.TranscriptPK {
			t.Fatalf("%+v", r)
		}
		// post anak: ikut FTS, parent = video, text_origin subtitle, URL & penulis sama dengan video
		var origin, native string
		var parent int64
		var fts bool
		if err := pool.QueryRow(ctx, `SELECT text_origin, native_id, parent_pk, tsv @@ plainto_tsquery('simple', 'batangtoru bantuan')
			FROM posts WHERE post_pk = $1`, r.tpk).Scan(&origin, &native, &parent, &fts); err != nil {
			t.Fatal(err)
		}
		if origin != "subtitle" || native != "manual01#transkrip" || parent != pk || !fts {
			t.Fatalf("post transkrip: %s %s %d fts=%v", origin, native, parent, fts)
		}
		var mediaT int64
		if err := pool.QueryRow(ctx, `SELECT transcript_post_pk FROM media WHERE post_pk = $1 AND type = 'video'`, pk).Scan(&mediaT); err != nil || mediaT != r.tpk {
			t.Fatalf("media: %d %v", mediaT, err)
		}
		// sentimen untuk post transkrip di antrean gpu, priority 3
		var prio int
		if err := pool.QueryRow(ctx, `SELECT priority FROM river_job WHERE kind = 'sentiment' AND args->'post_pks' @> to_jsonb($1::bigint)`,
			r.tpk).Scan(&prio); err != nil || prio != TranscriptSentimentPriority {
			t.Fatalf("job sentimen: prio=%d %v", prio, err)
		}
		if e.yt.audios != 0 || e.wh.acquires != 0 {
			t.Fatal("subtitle ada → audio/whisper tidak boleh dipakai")
		}
		// idempoten: job kedua tidak memanggil yt-dlp lagi
		out2, err := e.tr.Process(ctx, pk, 0)
		if err != nil || out2.Status != "ok" || e.yt.probes != 1 {
			t.Fatalf("ulang: %+v %v probes=%d", out2, err, e.yt.probes)
		}
		dirKosong(t, e.work)
	})

	t.Run("caption otomatis", func(t *testing.T) {
		e := newTranskripEnv(t, pool)
		pk := insertVideo(t, ctx, pool, "youtube", "auto01")
		e.yt.info = map[string]any{"duration": 60, "automatic_captions": map[string]any{"id-orig": []any{}, "id": []any{}}}
		e.yt.subs = map[string]string{"id-orig": fixture("auto.id.vtt")}
		if _, err := e.tr.Process(ctx, pk, 0); err != nil {
			t.Fatal(err)
		}
		r := readTranscript(t, ctx, pool, pk)
		if r.source != "subtitle_auto" || r.model != ModelYouTubeASR || r.lang != "id" {
			t.Fatalf("%+v", r)
		}
		var text string
		_ = pool.QueryRow(ctx, `SELECT text FROM posts WHERE post_pk = $1`, r.tpk).Scan(&text)
		if text != "harga beras naik lagi warga pasar mengeluh & protes pemerintah berjanji turun tangan" {
			t.Fatalf("teks: %q", text)
		}
	})

	t.Run("whisper bila tanpa subtitle", func(t *testing.T) {
		clearGPU(t)
		e := newTranskripEnv(t, pool)
		pk := insertVideo(t, ctx, pool, "tiktok", "tt01")
		// caption "id" terjemahan mesin dari video berbahasa Inggris → tidak dipakai
		e.yt.info = map[string]any{"duration": 300, "language": "en", "automatic_captions": map[string]any{"id": []any{}, "en-orig": []any{}}}
		e.yt.subs = map[string]string{"id": fixture("auto.id.vtt")}
		// job ONNX tiba di antrean gpu selama whisper berjalan
		e.onInference = func() {
			if err := EnqueueSentiment(ctx, pool, "", []int64{pk}, 1); err != nil {
				t.Error(err)
			}
			// Jam host dapat sedikit mendahului DB. Status available sudah menandai job siap.
			if _, err := pool.Exec(ctx, `UPDATE river_job SET scheduled_at = now() + interval '100 milliseconds' WHERE queue='gpu' AND state='available'`); err != nil {
				t.Error(err)
			}
		}
		out, err := e.tr.Process(ctx, pk, 0)
		if err != nil {
			t.Fatal(err)
		}
		r := readTranscript(t, ctx, pool, pk)
		if out.Source != "whisper" || r.source != "whisper" || r.model != DefaultWhisperModel || r.version != DefaultWhisperVersion || r.lang != "id" {
			t.Fatalf("%+v %+v", out, r)
		}
		var text, origin string
		_ = pool.QueryRow(ctx, `SELECT text, text_origin FROM posts WHERE post_pk = $1`, r.tpk).Scan(&text, &origin)
		if text != "Warga Batangtoru menolak tambang emas di hulu sungai." || origin != "transcript" {
			t.Fatalf("teks whisper: %q %s", text, origin)
		}
		if e.yt.audios != 1 || e.yt.ffmpegs != 1 || e.wh.acquires != 1 {
			t.Fatalf("audio=%d ffmpeg=%d acquire=%d", e.yt.audios, e.yt.ffmpegs, e.wh.acquires)
		}
		// antrean gpu menunggu saat whisper selesai → server dimatikan segera (VRAM kembali ke opini-gpu).
		if len(e.wh.releases) != 1 || !e.wh.releases[0] {
			t.Fatalf("release: %v", e.wh.releases)
		}
		dirKosong(t, e.work)
	})

	t.Run("terlalu panjang", func(t *testing.T) {
		e := newTranskripEnv(t, pool)
		pk := insertVideo(t, ctx, pool, "youtube", "long01")
		e.yt.info = map[string]any{"duration": 3600}
		out, err := e.tr.Process(ctx, pk, 0)
		if err != nil || out.Status != "terlalu_panjang" {
			t.Fatalf("%+v %v", out, err)
		}
		if e.yt.audios != 0 || e.wh.acquires != 0 {
			t.Fatal("video panjang tidak boleh diunduh")
		}
		if r := readTranscript(t, ctx, pool, pk); r.dur != 3600 {
			t.Fatalf("%+v", r)
		}
		// final: tidak di-probe ulang
		if _, err := e.tr.Process(ctx, pk, 0); err != nil || e.yt.probes != 1 {
			t.Fatalf("probe ulang %d %v", e.yt.probes, err)
		}
	})

	t.Run("gerbang sesi dan gpu", func(t *testing.T) {
		clearGPU(t)
		e := newTranskripEnv(t, pool)
		pk := insertVideo(t, ctx, pool, "youtube", "gate01")
		e.yt.info = map[string]any{"duration": 120}
		// sesi pencarian aktif → snooze 60 s sebelum apa pun
		var sid string
		if err := pool.QueryRow(ctx, `INSERT INTO search_sessions (id, query, mode, status) VALUES (gen_random_uuid(), 'banjir', 'cepat', 'berjalan') RETURNING id::text`).Scan(&sid); err != nil {
			t.Fatal(err)
		}
		_, err := e.tr.Process(ctx, pk, 0)
		if d, ok := AsSnooze(err); !ok || d != time.Minute {
			t.Fatalf("sesi aktif: %v", err)
		}
		if e.yt.probes != 0 {
			t.Fatal("probe saat sesi aktif")
		}
		if _, err := pool.Exec(ctx, `UPDATE search_sessions SET status = 'selesai' WHERE id = $1::uuid`, sid); err != nil {
			t.Fatal(err)
		}
		// antrean gpu berisi job → snooze 30 s, status perlu_whisper tercatat
		if err := EnqueueSentiment(ctx, pool, "", []int64{pk}, 1); err != nil {
			t.Fatal(err)
		}
		_, err = e.tr.Process(ctx, pk, 0)
		if d, ok := AsSnooze(err); !ok || d != 30*time.Second {
			t.Fatalf("gpu sibuk: %v", err)
		}
		if r := readTranscript(t, ctx, pool, pk); r.status != "perlu_whisper" || r.dur != 120 {
			t.Fatalf("%+v", r)
		}
		clearGPU(t)
		// VRAM kurang → snooze 10 s (whisper belum hidup)
		e.free = 1500
		_, err = e.tr.Process(ctx, pk, 0)
		if d, ok := AsSnooze(err); !ok || d != vramSnooze {
			t.Fatalf("VRAM kurang: %v", err)
		}
		// VRAM tak diketahui: snooze terbatas, lalu galat biasa
		e.tr.FreeVRAM = func(context.Context) (int, error) { return 0, errors.New("nvidia-smi hilang") }
		if _, err := e.tr.Process(ctx, pk, 0); err == nil {
			t.Fatal("mestinya snooze")
		} else if _, ok := AsSnooze(err); !ok {
			t.Fatalf("snooze VRAM tak diketahui: %v", err)
		}
		if _, err := e.tr.Process(ctx, pk, VRAMUnknownMaxSnoozes); err == nil || !errors.Is(err, ErrVRAMTakDiketahui) {
			t.Fatalf("batas snooze: %v", err)
		}
		// whisper sudah hidup → tidak perlu cek VRAM; perlu_whisper → tanpa probe ulang
		e.wh.running = true
		out, err := e.tr.Process(ctx, pk, 0)
		if err != nil || out.Source != "whisper" {
			t.Fatalf("%+v %v", out, err)
		}
		if e.yt.probes != 1 {
			t.Fatalf("probe=%d (perlu_whisper mestinya melewati probe)", e.yt.probes)
		}
		// antrean gpu kosong saat release → server dibiarkan hidup (dimatikan setelah menganggur)
		if len(e.wh.releases) != 1 || e.wh.releases[0] {
			t.Fatalf("release: %v", e.wh.releases)
		}
	})

	t.Run("gerbang diperiksa ulang setelah unduh audio", func(t *testing.T) {
		clearGPU(t)
		e := newTranskripEnv(t, pool)
		// folder kerja belum ada (produksi: <tmp>\transkrip tidak dibuat config) → dibuat oleh Process
		e.tr.WorkDir = filepath.Join(e.work, "belum", "ada")
		pk := insertVideo(t, ctx, pool, "youtube", "regate01")
		e.yt.info = map[string]any{"duration": 120}
		// job ONNX/LLM tiba selama unduhan → whisper-server tidak boleh dinyalakan
		e.yt.onAudio = func() {
			if err := EnqueueSentiment(ctx, pool, "", []int64{pk}, 1); err != nil {
				t.Error(err)
			}
		}
		_, err := e.tr.Process(ctx, pk, 0)
		if d, ok := AsSnooze(err); !ok || d != 30*time.Second {
			t.Fatalf("gpu sibuk setelah unduh: %v", err)
		}
		if e.yt.audios != 1 || e.wh.acquires != 0 {
			t.Fatalf("audios=%d acquires=%d", e.yt.audios, e.wh.acquires)
		}
		dirKosong(t, e.tr.WorkDir)
		// sesi pencarian dimulai selama unduhan → snooze 60 s, tanpa whisper
		clearGPU(t)
		var sid string
		e.yt.onAudio = func() {
			if err := pool.QueryRow(ctx, `INSERT INTO search_sessions (id, query, mode, status) VALUES (gen_random_uuid(), 'banjir', 'cepat', 'berjalan') RETURNING id::text`).Scan(&sid); err != nil {
				t.Error(err)
			}
		}
		_, err = e.tr.Process(ctx, pk, 0)
		if d, ok := AsSnooze(err); !ok || d != time.Minute {
			t.Fatalf("sesi aktif setelah unduh: %v", err)
		}
		if e.wh.acquires != 0 {
			t.Fatalf("acquires=%d", e.wh.acquires)
		}
		if _, err := pool.Exec(ctx, `UPDATE search_sessions SET status = 'selesai' WHERE id = $1::uuid`, sid); err != nil {
			t.Fatal(err)
		}
		e.yt.onAudio = nil
		out, err := e.tr.Process(ctx, pk, 0)
		if err != nil || out.Source != "whisper" || e.wh.acquires != 1 {
			t.Fatalf("%+v %v acquires=%d", out, err, e.wh.acquires)
		}
	})

	t.Run("tidak tersedia dan gagal", func(t *testing.T) {
		clearGPU(t)
		e := newTranskripEnv(t, pool)
		pk := insertVideo(t, ctx, pool, "youtube", "priv01")
		e.yt.stderr = "ERROR: [youtube] priv01: Private video. Sign in if you've been granted access to this video"
		out, err := e.tr.Process(ctx, pk, 0)
		if err != nil || out.Status != "tidak_tersedia" {
			t.Fatalf("%+v %v", out, err)
		}
		// galat sementara di percobaan terakhir → status gagal lewat worker
		pk2 := insertVideo(t, ctx, pool, "youtube", "err01")
		e.yt.stderr = "ERROR: HTTP Error 429: Too Many Requests"
		w := &transcriptWorker{d: &Deps{DB: pool, Log: slog.New(slog.DiscardHandler), Transcriber: e.tr}}
		job := &river.Job[TranscriptArgs]{JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 3}, Args: TranscriptArgs{PostPK: pk2}}
		if err := w.Work(ctx, job); err == nil {
			t.Fatal("429 mestinya galat (diulang River)")
		}
		var n int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM transcripts WHERE post_pk = $1`, pk2).Scan(&n)
		if n != 0 {
			t.Fatal("percobaan belum terakhir tidak boleh dicatat gagal")
		}
		job.Attempt = 3
		if err := w.Work(ctx, job); err == nil {
			t.Fatal("galat")
		}
		if r := readTranscript(t, ctx, pool, pk2); r.status != "gagal" {
			t.Fatalf("%+v", r)
		}
		// whisper tidak terpasang → gagal (final), tanpa ulang tanpa akhir
		pk3 := insertVideo(t, ctx, pool, "youtube", "miss01")
		e.yt.stderr = ""
		e.yt.info = map[string]any{"duration": 30}
		e.wh.err = media.ErrWhisperMissing
		out, err = e.tr.Process(ctx, pk3, 0)
		if err != nil || out.Status != "gagal" {
			t.Fatalf("%+v %v", out, err)
		}
		// worker: snooze diterjemahkan ke JobSnooze River
		pk4 := insertVideo(t, ctx, pool, "youtube", "snz01")
		if _, err := pool.Exec(ctx, `INSERT INTO search_sessions (id, query, mode, status) VALUES (gen_random_uuid(), 'x', 'cepat', 'berjalan')`); err != nil {
			t.Fatal(err)
		}
		defer func() { _, _ = pool.Exec(ctx, `UPDATE search_sessions SET status = 'selesai'`) }()
		err = w.Work(ctx, &river.Job[TranscriptArgs]{JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 3}, Args: TranscriptArgs{PostPK: pk4}})
		var se *river.JobSnoozeError
		if !errors.As(err, &se) {
			t.Fatalf("worker snooze: %T %v", err, err)
		}
	})

	t.Run("bukan video", func(t *testing.T) {
		e := newTranskripEnv(t, pool)
		var pk int64
		if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, text, collector)
			VALUES ('news', 'n1', 'https://contoh.id/a', 'https://contoh.id/a', 'x', 'gdelt') RETURNING post_pk`).Scan(&pk); err != nil {
			t.Fatal(err)
		}
		if out, err := e.tr.Process(ctx, pk, 0); err != nil || out.Status != "bukan_video" {
			t.Fatalf("%+v %v", out, err)
		}
		if out, err := e.tr.Process(ctx, 999999999, 0); err != nil || out.Status != "post_hilang" {
			t.Fatalf("%+v %v", out, err)
		}
		if e.yt.probes != 0 {
			t.Fatal("probe")
		}
	})

	t.Run("enqueue otomatis dan backfill", func(t *testing.T) {
		d := &Deps{DB: pool, Log: slog.New(slog.DiscardHandler)}
		if _, err := NewClientWith(d, map[string]int{QueueTranscript: 1}); err != nil {
			t.Fatal(err)
		}
		v := insertVideo(t, ctx, pool, "youtube", "baru01")
		old := insertVideo(t, ctx, pool, "youtube", "lama01")
		t.Setenv("OPINI_TRANSCRIPT", "")
		d.enqueueFollowups(ctx, []postAfter{{pk: v, isNew: true, platform: "youtube"}, {pk: old, isNew: false, platform: "youtube"}})
		var q string
		var prio int
		if err := pool.QueryRow(ctx, `SELECT queue, priority FROM river_job WHERE kind = 'transcript' AND (args->>'post_pk')::bigint = $1`, v).Scan(&q, &prio); err != nil ||
			q != QueueTranscript || prio != TranscriptPriority {
			t.Fatalf("enqueue: %s %d %v", q, prio, err)
		}
		var n int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'transcript' AND (args->>'post_pk')::bigint = $1`, old).Scan(&n)
		if n != 0 {
			t.Fatal("post lama tidak di-enqueue otomatis")
		}
		// OPINI_TRANSCRIPT=0 mematikan enqueue otomatis
		t.Setenv("OPINI_TRANSCRIPT", "0")
		v2 := insertVideo(t, ctx, pool, "youtube", "baru02")
		d.enqueueFollowups(ctx, []postAfter{{pk: v2, isNew: true, platform: "youtube"}})
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'transcript' AND (args->>'post_pk')::bigint = $1`, v2).Scan(&n)
		if n != 0 {
			t.Fatal("OPINI_TRANSCRIPT=0 diabaikan")
		}
		// backfill: post tanpa transkrip final (bukan post transkrip itu sendiri); unik per post
		pks, err := PendingTranscriptPosts(ctx, pool, 100)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(pks, old) || !slices.Contains(pks, v2) {
			t.Fatalf("pending: %v", pks)
		}
		var tposts int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM posts WHERE post_pk = ANY($1) AND native_id LIKE '%#transkrip'`, pks).Scan(&tposts)
		if tposts != 0 {
			t.Fatal("post transkrip ikut backfill")
		}
		n1, err := EnqueueTranscripts(ctx, pool, []int64{old, v})
		if err != nil || n1 != 1 { // v sudah antre
			t.Fatalf("backfill: %d %v", n1, err)
		}
	})
}

// Koordinator pemilik GPU (merge M3 gpuowner × transkrip): whisper ditunda selama encoder bekerja (dan
// terdaftar sebagai penunggu), memperoleh GPU setelah encoder menganggur, lalu hook Release whisper
// mematikan whisper-server saat encoder sesi live mengambil alih.
func TestTranskripKoordinatorGPU(t *testing.T) {
	u := testpg.Start(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pool, err := store.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := MigrateRiver(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	probe := func(context.Context) (gpuown.VRAM, error) {
		return gpuown.VRAM{TotalMB: 8188, UsedMB: 2500, FreeMB: 5688}, nil
	}
	enc := &gpuown.Coordinator{DB: pool, Instance: "opini-gpu@uji#1", Log: log, Probe: probe,
		Poll: 100 * time.Millisecond, IdleGrace: 200 * time.Millisecond}
	go enc.Run(ctx)
	ew, err := enc.Acquire(ctx, gpuown.Request{Kind: gpuown.KindEncoder, Priority: 4, NeedMB: 1000})
	if err != nil {
		t.Fatal(err)
	}

	e := newTranskripEnv(t, pool)
	e.tr.skipSentiment = true
	// dengan koordinator, gerbang VRAM lama dilewati (koordinator yang mengukur setelah serah terima)
	e.tr.FreeVRAM = func(context.Context) (int, error) { return 0, errors.New("tidak boleh dipanggil") }
	host, err := NewHostGPUOwner(ctx, pool, e.tr, log)
	if err != nil || host == nil {
		t.Fatalf("NewHostGPUOwner: %v %v", host, err)
	}
	host.Probe, host.Poll, host.IdleGrace = probe, 100*time.Millisecond, 200*time.Millisecond
	go host.Run(ctx)

	pk := insertVideo(t, ctx, pool, "youtube", "koord01")
	e.yt.info = map[string]any{"duration": 120}
	if _, err := e.tr.Process(ctx, pk, 0); err == nil {
		t.Fatal("whisper mestinya ditunda saat encoder bekerja")
	} else if _, ok := AsSnooze(err); !ok {
		t.Fatalf("ingin snooze: %v", err)
	}
	if e.wh.acquires != 0 {
		t.Fatal("whisper-server dinyalakan saat GPU dipegang encoder")
	}
	ew.End()
	deadline := time.Now().Add(15 * time.Second)
	for {
		out, err := e.tr.Process(ctx, pk, 0)
		if err == nil {
			if out.Source != "whisper" {
				t.Fatalf("%+v", out)
			}
			break
		}
		if _, ok := AsSnooze(err); !ok || time.Now().After(deadline) {
			t.Fatalf("whisper tidak memperoleh GPU: %v", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if k, _ := host.Held(); k != gpuown.KindWhisper {
		t.Fatalf("lease opini.exe = %q, ingin whisper", k)
	}
	e.wh.running = true
	for {
		w, err := enc.Acquire(ctx, gpuown.Request{Kind: gpuown.KindEncoder, Priority: 1, NeedMB: 1000})
		if err == nil {
			w.End()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("encoder tidak memperoleh GPU: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if e.wh.running {
		t.Fatal("hook Release whisper mestinya mematikan whisper-server")
	}
}

func TestTranscriptArgsDanBantu(t *testing.T) {
	o := TranscriptArgs{PostPK: 1}.InsertOpts()
	if o.Queue != QueueTranscript || o.Priority != TranscriptPriority || !o.UniqueOpts.ByArgs {
		t.Fatalf("%+v", o)
	}
	if DefaultQueues[QueueTranscript] != 1 {
		t.Fatal("antrean transcript MaxWorkers harus 1")
	}
	if q, err := ParseQueues("transcript"); err != nil || q[QueueTranscript] != 1 {
		t.Fatalf("%v %v", q, err)
	}
	for in, want := range map[string]string{"id-orig": "id", "ind-ID": "id", "en": "en", "en-US": "en", "auto": "", "": "",
		"indonesian": "id", "English": "en", "klingon": ""} {
		if got := langCode(in); got != want {
			t.Fatalf("langCode(%q) = %q", in, got)
		}
	}
	if n, err := parseSMIFree([]byte("4687\n")); err != nil || n != 4687 {
		t.Fatalf("%d %v", n, err)
	}
	if _, err := parseSMIFree([]byte("[N/A]")); err == nil {
		t.Fatal("N/A mestinya galat")
	}
	if metaSnoozes([]byte(`{"snoozes":4}`)) != 4 || metaSnoozes(nil) != 0 {
		t.Fatal("metaSnoozes")
	}
}

# Gelombang 2 — agen BACKEND: River jobs, sesi pencarian, stats, worker

Baca `docs/tasks/00-common.md` + `docs/tasks/w2-kontrak.md` dulu.

## File milikmu
`internal/jobs/**`, `internal/search/service.go`, `internal/search/stats.go`, `internal/search/export.go`,
`internal/search/service_test.go`, `internal/search/stats_test.go`, `cmd/opini/cmd_worker.go`,
`internal/collect/registry.go`.

## API yang WAJIB kamu sediakan (dipakai agen LIVE dan E2E — signature persis)
```go
// internal/collect/registry.go
func Register(c Collector)                 // dipanggil init()/setup; kunci = c.Name()
func Get(name string) (Collector, bool)
func Override(name string, c Collector)    // untuk E2E fixture

// internal/search
type CreateReq struct { Query string; Variants, Channels []string; Since, Until time.Time; Mode string; Targets map[string]int }
func CreateSession(ctx context.Context, db *pgxpool.Pool, rc *river.Client[pgx.Tx], userID int64, req CreateReq) (uuid string, err error)
func ParseCreateForm(r *http.Request) (CreateReq, error)   // form dari views.PencarianForm ATAU JSON
type Stats struct { ... }  // JSON tag persis bentuk PROMPT §7 (lihat w2-kontrak)
func ComputeStats(ctx context.Context, db *pgxpool.Pool, sid string) (Stats, error)
type ChannelProgress struct { Channel, Status string; Found, Target int; Error string }
func Progress(ctx context.Context, db *pgxpool.Pool, sid string) ([]ChannelProgress, string /*status sesi*/, error)
func ExportCSV(ctx context.Context, db *pgxpool.Pool, sid string, w io.Writer) error

// internal/jobs
func NewClient(ctx context.Context, pool *pgxpool.Pool, cfg *config.Config, log *slog.Logger, withWorkers bool) (*river.Client[pgx.Tx], error)
func Start(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, log *slog.Logger) error  // daftarkan ke server.WorkerStarter di init()
```
River: baca API v0.51.2 di `E:\go\pkg\mod\github.com\riverqueue\river@v0.51.2` (migrasi skema River: gunakan
`rivermigrate` dari modul yang sama — jalankan saat start, catat). Insert-only client untuk proses `serve` tanpa
worker; dengan `--with-worker` satu client dengan workers.

## Wajib
1. Mapping kanal → collector: news → `portal` + `gdelt` + `gnews` (tiga run per varian; collector `portal` dari agen PORTAL — bila belum ter-merge, daftar lewat registry saat runtime, lewati bila tidak ada), youtube → `ytdlp`; telegram → run
   `gagal` `belum_tersedia` (pesan "Telegram butuh sesi akun — opini account add --platform telegram (M1 lanjutan)").
   Target default mode cepat: news 200, youtube 50. Mode riset: fan-out per hari dalam rentang (berita GDELT per
   hari) dengan priority 3 — cukup diimplementasikan untuk news+youtube.
2. Worker `collect`: ambil run, `collect.Get(collector)`, buat `netsafe` client untuk HTTP collector (lihat paket
   news yang menerima `*http.Client`), alirkan item → batch upsert `ingest.Upsert` (kunci `pseudo.Keys` dari
   `cfg.Secret("OPINI_INSTANCE_KEY")`, scope `session:<uuid>`, terms = query+varian) → notify
   (`SELECT pg_notify('search_events', $1)`) per batch. Rate limit → snooze; galat lain → error_code di run;
   SATU kanal gagal tidak menggagalkan sesi. Enqueue `thumbs` (imgproxy.Service.Enqueue + job), `enrich_article`
   (news), `linkresolve` (gnews, `news.ResolveGoogleNews`).
3. Worker `thumbs` → `imgproxy.Service.Fetch`; `enrich_article` → `news.EnrichArticle` lalu update posts
   (text bila lebih panjang, text_norm, image_url/image_hash bila sebelumnya kosong, canonical_url) + post_versions;
   `linkresolve` → update `source_url`/`canonical_url`/`url_resolved` (+ native_id TIDAK diubah). Setelah sukses
   notify `post_updates`.
4. `cmd/opini/cmd_worker.go`: `opini worker [--queues collect,thumbs,...]` menjalankan worker tanpa web.
5. Stats SQL efisien (indeks yang ada; join run_items→collection_runs by search_session_id). TopTerms dari
   `text_norm` (batasi 2000 post terbaru). Domain dari `posts.outlet` + `post_links.domain`. top_links: berita
   (canonical_url) + tautan yang dibagikan (post_links kind news/other) dihitung jumlah post yang membagikan.
   top_videos: post youtube + post_links video_id. hours: extract ISODOW/hour dari created_at (WIB).
6. Test integrasi (`testpg.Start(t)` + River test helpers / client nyata di DB uji): CreateSession membuat run &
   job; job collect dengan collector palsu (Override) mengisi posts/run_items dan memicu NOTIFY (dengarkan dengan
   pgx LISTEN di test); idempoten (job dijalankan 2× → tidak ada duplikat); stats benar untuk data contoh;
   ExportCSV tanpa handle & dengan masking. Uji live singkat dengan collector nyata "banjir jakarta" mode cepat
   (catat jumlah item per kanal & waktu sampai item pertama ter-upsert).

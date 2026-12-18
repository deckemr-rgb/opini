# Integrasi Opini ke MDIS (Opsi B: mesin tertanam) — Rencana Implementasi

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Tujuan:** MDIS (Go) menjalankan mesin pengumpul + penyaring "sinyal potensi bencana" Opini di dalam prosesnya sendiri, lewat satu paket publik `pkg/opinikit`, tanpa UI Opini.

**Arsitektur:** Aturan Go: paket `internal/` hanya bisa diimpor dari dalam modul yang sama. Karena itu **tidak ada kode yang dipindah**. Ditambahkan satu paket publik `pkg/opinikit` di modul Opini yang membungkus `internal/*` dan hanya mengekspos tipe sendiri (`Signal`, `Watch`, `Config`). MDIS memakainya lewat `go get`. Logika bencana baru ada di `internal/signal`. Data Opini hidup di **schema PostgreSQL terpisah** (`opini`) agar tidak bertabrakan dengan tabel MDIS (`users`, `events`, `accounts`, `labels`, dst. sudah dipakai Opini).

**Tech Stack:** Go 1.27.4, pgx v5.13.0, River v0.51.2, goose v3.30.2, PostgreSQL 17 + pgvector, templ (hanya UI, harus keluar dari jalur mesin).

**Spec:** `docs/PROMPT.md` (§2–§3, §7 dan ADR-001) dan `docs/reference/KONSEP-GO.md`. Integrasi MDIS belum ada di spec; Task 0 menulis ADR-032 yang menjadi spec integrasi ini.

## Batas yang harus dipahami sebelum mulai (hasil telaah kode)

1. **Yang tertanam:** koleksi (portal berita, Google News, GDELT, YouTube, Kaskus, komentar portal), ingest ber-pseudonim, geoparse ke kab/kota, deteksi bahasa, klasifikasi bencana baru.
2. **Yang TIDAK tertanam:** sentimen, NER, embedding (antrean `gpu`; kode `hugot`/ORT hanya di berkas `//go:build gpu`). Tetap proses terpisah `opini-gpu`. Di MDIS, `sentiment` bisa `pending`.
3. **Scraper sosial media** (X, TikTok, Instagram, Facebook) tetap subprocess Python/Node lewat kontrak JSONL. MDIS harus menyertakan folder `workers/` dan venv uv-nya. Status Opini: baru teruji dengan fixture, uji live menunggu akun.
4. **Database:** butuh PostgreSQL 17 + `pgvector` + `pg_trgm` + `unaccent`. Jika MDIS memakai DB lain, Postgres tetap harus disediakan (instance atau database terpisah).
5. **Dampak ke `go.mod` MDIS:** direktif `go 1.27.4` dan versi pgx/x-crypto/dst. ikut terbawa (MVS). `ingest` menyeret `lingua-go`, yang menurut ADR-030 menambah ±128 MB pada biner. Task 1 mengukur ini.
6. **Nama modul tidak cocok dengan repo:** `go.mod` berisi `github.com/opini-riset/opini`, repo ada di `deckemr-rgb/opini`. Diputuskan di Task 0/1.

## Global Constraints

- Gratis total: tanpa API berbayar, Apify, proxy berbayar, LLM berbayar.
- `CGO_ENABLED=0`; import hugot/ORT hanya di berkas `//go:build gpu`.
- Antrean River `gpu` hanya dikonsumsi `opini-gpu`, MaxWorkers=1. Tidak pernah dikonsumsi proses MDIS.
- Satu DB: PostgreSQL 17 + pgvector, antrean River; tanpa Redis/Kafka.
- `go.mod` Opini: `go 1.27.4`. MDIS wajib memenuhinya.
- Privasi UU PDP: handle penulis tidak pernah keluar dari paket (HMAC per scope, ADR-001); `url_public` tanpa handle; teks lewat `pseudo.Mask` sebelum keluar (NIK, +62/08, email, NPWP).
- Cookie/kredensial tidak pernah lewat chat; rahasia hanya di folder `secrets`; tidak di-commit/log.
- Tindakan destruktif (`docker compose down -v`, `volume rm`, `goose down/reset` di DB utama, `git push --force`) hanya dengan persetujuan eksplisit pengguna. Test memakai container `opini-test-*` (`internal/testpg`).
- Tidak menulis/menginstal ke `C:`.
- `go vet` + `staticcheck` bersih; galat dibungkus konteks; slog JSON; setiap job River idempoten.
- Versi pustaka dipin persis dan dicatat di `docs/VERSIONS.md`; signature API dibaca dari source versi yang dipin, tidak ditebak.
- Penyimpangan dari KONSEP/PROMPT dicatat sebagai ADR di `docs/DECISIONS.md`; `docs/PROGRESS.md` bagian 1–4 diperbarui setiap sub-langkah selesai.
- Tidak boleh menulis "selesai" sebelum perintah verifikasi dijalankan dan outputnya ditempel di PROGRESS.

## Review Focus

Mode kegagalan yang tidak disebut spec tetapi paling mungkin menggigit pengguna MDIS (masing-masing punya tes di task pemilik):

1. **Banjir "bukan bencana"** ("banjir diskon", "longsor suara", "gempa harga", kebakaran rumah) harus tidak menjadi sinyal (Task 4).
2. **Satu kejadian, banyak laporan:** sepuluh berita dan tweet tentang banjir yang sama harus menjadi satu sinyal dengan banyak bukti. Pemrosesan ulang tidak boleh membuat sinyal ganda (Task 5, 8).
3. **Berita lama muncul lagi / waktu tidak diketahui:** `created_at` `0001-01-01` atau presisi `unknown` tidak boleh dianggap "baru saja" (Task 4, 8).
4. **Penarikan data:** post yang dicabut (takedown/crypto-shred) setelah terkirim ke MDIS harus menghasilkan event `withdrawn` (Task 9).
5. **Kegagalan kanal & restart:** scraper kena exit 12 / jeda kanal tidak boleh menjatuhkan MDIS; restart di tengah pengiriman tidak boleh kehilangan atau menggandakan event (Task 10).
6. **Tabrakan schema dengan tabel MDIS** (Task 3).

---

## Struktur berkas

| Berkas | Tanggung jawab |
|---|---|
| `pkg/opinikit/{doc,config,engine,types,health}.go` | Satu-satunya permukaan publik. Tipe sendiri, tanpa tipe `internal`. |
| `pkg/opinikit/deps_test.go` | Menjaga jalur mesin bebas UI/GPU. |
| `internal/textseg/seg.go` | Tipe `Seg` netral agar `ingest` tidak mengimpor `web/views`. |
| `internal/workerhook/hook.go` | Pengganti `server.WorkerStarter` agar `jobs` tidak mengimpor `server`. |
| `internal/sessions/*.go` | Pembuatan sesi pencarian yang diekstrak dari `internal/search/service.go`. |
| `internal/signal/{taxonomy,relevance,cluster,store,scan,feed}.go` | Logika bencana: klasifikasi, klaster, penyimpanan, job, feed. |
| `internal/store/migrations/00018_signal.sql` | Tabel sinyal. |
| `tests/mdisfit/` | Modul konsumen tiruan yang membuktikan MDIS bisa mengimpor `pkg/opinikit`. |
| `docs/integrasi-mdis/{FAKTA-MDIS,PANDUAN}.md` | Fakta MDIS dan panduan operasi. |

---

### Task 0: Gerbang fakta MDIS dan keputusan (ADR-032)

Task ini memblokir Task 11. Task 1–10 tidak bergantung pada jawabannya, kecuali butir 1 dan 2.

**Files:**
- Create: `docs/integrasi-mdis/FAKTA-MDIS.md`
- Modify: `docs/DECISIONS.md` (tambah ADR-032), `docs/PROGRESS.md`

**Interfaces:**
- Produces: nilai-nilai berikut, dipakai Task 1, 3, 11.

- [ ] **Step 1:** Pengguna mengisi `FAKTA-MDIS.md` dengan jawaban atas tujuh butir ini (hasil `go.mod`/konfigurasi MDIS, bukan ingatan):
  1. Path modul dan direktif `go` di `go.mod` MDIS; dan apakah MDIS dapat dinaikkan ke `go 1.27.4`.
  2. Mesin DB MDIS. Jika PostgreSQL: versi, dan apakah role-nya boleh `CREATE EXTENSION vector, pg_trgm, unaccent` (jika tidak, DBA yang membuatnya).
  3. Apakah MDIS sudah memakai River atau goose di DB yang sama.
  4. OS dan cara deploy MDIS (Windows native, Linux, Docker). Opini native Windows `CGO_ENABLED=0` dan baru punya image Linux untuk `opini-gpu`.
  5. Titik di MDIS tempat layanan latar didaftarkan (lifecycle start/stop) dan sumber konfigurasi/rahasia.
  6. Entitas MDIS yang menerima laporan kejadian: field wajib (kategori, koordinat atau kab/kota, waktu, tingkat keparahan, sumber).
  7. Siapa pemilik repo MDIS dan di mana ia di-host. Ini menentukan keputusan nama modul.
- [ ] **Step 2:** Tulis ADR-032 di `docs/DECISIONS.md`: opsi B diambil lewat fasad `pkg/opinikit` (bukan memindahkan `internal/`), alasan, batas (ML di `opini-gpu`), dan keputusan nama modul: **(a)** ganti `module` menjadi `github.com/deckemr-rgb/opini` (ubah seluruh import dengan satu `gofmt -r`/`sed` terverifikasi `go build ./...`), atau **(b)** biarkan nama dan MDIS memakai `replace github.com/opini-riset/opini => ../opini`. Pilih (a) bila MDIS di-host/di-build tanpa checkout berdampingan.
- [ ] **Step 3:** Perbarui PROGRESS bagian 1–3 dan commit: `git add docs && git commit -m "ADR-032: integrasi MDIS opsi B dan fakta MDIS"`.

---

### Task 1: Bukti kecocokan konsumen (spike) dan ukuran dampak

**Files:**
- Create: `pkg/opinikit/doc.go`, `tests/mdisfit/go.mod`, `tests/mdisfit/main.go`, `tests/mdisfit/fit_test.go`

**Interfaces:**
- Produces: `opinikit.Version() string` (mengembalikan `config.Version`), paket `pkg/opinikit` yang nanti diperluas.

- [ ] **Step 1: Tes gagal.** `tests/mdisfit/fit_test.go`: `TestImportsOpinikit` menjalankan `go build ./...` di `tests/mdisfit` (modul terpisah dengan `replace github.com/opini-riset/opini => ../..` dan `go 1.27.4`) dan `go vet`; `main.go` memanggil `opinikit.Version()`. Harapan: gagal "package .../pkg/opinikit tidak ditemukan".
- [ ] **Step 2:** Jalankan `go test ./tests/mdisfit/... -run TestImportsOpinikit -v` — harus FAIL.
- [ ] **Step 3:** Tulis `pkg/opinikit/doc.go` dengan `Version()`. Tambahkan impor kosong `_ "github.com/opini-riset/opini/internal/ingest"` di `tests/mdisfit/main.go` **sementara** untuk mengukur dampak (dihapus di Step 5).
- [ ] **Step 4:** Jalankan lagi — PASS. Ukur dan catat di ADR-032: ukuran biner `CGO_ENABLED=0 go build -o fit ./tests/mdisfit` dengan dan tanpa impor `ingest`, dan daftar modul baru dari `go list -deps -f '{{.Module}}' ./tests/mdisfit | sort -u`.
- [ ] **Step 5:** Hapus impor sementara. Commit: `git add pkg tests/mdisfit docs/DECISIONS.md && git commit -m "pkg/opinikit: spike konsumen dan ukuran dampak"`.

---

### Task 2: Mengeluarkan UI dari jalur mesin

Hari ini `ingest → web/views` (lewat `highlight.go`) dan `jobs → server → web`. Mengimpor mesin akan ikut membawa seluruh UI templ dan aset statisnya.

**Files:**
- Create: `internal/textseg/seg.go`, `internal/workerhook/hook.go`, `pkg/opinikit/deps_test.go`
- Modify: `internal/ingest/highlight.go`, `internal/web/views/*` (tempat `Seg` didefinisikan), `internal/server/server.go`, `internal/jobs/client.go`, `cmd/opini/cmd_serve.go`, `internal/e2e/run.go`

**Interfaces:**
- Produces: `textseg.Seg{Text string; Mark bool}` (nilai identik dengan `views.Seg` hari ini; `views.Seg` menjadi `type Seg = textseg.Seg`); `workerhook.Starter func(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, log *slog.Logger) error`.

- [ ] **Step 1: Tes gagal.** `pkg/opinikit/deps_test.go` → `TestEngineTidakMenyeretUIAtauGPU`: jalankan `go list -deps ./pkg/opinikit` dan assert tidak ada yang cocok dengan `internal/web`, `internal/server`, `internal/search`, `internal/jaringan`, `a-h/templ`, `hugot`, `onnxruntime`. Dalam tes, impor `internal/ingest` dan `internal/jobs` lewat berkas `deps_import.go` di paket yang sama agar ikut terhitung.
- [ ] **Step 2:** Jalankan — FAIL dengan daftar pelanggar (`internal/web`, `internal/server`, `internal/jaringan`, `templ`).
- [ ] **Step 3:** Definisikan `textseg.Seg`; ubah `ingest.Highlight` mengembalikan `[]textseg.Seg`; ubah `views.Seg` menjadi alias; perbarui pemanggil yang gagal kompilasi.
- [ ] **Step 4:** Pindahkan variabel hook ke `workerhook.Starter`; `jobs.init()` mengisinya, `server`/`cmd_serve`/`e2e` membacanya. Jika setelah ini tes masih menunjuk pelanggar lain (mis. `jaringan` lewat paket lain), putus di sisi terkecil dan catat di ADR-032.
- [ ] **Step 5:** Verifikasi regresi dan hasilnya: `go build ./... && go vet ./... && staticcheck ./... && go test ./pkg/... ./internal/ingest/... ./internal/jobs/... ./internal/server/... ./internal/search/... -count=1` — semua lulus; `TestEngineTidakMenyeretUIAtauGPU` PASS.
- [ ] **Step 6:** Commit: `git commit -am "Putus ketergantungan mesin ke UI (textseg, workerhook)"`.

---

### Task 3: Isolasi schema PostgreSQL

**Files:**
- Modify: `internal/store/store.go`
- Create: `internal/store/schema_test.go`

**Interfaces:**
- Produces: `store.OpenIn(ctx context.Context, url, schema string) (*pgxpool.Pool, error)` (pool dengan `search_path=<schema>,public`); `store.MigrateUpIn(ctx context.Context, url, schema string) error` (tabel versi goose bernama `<schema>.goose_db_version`); `jobs.NewClientWith` meneruskan `river.Config.Schema = schema` (field ada di River v0.51.2, `client.go`).

- [ ] **Step 1: Tes gagal.** Dengan `testpg.StartRaw`: buat tabel MDIS tiruan `public.events(id int)` dan `public.users(id int)`, isi satu baris tiap tabel; panggil `MigrateUpIn(ctx, url, "opini")`. Assert: (a) `public.events` dan `public.users` tetap berisi baris asli dan kolom asli; (b) `information_schema.tables` di schema `public` tidak mendapat tabel baru selain milik MDIS tiruan dan ekstensi; (c) `opini.posts` dan `opini.users` ada; (d) memanggil `MigrateUpIn` kedua kali tidak error (idempoten).
- [ ] **Step 2:** Jalankan `go test ./internal/store -run TestSchemaIsolasi -v` — FAIL ("MigrateUpIn undefined").
- [ ] **Step 3:** Implementasi: `CREATE SCHEMA IF NOT EXISTS`, goose dengan tabel versi di schema itu (baca godoc `goose` v3.30.2 untuk API nama tabel; jangan menebak), koneksi `search_path`. `OpenIn` memakai `RuntimeParams["search_path"]`.
- [ ] **Step 4:** Tambah tes kedua `TestVectorTerselesaikanDariSchemaOpini`: ekstensi `vector` dibuat di `public` oleh DBA; `opini.embeddings` tetap berhasil dibuat dan dikueri.
- [ ] **Step 5:** Jalankan semua tes `internal/store` — PASS. Commit: `git commit -am "store: isolasi schema untuk integrasi MDIS"`.

---

### Task 4: Taksonomi bencana dan skor relevansi

**Files:**
- Create: `internal/signal/taxonomy.go`, `internal/signal/relevance.go`, `internal/signal/relevance_test.go`

**Interfaces:**
- Produces:
  - `type Kind string` dengan konstanta `KindBanjir, KindLongsor, KindGempa, KindTsunami, KindErupsi, KindKarhutla, KindPutingBeliung, KindKekeringan`.
  - `type Result struct { Kind Kind; Score float64; Terms []string }`
  - `func Classify(title, text string) Result` — murni, tanpa I/O.
  - `const MinScore = 0.5`

- [ ] **Step 1: Tes gagal** (tabel kasus; `Score >= MinScore` berarti sinyal):

  | Teks | Harapan |
  |---|---|
  | "Banjir bandang terjang Desa Sukamaju, 200 warga mengungsi" | `KindBanjir`, skor ≥ 0.7 |
  | "Gempa M5,2 guncang Cianjur, warga berhamburan" | `KindGempa`, ≥ 0.7 |
  | "Longsor tutup jalan Puncak, BPBD turun tangan" | `KindLongsor`, ≥ 0.7 |
  | "Karhutla Riau, titik api meluas, kabut asap" | `KindKarhutla`, ≥ 0.7 |
  | "Banjir diskon akhir tahun, belanja hemat" | skor < `MinScore` |
  | "Longsor suara di pilkada, petahana tumbang" | skor < `MinScore` |
  | "Gempa harga cabai, pedagang menjerit" | skor < `MinScore` |
  | "Kebakaran rumah di Tambora, dua korban" | skor < `MinScore` (di luar taksonomi) |
  | "" | `Kind == ""`, skor 0 |

- [ ] **Step 2:** `go test ./internal/signal -run TestClassify -v` — FAIL.
- [ ] **Step 3:** Implementasi `Classify`: kamus kata kunci per `Kind` dengan bobot, ditambah penguat konteks kebencanaan (BPBD, BNPB, BMKG, mengungsi, korban, evakuasi, siaga, tanggap darurat) dan penurun konteks metafora/komersial (diskon, promo, suara, harga, saham, pilkada). Skor dijepit ke [0,1]. Kamus ditaruh sebagai data tabel di `taxonomy.go`, bukan logika `if` bertingkat. Normalisasi teks memakai kembali `data/slang_id.tsv` hanya bila perlu (tidak wajib).
- [ ] **Step 4:** Tes lulus. Tambah `TestClassifyDeterministik` (10 pemanggilan, hasil sama). Commit: `git commit -am "signal: klasifikasi bencana dan relevansi"`.

---

### Task 5: Klaster kejadian dan ID sinyal stabil

**Files:**
- Create: `internal/signal/cluster.go`, `internal/signal/cluster_test.go`

**Interfaces:**
- Consumes: `signal.Kind` (Task 4).
- Produces: `func SignalID(kind Kind, regionCode string, at time.Time) string` — heks 16 karakter dari `sha256(kind|regionCode|YYYY-MM-DD UTC)`; `const ClusterWindow = 24 * time.Hour`.

- [ ] **Step 1: Tes gagal.** (a) `SignalID(KindBanjir,"31.74",t1) == SignalID(KindBanjir,"31.74",t2)` untuk `t1`,`t2` dalam hari UTC yang sama; (b) beda jika `Kind` berbeda, wilayah berbeda, atau hari berbeda; (c) wilayah kosong menghasilkan ID valid dan berbeda dari "31"; (d) panjang 16 dan stabil lintas pemanggilan (nilai literal dicatat dari eksekusi pertama sebagai golden).
- [ ] **Step 2:** Jalankan — FAIL. **Step 3:** Implementasi. **Step 4:** PASS.
- [ ] **Step 5:** Commit: `git commit -am "signal: ID sinyal stabil per kejadian"`.

---

### Task 6: Skema sinyal dan lapisan penyimpanan

**Files:**
- Create: `internal/store/migrations/00018_signal.sql`, `internal/signal/store.go`, `internal/signal/store_test.go`

**Interfaces:**
- Produces tabel: `signal_watches(id bigserial PK, name, query text, variants text[], channels text[], region_codes text[], kinds text[], interval_s int, active bool, cursor_post_pk bigint NOT NULL DEFAULT 0, last_scan_at timestamptz)`, `signals(id text PK, kind, region_code, score real, first_seen timestamptz, last_seen timestamptz, post_count int, status text CHECK IN ('aktif','ditarik'))`, `signal_posts(signal_id, post_pk, PRIMARY KEY(signal_id, post_pk))`, `signal_outbox(seq bigserial PK, signal_id, event text CHECK IN ('created','updated','withdrawn'), created_at, delivered_at timestamptz NULL)`.
- Produces Go: `type Store struct{ DB *pgxpool.Pool }`; `func (s *Store) UpsertEvidence(ctx context.Context, tx pgx.Tx, e Evidence) (created bool, err error)` dengan `Evidence{Kind Kind; Region string; Score float64; PostPK int64; At time.Time}`; `func (s *Store) Watches(ctx context.Context) ([]Watch, error)`.

- [ ] **Step 1: Tes gagal** (testpg): `UpsertEvidence` dua kali untuk `(kind, region, post)` yang sama → `post_count` tetap 1, outbox hanya satu `created`; post kedua pada kejadian yang sama → `post_count=2` dan satu event `updated`; evidence lintas hari → sinyal baru.
- [ ] **Step 2:** FAIL. **Step 3:** Tulis migrasi (`+goose Up/Down`, tanpa awalan schema agar jalan dengan `search_path`) dan `Store`; upsert memakai `ON CONFLICT` dalam satu transaksi.
- [ ] **Step 4:** `go test ./internal/signal ./internal/store -count=1` PASS (termasuk tes migrasi yang sudah ada). Commit: `git commit -am "signal: migrasi 00018 dan penyimpanan"`.

---

### Task 7: Ekstrak pembuatan sesi pencarian dari paket `search`

`search.CreateSession` (di `internal/search/service.go`) adalah satu-satunya jalur yang membuat `search_sessions` + `collection_runs` + job River, tetapi paket `search` terikat UI (13 impor `web`).

**Files:**
- Create: `internal/sessions/sessions.go`
- Modify: `internal/search/service.go`, `internal/search/service_test.go`

**Interfaces:**
- Produces: `sessions.CreateReq` dan `sessions.Create(ctx context.Context, db *pgxpool.Pool, rc *river.Client[pgx.Tx], userID int64, req CreateReq) (string, error)` — isi dan perilaku identik dengan `search.CreateSession` hari ini; `sessions.Progress` dipindah ikut. `search.CreateSession` menjadi pembungkus tipis.

- [ ] **Step 1:** Rekam baseline: `go test ./internal/search -count=1` — catat lulus (perintah dan ringkasan output ke PROGRESS).
- [ ] **Step 2:** Pindahkan `CreateReq`, `normalize`, `planRuns`, `splitDays`, `applyRisetTargets`, `CreateSession`, `Progress`, `ChannelProgress` ke `sessions`; di `search` tinggalkan alias tipe dan pembungkus.
- [ ] **Step 3:** Tambah ke `deps_test.go` pernyataan bahwa `internal/sessions` tidak mengimpor `internal/web` dan `internal/search`.
- [ ] **Step 4:** `go build ./... && go vet ./... && go test ./internal/search ./internal/sessions ./internal/jobs -count=1` — semua PASS seperti baseline. Commit: `git commit -am "sessions: ekstrak pembuatan sesi dari paket search"`.

---

### Task 8: Job pemindaian watch dan pembentukan sinyal

**Files:**
- Create: `internal/signal/scan.go`, `internal/signal/scan_test.go`
- Modify: `internal/jobs/client.go` (daftarkan worker dan job periodik), `internal/jobs/args.go`

**Interfaces:**
- Consumes: `sessions.Create`, `signal.Classify`, `signal.Store.UpsertEvidence`, `geo` gazetteer (`geo.Default().Find(text) []geo.Match`), `pseudo.Mask`.
- Produces: `jobs.ScanWatchArgs{WatchID int64}` (kind `signal_scan_watch`, antrean `collect`) dan `jobs.ClassifyArgs{WatchID int64}` (kind `signal_classify`, antrean `ingest`); `signal.MaxAge = 48 * time.Hour`; `func Classifiable(createdAt time.Time, precision string, now time.Time) bool`.

- [ ] **Step 1: Tes gagal.** `TestClassifiableMenolakWaktuTakDikenal`: `Classifiable(time.Time{}, "unknown", now)` → false; `created_at` `0001-01-01Z` → false; presisi `day` dengan hari yang sama dengan `now` → true; artikel 5 hari lalu → false; tepat `MaxAge` → true, `MaxAge + 1s` → false.
- [ ] **Step 2:** `TestScanMembentukSatuSinyalDariBanyakLaporan` (testpg + `collect.Override` dengan collector fixture dari `internal/collect/fixture`): sepuluh post tentang banjir yang sama di Jakarta Utara (campuran `news` dan `x`) + dua post noise ("banjir diskon") → tepat **satu** baris `signals` (`kind=banjir`, `region_code` berawalan "31"), `post_count=10`, dua post noise tidak masuk `signal_posts`; menjalankan `ClassifyArgs` kedua kali tidak mengubah hasil (idempoten); `signal_watches.cursor_post_pk` maju.
- [ ] **Step 3:** FAIL. **Step 4:** Implementasi: `ScanWatch` membuat sesi pencarian (mode `cepat`, kanal dari watch) lewat `sessions.Create`; `Classify` membaca post `post_pk > cursor` milik sesi watch, memanggil `Classify` + `geo`, menolak yang tak `Classifiable`, lalu `UpsertEvidence` dalam satu transaksi bersama pembaruan kursor. Daftarkan `river.PeriodicJob` per watch aktif menurut `interval_s` (baca godoc River v0.51.2 untuk API periodik).
- [ ] **Step 5:** PASS; `go test ./internal/jobs -count=1` tetap lulus. Commit: `git commit -am "signal: pemindaian watch dan pembentukan sinyal"`.

---

### Task 9: Feed sinyal dan penarikan

**Files:**
- Create: `internal/signal/feed.go`, `internal/signal/feed_test.go`

**Interfaces:**
- Produces:
  - `type Signal struct { ID string; Kind Kind; Region string; RegionName string; Score float64; FirstSeen, LastSeen time.Time; PostCount int; Status string; Evidence []Evidence }` dengan `Evidence{Platform, URL, Title, Excerpt string; At time.Time; Precision string}`.
  - `func (s *Store) Feed(ctx context.Context, afterSeq int64, limit int) ([]Event, int64, error)` dengan `Event{Seq int64; Type string; Signal Signal}`.
  - `func (s *Store) WithdrawForPosts(ctx context.Context, tx pgx.Tx, postPKs []int64) error`.

- [ ] **Step 1: Tes gagal.** (a) `URL` pada `Evidence` selalu `url_public`; handle penulis tidak muncul di JSON hasil (cari handle uji di `json.Marshal(Signal)` → tidak ada); (b) `Excerpt` untuk teks "hubungi 081234567890" memuat `[telepon]`-sejenis hasil `pseudo.Mask` dan bukan nomor aslinya; (c) setelah post bukti dicabut (`revoked_posts`) dan `WithdrawForPosts` dipanggil, event `withdrawn` muncul di feed dan `status='ditarik'`; sinyal dengan bukti tersisa tetap `aktif` dengan `post_count` turun; (d) `Feed(after, limit)` kursor maju monoton dan tidak mengembalikan event yang sama dua kali.
- [ ] **Step 2:** FAIL. **Step 3:** Implementasi (sambungkan ke jalur pencabutan yang sudah ada: baca `internal/retention` untuk titik tempat `revoked_posts` diterapkan, panggil `WithdrawForPosts` di transaksi yang sama). **Step 4:** PASS. Commit: `git commit -am "signal: feed, pencabutan, dan masking"`.

---

### Task 10: Fasad `pkg/opinikit`

**Files:**
- Create: `pkg/opinikit/{config,engine,types,health}.go`, `pkg/opinikit/engine_test.go`

**Interfaces:**
- Consumes: Task 3, 6, 8, 9.
- Produces (publik; tidak ada tipe `internal` di signature):
  - `type Config struct { DatabaseURL, Schema string; DataDir, SecretsDir, WorkersDir string; InstanceKey []byte; Channels []string; Logger *slog.Logger }` (`Schema` default `opini`; `InstanceKey` 32 byte dari rahasia MDIS, tidak pernah dibaca dari env oleh paket ini).
  - `func New(ctx context.Context, cfg Config) (*Engine, error)` — memvalidasi `InstanceKey`, menjalankan `MigrateUpIn`.
  - `func (e *Engine) Start(ctx context.Context) error` (blok sampai `ctx` selesai; antrean default tanpa `gpu`) dan `func (e *Engine) Close() error`.
  - `func (e *Engine) AddWatch(ctx context.Context, w Watch) (int64, error)`, `ListWatches`, `SetWatchActive(ctx, id int64, active bool) error`.
  - `func (e *Engine) Signals(ctx context.Context, afterSeq int64, limit int) ([]SignalEvent, int64, error)`.
  - `func (e *Engine) Subscribe(h func(context.Context, SignalEvent) error)` — pengiriman at-least-once dari `signal_outbox`, interval 5 dtk, `delivered_at` diisi hanya bila `h` mengembalikan nil.
  - `func (e *Engine) Health(ctx context.Context) Health` dengan `Health{DB bool; Migration int; Channels map[string]ChannelState}` dan `ChannelState{Paused bool; Until time.Time; Reason string}` (dari `channel_pauses`).

- [ ] **Step 1: Tes gagal** (testpg, DB berisi tabel MDIS tiruan):
  - `TestNewMenolakKunciSalah`: `InstanceKey` 31 byte → error yang menyebut "32 byte".
  - `TestSubscribeAtLeastOnceTanpaGanda`: handler mengembalikan error pada panggilan pertama untuk event E, lalu nil → E terkirim tepat dua kali; event berikutnya tidak terkirim ulang; setelah `Close()` + `New()` lagi (simulasi restart MDIS) event yang sudah `delivered_at` tidak dikirim ulang dan yang belum tetap terkirim.
  - `TestHealthKanalDijeda`: sisipkan baris `channel_pauses` untuk `x` (mengikuti kolom migrasi 00017) → `Health().Channels["x"].Paused == true`; `Start` tetap berjalan dan collector kanal lain tetap menghasilkan sinyal (pakai collector fixture).
  - `TestEndToEndFixture`: `AddWatch` banjir Jakarta → dalam batas waktu 30 dtk `Signals` mengembalikan tepat satu sinyal `KindBanjir`.
  - `TestTabelMDISTidakBerubah`: tabel `public.*` tiruan identik sebelum dan sesudah.
- [ ] **Step 2:** FAIL. **Step 3:** Implementasi tipis di atas `internal/*`; konversi tipe internal → tipe publik terjadi di sini saja. Semua `init()` yang membaca env (`OPINI_DATA`) harus dilewati: `registerDefaults` menerima `DataDir` dari `Config` (ubah `internal/jobs/client.go` agar tidak membaca `os.Getenv("OPINI_DATA")` pada jalur fasad).
- [ ] **Step 4:** `go test ./pkg/opinikit -count=1` PASS; `deps_test.go` Task 2 tetap PASS.
- [ ] **Step 5:** Commit: `git commit -am "opinikit: fasad publik untuk MDIS"`.

---

### Task 11: Adapter di sisi MDIS (BLOCKED sampai Task 0 selesai)

Dikerjakan di repo MDIS, bukan di repo ini. Bentuk adapter bergantung pada butir 5–6 di `FAKTA-MDIS.md`.

**Files (di repo MDIS):**
- Create: `internal/opini/adapter.go`, `internal/opini/adapter_test.go`
- Modify: file `go.mod` MDIS (direktif `go`, `require`, dan `replace` bila keputusan ADR-032 memilih opsi b); titik pendaftaran layanan latar MDIS.

**Interfaces:**
- Consumes: `opinikit.Engine` lewat antarmuka kecil milik MDIS (agar uji tidak butuh Postgres): `type engine interface{ Subscribe(func(context.Context, opinikit.SignalEvent) error); Start(context.Context) error; Close() error; Health(context.Context) opinikit.Health }`.
- Produces: `func Map(ev opinikit.SignalEvent) (mdis.IncidentCandidate, bool)` — nama tipe sasaran ditentukan oleh butir 6.

- [ ] **Step 1: Tes gagal.** Tabel pemetaan: `KindBanjir` + wilayah "31.74" → kategori banjir dan kab/kota Jakarta Utara dengan sumber "opini"; event `withdrawn` → permintaan penarikan, bukan pembuatan; wilayah kosong → `ok=false` atau status "perlu verifikasi" sesuai keputusan butir 6; handler yang mengembalikan error membuat event tidak di-ack (diuji dengan engine palsu).
- [ ] **Step 2:** FAIL. **Step 3:** Implementasi dan pendaftaran layanan: `Start(ctx)` dijalankan di goroutine lifecycle MDIS, `Close()` pada shutdown, rahasia `InstanceKey` dari penyimpanan rahasia MDIS (bukan env mentah).
- [ ] **Step 4:** `go mod tidy && go build ./... && go test ./...` di MDIS — PASS; bandingkan `go.sum`/`go.mod` sebelum-sesudah dan catat setiap versi modul MDIS yang berubah di ADR-032. Commit di repo MDIS.

---

### Task 12: Pengemasan, panduan operasi, dan penutupan

**Files:**
- Create: `docs/integrasi-mdis/PANDUAN.md`
- Modify: `docs/VERSIONS.md`, `docs/PROGRESS.md`, `docs/SETUP-MANUAL.md`

- [ ] **Step 1:** Tulis `PANDUAN.md`: cara `go get`, `Config` dan sumber setiap nilainya, ekstensi Postgres yang dibutuhkan, folder `workers/` yang harus ikut dideploy dan `uv sync --frozen` per kanal, cara menambah akun sosial media **hanya** lewat `opini account add` atau halaman Operasional (tidak lewat chat), menjalankan `opini-gpu` sebagai sidecar pada schema yang sama (`OPINI_DB_URL` dengan `search_path`), dan apa yang terjadi saat kanal exit 12.
- [ ] **Step 2:** Verifikasi menyeluruh dan tempel keluarannya di PROGRESS bagian 4: `CGO_ENABLED=0 go build ./... && go vet ./... && staticcheck ./... && go test -p 2 ./... -count=1`; `go test ./pkg/opinikit ./internal/signal ./internal/store ./tests/mdisfit/... -count=1 -v`.
- [ ] **Step 3:** Review adversarial tiga lensa sesuai CLAUDE.md (kebenaran + keamanan data; kepatuhan KONSEP/PROMPT; performa) maks. dua putaran perbaikan. Perbarui PROGRESS bagian 1–6, catat ringkasan ukuran biner dan perubahan `go.mod` MDIS.
- [ ] **Step 4:** Commit dan tag: `git commit -am "MDIS opsi B: panduan dan verifikasi" && git tag mdis-b1-done`.

---

## Self-review

- **Cakupan:** setiap mode kegagalan Review Focus punya tes di task pemilik (1→T4, 2→T5/T8, 3→T4/T8, 4→T9, 5→T10, 6→T3). Batas ML/scraper/DB dinyatakan di awal dan di PANDUAN.
- **Konsistensi tipe:** `Kind`, `Evidence`, `Signal`, `Event`, `Store.UpsertEvidence` didefinisikan di Task 4–6 dan dipakai tanpa perubahan nama di Task 8–10; `opinikit.SignalEvent` (publik) hanya dibentuk di Task 10 dan dipakai Task 11.
- **Risiko terbuka (bukan TBD, perlu keputusan manusia):** nama modul (Task 0), kecukupan granularitas wilayah kab/kota untuk MDIS (Task 0 butir 6; gazetteer hanya kode+nama, tanpa koordinat), kelayakan role DB membuat ekstensi (Task 0 butir 2), lisensi repo (tidak ada berkas `LICENSE`).
- **Yang sengaja tidak ada:** UI Opini di dalam MDIS, sentimen/NER di proses MDIS, API HTTP baru (opsi A).

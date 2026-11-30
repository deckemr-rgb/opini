# Perbaikan review putaran 1 (M0a+M1)

Temuan lengkap: `docs/tasks/review-m1-r1.md` (R1..R29). Baca `docs/tasks/00-common.md` dulu. Setiap agen HANYA
mengubah file miliknya. Keputusan orkestrator (TIDAK perlu dikerjakan kode — sudah/akan jadi ADR):
R7 (prioritas portal, ADR-008), R8 (Telegram ditunda sampai pengguna membuat sesi, ADR-009), R14 (priority 3 mode
Riset, ADR-010), R15 (angka KPI 20 px di strip hasil demi ≤120 px, ADR-011), R4 (sesi pencarian terlihat oleh
seluruh tim yang login; coder melihat versi pseudonim, ADR-012).

## Agen A — privasi & job (file: `internal/search/cards.go`, `internal/search/routes.go`, `internal/search/stats.go`,
`internal/jobs/**`, `internal/ingest/upsert.go` + test terkait di paket itu)
- R1: pisahkan `canSeeSourceURL` (admin+peneliti) dan `canSeeAuthorIdentity` (admin saja); `viewer()` memuat Keys
  hanya untuk admin; setiap render yang mendekripsi identitas menulis `audit_log` (action `lihat_identitas`, ringkas:
  satu baris per permintaan halaman/koneksi SSE, bukan per kartu). Test: peneliti & coder tidak menerima nama hasil
  dekripsi (HTML halaman, SSE, /api/posts); peneliti tetap menerima source_url.
- R2: collect.go — run berstatus selesai/gagal → `river.JobCancel`; bedakan shutdown vs timeout job (timeout →
  selesaikan sebagian bila ada item, else failRun dengan `context.WithoutCancel`); ingestErr pada attempt terakhir
  → failRun. Test.
- R3: `stripHandle` fail-closed: URL tak ter-parse / tanpa host / profil → url_public = URL kanonik platform
  berbasis native_id (atau kosong + flag), buang query yang memuat id profil; test kasus tiktok/x/fb/ig.
- R5: KPI "sumber unik" memakai `survey_authors.author_hash` per scope sesi, bukan author_pk.
- R17/R25 (bagian cards.go & stats.go): ganti `cr.search_session_id::text = $2` dengan `cr.search_session_id = $2::uuid`.

## Agen B — hub/SSE/halaman/E2E (file: `internal/search/hub.go`, `internal/search/sse.go`, `internal/search/pages.go`,
`internal/search/search_live_test.go`, `internal/e2e/**`, `internal/collect/fixture/**`)
- R18: kursor polling maju benar (urut first_seen_at,pk; kursor = (ts, pk) terakhir yang DIPROSES, bukan hanya yang
  dikembalikan); rekonsiliasi tidak berhenti di 500.
- R23: sendNew hanya mengambil/merender pk yang akan dikirim (maks 24 per kanal yang belum penuh).
- R24: sinyal progress hanya bila ada perubahan (hash/versi run).
- R26: stats akhir dikirim segera setelah done (lewati throttle; satu lapis cache).
- R27: set updPKs penuh → setel reconcile.
- R28: hub memakai ctx server, ditutup saat shutdown; koneksi SSE dibatalkan saat Shutdown (`BaseContext`/
  `RegisterOnShutdown`).
- R21/R25 (pages.go): kueri Tautan & Media tanpa subquery berkorelasi (agregasi sekali, JOIN pada kolom berindeks);
  hapus cast `::text` pada uuid.
- R6: urutan kartu konsisten: snapshot terbaru/terbaik di depan; kartu inkremen disisipkan di AWAL track
  (`hx-swap="afterbegin"`) — TAPI tanpa menggeser layout: live.js agen C sudah tidak menyisipkan bila track penuh
  (24). Koordinasi: atribut `hx-swap` di hasil.templ milik agen C — kamu cukup memastikan SSE mengirim kartu
  terbaru dulu dan laporkan kebutuhan atribut di issues.
- R11: E2E batas TTFC 5 s (PROMPT); tambahkan mode `--live` yang mengukur TTFC dengan collector nyata (catat).
- R12/E2E coder: pemeriksaan "nama asli" hanya pada elemen nama sumber kartu (bukan judul/teks konten) dan
  kecualikan kartu berita (outlet = lembaga publik). card-30 gagal karena judul memuat "Liputan6".
- R13: pastikan post XSS DIRENDER di DOM (mis. jadikan item paling baru di kanal news fixture atau buka Explorer
  dengan query yang memuatnya), lalu periksa tidak ada `img[src=x]` dan tidak ada dialog.

## Agen C — UI/JS (file: `internal/web/views/**`, `web/static/js/**`, `web/styles/app.css`, `internal/search/varian.go`
(baru, daftar rute lewat `server.Extras` di init()), `data/varian_id.tsv` (baru), `tests/js/**`)
- CLS tersisa: E2E mencatat shift awal 0,30 pada ~444 ms: `div.layout-grid` dy=-26 dh=26, `section.section-card`
  dy=-26, `div.grid grid-cols-2 lg:grid-cols-4` (KPI) dy=-26, `span` strip progres dy=-26 → sesuatu setinggi 26 px
  DI ATAS strip progres/KPI berubah/hilang saat SSE pertama (cek header halaman hasil — subjudul/status, chip
  `data-search-status`, `data-channel-error` yang di-unhide/hide, atau elemen `hidden sse-swap` snapshot, atau
  `#live-announcer`). Temukan dan pesan ruangnya. Target CLS < 0,05. Font sudah preload + `font-display:optional`,
  `.carousel-track` min-height 380 px, rail "Baru masuk" tinggi tetap; live.js tidak menyisipkan bila track penuh.
- R16: pill "+N baru" berupa `<a>` ke Explorer terfilter (`/explorer?sid=..&ch=..`).
- R6: atribut track `hx-swap="afterbegin"` bila agen B mengirim kartu terbaru dulu (gunakan `afterbegin`; scroll
  posisi carousel dipertahankan → pastikan tidak menggeser layout vertikal).
- R9: uji echarts-wordcloud 2.1.0 dengan ECharts 6.1.0 (render di Chrome); bila jalan → word cloud + bar n-gram di
  chart "kata"; bila tidak → treemap + bar dan laporkan untuk ADR.
- R10: chip saran varian di hero Pencarian: `GET /api/varian?q=` (internal/search/varian.go) → saran dari kamus
  `data/varian_id.tsv` (sinonim/slang/hashtag umum isu kebijakan Indonesia, buatan sendiri, ≥150 baris) — LLM lokal
  menyusul (M5); chip bisa dicentang → field `variants`.

## Agen D — performa & aset (file: `internal/store/migrations/00002_*.sql`, `internal/server/middleware.go`,
`internal/server/*_test.go` terkait, `web/static/static.go`)
- R19: indeks `posts(image_hash)` (parsial WHERE image_hash IS NOT NULL), `posts(canonical_url)`,
  `posts(source_url)` hash/btree untuk R21, `collection_runs(search_session_id)` sudah ada (cek).
- R22: rute ekspor (`/export.csv`) dan unduhan besar tidak lewat TimeoutHandler (pola: path berakhiran `.csv`
  atau `/stream`) — streaming langsung.
- R29: aset statis: SVG & JSON ikut dikompres; pra-kompres gzip saat start (sekali, di memori) untuk aset ber-hash
  >1 KB dan layani dengan `Content-Encoding: gzip` bila diterima, tanpa kompres ulang per permintaan; aset statis
  tidak lewat TimeoutHandler buffer.
- Test: migrasi 00002 up/down di testpg; header Content-Encoding untuk echarts & sprite; ekspor tidak di-buffer.

# E2E M1 — pencarian live (`opini e2e`)

Harness `opini e2e` (paket `internal/e2e`, collector fixture `internal/collect/fixture`) menguji alur inti
M1 secara end-to-end di Chrome sungguhan dan mengukur anggaran kinerja PROMPT §3.9.

## Cara menjalankan

```powershell
# dari root repo (butuh Docker + Chrome); semua file sementara di E:\opini-data\tmp
go build -o bin\opini.exe .\cmd\opini
.\bin\opini.exe e2e                      # fixture testdata, headless, screenshot ke docs\screenshots
.\bin\opini.exe e2e --headful            # tampilkan jendela Chrome
.\bin\opini.exe e2e --live               # collector nyata (internet), tanpa post XSS
.\bin\opini.exe e2e --stream 20s --scroll 5s   # putaran cepat saat pengembangan
.\bin\opini.exe e2e --live --gpu --stream 45s --doc docs/E2E-live.md --out docs/screenshots/live   # + sentimen live (opini-gpu)
```

Opsi lain: `--out DIR` (screenshot), `--doc FILE` (Markdown hasil, kosong = tidak ditulis), `--query`,
`--fixture-delay` (jeda antar-item fixture, default 400 ms), `--chrome`, `--tmp`, `--testdata`.
Kode keluar 1 bila ada pemeriksaan gagal.

`--gpu`: setelah Postgres uji siap, container `opini-gpu` utama dihentikan sementara (GPU satu pemilik) dan
`opini-test-gpu-<acak>` (image `--gpu-image`, default `opini-gpu:dev`) dinyalakan pada DB uji yang sama; E2E menunggu log
"worker gpu berjalan". Pemeriksaan tambahan: dalam ≤ 15 s setelah kartu pertama, ≥ 80% kartu tampil berchip sentimen
(bukan "sentimen menyusul"), KPI "Sentimen bersih" terisi, dan chart sentimen punya seri bernilai > 0; setelah sesi selesai
semua post bertekst berlabel di DB (latensi & distribusi dicatat). Container uji dihapus dan `opini-gpu` dinyalakan lagi di akhir.

## Apa yang dilakukan

1. Menyalakan Postgres uji `opini-test-pg-<acak>` (pgvector/pgvector:pg17, data di tmpfs, dihapus di akhir) dan migrasi.
2. Konfigurasi terisolasi di `E:\opini-data\tmp\e2e-*` (kunci instans acak, bukan secrets produksi); pengguna
   `e2e-admin` (admin) & `e2e-coder` (coder) dengan kata sandi acak di memori.
3. `collect.Override` untuk `gdelt`, `gnews`, `ytdlp` (fixture dari `testdata/`, tanggal digeser ke "sekarang",
   jeda antar-item agar live) dan `portal` (post berjudul `<img src=x onerror=alert(1)>` di depan — prioritas portal + tanggal terbaru → pasti dirender —
   lalu ≤ 2 artikel nyata per situs dari `testdata/portal/*.html` lewat `portal.ParseHTML`).
   Collector fixture bertanda `Offline()`: worker tidak meng-enqueue thumbs/enrich_article/linkresolve untuk itemnya
   (tidak ada unduhan halaman/gambar situs asli; kartu memakai placeholder gambar). Pipeline lengkap diuji `--live`.
4. Server (`server.New` + `server.Extras`) dan worker River (`server.WorkerStarter`) in-process di 127.0.0.1:port-acak.
5. Satu proses Chrome (`UserDataDir` `E:\opini-data\tmp\chrome-e2e`), viewport 1536×730:
   login → `/pencarian` → "banjir Jakarta" mode Cepat → submit → time-to-first-card → scroll 10 s (p95 frame, long task)
   → chart ≥1 seri → streaming 60 s (CLS, node DOM, heap) → semua ChartCard aktif ≥1 seri → sesi selesai (DB)
   → tautan "Buka Sumber"/"Tonton" = `posts.source_url` DAN = URL golden tulisan tangan per item fixture (`internal/e2e/golden_urls.go`, bukan keluaran parser; hanya URL redirect Google News yang sudah di-resolve worker boleh beda; berita portal & GDELT serta YouTube wajib terwakili) → XSS
   → M3 peta provinsi: 38 provinsi di SVG, provinsi berwarna = provinsi `post_regions` sesi; klik provinsi teratas → panel
   kartu (semua kartu di provinsi itu menurut DB, jumlah = min(total, 24)) + kartu entitas terfilter (oob) + `?prov=` di URL;
   axe dengan filter aktif → chart entitas: state awal, lalu entitas tiruan (PER/NOR/GPE) disuntik ke tabel `entities` DB uji
   → "Hapus filter" → kartu entitas berisi tiga kelompok Orang/Organisasi/Lokasi → screenshot `m3-peta-*`
   → axe light/dark + screenshot (1536×730, 1280×600, 1920×960)
   → semua halaman menu → dasbor survei (survei dibuat dari post sesi): peta + entitas + klik provinsi, axe gelap & terang,
   screenshot `m3-survei-*` → tab coder (BrowserContext terpisah): kartu tanpa `source_url` (bila ≠ `url_public`) & nama asli (hanya di `.author-name` kartu non-berita; outlet berita = lembaga publik).
6. Sepanjang jalan: error konsol (`Runtime.exceptionThrown`, `Log.entryAdded` level error), pelanggaran CSP
   (listener `securitypolicyviolation` dipasang lewat `Page.addScriptToEvaluateOnNewDocument`), dialog JS
   (`Page.javascriptDialogOpening` → gagal). axe-core disuntik lewat `Runtime.evaluate` (tidak terkena CSP).

## Hasil terakhir

Dijalankan 2026-12-02 02:25 +07, mode **fixture**, durasi 1m39s, kueri "banjir Jakarta", stream 1m0s, scroll 10s.

| # | Pemeriksaan | Hasil | Nilai | Batas | Catatan |
|---|---|---|---|---|---|
| 1 | worker River in-process | LULUS | aktif |  | server.WorkerStarter dari paket jobs |
| 2 | login admin | LULUS | ok |  |  |
| 3 | axe /pencarian (light) | LULUS | 0 | 0 serius/kritis |  |
| 4 | redirect ke /pencarian/{id} | LULUS | /pencarian/b3d17ead-b2ef-487a-94cc-4fdc86b6d08c |  | 0.3 s setelah submit |
| 5 | time-to-first-card | LULUS | 1637 ms | ≤ 5s | submit → elemen [id^=card-] pertama di DOM (fixture) |
| 6 | frame p95 (scroll+streaming) | LULUS | 7.1 ms | ≤ 20 ms | 1342 frame dalam 10s |
| 7 | total long task (scroll+streaming) | LULUS | 63.0 ms | < 500 ms |  |
| 8 | chart live punya ≥1 seri | LULUS | 0.0 s setelah scroll |  |  |
| 9 | CLS (streaming) | LULUS | 0.0001 | < 0,05 | jendela 1m0s; total semua shift 0.0002 (4 entri) |
| 10 | node DOM | LULUS | 2814 | < 4000 | halaman hasil setelah streaming |
| 11 | heap JS | LULUS | 13.9 MB | < 150 MB | Runtime.getHeapUsage |
| 12 | ChartCard aktif ≥1 seri | LULUS | 8/8 | semua |  |
| 13 | sesi pencarian selesai | LULUS | selesai | selesai | gdelt:selesai(12) gnews:selesai(30) portal:selesai(10) telegram:gagal(0)[belum_tersedia] ytdlp:selesai(20) |
| 14 | tautan Buka Sumber/Tonton = URL asli DB | LULUS | 44/44 cocok | semua |  |
| 15 | tautan Buka Sumber/Tonton = URL asli golden (fixture) | LULUS | 44/44 cocok golden (news 24, youtube 20; collector: gdelt 7, gnews 7, portal 9, ytdlp 20; 0 via resolve) | semua; berita (portal & GDELT) & YouTube ≥1 |  |
| 16 | XSS judul <img onerror> ter-escape | LULUS | dirender, img[src=x]=false, dialog=0 | dirender, tanpa img[src=x] & dialog | kartu tampil; judul literal sebagai teks; rail Baru masuk tidak memuat judul |
| 17 | peta provinsi aktif (38 provinsi, ≥1 berwarna) | LULUS | 38 provinsi, 5 berwarna | 38, = provinsi di post_regions | DOM [31 32 11 13 36]; DB [31 32 11 13 36]; terpetakan 85% |
| 18 | klik provinsi memfilter kartu | LULUS | 31: 24 kartu (24 cocok DB) | 24 kartu, semua di provinsi | 88 ms; entitas prov="31"; URL ?prov=31  |
| 19 | axe hasil + filter provinsi (light) | LULUS | 0 | 0 serius/kritis |  |
| 20 | chart entitas: state awal tanpa NER | LULUS | data-entitas=0 | 0 (belum tersedia) atau 1 |  |
| 21 | chart entitas PER/ORG/LOC (data tiruan) | LULUS | Tokoh Uji, Lembaga Uji, Kota Uji | 3 kelompok berisi, filter terhapus | 34 ms  |
| 22 | axe hasil pencarian (light) | LULUS | 0 | 0 serius/kritis |  |
| 23 | axe hasil pencarian (dark) | LULUS | 0 | 0 serius/kritis |  |
| 24 | halaman menu terbuka (200) | LULUS | 12/12 | semua |  |
| 25 | dasbor survei: peta + entitas | LULUS | 38 provinsi, 5 berwarna, entitas=1 | 38, ≥1, 1 | klik 31 → kartu terfilter  |
| 26 | axe dasbor survei + filter (dark) | LULUS | 0 | 0 serius/kritis |  |
| 27 | axe dasbor survei + filter (light) | LULUS | 0 | 0 serius/kritis |  |
| 28 | axe /pencarian (dark) | LULUS | 0 | 0 serius/kritis |  |
| 29 | screenshot ditulis | LULUS | 10 |  | m3-peta-1536-light.png, m1-hasil-1536-light.png, m1-hasil-1280-light.png, m1-hasil-1920-light.png, m1-hasil-1536-dark.png, m3-peta-1536-dark.png, m3-survei-1536-dark.png, m3-survei-1536-light.png, m1-pencarian-1536-dark.png, m1-pencarian-1536-light.png |
| 30 | coder: kartu tanpa source_url/nama asli | LULUS | 44 kartu (20 non-berita dicek nama sumbernya), 12 dgn source_url≠url_public, 23 nama asli dicari | 0 bocor |  |
| 31 | error konsol | LULUS | 0 | 0 |  |
| 32 | pelanggaran CSP | LULUS | 0 | 0 |  |
| 33 | dialog JavaScript | LULUS | 0 | 0 |  |

Ringkasan: 33 lulus, 0 gagal (mode fixture, 1m39s).

Screenshot: `docs/screenshots/m1-*.png`.

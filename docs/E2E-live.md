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
   jeda antar-item agar live) dan `portal` (hanya post berjudul `<img src=x onerror=alert(1)>`: prioritas portal + tanggal terbaru → pasti dirender).
4. Server (`server.New` + `server.Extras`) dan worker River (`server.WorkerStarter`) in-process di 127.0.0.1:port-acak.
5. Satu proses Chrome (`UserDataDir` `E:\opini-data\tmp\chrome-e2e`), viewport 1536×730:
   login → `/pencarian` → "banjir Jakarta" mode Cepat → submit → time-to-first-card → scroll 10 s (p95 frame, long task)
   → chart ≥1 seri → streaming 60 s (CLS, node DOM, heap) → semua ChartCard aktif ≥1 seri → sesi selesai (DB)
   → tautan "Buka Sumber"/"Tonton" = `posts.source_url` → XSS → axe light/dark + screenshot (1536×730, 1280×600, 1920×960)
   → semua halaman menu → tab coder (BrowserContext terpisah): kartu tanpa `source_url` (bila ≠ `url_public`) & nama asli (hanya di `.author-name` kartu non-berita; outlet berita = lembaga publik).
6. Sepanjang jalan: error konsol (`Runtime.exceptionThrown`, `Log.entryAdded` level error), pelanggaran CSP
   (listener `securitypolicyviolation` dipasang lewat `Page.addScriptToEvaluateOnNewDocument`), dialog JS
   (`Page.javascriptDialogOpening` → gagal). axe-core disuntik lewat `Runtime.evaluate` (tidak terkena CSP).

## Hasil terakhir

Dijalankan 2026-12-01 03:20 +07, mode **live+gpu**, durasi 1m18s, kueri "banjir Jakarta", stream 45s, scroll 10s.

| # | Pemeriksaan | Hasil | Nilai | Batas | Catatan |
|---|---|---|---|---|---|
| 1 | worker gpu uji siap | LULUS | 5.8 s |  | opini-test-gpu-8e869854 (sesi ORT CUDA, DB uji sama) |
| 2 | worker River in-process | LULUS | aktif |  | server.WorkerStarter dari paket jobs |
| 3 | login admin | LULUS | ok |  |  |
| 4 | axe /pencarian (light) | LULUS | 0 | 0 serius/kritis |  |
| 5 | redirect ke /pencarian/{id} | LULUS | /pencarian/cf5c851f-5544-44a4-8c41-fa20d786cfae |  | 0.1 s setelah submit |
| 6 | time-to-first-card | LULUS | 569 ms | ≤ 5s | submit → elemen [id^=card-] pertama di DOM (collector nyata) |
| 7 | frame p95 (scroll+streaming) | LULUS | 7.1 ms | ≤ 20 ms | 1330 frame dalam 10s |
| 8 | total long task (scroll+streaming) | LULUS | 0.0 ms | < 500 ms |  |
| 9 | chart live punya ≥1 seri | LULUS | 0.0 s setelah scroll |  |  |
| 10 | sentimen live ≤ 15 s (chip ≥80%, KPI, chart) | LULUS | 2.7 s | ≤ 15 s | setelah kartu pertama: chip ≥80% 0.5 s (24/24 kartu), KPI 1.9 s ("-3"), chart 2.7 s; kini 48/48 kartu berchip |
| 11 | CLS (streaming) | LULUS | 0.0127 | < 0,05 | jendela 45s; total semua shift 0.0160 (10 entri) |
| 12 | node DOM | LULUS | 2443 | < 4000 | halaman hasil setelah streaming |
| 13 | heap JS | LULUS | 13.9 MB | < 150 MB | Runtime.getHeapUsage |
| 14 | ChartCard aktif ≥1 seri | LULUS | 7/7 | semua |  |
| 15 | sesi pencarian selesai | LULUS | selesai | selesai | gdelt:gagal(0)[galat] gnews:selesai(45) portal:selesai(115) telegram:gagal(0)[belum_tersedia] ytdlp:selesai(50) |
| 16 | sentimen: post berlabel (DB) | LULUS | 210/210 | semua | latensi post→label p50 0.32 s, p95 0.43 s, max 0.43 s; distribusi pos 11 · neu 182 · neg 17 |
| 17 | tautan Buka Sumber/Tonton = URL asli DB | LULUS | 48/48 cocok | semua |  |
| 18 | XSS judul <img onerror> ter-escape | LULUS | tidak dirender, img[src=x]=false, dialog=0 | dirender, tanpa img[src=x] & dialog | mode --live: post XSS tidak disuntikkan |
| 19 | axe hasil pencarian (light) | LULUS | 0 | 0 serius/kritis |  |
| 20 | axe hasil pencarian (dark) | LULUS | 0 | 0 serius/kritis |  |
| 21 | halaman menu terbuka (200) | LULUS | 12/12 | semua |  |
| 22 | axe /pencarian (dark) | LULUS | 0 | 0 serius/kritis |  |
| 23 | screenshot ditulis | LULUS | 6 |  | m1-hasil-1536-light.png, m1-hasil-1280-light.png, m1-hasil-1920-light.png, m1-hasil-1536-dark.png, m1-pencarian-1536-dark.png, m1-pencarian-1536-light.png |
| 24 | coder: kartu tanpa source_url/nama asli | LULUS | 48 kartu (24 non-berita dicek nama sumbernya), 0 dgn source_url≠url_public, 0 nama asli dicari | 0 bocor |  |
| 25 | error konsol | LULUS | 0 | 0 |  |
| 26 | pelanggaran CSP | LULUS | 0 | 0 |  |
| 27 | dialog JavaScript | LULUS | 0 | 0 |  |

Ringkasan: 27 lulus, 0 gagal (mode live+gpu, 1m18s).

Screenshot: `docs/screenshots/live/m1-*.png`.

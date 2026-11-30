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
```

Opsi lain: `--out DIR` (screenshot), `--doc FILE` (Markdown hasil, kosong = tidak ditulis), `--query`,
`--fixture-delay` (jeda antar-item fixture, default 400 ms), `--chrome`, `--tmp`, `--testdata`.
Kode keluar 1 bila ada pemeriksaan gagal.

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

Dijalankan 2026-12-01 02:59 +07, mode **live**, durasi 1m12s, kueri "banjir Jakarta", stream 45s, scroll 10s.

| # | Pemeriksaan | Hasil | Nilai | Batas | Catatan |
|---|---|---|---|---|---|
| 1 | worker River in-process | LULUS | aktif |  | server.WorkerStarter dari paket jobs |
| 2 | login admin | LULUS | ok |  |  |
| 3 | axe /pencarian (light) | LULUS | 0 | 0 serius/kritis |  |
| 4 | redirect ke /pencarian/{id} | LULUS | /pencarian/1552dbf8-ed81-4458-911f-c874de51e2f3 |  | 0.2 s setelah submit |
| 5 | time-to-first-card | LULUS | 680 ms | ≤ 5s | submit → elemen [id^=card-] pertama di DOM (collector nyata) |
| 6 | frame p95 (scroll+streaming) | LULUS | 7.1 ms | ≤ 20 ms | 1321 frame dalam 10s |
| 7 | total long task (scroll+streaming) | LULUS | 56.0 ms | < 500 ms |  |
| 8 | chart live punya ≥1 seri | LULUS | 0.0 s setelah scroll |  |  |
| 9 | CLS (streaming) | LULUS | 0.0003 | < 0,05 | jendela 45s; total semua shift 0.0005 (6 entri) |
| 10 | node DOM | LULUS | 2579 | < 4000 | halaman hasil setelah streaming |
| 11 | heap JS | LULUS | 13.9 MB | < 150 MB | Runtime.getHeapUsage |
| 12 | ChartCard aktif ≥1 seri | LULUS | 7/7 | semua |  |
| 13 | sesi pencarian selesai | LULUS | selesai | selesai | gdelt:gagal(0)[galat] gnews:selesai(45) portal:selesai(115) telegram:gagal(0)[belum_tersedia] ytdlp:selesai(50) |
| 14 | tautan Buka Sumber/Tonton = URL asli DB | LULUS | 48/48 cocok | semua |  |
| 15 | XSS judul <img onerror> ter-escape | LULUS | tidak dirender, img[src=x]=false, dialog=0 | dirender, tanpa img[src=x] & dialog | mode --live: post XSS tidak disuntikkan |
| 16 | axe hasil pencarian (light) | LULUS | 0 | 0 serius/kritis |  |
| 17 | axe hasil pencarian (dark) | LULUS | 0 | 0 serius/kritis |  |
| 18 | halaman menu terbuka (200) | LULUS | 12/12 | semua |  |
| 19 | axe /pencarian (dark) | LULUS | 0 | 0 serius/kritis |  |
| 20 | screenshot ditulis | LULUS | 6 |  | m1-hasil-1536-light.png, m1-hasil-1280-light.png, m1-hasil-1920-light.png, m1-hasil-1536-dark.png, m1-pencarian-1536-dark.png, m1-pencarian-1536-light.png |
| 21 | coder: kartu tanpa source_url/nama asli | LULUS | 48 kartu (24 non-berita dicek nama sumbernya), 0 dgn source_url≠url_public, 0 nama asli dicari | 0 bocor |  |
| 22 | error konsol | LULUS | 0 | 0 |  |
| 23 | pelanggaran CSP | LULUS | 0 | 0 |  |
| 24 | dialog JavaScript | LULUS | 0 | 0 |  |

Ringkasan: 24 lulus, 0 gagal (mode live, 1m12s).

Screenshot: `docs/screenshots/m1-*.png`.

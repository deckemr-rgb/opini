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
   jeda antar-item agar live) dan `portal` (kosong). Satu post berjudul `<img src=x onerror=alert(1)>` disisipkan di aliran gdelt.
4. Server (`server.New` + `server.Extras`) dan worker River (`server.WorkerStarter`) in-process di 127.0.0.1:port-acak.
5. Satu proses Chrome (`UserDataDir` `E:\opini-data\tmp\chrome-e2e`), viewport 1536×730:
   login → `/pencarian` → "banjir Jakarta" mode Cepat → submit → time-to-first-card → scroll 10 s (p95 frame, long task)
   → chart ≥1 seri → streaming 60 s (CLS, node DOM, heap) → semua ChartCard aktif ≥1 seri → sesi selesai (DB)
   → tautan "Buka Sumber"/"Tonton" = `posts.source_url` → XSS → axe light/dark + screenshot (1536×730, 1280×600, 1920×960)
   → semua halaman menu → tab coder (BrowserContext terpisah): kartu tanpa `source_url` (bila ≠ `url_public`) & nama asli.
6. Sepanjang jalan: error konsol (`Runtime.exceptionThrown`, `Log.entryAdded` level error), pelanggaran CSP
   (listener `securitypolicyviolation` dipasang lewat `Page.addScriptToEvaluateOnNewDocument`), dialog JS
   (`Page.javascriptDialogOpening` → gagal). axe-core disuntik lewat `Runtime.evaluate` (tidak terkena CSP).

## Status

Belum ada hasil resmi: harness dibangun paralel dengan agen BACKEND (`collect.Override`, `jobs`, `search.CreateSession`)
dan LIVE (rute `/api/search`, `/pencarian/{id}`, SSE). Jalankan `opini e2e` setelah gelombang 2 di-merge; perintah ini
menimpa bagian ini dengan tabel hasil dan menulis `docs/screenshots/m1-*.png`.

Verifikasi pra-merge (build tag `e2estub`, berkas stub tidak di-commit: rute palsu `POST /api/search` → 303 →
`/pencarian/<uuid>` yang merender etalase komponen; tanpa worker), `--stream 15s --scroll 4s`:

| Pemeriksaan | Hasil pra-merge |
|---|---|
| Postgres uji, migrasi, pengguna acak, server port acak | jalan; container dihapus di akhir |
| login admin, `/pencarian`, submit, redirect | lulus |
| time-to-first-card | 60 ms (render server-side stub) |
| frame p95 / total long task (scroll 4 s) | 7,1 ms / 53 ms |
| CLS / node DOM / heap JS | 0,0000 / 1.088 / 17,4 MB |
| ChartCard aktif ≥1 seri | 7/7 |
| axe `/pencarian` & halaman hasil, light & dark | 0 serius/kritis |
| 12 halaman menu | 12/12 status 200 |
| error konsol / CSP / dialog | 0 / 0 / 0 |
| tautan kartu vs DB, coder, sesi selesai | gagal seperti seharusnya: kartu etalase tidak ada di DB dan worker belum ada |

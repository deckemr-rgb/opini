# Gelombang 2 — agen E2E: `opini e2e` (chromedp) + pengukuran

Baca `docs/tasks/00-common.md`, `docs/tasks/w2-kontrak.md`, `docs/tasks/w2-backend.md`, `docs/tasks/w2-live.md`.
Agen backend & live bekerja PARALEL; kamu membangun harness yang bisa dijalankan setelah merge.

## File milikmu
`internal/e2e/**`, `cmd/opini/cmd_e2e.go`, `internal/collect/fixture/**` (collector fixture yang membaca
`testdata/gdelt`, `testdata/gnews`, `testdata/youtube` dan mengalirkan item dengan jeda kecil agar "live"),
`docs/screenshots/m1-*.png`, `docs/E2E.md` (hasil).

## Wajib
1. `opini e2e [--live] [--headful] [--out docs/screenshots]`: menyalakan Postgres uji `opini-test-pg-*` (pakai
   `testpg`-like helper non-testing), migrate, membuat user e2e (admin & coder) dengan password acak di memori,
   menjalankan server + worker in-process di port acak 127.0.0.1, `collect.Override` dengan collector fixture
   (kecuali `--live`), menyuntikkan satu post berjudul `<img src=x onerror=alert(1)>`.
2. Chrome via chromedp (`C:\Program Files\Google\Chrome\Application\chrome.exe`, `UserDataDir`
   `E:\opini-data\tmp\chrome-e2e`), viewport 1536×730 (juga 1280×600 & 1920×960 untuk screenshot).
   Skenario: login → `/pencarian` → isi "banjir Jakarta" mode Cepat → submit → ukur **time-to-first-card**
   (submit → elemen `[id^=card-]` pertama di DOM) → tunggu chart punya ≥1 seri → screenshot light & dark →
   periksa setiap `a` tombol "Buka Sumber"/"Tonton" punya href = URL asli dari DB → buka setiap halaman menu.
3. Pengukuran §3.9: 0 error konsol (`runtime.EventExceptionThrown`, `log.EventEntryAdded` level error), 0
   pelanggaran CSP (`securitypolicyviolation` listener via script file yang disuntik? — CSP melarang inline, jadi
   gunakan `page.AddScriptToEvaluateOnNewDocument` lewat CDP yang tidak terkena CSP), tidak ada dialog
   (`page.EventJavascriptDialogOpening` → gagal), node DOM < 4.000, heap JS < 150 MB (`runtime.GetHeapUsage`),
   CLS < 0,05 selama 60 s streaming (PerformanceObserver layout-shift via AddScriptToEvaluateOnNewDocument),
   p95 frame ≤ 20 ms & total long task < 500 ms selama 10 s scroll + streaming (rAF sampling + longtask observer),
   setiap ChartCard aktif punya ≥1 seri (`echarts.getInstanceByDom(el).getOption().series.length`).
   axe-core (`web/static/vendor/axe-core-4.14.1.min.js` disuntik via CDP) di Pencarian light & dark: nol
   pelanggaran `serious`/`critical`.
4. Coder: login sebagai coder → kartu tidak memuat source_url asli (bila berbeda dari url_public) / nama asli.
5. Output: tabel lulus/gagal + angka ke stdout dan `docs/E2E.md`; exit 1 bila gagal. Dokumentasikan cara jalan.
6. Karena backend/live belum di-merge di worktree-mu, pastikan paketmu dikompilasi terhadap API persis di
   w2-backend.md/w2-live.md (buat stub ber-build-tag `e2estub` yang tidak di-commit bila perlu). Verifikasi
   bagian yang bisa diuji sendiri (helper DB, collector fixture, parser metrik) dengan unit test.

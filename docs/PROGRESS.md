# PROGRESS

## 1. Status saat ini
**22 Desember 2026.** Opini dapat dijalankan di mesin yang hanya punya Docker lewat `deploy/docker-compose.app.yml`. Image memuat UI, worker CPU, yt-dlp dan worker Play Store. Pilihan Play Store di formulir Pencarian kini aktif bila worker `gplay` terdaftar; sebelumnya selalu nonaktif. Stack diuji di container Linux: healthy, login dan pencarian berjalan. Pengumpulan nyata belum teruji karena jaringan sesi memblokir portal, YouTube dan Google Play. Docker Desktop Windows juga belum teruji. [Panduan](SETUP-MANUAL.md)

**6 Desember 2026.** Worker Opini di Windows mempertahankan satu tab Chromium yang diminimalkan untuk pencarian TikTok berurutan dengan akun dan kredensial yang sama. Formulir Pencarian menawarkan kanal TikTok ketika kolektornya terdaftar. TikTok tetap dapat meminta verifikasi manual. Uji lokal memeriksa dua pencarian berturut-turut pada tab yang sama, isolasi profil saat ganti akun dan penghentian proses sesi saat worker selesai. [Panduan worker](../workers/tiktok/README.md)

**4 Desember 2026.** Pencarian TikTok berbasis cookie untuk `jokowi` (run 103, 08.12 WIB) menerima HTTP 200 dengan isi kosong. Run berakhir dengan `respons_kosong`, 0 video, akun tetap aktif. Build M6.3 membuka jalur TikTok Research API untuk proyek berizin. Alur pencarian ke River dan PostgreSQL teruji dengan dua halaman sintetis. Token proyek belum tersedia untuk uji live. [Konfigurasi dan batas cakupan](../workers/tiktok/README.md)

**3 Desember 2026.** Jeda kanal worker eksternal setelah exit 12 tersimpan melalui migrasi 00017. Worker baru dan halaman Operasional memakai tenggat PostgreSQL yang sama. Uji River memeriksa kanal lain tetap berjalan dan worker baru dapat mengumpulkan kembali setelah jeda berakhir. [Kontrak worker](KONTRAK-WORKER.md)

**Sesudah M6, 3 Desember 2026.** Kolektor Detik membaca dua komentar publik pada artikel d-8772952 setelah penambahan pembacaan pratinjau. Antara menghasilkan lima teks komentar dari artikel arsip 138260. Uji ulang Kaskus menghasilkan dua judul parsial. [Hasil lapangan](tasks/m6-kolektor.md)

**3 Desember 2026 — Uji GPU fisik M5 lulus.** RTX 4060 Laptop menjalankan SEA-LION dengan 36/36 lapisan di GPU dan enam dari enam post dianalisis. ONNX Runtime memuat CUDA execution provider untuk NLI. Brief sintetis lolos dengan skor 0,847 dan enam sitasi. Worker utama telah dipulihkan. [Pengukuran waktu, VRAM, dan bukti perangkat](tasks/m5-gpu-fisik.md)

**M6 terintegrasi di main.** Jaringan survei dan GEXF memakai pseudonim per survei. Komentar portal, Kaskus, linkcheck, arsip WARC, retensi dan restic tersedia melalui jalur aplikasi. Worker kolektor S2 melewati antrean GPU dalam pengujian. [Panduan, contoh GEXF dan tampilan](M6.md)
**3 Desember 2026 — M5 memenuhi kriteria terima pada data sintetis.** Hasil pencarian dapat disimpan sebagai survei dan dianalisis oleh SEA-LION lokal. Snapshot membekukan anggota, teks, label, versi model dan kodebuku serta metrik gerbang validasi dalam satu transaksi. Brief final bersitasi dan paket data enam format dapat dibuat dari snapshot yang sama. [Panduan dan contoh keluaran](M5.md)

**3 Desember 2026 — Integrasi M4.** Halaman Pencarian menampilkan klaster isu dan panel validasi. Dasbor survei menggunakan anotasi dan sampel prevalensi surveinya. Pengujian memakai data uji. Validasi riset nyata menunggu dua coder.

**3 Desember 2026 — M3 memenuhi ketiga kriteria terima.** Dari 11.649 post uji, 11.130 teranalisis penuh. P95 sentimen live selama batch 11,34 detik. Pada 10.000 teks, throughput encoder mencapai 110,1% dan e5 mencapai 102,3% dari M0b. Rincian komposisi data dan empat post yang melampaui 15 detik terdapat di `BENCH.md`.
**M0b SELESAI (tag `m0b-done`, 2026-12-02 00.10 WIB)**: semua sub-bench (1)–(7) terukur di docs/BENCH.md; temuan FTS (ADR-015) dan resolusi Google News (ADR-016) sudah diperbaiki. LLM bawaan SEA-LION E2B lewat Ollama (ADR-014).

**M2 bagian tanpa akun SELESAI (2026-12-02, digabung ke main)**: runner worker eksternal (Job Object, cancel stdin, exit 0/10–13, redaksi rahasia; ADR-017), pool akun generik dengan lease `FOR UPDATE SKIP LOCKED` (migrasi 00006), `opini account add`, worker Play Store (Node, google-play-scraper 10.1.4, fixture rekaman live publik), worker X (twscrape 0.21.1), TikTok (TikTokApi 7.3.6 + yt-dlp; ADR-018), Instagram (instagrapi 3.2.24; ADR-019), Facebook (facebook-gql-scraper 0.12.0; ADR-020), importer NDJSON 4CAT/Zeeschuimer `opini import` (ADR-021), halaman Operasional (status worker, kesehatan runner, pool akun + form akun; ADR-022). Kanal X/TikTok/IG/FB diuji dengan fixture anonim dari struktur respons pustaka + test kontrak; **uji live menunggu akun pengguna** dan tidak memblokir M3. Threads: instagrapi tidak mendukung → kanal tetap `belum_tersedia` (impor Zeeschuimer Threads tersedia).

**M1 SELESAI (tag `m1-done`, 2026-12-01 19.05 WIB).** M0a selesai (tag `m0a-done`), M0b(1) lulus.
Berita (portal/GDELT/GNews) + YouTube + collector Telegram (gotd; bukti live menunggu akun pengguna), pencarian live SSE,
Mode Riset (antrean `collect_riset`, bukti 7 hari 1.178 item unik, 0 duplikat), galeri, chart live, peta wilayah dari
geoparse (`internal/geo`, 38 provinsi + 514 kab/kota), sentimen live GPU, Explorer dasar, proksi gambar anti-SSRF.
Review adversarial M1 r2: 25 temuan terkonfirmasi, semuanya ditutup dengan test regresi (4 branch, digabung 19.00).

**M4 Isu (branch `wt/m4-isu`, 2026-12-02, ADR-M4-isu):** `ml/bertopic_fit.py` (BERTopic 0.17.4, embedding e5 M3
dipakai ulang, sampel ≤ 200 rb, seed tercatat; smoke sintetis 360 post → 3 topik, 0 outlier, 3,5 menit CPU),
`opini isu fit|assign|list|aktifkan`, penugasan centroid cosine di Go (loop worker, advisory lock), halaman kurasi
`/isu` (ubah nama/sembunyikan/gabung → `audit_log`), kartu "Klaster isu" + filter kartu di halaman Pencarian.

## 2. Langkah berikutnya
1. Uji lapangan M6 berikutnya mencakup koneksi dua laptop di tailnet, wake timer pada jam cadangan dan isi thread Kaskus. Validasi akademik untuk data riset nyata memerlukan anotasi dua coder.
2. M2 sisa (menunggu akun): uji live X/TikTok/IG/FB dengan akun cadangan, ganti fixture dengan rekaman nyata teranonim; worker Threads.
3. Riset rentang lampau: Detik/Kompas tidak mencapai 2 bulan lalu dalam 60 halaman, YouTube tanggalnya tak terverifikasi
   (bukti Okt: 70 item terverifikasi dari 391) → arsip sitemap portal / kedalaman khusus Riset.

## 3. Menunggu pengguna
- [MANUAL, M2] Akun media sosial cadangan (X, TikTok, Instagram, Facebook) → `opini account add --platform … --label …` atau form di Operasional; lalu `uv sync --frozen` per `workers/<kanal>` dan `npm ci` di `workers/playstore`. Tanpa ini kanal tsb. `belum_tersedia`/gagal login.
- [MANUAL, M4] Setelah embedding e5 (M3) terisi di DB utama: `.\bin\opini.exe isu fit` (run global, ±6–10 GB RAM untuk
  200 rb post, CPU), lalu kurasi di `/isu`. Sebelum itu kartu "Klaster isu" menampilkan petunjuk.
- [MANUAL] Buat admin: `.inopini.exe user add --username admin --role admin` (kata sandi diketik sendiri).
- [MANUAL] (c) NVIDIA Control Panel → CUDA – Sysmem Fallback Policy = Prefer No Sysmem Fallback.
- [MANUAL] (d) Power mode Best performance + lid "Do nothing" saat dicolok. PENTING: 1 Des laptop mati 2× (12.06, 13.45)
  karena masuk sleep lalu gagal bangun (Kernel-Power 41, SleepInProgress=5); atur sleep "Never" saat dicolok.
- [MANUAL] `.	asks.ps1 gpu-up` dengan image `opini-gpu:r2` (container GPU tanpa OPINI_INSTANCE_KEY; kode r2).
- [MANUAL, M4] `.\tasks.ps1 annotate-up` (Label Studio lokal 127.0.0.1:8081, token di secrets\labelstudio.env), buat akun
  coder dari UI LS, petakan `opini validasi coder --user <nama> --ls-user-id <id>`; lalu `opini validasi sampel|kirim|ambil`.
- [MANUAL, opsional] `powercfg /hibernate off` (admin) membebaskan 11 GB di C:; pindahkan pagefile ke E: (reboot).

## 4. Bukti verifikasi terakhir
**6 Desember 2026.** `pytest -q -p no:cacheprovider tests` dari `workers/tiktok` menghasilkan 78 lulus. Uji Chromium Windows dengan fixture mengembalikan hasil dari dua kueri pada tab yang sama dan memeriksa status jendela diminimalkan setelah setiap kueri. `GET /readyz` melaporkan `status=ok`, `db=true`, `migration=17` dan halaman masuk merespons HTTP 200.

Uji live dari formulir Pencarian, kueri `kuliner` dan run 132, mencapai verifikasi TikTok pada 02.00.47 WIB. Verifikasi melampaui batas waktu dua menit dan run berakhir dengan 0 hasil. Proses Chromium masih aktif setelah run berakhir. `go test ./internal/server -count=1` lulus.

- M6 Chrome memeriksa 41 alur pada fixture, termasuk render WebGL Sigma dan audit aksesibilitas halaman Jaringan dua tema. Unduhan GEXF diuji terpisah dengan autentikasi, penolakan peran coder, empat akun sintetis, lima simpul dan enam relasi. [Bukti dan contoh](M6.md)
- `TestResticRoundTrip` pada main memakai restic 0.20.0 dan PostgreSQL 17 sungguhan, lulus dalam 107,25 detik. Uji memeriksa sandi salah, kegagalan backup pengganti, pemulihan ulang dengan ledger pencabutan dan verifikasi isi repository. `deploy/schedule-backup.ps1` berhasil mendaftarkan tugas sementara pada Windows. Pemicu manual lewat Task Scheduler menghasilkan satu snapshot dengan kode keluar 0. Tugas uji kemudian dihapus. Log `E:/opini-data/logs/m6-main-restic.log`.
- Fixture Postgres dan Chrome memeriksa relasi komentar Detik/Antara ke induk, takedown dan cleanup dengan retry. Uji publik Kaskus menghasilkan dua judul parsial. Pada kedua artikel portal live, jumlah teks komentar yang berhasil diambil adalah nol. [Bukti kolektor](tasks/m6-kolektor.md) · [Bukti retensi](tasks/m6-retensi.md)
- `go test -p 2 ./...` lulus untuk 43 paket yang memiliki tes. `go vet ./...`, `staticcheck ./...`, build Windows dan build image Linux dengan tag Go `gpu,ORT` lulus. Tag milestone `m5-done`.
- Putaran akhir browser Chrome melewati 38 dari 38 pemeriksaan, termasuk promosi lewat tombol, pembuatan snapshot dan audit axe. Frame p95 7,2 ms, CLS 0,0002, DOM 2.839 node, heap JavaScript 14,1 MB. Tidak ditemukan galat konsol atau pelanggaran CSP. Laporan lokal `E:/opini-data/tmp/m5-integrasi-e2e.md`.
- Brief final dan paket enam format berasal dari snapshot 4 dengan 120 post serta label sintetis. Enam sitasi memiliki tujuan bukti di aplikasi, PDF dan DOCX. Hasil render dua halaman untuk kedua dokumen diperiksa. pyreadstat membaca kembali seluruh 1.200 nilai pada masing-masing berkas SPSS dan Stata, termasuk label sentimen dan status penarikan. [Berkas uji dan checksum](M5.md)
- Uji inferensi lokal menjalankan River, SEA-LION E2B dan ONNX mDeBERTa pada CPU. Skor dukungan klaim contoh 0,994. Pembuatan rencana sampel dan antrean untuk 10.000 post sintetis tanpa label/topik memerlukan 353 ms pada uji terpisah. Waktu ini mengukur perencanaan sebelum inferensi. Uji lanjutan CUDA fisik pada RTX 4060 tercatat di bagian 1.
- M5 snapshot: `go test -count=1 ./internal/snapshot` lulus pada PostgreSQL uji (termasuk 513 post lintas halaman). Browser fixture 35/35 lulus termasuk pembuatan snapshot dari dasbor, laporan `E:/opini-data/tmp/m5-snapshot-e2e.md`.

3 Desember 2026, main gabungan (tag `m3-done` dan `m4-done` pada revisi terverifikasi yang sama).
- `go test -p 2 -count=1 ./...`: 40 paket dengan tes lulus, nol gagal. Log `E:/opini-data/logs/opini-integrasi-final-test.log`.
- `go vet ./...`, `staticcheck ./...`, build native dengan `CGO_ENABLED=0`: exit 0.
- `opini-integrasi.exe e2e`: 34/34 lulus dalam 1 menit 34 detik. Nol galat konsol, pelanggaran CSP dan dialog JS. Laporan `E:/opini-data/tmp/opini-integrasi-e2e.md`.
- `m3-final-full-coverage.json`: 11.130 post teranalisis penuh. `m3-final-replay-latency.json`: 580/580 berlabel, p95 11,34 detik. Angka throughput per model di BENCH.md.

2026-12-03 — M4 di worktree integrasi: `opini e2e` fixture 34 lulus, 0 gagal, termasuk gerbang dasbor survei dan axe terang/gelap. `node --test tests/js/isu.test.mjs` 4 lulus; pytest BERTopic 7 lulus. Fit riil pada 900 vektor sintetis dengan seed 42 menghasilkan 3 topik, 900 penugasan dan 0 outlier. Log lokal ada di `E:/opini-data/logs/m4-integrasi-*`.

3 Desember 2026, pemeriksaan M3 pada DB uji dan build native:
- E2E fixture pada build M3 lulus 33/33 dalam 2 menit 2 detik. Uji seluruh paket menemukan pemeriksaan antrean Whisper yang peka terhadap perbedaan jam host dan DB. Setelah perbaikan, dua putaran TestTranskripDB lulus (19,913 s).
- `opini bench sentimen-live` pada DB uji tersimpan: 7 sesi dan 349 post layak selama batch, 349 berlabel, p95 7,77 detik, maksimum 155,12 detik.
- `go test ./internal/bench -run ^TestLiveSentimentLatency$ -count=1` lulus (4,715 s), termasuk skenario tanpa batch.
- `go build -p 1 ./cmd/opini`, `go vet ./...` dan `staticcheck ./...` berhasil sebelum E2E fixture. Docker build worker menjalankan vet dengan tag GPU/ORT.
- Pengujian integrasi promosi pada PostgreSQL mencakup transaksi, scope survei, penolakan promosi silang dan pengecualian transkrip.

2026-12-02 — main setelah gabung 6 branch M3 (gpuowner, embed-lang, ner, transkrip, ui, finetune; migrasi 00007–00010, ADR-023–030): `templ generate` + tailwind; `gofmt -l` kosong; `go build -p 1`, `go vet ./...`, `staticcheck ./...` bersih; `go vet -tags gpu` (jobs, nlp, bench, cmd/opini) bersih; `spritesubset -check` ok (sha VERSIONS diperbarui); `go test -p 1 -count=1 ./...` 34 paket ok; `opini e2e` fixture 33 lulus, 0 gagal.
2026-12-02 — main setelah gabung 8 branch M2: `templ generate` + tailwind tanpa perubahan; `gofmt -l` kosong; `go build -p 1`, `go vet ./...`, `staticcheck ./...` bersih; `spritesubset -check` ok (sprite diregenerasi, sha VERSIONS diperbarui); `go test -p 1 -count=1 ./...` 30 paket ok (exit 0; search 232 s); `opini e2e` fixture 25 lulus, 0 gagal (time-to-first-card 1,7 s, frame p95 13,9 ms, CLS 0,0039, 44/44 tautan golden).
2026-12-01 19.00 WIB — main setelah merge 4 branch r2 (`3354a6e`): `go build`, `go vet ./...`, `staticcheck ./...` bersih;
`go test -p 1 -count=1 ./...` lulus (exit 0); `opini e2e` fixture 25/25 lulus (golden URL 44/44: portal 9, GDELT 7,
GNews 7, YouTube 20; CLS 0,0001; p95 frame 16,7 ms). Review semantik pasca-merge (3 lensa): 0 temuan.
Riwayat sebelumnya:
```
> binopini.exe e2e --live --gpu --stream 45s   -> 27 lulus, 0 gagal (mode live+gpu, 1m19s)
  time-to-first-card 568 ms | sentimen live 1,9 s (chip >=80% 1,1 s, KPI 1,9 s, chart 1,9 s; 48/48 kartu berchip)
  DB: 210/210 berlabel; post->label p50 0,47 s, p95 1,21 s; pos 12 · neu 183 · neg 15 | CLS 0,0061
  sesi: portal 115, gnews 45, ytdlp 50, gdelt galat (timeout), telegram belum_tersedia | header DB/GPU/WORKER hijau
> opini migrate up (DB utama) -> versi skema 3 ; tasks.ps1 gpu-up -> opini-gpu image a675fcd51fb7, "worker gpu berjalan", detak gpu 0,5 s
```
2026-12-01 ~03.10 WIB, setelah perbaikan review r1 + fix regresi YouTube:
```
> go build ./... ; go vet ./... ; staticcheck ./...   -> BUILD_OK VET_OK SC_OK
> go test -count=1 -p 2 ./...   -> 21/21 paket ok (auth, collect/*, doctor, e2e, imgproxy, ingest, jobs,
  netsafe, nlp, pseudo, search, server, store, web, web/views, ...)
> binopini.exe e2e            (fixture, streaming 60 s)  -> 24 lulus, 0 gagal
  time-to-first-card 561 ms | frame p95 7,1 ms | long task 83 ms | CLS 0,0001 | DOM 2.429 | heap 13,6 MB
  XSS dirender & ter-escape, dialog 0 | coder tanpa source_url/nama asli | 44/44 tautan = URL DB | CSP 0 | konsol 0 | axe 0
> binopini.exe e2e --live     (internet nyata, "banjir Jakarta")  -> 24 lulus, 0 gagal
  time-to-first-card 710 ms | CLS 0,0003 | portal 115, gnews 45, ytdlp 50, gdelt gagal (timeout), telegram belum_tersedia
> tasks.ps1 up  -> /readyz {"status":"ok","db":true,"migration":2}; worker collector=gdelt,gnews,portal,ytdlp
```
Riwayat bukti sebelumnya: gelombang 1 (16/16 paket), M0b(1) GPU 1.307 vs 30,2 post/dtk (≈43×, CUDAExecutionProvider).

## 5. Utang teknis
- E2E "tautan = URL asli DB" membandingkan dengan DB, bukan dengan URL mentah collector → regresi R3 (YouTube ?v= hilang) lolos sampai uji coder; tambahkan cek terhadap fixture.
- Review r1 minor tersisa: R20 (stats 10 query/2 s, berat di sesi besar), sprite Lucide 627 KB belum di-subset, axe-core ikut di-embed.
- GDELT timeout dari jaringan ini; gnews tidak ter-resolve (ADR-008).
- C: 9,1 GB (pagefile.sys 30,7 GB system-managed).
- `setup-e-drive.ps1 -DryRun` tetap membuat `E:\opini-data\logs` (untuk menulis log) — kecil, dibiarkan.
- `sparseVhd=true` hanya berlaku untuk VHDX baru; VHDX Docker lama (96 GB) perlu kompak manual via diskpart (dengan persetujuan).

## 6. Riwayat milestone
- 3 Desember 2026 — M6 selesai lokal (tag 'm6-done'). Seluruh 50 paket Go yang memiliki tes lulus, begitu pula vet, staticcheck dan 41/41 pemeriksaan Chrome. Pada aliran pencarian fixture, waktu frame p95 7,1 ms, CLS 0,0025, heap 14,1 MB dan DOM 2.838 elemen. Pada RTX 4060, image final M6 menganalisis 6/6 post dan menghasilkan brief dengan enam sitasi serta skor entailment 0,847. [Laporan GPU](tasks/m5-gpu-fisik.md)
- 3 Desember 2026 — M5 terintegrasi di main. Uji akhir pada image `opini-gpu:m5` menganalisis 6/6 post melalui River dan Ollama lokal, dengan waktu inferensi tertagih 36,76 detik. Contoh brief, tautan bukti, paket data dan hasil pemeriksaan browser tercatat di atas.
- 2026-12-02 — M2 bagian tanpa akun digabung: 8 branch (runner, playstore, x, tiktok, ig, fb, import, ops), migrasi 00007→00006, ADR M2 dinomori 017–022; build/vet/staticcheck/test penuh + E2E fixture (lihat §4).
- 2026-12-02 — M4 statistik (wt/m4-stat): α Krippendorff nominal/ordinal (cocok Krippendorff 2011 + 12 kasus `krippendorff==0.8.1`), F1 per kanal/bahasa, ACC/PACC, bootstrap per penulis, gerbang 0,80/0,667; panel "Sentimen terkoreksi" + badge gerbang di halaman hasil (ADR-M4-gerbang-validasi). Halaman survei tinggal memanggil `validasi.Hitung` dengan `Scope{SurveyID}`.
- 2026-12-02 00.10 — M0b selesai (tag m0b-done): e5 16× CPU, SEA-LION E2B 6.193 klasifikasi/jam, whisper turbo 39× real-time, Postgres 1 juta post (FTS p95 hangat 0,12 s setelah ADR-015), RAM puncak +0,6 GiB, uji 30 menit lulus; Google News 20/20 ter-resolve (ADR-016).
- 2026-12-01 19.05 — M1 selesai (tag m1-done): review r2 (25 temuan) → 4 agen perbaikan (riset, telegram, gpu-jobs, geo) → merge + test penuh + E2E 25/25. Dua kali terputus karena laptop sleep.
- 2026-12-01 03.27 — Sentimen live GPU (opini-gpu, antrean gpu) + E2E --gpu 27/27; status header via detak; deck presentasi & DEMO.md.
- 2026-12-01 03.10 — M0a selesai (tag m0a-done): gelombang 1 (7 agen) + gelombang 2 (4 agen) + review adversarial 3 lensa (29 temuan) + 1 putaran perbaikan (4 agen) + fix regresi YouTube.
- 2026-12-01 02.00 — M0b(1) LULUS: encoder ONNX di GPU 43× CPU.
- 2026-12-01 — Langkah 0 (commit `16060b0`). M0a langkah 2–3 + CHECKLIST.

---

## Lampiran A — Ringkasan pemahaman (§9.1, ≤25 baris)
1. Opini = web app riset opini publik untuk peneliti akademik Indonesia; gratis, lokal di satu laptop, skala jutaan post.
2. Inti UX: Pencarian keyword → kartu bergambar per kanal mengalir live via SSE (htmx-ext-sse), KPI + ECharts ter-update ~2 dtk.
3. Kanal: berita (+komentar), YouTube, X, TikTok, IG, FB, Threads, Telegram, Kaskus, Play Store; target jujur per kanal (KONSEP §7).
4. `opini.exe` Go native (CGO_ENABLED=0): serve/worker/migrate/doctor/bench/e2e/…; templ+htmx+Tailwind v4 standalone.
5. GPU hanya lewat `opini-gpu` (kode sama, linux tag `gpu`, hugot ORT CUDA) di Docker; antrean River `gpu` MaxWorkers=1.
6. Ollama (SEA-LION v5 9B) + whisper-server native, dipanggil dari container via host.docker.internal; aturan VRAM ketat.
7. Satu DB: Postgres 17 + pgvector (named volume) + River; tanpa Redis/Kafka; `pg_notify` worker→serve untuk live.
8. Python/Node hanya scraper sosial & ML batch, via kontrak JSONL (stdin Request, stdout item/checkpoint/done, exit 0/10–13), Job Object.
9. Model data KONSEP §6 + ADR-001: post_pk bigserial, UNIQUE(platform,native_id), tanpa partisi; identitas penulis HMAC per scope.
10. Privasi UU PDP: pseudonim ≠ anonim, crypto-shredding, url_public, masking regex sebelum ekspor/LLM, bind 127.0.0.1.
11. Gambar selalu via proksi `/img/{sha256}` (anti-SSRF dial-level, JPEG 480 px, ≤300 ms) karena CSP `img-src 'self'`.
12. Metodologi: run_items + coverage (masking tren), snapshot sha256, validasi α (≥0,80 terbit), F1 per kanal, koreksi ACC/PACC, bootstrap per penulis.
13. Brief: sitasi bertipe [p:][s:][d:][r], angka disisipkan Go, entailment NLI ONNX, kutipan verbatim, Quarto PDF/DOCX.
14. UI: light glassmorphism ala referensi (sidebar mengambang, KPI, carousel, MediaCard, rail notifikasi, avatar grid) dengan token §5.1 persis; merek "Opini".
15. Anggaran kaca: backdrop-filter hanya untuk sidebar/header/hero/SectionCard/ChartCard/drawer/modal; mode glass-lite.
16. Ukur wajib: p95 frame ≤20 ms, CLS <0,05, DOM <4.000, heap <150 MB, 0 error konsol/CSP, axe nol serius.
17. Milestone: M0a scaffold → M0b go/no-go GPU + bench → M1 inti + Pencarian live (berita/YT/Telegram) → M2 kanal Python
    → M3 pengayaan GPU → M4 isu+validasi → M5 LLM+brief+ekspor → M6 lanjutan.
18. Proses: verifikasi sebelum klaim; review adversarial 3 lensa per milestone; tag git per milestone; ADR untuk tiap penyimpangan.
19. Batas keras: tidak ada tulis ke C:, rahasia hanya di `E:\opini-data\secrets\`, destruktif hanya dengan persetujuan, test di `opini-test-*`.
20. Keadaan laptop berbeda dari asumsi prompt: Docker sudah di E:, Node/uv/ffmpeg sudah ada → ADR-002..005.

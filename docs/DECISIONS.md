# DECISIONS — ADR singkat (konteks → keputusan → konsekuensi)

## ADR-001 — Identitas penulis per scope (DISETUJUI di PROMPT §7)
Lihat `docs/PROMPT.md` §7. Ringkas: `authors_private(author_pk, platform, handle_enc, handle_lookup,
profile_url_enc, location_text_enc)`; `posts.author_pk`; `survey_authors(scope_id, author_pk, author_hash =
HMAC-SHA256(kunci_scope, platform:handle))`; view analisis/coder/ekspor hanya memakai `author_hash`.
`search_sessions`, `collection_runs` (CHECK tepat satu dari search_session_id/survey_id), `collections`,
`collection_posts`, `post_links`, `img_cache`, `users`.

## ADR-002 — Env var cache Playwright/npm yang sudah di E: dipertahankan (2026-12-01)
- **Konteks:** sebelum setup, `PLAYWRIGHT_BROWSERS_PATH=E:\.cache\ms-playwright` dan
  `npm_config_cache=E:\.cache\npm` sudah diset pengguna untuk proyek lain. PROMPT meminta `E:\ms-playwright`
  dan `E:\npm-cache`.
- **Keputusan:** `setup-e-drive.ps1` mempertahankan nilai lama yang sudah di E: (tujuan PROMPT — tidak ke C: —
  terpenuhi), kecuali dijalankan dengan `-ForceOverride`. Nilai yang mengarah ke C: atau kosong tetap diganti.
- **Konsekuensi:** cache browser/npm proyek lain tidak terunduh ulang. `opini doctor` memeriksa "di E:",
  bukan string persis.

## ADR-003 — Lokasi disk Docker `E:\DockerDesktopWSL`, bukan `E:\docker` (2026-12-01)
- **Konteks:** Docker Desktop sudah memakai `CustomWslDistroDir=E:\DockerDesktopWSL\DockerDesktopWSL`;
  `docker_data.vhdx` 96 GB sudah di E:.
- **Keputusan:** tidak dipindah. Memindah VHDX 96 GB tidak memberi manfaat dan berisiko bagi data proyek lain.
- **Konsekuensi:** verifikasi (a) dan `opini doctor` mencari `*.vhdx` di lokasi dari `settings-store.json`
  (fallback `E:\docker`, `E:\DockerDesktopWSL`).

## ADR-004 — Node, uv, ffmpeg yang sudah terpasang dipakai apa adanya (2026-12-01)
- **Konteks:** Node v22.23.0 (LTS), uv 0.12.0, dan ffmpeg 8.1.1 sudah ada di bawah `C:\Users\LENOVO\AppData\Local`
  (dipasang sebelum proyek ini). PROMPT mengasumsikan Node belum ada dan ffmpeg diekstrak ke `E:\tools\ffmpeg`.
- **Keputusan:** tidak menginstal ulang (instal ulang justru menambah pemakaian disk). Larangan "jangan menginstal
  ke C:" berlaku untuk instalasi BARU. Cache/data alat-alat ini tetap diarahkan ke E: lewat env var.
- **Konsekuensi:** `opini doctor` melaporkan versi + path dan hanya memperingatkan (bukan gagal) bila binary di C:;
  cache/model/venv di C: tetap dianggap gagal.

## ADR-006 — Worktree manual untuk Workflow paralel (2026-12-01)
- **Konteks:** `isolation:'worktree'` menolak berjalan karena sesi VS Code memakai `e:\Superapp\opini` (huruf
  kecil) sedangkan git melaporkan `E:/Superapp/opini`. Pengguna meminta percepatan.
- **Keputusan:** orkestrator membuat worktree sendiri `git worktree add -b wt/<agen> E:/opini-wt/<agen> main`
  dan setiap agen diberi path absolutnya; merge manual satu per satu.
- **Konsekuensi:** isolasi tetap per folder; agen wajib memakai path absolut. Worktree dihapus setelah merge.

## ADR-007 — Go dipasang dari zip resmi, bukan MSI (2026-12-01)
- **Konteks:** pengguna meminta percepatan; MSI butuh klik pengguna.
- **Keputusan:** orkestrator mengunduh `go1.27.4.windows-amd64.zip` dari go.dev (sha256 dari
  `go.dev/dl/?mode=json` cocok), ekstrak ke `E:\tools\go`, tambah `E:\tools\go\bin` ke PATH user.
- **Konsekuensi:** pembaruan Go = ganti folder. GOROOT otomatis `E:\tools\go` (diverifikasi `go env`).

## ADR-008 — Kanal berita: portal diutamakan, GDELT & Google News pelengkap (2026-12-01)
- **Konteks:** §5.4C menetapkan urutan GDELT > Google News RSS > portal. Uji live 2026-12-01 dari laptop ini:
  GDELT membalas 429 / `{}` / TLS timeout (11–36 s) dan menolak `sourcecountry:IDN` (yang diterima
  `sourcecountry:indonesia`); tautan Google News RSS memakai ID terenkripsi baru yang tidak bisa di-resolve tanpa
  endpoint internal (0/5). Halaman pencarian portal server-rendered: detik, kompas, antara, republika, sindonews
  menghasilkan 30–40 item/portal, 100% bergambar, 1,2–2,3 s (tribun & cnnindonesia butuh JS, tempo/inews 403,
  liputan6 redirect).
- **Keputusan:** kanal news menjalankan ketiganya paralel (portal + gdelt + gnews); kartu diurutkan portal > gdelt >
  gnews karena hanya portal yang memberi URL artikel asli + gambar secara andal. Daftar portal = yang terbukti jalan.
  gnews tetap `url_resolved=false` (tautan news.google.com mengalihkan di browser).
- **Konsekuensi:** target kartu pertama < 5 s tercapai lewat portal. Parser portal rentan perubahan layout → fixture
  HTML per portal + test; cnnindonesia/tribun via chromedp di M6.

## ADR-009 — Telegram ditunda sampai pengguna membuat sesi akun (2026-12-01)
- **Konteks:** collector Telegram (gotd) wajib di M1, tetapi butuh sesi MTProto dari `opini account add --platform
  telegram` dengan OTP yang diketik pengguna sendiri (§2.5) — belum tersedia malam ini (demo 09.00).
- **Keputusan:** kanal Telegram tampil di UI dengan run `gagal/belum_tersedia` + pesan cara mengaktifkan; collector
  gotd + `account add` dikerjakan setelah demo. M1 TIDAK di-tag `m1-done` sebelum Telegram selesai.
- **Konsekuensi:** kriteria M1 "berita, YouTube, Telegram" baru terpenuhi sebagian; dicatat di PROGRESS.

## ADR-010 — Priority River: mode Cepat 1, mode Riset 3 (2026-12-01)
- **Konteks:** §5.4C menulis fan-out "priority 1"; §5.4C "Sentimen live" memakai priority 3–4 untuk batch survei.
- **Keputusan:** sesi mode Cepat = priority 1; fan-out mode Riset (per hari, ribuan item, berjalan di latar) =
  priority 3 agar tidak menahan pencarian interaktif lain.
- **Konsekuensi:** pencarian cepat selalu didahulukan.

## ADR-011 — Angka KPI di strip halaman hasil 20 px (2026-12-01)
- **Konteks:** §5.1 angka KPI 28–32 px; §5.2 strip progres + KPI ≤ 120 px agar galeri terlihat di 600–730 px.
- **Keputusan:** halaman hasil memakai KPI ringkas (angka 20 px/800); KpiCard penuh (28 px) dipakai di Beranda dan
  halaman lain.
- **Konsekuensi:** galeri terlihat di 1536×730 dan 1280×600.

## ADR-012 — Sesi pencarian terlihat oleh seluruh tim yang login (2026-12-01)
- **Konteks:** `search_sessions.created_by` tersimpan tetapi tidak membatasi akses; aplikasi dipakai satu tim riset di
  laptop lokal (bind 127.0.0.1).
- **Keputusan:** semua pengguna login boleh membuka sesi pencarian tim (kolaborasi). Pembatasan tetap per PERAN:
  identitas asli penulis hanya admin (diaudit), source_url hanya admin/peneliti, coder melihat url_public + pseudonim.
- **Konsekuensi:** bila nanti multi-tim (S2/S3), tambahkan kepemilikan/ACL per sesi.

## ADR-005 — GOROOT di `E:\tools\go`, GOPATH `E:\go` (2026-12-01)
- **Konteks:** MSI Go default ke `C:\Program Files\Go` (melanggar §2.9). GOPATH sudah `E:\go`; GOROOT tidak boleh
  sama dengan GOPATH.
- **Keputusan:** pengguna memilih folder `E:\tools\go\` di wizard MSI. `setup-e-drive.ps1` menambah `E:\go\bin` ke
  PATH user (untuk `templ`, `sqlc`, `goose`, `staticcheck` hasil `go install`).
- **Konsekuensi:** `opini doctor` memeriksa `go env GOROOT` berada di E:.

## ADR-013 — Kanal berita & kedalaman mode Riset: penundaan pelengkap 6 s, GNews dilewati di Riset, kedalaman per mode (2026-12-01)
Amandemen ADR-008 (yang menulis "ketiganya paralel") dan pelengkap ADR-010.
- **Konteks:** (1) Kartu GDELT/GNews tanpa gambar memenuhi 24 slot carousel sebelum portal (bergambar, URL asli)
  sempat mengisi. (2) Di mode Riset, tautan perantara Google News (native_id = URL news.google.com, belum
  di-resolve) membuat artikel yang sama dengan hasil portal menjadi baris ganda: percobaan 1 bukti Riset
  (docs/RISET-BUKTI.md) memberi **27 judul identik** pasangan gnews+portal. (3) Review M1 r2 (K-07, P-11, F/P-1,
  F/P-2): kedalaman Riset (paging dalam portal, 4 pencarian yt-dlp) dipicu besarnya Limit — mode Cepat dengan
  target besar ikut lambat; target Riset berlaku penuh untuk setiap run varian (8 varian → 36 proses yt-dlp);
  job Riset panjang memonopoli 6 slot antrean collect dan limiter portal FIFO bersama.
- **Keputusan:**
  - Bila collector `portal` ikut berjalan, job gdelt/gnews dijadwalkan `search.PelengkapDelay` = 6 s setelah
    sesi dibuat (semua mode). Urutan tampilan tetap portal > gdelt > gnews.
  - Mode Riset melewati GNews bila collector `portal` terdaftar (`risetSkipGNews`); mode Cepat tetap memakainya.
  - Kedalaman ditentukan MODE, bukan target: `collect.Request.Deep` / `jobs.CollectArgs.Deep` = mode Riset DAN
    query utama (tanpa varian) DAN collector portal/ytdlp. Run varian Riset dan semua run Cepat memakai jalur
    dangkal (portal `DefaultMaxPages`, YouTube `ytsearch≤100`) berapa pun target-nya. Target slider Cepat
    (10–2000) tidak diubah di sini (form bukan milik agen ini); target besar di Cepat kini hanya menaikkan batas
    item, tidak memicu paging dalam.
  - Run Deep masuk antrean terpisah `collect_riset` (MaxWorkers 2); worker yang mengonsumsi `collect` juga
    mengonsumsi `collect_riset`. Limiter portal punya dua kelas: run Cepat `Wait` (FIFO), paging Riset `WaitLow`
    (hanya mengambil slot bebas yang tidak ditunggu run Cepat) — run Cepat paling lama menunggu ±1 interval.
  - Proses yt-dlp dibatasi semafor global 2 per proses; tiap pencarian ≤ 100 s; hasil tiap pencarian langsung
    dikirim (tidak ditahan sampai 4 pencarian selesai).
  - Portal 429/403: limiter bersama ditunda (Retry-After atau 60 s) dan circuit breaker portal terbuka ≥ 5 menit
    sehingga run lain (varian/sesi lain) berhenti mencoba portal itu. Run yang tertahan breaker menerima jenis galat
    yang sama dengan pemicunya: dibuka 429 → `ErrRateLimit`, dibuka 403 → `ErrBanned` (429 sesudahnya tidak
    menurunkan breaker 403 menjadi rate limit).
  - Rentang Riset di masa lalu: halaman portal yang seluruhnya lebih baru dari `until` dilewati (tidak menghentikan
    paging, maks 60 halaman; bila rentang tak tercapai → galat eksplisit). YouTube memakai operator kueri
    `after:`/`before:` dan perkiraan tanggal kasar di luar rentang dicatat `unknown` alih-alih membuang video.
    Video seperti itu TIDAK dihitung sebagai item dalam rentang: `opini riset-bukti` memisahkan tiap item sesi ke
    kelas `dalam_rentang` (exact/relative di dalam rentang, day ±1 hari), `tanggal_tak_terverifikasi` (created_at
    kosong/presisi unknown) dan `luar_rentang`, per collector dan total; angka bukti utama = `dalam_rentang`.
- **Konsekuensi:** carousel terisi kartu bergambar dulu; kartu GDELT/GNews baru dikoleksi ≥ 6 s setelah submit.
  Sesi Riset tidak memakai Google News (sumber §5.4C no. 2) selama portal tersedia — cakupan berita Riset =
  portal + GDELT. Varian Riset dangkal (cakupan varian lebih sedikit, tetapi beban tidak berlipat per varian).
  Riset bisa lebih lama mengantre (2 slot) tetapi tidak lagi menahan Cepat.

## ADR-014 — LLM bawaan SEA-LION E2B, setelan hemat Ollama, OLLAMA_HOST loopback (2026-12-01)
- **Konteks:** PROMPT M0b(3) meminta Qwen-SEA-LION-v5-9B Q4_K_M dengan cadangan E2B bila tidak muat dalam 6,5–7 GB.
  Bench (BENCH.md M0b(3)) menunjukkan 9B **muat 100% di GPU** (34/34 layer), tetapi VRAM seluruh GPU naik dari 2,9 ke
  7,8 GB dari 8,2 GB, sehingga tersisa ±370 MiB. Itu di atas anggaran 6,5–7 GB dan melanggar aturan cadangan "kebutuhan +
  500 MB" (§3). 9B juga 37 token/detik (2.085 klasifikasi/jam). E2B menghasilkan 91 token/detik (6.193 klasifikasi/jam),
  VRAM puncak 5,2 GB, dan sama-sama 100% JSON valid. Pengguna meminta laptop tidak dibebani berlebihan.
- **Keputusan:**
  - Model bawaan `sealion-e2b:q4_k_m` (Gemma-SEA-LION-v5-E2B Q4_K_M), dapat diganti lewat `OPINI_LLM_MODEL`
    (`config.DefaultLLMModel`, `config.Config.LLMModel`). `sealion-9b:q4_k_m` tetap terpasang untuk pemakaian manual
    sampel kecil, tidak dijadikan bawaan. Model dipasang dari GGUF unduhan langsung + `ollama create` karena
    `ollama pull hf.co/...` gagal di CDN Xet (VERSIONS.md).
  - Permintaan klasifikasi selalu `think:false` (kedua model punya kapabilitas thinking; Gemma default true) dan
    `format` = JSON schema, 5–10 post per prompt, `num_ctx` 4096, `temperature` 0. Keluaran divalidasi ulang
    (`llm.ValidateClassification`) karena skema tidak bisa membatasi jumlah kata.
  - Setelan hemat Ollama (env pengguna, diatur pengguna/orkestrator, jangan diubah agen):
    `OLLAMA_MODELS=E:\opini-data\models\ollama` (semua di E:), `OLLAMA_MAX_LOADED_MODELS=1` (VRAM 8 GB tidak cukup
    untuk dua model + desktop), `OLLAMA_NUM_PARALLEL=1` (satu KV cache; antrean `gpu` memang `MaxWorkers=1`),
    `OLLAMA_KEEP_ALIVE=2m` (VRAM cepat kembali untuk ONNX/whisper; permintaan tidak mengirim `keep_alive` sendiri
    dan job ONNX tetap memaksa `keep_alive:0`), `OLLAMA_CONTEXT_LENGTH=4096` (cukup untuk 10 post + jawaban;
    KV cache kecil), `OLLAMA_FLASH_ATTENTION=1` + `OLLAMA_KV_CACHE_TYPE=q8_0` (KV cache ±separuh fp16).
  - `OLLAMA_HOST` cukup `127.0.0.1:11434` (bawaan). Docker Desktop meneruskan `host.docker.internal` ke loopback host,
    sehingga opini-gpu tetap terjangkau (diverifikasi orkestrator dengan `curl` dari container). `0.0.0.0` membuka
    port 11434 tanpa autentikasi ke seluruh LAN, jadi tidak dipakai. Ini mengubah saran PROMPT §M0a ("atur
    `OLLAMA_HOST=0.0.0.0:11434`"). Teks perbaikan `opini doctor` (`doctor.OllamaContainerFix`) kini menyarankan
    127.0.0.1 + host.docker.internal dan diuji tidak menyarankan 0.0.0.0.
- **Konsekuensi:** Kapasitas LLM ±6.000 klasifikasi/jam per GPU (sintetis, 8 post/prompt). Embedding per-layer E2B
  memakan ±2,1 GB RAM host saat dimuat. Muat pertama setelah boot bisa lambat (puluhan detik), jadi worker LLM perlu
  satu prompt pemanasan. Bila kelak butuh mutu lebih tinggi, uji akurasi E2B vs 9B pada set beranotasi lalu tinjau
  ulang ADR ini. 9B hanya masuk anggaran 7 GB bila VRAM dasar desktop ≤ 2,0 GB.


## ADR-015 — Total Explorer dibatasi 10.000, kartu lewat probe `post_pk DESC`, kueri Explorer selalu rencana khusus (2026-12-01)
- **Konteks:** M0b(5) (BENCH.md) mengukur FTS Explorer pada 1 juta post: p95 kartu + total 35–58 s (bind mount).
  Penyebabnya, `count(*)` untuk kata umum me-recheck `tsv` ratusan ribu post, sebagian di TOAST. Kartu frasa
  diestimasi 425 baris padahal 65.597 (selektivitas frasa = perkalian kata), sehingga planner memilih bitmap + recheck
  semua hit untuk 100 kartu. Target: p95 kartu + total ≤ 2 s hangat dan ≤ 5 s dingin, UI tetap jujur, semantik tetap.
- **Keputusan:**
  - Total Explorer = `count(*)` atas subkueri `LIMIT 10001` (`search.ExplorerTotalCap`). Di atas 10.000 UI menulis
    "lebih dari 10.000 hasil". Estimasi planner tidak dipakai karena bisa meleset 150× dan bukan angka yang jujur.
    Bila total gagal dihitung, UI menulis "Jumlah hasil tidak tersedia", bukan "0 hasil".
  - Kueri kartu (`explorerRowsSQL`, juga `/api/posts`) memeriksa dulu 10.000 post terbaru setelah kursor keyset
    (`search.ExplorerProbeWindow`, `posts_pkey` mundur). Bila ada 100 yang cocok, itulah 100 hasil teratas.
    Bila tidak, kueri lama dijalankan dalam SQL yang sama (One-Time Filter). Filter, urutan, dan keyset tidak berubah.
    Ini dibuktikan oleh `TestExplorerFTSIntegration` (600 kombinasi identik dengan kueri lama).
  - Kueri Explorer memakai `pgx.QueryExecModeExec` (`search.ExplorerExecMode`), yaitu statement tanpa nama sehingga
    selalu mendapat rencana khusus untuk kata kunci sebenarnya. Rencana generik setelah 5 eksekusi statement ter-cache
    tidak bisa memakai GIN untuk `$3 = '' OR tsv @@ …`.
  - Tanpa perubahan skema. `tsv STORAGE MAIN` atau memangkas `tsv` ditolak. Target sudah tercapai tanpa itu. Menerapkan
    STORAGE MAIN ke data lama butuh penulisan ulang tabel `posts` (4,3 GiB pada 1 juta post) dan semua indeksnya di
    bawah kunci ACCESS EXCLUSIVE. Memangkas `tsv` artikel mengubah hasil pencarian.
- **Konsekuensi:** Pada 1 juta post (volume Docker, data dan protokol sama) p95 gabungan turun dari 2,53 s ke 0,12 s
  (hangat) dan dari 6,50 s ke 1,61 s (dingin, setelah restart + `drop_caches`). Peneliti tidak lagi melihat jumlah
  persis di atas 10.000 di Explorer. Jumlah persis per sesi tetap ada di KPI halaman hasil (`sessionKPI`, tidak dibatasi,
  hanya post sesi itu). Kueri tanpa hit sedikit lebih mahal (±30 ms) karena probe 10.000 baris. Untuk kueri menengah
  (10.000–30.000 hit), total dingin bisa 2–3 s karena 10.001 blok heap dibaca acak. Bila Explorer kelak butuh
  jumlah persis untuk kata umum, hitung di latar belakang (job River) dan tampilkan terpisah, bukan di jalur request.

## ADR-016 — Resolusi tautan Google News lewat signature halaman + RPC batchexecute (2026-12-01)
- **Konteks:** M0b(6)/(7) (BENCH.md) mencatat linkresolve 162/162 dan 314/314 batal dengan
  `gnews: URL artikel tidak dapat di-resolve`. ID artikel RSS sekarang (`CBMi…` berisi `AU_yqL…`) tidak lagi memuat URL
  asli, dan halaman perantara `news.google.com/rss/articles/<id>` (±600 KB, dulu diikuti redirect/`<a href>`) hanya
  memuat atribut `data-n-a-id`/`data-n-a-ts`/`data-n-a-sg`. URL artikel dimuat JavaScript lewat RPC internal. Uji live
  kode lama: 0/20 URL RSS ter-resolve.
- **Keputusan:**
  - `news.ResolveGoogleNews` (dipakai worker linkresolve) kini dua langkah: GET halaman perantara
    `…/rss/articles/<id>?hl=id&gl=ID&ceid=ID:id` (gzip ±125 KB) → ambil ID kanonis + timestamp + signature; POST
    `…/_/DotsSplashUi/data/batchexecute` RPC `Fbv4je` (`garturlreq`) → URL penerbit dari `garturlres`. Decode ID format
    lama dan pencarian `<a href>`/redirect dipertahankan sebagai jalur pertama/cadangan.
  - Batas laju sopan: limiter global proses `gnewsResolveLimiter` 1 request / 1,5 s (±3 s per artikel, ±1.200
    artikel/jam). HTTP 429/503 atau redirect ke `/sorry` → `ErrResolveRateLimited` dan limiter ditunda 1 menit; bila
    penundaan melewati batas waktu resolusi (25 s) langsung gagal sebagai rate limit, tidak menunggu. Uji live dengan
    jarak 1 s memicu 429 setelah ±280 request dalam 6 menit.
  - Cache LRU in-memory per ID artikel (4.096 entri): sukses 24 jam, gagal permanen 1 jam. Galat sementara tidak
    di-cache. Cache persisten adalah DB itu sendiri (`posts.url_resolved`).
  - Klasifikasi galat: `ErrNotResolved` (permanen: halaman tanpa signature, RPC ditolak/payload null, URL hasil bukan
    artikel, 404/410/400, bukan tautan artikel) → job dibatalkan di percobaan pertama dengan pesan
    "kartu tetap memakai URL perantara". Galat sementara (429, 5xx, jaringan) → diulang sekali (MaxAttempts 2) dengan
    jeda 2 menit (`linkResolveWorker.NextRetry`, > penalti limiter), lalu batal. Kartu yang tidak ter-resolve tetap
    berfungsi dengan URL `news.google.com`.
- **Konsekuensi:** Bergantung pada RPC internal Google yang tidak terdokumentasi dan sudah beberapa kali berubah.
  Fixture nyata (`testdata/gnews/article_page_kumparan.html`, `batchexecute_*.txt`) mengunci format 2026-12-01;
  bila Google mengubahnya lagi, job batal cepat dengan galat yang menyebut bagian yang berubah (bukan retry beruntun).
  Uji live `go test -tags live -run TestLiveGNewsResolve ./internal/collect/news/` (opsional
  `OPINI_LIVE_GNEWS_Q=<kueri>`) memeriksa ≥ 80% dari 20 URL RSS nyata ter-resolve ke domain penerbit.

## ADR-M3-bahasa — Deteksi bahasa dua tahap (lingua prefilter → GlotLID batch) dan routing sentimen (2026-12-02)
- **Konteks:** KONSEP §7 langkah 6 dan PROMPT M3: lingua-go (id/en/ms, low-accuracy) sebagai prefilter murah,
  GlotLID batch untuk bahasa daerah; post non-Indonesia tidak boleh masuk model sentimen Indonesia. lingua tidak
  mengenal bahasa daerah, sehingga teks Jawa/Sunda tetap terbaca "id" dengan confidence tinggi.
- **Keputusan:**
  - Migrasi `0090_bahasa_embedding.sql`: `posts.lang_method` (`sumber|lingua|glotlid`, CHECK NOT VALID → VALIDATE),
    `posts.lang_pending` (default false, metadata-only) + indeks parsial `posts_lang_pending_idx` (CONCURRENTLY).
    `posts.lang` = kode BCP-47 terpendek (ISO 639-1 bila ada, selain itu 639-3; `und` = tak tentu).
  - Ingest (`ingest.Upsert`, juga enrich artikel): `lang.Detect(judul, teks, lang_sumber)` (≤1.000 rune, ±0,2 ms/post).
    Hasil ditandai **ragu** (`lang_pending`) bila: < 20 huruf, confidence < 0,80, hasil `ms` (id↔ms mirip pada trigram),
    aksara non-Latin dominan, atau ≥ 2 kata penanda bahasa daerah berbeda (daftar kata yang tidak lazim dalam bahasa
    Indonesia informal). Teks tanpa huruf → bahasa metadata collector (`sumber`) bila ada. Upsert ulang hanya mendeteksi
    ulang bila belum pernah dideteksi, masih `sumber`, atau teks berganti — hasil GlotLID untuk teks yang sama tidak ditimpa.
  - `opini lang glotlid`: `uv sync --frozen` lalu python venv (`python -I`) menjalankan `workers/glotlid/glotlid_worker.py`
    sekali per perintah (model dimuat sekali); kontrak JSONL `{"id","text"}` → baris `ready` lalu
    `{"id","labels":[{label,score}]}` urut sama. Model GlotLID v4 `.ftz` (101 MB, sha256 dicek). Skor < 0,5: label
    prefilter dipertahankan bila ada di top-3. Tulis dengan penjaga `content_hash` (post yang teksnya berubah dilewati).
    `opini lang lingua` mengisi post lama (sebelum migrasi) secara batch.
  - Routing (`lang.RouteOf`): `id` atau kosong (post lama) → sentimen Indonesia; bahasa daerah (jv, su, min, ban, bug,
    bjn, …) → "perlu validasi" (belum ada model NusaX); lainnya → tidak disentimen. Disaring di
    `UnlabeledSentiment` (enqueue) dan dicek ulang di `SentimentProcessor.Process`. Post ragu yang terbaca `id` tetap
    dilabeli sementara agar sentimen live ≤ 15 s; bila GlotLID memutuskan non-Indonesia, label sentimennya dihapus
    (`DeleteNonIndonesianSentiment`), dan post yang berubah menjadi `id` di-enqueue sentimen priority 4.
- **Konsekuensi:** `opini.exe` membesar karena lingua-go meng-embed model 75 bahasa (tidak bisa dipangkas tanpa fork).
  GlotLID berjalan manual/terjadwal, bukan per ingest; sampai dijalankan, post bahasa daerah yang terbaca `id` sempat
  berlabel sentimen. Job sentimen hasil re-routing tunduk pada TTL 30 menit (`SentimentJobTTL`); yang kedaluwarsa
  di-enqueue ulang saat post terlihat lagi. Python dipanggil langsung dari venv (bukan `uv run`) agar proses yang
  dibatalkan benar-benar mati; Job Object runner M2 dapat dipakai saat digabung.

## ADR-M3-embedding — Embedding e5 di antrean gpu, halfvec(384) tanpa HNSW global, satu sesi ORT bergantian (2026-12-02)
- **Konteks:** KONSEP §6: `embeddings(post_pk, model_id, vec halfvec(384))` TANPA indeks HNSW global. hugot v0.9.0
  hanya mengizinkan satu sesi ORT aktif per proses, sedangkan opini-gpu sudah memegang sesi sentimen.
- **Keputusan:**
  - Job River `embed` (antrean `gpu`, MaxWorkers 1, hanya opini-gpu): di-enqueue job collect setelah upsert
    (priority 3, di belakang sentimen live priority 1), ≤ 512 post/job, sub-batch 64 (sama bench M0b(2)), input
    `passage: ` + judul/teks, semua bahasa (e5 multibahasa). Upsert `ON CONFLICT (post_pk, model_id)` + kolom baru
    `model_version`, `created_at`. Vektor divalidasi (dimensi 384, berhingga, rentang float16). `opini embed backfill`
    meng-enqueue post lama (priority 4). Kind `embed` didaftarkan sebagai stub di opini.exe (rescuer).
  - Embedding mengikuti teks: upsert yang mengganti teks (versi baru) dan enrich artikel menghapus embedding lama
    (enrich langsung meng-enqueue ulang); job embed menulis hanya bila `content_hash` post masih sama dengan saat dimuat.
  - `ORTSlot` (kunci GPU proses): sentimen dan embed bergantian memegang satu sesi ORT; saat pemilik berganti, sesi lama
    ditutup dulu (VRAM dibebaskan) lalu VRAM dicek (butuh + 500 MB, sebelum sesi dan sebelum setiap sub-batch) dan
    Ollama di-unload sebelum sesi baru (PROMPT §2.3).
  - Tidak ada indeks vektor sekarang. Bila pencarian semantik dibutuhkan (M4+), indeks HNSW dibuat **parsial per
    survei/sesi**: predikat indeks parsial tidak boleh berisi subkueri, jadi vektor anggota survei disalin ke tabel
    turunan `survey_embeddings(survey_id, post_pk, vec halfvec(384))` dan diindeks
    `USING hnsw (vec halfvec_cosine_ops) WHERE survey_id = <id>` (dibuat/dihapus bersama survei). BERTopic, dedup
    semantik, dan penugasan centroid memakai scan per survei (≤ 200 rb vektor) tanpa indeks.
- **Konsekuensi:** Pergantian sentimen↔embed memuat ulang model (beberapa detik) — masih di dalam target sentimen
  ≤ 15 s; job embed yang besar mengurangi frekuensi swap. Embedding tidak tampil live.

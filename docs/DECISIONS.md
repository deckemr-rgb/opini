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

## ADR-017 — Runner worker eksternal & pool akun generik (M2 fondasi) (2026-12-01)
- **Konteks:** PROMPT §M2 meminta runner proses eksternal (Job Object, cancel lewat stdin, exit 0/10/11/12/13) dan
  pool akun generik dengan lease `FOR UPDATE SKIP LOCKED` + cooldown. KONSEP §5 tidak merinci cara worker Python
  dijalankan, format rahasia akun non-Telegram, maupun makna "kanal dijeda" pada exit 12.
- **Keputusan:**
  - Worker Python dijalankan `python.exe -I -X utf8 -u <skrip>` (venv per kanal `E:\opini-data\venv\<kanal>`).
    `-I` mengabaikan `PYTHON*`, maka `-X utf8 -u` ditambahkan; env `PYTHONUTF8/PYTHONIOENCODING/PYTHONUNBUFFERED`
    tetap diset untuk proses anak. Worker menambahkan foldernya sendiri ke `sys.path` (docs/KONTRAK-WORKER.md §1).
  - stdout/stderr worker memakai `os.Pipe` langsung (bukan goroutine salin os/exec) dan Job Object ditutup saat
    worker keluar: proses cucu yang mewarisi pipe tidak bisa membuat runner menunggu EOF selamanya.
  - Env `OPINI_*`, `POSTGRES_*`, `PG*` dibuang dari env worker (kredensial DB tidak sampai ke scraper).
  - Rahasia akun generik = teks apa adanya dari pengguna (cookie JSON/cookies.txt/header Cookie/JSON sesi),
    diteruskan utuh di `Request.account.secret` lewat stdin. Validasi CLI hanya peringatan nama cookie lazim.
  - Lease eksklusif: kolom baru `accounts.leased_until` + `lease_token` (migrasi **00006_account_lease.sql**).
    Release hanya oleh pemegang token; status hanya diubah bila `secret_enc`
    belum diganti login ulang. Akun Telegram tetap memakai `Acquire` lama.
  - Exit 11 → akun `checkpoint` dan run pindah akun (maks 2) melanjutkan dari checkpoint. Exit 12 → run gagal
    `platform_berubah`, kanal dijeda 30 menit **di memori proses** (log ERROR "ALARM"), kanal lain tetap jalan.
  - Spec worker bawaan di kode, dapat ditimpa `%OPINI_DATA%\config\workers.json`; collector hanya didaftarkan bila
    program + skrip ada; kanal yang workernya belum terpasang langsung `belum_tersedia`.
- **Konsekuensi:** Jeda kanal exit 12 hilang saat restart dan tidak dibagi antar-proses (cukup untuk satu laptop;
  tabel status kanal + alarm UI menyusul di Operasional). Migrasi dinomori ulang 00007 → 00006 saat
  digabung ke main (FTS tidak menambah migrasi), sehingga nomor tetap berurutan.

## ADR-018 — Worker TikTok (`tiktokapi`): paging sendiri, pemetaan status, cookie (2026-12-01)
- **Konteks:** PROMPT §M2 meminta worker TikTok-Api (+ yt-dlp untuk cover/audio). `TikTokApi.search.search_type`
  dan `Hashtag.videos` memaging di dalam generator, sehingga checkpoint per halaman (KONTRAK §3.2) tidak bisa
  dikirim; pencarian video (`api/search/item/full/`) juga butuh sesi login. Tidak ada akun TikTok untuk uji.
- **Keputusan:**
  - Worker `workers/tiktok/tiktok.py` (+ `tiktok_lib.py` bebas jaringan, `tiktok_client.py` pemanggil pustaka) memakai
    `TikTokApi.make_request` (sesi Playwright + X-Bogus milik pustaka) tetapi **memaging sendiri** dengan endpoint dan
    parameter yang sama dengan pustaka (`web_search_code` disalin; test memeriksa sama dengan sumber 7.3.6).
    Cursor opaque = JSON `{v,p(fase),o(offset),r(search_id),h(challenge_id),n}`.
  - Query `#tag` → hashtag saja; kata kunci → pencarian video; `deep` → pencarian lalu hashtag gabungan kata kunci.
    Dedup `native_id` dalam run. TikTok hanya urutan relevansi (`sort_modes=["relevance"]`); `since/until` disaring
    di sisi worker (presisi `exact` dari `createTime`), `date_filter=false`.
  - Status TikTok → exit: login/sesi (8, 2483, 2484, 10101, 10102 atau pesan "login") → 11; verifikasi/terlalu
    sering (10000, 10003, 10011, 2053), `CaptchaException`, `EmptyResponseException`, `InvalidJSONException` → 10
    (deteksi bot bersifat sementara; akun dijeda, tidak di-checkpoint); itemStruct tanpa `id`/`author.uniqueId`,
    `has_more` tanpa cursor maju, kegagalan X-Bogus → 12; browser Playwright belum dipasang, query/cursor buruk → 13;
    status lain tak dikenal → 1 (bisa diulang; gangguan sesaat tidak menjeda kanal). Hashtag tidak ada → 0 item, exit 0.
  - Rahasia akun: ekspor cookie JSON (array/`{cookies:[…]}`/objek nama→nilai), cookies.txt Netscape, atau header
    `Cookie:`; wajib `sessionid` atau `msToken`, selain itu exit 11. `msToken` → `ms_tokens`, sisanya → cookie sesi
    Playwright. stdout dan stderr (termasuk logger pustaka) melewati redaktor nilai cookie ≥ 6 karakter.
  - URL: `url` = `https://www.tiktok.com/@<handle>/(video|photo)/<id>`, `url_public` = `…/@_/(video|photo)/<id>` (pola
    ingest). Media: `video` (playAddr), `thumbnail` (cover), `audio` (music.playUrl), `image` (post foto).
    `raw` tanpa blok `video/music/author*` (URL bertanda tangan, nama akun) — hanya id/desc/stats/challenges.
  - yt-dlp hanya dipakai bila item tanpa cover/URL video (maks 10 panggilan per run, `download=False`, tanpa cookie).
  - Browser Playwright di `E:\opini-data\ms-playwright` (env `PLAYWRIGHT_BROWSERS_PATH`, bawaan worker). Env opsional
    `TIKTOK_BROWSER` (chromium|firefox|webkit) dan `TIKTOK_HEADLESS=0` lewat `workers.json` `env` bila TikTok
    menolak headless.
  - Test tanpa jaringan: klien tiruan dimuat lewat env `OPINI_TIKTOK_FAKE` (runner membuang env `OPINI_*` dari env
    proses, jadi hanya bisa aktif lewat `Spec.Env` di test). Respons mentah anonim `testdata/tiktok/raw/*.json`
    (dibangun `workers/tiktok/tests/make_raw.py` mengikuti struktur itemStruct yang dibaca TikTokApi), fixture JSONL
    `testdata/tiktok/*.jsonl` hasil worker sungguhan (`tests/regen_fixtures.sh`).
- **Konsekuensi:** Kode status TikTok tidak terdokumentasi resmi; pemetaan di atas perlu diverifikasi saat E2E dengan
  akun (MENUNGGU PENGGUNA). Satu run membuka satu Chromium (±300–400 MB RAM) — sesuai batas KONSEP §10 maksimal 2
  worker berbasis browser. Fixture bukan rekaman jaringan langsung (tidak ada akun), melainkan struktur respons
  pustaka yang dianonimkan; ganti dengan rekaman nyata yang dianonimkan setelah akun tersedia.

  tabel status kanal + alarm UI menyusul di Operasional). Bila migrasi FTS ternyata tidak memakai 00006, celah nomor
  tidak masalah bagi goose; bila FTS memakai 00006 dan DB sudah menerapkan 00007 lebih dulu, goose menolak
  migrasi "hilang" — gabungkan FTS lebih dulu atau terapkan berurutan.

## ADR-019 — Worker Instagram via instagrapi; Threads tidak didukung (2026-12-01)

- **Konteks:** M2 meminta worker instagrapi (+Threads bila didukung). Belum ada akun media sosial; test tidak boleh
  login/jaringan.
- **Keputusan:**
  - Worker di `workers/instagram/` (pyproject + uv.lock, venv `E:\opini-data\venv\instagram`); spec bawaan
    `instagrapi` menunjuk `workers\instagram\instagram.py` (bukan `workers\python\instagram.py`), `AccountRest` 2 m.
  - Sesi hanya dari pool akun (dump_settings instagrapi atau cookie `sessionid`); tanpa login kata sandi.
  - Query `#tag`/satu kata → feed hashtag; beberapa kata → `fbsearch/reels_serp` lalu hashtag gabungan.
    Instagram tidak punya pencarian post kata kunci umum di API privat selain Reels SERP.
  - `raw` dibersihkan dari identitas akun (handle hanya di `author`, yang dienkripsi ingest).
  - `FeedbackRequired` dipetakan ke exit 11 (akun ditandai), bukan 10, agar akun yang diblok aksi tidak segera
    dipakai ulang.
  - **Threads tidak didukung instagrapi** (tidak ada endpoint Threads/barcelona di pustaka 3.2.24); kanal `threads`
    tetap `belum_tersedia` sampai ada worker terpisah.
  - Mode uji `OPINI_IG_FAKE` (klien tiruan) aman di produksi karena runner membuang semua env `OPINI_*`.
- **Konsekuensi:** E2E nyata menunggu akun (dicatat di PROGRESS saat digabung). Skema Reels SERP diurai rekursif
  (mencari simpul `media` ber-`pk`/`code`/`taken_at`) agar tahan perubahan pembungkus; respons tanpa
  `status`/`items` → exit 12.

## ADR-020 — Worker Facebook memakai facebook-gql-scraper, parser pustaka sebagai sumber kebenaran (2026-12-02)
- **Konteks:** PROMPT §M2 menetapkan `facebook-gql-scraper`. Pustaka ini memakai endpoint GraphQL internal
  (`/api/graphql/`) dengan sesi cookie, menemukan ulang `doc_id` dengan V8 (mini-racer), dan mencetak pesan
  diagnostik dengan `print()` ke stdout. Belum ada akun Facebook untuk uji nyata.
- **Keputusan:**
  - Pencarian = SERP `SearchCometResultsPaginatedResultsQuery` dengan filter `merged_public_posts` (post publik).
    `sort_mode=latest` menambah filter `recent_posts`; since/until dikirim sebagai filter `creation_time`
    (format filter URL Facebook) **dan** selalu disaring ulang di worker (spec `DateFilter=false`).
  - Klien (asli/tiruan) hanya mengembalikan teks respons mentah; penguraian selalu lewat parser asli pustaka
    (`consolidate_jsonl` + `parse_facebook_payload`). Fixture tiruan dengan demikian diuji terhadap jalur yang
    benar-benar dibaca pustaka; bila Facebook/pustaka berubah bentuk → `parse_payload` mengembalikan exit 12.
  - Cookie dimuat dari memori ke `requests.Session` (tanpa berkas cookie); `state_file` pustaka (berisi `fb_dtsg`)
    hanya di `tmp_dir` per run. `sys.stdout` dialihkan ke stderr; JSONL ditulis ke stdout asli.
  - Timeout HTTP 30 dtk dipaksakan (pustaka tidak memasang timeout); hook respons: 429 → exit 10, pengalihan ke
    `/checkpoint` atau `/login` → exit 11. Respons HTML halaman login juga → 11.
  - Post tanpa teks (unggahan foto/video lepas `media_post`) dibuang: bukan opini. Deep: maks 20 komentar untuk
    maks 15 post (feedback id = base64 `feedback:<post_id>`, tanpa request metadata tambahan) → `reply_context`.
  - `raw` tanpa `author`/`feedback_id`; atribut akun hanya di `author` (dienkripsi ingest).
- **Konsekuensi:** Filter `recent_posts`/`creation_time` belum diverifikasi terhadap akun nyata (E2E menunggu
  akun); jika Facebook mengabaikannya, worker tetap benar karena penyaringan lokal, hanya kurang efisien. SERP
  memberi ±5 hasil per halaman → 100 item ≈ 20 halaman (jeda 1,5–4 dtk). Akun diistirahatkan 3 menit setelah run.

## ADR-021 — Importer NDJSON 4CAT/Zeeschuimer (M2) (2026-12-02)
- **Konteks:** PROMPT §M2 meminta importer NDJSON 4CAT/Zeeschuimer sebagai cadangan kanal sosial yang tanpa akun
  atau scraper-nya rusak (KONSEP §5 "Zeeschuimer sebagai cadangan").
- **Keputusan:**
  - `opini import --format 4cat|zeeschuimer|auto <berkas> [--query] [--session|--survey] [--platform] [--dry-run]
    [--out kontrak.jsonl]`, paket `internal/collect/fourcat` (Go murni, tanpa Python).
  - Baris dipetakan ke item kontrak JSONL v1 (`collect.RawItem`) mengikuti `map_item` 4CAT, lalu di-ingest lewat
    `ingest.Upsert` (jalur sama dengan worker). Satu `collection_run` per platform, `collector` = `zeeschuimer`
    atau `4cat`, `date_filter_supported=false`. Tanpa `--session/--survey` dibuat sesi baru mode `riset`
    berstatus `selesai` dengan query "impor <format>: <berkas>". Query bawaan itu tidak dipakai untuk
    `weak_match`; hanya `--query` pengguna yang dipakai.
  - Kanal didukung: X (twitter.com, termasuk format `adaptive` lama dan `TweetWithVisibilityResults`), TikTok
    (tiktok.com), komentar TikTok (tiktok-comments), Instagram (instagram.com: item list/Polaris/Graph), Threads
    (threads.net). Modul lain (9gag, imgur, douyin, linkedin, pinterest, rednote, weibo, truth, gab) dihitung
    "tidak didukung" dan dilewati. Iklan Instagram dilewati. Baris hasil `map_item` 4CAT (kolom CSV) diterima
    sebagai bentuk generik; platform ditebak dari host URL atau `--platform`.
  - `native_id` disamakan dengan worker agar dedup lintas sumber: X `rest_id`, TikTok id video, Instagram/Threads
    **pk** media (angka). Komentar TikTok memakai `c<cid>` karena `cid` berupa angka seperti ID video dan
    `ingest.canonicalByID` akan membuat URL video yang salah; `parent_id` = ID video atau `c<reply_id>`,
    `match_type=reply_context`, `text_origin=comment`.
  - Metadata Zeeschuimer yang bisa mengidentifikasi peneliti (`user_agent`, `source_platform_url`, `source_url`,
    `nav_index`) tidak dibawa ke `raw`; hanya modul, item_id, dan timestamp_collected.
  - Kolom `timestamp` 4CAT tanpa zona (zona server 4CAT) → presisi `day`; `unix_timestamp`/epoch platform → `exact`.
- **Konsekuensi:** Item impor tidak memicu job lanjutan (thumbs/enrich/linkresolve) saat impor; pengayaan menyusul
  lewat pipeline M3. Catatan untuk worker Instagram: `ingest.canonicalByID` menganggap native_id angka (pk) sebagai
  shortcode (`isShortcode` menerima digit) sehingga `url_public` menjadi `instagram.com/p/<pk>/` yang tidak valid —
  perlu diperbaiki di ingest (bukan berkas importer).

## ADR-022 — Halaman Operasional (M2): akses, form akun, status worker dari DB (2026-12-02)
- **Konteks:** PROMPT §5 (tabel halaman) dan M2 meminta halaman Operasional: status collector, pool akun (cookie
  tidak pernah ditampilkan), form tambah akun yang langsung mengenkripsi. ADR-017 menyimpan jeda kanal exit 12
  hanya di memori proses worker, sedangkan web bisa berjalan di proses lain.
- **Keputusan:**
  - Paket `internal/ops` (didaftarkan lewat `server.Extras`; `/operasional` dikeluarkan dari placeholder).
    Lihat halaman: `admin` + `peneliti`; tambah/login ulang/aktifkan/nonaktifkan akun: **hanya `admin`**
    (`RequireRole` + CSRF). `coder` ditolak 403.
  - Form `POST /operasional/akun` (multipart, berkas cookie **atau** textarea yang disamarkan) → validasi sama dengan
    CLI (`accounts.ValidateGenericSecret`, label ≤ 64 tanpa spasi) → `accounts.Store.Upsert` (AES-256-GCM) → redirect
    303 (PRG). Rahasia tidak pernah dirender ulang (juga saat galat validasi: hanya platform & label yang
    dipertahankan), tidak di-log, buffer di-nol-kan setelah dipakai, audit_log hanya `account_id`/platform.
    Telegram tetap lewat terminal (login OTP).
  - Nonaktifkan akun juga memutus lease (`leased_until`/`lease_token` = NULL) agar `Release` run yang sedang berjalan
    tidak mengembalikan status ke `aktif`.
  - Status worker per kanal diturunkan dari DB (lintas proses): spec terpasang, akun siap/total per platform,
    run terakhir per collector (`collection_runs`, 7 hari) — exit 12 terbaca sebagai `error_code=platform_berubah`
    → "Dijeda" sampai `finished_at + PlatformPause`, jumlah run/gagal 24 jam. Kesehatan runner: ping DB,
    `worker_heartbeat` (worker/gpu < 45 s), antrean River per status, RAM fisik, ruang kosong C:/E:.
  - Polling htmx `every 20s` pada tabel worker (outerHTML) + `hx-swap-oob` untuk KPI & kesehatan (tanpa eval, CSP aman).
- **Konsekuensi:** Jeda "Dijeda" di halaman = perkiraan dari run terakhir (sama dengan jeda memori worker selama
  proses tidak restart). Ikon platform memakai ikon Lucide pengganti (sprite tanpa ikon merek).

## ADR-023 — Pemilik tunggal GPU lewat lease Postgres + prioritas sesi live (2026-12-02)
- **Konteks:** PROMPT §2.3 mewajibkan satu pemilik VRAM (RTX 4060 8 GB, ±6,5–7 GB terpakai) di antara encoder ONNX
  (opini-gpu di container: sentimen/NER/embedding), LLM Ollama (ADR-014), dan whisper-server (opini.exe di host,
  on-demand). Antrean River `gpu` (MaxWorkers 1) hanya menyerialkan job di dalam opini-gpu. whisper-server dikelola
  proses lain (opini.exe), dan container tidak bisa menghentikan proses Windows. Sesi ORT juga lengket (dipanaskan saat
  start), sehingga VRAM-nya tidak pernah kembali untuk LLM/whisper. Target M3: sentimen kartu pencarian ≤ 15 s saat
  batch berjalan. PROMPT §5.4: LLM dan whisper di-snooze 60 s selama sesi pencarian aktif.
- **Keputusan:**
  - Paket `internal/gpuown`: lease satu baris `gpu_lease` (holder `encoder|llm|whisper`, instance `peran@host#pid`,
    priority, `expires_at` TTL 15 s yang diperpanjang `Coordinator.Run` tiap 1 s) dan `gpu_waiters` (penunggu,
    berlaku 45 s sejak daftar ulang terakhir). Migrasi `00007_gpu_pemilik.sql` (semula nomor sementara 0090, dinomori ulang saat merge). Advisory lock tidak
    dipakai karena terikat koneksi dan tidak bisa menyatakan "penunggu yang lebih berhak" lintas proses.
  - Peringkat = (priority River, jenis): angka priority kecil menang; pada priority sama encoder > llm > whisper.
    Penunggu yang lebih berhak membuat pemilik diminta berhenti di tengah pekerjaan (`Work.Preempted`/`Work.Context`).
    Penunggu lain menunggu sampai pemilik menganggur ≥ 3 s. Lease lengket: encoder yang menganggur tetap memegang
    GPU (sesi ORT tetap hangat) selama tidak ada penunggu.
  - Selama sesi live aktif (`search_sessions` berjalan ≤ 30 menit, atau masih ada job antrean `gpu` priority 1 yang
    belum selesai), Acquire LLM/whisper → `ErrSesiAktif` (snooze 60 s), dan pemilik LLM/whisper diminta berhenti lalu
    melepas. Status sesi yang tidak terbaca dianggap aktif (fail-closed).
  - Pindah tangan: pemilik lama menjalankan hook Release miliknya DULU (encoder: tutup sesi ORT; llm: unload Ollama;
    whisper: hentikan whisper-server), baru lease dikosongkan. Pemilik baru menjalankan hook Prepare (encoder: unload
    semua model Ollama `keep_alive:0` lalu menunggu `/api/ps` kosong), lalu mengukur VRAM lewat nvidia-smi
    (total/terpakai/bebas): bebas ≥ butuh + 500 MB DAN terpakai + butuh ≤ anggaran (`OPINI_GPU_BUDGET_MB`, bawaan
    7.168 MiB, minimum 6.656). nvidia-smi gagal → `ErrVRAMTakDiketahui` (fail-closed, maks 30 snooze seperti r2).
    Kebutuhan + cadangan > anggaran → `ErrMelebihiAnggaran` (galat biasa, bukan snooze).
  - Integrasi: `SentimentProcessor.GPU` (diisi `jobs.NewGPUOwner` di opini-gpu) mengambil GPU sebagai encoder dengan
    priority job River sebelum tiap batch; galat koordinator dipetakan `SentimentSnooze` → `river.JobSnooze` (tanpa
    memakai attempt). Warm saat start juga lewat koordinator. Bila tabel lease belum dimigrasi, opini-gpu berjalan
    tanpa koordinator (WARN, perilaku r2). Stub worker semua kind dan cek VRAM fail-closed per batch tidak berubah.
  - Perbaikan: `BeforeSession` (unload Ollama) kini dijalankan SEBELUM cek VRAM sesi ORT; sebelumnya model Ollama
    yang masih termuat membuat cek gagal sehingga job tertunda tanpa pernah meng-unload.
  - `opini gpu status`: pemilik, penunggu, status sesi live, dan VRAM.
  - Shutdown: `main` kini menangkap SIGTERM (`docker stop`). opini-gpu menghentikan River, lalu `Coordinator.Close`
    menutup sesi ORT dan mengosongkan lease. Sebelumnya proses langsung mati tanpa shutdown bersih. `Run` tidak
    melepas lease sendiri saat berhenti, supaya lease tidak kosong selagi job terakhir masih memakai VRAM.
- **Konsekuensi:** Uji integrasi GPU tiruan (`TestSentimenSesiMerebutGPUDariWhisper`, River + Postgres uji): whisper
  yang sedang mentranskrip dihentikan, Ollama di-unload, sesi ORT dibuat, dan label sesi muncul ±2 s setelah enqueue.
  Pekerjaan whisper/LLM yang direbut dibatalkan dan diulang (snooze), sehingga transkrip tertunda selama ada backlog
  encoder. Itu memang aturan §2.3. Kontrak untuk pemakai lain: job LLM (M5) memanggil `Acquire(KindLLM)` di
  opini-gpu (hook Release llm sudah terpasang). Transkrip (opini.exe) memanggil `Acquire(KindWhisper, 4, ±1.300 MB)`,
  memakai `Work.Context` untuk transkripsi, mendaftarkan `Release[KindWhisper]` = hentikan whisper-server, dan
  menjalankan `Coordinator.Run` di worker opini.exe. Penyambungan ini dilakukan saat merge dengan cabang transkrip.
  Lease kedaluwarsa 15 s setelah pemilik mati. VRAM whisper-server yang ditinggal opini.exe yang crash tetap
  terdeteksi lewat cek VRAM.

## ADR-024 — Deteksi bahasa dua tahap (lingua prefilter → GlotLID batch) dan routing sentimen (2026-12-02)
- **Konteks:** KONSEP §7 langkah 6 dan PROMPT M3: lingua-go (id/en/ms, low-accuracy) sebagai prefilter murah,
  GlotLID batch untuk bahasa daerah; post non-Indonesia tidak boleh masuk model sentimen Indonesia. lingua tidak
  mengenal bahasa daerah, sehingga teks Jawa/Sunda tetap terbaca "id" dengan confidence tinggi.
- **Keputusan:**
  - Migrasi `00008_bahasa_embedding.sql` (semula nomor sementara 0090): `posts.lang_method` (`sumber|lingua|glotlid`, CHECK NOT VALID → VALIDATE),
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

## ADR-025 — Embedding e5 di antrean gpu, halfvec(384) tanpa HNSW global, satu sesi ORT bergantian (2026-12-02)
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

## ADR-026 — NER: agregasi "first" di Go, sesi ORT bersama, tabel entity_runs (2026-12-02)

- **Konteks.** M3 butuh NER Indonesia (cahya/bert-base-indonesian-NER, MIT) di opini-gpu dan chart "Entitas teratas".
  hugot hanya mengizinkan SATU sesi ORT per proses, padahal worker gpu kini butuh dua model (sentimen + NER).
  Agregasi bawaan hugot (`SIMPLE`) berbeda dari strategi HF yang lazim dipakai untuk model BERT WordPiece, dan
  keluaran `Word`-nya hasil decode (huruf kecil), bukan teks asli.
- **Keputusan.**
  1. Sesi ORT bersama ber-refcount (`internal/nlp/shared_gpu.go`): setiap pemakai (sentimen, NER, embedding) mendapat
     pipeline bernama unik di sesi yang sama; `Close` menutup pipeline-nya, sesi dihancurkan saat pipeline terakhir
     ditutup (aturan §2.3 "tutup sesi ORT sebelum LLM" = tutup semua pemakai).
  2. Pipeline hugot dijalankan tanpa agregasi (label + skor per token + rentang byte); agregasi meniru HF
     `aggregation_strategy="first"` ditulis di Go murni (`nlp.AggregateFirst`), teks entitas diambil dari teks asli.
     Cek silang terhadap Python (`ml/ner_reference.py` → `internal/bench/nerref/reference.json`, 20 kalimat):
     `opini bench ner` membandingkan id token, tipe + rentang karakter setiap entitas (harus sama persis), dan skor
     (toleransi 1e-3).
  3. Teks panjang dipotong ≤ 1.200 byte per potongan pada batas kalimat/spasi, maksimal 8 potongan per post
     (artikel > ±9,6 KB hanya awalnya yang diproses). Disimpan hanya tipe entitas bernama
     (PER ORG NOR GPE LOC FAC EVT LAW PRD WOA REG); tipe angka/waktu/bahasa dibuang.
  4. Penyimpanan: tabel `entities` (00001) dengan `model_version = "cahya/bert-base-indonesian-NER@<sha>"`, offset
     KARAKTER pada teks input NER (judul + ". " + teks, sama dengan input sentimen), `norm` hasil
     `nlp.NormalizeEntity` (huruf kecil, aksen dilipat, singkatan tanpa titik, gelar/sapaan PER dibuang, klitik -nya).
     Tabel baru `entity_runs(post_pk, model_version, n_entities)` menandai post yang sudah diproses (termasuk tanpa
     entitas) agar enqueue hanya untuk post yang belum diproses model kini (pola sentimen).
  5. Job River `ner` di antrean `gpu`, prioritas 2 (setelah sentimen sesi = 1, sebelum survei 3–4), ≤ 128 post/job,
     TTL 6 jam, cek VRAM fail-closed sama dengan sentimen (`OPINI_GPU_NEED_NER_MB` 1200, `_BATCH_MB` 600).
     Model NER tidak ada → `nerUnavailableWorker` (job ditunda 10 menit, yang > TTL diselesaikan agar tidak menumpuk),
     sentimen tetap jalan. Potongan dikirim ke ORT per sub-batch ≤ 32 (`nlp.NERTagBatch`), bukan satu RunPipeline
     per job (128 post × 8 potongan × 512 token akan OOM CUDA).
  6. Chart entitas di halaman hasil pencarian: top 20 per kunci normal, dihitung per jumlah post berbeda, nama tampilan
     = bentuk asli tersering, warna per tipe, tabel menyertakan cakupan NER sesi (`entity_coverage`).
- **Konsekuensi.** Agregasi di Go harus tetap sama dengan HF bila transformers mengubah heuristik subword; cek silang
  `opini bench ner` menangkapnya. Halaman Dasbor survei (pages.templ) masih state kosong sampai stats survei dibuat.

## ADR-027 — Transkrip video: antrean `transcript` di opini.exe, whisper-server on-demand dengan gerbang GPU (2026-12-02)
- **Konteks:** PROMPT §6 M3 "Transkrip: subtitle dulu, baru whisper-server"; KONSEP §7 langkah 7. §2.3 menyebut whisper
  sebagai pekerjaan GPU lewat antrean `gpu` (hanya opini-gpu). Tetapi `whisper-server.exe` (CUDA prebuilt, M0b(4)) adalah
  proses Windows native, sedangkan opini-gpu berjalan di container Linux dan tidak bisa menyalakan/mematikan proses host.
  yt-dlp dan ffmpeg juga hanya ada di host.
- **Keputusan:**
  - Job River `transcript` (antrean `transcript`, MaxWorkers 1, priority 4, unik per post) dikonsumsi **opini.exe**.
    Di-enqueue otomatis untuk post YouTube/TikTok baru dari job collect (`OPINI_TRANSCRIPT=0` mematikan), atau manual
    `opini transkrip antre --post <pk> | --backfill <N>`. Uji tanpa DB: `opini transkrip uji --url <URL> [--paksa-whisper]`.
  - Urutan: (1) sesi pencarian aktif → snooze 60 s (PROMPT §5.4); (2) `yt-dlp --skip-download --write-info-json
    --write-subs --write-auto-subs --sub-langs id,id-orig,id-ID,in,ind-ID,ind --sub-format vtt` sekali; subtitle manual
    Indonesia dipakai dulu, lalu caption otomatis bahasa asli (`id-orig`, atau `id` bila `language` video = id).
    Caption otomatis `id` dari video berbahasa lain adalah terjemahan mesin dan ditolak; (3) tanpa subtitle dan durasi >
    `OPINI_TRANSCRIPT_MAX_MIN` (default 20) → status `terlalu_panjang` (subtitle tidak dibatasi durasi); (4) audio saja
    (`yt-dlp -f bestaudio -x --match-filter "duration <= N"` → `ffmpeg -ac 1 -ar 16000 pcm_s16le`) di
    `E:\opini-data\tmp\transkrip\v<pk>-*`, dihapus setelah job; (5) whisper-server dinyalakan oleh `media.WhisperManager`
    (127.0.0.1, port acak, model turbo q5_0, `-l id`), dimatikan setelah menganggur `OPINI_WHISPER_IDLE_S` (60 s).
  - **Gerbang GPU (pengganti antrean `gpu` untuk whisper):** sebelum mengunduh audio dan sekali lagi tepat sebelum whisper-server dinyalakan (unduhan bisa memakan menit; sesi pencarian juga dicek ulang), job ditunda bila antrean `gpu`
    berisi job `available/running` (ONNX/LLM didahulukan, snooze 30 s), atau bila whisper-server belum hidup dan VRAM
    bebas (nvidia-smi host) < `OPINI_WHISPER_NEED_MB` (1300) + 500 MB (snooze 10 s; VRAM tak terbaca = snooze terbatas
    30× lalu galat biasa, sama dengan job sentimen). Setelah inferensi, bila antrean `gpu` berisi job, whisper-server
    **langsung dimatikan** agar VRAM kembali ke opini-gpu. Satu proses whisper per opini.exe (MaxWorkers 1).
  - Penyimpanan: tabel `transcripts` (satu baris per video: status, source `subtitle_manual|subtitle_auto|whisper`,
    lang, model, model_version, duration_s, chars, error) + **post anak** `<native_id>#transkrip` (platform sama,
    `parent_pk` = video, `text_origin` `subtitle`/`transcript`, URL/penulis/tanggal disalin dari video) sehingga teks
    ikut FTS (`posts.tsv`), MinHash, geoparse, dan job sentimen (antrean gpu, priority 3), serta NER/e5 yang memilih post
    lewat jalur yang sama. `media.transcript_post_pk` menunjuk post anak. Status final (`ok`, `terlalu_panjang`,
    `tidak_tersedia`, `kosong`, `gagal`) membuat job ulang langsung selesai; `perlu_whisper` melewati probe ulang.
- **Konsekuensi:** whisper tidak lewat antrean `gpu`, jadi eksklusivitas GPU dijaga oleh gerbang di atas, bukan oleh
  MaxWorkers=1 opini-gpu. Sesi ORT sentimen opini-gpu tetap hidup (dipanaskan saat start), sehingga whisper dan ORT bisa
  berdampingan bila VRAM cukup (BENCH M0b(4): whisper +0,9–1,1 GB, sisa ±3,4 GB); job ONNX baru yang tiba saat whisper
  sedang inferensi tetap dilindungi cek VRAM opini-gpu sendiri. Post transkrip adalah baris `posts` terpisah: Explorer
  global dapat menampilkannya sebagai hasil YouTube/TikTok sendiri (judul sama dengan video, sumber "transkrip");
  pengelompokan kartu video+transkrip di UI belum dibuat. whisper-server yang tertinggal saat opini.exe dibunuh paksa
  (bukan berhenti normal) tidak ikut mati (belum memakai Windows Job Object).

## ADR-028 — Peta provinsi SVG inline + kartu entitas HTML, antarmuka `EntitasSumber`, dasbor survei minimal (2026-12-02)
- **Konteks:** M3 meminta chart entitas teratas (PER/ORG/LOC) dan peta provinsi aktif di halaman hasil pencarian & dasbor
  survei; klik provinsi memfilter kartu. Agregasi entitas dibuat agen NER (cabang terpisah) sehingga di basis `m0b-done`
  belum ada; dasbor survei juga belum ada (menu `/survei` masih placeholder).
- **Keputusan:**
  - Geometri: `cahyadsn/wilayah_boundaries` (MIT, 38 provinsi, kode identik dengan gazetteer `internal/geo`) disederhanakan
    `internal/tools/petagen` → `web/static/geo/provinsi-38.json` (31 KB). `web/static/static.go` kini juga menyematkan
    `geo/` (sudah disebut di komentar paket). Peta dirender **SVG inline server-side** (bukan ECharts `registerMap`):
    tanpa fetch, tanpa CLS (rasio tetap), tiap provinsi `<a href="?prov=XX">` (jalan tanpa JS, fokus keyboard, label
    aksesibel), warna choropleth kelas `lvl-0..5`. Skala **log** `ceil(5·ln(1+n)/ln(1+max))` (Go `views.PetaLevel` =
    `peta.js level`, kasus bersama `testdata/peta_level_cases.json`): provinsi lokasi isu biasanya dominan (fixture:
    Jakarta 59 vs Jawa Barat 4) dan skala linear membuat provinsi lain tampak kosong.
  - Data peta halaman hasil = `stats.regions`/`geo_coverage` yang sudah ada (ikut SSE; `live.js` → `Peta.update`).
    Klik provinsi → `GET <api>/wilayah?prov=XX` (htmx): panel kartu post yang menyebut provinsi (≤ 24, terbaru) + kartu
    entitas terfilter provinsi (`hx-swap-oob`); `?prov=` disinkronkan ke URL dan dirender server saat muat ulang.
  - Entitas: antarmuka `search.EntitasSumber`; implementasi `EntitasDB` membaca tabel `entities` (00001) dan, bila ada,
    `entity_runs` (migrasi agen NER) untuk cakupan & polling 30 s. Tipe NERGrit dipetakan PER → Orang; ORG, NOR →
    Organisasi; GPE, LOC, FAC → Lokasi; digabung per `norm` (fallback `lower(text)`), dihitung per post berbeda, lintas
    `model_version`. Tanpa entitas & tanpa `entity_runs` → state kosong "Belum tersedia" (bukan galat). Kartu dirender
    HTML (bar CSS), bukan canvas, sehingga terbaca pembaca layar tanpa tabel terpisah dan tidak bergantung pada builder
    `entitas` di `charts.js` milik agen NER (saat merge, `ChartCard("entitas", …)` agen NER diganti `EntitasCard`; field
    `top_entities_typed` stats tetap boleh dipakai chart lain).
  - Dasbor survei minimal `GET /survei/{id}` (+ `/api/survei/{id}/wilayah|entitas`): ringkasan, entitas, peta, klik
    provinsi — lingkup `survey_posts` (status ≠ `dikecualikan`), scope `survey:<id>`. Halaman survei lengkap (daftar,
    pembuatan, Simpan sebagai Survei) tetap milik milestone survei.
- **Konsekuensi:** Halaman hasil +±10 KB gzip HTML (SVG). Provinsi kecil (DKI, DIY) sulit diklik di peta → daftar
  "Provinsi teratas" dan tabel provinsi menyediakan tautan filter yang sama. Pulau sangat kecil tidak tampak di peta
  (post tetap terhitung).

## ADR-029 — Model multihead: satu ONNX berkeluaran `logits` gabungan, emosi "belum tersedia" sampai dipasang (2026-12-02)
- **Konteks:** KONSEP §7 langkah 7 meminta satu encoder multi-head (sentimen + emosi, satu pass). Pipeline
  `TextClassification` hugot v0.9.0 hanya membaca keluaran ONNX pertama (`OutputsMeta[0]`) dan satu `id2label`.
  Fine-tune dijalankan pengguna di Kaggle (MANUAL, PROMPT M3), jadi model bisa belum ada untuk waktu lama.
- **Keputusan:**
  - Notebook mengekspor **satu** `model.onnx` dengan keluaran tunggal `logits [batch, Σlabel]` = gabungan logit
    head (urut `heads.json`), `config.json` `id2label` = `"task:label"`. Go memuat lewat hugot dengan
    `WithSoftmax()+WithMultiLabel()` (softmax atas semua logit, semua skor dikembalikan), lalu
    `MultiheadSpec.SplitHeads` menormalisasi ulang tiap irisan head. Penyebut softmax global saling meniadakan,
    jadi hasilnya identik dengan softmax per head (diuji Go dan di sel Verifikasi notebook). Batas: bila selisih
    logit antar-head > ±100, irisan bisa underflow ke nol → galat eksplisit, bukan label salah.
  - Folder baku `<models>/onnx/indobertweet-multihead` dengan manifest `heads.json` (`format opini-multihead/1`).
    `nlp.DetectMultihead` membedakan **tidak ada** (folder/heads.json belum ada → normal) dan **rusak** (berkas
    hilang, id2label tidak urut) → worker WARN lalu tetap memakai baseline w11wo.
  - Label ditulis dengan `model_id = opini/indobertweet-multihead`, `model_version` dari `heads.json`.
    Selama model multihead belum terpasang (dicek opini.exe di `<models>/onnx/indobertweet-multihead`, cache 30 s),
    `UnlabeledSentimentFor` menganggap post sudah berlabel bila punya label baseline versi kini **atau** label
    multihead versi apa pun. Setelah terpasang, hanya label multihead yang dihitung: post lama berlabel baseline
    saja di-enqueue ulang saat muncul lagi di pencarian, sehingga mendapat emosi dan status sesi tidak tertahan di
    "menunggu". Label terbaru per post yang dibaca stats/kartu. Bila worker dipaksa baseline
    (`OPINI_MULTIHEAD_MODEL=off`) padahal folder model ada, post itu dilabeli ulang baseline setiap kali muncul
    (idempoten, hanya biaya GPU): pindahkan folder model bila ingin mematikan multihead sepenuhnya.
  - Teks dinormalisasi `indobertweet-v1` (karakter Cf/Co/Cs/Cn dibuang dan Zl/Zp → spasi, URL → `httpurl`,
    mention → `@user`, huruf kecil) identik di Python dan Go; kasus bersama `ml/testdata/normalize_cases.json`.
    Pembersihan karakter diperlukan karena tokenizer Go hugot (gomlx `hftokenizer` v0.4.41) tidak membuang
    karakter format seperti BertNormalizer Rust (`tweet<U+200B>dengan` → `[UNK]` di Go, `tweet ##dengan` di
    Python). Setelah normalisasi, id token Go = Python pada 31 teks uji (emoji, aksen, CJK, Arab, fullwidth,
    kontrol) dengan `tokenizer.json` revisi `32e28c05`. Emoji tidak di-*demojize* (berbeda dari praproses asli
    IndoBERTweet) agar tidak butuh tabel emoji di Go; pelatihan dan inferensi tetap konsisten.
  - `stats.emotion.status`: `belum_tersedia` (model tidak terdeteksi oleh server, tanpa label), `menunggu` (model
    ada, label belum), `tersedia` (ada label). Kartu Emosi di halaman hasil selalu dirender dan menampilkan
    keterangan, bukan galat atau grafik kosong.
- **Konsekuensi:** satu sesi ORT melayani sentimen + emosi (VRAM sama dengan baseline ±1 model BERT-base).
  Routing bahasa (KONSEP §7 langkah 6: hanya `id` ke IndoBERTweet) belum diterapkan di job sentiment; ikut
  agen deteksi bahasa saat merge.

## ADR-030 — Integrasi saat merge M3: satu GPU, satu slot ORT, satu tabel entitas (2026-12-02)
- **Konteks:** tujuh cabang M3 dikerjakan paralel dari basis yang sama (ADR-023 s.d. ADR-029). Masing-masing benar
  sendiri, tetapi bersinggungan di GPU (koordinator lease ADR-023, `ORTSlot` ADR-025, sesi ORT bersama ber-refcount
  ADR-026, sesi multihead ADR-029, whisper ADR-027) dan di entitas (tabel NER ADR-026 vs kartu ADR-028).
- **Keputusan:**
  - Migrasi sementara `0090_*` dinomori ulang berurutan: 00007 gpu_pemilik, 00008 bahasa_embedding, 00009 ner_entitas,
    00010 transkrip.
  - Encoder di opini-gpu (sentimen/multihead, embedding, NER) **bergantian** di satu `ORTSlot` (pipeline pemilik lama
    ditutup sebelum pipeline baru dibuat) di atas sesi ORT bersama ber-refcount. Semua pipeline (termasuk multihead)
    memakai `acquireSession`. Hanya sentimen yang dipanaskan saat start (latensi sesi live). Biaya: pergantian model
    memuat ulang pipeline (beberapa detik); urutan priority (sentimen 1, NER 2, embed 3) membatasi pergantian.
  - Ketiga processor encoder memegang GPU lewat koordinator ADR-023 (`ProcessPriority` dengan priority job River),
    diambil SEBELUM slot/mutex processor; hook Release encoder menutup sesi semua processor (`GPUOwnerOptions.Encoders`).
    Semua processor menjalankan unload Ollama sebelum cek VRAM.
  - Whisper (opini.exe): kontrak ADR-023 disambungkan — `Transcriber.GPU` mengambil `KindWhisper` (priority 4,
    ±1.300 MB) sebelum whisper-server dinyalakan, transkripsi memakai `Work.Context` (direbut → snooze 30 s), hook
    Release whisper mematikan server, dan `StartQueues` menjalankan koordinator `opini.exe@host#pid` bila antrean
    `transcript` dikonsumsi. Dengan koordinator, cek VRAM gerbang lama dilewati (sesi ORT yang lengket baru dilepas bila
    whisper terdaftar sebagai penunggu); cek "antrean gpu berisi job" tetap.
  - Kartu entitas (ADR-028) membaca tabel nyata ADR-026: `entities`/`entity_runs` hanya versi `nlp.NERModelVersion`,
    sama dengan `stats_entitas.go`. Chart canvas `entitas` diganti `EntitasCard` di halaman hasil.
  - Routing bahasa (ADR-024) berlaku juga untuk multihead: `UnlabeledSentimentFor` menyaring `lang.SentimentEligibleSQL`,
    dan `DeleteNonIndonesianSentiment` menghapus label sentimen + emosi semua model Indonesia (bukan hanya w11wo).
- **Konsekuensi:** `opini.exe` membesar ±128 MB karena model lingua-go ter-embed (ADR-024). Nama entitas PER tampil
  apa adanya (mis. `@handle` yang ditandai PER); penyamaran entitas sebelum tampil/ekspor dicatat untuk M4.

## ADR-031 — Alat uji terima M3: survei dari sesi, analisis batch, latensi sentimen live di DB uji (2026-12-02)
- **Konteks:** kriteria terima M3 (PROMPT §6) butuh (a) satu survei ≥ 10 ribu post teranalisis penuh dan (b) bukti
  sentimen pencarian ≤ 15 s saat batch berjalan. Belum ada cara membuat survei berisi post dari sesi, meng-enqueue
  seluruh pengayaan anggota survei sebagai batch, atau mengukur cakupannya. `opini e2e --gpu` mengukur latensi
  post→label, tetapi menghentikan container demo `opini-gpu` (dilarang saat uji terima), dan `opini bench pg` menolak
  DB uji yang sudah berisi koleksi nyata.
- **Keputusan:**
  - `opini survei buat|tambah|analisis|status` (`internal/jobs/survey.go`): anggota survei = post hasil run sesi
    pencarian/riset yang dipromosikan (`search_sessions.promoted_survey_id`), opsional disaring per platform; post
    transkrip anak dari video anggota ikut menjadi anggota. `analisis` meng-enqueue sentimen (routing bahasa ADR-024),
    NER, embedding, dan transkrip video yang belum ada dengan priority batch (bawaan 4; priority 1 ditolak karena milik
    sesi live), memakai saringan idempoten yang sama dengan job collect. `status` menghitung cakupan per pengayaan.
    "Teranalisis penuh" = post bertext dengan bahasa final (lingua/GlotLID, tidak ragu), sentimen bila dirutekan ke
    model Indonesia, NER (`entity_runs`), embedding e5 versi kini, dan untuk video aktif: transkrip berstatus final
    (`ok`, `terlalu_panjang`, `tidak_tersedia`, `kosong`). Wilayah dilaporkan (geoparse berjalan sinkron saat ingest
    untuk setiap post; post tanpa sebutan tempat memang tanpa baris), tidak menjadi syarat.
  - `opini bench sentimen-live --db <uji> --since <T0>`: latensi = label sentimen pertama − `first_collected_at` untuk
    post yang PERTAMA masuk DB lewat sesi Cepat sejak T0 (rumus sama dengan `opini e2e --gpu`), hanya post layak
    sentimen; post layak tanpa label = gagal. Juga mencatat job batch gpu (priority ≥ 2) sebagai bukti batch berjalan.
  - `opini bench pg --tambah` (hanya jalur ingest, `--upsert = --n`): pelengkap post sintetis ke DB uji berisi
    koleksi nyata. Video sintetis (YouTube/TikTok ber-ID palsu) tidak dimasukkan ke survei karena transkripnya tidak
    bermakna.
- **Konsekuensi:** uji terima dapat diulang tanpa menyentuh DB utama/opini-gpu demo. Latensi diukur di DB (jam DB),
  bukan di browser; e2e browser `--gpu` tetap alat terpisah yang butuh jendela tanpa demo.
- **Temuan uji terima dan perbaikannya (amandemen ADR-030):**
  - `ORTSlot` menutup pipeline pemilik lama setiap kali pemilik berganti. Dengan sentimen live (priority 1), NER
    sesi (2), embed sesi/enrich (3) dan batch (4) bergantian, worker gpu memuat ulang model 78× dalam ±13 menit
    (4–16 s per muat) dan sentimen live p95 = 24,6 s (gagal). Keputusan: `ORTSlot.Coexist` (bawaan opini-gpu):
    slot hanya menyerialkan GPU, pipeline sentimen + NER + e5 hidup bersama di sesi ORT bersama ber-refcount
    (ADR-026) dan ketiganya dipanaskan saat start. Bila VRAM kurang (`sessionVRAM`), pipeline lain ditutup satu per
    satu menurut `EvictOrder` (embed → NER → sentimen terakhir). `OPINI_GPU_ORT_SWAP=1` = perilaku lama.
  - NER: offset tokenizer bisa jatuh di tengah karakter multibyte (NBSP), `text[s:e]` menjadi UTF-8 tidak valid dan
    seluruh job NER (≤ 256 post) gagal permanen (SQLSTATE 22021). `AggregateFirst` kini melebarkan rentang ke batas
    rune; `writeNER` menyaring `strings.ToValidUTF8` sebagai lapis kedua.
  - Enrich artikel: cuplikan berita yang terdeteksi non-Indonesia tidak disentimen saat collect; bila teks artikel
    lengkap ternyata Indonesia, enrich hanya meng-enqueue embedding sehingga post layak di kartu sesi live tidak
    pernah berlabel. Enrich kini juga meng-enqueue sentimen (priority sesi) untuk post yang kini layak.
  - `bench sentimen-live` juga melaporkan latensi khusus post yang masuk DB sebelum job batch terakhir selesai
    ("selama batch").


**Pemeriksaan integrasi 3 Desember.** Promosi mengunci sesi yang telah berhenti, mengisi pseudonim dalam scope survei dan menghapus kunci scope sesi dalam transaksi yang sama (ADR-001). Untuk mencampur hasil koleksi dengan fixture, jalankan `bench pg --tambah` dengan `OPINI_TEST_INSTANCE_KEY` yang sama dengan kunci ingest **instans uji**. Sesi pengujian lama yang dibuat memakai kunci acak sekali pakai hanya dipakai untuk pemeriksaan agregat. Pemeriksaan VRAM per batch juga memperhitungkan anggaran GPU terkonfigurasi. Pengukur latensi memakai persentil ke-95 dan mensyaratkan post beririsan dengan job batch tanpa ID sesi yang pernah dicoba.

## ADR-M4-isu — Isu dari BERTopic: fit manual lewat CLI, penugasan centroid cosine di Go, kurasi ber-audit (2026-12-02)
- **Konteks:** PROMPT M4 meminta `bertopic_fit.py` (sampel ≤ 200 ribu, seed tercatat), penugasan centroid di Go, kurasi
  isu dengan `audit_log`, dan klaster isu aktif di halaman Pencarian. BERTopic butuh 6–10 GB RAM untuk 200 rb post
  (KONSEP §8) dan tidak butuh GPU; embedding e5-small halfvec(384) sudah dihasilkan M3.
- **Keputusan:**
  - `opini isu fit [--survey N] [--seed 42] [--sample 200000]` mengekspor sampel deterministik
    (`ORDER BY md5(post_pk:seed)`, teks dimasking `pseudo.Mask`) → `uv run --script ml/bertopic_fit.py` (dependensi
    PEP 723 terkunci di `ml/bertopic_fit.py.lock`) → impor dalam SATU transaksi: `topic_runs` (seed, sample_n,
    params, versi pustaka, model_id), `topics` (label c-TF-IDF, keyword, centroid, `min_similarity`), satu `issues`
    per topik, `post_topics` sampel, dan `audit_log` `isu.fit_impor`. Fit dijalankan manual (bukan job River): proses
    CPU berat dan jarang, tidak menyentuh GPU/aturan pemilik tunggal GPU (M3) sama sekali.
  - Embedding TIDAK dihitung ulang: `embedding_model=None` + vektor e5 M3. Centroid = rata-rata vektor e5 ter-normalisasi
    L2 anggota topik di ruang ASLI (bukan UMAP) agar penugasan Go berada di ruang yang sama. Ambang outlier per topik
    = persentil 5% kemiripan anggota sampel (`min_similarity`); di bawahnya post = topic_id −1 (tetap dicatat agar
    tidak diproses ulang).
  - Penugasan post baru: `internal/isu.Assigner` (cosine, float64, seri → topic_id terkecil; deterministik, tanpa GPU)
    dijalankan loop latar di worker (`isu.Loop`, tiap 15 s, `pg_try_advisory_xact_lock` → satu pelaksana antarproses):
    post sesi pencarian ≤ 24 jam lebih dulu, lalu sapuan bertahap per rentang post_pk. `opini isu assign` untuk
    penugasan penuh sekali jalan.
  - Satu run `aktif` per cakupan (indeks unik parsial pada `COALESCE(survey_id,0)`); run global (survey_id NULL)
    dipakai halaman Pencarian. Run lama diarsipkan, tidak dihapus (reproduksi).
  - Kurasi (`/isu`, peran admin & peneliti; coder hanya membaca): ubah nama, sembunyikan/tampilkan, gabung (topik isu
    asal dipindah ke isu tujuan, asal ditandai `merged_into` + hidden). Setiap perubahan + baris `audit_log`
    (`isu.ubah_nama|sembunyikan|tampilkan|gabung|run_aktif`, detail lama/baru/topik dipindah) dalam transaksi yang
    sama. Aksi tanpa perubahan (nama sama) tidak menulis audit.
  - Halaman Pencarian: `stats.issues` (12 isu teratas sesi, run global aktif, tanpa isu tersembunyi/tergabung) +
    `issues_pending` + `issues_active` ikut dihitung setiap stats (murah). ChartCard "Klaster isu" (bar) + chip isu;
    klik batang/chip memuat `GET /api/search/{id}/isu/{issue}` (≤ 48 kartu terbaru sesi untuk isu itu).
- **Konsekuensi:** Isu baru hanya muncul setelah peneliti menjalankan `opini isu fit`; sebelum itu kartu menampilkan
  petunjuk. Post tanpa embedding (M3 belum memproses) dihitung sebagai "menunggu embedding". Bila model embedding
  diganti, run lama tidak lagi menugaskan post baru (model_id berbeda) → fit ulang.
## ADR-M4-sampling-validasi — Desain sampel validasi: SRSWOR prevalensi + SRSWOR per strata kanal × bahasa × kelas (2026-12-02)
- **Konteks:** PROMPT M4 meminta sampling validasi acak + berstrata (kanal × bahasa × kelas) dengan `inclusion_prob`;
  KONSEP §7 gerbang "≥ 100–150 per strata kanal, plus sampel acak untuk prevalensi". Skema awal (`validation_samples`)
  tidak menyimpan desain, seed, atau ringkasan strata, dan tidak punya kunci unik.
- **Keputusan:**
  - Tabel baru `validation_batches` (seed, desain + ringkasan strata `{stratum, N, n, prob}` di jsonb, `frame_n`,
    versi kodebuku, `ls_project_id`, status). `validation_samples` mendapat FK ke batch, CHECK `0 < π ≤ 1`, unik
    `(batch_id, tujuan, post_pk)`, dan `ls_task_id`. Batch tidak pernah ditimpa (bukti metodologi).
  - Kerangka = post survei `inclusion_status='masuk'` yang punya teks/judul. Stratum = `platform|lang|kelas`; kelas =
    label model TERBARU untuk task (opsional dibatasi `model_id`); bahasa kosong → `und`, tanpa label → `tanpa_label`.
  - Prevalensi: acak sederhana tanpa pengembalian n dari N → π = n/N. Strata: SRSWOR di setiap stratum; alokasi
    `sama` (n_h = min(m, N_h), bawaan CLI untuk target 100–150 per strata) atau `proporsional` (metode sisa terbesar,
    Σn_h tepat, opsional minimum per stratum). π_h = n_h/N_h disimpan per baris; bobot analisis = 1/π.
  - Post yang terpilih di kedua sampel disimpan dua baris (tujuan berbeda, π masing-masing) tetapi dikirim sebagai
    SATU tugas anotasi.
  - Deterministik: kerangka diurutkan `post_pk`, RNG PCG(seed, fnv(aliran)); aliran per stratum sehingga stratum baru
    tidak menggeser sampel stratum lain. Seed bawaan dari crypto/rand, dicetak dan disimpan.
- **Konsekuensi:** Estimator Horvitz–Thompson tepat (Σ1/π = N_h, diuji). Kelas strata bergantung pada model saat batch
  dibuat (dicatat lewat `model_id`/waktu batch); label model yang berubah kemudian tidak mengubah batch lama.

## ADR-M4-label-studio — Label Studio lokal: image ter-pin digest, data di E:, token legacy lokal dari setup (2026-12-02)
- **Konteks:** PROMPT M4 meminta profil `annotate` dengan API impor/ekspor, tanpa login pihak ketiga. Label Studio
  1.23.2 (source `jwt_auth/models.py`) mematikan token legacy secara bawaan untuk organisasi baru dan menganjurkan
  Personal Access Token (JWT) yang hanya bisa dibuat lewat UI setelah login.
- **Keputusan:**
  - Compose `label-studio`: `heartexlabs/label-studio:1.23.2@sha256:afcc…4e12`, bind `127.0.0.1:8081`, data di
    `E:\opini-data\labelstudio` (bind mount; SQLite kecil), `mem_limit 1536m`, signup tanpa tautan dimatikan,
    telemetri dimatikan, healthcheck `/health/`. Volume bernama `opini-labelstudio` (belum pernah dipakai) dihapus
    dari compose (volume Docker tidak disentuh).
  - `.\tasks.ps1 annotate-up` menulis `secrets\labelstudio.env` sekali (ACL dikunci, nilai tidak dicetak):
    `LABEL_STUDIO_USERNAME=admin@opini.local`, sandi acak 24 karakter, `LABEL_STUDIO_USER_TOKEN` 40 hex acak. Start
    pertama `label-studio start --enable-legacy-api-token` membuat admin + token itu (`server.py _create_user`) dan
    organisasi dengan token legacy aktif. Klien Go (`internal/labelstudio`) membaca token dari berkas itu
    (`Authorization: Token …`) dan juga menerima PAT (JWT → `/api/token/refresh/` → Bearer).
  - Klien hanya mau host loopback (kecuali `AllowRemote`), tidak mengikuti redirect, dan tidak pernah memasukkan
    token ke pesan galat.
  - Tugas ke coder: teks dimasking (`pseudo.Mask`) + `@mention` → `@[akun]`, `url_public` tanpa handle, kanal ·
    bahasa; tanpa `author_pk`/handle. Konfigurasi Choices memakai `alias` sehingga ekspor berisi label kanonis
    (`pos/neu/neg`). `maximum_annotations` = overlap coder (bawaan 2) untuk α Krippendorff.
  - Coder: tabel `coders` (user Opini ↔ `ls_user_id`, peran `coder|adjudikator`). Anotasi diambil ke `annotations`
    (`source='labelstudio'`, `batch_id`, `ls_annotation_id`, `lead_time_s`); adjudikator → `is_adjudicated=true`.
    Anotasi dari pengguna LS yang belum dipetakan dilewati dan dilaporkan (tidak dibuat pengguna otomatis).
- **Konsekuensi:** Kredensial LS ada di `env_file` sehingga terlihat lewat `docker inspect` di mesin lokal (sama
  seperti Postgres). Token legacy berlaku sampai dirotasi dari UI LS; bila dirotasi, perbarui `secrets\labelstudio.env`
  atau set `OPINI_LABELSTUDIO_TOKEN`. Akun coder di LS dibuat admin dari UI LS (undangan), lalu dipetakan dengan
  `opini validasi coder --user <nama> --ls-user-id <id>` (`opini validasi ls-users` menampilkan id).

## ADR-M4-gerbang-validasi — Statistik validasi, koreksi ACC, bootstrap per penulis, dan gerbang publikasi (2026-12-02)
- **Konteks:** PROMPT M4 dan KONSEP §8 mewajibkan α Krippendorff, F1 per kanal/bahasa, koreksi kuantifikasi ACC/PACC,
  bootstrap per penulis, dan gerbang α (≥ 0,80 terbit, 0,667–0,80 tentatif, < 0,667 blokir). UI harus menampilkan
  sentimen terkoreksi + CI + status gerbang secara jujur, termasuk saat belum ada anotasi.
- **Keputusan:**
  - Paket murni `internal/analysis` (tanpa DB, deterministik per seed): `KrippendorffAlpha` (nominal/ordinal, matriks
    koinsidensi Krippendorff 2011), `Confusion`/`MacroF1` (konvensi sklearn `average="macro"`, `zero_division=0`,
    kelas yang tidak muncul di emas maupun prediksi tidak dihitung), `EvalByGroup` (kanal × bahasa + agregat "*"),
    `Quantify` (ACC dengan prediksi keras; PACC dengan posterior bila tersedia), `BootstrapClusters`, `Gate`.
  - Nilai referensi: contoh baku Krippendorff (2011) §C (nominal .743, ordinal .815) + 12 kasus acak yang dihitung
    paket PyPI `krippendorff==0.8.1` (`testdata/krippendorff_ref.json`, diverifikasi ulang dengan
    `scripts/ref/krippendorff_ref.py`); macro-F1 dicocokkan dengan angka sklearn; persentil dengan numpy tipe 7; ACC
    biner dengan rumus Forman (p̂ = (q − fpr)/(tpr − fpr)).
  - ACC multikelas: inversi eksak Mᵀp = q; bila singular atau di luar simpleks → kuadrat terkecil terkendala pada
    simpleks (gradien terproyeksi, setara QuaPy "optim"), ditandai "solusi dibatasi ke simpleks" di UI.
    Halaman hasil memakai ACC karena label sentimen yang tersimpan adalah label keras; PACC tersedia di paket untuk
    model yang menyimpan posterior.
  - Bootstrap per penulis: unit resampling = `author_hash` scope (ADR-001; post tanpa hash = klaster sendiri), data
    test dan validasi diresampel independen tiap replikasi, CI persentil 95%, B = 1.000, seed 20261202 (dicetak di UI).
  - Gerbang: α (nominal, label coder non-adjudikasi) menentukan status dasar. Syarat lain KONSEP §8 yang belum
    terpenuhi (macro-F1 agregat/per kanal < target, sampel tervalidasi per kanal < 100) hanya **menurunkan** terbit →
    tentatif dan dicatat sebagai alasan, tidak pernah menaikkan. Target macro-F1 baku 0,70 sampai kodebuku menetapkan.
    Tanpa anotasi → "Belum divalidasi" (satu kueri EXISTS, aman tiap render). α tak terdefinisi → tetap "belum".
  - Label emas = anotasi adjudikasi bila ada, selain itu mayoritas tunggal; seri tanpa adjudikasi tidak dipakai.
  - UI: panel rail "Sentimen terkoreksi" di halaman hasil (`views.ValidasiPanel`). Angka terkoreksi + CI hanya tampil
    bila status terbit/tentatif; status blokir menampilkan α/F1 dan alasan tanpa angka terkoreksi; galat hitung
    ditampilkan sebagai "Status validasi gagal dihitung", bukan "belum divalidasi". `validasi.Scope{SurveyID}` sudah
    dipakai pada dasbor survei dan menampilkan panel yang sama.
- **Konsekuensi:** Angka terkoreksi tidak pernah tampil tanpa badge gerbang. CI bootstrap B = 1.000 dihitung saat render
  halaman hasil bila ada anotasi (puluhan–ratusan ms untuk ribuan post); bila menjadi berat, pindahkan ke job River +
  cache per sesi. `krippendorff==0.8.1` berlisensi GPL-3.0 tetapi hanya dipakai sebagai alat verifikasi pengembang,
  tidak ditautkan atau didistribusikan bersama binary.


### Integrasi M4, 3 Desember 2026

Migrasi 00011 menambah kurasi isu. Migrasi 00012 menambah batch validasi dan anotasi Label Studio. Satu post dapat menjadi anggota beberapa survei, dan seorang coder dapat memberi label yang berbeda di setiap batch. Kunci unik anotasi mencakup batch, post, tugas, coder, dan peran adjudikasi. Pembacaan validasi memilih anotasi dari survei terkait dan satu suara terbaru per coder. Anotasi manual lama tanpa batch tetap berlaku pada post aslinya. Sesi pencarian dapat menggunakan anotasi batch dari survei hasil promosinya.

Perhitungan ACC memakai pasangan prediksi dan label emas pada post yang masuk sampel acak prevalensi untuk survei dan tugas tersebut. Sampel berstrata tetap tersedia untuk pemeriksaan kesepakatan dan F1. Pengambilan ulang ekspor lengkap dari Label Studio memperbarui anotasi dalam transaksi per batch, termasuk mencabut anotasi yang telah dihapus atau dibatalkan.

### M5 - Reproduksibilitas, penarikan sumber dan persetujuan

Snapshot menyimpan anggota survei berstatus masuk dalam urutan ID, data publik termasking, versi kodebuku dan model, serta penilaian validasi. Perubahan pada isi beku atau metrik alfa dan macro-F1 mengubah checksum. Snapshot lama tetap dapat dibaca dengan algoritme hash aslinya. Saat menampilkan atau mengekspor, aplikasi memeriksa ketersediaan post agar konten yang telah ditarik disembunyikan. Salinan berkas yang sudah diunduh berada di tangan penerima.

Statistik deskriptif pada brief dihitung oleh Go. Ollama menyusun klaim dari bukti termasking. Pemeriksaan kutipan verbatim dan model NLI lokal menilai dukungan teks untuk klaim. Peneliti menyetujui opsi kebijakan setelah gerbang akademik pada snapshot dan survei saat tinjauan sama-sama memenuhi syarat. Uji terima menggunakan data dan label sintetis, termasuk untuk membuka gerbang publikasi secara terkontrol.

### M6 — Batas graf interaktif dan pemulihan pencabutan

Uji pada graf dengan 128.000 relasi menunjukkan bahwa memangkas simpul setelah PageRank dapat menghilangkan semua relasinya dan mengalokasikan 806,6 MB selama satu perhitungan. Pemilihan relasi kini mempertahankan kedua ujung sebelum PageRank dihitung, hingga 180 simpul dan 720 relasi. UI menyajikan jumlah dan bobot sebelum dan sesudah pemilihan. Komunitas dan PageRank yang dilaporkan berlaku pada proyeksi graf tersebut. [Metode dan benchmark](tasks/m6-jaringan-s2.md)

Cadangan yang mendahului penarikan dapat memuat materi yang sudah dicabut. Pemulihan menggunakan ledger terkini yang disimpan terpisah, menerapkannya pada staging, dan mengisi target setelah pemeriksaan lulus. Cadangan pengganti harus berhasil sebelum snapshot lama dibersihkan. [Protokol pemulihan dan uji kegagalan](tasks/m6-backup.md)

### ADR-DEV-LINUX — Jalur pengembangan Linux dan Codespaces

Jalur produksi tetap Windows native dengan `tasks.ps1`. Untuk membuka Opini dari GitHub tanpa laptop Windows, `scripts/dev-linux.sh` menyiapkan Postgres 17 + pgvector di Docker, membangun CSS dengan Tailwind Linux v4.3.5 (sha256 dipin di skrip), menjalankan migrasi dan `serve --with-worker`. `.devcontainer/devcontainer.json` memanggil skrip itu dan meneruskan port 8080 secara privat. Rahasia dibuat di `$OPINI_DATA/secrets` dan tidak masuk git. Kata sandi admin tetap diketik pengguna lewat `opini user add`. GPU, Ollama dan worker sosial tidak tersedia di jalur ini.

### ADR-DOCKER-APP — Menjalankan Opini di mesin yang hanya punya Docker

Laptop baru tanpa Go, templ, dan drive E: tidak dapat memakai `tasks.ps1 up`. `deploy/docker-compose.app.yml` membangun `deploy/Dockerfile.app` langsung dari repo GitHub, lalu menjalankan UI dan worker CPU di container. Ini menyimpang dari aturan `opini.exe` native, sehingga jalur produksi tetap `tasks.ps1`.

Postgres di jalur ini tidak membuka TCP. App memakai socket Unix lewat volume bersama, sehingga autentikasi `trust` hanya berlaku bagi container yang memasang volume itu. Di dalam container server mendengarkan 0.0.0.0, tetapi port host hanya dibuka di 127.0.0.1:8080. Kunci instans dibuat sekali di volume `opini-app-data`. Kata sandi admin tetap diketik pengguna di terminal. Image memuat yt-dlp untuk pencarian YouTube dan worker Play Store karena keduanya tidak memerlukan akun. GPU, Ollama, ffmpeg, kolektor BPS dan worker sosial tidak tersedia. Nama project, container dan volume dibedakan dari instalasi utama agar datanya tidak tersentuh.

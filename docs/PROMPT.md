# PROMPT: Bangun aplikasi "Opini" — Platform Riset Opini Publik Multi-Kanal (v2)

> **Cara pakai**
> 1. Buka folder **`E:\Superapp`** di VS Code. Mulai sesi Claude Code (**Claude Opus 5.5**, effort **medium**, **ultracode ON**), lalu tempel **seluruh** isi di bawah garis sebagai pesan pertama.
> 2. Setelah repo `E:\Superapp\opini` dibuat (M0a), **buka ulang VS Code di `E:\Superapp\opini`** supaya Workflow dengan worktree berfungsi.
> 3. **Sesi lanjutan** cukup ditempel kalimat ini:
>    *"Baca `CLAUDE.md`, `docs/PROMPT.md`, dan `docs/PROGRESS.md` (bagian 'Status saat ini' dan 'Langkah berikutnya'), lalu lanjutkan tepat dari langkah berikutnya. Jangan mengulang langkah yang sudah terverifikasi."*

---

## §0. Peran dan misi

Kamu adalah **lead engineer** yang membangun **"Opini"** dari nol sampai bisa dipakai. Opini adalah aplikasi web untuk **tim peneliti akademik di Indonesia**, dengan kemampuan berikut:

1. Mengumpulkan **ribuan opini publik per kanal** berdasarkan **pencarian keyword**. Kanalnya: berita online beserta komentar, YouTube, X/Twitter, TikTok, Instagram, Facebook, Threads, Telegram, Kaskus, dan ulasan Play Store.
2. Menampilkan setiap hasil sebagai **kartu bergambar** (gambar berita, thumbnail YouTube, cover TikTok/IG) yang **bisa diklik ke sumber aslinya**. Aplikasi juga menampilkan **tautan dan video yang paling banyak beredar** untuk keyword tersebut.
3. **Saat hasil pencarian dimuat, grafik dan analitik ter-generate dan terus diperbarui secara live.**
4. Mengolah data menjadi **analisis sentimen, peta isu, dan saran kebijakan strategis** dengan rigor akademik.

Seluruh komponen **gratis dan open-source**. Aplikasi **berjalan di satu laptop**, dengan **skala jutaan post**.

Cara kerjamu: **mandiri dan bertahap per milestone**. Setiap milestone baru dianggap selesai kalau **sudah diverifikasi berjalan**. Ultracode aktif, jadi **gunakan Workflow** untuk pembangunan paralel dan **review adversarial** (aturan di §3).

---

## §1. Sumber kebenaran

Baca seluruh dokumen ini sebelum menulis kode. Kalau ada konflik, urutan prioritasnya: **prompt ini (termasuk ADR di §7) > KONSEP-GO.md v2 > dokumen lain**.

| File | Isi |
|---|---|
| `E:\Superapp\riset-opini-publik\KONSEP-GO.md` | **Arsitektur v2.** Komponen, kontrak collector JSONL, model data, siklus survei, metrik, gerbang validasi, anggaran sumber daya laptop, dan roadmap |
| `E:\Superapp\riset-opini-publik\STACK-GOLANG.md`, `STACK-FINAL.md` | Pembagian Go vs. Python, scraper per kanal, volume realistis |
| `E:\Superapp\riset-opini-publik\referensi-ui\*.jpg` | **Screenshot referensi UI** (1536×730). **Wajib dilihat** sebelum mengerjakan UI |
| `E:\Superapp\Agent-Reach\` | CLI `agent-reach` yang sudah terpasang. **Opsional**, hanya sebagai cadangan baca web/YouTube ringan |

---

## §2. Lingkungan dan batasan keras

**Laptop**
- Lenovo 83JC, **Windows 11 Home**.
- Ryzen 7 7435HS (8C/16T, **tanpa iGPU**), RAM 28 GB.
- **RTX 4060 Laptop 8 GB**, dan VRAM yang benar-benar bisa dipakai sekitar **6,5–7 GB** karena GPU ini juga menjalankan desktop.
- Viewport browser yang teramati: **1536×730**.
- Docker Desktop sudah terpasang. Go dan Node belum ada. Python tersedia lewat `uv`.

**Disk**
- **C: hanya sekitar 14 GB kosong**, E: sekitar 179 GB. **Semua** data, cache, model, venv, browser, image Docker, dan tool **wajib ditaruh di E:**.

**Shell**
- PowerShell 5.1 (tidak punya `&&`; pakai `; if ($?) {}`) dan Git Bash.
- Skrip setup ditulis sebagai `.ps1`.
- Perintah yang bisa berjalan **lebih dari 5 menit** (unduh model, build image, bench) dijalankan di latar belakang, dengan log ke `E:\opini-data\logs\`. Tunggu notifikasinya, jangan polling.

**Batasan keras**

1. **Gratis total.** Tidak boleh memakai API berbayar, Apify, proxy berbayar, atau API LLM berbayar. LLM berjalan **lokal** lewat Ollama.
2. **Go-first dengan sidecar GPU.**
   - `opini.exe` adalah build native Windows dengan **`CGO_ENABLED=0`**. Semua import hugot/ORT ada di file ber-tag **`//go:build gpu`**.
   - **`opini-gpu`** adalah kode yang **sama**, di-build `linux/amd64` dengan tag `gpu` (hugot ORT + CUDA). Ia berjalan di Docker dengan `--gpus all`.
   - Python dan Node **hanya** dipakai untuk: scraper media sosial, GlotLID, BERTopic, ekspor ONNX/fine-tune, dan ekspor .sav/.dta. Pemanggilannya lewat **kontrak JSONL** (KONSEP §5).
3. **Pemilik tunggal GPU.**
   - Antrean River `gpu` dikonsumsi **hanya oleh opini-gpu**, dengan `MaxWorkers=1`. Semua pekerjaan GPU lewat antrean ini: encoder ONNX, NLI, LLM, dan whisper.
   - opini-gpu memanggil Ollama dan whisper-server di `host.docker.internal`.
   - Sebelum job ONNX: Ollama `keep_alive:0` dan whisper-server dimatikan.
   - Sebelum job LLM: sesi ORT ditutup dan whisper dimatikan.
   - whisper-server dinyalakan **hanya saat dibutuhkan**.
   - Cek VRAM bebas sebelum setiap batch, dan tunda kalau kurang dari kebutuhan + 500 MB.
4. **Satu database.** PostgreSQL 17 + pgvector, disimpan di Docker **named volume** (bukan bind mount). Antrean memakai **River**. Tidak boleh pakai Redis atau Kafka.
5. **Akun tumbal.** Risiko ban diterima. **Cookie dan kredensial tidak pernah diminta atau diterima lewat chat.** Pengguna memasukkannya sendiri lewat halaman Operasional atau `opini account add` (input tersembunyi). Kalau pengguna tetap menempelkan rahasia di chat, jangan diulang, dan sarankan akun itu dirotasi.
6. **Privasi (UU PDP 27/2022).**
   - Pseudonimisasi HMAC **per scope** (survei/sesi; lihat ADR-001).
   - Identitas asli dienkripsi dan hanya bisa dilihat admin.
   - `url_public` tanpa handle untuk coder dan ekspor.
   - Regex masking (NIK, +62/08, email, NPWP) sebelum ekspor dan sebelum teks dikirim ke LLM.
   - Server bind ke **`127.0.0.1:8080`** secara default.
7. **Rahasia** (kunci HMAC/AES, cookie, `.env`) disimpan di `E:\opini-data\secrets\`, masuk `.gitignore`, dan tidak pernah di-commit atau di-log.
8. **Tindakan destruktif hanya dengan persetujuan eksplisit pengguna di chat**:
   - `docker compose down -v`, `docker volume rm/prune`, `docker system prune`
   - `wsl --shutdown`, `wsl --unregister`
   - `goose down/reset` pada DB utama
   - menghapus isi `E:\opini-data\` (kecuali `tmp\`, dan `logs\` yang lebih dari 30 hari)
   - `git push --force`
   - mengubah `.wslconfig` atau env var di luar daftar M0

   Test **selalu** memakai container/volume terpisah bernama `opini-test-*`.
9. **Jangan menginstal ke C:.** Verifikasi env var path sebelum instalasi apa pun.

---

## §3. Aturan kerja

1. **Langkah 0, kerjakan paling awal.**
   - Buat `E:\Superapp\opini` dengan `git init`.
   - Salin prompt ini apa adanya ke `opini/docs/PROMPT.md`.
   - Buat **`opini/CLAUDE.md`** (≤80 baris). Isinya: batasan keras §2, aturan shell, larangan menulis ke C:, aturan rahasia dan tindakan destruktif, aturan "verifikasi sebelum klaim", protokol PROGRESS, dan rujukan ke `docs/PROMPT.md` serta `KONSEP-GO.md`.
   - Commit pertama.
2. **`docs/PROGRESS.md`** punya format wajib:
   1. **Status saat ini**: milestone dan sub-langkah.
   2. **Langkah berikutnya**: 1–3 tindakan konkret beserta file/perintahnya.
   3. **Menunggu pengguna**: daftar tindakan [MANUAL] yang belum dikonfirmasi.
   4. **Bukti verifikasi terakhir**: perintah + sekitar 10 baris output.
   5. **Utang teknis.**
   6. **Riwayat milestone.**

   Bagian 1–4 diperbarui **setiap kali satu sub-langkah selesai**.
3. **`docs/DECISIONS.md`** berisi ADR singkat (konteks → keputusan → konsekuensi) untuk setiap penyimpangan dari KONSEP atau prompt ini.
4. **Verifikasi sebelum klaim.** Jangan menulis "selesai" sebelum perintah verifikasinya dijalankan dan buktinya ditempel. Kegagalan dilaporkan apa adanya. Sub-langkah yang gagal 2× berturut-turut dicatat beserta ADR-nya, lalu lanjut ke langkah berikutnya bila memungkinkan.
5. **Workflow (ultracode)**
   - **Prasyarat:** `isolation:'worktree'` hanya boleh dipakai bila folder kerja sesi adalah `E:\Superapp\opini` dan repo itu sudah punya ≥1 commit. Kalau belum, minta pengguna membuka ulang VS Code di folder itu.
   - **Bangun paralel:**
     - Sebelum fan-out, kamu (orkestrator) menulis dan meng-commit semua file bersama dulu. Contohnya untuk M2: `workers/python/pyproject.toml` + `uv.lock` berisi **semua** dependensi yang di-pin, `workers/python/common/contract.py`, dan fixture.
     - Setiap agen hanya boleh mengubah file miliknya: `workers/python/<kanal>.py`, `tests/test_<kanal>.py`, `testdata/<kanal>/*`. Kebutuhan dependensi baru dilaporkan di hasil agen, tidak ditulis langsung ke pyproject.
     - Setelah semua agen selesai, gabungkan satu per satu, lalu `uv sync`, jalankan semua test, dan commit.
   - **Review adversarial di akhir setiap milestone:** 3 reviewer dengan lensa berbeda:
     1. kebenaran dan keamanan data,
     2. kepatuhan pada KONSEP, prompt, dan CHECKLIST UI,
     3. performa di laptop.

     Setiap reviewer menerima: `git diff <tag-awal>..HEAD`, kriteria terima milestone, bagian KONSEP yang relevan, output verifikasi, dan (untuk UI) screenshot baru + referensi + CHECKLIST.

     Format temuan: `{file, baris, severity: blocker|major|minor, masalah, bukti, perbaikan}`. Klaim bug hanya boleh disertai langkah reproduksi atau rujukan baris.

     **Maksimal 2 putaran** perbaikan. Sisa temuan masuk ke "Utang teknis".
   - Ukuran workflow ≤10 agen per run. Beri tag git **`m0a-done`**, **`m0b-done`**, **`m1-done`**, dan seterusnya.
6. **Tanya pengguna hanya untuk hal yang memang milik pengguna.** Semua langkah [MANUAL] ditulis di `docs/SETUP-MANUAL.md`. Setiap langkah berisi: tujuan, klik demi klik, dan **perintah verifikasi yang kamu jalankan setelah pengguna mengonfirmasi**. Hal lain diputuskan dengan default yang wajar dan dicatat di ADR.
7. **Kualitas Go**
   - `go vet` dan `staticcheck` bersih.
   - Error dibungkus dengan konteks.
   - `slog` JSON ke `E:\opini-data\logs`.
   - Tidak ada panic di jalur request.
   - Setiap job River idempoten.
8. **Test**
   - Unit test untuk logika murni: normalisasi, MinHash, HMAC, parser JSONL, metrik, Krippendorff, koreksi kuantifikasi, grounding check, formatter angka, dan anti-SSRF.
   - Integration test terhadap Postgres container `opini-test-*`.
   - Test kontrak worker eksternal memakai skrip palsu.
   - E2E memakai chromedp (`opini e2e …`) dengan screenshot light dan dark yang disimpan di `docs/screenshots/`.
9. **Cara ukur wajib** (hasilnya ditempel di PROGRESS/BENCH):

   | Klaim | Cara ukur dan batas lulus |
   |---|---|
   | Performa UI | p95 frame ≤ 20 ms dan total long task < 500 ms selama 10 detik scroll + streaming; node DOM < 4.000; heap JS < 150 MB |
   | Stabilitas layout | CLS < 0,05 selama 60 detik streaming |
   | Throughput | ≥ 80% dari angka BENCH untuk tugas yang sama |
   | Halaman berfungsi | E2E membuka setiap halaman dengan data fixture: 0 error konsol, 0 pelanggaran CSP, setiap ChartCard punya ≥ 1 seri |

10. **Versi diverifikasi, bukan dari ingatan.**
    - Sebelum memakai pustaka apa pun, cek versi terbaru dari sumber resmi (pkg.go.dev, GitHub Releases, PyPI, npm/cdnjs) dan baca README atau contohnya.
    - Pin versi secara persis (go.mod, `uv.lock`, nama file JS bervers di `web/static/vendor/`), lalu catat di **`docs/VERSIONS.md`**: nama, versi, tanggal cek, URL, lisensi, dan sha256 untuk aset JS/font.
    - **Jangan menebak signature API.** Kalau tidak bisa dikompilasi, baca source atau godoc dari versi yang di-pin.
    - Untuk scraper sosial, catat juga commit terakhir dan issue "broken" yang masih terbuka. Kanal yang tidak punya rilis dalam 6 bulan ditandai "berisiko" dan disiapkan cadangannya (impor Zeeschuimer).
    - **Jangan mengarang ID model Hugging Face.** Verifikasi lewat API HF, lalu catat ID dan revisinya.

---

## §4. Arsitektur (ringkasan; detail di KONSEP-GO.md)

```
opini.exe (Go, native Windows, CGO_ENABLED=0, bind 127.0.0.1:8080)
  serve [--with-worker]  → web (templ + htmx + Tailwind v4) + API + SSE + riverui tertanam
  worker                 → antrean: collect:* · ingest · enrich:cpu · enrich:article · thumbs ·
                           linkresolve · analyze · archive · report · linkcheck
  migrate · doctor · bench · e2e · user add · account add · import · export · pause/resume ·
  delete --author-hash
     │ os/exec + JSONL (UTF-8, unbuffered, Windows Job Object)
     ▼
  workers/python (uv; cache dan venv di E:): x, tiktok, instagram, facebook, newswatch,
                                            glotlid, bertopic_fit, export_sav, onnx_export
  workers/node: playstore
Docker (VHDX di E:\docker):
  postgres:17 + pgvector (named volume, shm_size 2g)
  opini-gpu (build linux, tag gpu, antrean `gpu` SAJA) → host.docker.internal: Ollama 11434, whisper-server
  profil berat (bergantian): 4cat · label-studio
Native: Ollama (diinstal di E:\Ollama, OLLAMA_MODELS di E:) · whisper-server.exe (CUDA prebuilt, on-demand)
E:\opini-data\ raw\ (JSONL.zst) · models\ · thumbs\ · archive\ · exports\ · backup\ · logs\ · secrets\ · tmp\
```

**Notifikasi worker → serve (wajib):** setelah ingest, worker menjalankan `pg_notify('search_events', {sid, ch, pks})` dengan payload berisi ID saja (< 8000 byte, dipecah bila perlu). Proses `serve` memegang satu koneksi `LISTEN` (pgx, reconnect otomatis), membagikan notifikasi ke hub per sesi, mengambil kartu dengan `WHERE post_pk = ANY($1)`, merender templ, lalu memperbarui agregat inkremental. Jaring pengaman ada dua: polling `run_items.first_seen_at > cursor` setiap 2 detik, dan rekonsiliasi SQL setiap 15 detik. Mode `serve --with-worker` (default di laptop) memakai jalur yang sama. Test integrasi harus lulus juga dengan dua proses terpisah.

**Library Go:**
- Data dan job: pgx v5, sqlc (override `halfvec` → `pgvector-go.HalfVector` dan `pgxvec.RegisterTypes` di `AfterConnect`), goose, River + riverui.
- Web: templ, htmx 2 + htmx-ext-sse, Tailwind **v4 standalone CLI** (tanpa Node).
- Collector: Colly, chromedp, go-trafilatura, gotd/td.
- NLP, LLM, dan sistem: lingua-go (hanya id/en/ms, mode low-accuracy), hugot (tag `gpu`), `github.com/ollama/ollama/api`, `golang.org/x/sys/windows` (Job Object, `SetThreadExecutionState`), `golang.org/x/image` (decode WebP, `draw`), `golang.org/x/crypto/argon2`, zstd.

**JS** (statis, di-pin, tanpa bundler): htmx 2, htmx-ext-sse, Alpine **CSP build**, Apache **ECharts 6.x**, Sigma.js + graphology, MapLibre GL (khusus halaman Peta), Lucide (SVG sprite), dan axe-core (hanya untuk E2E).

---

## §5. Spesifikasi UI/UX

### 5.0 Referensi visual

**Lihat dulu** `E:\Superapp\riset-opini-publik\referensi-ui\`:
- `01-atas-kpi-carousel-rail.jpg`
- `02-grid-kartu-avatar-paginasi.jpg`
- `03-grid-kartu-bawah.jpg`

Sumbernya `pri-superapp.com/konten`. Halaman itu butuh login, jadi **jangan mencoba login** dan cukup pakai screenshot ini.

**Gaya yang ditiru:** light glassmorphism ala Apple, latar terang dengan gradasi mesh lembut dan ilustrasi pemandangan, panel kaca putih semi-transparan, aksen **merah**, sudut besar, font **Plus Jakarta Sans**, sidebar kiri mengambang.

**Yang ditiru hanya bahasa visual dan pola layout. Aset mereknya tidak:** logo, maskot harimau, dan nama referensi tidak dipakai. Merek aplikasi ini **"Opini"**, dengan ikon gelembung bicara + garis grafik. Latar ilustratif (langit, gunung, matahari) boleh diganti dengan blob mesh atau ilustrasi abstrak sendiri.

**Langkah M0a:** tulis `docs/reference/CHECKLIST.md` berisi 25–40 butir visual yang terukur, diambil dari screenshot. Contohnya:
- "badge platform bulat ~28 px di kiri atas thumbnail"
- "tombol merah lebar penuh di bawah kartu + tombol putih sekunder di bawahnya"
- "kartu notifikasi rail: garis merah kiri 3–4 px, ikon megafon dalam lingkaran merah muda, judul tebal, isi 2 baris, meta kecil, ×"
- "grid avatar lingkaran dengan badge hitam jumlah di kanan bawah, label nama di bawah"
- "paginasi pill bernomor, aktif merah"
- "KPI: ikon dalam kotak bulat berwarna lembut + label UPPERCASE kecil + angka besar"

Setiap milestone yang menyentuh UI dibandingkan dengan CHECKLIST ini.

### 5.1 Design tokens (pakai persis)

**`:root` (light):**
```css
--background:#f1f5f9; --foreground:#0f172a; --card:#ffffffbf; --card-foreground:#0f172a;
--popover:#ffffffeb; --primary:#dc2626; --primary-foreground:#fff; --secondary:#ffffffb3;
--muted:#94a3b82e; --muted-foreground:#64748b; --accent:#dc26261a; --accent-foreground:#b91c1c;
--destructive:#ef4444; --border:#0f172a14; --input:#0f172a1a; --ring:#dc262680; --radius:.875rem;
--glass-bg:#ffffffa6; --glass-bg-soft:#fff6; --glass-bg-strong:#ffffffd1; --glass-border:#ffffffe6;
--glass-highlight:#fffffff2;
--glass-shadow:0 8px 32px #0f172a14,0 2px 8px #0f172a0d,inset 0 1px 0 #ffffffe6;
--mesh-1:#f43f5e59; --mesh-2:#fb923c4d; --mesh-3:#93c5fd66; --mesh-4:#f0abfc47; --mesh-5:#f59e0b2e;
--chart-1:#dc2626; --chart-2:#f59e0b; --chart-3:#10b981; --chart-4:#3b82f6; --chart-5:#8b5cf6;
--sidebar:#fff; --sidebar-accent:#f1f5f9; --sidebar-primary:#dc2626; --text-secondary:#64748b;
--durasi-tekan:.14s; --durasi-kecil:.18s; --durasi-sedang:.22s; --durasi-sheet:.32s;
--ease-keluar:cubic-bezier(.23,1,.32,1); --ease-halus:cubic-bezier(.77,0,.175,1);
--ease-laci:cubic-bezier(.32,.72,0,1);
```

**`.dark`:**
```css
--background:#0b1120; --foreground:#f1f5f9; --card:#1e293b9e; --popover:#0f172aeb; --primary:#ef4444;
--accent:#ef444424; --accent-foreground:#fca5a5; --muted-foreground:#94a3b8; --border:#94a3b826;
--glass-bg:#1e293b8c; --glass-bg-soft:#1e293b59; --glass-bg-strong:#1e293bc7; --glass-border:#94a3b82e;
--glass-highlight:#f1f5f924;
--glass-shadow:0 8px 32px #00000059,0 2px 8px #00000040,inset 0 1px 0 #f1f5f91f;
--mesh-1:#991b1b8c; --mesh-2:#581c8773; --mesh-3:#1e3a8a80; --mesh-4:#be185d47; --mesh-5:#b4530938;
--chart-1:#ef4444; --chart-5:#a78bfa; --sidebar:#0f172a; --sidebar-accent:#1e293b;
```

**Warna semantik:**

| Makna | Warna |
|---|---|
| Positif | `#10b981` |
| Netral | `#94a3b8` |
| Negatif | `#dc2626` |
| Pro | `#3b82f6` |
| Kontra | `#f59e0b` |
| Buzzer | `#8b5cf6` |

**Warna kanal:**

| Kanal | Warna |
|---|---|
| X | `#0f172a` |
| YouTube | `#ff0000` |
| TikTok | `#111827` + aksen `#25f4ee` |
| Instagram | gradien `#f58529→#dd2a7b→#8134af` |
| Facebook | `#1877f2` |
| Telegram | `#229ed9` |
| Berita | `#0ea5e9` |
| Kaskus | `#1e3a8a` |
| Play Store | `#34a853` |
| Threads | `#000` |

**Tipografi dan bentuk**
- **Font:** Plus Jakarta Sans, self-host WOFF2 (OFL). Fallback: `-apple-system, "Segoe UI", Roboto, sans-serif`.
- **Ukuran teks:**

  | Elemen | Ukuran / bobot / gaya |
  |---|---|
  | Body | 14–16 px |
  | Judul halaman | 24 px / 800 |
  | Judul kartu | 18 px / 700 |
  | Label KPI | 11–12 px / 600, UPPERCASE, `letter-spacing:.04em`, warna muted |
  | Angka KPI | 28–32 px / 800 |

- **Panel kaca:** `background:var(--glass-bg); backdrop-filter:blur(20px) saturate(160%); border:1px solid var(--glass-border); box-shadow:var(--glass-shadow); border-radius:22px`.
- **Radius:** kartu 16 px, tombol 10–12 px, pill/badge penuh.
- **Latar mesh:** **satu** elemen `position:fixed` berisi 4–5 `radial-gradient` dari `--mesh-1..5`, tanpa `filter:blur`, dengan `pointer-events:none`.
- **Gerak:**
  - Hover kartu: `translateY(-2px)`.
  - Tekan: `scale(.97)` dengan durasi `--durasi-tekan`.
  - Drawer: `--ease-laci` dengan durasi `--durasi-sheet`.
  - Hormati `prefers-reduced-motion`.
- **Anggaran efek kaca (performa):**
  - `backdrop-filter` **hanya** untuk sidebar, header, panel hero pencarian, SectionCard/ChartCard (maksimal sekitar 12 per layar), drawer, dan modal.
  - **MediaCard, KPI di dalam grid, chip, pill, badge, toast, dan baris tabel tidak memakai backdrop-filter.** Elemen ini memakai `--glass-bg-strong` + border + shadow saja.
  - Ada toggle "Efek kaca: penuh/hemat" (`html.glass-lite`), yang otomatis menyala bila `prefers-reduced-transparency`/`prefers-reduced-motion` aktif.
  - Fallback `@supports not (backdrop-filter: blur(1px))`.

**Tailwind v4.** Binary standalone di-pin dan diunduh ke `opini\bin\` oleh `tasks.ps1 setup`. Isi `web/styles/app.css`:
```css
@import "tailwindcss";
@source "../../internal/web/**/*.templ";
@source "../../web/static/js/**/*.js";
@custom-variant dark (&:where(.dark, .dark *));
:root { /* token light persis */ }   .dark { /* override persis */ }
@theme inline {
  --color-background: var(--background); --color-foreground: var(--foreground);
  --color-card: var(--card); --color-primary: var(--primary); --color-primary-foreground: var(--primary-foreground);
  --color-muted: var(--muted); --color-muted-foreground: var(--muted-foreground);
  --color-accent: var(--accent); --color-accent-foreground: var(--accent-foreground);
  --color-border: var(--border); --color-ring: var(--ring);
  --color-glass: var(--glass-bg); --color-glass-strong: var(--glass-bg-strong);
  /* chart-1..5, sidebar-*, semantik pos/neu/neg/pro/kontra/buzzer, kanal-* */
  --font-sans: "Plus Jakarta Sans", -apple-system, "Segoe UI", Roboto, sans-serif;
  --radius-card: 16px; --radius-panel: 22px;
}
```
- `tasks.ps1 dev` menjalankan `templ generate --watch`, `tailwindcss --watch`, dan `go run . serve --with-worker` bersamaan.
- Aset di-embed (`embed.FS`) dengan nama ber-hash.
- Halaman **`/dev/komponen`** (hanya mode dev) menampilkan semua komponen dalam light dan dark untuk keperluan screenshot E2E.

**Format angka dan tanggal (satu formatter bersama)**
- `internal/web/format.go` berisi `FormatRingkas`:

  | Rentang | Contoh |
  |---|---|
  | < 1.000 | `999` |
  | < 1 juta | `3,4rb` |
  | < 1 miliar | `1,2jt` |
  | ≥ 1 miliar | `1,2M` |

  Satu desimal dengan koma, dan `,0` dibuang.
- `FormatPenuh` menghasilkan `1.834`.
- Port 1:1 ke `web/static/js/format.js`, keduanya diuji dengan `testdata/format_cases.json` yang sama.
- Tanggal badge: "1 Okt 26". Waktu relatif: "2 jam", "kemarin". Zona waktu WIB.

**Tema**
- Script inline di `<head>` (sebelum CSS) membaca `localStorage.tema` atau `prefers-color-scheme`, lalu mengatur `class="dark"` supaya tidak ada flash.
- `charts.js`: `buildTheme()` membaca token lewat `getComputedStyle`, lalu `echarts.registerTheme('opini-light'|'opini-dark')`. Init dilakukan setelah `document.fonts.ready`.
- Toggle tema memicu event `tema:ganti`, lalu `chart.setTheme()`. MapLibre memakai `setPaintProperty`. Sigma di-refresh.

### 5.2 Kerangka layout

**Sidebar kiri mengambang** (240 px, margin 12 px, radius 22 px, `rgba(246,246,248,.78)` + blur):
- Atas: logo + "Opini", subjudul "Riset Opini Publik".
- Menu dengan ikon Lucide: **Beranda, Pencarian, Survei, Explorer, Isu, Peta, Jaringan, Validasi, Brief, Ekspor, Operasional, Pengaturan**.
- Item aktif: latar `--sidebar-accent`, ikon dan teks merah, radius 12 px.
- Bawah: tombol "Ciutkan" (72 px, ikon saja) dan versi aplikasi.

**Header:**
- Kiri: "Selamat datang," (kecil, muted), di bawahnya **nama pengguna/halaman** (24 px/800) + subjudul.
- Kanan: tombol bulat kaca untuk notifikasi (badge merah), chip status sistem (DB/GPU/worker), refresh, dan toggle tema.

**Grid:**
- Konten utama sekitar 2/3, **rail kanan** sekitar 1/3.
- Di bawah **1440 px**, rail turun ke bawah. Di bawah 768 px, sidebar menjadi dock bawah.
- Grid KPI 2×2 bila lebar konten < 1100 px. Grid chart 2 kolom bila ≥ 1100 px.
- Strip progres dan baris KPI dibuat ringkas (≤ 120 px) supaya galeri masih terlihat di layar setinggi 600–730 px.
- E2E diuji di viewport **1536×730**, **1280×600**, dan **1920×960**.

**Toast/notifikasi rail:** kartu dengan garis merah di kiri, ikon, judul tebal, isi 2 baris, meta kecil ("Worker X · 17.10"), dan tombol ×.

### 5.3 Komponen (templ, dipakai ulang)

1. **`KpiCard`**: ikon dalam kotak bulat berwarna lembut, label UPPERCASE, angka besar, delta ▲/▼, dan sparkline mini opsional.
2. **`SectionCard`**: judul + subjudul + pill kanan "Lihat semua (N)" dengan latar `--accent` dan teks `--accent-foreground`.
3. **`MediaCard`** (inti UX):
   - **Thumbnail** 16:9 untuk berita/YouTube, 9:16 untuk TikTok/Reels/IG, ditampilkan dengan cover dan ukuran `width`/`height` eksplisit.
   - **Badge platform bulat** di kiri atas.
   - Kanan bawah thumbnail: badge tanggal dan badge views, dengan latar `#0f172acc` dan teks putih.
   - Di bawah thumbnail: avatar kecil, nama sumber atau penulis pseudonim, waktu relatif, judul/cuplikan 2 baris (**keyword yang cocok di-`<mark>` di sisi server, sudah di-escape**), lalu metrik ♡ dan 💬.
   - Chip sentimen dan chip isu.
   - **Tombol utama merah lebar penuh:**
     - Video (YouTube, TikTok, Reels): **"▶ Tonton"**. YouTube membuka lightbox, kanal lain membuka tab baru.
     - Berita, post, ulasan: **"↗ Buka Sumber"**.

     Keduanya berupa `<a target="_blank" rel="noopener noreferrer">` dengan teks tambahan "(tab baru)" untuk pembaca layar.
   - **Tombol sekunder putih:** "Simpan ke Koleksi" dan "Catatan".
   - Berita menampilkan gambar artikel, favicon dan nama outlet, serta judul.
   - Tanpa gambar: placeholder gradien kanal dengan ikon.
   - Kartu yang sumbernya sudah dihapus diberi label "Sumber tidak tersedia" dan tombol "Arsip lokal".
   - `content-visibility:auto; contain-intrinsic-size:auto 320px`.
4. **`Carousel`**: horizontal, scroll-snap, panah kiri/kanan. Atribut `role="region" aria-roledescription="carousel" aria-label="Hasil {kanal}"`. Track bisa difokus dan digeser dengan tombol panah.
5. **`AvatarGrid`**: lingkaran sumber/akun (inisial berwarna atau logo outlet lewat proksi) dengan badge jumlah dan label. Paginasi pill bernomor.
6. **`ChartCard`**:
   - ECharts dengan tema token dan tooltip kaca.
   - Tombol **"Lihat tabel"** (data chart ditampilkan sebagai `<table>`).
   - **Semua label dari data di-escape dengan `echarts.format.encodeHTML` di setiap formatter. Data dari SSE/JSON tidak pernah dimasukkan lewat `innerHTML`.**
   - Chart yang tidak terlihat (IntersectionObserver) tidak di-update.
7. **`FilterBar`**: chip untuk kanal, tanggal, sentimen, isu, bahasa, "sembunyikan buzzer", dan "sembunyikan kecocokan lemah". State disimpan di URL.
8. **State:** skeleton shimmer berbentuk kartu/chart, state kosong berilustrasi, dan error per kanal sebagai chip di kartu kanal. **Satu kanal gagal tidak boleh menggagalkan halaman.**

### 5.4 ⭐ Halaman PENCARIAN (pengalaman inti)

URL `/pencarian` untuk form, dan `/pencarian/{session_id}` untuk hasil. Membuka ulang URL hasil memulihkan seluruh state dari DB.

**A. Hero pencarian (panel kaca)**
- Input besar dengan placeholder "Cari isu, kebijakan, tokoh… contoh: kenaikan PPN 12%".
- Chip **saran varian** (sinonim/slang/hashtag) yang bisa dicentang. Sumbernya LLM lokal, dengan cadangan kamus.
- Chip kanal, rentang tanggal (24 jam / 7 hari / 30 hari / kustom), dan slider target per kanal (default realistis sesuai KONSEP §7).
- Mode **Cepat** (sekitar 50–200 per kanal) atau **Riset** (fan-out ribuan, berjalan di latar belakang, lalu menjadi Survei).
- Tombol merah **"Mulai Cari"**.

**B. Tampilan saat berjalan**
1. **Strip progres per kanal:** ikon, hitungan live, status (⏳/✓/⚠/⏸ rate-limit), dan progress bar.
2. **4 KPI live:** total hasil, sumber unik, sentimen bersih (dengan donut mini), dan engagement total. Angka count-up dimatikan bila `prefers-reduced-motion`.
3. **Grid analitik live** (diperbarui sekitar setiap 2 detik dengan `setOption(partial,{lazyUpdate:true})`, tanpa melompat):

   | Chart | Isi |
   |---|---|
   | Volume per waktu | Area bertumpuk per kanal |
   | Sentimen | Donut + bar per kanal |
   | Hasil per kanal | Bar |
   | Kata/frasa teratas | Bar n-gram + word cloud, pakai `text_norm`, stopword Indonesia dibuang |
   | Hashtag teratas | — |
   | Domain dan tautan teratas | Gabungan domain berita dan tautan yang dibagikan di media sosial |
   | Jam aktif | Heatmap hari × jam |
   | Peta provinsi | ECharts `registerMap` dengan GeoJSON lokal, beserta persentase yang terpetakan |
   | Entitas teratas | Aktif setelah M3 |
   | Klaster isu awal | Aktif setelah M4, berlabel "pratinjau" |

   Chart yang belum aktif tetap dirender dengan state kosong "Tersedia setelah pengayaan".
4. **Tampilan hasil (tab):**
   - **Galeri** (default): SectionCard + Carousel per kanal. Berita dengan gambar artikel, YouTube dengan thumbnail + durasi + views, TikTok/Reels dengan cover 9:16, X/Threads dengan kartu teks + gambar, lalu Facebook, Telegram, Kaskus, dan Play Store (ikon aplikasi + bintang). **Maksimal 24 kartu per carousel di DOM**: pill "+N baru" dan "Lihat semua (N)" mengarah ke Explorer terfilter.
   - **Tautan & Media**:
     1. **Tautan paling banyak dibagikan** (kartu preview + jumlah post yang membagikan + kanal asal + "Buka Sumber").
     2. **Video YouTube paling banyak dirujuk.**
     3. **Galeri gambar** (masonry; klik membuka post asal).
   - **Daftar padat**: paginasi keyset 100 baris + "Muat lagi" (`hx-trigger="revealed"`), maksimal 500 baris di DOM, tanpa library virtualisasi.
   - **Timeline.**
5. **Rail kanan:**
   - Feed "Baru masuk" (5 terbaru).
   - Notifikasi kanal.
   - Tombol **"Simpan sebagai Survei"**, **"Ekspor cepat CSV"**, dan **"Buat ringkasan AI"** (sitasi `[p:ID]` yang bisa diklik; aktif mulai M5).
   - Satu region `aria-live="polite"` yang mengumumkan ringkasan setiap 15 detik dan saat selesai.

**C. Mekanisme teknis (wajib persis)**

**SSE**
- `POST /api/search` membuat `search_session` dan mem-fan-out job River dengan **priority 1**.
- `GET /api/search/{id}/stream` (dikecualikan dari middleware gzip/timeout) mengatur `http.ResponseController.SetWriteDeadline(time.Time{})` dan `Flush()` setiap event, dengan header `text/event-stream`, `Cache-Control: no-cache`, `X-Accel-Buffering: no`, dan heartbeat setiap 15 detik.
- **Nama event per kanal:** `items-news`, `items-youtube`, `items-x`, `items-tiktok`, `items-instagram`, `items-facebook`, `items-telegram`, `items-kaskus`, `items-playstore`, `items-threads`. Setiap event berisi HTML kartu. Track carousel `<div id="track-news" sse-swap="items-news" hx-swap="beforeend">`. Kartu memakai `id="card-{post_pk}"`.
- **Saat koneksi dan setiap reconnect**, server mengirim `snapshot-<kanal>` (N kartu teratas, `innerHTML`) dan `stats` lengkap dulu, baru kemudian inkremen. Server melacak `post_pk` yang sudah terkirim **per koneksi**. Jangan bergantung pada `Last-Event-ID`.
- **JSON ke ECharts:** `<div id="stats-sink" sse-swap="stats" hx-swap="none" hidden>`. `live.js` menangkap `htmx:sseBeforeMessage`. Bila tipenya `stats`, `preventDefault()`, `JSON.parse`, lalu `Charts.update()`. Event `progress`, `channel_error`, `card-update`, dan `done` ditangani dengan cara sama, atau lewat HTML `hx-swap-oob`. Hanya **satu** EventSource per tab. Bila ini bermasalah, ganti dengan `EventSource` native + `htmx.swap()` dan tulis ADR.
- `live.js` memangkas anak track di atas 24 kartu.

**Sumber berita berbasis keyword** (mode Cepat, target kartu pertama < 5 detik), urutan prioritas:
1. **GDELT DOC 2.0 API** (gratis, tanpa kunci): `query=<kw> sourcecountry:IDN`, `mode=artlist`, `format=json`, `sort=datedesc`. Field `url`, `title`, `domain`, `seendate`, dan `socialimage` langsung menjadi kartu bergambar. Pakai rate limiter global sekitar 1 request per 5 detik dan cache respons.
2. **Google News RSS search** (`hl=id&gl=ID&ceid=ID:id`). URL redirect di-resolve di job `linkresolve`. Selama belum ter-resolve, `url_resolved=false`.
3. **Halaman pencarian portal** (detik, kompas, cnnindonesia, tempo, liputan6, tribun) lewat Colly, satu parser per portal dengan fixture HTML. Cadangannya news-watch (JSONL).
4. RSS portal **hanya** untuk pemantauan Survei (filter keyword dilakukan lokal).

Verifikasi format dan batas setiap sumber per Desember 2026, lalu catat di VERSIONS.md.

Alurnya **dua tahap**: kartu dikirim dulu dari metadata, lalu job `enrich:article` (go-trafilatura: teks penuh, `og:image`, URL kanonik; konkurensi 8, timeout 5 detik) memperbarui kartu lewat `card-update`. Kolom `collector` mencatat sumbernya (`gdelt|gnews|portal:<nama>|newswatch`).

**YouTube** di mode Cepat: `yt-dlp ytsearch20:<q> --flat-playlist -J`. Metadata penuh, komentar, dan subtitle `id` diambil di job lanjutan. `ytsearch` tidak punya filter tanggal, jadi penyaringan dilakukan setelahnya dan dicatat sebagai `date_filter_supported=false`.

**Tautan:**
- Semua URL di dalam post (setelah t.co/bit.ly di-expand oleh `linkresolve`, maksimal 3 redirect, memakai klien aman yang sama dengan proksi) disimpan di `post_links(post_pk, url, canonical_url, domain, kind: news|youtube|tiktok|other)`. YouTube dinormalisasi ke `video_id`.
- Kartu yang tidak memuat keyword di teks, judul, atau transkrip diberi chip "kecocokan lemah".

**Sentimen live:**
- Job GPU untuk sesi pencarian memakai **priority 1**. Batch survei memakai priority 3–4 dengan ukuran ≤ 2.000 post per job.
- Job LLM dan whisper di-snooze 60 detik selama ada sesi pencarian aktif.
- Bila opini-gpu mati, kartu menampilkan chip "sentimen menyusul".
- **Target:** saat batch 100 ribu post berjalan, sentimen kartu pencarian baru muncul dalam ≤ 15 detik.

**Pipeline gambar (wajib, dan setiap poin punya unit test):**
- **Prefetch saat ingest** lewat job `thumbs` (konkurensi 8, maksimal 2 per host, `singleflight` per URL). Prioritas tertinggi untuk sesi pencarian aktif dan kanal IG/FB/TikTok, karena URL CDN mereka kedaluwarsa.
- `GET /img/{sha256(url)}` **wajib login** dan **hanya menerima kunci** (tidak ada `?url=`). Pemetaan kunci → URL disimpan di tabel `img_cache(hash, url, status, bytes, fetched_at, last_access)`.
- Endpoint ini **tidak pernah menunggu jaringan lebih dari 300 ms**. Bila file belum ada di cache, endpoint mengembalikan placeholder SVG kanal (`no-store`), lalu `card-update` mengganti `src` (`?v=1`) setelah unduhan selesai.
- **Anti-SSRF:**
  - Hanya http/https dengan port 80/443.
  - `net.Dialer.Control` menolak IP loopback, privat (10/8, 172.16/12, 192.168/16), link-local, CGNAT 100.64/10, ULA fc00::/7, multicast, 0.0.0.0/8, dan IPv4-mapped. Pengecekan di tingkat dial ini juga menahan DNS rebinding.
  - Proxy dari env tidak dipakai.
  - Redirect maksimal 3, dan setiap hop divalidasi ulang.
  - Timeout total 10 detik, `ResponseHeaderTimeout` 5 detik.
- **Batas isi:**
  - `io.LimitReader` 2 MB.
  - Tipe ditentukan dengan `http.DetectContentType`. Hanya JPEG, PNG, GIF, dan WebP yang diterima.
  - `image.DecodeConfig` dipanggil **sebelum** decode, dan tolak bila > 6000 px per sisi atau > 24 MP.
- **Output:**
  - Selalu **JPEG q=78**, lebar 480 px, di-resize dengan `x/image/draw` CatmullRom. **Tidak ada encoder WebP dan tidak ada cgo.**
  - Header: `nosniff`, `CSP default-src 'none'`, `Cache-Control: private, max-age=31536000, immutable`.
  - SVG eksternal tidak pernah dilayani.
- Request keluar tanpa `Referer` dan dengan UA generik.
- Kegagalan disimpan sebagai negative cache selama 24 jam.
- Cache LRU di `E:\opini-data\thumbs\` dengan kuota default 5 GB.
- Favicon outlet juga lewat proksi ini.
- **Test:** permintaan ke 127.0.0.1, 10.x, redirect ke 169.254.169.254, file 3 MB, dan PNG 20000×20000 semuanya harus ditolak.

**Header keamanan:**
- `Referrer-Policy: strict-origin-when-cross-origin` (**bukan** `no-referrer`, karena embed YouTube error 153 kalau tidak ada referrer).
- CSP: `default-src 'self'; img-src 'self' data:; frame-src https://www.youtube-nocookie.com; connect-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self'; object-src 'none'; base-uri 'self'`. Karena itu **semua** gambar wajib lewat proksi, dan ini sekaligus menguji bahwa tidak ada hotlink.
- `htmx.config.allowEval=false`. Tidak memakai `hx-on`.
- **Lightbox YouTube** memakai pola facade: thumbnail lokal + tombol play. Iframe `youtube-nocookie.com/embed/{id}?autoplay=1&rel=0` dengan `referrerpolicy="strict-origin-when-cross-origin"` baru dibuat setelah diklik. Tampilkan teks "Memutar video akan menghubungi YouTube".
- E2E menyuntikkan post berisi `<img src=x onerror=alert(1)>` dan memastikan tidak ada dialog yang muncul.

### 5.5 Halaman lain (pola visual sama)

| Halaman | Isi |
|---|---|
| **Beranda** | KPI global, carousel "Survei terbaru", isu yang sedang naik, rail notifikasi, kesehatan sistem |
| **Survei** | Heatmap cakupan kanal × hari (abu-abu berarti bolong), target vs. terkumpul, estimasi jam-GPU, log `collection_runs`, jeda/lanjut per kanal |
| **Explorer** | FTS di `text_norm`, filter faceted, saved search, galeri + tabel. Drawer detail post berisi: teks, versi, metrik dari waktu ke waktu, label + skor + versi model, entitas, isu, thread, tautan, memo, coding manual, sumber dan arsip |
| **Isu** | Tren yang dimasking cakupan, sentimen terkoreksi + CI, stance, subisu, peta klaim + kutipan, perbandingan kanal/periode, penanda event, riwayat kurasi |
| **Peta** | MapLibre **tanpa tile eksternal** (style lokal: background + GeoJSON provinsi/kab-kota), metrik bisa dipilih, klik wilayah membuka daftar post |
| **Jaringan** | Sigma.js (komunitas, PageRank, buzzer ungu), ekspor GEXF |
| **Validasi** | Sampel, anotasi, α, F1 per kanal/bahasa, confusion matrix, gerbang (hijau ≥0,80 / kuning tentatif / merah blokir), tautan Label Studio |
| **Brief** | Draf → tinjau → final per snapshot. Chip sitasi bertipe `[p:]` `[s:]` `[d:]` `[r]`. Kalimat yang gagal entailment disorot. Ekspor PDF/DOCX via Quarto |
| **Ekspor** | Paket per snapshot: CSV, Parquet, .sav, .dta, XLSX-NVivo, GEXF, beserta kamus data, kodebuku, dan metodologi |
| **Operasional** | Status collector, pool akun (cookie **tidak pernah** ditampilkan; form tambah akun langsung mengenkripsi), riverui, VRAM, RAM/vmmem, disk C:/E:, mode daya, pause/resume |
| **Pengaturan** | Kanal, target default, model, retensi, pengguna dan peran, kunci scope (rotasi/pemusnahan dengan konfirmasi ganda), efek kaca |

### 5.6 Kualitas UI
- **Bahasa UI Indonesia.**
- **Kontras:**
  - Rasio ≥ 4.5:1. Teks kecil hanya diletakkan di atas `--glass-bg-strong`.
  - Teks merah di atas `--accent` memakai `--accent-foreground`.
  - Fokus keyboard terlihat (ring merah). Alt text untuk setiap gambar.
- **axe-core** dijalankan lewat E2E di halaman Pencarian (light dan dark) dengan **nol** pelanggaran serius.
- **ECharts 6.x di-pin.** Uji echarts-wordcloud dengan v6 di M1. Kalau tidak kompatibel, ganti dengan bar n-gram + treemap dan tulis ADR. Jangan turun ke v5.
- **GeoJSON:** batas ADM1/ADM2 Indonesia dari sumber berlisensi terbuka (misalnya geoBoundaries IDN, CC BY 4.0, atau `cahyadsn/wilayah_boundaries`; verifikasi lisensinya).
  - Sederhanakan sekali (≤ 500 KB untuk provinsi, ≤ 2 MB untuk kab/kota), lalu commit ke `web/static/geo/`.
  - Buat tabel padanan ke kode `cahyadsn/wilayah` yang diuji (ke-38 provinsi harus cocok).
  - Tidak ada permintaan ke server tile luar.

---

## §6. Milestone, kriteria terima, dan verifikasi

Urutan di akhir setiap milestone:
1. Verifikasi.
2. Review adversarial (§3.5).
3. Perbaikan.
4. Perbarui PROGRESS.
5. Commit + tag.
6. **Laporan ringkas ke pengguna**: apa yang bisa dicoba, perintahnya, dan screenshot.

### M0a: Lingkungan + scaffold

1. Langkah 0 (§3.1).
2. Skrip `deploy/setup-e-drive.ps1` membuat folder data di E: dan mengatur **env var user**:

   | Variabel | Nilai |
   |---|---|
   | `GOPATH` | `E:\go` |
   | `GOMODCACHE` | `E:\go\pkg\mod` |
   | `GOCACHE` | `E:\go\cache` |
   | `GOTMPDIR` | `E:\go\tmp` |
   | `UV_CACHE_DIR` | `E:\uv\cache` |
   | `UV_PYTHON_INSTALL_DIR` | `E:\uv\python` |
   | `UV_TOOL_DIR` | `E:\uv\tools` |
   | `UV_TOOL_BIN_DIR` | `E:\uv\bin` (ditambahkan ke PATH user) |
   | `OLLAMA_MODELS` | `E:\opini-data\models\ollama` |
   | `HF_HOME` | `E:\hf` |
   | `TORCH_HOME` | `E:\hf\torch` |
   | `XDG_CACHE_HOME` | `E:\cache` |
   | `PLAYWRIGHT_BROWSERS_PATH` | `E:\ms-playwright` |
   | `npm_config_cache` | `E:\npm-cache` |
   | `OPINI_DATA` | `E:\opini-data` |

   `TEMP`/`TMP` **tidak** diubah di level user. opini.exe yang mengatur `TEMP=E:\opini-data\tmp` untuk setiap proses anak.
3. `docs/SETUP-MANUAL.md`, semua langkahnya **[MANUAL]**, masing-masing dengan cara verifikasi:

   | Langkah | Instruksi | Verifikasi |
   |---|---|---|
   | (a) Lokasi disk Docker | Docker Desktop → Settings → Resources → Advanced → Disk image location = `E:\docker` | `Get-ChildItem E:\docker -Recurse -Filter *.vhdx` |
   | (b) Batas memori WSL2 | Kamu menulis `%USERPROFILE%\.wslconfig` (backup dulu bila sudah ada): `memory=12GB`, `swap=8GB`, `processors=8`, `autoMemoryReclaim=gradual`, `sparseVhd=true`. Lalu `wsl --shutdown` **setelah pengguna setuju** | `docker info` menunjukkan memori sekitar 12 GB |
   | (c) NVIDIA | Control Panel → *CUDA – Sysmem Fallback Policy = Prefer No Sysmem Fallback* | Konfirmasi pengguna |
   | (d) Daya | Mode Performance, lid "do nothing" saat dicolok | `powercfg /getactivescheme` dan `powercfg /q SCHEME_CURRENT SUB_BUTTONS LIDACTION` |
   | (e) Instalasi | Go (MSI), Node LTS (MSI), Ollama dengan **`OllamaSetup.exe /DIR="E:\Ollama"`**. yt-dlp lewat `uv tool install yt-dlp`. ffmpeg build statis diekstrak ke `E:\tools\ffmpeg` + PATH. **Tutup VS Code sepenuhnya, lalu buka lagi** supaya env var terbaca | `go env GOPATH GOMODCACHE GOCACHE` dan `$env:OLLAMA_MODELS`. Kalau masih mengarah ke C:, berhenti dan laporkan |

   Karena laptop ini **Windows 11 Home**, `Optimize-VHD` tidak tersedia. Kompak VHDX memakai `diskpart` (`select vdisk file=…`, `compact vdisk`) setelah `wsl --shutdown`, dan hanya dengan persetujuan pengguna.
4. **Scaffold:**
   - Struktur folder sesuai KONSEP §4.
   - `go.mod` dan `tasks.ps1` dengan perintah `setup`, `dev`, `up`, `build`, `test`, `lint`, `gen`, `e2e`.
   - `docker-compose.yml` dengan profil `core` (postgres, opini-gpu), `research` (4cat), dan `annotate` (label-studio).
   - **Migrasi goose v1 untuk seluruh model data** (KONSEP §6 + ADR-001 di §7).
   - **Auth minimal:**
     - `users`, hash argon2id, cookie sesi HttpOnly + SameSite=Strict, token CSRF untuk semua POST (`hx-headers`), dan middleware peran.
     - Admin pertama dibuat lewat `opini user add --role admin`, dengan password **yang diketik sendiri oleh pengguna** (input tersembunyi). Kamu tidak membuat atau mencatat password.
     - Akses tanpa login diarahkan ke `/login`.
   - Kerangka UI lengkap §5.2 + `/dev/komponen` + `docs/reference/CHECKLIST.md`.
5. `opini doctor` memeriksa:
   - semua path di E:,
   - ruang kosong C: (peringatan bila < 10 GB) dan E:,
   - Docker dan lokasi VHDX,
   - Postgres + pgvector,
   - Go, uv, Node, yt-dlp, ffmpeg, dan Ollama (beserta versinya),
   - driver NVIDIA,
   - keterjangkauan Ollama **dari dalam container** (`host.docker.internal:11434`). Bila tidak terjangkau, atur `OLLAMA_HOST=0.0.0.0:11434` dengan aturan firewall Windows dan tulis ADR.

   Output berupa tabel ✔/✘ beserta cara memperbaikinya.

**Kriteria terima M0a:**
- `opini doctor` ✔ untuk path, disk, Docker, Postgres, Go, dan uv.
- `go build` (Windows, `CGO_ENABLED=0`), `go vet`, dan `go test` lulus.
- `goose up` → `down-to 0` → `up` lulus di container uji.
- Login berfungsi.
- Screenshot kerangka UI dan `/dev/komponen` (light dan dark, 1536×730) dibandingkan dengan CHECKLIST.

### M0b: Go/no-go GPU + bench

Kerjakan **per sub-bench**. Setiap sub-bench di-commit dan dicatat di `docs/BENCH.md` beserta mode daya, status AC, suhu, dan clock GPU. Semua dijalankan di latar belakang dengan log.

1. **Image opini-gpu.**
   - `doctor` memeriksa versi driver terhadap versi CUDA image, lalu menjalankan `docker run --rm --gpus all <image> nvidia-smi`. Bila driver terlalu lama, beri instruksi [MANUAL] untuk memperbarui driver dari situs resmi NVIDIA.
   - Ekspor `w11wo/indonesian-roberta-base-sentiment-classifier` ke ONNX: `uv run --with "optimum[exporters]" optimum-cli export onnx --model <id> --task text-classification E:\opini-data\models\onnx\<nama>`. Pastikan `tokenizer.json` ikut ada. Cek dulu apakah ONNX resmi sudah tersedia.
   - **Lulus hanya bila** log ORT menunjukkan `CUDAExecutionProvider` aktif **dan** throughput ≥ 5× dari CPU (tempel kedua angka).
   - **Bila gagal:** buat worker Python `onnxruntime-gpu` dengan kontrak JSONL, ukur, lalu tulis ADR.
2. **`intfloat/multilingual-e5-small`** (384 dimensi, prefiks `query:`/`passage:`). Kandidat NER dan NLI multibahasa (keluarga mDeBERTa-v3 XNLI) diverifikasi lewat API HF dan dicatat di VERSIONS.md.
3. **SEA-LION:** `ollama run hf.co/aisingapore/Qwen-SEA-LION-v5-9B-GGUF:Q4_K_M` dengan `think:false` dan `format`=JSON schema, 5–10 post per prompt. Ukur VRAM puncak, token/detik, dan klasifikasi/jam. Bila tidak muat di 6,5–7 GB, coba Q4_K_S/IQ4_XS atau `aisingapore/Gemma-SEA-LION-v5-E2B-GGUF`, lalu tulis ADR.
4. **whisper-server** CUDA prebuilt (dari rilis resmi whisper.cpp) dengan 3 klip Indonesia. Ukur kelipatan real-time.
5. **Postgres:** muat 1 juta post sintetis, lalu ukur `pg_total_relation_size` per tabel/indeks, throughput upsert, dan FTS p95.
6. **Puncak RAM** (working set + vmmem) saat scraping dan enrich berjalan bersamaan.
7. **Uji berkelanjutan 30 menit.**

**Kriteria terima M0b:** BENCH.md terisi angka nyata. Jalur GPU sudah diputuskan (ADR). **M1 boleh dimulai setelah M0a + M0b(1).** Sisa bench boleh berjalan paralel dengan M1.

### M1: Inti + Pencarian live (berita, YouTube, Telegram)

- **Ingest:**
  - Validasi skema, upsert idempoten.
  - `post_versions`/`post_metrics`.
  - MinHash (kode sendiri + test).
  - `survey_authors` HMAC per scope.
  - `text_norm`: kamus slang Indonesia + kamus tim yang bisa diedit.
  - Geoparse dengan gazetteer `cahyadsn/wilayah` beserta aliasnya.
  - Ekstraksi `post_links`.
- **Collector:**
  - Berita: jalur cepat GDELT + Google News + portal, dengan `enrich:article` dan `linkresolve`.
  - YouTube: yt-dlp.
  - Telegram: gotd untuk daftar kanal publik yang dikurasi. Sesi Telegram dibuat oleh pengguna lewat `opini account add --platform telegram` (OTP diketik pengguna sendiri).
- **Pipeline gambar + proksi §5.4C** lengkap dengan test.
- **Halaman Pencarian §5.4** untuk kanal-kanal di atas: SSE, galeri, Tautan & Media, daftar padat, KPI, dan chart (entitas/klaster dalam state kosong). **Explorer** dasar.

**Kriteria terima M1:**
- Pencarian mode Cepat "banjir Jakarta" menampilkan **kartu berita bergambar dan YouTube bertumbnail**. *Time-to-first-card* diukur di E2E (dari submit sampai kartu pertama di DOM), dengan target < 5 detik. Angkanya ditempel.
- Chart terisi live.
- Setiap "Buka Sumber"/"Tonton" mengarah ke URL asli yang benar (E2E memeriksa `href`).
- Mode Riset 7 hari menghasilkan ≥ 1.000 item berita + YouTube tanpa duplikat (bukti: query SQL).
- 0 pelanggaran CSP.
- Uji XSS lulus.
- Ukuran performa §3.9 terpenuhi.
- Screenshot light dan dark tersedia.
- Coder tidak bisa melihat `source_url` atau `authors_private` (test integrasi).

### M2: Kanal Python + pool akun + Operasional

- **`internal/collect/external`:**
  - Env `PYTHONUTF8=1`, `PYTHONIOENCODING=utf-8`, `PYTHONUNBUFFERED=1`, `TEMP=E:\opini-data\tmp`.
  - Pembacaan stdout lewat `bufio.Reader` dengan buffer besar, `\r` dipangkas.
  - Stderr dikuras ke log run.
  - **Windows Job Object `KILL_ON_JOB_CLOSE`** dipasang tepat setelah `Start`.
  - Cancel lewat stdin, lalu `WaitDelay`, lalu kill.
  - Exit code 0/10/11/12/13, dan exit code lain dianggap bisa diulang.
- **Pool akun:**
  - AES-GCM dengan kunci di `secrets\`.
  - Lease `SELECT … FOR UPDATE SKIP LOCKED` + cooldown.
  - Form Operasional dan `opini account add`. Cookie **tidak pernah** ditampilkan ulang.
- **Worker** (dibangun paralel lewat Workflow, aturannya di §3.5):
  - **twscrape**
  - **TikTok-Api** (+ yt-dlp untuk cover/audio)
  - **instagrapi**
  - **facebook-gql-scraper**
  - **google-play-scraper** (Node)

  Setiap worker mengisi `match_type`, `truncated`, `created_at_precision`, URL media, dan atribut akun.
- **Importer** NDJSON 4CAT/Zeeschuimer.

**Kriteria terima M2 tanpa akun:**
- Setiap worker lulus test kontrak dengan fixture rekaman `testdata/<kanal>/*.jsonl`.
- Runner lulus test worker palsu untuk:
  - exit code 0/10/11/12/13,
  - cancel,
  - kill Job Object (proses cucu ikut mati, diverifikasi dengan `Get-Process`),
  - UTF-8 berisi emoji dan aksara Jawa.
- Pencarian tetap berhasil walau satu kanal exit 12.

**Kriteria terima M2 dengan akun [MENUNGGU PENGGUNA]:** E2E nyata per kanal. Kanal yang belum ada akunnya dicatat di PROGRESS dan **tidak memblokir M3**.

### M3: Pengayaan GPU + dashboard

- **[MANUAL, opsional] Fine-tune.**
  - Kamu menyiapkan `ml/finetune_multihead.ipynb`: IndoBERTweet `indolem/indobertweet-base-uncased` dengan head sentimen + emosi, memakai dataset berlisensi jelas seperti SmSA dan EmoT dari IndoNLU (verifikasi lisensinya).
  - Siapkan juga `ml/README.md` berisi langkah klik demi klik untuk menjalankannya di Kaggle dan menaruh hasil ONNX di `E:\opini-data\models\onnx\`.
  - Kamu **tidak** login ke Kaggle.
  - Selama hasil fine-tune belum ada, pakai baseline w11wo. Emosi berstatus "belum tersedia" dan ini **tidak memblokir M4**.
- **Pengayaan lainnya:**
  - NER.
  - e5 `halfvec(384)` **tanpa HNSW global**.
  - Deteksi bahasa: lingua-go sebagai prefilter, lalu GlotLID batch, dengan routing sesuai KONSEP §7.
  - Transkrip: subtitle dulu, baru whisper-server.
- Aturan pemilik tunggal GPU (§2.3) dan prioritas sesi pencarian.
- Chart entitas dan peta aktif.

**Kriteria terima M3:** throughput ≥ 80% dari BENCH. Satu survei dengan ≥ 10 ribu post teranalisis penuh. Sentimen pencarian muncul dalam ≤ 15 detik saat batch berjalan.

### M4: Isu + validasi akademik

- `bertopic_fit.py` (sampel ≤ 200 ribu, seed tercatat), penugasan centroid di Go, dan kurasi isu dengan `audit_log`.
- **Sampling validasi:** acak + berstrata (kanal × bahasa × kelas), dengan `inclusion_prob`.
- **Label Studio:** profil `annotate` dengan API impor/ekspor.
- **Statistik:**
  - α Krippendorff (Go + test nilai referensi).
  - F1 per kanal/bahasa.
  - Koreksi ACC/PACC.
  - Bootstrap per penulis.
- **Gerbang:** ≥ 0,80 terbit, 0,667–0,80 tentatif, < 0,667 blokir.

**Kriteria terima M4:** UI menampilkan nilai terkoreksi + CI + status gerbang. Test α dan koreksi lulus. Klaster isu di halaman Pencarian aktif.

### M5: LLM + snapshot + brief + ekspor

- **LLM:**
  - Prompt berversi.
  - Anggaran jam-GPU per survei (estimasinya tampil saat survei dibuat).
  - 5–10 post per prompt.
  - Stance, klaim, tuntutan, dan **sarkasme**.
  - 1% sampel kalibrasi.
- **Snapshot** dengan manifest sha256.
- **Brief:**
  - Sitasi bertipe `[p:]` `[s:]` `[d:]` `[r]`.
  - Entailment NLI via ONNX.
  - Pengecekan kutipan verbatim.
  - Regenerasi kalimat yang gagal.
  - Quarto menghasilkan PDF/DOCX.
- **Paket ekspor:** CSV, Parquet, .sav/.dta (pyreadstat), XLSX-NVivo, GEXF, beserta kamus data dan metodologi.
- "Buat ringkasan AI" di halaman Pencarian.

**Kriteria terima M5:** satu brief final yang setiap klaimnya bisa diklik ke bukti. Paket .sav/.dta terbaca ulang oleh pyreadstat dengan value label yang benar.

### M6: Lanjutan

- Jaringan + deteksi koordinasi.
- Komentar portal berita (chromedp per portal; Chrome di dalam Job Object, profil di E:).
- Spider Kaskus.
- `linkcheck` + arsip lokal.
- Retensi + crypto-shredding + `opini delete`.
- Backup restic terenkripsi ke E:.
- Task Scheduler + `SetThreadExecutionState` untuk job malam.
- Mode S2: laptop tim lewat Tailscale dengan `--listen` eksplisit. Antrean `gpu` tetap hanya di laptop utama.

---

## §7. Kontrak API, data, dan ADR yang disetujui

```
POST /api/search                {query, variants[], channels[], since, until, mode:"cepat"|"riset", targets{}}
                                → {session_id}  (redirect /pencarian/{id})
GET  /api/search/{id}/stream    SSE: snapshot-<kanal> | items-<kanal> | card-update | stats | progress |
                                channel_error | done
POST /api/search/{id}/promote   → Survei
GET  /api/posts?filter…         (Explorer; keyset)
GET  /img/{sha256}              proksi thumbnail (login)
GET  /healthz, /readyz
```

Contoh `stats`:

```json
{"total":1834,"by_channel":{"news":912,"youtube":421},"sentiment":{"pos":.21,"neu":.48,"neg":.31,"pending":120},
 "timeline":[["2026-11-30T08:00",42]],"top_terms":[["ppn",311]],"top_hashtags":[],"top_entities":[],
 "top_domains":[["kompas.com",88]],"top_links":[{"url":"…","title":"…","shares":41,"img":"/img/…"}],
 "top_videos":[{"id":"…","title":"…","refs":12}],"regions":{"31":120},"geo_coverage":.37,"hours":[[1,8,14]]}
```

**ADR-001 (disetujui; penyimpangan dari KONSEP §6):**
- **`authors_private`** berisi `author_pk bigserial PK, platform, handle_enc bytea (AES-GCM), handle_lookup bytea (HMAC dengan kunci instans, untuk dedup), profile_url_enc, location_text_enc`. Tabel `posts` menyimpan `author_pk`, **bukan** `author_hash`.
- **`survey_authors`** berisi `scope_id, author_pk, author_hash = HMAC-SHA256(kunci_scope, platform:handle)`. `scope` adalah survei **atau** sesi pencarian. Semua view analisis, coder, dan ekspor memakai `author_hash` dari tabel ini dan **tidak pernah** memakai `author_pk`. Crypto-shredding berarti menghapus kunci scope beserta barisnya.
- **`search_sessions`** berisi `id, query, variants, channels, since, until, mode, targets jsonb, status, promoted_survey_id, created_by, created_at`. Di `collection_runs`, kolom `search_session_id` dan `survey_id` sama-sama nullable, dengan CHECK bahwa tepat satu yang terisi. `run_items` dipakai untuk keduanya.
- **Promote:** buat survei, salin `run_items` ke `survey_posts`, hitung ulang `survey_authors` dengan kunci survei, lalu hapus kunci sesi.
- **`collections`** + **`collection_posts`** untuk fitur "Simpan ke Koleksi". Catatan disimpan di `memos`.
- **Tabel tambahan:** `post_links`, `img_cache`, `users`.
- `opini delete --author-hash <h> --scope <id>` memetakan hash ke `author_pk`, lalu menghapus data penulis itu di semua scope.

**Selebihnya, model data mengikuti KONSEP §6 v2:** `post_pk bigserial`, `UNIQUE(platform,native_id)`, tanpa partisi, dan semua tabel cakupan, validasi, snapshot, serta kolaborasi. Sebelum mulai M1, rangkum skema dan kontrak JSONL di PROGRESS.

---

## §8. Definisi "selesai"

Pengguna bisa:

1. Menjalankan `.\tasks.ps1 up`, membuka `http://127.0.0.1:8080`, lalu login.
2. Mengetik keyword di **Pencarian** dan melihat kartu **berita bergambar**, **video YouTube bertumbnail**, post media sosial, serta **tautan dan video yang paling banyak beredar**, semuanya **mengalir live**. **Grafik dan analitik ter-generate** saat hasil dimuat. **Setiap kartu bisa diklik ke sumber aslinya.**
3. Menjadikan pencarian sebagai **Survei** berskala ribuan per kanal, lengkap dengan cakupan dan log metodologi.
4. Melihat **Isu**, **Peta**, **Jaringan**, dan sentimen terkoreksi beserta gerbang validasinya.
5. Menghasilkan **policy brief** bersitasi dan **paket ekspor** akademik.

Semuanya gratis, berjalan di laptop ini dengan data di E:, dan didokumentasikan di `docs/`: README instalasi dan pemakaian dalam Bahasa Indonesia, runbook, metodologi, DPIA, dan takedown.

---

## §9. Mulai sekarang

0. Kerjakan langkah 0 §3.1: buat repo, `docs/PROMPT.md`, `CLAUDE.md`, lalu commit.
1. Baca §1, termasuk melihat ketiga screenshot referensi. Tulis ringkasan pemahaman (≤ 25 baris) dan isi awal PROGRESS.md.
2. Kerjakan M0a langkah 2 (`setup-e-drive.ps1`) dan langkah 3 (`SETUP-MANUAL.md`).
3. **Berhenti.** Minta pengguna menjalankan langkah [MANUAL] (a)–(e), termasuk menutup dan membuka ulang VS Code **di `E:\Superapp\opini`**. Tunggu konfirmasinya.
4. Jalankan verifikasi setiap langkah manual, lalu lanjutkan M0a sampai kriteria terimanya terpenuhi. Setelah itu kerjakan M0b(1) dan M1.

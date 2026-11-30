# Tugas agen UI — kerangka, komponen, aset front-end

Rujukan: PROMPT §5.0–5.3, §5.6, `docs/reference/CHECKLIST.md`. LIHAT dulu 3 screenshot referensi (tool Read
pada jpg): `E:\Superapp\riset-opini-publik\referensi-ui\01-atas-kpi-carousel-rail.jpg`,
`02-grid-kartu-avatar-paginasi.jpg`, `03-grid-kartu-bawah.jpg`. Tiru bahasa visualnya (light glassmorphism,
sidebar mengambang, aksen merah, Plus Jakarta Sans) TANPA aset merek referensi. Merek "Opini" dengan ikon
gelembung bicara + garis grafik (SVG sendiri).

## File milikmu
`internal/web/views/**` (HAPUS `stub.go`; buat `*.templ` + hasil generate `*_templ.go` yang di-commit; JANGAN
ubah `vm.go`), `web/styles/app.css`, `web/static/js/**`, `web/static/img/**`, `internal/web/format.go`,
`internal/web/format_test.go` (package `web`), `testdata/format_cases.json`, `tests/js/format.test.mjs`,
`docs/screenshots/m0a-ui-*.png`.

## Wajib
1. `web/styles/app.css` persis pola §5.1: `@import "tailwindcss";` `@source "../../internal/web/**/*.templ";`
   `@source "../../web/static/js/**/*.js";` `@custom-variant dark (&:where(.dark, .dark *));` `:root` token light
   PERSIS, `.dark` override PERSIS, `@theme inline` dengan semua mapping (termasuk chart-1..5, sidebar-*,
   semantik pos/neu/neg/pro/kontra/buzzer, kanal-*), font-sans, radius-card 16px, radius-panel 22px.
   Kelas `.glass` (panel kaca persis §5.1), `html.glass-lite` (tanpa backdrop-filter), `@supports not
   (backdrop-filter: blur(1px))`, `prefers-reduced-motion`, latar mesh = SATU elemen `position:fixed` dengan
   4–5 radial-gradient `--mesh-1..5`, tanpa `filter:blur`, `pointer-events:none`. Gerak: hover kartu
   `translateY(-2px)`, tekan `scale(.97)` `--durasi-tekan`. Anggaran kaca: MediaCard/KPI-dalam-grid/chip/pill/
   badge/toast/baris tabel TANPA backdrop-filter (pakai `--glass-bg-strong` + border + shadow). Fokus ring merah.
   MediaCard `content-visibility:auto; contain-intrinsic-size:auto 320px`.
2. Font: file sudah ada `web/static/fonts/plus-jakarta-sans-latin-{400,500,600,700,800}-normal.woff2`. Karena
   `static.Handler()` hanya melayani nama ber-hash, deklarasikan `@font-face` di `<style>` dalam `<head>` templ
   memakai `static.URL("fonts/...")` (style-src mengizinkan 'unsafe-inline'). Fallback `-apple-system,
   "Segoe UI", Roboto, sans-serif`.
3. Build CSS: dari root worktree jalankan `E:\Superapp\opini\bin\tailwindcss.exe -i web/styles/app.css -o
   web/static/css/app.css --minify` (file hasil di-.gitignore; tetap build untuk tes lokal).
4. Templ: generate dengan `E:\go\bin\templ.exe generate`; commit `_templ.go`. Signature PERSIS seperti `stub.go`:
   `LoginPage(vm LoginVM)`, `Beranda(p PageVM)`, `PencarianForm(p PageVM, f SearchFormVM)`,
   `Placeholder(p PageVM)`, `DevKomponen(p PageVM)`, `ErrorPage(p PageVM, code int, msg string)` — semuanya
   `templ.Component`. Komponen ekspor untuk dipakai ulang gelombang 2: `Layout(p PageVM)` (children),
   `Sidebar`, `Header`, `KpiCard(KpiVM)`, `SectionCard(title, subtitle string, count int, href string)`
   (children; pill "Lihat semua (N)" `--accent`/`--accent-foreground`), `MediaCard(CardVM)`,
   `Carousel(platform, label string)` (children; track `id="track-<platform>"`, `role="region"
   aria-roledescription="carousel" aria-label="Hasil <label>"`, track fokusable + panah kiri/kanan),
   `AvatarGrid`, `Pagination`, `ChartCard(id, title, subtitle string, active bool)` (div `data-chart=id`,
   tombol "Lihat tabel", state kosong "Tersedia setelah pengayaan" bila !active), `FilterBar`, `NotifCard`
   (garis merah kiri 3–4px, ikon megafon dalam lingkaran merah muda, judul tebal, isi 2 baris, meta kecil
   "Worker X · 17.10", tombol ×), `SkeletonCard`, `SkeletonChart`, `EmptyState`, `ChannelBadge(platform)`,
   `SentimentChip`.
5. CSP `script-src 'self'` → TIDAK ada inline `<script>`, tidak ada `hx-on`, tidak ada atribut event inline.
   Script tema = file `web/static/js/theme.js` dimuat sinkron di `<head>` sebelum CSS (baca
   `localStorage.tema` atau `prefers-color-scheme`, set `class="dark"` di `<html>`, juga `glass-lite`).
   `<body hx-headers='{"X-CSRF-Token":"<PageVM.CSRF>"}'>` (bangun string JSON di Go lalu templ meng-escape
   atribut). Muat lewat `static.URL("vendor/<nama>")`: `htmx-2.0.11.min.js`, `htmx-ext-sse-2.2.4.js`,
   `alpine-csp-3.17.5.min.js` (defer), `echarts-6.1.0.min.js` hanya di halaman ber-chart. `app.js` set
   `htmx.config.allowEval=false` dan mendaftarkan semua `Alpine.data()` (CSP build: tanpa ekspresi kompleks di
   atribut). Ikon Lucide: `<svg><use href={ static.URL("vendor/lucide-sprite-1.84.0.svg") + "#<id>" }></use></svg>`
   — periksa id simbol yang ada di sprite.
6. Kerangka §5.2: sidebar 240px mengambang (margin 12px, radius 22px, `rgba(246,246,248,.78)` + blur), logo +
   "Opini" + "Riset Opini Publik"; 12 menu ikon Lucide: Beranda `/`, Pencarian `/pencarian`, Survei `/survei`,
   Explorer `/explorer`, Isu `/isu`, Peta `/peta`, Jaringan `/jaringan`, Validasi `/validasi`, Brief `/brief`,
   Ekspor `/ekspor`, Operasional `/operasional`, Pengaturan `/pengaturan`; aktif = `PageVM.Active`
   (latar `--sidebar-accent`, ikon+teks merah, radius 12px); tombol "Ciutkan" (72px ikon saja; state
   localStorage via app.js) + versi. Header: "Selamat datang," kecil muted, di bawahnya judul 24px/800 + subjudul;
   kanan: tombol bulat kaca notifikasi + badge merah (`PageVM.Notif`), chip status DB/GPU/worker, refresh, toggle
   tema (event `tema:ganti`), toggle "Efek kaca: penuh/hemat"; logout = form POST `/logout` dengan input hidden
   `csrf`. Grid: konten ~2/3 + rail ~1/3; <1440px rail turun; <768px sidebar jadi dock bawah; KPI 2×2 bila
   konten <1100px.
7. `LoginPage`: kartu kaca di tengah; field `username`, `password`; hidden `csrf` = vm.CSRF dan `next`; pesan
   error; POST `/login`.
8. `Beranda`: 4 KpiCard (Total post, Sumber unik, Pencarian aktif, Survei) nilai "0", carousel "Survei terbaru"
   (EmptyState), rail notifikasi contoh, panel kesehatan sistem. `PencarianForm`: hero kaca §5.4A — input besar
   placeholder PERSIS "Cari isu, kebijakan, tokoh… contoh: kenaikan PPN 12%", chip saran varian (kosong),
   chip kanal dari `f.Channels` (yang `!Enabled` disabled + title "Tersedia di M2"), rentang 24 jam / 7 hari /
   30 hari / kustom, slider target per kanal (default dari `Default`), mode Cepat/Riset, tombol merah
   "Mulai Cari". Form `method="post" action="/api/search"` dengan field: `query`, `variants` (multi),
   `channels` (multi), `range` (24h|7d|30d|custom), `since`, `until`, `mode` (cepat|riset), `target_<kanal>`,
   `csrf`. Di bawahnya daftar `f.Recent`. `Placeholder`: state kosong berilustrasi "Halaman ini dibangun di
   milestone berikutnya".
9. `DevKomponen` menampilkan semua komponen dengan data contoh: MediaCard berita 16:9, YouTube (durasi+views),
   TikTok 9:16, X teks, Play Store bintang, kartu "Sumber tidak tersedia" (+ "Arsip lokal"), kartu
   "kecocokan lemah", chip sentimen termasuk "sentimen menyusul"; KPI; SectionCard+Carousel; AvatarGrid
   (lingkaran inisial berwarna, badge hitam jumlah kanan bawah, label) + Pagination pill (aktif merah);
   ChartCard aktif & kosong; NotifCard; FilterBar; skeleton; empty state. Gambar contoh = placeholder SVG lokal
   di `web/static/img/` (CSP img-src 'self').
10. MediaCard sesuai §5.3 butir 3 PERSIS: thumbnail 16:9 (9:16 bila Vertical) cover + width/height eksplisit +
    alt + `loading="lazy"`; tanpa ImageURL → placeholder gradien kanal + ikon; badge platform bulat ~28px kiri
    atas; badge tanggal & views kanan bawah `#0f172acc` teks putih; durasi untuk video; avatar kecil + nama +
    waktu relatif; judul 2 baris dari `Title []Seg` (Mark → `<mark>`); ♡ dan 💬; chip sentimen & isu;
    tombol merah lebar penuh "▶ Tonton" (video) / "↗ Buka Sumber" sebagai `<a href=URL target="_blank"
    rel="noopener noreferrer">` + `<span class="sr-only">(tab baru)</span>`; untuk YouTube (`YouTubeID`)
    tombol Tonton membuka lightbox facade: `data-yt-id`, `app.js` membuat iframe
    `https://www.youtube-nocookie.com/embed/{id}?autoplay=1&rel=0` dengan
    `referrerpolicy="strict-origin-when-cross-origin"` HANYA setelah klik, teks "Memutar video akan menghubungi
    YouTube"; tetap sediakan link ke URL asli. Tombol sekunder putih "Simpan ke Koleksi" & "Catatan".
    `id="card-{PostPK}"`. Unavailable → label "Sumber tidak tersedia" + tombol "Arsip lokal".
11. `internal/web/format.go`: `FormatRingkas(n int64) string` (999 → "999", 3400 → "3,4rb", 1_200_000 → "1,2jt",
    1_200_000_000 → "1,2M"; satu desimal koma; ",0" dibuang; potong (truncate) ke 1 desimal, dan bila hasil
    mencapai 1000 di satuan itu naik satuan — dokumentasikan); `FormatPenuh(n)` → "1.834"; `FormatTanggalBadge(t)`
    → "1 Okt 26" (WIB = `time.FixedZone("WIB", 7*3600)`); `FormatRelatif(t, now)` → "baru saja", "5 mnt",
    "2 jam", "kemarin", "3 hari", lalu tanggal badge; `FormatDurasi(detik)` → "12:03"/"1:02:03". Port 1:1 ke
    `web/static/js/format.js` (`window.OpiniFormat` + export untuk test). Keduanya diuji dengan
    `testdata/format_cases.json` yang SAMA (Go test + `node --test tests/js/format.test.mjs`).
12. `web/static/js/charts.js`: `buildTheme()` baca token via `getComputedStyle`, `echarts.registerTheme(
    'opini-light'|'opini-dark')`, init setelah `document.fonts.ready`; `window.Charts.update(stats)` →
    `setOption(partial, {lazyUpdate:true})`; IntersectionObserver (chart tak terlihat tidak di-update, update
    tertunda diterapkan saat terlihat); tooltip kaca; SEMUA formatter memakai `echarts.format.encodeHTML`;
    "Lihat tabel" merender `<table>` via DOM API (`textContent`, BUKAN innerHTML); listener `tema:ganti` →
    re-register tema + `chart.setTheme()`. Chart: volume (area bertumpuk per kanal), sentimen (donut + bar per
    kanal), hasil per kanal (bar), kata teratas (bar), hashtag (bar), domain (bar), jam aktif (heatmap hari×jam),
    peta provinsi (state kosong dulu), entitas & klaster (state kosong). Bentuk `stats` = contoh PROMPT §7.
    `web/static/js/live.js` kerangka: satu EventSource via htmx-ext-sse; tangkap `htmx:sseBeforeMessage`; tipe
    `stats` → preventDefault + JSON.parse + Charts.update; `progress`/`channel_error`/`done` → update DOM aman
    (textContent); pangkas anak track >24 kartu.
13. Self-check visual: `internal/web/views/render_test.go` (di-skip kecuali `OPINI_UI_SHOTS=1`) merender
    DevKomponen, Beranda, PencarianForm, LoginPage ke `E:\opini-data\tmp\ui\` lalu screenshot dengan chromedp
    (Chrome di `C:\Program Files\Google\Chrome\Application\chrome.exe`; `chromedp.NewExecAllocator` dengan
    `UserDataDir` `E:\opini-data\tmp\chrome-ui`) pada viewport 1536×730, light & dark → `docs/screenshots/
    m0a-ui-<halaman>-<tema>.png`. Cara termudah: jalankan `httptest.Server` yang melayani `static.Handler()` di
    `/static/` dan halaman hasil render, lalu buka dengan chromedp (agar URL ber-hash dan CSP bekerja; set header
    CSP persis §5.4C di server uji dan pastikan 0 pelanggaran CSP & 0 error konsol — tangkap via
    `chromedp.ListenTarget` runtime.EventExceptionThrown / log). LIHAT PNG-mu (Read), bandingkan dengan
    referensi + CHECKLIST, perbaiki sampai mirip. Laporkan butir CHECKLIST ✔/✘ di field `checklist`.

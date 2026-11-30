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

# PROGRESS

## 1. Status saat ini
**M0a SELESAI (tag `m0a-done`). M0b(1) LULUS. M1 sebagian besar selesai** (berita via portal/GDELT/GNews + YouTube,
pencarian live SSE, galeri bergambar, chart live, Tautan & Media, Daftar padat, Timeline, Explorer dasar, proksi gambar
anti-SSRF, ingest+pseudonimisasi, E2E). Belum: Telegram (ADR-009), bukti Mode Riset ≥1.000 item tanpa duplikat,
sentimen GPU live (agen gpu-sentimen sedang berjalan di `E:opini-wtgpusent`). M1 belum di-tag.

## 2. Langkah berikutnya
1. Merge branch `fix/gpu` (sentimen live opini-gpu) bila lulus verifikasi; jalankan `opini e2e --live` ulang.
2. Bukti Mode Riset 7 hari ≥1.000 item tanpa duplikat (query SQL `SELECT count(*), count(DISTINCT (platform,native_id))`).
3. Telegram: `opini account add --platform telegram` (OTP oleh pengguna) + collector gotd; lalu review r2 → tag `m1-done`.

## 3. Menunggu pengguna
- [MANUAL] Buat admin: `.inopini.exe user add --username admin --role admin` (kata sandi diketik sendiri).
- [MANUAL] (c) NVIDIA Control Panel → CUDA – Sysmem Fallback Policy = Prefer No Sysmem Fallback.
- [MANUAL] (d) Power mode Best performance + lid "Do nothing" saat dicolok.
- [MANUAL] (e) Ollama `OllamaSetup.exe /DIR="E:Ollama"` (untuk M0b(3) & M5).
- [MANUAL, opsional] `powercfg /hibernate off` (admin) membebaskan 11 GB di C:; pindahkan pagefile ke E: (reboot).

## 4. Bukti verifikasi terakhir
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

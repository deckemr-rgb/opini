# PROGRESS

## 1. Status saat ini
**M0a — scaffold (gelombang 1 berjalan) + M0b(1) paralel.** Pengguna menyetujui `.wslconfig` dan meminta
percepatan (presentasi 09.00). Selesai & terverifikasi: `.wslconfig` (backup `.wslconfig.bak-20261201`, `docker info`
→ 12,5 GB / 8 CPU), Go 1.27.4 di `E:\tools\go` (zip resmi, sha256 cocok), yt-dlp 2026.11.23 di `E:\uv\bin`,
templ v0.3.1118, staticcheck 2026.2.2, tailwindcss v4.3.5, vendor JS + font (sha256 dicatat), image pgvector:pg17,
fondasi bersama (skema v1, config, logx, cli, store, testpg, static, kontrak views & collect). Gelombang 1 =
7 agen di worktree manual `E:\opini-wt\<agen>` (spesifikasi `docs/tasks/*.md`): ui, server, ops, imgproxy, ingest,
collect, gpu. Worktree otomatis Workflow gagal (huruf drive `e:` vs `E:`) → worktree manual (ADR-006).

## 2. Langkah berikutnya
1. Merge branch `wt/*` satu per satu ke main, `go build ./... && go vet ./... && go test ./...`, commit.
2. Gelombang 2 (pencarian live, `docs/tasks/w2-kontrak.md`): jobs River + SSE hub + halaman hasil + E2E.
3. Verifikasi M0a (doctor, goose up→down→up, login, screenshot) → review adversarial → tag `m0a-done`.

## 3. Menunggu pengguna
- [MANUAL] (c) NVIDIA Control Panel → CUDA – Sysmem Fallback Policy = Prefer No Sysmem Fallback.
- [MANUAL] (d) Power mode Best performance + lid "Do nothing" saat dicolok.
- [MANUAL] (e) Ollama (`OllamaSetup.exe /DIR="E:\Ollama"`) — belum dibutuhkan untuk M1.
- [MANUAL] Buat admin pertama: `.\bin\opini.exe user add --username <nama> --role admin` (kata sandi diketik sendiri).

## 4. Bukti verifikasi terakhir
```
> powershell -File deploy\setup-e-drive.ps1        (exit=0)
[OK] GOPATH                    = E:\go                            diset
[OK] GOMODCACHE                = E:\go\pkg\mod                    diset
[OK] GOCACHE                   = E:\go\cache                      diset
[OK] UV_CACHE_DIR              = E:\uv\cache                      diset
[OK] OLLAMA_MODELS             = E:\opini-data\models\ollama      diset
[OK] HF_HOME                   = E:\hf                            diset
[OK] PLAYWRIGHT_BROWSERS_PATH  = E:\.cache\ms-playwright          dipertahankan (sudah di E:, ADR-002)
[OK] npm_config_cache          = E:\.cache\npm                    dipertahankan (sudah di E:, ADR-002)
[OK] OPINI_DATA                = E:\opini-data                    diset
[info] TEMP user tidak diubah: E:\Temp
[disk] C: 13.3 GB kosong | E: 172 GB kosong
> icacls E:\opini-data\secrets  → hanya Administrators, SYSTEM, LENOVO (tanpa pewarisan)
```
Lingkungan awal: Docker 29.8.2 (mati; VHDX `E:\DockerDesktopWSL\...\docker_data.vhdx` 96 GB), driver NVIDIA 591.66
(RTX 4060 Laptop, 8188 MiB), Node v22.23.0, uv 0.12.0, ffmpeg 8.1.1, git 2.54.0; Go, Ollama, yt-dlp belum ada;
power scheme Balanced; `.wslconfig` lama hanya `nestedVirtualization=true`.

## 5. Utang teknis
- `setup-e-drive.ps1 -DryRun` tetap membuat `E:\opini-data\logs` (untuk menulis log) — kecil, dibiarkan.
- `sparseVhd=true` hanya berlaku untuk VHDX baru; VHDX Docker lama (96 GB) perlu kompak manual via diskpart (dengan persetujuan).

## 6. Riwayat milestone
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

# CLAUDE.md — Opini (Platform Riset Opini Publik Multi-Kanal)

Sumber kebenaran: `docs/PROMPT.md` (termasuk ADR §7) > `docs/reference/KONSEP-GO.md` (salinan dari
`E:\Superapp\riset-opini-publik\KONSEP-GO.md`) > dokumen lain. Baca PROMPT §2–§3 sebelum bekerja.

## Mulai sesi
Baca `docs/PROGRESS.md` bagian "Status saat ini" + "Langkah berikutnya", lanjutkan tepat dari situ.
Jangan ulang langkah yang sudah terverifikasi.

## Batasan keras (ringkas §2)
1. Gratis total: tanpa API berbayar, Apify, proxy berbayar, LLM berbayar. LLM lokal via Ollama.
2. Go-first: `opini.exe` native Windows `CGO_ENABLED=0`; import hugot/ORT hanya di file `//go:build gpu`.
   `opini-gpu` = kode sama, linux/amd64 tag `gpu`, Docker `--gpus all`. Python/Node hanya untuk scraper
   sosial, GlotLID, BERTopic, ekspor ONNX/fine-tune, .sav/.dta — lewat kontrak JSONL (KONSEP §5).
3. GPU satu pemilik: antrean River `gpu` hanya dikonsumsi opini-gpu, MaxWorkers=1. Unload Ollama
   (`keep_alive:0`) + matikan whisper sebelum ONNX; tutup sesi ORT sebelum LLM; cek VRAM bebas
   (butuh + 500 MB) sebelum tiap batch.
4. Satu DB: PostgreSQL 17 + pgvector, Docker named volume. Antrean River. Tanpa Redis/Kafka.
5. Cookie/kredensial TIDAK PERNAH diminta/diterima lewat chat. Pengguna input sendiri (Operasional /
   `opini account add`, input tersembunyi). Bila ditempel di chat: jangan diulang, sarankan rotasi.
6. Privasi UU PDP: HMAC per scope (ADR-001), identitas asli terenkripsi (admin saja), `url_public`
   tanpa handle untuk coder/ekspor, masking NIK/telepon/email/NPWP sebelum ekspor & LLM. Bind 127.0.0.1:8080.
7. Rahasia (kunci HMAC/AES, cookie, .env) hanya di `E:\opini-data\secrets\`; gitignore; tidak di-commit/log.
8. Tindakan destruktif HANYA dengan persetujuan eksplisit pengguna di chat: `docker compose down -v`,
   `docker volume rm/prune`, `docker system prune`, `wsl --shutdown/--unregister`, `goose down/reset`
   di DB utama, hapus isi `E:\opini-data\` (kecuali `tmp\` dan `logs\` > 30 hari), `git push --force`,
   ubah `.wslconfig` atau env var di luar daftar M0. Test selalu pakai container/volume `opini-test-*`.
9. JANGAN menulis/menginstal ke C:. Cek env var path sebelum instalasi apa pun. C: hanya ~13 GB kosong.

## Shell
- PowerShell 5.1: tidak ada `&&`/`||`; pakai `A; if ($?) { B }`. Git Bash juga tersedia.
- Skrip setup = `.ps1`. Perintah > 5 menit (unduh model, build image, bench) dijalankan di latar
  belakang, log ke `E:\opini-data\logs\`; tunggu notifikasi, jangan polling.

## Verifikasi sebelum klaim
- Jangan tulis "selesai" sebelum perintah verifikasi dijalankan dan output-nya ditempel di PROGRESS.
- Kegagalan dilaporkan apa adanya. Gagal 2× berturut-turut → catat + ADR, lanjut bila bisa.
- Versi pustaka dicek dari sumber resmi, di-pin persis, dicatat di `docs/VERSIONS.md`
  (nama, versi, tanggal cek, URL, lisensi, sha256 aset JS/font). Jangan menebak signature API;
  baca source/godoc versi yang dipin. Jangan mengarang ID model HF — verifikasi via API HF.

## Protokol PROGRESS (`docs/PROGRESS.md`, format wajib)
1 Status saat ini · 2 Langkah berikutnya (1–3 tindakan konkret + file/perintah) · 3 Menunggu pengguna
([MANUAL]) · 4 Bukti verifikasi terakhir (perintah + ~10 baris output) · 5 Utang teknis · 6 Riwayat milestone.
Bagian 1–4 diperbarui setiap sub-langkah selesai. Penyimpangan dari KONSEP/PROMPT → ADR di `docs/DECISIONS.md`.
Langkah manual pengguna → `docs/SETUP-MANUAL.md` (tujuan, klik demi klik, perintah verifikasi).

## Workflow (ultracode)
- `isolation:'worktree'` hanya bila folder sesi = `E:\Superapp\opini` dan repo punya ≥1 commit.
- Sebelum fan-out: orkestrator commit file bersama (deps di-pin, kontrak, fixture). Agen hanya ubah
  file miliknya; kebutuhan dependensi dilaporkan, bukan ditulis ke pyproject/go.mod.
- Akhir milestone: verifikasi → review adversarial 3 lensa (kebenaran+keamanan data; kepatuhan
  KONSEP/PROMPT/CHECKLIST UI; performa laptop) → maks 2 putaran perbaikan → PROGRESS → commit + tag
  (`m0a-done`, `m0b-done`, `m1-done`, …) → laporan ringkas ke pengguna. ≤10 agen per run.

## Kualitas Go
`go vet` + `staticcheck` bersih; error dibungkus konteks; slog JSON ke `E:\opini-data\logs`;
tanpa panic di jalur request; setiap job River idempoten.

## Lokasi
Repo `E:\Superapp\opini`. Data `E:\opini-data\` (raw, models, thumbs, archive, exports, backup, logs,
secrets, tmp). Referensi UI: `E:\Superapp\riset-opini-publik\referensi-ui\*.jpg` + `docs/reference/CHECKLIST.md`.

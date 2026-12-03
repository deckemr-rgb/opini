# To-do & estimasi (diperbarui 3 Desember 2026)

Estimasi = jam kerja agen (Claude) bila dikerjakan terus-menerus. Bagian yang bergantung pada orang (akun tumbal,
OTP Telegram, coder validasi, fine-tune Kaggle, instal Ollama) di luar angka ini.

| # | Pekerjaan | Status | Estimasi | Perkiraan selesai |
|---|---|---|---|---|
| 1 | M0a scaffold, auth, UI, E2E | ✔ selesai (tag m0a-done) | — | — |
| 2 | M0b(1) go/no-go GPU (43× CPU) | ✔ selesai | — | — |
| 3 | M1 inti: berita portal + YouTube, Pencarian live SSE, galeri, chart, sentimen GPU live, Explorer dasar | ✔ selesai | — | — |
| 4 | M1 sisa a — bukti Mode Riset 7 hari ≥1.000 item tanpa duplikat | ✔ selesai (1.196 item; diulang r2: 1.184) | — | — |
| 5 | M1 sisa b — collector Telegram (gotd) + `opini account add --platform telegram` | ✔ kode selesai | — | bukti live menunggu OTP + api_id/api_hash dari pengguna |
| 6 | M1 sisa c — utang teknis E2E (URL mentah), stats ringan (R20) | ✔ selesai | — | — |
| 7a | Review adversarial M1 r2 (3 lensa) → 25 temuan terkonfirmasi | ✔ selesai | — | — |
| 7b | Perbaikan r2 TELEGRAM (F-1, F-2, K-2, K-3, K-4, F/P-7) | ✔ commit 25f15c1 | — | — |
| 7c | Perbaikan r2 RISET (10 temuan) | ✔ `abdc7c0` (bukti 7 hari 1.178 item; Okt 70 terverifikasi) | — | — |
| 7d | Perbaikan r2 GPU-JOBS (7 temuan) | ✔ `db6539c` + image `opini-gpu:r2` | — | — |
| 7e | Perbaikan r2 GEO (2 temuan) + enrich geoparse | ✔ `6e0bd53`, `6eabce1` | — | — |
| 7f | Merge → main, test penuh, staticcheck, E2E 25/25, tag `m1-done` | ✔ 19.05 | — | — |
| 8 | M0b(2–7): e5, SEA-LION (Ollama), whisper, Postgres 1 juta post, RAM puncak, uji 30 menit | ✔ semua diukur & digabung (`945092f`) | — | — |
| 8a | Perbaikan FTS Explorer (p95 hangat 2,5 s → 0,12 s pada 1 juta post, ADR-015) | ✔ | — | — |
| 8b | Perbaikan resolusi Google News (0/20 → 20/20, ADR-016) | ✔ | — | — |
| 8c | Review, gabung, test penuh, E2E 25/25 | ✔ `479b590` | — | — |
| 8d | Image opini-gpu + server demo diperbarui, tag `m0b-done` | ✔ 00.10 | — | — |
| 9 | M2 tanpa akun: runner + Job Object, pool akun, worker Play Store/X/TikTok/IG/FB, importer 4CAT, Operasional | ⏳ dikerjakan (fondasi + Play Store selesai) | 3–4 jam | 2 Des ±04.00–05.00; uji nyata per kanal menunggu akun |
| 10 | M3 pengayaan GPU, transkrip, dasbor dan peta | Uji terima lulus 3 Desember (11.130 post, p95 11,34 detik) | — | — |
| 11 | M4 isu, sampling dan validasi akademik | Tergabung ke main. Uji fixture berhasil | — | Validasi data riset menunggu dua coder |
| 12 | M5: LLM SEA-LION, snapshot, policy brief bersitasi, ekspor akademik | Uji terima lulus pada data sintetis | — | [Brief final dan paket data](M5.md) |
| 13 | M6: jaringan, komentar portal, Kaskus, linkcheck, retensi, backup, jadwal malam, S2 | Implementasi terintegrasi dan diuji lokal | — | [Panduan dan batas verifikasi](M6.md) |

Verifikasi lapangan tersisa mencakup koneksi dua laptop di tailnet, bangun laptop mengikuti jadwal malam, komentar portal live dengan isi, dan isi thread Kaskus pada halaman detail yang dapat dibaca.
M1 **selesai 1 Des 19.05** (tag `m1-done`; bukti live Telegram menunggu akun pengguna). Jadwal M2–M6 mundur ±setengah hari karena 2× laptop sleep.
validasi α oleh 2 coder, fine-tune) butuh beberapa minggu karena bergantung pada orang.

## Menunggu pengguna
- Telegram: buat api_id/api_hash gratis di my.telegram.org, lalu `opini account add --platform telegram` (OTP diketik sendiri).
- NVIDIA Sysmem Fallback dan mode daya Performance untuk pengukuran CUDA fisik.
- Akun tumbal media sosial (M2); 2 coder untuk validasi (M4).

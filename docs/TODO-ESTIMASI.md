# To-do & estimasi (diperbarui 2026-12-01 22.55 WIB)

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
| 8a | Perbaikan temuan M0b(5): pencarian teks Explorer lambat (p95 35–58 s pada 1 juta post) + bukti bench ulang | ⏳ dikerjakan | 2–3 jam | 2 Des ±01.30 |
| 8b | Perbaikan temuan M0b(7): resolusi tautan Google News 100% gagal | ⏳ dikerjakan (paralel 8a) | 1–1,5 jam | 2 Des ±00.30 |
| 8c | Review independen 8a/8b, gabung, test penuh, E2E | ⏳ | 1 jam | 2 Des ±02.30 |
| 8d | Bangun ulang image opini-gpu dari main + restart server demo dengan versi baru, PROGRESS, tag `m0b-done` | ⏳ | 0,5 jam | 2 Des ±03.00 |
| 9 | M2: runner Python/Node, pool akun, X/TikTok/IG/FB/Threads/Play Store, Operasional | ⏳ | 6–8 jam | 2 Des siang–malam (+akun tumbal dari pengguna) |
| 10 | M3: pengayaan GPU (emosi, NER, bahasa), transkrip whisper, dashboard + peta | ⏳ | 6–8 jam | 3 Des |
| 11 | M4: BERTopic/isu, sampling, validasi α/F1/koreksi | ⏳ | 6–8 jam | 4 Des (+2 coder manusia) |
| 12 | M5: LLM SEA-LION, snapshot, policy brief bersitasi, ekspor akademik | ⏳ | 8–10 jam | 5 Des |
| 13 | M6: jaringan, komentar portal, Kaskus, linkcheck, retensi, backup | ⏳ | 8–10 jam | 6–7 Des |

**Total sisa:** ±42–55 jam kerja agen → seluruh kode M1–M6 realistis selesai **6–7 Des 2026**.
M1 **selesai 1 Des 19.05** (tag `m1-done`; bukti live Telegram menunggu akun pengguna). Jadwal M2–M6 mundur ±setengah hari karena 2× laptop sleep.
validasi α oleh 2 coder, fine-tune) butuh beberapa minggu karena bergantung pada orang.

## Menunggu pengguna
- Telegram: buat api_id/api_hash gratis di my.telegram.org, lalu `opini account add --platform telegram` (OTP diketik sendiri).
- Ollama ke `E:\Ollama` (M0b(3), M5); NVIDIA Sysmem Fallback; mode daya Performance.
- Akun tumbal media sosial (M2); 2 coder untuk validasi (M4).

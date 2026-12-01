# To-do & estimasi (diperbarui 2026-12-01 09.46 WIB)

Estimasi = jam kerja agen (Claude) bila dikerjakan terus-menerus. Bagian yang bergantung pada orang (akun tumbal,
OTP Telegram, coder validasi, fine-tune Kaggle, instal Ollama) di luar angka ini.

| # | Pekerjaan | Status | Estimasi | Perkiraan selesai |
|---|---|---|---|---|
| 1 | M0a scaffold, auth, UI, E2E | ✔ selesai (tag m0a-done) | — | — |
| 2 | M0b(1) go/no-go GPU (43× CPU) | ✔ selesai | — | — |
| 3 | M1 inti: berita portal + YouTube, Pencarian live SSE, galeri, chart, sentimen GPU live, Explorer dasar | ✔ selesai | — | — |
| 4 | M1 sisa a — bukti Mode Riset 7 hari ≥1.000 item tanpa duplikat (query SQL) | ⏳ dikerjakan | 1–1,5 jam | 1 Des ±12.00 |
| 5 | M1 sisa b — collector Telegram (gotd) + `opini account add --platform telegram` | ⏳ dikerjakan | 2–3 jam kode | 1 Des ±13.00; bukti live menunggu OTP + api_id/api_hash dari pengguna |
| 6 | M1 sisa c — utang teknis E2E (cek URL mentah), stats ringan (R20) | ⏳ dikerjakan | 0,5–1 jam | 1 Des ±12.00 |
| 7 | M1 review adversarial r2 (3 lensa) + perbaikan + tag `m1-done` | ⏳ | 1,5–2 jam | 1 Des ±16.00 |
| 8 | M0b(2–7): e5/NER/NLI, SEA-LION, whisper, 1 juta post, uji 30 menit | ⏳ | 3–4 jam | 1 Des malam (butuh Ollama terinstal) |
| 9 | M2: runner Python/Node, pool akun, X/TikTok/IG/FB/Threads/Play Store, Operasional | ⏳ | 6–8 jam | 2 Des (+akun tumbal dari pengguna) |
| 10 | M3: pengayaan GPU (emosi, NER, bahasa), transkrip whisper, dashboard + peta | ⏳ | 6–8 jam | 3 Des |
| 11 | M4: BERTopic/isu, sampling, validasi α/F1/koreksi | ⏳ | 6–8 jam | 4 Des (+2 coder manusia) |
| 12 | M5: LLM SEA-LION, snapshot, policy brief bersitasi, ekspor akademik | ⏳ | 8–10 jam | 5 Des |
| 13 | M6: jaringan, komentar portal, Kaskus, linkcheck, retensi, backup | ⏳ | 8–10 jam | 6–7 Des |

**Total sisa:** ±42–55 jam kerja agen → seluruh kode M1–M6 realistis selesai **6–7 Des 2026**.
M1 lengkap (kecuali bukti live Telegram) **hari ini ±16.00**. Hasil riset "terverifikasi" (akun semua kanal,
validasi α oleh 2 coder, fine-tune) butuh beberapa minggu karena bergantung pada orang.

## Menunggu pengguna
- Telegram: buat api_id/api_hash gratis di my.telegram.org, lalu `opini account add --platform telegram` (OTP diketik sendiri).
- Ollama ke `E:\Ollama` (M0b(3), M5); NVIDIA Sysmem Fallback; mode daya Performance.
- Akun tumbal media sosial (M2); 2 coder untuk validasi (M4).

# To-do & estimasi (dibuat 2026-12-01 01:10 WIB)

Estimasi = jam kerja agen (Claude), dengan asumsi langkah [MANUAL] dikerjakan cepat. Bagian yang bergantung
pada manusia (akun tumbal, coder validasi, fine-tune Kaggle) di luar angka ini.

| # | Pekerjaan | Status | Estimasi |
|---|---|---|---|
| 0 | Repo, PROMPT.md, CLAUDE.md, commit | ✔ selesai | — |
| 1 | Ringkasan pemahaman + PROGRESS awal | ✔ selesai | — |
| 2 | `setup-e-drive.ps1` (dijalankan, env var di E:) | ✔ selesai | — |
| 3 | SETUP-MANUAL.md + CHECKLIST UI 40 butir + ADR-002..005 | ✔ selesai | — |
| 4 | [MANUAL] (a)–(e): Docker, .wslconfig, NVIDIA, daya, Go + Ollama, buka ulang VS Code | ⏳ pengguna | 20–30 menit |
| 5 | M0a sisa: go.mod, tasks.ps1, compose, migrasi goose v1, auth, kerangka UI, `/dev/komponen`, doctor, E2E screenshot, review | ⏳ | 3–4 jam |
| 6 | M0b(1): image opini-gpu CUDA, ekspor ONNX, go/no-go GPU (≥5× CPU) | ⏳ | 1,5–2 jam |
| 7 | M0b(2–7): e5/NER/NLI, SEA-LION, whisper, 1 juta post, puncak RAM, uji 30 menit | ⏳ (paralel M1) | 3–4 jam |
| 8 | M1: ingest, berita (GDELT/GNews/portal), YouTube, Telegram, proksi gambar, Pencarian live SSE, Explorer | ⏳ | 8–12 jam |
| 9 | M2: runner eksternal, pool akun, 5 worker Python/Node, Operasional | ⏳ | 6–8 jam (+akun dari pengguna) |
| 10 | M3: pengayaan GPU, bahasa, transkrip, dashboard + peta | ⏳ | 6–8 jam (+fine-tune Kaggle opsional) |
| 11 | M4: BERTopic, isu, sampling, Label Studio, α/F1/koreksi | ⏳ | 6–8 jam (+coder manusia) |
| 12 | M5: LLM, snapshot, brief bersitasi, ekspor akademik | ⏳ | 8–10 jam |
| 13 | M6: jaringan, komentar portal, Kaskus, linkcheck, retensi, backup, S2 | ⏳ | 8–10 jam |

**Total sisa:** ±55–75 jam kerja agen → realistis **5–8 hari kalender** untuk seluruh M0–M6 (kode). Hasil riset
yang benar-benar "terverifikasi" (akun semua kanal, validasi α oleh 2 coder, fine-tune) butuh **beberapa minggu**
karena bergantung pada orang.

**Sampai 09.00 hari ini (±8 jam):** realistis selesai M0a + M0b(1), dan M1 sebagian — target demo: aplikasi
berjalan di `127.0.0.1:8080`, login, kerangka UI ber-gaya referensi (light/dark), dan bila lancar, Pencarian live
untuk berita (GDELT) + YouTube dengan kartu bergambar dan chart. Kanal media sosial, analisis sentimen GPU, isu,
dan brief **belum** akan siap jam 09.00.

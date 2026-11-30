# Hasil agen GPU-SENTIMEN: sentimen live via opini-gpu (antrean `gpu`)

Status: **LULUS**. Pengujian end-to-end nyata memakai collector internet, container opini-gpu (CUDA), dan DB uji yang sama. Semua post berlabel dalam waktu jauh di bawah 15 s.

## Alur
1. Job `collect` (opini.exe) meng-upsert satu batch (≤ 25 item). Setelah commit sukses, ia memanggil
   `d.enqueueSentiment(ctx, r.SID, pks)` (satu baris di `internal/jobs/collect.go`). Pemanggilan ini membuat job `sentiment`
   `{post_pks, session_id}` di antrean `gpu` dengan priority 1 dan ≤ 256 post per job.
2. Insert dilakukan lewat klien River **insert-only** (di-cache per pool). Klien worker opini.exe memvalidasi kind yang terdaftar, padahal
   worker `sentiment` sengaja tidak ada di build non-gpu. Karena itu opini.exe tidak pernah mengonsumsi `gpu`, dan `ParseQueues("gpu")` tetap ditolak.
3. Container `opini-gpu` (`opini worker --queues gpu`, tag `gpu,ORT`, MaxWorkers 1) memakai satu sesi ORT yang dibuat sekali.
   Sesi dipanaskan saat start (didahului cek VRAM dan unload Ollama `keep_alive:0`) lalu dipakai ulang.
   - Sebelum setiap batch, VRAM bebas dicek lewat `nvidia-smi`. Bila bebas < butuh + 500 MB (sesi 1.500 MB, batch 300 MB; bisa diatur
     lewat env `OPINI_GPU_NEED_SESSION_MB`/`OPINI_GPU_NEED_BATCH_MB`), job di-`JobSnooze(10s)`.
   - Teks = title + ". " + text. Judul tidak diulang bila teks sudah diawali judul. Teks dipra-potong 2.048 byte, lalu dipotong
     **128 token** memakai span tokenizer `tokenizer.json`. Tokenizer Go hugot v0.9.0 tidak menerapkan `MaxLen`
     (`hftokenizer.With` hanya menyimpan opsi), jadi pemotongan dilakukan di `internal/nlp/hugot_gpu.go`.
   - `labels(post_pk, 'sentiment', pos|neu|neg, score, 'w11wo/indonesian-roberta-base-sentiment-classifier',
     'ac452dcb0f4966130bba44f4ee0013bb5d52c282')` ditulis dengan `ON CONFLICT DO UPDATE` (idempoten). Post yang terhapus dilewati lewat JOIN posts.
   - Lalu `pg_notify('post_updates', {"pks":[...]})`. Hub web memperbarui chip kartu dan menandai stats kotor (donut/KPI).
4. Bila opini-gpu mati, job tetap `available` di antrean dan kartu menampilkan "sentimen menyusul". Snooze tidak memakai jatah attempt.

## Menjalankan
```powershell
.\tasks.ps1 up        # postgres + opini.exe serve --with-worker (seperti biasa)
.\tasks.ps1 gpu-up    # build opini-gpu:dev bila belum ada (latar belakang, log E:\opini-data\logs\gpu-build-*.log) lalu compose up -d opini-gpu
docker logs -f opini-gpu   # "worker gpu berjalan", "sentimen dilabeli ..."
```
Build ulang paksa: `$env:OPINI_GPU_REBUILD='1'; .\tasks.ps1 gpu-up`. Compose: `docker compose -f deploy/docker-compose.yml --profile gpu up -d opini-gpu`.
DB URL dirakit di shell container dari `POSTGRES_PASSWORD` (env_file) ke `host.docker.internal:5433`, jadi config.go tidak diubah.
Log JSON tersimpan di `E:\opini-data\logs\worker-gpu-YYYYMMDD.log` (bind mount `/data/logs`).

## Verifikasi (2026-12-01)
Uji live: `OPINI_LIVE_GPU=1 go test -run TestLiveGPUSentimen -v -timeout 15m ./internal/jobs/`. Uji ini menyalakan Postgres uji
`opini-test-pg-*` dan container `opini-test-gpu-*` (image opini-gpu:dev) yang memakai DB uji tersebut. Collector nyata
(gnews, portal, ytdlp; gdelt timeout) berjalan untuk "banjir Jakarta" dengan mode Cepat, kanal news + youtube. Container opini-gpu utama dihentikan selama uji, sesuai aturan pemilik tunggal GPU.

| Ukuran | Run 1 | Run 2 |
|---|---|---|
| Post sesi / berlabel | 170 / 170 | 210 / 210 |
| Label pertama setelah submit | 2,0 s | 0,5 s |
| Latensi post masuk → label (p50 / p95 / max) | 1,10 / 1,76 / 1,76 s | 0,44 / 0,51 / 0,57 s |
| Post ≤ 15 s | 170/170 | 210/210 |
| Job sentiment (insert → selesai p50 / max) | 8 job, 807 / 1.436 ms | 12 job, 146 / 626 ms |
| Distribusi pos / neu / neg | 12 / 141 / 17 | 12 / 182 / 16 |
| Stats sesi (donut) | pos 0,071 · neu 0,829 · neg 0,100 · pending 0 | pos 0,057 · neu 0,867 · neg 0,076 · pending 0 |
| post_updates (pk ternotifikasi) | 170 | 211 (+1 post uji panjang) |
| VRAM host (sebelum / setelah sesi / puncak) | 1.576 / 2.695 / 2.726 MB | 1.570 / 2.698 / 2.716 MB |
| Teks panjang 13.080 byte | – | berlabel `neg`, tanpa galat ORT |

Sesi ORT dibuat dalam 4–15 s saat container start. Run pertama setelah build lebih lambat (cache file model di bind mount masih dingin).
Satu batch 25 post membutuhkan sekitar 75–200 ms di GPU. Sesi ORT memakai sekitar 1,1 GB VRAM.

Uji unit (Windows, CGO_ENABLED=0): `TestSentimentArgsInsert`, `TestMapSentimentLabel`, `TestSentimentText`,
`TestNotifyPostUpdatesPayload`, `TestSentimentProcessorDB` (DB uji + classifier palsu: VRAM kurang → ErrVRAMKurang tanpa membuat
sesi; label/score/model; LISTEN post_updates; idempotensi; enqueue dari klien worker opini.exe → 2 job untuk 300 post, priority 1,
antrean gpu), `TestPreCut`.

## Catatan / sisa
- Ollama tidak berjalan di host saat uji, sehingga unload dilewati (tercatat di log). Jalur `keep_alive:0` belum diuji dengan Ollama yang aktif.
- Sesi ORT dibiarkan hidup (sekitar 1,1 GB VRAM) agar label muncul cepat. Menutup sesi sebelum job LLM (`SentimentProcessor.Close`) baru
  perlu dihubungkan ketika job LLM ditambahkan ke antrean gpu.
- E2E browser (`opini e2e`) memakai DB uji sendiri tanpa opini-gpu, jadi chip/donut di DOM tidak diukur di sini. Rantai
  post_updates → hub → SSE sudah diuji oleh paket search. Uji live di atas membuktikan label dan notifikasinya sampai.

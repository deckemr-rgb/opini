# Tugas agen GPU-SENTIMEN — sentimen live via opini-gpu (antrean `gpu`)

Baca `docs/tasks/00-common.md`, PROMPT §2.3 (pemilik tunggal GPU), §5.4C "Sentimen live", `docs/BENCH.md`,
`docs/tasks/gpu-hasil.md`, `deploy/Dockerfile.gpu`, `internal/nlp/**`, `internal/jobs/**`, `internal/search/stats.go`
(membaca `labels` task `sentiment`), `internal/search/cards.go` (chip sentimen dari labels).

Konteks: M0b(1) LULUS — hugot v0.9.0 + ORT CUDA di image `opini-gpu:dev` (CUDA 13.1.2), model ONNX
`E:\opini-data\models\onnx\indonesian-roberta-sentiment` (w11wo/indonesian-roberta-base-sentiment-classifier, label
positive/neutral/negative), 1.307 post/dtk. Postgres utama: container `opini-postgres` port host 127.0.0.1:5433,
kredensial di `E:\opini-data\secrets\opini.env` (JANGAN mencetak nilainya). hugot TIDAK boleh masuk go.mod repo utama
build Windows (CGO_ENABLED=0) — ia hanya di-`go get` di dalam Docker build stage (lihat Dockerfile.gpu yang ada).

## File milikmu
`internal/jobs/gpu.go` (args + insert job antrean `gpu`, TANPA worker di build non-gpu), `internal/jobs/gpu_worker_gpu.go`
(`//go:build gpu`: worker yang memanggil nlp), `internal/jobs/gpu_test.go`, `internal/nlp/**`, `deploy/Dockerfile.gpu`,
`deploy/docker-compose.yml` (HANYA service `opini-gpu`), `cmd/opini/cmd_worker.go` (bila perlu flag), `tasks.ps1`
(tambah perintah `gpu-up`), `docs/tasks/gpu-sentimen-hasil.md`. Untuk menyisipkan job dari job collect: tambahkan
SATU pemanggilan kecil di `internal/jobs/collect.go` setelah batch upsert sukses (enqueue `SentimentArgs{PostPKs}`
priority 1 untuk sesi pencarian) — perubahan minimal, jelaskan di laporan.

## Wajib
1. Job `sentiment` (antrean `gpu`, MaxWorkers 1, idempoten: `labels` ON CONFLICT DO UPDATE), args `{post_pks []int64,
   session_id}`; batch ≤ 256 post/job dari collect; teks = title + text (dipotong 128 token oleh tokenizer).
   Hasil → `labels(post_pk, task='sentiment', label ∈ pos|neu|neg, score, model_id='w11wo/indonesian-roberta-base-
   sentiment-classifier', model_version='<revisi HF dari gpu-hasil.md>')` lalu `pg_notify('post_updates', {"pks":[...]})`
   agar kartu (chip sentimen) & stats (donut, KPI sentimen bersih) ter-update live. Pemetaan label positive→pos dst.
2. Proses `opini.exe` Windows TIDAK pernah mengonsumsi `gpu` (sudah ditolak). Worker gpu hanya di container
   `opini-gpu` (`opini worker --queues gpu`), build tag gpu, sesi ORT dibuat sekali & dipakai ulang; cek VRAM bebas
   (`nvidia-smi` di container atau NVML via hugot bila ada) sebelum batch: tunda (snooze 10 s) bila < kebutuhan+500 MB.
   Sebelum sesi ORT dibuat: panggil Ollama `keep_alive:0` (abaikan bila Ollama tidak ada).
3. Compose service `opini-gpu` (profil `gpu`): image `opini-gpu:dev` (atau build), `gpus: all`, `extra_hosts:
   host.docker.internal:host-gateway`, env `OPINI_DB_URL` ke `host.docker.internal:5433` (baca password dari env_file
   `E:/opini-data/secrets/opini.env` — config.Load sudah mendukung `POSTGRES_PASSWORD`; tambahkan dukungan env
   `OPINI_DB_HOST`/`OPINI_DB_PORT` di config HANYA bila perlu dan laporkan), volume model read-only
   `E:/opini-data/models:/models:ro`, `restart: unless-stopped`, mem_limit 4g. `tasks.ps1 gpu-up` membangun image
   (latar belakang + log) bila belum ada lalu `docker compose --profile gpu up -d opini-gpu`.
4. Bila opini-gpu mati: kartu tetap "sentimen menyusul" (sudah), job tetap antre.
5. Verifikasi end-to-end NYATA: Postgres utama berjalan; jalankan `opini-gpu`; lalu buat sesi pencarian lewat kode
   (mis. test `-tags live` atau perintah kecil yang memanggil `search.CreateSession` dengan collector nyata ATAU
   jalankan `bin\opini.exe e2e --live` yang memakai DB uji — pilih yang membuat opini-gpu dan collect memakai DB
   yang SAMA). Ukur: waktu dari post masuk sampai label sentimen ada (target ≤ 15 s), jumlah post berlabel,
   distribusi pos/neu/neg, VRAM puncak. Tempel di laporan + `docs/tasks/gpu-sentimen-hasil.md`.
6. Test unit (build non-gpu): insert job & args, pemetaan label, notify payload; test worker dengan klasifikasi
   palsu (interface) agar logika DB teruji di Windows tanpa GPU.

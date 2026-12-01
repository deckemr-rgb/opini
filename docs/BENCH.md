# BENCH: angka nyata M0b

Semua angka diukur di laptop target (Ryzen 7 7435HS, RTX 4060 Laptop 8 GB, driver 591.66 / CUDA 13.1).
Log mentah ada di `E:\opini-data\logs\` (nama file disebut per bagian).

## M0b(1): Encoder ONNX sentimen (hugot + ONNX Runtime): **LULUS**

Tanggal: 2026-12-01 sekitar 01:40 WIB (log container bertanda UTC 2026-11-30 18:40).

| Parameter | Nilai |
|---|---|
| Model | `w11wo/indonesian-roberta-base-sentiment-classifier` @ `ac452dcb0f4966130bba44f4ee0013bb5d52c282`, ekspor ONNX fp32 (optimum-onnx) |
| Image | `opini-gpu:dev` (`deploy/Dockerfile.gpu`): hugot v0.9.0, ONNX Runtime 1.32.0 gpu_cuda13, `nvidia/cuda:13.1.2-cudnn-runtime-ubuntu24.04` (cuDNN 9.17.1) |
| Data | 2.000 post sintetis Indonesia (`bench.SyntheticPosts`, seed 42), rata-rata 79 karakter; batch 64; 3 batch pemanasan tidak diukur |
| Perintah | `docker run --rm [--gpus all] -v E:/opini-data/models:/models opini-gpu:dev bench encoder --device cpu\|cuda --n 2000 --batch 64 --json` |
| CPU container | Docker Desktop/WSL2: 8 vCPU, 11,7 GiB (`docker info`), thread ORT default |

### Hasil

| Device | n | post/detik | p50 batch | p95 batch | Catatan |
|---|---|---|---|---|---|
| CPU (CPUExecutionProvider) | 2.000 | **30,2** | 1.810 ms | 3.741 ms | `bench-encoder-final.log` (run sebelumnya: 20,3 post/detik, `bench-encoder-cpu.log`) |
| CUDA run 1 | 2.000 | 1.052,8 | 55,8 ms | 82,1 ms | termasuk efek naiknya clock |
| CUDA run 2 | 2.000 | 1.325,0 | 50,4 ms | 57,3 ms | |
| CUDA run 3 | 2.000 | **1.307,5** | 50,6 ms | 56,4 ms | |
| CUDA (panjang) | 10.000 | 1.288,3 | 50,0 ms | 63,4 ms | stabil selama 7,8 detik |

**Rasio CUDA / CPU = 1.307,5 / 30,2 ≈ 43×** (terburuk 1.052,8 / 30,2 ≈ 35×), jadi syarat ≥ 5× terpenuhi.
Distribusi label identik di CPU dan CUDA (negative 1255 / neutral 115 / positive 822), jadi keluarannya konsisten.

### Bukti CUDAExecutionProvider aktif

Run dengan `--ort-verbose` (`E:\opini-data\logs\bench-encoder-cuda.log`; 978,3 post/detik walau log VERBOSE aktif):

```
[V:onnxruntime:, session_state.cc:1598 VerifyEachNodeIsAssignedToAnEp] Node placements
[V:onnxruntime:, session_state.cc:1604 VerifyEachNodeIsAssignedToAnEp]  Node(s) placed on [CUDAExecutionProvider]. Number of nodes: 424
[V:onnxruntime:, session_state.cc:1604 VerifyEachNodeIsAssignedToAnEp]  Node(s) placed on [CPUExecutionProvider]. Number of nodes: 160
[W:onnxruntime:, transformer_memcpy.cc:111 ApplyImpl] 12 Memcpy nodes are added to the graph main_graph for CUDAExecutionProvider. ...
```

160 node di CPU adalah operasi bentuk (Shape/Gather/Unsqueeze) yang sengaja ditempatkan ORT di CPU
("ORT explicitly assigns shape related ops to CPU to improve perf"). Seluruh MatMul dan attention berjalan di CUDA.

### Kondisi mesin

| Item | Nilai |
|---|---|
| Mode daya (`powercfg /getactivescheme`) | `381b4222-f694-41f0-9685-ff5bb260df2e (Balanced)` |
| Status AC | Terhubung (Win32_Battery BatteryStatus=2, baterai 100%) |
| GPU sebelum bench (idle) | 63 °C, SM 210 MHz, 3,33 W, P8 |
| GPU tepat setelah tiap run CUDA | 67 °C / 2625 MHz / 32,4 W · 68 °C / 2625 MHz / 20,3 W · 68 °C / 2625 MHz / 19,9 W · 70 °C / 2625 MHz / 20,6 W |
| VRAM terpakai (desktop, setelah run) | sekitar 1,5 GB dari 8 GB |

`nvidia-smi --query-gpu=temperature.gpu,clocks.sm,power.draw --format=csv` diambil tepat setelah
container selesai, karena sampling di tengah run 1,5 detik tidak praktis. Clock 2625 MHz menandakan GPU sedang boost.

### Reproduksi

```powershell
docker build -f deploy/Dockerfile.gpu -t opini-gpu:dev .          # log: E:\opini-data\logs\build-opini-gpu.log
docker run --rm --gpus all nvidia/cuda:13.1.2-cudnn-runtime-ubuntu24.04 nvidia-smi
docker run --rm -v E:/opini-data/models:/models opini-gpu:dev bench encoder --device cpu --n 2000 --batch 64
docker run --rm --gpus all -v E:/opini-data/models:/models opini-gpu:dev bench encoder --device cuda --n 2000 --batch 64 --ort-verbose
```

Catatan: di Git Bash tambahkan `MSYS_NO_PATHCONV=1` agar `/models` tidak diubah menjadi path Windows.

## M0b(5): Postgres 1 juta post: **SMOKE TEST N=20.000 LULUS, RUN 1 JUTA BELUM DIJALANKAN**

Tanggal smoke test: 2026-12-01 19:44–19:46 WIB (`date` laptop: `Tue Dec  1 19:44:36 SEAST 2026`).
Alat: `opini bench pg` (`cmd/opini/cmd_bench.go`, `internal/bench/pg.go`, generator `internal/bench/pggen.go`).
Perintah ini menolak DB utama (port 5433 atau host:port sama dengan `OPINI_DB_URL`, pola `checkTestDB`).

| Parameter | Nilai |
|---|---|
| Image DB uji | `pgvector/pgvector:pg17` (PostgreSQL 17.12, pgvector 0.8.7; digest sama dengan VERSIONS.md), container `opini-test-pgbench`, volume anonim di disk Docker (`E:\DockerDesktopWSL`), bukan tmpfs |
| Setelan DB uji | sama dengan `deploy/docker-compose.yml`: `shared_buffers=2GB`, `effective_cache_size=6GB`, `work_mem=48MB`, `maintenance_work_mem=512MB`, `--shm-size=2g`, `-m 6g` |
| Data | `bench.GenPost` seed 42, deterministik per indeks; 10 platform (berita 35%, X 15%, YouTube 14%, TikTok 8%, Telegram 8%, Instagram 7%, Facebook 6%, Kaskus 3%, Play Store 2%, Threads 2%); 30 topik isu dipilih Zipf; `created_at` 90 hari sebelum 2026-12-01 00:00 WIB dengan pola jam; panjang teks log-normal per platform (X ≤ 280, berita 45% artikel penuh 1.200–7.000 karakter + 55% cuplikan); slang, hashtag, mention, tautan, nama wilayah (geoparse) |
| Muat massal | N − upsert post lewat COPY, 2.000 post per transaksi (= 1 sesi sintetis, 1 run per platform). Baris dihitung dengan fungsi ingest yang sama (`NormalizeText`, `Signature`, `StoredURLs`, geoparse, `ExtractLinks`, enkripsi penulis + HMAC scope); test `TestRunPGKecil` memastikan kolom turunannya identik dengan baris dari `ingest.Upsert` |
| Jalur ingest | `ingest.Upsert` 25 item per transaksi + UPDATE hitungan run + SELECT info post, sama dengan `jobs.ingestBatch` (enqueue River tidak termasuk); dijalankan **setelah** muatan massal, jadi tabel sudah berisi |
| Ulang-upsert | post ingest yang sama dimuat ulang dengan metrik berubah (jalur UPDATE + `post_metrics` baru, run baru) |
| FTS | 50 kueri Indonesia (`bench.FTSQueries`, sintaks websearch: frasa, `or`, `-`), kueri Explorer persis (`search.ExplorerSQL()`: kartu `LIMIT 100` + `count(*)`), tanpa filter sesi/kanal, setelah `VACUUM (ANALYZE)`. Putaran 1 = dingin, putaran 2–5 = hangat |
| Klien | `opini.exe` native Windows → `127.0.0.1:<port acak>` (penerusan port Docker Desktop ke VM WSL2) |

### Hasil smoke test (N = 20.000: 15.000 massal + 5.000 ingest, ulang-upsert 1.000)

Log: `E:\opini-data\logs\m0b-pgbench-smoke-20261201-194436.log`, JSON lengkap: `...\m0b-pgbench-smoke-20261201-194436.json`.

| Fase | Post | Waktu | Throughput | Latensi per transaksi |
|---|---|---|---|---|
| Muat massal (COPY, 6 goroutine penyiap) | 15.000 | 4,95 s (4,21 s di transaksi DB) | **3.030 post/detik** | p50 561 ms, p95 589 ms (2.000 post) |
| `ingest.Upsert` (post baru) | 5.000 | 43,3 s | **115,5 post/detik** | p50 210 ms, p95 296 ms (25 item) |
| `ingest.Upsert` ulang (UPDATE) | 1.000 | 10,3 s | **97,2 post/detik** | p50 226 ms, p95 432 ms |
| ANALYZE pasca-massal / VACUUM ANALYZE akhir | | 1,2 s / 2,2 s | | |
| RTT `SELECT 1` klien → DB | 200× | | | p50 0,54 ms, p95 1,14 ms |

Throughput jalur ingest dibatasi latensi pulang-pergi, bukan CPU: satu item menjalankan sekitar 9–10 perintah SQL
(penulis, kunci scope ×2, survey_authors, posts, post_versions, post_metrics, post_links, post_regions, run_items).
Dengan RTT 0,54 ms ditambah waktu eksekusi, hasilnya sekitar 8–9 ms per item. Waktu siap baris di Go hanya sekitar
0,4 ms CPU per post.

**Ukuran (`pg_total_relation_size`, setelah VACUUM ANALYZE).** Ukuran DB 152,5 MiB untuk 20.000 post (sekitar 7,8 KiB per post).

| Tabel | Baris | Total | Heap | TOAST | Indeks |
|---|---|---|---|---|---|
| posts | 20.000 | 99,2 MiB | 33,5 MiB | 43,0 MiB | 22,7 MiB |
| post_versions | 20.000 | 14,6 MiB | 11,4 MiB | 1,3 MiB | 1,9 MiB |
| post_regions | 78.982 | 8,4 MiB | 4,1 MiB | 0 | 4,3 MiB |
| survey_authors | 12.721 | 4,8 MiB | 1,5 MiB | 0 | 3,2 MiB |
| authors_private | 11.488 | 4,5 MiB | 3,2 MiB | 0 | 1,3 MiB |
| run_items | 21.000 | 3,5 MiB | 1,5 MiB | 0 | 2,0 MiB |
| img_cache | 8.978 | 3,0 MiB | 1,6 MiB | 0 | 1,3 MiB |
| post_metrics | 13.669 | 2,2 MiB | 1,6 MiB | 0 | 0,6 MiB |
| post_links | 5.975 | 2,0 MiB | 0,8 MiB | 0 | 1,1 MiB |
| embeddings | 0 | 16 KiB | 0 | | |

Indeks terbesar: `posts_tsv_idx` (GIN FTS) 8,9 MiB, `posts_title_trgm` (GIN trigram) 5,5 MiB, `post_regions_pkey` 4,3 MiB,
`post_versions_pkey` 1,9 MiB, `posts_platform_native_id_key` 1,7 MiB, `posts_source_url_hidx`/`posts_canonical_url_hidx`
(hash) masing-masing 1,15 MiB, `posts_created_brin` < 0,1 MiB. Tidak ada indeks pgvector: `embeddings` sengaja tanpa
HNSW global (skema 00001) dan tabelnya masih kosong di M1.

**FTS Explorer (50 kueri, ms, kartu + total).**

| Kondisi | Kartu p50 / p95 | Total `count(*)` p50 / p95 | Gabungan p50 / **p95** |
|---|---|---|---|
| Dingin: putaran 1 setelah `docker restart opini-test-pgbench` (shared_buffers kosong; cache halaman OS di VM WSL2 tidak dikosongkan) | 7,5 / 13,2 | 1,7 / 7,7 | 10,0 / **22,3** |
| Hangat: putaran 2–5 setelah restart (n = 200) | 7,6 / 15,0 | 2,1 / 8,1 | 10,3 / **21,8** |
| Hangat langsung setelah muat (fase 1, n = 200) | 7,4 / 13,2 | 1,7 / 6,4 | 9,5 / 20,0 |

Kueri terlambat adalah `banjir` (6.537 hit = 33% post): dingin 110 ms, hangat 30–40 ms. `count(*)`-nya memakai **Seq Scan**
(28.120 buffer, termasuk TOAST tsvector artikel panjang), sementara kueri lain memakai bitmap GIN. `sembako murah`
(0 hit, sengaja tidak ada di korpus) selesai dalam 2–3 ms.

**Catatan untuk run 1 juta:** `count(*)` Explorer untuk kata yang sangat umum diperkirakan naik linear (Seq Scan sekitar
1,4 juta buffer). Itu angka yang perlu dilihat pertama kali. Proyeksi kasar ukuran DB dari smoke test adalah sekitar 7,5 GiB
(linear; bukan angka terukur).

### Kondisi mesin (smoke test)

| Item | Nilai |
|---|---|
| Mode daya (`powercfg /getactivescheme`) | `381b4222-f694-41f0-9685-ff5bb260df2e  (Balanced)` |
| Status AC | Terhubung (Win32_Battery BatteryStatus=2, baterai 52% sedang mengisi) |
| GPU sebelum / sesudah (`nvidia-smi --query-gpu=temperature.gpu,clocks.sm,power.draw,memory.used --format=csv`) | 47 °C, 330 MHz, 5,69 W, 2.421 MiB / 46 °C, 210 MHz, 2,43 W, 2.420 MiB (bench ini tidak memakai GPU) |
| RAM bebas host sebelum run | sekitar 2,9 GB dari 27,7 GB; agen lain sedang build bersamaan dan container demo `opini-postgres`/`opini-gpu` tetap berjalan |

### Reproduksi

```bash
# Git Bash; port acak, BUKAN 5433. Hentikan dengan `docker stop` (bukan `docker rm -f`) agar volume anonim ikut terhapus.
PORT=55432
docker run -d --rm --name opini-test-pgbench -e POSTGRES_PASSWORD=test -e POSTGRES_USER=opini -e POSTGRES_DB=opini \
  -p 127.0.0.1:$PORT:5432 --shm-size=2g -m 6g pgvector/pgvector:pg17 postgres -c shared_buffers=2GB \
  -c effective_cache_size=6GB -c work_mem=48MB -c maintenance_work_mem=512MB -c max_connections=100
DB="postgres://opini:test@127.0.0.1:$PORT/opini?sslmode=disable"
# smoke test
bin/opini.exe bench pg --db "$DB" --n 20000 --upsert 5000 --reupsert 1000 --json > E:/opini-data/logs/m0b-pgbench-smoke-<ts>.json 2>> E:/opini-data/logs/m0b-pgbench-smoke-<ts>.log
# FTS dingin
docker restart opini-test-pgbench && bin/opini.exe bench pg --db "$DB" --skip-load >> E:/opini-data/logs/m0b-pgbench-smoke-<ts>.log 2>&1
# run penuh (BELUM DIJALANKAN): default --n 1000000 --upsert 50000 --reupsert 10000; jalankan di latar belakang
bin/opini.exe bench pg --db "$DB" --json > E:/opini-data/logs/m0b-pgbench-1jt-<ts>.json 2> E:/opini-data/logs/m0b-pgbench-1jt-<ts>.log
docker stop opini-test-pgbench
```

Estimasi run 1 juta dari smoke test: muat massal sekitar 5–10 menit (950.000 post; indeks makin besar), upsert 50.000 post
sekitar 7–9 menit, ulang-upsert 10.000 sekitar 2 menit, dan disk sekitar 7,5 GiB di `E:\DockerDesktopWSL`. Sebaiknya
dijalankan saat RAM bebas di atas 5 GB, karena `shared_buffers=2GB` dan cache halaman di VM WSL2 akan terisi.

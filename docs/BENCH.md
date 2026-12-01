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

## M0b(5): Postgres 1 juta post: **DIUKUR. Ukuran dan upsert aman; FTS untuk kata umum terlalu lambat (p95 35–58 detik)**

Tanggal run 1 juta: 2026-12-01 20:05–21:22 WIB (`date` laptop: `Tue Dec  1 20:05:54 SEAST 2026` s.d. `21:22:03`).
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

### Hasil run 1 juta (N = 1.000.000: 950.000 massal + 50.000 ingest, ulang-upsert 10.000)

Parameter bawaan `opini bench pg` (`--n 1000000 --upsert 50000 --reupsert 10000 --copy-batch 2000 --workers 6 --fts-runs 5 --seed 42`).
Biner `opini.exe` dibangun ulang dari commit `b763e50` di `E:\opini-wt\pgbench\bin` (bukan `E:\Superapp\opini\bin`).
**Beda dengan smoke test:** data Postgres ada di folder Windows `E:\opini-data\tmp\pgbench` yang di-bind-mount
(`PGDATA=/var/lib/postgresql/data/pg`), bukan volume di disk VM Docker. I/O bind mount Docker Desktop lewat lapisan berbagi
file Windows↔WSL2, jadi lebih lambat daripada volume. Sebagian selisih throughput massal terhadap smoke test berasal dari sini.
Container uji `opini-test-pgbench` di port acak 45570, setelan sama (`shared_buffers=2GB`, `-m 6g`, `--shm-size=2g`).
Container dan folder data (7,2 GB) sudah dihapus setelah run.

Log (semua di `E:\opini-data\logs\`):

| File | Isi |
|---|---|
| `m0b-pgbench-1jt-20261201-200554.log` / `.json` | run penuh: muat, upsert, ukuran, FTS 5 putaran, EXPLAIN kueri terlambat |
| `m0b-pgbench-1jt-20261201-200554-dingin.log` / `.json` | `docker restart` lalu `--skip-load --fts-runs 2` (FTS dingin sungguhan) |
| `m0b-pgbench-1jt-20261201-200554-explain.log` | `EXPLAIN (ANALYZE, BUFFERS)` manual dua kueri lambat |
| `m0b-pgbench-1jt-20261201-200554-sampel.log` | sampel tiap ±30 detik: RAM bebas host, working set `vmmemWSL`, `docker stats`, ukuran folder data, GPU |
| `m0b-pgbench-1jt-20261201-200554-mesin.log` | kondisi mesin sebelum dan sesudah |

**Throughput tulis**

| Fase | Post | Waktu | Throughput | Latensi per transaksi (p50 / p95 / maks) |
|---|---|---|---|---|
| Muat massal (COPY, 6 goroutine penyiap) | 950.000 | 1.176,8 s (19 m 37 s) | **807 post/detik** | 2.292 / 3.472 / 9.924 ms (2.000 post) |
| ANALYZE pasca-massal | | 42,5 s | | |
| `ingest.Upsert` (post baru, tabel sudah 950.000) | 50.000 | 532,4 s (8 m 52 s) | **93,9 post/detik** | 242,9 / 380,4 / 3.937 ms (25 item) |
| `ingest.Upsert` ulang (UPDATE) | 10.000 | 123,8 s | **80,8 post/detik** | 264,6 / 506,1 / 1.956 ms |
| VACUUM ANALYZE akhir | | 109,5 s | | |
| RTT `SELECT 1` klien → DB | 200× | | | p50 0,55 ms, p95 1,09 ms |

Muat massal stabil di 806–850 post/detik dari awal sampai akhir (log tiap 15 detik), jadi tidak melambat saat indeks
membesar. Waktu siap baris di Go total 628 s CPU di 6 goroutine, berjalan paralel dengan COPY, sehingga penghambatnya DB
(waktu transaksi 1.176,1 s dari 1.176,8 s). Dibanding smoke test, jalur ingest hanya turun 19% (115,5 → 93,9 post/detik)
walau tabel 50× lebih besar. Penghambatnya tetap latensi pulang-pergi sekitar 10 perintah SQL per item.
Dengan 93,9 post/detik, satu worker ingest menampung sekitar 338.000 post/jam.

**Ukuran (`pg_total_relation_size`, setelah VACUUM ANALYZE).** Ukuran DB **6,04 GiB** (6.487.684.787 byte) untuk 1 juta post,
sekitar **6,3 KiB per post** (smoke test 7,8 KiB; proyeksi linear 7,5 GiB ternyata terlalu tinggi). Folder data di disk 7,2 GB
(termasuk WAL).

| Tabel | Baris | Total | Heap | TOAST | Indeks |
|---|---|---|---|---|---|
| posts | 1.000.000 | 4.325,7 MiB | 1.647,5 MiB | 2.060,7 MiB | 617,0 MiB |
| post_versions | 1.000.000 | 696,5 MiB | 569,9 MiB | 60,7 MiB | 65,7 MiB |
| post_regions | 3.930.689 | 340,6 MiB | 196,9 MiB | 0 | 143,6 MiB |
| survey_authors | 636.465 | 226,3 MiB | 76,5 MiB | 0 | 149,7 MiB |
| img_cache | 570.241 | 187,5 MiB | 103,2 MiB | 0 | 84,2 MiB |
| run_items | 1.010.000 | 161,1 MiB | 72,7 MiB | 0 | 88,4 MiB |
| post_metrics | 656.929 | 96,4 MiB | 76,2 MiB | 0 | 20,2 MiB |
| post_links | 301.224 | 85,0 MiB | 40,4 MiB | 0 | 44,6 MiB |
| authors_private | 147.111 | 56,4 MiB | 41,2 MiB | 0 | 15,2 MiB |
| collection_runs | 5.050 | 1,2 MiB | 0,8 MiB | 0 | 0,3 MiB |
| search_sessions / scope_keys | 500 / 500 | 0,2 / 0,2 MiB | | | |
| embeddings | 0 | 16 KiB | 0 | | |

Sebaran platform di `posts`: berita 349.510, X 149.758, YouTube 139.966, Telegram 80.285, TikTok 79.813, Instagram 70.165,
Facebook 60.389, Kaskus 30.042, Play Store 20.248, Threads 19.824.

Indeks terbesar (`pg_relation_size`):

| Indeks | Tabel | Metode | Ukuran |
|---|---|---|---|
| `posts_tsv_idx` (FTS) | posts | gin | 191,8 MiB |
| `post_regions_pkey` | post_regions | btree | 143,6 MiB |
| `posts_title_trgm` | posts | gin | 94,7 MiB |
| `survey_authors_hash_idx` | survey_authors | btree | 83,7 MiB |
| `posts_platform_native_id_key` | posts | btree | 82,9 MiB |
| `posts_image_hash_idx` | posts | btree | 72,3 MiB |
| `img_cache_pkey` | img_cache | btree | 67,8 MiB |
| `survey_authors_pkey` | survey_authors | btree | 66,0 MiB |
| `post_versions_pkey` | post_versions | btree | 65,7 MiB |
| `posts_platform_created_idx` | posts | btree | 39,9 MiB |
| `run_items_pkey` | run_items | btree | 39,2 MiB |
| `posts_canonical_url_hidx` / `posts_source_url_hidx` | posts | hash | 36,6 MiB masing-masing |
| `run_items_seen_idx` / `posts_collected_idx` | run_items / posts | btree | 27,2 / 26,9 MiB |
| `posts_pkey` | posts | btree | 21,9 MiB |

Tidak ada indeks pgvector karena `embeddings` sengaja tanpa HNSW global (skema 00001) dan masih kosong di M1.

**FTS Explorer (50 kueri, kartu `LIMIT 100` + `count(*)`, ms)**

| Kondisi | n | Kartu p50 / p95 | Total `count(*)` p50 / p95 | Gabungan p50 / **p95** | Maks |
|---|---|---|---|---|---|
| Dingin: putaran 1 setelah `docker restart` (shared_buffers kosong) | 50 | 222,9 / 2.834,9 | 307,1 / 43.049,5 | 815,9 / **57.498,1** | 179.139 |
| Hangat: putaran 2 setelah restart | 50 | 159,9 / 3.148,2 | 351,7 / 25.633,6 | 1.030,2 / **41.785,6** | 96.461 |
| Putaran 1 langsung setelah muat + VACUUM (tanpa restart) | 50 | 128,3 / 3.146,8 | 318,3 / 58.002,5 | 933,0 / **58.068,5** | 120.848 |
| Hangat: putaran 2–5 langsung setelah muat | 200 | 119,0 / 2.025,0 | 187,5 / 24.302,4 | 589,0 / **34.912,5** | 113.711 |

Sebaran per kueri (putaran hangat run penuh, median per kueri): 21 dari 50 kueri di bawah 0,5 s, 32 di bawah 1 s,
43 di bawah 5 s, dan **5 kueri ≥ 10 s**. Kueri dengan 0 hit (`sembako murah`) tetap 3–4 ms.

| Kueri terlambat | Hit | Gabungan dingin (restart) | Hangat (median) | Yang lambat |
|---|---|---|---|---|
| `"banjir rob"` (frasa) | 231.312 | 179,1 s | 96,5–106,9 s | `count(*)` |
| `banjir jakarta` | 118.516 | 91,3 s | 25,8–34,5 s | `count(*)` |
| `"makan bergizi gratis"` (frasa) | 65.597 | 57,5 s | 36,8–43,1 s | kartu |
| `banjir` | 325.637 | 43,2 s | 41,8–42,0 s | `count(*)` |
| `harga beras` | 138.179 | 33,6 s | 21,6–22,7 s | `count(*)` |
| `bbm subsidi` | 88.382 | 26,3 s | 7,5–7,7 s | `count(*)` |

Penyebab (dari `EXPLAIN (ANALYZE, BUFFERS)`, log `-explain.log`):

- **`count(*)` untuk kata umum memeriksa ulang `tsv` setiap baris.** `banjir` (33% post) memakai Parallel Seq Scan:
  1,45 juta buffer hit + 338.000 buffer read, 33,6 s. `"banjir rob"` memakai Bitmap Heap Scan dari GIN (90 ms),
  lalu recheck 233.599 baris di 150.823 blok heap: 43,2 s. Rata-rata `tsv` 974 byte, dan 136.731 post punya `tsv` di atas
  2 KB (artikel berita) yang disimpan di TOAST. Recheck harus men-detoast nilai itu, sehingga `posts` TOAST 2 GiB ikut dibaca
  dan tidak muat di `shared_buffers=2GB`.
- **Kartu untuk frasa salah estimasi.** `"makan bergizi gratis"` diperkirakan 425 baris padahal 65.597. Planner memilih
  Bitmap Heap Scan + top-N sort, sehingga semua 65.597 baris di-recheck (250.000 buffer, 23,9 s) hanya untuk 100 kartu.
  Kueri kata biasa (bukan frasa) memakai urutan `post_pk DESC` dan cepat (7–400 ms).
- Bind mount Windows memperlambat setiap buffer read. Di volume Docker angkanya akan lebih baik, tapi pola Seq Scan/recheck
  tetap linear terhadap jumlah hit.

**Tindak lanjut (belum dikerjakan, di luar lingkup pengukuran):**
(a) Total Explorer dibatasi, misalnya `count(*)` atas subkueri `LIMIT 10001` sehingga tampil "10.000+", atau memakai estimasi
planner untuk kata umum.
(b) Kartu frasa diarahkan ke urutan `post_pk DESC`, misalnya dengan statistik `tsv` yang lebih tinggi atau CTE yang
mengambil dari GIN tanpa recheck penuh.
(c) Pertimbangkan `tsv` tanpa kompresi/TOAST (`ALTER COLUMN tsv SET STORAGE MAIN` atau batasi `tsv` artikel ke judul +
2.000 karakter pertama).
Ukur ulang dengan `opini bench pg --skip-load` setelah perbaikan.

**RAM saat beban** (`-sampel.log`, 276 sampel):

| Fase | Working set `vmmemWSL` | Memori container (`docker stats`) | RAM bebas host (min) |
|---|---|---|---|
| Sebelum mulai | 6.410 MiB | 72 MiB | 2.304 MiB |
| Muat massal | 6.140–**7.350** MiB (puncak) | ≤ 2.227 MiB | 103 MiB |
| Upsert ingest | 5.935–6.225 MiB | ≤ 2.248 MiB | 2.318 MiB |
| Ulang-upsert | 6.015–6.022 MiB | ≤ 2.213 MiB | 2.730 MiB |
| VACUUM ANALYZE | 2.757–6.020 MiB | ≤ 2.345 MiB | 411 MiB |
| FTS 5 putaran | 4.851–5.277 MiB | ≤ **2.653 MiB** (puncak) | 3.801 MiB |
| Setelah selesai | 4.243 MiB | | 8.258 MiB |

`vmmemWSL` mencakup seluruh VM Docker, termasuk container demo `opini-postgres`/`opini-gpu` dan stack ODK yang ikut berjalan.
Kenaikan akibat bench sekitar **+0,9 GiB** di atas baseline 6,4 GiB. Pengambilan kembali memori WSL (`autoMemoryReclaim=gradual`)
menurunkan vmmem saat VACUUM. Karena data ada di bind mount, cache halaman file data berada di sisi Windows, bukan di vmmem.
RAM bebas host sempat turun ke 103 MiB saat muat massal karena proses lain di host (agen lain, Chrome, VS Code) juga
memakai RAM. Tidak ada OOM atau galat.

**Kondisi mesin (run 1 juta)**

| Item | Sebelum (20:05) | Sesudah (21:22) |
|---|---|---|
| Mode daya (`powercfg /getactivescheme`) | `381b4222-f694-41f0-9685-ff5bb260df2e  (Balanced)` | sama |
| Status AC | Terhubung (BatteryStatus=2, baterai 76%) | Terhubung (BatteryStatus=2, 100%) |
| GPU (`nvidia-smi --query-gpu=temperature.gpu,clocks.sm,power.draw,memory.used --format=csv`) | 44 °C, 210 MHz, 2,32 W, 2.695 MiB | 48 °C, 1.890 MHz, 10,43 W, 3.109 MiB |
| GPU selama run (sampel) | 46–55 °C; bench ini tidak memakai GPU, beban GPU berasal dari desktop/container demo | |
| RAM bebas host | 2.304 MiB dari 28.357 MiB; `vmmemWSL` 6.410 MiB | 8.258 MiB; `vmmemWSL` 4.243 MiB |
| Disk E: | 126 GB bebas | |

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

Dugaan dari smoke test bahwa `count(*)` untuk kata umum akan naik linear (Seq Scan sekitar 1,4 juta buffer) terbukti di run
1 juta: `banjir` membaca 1,45 juta buffer hit + 338.000 read. Lihat bagian run 1 juta di atas.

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
# Run 1 juta memakai bind mount folder Windows, bukan volume anonim. Jalankan tanpa --rm dan tambahkan:
#   mkdir -p /e/opini-data/tmp/pgbench; MSYS_NO_PATHCONV=1 docker run ... -e PGDATA=/var/lib/postgresql/data/pg \
#     -v 'E:\opini-data\tmp\pgbench:/var/lib/postgresql/data' ...   (setelan postgres sama seperti di atas)
# Setelah selesai: docker stop opini-test-pgbench && docker rm opini-test-pgbench && rm -rf /e/opini-data/tmp/pgbench
DB="postgres://opini:test@127.0.0.1:$PORT/opini?sslmode=disable"
# smoke test
bin/opini.exe bench pg --db "$DB" --n 20000 --upsert 5000 --reupsert 1000 --json > E:/opini-data/logs/m0b-pgbench-smoke-<ts>.json 2>> E:/opini-data/logs/m0b-pgbench-smoke-<ts>.log
# FTS dingin
docker restart opini-test-pgbench && bin/opini.exe bench pg --db "$DB" --skip-load >> E:/opini-data/logs/m0b-pgbench-smoke-<ts>.log 2>&1
# run penuh 1 juta: default --n 1000000 --upsert 50000 --reupsert 10000; jalankan di latar belakang (±57 menit)
bin/opini.exe bench pg --db "$DB" --json > E:/opini-data/logs/m0b-pgbench-1jt-<ts>.json 2>> E:/opini-data/logs/m0b-pgbench-1jt-<ts>.log
# FTS dingin 1 juta (±15 menit)
docker restart opini-test-pgbench && bin/opini.exe bench pg --db "$DB" --skip-load --fts-runs 2 --json > E:/opini-data/logs/m0b-pgbench-1jt-<ts>-dingin.json 2>> E:/opini-data/logs/m0b-pgbench-1jt-<ts>-dingin.log
docker stop opini-test-pgbench
```

Estimasi dari smoke test dibanding hasil nyata run 1 juta (bind mount): muat massal 5–10 menit, nyata 19 m 37 s;
upsert 50.000 post 7–9 menit, nyata 8 m 52 s; ulang-upsert 10.000 sekitar 2 menit, nyata 2 m 4 s; disk 7,5 GiB, nyata 6,04 GiB
DB dan 7,2 GB folder. Yang tidak diperkirakan adalah FTS: 5 putaran × 50 kueri butuh 16,5 menit karena kueri kata umum
berjalan puluhan detik. Run penuh total 57 menit (20:06–21:03), ditambah 15 menit FTS dingin.

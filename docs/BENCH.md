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

## M0b(2): Embedding `intfloat/multilingual-e5-small` (hugot feature-extraction): **LULUS**

Tanggal bench penuh (fase Ukur): 2026-12-01 19:51:30–19:53:16 (jam lokal `date`; log container bertanda UTC 12:51–12:53).
Smoke test n=64 sebelumnya: 19:36–19:43 (lihat subbagian smoke di bawah).

| Parameter | Nilai |
|---|---|
| Model | `intfloat/multilingual-e5-small` @ `614241f622f53c4eeff9890bdc4f31cfecc418b3`, **ONNX resmi** dari folder `onnx/` repo HF (fp32, `model.onnx` sha256 `ca456c06…6bc8665`, cocok dengan LFS HF). Tidak perlu ekspor optimum. Input `input_ids`/`attention_mask`/`token_type_ids`, output `last_hidden_state [batch, seq, 384]` |
| Lokasi | `E:\opini-data\models\onnx\multilingual-e5-small\` (`model.onnx`, `tokenizer.json`, `config.json`, `tokenizer_config.json`, `special_tokens_map.json`) |
| Pipeline | hugot `FeatureExtractionPipeline` + `WithNormalization()`: hugot melakukan **mean pooling atas attention mask** untuk keluaran rank-3, lalu normalisasi L2 (dicek di source hugot v0.9.0 `pipelines/featureExtraction.go`). Teks dipotong ke 512 token (`--max-tokens`) |
| Prefiks | post diberi `passage: `, kueri diberi `query: ` (`nlp.E5PassagePrefix`/`E5QueryPrefix`) |
| Image | `opini-gpu:bench-e5` (`sha256:3e2ed701517e…`, dari worktree `wt/e5`): hugot v0.9.0, **go-huggingface v0.4.41** (lihat temuan di bawah), ORT 1.32.0 gpu_cuda13, CUDA 13.1.2 + cuDNN 9 |
| Data | 2.000 post sintetis Indonesia (`bench.SyntheticPosts`, seed 42, sama dengan M0b(1)), rata-rata 79 karakter **sebelum** prefiks `passage: ` (+9 karakter); 10.000 post untuk run panjang; batch 64; 3 batch pemanasan tidak diukur. Sanity check (relevansi + referensi Python) dijalankan di setiap run sebelum pengukuran |
| Perintah | `docker run --rm [--gpus all] -v E:/opini-data/models:/models:ro opini-gpu:bench-e5 bench embed --device cpu\|cuda --n 2000\|10000 --batch 64 [--ort-verbose]` |
| CPU container | Docker Desktop/WSL2: 8 vCPU, thread ORT default |
| Log | bench penuh `E:\opini-data\logs\m0b-e5-ukur-20261201-195130.log` + sampling GPU 0,5 s `m0b-e5-ukur-20261201-195130-smi.csv`; smoke `m0b-e5-smoke2-20261201-194207.log` (lulus), `m0b-e5-smoke-20261201-193610.log` (gagal sebelum perbaikan tokenizer); build `m0b-e5-build2-*.log`; referensi Python `m0b-e5-pyref-*.log` |

### Hasil bench penuh (fase Ukur)

| Device | n | post/detik | p50 batch | p95 batch | VRAM puncak (total GPU) | Sanity | Catatan |
|---|---|---|---|---|---|---|---|
| CPU (CPUExecutionProvider) | 2.000 | **162,8** | 369,4 ms | 483,8 ms | 2.550 MiB (tidak memakai GPU) | lulus | 12,28 detik |
| CUDA `--ort-verbose` | 2.000 | 2.559,1 | 24,1 ms | 29,5 ms | 3.691 MiB | lulus | run pertama CUDA, log VERBOSE aktif |
| CUDA run 1 | 2.000 | 2.612,5 | 23,9 ms | 27,6 ms | 3.691 MiB | lulus | |
| CUDA run 2 | 2.000 | 2.587,6 | 24,0 ms | 29,3 ms | 3.691 MiB | lulus | |
| CUDA run 3 | 2.000 | **2.646,1** | 23,7 ms | 31,3 ms | 3.691 MiB | lulus | |
| CUDA (panjang) | 10.000 | 2.715,0 | 23,4 ms | 27,4 ms | 3.691 MiB | lulus | stabil selama 3,68 detik |

**Rasio CUDA / CPU = 2.646,1 / 162,8 ≈ 16×** (terburuk, run verbose: 2.559,1 / 162,8 ≈ 15,7×).
Embedding e5-small di CUDA sekitar 2× lebih cepat daripada encoder sentimen M0b(1) (1.307,5 post/detik), sesuai ukuran modelnya
(12 lapis × 384 dimensi vs RoBERTa-base 12 × 768). Waktu muat sesi ORT 5,9–6,7 detik per container (di luar angka throughput).

**VRAM:** total memori GPU naik dari baseline 2.544 MiB (desktop + container demo `opini-gpu` yang sedang idle) ke puncak
3.691 MiB di setiap run CUDA, jadi **proses bench e5 memakai ±1.147 MiB (≈1,1 GiB)** termasuk konteks CUDA dan arena ORT
(batch 64). Angka puncak sama di n=2.000 dan n=10.000, jadi arena tidak tumbuh selama run panjang. Di Windows/WSL2,
`nvidia-smi` tidak menampilkan memori per proses container, jadi angka ini adalah selisih memori total GPU
(sampling `nvidia-smi --query-gpu=timestamp,temperature.gpu,clocks.sm,power.draw,memory.used -lms 500`, 16–22 sampel per run CUDA).

Bukti CUDA EP (run `--ort-verbose`, log bench penuh):

```
[V:onnxruntime:, session_state.cc:1604 VerifyEachNodeIsAssignedToAnEp]  Node(s) placed on [CPUExecutionProvider]. Number of nodes: 2
[V:onnxruntime:, session_state.cc:1604 VerifyEachNodeIsAssignedToAnEp]  Node(s) placed on [CUDAExecutionProvider]. Number of nodes: 349
```

Sanity di setiap run (CPU dan 5 run CUDA): relevansi 3/3, `min cos(Go, Python) = 1,000000`, selisih cos pasangan maks
6,45e-08 (CPU) / 1,90e-05 (CUDA), deviasi ‖v‖₂ maks 6,96e-08 / 3,73e-08, dimensi 384. Semua container keluar dengan kode 0.

### Hasil smoke test (n=64, satu batch; sebelum fase Ukur)

Data smoke: 64 post pertama dari seed yang sama (rata-rata 86 karakter sebelum prefiks). Angka throughput ini bukan angka bench (satu batch, GPU belum stabil boost).

| Device | post/detik | p50 batch | p95 batch | Sanity relevansi | cos(Go, Python) min | selisih cos pasangan maks | dev ‖v‖₂ maks |
|---|---|---|---|---|---|---|---|
| CPU (8 vCPU WSL2) | 122,0 | 524,7 ms | 524,7 ms | 3/3 | 1,000000 | 6,45e-08 | 6,96e-08 |
| CUDA (`--ort-verbose`) | 867,7 | 73,8 ms | 73,8 ms | 3/3 | 1,000000 | 1,90e-05 | 3,73e-08 |
| CUDA run 1 | 1.798,9 | 35,6 ms | 35,6 ms | 3/3 | 1,000000 | 1,90e-05 | 3,73e-08 |
| CUDA run 2 | 1.934,3 | 33,1 ms | 33,1 ms | 3/3 | 1,000000 | 1,90e-05 | 3,73e-08 |

p50 = p95 karena n=64 hanya satu batch terukur. Bukti CUDA EP (`--ort-verbose`): `Node(s) placed on [CUDAExecutionProvider]. Number of nodes: 349`, `[CPUExecutionProvider]. Number of nodes: 2`.

Sanity relevansi (cosine `query:` ↔ `passage:`; relevan harus > tidak relevan), angka CPU:

| Kueri | cos relevan | cos tidak relevan |
|---|---|---|
| banjir di Jakarta | 0,8569 | 0,7767 |
| harga beras naik | 0,8781 | 0,7865 |
| keluhan layanan BPJS Kesehatan | 0,8937 | 0,7888 |

Referensi Python: `ml/e5_reference.py` (transformers 5.24.1 + torch 2.15.0+cpu, mean pooling + L2 seperti model card)
→ `internal/bench/e5ref/reference.json` (disematkan ke binari). Syarat lulus: `1 − min cos(go_i, py_i) < 1e-3` dan
selisih cosine antarpasangan < 1e-3. Cek silang ONNX di Python (onnxruntime CPU) vs torch: cos ≥ 0,9999999, jadi ONNX resmi setara bobot PyTorch.

Regresi encoder sentimen dengan image yang sama (CUDA, n=64): 1.268,2 post/detik, p50 50,5 ms, setara M0b(1).

### Temuan: tokenizer Unigram hugot v0.9.0 salah tokenisasi (diperbaiki)

Smoke pertama **gagal** sanity referensi: min cos(Go, Python) = 0,931 dan selisih cos pasangan 2,6e-02. Penyebabnya
go-huggingface v0.4.40 (versi bawaan hugot v0.9.0). Implementasi Unigram-nya memakai *longest-match* serakah, bukan
Viterbi. Akibatnya `query:` menjadi `▁quer`+`y` (id 36649, 53), padahal HF tokenizers menghasilkan `▁que`+`ry` (id 41, 1294).
go-huggingface v0.4.41 (proxy.golang.org: tag 2026-11-24, commit `df777b3e`) memakai Viterbi dan id tokennya identik dengan Python untuk 5 kalimat uji.
`deploy/Dockerfile.gpu` kini mem-pin `github.com/gomlx/go-huggingface@v0.4.41` (ARG `GOHF_VERSION`, ikut menaikkan
gomlx v0.28.39 → v0.28.40; `go vet`/build tag gpu bersih). Tokenizer BPE (RoBERTa sentimen) dan WordPiece tidak terpengaruh.
**Ini juga berlaku untuk mDeBERTa (NLI) dan XLM-R (NER)** karena keduanya memakai Unigram/SentencePiece.

### Kondisi mesin (bench penuh, 19:51)

| Item | Nilai |
|---|---|
| Mode daya (`powercfg /getactivescheme`) | `381b4222-f694-41f0-9685-ff5bb260df2e (Balanced)` |
| Status AC | Terhubung (Win32_Battery BatteryStatus=2, baterai 60% sedang diisi) |
| RAM bebas host | 3.448 MiB dari 28.357 MiB |
| Beban lain | container demo `opini-gpu` (image `dev`, idle) + `opini-postgres` + stack lain (osrm, odk) berjalan; tidak ada bench lain atau build Go besar selama pengukuran |
| GPU sebelum bench (idle) | RTX 4060 Laptop, driver 591.66, P8: 44 °C, SM 210 MHz, 2,46 W, VRAM 2.541 MiB |
| GPU selama run (maks dari sampling 0,5 s) | CPU: 45 °C / 210 MHz / 2,73 W · verbose: 55 °C / 2415 MHz / 52,5 W · run 1: 55 °C / 2505 MHz / 61,0 W · run 2: 54 °C / 2640 MHz / 66,1 W · run 3: 56 °C / 2430 MHz / 61,6 W · 10k: 58 °C / 2580 MHz / 64,9 W |
| GPU tepat setelah tiap run (temp, SM, daya, VRAM) | CPU 45 °C 210 MHz 2,43 W 2.544 MiB · verbose 48 °C 2640 MHz 36,07 W 2.544 MiB · run 1 49 °C 2640 MHz 17,59 W · run 2 49 °C 2640 MHz 23,42 W · run 3 49 °C 2655 MHz 21,05 W · 10k 58 °C 2580 MHz 60,03 W (VRAM semua 2.544 MiB setelah container keluar) |

Clock SM 2,4–2,6 GHz dan suhu ≤ 58 °C: GPU boost penuh tanpa throttling termal.

### Kondisi mesin (smoke, 19:36–19:43)

| Item | Nilai |
|---|---|
| Mode daya (`powercfg /getactivescheme`) | `381b4222-f694-41f0-9685-ff5bb260df2e (Balanced)` |
| Status AC | Terhubung (Win32_Battery BatteryStatus=2, baterai 42% sedang diisi) |
| Beban lain | container demo `opini-gpu` (image `dev`) + `opini-postgres` berjalan; agen lain menjalankan `opini-test-pgbench` |
| GPU sebelum smoke | 50 °C, SM 1170 MHz, 9,22 W, VRAM 3.246 MiB |
| GPU setelah CPU / CUDA-verbose / CUDA 1 / CUDA 2 | 49 °C 210 MHz 2,94 W 2.348 MiB · 49 °C 1140 MHz 8,59 W 2.359 MiB · 50 °C 2100 MHz 12,42 W 2.429 MiB · 52 °C 1890 MHz 11,40 W 2.357 MiB |

(`nvidia-smi --query-gpu=temperature.gpu,clocks.sm,power.draw,memory.used --format=csv` diambil tepat setelah tiap container selesai.)

### Reproduksi

```bash
# unduh ONNX resmi (revisi dipin)
REV=614241f622f53c4eeff9890bdc4f31cfecc418b3
for f in config.json model.onnx tokenizer.json tokenizer_config.json special_tokens_map.json; do
  curl -fsSL -o "E:/opini-data/models/onnx/multilingual-e5-small/$f" \
    "https://huggingface.co/intfloat/multilingual-e5-small/resolve/$REV/onnx/$f"; done
# referensi Python (opsional, sudah di-commit)
uv run --no-project --python 3.12 --with torch --with transformers --with sentencepiece \
  python -I ml/e5_reference.py --out internal/bench/e5ref/reference.json
docker build -f deploy/Dockerfile.gpu -t opini-gpu:bench-e5 .
MSYS_NO_PATHCONV=1 docker run --rm -v E:/opini-data/models:/models:ro opini-gpu:bench-e5 bench embed --device cpu --n 64 --batch 64
MSYS_NO_PATHCONV=1 docker run --rm --gpus all -v E:/opini-data/models:/models:ro opini-gpu:bench-e5 bench embed --device cuda --n 64 --batch 64 --ort-verbose
# fase Ukur (bench penuh): sampling GPU di latar, lalu run berurutan
nvidia-smi --query-gpu=timestamp,temperature.gpu,clocks.sm,power.draw,memory.used --format=csv,noheader -lms 500 > smi.csv &
MSYS_NO_PATHCONV=1 docker run --rm -v E:/opini-data/models:/models:ro opini-gpu:bench-e5 bench embed --device cpu --n 2000 --batch 64
MSYS_NO_PATHCONV=1 docker run --rm --gpus all -v E:/opini-data/models:/models:ro opini-gpu:bench-e5 bench embed --device cuda --n 2000 --batch 64 --ort-verbose
for i in 1 2 3; do MSYS_NO_PATHCONV=1 docker run --rm --gpus all -v E:/opini-data/models:/models:ro opini-gpu:bench-e5 bench embed --device cuda --n 2000 --batch 64; done
MSYS_NO_PATHCONV=1 docker run --rm --gpus all -v E:/opini-data/models:/models:ro opini-gpu:bench-e5 bench embed --device cuda --n 10000 --batch 64
kill %1
```

Jeda 5 detik antar-run. VRAM puncak per run = maks `memory.used` di antara penanda waktu `MARK start/end` di log.

`opini bench embed` keluar dengan kode ≠ 0 bila sanity gagal (relevansi, referensi, norma L2, atau dimensi ≠ 384).

## M0b(3): LLM SEA-LION lewat Ollama (klasifikasi JSON schema): **LULUS, bawaan = E2B**

Tanggal: 2026-12-01, 21:28–21:40 WIB, setelah semua bench GPU/CPU lain (e5, whisper, pgbench) selesai.
Keputusan: ADR-014. Asal model dan digest: VERSIONS.md bagian "Model LLM SEA-LION".

| Parameter | Nilai |
|---|---|
| Server | Ollama 0.40.19 native Windows (`E:\Ollama`), runner llama-server CUDA v13, `OLLAMA_MAX_LOADED_MODELS=1`, `NUM_PARALLEL=1`, `KEEP_ALIVE=2m`, `CONTEXT_LENGTH=4096`, `FLASH_ATTENTION=1`, `KV_CACHE_TYPE=q8_0` |
| Model | `sealion-e2b:q4_k_m` (Gemma-SEA-LION-v5-E2B, gemma4 4,6B, Q4_K_M) dan `sealion-9b:q4_k_m` (Qwen-SEA-LION-v5-9B, qwen35 9,2B, Q4_K_M) |
| Permintaan | `POST /api/chat`, `stream:false`, `think:false`, `format` = JSON schema `{"hasil":[{id, sentimen∈{positif,netral,negatif}, topik, opini_publik:boolean, alasan}]}` dengan `minItems=maxItems=8`, `options` = `num_ctx 4096, temperature 0, num_predict 1024`, `keep_alive` tidak dikirim (ikut server) |
| Data | 8 post per prompt dari 40 post Indonesia sintetis realistis (`bench.LLMPosts`, seed 42: opini positif/negatif/netral, berita datar, iklan/spam, urusan pribadi, slang); 2 prompt pemanasan + **20 prompt terukur** (160 post) per model |
| Validasi | `llm.ValidateClassification`: JSON ketat tanpa field asing, tepat 8 item, id 1..8 unik, sentimen dalam enum, topik 1–6 kata, alasan 1–15 kata; juga dicek tidak ada blok penalaran (`message.thinking` / `<think>`) |
| Perintah | `bin\opini.exe bench llm --model <tag> --prompts 20 --warmup 2 --posts 8 --json` (model yang sedang dimuat dilepas dulu, jadi prompt pemanasan pertama = muat dingin; di akhir model dilepas `keep_alive:0`) |
| VRAM | `nvidia-smi --query-gpu=memory.used,temperature.gpu,clocks.sm,power.draw -lms 500` selama seluruh run (termasuk muat model); RAM tersedia dari `GlobalMemoryStatusEx` tiap 0,5 s |

### Hasil

| Metrik | E2B Q4_K_M | 9B Q4_K_M |
|---|---|---|
| `ollama ps` PROCESSOR / SIZE | **100% GPU** / 1,6 GB | **100% GPU** / 5,3 GB (20 dari 20 cuplikan tiap 15 s) |
| Penempatan llama-server | 36/36 layer di GPU; CUDA0 1.417 MiB + **CUDA_Host 2.153 MiB** (embedding per-layer Gemma "E" memang di RAM host) | 34/34 layer di GPU; CUDA0 4.812 MiB + CUDA_Host 546 MiB |
| Token/detik keluaran (Σeval_count/Σeval_duration) | **90,6** | 37,4 |
| Token/detik prompt | 3.834 | 2.157 |
| Rata-rata token prompt / keluaran | 439 / 409 | 435 / 508 |
| Latensi per prompt p50 / p95 | **4,55 s / 5,27 s** | 13,63 s / 15,33 s |
| Klasifikasi/jam (post di keluaran valid ÷ waktu dinding) | **6.193** | 2.085 |
| JSON valid / sesuai skema + aturan | 100% / 100% | 100% / 100% |
| Bocor penalaran walau `think:false` / terpotong `num_predict` | 0 / 0 | 0 / 0 |
| Distribusi (160 post) | negatif 56, netral 47, positif 57; opini publik 108 | negatif 56, netral 52, positif 52; opini publik 113 |
| Waktu muat dingin (`load_duration`) / prompt pertama | 7,3 s / 11,9 s | 13,5 s / 63,4 s |
| VRAM dasar → puncak (seluruh GPU, 8.188 MiB) | 2.936 → **5.249 MiB** (+2,3 GB) | 2.912 → **7.821 MiB** (+4,9 GB; sisa ±370 MiB) |
| GPU maks: suhu / daya / clock SM | 66 °C / 66,1 W / 2.640 MHz | 70 °C / 77,4 W / 2.640 MHz |
| RAM tersedia sebelum → minimum | 8.082 → 2.135 MiB | 7.965 → 1.329 MiB |
| Log | `m0b-llm-e2b-20261201-213208.{json,log,kondisi-*.txt}` | `m0b-llm-9b-20261201-213421.{json,log,ps.txt,kondisi-*.txt}` |

**Kesimpulan.** Keduanya muat 100% di GPU dan 100% keluarannya valid skema, jadi Q4_K_S/IQ4_XS tidak perlu dicoba.
Namun 9B menghabiskan VRAM sampai 7,8 dari 8,2 GB. Itu di atas anggaran 6,5–7 GB (PROMPT §1) dan menyisakan kurang dari
500 MB, padahal aturan §3 minta cadangan "kebutuhan + 500 MB". 9B juga sekitar 3× lebih lambat (2.085 vs 6.193 klasifikasi/jam). Bawaan:
**E2B** (`OPINI_LLM_MODEL=sealion-e2b:q4_k_m`). 9B tetap bisa dipilih manual untuk sampel kecil bila desktop sedang ringan.

### Catatan jujur

- **Muat pertama setelah model baru dibuat sangat lambat:** smoke test E2B pertama (21:28) butuh 103 s untuk
  `llama-server started` dan 206 s untuk prompt pertama. Prompt eval-nya hanya 5,4 token/detik, sedangkan run berikutnya
  4.400 token/detik. Pada saat itu RAM tersedia hanya ±1,4–7 GB (pgbench baru selesai), log Ollama mencatat
  "GPU discovery watchdog timed out", dan "disabling mmap ... windows_cuda" (file GGUF dibaca penuh ke RAM). Run resmi
  sesudahnya memuat dalam 7,3 s (E2B) dan 13,5 s (9B). Prompt pertama 9B tetap lambat (prompt eval 11,6 token/detik, 37 s).
  Pemanasan sekali setelah muat dianjurkan sebelum batch.
- **"100% GPU" E2B bukan berarti nol RAM:** 2,1 GB embedding per-layer Gemma-E2B sengaja ditaruh di RAM host
  (CUDA_Host), dan `ollama ps` tidak menghitungnya (SIZE 1,6 GB).
- **RAM tersedia turun ke 1,3–2,1 GB selama run.** Penurunan ini tidak seluruhnya dari Ollama karena workflow lain
  (penggabungan/build Go) dan aplikasi desktop berjalan bersamaan. Working set llama-server E2B ±3 GB (smoke test).
- VRAM dasar ±2,9 GB dipakai desktop dan aplikasi lain (Chrome, Docker Desktop, dsb.), bukan opini-gpu yang sedang idle.
  Puncak VRAM adalah angka seluruh GPU.
- Mutu klasifikasi **belum** diukur terhadap label emas. Angka di atas hanya mengukur kecepatan dan kepatuhan format.
  Distribusi sentimen kedua model mirip pada post yang sama. Evaluasi akurasi butuh set beranotasi (M2+).
- Mode daya Balanced, AC terhubung (baterai 100%). GPU idle sebelum run: P5 495 MHz 48 °C (E2B), P3 1.890 MHz 54 °C (9B).
  Setelah run model dilepas (`ollama ps` kosong, VRAM kembali 1,8–3,3 GB).

## M0b(4): whisper-server CUDA, 3 klip Indonesia × 3 model

Tanggal: 2026-12-01 19:56–19:58 (jam laptop, `date`: `Tue Dec  1 19:56:06 SEAST 2026`). Diukur berurutan; tidak ada bench
atau build Go lain yang berjalan. Container `opini-gpu` (image `opini-gpu:dev`, demo) tetap hidup dan diam selama pengukuran.

| Parameter | Nilai |
|---|---|
| Biner | whisper.cpp **v1.9.2** rilis resmi, aset `whisper-cublas-12.4.0-bin-x64.zip` (rilis terbaru yang memuat aset Windows CUDA; v1.9.3–v1.9.6 hanya berisi source). Runtime CUDA 12.4 dibundel (cudart64_12/cublas64_12), jalan di driver 591.66 (CUDA 13.1). sha256 di VERSIONS.md |
| Model | `ggml-large-v3-turbo-q5_0.bin` (573 MB di CUDA0), `ggml-large-v3-turbo-q8_0.bin` (874 MB), `ggml-small.bin` (f16, 487 MB); HF `ggerganov/whisper.cpp` @ `5359861c739e955e79d9a303bcbc70fb988958b1` |
| Server | `whisper-server.exe -m <model> -l id --host 127.0.0.1 --port <acak>`: semua layer di GPU (`use gpu = 1`, whisper.cpp tidak punya opsi `-ngl` parsial), 4 thread, flash-attn on, greedy best-of 2, tanpa VAD |
| Permintaan | `POST /inference` multipart `file`, `temperature=0.0`, `temperature_inc=0.0`, `response_format=json`, `language=id`; berurutan, 1 permintaan pemanasan (klip 1) tidak diukur, lalu 3 putaran × 3 klip |
| Kelipatan real-time | detik audio (header WAV) / detik dinding permintaan HTTP (termasuk upload + decode WAV) |
| Waktu muat | `Start-Process whisper-server` → `GET /health` = 200 (proses + init CUDA + muat model), polling 100 ms |
| VRAM | `nvidia-smi --query-gpu=timestamp,memory.used -lms 500` sejak 2 s sebelum server dinyalakan sampai 2 s setelah dimatikan. Baseline = minimum 3 sampel pertama (desktop + `opini-gpu` diam). Per-proses tidak tersedia (WDDM: `used_gpu_memory` = N/A) |

### Hasil

Kelipatan real-time per klip = median 3 putaran (rentang min–maks dalam kurung). "Total" = 765 s audio / total detik dinding.

| Model | Muat | Pemanasan | klip1 CNN 90 s | klip2 KOMPASTV 60 s | klip3 Metro TV 105 s | **Total** | VRAM baseline → puncak | Δ whisper |
|---|---|---|---|---|---|---|---|---|
| large-v3-turbo q5_0 | 3,35 s (pertama) / 1,15 s (ulang) | 2,78 s | 41,9× (38,5–44,0) | 37,3× (36,0–42,1) | 35,2× (33,6–47,7) | **39,1×** (765 s / 19,55 s) | 2.555 → 3.619 MiB | +1.064 MiB |
| large-v3-turbo q8_0 | 1,17 s | 1,55 s | 42,9× (42,2–44,1) | 36,3× (36,1–37,1) | 35,5× (35,3–36,3) | **38,2×** (765 s / 20,03 s) | 2.575 → 3.776 MiB | +1.201 MiB |
| small (f16) | 1,06 s | 2,54 s | 26,8× (26,4–27,4) | 25,8× (25,0–26,1) | 23,8× (23,5–24,1) | **25,2×** (765 s / 30,32 s) | 2.581 → 3.451 MiB | +870 MiB |

Ulangan turbo q5_0 (1 putaran, 19:58): 44,0× / 39,2× / 36,2×, total 39,4×, VRAM 2.614 → 3.521 MiB (+907 MiB).
Transkrip identik di ketiga putaran untuk tiap model (temperature 0, deterministik).

Kesimpulan:

- **turbo q5_0 dan q8_0 sama cepat** (≈ 38–39× real-time; 1 jam audio ≈ 1,5 menit) dengan kualitas hampir sama; q8_0 sedikit
  lebih baik ("menuturkan", "sebagai pihak yang berwenang", "Silva Nur") dengan biaya +150 MiB VRAM.
- **small lebih lambat** (25×) karena decoder 12 layer vs 4 layer di turbo, dan kualitasnya jelas lebih buruk (lihat contoh). Tidak dipakai.
- **VRAM gabungan aman:** puncak total GPU tertinggi 3.776 MiB (turbo q8_0 + `opini-gpu` diam + desktop), jauh di bawah batas
  7 GB (7.168 MiB); sisa ≈ 3,4 GB. whisper-server sendiri menambah 0,9–1,2 GB. Puncak `opini-gpu` saat sedang inferensi
  tidak diukur di sini (container diam), jadi sisa itu adalah ruang untuk beban `opini-gpu`.
- Variasi antar-putaran (mis. q5_0 klip3 33,6–47,7×) sejalan dengan clock GPU yang naik-turun di mode daya Balanced; median dipakai.
- Rekomendasi M0b: **turbo q5_0** sebagai default (VRAM terkecil di antara turbo), q8_0 bila kualitas nama diri lebih penting.

### Contoh transkrip (2 kalimat per klip, untuk penilaian kasar)

Pemisah segmen `\n` dari whisper-server digabung kembali; selain itu apa adanya. *Miring* = salah dengar.

| Klip | turbo q5_0 | turbo q8_0 | small |
|---|---|---|---|
| klip1 CNN (narasi berita) | Apa penyebab bencana banjir *dasyat* ini terjadi? Kita simak laporan khas redaksi. | sama persis dengan q5_0 | apa *penyibat pencana* banjir *dasyat* ini terjadi, kita simak *laporen hasi* redaksi. |
| klip1, kalimat nama diri | … usai banjir *menunturkan* banyak warga yang terjebak di rumah mereka. … Kecamatan Batangboru, Kabupaten Tapanuli Selatan, Sumatera Utara | … usai banjir menuturkan banyak warga yang terjebak di rumah mereka. … (sama) | … di lokasi *Usai Banjir Menuturkan* … *Bukal bupat yang tapang di selatan* Sumatra Utara |
| klip2 KOMPASTV (dialog) | Ya betul karena sudah sangat jelas kan pada tanggal 3 Oktober sebelum saya dilantik pertemuan mana mereka merancang *mencaci makin* saya bahkan akan membunuh saya. Nah itu kan sudah jelas. | sama persis dengan q5_0 | Ya betul karena sudah sangat jelas kan pada tanggal 3 Oktober sebelum saya *di Lantik*, pertemuan mana mereka merancang *mencaci makin* saya bahkan akan membunuh saya. Nah itu kan sudah jelas. (lanjutannya: *penyedik*, *intelligent*, *bergalan*) |
| klip3 Metro TV (dialog studio) | Menteri Pendidikan Dasar dan Menengah Abdul *Mukti* menyebut kasus dugaan perundungan yang mengakibatkan meninggalnya Silva peristiwanya terjadi di luar lingkungan sekolah sehingga proses penanganan kasusnya harus mengikuti ketentuan hukum yang berlaku (tanpa tanda titik; lanjutannya: *penganaiayaan perencana*, *korban siwa*, *sepertinya yang berwenang*) | idem q5_0 (lanjutannya: *penganayayaan perencana*, "sebagai pihak yang berwenang" benar, "Silva Nur *Intanya* Putri") | Menteri *Pedidikan* Dasar dan Menengah Abdul *Muhti* menyebut kasus *dukaan perlindungan* yang mengakibatkan meninggalnya silva. Peristiwanya terjadi di luar lingkungan sekolah. (lanjutannya: *ke Polada*, *berenang*, *termajah*) |

Penilaian kasar: turbo (q5_0/q8_0) layak untuk teks yang dicari/diklasifikasi; salah dengar terbatas pada ejaan dan nama
diri. small membuat salah makna ("perundungan" → *perlindungan*, "berwenang" → *berenang*) sehingga tidak cocok.
Catatan: `text` JSON whisper-server kadang memotong segmen di tengah kata ("Bat\nangboru"), jadi hitungan kata sedikit berlebih;
untuk pipeline nanti gabungkan segmen sebelum dipakai.

### Bukti CUDA aktif (log server, mis. `m0b-whisper-server-ggml-large-v3-turbo-q8_0-20261201-195648.log.err`)

```
ggml_cuda_init: found 1 CUDA devices (Total VRAM: 8187 MiB):
  Device 0: NVIDIA GeForce RTX 4060 Laptop GPU, compute capability 8.9, VMM: yes, VRAM: 8187 MiB
load_backend: loaded CUDA backend from E:\opini-data\tools\whisper\v1.9.2\cublas-12.4.0\Release\ggml-cuda.dll
whisper_init_with_params_no_state: use gpu    = 1
whisper_init_with_params_no_state: flash attn = 1
whisper_model_load: n_text_layer  = 4
whisper_model_load:        CUDA0 total size =   873.62 MB
whisper_backend_init_gpu: using CUDA0 backend
```

`CUDA0 total size`: q5_0 573,45 MB, q8_0 873,62 MB, small 487,01 MB (`n_text_layer` = 12).

### Kondisi mesin

Mode daya `381b4222-f694-41f0-9685-ff5bb260df2e (Balanced)` dan AC (BatteryStatus=2, baterai 65 → 68%) di semua run.
RAM bebas sebelum mulai ≈ 3,5 GiB dari 27,7 GiB.

| Run (log) | GPU sebelum (suhu / SM / daya / VRAM) | GPU sesudah, server masih hidup |
|---|---|---|
| turbo q5_0 3 putaran (`…-q5_0-20261201-195611`) | 44 °C / 210 MHz / 2,18 W / 2.555 MiB | 56 °C / 2640 MHz / 45,00 W / 3.482 MiB |
| turbo q8_0 3 putaran (`…-q8_0-20261201-195648`) | 51 °C / 1890 MHz / 8,62 W / 2.575 MiB | 56 °C / 2640 MHz / 38,62 W / 3.774 MiB |
| small 3 putaran (`…-small-20261201-195718`) | 51 °C / 375 MHz / 6,01 W / 2.581 MiB | 53 °C / 2145 MHz / 24,84 W / 3.448 MiB |
| turbo q5_0 ulang 1 putaran (`…-q5_0-20261201-195810`) | 48 °C / 210 MHz / 2,32 W / 2.617 MiB | 52 °C / 2640 MHz / 38,50 W / 3.517 MiB |

Setelah semua run: whisper-server dan sampler nvidia-smi sudah berhenti, VRAM kembali 2.611 MiB, server demo 8080 tetap 200.

Log mentah di `E:\opini-data\logs\`: `m0b-whisper-bench-<model>-<stamp>.log` (kondisi mesin, port, `load_sec`, JSON hasil +
transkrip, ringkasan VRAM), `m0b-whisper-server-<model>-<stamp>.log.err` (log whisper-server),
`m0b-whisper-vram-<model>-<stamp>.csv` (sampel VRAM 0,5 s).

Smoke test sebelumnya (19:44, port 8178, 1 klip, 1 putaran turbo q5_0): 44,9×, log `m0b-whisper-bench-ggml-large-v3-turbo-q5_0-20261201-194427.log`.

### Klip uji (hanya lokal, tidak di-commit)

Diunduh audio-saja dengan yt-dlp 2026.11.23 (`--download-sections`), dikonversi `ffmpeg -ar 16000 -ac 1 -c:a pcm_s16le`
ke `E:\opini-data\tmp\whisper-clips\`.

| Berkas | Sumber | Rentang | sha256 WAV |
|---|---|---|---|
| `klip1-cnn.wav` | CNN Indonesia, "Bencana Banjir di Utara Sumatra, Apa Penyebabnya?" https://www.youtube.com/watch?v=5QaJuQNwUqk | 00:00:20–00:01:50 (90 s, narasi berita) | `479bb244cd58838b624c9e0a43bd5b950225ce3f7896aa3ad8bdf178a9a7c55f` |
| `klip2-kompastv.wav` | KOMPASTV, "Prabowo Ngaku Jadi Target Pembunuhan, Ini Analisis Mantan Kepala BAIS TNI-Pengamat" https://www.youtube.com/watch?v=rx-jyVhZtNY | 00:02:00–00:03:00 (60 s, dialog) | `62051fb8e3f94c3e67388ddecfe49302e589d6fd2d0cba05d1df4f5f08b6e2e1` |
| `klip3-metrotv.wav` | METRO TV, "[FULL] Dialog - Usut Tragedi Perundungan yang Renggut Nyawa Silva [Metro Hari Ini]" https://www.youtube.com/watch?v=4dLljdA3apA | 00:02:00–00:03:45 (105 s, dialog studio + liputan) | `9d3aca4ef6839b2c449b785fc77c047c35eacc441f5647f7c0dd8bcfa5241fc7` |

Klip 3 awalnya TVRI (https://www.youtube.com/watch?v=wVaF2YjMzsM, siaran 54 menit), tetapi `--download-sections` macet > 5 menit; diganti video Metro TV yang lebih pendek: audio penuh diunduh lalu dipotong lokal (`ffmpeg -ss 120 -t 105`).

Perintah unduh klip (Git Bash, contoh klip 1):

```bash
yt-dlp --no-cache-dir -f bestaudio --download-sections "*00:00:20-00:01:50" --force-keyframes-at-cuts \
  -o "klip1-cnn-raw.%(ext)s" "https://www.youtube.com/watch?v=5QaJuQNwUqk"
ffmpeg -nostdin -y -i klip1-cnn-raw.webm -ar 16000 -ac 1 -c:a pcm_s16le klip1-cnn.wav
```

### Reproduksi

```powershell
# port acak, unduh + cek sha256 biner/model bila belum ada, catat kondisi mesin, waktu muat dan VRAM (0,5 s)
$env:WHISPER_RUNS='3'
foreach ($m in 'ggml-large-v3-turbo-q5_0.bin','ggml-large-v3-turbo-q8_0.bin','ggml-small.bin') {
    $env:WHISPER_MODEL=$m; .\tasks.ps1 bench-whisper
}
$env:WHISPER_LIMIT='1'; $env:WHISPER_RUNS='1'; .\tasks.ps1 bench-whisper   # smoke test 1 klip
```

`bench-whisper` memakai `bin\opini.exe bench whisper --server http://127.0.0.1:<port> --clips E:\opini-data\tmp\whisper-clips --runs 3 --transcript --json`
(build worktree `wt/whisper` @ `83fab0d`).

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

**Tindak lanjut** (usulan saat pengukuran; (a) dan (b) sudah dikerjakan, (c) tidak diperlukan; lihat "M0b(5) — perbaikan FTS" di bawah dan ADR-015):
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

### M0b(5) — perbaikan FTS: **LULUS. p95 kartu + total 0,12 s hangat dan 1,61 s dingin (target ≤ 2 s / ≤ 5 s)**

Tanggal: 2026-12-01 22:58–23:37 WIB. Branch `wt/fts` (dari main `945092f`), keputusan di ADR-015.

**Perubahan** (`internal/search/pages.go`, tanpa perubahan skema/migrasi):

1. **Total dibatasi** (usulan a): `SELECT count(*) FROM (SELECT 1 … LIMIT 10001) s`. Di atas 10.000 UI menulis
   "lebih dari 10.000 hasil"; 10.000 ke bawah angkanya persis. Bila hitungan gagal, UI menulis "Jumlah hasil tidak
   tersedia", bukan "0 hasil" seperti sebelumnya. Estimasi planner tidak dipakai karena estimasi frasa bisa meleset
   150× (425 vs 65.597) dan angkanya tidak jujur.
2. **Kartu lewat probe `post_pk DESC`** (usulan b): kueri kartu lebih dulu memeriksa 10.000 post terbaru setelah
   kursor keyset (`posts_pkey` mundur) dan berhenti begitu 100 kartu cocok. Bila probe mendapat 100 baris, itulah 100
   hasil teratas, karena semua post di luar jendela punya `post_pk` lebih kecil. Bila tidak, kueri lama dijalankan
   (One-Time Filter, satu kueri SQL). Kolom kartu diambil dengan `post_pk = ANY(ARRAY(…))`. Dengan `IN (subkueri)`
   planner bisa memilih Merge Semi Join yang memindai `posts_pkey` sampai hasil terlama.
3. **Rencana khusus selalu**: kueri Explorer dijalankan dengan `pgx.QueryExecModeExec` (statement tanpa nama).
   Dengan statement ter-cache, PostgreSQL boleh beralih ke rencana generik setelah 5 eksekusi, dan untuk bentuk
   `$3 = '' OR tsv @@ …` + LIMIT rencana generik bisa memindai seluruh tabel. `opini bench pg` memakai mode yang sama
   (`PGParams.ExecMode`).
4. Usulan (c), `tsv` `STORAGE MAIN` atau memangkas `tsv` artikel, **tidak dikerjakan**. Target sudah tercapai tanpa
   perubahan skema. `SET STORAGE` hanya berlaku untuk baris baru. Menerapkannya ke 1 juta post butuh penulisan ulang
   tabel 4,3 GiB + seluruh indeks di bawah kunci ACCESS EXCLUSIVE, dan memangkas `tsv` mengubah hasil pencarian.

**Cara ukur (adil, data sama).** Container uji `opini-test-fts` (port acak 54290, setelan sama dengan run 1 juta:
`shared_buffers=2GB`, `-m 6g`, `--shm-size=2g`). Data ada di **volume Docker anonim** di disk VM WSL2
(`--mount type=volume,dst=/var/lib/postgresql/data`), bukan bind mount folder Windows seperti run M0b(5) di atas.
Volume anonim dipakai, bukan volume bernama, agar terhapus bersama container lewat `docker rm -v` tanpa
`docker volume rm` (CLAUDE.md §8). Jenis penyimpanannya sama dengan volume bernama.

1. Muat sekali dengan biner kode lama (`945092f`, `bin\opini-old.exe`): `bench pg --fts-runs 1`, parameter bawaan
   (N 1.000.000, seed 42; data identik dengan run di atas, hit per kueri sama persis).
2. Ukur kode lama, lalu kode baru, dengan protokol sama (`ukur.sh`): `docker restart opini-test-fts`, kosongkan
   cache halaman VM (`docker run --rm --privileged … sh -c 'sync; echo 3 > /proc/sys/vm/drop_caches'`), lalu
   `bench pg --skip-load --fts-runs 5`. Putaran 1 = dingin (shared_buffers dan cache OS kosong), putaran 2–5 = hangat.
   Run bind mount di atas tidak mengosongkan cache halaman Windows, jadi "dingin" versi ini lebih ketat.

| Fase muat (volume, kode lama) | Nilai | Run bind mount (di atas) |
|---|---|---|
| Muat massal 950.000 post (COPY) | 550,5 s, **1.726 post/detik** | 1.176,8 s, 807 post/detik |
| `ingest.Upsert` 50.000 post | 923,2 s, 54,2 post/detik | 532,4 s, 93,9 post/detik |
| Ulang-upsert 10.000 | 191,1 s, 52,3 post/detik | 123,8 s, 80,8 post/detik |
| Ukuran DB | 6.488.946.355 byte (6,04 GiB), folder data 7,1 GB | 6,04 GiB, 7,2 GB |

Muat massal 2,1× lebih cepat di volume. Upsert lebih lambat, kemungkinan karena `go test ./...` agen ini
(container uji lain) berjalan bersamaan selama fase upsert. Fase itu tidak dipakai untuk kesimpulan FTS.

**FTS Explorer, 50 kueri, kartu `LIMIT 100` + total (ms)**

| Kode | Kondisi | n | Kartu p50 / p95 | Total p50 / p95 | Gabungan p50 / **p95** | Maks |
|---|---|---|---|---|---|---|
| Lama (`count(*)` penuh) | dingin (restart + drop_caches) | 50 | 94,4 / 674,5 | 85,7 / 2.525,0 | 334,0 / **6.497,3** | 14.708,8 |
| Lama | hangat (putaran 2–5) | 200 | 44,3 / 505,5 | 75,4 / 896,6 | 226,4 / **2.525,2** | 4.656,4 |
| **Baru** | dingin (restart + drop_caches) | 50 | 43,8 / 344,9 | 672,3 / 1.341,0 | 770,0 / **1.607,4** | 2.785,7 |
| **Baru** | hangat (putaran 2–5) | 200 | 21,5 / 51,4 | 30,3 / 106,1 | 55,5 / **118,7** | 410,3 |
| Lama, putaran 1 langsung setelah muat (tanpa restart) | | 50 | | | p95 6.016 (gabungan `banjir` 23.434) | |

Hangat: 44 dari 50 kueri < 100 ms (lama: 6), semuanya < 500 ms (lama: 43). Kode baru menulis total "lebih dari
10.000" untuk 47 dari 50 kueri. Tiga kueri tetap angka persis: `timnas` 9.644, `air bersih pdam` 6.851, dan
`sembako murah` 0.

| Kueri | Hit sebenarnya | Lama dingin / hangat (median) | Baru dingin / hangat (median) | Total baru |
|---|---|---|---|---|
| `banjir` | 325.637 | 14.709 / 3.477 | 771 / 272 | lebih dari 10.000 |
| `"banjir rob"` | 231.312 | 6.497 / 3.358 | 382 / 180 | lebih dari 10.000 |
| `"makan bergizi gratis"` | 65.597 | 6.514 / 3.191 (kartu 6.001 dingin) | 1.439 / 100 (kartu 98 dingin) | lebih dari 10.000 |
| `banjir jakarta` | 118.516 | 2.573 / 947 | 817 / 107 | lebih dari 10.000 |
| `harga beras` | 138.179 | 1.767 / 779 | 231 / 107 | lebih dari 10.000 |
| `ppn 12 persen` | 38.644 | 1.189 / 1.032 | 1.317 / 57 | lebih dari 10.000 |
| `"ibu kota nusantara"` | 17.258 | 753 / 460 | 2.786 / 128 | lebih dari 10.000 |
| `pesangon buruh` | 21.987 | 280 / 224 | 2.680 / 50 | lebih dari 10.000 |
| `sembako murah` | 0 | 6 / 8 | 33 / 30 | 0 |

Catatan jujur:
- **Beberapa kueri menengah lebih lambat saat dingin** (`pesangon buruh` 0,28 → 2,68 s, `"ibu kota nusantara"`
  0,75 → 2,79 s). Rencananya sama dengan kueri lama (Bitmap Heap Scan dari GIN, kini berhenti di 10.001 baris).
  Di run lama, kueri ke-13 ini mendapat heap yang sudah di-cache oleh Seq Scan `banjir`/`harga beras` sebelumnya.
  Di run baru tidak ada kueri yang memindai seluruh tabel, sehingga kueri menengah membaca blok heap acak dari disk.
  Diuji manual pada cache hangat: `count(*)` penuh lama untuk `pesangon buruh` 2.348 ms (6.741 blok dibaca),
  total terbatas baru 44 ms. Jadi lebih lambatnya akibat urutan cache di bench, bukan rencana yang lebih buruk.
  Semua kueri tetap di bawah target 5 s dingin.
- Kueri tanpa hit sedikit lebih lambat (6 → 30 ms) karena probe memeriksa 10.000 post terbaru sebelum cabang kedua.
- Uji manual dengan filter (cache hangat, `psql \bind` = rencana khusus): `banjir` + kanal Kaskus 70 ms, `banjir`
  dengan kursor keyset di tengah tabel 192 ms, `"makan bergizi gratis"` + Threads 191 ms, `karhutla` + Play Store +
  kursor 831 ms, tanpa kata kunci 42 ms. Total `langka` + Kaskus 546 ms (5.716, persis), tanpa kata kunci 6 ms
  ("lebih dari 10.000").
- Waktu migrasi: tidak ada migrasi (tidak ada perubahan skema).

**Semantik dan regresi.** `TestExplorerFTSIntegration` (`internal/search/explorer_fts_test.go`, 12.000 post, lebih
besar dari jendela probe) membandingkan 600 kombinasi kueri × kanal × sesi × kursor (termasuk di sekitar batas jendela) ×
limit. Kartu baru identik dengan kueri lama, dan total baru = min(total lama, 10.001). Test regresi yang terbukti
gagal di kode lama (worktree sementara dari `945092f`, sudah dihapus): total `berita` 12.000 harus tampil
"lebih dari 10.000 hasil" (lama: "12.000 hasil"). Kartu frasa `"makan bergizi gratis"` (2.000 hit, estimasi
planner ±55) harus memeriksa ≤ 1.500 baris `posts` (lama: Seq Scan 12.000 baris, baru: 695). Total gagal dihitung
harus tampil "Jumlah hasil tidak tersedia" (`internal/web/views/explorer_test.go`; lama: " hasil"/"0 hasil").

**Kondisi mesin (23:37):** mode daya Balanced (`381b4222-…`), AC terhubung (BatteryStatus=2, 96%), GPU 55 °C 1.890 MHz
10,7 W 2.639 MiB (bench tidak memakai GPU; beban dari desktop/container demo), RAM bebas host 2,7 GB dari 27,7 GB,
memori container uji 2,66 GiB dari 6 GiB. Container demo (`opini-postgres`, `opini-gpu`, ODK) tetap berjalan.

Log (`E:\opini-data\logs\`): `m0b5-fts-muat-20261201-225801.{log,json}` (muat + FTS 1 putaran, kode lama),
`m0b5-fts-lama-20261201-225801.{log,json}` dan `m0b5-fts-baru-20261201-225801.{log,json}` (protokol dingin + 4 hangat).
Container `opini-test-fts` dan volumenya sudah dihapus (`docker rm -f -v`).

```bash
# reproduksi (Git Bash): muat sekali dengan biner lama, lalu ukur lama/baru dengan protokol sama
MSYS_NO_PATHCONV=1 docker run -d --name opini-test-fts -e POSTGRES_PASSWORD=test -e POSTGRES_USER=opini -e POSTGRES_DB=opini \
  -p 127.0.0.1:$PORT:5432 --shm-size=2g -m 6g --mount type=volume,dst=/var/lib/postgresql/data pgvector/pgvector:pg17 \
  postgres -c shared_buffers=2GB -c effective_cache_size=6GB -c work_mem=48MB -c maintenance_work_mem=512MB -c max_connections=100
bin/opini-old.exe bench pg --db "$DB" --fts-runs 1 --json > muat.json
for BIN in bin/opini-old.exe bin/opini-new.exe; do
  docker restart opini-test-fts
  MSYS_NO_PATHCONV=1 docker run --rm --name opini-test-dropcache --privileged pgvector/pgvector:pg17 sh -c 'sync; echo 3 > /proc/sys/vm/drop_caches'
  $BIN bench pg --db "$DB" --skip-load --fts-runs 5 --json > $(basename $BIN .exe).json
done
docker rm -f -v opini-test-fts
```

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

## M0b(6): Puncak RAM saat scraping + enrich bersamaan: **DIUKUR. Puncak gabungan 4,3 GiB (+0,6 GiB di atas baseline); RAM bebas host minimal 3,3 GiB**

Tanggal: 2026-12-01 21:48:20–21:55:05 WIB (`date` laptop: `Tue Dec  1 21:48:13 SEAST 2026`). Beban dibuat 21:48:41.
Alat baru: `opini bench ram` (sampler), `opini bench ram-ringkas` (tabel), `opini bench beban` (pembangkit beban);
kode di `cmd/opini/cmd_bench_beban.go`, `internal/bench/ram*.go`, `internal/bench/beban.go` (unit test `ram_test.go`, `beban_test.go`).

| Parameter | Nilai |
|---|---|
| Instans uji | `opini.exe serve --with-worker --listen 127.0.0.1:49697` (biner worktree `wt/beban`, PID 42696), `OPINI_DATA=E:\opini-data\tmp\beban\data` dengan `secrets\opini.env` uji (URL DB uji + `OPINI_INSTANCE_KEY` acak, bukan secrets produksi). Worker River in-process: collect 6, collect_riset 2, ingest 2, enrich_article 8, thumbs 8, linkresolve 4 (`jobs.DefaultQueues`) |
| DB uji | container `opini-test-beban` (`pgvector/pgvector:pg17`, port 49696, volume anonim), setelan sama dengan `deploy/docker-compose.yml` (`shared_buffers=2GB`, `effective_cache_size=6GB`, `work_mem=48MB`, `maintenance_work_mem=512MB`, `--shm-size=2g`, `-m 6g`) |
| Sentimen GPU | container `opini-test-gpu` (image `opini-gpu:dev` `654a557fe8c6`, `--gpus all`, `--memory 4g`, `worker --queues gpu`) ke DB uji lewat `host.docker.internal:49696`; siap 13 s (sesi ORT CUDA 6,6 s). Container demo `opini-gpu` dan `opini-postgres` tetap berjalan, tidak disentuh |
| Beban | `opini bench beban --burst 4`: 4 sesi NYATA dibuat sekaligus lewat HTTP (login → `POST /api/search` JSON → SSE `/api/search/{id}/stream` dibaca sampai event `done`), kanal berita + YouTube: Cepat 7 hari "banjir Jakarta", Cepat 24 jam "harga beras", Cepat 7 hari "makan bergizi gratis", **Riset 7 hari "judi online"** |
| Sampling | `opini bench ram` tiap **2 s** (204 sampel): working set + private bytes + % CPU per proses lewat `NtQuerySystemInformation(SystemProcessInformation)` (tanpa hak admin, ikut membaca `vmmemWSL`), RAM bebas (`GlobalMemoryStatusEx`), `docker stats` container `opini-test-*`/`opini-postgres`/`opini-gpu`, `nvidia-smi` |
| Seri | `tree:uji` = `opini.exe` uji + semua turunannya (`yt-dlp.exe` + `python.exe`); `name:vmmemWSL` = VM WSL2 Docker seluruhnya (termasuk container demo dan stack ODK); `name:com.docker.backend.exe`; `name:opini.exe` = SEMUA proses opini.exe (demo 65 MiB, sampler, pembangkit beban, dan opini.exe agen lain), jadi bukan angka instans |
| Versi | yt-dlp 2026.11.23 (VERSIONS.md), gnews/portal/gdelt collector dari `main` b29daad. Tidak ada model atau biner baru |
| Log | `E:\opini-data\logs\m0b-beban6-20261201-214813-{ram.csv,ram.log,beban.log,beban.json,antrean.csv,ringkas.md,mesin-sebelum.log,mesin-sesudah.log}`, log server `m0b-beban-serve-20261201-214743.err.log` (stdout kosong) |

### Hasil sesi

| Sesi | Mode | Item pertama (SSE) | `done` | Item |
|---|---|---|---|---|
| banjir Jakarta | Cepat 7 hari | 0,9 s | 82 s | 206 |
| harga beras | Cepat 24 jam | 3,5 s | 97 s | 147 |
| makan bergizi gratis | Cepat 7 hari | 2,2 s | 107 s | 189 |
| judi online | **Riset** 7 hari | 4,6 s | 208 s | 745 |

Total 1.286 post (berita 583, YouTube 703), **1.277 berlabel sentimen** oleh `opini-test-gpu`. Selama beban: enrich_article 418 job
selesai, thumbs 1.079 gambar `ok`. Antrean puncak (available + retryable + scheduled): enrich_article 255, thumbs 260, linkresolve 146,
collect 6. Semua habis ±3 menit setelah sesi Riset selesai (21:55: tidak ada job available/running selain status akhir).
`/healthz` 20/20 OK, 0 panic, 0 log ERROR. GDELT gagal 11/11 run (jaringan ini, ADR-008); portal, gnews, ytdlp 0% gagal.

### RAM (MiB; titik = rata-rata sampel ±30 s; `opini bench ram-ringkas --marks 0,0.5,1,2,3,4,6`)

| Seri | Baseline (t < 18 s) | mnt 0,5 | mnt 1 | mnt 2 | mnt 3 | mnt 4 | mnt 6 | **Puncak** (menit) |
|---|---|---|---|---|---|---|---|---|
| `tree:uji` working set (opini.exe uji + yt-dlp/python) | 155 | 224 | 239 | 240 | 235 | 191 | 141 | **359** (0,4) |
| `tree:uji` private bytes | | | | | | | | 322 (0,4) |
| `opini.exe` uji saja (PID 42696) | | | | | | | | 222 (0,4) |
| `vmmemWSL` (VM Docker seluruhnya) | 3.190 | 3.466 | 3.656 | 3.637 | 3.621 | 3.616 | 3.582 | **3.744** (6,4) |
| `com.docker.backend.exe` | 348 | 351 | 355 | 363 | 364 | 363 | 360 | 370 (5,2) |
| **Gabungan** uji + vmmemWSL + docker backend (per sampel) | **3.694** | | | | | | | **4.305** (0,7) |
| RAM bebas host (`GlobalMemoryStatusEx`) | 6.195 | 4.731 | 4.268 | 4.437 | 5.258 | 6.772 | 6.883 | **min 3.412** (0,9) |
| `docker stats` opini-test-beban (Postgres uji) | 116 | 177 | 221 | 241 | 246 | 244 | 243 | 248 (3,7) |
| `docker stats` opini-test-gpu | 734 | 851 | 883 | 866 | 867 | 867 | 848 | 950 (0,7) |
| VRAM total GPU (`nvidia-smi`) | 3.017 | 3.178 | 3.220 | 3.201 | 3.071 | 2.838 | 2.843 | 3.431 (0,9) |

**Puncak gabungan 4.305 MiB (4,2 GiB), +611 MiB di atas baseline 3.694 MiB**, tercapai 40 s setelah 4 sesi dimulai, saat 6 job collect,
2 job collect_riset, 8 enrich_article, 8–10 thumbs, 4 linkresolve, dan 2 pencarian yt-dlp berjalan bersamaan. Proses `opini.exe` uji sendiri memuncak di
222 MiB working set (322 MiB private termasuk anak), lalu turun ke ±130 MiB setelah antrean habis (GC Go mengembalikan memori).
Setiap proses `yt-dlp` memakai ±5 MiB (shim) + ±58 MiB (`python.exe`), maksimal 2 bersamaan (semafor `youtube.MaxConcurrent`).
Kenaikan `vmmemWSL` (+554 MiB) terutama dari Postgres uji (+132 MiB, shared_buffers mulai terisi) dan worker GPU uji (+216 MiB);
container demo `opini-gpu` (829 MiB) dan `opini-postgres` (±190 MiB) datar. VRAM naik +414 MiB saat inferensi (puncak 3.431 MiB
dari 8.188 MiB). RAM bebas host minimum 3,3 GiB terjadi saat agen lain juga memakai RAM (di luar kendali uji ini), jadi
angka yang bisa dipakai untuk perencanaan adalah selisih gabungan +0,6 GiB dan working set instans ≤ 0,36 GiB.

GPU selama beban: suhu maks 52 °C, daya maks 26,8 W, SM sampai 2.655 MHz, utilisasi sampai 99% (rata-rata 9,5%: sentimen
datang berupa ledakan pendek).

### Kondisi mesin

| Item | Sebelum (21:48:13) | Sesudah (21:55:13) |
|---|---|---|
| Mode daya (`powercfg /getactivescheme`) | `381b4222-f694-41f0-9685-ff5bb260df2e  (Balanced)` | sama |
| Status AC | Terhubung (BatteryStatus=2, 100%) | Terhubung (BatteryStatus=2, 100%) |
| GPU (`nvidia-smi --query-gpu=temperature.gpu,clocks.sm,power.draw,memory.used --format=csv`) | 46 °C, 210 MHz, 2,19 W, 2.813 MiB | 42 °C, 210 MHz, 2,16 W, 2.844 MiB |
| RAM bebas host | 7.550 MiB dari 28.357 MiB | 7.345 MiB |
| Proses lain | demo `opini.exe serve` (8080) + container demo berjalan; agen lain (wt/llm) baru selesai bench SEA-LION (Ollama masih memuat proses) | |

## M0b(7): Uji berkelanjutan 30 menit: **LULUS. Tanpa crash, tanpa pertumbuhan memori, antrean kosong di akhir. GDELT 100% gagal (jaringan); linkresolve Google News 100% batal**

Tanggal: 2026-12-01 21:55:52–22:31:47 WIB (`date` laptop: `Tue Dec  1 21:55:45 SEAST 2026`). Beban 21:56:07–22:26:07.
Instans, DB uji, worker GPU uji, dan alat sama dengan M0b(6) (instans yang sama, lanjut setelah M0b(6), DB uji sudah berisi
1.286 post). **Catatan daya: sumber daya berpindah ke baterai pada 21:57:11** (System log Kernel-Power 105 "Power source change"),
1 menit setelah uji mulai. Uji berjalan dengan baterai dari 100% sampai 56% (BatteryStatus=1 di akhir). Mode daya tetap
Balanced. Angka RAM tidak terpengaruh, tetapi clock CPU/GPU bisa lebih rendah daripada saat AC terhubung.

| Parameter | Nilai |
|---|---|
| Beban | `opini bench beban --burst 1 --every 2m,3m,2m30s --duration 30m --drain 5m --plan cepat:7d,cepat:24h,riset:7d,cepat:7d --channels news,youtube`: sesi baru tiap 2–3 menit, kata kunci bergilir (`defaultBebanQueries`: banjir Jakarta, harga beras, kenaikan BBM, makan bergizi gratis, PHK pabrik, judi online, pilkada, gempa, demo mahasiswa, harga cabai, tarif listrik, korupsi). Setiap sesi dibuka lewat SSE sampai `done`, seperti tab browser |
| Sampling | `opini bench ram --interval 5s --duration 36m` (432 sampel; menit diukur dari mulai sampler, 15 s sebelum sesi pertama), antrean River tiap 30 s (`--queue-csv`), `/healthz` tiap 10 s |
| Log | `E:\opini-data\logs\m0b-beban7-20261201-215544-{ram.csv,ram.log,beban.log,beban.json,antrean.csv,ringkas.md,mesin-sebelum.log,mesin-sesudah.log}`, log server `m0b-beban-serve-20261201-214743.err.log` |

### Sesi (12 sesi, semua `selesai`)

| Mode | Sesi | Item pertama (SSE) | `done` | Item per sesi |
|---|---|---|---|---|
| Cepat (7 hari / 24 jam) | 9 | 0,5–2,3 s | 39–41 s | 70–287 |
| Riset 7 hari (kenaikan BBM, pilkada, tarif listrik) | 3 | 0,6–1,0 s | 126–127 s | 327, 665, 398 |

`POST /api/search` 13–123 ms. Sesi ke-13 (menit 30) tidak dibuat karena durasi habis. Total DB uji di akhir: 3.599 post
(berita 1.581, YouTube 2.018), **3.599/3.599 berlabel sentimen**, img_cache ok 3.114 / gagal 18.

### Kriteria

| Kriteria | Hasil |
|---|---|
| Tidak ada crash/panik | **Lulus**: proses uji hidup sampai dihentikan (22:32), 0 `panic`, 0 log `level=ERROR` (seluruh log instans M0b(6)+(7): 234 INFO, 50 WARN = 44 "run gagal" GDELT + 6 galat halaman portal). `/healthz` **180/180 OK** |
| Tidak ada pertumbuhan memori monoton | **Lulus**: working set `opini.exe` uji + anak menit 5 = **180 MiB**, menit 30 = **157 MiB** (private 185 → 163 MiB); kemiringan regresi menit 5–36 **−2,1 MiB/menit** |
| Antrean River tidak menumpuk | **Lulus**: puncak `thumbs` available 116, `enrich_article` 16, `collect` 2 (+6 running), `collect_riset` 1 running. Antrean kosong di 40 dari 61 sampel. **Saat durasi habis: 0 job available/running/retryable** (hanya status akhir completed/cancelled) |
| Error rate per collector (hanya sesi M0b(7)) | gdelt **33/33 gagal (100%)**: `TLS handshake timeout` ke api.gdeltproject.org (sama dengan ADR-008, jaringan ini). gnews 0/9 (495 item), portal 0/12 (955 item; 6 galat per halaman, run tetap selesai), ytdlp 0/12 (1.454 item) |

Job River M0b(7): collect 66 selesai; enrich_article 681 selesai / 3 batal (`context deadline exceeded`, HTTP 4xx situs);
thumbs 2.135 selesai / 10 batal (imgproxy: gagal < N jam lalu); sentiment 145 batch selesai; **linkresolve 314/314 batal**
(`gnews: URL artikel tidak dapat di-resolve`). Hal yang sama terjadi di M0b(6) (162/162). Akibatnya kartu Google News
tetap memakai URL perantara `news.google.com` dan tidak di-enrich. Ini galat fungsional jalur gnews, bukan masalah beban,
jadi dicatat sebagai temuan untuk ditangani terpisah.

**Tindak lanjut (branch `wt/gnews`, ADR-016):** penyebabnya format Google News sekarang (URL artikel hanya didapat lewat
signature halaman perantara + RPC `batchexecute`). Uji live 20 URL RSS nyata `q=banjir` (2026-12-01): kode lama **0/20**,
kode baru **20/20** pada konfigurasi final (jarak limiter 1,5 s, **satu** run; domain = `<source>` RSS). Seluruh 7 run
selama pengembangan (6 di antaranya dengan jarak 1 s): 133/140 (95%), tiap run ≥ 17/20; kegagalan: HTTP 429 lalu timeout
menunggu limiter, dan satu HTTP 502 dari `batchexecute`. Log run live ini tidak disimpan di repo (dilaporkan agen).
Uji M0b(7) belum diulang dengan perbaikan ini, jadi belum ada angka linkresolve selesai/batal di bawah beban.

### RAM, CPU, GPU per menit (MiB; titik = rata-rata sampel ±30 s; `opini bench ram-ringkas --marks 0,5,10,20,30`)

| Seri | mnt 0 | mnt 5 | mnt 10 | mnt 20 | mnt 30 | **Puncak** (menit) | Kemiringan mnt 5–36 |
|---|---|---|---|---|---|---|---|
| `tree:uji` working set (opini.exe uji + yt-dlp/python) | 189 | 180 | 173 | 151 | 157 | **303** (6,3) | −2,1 MiB/mnt |
| `tree:uji` private bytes | 196 | 185 | 179 | 157 | 163 | 287 | |
| `opini.exe` uji saja (PID 42696) working set | 178 | 154 | 162 | 141 | 147 | 243 | |
| `opini.exe` uji saja private bytes | 194 | 173 | 177 | 155 | 161 | 269 | |
| `vmmemWSL` (VM Docker seluruhnya) | 3.312 | 3.286 | 3.345 | 2.778 | 2.765 | 3.363 (13,8) | −36,7 MiB/mnt (reclaim WSL) |
| `com.docker.backend.exe` | 365 | 363 | 360 | 365 | 371 | 380 (28,8) | +0,2 MiB/mnt |
| **Gabungan** uji + vmmemWSL + docker backend (per sampel) | 3.802 (baseline) | | | | | **3.997** (6,3) | −38,6 MiB/mnt (`sum:total`) |
| RAM bebas host | 7.067 | 8.190 | 7.528 | 5.355 | 3.773 | **min 2.663** (32,9) | dipengaruhi proses lain |
| `docker stats` opini-test-beban (Postgres uji) | 246 | 224 | 252 | 263 | 275 | 276 (30,2) | +0,4 MiB/mnt (cache data tumbuh seiring isi DB) |
| `docker stats` opini-test-gpu | 823 | 822 | 824 | 849 | 841 | 860 (19,7) | −0,1 MiB/mnt |
| `docker stats` opini-gpu (demo) / opini-postgres (demo) | 829 / 179 | 829 / 179 | 829 / 174 | 829 / 181 | 829 / 181 | 830 / 184 | datar |
| CPU `tree:uji` (% seluruh mesin) | | | | | | rata-rata 0,4%, maks 10,0% | |
| GPU suhu / clock SM / daya | 43 °C / 210 MHz / 2,2 W | 40 / 232 / 3,1 | 41 / 211 / 2,4 | 43 / 222 / 3,1 | 48 / 320 / 4,8 | maks 50 °C, SM 2.085 MHz, 17,7 W | |
| VRAM total GPU | 2.854 | 2.847 | 2.866 | 3.293 | 3.145 | 3.854 (24,0) | +19 MiB/mnt (bukan bocor: naik-turun mengikuti inferensi dan aplikasi desktop) |

Penurunan RAM bebas host ke 2.663 MiB terjadi di menit 32,9, setelah beban selesai, saat gabungan Opini hanya 2.852 MiB.
Jadi penurunan itu berasal dari proses lain di laptop (agen lain), bukan dari Opini. Sesi Cepat dengan kueri yang sudah pernah
dicari (banjir Jakarta, harga beras, makan bergizi gratis, judi online) selesai lebih cepat (39 s) daripada di M0b(6)
(82–107 s) karena post sudah ada (upsert jalur UPDATE) dan gambar sudah di-cache.

### Kondisi mesin

| Item | Sebelum (21:55:45) | Sesudah (22:31:53) |
|---|---|---|
| Mode daya (`powercfg /getactivescheme`) | `381b4222-f694-41f0-9685-ff5bb260df2e  (Balanced)` | sama |
| Status AC | Terhubung (BatteryStatus=2, 100%) | **Baterai** (BatteryStatus=1, 56%, estimasi 51 menit); pindah ke baterai 21:57:11 |
| GPU (`nvidia-smi --query-gpu=temperature.gpu,clocks.sm,power.draw,memory.used --format=csv`) | 42 °C, 210 MHz, 2,20 W, 2.842 MiB | 45 °C, 210 MHz, 3,53 W, 3.356 MiB |
| RAM bebas host | 7.300 MiB dari 28.357 MiB | 4.113 MiB |

### Reproduksi M0b(6) dan M0b(7)

```bash
# Git Bash, dari worktree; port acak, BUKAN 5433/8080. Biner uji di bin/ worktree, bukan E:\Superapp\opini\bin.
go build -p 1 -o bin/opini.exe ./cmd/opini
PG=49696; WEB=49697   # contoh; pilih port bebas
mkdir -p /e/opini-data/tmp/beban/data/{secrets,logs,tmp,thumbs,models}
KEY=$(python -I -c "import os,base64;print(base64.b64encode(os.urandom(32)).decode())")
printf 'OPINI_DB_URL=postgres://opini:test@127.0.0.1:%s/opini?sslmode=disable\nOPINI_INSTANCE_KEY=%s\n' $PG "$KEY" \
  > /e/opini-data/tmp/beban/data/secrets/opini.env
docker run -d --rm --name opini-test-beban -e POSTGRES_PASSWORD=test -e POSTGRES_USER=opini -e POSTGRES_DB=opini \
  -p 127.0.0.1:$PG:5432 --shm-size=2g -m 6g pgvector/pgvector:pg17 postgres -c shared_buffers=2GB \
  -c effective_cache_size=6GB -c work_mem=48MB -c maintenance_work_mem=512MB -c max_connections=100
```

```powershell
# instans uji (PowerShell agar PID Windows diketahui); konfigurasi terisolasi lewat OPINI_DATA
$env:OPINI_DATA='E:\opini-data\tmp\beban\data'
$p = Start-Process bin\opini.exe -ArgumentList 'serve','--with-worker','--listen','127.0.0.1:49697' -WindowStyle Hidden -PassThru `
  -RedirectStandardOutput E:\opini-data\logs\m0b-beban-serve-<ts>.out.log -RedirectStandardError E:\opini-data\logs\m0b-beban-serve-<ts>.err.log
$p.Id
```

```bash
# worker GPU uji ke DB uji (container demo opini-gpu tidak disentuh)
MSYS_NO_PATHCONV=1 docker run -d --rm --name opini-test-gpu --gpus all --add-host host.docker.internal:host-gateway --memory 4g \
  -e "OPINI_DB_URL=postgres://opini:test@host.docker.internal:$PG/opini?sslmode=disable" -e OPINI_DATA=/data \
  -e OPINI_MODELS_DIR=/models -v E:/opini-data/models:/models:ro opini-gpu:dev worker --queues gpu
DB="postgres://opini:test@127.0.0.1:$PG/opini?sslmode=disable"; PID=<PID serve uji>
SAMP="--name opini.exe,vmmemWSL,com.docker.backend.exe --tree uji=$PID --docker opini-test-,opini-postgres,opini-gpu --gpu"
# M0b(6): sampler 2 s + 4 sesi sekaligus (3 Cepat + 1 Riset)
bin/opini.exe bench ram --csv E:/opini-data/logs/m0b-beban6-<ts>-ram.csv --interval 2s --duration 22m $SAMP &
bin/opini.exe bench beban --base http://127.0.0.1:$WEB --db "$DB" --burst 4 --every "" --duration 30s --drain 20m \
  --plan cepat:7d,cepat:24h,cepat:7d,riset:7d --queries "banjir Jakarta,harga beras,makan bergizi gratis,judi online" \
  --queue-every 15s --json E:/opini-data/logs/m0b-beban6-<ts>-beban.json --queue-csv E:/opini-data/logs/m0b-beban6-<ts>-antrean.csv
# M0b(7): sampler 5 s, 30 menit sesi bergilir
bin/opini.exe bench ram --csv E:/opini-data/logs/m0b-beban7-<ts>-ram.csv --interval 5s --duration 36m $SAMP &
bin/opini.exe bench beban --base http://127.0.0.1:$WEB --db "$DB" --burst 1 --every 2m,3m,2m30s --duration 30m --drain 5m \
  --plan cepat:7d,cepat:24h,riset:7d,cepat:7d --queue-every 30s --json E:/opini-data/logs/m0b-beban7-<ts>-beban.json \
  --queue-csv E:/opini-data/logs/m0b-beban7-<ts>-antrean.csv
bin/opini.exe bench ram-ringkas --csv E:/opini-data/logs/m0b-beban7-<ts>-ram.csv --marks 0,5,10,20,30
# selesai: taskkill //PID $PID //F; docker stop opini-test-gpu opini-test-beban; rm -rf /e/opini-data/tmp/beban/data
```

`opini bench beban` menolak DB utama (port 5433 atau host:port sama dengan `OPINI_DB_URL`) dan instans demo `127.0.0.1:8080`.
Pengguna uji `beban-<acak>` (admin) dibuat langsung di DB uji dengan kata sandi acak yang hanya ada di memori.

go build -p 1 -o bin/opini.exe ./cmd/opini
bin/opini.exe bench llm --model sealion-e2b:q4_k_m --prompts 20 --warmup 2 --posts 8 --json
bin/opini.exe bench llm --model sealion-9b:q4_k_m --prompts 20 --warmup 2 --posts 8 --timeout 15m --json
E:/Ollama/ollama.exe ps    # saat run: PROCESSOR harus "100% GPU"
```

## M3 (embed-lang): smoke test GPU embedding + routing bahasa (2026-12-02, bukan bench penuh)

Image `opini-gpu:m3-embed-lang` (build `deploy/Dockerfile.gpu`, `go vet -tags gpu,ORT` lulus). DB uji
`opini-test-pg-m3embed` (dihapus setelahnya), 600 post sintetis (id/jv/en). Log: `E:\opini-data\logs\m3-embed-lang-smoke.log`.

| Langkah | Hasil |
|---|---|
| `opini lang lingua` | 600 diperbarui (0,3 s): id 200, en 200, ms 200 (teks Jawa terbaca `ms` → ragu) |
| `opini lang glotlid` (model_v4.ftz) | 200 ragu → `jv` 200 (0,1 s setelah model siap ±10 s); uji kedua 10 post `ms` ragu → `id` 10, 1 job sentimen priority 4 |
| `opini embed backfill` | 600 post → 2 job `embed` (512 + 88), priority 4 |
| `worker --queues gpu` (CUDA, `OPINI_GPU_WARM=0`) | sesi ORT e5 dibuat 21,9 s (dingin), job 512 post 23,6 s total termasuk muat model, job 88 post 0,24 s; lalu ORTSlot menutup e5 dan membuat sesi sentimen 8,5 s, 10 post berlabel. 600 baris `embeddings`, dimensi 384, rata-rata norma L2 1,000 |

Throughput penuh dan dampak pergantian sesi sentimen↔embed terhadap sentimen live (≤ 15 s) diukur agen uji terima.

## M3-NER: smoke `opini bench ner` (2026-12-02, image `opini-gpu:m3-ner`, smoke singkat — bench penuh oleh agen uji terima)

`docker run --rm --gpus all -v E:\opini-data\models:/models:ro opini-gpu:m3-ner bench ner --device cuda --n 200 --batch 32`
```
BENCH ner device=cuda n=200 batch=32 detik=0.23 post/detik=886.9 p50_batch=32.8ms p95_batch=45.3ms entitas/post=0.48
CEK ner kalimat=20 id_token_sama=20 entitas_py=67 entitas_go=67 cocok=67 max_selisih_skor=3.71e-04 tol=1e-03 lulus=true
```
Cek silang Go (hugot/ORT CUDA + `nlp.AggregateFirst`) vs Python (transformers 5.24.1, `aggregation_strategy="first"`):
id token 20/20 sama, 67/67 entitas sama persis (tipe + rentang karakter), selisih skor maks 3,7e-4.
Smoke worker (`opini worker --queues gpu`, DB uji): job `ner` + job `sentiment` berjalan di satu sesi ORT bersama;
pemuatan pipeline NER ±38 s di CUDA (dingin), post contoh menghasilkan 5 entitas + `entity_runs` untuk post tanpa entitas.


## M3 — uji terima

Pengukuran 2 Desember 2026 pada RTX 4060 Laptop, Docker Desktop/WSL2, DB terisolasi `opini-test-m3`. Pemeriksaan kembali 3 Desember memakai DB dan log yang sama. Angka ini berlaku untuk versi worker pada saat pengukuran.

| Uji | Hasil pengukuran | Acuan |
|---|---|---|
| Sentimen CUDA, 10.000 teks, batch 64 | 1.513,6 post/detik | 117,5% dari M0b (1.288,3) |
| Embedding e5 CUDA, 10.000 teks, batch 64 | 2.797,8 post/detik | 103,0% dari M0b (2.715,0) |
| NER CUDA, median 3 × 2.000 teks | 1.289,7 post/detik, 67/67 entitas cocok dengan Python | M0b tidak mengukur NER. Smoke M3 sebelumnya 886,9 post/detik pada 200 teks |
| Whisper, 765 detik audio | 40,9× real-time | M0b 39,1× |
| Survei 1 | 10.922 anggota teranalisis penuh dari 11.543. Sebanyak 11.543 mempunyai NER dan embedding, 11.213/11.213 yang layak mempunyai sentimen, 291/671 video mencapai status transkrip final | Target ≥10.000 |
| Sentimen saat batch, 7 pencarian cepat | Log mencatat p50 1,22 detik, p95 7,71 detik. Sebanyak 342/345 masuk batas 15 detik. Maksimum 155,12 detik | Target p95 ≤15 detik, diukur dari waktu post masuk sampai label tersimpan |

Sebanyak 5.846 dari 11.543 anggota muncul dalam run kolektor sintetis `bench` (50,6%). Sebanyak 5.697 anggota lainnya berasal dari koleksi atau turunannya. Hitungan ini menguji kapasitas pemrosesan.

Bukti di `E:/opini-data/logs/` meliputi `m3acc2-bench-20261202-064002.log`, `m3acc2-whisper-bench.log`, `m3acc5-survei-status.json`, `m3acc5-uji6.log` dan `m3acc5-uji6-sentimen-live.json`. Untuk memeriksa cakupan gunakan `opini survei status --survey 1 --json` dengan konfigurasi DB uji. Untuk mengukur latensi gunakan `opini bench sentimen-live --db <URL-DB-uji> --since 2026-12-02T10:50:14+07:00 --json`. Jalankan `bench encoder` dan `bench embed` dengan `--device cuda --n 10000 --batch 64`, serta `bench ner --device cuda --n 2000 --batch 32` dalam image GPU dengan model di /models.

Pemeriksaan ulang 3 Desember pada DB tersimpan menggunakan irisan waktu post dengan job GPU batch tanpa ID sesi yang pernah dicoba. Hasilnya 349/349 berlabel, p95 selama batch 7,765908 detik, maksimum 155,119362 detik dan 342/349 paling lama 15 detik. Perhitungan memakai status kelayakan bahasa saat kueri dijalankan. Log awal merekam 345 post layak. Pengukur sekarang menolak hasil tanpa post yang beririsan dengan batch.


### Pengulangan pada salinan DB, 3 Desember 2026

Worker dengan batas VRAM yang diperketat (`opini-gpu:m3-resume`) mencatat p95 **41,30 detik** pada 585 post layak. Pemuatan kembali model sentimen setelah e5 mengambil ruang memori memperlambat pencarian. Worker `opini-gpu:m3-live-priority` menunda pemuatan dingin model berprioritas rendah selama pencarian, dengan kesempatan jalan setelah menunggu lima menit.

Pada tujuh pencarian berikutnya image tersebut mencatat 711 post baru. Seluruh 580 post layak yang datang selama batch memperoleh label, 576 di antaranya dalam 15 detik. Median 1,25 detik, **p95 11,34 detik**, maksimum **182,03 detik**. Pada saat pengukuran, 107 dari 263 job batch telah selesai. Bukti terpisah tersedia dalam `m3-resume-replay-latency.json` dan `m3-final-replay-latency.json` di folder log.

Uji kernel pada image prioritas live menghasilkan **1.418,4 post/detik** untuk sentimen (110,1% dari M0b pada 10.000 teks) dan **2.777,6** untuk e5 (102,3%). NER mencapai 1.099,4 pada 200 teks dibanding smoke 886,9, dan 1.328,5 pada 2.000 teks, dengan 67/67 entitas cocok. Whisper menggunakan hasil pengukuran terpisah 2 Desember. Log kernel menggunakan awalan `m3-final-` (encoder, embed, ner, ner-ref). Survei ulangan beranggotakan 11.649 post termasuk 5.846 anggota terkait run sintetis, 341 transkrip subtitle dan 5.462 anggota koleksi lainnya.

Setelah sisa job e5 selesai, **11.130/11.649 post teranalisis penuh**. Seluruh anggota memiliki NER dan embedding, 11.318/11.318 yang layak memiliki label sentimen, 11.300 memiliki bahasa final dan 9.599 menyebut wilayah. Dari 671 video, 495 memiliki subtitle dan enam terlalu panjang. Bukti akhir: `m3-final-full-coverage.json`. Kedua worker dan server sementara sudah dihentikan.

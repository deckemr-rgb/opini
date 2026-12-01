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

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

## M0b(2): Embedding `intfloat/multilingual-e5-small` (hugot feature-extraction): **SMOKE LULUS** (bench throughput penuh menunggu fase Ukur)

Tanggal: 2026-12-01 19:36–19:43 (jam lokal `date`; log container bertanda UTC 12:36–12:43).
Di fase ini hanya smoke test n=64 yang dijalankan. Angka throughput di bawah **belum** angka bench (satu batch, GPU belum stabil boost).

| Parameter | Nilai |
|---|---|
| Model | `intfloat/multilingual-e5-small` @ `614241f622f53c4eeff9890bdc4f31cfecc418b3`, **ONNX resmi** dari folder `onnx/` repo HF (fp32, `model.onnx` sha256 `ca456c06…6bc8665`, cocok dengan LFS HF). Tidak perlu ekspor optimum. Input `input_ids`/`attention_mask`/`token_type_ids`, output `last_hidden_state [batch, seq, 384]` |
| Lokasi | `E:\opini-data\models\onnx\multilingual-e5-small\` (`model.onnx`, `tokenizer.json`, `config.json`, `tokenizer_config.json`, `special_tokens_map.json`) |
| Pipeline | hugot `FeatureExtractionPipeline` + `WithNormalization()`: hugot melakukan **mean pooling atas attention mask** untuk keluaran rank-3, lalu normalisasi L2 (dicek di source hugot v0.9.0 `pipelines/featureExtraction.go`). Teks dipotong ke 512 token (`--max-tokens`) |
| Prefiks | post diberi `passage: `, kueri diberi `query: ` (`nlp.E5PassagePrefix`/`E5QueryPrefix`) |
| Image | `opini-gpu:bench-e5` (`sha256:3e2ed701517e…`, dari worktree `wt/e5`): hugot v0.9.0, **go-huggingface v0.4.41** (lihat temuan di bawah), ORT 1.32.0 gpu_cuda13, CUDA 13.1.2 + cuDNN 9 |
| Data | 64 post sintetis (`bench.SyntheticPosts`, seed 42, rata-rata 86 karakter dengan prefiks), batch 64, 3 batch pemanasan |
| Perintah | `opini bench embed --device cpu\|cuda --n 64 --batch 64` (lihat Reproduksi) |
| Log | `E:\opini-data\logs\m0b-e5-smoke2-20261201-194207.log` (lulus), `m0b-e5-smoke-20261201-193610.log` (gagal sebelum perbaikan tokenizer), build `m0b-e5-build2-*.log`, referensi Python `m0b-e5-pyref-*.log` |

### Hasil smoke test (n=64, satu batch)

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

### Kondisi mesin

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
# fase Ukur (belum dijalankan): --n 2000, 3 run CUDA + 1 run CPU, seperti M0b(1)
```

`opini bench embed` keluar dengan kode ≠ 0 bila sanity gagal (relevansi, referensi, norma L2, atau dimensi ≠ 384).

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

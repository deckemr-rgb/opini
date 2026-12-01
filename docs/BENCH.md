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

## M0b(4): whisper-server CUDA, **smoke test 1 klip** (bench penuh 3 klip menyusul)

Tanggal: 2026-12-01 19:44 (jam laptop, `date`: `Tue Dec  1 19:44:47 SEAST 2026`).

| Parameter | Nilai |
|---|---|
| Biner | whisper.cpp **v1.9.2** rilis resmi, aset `whisper-cublas-12.4.0-bin-x64.zip` (rilis terbaru yang memuat aset Windows CUDA; v1.9.3–v1.9.6 hanya berisi source). Runtime CUDA 12.4 dibundel (cudart64_12/cublas64_12), jalan di driver 591.66 (CUDA 13.1) |
| Model | `ggml-large-v3-turbo-q5_0.bin` (HF `ggerganov/whisper.cpp` @ `5359861c739e955e79d9a303bcbc70fb988958b1`) |
| Server | `whisper-server.exe -m <model> -l id --host 127.0.0.1 --port 8178` (default: 4 thread, flash-attn on, beam -1/greedy best-of 2, tanpa VAD) |
| Permintaan | `POST /inference` multipart `file`, `temperature=0.0`, `temperature_inc=0.0`, `response_format=json`, `language=id`; berurutan |
| Ukuran | `x_realtime` = detik audio (header WAV) / detik dinding permintaan HTTP (termasuk upload + decode WAV). 1 permintaan pemanasan (klip yang sama) tidak diukur |
| Perintah | `$env:WHISPER_LIMIT='1'; .\tasks.ps1 bench-whisper` → `bin\opini.exe bench whisper --server http://127.0.0.1:8178 --clips E:\opini-data\tmp\whisper-clips --limit 1 --runs 1 --transcript --json` |

### Bukti CUDA aktif (`m0b-whisper-server-ggml-large-v3-turbo-q5_0-20261201-194427.log.err`)

```
ggml_cuda_init: found 1 CUDA devices (Total VRAM: 8187 MiB):
  Device 0: NVIDIA GeForce RTX 4060 Laptop GPU, compute capability 8.9, VMM: yes, VRAM: 8187 MiB
load_backend: loaded CUDA backend from E:\opini-data\tools\whisper\v1.9.2\cublas-12.4.0\Release\ggml-cuda.dll
whisper_init_with_params_no_state: use gpu    = 1
whisper_init_with_params_no_state: flash attn = 1
whisper_model_load:        CUDA0 total size =   573.45 MB
whisper_backend_init_gpu: using CUDA0 backend
```

### Hasil smoke test

| Klip | Audio | Proses | Kelipatan real-time | Kata | Pemanasan |
|---|---|---|---|---|---|
| `klip1-cnn.wav` | 90,0 s | 2,00 s | **44,9×** | 134 | 1,95 s |

Transkrip terbaca baik (nama tempat "Tapanuli Selatan", "Sumatera Utara", "Aek Garoga", "Huta Godang" benar;
salah kecil: "dasyat", "Kepupaten", "menunturkan"). Catatan: `text` JSON whisper-server menggabungkan segmen
dengan `\n` dan kadang memotong di tengah kata ("Bat\nangboru"), jadi hitungan kata sedikit berlebih.
Log: `E:\opini-data\logs\m0b-whisper-bench-ggml-large-v3-turbo-q5_0-20261201-194427.log`.

### Kondisi mesin

| Item | Sebelum | Sesudah |
|---|---|---|
| Mode daya | `381b4222-f694-41f0-9685-ff5bb260df2e (Balanced)` | sama |
| Status AC | BatteryStatus=2 (AC), baterai 52% | sama |
| GPU (suhu / SM / daya / VRAM terpakai) | 45 °C / 210 MHz / 2,23 W / 2.421 MiB | 55 °C / 2640 MHz / 30,03 W / 3.327 MiB (server masih hidup) |

VRAM terpakai saat itu termasuk container `opini-gpu` demo dan desktop; whisper-server turbo q5_0 menambah sekitar 0,9 GB.

### Klip uji (hanya lokal, tidak di-commit)

Diunduh audio-saja dengan yt-dlp 2026.11.23 (`--download-sections`), dikonversi `ffmpeg -ar 16000 -ac 1 -c:a pcm_s16le`
ke `E:\opini-data\tmp\whisper-clips\`.

| Berkas | Sumber | Rentang | sha256 WAV |
|---|---|---|---|
| `klip1-cnn.wav` | CNN Indonesia, "Bencana Banjir di Utara Sumatra, Apa Penyebabnya?" https://www.youtube.com/watch?v=5QaJuQNwUqk | 00:00:20–00:01:50 (90 s) | `479bb244cd58838b624c9e0a43bd5b950225ce3f7896aa3ad8bdf178a9a7c55f` |
| `klip2-kompastv.wav` | KOMPASTV, "Prabowo Ngaku Jadi Target Pembunuhan, Ini Analisis Mantan Kepala BAIS TNI-Pengamat" https://www.youtube.com/watch?v=rx-jyVhZtNY | 00:02:00–00:03:00 (60 s, dialog) | `62051fb8e3f94c3e67388ddecfe49302e589d6fd2d0cba05d1df4f5f08b6e2e1` |
| `klip3-metrotv.wav` | METRO TV, "[FULL] Dialog - Usut Tragedi Perundungan yang Renggut Nyawa Silva [Metro Hari Ini]" https://www.youtube.com/watch?v=4dLljdA3apA | 00:02:00–00:03:45 (105 s, dialog studio) | `9d3aca4ef6839b2c449b785fc77c047c35eacc441f5647f7c0dd8bcfa5241fc7` |

Klip 3 awalnya TVRI (https://www.youtube.com/watch?v=wVaF2YjMzsM, siaran 54 menit), tetapi `--download-sections` macet > 5 menit; diganti video Metro TV yang lebih pendek: audio penuh diunduh lalu dipotong lokal (`ffmpeg -ss 120 -t 105`).

Perintah unduh klip (Git Bash, contoh klip 1):

```bash
yt-dlp --no-cache-dir -f bestaudio --download-sections "*00:00:20-00:01:50" --force-keyframes-at-cuts \
  -o "klip1-cnn-raw.%(ext)s" "https://www.youtube.com/watch?v=5QaJuQNwUqk"
ffmpeg -nostdin -y -i klip1-cnn-raw.webm -ar 16000 -ac 1 -c:a pcm_s16le klip1-cnn.wav
```

### Reproduksi

```powershell
.\tasks.ps1 bench-whisper                         # semua klip, turbo q5_0, unduh + cek sha256 bila belum ada
$env:WHISPER_MODEL='ggml-small.bin'; .\tasks.ps1 bench-whisper     # pembanding
$env:WHISPER_LIMIT='1'; .\tasks.ps1 bench-whisper  # smoke test 1 klip (yang dicatat di atas)
```

**Belum dikerjakan (fase berikutnya):** 3 klip × beberapa putaran untuk turbo q5_0 / q8_0 dan `ggml-small`,
VRAM puncak per model, dan perbandingan kualitas transkrip.

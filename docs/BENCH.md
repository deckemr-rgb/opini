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

### Reproduksi

```bash
go build -p 1 -o bin/opini.exe ./cmd/opini
bin/opini.exe bench llm --model sealion-e2b:q4_k_m --prompts 20 --warmup 2 --posts 8 --json
bin/opini.exe bench llm --model sealion-9b:q4_k_m --prompts 20 --warmup 2 --posts 8 --timeout 15m --json
E:/Ollama/ollama.exe ps    # saat run: PROCESSOR harus "100% GPU"
```

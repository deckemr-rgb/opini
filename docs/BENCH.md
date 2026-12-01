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

# Hasil agen GPU: M0b(1)

Status: **LULUS**. hugot + ORT CUDA EP di `opini-gpu` aktif, dan throughput CUDA sekitar 43× CPU (lihat `docs/BENCH.md`).
Worker Python `onnxruntime-gpu` (butir 7) **tidak diperlukan**, dan jalur GPU tidak menyimpang sehingga tidak perlu ADR penyimpangan.

## Versi (dicek 2026-12-01)

| Komponen | Versi | Sumber/verifikasi |
|---|---|---|
| hugot | `github.com/knights-analytics/hugot v0.9.0` (commit b0da3dea1ceea990c657af40452bcd49a8b195a9, 2026-11-24) | `proxy.golang.org/.../@latest`; README + `docker-bake.hcl` v0.9.0 |
| Binding ORT Go | `github.com/microsoft/onnxruntime/go v0.0.0-20261117191608-63163cb01727` (dependensi hugot) | `go list -m` di build stage |
| ONNX Runtime | 1.32.0 `onnxruntime-linux-x64-gpu_cuda13` | mirror hugot `releases/download/v0.8.6/onnxruntime-mirror.zip`, sha256 `9d1b21bc591e251c7702e5a807f8e7fd351d27eec3e899a5d05c5fadfc093192` |
| Image runtime | `nvidia/cuda:13.1.2-cudnn-runtime-ubuntu24.04`, digest `sha256:a3a3ea5019948c78dd28f53809d344c3af245751a8c42f633b5dc7a972056347` (cuDNN 9.17.1) | daftar tag Docker Hub |
| Image build | `golang:1.27.4-bookworm` (CGO_ENABLED=1, `-tags gpu,ORT`) | Docker Hub |
| Image hasil | `opini-gpu:dev`, id `sha256:c19607855931d124c9f8d1e27981e6493f31226402f5cd3a2ed923d23336cfee` (sekitar 5,25 GB) | `docker image inspect` |
| Model | `w11wo/indonesian-roberta-base-sentiment-classifier`, sha `ac452dcb0f4966130bba44f4ee0013bb5d52c282` (lastModified 2023-05-13, MIT); label `0 positive, 1 neutral, 2 negative` | `https://huggingface.co/api/models/<id>`; cache `E:\hf\hub\...\refs\main` |
| ONNX hasil ekspor | `E:\opini-data\models\onnx\indonesian-roberta-sentiment\model.onnx`, sha256 `0894f8034340fd5a8508ac58af6248c3a8046a2653812942a1257873e1368e6e` (499 MB, fp32); `tokenizer.json`, sha256 `d01ab9b1409c34a83d06adb07cce090fd14a3a1c2b5545ad3500e682ac2e87b5` | `sha256sum` |
| Eksportir | `optimum-onnx` (optimum 2.3.0) + torch, Python 3.12 lewat uv | log `E:\opini-data\logs\onnx-export.log` |

Repo HF tidak punya ONNX resmi (siblings hanya pytorch/safetensors/tf), jadi model diekspor sendiri.

## Temuan penting

1. **Driver 591.66 hanya mendukung CUDA 13.1.** Image `nvidia/cuda:13.5.0-*` (yang dipakai CI hugot) ditolak:
   `nvidia-container-cli: requirement error: unsatisfied condition: cuda>=13.5, please update your driver`.
   Solusinya runtime `13.1.2-cudnn-runtime-ubuntu24.04`. ORT 1.32 cuda13 berjalan normal di sana (kompatibel lintas minor 13.x).
   Bila kelak ingin memakai 13.5: [MANUAL] perbarui driver NVIDIA dari situs resmi ke versi yang mendukung CUDA 13.5,
   lalu ubah `ARG CUDA_IMAGE` di `deploy/Dockerfile.gpu`.
2. **optimum ≥ 2.x.** Extra `optimum[exporters]` sudah tidak ada, dan `optimum-cli export onnx` butuh paket
   `optimum-onnx`. Opsi `--revision` tidak dikenali CLI; revisi `main` sama dengan sha di atas (dicek lewat API HF).
   Perintah yang berhasil (sekitar 1 menit):
   `uv run --no-project --python 3.12 --with optimum-onnx --with torch --with onnxruntime optimum-cli export onnx --model w11wo/indonesian-roberta-base-sentiment-classifier --task text-classification E:\opini-data\models\onnx\indonesian-roberta-sentiment`
   (env `HF_HOME=E:\hf`, `UV_CACHE_DIR=E:\uv\cache`). Skrip setara: `ml/export_onnx.py`.
3. **API GitHub `microsoft/onnxruntime` mengembalikan 404** saat dicek, begitu pula URL rilis langsung
   `onnxruntime-linux-x64-gpu_cuda13-1.32.0.tgz`. Aset ORT diambil dari mirror resmi hugot (sama dengan CI hugot),
   dan sha256-nya dicatat di image pada `/opt/opini/ort-mirror.sha256`.
4. Build tag ORT di hugot adalah `ORT` (+cgo), jadi opini-gpu di-build dengan `-tags gpu,ORT`.
   `internal/nlp/hugot_gpu.go` ber-tag `gpu`; stub `stub.go` ber-tag `!gpu` mengembalikan
   `nlp.ErrButuhBuildGPU`. opini.exe (CGO_ENABLED=0) tetap bebas ORT.
5. go.mod repo TIDAK diubah. `go get hugot@v0.9.0 && go mod tidy` hanya dijalankan di build stage Docker.
   Tidy di stage itu juga menaikkan `golang.org/x/exp` ke `v0.0.0-20261124000051-d6646c509b6d` dan
   menambah dependensi transitif hugot (gomlx, onnx-gomlx, ortgenai, onnxruntime/go, klog, flock, go-sentencepiece).
6. hugot hanya mengizinkan satu sesi ORT per proses. Worker antrean `gpu` harus memakai satu
   `nlp.Classifier` bersama dan menutupnya (`Close`) sebelum job LLM (sesuai §2.3).
7. Ada 12 node Memcpy (Sqrt pada attention dijalankan di host). Ini peringatan performa ORT, bukan galat. Peluang
   optimasi berikutnya: ekspor ulang dengan `--optimize O2/O3` atau fp16 untuk menghemat VRAM dan menaikkan throughput.
8. Build context Docker belum punya `.dockerignore` (bukan file milik agen ini). Usul: orkestrator menambahkannya
   (`.git`, `docs/`, `web/static/vendor` bila tidak dibutuhkan) agar build lebih cepat.

## Draf ADR (untuk DECISIONS.md)

**ADR-GPU-1: Jalur encoder = hugot v0.9.0 + ORT 1.32.0 CUDA EP di opini-gpu (runtime CUDA 13.1).**
Konteks: PROMPT §2.2 dan M0b(1) mensyaratkan go/no-go GPU. Keputusan: lulus (43× CPU, CUDAExecutionProvider aktif),
sehingga worker Python tidak diperlukan. Penyimpangan kecil: runtime memakai CUDA 13.1.2, bukan 13.5 seperti CI hugot,
karena driver host 591.66. Build ORT diambil dari mirror rilis hugot. Konsekuensi: hugot v0.9.0 perlu di-pin di go.mod
(oleh orkestrator), dan driver harus diperbarui dulu sebelum menaikkan image CUDA.

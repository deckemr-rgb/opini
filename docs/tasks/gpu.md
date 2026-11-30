# Tugas agen GPU — M0b(1): image opini-gpu + go/no-go encoder ONNX di GPU

Rujukan: PROMPT §2.2–2.3, §6 M0b butir 1, KONSEP §3 & §10. Baca `docs/tasks/00-common.md` dulu.

## File milikmu
`deploy/Dockerfile.gpu`, `internal/nlp/**` (file hugot ber-tag `//go:build gpu`; stub non-gpu tanpa tag
gpu yang mengembalikan galat "butuh build gpu"), `cmd/opini/cmd_bench.go`, `internal/bench/**`, `docs/BENCH.md`,
`ml/export_onnx.py` (atau perintah uv terdokumentasi), `docs/tasks/gpu-hasil.md` (catatan).

## Wajib
1. Cek versi terbaru hugot (`github.com/knights-analytics/hugot`) di pkg.go.dev / GitHub releases + README:
   cara build dengan ORT + CUDA di Linux (biasanya butuh `libonnxruntime.so` GPU + CUDA/cuDNN di image; hugot
   punya Dockerfile/contoh resmi — ikuti itu). JANGAN mengubah go.mod repo utama: build image memakai
   `go get github.com/knights-analytics/hugot@<versi>` DI DALAM Docker build stage (salin repo lalu `go get` +
   `go mod tidy` di dalam container) — laporkan versi di deps_needed agar orkestrator mem-pin-nya nanti.
   Driver host 591.66 (mendukung CUDA 13.x). Base image runtime: `nvidia/cuda:<versi>-cudnn-runtime-ubuntu24.04`
   yang cocok dengan build ORT GPU yang dipakai hugot; verifikasi tag ada di Docker Hub.
2. `docker run --rm --gpus all nvidia/cuda:<tag> nvidia-smi` harus berjalan (tempel output). Gagal → tulis
   instruksi [MANUAL] perbarui driver.
3. Ekspor `w11wo/indonesian-roberta-base-sentiment-classifier` ke ONNX. Verifikasi ID & revisi via API HF
   (`https://huggingface.co/api/models/<id>`), cek dulu apakah sudah ada file ONNX resmi. Bila belum:
   `uv run --with "optimum[exporters]" --with "torch" optimum-cli export onnx --model <id> --task
   text-classification E:\opini-data\models\onnx\indonesian-roberta-sentiment` (env HF_HOME=E:\hf,
   UV_CACHE_DIR=E:\uv\cache; jalankan di latar dengan log ke `E:\opini-data\logs\onnx-export.log`). Pastikan
   `tokenizer.json` ikut ada. Bila optimum terbaru bermasalah, gunakan `torch.onnx.export` + tokenizers.
4. `internal/nlp` (tag gpu): pipeline klasifikasi teks hugot dengan ORT, opsi CUDA EP. Fungsi
   `ClassifyBatch(texts []string) ([]Label, error)`.
5. `opini bench encoder --device cpu|cuda --n 2000 --batch 64` (build gpu) mengukur post/detik. Image
   `opini-gpu` dibangun dari `deploy/Dockerfile.gpu` (multi-stage: build linux/amd64 `-tags gpu`), dijalankan
   `docker run --rm --gpus all -v E:/opini-data/models:/models opini-gpu:dev bench encoder ...` untuk CPU dan CUDA.
   Build image di latar belakang dengan log ke `E:\opini-data\logs\build-opini-gpu.log`.
6. LULUS hanya bila log ORT menunjukkan `CUDAExecutionProvider` aktif DAN throughput CUDA ≥ 5× CPU. Tempel
   kedua angka + potongan log di `docs/BENCH.md` beserta mode daya (`powercfg /getactivescheme`), status AC,
   suhu & clock GPU (`nvidia-smi --query-gpu=temperature.gpu,clocks.sm,power.draw --format=csv`).
7. Bila gagal setelah 2 percobaan serius: buat worker Python `workers/python/onnx_gpu_worker.py` dengan
   `onnxruntime-gpu` (uv, kontrak JSONL), ukur, dan tulis draf ADR di `docs/tasks/gpu-hasil.md` (orkestrator
   memindahkannya ke DECISIONS.md).
8. Catat versi (hugot, ORT, image CUDA digest, model HF id+revisi+sha) di `docs/tasks/gpu-hasil.md`.

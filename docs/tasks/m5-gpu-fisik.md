# M5 · Uji GPU fisik

Pada 3 Desember 2026, dua jalur River dijalankan secara berurutan pada NVIDIA GeForce RTX 4060 Laptop GPU 8 GB, driver Windows 591.66, CUDA 13.1 dan image `opini-gpu:m5` (ID `d13c4faccd42`). Data berasal dari fixture sintetis di PostgreSQL terpisah. Selama pengujian worker utama yang antreannya kosong dijeda dan hanya satu worker fixture berjalan. Setelahnya Ollama uji di 11437 melepas model, proses uji berhenti, dan worker utama kembali berstatus running. Ollama asli di 11434 tetap tersedia.

| Jalur | Hasil | Waktu | Puncak VRAM seluruh perangkat | Puncak utilisasi |
|---|---|---:|---:|---:|
| Sebelum inferensi | Desktop Windows aktif | 53 detik sampel | 1.651 MiB | 40% |
| Generasi satu klaim brief | SEA-LION E2B Q4_K_M, 36/36 layer ke GPU | 9,52 detik job River | 3.166 MiB | 92% |
| Verifikasi klaim | mDeBERTa XNLI, entailment 0,847, ambang 0,70 | 53,82 detik job River termasuk pemuatan dingin dan alih pemilik | 3.738 MiB | 71% |
| Analisis opini enam post | 6/6 lengkap, satu post kalibrasi | 40,76 detik ditagihkan, uji 51,18 detik | 3.377 MiB | 90% |

Worker mencatat `device=cuda` serta pergantian lease dari `llm` ke `encoder` pada instans yang sama. Saat verifikasi, peta memori proses worker memuat `/usr/lib/libonnxruntime_providers_cuda.so`. Setelah job opini, API Ollama melaporkan `size_vram=1580854147` byte, sama dengan ukuran model. Pengambilan sampel VRAM memakai `nvidia-smi` setiap 500 ms dan mencakup proses desktop lain. Pengujian ini mengukur satu rangkaian dingin, sehingga waktu tersebut belum merupakan tolok ukur throughput atau akurasi populasi.

Pada brief final ada enam sitasi lulus dan keenam halaman bukti menghasilkan HTTP 200. Pembuatan PDF dan DOCX berhasil. Pemeriksaan tema mula-mula gagal karena CSS Tailwind di worktree baru belum dibangun. Setelah kompilasi CSS sesuai `tasks.ps1 gen`, uji tampilan pada brief yang sama lulus dalam 3,46 detik, termasuk tampilan terang dan gelap.

Log lokal berada di `E:\opini-data\logs\m5-fisik-{brief,render,opini}.log`, `m5-fisik-ollama.err.log`, serta `m5-fisik-vram.csv`. Bukti tampilan dan dokumen berada di `E:\opini-data\tmp\m5-fisik-bukti`. Basis data fixture brief disimpan pada container berhenti `opini-test-fisik-pg`. Untuk mengulang jalur opini gunakan `TestOpinionRiverOllamaLive` dengan image pekerja GPU, endpoint Ollama uji di host dan `OPINI_TEST_PHYSICAL_GPU=1`. Gunakan satu pemilik GPU selama pengukuran.

## Verifikasi ulang pada image M6

Pada 3 Desember 2026 pukul 14.53–14.57 WIB, pekerja River diuji dengan image M6 final `sha256:48fd30108ce361bccce69bda6b4e8664985cc73a36512f62fc49f215b5ea0286`. Dua database fixture terisolasi telah bermigrasi hingga `00016_retention.sql`. Pemeriksaan awal menemukan nol job GPU aktif dan nol pencarian berjalan pada instalasi utama. Satu worker fixture memakai GPU pada satu waktu.

| Jalur image final | Hasil | Waktu terukur |
|---|---|---:|
| Opini pencarian/survei | Keenam post memiliki keluaran, termasuk satu post kalibrasi. Seluruh 1.580.854.147 byte model tercatat pada VRAM. | 19,15 detik ditagihkan, 31,05 detik keseluruhan tes |
| Generasi satu klaim brief | SEA-LION yang sudah hangat menghasilkan klaim dalam satu percobaan. | 0,78 detik job |
| Entailment ONNX | CUDAExecutionProvider, skor 0,847 pada ambang 0,70. | 88,54 detik job, termasuk persiapan dingin |
| Persetujuan dan bukti brief | Status final, enam sitasi lulus, PDF dan DOCX terbentuk, tampilan terang dan gelap teruji. | 135,78 detik keseluruhan tes |

Worker GPU menerima Host Docker lokal pada pemeriksaan DB primer, kemudian log merekam pergantian lease dari LLM ke encoder. Proses memuat `libonnxruntime_providers_cuda.so`. ORT juga melaporkan 38 operasi salin pada graph CUDA. Selama inferensi singkat ini, puncak VRAM seluruh perangkat tercatat 3.091 MiB untuk opini dan 3.780 MiB pada jendela NLI. Database uji memperlihatkan nol baris `river_leader` dengan hanya worker GPU aktif, dan kedua job brief selesai pada percobaan pertama. Saat worker pertama kali dinyalakan sebelum migrasi fixture, ia melaporkan koordinator GPU belum tersedia. Worker uji itu dihentikan dan dimulai kembali setelah migrasi sebelum menjalankan kedua job.

Satu uji opini pendahuluan dengan tag bergerak `opini-gpu:m6` juga lulus 6/6 dalam 14,94 detik tagihan. Hasil pada tabel berasal dari image final yang dikunci berdasarkan digest. Setelah pengujian, worker utama berstatus `running, paused=false`, Ollama asli pada 11434 merespons dan instance uji pada 11437 dihentikan. Basis data fixture brief disimpan pada container berhenti `opini-test-m6-gpufinal-pg`.

Log E: berada di `E:\opini-data\logs\m6-gpu-opini-final.log`, `m6-gpu-brief.log`, `m6-gpu-worker.log`, `m6-gpu-ollama.err.log` dan `m6-gpu-vram.csv`. Bukti dokumen serta tangkapan layar berada di `E:\opini-data\tmp\m6-gpu-brief`.

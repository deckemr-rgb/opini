# VERSIONS — dependensi, tool, aset ter-pin

Semua versi dicek 2026-12-01. Lisensi modul Go dibaca dari file LICENSE di `E:\go\pkg\mod\<modul>@<versi>`.
sha256 dihitung sendiri dari file lokal (`sha256sum` / `Get-FileHash`). "-" = tidak relevan (modul Go
diverifikasi lewat `go.sum`).

## Modul Go langsung (`go.mod`)

| Nama | Versi | Tanggal cek | URL sumber | Lisensi | sha256 |
|---|---|---|---|---|---|
| github.com/a-h/templ | v0.3.1118 | 2026-12-01 | https://github.com/a-h/templ | MIT | - (go.sum) |
| github.com/chromedp/chromedp | v0.24.1 | 2026-12-01 | https://github.com/chromedp/chromedp | MIT | - (go.sum) |
| github.com/gocolly/colly/v2 | v2.3.0 | 2026-12-01 | https://github.com/gocolly/colly | Apache-2.0 | - (go.sum) |
| github.com/jackc/pgx/v5 | v5.13.0 | 2026-12-01 | https://github.com/jackc/pgx | MIT | - (go.sum) |
| github.com/klauspost/compress | v1.20.5 | 2026-12-01 | https://github.com/klauspost/compress | BSD-3-Clause (+ Apache-2.0/MIT untuk subpaket tertentu) | - (go.sum) |
| github.com/markusmobius/go-trafilatura | v1.12.2 | 2026-12-01 | https://github.com/markusmobius/go-trafilatura | Apache-2.0 | - (go.sum) |
| github.com/pgvector/pgvector-go (+ /pgx) | v0.4.1 | 2026-12-01 | https://github.com/pgvector/pgvector-go | MIT | - (go.sum) |
| github.com/pressly/goose/v3 | v3.30.2 | 2026-12-01 | https://github.com/pressly/goose | MIT | - (go.sum) |
| github.com/riverqueue/river | v0.51.2 | 2026-12-01 | https://github.com/riverqueue/river | MPL-2.0 | - (go.sum) |
| github.com/riverqueue/river/riverdriver/riverpgxv5 | v0.51.2 | 2026-12-01 | https://github.com/riverqueue/river | MPL-2.0 | - (go.sum) |
| golang.org/x/crypto | v0.59.0 | 2026-12-01 | https://go.googlesource.com/crypto | BSD-3-Clause | - (go.sum) |
| golang.org/x/image | v0.48.0 | 2026-12-01 | https://go.googlesource.com/image | BSD-3-Clause | - (go.sum) |
| golang.org/x/sync | v0.25.0 | 2026-12-01 | https://go.googlesource.com/sync | BSD-3-Clause | - (go.sum) |
| golang.org/x/sys | v0.50.0 | 2026-12-01 | https://go.googlesource.com/sys | BSD-3-Clause | - (go.sum) |
| golang.org/x/term | v0.48.0 | 2026-12-01 | https://go.googlesource.com/term | BSD-3-Clause | - (go.sum) |

## Tool

| Nama | Versi | Tanggal cek | URL sumber | Lisensi | sha256 (binary lokal) | Lokasi |
|---|---|---|---|---|---|---|
| Go | 1.27.4 windows/amd64 | 2026-12-01 | https://go.dev/dl/ | BSD-3-Clause | zip: `178ab98950ac69ab25069307dc6ade79f3816e414cce95b4da166a115cde1e7e`; go.exe: `8328d44e29aafb5779e4424c639fa18cbd0a437cf71faa0b0f1ccc7b2c6fb98c` | `E:\tools\go` |
| templ | v0.3.1118 | 2026-12-01 | https://github.com/a-h/templ | MIT | `d9f9cc45bc0cc7490650d186ea811d338c8051953a328072cacf7ae3c52fa1bf` | `E:\go\bin\templ.exe` |
| staticcheck | 2026.2.2 (0.8.2) | 2026-12-01 | https://staticcheck.dev | MIT | `943d5c3833b3fe210954fec8ba2f5e484e9f2f33d7282b05cb7bb09ef6139afa` | `E:\go\bin\staticcheck.exe` |
| tailwindcss (standalone) | v4.3.5 | 2026-12-01 | https://github.com/tailwindlabs/tailwindcss/releases/download/v4.3.5/tailwindcss-windows-x64.exe | MIT | `2803583268c53f4713e89943e211081fddb186c0a4a7d07b5c342c6ae853ec95` (diverifikasi `tasks.ps1 setup`) | `bin\tailwindcss.exe` |
| yt-dlp | 2026.11.23 | 2026-12-01 | https://github.com/yt-dlp/yt-dlp | Unlicense | `dbd5efcc161ba1ecee78f356229c96a6f98e522d7a7d4c81c1fd97a673808c2f` | `E:\uv\bin\yt-dlp.exe` |
| uv | 0.12.0 | 2026-12-01 | https://github.com/astral-sh/uv | MIT / Apache-2.0 | `268cd62b99395eb53825795518e067e4b27ec4b445175df343824689f307c807` | C: (hermes, ADR-004 "!") |
| Node.js | v22.23.0 | 2026-12-01 | https://nodejs.org | MIT | `17347995af08dadcc73a1a154f0942559fbc3f37b9ba57d4576b4d2bcb2834a2` | C: (hermes, ADR-004 "!") |
| ffmpeg (gyan.dev full_build) | 8.1.1 | 2026-12-01 | https://www.gyan.dev/ffmpeg/builds/ | GPL-3.0 (full build) | `09948d4cdd0650da6ff5a87577469f2a218dc2615ae379f8f734d24c49de0f73` | C: (WinGet, ADR-004 "!") |
| Docker Desktop (engine) | 29.8.2 | 2026-12-01 | https://www.docker.com/products/docker-desktop/ | Docker Subscription Service Agreement | - | VHDX di `E:\DockerDesktopWSL` (ADR-003) |
| whisper.cpp whisper-server (CUDA prebuilt, `whisper-cublas-12.4.0-bin-x64.zip`) | v1.9.2 (rilis 2026-08-04) | 2026-12-01 | https://github.com/ggml-org/whisper.cpp/releases/tag/v1.9.2 | MIT | zip: `443110ddaad70d4290ab2e77179e31cf712035bbc4fad56bb4519a90c917b39c` (cocok dengan digest halaman rilis); whisper-server.exe: `d1bf781d1614ed159dd3b915e3e42e615457811e00df3d917eac6ab46821dde5`; whisper.dll: `566a333465a90e6b2c28881b843dab75056c067d2f5f4d8ecdeff85580fdf1b1`; ggml-cuda.dll: `2a4b77087c9f32ccb4e64d4e0ad8fb86b547dce884b5e2ea2f784de8742a0811` | `E:\opini-data\tools\whisper\v1.9.2\cublas-12.4.0\Release` (CUDA runtime 12.4 dibundel; v1.9.3–v1.9.6 tanpa aset biner) |
| Ollama | 0.40.19 | 2026-12-01 | https://ollama.com (OllamaSetup.exe, ditandatangani Ollama Inc.) | MIT | installer `8B5714E2516809BD8B95D136D42846DF2D98B87DF514CD5508EB69B5E5F43143` | `E:\Ollama` (`/DIR="E:\Ollama"`), model di `E:\opini-data\models\ollama` |

## Model whisper (GGML, M0b(4))

Sumber: HF `ggerganov/whisper.cpp` revisi `5359861c739e955e79d9a303bcbc70fb988958b1` (lastModified 2024-10-29),
lisensi MIT (cardData HF). sha256 = LFS oid dari API HF `tree/<rev>`, dicocokkan dengan `sha256sum` berkas lokal.
Lokasi: `E:\opini-data\models\whisper\`. URL unduh: `https://huggingface.co/ggerganov/whisper.cpp/resolve/<rev>/<berkas>`.

| Berkas | Ukuran (byte) | Tanggal cek | Lisensi | sha256 |
|---|---|---|---|---|
| ggml-large-v3-turbo-q5_0.bin | 574.041.195 | 2026-12-01 | MIT | `394221709cd5ad1f40c46e6031ca61bce88931e6e088c188294c6d5a55ffa7e2` |
| ggml-large-v3-turbo-q8_0.bin | 874.188.075 | 2026-12-01 | MIT | `317eb69c11673c9de1e1f0d459b253999804ec71ac4c23c17ecf5fbe24e259a1` |
| ggml-small.bin | 487.601.967 | 2026-12-01 | MIT | `1be3a9b2063867b937e64e2ec7483364a79917e157fa98c5d94b5c1fffea987b` |

## Vendor JS & ikon (`web/static/vendor`)

| Nama | Versi | Tanggal cek | URL sumber | Lisensi | sha256 |
|---|---|---|---|---|---|
| htmx | 2.0.11 | 2026-12-01 | https://github.com/bigskysoftware/htmx | 0BSD | `d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717` (htmx-2.0.11.min.js) |
| htmx-ext-sse | 2.2.4 | 2026-12-01 | https://github.com/bigskysoftware/htmx-extensions | 0BSD | `98a46496de0c3605fbffdce9167ba427bdd9553184f83f149c261891a92c0136` (htmx-ext-sse-2.2.4.js) |
| @alpinejs/csp | 3.17.5 | 2026-12-01 | https://github.com/alpinejs/alpine | MIT | `48c170c92032e527cbae71b8ce75cf1f96ca06fa869a6120ef0fe438d8e92c36` (alpine-csp-3.17.5.min.js) |
| echarts | 6.1.0 | 2026-12-01 | https://github.com/apache/echarts | Apache-2.0 | `b66b25aeb4df84e33199dc21694014d336d222cbd9deb0e5a7c14bd6aa0d0fd0` (echarts-6.1.0.min.js) |
| echarts-wordcloud | 2.1.0 | 2026-12-01 | https://github.com/ecomfe/echarts-wordcloud | ISC | `7b6f0d55971d9de5913120c7ce6342f3551efd00b4a1df8a50f08385bb25f155` (echarts-wordcloud-2.1.0.min.js) |
| lucide-static (sprite, SUMBER penuh upstream) | 1.84.0 | 2026-12-01 | https://github.com/lucide-icons/lucide | ISC | `c6b4c8056a764cc337af02ced91bc2f89d5e9e71504aa985909e472a041335e6` (`internal/tools/spritesubset/testdata/lucide-sprite-1.84.0.svg`; tidak dilayani, hanya masukan spritesubset — pin `srcSHA`) |
| lucide-static (sprite SUBSET, dilayani) | 1.84.0 | 2026-12-01 | turunan baris di atas: `go run ./internal/tools/spritesubset` (cek: `-check`) | ISC | `6a75d3d8b888ed29c3681167de4c1922dac3b35fbeef60fed35c08c4b73ebb8a` (`web/static/vendor/lucide-sprite-1.84.0.svg`) |
| axe-core | 4.14.1 | 2026-12-01 | https://github.com/dequelabs/axe-core | MPL-2.0 | `29348999450cdf2849a8e70b7912fc2da85a849da39c0d0d5394f51d4a9ed95c` (axe-core-4.14.1.min.js) |

## Font (`web/static/fonts`)

| Nama | Versi | Tanggal cek | URL sumber | Lisensi | sha256 |
|---|---|---|---|---|---|
| @fontsource/plus-jakarta-sans latin 400 | 5.3.0 | 2026-12-01 | https://github.com/fontsource/font-files | OFL-1.1 | `221a4135d06a4b33abbd535e9a0da4e565d19545ddd9267c4e678a916d54d9b6` |
| @fontsource/plus-jakarta-sans latin 500 | 5.3.0 | 2026-12-01 | https://github.com/fontsource/font-files | OFL-1.1 | `bad081c8dbc15aed6c5e4cde5461914f7b3bdc295b7a7aed177e4beddb79bffa` |
| @fontsource/plus-jakarta-sans latin 600 | 5.3.0 | 2026-12-01 | https://github.com/fontsource/font-files | OFL-1.1 | `8872bb5c9111df9bd3162c2394aee6354d782b13408a4dd5bbf65c48207206e6` |
| @fontsource/plus-jakarta-sans latin 700 | 5.3.0 | 2026-12-01 | https://github.com/fontsource/font-files | OFL-1.1 | `2050755bf475817c96ac7d914c7f07cc3c2d11ff4b3fb4747b8d41de584aad17` |
| @fontsource/plus-jakarta-sans latin 800 | 5.3.0 | 2026-12-01 | https://github.com/fontsource/font-files | OFL-1.1 | `5f301a8ef9c266c8b596e6793d3cc826daeff9849c5af035f5386439137955ad` |

## Image Docker

| Nama | Versi/tag | Tanggal cek | URL sumber | Lisensi | Digest |
|---|---|---|---|---|---|
| pgvector/pgvector | pg17 (PostgreSQL 17.12, pgvector 0.8.7) | 2026-12-01 | https://hub.docker.com/r/pgvector/pgvector | PostgreSQL License | `sha256:b513c48566e4777cd3370451400000c78eda6a08131d68f4c31d4a76f27bd8fd` |
| curlimages/curl | 8.23.0 | 2026-12-01 | https://hub.docker.com/r/curlimages/curl | curl (MIT-like) | `sha256:3fb7e13e5d179a845c97d78204f3f1064d1907037f26a3ebf91710571151fd93` |
| digitalmethodsinitiative/4cat | v1.58 (profil research) | 2026-12-01 | https://hub.docker.com/r/digitalmethodsinitiative/4cat | MPL-2.0 | belum di-pull |
| postgres | 17 (DB 4CAT, profil research) | 2026-12-01 | https://hub.docker.com/_/postgres | PostgreSQL License | belum di-pull |
| memcached | alpine (profil research) | 2026-12-01 | https://hub.docker.com/_/memcached | BSD-3-Clause | belum di-pull |
| heartexlabs/label-studio | 1.23.2 (profil annotate) | 2026-12-01 | https://hub.docker.com/r/heartexlabs/label-studio | Apache-2.0 | belum di-pull |

Catat digest image profil research/annotate (`docker image inspect --format '{{index .RepoDigests 0}}' <image>`)
saat pertama kali di-pull.

## Tambahan agen TELEGRAM (M1)

| Nama | Versi | Tanggal cek | URL sumber | Lisensi | Catatan |
|---|---|---|---|---|---|
| github.com/gotd/td | v0.166.1 | 2026-12-01 | https://proxy.golang.org/github.com/gotd/td/@latest → https://github.com/gotd/td/releases/tag/v0.166.1 (commit a45380bc) | MIT | rilis stabil terbaru (v0.167.0-alpha.0 dilewati); transitif via `go get` per paket (tanpa `go mod tidy` agar hugot/tag gpu tidak ikut). Kompilasi paket `tg` butuh RAM besar — bila "out of memory" pakai `GOGC=25 go build -p 1 -gcflags='all=-c=1'` |

## Tambahan agen GEO (M1, geoparse)

| Nama | Versi | Tanggal cek | URL sumber | Lisensi | Catatan |
|---|---|---|---|---|---|
| cahyadsn/wilayah (gazetteer ADM1/ADM2) | commit `c2eff0881e3c75b8822f8c84ea9d23affc11aadb` (`db/wilayah.sql`, Kepmendagri 300.2.2-2138/2025, last edit 2026-02-13) | 2026-12-01 | https://github.com/cahyadsn/wilayah | MIT (dicek via GitHub API `/license` + header file; salinan `internal/geo/LICENSE-wilayah.txt`) | sha256 `wilayah.sql` = `c4c3396d9380d4edee072af1d9dff83573b574d7cd00a6562cf82e200e954031`; hanya level 1-2 (38 provinsi + 514 kab/kota, 14 KB) diekstrak ke `internal/geo/wilayah.tsv` dan disematkan (`go:embed`) — tidak perlu unduhan saat setup. Alias & daftar kata umum disusun sendiri di `internal/geo/geo.go`. |

## Tambahan agen E5 (M0b(2): embedding, kandidat NER/NLI)

### Dependensi image `opini-gpu` (hanya di stage build `deploy/Dockerfile.gpu`, bukan `go.mod` repo)

| Nama | Versi | Tanggal cek | URL sumber | Lisensi | Catatan |
|---|---|---|---|---|---|
| github.com/gomlx/go-huggingface | v0.4.41 (commit `df777b3e22db1cbe96d902ce4f1e06aec1fd7877`, tag 2026-11-24) | 2026-12-01 | https://proxy.golang.org/github.com/gomlx/go-huggingface/@v/v0.4.41.info | Apache-2.0 | dipin via ARG `GOHF_VERSION`. v0.4.40 (bawaan hugot v0.9.0) men-tokenisasi Unigram secara serakah sehingga hasilnya berbeda dari HF tokenizers. v0.4.41 memakai Viterbi. Ikut menaikkan gomlx v0.28.39 → v0.28.40. Lihat BENCH.md M0b(2) |

### Model (dipakai)

| Model | Revisi HF (sha) | Tanggal cek | Lisensi | Berkas | sha256 | Lokasi |
|---|---|---|---|---|---|---|
| intfloat/multilingual-e5-small | `614241f622f53c4eeff9890bdc4f31cfecc418b3` (lastModified 2026-04-02) | 2026-12-01 | MIT | `onnx/model.onnx` (470.268.510 B, ONNX resmi, fp32) | `ca456c06b3a9505ddfd9131408916dd79290368331e7d76bb621f1cba6bc8665` | `E:\opini-data\models\onnx\multilingual-e5-small\` |
| 〃 | 〃 | 〃 | 〃 | `onnx/tokenizer.json` (17.082.730 B) | `0b44a9d7b51c3c62626640cda0e2c2f70fdacdc25bbbd68038369d14ebdf4c39` | 〃 |
| 〃 | 〃 | 〃 | 〃 | `onnx/config.json`, `tokenizer_config.json`, `special_tokens_map.json` | lihat baris di bawah tabel | 〃 |

sha256 berkas kecil e5 (dari `sha256sum`, log `E:\opini-data\logs\m0b-e5-download-*.log`):
`config.json` `bbb7c1333fc4b3e27fbc9cd5d2070aabcc1d4dfb99917c3633e772f97545a6b6`,
`tokenizer_config.json` `a1d6bc8734a6f635dc158508bef000f8e2e5a759c7d92f984b2c86e5ff53425b`,
`special_tokens_map.json` `d05497f1da52c5e09554c0cd874037a083e1dc1b9cfd48034d1c717f1afc07a7`.
Referensi Python: transformers 5.24.1 + torch 2.15.0+cpu (uv, cache `E:\uv\cache`; bobot `model.safetensors` revisi yang sama di `E:\hf`).

### Kandidat NLI multibahasa (zero-shot, belum diunduh)

Dicek lewat `https://huggingface.co/api/models/<id>?blobs=true` pada 2026-12-01.

| Model | Revisi (sha) | Lisensi | Bahasa `id`? | ONNX resmi di repo | Ukuran | Catatan |
|---|---|---|---|---|---|---|
| **MoritzLaurer/mDeBERTa-v3-base-xnli-multilingual-nli-2mil7** (REKOMENDASI) | `b5113eb38ab63efdd7f280f8c144ea8b13f978ce` | MIT | ya (27 bahasa, termasuk `id`) | ya: `onnx/model.onnx` 1.116.115.065 B (sha256 `e9238a33e07411eae1d1cef1d5f22e5f556717ce586c827581bb59598a45fe37`), `onnx/model_quantized.onnx` 338.679.133 B (sha256 `18307c3bcb5d896a624c077af061b259d341829f3d13c8b3d49a044e28d4fe6a`) | safetensors 557.652.046 B | `tokenizer.json` (Unigram/SentencePiece) ada di root, jadi butuh go-huggingface ≥ v0.4.41. Dilatih NLI 2,7 juta pasangan termasuk bahasa Indonesia. Cocok untuk pipeline `ZeroShotClassification` hugot |
| MoritzLaurer/mDeBERTa-v3-base-mnli-xnli | `8adb042d524ecd5c26d3e3ba0e3fbcf7e2d0864c` | MIT | tidak tercantum (16 bahasa XNLI) | ya (`onnx/model.onnx` 1,12 GB, sha256 `7d39629484bdad052176a0cff26ffe408d8c2b69c7abd242716fee320badd661`) | 558 MB | cadangan. XNLI tidak memuat bahasa Indonesia (hanya transfer lintas bahasa) |
| MoritzLaurer/multilingual-MiniLMv2-L6-mnli-xnli | `0a71e92a985b6e1ad1828cf67ce9c459639c1dca` | MIT | tidak tercantum | ya (`onnx/model.onnx` 428 MB, sha256 `79f8cda2b1230585a95ea0514a6f1bd21c5c986ba0529bb3261213a3e195fa6e`) | 428 MB | opsi ringan/cepat, akurasi lebih rendah |

### Kandidat NER Indonesia (belum diunduh)

| Model | Revisi (sha) | Lisensi | ONNX resmi | Ukuran | Label | Catatan |
|---|---|---|---|---|---|---|
| **cahya/bert-base-indonesian-NER** (REKOMENDASI) | `a3a3fa494cf7555ef87f446af5e826de3ed181c0` | MIT | tidak (hanya `pytorch_model.bin`, `vocab.txt`, tanpa `tokenizer.json`) | 442.643.905 B | 39 label BIO gaya OntoNotes/NERGrit: PER, ORG, GPE, LOC, FAC, EVT, DAT, MON, LAW, NOR, … | ±131 rb unduhan/bulan, paling banyak dipakai. Perlu ekspor `optimum-cli export onnx --task token-classification` (optimum menulis `tokenizer.json` WordPiece dari `vocab.txt`), lalu pin revisi. WordPiece tidak terkena bug Unigram |
| cahya/xlm-roberta-base-indonesian-NER | `e5e2bcbe23f1cffcea7119f4da833b3f49a7f913` | **tidak dicantumkan** | tidak | 1,11 GB | 39 label sama | tanpa lisensi → jangan dipakai |
| w11wo/indonesian-roberta-base-nerp-tagger | `3d990bf192f78cdb54944a3c1130d58636e49cf3` | MIT | tidak (ada `tokenizer.json`) | 496 MB | NERP IndoNLU: PPL/PLC/EVT/IND/FNB | label kasar, 49 unduhan; cadangan |
| hathappend/cahya-bert-base-indonesian-ner-onnx | `edc20b63da11d3589af2f0228496589b346d0c26` | **tidak dicantumkan** | ya (hanya `model_quantized.onnx` 110 MB, pihak ketiga) | 110 MB | 39 label cahya | ekspor pihak ketiga tanpa lisensi, jadi lebih baik ekspor sendiri |
| Davlan/xlm-roberta-base-ner-hrl | `253f557bd8249b8515114cfd7f71974fe5fa4d2f` | AFL-3.0 | tidak (tanpa `tokenizer.json`) | 1,11 GB | PER/ORG/LOC/DATE | 10 bahasa high-resource, **tanpa** bahasa Indonesia |
| Babelscape/wikineural-multilingual-ner | `bed6ee7a45d2827b6c90a4fd7983f0241ae0a5c1` | CC-BY-NC-SA-4.0 | tidak | 709 MB | PER/ORG/LOC/MISC | non-komersial dan tanpa bahasa Indonesia, jadi ditolak |

Rekomendasi: NLI memakai **mDeBERTa-v3-base-xnli-multilingual-nli-2mil7**. Coba `model_quantized.onnx` di CPU, dan fp32 `model.onnx` di CUDA (1,1 GB VRAM).
NER memakai **cahya/bert-base-indonesian-NER**, diekspor sendiri ke ONNX. Bench singkat NER/NLI belum dijalankan (di luar cakupan smoke M0b(2)).

## Model LLM SEA-LION (M0b(3), Ollama)

Dipasang orkestrator 2026-12-01. `ollama pull hf.co/aisingapore/...` berulang kali gagal di CDN Xet
("max retries exceeded"), jadi GGUF **diunduh langsung** dari Hugging Face pada revisi yang di-pin ke
`E:\opini-data\models\gguf\`, sha256-nya dicocokkan dengan LFS oid di HF, lalu didaftarkan dengan
`ollama create <nama> -f Modelfile-<nama>` (Modelfile: `FROM <gguf>` + `PARAMETER num_ctx 4096`;
file ada di folder yang sama). Nama lokal inilah yang dipakai `OPINI_LLM_MODEL` / `opini bench llm --model`.

| Nama lokal Ollama | Repo HF @ revisi | File GGUF (sha256 = LFS oid) | Digest Ollama | Arsitektur | Lisensi |
|---|---|---|---|---|---|
| `sealion-e2b:q4_k_m` (**bawaan**, ADR-014) | `aisingapore/Gemma-SEA-LION-v5-E2B-GGUF` @ `159dcc2fe2b9d998339dd36fc5721abe2f28c3a5` | `Gemma-SEA-LION-v5-E2B-Q4_K_M.gguf`, 3.427.875.808 B, `f526c36f5df7733c3bc346ba19ca2b25c6a5d34bb972a8e200699d45504fd76e` | `22939310518445e1f147e4eac428e970a34cc9a8bd2532e11524720ab1d65645` | gemma4, 4,6B (E2B), renderer/parser gemma4 bawaan Ollama, thinking (default true → wajib `think:false`) | MIT (kartu model HF) |
| `sealion-9b:q4_k_m` | `aisingapore/Qwen-SEA-LION-v5-9B-GGUF` @ `6f9870153062fd342795e235ea4ab1e4ece13833` | `Qwen-SEA-LION-v5-9B-Q4_K_M.gguf`, 5.780.092.064 B, `3195c10774580dc2ae8f0135b94bfefb0f4d0866d0aed797ad7837437783c107` | `a09a69979a6cc11b51050822fa31553568141cf84491c915adfaf16831db63a4` | qwen35, 9,2B, template chat dari GGUF, thinking (wajib `think:false`) | MIT (kartu model HF) |

Digest Ollama dibaca dari `GET /api/tags`. Setelan server (env pengguna): lihat ADR-014.

## Tambahan agen M3 fine-tune (multihead sentimen + emosi, 2026-12-02)

Model dan data untuk `ml/finetune_multihead.ipynb` (dijalankan pengguna di Kaggle, [MANUAL]). Hasilnya
(`E:\opini-data\models\onnx\indobertweet-multihead\`) belum ada; sha256-nya tercatat di `SHA256SUMS` dan
`heads.json` folder itu setelah dijalankan.

### Model dasar

| Model | Revisi HF (sha) | Tanggal cek | Lisensi | Berkas | sha256 / blob | Catatan |
|---|---|---|---|---|---|---|
| indolem/indobertweet-base-uncased | `32e28c05b47e33b6675d2670a1745c50a65e987a` (lastModified 2021-09-18) | 2026-12-02 | Apache-2.0 (kartu model HF, tag `license:apache-2.0`) | `pytorch_model.bin` (444.780.374 B) | `0458da00a6c97795f5ada15c8c430871e33b400d81a72059a5ee2f28ce272202` | diunduh notebook di Kaggle (tidak ada safetensors/ONNX/tokenizer.json resmi) |
| 〃 | 〃 | 〃 | 〃 | `vocab.txt` (235.395 B) | `1c492f12ad395806f313d89806ab91c5b99938c4eff7f964b1f3a414666a29b6` | WordPiece uncased, vocab 31.923; `tokenizer.json` dibangun transformers dari berkas ini |
| 〃 | 〃 | 〃 | 〃 | `config.json` (1.101 B) | `aad42ac5e0c6790dec18d3a27ef444834c172499c2e576596e75119fc3d23c19` | BERT-base |

`tokenizer.json` hasil konversi transformers 5.25.0 / tokenizers 0.23.3 (lokal, untuk smoke): sha256
`068a96671777e643fa986d4791570cb8cdee705624ee62152fc121bb4c05f790` (BertNormalizer lowercase, BertPreTokenizer, WordPiece).

### Dataset (IndoNLU, commit dipin)

Sumber: https://github.com/IndoNLP/indonlu commit `ce728f6926a36174b9923dfe49d6a6839b6e9bb7` (master, dicek
2026-12-02 via GitHub API). **Lisensi:** berkas `LICENSE` repo = **Apache-2.0** (GitHub API `license.spdx_id`);
badge README dan kartu dataset HF `indonlp/indonlu` (revisi `939bfb4e87cd0f4f717f4222ec19c55cdc302982`) menyebut
**MIT**. Keduanya permisif; dicatat apa adanya. Sitasi wajib: Wilie dkk. (AACL-IJCNLP 2020); SmSA (Purwarianti &
Crisdayanti 2019); EmoT (Saputri dkk. 2018).

| Berkas (`dataset/…`) | Baris | sha256 |
|---|---|---|
| `smsa_doc-sentiment-prosa/train_preprocess.tsv` | 11.000 | `50f38ceed9b31521bf1581e126620532cc9b790712938159a2cdcf6906977a9b` |
| `smsa_doc-sentiment-prosa/valid_preprocess.tsv` | 1.260 | `6ab41ddc9d58a35086f05ebd2e209c74cb03d87d4f51d6abdfba674eafbefa74` |
| `smsa_doc-sentiment-prosa/test_preprocess.tsv` | 500 | `4e8016daa8e4e1b193f2a28a79d3a7804dd4e3f926a3ab7e8a64264f5f416a6f` |
| `emot_emotion-twitter/train_preprocess.csv` | 3.521 (+header) | `51bb4e77d989004d0ca49c158f404d7eda956015a18b805401f7dee9b4d85fc1` |
| `emot_emotion-twitter/valid_preprocess.csv` | 440 (+header) | `3cba3d7b2cc3afa5cdd452a13df2498ff8a32b420f59ed10a48e41a452c98f50` |
| `emot_emotion-twitter/test_preprocess.csv` | 440 (+header) | `e983b8e4b079a3b76f299cc801305f1098e35281f5b95636432981a2f2a1b461` |

### Pustaka Python (notebook Kaggle + uji lokal `ml/check_notebook.py`, via `uv`, cache `E:\uv\cache`)

| Nama | Versi | Tanggal cek | URL | Lisensi | Catatan |
|---|---|---|---|---|---|
| transformers | 5.25.0 | 2026-12-02 | https://pypi.org/project/transformers/ | Apache-2.0 | dipin `%pip` di notebook; diuji lokal (tokenisasi, tanpa torch) |
| tokenizers | 0.23.3 | 2026-12-02 | https://pypi.org/project/tokenizers/ | Apache-2.0 | 〃 |
| onnx | 1.23.2 | 2026-12-02 | https://pypi.org/project/onnx/ | Apache-2.0 | `onnx.checker` di sel ekspor; dipakai lokal untuk model ONNX tiruan smoke |
| onnxruntime | 1.32.0 | 2026-12-02 | https://pypi.org/project/onnxruntime/ | MIT | sel Verifikasi (CPU EP), sama dengan versi ORT di `opini-gpu` |
| nbformat | 5.11.1 | 2026-12-02 | https://pypi.org/project/nbformat/ | BSD-3-Clause | validasi statis notebook |
| pandas | 3.1.2 | 2026-12-02 | https://pypi.org/project/pandas/ | BSD-3-Clause | baca TSV/CSV IndoNLU (lokal); di Kaggle memakai bawaan image |
| torch, scikit-learn, numpy | bawaan image Kaggle | — | — | BSD/Apache | tidak dipin (torch harus cocok dengan CUDA image Kaggle); versi aktual ditulis ke `heads.json` → `training.versions` |

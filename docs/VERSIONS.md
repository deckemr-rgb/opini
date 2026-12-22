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
| golang.org/x/sys | v0.50.0 | 2026-12-01 | https://go.googlesource.com/sys | BSD-3-Clause | - (go.sum); dipakai juga Job Object runner eksternal M2 (tanpa pustaka baru) |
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
| lucide-static (sprite SUBSET, dilayani) | 1.84.0 | 2026-12-01 | turunan baris di atas: `go run ./internal/tools/spritesubset` (cek: `-check`) | ISC | `d58f145420a0992bfdf02240995ed5ae7d72882d02d7482676c0d3c0c224a4ea` (`web/static/vendor/lucide-sprite-1.84.0.svg`; diregenerasi setelah integrasi M6, 125 simbol) |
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
| heartexlabs/label-studio | 1.23.2 (profil annotate; rilis stabil terbaru 2026-09-29 menurut GitHub Releases HumanSignal/label-studio) | 2026-12-02 | https://hub.docker.com/r/heartexlabs/label-studio | Apache-2.0 | indeks multi-arch `sha256:afcc516a22775a39d0d66f4c2ddc95d01be3e3d3862b21fcf4f9de34b4ad4e12` (linux/amd64 `sha256:844f82c5b08de3f77a57c66f480e0036d3c76c6eff53699e8d47686613faa922`), di-pin di compose |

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

## Tambahan agen PLAY STORE (M2, `workers/playstore`, Node)

| Nama | Versi | Tanggal cek | URL sumber | Lisensi | sha / integritas | Catatan |
|---|---|---|---|---|---|---|
| google-play-scraper (npm) | 10.1.4 (terbaru, terbit 2026-10-17) | 2026-12-01 | https://registry.npmjs.org/google-play-scraper/-/google-play-scraper-10.1.4.tgz | MIT | shasum `c512a3d0fd98aaedb5a01b27d40bda44b049a019`, `sha512-rL+I3Ma5FWyBofGlgxnxsors7QHcG2fnS0272rzIGzF4rM+Kd1aw5XWSWOfRErCcohfnf0QRpovRP2TwTDttkQ==` | di-pin persis (`--save-exact`) di `package.json` + `package-lock.json` (lockfile v3, sha256 `17dacbd4c2995b9ab61a584933b3f41dfa46d8e1e411b3bce099566b2cdd3ccc`). 79 paket transitif: MIT 53, ISC 14, BSD-2-Clause 11, BSD-3-Clause 1 (got 11, cheerio 1.2.0, ramda 0.29, memoizee, tough-cookie 4). Pasang: `npm ci` dengan `npm_config_cache=E:\opini-data\npm-cache`. Skrip postinstall `es5-ext` diblokir npm 12 (tidak dibutuhkan). Endpoint publik tanpa login (`/store/search`, `batchexecute` rpc `oCPfdb`). |

## Tambahan agen M2-X (worker X, `workers/x`, uv)

Semua dependensi Python di-pin di `workers/x/uv.lock` (hash sha256 per wheel/sdist ada di lockfile). Venv:
`E:\opini-data\venv\x` (`UV_PROJECT_ENVIRONMENT`), cache `E:\uv\cache`, interpreter CPython 3.12.13 milik uv
(`E:\uv\python\cpython-3.12-windows-x86_64-none`). Pasang: `cd workers/x; uv sync --frozen`.

| Nama | Versi | Tanggal cek | URL sumber | Lisensi | sha256 / catatan |
|---|---|---|---|---|---|
| twscrape | 0.21.1 | 2026-12-01 | https://pypi.org/project/twscrape/0.21.1/ (https://github.com/vladkens/twscrape) | MIT | wheel `twscrape-0.21.1-py3-none-any.whl` = `96d21dd4378ca699072a4bcb58ea1edab37477958f895acbc8b59847b21e267b`. Telemetri PostHog bawaan **dimatikan** (`TWS_TELEMETRY=0`, `DO_NOT_TRACK=1` sebelum impor). |
| curl-cffi (transitif twscrape) | 0.17.0 | 2026-12-01 | https://pypi.org/project/curl-cffi/ | MIT | wheel `cp310-abi3-win_amd64` = `4c3993c7df155d622869b82a56adb018440587fd3faffeaf8d01cc016d2e1357` |
| httpx / loguru / aiosqlite / fake-useragent / beautifulsoup4 / pyotp / py-machineid (transitif) | 0.29.0 / 0.8.0 / 0.22.1 / 2.2.0 / 4.15.0 / 2.12.2 / 1.0.0 | 2026-12-01 | PyPI | BSD-3-Clause / MIT / MIT / Apache-2.0 / MIT / MIT / MIT | hash di `uv.lock` |
| pytest (grup dev) | 8.4.2 | 2026-12-01 | https://pypi.org/project/pytest/8.4.2/ | MIT | wheel = `872f880de3fc3a5bdc88a11b39c9710c3497a547cfa9320bc3c5e62fbf272e79` |
| Fixture sumber `tests/mocked-data/raw_search.json` (repo twscrape, tag v0.21.1) | v0.21.1 | 2026-12-01 | https://github.com/vladkens/twscrape/blob/v0.21.1/tests/mocked-data/raw_search.json | MIT | sha256 asli = `14abeb93ddef1301f56db0eaaad85723d183abe8b0e0413323c47f9e1f7eda49`; TIDAK disimpan apa adanya — dianonimkan (`workers/x/tools/anonymize_fixture.py`, daftar-izin kunci struktural) menjadi `workers/x/tests/data/search_p{1,2}.json`, lalu diputar ulang lewat worker (`tools/record_fixtures.py`) menjadi `testdata/x/*.jsonl`. |

## Tambahan agen M2 TikTok (worker `tiktokapi`, `workers/tiktok`)

Dipasang 2026-12-01 dengan `uv sync` (Python 3.12.13 uv, venv `E:\opini-data\venv\tiktok`, cache `E:\uv\cache`).
Versi di-pin di `workers/tiktok/pyproject.toml` dan dikunci `workers/tiktok/uv.lock` (sha256 semua wheel/sdist di sana).

| Pustaka | Versi | Lisensi | sha256 sdist (PyPI) | Catatan |
|---|---|---|---|---|
| TikTokApi (davidteather) | 7.3.6 | MIT | `c87096ce412b7c91008243477f62eedd968be720cefca2d598a2fcce3edb93ce` | sesi Playwright + penandatanganan X-Bogus; endpoint `api/search/item/full/`, `api/challenge/detail/`, `api/challenge/item_list/` |
| yt-dlp | 2026.11.23 | Unlicense | `1db83772a8de7855a2dab551a94d7f617c88629dfdf506531c06b369b47f88a4` | hanya pengayaan cover/audio bila respons TikTok tanpa cover (maks 10/run, tanpa unduh) |
| playwright (dependensi TikTokApi) | 1.65.2 | Apache-2.0 | `8b031f81de9cdbe8550d8fe8b58dba47d96239e53177ee4cd47dab0fff07a87e` | browser: `python -m playwright install chromium` → `E:\opini-data\ms-playwright` (chromium-1255 = Chromium 159.0.8154.6, + headless shell, ffmpeg-1013) |
| proxyproviders (dependensi TikTokApi) | 0.3.0 | MIT | `d28374c391db5c3fee8ba833bf8907c25579f6a5b8b008233aa7c0f37d4cc692` | tidak dipakai |
| pytest (dev) | 9.2.0 | MIT | lihat uv.lock | test unit worker |

## Tambahan agen M2-IG (worker Instagram, `workers/instagram`)

Python 3.12.13 (uv, `E:\uv\python`), venv `E:\opini-data\venv\instagram`, versi di-pin di `workers/instagram/uv.lock`.

| Pustaka | Versi | Lisensi | Integritas |
|---|---|---|---|
| instagrapi | 3.2.24 (PyPI, diunggah 2026-11-30) | MIT | wheel sha256 `056a4cfc50071b7481107ef6690670de2dc1912900227aaf54d304ae8d5ee8b6` |
| ↳ curl-cffi | 0.17.0 | MIT | uv.lock |
| ↳ pydantic / pydantic-core | 2.12.5 / 2.41.5 | MIT | uv.lock |
| ↳ requests / urllib3 | 2.34.2 / 2.8.0 | Apache-2.0 / MIT | uv.lock |
| ↳ pycryptodomex | 3.23.0 | BSD-2-Clause + Public Domain | uv.lock |
| ↳ pillow | 13.0.0 | MIT-CMU (HPND) | uv.lock |
| ↳ pysocks | 1.7.1 | BSD-3-Clause | uv.lock |
| pytest (dev) | 8.3.4 | MIT | uv.lock |

Catatan: instagrapi rilis hampir harian (mengikuti perubahan API Instagram); versi terbaru dipilih sengaja agar
pemetaan respons mutakhir. Naikkan dengan `uv lock --upgrade-package instagrapi` lalu jalankan pytest + test kontrak.

## Tambahan agen M2-FB (worker Facebook, `workers/facebook`)

Python 3.12.13 (uv, `E:\uv\python`), venv `E:\opini-data\venv\facebook`, versi di-pin di `workers/facebook/uv.lock`.

| Pustaka | Versi | Lisensi | Integritas |
|---|---|---|---|
| facebook-gql-scraper | 0.12.0 (PyPI, diunggah 2026-11-27; repo XD-MHLOO/facebook-gql-scraper) | MIT | wheel sha256 `e494706aa7b21903b7486b1a81a19dacb63a1f9311a5b230c7ff925f8b62e7ac`, sdist `2c2860683a8071ef81d736627c63833182899a329c679ee0f08622626a18646a` |
| ↳ mini-racer (V8, penemuan ulang doc_id) | 0.14.1 | ISC | uv.lock (sdist `0df25889b7c4e753520324a1687d85e41f9f64984efa81963339ed400f004d49`) |
| ↳ pydantic / pydantic-core | 2.14.4 / 2.50.5 | MIT | uv.lock |
| ↳ requests / urllib3 / certifi | 2.34.2 / 2.8.0 / 2026.11.20 | Apache-2.0 / MIT / MPL-2.0 | uv.lock |
| ↳ price-parser / iso4217parse | 0.5.1 / 0.6.2 | BSD-3-Clause / MIT | uv.lock |
| pytest (dev) | 8.3.4 | MIT | uv.lock |

Catatan: pustaka sangat muda (rilis 0.5.1 → 0.12.0 dalam beberapa minggu). Kode sumber wheel 0.12.0 dibaca
sebelum dipakai (tanpa telemetri; jaringan hanya ke facebook.com/fbcdn.net). Naik versi = baca diff + rekam ulang
fixture (`workers/facebook/tests/make_scenarios.py` lalu `record_fixtures.py`).

## Format impor 4CAT/Zeeschuimer (M2, `opini import`)

Tidak ada pustaka baru (importer murni Go stdlib). Struktur yang dibaca diambil dari kode sumber kedua proyek
(dibaca, tidak di-vendor):

| Proyek | Commit acuan | Lisensi | Berkas acuan |
|---|---|---|---|
| digitalmethodsinitiative/zeeschuimer (v1.14.4) | `1df252be7296a5914c34d4f32d2a7fcfb1fa2e0b` | MPL-2.0 | `js/zs-background.js` (field item: nav_index, item_id, timestamp_collected, last_updated, source_platform, source_platform_url, source_url, user_agent, data), `popup/interface.js` `get_ndjson_blob`, `modules/*.js` (ID modul twitter.com, tiktok.com, tiktok-comments, instagram.com, threads.net) |
| digitalmethodsinitiative/4cat | `407c13ad38b9759c300adf193add29f8f3e2ee9d` | MPL-2.0 | `common/lib/helpers.py` `format_import_item` (`{...data, "__import_meta": {...}}`), `datasources/{twitter-import,tiktok,tiktok_comments,instagram,threads}/search_*.py` `map_item` |

## Tambahan agen M3 EMBED-LANG (embedding e5 + deteksi bahasa)

Tanggal cek: 2026-12-02.

### Modul Go (`go.mod`)

| Nama | Versi | URL | Lisensi | Catatan |
|---|---|---|---|---|
| github.com/pemistahl/lingua-go | v1.4.0 (tag 2023-09-05, commit `320c87b00cfb62b6f6cee032f43caa9610b1d18b`; rilis terbaru di proxy.golang.org) | https://proxy.golang.org/github.com/pemistahl/lingua-go/@v/v1.4.0.info | Apache-2.0 | Prefilter bahasa di ingest: hanya id/en/ms, `WithLowAccuracyMode()` (trigram). Ikut menarik shopspring/decimal v1.3.1, golang.org/x/exp, google.golang.org/protobuf (indirect). **Catatan ukuran:** paket ini `//go:embed` seluruh model 75 bahasa (±123 MB zip) sehingga `opini.exe` membesar dari 57,1 MB (m0b-done) menjadi 185,6 MB (diukur 2026-12-02); RAM hanya terpakai untuk model id/en/ms yang dimuat. Lihat ADR-024 |

### Worker Python `workers/glotlid` (uv, `uv.lock` di-commit; venv `E:\opini-data\venv\glotlid`)

| Nama | Versi | URL | Lisensi | Catatan |
|---|---|---|---|---|
| Python | 3.12 (`requires-python >=3.12,<3.13`; teruji 3.12.13) | — | PSF | |
| fasttext-turbo | 0.1.1 (wheel cp312 win_amd64, unggah 2026-11-05) | https://pypi.org/project/fasttext-turbo/0.1.1/ | MIT | drop-in `import fasttext`, direkomendasikan model card GlotLID (±3× lebih cepat dari fasttext asli, prediksi sama) |
| numpy | 2.5.5 (dependensi fasttext-turbo, terkunci di uv.lock) | https://pypi.org/project/numpy/ | BSD-3-Clause | |
| pytest | 8.4.2 (grup dev) | https://pypi.org/project/pytest/ | MIT | |

### Model

| Model | Revisi HF (sha) | Lisensi | Berkas | sha256 | Lokasi |
|---|---|---|---|---|---|
| cis-lmu/glotlid | `e9592e0a9bc3b6f2a946de94faaa188d1dd6f522` (lastModified 2026-11-05) | Apache-2.0 plus notices (`license: other`, `license_name: apache-2.0-plus-notices`; LICENSE di repo HF) | `model_v4.ftz` (101.204.412 B; GlotLID v4 terkuantisasi, 2.060 label; label teratas sama dengan v4 penuh untuk 99,8% baris menurut model card) | `42039e8e9d18a1f75ce334c8aa0b47e8de4b74b887538f0bc7780ab9ae52eab3` (cocok LFS HF) | `E:\opini-data\models\glotlid\e9592e0a\model_v4.ftz` |

Unduh/verifikasi: `opini lang glotlid --download` (URL `https://huggingface.co/cis-lmu/glotlid/resolve/<rev>/model_v4.ftz`,
sha256 diverifikasi sebelum rename). Konstanta di `internal/lang/glotlid.go`. Embedding memakai
intfloat/multilingual-e5-small revisi yang sama dengan M0b(2) (di atas), disimpan dengan `embeddings.model_version`.

## Tambahan agen M3-NER (NER + chart entitas)

### Model (dipakai)

| Model | Revisi HF (sha) | Tanggal cek | Lisensi | Berkas | sha256 | Lokasi |
|---|---|---|---|---|---|---|
| cahya/bert-base-indonesian-NER | `a3a3fa494cf7555ef87f446af5e826de3ed181c0` | 2026-12-02 | MIT (kartu model HF, dicek M0b(2)) | `model.onnx` (440.436.796 B, fp32, ekspor sendiri `--task token-classification`) | `574a8e2a094cdc2fb9ccbc003c30f9355e0683b403bd811abb04b0a327187908` | `E:\opini-data\models\onnx\indonesian-ner\` |
| 〃 | 〃 | 〃 | 〃 | `tokenizer.json` (733.035 B, WordPiece ditulis optimum dari `vocab.txt`; BertNormalizer lowercase) | `0a32aac97ad2d4a1fe0652d1db9cc8454f56bceec287808133c050a252c8046b` | 〃 |
| 〃 | 〃 | 〃 | 〃 | `vocab.txt` (229.513 B) | `fd533992b2175d1b86180f830c64db6adea7247138ad9056a2b0378af098af69` | 〃 |
| 〃 | 〃 | 〃 | 〃 | `config.json` (39 label BIO: CRD DAT EVT FAC GPE LAN LAW LOC MON NOR ORD ORG PER PRC PRD QTY REG TIM WOA + O) | `bd3db62f58e620355bb2a6aacac3b3a2791fe2da60f53f25c51fe806beda6a0d` | 〃 |
| 〃 | 〃 | 〃 | 〃 | `tokenizer_config.json` / `special_tokens_map.json` | `7616fe094803b1e255d7d96e7117a6868e2ae3ec1ed7829289c3fe8c28773bfd` / `3c3507f36dff57bce437223db3b3081d1e2b52ec3e56ee55438193ecb2c94dd6` | 〃 |

Ekspor: `ml/export_onnx.py --task token-classification --revision a3a3fa4…` (uv, Python 3.12; optimum 2.1.0,
optimum-onnx 0.1.0, transformers 4.57.6, torch 2.15.0, onnx 1.23.2, onnxruntime 1.32.0; log
`E:\opini-data\logs\m3-ner-export.log`). optimum menulis `tokenizer.json` sendiri, jadi tidak perlu dibangun dari
`vocab.txt`. `ml/ner_reference.py` memverifikasi id token `tokenizer.json` (fast) == `BertTokenizer` lambat dari
`vocab.txt` pada 20 kalimat uji (lulus), lalu menulis referensi `internal/bench/nerref/reference.json`
(transformers 5.24.1 + torch 2.15.0+cpu, pipeline `token-classification` `aggregation_strategy="first"`,
bobot PyTorch revisi yang sama). Tidak ada pustaka Go baru: pipeline `TokenClassification` hugot v0.9.0 +
go-huggingface v0.4.41 yang sudah dipin.

## Transkrip M3 (tanpa pustaka/model baru)

Jalur transkrip (`internal/media`, ADR-027) memakai alat yang sudah tercatat di atas: yt-dlp 2026.11.23
(`E:\uv\bin\yt-dlp.exe`, subtitle + audio), ffmpeg 8.1.1 (WAV 16 kHz mono), whisper.cpp v1.9.2 `whisper-server.exe`
+ `ggml-large-v3-turbo-q5_0.bin` (HF `ggerganov/whisper.cpp@5359861c739e955e79d9a303bcbc70fb988958b1`, sha256
`394221709cd5ad1f40c46e6031ca61bce88931e6e088c188294c6d5a55ffa7e2`). `transcripts.model_version` untuk jalur whisper =
`whisper.cpp v1.9.2; HF ggerganov/whisper.cpp@5359861c…` (env `OPINI_WHISPER_MODEL_VERSION` bila model diganti).
Tidak ada dependensi Go baru (stdlib + pgx/river yang sudah di-pin).

## Tambahan agen M3-UI (peta provinsi aktif + chart entitas)

| Nama | Versi | Tanggal cek | URL sumber | Lisensi | Catatan |
|---|---|---|---|---|---|
| cahyadsn/wilayah_boundaries (batas ADM1, SUMBER) | commit `2c0d8c791af7ca55ee06d17b8f34813e8e6bf1b1` (`db/prov/wilayah_boundaries_prov_{1..8}.sql`, Kepmendagri 300.2.2-2430/2025) | 2026-12-02 | https://github.com/cahyadsn/wilayah_boundaries | MIT, (c) cahya dsn (dicek via GitHub API `license.spdx_id` + `LICENSE` + header DDL) | 38 provinsi, kode = kode `internal/geo` (penulis & kodifikasi sama dengan gazetteer). Sumber ±4,6 MB TIDAK di-commit; sha256 kedelapan berkas di-pin di `internal/tools/petagen/main.go` (`srcSHA`): prov_1 `a1d6d5d419df444298fdb3647ec533770e80f13a673cc44860e5d6c1cd16127d`, prov_2 `ab881f05e54fa8594d5faeac1ef203c90fc61d8f6c4d1ae16152da8832fe58b7`, prov_3 `6345c0fbb8be3d246b160ae8e25e1f4fd5c587da401c66e01cbab960130ee487`, prov_4 `6d32082f68ee0ffb741b0eb98ad4f18ef0f160f37bf4928887253054c73af911`, prov_5 `fcad3531c4ddce92dc7f4b55a844b57aa21262daaf2a094707c0fd3dd81a5202`, prov_6 `5f139f7161860c89ce844215bffd4471f49245c9eef297bb8413801c07526cd4`, prov_7 `ba9717155950a68f32f2f11187e1401584827c46593581d3d2381dfef9a01ad4`, prov_8 `600f347431d4083980d9be57f1f46ecebd518091110cf6f922e760054bea343c`. |
| provinsi-38.json (geometri DILAYANI, turunan) | petagen `-tol 0.45 -min-area 1.2` | 2026-12-02 | turunan baris di atas: `go run ./internal/tools/petagen -src <folder unduhan>` | MIT (atribusi di field `sumber`/`lisensi` berkas) | `e761eb7f7771a6fc0e33b2302245389deff6ad72258f849752dde765412a4560` (`web/static/geo/provinsi-38.json`, 31 KB, ±10 KB gzip). Proyeksi ekuirektangular viewBox `0 0 1000 376`, Douglas–Peucker, pulau < 1,2 satuan² dibuang (cincin terbesar tiap provinsi dipertahankan). |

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
## Tambahan agen ISU (M4, `ml/bertopic_fit.py`)

Dependensi skrip PEP 723 (`uv run --script ml/bertopic_fit.py`), terkunci penuh di `ml/bertopic_fit.py.lock`
(sha256 lock: `4070a1b2d56b693e1014e6ad17e4ef26134620b932bb26012c9f5a3330b4e8f0`). Cache uv di `E:\uv\cache`,
interpreter di `E:\uv\python`. sha256 = wheel win_amd64/cp312 (atau py3-none-any) di lock. Skrip TIDAK memakai
model embedding (`embedding_model=None`): vektor e5 dari M3 dipakai ulang, jadi tidak ada unduhan model.

| Nama | Versi | Tanggal cek | URL sumber | Lisensi | sha256 wheel |
|---|---|---|---|---|---|
| bertopic | 0.17.4 | 2026-12-02 | https://github.com/MaartenGr/BERTopic | MIT | `0dbe7ee22c18fb76efe7f4fbf3a14b51c1e67d9fccc569e3f81e75b8f32646d1` |
| umap-learn | 0.6.0 | 2026-12-02 | https://github.com/lmcinnes/umap | BSD-3-Clause | `31f0f6ab31e95463a33404b5228921d24f4314f1607c9db405446ab0fad23663` |
| hdbscan | 0.8.44 | 2026-12-02 | https://github.com/scikit-learn-contrib/hdbscan | BSD-3-Clause | `29bffe0ef8a8191e6cd5af3dc7fdf5e7f6334eea8fa39ee8488f2f16911c1cdf` |
| scikit-learn | 1.9.1 | 2026-12-02 | https://github.com/scikit-learn/scikit-learn | BSD-3-Clause | `4b59abb30618121cc46b45972d6bf53a7128b4df4cd346c6ca6f4d5f9031e49c` |
| numpy | 2.5.5 | 2026-12-02 | https://github.com/numpy/numpy | BSD-3-Clause | `919eb420662b0b4ba34889df503f3d5329775b0c1d5f7e5f5af4fba8315b1e30` |
| sentence-transformers (transitif bertopic) | 6.3.0 | 2026-12-02 | https://github.com/UKPLab/sentence-transformers | Apache-2.0 | `fb89d876edb6cb3a82b7a90f74bd7eb1118412ffabe56b249bd1884d35e705db` |
| torch (transitif, CPU win_amd64; tidak dipakai untuk inferensi) | 2.15.0 | 2026-12-02 | https://github.com/pytorch/pytorch | BSD-3-Clause | `f2bd0a3709a7493a6ef2ac5a654111242a854439f7558f910b6b653b56f7504d` |
| pytest (hanya test `tests/python`) | 9.2.0 | 2026-12-02 | https://github.com/pytest-dev/pytest | MIT | via `uv run --with pytest==9.2.0` |
## Tambahan agen M4 statistik (alat verifikasi referensi, tidak didistribusikan)

| Nama | Versi | Tanggal cek | URL sumber | Lisensi | sha256 |
|---|---|---|---|---|---|
| krippendorff (PyPI, wheel `py3-none-any`) | 0.8.1 | 2026-12-02 | https://pypi.org/project/krippendorff/0.8.1/ | GPL-3.0-or-later | afd9ba1adf8866f567abb643312aedc92d39b5b8612f99b68998508e3591c437 |
| numpy (PyPI, wheel `cp312-cp312-win_amd64`) | 2.2.6 | 2026-12-02 | https://pypi.org/project/numpy/2.2.6/ | BSD-3-Clause | c1f9540be57940698ed329904db803cf7a402f3fc200bfe599334c9bd84a40b2 |

Dipakai hanya oleh `scripts/ref/krippendorff_ref.py` (uv, cache `E:\uv\cache`) untuk memverifikasi
`testdata/krippendorff_ref.json`; tidak ada dependensi Go baru.


## Ekspor akademik M5

| Dependensi | Versi | Sumber resmi | Lisensi |
|---|---|---|---|
| parquet-go | v0.33.0 | https://github.com/parquet-go/parquet-go/releases/tag/v0.33.0 | Apache-2.0 |
| Excelize | v2.11.1 | https://github.com/qax-os/excelize/releases/tag/v2.11.1 | BSD-3-Clause |
| pyreadstat | 1.3.8 | https://pypi.org/project/pyreadstat/1.3.8/ | Apache-2.0 |
| pandas | 3.1.2 | https://pypi.org/project/pandas/3.1.2/ | BSD-3-Clause |

Versi diperiksa 3 Desember 2026 melalui Go module proxy, metadata resmi PyPI dan lisensi distribusi. Lock Python berada di `workers/readstat/export.py.lock` (SHA-256 `4b285e5873ac5f1d3fc871c68b1b6eb6ab88f8fedb7238bb8aa1a0e035b05f0c`). Jalankan `uv sync --frozen --script workers/readstat/export.py` untuk menyiapkan worker konversi di cache E:.

### Rendering dan inferensi M5

Brief dirender dengan Quarto CLI 1.11.9, Pandoc dan Typst dari distribusi yang sama. Arsip Windows menggunakan SHA-256 `eda220a2f39c392f622049de013ddf7b4dfdf019ba877f251be14ce43e5734d1`. [Rilis Quarto](https://github.com/quarto-dev/quarto-cli/releases/tag/v1.11.9)

Uji terima menjalankan SEA-LION E2B Q4_K_M melalui Ollama dan model ONNX FP32 mDeBERTa pada CPU lokal. Digest, revisi dan lisensi model terdapat pada tabel di atas. [Panduan inferensi dan rendering](BRIEF.md)

### Perangkat dan aset M6

Pencadangan M6 memakai restic 0.20.0 untuk Windows AMD64, lisensi BSD-2-Clause. SHA-256 arsip distribusi yang diuji pada 3 Desember 2026 adalah `bba9061c3dce081701ab353ec8cb73a78be73b71a538aad560f2d1067602b7fe`. [Rilis resmi restic](https://github.com/restic/restic/releases/tag/v0.20.0)

| Aset lokal | Versi / lisensi | SHA-256 |
|---|---|---|
| [Sigma](https://www.npmjs.com/package/sigma/v/3.0.2) | 3.0.2 / MIT | `be6f790da9c1856765b1c430de3b1aac50433223361870edb3097a9868218a88` |
| [Graphology](https://www.npmjs.com/package/graphology/v/0.26.0) | 0.26.0 / MIT | `dc337efa23903f61e064c8e7e7f93a429e6855dccfc2458802b4ed30c621c087` |

Aset UMD diambil dari tarball registry npm pada 3 Desember 2026. Integritas SHA-512 tarball diperiksa sebelum ekstraksi. Lisensi tersedia di `web/static/vendor`.

Checksum berkas lisensi yang disertakan:

- `graphology-LICENSE.txt` SHA-256 `9d396b4882c329077f32861c0d6822dcee48f2d0ff6196d8459af70844196275`
- `sigma-LICENSE.txt` SHA-256 `2d6beb4435a5186414986ef25facdea68619d0f3e1043b9a795f5c6233914013`

## Image Docker opini-app (`deploy/Dockerfile.app`)

| Nama | Versi | Tanggal cek | URL | Lisensi | sha256 |
|---|---|---|---|---|---|
| Node.js linux-x64 (tar.gz) | v22.23.0 | 2026-12-22 | https://nodejs.org/dist/v22.23.0/ | MIT | `535eeb608ca1e0b71d49a0e36991d449d5f935fbb04eca61677519b010cd673a` |
| yt-dlp_linux | 2026.11.23 | 2026-12-22 | https://github.com/yt-dlp/yt-dlp/releases/tag/2026.11.23 | Unlicense | `249ddb058234276bc449b9cd9492aad9f133bda5923c61a9e39983ae114ef17d` |
| tailwindcss-linux-x64 | v4.3.5 | 2026-12-22 | https://github.com/tailwindlabs/tailwindcss/releases/tag/v4.3.5 | MIT | `e47695cee3f0d90623a91f3939b08bdee610eb5ad99340adff9d4145b284d6cc` |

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
| Ollama | belum terpasang | 2026-12-01 | https://ollama.com | MIT | - | rencana `E:\Ollama` |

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
| lucide-static (sprite SUBSET, dilayani) | 1.84.0 | 2026-12-01 | turunan baris di atas: `go run ./internal/tools/spritesubset` (cek: `-check`) | ISC | `069fa46fb22eef0d3207ead289d4c2c6e33463dfcdd7b96a5057cd67051391d7` (`web/static/vendor/lucide-sprite-1.84.0.svg`) |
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

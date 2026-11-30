# Tugas agen OPS — compose, tasks.ps1, migrate, doctor, VERSIONS

Rujukan: PROMPT §2, §4, §6 M0a langkah 4–5.

## File milikmu
`deploy/docker-compose.yml`, `deploy/postgres/*` (opsional), `tasks.ps1` (root), `cmd/opini/cmd_migrate.go`,
`cmd/opini/cmd_doctor.go`, `internal/doctor/**`, `internal/store/store_test.go`, `docs/VERSIONS.md`.

## Konteks lingkungan (sudah diverifikasi 2026-12-01)
Go 1.27.4 di `E:\tools\go` (zip resmi go.dev, sha256 `178ab98950ac69ab25069307dc6ade79f3816e414cce95b4da166a115cde1e7e`),
GOPATH `E:\go`; Docker 29.8.2 Desktop, VHDX `E:\DockerDesktopWSL` (ADR-003), WSL 12 GB/8 CPU; Node v22.23.0,
uv 0.12.0, ffmpeg 8.1.1 (ADR-004: binary di C: dibiarkan); yt-dlp 2026.11.23 di `E:\uv\bin`; Ollama BELUM
terpasang (nanti `E:\Ollama`); driver NVIDIA 591.66 RTX 4060 8188 MiB; image `pgvector/pgvector:pg17` sudah
di-pull; templ v0.3.1118 & staticcheck 2026.2.2 di `E:\go\bin`; tailwindcss v4.3.5 standalone di
`bin\tailwindcss.exe` (sha256 `2803583268c53f4713e89943e211081fddb186c0a4a7d07b5c342c6ae853ec95`, URL
`https://github.com/tailwindlabs/tailwindcss/releases/download/v4.3.5/tailwindcss-windows-x64.exe`; `bin/` di-
gitignore dan TIDAK ada di worktree — pakai `E:\Superapp\opini\bin\tailwindcss.exe` untuk tes); vendor JS
`web/static/vendor` (htmx 2.0.11 0BSD, htmx-ext-sse 2.2.4, @alpinejs/csp 3.17.5 MIT, echarts 6.1.0 Apache-2.0,
echarts-wordcloud 2.1.0 ISC, lucide-static 1.84.0 ISC, axe-core 4.14.1 MPL-2.0), font @fontsource/plus-jakarta-sans
5.3.0 OFL-1.1 di `web/static/fonts`. Hitung sha256 sendiri dari file.

## Wajib
1. `deploy/docker-compose.yml`: `name: opini`. Profil `core`: service `postgres` (image `pgvector/pgvector:pg17`,
   container_name `opini-postgres`, NAMED volume `opini-pgdata` (bukan bind mount), ports `127.0.0.1:5433:5432`,
   `shm_size: 2g`, `env_file: E:/opini-data/secrets/postgres.env`, command `postgres -c shared_buffers=2GB -c
   effective_cache_size=6GB -c work_mem=48MB -c maintenance_work_mem=512MB -c max_connections=100`, healthcheck
   `pg_isready -U opini -d opini`, `mem_limit: 6g`, `restart: unless-stopped`). Service `opini-gpu` di profil
   `gpu` terpisah (Dockerfile `deploy/Dockerfile.gpu` dibuat di M0b; jangan buat sekarang) dengan
   `extra_hosts: host.docker.internal:host-gateway` dan `gpus: all`. Profil `research` (4cat — verifikasi nama
   image resmi di Docker Hub) dan `annotate` (label-studio `heartexlabs/label-studio`, port
   `127.0.0.1:8081:8080`). Semua port bind 127.0.0.1. `docker compose config` harus valid.
2. `tasks.ps1` (Windows PowerShell 5.1, ASCII-only, `param([Parameter(Position=0)][string]$Task='help')`) —
   setiap perintah set env proses: PATH (`E:\tools\go\bin;E:\go\bin;E:\uv\bin;` + root `bin\`), GOPATH,
   GOMODCACHE, GOCACHE, GOTMPDIR dari env user/default E:. Perintah:
   - `setup`: cek go/templ/staticcheck; unduh tailwindcss v4.3.5 ke `bin\` bila belum ada + verifikasi sha256;
     `go install` templ@v0.3.1118 / staticcheck bila belum; buat `E:\opini-data\secrets\postgres.env`
     (`POSTGRES_USER=opini`, `POSTGRES_DB=opini`, `POSTGRES_PASSWORD=<acak 32 alnum>`) dan `opini.env`
     (`POSTGRES_PASSWORD=<sama>`, `OPINI_INSTANCE_KEY=<base64 32 byte acak>`) HANYA BILA BELUM ADA — jangan
     pernah mencetak nilainya; ACL file hanya user+SYSTEM+Administrators.
   - `gen`: `templ generate` + tailwind `-i web/styles/app.css -o web/static/css/app.css --minify`.
   - `build`: gen lalu `CGO_ENABLED=0 go build -ldflags "-X github.com/opini-riset/opini/internal/config.Version=<git describe --tags --always --dirty>" -o bin\opini.exe ./cmd/opini`.
   - `up`: `docker compose -f deploy/docker-compose.yml --profile core up -d postgres`, tunggu healthy (maks 60 s),
     build, lalu `bin\opini.exe serve --with-worker`.
   - `dev`: templ `generate --watch`, tailwind `--watch`, dan `go run ./cmd/opini serve --with-worker --dev`
     bersamaan (Start-Job / Start-Process dengan log ke `E:\opini-data\logs\dev-*.log`), Ctrl+C menghentikan.
   - `test` (`go test ./...`), `lint` (`go vet ./...` + `staticcheck ./...`), `e2e` (`bin\opini.exe e2e`),
     `doctor` (`bin\opini.exe doctor`), `help`.
   - TIDAK BOLEH ada `down -v`, `volume rm`, `prune`.
3. `cmd/opini/cmd_migrate.go`: `opini migrate up|status|down-to N`. `down-to` ditolak kecuali flag
   `--yes-i-know` DAN env `OPINI_ALLOW_DOWN=1` (tindakan destruktif di DB utama butuh persetujuan pengguna).
4. `internal/store/store_test.go` (integration, `testpg.StartRaw`): MigrateUp → Version=1 → tabel kunci ada
   (posts, survey_authors, img_cache, users, run_items, embeddings dengan kolom halfvec) → MigrateDownTo 0 →
   tidak ada tabel aplikasi → MigrateUp lagi sukses. Uji CHECK `collection_runs` (keduanya NULL ditolak, keduanya
   terisi ditolak) dan `UNIQUE(platform,native_id)` di posts.
5. `internal/doctor` + `cmd/opini/cmd_doctor.go`: tabel status per butir + cara memperbaiki:
   - path config & env var M0 (GOPATH, GOMODCACHE, GOCACHE, GOTMPDIR, UV_CACHE_DIR, UV_PYTHON_INSTALL_DIR,
     UV_TOOL_DIR, UV_TOOL_BIN_DIR, OLLAMA_MODELS, HF_HOME, TORCH_HOME, XDG_CACHE_HOME, PLAYWRIGHT_BROWSERS_PATH,
     npm_config_cache, OPINI_DATA, `go env GOROOT`) harus di E: (ADR-002: cukup "di E:"). Baca nilai dari env
     proses, fallback registry user (`HKCU\Environment` via `golang.org/x/sys/windows/registry`) bila proses belum
     memuat — file ber-tag windows + stub non-windows.
   - ruang kosong C: (peringatan <10 GB, gagal <3 GB) dan E: (`windows.GetDiskFreeSpaceEx`).
   - Docker (`docker info`) + lokasi VHDX (`%APPDATA%\Docker\settings-store.json` → `CustomWslDistroDir`,
     fallback `E:\docker`, `E:\DockerDesktopWSL`; cari `*.vhdx`; ✘ bila di C:) + memori Docker.
   - Postgres + extension vector (konek via config; `SELECT extversion FROM pg_extension WHERE extname='vector'`)
     + versi migrasi.
   - Go, templ, tailwind (`bin\tailwindcss.exe`), uv, Node, yt-dlp, ffmpeg, Ollama: versi + path (binary di C: =
     peringatan "!", ADR-004; tidak ada = ✘ untuk Go/uv, "!" untuk lainnya).
   - driver NVIDIA (`nvidia-smi --query-gpu=name,driver_version,memory.total,memory.used --format=csv,noheader`).
   - Ollama dari dalam container: `docker run --rm curlimages/curl:<versi terkini, pin> -s -m 3
     http://host.docker.internal:11434/api/version` (Ollama belum terpasang → "!" + saran, bukan ✘).
   - Output tabel rapi; gunakan `[OK]`/`[X]`/`[!]` (ASCII) agar aman di konsol Windows. Exit 1 bila ada `[X]`
     pada butir wajib (path, disk, Docker, Postgres, Go, uv).
   - Unit test logika murni: klasifikasi path E:/C:, parsing settings-store.json, parsing nvidia-smi.
6. `docs/VERSIONS.md`: tabel nama | versi | tanggal cek (2026-12-01) | URL sumber | lisensi | sha256 — semua modul
   Go langsung di go.mod (lisensi dari file LICENSE di `E:\go\pkg\mod`), tool (Go, templ, staticcheck, tailwind,
   yt-dlp, uv, Node, ffmpeg), vendor JS, font, image Docker (digest dari `docker image inspect`).
7. Verifikasi (tempel output): `powershell -File tasks.ps1 setup` (aman, hanya membuat rahasia bila belum ada),
   `docker compose -f deploy/docker-compose.yml --profile core up -d postgres`, tunggu healthy, `go run
   ./cmd/opini migrate up`, `go run ./cmd/opini doctor`, `go test ./internal/store/ ./internal/doctor/`.
   JANGAN menghapus volume `opini-pgdata`. Catatan: server dari agen lain belum ada di worktree-mu — itu wajar.

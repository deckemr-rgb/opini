# PINDAH-DEVICE — panduan untuk Claude di device baru

Untuk: Claude Code yang menjalankan Opini di komputer lain, atas permintaan pengguna.
Dibuat 22 Desember 2026 dari device lama. Bahasa dokumen mengikuti proyek (Indonesia).

Baca dulu, berurutan: `CLAUDE.md` (batasan keras), `docs/PROGRESS.md` bagian 1–3, lalu dokumen ini.
Aturan di `CLAUDE.md` tetap berlaku di device baru, terutama: tidak meminta atau menerima cookie/kata sandi lewat chat,
dan tindakan destruktif hanya dengan persetujuan eksplisit pengguna di chat.

## 0. Keadaan saat dipindah

| Hal | Nilai |
|---|---|
| Repo | https://github.com/deckemr-rgb/opini, branch `main`, commit `85beebd`, tag terakhir `m6-done` |
| Skema DB | goose versi 17 (PostgreSQL 17 + pgvector) |
| Backup restic | repositori `E:\opini-data\backup\restic`, snapshot `09af1c52` (22 Des 2026 15.25 WIB), restic 0.20.0 |
| Dump DB mandiri | `E:\opini-data\backup\opini-db-20261222-1523.dump` (format custom `pg_dump -Fc`) |
| Isi snapshot | `secrets\` (termasuk `.opini-backup-stage\database.dump`), `raw`, `archive`, `thumbs`, `exports`. Model TIDAK ikut. |
| Tidak ada di snapshot | `secrets\restic.password` dan `secrets\revocations.jsonl` (sengaja dikecualikan). Pada 22 Des 2026 `revocations.jsonl` belum ada di device lama. |
| Akun aplikasi | 4 akun admin ada di dump (`admin`, `admin-riset`, `admin-local-…`, `demo`). Kata sandinya tidak dicatat di repo. |

Yang harus sudah dibawa pengguna ke device baru (lewat flashdisk atau drive eksternal, BUKAN lewat GitHub atau chat):
1. Folder `E:\opini-data\backup\restic` (repositori restic).
2. File `restic.password` (48 karakter, dari `E:\opini-data\secrets\` di device lama).
3. Opsional: `opini-db-20261222-1523.dump`. Isinya sama dengan dump di dalam snapshot.

Jika salah satu dari nomor 1 atau 2 tidak ada, hentikan dan beri tahu pengguna. Tanpa `secrets\opini.env` lama
(berisi `OPINI_INSTANCE_KEY`), data terenkripsi di DB tidak bisa dibuka.

## 1. Asumsi path yang tertanam

Proyek mengasumsikan drive **E:**:
- Data: `E:\opini-data` (bawaan `OPINI_DATA`, `internal/config/config.go`).
- `deploy/docker-compose.yml` memakai `E:/opini-data/secrets/*.env` dan `E:/opini-data/models` di dalam file (path literal).
- Tool: Go di `E:\tools\go`, uv di `E:\uv`, restic di `E:\tools\restic`, Ollama di `E:\Ollama`.

Jika device baru tidak punya drive E:, tanyakan ke pengguna sebelum memilih: buat partisi E:, atau `subst E: <folder>`,
atau ubah path di `docker-compose.yml`. Jangan menebak. `CLAUDE.md` melarang menulis ke C: di device lama karena C: hampir penuh;
di device baru tanyakan kebijakannya. Ruang kosong C: minimal 5 GB: Docker Desktop gagal start (`0xc00000fd` saat bootstrap WSL)
ketika C: hanya punya 0,2 GB.

## 2. Prasyarat (pasang dulu, versi di-pin)

| Tool | Versi / catatan |
|---|---|
| Git, PowerShell 5.1 | Skrip proyek ASCII-only untuk PowerShell 5.1 |
| Go | 1.27.4 atau lebih baru sesuai `go.mod`, ke `E:\tools\go` |
| Docker Desktop + WSL2 | image `pgvector/pgvector:pg17`. Atur batas memori WSL hanya dengan persetujuan pengguna (`deploy/wslconfig.example`). |
| restic | 0.20.0 windows amd64, SHA-256 arsip `bba9061c3dce081701ab353ec8cb73a78be73b71a538aad560f2d1067602b7fe`, ke `E:\tools\restic\restic_0.20.0_windows_amd64.exe` |
| uv | ke `E:\uv\bin` (worker Python) |
| Node.js | hanya untuk `workers/playstore` |
| Ollama | ke `E:\Ollama`, lihat bagian 7 |
| templ, staticcheck, tailwind | dipasang/diunduh otomatis oleh `.\tasks.ps1 setup` (templ v0.3.1118, staticcheck 2026.2.2, tailwind v4.3.5 dengan cek SHA-256) |
| GPU NVIDIA | opsional. Hanya untuk `opini-gpu` (sentimen live). Tanpa GPU lewati `gpu-up`. |

Variabel lingkungan (GOPATH, GOCACHE, dll. ke E:) diatur oleh `deploy\setup-e-drive.ps1`. Jalankan `-DryRun` dulu, tampilkan hasilnya ke pengguna, baru jalankan sungguhan.

## 3. Langkah pemulihan (urutan ini penting)

### 3.1 Clone repo
```powershell
git clone https://github.com/deckemr-rgb/opini.git E:\Superapp\opini
cd E:\Superapp\opini
git log --oneline -1        # harus 85beebd (atau lebih baru)
```

### 3.2 Pasang repositori restic dan sandinya
Salin folder repositori ke `E:\opini-data\backup\restic`. Salin `restic.password` ke `E:\opini-data\secrets\` lalu kunci ACL
(sama seperti `Write-SecretFile` di `tasks.ps1`). Jangan menampilkan isinya.
```powershell
New-Item -ItemType Directory -Force E:\opini-data\secrets | Out-Null
# (salin restic.password ke E:\opini-data\secrets\ dulu)
$f = 'E:\opini-data\secrets\restic.password'
$sid = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
icacls $f /inheritance:r /grant:r ('*' + $sid + ':(F)') '*S-1-5-18:(F)' '*S-1-5-32-544:(F)'
$restic = 'E:\tools\restic\restic_0.20.0_windows_amd64.exe'
$r = @('-r','E:\opini-data\backup\restic','--password-file',$f)
& $restic @r check            # harus: no errors were found
& $restic @r snapshots        # harus memuat 09af1c52
```

### 3.3 Pulihkan file ke folder sementara, lalu pasang
```powershell
$T = 'E:\opini-pemulihan'
& $restic @r restore latest --target $T
# hasil: $T\secrets, $T\thumbs, $T\exports, $T\raw, $T\archive  (path asli E:\opini-data\... dipetakan ke subfolder)
```
Periksa struktur hasilnya (`Get-ChildItem $T`). Lalu salin ke `E:\opini-data\`:
- `secrets\*` KECUALI `.opini-backup-stage` (itu dump sementara, dipakai di 3.5).
- `thumbs`, `exports`, `raw`, `archive`.

**JANGAN jalankan `.\tasks.ps1 setup` sebelum `secrets\opini.env` dan `postgres.env` hasil restore terpasang.**
`setup` membuat kunci baru bila file belum ada. Kunci `OPINI_INSTANCE_KEY` baru membuat data terenkripsi
(identitas asli, sesi Telegram, kredensial akun) tidak bisa dibuka lagi, dan tidak bisa dipulihkan.

Setelah dipasang, kunci ACL file `.env` di `secrets` bila belum (lihat contoh icacls di atas).

### 3.4 Nyalakan Postgres kosong
```powershell
docker compose -f deploy\docker-compose.yml --profile core up -d postgres
docker ps --filter name=opini-postgres      # tunggu (healthy)
```
Volume `opini-pgdata` dibuat baru dengan sandi dari `postgres.env` hasil restore. Port: `127.0.0.1:5433`.

### 3.5 Muat dump ke database
```powershell
$dump = "$T\secrets\.opini-backup-stage\database.dump"     # atau opini-db-20261222-1523.dump
docker cp $dump opini-postgres:/tmp/restore.dump
docker exec opini-postgres pg_restore -U opini -d opini --no-owner --clean --if-exists /tmp/restore.dump
docker exec opini-postgres rm -f /tmp/restore.dump
```
Teruji di device lama (22 Des 2026) ke database sementara: 4 pengguna, `goose_db_version` maksimum 17,
ekstensi `plpgsql`, `pg_trgm`, `unaccent`, `vector`. Peringatan `--clean` tentang objek yang belum ada pada DB kosong itu wajar.
Jika `pg_restore` mengeluarkan galat nyata (bukan peringatan), hentikan dan laporkan.

Pemulihan resmi proyek (`opini backup pulihkan`, dengan penerapan ulang ledger pencabutan) ada di `docs/tasks/m6-backup.md`.
Pakai jalur itu bila `revocations.jsonl` ada. Jalur manual di atas tidak menerapkan ledger.

### 3.6 Build dan jalankan
```powershell
.\tasks.ps1 setup           # sekarang aman: file secrets sudah ada, tidak ditimpa
.\tasks.ps1 build
.\bin\opini.exe doctor
.\bin\opini.exe migrate status      # harus versi 17, tidak ada yang tertunda
.\tasks.ps1 up              # postgres, build, migrate up, serve --with-worker di http://127.0.0.1:8080
```
`tasks.ps1 up` berjalan di latar depan. Jalankan di proses tersembunyi atau jendela terpisah bila perlu.

### 3.7 Verifikasi
```powershell
.\bin\opini.exe user list                                  # 4 akun
(Invoke-WebRequest http://127.0.0.1:8080/login -UseBasicParsing).StatusCode   # 200
```
Login lewat browser dengan salah satu akun. Kata sandi dipegang pengguna. Bila pengguna lupa, `opini user add`
(meminta kata sandi di terminal interaktif, minimal 12 karakter) harus dijalankan pengguna sendiri. Agen tidak punya TTY.
Jangan melewati batas 12 karakter dengan menulis hash langsung ke DB kecuali pengguna meminta eksplisit.

## 4. Setelah aplikasi hidup

- **Akun kolektor media sosial** (X, TikTok, Instagram, Facebook) tersimpan terenkripsi di DB dan ikut terpulihkan.
  `secrets\tiktok-browser-profiles\` adalah profil Chromium dari device lama. Sesi login-nya bisa tidak berlaku di device baru.
  Bila kanal gagal, minta pengguna login ulang lewat halaman Operasional atau `opini account add`. Jangan minta cookie di chat.
- **Jangan jalankan Opini di dua device sekaligus** dengan akun kolektor yang sama. Matikan server di device lama dulu setelah device baru terverifikasi.
- **Worker Python/Node** (kanal sosial): `uv sync --frozen` di `workers\facebook`, `workers\glotlid`, `workers\instagram`, `workers\tiktok`, `workers\x`;
  `npm ci` di `workers\playstore`. `workers\bps` dan `workers\readstat` tidak punya `pyproject.toml` atau lockfile di repo, jadi
  dependensinya tidak ter-pin. Periksa dulu sebelum mengandalkannya.
- **Playwright/Chromium**: cache browser ada di `E:\opini-data\ms-playwright` (tidak ikut backup). Pasang ulang bila worker TikTok memintanya.
- **Backup berkala**: `deploy\schedule-backup.ps1` (lihat `docs/tasks/m6-backup.md`). Buat repositori restic baru dengan `opini backup init` di device baru.
  Jangan pakai ulang repositori lama sebagai tujuan tulis sebelum pengguna memutuskan.

## 5. Model dan alat berat (tidak ada di backup)

Folder `E:\opini-data\models\{gguf,glotlid,ollama,onnx,whisper}` memakai ±22 GB. Sumber, revisi, dan SHA-256 ada di `docs/VERSIONS.md` (bagian Model whisper, Model e5/NER/NLI, Model LLM SEA-LION, Model glotlid). Jangan menebak ID model HF.

- **Ollama**: pasang ke `E:\Ollama`. Pengguna ingin pemakaian ringan di laptop. Variabel pengguna di device lama:
  `OLLAMA_MODELS=E:\opini-data\models\ollama`, `OLLAMA_MAX_LOADED_MODELS=1`, `OLLAMA_NUM_PARALLEL=1`, `OLLAMA_KEEP_ALIVE=2m`,
  `OLLAMA_CONTEXT_LENGTH=4096`, `OLLAMA_FLASH_ATTENTION=1`, `OLLAMA_KV_CACHE_TYPE=q8_0`, `OLLAMA_HOST=127.0.0.1:11434`.
  Konfirmasi dulu ke pengguna sebelum mengubah variabel lingkungan (aturan 8 di `CLAUDE.md`).
  Server Ollama yang dijalankan dari shell agen ikut mati bersama shell. Nyalakan tray app lewat `explorer.exe "E:\Ollama\ollama app.exe"`.
- **LLM bawaan**: `sealion-e2b:q4_k_m` (`OPINI_LLM_MODEL`). Tarik via `ollama pull` sering gagal di CDN. Prosedur `ollama create` dari GGUF
  yang diverifikasi SHA-256 ada di `docs/VERSIONS.md` bagian "Model LLM SEA-LION (M0b(3), Ollama)". Model harus berjalan 100% di GPU.
- **Whisper**: `.\tasks.ps1 bench-whisper` mengunduh `whisper-server` dan model dengan cek SHA-256 (hanya perlu bila memakai transkripsi).
- **opini-gpu** (sentimen live, perlu GPU NVIDIA): `.\tasks.ps1 gpu-up` membangun image `opini-gpu:dev` dari `deploy/Dockerfile.gpu` (lama, jalankan di latar belakang dengan log di `E:\opini-data\logs\`).

## 6. Yang TIDAK boleh dilakukan di device baru (tanpa persetujuan eksplisit pengguna)

`docker compose down -v`, `docker volume rm/prune`, `docker system prune`, `wsl --unregister`, `goose down/reset` di DB utama,
menghapus isi `E:\opini-data\`, `git push --force`, mengubah `.wslconfig` atau env var di luar daftar M0.
Jangan menghapus data di device lama sebelum pengguna memastikan device baru lengkap dan terverifikasi.

## 7. Laporan akhir ke pengguna

Laporkan apa adanya: hasil `restic check`, `pg_restore` (ada galat atau tidak), `migrate status`, jumlah akun, status halaman login,
dan bagian yang belum lengkap (model, worker, akun kolektor, GPU). Jangan menulis "selesai" sebelum perintah verifikasi di 3.7 dijalankan.
Catat penyimpangan di `docs/PROGRESS.md` dan, bila perlu, ADR di `docs/DECISIONS.md`.

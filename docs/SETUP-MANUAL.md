# SETUP-MANUAL — langkah [MANUAL] untuk pengguna

Semua langkah di sini dikerjakan **oleh pengguna sendiri** (atau oleh Claude hanya setelah disetujui
eksplisit di chat). Setelah tiap langkah dikonfirmasi, Claude menjalankan perintah **Verifikasi** dan
menempel hasilnya ke `docs/PROGRESS.md`.

Kondisi awal (diperiksa 2026-12-01): C: 13,3 GB kosong, E: 172 GB kosong. Docker Desktop terpasang tetapi
mati. Go & Ollama belum ada. Node v22.23.0, uv 0.12.0, ffmpeg 8.1.1 sudah ada. Driver NVIDIA 591.66.
Mode daya: Balanced. Env var M0 sudah diset oleh `deploy/setup-e-drive.ps1` (log di `E:\opini-data\logs\`).

---

## (a) Lokasi disk Docker — **SUDAH DI E:, cukup nyalakan Docker**

**Tujuan:** VHDX Docker (image + named volume Postgres) tidak memakan C:.

Kondisi: disk image sudah di `E:\DockerDesktopWSL\DockerDesktopWSL\disk\docker_data.vhdx` (96 GB).
Tidak perlu dipindah ke `E:\docker` (lihat ADR-003).

1. Buka **Docker Desktop** dari Start menu, tunggu ikon paus di tray berstatus *Engine running*.
2. (Cek saja) Settings → Resources → Advanced → *Disk image location* harus `E:\DockerDesktopWSL`.
3. (Disarankan) Settings → General → centang *Start Docker Desktop when you sign in* — supaya
   `tasks.ps1 up` tidak gagal setelah reboot.

**Verifikasi (Claude):**
```powershell
Get-ChildItem E:\DockerDesktopWSL -Recurse -Filter *.vhdx | Select FullName,Length
docker info --format '{{.ServerVersion}} {{.MemTotal}} {{.NCPU}}'
```

---

## (b) Batas memori WSL2 — **butuh persetujuan di chat**

**Tujuan:** VM WSL2 (Docker) dibatasi 12 GB RAM agar laptop 28 GB tetap lega.

Langkah ini mengubah `.wslconfig` dan menjalankan `wsl --shutdown` (menghentikan semua distro WSL dan
Docker sementara). Karena termasuk tindakan destruktif (§2.8), **Claude baru mengerjakannya setelah
pengguna menulis "setuju .wslconfig" di chat.** Yang akan Claude lakukan:

1. Backup: `Copy-Item $env:USERPROFILE\.wslconfig $env:USERPROFILE\.wslconfig.bak-<tanggal>`.
2. Tulis isi `deploy/wslconfig.example` (memory=12GB, swap=8GB, processors=8, autoMemoryReclaim=gradual,
   sparseVhd=true; baris lama `nestedVirtualization=true` dipertahankan).
3. `wsl --shutdown`, lalu pengguna menyalakan ulang Docker Desktop.

Pastikan tidak ada pekerjaan yang sedang berjalan di Ubuntu-24.04 / Docker sebelum menyetujui.

**Verifikasi (Claude):**
```powershell
Get-Content $env:USERPROFILE\.wslconfig
docker info --format '{{.MemTotal}}'   # ~12 GB (sekitar 12.5e9 byte)
```

---

## (c) NVIDIA — matikan sysmem fallback

**Tujuan:** VRAM penuh tidak diam-diam tumpah ke RAM (job jadi 5–20× lebih lambat tanpa error).

1. Klik kanan desktop → **Show more options** → **NVIDIA Control Panel**.
2. Panel kiri: **3D Settings → Manage 3D settings** → tab **Global Settings**.
3. Cari baris **CUDA - Sysmem Fallback Policy** → pilih **Prefer No Sysmem Fallback**.
4. Klik **Apply** (kanan bawah).

**Verifikasi:** konfirmasi pengguna di chat (tidak ada perintah CLI resmi untuk membaca setelan ini).

---

## (d) Daya — Performance + lid "do nothing" saat dicolok

**Tujuan:** job malam tidak berhenti karena laptop tidur / throttle.

1. Settings (Win+I) → **System → Power & battery** → **Power mode** = **Best performance**.
   (Bila ada Lenovo Vantage / Legion Space: pilih mode **Performance**, Fn+Q sampai LED putih/merah.)
2. Win+R → `control powercfg.cpl` → kiri: **Choose what closing the lid does** →
   **When I close the lid / Plugged in** = **Do nothing** → **Save changes**.
3. Charger tetap terpasang saat menjalankan job berat.

**Verifikasi (Claude):**
```powershell
powercfg /getactivescheme
powercfg /q SCHEME_CURRENT SUB_BUTTONS LIDACTION   # "Current AC Power Setting Index: 0x00000000"
```

---

## (e) Instalasi tool — Go dan Ollama (ke E:), lalu buka ulang VS Code

**Tujuan:** toolchain tersedia tanpa menulis ke C:.

1. **Go** — unduh MSI **versi stabil terbaru** dari <https://go.dev/dl/> (`go1.x.y.windows-amd64.msi`).
   Saat wizard menanyakan folder tujuan, ganti ke **`E:\tools\go\`** (JANGAN `E:\go` — itu GOPATH,
   dan jangan `C:\Program Files\Go`). Lihat ADR-005.
2. **Ollama** — unduh `OllamaSetup.exe` dari <https://ollama.com/download/windows>, lalu di PowerShell:
   ```powershell
   & "$env:USERPROFILE\Downloads\OllamaSetup.exe" /DIR="E:\Ollama"
   ```
   Setelah selesai: klik kanan ikon Ollama di tray → **Quit Ollama**, lalu jalankan lagi dari Start menu
   (agar `OLLAMA_MODELS=E:\opini-data\models\ollama` terbaca). Belum perlu mengunduh model apa pun.
3. **Node** — tidak perlu: v22.23.0 (LTS) sudah ada. **ffmpeg** — tidak perlu: 8.1.1 sudah ada (ADR-004).
4. **yt-dlp** — dikerjakan Claude setelah restart: `uv tool install yt-dlp` (masuk ke `E:\uv\tools`).
5. **Tutup VS Code sepenuhnya** (semua jendela), lalu buka lagi **folder `E:\Superapp\opini`**
   (File → Open Folder). Mulai sesi Claude Code baru di folder itu dan tempel:
   *"Baca `CLAUDE.md`, `docs/PROMPT.md`, dan `docs/PROGRESS.md` (bagian 'Status saat ini' dan 'Langkah
   berikutnya'), lalu lanjutkan tepat dari langkah berikutnya. Jangan mengulang langkah yang sudah
   terverifikasi."*

**Verifikasi (Claude):**
```powershell
go version; go env GOROOT GOPATH GOMODCACHE GOCACHE GOTMPDIR
$env:OLLAMA_MODELS; ollama --version; (Get-Command ollama).Source
Test-Path "$env:USERPROFILE\.ollama\models"   # sebaiknya False / kosong
```
Bila ada path yang masih mengarah ke C:, Claude **berhenti dan melaporkan**.

---

## Catatan: kompak VHDX (nanti, bukan sekarang)

Windows 11 Home tidak punya `Optimize-VHD`. Kompak dilakukan dengan `diskpart`
(`select vdisk file=E:\DockerDesktopWSL\DockerDesktopWSL\disk\docker_data.vhdx`, `attach vdisk readonly`,
`compact vdisk`, `detach vdisk`) setelah `wsl --shutdown` — **hanya dengan persetujuan pengguna**.

## (f) Telegram — akun & kanal kurasi (M1)

Tujuan: mengaktifkan kanal Telegram di Pencarian. Collector hanya **membaca** kanal publik yang Anda daftarkan
(messages.search); tidak pernah bergabung ke kanal atau mengirim pesan. Kredensial **tidak pernah** dikirim lewat
chat — semua diketik sendiri di terminal (input tersembunyi), disimpan terenkripsi AES-256-GCM di tabel
`accounts` (kunci instans `E:\opini-data\secrets\opini.env`), tidak ada file sesi plaintext.

1. Buat aplikasi API: buka https://my.telegram.org → login dengan nomor Anda → **API development tools** →
   isi *App title* (mis. `opini-riset`) & *Short name* → **Create application**. Catat `api_id` (angka) dan
   `api_hash` (32 karakter). Jangan tempel nilai ini di chat.
2. Di PowerShell (folder repo, DB berjalan):
   ```powershell
   .\bin\opini.exe account add --platform telegram --label riset1
   ```
   Isi berturut-turut (tidak tampil di layar): `api_id`, `api_hash`, nomor telepon (+62…), kode OTP yang masuk
   ke aplikasi Telegram, lalu kata sandi 2FA bila akun memakainya. Sukses → `Akun telegram "riset1" disimpan`.
   Menjalankan ulang dengan label sama = login ulang (sesi diganti).
3. Daftarkan kanal publik (username, `@nama`, atau tautan `t.me/nama`):
   ```powershell
   .\bin\opini.exe telegram channel add kompastv
   .\bin\opini.exe telegram channel add cnnindonesia
   .\bin\opini.exe telegram channel list
   ```
   Hapus: `opini telegram channel remove <username>`.
4. Verifikasi:
   ```powershell
   .\bin\opini.exe account list --platform telegram   # STATUS aktif, tanpa rahasia
   ```
   Lalu di UI Pencarian centang **Telegram**, cari kata kunci yang baru dibahas kanal terdaftar (rentang 7 hari).
   Harapan: kanal Telegram berstatus berjalan → selesai dan kartu Telegram muncul (tanpa gambar, tautan
   `https://t.me/<kanal>/<id>`). `telegram channel list` menampilkan TER-RESOLVE = ya.
5. Bila bermasalah:
   - Progres "Telegram belum aktif…" → belum ada akun aktif / kanal; ulangi langkah 2–3.
   - Status akun `cooldown` → kena FLOOD_WAIT; tunggu sampai kolom JEDA SAMPAI lewat (otomatis aktif lagi).
   - Status `checkpoint`/`banned` → sesi dicabut (mis. logout dari perangkat lain); ulangi langkah 2.
   - Kolom GALAT TERAKHIR kanal berisi `USERNAME_NOT_OCCUPIED`/`CHANNEL_PRIVATE` → username salah/kanal privat.
   - Nonaktifkan sementara: `opini account disable --platform telegram --label riset1` (aktifkan: `account enable`).

## (g) Fine-tune emosi multihead di Kaggle (M3, opsional)

Tujuan: mengaktifkan grafik **Emosi** dan sentimen hasil fine-tune (IndoBERTweet, SmSA + EmoT). Tanpa langkah ini
Opini tetap berjalan dengan sentimen baseline w11wo dan Emosi berstatus "belum tersedia" (tidak memblokir M4).
Agen tidak login ke Kaggle; Anda menjalankan notebook dengan akun sendiri.

Langkah klik demi klik: **`ml/README.md` bagian "Fine-tune multihead di Kaggle"** (unggah
`ml/finetune_multihead.ipynb` → GPU + Internet ON → Run All → unduh `indobertweet-multihead.zip` → ekstrak ke
`E:\opini-data\models\onnx\` → cek `SHA256SUMS` → `docker restart opini-gpu`).

Verifikasi: `docker logs --since 2m opini-gpu 2>&1 | Select-String "multihead"` menampilkan
`model multihead dipakai (sentimen + emosi)`.

## S2 pada dua laptop

Administrator tim menyediakan peer Tailscale, grant perangkat, dan konfigurasi lokal untuk laptop kolektor. Verifikasi pada laptop kedua dengan `tailscale status`, lalu jalankan `opini worker --team --queues=collect:*`. Periksa detak `collect-team:<host>` dan penyelesaian satu pencarian uji di basis data instans. [Langkah koneksi, port dan pembatasan antrean](tasks/m6-jaringan-s2.md)

## Jalankan hanya dengan Docker (laptop tanpa Go / drive E:)

Tujuan: membuka UI Opini tanpa instalasi lain. Data disimpan di volume Docker, terpisah dari instalasi utama. Lihat ADR-DOCKER-APP.

1. Nyalakan Docker Desktop sampai *Engine running*.
2. Di PowerShell (build pertama perlu mengunduh image dan modul Go):
   ```powershell
   irm https://raw.githubusercontent.com/deckemr-rgb/opini/main/deploy/docker-compose.app.yml | docker compose -f - up -d --build
   ```
3. Buat admin. Kata sandi minimal 12 karakter, diketik sendiri dan tidak tampil di layar:
   ```powershell
   docker exec -it opini-app opini user add --username admin --role admin
   ```
4. Buka <http://127.0.0.1:8080/login>.

Verifikasi: `docker ps` menampilkan `opini-app` dan `opini-app-db` berstatus `healthy`.
Hentikan / nyalakan lagi: `docker stop opini-app opini-app-db` / `docker start opini-app-db opini-app`.
Jangan menghapus volume `opini-app-*`: isinya database dan kunci instans.

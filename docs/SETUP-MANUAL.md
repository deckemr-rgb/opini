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

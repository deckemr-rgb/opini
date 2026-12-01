# tasks.ps1 - task runner Opini (Windows PowerShell 5.1, ASCII-only).
# Pemakaian: .\tasks.ps1 <perintah>   (lihat .\tasks.ps1 help)
# Aturan: tidak ada operasi destruktif volume Docker di skrip ini (lihat CLAUDE.md butir 8).
param([Parameter(Position=0)][string]$Task='help')

$ErrorActionPreference = 'Stop'
$Root = $PSScriptRoot
Set-Location $Root

$TailwindVersion = 'v4.3.5'
$TailwindUrl = 'https://github.com/tailwindlabs/tailwindcss/releases/download/v4.3.5/tailwindcss-windows-x64.exe'
$TailwindSha256 = '2803583268c53f4713e89943e211081fddb186c0a4a7d07b5c342c6ae853ec95'
$TemplVersion = 'v0.3.1118'
$StaticcheckVersion = '2026.2.2'
$Compose = Join-Path $Root 'deploy\docker-compose.yml'
$BinDir = Join-Path $Root 'bin'
$Tailwind = Join-Path $BinDir 'tailwindcss.exe'
$OpiniExe = Join-Path $BinDir 'opini.exe'

function Get-UserEnv([string]$Name, [string]$Default) {
    $v = [Environment]::GetEnvironmentVariable($Name, 'Process')
    if ([string]::IsNullOrEmpty($v)) { $v = [Environment]::GetEnvironmentVariable($Name, 'User') }
    if ([string]::IsNullOrEmpty($v)) { $v = $Default }
    return $v
}

# Env proses: semua cache/tool di E: (ADR-002). Tidak pernah menyentuh env user permanen.
function Set-OpiniEnv {
    $env:GOPATH = Get-UserEnv 'GOPATH' 'E:\go'
    $env:GOMODCACHE = Get-UserEnv 'GOMODCACHE' 'E:\go\pkg\mod'
    $env:GOCACHE = Get-UserEnv 'GOCACHE' 'E:\go\cache'
    $env:GOTMPDIR = Get-UserEnv 'GOTMPDIR' 'E:\go\tmp'
    $env:OPINI_DATA = Get-UserEnv 'OPINI_DATA' 'E:\opini-data'
    $env:CGO_ENABLED = '0'
    $prefix = 'E:\tools\go\bin;E:\go\bin;E:\uv\bin;' + $BinDir + ';'
    if (-not $env:PATH.StartsWith($prefix)) { $env:PATH = $prefix + $env:PATH }
    foreach ($d in @($env:GOCACHE, $env:GOTMPDIR, (Join-Path $env:OPINI_DATA 'logs'), (Join-Path $env:OPINI_DATA 'tmp'))) {
        if (-not (Test-Path $d)) { New-Item -ItemType Directory -Force $d | Out-Null }
    }
}

function Invoke-Native([string]$Exe, [string[]]$ArgList) {
    & $Exe @ArgList
    if ($LASTEXITCODE -ne 0) { throw ("gagal: " + $Exe + " " + ($ArgList -join ' ') + " (exit " + $LASTEXITCODE + ")") }
}

function Test-Cmd([string]$Name) {
    return [bool](Get-Command $Name -ErrorAction SilentlyContinue)
}

function Get-FileSha256([string]$Path) {
    return (Get-FileHash -Algorithm SHA256 -Path $Path).Hash.ToLowerInvariant()
}

function New-RandomAlnum([int]$Length) {
    $chars = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789'
    $rng = New-Object System.Security.Cryptography.RNGCryptoServiceProvider
    $sb = New-Object System.Text.StringBuilder
    $buf = New-Object byte[] 1
    while ($sb.Length -lt $Length) {
        $rng.GetBytes($buf)
        # rejection sampling: 248 = 62*4, hindari bias modulo
        if ($buf[0] -lt 248) { [void]$sb.Append($chars[$buf[0] % 62]) }
    }
    $rng.Dispose()
    return $sb.ToString()
}

function New-RandomBase64([int]$Bytes) {
    $rng = New-Object System.Security.Cryptography.RNGCryptoServiceProvider
    $buf = New-Object byte[] $Bytes
    $rng.GetBytes($buf)
    $rng.Dispose()
    return [Convert]::ToBase64String($buf)
}

# Tulis file rahasia: buat kosong -> kunci ACL (user+SYSTEM+Administrators) -> isi. Nilai tidak dicetak.
function Write-SecretFile([string]$Path, [string]$Content) {
    $utf8 = New-Object System.Text.UTF8Encoding $false
    [System.IO.File]::WriteAllText($Path, '', $utf8)
    $sid = [System.Security.Principal.WindowsIdentity]::GetCurrent().User.Value
    & icacls $Path /inheritance:r /grant:r ('*' + $sid + ':(F)') '*S-1-5-18:(F)' '*S-1-5-32-544:(F)' | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "icacls gagal untuk $Path" }
    [System.IO.File]::WriteAllText($Path, $Content, $utf8)
}

function Task-Setup {
    Write-Host '== setup =='
    if (-not (Test-Cmd 'go')) { throw 'go tidak ditemukan. Pasang Go ke E:\tools\go (lihat docs/SETUP-MANUAL.md).' }
    Write-Host ('[OK] ' + (& go version))
    if (-not (Test-Path (Join-Path $env:GOPATH 'bin\templ.exe'))) {
        Write-Host "memasang templ $TemplVersion ..."
        Invoke-Native 'go' @('install', "github.com/a-h/templ/cmd/templ@$TemplVersion")
    }
    Write-Host ('[OK] templ ' + (& templ version))
    if (-not (Test-Path (Join-Path $env:GOPATH 'bin\staticcheck.exe'))) {
        Write-Host "memasang staticcheck $StaticcheckVersion ..."
        Invoke-Native 'go' @('install', "honnef.co/go/tools/cmd/staticcheck@$StaticcheckVersion")
    }
    Write-Host ('[OK] staticcheck ' + (& staticcheck -version))

    if (-not (Test-Path $BinDir)) { New-Item -ItemType Directory -Force $BinDir | Out-Null }
    if (-not (Test-Path $Tailwind)) {
        Write-Host "mengunduh tailwindcss $TailwindVersion ..."
        $tmp = $Tailwind + '.download'
        [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
        $old = $ProgressPreference; $ProgressPreference = 'SilentlyContinue'
        Invoke-WebRequest -UseBasicParsing -Uri $TailwindUrl -OutFile $tmp
        $ProgressPreference = $old
        $got = Get-FileSha256 $tmp
        if ($got -ne $TailwindSha256) {
            Remove-Item -Force $tmp
            throw "sha256 tailwindcss tidak cocok: dapat $got"
        }
        Move-Item -Force $tmp $Tailwind
    } else {
        $got = Get-FileSha256 $Tailwind
        if ($got -ne $TailwindSha256) { throw "sha256 bin\tailwindcss.exe tidak cocok ($got). Hapus file lalu ulangi setup." }
    }
    Write-Host "[OK] tailwindcss $TailwindVersion (sha256 cocok)"

    $sec = Join-Path $env:OPINI_DATA 'secrets'
    if (-not (Test-Path $sec)) { New-Item -ItemType Directory -Force $sec | Out-Null }
    $pgEnv = Join-Path $sec 'postgres.env'
    $opEnv = Join-Path $sec 'opini.env'
    $pw = $null
    if (-not (Test-Path $pgEnv)) {
        if (Test-Path $opEnv) {
            # pakai sandi yang sudah ada agar keduanya konsisten
            foreach ($l in Get-Content $opEnv) { if ($l -match '^\s*POSTGRES_PASSWORD\s*=\s*(.+)$') { $pw = $Matches[1].Trim() } }
        }
        if (-not $pw) { $pw = New-RandomAlnum 32 }
        Write-SecretFile $pgEnv ("POSTGRES_USER=opini`nPOSTGRES_DB=opini`nPOSTGRES_PASSWORD=" + $pw + "`n")
        Write-Host "[OK] dibuat $pgEnv (nilai tidak ditampilkan)"
    } else {
        Write-Host "[OK] $pgEnv sudah ada (tidak diubah)"
    }
    if (-not (Test-Path $opEnv)) {
        if (-not $pw) {
            foreach ($l in Get-Content $pgEnv) { if ($l -match '^\s*POSTGRES_PASSWORD\s*=\s*(.+)$') { $pw = $Matches[1].Trim() } }
        }
        if (-not $pw) { throw "POSTGRES_PASSWORD tidak terbaca dari $pgEnv" }
        $key = New-RandomBase64 32
        Write-SecretFile $opEnv ("POSTGRES_PASSWORD=" + $pw + "`nOPINI_INSTANCE_KEY=" + $key + "`n")
        Write-Host "[OK] dibuat $opEnv (nilai tidak ditampilkan)"
    } else {
        Write-Host "[OK] $opEnv sudah ada (tidak diubah)"
    }
    $pw = $null
    Write-Host 'setup selesai.'
}

function Task-Gen {
    Invoke-Native 'templ' @('generate')
    if (-not (Test-Path $Tailwind)) { throw 'bin\tailwindcss.exe belum ada: jalankan .\tasks.ps1 setup' }
    Invoke-Native $Tailwind @('-i', 'web/styles/app.css', '-o', 'web/static/css/app.css', '--minify')
}

function Get-GitVersion {
    $v = & git describe --tags --always --dirty 2>$null
    if ($LASTEXITCODE -ne 0 -or -not $v) { $v = 'dev' }
    return ($v | Out-String).Trim()
}

function Task-Build {
    Task-Gen
    $ver = Get-GitVersion
    $env:CGO_ENABLED = '0'
    Invoke-Native 'go' @('build', '-ldflags', ('-X github.com/opini-riset/opini/internal/config.Version=' + $ver), '-o', $OpiniExe, './cmd/opini')
    Write-Host "[OK] $OpiniExe ($ver)"
}

function Wait-PostgresHealthy([int]$TimeoutSec) {
    $deadline = (Get-Date).AddSeconds($TimeoutSec)
    while ((Get-Date) -lt $deadline) {
        $s = & docker inspect -f '{{.State.Health.Status}}' opini-postgres 2>$null
        if ($s -eq 'healthy') { Write-Host '[OK] opini-postgres healthy'; return }
        Start-Sleep -Seconds 2
    }
    throw "opini-postgres belum healthy setelah $TimeoutSec s (cek: docker logs opini-postgres)"
}

function Task-Up {
    Invoke-Native 'docker' @('compose', '-f', $Compose, '--profile', 'core', 'up', '-d', 'postgres')
    Wait-PostgresHealthy 60
    Task-Build
    & $OpiniExe migrate up
    if ($LASTEXITCODE -ne 0) { throw 'migrate up gagal' }
    & $OpiniExe serve --with-worker
}

# Write-GpuEnv menulis secrets\opini-gpu.env berisi HANYA POSTGRES_PASSWORD (diambil dari opini.env).
# opini-gpu tidak butuh OPINI_INSTANCE_KEY; env_file tersalin ke Config.Env container dan terlihat lewat
# `docker inspect`, jadi kunci instans tidak boleh ikut (review M1 r2 K/P-1). Ditulis ulang setiap gpu-up
# agar sandi yang berubah ikut; nilai tidak pernah dicetak.
function Write-GpuEnv {
    $sec = Join-Path $env:OPINI_DATA 'secrets'
    $opEnv = Join-Path $sec 'opini.env'
    $gpuEnv = Join-Path $sec 'opini-gpu.env'
    if (-not (Test-Path $opEnv)) { throw "$opEnv belum ada: jalankan .\tasks.ps1 setup" }
    $pw = $null
    foreach ($l in Get-Content $opEnv) { if ($l -match '^\s*POSTGRES_PASSWORD\s*=\s*(.+)$') { $pw = $Matches[1].Trim() } }
    if (-not $pw) { throw "POSTGRES_PASSWORD tidak terbaca dari $opEnv" }
    Write-SecretFile $gpuEnv ("POSTGRES_PASSWORD=" + $pw + "`n")
    $pw = $null
    Write-Host "[OK] $gpuEnv (hanya POSTGRES_PASSWORD; nilai tidak ditampilkan)"
}

# gpu-up: worker antrean gpu (sentimen live) di container opini-gpu. Image dibangun di latar belakang
# (log ke E:\opini-data\logs) bila belum ada; build ulang paksa: $env:OPINI_GPU_REBUILD='1'.
function Task-GpuUp {
    $logs = Join-Path $env:OPINI_DATA 'logs'
    $prev = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
    & docker image inspect opini-gpu:dev *> $null
    $missing = ($LASTEXITCODE -ne 0)
    $s = & docker inspect -f '{{.State.Health.Status}}' opini-postgres 2>$null
    $ErrorActionPreference = $prev
    if ($missing -or $env:OPINI_GPU_REBUILD -eq '1') {
        $stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
        $log = Join-Path $logs "gpu-build-$stamp.log"
        Write-Host "membangun opini-gpu:dev di latar belakang (beberapa menit), log: $log"
        $p = Start-Process -FilePath 'docker' -ArgumentList @('build', '-f', 'deploy/Dockerfile.gpu', '-t', 'opini-gpu:dev', '.') `
            -WorkingDirectory $Root -NoNewWindow -PassThru -RedirectStandardOutput $log -RedirectStandardError ($log + '.err')
        $null = $p.Handle  # agar ExitCode terbaca setelah WaitForExit (PS 5.1)
        $p.WaitForExit()
        if ($p.ExitCode -ne 0) { throw "build opini-gpu:dev gagal (exit $($p.ExitCode)), lihat $log.err" }
        Write-Host '[OK] image opini-gpu:dev'
    }
    if ($s -ne 'healthy') { throw 'opini-postgres belum berjalan/healthy: jalankan .\tasks.ps1 up dulu' }
    Write-GpuEnv
    Invoke-Native 'docker' @('compose', '-f', $Compose, '--profile', 'gpu', 'up', '-d', '--no-build', 'opini-gpu')
    Write-Host '[OK] opini-gpu berjalan. Log: docker logs -f opini-gpu  (atau E:\opini-data\logs\worker-gpu-*.log)'
}

# --- bench-whisper (M0b(4)) ---------------------------------------------------------------------
# whisper-server CUDA prebuilt dari rilis resmi whisper.cpp + model GGML dari HF ggerganov/whisper.cpp
# (revisi di-pin). Semua unduhan ke E:\opini-data, sha256 diverifikasi (docs/VERSIONS.md).
$WhisperVersion = 'v1.9.2'
$WhisperAsset = 'whisper-cublas-12.4.0-bin-x64.zip'
$WhisperZipSha256 = '443110ddaad70d4290ab2e77179e31cf712035bbc4fad56bb4519a90c917b39c'
$WhisperHfRev = '5359861c739e955e79d9a303bcbc70fb988958b1'
$WhisperModels = @{
    'ggml-large-v3-turbo-q5_0.bin' = '394221709cd5ad1f40c46e6031ca61bce88931e6e088c188294c6d5a55ffa7e2'
    'ggml-large-v3-turbo-q8_0.bin' = '317eb69c11673c9de1e1f0d459b253999804ec71ac4c23c17ecf5fbe24e259a1'
    'ggml-small.bin'               = '1be3a9b2063867b937e64e2ec7483364a79917e157fa98c5d94b5c1fffea987b'
}

# Save-Verified mengunduh $Url ke $Dest lewat curl.exe (cepat untuk berkas ratusan MB) lalu cek sha256.
function Save-Verified([string]$Url, [string]$Dest, [string]$Sha256) {
    if (Test-Path $Dest) {
        $got = Get-FileSha256 $Dest
        if ($got -ne $Sha256) { throw "sha256 $Dest tidak cocok ($got). Hapus berkas lalu ulangi." }
        return
    }
    $tmp = $Dest + '.part'
    Write-Host "mengunduh $Url ..."
    Invoke-Native 'curl.exe' @('-sSL', '--retry', '3', '-o', $tmp, $Url)
    $got = Get-FileSha256 $tmp
    if ($got -ne $Sha256) { Remove-Item -Force $tmp; throw "sha256 unduhan $Url tidak cocok: dapat $got" }
    Move-Item -Force $tmp $Dest
}

function Get-WhisperServer {
    $dir = Join-Path $env:OPINI_DATA ("tools\whisper\" + $WhisperVersion)
    $exe = Join-Path $dir 'cublas-12.4.0\Release\whisper-server.exe'
    if (Test-Path $exe) { return $exe }
    if (-not (Test-Path $dir)) { New-Item -ItemType Directory -Force $dir | Out-Null }
    $zip = Join-Path $dir $WhisperAsset
    Save-Verified ("https://github.com/ggml-org/whisper.cpp/releases/download/" + $WhisperVersion + "/" + $WhisperAsset) $zip $WhisperZipSha256
    Expand-Archive -Force -Path $zip -DestinationPath (Join-Path $dir 'cublas-12.4.0')
    if (-not (Test-Path $exe)) { throw "whisper-server.exe tidak ada setelah ekstrak $zip" }
    return $exe
}

function Get-WhisperModel([string]$Name) {
    if (-not $WhisperModels.ContainsKey($Name)) { throw "model whisper tidak dikenal: $Name (pilihan: $($WhisperModels.Keys -join ', '))" }
    $dir = Join-Path $env:OPINI_DATA 'models\whisper'
    if (-not (Test-Path $dir)) { New-Item -ItemType Directory -Force $dir | Out-Null }
    $p = Join-Path $dir $Name
    Save-Verified ("https://huggingface.co/ggerganov/whisper.cpp/resolve/" + $WhisperHfRev + "/" + $Name) $p $WhisperModels[$Name]
    return $p
}

function Write-MachineState([string]$Log, [string]$Label) {
    $lines = @("## $Label " + (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'))
    $lines += (& powercfg /getactivescheme | Out-String).Trim()
    $bat = Get-CimInstance Win32_Battery -ErrorAction SilentlyContinue
    if ($bat) { $lines += ("BatteryStatus=" + $bat.BatteryStatus + " (2=AC) charge=" + $bat.EstimatedChargeRemaining + "%") }
    $lines += (& nvidia-smi --query-gpu=temperature.gpu,clocks.sm,power.draw,memory.used --format=csv | Out-String).Trim()
    $lines | Tee-Object -FilePath $Log -Append | Write-Host
}

# Get-FreePort meminta port TCP bebas acak dari OS (127.0.0.1) lalu melepaskannya.
function Get-FreePort {
    $l = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0)
    $l.Start(); $p = $l.LocalEndpoint.Port; $l.Stop()
    return [string]$p
}

# Wait-WhisperHealth menunggu GET /health = 200 (model selesai dimuat); kembalikan detik sejak $Sw dimulai.
function Wait-WhisperHealth([string]$Url, [Diagnostics.Stopwatch]$Sw, $Proc, [int]$TimeoutSec = 180) {
    while ($Sw.Elapsed.TotalSeconds -lt $TimeoutSec) {
        if ($Proc.HasExited) { throw "whisper-server berhenti saat memuat (exit $($Proc.ExitCode))" }
        try {
            $r = Invoke-WebRequest -UseBasicParsing -TimeoutSec 2 -Uri "$Url/health"
            if ($r.StatusCode -eq 200) { return $Sw.Elapsed.TotalSeconds }
        } catch { }
        Start-Sleep -Milliseconds 100
    }
    throw "whisper-server tidak sehat dalam $TimeoutSec s"
}

# bench-whisper: nyalakan whisper-server (127.0.0.1, port acak, bukan 8080), ukur klip WAV, matikan lagi.
# Juga mencatat waktu muat (start proses -> /health 200) dan VRAM GPU total (nvidia-smi tiap 0,5 s).
# Env opsional: WHISPER_MODEL (default ggml-large-v3-turbo-q5_0.bin), WHISPER_PORT (0 = acak),
# WHISPER_CLIPS (E:\opini-data\tmp\whisper-clips), WHISPER_LIMIT (0 = semua), WHISPER_RUNS (1).
function Task-BenchWhisper {
    $model = Get-UserEnv 'WHISPER_MODEL' 'ggml-large-v3-turbo-q5_0.bin'
    $port = Get-UserEnv 'WHISPER_PORT' '0'
    if ($port -eq '0') { $port = Get-FreePort }
    $clips = Get-UserEnv 'WHISPER_CLIPS' (Join-Path $env:OPINI_DATA 'tmp\whisper-clips')
    $limit = Get-UserEnv 'WHISPER_LIMIT' '0'
    $runs = Get-UserEnv 'WHISPER_RUNS' '1'
    if ($port -eq '8080') { throw 'WHISPER_PORT 8080 dipakai server opini; pilih port lain' }
    $exe = Get-WhisperServer
    $modelPath = Get-WhisperModel $model
    if (-not (Test-Path $OpiniExe)) {
        Invoke-Native 'go' @('build', '-p', '1', '-o', $OpiniExe, './cmd/opini')
    }
    $logs = Join-Path $env:OPINI_DATA 'logs'
    $stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
    $tag = [IO.Path]::GetFileNameWithoutExtension($model)
    $log = Join-Path $logs "m0b-whisper-bench-$tag-$stamp.log"
    $srvLog = Join-Path $logs "m0b-whisper-server-$tag-$stamp.log"
    $vramLog = Join-Path $logs "m0b-whisper-vram-$tag-$stamp.csv"
    Write-MachineState $log 'sebelum'
    "port=$port" | Tee-Object -FilePath $log -Append | Write-Host
    # Sampler VRAM total GPU (termasuk opini-gpu + desktop) tiap 500 ms, mulai sebelum server dinyalakan.
    $smp = Start-Process -FilePath 'nvidia-smi' -ArgumentList @('--query-gpu=timestamp,memory.used', '--format=csv,noheader,nounits', '-lms', '500') `
        -NoNewWindow -PassThru -RedirectStandardOutput $vramLog
    Start-Sleep -Seconds 2
    $srv = $null
    try {
        $sw = [Diagnostics.Stopwatch]::StartNew()
        $srv = Start-Process -FilePath $exe -ArgumentList @('-m', $modelPath, '-l', 'id', '--host', '127.0.0.1', '--port', $port) `
            -WorkingDirectory (Split-Path $exe) -NoNewWindow -PassThru -RedirectStandardOutput $srvLog -RedirectStandardError ($srvLog + '.err')
        $loadSec = Wait-WhisperHealth "http://127.0.0.1:$port" $sw $srv
        ("load_sec={0:N2}" -f $loadSec) | Tee-Object -FilePath $log -Append | Write-Host
        $argList = @('bench', 'whisper', '--server', "http://127.0.0.1:$port", '--clips', $clips, '--limit', $limit, '--runs', $runs, '--transcript', '--json')
        $out = & $OpiniExe @argList
        $code = $LASTEXITCODE
        $out | Tee-Object -FilePath $log -Append | Write-Host
        Write-MachineState $log 'sesudah'
        if ($code -ne 0) { throw "bench whisper gagal (exit $code), log server: $srvLog.err" }
    } finally {
        if ($srv -and -not $srv.HasExited) { & taskkill /PID $srv.Id /T /F 2>$null | Out-Null }
        Start-Sleep -Seconds 2
        if ($smp -and -not $smp.HasExited) { & taskkill /PID $smp.Id /T /F 2>$null | Out-Null }
    }
    $mib = @(Get-Content $vramLog | ForEach-Object { ($_ -split ',')[-1].Trim() } | Where-Object { $_ -match '^\d+$' } | ForEach-Object { [int]$_ })
    if ($mib.Count -gt 0) {
        $base = ($mib | Select-Object -First 3 | Measure-Object -Minimum).Minimum
        $peak = ($mib | Measure-Object -Maximum).Maximum
        ("vram_samples={0} vram_baseline_mib={1} vram_peak_mib={2} vram_delta_mib={3}" -f $mib.Count, $base, $peak, ($peak - $base)) |
            Tee-Object -FilePath $log -Append | Write-Host
    }
    Write-Host "[OK] log: $log ; log server: $srvLog.err ; VRAM: $vramLog"
}

function Task-Dev {
    $logs = Join-Path $env:OPINI_DATA 'logs'
    $stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
    $procs = @()
    try {
        $procs += Start-Process -FilePath 'templ' -ArgumentList @('generate', '--watch') -NoNewWindow -PassThru `
            -RedirectStandardOutput (Join-Path $logs "dev-templ-$stamp.log") -RedirectStandardError (Join-Path $logs "dev-templ-$stamp.err.log")
        if (Test-Path $Tailwind) {
            $procs += Start-Process -FilePath $Tailwind -ArgumentList @('-i', 'web/styles/app.css', '-o', 'web/static/css/app.css', '--watch') -NoNewWindow -PassThru `
                -RedirectStandardOutput (Join-Path $logs "dev-tailwind-$stamp.log") -RedirectStandardError (Join-Path $logs "dev-tailwind-$stamp.err.log")
        } else {
            Write-Host '[!] bin\tailwindcss.exe belum ada: CSS tidak di-watch (jalankan .\tasks.ps1 setup)'
        }
        Write-Host "log watcher: $logs\dev-*-$stamp.log  (Ctrl+C untuk berhenti)"
        $env:OPINI_DEV = '1'
        & go run ./cmd/opini serve --with-worker --dev
    } finally {
        foreach ($p in $procs) {
            if ($p -and -not $p.HasExited) {
                & taskkill /PID $p.Id /T /F 2>$null | Out-Null
            }
        }
        Write-Host 'dev dihentikan.'
    }
}

# --- annotate-up (M4, ADR-M4-label-studio) -----------------------------------------------------------
# Label Studio LOKAL (profil compose annotate, 127.0.0.1:8081). Saat pertama: tulis secrets\labelstudio.env
# berisi email admin lokal, sandi acak, dan token API acak (40 hex) - dibaca label-studio saat start pertama
# untuk membuat admin + token (tanpa akun pihak ketiga). Nilai TIDAK dicetak. Data di E:\opini-data\labelstudio.
function Write-LabelStudioEnv {
    $sec = Join-Path $env:OPINI_DATA 'secrets'
    $lsEnv = Join-Path $sec 'labelstudio.env'
    if (Test-Path $lsEnv) { Write-Host "[OK] $lsEnv sudah ada (tidak ditimpa)"; return }
    if (-not (Test-Path $sec)) { throw "$sec belum ada: jalankan .\tasks.ps1 setup" }
    $rng = New-Object System.Security.Cryptography.RNGCryptoServiceProvider
    $buf = New-Object byte[] 20
    $rng.GetBytes($buf)
    $rng.Dispose()
    $token = -join ($buf | ForEach-Object { $_.ToString('x2') })
    $pw = New-RandomAlnum 24
    $content = "# Label Studio lokal (dibuat tasks.ps1 annotate-up). JANGAN di-commit/dibagikan.`n" +
        "LABEL_STUDIO_USERNAME=admin@opini.local`n" +
        "LABEL_STUDIO_PASSWORD=" + $pw + "`n" +
        "LABEL_STUDIO_USER_TOKEN=" + $token + "`n"
    Write-SecretFile $lsEnv $content
    $pw = $null; $token = $null; $content = $null
    Write-Host "[OK] $lsEnv dibuat (admin@opini.local + sandi + token API; nilai tidak ditampilkan)"
}

function Task-AnnotateUp {
    $data = Join-Path $env:OPINI_DATA 'labelstudio'
    if (-not (Test-Path $data)) { New-Item -ItemType Directory -Force $data | Out-Null }
    Write-LabelStudioEnv
    Invoke-Native 'docker' @('compose', '-f', $Compose, '--profile', 'annotate', 'up', '-d', 'label-studio')
    $deadline = (Get-Date).AddSeconds(180)
    while ((Get-Date) -lt $deadline) {
        $prev = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
        $s = & docker inspect -f '{{.State.Health.Status}}' opini-label-studio 2>$null
        $ErrorActionPreference = $prev
        if ($s -eq 'healthy') {
            Write-Host '[OK] Label Studio: http://127.0.0.1:8081 (login admin@opini.local; sandi di secrets\labelstudio.env)'
            if (Test-Path $OpiniExe) { & $OpiniExe validasi ls-users }
            return
        }
        Start-Sleep -Seconds 3
    }
    throw 'Label Studio belum healthy dalam 180 dtk: docker logs opini-label-studio'
}

# annotate-down menghentikan Label Studio (profil berat; data di E: tetap).
function Task-AnnotateDown {
    Invoke-Native 'docker' @('compose', '-f', $Compose, '--profile', 'annotate', 'stop', 'label-studio')
}

function Task-Help {
    Write-Host @'
Opini tasks.ps1 - perintah:
  setup    cek go/templ/staticcheck, unduh tailwindcss (verifikasi sha256), buat rahasia bila belum ada
  gen      templ generate + tailwind (minify)
  build    gen lalu go build -> bin\opini.exe (versi dari git describe)
  up       nyalakan postgres (profil core), tunggu healthy, build, migrate up, serve --with-worker
  dev      templ --watch + tailwind --watch + go run serve --dev (log di E:\opini-data\logs\dev-*.log)
  test     go test ./...
  lint     go vet ./... + staticcheck ./...
  e2e      bin\opini.exe e2e
  gpu-up   bangun image opini-gpu:dev bila belum ada (latar belakang + log), tulis secrets\opini-gpu.env, lalu compose up -d opini-gpu
  bench-whisper  M0b(4): nyalakan whisper-server CUDA (unduh + cek sha256 bila perlu), ukur klip WAV
           dengan bin\opini.exe bench whisper, lalu matikan. Env: WHISPER_MODEL, WHISPER_PORT (0=acak),
           WHISPER_CLIPS, WHISPER_LIMIT (0=semua), WHISPER_RUNS (1). Log: E:\opini-data\logs\m0b-whisper-*.log
  annotate-up    Label Studio lokal (profil annotate, 127.0.0.1:8081): buat secrets\labelstudio.env
           (admin lokal + token API acak, tidak dicetak) bila belum ada, compose up, tunggu healthy
  annotate-down  hentikan Label Studio (data di E:\opini-data\labelstudio tetap)
  doctor   bin\opini.exe doctor (pemeriksaan lingkungan)
  help     tampilkan bantuan ini
'@
}

Set-OpiniEnv
switch ($Task.ToLowerInvariant()) {
    'setup'  { Task-Setup }
    'gen'    { Task-Gen }
    'build'  { Task-Build }
    'up'     { Task-Up }
    'gpu-up' { Task-GpuUp }
    'bench-whisper' { Task-BenchWhisper }
    'annotate-up' { Task-AnnotateUp }
    'annotate-down' { Task-AnnotateDown }
    'dev'    { Task-Dev }
    'test'   { Invoke-Native 'go' @('test', './...') }
    'lint'   { Invoke-Native 'go' @('vet', './...'); Invoke-Native 'staticcheck' @('./...') }
    'e2e'    { if (-not (Test-Path $OpiniExe)) { Task-Build }; Invoke-Native $OpiniExe @('e2e') }
    'doctor' {
        if (Test-Path $OpiniExe) { & $OpiniExe doctor } else { & go run ./cmd/opini doctor }
        exit $LASTEXITCODE
    }
    'help'   { Task-Help }
    default  { Task-Help; Write-Host "perintah tidak dikenal: $Task"; exit 2 }
}

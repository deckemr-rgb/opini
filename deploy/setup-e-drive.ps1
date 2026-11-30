<#
.SYNOPSIS
  Opini M0a langkah 2: membuat folder data di E: dan mengatur env var USER agar semua cache/tool ke E:.

.DESCRIPTION
  - Hanya menyentuh env var dalam daftar M0 (docs/PROMPT.md M0a langkah 2) + PATH user
    (E:\uv\bin dan E:\go\bin).
  - TEMP/TMP TIDAK diubah (opini.exe mengatur TEMP=E:\opini-data\tmp untuk proses anak).
  - Nilai lama yang SUDAH mengarah ke E: dipertahankan (ADR-002) kecuali -ForceOverride.
  - Nilai lama yang mengarah ke C: (atau kosong) diganti.
  - Idempoten: aman dijalankan berulang.
  - ASCII-only supaya terbaca benar oleh Windows PowerShell 5.1 tanpa BOM.

.EXAMPLE
  powershell -NoProfile -ExecutionPolicy Bypass -File deploy\setup-e-drive.ps1 -DryRun
  powershell -NoProfile -ExecutionPolicy Bypass -File deploy\setup-e-drive.ps1
#>
[CmdletBinding()]
param(
  [switch]$DryRun,
  [switch]$ForceOverride
)
$ErrorActionPreference = 'Stop'

if (-not (Test-Path 'E:\')) { throw 'Drive E: tidak ditemukan. Berhenti.' }

$DataRoot = 'E:\opini-data'
$Dirs = @(
  "$DataRoot", "$DataRoot\raw", "$DataRoot\models", "$DataRoot\models\onnx", "$DataRoot\models\ollama",
  "$DataRoot\thumbs", "$DataRoot\archive", "$DataRoot\exports", "$DataRoot\backup", "$DataRoot\logs",
  "$DataRoot\secrets", "$DataRoot\tmp",
  'E:\go', 'E:\go\bin', 'E:\go\pkg\mod', 'E:\go\cache', 'E:\go\tmp',
  'E:\uv\cache', 'E:\uv\python', 'E:\uv\tools', 'E:\uv\bin',
  'E:\hf', 'E:\hf\torch', 'E:\cache', 'E:\tools', 'E:\ms-playwright', 'E:\npm-cache'
)

# Urutan = tabel M0a langkah 2.
$Vars = [ordered]@{
  GOPATH                   = 'E:\go'
  GOMODCACHE               = 'E:\go\pkg\mod'
  GOCACHE                  = 'E:\go\cache'
  GOTMPDIR                 = 'E:\go\tmp'
  UV_CACHE_DIR             = 'E:\uv\cache'
  UV_PYTHON_INSTALL_DIR    = 'E:\uv\python'
  UV_TOOL_DIR              = 'E:\uv\tools'
  UV_TOOL_BIN_DIR          = 'E:\uv\bin'
  OLLAMA_MODELS            = 'E:\opini-data\models\ollama'
  HF_HOME                  = 'E:\hf'
  TORCH_HOME               = 'E:\hf\torch'
  XDG_CACHE_HOME           = 'E:\cache'
  PLAYWRIGHT_BROWSERS_PATH = 'E:\ms-playwright'
  npm_config_cache         = 'E:\npm-cache'
  OPINI_DATA               = 'E:\opini-data'
}
$PathAdds = @('E:\uv\bin', 'E:\go\bin')

New-Item -ItemType Directory -Force -Path "$DataRoot\logs" | Out-Null
$ts = Get-Date -Format 'yyyyMMdd-HHmmss'
$log = "$DataRoot\logs\setup-e-drive-$ts.log"
function Write-Log([string]$msg) {
  Write-Host $msg
  Add-Content -Path $log -Value $msg -Encoding UTF8
}
function Test-OnE([string]$p) { return ($p -match '^[Ee]:\\') }

Write-Log ("setup-e-drive.ps1  {0}  DryRun={1} ForceOverride={2}" -f (Get-Date -Format s), $DryRun, $ForceOverride)

# 1) Folder
foreach ($d in $Dirs) {
  if (Test-Path $d) { Write-Log "[ada ] $d"; continue }
  if ($DryRun) { Write-Log "[buat] $d (dry-run)"; continue }
  New-Item -ItemType Directory -Force -Path $d | Out-Null
  Write-Log "[buat] $d"
}

# 2) ACL secrets: hanya user saat ini + SYSTEM + Administrators (tanpa pewarisan).
if (-not $DryRun) {
  $me = "$env:USERDOMAIN\$env:USERNAME"
  & icacls "$DataRoot\secrets" /inheritance:r /grant:r "${me}:(OI)(CI)F" "SYSTEM:(OI)(CI)F" "*S-1-5-32-544:(OI)(CI)F" | Out-Null
  if ($LASTEXITCODE -eq 0) { Write-Log "[acl ] $DataRoot\secrets -> $me, SYSTEM, Administrators" }
  else { Write-Log "[WARN] icacls secrets gagal (exit $LASTEXITCODE)" }
}

# 3) Env var user
$rows = @()
foreach ($k in $Vars.Keys) {
  $want = $Vars[$k]
  $cur = [Environment]::GetEnvironmentVariable($k, 'User')
  $action = ''
  if ($cur -eq $want) { $action = 'sama' }
  elseif ($cur -and (Test-OnE $cur) -and -not $ForceOverride) { $action = 'dipertahankan (sudah di E:, ADR-002)' }
  else {
    $action = $(if ($cur) { "diganti (lama: $cur)" } else { 'diset' })
    if (-not $DryRun) { [Environment]::SetEnvironmentVariable($k, $want, 'User') }
  }
  $final = $(if ($DryRun) { $(if ($action -like 'diganti*' -or $action -eq 'diset') { $want } else { $cur }) } else { [Environment]::GetEnvironmentVariable($k, 'User') })
  $rows += [pscustomobject]@{ Var = $k; Nilai = $final; Aksi = $action; OK = (Test-OnE $final) }
}

# 4) PATH user
$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
$parts = @($userPath -split ';' | Where-Object { $_ -ne '' })
foreach ($p in $PathAdds) {
  if ($parts -contains $p) { Write-Log "[PATH] sudah ada: $p"; continue }
  $parts += $p
  Write-Log ("[PATH] tambah: {0}{1}" -f $p, $(if ($DryRun) { ' (dry-run)' } else { '' }))
}
if (-not $DryRun) { [Environment]::SetEnvironmentVariable('Path', ($parts -join ';'), 'User') }

# 5) Ringkasan + verifikasi
Write-Log ''
Write-Log 'Env var user:'
foreach ($r in $rows) {
  $mark = $(if ($r.OK) { '[OK]' } else { '[!!]' })
  Write-Log ("{0} {1,-25} = {2,-32} {3}" -f $mark, $r.Var, $r.Nilai, $r.Aksi)
}
$tempU = [Environment]::GetEnvironmentVariable('TEMP', 'User')
Write-Log ("[info] TEMP user tidak diubah: {0}" -f $tempU)

$bad = @($rows | Where-Object { -not $_.OK })
$free = Get-PSDrive C, E | ForEach-Object { '{0}: {1} GB kosong' -f $_.Name, [math]::Round($_.Free / 1GB, 1) }
Write-Log ("[disk] " + ($free -join ' | '))
Write-Log "Log: $log"
if ($bad.Count -gt 0 -and -not $DryRun) {
  Write-Log ("GAGAL: {0} env var tidak mengarah ke E:" -f $bad.Count)
  exit 1
}
Write-Log 'Selesai. Tutup SEMUA jendela VS Code / terminal lalu buka lagi agar env var terbaca.'
exit 0

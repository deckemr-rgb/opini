[CmdletBinding(SupportsShouldProcess)]
param(
    [string]$Opini = (Join-Path $PSScriptRoot '..\bin\opini.exe'),
    [string]$Restic = 'restic.exe',
    [string]$Data = 'E:\opini-data',
    [string]$At = '02:00',
    [string]$Name = 'Opini - Cadangan malam',
    [switch]$Register
)
$ErrorActionPreference = 'Stop'
$binary = (Resolve-Path -LiteralPath $Opini).ProviderPath
$resticExe = (Get-Command -Name $Restic -CommandType Application -ErrorAction Stop).Source
$dataRoot = (Resolve-Path -LiteralPath $Data).ProviderPath
foreach ($path in @($binary, $resticExe, $dataRoot)) {
    if ([IO.Path]::GetPathRoot($path) -ne 'E:\' -or $path.Contains('"')) {
        throw 'Program dan direktori data Opini harus berada di E:.'
    }
}
$time = [datetime]::ParseExact($At, 'HH:mm', [Globalization.CultureInfo]::InvariantCulture)
$user = [Security.Principal.WindowsIdentity]::GetCurrent().Name
# Task Scheduler starts the executable directly. Only file paths appear in the task XML.
$arguments = 'backup buat --data "{0}" --restic "{1}"' -f $dataRoot, $resticExe
$action = New-ScheduledTaskAction -Execute $binary -Argument $arguments -WorkingDirectory (Split-Path -Parent $binary)
$trigger = New-ScheduledTaskTrigger -Daily -At $time
$principal = New-ScheduledTaskPrincipal -UserId $user -LogonType Interactive -RunLevel Limited
$settings = New-ScheduledTaskSettingsSet -StartWhenAvailable -WakeToRun -MultipleInstances IgnoreNew -ExecutionTimeLimit (New-TimeSpan -Hours 12)
$task = New-ScheduledTask -Action $action -Trigger $trigger -Settings $settings -Principal $principal -Description 'Terapkan retensi dan cadangkan data Opini lokal dengan restic.'
if ($Register) {
    if ($PSCmdlet.ShouldProcess($Name, 'Daftarkan jadwal harian')) {
        Register-ScheduledTask -TaskName $Name -InputObject $task -ErrorAction Stop
    }
} else {
    $task
}

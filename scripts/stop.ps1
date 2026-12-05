<#
.SYNOPSIS
  Stop the FanZheSou Windows backend (and optionally MySQL/Redis containers).

.DESCRIPTION
  PowerShell 5.1 compatible (UTF-8 with BOM).
  - Stops only the process recorded in logs\fanzhesou.pid / logs\server.pid, after
    verifying its executable path is <root>\bin\fanzhesou.exe.
  - Falls back to matching the project exe by name/path; never kills unrelated processes.
  - -Containers        : docker compose stop (keeps containers and data volumes)
  - -RemoveContainers  : docker compose down (removes containers/network, keeps volumes)

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File scripts\stop.ps1
  powershell -ExecutionPolicy Bypass -File scripts\stop.ps1 -Containers
#>
[CmdletBinding()]
param(
    [switch]$Containers,
    [switch]$RemoveContainers
)

$ErrorActionPreference = 'Continue'
$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root

$ExePath = Join-Path $Root 'bin\fanzhesou.exe'
$PidFiles = @((Join-Path $Root 'logs\fanzhesou.pid'), (Join-Path $Root 'logs\server.pid'))
$stopped = @()

function Stop-OneProcess([int]$ProcessId, [string]$Reason) {
    $proc = Get-Process -Id $ProcessId -ErrorAction SilentlyContinue
    if (-not $proc) { return $false }
    $info = Get-CimInstance Win32_Process -Filter "ProcessId=$ProcessId" -ErrorAction SilentlyContinue
    $path = ''
    if ($info) { $path = [string]$info.ExecutablePath }
    if ($path -and -not ($path -ieq $ExePath)) {
        Write-Warning "PID $ProcessId is $path, not $ExePath - refusing to stop it."
        return $false
    }
    Write-Host "Stopping backend PID $ProcessId ($Reason)"
    Stop-Process -Id $ProcessId -ErrorAction SilentlyContinue
    for ($i = 0; $i -lt 20; $i++) {
        Start-Sleep -Milliseconds 250
        if (-not (Get-Process -Id $ProcessId -ErrorAction SilentlyContinue)) { return $true }
    }
    Write-Warning "PID $ProcessId did not exit; forcing."
    Stop-Process -Id $ProcessId -Force -ErrorAction SilentlyContinue
    Start-Sleep -Milliseconds 500
    return (-not (Get-Process -Id $ProcessId -ErrorAction SilentlyContinue))
}

foreach ($pidFile in $PidFiles) {
    if (-not (Test-Path $pidFile)) { continue }
    $raw = (Get-Content -LiteralPath $pidFile -ErrorAction SilentlyContinue | Select-Object -First 1)
    $procId = 0
    if ([int]::TryParse([string]$raw, [ref]$procId)) {
        if (Stop-OneProcess -ProcessId $procId -Reason $pidFile) { $stopped += $procId }
    }
    Remove-Item -LiteralPath $pidFile -Force -ErrorAction SilentlyContinue
}

if ($stopped.Count -eq 0) {
    $candidates = Get-CimInstance Win32_Process -Filter "Name='fanzhesou.exe'" -ErrorAction SilentlyContinue
    foreach ($candidate in $candidates) {
        if ($candidate.ExecutablePath -and ($candidate.ExecutablePath -ieq $ExePath)) {
            if (Stop-OneProcess -ProcessId ([int]$candidate.ProcessId) -Reason 'process scan') {
                $stopped += [int]$candidate.ProcessId
            }
        }
    }
}

if ($stopped.Count -gt 0) {
    Write-Host ("Stopped: {0}" -f ($stopped -join ', '))
} else {
    Write-Host 'No FanZheSou backend process found (already stopped).'
}

$listener = Get-NetTCPConnection -LocalPort 8080 -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1
if ($listener) {
    Write-Warning "Port 8080 is still listening (PID $($listener.OwningProcess)). It may be another process; not killed."
}

if ($Containers -or $RemoveContainers) {
    if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
        Write-Warning 'docker CLI not found; containers not changed.'
    } elseif ($RemoveContainers) {
        Write-Host 'docker compose down (data volumes preserved)'
        & docker compose down
    } else {
        Write-Host 'docker compose stop (containers and data preserved)'
        & docker compose stop
    }
}

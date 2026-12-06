<#
.SYNOPSIS
  FanZheSou one-click Windows start: Docker infra -> WSL cross-build -> hidden exe -> health wait.

.DESCRIPTION
  PowerShell 5.1 compatible (UTF-8 with BOM).
  - Never overwrites a healthy instance.
  - Checks .env exists and required variable NAMES are set; never prints values.
  - Starts Docker Desktop / compose MySQL+Redis only when needed.
  - Builds bin\fanzhesou.exe inside WSL with GOOS=windows.
  - Writes a per-run app log logs\fanzhesou-<yyyyMMdd-HHmmss>.log via FZS_LOG_FILE,
    plus logs\server.out.log / logs\server.err.log for console/crash capture.
  - Archives non-empty previous console logs to logs\archive\ before truncation.
  - Writes PID files.

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File scripts\start.ps1 -Open
#>
[CmdletBinding()]
param(
    [switch]$Open,
    [switch]$SkipBuild,
    [switch]$AllowDegraded,
    [string]$Distro = 'Ubuntu'
)

# Native tools (docker/wsl) may write progress or NAT warnings to stderr; explicit
# checks below decide success instead of treating every stderr line as fatal.
$ErrorActionPreference = 'Continue'
$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root

$AppPort = 8080
$BaseUrl = "http://127.0.0.1:$AppPort"
$ExePath = Join-Path $Root 'bin\fanzhesou.exe'
$LogDir = Join-Path $Root 'logs'
$PidFiles = @((Join-Path $LogDir 'fanzhesou.pid'), (Join-Path $LogDir 'server.pid'))

function Write-Step([string]$Message) {
    Write-Host "[FanZheSou] $Message"
}

# Start-Process truncates its redirect targets. Keep the previous console capture
# (up to the last restart) by moving it into logs\archive\ instead of deleting it.
function Archive-ConsoleLog([string]$Path) {
    if (-not (Test-Path -LiteralPath $Path)) { return }
    $item = Get-Item -LiteralPath $Path -ErrorAction SilentlyContinue
    if (-not $item -or $item.Length -le 0) { return }
    $archiveDir = Join-Path $LogDir 'archive'
    New-Item -ItemType Directory -Force -Path $archiveDir | Out-Null
    $stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
    $dest = Join-Path $archiveDir ("{0}-{1}{2}" -f $item.BaseName, $stamp, $item.Extension)
    try {
        Move-Item -LiteralPath $Path -Destination $dest -Force
        Write-Host "  Archived: $dest"
    } catch {
        Write-Warning "Could not archive $Path; Start-Process will truncate it. $($_.Exception.Message)"
    }
}

function Test-Health {
    try {
        $h = Invoke-RestMethod -Uri "$BaseUrl/healthz" -TimeoutSec 3
        return ($null -ne $h -and $h.ok -eq $true)
    } catch {
        return $false
    }
}

function Get-Health {
    try { return Invoke-RestMethod -Uri "$BaseUrl/healthz" -TimeoutSec 3 } catch { return $null }
}

function Test-TcpPort([int]$Port) {
    $client = New-Object System.Net.Sockets.TcpClient
    try {
        $async = $client.BeginConnect('127.0.0.1', $Port, $null, $null)
        if (-not $async.AsyncWaitHandle.WaitOne(800, $false)) { return $false }
        $client.EndConnect($async)
        return $true
    } catch {
        return $false
    } finally {
        $client.Close()
    }
}

function Test-DockerDaemon {
    if (-not (Get-Command docker -ErrorAction SilentlyContinue)) { return $false }
    $null = & docker info 2>$null
    return ($LASTEXITCODE -eq 0)
}

function Start-DockerDesktop {
    $candidates = @(
        (Join-Path $env:ProgramFiles 'Docker\Docker\Docker Desktop.exe'),
        (Join-Path $env:LOCALAPPDATA 'Docker\Docker Desktop.exe')
    )
    $exe = $candidates | Where-Object { Test-Path $_ } | Select-Object -First 1
    if (-not $exe) {
        throw 'Docker Desktop not found. Install Docker Desktop (WSL2 backend) or start it manually.'
    }
    Write-Step "Starting Docker Desktop: $exe"
    Start-Process -FilePath $exe | Out-Null
    for ($i = 0; $i -lt 90; $i++) {
        Start-Sleep -Seconds 2
        if (Test-DockerDaemon) { return }
    }
    throw 'Docker daemon did not become ready within 180s. Start Docker Desktop manually and retry.'
}

function Test-ContainerHealthy([string]$Name) {
    $status = & docker inspect --format '{{.State.Health.Status}}' $Name 2>$null
    if ($LASTEXITCODE -eq 0 -and "$status".Trim() -eq 'healthy') { return $true }
    return $false
}

function Ensure-Infra {
    if (-not (Test-DockerDaemon)) {
        if (Get-Command docker -ErrorAction SilentlyContinue) {
            Start-DockerDesktop
        } else {
            throw 'Docker CLI not found. Install Docker Desktop (WSL2 backend).'
        }
    }
    Write-Step 'Starting MySQL/Redis containers (docker compose up -d)...'
    & docker compose up -d
    if ($LASTEXITCODE -ne 0) { throw 'docker compose up -d failed.' }

    $deadline = (Get-Date).AddSeconds(150)
    while ((Get-Date) -lt $deadline) {
        $mysqlOk = (Test-ContainerHealthy 'fanzhesou-mysql') -or (Test-TcpPort 13306)
        $redisOk = (Test-ContainerHealthy 'fanzhesou-redis') -or (Test-TcpPort 16379)
        if ($mysqlOk -and $redisOk) { return }
        Start-Sleep -Seconds 2
    }
    throw 'MySQL 13306 / Redis 16379 did not become ready within 150s. Check: docker compose ps; docker compose logs mysql redis'
}

function Read-EnvNames {
    $file = Join-Path $Root '.env'
    if (-not (Test-Path $file)) {
        throw 'Missing .env. Copy .env.example to .env and fill secrets locally; .env must never be committed.'
    }
    $map = @{}
    Get-Content -LiteralPath $file | ForEach-Object {
        if ($_ -match '^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=(.*)$') {
            $map[$matches[1]] = $matches[2].Trim()
        }
    }
    $required = @('DEEPSEEK_API_KEY', 'ZHIHU_ACCESS_SECRET', 'MYSQL_DSN', 'REDIS_ADDR')
    foreach ($name in $required) {
        $set = $map.ContainsKey($name) -and -not [string]::IsNullOrWhiteSpace($map[$name])
        if ($set) {
            Write-Host ("  {0,-24} set" -f $name)
        } else {
            Write-Warning ("  {0,-24} NOT set (demo/fallback may degrade)" -f $name)
        }
    }
    Write-Host '  Values are never printed by this script.'
}

function Stop-StaleBackend {
    foreach ($pidFile in $PidFiles) {
        if (-not (Test-Path $pidFile)) { continue }
        $raw = (Get-Content -LiteralPath $pidFile -ErrorAction SilentlyContinue | Select-Object -First 1)
        $stalePid = 0
        if (-not [int]::TryParse([string]$raw, [ref]$stalePid)) { continue }
        $proc = Get-Process -Id $stalePid -ErrorAction SilentlyContinue
        if (-not $proc) { Remove-Item -LiteralPath $pidFile -Force -ErrorAction SilentlyContinue; continue }
        $info = Get-CimInstance Win32_Process -Filter "ProcessId=$stalePid" -ErrorAction SilentlyContinue
        if ($info -and $info.ExecutablePath -and ($info.ExecutablePath -ieq $ExePath)) {
            Write-Warning "Stopping stale unhealthy backend PID $stalePid before replacing it."
            Stop-Process -Id $stalePid -Force -ErrorAction SilentlyContinue
            Start-Sleep -Milliseconds 800
        }
        Remove-Item -LiteralPath $pidFile -Force -ErrorAction SilentlyContinue
    }
}

# ---------- 1. Never overwrite a healthy instance ----------
if (Test-Health) {
    $h = Get-Health
    Write-Step "Already healthy at $BaseUrl - reusing the running instance (not overwritten)."
    Write-Host "  App:    $BaseUrl/"
    Write-Host "  Health: $BaseUrl/healthz"
    Write-Host "  Quota:  $BaseUrl/api/v1/quota/me"
    if ($h) { Write-Host ("  Mode:   storage={0} cache={1} engine={2} oauth_enabled={3}" -f $h.storage, $h.cache, $h.engine, $h.oauth_enabled) }
    if ($Open) { Start-Process $BaseUrl | Out-Null }
    exit 0
}

# ---------- 2. .env presence (names only, no values) ----------
Write-Step 'Checking .env ...'
Read-EnvNames

# ---------- 3. Infra ----------
try {
    Ensure-Infra
} catch {
    if (-not $AllowDegraded) { throw }
    Write-Warning $_.Exception.Message
    Write-Warning 'Continuing with -AllowDegraded: storage/cache may fall back to memory (data not persisted).'
}

# ---------- 4. Build via WSL ----------
# Stop an unhealthy old instance before building so the exe is not file-locked.
Stop-StaleBackend
if (-not $SkipBuild) {
    Write-Step 'Cross-building Windows exe via WSL (GOOS=windows GOARCH=amd64)...'
    & (Join-Path $PSScriptRoot 'build.ps1') -Target windows
    if (-not (Test-Path $ExePath)) { throw "Build did not produce $ExePath" }
} elseif (-not (Test-Path $ExePath)) {
    throw "bin\fanzhesou.exe missing and -SkipBuild was set. Run scripts\build.ps1 first."
}

# ---------- 5. Start hidden + logs/PID ----------
Stop-StaleBackend
$listener = Get-NetTCPConnection -LocalPort $AppPort -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1
if ($listener) {
    throw "Port $AppPort is already in use by PID $($listener.OwningProcess). Stop it first (scripts\stop.ps1) or free the port."
}

New-Item -ItemType Directory -Force -Path $LogDir | Out-Null
$outLog = Join-Path $LogDir 'server.out.log'
$errLog = Join-Path $LogDir 'server.err.log'

# One durable app log per run: the server appends request/business lines here and
# this file is never truncated by a later restart. Out/err remain crash capture.
$runStamp = Get-Date -Format 'yyyyMMdd-HHmmss'
$runLog = Join-Path $LogDir ("fanzhesou-{0}.log" -f $runStamp)
Archive-ConsoleLog $outLog
Archive-ConsoleLog $errLog

$env:FZS_ROOT = $Root
$env:FZS_LOG_FILE = $runLog
# v0.5 trace artifacts: preserve an explicitly provided TRACE_LOG_DIR (QA/CI or a
# user shell), otherwise use this run's local logs\traces. TRACE_LOG_ENABLED is
# inherited untouched, so an explicit false still disables recording.
if ([string]::IsNullOrWhiteSpace($env:TRACE_LOG_DIR)) {
    $env:TRACE_LOG_DIR = Join-Path $LogDir 'traces'
}
New-Item -ItemType Directory -Force -Path $env:TRACE_LOG_DIR | Out-Null
Write-Step "Starting $ExePath (hidden)"
Write-Host "  App log:   $runLog"
Write-Host "  Trace dir: $env:TRACE_LOG_DIR"
$proc = Start-Process -FilePath $ExePath -WorkingDirectory $Root -WindowStyle Hidden `
    -RedirectStandardOutput $outLog -RedirectStandardError $errLog -PassThru
foreach ($pidFile in $PidFiles) { Set-Content -LiteralPath $pidFile -Value $proc.Id -Encoding ascii }
Write-Host "  PID: $($proc.Id)"

# ---------- 6. Wait health + print URLs ----------
Write-Step 'Waiting for /healthz ...'
$healthy = $false
for ($i = 0; $i -lt 75; $i++) {
    if ($proc.HasExited) { break }
    if (Test-Health) { $healthy = $true; break }
    Start-Sleep -Seconds 1
}

if (-not $healthy) {
    Write-Warning 'Backend did not become healthy.'
    if (Test-Path $errLog) { Get-Content -LiteralPath $errLog -Tail 25 | ForEach-Object { Write-Warning $_ } }
    if (-not $proc.HasExited) { Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue }
    foreach ($pidFile in $PidFiles) { Remove-Item -LiteralPath $pidFile -Force -ErrorAction SilentlyContinue }
    throw "Backend did not become healthy. See $errLog"
}

$h = Get-Health
Write-Host ''
Write-Host 'FanZheSou is ready.'
Write-Host "  App:    $BaseUrl/"
Write-Host "  Health: $BaseUrl/healthz"
Write-Host "  Quota:  $BaseUrl/api/v1/quota/me"
Write-Host "  Logs:   $runLog (app log, append mode)"
Write-Host "  Traces: $env:TRACE_LOG_DIR (latest_search/latest_clarify/latest_simulate.json)"
Write-Host "  Crash:  $outLog / $errLog"
Write-Host "  PID:    $($proc.Id)"
if ($h) { Write-Host ("  Mode:   storage={0} cache={1} engine={2} oauth_enabled={3}" -f $h.storage, $h.cache, $h.engine, $h.oauth_enabled) }
Write-Host 'Stop with: scripts\stop.ps1   (add -Containers to stop MySQL/Redis)'

if ($Open) { Start-Process $BaseUrl | Out-Null }

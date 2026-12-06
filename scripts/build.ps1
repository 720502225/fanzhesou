<#
.SYNOPSIS
  Build FanZheSou inside WSL: Windows exe (default) or Linux binary (cloud).

.DESCRIPTION
  PowerShell 5.1 compatible (UTF-8 with BOM).
  Uses the project root regardless of the current directory. Never prints .env values.
  The Windows exe is written to bin\fanzhesou.exe by default; -Target linux writes
  bin\fanzhesou-linux (the name the deployment guide expects).

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File scripts\build.ps1
  powershell -ExecutionPolicy Bypass -File scripts\build.ps1 -Target linux -Vet
#>
[CmdletBinding()]
param(
    [ValidateSet('windows', 'linux')]
    [string]$Target = 'windows',
    [string]$Output = '',
    [string]$Distro = 'Ubuntu',
    [switch]$Vet,
    [switch]$Quiet
)

# WSL may print a non-fatal localhost/NAT warning on stderr; keep it from aborting.
$ErrorActionPreference = 'Continue'
$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root

if (-not (Test-Path (Join-Path $Root '.env'))) {
    Write-Warning '.env is missing. Build can continue, but runtime config will use defaults/fallbacks.'
} else {
    Write-Host '[build] .env present (values are not read or printed by this script).'
}

# Windows path -> WSL path: D:\projects\fanzhesou => /mnt/d/projects/fanzhesou
if ($Root -notmatch '^[A-Za-z]:\\') {
    throw "Project root must be on a drive-letter path for WSL mapping, got: $Root"
}
$drive = $Root.Substring(0, 1).ToLowerInvariant()
$rest = $Root.Substring(2).Replace('\', '/')
$wslRoot = "/mnt/$drive$rest"

if (-not (Get-Command wsl.exe -ErrorAction SilentlyContinue)) {
    throw 'wsl.exe not found. Install WSL2 + Ubuntu (with Go 1.23+) first.'
}

# Resolve Go inside WSL; fall back to the known local install used on this host.
$goPath = (& wsl.exe -d $Distro bash -lc 'command -v go' 2>$null | Select-Object -First 1)
$goPath = ([string]$goPath).Trim()
if (-not $goPath -or $LASTEXITCODE -ne 0) {
    $fallback = '/home/chihaya/.local/go/bin/go'
    $exists = (& wsl.exe -d $Distro bash -lc "test -x '$fallback' && echo yes" 2>$null | Select-Object -First 1)
    if (([string]$exists).Trim() -eq 'yes') {
        $goPath = $fallback
    } else {
        throw "Go not found in WSL distro '$Distro'. Install Go 1.23+ or add it to PATH."
    }
}

if ($Output -eq '') {
    if ($Target -eq 'windows') { $Output = 'bin/fanzhesou.exe' } else { $Output = 'bin/fanzhesou-linux' }
}
$Output = $Output.Replace('\', '/')

$goos = if ($Target -eq 'windows') { 'windows' } else { 'linux' }
$goarch = 'amd64'
$ldflags = "-s -w"

if ($Vet) {
    Write-Host '[build] go vet ./...'
    & wsl.exe -d $Distro bash -lc "cd '$wslRoot' && '$goPath' vet ./..."
    if ($LASTEXITCODE -ne 0) { throw 'go vet failed.' }
}

$cmd = "cd '$wslRoot' && mkdir -p bin && GOOS=$goos GOARCH=$goarch CGO_ENABLED=0 '$goPath' build -trimpath -ldflags '$ldflags' -o '$Output' ./cmd/server"
if (-not $Quiet) { Write-Host "[build] target=$Target output=$Output" }
& wsl.exe -d $Distro bash -lc $cmd
if ($LASTEXITCODE -ne 0) {
    throw "Go build failed. If bin\fanzhesou.exe is locked, run scripts\stop.ps1 and retry."
}

$full = Join-Path $Root ($Output.Replace('/', '\'))
if (-not (Test-Path $full)) { throw "Build reported success but output not found: $full" }
$item = Get-Item $full
$hash = (Get-FileHash -Algorithm SHA256 -Path $full).Hash
Write-Host ("[build] built {0} ({1:N1} MB)" -f $full, ($item.Length / 1MB))
Write-Host "[build] sha256 $hash"
Write-Host '[build] no secrets are embedded by this build step; runtime .env is loaded by the server.'

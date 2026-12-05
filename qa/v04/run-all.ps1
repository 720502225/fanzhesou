# FanZheSou v0.4 zero-billable QA runner.
#
# Runs no real Zhihu/DeepSeek call. The authorized real harness
# (tests/final-real-v04.mjs) is deliberately NOT invoked here.
#
# Usage: powershell -ExecutionPolicy Bypass -File qa\v04\run-all.ps1
$ErrorActionPreference = 'Continue'
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
if (-not (Test-Path (Join-Path $root 'go.mod'))) { $root = 'D:\projects\fanzhesou' }
Push-Location $root
$env:QA_ZERO_BILLABLE = '1'
$logDir = Join-Path $root 'qa\v04\evidence'
New-Item -ItemType Directory -Force -Path $logDir | Out-Null
$log = Join-Path $logDir 'run-all-v04.log'
$steps = @(
  @{ name = 'static + evidence contract'; script = 'qa\v04\tests\static-contract.mjs' },
  @{ name = 'Go unit + v0.4 overlay';      script = 'qa\v04\tests\go-overlay.mjs' },
  @{ name = 'browser compare + buy (mock)'; script = 'qa\v04\tests\browser-v04-mock.mjs' },
  @{ name = 'metrics dry-run';             script = 'qa\v04\tests\metrics-dryrun.mjs' }
)
$failed = @()
"FanZheSou v0.4 zero-billable QA — $(Get-Date -Format o)" | Out-File -FilePath $log -Encoding utf8
try {
  $health = $null
  try { $health = Invoke-RestMethod -Uri 'http://127.0.0.1:8080/healthz' -TimeoutSec 2 } catch {}
  if ($health) {
    "backend detected: version=$($health.version) storage=$($health.storage) cache=$($health.cache) (not called by this suite)" |
      Out-File -FilePath $log -Append -Encoding utf8
  }
  foreach ($step in $steps) {
    Write-Host "== $($step.name) ==" -ForegroundColor Cyan
    "`n== $($step.name) ==" | Out-File -FilePath $log -Append -Encoding utf8
    node $step.script *>&1 | Tee-Object -FilePath $log -Append
    if ($LASTEXITCODE -ne 0) { $failed += $step.name }
  }
} finally {
  Pop-Location
}
if ($failed.Count -gt 0) {
  Write-Host "ZERO-BILLABLE QA: FAIL ($($failed -join ', '))" -ForegroundColor Red
  exit 1
}
Write-Host 'ZERO-BILLABLE QA: PASS' -ForegroundColor Green

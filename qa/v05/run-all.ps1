# FanZheSou v0.5 zero-billable QA runner.
#
# Runs no real Zhihu/DeepSeek call and needs no running backend. The authorized
# real harness (tests/final-real-v05.mjs) is deliberately NOT invoked here.
#
# Usage:
#   powershell -ExecutionPolicy Bypass -File qa\v05\run-all.ps1
#   powershell -ExecutionPolicy Bypass -File qa\v05\run-all.ps1 -SelfTest
#
# -SelfTest only validates the harness itself (contract fixtures, DOM/chat
# checks, persistence). It writes no acceptance result file.
param(
  [switch]$SelfTest
)
$ErrorActionPreference = 'Continue'
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
if (-not (Test-Path (Join-Path $root 'go.mod'))) { $root = 'D:\projects\fanzhesou' }
Push-Location $root
$env:QA_ZERO_BILLABLE = '1'
$logDir = Join-Path $root 'qa\v05\evidence'
New-Item -ItemType Directory -Force -Path $logDir | Out-Null
$log = Join-Path $logDir 'run-all-v05.log'
$selfTestStep = @(
  @{ name = 'harness self-test (fixtures + persistence)'; script = 'qa\v05\tests\static-contract.mjs'; args = @('--self-test') },
  @{ name = 'DOM + chat contract self-test';              script = 'qa\v05\tests\selftest-dom.mjs'; args = @() }
)
if ($SelfTest) {
  $steps = $selfTestStep
} else {
  $steps = @(
    @{ name = 'static + saved-evidence contract'; script = 'qa\v05\tests\static-contract.mjs'; args = @() },
    @{ name = 'DOM + chat contract self-test';     script = 'qa\v05\tests\selftest-dom.mjs'; args = @() },
    @{ name = 'browser compare + buy (mock)';      script = 'qa\v05\tests\browser-v05-mock.mjs'; args = @() }
  )
}
$failed = @()
"FanZheSou v0.5 zero-billable QA — $(Get-Date -Format o)" | Out-File -FilePath $log -Encoding utf8
try {
  $health = $null
  try { $health = Invoke-RestMethod -Uri 'http://127.0.0.1:8080/healthz' -TimeoutSec 2 } catch {}
  if ($health) {
    "backend detected: version=$($health.version) storage=$($health.storage) cache=$($health.cache) (not called by this suite)" |
      Out-File -FilePath $log -Append -Encoding utf8
  } else {
    'backend not running: this suite does not need it' | Out-File -FilePath $log -Append -Encoding utf8
  }
  foreach ($step in $steps) {
    Write-Host "== $($step.name) ==" -ForegroundColor Cyan
    "`n== $($step.name) ==" | Out-File -FilePath $log -Append -Encoding utf8
    if ($step.args.Count -gt 0) {
      node $step.script @($step.args) *>&1 | Tee-Object -FilePath $log -Append
    } else {
      node $step.script *>&1 | Tee-Object -FilePath $log -Append
    }
    if ($LASTEXITCODE -ne 0) { $failed += $step.name }
  }
} finally {
  Pop-Location
}
if ($failed.Count -gt 0) {
  Write-Host "ZERO-BILLABLE QA: FAIL ($($failed -join ', '))" -ForegroundColor Red
  exit 1
}
if ($SelfTest) {
  Write-Host 'HARNESS SELF-TEST: PASS (no acceptance evidence produced)' -ForegroundColor Green
} else {
  Write-Host 'ZERO-BILLABLE QA: PASS' -ForegroundColor Green
}

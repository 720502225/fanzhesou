# FanZheSou v0.3 zero-billable QA runner (H4).
# Runs no real Zhihu/DeepSeek call. Real runs require explicit FREEZE approval
# and are invoked separately (see README.md).
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
if (-not (Test-Path (Join-Path $root 'go.mod'))) { $root = 'D:\projects\fanzhesou' }
Push-Location $root
try {
  Write-Host '== static + Go unit + engine overlay ==' -ForegroundColor Cyan
  node qa\v03\tests\static-unit.mjs
  if ($LASTEXITCODE -ne 0) { throw "static-unit failed ($LASTEXITCODE)" }

  Write-Host '== mock API: both acceptance cases ==' -ForegroundColor Cyan
  node qa\v03\tests\mock-api-v03.mjs
  if ($LASTEXITCODE -ne 0) { throw "mock-api failed ($LASTEXITCODE)" }

  Write-Host '== Chrome for Testing 159 browser flow ==' -ForegroundColor Cyan
  node qa\v03\tests\browser-v03.mjs
  if ($LASTEXITCODE -ne 0) { throw "browser failed ($LASTEXITCODE)" }

  Write-Host '== synthetic late-quote UI fallback/inline ==' -ForegroundColor Cyan
  node qa\v03\tests\late-quote-ui.mjs
  if ($LASTEXITCODE -ne 0) { throw "late-quote-ui failed ($LASTEXITCODE)" }

  Write-Host '== metrics dry-run ==' -ForegroundColor Cyan
  node qa\v03\tests\metrics.mjs
  if ($LASTEXITCODE -ne 0) { throw "metrics dry-run failed ($LASTEXITCODE)" }

  Write-Host '== Redis ledger snapshot (read-only) ==' -ForegroundColor Cyan
  node qa\v03\tests\ledger.mjs
  if ($LASTEXITCODE -ne 0) { throw "ledger read failed ($LASTEXITCODE)" }

  Write-Host 'ZERO-BILLABLE QA: PASS' -ForegroundColor Green
} finally {
  Pop-Location
}

# FanZheSou v0.6.0 QA runner (PowerShell 5.1).
#
# Four steps:
#   1) Go static + race via WSL:  go vet ./...  &&  go test -race ./...
#   2) node --check on the v0.6 acceptance harness
#   3) the three REAL cases (billable: real Zhihu + DeepSeek calls, <= 16 data calls)
#   4) a summary table read back from the results JSON
#
# The billable step only runs when -Billable is passed. Without it this script is
# a zero-cost gate (Go tests + syntax check). Every step is also reachable
# individually; see qa/v06/README.md.
#
# -DryRun prints the exact commands it would run and executes NOTHING billable:
# it only runs `node --check` and the harness `--dry-run` (0 HTTP calls).
#
# Secrets: this script never reads or prints .env. The harness talks to the
# already-running backend, which owns the credentials. Nothing here writes them.
#
# Usage:
#   powershell -ExecutionPolicy Bypass -File qa\v06\run-all.ps1 -DryRun
#   powershell -ExecutionPolicy Bypass -File qa\v06\run-all.ps1
#   powershell -ExecutionPolicy Bypass -File qa\v06\run-all.ps1 -Billable
#   powershell -ExecutionPolicy Bypass -File qa\v06\run-all.ps1 -Billable -SkipGo
param(
  [switch]$DryRun,
  [switch]$Billable,
  [switch]$SkipGo,
  [switch]$SkipBrowser,
  [string]$BaseUrl = 'http://127.0.0.1:8080',
  [string]$Only = ''
)

$ErrorActionPreference = 'Continue'
try { [Console]::OutputEncoding = [System.Text.Encoding]::UTF8 } catch {}

# ---- locate the repository root (works from any cwd) ------------------------
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
if (-not (Test-Path (Join-Path $root 'go.mod'))) { $root = 'D:\projects\fanzhesou' }
if (-not (Test-Path (Join-Path $root 'go.mod'))) {
  Write-Host "FATAL: cannot find go.mod (looked at $root)" -ForegroundColor Red
  exit 2
}
Push-Location $root

$evidenceDir = Join-Path $root 'qa\v06\evidence'
New-Item -ItemType Directory -Force -Path $evidenceDir | Out-Null
$log = Join-Path $evidenceDir 'run-all-v06.log'
$harness = 'qa\v06\tests\three-cases.mjs'
$results = Join-Path $evidenceDir 'results-v06.json'
$wslRepo = '/mnt/d/projects/fanzhesou'
$wslGo = '/home/chihaya/.local/go/bin/go'
$goCmd = "cd $wslRepo && $wslGo vet ./... && $wslGo test -race ./..."
$harnessArgs = @()
if ($BaseUrl) { $harnessArgs += "--base-url=$BaseUrl" }
if ($Only) { $harnessArgs += "--only=$Only" }

$steps = New-Object System.Collections.ArrayList
$failed = New-Object System.Collections.ArrayList

function Write-Step([string]$name) {
  Write-Host ''
  Write-Host "== $name ==" -ForegroundColor Cyan
  "`n== $name ==" | Out-File -FilePath $log -Append -Encoding utf8
}

function Write-Log([string]$text) {
  Write-Host $text
  $text | Out-File -FilePath $log -Append -Encoding utf8
}

function Add-StepResult([string]$name, [string]$status, [string]$detail) {
  [void]$steps.Add([pscustomobject]@{ Step = $name; Status = $status; Detail = $detail })
  if ($status -eq 'FAIL') { [void]$failed.Add($name) }
  Write-Log ("  => {0}: {1} {2}" -f $name, $status, $detail)
}

"FanZheSou v0.6.0 QA runner - $(Get-Date -Format o)" | Out-File -FilePath $log -Encoding utf8
Write-Log "repo root : $root"
Write-Log "base url  : $BaseUrl"
Write-Log "dry run   : $($DryRun.IsPresent)  billable: $($Billable.IsPresent)  skip go: $($SkipGo.IsPresent)"
if ($DryRun) {
  Write-Log 'DRY-RUN: Go tests and the three real cases are NOT executed; no billable call is made.'
} elseif (-not $Billable) {
  Write-Log 'BILLABLE STEP SKIPPED: pass -Billable to run the three real cases (real Zhihu/DeepSeek calls).'
}

if ($DryRun) {
  Write-Step 'planned commands'
  Write-Log '  1) step go (skipped in -DryRun):'
  Write-Log "       wsl -e bash -lc `"$goCmd`""
  Write-Log '  2) step syntax:'
  Write-Log "       node --check $harness"
  Write-Log "       node $harness --dry-run"
  if ($SkipBrowser) { Write-Log '  2b) browser step skipped by -SkipBrowser' }
  elseif (Test-Path (Join-Path $root 'qa\v06\browser\browser-v06.mjs')) { Write-Log '  2b) node qa\v06\browser\browser-v06.mjs   (zero-cost UI run, owned by the browser agent)' }
  else { Write-Log '  2b) qa\v06\browser\browser-v06.mjs not present yet - browser step would be skipped' }
  Write-Log '  3) step real three cases (needs -Billable, BILLABLE):'
  Write-Log ("       node {0} {1}" -f $harness, ($harnessArgs -join ' '))
  Write-Log '  4) step summary: reads qa\v06\evidence\results-v06.json'
}

# ---- step 1: Go static + race via WSL --------------------------------------
if ($DryRun -or $SkipGo) {
  Add-StepResult 'go vet + go test -race' 'SKIP' $(if ($DryRun) { '-DryRun' } else { '-SkipGo' })
} else {
  Write-Step 'go vet ./... && go test -race ./... (WSL)'
  $goOutput = & wsl -e bash -lc $goCmd 2>&1
  $goExit = $LASTEXITCODE
  $goOutput | ForEach-Object { Write-Log ([string]$_) }
  if ($goExit -eq 0) {
    $okCount = ($goOutput | Select-String -Pattern '^ok\s+' -SimpleMatch:$false).Count
    Add-StepResult 'go vet + go test -race' 'PASS' "exit=0 ok-packages=$okCount"
  } else {
    Add-StepResult 'go vet + go test -race' 'FAIL' "exit=$goExit (see $log)"
  }
}

# ---- step 2: node --check on the harness -----------------------------------
Write-Step 'node --check (harness syntax)'
$checkOutput = & node --check $harness 2>&1
$checkExit = $LASTEXITCODE
$checkOutput | ForEach-Object { Write-Log ([string]$_) }
if ($checkExit -eq 0) {
  Add-StepResult 'node --check' 'PASS' $harness
} else {
  Add-StepResult 'node --check' 'FAIL' "exit=$checkExit"
}

# ---- step 2b: optional zero-cost browser suite (owned by the browser agent) --
$browserScript = Join-Path $root 'qa\v06\browser\browser-v06.mjs'
$browserPresent = (Test-Path $browserScript) -and ((Get-Item $browserScript).Length -gt 0)
if ($DryRun) {
  Add-StepResult 'browser v0.6 (mock, zero-cost)' 'SKIP' '-DryRun'
} elseif ($SkipBrowser) {
  Add-StepResult 'browser v0.6 (mock, zero-cost)' 'SKIP' '-SkipBrowser'
} elseif (-not $browserPresent) {
  Add-StepResult 'browser v0.6 (mock, zero-cost)' 'SKIP' 'qa\v06\browser\browser-v06.mjs missing or empty'
} else {
  Write-Step 'browser v0.6 (mock, zero-cost)'
  & node 'qa\v06\browser\browser-v06.mjs' 2>&1 | ForEach-Object { Write-Log ([string]$_) }
  if ($LASTEXITCODE -eq 0) {
    Add-StepResult 'browser v0.6 (mock, zero-cost)' 'PASS' 'qa\v06\browser\browser-v06.mjs'
  } else {
    Add-StepResult 'browser v0.6 (mock, zero-cost)' 'FAIL' "exit=$LASTEXITCODE"
  }
}

# ---- step 3: the three real cases -----------------------------------------
if ($DryRun) {
  Write-Step 'three real cases (planned only)'
  $dryOutput = & node $harness --dry-run 2>&1
  $dryOutput | ForEach-Object { Write-Log ([string]$_) }
  Add-StepResult 'three real cases' 'SKIP' '-DryRun (zero-cost; real run needs -Billable)'
} elseif (-not $Billable) {
  Add-StepResult 'three real cases' 'SKIP' '-Billable not passed (real Zhihu/DeepSeek calls)'
} else {
  Write-Step 'three real cases (BILLABLE)'
  & node $harness @harnessArgs 2>&1 | ForEach-Object { Write-Log ([string]$_) }
  if ($LASTEXITCODE -eq 0) {
    Add-StepResult 'three real cases' 'PASS' ($harnessArgs -join ' ')
  } else {
    Add-StepResult 'three real cases' 'FAIL' "exit=$LASTEXITCODE"
  }
}

# ---- step 4: summary table -------------------------------------------------
Write-Step 'summary'
if (Test-Path $results) {
  try {
    # PowerShell 5.1 reads UTF-8 only when told to; without -Encoding the CJK
    # fields would be mojibake and ConvertFrom-Json could fail.
    $doc = Get-Content -Raw -Encoding UTF8 -LiteralPath $results | ConvertFrom-Json
    Write-Log ("suite   : {0} {1}" -f $doc.suite, $doc.version)
    Write-Log ("run_id  : {0}" -f $doc.run_id)
    Write-Log ("status  : {0}  ({1} PASS / {2} FAIL / {3} PENDING)" -f $doc.status, $doc.counts.pass, $doc.counts.fail, $doc.counts.pending)
    Write-Log ("budget  : {0}/{1} data API calls (zhihu={2} global={3})" -f $doc.budget.data_api_calls, $doc.budget.zhihu_calls_max, $doc.budget.zhihu_calls, $doc.budget.global_calls)
    Write-Log ("health  : version={0} storage={1} cache={2}" -f $doc.health.version, $doc.health.storage, $doc.health.cache)
    Write-Log ''
    $rows = @()
    foreach ($case in $doc.cases) {
      $caseAsserts = @($doc.asserts | Where-Object { $_.case -eq $case.case })
      $pass = @($caseAsserts | Where-Object { $_.status -eq 'PASS' }).Count
      $fail = @($caseAsserts | Where-Object { $_.status -eq 'FAIL' }).Count
      $sha = if ($case.trace_sha256) { $case.trace_sha256.Substring(0, 12) } else { 'MISSING' }
      $rows += [pscustomobject]@{
        Case    = $case.case
        Status  = $case.status
        Asserts = "$pass/$($pass + $fail)"
        Cards   = $case.cards
        Points  = $case.points
        Zhihu   = $case.zhihu_calls
        LLM     = $case.llm_calls
        Elapsed = $case.elapsed_ms
        Trace   = $sha
      }
    }
    $rows | Format-Table -AutoSize | Out-String -Width 200 | ForEach-Object { Write-Log $_ }
    $budgetRow = @($doc.asserts | Where-Object { $_.id -eq 'zhihu_budget' })
    if ($budgetRow.Count -gt 0) { Write-Log ("budget assertion: {0}  [{1}]" -f $budgetRow[0].status, $budgetRow[0].evidence) }
    $logPath = [System.IO.Path]::ChangeExtension($results, '.log')
    if (Test-Path $logPath) { Write-Log ("harness log   : {0}" -f $logPath) }
    if ($doc.counts.fail -gt 0 -or $doc.status -eq 'FAIL') {
      Add-StepResult 'summary' 'FAIL' "results JSON has $($doc.counts.fail) failed assertion(s)"
    } else {
      Add-StepResult 'summary' 'PASS' "$results"
    }
  } catch {
    Add-StepResult 'summary' 'FAIL' "cannot parse results JSON: $($_.Exception.Message)"
  }
} else {
  if ($DryRun -or -not $Billable) {
    Add-StepResult 'summary' 'SKIP' 'no results JSON (billable run not executed)'
  } else {
    Add-StepResult 'summary' 'FAIL' "missing $results"
  }
}

# ---- final report ----------------------------------------------------------
Write-Host ''
Write-Host '================ v0.6.0 QA summary ================' -ForegroundColor Cyan
$steps | Format-Table -AutoSize | Out-String -Width 200 | ForEach-Object { Write-Host $_ }
if ($failed.Count -gt 0) {
  Write-Host ("V0.6 QA: FAIL ({0})" -f ($failed -join ', ')) -ForegroundColor Red
  Pop-Location
  exit 1
}
if ($DryRun) {
  Write-Host 'V0.6 QA: DRY-RUN OK (0 billable calls; use -Billable for the real three cases)' -ForegroundColor Green
} elseif (-not $Billable) {
  Write-Host 'V0.6 QA: ZERO-COST STEPS PASS (billable three cases not run; add -Billable)' -ForegroundColor Yellow
} else {
  Write-Host 'V0.6 QA: PASS' -ForegroundColor Green
}
Pop-Location
exit 0

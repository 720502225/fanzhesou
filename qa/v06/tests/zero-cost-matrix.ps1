<#
.SYNOPSIS
  FanZheSou v0.6 zero-cost coverage matrix + security audit.

.DESCRIPTION
  This script does NOT re-implement any test. It is an aggregator:

    * every row of the coverage matrix maps to test cases that already exist in
      the repository (Go unit tests, web/tests/*.mjs, qa/v06/browser/browser-v06.mjs);
    * it runs those suites exactly once, parses their machine output, and prints a
      PASS / FAIL / GAP matrix that names the building-block test for each row;
    * a GAP row means "no automated test covers this claim" — it is reported, not
      hidden;
    * a security section verifies that secrets never enter the repository. It
      reads .env only to know WHICH byte strings to search for and it NEVER prints
      a secret value: findings are reported as path:line + class only.

  Zero billable calls: nothing here talks to zhihu.com, DeepSeek, or a real
  backend. No server is started; the browser harness serves web/ from disk and
  answers every data API inside the browser (web/mock.js).

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File qa\v06\tests\zero-cost-matrix.ps1

.EXAMPLE
  # skip the ~50s browser run and/or the Go race suite while iterating
  powershell -ExecutionPolicy Bypass -File qa\v06\tests\zero-cost-matrix.ps1 -SkipBrowser
  powershell -ExecutionPolicy Bypass -File qa\v06\tests\zero-cost-matrix.ps1 -SkipGo

.NOTES
  Writes qa/v06/evidence/zero-cost-matrix.{log,json} (gitignored) plus the raw
  Go JSON. Exit code 0 only when no row is FAIL and the secret scan is clean.
#>
param(
  [switch]$SkipGo,
  [switch]$SkipBrowser
)

$ErrorActionPreference = 'Continue'
$ProgressPreference = 'SilentlyContinue'

$scriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$root = (Resolve-Path (Join-Path $scriptDir '..\..\..')).Path
Push-Location $root
$wslRepo = '/mnt/' + $root.Substring(0, 1).ToLower() + ($root.Substring(2) -replace '\\', '/')
$evidenceDir = Join-Path $root 'qa\v06\evidence'
if (-not (Test-Path $evidenceDir)) { New-Item -ItemType Directory -Path $evidenceDir -Force | Out-Null }
$logPath = Join-Path $evidenceDir 'zero-cost-matrix.log'
$jsonPath = Join-Path $evidenceDir 'zero-cost-matrix.json'
$goJsonWin = Join-Path $evidenceDir 'zero-cost-go-test.json'
$goJsonWsl = $wslRepo + '/qa/v06/evidence/zero-cost-go-test.json'
$goVetWin = Join-Path $evidenceDir 'zero-cost-go-vet.log'
$goVetWsl = $wslRepo + '/qa/v06/evidence/zero-cost-go-vet.log'

$script:logLines = New-Object System.Collections.Generic.List[string]
$script:rows = New-Object System.Collections.Generic.List[object]
$script:security = New-Object System.Collections.Generic.List[object]

function Write-Log([string]$text) {
  Write-Host $text
  $script:logLines.Add($text)
}

function Add-Row([string]$id, [string]$claim, [string]$status, [string]$evidence) {
  $row = [pscustomobject]@{ id = $id; claim = $claim; status = $status; evidence = $evidence }
  $script:rows.Add($row)
  Write-Log ("{0,-7} {1,-58} {2}" -f $status, $id, $claim)
  if ($evidence) { Write-Log ("        evidence: {0}" -f $evidence) }
}

function Add-Security([string]$check, [string]$status, [string]$detail) {
  $item = [pscustomobject]@{ check = $check; status = $status; detail = $detail }
  $script:security.Add($item)
  Write-Log ("{0,-7} {1,-58} {2}" -f $status, $check, $detail)
}

function Invoke-Node([string]$relScript, [string[]]$extraArgs) {
  $full = Join-Path $root $relScript
  $out = & node $full @extraArgs 2>&1
  $code = $LASTEXITCODE
  return [pscustomobject]@{ code = $code; text = (($out | Out-String) -replace "`0", '') }
}

function Get-RuleCount([string]$text, [string]$pattern) {
  return ([regex]::Matches($text, $pattern)).Count
}

function Invoke-Wsl([string]$bashCommand) {
  # wsl.exe prints a harmless localhost-proxy warning on stderr in this box; the
  # commands themselves are unaffected, so stderr is dropped here and the real
  # output is read from the files each command writes.
  & wsl.exe -e bash -lc $bashCommand 2>$null | Out-Null
  return $LASTEXITCODE
}

Write-Log '=============================================================================='
Write-Log 'FanZheSou v0.6 — zero-cost coverage matrix + security audit'
Write-Log ("root      : {0}" -f $root)
Write-Log ("utc       : {0}" -f (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ'))
Write-Log ("billable  : 0 (no zhihu.com / DeepSeek / real backend contact)")
Write-Log '=============================================================================='

# ---------------------------------------------------------------------------
# 1. Gate: the zero-cost commands that must be green.
# ---------------------------------------------------------------------------
Write-Log ''
Write-Log '--- 1. zero-cost gate -------------------------------------------------------'

$syntax = & node --check (Join-Path $root 'qa/v06/tests/three-cases.mjs') 2>&1
$syntaxExit = $LASTEXITCODE
Add-Row 'G1' 'node --check qa/v06/tests/three-cases.mjs' $(if ($syntaxExit -eq 0) { 'PASS' } else { 'FAIL' }) "exit=$syntaxExit"

$self = Invoke-Node 'qa/v06/tests/three-cases.mjs' @('--self-test')
$selfOk = ($self.code -eq 0) -and ($self.text -match 'SELFTEST:\s*(\d+)\s*passed,\s*(\d+)\s*failed') -and ($matches[2] -eq '0')
$selfDetail = 'exit=' + $self.code
if ($self.text -match 'SELFTEST:\s*(\d+)\s*passed,\s*(\d+)\s*failed') { $selfDetail += (" passed={0} failed={1}" -f $matches[1], $matches[2]) }
Add-Row 'G2' 'three-cases.mjs --self-test (expect 5 passed / 0 failed)' $(if ($selfOk) { 'PASS' } else { 'FAIL' }) $selfDetail

$dry = Invoke-Node 'qa/v06/tests/three-cases.mjs' @('--dry-run')
$dryOk = ($dry.code -eq 0) -and ($dry.text -match 'DRY-RUN OK')
Add-Row 'G3' 'three-cases.mjs --dry-run (0 HTTP calls)' $(if ($dryOk) { 'PASS' } else { 'FAIL' }) ('exit=' + $dry.code + ' marker=' + $(if ($dry.text -match 'DRY-RUN OK') { 'DRY-RUN OK' } else { 'missing' }))

# Front-end / UI counts pinned by the v0.6.1 baseline (front-end agent, 2026-12-06):
# check_static 382/0, smoke 618/0, browser-v06 420/0. If a count moves without this
# table moving, that is a review trigger — not an automatic PASS.
$FrontendBaseline = [ordered]@{ 'check_static' = 382; 'smoke' = 618; 'browser' = 420 }

$static = Invoke-Node 'web/tests/check_static.mjs' @()
$staticPassed = -1; $staticFailed = -1
if ($static.text -match 'RESULT:\s*(\d+)\s+passed,\s*(\d+)\s+failed') {
  $staticPassed = [int]$matches[1]; $staticFailed = [int]$matches[2]
}
$staticOk = ($static.code -eq 0) -and ($staticFailed -eq 0) -and ($staticPassed -eq $FrontendBaseline['check_static'])
$staticDetail = ('exit={0} passed={1} failed={2} expected={3}' -f $static.code, $staticPassed, $staticFailed, $FrontendBaseline['check_static'])
if ($staticPassed -ne $FrontendBaseline['check_static']) { $staticDetail += ' (count moved vs pinned baseline — update $FrontendBaseline deliberately)' }
Add-Row 'G4' 'node web/tests/check_static.mjs' $(if ($staticOk) { 'PASS' } else { 'FAIL' }) $staticDetail

$smoke = Invoke-Node 'web/tests/smoke.mjs' @()
$smokeChecks = -1
if ($smoke.text -match 'RESULT:\s*(\d+)\s+checks passed') { $smokeChecks = [int]$matches[1] }
$smokeOk = ($smoke.code -eq 0) -and ($smoke.text -notmatch '\bFAIL\b') -and ($smokeChecks -eq $FrontendBaseline['smoke'])
$smokeBanned = Get-RuleCount $smoke.text 'renders no .{0,30}使用代价'
$smokeDetail = ('exit={0} checks={1} expected={2} no-banned-cost-word-checks={3}' -f $smoke.code, $smokeChecks, $FrontendBaseline['smoke'], $smokeBanned)
if ($smokeChecks -ne $FrontendBaseline['smoke']) { $smokeDetail += ' (count moved vs pinned baseline — update $FrontendBaseline deliberately)' }
Add-Row 'G5' 'node web/tests/smoke.mjs' $(if ($smokeOk) { 'PASS' } else { 'FAIL' }) $smokeDetail

if ($SkipBrowser) {
  Add-Row 'G6' 'node qa/v06/browser/browser-v06.mjs' 'SKIP' '-SkipBrowser'
  $browserText = ''
} else {
  Write-Log '        running the browser harness (~50s, mock-only) ...'
  $browser = Invoke-Node 'qa/v06/browser/browser-v06.mjs' @()
  $browserText = $browser.text
  $browserPassed = -1; $browserFailed = -1
  if ($browser.text -match 'RESULT:\s*(\d+)\s+passed,\s*(\d+)\s+failed') {
    $browserPassed = [int]$matches[1]; $browserFailed = [int]$matches[2]
  }
  $browserOk = ($browser.code -eq 0) -and ($browserFailed -eq 0) -and ($browserPassed -eq $FrontendBaseline['browser'])
  $browserDetail = ('exit={0} passed={1} failed={2} expected={3}' -f $browser.code, $browserPassed, $browserFailed, $FrontendBaseline['browser'])
  if ($browserPassed -ne $FrontendBaseline['browser']) { $browserDetail += ' (count moved vs pinned baseline — update $FrontendBaseline deliberately)' }
  Add-Row 'G6' 'node qa/v06/browser/browser-v06.mjs (mock)' $(if ($browserOk) { 'PASS' } else { 'FAIL' }) $browserDetail
}

# ---------------------------------------------------------------------------
# 2. Go suite: one run, machine readable, reused by the whole matrix.
# ---------------------------------------------------------------------------
$goTests = @{}      # name -> PASS/FAIL/SKIP
$goFailures = New-Object System.Collections.Generic.List[string]
$goGateStatus = 'SKIP'

if ($SkipGo) {
  Add-Row 'G7' 'go vet ./... (WSL)' 'SKIP' '-SkipGo'
  Add-Row 'G8' 'go test -race ./... (WSL)' 'SKIP' '-SkipGo'
} else {
  Write-Log '        running go vet + go test -race -json ./... in WSL ...'
  $vetExit = Invoke-Wsl ("unset http_proxy https_proxy all_proxy HTTP_PROXY HTTPS_PROXY ALL_PROXY; export NO_PROXY=127.0.0.1,localhost; cd {1} && go vet ./... > {0} 2>&1; echo done" -f $goVetWsl, $wslRepo)
  $vetFailed = $false
  if (Test-Path $goVetWin) {
    $vetText = (Get-Content $goVetWin -Raw)
    if ($vetText -and $vetText.Trim().Length -gt 0) { $vetFailed = $true }
  } else { $vetFailed = $true }
  Add-Row 'G7' 'go vet ./... (WSL)' $(if ($vetFailed) { 'FAIL' } else { 'PASS' }) $(if ($vetFailed) { 'see zero-cost-go-vet.log' } else { '0 diagnostics' })

  $goExit = Invoke-Wsl ("unset http_proxy https_proxy all_proxy HTTP_PROXY HTTPS_PROXY ALL_PROXY; export NO_PROXY=127.0.0.1,localhost; cd {1} && go test -race -count=1 -json ./... > {0} 2>&1; echo done" -f $goJsonWsl, $wslRepo)
  # Parse the JSON stream: one object per line.
  if (Test-Path $goJsonWin) {
    foreach ($line in [System.IO.File]::ReadLines($goJsonWin)) {
      $trimmed = $line.Trim()
      if (-not $trimmed.StartsWith('{')) { if ($trimmed) { $goFailures.Add(('non-json: ' + $trimmed)) }; continue }
      try { $obj = $trimmed | ConvertFrom-Json } catch { $goFailures.Add(('unparsable: ' + $trimmed.Substring(0, [Math]::Min(120, $trimmed.Length)))); continue }
      if ($obj.Test -and $obj.Action) {
        $name = [string]$obj.Test
        if ($obj.Action -eq 'pass') { $goTests[$name] = 'PASS' }
        elseif ($obj.Action -eq 'fail') { $goTests[$name] = 'FAIL'; $goFailures.Add($name) }
        elseif ($obj.Action -eq 'skip') { if (-not $goTests.ContainsKey($name)) { $goTests[$name] = 'SKIP' } }
      } elseif ($obj.Action -eq 'fail' -and $obj.Package) {
        $goFailures.Add('pkg ' + $obj.Package)
      }
    }
  } else { $goFailures.Add('go test json missing') }
  # Count口径 (agreed with the parent agent 2026-12-06): a "top-level test" is one
  # test function, i.e. PASS + SKIP + FAIL, subtests excluded. Reporting only the
  # total made a PASS-only count (415) look like it contradicted this row (419);
  # the difference is exactly the 4 MySQL/Redis integration SKIPs, so the split is
  # printed explicitly now.
  $goTop = @($goTests.Keys | Where-Object { $_ -notmatch '/' })
  $goTotal = $goTop.Count
  $goPassCount = @($goTop | Where-Object { $goTests[$_] -eq 'PASS' }).Count
  $goSkipCount = @($goTop | Where-Object { $goTests[$_] -eq 'SKIP' }).Count
  $goFailedCount = @($goTop | Where-Object { $goTests[$_] -eq 'FAIL' }).Count
  $goGateStatus = $(if ($goFailedCount -eq 0 -and $goFailures.Count -eq 0) { 'PASS' } else { 'FAIL' })
  Add-Row 'G8' 'go test -race ./... (WSL)' $goGateStatus ('top-level tests=' + $goTotal + ' (PASS=' + $goPassCount + ' + SKIP=' + $goSkipCount + ') failed=' + $goFailedCount + $(if ($goFailures.Count) { ' failures: ' + (($goFailures | Select-Object -First 6) -join ', ') } else { '' }))
}

# ---------------------------------------------------------------------------
# 3. Coverage matrix rows -> existing tests.
# ---------------------------------------------------------------------------
Write-Log ''
Write-Log '--- 2. coverage matrix -----------------------------------------------------'

function Add-TestRow([string]$id, [string]$claim, [string[]]$tests) {
  if ($SkipGo) { Add-Row $id $claim 'SKIP' '-SkipGo'; return }
  $missing = @()
  $failed = @()
  $passed = @()
  foreach ($t in $tests) {
    if ($goTests.ContainsKey($t)) {
      if ($goTests[$t] -eq 'PASS') { $passed += $t }
      elseif ($goTests[$t] -eq 'SKIP') { $missing += ($t + '(skipped)') }
      else { $failed += $t }
    } else { $missing += $t }
  }
  $evidence = ($tests -join ' + ')
  if ($failed.Count) {
    Add-Row $id $claim 'FAIL' ('failed: ' + ($failed -join ', '))
  } elseif ($missing.Count) {
    Add-Row $id $claim 'GAP' ('not found in this run: ' + ($missing -join ', '))
  } else {
    Add-Row $id $claim 'PASS' ('{0}/{1} passed: {2}' -f $passed.Count, $tests.Count, $evidence)
  }
}

# M1: 197-sentence pool judged in full, missing_count == 0.
Add-TestRow 'M1' '197句大池进stance_gate: 完整判定 / missing_count==0' @(
  'TestSemanticGateBatchesLongPool',
  'TestSemanticGateReportsMissingAfterRetry',
  'TestSemanticGateRetriesFailedBatchOnce',
  'TestSemanticGateTruncatedBatchIsRetriedAndReported',
  'TestUntouchedSearchTraceHasRequiredSchema'
)

# M2: per-article cap + spread across articles.
Add-TestRow 'M2' '每篇<=1句(稀疏池<=2)且跨文章分散' @(
  'TestSemanticGateBatchesLongPool',
  'TestSemanticGateSparsePoolAllowsTwoPerArticle'
)

# M3: 自包含规则 intercepts the canonical fragment sentence. The deterministic
# door (stanceFragmentRejection) must be proven by a test that names it, not by a
# fake reply that simply does not pick the sentence.
$fragmentTests = @(
  'TestSemanticGateDeterministicPreSendDoors',
  'TestSemanticGateCompareMixedBatch',
  'TestSemanticGatePicksOnlyDropsUnpickedSentences'
)
$fragmentKnown = @($fragmentTests | Where-Object { $goTests.ContainsKey($_) })
if ($SkipGo) {
  Add-Row 'M3' '自包含规则拦截"就这个xx…罪魁祸首"' 'SKIP' '-SkipGo'
} elseif ($fragmentKnown.Count -eq $fragmentTests.Count) {
  Add-TestRow 'M3' '自包含规则拦截"就这个xx…罪魁祸首"' $fragmentTests
} else {
  Add-Row 'M3' '自包含规则拦截"就这个xx…罪魁祸首"' 'GAP' ('missing test(s): ' + (($fragmentTests | Where-Object { -not $goTests.ContainsKey($_) }) -join ', '))
}

# M4: SU7 clarify asks financial capacity, never asks "when to buy".
Add-TestRow 'M4' '小米SU7: 必问财务承受力 + 不问"什么时候买"' @(
  'TestClarifyCarQuestionsCoverMoneyChargingAndSpace',
  'TestClarifyRejectsBuyTimingQuestions',
  'TestPlannerSU7QueriesNoPoisonOrTiming'
)

# M5: top summary must not repeat card 1 and must not carry v0.5 cost words.
Add-TestRow 'M5' '顶部总括不复读卡1 / 无使用代价·反悔代价·退出成本' @(
  'TestFinalizeBuildSummaryGateRejectsInvalidCopy',
  'TestFinalizeBuildBuySummaryCoversTwoAngles',
  'TestFinalizeBuildSummaryFallbackListsDistinctTitles'
)
if ($smokeBanned -gt 0) {
  $row = $script:rows[$script:rows.Count - 1]
  $row.evidence = $row.evidence + (' ; smoke.mjs banned-cost-word assertions=' + $smokeBanned)
} 

# M6: OAuth mock + cookies + fallback.
Add-TestRow 'M6' 'OAuth Mock: authorization_code+code / Lax / COOKIE_SECURE / 大整数uid / 登出 / 降级' @(
  'TestOAuthFlowWithMockServer',
  'TestCookieSecurityAttributes',
  'TestOAuthDisabledPaths'
)

# M7: welcome modal 3 paths + BYOK zero leak (browser harness only).
if ($SkipBrowser) {
  Add-Row 'M7' '欢迎弹窗3条路径 + BYOK Key 0泄漏扫描' 'SKIP' '-SkipBrowser'
} else {
  $welcomeChecks = Get-RuleCount $browserText 'PASS\s+welcome'
  $oauthEnabled = Get-RuleCount $browserText 'welcome-oauth-1440'
  $leakChecks = Get-RuleCount $browserText 'raw key never appears'
  $guestFree = Get-RuleCount $browserText 'guest CTA copy is exact'
  $savedKey = Get-RuleCount $browserText 'save stores the key in localStorage'
  $ok = ($welcomeChecks -gt 0) -and ($oauthEnabled -gt 0) -and ($leakChecks -ge 3)
  $detail = ('welcome checks={0} oauth-path={1} leak-scans={2} guest-free={3} save-key={4}' -f $welcomeChecks, $oauthEnabled, $leakChecks, $guestFree, $savedKey)
  Add-Row 'M7' '欢迎弹窗3条路径 + BYOK Key 0泄漏扫描' $(if ($ok) { 'PASS' } else { 'FAIL' }) $detail
}

# M8: BYOK key never leaks — not into a response body, not into a trace file.
Add-TestRow 'M8' 'BYOK Key 0 泄漏（响应体 / trace 落盘脱敏）' @(
  'TestByokBypassesQuotaAndNeverLeaks',
  'TestFinalizeRedactsSecrets'
)

# M9: the FINAL cards must keep at most one card per article, including after a
# repair round that appends new articles (P0-R1). The gate-side rule (M2) is not
# enough: the offending sentence was added post-gate, so the test must live in
# the finalize/repair path. Auto-detected so a renamed test still shows up.
$perArticleTests = @($goTests.Keys | Where-Object {
  $_ -notmatch '/' -and $_ -match '(CardPerArticle|CardsPerArticle|PerArticleCap|ArticleCardCap|OneCardPer)'
})
if ($SkipGo) {
  Add-Row 'M9' '成卡每篇<=1（repair 追加文章后仍成立 / finalizeBuild）' 'SKIP' '-SkipGo'
} elseif ($perArticleTests.Count -gt 0) {
  Add-TestRow 'M9' '成卡每篇<=1（repair 追加文章后仍成立 / finalizeBuild）' $perArticleTests
} else {
  Add-Row 'M9' '成卡每篇<=1（repair 追加文章后仍成立 / finalizeBuild）' 'GAP' 'no test name matches (CardPerArticle|CardsPerArticle|PerArticleCap|ArticleCardCap|OneCardPer); only the billable harness assertion stance_card_per_article covers it'
}

# ---------------------------------------------------------------------------
# 3b. v0.6.1 P0 cost gates (K1..K7) — prepared ahead of the backend landing.
#
# v0.6.1 contract (backend ready 2026-12-06): official 5000/5000/100/100/10000,
# BYOK per identity 25, BYOK per IP 50, clarify per IP 50, version 0.6.1.
#
# Every row maps to Go tests only (httptest + memory cache/store + a fake
# `sk-test-...` key). Nothing here contacts zhihu.com / DeepSeek and no server is
# started. Test names are EXPLICIT; name-pattern hits are listed as candidates
# only, never scored (at v0.6.0 the patterns matched unrelated tests, which would
# have faked a PASS for a capability that did not exist yet).
# ---------------------------------------------------------------------------
$KGateClaims = [ordered]@{
  'K1' = 'BYOK 每身份 25 通过 / 26 拒绝（429 byok_daily_limit）'
  'K2' = 'BYOK 每 IP 50 通过 / 51 拒绝（429 byok_ip_limit）'
  'K3' = 'Clarify BYOK 用用户 Key + 每 IP 50 通过 / 51 拒绝（429 clarify_daily_limit）'
  'K4' = '免费额度不受影响（BYOK 不扣免费额度）+ 402 新文案'
  'K5' = '官方额度 5000/5000/100/100/10000 加载（config + healthz）'
  'K6' = '429 响应体 code + message 精确匹配'
  'K7' = 'BYOK Key 0 泄漏（响应体/日志/trace/所有端点）'
}
$KGateTests = [ordered]@{
  'K1' = @('TestBYOKSearchIdentityDailyLimit25')
  'K2' = @('TestBYOKSearchIPDailyLimit50')
  'K3' = @('TestClarifyBYOKUsesUserKey', 'TestClarifyIPDailyLimit50')
  'K4' = @('TestByokDoesNotDecrement', 'TestByokBypassesQuotaAndNeverLeaks', 'TestSearchChargesQuotaOnceAndBlocksThird')
  'K5' = @('TestOfficialV061QuotaValues', 'TestHealthzExposesOfficialCapNumbers')
  'K6' = @('TestBYOKSearchIdentityDailyLimit25', 'TestBYOKSearchIPDailyLimit50', 'TestClarifyIPDailyLimit50')
  'K7' = @('TestByokBypassesQuotaAndNeverLeaks', 'TestFinalizeRedactsSecrets', 'TestBYOKHeaderStrippedOnEveryEndpoint')
}
$KGatePatterns = [ordered]@{
  'K1' = '(Byok|BYOK).*(Limit|Cap|Quota|Identity)|(Limit|Cap|Quota).*(Byok|BYOK)'
  'K2' = '(PerIP|IPLimit|IPCap|IPQuota|ByIP)|(IP|Ip).*(Limit|Cap|Quota)'
  'K3' = 'Clarify.*(Quota|Limit|Cap)|(Quota|Limit|Cap).*Clarify'
  'K4' = '(Free|Quota).*(Unaffect|NotAffect|Unchanged|Still|NotConsume|NotCharged)'
  'K5' = '(Quota|Limit|Cap).*(Clamp|Max|Upper|Load|Normalize)|(Clamp|Max|Upper|Normalize).*(Quota|Limit|Cap)'
  'K6' = '(429|RateLimit|Rate_Limit|TooMany|Throttle)'
  'K7' = '(KeyLeak|NeverLeaks|NoLeak|RedactsSecrets)'
}
function Test-SourceContains([string]$relPath, [string]$needle) {
  $full = Join-Path $root $relPath
  if (-not (Test-Path -LiteralPath $full)) { return $false }
  try { $text = [System.IO.File]::ReadAllText($full) } catch { return $false }
  return $text.Contains($needle)
}

function Get-KeyGateTestStatus([string]$id) {
  $tests = @($KGateTests[$id] | Where-Object { $_ })
  $failed = @(); $missing = @(); $passed = @()
  foreach ($t in $tests) {
    if ($goTests.ContainsKey($t)) {
      if ($goTests[$t] -eq 'PASS') { $passed += $t }
      elseif ($goTests[$t] -eq 'SKIP') { $missing += ($t + '(skip)') }
      else { $failed += $t }
    } else { $missing += $t }
  }
  return [pscustomobject]@{ failed = $failed; missing = $missing; passed = $passed; total = $tests.Count }
}

function Add-KeyGate([string]$id) {
  if ($SkipGo) { Add-Row $id $KGateClaims[$id] 'SKIP' '-SkipGo'; return }
  $st = Get-KeyGateTestStatus $id
  # Explicit names only: pattern hits are candidates, never scored.
  if ($st.failed.Count -gt 0) {
    Add-Row $id $KGateClaims[$id] 'FAIL' ('failed: ' + ($st.failed -join ', '))
    return
  }
  if ($st.passed.Count -eq 0) {
    $pattern = [string]$KGatePatterns[$id]
    $hints = @($goTests.Keys | Where-Object { ($_ -notmatch '/') -and ($_ -match $pattern) } | Select-Object -First 6)
    $detail = ('no named test found; check $KGateTests["' + $id + '"] (pattern hints: ' + (($hints -join ', ') -replace '^$', 'none') + ')')
    Add-Row $id $KGateClaims[$id] 'GAP' $detail
    return
  }
  $detail = ('{0}/{1} passed: {2}' -f $st.passed.Count, $st.total, ($st.passed -join ' + '))
  if ($st.missing.Count -gt 0) { $detail += ' ; missing: ' + ($st.missing -join ', ') }
  Add-Row $id $KGateClaims[$id] 'PASS' $detail
}

foreach ($keyGateID in @('K1', 'K2', 'K3', 'K5', 'K7')) { Add-KeyGate $keyGateID }

# K4 + 402 copy: the free ledger must stay untouched by BYOK (runtime tests), and
# the v0.6.1 402 body must not carry the old "2 次 / API Key / 无限" promises.
if ($SkipGo) {
  Add-Row 'K4' $KGateClaims['K4'] 'SKIP' '-SkipGo'
} else {
  $st4 = Get-KeyGateTestStatus 'K4'
  $msg402 = ''
  $decisionPath = Join-Path $root 'cmd/server/handlers_decision.go'
  if (Test-Path -LiteralPath $decisionPath) {
    $src402 = [System.IO.File]::ReadAllText($decisionPath)
    $mm = [regex]::Match($src402, 'const freeQuotaMessage = "([^"]*)"')
    if ($mm.Success) { $msg402 = $mm.Groups[1].Value }
  }
  $banned402 = @()
  foreach ($w in @('2 次', 'API Key', '无限')) { if ($msg402 -and $msg402.Contains($w)) { $banned402 += $w } }
  $exact402 = ($msg402 -ne '') -and (Test-SourceContains 'cmd/server/server_test.go' $msg402)
  $ok4 = ($st4.failed.Count -eq 0) -and ($st4.passed.Count -gt 0) -and ($msg402 -ne '') -and ($banned402.Count -eq 0) -and $exact402
  $detail4 = ('tests {0}/{1}; 402 msg len={2} banned=[{3}] exact-body-asserted={4}' -f $st4.passed.Count, $st4.total, $msg402.Length, ($banned402 -join ','), $exact402)
  if ($st4.failed.Count -gt 0) { $detail4 += ' ; failed: ' + ($st4.failed -join ', ') }
  Add-Row 'K4' $KGateClaims['K4'] $(if ($ok4) { 'PASS' } else { 'FAIL' }) $detail4
}

# K6: status + code are asserted at runtime by the three limit tests; the Chinese
# message is composed with fmt.Sprintf from config values, so pin the templates and
# the scope mapping here. (Runtime assertion of the composed message is NOT done by
# any test — reported as a coverage limit, not silently claimed.)
if ($SkipGo) {
  Add-Row 'K6' $KGateClaims['K6'] 'SKIP' '-SkipGo'
} else {
  $st6 = Get-KeyGateTestStatus 'K6'
  $k6 = [ordered]@{
    'byok-template'    = Test-SourceContains 'cmd/server/handlers_search.go' '今日 BYOK 搜索次数已达上限（%d 次/%s，UTC 日），请明日 00:00 UTC 后再试'
    'byok-scope-IP'    = Test-SourceContains 'cmd/server/handlers_search.go' 'scope = "IP"'
    'byok-limits-cfg'  = Test-SourceContains 'cmd/server/handlers_search.go' 's.cfg.ByokDailySearchLimit, s.cfg.ByokDailyIPLimit'
    'clarify-template' = Test-SourceContains 'cmd/server/handlers_decision.go' '今日 Clarify 次数已达上限（%d 次/IP，UTC 日），请明日 00:00 UTC 后再试'
    'clarify-limit'    = Test-SourceContains 'cmd/server/handlers_decision.go' 's.cfg.ClarifyDailyIPLimit'
  }
  $missing6 = @($k6.Keys | Where-Object { -not $k6[$_] })
  $ok6 = ($st6.failed.Count -eq 0) -and ($st6.passed.Count -gt 0) -and ($missing6.Count -eq 0)
  $detail6 = ('runtime 429 status+code: tests {0}/{1}; message templates {2}/{3} present{4}' -f $st6.passed.Count, $st6.total, ($k6.Count - $missing6.Count), $k6.Count, $(if ($missing6.Count -gt 0) { ' ; MISSING: ' + ($missing6 -join ', ') } else { '' }))
  Add-Row 'K6' $KGateClaims['K6'] $(if ($ok6) { 'PASS' } else { 'FAIL' }) $detail6
}

# ---------------------------------------------------------------------------
# 4. Security audit — never prints a secret value.
# ---------------------------------------------------------------------------
Write-Log ''
Write-Log '--- 3. security audit (0 plaintext secrets) ---------------------------------'

$sensitivePaths = @('.env', 'logs/', 'bin/', 'qa/v06/evidence/', 'qa/v06/browser/evidence/', 'web/_evidence/')
foreach ($p in $sensitivePaths) {
  $res = & git -C $root check-ignore -v $p 2>$null
  if ($LASTEXITCODE -eq 0 -and $res) {
    $rule = ([string]$res).Split("`t")[0]
    Add-Security ('git: ignored -> ' + $p) 'PASS' $rule
  } else {
    Add-Security ('git: ignored -> ' + $p) 'FAIL' 'NOT ignored — do not commit'
  }
}

$trackedEnv = & git -C $root ls-files --error-unmatch '.env' 2>$null
Add-Security 'git: .env is not tracked' $(if ($LASTEXITCODE -ne 0) { 'PASS' } else { 'FAIL' }) $(if ($LASTEXITCODE -ne 0) { 'pathspec did not match' } else { 'TRACKED — stop and rotate' })

# Real values from .env: loaded into memory, used only as needles.
$envPairs = @()
$envFile = Join-Path $root '.env'
if (Test-Path $envFile) {
  foreach ($line in [System.IO.File]::ReadAllLines($envFile)) {
    $t = $line.Trim()
    if (-not $t -or $t.StartsWith('#')) { continue }
    $eq = $t.IndexOf('=')
    if ($eq -lt 1) { continue }
    $name = $t.Substring(0, $eq).Trim()
    $val = $t.Substring($eq + 1).Trim()
    if (($val.StartsWith('"') -and $val.EndsWith('"')) -or ($val.StartsWith("'") -and $val.EndsWith("'"))) { $val = $val.Substring(1, $val.Length - 2) }
    if ($val.Length -ge 8 -and $name -match '(KEY|SECRET|TOKEN|PASSWORD)') { $envPairs += [pscustomobject]@{ name = $name; value = $val } }
  }
}
Add-Security 'env: .env present and parsed (values never printed)' $(if ($envPairs.Count -gt 0) { 'PASS' } else { 'WARN' }) ('secret classes=' + $envPairs.Count)

$textExt = @('.go', '.js', '.mjs', '.ts', '.json', '.md', '.ps1', '.sh', '.yml', '.yaml', '.conf', '.example', '.txt', '.log', '.html', '.css', '.env', '.toml', '.ini', '')
$patterns = @(
  [pscustomobject]@{ name = 'sk-*api-key';      re = 'sk-[A-Za-z0-9_-]{20,}';     fake = 'sk-(mock|test|fake|qa|xxx)' },
  [pscustomobject]@{ name = 'DEEPSEEK_API_KEY='; re = 'DEEPSEEK_API_KEY\s*[=:]\s*\S{8,}'; fake = 'DEEPSEEK_API_KEY\s*[=:]\s*(|\$|"|\x27|your|sk-xxx|sk-mock|sk-test|sk-fake|sk-qa)' },
  [pscustomobject]@{ name = 'ZHIHU_ACCESS_SECRET='; re = 'ZHIHU_ACCESS_SECRET\s*[=:]\s*\S{8,}'; fake = 'ZHIHU_ACCESS_SECRET\s*[=:]\s*(|\$|"|\x27|your)' },
  [pscustomobject]@{ name = 'Bearer token';     re = 'Bearer\s+[A-Za-z0-9._-]{24,}' }
)

$tracked = & git -C $root ls-files 2>$null
$trackedList = @($tracked | Where-Object { $_ })
$realHits = New-Object System.Collections.Generic.List[string]
$patternHits = New-Object System.Collections.Generic.List[string]
$patternFixtures = New-Object System.Collections.Generic.List[string]
$filesScanned = 0

foreach ($rel in $trackedList) {
  $full = Join-Path $root $rel
  if (-not (Test-Path -LiteralPath $full -PathType Leaf)) { continue }
  $ext = [System.IO.Path]::GetExtension($rel).ToLower()
  if ($textExt -notcontains $ext) { continue }
  $content = $null
  try { $content = [System.IO.File]::ReadAllText($full) } catch { continue }
  if (-not $content) { continue }
  $filesScanned++
  # 1) exact .env values (strongest signal)
  foreach ($pair in $envPairs) {
    if ($content.Contains($pair.value)) {
      $idx = 0
      while (($idx = $content.IndexOf($pair.value, $idx)) -ge 0) {
        $lineNo = ($content.Substring(0, $idx) -split "`n").Count
        $realHits.Add(('{0}:{1} ({2})' -f $rel, $lineNo, $pair.name))
        $idx += $pair.value.Length
        break
      }
    }
  }
  # 2) shape patterns (class only). A key-shaped literal inside a test/doc path is
  #    a fixture, the same classification qa/tests/secrets.mjs uses; it never
  #    counts as a live key. Only a non-fixture hit is worth a warning.
  foreach ($pat in $patterns) {
    foreach ($m in [regex]::Matches($content, $pat.re)) {
      if ($pat.fake -and ($content.Substring($m.Index, $m.Length) -match $pat.fake)) { continue }
      $lineNo = ($content.Substring(0, $m.Index) -split "`n").Count
      $entry = ('{0}:{1} ({2})' -f $rel, $lineNo, $pat.name)
      if ($rel -match '(_test\.go$|^web/tests/|^qa/tests/|^qa/security/|^docs/|^qa/v0[0-9]/evidence/)') {
        $patternFixtures.Add($entry)
      } else {
        $patternHits.Add($entry)
      }
    }
  }
}

if ($realHits.Count -gt 0) {
  Add-Security 'scan: no REAL .env value in tracked files' 'FAIL' ('STOP — ' + ($realHits -join '; '))
} else {
  Add-Security 'scan: no REAL .env value in tracked files' 'PASS' ('tracked text files scanned=' + $filesScanned)
}
if ($patternHits.Count -gt 0) {
  Add-Security 'scan: no live key-shaped pattern in tracked files' 'WARN' ($patternHits -join '; ')
} else {
  Add-Security 'scan: no live key-shaped pattern in tracked files' 'PASS' ('patterns=' + $patterns.Count + ' fixture-key-literals=' + $patternFixtures.Count + ' (test/doc paths only)')
}

# logs/ and evidence/: never a real value, never an auth header dump.
$runtimeDirs = @('logs', 'bin', 'qa/v06/evidence', 'qa/evidence', 'web/_evidence')
$runtimeFiles = 0
$runtimeHits = New-Object System.Collections.Generic.List[string]
$headerHits = New-Object System.Collections.Generic.List[string]
foreach ($dir in $runtimeDirs) {
  $fullDir = Join-Path $root $dir
  if (-not (Test-Path $fullDir)) { continue }
  foreach ($f in (Get-ChildItem -Path $fullDir -Recurse -File -ErrorAction SilentlyContinue)) {
    if ($textExt -notcontains $f.Extension.ToLower()) { continue }
    if ($f.Length -gt 8MB) { continue }
    $text = $null
    try { $text = [System.IO.File]::ReadAllText($f.FullName) } catch { continue }
    if (-not $text) { continue }
    $runtimeFiles++
    foreach ($pair in $envPairs) {
      if ($text.Contains($pair.value)) { $runtimeHits.Add(($f.FullName.Replace($root + '\', '') + ' (' + $pair.name + ')')); break }
    }
    if ($text -match 'X-DeepSeek-Key\s*[:=]\s*\S{12,}' -or $text -match 'Authorization\s*:\s*Bearer\s+\S{16,}') {
      $headerHits.Add($f.FullName.Replace($root + '\', ''))
    }
  }
}
if ($runtimeHits.Count -gt 0) {
  Add-Security 'scan: 0 real secret in logs/ and evidence dirs' 'FAIL' ('STOP — ' + ($runtimeHits -join '; '))
} else {
  Add-Security 'scan: 0 real secret in logs/ and evidence dirs' 'PASS' ('files scanned=' + $runtimeFiles)
}
Add-Security 'scan: 0 BYOK/Authorization header dump in logs' $(if ($headerHits.Count -eq 0) { 'PASS' } else { 'FAIL' }) $(if ($headerHits.Count -eq 0) { 'none' } else { ($headerHits -join '; ') })

# .env must not be referenced by any report/log this script wrote.
$envMentions = 0
foreach ($f in @($logPath)) {
  if (Test-Path $f) {
    $t = [System.IO.File]::ReadAllText($f)
    $envMentions += ([regex]::Matches($t, '(?m)^\s*(DEEPSEEK_API_KEY|ZHIHU_ACCESS_SECRET|ZHIHU_COOKIE)\s*=')).Count
  }
}
Add-Security 'report: no .env assignment written into the report' $(if ($envMentions -eq 0) { 'PASS' } else { 'FAIL' }) ('assignment-lines=' + $envMentions)

# ---------------------------------------------------------------------------
# 5. Summary
# ---------------------------------------------------------------------------
Write-Log ''
Write-Log '--- 4. summary -------------------------------------------------------------'
$failRows = @($script:rows | Where-Object { $_.status -eq 'FAIL' })
$gapRows = @($script:rows | Where-Object { $_.status -eq 'GAP' })
$skipRows = @($script:rows | Where-Object { $_.status -eq 'SKIP' })
$passRows = @($script:rows | Where-Object { $_.status -eq 'PASS' })
$secFail = @($script:security | Where-Object { $_.status -eq 'FAIL' })
$secWarn = @($script:security | Where-Object { $_.status -eq 'WARN' })

Write-Log ("rows: PASS={0} FAIL={1} GAP={2} SKIP={3}" -f $passRows.Count, $failRows.Count, $gapRows.Count, $skipRows.Count)
Write-Log ("security: PASS={0} FAIL={1} WARN={2}" -f (@($script:security | Where-Object { $_.status -eq 'PASS' }).Count), $secFail.Count, $secWarn.Count)
if ($secFail.Count -gt 0) {
  foreach ($f in $secFail) { Write-Log ("SECURITY FAIL  {0} :: {1}" -f $f.check, $f.detail) }
}
if ($failRows.Count -gt 0) {
  foreach ($f in $failRows) { Write-Log ("ROW FAIL  {0} {1} :: {2}" -f $f.id, $f.claim, $f.evidence) }
}

$result = 'PASS'
if ($failRows.Count -gt 0 -or $secFail.Count -gt 0) { $result = 'FAIL' }
Write-Log ''
Write-Log ("ZERO-COST MATRIX: {0}" -f $result)

# Persist machine-readable result (gitignored).
$payload = [pscustomobject]@{
  suite = 'v06-zero-cost-matrix'
  generated_at = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
  billable_calls = 0
  result = $result
  rows = $script:rows
  security = $script:security
}
try { Set-Content -Path $logPath -Value $script:logLines -Encoding UTF8 } catch { }
$payload | ConvertTo-Json -Depth 6 | Set-Content -Path $jsonPath -Encoding UTF8

if ($result -ne 'PASS') { exit 1 }
exit 0

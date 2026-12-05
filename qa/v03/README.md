# FanZheSou v0.3 QA harness (H4)

Independent QA for the v0.3 evidence funnel / clarify preprobe / future-self /
web upgrade. **No application files are edited.** All writes are under
`qa/v03/**`. Real Zhihu/LLM calls are blocked unless explicitly authorized.

- Final sign-off: [`FINAL_QA.md`](FINAL_QA.md) — **PASS with documented residual**: GPU-relevance P0 closed by rerun; the one `quote_exact` failure is a harness false-negative (UI shows/flashes the excerpt; backend card-window fix verified zero-billable).
- Metrics plan: [`METRICS_PLAN.md`](METRICS_PLAN.md)
- Raw real metrics: [`evidence/METRICS_RAW.json`](evidence/METRICS_RAW.json) (first run) and [`evidence/METRICS_RAW_gpu_rerun.json`](evidence/METRICS_RAW_gpu_rerun.json) (rerun, ledger 38/40).

## 1. Layout

```text
qa/v03/
  README.md                     this file
  FINAL_QA.md                   real-run verdict + evidence
  METRICS_PLAN.md               metric definitions, budget protocol
  lib/
    common.mjs                  Suite, WSL runner, source scan helpers
    fixtures.mjs                both acceptance cases, cards, slop corpus
    mock-backend.mjs            zero-billable API + SSE server (reuses web/)
    page.mjs                    Playwright probes (cards/reader/chat/sidecar)
    source-spec.mjs             H0/H1/H2/H3 source-contract checks
    ledger.mjs                  read-only Redis ledger
  gotest/                       exported Go contract tests (go test ./qa/v03/gotest)
  go_overlay/                   *.go.txt injected into package engine via -overlay
  tests/
    static-unit.mjs             source contract + Go unit + engine overlay
    mock-api-v03.mjs            both cases through the mock backend
    browser-v03.mjs             zero-billable Chrome 159 flow (1440/400)
    metrics.mjs                 zero-billable metrics dry-run
    ledger.mjs                  Redis snapshot
    final-real-v03.mjs          FREEZE-only real two-case run + raw metrics
  tools/slopcheck/              authoritative ContainsAISlop probe
  evidence/                     results JSON, screenshots, logs
```

## 2. Zero-billable commands (run anytime)

```powershell
cd D:\projects\fanzhesou

# Source + Go unit + engine overlay (injects QA tests, no app edits)
node qa\v03\tests\static-unit.mjs

# Both acceptance cases against the mock API (no external network)
node qa\v03\tests\mock-api-v03.mjs

# Chrome for Testing 159: 4 categories, 3 quote cards, 2-line clamp,
# split reader + flash, #:~:text= sidecar reuse, 3-round twin, 1440/400
node qa\v03\tests\browser-v03.mjs

# Metrics definitions end-to-end on the mock backend
node qa\v03\tests\metrics.mjs

# Read-only Redis ledger snapshot
node qa\v03\tests\ledger.mjs
```

Current zero-billable status (2026-12-05):

| suite | result |
|---|---|
| static-unit | **59 PASS / 0 FAIL / 0 PENDING** |
| mock-api | **58 PASS / 0 FAIL** |
| browser | **54 PASS / 0 FAIL**, 0 console/page/request errors |
| metrics dry-run | **22 PASS / 0 FAIL** |
| late-quote UI (synthetic) | **10 PASS / 0 FAIL** — excerpt fallback + inline highlight |
| real final | first run **60 PASS / 0 FAIL / 1 PENDING** (P0 preserved); GPU rerun **43 PASS / 1 harness false-negative** — P0 relevance closed; documented residual R-1 |

`--strict` (or `QA_STRICT=1`) turns PENDING source checks into failures for the
FREEZE gate. The first-run PENDING was only `/healthz.version`; it now reports
0.3.0 (PID 47448).

## 3. Real / billable commands (FREEZE only)

Requires explicit orchestrator approval and a frozen v0.3 binary on 8080.

The authorized real work is **complete** (first two-case run + GPU rerun; final
ledger 38/40). No further billable run is possible without an explicit budget
exception. The historical commands were:

```powershell
# first run (completed; ledger 26→34)
$env:QA_ALLOW_BILLABLE='1'; $env:QA_HARD_STOP='36'; $env:QA_MAX_NEW='10'
node qa\v03\tests\final-real-v03.mjs

# authorized post-P0 GPU rerun (completed; ledger 34→38)
$env:QA_HARD_STOP='40'; $env:QA_MAX_NEW='4'
node qa\v03\tests\final-real-v03.mjs --case=gpu
```

For a `--case=` run the harness writes `results-final-real-v03-<case>-rerun.json`,
`METRICS_RAW_<case>_rerun.json`, and `final-real-<case>-rerun-*.png`; the first
run's `results-final-real-v03.json` / `METRICS_RAW.json` are preserved.

The real runner:

- uses a fresh browser profile per case (fresh anonymous quota);
- never retries;
- snapshots Redis before/after `home`, `clarify`, `search`, `warm`, `cancel`;
- aborts before a billable search when the hard-stop projection is unsafe;
- writes the per-run JSON/METRICS/screenshots named above;
- does **not** write `docs/METRICS_REPORT.md` (requires approval).

## 4. What each layer proves

| Layer | Proof |
|---|---|
| `gotest` | exported filter behavior: review/ad, numbered IDs, exact pick, slogan/parameter rejection, TopThree/global fill, preprobe cache |
| `go_overlay` | engine behavior via the exported `Simulate` API plus private helpers injected with `-overlay`; prompt includes answers/regrets/exit, ? enforcement rounds 1/2, therapist slop blocked |
| `mock-api` | both cases end-to-end contract: 3 cards, exact quote substrings, comment rescue, 3-plan/2-new preprobe, warm 0, 402 exact, BYOK sentinel clean, cancel |
| `browser` | real DOM/CSS: 4 categories, 3 cards, `-webkit-line-clamp:2`, 44% split, `mark.fzs-quote-flash` + `fzsFlash`, `#:~:text=` 12–24 chars, named sidecar reuse, 3-round endings, 1440/400, console health |
| `metrics` | cold/warm, singleflight, free-2, BYOK, cancel, slop rate, ledger arithmetic |
| `final-real` | real backend + real Zhihu/LLM: same flow with per-step call attribution and hard budget |

The mock backend serves the **real** `web/` directory; it never proxies external
traffic. Fixtures and screenshots from it are labelled mock and must not be
quoted as real evidence.

## 5. Chrome / environment

- Chrome for Testing **159.0.8154.6** at
  `%LOCALAPPDATA%\ms-playwright\chromium-1255\chrome-win64\chrome.exe`.
- Playwright resolution reuses `qa/lib/browser.mjs` fallbacks
  (`QA_CHROME_PATH`, `QA_PLAYWRIGHT_MODULE`, local playwright-core).
- Go runs in WSL (`/mnt/d/projects/fanzhesou`); overlay uses `-vet=off` because
  `go vet` does not consume `-overlay` file additions.
- Overlay sources are `*.go.txt` so `go test ./...` ignores them; only the
  injected copy is compiled.

## 6. Reused v0.2 harness (and stale-data warning)

Reused patterns from `qa/lib/{util,browser}.mjs`: Playwright resolution and
Chrome fallbacks, sidecar stub, console/page/request diagnostics, overflow and
screenshot helpers, SSE frame parsing, cookie jar and secret-scan patterns.
v0.3 adds a separate mock backend, quota/singleflight accounting, and a
per-step ledger.

**Do not quote v0.2 `results-postfreeze.json` 77/90 as a pass.** It was an
earlier run overlapping the archive fix/backend restart and is superseded by
archive recheck 19/19 and final evidence 14/14. The v0.3 suites above do not use
those stale numbers.

## 7. Evidence index

- `evidence/final-real-gpu-rerun-*.png` — rerun 1440/400 (relevant cards).
- `evidence/p0-firstrun/` — preserved first-run P0 screenshots (not overwritten).
- `evidence/v03-late-quote-*.png` — synthetic excerpt fallback/inline screenshots.
- `evidence/v03-*.png` — zero-billable mock screenshots.
- `evidence/METRICS_RAW.json` (first), `METRICS_RAW_gpu_rerun.json` (rerun),
  `results-final-real-v03-gpu-rerun.json`, `results-late-quote-ui.json`,
  `results-static-unit-v03.json`, `results-mock-api-v03.json`,
  `results-browser-v03.json`, `results-metrics-dryrun.json`,
  `ledger-snapshot.json`.
- `evidence/go-*.log`, `final-real-run.log`, `final-real-gpu-rerun.log` — raw
  runner output (no secrets).

## 8. Non-negotiables respected

- No app edits; no `docs/` edits; `METRICS_REPORT.md` not written.
- No real call outside the authorized cases: first run **+8**, GPU rerun **+4**;
  **final 38/40**.
- No secret printed; BYOK sentinel only in mock fixtures.
- No Zhihu iframe; sidecar stub verifies `window.open(clean, name, features)`.

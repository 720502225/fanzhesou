# FanZheSou v0.5 QA — contract harness (zero-billable gate + authorized real run)

This is the **new v0.5** QA workspace. Nothing under `qa/v04/**` was changed.

- **Authorized real-run harness** for two cases (compare + buy), capped at
  **12 new Zhihu/global calls** (`QA_MAX_NEW`), refusing to run unless
  `QA_ALLOW_BILLABLE=1`.
- **Zero-billable gate**: static source contract, saved-evidence audit,
  evaluator self-tests, DOM/chat self-test, and a browser suite against
  `web/?mock=1`.

## Status (zero-billable gate measured on this tree)

`powershell -ExecutionPolicy Bypass -File qa\v05\run-all.ps1` ends with
**`ZERO-BILLABLE QA: PASS`**:

| Step | Result |
|---|---|
| `tests/static-contract.mjs` | **161 passed / 0 failed / 0 pending** (saved-evidence audit re-checks the canonical cold JSON) |
| `tests/selftest-dom.mjs` | **14 passed / 0 failed** (harness self-validation: clamp, chips, 证据 copy, dataset strip/stage, quote mismatch, leaked branches, wrong buy wire) |
| `tests/browser-v05-mock.mjs` | **329 passed / 0 failed / 0 pending** |
| `static-contract.mjs --self-test` | **71 passed / 0 failed** |

**No billable call is made by the zero-billable gate.** The authorized real run
was executed separately and its canonical cold evidence is now saved; the
static gate re-checks that JSON with the same evaluator and reports no pending
items.

## Authorized real run — canonical cold result

| Field | Value |
|---|---|
| Evidence | `qa/v05/evidence/results-final-real-v05.json` |
| Run id | `2026-12-06T07-59-55-047Z` |
| Status | `complete` — **341 passed / 0 failed / 0 pending** |
| Case checks | compare **196/196**, buy **138/138** |
| New calls | **7 / 12** (compare 4, buy 3; cold search, `cache_hit=false` in both cases) |
| Ledger | 111 → 118 total (`baseline` → `ledger_end`) |
| Metrics | `qa/v05/evidence/METRICS_RAW_v05.json` |

| Case | Checks | New calls | Cards | Regret points | Summary cards | Branch tabs | Simulate `branch` wire | 400px |
|---|---|---|---|---|---|---|---|---|
| `cs_compare` | 196/196 | 4 | 4 (软件 2 / 硬件 2) | 4 (软件 2 / 硬件 2) | 2 | 2 (软件 / 硬件) | `软件`, `硬件` | no horizontal overflow |
| `vacuum_buy` | 138/138 | 3 | 3 | 3 | 1 | 1 (`default`) | `default` | no horizontal overflow |

| Case | Decision id | Search latency | Ledger before → after search | New calls | Ledger after case |
|---|---|---|---|---|---|
| `cs_compare` | `b263b299-7657-4d7d-8541-1106f5e8ec2b` | 11,302 ms | 111 → 115 | 4 | 115 |
| `vacuum_buy` | `51034b9f-bdf7-43e7-abb1-c6f83c09873e` | 10,561 ms | 115 → 118 | 3 | 118 |

Each case captured 6 screenshots (clarify, search, result, chat, chat-reload,
result-400). The chat replies are isolated per branch and survive a reload;
compare replies contain no `想买`.

Earlier artifacts under `qa/v05/evidence/archive/` are **non-canonical** and
must never be signed as acceptance evidence:

- `archive/warm/` — 353/353, but the compare case was a cache hit
  (`cache_hit=true`, 0 new calls there).
- `archive/diagnostic-320/` — 320/322 under the superseded two-cards-per-option
  contract; its only two FAIL rows were the now-relaxed hardware card floor.
- `archive/pre-freeze/` — 337/337 captured before the final backend freeze.

Only the cold run above (run id `2026-12-06T07-59-55-047Z`) counts as
acceptance evidence.

## Billable-call rules

- `tests/final-real-v05.mjs` refuses to run unless `QA_ALLOW_BILLABLE=1`.
  It is **not** part of `run-all.ps1` and is never invoked by it.
- Every other script uses only local files, Playwright, and `web/?mock=1`
  (client-side mock). No real Zhihu/DeepSeek request is made.
- The real harness reads the Redis quota ledger (`docker exec`) read-only for
  budget accounting. It never prints credentials.
- Budget: `QA_MAX_NEW=12` for the whole run, `QA_MAX_NEW_PER_CASE=6` (6+6)
  per case. The cap is enforced **before** each case starts and after each
  case finishes; an unhealthy 0.5 backend or an unreadable ledger aborts the
  run before it can spend anything.

## v0.5 wire/DOM conventions the harness asserts

- **Buy decision mode is `buy_or_not`** (not `buy`); its future-self branch wire
  token is **`default`**. Compare branches use the option labels.
- Buy result cards legitimately carry `option:''` / omitted option; compare
  cards/points must name their option.
- Buy keeps **3–4 regret points**; compare keeps 2–3 per option (<=6 total).
- Compare keeps **at least one genuine quote card per option with points and at
  least 3 cards in total**; one atomic sentence may honestly support several
  regret points, so 2 cards per option is not required. Buy keeps 3 cards.
- `regret_cost: null` / `{}` is a placeholder, not a cost section; any real cost
  data fails. Feedback/community cost fields (`actual_exit_cost_cny`,
  `exit_cost_detail`, community `regret_ratio` / `avg_exit_cost_cny`) stay in
  v0.5 and are not flagged.
- Result page: no `dataset` stage and no `真实反馈库` copy, no `证据`, no cost
  copy, no suggestion chips; no `dropped_costs`; no `exit_cost`/`regret_cost`
  key anywhere in the result JSON.
- Quotes: rendered text must equal the sourced quote, quote before source row,
  no CSS `line-clamp`, not clipped, DOM `[n]` chips must resolve to real cards.
- Chat: branch tabs (`aria-pressed`), opening guide per mode, per-branch
  isolation, reload keeps each branch's own history, POST `/simulate` body
  `branch` inspected on the real run, compare replies never contain `想买`.
- A saved-evidence file is accepted only when it is a **complete, cold, two-case
  run**: `cache_hit=true`, a single-case `--case=` diagnostic, a leftover
  partial file, a failed/truncated run, any stored FAIL row, any
  cost/dataset/`dropped_costs` field, orphan citations, or empty cards all fail
  or stay PENDING (diagnostic) as appropriate. Missing evidence is PENDING,
  never PASS.

## Mock behavior (`web/mock.js`, used only by the browser suite)

The mock routes scenarios by decision text:

- GPU compare (`显卡` / `A卡` / `N卡` / `RTX` / `AMD`) → A卡 vs N卡;
- NAS compare (`NAS` / `网盘` / `自建` / `云盘` / `备份`) → 自建 NAS vs 网盘会员;
- anything else → the vacuum buy (`buy_or_not`) scenario.

The 计算机 software-vs-hardware question used by the **real** harness is a
real-backend (planner) scenario; the mock does not route it. That is why the
browser suite drives the GPU compare + vacuum buy instead. The mock must serve
the v0.5 payload (option labels on compare cards/points, rendered summaries,
chat `branch` handling); if it regresses to v0.4, the suite fails honestly at
preflight.

## Files

| File | Purpose |
|---|---|
| `tests/final-real-v05.mjs` | Authorized real run: clarify → search (waits for real cards + `search.status==='done'`) → payload contract → result DOM → chat branches (wire observed) → reload → 400px → ledger. Persists progress + partial JSON on failure. |
| `tests/browser-v05-mock.mjs` | Chrome for Testing against `web/?mock=1`: GPU compare + vacuum buy, shared DOM contract, chat branch isolation/reload, no chips, 400px. |
| `tests/static-contract.mjs` | Result-payload source guards, saved-evidence audit, evaluator/evidence/persistence self-tests. `--self-test` runs the self-checks only. |
| `tests/selftest-dom.mjs` | Serves synthetic result/chat pages: conforming pages pass; CSS clamp, chips, 证据 copy, dataset strip/stage, quote mismatch, leaked branch messages and a wrong buy-branch token are rejected. |
| `lib/contract.mjs` | Deterministic v0.5 payload evaluator (buy_or_not, 3–4 buy points, quote completeness, definitions/advice/slop, citations, v0.5 removals) plus the exact-key scanner used by the evidence audit for `exit_cost`/`regret_cost`/`dataset`/`dropped_costs`. |
| `lib/evidence.mjs` | Saved-evidence audit: PENDING vs FAIL rules, cold/two-case requirement, raw stored-FAIL check, deep forbidden-key scan, per-case contract re-evaluation. |
| `lib/ui.mjs` | Shared navigation + DOM/chat contract checks used by the real and mock suites (single source of truth). |
| `lib/dom.mjs` | Selector manifest + page snapshots (top cards, quote groups, quote-first order, computed clamp/clipping, chrome text, branch tabs, cite chips). |
| `lib/fixtures-v05.mjs` | Synthetic known-good v0.5 payloads + known-bad mutations (never acceptance evidence). Buy fixture is `buy_or_not` with the `default` chat token documented. |
| `lib/result-store.mjs` | Atomic JSON writes, PENDING-aware counts, quota day, ledger delta, metrics projection (branch/option grouping, rendered summary cards). |
| `lib/common.mjs` | Suite runner with PASS/FAIL/**PENDING**, paths, read/walk helpers; extra fields cannot overwrite a check's status. |
| `run-all.ps1` | Zero-billable runner (static + DOM self-test + browser mock); `-SelfTest` runs only the self-checks. |
| `evidence/` | Local results, logs, screenshots, metrics, partial JSON. **Gitignored on purpose.** |

## Static source guards (result payload only)

- result page renders branch tabs, `top-regret-card`, `quote-group-title`,
  `知乎用户的后悔点`, `chatGuideText`, consumer guide copy, and scrubs legacy
  证据/cost words (`RESULT_WORD_FIXES` / `RESULT_BANNED_RE`);
- no `suggest-chip`, `exit-cell`, `cost-group`, `dataset-strip`, `反悔亏多少钱`,
  `补充证据`, `evidence-title` in rendered result code; the legacy `dataset`
  SSE stage is accepted but filtered out of `STAGE_ORDER` and never rendered;
- feedback form fields (`actual_exit_cost_cny` / `exit_cost_detail`) and
  community stats (`regret_ratio` / `avg_exit_cost_cny`) remain present — they
  are not over-scrubbed;
- `.card-quote` / `.top-regret-text` are not CSS line-clamped; quote element is
  created before the source row; rendered quote text is compared with the
  sourced quote;
- Go: `SearchResult.ExitCost` / `Dataset` and `OptionRegret.RegretCost` are
  `json:"-"`; `VerificationStats.DroppedCosts` is `json:"-"` and no
  `json:"dropped_costs"` tag exists; feedback structs keep
  `actual_exit_cost_cny` / `exit_cost_detail`, community `FeedbackStats` keeps
  `regret_ratio` / `avg_exit_cost_cny`; simulate request/reply/meta carry
  `branch`; payload card/point structs name their option or branch;
  `maxSentenceRunes = 500`; no `fillMissingPoints`;
- mock: no result-payload `SEED_EXIT_COST`/`SEED_DATASET`, no bare `exit_cost:`
  / `dataset:` key in search fixtures (feedback/community fields are allowed).

## Run the zero-billable suite

```powershell
cd D:\projects\fanzhesou
powershell -ExecutionPolicy Bypass -File qa\v05\run-all.ps1
powershell -ExecutionPolicy Bypass -File qa\v05\run-all.ps1 -SelfTest   # harness only
```

Individual runs:

```powershell
node qa\v05\tests\static-contract.mjs             # result-payload guards + evidence audit
node qa\v05\tests\static-contract.mjs --self-test # contract/evidence/persistence self-check
node qa\v05\tests\selftest-dom.mjs                # DOM/chat self-check (synthetic pages)
node qa\v05\tests\browser-v05-mock.mjs            # web/?mock=1, needs no backend
```

Exit code is non-zero on any FAIL. **PENDING** items do not fail the gate and are
never counted as passes. The saved-evidence audit prints PENDING when evidence is
absent or when only a single-case diagnostic exists; a cost/dataset/orphan/empty
/cache-hit JSON fails.

## Authorized real run (already executed once; reruns need explicit approval)

```powershell
$env:QA_ALLOW_BILLABLE='1'
$env:QA_MAX_NEW='12'
node qa\v05\tests\final-real-v05.mjs
# optional: --case=cs_compare / --case=vacuum_buy, QA_CONTINUE_AFTER_FAIL=1
```

The harness never retries a case. On failure it stops (unless
`QA_CONTINUE_AFTER_FAIL=1`), writes `results-final-real-v05-partial.json` and
exits 1. Successful output: `results-final-real-v05.json`,
`results-final-real-v05-progress.json`, `METRICS_RAW_v05.json`, screenshots.
A `--case=...` run is a diagnostic only: the static audit keeps the full
two-case requirement PENDING until a cold two-case run writes the canonical
file.

## Acceptance numbers — filled from the canonical cold run

| Metric | Value | Source |
|---|---|---|
| Compare case checks | 196/196 | `results-final-real-v05.json` → `cases.cs_compare.checks` |
| Buy case checks | 138/138 | `results-final-real-v05.json` → `cases.vacuum_buy.checks` |
| Total checks | 341/341 | `counts` |
| New calls | 7 / 12 | `total_new` |
| Per-case calls | 4 + 3 | `cases.*.new_calls` |
| Cards per option | compare 2 + 2; buy 3 | `METRICS_RAW_v05.json` → `cases.*.card_branches` |
| Points per option | compare 2 + 2; buy 3 | `METRICS_RAW_v05.json` → `cases.*.points_by_branch` |
| Branch tabs / replies | compare 2 / 2; buy 1 / 1 | `cases.*.branch_tabs`, `cases.*.replies` |
| Simulate branch bodies | compare 软件/硬件; buy default | `cases.*.simulate_branches` |
| Evidence file | `qa/v05/evidence/results-final-real-v05.json` | run id `2026-12-06T07-59-55-047Z` |

## Privacy note

`qa/v05/evidence/` is **gitignored** (`qa/v05/evidence/` in `.gitignore`) and
must stay out of VCS: it contains real UGC quotes/authors and page screenshots
from the authorized run. Never commit it, never paste real quote text into a
commit message, and never sign an archived "green" JSON. The fixtures in
`lib/fixtures-v05.mjs` and `tests/selftest-dom.mjs` are synthetic and safe to
read; they are documentation of the expected shape, not acceptance evidence.
The warm archive under `evidence/archive/warm/` is retained for comparison only
and is **not** acceptance evidence.

## What remains

1. Keep the canonical cold JSON as the only acceptance evidence; do not replace
   it with the warm (cache-hit) archive or a single-case diagnostic.
2. Keep `web/mock.js` on the v0.5 payload and the GPU/NAS/vacuum scenarios; the
   computer software-vs-hardware question stays a real-backend scenario.
3. If a v0.5 element or payload key is renamed, extend the aliases in
   `lib/dom.mjs` / `lib/contract.mjs` and update `lib/fixtures-v05.mjs` together
   instead of weakening checks.
4. A rerun of the real harness requires explicit approval and a fresh cold
   search; the zero-billable gate continues to report the saved evidence as-is.

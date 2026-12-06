# FanZheSou v0.4 QA — zero-billable suite

This directory is the independent v0.4 QA workspace. It contains a real-run
harness (authorized separately) and a **zero-billable** regression suite that
never calls Zhihu or DeepSeek.

**Status: QA PASS（202/0）/ P0 = ACCEPTED RISK / NOT ROTATED（owner keeps existing keys）/ `v0.4.0` tag ships with this docs commit.** 两用例真实运行
202/0、台账 11/16，零计费 246/0。Owner 于 2026-12-06 决定沿用现有 DeepSeek / 知乎凭据、不轮换，
风险由 owner 接受；QA 未独立验证凭据状态。`.env` 未修改（mtime 2026-12-05 17:28），PID 67340 使用现有
key 正常服务。发布说明必须保留该接受风险项；`evidence/` 仍不入库。

## Billable-call rules

- `tests/final-real-v04.mjs` refuses to run unless `QA_ALLOW_BILLABLE=1` is set
  explicitly by the parent. It is **not** part of `run-all.ps1`.
- Every other script uses only local files, the Go toolchain (WSL), Playwright,
  and `web/?mock=1` (client-side mock). No real Zhihu/DeepSeek request is made.
- The suite reads `.env`-backed services only for the read-only Redis ledger in
  the real harness. It never prints credentials.

## Files

| File | Purpose |
|---|---|
| `tests/final-real-v04.mjs` | Authorized real-run harness: clarify -> search -> contract state + DOM -> reader/fragment -> 2 chat rounds -> warm/cancel -> 400 sheet -> ledger. Persists per-phase progress and partial results on failure. |
| `tests/browser-v04-mock.mjs` | Chrome for Testing 159 against `web/?mock=1`; compare + buy; 10 actual chat rounds; 400 sheet; no backend. |
| `tests/go-overlay.mjs` | Runs existing `internal/engine` + `internal/search` tests, then injects `go_overlay/v04_engine_overlay_test.go.txt` into package `engine` with `go test -overlay` (no app file edited). |
| `tests/static-contract.mjs` | Source contract, saved-evidence audit with the same evaluator as the real harness, persistence/quota-date self-tests. |
| `tests/metrics-dryrun.mjs` | Recomputes v0.4 acceptance metrics from saved evidence and writes `METRICS_v04_DRYRUN.json`. |
| `lib/contract.mjs` | Deterministic v0.4 contract evaluator (cards, per-option points, risk mix, 6 cost columns, review/ad, citations, summary, gap caps). |
| `lib/result-store.mjs` | Atomic JSON writes, quota-day key, ledger delta, counts, partial-result and metrics projections. |
| `lib/common.mjs` | Small suite runner, WSL helper, path/read helpers. |
| `go_overlay/` | Overlay test injected into `internal/engine` without editing it. |
| `evidence/` | Results, logs, screenshots, metrics, and `results-final-real-v04-partial.json` when a real run fails. **Keep out of VCS on purpose**: contains real UGC quotes/authors and page screenshots (`.gitignore`). |

## What the v0.4 gate checks

- clarify 2-3 domain questions; every question answered.
- cards: 3-8 (compare) / 3-6 (buy); atomic `evidence_id` + real quote; unique
  ids; plan option; no review/ad/buying-guide source; no excluded noise;
  option attribution not contradicted by the text.
- compare: two options, 2-3 points per option, total <=6; every point has
  `evidence_ids`, `support_reason`, `match_reason`, `user_match`; citations are
  1:1 with real cards of the same option; at least one `hit`.
- **avoided is optional**: no check requires it. If avoided points exist, the
  avoided badge/fold must exist; if none exist, no fold is required.
- costs: compare renders two groups x three columns = **6 cost columns**; buy
  renders 3; every column has a label/value; evidence links must resolve to the
  option's cards; numeric values without a source fail; honest
  "暂未查到公开实例，需自行核实" is allowed.
- review/ad: `zhihu_argument` / `global` cards with guide/review titles or bodies
  fail; a `zhihu_comment` rescue card may keep the original guide title at data
  level because its body was excluded and its quote must come from the rescued
  comments — the UI renders a neutral title (“该回答下的一条高赞评论”).
- reader split + `mark.fzs-quote-flash`; native `#:~:text=` fragment 10-24 chars
  that is a substring of the quote; named sidecar with opener; no iframe.
- 10-round chat: source-level 10/10 guard, round label, 2-3 contextual chips
  that change with context, 25-260 char replies, no AI/template slop, citations
  resolve; no repeated risk the user explicitly excluded.
- 400px: back to the search view first, then `.reader.is-sheet-open` and no
  horizontal overflow.
- warm cache: `cache_hit`, 0 new calls, same cards; cancel: <2s, 0 new calls.
- ledger: date from `/healthz.quota_date` (server local day, not hardcoded UTC),
  per-channel delta, per-case and total caps (`QA_MAX_NEW`, default 16).
- failure path: `results-final-real-v04-progress.json` is written after each
  phase; on failure `results-final-real-v04-partial.json` keeps status, phase,
  error, and every check collected before the crash.

## Run the zero-billable suite

```powershell
cd D:\projects\fanzhesou
powershell -ExecutionPolicy Bypass -File qa\v04\run-all.ps1
```

Individual runs:

```powershell
node qa\v04\tests\static-contract.mjs
node qa\v04\tests\go-overlay.mjs
node qa\v04\tests\browser-v04-mock.mjs
node qa\v04\tests\metrics-dryrun.mjs
```

The suite exits non-zero on any FAIL. Results are written under
`qa/v04/evidence/`.

### Latest zero-billable run（2026-12-06，全绿）

| Script | Count | Note |
|---|---|---|
| `static-contract.mjs` | **51 passed / 0 failed** | source contract + final-evidence audit + quota-date self-test |
| `go-overlay.mjs` | **10 passed / 0 failed** | existing engine/search + 8 v0.4 overlay tests |
| `browser-v04-mock.mjs` | **168 passed / 0 failed** | compare + buy, 10 real chat rounds, 400 sheet |
| `metrics-dryrun.mjs` | **17 passed / 0 failed** | recomputed from the final evidence; rewrote `METRICS_v04_DRYRUN.json` |

Combined: **246 passed / 0 failed**; `evidence/run-all-final.log` ends with
`ZERO-BILLABLE QA: PASS`. The earlier handoff table (49/2) is obsolete: the two
red checks were the signature gate correctly rejecting the stale GPU evidence;
they pass on the final evidence.

`web/tests/check_static.mjs` is **322/0** (2026-12-06 rerun); `web/tests/smoke.mjs`
is **272/0** (2026-12-06 rerun; log in ignored `web/_evidence/smoke-final.log`).

## Real run (only after explicit parent approval)

```powershell
$env:QA_ALLOW_BILLABLE='1'
$env:QA_MAX_NEW='16'
node qa\v04\tests\final-real-v04.mjs
```

The harness never retries a case. If a case fails it stops (unless
`QA_CONTINUE_AFTER_FAIL=1`), writes the partial result, and exits 1.

## Final evidence status (2026-12-06)

Authoritative final run: `evidence/results-final-real-v04.json` +
`evidence/final-real-v04-final8.log`.

| Case | Mode | Checks | Cards | Points | New calls | cold / warm / cancel |
|---|---|---:|---:|---:|---:|---|
| GPU compare | compare | **118 / 118** | 8（A 4 / N 4） | 6（A 3 / N 3；hit 3 / uncertain 3） | 6（知乎 5 + 全网 1） | 18760ms / 27ms / 17ms |
| Vacuum buy | buy_or_not | **78 / 78** | 6 | 3（全部 hit） | 5（知乎 4 + 全网 1） | 16765ms / 24ms / 15ms |

Overall **202 passed / 0 failed / 0 skipped**, `status=complete`; ledger
`41/9/0/0/0 → 50/11/0/0/0`（`total_new=11`、`max_new=16`、quota date
`2026-12-06`）。0 orphan `evidence_ids`、0 citation mismatch、0 console/page
error；warm/cancel spend 0。

Security: **P0 = ACCEPTED RISK / NOT ROTATED** — on 2026-12-06 the owner decided to
keep the existing DeepSeek / Zhihu credentials and accept the risk (QA did not
independently verify the credential state). `.env` is unchanged (mtime 2026-12-05 17:28); PID 67340 serves
with the existing key. The release note must carry this accepted-risk caveat.
`v0.4.0` tag ships with this docs commit.

Review-safe nuance: the GPU N卡 side has two `zhihu_comment` rescue cards whose
source title is a buying-guide question; their quotes come from the rescued
comments and the UI renders them with a neutral title ("该回答下的一条高赞评论").
No `zhihu_argument` / `global` review/guide card remains; the vacuum case has
none.

Archived / invalid for signature（仅作历史，不要签收）:

- `results-final-real-v04-gpu-pass.json` / `results-final-real-v04-stale-v8.json`:
  N卡 points cited buying-guide cards.
- `results-final-real-v04-vacuum-pass.json`: cards 1-2 were the promotional
  review.
- `results-final-real-v04-gpu-first.json`: N卡 had 0 points and 0 cards.
- `final-real-v04-final.log`: the 199/206 pre-fix historical run; its results
  JSON was overwritten by the final run.

`evidence/` is intentionally **not tracked**（`.gitignore`）: it contains real UGC
quotes/authors and screenshots. Do not commit it, and never sign an archived
"green" JSON.

The classifier and gap-allocation fixes are in the tree: the v0.4 Go overlay
includes regression tests for review titles, plan query interleaving, and
one-gap-query-per-deficient-option. See `ASSESSMENT.md` for the historical
code-vs-model analysis and the final update.

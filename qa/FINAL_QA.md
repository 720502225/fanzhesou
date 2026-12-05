# FanZheSou — Final QA Sign-off (F4)

**Verdict: PASS** for the v0.2.0-rc1 QA gate. No P0/P1 findings open.

- Final frozen backend: PID **17576**, started **2026-12-05 18:00:14 +08:00**, `bin/fanzhesou.exe`.
- QA host: Windows, Playwright Chromium 1255 (`C:\Users\virgil\AppData\Local\ms-playwright\chromium-1255\chrome-win64\chrome.exe`).
- No application code or docs under F1/F2/F3 ownership were edited by QA. Writes are confined to `qa/**` plus this report (orchestrator-approved).
- Billable calls for the whole QA run: **4 new Zhihu calls**, **1 search LLM call**, **3 simulate rounds**, **1 clarify**. Redis daily `zhihu_search` counter is **9/40**. No BYOK key was used against the real backend. No new search/sim was run after the final freeze.

## 1. Core loop — real browser E2E (pre-freeze build, frozen code path)

The run created decision `7ba43aca-0206-42ad-a2ee-a7da5a8ffdc9` from
`预算4000元，家里养猫，想买一台带基站的扫地机器人，值不值得？` in a fresh profile.

| Area | Result |
|---|---|
| Clarify | 2 questions, 4 chips each, real DeepSeek; quota untouched 2/2 |
| Search SSE | HTTP 200, `text/event-stream`, `X-Accel-Buffering:no`, `X-Decision-ID`, meta/stage×5/dataset/evidence/regret/exit_cost/done all present; 2,534 ms |
| Evidence | 10 cards, 6–10 contract, all `https`, deduped, `content_text` ≤1600, comments ≤3 |
| Regret | 4 points, every citation maps to a real evidence index, anti-slop scan clean |
| Exit cost | money/time/effort all populated, anti-slop clean |
| Dataset | real feedback total **1**, regret_ratio 1, avg exit cost ¥1,200 |
| Quota | charged once at search start; `quota_remaining=1`; no double charge |
| Citations | clickable `[n]` chips; clicking opens the cited card in the reader |
| Reader | own DOM document, 1,050-char ContentText, split pane 44%, **iframes=0 / frames=0** |
| Sidecar | 2 opens, both named `fanzhesou_zhihu_sidecar`, https Zhihu URL, `width=605,height=774,left=811,top=50`, opener preserved, focused |
| Future self | 3 rounds, replies 111/117/112 chars, token events each, citations [5][6] all valid, anti-slop clean; round 3 CTA |
| Citation footer | fixed in final build: “第 1 轮 引用 2 条证据”; server emits `citations []int`, UI prefers `Array.isArray(data.citations)` |
| Cache re-query | same decision: `cache_hit=true`, `zhihu_calls=0`, `llm_calls=0`, same 10 cards, **dataset 1**, quota remains 1 |
| Outcome/archive | `dissuaded` persisted; archive badge/10 evidence/4 regret/3 exit cells on the same-profile flow |
| Feedback | archived feedback written: DB `915c3fc0-f1d5-4c4f-b498-c2c745d83bc7`, `source=archived`, topic 扫地机器人, verdict regret_heavy, cost ¥1,200 |
| Real dataset | 3 rows total, 2 same-topic 扫地机器人, 100% regret, avg ¥3,133 |
| Browser health | 0 console errors, 0 page errors, 0 failed requests, 0 external requests, no `X-DeepSeek-Key` request, no BYOK in localStorage |

Raw checks: **182/182 PASS** after correcting 5 harness false negatives
(`qa/evidence/results-e2e-real.json`; original preserved as
`qa/evidence/results-e2e-real.original.json`). The five corrections:

1. Three `no iframe` checks wrongly expected `window.frames.length===1`; a top-level
   Chromium page with no child frames reports **0**. Actual `iframe=0`, `frames=0`.
2. Feedback matcher waited on `/api/v1/feedback`, but the archive form posts to
   `/api/v1/decisions/:id/feedback`; the DB row and stats prove the write succeeded.
3. Community filter check read the initial 3-row status before the debounced/submitted
   filter applied; API and filtered-UI recheck both show 2 rows.

## 2. Final frozen build rechecks (no billable calls)

Final evidence suite `qa/evidence/results-final-evidence.json` — **14/14 PASS**:

| Check | Result |
|---|---|
| Assets | `/styles.css` 200 `text/css` 68,251 B; `/app.js` 200 JS 159,296 B; index 200; unknown API 404 JSON |
| Hot | **5 hot + 3 evergreen**, `degraded=false`, `cached=true`, usable text summaries, https URLs |
| Home fresh profile | 5 hot cards / 3 quick chips, quota **免费 2/2**, column 760 px, no iframe, no overflow, 0 console errors |
| 400 px home | no horizontal overflow |
| Community unfiltered | 3 feedback rows, **100%**, **¥3,133** |
| 402 UI (mock) | exact canonical message `2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用` |
| BYOK UI (mock) | key localStorage-only, sent only via `X-DeepSeek-Key`; 2 search calls; 0 key in URL/body; chip BYOK |
| Citation footer | “第 1 轮 引用 2 条证据” (mock/frozen UI; final shape fix) |
| OAuth-disabled live | `/auth/me` → `logged_in:false, oauth_enabled:false`; login → 200 disabled JSON; callback → 400 `oauth_disabled` |

Post-freeze scripts: `qa/tests/postfreeze.mjs` and `qa/tests/final-evidence.mjs`.
The earlier post-freeze run overlapped a backend restart (connection-refused archive
loads and a stale 2-row community payload); it is superseded by the final evidence
suite above.

## 3. Secret / key-leak scan — PASS

`node qa/tests/secrets.mjs` → **14 passed, 0 failed** (`qa/evidence/results-secrets.json`):

- `.env` is git-ignored and not tracked; no real secret value in tracked files or the working tree.
- No real secret in `qa/evidence`, health responses, or logs; no BYOK/Authorization header dump.
- Sentinel BYOK key sent to `/quota/me` and simulate/search error paths was never echoed and absent from logs.
- Local demo DB password equals the documented `.env.example` default and is treated as a default, not a leaked secret.
- `sk-*` matches are synthetic test fixtures (`sk-mock`, `sk-test`, `sk-qa`) only.

## 4. OAuth mock paths — limitation

The live OAuth-disabled behaviour above passed. The Go httptest mock suite
(`TestOAuthFlowWithMockServer`, `TestOAuthDisabledPaths`, etc.)
**could not be re-executed on this host because the Go toolchain is not installed / not on
PATH**. Static review confirms the tests exist and cover authorization_code + code,
big-integer UID, HTTP-200 business error, state mismatch, logout and disabled paths.
This is an environment limitation, not an observed product failure.

## 5. Archive rehydration — fixed and re-verified

F3's final `applyArchivePayload` fix (nested `result.evidence` / `result.regret_points` /
`result.exit_cost` and `sim_messages`, mapping `future_self` → assistant) was retested on a
fresh Playwright context with the anonymous cookie that owns decision `7ba43aca`, **no new
search/sim**:

- 10 evidence rows, 4 regret points, 3 exit-cost cells.
- 6 chat messages = 3 user + 3 future-self (labels “你” / “未来的你”), “展开 6 条对话”.
- 1,610-char reader ContentText; sidecar uses `fanzhesou_source_sidecar` for a global card
  (the zhihu `fanzhesou_zhihu_sidecar` path was verified twice in the real E2E).
- 400 px archive + reader sheet: no horizontal overflow, sheet 400×844, iframes=0.
- 0 console/page/request errors.
- Results: `qa/evidence/results-archive-recheck.json` (19/19 PASS after one assertion
  correction: the first archive card is global, not zhihu). Screenshots:
  `archive-fixed-1440.png`, `archive-fixed-reader-1440.png`, `archive-fixed-400.png`,
  `archive-fixed-reader-400.png`.

## 6. Evidence index (all under `qa/evidence/`)

- `e2e-01-home-1440.png` … `e2e-14-mobile-archive-400.png` — real E2E, 1440 and 400.
- `archive-fixed-1440.png`, `archive-fixed-reader-1440.png`, `archive-fixed-400.png`,
  `archive-fixed-reader-400.png` — archive rehydration fix, copied-cookie fresh context.
- `final-home-1440.png`, `final-home-400.png`, `final-community-1440.png`,
  `final-citation-footer-1440.png`, `final-byok-1440.png` — final frozen build.
- `real-sse-search-1.txt`, `real-sse-search-cache.txt`, `real-sse-sim-1..3.txt` — raw SSE.
- `e2e-summary.json`, `results-e2e-real.json`, `results-final-evidence.json`,
  `results-secrets.json`, `results-postfreeze.json`.
- `oauth-mock-tests.txt` — missing/invalid because Go was unavailable (see §4).

## 7. Commands

```powershell
# Real browser E2E (billable; already executed once, not rerun after freeze)
node qa/tests/e2e-real.mjs

# Final frozen non-billable evidence (14/14 pass)
node qa/tests/final-evidence.mjs

# Post-freeze API/UI probe (no search/sim)
node qa/tests/postfreeze.mjs

# Secret scan (14/14 pass)
node qa/tests/secrets.mjs
```

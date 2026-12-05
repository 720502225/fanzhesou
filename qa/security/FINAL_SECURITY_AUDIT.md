# FanZheSou — Final Independent Security & Quality Audit (Agent F6)

- **Auditor:** F6 (independent, read-only on application code)
- **Repo:** `D:\projects\fanzhesou` (WSL `/mnt/d/projects/fanzhesou`), branch `master`, HEAD `9d211be`
- **Live backend:** `127.0.0.1:8080`, pid 17576, binary `bin/fanzhesou.exe` (started 2026-12-05 18:00:14 local)
- **Infra:** `fanzhesou-mysql` (MySQL 8.0.36), `fanzhesou-redis` (Redis 7) — both healthy, local Docker
- **Audit window:** 2026-12-05 ~18:00–18:12 local
- **Writes:** only `qa/security/**` (probes + this report). App code/docs untouched.
- **Call budget:** F6 made **zero billable Zhihu/DeepSeek calls**. Only read-only HTTP probes (404 search validation, OAuth-disabled GETs), SQL/Redis reads, and local test suites. No search/simulate execution.

## Verdict

**PASS — security gate clears with P2 housekeeping findings. No P0 / P1 issues found.**

Core controls verified with executable evidence: no real key leak, exact 402 contract body, one-charge/idempotent quota semantics, BYOK isolation, OAuth-disabled live behaviour + mock coverage, no iframe/CDN/XSS sinks, restricted sidecar window, Docker resource/health constraints, and a call ledger of **16/40** real Zhihu data calls.

Caveats that prevent an unqualified “everything is 100%” claim:

1. OAuth was exercised **mock-only** (live config disabled by design; app id/key empty).
2. The “182/182” E2E figure is a **rescored original run** (original 177/182 + 5 documented harness corrections), not a second live run.
3. One persisted archive row diverges from the captured SSE evidence: 5/10 `content_text` fields exceed the 1600-rune contract cap **in MySQL**, while the SSE artifact is exactly capped.

---

## 1. Toolchain / test results (F6-run, evidence)

| # | Command | Result |
|---|---------|--------|
| 1 | `wsl.exe -e bash -lc 'cd /mnt/d/projects/fanzhesou && /home/chihaya/.local/go/bin/go vet ./...'` | **PASS** — `VET_EXIT=0`, no diagnostics |
| 2 | `wsl.exe -e bash -lc 'cd /mnt/d/projects/fanzhesou && /home/chihaya/.local/go/bin/go test -race -count=1 ./...'` | **PASS** — `GOTEST_EXIT=0`; all packages `ok` under `-race` (cmd/server 1.299s, auth 1.114s, config 1.464s, engine 1.835s, gateway 1.205s, quota 1.091s, repo 1.106s, store 1.863s, verify 1.211s, zhihu 1.446s; model no test files) |
| 3 | `node web/tests/check_static.mjs` | **PASS** — `RESULT: 226 passed, 0 failed` |
| 4 | `node web/tests/smoke.mjs` | **PASS** — 77 checks passed; “Mock data only; no backend or zhihu.com calls”; 0 external requests |
| 5 | Final QA artifacts re-read (not re-run by F6) | `results-e2e-real.json` **182/182** (original 177/182 + 5 corrections), `results-archive-recheck.json` **19/19**, `results-secrets.json` **14/14**, `results-final-evidence.json` **14/14** |
| 6 | `results-postfreeze.json` | **77/90 — 13 fails remain in this stale file**; superseded by archive recheck + documented harness corrections (see §5/§8). Do not quote postfreeze as all-pass. |

Notes:
- Go tests are hermetic (httptest/fakes); no live DeepSeek or Zhihu traffic.
- `smoke.mjs` rewrites `web/_evidence/*` (gitignored QA artifacts); that was the only side effect outside `qa/security`.
- `qa/evidence/e2e-summary.json` is the real path (the task’s `qa/e2e-summary.json` does not exist).

## 2. Secret scan

**Result: PASS — no real DeepSeek or Zhihu secret found in any inspected store.**

Verification of ignore/untracked state (values never printed):

```text
git check-ignore -v .env        -> .gitignore:2:.env    .env
git ls-files | grep -i env      -> .env.example only
git status --porcelain          -> only ?? qa/ (untracked evidence)
```

Independent scan (`qa/security/probes/secret_scan.mjs`, read-only) loaded the real `.env` values in memory and searched:

- working tree: **183 files** (tracked + untracked, incl. binaries, screenshots, `web/_evidence`, `qa/evidence`)
- git: **5 commits**, every commit tree, **all git objects** (incl. blobs outside HEAD)
- `logs/`
- MySQL: 10 text columns (`decisions.*_json`, `decision_text`; feedback topic/summary/complaint/detail; messages content)
- Redis: **20** string values
- PNG metadata: all screenshots under `web/_evidence` + `qa/evidence`; every PNG has **zero** `tEXt/iTXt/zTXt` chunks

| Needle class | Hits |
|---|---|
| `DEEPSEEK_API_KEY` (`sk-…`) | **0** |
| `ZHIHU_ACCESS_SECRET` | **0** |
| `ZHIHU_OAUTH_APP_KEY` | 0 (empty in `.env`) |
| `REDIS_PASSWORD` | 0 (empty) |
| Local demo MySQL password | Only in documented local artifacts: `docker-compose.yml`, `.env.example`, test fixtures, `bin/f1_*.sh`, `bin/fanzhesou*.exe`, `bin/smoke-root/.env` (real key fields empty). Documented non-production value; not a key leak. |

The repo’s own `qa/tests/secrets.mjs` now reports **14/14 PASS**. Its earlier 10/14 failures were false positives from the local demo DB password and `sk-test-*` test sentinels; final result confirms no real secret value.

Residual: `bin/smoke-root/.env` exists as a local QA fixture with empty DeepSeek/Zhihu keys; `bin/` is gitignored. Keep it out of any distribution.

## 3. Quota / BYOK / 402

**PASS (code + unit tests + live QA evidence).**

- Exact 402 body is asserted byte-for-byte in `cmd/server/server_test.go`:
  `{"code":"free_quota_exceeded","remaining":0,"message":"2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用"}` — handler emits `application/json`, never SSE.
- One-charge semantics: charge happens at successful search start before SSE/external calls; `decisions.free_charged` is flipped atomically (`UPDATE … WHERE free_charged=0`, RowsAffected wins), retries/concurrent tabs are idempotent; refused charge does not leave the flag set. Tests: `TestChargeLifecycleAndIdempotence`, `TestSameDecisionConcurrentCharge`, `TestGlobalDailyCap` (all pass under `-race`).
- BYOK: `handleSearch` skips `quota.Charge` entirely when `X-DeepSeek-Key` is present; `StatusFor(..., true)` reports `mode=byok` without touching counters (`TestByokDoesNotDecrement`).
- Header hygiene: `byokKey()` reads then **deletes** the request header; key is only passed to the LLM provider; gateway error messages run credential redaction; no log/DB/cache path stores it. Live QA: `byok mode=byok remaining=2`, `sentinel_log_leaks=0`, key absent from response body/headers; E2E runtime: `no X-DeepSeek-Key request sent`, `no BYOK key stored`.
- Live ledger (§6) confirms 3 free counters / global 3, consistent with charged decisions except one orphan (P3).

**P2 finding Q-1 — duplicate `fzs_uid` cookie / identity resolved twice.**
`handleSearch` calls `s.currentIdentity(c)` and then `s.getDecision(c)`, which calls `currentIdentity` again (`handlers_search.go:80-81`; same pattern in `handleSimulate:213-214`). With no incoming cookie, both calls mint different UIDs and both emit `Set-Cookie: fzs_uid`. Live proof (404-only probe, no charge/external call):

```text
POST /api/v1/decisions/<random-uuid>/search   (no cookie)
HTTP/1.1 404 Not Found
Set-Cookie: fzs_uid=<redacted>; Path=/; Max-Age=31536000; HttpOnly; SameSite=Lax
Set-Cookie: fzs_uid=<redacted>; Path=/; Max-Age=31536000; HttpOnly; SameSite=Lax
```

Impact: latent identity split (decision ownership vs quota charge). Not exploitable for a free extra search today because a decision is created under the first UID and a later row-less request 404s before charge; normal clarify→browser flow carries one cookie. Fix: resolve identity once and pass it to `getDecision`; emit at most one UID cookie.

**P3 finding Q-2 — `quota.increment` global-before-user ordering.** Global counter is incremented before the user counter; if the user increment then fails/refuses, the global slot leaks. Probability low (caller pre-checks remaining), but a rollback or user-first order is safer.

## 4. OAuth

**PASS for the configured-disabled product state; mock coverage PASS. Live token exchange not executed (OAuth app id/key are empty).**

Live evidence:

```text
GET /api/v1/auth/zhihu/login    -> 200 {"message":"知乎登录未配置，匿名也可以完整使用","oauth_enabled":false}
GET /api/v1/auth/me             -> 200 {"logged_in":false,"oauth_enabled":false}
GET /api/v1/auth/zhihu/callback?code=x -> 400 oauth_disabled, clears fzs_oauth_state
```

Mock tests (pass under `-race`, `internal/auth` + `cmd/server`):

- `TestOAuthFlowWithMockServer`: state cookie set; authorize redirect carries `app_id`/`state`, never app key; `authorization_code` and `code` both accepted; `grant_type=authorization_code`; 19-digit uid `1234567890123456789` preserved via `json.Number`; `/me` never returns the access token; logout kills the Redis session; both token params.
- `TestExchangeCodeBusinessErrorOnHTTP200` and `TestFetchUserBigUIDAndBusinessError`: HTTP 200 with business `code != 0` is treated as failure.
- `TestSessionStoreExpiryAndLogout`: token-expiry rejection despite cache TTL, logout invalidation, invalid session id rejected.
- `TestOAuthDisabled`: ExchangeCode/FetchUser return `ErrOAuthDisabled`; authorize URL empty.

Access-Secret fallback: `OAuthEnabled` depends only on app id/key/redirect; `matchCollections` requires a logged-in session and non-empty OAuth access token; `UserFavlists`/`UserCollections` require an OAuth token and send `X-OAuth-Token`, with Access Secret only as the Bearer app credential per contract. There is no path where the Access Secret owner’s data is used as the logged-in user. Fallback **not present**.

Residual: real Zhihu token endpoint/user endpoint not exercised (would require OAuth credentials + user consent); mock-only by design.

## 5. Evidence integrity / E2E

**PASS on real-run artifacts and DB rows, with P2 data-divergence caveat.**

- `qa/evidence/results-e2e-real.json`: **original real run 177/182**, 5 harness false negatives documented and re-scored to **182/182** (`corrections` array: `window.frames.length` misconception ×3, wrong feedback endpoint wait, debounced community count). The final file is explicitly a rescore of the same 09:55:06–09:55:54 run, not a new call.
- `results-archive-recheck.json` **19/19** (fresh copied-cookie archive: 10 evidence, 4 regret, 3 exit cells, 6 chat messages).
- `results-final-evidence.json` **14/14** (frozen/mock UI: 402 canonical message, BYOK header-only, citation footer, 0 console errors).
- `results-secrets.json` **14/14**.
- Real DB rows for the E2E decision `7ba43aca-0206-42ad-a2ee-a7da5a8ffdc9`:
  - `status=dissuaded`, `free_charged=1`, `outcome=dissuaded`
  - 10 cards, 10 unique URLs, all `https://`, hosts `www.zhihu.com`, `zhuanlan.zhihu.com`, `post.smzdm.com`, `t.cj.sina.com.cn`; indexes 1–10; regret points 4 with citations `[5]`, `[5,6]`, `[8]`, `[10]`
  - messages: user 7 chars ×3; future_self 111 / 117 / 112 chars with citations `[5,6]` (inside contract 60–140 and 1–2 citations)
  - feedback row `source=archived`, topic 扫地机器人, `actual_exit_cost_cny=1200`; dataset event `total=1, regret_ratio=1, avg_exit_cost_cny=1200` is derived from that real row (no fabricated stats)
- Anti-slop: `internal/verify` blacklist tests pass; prompts include the blacklist; E2E generated copy passes `ContainsAISlop`; `slop.go` includes the required phrases/regex variants.
- **P2 finding E-1 — DB/SSE `content_text` divergence.** Captured SSE `evidence` event cards: lengths `1600,1600,1600,1600,959,697,1600,1218,1050,939` (max exactly 1600). The persisted `decisions.result_json` for the same decision, same 10 titles, is `1638,1632,1631,1636,981,701,1636,1232,1068,947` — **5/10 cards exceed the 1600-rune contract cap**. `engine/search.go:580` truncates to 1600, and the SSE artifact respects it; the DB row does not. Treat the DB row as post-capture-mutated or persisted from an older path until the owner explains it; archive views would surface over-cap text. No secret exposure, but evidence provenance is inconsistent.
- **P2 finding E-2 — stale UI citation meta in evidence.** `e2e-summary.json` still shows `ui_meta_text: "第 N 轮本轮没有引用"` while 2/4/6 citation chips exist and `citations_done:true`. Cause: the old build’s `done` SSE omitted `citations` (see `real-sse-sim-*.txt`) and the UI meta rendered from `message.citations`. Current source (`handlers_search.go` `simulateDone.Citations`) and the final mock/frozen footer check (14/14) fix it, but **no fresh real simulate was recorded after the final 18:00 build**. Re-run one real simulate if budget allows, otherwise keep this caveat.
- `postfreeze-summary.json`/`results-postfreeze.json` still contain 13 failures; most are the same fresh-anon archive-scoping expectation (correctly 404 for a different anonymous cookie) plus the community global-vs-filtered count and a mock flake. They are superseded by archive recheck and e2e corrections, but the stale files should not be cited as PASS.
- OAuth-related `known_limitations` in the summary (“Go toolchain unavailable”) is closed by F6: WSL Go 1.23.12 ran vet + race tests successfully.

## 6. API call ledger (Redis `zp:*`)

Read-only `redis-cli` inventory (20 keys):

| Key | Value |
|---|---|
| `zp:quota:2026-12-05:zhihu_search` | **9** |
| `zp:quota:2026-12-05:global_search` | **3** |
| `zp:quota:2026-12-05:hot_list` | **4** |
| `zp:quota:2026-12-05:free_global` | 3 |
| `zp:quota:2026-12-05:free_user_4d768d524b432f90` (owner 56c0a3fd) | 1 |
| `zp:quota:2026-12-05:free_user_526817f8b81c665e` (owner 7ba43aca) | 1 |
| `zp:quota:2026-12-05:free_user_6df4aeab97d0456a` | 1 — **no matching decision owner** |
| `zp:quota:…:question_discovery`, `…:user_data` | absent (0 calls) |

- **Total real Zhihu data calls = 9 + 3 + 4 = 16 / 40** (40% of budget). E2E run itself used 4; earlier QA runs used the rest. No question/user-data calls.
- `zp:engine:clarify:v2:*` = 8 entries (clarify history/cache); `zp:engine:search:v2:*` = 2 entries (search cache); `zp:fzs:v1:hot-decisions` and `:v3` = 2 hot-list cache entries. No key named `hot_clarify`; clarify cache is the `zp:engine:clarify` family.
- **P3 ledger note:** `free_global=3` and 3 user counters, but only 2 decisions have `free_charged=1`. `bin/f1_cleanup.sh` deletes whole decisions without decrementing Redis counters, which explains the orphan and is test-cleanup bookkeeping, not a production bypass. Reconcile QA cleanup or isolate counters per run.

## 7. UI security

**PASS.**

| Check | Evidence |
|---|---|
| No Zhihu iframe | Static test: no embedded frame in `index.html`/`styles.css`/`app.js`/`mock.js`; live postfreeze: `iframes=0 frames=0`; reader renders our own DOM. F6 saw only 3 stale harness failures caused by expecting `window.frames.length===1`; corrected to 0. |
| Sidecar window | `window.open(clean, 'fanzhesou_zhihu_sidecar', features)`; exact name verified live; features `popup=yes,width=605,height=774,left=811,top=50,resizable=yes,scrollbars=yes`; opener preserved (no `noopener`/`noreferrer` anywhere); second open reuses the named window. |
| URL validation | `safeHttpsUrl` enforces `https:`, rejects embedded credentials; `cleanZhihuUrl` additionally requires `zhihu.com`/`*.zhihu.com` and strips tracking params; external sources use `cleanExternalUrl` (https only). |
| XSS-safe text | `h()` sets text via `textContent`/`createTextNode`; no `innerHTML`, `insertAdjacentHTML`, `outerHTML`, `document.write` in app; static suite enforces this. |
| localStorage | Only `fzs.deepseekKey`, `fzs.state.v1`, `fzs.split.ratio`, `fzs.sidecar.direct`. API key is attached **only** as `X-DeepSeek-Key` header (`app.js:606`); never in URL/body; input is password/autocomplete-off; masked display; clear removes it. Mock suite verifies key header-only. |
| No CDN | No external scripts/stylesheets, no `@import`, no remote `url()`, no webfont/CDN hosts, no poster images; all assets local/root-relative. |
| Other | Security headers live: `X-Frame-Options: DENY`, `nosniff`, `COOP same-origin`, API `Cache-Control: no-store`, CSP absent (see residual). |

Residual (P3): no Content-Security-Policy header; `X-Frame-Options`/COOP cover framing, but a CSP (`script-src 'self'`) would harden XSS further. Not a current vulnerability (no HTML injection sink, no third-party scripts).

## 8. Docker / storage

`docker inspect` evidence:

```text
fanzhesou-mysql  restarts=0 policy=no mem=402653184 memswap=402653184 health=healthy status=running image=mysql:8.0.36
fanzhesou-redis  restarts=0 policy=no mem=134217728 memswap=134217728 health=healthy status=running image=redis:7-alpine
```

- **PASS** — `restart: "no"`, memory 384 MiB / 128 MiB, `memswap == mem`, both healthy, loopback-only published ports (13306/16379) per compose review.
- MySQL: exactly **3 product tables** — `decisions`, `decision_feedback`, `decision_messages` (no extra tables). Row counts at audit: 6 decisions, 3 feedback, 8 messages.
- ngram: `FULLTEXT KEY ft_feedback_topic (topic, decision_summary, complaint_text) WITH PARSER ngram`; `@@ngram_token_size=2`. Verified via `information_schema.STATISTICS`.
- No API key/token/prompt columns exist; no secret values found in the 10 text columns (§2).

## 9. Findings summary

| ID | Severity | Area | Finding | Evidence / status |
|---|---|---|---|---|
| — | **P0** | — | None | — |
| — | **P1** | — | None | — |
| Q-1 | **P2** | Quota/identity | Search/simulate resolve `currentIdentity` twice; no-cookie request emits duplicate `fzs_uid` cookies (UID split between decision ownership and quota charge) | Live 404 probe: 2× `Set-Cookie: fzs_uid`; `handlers_search.go:80-81`, `:213-214`. Not exploitable for free search today; fix by resolving once. |
| E-1 | **P2** | Evidence/data | Persisted `result_json` has 5/10 `content_text` > 1600 runes while the captured SSE event caps at exactly 1600 | `sse_db_diff.mjs`: SSE `[1600×4,959,697,1600,1218,1050,939]` vs DB `[1638,1632,1631,1636,981,701,1636,1232,1068,947]`; same titles. Owner must confirm how the DB row was written; archive would expose over-cap text. |
| E-2 | **P2** | Evidence/reporting | “182/182” is a rescore of the original 177/182 run; stale `ui_meta_text` says no citations; final citation footer is mock/frozen, no post-restart real simulate | `results-e2e-real.json` `original_counts`, `corrections`, `note`; `real-sse-sim-*.txt` old `done` lacks `citations`; current source adds it. Re-run one real simulate if budget allows, else document. |
| S-1 | **P2** | Secret-scan hygiene | Repo’s earlier secrets suite 10/14 failed on documented local demo DB password and `sk-test-*` sentinels | Final suite 14/14; independent scan 0 real-key hits. Keep scanner exclusions explicit so it cannot mask a real leak later. |
| S-2 | **P2** | Accept-risk | Local demo MySQL password exists in tracked compose/tests/compiled binaries and `bin/smoke-root/.env` | Documented as local non-production; no DeepSeek/Zhihu secret present. Ensure this credential is never reused outside the demo. |
| L-1 | **P3** | Ledger | `free_global=3` vs 2 charged decisions; orphan `free_user_6df4…` counter | `bin/f1_cleanup.sh` deletes decisions without counter reconciliation; test-only. |
| Q-2 | **P3** | Quota | Global counter incremented before user counter; edge-case slot leak on refusal | Code review `internal/quota/quota.go:204-232`; low probability. |
| U-1 | **P3** | UI hardening | No CSP header | `server.go` securityHeaders; no injection sink, so hardening only. |
| O-1 | **P3** | OAuth coverage | Live token/user exchange not exercised (config intentionally empty; mock-only) | Live disabled paths verified; mock suite covers exchange/state/uid/expiry/logout. |

## 10. Commands used (exact, reproducible read-only)

```powershell
# Go (WSL)
wsl.exe -e bash -lc 'cd /mnt/d/projects/fanzhesou && /home/chihaya/.local/go/bin/go vet ./...'
wsl.exe -e bash -lc 'cd /mnt/d/projects/fanzhesou && /home/chihaya/.local/go/bin/go test -race -count=1 ./...'

# Web
cd D:\projects\fanzhesou
node web/tests/check_static.mjs
node web/tests/smoke.mjs

# Secret / evidence probes (read-only; values never printed)
node qa/security/probes/secret_scan.mjs
node qa/security/probes/evidence_probe.mjs
node qa/security/probes/sse_db_diff.mjs

# OAuth-disabled live behaviour (no external call)
curl.exe -s -i http://127.0.0.1:8080/api/v1/auth/zhihu/login
curl.exe -s http://127.0.0.1:8080/api/v1/auth/me
curl.exe -s -i 'http://127.0.0.1:8080/api/v1/auth/zhihu/callback?code=x'

# Ledger / storage / infra
docker exec fanzhesou-redis redis-cli --scan --pattern '*'
docker exec fanzhesou-redis redis-cli MGET <quota keys>
docker exec fanzhesou-mysql mysql -ufanzhesou -p*** -D fanzhesou -e "SHOW TABLES; ..."
docker inspect fanzhesou-mysql fanzhesou-redis --format '...'
```

## 11. Blockers / residual risk

- **No blocker for the security release decision.** No P0/P1 security defect, no leaked real key, no quota bypass proven, no OAuth identity fallback.
- Open items are P2/P3: duplicate UID cookie (Q-1), DB/SSE content divergence (E-1), evidence-reporting caveats (E-2), ledger/cleanup reconciliation (L-1), and one post-restart real simulate if remaining call budget allows (3 calls: simulate only, no new Zhihu search).
- OAuth live session remains untested by design; do not claim a live Zhihu login was exercised.

**Signed:** Agent F6 — independent security/quality audit, 2026-12-05.

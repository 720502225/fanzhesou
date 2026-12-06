# FanZheSou — Task Board

> **v0.4.0 QA PASS / P0 = ACCEPTED RISK / NOT ROTATED（owner）** — code version `0.4.0` on `master`; final two-case real run **202/0**, ledger **11/16**; zero-billable **246/0**. Owner decided on 2026-12-06 to keep the existing DeepSeek / Zhihu credentials and accept the risk (not rotated; QA did not independently verify the credential state). `v0.4.0` tag ships with this docs commit. `.env` is unchanged (mtime 2026-12-05 17:28) and PID 67340 serves `/healthz` with the existing key. Last released gate before this was `v0.3.0` (`c4c9076`, PASS with documented residual R-1).
> Root `D:\projects\fanzhesou`; module `fanzhesou`; branch `master`. Status vocabulary: `DONE` / `IN_PROGRESS` / `PENDING` / `BLOCKED`.

| Stream | Owner | Status | Exclusive paths | Acceptance |
|---|---|---|---|---|
| V0 | Docs / Contract | DONE | `README.md`, `docs/**` | v0.4 contract, task board, final metrics; `QA PASS` / P0 accepted risk（owner 未轮换） |
| V1 | QueryPlanner & Retrieval | DONE | `internal/engine/planner.go`, `internal/engine/search.go`, `internal/engine/search_v04.go`, `internal/search/**` | `buy_or_not` / `compare`, 2–3 options, per-option queries, noise exclusion, preprobe reuse, deterministic fallback; QA 202/0 + overlay 10/10 |
| V2 | Atomic Pool & Claim Generator | DONE | `internal/search/pool.go`, `internal/engine/generator.go`, `internal/engine/cards.go` | `P1_S2` / `P1_C1` pool, `evidence_ids` / `support_reason` / `user_match` / `match_reason`, 3–8 minimum-cover cards; QA 202/0 |
| V3 | Two-level Verifier & Gap Search | DONE | `internal/engine/verifier.go`, `internal/engine/search_v04.go` | level-1 deterministic + level-2 semantic; `SUPPORTED/PARTIAL/UNSUPPORTED`; max 1 incremental round, ≤2 queries; final run both cases `gap_calls=2` |
| V4 | Web v0.4 | DONE | `web/**` | compare groups, 反悔代价 links, 10-round Agent + dynamic chips, native text fragment, external real titles; final checks 118/118 + mock 168/0 |
| V5 | QA v0.4 | DONE（QA gate） | `qa/v04/**` | two real cases **202/0**, 322 static / 272 smoke, zero-billable **51/10/168/17 = 246/0**; P0 accepted risk（owner keeps existing key） |
| V6 | Closeout | DONE | `README.md`, `docs/ACCEPTANCE_REPORT.md`, tags | `v0.4.0` tag ships with this docs commit; release note carries the P0 accepted-risk caveat |

## v0.4 acceptance criteria (verified by the final run)

- Clarify: 2–3 domain-specific chip questions; compare asks the A/B trade-off, not “buy or not”; no identity inference.
- Search: correct `decision_mode`; `plan` event exposes options/queries/exclude_noise; 3–8 minimum-cover cards (buy ≤6, compare ≤8); every card has an atomic `evidence_id` + verbatim quote; no review/ad source; no orphan citation.
- Conclusions: every point has `evidence_ids` / `support_reason` / `user_match`; at least one `hit` risk; compare has two option groups and two 反悔代价 groups; no-source cost says “暂未查到公开实例，需自行核实”.
- Verifier: `done.verification` populated; gap search at most one round; `evidence_append` / `regret_append` carry the full refreshed card/point list (`replace:true`), so clients replace the list; non-replace appends merge by `n` (cards) / `id` (points).
- Future-self: free-form, ≤10 rounds, 25–260 chars, 2–3 dynamic chips, citations within card range, no template fallback.
- Reader: quote highlight, 10–24-char native text fragment, external real title, 1440/400.
- Ops: warm cache 0 calls; cancel <2s; 0 console/page errors; no secret leak; `go vet` + `go test -race ./...` green.
- Budget: `qa/v04` default `QA_MAX_NEW=16`; final ledger **11/16**, latency/cards/points are final measured values in `docs/METRICS_REPORT.md` §3.
- **P0 = ACCEPTED RISK / NOT ROTATED（owner 2026-12-06：沿用现有 DeepSeek / 知乎凭据）；`v0.4.0` tag ships with this docs commit. QA verdict: PASS (202/0).** Release note must carry this accepted-risk caveat; QA did not independently verify the credential state.

## v0.4 docs audit（2026-12-06 final sync）

- Final run synced: `202/0`, 11/16 calls, midnight `quota_date` fix, review-safe `zhihu_comment` nuance; the 199/206 run is kept only as pre-fix history.
- Corrected the earlier wrong root causes: the orphan was fixed by the backend full-list `replace:true` refresh (web replaces the list; non-replace appends merge by `n`) — not “frontend rebuilds by `evidence_id`”; the badge count was a harness DOM scope fix (`.regret-point`), not a frontend badge change; max-rounds was a harness regex that required a semicolon.
- Closed: `qa/v04/README.md` / `ASSESSMENT.md` stale 22:40 status; `METRICS_RAW_v04.json` buy `cost_columns` now 3; `static-contract` now 51/0; `readChatGuard` regex; README refresh semantics/CSP wording; `docs/api_contract.md` §11 now carries the final QA PASS / P0-accepted-risk wording; the vacuum P8 guide-body card found by manual review in the pre-fix run led to strengthened guard words and the final run is clean.
- Still open for their owners: `internal/engine/search.go` L69 and `cards.go` L25–26 stale v0.3 comments. P0 is an **accepted risk** (owner keeps the existing DeepSeek / Zhihu key; `.env` unchanged); release note must state it. `v0.4.0` tag ships with this docs commit.

## v0.4 closeout checklist（签收前逐项关闭）

`DONE` only when the current run already has evidence (results JSON / backend archive); failures stay `PENDING`.

| # | 关闭项 | 状态 | 证据 / 剩余动作 |
|---|---|---|---|
| C1 | 两真实用例端到端执行（GPU compare + 真空 buy） | **DONE** | final8 202 checks；`results-final-real-v04.json` |
| C2 | 真实运行 0 失败 | **DONE** | 202 passed / 0 failed / 0 skipped，`status=complete` |
| C3 | review/ad 卡 = 0 | **DONE** | 两用例共 14 张卡中无 `zhihu_argument`/`global` 导购卡；2 张 N 卡 `zhihu_comment` 救援卡 UI 中性标题 |
| C4 | A/N 各 2–3 条后悔点且每条有卡 | **DONE** | A 3 / N 3；卡 A 4 / N 4 |
| C5 | 无孤儿 `evidence_ids` | **DONE** | 0 孤儿；后端 `replace:true` 全量刷新 + Web 整表替换 |
| C6 | hit/avoided/uncertain badge 计数 = 后悔点 | **DONE** | hit 3 / uncertain 3 / avoided 0；harness 作用域 `.regret-point` |
| C7 | web + server 10 轮守卫 | **DONE** | 两侧常量 10；harness 正则已改为 `\s*=\s*(\d+)` |
| C8 | `go vet ./...` + `go test -race ./...` | **DONE（2026-12-06 复跑）** | `go vet` + `go test -race` 通过；11 个产品测试包 + `qa/v03/gotest` 全 ok |
| C9 | 零计费套件全绿 | **DONE** | static 51/0、go-overlay 10/0、browser 168/0、metrics 17/0 = 246/0 |
| C10 | 最终指标占位符替换 | **DONE** | `docs/METRICS_REPORT.md` / `docs/ACCEPTANCE_REPORT.md` 已无 `<FINAL_*>` |
| C11 | 安全 P1 + Q-1 修复 | **DONE** | verifier 注入/grounding、身份/header/QuestionID 已修并有测试；vet/race 2026-12-06 复跑绿 |
| C12 | 安全 P0 凭据处置 | **ACCEPTED RISK（owner keeps existing key）** | owner 于 2026-12-06 决定沿用现有 DeepSeek / 知乎凭据、不轮换，风险由 owner 接受；QA 未独立验证凭据状态；`.env` 未改，PID 67340 使用现有 key 正常服务 |
| C13 | 文档一致性 | **DONE（本轮）** | README、指标、验收、任务板、`qa/v04`、`docs/api_contract.md` §11 同步 |
| C14 | `v0.4.0` tag / 发布 | **DONE** | `v0.4.0` tag 随本次文档提交 |

> 复跑命令见 `docs/METRICS_REPORT.md` v0.4 §7；真实预算默认 `QA_MAX_NEW=16`，final8 实花 11。午夜配额日由 `/healthz.quota_date` 提供，harness 不再按 UTC 取日。v0.3 的 40 次上限已作废。P0 为 owner 接受风险（沿用现有凭据，不轮换）；发布说明必须保留该 caveat。

---

# v0.3.0 Upgrade Board（历史，DONE）

| Task | Owner | Status | Exclusive paths | Acceptance |
|---|---|---|---|---|
| H0 | Orchestrator | DONE | docs/api_contract.md, internal/model/product.go, internal/preprobe | v0.3 contract/types frozen |
| H1 | Evidence Funnel & Hot Pool | DONE | internal/search/**, internal/engine/search.go, cards.go, topic.go, cmd/server/handlers_hot.go | review/ad kicked; comments rescued; numbered sentence AI selection; exactly 3 quote cards; global fallback; 4-category pool; GPU topic gate; late-quote content window |
| H2 | Clarify Preprobe & Sim Rewrite | DONE | internal/engine/clarify.go, simulate.go, preprobe.go; internal/verify/slop.go | ≤1.8s preprobe + cached reuse; domain questions; sim includes answers/regrets/exit; round1/2 question mark; therapist slop blocked |
| H3 | Web v0.3 | DONE | web/app.js, web/styles.css, web/index.html, web/tests/** | 3 quote-only cards; 2-line clamp; text fragment sidecar; reader scroll/highlight flash; 4 categories; 1440/400 |
| H4 | QA v0.3 | DONE | qa/v03/** | unit/browser/metrics; real N卡/A卡 GTA6 + robot vacuum; go vet/race; no secret; final PASS with R-1 |
| H5 | Closeout | DONE | docs/METRICS_REPORT.md, README update | metrics, tag v0.3.0 |

v0.3 acceptance cap: total real Zhihu calls ≤40. Final v0.3 ledger **38/40** (`zhihu_search` 24 + `global_search` 9 + `hot_list` 5); first run 26→34, GPU rerun 34→38. No retries. **These are v0.3 numbers, not v0.4.**

## v0.3 final evidence

- H4 signed `PASS（with documented residual R-1）` in `qa/v03/FINAL_QA.md`.
- Real: GPU/GTA6 3 relevant quote cards (3762ms cold, 40ms warm-done, 14ms cancel), vacuum 3 relevant cards (6384ms cold, 43ms warm, 14ms cancel); 0 review/ad; 0 comment rescue in final cards.
- Residual R-1: archived GPU card 3 quote sits outside old 1600-rune `content_text` prefix and renders via “摘录原句” fallback; `cardContentWindow` fixes future searches, but no budget for a third real run.
- Zero-billable: static-unit 59/59, mock-api 58/58, browser 54/54, late-quote-ui 10/10, metrics 22/22; `go vet` + `go test -race ./...` PASS; web static 277/277 + smoke 174.
- Tag: `v0.3.0` → `c4c9076`.

---

# 历史：v0.1 / v0.2 基线

| Stream | Owner | Status | Exclusive paths | Acceptance |
|---|---|---|---|---|
| F0 | Orchestrator | DONE | `.env*`, `go.mod/sum`, `docs/*`, `internal/model/*`, integration wiring | repo/infra/contract frozen |
| F1 | Backend & Zhihu/OAuth | DONE | `cmd/server/**`, `internal/config/**`, `internal/zhihu/**`, `internal/auth/**`, `internal/quota/**`, `internal/repo/**`, `migrations/**`, `docker-compose.yml` | endpoints, OAuth mock, quota/BYOK, DB schema, SSE |
| F2 | Decision & Simulation Engine | DONE | `internal/engine/**`, `internal/verify/**` | clarify, dual-track search, evidence/regret/exit cost, future-self 3 rounds, anti-slop Go verifier, feedback stats |
| F3 | Web UI | DONE | `web/**` | Claude visual tokens, 1440/400, flow, split pane + sidecar window, citations/copy/stop/BYOK modal |
| F4 | QA & Browser Acceptance | DONE | `qa/**`, `docs/ACCEPTANCE_REPORT.md` | go vet/race, API, OAuth/BYOK, real Chrome E2E, screenshots, ≤40 real Zhihu calls, 0 key leaks |
| F5 | Closeout | DONE | `README.md`, `docs/ACCEPTANCE_REPORT.md`, tags | v0.1 alpha after loop, v0.2 rc1 after QA |

## v0.1/v0.2 milestones

1. `chore: init fanzhesou repo, compose infra and base config`
2. `feat(zhihu): add search, global, hot list, question answers and oauth client`
3. `feat(core): add clarify questions, dual-track search, regret & exit-cost engine and anti-slop verifier`
4. `feat(sim): add 3-round grounded future-self regret simulator`
5. `feat(ledger): add decision archive, real feedback dataset and BYOK quota guard`
6. `feat(web): build Claude-style responsive modular web UI`
7. `test: add unit, race, anti-slop and real browser E2E verification`

Tags: `v0.1.0-alpha` → `bb19083`; `v0.2.0-rc1` → `83fa3f0`.

## Non-negotiables (still active)

- No iframe of Zhihu; use right-side reader + named sidecar `window.open`.
- No fabricated data/statistics; feedback stats from DB only.
- Every generated copy (clarify/regret/反悔代价/sim) passes Prompt + Go anti-slop and the v0.4 two-level verifier.
- No secret in logs/DB/reports/commits; `.env` gitignored.
- No Xiaohongshu-style poster cards; clean structured evidence.

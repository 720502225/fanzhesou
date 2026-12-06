# FanZheSou — Task Board

> **v0.4.0 QA PASS / P0 = ACCEPTED RISK / NOT ROTATED（owner）** — code version `0.4.0`; final two-case real run **202/0**, ledger **11/16**; zero-billable **246/0**. Owner decided on 2026-12-06 to keep the existing DeepSeek / Zhihu credentials and accept the risk. `v0.4.0` tag **已创建**：annotated tag（对象 `020e2f5`）→ commit `4d4d9ba`. Last released gate before this was `v0.3.0` (`c4c9076`, PASS with documented residual R-1).
> Root `D:\projects\fanzhesou`; module `fanzhesou`; branch `master`. Status vocabulary: `DONE` / `IN_PROGRESS` / `未决（OPEN）` / `BLOCKED`.
> **v0.5.0：QA PASS** — 2026-12-06 冷跑：真实两用例 **341/341**、合计新增 **7/12**（compare 196/196、4 新增；buy 138/138、3 新增）。零计费 static **161/0/0**（selftest **71/0**）、browser **329/0**、DOM **14/0**；web **350/0** + **536/0**；Go 12 包 `ok`（backend agent 复核 clean exit）。`v0.5.0` tag **由 parent 在本 docs commit 后创建**。P0 凭据风险仍为 **ACCEPTED RISK / NOT ROTATED**，不是安全 PASS。

## v0.5.0 board（QA PASS；`v0.5.0` tag 由 parent 在本 docs commit 后创建）

| Stream | Owner | Status | Exclusive paths | Acceptance |
|---|---|---|---|---|
| V7 | Docs v0.5（契约 + 最终验收） | DONE | `README.md`, `docs/**` | 已实现契约、最终证据、非阻塞残留、发布清单；v0.5 QA PASS；tag 由 parent 创建；不复用 v0.4 数字 |
| V8 | Sentence split & stance gate | DONE | `internal/search/filter.go`, `internal/engine/generator.go`, `internal/engine/verifier.go`, `internal/engine/search_v04.go`, `internal/engine/semantic_gate.go` | `maxSentenceRunes=500`、只在句末/换行切、>500 fallback；gate 每批 1 次（补搜 gap 批再 1 次）；REGRET/NEGATIVE/REJECT；NEGATIVE 只补缺口；option isolation；fail-closed；无 reranker；`fillMissingPoints` 已删 |
| V9 | Branch API & storage | DONE | `cmd/server/handlers_search.go`, `internal/model/product.go`, `internal/repo/**`, `migrations/schema.sql` | simulate body `branch`；`decision_messages.branch` + `idx_messages_decision_branch`；每 branch 1..10 轮、满 10 轮 409；buy 省略补 `default` / 其它 400；compare 精确 label、缺失/未知 400 `bad_branch`；归档 `sim_messages[].branch`；tabs 由 mode/options 推导 |
| V10 | Web minimal result | DONE | `web/**` | 每选项一张顶部摘要卡、quote-first 卡、分支 tabs、静态 guide texts、结果页无 chips/cost/dataset；澄清问答 chips 保留；1440/400 无溢出 |
| V11 | QA v0.5 | DONE | `qa/v05/**` | zero-billable 161/0（selftest 71/0）+ 329/0 + 14/0；真实 compare 196/196、buy 138/138；两用例 data API 7/12；截图/指标回填 |
| V12 | Closeout | DONE（docs） | `README.md`, `docs/**`, tag | 文档已 QA PASS；仅 `v0.5.0` tag 由 parent 在本 docs commit 后创建；发布说明与验收报告同口径 |

### v0.5 closeout checklist（全部关闭，tag 除外）

| # | 关闭项 | 状态 | 证据 |
|---|---|---|---|
| D1 | v0.5 文档契约（README / api_contract / acceptance / metrics / board） | **DONE** | 已写已实现契约 + 最终证据 + 非阻塞残留 + 发布清单 |
| D2 | 500 rune 切分 + 仅句末/换行切分 + >500 fallback 单测 | **DONE** | `internal/search/filter_v05_test.go`；Go 测试通过 |
| D3 | 一次批量 stance gate（含 option isolation、NEGATIVE 补位顺序） | **DONE** | `internal/engine/semantic_gate.go` + 单测；两用例 `llm_calls=3`、无补搜 |
| D4 | 删除 `fillMissingPoints` 及调用点/测试 | **DONE** | 源码 grep 已无 `fillMissingPoints` |
| D5 | 反悔代价 / 退出成本移出结果链路 | **DONE（残留已披露）** | 结果/生成/核验输出/结果页已移出；legacy cost 代码、澄清兜底/hot hints/社区文案为已披露非阻塞残留 |
| D6 | 反馈统计出结果、反馈不进 prompt | **DONE** | 无 `dataset` 事件/字段；`preprobeFeedback` 返回 nil；社区反馈统计保留；clarify prompt 仍有静态“同主题反馈”标题 |
| D7 | 分支存储迁移与归档读取 | **DONE** | `migrations/schema.sql` + `ensureBranchColumn` / `ensureBranchIndex`；旧行 `default`；归档 `sim_messages[].branch` |
| D8 | simulate 分支契约 | **DONE** | 每 branch 独立 history/round；409 `round_limit` / 400 `bad_round` / 400 `bad_branch`；真实 compare/buy 通过 |
| D9 | Web 最小结果页 | **DONE** | 摘要卡、quote-first、分支 tabs、guide texts、无 chips、无代价面板、无 dataset |
| D10 | 真实用例 A：软件 vs 硬件（compare） | **DONE** | 196/196，4 新增，11.30s，2+2 卡、2+2 点、2 摘要、2 分支；卡数下限每选项 ≥1（本轮 2+2） |
| D11 | 真实用例 B：消费决策（buy_or_not） | **DONE** | 138/138，3 新增，10.56s，3 卡、3 点、1 摘要、单分支 `default` |
| D12 | 两用例 data API 合计 ≤12 | **DONE** | **7/12**；台账 111→118 |
| D13 | 1440/400 截图 | **DONE** | mock + 真实 compare/buy 各 6 张；无横向溢出、0 console/page error |
| D14 | `go vet ./...` + `go test -race ./...` | **DONE** | 12 包 `ok`；backend agent 复核 clean exit |
| D15 | 零计费套件全绿 | **DONE** | static 161/0/0（selftest 71/0）、browser 329/0、DOM 14/0、web 350/0 + 536/0 |
| D16 | 指标回填 | **DONE（口径已披露）** | `docs/METRICS_REPORT.md` v0.5 已回填；cold/warm/cancel 未单列、stance 分布未结构化落盘，作为口径限制披露 |
| D17 | `v0.5.0` tag | **由 parent 在本 docs commit 后创建** | — |

> **结论：v0.5 QA PASS（341/341、7/12）。** 剩余动作只有 `v0.5.0` tag（parent）与发布说明；P0 凭据风险仍为 **ACCEPTED RISK / NOT ROTATED**，不是安全 PASS。

> v0.5 验收口径：真实两用例 data API **≤12**；两用例均真实冷跑；无 reranker；无 `cost_columns` / `dropped_costs`；反馈统计不出现在结果/prompt。

## v0.4.0 streams（已签收，历史）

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

`DONE` only when the current run already has evidence (results JSON / backend archive); failures stay `未决（OPEN）`.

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
- No fabricated data/statistics; feedback stats from DB only. v0.5 起反馈统计不出现在结果页，也不进 search / generation prompt（表 / API / 归档保留）。
- Every generated copy (clarify/regret/summary/sim；v0.5 起不含反悔代价) passes Prompt + Go anti-slop；v0.4 走两级核验，v0.5 使用批量 stance gate + generator + verifier（已 QA PASS）。
- No secret in logs/DB/reports/commits; `.env` gitignored.
- No Xiaohongshu-style poster cards; clean structured evidence.

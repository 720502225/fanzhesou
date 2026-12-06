# FanZheSou 验收报告

## v0.4.0 验收（2026-12-06，QA PASS（202/0）；P0 = ACCEPTED RISK / NOT ROTATED（owner 决定沿用现有凭据）；v0.4.0 tag 随本次文档提交）

- 代码版本：`0.4.0`（后端 `/healthz` 返回值；`v0.4.0` tag 随本次文档提交）。
- 验收状态：**QA PASS（202/0）；P0 = ACCEPTED RISK / NOT ROTATED（owner 2026-12-06 决定沿用现有 DeepSeek / 知乎凭据）；v0.4.0 tag 随本次文档提交**。最终两用例真实运行 **202 passed / 0 failed / 0 skipped**（`status=complete`），台账新增 **11/16**；QA gate 与零计费全绿。真实凭据曾出现在未跟踪 harness transcript 中，owner 选择不轮换并接受该风险；QA 未独立验证凭据状态。发布说明必须保留此接受风险项。
- 最终证据：`qa/v04/evidence/results-final-real-v04.json`、`final-real-v04-final8.log`、`run-all-final.log`、`METRICS_RAW_v04.json`。落盘目录 `qa/v04/evidence/` 含真实 UGC 原文与截图，按 `.gitignore` 有意不入库。
- 上一个已签收版本：`v0.3.0`（tag `c4c9076`，H4 **PASS（with documented residual R-1）**，`qa/v03/FINAL_QA.md`）；v0.2 报告保留在下方历史区。

### 验收证据（QA 实测 + 安全交接记录）

| 项 | 最终结果 | 说明 |
|---|---|---|
| Web 静态契约 | **322 passed / 0 failed** | `node web\tests\check_static.mjs`，2026-12-06 复跑 |
| Web mock 冒烟 | **272 passed / 0 failed** | `node web\tests\smoke.mjs`，2026-12-06 复跑；日志 `web\_evidence\smoke-final.log`（ignored） |
| Go | `go vet ./...` + `go test -race ./...` 通过 | 2026-12-06 复跑；11 个产品测试包 + `qa/v03/gotest` 全 ok |
| v0.4 QA harness | **202 / 202**，新增 11/16 | `qa/v04/tests/final-real-v04.mjs`，final8 |
| v0.4 零计费 | **51 / 10 / 168 / 17 = 246 / 0** | `qa/v04/evidence/run-all-final.log`，`ZERO-BILLABLE QA: PASS` |

### 最终真实运行

| 用例 | 模式 | 卡片 | 后悔点 | 实际新增 | cold / warm / cancel | checks |
|---|---|---:|---:|---:|---|---|
| GPU 二选一 | compare | 8（A 4 / N 4） | 6（A 3 / N 3；hit 3 / uncertain 3） | 6（知乎 5 + 全网 1） | 18760ms / 27ms / 17ms | 118 / 118 |
| 租房养猫扫地机器人 | buy_or_not | 6（知乎 2 + 全网 4） | 3（hit 3） | 5（知乎 4 + 全网 1） | 16765ms / 24ms / 15ms | 78 / 78 |
| **合计** | — | 14 | 9 | **11** | — | **202 / 202** |

- 两用例均 0 review/导购卡、0 孤儿 `evidence_ids`、0 citation mismatch、0 console / page error；warm 与 cancel 均 0 新增。GPU 反悔代价 6 栏（2 组 × 3），扫地机器人 3 栏。
- **review 口径**：GPU 有 2 张 N 卡 `zhihu_comment` 卡，其来源标题本身是导购式提问，但卡片是**评论区救援卡**（quote 取自评论，`source_kind=zhihu_comment`），UI 用中性标题渲染；最终运行没有 `zhihu_argument` / `global` 的测评/导购卡，扫地机器人无导购卡。该口径已在 `no review/ad or buying-guide cards` 检查中通过。
- **午夜配额日修复**：`/healthz` 返回 `quota_date`（服务端本地日），harness 按它取台账日。修复前按 UTC 取日，本地 00:0x 运行时读到前一日计数 0，误报“0 新增”；本次 `date_key=2026-12-06` 与 `health.quota_date` 一致，11 次为真实新增。

### 修复前的 7 项失败（历史，均已修复）

| # | 失败检查 | 次数 | 修正后的根因 | 最终处理 |
|---|---|---:|---|---|
| 1 | `no orphan evidence_ids`（GPU） | 1 | 补搜后最小覆盖集重排卡号；Web 当时按锚点合并旧列表 | 后端以完整列表 `replace:true` 刷新，Web 在 replace 时整表替换；非 replace 的 append 才按 `n` 合并。旧说“前端按 evidence_id 重建”不准确 |
| 2 | `hit / uncertain badges match points` | 3 | harness 的 DOM 计数把反悔代价提示的 badge 算入 | harness 作用域收窄到 `.regret-point`；前端 badge 未改 |
| 3 | `max rounds are 10 in web + server source` | 3 | harness 源正则要求带分号，Go 源码无分号 | harness 正则改为 `const maxSimulationRounds\s*=\s*(\d+)`；前后端均为 10 |

> 共 7 项 = 1 孤儿 + 3 badge + 3 max-rounds。修复前那次 harness **没有报出** review 卡，但人工复核在 vacuum 发现 1 张 P8 导购正文卡；随后补强了导购词/正文守卫，final8 已无 `zhihu_argument` / `global` 导购卡（仅保留允许的 `zhihu_comment` 救援卡）。199/206 为**修复前历史运行**，其 `results-final-real-v04.json` 已被 final8 覆盖，原始日志保留为 `final-real-v04-final.log`；不用于签收。

### 安全审计状态（P0 = ACCEPTED RISK / NOT ROTATED）

| 级别 | 问题 | 状态 / 要求 |
|---|---|---|
| P1 | verifier 注入 / grounding 缺口 | **已修复**；`go vet` + `go test -race` 2026-12-06 复跑通过，并有测试覆盖 |
| Q-1 | 身份 / header / QuestionID | **已修复**；同一测试覆盖请求内单次身份解析（`server_test.go`） |
| P0 | 真实 DeepSeek / 知乎凭据曾出现在未跟踪的 harness transcript 中 | **ACCEPTED RISK / NOT ROTATED**：owner 于 2026-12-06 决定沿用现有凭据、不轮换；风险由 owner 接受。QA 未独立验证凭据状态 |

- **运行现状**：`.env` 保持不变（mtime 2026-12-05 17:28）；当前实例 PID 67340 使用现有 key，`/healthz` 正常（`version=0.4.0`）。
- 本报告不记录任何密钥值；未跟踪 transcript 的清理属可选清理项。
- v0.3 的 secret scan 14/14 只是历史记录，不代表 v0.4。

### 验收门（全部满足；P0 为 owner 接受风险）

| 门 | 状态 | 证据 |
|---|---|---|
| 真实两用例 0 失败 | **满足** | 202/202，`status=complete` |
| review/导购卡 = 0 | **满足** | 两用例共 14 张卡中无 `zhihu_argument` / `global` 导购卡；2 张 N 卡 `zhihu_comment` 救援卡 UI 中性标题 |
| A/N 各 2–3 点且每条有卡 | **满足** | A 3 / N 3；卡 A 4 / N 4 |
| 无孤儿 `evidence_ids` / citation mismatch | **满足** | 0 孤儿；每条 point 与卡 1:1 且只引用本选项卡 |
| 10 轮守卫（web + server） | **满足** | 两侧常量均 10；harness 正则已修 |
| warm / cancel 0 新增、cancel <2s | **满足** | 27 / 24ms（done），17 / 15ms，0 新增 |
| `go vet` + `go test -race` 全绿 | **满足（2026-12-06 复跑）** | `go vet` + `go test -race` 通过；11 个产品测试包 + `qa/v03/gotest` 全 ok |
| 零计费套件全绿 | **满足** | 51 / 10 / 168 / 17 = 246 / 0，`ZERO-BILLABLE QA: PASS` |
| 最终指标填充 | **满足** | `docs/METRICS_REPORT.md` 已无 `<FINAL_*>` |
| 文档一致（CSP / 刷新语义 / 失败状态） | **满足** | README、指标、验收、任务板、qa/v04、api_contract 已同步 |
| **P0 风险处置** | **ACCEPTED RISK / NOT ROTATED（owner）** | owner 2026-12-06 决定沿用现有凭据、不轮换；QA 未独立验证凭据状态 |
| 运行实例 | **正常** | PID 67340 使用现有 key，`/healthz` 200（`version=0.4.0`）；`.env` 未改 |

### 签收结论

| 验收项 | 最终值 |
|---|---|
| 真实用例 1（GPU compare）延迟 / 卡片数 / 后悔点数 | 18760ms（墙钟 18969ms）/ 8（A 4 / N 4）/ 6（A 3 / N 3） |
| 真实用例 2（扫地机器人 buy_or_not）延迟 / 卡片数 / 后悔点数 | 16765ms（墙钟 16923ms）/ 6 / 3 |
| warm / cancel / 调用台账 | 27 / 24ms（done）；17 / 15ms；11/16（知乎 9 + 全网 2） |
| 零计费套件 / web 套件 | 246/0；check_static 322/0、smoke 272/0（2026-12-06 复跑） |
| 安全状态 | **P0 ACCEPTED RISK / NOT ROTATED（owner）**：P1 + Q-1 已修复并覆盖测试；现有 key 继续使用；未独立验证凭据状态 |
| 结论 | **QA PASS（202/0）；P0 ACCEPTED RISK（owner 未轮换）** |
| `v0.4.0` tag | **随本次文档提交**（owner 维护） |

**最终结论：QA PASS（202/0）；P0 = ACCEPTED RISK / NOT ROTATED（owner 决定沿用现有凭据）。** 发布说明必须保留该接受风险项；`v0.4.0` tag 随本次文档提交。

### 文档审计发现（不计入验收，交 owner 处理）

| 位置 | 现象 | 影响 / 状态 |
|---|---|---|
| `internal/engine/search.go` L69 | 注释仍写 “v0.3 strict 3-card funnel” | 仅注释 stale，行为已走 v0.4 funnel |
| `internal/engine/cards.go` L25–26 | 仍保留 v0.3 “最多 3 张 / 引用 1..3”旧 prompt | 仅旧 selection 路径/死代码，v0.4 走 generator + verifier |
| 已关闭：`docs/api_contract.md` §11 | 已同步为 QA PASS（202/202）/ P0 接受风险 / tag 随本次文档提交 | 已关闭 |
| 未跟踪的 harness transcript | 安全审计发现 P0 凭据 | **ACCEPTED RISK（owner）**：2026-12-06 决定沿用现有凭据、不轮换；QA 未独立验证凭据状态 |
| 已关闭：`qa/v04` 文档 22:40 旧状态 | README / ASSESSMENT 已按 final8 刷新 | 已关闭 |
| 已关闭：`buildMetricsRaw` buy `cost_columns=0` | `METRICS_RAW_v04.json` 现为 GPU 6 / vacuum 3 | 已关闭 |
| 已关闭：`readChatGuard` 分号正则 | 已改为 `const maxSimulationRounds\s*=\s*(\d+)` | 已关闭 |
| 已关闭：README 刷新语义 / CSP 误称 | 已改为 `replace:true` 整表刷新 + 真实安全头（**无 CSP**） | 已关闭 |

已关闭的旧审计项（代码已变化）：`handlers_search.go` 的 “3-round” 注释、`fallbackClarifyQuestions` 的旧“退出成本”口径、`finalizeBuild` 先建卡后截点、`web/tests/smoke.mjs` 固定 3 卡断言。

> **本节是 QA PASS；P0 = ACCEPTED RISK / NOT ROTATED。** 文档不记录密钥，也不宣称 QA 验证过凭据状态；owner 于 2026-12-06 决定沿用现有 DeepSeek / 知乎凭据并接受风险，发布说明必须保留此 caveat。`v0.4.0` tag 随本次文档提交。

---

# v0.2.0-rc1 验收报告（历史）

- 验收时间：2026-12-05 18:01–18:12（+08:00）
- 验收对象：`D:\projects\fanzhesou`，分支 `master`；8 个 commit，HEAD `83fa3f0`；归档修复在 `web/app.js`，tag `v0.2.0-rc1` 指向 HEAD
- 运行方式：Windows 11 运行 `bin\fanzhesou.exe`（PID 17576），Docker Desktop 提供 MySQL 8.0 / Redis 7；WSL Ubuntu 交叉编译与 Go 测试
- 真实 Chrome：Chromium 159.0.8154.6（Playwright `chromium-1255`）
- QA 签收：`qa/FINAL_QA.md`，**Verdict: PASS for the v0.2.0-rc1 QA gate. No P0/P1 findings open.**
- 安全签收：`qa/security/FINAL_SECURITY_AUDIT.md`（F6 独立审计），**PASS，无 P0/P1；P2/P3 见第 5A 节**

## v0.2 最终结论（历史）

**PASS。**

真实浏览器完整闭环（澄清 → 双轨反搜 → 证据/后悔点/退出成本 → 3 轮未来自我 → 归档 → 反馈）在后端冻结版本上跑通；E2E 182/182，归档修复复测 19/19，final evidence 14/14，secret scan 14/14，热点 5+3，引用脚注已修复。F4 QA 与 F6 独立安全审计均已签 PASS，无 P0/P1；OAuth 线上未启用、仅 mock 覆盖，属已披露的非阻塞限制。

发布版本：`v0.2.0-rc1`，git tag 已创建并指向 `83fa3f0`；`v0.1.0-alpha` 指向 `bb19083`。交付构建 `/healthz` 的 `version` 为 `0.2.0-rc1`。

---

## 1. 验收环境

| 项 | 实测值 |
|---|---|
| OS | Microsoft Windows 11 家庭版 中文版 |
| Go（WSL） | go1.23.12 linux/amd64 |
| Node（WSL） | v20.20.2 / npm 10.8.2 |
| Chrome | Chromium 159.0.8154.6 |
| MySQL / Redis | `fanzhesou-mysql` / `fanzhesou-redis` healthy；宿主 13306 / 16379 |
| 验收冻结实例 | `bin\fanzhesou.exe`，PID 17576，`127.0.0.1:8080`，18:00:14 启动；F4 证据基于此实例（代码版本 0.1.0-alpha + 归档修复） |
| 交付构建 | 同一 exe 重新构建并重启：PID 33584，18:09:07 启动；`/healthz` 的 `version` 已升为 **0.2.0-rc1**，其余模式不变 |
| Health（当前） | `ok:true`，`storage:mysql`，`cache:redis`，`engine:deepseek`，`oauth_enabled:false`，`zhihu_configured:true`，`deepseek_server_key:true`，`version:0.2.0-rc1`，`go:go1.23.12` |
| 匿名额度 | `GET /quota/me` → `mode:free, remaining:2, limit:2, daily_global_remaining:197`（新匿名 cookie） |

`.env` 存在，`DEEPSEEK_API_KEY` / `ZHIHU_ACCESS_SECRET` 已设置；`ZHIHU_OAUTH_APP_ID` / `ZHIHU_OAUTH_APP_KEY` 为空，OAuth 关闭。本报告不打印任何密钥值。

---

## 2. 十项验收（需求 → 证据 → 判定）

| # | 验收项 | 关键证据 | 判定 |
|---|---|---|---|
| 1 | 首页热点 + 2–3 个澄清问题；知乎 URL 可作为输入 | `e2e-01-home-1440.png`、`e2e-02-clarify-1440.png`；`clarify_questions:2`；final evidence：**5 hot + 3 evergreen**、`degraded:false`、`image_only:0`；`final-home-1440/400.png` | **PASS** |
| 2 | 双轨反向搜索 SSE：3 知乎 + 1–2 全网；6–10 卡；缓存；不编造 | `real-sse-search-1.txt`：`evidence_count:10, zhihu_calls:4, llm_calls:1, cache_hit:false, elapsed_ms:2534`；缓存：`cache_hit:true, zhihu_calls:0, llm_calls:0, elapsed_ms:40`；5 阶段 stage 齐全；`e2e-03/04/05` | **PASS** |
| 3 | 3–4 条后悔点，引用真实 `[n]`；退出成本三项，未证实标“需自行核实” | `real-sse-search-1.txt`：4 条后悔点，引用 `[5]`/`[5,6]`；exit cost 三项 + notes，含“具体维修报价需自行核实”“具体耗时需自行核实”；`e2e-04` | **PASS** |
| 4 | 3 轮未来自我，60–140 字，引用真实卡号；反 AI 味 | `real-sse-sim-1/2/3.txt`：3 轮，111/117/112 字，`citations [5,6]`，`citations_done:true`，`quota_remaining:1`；`real-sse-sim-*` 原始 SSE；`e2e-06/07`；anti-slop 单测通过 | **PASS** |
| 5 | 归档 + 结果（劝退/仍买）；匿名 cookie 隔离 | 归档接口：`result.evidence[10]`、`result.regret_points[4]`、`result.exit_cost`、`sim_messages[6]`；`results-archive-recheck.json` **19/19 PASS**（10 证据 / 4 后悔点 / 3 退出成本 / 6 对话 / 3 future-self / 1,610 字 reader / 400 无溢出）；`archive-fixed-1440.png`、`archive-fixed-reader-1440.png`、`archive-fixed-400.png` | **PASS**（修复后复测） |
| 6 | 真实反馈数据集 + 同主题即时统计 | `GET /feedback?limit=30`：total=3、regret_ratio=1、avg_exit_cost_cny=3133；同主题“扫地机器人”2 行 → 2 / 100% / ¥1,200；MySQL 3 行；归档反馈 `915c3fc0...`，`source:archived`；final-community 1440 | **PASS** |
| 7 | 免费 2 次 / BYOK 无限 / 402 精确文案 / 不重复扣费 / 全局 200 | final evidence：402 文案精确；BYOK 只走 header、0 key in URL/body；E2E 首次搜索 `quota_remaining:1`，缓存复搜仍 1；postfreeze BYOK `remaining:2`、sentinel 日志泄漏 0；`final-byok-1440.png` | **PASS** |
| 8 | 知乎 OAuth：登录/回调/state/大整数 uid/退出；未配置时匿名可用 | `GET /auth/me` → `logged_in:false, oauth_enabled:false`；`/auth/zhihu/login` → 200 未配置 JSON；`/auth/zhihu/callback` → 400 `oauth_disabled`；`internal/auth` httptest mock 通过（`authorization_code` + `code`、大整数 uid、HTTP 200 业务错误、state mismatch、logout、disabled） | **PASS（可选能力；未配置时正确降级）**；真实 OAuth 线上未启用，见第 8 节 |
| 9 | Web UI：1440/400、拆分阅读器、命名 sidecar、无 iframe、BYOK 弹窗 | E2E 13 张（10×1440×900 + 3×400×844）；archive-fixed 4 张；final 5 张；`web/_evidence` 19 张（15×1440 + 4×400）；`iframes/frames=0`；sidecar 2 次、名称 `fanzhesou_zhihu_sidecar`；归档阅读器 sidecar `fanzhesou_source_sidecar`；前端源码无 iframe | **PASS** |
| 10 | 安全隐私 + 可复现构建/测试：0 真实密钥泄漏、`.env` 不入库、key 不落日志、go vet/test/race、Windows exe + compose | `results-secrets.json` **14/14 PASS**；F6 独立审计 **PASS（无 P0/P1）**；`.env` ignored/untracked；health/evidence/logs 无真实密钥；`go vet ./...` 通过；`go test ./...` 11 包通过；`go test -race ./...` 通过（F6/编排在 WSL 复跑，所有包 ok）；Windows exe 由 WSL 交叉编译；MySQL/Redis healthy | **PASS** |

**十项全部 PASS。**

---

## 3. 真实 API 调用台账（Redis 实测）

采集时间：2026-12-05 18:01–18:05（+08:00），key 前缀 `zp:quota:2026-12-05:`，TTL ≈129,244 秒（约 35.9h）。

| API 计数 | 值 |
|---|---|
| `zhihu_search` | 9 |
| `global_search` | 3 |
| `hot_list` | 4 |
| `question_discovery` | 0 |
| `user_data` | 0 |
| **全 data API 合计** | **16 / 40** |
| **窄口径：zhihu_search + hot_list** | **13 / 40** |
| **仅 zhihu_search（F4 FINAL_QA 口径）** | **9 / 40** |

命令：

```powershell
docker exec fanzhesou-redis redis-cli GET zp:quota:2026-12-05:zhihu_search
docker exec fanzhesou-redis redis-cli GET zp:quota:2026-12-05:global_search
docker exec fanzhesou-redis redis-cli GET zp:quota:2026-12-05:hot_list
docker exec fanzhesou-redis redis-cli GET zp:quota:2026-12-05:question_discovery
docker exec fanzhesou-redis redis-cli GET zp:quota:2026-12-05:user_data
```

**口径说明（保留歧义，不混写）**：

- 全 data API（`zhihu_search` + `global_search` + `hot_list`）= **16/40**。
- 站内搜索 + 热点（`zhihu_search` + `hot_list`）= **13/40**。
- F4 `FINAL_QA.md` 写的“Redis daily `zhihu_search` counter is 9/40”只统计 `zhihu_search`，不含 `global_search` / `hot_list`；发布说明必须带口径，不能把 9/40 当成全部真实调用。
- E2E 单次搜索 `done.zhihu_calls=4`（3 站内 + 1 全网），缓存复搜 0；clarify 1 次 LLM；simulate 3 轮 LLM。`budget.zhihu_calls=4` 是该次搜索，不是全 build 台账。

### 延迟

| 场景 | 证据 | 值 |
|---|---|---|
| E2E 首次真实搜索 | `real-sse-search-1.txt` | 2534 ms |
| 手工真实搜索 | `logs/search_sse.txt` | 3826 ms |
| 手工真实搜索 | `logs/search_sse3.txt` | 2916 ms |
| 同决策缓存复搜 | `real-sse-search-cache.txt` | 40 ms（另一次 66 ms） |

验收口径：首次约 **3.0s**（2534–2916ms），较慢一次约 **3.6–3.8s**（3826ms）；缓存 40–66ms。报告以落盘 `elapsed_ms` 为准，不把约数当精确 SLA。

---

## 4. 数据、卡片、模拟与截图

### 4.1 MySQL 实测

```text
decisions: 6 行（4 clarifying、1 searched、1 dissuaded）
decision_messages: 8 行（7ba43aca 6 行、56c0a3fd 2 行）
decision_feedback: 3 行（扫地机器人 ×2、训练营 ×1）
```

归档决策 `7ba43aca-0206-42ad-a2ee-a7da5a8ffdc9`：

- `status/outcome`: `dissuaded` / `dissuaded`
- `result.evidence`: 10 张
- `result.regret_points`: 4 条
- `result.exit_cost`: money / time / effort / notes
- `sim_messages`: 6 条（3 轮 user + 3 轮 assistant）
- 反馈：`915c3fc0-f1d5-4c4f-b498-c2c745d83bc7`（`source:archived`）

### 4.2 反馈统计

```json
{"stats":{"total":3,"regret_ratio":1,"avg_exit_cost_cny":3133}}
```

同主题筛选 `q=扫地机器人`：2 条，UI 显示 `2 / 100% / ¥1,200`。`¥1,200` 是筛选后子集的平均退出成本，不是全库 3 条的 `¥3,133`；final evidence 用未筛选社区页验证了 `3 / 100% / ¥3,133`。

### 4.3 截图（1440 / 400）

| 目录 | 数量与尺寸 | 说明 |
|---|---|---|
| `qa/evidence/e2e-*` | 13 张：10×1440×900，3×400×844 | 真实后端 + 真实 Chrome 全链路 |
| `qa/evidence/archive-fixed-*` | 4 张：2×1440×900，2×400×844 | 归档修复后 fresh profile + 原 cookie 复测 |
| `qa/evidence/final-*` | 5 张：4×1440×900，1×400×844 | final frozen build：home 1440/400、community、citation footer、BYOK |
| `qa/evidence/pf-*` | 7 张：5×1440×900，2×400×844 | postfreeze：home/archive/community/402/BYOK |
| `web/_evidence/*` | 19 张：15×1440×900，4×400×844 | 前端 mock 冒烟 + 2 张只读真实后端渲染 |

---

## 5. 安全与隐私

- **真实密钥泄漏：0。** `results-secrets.json` **14/14 PASS**：tracked files、working tree、`sk-*`、Bearer、health body、qa evidence、logs 全部 0 命中；`.env` 已忽略且未跟踪。
- 扫描只读 `.env` 做比对，不打印值；本报告不含任何 key/secret。
- `X-DeepSeek-Key` 只在请求头使用，读后删除；不写日志 / DB / cookie；BYOK sentinel 日志泄漏 0，响应不回显。
- 无 iframe 嵌入知乎；sidecar `window.open` 命名窗口 + https 白名单；前端动态文本用 `textContent`。
- 匿名 `fzs_uid` HttpOnly + SameSite=Lax；归档按 uid 隔离，跨 uid 404。
- 真实 OAuth 未启用：`oauth_enabled:false`；login 200 未配置 JSON；callback 400 `oauth_disabled`；真实授权/回调/收藏夹未线上验收（见第 8 节）。
- F4 QA 主机没有 Go 工具链，OAuth httptest 未在其主机复跑；编排/ F5 已在 WSL 复跑 `go test ./...` 与 `go test -race ./...`，所有包通过，`internal/auth` 的 mock 覆盖可计入证据（但仍不等于真实 OAuth 验收）。

---

## 5A. F6 独立安全审计（PASS）

- 报告：`qa/security/FINAL_SECURITY_AUDIT.md`；F6 对应用代码只读，写入仅 `qa/security/**`；**0 次计费知乎/DeepSeek 调用**。
- 结论：**PASS，无 P0/P1**。核心控制均有可执行证据：真实密钥 0 泄漏；402 body 精确；免费额度一次扣费/幂等；BYOK 隔离；OAuth-disabled + mock 覆盖；无 iframe/CDN/XSS sink；sidecar 受限命名窗口；Docker 资源/健康约束；台账 **16/40**。
- F6 复跑：`go vet ./...` PASS；`go test -race -count=1 ./...` PASS；`check_static` 226/226；`smoke` 77/77（mock）；复核 `results-e2e-real.json` 182/182、`results-archive-recheck.json` 19/19、`results-secrets.json` 14/14、`results-final-evidence.json` 14/14。
- F6 明确提醒：`results-postfreeze.json` 仍是 77/90（13 条旧失败），**不得引用为 all-pass**；它已被 archive recheck + harness 修正 + final evidence 取代。
- 文件字节数已确认：`qa/security/FINAL_SECURITY_AUDIT.md` 为独立审计原文，F6 签名为 2026-12-05。

### P2 残余（不阻塞发布，但已披露）

| ID | 残余 | 说明 |
|---|---|---|
| Q-1 | **重复 `fzs_uid` cookie / 身份解析两次** | `handleSearch` 先 `currentIdentity`，`getDecision` 又解析一次；无 cookie 的 404 探针出现 2 条 `Set-Cookie: fzs_uid`。潜在身份/计费分裂，但当前正常 clarify→browser 流程只有一个 cookie，无法据此多刷免费搜索。建议 resolve 一次并只下发一个 cookie。 |
| E-1 | **DB/SSE `content_text` 1600 上限不一致** | SSE 证据卡长度最大恰为 1600；`decisions.result_json` 同 10 张卡有 5 张为 1631–1638，超过契约。可能是旧路径/落库时改写；归档页会暴露超限文本。owner 需确认写入路径。 |
| E-2 | **引用脚注为 mock/frozen 验证 + 182/182 是重评分** | citation footer 在 final mock/frozen 14/14 中验证；`182/182` 是原始 177/182 + 5 条 harness 修正的重评分，不是第二次真实计费运行；最终构建后未再跑一次真实 simulate。预算允许时可补 1 次 simulate（不新增知乎搜索）。 |
| S-1/S-2 | 扫描器历史误报 / 本地演示口令 | `results-secrets` 最终 14/14；此前 10/14 为本地 demo MySQL 口令与 `sk-test-*` sentinel 误报；F6 独立扫描 0 真实密钥。`bin/smoke-root/.env` 是空 key 的本地 fixture，`bin/` 已 gitignore，需确保不分发。 |
| P3 | L-1 / Q-2 / U-1 / O-1 | `free_global=3` 与 2 个 charged decision 的孤儿计数（`f1_cleanup.sh` 清理不回收）；global 先于 user 自增的边缘泄漏；无 CSP；OAuth live token 未执行。均为 P3/已知，不阻塞。 |

**F6 签收结论：安全 gate PASS；上述 P2/P3 作为发布说明/后续修复项保留，不影响 v0.2.0-rc1 最终 PASS。**

---

## 6. Git 提交 / 发布历史

| 时间 | commit | 说明 |
|---|---|---|
| 2026-12-05 17:29 | `787c839` | `chore: init fanzhesou repo, compose infra and base config`（初始提交） |
| 2026-12-05 18:00:49 | `5620c0d` | `feat(zhihu): add official API/OAuth clients, infra, quota and product storage` |
| 2026-12-05 18:00:50 | `868619a` | `feat(web): build Claude-style responsive decision workbench and split reader` |
| 2026-12-05 18:00:51 | `bb19083` | `feat(server): wire API, SSE, BYOK quota, static UI and Windows build` |
| 2026-12-05 18:01:00 | `9d211be` | `chore: finalize shared product model and module dependencies` |
| 2026-12-05 18:11:55 | `7310e45` | `fix(web): rehydrate archived evidence/chat/costs and citation footer`（归档修复） |
| 2026-12-05 18:11:56 | `240f664` | `test: add real API/browser E2E, security audit and acceptance evidence` |
| 2026-12-05 18:11:56 | `83fa3f0` | `chore(release): bump backend version to v0.2.0-rc1`（当前 HEAD） |

- 分支：`master`；本报告与 README 的 tag 措辞为最终 docs 修改，提交由编排完成（tag 已指向 `83fa3f0`）。
- 归档修复：`web/app.js`（嵌套 `result.evidence` / `result.regret_points` / `result.exit_cost`、`sim_messages`，`future_self` → assistant），已由 `7310e45` 提交。
- tag：`v0.1.0-alpha` → `bb19083`；`v0.2.0-rc1` → `83fa3f0`（annotated，创建于 18:11:56）。F4 QA gate 与 F6 安全审计均已签。
- `README.md`、`docs/ACCEPTANCE_REPORT.md`、`scripts/` 为交付文档/脚本；`qa/` 为 QA 证据。
- F5 未修改应用代码；应用代码由 F1/F2/F3 负责，归档修复由编排落盘。

---

## 7. E2E / 归档 / final evidence 现状

### 7.1 真实浏览器 E2E

- `results-e2e-real.json`：**182/182 PASS**。
- 原始记录：**177/182**，保留在 `results-e2e-real.original.json`；5 条均为 harness 误判，F4 已修正：
  1. 3 条 `no iframe` 错误期待 `window.frames.length===1`，顶层页实际 `frames=0`；
  2. 反馈 matcher 等错 endpoint（应为 `/decisions/:id/feedback`），DB 行已证明写入；
  3. 社区 2 条断言在 debounce 前读了 3 条初始状态；API 与筛选后 UI 均为 2。
- 原始 E2E 截图仍保留；归档修复后有独立的 archive-fixed 证据，不依赖旧截图。

### 7.2 归档修复复测

- `results-archive-recheck.json`：**19/19 PASS**。
- 10 证据 / 4 后悔点 / 3 退出成本 / 6 对话（3 user + 3 future-self）/ 3 future-self 标签。
- reader 1,610 字 `ContentText`；sidecar 对 global 卡使用 `fanzhesou_source_sidecar`（知乎卡在真实 E2E 已用 `fanzhesou_zhihu_sidecar` 验证）。
- 400px：无横向溢出，reader sheet 400×844，iframes=0。
- 0 console / page / failed request 错误。

### 7.3 final frozen evidence

- `results-final-evidence.json`：**14/14 PASS**。
- hot 5+3、degraded=false；home 免费 2/2、760px、无 iframe、无溢出；400 home 正常；community 3 / 100% / ¥3,133；402 精确文案；BYOK header-only；citation footer 修复；OAuth-disabled live 三路径。

### 7.4 早期 postfreeze

- `results-postfreeze.json` 的 77/90 是归档修复前、且与后端重启重叠的旧 run；F4 `FINAL_QA.md` 已明确该 run 被 final evidence 取代。修复后归档由 19/19 专项复测覆盖，不再作为最终结果。

---

## 8. 非阻塞限制与运营说明

1. **OAuth 线上未启用（非阻塞）**：`.env` 未配置 App ID/Key；真实授权、回调、收藏夹、token 过期未线上验收，只有 mock + disabled 路径。核心匿名闭环完整；配置步骤见 README。发布说明必须保留“OAuth live disabled / mock-only”。
2. **调用预算口径**：全 data API 16/40，窄口径 13/40，仅 `zhihu_search` 9/40；发布说明必须带口径。40 次是验收预算，不是日上限。
3. **归档 cookie 范围（运营说明）**：匿名归档绑定 `fzs_uid` HttpOnly cookie；清浏览器数据/换设备后无法用同一身份读取历史。归档详情返回嵌套 `result` + `sim_messages`，前端已兼容；fresh profile + 原 cookie 的复测已覆盖。
4. **数据不保证**：证据来自公开 UGC，不保证真实、完整、最新；3 条反馈、同主题 2 条，统计不具代表性；没有第三方/官方质检数据。
5. **热榜语义**：5 hot + 3 evergreen，实时热榜 + 决策视角框定，不伪造标题；内容随上游变化，不等于严格“决策型热点”语义。
6. **性能**：首次搜索约 2.5–3.8s，缓存 40–66ms；无 SLA。
7. **本地 demo**：免费额度按 cookie；清 cookie 可重置；MySQL/Redis 为演示容器；Windows 后端 + WSL 仅交叉编译；静态 `web/` 从磁盘读取，移动 exe 需带 `web/`、`migrations/`。
8. **浏览器**：现代 Chrome/Edge；无 JS/旧浏览器不可用；无 CDN/webfont。
9. **F6 P2/P3 残余**：重复 `fzs_uid` cookie（Q-1）、DB/SSE `content_text` 1600 上限不一致（E-1）、引用脚注为 mock/frozen 验证且 182/182 为重评分（E-2）、本地演示口令/扫描器误报（S-1/S-2）、台账孤儿与无 CSP（L-1/Q-2/U-1）以及 OAuth live 未执行（O-1）。均为非阻塞，详见第 5A 节与 F6 报告。

---

## 9. 复验命令

### 9.1 健康 / 额度 / 反馈 / 归档

```powershell
curl.exe -s http://127.0.0.1:8080/healthz
curl.exe -s http://127.0.0.1:8080/api/v1/quota/me
curl.exe -s http://127.0.0.1:8080/api/v1/auth/me
curl.exe -s "http://127.0.0.1:8080/api/v1/feedback?limit=30"
# 归档需对应匿名 uid；QA 决策 7ba43aca 属于 e63f117d-...（完整值见 qa/tests/postfreeze.mjs）
curl.exe -s -H "Cookie: fzs_uid=<QA_UID>" http://127.0.0.1:8080/api/v1/decisions/7ba43aca-0206-42ad-a2ee-a7da5a8ffdc9
```

### 9.2 Redis 台账

```powershell
docker exec fanzhesou-redis redis-cli GET zp:quota:2026-12-05:zhihu_search
docker exec fanzhesou-redis redis-cli GET zp:quota:2026-12-05:global_search
docker exec fanzhesou-redis redis-cli GET zp:quota:2026-12-05:hot_list
docker exec fanzhesou-redis redis-cli GET zp:quota:2026-12-05:question_discovery
docker exec fanzhesou-redis redis-cli GET zp:quota:2026-12-05:user_data
```

### 9.3 MySQL

```powershell
@'
SELECT status, COUNT(*) FROM decisions GROUP BY status;
SELECT COUNT(*) AS messages FROM decision_messages;
SELECT decision_id, COUNT(*) AS rounds FROM decision_messages GROUP BY decision_id;
SELECT COUNT(*) AS feedback_rows FROM decision_feedback;
'@ | docker exec -i fanzhesou-mysql sh -c 'mysql -ufanzhesou -p"$MYSQL_PASSWORD" -D fanzhesou -N'
```

### 9.4 Go / 前端 / QA

```bash
wsl bash -lc "cd /mnt/d/projects/fanzhesou && go vet ./... && go test ./..."
wsl bash -lc "cd /mnt/d/projects/fanzhesou && go test -race ./..."
wsl bash -lc "cd /mnt/d/projects/fanzhesou && bash scripts/dev-wsl.sh all"
```

```powershell
cd D:\projects\fanzhesou
node web\tests\check_static.mjs
node web\tests\smoke.mjs
node qa\tests\secrets.mjs
node qa\tests\api-live.mjs
node qa\tests\e2e-real.mjs
node qa\tests\postfreeze.mjs
node qa\tests\final-evidence.mjs
```

- 前端静态：`check_static.log` 226 passed / 0 failed；`smoke.log` 77 checks passed（mock，无外部请求）。
- 真实 QA 会消耗知乎 / DeepSeek 调用；40 次预算跑前确认 Redis 计数。
- F5 实际执行：health/quota/auth/feedback/归档读取、Redis 计数、MySQL 计数、PNG 尺寸、`go vet`、`go test`、`go test -race`。

---

## 10. 证据索引

| 文件 | 内容 |
|---|---|
| `qa/FINAL_QA.md` | F4 最终 QA 签收：v0.2.0-rc1 PASS，无 P0/P1 |
| `qa/security/FINAL_SECURITY_AUDIT.md` | F6 独立安全审计：PASS，无 P0/P1；P2/P3 见第 5A 节 |
| `qa/evidence/e2e-summary.json` | E2E 摘要：2534ms / 10 cards / 4 calls / 3 sim / 182/182 |
| `qa/evidence/results-e2e-real.json` | 182/182（harness 修正后） |
| `qa/evidence/results-e2e-real.original.json` | 原始 177/182（5 fail，已解释） |
| `qa/evidence/results-archive-recheck.json` | 归档修复 19/19 PASS |
| `qa/evidence/results-final-evidence.json` | final frozen evidence 14/14 PASS |
| `qa/evidence/results-secrets.json` | 密钥扫描 14/14 PASS |
| `qa/evidence/real-sse-search-1.txt` | 真实搜索 SSE（10 cards / 4 calls / 2534ms） |
| `qa/evidence/real-sse-search-cache.txt` | 缓存复搜（40ms / 0 calls） |
| `qa/evidence/real-sse-sim-1/2/3.txt` | 3 轮未来自我 SSE |
| `qa/evidence/e2e-*.png` | 13 张真实 E2E 截图（1440/400） |
| `qa/evidence/archive-fixed-*.png` | 4 张归档修复复测截图（1440/400） |
| `qa/evidence/final-*.png` | 5 张 final frozen 截图（1440/400） |
| `qa/evidence/pf-*.png` | 7 张 postfreeze 截图（1440/400） |
| `web/_evidence/` | 19 张前端 mock + 2 张真实后端只读截图 |

> 本报告所有“PASS”均以落盘证据为准。未使用任何真实密钥；报告本身不含 key/secret。

---

# v0.3.0 Addendum（2026-12-05）

v0.2 验收报告保留在上文；v0.3 的独立 QA 与指标以新文档为准：

- **最终 QA**：`qa/v03/FINAL_QA.md`，H4 签 **PASS（with documented residual R-1）**。
- **指标报告**：`docs/METRICS_REPORT.md`，包含 cold/warm、singleflight、AI-slop、free-2、BYOK、cancel、真实台账。
- **真实台账**：第一次两用例 +8（26→34），GPU 相关性修复后重跑 +4（34→38）；最终 **38/40**（`zhihu_search=24`、`global_search=9`、`hot_list=5`）。无重试，无第 3 次真实运行。
- **P0 历史**：第一次 GPU 返回负债/戒网瘾/闲鱼三张无关卡；`deriveTopic` 修复为 “显卡” 后重跑 3/3 相关，P0 关闭。原始证据保留在 `qa/v03/evidence/p0-firstrun/`。
- **残余 R-1**：真实归档 GPU card 3 的 quote 在旧 1600 字 `content_text` 前缀之外，阅读器走“摘录原句”+闪烁 fallback；`cardContentWindow` 修复后新搜索内联。已归档卡无预算复跑（38→42 会超 40），作为发布说明限制。
- **零计费**：static-unit 59/59、mock-api 58/58、browser 54/54、late-quote-ui 10/10、metrics 22/22；`go vet` + `go test -race ./...` PASS；web static 277/277 + smoke 174；secret scan 14/14。
- **tag**：`v0.3.0` 指向 v0.3 closeout commit（`v0.2.0-rc1` 仍指向 `83fa3f0`）。

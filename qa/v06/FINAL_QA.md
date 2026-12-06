# FanZheSou v0.6.0 最终 QA 签收

> **判定：QA PASS（with P1 content-quality limitations）。** 三个真实用例（真实知乎 + 真实
> DeepSeek）冷跑通过：`results-v06.json` `status=PASS`、`counts = 35 passed / 0 failed /
> 0 pending`，合计 data API **13/16**，三份 trace 的 `stance_gate.missing_count` 与
> `gap_search.gate_stats.missing_count` 均为 **0**。双端二进制来自冻结点 `e3d03c1`，
> `vcs.modified=false`。真实 UI cache probe（真 Chrome、缓存回放）**153/153、0 fail**。
>
> **不写“引文极性已全部验证”，也不写“P0=0 即无任何质量风险”。** 35 条硬门全绿，但存在
> **5 条 P1 语义质量残余**（§8 第 12–16 条：N 卡第 4 卡极性反了、Case1 首卡是条件句、
> Case3 第 4 点是列表碎片、A 卡摘要 overclaim、A 侧召回弱），发布说明必须照写。
>
> **P0 凭据风险原样保留：旧 DeepSeek / 知乎凭据 = ACCEPTED RISK / NOT ROTATED，
> 不是安全 PASS。** 发布说明必须照写。
>
> 口径纪律：v0.5 的 `341/341`、`7/12`、`161/0/0`、`329/0`、`14/0`、`350/0`、`536/0`
> 是 v0.5 证据，不得写成 v0.6；`--self-test` / `--dry-run` / mock 断言只证明 harness
> 会判定，不是产品验收。真实 UGC 引文与摘要原文一律不抄进本文件，只写字段、计数、
> 哈希与结构化指标（原文见 gitignore 的 `qa/v06/evidence/results-v06.json`）。

- 代码版本：`0.6.0`（`/healthz` → `{"version":"0.6.0","storage":"mysql","cache":"redis"}`）
- 版本冻结 commit：`e3d03c1721a079bd96c4d49b10423161a419de89`（短 `e3d03c1`，
  `fix(engine): namespace repair pools and keep first source on duplicate ids`）
- 二进制构建时间（UTC）：linux `2026-12-06T14:20:54Z`、windows `2026-12-06T14:20:57Z`
- QA 执行时间（UTC）：`2026-12-06T14:25:52.464Z` → `2026-12-06T14:26:15.444Z`
- `run_id`：`2026-12-06T14-25-52-464Z`
- 运行环境：Windows + WSL Ubuntu / Go `go1.23.12` / Node ≥20（harness 只依赖 global `fetch`）

---

## 1. 结论区

| 项 | 值 |
|---|---|
| 总体判定 | **QA PASS（with P1 content-quality limitations）** |
| 真实三用例 | **35/35 断言 PASS**（`counts.pass=35 / fail=0 / pending=0`，三用例 `status=PASS`） |
| data API 预算 | **13/16**（`zhihu=10 + global=3`） |
| `stance_gate.missing_count` | **0**（三用例顶层与 `stats` 均为 0） |
| `gap_search.gate_stats.missing_count` | **0**（三用例；本轮 repair 未触发，批次数 0——属“无批次”，不算 repair 已被真实覆盖） |
| 零计费门禁 | Go `vet` 0 问题、`go test -race`：**13 个有测试包 ok、3 个无测试文件、413 个顶层测试（409 PASS + 4 SKIP，0 FAIL）**；前端与 UI 共 **380/0 + 617/0 + 418/0**；matrix **17/17** + security **13/13**；真实 UI cache probe（真 Chrome）**153/153**、`done.zhihu_calls=0` |
| 双端二进制 | linux `d36d566d…f2ffb`（11,157,656 B）、windows `15453194…4bd9a`（11,509,248 B），均 `vcs.modified=false` |
| P0 凭据风险 | **ACCEPTED RISK / NOT ROTATED**（见 §7；不是安全 PASS） |
| P1 质量残余 | **5 条，如实披露**（§8 第 12–16 条）：N 卡第 4 卡极性反了、Case1 首卡是条件句、Case3 第 4 点是列表碎片、A 卡摘要 overclaim、A 侧掉驱动召回弱 |
| 发布建议 | **可发布（附 P1 content-quality limitations）**：功能与契约门禁全绿；UI cache probe 已闭合（缓存回放，新增真实知乎调用 0）；真实调用计费证据仍是 Node 三用例 **13/16** |

签字缺一不可：§2 三用例全 PASS、§3 两个漏判都为 0、§4 预算 ≤16、§5 零计费全绿、
§6 双端 sha256 与 `vcs.modified=false` 已记录、§7 caveat 原样保留。

---

## 2. 三用例证据表

真实运行：`node qa/v06/tests/three-cases.mjs`（3× clarify LLM + 3× search，真实计费）。
每个用例使用全新匿名 `fzs_uid`（免费额度 2 次/身份）。

| # | 用例 | mode | `decision_id` | `status` | 卡 / 点 | 断言（`asserts[]`） |
|---|---|---|---|---|---|---|
| 1 | `su7_buy`（大额 buy） | `buy_or_not` | `31c7f773-347f-4e16-a87d-cc6974dbb181` | **PASS** | 5 / 5（5 篇，每篇 1 张） | 11/11 PASS |
| 2 | `gpu_compare`（compare） | `compare` | `3a166d3a-b626-4472-95ae-91ae04b12c05` | **PASS** | 4 / 4（4 篇，每篇 1 张；**A卡 1 + N卡 3**） | 12/12 PASS |
| 3 | `vacuum_buy`（小额 buy） | `buy_or_not` | `1d6435d6-cd58-4839-9ed8-d0e3ddb7e256` | **PASS** | 5 / 5（5 篇，每篇 1 张） | 11/11 PASS |

**全局汇总字段**

| 字段 | 值 |
|---|---|
| `status` | `PASS` |
| `counts.pass` / `.fail` / `.pending` | `35` / `0` / `0` |
| `run_id` / `started_at` / `finished_at` | `2026-12-06T14-25-52-464Z` / `…14:25:52.464Z` / `…14:26:15.444Z` |
| `health.version` / `.storage` / `.cache` | `0.6.0` / `mysql` / `redis` |
| `cases[].http.clarify.status` / `.search.status` / `.archive.status` | 三用例全部 `200` / `200` / `200` |
| `cases[].http.search.content_type` | `text/event-stream; charset=utf-8`（三例一致） |
| `cases[].http.search.timed_out` | `false`（三例） |

**结果形态（真实值）**

| 字段 | 用例 1 | 用例 2 | 用例 3 |
|---|---|---|---|
| `question_count`（必须 3） | 3 | 3 | 3 |
| `cards` / `points` | 5 / 5 | 4 / 4 | 5 / 5 |
| `distinct_articles` / `per_article` | 5（P1·P6·P10·P11·P12 各 1） | 4（P1·P2·P3·P7 各 1） | 5（P1·P3·P5·P8·P10 各 1） |
| `option_summaries`（compare 每选项一条） | 不适用 | **A卡 66 字 / N卡 73 字**，互不相同 | 不适用 |
| `top_summary` 长度（不复述卡 1） | 104 字 | 104 字 | 137 字 |
| `gap_search_used` | false | false | false |
| `elapsed_ms` / `elapsed_wall_ms` | 8919 / 8997 | 7108 / 7166 | 6532 / 6596 |
| `llm_calls` | 11 | 6 | 8 |
| `trace_file` / `trace_bytes` | `20261206_142601_search_31c7f773-….json` / 239150 | `20261206_142608_search_3a166d3a-….json` / 167937 | `20261206_142615_search_1d6435d6-….json` / 218028 |
| `trace_sha256` | `0556ebd09501d70b8c0894159f844cf56e2e342c21a00d4f9e50ab453e87adff` | `3b8bceb3fe72ed5c575399cdd96d8c4809c5c6e79cfa61431f8a39163828a367` | `e5a650eb9d269a98547b8341b38f2ee71a717b20bee1c8ed9c8c0a1e8d5f3387` |

> 断言 id 覆盖：`question_count`、`question_no_timing`、`planner_negative_terms`、
> `stance_batch_limits`、`stance_missing_zero`、`stance_card_per_article`、
> `top_summary_diverse`、`candidate_order`、`cards_and_points`、`mode_correct`
> （三例），外加 `large_ticket`（用例 1）、`compare_asymmetric` + `option_summaries_distinct`
> （用例 2）、`small_consumer`（用例 3）与全局 `zhihu_budget`。

---

## 3. stance gate 指标（v0.6 核心）

数据源：`logs/traces/yyyyMMdd_HHmmss_search_<decision_id>.json` → `stance_gate`（**首轮池**，并由
harness 投影到 `cases[].trace_summary.stance_*`）与 `gap_search`（compare 的 repair 定向批次）。

| 指标 | 字段 | 判据 | 用例 1 | 用例 2 | 用例 3 |
|---|---|---|---|---|---|
| 批次数 | `stance_gate.stats.batches` / `.batches.length` | 与 trace 一致 | **8** | **4** | **6** |
| 每批句数 | `stance_gate.batches[].sentence_count` | **每批 ≤35** | 32/24/26/25/33/**35**/17/27 | 28/30/31/33 | 34/33/34/**35**/21/29 |
| 每批文章数 | `stance_gate.batches[].article_ids.length` | **每批 ≤3** | 2/3/3/1/1/1/1/1 | 3/3/3/3 | 2/2/2/2/2/2 |
| 每批 picked | `stance_gate.batches[].picked` | 允许空 | 合计 14 | 合计 10 | 合计 20 |
| 截断 | `stance_gate.batches[].truncated` | `true` 必须披露 | 全 `false` | 全 `false` | 全 `false` |
| 重试 | `stance_gate.batches[].attempts` | `2` 必须披露 | 全 `1` | 全 `1` | 全 `1` |
| 已判定 | `stance_gate.stats.judged` | 与可送审句数一致 | **219** | **122** | **186** |
| **漏判（首轮池）** | `stance_gate.missing_count` / `.stats.missing_count` | **必须 0** | **0 / 0** | **0 / 0** | **0 / 0** |
| 保留 | `stance_gate.stats.regret` + `.negative` | 合计 ≤ 成卡上限×篇数 | 5 + 1 | 0 + 6 | 5 + 1 |
| 池子总量 | `atomic_pool.sentences.length`（`raw_count`） | 记录对照 | 271（raw 341） | 148（raw 190） | 225（raw 245） |
| 成卡篇数 | `final_output.cards[].source_key` 去重 | 常规每篇 ≤1 卡 | 5 篇 | 4 篇 | 5 篇 |
| **漏判（repair 定向批次，仅 compare）** | `gap_search.gate_stats.missing_count`；批次 `gap_search.gate_stats.batches`，调用数 `gap_search.focused_gate_calls` | **必须 0** | 0（未触发，`focused_gate_calls=0`、`calls=0`） | 0（未触发，`focused_gate_calls=0`、`calls=0`） | 0（buy 无 repair） |

> `missing_count > 0` ⇒ “完整判定”不成立 ⇒ 本次结论 `FAIL`。本轮三例均为 0。
>
> **口径边界（务必照写，不要扩大成“A8 已覆盖 repair”）**：`stance_gate.missing_count` 只证明
> **首轮池**被完整判定。compare 的覆盖修复（repair）走焦点 gate，**不写入**
> `stance_gate.batches[]` / `stance_gate.stats`；它的批次与漏判只落在
> `gap_search.gate_stats.*`。**本轮 repair 一次都没触发**（三例 `gap_search.calls=0`、
> `focused_gate_calls=0`、`contributed=false`，因为首轮就覆盖了两个选项：A卡 1 + N卡 3），
> 所以 `gap_search.gate_stats.missing_count=0` 是“无批次”的含义，
> **不能**据此宣称“repair 路径已被真实覆盖”——它本轮未被触发，只有单元测试覆盖。
>
> **`judged < 池子总量` 的解释（不是漏判）**：批次规划前会确定性丢弃不可送审句
> （无法归属选项、广告/导购、寒暄等），这些句计入 `rejected` 并在
> `filter_funnel` / `stance_gate.verdicts` 留痕；可送审句全部被判定，故
> `missing_count=0`。三例差值：271−219=52、148−122=26、225−186=39。

---

## 4. 预算台账（data API ≤ 16）

计数口径：`cases[].zhihu_calls`（后端自报 `zhihu_search` 次数，**不含** `global_search`）
＋ trace `raw_retrieval[]` 中 `source=global|github` 的条目；补搜已含在 `zhihu_calls` 内，
**不要**重复计 `source=gap`。

| 用例 | `zhihu_search` | `global_search` | GitHub | 补搜/repair | 小计 |
|---|---:|---:|---:|---:|---:|
| ① 小米SU7（buy） | **3** | **1** | 0（非技术决策） | 0 | **4** |
| ② A卡 vs N卡（compare） | **4** | **1** | 0（compare 不发） | 0（repair 未触发） | **5** |
| ③ 扫地机器人（buy） | **3** | **1** | 0（非技术决策） | 0 | **4** |
| **合计** | **10** | **3** | **0** | **0** | **13 / 16** |

- `budget.data_api_calls = 13`、`budget.zhihu_calls_max = 16`、`budget.status = PASS`。
- 日志行 `zhihu_calls=13/16` 与 `zhihu_calls_breakdown zhihu=10 global=3` 已核对。
- **compare 覆盖失败会 fail-closed（v0.6 新失败模式，必读）**：若一轮 repair 之后仍有选项
  0 张卡，引擎返回 `ErrCompareCoverage`，SSE 只补发一条 `error`（`code=search_failed`、
  `retryable=true`），**不发 `done`、不落库、不产出半截卡片** —— evidence / regret /
  summary 三个事件只在 funnel 成功返回后才发送。本轮 3/3 未触发该路径。
- 该次检索**仍然消耗一次免费额度**：`cmd/server/handlers_search.go` 在检索开始前扣费，并在注释
  里明确写明：免费额度覆盖的是这次检索尝试，而不是引擎结果（原文：free slot covers the
  search attempt, not the engine outcome）。v0.5 不存在这条路径，签发时须与 §8 第 9 条一并
  披露。

---

## 5. 零计费门禁（不花钱，可重复跑）

| # | 门 | 命令 | 判据 | 结果 |
|---|---|---|---|---|
| Z1 | Go 静态 | `go vet ./...`（WSL） | clean exit | **通过：0 问题、exit 0** |
| Z2 | Go 竞态 | `go test -race ./...`（WSL） | 13 个有测试包 ok、0 FAIL | **通过：13 个有测试包 ok、3 个无测试文件、413 个顶层测试（409 PASS + 4 SKIP，0 FAIL）** |
| Z3 | 测试包数与 SKIP | 同上输出 | 记录 `ok` 包数、无测试文件数、SKIP | **13 ok；3 无测试文件；4 SKIP** |
| Z4 | harness 语法 | `node --check qa\v06\tests\three-cases.mjs` | 0 error | **通过** |
| Z5 | harness 自检 | `node qa\v06\tests\three-cases.mjs --self-test` | 5 passed / 0 failed | **5 / 0** |
| Z6 | harness 干跑 | `node qa\v06\tests\three-cases.mjs --dry-run` | 0 次 HTTP | **0 次 HTTP** |
| Z7 | web 静态 | `node web\tests\check_static.mjs` | 全绿 | **380 passed / 0 failed** |
| Z8 | web smoke | `node web\tests\smoke.mjs` | 全绿 | **617 checks passed / 0 failed** |
| Z9 | 零计费 UI | `node qa\v06\browser\browser-v06.mjs` | 全 spec PASS | **418 passed / 0 failed**，0 console/page error、0 外部请求 |
| Z10 | 零计费矩阵 | `powershell -ExecutionPolicy Bypass -File qa\v06\run-all.ps1 -DryRun` | 汇总全绿 | **matrix 17/17**、**security 13/13** |
| Z11 | 真实 UI cache probe（真 Chrome，缓存回放） | Live 侧真实 UI cache probe | 三例全 PASS、`done.zhihu_calls=0` | **153/153 PASS、0 fail**：三例 `done.zhihu_calls=0`、`llm_calls=0`、trace `cache_hit=true`；0 console/page error；0 failed / 0 external request；1440 与 400 零横向溢出；截图 **19 张**在 `qa/v06/evidence/ui-cache/` |
| Z12 | UI cache probe 的计费口径 | 不得计入真实调用预算 | **回放不是新调用**：该 probe 新增真实知乎调用 **0**；正式计费证据仍是 Node 三用例 **13/16** |

浏览器门禁证据：`qa/v06/browser/evidence/results-browser-v06.json`（`checks[].status`、
`counts`、`artifacts[].file`；1440 与 400 两档截图）。判定要点：`zero real /api/v1 HTTP requests`、
`no external network requests`、`no console errors`、`no horizontal overflow`。

---

## 6. 双端二进制与 sha256

产物来自冻结点 `e3d03c1721a079bd96c4d49b10423161a419de89`，`go version -m` 显示
`vcs.modified=false`、`vcs.revision` 等于该 commit。

| 目标 | 产物 | 大小 (bytes) | `file` 类型 | sha256 | provenance |
|---|---|---|---|---|---|
| Linux amd64 | `bin/fanzhesou-linux` | **11,157,656** | `ELF 64-bit LSB executable, x86-64, statically linked, stripped` | **`d36d566d262c3a9cde2ab5be653a6f0f5598c79455ec87e3bedf8b84796f2ffb`** | `go1.23.12`、`-trimpath`、`CGO_ENABLED=0`、`GOOS=linux`、`GOARCH=amd64`、`vcs.revision=e3d03c1…`、`vcs.modified=false` |
| Windows amd64 | `bin/fanzhesou.exe` | **11,509,248** | `PE32+ executable (console) x86-64, 8 sections` | **`15453194c3568199d741ee1270dd38ddd1401273df3ece0634a58d299be4bd9a`** | `go1.23.12`、`-trimpath`、`CGO_ENABLED=0`、`GOOS=windows`、`GOARCH=amd64`、同上 VCS 信息 |

归档：`D:\后端ai工作区\v06-recheck\dist\v0.6.0\`（两份产物 + `SHA256SUMS` +
`buildinfo-{linux,windows}.txt`；`SHA256SUMS` 的 sha256 =
`75b965f8082905a633c73ba35f43dd8e6fd582a084e71eead88a1ea99f41674d`）。

> **基线参考（已被取代，不得写进发布说明）**：`5a927cd` 时期的
> `6f254791…ed666a`（linux）/ `957d2d7b…16e9227`（windows）是 `vcs.modified=true` 的
> 基线产物，仅用于说明构建链路；**不是** v0.6.0 发布产物。
>
> **构建可复现性说明**：本次首次构建产出 `vcs.modified=true`——不是树脏，而是 Go 的
> `buildvcs` 读取了 WSL git 在 `/mnt/d`（DrvFs）上的错误视图（同期 Windows git 视图
> clean，构建前门禁 7/7 PASS 可证）。改用
> `GIT_CONFIG_COUNT=2 / core.checkStat=minimal / core.trustctime=false`
> 注入构建进程环境后重编，即得 `vcs.modified=false`；两次构建字节数一致，仅 VCS 标记不同。

---

## 7. 安全 / P0 caveat（原样保留，不得软化为“安全 PASS”）

| 项 | 状态 | 说明 |
|---|---|---|
| **P0 旧 DeepSeek / 知乎凭据** | **ACCEPTED RISK / NOT ROTATED** | owner 决定沿用现有凭据、不轮换；QA 未独立验证凭据状态。**不是**安全 PASS；发布说明必须原样保留该 caveat。 |
| `.env` 未改动 | 未修改 | 本轮 QA 与构建期间 `.env` 未被写入（值未读、未打印） |
| 密钥泄漏扫描 | **13/13 通过** | 扫描口径：tracked 文件 / 工作树 / 证据目录 / 日志，`sk-*`、Bearer、health body 命中 0；**报告只写命中数，不写内容** |
| BYOK 隔离 | 通过（单测覆盖） | `X-DeepSeek-Key` 只走 header，不落日志、不进 URL/body |
| Cookie 安全属性 | 通过 | `HttpOnly` + `SameSite=Lax`，`Secure` 跟随 `COOKIE_SECURE`（`cmd/server/cookies_test.go`） |
| OAuth 真实登录 | **未启用** | `ZHIHU_OAUTH_APP_ID/KEY` 为空 → 登录按钮 disabled，匿名路径不受影响；真实 OAuth 仅 mock 覆盖，线上未验证 |
| 部署面安全 | **未上线** | nginx 配置已用 nginx 1.24.0 实测通过（`nginx -t`）；无服务器、无域名、无证书 |

---

## 8. 残余风险与已披露限制

1. **SSE 后端 120s 硬上限**：`cmd/server/main.go` 的 `WriteTimeout=120s` 是编译期常量，
   `proxy_read_timeout 300s` 只取消代理侧限制。本轮三例实测 `elapsed_ms` 最大 **8919ms**
   （墙钟 8997ms），**未接近** 120s 上限。
2. **trace 轮转**：`logs/traces/` 只保留最近若干文件，三个用例的 trace 已按 §2 记录
   sha256；签收前必须复制到 `qa/v06/evidence/traces/` 留存。
3. **证据不入库**：`qa/v06/evidence/` 已 gitignore（含真实 UGC 引文），发布附件另行处理，
   禁止 `git add -f`。
4. **预算不可重试**：真实跑一次失败就停下、保留证据、修代码后**整包重跑**；
   `--only` 单用例诊断会花掉该用例预算且预算断言保持 pending。
5. **强判据风险（本轮已通过）**：`question_no_timing` 把任何“为什么”判 FAIL，而代码只拦
   `为什么想`；本轮三例均 0 命中，无需人工裁决。
6. **`compare_asymmetric` 轴表是人工枚举**：本轮 A卡/N卡各命中专属硬伤轴（断言 PASS），
   但换词描述同一硬伤仍可能误判，复核以 evidence 打印的 question/chip 单元为准。
7. **候选排序依赖 trace**：`TRACE_LOG_ENABLED=false` 或 trace 目录不可写会让
   `candidate_order` / planner 断言一起 FAIL；已确认 `.env` 为 `true` 且三份 trace 落盘。
8. **部署未落地**：无服务器、无 DNS、无证书、OAuth AppID/Key 未申请；发布说明不得暗示
   “已上线”。
9. **compare fail-closed 的代价（v0.6 新失败模式）**：v0.5 不会因为对比缺边而失败，v0.6 会在
   repair 之后仍缺边时返回 `search_failed` 并 fail-closed。用户会看到错误提示、**已消耗一次
   免费额度**、且该次检索不落库（无法事后从归档复盘，只能查 trace 与日志）。本轮未触发。
10. **repair 路径本轮未被真实触发**：三例首轮即覆盖（compare 得 A卡 1 + N卡 3），
    `gap_search.calls=0`。该路径只有单元测试覆盖，`ErrCompareCoverage` 的真实 end-to-end
    仍未验证（与 §3 口径边界一致）。
11. **UI cache probe 已闭合，但它是“回放”不是“新调用”**：真 Chrome 三例 **153/153 PASS、
    0 fail**，三例 `done.zhihu_calls=0`、`llm_calls=0`、trace `cache_hit=true`，0 console/page
    error、0 failed / 0 external request，1440/400 零溢出，截图 19 张（`qa/v06/evidence/ui-cache/`）。
    **不得**把它当成“再次真实检索成功”，它验证的是缓存复用路径；正式计费证据仍是 Node 三用例
    **13/16**，新增真实知乎调用 0。

### P1 质量残余（真实内容质量限制，必须披露，不得写成“已解决”）

> 结论仍是 **PASS（with P1 content-quality limitations）**：35 条硬门全绿，但下面 5 条是
> **独立 trace 审计**确认的真实质量限制，发布说明必须列出。**不得**写“引文极性已全部验证”、
> “4 卡齐 = 4 条后悔”、“A 卡驱动风险已由证据覆盖”，也不得把“P0=0”等同于“无任何质量风险”。

12. **P1-1 — Case2 N 侧第 4 张卡极性反了**：第 4 张是 `P7_S1`，整句完整、尾字是“。”，内容是
    **CUDA 优势 / 生态事实**（N 卡的优点），却被判成 `MAJOR_NEG` 并成卡。它**不是**“的截断”，
    而是**极性判断错误**。N 侧真正的强后悔是 #2（`P1` 显存）与 #3（`P3` 爆显存）。A 卡仅 1 张
    （`P2` 路径追踪噪点）。→ “N 卡 3 张”里有 1 张极性反了。
13. **P1-2 — Case1 首卡是条件句**：`P6_S2` 是条件式表达，**不含“小米 / SU7 / 车”等实体**，
    尾部是“。。。”，并非实际后悔经历；最强后悔在 `P1`。→ “首卡 = 最强后悔”不成立。
14. **P1-3 — Case3 第 4 点是列表碎片**：`P1` 以“•”列表符号开头、句末无标点（尾字“胃”），
    是从列表项里切出来的碎片，作为“后悔点”不完整。
15. **P1-4 — Case2 A 卡 option summary overclaim**：A 卡摘要写“长期用户自述掉驱动”，但
    **池内 A 卡 0 条掉驱动句**；A 卡实际成卡句是**路径追踪噪点**（`P2`）。属摘要过度声称，
    **不得**在 docs 写“A 卡驱动风险已由证据覆盖”。
16. **P1-5 — Case2 A 侧召回弱**：A 卡最终**仅 1 卡 1 点**（N 卡 3 卡 3 点），掉驱动候选被
    教程 / 错误标题归属挤掉，两侧覆盖**不对称**。→ 建议 v0.6.x 改进 A 侧掉驱动召回与标题归属。

---

## 9. 复现命令（在 `D:\projects\fanzhesou` 执行）

```powershell
# 0) 零计费：静态 + 竞态（WSL）
wsl -e bash -lc "cd /mnt/d/projects/fanzhesou && go vet ./... && go test -race ./..."

# 1) 零计费：harness 自身
node --check qa\v06\tests\three-cases.mjs
node qa\v06\tests\three-cases.mjs --self-test
node qa\v06\tests\three-cases.mjs --dry-run

# 2) 零计费：前端与 UI
node web\tests\check_static.mjs
node web\tests\smoke.mjs
node qa\v06\browser\browser-v06.mjs

# 3) 真实三用例（计费，≤16 次 data API）—— 一次跑完，不要 --only
node qa\v06\tests\three-cases.mjs

# 4) 或一键（Go vet + go test -race + node --check + 三用例 + 汇总表）
powershell -ExecutionPolicy Bypass -File qa\v06\run-all.ps1 -Billable
```

```bash
# 5) trace 留存 + 哈希复核（WSL）
cd /mnt/d/projects/fanzhesou
ls -l logs/traces/*_search_*.json
sha256sum logs/traces/20261206_142601_search_31c7f773-347f-4e16-a87d-cc6974dbb181.json
sha256sum logs/traces/20261206_142608_search_3a166d3a-b626-4472-95ae-91ae04b12c05.json
sha256sum logs/traces/20261206_142615_search_1d6435d6-cd58-4839-9ed8-d0e3ddb7e256.json
```

```powershell
# 6) 双端构建与验证（冻结后执行，见 v06-recheck/freeze-build.md）
#    go version -m bin/fanzhesou-linux | grep vcs   -> vcs.modified=false
```

---

## 10. 证据索引

| 文件 | 内容 | 是否入库 | 状态 |
|---|---|---|---|
| `qa/v06/evidence/results-v06.json` | 断言明细、`budget`、`cases[].trace_sha256` | 否（gitignore） | **已生成**：`run_id=2026-12-06T14-25-52-464Z`、`status=PASS` |
| `qa/v06/evidence/results-v06.log` | 人类可读日志（含 `zhihu_calls=13/16`） | 否 | 已生成 |
| `qa/v06/evidence/run-all-v06.log` | 历史 dry-run 日志（非本轮 Billable 证据） | 否 | 已存在 |
| `qa/v06/evidence/zero-cost-matrix.json` / `.log` | 零计费矩阵结果（17/17 + security 13/13） | 否 | 已生成 |
| `qa/v06/evidence/traces/*_search_*.json` | 三份 search trace（已从 `logs/traces/` 复制） | 否 | **已归档 3/3**，sha256 与 §2 一致 |
| `qa/v06/evidence/ui-cache-probe.json` | 真实 UI cache probe 结果（3 例、153/153、0 fail、`aborted=null`、`done.zhihu_calls=0`） | 否 | **已生成** |
| `qa/v06/evidence/ui-cache/` | UI cache probe 截图（19 张） | 否 | **已生成** |
| `qa/v06/browser/evidence/results-browser-v06.json` | 零计费 UI 断言（`checks[]`，418/0） | 否 | 已生成 |
| `qa/v06/browser/evidence/*.png` | 1440 / 400 截图 | 否 | 已生成 |
| `qa/v06/README.md` | harness 说明与判据表 | 是 | 已有 |
| `docs/ACCEPTANCE_REPORT.md` §v0.6 | A1–A18 / G1–G8 回填 | 是 | **已回填** |
| `docs/METRICS_REPORT.md` §v0.6 | 台账 / stance / 摘要 / 延迟指标回填 | 是 | **已回填** |
| `deploy/DEPLOY.md` | 单机部署（含 10 分钟 runbook、nginx SSE） | 是 | 已更新 |

> **取数校验（本轮已通过）**：`results-v06.json` 是本轮真跑（`status=PASS`、
> `counts.fail=0`、`run_id` 与 `finished_at` 均晚于冻结点 commit 时间
> `2026-12-06T14:19:21Z`）。13:12 的 FAIL 旧产物已被覆盖，不存在误用。

---

## 11. 签发前回填 checklist

- [x] §1 全部字段已替换，结论与 §2–§7 一致。
- [x] §2 三行用例全部 `PASS`，`counts.fail=0`、`counts.pending=0`。
- [x] §3 两个漏判都为 **0**：`stance_gate.missing_count`（首轮池）**与**
      `gap_search.gate_stats.missing_count`（compare repair 定向批次，本轮未触发）；
      且全文没有把后者写成“A8 已覆盖 repair”。
- [x] 回填取数前已校验 `results-v06.json` 是**本轮真跑**（`status=PASS`、`counts.fail=0`、
      `run_id`/`finished_at` 匹配），不是 13:12 的 FAIL 旧产物。
- [x] §4 `budget.data_api_calls = 13 ≤ 16`，日志有 `13/16` 与 breakdown 行。
- [x] §5 Z1–Z10 全部真实执行并有输出；Z11–Z12 UI cache probe 已闭合（真 Chrome **153/153**、`done.zhihu_calls=0`、回放不加真实调用）。
- [x] §8 第 12–16 条 P1 质量残余已如实披露（含 N 卡极性反了、Case1 条件句、Case3 列表碎片、
      A 卡摘要 overclaim、A 侧召回弱），且没有把“4 卡齐”“A 卡驱动已覆盖”“极性已全部验证”写成结论。
- [x] §6 双端 sha256 / 大小 / `file` 类型 / `vcs.modified=false` 已记录。
- [x] §7 P0 caveat 原样保留：**ACCEPTED RISK / NOT ROTATED**，未写成安全 PASS。
- [x] §8 十六条逐条表态（11 条残余风险 + 5 条 P1；含 120s 上限实测最大 8997ms、repair 未触发、UI probe 已闭合（153/153、0 新增调用））。
- [x] §10 证据文件路径已核对；`qa/v06/evidence/` 仍被 gitignore。
- [x] 全文无 v0.5 / v0.4 数字冒充 v0.6；无预填 PASS；无真实 UGC 引文。
- [ ] `v0.6.0` tag：由 parent 在最终 docs commit 之后创建（annotated），本文件不代替该动作。

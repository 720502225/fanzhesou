# FanZheSou v0.6.0 最终 QA 签收（骨架 — 全部真实数字待证据回填）

> **状态：`PENDING-EVIDENCE`（不可签收、不可打 tag、不可发布）。**
> 本文件是 v0.6.0 的最终签收骨架：结构、判据、字段名、复现命令、证据索引都已固定，
> **但没有任何真实结果被预填**。文中每一处 `PENDING-EVIDENCE` 都必须在真实运行后
> 由 `qa/v06/evidence/results-v06.json` 与三份 search trace 里的真实值替换；
> 替换前**不得**出现任何 `PASS`。
>
> 口径纪律（违反即视为伪造证据）：
> 1. v0.5 的 `341/341`、`7/12`、`161/0/0`、`329/0`、`14/0`、`350/0`、`536/0`
>    是 **v0.5 证据**，不得写成 v0.6；v0.4 及更早同理。
> 2. `--self-test` / `--dry-run` / mock 后端上的断言通过，只能证明 harness 会判定，
>    **不是** v0.6 产品验收。
> 3. 真实 UGC 引文、正文、候选标题**一律不抄进本文件**；本文件只写字段名、计数、
>    哈希与结构化指标（需要原文时链接到 gitignore 的证据文件）。
> 4. 每条 `PASS` 必须能在 §10 证据索引里指到具体文件 + 具体字段。
>
> 占位符统计（供回填归零核对）：当前全文有 **125 处占位符、分布在 78 行**；回填后必须
> 归零（§11 末条为自检项）。占位符只出现在“值”的位置（表格单元格 / 列表值），
> **不出现在代码块、命令、标题或 URL 中**，因此可以逐处直接替换为真实值。
> （第 3 章 repair 行按 2 个用例计占位符，buy 用例该格固定写 `n/a`，不占位符。）

- 代码版本：`0.6.0`（`/healthz` → `{"version":"0.6.0"}`）
- 版本冻结 commit：`PENDING-EVIDENCE`（后端 clean 后的 HEAD 短 sha）
- 二进制构建时间（UTC）：`PENDING-EVIDENCE`
- QA 执行时间（本地 +08:00）：`PENDING-EVIDENCE`
- 运行环境：Windows + WSL Ubuntu / Go `PENDING-EVIDENCE` / Node `PENDING-EVIDENCE`

---

## 1. 结论区（签发时填写）

| 项 | 值 |
|---|---|
| 总体判定 | `PENDING-EVIDENCE`（只能是 `PASS` / `FAIL` / `BLOCKED`，现在不许填） |
| 真实三用例 | `PENDING-EVIDENCE`（如 `<passed>/<total> asserts`，`counts.fail=0`） |
| data API 预算 | `PENDING-EVIDENCE`（形如 `<n>/16`，来自 `budget.data_api_calls`） |
| `stance_gate.missing_count` | `PENDING-EVIDENCE`（**必须为 0**，运行值为 0 才允许填 0） |
| 零计费门禁 | `PENDING-EVIDENCE` |
| 双端二进制 | `PENDING-EVIDENCE`（Linux + Windows 各自的 sha256，见 §6） |
| P0 凭据风险 | **ACCEPTED RISK / NOT ROTATED**（见 §7，此处不是安全 PASS） |
| 发布建议 | `PENDING-EVIDENCE`（`可发布` / `不可发布`，附一句理由） |

**签字缺一不可**：§2 表格三行全绿、§3 的 `missing_count = 0`、§4 预算 ≤16、
§5 零计费全绿、§6 双端 sha256 已记录且 `vcs.modified=false`、§7 caveat 原样保留。
缺任一项 → 结论只能是 `FAIL` 或 `BLOCKED`。

---

## 2. 三用例证据表

真实运行：`node qa/v06/tests/three-cases.mjs`（会花钱：3× clarify LLM + 3× search）。
每个用例必须使用**全新匿名 `fzs_uid`**（免费额度 2 次/身份）。

| # | 用例 | 期望 mode | `decision_id` | `status` | 断言（`asserts[]`，全部需 PASS） | 证据文件 |
|---|---|---|---|---|---|---|
| 1 | `su7_buy`（大额 buy） | `buy_or_not` | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | `question_count`、`question_no_timing`、`large_ticket`、`planner_negative_terms`、`stance_batch_limits`、`stance_missing_zero`、`stance_card_per_article`、`top_summary_diverse`、`candidate_order`、`cards_and_points`、`mode_correct` = `PENDING-EVIDENCE` | `cases[0]` |
| 2 | `gpu_compare`（compare） | `compare` | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | 同上 + `compare_asymmetric`、`option_summaries_distinct` = `PENDING-EVIDENCE` | `cases[1]` |
| 3 | `vacuum_buy`（小额 buy） | `buy_or_not` | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | 同上 + `small_consumer` = `PENDING-EVIDENCE` | `cases[2]` |

**全局汇总字段**

| 字段 | 含义 | 值 |
|---|---|---|
| `status` | 整包判定（`PASS` 才允许签收） | `PENDING-EVIDENCE` |
| `counts.pass` / `counts.fail` / `counts.pending` | 断言计数（`fail=0`、`pending=0`） | `PENDING-EVIDENCE` |
| `run_id` / `started_at` / `finished_at` | 本次运行标识与时间戳 | `PENDING-EVIDENCE` |
| `health.version` / `.storage` / `.cache` | 必须 `0.6.0` / `mysql` / `redis` | `PENDING-EVIDENCE` |
| `cases[].http.clarify.status` / `.search.status` / `.archive.status` | 三处 HTTP 都要 200 | `PENDING-EVIDENCE` |
| `cases[].http.search.content_type` | 必须 `text/event-stream; charset=utf-8` | `PENDING-EVIDENCE` |
| `cases[].http.search.timed_out` | 必须 `false` | `PENDING-EVIDENCE` |

**结果形态字段**（每个用例各一行，用于证明 v0.6 的四项修复）

| 字段 | 三用例值 |
|---|---|
| `cases[].question_count`（必须 3） | `PENDING-EVIDENCE` |
| `cases[].cards` / `.points` | `PENDING-EVIDENCE` |
| `cases[].distinct_articles` / `.per_article` | `PENDING-EVIDENCE` |
| `cases[].option_summaries[]`（compare 每选项一条、互不相同） | `PENDING-EVIDENCE` |
| `cases[].top_summary`（签发时只贴长度/是否复述卡 1，原文见证据文件） | `PENDING-EVIDENCE` |
| `cases[].gap_search_used` | `PENDING-EVIDENCE` |
| `cases[].elapsed_ms` / `.elapsed_wall_ms` | `PENDING-EVIDENCE` |
| `cases[].llm_calls` | `PENDING-EVIDENCE` |
| `cases[].trace_file` / `.trace_sha256` / `.trace_bytes` | `PENDING-EVIDENCE` |

---

## 3. stance gate 指标（v0.6 核心）

数据源：`logs/traces/<UTC>_search_<decision_id>.json` → `stance_gate`（**首轮池**，并由
harness 投影到 `cases[].trace_summary.stance_*`）与 `gap_search`（compare 的 repair 定向批次）。

| 指标 | 字段 | 判据 | 用例 1 | 用例 2 | 用例 3 |
|---|---|---|---|---|---|
| 批次数 | `stance_gate.stats.batches` / `.batches.length` | 与 trace 一致 | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` |
| 每批句数 | `stance_gate.batches[].sentence_count` | **每批 ≤35** | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` |
| 每批文章数 | `stance_gate.batches[].article_ids.length` | **每批 ≤3** | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` |
| 每批 picked | `stance_gate.batches[].picked` | 允许空 | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` |
| 截断 | `stance_gate.batches[].truncated` | `true` 必须披露 | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` |
| 重试 | `stance_gate.batches[].attempts` | `2` 必须披露 | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` |
| 已判定 | `stance_gate.stats.judged` | 与池子总量可比 | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` |
| **漏判（首轮池）** | `stance_gate.missing_count` / `.stats.missing_count` | **必须 0**（顶层与 stats 都是） | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` |
| 保留 | `stance_gate.stats.regret` + `.negative` | 合计 ≤ 成卡上限×篇数 | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` |
| 池子总量 | `atomic_pool.sentences.length` | 记录 v0.5 的 197/154 对照 | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` |
| 成卡篇数 | `final_output.cards[].source_key` 去重 | 常规每篇 ≤1 卡 | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` |
| **漏判（repair 定向批次，仅 compare）** | `gap_search.gate_stats.missing_count`；批次 `gap_search.gate_stats.batches`，调用数 `gap_search.focused_gate_calls` | **必须 0** | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | `n/a`（buy 无 repair） |

> `missing_count > 0` ⇒ “完整判定”不成立 ⇒ 本次结论 `FAIL`，不得用“结果看着还行”放过。
>
> **口径边界（务必照写，不要扩大成“A8 已覆盖 repair”）**：`stance_gate.missing_count` 只证明
> **首轮池**被完整判定。compare 的覆盖修复（repair）走焦点 gate，**不写入**
> `stance_gate.batches[]` / `stance_gate.stats`；它的批次与漏判只落在
> `gap_search.gate_stats.*`（`batches` / `judged` / `picked` / `regret` / `negative` /
> `rejected` / `missing_count`），并在 `gap_search.focused_gate_calls`、
> `gap_search.missing_sides`、`gap_search.coverage_after`、`gap_search.skipped`、
> `gap_search.calls`、`gap_search.contributed` 留下可核对证据。
> 因此回填时**两个 0 都要贴**：`stance_gate.missing_count = 0`（首轮）**与**
> `gap_search.gate_stats.missing_count = 0`（repair）；只贴前者不构成“repair 没有漏判”的证据。
> 当前实现下 repair 只从**已判定**句子成卡、且缺边时 fail-closed，所以漏判不会产出假卡，
> 但 trace 口径必须如实披露。

---

## 4. 预算台账（data API ≤ 16）

计数口径：`cases[].zhihu_calls`（后端自报 `zhihu_search` 次数，**不含** `global_search`）
＋ trace `raw_retrieval[]` 中 `source=global|github` 的条目；补搜已在 `zhihu_calls` 内，
**不要**重复计 `source=gap`。

| 用例 | `zhihu_search` | `global_search` | GitHub | 补搜 | 小计 |
|---|---:|---:|---:|---:|---:|
| ① 小米SU7（buy） | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | `0`（非技术决策） | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` |
| ② A卡 vs N卡（compare） | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | `0`（compare 不发） | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` |
| ③ 扫地机器人（buy） | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | `0`（非技术决策） | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` |
| **合计** | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | `PENDING-EVIDENCE` | **`PENDING-EVIDENCE` / 16** |

- `budget.data_api_calls` ≤ 16（`budget.zhihu_calls_max = 16`）；`budget.status` = `PENDING-EVIDENCE`。
- 日志必须出现 `zhihu_calls=<n>/16` 与 `zhihu_calls_breakdown zhihu=<a> global=<b>`。
- 超预算即 `FAIL`；`--only` 诊断跑会让预算断言保持 `PENDING`，不能用来签收。
- **compare 覆盖失败会 fail-closed（新失败模式，必读）**：若一轮 repair 之后仍有选项 0 张卡，
  引擎返回 `ErrCompareCoverage`，SSE 只补发一条 `error`（`code=search_failed`、`retryable=true`），
  **不发 `done`、不落库、不产出半截卡片** —— evidence / regret / summary 三个事件只在
  funnel 成功返回后才发送，所以客户端不会先看到单边卡片再报错。
- 该次检索**仍然消耗一次免费额度**：`cmd/server/handlers_search.go` 在检索开始前扣费，并在注释里
  明确写明：免费额度覆盖的是这次检索尝试，而不是引擎结果（原文：free slot covers the search
  attempt, not the engine outcome）。v0.5 不存在这条路径，它是 v0.6 新增的已知失败模式，
  签发时须与 §8 第 9 条一并披露。

---

## 5. 零计费门禁（不花钱，可重复跑；仍须真实执行并记录输出）

| # | 门 | 命令 | 判据 | 结果 |
|---|---|---|---|---|
| Z1 | Go 静态 | `go vet ./...`（WSL） | clean exit（无输出/0） | `PENDING-EVIDENCE` |
| Z2 | Go 竞态 | `go test -race ./...`（WSL） | 全部 `ok`，无 `FAIL` | `PENDING-EVIDENCE` |
| Z3 | 测试包数 | 同上输出 | 汇总 `ok` 包数量 | `PENDING-EVIDENCE` |
| Z4 | harness 语法 | `node --check qa\v06\tests\three-cases.mjs` | 0 error | `PENDING-EVIDENCE` |
| Z5 | harness 自检 | `node qa\v06\tests\three-cases.mjs --self-test` | `5 passed / 0 failed`（3 应 PASS + 2 应 FAIL） | `PENDING-EVIDENCE` |
| Z6 | harness 干跑 | `node qa\v06\tests\three-cases.mjs --dry-run` | 0 次 HTTP | `PENDING-EVIDENCE` |
| Z7 | web 静态 | `node web\tests\check_static.mjs` | `<n> passed / 0 failed` | `PENDING-EVIDENCE` |
| Z8 | web smoke | `node web\tests\smoke.mjs` | `<n> checks passed / 0 failed` | `PENDING-EVIDENCE` |
| Z9 | 零计费 UI | `node qa\v06\browser\browser-v06.mjs` | 全 spec PASS，0 console/page error，0 外部请求 | `PENDING-EVIDENCE` |
| Z10 | 零计费矩阵 | `powershell -ExecutionPolicy Bypass -File qa\v06\run-all.ps1 -DryRun` | 汇总行全绿，无计费调用 | `PENDING-EVIDENCE` |

浏览器门禁证据：`qa/v06/browser/evidence/results-browser-v06.json`
（`specs[].status` / `.label` / `.detail`、`artifacts[].file` / `.note`；
截图 1440 与 400 两档）。判定要点：`zero real /api/v1 HTTP requests`、
`no external network requests`、`no console errors`、`no horizontal overflow`。

---

## 6. 双端二进制与 sha256

**所有产物都必须来自冻结 commit**，验证 `go version -m` 的 `vcs.modified=false`；
`vcs.modified=true` 的产物**不得**写进发布说明。

| 目标 | 产物 | 大小 (bytes) | `file` 类型 | sha256 | `go version -m` |
|---|---|---|---|---|---|
| Linux amd64 | `bin/fanzhesou-linux`（冻结版） | `PENDING-EVIDENCE` | 期望 `ELF 64-bit LSB executable, x86-64, statically linked, stripped` | `PENDING-EVIDENCE` | `vcs.revision`=`PENDING-EVIDENCE`，`vcs.modified`=`false`，`go1.x`=`PENDING-EVIDENCE` |
| Windows amd64 | `bin/fanzhesou.exe`（冻结版） | `PENDING-EVIDENCE` | 期望 `PE32+ executable (console) x86-64` | `PENDING-EVIDENCE` | 同上 |

**基线参考（不冻结、不得写进发布说明，仅用于说明“构建链路可用”）**

| 产物 | 大小 (bytes) | sha256 | 说明 |
|---|---|---|---|
| `bin/fanzhesou-linux`（基线） | `11059352` | `6f254791310957cfb9e0eaa22c26f1b048839fdb655ee3d1f94a03a689ed666a` | 2026-12-06T13:23:58Z 构建，`vcs.revision=5a927cd`、**`vcs.modified=true`**、`vcs.time=2026-12-06T12:44:26Z` |
| `bin/fanzhesou.exe`（基线） | `11408384` | `957d2d7b0da2ec8d891cf1225a93d77ca6856089cbcbcea0e0771b22116e9227` | 同上；EOL 之后树已变更，这**不是** v0.6.0 发布产物 |

> 说明：Git Bash/WSL 下用 `sha256sum`，PowerShell 下用
> `(Get-FileHash -Algorithm SHA256 <path>).Hash.ToLower()`；两者必须一致。

---

## 7. 安全 / P0 caveat（原样保留，不得软化为“安全 PASS”）

| 项 | 状态 | 说明 |
|---|---|---|
| **P0 旧 DeepSeek / 知乎凭据** | **ACCEPTED RISK / NOT ROTATED** | owner 决定沿用现有凭据、不轮换；QA 未独立验证凭据状态。**不是**安全 PASS；发布说明必须原样保留该 caveat。 |
| `.env` 未改动 | `PENDING-EVIDENCE`（记录 mtime 与“未修改”结论，不记录值） | 本轮 QA 期间 `.env` 不得被写入 |
| 密钥泄漏扫描 | `PENDING-EVIDENCE` | 扫描口径：tracked 文件 / 工作树 / 证据目录 / 日志，`sk-*`、Bearer、health body 命中数必须为 0；**报告只写命中数，不写命中内容** |
| BYOK 隔离 | `PENDING-EVIDENCE` | `X-DeepSeek-Key` 只走 header，不落日志、不进 URL/body |
| Cookie 安全属性 | `PENDING-EVIDENCE` | `HttpOnly` + `SameSite=Lax`，`Secure` 跟随 `COOKIE_SECURE`（`cmd/server/cookies_test.go`） |
| OAuth 真实登录 | `PENDING-EVIDENCE`（若未配置则明确写“未启用，仅 mock 覆盖”） | `ZHIHU_OAUTH_APP_ID/KEY` 当前为空时登录按钮为 disabled，匿名路径不受影响 |
| 部署面安全 | `PENDING-EVIDENCE` | nginx 配置已用 nginx 1.24.0 实测通过；HTTPS/证书/域名尚未在真实主机验证 |

---

## 8. 残余风险与已披露限制（签发时必须逐条表态）

1. **SSE 后端 120s 硬上限**：`cmd/server/main.go` 的 `WriteTimeout=120s` 是编译期常量，
   `proxy_read_timeout 300s` 只取消代理侧限制；单次运行超过 2 分钟会被后端截断。
   签发时须写清本次三用例实测最长 `elapsed_ms`（`PENDING-EVIDENCE`）以及是否触发该上限。
2. **trace 轮转**：`logs/traces/` 只保留最近若干文件，三个用例的 trace 必须复制到
   `qa/v06/evidence/traces/` 留存，否则事后无法复核 `stance_gate`。
3. **证据不入库**：`qa/v06/evidence/` 已 gitignore（含真实 UGC 引文），发布附件另行处理，
   禁止 `git add -f`。
4. **预算不可重试**：真实跑一次失败就停下、保留证据、修代码后**整包重跑**；
   `--only` 单用例诊断会花掉该用例预算且预算断言保持 `PENDING`。
5. **强判据风险（须如实记录）**：`question_no_timing` 把任何“为什么”判 FAIL，
   而代码只拦 `为什么想` —— 若因此 FAIL，须贴三题原文判断是“标准比代码严”还是真实回归。
6. **`compare_asymmetric` 轴表是人工枚举**：模型换词描述同一硬伤可能误判，
   须以 evidence 打印的全部 question/chip 单元为准。
7. **候选排序依赖 trace**：`TRACE_LOG_ENABLED=false` 或 trace 目录不可写会让
   `candidate_order` / planner 断言一起 FAIL；真实跑前确认 `.env` 里为 `true`。
8. **部署未落地**：无服务器、无 DNS、无证书、OAuth AppID/Key 未申请；发布说明不得
   暗示“已上线”。
9. **compare fail-closed 的代价（v0.6 新失败模式）**：v0.5 不会因为对比缺边而失败，v0.6 会在
   repair 之后仍缺边时返回 `search_failed` 并 fail-closed。用户会看到错误提示、**已消耗一次
   免费额度**、且该次检索不落库（无法事后从归档复盘，只能查 trace 与日志）。签发时必须把这条
   写进“已知限制”，口径与 §4 保持一致；若产品后续决定退额度，属下一次迭代，不在 v0.6。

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
sha256sum logs/traces/<UTC>_search_<decision_id>.json   # 与 cases[].trace_sha256 比对
```

```powershell
# 6) 双端构建与验证（冻结后执行，见 v06-recheck/freeze-build.md）
#    go version -m bin/fanzhesou-linux | grep vcs   -> vcs.modified=false
```

---

## 10. 证据索引

| 文件 | 内容 | 是否入库 | 状态 |
|---|---|---|---|
| `qa/v06/evidence/results-v06.json` | 断言明细、`budget`、`cases[].trace_sha256` | 否（gitignore） | `PENDING-EVIDENCE` |
| `qa/v06/evidence/results-v06.log` | 人类可读日志（含 `zhihu_calls=<n>/16`） | 否 | `PENDING-EVIDENCE` |
| `qa/v06/evidence/run-all-v06.log` | `run-all.ps1 -Billable` 汇总日志 | 否 | `PENDING-EVIDENCE` |
| `qa/v06/evidence/zero-cost-matrix.json` / `.log` | 零计费矩阵结果 | 否 | `PENDING-EVIDENCE` |
| `qa/v06/evidence/traces/*_search_*.json` | 三份 search trace（从 `logs/traces/` 复制） | 否 | `PENDING-EVIDENCE` |
| `qa/v06/browser/evidence/results-browser-v06.json` | 零计费 UI 断言（`specs[]`） | 否 | `PENDING-EVIDENCE` |
| `qa/v06/browser/evidence/*.png` | 1440 / 400 截图 | 否 | `PENDING-EVIDENCE` |
| `qa/v06/README.md` | harness 说明与判据表 | 是 | 已有 |
| `docs/ACCEPTANCE_REPORT.md` §v0.6 | A1–A18 / G1–G8 回填 | 是 | `PENDING-EVIDENCE` |
| `docs/METRICS_REPORT.md` §v0.6 | 台账 / stance / 摘要 / 延迟指标回填 | 是 | `PENDING-EVIDENCE` |
| `deploy/DEPLOY.md` | 单机部署（含 10 分钟 runbook、nginx SSE） | 是 | 已更新 |

> **⚠️ 取数前置校验（2026-12-06 现状）**：磁盘上的 `qa/v06/evidence/results-v06.json` 目前是
> **13:12 那次 FAIL 运行**的旧产物（`status=FAIL`、`counts.fail=1`），**不是**验收证据；真实
> 三用例会在签收前覆盖它。
> 回填前必须校验三件事再取数：`status === "PASS"`、`counts.fail === 0`、
> `run_id` / `finished_at` 与本轮真实执行时间一致。三项任一不满足 ⇒ **不得**把任何数字写进
> 本文件、`docs/ACCEPTANCE_REPORT.md` 或 `docs/METRICS_REPORT.md`。
> 可选清理（推荐，由 Live 执行）：先把旧产物改名留档为
> `qa/v06/evidence/results-v06-1312-fail.json.bak`（该目录已被 gitignore，改名不影响入库、
> 不产生 git 变更），避免回填时误读失败运行。

---

## 11. 签发前回填 checklist（逐条勾选，任何一条未勾即不可签收）

- [ ] §1 全部 `PENDING-EVIDENCE` 已替换，且结论与 §2–§7 一致。
- [ ] §2 三行用例全部 `PASS`，`counts.fail=0`、`counts.pending=0`。
- [ ] §3 两个漏判都为 **0**：`stance_gate.missing_count`（首轮池）**与**
      `gap_search.gate_stats.missing_count`（compare repair 定向批次）；且全文没有把后者
      写成“A8 已覆盖 repair”。
- [ ] 回填取数前已校验 `results-v06.json` 是**本轮真跑**（`status=PASS`、`counts.fail=0`、
      `run_id`/`finished_at` 匹配），不是 13:12 的 FAIL 旧产物。
- [ ] §4 `budget.data_api_calls ≤ 16`，日志有 `<n>/16` 与 breakdown 行。
- [ ] §5 Z1–Z10 全部真实执行并有输出。
- [ ] §6 双端 sha256 / 大小 / `file` 类型 / `vcs.modified=false` 已记录。
- [ ] §7 P0 caveat 原样保留：**ACCEPTED RISK / NOT ROTATED**，未写成安全 PASS。
- [ ] §8 九条残余风险逐条表态（含 120s 上限的实测数据、compare fail-closed 的额度代价）。
- [ ] §10 证据文件全部存在且路径可点开；`qa/v06/evidence/` 仍被 gitignore。
- [ ] 全文无 v0.5 / v0.4 数字冒充 v0.6；无预填 PASS 残留；无真实 UGC 引文。

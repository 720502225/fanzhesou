# 反着搜 / FanZheSou

> 买之前，先看看别人怎么后悔。把知乎上的真实踩坑原帖，变成一次决策前的后悔预演。

FanZheSou 是一个面向消费、技术选型、求职转行、读研和城市定居等决定的 Web 应用。它不做种草总结，而是先判断这是“买不买”还是“二选一”，再问 2–3 个极速分流问题，然后双轨反搜：知乎找主观体验与暗坑，全网找参数、折价和政策。最后，你可以和“6 个月后已经后悔的自己”自由聊最多 10 轮，再决定劝退还是建档。

> **v0.6.0 状态：QA PASS（2026-12-06 冷跑三用例 35/35 断言、合计 data API 13/16）。** 冻结点 `e3d03c1721a079bd96c4d49b10423161a419de89`（短 `e3d03c1`）；`results-v06.json` `status=PASS`、`counts = 35 / 0 / 0`；三份 trace 的 `stance_gate.missing_count` 与 `gap_search.gate_stats.missing_count` 均为 **0**；零计费门禁 `go test -race`：**13 个有测试包 ok、3 个无测试文件、413 个顶层测试（409 PASS + 4 SKIP，0 FAIL）**、前端与 UI **380/0 + 617/0 + 418/0**、matrix **17/17** + security **13/13**、真实 UI cache probe（真 Chrome）**153/153**。双端二进制：linux `d36d566d…f2ffb`（11,157,656 B）、windows `15453194…4bd9a`（11,509,248 B），均 `vcs.modified=false`。**P0（旧 DeepSeek / 知乎凭据）= ACCEPTED RISK / NOT ROTATED，不是安全 PASS。** 真实内容质量有 5 条已披露的 P1 残余（见 `qa/v06/FINAL_QA.md` §8 第 12–16 条：N 卡第 4 卡极性反了、Case1 首卡条件句、Case3 第 4 点列表碎片、A 卡摘要 overclaim、A 侧召回弱），发布说明必须照写。annotated `v0.6.0` 已创建，指向最终 docs commit。下方 v0.5 的 QA PASS 快照仍是上一个已签收版本。

> **v0.5.0 状态：QA PASS（2026-12-06 冷跑两用例 341/341、合计新增 7/12）。** 后端 `/healthz` 报 `0.5.0`；compare 与 buy 均为真实冷跑：compare 196/196、4 新增、4 卡（2+2）、4 点（2+2）、2 摘要、2 分支；buy 138/138、3 新增、3 卡、3 点、1 摘要、单分支 `default`。零计费 static 161/0/0、selftest 71/0、browser 329/0、DOM self-test 14/0；web `check_static` 350/0、`smoke` 536/0。`v0.5.0` tag 由 parent 在本 docs commit 后创建。v0.4.0 已签收：annotated tag `v0.4.0`（tag 对象 `020e2f5`）→ commit `4d4d9ba`。下方 v0.4 章节只作历史记录；`202/0`、`246/0`、`322/272`、`11/16`、`18760ms` 等数字只属于 v0.4，不得当作 v0.5 证据。

v0.4 把证据链路从“固定 3 张单句卡”升级为**规划 → 原子句池 → 最小覆盖卡 → 两级核验**：LLM QueryPlanner 先判定 `buy_or_not` / `compare`、拆选项、排除偏题噪声；所有候选先切成一池可精确引用的原子句（`P1_S2` / `P1_C1`），生成器只能引用池内 ID，Go 先做确定性一级过滤，再做一次语义二级核验；结论不足时最多补搜 1 轮（≤2 条查询），补搜后以完整列表 `replace:true` 刷新最终卡片/点列表，卡号可能重排，客户端收到 replace 时整表替换。卡片目标 3–8 张（买不买 ≤6、二选一 ≤8），每张都有 `evidence_id` / `source_id` / `option`；每条后悔点都指回原句，反悔代价有公开来源时同样挂原句，没有来源的栏目明确标“暂未查到公开实例，需自行核实”。

- 当前版本：`v0.6.1`（成本与文案收口，**已封版**；上一签收版本 `v0.6.0` @ commit `e3d03c1721a079bd96c4d49b10423161a419de89`）
- **v0.6.0：QA PASS**（三个真实用例 **35/35** 断言、合计 **13/16** 次 data API；`status=PASS`、`counts.fail=0`；annotated `v0.6.0` 已创建，指向最终 docs commit）。验收明细见 `docs/ACCEPTANCE_REPORT.md` v0.6.0 段与 `qa/v06/FINAL_QA.md`、指标见 `docs/METRICS_REPORT.md` v0.6.0 段、发布清单 `docs/RELEASE_CHECKLIST_v0.6.md`、harness 说明 `qa/v06/README.md`、部署 `deploy/DEPLOY.md`
- **v0.5.0：QA PASS**（2026-12-06 冷跑两用例 341/341、合计新增 7/12）；`v0.5.0` tag **由 parent 在本 docs commit 后创建**；契约见下文与 `docs/api_contract.md` §v0.5，证据见 `docs/ACCEPTANCE_REPORT.md` v0.5 章节
- v0.5 最终证据：compare **196/196**（真实冷跑，4 新增，4 卡 2+2、4 点 2+2、2 摘要、2 分支）；buy **138/138**（真实冷跑，3 新增，3 卡、3 点、1 摘要、单分支 `default`）；合计 **341/341**、**7/12**。零计费 static **161/0/0**、selftest **71/0**、browser **329/0**、DOM **14/0**；web 350/0、smoke 536/0
- 上一个已签收版本：`v0.4.0`（annotated tag `v0.4.0`（tag 对象 `020e2f5`）→ commit `4d4d9ba`；**QA PASS（202/0）；P0 = ACCEPTED RISK / NOT ROTATED**，owner 2026-12-06 决定沿用现有 DeepSeek / 知乎凭据）
- v0.4 最终真实运行（历史，只用于 v0.4）：两用例 **202 passed / 0 failed**，台账 **11/16**（知乎 9 + 全网 2）；GPU cold 18760ms、warm 27ms、cancel 17ms；扫地机器人 cold 16765ms、warm 24ms、cancel 15ms（详见 `docs/METRICS_REPORT.md` v0.4 §3）
- 更早：`v0.3.0`（tag → `c4c9076`，H4 **PASS（with documented residual R-1）**，`qa/v03/FINAL_QA.md`）；v0.3 指标见 `docs/METRICS_REPORT.md`
- tag 历史：`v0.1.0-alpha` → `bb19083`；`v0.2.0-rc1` → `83fa3f0`；`v0.3.0` → `c4c9076`；`v0.4.0` → `4d4d9ba`；`v0.5.0` **由 parent 在本 docs commit 后创建**
- 验收证据与风险披露：`docs/ACCEPTANCE_REPORT.md`（v0.4 **QA PASS（202/0）/ P0 ACCEPTED RISK（未轮换）**；v0.5 **QA PASS（341/341、7/12）**）、`qa/v04/`、`qa/v05/`；发布清单见 `docs/RELEASE_CHECKLIST_v0.5.md`

## v0.6.0（QA PASS）：分批 stance gate、GAR 澄清、综合摘要、候选排序

> **状态：QA PASS。** 三个真实用例（① `我要买一个最新款的小米SU7，怎么说`（buy_or_not，大额）
> ② `我买显卡a卡还是n卡`（compare）③ `我要不要买一个扫地机器人`（buy_or_not，小额））于
> 2026-12-06 冷跑通过：`results-v06.json` `status=PASS`、`counts = 35 / 0 / 0`，合计 data API
> **13/16**（zhihu=10 + global=3）；三份 trace 的 `stance_gate.missing_count` 与
> `gap_search.gate_stats.missing_count` 均为 **0**；每批 ≤3 篇 / ≤35 句、每篇 ≤1 卡。
> 冻结点 `e3d03c1`，双端二进制 `vcs.modified=false`（sha256 见下方状态行与
> `qa/v06/FINAL_QA.md` §6）。验收明细见 `docs/ACCEPTANCE_REPORT.md` v0.6.0 段，
> 发布步骤见 `docs/RELEASE_CHECKLIST_v0.6.md`，harness 见 `qa/v06/README.md`。
> **P0（旧 DeepSeek / 知乎凭据）= ACCEPTED RISK / NOT ROTATED，不是安全 PASS。**

### 1. 变更清单（契约 vs v0.5 历史）

| # | 主题 | v0.6 已实现契约 | v0.5（历史） | 验收判据（真实跑回填） |
|---|---|---|---|---|
| S1 | stance gate 分批 | 每次 DeepSeek 调用只装 **2–3 篇文章、≤35 句**，最多 **4 批并发**；模型只返回 `{"picked":[{"id":"P6_S2","stance":"REGRET 或 MAJOR_NEG","option":"A卡"}]}`（不再要 `REJECT` 行与 reason）；合并时 **REGRET 文章优先**、保留 5–6 篇不同文章、打乱、**每篇最多 1 张卡**（存活文章 <3 篇时允许 2 张）；`missing_count` 必须为 0；旧版 `NEGATIVE/REJECT` 归一化，不写进 prompt | 整池一次调用（197 / 154 句撞 `max_tokens`，只判 52 / 48 句），三分类 + reason | trace `stance_gate.batches[].sentence_count ≤35`、`.article_ids.length ≤3`、`stance_gate.missing_count = 0`、每篇卡数 ≤1 |
| S2 | Clarify 重写 | 移除知乎 `clarifyPreprobe`：Clarify 不再碰知乎，Search 也不再跳过 planner 的第一条查询。一次 LLM 产出 **3 个 GAR 问题**：`buy_or_not` 只问“买不买/能否承受核心硬伤”，**绝不问**“什么时候买/等新款/买哪款”；大额消费必须问**财务能力 + 品类硬约束**（电车充电/私桩/车位/空间）；小额消费问**闲置/维护成本**；职业/学业问**三年底线**；compare 三问落在 A/B 不对称轴 | 3 题 + 知乎 preprobe 盲搜；题面会滑向“什么时候买/等新款/买哪款” | 用例 ① 财务能力 + 品类约束各 ≥1 题；用例 ② A卡/N卡各命中专属硬伤轴；用例 ③ 闲置/维护命中；三题都不含四个禁用词 |
| S3 | planner 负面词 | 用澄清答案构造精准负面词（没私桩→充电、要分期→月供、常坐人→后排…），剥掉 `避坑/踩坑/攻略/实录/值得买`，优先 `后悔/劝退/吃灰/闲置/返厂/退货/换回/吐槽`；compare 每个选项至少 1 条带 `换回 另一边` 的不对称查询 | 同样的词表存在，但 Clarify preprobe 会把 planner 第一条查询替换成检索结果 | trace `planner.plan.buy_queries` / `options[].queries` / `global_query`：后悔类 ≥1、攻略类 = 0 |
| S4 | 顶部摘要 | 摘要必须综合**多篇、至少两个角度**，不得复述卡 1、不得退回 `buildSearchSummary` 模板（v0.5 缺陷原文是 `选A卡最可能后悔：使用代价`）；**compare 每个选项各一条摘要**；verifier 只核事实/数字/引用/AI 味，不改写摘要 | 摘要可能复用模板、与卡 1 高度重复 | `result.summary` 非空、≠ 卡 1 的 summary/title、不匹配 `选…最可能后悔：`；`option_regrets[].summary` 覆盖每个选项且互不相同 |
| S5 | 候选排序 | 原生 **Answer > Article/专栏 > `zhihu_comment`**；救回的评论**不再继承**被排除软文的赞数（`votes=0`），也不按赞数排序；`RescueComments` 丢掉表情/寒暄/纯提问垃圾（`[感谢][红心]`、`推荐哪种？`、`@知乎直答`）；`IsReviewOrAd` 增补 `资深体验官/行业首创/硬核的工程学解法/优选之作/全能旗舰/搭载了` 与多机型推荐清单 | 救回评论沿用软文赞数、排序可反超原生回答；广告漏判 | trace `filter_funnel.surviving_candidates` rank 单调不减（0→1→2）、`zhihu_comment` 的 `votes` 全 0、global 在 zhihu 之后 |
| S6 | 发布附加项 | 首访欢迎弹窗（OAuth 启用/禁用标签、DeepSeek Key 密码框存 localStorage、游客 CTA `暂不配置，先免费体验 2 次 →`、每个浏览器会话一次、topbar 可重开）；OAuth state/session cookie `SameSite=Lax` + `COOKIE_SECURE`（true/false）；Linux 二进制 `bin/fanzhesou-linux`；`.env.example` 全量注释；`deploy/nginx.conf.example`（`proxy_buffering off; proxy_read_timeout 300s;`）与 `deploy/DEPLOY.md`；**无独立 reranker** | v0.5 无欢迎弹窗、无线程 cookie 文档、无部署包 | `cmd/server/cookies_test.go`（`go test -race ./...`）；`node qa\v06\browser\browser-v06.mjs`（mock）；部署文档人工通读 |

### 2. 验收状态（2026-12-06 冷跑）

| 门 | 判据 | 状态 |
|---|---|---|
| harness 自检 | `node --check`、`--self-test` 5/0、`--dry-run` 0 次 HTTP | **通过（5/0、0 HTTP；只证明 harness 会判定）** |
| Go 静态与竞态 | `go vet ./...` + `go test -race ./...` clean exit（WSL） | **PASS**：vet 0 问题；`-race`：13 个有测试包 ok、3 个无测试文件、413 个顶层测试（409 PASS + 4 SKIP，0 FAIL） |
| 三个真实用例 | `qa/v06/evidence/results-v06.json` `status=PASS`、`counts.fail=0` | **PASS**：35/35 断言，`counts = 35 / 0 / 0` |
| 调用预算 | 合计 data API **≤16**（基础 13；最坏 +2 补搜 +1 GitHub） | **PASS**：13/16（zhihu=10 + global=3，无补搜） |
| stance gate | 每批 ≤3 篇 / ≤35 句；`missing_count = 0`；每篇 ≤1 卡 | **PASS**：批数 8/4/6，单批最大 35 句 / 3 篇，`missing_count=0`（三例），每篇 1 卡 |
| 摘要 / 候选排序 | 摘要不复述卡 1、无模板；compare 每选项一条摘要；候选 Answer>Article>评论、评论 votes=0 | **PASS**：摘要 104/104/137 字且不复述卡 1；A卡 66 字 / N卡 73 字互不相同；rank 单调、评论 votes=0 |
| 零成本前端 | `node web\tests\check_static.mjs` 380/0、`node web\tests\smoke.mjs` 617/0（mock） | **PASS**：380/0 + 617/0 |
| UI 回归 | `node qa\v06\browser\browser-v06.mjs`（mock，无外部调用；欢迎弹窗/摘要/移动端宽度） | **PASS**：418/0，0 console/page error、0 外部请求 |
| 零计费矩阵 / 安全扫描 | `run-all.ps1 -DryRun`；secret scan | **PASS**：matrix 17/17、security 13/13 |
| UI cache probe（真实 Chrome，缓存回放） | 三例缓存复用：`done.zhihu_calls=0`、`llm_calls=0`、trace `cache_hit=true` | **PASS**：**153/153、0 fail**；1440/400 零溢出、截图 19 张；新增真实知乎调用 **0**（不计入 13/16 预算） |
| P1 质量残余（真实内容质量） | N 卡第 4 卡极性反了 / Case1 首卡条件句 / Case3 第 4 点列表碎片 / A 卡摘要 overclaim / A 侧召回弱 | **已披露 5 条**，见 `qa/v06/FINAL_QA.md` §8 第 12–16 条；不阻断 35 条硬门签收，不得美化 |
| `v0.6.0` tag | annotated `v0.6.0` 已创建，指向最终 docs commit | **已创建**（tag 不在本 commit 创建） |

### 3. 复跑与证据

```powershell
# 零计费：自检 + 计划（0 次 HTTP）
node qa\v06\tests\three-cases.mjs --self-test
node qa\v06\tests\three-cases.mjs --dry-run

# 真实三用例（计费，≤16 次 data API；每个用例独立匿名身份）
node qa\v06\tests\three-cases.mjs
# 一键：go vet + go test -race + node --check + 三用例 + 汇总表（计费）
powershell -ExecutionPolicy Bypass -File qa\v06\run-all.ps1 -Billable
```

证据：`qa/v06/evidence/results-v06.json` + `results-v06.log`（已 gitignore）；
每次 search 的 trace 在 `logs/traces/*_search_<decision_id>.json`，sha256 记入结果 JSON，
**已归档到 `qa/v06/evidence/traces/`（3/3 sha 一致）**；真实 UI cache probe 的结果 JSON 在
`qa/v06/evidence/ui-cache-probe.json`（3 例、153/153、`done.zhihu_calls=0`），截图 19 张在
`qa/v06/evidence/ui-cache/`。真实内容质量的 **5 条** P1 残余见
`qa/v06/FINAL_QA.md` §8 第 12–16 条，**不要美化**；v0.5 数字不得当作 v0.6 结果。

## v0.6.1（成本与文案收口；搜索链路未变）

> **状态：QA 门禁全绿；annotated `v0.6.1` 指向本 docs commit。** v0.6.1 只做两件事：把站方知乎调用额度提到正式值、
> 给 BYOK / clarify 加每日限额，并同步所有"无限使用"的旧文案。**规划 / 检索 / 分批 stance gate /
> 摘要 / 候选排序与 v0.6.0 相同**，没有改搜索链路。
>
> - **站方知乎额度**（匿名与登录都消耗，登录**不**切个人凭证）：
>   `ZHIHU_MAX_CALLS=5000`、`GLOBAL_MAX_CALLS=5000`、`HOT_LIST_MAX_CALLS=100`、
>   `QUESTION_MAX_CALLS=100`、`USER_DATA_MAX_CALLS=10000`。
> - **BYOK 只替换 DeepSeek 模型调用**，不增加检索额度：`BYOK_DAILY_SEARCH_LIMIT=25`（每身份/UTC 日）、
>   `BYOK_DAILY_IP_LIMIT=50`（每 IP/UTC 日）；`CLARIFY_DAILY_IP_LIMIT=50`（每 IP/UTC 日），三者硬上限都是 **1000**。
> - **超限时的 HTTP 语义**：BYOK / clarify 超限 → **429**，code 分别为 `byok_daily_limit` /
>   `byok_ip_limit` / `clarify_daily_limit`，文案形如「今日 … 次数已达上限（N 次/…，UTC 日），请明日 00:00 UTC 后再试」；
>   **免费额度耗尽才是 402** `free_quota_exceeded`。
> - **登录态**：搜索/检索**始终使用站方 access secret**，登录不会切换成个人知乎凭证；登录 token 只用于
>   收藏夹等个性化数据（`matchCollections`）。
> - **免费额度不变**：`FREE_DECISION_QUOTA=2`、`DAILY_FREE_GLOBAL_CAP=200`。
> - **基线仍以 v0.6.0 的验收为准**：三用例 **35/35** 断言、**13/16** data API
>   （`run_id=2026-12-06T14-25-52-464Z`）。**v0.6.1 未重跑真实三用例**（是否重跑由 Live 决定），
>   因此不重新定义这些数字。
> - **零计费与门禁计数（v0.6.1，QA 最终矩阵）**：`go test -race` **16 个测试包（13 ok + 3 无测试文件）**、
>   **419 个顶层测试（415 PASS + 4 SKIP），0 FAIL**（backend freeze 早先快照为 415，be23/e914 已核对；**4 个 SKIP 是 MySQL/Redis 集成测试，外部服务未配置**，不得写成"16 包全部测试均 PASS"）；
>   QA matrix **24/24**、security **13/13**；`check_static` **382/0**、`smoke` **618/0**、`browser-v06.mjs` **420/0**；
>   真 Chrome UI **54/54**。旧值 380/0、617/0、418/0 只属于 v0.6.0。
> - **`/healthz` / `config.String()` 暴露的 8 个限额值**：5000 / 5000 / 100 / 100 / 10000（站方知乎）与 25 / 50 / 50（BYOK 身份、BYOK IP、clarify IP）。
> - **P0（旧 DeepSeek / 知乎凭据）= ACCEPTED RISK / NOT ROTATED，不是安全 PASS。**
> - **v0.6.0 的 5 条 P1 内容质量残余在 v0.6.1 仍然存在**（N 卡第 4 卡极性反了、Case1 首卡条件句、
>   Case3 第 4 点列表碎片、A 卡摘要 overclaim、A 侧召回弱），发布说明必须继续披露。
> - **新增 1 条 P1（v0.6.1）**：仓库内缺 HTTP body 级 429 断言（仅 status/code + 静态模板）；外部真 Chrome 已对 UI 文案做过 **54/54** 断言；429 无专用额度弹窗 / 无 `Retry-After` 提示。
> - **额度口径（与 UI 原文一致）**：匿名与登录用户的知乎检索都由站方额度支持；BYOK 只替换 DeepSeek Key。
> - **tag**：annotated `v0.6.1` 指向本 docs commit。
> - 部署口径见 `deploy/DEPLOY.md` §4「Quota model in v0.6.1」；变量见 `.env.example`。

## v0.5.0（QA PASS；`v0.5.0` tag 由 parent 在本 docs commit 后创建）：切分、批量 stance gate、移除反悔代价与硬凑补点、分支对话

> **状态：QA PASS（2026-12-06 冷跑）。** 两用例均为真实冷跑：**341/341**、合计新增 **7/12**；compare 196/196（4 新增）、buy 138/138（3 新增）。`v0.5.0` tag **由 parent 在本 docs commit 后创建**；本 README 的 v0.5 章节是**已实现契约 + 最终验收快照**。v0.4 章节描述的是上一个已签收版本。

### 1. 变更清单（契约 vs v0.4 历史）

| # | 主题 | v0.5 已实现契约 | v0.4（历史，已签收） | 证据快照 |
|---|---|---|---|---|
| S1 | 句子切分 | `maxSentenceRunes=500`；**只在句末标点 `。！？!?` 与换行处切句**，连续句末标点整体保留（如 `真的吗？！` 仍是一句）；`；;，,、` 不是句界，只在 >500 的 fallback 里当切点；不再做 20–68 字窗口 | `maxSentenceRunes=68`，长段落切成 20–68 字自然窗口 | 代码 + `filter_v05_test.go`；Go 测试通过 |
| S2 | 一次批量 stance gate | **gate 每批只发 1 次 LLM**：首轮池 1 次，**触发补搜时 gap 池再 1 次**（最多 2 次）。每句标 `REGRET` / `NEGATIVE` / `REJECT`；REGRET 全留；NEGATIVE 只在 REGRET 不足时按池原顺序补（buy 池补到 3、compare 每选项补到 2）；compare 每个选项独立判定；fail-closed。**生成器与两级 verifier 仍保留，gate 不替代它们**，整次搜索 LLM 数 = planner + gate(s) + generator(s) + verifier(s)，以 `done.llm_calls` 为准 | generator 1 次 + verifier 1 次（两级核验：确定性一级 + 语义二级） | 两用例 `llm_calls=3`（均未触发补搜）；gate 单测通过 |
| S3 | 不引入 reranker | 不做 cross-encoder / 模型重排；gate 只做 keep/drop，不改变池顺序；检索顺序（知乎返回序 + global 序）保持可复现 | 无独立 reranker，但补搜后最小覆盖集会重排卡号 | 代码审计 |
| S4 | 移除 `fillMissingPoints` 硬凑 | 删除 Go 端确定性补点/补卡；证据不足就诚实少给，不凑数；缺口仍只允许最多 1 轮补搜（≤2 条查询） | `fillMissingPoints` 在 compare 等场景硬补点以保证覆盖 | `fillMissingPoints` 已不存在 |
| S5 | 反悔代价 / 退出成本移出链路 | result JSON / SSE / 生成 / 核验输出 / gap 条件 / 结果页全部不再有 `exit_cost`、`regret_cost`、money/time/effort 三栏；生成器忽略模型仍可能返回的 cost 行。**遗留**：`model.ExitCost` / `CostEvidence` 与旧构造器仅为旧归档解码/死代码保留且 `json:"-"`；反馈/社区页的 `actual_exit_cost_cny` / `exit_cost_detail` 仍保留 | 三栏反悔代价 + 每栏 `evidence_ids`；`exit_cost` 作为向后兼容事件名保留 | 真实 payload `exit_cost_present=false`；代码仍有 legacy 残留 |
| S6 | 反馈只留表/API/归档/社区 | `decision_feedback` 表、`POST /feedback`、`GET /feedback`、归档反馈、社区页统计保留；`actual_exit_cost_cny` / `exit_cost_detail` 仍可写；**不进结果**（无 `dataset` 事件/字段），**不进 search / clarify / generation prompt**（Clarify preprobe 的反馈读取已置空） | Search Step 1 读同主题反馈，`dataset` 统计上屏 | `dataset_present=false`；preprobe 返回空 |
| S7 | 结果页最小化 | **每个选项一张顶部结论摘要卡**（compare 卡数下限每选项 ≥1，本轮 2+2）+ quote-first 证据卡 + 后悔点引用 + 分支 tabs + 未来自我；没有任何反悔代价面板 / dataset 条 | 卡 + 后悔点 + 反悔代价三栏 + 选项分组面板 | 真实 compare 2 张摘要卡、buy 1 张 |
| S8 | 无建议 chips | 删除结果/对话每轮 2–3 个动态 chip；`done.suggestions` 不再下发；改为静态引导文案。**澄清页的四选一 chip 是问答控件，保留** | 每轮 2–3 个上下文 chip，Go 兜底派生 | 真实 compare/buy 结果与对话 chips=0 |
| S9 | 分支 API / 存储 | simulate body 带 `branch`；`decision_messages.branch` 持久化 + `idx_messages_decision_branch`；每 branch 独立 history 与轮次；buy_or_not 单分支 `default`，compare 用选项 label（精确匹配） | 单线程；轮次按 decision 全局计 1..10 | 单测 + 真实 compare/buy 分支 tabs、reload 隔离通过 |

### 2. 句子切分与 stance gate（契约细节）

- **切分**：只在句末标点 `。！？!?` 与换行 `\n` 处切；`\r\n` / `\r` 先归一为 `\n`，空行丢弃，行内空白折叠。逗号、冒号、引号、括号、分号 `；;`、省略号 `…` 都**不**作为句界。连续句末标点由切分正则整体保留（如 `真的吗？！` 仍是一句，`？！` 两个标点都在）。单句 ≤500 runes 原样保留；**只有单句 >500 runes 才 fallback**：先在 ≤500 范围内找最后一个 `；;，,、` 当切点，找不到就硬切 500；尾段不足 20 字时切点前移，保证尾段 ≥20 字、不产出碎片。
- 不再使用 v0.4 的 20–68 字窗口；`quote` 仍必须是原文逐字子串。低价值口号/寒暄/纯参数行在编号前丢弃，同一句只保留一次，ID 连续编号。
- **gate 输入/输出**：每个候选池批量调用一次，返回 `{"judgments":[{"id":"P1_S2","stance":"REGRET|NEGATIVE|REJECT","option":"A卡","reason":"..."}]}`。缺失、重复、未知 id、非法 stance、compare 选项不符一律丢弃（fail closed），不猜测、不补造；compare 下无法解析 option 的句子不会送进模型，直接丢弃。
- `REGRET`：具体的后悔 / 踩坑 / 维护代价第一人称原句；`NEGATIVE`：负面但不构成具体后悔（泛泛抱怨、担心、假设）；`REJECT`：跑题、测评/导购正文、正面体验、无法定位。
- **补位规则**：REGRET 全留；NEGATIVE 只补缺口——buy_or_not 全池补到 3，compare 每个选项补到 2；仍不足就诚实少给。成卡上限沿用 v0.4（买不买 ≤6、二选一 ≤8）。
- **compare 选项隔离**：每个候选句只在其所属选项内判定与使用；gate 的 `option` 必须等于该句 expected option（label 或 expanded 名归一后），否则丢弃；A 卡的负面句不得填 B 卡。
- **call count（准确口径）**：gate 每批 1 次调用；首轮池 1 次，触发补搜时 gap 池**再 1 次**，即一次搜索最多 2 次 gate。整次搜索的 `done.llm_calls` 还包含 planner、generator、两级 verifier 以及补搜批次的同名调用，不能把 `done.llm_calls` 当成 gate 次数；最终冷跑两用例均为 `llm_calls=3`，且均未触发补搜（`gap_search_used=false`）。
- **LLM 不可用 / 非法 JSON / 全被拒**：`degraded=true`，**直接返回诚实空结果**（0 卡 0 点），不走“确定性规则 gate”兜底，不重试、不编造。单行格式错误只丢该行，不否定整批。
- **无 reranker**：gate 只做标签过滤，不重排、不改写；池顺序不变。成卡顺序仍由 generator / 最小覆盖构建决定（v0.4 语义），不要宣称“成卡顺序也完全等于池顺序”。
- **可观测性**：stance 的 `REGRET/NEGATIVE/REJECT` 计数只出现在 `compose` stage 文案里，**没有写进 `done.verification`**；`verification` 仍是 v0.4 的 `level1_rejected/supported/partial/unsupported/gap_*/dropped_points` 计数（`dropped_costs` 为 `json:"-"`）。

### 3. 分支 API / 存储（摘要，完整契约见 `docs/api_contract.md` §v0.5）

`POST /api/v1/decisions/:id/simulate` 请求体：`{"message":"...","branch":"default|A卡","round":1,"history":[...]}`

- `branch`：buy_or_not 只有 `default` 一个分支（wire 值就是 `default`，不是 `buy`），省略时服务端补 `default`，传非 `default` 值返回 400 `bad_branch`；compare 用 `options[].label`，**必须精确匹配**，省略或未知 label 返回 400 `bad_branch`（不默认第一个选项、不猜）。branch 长度 >64 runes 也返回 400 `bad_branch`。
- **每 branch 独立轮次**：1..10，该 branch 已满 10 轮时第 11 轮返回 409 `round_limit`；`round` 省略时按该 branch 已有 `future_self` 数 + 1 推导，非连续返回 400 `bad_round`；切换分支从第 1 轮开始，各分支单独计数。
- **history 由服务端权威读取**：按 `(decision_id, branch)` 从存储读取，并在送入 prompt 前截到“当前轮之前”；请求体里的 `history` 字段仅为兼容接收，**服务端不使用**。客户端展示的历史也不是权威。
- 存储：`decision_messages.branch VARCHAR(64) NOT NULL DEFAULT 'default'`，索引名 **`idx_messages_decision_branch`**（`decision_id, branch, round, created_at`）。新库由 `migrations/schema.sql` 建列/索引；旧库由 `repo.schema.go` 的 `ensureBranchColumn` / `ensureBranchIndex` 幂等补齐，旧行按 `default` 读取（默认值回填，不需要额外 UPDATE）。
- 归档 `GET /api/v1/decisions/:id` 的 `sim_messages[]` 每个元素带 `branch`；旧归档空值按 `default`。
- SSE `meta` / `done` 回显 `branch`；`done.suggestions` 不再下发。前端 tabs 由 `decision_mode` + `options[].label` 推导：buy 单 tab `default`（UI 标签 `买了后悔的你`），compare 每选项一个 tab（UI 标签 `选了{label}后悔的你`），不额外依赖分支列表字段。
- **persona / 材料隔离**：每个 branch 一个“未来自我”线程；compare 只喂本选项的 cards/points，卡号在分支内重排为 1..N，引用号同步重映射，禁止引用另一条路；buy 是单一分支，任何旧分支名都归一到 `default`。不新增/伪造人格。

### 4. 结果与 UI（最小布局）

- **顶部结论摘要卡**：compare 每个选项一张（`top-regret-card`，标签 `选{label}`），buy 一张；`summary` 1–2 句 + `decision_mode` 徽标；不再有反悔代价摘要。**compare 卡数下限是每选项 ≥1 张**（本轮实际 2+2；一张卡可支撑多条后悔点）。
- **quote-first 证据卡**：原句（逐字 quote）为主视觉，标题 / 来源 / 年份 / 赞 / 原生文本片段为辅；点击进 44% 阅读器不变。分组标题为 `选{label}的后悔点`（compare）或 `知乎用户的后悔点`（buy）。
- **后悔点**：标题 + detail + `[n]` 引用 + `user_match` 徽标；不再有关联代价栏。
- **分支 tabs**：compare 每个选项一个 tab，buy 单 tab；切 tab 换卡组、点组与对话线程；标签是 `选了{label}后悔的你` / `买了后悔的你`，不是“6 个月后的你 · A卡”。
- **未来自我**：每分支最多 10 轮、25–260 字不变；无快捷回复 chips，改为静态引导文案（compare：`说说你为什么倾向选「X」，或者觉得自己能避开它的坑？`；消费 buy：`说说你为什么想买它，或者觉得自己能避开哪个坑？`）。
- 结果页不渲染“反悔代价 / 退出成本 / 证据”：前端对旧 payload 做 `RESULT_WORD_FIXES` 清洗（如 `证据→原话`），并有 `RESULT_BANNED_RE` 兜底；不渲染 cost grid / dataset strip / chips。**范围限定在结果页与结果 payload**：反馈页/社区页仍显示 `实际反悔代价`、`平均反悔代价` 等 feedback 字段（这是有意保留的反馈/社区功能）；澄清页的四选一 chips 也保留。
- 澄清兜底文案（`fallbackClarifyQuestions`）和首页 hot hints 仍含“反悔代价”字样，属于已知残留（见验收报告的残留清单），不要把“结果页已清除”写成“全站已清除”。

### 5. 最终验收快照（QA PASS）

| 门 | 最终结果（2026-12-06 冷跑） | 状态 |
|---|---|---|
| Go 静态与竞态 | `go vet ./...` + `go test -race ./...`：12 个测试包 `ok`；backend agent 复核 clean exit | PASS |
| 零计费 static | `static-contract.mjs` **161/0/0**；`--self-test` **71/0** | PASS |
| 零计费 browser / DOM | `browser-v05-mock.mjs` **329/0**；`selftest-dom.mjs` **14/0** | PASS |
| web | `check_static.mjs` **350/0**；`smoke.mjs` **536/0** | PASS |
| 真实 compare | **196/196**，真实冷跑，4 新增（知乎 3 + 全网 1），11.30s，4 卡（2+2）、4 点（2+2）、2 摘要、2 分支；verification 1 supported / 3 partial / 0 dropped | PASS |
| 真实 buy | **138/138**，真实冷跑，3 新增（知乎 2 + 全网 1），10.56s，3 卡、3 点、1 摘要、单分支 `default`；verification 2 supported / 1 partial / 0 dropped | PASS |
| 调用预算 | **7/12**（compare 4 + buy 3）；`hot_list` / `question_discovery` / `user_data` 均 0 | PASS |
| 截图 | mock 1440/400 + 真实 compare/buy 各 6 张（1440 全流程 + 400） | PASS |
| 指标 | 已回填本报告与 `docs/METRICS_REPORT.md` v0.5；`METRICS_RAW_v05.json` 的 card/summary 投影已修正 | PASS |
| 移除审计 | result/generation/verifier 输出已无 cost；legacy cost 代码、澄清兜底/hot hints/社区文案仍是非阻塞残留（见验收报告） | PASS（残留已披露） |
| 分支契约 | 单测 + 真实 compare/buy 的 tabs、reload、`simulate body branch` 均通过；buy 使用 `default` | PASS |
| 切分与 gate | 单测通过（500 rune、句末/换行、>500 fallback）；两用例 `llm_calls=3`、无补搜 | PASS |
| `v0.5.0` tag | **由 parent 在本 docs commit 后创建** | — |

> **结论：QA PASS（341/341、7/12，两用例均真实冷跑）。** `v0.5.0` tag 由 parent 在本 docs commit 后创建；发布步骤见 `docs/RELEASE_CHECKLIST_v0.5.md`。P0（旧 DeepSeek / 知乎凭据）仍为 **ACCEPTED RISK / NOT ROTATED**，不是安全 PASS。

## v0.4 升级一览（相对 v0.3）

| 维度 | v0.3 | v0.4 |
|---|---|---|
| 检索规划 | 固定 3 条知乎角度 + 1–2 条全网 | LLM QueryPlanner 判定 `buy_or_not` / `compare`；compare 拆 2–3 个选项、每项 2 条后悔查询；`exclude_noise` 排除偏题噪声；无 LLM 时确定性 fallback |
| 证据卡 | 严格 3 张 quote 卡 | 原子句池 `P1_S2` / `P1_C1` + 最小覆盖 3–8 张（买不买 ≤6、二选一 ≤8）；卡带 `evidence_id` / `source_id` / `option` |
| 结论 | 单次选句 + 引用 `[n]` | 每条结论带 `evidence_ids` / `support_reason` / `user_match`；一级确定性过滤 + 二级语义核验（支持 / 收窄 / 丢弃） |
| 缺口处理 | 少卡就少给 | 最多 1 轮增量补搜（≤2 条查询）；`evidence_append` / `regret_append` 可携带刷新后的完整列表（`replace:true`），补搜后的卡号可能重排 |
| 成本 | “退出成本”三栏 | 统一改称“反悔代价”；二选一按选项分组，每栏可挂 `evidence_ids` / `support_reason` / `user_match` |
| 未来自我 | 3 轮、60–140 字、轮 1/2 必须问号 | 自由对话 Agent，最多 10 轮、25–260 字；不强制追问；每轮 2–3 个动态快捷回复；无模板兜底 |
| 阅读器 | 知乎原帖文本片段 + 闪烁高亮 | 知乎与外站都用原生 `#:~:text=` 文本片段；外站保留清洗后的真实文章标题 |
| 测试 | web static 277 / smoke 174 | web static **322** / smoke **272**（2026-12-06 复跑）；Go vet/race 通过；`qa/v04` 零计费 **246/0** |

> 表中 322 与 272 均为 2026-12-06 本地复跑；真实响应时间、卡片数、调用台账以 `qa/v04` 最终运行（202/0）为准，见 `docs/METRICS_REPORT.md`。`qa/v04/evidence/` 含真实 UGC，按 `.gitignore` 有意不入库。

## 产品命题：反向搜索证据 + 未来自我

正向搜索回答“这东西好不好”，反着搜回答“**我买了以后会怎么后悔**”。

- **反向证据**：不总结“值得买”，而是从知乎原帖、全网评测、真实回访里找后悔点、暗坑、维护成本；每条结论必须能指回原子句 `evidence_id`（卡片上仍显示 `[n]`）。
- **未来自我**：让“6 个月后的你”用最多 10 轮自由对话，把“现在想买”翻译成“能不能长期承担维护成本”；不是劝退，是把反悔代价摊开。
- **反悔代价**：钱 / 时间 / 精力三栏；转卖折价、耗材、清洗、维修、时间都算；二选一按选项分组；每栏尽量挂原句 `evidence_ids`，没有来源的项明确写“暂未查到公开实例，需自行核实”。
- **真实反馈闭环**：用户真实回访写进 MySQL，同主题再搜时即时回流；没有数据就诚实显示 0，不编造统计。
- **反 AI 味**：Prompt 黑名单 + 纯 Go 校验器双层；`ContainsAISlop` / grounding / 两级核验不通过就收窄或丢弃，不把 AI 套话原样上屏。

## 五个模块（核心闭环）

1. **首页/热榜 + 极速反问**
   - 输入任意决定或知乎问题 URL。
   - 四类真实决策池：消费大件 / 职业升学 / 技术选型 / 生活大事；真实回访主题置顶。
   - QueryPlanner 先判定“买不买”还是“二选一”，Clarify 再问 2–3 个点选问题，每题 3–4 个 chip，只依赖当场选择，不猜测身份；二选一问“选 A 还是 B 的分水岭”，不掰成买不买。
   - Clarify 先做 ≤1.75s 真实预探，超时降级不阻塞；预探结果会被 Search 复用。

2. **规划式双轨反搜 + 原子句池 + 两级核验（SSE）**
   - QueryPlanner 输出 `decision_mode`、`core_entity`、`options`、每条选项的后悔查询、1 条全网查询和 `exclude_noise`；买不买 3 条知乎查询，二选一每项 2 条（最多 6 条），技术主题（买不买模式）再加 1 条 GitHub 全网查询。
   - Clarify 的 preprobe 复用为第 1 角度，Search 只新发剩余查询；五阶段 `dataset → zhihu → global → compose → verify`，SSE 实时进度。
   - **原子句池**：所有候选切成 `P1_S2` / `P1_C1` 级别原句；测评/广告正文剔除，评论区救援为 `zhihu_comment`；`exclude_noise` 过滤偏题结果，但绝不排除用户自己问的词。
   - **最小覆盖卡 3–8 张**（买不买 ≤6、二选一 ≤8）：卡片只从被结论/成本引用的 `evidence_id` 生成，不凭空产卡；来源不足时如实少给，不凑数、不编造；外站卡保留清洗后的真实文章标题。
   - **两级核验**：一级纯 Go 确定性过滤（ID 是否存在、选项是否匹配、AI 味、去重、长度），二级一次批量语义核验（`SUPPORTED` / `PARTIAL` 收窄 / `UNSUPPORTED` 丢弃）；结论不足时最多补搜 1 轮（≤2 条查询）；补搜以 `replace:true` 刷新最终卡/点列表，卡号可能重排，客户端整表替换；非 replace 的 append 才按 `n` 合并。
   - 搜索缓存 6h；warm 复搜 0 调用；`done.verification` 记录支持/收窄/丢弃、补搜次数与丢弃的卡/点。

3. **后悔点 + 反悔代价**
   - 买不买 3–4 条后悔点；二选一每个选项 2–3 条，总数最多 6 条。
   - 每条后悔点带 `evidence_ids`、`support_reason`、`user_match`（`hit` 命中风险 / `avoided` 已避开 / `uncertain` 待核对）与 `match_reason`；引用必须落在真实卡号上。
   - 反悔代价钱 / 时间 / 精力三栏；二选一按选项拆分；每栏可挂 `money_evidence` / `time_evidence` / `effort_evidence`；无来源标“暂未查到公开实例，需自行核实”。
   - 本地真实反馈只作为“个体经验”，不冒充统计结论。

4. **未来自我自由对话 Agent（最多 10 轮）**
   - 最多 10 轮，每轮 25–260 个中文字符；服务端保存 history，第 11 轮返回 409 `round_limit`。
   - 不再强制轮 1/2 问号收尾；先回应用户上一句，用户排除过的坑要明确划掉，不每轮重复“我半年前也……”。
   - 每轮返回 2–3 个紧贴上下文的动态快捷回复 chip；引用 `[n]` 必须落在真实卡号内。
   - Prompt 黑名单 + Go `ContainsAISlop` 双层；被拦截时静默重写一次，仍不通过就返回诚实错误，**没有模板兜底**。

5. **分屏阅读 + 建档与回访**
   - 点卡片进入 44% 右侧分屏阅读器：原文中 `mark.fzs-quote-flash` 居中平滑滚动、闪 2 次；400px 下变为全屏 sheet。
   - 原帖 sidecar：知乎与外站都用命名窗口，URL 带 10–24 字原生 `#:~:text=` 文本片段，自动滚到目标句；保留 opener；从不 iframe。
   - 劝退 / 仍要冲；归档决策、证据、后悔点、反悔代价、最多 10 轮对话与结果；跨 uid 404。
   - 免费 2 次额度、全局每日 200 次免费上限；BYOK 只替换 DeepSeek 且有日限（见下文），不增加知乎检索额度；查看归档和提交反馈不扣额度。

## 技术栈与架构

- Go 1.23 + Gin + MySQL 8（FULLTEXT ngram）+ Redis 7
- DeepSeek SSE + 请求级 `X-DeepSeek-Key`（BYOK）
- 原生 HTML/CSS/JS，无构建步骤，无外网字体/CDN
- Playwright + Chrome for Testing 159 做真浏览器验收

```
Chrome / Edge
  web/index.html + app.js + styles.css（原生，无构建）
        │ same-origin /api/v1 + SSE
        ▼
Go 1.23 Gin（cmd/server，Windows exe）
  ├─ engine    规划（planner）/ 检索（search_v04）/ 原子句池 / 生成（generator）/ 两级核验（verifier）/ 增量补搜 / 10 轮 Agent
  ├─ verify    anti-slop 黑名单 + 引用 / grounding 校验
  ├─ quota     免费 2 次 / BYOK / 全局 200 次/日
  ├─ auth      fzs_uid 匿名 cookie；知乎 OAuth（默认关闭）
  ├─ repo      MySQL 8：decisions / decision_feedback / decision_messages
  ├─ store     Redis 7：热榜 30m、搜索 6h、配额原子计数
  ├─ zhihu     知乎开放平台官方 API（developer.zhihu.com）
  └─ gateway   DeepSeek（服务端 key 或用户 X-DeepSeek-Key）
```

- 后端默认监听 `127.0.0.1:8080`；MySQL 宿主机 `13306`；Redis 宿主机 `16379`。
- `web/` 由 Go 从磁盘读取（`WEB_DIR`，默认 `web/`），**不嵌入二进制**；移动 exe 时必须同时带 `web/`、`migrations/`。
- 前端 hash 路由，不需要服务端 rewrite；阅读器是自有 DOM，**从不 iframe 知乎**；原帖用命名 sidecar 窗口打开。
- SSE 事件：`meta / plan / stage / dataset / evidence / summary / regret / exit_cost / evidence_append / regret_append / done / error`；模拟另有 `token`。
- `exit_cost` 是为兼容保留的事件名，界面文案统一为“反悔代价”；`evidence_append` / `regret_append` 只在 1 轮增量补搜后出现，可能是刷新后的完整列表（`replace:true`）；客户端在 replace 时整表替换，非 replace 的 append 证据按 `n`、后悔点按 `id` 合并。

## 一键启动（Windows）

### 前置

- Windows 10/11，PowerShell 5.1+。
- **Docker Desktop**（Linux 容器，WSL2 后端），可运行 `docker compose`。
- **WSL2 + Ubuntu**，安装 **Go 1.23+**（本机路径示例 `/home/chihaya/.local/go/bin/go`；在 PATH 中即可）。
- Chrome 或 Edge（推荐 Chrome；页面无外部字体/CDN）。

> Windows 浏览器无法访问只绑定在 WSL 内部的端口，所以后端必须作为 **Windows 进程**运行；WSL 只负责交叉编译与 Go 测试。Windows 后端通过 compose 发布到 `127.0.0.1:13306/16379` 的端口访问 MySQL/Redis。

### 准备 `.env`

```powershell
cd D:\projects\fanzhesou
Copy-Item .env.example .env
notepad .env
```

至少确认：

```dotenv
DEEPSEEK_API_KEY=你的 DeepSeek Key
ZHIHU_ACCESS_SECRET=你的知乎开放平台 Access Secret
APP_ADDR=127.0.0.1:8080
# MYSQL_DSN 直接沿用 .env.example 的本地演示 DSN（本地演示口令，非生产密钥）
REDIS_ADDR=127.0.0.1:16379
```

- `.env` 已在 `.gitignore` 中，**永远不要提交**。
- 缺 DeepSeek Key 仍可启动，但会走确定性 demo fallback；缺知乎 Secret 时热点/知乎搜索降级为常青卡 + 本地证据，不会 500。
- `scripts/start.ps1` 只打印变量名与“set / NOT set”，**从不打印值**。

### 启动

```powershell
cd D:\projects\fanzhesou
powershell -ExecutionPolicy Bypass -File scripts\start.ps1 -Open
```

`scripts/start.ps1`（PowerShell 5.1 兼容，UTF-8 BOM）会：

1. 检查 `.env` 是否存在、`DEEPSEEK_API_KEY` / `ZHIHU_ACCESS_SECRET` / `MYSQL_DSN` / `REDIS_ADDR` 是否设置（只打印名字，不打印值）。
2. 若 `http://127.0.0.1:8080/healthz` 已健康，**直接复用，不覆盖正在运行的实例**。
3. 否则按需启动 Docker Desktop，`docker compose up -d`，等待 MySQL / Redis healthy（150s 超时）。
4. 通过 WSL 交叉编译：`GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/fanzhesou.exe ./cmd/server`。
5. 以隐藏窗口启动 `bin\fanzhesou.exe`，日志写 `logs\server.out.log` / `logs\server.err.log`，PID 写 `logs\fanzhesou.pid` 与 `logs\server.pid`。
6. 轮询 `/healthz`（75s），打印 App / Health / Quota / Logs / PID；`-Open` 打开默认浏览器。

常用参数：

```powershell
.\scripts\start.ps1                 # 不自动开浏览器
.\scripts\start.ps1 -Open           # 就绪后打开 http://127.0.0.1:8080/
.\scripts\start.ps1 -SkipBuild      # 已有 bin\fanzhesou.exe，跳过编译
.\scripts\start.ps1 -AllowDegraded  # Docker 不可用仍启动（后端回退内存模式，不持久化）
```

### 打开浏览器

Chrome / Edge 访问：

```text
http://127.0.0.1:8080/
```

不要用 `file://` 打开 `web/index.html`（API 与 cookie 不工作），也不要把 WSL 里的服务地址当成 Windows 可访问地址。

### 停止 / 只构建 / WSL 检查

```powershell
.\scripts\stop.ps1                  # 只停后端（校验 exe 路径，绝不杀无关进程）
.\scripts\stop.ps1 -Containers      # 同时 docker compose stop（保留容器与数据）
.\scripts\stop.ps1 -RemoveContainers# docker compose down（保留数据卷）
.\scripts\build.ps1                 # 只交叉编译 Windows exe
.\scripts\build.ps1 -Target linux   # 构建 Linux amd64 二进制（云部署用）
.\scripts\build.ps1 -Vet            # 先跑 go vet 再构建
```

手动等价命令：

```powershell
docker compose up -d
wsl.exe -d Ubuntu --cd /mnt/d/projects/fanzhesou -- env GOOS=windows GOARCH=amd64 CGO_ENABLED=0 /home/chihaya/.local/go/bin/go build -o /mnt/d/projects/fanzhesou/bin/fanzhesou.exe ./cmd/server
.\bin\fanzhesou.exe
```

WSL 开发检查：

```bash
wsl bash -lc "cd /mnt/d/projects/fanzhesou && bash scripts/dev-wsl.sh all"
# fmt | fmt-write | vet | test | race | win | linux | all | ci
```

### 环境变量

| 变量 | 默认 / 说明 |
|---|---|
| `DEEPSEEK_API_KEY` | 服务端 DeepSeek key；推荐也支持用户 BYOK |
| `ZHIHU_ACCESS_SECRET` | 知乎开放平台 Access Secret |
| `APP_ADDR` | `127.0.0.1:8080`；生产可 `0.0.0.0:8080` 由反代暴露 |
| `MYSQL_DSN` | `...@tcp(127.0.0.1:13306)/fanzhesou?...` |
| `REDIS_ADDR` | `127.0.0.1:16379` |
| `REDIS_PASSWORD` | 空；生产按需 |
| `DEEPSEEK_BASE_URL` / `DEEPSEEK_MODEL` | `https://api.deepseek.com` / `deepseek-chat` |
| `ZHIHU_MAX_CALLS` / `GLOBAL_MAX_CALLS` | 4000 / 4000（日上限） |
| `HOT_LIST_MAX_CALLS` / `QUESTION_MAX_CALLS` | 80 / 80 |
| `USER_DATA_MAX_CALLS` | 5000 |
| `FREE_DECISION_QUOTA` | 2 |
| `DAILY_FREE_GLOBAL_CAP` | 200 |
| `ZHIHU_OAUTH_APP_ID` / `ZHIHU_OAUTH_APP_KEY` | 空 = OAuth 关闭 |
| `ZHIHU_OAUTH_REDIRECT_URI` | `http://127.0.0.1:8080/api/v1/auth/zhihu/callback` |
| `COOKIE_SECURE` | HTTPS 生产设 `true` |
| `CORS_ORIGINS` | 本地默认 8080/3000；生产换成实际 origin |
| `ALLOW_DEMO_FALLBACK` | `true`；无 key 时确定性 fallback |
| `LOG_LEVEL` | `info`；可选 debug/warn/error |
| `FZS_ROOT` | 可选；指定包含 `web/`、`migrations/` 的项目根 |
| `WEB_DIR` | `web` |
| `SCHEMA_PATH` | `migrations/schema.sql` |

## BYOK 与免费额度

- 首页右上角额度 chip（免费剩余次数，或 BYOK 当日剩余次数）→ 打开 API Key 对话框。
- Key 只存浏览器 `localStorage['fzs.deepseekKey']`；只在请求头 `X-DeepSeek-Key` 中发送；**不会**进入 URL、POST body、cookie、日志、MySQL 或验收证据；password 输入，保存后只显示掩码，可清除。
- **BYOK 只替换 DeepSeek 模型调用**：不扣免费决策额度，但**不是无限** —— 每身份每 **UTC 日** **25 次**（`BYOK_DAILY_SEARCH_LIMIT`）、每 IP 每 UTC 日 **50 次**（`BYOK_DAILY_IP_LIMIT`），两者硬上限 1000；`clarify` 另有每 IP 每 UTC 日 **50 次**（`CLARIFY_DAILY_IP_LIMIT`）。超限返回 **429**（`byok_daily_limit` / `byok_ip_limit` / `clarify_daily_limit`，文案含「请明日 00:00 UTC 后再试」）。知乎检索始终走站方额度，登录与匿名都一样。额度用完收到 402 后，填入 Key 可对**同一个决策**重试，不会重复扣费。
- 服务端 `.env` 的 key 是兜底；没有 BYOK 头时仍受免费额度控制，不会因为服务端有 key 就无限免费。

### 免费额度语义

- 每个匿名浏览器身份（`fzs_uid` HttpOnly cookie，默认 1 年）免费 **2 个新决策**。
- 额度在**搜索成功开始**时扣一次；同一决策重试、缓存命中、查看归档、提交反馈都不再扣。
- 全局每日免费上限默认 **200** 次（`DAILY_FREE_GLOBAL_CAP`），所有匿名用户共享；`clarify` 每 IP 每天 50 次。
- 额度耗尽且无 BYOK 时，搜索在 SSE 之前返回 HTTP 402：

```json
{"code":"free_quota_exceeded","remaining":0,"message":"2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用"}
```

> 上面是 **v0.6.0** 的 402 原文。**v0.6.1 的实际文案**是：
> `{"code":"free_quota_exceeded","remaining":0,"message":"免费体验已用完，填入你的 DeepSeek Key 可继续；不占免费次数，DeepSeek 费用由你的账户承担，知乎检索仍使用站方额度"}`
> —— 不再承诺"无限"，但**也不写 25/50 的数字**；每日额度细节在 429 的 message 里。以运行中服务的实际响应为准。

- 清 cookie 会重置匿名身份与免费额度；这是本地 demo 语义，不是生产计费系统。

## 知乎 OAuth 绑定（当前未启用）

**现状**：`.env` 的 `ZHIHU_OAUTH_APP_ID` / `ZHIHU_OAUTH_APP_KEY` 为空，`/api/v1/auth/me` 返回 `oauth_enabled:false`；`/api/v1/auth/zhihu/login` 返回 200 JSON“知乎登录未配置，匿名也可以完整使用”；`/api/v1/auth/zhihu/callback` 返回 400 `oauth_disabled`。所有核心功能匿名可用；OAuth 只影响登录态、头像/昵称，以及登录后且相关时返回收藏夹/收藏内容。**真实 OAuth 只有 mock 覆盖，没有线上账号验收；这是已知且不阻塞核心闭环的限制。**

### 三步接上真实知乎登录

**第 1 步：知乎开放平台准备应用**

创建 OAuth 应用，把回调地址精确配置为：

```text
http://127.0.0.1:8080/api/v1/auth/zhihu/callback
```

生产改为 `https://你的域名/api/v1/auth/zhihu/callback`，并与 `.env` 完全一致（协议、域名、端口、路径、末尾斜杠）。

**第 2 步：写入 `.env` 并重启**

```dotenv
ZHIHU_OAUTH_APP_ID=你的 App ID
ZHIHU_OAUTH_APP_KEY=你的 App Key
ZHIHU_OAUTH_REDIRECT_URI=http://127.0.0.1:8080/api/v1/auth/zhihu/callback
# 生产 HTTPS 时：
# COOKIE_SECURE=true
```

```powershell
.\scripts\stop.ps1
.\scripts\start.ps1 -Open
```

**第 3 步：浏览器完成绑定**

1. 打开 `http://127.0.0.1:8080/`，点右上角登录。
2. 跳到知乎官方授权页，同意后回到 `/?login=1`。
3. 后端校验 `state` cookie，用 `authorization_code`（兼容 `code`）在服务端换 token；token 只存 Redis（TTL 30 天），设置 `fzs_session` HttpOnly cookie；`/auth/me` 返回昵称/头像；退出清 cookie 与 Redis 会话。

安全约定：

- 前端不接触 App Key / Access Secret；token 只在服务端交换与使用。
- `state` 短时有效并做常量时间比较；callback 不接受缺失或错误 state。
- 不会回退到 Access Secret 主人的账号数据；收藏夹只在“已登录 + 关键词相关”时返回；不做身份推断。
- 不用 Access Secret 调用户数据；用户数据单独计 `user_data` 预算。
- 实现细节：`authorization_code` 优先、`code` 兼容；`/access_token` 用表单；`/user` 用 `json.Number` 保留大整数 uid；HTTP 200 业务错误仍判失败。

## 云服务器部署（Linux）

### 直接构建 Linux 二进制

在 WSL / Linux：

```bash
cd /mnt/d/projects/fanzhesou
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 \
  go build -trimpath -ldflags "-s -w" -o bin/fanzhesou-linux-amd64 ./cmd/server
```

部署包至少包含：

```text
fanzhesou-linux-amd64
web/                 # 静态前端，必须存在
migrations/schema.sql
.env                 # 运行时注入；不要打进镜像
```

运行：

```bash
FZS_ROOT=/opt/fanzhesou APP_ADDR=0.0.0.0:8080 COOKIE_SECURE=true \
  /opt/fanzhesou/fanzhesou-linux-amd64
```

要求：

- MySQL 8.0（`utf8mb4`，`ngram_token_size=2`；后端启动时读取 `migrations/schema.sql` 建表/迁移）；Redis 7。
- `FZS_ROOT` 指向包含 `web/`、`migrations/` 的目录。
- 前面放 Nginx / Caddy 做 TLS；`CORS_ORIGINS` 改成生产 origin；OAuth 回调改 HTTPS。
- MySQL / Redis 不要暴露公网；13306 / 16379 只监听本机或内网。

### Docker 示例

仓库的 `docker-compose.yml` 只有 MySQL / Redis，**没有应用镜像**。可加多阶段 Dockerfile（示例，不是现有文件）：

```dockerfile
FROM golang:1.23-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/fanzhesou ./cmd/server

FROM gcr.io/distroless/static-debian12
WORKDIR /app
COPY --from=build /out/fanzhesou /app/fanzhesou
COPY web /app/web
COPY migrations /app/migrations
ENV APP_ADDR=0.0.0.0:8080 FZS_ROOT=/app
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/app/fanzhesou"]
```

```bash
docker build -t fanzhesou:0.4.0 .
docker run -d --name fanzhesou-api \
  -p 127.0.0.1:8080:8080 --env-file .env \
  -e APP_ADDR=0.0.0.0:8080 -e FZS_ROOT=/app \
  fanzhesou:0.4.0
```

容器内连接 MySQL / Redis 时，把 `MYSQL_DSN` / `REDIS_ADDR` 改成服务名（如 `mysql:3306`、`redis:6379`），并与数据库容器同一网络。不要把 `.env` 写进镜像层。

演示 compose：

```bash
docker compose up -d        # MySQL 127.0.0.1:13306 / Redis 127.0.0.1:16379
docker compose ps
docker compose down         # 保留卷
docker compose down -v      # 删除数据
```

compose 是演示配置：`restart: "no"`、内存硬上限、端口只绑 `127.0.0.1`、无应用服务、本地演示口令。生产请换托管数据库与独立密钥管理。

## 测试

### Go（WSL，仓库内无 Windows Go 依赖）

```bash
wsl bash -lc "cd /mnt/d/projects/fanzhesou && go vet ./... && go test ./..."
wsl bash -lc "cd /mnt/d/projects/fanzhesou && go test -race ./..."
wsl bash -lc "cd /mnt/d/projects/fanzhesou && bash scripts/dev-wsl.sh all"
```

2026-12-06 复跑：`go vet ./...` 通过；`go test -race ./...` 通过（11 个产品测试包 + `qa/v03/gotest` 全 ok）。v0.4 新增的 planner / verifier / atomic pool 单测分布在 `internal/engine` 与 `internal/search`；零计费套件另落 engine/search overlay 日志。

### 前端（mock，无网络、无后端调用）

```powershell
cd D:\projects\fanzhesou
node web\tests\check_static.mjs      # 322 项静态契约（2026-12-06 复跑 322/0）
node web\tests\smoke.mjs             # 272 项 Playwright mock 冒烟（2026-12-06 复跑），截图写 web\_evidence\
```

Playwright 浏览器不在 PATH 时：

```powershell
$env:PLAYWRIGHT_MODULE = "D:\projects\zhiparry\tools\browser\node_modules\playwright-core"
$env:CHROME_PATH = "C:\Program Files\Google\Chrome\Application\chrome.exe"
node web\tests\smoke.mjs
```

### QA v0.4（QA PASS 202/0；P0 ACCEPTED RISK / 未轮换）

```powershell
cd D:\projects\fanzhesou
$env:QA_ALLOW_BILLABLE='1'; $env:QA_MAX_NEW='16'
node qa\v04\tests\final-real-v04.mjs
```

- 两个用例：GPU 二选一（A 卡 / N 卡 + 想玩未发售 GTA6）与租房养猫扫地机器人（买不买）。
- **最终结果（2026-12-06）**：**202 passed / 0 failed / 0 skipped**，`status=complete`；台账 **11/16**（`zhihu_search` 41→50，`global_search` 9→11，其余 0）。GPU 118/118、扫地机器人 78/78，另含 6 个全局检查。
- 每用例：GPU 8 卡（A 4 / N 4）、6 点（A 3 / N 3，hit 3 / uncertain 3）、6 栏反悔代价、cold 18760ms / warm 27ms / cancel 17ms、LLM 4、补搜 2；扫地机器人 6 卡、3 点全 hit、3 栏、cold 16765ms / warm 24ms / cancel 15ms、LLM 4、补搜 2。
- 0 孤儿引用、0 citation mismatch、0 console/page error；warm 与 cancel 均 0 新增。GPU 的 2 张 N 卡 `zhihu_comment` 是评论区救援卡（原题是导购式提问），UI 用中性标题渲染，不算导购卡。
- 证据：`qa/v04/evidence/results-final-real-v04.json`、`final-real-v04-final8.log`；零计费 `run-all-final.log` 为 **51/10/168/17 = 246/0**（`ZERO-BILLABLE QA: PASS`）。该目录含真实 UGC，按 `.gitignore` 有意不入库。
- **结论：`QA PASS（202/0）；P0 = ACCEPTED RISK / NOT ROTATED（owner）`**：P1（verifier 注入/grounding）与 Q-1（身份/header/QuestionID）已修复并有测试；owner 于 2026-12-06 决定沿用现有 DeepSeek / 知乎凭据、不轮换，风险由 owner 接受。QA 未独立验证凭据状态；发布说明必须保留该接受风险项。`v0.4.0` tag 已创建 → `4d4d9ba`（annotated tag 对象 `020e2f5`）。
- 本 README 不把 199/206 的修复前历史运行当验收结论；原 results JSON 已被 final8 覆盖，仅日志 `final-real-v04-final.log` 保留。

### v0.3 历史记录（不作为 v0.4 验收依据）

v0.3 零计费套件 static-unit 59/59、mock-api 58/58、browser 54/54、metrics 22/22、late-quote-ui 10/10；真实台账 38/40（`zhihu_search=24`、`global_search=9`、`hot_list=5`），H4 签 **PASS（with documented residual R-1）**。这些数字只属于 v0.3，**不要重跑 v0.3 真实用例**；v0.4 以 `qa/v04/` 最终 202/0 为准（P0 由 owner 接受风险、未轮换）。

真实 QA 会消耗 API；`ZHIHU_MAX_CALLS` 等是日上限（4000/4000/80/80/5000），不是验收预算。

## 安全与隐私

- **密钥**：只从 `.env` / 进程环境读取；`config` 对 DSN 密码、DeepSeek Key、知乎 Secret 做日志脱敏；`X-DeepSeek-Key` 读后立即从 header 删除，不写日志 / DB / cookie。
- **浏览器**：BYOK key 只在 `localStorage`，只走请求头；渲染全部 `textContent`，不使用 `innerHTML`；同源 API + 静态资源；响应头为 `nosniff`、`X-Frame-Options: DENY`、`Referrer-Policy`、`Cross-Origin-Opener-Policy`、`Permissions-Policy`；**当前未设置 CSP**（已知限制，不在 v0.4 宣称已具备）。
- **知乎**：从不 iframe；sidecar `window.open` 命名窗口并复用，URL 校验 https + 知乎白名单，去掉跟踪参数；不做身份推断，不回退 Access Secret 主人数据。
- **出站**：知乎/LLM 客户端显式 `Proxy:nil`，5s / 90s 超时；请求体 1MB 上限；IP 固定窗口限流；CORS 只允许配置的 origin。
- **身份**：匿名 `fzs_uid` HttpOnly + SameSite=Lax；OAuth `fzs_session` HttpOnly，token 只存 Redis TTL；归档按 uid 隔离，跨 uid 404。
- **隐私**：决策文本、澄清答案、证据摘要会发给 DeepSeek；知乎检索 query 会发给知乎开放平台。反馈是公开社区内容，不要填写手机号、地址、订单号等个人信息。本地 compose 的 MySQL 口令是公开演示值，不是生产密钥。
- **安全审计状态**：v0.3 的 secret scan 14/14 只是历史记录；v0.4 **P0 = ACCEPTED RISK / NOT ROTATED（owner）** — **P1（verifier 注入 / grounding 缺口）与 Q-1（身份 / header / QuestionID）已修复**，`go vet` + `go test -race` 2026-12-06 复跑通过；**owner 于 2026-12-06 决定沿用现有 DeepSeek / 知乎凭据、不轮换，风险由 owner 接受**（文档不记录任何值）。QA 未独立验证凭据状态；发布说明必须保留该接受风险项。`.env` 未修改（mtime 2026-12-05 17:28），当前实例 PID 67340 使用现有 key，`/healthz` 正常。


## 已知限制

1. **v0.4 QA PASS；P0 = ACCEPTED RISK / NOT ROTATED（owner）；tag 已创建 → `4d4d9ba`**：代码版本 `0.4.0`，两用例真实运行 202/0、零计费 246/0。owner 决定沿用现有 DeepSeek / 知乎凭据、不轮换，风险由 owner 接受；发布说明必须保留该接受风险项。
2. **最终真实指标以 QA 落盘为准**：cold/warm/cancel、卡片数/后悔点数、调用台账见 `docs/METRICS_REPORT.md` v0.4 §2–§3；`qa/v04/evidence/` 含真实 UGC，按 `.gitignore` 有意不入库，只在本地保留。旧 GPU-pass / vacuum-pass / stale-v8 文件已归档且不用于签收。
3. **补搜刷新与 badge 根因（已修复，更正旧说法）**：补搜后卡号可重排，后端以完整列表 `replace:true` 刷新，Web 收到 replace 时整表替换（非 replace 的 append 才按 `n` 合并），不是“前端按 `evidence_id` 重建”；badge 计数问题是 harness DOM 作用域修正（`.regret-point`），前端 badge 未改；max-rounds 是 harness 正则原先要求分号，现已改为 `const maxSimulationRounds\s*=\s*(\d+)`。final8 已无孤儿。
4. **知乎 OAuth 未启用**：`.env` 的 App ID / Key 为空；真实授权、回调、收藏夹、token 过期未线上验收，只有 mock 与 disabled 路径。按第 6 节配置后才可用；核心匿名闭环不受影响。
5. **数据不保证**：证据来自公开 UGC，不保证真实、完整、最新；反馈库样本仍很小，统计不具代表性；没有第三方检测/官方质检数据。页面里的“需自行核实”不是免责套话，是真实缺口。
6. **热榜语义**：首页是四类决策池（消费大件 / 职业升学 / 技术选型 / 生活大事）+ 真实回访置顶；`hot_list` 缓存 30m。不是严格“实时新闻热榜”，不伪造标题。
7. **归档依赖 cookie**：匿名归档按 `fzs_uid` 隔离；清浏览器数据/换设备后无法用同一身份读取历史。归档详情返回嵌套 `result` + `sim_messages`，前端已兼容最多 10 轮对话。
8. **性能不保证**：不写 SLA。v0.4 实测 GPU cold 18760ms、warm 27ms、cancel 17ms；扫地机器人 cold 16765ms、warm 24ms、cancel 15ms；差异来自上游检索/网络与 LLM 排队。v0.3 的 3.7s / 6.4s 只是历史。
9. **本地 demo 限制**：免费额度按 cookie 计，清 cookie 可重置；MySQL/Redis 是本地演示容器，Redis 关闭持久化（重建容器会丢缓存/日计数器）；Windows 后端 + WSL 仅用于交叉编译；静态前端从 `web/` 磁盘读取，移动 exe 必须带 `web/`、`migrations/`。
10. **浏览器范围**：目标为现代 Chrome/Edge；旧版浏览器/无 JS 环境不可用。前端无构建、无 CDN、无 webfont。
11. **v0.3 残余 R-1（历史，非 v0.4 结论）**：v0.3 真实归档 GPU card 3 的 quote 在旧 1600 字 `content_text` 前缀之外，阅读器走“摘录原句”fallback；v0.4 的 `cardContentWindow` 已让新搜索把 quote 纳入窗口，但旧归档卡没有在 v0.4 QA 中真实复跑。
12. **前版残余（非阻塞）**：v0.2 F6 披露的重复 `fzs_uid` Set-Cookie 已在 v0.4 改为请求内单次身份解析（`server_test.go` 覆盖）；DB/SSE 卡片 `content_text` 上限、citation footer 验证范围等历史项仍记录在 `docs/ACCEPTANCE_REPORT.md` 与 `qa/security/FINAL_SECURITY_AUDIT.md`，v0.4 未逐项复验。
13. **安全 P0（ACCEPTED RISK / NOT ROTATED，owner）**：owner 于 2026-12-06 决定沿用现有 DeepSeek / 知乎凭据、不轮换，风险由 owner 接受；QA 未独立验证凭据状态。`.env` 未修改（mtime 2026-12-05 17:28），当前实例 PID 67340 使用现有 key，`/healthz` 正常。发布说明必须保留该接受风险项。

## 快速索引

| 内容 | 路径 |
|---|---|
| API 契约（v0.1 基座 + v0.3/v0.4 增量 + v0.5 已实现契约） | `docs/api_contract.md` |
| 任务板（v0.4 已签收 + v0.5 QA PASS） | `docs/TASK_BOARD.md` |
| 指标报告（v0.3 历史 + v0.4 最终 202/0 + v0.5 341/341、7/12） | `docs/METRICS_REPORT.md` |
| 验收报告（v0.4 QA PASS / P0 接受风险 + v0.5 QA PASS） | `docs/ACCEPTANCE_REPORT.md` |
| v0.5 契约与最终验收快照（QA PASS；tag 由 parent 在本 docs commit 后创建） | 本 README §v0.5、`docs/api_contract.md` §v0.5 |
| v0.5 发布清单（不执行，待 owner 批准） | `docs/RELEASE_CHECKLIST_v0.5.md` |
| v0.5 零计费 / 真实 harness（证据不入库） | `qa/v05/` |
| v0.4 QA（最终 202/0；证据不入库） | `qa/v04/` |
| v0.3 最终 QA（历史） | `qa/v03/FINAL_QA.md` |
| v0.2 最终 QA（历史） | `qa/FINAL_QA.md` |
| F6 安全审计 | `qa/security/FINAL_SECURITY_AUDIT.md` |
| 启动/停止/构建 | `scripts/start.ps1`、`scripts/stop.ps1`、`scripts/build.ps1` |
| WSL 检查 | `scripts/dev-wsl.sh` |
| 前端说明 | `web/README.md` |
| v0.4 真实证据（含 UGC，gitignore） | `qa/v04/evidence/` |
| v0.3 真实证据（历史） | `qa/v03/evidence/` |
| v0.2 真实 E2E 证据（历史） | `qa/evidence/` |
| 前端 mock 截图 | `web/_evidence/` |
| 本地基础设施 | `docker-compose.yml` |

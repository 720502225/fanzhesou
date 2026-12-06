# FanZheSou v0.6.0 发布清单（QA PASS，2026-12-06 冷跑；`v0.6.0` tag 由 parent 在 docs commit 后创建）

> **状态：QA PASS（with P1 content-quality limitations）。** 三个真实用例冷跑通过：
> `results-v06.json` `status=PASS`、`counts = 35 / 0 / 0`、合计 data API **13/16**
> （zhihu=10 + global=3）；`stance_gate.missing_count` 与 `gap_search.gate_stats.missing_count`
> 均为 **0**；真实 UI cache probe（真 Chrome 缓存回放）**153/153、0 fail**、`done.zhihu_calls=0`。
> 冻结点 commit `e3d03c1721a079bd96c4d49b10423161a419de89`（短 `e3d03c1`）。
> 双端二进制：linux `d36d566d…f2ffb`（11,157,656 B）、windows `15453194…4bd9a`（11,509,248 B），
> 均 `vcs.modified=false`。
> 本清单只给 parent/owner 执行；**不要在未获批准时运行 commit/tag/push**。
> **P1 内容质量残余 5 条**（`qa/v06/FINAL_QA.md` §8 第 12–16 条：N 卡第 4 卡极性反了、
> Case1 首卡条件句、Case3 第 4 点列表碎片、A 卡摘要 overclaim、A 侧召回弱）必须随发布说明披露。
> P0（旧 DeepSeek / 知乎凭据）仍为 **ACCEPTED RISK / NOT ROTATED**：发布说明必须
> 保留该 caveat；**不得把 v0.6 写成安全 PASS**。
> 代码根：`D:\projects\fanzhesou`；分支 `master`；tag 历史 `v0.1.0-alpha` →
> `bb19083`、`v0.2.0-rc1` → `83fa3f0`、`v0.3.0` → `c4c9076`、`v0.4.0` → `4d4d9ba`、
> `v0.5.0` → `4383d81`；本清单对应冻结点 `e3d03c1`（docs 回填在其后单独 commit）。

## 1. v0.6.0 的四个修复（签发前逐条核验）

| # | 主题 | v0.6 契约 | v0.5 缺陷 | 验收证据（真实跑回填） |
|---|---|---|---|---|
| F1 | **stance gate 分批** | 每次 DeepSeek 调用只装 **2–3 篇文章、≤35 句**，最多 4 批并发；模型只返回 `{"picked":[{"id","stance","option"}]}`；`REGRET` 文章优先、保留 5–6 篇不同文章、打乱、**每篇最多 1 张卡**（`distinct_articles < 3` 时允许 2 张）；**`missing_count` 必须为 0** | 197 / 154 句一次性送审 → `max_tokens` 截断 → 只判 52 / 48 句，后面的文章全部"missing judgment" | `logs/traces/*_search_*.json` → `stance_gate.batches[].sentence_count` ≤35、`.article_ids.length` ≤3、`stance_gate.missing_count = 0`；`final_output.cards[].source_key` 每篇 ≤1 |
| F2 | **Clarify 重写** | 移除知乎 `clarifyPreprobe`（Clarify 不再碰知乎；Search 不再跳过 planner 的第一条查询）；一次 LLM 只产出 **3 个 GAR 问题**：buy_or_not 只问"买不买/能否承受核心硬伤"，**绝不问**"什么时候买/等新款/买哪款"；大额消费（车/房/昂贵设备）必须问**财务能力 + 品类硬约束**（电车充电/私桩/车位/空间）；小额消费问**闲置/维护成本**；职业/学业问**三年底线**；compare 三问落在 A/B 不对称轴；planner 用答案构造精准负面词、剥掉 `避坑/踩坑/攻略/实录/值得买`、改用 `后悔/劝退/吃灰/闲置/返厂/退货/换回/吐槽` | 3 题里出现"什么时候买/等新款/买哪款"；Clarify 前先盲搜知乎；Search 把 planner 第一条查询替换成 preprobe 结果 | `clarify.questions` 3 条且不含四个禁用词；用例 1 命中财务能力+品类约束；用例 2 命中 A/B 专属轴；trace `planner.plan.*_queries / options[].queries / global_query` 只含后悔类词 |
| F3 | **顶部摘要必须综合多篇** | 摘要综合≥2 个不同角度、不得复述卡 1、不得退回 `buildSearchSummary` 模板；**compare 每个选项各一条摘要**；verifier 只核事实/数字/引用/AI 味，不改写摘要 | 直接复用 `选A卡最可能后悔：使用代价` 这类模板文案 | `result.summary` 非空且 ≠ 卡 1 的 summary/title；不匹配 `选…最可能后悔：`；compare 的 `option_regrets[].summary` 每个选项一条且互不相同 |
| F4 | **候选排序** | 原生 Answer > Article/专栏 > `zhihu_comment`；救回的评论**不再继承**被排除软文的赞数（`votes=0`），也不按赞数排序；`RescueComments` 丢掉表情/寒暄/纯提问垃圾（`[感谢][红心]`、`推荐哪种？`、`@知乎直答`）；`IsReviewOrAd` 增补 `资深体验官/行业首创/硬核的工程学解法/优选之作/全能旗舰/搭载了` 与多机型推荐清单 | 救回评论沿用软文赞数、排序反超原生回答；广告漏判 | trace `filter_funnel.surviving_candidates` 的 rank 单调不减（0/1/2）、`zhihu_comment` 的 `votes` 全 0、global 在 zhihu 之后 |

**共同门（跨修复）**：`mode` 判定正确（用例 1/3 = `buy_or_not`、用例 2 = `compare`）；
卡片与后悔点非空，compare 每个选项至少 1 卡 1 点；三用例 data API 合计 **≤16**；
每次 search 都留下可核对的 trace（sha256 记在结果 JSON）。

## 2. 发布附加项（release extras，已由 release lead 完成）

| 项 | 内容 | 验证方式 |
|---|---|---|
| 首访欢迎弹窗 | OAuth 位显示启用/禁用标签；DeepSeek Key 密码框保存到 localStorage；游客 CTA `暂不配置，先免费体验 2 次 →`；每个浏览器会话一次；topbar 可重开 | `node qa\v06\browser\browser-v06.mjs`（mock，零成本） |
| OAuth state/session cookie | `SameSite=Lax`；`COOKIE_SECURE=true` 时带 `Secure`，本地 HTTP 默认 false | `cmd/server/cookies_test.go`（`go test -race ./...` 覆盖） |
| Linux 二进制 | `scripts\build.ps1 -Target linux -Vet` → `bin\fanzhesou-linux`（CGO 关闭、静态） | 构建退出码 0；`sha256sum bin/fanzhesou-linux` 记入发布说明 |
| `.env.example` | 全量注释：core / providers / storage / 调用预算 / 免费额度 / OAuth / cookies（含 `COOKIE_SECURE`）/ CORS / trace | 人工通读；`git diff .env.example` |
| 部署文档 | `deploy/nginx.conf.example`（含 `proxy_buffering off; proxy_read_timeout 300s;`）、`deploy/DEPLOY.md`、`deploy/fanzhesou.service` | 人工通读；生产按 DEPLOY.md 走 |
| 无独立 reranker | gate 只过滤不重排；检索顺序可复现 | 代码审计（`internal/engine/semantic_gate.go` 注释与实现） |

## 3. 发布前检查（已按真实跑结果勾选）

- [x] `go vet ./...` + `go test -race ./...`（WSL）**clean exit**：
      `go vet` **0 问题**；`go test -race ./...` **16 个包（13 个有测试全部 ok；3 个无测试文件）、
      413 个顶层测试（409 PASS + 4 SKIP，0 FAIL）**
      ——含 `cmd/server/cookies_test.go`、`internal/engine/semantic_gate_batch_test.go`、
      `internal/engine/summary_v06_test.go`、`internal/search/candidates_test.go`。
- [x] `node --check qa\v06\tests\three-cases.mjs` 通过；`--dry-run` = **0 次 HTTP**。
- [x] `node qa\v06\tests\three-cases.mjs --self-test` = **5 passed, 0 failed**。
- [x] 后端已启动且 `/healthz` 返回 `version=0.6.0`、`storage=mysql`、`cache=redis`；
      `TRACE_LOG_ENABLED=true`（三份 trace 均落盘）。
- [x] **真实三用例**已跑：`qa/v06/evidence/results-v06.json` `status=PASS`、
      `counts = 35 / 0 / 0`、`budget.data_api_calls = 13 ≤ 16`；`run_id=2026-12-06T14-25-52-464Z`。
- [x] 三份 search trace 已归档 `qa/v06/evidence/traces/`（3/3），sha256 与结果 JSON 一致。
- [x] `qa/v06/evidence/` 仍被 `.gitignore` 忽略；**不提交**真实 UGC 引文、截图、台账、trace。
- [x] 零成本前端：`check_static` = **380 / 0**；`smoke` = **617 / 0**（mock，无外部调用）。
- [x] 零成本 UI：`browser-v06.mjs` = **418 / 0**（mock，无外部调用）；matrix **17/17**、
      security **13/13**。
- [x] 真实 UI cache probe（真 Chrome，缓存回放）：**153/153、0 fail**；三例 `done.zhihu_calls=0`、
      `llm_calls=0`、trace `cache_hit=true`；0 console/page error、1440/400 零溢出；截图 19 张
      （其中 1440 结果为阅读器打开态、与 reader-1440 同帧；N 卡第 4 卡在首屏下方、无单独截图）。
- [x] 文档回填：`docs/ACCEPTANCE_REPORT.md` / `docs/METRICS_REPORT.md` 的 v0.6.0 段落
      已全部换成真实数字（并注明来源字段），README 状态行同步更新。
- [x] **P1 质量残余已披露 5 条**（`qa/v06/FINAL_QA.md` §8 第 12–16 条），发布说明必须照写，
      不得写成“已解决”。
- [x] **P0 caveat 保留**：旧 DeepSeek / 知乎凭据 = **ACCEPTED RISK / NOT ROTATED**，
      不是安全 PASS；发布说明必须照写。
- [x] 没有顺手把 v0.5 的 341/341、7/12、161/0、329/0 写成 v0.6 证据。
- [x] `git status --short` 只包含本次 v0.6 改动 + 本次 docs；没有 `.env`、没有
      `qa/v06/evidence/`、没有 `logs/`。
- [ ] `v0.6.0` tag 待 Release 执行：由 parent 在**最终 docs commit 之后**创建（已记录；本清单不含 tag 操作结果）。

## 4. 要提交的文件（当前只剩 docs / QA 文档）

### 4.1 本 agent 负责（docs；acceptance harness 已随代码提交）

```text
README.md
docs/ACCEPTANCE_REPORT.md
docs/METRICS_REPORT.md
docs/RELEASE_CHECKLIST_v0.6.md                   (new)
docs/AUDIT_v0.6.md                               (E2/E3 收尾)
docs/TASK_BOARD.md                               (状态词收尾)
qa/v06/README.md                                 (new)
qa/v06/run-all.ps1                               (new)
qa/v06/tests/three-cases.mjs                     (new)
qa/v06/browser/…                                 (new, 浏览器 agent 维护)
```

### 4.2 代码 / 前端 / 部署（已提交；发布前按 `git status` 核对）

代码 / 前端 / 部署与 QA harness 已提交到冻结点 `e3d03c1`（`feat(engine)` `a8f27de`、
`feat(web)` `c6538fe`、`docs` `38dae6b` 之后）。当前工作树只剩 docs/QA 改动：

```text
 M README.md
 M docs/ACCEPTANCE_REPORT.md
 M docs/AUDIT_v0.6.md
 M docs/METRICS_REPORT.md
 M docs/RELEASE_CHECKLIST_v0.6.md
 M docs/TASK_BOARD.md
 M qa/v06/FINAL_QA.md
 M qa/v06/README.md
```

（`README.md` 与 `qa/v06/FINAL_QA.md` 由文档 agent 并行更新；提交前一律以
`git status --short` 的实时输出为准，不要沿用旧快照。）

**不要提交**：`qa/v06/evidence/**`、`web/_evidence/**`、`logs/**`、`.env`、`bin/**`、
任何真实 UGC 日志/截图/trace。

## 5. 建议的 commit 拆分（parent 执行）

### Commit 1 — 代码 / 部署 / QA harness（已完成，见 §4.2；以下为历史命令，勿重复执行）

> 历史记录：以下命令已在冻结点 `e3d03c1` 前执行；当前工作树没有代码/前端/部署改动。

```powershell
cd D:\projects\fanzhesou
git add .gitignore .env.example cmd internal migrations scripts deploy web qa/v06
git status --short
git commit -m "feat(v0.6): batched stance gate, GAR clarify and synthesized summaries

- stance gate: 2-3 articles and <=35 sentences per call, <=4 concurrent batches,
  picked-only JSON reply, one card per article (two while <3 articles), missing_count
- clarify: drop the Zhihu pre-probe, one LLM call for three GAR questions, large-ticket
  asks money + category constraints, compare asks asymmetric A/B axes
- planner: precise negative terms, strip 避坑/踩坑/攻略/实录/值得买, prefer 后悔/劝退/…
- summary: synthesize across articles, never restate card #1 or the v0.5 template,
  per-option summary for compare
- candidates: Answer > Article/专栏 > zhihu_comment, rescued comments keep votes=0,
  RescueComments drops emoji/greeting/question junk, wider IsReviewOrAd
- release extras: first-visit welcome modal, SameSite=Lax cookies + COOKIE_SECURE,
  Linux binary, .env.example, nginx/DEPLOY, no independent reranker
- qa/v06: three-case acceptance harness (dry-run/self-test safe, <=16 calls) and runner"
```

### Commit 2 — 文档

```powershell
git add README.md docs qa/v06/README.md
git status --short
git commit -m "docs: v0.6.0 QA PASS report, metrics, audit and release checklist

- ACCEPTANCE_REPORT / METRICS_REPORT: v0.6.0 sections filled with the real
  35/35 assertions and 13/16 data API calls; five P1 content-quality residuals disclosed
- RELEASE_CHECKLIST_v0.6: four v0.6 fixes, release extras, <=16-call three-case gate,
  trace preservation, docs/metrics backfill, commit+tag convention
- AUDIT_v0.6: E2 .env.example line refs and E3 nginx 1.24 / SSE verdict updated
- README / qa/v06/FINAL_QA / qa/v06/README: v0.6.0 QA PASS status and evidence pointers
- keep all v0.5 history verbatim and the P0 accepted-risk caveat (not a security PASS)
- v0.6.0 tag not created by this commit; parent tags after review"
```

> 若 parent 希望只保留一个 commit，可把上面两次合并；**tag 必须指向包含最终文档和
> 真实验收数字的 commit**。

## 6. Tag（parent 执行；现在不要运行）

**前置**：§3 的每一项都已勾选，`docs/ACCEPTANCE_REPORT.md` 的 v0.6.0 段落里
**不再有占位符**。tag message 里的数字必须来自本次真实运行；不要把占位符打进 tag。

```powershell
# 确认 tag 不存在
git tag --list v0.6.0

# 在最终 docs commit 上创建 annotated tag（真实数字已回填，直接执行）
git tag -a v0.6.0 -m "FanZheSou v0.6.0

QA PASS: three real cases, 13/16 data API calls.
- case 1 小米SU7  : 5/5 cards/points, 3 zhihu calls, trace 0556ebd0
- case 2 A卡 vs N卡: 4/4, 4 zhihu calls, trace 3b8bceb3
- case 3 扫地机器人: 5/5, 3 zhihu calls, trace e5a650eb
- stance gate: batches 8/4/6, max sentences/batch 35, missing_count 0
- clarify: 3/3 questions per case, no 什么时候买/等新款/买哪款
- summary: no v0.5 template, compare has one summary per option
- zero-cost: go vet + go test -race clean, node --check, web check_static 380/0, smoke 617/0

Security: P0 (old DeepSeek / Zhihu credentials) = ACCEPTED RISK / NOT ROTATED.
This is not a security PASS; release notes must retain the accepted-risk caveat.

Tag points to the commit containing the v0.6 QA PASS docs."

# 验证 tag 指向 HEAD（应为同一 commit）
git rev-parse v0.6.0^{commit}
git rev-parse HEAD
git show -s --format='%h %s' v0.6.0
```

**Push（仅在 parent 明确批准后）**：

```powershell
git push origin master --follow-tags
```

## 7. 发布后检查

- [ ] `git tag --list v0.6.0` 有且仅有 `v0.6.0`；`git rev-parse v0.6.0^{commit}` == `git rev-parse HEAD`。
- [ ] `/healthz` 返回 `0.6.0`。
- [ ] 发布说明包含：三用例真实数字、`data_api_calls ≤16`、`stance_gate.missing_count=0`、
      零成本（go vet/test -race、node --check、web 380/0、617/0）；
      **P0 ACCEPTED RISK / NOT ROTATED（未轮换）**；不得写"安全 PASS"。
- [ ] 三份 trace 仍保存在 `qa/v06/evidence/traces/`（或发布附件），sha256 与
      `results-v06.json` 一致。
- [ ] 不把 v0.5 的 341/341、7/12、161/0/0、329/0、14/0 当 v0.6 证据；
      不把占位符/未决值写进发布说明。

## 8. 回滚 / 异常

- **tag 未 push 前**：`git tag -d v0.6.0`，修 docs/commit 后重新打 tag。
- **tag 已 push 后**：不要移动/删除 tag；如需修复，发 `v0.6.1` 并在 release note 说明。
- **真实三用例 FAIL**：不要重试掩盖。保留 `qa/v06/evidence/results-v06.json` +
  `results-v06.log` + trace，按 FAIL 断言的 evidence 定位（多数会指向
  `stance_gate.missing_count`、`planner` 查询词、Clarify 三题或摘要模板）。修代码后
  **整包重跑**（`--only` 单用例诊断会花掉该用例预算，且预算断言保持未判定）。
- **某用例 402 `free_quota_exceeded`**：说明复用了同一 `fzs_uid`（免费额度 2 次）。
  本 harness 每个用例都重新领 cookie；若仍出现，检查是否有代理/缓存复用 cookie。
- **trace 缺失**：确认 `TRACE_LOG_ENABLED=true`、`TRACE_LOG_DIR` 可写；库目录不可写时
  后端会退化到 `%TEMP%\fanzhesou-traces`，harness 也会扫那里。
- **Go clean exit 非 0**：按工具链/环境排查，**不要改写测试或文档里的测试结果**。

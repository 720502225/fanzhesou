# FanZheSou v0.5.0 发布清单（QA PASS；`v0.5.0` tag 由 parent 在本 docs commit 后创建）

> **状态：QA PASS；tag 由 parent 在本 docs commit 后创建。** 本清单只给 parent/owner 执行，**不要在未获批准时运行 commit/tag/push**。
> 当前计数来自 2026-12-06 16:00 的最终冷跑；evidence 已锁定，不要重跑真实 harness。
> P0（旧 DeepSeek / 知乎凭据）仍为 **ACCEPTED RISK / NOT ROTATED**：发布说明必须保留该 caveat；**不得把 v0.5 写成安全 PASS**。
> 代码根：`D:\projects\fanzhesou`；分支 `master`；当前 HEAD `4d4d9ba`（v0.4.0 文档提交）+ 未提交 v0.5 WIP。

## 1. 最终证据（已锁定，不需要重跑）

| 项 | 最终值 | 证据 |
|---|---|---|
| 真实两用例 | **341/341**，0 failed / 0 pending，`status=complete` | `qa/v05/evidence/results-final-real-v05.json`（run_id `2026-12-06T07-59-55-047Z`） |
| compare | **196/196**，4 新增，11.30s，4 卡（2+2）、4 点（2+2）、2 摘要、2 分支 | decision `b263b299-7657-4d7d-8541-1106f5e8ec2b` |
| buy_or_not | **138/138**，3 新增，10.56s，3 卡、3 点、1 摘要、单分支 `default` | decision `51034b9f-bdf7-43e7-abb1-c6f83c09873e` |
| 调用预算 | **7/12**；台账 111→118（`zhihu_search` +5、`global_search` +2） | results JSON `total_new` / `ledger` |
| 零计费 static | **161/0/0**；`--self-test` **71/0** | `qa/v05/evidence/results-static-contract-v05.json` |
| 零计费 browser / DOM | **329/0** / **14/0** | `results-browser-v05.json` / run-all |
| web | `check_static` **350/0**、`smoke` **536/0** | `web/_evidence/`（ignored） |
| Go | 12 个测试包 `ok`；backend agent 复核 clean exit | `wsl bash -lc "cd /mnt/d/projects/fanzhesou && go vet ./... && go test -race ./..."` |
| 截图 | compare/buy 各 6 张（1440 全流程 + 400），无横向溢出、0 console/page error | `qa/v05/evidence/`（ignored） |

**证据锁定**：两用例均为真实冷跑，不再重跑；下面的 commit/tag 数字即最终发布数字。

## 2. 发布前检查（全部已满足）

- [ ] `git status --short` 只包含 v0.5 WIP + 本次 docs；没有意外文件。
- [ ] `/healthz` 返回 `version=0.5.0`、`ok=true`、`storage=mysql`、`cache=redis`。
- [ ] `qa/v05/evidence/results-final-real-v05.json` 的 `counts.fail=0`、`cases` 同时含 `cs_compare` 与 `vacuum_buy`、两个 case 均为真实冷跑。
- [ ] 零计费：static 161/0/0（selftest 71/0）、browser 329/0、DOM 14/0、web 350/0 + 536/0。
- [ ] Go：12 包 `ok`，clean exit 由 backend agent 确认。
- [ ] 文档一致：README / ACCEPTANCE / METRICS / TASK_BOARD / api_contract / 本清单均为 **v0.5 QA PASS**，且 `v0.5.0` tag 由 parent 在本 docs commit 后创建。
- [ ] P0 caveat 保留：**ACCEPTED RISK / NOT ROTATED**，不是安全 PASS。
- [ ] `qa/v05/evidence/`、`web/_evidence/` 仍被 `.gitignore` 忽略；**绝不提交真实 UGC/截图/台账 JSON**。

## 3. 要提交的文件（按当前工作树）

### 代码 / 前端 / QA / 迁移

```text
.gitignore
cmd/server/handlers_search.go
cmd/server/main.go
cmd/server/server.go
cmd/server/server_test.go
internal/engine/generator.go
internal/engine/planner.go
internal/engine/preprobe.go
internal/engine/preprobe_test.go
internal/engine/search.go
internal/engine/search_v04.go
internal/engine/search_v04_test.go
internal/engine/semantic_gate.go                 (new)
internal/engine/semantic_gate_test.go            (new)
internal/engine/simulate.go
internal/engine/simulate_test.go
internal/engine/testutil_test.go
internal/engine/verifier.go
internal/engine/verifier_test.go
internal/model/product.go
internal/repo/mysql.go
internal/repo/repo.go
internal/repo/repo_test.go
internal/repo/schema.go
internal/search/filter.go
internal/search/filter_test.go
internal/search/filter_v05_test.go               (new)
migrations/schema.sql
qa/v03/gotest/v03_test.go
qa/v05/README.md
qa/v05/run-all.ps1
qa/v05/lib/common.mjs
qa/v05/lib/contract.mjs
qa/v05/lib/dom.mjs
qa/v05/lib/fixtures-v05.mjs
qa/v05/lib/result-store.mjs
qa/v05/lib/ui.mjs
qa/v05/tests/browser-v05-mock.mjs
qa/v05/tests/final-real-v05.mjs
qa/v05/tests/selftest-dom.mjs
qa/v05/tests/static-contract.mjs
web/app.js
web/index.html
web/mock.js
web/styles.css
web/tests/check_static.mjs
web/tests/smoke.mjs
```

### 文档

```text
README.md
docs/ACCEPTANCE_REPORT.md
docs/METRICS_REPORT.md
docs/TASK_BOARD.md
docs/api_contract.md
docs/RELEASE_CHECKLIST_v0.5.md                  (new)
```

**不要提交**：`qa/v05/evidence/**`、`web/_evidence/**`、`.env`、任何真实 UGC 日志/截图。

## 4. 建议的 commit 拆分（parent 执行）

### Commit 1 — 代码 / QA harness

```powershell
cd D:\projects\fanzhesou
git add .gitignore cmd/server internal migrations qa/v03/gotest qa/v05 web
git status --short
git commit -m "feat(v0.5): batch stance gate, branch-isolated chat and minimal result UI

- sentence splitter: maxSentenceRunes=500, sentence-final/newline only, >500 fallback
- one batch stance gate per pool (REGRET/NEGATIVE/REJECT), fail-closed, no reranker
- branch API/storage (buy=default, compare=exact option label), per-branch history/round
- remove cost from result/generation/verifier/gap/result UI; feedback table/API/archive retained
- remove fillMissingPoints and result feedback stats; clarify preprobe no longer reads feedback
- web: per-option summary cards, quote-first cards, branch tabs, guide texts, no suggestion chips
- qa/v05: cold two-case harness and zero-billable gate (evidence gitignored)"
```

### Commit 2 — 文档

```powershell
git add README.md docs
git status --short
git commit -m "docs: v0.5.0 QA PASS (341/341 real checks, 7/12 calls)

- final cold two-case evidence: compare 196/196, buy 138/138, total_new 7/12
- zero-billable static 161/0/0 (selftest 71/0), browser 329/0, DOM 14/0; web 350/0 + 536/0
- document branch API/storage, batch stance gate, cost/feedback removal and UI contract
- keep v0.4 history and P0 accepted-risk caveat (not a security PASS)
- v0.5.0 tag not created by this commit; parent tags after review"
```

> 若 parent 希望只保留一个 commit，可把上面两次合并；**tag 必须指向包含最终文档的 commit**。

## 5. Tag（父代理执行；现在不要运行）

```powershell
# 确认 tag 不存在
git tag --list v0.5.0

# 在最终 docs commit 上创建 annotated tag
git tag -a v0.5.0 -m "FanZheSou v0.5.0

QA PASS: cold two-case run 341/341 checks, 7/12 new calls.
compare 196/196 (4 new, 2+2 cards, 2+2 points, 2 summaries, 2 branches; option card floor >=1);
buy 138/138 (3 new, 3 cards, 3 points, 1 summary, default branch).
Zero-billable: static 161/0 (selftest 71/0), browser 329/0, DOM 14/0; web 350/0, smoke 536/0.

Security: P0 (old DeepSeek / Zhihu credentials) = ACCEPTED RISK / NOT ROTATED.
This is not a security PASS; release notes must retain the accepted-risk caveat.

Tag points to the commit containing the v0.5 QA PASS docs."

# 验证 tag 指向 HEAD（应为同一 commit）
git rev-parse v0.5.0^{commit}
git rev-parse HEAD
git show -s --format='%h %s' v0.5.0
```

**Push（仅在 parent 明确批准后）**：

```powershell
git push origin master --follow-tags
```

## 6. 发布后检查

- [ ] `git tag --list v0.5.0` 有且仅有 `v0.5.0`；`git rev-parse v0.5.0^{commit}` == `git rev-parse HEAD`。
- [ ] `/healthz` 仍返回 `0.5.0`。
- [ ] 发布说明包含：341/341、7/12、零计费 161/329/14（selftest 71/0）、web 350/536；**P0 ACCEPTED RISK / NOT ROTATED（未轮换）**；不得写“安全 PASS”。
- [ ] 不把 v0.4 的 202/0、246/0、11/16、322/272 写成 v0.5 证据；不把任何非最终 evidence 当签收。

## 7. 回滚 / 异常

- **tag 未 push 前**：`git tag -d v0.5.0`，修 docs/commit 后重新打 tag。
- **tag 已 push 后**：不要移动/删除 tag；如需修复，发 `v0.5.1` 并在 release note 说明。
- 若 evidence 被后续运行覆盖且出现 `fail>0` 或计数不一致：先停发布，重新锁定最终冷跑 evidence；不要用部分结果签收。
- 若 Go clean exit 最终非 0：按工具链/环境问题排查，**不要改写测试或文档里的测试结果**。

# FanZheSou v0.6 QA — 真实三用例验收 harness

本目录是 v0.6.0 的**唯一验收入口**。它跑三个**真实**决策用例（真实知乎 + 真实
DeepSeek），断言 v0.6 的四个修复是否真的生效。`qa/v03`、`qa/v04`、`qa/v05`
没有被本目录改动。

> **状态：v0.6.0 QA PASS（2026-12-06 冷跑）。** 三个真实用例（真实知乎 + 真实
> DeepSeek）全部 PASS：`results-v06.json` `status=PASS`、`counts = 35 / 0 / 0`、
> 合计 data API **13/16**（zhihu=10 + global=3）；三份 trace 的
> `stance_gate.missing_count` 与 `gap_search.gate_stats.missing_count` 均为 **0**。
> 真实 UI cache probe（真 Chrome，缓存回放）**153/153、0 fail**、`done.zhihu_calls=0`
> / `llm_calls=0`、trace `cache_hit=true`、19 张截图。
> P0（旧 DeepSeek / 知乎凭据）= **ACCEPTED RISK / NOT ROTATED**，不是安全 PASS；
> P1 内容质量残余 5 条见 `qa/v06/FINAL_QA.md` §8，发布说明必须披露。

| 项 | 值 |
|---|---|
| run_id | `2026-12-06T14-25-52-464Z` |
| harness | `qa/v06/tests/three-cases.mjs`（Node ≥ 20 ESM，零依赖，只用 global `fetch`） |
| 一键脚本 | `qa/v06/run-all.ps1`（PowerShell 5.1） |
| 结果 | `qa/v06/evidence/results-v06.json`（35/35）+ `results-v06.log` |
| 三用例 | `su7_buy` 5 卡 5 点 / `gpu_compare` 4 卡 4 点（A卡 1 + N卡 3）/ `vacuum_buy` 5 卡 5 点 |
| trace | 三份归档 `qa/v06/evidence/traces/`，sha8 `0556ebd0` / `3b8bceb3` / `e5a650eb` |
| 真实预算 | 三用例合计 **13/16**（`zhihu=10` + `global=3`） |
| UI probe | 真 Chrome 缓存回放 **153/153、0 fail**，0 新增知乎调用；截图 19 张 |
| 计费 | **会花钱**：3 次 clarify LLM + 3 次 search（知乎 + DeepSeek） |

## 1. 三个用例各证明什么

| # | 用例 id | 提问 | 预期 mode | 主要证明 |
|---|---|---|---|---|
| 1 | `su7_buy` | `我要买一个最新款的小米SU7，怎么说` | `buy_or_not` | 大额消费的 Clarify 必须**同时**问财务能力（全款/分期/积蓄）和车类硬约束（充电桩/车位/小区/空间）；planner 把答案变成后悔类查询；大批量车型池下 stance gate 分批不漏句；顶部摘要综合多篇。 |
| 2 | `gpu_compare` | `我买显卡a卡还是n卡` | `compare` | compare 三问必须落在 **A/B 不对称轴**上（A 卡的掉驱动/光追 vs N 卡的显存/供电/返厂），不是"哪个好"；每选项独立成卡成点、各一条摘要；批量 gate 的 `option` 隔离。 |
| 3 | `vacuum_buy` | `我要不要买一个扫地机器人` | `buy_or_not` | 小额消费只问**闲置/维护/耗材**，不问存款；候选排序 `Answer > Article/专栏 > zhihu_comment` 且救回评论 `votes=0`；顶部摘要不是卡 1 复述。 |

每个用例使用**全新的匿名 `fzs_uid`**：免费额度是每个身份 2 次决策，复用同一个
cookie 会让第 3 个用例直接 402。harness 在 clarify 响应里取下发的 `fzs_uid`，随后
search / 归档请求都带同一个 cookie，跑完即丢弃。

## 2. v0.6 替换掉的 v0.5 缺陷（为什么必须重跑）

**v0.5 的 stance gate 是"一次调用判定整池"**：真实池子有 197 / 154 句，一次
DeepSeek completion 撞上 `max_tokens`，只有 52 / 48 句被判定，**后面（往往正是高价值）
的文章全部"missing judgment"**，成卡时等于静默消失。v0.6 把它换成分批：

- 每次调用只装 **2–3 篇文章、≤35 句**，最多 4 批并发；
- 模型只返回 `{"picked":[{"id":"P6_S2","stance":"REGRET|MAJOR_NEG","option":"A卡"}]}`；
  不再要求 `REJECT` 行、不再要求 reason，把 completion 预算全留给"挑选"；
- 合并：`REGRET` 文章优先，最多保留 5–6 篇不同文章，打乱后**每篇最多 1 张卡**
  （存活的文章数 < 3 时才允许 2 张）；
- 每批都写 trace；**`missing_count` 必须为 0**，否则说明仍有句子没被判定，
  "完整判定"的说法不成立。

因此本 harness 不是"看结果像不像"，而是直接读 trace 里的
`stance_gate.batches[]` 和 `stance_gate.missing_count`。

## 3. 命令

在仓库根目录（`D:\projects\fanzhesou`）执行：

```powershell
# 零计费：语法检查 + 断言自检（不联网、不调后端）
node qa\v06\tests\three-cases.mjs --self-test
node qa\v06\tests\three-cases.mjs --dry-run

# 零计费 gate（Go vet/test + node --check；不计费）
powershell -ExecutionPolicy Bypass -File qa\v06\run-all.ps1 -DryRun

# 真实三用例（计费！预算 ≤16）
node qa\v06\tests\three-cases.mjs

# 一键：Go vet + go test -race + node --check + 三用例 + 汇总表（计费）
powershell -ExecutionPolicy Bypass -File qa\v06\run-all.ps1 -Billable
```

诊断用（不签收，预算断言记为未判定）：

```powershell
node qa\v06\tests\three-cases.mjs --only=显卡
node qa\v06\tests\three-cases.mjs --answers-file=qa\v06\answers.json
node qa\v06\tests\three-cases.mjs --base-url=http://127.0.0.1:8080 --out=qa\v06\evidence\results-v06.json
```

支持的全部参数：`--base-url`、`--only`、`--answers-file`、`--dry-run`、`--self-test`、
`--out`、`--traces-dir`、`--clarify-timeout-ms`、`--search-timeout-ms`、
`--trace-wait-ms`。`--answers-file` 的格式：以用例 id（或提问原文）为 key，值是
`["chip1","chip2","chip3"]` 或 `[{"question_id":"q1","chip":"…"}]`；缺省时每题取
`chips[0]`，没有 chip 才用自然回答。

零计费 UI 回归在同目录的浏览器 harness（由浏览器 agent 维护）：
`node qa\v06\browser\browser-v06.mjs` —— 欢迎弹窗、摘要渲染、移动端宽度，全部走
`web/?mock=1`，不产生外部调用。

## 4. 预算数学（16 次从哪来）

| 用例 | zhihu_search | global_search | 小计 |
|---|---|---|---|
| 2 `gpu_compare`（compare：2 选项 × 2 条查询） | 4 | 1 | 5 |
| 1 `su7_buy`（buy：3 条查询） | 3 | 1 | 4 |
| 3 `vacuum_buy`（buy：3 条查询） | 3 | 1 | 4 |
| **基础合计** | 10 | 3 | **13** |
| 最坏情况：1 轮补搜（≤2 条） | +2 | — | 15 |
| 最坏情况：技术类 buy_or_not 才发的 GitHub | — | +1 | **16** |

- 计数口径：每个用例 `done.zhihu_calls`（后端自报的 `zhihu_search` 次数）加上
  trace `raw_retrieval[]` 里 `source=global|github` 的条目。**`done.zhihu_calls`
  不包含 global_search**，只看它会把预算低估一条。
- harness 打印 `zhihu_calls=<total>/16`，紧跟一行 `zhihu_calls_breakdown
  zhihu=<a> global=<b>`。
- 只有 3 个用例都跑完且 search 都是 200，预算断言才判定；`--only` 诊断跑记为
  未判定而不是 PASS，避免用 1 个用例冒充整包预算。
- 任何一条断言 FAIL，进程退出码非 0。

## 5. 通过标准（每条都是 PASS/FAIL + evidence）

`spec` = 发布标准；`extra` = 本 harness 追加的、同样会阻塞发布的结构性检查。

| id | 组 | 判据 | evidence 里会写什么 |
|---|---|---|---|
| `question_count` | spec | clarify 恰好 3 题 | `questions=3 ids=q1/q2/q3 texts=…` |
| `question_no_timing` | spec | 不含 `什么时候买/等新款/买哪款/为什么` | 命中词列表；无命中时贴三题原文 |
| `large_ticket` | spec | 用例 1：≥1 题财务能力 + ≥1 题品类硬约束 | 命中题号与命中词（全款/分期… + 充电/车位/空间…） |
| `compare_asymmetric` | spec | 用例 2：A卡、N卡都出现且各自命中专属硬伤轴 | `A卡轴=掉驱动` `N卡轴=显存` + 全部 question/chip 单元 |
| `small_consumer` | extra | 用例 3：≥1 题闲置/维护/耗材 | 命中词 + 三题原文 |
| `planner_negative_terms` | spec | planner 查询含 ≥1 后悔类词、0 个攻略类词 | 全部 planner 查询原文 + 命中词 |
| `stance_batch_limits` | spec | 每批 ≤35 句、≤3 篇，且批次非空 | `batches=2 详情=#0:21句/3篇 #1:13句/1篇 超限=0` |
| `stance_missing_zero` | spec | `missing_count === 0`（顶层与 stats 都要 0） | `missing_count judged picked rejected pool` |
| `stance_card_per_article` | spec | 每篇 ≤1 卡；`distinct_articles < 3` 时 ≤2 | 每篇卡数 map + 上限 + 走哪条规则 |
| `top_summary_diverse` | spec | 摘要非空、≠ 卡 1 的 summary/title、无 `选…最可能后悔：` | 摘要全文 + 卡 1 的 summary/title + 失败原因 |
| `zhihu_budget` | spec | 三用例 data API 总数 ≤16 | `zhihu=10 + global=3 = 13/16` |
| `option_summaries_distinct` | extra | compare 每选项各一条、互不相同 | `option_regrets[].summary` 全量 |
| `candidate_order` | extra | Answer(0) → Article(1) → 评论(2) 单调不减；评论 votes 全 0；global 在 zhihu 之后 | `rank=[…]`、每个候选的 kind/type/votes |
| `cards_and_points` | extra | 卡 ≥1、点 ≥1；compare 两侧都要有 | 总卡/点 + 每选项覆盖 |
| `mode_correct` | extra | 用例 1/3 = `buy_or_not`，用例 2 = `compare` | 期望 vs 实际 |

## 6. 怎么读 trace（`missing_count` / 批大小）

每次 search 都会在 `logs/traces/` 落一份
`<UTC时间戳>_search_<decision_id>.json`（`TRACE_LOG_DIR` 默认 `logs/traces`，
被 `.gitignore` 忽略）。harness 在 `done` 之后轮询最多 8s 找这份文件，把
**sha256**、`trace_file`、`trace_summary` 写进结果 JSON。关键字段：

```jsonc
{
  "planner": {
    "used_fallback": false,
    "plan": {
      "buy_queries": ["小米SU7 充电 续航 后悔", …],       // buy：3 条
      "options": [{ "label": "A卡", "queries": ["… 换回 N卡", …] }],
      "global_query": "… 后悔 吐槽 真实体验"
    }
  },
  "atomic_pool": { "sentences": [ … 44 句 … ] },          // 进 gate 的池子大小
  "stance_gate": {
    "missing_count": 0,                                    // 必须是 0
    "stats": { "batches": 2, "judged": 44, "picked": 9,
               "regret": 6, "negative": 3, "rejected": 35,
               "missing_count": 0 },
    "batches": [
      { "index": 0, "article_ids": ["P1","P2","P3"],
        "sentence_count": 31,                              // ≤35
        "attempts": 1, "truncated": false,
        "picked": ["P2_S1","P3_S2"] },
      { "index": 1, "article_ids": ["P4","P5"],
        "sentence_count": 13, "attempts": 1, "truncated": false,
        "picked": ["P4_S1"] }
    ]
  },
  "filter_funnel": { "surviving_candidates": [ { "source_kind": "zhihu_argument",
                     "content_type": "answer", "votes": 320 }, … ] },
  "final_output": { "cards": [ { "n": 1, "source_key": "P1", … } ] }
}
```

读法：

- **`missing_count > 0`**：有句子所属的批次调用/回复失败（重试一次后仍失败）。
  这时 gate 没有"完整判定"，验收直接 FAIL——不要用"结果看着还行"放过它。
- **`batches[]` 的 `sentence_count`**：单次 DeepSeek completion 的句子数。出现
  `>35` 说明分批上限被绕过，回到 v0.5 的爆 token 风险。
- **`batches[].article_ids`**：单次调用装了几篇文章；`>3` 同样是不合规。
- **`batches[].truncated=true` 或 `attempts=2`**：该批被 `max_tokens` 截断/重试过；
  即使 `missing_count=0` 也要在验收报告里披露。
- **`atomic_pool.sentences` 的长度**是本轮池子总量（v0.5 的 197/154 就在这里），
  和 `stats.judged` 对比可以看出有没有漏判。
- **`final_output.cards[].source_key`** 用来核对"每篇最多 1 张卡"。
- **`filter_funnel.surviving_candidates`** 的顺序就是候选排序的最终顺序。
- v0.6 三用例请分别按 `decision_id` 找文件，**不要**用 `latest_search.json` 签收：
  它只镜像最后一次 search，不区分用例，也无法证明另外两个用例跑过。

## 7. 产物与证据纪律

| 文件 | 内容 | 入库 |
|---|---|---|
| `qa/v06/tests/three-cases.mjs` | harness 源码 | 是 |
| `qa/v06/run-all.ps1` | 一键脚本 | 是 |
| `qa/v06/README.md` | 本文档 | 是 |
| `qa/v06/evidence/results-v06.json` | 断言明细、trace sha、摘要原文 | **否**（含真实 UGC 引文） |
| `qa/v06/evidence/results-v06.log` | 人类可读日志 | **否** |
| `qa/v06/evidence/run-all-v06.log` | 历史 dry-run 汇总日志（21:40，**非本轮证据**；本轮证据见 `results-v06.json` / `.log`） | **否** |
| `logs/traces/*_search_*.json` | 全链路 trace | **否**（`logs/` 已 gitignore） |

> **注意**：`.gitignore` 已经加入 `qa/v06/evidence/`（与 v04/v05 同样处理），所以
> `evidence/` 下的一切——含 results JSON、日志、从 `logs/traces/` 复制过来的 trace——
> 都不会入库。真实 trace 请从 `logs/traces/` 复制到 `qa/v06/evidence/traces/` 留存
> （trace 目录只保留最近 50 个文件，会被轮转）；**不要** `git add -f`，也不要手工
> 把真实 UGC 引文贴进 commit message。

## 8. 零计费检查（可以随便跑，不花钱）

```powershell
node qa\v06\tests\three-cases.mjs --self-test   # 合成 fixture 自检 5 组（3 组应当 PASS / 2 组应当 FAIL）
node qa\v06\tests\three-cases.mjs --dry-run     # 打印计划 + 断言清单，0 次 HTTP
node --check qa\v06\tests\three-cases.mjs       # 语法
wsl -e bash -lc "cd /mnt/d/projects/fanzhesou && /home/chihaya/.local/go/bin/go vet ./... && /home/chihaya/.local/go/bin/go test -race ./..."
node web\tests\check_static.mjs                 # 380 passed / 0 failed（mock）
node web\tests\smoke.mjs                        # 617 checks passed / 0 failed（mock）
```

`go test -race ./...` 会覆盖 `cmd/server/cookies_test.go`（HttpOnly + SameSite=Lax +
`COOKIE_SECURE`）等零成本用例。

## 9. 已知风险 / 需要 release lead 判断的点

1. **「为什么」是硬判据**：Clarify 代码层只拦 `为什么想`（`genericQuestionMarkers`），
   并不会拦所有 `为什么`；本 harness 按发布标准把任何 `为什么` 都判 FAIL。真跑若在此
   项 FAIL，请先看 evidence 里的三题原文：如果问题是"为什么你觉得充电不方便"这种，
   属于标准比代码严；如果确实是"为什么要买"，就是真实回归。
2. **`compare_asymmetric` 的轴表是人工枚举**（A 卡：掉驱动/光追/FSR/画质/功耗/散热/
   二手/折价；N 卡：显存/供电/12VHPWR/返厂/电源/生态/CUDA/噪音）。模型用别的词描述
   同一个硬伤时可能误判 FAIL——evidence 会打印全部 question/chip 单元，按原文判断。
3. **`candidate_order` 依赖 trace 的 `filter_funnel`**：trace 缺失（`TRACE_LOG_ENABLED=false`、
   目录不可写、或 `TRACE_LOG_DIR` 指向别处）会让排序与 planner 断言一起 FAIL。真跑前
   确认 `.env` 里 `TRACE_LOG_ENABLED=true`（默认就是 true）。
4. **`mode_correct` / `cards_and_points` 是追加断言**：v0.6 契约没把"mode 必须是
   compare"写进 spec，但三个用例的预期是给定的，判错就是规划回归。
5. **真实运行不要重试**：一次真实跑失败就停下，保留证据、修代码后整包重跑；
   单用例 `--only` 诊断会花掉该用例的调用，预算断言保持未判定。

## 10. 相关文档

- `docs/RELEASE_CHECKLIST_v0.6.md` — v0.6.0 发布清单（annotated `v0.6.0` 已创建，指向最终 docs commit）
- `docs/ACCEPTANCE_REPORT.md` — v0.6.0 QA PASS 段落（35/35、13/16、3 用例 5/4/5 卡点）
- `docs/METRICS_REPORT.md` — v0.6.0 段落（要引用的 trace 字段清单）
- `qa/v05/README.md` — v0.5 的零计费 gate 与两用例历史（历史，不是 v0.6 证据）
- `deploy/DEPLOY.md` — Linux 单机部署（nginx `proxy_buffering off; proxy_read_timeout 300s;`）

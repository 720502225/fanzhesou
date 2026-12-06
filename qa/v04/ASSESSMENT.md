# v0.4 evidence assessment — code vs model/prompt

**Status: QA PASS（202/0）/ P0 = ACCEPTED RISK / NOT ROTATED（owner keeps existing keys）/ `v0.4.0` tag ships with this docs commit.** 最终两用例
真实运行 202/0，台账 11/16；零计费 246/0。Owner 于 2026-12-06 决定沿用现有 DeepSeek / 知乎凭据、
不轮换，风险由 owner 接受；QA 未独立验证凭据状态。`.env` 未修改（mtime 2026-12-05 17:28），PID 67340
使用现有 key 正常服务。发布说明必须保留该接受风险项。下方 §1–§7 保留为 22:19–23:10 预修复运行的**历史分析**；
最终状态以本更新与本目录 `README.md` 为准。

## Final update (2026-12-06)

- **最终真实运行**（`results-final-real-v04.json` + `final-real-v04-final8.log`）：
  **202 passed / 0 failed / 0 skipped**，`status=complete`。GPU compare 118/118
  （8 卡 A4/N4，6 点 A3/N3，hit3/uncertain3，6 栏反悔代价；cold 18760ms / warm
  27ms / cancel 17ms；`llm_calls=4`、`gap_calls=2`、片段 10 字、回复 119/125）；
  vacuum buy 78/78（6 卡、3 点全 hit、3 栏；cold 16765ms / warm 24ms / cancel
  15ms；`llm_calls=4`、`gap_calls=2`、片段 12 字、回复 103/86）。新增 6+5 =
  **11/16**（知乎 9 + 全网 2）；0 孤儿 `evidence_ids`、0 citation mismatch、
  0 console/page error；warm/cancel 0 消耗。
- **review/评论口径**：GPU N 卡有 2 张 `zhihu_comment` 救援卡，来源标题本身是
  导购式提问；quote 取自评论区（`source_kind=zhihu_comment`），UI 用中性标题
  渲染。最终运行没有 `zhihu_argument` / `global` 的测评/导购卡；vacuum 没有。
  修复前历史运行中，vacuum 曾有 1 张 P8 导购正文卡未被 harness 报出，人工复核
  发现后补强了导购词/正文守卫。
- **零计费最终**（`run-all-final.log`）：static-contract 51/0、go-overlay
  10/0、browser mock 168/0、metrics-dryrun 17/0 = **246/0**，
  `ZERO-BILLABLE QA: PASS`，并重算 `METRICS_v04_DRYRUN.json`；
  `web/tests/check_static.mjs` 322/0（本轮复跑），`smoke.mjs` 272/0（2026-12-06
  复跑；日志在 ignored 的 `web/_evidence/smoke-final.log`）。
- **午夜配额日修复**：`/healthz` 新增 `quota_date`（服务端本地日），harness 用它
  取台账日。早前 00:0x 运行报“0 新增”只是因为读到 UTC 前一日计数；最终运行
  `date_key=2026-12-06` 与 `health.quota_date` 一致。此点取代 §5 的“按服务端
  UTC 时间推导台账日”。
- **更正旧根因**（与 §2/§5 不一致处以此为准）：孤儿由后端完整列表 `replace:true`
  刷新修复，Web 收到 replace 时整表替换，非 replace 的 append 才按 `n` 合并——
  不是“前端按 `evidence_id` 重建”；badge 计数是 harness DOM 作用域修正
  （`.regret-point`），前端 badge 未改；max-rounds 是 harness 正则要求分号。
- **P0 = ACCEPTED RISK / NOT ROTATED**：owner 于 2026-12-06 决定沿用现有 DeepSeek / 知乎凭据、
  不轮换，风险由 owner 接受；QA 未独立验证凭据状态。P1（verifier 注入/grounding）与
  Q-1（身份/header/QuestionID）已修复并有测试覆盖；`go vet` + `go test -race` 2026-12-06 复跑通过。
  `.env` 未修改（mtime 2026-12-05 17:28），PID 67340 使用现有 key 正常服务。QA 结论
  `QA PASS（202/0）`；`v0.4.0` tag 随本次文档提交，发布说明必须保留该接受风险项。
- §6 的 next action 1–5 已执行（final8 即那次整包复跑 + 零计费复跑）；P0 由 owner 接受风险，
  文档不再写轮换/重启待办。

## 1. What actually happened

| Time (local) | Decision | Observed | Evidence |
|---|---|---|---|
| 22:19 | `95471a29...` | compare: A卡 2 points, N卡 1 point; 8 cards; harness crashed at the 400 reader step before JSON was written | `qa/v04/evidence/final-real-v04.log` |
| 22:24 | `f877724b...` | compare: A卡 2 points, **N卡 0 points, 0 cards**, 5 cards total; 41/43 checks | `results-final-real-v04-gpu-first.json` |
| 22:39 | `6e9d...` | buy: 3 points, 6 cards, 39/39 | `results-final-real-v04-vacuum-pass.json` |
| 22:40 | `48336298...` | compare: A卡 2, N卡 2, 8 cards, 43/43 — **but N卡 evidence is buying-guide content** | `results-final-real-v04-gpu-pass.json`（当时曾复制为 `results-final-real-v04.json`；现已被 final8 覆盖） |

The original harness failure was **not only a 400px navigation bug**. After the
browser step was fixed, the compare case still failed legitimately on the v0.4
contract: N卡 had no validated regret point and no N卡 evidence group.

## 2. Root cause: code/retrieval, not "the model refused to write N卡"

The generator prompt already requires `compare: 每个选项各输出2-3条` and forbids
fabrication. The model correctly produced no N卡 point when the atomic pool had no
valid N卡 personal-experience sentence. Three code defects made that pool empty
and kept it empty:

1. **Gap-query starvation (deterministic).** `computeGaps` appended both of the
   first deficient option's plan queries (A卡) before N卡, and
   `normalizeGapQueries` capped the incremental round at 2. Because A卡 was also
   missing money/time cost evidence, the two gap slots were spent on A卡 even
   though A卡 already had 2 points. The f877 run's `verification.gap_queries`
   were both A卡 (`A卡 开光追 FSR 画质糊 后悔`, `A卡 掉驱动 游戏闪退 折腾 劝退`).
   The option with **0 points never got its own gap query**. This is the direct
   cause of the N0 failure, not a prompt failure.
2. **Plan query order.** `plan.queries()` emitted `A1,A2,N1,N2` despite its
   comment saying options alternate. Clarify's pre-probe reuse drops `queries[0]`,
   leaving one A angle and two N angles, so the two sides are unbalanced before
   the gap round even starts.
3. **Review/ad classifier gaps.** The N卡 pool had shopping-guide material that
   the classifier missed. `reviewWords` did not cover `选购推荐 / 显卡选购 /
   天梯图 / 深度体验报告 / 首选`, so guide bodies entered the atomic pool as
   `zhihu_argument`. `fillMissingPoints` can only fill an option from valid pool
   sentences; with only guides available it could not produce an honest N卡 point.

A fourth defect appears in the older A2/N1 run: its single N卡 point cited cards
titled "amd显卡掉驱动怎么解决?". The option named in the text is A卡/AMD, but the
card was labeled N卡 because the old `optionNamedIn` only matched the full
expanded string (`AMD Radeon 显卡`), not the `AMD` alias. So even the "1" was not
a valid N卡 experience.

## 3. Why the 43/43 and 39/39 "passes" are false positives

The later green runs are not evidence that the N卡 problem was solved:

- `results-final-real-v04-gpu-pass.json` N卡 cards 5-8:
  - "2026年10月显卡选购推荐 - 知乎" x2
  - "26年3月,什么显卡值得买?(含天梯图) - 知乎" x2
  These are buying guides, not personal regret posts, and directly violate the
  v0.4 rule "测评/导购/广告正文已经被剔除；只能引用池中真实个人经历句子".
- `results-final-real-v04-vacuum-pass.json` cards 1-2:
  - "科沃斯T90S Pro扫地机器人深度体验报告|扫拖机器人为什么首选滚筒洗地?
    科沃斯的滚筒强在哪? - 知乎"
  This is a promotional review, same violation.
- The old harness only checked a narrow title regex (`推荐榜|选购指南|横评...`),
  so it missed both; it also had no per-option evidence/cost check that could
  distinguish "2 N卡 points" from "2 guide snippets".

So the sequence is: **false negative** at 22:24 (real contract failure, code
caused) -> **false positive** at 22:40 (contract violation masked by classifier +
harness gaps). Neither is signable.

## 4. Fixes now present and independently verified

The parent's latest tree contains:

- planner `queries()` interleaving (`maxQueries` loop): A1,N1,A2,N2;
- `computeGaps` zero-point priority and one planned query per deficient option
  (`deficient`, `count == 0`), still capped at 2;
- `reviewTitlePhrases` + `reviewTitlePairs` (选购推荐/显卡选购/装机推荐/天梯图/
  深度体验报告/体验报告/首选/值得买 pairs), applied title-only;
- classifier regression tests in the repo's own engine tests;
- `finalizeBuild` now returns updated verification stats (six values), and the
  package compiles again.

Independent zero-billable confirmation:

- **Go overlay: 10/10 pass** (`TestV04CompareQueriesInterleaveOptions`,
  `TestV04GapQueriesBalanceBothOptions`, `TestV04FillMissingPointsFillsMissingOption`,
  `TestV04Level1RejectsCrossOptionEvidence`,
  `TestV04FinalizeBuildKeepsCoverageAndSixCostColumns`,
  `TestV04HonestUnsourcedCostSurvives`,
  `TestV04ReviewClassifierRejectsBuyingGuideTitles`, `TestV04MaxCards`, plus the
  existing engine/search suites).
- **Browser mock: 168/168 pass** (real web UI, `?mock=1`, compare + buy, ten
  actual chat rounds, dynamic chips, reader fragment 10-24, 400 sheet, six cost
  columns, no external network).
- **Metrics dry-run: 16/16 pass**（历史交接值；final 为 17/0）。
- **Static contract: 49 pass / 2 fail（历史；final 为 51/0）.** The only failing
  check was the then-current `results-final-real-v04.json` evidence audit: it
  still contained the stale N卡 buying-guide cards. That was the signature gate
  working; it cleared when the fresh authorized run replaced the file.
- The mock browser also caught a transient `DEFAULT_SUGGESTIONS is not defined`
  crash while the parent was refactoring the suggestion source; the current tree
  uses `turnSuggestions` and the 168-check mock flow (including 10 real rounds)
  passes.

## 5. Harness changes (qa/v04 only)

- partial persistence: per-phase `results-final-real-v04-progress.json`; on any
  failure `results-final-real-v04-partial.json` keeps `status`, `phase`, error,
  every check collected so far, screenshots, and the ledger snapshot;
- `health` is now in the results JSON (and METRICS_RAW), not only metrics;
- Redis ledger day derives from server UTC time (the old harness hardcoded
  `2026-12-05`); this was later replaced by `/healthz.quota_date` — see the
  Final update above.
- exact v0.4 contract: 3-8 cards (buy <=6), 2-3 points per option, 6 cost columns,
  risk hit/avoided/uncertain, avoided **optional**, option attribution guard,
  10-round guard, dynamic chips, fragment 10-24 and native substring,
  warm/cancel zero-call, 400 sheet via `.back-link` back to search;
- review/ad guard: `zhihu_argument`/`global` cards with guide titles fail;
  a `zhihu_comment` card may keep the original guide title because its body was
  excluded and its quote was rescued from the comments (the UI hides that title
  as "该回答下的一条高赞评论"). This prevents a false failure of legitimate
  comment-rescue evidence;
- failure stops further billable cases by default (no retry); `QA_CONTINUE_AFTER_FAIL=1`
  is opt-in.

## 6. Concrete next action for the parent

1. Keep the new classifier/gap fixes; do not weaken the generator prompt to force
   an N卡 point when the pool has no personal experience.
2. Rebuild/restart the backend and clear/ignore the stale evidence (at that time
   `results-final-real-v04.json` was the 22:40 GPU pass; it is now the final
   202/0 run — see the Final update).
3. Run the authorized real GPU compare with the new harness. Accept only if:
   - all cards pass the review/ad guard (no 选购推荐/天梯图/深度体验报告/首选),
   - A卡 and N卡 each have 2-3 points and >=1 card,
   - two evidence groups + two cost groups (6 columns), hit/avoided/uncertain
     rendered; avoided not required,
   - warm cache hit 0 calls, cancel <2s 0 calls, 400 sheet no overflow,
   - ledger delta within `QA_MAX_NEW`.
4. Run the vacuum buy case; accept only 3-6 cards, 3-4 points, 3 cost columns,
   no review cards.
5. Re-run `qa\v04\run-all.ps1`; `static-contract` should turn from 49/2 to
   49/0 when the current evidence is refreshed. Do not sign the stale files.
   （实际 final 为 51/0，见 Final update。）

## 7. Limitations

- （历史）本分析当时没有调用 Zhihu/DeepSeek、没有复跑真实用例；最终 202/0 运行见
  Final update。
- The real harness exercises two chat rounds to control cost; the 10-round guard
  is checked in web+server source and actually exercised end-to-end in the mock
  browser suite.
- Mock evidence is deterministic; real LLM variance remains a residual risk.
- The review-title guard is deliberately conservative; if a genuine post title
  contains a guide phrase, it will be rejected rather than signed. That is the
  intended trade-off for this gate.

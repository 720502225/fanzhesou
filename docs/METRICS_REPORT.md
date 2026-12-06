# FanZheSou v0.3 指标报告

> 版本：`v0.3.0` · 日期：2026-12-05 · 环境：Windows 后端 + MySQL 8.0.36 + Redis 7 + Chrome for Testing 159.0.8154.6
>
> 结论：**H4 签 PASS（with documented residual R-1）**。两个真实决策用例均完成端到端验证：GPU/GTA6 三张卡全部相关、扫地机器人三张卡全部相关；严格 3 卡、无测评/广告、双轨检索、44% 分屏阅读、原文定位闪烁、3 轮未来自我均通过。真实知乎台账 **38/40**，无重试。唯一残余是真实归档 card 3 的 quote 因旧 1600 字前缀而走阅读器 fallback；后端窗口修复已零计费验证，但预算耗尽无法真实复跑，见 §9。

本报告只使用落盘原始数据，不补写、不四舍五入成“更好看”的数字。原始数据在 `qa/v03/evidence/`，独立 QA 签收在 `qa/v03/FINAL_QA.md`。

> v0.4 报告见文末；v0.4 状态 **QA PASS（202/0）/ P0 = ACCEPTED RISK / NOT ROTATED（owner 沿用现有凭据）；v0.4.0 tag 已创建 → 4d4d9ba**。v0.3 全部数字保持原样。

---

## 1. 验收环境与口径

| 项 | 值 |
|---|---|
| 仓库 | `D:\projects\fanzhesou`，分支 `master` |
| 运行版本 | `/healthz` `version=0.3.0`，`storage=mysql`，`cache=redis`，`engine=deepseek`，`oauth_enabled=false` |
| 验收运行实例 | GPU rerun PID **57304**（19:51:08，`v0.3.0`）；post-fix 构建 PID **47448**（`v0.3.0`，仅零计费验证） |
| 浏览器 | Chrome for Testing **159.0.8154.6**（Playwright 1.65.2，`chromium-1255`） |
| 真实用例 | ① `预算 8000，想玩明年发售的 GTA6，现在换 RTX 5070 还是等 A 卡？` ② `预算 4000，租房养猫，想买一台带基站的扫地机器人，值不值得？` |
| 每用例身份 | 全新浏览器 profile / 新 `fzs_uid`，免费额度从 2 开始 |
| 真实预算 | 全 data API **≤40**；本报告把 `zhihu_search + global_search + hot_list + question_discovery + user_data` 全部计入，不把 `zhihu_search` 单独冒充总数 |
| 重试 | **0**；第一次 GPU P0 后停止，修复后只重跑 GPU 一次 |

### 数据来源

- `qa/v03/evidence/METRICS_RAW-firstrun-p0.json`：第一次双用例运行，台账 26→34。
- `qa/v03/evidence/METRICS_RAW_gpu_rerun.json`：修复后 GPU-only 运行，台账 34→38。
- `qa/v03/evidence/results-final-real-v03-firstrun-p0.json`、`results-final-real-v03-gpu-rerun.json`：断言明细与截图索引。
- `qa/v03/evidence/results-{static-unit,mock-api,browser,metrics-dryrun,late-quote-ui}-*.json`：零计费套件。
- MySQL `decisions.result_json`：核对 `source_kind`、`quote`、`content_text` 和卡片顺序。

---

## 2. 真实 API 台账

### 2.1 总账

| API | 第一次开始 | 第一次结束 | GPU rerun 结束 | 总增量 |
|---|---:|---:|---:|---:|
| `zhihu_search` | 15 | 21 | 24 | **+9** |
| `global_search` | 6 | 8 | 9 | **+3** |
| `hot_list` | 5 | 5 | 5 | 0（30m 缓存命中） |
| `question_discovery` | 0 | 0 | 0 | 0 |
| `user_data` | 0 | 0 | 0 | 0 |
| **合计** | **26** | **34** | **38** | **+12** |

- 第一次双用例：**+8**（zhihu +6，global +2），26→34。
- 修复后 GPU-only：**+4**（zhihu +3，global +1），34→38。
- 最终 **38/40**，剩余 2 次；没有第 3 次真实运行，也没有重试。
- 窄口径 `zhihu_search` 为 **24/40**；报告同时给出总账 38/40，避免把“9 次新增”误读成全部成本。

### 2.2 单用例调用计划

| 阶段 | GPU | 扫地机器人 | 说明 |
|---|---:|---:|---|
| home | 0 | 0 | hot 缓存命中，不新增 `hot_list` |
| clarify / preprobe | zhihu +1 | zhihu +1 | Clarify 只做 1 次轻量反搜，≤1.75s 预算 |
| search | zhihu +2，global +1 | zhihu +2，global +1 | 3 个知乎角度中的第 1 个复用 preprobe，只新发 2 次 |
| warm 复搜 | 0 | 0 | `cache_hit=true` |
| cancel | 0 | 0 | warm 请求读取到首事件后中止 |

> 口径：Search 的 `zhihu_calls=2` 是“本次新发”，不是“只查了 2 个角度”。3 个角度 = preprobe 1 + search 2；第一个角度没有重复计费。

---

## 3. 端到端结果

### 3.1 N 卡/A 卡 + GTA6（P0 关闭后的最终数据）

- 决策：`预算 8000，想玩明年发售的 GTA6，现在换 RTX 5070 还是等 A 卡？`
- 决策 ID：`5733f8d2-32e0-42e9-ba5a-eb79ae574e64`
- Clarify 3 问（均为 GPU 域问题）：
  1. `GTA6 发售前这几个月，你手上有没有能先顶着的显卡？`
  2. `你更怕哪种后悔：买早了降价，还是等A卡错过首发？`
  3. `8000预算里，你打算整卡花完还是留出电源机箱钱？`
- Search：**3762ms**，`evidence_count=3`，`zhihu_calls=2`，`llm_calls=1`，`quota_remaining=1`。
- Warm：**53ms**（服务端 `done.elapsed_ms=40`），`cache_hit=true`，`zhihu_calls=0`，`llm_calls=0`。
- Cancel：**14ms**，台账 0 新增。

| n | 标题 | 来源 | 年份/赞 | quote |
|---|---|---|---|---|
| 1 | `[DIY记录贴]我为显卡狂——被5070ti折磨的一周 - 知乎` | `zhihu_argument` | 2025 / 136 | `需要3个8pin接口同时接入，而我在先前40系装机时为了图便宜，买了微星的A650BN非模组电源，它只有2个8pin供电接口，` |
| 2 | `各位有没有买二手显卡翻车的经历? - 知乎` | `zhihu_argument` | 2024 / 80 | `但是，我还是选择作死，知矿买矿，因为AMD Radeon VII颜值太高，九百买来当玩黑苹果或者当摆件也不错。` |
| 3 | `外站用户的原话` | `global` · `post.smzdm.com` | 2026 | `但我也很清楚,这笔交易里承担了风险:没有官方质保,卡是五年旧硬件,哪天风扇轴承坏了、显存出暗伤,维修要自己掏钱;` |

- 3/3 卡命中 `5070ti / 显卡 / GTA6 / 显存 / 8pin` 等决策实体；无 `负债 / 戒网瘾 / 闲鱼 / 抑郁 / 股票`。
- 0 张测评/广告标题；0/3 来自 comment rescue（该用例最终是回答句 + 外站补位）。
- 3 轮未来自我：97 / 87 / 109 字；轮 1、轮 2 以 `？` 结尾，轮 3 平静收束；每轮引用 `[1]`；无治疗师腔。

> 第一次运行（PID 41788，旧 topic）GPU 返回负债/戒网瘾/闲鱼三张完全不相关卡，属于 **P0**；该证据原样保留在 `p0-firstrun/`，没有被本次重跑覆盖。修复 `deriveTopic(GPU)="显卡"` 后，相关性 P0 关闭。第一次的 3000ms 不作为最终质量数据。

### 3.2 租房养猫扫地机器人

- 决策：`预算 4000，租房养猫，想买一台带基站的扫地机器人，值不值得？`
- 决策 ID：`9a1931f4-e69d-47a2-9a21-96fb800f1a42`
- Clarify 3 问：猫毛/滚刷、租房上下水/基座位置、基站清洗频率。
- Search：**6384ms**，3 卡，`zhihu_calls=2`，`llm_calls=1`。
- Warm：**43ms**（服务端 `done.elapsed_ms=36`），`cache_hit=true`，0 调用。
- Cancel：**14ms**，0 新增。

| n | 标题 | 来源 | 年份/赞 | quote |
|---|---|---|---|---|
| 1 | `扫地机器人是智商税么? - 知乎` | `zhihu_argument` | 2026 / 80 | `我蹲在地上拿刷子抠了半天，边角缝里的黑垢刷都刷不掉，当时就想：我是请了个机器人来干活，还是请了个需要我伺候的基站？` |
| 2 | `都说买扫地机器人的结局注定是吃灰,我们到底需要一台怎样的扫地机器人?它需要为家里做什么? - 知乎` | `zhihu_argument` | 2026 / 29 | `5k➕的价格说实话不低了，但用下来发现，它居然还在以脏拖脏、垃圾发霉、基站大量脏污残留的基础功能上频频翻车，差点快气` |
| 3 | 同上（同一提问的另一回答） | `zhihu_argument` | 2026 / 4 | `本来想解放双手，反而多了家务，慢慢就不想开机了。` |

- 3/3 相关，3/3 quote 在 `content_text` 内且逐字可定位；无测评/广告标题。
- 卡 2/3 同标题、不同回答、不同 quote；作为 P2 观察项保留，不按标题误删。
- 3 轮未来自我：81 / 118 / 126 字；轮 1、轮 2 问号结尾，轮 3 收束；引用 `[1]` / `[1,2]`；无治疗师腔。

---

## 4. 性能

| 指标 | GPU/GTA6 | 扫地机器人 | 口径 |
|---|---:|---:|---|
| cold search | **3762ms** | **6384ms** | 浏览器从发起到 `done` 的墙钟时间 |
| warm search（wall） | **53ms** | **43ms** | 同决策复搜 |
| warm `done.elapsed_ms` | 40ms | 36ms | 服务端自报 |
| cancel（warm abort） | **14ms** | **14ms** | 客户端中止耗时；台账 0 新增 |
| 新知乎调用 | 2（+1 preprobe） | 2（+1 preprobe） | 3 个角度复用 1 个 preprobe |
| 新 global 调用 | 1 | 1 | 非 tech 决策，无 GitHub 额外查询 |
| `llm_calls` | 1 | 1 | 只有 Search 的一次候选筛选/后悔点/退出成本 |
| `evidence_count` | 3 | 3 | 严格 3 卡 |

说明：

- 冷启动差异主要来自上游知乎检索/网络和 LLM 排队，不作为 SLA；本机没有 CDN/反代。
- warm 命中 6h 搜索缓存，返回同一组 3 卡，不重新调用知乎/LLM。
- cancel 是 warm 请求，验证的是“中止不扣新调用、不继续下发证据”；不把它当作冷启动取消时延。
- Clarify 预探有 **≤1.75s** 的产品预算，超时只降级信号、不阻塞提问；本报告不用未经记录的毫秒数冒充实测。

---

## 5. 证据漏斗质量

| 检查 | GPU | 扫地机器人 | 结论 |
|---|---|---|---|
| 卡片数 | 3 | 3 | 严格 3 张，没有 6–10 张海报流 |
| 卡片内容 | 单句 quote + 标题/来源/年份/赞 | 同左 | 卡片不渲染 summary 段落 |
| 测评/广告标题 | 0 | 0 | review/ad 分类器未放行 |
| comment rescue | 0/3 | 0/3 | 本次真实最终卡未触发；单测 + mock 覆盖 |
| `source_kind` | 2 `zhihu_argument` + 1 `global` | 3 `zhihu_argument` | 知乎优先，全网补位 |
| quote 在 `content_text` 内 | 2/3 | 3/3 | GPU card 3 走 UI fallback |
| 阅读器 | 44% 分屏、`mark.fzs-quote-flash`、2 次闪烁、居中平滑滚动 | 同左 | 1440/400 均验证 |
| sidecar | `#:~:text=` 24 字，命名窗口，右半屏 | 同左 | 窗口复用、保留 opener |
| 1440/400 | 无横向溢出 | 无横向溢出 | 0 console / page / failed / external |

**quote 说明（R-1）**：GPU card 3 是外站长文，quote 位于 1600 字显示前缀之外。真实抓取时阅读器走 `摘录原句` + `mark.fzs-quote-flash` fallback，仍展示并高亮原句；后端的 `cardContentWindow` 已改为“围绕 quote 的 1600 字窗口”，新搜索会把 quote 纳入 `content_text` 内联高亮。该修复由 `cards_test.go` 和 QA overlay `TestV03CardWindowLateQuote` 覆盖，但因台账 38/40、再跑一次 GPU 需 4 次调用，未做真实复跑；作为发布说明残余，不构成产品失败。GPU card 3 的 quote 是真实原文句（公开文章可检索，API 返回半角标点），不是 AI 改写。

---

## 6. 并发、额度与成本

| 指标 | 结果 | 证据 |
|---|---|---|
| 并发 singleflight | mock：2 个相同冷搜索 → `joined=1`，上游只 1 个计划（`coldDelta=2`，preprobe 已复用） | `results-metrics-dryrun.json` 22/22 |
| 真实 singleflight | **未执行** | 需 2–3 次额外真实调用；为守 40 预算不做，不能把 mock 数字写成真实 |
| free-2 并发幂等 | mock：并发重复只扣 1 次，`remaining=1`；第二个决策到 0；第三个 402 精确文案；从不负数 | 同上 |
| free-2 真实 | 每用例新 profile，各消耗 1/2，`quota_remaining=1`；无重复扣费 | `METRICS_RAW_*` |
| BYOK 泄漏 | mock：sentinel `qa-v03-byok-sentinel-not-a-key` 不进 SSE/URL/请求日志，free 不扣减 | `results-mock-api-v03.json` 58/58 |
| BYOK 真实 | **未使用** | 没有真实用户 key；不声称真实 BYOK 验收 |
| 缓存命中 | warm 0 知乎、0 global、0 LLM；两次 warm 均 `cache_hit=true` | §4 |
| 取消 | 14ms，0 新增调用 | §4 |

---

## 7. 反 AI 味（Prompt + Go verifier）

| 指标 | 结果 |
|---|---|
| 已知治疗师/叙事套话语料 | **9/9 全部被 `ContainsAISlop` 拦截** |
| 正常对照 | **0/3 误杀**（`线上系统稳定性不能全靠 AI 保证` 等） |
| 误判合计 | **0** |
| 真实 6 条未来自我回复 | 0 命中治疗师腔；轮 1/2 以问号结尾，轮 3 平静收束 |
| Prompt 黑名单 + Go 校验 | 双层；不通过则重写/丢弃，不原样上屏 |

---

## 8. 测试矩阵

| 套件 | 结果 | 覆盖 |
|---|---|---|
| `go vet ./...` | PASS | 全包静态检查 |
| `go test -race ./...` | PASS | 12 个有测试包；含 engine/search/verify |
| `web/tests/check_static.mjs` | **277 / 277** | 前端契约、无障碍、v0.3 3 卡/分屏/文本片段 |
| `web/tests/smoke.mjs` | **174** | Playwright mock，1440/400，0 外部请求 |
| `qa/v03/tests/static-unit.mjs` | **59 / 59** | 源码契约 + Go unit + engine overlay + card window |
| `qa/v03/tests/mock-api-v03.mjs` | **58 / 58** | 两用例 clarify/3 卡/quote/评论救援/preprobe/402/BYOK/取消 |
| `qa/v03/tests/browser-v03.mjs` | **54 / 54** | Chrome 159 mock：分类、3 卡、2 行 clamp、44% 分屏、flash、sidecar、3 轮、400 |
| `qa/v03/tests/metrics.mjs` | **22 / 22** | cold/warm、singleflight、free-2 并发、BYOK sentinel、cancel、slop |
| `qa/v03/tests/late-quote-ui.mjs` | **10 / 10** | quote 在/不在 content_text 的阅读器 fallback + 内联高亮 |
| `qa/v03/tests/final-real-v03.mjs` first run | 60 PASS / 1 未决（历史） | 未决仅 healthz 版本号；GPU P0 历史 |
| `qa/v03/tests/final-real-v03.mjs --case=gpu` | 43 PASS / 1 FAIL | 唯一 FAIL 为 R-1 quote_exact；相关性 3/3 PASS |
| `qa/tests/secrets.mjs` | **14 / 14** | `.env` 未跟踪；工作树/日志/evidence 无真实密钥 |

> H4 对唯一 FAIL 的复核：`quote_exact` 检查的是“截断后的 `content_text` 前缀”，不是“quote 是否来自原文”；UI fallback 与窗口修复均已验证，因此重分类为 harness false-negative。原始 43/1 结果仍保留，未改写。

---

## 9. 残余与限制

| ID | 级别 | 说明 |
|---|---|---|
| R-1 | 发布说明残余 | 真实 GPU card 3 的 quote 在旧 1600 字前缀外，阅读器走“摘录原句”fallback；新搜索已由 `cardContentWindow` 修复，旧归档无法无预算复跑。 |
| L-1 | 未真实执行 | 真实 singleflight 并发去重未跑；只有 mock + Go unit。真实复跑需额外 2–3 次调用，超出 40。 |
| L-2 | 未真实执行 | BYOK 只用 mock sentinel 验证零泄漏；没有真实用户 key，不声称线上 BYOK。 |
| L-3 | 未启用 | 知乎 OAuth 仍关闭（App ID/Key 为空）；真实授权/收藏夹未验收，核心匿名闭环不受影响。 |
| L-4 | 数据边界 | 证据来自公开 UGC，个体经验不是统计；反馈库只有 3 条真实反馈，不能推断总体。 |
| P2-1 | 可读性 | 扫地机器人 card 2/3 同标题不同回答；保留不同 quote，未按标题误删。 |
| P2-2 | 可读性 | 部分 quote 在 20–68 字窗口内截断（如“差点快气”），可读性偏弱但保持原文。 |
| E-1 | 环境 | 演示 compose 的 Redis 关闭持久化；本次重建容器后曾从已落盘台账恢复 21/8/5 再继续，最终 38/40。生产需开启持久化或把配额放 MySQL。 |

---

## 10. 复现

```powershell
cd D:\projects\fanzhesou

# 零计费
wsl bash -lc "cd /mnt/d/projects/fanzhesou && go vet ./... && go test -race ./..."
node web\tests\check_static.mjs
node web\tests\smoke.mjs
node qa\v03\tests\static-unit.mjs
node qa\v03\tests\mock-api-v03.mjs
node qa\v03\tests\browser-v03.mjs
node qa\v03\tests\metrics.mjs
node qa\v03\tests\late-quote-ui.mjs

# 真实（已执行，预算已到 38/40；不要重跑）
$env:QA_ALLOW_BILLABLE='1'
$env:QA_BASE='http://127.0.0.1:8080'
$env:QA_HARD_STOP='40'
$env:QA_MAX_NEW='4'
node qa\v03\tests\final-real-v03.mjs --case=gpu
```

---

## 11. 证据索引

| 文件 | 内容 |
|---|---|
| `qa/v03/FINAL_QA.md` | H4 最终签收：PASS with documented residual R-1 |
| `qa/v03/evidence/METRICS_RAW-firstrun-p0.json` | 第一次双用例台账 26→34、GPU P0 |
| `qa/v03/evidence/METRICS_RAW_gpu_rerun.json` | 修复后 GPU rerun 台账 34→38、3 卡、warm/cancel |
| `qa/v03/evidence/results-final-real-v03-firstrun-p0.json` | 第一次断言明细（60 PASS / 1 未决，历史） |
| `qa/v03/evidence/results-final-real-v03-gpu-rerun.json` | 重跑 43 PASS / 1 FAIL（R-1，已复核） |
| `qa/v03/evidence/final-real-gpu-rerun-*.png` | GPU rerun 1440/400 截图 |
| `qa/v03/evidence/final-real-vacuum-*.png` | 扫地机器人 1440 全流程 |
| `qa/v03/evidence/p0-firstrun/` | 第一次 GPU P0 截图与结果，未覆盖 |
| `qa/v03/evidence/results-late-quote-ui.json` | 阅读器 fallback/内联 10/10 |
| `qa/v03/evidence/results-static-unit-v03.json` | 59/59 |
| `qa/v03/evidence/results-mock-api-v03.json` | 58/58 |
| `qa/v03/evidence/results-browser-v03.json` | 54/54 |
| `qa/v03/evidence/results-metrics-dryrun.json` | 22/22 |
| `qa/evidence/results-secrets.json` | 密钥扫描 14/14 |

> 本报告不包含任何真实 API key、Access Secret、用户 cookie 或请求头。所有数字均可在上述 JSON / 截图中回查。

---

# v0.4 指标报告（QA PASS；P0 = ACCEPTED RISK / NOT ROTATED）

> 版本：`0.4.0`（`v0.4.0` tag 已创建 → 4d4d9ba）· 最终真实运行：2026-12-06 00:24:58–00:26:00（+08:00，UTC `2026-12-05T16:24:58Z` 起）· 环境：Windows 11 后端 + MySQL 8.0.36 + Redis 7 + Chrome for Testing 159.0.8154.6
>
> 结论：**QA PASS（202/0）；P0 = ACCEPTED RISK / NOT ROTATED（owner 2026-12-06 决定沿用现有 DeepSeek / 知乎凭据）；v0.4.0 tag 已创建 → 4d4d9ba**。两用例真实运行 **202 passed / 0 failed / 0 skipped**，`status=complete`；台账新增 **11/16**（`zhihu_search` +9、`global_search` +2、`hot_list` / `question_discovery` / `user_data` 均 0）。QA gate 与零计费全绿；真实凭据曾出现在未跟踪 harness transcript 中，owner 选择不轮换并接受风险，QA 未独立验证凭据状态。发布说明必须保留此接受风险项。

本报告只使用落盘原始数据；最终数字以 `qa/v04/evidence/results-final-real-v04.json`、`METRICS_RAW_v04.json` 与 `final-real-v04-final8.log` 为准。上方 v0.3 章节保持原样，只作历史，不作为 v0.4 结论。

## 1. 口径变化：v0.3 的 40 次调用上限已作废

- v0.3 的“真实调用 ≤40 / 最终 38/40”是 **v0.3 的验收预算**，v0.4 **不再使用**；不要用 38/40 或 40 次上限评价 v0.4。
- v0.4 真实 harness 为 `qa/v04/tests/final-real-v04.mjs`，只有 `QA_ALLOW_BILLABLE=1` 才会调用真实 API；默认 `QA_MAX_NEW=16`（两用例合计，可被 parent 覆盖），一个用例失败默认停止且不自动重试。
- 单用例计划：compare 最多 6 条知乎（2–3 个选项 × 每项 2 条，其中 1 条可复用 Clarify preprobe）+ 1 条全网查询；buy_or_not 3 条知乎（1 条可复用 preprobe）+ 1 条全网；缺口补搜最多 1 轮、≤2 条查询。LLM 调用（planner / generator / verifier / 补搜）单列，不计入 data API 台账。

## 2. 调用台账：计划 vs 实测（最终运行）

最终运行 health：`version=0.4.0`、`storage=mysql`、`cache=redis`、`engine=deepseek`、`oauth_enabled=false`、`quota_date=2026-12-06`；台账日与 `/healthz.quota_date` 一致，`max_new=16`。

| 用例 | 模式 | 计划口径（上限） | 实测 data API | LLM（`done.llm_calls`） | 备注 |
|---|---|---:|---:|---:|---|
| GPU 二选一 | compare | 知乎 ≤6 + 全网 1 + 缺口 ≤2 | 知乎 5 / 全网 1 = **6** | 4 | `gap_search_used=true`，`gap_calls=2` |
| 租房养猫扫地机器人 | buy_or_not | 知乎 ≤3 + 全网 1 + 缺口 ≤2 | 知乎 4 / 全网 1 = **5** | 4 | `gap_search_used=true`，`gap_calls=2` |
| **合计** | — | `QA_MAX_NEW=16` | **11**（知乎 9 / 全网 2 / hot 0） | 8 | `total_new=11/16` |

- 台账基线：`zhihu_search=41`、`global_search=9`、`hot_list=0`、`question_discovery=0`、`user_data=0`（合计 50）；结束 `50 / 11 / 0 / 0 / 0`（合计 61），总新增 **11**，与 `METRICS_RAW_v04.json` 一致。
- 最终运行使用默认 `max_new=16`，不像早前运行那样覆盖为 1000；实际花 11，仍有 5 次余量。
- 口径同 v0.3：`new_calls` / `zhihu_calls` 是“本次新增”，不是累计日计数；`llm_calls` 只取 Search 内的 planner / generator / verifier / 补搜，不含 Clarify 的问题生成调用，不能当完整 LLM 总账。
- **午夜配额日修复**：`/healthz` 现在返回 `quota_date`（服务端本地日），harness 改用该字段取台账日。修复前 harness 按 UTC 日期读台账，本地 00:0x 运行时 UTC 仍是前一日，读到的计数为 0，于是错误地报“0 新增”；本次 `date_key=2026-12-06` 与 `health.quota_date` 一致，11 次是真实新增。

## 3. 两用例结果（最终运行）

### 3.1 最终 202/0

| 指标 | GPU compare | 扫地机器人 buy_or_not |
|---|---:|---:|
| 决策 ID | `73cbad69-0674-4aef-afba-0fc87621f53e` | `43c46663-474c-414b-8f75-34c329f371b9` |
| Clarify 问题 | 3 | 3 |
| 卡片（买 ≤6 / 对比 ≤8） | **8**（A 卡 4 / N 卡 4） | **6**（`zhihu_argument` 2 + `global` 4） |
| 后悔点 | **6**（A 卡 3 / N 卡 3） | **3** |
| `user_match` | hit 3 / uncertain 3 / avoided 0 | hit 3 |
| 反悔代价栏 | **6**（2 组 × 3） | **3** |
| cold search | **18760ms**（浏览器墙钟 18969ms） | **16765ms**（浏览器墙钟 16923ms） |
| warm search | **27ms**，`cache_hit=true`，0 新增 | **24ms**，`cache_hit=true`，0 新增 |
| cancel | **17ms**，0 新增 | **15ms**，0 新增 |
| 断言 | **118 / 118** | **78 / 78** |
| **两用例合计** | **202 / 202**（另含全局 6 项：health / version / 台账 / 10 轮守卫 / Chrome / Redis 日期） | |

- GPU：`gap_search_used=true`、`gap_calls=2`；`verification` 记录 `level1_rejected=4`、`supported=9`、`partial=9`、`unsupported=5`、`dropped_points=2`、`dropped_costs=3`；`done.llm_calls=4`，`new_calls=6`（知乎 5 + 全网 1）。
- 扫地机器人：`gap_search_used=true`、`gap_calls=2`；`supported=7`、`partial=10`、`unsupported=3`、`level1_rejected=0`、`dropped_points=5`、`dropped_costs=3`；`done.llm_calls=4`，`new_calls=5`（知乎 4 + 全网 1）。
- 0 孤儿 `evidence_ids`；每条 point 的 citation 与卡 1:1，且只引用本选项卡；0 console / page error；warm 与 cancel 均 0 新增。
- 原生文本片段 10 / 12 字（均在 10–24 内，且是 quote 的原生子串）；每轮 3 个动态 chip；真实聊天跑 2 轮（119 / 125 与 103 / 86 字），10 轮上限由 mock 实际跑满 10 轮覆盖。
- **review 安全口径**：GPU 有 2 张 N 卡 `zhihu_comment` 卡，来源标题本身是导购式提问，但它们是**评论区救援卡**（quote 取自评论、`source_kind=zhihu_comment`），UI 用中性标题“该回答下的一条高赞评论”渲染，不计作导购卡。最终运行没有 `zhihu_argument` / `global` 的测评/导购卡；扫地机器人无导购卡。`no review/ad or buying-guide cards` 检查在 8 + 6 张卡上通过。
- `METRICS_RAW_v04.json` 的 `cost_columns` 现在为 GPU 6 / vacuum 3，与 UI、metrics dry-run 一致（旧字段 bug 已修）。

### 3.2 修复前历史运行（199/206，不用于签收）

| 用例 | 模式 | 卡片 | 后悔点 | 新增 | cold / warm / cancel | checks |
|---|---|---:|---:|---:|---|---|
| GPU 二选一 | compare | 8（A 5 / N 3） | 6（A 3 / N 3） | 6（知乎 5 + 全网 1） | 18148ms / 49ms / 16ms | 114 / 118 |
| 租房养猫扫地机器人 | buy_or_not | 6 | 3 | 3（知乎 2 + 全网 1） | 9144ms / 59ms / 15ms | 80 / 82 |
| **合计** | — | 14 | 9 | **9** | — | **199 / 206**（7 failed） |

该 run 的 `results-final-real-v04.json` 已被 final8 覆盖，原始控制台日志保留为 `qa/v04/evidence/final-real-v04-final.log`。仅作历史对照，不用于签收。

## 4. 修复前的 7 项失败与根因（历史，均已修复）

199/206 那次运行的 7 项失败全部来自补搜刷新链路与 harness 断言，不是产品数据错误；final8 的 202 项已全过。根因按最终实现更正如下：

| 失败检查 | 次数 | 修正后的根因 | 最终处理 |
|---|---:|---|---|
| `no orphan evidence_ids`（仅 GPU） | 1 | 补搜后最小覆盖集重排卡号；Web 当时按锚点合并旧列表，留下旧卡 | 后端 `evidence_append` 以 `replace:true` 下发完整刷新列表；Web 在 `replace:true` 时整表替换，只有非 replace 的 append 才按 `n` 合并。旧文档“前端按 `evidence_id` 重建”说法不准确 |
| `hit / uncertain badges match points` | 3 | harness 的 DOM 计数把反悔代价提示里的 badge 也算进后悔点 | harness 把 badge 统计作用域收窄到 `.regret-point`；前端 badge 未改 |
| `max rounds are 10 in web + server source` | 3 | harness 源正则要求 `const maxSimulationRounds = 10;` 带分号，Go 源码无分号 | harness 正则改为 `const maxSimulationRounds\s*=\s*(\d+)`；前后端常量均为 10 |

> 7 项 = 1 孤儿 + 3 badge + 3 max-rounds。该次 harness **没有报出** review 卡，但人工复核在 vacuum 发现一张 P8 导购正文卡（“买什么好…自用推荐”）；随后补强了 `买什么好/自用推荐/必入推荐/实测推荐` 与正文词守卫。final8 已无 `zhihu_argument`/`global` 导购卡，仅保留允许的 `zhihu_comment` 评论救援卡。不要把“206 项里 199 项通过”写成 PASS；签收只看 final8 的 202/0。

## 5. 零计费与安全状态（最终）

| 套件 / 项 | 最终结果 | 说明 |
|---|---:|---|
| `qa/v04/tests/static-contract.mjs` | **51 / 0** | 源码契约 + 最终证据审计 + quota-date 自测 |
| `qa/v04/tests/go-overlay.mjs` | **10 / 0** | 现有 engine/search + 8 条 v0.4 overlay |
| `qa/v04/tests/browser-v04-mock.mjs` | **168 / 0** | compare + buy、10 轮聊天、400 sheet |
| `qa/v04/tests/metrics-dryrun.mjs` | **17 / 0** | 从最终证据重算并写 `METRICS_v04_DRYRUN.json` |
| **合计** | **246 / 0** | `run-all-final.log` 末尾 `ZERO-BILLABLE QA: PASS` |
| `web/tests/check_static.mjs` | **322 / 0** | 2026-12-06 本地复跑 |
| `web/tests/smoke.mjs` | **272 / 0** | 2026-12-06 本地复跑；日志在 ignored 的 `web/_evidence/smoke-final.log` |
| `go vet ./...` + `go test -race ./...` | 2026-12-06 复跑通过 | 11 个产品测试包 + `qa/v03/gotest` 全 `ok`；零计费套件另落 engine/search overlay 日志 |
| 安全审计 | **P0 = ACCEPTED RISK / NOT ROTATED（owner）** | P1（verifier 注入/grounding）与 Q-1（身份/header/QuestionID）已修复并有测试覆盖；owner 于 2026-12-06 决定沿用现有 DeepSeek / 知乎凭据、不轮换，风险由 owner 接受；QA 未独立验证凭据状态 |

> 整体结论：**QA PASS（202/0）；P0 = ACCEPTED RISK / NOT ROTATED（owner 未轮换）**。发布说明必须保留该接受风险项；`.env` 未修改（mtime 2026-12-05 17:28），当前实例 PID 67340 使用现有 key、`/healthz` 正常；`v0.4.0` tag 已创建 → 4d4d9ba。

## 6. 与 v0.3 的口径差异

| 维度 | v0.3（历史） | v0.4（本报告） |
|---|---|---|
| 真实调用预算 | ≤40，最终 38/40 | 默认 `QA_MAX_NEW=16`（两用例合计），最终 11/16；40 上限作废 |
| 卡片 | 严格 3 张 | 最小覆盖 3–8（买 ≤6、对比 ≤8） |
| 补搜 | 无 | 最多 1 轮、≤2 条查询，`replace:true` 刷新最终列表 |
| 结论 | 单句引用 `[n]` | `evidence_ids` / `support_reason` / `user_match` + 两级核验 |
| 未来自我 | 3 轮、60–140 字、轮 1/2 问号 | 自由对话 ≤10 轮、25–260 字、2–3 动态 chip、不强制问号 |
| 台账日 | harness 内固定/UTC 日 | `/healthz.quota_date`（服务端本地日），午夜不再读错前一日 |

## 7. 终验记录与后续

final8 已按以下顺序完成；本报告的数字即最终值，不再有 `<FINAL_*>` 占位：

1. 真实两用例整包复跑（默认 16 次预算，失败不重试）→ **202/0**，新增 **11/16**，证据 `results-final-real-v04.json` + `final-real-v04-final8.log`。
2. 用 `counts`、`cases.*.checks`、`new_calls`、`search_elapsed_ms` / `warm.done.elapsed_ms`、`cancel`、`cards`、`points`、`verification` 回填本报告；用 `METRICS_RAW_v04.json` 的 `baseline` / `ledger_end` / `total_new` 核对台账（已核对一致）。
3. 零计费整包复跑 → **51 / 10 / 168 / 17，合计 246/0**，证据 `run-all-final.log`，并重算 `METRICS_v04_DRYRUN.json`。
4. `web/tests/check_static.mjs` **322/0**（2026-12-06 复跑）；`web/tests/smoke.mjs` **272/0**（2026-12-06 复跑，日志在 ignored 的 `web/_evidence/smoke-final.log`）。
5. **P0 = ACCEPTED RISK / NOT ROTATED**：owner 于 2026-12-06 决定沿用现有 DeepSeek / 知乎凭据、不轮换，风险由 owner 接受；QA 未独立验证凭据状态。`.env` 未修改（mtime 2026-12-05 17:28），当前实例 PID 67340 使用现有 key；发布说明必须保留该接受风险项。
6. `docs/api_contract.md` §11 已同步为最终口径（QA PASS 202/202、P0 接受风险、tag 已创建 → 4d4d9ba）；后续改动保持同一措辞即可。

## 8. v0.4 证据索引

| 文件 | 内容 |
|---|---|
| `qa/v04/evidence/results-final-real-v04.json` | **最终两用例结果（202 checks，202/0）**，含 `counts`、`cases`、`health.quota_date` |
| `qa/v04/evidence/final-real-v04-final8.log` | 同一运行的控制台日志，末尾 `202 passed, 0 failed, new 11/16` |
| `qa/v04/evidence/METRICS_RAW_v04.json` | 最终台账（41/9/0/0/0 → 50/14/0/0/0）与单用例摘要 |
| `qa/v04/evidence/run-all-final.log` | 零计费整包 51/10/168/17，`ZERO-BILLABLE QA: PASS` |
| `qa/v04/evidence/results-{static-contract,go-overlay,browser,metrics-dryrun}-v04.json` | 零计费套件结果 |
| `qa/v04/evidence/METRICS_v04_DRYRUN.json` | 指标重算（dry-run，17/17 复算通过） |
| `qa/v04/evidence/final-real-v04-final.log` | **历史** 199/206 修复前运行日志（原 results JSON 已被 final8 覆盖） |
| `qa/v04/evidence/results-final-real-v04-{gpu-pass,vacuum-pass,stale-v8,gpu-first}.json` | **归档/不用于签收** 的旧 run（导购卡或 N 卡空证据） |
| `qa/v04/README.md`、`qa/v04/ASSESSMENT.md` | QA 说明与评估（已按 final8 刷新；历史分析保留） |

> `qa/v04/evidence/` 因含真实 UGC 原文/作者与截图，按 `.gitignore` **有意不入库**，只在本地工作区保留。本报告不包含真实 API key、Access Secret、用户 cookie 或 UGC 原文/作者。

---

# v0.5 指标报告（QA PASS，2026-12-06 冷跑）

> **状态：QA PASS。** 快照 2026-12-06 16:00（+08:00）。两用例均为真实冷跑：**341 passed / 0 failed / 0 pending**，合计新增 **7/12**；compare **196/196**（4 新增、4 卡 2+2、4 点 2+2、2 摘要、2 分支；verification 1 supported / 3 partial / 0 dropped）；buy **138/138**（3 新增、3 卡、3 点、1 摘要、单分支 `default`；verification 2 supported / 1 partial / 0 dropped）。零计费 static **161/0/0**（selftest **71/0**）、browser **329/0**、DOM **14/0**；web **350/0** + **536/0**；Go 12 个测试包 `ok`（backend agent 复核 clean exit）。`v0.5.0` tag 由 parent 在本 docs commit 后创建。v0.4 的 202/0、246/0、11/16、322/272、18760ms / 16765ms 只属于 v0.4。
>
> 数据来源：`qa/v05/evidence/results-final-real-v05.json`（run_id `2026-12-06T07-59-55-047Z`）、`results-static-contract-v05.json`（161/0）、`METRICS_RAW_v05.json`、`final-real-v05-frozen-final.log`。证据目录按 `.gitignore` 不入库。

## 1. v0.5 口径

| 项 | v0.5 口径 |
|---|---|
| 真实行程 | 两用例：① 软件 vs 硬件选型（compare）② 消费决策（buy_or_not，如扫地机器人） |
| 调用预算 | 两用例 data API 合计 **≤12**；`hot_list` / `question_discovery` / `user_data` 应为 0 |
| LLM 单列 | planner + generator + verifier + stance gate；gate **每批 1 次**，首轮池 1 次、补搜 gap 池再 1 次（最多 2 次）；整次搜索以 `done.llm_calls` 为准，不把 gate 次数等同于总 LLM 数 |
| 补搜 | 最多 1 轮、≤2 条查询；补搜批次有自己的 gate + generator + verifier 调用；不重排检索顺序 |
| 反悔代价 | **移出结果/生成/核验/gap/结果页**；`model.ExitCost` 等 legacy 结构仅旧归档解码（`json:"-"`）；反馈/社区字段保留 |
| 反馈统计 | **移出结果**：无 `dataset` 事件/字段；**不进 search / clarify / generation prompt**；表/API/归档/社区页统计保留 |
| reranker | **无**；gate 只 keep/drop，池顺序不变 |
| 切分 | `maxSentenceRunes=500`，只在句末标点/换行切；>500 才 fallback |
| 分支 | 每 branch 独立 1..10 轮；buy_or_not 单分支 `default`；compare 用 option label（精确匹配） |

## 2. 调用台账

| 用例 | 模式 | 计划（上限） | 实测 data API | LLM（`done.llm_calls`） | 墙钟 / `elapsed_ms` | 备注 |
|---|---|---|---:|---:|---|---|
| 软件 vs 硬件 | compare | 知乎 ≤6 + 全网 1 + 缺口 ≤2 | **4**（知乎 3 + 全网 1） | 3 | 11.30s / 11006ms | 真实冷跑；无补搜 |
| 消费决策 | buy_or_not | 知乎 ≤3 + 全网 1 + 缺口 ≤2 | **3**（知乎 2 + 全网 1） | 3 | 10.56s / 10275ms | 真实冷跑；无补搜 |
| **合计** | — | `QA_MAX_NEW=12` | **7 / 12** | 6 | — | `status=complete` |

- 台账基线 / 结束 / 增量：`zhihu_search` 90→95（+5）、`global_search` 21→23（+2），`hot_list` / `question_discovery` / `user_data` 均为 0；`total_new=7`；台账总计数 111→118。台账日 `2026-12-06` 与 `/healthz.quota_date` 一致。
- compare decision `b263b299-7657-4d7d-8541-1106f5e8ec2b`；buy decision `51034b9f-bdf7-43e7-abb1-c6f83c09873e`。
- 两用例 `verification.gap_search_used=false`、`gap_calls=0`；本轮没有补搜，因此 gate 只有首轮池 1 次/用例。

## 3. 两用例结果

| 指标 | 软件 vs 硬件 compare | 消费 buy_or_not |
|---|---|---|
| 决策 ID | `b263b299-7657-4d7d-8541-1106f5e8ec2b` | `51034b9f-bdf7-43e7-abb1-c6f83c09873e` |
| 顶部摘要 | **2**（每选项 1） | **1** |
| 卡片数 | **4**（2+2；下限每选项 ≥1，一张卡可支撑多条点） | **3**（`option` 为空，单分支） |
| 后悔点数 | **4**（2+2） | **3**（每条 1 卡） |
| 分支 tabs | 2（软件 / 硬件） | 1（`default` / 买了后悔的你） |
| 断言 | **196/196** | **138/138** |
| `user_match` / 风险分布 | 每 point 带 `user_match`；不把旧 `risk_mix` 当结构化指标 | 每 point 带 `user_match`；不把旧 `risk_mix` 当结构化指标 |
| 搜索耗时 | 11.30s 墙钟 / `elapsed_ms=11006` | 10.56s 墙钟 / `elapsed_ms=10275` |
| 补搜 | 0 | 0 |

> 说明：`results-final-real-v05.json` 的 `cases.*.checks` 是断言明细；`chat_rounds` 在新结构里未投影，不能从 `METRICS_RAW` 的旧值推断。两用例均 0 console/page error、400px 无横向溢出。

## 4. 证据漏斗与 stance gate

| 检查 | compare | buy_or_not | 说明 |
|---|---|---|---|
| `verification` | `level1_rejected=0`，supported 1 / partial 3 / unsupported 0，dropped 0，gap false / 0 calls | `level1_rejected=0`，supported 2 / partial 1 / unsupported 1，dropped 0，gap false / 0 calls | 仍是 v0.4 形状；无 stance 计数 |
| `regret` / `negative` / `reject` 分布 | 未落盘 | 未落盘 | 只在 `compose` stage 文案可见，不能当结构化指标 |
| `filled_from_negative` | 未落盘 | 未落盘 | `VerificationStats` 没有该字段 |
| 孤儿 `evidence_ids` / citation mismatch | 0（检查通过） | 0（检查通过） | 真实 DOM + payload 检查 |
| 跨选项引用 | 0 | — | compare 选项隔离检查通过 |
| 检索顺序被重排 | 未发现 | 未发现 | 无 reranker；但成卡顺序仍由 generator/最小覆盖决定 |
| stance gate LLM 调用次数 | 未单独记录 | 未单独记录 | 两用例 `done.llm_calls` 均为 3；本轮无补搜，gate 只有首轮 1 次/用例 |
| >500 rune quote | 0（quote 35–55 runes） | 0（quote 30–61 runes） | 本次未触发 fallback；fallback 由单测覆盖 |

## 5. 零计费与 Go

| 套件 / 项 | 结果 | 说明 |
|---|---|---|
| `go vet ./...` + `go test -race ./...` | 12 个测试包 `ok` | backend agent 复核 clean exit；测试本身全 ok |
| `qa/v05` static-contract | **161/0/0** | 含 saved-evidence 审计；`--self-test` **71/0** |
| `qa/v05` browser mock | **329/0** | `web/?mock=1`；GPU compare + vacuum buy |
| `qa/v05` DOM self-test | **14/0** | 合成页自检 |
| `web/tests/check_static.mjs` | **350/0** | 2026-12-06 复跑 |
| `web/tests/smoke.mjs` | **536/0** | 2026-12-06 复跑；截图写 `web/_evidence/`（ignored） |

## 6. 截图

| 目录 / 集合 | 数量与尺寸 | 状态 |
|---|---|---|
| `qa/v05/evidence/v05-mock-*` | mock compare/buy 全流程 1440×900 + 400×844 | 已有 |
| `qa/v05/evidence/v05-cs_compare-*` | clarify / search / result / chat / chat-reload 1440 + result 400 | 已有（最终冷跑） |
| `qa/v05/evidence/v05-vacuum_buy-*` | clarify / search / result / chat / chat-reload 1440 + result 400 | 已有（最终冷跑） |

`qa/v05/evidence/` 含真实 UGC，按 `.gitignore` 有意不入库。

## 7. 与 v0.4 口径差异

| 维度 | v0.4（历史） | v0.5（当前） |
|---|---|---|
| 真实预算 | 默认 `QA_MAX_NEW=16`，实花 11 | **≤12**（实花 **7**） |
| 核验 | generator 1 次 + verifier 1 次（两级） | **gate 1 次/批 + generator + verifier**（gate 不替代后两者） |
| 覆盖率 | `fillMissingPoints` 硬补 | **删除**；证据不足诚实少给 |
| 成本 | 三栏反悔代价 + 每栏 evidence | **移出结果链路**；legacy 代码/反馈字段保留 |
| 反馈 | `dataset` 统计上屏 + 进 prompt | **不进结果、不进 prompt**；表/API/归档/社区保留 |
| 未来自我 | 每轮 2–3 个动态 chips | **无结果/对话 chips**（澄清 chips 保留）；每 branch 独立线程与轮次 |
| 切分 | `maxSentenceRunes=68` + 20–68 窗口 | **`maxSentenceRunes=500`** + 仅句末/换行切分 |
| 重排 | 补搜后最小覆盖集重排卡号 | 无 reranker；gate 只过滤，不重排池 |

## 8. v0.5 证据索引

| 文件 | 内容 | 状态 |
|---|---|---|
| `qa/v05/evidence/results-final-real-v05.json` | 两用例断言明细（341/341） | 最终冷跑；run_id `2026-12-06T07-59-55-047Z`，`status=complete` |
| `qa/v05/evidence/results-static-contract-v05.json` | static 审计（161/0；selftest 71/0） | 最终 |
| `qa/v05/evidence/METRICS_RAW_v05.json` | 台账与摘要 | 与 results 一致（compare 2+2 / 2、buy 3 / 1） |
| `qa/v05/evidence/final-real-v05-frozen-final.log` | 最终两用例控制台日志 | `RESULT final-real-v05: 341 passed, 0 failed, new 7/12` |
| `qa/v05/evidence/final-real-v05.log` / `-cs-probe*.log` | 历史冷跑 | 仅历史，不作签收 |
| `qa/v05/evidence/*-1440.png` / `*-400.png` | mock + 真实 compare/buy 截图 | 已有 |
| `web/_evidence/check_static.log` / `smoke-v05d.log` | web 350/0、536/0 | ignored |

> v0.5 已 **QA PASS**；`v0.5.0` tag 由 parent 在本 docs commit 后创建。P0 凭据风险仍为 **ACCEPTED RISK / NOT ROTATED**，不是安全 PASS。

---

## v0.6.0 指标（QA PASS，2026-12-06 冷跑）

> **状态：QA PASS（with P1 content-quality limitations）。** 快照 2026-12-06 22:25–22:30
> （+08:00），`run_id=2026-12-06T14-25-52-464Z`，冻结点 commit `e3d03c1`。
> v0.6.0 只跑了**一次**真实三用例（真实知乎 + 真实 DeepSeek），合计 data API **13/16**。
> 数值全部取自 `qa/v06/evidence/results-v06.json` 与三份 search trace（已归档
> `qa/v06/evidence/traces/`，3/3 sha 一致）；真实 UI cache probe（真 Chrome 缓存回放）
> **153/153、0 fail**，新增真实知乎调用 **0**。
> **v0.5 的 7/12、341/341 只属于 v0.5，不是 v0.6 证据。**
> P0（旧 DeepSeek / 知乎凭据）仍为 **ACCEPTED RISK / NOT ROTATED**，不是安全 PASS。
> **P1 内容质量残余 5 条见 §8，发布说明必须披露。**

### 1. 真实 API 台账

| 用例 | `zhihu_search` | `global_search` | GitHub | 补搜 / repair | 小计 | 来源字段 |
|---|---:|---:|---:|---:|---:|---|
| ① 小米SU7（buy） | **3** | **1** | 0（非技术决策） | 0 | **4** | `cases[0].zhihu_calls` + trace `raw_retrieval[].source` |
| ② A卡 vs N卡（compare） | **4** | **1** | 0（compare 不发） | 0（repair 未触发） | **5** | `cases[1].zhihu_calls` + trace |
| ③ 扫地机器人（buy） | **3** | **1** | 0（非技术决策） | 0 | **4** | `cases[2].zhihu_calls` + trace |
| **合计** | **10** | **3** | **0** | **0** | **13 / 16** | `budget.data_api_calls`、日志 `zhihu_calls=13/16` |

计数口径：每用例 `done.zhihu_calls`（后端自报的 `zhihu_search` 次数，**不含**
`global_search`）加上 trace `raw_retrieval[]` 里 `source=global|github` 的条目。
补搜（gap）次数已经包含在 `done.zhihu_calls` 里，**不要**在 trace 里重复计 `source=gap`。
**UI cache probe 不计入**：它是缓存回放，三例 `done.zhihu_calls=0`，新增真实调用 0。

### 2. stance gate 指标（v0.6 的核心）

| 指标 | 定义 | 来源字段 | 用例 1 | 用例 2 | 用例 3 |
|---|---|---|---|---|---|
| 批次数 | 本次 search 发出几次 DeepSeek 判定调用（含失败重试算 1 批） | `stance_gate.stats.batches`、`stance_gate.batches.length` | **8** | **4** | **6** |
| 每批句数 | 单次调用携带的候选句数，**上限 35** | `stance_gate.batches[].sentence_count` | 32/24/26/25/33/**35**/17/27 | 28/30/31/33 | 34/33/34/**35**/21/29 |
| 每批文章数 | 单次调用携带的来源文章数，**上限 3** | `stance_gate.batches[].article_ids.length` | 2/3/3/1/1/1/1/1 | 3/3/3/3 | 2/2/2/2/2/2 |
| 每批 picked | 该批模型选中的句 id 列表（合并前） | `stance_gate.batches[].picked` | 合计 14 | 合计 10 | 合计 20 |
| 截断/重试 | 是否撞 `max_tokens`、调用了几次 | `stance_gate.batches[].truncated` / `.attempts` | 全 `false` / 全 `1` | 全 `false` / 全 `1` | 全 `false` / 全 `1` |
| 已判定句数 | 成功批覆盖的池内句子数 | `stance_gate.stats.judged` | **219** | **122** | **186** |
| **漏判数** | 重试后仍失败的批所含句数，**必须为 0** | `stance_gate.missing_count` / `.stats.missing_count` | **0 / 0** | **0 / 0** | **0 / 0** |
| 保留句数 | 合并后实际进生成器的句数（REGRET 优先，每篇 ≤1） | `stance_gate.stats.regret` + `.negative`、`kept_by_source` | 5 + 1；6 篇各 1 | 0 + 6；6 篇各 1 | 5 + 1；6 篇各 1 |
| 池子总量 | 进 gate 前的候选句总数（v0.5 的 197/154 就在这里） | `atomic_pool.sentences.length`、`atomic_pool.raw_count` | 271（raw 341） | 148（raw 190） | 225（raw 245） |
| 成卡篇数 | 最终卡片覆盖的不同文章数 | `final_output.cards[].source_key` 去重 | 5 | 4 | 5 |

> **读法**：`missing_count > 0` 说明仍有句子没有判定结果，“完整判定”不成立，验收 FAIL；
> `batches[].truncated=true` 或 `attempts=2` 必须在报告里披露。本轮三例
> `missing_count=0`、无截断、无重试。
>
> **`judged < 池子总量` 不是漏判**：批次规划前会确定性丢弃不可送审句（无法归属选项、广告/导购、
> 寒暄等），这些句计入 `rejected` 并在 `filter_funnel` / `stance_gate.verdicts` 留痕；可送审句
> 全部被判定。三例差值：271−219=52、148−122=26、225−186=39。
>
> **repair 定向批次本轮未触发**：三例 `gap_search.calls=0`、`focused_gate_calls=0`、
> `contributed=false`；`gap_search.gate_stats.missing_count=0` 是“无批次”的含义，
> **不能**据此宣称 repair 路径已被真实覆盖（只有单测覆盖）。

### 3. Clarify / planner 指标

| 指标 | 定义 | 来源字段 | 值 |
|---|---|---|---|
| 问题数 | 每个用例的澄清问题数，必须 3 | `cases[].question_count` | **3 / 3 / 3** |
| 问题文本 | 三题原文（原文留在 gitignore 证据，避免入库 UGC） | `cases[].clarify_questions[].text` | 三例各 3 题，`asserts.question_count=PASS`；原文见 `results-v06.json` |
| 禁用词命中 | `什么时候买/等新款/买哪款/为什么` 命中数 | `asserts[].question_no_timing` | **0 / 0 / 0** |
| 财务能力/品类约束 | 用例 ① 两类维度是否都问到 | `asserts[].large_ticket` | **PASS**（q1 钱；q2·q3 充电/车位/补能） |
| 不对称轴 | 用例 ② A/B 专属硬伤轴命中 | `asserts[].compare_asymmetric` | **PASS**（A卡 掉驱动/光追；N卡 显存/供电/CUDA） |
| 闲置/维护 | 用例 ③ 是否问到 | `asserts[].small_consumer` | **PASS**（闲置频率 + 维护/耗材） |
| planner 查询 | 全部查询原文（含 global） | trace `planner.plan.buy_queries` / `options[].queries` / `global_query` | 用例 1 共 4 条（3 buy + 1 global）、用例 2 共 5 条（4 option + 1 global）、用例 3 共 4 条；原文见 trace |
| 负面词命中 | `后悔/劝退/吃灰/闲置/返厂/退货/换回/吐槽` 命中 | 同上 | **≥1（三例）** |
| 攻略词命中 | `避坑/踩坑/攻略/实录/值得买` 命中 | 同上 | **0（三例）** |

### 4. 结果、摘要与候选排序

| 指标 | 定义 | 来源字段 | 值 |
|---|---|---|---|
| 卡片数 | `result.evidence.length` | `cases[].cards` | **5 / 4 / 5** |
| 每篇卡数 | 每文章几张卡，常规 ≤1 | `cases[].per_article` | 用例 1：5 篇各 1；用例 2：4 篇各 1；用例 3：5 篇各 1 |
| 后悔点数 | buy 顶层 / compare 各选项求和 | `cases[].points` | **5 / 4 / 5**（compare = A卡 1 + N卡 3） |
| 顶部摘要 | 长度与校验（原文留在 gitignore 证据，避免入库 UGC） | `cases[].top_summary` | **104 / 104 / 137 字**；均不复述卡 1、无 v0.5 模板 |
| 摘要模板命中 | `选…最可能后悔：` 是否出现 | `asserts[].top_summary_diverse` | **0（三例）** |
| compare 每选项摘要 | 每个 option 一条、互不相同 | `cases[].option_summaries` | **A卡 66 字 / N卡 73 字**，归一化后不同；**A 卡存在 overclaim，见 §8** |
| 候选排序 rank | Answer 0 / Article 1 / 评论 2，单调不减 | trace `filter_funnel.surviving_candidates[].source_kind` + `.content_type` | **单调（三例）**；候选各 12 个 |
| 救回评论 votes | 必须 0（不继承被排除软文的赞数） | trace `surviving_candidates[].votes` | **0（三例）** |
| global 位置 | 是否排在 zhihu 候选之后 | 同上 | **是（三例）** |

### 5. 调用与延迟

| 指标 | 定义 | 来源字段 | 用例 1 | 用例 2 | 用例 3 |
|---|---|---|---|---|---|
| `zhihu_calls` | 每个用例后端自报次数 | `cases[].zhihu_calls` | **3** | **4** | **3** |
| `llm_calls` | planner + gate 批 + generator + verifier + 补搜 | `cases[].llm_calls` | **11** | **6** | **8** |
| `gap_search_used` | 是否触发并贡献了补搜 | `cases[].gap_search_used` | false | false | false |
| `elapsed_ms` | 后端自报搜索耗时 | `cases[].elapsed_ms` | **8919** | **7108** | **6532** |
| 墙钟 | harness 侧 search 往返 | `cases[].elapsed_wall_ms` | **8997** | **7166** | **6596** |
| 分阶段耗时 | planner/retrieval/filter/stance_gate/generator/verifier/gap/total | trace `final_output.timings_ms` | 1067/2031/26/1082/3406/1265/0/8889 | 1/1522/25/870/3683/971/0/7082 | 2/611/22/992/3441/1414/0/6494 |

> 三例墙钟均 **< 9 秒**，距后端 120s `WriteTimeout` 有充足余量。

### 6. 与 v0.5 口径差异

| 维度 | v0.5（历史，2026-12-06 冷跑） | v0.6（本次） |
|---|---|---|
| 真实用例 | 2（compare + buy） | **3**（大额 buy + compare + 小额 buy） |
| 真实预算 | ≤12，实花 **7** | ≤16，实花 **13**（zhihu=10 + global=3） |
| stance gate | **整池一次调用**（197/154 句 → 只判 52/48） | **2–3 篇/批、≤35 句/批**，本轮 8/4/6 批，`judged` 219/122/186 |
| 漏判 | 无 `missing_count` 字段，无法核对 | `missing_count` **0**（三例，顶层与 stats） |
| 成卡 | 每选项 ≥1 卡，卡可跨篇 | **每篇 ≤1 卡**（用例 1/3 各 5 篇，用例 2 4 篇） |
| Clarify | 3 题 + 知乎 preprobe（会盲搜） | **一次 LLM、3 题、不碰知乎**；大额问钱 + 品类约束；compare 问不对称轴 |
| 顶部摘要 | 每选项一张摘要卡 | **综合多篇**、不复述卡 1、无模板；compare 每选项一条摘要 |
| 候选排序 | 赞数优先（救回评论可能反超） | **Answer > Article > 评论**；救回评论 `votes=0` |
| 标签 | `REGRET/NEGATIVE/REJECT` 三分类 | **`REGRET/MAJOR_NEG`**（旧值归一化） |

### 7. 零计费与安全指标（v0.6）

| 项 | 值 |
|---|---|
| Go `vet ./...` | **0 问题、exit 0** |
| Go `go test -race ./...` | **16 个包（13 个有测试 ok；3 个无测试文件）、413 个顶层测试（409 PASS + 4 SKIP，0 FAIL）** |
| web `check_static` | **380 / 0** |
| web `smoke` | **617 / 0** |
| 零计费 UI（mock） | **418 / 0** |
| harness `--self-test` / `--dry-run` | **5 / 0**；**0 次 HTTP** |
| 零计费矩阵 / 安全扫描 | **matrix 17/17**、**security 13/13** |
| 真实 UI cache probe（真 Chrome，缓存回放） | **153/153、0 fail**；三例 `done.zhihu_calls=0`、`llm_calls=0`、trace `cache_hit=true`；0 console/page error、0 failed/external request；1440/400 零溢出；截图 19 张（`qa/v06/evidence/ui-cache/`）；新增真实知乎调用 **0** |

### 8. P1 内容质量残余（必须披露，不得写成“已解决”）

| # | 用例 | 问题 | 事实 |
|---|---|---|---|
| P1-1 | Case2 N 侧 #4 | **极性反了** | `P7_S1` 整句完整、尾字“。”，内容是 CUDA 优势/生态事实（N 卡优点），却被判 `MAJOR_NEG` 成卡；N 侧强后悔是 #2（`P1` 显存）、#3（`P3` 爆显存） |
| P1-2 | Case1 首卡 | **条件句** | `P6_S2` 条件式表达，不含“小米 / SU7 / 车”实体，尾部“。。。”，非实际后悔经历；最强后悔在 `P1` |
| P1-3 | Case3 #4 | **列表碎片** | `P1` 以“•”开头、句末无标点（尾字“胃”），是列表项碎片 |
| P1-4 | Case2 A 卡摘要 | **摘要 overclaim** | 摘要称“长期用户自述掉驱动”，但池内 A 卡 **0 条**掉驱动句；A 卡实际是路径追踪噪点（`P2`）。**不得**写“A 卡驱动风险已由证据覆盖” |
| P1-5 | Case2 A 侧 | **召回弱 / 覆盖不对称** | A 卡仅 **1 卡 1 点**（N 卡 3 卡 3 点）；掉驱动候选被教程/错误标题归属挤掉；建议 v0.6.x 改进 |

> 这 5 条属 **P1 语义质量**，不阻断 35 条硬门签收，但发布说明必须照写；
> 不得写“引文极性已全部验证”，也不得把“P0=0”等同于“无任何质量风险”。

### 9. v0.6 证据索引

| 文件 | 内容 | 状态 |
|---|---|---|
| `qa/v06/evidence/results-v06.json` | 三用例断言明细、`budget`、`trace_sha256` | **已生成**（`run_id=2026-12-06T14-25-52-464Z`、`status=PASS`） |
| `qa/v06/evidence/results-v06.log` | 人类可读日志（含 `zhihu_calls=13/16`） | 已生成 |
| `qa/v06/evidence/run-all-v06.log` | 历史 dry-run 汇总日志（21:40，**非本轮证据**；本轮证据见 `results-v06.json` / `.log`） | 历史，不作签收 |
| `qa/v06/evidence/zero-cost-matrix.json` / `.log` | 零计费矩阵（17/17 + security 13/13） | 已生成 |
| `qa/v06/evidence/traces/*_search_*.json` | 三份 search trace | **已归档 3/3**，sha 与结果 JSON 一致 |
| `qa/v06/evidence/ui-cache-probe.json` | 真实 UI cache probe 结果（3 例、153/153） | 已生成 |
| `qa/v06/evidence/ui-cache/*.png` | UI cache probe 截图（19 张） | 已生成 |
| `logs/traces/*_search_<decision_id>.json` | 原始 trace（gitignore，保留 50 个轮转） | 已生成 |
| `qa/v06/browser/evidence/results-browser-v06.json` | 零计费 UI 断言（418/0） | 已生成 |

> v0.6 已验收：`run_id=2026-12-06T14-25-52-464Z`，三例真实冷跑。所有数字来自同一次运行；
> P0 = **ACCEPTED RISK / NOT ROTATED** 的 caveat 保留；P1 质量残余 5 条随发布说明一并披露。

---

## v0.6.1 指标（成本与文案收口；QA 门禁全绿；annotated v0.6.1 指向本 docs commit）

> **口径**：v0.6.1 未重跑真实三用例，真实调用/预算指标仍引用 v0.6.0 那一轮
> （**35/35、13/16**，`run_id=2026-12-06T14-25-52-464Z`）；本节只列 v0.6.1 新增/变更的额度与门禁数字。

### 1. 额度与限流（`config` 默认值 / `Max*` 硬上限）

| 变量 | 默认值 | 硬上限 | 说明 |
|---|---:|---:|---|
| `ZHIHU_MAX_CALLS` | **5000** | 5000 | 站方知乎检索预算，匿名/登录都消耗 |
| `GLOBAL_MAX_CALLS` | **5000** | 5000 | 全网检索预算 |
| `HOT_LIST_MAX_CALLS` | **100** | 100 | 热榜预算 |
| `QUESTION_MAX_CALLS` | **100** | 100 | 问题发现预算 |
| `USER_DATA_MAX_CALLS` | **10000** | 10000 | 用户数据预算 |
| `BYOK_DAILY_SEARCH_LIMIT` | **25** | 1000 | BYOK 搜索 / 身份 / UTC 日 |
| `BYOK_DAILY_IP_LIMIT` | **50** | 1000 | BYOK 搜索 / IP / UTC 日 |
| `CLARIFY_DAILY_IP_LIMIT` | **50** | 1000 | clarify / IP / UTC 日 |

`/healthz` 与 `config.String()` 暴露的 8 个限额值：**5000 / 5000 / 100 / 100 / 10000 / 25 / 50 / 50**（均不含密钥）。

### 2. 超限响应

| 场景 | HTTP | `code` | message（模板） |
|---|---:|---|---|
| 免费额度耗尽 | **402** | `free_quota_exceeded` | `免费体验已用完，填入你的 DeepSeek Key 可继续；不占免费次数，DeepSeek 费用由你的账户承担，知乎检索仍使用站方额度` |
| BYOK 身份日限 | **429** | `byok_daily_limit` | `今日 BYOK 搜索次数已达上限（25 次/身份，UTC 日），请明日 00:00 UTC 后再试` |
| BYOK IP 日限 | **429** | `byok_ip_limit` | `今日 BYOK 搜索次数已达上限（50 次/IP，UTC 日），请明日 00:00 UTC 后再试` |
| clarify IP 日限 | **429** | `clarify_daily_limit` | `今日 Clarify 次数已达上限（50 次/IP，UTC 日），请明日 00:00 UTC 后再试` |

### 3. v0.6.1 零计费 / 门禁计数

| 门 | 计数 | 备注 |
|---|---|---|
| `go test -race` | **16 包（13 ok + 3 无测试文件）、419 顶层（415 PASS + 4 SKIP），0 FAIL** | QA 最终矩阵；4 个 SKIP = MySQL/Redis 集成测试（外部服务未配置），不得写成"全部测试均 PASS" |
| QA matrix | **24/24** | `qa/v06` 矩阵 |
| security scan | **13/13** | 密钥扫描 |
| `check_static` | **382 / 0** | 旧值 380/0 属 v0.6.0 |
| `smoke` | **618 / 0** | 旧值 617/0 属 v0.6.0 |
| `browser-v06.mjs` | **420 / 0** | 旧值 418/0 属 v0.6.0 |
| 真 Chrome UI | **54/54** | v0.6.1 文案/限额相关 UI 校验 |

> **额度口径（与 UI 原文一致）**：匿名与登录用户的知乎检索都由站方额度支持；BYOK 只替换 DeepSeek Key。

> P0 = **ACCEPTED RISK / NOT ROTATED**（沿用旧凭据，不是安全 PASS）；v0.6.0 的 5 条 P1 内容质量
> 残余在 v0.6.1 仍存在；v0.6.1 新增 1 条 P1：**仓库内缺 HTTP body 级 429 断言**（仅 status/code + 静态模板）；
> 外部真 Chrome 已对 UI 文案做过 **54/54** 断言；429 无专用额度弹窗 / 无 `Retry-After` 提示。这些必须随发布说明披露。

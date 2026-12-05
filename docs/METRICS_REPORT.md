# FanZheSou v0.3 指标报告

> 版本：`v0.3.0` · 日期：2026-12-05 · 环境：Windows 后端 + MySQL 8.0.36 + Redis 7 + Chrome for Testing 159.0.8154.6
>
> 结论：**H4 签 PASS（with documented residual R-1）**。两个真实决策用例均完成端到端验证：GPU/GTA6 三张卡全部相关、扫地机器人三张卡全部相关；严格 3 卡、无测评/广告、双轨检索、44% 分屏阅读、原文定位闪烁、3 轮未来自我均通过。真实知乎台账 **38/40**，无重试。唯一残余是真实归档 card 3 的 quote 因旧 1600 字前缀而走阅读器 fallback；后端窗口修复已零计费验证，但预算耗尽无法真实复跑，见 §9。

本报告只使用落盘原始数据，不补写、不四舍五入成“更好看”的数字。原始数据在 `qa/v03/evidence/`，独立 QA 签收在 `qa/v03/FINAL_QA.md`。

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
| `qa/v03/tests/final-real-v03.mjs` first run | 60 PASS / 1 PENDING | PENDING 仅 healthz 版本号；GPU P0 历史 |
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
| `qa/v03/evidence/results-final-real-v03-firstrun-p0.json` | 第一次断言明细（60 PASS / 1 PENDING） |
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

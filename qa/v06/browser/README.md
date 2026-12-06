# FanZheSou v0.6 浏览器验收（Mock-Only）

零计费、零外网的 v0.6 浏览器端验收。只服务仓库里的 `web/`（只读），通过 `?mock=1` 让 `web/mock.js` 在浏览器内拦截所有数据 API；**不启动后端进程，不调用知乎/DeepSeek，不产生任何计费调用**。

## 运行

```powershell
cd D:\projects\fanzhesou
node qa/v06/browser/browser-v06.mjs
```

前置条件：Node.js 20+（本机 v24.14.0）；`qa/lib/browser.mjs` 会从
`D:/projects/zhiparry/tools/browser/node_modules/playwright-core` 解析 Playwright，
并优先使用本机 Chrome for Testing（本次 **159.0.8154.6**，`%LOCALAPPDATA%\ms-playwright\chromium-1255`），找不到时回退系统 Chrome/Edge。

## 本次结果

```text
RESULT: 420 passed, 0 failed
```

420 项检查全部 PASS（0 FAIL / 0 PENDING），耗时约 70 秒，生成 32 张证据截图与
`results-browser-v06.json`。脚本任一检查失败会打印 `FAIL <selector/text>` 并以非 0
退出；运行期间不写 `web/`。

12 组场景诊断（1440×900 与 400×844，含 OAuth 桌面/移动两组）每组都断言 **0 console
error、0 pageerror、0 failed request、0 外部请求、0 真实 `/api/v1` HTTP 请求、0 跨域
performance 资源**（共 48 项诊断检查全 PASS）；机器可读结果里 `counts.fail = 0`。

## 覆盖内容

1. **首访欢迎弹窗**：首次加载弹出且每浏览器会话只自动弹出一次；顶栏 `#welcome-button` 可重开；Escape / 点遮罩 / 访客 CTA 都会写入 `fzs.welcome.seen.v1`；同 context 刷新不再弹，新 context 会弹。A 区在 `?oauth=0` 时是禁用按钮且文案精确为 `知乎登录（待绑定赛事 AppID/Key 后自动启用）`，`?oauth=1` 时是真实主链接 `使用知乎账号登录` → `/api/v1/auth/zhihu/login`。B 区 `sk-...` 密码框、`可选，不占免费次数`、`保存 Key（不占免费次数）` 只写 localStorage（`fzs.deepseekKey`），关闭弹窗、顶栏变 `Key 已配置`、重开只显示 `sk-…7890` 掩码且输入框不回填。欢迎弹窗与 Key 对话框都披露 `匿名与登录用户的知乎检索都由站方额度支持；BYOK 只替换 DeepSeek Key。`；顶部额度 chip 在 BYOK 状态显示 `自带 Key · 不占免费次数`。底部 CTA 文案精确为 `暂不配置，先免费体验 2 次 →`，关闭后不填 Key 也能完整走完 clarify → search。1440 与 400 都无横向溢出。
2. **顶部摘要卡**：buy 渲染一条后端 `summary`，与所有原话卡既不完全相等也不是子串，且不是第一张原话；卡片是单张暖白卡（`rgb(255,255,255)`、无嵌套 div 堆栈、位于原话区之前），摘要至少覆盖两个不同后悔角度。compare 为 A卡/N卡各渲染一条互不相同的 `option_regrets[].summary`，两侧各有 1 张暖白卡（桌面两列、400 单列）。`选A卡最可能后悔：使用代价` 模板以及 `使用代价/反悔代价/退出成本/证据` 均不出现。卡片内原句与 payload 原句逐字一致（空白归一）、无 line-clamp、无裁切，原帖标题小字在下方。
3. **候选排序 + 评论**：正常 mock 结果里原生 Answer（#1）在 rescued `zhihu_comment`（#2）之前，评论 `votes=0`，卡片无 `赞同` chip，阅读器显示 `赞同 未提供`；另用 QA 自有的 Answer→专栏→评论夹具验证 DOM 顺序为 1,2,3（专栏 2 票 > Answer 1 票仍排第二，证明不是按票数），评论仍无 `赞同`。
4. **右侧分屏阅读器 + 真知乎文本片段**：8 张对抗性原话夹具逐张打开阅读器并点击
   `#reader-sidecar-open`，抓取 `window.open()` 的真实 URL 断言——片段必须是原句的
   连续原生子串（绝不删标点后拼接）；有干净 10–24 字子句时取最长子句且无标点；只有
   短子句时保留原标点（`贵，但值。用了三个月，还行。`）并证明不是去标点拼接；换行折叠
   成空格并 `%20` 编码、emoji `%F0%9F%98%AD` 编码、ASCII 连字符 `%2D` 编码（规范要求，
   否则会被当成 directive 分隔符）；短原话 / 纯标点原话 / 非法代理项原话降级为干净的
   原始 URL（不抛错、不误标）；`utm_`/`share` 参数被清除、URL 里 `#` 只有一个；8 次全部
   复用同一个命名窗口 `fanzhesou_zhihu_sidecar`。阅读器同时断言 `fzsFlash` 闪 2 次、
   `scrollIntoView({block:'center',behavior:'smooth'})` 真正滚动并在视口内、1440 与 400px
   均无横向溢出（400 为覆盖式 sheet，正文与页面都不溢出）。
5. **平行宇宙多分支对话**：compare 分支 Tab；无 3 个快捷建议气泡 div（`suggest*` 计数为 0）；
   开场提示语按模式精确区分——buy 消费场景 `说说你为什么想买它，或者觉得自己能避开哪个坑？`、
   compare `说说你为什么倾向选「A卡/N卡」，或者觉得自己能避开它的坑？`、学业/职业
   `说说你为什么想选这条路，或者觉得自己能避开哪个坑？`；非消费场景整页与回复都不出现
   “想买”。学业/职业夹具走真实 mock clarify→search（`30 岁想辞职读研，值不值得？`），
   另以 `plan.category=career` + 含“预算”的决定文本验证分类优先级仍走非消费提示语。
6. **响应式**：1440×900 与 400×844 的欢迎弹窗、结果页、阅读器（含 400 覆盖式 sheet）都断言
   零水平溢出；阅读器 pane 宽 ≤ 视口。
7. **v0.5 回归**：桌面搜索、compare、分支 tab 与刷新隔离、400px 结果页、额度 402 → 自带 Key
   重试、停止/重试、阅读器。402 文案断言为 `免费体验已用完，填入你的 DeepSeek Key 可继续；不占免费次数，DeepSeek 费用由你的账户承担，知乎检索仍使用站方额度`；另有 1 条断言确认全页（含弹窗）不出现 `BYOK · 无限` / `不限次数` / `继续无限使用` / `无限` 字样。

## 文本片段夹具说明

`web/mock.js` 没有覆盖“句子全是短子句 / 纯标点 / 非法代理项”的原话，因此该用例由 QA 在浏览器
会话内构造：先跑一次正常 mock 搜索，再把 `fzs.state.v1` 最新决策的 cards 换成 8 张对抗性卡片
（其中第 8 张的非法代理项在浏览器内用 `String.fromCharCode(0xD800)` 注入，避免 JSON 传输失真），
带 query 参数整页重载 `#/search/qa_fragment_fixture`。`web/` 不由脚本修改。

## Mock-Only 保证

- `startStaticServer(WEB_DIR)` 只读服务 `web/`；无后端、无 sidecar 进程。
- 所有数据请求都由 `web/mock.js` 在浏览器内合成；运行中断言 **0 个真实 `/api/v1` HTTP 请求**、所有 HTTP 请求都指向 `127.0.0.1`、跨域 performance 条目为 0。
- `billable_calls: 0`；没有设置或读取任何真实 Key，使用的假 Key 仅存在于测试浏览器的 localStorage。
- 附属窗口由 `installV03Init` 在页面内 stub `window.open`，只记录 URL，不发起任何外网导航。

## 本轮 `web/app.js` 修补（仅前端）

`buildTextFragmentUrl` / `textFragmentSnippet` 做了三处降级加固，均不改变页面视觉与文案：

1. 片段值除 `encodeURIComponent` 外再对 `!'()*~,-` 逐个百分号编码——scroll-to-text-fragment
   规范要求连字符也必须编码，否则 Chromium 会把片段里的 `-`/`,` 当成 directive 分隔符导致失配。
2. 兜底切片若全是标点/空白（如 `……——……`），不再生成会命中页面任意位置的片段，直接退化为
   原始 URL。
3. `encodeURIComponent` 抛错（非法代理项等坏字节）时退化为原始 URL，不在点击处理函数里抛异常。

## 证据

全部在 `qa/v06/browser/evidence/`（截图证据；脚本每次运行还会写一份 `results-browser-v06.json` 机器可读结果）：

| 状态 | 1440 | 400 |
| --- | --- | --- |
| 首访欢迎 | `welcome-first-visit-1440.png` | `welcome-first-visit-400.png`、`welcome-mobile-400.png` |
| 重开欢迎 | `welcome-reopen-1440.png`、`welcome-reopen-configured-1440.png` | `welcome-reopen-400.png` |
| OAuth 已启用 | `welcome-oauth-1440.png` | `welcome-oauth-400.png` |
| buy 顶部摘要 | `result-top-summary-1440.png` | `result-top-summary-400.png` |
| compare 选项摘要 | `compare-option-summaries-1440.png` | `compare-option-summaries-400.png` |
| buy 开场提示语 | `buy-chat-guide-1440.png` | — |
| compare 开场提示语 | `compare-guide-1440.png`、`compare-branches-1440.png` | — |
| 文本片段阅读器 | `text-fragment-cards-1440.png`、`text-fragment-reader-1440.png` | `text-fragment-reader-400.png` |
| 学业/职业非消费提示语 | `career-result-1440.png`、`career-guide-1440.png` | `career-guide-400.png` |
| 评论赞同 | `reader-comment-votes-1440.png` | `reader-comment-votes-400.png` |
| 排序夹具 | `evidence-order-1440.png` | `evidence-order-400.png` |
| 回归 | `reader-1440.png`、`legacy-summary-1440.png`、`quota-402-1440.png`、`quota-byok-result-1440.png`、`stop-aborted-1440.png`、`stop-retry-1440.png` | `legacy-summary-400.png` |

## 关于排序夹具

`web/mock.js` 没有知乎 Article/专栏种子，所以排序用例由 QA 在浏览器会话内构造：先跑一次正常 mock 搜索，再把 `fzs.state.v1` 最新决策的 cards 换成 Answer / 专栏（`zhuanlan.zhihu.com` + `专栏｜` 标题）/ comment（votes 1/2/0），带 query 参数整页重载 `#/search/qa_order_fixture`。`web/` 一个字节都没有改。UI 的 card payload 不带 `content_type`，专栏卡仍以通用「知乎真实吐槽」来源行渲染，因此该用例断言的是 **DOM 顺序（`data-card-n` / 标题 / 票数）**，不是来源标签。

# 反着搜（FanZheSou）

> 做决定前，先看过来人怎么后悔。

**反着搜**是一个面向高反悔成本决策（消费大件、硬件/技术选型、求职升学、生活选择等）的 Web 应用，为 **2026 知乎黑客松 S3「AI × 知识与探索」赛道**作品。

正向搜索往往被测评软广和种草攻略占满，通用 AI 也习惯端水迎合；反着搜反其道而行——先通过 3 个直击硬伤的问题摸清你最怕踩的坑，再结合知乎公开讨论与全网信息，筛出“用过之后真后悔”的逐字原话，并让你和“6 个月后已经后悔的自己”当面聊透，再决定劝退还是仍要冲。

---

## 核心功能

### 1. 3 个戳痛点的澄清问题（先分流，再反搜）
- 支持直接输入纠结的问题，或粘贴知乎问题链接。
- 自动识别 **「买不买 / 做不做」** 与 **「A 还是 B」二选一** 两种模式，基于常识反问 3 个高信号问题：
  - 大额消费（车、房等）直问支付承受力与品类硬约束，绝不滑偏成“什么时候买 / 等不等新款”；
  - 小额消费聚焦闲置率与维护成本；
  - 二选一模式将三问全部锚定在 A/B 两边的不对称硬伤轴上。
- 用户的回答直接驱动反向检索词生成：主动绕开“避坑 / 攻略 / 值得买”等软广重灾区词，主攻“后悔 / 吃灰 / 返厂 / 换回”等用后反馈，并搭配全网检索补齐客观限制。

### 2. 剔除软广 + 原子句筛选 + 原话分屏溯源
- **过滤软广，救回评论区**：剔除测评/导购软文正文，同时从高赞软文的评论区里捞出真实吐槽。
- **分批立场筛选与核验**：将回答按完整自然句切分成原子句池，分批并发筛出具体后悔与强负面原句并打散来源；经过引用与反 AI 套话核验后呈现，证据不足就诚实少给，不硬凑、不编造。
- **原话主角 + 44% 分屏高亮**：顶部综合多篇回答给出一句“你最可能后悔的点”，下方直接展示知乎用户的逐字原话。点击任意卡片或引用 `[n]`，右侧展开分屏阅读器并自动滚动闪烁定位原句上下文；点击“原文”通过浏览器原生文本片段定位（`#:~:text=`）直达知乎原帖对应句子，从不 `iframe` 套壳，保留知乎登录态并反哺原答主。

### 3. 平行宇宙「后悔的你」（最多 10 轮自由对话）
- 看完别人踩过的坑，可直接和 **「买了后悔的你」** 自由聊最多 10 轮，无模板兜底、不端鸡汤。
- 在二选一模式下，对话会自动拆分为**互不串线的平行宇宙分支**（如「选了 A 卡后悔的你」vs「选了 N 卡后悔的你」），每条分支只绑定对应选项的真实原话与独立对话历史。
- 支持随时反驳“我觉得这个坑我能避开”，聊完可标记 **「劝退」** 或 **「仍要冲」** 并归档留待日后回访。

---

## 技术架构

- **后端**：Go 1.23 + Gin，单一静态二进制同时托管 API、SSE 流式接口与静态前端
- **存储与缓存**：MySQL 8.0（`utf8mb4` + `ngram` 全文索引）+ Redis 7（6 小时检索缓存、热点缓存、额度计数与 OAuth 会话）
- **模型与检索**：DeepSeek SSE（支持请求级 BYOK）+ 知乎开放平台 API（`zhihu_search` / `global_search` / 可选 OAuth）
- **前端**：原生 HTML / CSS / JS，零构建步骤、零外部 CDN 与 Webfont 依赖，1440px 桌面分屏与 400px 移动端自适应

```text
Browser (web/: Vanilla HTML/CSS/JS, 零构建)
   │  same-origin /api/v1 + SSE
   ▼
Go 1.23 + Gin (cmd/server)
   ├── internal/engine    澄清提问 → 查询规划 → 双轨反搜 → 原子句池 → 分批立场过滤 → 生成/核验 → 多分支未来自我
   ├── internal/search    软广/导购过滤、评论区救援、自然句切分与候选排序
   ├── internal/verify    引用一致性校验与反 AI 套话双层拦截
   ├── internal/quota     匿名免费 2 次 / 全局日限 / BYOK 每日防刷限流
   ├── internal/auth      匿名 HttpOnly Cookie；可选知乎 OAuth（Redis Session）
   ├── internal/repo      MySQL 8：decisions / decision_feedback / decision_messages
   ├── internal/store     Redis 7 缓存与限流（不可用时安全降级）
   ├── internal/zhihu     知乎开放平台客户端与调用预算控制
   └── internal/gateway   DeepSeek 流式客户端（服务端兜底 Key 或请求头 X-DeepSeek-Key）
```

---

## 本地快速开始

### 前置依赖
- Go 1.23+
- Docker & Docker Compose（用于启动本地 MySQL 8.0 与 Redis 7）
- 现代浏览器（Chrome / Edge）

### 1. 启动本地数据库与缓存

```bash
docker compose up -d
```

默认将 MySQL 暴露在 `127.0.0.1:13306`，Redis 暴露在 `127.0.0.1:16379`（已配置 `restart: "no"` 与内存上限；若未启动 Docker，后端也会自动降级为内存模式，方便临时体验）。后端启动时会自动幂等执行 `migrations/schema.sql`。

### 2. 配置环境变量

```bash
cp .env.example .env
```

在 `.env` 中填入你的凭据（`.env` 已加入 `.gitignore`，切勿提交）：

| 环境变量 | 说明 | 默认值 |
|---|---|---|
| `DEEPSEEK_API_KEY` | 服务端 DeepSeek API Key | 空（未填时走演示降级或前端 BYOK） |
| `ZHIHU_ACCESS_SECRET` | 知乎开放平台 Access Secret | 空 |
| `APP_ADDR` | HTTP 监听地址 | `127.0.0.1:8080` |
| `MYSQL_DSN` | MySQL 连接串 | 本地 compose 默认连接串 |
| `REDIS_ADDR` | Redis 地址 | `127.0.0.1:16379` |
| `FREE_DECISION_QUOTA` / `DAILY_FREE_GLOBAL_CAP` | 单匿名用户免费次数 / 全局每日免费上限 | `2` / `200` |
| `ZHIHU_MAX_CALLS` / `GLOBAL_MAX_CALLS` | 站方知乎 / 全网检索每日预算上限 | `5000` / `5000` |
| `BYOK_DAILY_SEARCH_LIMIT` / `BYOK_DAILY_IP_LIMIT` | BYOK 单身份 / 单 IP 每日检索上限（UTC 日） | `25` / `50` |
| `ZHIHU_OAUTH_APP_ID` / `ZHIHU_OAUTH_APP_KEY` | 知乎 OAuth 凭据（留空则关闭登录，不影响匿名使用） | 空 |
| `ZHIHU_OAUTH_REDIRECT_URI` | 知乎 OAuth 回调地址（需与开放平台后台完全一致） | `http://127.0.0.1:8080/api/v1/auth/zhihu/callback` |
| `COOKIE_SECURE` | HTTPS 生产环境请设为 `true` | `false` |

更多可选项与注释请直接参考 [`.env.example`](.env.example)。

### 3. 启动服务

**Linux / macOS：**

```bash
go build -trimpath -ldflags "-s -w" -o bin/fanzhesou ./cmd/server
./bin/fanzhesou
```

**Windows（PowerShell，内置 WSL 交叉编译与健康检查）：**

```powershell
powershell -ExecutionPolicy Bypass -File scripts\start.ps1 -Open
# 停止服务
.\scripts\stop.ps1
```

服务就绪后，浏览器访问 `http://127.0.0.1:8080/`（仅做纯前端 UI 演示也可在静态服务器下访问 `?mock=1`）。

---

## 额度、BYOK 与隐私设计

- **免费体验**：每个匿名浏览器通过 `fzs_uid`（`HttpOnly` + `SameSite=Lax`）获得 2 次免费完整决策体验；同一决策的缓存复搜、多轮对话、查看归档与提交反馈均不重复扣减。
- **自带 DeepSeek Key（BYOK）**：Key 仅保存在浏览器 `localStorage`，每次仅通过请求头 `X-DeepSeek-Key` 透传，后端读取后立即剥离，不写日志、不落库、不进 URL。BYOK 仅替换大模型调用费用，知乎检索统一使用站方额度并设有每日防刷上限。
- **可选知乎 OAuth**：填写 `.env` 中三个 OAuth 变量并重启即可启用，无需改代码。OAuth Token 仅保存在服务端 Redis 会话中，前端只持有 `HttpOnly` Session Cookie。

---

## 生产部署与测试

### Linux 生产部署

仓库提供单二进制部署方案（`fanzhesou-linux` + `web/` + `migrations/schema.sql` + `systemd` + Nginx HTTPS / SSE 透传），完整步骤见 [`deploy/DEPLOY.md`](deploy/DEPLOY.md)。

```bash
# 构建 Linux amd64 静态二进制
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o bin/fanzhesou-linux ./cmd/server
```

### 运行测试

```bash
# Go 静态检查与竞态测试
go vet ./...
go test -race ./...

# 前端静态契约与无外网冒烟测试
node web/tests/check_static.mjs
node web/tests/smoke.mjs
```

---

## 目录结构

```text
.
├── cmd/server/          # HTTP / SSE 服务入口、路由与 Cookie / 中间件
├── internal/
│   ├── auth/            # 匿名身份与知乎 OAuth / Redis Session
│   ├── config/          # 配置加载与敏感字段日志脱敏
│   ├── engine/          # 澄清、查询规划、检索编排、分批立场过滤、核验与未来自我 Agent
│   ├── gateway/         # DeepSeek SSE 客户端
│   ├── model/           # 核心数据结构
│   ├── quota/           # 免费额度、全局日限与 BYOK 限流
│   ├── repo/            # MySQL 存储与自动建表
│   ├── search/          # 软广过滤、评论区救援、句子切分与候选排序
│   ├── store/           # Redis / 内存缓存抽象
│   ├── verify/          # 引用核验与反 AI 套话拦截
│   └── zhihu/           # 知乎开放平台 API 客户端与预算控制
├── web/                 # 原生 HTML / CSS / JS 前端（含分屏阅读器与本地 mock）
├── migrations/          # MySQL 8 表结构定义
├── deploy/              # Linux 部署文档、systemd 与 Nginx 配置模板
├── scripts/             # 本地启停、交叉编译与开发检查脚本
└── docs/                # API 契约、压测指标与版本验收记录
```

## 相关文档

- 部署指南：[`deploy/DEPLOY.md`](deploy/DEPLOY.md)
- 接口契约：[`docs/api_contract.md`](docs/api_contract.md)
- 实测指标与验收记录：[`docs/METRICS_REPORT.md`](docs/METRICS_REPORT.md) · [`docs/ACCEPTANCE_REPORT.md`](docs/ACCEPTANCE_REPORT.md)

## 数据说明

反着搜展示的引用内容均来自公开网络与知乎公开讨论，仅代表个体亲身经历，不构成客观统计结论或专业消费/医疗/法律/投资建议。下单或做出重要决定前，请结合自身实际情况独立核实。

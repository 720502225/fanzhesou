# 反着搜 / FanZheSou

> 买之前，先看看别人怎么后悔。把知乎上的真实踩坑原帖，变成一次决策前的后悔预演。

FanZheSou 是一个面向消费、技术选型、求职转行、读研和城市定居等决定的 Web 应用。它不做种草总结，而是先问 2–3 个极速分流问题，再双轨反搜：知乎找主观体验与暗坑，全网找参数、折价和政策。最后，你可以和“6 个月后已经后悔的自己”聊 3 句，再决定劝退还是建档。

v0.3 把证据收成了**严格 3 张单句卡**：先踢掉测评/广告正文，再吃评论区，AI 只选句不改写，Go 按句号 ID 提取原文；右侧可分屏阅读，原帖用命名 sidecar 打开并自动滚到目标句居中闪一下。

- 当前代码版本：`v0.3.0`（后端 `/healthz` 返回值）
- 验收版本：`v0.3.0`，H4 独立 QA **PASS（with documented residual R-1）**（`qa/v03/FINAL_QA.md`）；指标报告 `docs/METRICS_REPORT.md`
- tag：`v0.1.0-alpha` → `bb19083`；`v0.2.0-rc1` → `83fa3f0`；`v0.3.0` 见当前 HEAD（已创建）
- 验收证据与风险披露：`docs/ACCEPTANCE_REPORT.md`、`qa/v03/`

## 产品命题：反向搜索证据 + 未来自我

正向搜索回答“这东西好不好”，反着搜回答“**我买了以后会怎么后悔**”。

- **反向证据**：不总结“值得买”，而是从知乎原帖、全网评测、真实回访里找后悔点、暗坑、维护成本；每条结论必须能指回证据卡 `[n]`。
- **未来自我**：让“6 个月后的你”用 3 轮、每轮 60–140 字，把“现在想买”翻译成“能不能长期承担维护成本”；不是劝退，是把退出成本摊开。
- **退出成本**：钱 / 时间 / 精力三栏；转卖折价、耗材、清洗、维修、时间都算；没有来源的项明确写“需自行核实”。
- **真实反馈闭环**：用户真实回访写进 MySQL，同主题再搜时即时回流；没有数据就诚实显示 0，不编造统计。
- **反 AI 味**：Prompt 黑名单 + 纯 Go 校验器双层；`ContainsAISlop` / grounding 不通过就重写或丢弃，不把 AI 套话原样上屏。

## 五个模块（核心闭环）

1. **首页/热榜 + 极速反问**
   - 输入任意决定或知乎问题 URL。
   - 四类真实决策池：消费大件 / 职业升学 / 技术选型 / 生活大事；真实回访主题置顶。
   - 2–3 个点选问题，每题 3–4 个 chip，只依赖当场选择，不猜测身份；Clarify 先做 ≤1.75s 真实预探，超时降级不阻塞。

2. **双轨反着搜（SSE）**
   - 3 条知乎反向角度 + 1–2 条全网 / 官方 / GitHub 查询；Clarify 的 preprobe 复用为第 1 角度，Search 只新发 2 次知乎。
   - 五阶段 `dataset → zhihu → global → compose → verify`，SSE 实时进度。
   - **严格 3 张 quote 卡**：测评/广告正文剔除，评论区救援为 `zhihu_comment`，不足 3 张用全网用户吐槽补足。
   - 卡片字段：标题、来源、年份/赞、单句 `quote`、`content_text`；不渲染 summary 海报。搜索缓存 6h；warm 复搜 0 调用。

3. **后悔点 + 退出成本**
   - 3–4 条后悔点，每条引用真实证据 `[n]`，引用必须落在真实卡号上。
   - 退出成本钱 / 时间 / 精力三栏；无来源标“需自行核实”。
   - 本地真实反馈只作为“个体经验”，不冒充统计结论。

4. **未来自我三轮回信（去 AI 咨询师味）**
   - 最多 3 轮，每轮 60–140 个中文字符；服务端保存 history。
   - 轮 1/2 必须以问号收束，轮 3 平静总结 + 下一步 CTA；Prompt 注入澄清回答、后悔点、退出成本。
   - Prompt 黑名单 + Go `ContainsAISlop` 双层；治疗师腔/叙事套话直接重写或丢弃。

5. **分屏阅读 + 建档与回访**
   - 点卡片进入 44% 右侧分屏阅读器：原文中 `mark.fzs-quote-flash` 居中平滑滚动、闪 2 次；400px 下变为全屏 sheet。
   - 原帖 sidecar：命名窗口 `fanzhesou_zhihu_sidecar`，URL 带 12–24 字 `#:~:text=` 文本片段，自动滚到目标句；保留 opener。
   - 劝退 / 仍要冲；归档决策、证据、后悔点、退出成本、3 轮对话与结果；跨 uid 404。
   - 免费 2 次额度、BYOK 无限、全局每日 200 次上限；查看归档和提交反馈不扣额度。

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
  ├─ engine    澄清 / 双轨搜索 / 证据组装 / 后悔点 / 退出成本 / 3 轮模拟
  ├─ verify    anti-slop 黑名单 + 引用 grounding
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
- SSE 事件：`meta / stage / dataset / evidence / regret / exit_cost / done / error`；模拟另有 `token`。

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

- 首页右上角额度 chip（`免费 n/2` 或 `BYOK · 无限`）→ 打开 API Key 对话框。
- Key 只存浏览器 `localStorage['fzs.deepseekKey']`；只在请求头 `X-DeepSeek-Key` 中发送；**不会**进入 URL、POST body、cookie、日志、MySQL 或验收证据；password 输入，保存后只显示掩码，可清除。
- BYOK 无限次且不扣免费额度；额度耗尽收到 402 后，填入 Key 可对**同一个决策**重试，不会重复扣费。
- 服务端 `.env` 的 key 是兜底；没有 BYOK 头时仍受免费额度控制，不会因为服务端有 key 就无限免费。

### 免费额度语义

- 每个匿名浏览器身份（`fzs_uid` HttpOnly cookie，默认 1 年）免费 **2 个新决策**。
- 额度在**搜索成功开始**时扣一次；同一决策重试、缓存命中、查看归档、提交反馈都不再扣。
- 全局每日免费上限默认 **200** 次（`DAILY_FREE_GLOBAL_CAP`），所有匿名用户共享。
- 额度耗尽且无 BYOK 时，搜索在 SSE 之前返回 HTTP 402：

```json
{"code":"free_quota_exceeded","remaining":0,"message":"2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用"}
```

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
docker build -t fanzhesou:0.3.0 .
docker run -d --name fanzhesou-api \
  -p 127.0.0.1:8080:8080 --env-file .env \
  -e APP_ADDR=0.0.0.0:8080 -e FZS_ROOT=/app \
  fanzhesou:0.3.0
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

本机结果（2026-12-05）：`go vet ./...` 通过；`go test -race ./...` 通过（12 个有测试包）。

### 前端（mock，无网络、无后端调用）

```powershell
cd D:\projects\fanzhesou
node web\tests\check_static.mjs      # 277 项静态契约
node web\tests\smoke.mjs             # 174 项 Playwright mock 冒烟，截图写 web\_evidence\
```

Playwright 浏览器不在 PATH 时：

```powershell
$env:PLAYWRIGHT_MODULE = "D:\projects\zhiparry\tools\browser\node_modules\playwright-core"
$env:CHROME_PATH = "C:\Program Files\Google\Chrome\Application\chrome.exe"
node web\tests\smoke.mjs
```

### QA（v0.3；真实调用已到 38/40，不要重跑）

```powershell
cd D:\projects\fanzhesou
node qa\v03\tests\static-unit.mjs      # 59/59
node qa\v03\tests\mock-api-v03.mjs     # 58/58
node qa\v03\tests\browser-v03.mjs      # 54/54
node qa\v03\tests\metrics.mjs          # 22/22
node qa\v03\tests\late-quote-ui.mjs    # 10/10（quote 在/不在 content_text）
node qa\tests\secrets.mjs              # 14/14
```

真实用例与台账（已执行，**不再重跑**）：

- GPU/GTA6：cold 3762ms，warm 53ms，cancel 14ms；3 张相关 quote 卡，0 测评/广告；3 轮 97/87/109 字，轮 1/2 问号结尾。
- 租房养猫扫地机器人：cold 6384ms，warm 43ms，cancel 14ms；3 张相关 quote 卡；3 轮 81/118/126 字。
- 全 data API 台账 **38/40**：第一次 +8（26→34），GPU 修复重跑 +4（34→38）；`zhihu_search=24`、`global_search=9`、`hot_list=5`。没有重试，没有第 3 次真实运行。
- 第一次 GPU P0（负债/戒网瘾/闲鱼）原样保留在 `qa/v03/evidence/p0-firstrun/`；修复后 3/3 相关，P0 关闭。

当前验收记录（详见 `docs/METRICS_REPORT.md` 与 `qa/v03/FINAL_QA.md`）：

- H4 最终签收：**PASS（with documented residual R-1）**；P0 关闭，唯一残余是旧归档 card 3 的 quote 走阅读器 fallback（新搜索已内联）。
- 零计费：static-unit 59/59、mock API 58/58、browser 54/54、metrics 22/22、late-quote-ui 10/10；`go vet` + `go test -race ./...` 通过。
- 真实：38/40，未超硬停；GPU/真空两用例均 3 卡；0 console/page/failed/external 请求。
- 真实 singleflight 与真实 BYOK 未执行（预算/无用户 key），仅有 mock + Go unit 证据；不把它们写成真实结果。

真实 QA 会消耗 API；跑前确认 Redis 计数与余额。`ZHIHU_MAX_CALLS` 等是日上限（4000/4000/80/80/5000），不是 40 次验收预算。

## 安全与隐私

- **密钥**：只从 `.env` / 进程环境读取；`config` 对 DSN 密码、DeepSeek Key、知乎 Secret 做日志脱敏；`X-DeepSeek-Key` 读后立即从 header 删除，不写日志 / DB / cookie。
- **浏览器**：BYOK key 只在 `localStorage`，只走请求头；渲染全部 `textContent`，不使用 `innerHTML`；同源 API + 静态资源；`nosniff`、`X-Frame-Options: DENY`、CSP 等响应头。
- **知乎**：从不 iframe；sidecar `window.open` 命名窗口并复用，URL 校验 https + 知乎白名单，去掉跟踪参数；不做身份推断，不回退 Access Secret 主人数据。
- **出站**：知乎/LLM 客户端显式 `Proxy:nil`，5s / 90s 超时；请求体 1MB 上限；IP 固定窗口限流；CORS 只允许配置的 origin。
- **身份**：匿名 `fzs_uid` HttpOnly + SameSite=Lax；OAuth `fzs_session` HttpOnly，token 只存 Redis TTL；归档按 uid 隔离，跨 uid 404。
- **隐私**：决策文本、澄清答案、证据摘要会发给 DeepSeek；知乎检索 query 会发给知乎开放平台。反馈是公开社区内容，不要填写手机号、地址、订单号等个人信息。本地 compose 的 MySQL 口令是公开演示值，不是生产密钥。
- **扫描结果**：真实 DeepSeek / 知乎密钥未出现在 tracked / working tree / 日志 / qa evidence；`qa/evidence/results-secrets.json` 14/14 PASS，`sk-*` / Bearer 命中的是测试 fixture，不是真实 key。

## 已知限制

1. **知乎 OAuth 未启用**：`.env` 的 App ID / Key 为空；真实授权、回调、收藏夹、token 过期未线上验收，只有 mock 与 disabled 路径。按第 6 节配置后才可用；核心匿名闭环不受影响。
2. **真实知乎调用预算**：v0.3 全 data API **38/40**（`zhihu_search=24`、`global_search=9`、`hot_list=5`）；第一次两用例 +8（26→34），GPU 修复重跑 +4（34→38）。`zhihu_search` 窄口径是 24，不要把总账 38 说成“仅知乎搜索”。剩余 2 次不足以再跑一个 GPU 用例（需 4 次），所以没有第 3 次真实运行。
3. **R-1（已披露残余，不阻塞）**：真实 GPU card 3 是外站长文，旧 1600 字 `content_text` 前缀不包含被选 quote；阅读器走 `摘录原句` + `mark.fzs-quote-flash` fallback，仍展示/高亮原句。`cardContentWindow` 修复后新搜索会把 quote 纳入窗口内联高亮，但已归档卡无法在 40 次预算内真实复跑。quote 为真实原文句（API 半角标点），不是 AI 改写；0/3 卡来自 comment rescue。
4. **数据不保证**：证据来自公开 UGC，不保证真实、完整、最新；反馈库当前 3 条真实反馈（同主题 2 条），统计不具代表性；没有第三方检测/官方质检数据。页面里的“需自行核实”不是免责套话，是真实缺口。
5. **热榜语义**：首页是四类决策池（消费大件 / 职业升学 / 技术选型 / 生活大事）+ 真实回访置顶；`hot_list` 缓存 30m。不是严格“实时新闻热榜”，不伪造标题。
6. **归档依赖 cookie**：匿名归档按 `fzs_uid` 隔离；清浏览器数据/换设备后无法用同一身份读取历史。归档详情返回嵌套 `result` + `sim_messages`，前端已兼容。
7. **性能不保证**：v0.3 真实 cold 3762ms（GPU）/ 6384ms（扫地机器人），warm 53/43ms，cancel 14ms；随知乎/DeepSeek 网络波动，没有 SLA。
8. **本地 demo 限制**：免费额度按 cookie 计，清 cookie 可重置；MySQL/Redis 是本地演示容器，Redis 关闭持久化（重建容器会丢缓存/日计数器；本次 QA 从已落盘台账恢复后继续）；Windows 后端 + WSL 仅用于交叉编译；静态前端从 `web/` 磁盘读取，移动 exe 必须带 `web/`、`migrations/`。
9. **浏览器范围**：目标为现代 Chrome/Edge；旧版浏览器/无 JS 环境不可用。前端无构建、无 CDN、无 webfont。
10. **发布状态**：`v0.1.0-alpha` → `bb19083`、`v0.2.0-rc1` → `83fa3f0`、`v0.3.0` → 当前 HEAD；v0.3 由 H4 签 **PASS with documented residual R-1**。
11. **前版残余（非阻塞）**：v0.2 F6 披露的重复 `fzs_uid` Set-Cookie、DB/SSE 卡片 `content_text` 上限、citation footer 验证范围等仍记录在 `docs/ACCEPTANCE_REPORT.md` 与 `qa/security/FINAL_SECURITY_AUDIT.md`。

## 快速索引

| 内容 | 路径 |
|---|---|
| API 契约 | `docs/api_contract.md` |
| 任务板 | `docs/TASK_BOARD.md` |
| v0.3 指标报告 | `docs/METRICS_REPORT.md` |
| 验收报告 | `docs/ACCEPTANCE_REPORT.md` |
| v0.3 最终 QA | `qa/v03/FINAL_QA.md` |
| v0.2 最终 QA | `qa/FINAL_QA.md` |
| F6 安全审计 | `qa/security/FINAL_SECURITY_AUDIT.md` |
| 启动/停止/构建 | `scripts/start.ps1`、`scripts/stop.ps1`、`scripts/build.ps1` |
| WSL 检查 | `scripts/dev-wsl.sh` |
| 前端说明 | `web/README.md` |
| v0.3 真实证据 | `qa/v03/evidence/` |
| v0.2 真实 E2E 证据 | `qa/evidence/` |
| 前端 mock 截图 | `web/_evidence/` |
| 本地基础设施 | `docker-compose.yml` |

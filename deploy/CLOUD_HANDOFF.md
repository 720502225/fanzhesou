# FanZheSou v0.6.1 — 云端 AI 接手指南

> **给服务器上的 AI 代理：** 你接手的是 `FanZheSou` 的**公网部署与最终联调**，不是重写项目。
> 项目代码已封版在 Git tag `v0.6.1`；当前只在 Windows 本机跑过，**没有云服务器、没有 DNS、没有证书、没有真实 OAuth 联调**。
> 你的任务：在一台**全新 Ubuntu** 上把它部署到 `https://<DOMAIN>`，完成 OAuth 登录验收，交回可运行链接和验证结果。
>
> **文件位置：** 本文档在 `master` 最新 docs commit 中，请 clone 默认分支读取；构建发布二进制时 checkout 代码 commit `d0229cc`（`v0.6.1` tag 指向其上的 docs 签收 commit `203ef98`，代码相同）。
>
> 先读仓库里的：
> - `deploy/DEPLOY.md`（详细生产 runbook，本文件是交接摘要 + 从 GitHub 部署路径）
> - `.env.example`
> - `deploy/nginx.conf.example`
> - `deploy/fanzhesou.service`
>
> **安全铁律：** 不把任何真实 Key / Secret / OAuth Token 写入仓库、GitHub、前端、日志、截图或你的回复。本文所有 `<...>` 都由 owner 通过安全渠道提供。

---

## 0. 当前真实状态（不要假设已完成）

| 项 | 状态 |
|---|---|
| 代码 | `v0.6.1`，annotated tag 指向 docs commit `203ef981b66f365a18149caae7edfa5204795aff` |
| 发布二进制 | 从代码 commit `d0229cc2e6cf6b9ddb51287846169055326c0fb5` 构建，`vcs.modified=false` |
| 二进制是否在 Git | **否**。`bin/` 被忽略；GitHub 上只有源码/web/migrations/deploy |
| 本机验证 | Windows 计划任务 `FanZheSou-v061`，`0.6.1/mysql/redis`，limits 八值正确 |
| 云服务器 | **未创建/未部署** |
| 域名/DNS | **未配置** |
| TLS | **未签发** |
| OAuth AppID/AppKey | **未写入项目 `.env`**；owner 手上有 |
| 知乎 Access Secret / DeepSeek Key | 只在 owner 本机 `.env`，**不在 Git** |
| 真实 OAuth 登录/退出/过期 | **未做过公网 HTTPS 联调** |
| `zhihu-cli-skill` CLI | **未安装、未授权**（项目本身不依赖它；这是可选的 agent 工具） |
| P0 | 旧 DeepSeek/知乎凭据 **ACCEPTED RISK / NOT ROTATED**；上线用新凭据 |

---

## 1. 开工前先向 owner 索取（不要从 GitHub 找）

必须拿到：

1. 服务器：`<SERVER_IP>`、SSH 用户（建议非 root）、sudo 权限；
2. 一个域名 `<DOMAIN>` 的 DNS 管理权（A 记录指向服务器）；
3. `<EMAIL>`（Let's Encrypt 到期通知）；
4. `<DEEPSEEK_API_KEY>`（服务端 DeepSeek，**不是**浏览器 BYOK Key）；
5. `<ZHIHU_ACCESS_SECRET>`（服务端知乎 Access Secret）；
6. `<ZHIHU_OAUTH_APP_ID>`、`<ZHIHU_OAUTH_APP_KEY>`（赛事 OAuth 应用凭据）；
7. 已登记的回调地址，必须逐字匹配：
   `https://<DOMAIN>/api/v1/auth/zhihu/callback`；
8. 一个测试知乎账号（不要用 owner 的个人主账号）；
9. GitHub 仓库访问方式（public URL，或 private repo 的 deploy key/token）。

缺少 1–7 任一项，**不要伪造部署完成**；先向 owner 报告缺什么。

---

## 2. 从 GitHub 部署（全新 Ubuntu）

以下命令以 Ubuntu 22.04/24.04、`<DOMAIN>` 已解析到本机、SSH 可登录为前提。
把 `<REPO_URL>` 换成 GitHub 地址。

### 2.1 系统依赖 + 防火墙

```bash
sudo apt update
sudo apt install -y git curl jq nginx mysql-server redis-server \
  certbot python3-certbot-nginx ufw
sudo ufw allow OpenSSH
sudo ufw allow 'Nginx Full'
sudo ufw --force enable
sudo ufw status
```

不要先启用 UFW 再放行 SSH，否则会把自己锁在外面。

### 2.2 安装 Go 1.23（如果没有预编译二进制）

项目要求 Go 1.23+。官方 linux-amd64 包：

```bash
curl -fsSL https://go.dev/dl/go1.23.12.linux-amd64.tar.gz -o /tmp/go.tgz
sudo rm -rf /usr/local/go
sudo tar -C /usr/local -xzf /tmp/go.tgz
export PATH=/usr/local/go/bin:$PATH
go version   # go1.23.12
```

> 如果 owner 提供了已构建的 `fanzhesou-linux`（sha256 以 release 为准），可跳过 Go 安装，直接上传/下载该二进制到 `/opt/fanzhesou/fanzhesou-linux`。不要用 `vcs.modified=true` 的产物。

### 2.3 clone + 构建

```bash
sudo git clone <REPO_URL> /opt/fanzhesou
cd /opt/fanzhesou
sudo useradd --system --home /opt/fanzhesou --shell /usr/sbin/nologin fanzhesou || true
sudo mkdir -p /opt/fanzhesou/logs

# 若要与发布 sha 对齐，用代码 commit；否则用当前 tag 构建并记录自己的 sha
sudo git checkout d0229cc2e6cf6b9ddb51287846169055326c0fb5
sudo CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  /usr/local/go/bin/go build -trimpath -ldflags "-s -w" \
  -o /opt/fanzhesou/fanzhesou-linux ./cmd/server

file /opt/fanzhesou/fanzhesou-linux
sha256sum /opt/fanzhesou/fanzhesou-linux
```

说明：官方发布的 v0.6.1 二进制来自 `d0229cc`，tag `v0.6.1` 在其上多了纯 docs 提交 `203ef98`。从 tag 构建代码等价，但 `vcs.revision`/sha 会不同；要复现发布 sha，就 checkout `d0229cc`。

### 2.4 目录权限

```bash
sudo chown -R fanzhesou:fanzhesou /opt/fanzhesou
sudo chown root:fanzhesou /opt/fanzhesou/.env 2>/dev/null || true
sudo chmod 0640 /opt/fanzhesou/.env 2>/dev/null || true
```

`.env` 在下一步创建；最终权限必须是 root:fanzhesou 0640 或 0600，不能 world-readable。

---

## 3. MySQL / Redis

### 3.1 MySQL

```bash
sudo mysql -e "CREATE DATABASE IF NOT EXISTS fanzhesou DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;"
sudo mysql -e "CREATE USER IF NOT EXISTS 'fanzhesou'@'127.0.0.1' IDENTIFIED BY '<DB_PASS>';"
sudo mysql -e "GRANT ALL PRIVILEGES ON fanzhesou.* TO 'fanzhesou'@'127.0.0.1'; FLUSH PRIVILEGES;"
```

**ngram 必须开启**（反馈全文索引需要）：

```bash
printf '[mysqld]\nngram_token_size=2\n' | sudo tee /etc/mysql/mysql.conf.d/fanzhesou.cnf
sudo systemctl restart mysql
```

`<DB_PASS>` 不要含未转义的 `@ : /`，或把 DSN 中密码做 URL 编码。

### 3.2 Redis

```bash
sudo sed -i 's/^# requirepass .*/requirepass <REDIS_PASSWORD>/' /etc/redis/redis.conf
sudo systemctl restart redis-server
redis-cli -a '<REDIS_PASSWORD>' ping   # 预期 PONG
```

Redis/MySQL 都只监听本机或内网；不要把 3306/6379 暴露公网。

---

## 4. 创建 `.env`

从 `.env.example` 复制，**在服务器上**填值。不要从 GitHub 找 `.env`；它不在仓库里。

```bash
sudo cp /opt/fanzhesou/.env.example /opt/fanzhesou/.env
sudo nano /opt/fanzhesou/.env
sudo chown root:fanzhesou /opt/fanzhesou/.env
sudo chmod 0640 /opt/fanzhesou/.env
```

至少确保：

```ini
APP_ADDR=127.0.0.1:8080
APP_ENV=production
LOG_LEVEL=info

DEEPSEEK_API_KEY=<DEEPSEEK_API_KEY>
ZHIHU_ACCESS_SECRET=<ZHIHU_ACCESS_SECRET>

MYSQL_DSN=fanzhesou:<DB_PASS>@tcp(127.0.0.1:3306)/fanzhesou?parseTime=true&charset=utf8mb4&collation=utf8mb4_unicode_ci&timeout=3s&readTimeout=5s&writeTimeout=5s
REDIS_ADDR=127.0.0.1:6379
REDIS_PASSWORD=<REDIS_PASSWORD>

COOKIE_SECURE=true
ALLOW_DEMO_FALLBACK=false

ZHIHU_OAUTH_APP_ID=<ZHIHU_OAUTH_APP_ID>
ZHIHU_OAUTH_APP_KEY=<ZHIHU_OAUTH_APP_KEY>
ZHIHU_OAUTH_REDIRECT_URI=https://<DOMAIN>/api/v1/auth/zhihu/callback

FREE_DECISION_QUOTA=2
DAILY_FREE_GLOBAL_CAP=200

ZHIHU_MAX_CALLS=5000
GLOBAL_MAX_CALLS=5000
HOT_LIST_MAX_CALLS=100
QUESTION_MAX_CALLS=100
USER_DATA_MAX_CALLS=10000

BYOK_DAILY_SEARCH_LIMIT=25
BYOK_DAILY_IP_LIMIT=50
CLARIFY_DAILY_IP_LIMIT=50

TRACE_LOG_ENABLED=false
TRACE_LOG_DIR=logs/traces
```

规则：

- 值后面**不能写行内 `#` 注释**（systemd `EnvironmentFile` 会把注释算进值）；
- 保存为 **UTF-8 无 BOM**；
- `COOKIE_SECURE=true` 必须与 HTTPS 匹配；
- `ALLOW_DEMO_FALLBACK=false`，否则缺 Key 会静默返回 demo 答案；
- `ZHIHU_OAUTH_REDIRECT_URI` 必须与知乎赛事控制台登记值**逐字一致**（协议、域名、端口、路径、尾部斜杠）。

---

## 5. systemd 启动

```bash
sudo install -m 0644 /opt/fanzhesou/deploy/fanzhesou.service /etc/systemd/system/fanzhesou.service
sudo systemctl daemon-reload
sudo systemctl enable --now fanzhesou
sudo systemctl status fanzhesou --no-pager
```

确认：

```bash
curl -s http://127.0.0.1:8080/api/v1/healthz | jq .
```

期望：

```json
{
  "version": "0.6.1",
  "storage": "mysql",
  "cache": "redis",
  "engine": "deepseek",
  "oauth_enabled": true,
  "zhihu_configured": true,
  "deepseek_server_key": true,
  "limits": {
    "zhihu_max_calls": 5000,
    "global_max_calls": 5000,
    "hot_list_max_calls": 100,
    "question_max_calls": 100,
    "user_data_max_calls": 10000,
    "byok_daily_search_limit": 25,
    "byok_daily_ip_limit": 50,
    "clarify_daily_ip_limit": 50
  }
}
```

如果 `storage=memory` 或 `cache=memory`，**不要继续**；先修 MySQL/Redis。

---

## 6. DNS、证书、nginx

### 6.1 DNS

先确认 `<DOMAIN>` 的 A 记录已指向 `<SERVER_IP>`：

```bash
dig +short <DOMAIN>
```

没有解析就不要申请证书。

### 6.2 证书

```bash
sudo systemctl stop nginx 2>/dev/null || true
sudo certbot certonly --standalone -d <DOMAIN> \
  --non-interactive --agree-tos -m <EMAIL>
```

### 6.3 nginx

```bash
sudo cp /opt/fanzhesou/deploy/nginx.conf.example /etc/nginx/sites-available/fanzhesou
sudo sed -i 's/fanzhesou\.example\.com/<DOMAIN>/g' /etc/nginx/sites-available/fanzhesou
sudo ln -sf /etc/nginx/sites-available/fanzhesou /etc/nginx/sites-enabled/fanzhesou
sudo rm -f /etc/nginx/sites-enabled/default
sudo nginx -t
sudo systemctl enable --now nginx
```

必须看到 `syntax is ok` / `test is successful`。然后：

```bash
curl -sI https://<DOMAIN>/ | head -1     # HTTP/2 200
```

---

## 7. OAuth 真实联调（必须做，不要用 Mock 替代）

1. 到知乎赛事控制台登记/核对回调：
   `https://<DOMAIN>/api/v1/auth/zhihu/callback`
2. 把 AppID/AppKey 写入服务器 `.env`（**只写服务器**）；
3. `sudo systemctl restart fanzhesou`；
4. `/healthz` 必须 `oauth_enabled=true`；
5. 用测试知乎账号在真实浏览器完成：
   - 登录 → 回调成功 → 会话建立；
   - `GET /api/v1/auth/zhihu/me` 返回当前用户；
   - 退出 → 会话失效；
   - 模拟/等待 token 失效，确认不会自动切换到 Access Secret 所属账号；
   - 浏览器 URL、前端响应、日志、截图中没有 AppKey/Access Secret/OAuth Token。
6. 登录只用于身份和用户数据；**搜索始终使用站方 `ZHIHU_ACCESS_SECRET`**，不会切到用户个人额度。

如果回调报 `oauth_state_invalid`，优先检查 `COOKIE_SECURE` 与 HTTPS 是否匹配、回调地址是否逐字一致。

---

## 8. 上线验收（逐项交回）

- [ ] `https://<DOMAIN>` 公网可打开，HTTP/2 200；
- [ ] `/healthz`：`0.6.1 / mysql / redis / engine=deepseek / oauth_enabled=true`；
- [ ] limits 八值：`5000/5000/100/100/10000/25/50/50`；
- [ ] OAuth 登录、`/me`、退出、token 失效处理通过；
- [ ] 一次真实搜索：clarify 3 问 + SSE 卡片正常；记录消耗的知乎/DeepSeek 调用数；
- [ ] 1440×900 与 400×844 页面无横向溢出、0 console/pageerror；
- [ ] 402 文案精确：`免费体验已用完，填入你的 DeepSeek Key 可继续；不占免费次数，DeepSeek 费用由你的账户承担，知乎检索仍使用站方额度`；
- [ ] BYOK 25/身份/日、50/IP/日，clarify 50/IP/日；超限 429 code 正确；
- [ ] `systemctl status fanzhesou` 正常，`journalctl -u fanzhesou` 无 ERROR；
- [ ] `sha256sum /opt/fanzhesou/fanzhesou-linux` 记录；
- [ ] 没有 `.env`、`logs/`、`bin/` 被 Git 跟踪；没有 secret 出现在日志/截图/回复；
- [ ] 旧 P0 凭据已轮换（或 owner 明确书面接受风险）；
- [ ] 交回：公网 URL、health JSON、OAuth 测试结果、截图、二进制 sha、Git commit/tag。

---

## 9. `zhihu-cli-skill`（可选，项目本身不依赖）

项目是 Go 直接调用知乎 Open API，**不需要 CLI 才能运行**。只有当你（agent）想使用该 skill 的 CLI 研究/额度能力时，才需要安装：

```bash
# 先解压/上传 skill 到服务器，例如 /opt/zhihu-skill
bash /opt/zhihu-skill/zhihu/scripts/run.sh status
# installed=false 时，先向 owner 请求安装同意，再：
bash /opt/zhihu-skill/zhihu/scripts/setup.sh
# 按输出保存 binary_path；用 stdin 注入 Access Secret，绝不明文回显：
<binary_path> auth set --secret-stdin
<binary_path> auth status --verify
<binary_path> me contents --type all --limit 1
```

注意：

- `App Key` **不是** `Access Secret`；`auth set` 需要的是 owner 的 Access Secret。
- `auth status --verify` 和 `me contents` 会消耗接口额度；得到 owner 同意再做。
- CLI 的凭据存储与项目 `.env` 是两套，互不替代。
- 不把 CLI 输出中的 token/secret 写入文件或回复。

---

## 10. 禁止事项

- 不把 `.env`、AppKey、Access Secret、OAuth Token 提交到 GitHub；
- 不把本机 `.env` 打包上传/公开；
- 不用 `vcs.modified=true` 的二进制上线；
- 不用 `0.6.0` 二进制（额度会被钳回旧上限、且没有 BYOK/clarify 日限）；
- 不把 MySQL 3306/Redis 6379 暴露公网；
- 不跳过 `nginx -t`、certbot DNS 检查、MySQL/Redis healthy 检查；
- 不在缺少 key/域名/证书时声称“部署完成”；
- 不把 Mock OAuth 当成真实联调。

## 11. 如果卡住，向 owner 报告

报告格式：

```text
阻塞项：<DNS / 证书 / OAuth 回调 / Secret / 服务器权限 / 其他>
已完成：<...>
失败命令与错误：<...>
需要 owner 做什么：<...>
```

不要猜测 Secret，不要改代码绕过鉴权，不要用真实用户数据做测试。

---

**交接目标：** 上线 `https://<DOMAIN>`，`healthz` 全绿，OAuth 真实登录/退出/失效通过，搜索与额度提示正常，然后把链接、health JSON、截图、二进制 sha 和 commit/tag 交回 owner。

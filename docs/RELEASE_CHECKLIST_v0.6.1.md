# FanZheSou v0.6.1 发布清单（QA 门禁全绿；annotated v0.6.1 指向本 docs commit）

> **状态：已封版（annotated v0.6.1 指向本 docs commit）。** 本清单只给 parent / Release executor 执行；
> commit / tag 已由 Release executor 执行一次，**不 push**。

## 1. 范围

- v0.6.1 是**成本与文案收口**：站方知乎额度提到正式值、BYOK / clarify 加每日限额、清理"无限使用"文案。
- **搜索链路未变**（规划 / 检索 / 分批 stance gate / 摘要 / 候选排序与 v0.6.0 相同）。
- **未重跑真实三用例**：真实调用与预算证据仍引用 v0.6.0 的那一轮
  （**35/35** 断言、**13/16** data API，`run_id=2026-12-06T14-25-52-464Z`）；v0.6.1 不重新定义这些数字。

## 2. 门禁（已完成）

| 门 | 计数 |
|---|---|
| `go test -race` | 16 包（13 ok + 3 无测试文件）、**419 顶层（415 PASS + 4 SKIP），0 FAIL**；4 个 SKIP 为 MySQL/Redis 集成测试（外部服务未配置），**不得**写成"16 包全部测试均 PASS" |
| `go vet ./...` | 0 问题、exit 0 |
| QA matrix | **24/24** |
| security scan | **13/13** |
| `check_static` | **382 / 0** |
| `smoke` | **618 / 0** |
| `browser-v06.mjs` | **420 / 0** |
| 真 Chrome UI | **54/54** |
| `--self-test` / `--dry-run` | 5 / 0；0 次 HTTP |
| 旧值声明 | 380/0、617/0、418/0、153/153 只属于 v0.6.0，不得当 v0.6.1 证据 |

## 3. 额度与限流（已实现，见 `.env.example` / `deploy/DEPLOY.md` §4）

- 8 个限额值：**5000 / 5000 / 100 / 100 / 10000**（站方知乎）+ **25 / 50 / 50**（BYOK 身份、BYOK IP、clarify IP）；三个日限硬上限 **1000**。
- 登录与匿名**都消耗站方知乎额度**；BYOK **只替换 DeepSeek**，检索始终用站方 access secret（登录 token 仅用于收藏夹等个性化数据）。
- 超限：BYOK / clarify → **429**（`byok_daily_limit` / `byok_ip_limit` / `clarify_daily_limit`，文案含「请明日 00:00 UTC 后再试」）；免费额度耗尽 → **402** `free_quota_exceeded`。

## 4. 构建（待授权，从冻结 commit 重建）

```bash
cd /mnt/d/projects/fanzhesou
CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o bin/fanzhesou-linux ./cmd/server
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o bin/fanzhesou.exe   ./cmd/server
```

- 必须 `vcs.revision=<冻结 commit>`、**`vcs.modified=false`**；**不得**使用本地验证构建（`vcs.modified=true`）。
- 记录双端 sha256 / 字节数 / `file` 类型 / `go version -m`，写入 `qa/v06/FINAL_QA.md` 与 tag message。
- 归档到仓库外 `v06-recheck/dist/v0.6.1/`（含 `SHA256SUMS`），不入库、不 push。

## 5. Commit 与 tag（annotated v0.6.1 指向本 docs commit）

- **只 add**：源码 / docs / qa 源码 / deploy / `.env.example`；**排除** `qa/v06/evidence/`、`logs/`、`bin/`、`dist/`、`.env`。
- commit 信息含真实计数（419 顶层、matrix 24/24、security 13/13、382/618/420、UI 54/54）。
- annotated tag：`git tag -a v0.6.1 -F <message>`，**不 push**；tag 指向本 docs commit。
- tag message 必须含：单行摘要、门禁计数、双端 sha、**P0 caveat**、**6 条 P1 披露**（v0.6.0 的 5 条 + v0.6.1 新增 1 条）、"未重跑真实三用例、基线为 v0.6.0 的 35/35、13/16"。

## 6. 回滚

- 未 push 前：`git tag -d v0.6.1`、必要时 `git reset --soft HEAD~N`（保留改动）。
- 已 push（本轮不 push）：不要删远端 tag，追加 `v0.6.2` 修复并在发布说明注明。
- 线上回滚：把 `bin/fanzhesou-linux` 换回 v0.6.0 产物（`d36d566d…f2ffb`）并重启；schema 未变。

## 7. 必须披露（发布说明逐字保留）

- **额度口径（UI 原文披露）**：匿名与登录用户的知乎检索都由站方额度支持；BYOK 只替换 DeepSeek Key。
- **P0 = ACCEPTED RISK / NOT ROTATED**：旧 DeepSeek / 知乎凭据未轮换，风险由 owner 接受，**不是安全 PASS**。
- **P1（v0.6.0 遗留 5 条，v0.6.1 未修）**：N 卡第 4 卡极性反了；Case1 首卡是条件句；Case3 第 4 点是列表碎片；A 卡摘要 overclaim（池内 0 条掉驱动）；A 侧召回弱（1 卡 1 点 vs N 侧 3/3）。
- **P1（v0.6.1 新增 1 条）**：仓库内缺 HTTP body 级 429 断言（仅 status/code + 静态模板）；外部真 Chrome 已对 UI 文案做过 **54/54** 断言；429 无专用额度弹窗 / 无 `Retry-After` 提示。
- v0.6.1 **未重跑真实三用例**；真实检索/预算证据仍以 v0.6.0 那轮为准。
- 部署未落地：无服务器 / 无 DNS / 无证书 / OAuth 未申请。

## 8. 发布后检查

- `git tag --list v0.6.1` 有且仅有 `v0.6.1`；`git rev-parse v0.6.1^{commit}` == `git rev-parse HEAD`。
- `git cat-file -t v0.6.1` == `tag`；tag message 无 `<...>` 占位符。
- `git status --porcelain` 为空；`qa/v06/evidence/` 未被跟踪。
- `/healthz` 返回 `0.6.1`；`check_static`/`smoke`/`browser`/matrix/security 计数与 §2 一致。

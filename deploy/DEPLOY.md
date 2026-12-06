# FanZheSou v0.6 — Linux deployment guide

Single host: one Go binary behind nginx, with MySQL 8 and Redis 7 either on the same
host or reachable over the local network. The binary serves both the API (`/api/v1/...`)
and the frontend (`/`), so there is no separate static root and no Node runtime.

For local Windows development see `README.md` and `scripts/start.ps1`; this guide is
the production path.

---

## 0. What you need before the 10-minute clock starts

The runbook below takes ~10 minutes **only if this list is already in place**. Provision
it first; chasing DNS or a missing credential mid-run is what turns 10 minutes into two
hours.

| Requirement | Detail |
| --- | --- |
| Host | Ubuntu 22.04/24.04 (or any distro with systemd), 2 vCPU / 2 GB RAM / 20 GB disk. `fanzhesou-linux` is a static amd64 binary — no Go, no libc deps on the server. |
| Packages | `nginx`, `mysql-server` (8.0+) or `docker.io` + `docker-compose`, `redis-server` (7+) or the same compose file, `certbot` + `python3-certbot-nginx`, `curl`, `jq`. |
| DNS | An `A` (and `AAAA` if you have one) record for your domain already resolving to the host **before** you request a certificate. |
| TLS | Ports 80 and 443 reachable from the internet if using Let's Encrypt HTTP-01. Otherwise a certificate + key you place on disk. |
| Domain | One hostname, used in `server_name`, `ZHIHU_OAUTH_REDIRECT_URI` and the certificate. No path prefix. |
| Credentials | `DEEPSEEK_API_KEY`, `ZHIHU_ACCESS_SECRET`. For login: the Zhihu OAuth `AppID` / `AppKey` and the redirect URI registered in the Zhihu console. |
| Credential state | The DeepSeek / Zhihu secrets used in this release are the **old, un-rotated** ones — see §12. Do not paste production-billed keys into a public demo host. |

> **Status of this document.** It targets the **v0.6.1** release. The version a binary
> reports is whatever `cmd/server` was compiled with — always read it from
> `curl -s http://127.0.0.1:8080/api/v1/healthz | jq -r .version` instead of trusting this
> page. The signed **v0.6.0** artifact was built from commit `e3d03c1` with
> `vcs.modified=false`; the **v0.6.1** artifact must be rebuilt the same way from its own
> frozen commit. Never ship a `vcs.modified=true` build and never reuse a previous version's
> `sha256sum`.

---

## 1. The 10-minute runbook

Replace `fanzhesou.example.com` and `203.0.113.10` with your own values. Commands are
copy-pasteable on Ubuntu; run the laptop steps where you built the binary.

**A. Laptop — build and ship (2 min)**

```powershell
# Windows PowerShell, from the repository root
powershell -ExecutionPolicy Bypass -File scripts\build.ps1 -Target linux -Vet
# -> bin/fanzhesou-linux + printed sha256
```

```powershell
# Copy the deployment payload (never .env, bin/ or logs/)
scp bin\fanzhesou-linux deploy\fanzhesou.service deploy\nginx.conf.example root@203.0.113.10:/tmp/
scp -r web migrations root@203.0.113.10:/tmp/
scp .env.example root@203.0.113.10:/tmp/
```

**B. Host — layout, accounts, database (3 min)**

```bash
sudo mkdir -p /opt/fanzhesou/logs
sudo cp -r /tmp/web /tmp/migrations /opt/fanzhesou/
sudo install -m 0755 /tmp/fanzhesou-linux   /opt/fanzhesou/fanzhesou-linux
sudo install -m 0644 /tmp/fanzhesou.service /etc/systemd/system/fanzhesou.service
sudo useradd --system --home /opt/fanzhesou --shell /usr/sbin/nologin fanzhesou || true

# Database + user (choose your own password; it must match MYSQL_DSN)
sudo mysql -e "CREATE DATABASE IF NOT EXISTS fanzhesou DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;"
sudo mysql -e "CREATE USER IF NOT EXISTS 'fanzhesou'@'127.0.0.1' IDENTIFIED BY 'CHANGE_ME';"
sudo mysql -e "GRANT ALL PRIVILEGES ON fanzhesou.* TO 'fanzhesou'@'127.0.0.1'; FLUSH PRIVILEGES;"

# Redis password (skip if Redis is private to the host and you accept that)
sudo sed -i 's/^# requirepass .*/requirepass CHANGE_ME_REDIS/' /etc/redis/redis.conf
sudo systemctl restart redis-server
```

**C. Host — .env (2 min)**

```bash
sudo cp /tmp/.env.example /opt/fanzhesou/.env
sudo nano /opt/fanzhesou/.env      # set at least: secrets, DSN, REDIS_PASSWORD,
                                   # COOKIE_SECURE=true, APP_ADDR=127.0.0.1:8080,
                                   # ALLOW_DEMO_FALLBACK=false
sudo chown root:fanzhesou /opt/fanzhesou/.env
sudo chmod 0640 /opt/fanzhesou/.env
```

`sudo chown -R fanzhesou:fanzhesou /opt/fanzhesou` also works; just keep `.env` out of
world-read (`0600`/`0640`). Never put an inline `#` comment after a value — see §4.

**D. Host — certificate, nginx, start (3 min)**

```bash
# 1) Certificate FIRST, standalone: the TLS server block below references files that
#    do not exist yet, so nginx cannot load it before certbot has run.
sudo systemctl stop nginx 2>/dev/null || true      # port 80 must be free
sudo certbot certonly --standalone -d YOUR_DOMAIN --non-interactive --agree-tos -m you@example.com

# 2) Site config. The sed rewrites server_name AND both certificate paths.
sudo cp /tmp/nginx.conf.example /etc/nginx/sites-available/fanzhesou
sudo sed -i 's/fanzhesou\.example\.com/YOUR_DOMAIN/g' /etc/nginx/sites-available/fanzhesou
sudo ln -sf /etc/nginx/sites-available/fanzhesou /etc/nginx/sites-enabled/fanzhesou
sudo rm -f /etc/nginx/sites-enabled/default

sudo nginx -t && sudo systemctl enable --now nginx

sudo systemctl daemon-reload
sudo systemctl enable --now fanzhesou
```

Renewal afterwards: `sudo certbot renew --deploy-hook 'systemctl reload nginx'` (the
`--dry-run` flag validates it without spending a rate limit).

**E. Verify (immediately)**

```bash
curl -s http://127.0.0.1:8080/api/v1/healthz | jq '{version, storage, cache, engine, oauth_enabled, zhihu_configured, deepseek_server_key}'
curl -sI https://YOUR_DOMAIN/ | head -1
sudo journalctl -u fanzhesou -n 30 --no-pager
```

Expected: `version` equal to the release you deployed (`0.6.1` after this upgrade), `storage:"mysql"`, `cache:"redis"`, `engine:"deepseek"`,
`HTTP/2 200`. Anything else is covered in §11 before you touch the DNS again.

---

## 2. What you deploy

| Piece | Where it comes from | Notes |
| --- | --- | --- |
| `fanzhesou-linux` | built from `./cmd/server` | single static binary, `CGO_ENABLED=0`, ~11 MB, no runtime deps |
| `web/` | repository | static frontend; the binary serves it itself. `web/index.html` must exist, otherwise the process still starts but serves the API only |
| `migrations/schema.sql` | repository | applied by the binary at startup, idempotent, additive |
| `.env` | you create it | secrets live only here; never committed |
| MySQL 8.0 | your host or `docker-compose.yml` | decisions, feedback, sessions, quota ledger |
| Redis 7 | your host or `docker-compose.yml` | cache, quota counters, rate limits, sessions |

Layout on the host (this is what the systemd unit — `WorkingDirectory=/opt/fanzhesou` —
expects, because every relative path in `.env` resolves against it):

```
/opt/fanzhesou/
├── fanzhesou-linux        # 0755, owned by fanzhesou
├── .env                   # 0600/0640, not world-readable
├── web/                   # static frontend (index.html, app.js, styles.css, mock.js)
├── migrations/schema.sql
└── logs/                  # must exist before first start (see §6)
    ├── server.log         # runtime log (stdout is mirrored to journald)
    └── traces/            # only when TRACE_LOG_ENABLED=true
```

> `bin/` and `.env` are gitignored. The binary is deliberately not committed — build it
> per release or attach it to the release notes.

---

## 3. Build and verify the binary

On a machine with Go 1.23+ (WSL is fine):

```bash
cd /path/to/fanzhesou
mkdir -p bin
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o bin/fanzhesou-linux ./cmd/server
file bin/fanzhesou-linux        # ELF 64-bit LSB executable, x86-64, statically linked, stripped
sha256sum bin/fanzhesou-linux   # record this next to the release notes
```

Or from Windows PowerShell (wraps the same command, optionally runs `go vet`, prints the hash):

```powershell
powershell -ExecutionPolicy Bypass -File scripts\build.ps1 -Target linux -Vet
# -> bin\fanzhesou-linux
```

Provenance is embedded, so a deployed binary can be identified without a build number:

```bash
go version -m /opt/fanzhesou/fanzhesou-linux | grep -E 'go1|vcs\.|GOOS|GOARCH|CGO'
```

A binary built from a dirty tree reports `vcs.modified=true`. That is expected during
development and must **not** be the artifact you ship as a release.

For a local smoke test on Windows: `scripts\build.ps1` alone builds `bin\fanzhesou.exe`.

---

## 4. Configure `.env`

Start from `.env.example`. Production values that differ from the template:

```ini
APP_ADDR=127.0.0.1:8080
APP_ENV=production
LOG_LEVEL=info

DEEPSEEK_API_KEY=CHANGE_ME
ZHIHU_ACCESS_SECRET=CHANGE_ME

MYSQL_DSN=fanzhesou:CHANGE_ME@tcp(127.0.0.1:3306)/fanzhesou?parseTime=true&charset=utf8mb4&collation=utf8mb4_unicode_ci&timeout=3s&readTimeout=5s&writeTimeout=5s
REDIS_ADDR=127.0.0.1:6379
REDIS_PASSWORD=CHANGE_ME

COOKIE_SECURE=true
ALLOW_DEMO_FALLBACK=false

ZHIHU_OAUTH_APP_ID=CHANGE_ME
ZHIHU_OAUTH_APP_KEY=CHANGE_ME
ZHIHU_OAUTH_REDIRECT_URI=https://fanzhesou.example.com/api/v1/auth/zhihu/callback

FREE_DECISION_QUOTA=2
DAILY_FREE_GLOBAL_CAP=200

# Site-owned Zhihu budget (v0.6.1 official values). Spent by EVERY search, anonymous
# or logged in; a browser-supplied DeepSeek key (BYOK) does not add budget here.
ZHIHU_MAX_CALLS=5000
GLOBAL_MAX_CALLS=5000
HOT_LIST_MAX_CALLS=100
QUESTION_MAX_CALLS=100
USER_DATA_MAX_CALLS=10000

# BYOK is NOT unlimited (v0.6.1): it replaces DeepSeek only. These bound abuse.
BYOK_DAILY_SEARCH_LIMIT=25
BYOK_DAILY_IP_LIMIT=50
CLARIFY_DAILY_IP_LIMIT=50

TRACE_LOG_ENABLED=false
TRACE_LOG_DIR=logs/traces
```

### Two rules that break deployments

1. **No inline comments.** `APP_ADDR=127.0.0.1:8080   # behind nginx` keeps
   `# behind nginx` inside the value once systemd loads the file through
   `EnvironmentFile=` (which `deploy/fanzhesou.service` does), and the process exits with
   `config: APP_ADDR must not be empty` / `invalid address`. A comment must be a whole line
   starting with `#`.
2. **`EnvironmentFile` wins over the file's own parsing.** `config.Load` reads `.env` with
   godotenv and then applies real environment variables on top, and godotenv never
   overwrites a variable that already exists. So whatever systemd exports is what the
   binary uses; a typo in the unit file is not corrected by `.env`. Corollary: the same
   `.env` must parse under **both** parsers, which is why the two rules above matter.

3. **Save the file without a UTF-8 BOM.** A `.env` written by Windows PowerShell 5.1
   (`Set-Content -Encoding utf8`) or an older Notepad starts with a BOM, and godotenv
   refuses it: `load config: config: load /opt/fanzhesou/.env: unexpected character "\ufeff"
   in variable name`. The file on the server should be plain UTF-8 (LF or CRLF, both fine).

### Notes on individual values

- `COOKIE_SECURE=true` makes the UID/session/OAuth-state cookies `Secure`, so the browser
  only sends them over HTTPS. Leave it `false` only for plain-HTTP localhost. Cookies are
  always `HttpOnly` and `SameSite=Lax` (the OAuth state cookie must survive the redirect
  from Zhihu, which Lax allows). A mismatch here is the #1 cause of
  `oauth_state_invalid` after login.
- **OAuth is configuration-only.** With an empty `ZHIHU_OAUTH_APP_ID` / `ZHIHU_OAUTH_APP_KEY`
  the login button renders disabled and anonymous use stays fully functional. To enable
  login, put the three values into `.env`, make sure `ZHIHU_OAUTH_REDIRECT_URI` is the
  public HTTPS callback and is registered in the Zhihu console, then
  `sudo systemctl restart fanzhesou`. No code change, no rebuild.
- **`ALLOW_DEMO_FALLBACK`** (default `true`): without a DeepSeek key the server answers from
  the deterministic offline engine instead of failing. Set it to `false` in production — a
  missing credential then shows up as `engine:"unavailable"` and runs fail loudly instead
  of returning canned answers. `/healthz` exposes the resulting mode either way.
- **Application log**: the binary *always* appends to `<root>/logs/server.log` **and**
  mirrors to stdout (so journald gets it too). `FZS_LOG_FILE=/opt/fanzhesou/logs/fanzhesou.log`
  overrides the path; if the file cannot be opened the process logs a warning and continues
  on stdout only. `FZS_ROOT` overrides the root the relative paths resolve against.
- **`FREE_DECISION_QUOTA`** is capped at 100 and **`DAILY_FREE_GLOBAL_CAP`** at 10000;
  values above the cap are clamped, values `<= 0` fall back to the default.
- **Quota model in v0.6.1 (read before sizing the host).** Three separate budgets:
  1. **Site-owned Zhihu calls** – `ZHIHU_MAX_CALLS` / `GLOBAL_MAX_CALLS` /
     `HOT_LIST_MAX_CALLS` / `QUESTION_MAX_CALLS` / `USER_DATA_MAX_CALLS`
     (5000 / 5000 / 100 / 100 / 10000). Every search spends from this pool, **whether the
     user is anonymous or logged in**; logging in does **not** switch to a personal Zhihu
     credential for retrieval (the login token is only used for personal data such as
     favourites).
  2. **BYOK** – a browser-supplied DeepSeek key **only replaces the DeepSeek model calls**.
     Retrieval still uses the site credential and the budget above. BYOK is therefore
     **not unlimited**: `BYOK_DAILY_SEARCH_LIMIT=25` per identity per **UTC day** and
     `BYOK_DAILY_IP_LIMIT=50` per client IP per UTC day;
     `CLARIFY_DAILY_IP_LIMIT=50` caps clarify calls per IP per UTC day.
     All three clamp to a hard maximum of 1000.
  3. **Free tier** – `FREE_DECISION_QUOTA=2` decisions per anonymous browser,
     `DAILY_FREE_GLOBAL_CAP=200` process-wide per day.
  Over-limit responses: BYOK / clarify → **429** (`byok_daily_limit` / `byok_ip_limit` /
  `clarify_daily_limit`, message ends with "请明日 00:00 UTC 后再试"); free tier →
  **402** (`free_quota_exceeded`). The 0.6.1 402 copy no longer promises unlimited use
  and does not state the 25/50 numbers.
- **Version note.** A 0.6.0 binary clamps the five Zhihu caps to its older maxima
  (4000 / 4000 / 80 / 80 / 5000) and has no BYOK/clarify daily limits; only the 0.6.1
  build honours the values above.

---

## 5. Database and cache

The binary applies `migrations/schema.sql` at startup (idempotent) and then ensures the
few columns/indexes added since — so there is no separate migration step. The database and
user must already exist (§1 B).

**Degraded mode can hide a broken database.** If MySQL is unreachable, the DSN is wrong,
or the schema fails to apply, the server does **not** exit: it falls back to an in-memory
store and keeps serving. Everything then looks healthy while decisions and feedback
disappear on the next restart. Always confirm:

```bash
curl -s http://127.0.0.1:8080/api/v1/healthz | jq -r .storage   # must print: mysql
```

`cache` should print `redis` for the same reason (an in-memory cache re-bills searches and
resets rate limits on restart, and the app still answers).

**MySQL specifics.** Feedback search uses a `FULLTEXT ... WITH PARSER ngram` index, so the
server must be started with `--ngram-token-size=2` (the `docker-compose.yml` in this repo
does that; a plain `apt install mysql-server` does not set it — add it to
`/etc/mysql/mysql.conf.d/mysqld.cnf` under `[mysqld]` and restart if the feedback index
fails to create). The ngram parser itself is built into MySQL 8.0. For a managed MySQL
(RDS/Cloud SQL), verify ngram availability before launch.

Redis needs no schema. If it is remote, set `REDIS_PASSWORD` and restrict the network path.

---

## 6. systemd

The unit ships as `deploy/fanzhesou.service`; copy it rather than retyping:

```bash
sudo install -m 0644 deploy/fanzhesou.service /etc/systemd/system/fanzhesou.service
sudo systemctl daemon-reload
sudo systemctl enable --now fanzhesou
sudo systemctl status fanzhesou --no-pager
```

What it does and why:

```ini
WorkingDirectory=/opt/fanzhesou        # so relative paths + logs/ resolve correctly
ExecStart=/opt/fanzhesou/fanzhesou-linux
EnvironmentFile=-/opt/fanzhesou/.env   # '-' = optional; the binary also reads .env itself
Restart=on-failure
RestartSec=3
ProtectSystem=full                     # /opt/fanzhesou is read-only except logs/
ReadWritePaths=/opt/fanzhesou/logs
```

Two consequences:

- `/opt/fanzhesou/logs` **must exist before the first start** (the runbook creates it).
  `ReadWritePaths=` pointing at a missing directory makes the unit fail at startup with a
  namespacing error, not an application error.
- With `ProtectSystem=full` the application cannot write anywhere else, so keep the log
  file and traces under `/opt/fanzhesou/logs`.

---

## 7. nginx

Copy `deploy/nginx.conf.example`, replace `fanzhesou.example.com` and the TLS paths, then:

```bash
sudo cp deploy/nginx.conf.example /etc/nginx/sites-available/fanzhesou
sudo ln -sf /etc/nginx/sites-available/fanzhesou /etc/nginx/sites-enabled/fanzhesou
sudo nginx -t && sudo systemctl reload nginx
```

The file as shipped was syntax-checked with `nginx -t` on **nginx 1.24.0** (Ubuntu 24.04
package, run from an extracted `.deb`, high ports for the bind check): `syntax is ok`,
`test is successful`. It has **not** been run against your cert paths or your domain — run
`nginx -t` on the host after editing them.

The only non-obvious part is the SSE location for `POST /api/v1/decisions/{id}/search`:

```nginx
proxy_buffering     off;      # stream events as they are written
proxy_cache         off;
proxy_read_timeout  300s;
proxy_send_timeout  300s;
gzip off;                     # gzip also buffers; never compress SSE
proxy_set_header X-Accel-Buffering no;
```

Without `proxy_buffering off` the browser receives the whole run at the end (the UI looks
frozen, then dumps every card at once). With the default 60s read timeout the connection is
cut mid-run. Both fail silently. With this configuration a fake SSE upstream was observed
arriving incrementally (events at 0.1s, 1.1s, 2.1s, 3.1s, 4.0s) and the response carried
`content-type: text/event-stream` and `x-accel-buffering: no`.

Other things the file already handles: `listen 443 ssl http2` (the portable form — the
standalone `http2 on;` directive is a config error on nginx < 1.25.1, including the 1.18
shipped with Ubuntu 22.04 and the 1.24 in 24.04), `X-Forwarded-For $remote_addr`
(the app trusts proxy headers and rate-limits per IP, so a client-supplied chain must not
be honoured), HSTS, and `Cache-Control: no-cache` on `index.html`. Assets under `/static/`
are **not** content-hashed, so they get a short TTL instead of `immutable`.

---

## 8. Verify the deployment

```bash
# Version + which providers are configured (booleans only, never values)
curl -s http://127.0.0.1:8080/api/v1/healthz | jq .
```

Fields that matter: `version` (must equal the deployed release: `0.6.1` after this upgrade), `storage` (`mysql`), `cache` (`redis`), `engine`
(`deepseek` when the key is loaded), `oauth_enabled`, `zhihu_configured`,
`deepseek_server_key`.

```bash
# Frontend over TLS
curl -sI https://fanzhesou.example.com/ | head -1        # HTTP/2 200

# End to end: clarify then stream a search. This spends real provider quota.
curl -s -X POST https://fanzhesou.example.com/api/v1/decisions/clarify \
  -H 'Content-Type: application/json' \
  -d '{"query":"我要不要买一个扫地机器人"}' | jq '{decision_id, mode, questions}'

curl -sN -X POST https://fanzhesou.example.com/api/v1/decisions/<decision_id>/search \
  -H 'Content-Type: application/json' -d '{}' | head -5
```

The SSE command should print `event:` lines within a second or two, not after a minute. A
`402` from a decision endpoint means the free quota is exhausted; `DAILY_FREE_GLOBAL_CAP`
protects the global budget.

---

## 9. Logs, traces and privacy

- Runtime log: `<root>/logs/server.log` **and** stdout/journald (`FZS_LOG_FILE` overrides
  the path). One line per request; health probes stay at debug.
- Traces: `TRACE_LOG_ENABLED=true` writes one JSON file per request under `TRACE_LOG_DIR`
  (`logs/traces/`), including plan/retrieval/stance-gate decisions. Credentials, cookies,
  OAuth codes and Zhihu tokens are redacted recursively before writing; **user content
  (quotes, article bodies) is still personal data** — enable traces only for diagnosis and
  delete old files. The shipped default in `deploy/` production advice is `false`.
- `logs/` is gitignored. Never copy traces into a public issue or commit.

---

## 10. Upgrade and rollback

```bash
# Upgrade
sudo systemctl stop fanzhesou
sudo cp /opt/fanzhesou/fanzhesou-linux /opt/fanzhesou/fanzhesou-linux.bak   # keep the old one
sudo install -m 0755 fanzhesou-linux.new /opt/fanzhesou/fanzhesou-linux
sudo systemctl start fanzhesou
curl -s http://127.0.0.1:8080/api/v1/healthz | jq -r '.version + " " + .storage'
```

```bash
# Rollback: same procedure with the previous binary
sudo systemctl stop fanzhesou
sudo install -m 0755 /opt/fanzhesou/fanzhesou-linux.bak /opt/fanzhesou/fanzhesou-linux
sudo systemctl start fanzhesou
```

The schema is additive, so an older binary keeps working against a newer schema. `.env`
and `logs/` are untouched by an upgrade. If a release needs a frontend change, remember
that `web/` is served from disk: copy it too, and keep the short asset TTL in mind.

---

## 11. Troubleshooting

| Symptom | Cause | Fix |
| --- | --- | --- |
| Unit fails with a namespacing/`ReadWritePaths` error | `/opt/fanzhesou/logs` does not exist | `sudo mkdir -p /opt/fanzhesou/logs && sudo chown fanzhesou:fanzhesou /opt/fanzhesou/logs` |
| Exits with `config: ...` on start | inline `#` comment in `.env`, bad DSN, or `COOKIE_SECURE=yes` style value | see §4; values are validated strictly, booleans accept `true/false/1/0/yes/no/on/off`. `invalid port "8080   # behind nginx"` is exactly an inline comment |
| Exits with `unexpected character "\ufeff" in variable name` | `.env` saved with a UTF-8 BOM (PowerShell 5.1 / old Notepad on Windows) | re-save as UTF-8 without BOM, or create it on the server |
| `/healthz` shows `storage:"memory"` | MySQL down, DSN wrong, or schema apply failed | fix MySQL; restart; data written meanwhile is gone |
| `/healthz` shows `cache:"memory"` | Redis unreachable | check `REDIS_ADDR` / `REDIS_PASSWORD`; searches may re-bill |
| UI shows cards only at the very end | nginx buffering the SSE stream | `proxy_buffering off` + `X-Accel-Buffering no` on the search location |
| Stream dies around 60–120s | nginx default `proxy_read_timeout` (60s) **or the backend's own 120s `WriteTimeout`** | raise `proxy_read_timeout` to 300s; the app's 120s write deadline is compiled in, so a run longer than that is cut regardless of nginx |
| SSE responses have two `Cache-Control` headers | someone re-added `add_header Cache-Control` next to the backend's own | let the backend set it; the shipped file has no such duplicate |
| Login redirects back with `oauth_state_invalid` | state cookie dropped | `COOKIE_SECURE` must match the public scheme; check the redirect URI matches the console byte for byte |
| `mode:"demo"` answers with canned data | no DeepSeek key, or `ALLOW_DEMO_FALLBACK` swallowed a provider error | set `DEEPSEEK_API_KEY`, check `/healthz` `.engine`, inspect the log for `fallback` |
| Every decision returns `402` | free quota / daily cap | raise `FREE_DECISION_QUOTA` / `DAILY_FREE_GLOBAL_CAP`, or sign in with Zhihu |
| BYOK searches start failing after ~25 for one browser | `BYOK_DAILY_SEARCH_LIMIT` (25/identity/day) reached | raise the limit or wait for the daily reset; **BYOK is not unlimited in v0.6.1** |
| BYOK searches fail across many browsers from one network | `BYOK_DAILY_IP_LIMIT` (50/IP/day) reached | raise it, or put the NAT/proxy users behind separate egress |
| `clarify` returns `429` early | `CLARIFY_DAILY_IP_LIMIT` (50/IP/day) reached | raise it, or cache/CDN the clarify entry point |
| Zhihu calls stop at 4000 / hot-list at 80 | running a **0.6.0** binary (older maxima) | deploy the 0.6.1 build; the new caps are 5000 / 5000 / 100 / 100 / 10000 |
| `healthz` says Zhihu not configured | empty `ZHIHU_ACCESS_SECRET` | fill it; without it retrieval cannot run |
| Pages 404 but API works | `web/index.html` missing at `WEB_DIR` | copy `web/` into `/opt/fanzhesou` |
| `nginx -t` fails on `http2` | old standalone `http2 on;` directive | use `listen 443 ssl http2;` as shipped |

---

## 12. Known gaps (read before a public launch)

- **Provider credentials are the old, un-rotated set.** The DeepSeek key and the Zhihu
  access secret used during v0.6.0 development were not rotated. Treat this as
  **ACCEPTED RISK / NOT ROTATED** in the release notes: it is not a security PASS, and a
  production host must be provisioned with freshly issued credentials, not the development
  ones.
- **Zhihu OAuth `AppID` / `AppKey` are not acquired yet.** Until they exist, the login
  button stays disabled and only the anonymous free tier works. The switch is
  configuration-only (§4), but it has not been exercised end to end against the real Zhihu
  console in this release.
- **No server has been provisioned, no DNS record created, no certificate issued.** §0 lists
  exactly what is missing; the runbook is ready but unexecuted against a real host.
- **Binaries are built per release, not committed.** The signed v0.6.0 artifact was built
  from commit `e3d03c1` with `vcs.modified=false`; the v0.6.1 artifact must be rebuilt the
  same way from its own frozen commit and its `sha256sum` re-recorded before publishing.
  Never ship a `vcs.modified=true` build, and never reuse a previous version's hash.
- **The 120s write deadline is compiled in.** A decision run that streams for more than two
  minutes will be cut by the backend itself. `proxy_read_timeout 300s` only removes the
  *proxy* ceiling.

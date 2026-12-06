# FanZheSou v0.6 — Linux deployment guide

This document covers a single-host deployment: one Go binary behind nginx, with MySQL 8
and Redis 7 either on the same host or reachable over the local network.

For local Windows development see `README.md` and `scripts/start.ps1`; this guide is the
production path.

---

## 1. What you deploy

| Piece | Where it comes from | Notes |
| --- | --- | --- |
| `fanzhesou-linux` | built from `./cmd/server` | single static binary, no runtime deps (CGO disabled) |
| `web/` | repository | static frontend, served by the binary itself |
| `migrations/schema.sql` | repository | applied by the binary at startup, idempotent |
| `.env` | you create it | secrets live only here; never committed |
| MySQL 8.0 | your host or docker-compose | session/decision/feedback storage |
| Redis 7 | your host or docker-compose | cache, quota counters, SSE fan-out |

The binary serves both the API (`/api/v1/...`) and the frontend (`/`), so nginx only has to
proxy — no separate static-file root is required.

---

## 2. Build the Linux binary

On a machine with Go 1.23+ (WSL is fine):

```bash
cd /path/to/fanzhesou
mkdir -p bin
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/fanzhesou-linux ./cmd/server
sha256sum bin/fanzhesou-linux
```

Or from Windows PowerShell (wraps the same command and prints the hash):

```powershell
powershell -ExecutionPolicy Bypass -File scripts\build.ps1 -Target linux -Vet
# -> bin\fanzhesou-linux
```

Copy the binary, `web/` and `migrations/` to the host. Example layout:

```
/opt/fanzhesou/
├── fanzhesou-linux        # the binary (chmod 0755, owned by fanzhesou)
├── .env                   # chmod 0600, owned by fanzhesou
├── web/                   # static frontend
├── migrations/schema.sql
└── logs/                  # created at runtime (runtime log + traces/)
```

> `bin/` and `.env` are gitignored. The binary is deliberately not committed — build it
> per release or attach it to the release notes.

---

## 3. Configure `.env`

Start from `.env.example` and change at least these values:

```ini
APP_ADDR=127.0.0.1:8080          # bind loopback; nginx is the only public entry
DEEPSEEK_API_KEY=sk-...
ZHIHU_ACCESS_SECRET=...

MYSQL_DSN=fanzhesou:CHANGE_ME@tcp(127.0.0.1:3306)/fanzhesou?parseTime=true&charset=utf8mb4&collation=utf8mb4_unicode_ci&timeout=3s&readTimeout=5s&writeTimeout=5s
REDIS_ADDR=127.0.0.1:6379
REDIS_PASSWORD=CHANGE_ME

# REQUIRED when the site is served over HTTPS (nginx terminates TLS):
COOKIE_SECURE=true

# Set these to the public HTTPS callback URL:
ZHIHU_OAUTH_APP_ID=...
ZHIHU_OAUTH_APP_KEY=...
ZHIHU_OAUTH_REDIRECT_URI=https://fanzhesou.example.com/api/v1/auth/zhihu/callback

# Cost guards:
FREE_DECISION_QUOTA=2
DAILY_FREE_GLOBAL_CAP=200
ZHIHU_MAX_CALLS=4000
GLOBAL_MAX_CALLS=4000

# Diagnostics (optional; one JSON file per request, credentials redacted):
TRACE_LOG_ENABLED=true
TRACE_LOG_DIR=logs/traces
```

Notes:

- `COOKIE_SECURE=true` makes the UID/session/OAuth-state cookies `Secure`, so the browser
  only sends them over HTTPS. Leave it `false` only for plain-HTTP localhost. Cookies are
  always `HttpOnly` and `SameSite=Lax` (the OAuth state cookie must survive the redirect
  from Zhihu, which Lax allows).
- With an empty `ZHIHU_OAUTH_APP_ID`/`APP_KEY` the login button renders disabled and
  anonymous use remains fully functional. The guest path is the default free tier.
- Without `DEEPSEEK_API_KEY` and `ZHIHU_ACCESS_SECRET` the server starts in offline demo
  mode (`ALLOW_DEMO_FALLBACK=true`) instead of failing — useful for a smoke test, never
  for real users.
- Application logs: set `FZS_LOG_FILE=/opt/fanzhesou/logs/fanzhesou.log` if your unit
  redirects stdout elsewhere, otherwise stdout/journald is used.

---

## 4. Database and cache

The binary applies `migrations/schema.sql` at startup (idempotent), so no separate
migration step is required. The database and user must already exist:

```sql
CREATE DATABASE IF NOT EXISTS fanzhesou DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
CREATE USER IF NOT EXISTS 'fanzhesou'@'127.0.0.1' IDENTIFIED BY 'CHANGE_ME';
GRANT ALL PRIVILEGES ON fanzhesou.* TO 'fanzhesou'@'127.0.0.1';
FLUSH PRIVILEGES;
```

Redis needs no schema; if it is remote, set `REDIS_PASSWORD` and restrict the network
path. The app degrades gracefully if Redis is briefly unavailable, but a cold reply may
re-bill a search, so treat Redis as required in production.

---

## 5. systemd unit

`/etc/systemd/system/fanzhesou.service`:

```ini
[Unit]
Description=FanZheSou decision engine
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=fanzhesou
Group=fanzhesou
WorkingDirectory=/opt/fanzhesou
ExecStart=/opt/fanzhesou/fanzhesou-linux
EnvironmentFile=/opt/fanzhesou/.env
# Belt and braces: the binary also reads .env itself.
Restart=on-failure
RestartSec=3
TimeoutStopSec=20
KillSignal=SIGTERM
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=full
ProtectHome=true
ReadWritePaths=/opt/fanzhesou/logs
StandardOutput=journal
StandardError=journal

[Install]
WantedBy=multi-user.target
```

Then:

```bash
sudo useradd --system --home /opt/fanzhesou --shell /usr/sbin/nologin fanzhesou || true
sudo chown -R fanzhesou:fanzhesou /opt/fanzhesou
sudo install -m 0644 deploy/fanzhesou.service /etc/systemd/system/fanzhesou.service  # optional copy
sudo systemctl daemon-reload
sudo systemctl enable --now fanzhesou
sudo systemctl status fanzhesou --no-pager
```

---

## 6. nginx

Copy `deploy/nginx.conf.example`, replace `fanzhesou.example.com` and the certificate
paths, then enable it:

```bash
sudo cp deploy/nginx.conf.example /etc/nginx/sites-available/fanzhesou
sudo ln -sf /etc/nginx/sites-available/fanzhesou /etc/nginx/sites-enabled/fanzhesou
sudo nginx -t && sudo systemctl reload nginx
```

The only non-obvious part is the SSE location for
`POST /api/v1/decisions/{id}/search`:

```nginx
proxy_buffering off;
proxy_read_timeout 300s;
gzip off;
proxy_set_header X-Accel-Buffering no;
```

Without `proxy_buffering off` the browser receives the whole stream only after the run
finishes (the UI appears frozen and then dumps every event at once). With default 60s
read timeouts the connection is cut mid-run. Both are silent failures — keep this block.

---

## 7. Verify the deployment

```bash
# Service is up and reports the version + which providers are configured (never the values)
curl -s http://127.0.0.1:8080/api/v1/healthz | jq .

# Frontend
curl -sI https://fanzhesou.example.com/ | head -1

# End-to-end decision (clarify -> search -> simulate) — this spends provider quota
curl -s -X POST https://fanzhesou.example.com/api/v1/decisions/clarify \
  -H 'Content-Type: application/json' \
  -d '{"query":"我要不要买一个扫地机器人"}' | jq '{decision_id, mode, questions}'
```

`healthz` must show the expected `version` (v0.6.0 for this release). A `402` from a
decision endpoint means the free quota is exhausted; `DAILY_FREE_GLOBAL_CAP` protects the
global budget.

---

## 8. Logs, traces and privacy

- Runtime log: stdout/journald (or `FZS_LOG_FILE` when set). One line per request.
- Traces: `TRACE_LOG_ENABLED=true` writes one JSON file per request under
  `TRACE_LOG_DIR` (`logs/traces/`), including the search/plan/stance-gate decisions.
  Credentials, cookies, OAuth codes and Zhihu tokens are redacted recursively before
  writing; user content (quotes, article bodies) is still personal data — enable traces
  only for diagnosis, and delete old files.
- `logs/` is gitignored. Never copy traces into a public issue or commit.

---

## 9. Upgrading a release

```bash
sudo systemctl stop fanzhesou
sudo install -m 0755 fanzhesou-linux.new /opt/fanzhesou/fanzhesou-linux
# keep .env and logs; schema changes apply automatically at startup
sudo systemctl start fanzhesou
curl -s http://127.0.0.1:8080/api/v1/healthz | jq -r .version
```

Rollback is the same procedure with the previous binary; the schema is additive, so an
older binary keeps working against a newer schema.

---

## 10. Troubleshooting

| Symptom | Cause | Fix |
| --- | --- | --- |
| UI shows cards only at the very end | nginx buffering the SSE stream | `proxy_buffering off` + `X-Accel-Buffering no` on the search location |
| Search dies around 60–120s | default `proxy_read_timeout` | raise to `300s` on the SSE location |
| Login redirects back with `oauth_state_invalid` | state cookie dropped | check `COOKIE_SECURE` matches the scheme (true behind HTTPS, false on plain HTTP) and that cookies are not stripped by another proxy |
| Cookies not set at all | HTTPS in front, `COOKIE_SECURE=false` is fine, but `Secure` cookies over HTTP are ignored — the reverse | set `COOKIE_SECURE` to match the public scheme |
| `mode:"demo"` answers with canned data | no DeepSeek key, or `ALLOW_DEMO_FALLBACK` swallowed a provider error | set `DEEPSEEK_API_KEY`, inspect the runtime log for `fallback` |
| Every decision returns `402` | free quota / daily cap | raise `FREE_DECISION_QUOTA` / `DAILY_FREE_GLOBAL_CAP`, or sign in with a Zhihu account |
| `healthz` says Zhihu not configured | empty `ZHIHU_ACCESS_SECRET` | fill it; without it retrieval cannot run |
| MySQL connection errors at startup | DSN/database missing | create DB/user per §4 and verify `MYSQL_DSN` |

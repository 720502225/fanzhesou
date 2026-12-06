# 反着搜 / FanZheSou — Web UI (F3)

Vanilla HTML / CSS / JS. No build step, no bundler, no external CDN, no webfont download. The Go server is expected to embed this folder and serve `index.html` at `/`.

> **Integration status:** the static shell and the **read-only** API paths were verified against the live local backend (`127.0.0.1:8080`) during this handoff without mock mode: `/auth/me`, `/quota/me`, `/decisions?limit=20` and `/feedback?limit=30` all returned 200, and the real community/archive views rendered. The search/clarify/simulate/outcome/feedback **write/SSE** paths are wired against `docs/api_contract.md` but were **not** exercised against the real backend here, and no Zhihu/LLM quota was spent. `?mock=1` remains the local demo harness.

### Read-only live backend check (no mock, no billable calls)

- `GET /` served the embedded shell and relative `styles.css` / `app.js` correctly.
- `GET /api/v1/auth/me` → `{"logged_in":false,"oauth_enabled":false}`; `GET /api/v1/quota/me` → `mode:free, remaining:2, limit:2`.
- `GET /api/v1/feedback?limit=30` → 3 real samples, stats `total:3, regret_ratio:1, avg_exit_cost_cny:3133`; the community view rendered those values (`_evidence/15-real-backend-community-1440.png`).
- `GET /api/v1/decisions?limit=20` → `{items:[]}` for the anonymous cookie; archive view rendered its empty state (`_evidence/16-real-backend-archive-1440.png`).
- No `/hot-decisions`, clarify, search, simulate, outcome or feedback POST was sent, so no real Zhihu or paid LLM calls occurred. Full write/SSE integration remains for F4.


## Run

Once the Go server is available, it should serve this directory at `/` (assets stay relative: `styles.css`, `app.js`, `mock.js`). For local UI review without the backend:

```powershell
cd D:\projects\fanzhesou\web
python -m http.server 8080
# open http://127.0.0.1:8080/?mock=1
```

Any static server works. Hash routes need no server rewrites. The mock is loaded only when the URL query is exactly `?mock=1` (`app.js` imports `mock.js` conditionally).

## File map

| File | Purpose |
|---|---|
| `index.html` | App shell, header, dialogs, split workbench + reader, toast/live regions. |
| `styles.css` | Claude-like warm token system, all views, 1440/400 responsive, split/sheet, reduced motion. |
| `app.js` | Router, API/SSE client, all flows, reader/sidecar, keyboard/focus handling, safe DOM rendering. |
| `mock.js` | Local-only demo backend (`?mock=1`): realistic Yola/robot-vacuum data, SSE, quota 402 and BYOK. |
| `tests/check_static.mjs` | Dependency-free static contract checks. |
| `tests/smoke.mjs` | Playwright smoke against mock, 1440×900 + 400×844 + 402/BYOK; writes screenshots. |
| `_evidence/` | Generated screenshots from the smoke run. |

## Routes and state mapping

All routes are hash routes so a static/embedded server needs no fallback rewrites.

| Route | State | Data / API |
|---|---|---|
| `#/home` | idle composer; `state.draft`; hot cache | `GET /api/v1/hot-decisions` |
| `#/clarify/new` | `state.pendingClarify` (`loading`/`error`) | `POST /api/v1/decisions/clarify` |
| `#/clarify/:decisionId` | `decision.clarify.questions`, local answers map | no call until submit |
| `#/search/:decisionId` | `decision.search.status`: `idle → streaming → done / partial / stopped / interrupted / error / quota` | `POST /api/v1/decisions/:id/search` (SSE) |
| `#/future/:decisionId` | `decision.chat.round` (1–3), `messages[]`, `busy`, `complete` | `POST /api/v1/decisions/:id/simulate` (SSE) |
| `#/archive` | archive list, loading/error/empty states | `GET /api/v1/decisions?limit=20` |
| `#/archive/:decisionId` | archive snapshot, outcome, feedback form | `GET /api/v1/decisions/:id`, `POST …/outcome`, `POST …/feedback` |
| `#/community?q=&verdict=` | filters reflected in the hash via `history.replaceState` | `GET /api/v1/feedback?q=&verdict=&limit=30`, `POST /api/v1/feedback` |

Search SSE event handling (`app.js` → `handleSearchEvent`):

| Event | UI |
|---|---|
| `meta` | status, mode, quota chip |
| `stage` | five-step progress rail (`dataset, zhihu, global, compose, verify`) |
| `dataset` | honest local-feedback stats strip (empty/zero states, no invented numbers) |
| `evidence` | 6–10 evidence cards; card data kept for the reader |
| `regret` | regret points with clickable `[n]` citation chips |
| `exit_cost` | three columns: money / time / effort + caveat note |
| `done` | completion meta, future-self CTA, quota update |
| `error` | inline error / quota modal when `free_quota_exceeded` |

Chat SSE: `meta`, `token` (streamed into the assistant bubble), `done` (`round`, `reply`, `citations_done`, `quota_remaining`). Round 3 exposes the outcome CTA.

## DeepSeek key / quota

- Key is stored only in `localStorage['fzs.deepseekKey']`.
- Key is sent **only** as the `X-DeepSeek-Key` request header. It is never put in a URL, POST body, cookie or log.
- The dialog uses a password input, masks saved key, and can clear it.
- Header quota chip shows `免费 n/2` or `自带 Key · 不占免费次数` from `/api/v1/quota/me`.
- A 402 before SSE opens the quota dialog using the server message; after saving a key the user can retry the same decision. DeepSeek cost is billed to the user's own account; Zhihu retrieval keeps using the site quota for both anonymous and logged-in users (BYOK only replaces the DeepSeek key).
- First name/avatar from `/auth/me`; if OAuth is disabled the chip degrades to `免登录畅玩`. Logged-in chip opens an account dialog with logout.

## Split reader and sidecar window

- Clicking an evidence card, the reader "原文" button, or any citation chip `[n]` opens the right reader.
- Desktop (≥900px): center column becomes left ≈44%, reader right ≈56% with a 250ms transition. The divider is draggable and keyboard adjustable (`←`/`→`, `Shift` for larger steps, `Home` resets); ratio is stored in `localStorage['fzs.split.ratio']`.
- The right reader renders `summary`, `content_text`, author, year, votes, comments and a copy action **from the card payload** — no third-party page embedding; it is our own DOM.
- Under 900px the reader is a full overlay sheet with focus trap, backdrop and Esc/close; at 400px it covers the viewport.
- Sidecar: validated `https` URL (Zhihu allowlist for the Zhihu window), tracking params/hash stripped, then:
  `window.open(cleanUrl, 'fanzhesou_zhihu_sidecar', features)`.
  Position/size come from `screen.avail*` and the main window; the same named window is reused and focused. `window.opener` is intentionally preserved so the named sidecar stays linked; do not add opener-cutting window features.
- The toggle `点原帖直接联动右侧真窗口` is persisted in `localStorage['fzs.sidecar.direct']`. Off: the original-post button opens the reader only. On: it also opens/focuses the real sidecar window.

## Mock mode

Use only for UI review and automated smoke:

- `?mock=1` — shows a fixed, non-disguised demo banner; all `/api/v1` calls are intercepted locally; no external requests.
- `?mock=1&quota=0` — starts with exhausted free quota; first search returns 402, saving a key switches to 自带 Key and lets the same decision retry.
- `?mock=1&hotfail=1` — hot list degrades to evergreen cards.
- `?mock=1&oauth=1&logged=1` — shows the logged-in chip (demo account).
- Mock decisions/feedback/quota live in `sessionStorage['fzs.mock.server.v1']`; clear the tab to reset.
- Mock request log at `window.__FZS_MOCK__.requestLog` records only booleans (`hasKeyHeader`, `keyInBody`, `keyInUrl`) for the smoke test — never the key itself.

The mock content is about Yola/由利 robot vacuums and is demo data, not production evidence. The banner remains visible.

## Accessibility / motion / safety

- Skip link; semantic header/nav/main/footer; one `h1` per route; route changes move focus to the heading.
- All dynamic backend/user text is inserted with `textContent`/text nodes; no `innerHTML`.
- Chips use `aria-pressed`; citations are real buttons with accessible labels; stage/status regions use `role="status"`/`aria-live`.
- Dialogs use native `<dialog>`; the mobile sheet gets `role="dialog"`, `aria-modal`, focus trap, inert background and Esc.
- Visible terracotta focus rings; `prefers-reduced-motion` disables transitions/animations.
- Empty / loading / error / interrupted / quota states exist for all network views.
- AbortControllers cancel search/chat/view requests on route change; partial evidence is retained and retry is offered.
- No secrets are persisted in `sessionStorage`; no API key is written to the DOM after save (only a mask).

## Responsive targets

- 1440×900: centered 760px reading column; header one row; split reader at ≈44/56.
- 1024/900: tagline hides, split still available above 899px.
- ≤899px: no split; reader is a full overlay sheet.
- 760/560/400: header wraps nav to a second row, content stacks, exit-cost columns become single column, community filter stacks. Smoke asserts no horizontal overflow at 1440 and 400.

## Tests

```powershell
cd D:\projects\fanzhesou
node web\tests\check_static.mjs
node web\tests\smoke.mjs
```

`smoke.mjs` starts a local static server, launches Playwright Chromium (local browser only), blocks/asserts no external page requests, exercises the mock flow, and writes to `web/_evidence/`. Overrides for unusual machines:

```powershell
$env:PLAYWRIGHT_MODULE = "D:\projects\zhiparry\tools\browser\node_modules\playwright-core"
$env:CHROME_PATH = "C:\Program Files\Google\Chrome\Application\chrome.exe"
node web\tests\smoke.mjs
```

The smoke stubs `window.open` so sidecar behavior can be checked without navigating to zhihu.com and without network access. Latest run artifacts: `_evidence/check_static.log` (226 checks) and `_evidence/smoke.log` (77 checks); screenshots 01–14 are mock-flow, 15–16 are read-only live backend.

## Integration assumptions (not yet verified)

1. Go embeds `web/**` and serves `index.html` at `/`; asset URLs remain relative. Hash routing requires no server rewrites.
2. API base is same-origin `/api/v1`; cookies (`fzs_uid`, `fzs_session`) flow automatically (`credentials: 'same-origin'`).
3. Search/simulate are POST SSE via `fetch` + `ReadableStream`. The server must flush events and preserve the real HTTP status for pre-stream errors (especially 402 JSON), not wrap errors in a 200 stream. `X-Accel-Buffering: no` is expected on SSE responses.
4. SSE event names/shapes follow `docs/api_contract.md`. Evidence cards include `content_text` (reader uses it and shows an honest fallback when absent).
5. `/api/v1/decisions/:id` archive shape is not fully specified by the contract. The frontend defensively accepts `{decision_text|text, evidence|cards|search.cards, regret_points|regret, exit_cost, messages|chat.messages, outcome, feedback_submitted, created_at}`. Backend should align on one shape.
6. `/hot-decisions`, `/quota/me`, `/auth/me`, `/feedback` shapes follow the contract; the UI degrades to honest empty/error states when fields are absent.
7. Sending `X-DeepSeek-Key` on all `/api/v1` requests (including GETs where irrelevant) must be accepted/ignored by the backend and must never be logged.
8. No backend-generated text is trusted as HTML; the anti-slop verifier remains backend-owned and its output is rendered as plain text.
9. Fonts are local fallbacks only (`Source Serif 4` → Noto Serif SC/Songti/SimSun); no network font request is made. Install Source Serif 4 locally for the intended Latin serif look.
10. Real **write/SSE** backend integration, OAuth round-trip, quota enforcement for search, and real Zhihu evidence acceptance remain pending for F1/F4. Screenshots 01–14 come from the mock harness; screenshots 15–16 are read-only live-backend renders.

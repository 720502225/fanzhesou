# FanZheSou API Contract（v0.1 基座 + v0.3/v0.4 历史 + v0.5 当前）

Cumulative contract: the v0.1 base endpoints remain valid; v0.3 added the evidence funnel, grounded clarify and human future-self; v0.4 added the LLM QueryPlanner, atomic sentence pool, evidence IDs, two-level verifier, one incremental gap round, 反悔代价 links and the 10-round free-form Agent; v0.5 removes cost from the result chain, removes result feedback stats, adds branch-isolated chat and the batch stance gate. Later addenda supersede earlier wording where they overlap.

> **v0.5 addendum（2026-12-06，QA PASS）**：文末 §v0.5 是**已实现并通过验收**的契约（simulate 分支、移出 `exit_cost` / 反悔代价、移出结果反馈统计、切分与批量 stance gate、移除 `fillMissingPoints`）。与 v0.4 及更早章节冲突时以 §v0.5 为准；v0.5 真实两用例 **341/341、7/12**，`v0.5.0` tag 由 parent 在本 docs commit 后创建。上方 v0.4 契约与其 QA PASS 结论保持原样。

Canonical project root: `D:\projects\fanzhesou` (WSL `/mnt/d/projects/fanzhesou`).
Backend: Go 1.23 + Gin; MySQL 8.0 (port 13306) + Redis 7 (16379); Windows exe for local browser QA.
All endpoints JSON unless SSE. Secrets only from project `.env`; `X-DeepSeek-Key` never logged/persisted. The request middleware consumes and removes the raw `X-DeepSeek-Key` header on every endpoint; only the validated value lives in that request's memory, so clarify/archive/feedback/hot/auth never forward it.

## Product loop
`hot decision/input → clarify (2-3 chip questions; planner decides buy_or_not|compare) → dual-track reverse search (SSE) → atomic sentence cards + regret points → free-form future-self Agent per branch (≤10 rounds, SSE) → outcome/archive → feedback dataset (archive only)`.（v0.5：反悔代价与结果反馈统计已移出结果链路，见 §v0.5。）

## Auth / identity
- Anonymous: backend sets `fzs_uid` HttpOnly cookie (random UUID) on first API contact; `user_key = "anon:<uuid>"`. Identity is resolved once per request, so at most one `fzs_uid` Set-Cookie is emitted and ownership/quota cannot split between two anonymous ids.
- Zhihu OAuth logged-in: `user_key = "zhihu:<uid>"`; session cookie `fzs_session` HttpOnly.
- Optional OAuth: when unset return `oauth_enabled:false`; all core features work anonymously.
- `GET /api/v1/auth/zhihu/login` → 302 to official authorize URL; set short-lived HttpOnly `fzs_oauth_state`.
- `GET /api/v1/auth/zhihu/callback` accepts `authorization_code` preferred, then `code`; validates state cookie; exchanges token server-side, stores only in Redis with TTL; sets `fzs_session`; never uses Access Secret account data.
- `GET /api/v1/auth/me` → `{logged_in, oauth_enabled, uid?, name?, avatar_url?}`; uid string.
- `POST /api/v1/auth/logout` clears session/cookie/Redis token.

## Endpoints

### GET /api/v1/hot-decisions
Returns **5–8** scannable decision cards: up to 3 pinned real-feedback topics + one card per personal category (消费大件 / 职业升学 / 技术选型 / 生活大事) + up to 3 evergreen quick starts + up to 3 strictly filtered live hot items, capped at 8:
```json
{"items":[{"id":"hot:...","title":"...","url":"https://www.zhihu.com/...","summary":"...","kind":"hot|evergreen","category":"purchase|career|tech|life|feedback","decision_hint":"..."}],"cached":true,"oauth_enabled":false}
```
Hot list Redis cache 30m (v4 namespace). On upstream failure return curated/evergreen cards only + `degraded:true`, never 500. Live hot items must pass the strict personal-executable filter; macro news is omitted rather than fabricated.

### POST /api/v1/decisions/clarify
`{"decision_text":"...","source":"manual|zhihu|hot"}` (1..1000 runes; Zhihu URL accepted). Creates a decision (status `clarifying`) and returns:
```json
{"decision_id":"uuid","questions":[{"id":"q1","text":"...","chips":["...","...","..."],"allow_extra":true}],"matched_collections":[],"oauth_enabled":false,"quota":{"mode":"free|byok","remaining":2,"limit":2}}
```
2–3 questions, 3–4 chips each. If decision_text is a Zhihu question URL, fetch official `question_answers` (summary only) to enrich background. Collections only returned when OAuth logged in AND relevant keyword match; never identity inference.
v0.4: the QueryPlanner runs before question generation; for `compare` the questions must ask the “选 A 还是选 B 的分水岭”, not “买不买”. The clarify response shape is unchanged (`questions`, `decision_id`, `quota`); the plan itself is exposed later by the search `plan` SSE event.

### POST /api/v1/decisions/:id/search (SSE)
Request: `{"answers":[{"question_id":"q1","chip":"...","extra":""}],"include_collections":false,"regenerate":false}` (`question_id` is capped at 128 runes, UTF-8-safe truncation)
SSE headers delayed; `X-Accel-Buffering:no`; `X-Decision-ID`; heartbeat `: ping` 10s.
Events (v0.4 contract set; `plan` arrives after the `dataset` event and before retrieval stages):
```
meta {decision_id, mode:"free|byok", quota_remaining, cache_hit}
stage {stage:"dataset|zhihu|global|compose|verify",status:"running|done|skipped",label,detail}
dataset {total,regret_ratio,avg_exit_cost_cny,quotes:[...]}  // real DB only; empty honest
plan {decision_mode:"buy_or_not|compare", core_entity, options?:[{label,expanded}], queries?:[...], exclude_noise?:[...]}
evidence {cards:[...]}          // first pass; 0..max
regret {points:[...]}           // first pass
exit_cost {money,time,effort,notes,money_evidence?,time_evidence?,effort_evidence?}
summary {summary, decision_mode}
evidence_append {cards:[...],replace?:true}   // gap round; replace:true = full final list
regret_append {points:[...],replace?:true}    // gap round; replace:true = full final list
exit_cost {…} / summary {…}     // final merged values when a gap round ran
done {decision_id,evidence_count,cache_hit,elapsed_ms,llm_calls,zhihu_calls,quota_remaining,
      decision_mode,options?,option_regrets?,summary?,verification}
error {code,message,retryable,quota_remaining?}
```
`exit_cost` is the backward-compatible event name; the product wording is `反悔代价`. `evidence_append` / `regret_append` may either append increments or, when the gap round re-runs the minimum-cover build, carry the **full final card/point list with `replace:true`** (refresh semantics). Clients must rebuild by `evidence_id` / `id`, never by array index; card numbers may be renumbered after a refresh.

Evidence card (v0.4):
```json
{"n":1,"evidence_id":"P1_S2","source_id":"P1","option":"A卡","content_id":"...",
 "title":"...","url":"https://...","source_type":"zhihu|global|github|official",
 "source_kind":"zhihu_argument|zhihu_comment|global","summary":"...","quote":"one exact original sentence",
 "content_text":"ContentText window (cap 1600; always contains quote)","author":"...","votes":123,
 "year":2024,"created_at":"...","old_warning":false,"comments":["max 3; optional"]}
```
- `evidence_id` is the atomic sentence ID `P<source>_S<n>` / `P<source>_C<n>` (comment), unique within a search; an incremental-gap sentence is prefixed `G1_`.
- `source_id` is the shared article/answer key `P1`; `option` is a compare label and is empty for `buy_or_not`.
- Target **3–8 minimum-cover cards** (buy_or_not ≤6, compare ≤8). Fewer is allowed only when the filtered pool truly lacks real regret sentences; never fabricate or pad.
- Cards are generated only from cited evidence IDs; cards are never fabricated to fill a quota. The QA gate checks that no citation points outside the final card set.
- Every card should support at least one regret point or cost column. `quote` is the exact selected sentence and is never rewritten. `content_text` is a bounded window around the quote, not a blind prefix.
- Raw review/ad bodies are excluded; a high-vote comment can be rescued as `source_kind:"zhihu_comment"`. Global cards keep the cleaned real article title (no AI-generated title).
- Dedup by ContentID/URL. Redis search cache 6h; warm re-search makes 0 upstream calls.

Regret point (v0.4):
```json
{"id":"p1","option":"A卡","title":"...","detail":"...[1][4]","citations":[1,4],
 "evidence_ids":["P1_S2","P3_S1"],"support_reason":"...",
 "user_match":"hit|avoided|uncertain","match_reason":"..."}
```
- buy_or_not: 3–4 points; compare: 2–3 per option, at most 6 total.
- `citations` are 1-based card numbers derived from `evidence_ids`; `detail` may include `[n]`, but the authoritative link is `evidence_ids`. No citation may point outside the final cards.
- `user_match`: `hit` = the user's answer exposes this risk; `avoided` = the answer already rules it out; `uncertain` = not confirmed by the user. `match_reason` says which answer/condition it maps to.
- A semantic `PARTIAL` verdict narrows `detail`; an `UNSUPPORTED` claim is dropped. Dropped counts are reported in `verification`.

反悔代价 (cost evidence):
```json
{"money":"...","time":"...","effort":"...","notes":"...",
 "money_evidence":{"evidence_ids":["P2_S3"],"support_reason":"...","user_match":"hit","match_reason":"..."},
 "time_evidence":null,"effort_evidence":null}
```
- Three concrete columns. A column with public support carries an evidence link; without support the value is `暂未查到公开实例，需自行核实` and the link is `null`.
- compare mode also returns `done.option_regrets`:
```json
{"option":{"label":"A卡","expanded":"AMD Radeon 显卡"},
 "regret_points":[...],"regret_cost":{...},"card_ns":[1,2]}
```
- Verification stats in `done`:
```json
{"level1_rejected":0,"supported":4,"partial":1,"unsupported":2,"gap_search_used":true,
 "gap_queries":["..."],"gap_calls":2,"dropped_points":0,"dropped_costs":0}
```
- Gap search is capped at **one incremental round** and at most **2 queries**; `verification.gap_search_used` / `gap_calls` make it auditable. There is no retry loop.
- 402 before SSE if free quota exhausted and no `X-DeepSeek-Key`; same decision retry must not double-charge; BYOK bypasses quota.

### POST /api/v1/decisions/:id/simulate (SSE)
`{"message":"...","round":1,"history":[...]}` — round 1..10; the server stores history and is authoritative.
Events `meta {decision_id,round,mode}`, `token {text}`, `done {round,reply,citations,suggestions,citations_done,quota_remaining}`.
- Max 10 rounds per decision; the 11th returns 409 `round_limit`. A non-contiguous round returns 400 `bad_round`; simulating before a search returns 409 `no_search`. No extra quota is charged.
- Server-side reply is 25–260 Chinese characters, natural free-form, with `[n]` citations that must stay inside the real card range (usually 0–2), and 2–3 contextual suggestion chips. v0.4 does **not** require rounds 1/2 to end with a question mark and does not force a round-3 CTA.
- All generated text passes the Prompt + Go verifier; a blocked reply is retried once silently, then the endpoint returns an honest SSE `error`. There is no canned reply fallback.
- `suggestions` is optional in the model output; when omitted, Go derives 2–3 chips from the current evidence/message. `citations_done` reflects whether any valid citation was produced.

### POST /api/v1/decisions/:id/outcome
`{"outcome":"dissuaded|committed","saved_cost_cny":0}`; status update; returns archive.

### Decision archive
- `GET /api/v1/decisions?limit=20` my archives; anonymous cookie / OAuth uid scoped.
- `GET /api/v1/decisions/:id` full archived decision (no secrets). Its nested `result` keeps the v0.4 search fields: `decision_mode`, `options`, `option_regrets`, `summary`, `evidence[]` (with `evidence_id` / `source_id` / `option`), `regret_points[]` (with `evidence_ids` / `user_match`), `exit_cost` links and `verification`. `sim_messages` keeps up to 10 rounds.

### Feedback dataset
- `POST /api/v1/decisions/:id/feedback` and `POST /api/v1/feedback`:
```json
{"topic":"扫地机器人","decision_summary":"...","verdict":"regret_heavy|regret_mild|worth_it","usage_duration":"3个月","actual_exit_cost_cny":1200,"exit_cost_detail":"...","hit_regret_points":["..."],"complaint_text":"给后来人的大实话"}
```
- Writes MySQL immediately; `GET /api/v1/feedback?q=&verdict=&limit=` public archive with `stats {total, regret_ratio, avg_exit_cost_cny}`.
- Search Step 1 queries ngram FULLTEXT by topic/decision keywords; same-topic feedback reflected immediately.

### Quota
- `GET /api/v1/quota/me` → `{"mode":"free|byok","remaining":2,"limit":2,"daily_global_remaining":200}`
- Free 2 charged once per new decision at successful search start. BYOK header skips the free-decision counter (0 free decrement) but is **not unlimited from v0.6.1**: `BYOK_DAILY_SEARCH_LIMIT=25` per identity per **UTC day**, `BYOK_DAILY_IP_LIMIT=50` per IP per UTC day, and `CLARIFY_DAILY_IP_LIMIT=50` clarify calls per IP per UTC day; all three clamp to a hard maximum of 1000. Retrieval always uses the site-owned Zhihu credential (site budget 5000/5000/100/100/10000) whether the user is anonymous or logged in; a logged-in user's OAuth token is only used for personal data such as favourites (`matchCollections`), never for search. Global free daily cap 200.
- **Free-tier exhaustion → HTTP 402** `{"code":"free_quota_exceeded","remaining":0,"message":"<copy>"}`. v0.6.1 copy: `免费体验已用完，填入你的 DeepSeek Key 可继续；不占免费次数，DeepSeek 费用由你的账户承担，知乎检索仍使用站方额度` (no unlimited promise, and no 25/50 numbers). v0.6.0's literal, reference only: `2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用`.
- **BYOK / clarify exhaustion → HTTP 429** (not 402): `byok_daily_limit` = 25 per identity per UTC day, `byok_ip_limit` = 50 per IP per UTC day, `clarify_daily_limit` = 50 per IP per UTC day; messages read `今日 … 次数已达上限（<n> 次/<subject>，UTC 日），请明日 00:00 UTC 后再试`.
- Viewing archives / posting feedback never costs quota.

## Anti-AI-slop (hard)
`internal/verify/slop.go` must export `ContainsAISlop(string) bool` and `SanitizeText`/fallback helpers. Block exact Type A/B lists and regex variants given by product owner, including "很稳/这话稳/比刚才重/行，Xxx/我记下了/收下了/不催/掂量/睡吧/声音没抖". Normal strings like “线上系统稳定性不能全靠 AI 保证” must pass. Apply to clarify questions, regret points, exit_cost text, future-self replies, feedback summaries? At minimum all generated UI copy.
Prompt layer must include the blacklist and few-shot examples; Go verifier is authoritative.

## OAuth client details
Official:
- authorize `https://openapi.zhihu.com/authorize?redirect_uri=...&app_id=...&response_type=code`
- token POST `https://openapi.zhihu.com/access_token` form app_id/app_key/grant_type/redirect_uri/code (authorization_code)
- user GET `https://openapi.zhihu.com/user` Bearer access_token; parse uid with json.Number/int64, return string.
- favlists `GET /api/v1/user/favlists`, collections `GET /api/v1/user/collections` with Bearer Access Secret + X-OAuth-Token; only on logged-in request; relevance filter; never fall back to Access Secret owner.
- Tests with httptest mock: authorization_code/code, big integer uid, HTTP 200 business error, logout, token expiry.

## Limits / safety
- All outbound clients explicit `Proxy:nil`; 5s Zhihu timeout, 90s LLM; local request bodies 1MB; IP rate limits.
- v0.3 historical acceptance budget was ≤40 real Zhihu/global calls. The v0.4 harness `qa/v04/tests/final-real-v04.mjs` defaults to `QA_MAX_NEW=16` (overridable); the final v0.4 two-case ledger is **11/16** (`zhihu_search +9`, `global_search +2`; quota date `2026-12-06`). Daily caps remain configurable 4000/4000/80/80/5000.
- MySQL schema exactly product tables: `decisions`, `decision_feedback`, `decision_messages` (+ optional `decision_events`), FULLTEXT ngram on feedback topic/summary/complaint. No fake stats.
- Frontend Claude-style tokens from user spec; no iframe zhihu; `window.open(cleanUrl,'fanzhesou_zhihu_sidecar',features)` and reuse; validated https.

---

# v0.3 Addendum（历史，部分语义已被 v0.4 取代）

> v0.3 的“严格 3 张卡 / 3 轮未来自我 / 轮 1/2 必须问号”等语义已被 v0.4 取代；本节保留用于理解 v0.3 证据与验收，当前实现以文末 v0.4 Addendum 为准。

## EvidenceFunnel
- New `internal/search/filter.go`: review/ad classifier, sentence splitter [S1..Sn]/[C1..Ck], exact quote-by-id, comment rescue, top-3 selection.
- Queries are first-person regret language; banned words: 测评/评测/推荐/排行榜/选购指南/对比/横评/实测/闭眼入/保姆级.
- For every zhihu item: if title/body review/ad => exclude answer body, BUT extract up to 3 CommentInfoList samples as `source_kind="zhihu_comment"` candidates, retaining Url/Title/VoteUpCount/date.
- AI selection input includes numbered sentences and comments per candidate. It must return per candidate: `is_real_regret` bool, `regret_sentence_id` "S7"/"C2". Go extracts that exact ID verbatim; out-of-range falls back to highest pain/detail score.
- Drop <12-rune pure slogans/greetings/parameter-only lines. Long paragraphs split into 20–68-rune natural windows.
- **v0.3:** exactly 3 cards when possible: real regret Zhihu answers+comments sorted by VoteUpCount top3; if fewer, fill from global_search user-complaint candidates (same review filter + sentence selection), quality order. Never fabricate; fewer is allowed only if sources truly insufficient. (Superseded by v0.4 minimum-cover 3–8.)
- Card additions: `quote` (one sentence), `source_kind` (`zhihu_argument|zhihu_comment|global`), `highlight_quote` same as quote; content_text kept for reader. Existing summary may carry context but UI must render quote only.
- AI does not rewrite the quote; it only selects the sentence ID. Cards display quote, max 2 lines (`-webkit-line-clamp:2`), source label/year/votes/title/link.

## Clarify pre-probe
- Before generating questions, Clarify concurrently (≤1.8s):
  (a) `Store.FeedbackForTopic(topic)` real feedback complaints;
  (b) one `zhihu_search` `f"{core} 后悔 劝退 踩坑"` Count=8.
- Cache raw zhihu response in Redis at `engine:preprobe:v1:<sha256(decision_text)>` TT6h and return it to Search, which MUST reuse it as one of its 3 zhihu queries (no extra quota).
- Extract `<regret_signals>` (real titles/body snippets/comments + feedback complaints) into Clarify Prompt. Questions must be domain-specific, no generic cash-percentage/resale-loss template. Validation accepts any concrete, non-identity, non-slop 2–3 questions with 3–4 specific mutually exclusive chips.
- If pre-probe fails/times out, generate domain-specific questions from decision text + deterministic scenario bank; degraded=true.

## Future-self
- buildSimulateUserPrompt MUST include decision.Clarify answers, result.RegretPoints, result.ExitCost, evidence cards, history, current message.
- Role: the user six months ago made same decision and now pays the price; first-person "我半年前也..." grounded in the exact user situation and 1–2 specific regret/exit costs, cite [n].
- **v0.3:** round 1/2 must end with a question mark (？/?); round 3 natural cost-based close, no consultant template. (v0.4 removes the forced question mark and fixed CTA.)
- Go `validSimReply` enforces question mark rounds 1/2; fallback rewrites.
- Add AI-therapist slop: 你真正在意的是/先别纠结/把预算上限/写下来/我不替你做决定/我不替你下结论/不妨先/理性权衡/给自己留出/止损时间写下来.

## Web
- **v0.3:** exactly 3 compact evidence cards, only one quote in serif 2-line clamp with 2px terracotta rule, metadata label 知乎真实吐槽/知乎高赞评论/外站反馈·host + year + votes. (v0.4 allows 3–8 minimum-cover cards.)
- Click card/link/[n]: left panel narrows to 44%; right reader highlights quote with `<mark class="fzs-quote-flash">`, `scrollIntoView({block:'center',behavior:'smooth'})`, 2 soft terracotta flashes `@keyframes fzsFlash`. Sidecar `window.open(cleanUrl + '#:~:text=' + encodeURIComponent(cleanSnippet), 'fanzhesou_zhihu_sidecar', features)`, snippet 12–24 clean chars; named window reuse; no noopener.
- Home categories: 消费大件/职业升学/技术选型/生活大事 real personal decision pool + pinned existing feedback topics; hot_list only if strict personal-executable filter (otherwise omit, no macro news).

## Acceptance
- **v0.3 acceptance (historical):** real cases (1) N卡 vs A卡 + 想玩未发售 GTA6; (2) 租房养猫扫地机器人. Verify domain questions, exactly 3 quote cards, no review/ad, comment rescue, 3-round twin with questions rounds 1/2 and no therapist slop, text fragment URL, reader highlight, 1440/400.
- docs/METRICS_REPORT.md: cold/warm search, SingleFlight saved calls, AI-slop block rate, free-2 concurrent idempotence, BYOK zero leak, cancel latency.
- go vet/test-race, real browser E2E, tag v0.3.0; total real Zhihu calls ≤40.

---

# v0.4 Addendum — QueryPlanner, atomic pool, two-level verifier, 10-round Agent

## 1. LLM QueryPlanner (`internal/engine/planner.go`)
- Clarify and Search both call one planner. It returns:
```json
{"decision_mode":"buy_or_not|compare","core_entity":"显卡",
 "options":[{"label":"A卡","expanded":"AMD Radeon 显卡","queries":["...","..."]}],
 "queries":["..."],"global_query":"...","exclude_noise":["矿卡","二手"],
 "clarify_focus":["...","..."]}
```
- `compare` supports 2–3 options (`options[].label` short, `expanded` jargon expansion). Each option carries exactly 2 first-person regret queries; the plan orders them option by option and executes up to 6 Zhihu queries total (fewer if the Clarify pre-probe is reused). `buy_or_not` carries 3 Zhihu queries. One global query is always added; a tech decision adds one GitHub-scoped global query (not in compare mode).
- Banned query words (review/shopping language) are stripped or rejected: 测评/评测/推荐/排行榜/榜单/选购指南/选购/对比/横评/实测/闭眼入/保姆级/种草/导购/top5/top10/怎么选/如何选/值得买/优惠券/国补.
- `exclude_noise` removes off-topic results (e.g. 矿卡/二手/捡漏 for a new-GPU purchase) by title+body match. A term the user explicitly wrote in the decision is **never** excluded.
- Planner output is normalized and validated (mode, core entity ≤24 runes, option label ≤12, query ≤80, noise ≤8). On LLM failure/timeout or malformed JSON, `fallbackPlan` produces the same mode/option/noise contract deterministically; a provider outage must not collapse a compare into `buy_or_not`.
- Planner cache: Redis 6h, keyed by decision text + answers + purpose (`search|clarify`). Planning is a normal billable LLM call when configured; a cache hit reports 0 calls.

## 2. Atomic sentence pool (`internal/search/pool.go`)
- After review/ad filtering, every usable source is split into numbered sentences. The pool flattens them into `AtomicSentence{ID, SourceKey, SentenceID, Text, Source}`:
  - `ID` = `P1_S2` (article/answer sentence 2) or `P1_C1` (rescued comment 1)
  - `SourceKey` = `P1`; `SentenceID` = `S2` / `C1`
  - IDs are stable for the duration of a search; the one gap round prefixes new IDs with `G1_`.
- The generator/verifier only see the pool, never raw HTML. Every `evidence_ids` value must exist in `search.AtomicByID(pool)`; unknown IDs are rejected by level 1.
- Long content is split into natural 20–68-rune windows; sub-12-rune slogans/greetings/parameter-only lines are dropped.

## 3. Claim generator (`internal/engine/generator.go`)
- One batch JSON call produces `regret_points` and a flat `costs` array:
```json
{"regret_points":[{"id":"p1","option":"A卡","title":"...","detail":"...",
  "evidence_ids":["P1_S2"],"support_reason":"...","user_match":"hit","match_reason":"..."}],
 "costs":[{"id":"c1","option":"A卡","kind":"money","value":"...","evidence_ids":["P1_S3"],
  "support_reason":"...","user_match":"hit","match_reason":"..."}],
 "summary":"..."}
```
- Hard requirements: every point binds 1–2 known `evidence_ids`; every cost binds 1–2 known IDs **unless** it is honestly unsourced (0 IDs + literal “暂未查到公开实例，需自行核实”). `support_reason` explains how the sentence supports the claim; `user_match` is `hit|avoided|uncertain`; `match_reason` names the user answer/condition. The model must not infer a user condition that was never answered.
- compare mode: each option gets 2–3 points, and `option` must equal a plan label. buy_or_not: 3–4 points, `option` empty.
- `costs` is flat and typed `money|time|effort`. A grouped `{option,money,time,effort}` payload is tolerated and converted to unsourced flat rows, never to fabricated evidence. A cost with no public support must literally contain `暂未查到公开实例，需自行核实`.
- The generator never rewrites a quote; it only names evidence IDs. Quotes are rendered from the pool sentence verbatim.

## 4. Two-level verifier (`internal/engine/verifier.go`)
- **Level 1 (deterministic, no network, <1ms):** validates option membership, known evidence IDs, non-empty Chinese title/detail, length caps, AI-slop blacklist, duplicate titles/details/costs, and assigns stable IDs. Rejected claims are counted in `verification.level1_rejected`.
- **Level 2 (one batch semantic call):** each claim is checked against its cited sentences and returns `SUPPORTED` / `PARTIAL` / `UNSUPPORTED` + `reason` + optional `narrowed`.
  - `SUPPORTED` → keep as-is.
  - `PARTIAL` → replace `detail`/cost value with the shortened `narrowed` text (only if non-empty and slop-free), else drop.
  - `UNSUPPORTED` → drop; counts go to `verification.unsupported`.
- Missing verifier rows are `UNSUPPORTED`, except model-free `fill*` points (Go exact-sentence fillers) which remain supported by construction, and unsourced honest cost values (`需自行核实`) which stay visible as `null`-evidence links.
- If the semantic call fails, the search is marked `degraded`; level-1-only claims are kept and `verification.supported` is set to the level-1 count. The client must not present degraded output as fully verified.

## 5. Minimum-covering cards & one incremental gap round
- `finalizeBuild` walks accepted points/costs and includes only the evidence IDs they actually cite, up to `maxCards` (`buy_or_not=6`, `compare=8`). A card that no point/cost uses is never emitted; if the budget would be exceeded, the point/cost is dropped and counted (`dropped_points` / `dropped_costs`).
- The first pass keeps its card `n` stable until the gap round. If the gap round changes the minimum-cover set, the backend re-runs `finalizeBuild` and emits the complete final list via `evidence_append` / `regret_append` with `replace:true`; card numbers may be renumbered and the first-pass list is no longer authoritative. Clients rebuild by `evidence_id` / `id`.
- Gap trigger (`computeGaps`): buy_or_not with <3 accepted points, or any option with <2 accepted points, or any of money/time/effort lacking a sourced cost. Gap queries come from the missing option's planned queries plus verifier `gap_queries`, normalized to at most 2, and are executed at most once.
- Result: no unbounded “search until enough” loop. `verification.gap_search_used`, `gap_queries`, `gap_calls` record exactly what happened.

## 6. Compare-mode result shape
- `done.option_regrets` is the display unit:
```json
[{"option":{"label":"A卡","expanded":"AMD Radeon 显卡"},
  "regret_points":[...],
  "regret_cost":{"money":"...","time":"...","effort":"...","notes":"...",
                 "money_evidence":{"evidence_ids":["P1_S3"],"...":"..."}},
  "card_ns":[1,2]}]
```
- Top-level `regret_points` / `exit_cost` remain populated (flattened union) for backward compatibility; compare-aware clients should render per-option groups from `option_regrets`. Cards carry `option`, so a card can be assigned to a group even when a point is missing.
- A compare result must not be coerced into buy_or_not, and vice versa. `decision_mode` is authoritative.

## 7. SSE append semantics
- First pass emits `evidence` → `regret` → `exit_cost` → `summary`, then the verify stage closes.
- If the gap round changes anything, the stream emits `evidence_append` and/or `regret_append` (incremental, or `replace:true` with the full refreshed list), then a final `exit_cost` and `summary` reflecting the merged result.
- Clients must rebuild by `evidence_id` (cards) and `id` (points), never by array index or stale `n`. `done` repeats the final counts, `option_regrets`, `summary` and `verification`.
- **Gap refresh (v0.4):** `replace:true` exists so a refreshed card set can renumber; the final list always contains every `evidence_ids` cited by the final points/costs. Keeping stale cards keyed by an old `n` is a client bug and produces orphan citations.
- Warm cache and singleflight followers replay the same event set with `cache_hit:true` / 0 calls; the `plan` event is emitted before cache lookup.

## 8. Future-self Agent — 10 rounds, free-form
- `maxSimulationRounds = 10`; reply length 25–260 Han characters. Round 1/2 no longer need a `?`; there is no fixed “round 3 summary + CTA”.
- Suggested chips: 2–3 per round, validated ≤24 runes, slop-free, duplicate-free. If the model omits them, Go derives them from the current message/evidence (`dynamicSuggestions`), never from a canned template of the reply.
- Citations are parsed from `[n]`; out-of-range citations are stripped, and a reply that still contains invalid citations is rejected and retried once. If the retry also fails, return SSE `error` (`simulate_failed` / `simulate_blocked`), not a fake reply.
- History is loaded server-side (last 24 messages) and injected with regret points, per-option costs, cards and the current message. Client `history` is accepted but not authoritative.

## 9. Web / reader contract
- Compare mode: a mode pill `对比：A vs B`, per-option regret sections, per-option 反悔代价 groups. `user_match=hit` renders a risk badge, `avoided` renders as “已避开”, `uncertain` as “待核对” (not hidden silently).
- Every point/cost shows `support_reason` (“原句依据”) and, when present, `match_reason` (“对应你的回答”).
- Reader: 44% split pane; `mark.fzs-quote-flash` centers and flashes; sidecar uses native `#:~:text=` with a 10–24-char clean snippet for Zhihu **and** external URLs. External cards keep the cleaned real article title; review-sounding words in a global title are not rewritten.
- Cards keep `evidence_id` / `source_id` / `option` on the normalized client card object for merge/debug; the only rendered data attribute is `data-card-n`. Visible citations remain 1-based card numbers.

## 10. Compatibility / naming
- Event name `exit_cost`, feedback field `actual_exit_cost_cny` / `exit_cost_detail`, and `regret_cost` remain for API compatibility. Product/UI wording is `反悔代价`; docs may use both, but new copy should say 反悔代价.
- `evidence.quote` + `source_kind` remain; v0.4 adds `evidence_id` / `source_id` / `option`. Old archives without these fields still render (fallback to `n` / card order).
- `done.verification` is new; clients that ignore it still work, but dashboards should surface `supported/partial/unsupported/gap_search_used` instead of claiming “all verified”.

## 11. Acceptance status (v0.4)
- QA harness: `qa/v04/tests/final-real-v04.mjs`; two cases (GPU compare, vacuum buy_or_not); default `QA_MAX_NEW=16`.
- Expected assertions: 2–3 domain questions; correct `decision_mode`; buy ≤6 / compare ≤8 cards; every card has an atomic ID + quote; no review/ad; no orphan citations; every point has `evidence_ids` + `user_match`; at least one `hit`; compare has two option groups; 反悔代价 two groups; reader mark; 10–24-char text fragment; 10-round guard; 2–3 dynamic chips; warm cache 0 calls; cancel <2s; 400px no overflow; 0 console/page errors.
- **QA verdict: PASS (202/202).** Security P0 (old DeepSeek / Zhihu credentials) is **ACCEPTED RISK / NOT ROTATED**: on 2026-12-06 the owner decided to keep the existing credentials and accept the risk (QA did not independently verify the credential state). `.env` is unchanged; PID 67340 serves with the existing key. The release note must carry this accepted-risk caveat. `v0.4.0` tag **已创建**：annotated tag（对象 `020e2f5`）→ commit `4d4d9ba`. Final numbers, ledger, zero-billable results and evidence are in `docs/ACCEPTANCE_REPORT.md`, `docs/METRICS_REPORT.md` and `qa/v04/`.

---

# v0.5 Addendum — 分支对话、移出反悔代价与结果反馈统计、批量 stance gate（QA PASS）

> **状态：QA PASS（2026-12-06 冷跑）。** 真实两用例 **341/341**、合计新增 **7/12**；compare 196/196（4 新增）、buy 138/138（3 新增），两用例均真实冷跑。`v0.5.0` tag **由 parent 在本 docs commit 后创建**。P0（旧 DeepSeek / 知乎凭据）仍为 **ACCEPTED RISK / NOT ROTATED**，不是安全 PASS。与 v0.4 及更早章节冲突时以本节为准；本节不改变 v0.4 的历史结论。

## 1. simulate：分支对话（`branch`）

请求体（`POST /api/v1/decisions/:id/simulate`，SSE）：

```json
{"message":"...","branch":"default","round":1,"history":[{"role":"user","content":"..."}]}
```

- `branch` 是分支标识，长度 ≤64 runes；省略时按模式取默认（仅 buy_or_not 允许省略）。
- **buy_or_not**：唯一分支的 wire 值是 `default`（**不是** `buy`）；请求省略 `branch`（或传空）时服务端补 `default`；传非 `default` 值返回 400 `bad_branch`（不静默改写）。
- **compare**：`branch` 必须**精确等于**该决策 `plan.options[].label`（如 `A卡` / `N卡`）。省略 `branch` 返回 400 `bad_branch`（**不默认第一个选项**，避免把 A 卡的对话写进 B 卡）；未知 label 同样 400 `bad_branch`。
- **每分支独立轮次**：每 branch 分别计 1..10。该 branch 已满 10 轮时返回 409 `round_limit`；`round` 不等于“该 branch 已有 `future_self` 数 + 1”时返回 400 `bad_round`；省略 `round` 时按该 branch 已存消息推导。切换 branch 从第 1 轮开始，不消耗其它 branch 的轮次。
- **history 以服务端为准**：按 `(decision_id, branch)` 读取，并在送入 prompt 前截到“当前轮之前”；请求体的 `history` 仅为兼容接收，**服务端不使用**。客户端展示的历史不是权威。
- 无搜索结果（`result.evidence` 为空）仍返回 409 `no_search`；模拟不扣额度。

SSE 事件：

```
meta {decision_id, branch, round, mode}
token {text}
done {branch, round, reply, citations, citations_done, quota_remaining}
error {code, message, retryable, quota_remaining?}
```

- `done.suggestions` 在 v0.5 **移除**（前端无快捷回复 chip）；`SimMessage.suggestions` / `decision_messages.suggestions_json` 仅为旧归档兼容保留，新写入为空。
- 回复长度 25–260 汉字、`[n]` 必须落在**本分支**卡号范围内；Prompt + Go 反 AI 味与“拦截后静默重写一次”不变；失败仍返回 SSE `error`，无模板兜底。
- persona / tabs：compare 每个选项一个 tab（UI 标签 `选了{label}后悔的你`），buy 单 tab（`买了后悔的你`）；`meta` / `done` 回显 `branch`；后端不额外下发分支列表字段。
- compare 的 prompt 材料只保留本选项的 cards/points，卡号在分支内重排为 1..N，引用号同步重映射，禁止引用另一条路；buy 的任何旧分支名归一到 `default`。

存储与迁移：

```sql
-- migrations/schema.sql（新库直接建列 + 索引；旧库由 repo/schema.go 幂等补齐）
branch VARCHAR(64) NOT NULL DEFAULT 'default'
KEY idx_messages_decision_branch (decision_id, branch, round, created_at)
```

- 旧库由 `ensureBranchColumn` / `ensureBranchIndex` 通过 `information_schema` 幂等补列/补索引；旧行按默认值 `default` 读取，不需要额外 `UPDATE`。
- `GET /api/v1/decisions/:id` 的 `sim_messages[]` 每个元素带 `branch`；旧归档空值按 `default` 返回。
- 这是**有意的破坏性变更**：compare 下省略 `branch` 直接 400，不静默落到某个选项；旧前端必须与后端同版本升级。

## 2. 反悔代价 / 退出成本移出结果链路

v0.5 不再产出、核验或渲染反悔代价，但保留旧归档解码字段：

- SSE 事件集合不再有 `exit_cost`；客户端对旧事件可忽略，不渲染。
- wire JSON：`SearchResult` 不再序列化 `exit_cost`，`OptionRegret` 不再序列化 `regret_cost`；`SearchResult.ExitCost` / `.Dataset`、`OptionRegret.RegretCost` 仅在 Go 结构体中作为 legacy decode 字段保留，均 `json:"-"`。
- `model.ExitCost` / `CostEvidence` 与 `buildExitCost` / `composeExitCost` / `fallbackExitCost` 等旧构造仍编译但属于未调用的 legacy 死代码；不要据此宣称“源码零残留”。
- Generator prompt 不再要求 money/time/effort；generator 忽略模型仍可能返回的 `costs` 行（`payload.Costs=nil`）。`summary` 保留。
- 旧 verifier 的成本过滤/构造仍在代码中，但输入 cost 为空，实际不会进入结果；`done.verification` 不再有成本计数（`dropped_costs` 为 `json:"-"`）。
- Gap 触发条件不再包含“money/time/effort 缺少有来源成本”，只保留点覆盖不足与 verifier 的 `gap_queries`。
- 结果页/结果 payload 删除反悔代价面板、cost grid 与 cost 文案；**反馈页/社区页**仍显示 `actual_exit_cost_cny` / `exit_cost_detail` / `平均反悔代价`，这是保留的 feedback 功能。
- 旧归档 JSON 中已有的 `exit_cost` / `regret_cost` 保留在库里，只读忽略；不迁移、不展示。

## 3. 结果反馈统计移出；反馈表 / API / 归档 / 社区保留

- 不再有 SSE `dataset` 事件；`SearchResult` 不再序列化 `dataset`（`Dataset` 仅为 legacy decode，`json:"-"`）；stage 列表为 `zhihu | global | compose | verify`，没有 `dataset`。
- Search 不再读反馈：`preprobeFeedback` 固定返回 nil，generator 不再注入“共 N 条同主题反馈 / 后悔比例 / 平均反悔代价”。
- 反馈仍保留为**归档与社区数据**：
  - 表 `decision_feedback` 字段不变（含 `actual_exit_cost_cny` / `exit_cost_detail`）。
  - `POST /api/v1/decisions/:id/feedback`、`POST /api/v1/feedback` 请求体不变。
  - `GET /api/v1/feedback?q=&verdict=&limit=` 仍返回条目与 `stats {total, regret_ratio, avg_exit_cost_cny}`，**仅服务于社区页**；这些统计不进入搜索结果、不进 Prompt、不作为决策结论。
  - 归档页与归档详情仍保留反馈行与入口；查看归档 / 提交反馈仍不扣额度。

## 4. 句子切分、批量 stance gate、移除 `fillMissingPoints`

- `maxSentenceRunes = 500`（替换 v0.4 的 68）；`minSentenceRunes = 20` 只作为 >500 fallback 的尾段下界。
- 只在句末标点 `。！？!?` 与换行 `\n` 处切句；`\r\n` / `\r` 先归一，空行丢弃。`；;，,、` **不是**句界，只在 >500 fallback 里当切点；`…`、引号、括号不切。连续句末标点整体保留（如 `真的吗？！` 仍是一句）。单句 ≤500 runes 原样保留；**仅当单句 >500 runes** 才 fallback：在 ≤500 范围内取最后一个 `；;，,、` 处切，找不到就硬切 500；尾段不足 20 字时切点前移，保证尾段 ≥20 字、不产出碎片。不再有 20–68 字窗口。
- **批量 stance gate**：每个候选池 1 次 LLM 调用；首轮池 1 次，触发补搜时 gap 池**再 1 次**（最多 2 次）。输出：
```json
{"judgments":[{"id":"P1_S2","stance":"REGRET|NEGATIVE|REJECT","option":"A卡","reason":"..."}]}
```
  - `REGRET`：具体后悔 / 踩坑 / 维护代价第一人称原句，唯一可用于成卡/成点；`NEGATIVE`：负面但不构成具体后悔；`REJECT`：跑题、测评/导购正文、正面体验、无法定位。
  - 缺行、重复、未知 id、非法 stance、compare 下 `option` 与 expected option 不符 → 一律丢弃（fail closed），不猜测、不补造；compare 下无法解析 option 的句子不会送进模型，直接丢弃。
  - `NEGATIVE` 只在 REGRET 不足时、按**池原顺序**补位：buy_or_not 全池补到 3，compare 每个选项补到 2；仍不足就诚实少给。
  - LLM 不可用 / 非法 JSON / 全部被拒 → `degraded=true` + **诚实空结果**（0 卡 0 点），**没有确定性规则 gate 兜底**，不重试、不编造；单行格式错误只丢该行。
  - **无 reranker**：gate 只做 keep/drop，不重排、不改写句子；池顺序不变。成卡顺序仍由 generator / 最小覆盖构建决定。
- 删除 `fillMissingPoints` 及其调用与测试；证据不足就诚实少给。缺口仍只允许最多 1 轮补搜（≤2 条查询）。
- `done.verification` 仍是 v0.4 形状：`{level1_rejected, supported, partial, unsupported, gap_search_used, gap_queries, gap_calls, dropped_points}`；**没有** stance 分布字段（`dropped_costs` 为 `json:"-"`）。stance 计数只出现在 `compose` stage 文案；整次搜索的 LLM 总数看 `done.llm_calls`。
- 最终验收：compare 196/196（verification 1 supported / 3 partial / 0 dropped）、buy 138/138（verification 2 supported / 1 partial / 0 dropped）；两用例 `llm_calls=3`、`gap_search_used=false`。

## 5. Web / reader 契约

- 结果页最小布局：**每个选项一张顶部结论摘要卡** → quote-first 证据卡 → 后悔点（`[n]` 指向卡号）→ 分支 tabs → 未来自我；compare 两张摘要（软件/硬件各 1），buy 一张。**compare 卡数下限为每选项 ≥1 张**（本轮实际 2+2；一张卡可支撑多条后悔点）。
- quote-first：原句为主视觉，标题 / 来源 / 年份 / 赞 / 原生 `#:~:text=` 片段为辅；quote 仍是逐字原文，不重写；结果页不 clamp/clip quote。
- 分组标题：compare `选{label}的后悔点`；buy `知乎用户的后悔点`。
- 分支 tabs：compare 每选项一个 tab（`选了{label}后悔的你`）；buy 单 tab，wire 值 `default`（`买了后悔的你`）；切 tab 同时切换卡组、点组与对话线程（每 branch 独立 history/round）。
- 无建议 chips：`done.suggestions` 不再下发/渲染；改为静态引导文案（compare：`说说你为什么倾向选「X」，或者觉得自己能避开它的坑？`；消费 buy：`说说你为什么想买它，或者觉得自己能避开哪个坑？`）。澄清页的四选一问答 chips 保留。
- 结果页不渲染“反悔代价 / 退出成本 / 证据”；前端对旧 payload 做 `RESULT_WORD_FIXES` 清洗（`证据→原话`）并有 `RESULT_BANNED_RE` 兜底。反馈/社区页仍保留 feedback 的 cost 字段（有意保留）。
- 阅读器 44% 分屏、`mark.fzs-quote-flash`、命名 sidecar、10–24 字片段、1440/400 无溢出保持不变。

## 6. 兼容与迁移

- 旧归档 / 旧缓存 JSON 可能仍含 `exit_cost` / `dataset` / `regret_cost` / `suggestions`：v0.5 客户端必须容忍并忽略，不渲染、不回写；服务端不因这些字段报错。
- 旧 `decision_messages` 行 `branch` 为空时读作 `default`；旧 compare 线程会落在默认 tab。
- 接口路径与 `/api/v1` 前缀不变，无 `/v2`；SSE 事件名除删除项外不变。
- `X-DeepSeek-Key`、额度、归档隔离、sidecar 等安全约定不变；P0 凭据风险仍为 **ACCEPTED RISK / NOT ROTATED**。

## 7. 已定项（原 DRAFT 回写）

| # | 事项 | 最终决定 |
|---|---|---|
| O1 | stage 名是否把 `verify` 改为 `stance` | **保留 `verify`**；`dataset` stage 删除 |
| O2 | 旧 compare 归档线程的 branch 归类 | 统一 `default` 读取；前端不额外迁移 |
| O3 | `GET /feedback` 的社区统计是否保留 | **保留（仅社区页）**；结果与 Prompt 不使用 |
| O4 | `suggestions_json` 是否删除 | v0.5 只读保留；新写入为空 |

## 8. 验收状态（v0.5）

- **QA PASS（2026-12-06 冷跑）。** 真实两用例 **341/341**、合计新增 **7/12**；compare 196/196（4 新增，4 卡 2+2、4 点 2+2、2 摘要、2 分支；verification 1 supported / 3 partial / 0 dropped），buy 138/138（3 新增，3 卡、3 点、1 摘要、单分支 `default`；verification 2 supported / 1 partial / 0 dropped）；零计费 static 161/0/0（selftest 71/0）、browser 329/0、DOM 14/0；web 350/0 + 536/0。
- `v0.5.0` tag **由 parent 在本 docs commit 后创建**；v0.4 的 202/0、246/0、11/16、322/272 不得当作 v0.5 证据。
- 非阻塞残留（legacy cost 代码、澄清兜底/hot hints/社区文案）已在 `docs/ACCEPTANCE_REPORT.md` 披露；P0 凭据风险仍为 **ACCEPTED RISK / NOT ROTATED**，不是安全 PASS。

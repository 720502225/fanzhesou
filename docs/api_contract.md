# FanZheSou API Contract v0.1

Canonical project root: `D:\projects\fanzhesou` (WSL `/mnt/d/projects/fanzhesou`).
Backend: Go 1.23 + Gin; MySQL 8.0 (port 13306) + Redis 7 (16379); Windows exe for local browser QA.
All endpoints JSON unless SSE. Secrets only from project `.env`; `X-DeepSeek-Key` never logged/persisted.

## Product loop
`hot decision/input → clarify (2-3 chip questions) → dual-track reverse search (SSE) → evidence cards + regret points + exit costs → 3-round future-self chat (SSE) → outcome/archive → feedback dataset → same-topic search sees live feedback stats`.

## Auth / identity
- Anonymous: backend sets `fzs_uid` HttpOnly cookie (random UUID) on first API contact; `user_key = "anon:<uuid>"`.
- Zhihu OAuth logged-in: `user_key = "zhihu:<uid>"`; session cookie `fzs_session` HttpOnly.
- Optional OAuth: when unset return `oauth_enabled:false`; all core features work anonymously.
- `GET /api/v1/auth/zhihu/login` → 302 to official authorize URL; set short-lived HttpOnly `fzs_oauth_state`.
- `GET /api/v1/auth/zhihu/callback` accepts `authorization_code` preferred, then `code`; validates state cookie; exchanges token server-side, stores only in Redis with TTL; sets `fzs_session`; never uses Access Secret account data.
- `GET /api/v1/auth/me` → `{logged_in, oauth_enabled, uid?, name?, avatar_url?}`; uid string.
- `POST /api/v1/auth/logout` clears session/cookie/Redis token.

## Endpoints

### GET /api/v1/hot-decisions
Returns 3-5 hot decision-like topics + 3 evergreen cards:
```json
{"items":[{"id":"hot:...","title":"...","url":"https://www.zhihu.com/...","summary":"...","kind":"hot|evergreen","decision_hint":"..."}],"cached":true,"oauth_enabled":false}
```
Hot list Redis cache 30m. On upstream failure return evergreen cards only + `degraded:true`, never 500.

### POST /api/v1/decisions/clarify
`{"decision_text":"...","source":"manual|zhihu|hot"}` (1..1000 runes; Zhihu URL accepted). Creates a decision (status `clarifying`) and returns:
```json
{"decision_id":"uuid","questions":[{"id":"q1","text":"...","chips":["...","...","..."],"allow_extra":true}],"matched_collections":[],"oauth_enabled":false,"quota":{"mode":"free|byok","remaining":2,"limit":2}}
```
2–3 questions, 3–4 chips each. If decision_text is a Zhihu question URL, fetch official `question_answers` (summary only) to enrich background. Collections only returned when OAuth logged in AND relevant keyword match; never identity inference.

### POST /api/v1/decisions/:id/search (SSE)
Request: `{"answers":[{"question_id":"q1","chip":"...","extra":""}],"include_collections":false,"regenerate":false}`
SSE headers delayed; `X-Accel-Buffering:no`; `X-Decision-ID`; heartbeat `: ping` 10s.
Events:
```
meta {decision_id, mode, quota_remaining, cache_hit}
stage {stage:"dataset|zhihu|global|compose|verify",status:"running|done|skipped",label,detail}
dataset {total,regret_ratio,avg_exit_cost_cny,quotes:[...]}  // real DB only; empty honest
evidence {cards:[...]}  // 6-10 clean cards
regret {points:[{title,detail,citations:[1,2]}]} // 3-4
exit_cost {money,time,effort,notes} // concrete, mark 需自行核实 when no source
done {decision_id,evidence_count,cache_hit,elapsed_ms,llm_calls,zhihu_calls,quota_remaining}
error {code,message,retryable,quota_remaining?}
```
Evidence card:
```json
{"n":1,"title":"...","url":"https://...","source_type":"zhihu|global|github|official","summary":"...","content_text":"full ContentText (caps 1600)","author":"...","votes":123,"year":2024,"created_at":"...","old_warning":false,"comments":["max 3 samples; optional"]}
```
- 6–10 cards, no poster images. Dedup by ContentID/URL. Zhihu 3 queries + global 1-2 (realtime + optional github); Redis 6h cache. Zero fabricated cards; stats only from `decision_feedback`.
- Regret points must cite evidence `[n]` and be grounded. Exit cost three fields concrete; unsupported items marked “需自行核实”.
- 402 before SSE if free quota exhausted and no X-DeepSeek-Key.
- Same decision retry must not double-charge; BYOK bypasses quota.

### POST /api/v1/decisions/:id/simulate (SSE)
`{"message":"...","round":1,"history":[...]}` (round 1..3; server stores history). Max 3 rounds per decision, no extra quota.
Events `meta`, `token`, `done {round,reply,citations_done,quota_remaining}`; server-side reply 60–140 Chinese chars, 1-2 evidence citations `[n]` matching real card indexes, no AI-slop. Round 3 ends with calm summary and CTA. All generated text passes Prompt + Go verifier; blocked text rewritten/dropped, never sent raw.

### POST /api/v1/decisions/:id/outcome
`{"outcome":"dissuaded|committed","saved_cost_cny":0}`; status update; returns archive.

### Decision archive
- `GET /api/v1/decisions?limit=20` my archives; anonymous cookie / OAuth uid scoped.
- `GET /api/v1/decisions/:id` full archived decision (no secrets).

### Feedback dataset
- `POST /api/v1/decisions/:id/feedback` and `POST /api/v1/feedback`:
```json
{"topic":"扫地机器人","decision_summary":"...","verdict":"regret_heavy|regret_mild|worth_it","usage_duration":"3个月","actual_exit_cost_cny":1200,"exit_cost_detail":"...","hit_regret_points":["..."],"complaint_text":"给后来人的大实话"}
```
- Writes MySQL immediately; `GET /api/v1/feedback?q=&verdict=&limit=` public archive with `stats {total, regret_ratio, avg_exit_cost_cny}`.
- Search Step 1 queries ngram FULLTEXT by topic/decision keywords; same-topic feedback reflected immediately.

### Quota
- `GET /api/v1/quota/me` → `{"mode":"free|byok","remaining":2,"limit":2,"daily_global_remaining":200}`
- Free 2 charged once per new decision at successful search start. BYOK header bypass, unlimited, 0 free decrement. Global daily cap 200.
- 402 body exact: `{"code":"free_quota_exceeded","remaining":0,"message":"2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用"}`.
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
- Real Zhihu acceptance calls ≤40 total for this build; daily caps configurable 4000/4000/80/80/5000.
- MySQL schema exactly product tables: `decisions`, `decision_feedback`, `decision_messages` (+ optional `decision_events`), FULLTEXT ngram on feedback topic/summary/complaint. No fake stats.
- Frontend Claude-style tokens from user spec; no iframe zhihu; `window.open(cleanUrl,'fanzhesou_zhihu_sidecar',features)` and reuse; validated https.

---

# v0.3 Addendum — evidence funnel, grounded clarify, human future-self

## EvidenceFunnel
- New `internal/search/filter.go`: review/ad classifier, sentence splitter [S1..Sn]/[C1..Ck], exact quote-by-id, comment rescue, top-3 selection.
- Queries are first-person regret language; banned words: 测评/评测/推荐/排行榜/选购指南/对比/横评/实测/闭眼入/保姆级.
- For every zhihu item: if title/body review/ad => exclude answer body, BUT extract up to 3 CommentInfoList samples as `source_kind="zhihu_comment"` candidates, retaining Url/Title/VoteUpCount/date.
- AI selection input includes numbered sentences and comments per candidate. It must return per candidate: `is_real_regret` bool, `regret_sentence_id` "S7"/"C2". Go extracts that exact ID verbatim; out-of-range falls back to highest pain/detail score.
- Drop <12-rune pure slogans/greetings/parameter-only lines. Long paragraphs split into 20–68-rune natural windows.
- Exactly 3 cards when possible: real regret Zhihu answers+comments sorted by VoteUpCount top3; if fewer, fill from global_search user-complaint candidates (same review filter + sentence selection), quality order. Never fabricate; fewer is allowed only if sources truly insufficient.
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
- Round 1/2 must end with a question mark (？/?); round 3 natural cost-based close, no consultant template.
- Go `validSimReply` enforces question mark rounds 1/2; fallback rewrites.
- Add AI-therapist slop: 你真正在意的是/先别纠结/把预算上限/写下来/我不替你做决定/我不替你下结论/不妨先/理性权衡/给自己留出/止损时间写下来.

## Web
- Exactly 3 compact evidence cards, only one quote in serif 2-line clamp with 2px terracotta rule, metadata label 知乎真实吐槽/知乎高赞评论/外站反馈·host + year + votes.
- Click card/link/[n]: left panel narrows to 44%; right reader highlights quote with `<mark class="fzs-quote-flash">`, `scrollIntoView({block:'center',behavior:'smooth'})`, 2 soft terracotta flashes `@keyframes fzsFlash`. Sidecar `window.open(cleanUrl + '#:~:text=' + encodeURIComponent(cleanSnippet), 'fanzhesou_zhihu_sidecar', features)`, snippet 12–24 clean chars; named window reuse; no noopener.
- Home categories: 消费大件/职业升学/技术选型/生活大事 real personal decision pool + pinned existing feedback topics; hot_list only if strict personal-executable filter (otherwise omit, no macro news).

## Acceptance
- Real cases: (1) N卡 vs A卡 + 想玩未发售 GTA6; (2) 租房养猫扫地机器人. Verify domain questions, exactly 3 quote cards, no review/ad, comment rescue, 3-round twin with questions rounds 1/2 and no therapist slop, text fragment URL, reader highlight, 1440/400.
- docs/METRICS_REPORT.md: cold/warm search, SingleFlight saved calls, AI-slop block rate, free-2 concurrent idempotence, BYOK zero leak, cancel latency.
- go vet/test-race, real browser E2E, tag v0.3.0; total real Zhihu calls ≤40.

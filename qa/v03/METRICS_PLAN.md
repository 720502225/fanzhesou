# FanZheSou v0.3 — Metrics Plan (H4)

Scope: measure the v0.3 upgrade without inventing numbers. Every metric below has
a zero-billable dry-run (mock backend) and a gated real mode. Raw values live in
`qa/v03/evidence/METRICS_RAW.json`; the final report is `qa/v03/FINAL_QA.md`
(`docs/METRICS_REPORT.md` is written only with orchestrator approval).

## 1. Budget protocol (mandatory)

- Source of truth: Redis `zp:quota:<YYYY-MM-DD>:<api>` read through
  `docker exec fanzhesou-redis redis-cli GET <key>`; read-only.
- Start/end snapshot: `node qa/v03/tests/ledger.mjs` writes
  `qa/v03/evidence/ledger-snapshot.json`.
- v0.3 real budget: **≤10 new data-API calls**, hard stop **36/40**; the two
  acceptance cases are expected to use 3 Zhihu calls each
  (1 clarify preprobe + 2 search) + 1–2 global + at most 1 hot.
- No retries. Any P0 stops the run. If the hard stop is near, stop before the
  next billable request and report; do not “borrow” calls.
- Report both the total (`zhihu_search + global_search + hot_list + …`) and the
  narrow `zhihu_search` delta; never present one as the other.

## 2. Metrics and definitions

### 2.1 Cold vs warm search

- **Cold**: first successful `/search` for a new decision/answers key.
  Measure `done.elapsed_ms` and the wall-clock duration from request to the
  `done` event. Also record `done.zhihu_calls`, `done.llm_calls`, `cache_hit`.
- **Warm**: repeat the identical request; expect `cache_hit=true`,
  `zhihu_calls=0`, `llm_calls=0`, and identical 3 cards. Measure elapsed time.
- Definition: report **p50 of the concurrent cold pair** and the single warm
  value per case; do not average across different decisions.
- Observed 2026-12-05: GPU cold 3000 ms, warm 49 ms; vacuum cold 6384 ms,
  warm 43 ms.

### 2.2 SingleFlight duplicate upstream calls

- Definition: N identical concurrent cold searches must produce **one retrieval
  plan**, not N. Measure upstream calls by Redis delta, not by UI.
- Expected v0.3 plan per case: preprobe 1 (Clarify) + search 2 new (the reused
  preprobe is the third angle) = 3 `zhihu_search`; a duplicate follower must add
  0. Global is a separate `global_search` counter (1–2 per plan).
- Zero-billable proof: `metrics.mjs` dry-run reports `joined=1` and cold delta 2
  for the duplicate; Go unit tests cover `singleflight` coalescing.
- Real-run status 2026-12-05: **not exercised** to protect the 36/40 hard stop
  (a broken coalesce could add up to 3 calls). A real singleflight number needs
  explicit approval for 2–3 extra calls.

### 2.3 AI-slop block rate

- Corpus: `qa/v03/lib/fixtures.mjs` `SLOP_CORPUS` — 9 known therapist/AI phrases,
  3 normal controls (including “线上系统稳定性不能全靠 AI 保证”).
- Verifier: `qa/v03/tools/slopcheck` calls the application’s authoritative
  `verify.ContainsAISlop` and `verify.SanitizeText`; no LLM involved.
- Formula: `blocked / total`; separately report false positives (normal text
  blocked) and false negatives (slop not blocked). Gate: **0 mislabels**.
- For real runs, also feed every generated clarify question, regret point, exit
  cost and future-self reply into `slopcheck`; report blocked count/rate.

### 2.4 Free-2 concurrent idempotence

- Fresh profile/uid starts at `remaining=2`.
- Definition: two concurrent identical searches for the same decision charge
  **exactly once**; the counter never goes negative; warm repeats never charge;
  a new decision after exhaustion returns HTTP 402 with the exact message:
  `2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用`.
- Evidence: `/quota/me`, `meta.quota_remaining`, `done.quota_remaining`, Redis
  decision/charge logs if available.
- Observed dry-run: two concurrent searches → remaining 1, joined=1; second case
  → 0; third → 402 exact; never negative.

### 2.5 BYOK zero-leak

- Send a sentinel via `X-DeepSeek-Key` only (never URL/body/cookie).
- Scan: SSE frames, HTTP response bodies, request URL/query, backend logs,
  MySQL (headers aren’t stored), browser localStorage/cookies. Expect **0**
  occurrences outside the outbound provider call.
- Also verify `mode=byok`, free `remaining` unchanged, and no key echoed in
  error paths.
- Real status 2026-12-05: no BYOK key was used; mock dry-run covers the leak
  path with sentinel `qa-v03-byok-sentinel-not-a-key` (synthetic, not an API key).

### 2.6 Cancel latency

- Start a **warm** SSE search, read the first event/headers, abort the fetch.
- Measure `abort_time` client-side and verify the ledger adds 0 calls and no
  later `evidence`/`done` is delivered. Real backend does not expose a
  server-side close timestamp; client latency + ledger stability is the
  defensible measure.
- Observed 2026-12-05: 14 ms both cases, 0 new calls.

### 2.7 Real-call ledger

- Snapshot before/after each phase (`home`, `clarify`, `search`, `warm`,
  `cancel`), store per-phase deltas in `METRICS_RAW.json`.
- Gate: total ≤40, new ≤10 for this run, no unlabelled calls. The v0.3 report
  must show the exact start/end counts and the per-case plan.

## 3. Real-run procedure (FREEZE only)

1. Confirm `/healthz` is the v0.3 binary (version must be 0.3.x once fixed) and
   Redis/MySQL healthy.
2. `node qa/v03/tests/ledger.mjs` — save the baseline; require room for the
   approved plan.
3. `QA_ALLOW_BILLABLE=1 QA_BASE=http://127.0.0.1:8080 node qa/v03/tests/final-real-v03.mjs`
   (add `QA_HARD_STOP`, `QA_MAX_NEW`, `--case=gpu` only for a post-fix re-run).
4. On completion, verify `METRICS_RAW.json`, `results-final-real-v03.json`,
   screenshots, console errors, and the final ledger.
5. Write `qa/v03/FINAL_QA.md`. Do not edit app code. Do not write
   `docs/METRICS_REPORT.md` without approval.

## 4. Output schema

```json
{
  "health": {"version": "0.3.x"},
  "ledger_start": {"values": {"zhihu_search": 15}, "total": 26},
  "ledger_end": {"values": {"zhihu_search": 21}, "total": 34},
  "total_new": 8,
  "steps": [{"case": "gpu", "phase": "search", "zhihu_search": 2, "global_search": 1}],
  "cases": {
    "gpu": {
      "decision_id": "…",
      "search_done": {"elapsed_ms": 3000, "zhihu_calls": 2, "cache_hit": false},
      "cards": [{"n": 1, "title": "…", "quote": "…", "meta": "…"}],
      "warm": {"elapsed_ms": 49, "done": {"cache_hit": true, "zhihu_calls": 0}},
      "cancel": {"cancel_ms": 14},
      "replies": ["…", "…", "…"],
      "consoleErrors": []
    }
  }
}
```

## 5. Known pitfalls

- Do not count the clarify LLM call as a Zhihu call; do not count a cached hot
  response as a new `hot_list`.
- A preprobe reuse must reduce search calls, not add a fourth query.
- Never let an irrelevant high-vote post pass because topic derivation failed —
  relevance is a correctness gate, not a ranking preference.
- Never quote v0.2’s stale `results-postfreeze.json` 77/90 as a pass.

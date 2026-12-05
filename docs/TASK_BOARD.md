# FanZheSou — Task Board

> **v0.3.0 PASS / released** — H4 signed PASS with documented residual R-1. v0.2 remains the prior gate; this board keeps the v0 history and the v0.3 closeout.
> Root `D:\projects\fanzhesou`; module `fanzhesou`; branch `main`.

| Stream | Owner | Status | Exclusive paths | Acceptance |
|---|---|---|---|---|
| F0 | Orchestrator | IN_PROGRESS | `.env*`, `go.mod/sum`, `docs/*`, `internal/model/*`, integration wiring | repo/infra/contract frozen |
| F1 | Backend & Zhihu/OAuth | TODO | `cmd/server/**`, `internal/config/**`, `internal/zhihu/**`, `internal/auth/**`, `internal/quota/**`, `internal/repo/**`, `migrations/**`, `docker-compose.yml` | endpoints, OAuth mock, quota/BYOK, DB schema, SSE |
| F2 | Decision & Simulation Engine | TODO | `internal/engine/**`, `internal/verify/**` | clarify, dual-track search, evidence/regret/exit cost, future-self 3 rounds, anti-slop Go verifier, feedback stats |
| F3 | Web UI | TODO | `web/**` | Claude visual tokens, 1440/400, flow, split pane + sidecar window, citations/copy/stop/BYOK modal |
| F4 | QA & Browser Acceptance | TODO | `qa/**`, `docs/ACCEPTANCE_REPORT.md` | go vet/race, API, OAuth/BYOK, real Chrome E2E, screenshots, ≤40 real Zhihu calls, 0 key leaks |
| F5 | Closeout | TODO | `README.md`, `docs/ACCEPTANCE_REPORT.md`, tags | v0.1 alpha after loop, v0.2 rc1 after QA |

## Milestones / commits
1. `chore: init fanzhesou repo, compose infra and base config`
2. `feat(zhihu): add search, global, hot list, question answers and oauth client`
3. `feat(core): add clarify questions, dual-track search, regret & exit-cost engine and anti-slop verifier`
4. `feat(sim): add 3-round grounded future-self regret simulator`
5. `feat(ledger): add decision archive, real feedback dataset and BYOK quota guard`
6. `feat(web): build Claude-style responsive modular web UI`
7. `test: add unit, race, anti-slop and real browser E2E verification`
Tags: `v0.1.0-alpha` when loop runs; `v0.2.0-rc1` after all pass.

## Budget
- Zhihu real calls for this acceptance **≤40**. New env caps: ZHIHU=4000, GLOBAL=4000, HOT=80, QUESTION=80, USER_DATA=5000.
- Paid LLM calls only during integral QA; unit tests mock.

## Non-negotiables
- No iframe of zhihu; use right-side reader + named sidecar `window.open`.
- No fabricated data/statistics; feedback stats from DB only.
- Every generated copy (clarify/regret/sim) passes Prompt + Go anti-slop.
- No secret in logs/DB/reports/commits; `.env` gitignored.
- No Xiaohongshu-style poster cards; clean structured evidence.

---

# v0.3.0 Upgrade Board (DONE)

| Task | Owner | Status | Exclusive paths | Acceptance |
|---|---|---|---|---|
| H0 | Orchestrator | DONE | docs/api_contract.md, internal/model/product.go, internal/preprobe | v0.3 contract/types frozen |
| H1 | Evidence Funnel & Hot Pool | DONE | internal/search/**, internal/engine/search.go, cards.go, topic.go, cmd/server/handlers_hot.go | review/ad kicked; comments rescued; numbered sentence AI selection; exactly 3 quote cards; global fallback; 4-category pool; GPU topic gate; late-quote content window |
| H2 | Clarify Preprobe & Sim Rewrite | DONE | internal/engine/clarify.go, simulate.go, preprobe.go; internal/verify/slop.go | ≤1.8s preprobe + cached reuse; domain questions; sim includes answers/regrets/exit; round1/2 question mark; therapist slop blocked |
| H3 | Web v0.3 | DONE | web/app.js, web/styles.css, web/index.html, web/tests/** | 3 quote-only cards; 2-line clamp; text fragment sidecar; reader scroll/highlight flash; 4 categories; 1440/400 |
| H4 | QA v0.3 | DONE | qa/v03/** | unit/browser/metrics; real N卡/A卡 GTA6 + robot vacuum; go vet/race; no secret; final PASS with R-1 |
| H5 | Closeout | DONE | docs/METRICS_REPORT.md, README update | metrics, tag v0.3.0 |

Acceptance cap: total real Zhihu calls ≤40. Final v0.3 ledger **38/40** (zhihu_search 24 + global_search 9 + hot_list 5); first run 26→34, GPU rerun 34→38. No retries.

## v0.3 final evidence

- H4 signed `PASS（with documented residual R-1）` in `qa/v03/FINAL_QA.md`.
- Real: GPU/GTA6 3 relevant quote cards (3762ms cold, 40ms warm-done, 14ms cancel), vacuum 3 relevant cards (6384ms cold, 43ms warm, 14ms cancel); 0 review/ad; 0 comment rescue in final cards.
- Residual R-1: archived GPU card 3 quote sits outside old 1600-rune `content_text` prefix and renders via “摘录原句” fallback; `cardContentWindow` fixes future searches, but no budget for a third real run.
- Zero-billable: static-unit 59/59, mock-api 58/58, browser 54/54, late-quote-ui 10/10, metrics 22/22; `go vet` + `go test -race ./...` PASS; web static 277/277 + smoke 174.
- Tag: `v0.3.0` after closeout commit.

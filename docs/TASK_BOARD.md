# FanZheSou — Task Board

> **v0 IN_PROGRESS** — 40h to submission. 4 workstreams. Update after each milestone; commits must be milestone-sized.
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

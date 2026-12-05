// Zero-billable v0.3 metrics dry-run.
//
// Uses the local mock backend to validate every metric definition end-to-end:
// cold/warm search, singleflight duplicate upstream calls, AI-slop block rate,
// free-2 concurrent idempotence, BYOK sentinel leaks, cancel latency, ledger.
// The REAL metrics path is `final-real-v03.mjs` (FREEZE-only, per-step ledger).
//
// Usage: node qa/v03/tests/metrics.mjs

import fs from 'node:fs';
import path from 'node:path';
import { Suite, PROJECT_ROOT, EVIDENCE_DIR, runWsl, winToWsl } from '../lib/common.mjs';
import { startMockBackend } from '../lib/mock-backend.mjs';
import { CASES, SLOP_CORPUS, BYOK_SENTINEL } from '../lib/fixtures.mjs';
import { readSseResponse } from '../../lib/util.mjs';

function pct(part, total) {
  return total > 0 ? Math.round((part / total) * 1000) / 10 : 0;
}

async function jsonFetch(base, endpoint, options = {}) {
  const response = await fetch(`${base}${endpoint}`, {
    method: options.method || 'GET',
    headers: { 'Content-Type': 'application/json', ...(options.headers || {}) },
    body: options.body ? JSON.stringify(options.body) : undefined,
    signal: AbortSignal.timeout(30000),
  });
  const text = await response.text();
  let body = null;
  try {
    body = JSON.parse(text);
  } catch {
    /* keep raw */
  }
  return { status: response.status, text, body, headers: response.headers };
}

async function mockSearch(base, decisionId, answers, headers = {}) {
  const started = Date.now();
  const response = await fetch(`${base}/api/v1/decisions/${decisionId}/search`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'text/event-stream', ...headers },
    body: JSON.stringify({ answers, include_collections: false, regenerate: false }),
    signal: AbortSignal.timeout(30000),
  });
  if (!response.ok) return { status: response.status, body: await response.json().catch(() => null), frames: [], elapsed_ms: Date.now() - started };
  const frames = await readSseResponse(response, null, { timeoutMs: 30000 });
  return {
    status: response.status,
    frames,
    elapsed_ms: Date.now() - started,
    evidence: frames.find((frame) => frame.event === 'evidence')?.data,
    done: frames.find((frame) => frame.event === 'done')?.data,
    meta: frames.find((frame) => frame.event === 'meta')?.data,
  };
}

async function slopCorpus(corpus) {
  const inFile = path.join(EVIDENCE_DIR, 'slop-corpus.json');
  const outFile = path.join(EVIDENCE_DIR, 'slop-results.json');
  fs.writeFileSync(inFile, `${JSON.stringify(corpus.map(({ id, text }) => ({ id, text })), null, 2)}\n`, 'utf8');
  const run = await runWsl(
    `cd ${winToWsl(PROJECT_ROOT)} && go run ./qa/v03/tools/slopcheck ${winToWsl(inFile)} ${winToWsl(outFile)}`,
    { timeoutMs: 120000 },
  );
  if (!run.ok) throw new Error(`slopcheck failed: ${(run.stderr || run.stdout).slice(-300)}`);
  const parsed = JSON.parse(fs.readFileSync(outFile, 'utf8'));
  const byId = new Map(parsed.results.map((item) => [item.id, item]));
  return corpus.map((item) => ({ ...item, blocked: Boolean(byId.get(item.id)?.blocked) }));
}

async function main() {
  const suite = new Suite('metrics-v03', { mode: 'zero-billable-dry-run', base: 'local mock', allowance: 0 });
  const mock = await startMockBackend();
  try {
    const gpuClarify = await jsonFetch(mock.base, '/api/v1/decisions/clarify', {
      method: 'POST',
      body: { decision_text: CASES.gpu.text, source: 'manual' },
    });
    const gpuAnswers = gpuClarify.body.questions.map((question) => ({ question_id: question.id, chip: question.chips[0], extra: '' }));
    const zhihuBefore = 1; // clarify preprobe counted in the mock already
    const cold = await Promise.all([
      mockSearch(mock.base, gpuClarify.body.decision_id, gpuAnswers),
      mockSearch(mock.base, gpuClarify.body.decision_id, gpuAnswers),
    ]);
    let stats = await jsonFetch(mock.base, '/api/v1/qa/stats');
    const coldDelta = stats.body.upstream.zhihu_search - zhihuBefore;
    const coldMs = cold.map((result) => result.elapsed_ms).sort((a, b) => a - b);
    suite.check(cold.every((result) => result.status === 200), 'cold: both concurrent searches 200');
    suite.check(stats.body.joined_searches === 1, 'singleflight: duplicate joined', JSON.stringify({ joined: stats.body.joined_searches }));
    suite.check(coldDelta <= 2, 'singleflight: one upstream plan (2 new calls, preprobe reused)', JSON.stringify({ coldDelta }));
    suite.check(stats.body.quota.remaining === 1, 'free: charged once under concurrent duplicate', JSON.stringify(stats.body.quota));
    suite.check(cold.every((result) => result.done?.evidence_count === 3), 'cold: both responses 3 cards');

    const warmBefore = stats.body.upstream.zhihu_search;
    const warm = await mockSearch(mock.base, gpuClarify.body.decision_id, gpuAnswers);
    stats = await jsonFetch(mock.base, '/api/v1/qa/stats');
    suite.check(warm.done?.cache_hit === true, 'warm: cache_hit', JSON.stringify(warm.done));
    suite.check(warm.elapsed_ms < coldMs[coldMs.length - 1], 'warm: faster than cold', JSON.stringify({ cold_ms: coldMs, warm_ms: warm.elapsed_ms }));
    suite.check(stats.body.upstream.zhihu_search === warmBefore, 'warm: adds 0 upstream calls');

    const vacClarify = await jsonFetch(mock.base, '/api/v1/decisions/clarify', {
      method: 'POST',
      body: { decision_text: CASES.vacuum.text, source: 'manual' },
    });
    const vacAnswers = vacClarify.body.questions.map((question) => ({ question_id: question.id, chip: question.chips[0], extra: '' }));
    const vacConcurrent = await Promise.all([
      mockSearch(mock.base, vacClarify.body.decision_id, vacAnswers),
      mockSearch(mock.base, vacClarify.body.decision_id, vacAnswers),
    ]);
    stats = await jsonFetch(mock.base, '/api/v1/qa/stats');
    suite.check(vacConcurrent.every((result) => result.status === 200 && result.done?.evidence_count === 3), 'free-2: both concurrent searches 3 cards');
    suite.check(vacConcurrent.every((result) => result.done?.quota_remaining === 0), 'free-2: exhausted exactly at 0', JSON.stringify(vacConcurrent.map((result) => result.done?.quota_remaining)));
    suite.check(stats.body.quota.remaining === 0, 'free-2: never overdrawn', JSON.stringify(stats.body.quota));

    const thirdClarify = await jsonFetch(mock.base, '/api/v1/decisions/clarify', {
      method: 'POST',
      body: { decision_text: '预算 3000 想买相机，值不值？', source: 'manual' },
    });
    const third = await mockSearch(mock.base, thirdClarify.body.decision_id, []);
    suite.check(third.status === 402, '402: third free decision', `${third.status}`);
    suite.check(third.body?.message === '2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用', '402: exact message');

    const byok = await mockSearch(mock.base, thirdClarify.body.decision_id, [], { 'X-DeepSeek-Key': BYOK_SENTINEL });
    stats = await jsonFetch(mock.base, '/api/v1/qa/stats');
    suite.check(byok.status === 200 && byok.meta?.mode === 'byok', 'BYOK: bypasses exhausted quota', JSON.stringify(byok.meta));
    suite.check(!JSON.stringify(byok.frames).includes(BYOK_SENTINEL), 'BYOK: sentinel absent from SSE');
    suite.check(!JSON.stringify(stats.body.requests).includes(BYOK_SENTINEL), 'BYOK: sentinel absent from URL/log');
    suite.check(stats.body.quota.remaining === 0, 'BYOK: free quota unchanged');

    const beforeCancel = stats.body.upstream.zhihu_search;
    const controller = new AbortController();
    const cancelStart = Date.now();
    let cancelMs = null;
    try {
      const response = await fetch(`${mock.base}/api/v1/decisions/${gpuClarify.body.decision_id}/search`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'text/event-stream' },
        body: JSON.stringify({ answers: gpuAnswers, include_collections: false }),
        signal: controller.signal,
      });
      const reader = response.body.getReader();
      await reader.read();
      cancelMs = Date.now() - cancelStart;
      controller.abort();
      await reader.read().catch(() => {});
    } catch {
      cancelMs = cancelMs ?? Date.now() - cancelStart;
    }
    await new Promise((resolve) => setTimeout(resolve, 300));
    stats = await jsonFetch(mock.base, '/api/v1/qa/stats');
    suite.check(cancelMs !== null && cancelMs < 2000, 'cancel: latency < 2s', `${cancelMs}ms`);
    suite.check(stats.body.upstream.zhihu_search === beforeCancel, 'cancel: warm cancel spends 0 upstream calls');
    suite.check((stats.body.cancellations || []).length >= 1, 'cancel: server observed close');

    const slop = await slopCorpus(SLOP_CORPUS);
    const blocked = slop.filter((item) => item.blocked).length;
    const wrong = slop.filter((item) => item.blocked !== item.expect_blocked);
    suite.check(wrong.length === 0, 'slop: classifier matches all labels', JSON.stringify(wrong.map((item) => item.id)));
    suite.meta.slop = { total: slop.length, blocked, block_rate_pct: pct(blocked, slop.length), wrong: wrong.map((item) => item.id) };

    suite.check(stats.body.upstream.zhihu_search <= 12, 'ledger(mock): <=12 zhihu calls', JSON.stringify(stats.body.upstream));
    suite.meta.mock_ledger = stats.body.upstream;
    suite.meta.timings = { cold_ms: coldMs, warm_ms: warm.elapsed_ms, cancel_ms: cancelMs };
    suite.meta.singleflight = { joined: stats.body.joined_searches, cold_delta: coldDelta };
    suite.meta.free2 = { remaining: stats.body.quota.remaining, joined: stats.body.joined_searches };
    suite.meta.byok = { uses: stats.body.byok_uses };
  } finally {
    await mock.close();
    suite.write('results-metrics-dryrun.json');
  }
  if (suite.failed) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error);
  process.exit(2);
});

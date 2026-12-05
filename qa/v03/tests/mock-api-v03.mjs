// Zero-billable API contract test for both v0.3 acceptance cases against the
// mock backend. Proves clarify/cards/sentence exactness/comment rescue/quota
// behavior without any Zhihu or DeepSeek call.
//
// Usage: node qa/v03/tests/mock-api-v03.mjs

import { Suite } from '../lib/common.mjs';
import { startMockBackend } from '../lib/mock-backend.mjs';
import { CASES, BYOK_SENTINEL } from '../lib/fixtures.mjs';
import { readSseResponse } from '../../lib/util.mjs';

const REVIEW_TITLE = /测评|评测|推荐|排行榜|选购指南|横评|实测|对比|闭眼入|保姆级|种草|导购/;

async function json(base, endpoint, options = {}) {
  const response = await fetch(`${base}${endpoint}`, {
    method: options.method || 'GET',
    headers: { 'Content-Type': 'application/json', ...(options.headers || {}) },
    body: options.body ? JSON.stringify(options.body) : undefined,
    signal: AbortSignal.timeout(20000),
  });
  const text = await response.text();
  let body = null;
  try {
    body = JSON.parse(text);
  } catch {
    /* keep text */
  }
  return { status: response.status, text, body, headers: response.headers };
}

async function search(base, decisionId, answers, headers = {}) {
  const response = await fetch(`${base}/api/v1/decisions/${decisionId}/search`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'text/event-stream', ...headers },
    body: JSON.stringify({ answers, include_collections: false, regenerate: false }),
    signal: AbortSignal.timeout(30000),
  });
  if (!response.ok) {
    return { status: response.status, body: await response.json().catch(() => null), frames: [] };
  }
  const frames = await readSseResponse(response, null, { timeoutMs: 30000 });
  const evidence = frames.find((frame) => frame.event === 'evidence');
  const done = frames.find((frame) => frame.event === 'done');
  const meta = frames.find((frame) => frame.event === 'meta');
  const error = frames.find((frame) => frame.event === 'error');
  return { status: response.status, frames, evidence: evidence?.data, done: done?.data, meta: meta?.data, error: error?.data };
}

async function main() {
  const suite = new Suite('mock-api-v03', { base: 'local mock', billable_calls: 0 });
  const mock = await startMockBackend();
  const searchedByKey = {};
  try {
    for (const caseData of Object.values(CASES).filter((entry) => !entry.synthetic)) {
      const clarify = await json(mock.base, '/api/v1/decisions/clarify', {
        method: 'POST',
        body: { decision_text: caseData.text, source: 'manual' },
      });
      suite.check(clarify.status === 200, `[${caseData.key}] clarify 200`, `${clarify.status}`);
      const questions = clarify.body?.questions || [];
      suite.check(questions.length >= 2 && questions.length <= 3, `[${caseData.key}] 2-3 clarify questions`, `${questions.length}`);
      suite.check(
        questions.every((question) => question.chips?.length >= 3 && question.chips.length <= 4),
        `[${caseData.key}] 3-4 chips each`,
        JSON.stringify(questions.map((question) => question.chips.length)),
      );
      suite.check(
        questions.some((question) => caseData.domainTokens.some((token) => question.text.includes(token))),
        `[${caseData.key}] domain-specific questions`,
        questions.map((question) => question.text).join(' | '),
      );
      suite.check(!questions.some((question) => question.text.includes('占你未来6个月可支配现金')), `[${caseData.key}] no generic cash template`);

      const answers = questions.map((question) => ({
        question_id: question.id,
        chip: question.chips[0],
        extra: '',
      }));
      searchedByKey[caseData.key] = { decisionId: clarify.body.decision_id, answers };
      const first = await search(mock.base, clarify.body.decision_id, answers);
      suite.check(first.status === 200, `[${caseData.key}] search 200`, `${first.status}`);
      suite.check(first.done?.evidence_count === 3, `[${caseData.key}] exactly 3 cards`, JSON.stringify(first.done));
      const cards = first.evidence?.cards || [];
      suite.check(cards.length === 3, `[${caseData.key}] evidence event has 3 cards`, `${cards.length}`);
      suite.check(cards.every((card, index) => card.n === index + 1), `[${caseData.key}] card indexes 1..3`, JSON.stringify(cards.map((card) => card.n)));
      suite.check(cards.every((card) => card.quote && card.content_text && card.content_text.includes(card.quote)), `[${caseData.key}] quotes are exact source substrings`, JSON.stringify(cards.map((card) => card.quote?.slice(0, 24))));
      suite.check(cards.every((card) => ['zhihu_argument', 'zhihu_comment', 'global'].includes(card.source_kind)), `[${caseData.key}] source_kind present`, JSON.stringify(cards.map((card) => card.source_kind)));
      suite.check(cards.every((card) => !REVIEW_TITLE.test(card.title || '')), `[${caseData.key}] no review/ad titles`, JSON.stringify(cards.map((card) => card.title)));
      suite.check(cards.every((card) => (card.comments || []).length <= 3), `[${caseData.key}] comments capped at 3`);
      suite.check(cards.some((card) => card.source_kind === 'zhihu_comment'), `[${caseData.key}] comment-rescue card present when source is a review`, JSON.stringify(cards.map((card) => card.source_kind)));
      suite.check(cards.every((card) => /^https:\/\//.test(card.url)), `[${caseData.key}] all URLs https`);
      suite.check(new Set(cards.map((card) => card.url)).size === cards.length, `[${caseData.key}] URLs deduped`);

      const regrets = first.frames.find((frame) => frame.event === 'regret')?.data?.points || [];
      suite.check(regrets.length >= 3, `[${caseData.key}] 3-4 regret points`, `${regrets.length}`);
      const citationsValid = regrets.every((point) => (point.citations || []).every((n) => n >= 1 && n <= cards.length));
      suite.check(citationsValid, `[${caseData.key}] citations map to real cards`);
      const exitCost = first.frames.find((frame) => frame.event === 'exit_cost')?.data;
      suite.check(Boolean(exitCost?.money && exitCost?.time && exitCost?.effort), `[${caseData.key}] exit cost three fields`, JSON.stringify(exitCost));
      suite.check(first.done?.plan_zhihu_calls === 3 && first.done?.zhihu_calls === 2, `[${caseData.key}] preprobe reuse = 3 planned / 2 new`, JSON.stringify({ plan: first.done?.plan_zhihu_calls, actual: first.done?.zhihu_calls }));
      const stages = first.frames.filter((frame) => frame.event === 'stage').map((frame) => `${frame.data.stage}:${frame.data.status}`);
      suite.check(stages.includes('dataset:done') && stages.includes('zhihu:done') && stages.includes('global:done') && stages.includes('compose:done') && stages.includes('verify:done'), `[${caseData.key}] five stages complete`, stages.join(','));

      // Warm re-query on the same decision must not spend a call.
      const warm = await search(mock.base, clarify.body.decision_id, answers);
      suite.check(warm.done?.cache_hit === true && warm.done?.zhihu_calls === 0, `[${caseData.key}] warm re-query 0 upstream calls`, JSON.stringify(warm.done));
      suite.check(warm.evidence?.cards?.length === 3, `[${caseData.key}] warm cards still exactly 3`);
    }

    // Quota: the two cases consumed the free 2; a new decision must 402 exactly.
    const extraClarify = await json(mock.base, '/api/v1/decisions/clarify', {
      method: 'POST',
      body: { decision_text: '预算 3000 想买相机，值不值？', source: 'manual' },
    });
    const extraSearch = await search(mock.base, extraClarify.body.decision_id, []);
    suite.check(extraSearch.status === 402, 'quota: third free decision returns 402', `${extraSearch.status}`);
    suite.check(
      extraSearch.body?.message === '2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用',
      'quota: exact 402 message',
      extraSearch.body?.message,
    );

    // BYOK on an exhausted quota: header only, no free decrement, never echoed.
    const byokSearch = await search(mock.base, extraClarify.body.decision_id, [], { 'X-DeepSeek-Key': BYOK_SENTINEL });
    suite.check(byokSearch.status === 200, 'byok: succeeds with header after free quota exhausted', `${byokSearch.status}`);
    suite.check(byokSearch.meta?.mode === 'byok', 'byok: meta mode=byok', JSON.stringify(byokSearch.meta));
    suite.check(!byokSearch.frames.some((frame) => JSON.stringify(frame.data || '').includes(BYOK_SENTINEL)), 'byok: sentinel never echoed in SSE');
    const stats = await json(mock.base, '/api/v1/qa/stats');
    suite.check(!JSON.stringify(stats.body.requests).includes(BYOK_SENTINEL), 'byok: sentinel absent from request log path/URL');
    suite.check(stats.body.byok_uses === 1, 'byok: one BYOK use recorded', `${stats.body.byok_uses}`);
    suite.check(stats.body.quota.remaining === 0, 'byok: free quota not decremented', JSON.stringify(stats.body.quota));

    // Cancel latency on a warm stream: abort after headers and verify the mock
    // records the close quickly without extra upstream calls.
    const warmDecision = searchedByKey.gpu.decisionId;
    const before = stats.body.upstream.zhihu_search;
    const controller = new AbortController();
    const started = Date.now();
    let cancelMs = null;
    try {
      const response = await fetch(`${mock.base}/api/v1/decisions/${warmDecision}/search`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'text/event-stream' },
        body: JSON.stringify({ answers: searchedByKey.gpu.answers, include_collections: false }),
        signal: controller.signal,
      });
      const reader = response.body.getReader();
      await reader.read(); // headers/ping
      cancelMs = Date.now() - started;
      controller.abort();
      await reader.read().catch(() => {});
    } catch (error) {
      cancelMs = Date.now() - started;
    }
    await new Promise((resolve) => setTimeout(resolve, 250));
    const afterStats = await json(mock.base, '/api/v1/qa/stats');
    suite.check(cancelMs !== null && cancelMs < 2000, 'cancel: abort accepted quickly', `${cancelMs}ms`);
    suite.check(afterStats.body.upstream.zhihu_search === before, 'cancel: no upstream call added by cancelled warm stream', JSON.stringify({ before, after: afterStats.body.upstream.zhihu_search }));
    suite.check((afterStats.body.cancellations || []).length >= 1, 'cancel: server observed client close', JSON.stringify(afterStats.body.cancellations));

    suite.check(stats.body.upstream.zhihu_search <= 12, 'ledger(mock): <=12 zhihu calls', JSON.stringify(stats.body.upstream));
  } finally {
    await mock.close();
    suite.write('results-mock-api-v03.json');
  }
  if (suite.failed) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error);
  process.exit(2);
});

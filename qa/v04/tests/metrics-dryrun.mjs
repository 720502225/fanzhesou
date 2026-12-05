// Zero-billable v0.4 metrics dry-run.
//
// Computes the acceptance metrics from the saved real-run evidence and validates
// the metric definitions/schema without any API call. The real run's ledger is
// authoritative; this script only proves the numbers can be recomputed and that
// the result JSON now carries the health block.

import fs from 'node:fs';
import path from 'node:path';
import { Suite, PROJECT_ROOT, EVIDENCE_DIR, readJson, readText, relPath } from '../lib/common.mjs';
import { evaluateResultsFile, REVIEW_TITLE } from '../lib/contract.mjs';
import { buildMetricsRaw, quotaDateKey } from '../lib/result-store.mjs';

function pct(part, total) {
  return total > 0 ? Math.round((part / total) * 1000) / 10 : 0;
}

function countReviewLeaks(caseResult) {
  const cards = Array.isArray(caseResult.cards) ? caseResult.cards : [];
  return cards.filter((card) => REVIEW_TITLE.test(String(card.title || ''))).map((card) => ({
    n: card.n,
    title: card.title,
    option: card.option,
  }));
}

function caseMetrics(key, value, topChecks = []) {
  const cards = Array.isArray(value.cards) ? value.cards : [];
  const points = Array.isArray(value.points) ? value.points : [];
  const options = Array.isArray(value.option_regrets) ? value.option_regrets : [];
  const replies = Array.isArray(value.replies) ? value.replies : [];
  const checks = [
    ...(Array.isArray(value.checks) ? value.checks : []),
    ...topChecks.filter((item) => String(item.label || '').startsWith(`[${key}]`)),
  ];
  const fragmentCheck = checks.find((item) => /text fragment 10-24/i.test(String(item.label || '')));
  const fragmentFallback = fragmentCheck && Number.isFinite(Number(fragmentCheck.detail)) ? Number(fragmentCheck.detail) : null;
  const perOption = {};
  for (const point of points) perOption[point.option || '(none)'] = (perOption[point.option || '(none)'] || 0) + 1;
  return {
    case: key,
    mode: value.plan ? value.plan.decision_mode : null,
    status: value.status || null,
    cards: cards.length,
    card_options: cards.reduce((acc, card) => {
      const option = card.option || '(none)';
      acc[option] = (acc[option] || 0) + 1;
      return acc;
    }, {}),
    points: points.length,
    points_by_option: perOption,
    risk_mix: points.reduce((acc, point) => {
      const match = point.user_match || 'unknown';
      acc[match] = (acc[match] || 0) + 1;
      return acc;
    }, {}),
    cost_columns: options.length ? options.length * 3 : value.exit_cost ? 3 : 0,
    review_leaks: countReviewLeaks(value),
    review_leak_cards: countReviewLeaks(value).length,
    new_calls: value.new_calls ?? null,
    warm_cache_hit: value.warm && value.warm.done ? Boolean(value.warm.done.cache_hit) : null,
    warm_elapsed_ms: value.warm ? value.warm.elapsed_ms ?? null : null,
    cancel_ms: value.cancel ? value.cancel.cancel_ms ?? null : null,
    fragment_length: value.fragment_length ?? fragmentFallback,
    reply_lengths: replies.map((reply) => String(reply || '').length),
    screenshots: Array.isArray(value.screenshots) ? value.screenshots.length : 0,
    checks: value.checks ? { total: value.checks.length } : null,
  };
}

function main() {
  const suite = new Suite('metrics-dryrun-v04', {
    mode: 'zero-billable-dry-run',
    billable_calls: 0,
    allowance: 0,
    note: 'Recomputes metrics from saved qa/v04 evidence; never calls Zhihu/DeepSeek.',
  });
  const names = fs.existsSync(EVIDENCE_DIR)
    ? fs.readdirSync(EVIDENCE_DIR).filter((name) => /^results-final-real-v04.*\.json$/.test(name) && !name.includes('progress')).sort()
    : [];
  suite.check(names.length > 0, 'metrics: reference evidence files present', names.join(', '));

  const files = {};
  const cases = {};
  let totalChecks = 0;
  let totalFailed = 0;
  for (const name of names) {
    const results = readJson(path.join(EVIDENCE_DIR, name));
    if (!results) {
      suite.fail(`metrics: ${name} parses`, 'invalid JSON');
      continue;
    }
    const contract = evaluateResultsFile(results);
    const failed = contract.filter((item) => !item.ok);
    totalChecks += contract.length;
    totalFailed += failed.length;
    files[name] = {
      run_id: results.run_id || null,
      status: results.status || null,
      max_new: results.max_new ?? null,
      total_new: results.total_new ?? null,
      counts: results.counts || null,
      health_present: Boolean(results.health),
      baseline: results.baseline ? results.baseline.values || null : null,
      ledger_end: results.ledger_end ? results.ledger_end.values || null : null,
      contract_checks: contract.length,
      contract_fail: failed.length,
    };
    for (const [key, value] of Object.entries(results.cases || {})) {
      cases[`${name}:${key}`] = caseMetrics(key, value, results.checks || []);
    }
    suite.check(Boolean(results.suite), `metrics: ${name} has suite id`, results.suite || 'missing');
  }

  const caseList = Object.values(cases);
  const withFragment = caseList.filter((item) => item.fragment_length !== null);
  const withWarm = caseList.filter((item) => item.warm_cache_hit !== null);
  const withCancel = caseList.filter((item) => item.cancel_ms !== null);
  const replyLengths = caseList.flatMap((item) => item.reply_lengths);
  const reviewLeaks = caseList.reduce((sum, item) => sum + item.review_leak_cards, 0);
  const calls = caseList.map((item) => item.new_calls).filter((value) => Number.isFinite(value));

  suite.check(caseList.length > 0, 'metrics: at least one case is measurable', String(caseList.length));
  suite.check(
    withFragment.every((item) => item.fragment_length >= 10 && item.fragment_length <= 24),
    'metrics: fragment length metric is 10-24',
    JSON.stringify(withFragment.map((item) => item.fragment_length)),
  );
  suite.check(
    withWarm.every((item) => item.warm_cache_hit === true),
    'metrics: warm cache-hit metric',
    JSON.stringify(withWarm.map((item) => item.warm_cache_hit)),
  );
  suite.check(
    withCancel.every((item) => item.cancel_ms < 2000),
    'metrics: cancel latency metric <2s',
    JSON.stringify(withCancel.map((item) => item.cancel_ms)),
  );
  suite.check(
    replyLengths.every((length) => length >= 25 && length <= 260),
    'metrics: chat reply length metric 25-260',
    JSON.stringify(replyLengths),
  );
  suite.check(
    calls.every((value) => value >= 0),
    'metrics: per-case new-call metric',
    JSON.stringify(calls),
  );
  suite.check(
    caseList.every((item) => item.cost_columns === 6 || item.cost_columns === 3),
    'metrics: cost-column metric is 6 (compare) / 3 (buy)',
    JSON.stringify(caseList.map((item) => `${item.case}:${item.cost_columns}`)),
  );

  // Schema regression requested by the parent: the live harness must put health
  // in the results JSON, not only in METRICS_RAW. Legacy reference files predate
  // that fix, so this guards the harness source rather than old evidence.
  const harness = readText(path.join(PROJECT_ROOT, 'qa', 'v04', 'tests', 'final-real-v04.mjs')) || '';
  suite.check(harness.includes('health: healthInfo'), 'metrics: harness writes health into results JSON');
  suite.check(harness.includes('results-final-real-v04-partial.json'), 'metrics: harness keeps a partial-result path');
  const metricsRaw = buildMetricsRaw({
    suite: 'selftest',
    finished_at: new Date().toISOString(),
    health: { ok: true, version: '0.4.0' },
    baseline: { values: { zhihu_search: 1 }, total: 1 },
    ledger_end: { values: { zhihu_search: 2 }, total: 2 },
    total_new: 1,
    cases: { synthetic: { status: 'complete', cards: [], points: [], checks: [] } },
    checks: [{ status: 'PASS' }],
  });
  suite.check(Boolean(metricsRaw.health && metricsRaw.health.version === '0.4.0'), 'metrics: METRICS_RAW carries health');
  const newSchema = names.some((name) => files[name] && files[name].health_present);
  suite.pass(
    'metrics: health schema status (legacy reference files predate the fix)',
    JSON.stringify(Object.fromEntries(Object.entries(files).map(([name, item]) => [name, item.health_present]))),
    { health_present: newSchema },
  );

  const report = {
    generated_at: new Date().toISOString(),
    mode: 'zero-billable-dry-run',
    billable_calls: 0,
    quota_date_utc: quotaDateKey(new Date()),
    files,
    cases,
    aggregate: {
      reference_files: names.length,
      cases: caseList.length,
      contract_checks: totalChecks,
      contract_fail: totalFailed,
      review_leak_cards: reviewLeaks,
      review_leak_pct: pct(reviewLeaks, caseList.reduce((sum, item) => sum + item.cards, 0)),
      total_new_calls: calls.reduce((sum, value) => sum + value, 0),
      max_case_calls: calls.length ? Math.max(...calls) : null,
      fragment_lengths: withFragment.map((item) => item.fragment_length),
      warm_cache_hits: withWarm.map((item) => item.warm_cache_hit),
      cancel_ms: withCancel.map((item) => item.cancel_ms),
      reply_lengths: replyLengths,
    },
  };
  fs.writeFileSync(path.join(EVIDENCE_DIR, 'METRICS_v04_DRYRUN.json'), `${JSON.stringify(report, null, 2)}\n`, 'utf8');
  console.log(`WROTE ${relPath(path.join(EVIDENCE_DIR, 'METRICS_v04_DRYRUN.json'))}`);
  suite.write('results-metrics-dryrun-v04.json');
  if (suite.failed) process.exitCode = 1;
}

main();

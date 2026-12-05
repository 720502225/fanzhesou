// v0.4 result persistence helpers.
//
// The real acceptance harness must never lose the checks that already ran when a
// later browser step throws. These helpers keep writes atomic and make the
// partial-result contract testable without touching a browser or any API.

import fs from 'node:fs';
import path from 'node:path';

/** UTC quota day used by Redis keys (`zp:quota:<YYYY-MM-DD>:<channel>`). */
export function quotaDateKey(healthTime) {
  const source = healthTime === undefined || healthTime === null || healthTime === '' ? new Date() : new Date(healthTime);
  const date = Number.isNaN(source.getTime()) ? new Date() : source;
  return date.toISOString().slice(0, 10);
}

export function ledgerDelta(before, after) {
  const beforeValues = (before && before.values) || {};
  const afterValues = (after && after.values) || {};
  const delta = {};
  let total = 0;
  for (const key of Object.keys(afterValues)) {
    delta[key] = (Number(afterValues[key]) || 0) - (Number(beforeValues[key]) || 0);
    total += delta[key];
  }
  return { delta, total };
}

export function computeCounts(checks = []) {
  const counts = { total: checks.length, pass: 0, fail: 0 };
  for (const item of checks) {
    if (item && item.status === 'PASS') counts.pass += 1;
    else counts.fail += 1;
  }
  return counts;
}

/** Compact, metrics-friendly projection of one case (never secrets). */
export function summarizeCase(result) {
  if (!result || typeof result !== 'object') return null;
  const cards = Array.isArray(result.cards) ? result.cards : [];
  const points = Array.isArray(result.points) ? result.points : [];
  const optionRegrets = Array.isArray(result.option_regrets) ? result.option_regrets : [];
  return {
    status: result.status || 'unknown',
    phase: result.phase || null,
    error: result.error ? { phase: result.error.phase || null, message: String(result.error.message || result.error) } : null,
    decision_id: result.decision_id || null,
    mode: result.plan ? result.plan.decision_mode : null,
    cards: cards.length,
    card_options: cards.reduce((acc, card) => {
      const key = card.option || '(none)';
      acc[key] = (acc[key] || 0) + 1;
      return acc;
    }, {}),
    points: points.length,
    points_by_option: points.reduce((acc, point) => {
      const key = point.option || '(none)';
      acc[key] = (acc[key] || 0) + 1;
      return acc;
    }, {}),
    risk_mix: points.reduce((acc, point) => {
      const key = point.user_match || 'unknown';
      acc[key] = (acc[key] || 0) + 1;
      return acc;
    }, {}),
    option_cost_columns: optionRegrets.map((item) => {
      const cost = item.regret_cost || {};
      return {
        option: item.option ? item.option.label : '',
        money: Boolean(cost.money),
        time: Boolean(cost.time),
        effort: Boolean(cost.effort),
        sourced: ['money', 'time', 'effort'].filter((kind) => {
          const evidence = cost[`${kind}_evidence`];
          return Boolean(evidence && Array.isArray(evidence.evidence_ids) && evidence.evidence_ids.length);
        }),
      };
    }),
    cost_columns: optionRegrets.length
      ? optionRegrets.length * 3
      : ['money', 'time', 'effort'].filter((kind) => String((result.exit_cost || {})[kind] || '').trim()).length,
    new_calls: result.new_calls ?? null,
    warm_cache_hit: result.warm && result.warm.done ? result.warm.done.cache_hit ?? null : null,
    cancel_ms: result.cancel ? result.cancel.cancel_ms ?? null : null,
    fragment_length: result.fragment_length ?? null,
    chat_rounds: Array.isArray(result.replies) ? result.replies.length : 0,
    screenshots: Array.isArray(result.screenshots) ? result.screenshots.length : 0,
    checks: computeCounts(Array.isArray(result.checks) ? result.checks : []),
  };
}

export function buildMetricsRaw(results) {
  const cases = {};
  for (const [key, value] of Object.entries((results && results.cases) || {})) {
    cases[key] = summarizeCase(value);
  }
  return {
    generated_at: (results && results.finished_at) || new Date().toISOString(),
    run_id: results ? results.run_id || null : null,
    status: results ? results.status || null : null,
    suite: results ? results.suite || null : null,
    health: results ? results.health || null : null,
    baseline: results && results.baseline ? results.baseline.values || null : null,
    ledger_end: results && results.ledger_end ? results.ledger_end.values || null : null,
    total_new: results ? results.total_new ?? null : null,
    counts: results ? results.counts || computeCounts(results.checks || []) : null,
    cases,
  };
}

export function atomicWriteJson(file, value) {
  const dir = path.dirname(file);
  fs.mkdirSync(dir, { recursive: true });
  const tmp = `${file}.${process.pid}.${Date.now()}.tmp`;
  fs.writeFileSync(tmp, `${JSON.stringify(value, null, 2)}\n`, 'utf8');
  fs.renameSync(tmp, file);
  return file;
}

export function writeJsonPair(baseFile, value) {
  atomicWriteJson(baseFile, value);
  const ext = path.extname(baseFile);
  const partial = `${baseFile.slice(0, baseFile.length - ext.length)}-partial${ext}`;
  atomicWriteJson(partial, value);
  return { final: baseFile, partial };
}

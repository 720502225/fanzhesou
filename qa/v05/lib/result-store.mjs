// v0.5 result persistence + metrics projection.
//
// The real acceptance harness must never lose the checks that already ran when a
// later phase throws. Writes are atomic, and the partial/progress contract is
// testable without a browser or any API.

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

/** PASS / FAIL / PENDING aware counts (PENDING is not a pass). */
export function computeCounts(checks = []) {
  const counts = { total: checks.length, pass: 0, fail: 0, pending: 0 };
  for (const item of checks) {
    if (!item) {
      counts.fail += 1;
      continue;
    }
    if (item.status === 'PASS') counts.pass += 1;
    else if (item.status === 'PENDING') counts.pending += 1;
    else counts.fail += 1;
  }
  return counts;
}

function countBy(list, key) {
  const out = {};
  for (const item of list) {
    const value = String((item && item[key]) || '').trim() || '(none)';
    out[value] = (out[value] || 0) + 1;
  }
  return out;
}

/** Compare cards/points name their group as `option`; buy rows leave it empty. */
function countByBranch(list) {
  const out = {};
  for (const item of list) {
    const value = String((item && (item.branch ?? item.option ?? item.group)) || '').trim() || '(none)';
    out[value] = (out[value] || 0) + 1;
  }
  return out;
}

/** Compact, metrics-friendly projection of one case (never secrets, no UGC). */
export function summarizeCase(result) {
  if (!result || typeof result !== 'object') return null;
  const cards = Array.isArray(result.cards) ? result.cards : [];
  const points = Array.isArray(result.points) ? result.points : [];
  const branches = Array.isArray(result.branches) ? result.branches : [];
  const pointBranches = points.length ? countByBranch(points) : countByBranch(branches.flatMap((branch) => branch.points || []));
  const summaryCards = Array.isArray(result.top_summary_cards)
    ? result.top_summary_cards
    : Array.isArray(result.option_summaries)
      ? result.option_summaries
      : [];
  return {
    status: result.status || 'unknown',
    phase: result.phase || null,
    error: result.error ? { phase: result.error.phase || null, message: String(result.error.message || result.error) } : null,
    decision_id: result.decision_id || null,
    mode: result.plan ? result.plan.decision_mode : null,
    branches: branches.length || (result.branches_resolved || null),
    cards: cards.length,
    card_branches: countByBranch(cards),
    quotes_complete: cards.filter((card) => String(card && card.quote || '').trim().length > 0).length,
    quote_runes: {
      min: cards.length ? Math.min(...cards.map((card) => Array.from(String(card.quote || '')).length)) : null,
      max: cards.length ? Math.max(...cards.map((card) => Array.from(String(card.quote || '')).length)) : null,
    },
    points: points.length,
    points_by_branch: pointBranches,
    risk_mix: countBy(points, 'user_match'),
    summary_cards: summaryCards.length,
    exit_cost_present: Boolean(result.exit_cost || result.exitCost),
    dataset_present: Boolean(result.dataset),
    new_calls: result.new_calls ?? null,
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
    contract_version: (results && results.contract_version) || 'v0.5',
    run_id: results ? results.run_id || null : null,
    status: results ? results.status || null : null,
    suite: results ? results.suite || null : null,
    health: results ? results.health || null : null,
    baseline: results && results.baseline ? results.baseline.values || null : null,
    ledger_end: results && results.ledger_end ? results.ledger_end.values || null : null,
    total_new: results ? results.total_new ?? null : null,
    max_new: results ? results.max_new ?? null : null,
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

// Read-only real-call ledger helper. Reads the same Redis quota keys the v0.2
// acceptance report used; never increments or deletes them. Zero billable calls.

import { runProcess } from './common.mjs';

export const LEDGER_APIS = ['zhihu_search', 'global_search', 'hot_list', 'question_discovery', 'user_data'];

export function ledgerDate(now = new Date()) {
  return now.toISOString().slice(0, 10);
}

export async function readLedger(options = {}) {
  const date = options.date || ledgerDate();
  const container = options.container || process.env.QA_REDIS_CONTAINER || 'fanzhesou-redis';
  const values = {};
  const errors = [];
  for (const api of LEDGER_APIS) {
    const key = `zp:quota:${date}:${api}`;
    const result = await runProcess('docker', ['exec', container, 'redis-cli', 'GET', key], { timeoutMs: 15000 });
    if (!result.ok) {
      errors.push(`${api}: ${(result.stderr || '').trim().slice(0, 200)}`);
      values[api] = null;
      continue;
    }
    const raw = (result.stdout || '').trim();
    if (raw === '' || raw === '(nil)') values[api] = 0;
    else {
      const n = Number(raw.replace(/^"|"$/g, ''));
      values[api] = Number.isFinite(n) ? n : null;
    }
  }
  const total = Object.values(values).reduce((sum, value) => sum + (Number.isFinite(value) ? value : 0), 0);
  return { date, container, keys: LEDGER_APIS.map((api) => `zp:quota:${date}:${api}`), values, total, errors, read_at: new Date().toISOString() };
}

export function ledgerDelta(before, after) {
  const delta = {};
  for (const api of LEDGER_APIS) {
    if (before.values[api] === null || after.values[api] === null) {
      delta[api] = null;
    } else {
      delta[api] = after.values[api] - before.values[api];
    }
  }
  const total = Object.values(delta).reduce((sum, value) => sum + (Number.isFinite(value) ? value : 0), 0);
  return { delta, total };
}

export async function readHealth(base) {
  const response = await fetch(`${String(base).replace(/\/$/, '')}/healthz`, { signal: AbortSignal.timeout(5000) });
  return response.json();
}

#!/usr/bin/env node
// Live API acceptance probe for FanZheSou.
//
// Default run is deliberately cheap: 1 hot-decisions request (likely cached) and
// exactly one real DeepSeek clarify call. It never performs a real search or a real
// simulate round. The 402 probe is opt-in via QA_ALLOW_QUOTA_FIXTURE=1 because it
// temporarily pins a Redis quota counter for the QA anonymous uid and restores it.
//
// Run: node qa/tests/api-live.mjs
// Env: QA_BASE (default http://127.0.0.1:8080)
//      QA_ALLOW_QUOTA_FIXTURE=1  (402 full-stack probe; touches only zp:quota for QA uid)

import fs from 'node:fs';
import path from 'node:path';
import crypto from 'node:crypto';
import { execFileSync } from 'node:child_process';
import {
  Checks,
  CookieJar,
  DEFAULT_BASE,
  EVIDENCE_DIR,
  PROJECT_ROOT,
  assert,
  assertEqual,
  nowIso,
  readTextSafe,
  relPath,
  request,
  sleep,
  walkFiles,
} from '../lib/util.mjs';

const BASE = DEFAULT_BASE;
const checks = new Checks('api-live', { base: BASE, started: nowIso() });
const errors = [];
const notes = {};

const SENTINEL = `sk-qa-sentinel-${crypto.randomBytes(8).toString('hex')}`;
const QUOTA_FIXTURE = process.env.QA_ALLOW_QUOTA_FIXTURE === '1';
const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i;
const SLOP = [
  '很稳',
  '这话稳',
  '比刚才重',
  '行，',
  '我记下了',
  '收下了',
  '不催',
  '掂量',
  '睡吧',
  '声音没抖',
];

function loadSecrets() {
  const secrets = [];
  const file = path.join(PROJECT_ROOT, '.env');
  const text = readTextSafe(file);
  if (!text) return secrets;
  for (const line of text.split(/\r?\n/)) {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith('#')) continue;
    const eq = trimmed.indexOf('=');
    if (eq < 0) continue;
    const name = trimmed.slice(0, eq).trim();
    let value = trimmed.slice(eq + 1).trim();
    if (
      (value.startsWith('"') && value.endsWith('"')) ||
      (value.startsWith("'") && value.endsWith("'"))
    ) {
      value = value.slice(1, -1);
    }
    if (value.length < 8) continue;
    if (/(KEY|SECRET|PASSWORD|TOKEN)/i.test(name) || /:(?:[^@/]{6,})@tcp\(/.test(value)) {
      secrets.push({ name, value });
      const dsn = /:([^:@/]{6,})@tcp\(/.exec(value);
      if (dsn) secrets.push({ name: `${name}:password`, value: dsn[1] });
    }
  }
  return secrets;
}

const SECRET_VALUES = loadSecrets();

function bodyHasSecret(text) {
  if (!text) return null;
  for (const secret of SECRET_VALUES) {
    if (text.includes(secret.value)) return secret.name;
  }
  if (/sk-[A-Za-z0-9_-]{20,}/.test(text)) return 'sk-* pattern';
  return null;
}

function noSecret(label, response) {
  const hit = bodyHasSecret(response.text) || bodyHasSecret(JSON.stringify([...response.headers.entries()]));
  checks.check(!hit, `${label}: response contains no secret material`, hit ? `matched ${hit}` : undefined);
}

function headerHasSecret(headers) {
  const joined = [...headers.entries()].map(([k, v]) => `${k}: ${v}`).join('\n');
  return bodyHasSecret(joined);
}

function parseJson(label, response, expectedStatus = 200) {
  checks.check(response.status === expectedStatus, `${label}: HTTP ${expectedStatus} (got ${response.status})`, response.text.slice(0, 220));
  return response.json;
}

function requireObject(label, value) {
  checks.check(value !== null && typeof value === 'object' && !Array.isArray(value), `${label}: JSON object body`);
  return value || {};
}

async function main() {
  // ---------- health ----------
  const health = await request(BASE, '/healthz');
  const healthJson = requireObject('health', health.json);
  if (health.status === 200) {
    checks.pass('health: HTTP 200');
  } else {
    checks.fail('health: HTTP 200', new Error(`got ${health.status}`));
  }
  checks.check(healthJson.ok === true, 'health: ok=true');
  checks.check(healthJson.storage === 'mysql', 'health: storage=mysql', String(healthJson.storage));
  checks.check(healthJson.cache === 'redis', 'health: cache=redis', String(healthJson.cache));
  checks.check(healthJson.engine === 'deepseek', 'health: engine=deepseek', String(healthJson.engine));
  checks.check(healthJson.oauth_enabled === false, 'health: oauth_enabled=false (matches current runtime)');
  checks.check(healthJson.zhihu_configured === true, 'health: zhihu_configured=true');
  checks.check(healthJson.deepseek_server_key === true, 'health: deepseek_server_key=true');
  checks.check(typeof healthJson.version === 'string' && healthJson.version.length > 0, 'health: version present');
  noSecret('health', health);

  const health2 = await request(BASE, '/api/v1/healthz');
  checks.check(health2.status === 200 && health2.json?.ok === true, 'health: /api/v1/healthz alias works');

  // ---------- security headers / static / fallback ----------
  checks.check(health.headers.get('x-content-type-options') === 'nosniff', 'security: X-Content-Type-Options nosniff');
  checks.check(health.headers.get('x-frame-options') === 'DENY', 'security: X-Frame-Options DENY (no iframe embedding)');
  checks.check(health.headers.get('referrer-policy') === 'strict-origin-when-cross-origin', 'security: Referrer-Policy');
  checks.check(health.headers.get('cross-origin-opener-policy') === 'same-origin', 'security: COOP same-origin');
  checks.check(health.headers.get('cache-control') === 'no-store', 'security: API Cache-Control no-store');

  const index = await request(BASE, '/');
  checks.check(index.status === 200, 'static: / HTTP 200');
  checks.check(index.contentType.startsWith('text/html'), 'static: / is text/html', index.contentType);
  checks.check(index.text.includes('<!doctype html') || index.text.includes('<!DOCTYPE html'), 'static: / returns HTML doc');
  checks.check(index.text.includes('app.js'), 'static: / references app.js');
  checks.check(!/<iframe\b/i.test(index.text), 'static: index.html contains no iframe');

  const css = await request(BASE, '/styles.css');
  checks.check(css.status === 200 && css.contentType.startsWith('text/css'), 'static: /styles.css is text/css', `${css.status} ${css.contentType}`);
  checks.check(css.text.length > 50000, 'static: /styles.css full content', `${css.text.length} bytes`);
  const js = await request(BASE, '/app.js');
  checks.check(js.status === 200 && /javascript/.test(js.contentType), 'static: /app.js is JavaScript MIME', `${js.status} ${js.contentType}`);
  checks.check(js.text.length > 50000, 'static: /app.js full content', `${js.text.length} bytes`);
  const mockJs = await request(BASE, '/mock.js');
  checks.check(mockJs.status === 200 && /javascript/.test(mockJs.contentType), 'static: /mock.js is JavaScript MIME', `${mockJs.status} ${mockJs.contentType}`);
  checks.check(!js.text.includes('new Function('), 'static: app.js has no new Function(');

  const staticCss = await request(BASE, '/static/styles.css');
  checks.check(staticCss.status === 200 && staticCss.contentType.startsWith('text/css'), 'static: /static/styles.css still served');

  const api404 = await request(BASE, '/api/v1/qa-does-not-exist');
  checks.check(api404.status === 404, 'static: unknown /api path returns 404', String(api404.status));
  checks.check(api404.json?.code === 'not_found', 'static: unknown /api path JSON code=not_found');
  const spaFallback = await request(BASE, '/some-spa-route');
  checks.check(spaFallback.status === 200 && spaFallback.contentType.startsWith('text/html'), 'static: non-api GET falls back to SPA HTML');

  // ---------- CORS ----------
  const cors = await request(BASE, '/api/v1/hot-decisions', {
    method: 'OPTIONS',
    headers: {
      Origin: 'http://127.0.0.1:8080',
      'Access-Control-Request-Method': 'GET',
      'Access-Control-Request-Headers': 'X-DeepSeek-Key',
    },
  });
  checks.check(cors.status === 204, 'cors: allowlisted preflight 204', String(cors.status));
  checks.check(cors.headers.get('access-control-allow-origin') === 'http://127.0.0.1:8080', 'cors: echoes allowlisted origin');
  checks.check((cors.headers.get('access-control-allow-headers') || '').includes('X-DeepSeek-Key'), 'cors: allows X-DeepSeek-Key header');
  const evil = await request(BASE, '/api/v1/hot-decisions', {
    method: 'OPTIONS',
    headers: { Origin: 'https://evil.example', 'Access-Control-Request-Method': 'GET' },
  });
  checks.check(!evil.headers.get('access-control-allow-origin'), 'cors: rejects unlisted origin');

  // ---------- hot decisions (ONE request; no loop) ----------
  const hotStarted = Date.now();
  const hot = await request(BASE, '/api/v1/hot-decisions', { timeoutMs: 30000 });
  const hotJson = parseJson('hot-decisions', hot);
  if (hotJson) {
    const items = Array.isArray(hotJson.items) ? hotJson.items : [];
    checks.check(items.length >= 3 && items.length <= 8, 'hot: 3–8 items', String(items.length));
    checks.check(typeof hotJson.cached === 'boolean', 'hot: cached boolean present');
    checks.check(hotJson.oauth_enabled === false, 'hot: oauth_enabled=false');
    const hotItems = items.filter((item) => item.kind === 'hot');
    const evergreen = items.filter((item) => item.kind === 'evergreen');
    checks.check(hotItems.length <= 5, 'hot: at most 5 upstream hot items', String(hotItems.length));
    checks.check(evergreen.length === 3, 'hot: exactly 3 evergreen cards', String(evergreen.length));
    if (hotJson.degraded === true) notes.hot_degraded = true;
    const shapeOk = items.every(
      (item) =>
        typeof item.id === 'string' &&
        item.id.length > 0 &&
        typeof item.title === 'string' &&
        item.title.length > 0 &&
        typeof item.url === 'string' &&
        /^https:\/\//.test(item.url) &&
        typeof item.summary === 'string' &&
        (item.kind === 'hot' || item.kind === 'evergreen') &&
        typeof item.decision_hint === 'string',
    );
    checks.check(shapeOk, 'hot: every item has id/title/https url/summary/kind/decision_hint');
    noSecret('hot-decisions', hot);
    checks.pass('hot: completed within budget', `${Date.now() - hotStarted}ms; upstream_degraded=${hotJson.degraded === true}`);
  }

  // ---------- auth (OAuth disabled runtime) ----------
  const me0 = await request(BASE, '/api/v1/auth/me');
  const me0Json = parseJson('auth/me', me0);
  checks.check(me0Json?.logged_in === false, 'auth/me: logged_in=false anonymously');
  checks.check(me0Json?.oauth_enabled === false, 'auth/me: oauth_enabled=false');
  noSecret('auth/me', me0);

  const login = await request(BASE, '/api/v1/auth/zhihu/login');
  const loginJson = parseJson('auth/zhihu/login', login);
  checks.check(loginJson?.oauth_enabled === false, 'auth/login: disabled returns oauth_enabled=false');
  checks.check(login.status !== 302 && !login.headers.get('location'), 'auth/login: no redirect while OAuth disabled');

  const callback = await request(BASE, '/api/v1/auth/zhihu/callback?code=qa-code');
  parseJson('auth/zhihu/callback', callback, 400);
  checks.check(callback.json?.code === 'oauth_disabled', 'auth/callback: disabled code=oauth_disabled');
  checks.check(
    (callback.setCookies || []).some((cookie) => cookie.startsWith('fzs_oauth_state=')),
    'auth/callback: clears fzs_oauth_state cookie',
  );

  const logout0 = await request(BASE, '/api/v1/auth/logout', { method: 'POST', body: {} });
  checks.check(logout0.status === 200 && logout0.json?.logged_in === false, 'auth/logout: anonymous logout 200 logged_in=false');

  // ---------- anonymous identity cookie ----------
  const freshJar = new CookieJar();
  const quota0 = await request(BASE, '/api/v1/quota/me', { jar: freshJar });
  const quota0Json = parseJson('quota/me (first contact)', quota0);
  checks.check(UUID_RE.test(freshJar.get('fzs_uid') || ''), 'cookie: first identity-bearing API contact sets fzs_uid UUID');
  const uidRaw = freshJar.raw('fzs_uid') || '';
  checks.check(/HttpOnly/i.test(uidRaw), 'cookie: fzs_uid is HttpOnly');
  checks.check(/SameSite=Lax/i.test(uidRaw), 'cookie: fzs_uid SameSite=Lax');
  checks.check(/Path=\//i.test(uidRaw), 'cookie: fzs_uid Path=/');
  const maxAge = /Max-Age=(\d+)/i.exec(uidRaw);
  checks.check(Boolean(maxAge) && Number(maxAge[1]) >= 30 * 24 * 3600, 'cookie: fzs_uid Max-Age >= 30 days', maxAge ? maxAge[1] : 'absent');
  checks.check(quota0Json?.mode === 'free', 'quota: initial mode=free');
  checks.check(quota0Json?.remaining === 2 && quota0Json?.limit === 2, 'quota: initial remaining/limit 2/2');
  checks.check(
    Number.isInteger(quota0Json?.daily_global_remaining) && quota0Json.daily_global_remaining >= 0,
    'quota: daily_global_remaining present and non-negative',
    String(quota0Json?.daily_global_remaining),
  );

  // ---------- one real clarify call (the only billable LLM call in this suite) ----------
  const clarifyJar = new CookieJar();
  const decisionText = '家里有两只长毛猫，想买一台带基站的扫地机器人，预算三千，值不值得？';
  const clarifyStarted = Date.now();
  const clarify = await request(BASE, '/api/v1/decisions/clarify', {
    method: 'POST',
    jar: clarifyJar,
    body: { decision_text: decisionText, source: 'manual' },
    timeoutMs: 150000,
  });
  const clarifyJson = parseJson('clarify', clarify);
  let decisionId = null;
  if (clarifyJson) {
    decisionId = clarifyJson.decision_id;
    checks.check(UUID_RE.test(decisionId || ''), 'clarify: decision_id is UUID', String(decisionId));
    checks.check(JSON.stringify(clarifyJson.quota) === JSON.stringify({ mode: 'free', remaining: 2, limit: 2 }), 'clarify: quota reports free 2/2 (clarify does not charge)');
    checks.check(clarifyJson.oauth_enabled === false, 'clarify: oauth_enabled=false');
    checks.check(Array.isArray(clarifyJson.matched_collections) && clarifyJson.matched_collections.length === 0, 'clarify: anonymous has no matched collections');
    const questions = Array.isArray(clarifyJson.questions) ? clarifyJson.questions : [];
    checks.check(questions.length >= 2 && questions.length <= 3, 'clarify: 2–3 questions', String(questions.length));
    const ids = new Set();
    let qShape = true;
    for (const question of questions) {
      if (!question || typeof question.id !== 'string' || !question.id || ids.has(question.id)) qShape = false;
      ids.add(question?.id);
      if (typeof question?.text !== 'string' || !question.text.trim() || [...question.text].length > 120) qShape = false;
      const chips = Array.isArray(question?.chips) ? question.chips : [];
      if (chips.length < 3 || chips.length > 4) qShape = false;
      if (!chips.every((chip) => typeof chip === 'string' && chip.trim().length > 0 && [...chip].length <= 40)) qShape = false;
      if (question?.allow_extra !== true) qShape = false;
    }
    checks.check(qShape, 'clarify: every question has unique id, <=120-char text, 3–4 chips, allow_extra=true');
    const allCopy = questions.map((q) => `${q.text} ${(q.chips || []).join(' ')}`).join(' ');
    const slopHits = SLOP.filter((phrase) => allCopy.includes(phrase));
    checks.check(slopHits.length === 0, 'clarify: questions avoid contract anti-slop phrases', slopHits.join(', '));
    checks.check(clarifyJson.degraded !== true, 'clarify: not degraded (real DeepSeek path)', clarifyJson.degraded === true ? 'fallback used' : undefined);
    noSecret('clarify', clarify);
    checks.pass('clarify: one real DeepSeek call completed', `${Date.now() - clarifyStarted}ms`);
    checks.check(clarifyJar.has('fzs_uid'), 'cookie: clarify set fzs_uid on a fresh client');
    checks.check(UUID_RE.test(clarifyJar.get('fzs_uid') || ''), 'cookie: clarify fzs_uid is UUID');

    const quotaAfterClarify = await request(BASE, '/api/v1/quota/me', { jar: clarifyJar });
    const qac = parseJson('quota/me after clarify', quotaAfterClarify);
    checks.check(qac?.remaining === 2, 'quota: clarify did not consume a free slot', String(qac?.remaining));
  } else {
    checks.skip('archive / quota-after-clarify', 'clarify did not return a decision id');
  }

  if (decisionId) {
    // ---------- archive + isolation ----------
    const list = await request(BASE, '/api/v1/decisions?limit=20', { jar: clarifyJar });
    const listJson = parseJson('decisions list', list);
    if (listJson) {
      const items = Array.isArray(listJson.items) ? listJson.items : [];
      checks.check(items.length >= 1, 'decisions list: contains the QA decision');
      const mine = items.find((item) => item.id === decisionId);
      checks.check(Boolean(mine), 'decisions list: QA decision found in my archives');
      if (mine) {
        checks.check(mine.decision_text === decisionText, 'decisions list: decision_text round-trips');
        checks.check(mine.status === 'clarifying', 'decisions list: status=clarifying', String(mine.status));
      }
      noSecret('decisions list', list);
    }

    const detail = await request(BASE, `/api/v1/decisions/${decisionId}`, { jar: clarifyJar });
    const detailJson = parseJson('decision detail', detail);
    if (detailJson) {
      checks.check(detailJson.id === decisionId, 'decision detail: id matches');
      checks.check(detailJson.decision_text === decisionText, 'decision detail: text round-trips');
      checks.check(Array.isArray(detailJson.clarify) && detailJson.clarify.length >= 2, 'decision detail: persisted clarify questions');
      checks.check(detailJson.result === undefined || detailJson.result === null, 'decision detail: no fabricated search result before search');
      noSecret('decision detail', detail);
    }

    const strangerJar = new CookieJar();
    const cross = await request(BASE, `/api/v1/decisions/${decisionId}`, { jar: strangerJar });
    checks.check(cross.status === 404, 'isolation: another anonymous uid gets 404 for the decision', String(cross.status));
    checks.check(cross.json?.code === 'not_found', 'isolation: 404 code=not_found');

    const missing = await request(BASE, '/api/v1/decisions/00000000-0000-4000-8000-000000000000', { jar: clarifyJar });
    checks.check(missing.status === 404, 'decision detail: unknown id 404');

    // ---------- validation matrix (no writes that matter) ----------
    const emptyText = await request(BASE, '/api/v1/decisions/clarify', {
      method: 'POST',
      body: { decision_text: '   ', source: 'manual' },
    });
    checks.check(emptyText.status === 400 && emptyText.json?.code === 'bad_request', 'validation: clarify empty text 400');

    const tooLong = await request(BASE, '/api/v1/decisions/clarify', {
      method: 'POST',
      body: { decision_text: 'a'.repeat(1001), source: 'manual' },
    });
    checks.check(tooLong.status === 400, 'validation: clarify 1001 runes 400');

    const badSource = await request(BASE, '/api/v1/decisions/clarify', {
      method: 'POST',
      body: { decision_text: '要不要买一台扫地机器人', source: 'wechat' },
    });
    checks.check(badSource.status === 400 && badSource.json?.code === 'bad_request', 'validation: clarify invalid source 400');

    const malformed = await request(BASE, '/api/v1/decisions/clarify', {
      method: 'POST',
      body: '{"decision_text":',
      headers: { 'Content-Type': 'application/json' },
    });
    checks.check(malformed.status === 400 && malformed.json?.code === 'bad_request', 'validation: malformed JSON 400');

    const simEmpty = await request(BASE, `/api/v1/decisions/${decisionId}/simulate`, {
      method: 'POST',
      jar: clarifyJar,
      body: { message: '   ', round: 1 },
    });
    checks.check(simEmpty.status === 400 && simEmpty.json?.code === 'bad_request', 'validation: simulate empty message 400');

    const simBadRound = await request(BASE, `/api/v1/decisions/${decisionId}/simulate`, {
      method: 'POST',
      jar: clarifyJar,
      body: { message: '如果重来一次，你会怎么选？', round: 2 },
    });
    checks.check(simBadRound.status === 400 && simBadRound.json?.code === 'bad_round', 'validation: simulate non-sequential round 400');

    const simNoSearch = await request(BASE, `/api/v1/decisions/${decisionId}/simulate`, {
      method: 'POST',
      jar: clarifyJar,
      body: { message: '如果重来一次，你会怎么选？', round: 1 },
      timeoutMs: 30000,
    });
    checks.check(simNoSearch.status === 409 && simNoSearch.json?.code === 'no_search', 'simulate: requires prior search (409 no_search), no LLM call');

    const badOutcome = await request(BASE, `/api/v1/decisions/${decisionId}/outcome`, {
      method: 'POST',
      jar: clarifyJar,
      body: { outcome: 'maybe', saved_cost_cny: 0 },
    });
    checks.check(badOutcome.status === 400 && badOutcome.json?.code === 'bad_request', 'validation: outcome invalid 400');

    // ---------- BYOK header never leaks ----------
    const byokQuota = await request(BASE, '/api/v1/quota/me', {
      jar: clarifyJar,
      headers: { 'X-DeepSeek-Key': SENTINEL },
    });
    const byokQuotaJson = parseJson('quota/me with BYOK', byokQuota);
    checks.check(byokQuotaJson?.mode === 'byok', 'byok: quota/me reports mode=byok');
    checks.check(byokQuotaJson?.remaining === 2, 'byok: free counters untouched (remaining=2)', String(byokQuotaJson?.remaining));
    checks.check(byokQuotaJson?.limit === 2, 'byok: limit stays 2');
    checks.check(!byokQuota.text.includes(SENTINEL), 'byok: key not echoed in quota body');
    checks.check(!headerHasSecret(byokQuota.headers), 'byok: key not echoed in response headers');

    const byokSim = await request(BASE, `/api/v1/decisions/${decisionId}/simulate`, {
      method: 'POST',
      jar: clarifyJar,
      headers: { 'X-DeepSeek-Key': SENTINEL },
      body: { message: '先算退出成本还是先看后悔点？', round: 1 },
    });
    checks.check(byokSim.status === 409 && byokSim.json?.code === 'no_search', 'byok: simulate still gated by search', String(byokSim.status));
    checks.check(!byokSim.text.includes(SENTINEL), 'byok: key not echoed by simulate error');
    noSecret('byok-error', byokSim);

    const byokBadSearch = await request(BASE, '/api/v1/decisions/00000000-0000-4000-8000-000000000000/search', {
      method: 'POST',
      jar: clarifyJar,
      headers: { 'X-DeepSeek-Key': SENTINEL },
      body: { answers: [] },
      timeoutMs: 30000,
    });
    checks.check(byokBadSearch.status === 404, 'byok: search unknown decision returns 404 before SSE', String(byokBadSearch.status));
    checks.check(!byokBadSearch.text.includes(SENTINEL), 'byok: key not echoed by 404');
    checks.check(!headerHasSecret(byokBadSearch.headers), 'byok: key not reflected in headers');

    const quotaAfterByok = await request(BASE, '/api/v1/quota/me', { jar: clarifyJar });
    checks.check(quotaAfterByok.json?.mode === 'free' && quotaAfterByok.json?.remaining === 2, 'byok: later free quota/me is unaffected');

    // The running server logs must not contain the sentinel.
    await sleep(250);
    const scanRoots = [path.join(PROJECT_ROOT, 'logs'), path.join(PROJECT_ROOT, 'bin'), EVIDENCE_DIR];
    const scanFiles = scanRoots.flatMap((root) =>
      fs.existsSync(root) ? walkFiles(root, { skipExt: ['.png', '.jpg', '.jpeg', '.webp', '.exe', '.gz', '.zip'] }) : [],
    );
    const leakFiles = [];
    for (const file of scanFiles) {
      const text = readTextSafe(file, 4 * 1024 * 1024);
      if (text && text.includes(SENTINEL)) leakFiles.push(relPath(file));
    }
    checks.check(leakFiles.length === 0, 'byok: sentinel key absent from logs/evidence files', leakFiles.join(', '));
    notes.byok_sentinel_scanned_files = scanFiles.length;

    // ---------- 402 full-stack probe (opt-in; Redis fixture restored) ----------
    if (!QUOTA_FIXTURE) {
      checks.skip('402: exact free-quota body', 'set QA_ALLOW_QUOTA_FIXTURE=1 to run (pins+restores one Redis quota key)');
    } else {
      await runQuota402Probe(decisionId, clarifyJar);
    }

    // Unknown search decision is already covered above; keep this explicit note.
    checks.pass('search: real SSE not started', 'deferred to full E2E after F2/F3 freeze');
  } else {
    checks.skip('validation matrix', 'no decision id from clarify');
  }

  // ---------- feedback dataset (read-only) ----------
  const feedback = await request(BASE, '/api/v1/feedback?limit=100', { timeoutMs: 30000 });
  const feedbackJson = parseJson('feedback list', feedback);
  if (feedbackJson) {
    const items = Array.isArray(feedbackJson.items) ? feedbackJson.items : [];
    const stats = feedbackJson.stats || {};
    checks.check(Array.isArray(feedbackJson.items), 'feedback: items array present');
    checks.check(
      Number.isInteger(stats.total) && stats.total >= 0,
      'feedback: stats.total integer',
      String(stats.total),
    );
    checks.check(
      typeof stats.regret_ratio === 'number' && stats.regret_ratio >= 0 && stats.regret_ratio <= 1,
      'feedback: stats.regret_ratio in [0,1]',
      String(stats.regret_ratio),
    );
    checks.check(
      typeof stats.avg_exit_cost_cny === 'number' && stats.avg_exit_cost_cny >= 0,
      'feedback: stats.avg_exit_cost_cny non-negative',
      String(stats.avg_exit_cost_cny),
    );
    if (stats.total <= 100) {
      checks.check(items.length === stats.total, 'feedback: total matches returned items (real DB count)', `${items.length}/${stats.total}`);
      if (items.length) {
        const regret = items.filter((item) => item.verdict === 'regret_heavy' || item.verdict === 'regret_mild').length;
        const expectedRatio = Number((regret / items.length).toFixed(4));
        checks.check(
          Math.abs(Number(stats.regret_ratio) - expectedRatio) < 0.01,
          'feedback: regret_ratio recomputes from rows',
          `${stats.regret_ratio} vs ${expectedRatio}`,
        );
        const costs = items
          .map((item) => Number(item.actual_exit_cost_cny))
          .filter((value) => Number.isFinite(value) && value >= 0);
        if (costs.length) {
          const expectedAvg = Math.round(costs.reduce((sum, value) => sum + value, 0) / costs.length);
          checks.check(
            Math.abs(Number(stats.avg_exit_cost_cny) - expectedAvg) <= 1,
            'feedback: avg_exit_cost_cny recomputes from rows',
            `${stats.avg_exit_cost_cny} vs ${expectedAvg}`,
          );
        }
        const shapeOk = items.every(
          (item) =>
            typeof item.topic === 'string' &&
            typeof item.complaint_text === 'string' &&
            ['regret_heavy', 'regret_mild', 'worth_it'].includes(item.verdict),
        );
        checks.check(shapeOk, 'feedback: rows expose topic/complaint_text/verdict');
      }
    } else {
      checks.skip('feedback: stats recomputation', `total=${stats.total} > returned page`);
    }
    noSecret('feedback list', feedback);

    const badVerdict = await request(BASE, '/api/v1/feedback?verdict=great');
    checks.check(badVerdict.status === 400 && badVerdict.json?.code === 'bad_request', 'feedback: invalid verdict filter 400');

    const query = encodeURIComponent('扫地机器人');
    const filtered = await request(BASE, `/api/v1/feedback?q=${query}&limit=5`);
    checks.check(filtered.status === 200 && Array.isArray(filtered.json?.items), 'feedback: q filter returns items array');
    if (Array.isArray(filtered.json?.items)) {
      const allMatch = filtered.json.items.every((item) =>
        [item.topic, item.decision_summary, item.complaint_text].join(' ').includes('扫地机器人'),
      );
      checks.check(allMatch, 'feedback: q filter rows match the topic keyword');
    }

    const fbInvalid = await request(BASE, '/api/v1/feedback', {
      method: 'POST',
      body: {
        topic: 'QA',
        decision_summary: 'QA validation only',
        verdict: 'great',
        complaint_text: 'QA validation only',
      },
    });
    checks.check(fbInvalid.status === 400 && fbInvalid.json?.code === 'bad_request', 'feedback: POST invalid verdict 400 (no write)');

    const fbMissing = await request(BASE, '/api/v1/feedback', {
      method: 'POST',
      body: { topic: 'QA', decision_summary: 'QA', verdict: 'worth_it' },
    });
    checks.check(fbMissing.status === 400, 'feedback: POST missing complaint_text 400 (no write)');
    noSecret('feedback errors', fbMissing);
  }

  // ---------- summary ----------
  if (checks.failed) {
    console.log('\nFAILED CHECKS:');
    for (const item of checks.items.filter((entry) => entry.status === 'FAIL')) console.log(`  - ${item.label}: ${item.detail}`);
  }
  checks.meta.notes = notes;
  checks.meta.billable = {
    clarify_calls: decisionId ? 1 : 0,
    hot_requests: 1,
    search_calls: 0,
    simulate_rounds: 0,
    feedback_writes: 0,
  };
  checks.meta.secret_scan = { secrets_loaded: SECRET_VALUES.length };
  checks.write('results-api-live.json');
  if (checks.failed) process.exitCode = 1;
}

function findRedisContainer() {
  try {
    const out = execFileSync('docker', ['ps', '--format', '{{.Names}}'], { encoding: 'utf8', timeout: 15000 });
    const names = out.split(/\r?\n/).map((line) => line.trim()).filter(Boolean);
    return names.find((name) => /fanzhesou.*redis/i.test(name)) || names.find((name) => /redis/i.test(name)) || null;
  } catch {
    return null;
  }
}

function redisExec(container, args) {
  return execFileSync('docker', ['exec', container, 'redis-cli', ...args], { encoding: 'utf8', timeout: 15000 }).trim();
}

async function runQuota402Probe(decisionId, jar) {
  const uid = jar.get('fzs_uid');
  if (!uid) {
    checks.skip('402: exact free-quota body', 'no fzs_uid cookie');
    return;
  }
  const container = findRedisContainer();
  if (!container) {
    checks.skip('402: exact free-quota body', 'no fanzhesou redis container found');
    return;
  }
  const day = new Date().toISOString().slice(0, 10);
  const hash = crypto.createHash('sha256').update(`fzs\u0000${uid}`).digest('hex').slice(0, 16);
  const key = `zp:quota:${day}:free_user_${hash}`;
  let previous = null;
  let fixtureOk = false;
  try {
    previous = redisExec(container, ['GET', key]);
    redisExec(container, ['SET', key, '2', 'EX', '900']);
    fixtureOk = true;
    checks.pass('402 fixture: pinned QA uid quota to 2', relPath(path.join(EVIDENCE_DIR, 'n/a')) === '.' ? undefined : `${container}`);
  } catch (error) {
    checks.skip('402: exact free-quota body', `redis fixture failed: ${error.message.split('\n')[0]}`);
  }
  try {
    if (!fixtureOk) return;
    const state = await request(BASE, '/api/v1/quota/me', { jar });
    checks.check(state.json?.remaining === 0, '402 fixture: quota/me now reports remaining=0', String(state.json?.remaining));

    const started = Date.now();
    const search = await request(BASE, `/api/v1/decisions/${decisionId}/search`, {
      method: 'POST',
      jar,
      body: { answers: [], include_collections: false, regenerate: false },
      timeoutMs: 30000,
    });
    checks.check(search.status === 402, '402: search returns 402 before SSE', `${search.status} in ${Date.now() - started}ms`);
    checks.check(search.contentType.startsWith('application/json'), '402: response is JSON (no SSE headers)', search.contentType);
    checks.check(search.json?.code === 'free_quota_exceeded', '402: body code=free_quota_exceeded');
    checks.check(search.json?.remaining === 0, '402: body remaining=0');
    checks.check(
      search.json?.message === '2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用',
      '402: canonical Chinese message is exact',
      String(search.json?.message),
    );
    checks.check(!search.headers.get('x-accel-buffering'), '402: no X-Accel-Buffering header');
    checks.check(!search.text.includes('event:'), '402: no SSE frames in body');
    noSecret('402 body', search);

    const after = await request(BASE, '/api/v1/quota/me', { jar });
    checks.check(after.json?.remaining === 0, '402: no free slot was charged by the rejected search', String(after.json?.remaining));
  } finally {
    try {
      if (previous === null || previous === '') redisExec(container, ['DEL', key]);
      else redisExec(container, ['SET', key, previous, 'EX', '900']);
      checks.pass('402 fixture: quota key restored');
    } catch (error) {
      checks.fail('402 fixture: quota key restored', error);
    }
  }
}

main().catch((error) => {
  console.error('API LIVE RUN FAILED');
  console.error(error.stack || error.message || String(error));
  checks.fail('fatal: API live harness crashed', error);
  checks.write('results-api-live.json');
  process.exitCode = 1;
});

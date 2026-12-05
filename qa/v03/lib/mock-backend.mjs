// Zero-billable v0.3 mock backend. Serves the real web/ directory and a fully
// in-memory API that models the v0.3 contract (3 quote cards, preprobe reuse,
// singleflight, free-2 quota, BYOK mode, named sidecar text fragments).
// It never performs outbound network I/O and never calls Zhihu/DeepSeek.

import http from 'node:http';
import fs from 'node:fs';
import path from 'node:path';
import crypto from 'node:crypto';
import { WEB_DIR } from './common.mjs';
import { BYOK_SENTINEL, CASES, HOT_CATEGORIES, HOT_ITEMS, caseForText } from './fixtures.mjs';

const MIME = {
  '.html': 'text/html; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.mjs': 'text/javascript; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.webp': 'image/webp',
  '.ico': 'image/x-icon',
  '.woff2': 'font/woff2',
};

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function readBody(req, limit = 1 << 20) {
  return new Promise((resolve, reject) => {
    let size = 0;
    const chunks = [];
    req.on('data', (chunk) => {
      size += chunk.length;
      if (size > limit) {
        reject(new Error('body too large'));
        req.destroy();
        return;
      }
      chunks.push(chunk);
    });
    req.on('end', () => {
      const raw = Buffer.concat(chunks).toString('utf8');
      if (!raw) return resolve({});
      try {
        resolve(JSON.parse(raw));
      } catch {
        resolve({ __raw: raw });
      }
    });
    req.on('error', reject);
  });
}

function json(res, status, payload) {
  const body = JSON.stringify(payload);
  res.writeHead(status, {
    'Content-Type': 'application/json; charset=utf-8',
    'Cache-Control': 'no-store',
    'Content-Length': Buffer.byteLength(body),
  });
  res.end(body);
}

function newId(seq) {
  return `qa-${seq}-${crypto.randomBytes(3).toString('hex')}`;
}

function sseHeaders(res, extra = {}) {
  res.writeHead(200, {
    'Content-Type': 'text/event-stream; charset=utf-8',
    'Cache-Control': 'no-cache, no-transform',
    Connection: 'keep-alive',
    'X-Accel-Buffering': 'no',
    ...extra,
  });
  res.write(': ping\n\n');
}

function sse(res, event, data) {
  if (res.writableEnded || res.destroyed) return false;
  res.write(`event: ${event}\ndata: ${JSON.stringify(data)}\n\n`);
  return true;
}

export function createMockState() {
  return {
    seq: 0,
    decisions: new Map(),
    searchCache: new Map(),
    inflight: new Map(),
    charged: new Set(),
    preprobe: new Map(),
    quota: { mode: 'free', remaining: 2, limit: 2 },
    stats: {
      requests: [],
      upstream: { zhihu_search: 0, global_search: 0, hot_list: 0, question_discovery: 0, user_data: 0 },
      upstreamByCase: {},
      cacheHits: 0,
      coldSearches: 0,
      joinedSearches: 0,
      byokUses: 0,
      cancellations: [],
      quotaRejections: 0,
      startedAt: new Date().toISOString(),
    },
    lastKeySeen: false,
  };
}

function upstream(state, api, caseKey, n) {
  state.stats.upstream[api] = (state.stats.upstream[api] || 0) + n;
  state.stats.upstreamByCase[caseKey] = state.stats.upstreamByCase[caseKey] || {
    zhihu_search: 0,
    global_search: 0,
  };
  state.stats.upstreamByCase[caseKey][api] = (state.stats.upstreamByCase[caseKey][api] || 0) + n;
}

function evidencePayload(caseData) {
  return { cards: caseData.cards.map((card) => ({ ...card, comments: [...card.comments] })) };
}

function buildSearchResult(decision, answers) {
  const caseData = caseForText(decision.text);
  return {
    decision_id: decision.id,
    evidence: caseData.cards.map((card) => ({ ...card, comments: [...card.comments] })),
    regret_points: caseData.regret.map((point) => ({ ...point, citations: [...point.citations] })),
    exit_cost: { ...caseData.exit_cost },
    dataset: { total: 0, regret_ratio: 0, avg_exit_cost_cny: 0, quotes: [], source: 'empty' },
    generated_at: new Date().toISOString(),
    cache_hit: false,
    llm_calls: 0,
    zhihu_calls: 2,
    preprobe_reused: true,
    plan_zhihu_calls: 3,
    answers,
  };
}

function quotaPayload(state, req) {
  const byok = Boolean(req.headers['x-deepseek-key']);
  return {
    mode: byok ? 'byok' : state.quota.mode,
    remaining: state.quota.remaining,
    limit: state.quota.limit,
    daily_global_remaining: 200,
  };
}

async function streamSearch(req, res, state, decision, body) {
  const byok = Boolean(req.headers['x-deepseek-key']);
  if (byok) state.stats.byokUses += 1;
  if (req.headers['x-qa-force-402'] === '1') {
    state.stats.quotaRejections += 1;
    return json(res, 402, {
      code: 'free_quota_exceeded',
      remaining: 0,
      message: '2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用',
    });
  }
  if (!byok && state.quota.remaining <= 0 && !state.charged.has(decision.id)) {
    state.stats.quotaRejections += 1;
    return json(res, 402, {
      code: 'free_quota_exceeded',
      remaining: 0,
      message: '2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用',
    });
  }
  // Free quota is charged once per new decision, at successful stream start.
  if (!byok && !state.charged.has(decision.id)) {
    state.quota.remaining -= 1;
    state.charged.add(decision.id);
  }

  const answers = Array.isArray(body.answers) ? body.answers : [];
  const cacheKey = `${decision.id}|${JSON.stringify(answers)}`;
  let result = state.searchCache.get(cacheKey);
  let cacheHit = Boolean(result);
  let joined = false;
  if (!result && state.inflight.has(cacheKey)) {
    joined = true;
    state.stats.joinedSearches += 1;
    result = await state.inflight.get(cacheKey);
  } else if (!result) {
    state.stats.coldSearches += 1;
    const promise = (async () => {
      await sleep(160);
      const caseData = caseForText(decision.text);
      const built = buildSearchResult(decision, answers);
      const hadPreprobe = state.preprobe.has(decision.text);
      upstream(state, 'zhihu_search', caseData.key, hadPreprobe ? 2 : 3);
      upstream(state, 'global_search', caseData.key, 1);
      built.zhihu_calls = hadPreprobe ? 2 : 3;
      state.searchCache.set(cacheKey, built);
      return built;
    })();
    state.inflight.set(cacheKey, promise);
    try {
      result = await promise;
    } finally {
      state.inflight.delete(cacheKey);
    }
  }
  if (cacheHit) state.stats.cacheHits += 1;

  const started = Date.now();
  let finished = false;
  let phase = 'meta';
  const cancel = () => {
    if (finished) return;
    finished = true;
    state.stats.cancellations.push({
      decision_id: decision.id,
      at_ms: Date.now() - started,
      phase,
      cache_hit: cacheHit,
      joined,
    });
  };
  res.on('close', cancel);
  res.on('error', cancel);

  sseHeaders(res, { 'X-Decision-ID': decision.id });
  sse(res, 'meta', {
    decision_id: decision.id,
    mode: byok ? 'byok' : 'free',
    quota_remaining: state.quota.remaining,
    cache_hit: cacheHit,
    joined,
  });

  const plan = cacheHit
    ? [
        ['zhihu', 'skipped', '知乎反向搜索', '6小时缓存命中'],
        ['global', 'skipped', '全网实时信息', '6小时缓存命中'],
        ['compose', 'done', '整理后悔点与退出成本', '使用缓存结果'],
        ['verify', 'done', '引用与数字核验', '缓存结果已通过校验'],
      ]
    : [
        ['dataset', 'running', '真实反馈', ''],
        ['dataset', 'done', '真实反馈', '暂无同主题反馈（不编造统计）'],
        ['zhihu', 'running', '知乎反向搜索', '3 个反向角度（含预探测复用）'],
        ['zhihu', 'done', '知乎反向搜索', '3 次查询计划，预探测复用 1 次'],
        ['global', 'running', '全网实时信息', '价格/政策/年份'],
        ['global', 'done', '全网实时信息', '1 次查询'],
        ['compose', 'running', '整理后悔点与退出成本', ''],
        ['compose', 'done', '整理后悔点与退出成本', 'DeepSeek 1 次，结构化输出已校验'],
        ['verify', 'running', '引用与数字核验', ''],
        ['verify', 'done', '引用与数字核验', '引用、URL、年份与数字均通过确定性校验'],
      ];
  for (const [stage, status, label, detail] of plan) {
    phase = stage;
    if (!sse(res, 'stage', { stage, status, label, detail })) return;
    await sleep(12);
  }
  phase = 'dataset';
  sse(res, 'dataset', result.dataset);
  phase = 'evidence';
  sse(res, 'evidence', { cards: result.evidence });
  phase = 'regret';
  sse(res, 'regret', { points: result.regret_points });
  phase = 'exit_cost';
  sse(res, 'exit_cost', result.exit_cost);
  phase = 'done';
  sse(res, 'done', {
    decision_id: decision.id,
    evidence_count: result.evidence.length,
    cache_hit: cacheHit,
    joined,
    elapsed_ms: Date.now() - started,
    llm_calls: cacheHit ? 0 : 1,
    zhihu_calls: cacheHit ? 0 : result.zhihu_calls,
    plan_zhihu_calls: cacheHit ? 0 : result.plan_zhihu_calls,
    quota_remaining: state.quota.remaining,
  });
  finished = true;
  res.end();
  decision.result = result;
  decision.status = 'searched';
}

async function streamSimulate(req, res, state, decision, body) {
  const round = Math.max(1, Math.min(3, Number(body.round) || 1));
  if (!decision.result || !decision.result.evidence.length) {
    return json(res, 409, { code: 'no_evidence', message: '先完成反搜' });
  }
  const caseData = caseForText(decision.text);
  const reply = caseData.sim[round - 1];
  const started = Date.now();
  let finished = false;
  const cancel = () => {
    if (finished) return;
    finished = true;
    state.stats.cancellations.push({ decision_id: decision.id, at_ms: Date.now() - started, phase: `sim-round-${round}` });
  };
  res.on('close', cancel);
  sseHeaders(res);
  sse(res, 'meta', {
    decision_id: decision.id,
    round,
    quota_remaining: state.quota.remaining,
    mode: req.headers['x-deepseek-key'] ? 'byok' : 'free',
  });
  for (let i = 0; i < reply.length; i += 5) {
    if (!sse(res, 'token', { token: reply.slice(i, i + 5) })) return;
    await sleep(8);
  }
  sse(res, 'done', {
    round,
    reply,
    citations: [1],
    citations_done: [1],
    quota_remaining: state.quota.remaining,
    elapsed_ms: Date.now() - started,
  });
  finished = true;
  res.end();
  decision.simMessages = decision.simMessages || [];
  decision.simMessages.push({ role: 'user', content: String(body.message || ''), round });
  decision.simMessages.push({ role: 'future_self', content: reply, round, citations: [1] });
}

function serveStatic(req, res, root, pathname) {
  try {
    let requestPath = decodeURIComponent(pathname);
    if (requestPath === '/' || requestPath === '') requestPath = '/index.html';
    let filePath = path.resolve(root, `.${requestPath}`);
    if (!filePath.startsWith(root + path.sep) && filePath !== root) {
      res.writeHead(403);
      res.end('forbidden');
      return;
    }
    if (!fs.existsSync(filePath) || !fs.statSync(filePath).isFile()) {
      if (!path.extname(requestPath)) filePath = path.join(root, 'index.html');
      else {
        res.writeHead(404, { 'Content-Type': 'text/plain; charset=utf-8' });
        res.end('not found');
        return;
      }
    }
    res.writeHead(200, {
      'Content-Type': MIME[path.extname(filePath).toLowerCase()] || 'application/octet-stream',
      'Cache-Control': 'no-store',
    });
    fs.createReadStream(filePath).pipe(res);
  } catch (error) {
    res.writeHead(500, { 'Content-Type': 'text/plain; charset=utf-8' });
    res.end(String(error));
  }
}

export async function startMockBackend(options = {}) {
  const root = path.resolve(options.root || WEB_DIR);
  const state = createMockState();
  const server = http.createServer(async (req, res) => {
    const started = Date.now();
    const url = new URL(req.url, 'http://127.0.0.1');
    const requestRecord = {
      method: req.method,
      path: url.pathname + url.search,
      at_ms: 0,
      status: null,
      byok: Boolean(req.headers['x-deepseek-key']),
    };
    res.on('finish', () => {
      requestRecord.at_ms = Date.now() - started;
      requestRecord.status = res.statusCode;
      state.stats.requests.push(requestRecord);
      if (state.stats.requests.length > 600) state.stats.requests.shift();
    });
    try {
      const pathname = url.pathname;

      if (pathname === '/api/v1/qa/stats' && req.method === 'GET') {
        return json(res, 200, {
          upstream: state.stats.upstream,
          upstream_by_case: state.stats.upstreamByCase,
          cache_hits: state.stats.cacheHits,
          cold_searches: state.stats.coldSearches,
          joined_searches: state.stats.joinedSearches,
          byok_uses: state.stats.byokUses,
          quota: { ...state.quota },
          charged_decisions: [...state.charged],
          cancellations: state.stats.cancellations,
          quota_rejections: state.stats.quotaRejections,
          decisions: state.decisions.size,
          requests: state.stats.requests.slice(-80),
          byok_key_seen: state.stats.byokUses > 0,
        });
      }
      if (pathname === '/api/v1/qa/reset' && req.method === 'POST') {
        const fresh = createMockState();
        for (const key of Object.keys(fresh)) state[key] = fresh[key];
        return json(res, 200, { reset: true });
      }
      if (pathname === '/healthz') {
        return json(res, 200, {
          ok: true,
          storage: 'mock-memory',
          cache: 'mock-memory',
          engine: 'mock-deepseek',
          oauth_enabled: false,
          zhihu_configured: true,
          deepseek_server_key: true,
          version: '0.3.0-qa-mock',
          go: 'mock',
        });
      }
      if (pathname.startsWith('/api/v1/auth/me')) {
        return json(res, 200, { logged_in: false, oauth_enabled: false });
      }
      if (pathname.startsWith('/api/v1/quota/me')) {
        return json(res, 200, quotaPayload(state, req));
      }
      if (pathname === '/api/v1/hot-decisions' || pathname === '/api/v1/home') {
        const payload = {
          items: HOT_ITEMS,
          categories: HOT_CATEGORIES,
          pinned: HOT_ITEMS.filter((item) => item.id.includes('evergreen')).slice(0, 3),
          cached: true,
          degraded: false,
          oauth_enabled: false,
        };
        return json(res, 200, payload);
      }
      if (pathname === '/api/v1/categories') {
        return json(res, 200, {
          categories: HOT_CATEGORIES.map((category) => ({
            ...category,
            items: HOT_ITEMS.filter((item) => item.category === category.key && item.kind !== 'evergreen'),
          })),
        });
      }
      if (pathname === '/api/v1/decisions/clarify' && req.method === 'POST') {
        const body = await readBody(req);
        const text = String(body.decision_text || '').trim();
        if (!text) return json(res, 400, { code: 'invalid_decision', message: '决定不能为空' });
        const caseData = caseForText(text);
        const id = newId(++state.seq);
        const decision = {
          id,
          text,
          source: body.source || 'manual',
          status: 'clarifying',
          questions: caseData.questions,
          result: null,
          simMessages: [],
          outcome: null,
          createdAt: new Date().toISOString(),
        };
        state.decisions.set(id, decision);
        // One preprobe zhihu_search, cached for the following Search to reuse.
        state.preprobe.set(text, { at: Date.now(), query: `${text} 后悔 劝退 踩坑` });
        upstream(state, 'zhihu_search', caseData.key, 1);
        return json(res, 200, {
          decision_id: id,
          questions: caseData.questions,
          matched_collections: [],
          oauth_enabled: false,
          quota: quotaPayload(state, req),
          degraded: false,
          background: '',
        });
      }
      const searchMatch = /^\/api\/v1\/decisions\/([^/]+)\/search$/.exec(pathname);
      if (searchMatch && req.method === 'POST') {
        const decision = state.decisions.get(decodeURIComponent(searchMatch[1]));
        if (!decision) return json(res, 404, { code: 'not_found', message: 'decision not found' });
        const body = await readBody(req);
        return streamSearch(req, res, state, decision, body);
      }
      const simMatch = /^\/api\/v1\/decisions\/([^/]+)\/simulate$/.exec(pathname);
      if (simMatch && req.method === 'POST') {
        const decision = state.decisions.get(decodeURIComponent(simMatch[1]));
        if (!decision) return json(res, 404, { code: 'not_found', message: 'decision not found' });
        const body = await readBody(req);
        return streamSimulate(req, res, state, decision, body);
      }
      const outcomeMatch = /^\/api\/v1\/decisions\/([^/]+)\/outcome$/.exec(pathname);
      if (outcomeMatch && req.method === 'POST') {
        const decision = state.decisions.get(decodeURIComponent(outcomeMatch[1]));
        if (!decision) return json(res, 404, { code: 'not_found', message: 'decision not found' });
        const body = await readBody(req);
        decision.outcome = body.outcome || 'dissuaded';
        decision.status = decision.outcome;
        return json(res, 200, { id: decision.id, outcome: decision.outcome });
      }
      const decisionMatch = /^\/api\/v1\/decisions\/([^/]+)$/.exec(pathname);
      if (decisionMatch && req.method === 'GET') {
        const decision = state.decisions.get(decodeURIComponent(decisionMatch[1]));
        if (!decision) return json(res, 404, { code: 'not_found', message: 'decision not found' });
        return json(res, 200, {
          id: decision.id,
          decision_text: decision.text,
          status: decision.status,
          outcome: decision.outcome,
          result: decision.result,
          sim_messages: decision.simMessages,
          clarify_questions: decision.questions,
          created_at: decision.createdAt,
        });
      }
      if (pathname === '/api/v1/decisions' && req.method === 'GET') {
        return json(res, 200, {
          items: [...state.decisions.values()].map((decision) => ({
            id: decision.id,
            decision_text: decision.text,
            status: decision.status,
            outcome: decision.outcome,
          })),
        });
      }
      if (pathname === '/api/v1/feedback' && req.method === 'GET') {
        return json(res, 200, { items: [], stats: { total: 0, regret_ratio: 0, avg_exit_cost_cny: 0 } });
      }
      if (pathname === '/api/v1/feedback' && req.method === 'POST') {
        return json(res, 201, { id: newId(++state.seq), source: 'public' });
      }
      const feedbackMatch = /^\/api\/v1\/decisions\/([^/]+)\/feedback$/.exec(pathname);
      if (feedbackMatch && req.method === 'POST') {
        return json(res, 201, { id: newId(++state.seq), source: 'archived' });
      }
      if (pathname.startsWith('/api/v1/')) {
        return json(res, 404, { code: 'mock_unknown_endpoint', path: pathname, message: `mock backend has no ${pathname}` });
      }
      return serveStatic(req, res, root, pathname);
    } catch (error) {
      if (!res.headersSent) {
        return json(res, 500, { code: 'mock_error', message: String(error && error.message ? error.message : error) });
      }
      try {
        res.end();
      } catch {
        /* ignore */
      }
    }
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const { port } = server.address();
  return {
    server,
    state,
    base: `http://127.0.0.1:${port}`,
    async close() {
      await new Promise((resolve) => server.close(resolve));
    },
  };
}

export { BYOK_SENTINEL, CASES };

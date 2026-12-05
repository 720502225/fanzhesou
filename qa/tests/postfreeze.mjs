#!/usr/bin/env node
// Post-freeze acceptance: no billable search/simulate calls.
//
// Uses the already-created QA decision (archive + reader + 400px), live API reads,
// and a mock-mode 402/BYOK UI flow. All screenshots/results go under qa/evidence.
//
// Run: node qa/tests/postfreeze.mjs
// Env: QA_BASE, QA_UID (anonymous uid owning the QA decision), QA_DECISION_ID

import fs from 'node:fs';
import path from 'node:path';
import crypto from 'node:crypto';
import {
  Checks,
  CookieJar,
  DEFAULT_BASE,
  EVIDENCE_DIR,
  PROJECT_ROOT,
  nowIso,
  readTextSafe,
  relPath,
  request,
  sleep,
  walkFiles,
} from '../lib/util.mjs';
import {
  collectDiagnostics,
  installSidecarStub,
  launchBrowser,
  loadPlaywright,
  noHorizontalOverflow,
  overflowOk,
  screenshot,
  startStaticServer,
} from '../lib/browser.mjs';

const BASE = DEFAULT_BASE;
const UID = process.env.QA_UID || 'e63f117d-619d-4cd2-abe8-63d2915ee207';
const DECISION_ID = process.env.QA_DECISION_ID || '7ba43aca-0206-42ad-a2ee-a7da5a8ffdc9';
const checks = new Checks('postfreeze', {
  base: BASE,
  started: nowIso(),
  decision_id: DECISION_ID,
  uid_present: Boolean(UID),
});
const summary = { api: {}, ui: {}, hot: null, screenshots: [], console: {} };
const artifacts = [];

function tap(page, diag) {
  page.on('console', (message) => {
    if (message.type() === 'error') diag.consoleErrors.push(message.text());
  });
  page.on('pageerror', (error) => diag.pageErrors.push(error.message));
  return diag;
}

function noSecret(text) {
  return !/sk-[A-Za-z0-9_-]{20,}/.test(text);
}

async function main() {
  // ---------------- API reads ----------------
  await checks.stepAsync('api: health + static asset MIME + security headers', async () => {
    const health = await request(BASE, '/healthz');
    checks.check(health.status === 200 && health.json?.ok === true, 'health: ok=true');
    checks.check(health.json?.engine === 'deepseek' && health.json?.storage === 'mysql' && health.json?.cache === 'redis', 'health: engine/storage/cache modes');
    checks.check(health.json?.oauth_enabled === false, 'health: oauth_enabled=false');
    checks.check(health.headers.get('x-frame-options') === 'DENY', 'security: X-Frame-Options DENY');
    checks.check(health.headers.get('x-content-type-options') === 'nosniff', 'security: nosniff');
    const apiHealth = await request(BASE, '/api/v1/healthz');
    checks.check(apiHealth.headers.get('cache-control') === 'no-store', 'security: API Cache-Control no-store');

    const index = await request(BASE, '/');
    checks.check(index.status === 200 && index.contentType.startsWith('text/html'), 'static: / HTML 200');
    checks.check(index.text.includes('app.js') && index.text.includes('styles.css'), 'static: index references app.js/styles.css');
    const css = await request(BASE, '/styles.css');
    checks.check(css.status === 200 && css.contentType.startsWith('text/css') && css.text.length > 50000, 'static: /styles.css text/css full body', `${css.status} ${css.contentType} ${css.text.length}`);
    const js = await request(BASE, '/app.js');
    checks.check(js.status === 200 && /javascript/.test(js.contentType) && js.text.length > 50000, 'static: /app.js JavaScript full body', `${js.status} ${js.contentType} ${js.text.length}`);
    const mock = await request(BASE, '/mock.js');
    checks.check(mock.status === 200 && /javascript/.test(mock.contentType), 'static: /mock.js JavaScript MIME');
    const api404 = await request(BASE, '/api/v1/qa-nope');
    checks.check(api404.status === 404 && api404.json?.code === 'not_found', 'static: unknown API 404 JSON');
    summary.api.assets = { css_bytes: css.text.length, js_bytes: js.text.length };
    return `css=${css.text.length} js=${js.text.length}`;
  });

  await checks.stepAsync('api: hot-decisions shape after F1 filter', async () => {
    const hot = await request(BASE, '/api/v1/hot-decisions', { timeoutMs: 30000 });
    const data = hot.json;
    checks.check(hot.status === 200 && data && Array.isArray(data.items), 'hot: HTTP 200 items array');
    const items = data.items || [];
    const hotItems = items.filter((item) => item.kind === 'hot');
    const evergreen = items.filter((item) => item.kind === 'evergreen');
    checks.check(evergreen.length === 3, 'hot: exactly 3 evergreen cards', String(evergreen.length));
    checks.check(items.length >= 3 && items.length <= 8, 'hot: total 3–8 cards', String(items.length));
    checks.check(hotItems.length <= 5, 'hot: at most 5 upstream hot cards', String(hotItems.length));
    const shapeOk = items.every(
      (item) =>
        typeof item.id === 'string' &&
        typeof item.title === 'string' &&
        /^https:\/\//.test(item.url) &&
        typeof item.summary === 'string' &&
        (item.kind === 'hot' || item.kind === 'evergreen'),
    );
    checks.check(shapeOk, 'hot: item shape valid and https URLs');
    const imageOnly = hotItems.filter((item) => /^(\s*\[图片\]\s*)+$/u.test(item.summary || ''));
    const contractHotCount = hotItems.length >= 3 && hotItems.length <= 5;
    const degradedFallback = data.degraded === true && hotItems.length === 0;
    checks.check(
      contractHotCount || degradedFallback,
      'hot: contract shape is 3–5 hot cards, or evergreen-only degraded fallback',
      `hot=${hotItems.length} evergreen=${evergreen.length} degraded=${data.degraded === true} total=${items.length}`,
    );
    checks.check(imageOnly.length === 0, 'hot: hot cards have usable text summaries (no [图片]-only)', imageOnly.map((item) => item.id).join(','));
    checks.check(noSecret(hot.text), 'hot: no secret material in body');
    summary.hot = {
      total: items.length,
      hot: hotItems.length,
      evergreen: evergreen.length,
      degraded: data.degraded === true,
      cached: data.cached === true,
      image_only: imageOnly.length,
      titles: hotItems.map((item) => item.title.slice(0, 50)),
      summaries: hotItems.map((item) => item.summary.slice(0, 50)),
    };
    const serverSrc = readTextSafe(path.join(PROJECT_ROOT, 'cmd', 'server', 'handlers_search.go')) || '';
    const appSrc = readTextSafe(path.join(PROJECT_ROOT, 'web', 'app.js')) || '';
    checks.check(/Citations\s+\[\]int\s+`json:"citations"`/.test(serverSrc), 'citation fix: server emits citations []int');
    checks.check(serverSrc.includes('Citations: citations'), 'citation fix: handler passes citations to done event');
    checks.check(appSrc.includes('Array.isArray(data.citations)'), 'citation fix: UI prefers citations array');
    checks.check(appSrc.includes('citationNumbers(assistant.content)'), 'citation fix: UI falls back to parsing reply');
    return `hot=${hotItems.length} evergreen=${evergreen.length} degraded=${data.degraded === true} cached=${data.cached === true}`;
  });

  await checks.stepAsync('api: quota cookie + BYOK header never echoed', async () => {
    const jar = new CookieJar();
    const quota = await request(BASE, '/api/v1/quota/me', { jar });
    checks.check(quota.status === 200 && quota.json?.mode === 'free', 'quota: fresh anonymous mode=free');
    checks.check(quota.json?.remaining === 2 && quota.json?.limit === 2, 'quota: fresh remaining/limit 2/2');
    checks.check(Number.isInteger(quota.json?.daily_global_remaining), 'quota: daily_global_remaining present');
    checks.check(/^[0-9a-f-]{36}$/i.test(jar.get('fzs_uid') || ''), 'cookie: fzs_uid UUID set');
    checks.check(/HttpOnly/i.test(jar.raw('fzs_uid') || ''), 'cookie: fzs_uid HttpOnly');
    checks.check(/SameSite=Lax/i.test(jar.raw('fzs_uid') || ''), 'cookie: fzs_uid SameSite=Lax');

    const sentinel = `sk-qa-sentinel-${crypto.randomBytes(8).toString('hex')}`;
    const byok = await request(BASE, '/api/v1/quota/me', { jar, headers: { 'X-DeepSeek-Key': sentinel } });
    checks.check(byok.json?.mode === 'byok', 'byok: quota/me mode=byok');
    checks.check(byok.json?.remaining === 2, 'byok: free remaining untouched', String(byok.json?.remaining));
    checks.check(!byok.text.includes(sentinel), 'byok: key not echoed in body');
    checks.check(![...byok.headers.entries()].some(([, value]) => value.includes(sentinel)), 'byok: key not echoed in headers');
    await sleep(200);
    const files = walkFiles(path.join(PROJECT_ROOT, 'logs'), { skipExt: ['.png', '.jpg', '.exe'] });
    const leak = files.filter((file) => (readTextSafe(file, 4 * 1024 * 1024) || '').includes(sentinel)).map(relPath);
    checks.check(leak.length === 0, 'byok: sentinel absent from logs', leak.join(', '));
    summary.api.byok = { mode: byok.json?.mode, remaining: byok.json?.remaining, sentinel_log_leaks: leak.length };
    return `mode=${byok.json?.mode} remaining=${byok.json?.remaining}`;
  });

  await checks.stepAsync('api: feedback dataset and same-topic stats', async () => {
    const all = await request(BASE, '/api/v1/feedback?limit=100', { timeoutMs: 30000 });
    const items = all.json?.items || [];
    const stats = all.json?.stats || {};
    checks.check(all.status === 200 && Array.isArray(items), 'feedback: list 200 items array');
    checks.check(stats.total === 3, 'feedback: total=3 real rows', String(stats.total));
    checks.check(items.length === stats.total, 'feedback: total matches returned rows', `${items.length}/${stats.total}`);
    const regret = items.filter((item) => item.verdict === 'regret_heavy' || item.verdict === 'regret_mild').length;
    checks.check(Math.abs(stats.regret_ratio - regret / items.length) < 0.001, 'feedback: regret_ratio recomputes', `${stats.regret_ratio} vs ${regret / items.length}`);
    const costs = items.map((item) => Number(item.actual_exit_cost_cny)).filter(Number.isFinite);
    const avg = Math.round(costs.reduce((a, b) => a + b, 0) / costs.length);
    checks.check(Math.abs(stats.avg_exit_cost_cny - avg) <= 1, 'feedback: avg_exit_cost_cny recomputes', `${stats.avg_exit_cost_cny} vs ${avg}`);
    const q = await request(BASE, `/api/v1/feedback?q=${encodeURIComponent('扫地机器人')}&limit=10`);
    checks.check(q.status === 200 && (q.json?.items || []).length === 2, 'feedback: same-topic query returns 2 rows', String((q.json?.items || []).length));
    checks.check(q.json?.stats?.total === 2, 'feedback: same-topic stats total=2', String(q.json?.stats?.total));
    checks.check(noSecret(all.text) && noSecret(q.text), 'feedback: no secret in responses');
    summary.api.feedback = {
      total: stats.total,
      regret_ratio: stats.regret_ratio,
      avg_exit_cost_cny: stats.avg_exit_cost_cny,
      same_topic_total: q.json?.stats?.total,
    };
    return `total=${stats.total} same_topic=${q.json?.stats?.total} avg=${stats.avg_exit_cost_cny}`;
  });

  // ---------------- real browser post-freeze UI ----------------
  const playwright = loadPlaywright();
  const { browser, executablePath } = await launchBrowser(playwright);
  summary.ui.chromium = executablePath;
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1, locale: 'zh-CN' });
  await installSidecarStub(context);
  const page = await context.newPage();
  const diag = collectDiagnostics(page);

  try {
    await checks.stepAsync('ui: post-freeze home 1440 tokens/760/no iframe/hot cards', async () => {
      await page.goto(`${BASE}/`, { waitUntil: 'domcontentloaded' });
      await page.waitForSelector('#composer-input', { timeout: 20000 });
      await page.waitForSelector('.hot-card', { timeout: 20000 });
      await sleep(400);
      const info = await page.evaluate(() => {
        const view = document.querySelector('.view');
        const rect = view.getBoundingClientRect();
        const css = getComputedStyle(document.documentElement);
        return {
          tokens: {
            canvas: getComputedStyle(document.body).backgroundColor,
            accent: css.getPropertyValue('--accent').trim(),
            reading: css.getPropertyValue('--reading-width').trim(),
          },
          width: rect.width,
          left: rect.left,
          right: window.innerWidth - rect.right,
          hotCards: document.querySelectorAll('.hot-card').length,
          hotTitles: [...document.querySelectorAll('.hot-card .hot-title')].map((el) => el.textContent.trim()),
          iframes: document.querySelectorAll('iframe').length,
          frames: window.frames.length,
          overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth,
          quota: document.querySelector('#quota-chip')?.textContent?.trim(),
        };
      });
      checks.check(info.tokens.canvas === 'rgb(250, 249, 245)' && info.tokens.accent === '#D97757' && info.tokens.reading === '760px', 'home: Claude tokens + 760px');
      checks.check(info.width === 760 && Math.abs(info.left - info.right) <= 1, 'home: centered 760px', `${info.width} ${info.left}/${info.right}`);
      checks.check(info.iframes === 0 && info.frames === 0, 'home: no iframe/window frame', `iframes=${info.iframes} frames=${info.frames}`);
      checks.check(info.overflow <= 1, 'home: no horizontal overflow', String(info.overflow));
      checks.check(/免费\s*2\/2/.test(info.quota || ''), 'home: fresh profile quota chip 2/2', info.quota);
      checks.check(info.hotCards >= 1, 'home: hot/evergreen cards render', String(info.hotCards));
      summary.ui.home = info;
      await screenshot(page, checks, 'pf-01-home-1440.png', { note: 'post-freeze home 1440' });
      summary.screenshots.push('pf-01-home-1440.png');
      return `hot=${info.hotCards} quota=${info.quota}`;
    });

    await checks.stepAsync('ui: existing archive loads fresh from API (outcome/evidence/regret/exit/chat)', async () => {
      await context.addCookies([
        { name: 'fzs_uid', value: UID, domain: '127.0.0.1', path: '/', httpOnly: true, sameSite: 'Lax' },
      ]);
      let loaded = false;
      for (let attempt = 0; attempt < 2 && !loaded; attempt += 1) {
        await page.goto(`${BASE}/#/archive/${DECISION_ID}`, { waitUntil: 'domcontentloaded' });
        await page.waitForSelector('#view-title', { timeout: 20000 });
        try {
          await page.waitForSelector('.archive-evidence li', { timeout: 15000 });
          loaded = true;
        } catch {
          await sleep(1200);
        }
      }
      checks.check(loaded, 'archive: decision payload loaded from API');
      await page.waitForFunction(
        () => (document.querySelector('#view-title')?.textContent || '').includes('决定档案'),
        null,
        { timeout: 20000 },
      );
      await sleep(300);
      const info = await page.evaluate(() => ({
        outcomeBadge: document.querySelectorAll('.outcome-badge.is-dissuaded').length,
        evidence: document.querySelectorAll('.archive-evidence li').length,
        regret: document.querySelectorAll('.regret-point').length,
        exitCells: document.querySelectorAll('.exit-cell').length,
        chatSummary: document.querySelector('.disclosure summary')?.textContent?.trim() || null,
        chatMessages: document.querySelectorAll('.disclosure-body > div').length,
        futureSelfLabels: [...document.querySelectorAll('.disclosure-body .card-meta')].filter((el) => el.textContent.includes('未来的你')).length,
        feedbackSuccess: document.querySelectorAll('#feedback-success').length,
        feedbackForm: document.querySelectorAll('#feedback-form').length,
        iframes: document.querySelectorAll('iframe').length,
        frames: window.frames.length,
        overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth,
      }));
      checks.check(info.outcomeBadge >= 1, 'archive: dissuaded outcome persisted', String(info.outcomeBadge));
      checks.check(info.evidence === 10, 'archive: 10 evidence rows persisted', String(info.evidence));
      checks.check(info.regret === 4, 'archive: 4 regret points persisted', String(info.regret));
      checks.check(info.exitCells === 3, 'archive: 3 exit-cost cells', String(info.exitCells));
      checks.check(info.iframes === 0 && info.frames === 0, 'archive: no iframe', `iframes=${info.iframes} frames=${info.frames}`);
      checks.check(info.overflow <= 1, 'archive: no horizontal overflow at 1440', String(info.overflow));
      checks.check(Boolean(info.chatSummary), 'archive: future chat section present', info.chatSummary);
      checks.check(info.chatMessages >= 6, 'archive: all 6 chat messages restored (3 user + 3 future_self)', `${info.chatMessages} messages; summary=${info.chatSummary}`);
      checks.check(info.futureSelfLabels === 3, 'archive: 3 future-self replies rendered', String(info.futureSelfLabels));
      checks.check(info.feedbackSuccess === 1 || info.feedbackForm === 1, 'archive: feedback section is either success or form', `success=${info.feedbackSuccess} form=${info.feedbackForm}`);
      summary.ui.archive = info;
      await page.locator('#view-title').scrollIntoViewIfNeeded();
      await screenshot(page, checks, 'pf-02-archive-1440.png', { note: 'post-freeze fresh archive 1440' });
      summary.screenshots.push('pf-02-archive-1440.png');
      return `evidence=${info.evidence} regret=${info.regret} chat=${info.chatMessages}`;
    });

    await checks.stepAsync('ui: archive reader + sidecar named window (no iframe)', async () => {
      const opener = page.locator('.archive-evidence li button').first();
      await opener.click();
      await page.waitForFunction(
        () => document.querySelector('#reader')?.getAttribute('aria-hidden') === 'false',
        null,
        { timeout: 8000 },
      );
      await sleep(300);
      await page.locator('#reader-sidecar-open').click();
      await sleep(200);
      const info = await page.evaluate(() => ({
        split: document.querySelector('.workbench')?.classList.contains('is-split'),
        content: document.querySelector('.reader-content')?.textContent?.trim().length || 0,
        iframes: document.querySelectorAll('iframe').length,
        frames: window.frames.length,
        calls: window.__fzsSidecarCalls || [],
      }));
      checks.check(Boolean(info.split), 'reader: split pane opened on archive');
      checks.check(info.content > 40, 'reader: real content text rendered', String(info.content));
      checks.check(info.iframes === 0 && info.frames === 0, 'reader: no iframe', `iframes=${info.iframes} frames=${info.frames}`);
      checks.check(info.calls.length >= 1, 'sidecar: window.open called');
      checks.check(info.calls[0]?.name === 'fanzhesou_zhihu_sidecar', 'sidecar: named window exact', info.calls[0]?.name);
      checks.check(/^https:\/\/www\.zhihu\.com\//.test(info.calls[0]?.url || ''), 'sidecar: https zhihu URL');
      checks.check(/width=\d+.*height=\d+.*left=-?\d+.*top=-?\d+/.test(info.calls[0]?.features || ''), 'sidecar: geometry features present', info.calls[0]?.features);
      await screenshot(page, checks, 'pf-03-reader-1440.png', { note: 'post-freeze archive reader 1440' });
      summary.screenshots.push('pf-03-reader-1440.png');
      await page.locator('#reader-close').click();
      return `content=${info.content} calls=${info.calls.length}`;
    });

    await checks.stepAsync('ui: 400px home/archive/reader no horizontal overflow', async () => {
      await page.setViewportSize({ width: 400, height: 844 });
      await page.goto(`${BASE}/`, { waitUntil: 'domcontentloaded' });
      await page.waitForSelector('#composer-input', { timeout: 20000 });
      await sleep(300);
      let sizes = await noHorizontalOverflow(page);
      checks.check(overflowOk(sizes), '400 home: no horizontal overflow', `${sizes.scrollWidth}/${sizes.clientWidth}`);
      await screenshot(page, checks, 'pf-04-home-400.png', { note: 'post-freeze home 400' });
      summary.screenshots.push('pf-04-home-400.png');

      await page.goto(`${BASE}/#/archive/${DECISION_ID}`, { waitUntil: 'domcontentloaded' });
      await page.waitForSelector('.archive-evidence li', { timeout: 20000 });
      await sleep(300);
      sizes = await noHorizontalOverflow(page);
      checks.check(overflowOk(sizes), '400 archive: no horizontal overflow', `${sizes.scrollWidth}/${sizes.clientWidth}`);
      await screenshot(page, checks, 'pf-05-archive-400.png', { note: 'post-freeze archive 400' });
      summary.screenshots.push('pf-05-archive-400.png');

      await page.locator('.archive-evidence li button').first().click();
      await page.waitForFunction(
        () => document.querySelector('.reader')?.classList.contains('is-sheet-open'),
        null,
        { timeout: 8000 },
      );
      const sheet = await page.evaluate(() => {
        const rect = document.querySelector('.reader').getBoundingClientRect();
        return { width: rect.width, height: rect.height, viewport: window.innerWidth, viewportHeight: window.innerHeight, iframes: document.querySelectorAll('iframe').length, frames: window.frames.length };
      });
      checks.check(sheet.width >= sheet.viewport - 2 && sheet.height >= sheet.viewportHeight - 2, '400 reader: sheet covers viewport', `${sheet.width}x${sheet.height}`);
      checks.check(sheet.iframes === 0 && sheet.frames === 0, '400 reader: no iframe', `iframes=${sheet.iframes} frames=${sheet.frames}`);
      await screenshot(page, checks, 'pf-06-reader-400.png', { note: 'post-freeze reader sheet 400' });
      summary.screenshots.push('pf-06-reader-400.png');
      await page.click('#reader-close');
      return `home=${sizes.scrollWidth}px`;
    });

    await checks.stepAsync('ui: community same-topic filter shows 2 rows and real stats', async () => {
      await page.setViewportSize({ width: 1440, height: 900 });
      await page.goto(`${BASE}/#/community`, { waitUntil: 'domcontentloaded' });
      await page.waitForSelector('#community-query', { timeout: 20000 });
      await page.fill('#community-query', '扫地机器人');
      await page.locator('#community-filter button[type="submit"]').click();
      await page.waitForFunction(
        () => {
          const status = document.querySelector('#community-status')?.textContent || '';
          return status.includes('2 条反馈') && document.querySelectorAll('.feedback-card').length === 2;
        },
        null,
        { timeout: 20000 },
      );
      const stats = await page.locator('.stat-value').allTextContents();
      const cards = await page.locator('.feedback-card').count();
      checks.check(cards === 2, 'community: query filter returns 2 rows', String(cards));
      checks.check(stats[0]?.trim() === '3', 'community: aggregate total=3', stats[0]);
      checks.check(stats[1]?.trim() === '100%', 'community: regret ratio 100%', stats[1]);
      checks.check(stats[2]?.trim() === '¥3,133', 'community: average exit cost ¥3,133', stats[2]);
      await screenshot(page, checks, 'pf-07-community-1440.png', { note: 'post-freeze community filtered 1440' });
      summary.screenshots.push('pf-07-community-1440.png');
      summary.ui.community = { filtered_cards: cards, stats };
      return `cards=${cards} stats=${stats.join('/')}`;
    });

    await checks.stepAsync('citation footer: live UI renders citations array shape (route-intercepted, no billable call)', async () => {
      await page.goto(`${BASE}/#/archive/${DECISION_ID}`, { waitUntil: 'domcontentloaded' });
      await page.waitForSelector('.archive-evidence li', { timeout: 20000 });
      const sseBody = [
        'event: meta',
        `data: ${JSON.stringify({ decision_id: DECISION_ID, round: 1, mode: 'free' })}`,
        '',
        'event: token',
        `data: ${JSON.stringify({ text: '先算清退出成本，再决定要不要买。' })}`,
        '',
        'event: done',
        `data: ${JSON.stringify({
          round: 1,
          reply: '你说想克服猫毛和清洁频率。按现有证据，主刷缠毛、基站清洗盘发霉和拖布发闷是每天的真成本。[5][6] 如果这些做不到，先把下单时间往后放一周。',
          citations: [5, 6],
          citations_done: true,
          quota_remaining: 1,
        })}`,
        '',
        '',
      ].join('\n');
      await page.route('**/api/v1/decisions/*/simulate', async (route) => {
        await route.fulfill({
          status: 200,
          headers: {
            'Content-Type': 'text/event-stream; charset=utf-8',
            'Cache-Control': 'no-cache, no-transform',
            'X-Accel-Buffering': 'no',
          },
          body: sseBody,
        });
      });
      await page.goto(`${BASE}/#/future/${DECISION_ID}`, { waitUntil: 'domcontentloaded' });
      await page.waitForSelector('#chat-input', { timeout: 20000 });
      await page.waitForFunction(
        () => Array.from(document.querySelectorAll('.suggest-chip')).some((button) => !button.disabled),
        null,
        { timeout: 10000 },
      );
      await page.locator('.suggest-chip:not([disabled])').first().click();
      await page.waitForFunction(
        () => document.querySelectorAll('.assistant-meta').length >= 1,
        null,
        { timeout: 15000 },
      );
      await sleep(300);
      const footer = (await page.locator('.assistant-meta').last().textContent())?.trim() || '';
      checks.check(footer.includes('引用 2 条证据'), 'citation footer: shows 引用 2 条证据 (citations array path)', footer);
      checks.check(!footer.includes('本轮没有引用'), 'citation footer: no stale 本轮没有引用', footer);
      await page.locator('.assistant-meta').last().scrollIntoViewIfNeeded();
      await screenshot(page, checks, 'pf-08-citation-footer-1440.png', { note: 'citation footer fixed 1440 (shape replay)' });
      summary.screenshots.push('pf-08-citation-footer-1440.png');
      summary.ui.citation_footer = { footer, mechanism: 'Playwright route fulfil with done.citations=[5,6]' };
      await page.unroute('**/api/v1/decisions/*/simulate');
      return footer;
    });

    checks.check(diag.consoleErrors.length === 0, 'real UI: no console errors', diag.consoleErrors.slice(0, 3).join(' | '));
    checks.check(diag.pageErrors.length === 0, 'real UI: no page errors', diag.pageErrors.slice(0, 3).join(' | '));
    checks.check(diag.failedRequests.length === 0, 'real UI: no failed requests', diag.failedRequests.slice(0, 3).join(' | '));
    const external = diag.externalRequests.filter((url) => !url.includes('127.0.0.1') && !url.includes('localhost'));
    checks.check(external.length === 0, 'real UI: no external requests', external.slice(0, 3).join(' | '));
    summary.console = { errors: diag.consoleErrors.length, page_errors: diag.pageErrors.length, failed: diag.failedRequests.length, external: external.length };
  } finally {
    await context.close().catch(() => {});
  }

  // ---------------- mock-mode 402 + BYOK UI (no backend writes) ----------------
  const staticServer = await startStaticServer();
  const mockContext = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1, locale: 'zh-CN' });
  const mockPage = await mockContext.newPage();
  const mockDiag = collectDiagnostics(mockPage);
  try {
    await checks.stepAsync('ui mock: 402 dialog, BYOK modal, header-only key, retry', async () => {
      await mockPage.goto(`${staticServer.base}/?mock=1&quota=0#/home`, { waitUntil: 'domcontentloaded' });
      await mockPage.waitForSelector('#composer-input', { timeout: 20000 });
      await mockPage.waitForFunction(
        () => /0\/2/.test(document.querySelector('#quota-chip')?.textContent || ''),
        null,
        { timeout: 10000 },
      );
      await mockPage.fill('#composer-input', '预算4000元，家里养猫，想买一台带基站的扫地机器人，值不值得？');
      await mockPage.click('#composer-submit');
      await mockPage.waitForSelector('#clarify-form', { timeout: 15000 });
      const questions = await mockPage.locator('.clarify-q').count();
      for (let i = 0; i < questions; i += 1) {
        await mockPage.locator('.clarify-q').nth(i).locator('.chip').first().click();
      }
      await mockPage.click('#clarify-submit');
      await mockPage.waitForSelector('#quota-dialog[open]', { timeout: 20000 });
      const quotaCopy = (await mockPage.locator('#quota-message').textContent())?.trim();
      checks.check(quotaCopy === '2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用', 'mock 402: exact canonical quota message', quotaCopy);
      await screenshot(mockPage, checks, 'pf-08-quota402-1440.png', { note: 'mock 402 dialog 1440' });
      summary.screenshots.push('pf-08-quota402-1440.png');

      await mockPage.click('#quota-open-key');
      await mockPage.waitForSelector('#key-dialog[open]', { timeout: 5000 });
      const dialogCopy = (await mockPage.locator('#key-dialog').textContent()) || '';
      checks.check(dialogCopy.includes('localStorage') && dialogCopy.includes('X-DeepSeek-Key'), 'BYOK modal: explains local storage + header only');
      const sentinel = `sk-qa-ui-${crypto.randomBytes(6).toString('hex')}`;
      await mockPage.fill('#key-input', sentinel);
      await mockPage.click('#key-save');
      await mockPage.waitForFunction(
        () => /BYOK/.test(document.querySelector('#quota-chip')?.textContent || ''),
        null,
        { timeout: 10000 },
      );
      const stored = await mockPage.evaluate(() => localStorage.getItem('fzs.deepseekKey'));
      checks.check(stored === sentinel, 'BYOK: key stored only in localStorage');
      await mockPage.waitForFunction(
        () => {
          const button = document.querySelector('#retry-search');
          return button && !button.hidden;
        },
        null,
        { timeout: 5000 },
      );
      await mockPage.click('#retry-search');
      await mockPage.waitForFunction(
        () => document.querySelectorAll('.evidence-card').length >= 6,
        null,
        { timeout: 30000 },
      );
      await sleep(300);
      const log = await mockPage.evaluate(() =>
        (window.__FZS_MOCK__.requestLog || []).map((entry) => ({
          path: entry.path,
          hasKeyHeader: entry.hasKeyHeader,
          keyInUrl: entry.keyInUrl,
          keyInBody: entry.keyInBody,
        })),
      );
      const searches = log.filter((entry) => entry.path.endsWith('/search'));
      checks.check(searches.length >= 2, 'BYOK mock: 402 attempt + retry logged', String(searches.length));
      checks.check(searches.some((entry) => entry.hasKeyHeader), 'BYOK mock: retry carries X-DeepSeek-Key header');
      checks.check(searches.every((entry) => !entry.keyInUrl && !entry.keyInBody), 'BYOK mock: key never in URL or body');
      checks.check((await mockPage.locator('#quota-chip').textContent()).includes('BYOK'), 'BYOK mock: quota chip BYOK');
      await screenshot(mockPage, checks, 'pf-09-byok-search-1440.png', { note: 'mock BYOK retry success 1440' });
      summary.screenshots.push('pf-09-byok-search-1440.png');

      await mockPage.setViewportSize({ width: 400, height: 844 });
      await sleep(250);
      const sizes = await noHorizontalOverflow(mockPage);
      checks.check(overflowOk(sizes), 'mock BYOK 400: no horizontal overflow', `${sizes.scrollWidth}/${sizes.clientWidth}`);
      await mockPage.locator('.evidence-card').first().scrollIntoViewIfNeeded();
      await screenshot(mockPage, checks, 'pf-10-byok-search-400.png', { note: 'mock BYOK search 400' });
      summary.screenshots.push('pf-10-byok-search-400.png');
      summary.ui.byok_mock = { searches: searches.length, key_in_header: searches.some((entry) => entry.hasKeyHeader), key_leaks: searches.filter((entry) => entry.keyInUrl || entry.keyInBody).length };
      return `searches=${searches.length} header=${searches.some((entry) => entry.hasKeyHeader)}`;
    });

    checks.check(mockDiag.consoleErrors.length === 0, 'mock UI: no console errors', mockDiag.consoleErrors.slice(0, 3).join(' | '));
    checks.check(mockDiag.externalRequests.length === 0, 'mock UI: no external requests', mockDiag.externalRequests.slice(0, 3).join(' | '));
    summary.console.mock_errors = mockDiag.consoleErrors.length;
  } finally {
    await mockContext.close().catch(() => {});
    await new Promise((resolve) => staticServer.server.close(resolve));
    await browser.close().catch(() => {});
  }

  checks.meta.summary = summary;
  checks.write('results-postfreeze.json');
  fs.writeFileSync(path.join(EVIDENCE_DIR, 'postfreeze-summary.json'), `${JSON.stringify(summary, null, 2)}\n`, 'utf8');
  if (checks.failed) {
    console.log('\nFAILED:');
    for (const item of checks.items.filter((entry) => entry.status === 'FAIL')) console.log(`  - ${item.label}: ${item.detail}`);
    process.exitCode = 1;
  }
}

main().catch((error) => {
  console.error('POSTFREEZE RUN CRASHED');
  console.error(error.stack || error.message || String(error));
  checks.fail('fatal: postfreeze harness crashed', error);
  checks.write('results-postfreeze.json');
  process.exitCode = 1;
});

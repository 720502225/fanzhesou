#!/usr/bin/env node
// Full real-browser E2E acceptance against the live FanZheSou backend.
//
// Budget: one browser-created decision, one real search (Zhihu calls reported by the
// server), three real future-self rounds, one cache re-query (no upstream calls), one
// feedback write. No BYOK key is used. All evidence is written under qa/evidence.
//
// Run: node qa/tests/e2e-real.mjs
// Env: QA_BASE (default http://127.0.0.1:8080)

import fs from 'node:fs';
import path from 'node:path';
import crypto from 'node:crypto';
import {
  Checks,
  DEFAULT_BASE,
  EVIDENCE_DIR,
  PROJECT_ROOT,
  assert,
  nowIso,
  parseSseFrames,
  readTextSafe,
  relPath,
  request,
  sleep,
  walkFiles,
} from '../lib/util.mjs';
import {
  assertCleanDiagnostics,
  collectDiagnostics,
  installSidecarStub,
  launchBrowser,
  loadPlaywright,
  noHorizontalOverflow,
  overflowOk,
  screenshot,
} from '../lib/browser.mjs';

const BASE = DEFAULT_BASE;
const checks = new Checks('e2e-real', { base: BASE, started: nowIso() });
const NEW_DECISION = '预算4000元，家里养猫，想买一台带基站的扫地机器人，值不值得？';
const SLOP = ['很稳', '这话稳', '比刚才重', '行，', '我记下了', '收下了', '不催', '掂量', '睡吧', '声音没抖'];
const artifacts = { sse: [], screenshots: [] };

function runeLen(value) {
  return [...String(value || '')].length;
}

function citationsIn(text) {
  const out = new Set();
  for (const match of String(text || '').matchAll(/\[(\d+)\]/g)) out.add(Number(match[1]));
  return [...out].sort((a, b) => a - b);
}

function slopHits(text) {
  return SLOP.filter((phrase) => String(text || '').includes(phrase));
}

async function waitForCaptured(list, kind, previousCount, timeoutMs = 200000) {
  const started = Date.now();
  while (Date.now() - started < timeoutMs) {
    const matches = list.filter((entry) => entry.kind === kind);
    if (matches.length > previousCount) return matches[previousCount];
    await sleep(120);
  }
  throw new Error(`timed out waiting for ${kind} SSE capture #${previousCount + 1}`);
}

async function main() {
  const playwright = loadPlaywright();
  const { browser, executablePath } = await launchBrowser(playwright);
  const baseHost = new URL(BASE).hostname;
  const context = await browser.newContext({
    viewport: { width: 1440, height: 900 },
    deviceScaleFactor: 1,
    locale: 'zh-CN',
  });
  await installSidecarStub(context);
  const page = await context.newPage();
  const diag = collectDiagnostics(page);

  const sseCaptures = [];
  const apiResponses = [];
  const keyHeaderRequests = [];
  page.on('request', (req) => {
    const headers = req.headers();
    if (Object.keys(headers).some((name) => name.toLowerCase() === 'x-deepseek-key')) {
      keyHeaderRequests.push({ url: req.url(), method: req.method() });
    }
  });
  page.on('response', (resp) => {
    const req = resp.request();
    const url = resp.url();
    if (url.includes('/api/v1/')) {
      apiResponses.push({
        method: req.method(),
        url: url.replace(BASE, ''),
        status: resp.status(),
        contentType: resp.headers()['content-type'] || '',
        at: nowIso(),
      });
    }
    if (req.method() === 'POST' && /\/(search|simulate)$/.test(new URL(url).pathname)) {
      const kind = new URL(url).pathname.endsWith('/search') ? 'search' : 'simulate';
      sseCaptures.push({
        kind,
        url: url.replace(BASE, ''),
        status: resp.status(),
        headers: resp.headers(),
        bodyPromise: resp.text().catch((error) => `__BODY_ERROR__ ${error.message}`),
      });
    }
  });

  let decisionId = null;
  let searchCapture = null;
  let searchFrames = [];
  let clarifyJson = null;
  let feedbackJson = null;
  let cacheCapture = null;
  let cacheFrames = [];
  let simCaptures = [];
  const summary = {
    base: BASE,
    chromium: executablePath,
    decision_text: NEW_DECISION,
    clarify_questions: null,
    search: null,
    cache_requery: null,
    simulate: [],
    feedback: null,
    screenshots: [],
    budget: { zhihu_calls: 0, search_llm_calls: 0, simulate_calls: 0, clarify_calls: 0 },
    findings: [],
  };

  try {
    // ---------------- home ----------------
    await checks.stepAsync('home: loads real backend UI (no mock)', async () => {
      await page.goto(`${BASE}/`, { waitUntil: 'domcontentloaded' });
      await page.waitForSelector('#composer-input', { timeout: 20000 });
      await page.waitForSelector('.hot-card', { timeout: 20000 });
      await page.waitForFunction(
        () => {
          const chip = document.querySelector('#quota-chip');
          return chip && /免费\s*2\/2/.test(chip.textContent || '');
        },
        null,
        { timeout: 15000 },
      );
      const info = await page.evaluate(() => {
        const view = document.querySelector('.view');
        const rect = view ? view.getBoundingClientRect() : null;
        const css = getComputedStyle(document.documentElement);
        return {
          title: document.title,
          hotCards: document.querySelectorAll('.hot-card').length,
          quickChips: document.querySelectorAll('.quick-chip').length,
          quota: (document.querySelector('#quota-chip') || {}).textContent,
          mockHidden: document.querySelector('#mock-banner')?.hidden,
          viewWidth: rect ? rect.width : null,
          left: rect ? rect.left : null,
          right: rect ? window.innerWidth - rect.right : null,
          tokens: {
            canvas: getComputedStyle(document.body).backgroundColor,
            accent: css.getPropertyValue('--accent').trim(),
            text: css.getPropertyValue('--text').trim(),
            border: css.getPropertyValue('--border').trim(),
            reading: css.getPropertyValue('--reading-width').trim(),
          },
          iframes: document.querySelectorAll('iframe').length,
          frames: window.frames.length,
          overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth,
        };
      });
      checks.check(info.hotCards >= 3 && info.hotCards <= 8, 'home: 3–8 hot/evergreen cards', String(info.hotCards));
      checks.check(info.quickChips === 3, 'home: 3 evergreen quick chips', String(info.quickChips));
      checks.check(/免费\s*2\/2/.test(info.quota || ''), 'home: free quota chip 2/2', info.quota);
      checks.check(info.mockHidden === true, 'home: mock banner hidden on real backend');
      checks.check(info.viewWidth === 760, 'home: centered 760px reading column', String(info.viewWidth));
      checks.check(Math.abs(info.left - info.right) <= 1, 'home: column centered (equal margins)', `${info.left}/${info.right}`);
      checks.check(info.tokens.canvas === 'rgb(250, 249, 245)', 'home: canvas token #FAF9F5', info.tokens.canvas);
      checks.check(info.tokens.accent === '#D97757', 'home: Claude accent token #D97757', info.tokens.accent);
      checks.check(info.tokens.text === '#141413', 'home: text token #141413', info.tokens.text);
      checks.check(info.tokens.border === '#DEDCD1', 'home: border token #DEDCD1', info.tokens.border);
      checks.check(info.tokens.reading === '760px', 'home: --reading-width 760px');
      checks.check(info.iframes === 0 && info.frames === 0, 'home: no iframe in document', `iframes=${info.iframes} frames=${info.frames}`);
      checks.check(info.overflow <= 1, 'home: no horizontal overflow at 1440', String(info.overflow));
      await screenshot(page, checks, 'e2e-01-home-1440.png', { note: 'real backend home 1440' });
      summary.screenshots.push('e2e-01-home-1440.png');
      return `hot=${info.hotCards} quota=${info.quota}`;
    });

    // ---------------- clarify ----------------
    await checks.stepAsync('clarify: real DeepSeek questions and chips', async () => {
      await page.fill('#composer-input', NEW_DECISION);
      const clarifyPromise = page.waitForResponse(
        (resp) => resp.url().endsWith('/api/v1/decisions/clarify') && resp.request().method() === 'POST',
        { timeout: 150000 },
      );
      await page.click('#composer-submit');
      await page.waitForSelector('#clarify-form', { timeout: 150000 });
      const resp = await clarifyPromise;
      checks.check(resp.status() === 200, 'clarify: HTTP 200', String(resp.status()));
      clarifyJson = await resp.json();
      decisionId = clarifyJson.decision_id;
      checks.check(/^[0-9a-f-]{36}$/i.test(decisionId || ''), 'clarify: UUID decision_id', String(decisionId));
      const questions = clarifyJson.questions || [];
      checks.check(questions.length >= 2 && questions.length <= 3, 'clarify: 2–3 questions', String(questions.length));
      const chipCounts = [];
      for (const q of questions) {
        chipCounts.push((q.chips || []).length);
        checks.check(q.allow_extra === true, `clarify: ${q.id} allow_extra=true`);
      }
      checks.check(chipCounts.every((n) => n >= 3 && n <= 4), 'clarify: each question has 3–4 chips', chipCounts.join(','));
      checks.check(questions.every((q) => runeLen(q.text) <= 120), 'clarify: question text <=120 runes');
      const copy = questions.map((q) => `${q.text} ${(q.chips || []).join(' ')}`).join(' ');
      checks.check(slopHits(copy).length === 0, 'clarify: generated copy passes anti-slop scan', slopHits(copy).join(','));
      checks.check(
        clarifyJson.quota?.mode === 'free' && clarifyJson.quota?.remaining === 2 && clarifyJson.quota?.limit === 2,
        'clarify: free quota untouched 2/2',
        JSON.stringify(clarifyJson.quota),
      );
      checks.check(clarifyJson.oauth_enabled === false, 'clarify: oauth_enabled=false');
      summary.clarify_questions = questions.length;
      summary.budget.clarify_calls = 1;
      const uiQuestions = await page.locator('.clarify-q').count();
      checks.check(uiQuestions === questions.length, 'clarify: UI rendered every question', `${uiQuestions}/${questions.length}`);
      await screenshot(page, checks, 'e2e-02-clarify-1440.png', { note: 'real DeepSeek clarify 1440' });
      summary.screenshots.push('e2e-02-clarify-1440.png');
      return `questions=${questions.length} chips=${chipCounts.join('/')}`;
    });

    if (!decisionId) throw new Error('clarify did not yield a decision id');

    // ---------------- search SSE ----------------
    const searchCountBefore = sseCaptures.filter((entry) => entry.kind === 'search').length;
    await checks.stepAsync('search: start real dual-track search from clarify', async () => {
      const questions = page.locator('.clarify-q');
      const count = await questions.count();
      for (let i = 0; i < count; i += 1) {
        const chips = questions.nth(i).locator('.chip');
        checks.check((await chips.count()) >= 3, `clarify UI: question ${i + 1} has >=3 chips`);
        await chips.first().click();
      }
      await page.click('#clarify-submit');
      await page.waitForURL(/#\/search\//, { timeout: 20000 });
      searchCapture = await waitForCaptured(sseCaptures, 'search', searchCountBefore, 200000);
      checks.check(searchCapture.status === 200, 'search: SSE HTTP 200', String(searchCapture.status));
      checks.check(
        (searchCapture.headers['content-type'] || '').includes('text/event-stream'),
        'search: Content-Type text/event-stream',
        searchCapture.headers['content-type'],
      );
      checks.check(searchCapture.headers['x-accel-buffering'] === 'no', 'search: X-Accel-Buffering no');
      checks.check(Boolean(searchCapture.headers['x-decision-id']), 'search: X-Decision-ID header present');
      await page.waitForFunction(
        () => document.querySelectorAll('.evidence-card').length >= 6,
        null,
        { timeout: 180000 },
      );
      await page.waitForFunction(
        () => {
          const status = document.querySelector('#search-status');
          return status && (status.textContent || '').includes('反搜完成');
        },
        null,
        { timeout: 180000 },
      );
      const body = await searchCapture.bodyPromise;
      checks.check(!String(body).startsWith('__BODY_ERROR__'), 'search: SSE body captured for evidence');
      const artifact = path.join(EVIDENCE_DIR, 'real-sse-search-1.txt');
      fs.writeFileSync(artifact, String(body), 'utf8');
      artifacts.sse.push(relPath(artifact));
      checks.addArtifact(artifact, 'first real search SSE');
      return `${(String(body).length / 1024).toFixed(1)} KiB`;
    });

    await checks.stepAsync('search: SSE event contract (meta/stages/dataset/evidence/regret/exit/done)', async () => {
      const body = await searchCapture.bodyPromise;
      searchFrames = parseSseFrames(String(body));
      const events = searchFrames.map((frame) => frame.event);
      checks.check(events[0] === 'meta', 'search SSE: first event meta', events[0]);
      for (const stage of ['dataset', 'zhihu', 'global', 'compose', 'verify']) {
        checks.check(
          searchFrames.some((frame) => frame.event === 'stage' && frame.data?.stage === stage),
          `search SSE: stage ${stage} present`,
        );
      }
      checks.check(searchFrames.some((frame) => frame.event === 'dataset'), 'search SSE: dataset event');
      checks.check(searchFrames.some((frame) => frame.event === 'evidence'), 'search SSE: evidence event');
      checks.check(searchFrames.some((frame) => frame.event === 'regret'), 'search SSE: regret event');
      checks.check(searchFrames.some((frame) => frame.event === 'exit_cost'), 'search SSE: exit_cost event');
      const done = searchFrames.find((frame) => frame.event === 'done')?.data;
      checks.check(Boolean(done), 'search SSE: done event');
      checks.check(done?.decision_id === decisionId, 'search SSE: done decision_id matches');
      const meta = searchFrames.find((frame) => frame.event === 'meta')?.data;
      checks.check(meta?.mode === 'free', 'search SSE meta: mode=free');
      checks.check(meta?.quota_remaining === 1, 'search SSE meta: quota_remaining=1 after charge', String(meta?.quota_remaining));
      checks.check(typeof done?.elapsed_ms === 'number' && done.elapsed_ms > 0, 'search SSE done: elapsed_ms present');
      checks.check(Number.isInteger(done?.llm_calls), 'search SSE done: llm_calls integer', String(done?.llm_calls));
      checks.check(Number.isInteger(done?.zhihu_calls), 'search SSE done: zhihu_calls integer', String(done?.zhihu_calls));
      checks.check(done?.cache_hit === false, 'search SSE done: first search cache_hit=false');
      checks.check(done?.quota_remaining === 1, 'search SSE done: quota_remaining=1 after charge', String(done?.quota_remaining));
      checks.check(done?.zhihu_calls <= 12, 'budget: first search Zhihu calls <=12', String(done?.zhihu_calls));
      summary.search = {
        elapsed_ms: done?.elapsed_ms,
        evidence_count: done?.evidence_count,
        llm_calls: done?.llm_calls,
        zhihu_calls: done?.zhihu_calls,
        cache_hit: done?.cache_hit,
        quota_remaining: done?.quota_remaining,
      };
      summary.budget.zhihu_calls += Number(done?.zhihu_calls) || 0;
      summary.budget.search_llm_calls += Number(done?.llm_calls) || 0;

      const cards = searchFrames.filter((frame) => frame.event === 'evidence').flatMap((frame) => frame.data?.cards || []);
      const unique = new Map(cards.map((card) => [card.n, card]));
      const cardList = [...unique.values()].sort((a, b) => a.n - b.n);
      checks.check(cardList.length >= 6 && cardList.length <= 10, 'evidence: 6–10 cards', String(cardList.length));
      checks.check(cardList.every((card) => /^https:\/\//.test(card.url)), 'evidence: every card URL is https');
      checks.check(
        cardList.every((card) => ['zhihu', 'global', 'github', 'official'].includes(card.source_type)),
        'evidence: source_type in contract enum',
      );
      checks.check(
        cardList.every((card) => runeLen(card.content_text) <= 1600),
        'evidence: content_text <=1600 runes',
      );
      checks.check(
        cardList.every((card) => (card.comments || []).length <= 3),
        'evidence: comments <=3 samples',
      );
      checks.check(new Set(cardList.map((card) => card.url)).size === cardList.length, 'evidence: dedup by URL');
      checks.check(new Set(cardList.map((card) => card.n)).size === cardList.length, 'evidence: unique card indexes');

      const dataset = searchFrames.find((frame) => frame.event === 'dataset')?.data;
      checks.check(Number.isInteger(dataset?.total), 'dataset: total integer');
      checks.check(dataset?.total === 1, 'dataset: same-topic real feedback total=1', String(dataset?.total));
      checks.check(typeof dataset?.regret_ratio === 'number', 'dataset: regret_ratio number', String(dataset?.regret_ratio));
      checks.check(typeof dataset?.avg_exit_cost_cny === 'number', 'dataset: avg_exit_cost_cny number');
      checks.check(Array.isArray(dataset?.quotes), 'dataset: quotes array');
      checks.check((dataset?.quotes || []).length > 0, 'dataset: quote sample present');

      const regrets = searchFrames.find((frame) => frame.event === 'regret')?.data?.points || [];
      checks.check(regrets.length >= 3 && regrets.length <= 4, 'regret: 3–4 points', String(regrets.length));
      const validIndexes = new Set(cardList.map((card) => card.n));
      const citationOk = regrets.every(
        (point) => Array.isArray(point.citations) && point.citations.length > 0 && point.citations.every((n) => validIndexes.has(n)),
      );
      checks.check(citationOk, 'regret: every point cites real evidence indexes');
      const regretSlop = slopHits(regrets.map((point) => `${point.title} ${point.detail}`).join(' '));
      checks.check(regretSlop.length === 0, 'regret: passes anti-slop scan', regretSlop.join(','));

      const exit = searchFrames.find((frame) => frame.event === 'exit_cost')?.data;
      checks.check(Boolean(exit?.money && exit?.time && exit?.effort), 'exit_cost: money/time/effort all populated');
      checks.check(slopHits(`${exit?.money} ${exit?.time} ${exit?.effort} ${exit?.notes}`).length === 0, 'exit_cost: passes anti-slop scan');

      checks.check(done?.evidence_count === cardList.length, 'search SSE done: evidence_count matches cards', `${done?.evidence_count}/${cardList.length}`);
      summary.search.cards = cardList.length;
      summary.search.regret_points = regrets.length;
      summary.search.dataset_total = dataset?.total;
      return `cards=${cardList.length} regret=${regrets.length} zhihu=${done?.zhihu_calls} llm=${done?.llm_calls} ${done?.elapsed_ms}ms`;
    });

    await checks.stepAsync('search UI: cards, stages, regret, exit, citations render', async () => {
      const cards = await page.locator('.evidence-card').count();
      checks.check(cards >= 6 && cards <= 10, 'search UI: 6–10 evidence cards', String(cards));
      checks.check((await page.locator('.stage-item').count()) >= 5, 'search UI: five stage rows');
      checks.check((await page.locator('.stage-item.is-done').count()) >= 4, 'search UI: stages show completed');
      const regretCount = await page.locator('.regret-point').count();
      checks.check(regretCount >= 3 && regretCount <= 4, 'search UI: 3–4 regret points', String(regretCount));
      checks.check((await page.locator('.exit-cell').count()) === 3, 'search UI: exactly 3 exit-cost columns');
      checks.check((await page.locator('.cite-chip').count()) >= 3, 'search UI: clickable citation chips');
      checks.check((await page.locator('.dataset-strip .dataset-value').first().textContent())?.trim() === '1', 'search UI: dataset total displays 1');
      checks.check((await page.locator('#stop-search').isHidden()), 'search UI: stop button hidden after completion');
      await page.locator('.evidence-card').first().scrollIntoViewIfNeeded();
      await page.evaluate(() => window.scrollBy(0, -120));
      await screenshot(page, checks, 'e2e-03-search-top-1440.png', { note: 'real search results 1440' });
      summary.screenshots.push('e2e-03-search-top-1440.png');
      await page.locator('#regret-slot').scrollIntoViewIfNeeded();
      await page.evaluate(() => window.scrollBy(0, -100));
      await screenshot(page, checks, 'e2e-04-regret-exit-1440.png', { note: 'real regret points + exit cost 1440' });
      summary.screenshots.push('e2e-04-regret-exit-1440.png');
      return `cards=${cards} regret=${regretCount}`;
    });

    // ---------------- reader + sidecar ----------------
    if (!searchCapture) throw new Error('search capture missing; reader/sidecar cannot proceed');
    const searchBody = await searchCapture.bodyPromise;
    const searchFrames2 = parseSseFrames(String(searchBody));
    const cardsData = searchFrames2
      .filter((frame) => frame.event === 'evidence')
      .flatMap((frame) => frame.data?.cards || []);
    const uniqueCards = [...new Map(cardsData.map((card) => [card.n, card])).values()].sort((a, b) => a.n - b.n);
    const zhihuCards = uniqueCards.filter((card) => /^https:\/\/www\.zhihu\.com\//.test(card.url));

    await checks.stepAsync('reader: split pane, real ContentText, citation jump, no iframe', async () => {
      checks.check(zhihuCards.length > 0, 'reader: at least one clean zhihu card', String(zhihuCards.length));
      const target = zhihuCards[0];
      await page.locator(`.evidence-card [data-open-card="${target.n}"]`).first().click();
      await page.waitForFunction(
        () => document.querySelector('#reader')?.getAttribute('aria-hidden') === 'false',
        null,
        { timeout: 8000 },
      );
      await page.waitForSelector('.workbench.is-split', { timeout: 8000 });
      await sleep(380);
      const reader = await page.evaluate(() => {
        const readerEl = document.querySelector('#reader');
        const count = document.querySelector('#reader-count')?.textContent?.trim();
        const content = document.querySelector('.reader-content')?.textContent?.trim() || '';
        const body = document.querySelector('.reader-body')?.textContent?.trim() || '';
        const ratio = document.querySelector('.main-col').getBoundingClientRect().width / window.innerWidth;
        return {
          count,
          contentLength: content.length,
          bodyLength: body.length,
          ratio,
          iframes: document.querySelectorAll('iframe').length,
          frames: window.frames.length,
          sidecarLabel: document.querySelector('#reader-sidecar-label')?.textContent?.trim(),
          position: getComputedStyle(readerEl).position,
        };
      });
      checks.check(reader.position !== 'fixed', 'reader: 1440 uses split pane (not mobile sheet)', reader.position);
      checks.check(reader.ratio > 0.38 && reader.ratio < 0.52, 'reader: left pane ~44%', reader.ratio.toFixed(3));
      checks.check(reader.count?.startsWith(`${target.n} /`), 'reader: shows cited card index', reader.count);
      checks.check(reader.contentLength > 40, 'reader: renders real ContentText', String(reader.contentLength));
      checks.check(reader.iframes === 0 && reader.frames === 0, 'reader: no iframe', `iframes=${reader.iframes} frames=${reader.frames}`);
      checks.check(reader.sidecarLabel === '在右侧附属窗口打开知乎原页（保持登录态）', 'reader: exact sidecar label');
      await screenshot(page, checks, 'e2e-05-reader-split-1440.png', { note: 'real evidence split reader 1440' });
      summary.screenshots.push('e2e-05-reader-split-1440.png');
      return `${target.n}/${uniqueCards.length} content=${reader.contentLength} ratio=${reader.ratio.toFixed(2)}`;
    });

    await checks.stepAsync('sidecar: named fanzhesou_zhihu_sidecar window.open reuse + geometry', async () => {
      await page.locator('#reader-sidecar-open').click();
      await sleep(200);
      let calls = await page.evaluate(() => window.__fzsSidecarCalls || []);
      checks.check(calls.length >= 1, 'sidecar: window.open called');
      const first = calls[0];
      checks.check(first?.name === 'fanzhesou_zhihu_sidecar', 'sidecar: exact window name', first?.name);
      checks.check(/^https:\/\/www\.zhihu\.com\//.test(first?.url || ''), 'sidecar: validated https zhihu URL', first?.url);
      checks.check(/width=\d+/.test(first?.features || '') && /height=\d+/.test(first?.features || ''), 'sidecar: explicit width/height', first?.features);
      checks.check(/left=-?\d+/.test(first?.features || '') && /top=-?\d+/.test(first?.features || ''), 'sidecar: explicit left/top position', first?.features);
      checks.check(!/noopener|noreferrer/i.test(first?.features || ''), 'sidecar: opener relationship preserved');
      const focusCount = await page.evaluate(() => window.__fzsSidecarFocus || 0);
      checks.check(focusCount >= 1, 'sidecar: opened window receives focus');

      // Open a different zhihu card and reuse the same named window.
      const target2 = zhihuCards[1] || zhihuCards[0];
      await page.locator(`.evidence-card [data-open-card="${target2.n}"]`).first().click();
      await sleep(250);
      await page.locator('#reader-sidecar-open').click();
      await sleep(200);
      calls = await page.evaluate(() => window.__fzsSidecarCalls || []);
      checks.check(calls.length >= 2, 'sidecar: second open recorded', String(calls.length));
      checks.check(
        calls.every((call) => call.name === 'fanzhesou_zhihu_sidecar'),
        'sidecar: every zhihu open reuses the same named window',
        calls.map((call) => call.name).join(','),
      );
      summary.sidecar = { calls: calls.length, names: [...new Set(calls.map((call) => call.name))], features: first.features };
      return `${calls.length} calls name=${first.name}`;
    });

    // close reader before chat
    await page.locator('#reader-close').click();
    await page.waitForFunction(
      () => document.querySelector('#reader')?.getAttribute('aria-hidden') === 'true',
      null,
      { timeout: 8000 },
    );

    // ---------------- 3-round simulation ----------------
    await checks.stepAsync('future self: 3 real rounds with citations', async () => {
      await page.click('#to-future');
      await page.waitForSelector('#chat-input', { timeout: 15000 });
      checks.check((await page.locator('.round-dot').count()) === 3, 'future: 3-round meter');
      checks.check((await page.locator('.suggest-chip').count()) === 3, 'future: 3 suggested prompts');
      const roundData = [];
      for (let round = 1; round <= 3; round += 1) {
        await page.waitForFunction(
          () => Array.from(document.querySelectorAll('.suggest-chip')).some((button) => !button.disabled),
          null,
          { timeout: 20000 },
        );
        const before = sseCaptures.filter((entry) => entry.kind === 'simulate').length;
        const chips = page.locator('.suggest-chip:not([disabled])');
        await chips.first().click();
        const capture = await waitForCaptured(sseCaptures, 'simulate', before, 150000);
        checks.check(capture.status === 200, `future round ${round}: SSE HTTP 200`, String(capture.status));
        const body = await capture.bodyPromise;
        const artifact = path.join(EVIDENCE_DIR, `real-sse-sim-${round}.txt`);
        fs.writeFileSync(artifact, String(body), 'utf8');
        artifacts.sse.push(relPath(artifact));
        checks.addArtifact(artifact, `real simulate round ${round} SSE`);
        const frames = parseSseFrames(String(body));
        const meta = frames.find((frame) => frame.event === 'meta')?.data;
        const tokens = frames.filter((frame) => frame.event === 'token');
        const done = frames.find((frame) => frame.event === 'done')?.data;
        checks.check(meta?.round === round, `future round ${round}: meta.round`, String(meta?.round));
        checks.check(tokens.length >= 2, `future round ${round}: streamed token events`, String(tokens.length));
        checks.check(typeof done?.reply === 'string' && runeLen(done.reply) >= 60 && runeLen(done.reply) <= 140, `future round ${round}: reply 60–140 Chinese chars`, String(runeLen(done?.reply)));
        const cites = citationsIn(done?.reply);
        checks.check(cites.length >= 1 && cites.length <= 2, `future round ${round}: 1–2 bracket citations`, cites.join(','));
        const valid = new Set(uniqueCards.map((card) => card.n));
        checks.check(cites.every((n) => valid.has(n)), `future round ${round}: citations map to real cards`, cites.join(','));
        checks.check(slopHits(done.reply).length === 0, `future round ${round}: passes anti-slop`, slopHits(done?.reply).join(','));
        checks.check(done?.quota_remaining === 1, `future round ${round}: quota unchanged (1)`, String(done?.quota_remaining));
        await page.waitForFunction(
          (expected) => document.querySelectorAll('.assistant-meta').length >= expected,
          round,
          { timeout: 30000 },
        );
        const metaText = await page.locator('.assistant-meta').nth(round - 1).textContent();
        const visibleCiteChips = await page.locator('.chat-msg .cite-chip').count();
        checks.check(visibleCiteChips >= 1, `future round ${round}: UI renders clickable citation chips`, String(visibleCiteChips));
        roundData.push({
          round,
          reply_runes: runeLen(done?.reply),
          citations: cites,
          token_events: tokens.length,
          ui_cite_chips: visibleCiteChips,
          ui_meta_text: (metaText || '').trim(),
          citations_done: done?.citations_done,
        });
        summary.simulate = roundData;
        summary.budget.simulate_calls += 1;
        summary.budget.zhihu_calls += 0;
      }
      checks.check((await page.locator('#outcome-dissuaded').isVisible()), 'future: outcome CTA visible after 3 rounds');
      await page.locator('.chat-shell').scrollIntoViewIfNeeded();
      await screenshot(page, checks, 'e2e-06-future-1440.png', { note: 'real 3-round future self 1440' });
      summary.screenshots.push('e2e-06-future-1440.png');
      await page.locator('#future-cta').scrollIntoViewIfNeeded();
      await page.evaluate(() => window.scrollBy(0, -80));
      await screenshot(page, checks, 'e2e-07-future-cta-1440.png', { note: '3-round completion CTA 1440' });
      summary.screenshots.push('e2e-07-future-cta-1440.png');

      // citation inside a chat reply opens the reader for a real card
      const chatCite = page.locator('.chat-msg .cite-chip').first();
      if (await chatCite.count()) {
        const citeN = await chatCite.getAttribute('data-cite-n');
        await chatCite.click();
        await page.waitForFunction(
          () => document.querySelector('#reader')?.getAttribute('aria-hidden') === 'false',
          null,
          { timeout: 5000 },
        );
        const readerCount = (await page.locator('#reader-count').textContent())?.trim();
        checks.check(readerCount?.startsWith(`${citeN} /`), 'future: chat citation opens cited card', `${citeN} vs ${readerCount}`);
        await page.locator('#reader-close').click();
      } else {
        checks.fail('future: chat citation opens cited card', new Error('no cite chip found'));
      }
      return roundData.map((r) => `r${r.round}:${r.reply_runes}字/${r.citations.join('+')}/${r.token_events}tok`).join(' ');
    });

    // ---------------- same-decision cache re-query (API, no new zhihu) ----------------
    await checks.stepAsync('cache: same-decision re-query hits 6h cache with 0 new Zhihu calls', async () => {
      const answers = await page.evaluate((id) => {
        const raw = sessionStorage.getItem('fzs.state.v1');
        if (!raw) return null;
        const parsed = JSON.parse(raw);
        return parsed?.decisions?.[id]?.answers || null;
      }, decisionId);
      checks.check(Array.isArray(answers) && answers.length >= 2, 'cache: stored answers available');
      const result = await page.evaluate(
        async ({ id, answers }) => {
          const response = await fetch(`/api/v1/decisions/${encodeURIComponent(id)}/search`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', Accept: 'text/event-stream' },
            body: JSON.stringify({ answers, include_collections: false, regenerate: false }),
          });
          const text = await response.text();
          return {
            status: response.status,
            contentType: response.headers.get('content-type'),
            headers: {
              'x-accel-buffering': response.headers.get('x-accel-buffering'),
              'x-decision-id': response.headers.get('x-decision-id'),
              'cache-control': response.headers.get('cache-control'),
            },
            text,
          };
        },
        { id: decisionId, answers },
      );
      checks.check(result.status === 200, 'cache: re-query HTTP 200', String(result.status));
      checks.check((result.contentType || '').includes('text/event-stream'), 'cache: re-query is SSE', result.contentType);
      checks.check(result.headers['x-accel-buffering'] === 'no', 'cache: X-Accel-Buffering no');
      checks.check(Boolean(result.headers['x-decision-id']), 'cache: X-Decision-ID present');
      const artifact = path.join(EVIDENCE_DIR, 'real-sse-search-cache.txt');
      fs.writeFileSync(artifact, result.text, 'utf8');
      artifacts.sse.push(relPath(artifact));
      checks.addArtifact(artifact, 'same-decision cache re-query SSE');
      cacheFrames = parseSseFrames(result.text);
      const done = cacheFrames.find((frame) => frame.event === 'done')?.data;
      const dataset = cacheFrames.find((frame) => frame.event === 'dataset')?.data;
      const evidence = cacheFrames.filter((frame) => frame.event === 'evidence').flatMap((frame) => frame.data?.cards || []);
      checks.check(done?.cache_hit === true, 'cache: done cache_hit=true', String(done?.cache_hit));
      checks.check(done?.zhihu_calls === 0, 'cache: done zhihu_calls=0 (no new Zhihu calls)', String(done?.zhihu_calls));
      checks.check(done?.llm_calls === 0, 'cache: done llm_calls=0', String(done?.llm_calls));
      checks.check(done?.evidence_count === summary.search?.cards, 'cache: same evidence count', `${done?.evidence_count}/${summary.search?.cards}`);
      checks.check(evidence.length === summary.search?.cards, 'cache: evidence cards replayed', String(evidence.length));
      checks.check(dataset?.total === 1, 'cache: dataset total still 1', String(dataset?.total));
      checks.check(done?.quota_remaining === 1, 'cache: quota not double-charged', String(done?.quota_remaining));
      cacheCapture = { done, dataset, frames: cacheFrames };
      summary.cache_requery = {
        status: result.status,
        cache_hit: done?.cache_hit,
        zhihu_calls: done?.zhihu_calls,
        llm_calls: done?.llm_calls,
        evidence_count: done?.evidence_count,
        dataset_total: dataset?.total,
        quota_remaining: done?.quota_remaining,
      };
      summary.budget.zhihu_calls += Number(done?.zhihu_calls) || 0;
      summary.budget.search_llm_calls += Number(done?.llm_calls) || 0;
      return `cache=${done?.cache_hit} zhihu=${done?.zhihu_calls} llm=${done?.llm_calls} dataset=${dataset?.total}`;
    });

    await checks.stepAsync('cache: UI dataset still shows 1 and no error state', async () => {
      await page.goto(`${BASE}/#/search/${encodeURIComponent(decisionId)}`, { waitUntil: 'domcontentloaded' });
      await page.waitForSelector('.evidence-card', { timeout: 20000 });
      const value = (await page.locator('.dataset-strip .dataset-value').first().textContent())?.trim();
      checks.check(value === '1', 'cache UI: dataset value is 1', value);
      checks.check((await page.locator('.evidence-card').count()) === summary.search?.cards, 'cache UI: evidence cards remain');
      await page.locator('.dataset-strip').scrollIntoViewIfNeeded();
      await page.evaluate(() => window.scrollBy(0, -110));
      await screenshot(page, checks, 'e2e-08-cache-requery-1440.png', { note: 'same-decision cache re-query, dataset=1' });
      summary.screenshots.push('e2e-08-cache-requery-1440.png');
      return `dataset=${value}`;
    });

    // ---------------- outcome + archive + feedback ----------------
    await checks.stepAsync('archive: outcome dissuaded writes real archive', async () => {
      await page.goto(`${BASE}/#/future/${encodeURIComponent(decisionId)}`, { waitUntil: 'domcontentloaded' });
      await page.waitForSelector('#outcome-dissuaded', { timeout: 15000 });
      const outcomePromise = page.waitForResponse(
        (resp) => /\/api\/v1\/decisions\/[^/]+\/outcome$/.test(resp.url()) && resp.request().method() === 'POST',
        { timeout: 20000 },
      );
      await page.click('#outcome-dissuaded');
      const resp = await outcomePromise;
      checks.check(resp.status() === 200, 'archive: outcome HTTP 200', String(resp.status()));
      await page.waitForURL(/#\/archive\//, { timeout: 15000 });
      await page.waitForSelector('#feedback-form', { timeout: 15000 });
      checks.check((await page.locator('.outcome-badge.is-dissuaded').count()) >= 1, 'archive: dissuaded badge rendered');
      checks.check((await page.locator('.archive-section').count()) >= 3, 'archive: evidence/regret/feedback sections');
      await page.locator('#view-title').scrollIntoViewIfNeeded();
      await screenshot(page, checks, 'e2e-09-archive-1440.png', { note: 'real outcome archive 1440' });
      summary.screenshots.push('e2e-09-archive-1440.png');
      return 'dissuaded';
    });

    await checks.stepAsync('feedback: real write accepted + success state', async () => {
      await page.selectOption('#fb-verdict', 'regret_heavy');
      await page.fill('#fb-topic', '扫地机器人');
      await page.fill('#fb-usage', '3个月');
      await page.fill('#fb-cost', '1200');
      await page.fill('#fb-cost-detail', '转卖折价 + 耗材 + 基站清理');
      await page.fill(
        '#fb-complaint',
        '养猫家庭别只看吸力。滚刷缠毛、基站清洗盘发霉、拖布不晾会发闷，这些是每天的真成本；边角还是得自己补。',
      );
      const feedbackPromise = page.waitForResponse(
        (resp) =>
          resp.request().method() === 'POST' &&
          /\/api\/v1\/(?:decisions\/[^/]+\/feedback|feedback)$/.test(new URL(resp.url()).pathname),
        { timeout: 30000 },
      );
      await page.click('#fb-submit');
      const resp = await feedbackPromise;
      checks.check(resp.status() === 200, 'feedback: POST HTTP 200', String(resp.status()));
      feedbackJson = await resp.json();
      checks.check(feedbackJson?.ok === true, 'feedback: ok=true');
      checks.check(feedbackJson?.stats?.total >= 1, 'feedback: stats returned after write', String(feedbackJson?.stats?.total));
      await page.waitForSelector('#feedback-success', { timeout: 15000 });
      checks.check((await page.locator('#feedback-success').count()) === 1, 'feedback: success panel rendered');
      await page.locator('#feedback-section').scrollIntoViewIfNeeded();
      await page.evaluate(() => window.scrollBy(0, -90));
      await screenshot(page, checks, 'e2e-10-feedback-success-1440.png', { note: 'real feedback submitted 1440' });
      summary.screenshots.push('e2e-10-feedback-success-1440.png');
      summary.feedback = {
        id: feedbackJson?.feedback?.id,
        topic: feedbackJson?.feedback?.topic,
        verdict: feedbackJson?.feedback?.verdict,
        stats: feedbackJson?.stats,
      };
      return `topic=${feedbackJson?.feedback?.topic} stats.total=${feedbackJson?.stats?.total}`;
    });

    await checks.stepAsync('community: real feedback stats and same-topic query', async () => {
      await page.click('#nav-community');
      await page.waitForURL(/#\/community/, { timeout: 15000 });
      await page.waitForFunction(
        () => document.querySelectorAll('.feedback-card').length >= 3,
        null,
        { timeout: 20000 },
      );
      const stats = await page.locator('.stat-value').allTextContents();
      checks.check(stats.length === 3, 'community: 3 aggregate stat cells', String(stats.length));
      await page.fill('#community-query', '扫地机器人');
      await page.locator('#community-filter button[type="submit"]').click();
      await page.waitForFunction(
        () =>
          (document.querySelector('#community-status')?.textContent || '').includes('2 条反馈') &&
          document.querySelectorAll('.feedback-card').length === 2,
        null,
        { timeout: 15000 },
      );
      const cards = await page.locator('.feedback-card').count();
      checks.check(cards >= 2, 'community: same-topic query returns >=2 feedback rows', String(cards));
      const statusText = (await page.locator('#community-status').textContent())?.trim();
      checks.check(/2\s*条反馈/.test(statusText || ''), 'community: query reports 2 条反馈', statusText);
      await screenshot(page, checks, 'e2e-11-community-1440.png', { note: 'real feedback stats 1440' });
      summary.screenshots.push('e2e-11-community-1440.png');
      return `stats=${stats.join('/')} cards=${cards}`;
    });

    // ---------------- 400 responsive ----------------
    await checks.stepAsync('400px: search results no horizontal overflow', async () => {
      await page.setViewportSize({ width: 400, height: 844 });
      await page.goto(`${BASE}/#/search/${encodeURIComponent(decisionId)}`, { waitUntil: 'domcontentloaded' });
      await page.waitForSelector('.evidence-card', { timeout: 20000 });
      await sleep(250);
      const sizes = await noHorizontalOverflow(page);
      checks.check(overflowOk(sizes), '400 search: no horizontal overflow', `${sizes.scrollWidth}/${sizes.clientWidth}`);
      checks.check((await page.locator('.evidence-card').count()) >= 6, '400 search: evidence cards still render');
      await page.locator('.evidence-card').first().scrollIntoViewIfNeeded();
      await page.evaluate(() => window.scrollBy(0, -60));
      await screenshot(page, checks, 'e2e-12-mobile-search-400.png', { note: 'real search 400px' });
      summary.screenshots.push('e2e-12-mobile-search-400.png');
      return `${sizes.scrollWidth}/${sizes.clientWidth}`;
    });

    await checks.stepAsync('400px: evidence reader is a full-viewport sheet, no iframe', async () => {
      await page.locator('.evidence-card [data-open-card]').first().click();
      await page.waitForFunction(
        () => document.querySelector('.reader')?.classList.contains('is-sheet-open'),
        null,
        { timeout: 8000 },
      );
      const sheet = await page.evaluate(() => {
        const reader = document.querySelector('.reader');
        const style = getComputedStyle(reader);
        const rect = reader.getBoundingClientRect();
        return {
          position: style.position,
          hasSheet: document.body.classList.contains('has-sheet'),
          width: rect.width,
          height: rect.height,
          viewport: window.innerWidth,
          viewportHeight: window.innerHeight,
          iframes: document.querySelectorAll('iframe').length,
          frames: window.frames.length,
        };
      });
      checks.check(sheet.position === 'fixed', '400 reader: fixed overlay', sheet.position);
      checks.check(sheet.hasSheet, '400 reader: background scroll locked');
      checks.check(sheet.width >= sheet.viewport - 2 && sheet.height >= sheet.viewportHeight - 2, '400 reader: covers viewport', `${sheet.width}x${sheet.height}`);
      checks.check(sheet.iframes === 0 && sheet.frames === 0, '400 reader: no iframe', `iframes=${sheet.iframes} frames=${sheet.frames}`);
      await screenshot(page, checks, 'e2e-13-mobile-reader-400.png', { note: 'real reader sheet 400px' });
      summary.screenshots.push('e2e-13-mobile-reader-400.png');
      await page.click('#reader-close');
      return `${sheet.width}x${sheet.height}`;
    });

    await checks.stepAsync('400px: archive detail no horizontal overflow', async () => {
      await page.goto(`${BASE}/#/archive/${encodeURIComponent(decisionId)}`, { waitUntil: 'domcontentloaded' });
      await page.waitForSelector('#feedback-success', { timeout: 20000 });
      await sleep(200);
      const sizes = await noHorizontalOverflow(page);
      checks.check(overflowOk(sizes), '400 archive: no horizontal overflow', `${sizes.scrollWidth}/${sizes.clientWidth}`);
      await screenshot(page, checks, 'e2e-14-mobile-archive-400.png', { note: 'real archive 400px' });
      summary.screenshots.push('e2e-14-mobile-archive-400.png');
      return `${sizes.scrollWidth}/${sizes.clientWidth}`;
    });

    // ---------------- diagnostics / no leak ----------------
    await checks.stepAsync('runtime: 0 console errors, 0 external requests, no key leak', async () => {
      checks.check(diag.consoleErrors.length === 0, 'runtime: no console errors', diag.consoleErrors.slice(0, 3).join(' | '));
      checks.check(diag.pageErrors.length === 0, 'runtime: no page errors', diag.pageErrors.slice(0, 3).join(' | '));
      checks.check(diag.failedRequests.length === 0, 'runtime: no failed requests', diag.failedRequests.slice(0, 3).join(' | '));
      const external = diag.externalRequests.filter((url) => !url.includes(baseHost));
      checks.check(external.length === 0, 'runtime: no external network requests', external.slice(0, 3).join(' | '));
      checks.check(keyHeaderRequests.length === 0, 'runtime: no X-DeepSeek-Key request sent', String(keyHeaderRequests.length));
      const cookies = await context.cookies();
      const uidCookie = cookies.find((cookie) => cookie.name === 'fzs_uid');
      checks.check(Boolean(uidCookie), 'runtime: fzs_uid cookie present');
      checks.check(uidCookie?.httpOnly === true, 'runtime: fzs_uid is HttpOnly');
      checks.check(!cookies.some((cookie) => cookie.name === 'fzs_session'), 'runtime: no session cookie (anonymous run)');
      const localKeys = await page.evaluate(() => Object.keys(localStorage));
      checks.check(!localKeys.includes('fzs.deepseekKey'), 'runtime: no BYOK key stored');
      const secretPattern = /sk-[A-Za-z0-9_-]{20,}/;
      const leaks = apiResponses.filter((entry) => secretPattern.test(entry.url));
      checks.check(leaks.length === 0, 'runtime: no key-like value in request URLs');
      return `console=${diag.consoleErrors.length} external=${external.length}`;
    });
  } catch (error) {
    checks.fail('fatal: real E2E failed', error);
    try {
      await screenshot(page, checks, 'e2e-failure.png', { note: 'failure state' });
    } catch {
      /* ignore */
    }
  } finally {
    // Always persist captures even if a step failed mid-way.
    try {
      for (const entry of sseCaptures) {
        if (!entry.saved) {
          const body = await entry.bodyPromise;
          const file = path.join(EVIDENCE_DIR, `unexpected-${entry.kind}-${crypto.randomBytes(3).toString('hex')}.txt`);
          if (!String(body).startsWith('__BODY_ERROR__')) {
            fs.writeFileSync(file, String(body), 'utf8');
            artifacts.sse.push(relPath(file));
          }
          entry.saved = true;
        }
      }
    } catch {
      /* ignore */
    }

    // No mock: assert no /mock.js request and no other secret leak in captured API responses.
    const mockRequests = diag.responses.filter((entry) => entry.url.includes('/mock.js'));
    checks.check(mockRequests.length === 0, 'runtime: real mode never loads mock.js', String(mockRequests.length));
    checks.check(artifacts.sse.length >= 4, 'evidence: search + 3 simulation SSE captures saved', String(artifacts.sse.length));

    // Budget check: new Zhihu calls for this run.
    checks.check(summary.budget.zhihu_calls <= 12, 'budget: <=12 new Zhihu calls this run', String(summary.budget.zhihu_calls));
    summary.budget.simulate_calls = summary.simulate.length;
    summary.checks = checks.counts;
    summary.sse_artifacts = artifacts.sse;
    summary.artifacts = artifacts;
    summary.finished_at = nowIso();

    fs.writeFileSync(path.join(EVIDENCE_DIR, 'e2e-summary.json'), `${JSON.stringify(summary, null, 2)}\n`, 'utf8');
    checks.meta.summary = summary;
    checks.write('results-e2e-real.json');

    await context.close().catch(() => {});
    await browser.close().catch(() => {});
    if (checks.failed) {
      console.log('\nFAILED:');
      for (const item of checks.items.filter((entry) => entry.status === 'FAIL')) {
        console.log(`  - ${item.label}: ${item.detail}`);
      }
      process.exitCode = 1;
    }
  }
}

main().catch((error) => {
  console.error('E2E RUN CRASHED');
  console.error(error.stack || error.message || String(error));
  checks.fail('fatal: E2E harness crashed', error);
  checks.write('results-e2e-real.json');
  process.exitCode = 1;
});

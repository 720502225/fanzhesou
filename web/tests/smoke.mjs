#!/usr/bin/env node
/**
 * FanZheSou mock-mode browser smoke test.
 *
 * - Starts a local static server for web/
 * - Uses the locally installed Playwright Chromium / Chrome
 * - Never calls the real backend or zhihu.com
 * - Writes screenshots to web/_evidence/
 *
 * Run: node web/tests/smoke.mjs
 * Optional env: PLAYWRIGHT_MODULE, CHROME_PATH
 */
import http from 'node:http';
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const require = createRequire(import.meta.url);
const webRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const evidenceDir = path.join(webRoot, '_evidence');
fs.mkdirSync(evidenceDir, { recursive: true });

const passed = [];
const shots = [];
const consoleErrors = [];

function pass(label) {
  passed.push(label);
  console.log('PASS  ' + label);
}

function check(condition, label) {
  if (!condition) throw new Error('ASSERT FAILED: ' + label);
  pass(label);
}

function delay(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

const MIME = {
  '.html': 'text/html; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.mjs': 'text/javascript; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.ico': 'image/x-icon',
  '.woff2': 'font/woff2',
};

function startServer() {
  const server = http.createServer((req, res) => {
    try {
      const url = new URL(req.url, 'http://127.0.0.1');
      let requestPath = decodeURIComponent(url.pathname);
      if (requestPath === '/') requestPath = '/index.html';
      const filePath = path.resolve(webRoot, '.' + requestPath);
      if (!filePath.startsWith(webRoot + path.sep) && filePath !== webRoot) {
        res.writeHead(403);
        res.end('forbidden');
        return;
      }
      if (!fs.existsSync(filePath) || !fs.statSync(filePath).isFile()) {
        res.writeHead(404, { 'Content-Type': 'text/plain; charset=utf-8' });
        res.end('not found');
        return;
      }
      res.writeHead(200, {
        'Content-Type': MIME[path.extname(filePath).toLowerCase()] || 'application/octet-stream',
        'Cache-Control': 'no-store',
      });
      fs.createReadStream(filePath).pipe(res);
    } catch (error) {
      res.writeHead(500);
      res.end(String(error));
    }
  });
  return new Promise((resolve) => {
    server.listen(0, '127.0.0.1', () => resolve(server));
  });
}

function loadPlaywright() {
  const candidates = [
    process.env.PLAYWRIGHT_MODULE,
    'D:/projects/zhiparry/tools/browser/node_modules/playwright-core',
    'playwright-core',
    'playwright',
  ].filter(Boolean);
  const errors = [];
  for (const candidate of candidates) {
    try {
      const mod = require(candidate);
      if (mod && mod.chromium) return mod;
    } catch (error) {
      errors.push(`${candidate}: ${error.message}`);
    }
  }
  throw new Error('Playwright not found. Tried:\n' + errors.join('\n'));
}

function findChromium(chromium) {
  const candidates = [
    process.env.CHROME_PATH,
    (() => {
      try {
        return chromium.executablePath();
      } catch {
        return null;
      }
    })(),
    path.join(process.env.LOCALAPPDATA || '', 'ms-playwright', 'chromium-1255', 'chrome-win64', 'chrome.exe'),
    'C:/Program Files/Google/Chrome/Application/chrome.exe',
    'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',
  ].filter(Boolean);
  return candidates.find((candidate) => fs.existsSync(candidate)) || null;
}

async function screenshot(page, name) {
  await delay(140);
  await page.screenshot({ path: path.join(evidenceDir, name) });
  shots.push(name);
  console.log('SHOT  ' + path.join('web/_evidence', name));
}

async function waitForToastsToClear(page) {
  try {
    await page.waitForFunction(() => document.querySelectorAll('#toast-region .toast').length === 0, null, {
      timeout: 6000,
    });
  } catch {
    await delay(4200);
  }
}

async function assertNoHorizontalOverflow(page, label) {
  const sizes = await page.evaluate(() => ({
    scrollWidth: document.documentElement.scrollWidth,
    clientWidth: document.documentElement.clientWidth,
    bodyScrollWidth: document.body.scrollWidth,
    viewport: window.innerWidth,
  }));
  check(
    sizes.scrollWidth <= sizes.clientWidth + 1 && sizes.bodyScrollWidth <= sizes.clientWidth + 1,
    `${label}: no horizontal overflow (doc ${sizes.scrollWidth}/${sizes.clientWidth}, body ${sizes.bodyScrollWidth})`,
  );
}

async function assertNoDuplicateIds(page, label) {
  const duplicates = await page.evaluate(() => {
    const ids = Array.from(document.querySelectorAll('[id]')).map((el) => el.id);
    return ids.filter((id, index) => ids.indexOf(id) !== index);
  });
  check(duplicates.length === 0, `${label}: no duplicate DOM ids`);
}

async function assertClickableControlsNamed(page, label) {
  const nameless = await page.evaluate(() =>
    Array.from(document.querySelectorAll('button, a[href]'))
      .filter((el) => !el.closest('[hidden]') && el.getAttribute('aria-hidden') !== 'true')
      .filter((el) => !(el.getAttribute('aria-label') || '').trim() && !(el.textContent || '').trim())
      .map((el) => el.outerHTML.slice(0, 100)),
  );
  check(nameless.length === 0, `${label}: every visible button/link has an accessible name`);
}

function attachDiagnostics(page, externalRequests) {
  page.on('pageerror', (error) => {
    consoleErrors.push('pageerror: ' + error.message);
  });
  page.on('console', (message) => {
    if (message.type() === 'error') consoleErrors.push('console: ' + message.text());
  });
  page.on('request', (request) => {
    const url = request.url();
    if (!url.startsWith('http://') && !url.startsWith('https://')) return;
    const host = new URL(url).hostname;
    if (host !== '127.0.0.1' && host !== 'localhost') externalRequests.push(url);
  });
}

async function gotoHome(page) {
  await page.goto(`${page.__base}/?mock=1#/home`, { waitUntil: 'domcontentloaded' });
  await page.waitForSelector('#composer-input', { timeout: 15000 });
  await page.waitForSelector('.hot-card', { timeout: 15000 });
}

async function fillClarify(page, decisionText) {
  await page.fill('#composer-input', decisionText);
  await page.click('#composer-submit');
  await page.waitForSelector('#clarify-form', { timeout: 15000 });
  const questions = page.locator('.clarify-q');
  const count = await questions.count();
  check(count >= 2 && count <= 3, `clarify produced 2–3 questions (got ${count})`);
  const chipCounts = [];
  for (let index = 0; index < count; index += 1) {
    const chips = questions.nth(index).locator('.chip');
    chipCounts.push(await chips.count());
    await chips.first().click();
  }
  check(chipCounts.every((n) => n >= 3 && n <= 4), 'each clarify question has 3–4 choice chips');
  return count;
}

async function submitClarifyAndWaitForSearch(page) {
  await page.click('#clarify-submit');
  await page.waitForURL(/#\/search\//, { timeout: 15000 });
  await page.waitForFunction(
    () => document.querySelectorAll('.evidence-card:not(.is-skeleton)').length >= 6,
    null,
    { timeout: 30000 },
  );
  await page.waitForSelector('#to-future', { timeout: 30000 });
}

async function answerThreeRounds(page) {
  for (let round = 1; round <= 3; round += 1) {
    await page.waitForFunction(
      () => Array.from(document.querySelectorAll('.suggest-chip')).some((button) => !button.disabled),
      null,
      { timeout: 15000 },
    );
    const chip = page.locator('.suggest-chip').nth(round - 1);
    await chip.scrollIntoViewIfNeeded();
    await chip.click();
    await page.waitForFunction(
      (expected) => document.querySelectorAll('.assistant-meta').length >= expected,
      round,
      { timeout: 20000 },
    );
  }
  await page.waitForSelector('#outcome-dissuaded', { timeout: 20000 });
}

async function installSidecarStub(context) {
  await context.addInitScript(() => {
    window.__sidecarCalls = [];
    const original = window.open;
    window.open = function sidecarStub(url, name, features) {
      window.__sidecarCalls.push({
        url: String(url || ''),
        name: String(name || ''),
        features: String(features || ''),
      });
      return {
        closed: false,
        focus() {
          window.__sidecarFocusCount = (window.__sidecarFocusCount || 0) + 1;
        },
      };
    };
    // Keep the original reachable for debugging without using it.
    void original;
  });
}

async function runDesktop(browser, base) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  await installSidecarStub(context);
  const page = await context.newPage();
  page.__base = base;
  const externalRequests = [];
  attachDiagnostics(page, externalRequests);

  await gotoHome(page);
  check((await page.locator('.hot-card').count()) >= 3, 'home shows hot decision cards');
  check((await page.locator('.quick-chip').count()) === 3, 'home shows exactly 3 evergreen chips');
  await page.waitForFunction(() => (document.querySelector('#quota-chip') || {}).textContent?.includes('免费'), null, {
    timeout: 10000,
  });
  check((await page.locator('#quota-chip').textContent()).includes('免费 2/2'), 'free quota 2/2 is shown');
  check(await page.locator('#mock-banner').isVisible(), 'mock mode banner is visible');
  check((await page.locator('#mock-banner').textContent()).includes('未连接真实后端'), 'mock banner does not claim production data');
  await assertNoHorizontalOverflow(page, '1440 home');
  await assertNoDuplicateIds(page, '1440 home');
  await assertClickableControlsNamed(page, '1440 home');
  await screenshot(page, '01-home-1440.png');

  await page.fill('#composer-input', '想买由利 Yola X5 扫地机器人，家里有猫，值不值得？');
  await page.click('#composer-submit');
  await page.waitForSelector('#clarify-form', { timeout: 15000 });
  const questionCount = await page.locator('.clarify-q').count();
  check(questionCount >= 2 && questionCount <= 3, `clarify has 2–3 questions (${questionCount})`);
  await screenshot(page, '02-clarify-1440.png');
  for (let index = 0; index < questionCount; index += 1) {
    await page.locator('.clarify-q').nth(index).locator('.chip').first().click();
  }
  await submitClarifyAndWaitForSearch(page);

  check((await page.locator('.stage-item').count()) >= 5, 'search shows all five stage entries');
  check((await page.locator('.stage-item.is-done').count()) >= 4, 'search stages show done states');
  check((await page.locator('.regret-point').count()) >= 3, 'regret points rendered');
  check((await page.locator('.exit-cell').count()) === 3, 'exit cost has exactly 3 columns');
  check((await page.locator('.evidence-card:not(.is-skeleton)').count()) >= 6, 'at least 6 evidence cards');
  check((await page.locator('.evidence-card:not(.is-skeleton)').count()) <= 10, 'no more than 10 evidence cards');
  check((await page.locator('.cite-chip').count()) >= 3, 'regret points contain clickable citations');
  check(await page.locator('#stop-search').isHidden(), 'stop button hides after completion');

  await page.locator('.evidence-card:not(.is-skeleton)').first().scrollIntoViewIfNeeded();
  await page.evaluate(() => window.scrollBy(0, -110));
  await screenshot(page, '03-search-1440.png');

  await page.locator('.evidence-card .card-main').first().click();
  await page.waitForFunction(
    () => document.querySelector('#reader')?.getAttribute('aria-hidden') === 'false',
    null,
    { timeout: 5000 },
  );
  await page.waitForSelector('.workbench.is-split', { timeout: 5000 });
  await delay(380);
  const splitRatio = await page.evaluate(
    () => document.querySelector('.main-col').getBoundingClientRect().width / window.innerWidth,
  );
  check(splitRatio > 0.38 && splitRatio < 0.52, `split left pane is ~44% (${(splitRatio * 100).toFixed(1)}%)`);
  check((await page.locator('#reader-title').textContent()).trim().length > 0, 'reader shows an evidence title');
  check((await page.locator('.reader-doc').count()) === 1, 'reader renders our own DOM document');
  check((await page.locator('#reader-sidecar-label').textContent()).trim() === '在右侧附属窗口打开知乎原页（保持登录态）', 'reader sidecar label is exact');
  check((await page.evaluate(() => document.querySelectorAll('iframe').length)) === 0, 'no embedded frames in the document');
  check((await page.locator('.reader-content').textContent()).trim().length > 40, 'reader renders ContentText');
  await page.evaluate(() => window.scrollTo(0, 0));
  await delay(380);
  await screenshot(page, '04-split-reader-1440.png');

  const citeChip = page.locator('.cite-chip').first();
  const citeN = await citeChip.getAttribute('data-cite-n');
  await citeChip.click();
  await page.waitForFunction(
    (n) => {
      const count = document.querySelector('#reader-count');
      return count && count.textContent.trim().startsWith(n + ' /');
    },
    citeN,
    { timeout: 5000 },
  );
  check((await page.locator('.cite-chip').first().getAttribute('data-cite-n')) === citeN, 'citation chip opens the cited card');

  await page.locator('#reader-sidecar-open').click();
  const sidecar = await page.evaluate(() => {
    const calls = window.__sidecarCalls || [];
    return calls.length ? calls[calls.length - 1] : null;
  });
  check(Boolean(sidecar), 'sidecar window.open is called');
  check(sidecar.name === 'fanzhesou_zhihu_sidecar', 'sidecar reuses the required named window');
  check(sidecar.url.startsWith('https://www.zhihu.com/'), 'sidecar opens the validated clean zhihu URL');
  check(/width=\d+/.test(sidecar.features) && /height=\d+/.test(sidecar.features), 'sidecar gets explicit size');
  check(/left=-?\d+/.test(sidecar.features) && /top=-?\d+/.test(sidecar.features), 'sidecar gets positioned coordinates');
  check(!/noopener|noreferrer/i.test(sidecar.features), 'sidecar does not cut the opener relationship');
  check((await page.evaluate(() => window.__sidecarFocusCount || 0)) >= 1, 'sidecar window is focused');

  await page.locator('label.switch[for="direct-sidecar-toggle"]').click();
  check(
    (await page.locator('#direct-sidecar-toggle').isChecked()),
    'direct sidecar toggle turns on from its label',
  );
  check(
    (await page.evaluate(() => localStorage.getItem('fzs.sidecar.direct'))) === '1',
    'direct sidecar toggle persists in localStorage',
  );

  await page.locator('#reader-close').click();
  await page.waitForFunction(
    () => document.querySelector('#reader')?.getAttribute('aria-hidden') === 'true',
    null,
    { timeout: 5000 },
  );
  check((await page.locator('.workbench.is-split').count()) === 0, '收起分屏 returns to the centered column');

  const callsBeforeOriginal = await page.evaluate(() => (window.__sidecarCalls || []).length);
  await page.locator('.orig-link').first().click();
  await page.waitForSelector('.workbench.is-split', { timeout: 5000 });
  await page.waitForFunction(
    (before) => (window.__sidecarCalls || []).length > before,
    callsBeforeOriginal,
    { timeout: 5000 },
  );
  check(
    (await page.evaluate(() => {
      const calls = window.__sidecarCalls || [];
      return calls[calls.length - 1].name;
    })) === 'fanzhesou_zhihu_sidecar',
    'direct toggle makes an original-post click open the linked sidecar window',
  );
  await page.locator('#reader-close').click();
  await page.waitForFunction(
    () => document.querySelector('#reader')?.getAttribute('aria-hidden') === 'true',
    null,
    { timeout: 5000 },
  );

  await page.click('#to-future');
  await page.waitForSelector('#chat-input', { timeout: 10000 });
  check((await page.locator('.round-dot').count()) === 3, 'future self has a 3-round meter');
  check((await page.locator('.suggest-chip').count()) === 3, 'future self has 3 suggested chips');
  await answerThreeRounds(page);
  check((await page.locator('.chat-msg').count()) >= 6, 'three future-self rounds rendered');
  check((await page.locator('.cite-chip').count()) >= 1, 'future-self replies expose clickable citations');
  await waitForToastsToClear(page);
  await page.evaluate(() => window.scrollTo(0, 0));
  await page.locator('.chat-shell').scrollIntoViewIfNeeded();
  await screenshot(page, '05-future-1440.png');
  await page.locator('#future-cta').scrollIntoViewIfNeeded();
  await screenshot(page, '05b-future-cta-1440.png');

  await page.click('#outcome-dissuaded');
  await page.waitForURL(/#\/archive\//, { timeout: 15000 });
  await page.waitForSelector('#feedback-form', { timeout: 15000 });
  check((await page.locator('.outcome-badge.is-dissuaded').count()) >= 1, 'dissuaded outcome recorded in the archive');
  await waitForToastsToClear(page);
  await page.evaluate(() => window.scrollTo(0, 0));
  await screenshot(page, '06-archive-1440.png');

  await page.selectOption('#fb-verdict', 'regret_heavy');
  await page.fill('#fb-topic', '扫地机器人');
  await page.fill('#fb-usage', '6 个月');
  await page.fill('#fb-cost', '1200');
  await page.fill(
    '#fb-complaint',
    '猫毛缠主刷，拖布发闷，边角还要自己补。用了半年，省了日常扫地，但多了一项清理机器的家务。',
  );
  await page.click('#fb-submit');
  await page.waitForSelector('#feedback-success', { timeout: 15000 });
  check((await page.locator('#feedback-success').count()) === 1, 'feedback success state shown');
  await waitForToastsToClear(page);
  await page.locator('#feedback-section').scrollIntoViewIfNeeded();
  await screenshot(page, '06b-archive-feedback-1440.png');

  await page.click('#nav-community');
  await page.waitForURL(/#\/community/, { timeout: 10000 });
  await page.waitForFunction(
    () => document.querySelectorAll('.feedback-card').length >= 4,
    null,
    { timeout: 15000 },
  );
  const communityStats = await page.locator('.stat-value').allTextContents();
  check(communityStats.length === 3, 'community shows 3 aggregate stats');
  check(Number(communityStats[0].replace(/[^\d]/g, '')) >= 4, 'community sample count comes from feedback');
  await page.fill('#community-query', '扫地机器人');
  await page.waitForFunction(
    () =>
      (document.querySelector('#community-status')?.textContent || '').includes('条反馈') &&
      document.querySelectorAll('.feedback-card').length >= 1,
    null,
    { timeout: 15000 },
  );
  await waitForToastsToClear(page);
  await screenshot(page, '07-community-1440.png');

  await assertNoHorizontalOverflow(page, '1440 community');
  await assertNoDuplicateIds(page, '1440 community');
  check(externalRequests.length === 0, `no external network requests (${externalRequests.join(', ') || 'none'})`);
  await context.close();
}

async function runMobile(browser, base) {
  const context = await browser.newContext({
    viewport: { width: 400, height: 844 },
    isMobile: true,
    hasTouch: true,
    deviceScaleFactor: 1,
  });
  const page = await context.newPage();
  page.__base = base;
  const externalRequests = [];
  attachDiagnostics(page, externalRequests);

  await gotoHome(page);
  await assertNoHorizontalOverflow(page, '400 home');
  await assertNoDuplicateIds(page, '400 home');
  await screenshot(page, '08-mobile-home-400.png');

  await fillClarify(page, '租房四十平，想买由利 X5，值得吗？');
  await submitClarifyAndWaitForSearch(page);
  await assertNoHorizontalOverflow(page, '400 search');
  await page.evaluate(() => window.scrollTo(0, 0));
  await screenshot(page, '09a-mobile-search-top-400.png');
  await page.locator('.evidence-card:not(.is-skeleton)').first().scrollIntoViewIfNeeded();
  await page.evaluate(() => window.scrollBy(0, -80));
  await screenshot(page, '09-mobile-search-400.png');

  await page.locator('.evidence-card .card-main').first().click();
  await page.waitForFunction(
    () => document.querySelector('.reader')?.classList.contains('is-sheet-open'),
    null,
    { timeout: 5000 },
  );
  const sheet = await page.evaluate(() => {
    const reader = document.querySelector('.reader');
    const style = getComputedStyle(reader);
    return {
      position: style.position,
      visibility: style.visibility,
      hasSheet: document.body.classList.contains('has-sheet'),
      width: reader.getBoundingClientRect().width,
      height: reader.getBoundingClientRect().height,
      viewport: window.innerWidth,
      viewportHeight: window.innerHeight,
    };
  });
  check(sheet.position === 'fixed', '400 reader is a fixed overlay sheet');
  check(sheet.hasSheet, '400 reader locks background scroll');
  check(sheet.width >= sheet.viewport - 2 && sheet.height >= sheet.viewportHeight - 2, '400 sheet covers the viewport');
  await screenshot(page, '10-mobile-reader-sheet-400.png');
  await page.click('#reader-close');
  await page.waitForFunction(() => !document.body.classList.contains('has-sheet'), null, { timeout: 5000 });
  await assertNoHorizontalOverflow(page, '400 after closing reader');
  check(externalRequests.length === 0, '400 mobile flow makes no external requests');
  await context.close();
}

async function runQuota402(browser, base) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  const page = await context.newPage();
  page.__base = base;
  const externalRequests = [];
  attachDiagnostics(page, externalRequests);

  await page.goto(`${base}/?mock=1&quota=0#/home`, { waitUntil: 'domcontentloaded' });
  await page.waitForSelector('#composer-input', { timeout: 15000 });
  await page.waitForFunction(() => (document.querySelector('#quota-chip') || {}).textContent?.includes('0/2'), null, {
    timeout: 10000,
  });
  await fillClarify(page, '预算三千，想买一台带基站的扫地机器人');
  await page.click('#clarify-submit');
  await page.waitForSelector('#quota-dialog[open]', { timeout: 20000 });
  const quotaCopy = (await page.locator('#quota-message').textContent()).trim();
  check(quotaCopy === '2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用', '402 dialog uses the canonical quota message');
  await screenshot(page, '11-quota-402-1440.png');

  await page.click('#quota-open-key');
  await page.waitForSelector('#key-dialog[open]', { timeout: 5000 });
  await screenshot(page, '12-key-dialog-1440.png');
  await page.fill('#key-input', 'sk-mock-smoke-1234567890');
  await page.click('#key-save');
  await page.waitForFunction(
    () => (document.querySelector('#quota-chip') || {}).textContent?.includes('BYOK'),
    null,
    { timeout: 10000 },
  );
  check(
    (await page.evaluate(() => localStorage.getItem('fzs.deepseekKey'))) === 'sk-mock-smoke-1234567890',
    'BYOK key stored locally after 402',
  );
  await page.waitForFunction(
    () => {
      const button = document.querySelector('#retry-search');
      return button && !button.hidden;
    },
    null,
    { timeout: 5000 },
  );
  await page.click('#retry-search');
  await page.waitForFunction(
    () => document.querySelectorAll('.evidence-card:not(.is-skeleton)').length >= 6,
    null,
    { timeout: 30000 },
  );
  check((await page.locator('#quota-chip').textContent()).includes('BYOK'), 'quota chip switches to BYOK');
  await screenshot(page, '13-byok-search-1440.png');

  const log = await page.evaluate(() =>
    (window.__FZS_MOCK__.requestLog || []).map((entry) => ({
      method: entry.method,
      path: entry.path,
      hasKeyHeader: entry.hasKeyHeader,
      keyInBody: entry.keyInBody,
      keyInUrl: entry.keyInUrl,
    })),
  );
  const searchCalls = log.filter((entry) => entry.path.endsWith('/search'));
  check(searchCalls.length >= 2, 'mock logged both the 402 attempt and BYOK retry');
  check(searchCalls.some((entry) => entry.hasKeyHeader), 'BYOK retry carries the X-DeepSeek-Key header');
  check(searchCalls.every((entry) => !entry.keyInBody && !entry.keyInUrl), 'key never appears in URL or request body');
  await assertNoHorizontalOverflow(page, '1440 BYOK');
  check(externalRequests.length === 0, '402/BYOK flow makes no external requests');
  await context.close();
}

async function runStopAbort(browser, base) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  const page = await context.newPage();
  page.__base = base;
  const externalRequests = [];
  attachDiagnostics(page, externalRequests);

  await gotoHome(page);
  await fillClarify(page, '想买扫地机器人，但担心用两个月就闲置');
  await page.click('#clarify-submit');
  await page.waitForURL(/#\/search\//, { timeout: 15000 });
  await page.waitForFunction(() => document.querySelectorAll('.evidence-card:not(.is-skeleton)').length >= 1, null, {
    timeout: 20000,
  });
  check(await page.locator('#stop-search').isVisible(), 'stop control is visible while search is streaming');
  await page.click('#stop-search');
  await page.waitForFunction(
    () => (document.querySelector('#search-status')?.textContent || '').includes('已停止'),
    null,
    { timeout: 5000 },
  );
  check(await page.locator('#retry-search').isVisible(), 'retry is available after stopping');
  check(
    (await page.locator('.notice').first().textContent()).includes('已停止'),
    'stopped search explains retained evidence',
  );
  const afterStopQuota = await page.locator('#quota-chip').textContent();
  check(afterStopQuota.includes('1/2'), `stopping keeps one free charge consumed (${afterStopQuota.trim()})`);
  check(
    (await page.locator('.evidence-card:not(.is-skeleton)').count()) >= 1,
    'stopped search retains evidence already received',
  );
  await page.locator('.evidence-card:not(.is-skeleton)').first().scrollIntoViewIfNeeded();
  await screenshot(page, '14-stop-aborted-1440.png');

  await page.click('#retry-search');
  await page.waitForFunction(
    () => document.querySelectorAll('.evidence-card:not(.is-skeleton)').length >= 6,
    null,
    { timeout: 30000 },
  );
  await page.waitForSelector('#to-future', { timeout: 30000 });
  const afterRetryQuota = await page.locator('#quota-chip').textContent();
  check(afterRetryQuota.includes('1/2'), 'same-decision retry does not double-charge free quota');
  await assertNoHorizontalOverflow(page, '1440 stopped/retry');
  check(externalRequests.length === 0, 'stop/retry flow makes no external requests');
  await context.close();
}

let server = null;
let browser = null;

try {
  let playwright;
  try {
    playwright = loadPlaywright();
  } catch (error) {
    console.error(error.message);
    process.exit(2);
  }
  const { chromium } = playwright;
  const executablePath = findChromium(chromium);
  check(Boolean(executablePath), 'local Chromium/Chrome executable found');
  browser = await chromium.launch({
    headless: true,
    executablePath: executablePath || undefined,
    args: ['--no-sandbox', '--disable-dev-shm-usage'],
  });
  server = await startServer();
  const base = `http://127.0.0.1:${server.address().port}`;

  console.log('');
  console.log('FanZheSou mock browser smoke');
  console.log('────────────────────────────');
  console.log('Base: ' + base);
  console.log('Chromium: ' + (executablePath || 'bundled'));

  const only = process.env.FZS_SMOKE_ONLY || '';
  if (!only || only === 'desktop') await runDesktop(browser, base);
  if (!only || only === 'mobile') await runMobile(browser, base);
  if (!only || only === 'quota') await runQuota402(browser, base);
  if (!only || only === 'stop') await runStopAbort(browser, base);

  console.log('');
  console.log(`RESULT: ${passed.length} checks passed`);
  console.log('Screenshots:');
  for (const shot of shots) console.log('  web/_evidence/' + shot);
  if (consoleErrors.length) {
    console.log('');
    console.log('Non-fatal console output observed:');
    for (const line of consoleErrors.slice(0, 20)) console.log('  ' + line);
  }
  console.log('');
  console.log('Smoke complete. Mock data only; no backend or zhihu.com calls were made.');
} catch (error) {
  console.error('');
  console.error('SMOKE FAILED');
  console.error(error.stack || error.message || String(error));
  if (browser) {
    try {
      const contexts = browser.contexts();
      if (contexts.length) {
        const pages = contexts[0].pages();
        if (pages.length) {
          await pages[0].screenshot({ path: path.join(evidenceDir, 'failure-state.png') });
          console.error('Failure screenshot: web/_evidence/failure-state.png');
        }
      }
    } catch {
      /* best-effort */
    }
  }
  process.exitCode = 1;
} finally {
  if (browser) await browser.close().catch(() => {});
  if (server) await new Promise((resolve) => server.close(resolve));
}

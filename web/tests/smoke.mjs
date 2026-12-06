#!/usr/bin/env node
/**
 * FanZheSou v0.6 mock-mode browser smoke test.
 *
 * - Starts a local static server for web/
 * - Uses the locally installed Playwright Chromium / Chrome
 * - Never calls the real backend or zhihu.com
 * - Writes screenshots to web/_evidence/
 *
 * v0.6 focus: first-visit welcome/account modal (sessionStorage, optional OAuth
 * slot driven by /healthz oauth_enabled, local-only DeepSeek key, free CTA), and
 * top summary cards built from backend summaries instead of the first quote.
 *
 * Run: node web/tests/smoke.mjs
 * Optional env: PLAYWRIGHT_MODULE, CHROME_PATH, FZS_SMOKE_ONLY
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
const REVIEW_WORD_RE = /(深度体验|体验报告|首选|选购建议|选购推荐|天梯图|测评|评测|推荐|排行榜|选购指南|横评|实测|对比|闭眼入|保姆级|种草|导购)/;
const MIN_CARDS = 3;
const MAX_BUY_CARDS = 6;
const MAX_COMPARE_CARDS = 8;
const WELCOME_SEEN_KEY = 'fzs.welcome.seen.v1';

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

async function installBrowserStubs(context) {
  await context.addInitScript((welcomeSeenKey) => {
    // Regular flows start past the first-visit welcome modal; its own test uses
    // fresh contexts without this marker.
    try {
      sessionStorage.setItem(welcomeSeenKey, '1');
    } catch {
      /* sessionStorage unavailable */
    }
    window.__sidecarCalls = [];
    window.__sidecarFocusCount = 0;
    window.__scrollCalls = [];
    const originalOpen = window.open;
    window.open = function sidecarStub(url, name, features) {
      window.__sidecarCalls.push({
        url: String(url || ''),
        name: String(name || ''),
        features: String(features || ''),
      });
      return {
        closed: false,
        focus() {
          window.__sidecarFocusCount += 1;
        },
      };
    };
    void originalOpen;
    const originalScroll = Element.prototype.scrollIntoView;
    Element.prototype.scrollIntoView = function scrollStub(options) {
      window.__scrollCalls.push({
        tag: this.tagName,
        className: String(this.className || ''),
        block: options && options.block,
        behavior: options && options.behavior,
      });
      if (originalScroll) return originalScroll.call(this, options);
      return undefined;
    };
  }, WELCOME_SEEN_KEY);
}

async function gotoHome(page) {
  await page.goto(`${page.__base}/?mock=1#/home`, { waitUntil: 'domcontentloaded' });
  await page.waitForSelector('#composer-input', { timeout: 15000 });
  await page.waitForSelector('.pool-card', { timeout: 15000 });
  await page.waitForSelector('.pool-group', { timeout: 15000 });
}

async function assertHomePool(page, label) {
  check((await page.locator('.pool-group').count()) === 4, `${label}: exactly 4 decision categories`);
  const groupTitles = await page.locator('.pool-group-title').allTextContents();
  for (const category of ['消费大件', '职业升学', '技术选型', '生活大事']) {
    check(groupTitles.includes(category), `${label}: category group ${category}`);
  }
  check((await page.locator('.pinned-item').count()) >= 3, `${label}: pinned real-feedback topics rendered`);
  check(
    (await page.locator('.pinned-label').textContent()).includes('真实回访'),
    `${label}: pinned strip is labelled 真实回访`,
  );
  check((await page.locator('.pool-card').count()) >= 8, `${label}: category pool has enough clean cards`);
  check((await page.locator('.hot-card').count()) === 0, `${label}: no macro hot list is rendered`);
  check((await page.locator('.quick-chip').count()) === 3, `${label}: exactly 3 evergreen chips`);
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

async function submitClarifyAndWaitForSearch(page, { minCards = MIN_CARDS, maxCards = MAX_BUY_CARDS } = {}) {
  await page.click('#clarify-submit');
  await page.waitForURL(/#\/search\//, { timeout: 15000 });
  await page.waitForFunction(
    ({ min, max }) => {
      const cards = document.querySelectorAll('.evidence-card:not(.is-skeleton)').length;
      const quotes = document.querySelectorAll('.card-quote').length;
      return cards >= min && cards <= max && quotes === cards;
    },
    { min: minCards, max: maxCards },
    { timeout: 30000 },
  );
  await page.waitForSelector('#to-future', { timeout: 30000 });
}

/* ---------------------------------------------------------------------------
   v0.5 result-page assertions
   ------------------------------------------------------------------------- */

async function assertNoSuggestionChips(page, label) {
  check((await page.locator('.suggest-chip').count()) === 0, `${label}: no suggestion chips`);
  check((await page.locator('.suggest-row').count()) === 0, `${label}: no suggestion row`);
}

async function assertNoBannedResultWords(page, label) {
  const banned = await page.evaluate(() => {
    const root = document.querySelector('#view-root');
    return {
      words: (root ? root.textContent : '').match(/反悔代价|使用代价|退出成本|证据/g) || [],
      dataset: document.querySelectorAll('.dataset-strip, #dataset-slot, .dataset-cell, .dataset-value').length,
      cost: document.querySelectorAll('#exit-slot, .exit-grid, .exit-cell, .cost-group, .cost-group-title').length,
      summary: document.querySelectorAll('.risk-summary, .risk-summary-source').length,
    };
  });
  check(banned.words.length === 0, `${label}: result page renders no 反悔代价/使用代价/退出成本/证据 (${banned.words.join(',')})`);
  check(banned.dataset === 0, `${label}: no 本站真实反馈 statistics strip remains`);
  check(banned.cost === 0, `${label}: no 反悔代价 cost section remains`);
  check(banned.summary === 0, `${label}: no model risk-summary block remains`);
}

/* v0.6 top cards: backend synthesis (search.summary / option_regrets[].summary)
   when present, first accepted regret point only as the old-payload fallback.
   A summary card must not be the first quote and must never say 使用代价. */
async function assertTopSummary(page, label, expected) {
  const title = ((await page.locator('#top-regret-title').textContent()) || '').trim();
  check(title === '你最可能后悔的点', `${label}: top section is 你最可能后悔的点`);
  const count = await page.locator('.top-regret-card').count();
  check(count === expected.length, `${label}: exactly ${expected.length} clean top summary card(s) (${count})`);
  const info = await page.evaluate(() => ({
    quotes: Array.from(document.querySelectorAll('.card-quote')).map((quote) => (quote.textContent || '').trim()),
    cards: Array.from(document.querySelectorAll('.top-regret-card')).map((card) => {
      const style = getComputedStyle(card);
      const rect = card.getBoundingClientRect();
      const textEl = card.querySelector('.top-regret-text');
      const chip = card.querySelector('.cite-chip');
      return {
        label: ((card.querySelector('.top-regret-label') || {}).textContent || '').trim(),
        text: ((textEl || {}).textContent || '').trim(),
        chips: card.querySelectorAll('.cite-chip').length,
        citeN: chip ? chip.getAttribute('data-cite-n') : '',
        divs: card.querySelectorAll('div').length,
        background: style.backgroundColor,
        radius: style.borderRadius,
        top: Math.round(rect.top),
        left: Math.round(rect.left),
      };
    }),
  }));
  const { cards, quotes } = info;
  check(cards.every((card) => card.background === 'rgb(255, 255, 255)'), `${label}: summary cards are warm white`);
  check(cards.every((card) => card.divs === 0), `${label}: summary cards have no nested div stacks`);
  check(
    cards.every((card) => Array.from(card.text).length <= 130),
    `${label}: each summary is one concise synthesis (${cards.map((card) => card.text.length).join(',')})`,
  );
  check(
    cards.every((card) => !/反悔代价|使用代价|退出成本|证据/.test(card.text)),
    `${label}: top summary text never uses banned cost words`,
  );
  check(
    cards.every((card) => card.text !== quotes[0]),
    `${label}: top summary text is not the first quote`,
  );
  check(
    cards.every((card) => !quotes.includes(card.text)),
    `${label}: top summary text is a synthesis, not any quote card`,
  );
  expected.forEach((exp, index) => {
    const card = cards[index];
    if (!card) return;
    if (exp.label !== undefined) {
      check(card.label === exp.label, `${label}: summary card ${index + 1} label is ${exp.label} (${card.label})`);
    }
    check(
      card.text.includes(exp.includes),
      `${label}: summary card ${index + 1} carries the backend synthesis (${card.text})`,
    );
    if (exp.cite) {
      check(card.chips === 1, `${label}: legacy fallback keeps one small [n] reference (${card.chips})`);
      check(
        card.citeN === String(exp.cite),
        `${label}: legacy fallback references global quote [${exp.cite}] (${card.citeN})`,
      );
    } else {
      check(card.chips === 0, `${label}: summary card does not fake a quote citation (${card.chips})`);
    }
  });
  if (expected.length >= 2) {
    check(
      cards[0].top === cards[1].top && cards[0].left < cards[1].left,
      `${label}: compare summary cards sit side by side`,
    );
  }
  await assertNoBannedResultWords(page, label);
  await assertNoSuggestionChips(page, label);
}

async function assertQuoteCards(page, label, options = {}) {
  const min = options.min ?? MIN_CARDS;
  const max = options.max ?? MAX_BUY_CARDS;
  const count = await page.locator('.evidence-card:not(.is-skeleton)').count();
  check(count >= min && count <= max, `${label}: ${min}–${max} original-quote cards (${count})`);
  check((await page.locator('.card-summary').count()) === 0, `${label}: no summary paragraphs inside cards`);
  check((await page.locator('.card-foot').count()) === 0, `${label}: cards only carry quote + source row`);
  check((await page.locator('.card-meta-line').count()) === 0, `${label}: old metadata line is gone`);
  const info = await page.evaluate(() =>
    Array.from(document.querySelectorAll('.evidence-card:not(.is-skeleton)')).map((card) => {
      const quote = card.querySelector('.card-quote');
      const source = card.querySelector('.card-source');
      const title = card.querySelector('.card-title');
      const q = quote ? getComputedStyle(quote) : null;
      const s = source ? getComputedStyle(source) : null;
      return {
        quote: ((quote || {}).textContent || '').trim(),
        clamp: q ? q.webkitLineClamp : 'none',
        overflow: q ? q.overflow : '',
        font: q ? parseFloat(q.fontSize) : 0,
        color: q ? q.color : '',
        border: q ? `${q.borderLeftWidth} ${q.borderLeftStyle} ${q.borderLeftColor}` : '',
        family: q ? q.fontFamily : '',
        title: ((title || {}).textContent || '').trim(),
        sourceText: source ? (source.textContent || '').trim() : '',
        sourceFont: s ? parseFloat(s.fontSize) : 0,
        sourceColor: s ? s.color : '',
        sourceWeight: s ? s.fontWeight : '',
        sourceWrap: s ? s.whiteSpace : '',
        sourceCount: card.querySelectorAll('.card-source').length,
        titleCount: card.querySelectorAll('.card-title').length,
        quoteFirst: Boolean(
          quote && source && (quote.compareDocumentPosition(source) & Node.DOCUMENT_POSITION_FOLLOWING),
        ),
        quoteChars: quote ? Array.from((quote.textContent || '').trim()).length : 0,
      };
    }),
  );
  check(info.length === count, `${label}: one quote element per card`);
  check(info.every((card) => card.quoteChars >= 8), `${label}: every card has a real quote`);
  check(info.every((card) => card.clamp === 'none'), `${label}: full quote is never line-clamped`);
  check(info.every((card) => card.overflow === 'visible'), `${label}: full quote is not cut by overflow`);
  check(
    info.every((card) => card.font >= 16 && card.font <= 17),
    `${label}: quote is 16–17px serif (${info.map((card) => card.font).join(',')})`,
  );
  check(info.every((card) => card.color === 'rgb(20, 20, 19)'), `${label}: quote text is #141413`);
  check(
    info.every((card) => card.border === '2px solid rgb(217, 119, 87)'),
    `${label}: quote keeps the 2px terracotta rule`,
  );
  check(info.every((card) => /serif/i.test(card.family)), `${label}: quote uses the warm serif stack`);
  check(info.every((card) => card.sourceCount === 1 && card.titleCount === 1), `${label}: one source row + title per card`);
  check(
    info.every((card) => card.sourceFont >= 12 && card.sourceFont <= 13),
    `${label}: source row is 12–13px (${info.map((card) => card.sourceFont).join(',')})`,
  );
  check(info.every((card) => card.sourceColor === 'rgb(94, 93, 89)'), `${label}: source row is warm gray #5E5D59`);
  check(info.every((card) => card.sourceWeight === '400'), `${label}: source row is not bold`);
  check(info.every((card) => card.sourceWrap === 'nowrap'), `${label}: source row stays one line`);
  check(info.every((card) => card.sourceText.includes(card.title)), `${label}: source row carries the original title`);
  check(info.every((card) => /年/.test(card.sourceText)), `${label}: source row carries the year`);
  check(info.some((card) => /赞同/.test(card.sourceText)), `${label}: source row carries votes where available`);
  check(info.every((card) => card.quoteFirst), `${label}: quote comes first, source row follows in DOM order`);
  check(
    new Set(info.map((card) => card.title)).size === count,
    `${label}: each card keeps a distinct original title`,
  );
  check(info.every((card) => !REVIEW_WORD_RE.test(card.title)), `${label}: no review/ad titles shown as quotes`);
  if (options.groupTitles) {
    const groupTitles = (await page.locator('.quote-group-title').allTextContents()).map((item) => item.trim());
    for (const groupTitle of options.groupTitles) {
      check(groupTitles.includes(groupTitle), `${label}: quote group title ${groupTitle}`);
    }
    check(
      (await page.locator('.quote-group').count()) === options.groupTitles.length,
      `${label}: ${options.groupTitles.length} option quote groups`,
    );
  } else {
    check(
      ((await page.locator('#quote-title').textContent()) || '').trim() === '知乎用户的后悔点',
      `${label}: buy quote area is 知乎用户的后悔点`,
    );
  }
  check((await page.locator('.quote-footnote').count()) === 1, `${label}: one rewritten quote footnote (no 证据)`);
}

async function assertAvoidedFold(page, label) {
  const fold = page.locator('.avoided-fold').first();
  check((await fold.count()) === 1, `${label}: avoided pitfalls stay in a collapsed fold`);
  check((await fold.getAttribute('open')) === null, `${label}: avoided fold starts collapsed`);
  const text = (await fold.locator('summary').textContent()).replace(/\s+/g, ' ');
  check(text.includes('已为你排除') && text.includes('展开核对'), `${label}: fold states the honest exclusion count`);
  return fold;
}

/* ---------------------------------------------------------------------------
   v0.5 future-self branch assertions
   ------------------------------------------------------------------------- */

async function openFuture(page) {
  await page.click('#to-future');
  await page.waitForSelector('#chat-input', { timeout: 10000 });
  await assertNoSuggestionChips(page, 'future chat');
}

async function sendChat(page, text, expectedAssistants) {
  await page.fill('#chat-input', text);
  await page.click('#chat-send');
  await page.waitForFunction(
    (expected) => document.querySelectorAll('.assistant-meta').length >= expected,
    expectedAssistants,
    { timeout: 25000 },
  );
}

async function assertBranchTabs(page, label, tabs, active) {
  const actual = (await page.locator('.branch-tab').allTextContents()).map((item) => item.trim());
  check(actual.length === tabs.length, `${label}: ${tabs.length} branch tab(s) (${actual.length})`);
  for (const tab of tabs) check(actual.includes(tab), `${label}: branch tab ${tab}`);
  check(
    ((await page.locator('.branch-tab.is-active').textContent()) || '').trim() === active,
    `${label}: active branch is ${active}`,
  );
  check((await page.locator('.branch-tab.is-active').count()) === 1, `${label}: exactly one active branch tab`);
  await assertNoSuggestionChips(page, label);
}

async function switchBranch(page, label) {
  await page.locator('.branch-tab', { hasText: label }).click();
  await page.waitForFunction(
    (expected) => ((document.querySelector('.branch-tab.is-active') || {}).textContent || '').trim() === expected,
    label,
    { timeout: 5000 },
  );
  await delay(120);
}

async function mockStoreDecision(page) {
  return page.evaluate(() => {
    const raw = sessionStorage.getItem('fzs.mock.server.v1');
    if (!raw) return null;
    const store = JSON.parse(raw);
    const decision = store.decisions[store.decisions.length - 1];
    const messages = (decision && decision.messages) || [];
    return {
      branchValues: Array.from(new Set(messages.map((message) => message.branch))),
      messages: messages.map((message) => ({ role: message.role, branch: message.branch, content: message.content })),
    };
  });
}

async function mockSimulateBranches(page) {
  return page.evaluate(() =>
    (window.__FZS_MOCK__.requestLog || [])
      .filter((entry) => entry.path.endsWith('/simulate'))
      .map((entry) => entry.branch),
  );
}

/* ---------------------------------------------------------------------------
   Desktop: buy_or_not flow
   ------------------------------------------------------------------------- */

async function runDesktop(browser, base) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  await installBrowserStubs(context);
  const page = await context.newPage();
  page.__base = base;
  const externalRequests = [];
  attachDiagnostics(page, externalRequests);

  await gotoHome(page);
  await assertHomePool(page, '1440 home');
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

  await fillClarify(page, '想买由利 Yola X5 扫地机器人，家里有猫，值不值得？');
  await screenshot(page, '02-clarify-1440.png');
  await submitClarifyAndWaitForSearch(page);

  check((await page.locator('.stage-item').count()) >= 4, 'search shows all four remaining stage entries');
  check((await page.locator('.stage-item[data-stage="dataset"]').count()) === 0, 'search progress has no dataset feedback stage');
  check((await page.locator('.stage-item.is-done').count()) >= 4, 'search stages show done states');
  await assertTopSummary(page, '1440 search', [{ includes: '主刷' }]);
  check((await page.locator('.top-regret-label').count()) === 0, 'buy summary card has no option label stack');
  await assertQuoteCards(page, '1440 search');
  const desktopTitles = await page.locator('.card-title').allTextContents();
  check(
    desktopTitles.includes('Robot vacuums help, but they are not a hands-off appliance'),
    'external quote keeps its cleaned real title in the source row',
  );
  check(!desktopTitles.includes('外站用户的原话'), 'external title is never replaced by 外站用户的原话');
  check((await page.locator('#top-regret-slot .cite-chip').count()) === 0, 'summary top card does not fake a quote citation');
  check((await page.locator('#stop-search').isHidden()), 'stop button hides after completion');
  await assertAvoidedFold(page, '1440 search');
  await assertNoHorizontalOverflow(page, '1440 search');
  await assertNoDuplicateIds(page, '1440 search');
  await assertClickableControlsNamed(page, '1440 search');

  await page.locator('.evidence-card:not(.is-skeleton)').first().scrollIntoViewIfNeeded();
  await page.evaluate(() => window.scrollBy(0, -110));
  await screenshot(page, '03-search-1440.png');
  await page.evaluate(() => window.scrollTo(0, 0));
  await delay(180);
  await screenshot(page, '26-v05-result-top-1440.png');
  await page.locator('.quote-section').scrollIntoViewIfNeeded();
  await screenshot(page, '27-v05-quote-cards-1440.png');

  // Clicking a quote card still opens the left-shift reader + right sidecar.
  await page.evaluate(() => window.scrollTo(0, 0));
  await page.locator('.evidence-card .card-title').first().click();
  await page.waitForSelector('.workbench.is-split', { timeout: 5000 });
  await page.waitForFunction(() => document.querySelectorAll('mark.fzs-quote-flash').length >= 1, null, {
    timeout: 5000,
  });
  await page.waitForFunction(
    () => (window.__scrollCalls || []).some((call) => String(call.className).includes('fzs-quote-flash')),
    null,
    { timeout: 5000 },
  );
  await delay(380);
  const splitRatio = await page.evaluate(
    () => document.querySelector('.main-col').getBoundingClientRect().width / window.innerWidth,
  );
  check(splitRatio > 0.42 && splitRatio < 0.46, `left pane narrows to 44% (${(splitRatio * 100).toFixed(1)}%)`);
  check((await page.locator('#reader-title').textContent()).trim().length > 0, 'reader shows an original-quote title');
  check(
    ((await page.locator('.reader-kicker').textContent()) || '').trim() === '原话阅读',
    'reader shell copy uses 原话阅读, not 证据阅读',
  );
  check(
    (await page.locator('#reader-prev').getAttribute('aria-label')) === '上一条原话',
    'reader pager labels use 原话',
  );
  check(
    !/反悔代价|退出成本|证据/.test((await page.locator('#reader').textContent()) || ''),
    'open reader renders no 反悔代价/退出成本/证据 UI words',
  );
  check((await page.locator('.reader-doc').count()) === 1, 'reader renders our own DOM document');
  check((await page.locator('.reader-content').count()) === 1, 'reader renders the full content_text');
  check(
    (await page.locator('#reader-sidecar-label').textContent()).trim() === '在右侧附属窗口打开知乎原页（保持登录态）',
    'reader sidecar label is exact',
  );
  check((await page.evaluate(() => document.querySelectorAll('iframe').length)) === 0, 'no embedded frames in the document');
  check(
    (await page.locator('.reader-content').textContent()).trim().length > 40,
    'reader renders ContentText',
  );
  const mark = page.locator('mark.fzs-quote-flash');
  check((await mark.count()) === 1, 'reader wraps exactly one quote in mark.fzs-quote-flash');
  const markText = (await mark.first().textContent()).trim();
  const firstQuote = (await page.locator('.card-quote').first().textContent()).trim();
  check(markText === firstQuote, 'the highlighted mark is the card quote verbatim');
  const markStyle = await mark.first().evaluate((element) => {
    const style = getComputedStyle(element);
    return {
      animationName: style.animationName,
      iterationCount: style.animationIterationCount,
      backgroundColor: style.backgroundColor,
    };
  });
  check(markStyle.animationName === 'fzsFlash', 'quote mark runs the fzsFlash animation');
  check(markStyle.iterationCount === '2', 'quote flashes exactly twice');
  check(!/rgba\(0, 0, 0, 0\)/.test(markStyle.backgroundColor), 'quote mark has a terracotta wash');
  const scrollCall = await page.evaluate(() =>
    (window.__scrollCalls || []).find((call) => String(call.className).includes('fzs-quote-flash')),
  );
  check(Boolean(scrollCall), 'reader calls scrollIntoView for the quote mark');
  check(scrollCall.block === 'center' && scrollCall.behavior === 'smooth', 'quote scroll is centered and smooth');
  await page.evaluate(() => window.scrollTo(0, 0));
  await delay(380);
  await screenshot(page, '04-split-reader-1440.png');

  // v0.6: the top card is a backend synthesis, so it carries no [n] chip. The
  // quote cards themselves stay clickable (verified above).
  check((await page.locator('#top-regret-slot .cite-chip').count()) === 0, 'summary top card has no [n] chip');
  await page.locator('.evidence-card[data-card-n="1"] .card-title').click();
  await page.waitForFunction(
    () => (document.querySelector('#reader-count') || {}).textContent?.trim().startsWith('1 /'),
    null,
    { timeout: 5000 },
  );
  check(
    (await page.locator('#reader-count').textContent()).trim().startsWith('1 /'),
    'quote cards still open the matching global quote',
  );
  await page.locator('#reader-close').click();
  await page.waitForFunction(
    () => document.querySelector('#reader')?.getAttribute('aria-hidden') === 'true',
    null,
    { timeout: 5000 },
  );

  // v0.6: zhihu_comment cards carry votes=0 (no inherited advertorial upvotes),
  // so neither the card chip nor the reader metadata may claim "赞同 0".
  const commentCard = page.locator('.evidence-card[data-card-n="2"]');
  check((await commentCard.count()) === 1, 'comment-derived quote card is present');
  const commentSource = ((await commentCard.locator('.card-source').textContent()) || '').replace(/\s+/g, ' ');
  check(!commentSource.includes('赞同'), 'comment quote card shows no inherited vote count');
  await commentCard.locator('.card-title').click();
  await page.waitForFunction(
    () => (document.querySelector('#reader-count') || {}).textContent?.trim().startsWith('2 /'),
    null,
    { timeout: 5000 },
  );
  const readerVotes = await page.evaluate(() => {
    const rows = Array.from(document.querySelectorAll('#reader-body .reader-meta-grid > div'));
    const row = rows.find((item) => ((item.querySelector('dt') || {}).textContent || '').trim() === '赞同');
    return row ? ((row.querySelector('dd') || {}).textContent || '').trim() : null;
  });
  check(readerVotes === '未提供', `reader treats zero-vote comment cards as 未提供 (${readerVotes})`);
  check(
    !/赞同\s*0/.test((await page.locator('#reader-body').textContent()) || ''),
    'reader never claims a zero-vote comment has 0 upvotes',
  );
  await delay(220);
  await screenshot(page, '37-v06-reader-comment-votes-1440.png');
  await page.click('#reader-close');
  await page.waitForFunction(
    () => document.querySelector('#reader')?.getAttribute('aria-hidden') === 'true',
    null,
    { timeout: 5000 },
  );

  const searchNextNote = (await page.locator('.next-step-note').textContent()).trim();
  check(searchNextNote.includes('最多 10 轮'), 'search next-step promises a 10-round free chat, not 3');
  await openFuture(page);
  await assertBranchTabs(page, 'future buy', ['买了后悔的你'], '买了后悔的你');
  check(
    ((await page.locator('.chat-intro .serif').textContent()) || '').trim() ===
      '说说你为什么想买它，或者觉得自己能避开哪个坑？',
    'buy consumer first guide text is exact',
  );
  check((await page.locator('.round-label').first().textContent()).includes('最多 10 轮'), 'future self shows the 10-round guard');
  check((await page.locator('.round-dot').count()) === 0, 'future self no longer locks a 3-round meter');
  await sendChat(page, '我主要怕清理太麻烦，也怕用两个月就闲置。', 1);
  await sendChat(page, '基站我每周刷，拖布我有三块轮换。', 2);
  await sendChat(page, '边角我自己补，耗材预算我算过。', 3);
  check((await page.locator('.chat-msg').count()) >= 6, 'three future-self rounds rendered');
  check((await page.locator('.assistant-body .cite-chip').count()) >= 1, 'future-self replies expose clickable citations');
  check((await page.locator('#future-cta .outcome-panel').count()) === 1, 'persistent close/archive CTA stays in the future chat');
  const buyBranches = await mockSimulateBranches(page);
  check(buyBranches.length === 3 && buyBranches.every((branch) => branch === 'default'), 'POST /simulate sends branch=default for buy_or_not');
  const buyStore = await mockStoreDecision(page);
  check(
    buyStore.branchValues.length === 1 && buyStore.branchValues[0] === 'default',
    'mock stores buy messages under the default branch',
  );
  await waitForToastsToClear(page);
  await page.evaluate(() => window.scrollTo(0, 0));
  await delay(180);
  const stickyCta = await page.evaluate(() => {
    const slot = document.querySelector('#future-cta');
    if (!slot) return null;
    const style = getComputedStyle(slot);
    const rect = slot.getBoundingClientRect();
    return { position: style.position, top: rect.top, bottom: rect.bottom, viewport: window.innerHeight };
  });
  check(Boolean(stickyCta) && stickyCta.position === 'sticky', 'future CTA uses sticky positioning');
  check(Boolean(stickyCta) && stickyCta.top < stickyCta.viewport && stickyCta.bottom > 0, 'future CTA stays in the viewport');
  await page.locator('.chat-shell').scrollIntoViewIfNeeded();
  await screenshot(page, '05-future-1440.png');
  await page.locator('#future-cta').scrollIntoViewIfNeeded();
  await screenshot(page, '05b-future-cta-1440.png');

  await page.click('#outcome-dissuaded');
  await page.waitForURL(/#\/archive\//, { timeout: 15000 });
  await page.waitForSelector('#feedback-form', { timeout: 15000 });
  check((await page.locator('.outcome-badge.is-dissuaded').count()) >= 1, 'dissuaded outcome recorded in the archive');
  const archiveQuotes = await page.locator('.archive-quote').count();
  check(archiveQuotes >= MIN_CARDS && archiveQuotes <= MAX_BUY_CARDS, `archive keeps 3–6 quote cards (${archiveQuotes})`);
  check((await page.locator('.archive-chat-group').count()) === 1, 'archive groups the buy chat under one branch');
  check(
    ((await page.locator('.archive-chat-group summary').first().textContent()) || '').includes('买了后悔的你'),
    'archive buy chat group is labelled 买了后悔的你',
  );
  check(
    !/证据/.test((await page.evaluate(() => document.querySelector('#view-root').textContent)) || ''),
    'archive uses 原话 vocabulary for quote records',
  );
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

/* ---------------------------------------------------------------------------
   Compare (GPU, A/N labels) + branch tabs
   ------------------------------------------------------------------------- */

async function runCompare(browser, base) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  await installBrowserStubs(context);
  const page = await context.newPage();
  page.__base = base;
  const externalRequests = [];
  attachDiagnostics(page, externalRequests);
  await gotoHome(page);
  await fillClarify(page, '显卡选 A 卡还是 N 卡，我主要玩光追 3A，该怎么权衡？');
  await page.click('#clarify-submit');
  await page.waitForURL(/#\/search\//, { timeout: 15000 });
  await page.waitForFunction(
    ({ min, max }) => {
      const cards = document.querySelectorAll('.evidence-card:not(.is-skeleton)').length;
      return cards >= min && cards <= max && document.querySelectorAll('.card-quote').length === cards;
    },
    { min: MIN_CARDS, max: MAX_COMPARE_CARDS },
    { timeout: 30000 },
  );
  await page.waitForSelector('#to-future', { timeout: 30000 });
  await assertTopSummary(page, 'compare search', [
    { label: '选A卡', includes: '驱动' },
    { label: '选N卡', includes: '显存' },
  ]);
  const compareCardCount = await page.locator('.evidence-card:not(.is-skeleton)').count();
  check(
    compareCardCount >= MIN_CARDS && compareCardCount <= MAX_COMPARE_CARDS,
    `compare: 3–8 minimum-cover cards (${compareCardCount})`,
  );
  await assertQuoteCards(page, 'compare search', {
    max: MAX_COMPARE_CARDS,
    groupTitles: ['选A卡的后悔点', '选N卡的后悔点'],
  });
  check((await page.locator('.quote-group').count()) === 2, 'compare: quotes are split into two option groups');
  const groupOptions = await page.locator('.quote-group').evaluateAll((nodes) => nodes.map((node) => node.dataset.option));
  check(groupOptions.includes('A卡') && groupOptions.includes('N卡'), 'compare: quote groups carry their option label');
  check(
    (await page.locator('.card-title').allTextContents()).every((title) => !/矿卡|二手/.test(title)),
    'compare: noise cards excluded',
  );
  await assertAvoidedFold(page, 'compare search');
  const compareFold = page.locator('.avoided-fold').first();
  const compareFoldText = (await compareFold.locator('summary').textContent()).replace(/\s+/g, ' ');
  check(compareFoldText.includes('已为你排除 1 个常见坑'), 'compare: fold states the honest excluded count');
  await compareFold.locator('summary').click();
  check((await compareFold.locator('.regret-point').count()) >= 1, 'compare: expanded fold keeps excluded risk details');
  check((await compareFold.locator('.avoided-evidence-card').count()) >= 1, 'compare: expanded fold carries quote cards');
  await compareFold.locator('.avoided-evidence-card').first().click();
  await page.waitForSelector('.workbench.is-split', { timeout: 5000 });
  check((await page.locator('#reader-title').textContent()).trim().length > 0, 'compare: fold quote opens the reader');
  await page.click('#reader-close');
  await page.waitForFunction(() => document.querySelector('#reader')?.getAttribute('aria-hidden') === 'true', null, {
    timeout: 5000,
  });
  await assertNoHorizontalOverflow(page, 'compare 1440 search');
  await page.locator('.quote-group').first().scrollIntoViewIfNeeded();
  await screenshot(page, '20-compare-search-1440.png');
  await page.locator('.avoided-fold').scrollIntoViewIfNeeded();
  await screenshot(page, '20b-compare-quotes-1440.png');

  await openFuture(page);
  await assertBranchTabs(page, 'compare future', ['选了A卡后悔的你', '选了N卡后悔的你'], '选了A卡后悔的你');
  check(
    ((await page.locator('.chat-intro .serif').textContent()) || '').trim() ===
      '说说你为什么倾向选「A卡」，或者觉得自己能避开它的坑？',
    'compare first guide text uses 倾向选「A卡」',
  );
  check(!/想买/.test((await page.locator('.future-view').textContent()) || ''), 'compare branch chat never says 想买');
  await sendChat(page, '我更怕驱动黑屏，FSR 画质我能接受。', 1);
  const aReply = ((await page.locator('.assistant-body').last().textContent()) || '').replace(/\s+/g, ' ');
  check(aReply.includes('A 卡') && aReply.includes('驱动'), 'A branch reply stays on the A-card evidence');
  check(!aReply.includes('N 卡'), 'A branch reply does not leak the N-card branch');
  await switchBranch(page, '选了N卡后悔的你');
  check(
    ((await page.locator('.chat-intro .serif').textContent()) || '').trim() ===
      '说说你为什么倾向选「N卡」，或者觉得自己能避开它的坑？',
    'N branch guide states the current branch name',
  );
  check((await page.locator('.chat-msg').count()) === 0, 'switching branch shows that branch’s own empty history');
  check((await page.locator('.round-label').first().textContent()).includes('第 1 轮'), 'each branch keeps its own round');
  await sendChat(page, '我更怕显存不够，供电接口我会插紧。', 1);
  const nReply = ((await page.locator('.assistant-body').last().textContent()) || '').replace(/\s+/g, ' ');
  check(nReply.includes('N 卡') && nReply.includes('显存'), 'N branch reply stays on the N-card evidence');
  const nChips = await page.locator('.assistant-body').last().locator('.cite-chip').evaluateAll((nodes) =>
    nodes.map((node) => node.getAttribute('data-cite-n')),
  );
  check(
    nChips.length >= 2 && nChips[0] === '3' && nChips[1] === '4',
    `N branch local [1]/[2] map to global cards [3]/[4] (${nChips.join(',')})`,
  );
  await page.locator('.assistant-body').last().locator('.cite-chip').nth(1).click();
  await page.waitForFunction(
    () => (document.querySelector('#reader-count') || {}).textContent?.trim().startsWith('4 /'),
    null,
    { timeout: 5000 },
  );
  check(
    ((await page.locator('#reader-title').textContent()) || '').includes('12VHPWR'),
    'N branch second citation opens the global N-card quote (4)',
  );
  await page.click('#reader-close');
  await page.waitForFunction(() => document.querySelector('#reader')?.getAttribute('aria-hidden') === 'true', null, {
    timeout: 5000,
  });
  await switchBranch(page, '选了A卡后悔的你');
  check((await page.locator('.chat-msg').count()) === 2, 'switching back to A keeps its two messages');
  check((await page.locator('.chat-user-bubble').first().textContent()).includes('驱动黑屏'), 'A history is isolated');
  check((await page.locator('.round-label').first().textContent()).includes('第 2 轮'), 'A branch round is preserved');
  const compareBranches = await mockSimulateBranches(page);
  check(
    compareBranches.includes('A卡') && compareBranches.includes('N卡'),
    'POST /simulate sends exact compare option labels as branch',
  );
  const compareStore = await mockStoreDecision(page);
  check(
    compareStore.branchValues.includes('A卡') && compareStore.branchValues.includes('N卡'),
    'mock keeps isolated sim_messages per compare branch',
  );
  check((await page.locator('#future-cta .outcome-panel').count()) === 1, 'compare: persistent 劝退/决定冲 CTA remains');
  await waitForToastsToClear(page);
  await page.locator('#future-cta').scrollIntoViewIfNeeded();
  await screenshot(page, '21-compare-future-1440.png');
  check(externalRequests.length === 0, 'compare flow makes no external requests');
  await context.close();
}

/* ---------------------------------------------------------------------------
   Software-vs-hardware compare with branch history isolation + archive mapping
   ------------------------------------------------------------------------- */

async function runBranches(browser, base) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  await installBrowserStubs(context);
  const page = await context.newPage();
  page.__base = base;
  const externalRequests = [];
  attachDiagnostics(page, externalRequests);

  await gotoHome(page);
  await fillClarify(page, '家庭照片和影音素材越来越多，自建 NAS 还是继续买网盘会员？');
  await page.click('#clarify-submit');
  await page.waitForURL(/#\/search\//, { timeout: 15000 });
  await page.waitForFunction(
    (max) => {
      const cards = document.querySelectorAll('.evidence-card:not(.is-skeleton)').length;
      return cards >= 3 && cards <= max && document.querySelectorAll('.card-quote').length === cards;
    },
    MAX_COMPARE_CARDS,
    { timeout: 30000 },
  );
  await page.waitForSelector('#to-future', { timeout: 30000 });
  await assertTopSummary(page, 'branch compare search', [
    { label: '选自建 NAS', includes: '硬盘' },
    { label: '选网盘会员', includes: '限速' },
  ]);
  await assertQuoteCards(page, 'branch compare search', {
    max: MAX_COMPARE_CARDS,
    groupTitles: ['选自建 NAS的后悔点', '选网盘会员的后悔点'],
  });
  check((await page.locator('.quote-group').count()) === 2, 'software-vs-hardware compare has two quote groups');
  check(
    (await page.locator('.quote-group-title').allTextContents()).join('|').includes('自建 NAS'),
    'hardware option title keeps its exact label',
  );
  await page.evaluate(() => window.scrollTo(0, 0));
  await screenshot(page, '28-v05-compare-top-1440.png');

  await openFuture(page);
  await assertBranchTabs(
    page,
    'NAS future',
    ['选了自建 NAS后悔的你', '选了网盘会员后悔的你'],
    '选了自建 NAS后悔的你',
  );
  check(
    ((await page.locator('.chat-intro .serif').textContent()) || '').trim() ===
      '说说你为什么倾向选「自建 NAS」，或者觉得自己能避开它的坑？',
    'compare guide quotes the full current branch option label',
  );
  check(!/想买/.test((await page.locator('.future-view').textContent()) || ''), 'software-vs-hardware chat never says 想买');
  await sendChat(page, '我更怕坏盘恢复，硬盘电费我算过能接受。', 1);
  const nasReply = ((await page.locator('.assistant-body').last().textContent()) || '').replace(/\s+/g, ' ');
  check(nasReply.includes('自建 NAS') || nasReply.includes('硬盘'), 'NAS branch reply stays on its own evidence');
  await switchBranch(page, '选了网盘会员后悔的你');
  check((await page.locator('.chat-msg').count()) === 0, 'switching to the software branch starts from its own history');
  await sendChat(page, '限速我能接受，但审核风险有点怕。', 1);
  const cloudReply = ((await page.locator('.assistant-body').last().textContent()) || '').replace(/\s+/g, ' ');
  check(cloudReply.includes('网盘会员') || cloudReply.includes('限速'), 'software branch reply stays on its own evidence');
  const cloudChips = await page.locator('.assistant-body').last().locator('.cite-chip').evaluateAll((nodes) =>
    nodes.map((node) => node.getAttribute('data-cite-n')),
  );
  check(
    cloudChips.length >= 2 && cloudChips[0] === '3' && cloudChips[1] === '4',
    `software branch local [1]/[2] map to global cards [3]/[4] (${cloudChips.join(',')})`,
  );
  await screenshot(page, '29-v05-branch-switch-1440.png');
  await switchBranch(page, '选了自建 NAS后悔的你');
  check((await page.locator('.chat-msg').count()) === 2, 'switching back keeps the NAS branch history');
  check((await page.locator('.chat-user-bubble').first().textContent()).includes('坏盘恢复'), 'NAS branch history is isolated');
  check((await page.locator('.round-label').first().textContent()).includes('第 2 轮'), 'NAS branch round is preserved');
  const branchRequests = await mockSimulateBranches(page);
  check(
    branchRequests.includes('自建 NAS') && branchRequests.includes('网盘会员'),
    'POST /simulate sends exact software/hardware branch labels',
  );

  // Archive: group messages by branch and remap branch-local citations.
  await page.click('#outcome-dissuaded');
  await page.waitForURL(/#\/archive\//, { timeout: 15000 });
  await page.waitForSelector('#feedback-form', { timeout: 15000 });
  await page.waitForTimeout(500);
  const groups = await page.locator('.archive-chat-group').count();
  check(groups === 2, `archive groups compare chat by branch (${groups})`);
  const groupSummary = (await page.locator('.archive-chat-group summary').allTextContents()).map((item) => item.trim());
  check(
    groupSummary.some((text) => text.includes('选了自建 NAS后悔的你')) &&
      groupSummary.some((text) => text.includes('选了网盘会员后悔的你')),
    'archive branch summaries name both options',
  );
  const cloudGroup = page.locator('.archive-chat-group[data-branch="网盘会员"]');
  check((await cloudGroup.count()) === 1, 'archive keeps the raw branch key on the software group');
  await cloudGroup.locator('summary').click();
  check((await cloudGroup.getAttribute('open')) !== null, 'archive branch group expands');
  const archiveChips = await cloudGroup.locator('.cite-chip').evaluateAll((nodes) =>
    nodes.map((node) => node.getAttribute('data-cite-n')),
  );
  check(
    archiveChips.includes('3') && archiveChips.includes('4'),
    `archive remaps branch-local citations to global cards (${archiveChips.join(',')})`,
  );
  await cloudGroup.locator('.cite-chip').nth(1).click();
  await page.waitForFunction(
    () => (document.querySelector('#reader-count') || {}).textContent?.trim().startsWith('4 /'),
    null,
    { timeout: 5000 },
  );
  check(
    ((await page.locator('#reader-title').textContent()) || '').length > 0,
    'archive branch citation still opens the matching global quote',
  );
  await page.click('#reader-close');
  await page.waitForFunction(() => document.querySelector('#reader')?.getAttribute('aria-hidden') === 'true', null, {
    timeout: 5000,
  });
  await waitForToastsToClear(page);
  await cloudGroup.scrollIntoViewIfNeeded();
  await screenshot(page, '30-v05-archive-branches-1440.png');
  await assertNoHorizontalOverflow(page, 'branch compare archive');
  check(externalRequests.length === 0, 'software-vs-hardware branch flow makes no external requests');
  await context.close();
}

/* ---------------------------------------------------------------------------
   Non-consumer buy guide text
   ------------------------------------------------------------------------- */

async function runNonConsumerGuide(browser, base) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  await installBrowserStubs(context);
  const page = await context.newPage();
  page.__base = base;
  const externalRequests = [];
  attachDiagnostics(page, externalRequests);

  await gotoHome(page);
  await fillClarify(page, '30 岁想辞职读研，值不值得？');
  await submitClarifyAndWaitForSearch(page);
  await openFuture(page);
  await assertBranchTabs(page, 'non-consumer future', ['买了后悔的你'], '买了后悔的你');
  check(
    ((await page.locator('.chat-intro .serif').textContent()) || '').trim() ===
      '说说你为什么想选这条路，或者觉得自己能避开哪个坑？',
    'buy non-consumer guide text is exact (no 想买)',
  );
  check(!/想买/.test((await page.locator('.future-view').textContent()) || ''), 'non-consumer buy chat never says 想买');
  await waitForToastsToClear(page);
  await screenshot(page, '31-v05-nonconsumer-guide-1440.png');
  check(externalRequests.length === 0, 'non-consumer guide flow makes no external requests');
  await context.close();
}

/* ---------------------------------------------------------------------------
   Remaining v0.4 scenarios, updated to the v0.5 DOM
   ------------------------------------------------------------------------- */

async function runMobile(browser, base) {
  const context = await browser.newContext({
    viewport: { width: 400, height: 844 },
    isMobile: true,
    hasTouch: true,
    deviceScaleFactor: 1,
  });
  await installBrowserStubs(context);
  const page = await context.newPage();
  page.__base = base;
  const externalRequests = [];
  attachDiagnostics(page, externalRequests);

  await gotoHome(page);
  await assertHomePool(page, '400 home');
  await assertNoHorizontalOverflow(page, '400 home');
  await assertNoDuplicateIds(page, '400 home');
  await screenshot(page, '08-mobile-home-400.png');

  await fillClarify(page, '租房四十平，想买由利 X5，值得吗？');
  await submitClarifyAndWaitForSearch(page);
  await assertTopSummary(page, '400 search', [{ includes: '主刷' }]);
  await assertQuoteCards(page, '400 search');
  await assertNoSuggestionChips(page, '400 search');
  await assertNoHorizontalOverflow(page, '400 search');
  await page.evaluate(() => window.scrollTo(0, 0));
  await screenshot(page, '09a-mobile-search-top-400.png');
  await page.evaluate(() => window.scrollTo(0, 0));
  await screenshot(page, '31-v05-mobile-top-400.png');
  await page.locator('.evidence-card:not(.is-skeleton)').first().scrollIntoViewIfNeeded();
  await page.evaluate(() => window.scrollBy(0, -80));
  await screenshot(page, '09-mobile-search-400.png');

  await page.locator('.evidence-card .card-title').first().click();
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
  check((await page.locator('mark.fzs-quote-flash').count()) === 1, '400 sheet highlights the quote');
  const mobileQuote = await page.locator('mark.fzs-quote-flash').first().evaluate((element) => {
    const style = getComputedStyle(element);
    return { animationName: style.animationName, iterationCount: style.animationIterationCount };
  });
  check(mobileQuote.animationName === 'fzsFlash', '400 sheet runs the same quote flash');
  await screenshot(page, '10-mobile-reader-sheet-400.png');
  await delay(900);
  await screenshot(page, '19-v03-reader-mark-400.png');
  await page.click('#reader-close');
  await page.waitForFunction(() => !document.body.classList.contains('has-sheet'), null, { timeout: 5000 });
  await assertNoHorizontalOverflow(page, '400 after closing reader');

  const mobileFold = page.locator('.avoided-fold').first();
  check((await mobileFold.count()) === 1, '400 search renders the avoided fold');
  await mobileFold.locator('summary').scrollIntoViewIfNeeded();
  await mobileFold.locator('summary').click();
  check((await mobileFold.getAttribute('open')) !== null, '400 avoided fold expands');
  check((await page.locator('.avoided-evidence-card').count()) >= 1, '400 expanded fold shows quote cards');
  await assertNoHorizontalOverflow(page, '400 expanded avoided fold');
  await screenshot(page, '22-mobile-avoided-fold-400.png');
  check(externalRequests.length === 0, '400 mobile flow makes no external requests');
  await context.close();
}

async function runEmptyEvidence(browser, base) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  await installBrowserStubs(context);
  const page = await context.newPage();
  page.__base = base;
  const externalRequests = [];
  attachDiagnostics(page, externalRequests);

  await page.goto(`${base}/?mock=1&empty=1#/home`, { waitUntil: 'domcontentloaded' });
  await page.waitForSelector('.pool-card', { timeout: 15000 });
  await fillClarify(page, '想买扫地机器人，但担心搜不到真实后悔。');
  await page.click('#clarify-submit');
  await page.waitForURL(/#\/search\//, { timeout: 15000 });
  await page.waitForSelector('.empty-state .empty-title', { timeout: 30000 });
  await page.waitForFunction(
    () => (document.querySelector('#search-status')?.textContent || '').includes('反搜完成'),
    null,
    { timeout: 30000 },
  );
  check((await page.locator('.evidence-card').count()) === 0, 'empty evidence renders zero fake cards');
  check((await page.locator('.card-quote').count()) === 0, 'empty evidence renders no quote cards');
  check((await page.locator('.top-regret-card').count()) === 0, 'empty evidence renders no fake top summary');
  check((await page.locator('#to-future').count()) === 0, 'empty evidence does not offer a fake next step');
  const emptyCopy = await page.locator('.empty-state .empty-copy').first().textContent();
  check(emptyCopy.includes('不放卡片') && emptyCopy.includes('不拿摘要凑数'), 'empty state is honest about no fabricated cards');
  const status = await page.locator('#search-status').textContent();
  check(status.includes('0 条') || status.includes('0 条原话'), 'status line reports zero quotes honestly');
  await assertNoBannedResultWords(page, '1440 empty evidence');
  await assertNoHorizontalOverflow(page, '1440 empty evidence');
  await page.locator('.empty-state').scrollIntoViewIfNeeded();
  await waitForToastsToClear(page);
  await screenshot(page, '17-v03-empty-evidence-1440.png');
  check(externalRequests.length === 0, 'empty evidence flow makes no external requests');
  await context.close();
}

async function runDegradedHome(browser, base) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  await installBrowserStubs(context);
  const page = await context.newPage();
  page.__base = base;
  const externalRequests = [];
  attachDiagnostics(page, externalRequests);

  await page.goto(`${base}/?mock=1&hotfail=1#/home`, { waitUntil: 'domcontentloaded' });
  await page.waitForSelector('.pool-card', { timeout: 15000 });
  await page.waitForSelector('.pool-group', { timeout: 15000 });
  check(
    (await page.locator('#pool-note').isVisible()) === true,
    'degraded home shows an honest note instead of pretending live hot data',
  );
  const note = await page.locator('#pool-note').textContent();
  check(note.includes('编辑精选') && note.includes('不是实时热度'), 'degraded note labels curated fallback honestly');
  check((await page.locator('.pool-group').count()) === 4, 'degraded home still renders 4 curated categories');
  check((await page.locator('.pinned-item').count()) >= 3, 'degraded home still pins real-feedback topics');
  await assertNoHorizontalOverflow(page, '1440 degraded home');
  await page.waitForSelector('#pool-note', { timeout: 5000 });
  await page.locator('#pool-note').scrollIntoViewIfNeeded();
  await screenshot(page, '18-v03-home-degraded-1440.png');
  check(externalRequests.length === 0, 'degraded home flow makes no external requests');
  await context.close();
}

async function runQuota402(browser, base) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  await installBrowserStubs(context);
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
  check(quotaCopy === '免费体验已用完，填入你的 DeepSeek Key 可继续；不占免费次数，DeepSeek 费用由你的账户承担，知乎检索仍使用站方额度', '402 dialog uses the canonical quota message');
  await screenshot(page, '11-quota-402-1440.png');

  await page.click('#quota-open-key');
  await page.waitForSelector('#key-dialog[open]', { timeout: 5000 });
  await screenshot(page, '12-key-dialog-1440.png');
  await page.fill('#key-input', 'sk-mock-smoke-1234567890');
  await page.click('#key-save');
  await page.waitForFunction(() => (document.querySelector('#quota-chip') || {}).textContent?.includes('自带 Key'), null, {
    timeout: 10000,
  });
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
    ({ min, max }) => {
      const cards = document.querySelectorAll('.evidence-card:not(.is-skeleton)').length;
      return cards >= min && cards <= max && document.querySelectorAll('.card-quote').length === cards;
    },
    { min: MIN_CARDS, max: MAX_BUY_CARDS },
    { timeout: 30000 },
  );
  await assertTopSummary(page, '1440 BYOK search', [{ includes: '主刷' }]);
  await assertQuoteCards(page, '1440 BYOK search');
  check((await page.locator('#quota-chip').textContent()).includes('自带 Key'), 'quota chip switches to 自带 Key');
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
  await installBrowserStubs(context);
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
    'stopped search explains retained quotes',
  );
  const afterStopQuota = await page.locator('#quota-chip').textContent();
  check(afterStopQuota.includes('1/2'), `stopping keeps one free charge consumed (${afterStopQuota.trim()})`);
  check(
    (await page.locator('.evidence-card:not(.is-skeleton)').count()) >= 1,
    'stopped search retains quotes already received',
  );
  await page.locator('.evidence-card:not(.is-skeleton)').first().scrollIntoViewIfNeeded();
  await screenshot(page, '14-stop-aborted-1440.png');

  await page.click('#retry-search');
  await page.waitForFunction(
    ({ min, max }) => {
      const cards = document.querySelectorAll('.evidence-card:not(.is-skeleton)').length;
      return cards >= min && cards <= max && document.querySelectorAll('.card-quote').length === cards;
    },
    { min: MIN_CARDS, max: MAX_BUY_CARDS },
    { timeout: 30000 },
  );
  await page.waitForSelector('#to-future', { timeout: 30000 });
  const afterRetryQuota = await page.locator('#quota-chip').textContent();
  check(afterRetryQuota.includes('1/2'), 'same-decision retry does not double-charge free quota');
  await assertNoBannedResultWords(page, 'stopped/retry');
  await assertNoHorizontalOverflow(page, '1440 stopped/retry');
  check(externalRequests.length === 0, 'stop/retry flow makes no external requests');
  await context.close();
}

async function runReviewTitle(browser, base) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  await installBrowserStubs(context);
  const page = await context.newPage();
  page.__base = base;
  const externalRequests = [];
  attachDiagnostics(page, externalRequests);

  await page.goto(`${base}/?mock=1&reviewtitle=1#/home`, { waitUntil: 'domcontentloaded' });
  await page.waitForSelector('#composer-input', { timeout: 15000 });
  await page.waitForSelector('.pool-card', { timeout: 15000 });
  await fillClarify(page, '预算 4000，租房养猫，想买一台带基站的扫地机器人，值不值得？');
  await submitClarifyAndWaitForSearch(page, { minCards: 4, maxCards: 5 });
  const reviewTitle = (await page.locator('.evidence-card[data-card-n="9"] .card-title').textContent()).trim();
  check(reviewTitle === '一条真实使用反馈', `review-like video title gets a neutral fallback (${reviewTitle})`);
  check(!REVIEW_WORD_RE.test(reviewTitle), 'review-like title is not presented as a genuine regret post');
  check(
    !(await page.locator('#view-root').textContent()).includes('深度体验报告'),
    'raw 深度体验报告 headline never reaches the rendered page',
  );
  const externalTitle = (await page.locator('.evidence-card[data-card-n="3"] .card-title').textContent()).trim();
  check(
    externalTitle === 'Robot vacuums help, but they are not a hands-off appliance',
    'real external title stays the cleaned real title',
  );
  check(!(await page.locator('#view-root').textContent()).includes('外站用户的原话'), 'no 外站用户的原话 fallback rendered');
  await assertNoHorizontalOverflow(page, 'review-title 1440 search');
  await page.locator('.evidence-card[data-card-n="9"]').scrollIntoViewIfNeeded();
  await waitForToastsToClear(page);
  await screenshot(page, '23-review-title-1440.png');
  check(externalRequests.length === 0, 'review-title flow makes no external requests');
  await context.close();
}

async function runMostlyAvoided(browser, base) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  await installBrowserStubs(context);
  const page = await context.newPage();
  page.__base = base;
  const externalRequests = [];
  attachDiagnostics(page, externalRequests);

  await page.goto(`${base}/?mock=1&mostlyavoided=1#/home`, { waitUntil: 'domcontentloaded' });
  await page.waitForSelector('.pool-card', { timeout: 15000 });
  await fillClarify(page, '预算 4000，租房养猫，想买一台带基站的扫地机器人，值不值得？');
  await submitClarifyAndWaitForSearch(page);
  await assertTopSummary(page, 'mostly-avoided search', [{ includes: '主刷' }]);
  await assertQuoteCards(page, 'mostly-avoided search');
  const fold = page.locator('.avoided-fold').first();
  check((await fold.count()) === 1, 'mostly-avoided search renders the avoided fold');
  check((await fold.getAttribute('open')) === null, 'mostly-avoided fold starts collapsed');
  const foldText = (await fold.locator('summary').textContent()).replace(/\s+/g, ' ');
  check(foldText.includes('已为你排除 3 个常见坑'), 'fold summary states the exact excluded count');
  await fold.locator('summary').click();
  check((await fold.getAttribute('open')) !== null, 'mostly-avoided fold expands');
  check((await fold.locator('.regret-point').count()) === 3, 'expanded fold lists all three avoided risks');
  check((await fold.locator('.avoided-evidence-card').count()) >= 3, 'expanded fold keeps clickable quote cards');
  check(
    !(await page.locator('#view-root').textContent()).includes('不硬劝你买'),
    'the old honest-summary paragraph is gone from the result page',
  );
  await assertNoHorizontalOverflow(page, 'mostly-avoided 1440 search');
  await fold.scrollIntoViewIfNeeded();
  await waitForToastsToClear(page);
  await screenshot(page, '24-mostly-avoided-1440.png');
  check(externalRequests.length === 0, 'mostly-avoided flow makes no external requests');
  await context.close();
}

async function waitForAssistantCount(page, count) {
  await page.waitForFunction((expected) => document.querySelectorAll('.assistant-meta').length >= expected, count, {
    timeout: 25000,
  });
}

async function runChatLimit(browser, base) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  await installBrowserStubs(context);
  const page = await context.newPage();
  page.__base = base;
  const externalRequests = [];
  attachDiagnostics(page, externalRequests);

  await gotoHome(page);
  await fillClarify(page, '想买扫地机器人，家里有猫，担心用两个月就闲置');
  await submitClarifyAndWaitForSearch(page);
  await openFuture(page);
  await assertBranchTabs(page, 'chat limit future', ['买了后悔的你'], '买了后悔的你');
  check((await page.locator('.round-label').first().textContent()).includes('第 1 轮'), '10-round chat starts at round 1');
  await sendChat(page, '基站我每周刷，拖布有三块轮换，这两个坑别再重复了。', 1);
  const correctionReply = ((await page.locator('.assistant-body').last().textContent()) || '').replace(/\s+/g, ' ');
  check(
    correctionReply.includes('基站清洗') && /记下了/.test(correctionReply),
    'model visibly acknowledges the 基站 correction',
  );
  check(!correctionReply.includes('你刚说愿意每周刷基站'), 'correction reply is not the old fixed template');
  await assertNoSuggestionChips(page, 'chat limit after correction');

  for (let round = 2; round <= 10; round += 1) {
    await page.fill('#chat-input', `继续，第 ${round} 轮说说还没核对过的地方。`);
    await page.click('#chat-send');
    await waitForAssistantCount(page, round);
    if (round === 4) {
      check((await page.locator('.round-label').first().textContent()).includes('最多 10 轮'), 'chat continues freely past round 3');
      check(!(await page.locator('#chat-input').isDisabled()), 'round 4 input is still enabled (no 3-round lock)');
      await assertNoSuggestionChips(page, 'chat limit round 4');
    }
  }

  const finalLabel = (await page.locator('.round-label').first().textContent()).trim();
  check(finalLabel.includes('10 轮') && finalLabel.includes('已到上限'), 'chat ends at the 10-round guard');
  check(await page.locator('#chat-input').isDisabled(), 'chat input locks after 10 rounds');
  check(await page.locator('#chat-send').isDisabled(), 'send locks after 10 rounds');
  check((await page.locator('.suggest-chip').count()) === 0, 'no suggestions are offered past the 10-round guard');
  const composerNote = (await page.locator('#chat-composer-note').textContent()).trim();
  check(composerNote.includes('到上限'), 'composer note states the round limit honestly');
  check((await page.locator('#future-cta .outcome-panel').count()) === 1, '劝退/决定冲 CTA remains at the 10-round limit');
  await page.evaluate(() => window.scrollTo(0, 0));
  await delay(180);
  const sticky = await page.evaluate(() => {
    const slot = document.querySelector('#future-cta');
    if (!slot) return null;
    const rect = slot.getBoundingClientRect();
    return { position: getComputedStyle(slot).position, top: rect.top, bottom: rect.bottom, viewport: window.innerHeight };
  });
  check(Boolean(sticky) && sticky.position === 'sticky', 'chat CTA is sticky at the 10-round limit');
  check(Boolean(sticky) && sticky.top < sticky.viewport && sticky.bottom > 0, 'chat CTA stays visible at the 10-round limit');
  check((await page.locator('.chat-log').textContent()).indexOf('微软小冰') === -1, '10-round chat has no 微软小冰 copy');
  check((await page.locator('.chat-msg').count()) >= 20, 'ten rounds of messages are rendered');
  await page.locator('.chat-msg').last().scrollIntoViewIfNeeded();
  await page.evaluate(() => window.scrollBy(0, 150));
  await waitForToastsToClear(page);
  await screenshot(page, '25-chat-10-round-1440.png');
  check(externalRequests.length === 0, '10-round chat flow makes no external requests');
  await context.close();
}

/* ---------------------------------------------------------------------------
   v0.6 first-visit welcome modal / optional OAuth / local key / free CTA
   ------------------------------------------------------------------------- */

async function runWelcome(browser, base) {
  // A. fresh session, OAuth disabled (mock default), free CTA, reopen, save key.
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  const page = await context.newPage();
  page.__base = base;
  const externalRequests = [];
  attachDiagnostics(page, externalRequests);

  await page.goto(`${base}/?mock=1#/home`, { waitUntil: 'domcontentloaded' });
  await page.waitForSelector('#welcome-dialog[open]', { timeout: 15000 });
  await page.waitForSelector('#welcome-oauth-slot button', { timeout: 10000 });
  check(
    await page.evaluate((key) => sessionStorage.getItem(key) === '1', WELCOME_SEEN_KEY),
    'welcome marks itself seen once per browser session',
  );

  const modal = await page.evaluate(() => {
    const dialog = document.querySelector('#welcome-dialog');
    const rect = dialog.getBoundingClientRect();
    const style = getComputedStyle(dialog);
    return {
      background: style.backgroundColor,
      borderWidth: style.borderWidth,
      borderColor: style.borderColor,
      centerX: rect.left + rect.width / 2,
      centerY: rect.top + rect.height / 2,
      viewportWidth: window.innerWidth,
      viewportHeight: window.innerHeight,
      sections: dialog.querySelectorAll('.welcome-section').length,
    };
  });
  check(modal.background === 'rgb(255, 255, 255)', 'welcome dialog uses warm paper white');
  check(
    modal.borderWidth === '1px' && modal.borderColor === 'rgb(222, 220, 209)',
    'welcome dialog keeps the 1px #DEDCD1 border',
  );
  check(
    Math.abs(modal.centerX - modal.viewportWidth / 2) <= 2 &&
      Math.abs(modal.centerY - modal.viewportHeight / 2) <= 2,
    'welcome modal is centered in the viewport',
  );
  check(modal.sections === 2, 'welcome modal has the OAuth (A) and DeepSeek Key (B) sections');

  check((await page.locator('#welcome-key-input').getAttribute('type')) === 'password', 'welcome key input is a password field');
  check((await page.locator('#welcome-key-input').getAttribute('placeholder')) === 'sk-...', 'welcome key placeholder is sk-...');
  check(
    ((await page.locator('#welcome-key-save').textContent()) || '').trim() === '保存 Key（不占免费次数）',
    'welcome key save copy is exact',
  );
  const disclosure = '匿名与登录用户的知乎检索都由站方额度支持；BYOK 只替换 DeepSeek Key。';
  check(
    ((await page.locator('#welcome-dialog').textContent()) || '').includes(disclosure) &&
      ((await page.locator('#key-dialog').textContent()) || '').includes(disclosure),
    'welcome and key dialogs disclose the zhihu quota scope',
  );
  check(
    ((await page.locator('#welcome-free').textContent()) || '').trim() === '暂不配置，先免费体验 2 次 →',
    'welcome free CTA copy is exact',
  );

  const oauthDisabled = page.locator('#welcome-oauth-disabled');
  check((await oauthDisabled.count()) === 1, 'OAuth false mode renders the neutral disabled button');
  check(await oauthDisabled.isDisabled(), 'OAuth false mode button is disabled');
  check(
    ((await oauthDisabled.textContent()) || '').trim() === '知乎登录（待绑定赛事 AppID/Key 后自动启用）',
    'OAuth false mode keeps the exact waiting-for-appid label',
  );
  check((await page.locator('#welcome-oauth-slot a').count()) === 0, 'OAuth false mode offers no dead login link');
  const healthDisabled = await page.evaluate(async () => {
    const response = await fetch('/healthz');
    return { status: response.status, body: await response.json() };
  });
  check(
    healthDisabled.status === 200 && healthDisabled.body.oauth_enabled === false,
    '/healthz answers 200 with oauth_enabled=false (never a 500)',
  );
  await screenshot(page, '32-v06-welcome-1440.png');

  await page.click('#welcome-free');
  await page.waitForFunction(() => !document.querySelector('#welcome-dialog[open]'), null, { timeout: 5000 });
  check((await page.locator('#welcome-dialog[open]').count()) === 0, 'free CTA closes the welcome modal');
  await fillClarify(page, '想买扫地机器人，家里有猫，值不值得？');
  check((await page.locator('#clarify-form').count()) === 1, 'home/clarify still works without a key after closing welcome');

  await page.goto(`${base}/?mock=1#/home`, { waitUntil: 'domcontentloaded' });
  await page.waitForSelector('#composer-input', { timeout: 15000 });
  await delay(700);
  check(
    (await page.locator('#welcome-dialog[open]').count()) === 0,
    'welcome does not reappear on reload inside the same session',
  );
  check(await page.locator('#welcome-button').isVisible(), 'topbar welcome/account entry stays visible');
  await page.click('#welcome-button');
  await page.waitForSelector('#welcome-dialog[open]', { timeout: 5000 });
  check((await page.locator('#welcome-dialog[open]').count()) === 1, 'topbar button reopens the welcome modal');
  await screenshot(page, '33-v06-welcome-reopen-1440.png');

  await page.fill('#welcome-key-input', 'sk-mock-welcome-1234567890');
  await page.click('#welcome-key-save');
  await page.waitForFunction(() => !document.querySelector('#welcome-dialog[open]'), null, { timeout: 5000 });
  check(
    (await page.evaluate(() => localStorage.getItem('fzs.deepseekKey'))) === 'sk-mock-welcome-1234567890',
    'welcome saves the DeepSeek key to localStorage',
  );
  check(
    ((await page.locator('#key-button').textContent()) || '').includes('Key 已配置'),
    'saving via welcome updates the topbar key button',
  );
  await page.waitForFunction(
    () => (document.querySelector('#quota-chip') || {}).textContent?.includes('自带 Key'),
    null,
    { timeout: 10000 },
  );
  check((await page.locator('#quota-chip').textContent()).includes('自带 Key'), 'saved key switches the quota chip to 自带 Key');

  await page.click('#welcome-button');
  await page.waitForSelector('#welcome-dialog[open]', { timeout: 5000 });
  check(
    ((await page.locator('#welcome-key-status').textContent()) || '').includes('当前已保存'),
    'reopened welcome shows the saved key state and allows editing',
  );
  check((await page.locator('#welcome-key-input').inputValue()) === '', 'welcome never prefills the key input');
  await page.click('#welcome-free');
  await page.waitForFunction(() => !document.querySelector('#welcome-dialog[open]'), null, { timeout: 5000 });
  await waitForToastsToClear(page);
  check(externalRequests.length === 0, 'welcome flow makes no external network requests');
  await context.close();

  // B. OAuth enabled mode comes from /healthz oauth_enabled=true.
  const oauthContext = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  const oauthPage = await oauthContext.newPage();
  oauthPage.__base = base;
  const oauthExternal = [];
  attachDiagnostics(oauthPage, oauthExternal);
  await oauthPage.goto(`${base}/?mock=1&oauth=1#/home`, { waitUntil: 'domcontentloaded' });
  await oauthPage.waitForSelector('#welcome-dialog[open]', { timeout: 15000 });
  await oauthPage.waitForSelector('#welcome-oauth-login', { timeout: 10000 });
  const oauthLink = oauthPage.locator('#welcome-oauth-login');
  check(((await oauthLink.textContent()) || '').trim() === '使用知乎账号登录', 'OAuth true mode shows the primary login button');
  check((await oauthLink.getAttribute('href')) === '/api/v1/auth/zhihu/login', 'OAuth true mode links to /api/v1/auth/zhihu/login');
  check(!(await oauthLink.isDisabled()), 'OAuth true mode link is usable');
  const healthEnabled = await oauthPage.evaluate(async () => {
    const response = await fetch('/healthz');
    return { status: response.status, body: await response.json() };
  });
  check(
    healthEnabled.status === 200 && healthEnabled.body.oauth_enabled === true,
    '/healthz oauth_enabled=true drives the enabled login slot',
  );
  await screenshot(oauthPage, '34-v06-welcome-oauth-1440.png');
  await oauthPage.click('#welcome-free');
  await oauthPage.waitForFunction(() => !document.querySelector('#welcome-dialog[open]'), null, { timeout: 5000 });
  check(oauthExternal.length === 0, 'OAuth welcome mode makes no external requests before login is clicked');
  await oauthContext.close();

  // C. Mobile layout: the modal fits a 400px viewport.
  const mobileContext = await browser.newContext({
    viewport: { width: 400, height: 844 },
    isMobile: true,
    hasTouch: true,
    deviceScaleFactor: 1,
  });
  const mobilePage = await mobileContext.newPage();
  mobilePage.__base = base;
  const mobileExternal = [];
  attachDiagnostics(mobilePage, mobileExternal);
  await mobilePage.goto(`${base}/?mock=1#/home`, { waitUntil: 'domcontentloaded' });
  await mobilePage.waitForSelector('#welcome-dialog[open]', { timeout: 15000 });
  await assertNoHorizontalOverflow(mobilePage, '400 welcome modal');
  const mobileModal = await mobilePage.evaluate(() => {
    const dialog = document.querySelector('#welcome-dialog');
    const rect = dialog.getBoundingClientRect();
    return { width: rect.width, viewport: window.innerWidth, maxHeight: rect.height, viewportHeight: window.innerHeight };
  });
  check(
    mobileModal.width <= mobileModal.viewport && mobileModal.maxHeight <= mobileModal.viewportHeight + 1,
    `400 welcome modal fits the viewport (${Math.round(mobileModal.width)}×${Math.round(mobileModal.maxHeight)})`,
  );
  await screenshot(mobilePage, '35-v06-welcome-mobile-400.png');
  await mobilePage.click('#welcome-free');
  await mobilePage.waitForFunction(() => !document.querySelector('#welcome-dialog[open]'), null, { timeout: 5000 });
  check(mobileExternal.length === 0, '400 welcome flow makes no external requests');
  await mobileContext.close();
}

/* Old payloads (no search summary / option summaries) still fall back to the
   first accepted regret point with its one [n] chip. */
async function runLegacySummary(browser, base) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  await installBrowserStubs(context);
  const page = await context.newPage();
  page.__base = base;
  const externalRequests = [];
  attachDiagnostics(page, externalRequests);

  await page.goto(`${base}/?mock=1&summary=0#/home`, { waitUntil: 'domcontentloaded' });
  await page.waitForSelector('.pool-card', { timeout: 15000 });
  await fillClarify(page, '想买由利 Yola X5 扫地机器人，家里有猫，值不值得？');
  await submitClarifyAndWaitForSearch(page);
  await assertTopSummary(page, 'legacy payload search', [{ includes: '主刷', cite: 1 }]);
  const legacyPayload = await page.evaluate(() => {
    const raw = sessionStorage.getItem('fzs.mock.server.v1');
    if (!raw) return null;
    const store = JSON.parse(raw);
    const decision = store.decisions[store.decisions.length - 1];
    return {
      summary: decision.payload ? decision.payload.summary : null,
      optionSummaries: decision.payload && Array.isArray(decision.payload.optionRegrets)
        ? decision.payload.optionRegrets.map((option) => option.summary)
        : [],
    };
  });
  check(legacyPayload && legacyPayload.summary === '', 'legacy mock payload really omits the top summary');
  check(
    legacyPayload && legacyPayload.optionSummaries.every((summary) => !summary),
    'legacy mock payload really omits option summaries',
  );
  const legacyChip = page.locator('#top-regret-slot .cite-chip').first();
  check((await legacyChip.count()) === 1, 'legacy fallback keeps exactly one [n] chip');
  await legacyChip.click();
  await page.waitForFunction(
    () => (document.querySelector('#reader-count') || {}).textContent?.trim().startsWith('1 /'),
    null,
    { timeout: 5000 },
  );
  check(true, 'legacy fallback [n] chip still opens the first quote');
  await page.click('#reader-close');
  await page.waitForFunction(() => document.querySelector('#reader')?.getAttribute('aria-hidden') === 'true', null, {
    timeout: 5000,
  });
  await assertNoBannedResultWords(page, 'legacy payload search');
  await assertNoHorizontalOverflow(page, 'legacy payload search');
  await waitForToastsToClear(page);
  await page.evaluate(() => window.scrollTo(0, 0));
  await screenshot(page, '36-v06-legacy-summary-fallback-1440.png');
  check(externalRequests.length === 0, 'legacy payload flow makes no external requests');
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
  console.log('FanZheSou v0.6 mock browser smoke');
  console.log('────────────────────────────');
  console.log('Base: ' + base);
  console.log('Chromium: ' + (executablePath || 'bundled'));

  const only = process.env.FZS_SMOKE_ONLY || '';
  if (!only || only === 'welcome') await runWelcome(browser, base);
  if (!only || only === 'legacy') await runLegacySummary(browser, base);
  if (!only || only === 'desktop') await runDesktop(browser, base);
  if (!only || only === 'compare') await runCompare(browser, base);
  if (!only || only === 'branches') await runBranches(browser, base);
  if (!only || only === 'nonconsumer') await runNonConsumerGuide(browser, base);
  if (!only || only === 'review') await runReviewTitle(browser, base);
  if (!only || only === 'avoided') await runMostlyAvoided(browser, base);
  if (!only || only === 'chatlimit') await runChatLimit(browser, base);
  if (!only || only === 'mobile') await runMobile(browser, base);
  if (!only || only === 'empty') await runEmptyEvidence(browser, base);
  if (!only || only === 'degraded') await runDegradedHome(browser, base);
  if (!only || only === 'quota') await runQuota402(browser, base);
  if (!only || only === 'stop') await runStopAbort(browser, base);

  check(consoleErrors.length === 0, `no console/page errors (${consoleErrors.slice(0, 3).join(' | ') || 'none'})`);

  console.log('');
  console.log(`RESULT: ${passed.length} checks passed`);
  console.log('Screenshots:');
  for (const shot of shots) console.log('  web/_evidence/' + shot);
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

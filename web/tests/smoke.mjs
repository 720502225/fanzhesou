#!/usr/bin/env node
/**
 * FanZheSou v0.4 mock-mode browser smoke test.
 *
 * - Starts a local static server for web/
 * - Uses the locally installed Playwright Chromium / Chrome
 * - Never calls the real backend or zhihu.com
 * - Writes screenshots to web/_evidence/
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
  await context.addInitScript(() => {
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
  });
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

async function assertQuoteCards(page, label) {
  const cards = page.locator('.evidence-card:not(.is-skeleton)');
  const count = await cards.count();
  check(count >= MIN_CARDS && count <= MAX_BUY_CARDS, `${label}: 3–6 evidence cards (${count})`);
  check((await page.locator('.card-summary').count()) === 0, `${label}: no summary paragraphs inside cards`);
  check((await page.locator('.card-foot').count()) === 0, `${label}: cards only carry metadata/title/quote`);

  const quotes = await page.evaluate(() =>
    Array.from(document.querySelectorAll('.evidence-card:not(.is-skeleton) .card-quote')).map((quote) => {
      const style = getComputedStyle(quote);
      return {
        text: (quote.textContent || '').trim(),
        clamp: style.webkitLineClamp,
        borderWidth: style.borderLeftWidth,
        borderStyle: style.borderLeftStyle,
        borderColor: style.borderLeftColor,
        fontFamily: style.fontFamily,
        overflow: style.overflow,
      };
    }),
  );
  check(quotes.length === count, `${label}: every card makes exactly one quote body (${quotes.length}/${count})`);
  check(quotes.every((quote) => quote.text.length >= 8), `${label}: every card has a real quote`);
  check(quotes.every((quote) => quote.clamp === '2'), `${label}: quote clamps to 2 lines`);
  check(
    quotes.every((quote) => quote.borderWidth === '2px' && quote.borderStyle === 'solid'),
    `${label}: quote has the 2px terracotta rule`,
  );
  check(quotes.every((quote) => /serif/i.test(quote.fontFamily)), `${label}: quote uses the warm serif stack`);
  check(quotes.every((quote) => quote.overflow === 'hidden'), `${label}: clamped quote hides overflow`);

  const meta = await page.locator('.card-meta-line').allTextContents();
  check(meta.length === count, `${label}: small metadata line on every card`);
  check(
    meta.every((line) => /知乎真实吐槽|知乎高赞评论|外站反馈/.test(line)),
    `${label}: metadata uses v0.3 source labels`,
  );
  check(meta.some((line) => line.includes('nytimes.com')), `${label}: external card shows its host`);
  check(meta.every((line) => /年/.test(line)), `${label}: metadata carries the year`);

  const titles = await page.locator('.card-title').allTextContents();
  check(titles.length === count, `${label}: every card has a clickable real title`);
  check(titles.every((title) => !REVIEW_WORD_RE.test(title)), `${label}: no review/ad titles`);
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

  check((await page.locator('.stage-item').count()) >= 5, 'search shows all five stage entries');
  check((await page.locator('.stage-item.is-done').count()) >= 4, 'search stages show done states');
  check((await page.locator('.regret-point').count()) >= 3, 'regret points rendered');
  check((await page.locator('.exit-cell').count()) === 3, 'exit cost has exactly 3 columns');
  const exitHints = await page.locator('.exit-hint').allTextContents();
  check(exitHints.every((hint) => !hint.includes('[object')), 'exit-cost hints render DOM badges, not [object HTMLSpanElement]');
  check(exitHints.some((hint) => hint.includes('贴合你的情况')), 'exit-cost hints show the risk badge text');
  await assertQuoteCards(page, '1440 search');
  const desktopTitles = await page.locator('.card-title').allTextContents();
  check(
    desktopTitles.includes('Robot vacuums help, but they are not a hands-off appliance'),
    'external evidence keeps its cleaned real title, not a generic host label',
  );
  check(!desktopTitles.includes('外站用户的原话'), 'external title is never replaced by 外站用户的原话');
  check((await page.locator('.cite-chip').count()) >= 3, 'regret points contain clickable citations');
  check(await page.locator('#stop-search').isHidden(), 'stop button hides after completion');
  await assertNoHorizontalOverflow(page, '1440 search');

  await page.locator('.evidence-card:not(.is-skeleton)').first().scrollIntoViewIfNeeded();
  await page.evaluate(() => window.scrollBy(0, -110));
  await screenshot(page, '03-search-1440.png');

  // Title click opens the split reader, centres and flashes the quote.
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
  check((await page.locator('#reader-title').textContent()).trim().length > 0, 'reader shows an evidence title');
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

  // Text-fragment sidecar: right half, named window, reused, focused, opener kept.
  await page.locator('#reader-sidecar-open').click();
  await page.locator('#reader-sidecar-open').click();
  const sidecarCalls = await page.evaluate(() => window.__sidecarCalls || []);
  check(sidecarCalls.length >= 2, 'sidecar window.open called on each open request');
  check(
    sidecarCalls.slice(-2).every((call) => call.name === 'fanzhesou_zhihu_sidecar'),
    'sidecar reuses the required named window',
  );
  const sidecar = sidecarCalls[sidecarCalls.length - 1];
  check(sidecar.url.startsWith('https://www.zhihu.com/'), 'sidecar opens the validated clean zhihu URL');
  check(
    sidecar.url.indexOf('#') === sidecar.url.indexOf('#:~:text='),
    'sidecar removes any existing fragment before the text fragment',
  );
  check(sidecar.url.includes('#:~:text='), 'sidecar URL carries a text fragment');
  const fragment = decodeURIComponent(sidecar.url.split('#:~:text=')[1] || '');
  const fragmentLength = Array.from(fragment).length;
  check(fragmentLength >= 10 && fragmentLength <= 24, `text fragment snippet is 10–24 chars (${fragmentLength})`);
  check(!/[\s\n\r，。！？、；：,.!?;:"'“”「」（）()]/.test(fragment), 'text fragment has no newline or punctuation');

  // External English quote has no clean 10–24 char punctuation-free clause.
  // The fallback must keep a native slice (punctuation/words intact), never a
  // punctuation-stripped concatenation that does not exist on the page.
  await page.click('#reader-next');
  await page.click('#reader-next');
  await page.locator('#reader-sidecar-open').click();
  const externalCall = await page.evaluate(() => {
    const calls = window.__sidecarCalls || [];
    return calls[calls.length - 1];
  });
  check(externalCall.name === 'fanzhesou_source_sidecar', 'external evidence opens its own named sidecar');
  const externalFragment = decodeURIComponent(String(externalCall.url).split('#:~:text=')[1] || '');
  const externalQuote = (await page.locator('.evidence-card[data-card-n="3"] .card-quote').textContent()).trim();
  check(Array.from(externalFragment).length >= 10 && Array.from(externalFragment).length <= 24, 'external fragment is 10–24 chars');
  check(externalQuote.includes(externalFragment), 'external fragment is a native substring of the real quote');
  check(/[,，\s]/.test(externalFragment), 'external fragment preserves native punctuation/words instead of concatenating');
  check(/width=\d+/.test(sidecar.features) && /height=\d+/.test(sidecar.features), 'sidecar gets explicit size');
  const featuresLeft = Number((sidecar.features.match(/left=(-?\d+)/) || [])[1]);
  const screenHalf = await page.evaluate(() => Math.round(window.screen.availWidth / 2) + (window.screen.availLeft || 0));
  check(Number.isFinite(featuresLeft) && featuresLeft >= screenHalf, 'sidecar is positioned in the right half of screen.avail*');
  check(/top=-?\d+/.test(sidecar.features), 'sidecar gets positioned coordinates');
  check(!/noopener|noreferrer/i.test(sidecar.features), 'sidecar does not cut the opener relationship');
  check((await page.evaluate(() => window.__sidecarFocusCount || 0)) >= 2, 'sidecar window is focused on each open');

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
  check(
    (await page.evaluate(() => {
      const calls = window.__sidecarCalls || [];
      return calls[calls.length - 1].url;
    })).includes('#:~:text='),
    'original-post sidecar also locates the quote by text fragment',
  );
  await page.locator('#reader-close').click();
  await page.waitForFunction(
    () => document.querySelector('#reader')?.getAttribute('aria-hidden') === 'true',
    null,
    { timeout: 5000 },
  );

  const searchNextNote = (await page.locator('.next-step-note').textContent()).trim();
  check(searchNextNote.includes('最多 10 轮'), 'search next-step promises a 10-round free chat, not 3');
  await page.click('#to-future');
  await page.waitForSelector('#chat-input', { timeout: 10000 });
  check((await page.locator('.round-dot').count()) === 0, 'future self no longer locks a 3-round meter');
  check((await page.locator('.round-label').first().textContent()).includes('最多 10 轮'), 'future self shows the 10-round guard');
  const initialChipCount = await page.locator('.suggest-chip').count();
  check(initialChipCount >= 2 && initialChipCount <= 3, `future self shows 2–3 suggested chips (${initialChipCount})`);
  await answerThreeRounds(page);
  check((await page.locator('.chat-msg').count()) >= 6, 'three future-self rounds rendered');
  check((await page.locator('.cite-chip').count()) >= 1, 'future-self replies expose clickable citations');
  check((await page.locator('#future-cta .outcome-panel').count()) === 1, 'persistent close/archive CTA stays in the future chat');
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
  check(Boolean(stickyCta) && stickyCta.top < stickyCta.viewport && stickyCta.bottom > 0, 'future CTA stays in the viewport while reading');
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
  await assertQuoteCards(page, '400 search');
  await assertNoHorizontalOverflow(page, '400 search');
  await page.evaluate(() => window.scrollTo(0, 0));
  await screenshot(page, '09a-mobile-search-top-400.png');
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
  const mobileQuotes = await page.locator('.card-quote').count();
  check(mobileQuotes >= MIN_CARDS && mobileQuotes <= MAX_BUY_CARDS, `400 search keeps 3–6 quote cards (${mobileQuotes})`);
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
  check((await page.locator('.avoided-evidence-card').count()) >= 1, '400 expanded fold shows evidence cards');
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
  check((await page.locator('#to-future').count()) === 0, 'empty evidence does not offer a fake next step');
  const emptyCopy = await page.locator('.empty-state .empty-copy').first().textContent();
  check(emptyCopy.includes('不放卡片') && emptyCopy.includes('不拿摘要凑数'), 'empty state is honest about no fabricated cards');
  const status = await page.locator('#search-status').textContent();
  check(status.includes('0 条') || status.includes('0 条原话'), 'status line reports zero quotes honestly');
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
  check(quotaCopy === '2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用', '402 dialog uses the canonical quota message');
  await screenshot(page, '11-quota-402-1440.png');

  await page.click('#quota-open-key');
  await page.waitForSelector('#key-dialog[open]', { timeout: 5000 });
  await screenshot(page, '12-key-dialog-1440.png');
  await page.fill('#key-input', 'sk-mock-smoke-1234567890');
  await page.click('#key-save');
  await page.waitForFunction(() => (document.querySelector('#quota-chip') || {}).textContent?.includes('BYOK'), null, {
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
  await assertQuoteCards(page, '1440 BYOK search');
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
  await assertNoHorizontalOverflow(page, '1440 stopped/retry');
  check(externalRequests.length === 0, 'stop/retry flow makes no external requests');
  await context.close();
}

async function runCompare(browser, base) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  await installBrowserStubs(context);
  const page = await context.newPage();
  page.__base = base;
  const externalRequests = [];
  attachDiagnostics(page, externalRequests);
  await gotoHome(page);
  await fillClarify(page, '我现在想买一块显卡打游戏，我买A卡还是N卡');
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
  await page.waitForFunction(() => document.querySelectorAll('.regret-group').length === 2, null, { timeout: 10000 });
  const compareCardCount = await page.locator('.evidence-card:not(.is-skeleton)').count();
  check(
    compareCardCount >= MIN_CARDS && compareCardCount <= MAX_COMPARE_CARDS,
    `compare: 3–8 minimum-cover cards (${compareCardCount})`,
  );
  check((await page.locator('.evidence-group').count()) === 2, 'compare: evidence is split into two option groups');
  const evidenceGroupTitles = await page.locator('.evidence-group-title').allTextContents();
  check(
    evidenceGroupTitles.includes('选A卡的证据') && evidenceGroupTitles.includes('选N卡的证据'),
    'compare: evidence cards grouped by 选A卡/选N卡',
  );
  const evidenceGroupOptions = await page.locator('.evidence-group').evaluateAll((nodes) => nodes.map((node) => node.dataset.option));
  check(
    evidenceGroupOptions.includes('A卡') && evidenceGroupOptions.includes('N卡'),
    'compare: evidence groups carry their option label',
  );
  check((await page.locator('.regret-group').count()) === 2, 'compare: regret is split into two option groups');
  const regretGroupTitles = await page.locator('.regret-group-title').allTextContents();
  check(
    regretGroupTitles.includes('选A卡最可能后悔') && regretGroupTitles.includes('选N卡最可能后悔'),
    'compare: regret clearly separates 选A卡最可能后悔 vs 选N卡最可能后悔',
  );
  const compareAxis = (await page.locator('.compare-axis').textContent()).replace(/\s+/g, ' ');
  check(
    compareAxis.includes('选A卡最可能后悔') && compareAxis.includes('vs') && compareAxis.includes('选N卡最可能后悔'),
    'compare: axis states both sides before the groups',
  );
  const hitBadges = await page.locator('.risk-badge-hit').allTextContents();
  check(hitBadges.length >= 2 && hitBadges.every((text) => text.trim() === '贴合你的情况'), 'compare: hit risks say 贴合你的情况');
  const hitRowBackground = await page
    .locator('.regret-point.risk-hit')
    .first()
    .evaluate((element) => getComputedStyle(element).backgroundColor);
  check(
    hitRowBackground !== 'rgba(0, 0, 0, 0)' && hitRowBackground !== 'transparent',
    'compare: hit risk rows carry a warm surface, not just a badge',
  );
  const uncertainBadges = await page.locator('.risk-badge-uncertain').allTextContents();
  check(
    uncertainBadges.length >= 1 && uncertainBadges.every((text) => text.trim() === '需你核对'),
    'compare: uncertain risks say 需你核对',
  );
  const costTitles = await page.locator('.cost-group-title').allTextContents();
  check(
    costTitles.includes('选A卡的反悔代价') && costTitles.includes('选N卡的反悔代价'),
    'compare: each option has its own 反悔代价 panel',
  );
  check((await page.locator('.cost-group').count()) === 2, 'compare: exactly two regret-cost panels');
  check((await page.locator('.exit-cell').count()) === 6, 'compare: six cost columns total');
  const compareSummary = (await page.locator('.risk-summary').first().textContent()).trim();
  check(compareSummary.includes('选 A 卡') && compareSummary.includes('选 N 卡'), 'compare: summary names both options');
  check((await page.locator('.card-title').allTextContents()).every((title) => !/矿卡|二手/.test(title)), 'compare: noise cards excluded');

  const compareFold = page.locator('.avoided-fold').first();
  check((await compareFold.count()) === 1, 'compare: avoided risks are folded');
  check((await compareFold.getAttribute('open')) === null, 'compare: avoided fold starts collapsed');
  const compareFoldText = (await compareFold.locator('summary').textContent()).replace(/\s+/g, ' ');
  check(
    compareFoldText.includes('✓ 按你选的条件，已为你排除 1 个常见坑') && compareFoldText.includes('展开核对'),
    'compare: avoided fold offers the one-line 已为你排除 copy and 展开核对',
  );
  await compareFold.locator('summary').click();
  check((await compareFold.getAttribute('open')) !== null, 'compare: avoided fold expands');
  check((await compareFold.locator('.regret-point').count()) >= 1, 'compare: expanded fold keeps the avoided risk details');
  check((await compareFold.locator('.avoided-evidence-card').count()) >= 1, 'compare: expanded fold carries evidence cards');
  const avoidedBadge = (await compareFold.locator('.risk-badge-avoided').first().textContent()).trim();
  check(avoidedBadge === '按你条件风险较低', 'compare: avoided risk badge stays honest');
  await compareFold.locator('.avoided-evidence-card').first().click();
  await page.waitForSelector('.workbench.is-split', { timeout: 5000 });
  check((await page.locator('#reader-title').textContent()).trim().length > 0, 'compare: avoided-fold evidence card opens the reader');
  await page.click('#reader-close');
  await page.waitForFunction(() => document.querySelector('#reader')?.getAttribute('aria-hidden') === 'true', null, {
    timeout: 5000,
  });
  await assertNoHorizontalOverflow(page, 'compare 1440 search');
  await page.locator('.evidence-group').first().scrollIntoViewIfNeeded();
  await screenshot(page, '20-compare-search-1440.png');
  await page.locator('.regret-group').first().scrollIntoViewIfNeeded();
  await screenshot(page, '20b-compare-regret-1440.png');
  await page.click('#to-future');
  await page.waitForSelector('#chat-input', { timeout: 10000 });
  check((await page.locator('.round-label').first().textContent()).includes('最多 10 轮'), 'compare: future chat is free-form with a 10-round guard');
  const compareBeforeChips = await page.locator('.suggest-chip').allTextContents();
  check(
    compareBeforeChips.length >= 2 && compareBeforeChips.length <= 3,
    `compare: 2–3 evidence-derived chips before the correction (${compareBeforeChips.length})`,
  );
  await page.fill('#chat-input', '电源查过了，850W够用，别再说电源');
  await page.click('#chat-send');
  await page.waitForFunction(() => document.querySelectorAll('.assistant-meta').length >= 1, null, { timeout: 20000 });
  const compareReply = (await page.locator('.assistant-body').last().textContent()).replace(/\s+/g, ' ');
  check(
    compareReply.includes('电源') && /(记下了|不再)/.test(compareReply),
    'compare: model reply visibly acknowledges the user correction',
  );
  check(!compareReply.includes('你刚说愿意每周刷基站'), 'compare: correction is not answered with the old fixed template');
  check(!compareReply.includes('猫毛'), 'compare: GPU chat does not fall back to vacuum copy');
  const compareAfterChips = await page.locator('.suggest-chip').allTextContents();
  check(
    compareAfterChips.length >= 2 && compareAfterChips.length <= 3,
    `compare: 2–3 dynamic chips after the correction (${compareAfterChips.length})`,
  );
  check(
    compareAfterChips.join('|') !== compareBeforeChips.join('|'),
    'compare: suggestions change with the turn instead of a fixed template',
  );
  check((await page.locator('#future-cta .outcome-panel').count()) === 1, 'compare: persistent 劝退/决定冲 CTA remains');
  check((await page.locator('.chat-log').textContent()).indexOf('微软小冰') === -1, 'compare: no 微软小冰 copy');
  await screenshot(page, '21-compare-future-1440.png');
  check(externalRequests.length === 0, 'compare flow makes no external requests');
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
    !(await page.locator('main').textContent()).includes('深度体验报告'),
    'raw 深度体验报告 headline never reaches the rendered page',
  );
  const externalTitle = (await page.locator('.evidence-card[data-card-n="3"] .card-title').textContent()).trim();
  check(
    externalTitle === 'Robot vacuums help, but they are not a hands-off appliance',
    'real external title stays the cleaned real title',
  );
  check(!(await page.locator('main').textContent()).includes('外站用户的原话'), 'no 外站用户的原话 fallback rendered');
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
  const summary = (await page.locator('.risk-summary').first().textContent()).replace(/\s+/g, ' ').trim();
  check(summary.includes('已排除 3 个') && summary.includes('不硬劝你买'), 'mostly-avoided summary honestly says most pitfalls were excluded');
  check(!/(建议谨慎购买|别急着下单|风险不小)/.test(summary), 'mostly-avoided summary does not repeat the hard-sell line');
  check((await page.locator('.risk-summary-source').count()) === 0, 'hard-sell model summary is suppressed rather than stacked');
  check((await page.locator('.regret-panel > .regret-point').count()) === 1, 'only the one matching risk stays unfolded');
  const fold = page.locator('.avoided-fold').first();
  check((await fold.count()) === 1, 'mostly-avoided search renders the avoided fold');
  check((await fold.getAttribute('open')) === null, 'mostly-avoided fold starts collapsed');
  const foldText = (await fold.locator('summary').textContent()).replace(/\s+/g, ' ');
  check(foldText.includes('已为你排除 3 个常见坑'), 'fold summary states the exact excluded count');
  await fold.locator('summary').click();
  check((await fold.getAttribute('open')) !== null, 'mostly-avoided fold expands');
  check((await fold.locator('.regret-point').count()) === 3, 'expanded fold lists all three avoided risks');
  check((await fold.locator('.avoided-evidence-card').count()) >= 3, 'expanded fold keeps clickable evidence cards');
  await assertNoHorizontalOverflow(page, 'mostly-avoided 1440 search');
  await fold.scrollIntoViewIfNeeded();
  await waitForToastsToClear(page);
  await screenshot(page, '24-mostly-avoided-1440.png');
  check(externalRequests.length === 0, 'mostly-avoided flow makes no external requests');
  await context.close();
}

async function waitForAssistantCount(page, count) {
  await page.waitForFunction((expected) => document.querySelectorAll('.assistant-meta').length >= expected, count, {
    timeout: 20000,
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
  await page.click('#to-future');
  await page.waitForSelector('#chat-input', { timeout: 10000 });
  check((await page.locator('.round-label').first().textContent()).includes('第 1 轮'), '10-round chat starts at round 1');
  const firstChips = await page.locator('.suggest-chip').allTextContents();
  check(firstChips.length >= 2 && firstChips.length <= 3, `chat starts with 2–3 suggestions (${firstChips.length})`);

  await page.fill('#chat-input', '基站我每周刷，拖布有三块轮换，这两个坑别再重复了。');
  await page.click('#chat-send');
  await waitForAssistantCount(page, 1);
  const correctionReply = (await page.locator('.assistant-body').last().textContent()).replace(/\s+/g, ' ');
  check(
    correctionReply.includes('基站清洗') && /记下了/.test(correctionReply),
    'model visibly acknowledges the 基站 correction',
  );
  check(!correctionReply.includes('你刚说愿意每周刷基站'), 'correction reply is not the old fixed template');
  const correctionChips = await page.locator('.suggest-chip').allTextContents();
  check(correctionChips.length >= 2 && correctionChips.length <= 3, `post-correction suggestions stay 2–3 (${correctionChips.length})`);
  check(correctionChips.join('|') !== firstChips.join('|'), 'suggestions change after the user correction');

  for (let round = 2; round <= 10; round += 1) {
    await page.fill('#chat-input', `继续，第 ${round} 轮说说还没核对过的地方。`);
    await page.click('#chat-send');
    await waitForAssistantCount(page, round);
    if (round === 4) {
      check((await page.locator('.round-label').first().textContent()).includes('最多 10 轮'), 'chat continues freely past round 3');
      check(!(await page.locator('#chat-input').isDisabled()), 'round 4 input is still enabled (no 3-round lock)');
      const midChips = await page.locator('.suggest-chip').count();
      check(midChips >= 2 && midChips <= 3, `round 4 suggestions stay 2–3 (${midChips})`);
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
  await page.locator('.chat-msg').last().scrollIntoViewIfNeeded();
  await page.evaluate(() => window.scrollBy(0, 150));
  await waitForToastsToClear(page);
  await screenshot(page, '25-chat-10-round-1440.png');
  check((await page.locator('.chat-msg').count()) >= 20, 'ten rounds of messages are rendered');
  check(externalRequests.length === 0, '10-round chat flow makes no external requests');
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
  console.log('FanZheSou v0.4 mock browser smoke');
  console.log('────────────────────────────');
  console.log('Base: ' + base);
  console.log('Chromium: ' + (executablePath || 'bundled'));

  const only = process.env.FZS_SMOKE_ONLY || '';
  if (!only || only === 'desktop') await runDesktop(browser, base);
  if (!only || only === 'compare') await runCompare(browser, base);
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

#!/usr/bin/env node
// FanZheSou v0.6 browser acceptance — MOCK ONLY.
//
// Serves the real web/ directory read-only from qa/lib/browser.mjs and drives
// Chrome through Playwright. `?mock=1` makes web/mock.js answer every data API
// inside the browser, so this run starts NO backend and makes ZERO Zhihu/DeepSeek
// calls. The runner also fails if any real /api/v1 HTTP request, cross-origin
// resource or external request is observed.
//
// v0.6 coverage:
//   1. first-visit welcome modal: exactly once per browser session, topbar
//      reopen, Escape/backdrop/guest-CTA mark seen, reload vs new context,
//      optional OAuth A-section (disabled exact copy / real login link),
//      local-only DeepSeek key save (masked on reopen), exact guest CTA copy,
//      and a no-key clarify/search after the guest CTA, 400px fit;
//   2. top summary cards: backend synthesis for buy and one per compare option,
//      never a quote / first card / v0.5 template, banned words gone;
//   3. candidate order Answer > Article/专栏 > zhihu_comment (QA fixture because
//      web/mock.js has no Zhihu article seed) and the rescued comment card has
//      no 赞同 chip while the reader says 赞同 未提供;
//   4. v0.6 reader sidecar text fragments: native (never fabricated) slices,
//      punctuation kept when no clean clause exists, percent-encoded hyphen,
//      newline/emoji/lone-surrogate degradation, one reused named window,
//      centered smooth scroll + twice-blinked mark, 400px fit;
//   5. v0.6 non-consumer (career/academic) decisions: result chrome stays
//      知乎用户的后悔点 and the opening guide is the 这条路 variant (never 想买),
//      including the plan.category=career path;
//   6. v0.5 regressions: desktop search, compare, branch tabs + reload isolation,
//      400px result, quota 402 + BYOK retry, stop/retry, reader — plus clean
//      console/page/network diagnostics and zero cross-origin performance
//      resources on every page.
//
// Usage: node qa/v06/browser/browser-v06.mjs
// Evidence: qa/v06/browser/evidence/ (screenshots + results-browser-v06.json)

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { startStaticServer, collectDiagnostics, assertCleanDiagnostics } from '../../lib/browser.mjs';
import { launchQaBrowser, installV03Init } from '../../v03/lib/page.mjs';
import { Suite, WEB_DIR, relPath } from '../../v05/lib/common.mjs';
import {
  answerClarify,
  backToResult,
  checkChatAfterReload,
  checkChatBranches,
  clickBranch,
  openChat,
  payloadFromDecision,
  searchCase,
  waitForResult,
} from '../../v05/lib/ui.mjs';
import {
  branchTabs,
  cardsSnapshot,
  overflowOk,
  overflowSnapshot,
  topCardsSnapshot,
} from '../../v05/lib/dom.mjs';
import { runeLen } from '../../v05/lib/contract.mjs';

const HERE = path.dirname(fileURLToPath(import.meta.url));
const EVIDENCE_DIR = path.join(HERE, 'evidence');
fs.mkdirSync(EVIDENCE_DIR, { recursive: true });

const WELCOME_SEEN_KEY = 'fzs.welcome.seen.v1';
const WELCOME_DISABLED_COPY = '知乎登录（待绑定赛事 AppID/Key 后自动启用）';
const WELCOME_SAVE_COPY = '保存 Key（不占免费次数）';
const DISCLOSURE_COPY = '匿名与登录用户的知乎检索都由站方额度支持；BYOK 只替换 DeepSeek Key。';
const WELCOME_CTA_COPY = '暂不配置，先免费体验 2 次 →';
const WELCOME_MASK_PLACEHOLDER = 'sk-...';
const FAKE_KEY = 'sk-mock-v06-welcome-1234567890';
const BUY_TEXT = '预算 4000，租房养猫，想买一台带基站的扫地机器人，值不值得？';
const GPU_TEXT = '我现在想买一块显卡打游戏，我买A卡还是N卡';
const CAREER_TEXT = '30 岁想辞职读研，值不值得？';
const CAREER_GUIDE = '说说你为什么想选这条路，或者觉得自己能避开哪个坑？';
const BUY_CONSUMER_GUIDE = '说说你为什么想买它，或者觉得自己能避开哪个坑？';
const COMPARE_GUIDE = (label) => `说说你为什么倾向选「${label}」，或者觉得自己能避开它的坑？`;
const BANNED_RESULT_WORDS = ['使用代价', '反悔代价', '退出成本', '证据'];
const OLD_SUMMARY_TEMPLATE = /选[^。；\n]{0,24}最可能后悔\s*[：:]/;
const EXACT_V05_TEMPLATE = '选A卡最可能后悔：使用代价';

const suite = new Suite('browser-v06', {
  mode: 'zero-billable',
  base: 'web/?mock=1 (client-side mock, no backend process)',
  billable_calls: 0,
  browser: 'Chrome for Testing via playwright-core',
});

// ---------------------------------------------------------------------------
// Small helpers (paths, screenshots, diagnostics)
// ---------------------------------------------------------------------------

function mockUrl(base, params = {}, hash = '#/home') {
  const url = new URL(base);
  url.searchParams.set('mock', '1');
  for (const [key, value] of Object.entries(params)) url.searchParams.set(key, String(value));
  url.hash = hash;
  return url.href;
}

async function shot(page, name, note) {
  const file = path.join(EVIDENCE_DIR, name);
  await page.screenshot({ path: file, animations: 'disabled' });
  suite.addArtifact(file, note || null);
  console.log(`SHOT  ${relPath(file)}`);
  return file;
}

async function safeShot(page, name, note) {
  if (!page || page.isClosed()) return null;
  try {
    return await shot(page, name, note);
  } catch {
    return null;
  }
}

function messageOf(error) {
  return String((error && error.message) || error).slice(0, 500);
}

function isSameOrigin(url) {
  try {
    const host = new URL(url).hostname;
    return host === '127.0.0.1' || host === 'localhost';
  } catch {
    return true;
  }
}

async function newSession(runtime, options = {}) {
  const {
    width = 1440,
    height = 900,
    mobile = false,
    welcomeSeen = true,
    locale = 'zh-CN',
  } = options;
  const context = await runtime.browser.newContext({
    viewport: { width, height },
    deviceScaleFactor: 1,
    locale,
    ...(mobile ? { isMobile: true, hasTouch: true } : {}),
  });
  await installV03Init(context);
  if (welcomeSeen) {
    await context.addInitScript((key) => {
      try {
        sessionStorage.setItem(key, '1');
      } catch {
        /* storage unavailable */
      }
    }, WELCOME_SEEN_KEY);
  }
  const page = await context.newPage();
  const diag = collectDiagnostics(page);
  const audit = { requests: [], apiRequests: [] };
  page.on('request', (request) => {
    try {
      const url = request.url();
      audit.requests.push(url);
      if (url.includes('/api/v1/')) audit.apiRequests.push(`${request.method()} ${url}`);
    } catch {
      /* ignore */
    }
  });
  return { context, page, diag, audit };
}

async function perfAudit(page) {
  return page.evaluate(() => {
    const entries = performance.getEntriesByType('resource').map((entry) => entry.name);
    const http = entries.filter((name) => /^https?:/i.test(name));
    const cross = http.filter((name) => {
      try {
        return new URL(name).origin !== location.origin;
      } catch {
        return true;
      }
    });
    return { total: entries.length, http, cross };
  });
}

async function verifyClean(tag, page, diag, audit) {
  assertCleanDiagnostics(diag, suite, tag);
  suite.check(
    audit.apiRequests.length === 0,
    `${tag}: zero real /api/v1 HTTP requests (mock answers inside the browser)`,
    audit.apiRequests.slice(0, 3).join(' | '),
  );
  const externalRequests = audit.requests.filter(
    (url) => /^https?:/i.test(url) && !isSameOrigin(url),
  );
  suite.check(externalRequests.length === 0, `${tag}: all HTTP requests stay on 127.0.0.1`, externalRequests.slice(0, 3).join(' | '));
  const perf = await perfAudit(page);
  suite.check(perf.cross.length === 0, `${tag}: performance has zero cross-origin resources`, perf.cross.slice(0, 3).join(' | '));
  suite.check(perf.http.length >= 3, `${tag}: same-origin assets are visible in performance`, `${perf.http.length} http resources`);
}

async function seen(page) {
  return page.evaluate((key) => sessionStorage.getItem(key), WELCOME_SEEN_KEY);
}

/* dialog.close() removes [open] synchronously but dispatches the `close` event
   in a later task. Waiting for the marker keeps the three close-path assertions
   deterministic instead of racing that task. */
async function waitSeen(page, timeout = 3000) {
  await page
    .waitForFunction((key) => sessionStorage.getItem(key) === '1', WELCOME_SEEN_KEY, { timeout })
    .catch(() => {});
  return seen(page);
}

async function clearSeen(page) {
  await page.evaluate((key) => sessionStorage.removeItem(key), WELCOME_SEEN_KEY);
}

async function waitDialogOpen(page, selector = '#welcome-dialog[open]') {
  await page.waitForSelector(selector, { timeout: 10000 });
}

async function waitDialogClosed(page, selector = '#welcome-dialog') {
  await page.waitForFunction((sel) => !document.querySelector(`${sel}[open]`), selector, { timeout: 8000 });
}

async function readState(page) {
  return page.evaluate(() => {
    const raw = sessionStorage.getItem('fzs.state.v1');
    if (!raw) return null;
    try {
      return JSON.parse(raw);
    } catch {
      return null;
    }
  });
}

function latestDecision(state) {
  if (!state || !state.decisions) return null;
  return (
    Object.values(state.decisions)
      .sort((a, b) => String(b.createdAt).localeCompare(String(a.createdAt)))[0] || null
  );
}

async function topCards(page) {
  return topCardsSnapshot(page);
}

async function quoteTexts(page) {
  const cards = await cardsSnapshot(page);
  return cards.map((card) => card.quote);
}

async function bodyText(page) {
  return page.evaluate(() => String(document.body.innerText || ''));
}

/* Whitespace-insensitive text used to compare a sourced quote with the DOM. */
function compact(value) {
  return String(value === undefined || value === null ? '' : value).replace(/\s+/g, '');
}

/* The app collapses whitespace before choosing a fragment, so the assertions
   compare against the same native shape. */
function nativeQuoteText(value) {
  return String(value === undefined || value === null ? '' : value).replace(/\s+/g, ' ').trim();
}

const TEXT_FRAGMENT_PREFIX = '#:~:text=';

/* Decode a captured sidecar URL into the raw directive value Chromium would
   match (URL.hash keeps its percent-encoding, so decode it ourselves). */
function fragmentOf(url) {
  const parsed = new URL(url);
  const hash = parsed.hash || '';
  const hasFragment = hash.startsWith(TEXT_FRAGMENT_PREFIX);
  const encoded = hasFragment ? hash.slice(TEXT_FRAGMENT_PREFIX.length) : '';
  let decoded = '';
  if (hasFragment) {
    try {
      decoded = decodeURIComponent(encoded);
    } catch {
      decoded = '';
    }
  }
  return { parsed, hash, hasFragment, encoded, decoded };
}

/* Last captured window.open() call from the QA sidecar stub (installV03Init). */
async function lastSidecarCall(page) {
  return page.evaluate(() => {
    const calls = window.__fzsSidecarCalls || [];
    return calls.length ? calls[calls.length - 1] : null;
  });
}

async function sidecarCallCount(page) {
  return page.evaluate(() => (window.__fzsSidecarCalls || []).length);
}

async function commentCardSource(page, n) {
  return page
    .locator(`.evidence-card[data-card-n="${n}"] .card-source`)
    .textContent()
    .then((text) => String(text || '').replace(/\s+/g, ' ').trim());
}

async function openCardReader(page, n) {
  await page.locator(`.evidence-card[data-card-n="${n}"] .card-title`).click();
  await page.waitForFunction(
    (expected) => {
      const count = String(document.querySelector('#reader-count')?.textContent || '').trim();
      const reader = document.querySelector('#reader');
      return count.startsWith(`${expected} /`) && reader && reader.getAttribute('aria-hidden') === 'false';
    },
    n,
    { timeout: 10000 },
  );
  await page.waitForTimeout(250);
}

async function closeReader(page) {
  const close = page.locator('#reader-close');
  if (await close.count()) await close.click();
  await page
    .waitForFunction(() => document.querySelector('#reader')?.getAttribute('aria-hidden') === 'true', null, { timeout: 8000 })
    .catch(() => {});
  await page.waitForTimeout(150);
}

async function readerVotes(page) {
  return page.evaluate(() => {
    const rows = [...document.querySelectorAll('#reader-body .reader-meta-grid > div')];
    const row = rows.find((item) => String(item.querySelector('dt')?.textContent || '').trim() === '赞同');
    return {
      votes: row ? String(row.querySelector('dd')?.textContent || '').trim() : null,
      body: String(document.querySelector('#reader-body')?.innerText || ''),
      title: String(document.querySelector('#reader-title')?.textContent || '').trim(),
      count: String(document.querySelector('#reader-count')?.textContent || '').trim(),
    };
  });
}

function assertSummarySafety(tag, summary, quotes, label) {
  const text = String(summary || '').trim();
  suite.check(text.length > 0, `${tag}: ${label} summary is non-empty`, label);
  suite.check(runeLen(text) >= 6, `${tag}: ${label} summary has real substance (>=6 runes)`, `${runeLen(text)}`);
  suite.check(runeLen(text) <= 130, `${tag}: ${label} summary stays one concise synthesis (<=130 runes)`, `${runeLen(text)}`);
  suite.check(
    !BANNED_RESULT_WORDS.some((word) => text.includes(word)),
    `${tag}: ${label} summary never uses banned v0.5 cost words`,
    BANNED_RESULT_WORDS.filter((word) => text.includes(word)).join(','),
  );
  suite.check(
    quotes.every((quote) => quote !== text && !quote.includes(text) && !text.includes(quote)),
    `${tag}: ${label} summary is not equal to or a substring of any quote card`,
    quotes.slice(0, 2).map((quote) => quote.slice(0, 26)).join(' | '),
  );
  suite.check(
    quotes.length === 0 || text !== quotes[0],
    `${tag}: ${label} summary is not the first quote card`,
    text.slice(0, 40),
  );
  suite.check(
    !OLD_SUMMARY_TEMPLATE.test(text),
    `${tag}: ${label} summary is not the v0.5 选X最可能后悔： template`,
    text.slice(0, 60),
  );
}

function assertNoBannedWords(tag, text) {
  const hits = BANNED_RESULT_WORDS.filter((word) => String(text).includes(word));
  suite.check(hits.length === 0, `${tag}: result page renders no 使用代价/反悔代价/退出成本/证据`, hits.join(','));
  suite.check(
    !String(text).includes(EXACT_V05_TEMPLATE),
    `${tag}: exact v0.5 template ${EXACT_V05_TEMPLATE} is gone`,
    '',
  );
  suite.check(
    !OLD_SUMMARY_TEMPLATE.test(String(text)),
    `${tag}: no 选…最可能后悔： template text on the result page`,
    '',
  );
}

async function clarifyAndSubmit(page, text) {
  await page.fill('#composer-input', text);
  await page.click('#composer-submit');
  await page.waitForSelector('.clarify-q', { timeout: 20000 });
  const count = await page.locator('.clarify-q').count();
  for (let index = 0; index < count; index += 1) {
    const chip = page.locator('.clarify-q').nth(index).locator('.chip').first();
    if (await chip.count()) await chip.click();
  }
  await page.click('#clarify-submit');
  return count;
}

// ---------------------------------------------------------------------------
// 1. Welcome modal — first visit, close paths, key save, reload/new context
// ---------------------------------------------------------------------------

async function runWelcomeDesktop(runtime, base) {
  const tag = 'welcome-1440';
  let session = null;
  try {
    session = await newSession(runtime, { welcomeSeen: false });
    const { page, diag, audit } = session;

    await page.goto(mockUrl(base, { oauth: '0' }, '#/home'), { waitUntil: 'domcontentloaded', timeout: 20000 });
    await page.waitForSelector('#welcome-dialog[open]', { timeout: 15000 });
    await page.waitForSelector('#welcome-oauth-disabled', { timeout: 10000 });

    suite.check((await seen(page)) === '1', `${tag}: first visit marks the browser session seen`, 'fzs.welcome.seen.v1=1');

    const modal = await page.evaluate(() => {
      const dialog = document.querySelector('#welcome-dialog');
      const rect = dialog.getBoundingClientRect();
      const style = getComputedStyle(dialog);
      return {
        visible: rect.width > 0 && rect.height > 0,
        background: style.backgroundColor,
        borderWidth: style.borderWidth,
        borderColor: style.borderColor,
        centerX: rect.left + rect.width / 2,
        centerY: rect.top + rect.height / 2,
        viewportWidth: window.innerWidth,
        viewportHeight: window.innerHeight,
        sections: dialog.querySelectorAll('.welcome-section').length,
        title: String(document.querySelector('#welcome-title')?.textContent || '').trim(),
      };
    });
    suite.check(modal.visible, `${tag}: welcome modal is visible on first load`, '');
    suite.check(modal.background === 'rgb(255, 255, 255)', `${tag}: welcome dialog uses warm-paper white`, modal.background);
    suite.check(
      modal.borderWidth === '1px' && modal.borderColor === 'rgb(222, 220, 209)',
      `${tag}: welcome dialog keeps the 1px #DEDCD1 border`,
      `${modal.borderWidth} ${modal.borderColor}`,
    );
    suite.check(
      Math.abs(modal.centerX - modal.viewportWidth / 2) <= 2 && Math.abs(modal.centerY - modal.viewportHeight / 2) <= 2,
      `${tag}: welcome modal is centered`,
      `${Math.round(modal.centerX)}x${Math.round(modal.centerY)}`,
    );
    suite.check(modal.sections === 2, `${tag}: welcome modal has section A (OAuth) and B (DeepSeek Key)`, `${modal.sections}`);
    suite.check(modal.title === '先看后悔，再做决定', `${tag}: welcome title copy is exact`, modal.title);
    const welcomeOverflow = await overflowSnapshot(page);
    suite.check(overflowOk(welcomeOverflow), `${tag}: welcome page has no horizontal overflow at 1440`, JSON.stringify(welcomeOverflow));

    // A. OAuth disabled: exact disabled button, no dead login link.
    const oauthButton = page.locator('#welcome-oauth-disabled');
    suite.check((await oauthButton.count()) === 1, `${tag}: OAuth disabled state renders one neutral button`, '');
    suite.check(await oauthButton.isDisabled(), `${tag}: OAuth disabled button is really disabled`, '');
    suite.check(
      ((await oauthButton.textContent()) || '').trim() === WELCOME_DISABLED_COPY,
      `${tag}: disabled OAuth label is exact`,
      ((await oauthButton.textContent()) || '').trim(),
    );
    suite.check((await page.locator('#welcome-oauth-slot a').count()) === 0, `${tag}: OAuth disabled state offers no dead login link`, '');
    const healthDisabled = await page.evaluate(async () => {
      const response = await fetch('/healthz');
      return { status: response.status, body: await response.json() };
    });
    suite.check(
      healthDisabled.status === 200 && healthDisabled.body.oauth_enabled === false,
      `${tag}: /healthz answers 200 with oauth_enabled=false`,
      `${healthDisabled.status}/${healthDisabled.body.oauth_enabled}`,
    );

    // B. Key section copy and local-only contract.
    suite.check((await page.locator('#welcome-key-input').getAttribute('type')) === 'password', `${tag}: welcome key input is a password field`, '');
    suite.check(
      (await page.locator('#welcome-key-input').getAttribute('placeholder')) === WELCOME_MASK_PLACEHOLDER,
      `${tag}: welcome key placeholder is ${WELCOME_MASK_PLACEHOLDER}`,
      '',
    );
    suite.check(
      ((await page.locator('#welcome-key-save').textContent()) || '').trim() === WELCOME_SAVE_COPY,
      `${tag}: save-key copy is exact`,
      ((await page.locator('#welcome-key-save').textContent()) || '').trim(),
    );
    const disclosure = await page.evaluate(() => ({
      welcome: String(document.querySelector('#welcome-dialog')?.textContent || ''),
      key: String(document.querySelector('#key-dialog')?.textContent || ''),
    }));
    suite.check(
      disclosure.welcome.includes(DISCLOSURE_COPY) && disclosure.key.includes(DISCLOSURE_COPY),
      `${tag}: welcome and key dialogs disclose the zhihu quota scope`,
      '',
    );
    suite.check(
      ((await page.locator('#welcome-free').textContent()) || '').trim() === WELCOME_CTA_COPY,
      `${tag}: guest CTA copy is exact`,
      ((await page.locator('#welcome-free').textContent()) || '').trim(),
    );
    await shot(page, 'welcome-first-visit-1440.png', 'v0.6 first-visit welcome, OAuth disabled, 1440');

    // Every close path marks the session seen again (marker cleared on purpose).
    await clearSeen(page);
    await page.keyboard.press('Escape');
    await waitDialogClosed(page);
    suite.check((await waitSeen(page)) === '1', `${tag}: Escape marks the session seen`, '');

    await page.click('#welcome-button');
    await waitDialogOpen(page);
    suite.check((await page.locator('#welcome-dialog[open]').count()) === 1, `${tag}: topbar button reopens the welcome modal`, '');
    await clearSeen(page);
    await page.mouse.click(1200, 850);
    await waitDialogClosed(page);
    suite.check((await waitSeen(page)) === '1', `${tag}: backdrop click marks the session seen`, '');

    await page.click('#welcome-button');
    await waitDialogOpen(page);
    await shot(page, 'welcome-reopen-1440.png', 'v0.6 welcome reopened from topbar, 1440');
    await clearSeen(page);
    await page.click('#welcome-free');
    await waitDialogClosed(page);
    suite.check((await waitSeen(page)) === '1', `${tag}: guest CTA marks the session seen`, '');

    // No key: the guest CTA still allows a full clarify -> search flow.
    suite.check(
      (await page.evaluate(() => localStorage.getItem('fzs.deepseekKey'))) === null,
      `${tag}: no DeepSeek key is stored before the guest flow`,
      '',
    );
    await page.fill('#composer-input', BUY_TEXT);
    await page.click('#composer-submit');
    await page.waitForSelector('.clarify-q', { timeout: 20000 });
    suite.check((await page.locator('.clarify-q').count()) >= 2, `${tag}: guest CTA still opens the clarify form`, '');
    await answerClarify(page);
    await waitForResult(page);
    suite.check((await page.locator('.top-regret-card').count()) === 1, `${tag}: no-key guest search completes with a top summary`, '');
    await page.waitForFunction(() => (document.querySelector('#quota-chip') || {}).textContent?.includes('1/2'), null, {
      timeout: 10000,
    });
    suite.check(
      ((await page.locator('#quota-chip').textContent()) || '').includes('免费 1/2'),
      `${tag}: no-key guest search consumes one free quota`,
      ((await page.locator('#quota-chip').textContent()) || '').trim(),
    );

    // Reload in the same context: no welcome again.
    await page.goto(mockUrl(base, { oauth: '0' }, '#/home'), { waitUntil: 'domcontentloaded', timeout: 20000 });
    await page.waitForSelector('#composer-input', { timeout: 15000 });
    await page.waitForTimeout(900);
    suite.check(
      (await page.locator('#welcome-dialog[open]').count()) === 0,
      `${tag}: reload in the same context does not reopen the welcome`,
      '',
    );
    suite.check(await page.locator('#welcome-button').isVisible(), `${tag}: topbar welcome/account entry stays visible`, '');

    // Reopen, then save a fake key entirely into localStorage.
    await page.click('#welcome-button');
    await waitDialogOpen(page);
    suite.check((await page.locator('#welcome-key-input').inputValue()) === '', `${tag}: reopened key input is never prefilled`, '');
    suite.check(
      ((await page.locator('#welcome-key-status').textContent()) || '').trim() === '',
      `${tag}: no saved-key status before configuring`,
      '',
    );
    const apiBefore = audit.apiRequests.length;
    const netBefore = audit.requests.length;
    await page.fill('#welcome-key-input', FAKE_KEY);
    await page.click('#welcome-key-save');
    await waitDialogClosed(page);
    suite.check(
      (await page.evaluate(() => localStorage.getItem('fzs.deepseekKey'))) === FAKE_KEY,
      `${tag}: save stores the key in localStorage`,
      'fzs.deepseekKey',
    );
    suite.check(
      ((await page.locator('#key-button').textContent()) || '').trim() === 'Key 已配置',
      `${tag}: topbar key button flips to configured`,
      ((await page.locator('#key-button').textContent()) || '').trim(),
    );
    await page.waitForFunction(() => (document.querySelector('#quota-chip') || {}).textContent?.includes('自带 Key'), null, {
      timeout: 10000,
    });
    suite.check(
      ((await page.locator('#quota-chip').textContent()) || '').includes('自带 Key'),
      `${tag}: quota chip flips to 自带 Key after saving the key`,
      ((await page.locator('#quota-chip').textContent()) || '').trim(),
    );
    suite.check(
      audit.apiRequests.length === apiBefore && audit.requests.length === netBefore,
      `${tag}: saving the key makes no HTTP request at all (localStorage only)`,
      `${audit.requests.length - netBefore} request(s)`,
    );
    const requestLog = await page.evaluate(() =>
      (window.__FZS_MOCK__?.requestLog || []).map((entry) => ({
        path: entry.path,
        hasKeyHeader: entry.hasKeyHeader,
        keyInBody: entry.keyInBody,
        keyInUrl: entry.keyInUrl,
      })),
    );
    suite.check(
      requestLog.every((entry) => !entry.keyInBody && !entry.keyInUrl),
      `${tag}: the mock request log never carries the key in a body or URL`,
      requestLog.filter((entry) => entry.keyInBody || entry.keyInUrl).length,
    );
    suite.check(
      !JSON.stringify(requestLog).includes(FAKE_KEY),
      `${tag}: the raw key never appears in the request log`,
      '',
    );

    await page.click('#welcome-button');
    await waitDialogOpen(page);
    const keyStatus = ((await page.locator('#welcome-key-status').textContent()) || '').trim();
    suite.check(keyStatus.includes('当前已保存'), `${tag}: reopened modal reports the saved key`, keyStatus);
    suite.check(keyStatus.includes('sk-…7890'), `${tag}: reopened modal shows a masked key`, keyStatus);
    suite.check(!keyStatus.includes(FAKE_KEY), `${tag}: reopened modal never shows the raw key`, '');
    suite.check((await page.locator('#welcome-key-input').inputValue()) === '', `${tag}: reopened input stays empty (never prefilled)`, '');
    const dialogText = await page.evaluate(() => String(document.querySelector('#welcome-dialog')?.textContent || ''));
    suite.check(!dialogText.includes(FAKE_KEY), `${tag}: raw key never appears anywhere in the dialog DOM`, '');
    suite.check(
      !(await bodyText(page)).includes(FAKE_KEY),
      `${tag}: raw key never appears in the page text`,
      '',
    );
    await shot(page, 'welcome-reopen-configured-1440.png', 'v0.6 welcome reopened after key save (masked), 1440');
    await page.click('#welcome-free');
    await waitDialogClosed(page);

    await verifyClean(tag, page, diag, audit);
  } catch (error) {
    suite.fail(`${tag}: flow completed`, messageOf(error));
    await safeShot(session?.page, 'welcome-1440-error.png', 'welcome 1440 error');
  } finally {
    if (session) await session.context.close().catch(() => {});
  }
}

async function runWelcomeMobile(runtime, base) {
  const tag = 'welcome-400';
  let session = null;
  try {
    session = await newSession(runtime, { width: 400, height: 844, mobile: true, welcomeSeen: false });
    const { page, diag, audit } = session;
    await page.goto(mockUrl(base, { oauth: '0' }, '#/home'), { waitUntil: 'domcontentloaded', timeout: 20000 });
    await page.waitForSelector('#welcome-dialog[open]', { timeout: 15000 });
    await page.waitForSelector('#welcome-oauth-disabled', { timeout: 10000 });

    const overflow = await overflowSnapshot(page);
    suite.check(overflowOk(overflow), `${tag}: welcome modal has no horizontal overflow`, JSON.stringify(overflow));
    const fit = await page.evaluate(() => {
      const rect = document.querySelector('#welcome-dialog').getBoundingClientRect();
      return {
        width: rect.width,
        height: rect.height,
        viewportWidth: window.innerWidth,
        viewportHeight: window.innerHeight,
        scrollWidth: document.documentElement.scrollWidth,
        clientWidth: document.documentElement.clientWidth,
      };
    });
    suite.check(
      fit.width <= fit.viewportWidth && fit.height <= fit.viewportHeight + 1,
      `${tag}: welcome modal fits the 400px viewport`,
      `${Math.round(fit.width)}x${Math.round(fit.height)} in ${fit.viewportWidth}x${fit.viewportHeight}`,
    );
    suite.check((await page.locator('.welcome-section').count()) === 2, `${tag}: both welcome sections render at 400px`, '');
    await shot(page, 'welcome-first-visit-400.png', 'v0.6 first-visit welcome, 400');
    await shot(page, 'welcome-mobile-400.png', 'v0.6 welcome mobile 400 fit');

    await clearSeen(page);
    await page.click('#welcome-free');
    await waitDialogClosed(page);
    suite.check((await waitSeen(page)) === '1', `${tag}: guest CTA marks the mobile session seen`, '');

    await page.click('#welcome-button');
    await waitDialogOpen(page);
    suite.check((await page.locator('#welcome-dialog[open]').count()) === 1, `${tag}: topbar reopens the welcome at 400px`, '');
    const reopenOverflow = await overflowSnapshot(page);
    suite.check(overflowOk(reopenOverflow), `${tag}: reopened modal still has no horizontal overflow`, JSON.stringify(reopenOverflow));
    await shot(page, 'welcome-reopen-400.png', 'v0.6 welcome reopened, 400');
    await page.click('#welcome-free');
    await waitDialogClosed(page);

    await verifyClean(tag, page, diag, audit);
  } catch (error) {
    suite.fail(`${tag}: flow completed`, messageOf(error));
    await safeShot(session?.page, 'welcome-400-error.png', 'welcome 400 error');
  } finally {
    if (session) await session.context.close().catch(() => {});
  }
}

async function runWelcomeOauth(runtime, base) {
  const tag = 'welcome-oauth-1440';
  let session = null;
  try {
    session = await newSession(runtime, { welcomeSeen: false });
    const { page, diag, audit } = session;
    await page.goto(mockUrl(base, { oauth: '1' }, '#/home'), { waitUntil: 'domcontentloaded', timeout: 20000 });
    await page.waitForSelector('#welcome-dialog[open]', { timeout: 15000 });
    await page.waitForSelector('#welcome-oauth-login', { timeout: 10000 });

    const login = page.locator('#welcome-oauth-login');
    suite.check(((await login.textContent()) || '').trim() === '使用知乎账号登录', `${tag}: OAuth enabled CTA copy is exact`, '');
    suite.check(
      (await login.getAttribute('href')) === '/api/v1/auth/zhihu/login',
      `${tag}: OAuth enabled CTA links to /api/v1/auth/zhihu/login`,
      await login.getAttribute('href'),
    );
    suite.check(!(await login.isDisabled()), `${tag}: OAuth enabled CTA is usable`, '');
    suite.check((await page.locator('#welcome-oauth-disabled').count()) === 0, `${tag}: no disabled placeholder when OAuth is enabled`, '');
    const healthEnabled = await page.evaluate(async () => {
      const response = await fetch('/healthz');
      return { status: response.status, body: await response.json() };
    });
    suite.check(
      healthEnabled.status === 200 && healthEnabled.body.oauth_enabled === true,
      `${tag}: /healthz drives oauth_enabled=true`,
      `${healthEnabled.status}/${healthEnabled.body.oauth_enabled}`,
    );
    await shot(page, 'welcome-oauth-1440.png', 'v0.6 welcome with OAuth enabled, 1440');
    await clearSeen(page);
    await page.click('#welcome-free');
    await waitDialogClosed(page);
    suite.check((await waitSeen(page)) === '1', `${tag}: guest CTA still marks the session seen`, '');
    await verifyClean(tag, page, diag, audit);
  } catch (error) {
    suite.fail(`${tag}: flow completed`, messageOf(error));
    await safeShot(session?.page, 'welcome-oauth-1440-error.png', 'welcome oauth 1440 error');
  } finally {
    if (session) await session.context.close().catch(() => {});
  }

  const mobileTag = 'welcome-oauth-400';
  let mobileSession = null;
  try {
    mobileSession = await newSession(runtime, { width: 400, height: 844, mobile: true, welcomeSeen: false });
    const { page, diag, audit } = mobileSession;
    await page.goto(mockUrl(base, { oauth: '1' }, '#/home'), { waitUntil: 'domcontentloaded', timeout: 20000 });
    await page.waitForSelector('#welcome-dialog[open]', { timeout: 15000 });
    await page.waitForSelector('#welcome-oauth-login', { timeout: 10000 });
    const overflow = await overflowSnapshot(page);
    suite.check(overflowOk(overflow), `${mobileTag}: OAuth welcome has no horizontal overflow`, JSON.stringify(overflow));
    const fit = await page.evaluate(() => {
      const rect = document.querySelector('#welcome-dialog').getBoundingClientRect();
      return { width: rect.width, height: rect.height, viewportWidth: innerWidth, viewportHeight: innerHeight };
    });
    suite.check(
      fit.width <= fit.viewportWidth && fit.height <= fit.viewportHeight + 1,
      `${mobileTag}: OAuth welcome fits 400px`,
      `${Math.round(fit.width)}x${Math.round(fit.height)}`,
    );
    await shot(page, 'welcome-oauth-400.png', 'v0.6 welcome with OAuth enabled, 400');
    await page.click('#welcome-free');
    await waitDialogClosed(page);
    await verifyClean(mobileTag, page, diag, audit);
  } catch (error) {
    suite.fail(`${mobileTag}: flow completed`, messageOf(error));
    await safeShot(mobileSession?.page, 'welcome-oauth-400-error.png', 'welcome oauth 400 error');
  } finally {
    if (mobileSession) await mobileSession.context.close().catch(() => {});
  }
}

// ---------------------------------------------------------------------------
// 2/3. Buy result: top summary, quote order, rescued comment votes, reader
// ---------------------------------------------------------------------------

async function runBuyResult(runtime, base) {
  const tag = 'buy-1440';
  let session = null;
  try {
    session = await newSession(runtime);
    const { page, diag, audit } = session;
    const questions = await searchCase(page, mockUrl(base, {}, ''), BUY_TEXT);
    suite.check(questions.length >= 2 && questions.length <= 3, `${tag}: clarify returns 2-3 questions`, `${questions.length}`);

    const state = await readState(page);
    const decision = latestDecision(state);
    suite.check(Boolean(decision), `${tag}: decision persisted in session state`, '');
    if (!decision) throw new Error('buy decision missing after mock search');
    const payload = payloadFromDecision(decision);
    suite.check(Array.isArray(payload.cards) && payload.cards.length === 3, `${tag}: mock payload carries 3 evidence cards`, `${payload.cards?.length}`);
    suite.check(payload.summary === decision.search.summary, `${tag}: payload exposes search.summary`, payload.summary);

    const top = await topCards(page);
    const quotes = await quoteTexts(page);
    suite.check(top.length === 1, `${tag}: buy result renders exactly one top summary card`, `${top.length}`);
    const summary = top[0]?.text || '';
    suite.check(summary === payload.summary, `${tag}: top card renders the backend synthesis (search.summary)`, summary.slice(0, 80));
    assertSummarySafety(tag, summary, quotes, 'buy');
    suite.check((await page.locator('#top-regret-slot .cite-chip').count()) === 0, `${tag}: synthesized summary card fakes no quote citation`, '');
    suite.check(
      ((await page.locator('#top-regret-title').textContent()) || '').trim() === '你最可能后悔的点',
      `${tag}: top section heading is 你最可能后悔的点`,
      ((await page.locator('#top-regret-title').textContent()) || '').trim(),
    );
    suite.check((await page.locator('.card-summary').count()) === 0, `${tag}: quote cards carry no summary paragraphs`, '');

    const body = await bodyText(page);
    assertNoBannedWords(tag, body);
    const desktopOverflow = await overflowSnapshot(page);
    suite.check(overflowOk(desktopOverflow), `${tag}: buy result has no horizontal overflow at 1440`, JSON.stringify(desktopOverflow));

    // v0.6 layout: exactly one clean warm-white synthesis card at the very top.
    const topCardStyle = await page.evaluate(() => {
      const card = document.querySelector('.top-regret-card');
      if (!card) return null;
      const style = getComputedStyle(card);
      const grid = document.querySelector('.top-regret-grid');
      const firstCard = document.querySelector('.evidence-card:not(.is-skeleton)');
      return {
        background: style.backgroundColor,
        borderWidth: style.borderWidth,
        rounded: style.borderRadius,
        nestedDivs: card.querySelectorAll('div').length,
        textCount: card.querySelectorAll('.top-regret-text').length,
        gridColumns: grid ? getComputedStyle(grid).gridTemplateColumns : '',
        aboveQuotes: Boolean(firstCard && card.compareDocumentPosition(firstCard) & Node.DOCUMENT_POSITION_FOLLOWING),
      };
    });
    suite.check(Boolean(topCardStyle), `${tag}: top section renders the summary card`, '');
    suite.check(topCardStyle?.background === 'rgb(255, 255, 255)', `${tag}: top card is warm paper white`, String(topCardStyle?.background));
    suite.check(
      topCardStyle?.nestedDivs === 0 && topCardStyle?.textCount === 1,
      `${tag}: top card is one clean card, not a nested div stack`,
      JSON.stringify({ divs: topCardStyle?.nestedDivs, texts: topCardStyle?.textCount }),
    );
    suite.check(topCardStyle?.aboveQuotes === true, `${tag}: top card sits above the original-quote cards`, '');
    const summaryFacets = ['主刷', '边角', '耗材'].filter((word) => summary.includes(word));
    suite.check(
      summaryFacets.length >= 2,
      `${tag}: buy summary synthesizes several angles instead of one quote`,
      summaryFacets.join(','),
    );

    // Every card shows the whole sourced quote (never clamped/truncated) first,
    // with the small original-post title row below it.
    const renderedCards = await cardsSnapshot(page);
    const sourcedQuotes = new Map((payload.cards || []).map((card) => [Number(card.n), card.quote]));
    const brokenCards = renderedCards.filter(
      (card) =>
        card.clipped !== false ||
        card.quoteFirst !== true ||
        (sourcedQuotes.has(Number(card.n)) && compact(card.quote) !== compact(sourcedQuotes.get(Number(card.n)))),
    );
    suite.check(
      brokenCards.length === 0,
      `${tag}: every card shows the full sourced quote, untruncated, before the small title row`,
      brokenCards.map((card) => `#${card.n}:clipped=${card.clipped}/${card.quoteFirst}`).join(',') || `${renderedCards.length} cards`,
    );

    const cardNs = await page.evaluate(() =>
      [...document.querySelectorAll('.evidence-list .evidence-card')].map((card) => Number(card.dataset.cardN)),
    );
    suite.check(
      cardNs.length === 3 && cardNs.every((n, index) => index === 0 || cardNs[index - 1] <= n),
      `${tag}: evidence cards render in payload order`,
      cardNs.join(','),
    );
    const domOrder = await page.evaluate(() => {
      const a = document.querySelector('.evidence-card[data-card-n="1"]');
      const b = document.querySelector('.evidence-card[data-card-n="2"]');
      return Boolean(a && b && a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
    });
    suite.check(domOrder, `${tag}: native Answer card (#1) renders before the rescued comment card (#2)`, '');
    suite.check(payload.cards[0].source_kind === 'zhihu_argument', `${tag}: card #1 is a native Zhihu answer`, payload.cards[0].source_kind);
    suite.check(payload.cards[1].source_kind === 'zhihu_comment', `${tag}: card #2 is the rescued zhihu_comment`, payload.cards[1].source_kind);
    suite.check(Number(payload.cards[1].votes) === 0, `${tag}: rescued comment payload votes = 0 (never the excluded advertorial's upvotes)`, `${payload.cards[1].votes}`);
    suite.check(payload.cards[2].source_kind === 'global', `${tag}: card #3 is the external article`, payload.cards[2].source_kind);

    const commentSource = await commentCardSource(page, 2);
    suite.check(!commentSource.includes('赞同'), `${tag}: rescued comment card shows no 赞同 count chip`, commentSource);
    suite.check(commentSource.includes('2024 年'), `${tag}: rescued comment card still shows its year metadata`, commentSource);

    await page.evaluate(() => window.scrollTo(0, 0));
    await page.waitForTimeout(200);
    await shot(page, 'result-top-summary-1440.png', 'v0.6 buy top summary synthesis, 1440');

    // Reader regression on the native answer.
    await openCardReader(page, 1);
    const answerReader = await page.evaluate(() => ({
      split: document.querySelector('#workbench')?.classList.contains('is-split'),
      mark: String(document.querySelector('mark.fzs-quote-flash')?.textContent || '').trim(),
      kicker: String(document.querySelector('.reader-kicker')?.textContent || '').trim(),
      sidecar: String(document.querySelector('#reader-sidecar-label')?.textContent || '').trim(),
      bodyText: String(document.querySelector('#reader')?.innerText || ''),
    }));
    const firstQuote = quotes[0] || '';
    suite.check(answerReader.split, `${tag}: reader opens the split layout`, '');
    suite.check(answerReader.mark === firstQuote, `${tag}: reader highlights the card quote verbatim`, answerReader.mark.slice(0, 30));
    suite.check(answerReader.kicker === '原话阅读', `${tag}: reader shell says 原话阅读`, answerReader.kicker);
    suite.check(
      answerReader.sidecar === '在右侧附属窗口打开知乎原页（保持登录态）',
      `${tag}: reader sidecar label is exact`,
      answerReader.sidecar,
    );
    suite.check(
      !BANNED_RESULT_WORDS.some((word) => answerReader.bodyText.includes(word)),
      `${tag}: reader never renders banned cost words`,
      BANNED_RESULT_WORDS.filter((word) => answerReader.bodyText.includes(word)).join(','),
    );
    await shot(page, 'reader-1440.png', 'v0.6 reader regression, 1440');
    const readerDesktopOverflow = await overflowSnapshot(page);
    suite.check(overflowOk(readerDesktopOverflow), `${tag}: 1440 split reader keeps the page overflow-free`, JSON.stringify(readerDesktopOverflow));
    await closeReader(page);

    // Rescued comment reader: 赞同 未提供, never 赞同 0.
    await openCardReader(page, 2);
    const commentReader = await readerVotes(page);
    suite.check(commentReader.count.startsWith('2 /'), `${tag}: comment card opens reader 2 / N`, commentReader.count);
    suite.check(commentReader.votes === '未提供', `${tag}: reader shows 赞同 未提供 for the rescued comment`, String(commentReader.votes));
    suite.check(!/赞同\s*0/.test(commentReader.body), `${tag}: reader never claims 赞同 0 for the comment`, '');
    await shot(page, 'reader-comment-votes-1440.png', 'v0.6 rescued comment reader shows 赞同 未提供, 1440');
    await closeReader(page);

    // v0.6 guide accuracy: a buy decision still opens the consumer variant,
    // stays on the single backend `default` branch and never grows suggestion
    // bubbles.
    await openChat(page);
    const buyGuide = ((await page.locator('.chat-intro .serif').textContent()) || '').trim();
    suite.check(buyGuide === BUY_CONSUMER_GUIDE, `${tag}: buy opening guide is the consumer variant`, buyGuide);
    const buyTabs = await branchTabs(page);
    suite.check(
      buyTabs.length === 1 && buyTabs[0].branch === 'default',
      `${tag}: buy chat keeps one default branch tab`,
      buyTabs.map((tab) => tab.branch).join(','),
    );
    const buySuggest = await page.evaluate(() =>
      document.querySelectorAll('.suggest-chip, .suggest-row, [class*="suggest"]').length,
    );
    suite.check(buySuggest === 0, `${tag}: buy chat renders no quick-suggestion bubbles`, `${buySuggest}`);
    await shot(page, 'buy-chat-guide-1440.png', 'v0.6 buy chat opening guide, 1440');
    await backToResult(page);

    // 400px result: no overflow, summary still visible, comment reader still honest.
    await page.setViewportSize({ width: 400, height: 844 });
    await page.waitForTimeout(400);
    const overflow = await overflowSnapshot(page);
    suite.check(overflowOk(overflow), `${tag}: 400 result page has no horizontal overflow`, JSON.stringify(overflow));
    const mobileTop = await topCards(page);
    suite.check(mobileTop.length === 1 && mobileTop[0].visible, `${tag}: 400 top summary card stays visible`, `${mobileTop.length}`);
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.waitForTimeout(150);
    await shot(page, 'result-top-summary-400.png', 'v0.6 buy top summary synthesis, 400');
    await openCardReader(page, 2);
    const mobileCommentReader = await readerVotes(page);
    suite.check(mobileCommentReader.votes === '未提供', `${tag}: 400 comment reader still says 赞同 未提供`, String(mobileCommentReader.votes));
    suite.check(!/赞同\s*0/.test(mobileCommentReader.body), `${tag}: 400 reader never says 赞同 0`, '');
    const readerFit = await page.evaluate(() => {
      const body = document.querySelector('#reader-body');
      const reader = document.querySelector('#reader');
      return {
        docScroll: document.documentElement.scrollWidth,
        docClient: document.documentElement.clientWidth,
        bodyScroll: body ? body.scrollWidth : 0,
        bodyClient: body ? body.clientWidth : 0,
        readerWidth: reader ? reader.getBoundingClientRect().width : 0,
        viewport: window.innerWidth,
      };
    });
    suite.check(
      readerFit.docScroll <= readerFit.docClient + 1,
      `${tag}: 400 reader keeps the page overflow-free`,
      `${readerFit.docScroll}/${readerFit.docClient}`,
    );
    suite.check(
      readerFit.bodyScroll <= readerFit.bodyClient + 1,
      `${tag}: 400 reader body has no horizontal overflow`,
      `${readerFit.bodyScroll}/${readerFit.bodyClient}`,
    );
    suite.check(
      readerFit.readerWidth <= readerFit.viewport + 1,
      `${tag}: 400 reader pane fits the viewport`,
      `${Math.round(readerFit.readerWidth)}/${readerFit.viewport}`,
    );
    await shot(page, 'reader-comment-votes-400.png', 'v0.6 rescued comment reader shows 赞同 未提供, 400');
    await closeReader(page);
    const mobileOverflow = await overflowSnapshot(page);
    suite.check(overflowOk(mobileOverflow), `${tag}: 400 page stays overflow-free after closing the reader`, JSON.stringify(mobileOverflow));

    await verifyClean(tag, page, diag, audit);
  } catch (error) {
    suite.fail(`${tag}: flow completed`, messageOf(error));
    await safeShot(session?.page, 'buy-1440-error.png', 'buy 1440 error');
  } finally {
    if (session) await session.context.close().catch(() => {});
  }
}

// ---------------------------------------------------------------------------
// 2. Compare: one distinct summary per option + branch regression
// ---------------------------------------------------------------------------

async function runCompareResult(runtime, base) {
  const tag = 'compare-1440';
  let session = null;
  try {
    session = await newSession(runtime);
    const { page, diag, audit } = session;
    const questions = await searchCase(page, mockUrl(base, {}, ''), GPU_TEXT);
    suite.check(questions.length >= 2 && questions.length <= 3, `${tag}: clarify returns 2-3 questions`, `${questions.length}`);
    suite.check(
      questions.some((question) => /A/.test(question) && /N/.test(question)),
      `${tag}: clarify asks an A-vs-N question`,
      questions.join(' | ').slice(0, 160),
    );

    const state = await readState(page);
    const decision = latestDecision(state);
    suite.check(Boolean(decision), `${tag}: decision persisted in session state`, '');
    if (!decision) throw new Error('compare decision missing after mock search');
    const payload = payloadFromDecision(decision);
    const options = payload.option_regrets || [];
    suite.check(payload.plan?.decision_mode === 'compare', `${tag}: payload is compare mode`, payload.plan?.decision_mode);
    suite.check(options.length === 2, `${tag}: two option summaries exist in the payload`, `${options.length}`);
    const labels = options.map((item) => item.option?.label || '');
    suite.check(labels.includes('A卡') && labels.includes('N卡'), `${tag}: option summaries cover A卡 and N卡`, labels.join(','));

    const top = await topCards(page);
    const quotes = await quoteTexts(page);
    suite.check(top.length === 2, `${tag}: compare renders exactly two top summary cards`, `${top.length}`);
    suite.check(
      top.every((card, index) => index === 0 || top[index - 1].label !== card.label),
      `${tag}: the two summary cards have distinct option labels`,
      top.map((card) => card.label).join(','),
    );
    suite.check(
      top.some((card) => card.label === '选A卡') && top.some((card) => card.label === '选N卡'),
      `${tag}: summary cards are labelled 选A卡 and 选N卡`,
      top.map((card) => card.label).join(','),
    );
    for (const option of options) {
      const label = option.option?.label || '';
      const card = top.find((item) => item.label === `选${label}`);
      const summary = option.summary || '';
      suite.check(Boolean(card), `${tag}: summary card for ${label} exists`, top.map((item) => item.label).join(','));
      if (card) {
        suite.check(card.text === summary, `${tag}: ${label} summary card carries the backend synthesis verbatim`, card.text.slice(0, 70));
        assertSummarySafety(tag, card.text, quotes, label);
      }
    }
    const summaries = top.map((card) => card.text);
    suite.check(
      summaries.length === 2 && summaries[0] !== summaries[1],
      `${tag}: A卡 and N卡 summaries are distinct`,
      summaries.map((text) => text.slice(0, 30)).join(' | '),
    );
    suite.check(
      summaries.every((text) => /[AN]\s*卡/.test(text)),
      `${tag}: each summary names its own option`,
      summaries.map((text) => text.slice(0, 30)).join(' | '),
    );
    suite.check((await page.locator('#top-regret-slot .cite-chip').count()) === 0, `${tag}: compare summary cards fake no quote citations`, '');
    suite.check(
      summaries.every((text) => !text.includes('最可能后悔驱动和光追折腾')),
      `${tag}: no summary is the old v0.5 template copy`,
      '',
    );

    const body = await bodyText(page);
    assertNoBannedWords(tag, body);
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.waitForTimeout(200);
    await shot(page, 'compare-option-summaries-1440.png', 'v0.6 compare option summaries, 1440');
    const compareOverflow = await overflowSnapshot(page);
    suite.check(overflowOk(compareOverflow), `${tag}: compare result has no horizontal overflow at 1440`, JSON.stringify(compareOverflow));

    // v0.6 layout: two independent warm-white cards (one per side), full quotes
    // with the small title row below.
    const compareStyles = await page.evaluate(() => {
      const cards = [...document.querySelectorAll('.top-regret-card')];
      const grid = document.querySelector('.top-regret-grid');
      return {
        backgrounds: cards.map((card) => getComputedStyle(card).backgroundColor),
        nestedDivs: cards.map((card) => card.querySelectorAll('div').length),
        columns: grid ? getComputedStyle(grid).gridTemplateColumns.split(' ').filter(Boolean).length : 0,
      };
    });
    suite.check(
      compareStyles.backgrounds.length === 2 && compareStyles.backgrounds.every((color) => color === 'rgb(255, 255, 255)'),
      `${tag}: both compare summary cards are warm paper white`,
      compareStyles.backgrounds.join(','),
    );
    suite.check(
      compareStyles.nestedDivs.every((count) => count === 0) && compareStyles.columns === 2,
      `${tag}: each side renders one clean card (two columns, no nested stacks)`,
      JSON.stringify(compareStyles),
    );
    const compareCards = await cardsSnapshot(page);
    const compareSourced = new Map((payload.cards || []).map((card) => [Number(card.n), card.quote]));
    const compareBroken = compareCards.filter(
      (card) =>
        card.clipped !== false ||
        card.quoteFirst !== true ||
        (compareSourced.has(Number(card.n)) && compact(card.quote) !== compact(compareSourced.get(Number(card.n)))),
    );
    suite.check(
      compareBroken.length === 0,
      `${tag}: compare cards show every full quote untruncated, title below`,
      compareBroken.map((card) => `#${card.n}:clipped=${card.clipped}/${card.quoteFirst}`).join(',') || `${compareCards.length} cards`,
    );

    // v0.5 branch-tab regression on the compare payload.
    await openChat(page);
    // v0.6 guide accuracy: compare asks about the chosen side, never 想买.
    const guideA = ((await page.locator('.chat-intro .serif').textContent()) || '').trim();
    suite.check(guideA === COMPARE_GUIDE('A卡'), `${tag}: A卡 opening guide is the compare variant`, guideA);
    suite.check(!guideA.includes('想买'), `${tag}: A卡 compare guide never says 想买`, guideA);
    await clickBranch(page, 'N卡');
    const guideN = ((await page.locator('.chat-intro .serif').textContent()) || '').trim();
    suite.check(guideN === COMPARE_GUIDE('N卡'), `${tag}: N卡 opening guide names its own option`, guideN);
    suite.check(!guideN.includes('想买'), `${tag}: N卡 compare guide never says 想买`, guideN);
    await clickBranch(page, 'A卡');
    await shot(page, 'compare-guide-1440.png', 'v0.6 compare opening guide (A卡), 1440');
    await checkChatBranches(
      suite,
      page,
      tag,
      payload,
      { first: 'A卡这边最该提前知道的是什么？', second: 'N卡这边最该提前知道的是什么？' },
      { includes: ['倾向选'], excludes: ['想买'] },
    );
    const tabs = await branchTabs(page);
    suite.check(tabs.length === 2 && tabs.every((tab) => tab.visible), `${tag}: both compare branch tabs stay visible`, tabs.map((tab) => tab.branch).join(','));
    await shot(page, 'compare-branches-1440.png', 'v0.6 compare branch tabs, 1440');
    await checkChatAfterReload(suite, page, tag, payload, { first: 'A卡这边最该提前知道的是什么？' });
    await backToResult(page);

    await page.setViewportSize({ width: 400, height: 844 });
    await page.waitForTimeout(400);
    const overflow = await overflowSnapshot(page);
    suite.check(overflowOk(overflow), `${tag}: 400 compare result has no horizontal overflow`, JSON.stringify(overflow));
    const mobileTop = await topCards(page);
    suite.check(mobileTop.length === 2 && mobileTop.every((card) => card.visible), `${tag}: both compare summaries stay visible at 400`, `${mobileTop.length}`);
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.waitForTimeout(150);
    await shot(page, 'compare-option-summaries-400.png', 'v0.6 compare option summaries, 400');

    await verifyClean(tag, page, diag, audit);
  } catch (error) {
    suite.fail(`${tag}: flow completed`, messageOf(error));
    await safeShot(session?.page, 'compare-1440-error.png', 'compare 1440 error');
  } finally {
    if (session) await session.context.close().catch(() => {});
  }
}

// ---------------------------------------------------------------------------
// 3. Candidate order Answer > Article/专栏 > zhihu_comment (QA fixture)
// ---------------------------------------------------------------------------

function orderFixtureCards() {
  return [
    {
      n: 1,
      evidence_id: 'QA_A1_S1',
      source_id: 'QA_A1',
      option: '',
      title: '原生回答：用了一年后的真实结论',
      url: 'https://www.zhihu.com/question/910001/answer/1',
      source_type: 'zhihu',
      source_kind: 'zhihu_argument',
      quote: '原生回答里的这句原话，应该排在专栏与评论之前。',
      content_text: '原生回答正文，用来说明这张卡是内容完整的 Answer。',
      summary: '答主一年后的结论。',
      author: '答主',
      votes: 1,
      year: 2026,
      comments: [],
    },
    {
      n: 2,
      evidence_id: 'QA_AR1_S1',
      source_id: 'QA_AR1',
      option: '',
      title: '专栏｜显卡长期使用的三个取舍',
      url: 'https://zhuanlan.zhihu.com/p/910002',
      source_type: 'zhihu',
      source_kind: 'zhihu_argument',
      content_type: 'article',
      quote: '专栏文章里的这句原话，应该排在评论之前。',
      content_text: '专栏正文，用来代表 Zhihu Article / 专栏候选。',
      summary: '专栏总结。',
      author: '专栏作者',
      votes: 2,
      year: 2025,
      comments: [],
    },
    {
      n: 3,
      evidence_id: 'QA_C1_C1',
      source_id: 'QA_C1',
      option: '',
      title: '评论区里被救回来的一条真实反馈',
      url: 'https://www.zhihu.com/question/910003/answer/3',
      source_type: 'zhihu',
      source_kind: 'zhihu_comment',
      content_type: 'article',
      quote: '评论区救回的原话，即便票数被重置也必须排在最后。',
      content_text: '评论正文。',
      summary: '评论摘要。',
      author: '评论区',
      votes: 0,
      year: 2024,
      comments: [],
    },
  ];
}

async function runOrderingFixture(runtime, base) {
  const tag = 'order-fixture-1440';
  let session = null;
  try {
    session = await newSession(runtime);
    const { page, diag, audit } = session;

    // A real mock search first gives us a complete, normal decision record; the
    // fixture then only replaces its evidence list. web/ is never modified.
    await searchCase(page, mockUrl(base, {}, ''), BUY_TEXT);
    const state = await readState(page);
    const decision = latestDecision(state);
    if (!decision) throw new Error('no decision to base the order fixture on');
    const fixture = JSON.parse(JSON.stringify(decision));
    fixture.id = 'qa_order_fixture';
    fixture.text = '显卡 A 卡还是 N 卡（候选排序夹具）';
    fixture.createdAt = new Date().toISOString();
    fixture.search.cards = orderFixtureCards();
    fixture.search.regret = [
      {
        id: 'qa_point',
        option: '',
        title: '排序夹具后悔点',
        detail: '夹具后悔点正文，引用三张卡 [1][2][3]。',
        citations: [1, 2, 3],
        evidence_ids: ['QA_A1_S1', 'QA_AR1_S1', 'QA_C1_C1'],
        support_reason: '夹具。',
        user_match: 'hit',
        match_reason: '夹具。',
      },
    ];
    fixture.search.plan = { decision_mode: 'buy_or_not', core_entity: '显卡', options: [] };
    fixture.search.summary = '夹具摘要：Answer、专栏、评论按来源类型排序，不按票数。';
    fixture.search.status = 'done';
    fixture.search.done = { evidence_count: 3, decision_mode: 'buy_or_not' };
    const fixtureState = { v: 1, decisions: { [fixture.id]: fixture } };
    await page.evaluate((payload) => sessionStorage.setItem('fzs.state.v1', JSON.stringify(payload)), fixtureState);

    // Query differs from the search URL so this is a full document load, which
    // re-reads fzs.state.v1 through the app's normal persistence path.
    await page.goto(mockUrl(base, { fixture: 'ordering' }, '#/search/qa_order_fixture'), {
      waitUntil: 'domcontentloaded',
      timeout: 20000,
    });
    await page.waitForFunction(
      () => Boolean(document.querySelector('#top-regret-title')) && document.querySelectorAll('.evidence-card:not(.is-skeleton)').length === 3,
      null,
      { timeout: 15000 },
    );
    await page.waitForTimeout(250);

    suite.check(
      (await page.locator('#view-root').innerText()).includes('显卡'),
      `${tag}: fixture decision renders a result page`,
      '',
    );
    const cards = await page.evaluate(() =>
      [...document.querySelectorAll('.evidence-list .evidence-card')].map((card) => ({
        n: Number(card.dataset.cardN),
        title: String(card.querySelector('.card-title')?.textContent || '').trim(),
        source: String(card.querySelector('.card-source')?.textContent || '').replace(/\s+/g, ' ').trim(),
        quote: String(card.querySelector('.card-quote')?.textContent || '').trim(),
      })),
    );
    suite.check(cards.length === 3, `${tag}: all three fixture cards render`, `${cards.length}`);
    suite.check(cards.map((card) => card.n).join(',') === '1,2,3', `${tag}: DOM order is Answer(1) > 专栏(2) > comment(3)`, cards.map((card) => card.n).join(','));
    suite.check(cards[0].title.includes('原生回答'), `${tag}: first card is the native Answer fixture`, cards[0].title);
    suite.check(cards[1].title.includes('专栏'), `${tag}: second card is the Article/专栏 fixture`, cards[1].title);
    suite.check(cards[2].title.includes('评论'), `${tag}: third card is the rescued comment fixture`, cards[2].title);
    const fixtureVotes = [1, 2, 0];
    suite.check(
      fixtureVotes[1] > fixtureVotes[0],
      `${tag}: article fixture has more votes than the answer yet still renders second (order is not votes)`,
      `votes=${fixtureVotes.join(',')}`,
    );
    suite.check(!cards[2].source.includes('赞同'), `${tag}: rescued comment fixture has no 赞同 chip`, cards[2].source);
    suite.check(cards[1].source.includes('2 赞同'), `${tag}: article fixture visibly carries its vote count`, cards[1].source);
    await page.locator('.evidence-list').first().scrollIntoViewIfNeeded();
    await page.waitForTimeout(200);
    await shot(page, 'evidence-order-1440.png', 'v0.6 Answer > 专栏 > comment order fixture, 1440');

    await page.setViewportSize({ width: 400, height: 844 });
    await page.waitForTimeout(400);
    const overflow = await overflowSnapshot(page);
    suite.check(overflowOk(overflow), `${tag}: 400 ordering fixture has no horizontal overflow`, JSON.stringify(overflow));
    const mobileCards = await page.evaluate(() =>
      [...document.querySelectorAll('.evidence-list .evidence-card')].map((card) => Number(card.dataset.cardN)),
    );
    suite.check(mobileCards.join(',') === '1,2,3', `${tag}: 400 DOM order stays Answer > 专栏 > comment`, mobileCards.join(','));
    await page.locator('.evidence-list').first().scrollIntoViewIfNeeded();
    await page.waitForTimeout(200);
    await shot(page, 'evidence-order-400.png', 'v0.6 Answer > 专栏 > comment order fixture, 400');

    await verifyClean(tag, page, diag, audit);
  } catch (error) {
    suite.fail(`${tag}: flow completed`, messageOf(error));
    await safeShot(session?.page, 'order-fixture-error.png', 'ordering fixture error');
  } finally {
    if (session) await session.context.close().catch(() => {});
  }
}

// ---------------------------------------------------------------------------
// 2. Legacy payload fallback (?summary=0)
// ---------------------------------------------------------------------------

async function runLegacySummary(runtime, base) {
  const tag = 'legacy-1440';
  let session = null;
  try {
    session = await newSession(runtime);
    const { page, diag, audit } = session;
    await searchCase(page, mockUrl(base, { summary: '0' }, ''), BUY_TEXT);

    const state = await readState(page);
    const decision = latestDecision(state);
    suite.check(Boolean(decision), `${tag}: decision persisted in session state`, '');
    if (!decision) throw new Error('legacy decision missing');
    suite.check(decision.search.summary === '', `${tag}: legacy mock payload really omits search.summary`, JSON.stringify(decision.search.summary));

    const top = await topCards(page);
    const quotes = await quoteTexts(page);
    suite.check(top.length === 1, `${tag}: legacy result still renders one top card`, `${top.length}`);
    const text = top[0]?.text || '';
    suite.check(text.includes('主刷'), `${tag}: legacy fallback uses the first accepted regret point`, text.slice(0, 70));
    suite.check(
      text.startsWith('长测用户八个月里平均三周拆一次主刷'),
      `${tag}: legacy fallback is the first point's sentence`,
      text.slice(0, 50),
    );
    suite.check(!OLD_SUMMARY_TEMPLATE.test(text), `${tag}: legacy fallback is not the v0.5 template`, '');
    suite.check((await page.locator('#top-regret-slot .cite-chip').count()) === 1, `${tag}: legacy fallback keeps exactly one [n] chip`, '');
    const chip = page.locator('#top-regret-slot .cite-chip').first();
    suite.check((await chip.getAttribute('data-cite-n')) === '1', `${tag}: legacy chip points at quote [1]`, await chip.getAttribute('data-cite-n'));
    await chip.click();
    await page.waitForFunction(() => String(document.querySelector('#reader-count')?.textContent || '').trim().startsWith('1 /'), null, {
      timeout: 8000,
    });
    suite.check(true, `${tag}: legacy [n] chip still opens the first quote`, '');
    await closeReader(page);
    const body = await bodyText(page);
    assertNoBannedWords(tag, body);
    suite.check(quotes.length >= 1, `${tag}: quote cards still render under the legacy payload`, `${quotes.length}`);
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.waitForTimeout(150);
    await shot(page, 'legacy-summary-1440.png', 'v0.6 legacy payload summary fallback, 1440');

    await page.setViewportSize({ width: 400, height: 844 });
    await page.waitForTimeout(350);
    const overflow = await overflowSnapshot(page);
    suite.check(overflowOk(overflow), `${tag}: 400 legacy fallback has no horizontal overflow`, JSON.stringify(overflow));
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.waitForTimeout(150);
    await shot(page, 'legacy-summary-400.png', 'v0.6 legacy payload summary fallback, 400');

    await verifyClean(tag, page, diag, audit);
  } catch (error) {
    suite.fail(`${tag}: flow completed`, messageOf(error));
    await safeShot(session?.page, 'legacy-1440-error.png', 'legacy summary error');
  } finally {
    if (session) await session.context.close().catch(() => {});
  }
}

// ---------------------------------------------------------------------------
// 5. v0.6 text fragments: reader sidecar URLs must be native (never fabricated),
//    keep punctuation when no clean clause exists, and degrade safely on
//    newlines / special characters.
// ---------------------------------------------------------------------------

const BAD_RUNE_MARKER = '__FZS_BAD_RUNE__';

/* 8 adversarial quotes. `kind` documents which branch of the app's fragment
   builder each card is meant to exercise. */
const FRAGMENT_CARDS = [
  {
    n: 1,
    path: '/question/920001/answer/1',
    title: '用了半年，主刷还是得手拆',
    url: 'https://www.zhihu.com/question/920001/answer/1?utm_source=qa&share=1#comments',
    quote: '用了半年，主刷缠毛的问题还是没解决，清理一次得二十分钟。',
    content_text: '用了半年，主刷缠毛的问题还是没解决，清理一次得二十分钟。基站底盘也要定期刷，不然会闷出味道。',
    kind: 'clause',
    expected: '主刷缠毛的问题还是没解决',
  },
  {
    n: 2,
    path: '/question/920002/answer/1',
    title: '贵，但值。用了三个月，还行。',
    url: 'https://www.zhihu.com/question/920002/answer/1',
    quote: '贵，但值。用了三个月，还行。',
    content_text: '贵，但值。用了三个月，还行。',
    kind: 'punct-fallback',
  },
  {
    n: 3,
    path: '/question/920003/answer/1',
    title: '2024-2025 年真实使用感受',
    url: 'https://www.zhihu.com/question/920003/answer/1',
    quote: '这个是 2024-2025\n年真实用下来的感受：拖布发霉、耗材翻倍，真的没省钱。',
    content_text: '这个是 2024-2025\n年真实用下来的感受：拖布发霉、耗材翻倍，真的没省钱。后来换了拖布才好一点。',
    kind: 'newline',
    expected: '2025 年真实用下来的感受',
  },
  {
    n: 4,
    path: '/question/920004/answer/1',
    title: 'A-1 和 B-2 都一般',
    url: 'https://www.zhihu.com/question/920004/answer/1',
    quote: 'A-1 真的不行，B-2 也一般，别买。',
    content_text: 'A-1 真的不行，B-2 也一般，别买。',
    kind: 'ascii-fallback',
  },
  {
    n: 5,
    path: '/question/920005/answer/5',
    title: '地毯上直接卡住',
    url: 'https://www.zhihu.com/question/920005/answer/5',
    quote: '用了三个月，扫地机器人一到地毯就卡住 😭，每次都要手动救它；折扣 50% off #后悔 & 维修。',
    content_text: '用了三个月，扫地机器人一到地毯就卡住 😭，每次都要手动救它；折扣 50% off #后悔 & 维修。',
    kind: 'emoji',
    expected: '扫地机器人一到地毯就卡住 😭',
  },
  {
    n: 6,
    path: '/question/920006/answer/6',
    title: '短原话，没有可用片段',
    url: 'https://www.zhihu.com/question/920006/answer/6',
    quote: '……贵……',
    content_text: '……贵……',
    kind: 'too-short',
  },
  {
    n: 7,
    path: '/question/920007/answer/7',
    title: '全是标点的原话',
    url: 'https://www.zhihu.com/question/920007/answer/7',
    quote: '……——……——……',
    content_text: '……——……——……',
    kind: 'punctuation-only',
  },
  {
    n: 8,
    path: '/question/920008/answer/8',
    title: '坏字节原话（非法代理项）',
    url: 'https://www.zhihu.com/question/920008/answer/8',
    quote: `用了半年以后才发现这个问题${BAD_RUNE_MARKER}真的很烦人`,
    content_text: `用了半年以后才发现这个问题${BAD_RUNE_MARKER}真的很烦人`,
    kind: 'lone-surrogate',
  },
];

const FRAGMENT_PUNCT_RE =
  /[，。！？、；：,.!?;:"'“”‘’「」『』（）()《》〈〉【】\[\]{}…—–\-·~`@#$%^&*+=|\\/<>]/u;

function fragmentFixtureCards() {
  // A long preface pushes the highlighted quote below the reader fold, so the
  // centered smooth scroll is actually exercised instead of being a no-op.
  const preface = '原帖正文的前置段落，用来说明来源与背景。'.repeat(24);
  return FRAGMENT_CARDS.map((card) => ({
    n: card.n,
    evidence_id: `QA_F${card.n}_S1`,
    source_id: `QA_F${card.n}`,
    option: '',
    title: card.title,
    url: card.url,
    source_type: 'zhihu',
    source_kind: 'zhihu_argument',
    quote: card.quote,
    content_text: card.kind === 'clause' ? `${preface}${card.quote}结尾补充一句。` : card.content_text,
    summary: `片段夹具 ${card.n}。`,
    author: '夹具作者',
    votes: 12,
    year: 2026,
    created_at: '2026-04-01T10:00:00+08:00',
    comments: [],
  }));
}

async function runReaderTextFragment(runtime, base) {
  const tag = 'fragment-1440';
  let session = null;
  try {
    session = await newSession(runtime);
    const { page, diag, audit } = session;

    // A real mock search first gives us a complete decision record; the fixture
    // then only replaces the evidence list (web/ is never modified).
    await searchCase(page, mockUrl(base, {}, ''), BUY_TEXT);
    const state = await readState(page);
    const decision = latestDecision(state);
    if (!decision) throw new Error('no decision to base the fragment fixture on');
    const fixture = JSON.parse(JSON.stringify(decision));
    fixture.id = 'qa_fragment_fixture';
    fixture.text = '扫地机器人原话片段夹具';
    fixture.createdAt = new Date().toISOString();
    fixture.search.cards = fragmentFixtureCards();
    fixture.search.regret = [
      {
        id: 'qa_fragment_point',
        option: '',
        title: '片段夹具后悔点',
        detail: '夹具后悔点正文。',
        citations: [1],
        evidence_ids: ['QA_F1_S1'],
        support_reason: '夹具。',
        user_match: 'hit',
        match_reason: '夹具。',
      },
    ];
    fixture.search.plan = { decision_mode: 'buy_or_not', core_entity: '扫地机器人', options: [] };
    fixture.search.summary = '夹具摘要：只用来验证原话片段，不参与结论。';
    fixture.search.status = 'done';
    fixture.search.done = { evidence_count: FRAGMENT_CARDS.length, decision_mode: 'buy_or_not' };
    const fixtureState = { v: 1, decisions: { [fixture.id]: fixture } };
    // Card 8 needs a lone surrogate: substitute it inside the browser so the
    // JSON transport between Node and Chrome stays well-formed.
    await page.evaluate(
      ({ payload, marker }) => {
        const raw = JSON.stringify(payload).split(marker).join(String.fromCharCode(0xd800));
        sessionStorage.setItem('fzs.state.v1', raw);
      },
      { payload: fixtureState, marker: BAD_RUNE_MARKER },
    );

    await page.goto(mockUrl(base, { fixture: 'fragment' }, `#/search/${fixture.id}`), {
      waitUntil: 'domcontentloaded',
      timeout: 20000,
    });
    await page.waitForFunction(
      (count) =>
        Boolean(document.querySelector('#top-regret-title')) &&
        document.querySelectorAll('.evidence-card:not(.is-skeleton)').length === count,
      FRAGMENT_CARDS.length,
      { timeout: 15000 },
    );
    await page.waitForTimeout(250);
    suite.check(
      (await page.locator('.evidence-card:not(.is-skeleton)').count()) === FRAGMENT_CARDS.length,
      `${tag}: all ${FRAGMENT_CARDS.length} adversarial quote cards render`,
      `${await page.locator('.evidence-card:not(.is-skeleton)').count()}`,
    );
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.waitForTimeout(150);
    await shot(page, 'text-fragment-cards-1440.png', 'v0.6 text-fragment fixture cards, 1440');

    // Open the reader on every card and capture the real window.open() URL.
    const observed = [];
    for (const card of FRAGMENT_CARDS) {
      await openCardReader(page, card.n);
      const label = ((await page.locator('#reader-sidecar-label').textContent()) || '').trim();
      const before = await sidecarCallCount(page);
      await page.click('#reader-sidecar-open');
      await page.waitForTimeout(150);
      const call = await lastSidecarCall(page);
      observed.push({ card, label, call, opened: (await sidecarCallCount(page)) > before });
      await closeReader(page);
    }

    suite.check(
      observed.every((item) => item.opened && item.call),
      `${tag}: every card opens the named zhihu sidecar window (no throw)`,
      observed.filter((item) => !item.opened || !item.call).map((item) => `#${item.card.n}`).join(','),
    );
    suite.check(
      observed.every((item) => item.label === '在右侧附属窗口打开知乎原页（保持登录态）'),
      `${tag}: every sidecar button keeps the exact zhihu label`,
      observed.find((item) => item.label !== '在右侧附属窗口打开知乎原页（保持登录态）')?.label || '',
    );
    suite.check(
      observed.every((item) => item.call?.name === 'fanzhesou_zhihu_sidecar'),
      `${tag}: the fragment sidecar reuses the named zhihu window`,
      observed.map((item) => item.call?.name).join(','),
    );
    const reusedWindow = await page.evaluate(() => {
      const win = (window.__fzsSidecarWins || {})['fanzhesou_zhihu_sidecar'];
      return win ? { opens: win.opens, features: win.features } : null;
    });
    suite.check(
      reusedWindow?.opens === FRAGMENT_CARDS.length,
      `${tag}: all ${FRAGMENT_CARDS.length} fragments reuse one named window (no window spam)`,
      JSON.stringify(reusedWindow),
    );
    suite.check(
      Boolean(reusedWindow) && /resizable=yes/.test(reusedWindow.features) && /scrollbars=yes/.test(reusedWindow.features),
      `${tag}: the sidecar keeps its resizable/scrollbars feature string`,
      reusedWindow?.features || '',
    );

    const expectations = new Map(FRAGMENT_CARDS.map((card) => [card.n, card]));
    for (const item of observed) {
      const card = expectations.get(item.card.n);
      const label = `${tag} #${card.n} (${card.kind})`;
      if (!item.call) continue;
      const { parsed, hash, hasFragment, encoded, decoded } = fragmentOf(item.call.url);
      const native = nativeQuoteText(card.quote.split(BAD_RUNE_MARKER).join(''));
      const withoutPunctuation = native.replace(/[^\p{L}\p{N}\s]/gu, '');

      suite.check(
        parsed.protocol === 'https:' && parsed.hostname === 'www.zhihu.com' && parsed.pathname === card.path,
        `${label}: sidecar URL targets the real zhihu https page`,
        parsed.href,
      );
      suite.check(
        (hash.match(/#/g) || []).length <= 1 && (hasFragment || hash === ''),
        `${label}: the URL fragment is either one text directive or absent`,
        hash.slice(0, 60),
      );

      if (!hasFragment) {
        suite.check(
          ['too-short', 'punctuation-only', 'lone-surrogate'].includes(card.kind),
          `${label}: a fragment-less URL only appears for a deliberately unusable quote`,
          card.kind,
        );
        suite.check(parsed.href.endsWith(card.path) || parsed.search === '', `${label}: degraded URL stays the clean original page`, parsed.href);
        if (card.kind === 'lone-surrogate') {
          suite.check(true, `${label}: malformed text degrades to the plain URL instead of throwing`, hash);
        }
        continue;
      }

      suite.check(
        native.includes(decoded),
        `${label}: the fragment is a native contiguous slice of the quote (never fabricated)`,
        decoded.slice(0, 40),
      );
      suite.check(decoded.length > 0 && !decoded.includes('\uFFFD'), `${label}: the fragment survives encoding intact`, decoded.slice(0, 40));
      suite.check(
        !/%(?![0-9A-Fa-f]{2})/.test(encoded) && !/[\s]/.test(encoded),
        `${label}: the raw directive value is fully percent-encoded`,
        encoded.slice(0, 60),
      );

      if (card.kind === 'clause') {
        suite.check(decoded === card.expected, `${label}: picks the longest clean clause verbatim`, decoded);
        suite.check(!FRAGMENT_PUNCT_RE.test(decoded), `${label}: the chosen clause carries no punctuation`, decoded);
        suite.check(Array.from(decoded).length >= 10 && Array.from(decoded).length <= 24, `${label}: the clause is 10-24 runes`, `${Array.from(decoded).length}`);
        suite.check(parsed.search === '', `${label}: utm/share tracking params are stripped from the sidecar URL`, parsed.search);
      }

      if (card.kind === 'punct-fallback') {
        suite.check(decoded === native, `${label}: keeps the native quote when no clean clause exists`, decoded);
        suite.check(FRAGMENT_PUNCT_RE.test(decoded), `${label}: the fallback keeps native punctuation`, decoded);
        suite.check(
          decoded !== withoutPunctuation && !withoutPunctuation.includes(decoded),
          `${label}: the fallback is not a punctuation-stripped concatenation`,
          withoutPunctuation,
        );
      }

      if (card.kind === 'newline') {
        suite.check(decoded === card.expected, `${label}: the newline quote still yields the clean clause`, decoded);
        suite.check(!/[\r\n]/.test(decoded), `${label}: no raw newline leaks into the fragment`, decoded);
        suite.check(encoded.includes('%20'), `${label}: the in-clause space is percent-encoded`, encoded);
      }

      if (card.kind === 'ascii-fallback') {
        suite.check(decoded.includes('-') && decoded.includes(' '), `${label}: fixture really carries ascii hyphen/space`, decoded);
        suite.check(decoded === native, `${label}: the fallback is the native quote, not a re-split of it`, decoded);
        suite.check(encoded.includes('%2D'), `${label}: the ascii hyphen is percent-encoded (never a directive delimiter)`, encoded);
        suite.check(!encoded.includes('-'), `${label}: no bare hyphen reaches the directive value`, encoded);
      }

      if (card.kind === 'emoji') {
        suite.check(decoded === card.expected, `${label}: the emoji quote yields its clean clause`, decoded);
        suite.check(decoded.includes('😭'), `${label}: the emoji stays inside the fragment`, decoded);
        suite.check(encoded.includes('%F0%9F%98%AD'), `${label}: the emoji is percent-encoded`, encoded);
        suite.check(!decoded.includes('#') && !decoded.includes('&'), `${label}: reserved characters never join the directive`, decoded);
      }
    }

    // Authoritative in-app reader behaviour: centered smooth scroll + the twice
    // blinking terracotta mark.
    await openCardReader(page, 1);
    await page.waitForTimeout(800);
    const readerFx = await page.evaluate(() => {
      const mark = document.querySelector('#reader-body mark.fzs-quote-flash');
      const body = document.querySelector('#reader-body');
      const style = mark ? getComputedStyle(mark) : null;
      const rect = mark ? mark.getBoundingClientRect() : null;
      const bodyRect = body ? body.getBoundingClientRect() : null;
      const calls = (window.__fzsScrollCalls || []).slice();
      return {
        animation: style ? style.animationName : '',
        iterations: style ? style.animationIterationCount : '',
        scroll: calls.length ? calls[calls.length - 1] : null,
        markText: mark ? String(mark.textContent || '').trim() : '',
        inView: Boolean(rect && bodyRect && rect.top >= bodyRect.top - 2 && rect.bottom <= bodyRect.bottom + 2),
        scrollTop: body ? body.scrollTop : 0,
      };
    });
    suite.check(
      readerFx.animation === 'fzsFlash' && readerFx.iterations === '2',
      `${tag}: the quote mark blinks twice with fzsFlash`,
      `${readerFx.animation}/${readerFx.iterations}`,
    );
    suite.check(
      Boolean(readerFx.scroll) && readerFx.scroll.block === 'center' && readerFx.scroll.behavior === 'smooth',
      `${tag}: the reader centers the quote with a smooth scroll`,
      JSON.stringify(readerFx.scroll),
    );
    suite.check(readerFx.scrollTop > 0, `${tag}: the reader really scrolled to the quote`, `${readerFx.scrollTop}`);
    suite.check(
      readerFx.markText === nativeQuoteText(FRAGMENT_CARDS[0].quote),
      `${tag}: the highlighted mark is the native quote verbatim`,
      readerFx.markText.slice(0, 40),
    );
    suite.check(readerFx.inView, `${tag}: the highlighted quote lands inside the reader viewport`, JSON.stringify(readerFx));
    const readerWideOverflow = await overflowSnapshot(page);
    suite.check(overflowOk(readerWideOverflow), `${tag}: 1440 reader keeps the page overflow-free`, JSON.stringify(readerWideOverflow));
    await shot(page, 'text-fragment-reader-1440.png', 'v0.6 reader sidecar text fragment, 1440');
    await closeReader(page);

    // 400px: the same reader/sidecar path stays overflow-free.
    await page.setViewportSize({ width: 400, height: 844 });
    await page.waitForTimeout(350);
    const resultOverflow = await overflowSnapshot(page);
    suite.check(overflowOk(resultOverflow), `${tag}: 400 fragment result has no horizontal overflow`, JSON.stringify(resultOverflow));
    await openCardReader(page, 1);
    await page.waitForTimeout(500);
    const mobileFit = await page.evaluate(() => {
      const body = document.querySelector('#reader-body');
      const reader = document.querySelector('#reader');
      return {
        docScroll: document.documentElement.scrollWidth,
        docClient: document.documentElement.clientWidth,
        bodyScroll: body ? body.scrollWidth : 0,
        bodyClient: body ? body.clientWidth : 0,
        readerWidth: reader ? reader.getBoundingClientRect().width : 0,
        viewport: window.innerWidth,
        markCount: document.querySelectorAll('#reader-body mark.fzs-quote-flash').length,
      };
    });
    suite.check(mobileFit.docScroll <= mobileFit.docClient + 1, `${tag}: 400 reader keeps the page overflow-free`, `${mobileFit.docScroll}/${mobileFit.docClient}`);
    suite.check(mobileFit.bodyScroll <= mobileFit.bodyClient + 1, `${tag}: 400 reader body has no horizontal overflow`, `${mobileFit.bodyScroll}/${mobileFit.bodyClient}`);
    suite.check(mobileFit.readerWidth <= mobileFit.viewport + 1, `${tag}: 400 reader fits the viewport`, `${Math.round(mobileFit.readerWidth)}/${mobileFit.viewport}`);
    suite.check(mobileFit.markCount === 1, `${tag}: 400 reader still flashes exactly one mark`, `${mobileFit.markCount}`);
    await shot(page, 'text-fragment-reader-400.png', 'v0.6 reader sidecar text fragment, 400');
    await closeReader(page);

    await verifyClean(tag, page, diag, audit);
  } catch (error) {
    suite.fail(`${tag}: flow completed`, messageOf(error));
    await safeShot(session?.page, 'fragment-1440-error.png', 'text fragment 1440 error');
  } finally {
    if (session) await session.context.close().catch(() => {});
  }
}

// ---------------------------------------------------------------------------
// 6. Non-consumer (career/academic) guide accuracy
// ---------------------------------------------------------------------------

async function runCareerResult(runtime, base) {
  const tag = 'career-1440';
  let session = null;
  try {
    session = await newSession(runtime);
    const { page, diag, audit } = session;
    const questions = await searchCase(page, mockUrl(base, {}, ''), CAREER_TEXT);
    suite.check(questions.length >= 2 && questions.length <= 3, `${tag}: clarify returns 2-3 questions`, `${questions.length}`);

    const state = await readState(page);
    const decision = latestDecision(state);
    suite.check(Boolean(decision), `${tag}: career decision persisted in session state`, '');
    if (!decision) throw new Error('career decision missing after mock search');
    const baseline = JSON.parse(JSON.stringify(decision));

    const top = await topCards(page);
    suite.check(top.length === 1, `${tag}: career result renders one top card`, `${top.length}`);
    suite.check(
      ((await page.locator('#top-regret-title').textContent()) || '').trim() === '你最可能后悔的点',
      `${tag}: career top heading stays 你最可能后悔的点`,
      ((await page.locator('#top-regret-title').textContent()) || '').trim(),
    );
    const quoteTitle = await page.evaluate(() => String(document.querySelector('#quote-title')?.textContent || '').trim());
    suite.check(quoteTitle === '知乎用户的后悔点', `${tag}: career quote section title is 知乎用户的后悔点`, quoteTitle);
    suite.check((await page.locator('.quote-group').count()) === 0, `${tag}: career page never renders 选…的后悔点 groups`, '');
    assertNoBannedWords(tag, await bodyText(page));
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.waitForTimeout(150);
    await shot(page, 'career-result-1440.png', 'v0.6 career result page, 1440');

    // Future-self chat: non-consumer guide, one backend branch, no suggestions.
    await openChat(page);
    const tabs = await branchTabs(page);
    suite.check(
      tabs.length === 1 && tabs[0].branch === 'default',
      `${tag}: career chat keeps the single backend default branch`,
      tabs.map((tab) => `${tab.branch}:${tab.text}`).join(','),
    );
    const guide = ((await page.locator('.chat-intro .serif').textContent()) || '').trim();
    suite.check(guide === CAREER_GUIDE, `${tag}: career opening guide is the non-consumer variant`, guide);
    suite.check(!guide.includes('想买'), `${tag}: career opening guide never says 想买`, guide);
    const suggestionCount = await page.evaluate(
      () => document.querySelectorAll('.suggest-chip, .suggest-row, [class*="suggest"]').length,
    );
    suite.check(suggestionCount === 0, `${tag}: career chat has no quick-suggestion bubbles`, `${suggestionCount}`);
    const chatText = await page.evaluate(() => String(document.querySelector('.future-view')?.innerText || ''));
    suite.check(!chatText.includes('想买'), `${tag}: career chat chrome never says 想买`, '');
    await shot(page, 'career-guide-1440.png', 'v0.6 career non-consumer opening guide, 1440');

    await page.fill('#chat-input', '我最担心辞职后收入断了，还有机会成本');
    await page.click('#chat-send');
    await page.waitForFunction(() => document.querySelectorAll('.assistant-meta').length >= 1, null, { timeout: 20000 });
    await page.waitForTimeout(250);
    const afterReply = await page.evaluate(() => String(document.querySelector('.future-view')?.innerText || ''));
    suite.check(afterReply.includes('我最担心辞职后收入断了'), `${tag}: career user message rendered`, '');
    suite.check(!afterReply.includes('想买'), `${tag}: career reply path never says 想买`, '');
    suite.check(
      (await page.locator('.suggest-chip').count()) === 0,
      `${tag}: no suggestion bubbles appear after a career reply`,
      '',
    );

    // plan.category=career must beat consumer keywords in the decision text.
    const categoryFixture = JSON.parse(JSON.stringify(baseline));
    categoryFixture.id = 'qa_career_category';
    categoryFixture.text = '预算 30 万，要不要换城市生活？';
    categoryFixture.createdAt = new Date().toISOString();
    categoryFixture.search = {
      ...categoryFixture.search,
      plan: { ...categoryFixture.search.plan, decision_mode: 'buy_or_not', core_entity: '城市选择', category: 'career', options: [] },
    };
    await page.evaluate((payload) => sessionStorage.setItem('fzs.state.v1', JSON.stringify(payload)), {
      v: 1,
      decisions: { [categoryFixture.id]: categoryFixture },
    });
    await page.goto(mockUrl(base, { fixture: 'career' }, `#/search/${categoryFixture.id}`), {
      waitUntil: 'domcontentloaded',
      timeout: 20000,
    });
    await page.waitForFunction(
      () => Boolean(document.querySelector('#top-regret-title')) && document.querySelectorAll('.evidence-card:not(.is-skeleton)').length > 0,
      null,
      { timeout: 15000 },
    );
    await openChat(page);
    const categoryGuide = ((await page.locator('.chat-intro .serif').textContent()) || '').trim();
    suite.check(categoryGuide === CAREER_GUIDE, `${tag}: plan.category=career wins over the 预算 keyword`, categoryGuide);
    suite.check(!categoryGuide.includes('想买'), `${tag}: category-driven guide never says 想买`, categoryGuide);

    await page.setViewportSize({ width: 400, height: 844 });
    await page.waitForTimeout(350);
    const overflow = await overflowSnapshot(page);
    suite.check(overflowOk(overflow), `${tag}: 400 career chat has no horizontal overflow`, JSON.stringify(overflow));
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.waitForTimeout(150);
    await shot(page, 'career-guide-400.png', 'v0.6 career non-consumer guide, 400');

    await verifyClean(tag, page, diag, audit);
  } catch (error) {
    suite.fail(`${tag}: flow completed`, messageOf(error));
    await safeShot(session?.page, 'career-1440-error.png', 'career 1440 error');
  } finally {
    if (session) await session.context.close().catch(() => {});
  }
}

// ---------------------------------------------------------------------------
// 4. v0.5 regressions: quota 402 + BYOK retry, stop/retry
// ---------------------------------------------------------------------------

async function runQuota402(runtime, base) {
  const tag = 'quota-402-1440';
  let session = null;
  try {
    session = await newSession(runtime);
    const { page, diag, audit } = session;
    await page.goto(mockUrl(base, { quota: '0' }, '#/home'), { waitUntil: 'domcontentloaded', timeout: 20000 });
    await page.waitForSelector('#composer-input', { timeout: 15000 });
    await page.waitForFunction(() => (document.querySelector('#quota-chip') || {}).textContent?.includes('0/2'), null, {
      timeout: 10000,
    });
    suite.check(((await page.locator('#quota-chip').textContent()) || '').includes('免费 0/2'), `${tag}: quota chip starts at 免费 0/2`, '');
    await clarifyAndSubmit(page, '预算三千，想买一台带基站的扫地机器人');
    await page.waitForSelector('#quota-dialog[open]', { timeout: 20000 });
    const quotaCopy = ((await page.locator('#quota-message').textContent()) || '').trim();
    suite.check(
      quotaCopy === '免费体验已用完，填入你的 DeepSeek Key 可继续；不占免费次数，DeepSeek 费用由你的账户承担，知乎检索仍使用站方额度',
      `${tag}: 402 dialog uses the canonical quota message`,
      quotaCopy,
    );
    const unlimitedHits = await page.evaluate(() => {
      const text = [document.body.innerText, ...[...document.querySelectorAll('dialog')].map((dialog) => dialog.innerText)].join('\n');
      return ['BYOK · 无限', '不限次数', '继续无限使用', '无限'].filter((word) => text.includes(word));
    });
    suite.check(unlimitedHits.length === 0, `${tag}: no BYOK/unlimited wording anywhere`, unlimitedHits.join(','));
    await shot(page, 'quota-402-1440.png', 'v0.5 quota 402 regression, 1440');
    await page.click('#quota-open-key');
    await page.waitForSelector('#key-dialog[open]', { timeout: 8000 });
    await page.fill('#key-input', FAKE_KEY);
    await page.click('#key-save');
    await page.waitForFunction(() => (document.querySelector('#quota-chip') || {}).textContent?.includes('自带 Key'), null, {
      timeout: 10000,
    });
    suite.check(
      (await page.evaluate(() => localStorage.getItem('fzs.deepseekKey'))) === FAKE_KEY,
      `${tag}: BYOK key is stored locally after the 402`,
      '',
    );
    await page.waitForFunction(() => {
      const button = document.querySelector('#retry-search');
      return button && !button.hidden;
    }, null, { timeout: 8000 });
    await page.click('#retry-search');
    await waitForResult(page);
    suite.check((await page.locator('.evidence-card:not(.is-skeleton)').count()) >= 3, `${tag}: BYOK retry completes the search`, '');
    suite.check(((await page.locator('#quota-chip').textContent()) || '').includes('自带 Key'), `${tag}: quota chip switches to 自带 Key`, '');
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.waitForTimeout(150);
    await shot(page, 'quota-byok-result-1440.png', 'v0.5 quota 402 -> BYOK retry result, 1440');
    await verifyClean(tag, page, diag, audit);
  } catch (error) {
    suite.fail(`${tag}: flow completed`, messageOf(error));
    await safeShot(session?.page, 'quota-402-1440-error.png', 'quota 402 error');
  } finally {
    if (session) await session.context.close().catch(() => {});
  }
}

async function runStopAbort(runtime, base) {
  const tag = 'stop-1440';
  let session = null;
  try {
    session = await newSession(runtime);
    const { page, diag, audit } = session;
    await page.goto(mockUrl(base, {}, '#/home'), { waitUntil: 'domcontentloaded', timeout: 20000 });
    await page.waitForSelector('#composer-input', { timeout: 15000 });
    await clarifyAndSubmit(page, '想买扫地机器人，但担心用两个月就闲置');
    await page.waitForURL(/#\/search\//, { timeout: 15000 });
    await page.waitForFunction(() => document.querySelectorAll('.evidence-card:not(.is-skeleton)').length >= 1, null, {
      timeout: 20000,
    });
    suite.check(await page.locator('#stop-search').isVisible(), `${tag}: stop control is visible while streaming`, '');
    await page.click('#stop-search');
    await page.waitForFunction(
      () => (document.querySelector('#search-status')?.textContent || '').includes('已停止'),
      null,
      { timeout: 8000 },
    );
    suite.check(await page.locator('#retry-search').isVisible(), `${tag}: retry is available after stopping`, '');
    suite.check(
      ((await page.locator('.notice').first().textContent()) || '').includes('已停止'),
      `${tag}: stopped search explains retained quotes`,
      ((await page.locator('.notice').first().textContent()) || '').trim().slice(0, 80),
    );
    suite.check(
      (await page.locator('.evidence-card:not(.is-skeleton)').count()) >= 1,
      `${tag}: stopped search retains quotes already received`,
      '',
    );
    await page.waitForFunction(() => (document.querySelector('#quota-chip') || {}).textContent?.includes('1/2'), null, {
      timeout: 10000,
    });
    suite.check(
      ((await page.locator('#quota-chip').textContent()) || '').includes('免费 1/2'),
      `${tag}: stopping keeps one free charge consumed`,
      ((await page.locator('#quota-chip').textContent()) || '').trim(),
    );
    await page.locator('.evidence-card:not(.is-skeleton)').first().scrollIntoViewIfNeeded();
    await page.waitForTimeout(150);
    await shot(page, 'stop-aborted-1440.png', 'v0.5 stop/abort regression, 1440');
    await page.click('#retry-search');
    await waitForResult(page);
    suite.check((await page.locator('.evidence-card:not(.is-skeleton)').count()) >= 3, `${tag}: retry completes the same decision`, '');
    suite.check(
      ((await page.locator('#quota-chip').textContent()) || '').includes('免费 1/2'),
      `${tag}: retry does not double-charge the free quota`,
      ((await page.locator('#quota-chip').textContent()) || '').trim(),
    );
    const body = await bodyText(page);
    assertNoBannedWords(tag, body);
    const overflow = await overflowSnapshot(page);
    suite.check(overflowOk(overflow), `${tag}: stopped/retried result has no horizontal overflow`, JSON.stringify(overflow));
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.waitForTimeout(150);
    await shot(page, 'stop-retry-1440.png', 'v0.5 stop -> retry result, 1440');
    await verifyClean(tag, page, diag, audit);
  } catch (error) {
    suite.fail(`${tag}: flow completed`, messageOf(error));
    await safeShot(session?.page, 'stop-1440-error.png', 'stop/abort error');
  } finally {
    if (session) await session.context.close().catch(() => {});
  }
}

// ---------------------------------------------------------------------------
// Main
// ---------------------------------------------------------------------------

function writeResults(runtime) {
  const counts = suite.counts;
  const file = path.join(EVIDENCE_DIR, 'results-browser-v06.json');
  const payload = {
    suite: suite.name,
    contract_version: 'v0.6',
    mode: 'mock-only (zero-billable)',
    browser: runtime ? runtime.version : null,
    chrome_executable: runtime ? relPath(runtime.executablePath) : null,
    started_at: suite.startedAt,
    finished_at: new Date().toISOString(),
    duration_ms: Date.now() - suite.startedMs,
    counts,
    checks: suite.items,
    artifacts: suite.artifacts,
  };
  fs.writeFileSync(file, `${JSON.stringify(payload, null, 2)}\n`, 'utf8');
  suite.addArtifact(file, 'machine-readable v0.6 browser results');
  console.log(`WROTE ${relPath(file)}`);
  console.log(`\nRESULT: ${counts.pass} passed, ${counts.fail} failed`);
  if (counts.pending) console.log(`PENDING: ${counts.pending}`);
  return file;
}

async function main() {
  let server = null;
  let runtime = null;
  try {
    server = await startStaticServer(WEB_DIR);
    runtime = await launchQaBrowser();
    // `extra` must be an object: passing a path string here spread its characters
    // into the saved JSON instead of recording the executable.
    suite.pass('chrome: version', runtime.version, { chrome_executable: relPath(runtime.executablePath) });
    console.log(`Chrome: ${runtime.version}`);
    console.log(`Base:   ${server.base} (static web/ only)`);

    const base = server.base;
    await runWelcomeDesktop(runtime, base);
    await runWelcomeMobile(runtime, base);
    await runWelcomeOauth(runtime, base);
    await runBuyResult(runtime, base);
    await runCompareResult(runtime, base);
    await runOrderingFixture(runtime, base);
    await runLegacySummary(runtime, base);
    await runReaderTextFragment(runtime, base);
    await runCareerResult(runtime, base);
    await runQuota402(runtime, base);
    await runStopAbort(runtime, base);
  } catch (error) {
    suite.fail('runner: infrastructure', messageOf(error));
    console.error(error);
  } finally {
    if (runtime) await runtime.browser.close().catch(() => {});
    if (server) await new Promise((resolve) => server.server.close(() => resolve()));
  }

  writeResults(runtime);
  if (suite.counts.fail > 0) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error);
  try {
    writeResults(null);
  } catch {
    console.log(`RESULT: ${suite.counts.pass} passed, ${suite.counts.fail} failed`);
  }
  process.exitCode = 1;
});

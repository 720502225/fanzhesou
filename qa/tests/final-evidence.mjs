#!/usr/bin/env node
// Final 30-second evidence capture: fresh-profile home/community/400 + mock
// 402/BYOK/citation-footer. No billable backend calls (mock mode for UI flow).
import path from 'node:path';
import { Checks, EVIDENCE_DIR, sleep } from '../lib/util.mjs';
import {
  collectDiagnostics,
  installSidecarStub,
  launchBrowser,
  loadPlaywright,
  noHorizontalOverflow,
  overflowOk,
  screenshot,
} from '../lib/browser.mjs';

const BASE = process.env.QA_BASE || 'http://127.0.0.1:8080';
const checks = new Checks('final-evidence', { started: new Date().toISOString() });
const summary = {};

async function main() {
  const pw = loadPlaywright();
  const { browser, executablePath } = await launchBrowser(pw);
  summary.executable = executablePath;

  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' });
  const page = await context.newPage();
  const diag = collectDiagnostics(page);
  await page.goto(`${BASE}/`, { waitUntil: 'domcontentloaded' });
  await page.waitForSelector('.hot-card', { timeout: 20000 });
  await sleep(400);
  const home = await page.evaluate(() => ({
    hot: document.querySelectorAll('.hot-card').length,
    quick: document.querySelectorAll('.quick-chip').length,
    quota: document.querySelector('#quota-chip')?.textContent?.trim(),
    width: document.querySelector('.view')?.getBoundingClientRect().width,
    frames: window.frames.length,
    iframes: document.querySelectorAll('iframe').length,
    overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth,
  }));
  checks.check(home.hot === 5, 'home: 5 hot cards', String(home.hot));
  checks.check(home.quick === 3, 'home: 3 evergreen quick chips', String(home.quick));
  checks.check(/免费\s*2\/2/.test(home.quota || ''), 'home: fresh quota 2/2', home.quota);
  checks.check(home.width === 760, 'home: centered 760', String(home.width));
  checks.check(home.frames === 0 && home.iframes === 0, 'home: no iframe');
  checks.check(home.overflow <= 1, 'home: no overflow');
  await screenshot(page, checks, 'final-home-1440.png', { note: 'final frozen build home 5+3, fresh profile' });
  summary.home = home;

  await page.goto(`${BASE}/#/community`, { waitUntil: 'domcontentloaded' });
  await page.waitForFunction(() => document.querySelectorAll('.feedback-card').length === 3, null, { timeout: 20000 });
  const stats = await page.locator('.stat-value').allTextContents();
  checks.check(stats[0]?.trim() === '3' && stats[2]?.trim() === '¥3,133', 'community: unfiltered 3 / ¥3,133', stats.join('/'));
  await screenshot(page, checks, 'final-community-1440.png', { note: 'final community unfiltered 3 rows, real stats' });
  summary.community = stats;

  await page.setViewportSize({ width: 400, height: 844 });
  await page.goto(`${BASE}/`, { waitUntil: 'domcontentloaded' });
  await page.waitForSelector('#composer-input', { timeout: 20000 });
  await sleep(250);
  const mobile = await noHorizontalOverflow(page);
  checks.check(overflowOk(mobile), '400 home: no overflow', `${mobile.scrollWidth}/${mobile.clientWidth}`);
  await screenshot(page, checks, 'final-home-400.png', { note: 'final frozen build home 400' });
  summary.mobile = mobile;
  checks.check(diag.consoleErrors.length === 0, 'real UI: no console errors', diag.consoleErrors.slice(0, 3).join(' | '));
  await context.close();

  // Mock-mode 402/BYOK/citation footer using the frozen backend's own static files.
  const mock = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' });
  await installSidecarStub(mock);
  const mp = await mock.newPage();
  const md = collectDiagnostics(mp);
  await mp.goto(`${BASE}/?mock=1&quota=0#/home`, { waitUntil: 'domcontentloaded' });
  await mp.waitForSelector('#composer-input', { timeout: 20000 });
  await mp.fill('#composer-input', '预算4000元，家里养猫，想买一台带基站的扫地机器人，值不值得？');
  await mp.click('#composer-submit');
  await mp.waitForSelector('#clarify-form', { timeout: 15000 });
  const qs = await mp.locator('.clarify-q').count();
  for (let i = 0; i < qs; i += 1) await mp.locator('.clarify-q').nth(i).locator('.chip').first().click();
  await mp.click('#clarify-submit');
  await mp.waitForSelector('#quota-dialog[open]', { timeout: 15000 });
  const quotaMsg = (await mp.locator('#quota-message').textContent())?.trim();
  checks.check(quotaMsg === '2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用', '402 mock: canonical message', quotaMsg);
  await mp.click('#quota-open-key');
  await mp.waitForSelector('#key-dialog[open]', { timeout: 5000 });
  await mp.fill('#key-input', 'sk-qa-final-ui-1234567890');
  await mp.click('#key-save');
  await mp.waitForFunction(() => /BYOK/.test(document.querySelector('#quota-chip')?.textContent || ''), null, { timeout: 10000 });
  await mp.waitForFunction(() => {
    const b = document.querySelector('#retry-search');
    return b && !b.hidden;
  }, null, { timeout: 5000 });
  await mp.click('#retry-search');
  await mp.waitForFunction(() => document.querySelectorAll('.evidence-card').length >= 6, null, { timeout: 30000 });
  const log = await mp.evaluate(() => window.__FZS_MOCK__.requestLog || []);
  const searches = log.filter((entry) => entry.path.endsWith('/search'));
  checks.check(searches.some((entry) => entry.hasKeyHeader), 'BYOK mock: header sent');
  checks.check(searches.every((entry) => !entry.keyInUrl && !entry.keyInBody), 'BYOK mock: key only in header');
  await screenshot(mp, checks, 'final-byok-1440.png', { note: 'final BYOK retry 1440 mock' });

  await mp.click('#to-future');
  await mp.waitForSelector('#chat-input', { timeout: 10000 });
  await mp.waitForFunction(() => Array.from(document.querySelectorAll('.suggest-chip')).some((b) => !b.disabled), null, { timeout: 10000 });
  await mp.locator('.suggest-chip:not([disabled])').first().click();
  await mp.waitForFunction(() => document.querySelectorAll('.assistant-meta').length >= 1, null, { timeout: 15000 });
  const footer = (await mp.locator('.assistant-meta').last().textContent())?.trim();
  checks.check(/引用 \d+ 条证据/.test(footer || '') && !/本轮没有引用/.test(footer || ''), 'citation footer: mock citations array shows 引用 N 条证据', footer);
  await mp.locator('.assistant-meta').last().scrollIntoViewIfNeeded();
  await screenshot(mp, checks, 'final-citation-footer-1440.png', { note: 'final citation footer after citations array fix (mock)' });
  summary.citation_footer = footer;
  summary.mock = { searches: searches.length, key_header: searches.some((entry) => entry.hasKeyHeader) };
  checks.check(md.consoleErrors.length === 0, 'mock UI: no console errors', md.consoleErrors.slice(0, 3).join(' | '));
  await mock.close();
  await browser.close();

  checks.meta.summary = summary;
  checks.write('results-final-evidence.json');
  if (checks.failed) {
    for (const item of checks.items.filter((entry) => entry.status === 'FAIL')) console.log(`FAILED  ${item.label}: ${item.detail}`);
    process.exitCode = 1;
  }
}

main().catch((error) => {
  console.error(error.stack || error.message || String(error));
  checks.fail('fatal: final evidence capture crashed', error);
  checks.write('results-final-evidence.json');
  process.exitCode = 1;
});

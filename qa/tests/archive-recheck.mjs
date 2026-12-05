#!/usr/bin/env node
// Targeted archive-rehydration recheck after F3's applyArchivePayload fix.
// Uses the anonymous cookie that owns decision 7ba43aca. No search/sim calls.
import {
  Checks,
  DEFAULT_BASE,
  EVIDENCE_DIR,
  sleep,
} from '../lib/util.mjs';
import {
  collectDiagnostics,
  installSidecarStub,
  launchBrowser,
  loadPlaywright,
  noHorizontalOverflow,
  overflowOk,
  screenshot,
} from '../lib/browser.mjs';

const BASE = process.env.QA_BASE || DEFAULT_BASE;
const UID = process.env.QA_UID || 'e63f117d-619d-4cd2-abe8-63d2915ee207';
const ID = process.env.QA_DECISION_ID || '7ba43aca-0206-42ad-a2ee-a7da5a8ffdc9';
const checks = new Checks('archive-recheck', { base: BASE, decision_id: ID });
const summary = {};

async function main() {
  const pw = loadPlaywright();
  const { browser } = await launchBrowser(pw);
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' });
  await installSidecarStub(context);
  await context.addCookies([{ name: 'fzs_uid', value: UID, domain: '127.0.0.1', path: '/', httpOnly: true, sameSite: 'Lax' }]);
  const page = await context.newPage();
  const diag = collectDiagnostics(page);

  await page.goto(`${BASE}/#/archive/${ID}`, { waitUntil: 'domcontentloaded' });
  await page.waitForSelector('#view-title', { timeout: 20000 });
  await page.waitForSelector('.archive-evidence li', { timeout: 20000 });
  await sleep(350);

  const info = await page.evaluate(() => ({
    title: document.querySelector('#view-title')?.textContent?.trim(),
    outcome: document.querySelectorAll('.outcome-badge.is-dissuaded').length,
    evidence: document.querySelectorAll('.archive-evidence li').length,
    regret: document.querySelectorAll('.regret-point').length,
    exitCells: document.querySelectorAll('.exit-cell').length,
    chatSummary: document.querySelector('.disclosure summary')?.textContent?.trim() || null,
    chatMessages: document.querySelectorAll('.disclosure-body > div').length,
    futureLabels: [...document.querySelectorAll('.disclosure-body .card-meta')].filter((el) => el.textContent.includes('未来的你')).length,
    userLabels: [...document.querySelectorAll('.disclosure-body .card-meta')].filter((el) => el.textContent.trim() === '你').length,
    feedbackSuccess: document.querySelectorAll('#feedback-success').length,
    feedbackForm: document.querySelectorAll('#feedback-form').length,
    iframes: document.querySelectorAll('iframe').length,
    frames: window.frames.length,
    overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth,
  }));
  checks.check(info.title === '决定档案', 'archive: title', info.title);
  checks.check(info.outcome === 1, 'archive: dissuaded badge', String(info.outcome));
  checks.check(info.evidence === 10, 'archive: 10 evidence rows', String(info.evidence));
  checks.check(info.regret === 4, 'archive: 4 regret points', String(info.regret));
  checks.check(info.exitCells === 3, 'archive: 3 exit-cost cells', String(info.exitCells));
  checks.check(info.chatMessages === 6, 'archive: 6 chat messages', `${info.chatMessages}; ${info.chatSummary}`);
  checks.check(info.futureLabels === 3, 'archive: 3 future-self replies mapped', String(info.futureLabels));
  checks.check(info.userLabels === 3, 'archive: 3 user messages', String(info.userLabels));
  checks.check(info.iframes === 0 && info.frames === 0, 'archive: no iframe');
  checks.check(info.overflow <= 1, 'archive: no horizontal overflow', String(info.overflow));
  await screenshot(page, checks, 'archive-fixed-1440.png', { note: 'archive rehydration fixed, 10/4/3/6' });

  await page.locator('.archive-evidence li button').first().click();
  await page.waitForFunction(() => document.querySelector('#reader')?.getAttribute('aria-hidden') === 'false', null, { timeout: 8000 });
  await sleep(250);
  const reader = await page.evaluate(() => ({
    content: document.querySelector('.reader-content')?.textContent?.trim().length || 0,
    iframes: document.querySelectorAll('iframe').length,
    frames: window.frames.length,
  }));
  checks.check(reader.content > 40, 'archive reader: real ContentText', String(reader.content));
  checks.check(reader.iframes === 0 && reader.frames === 0, 'archive reader: no iframe');
  await page.locator('#reader-sidecar-open').click();
  await sleep(150);
  const calls = await page.evaluate(() => window.__fzsSidecarCalls || []);
  checks.check(calls[0]?.name === 'fanzhesou_zhihu_sidecar', 'archive reader: sidecar named window', calls[0]?.name);
  await screenshot(page, checks, 'archive-fixed-reader-1440.png', { note: 'archive fixed reader 1440' });
  await page.locator('#reader-close').click();

  await page.setViewportSize({ width: 400, height: 844 });
  await page.goto(`${BASE}/#/archive/${ID}`, { waitUntil: 'domcontentloaded' });
  await page.waitForSelector('.archive-evidence li', { timeout: 20000 });
  await sleep(250);
  const sizes = await noHorizontalOverflow(page);
  checks.check(overflowOk(sizes), '400 archive: no horizontal overflow', `${sizes.scrollWidth}/${sizes.clientWidth}`);
  await screenshot(page, checks, 'archive-fixed-400.png', { note: 'archive fixed 400' });
  await page.locator('.archive-evidence li button').first().click();
  await page.waitForFunction(() => document.querySelector('.reader')?.classList.contains('is-sheet-open'), null, { timeout: 8000 });
  const sheet = await page.evaluate(() => {
    const r = document.querySelector('.reader').getBoundingClientRect();
    return { width: r.width, height: r.height, vw: innerWidth, vh: innerHeight, iframes: document.querySelectorAll('iframe').length, frames: window.frames.length };
  });
  checks.check(sheet.width >= sheet.vw - 2 && sheet.height >= sheet.vh - 2, '400 archive reader: sheet covers viewport', `${sheet.width}x${sheet.height}`);
  checks.check(sheet.iframes === 0 && sheet.frames === 0, '400 archive reader: no iframe');
  await screenshot(page, checks, 'archive-fixed-reader-400.png', { note: 'archive fixed reader 400' });

  checks.check(diag.consoleErrors.length === 0, 'archive: no console errors', diag.consoleErrors.slice(0, 3).join(' | '));
  checks.check(diag.pageErrors.length === 0, 'archive: no page errors', diag.pageErrors.slice(0, 3).join(' | '));
  checks.check(diag.failedRequests.length === 0, 'archive: no failed requests', diag.failedRequests.slice(0, 3).join(' | '));
  summary.archive = info;
  summary.reader = reader;
  summary.sheet = sheet;
  summary.console = { errors: diag.consoleErrors.length, page_errors: diag.pageErrors.length, failed: diag.failedRequests.length };
  checks.meta.summary = summary;
  checks.write('results-archive-recheck.json');
  await browser.close();
  if (checks.failed) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error.stack || error.message || String(error));
  checks.fail('archive recheck crashed', error);
  checks.write('results-archive-recheck.json');
  process.exitCode = 1;
});

// Target zero-billable UI check for the P1 display/contract question.
//
// Synthetic fixture only (NOT the real GPU card, NOT real Zhihu data):
// - card 1: quote deliberately outside content_text -> reader must render the
//   "摘录原句" fallback block with mark.fzs-quote-flash, then still render body.
// - card 2: quote inside content_text window -> reader must inline-highlight it.
//
// This validates web/app.js behaviour. The real backend card window fix is
// covered separately by overlay TestV03CardWindowLateQuote and cards_test.go.

import { Suite } from '../lib/common.mjs';
import { startMockBackend } from '../lib/mock-backend.mjs';
import { CASES } from '../lib/fixtures.mjs';
import { launchQaBrowser, installV03Init, diagnosticsFor, screenshot, evidenceSnapshot, readerSnapshot, waitForEvidence, clickFirst } from '../lib/page.mjs';

const caseData = CASES.lateQuote;
const QUOTE = caseData.cards[0].quote;

async function main() {
  const suite = new Suite('late-quote-ui', { synthetic: true, real_data: false, billable_calls: 0, note: 'UI fallback/inline fixture, not the real GPU card' });
  const mock = await startMockBackend();
  const runtime = await launchQaBrowser();
  const context = await runtime.browser.newContext({ viewport: { width: 1440, height: 900 } });
  await installV03Init(context);
  const page = await context.newPage();
  const diag = diagnosticsFor(page);
  try {
    await page.goto(`${mock.base}/`, { waitUntil: 'domcontentloaded', timeout: 20000 });
    await page.waitForSelector('#composer-input, textarea', { timeout: 10000 });
    await page.fill('#composer-input, textarea', caseData.text);
    await clickFirst(page, ['#composer-submit', '.composer-submit']);
    await page.waitForSelector('.clarify-q', { timeout: 15000 });
    const qCount = await page.locator('.clarify-q').count();
    for (let index = 0; index < qCount; index += 1) {
      const chip = page.locator('.clarify-q').nth(index).locator('.chip').first();
      if ((await chip.count()) > 0) await chip.click();
    }
    await clickFirst(page, ['#clarify-submit']);
    await waitForEvidence(page, 20000);
    const evidence = await evidenceSnapshot(page);
    suite.check(evidence.count === 3, 'synthetic: 3 cards', `${evidence.count}`);
    await screenshot(page, suite, 'v03-late-quote-cards-1440.png', 'synthetic late-quote cards');

    await clickFirst(page, ['[data-card-n="1"] .card-title', '[data-card-n="1"] [data-open-card]', '.evidence-card .card-title']);
    await page.waitForFunction(() => document.getElementById('reader')?.getAttribute('aria-hidden') === 'false', null, { timeout: 8000 });
    await page.waitForTimeout(500);
    const fallback = await page.evaluate((quote) => {
      const reader = document.getElementById('reader');
      const mark = reader?.querySelector('mark.fzs-quote-flash');
      const lead = reader?.querySelector('.reader-quote-lead');
      const content = reader?.querySelector('.reader-content');
      return {
        markText: mark ? String(mark.textContent || '').trim() : '',
        markInLead: Boolean(mark && lead && lead.contains(mark)),
        markInContent: Boolean(mark && content && content.contains(mark)),
        leadText: lead ? String(lead.textContent || '').trim() : '',
        contentLength: content ? String(content.textContent || '').length : 0,
        contentContainsQuote: content ? String(content.textContent || '').includes(quote) : false,
        scrollCalls: window.__fzsScrollCalls || [],
      };
    }, QUOTE);
    suite.check(fallback.markText === QUOTE, 'synthetic fallback: excerpt mark shows the quote', fallback.markText);
    suite.check(fallback.markInLead && !fallback.markInContent, 'synthetic fallback: quote displayed as 摘录原句 (not silently missing)', JSON.stringify({ inLead: fallback.markInLead, inContent: fallback.markInContent }));
    suite.check(fallback.contentLength > 0, 'synthetic fallback: body content still rendered', `${fallback.contentLength} chars`);
    suite.check(fallback.scrollCalls.some((call) => call.block === 'center' && call.behavior === 'smooth'), 'synthetic fallback: excerpt flashed with center smooth scroll');
    await screenshot(page, suite, 'v03-late-quote-fallback-1440.png', 'synthetic fallback excerpt');
    await clickFirst(page, ['#reader-close']);
    await page.waitForTimeout(250);

    await clickFirst(page, ['[data-card-n="2"] .card-title', '[data-card-n="2"] [data-open-card]', '.evidence-card .card-title']);
    await page.waitForFunction(() => document.getElementById('reader')?.getAttribute('aria-hidden') === 'false', null, { timeout: 8000 });
    await page.waitForTimeout(500);
    const inline = await page.evaluate(() => {
      const reader = document.getElementById('reader');
      const mark = reader?.querySelector('mark.fzs-quote-flash');
      const lead = reader?.querySelector('.reader-quote-lead');
      const content = reader?.querySelector('.reader-content');
      return {
        markInContent: Boolean(mark && content && content.contains(mark)),
        hasLead: Boolean(lead),
        scrollCalls: window.__fzsScrollCalls || [],
      };
    });
    suite.check(inline.markInContent && !inline.hasLead, 'synthetic inline: windowed quote highlighted inside reader body', JSON.stringify(inline));
    suite.check(inline.scrollCalls.some((call) => call.block === 'center' && call.behavior === 'smooth'), 'synthetic inline: center smooth scroll');
    await screenshot(page, suite, 'v03-late-quote-inline-1440.png', 'synthetic inline highlight');

    suite.check(diag.consoleErrors.length === 0, 'synthetic: 0 console errors', diag.consoleErrors.slice(0, 3).join(' | '));
    suite.check(diag.pageErrors.length === 0, 'synthetic: 0 page errors', diag.pageErrors.slice(0, 3).join(' | '));
    suite.check(diag.externalRequests.length === 0, 'synthetic: no external requests', diag.externalRequests.slice(0, 3).join(' | '));
  } catch (error) {
    suite.fail('synthetic: flow error', String(error?.message || error));
  } finally {
    await context.close();
    await runtime.browser.close();
    await mock.close();
    suite.write('results-late-quote-ui.json');
  }
  if (suite.failed) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error);
  process.exit(2);
});

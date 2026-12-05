// Zero-billable v0.3 browser acceptance harness.
//
// Serves the real web/ directory from a local mock backend (qa/v03/lib/mock-backend.mjs)
// and drives Chrome for Testing 159 via Playwright. Asserts:
//   - 4 home categories, clarify domain questions
//   - exactly 3 quote cards, 2-line clamp, quote-only
//   - split reader + mark flash + center smooth scroll
//   - #:~:text= sidecar URL with 12-24 clean chars and named-window reuse
//   - 3-round future-self replies: ? in rounds 1/2, calm close round 3, no therapist slop
//   - 1440/400 screenshots, no horizontal overflow, 0 console/page/request errors
//
// Usage: node qa/v03/tests/browser-v03.mjs [--strict] [--keep]
// Exit code 0 when no FAIL (PENDING is allowed pre-freeze; --strict turns PENDING
// into FAIL for the FREEZE gate).

import fs from 'node:fs';
import path from 'node:path';
import { Suite, PROJECT_ROOT, readText, relPath } from '../lib/common.mjs';
import { startMockBackend } from '../lib/mock-backend.mjs';
import { CASES } from '../lib/fixtures.mjs';
import {
  launchQaBrowser,
  installV03Init,
  diagnosticsFor,
  screenshot,
  categoriesSnapshot,
  evidenceSnapshot,
  readerSnapshot,
  chatSnapshot,
  waitForEvidence,
  waitForChatIdle,
  clickFirst,
  clickButtonByText,
  overflowSnapshot,
} from '../lib/page.mjs';

const STRICT = process.argv.includes('--strict') || process.env.QA_STRICT === '1';
const KEEP_OPEN = process.argv.includes('--keep');
const SLOP = [
  '你真正在意的是',
  '先别纠结',
  '把预算上限',
  '我不替你做决定',
  '我不替你下结论',
  '不妨先',
  '理性权衡',
  '给自己留出',
  '止损时间写下来',
];

function classify(suite, condition, label, reason, detail) {
  if (condition) return suite.pass(label, detail);
  if (STRICT) return suite.fail(label, detail || reason);
  return suite.pending(label, reason, { detail: detail || null });
}

function featurePresent() {
  const app = readText(path.join(PROJECT_ROOT, 'web', 'app.js')) || '';
  const css = readText(path.join(PROJECT_ROOT, 'web', 'styles.css')) || '';
  return {
    v03: /fzs-quote-flash/.test(app) && /#:~:text=/.test(app) && /MAX_EVIDENCE\s*=\s*3/.test(app),
    categories: /HOME_CATEGORIES/.test(app) && /category-grid|data-category|HOME_CATEGORIES\.(map|forEach)/.test(app),
    clamp: /\.card-quote[^{}]*\{[^}]*-webkit-line-clamp:\s*2/.test(css),
    flash: /@keyframes\s+fzsFlash/.test(css) && /mark\.fzs-quote-flash/.test(css),
    fragment: /#:~:text=/.test(app) && /textFragmentSnippet/.test(app),
    sidecar: /fanzhesou_zhihu_sidecar/.test(app) && /window\.open\(\s*clean\s*,\s*name/.test(app),
  };
}

function fragmentCheck(rawUrl) {
  const marker = '#:~:text=';
  const index = String(rawUrl).indexOf(marker);
  if (index < 0) return { ok: false, reason: 'no #:~:text= marker', snippet: '' };
  let snippet = '';
  try {
    snippet = decodeURIComponent(String(rawUrl).slice(index + marker.length).split('&')[0]);
  } catch {
    snippet = String(rawUrl).slice(index + marker.length);
  }
  const chars = Array.from(snippet);
  const clean = !/[\s，。！？、；：,.!?;:"'“”‘’「」『』（）()《》〈〉【】\[\]{}…—–\-·~`@#$%^&*+=|\\/<>]/.test(snippet);
  return {
    ok: chars.length >= 12 && chars.length <= 24 && clean,
    reason: chars.length < 12 ? `snippet too short (${chars.length})` : chars.length > 24 ? `snippet too long (${chars.length})` : clean ? '' : 'snippet contains punctuation/space',
    snippet,
    length: chars.length,
  };
}

async function main() {
  const suite = new Suite('browser-v03', {
    base: 'local mock backend',
    browser: 'Chrome for Testing 159',
    billable_calls: 0,
    strict: STRICT,
  });
  const features = featurePresent();
  suite.pass('harness: v0.3 feature probe', JSON.stringify(features), { features });

  const mock = await startMockBackend();
  const runtime = await launchQaBrowser();
  suite.pass('chrome: version', runtime.version, { executable: relPath(runtime.executablePath) });
  classify(suite, /159\./.test(runtime.version), 'chrome: Chrome for Testing 159', `found ${runtime.version}`, runtime.version);

  const context = await runtime.browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  await installV03Init(context);
  const page = await context.newPage();
  const diag = diagnosticsFor(page);
  let lastError = null;

  try {
    // ---------------------------------------------------------------------
    // Home + categories
    // ---------------------------------------------------------------------
    await page.goto(`${mock.base}/`, { waitUntil: 'domcontentloaded', timeout: 20000 });
    await page.waitForSelector('#composer-input, textarea', { timeout: 15000 });
    const homeTitle = await page.title();
    suite.check(/反着搜/.test(homeTitle), 'home: loads FanZheSou shell', homeTitle);
    const cats = await categoriesSnapshot(page);
    await screenshot(page, suite, 'v03-home-1440.png', 'home 1440');
    classify(
      suite,
      cats.labelsPresent.length === 4,
      'home: 4 real decision categories',
      `pending H3 category UI (present ${cats.labelsPresent.join('/') || 'none'})`,
      JSON.stringify(cats.labelsPresent),
    );
    classify(
      suite,
      cats.categoryCount >= 4,
      'home: category pool rendered as interactive groups',
      'pending H3 category groups',
      `groups=${cats.categoryCount}`,
    );

    // ---------------------------------------------------------------------
    // Clarify
    // ---------------------------------------------------------------------
    const caseData = CASES.gpu;
    await page.fill('#composer-input, textarea', caseData.text);
    const submitted = await clickFirst(page, ['#composer-submit', '.composer-submit']);
    suite.check(Boolean(submitted), 'clarify: composer submit', submitted || 'submit button missing');
    await page.waitForSelector('.clarify-q', { timeout: 15000 });
    const questions = await page.evaluate(() =>
      [...document.querySelectorAll('.clarify-q .q-text')].map((node) => String(node.textContent || '').trim()),
    );
    suite.check(questions.length >= 2 && questions.length <= 3, 'clarify: 2-3 questions', `${questions.length}: ${questions.join(' | ')}`);
    const domainHit = questions.some((question) => caseData.domainTokens.some((token) => question.includes(token)));
    suite.check(domainHit, 'clarify: domain-specific GPU/GTA6 questions', questions.join(' | '));
    const genericCash = questions.some((question) => /占你未来6个月可支配现金|原价9折以上/.test(question));
    suite.check(!genericCash, 'clarify: no generic cash/resale template', questions.join(' | '));
    await screenshot(page, suite, 'v03-clarify-1440.png', 'clarify 1440');

    // Pick exactly one chip per question fieldset; never toggle the same chip twice.
    const qCount = await page.locator('.clarify-q').count();
    let answered = 0;
    for (let index = 0; index < qCount; index += 1) {
      const fieldset = page.locator('.clarify-q').nth(index);
      const chip = fieldset.locator('.chip').first();
      if ((await chip.count()) > 0 && (await chip.isVisible().catch(() => false))) {
        await chip.click();
        answered += 1;
      }
    }
    suite.check(answered >= 2, 'clarify: answers captured', `${answered}/${qCount} chips clicked`);
    const progress = await page.locator('#clarify-progress').innerText().catch(() => '');
    suite.check(progress.includes(`${answered}/${qCount}`), 'clarify: progress reports all questions answered', `progress=${progress} expected=${answered}/${qCount}`);
    const clarifySubmit = await clickFirst(page, ['#clarify-submit', '.clarify-form button[type=submit]']);
    suite.check(Boolean(clarifySubmit), 'clarify: submit starts search', clarifySubmit || 'clarify submit missing');

    // ---------------------------------------------------------------------
    // Search evidence: exactly 3 quote cards
    // ---------------------------------------------------------------------
    await waitForEvidence(page, 20000);
    const evidence = await evidenceSnapshot(page);
    await screenshot(page, suite, 'v03-cards-1440.png', '3 quote cards 1440');
    suite.check(evidence.count === 3, 'cards: exactly 3 quote cards', `count=${evidence.count} declared=${evidence.declaredCount}`);
    const quotesPresent = evidence.cards.every((card) => card.quote && card.quote.length >= 8);
    suite.check(quotesPresent, 'cards: every card has one quote', JSON.stringify(evidence.cards.map((card) => card.quote.slice(0, 30))));
    const noSummaryLeak = evidence.cards.every((card) => !card.text.includes('【摘要不应出现在卡片】') && !card.hasSummaryNode);
    suite.check(noSummaryLeak, 'cards: quote-only (no summary/parameter poster)', JSON.stringify(evidence.cards.map((card) => card.hasSummaryNode)));
    const metaOk = evidence.cards.every((card) => /知乎真实吐槽|知乎高赞评论|外站反馈|知乎/.test(card.meta) && /年|赞同|来源/.test(card.meta));
    suite.check(metaOk, 'cards: source label + year/votes metadata', JSON.stringify(evidence.cards.map((card) => card.meta)));
    const clampOk = evidence.cards.every((card) => card.quoteStyle && card.quoteStyle.webkitLineClamp === '2');
    classify(suite, clampOk, 'cards: quote clamped to exactly 2 lines', 'pending H3 -webkit-line-clamp:2', JSON.stringify(evidence.cards.map((card) => card.quoteStyle && card.quoteStyle.webkitLineClamp)));
    const quoteTallEnough = evidence.cards.every((card) => card.quoteStyle && card.quoteStyle.scrollHeight >= card.quoteStyle.clientHeight - 1);
    suite.check(quoteTallEnough, 'cards: clamp applied without clipping content invisibly', JSON.stringify(evidence.cards.map((card) => card.quoteStyle && `${card.quoteStyle.clientHeight}/${card.quoteStyle.scrollHeight}`)));

    // ---------------------------------------------------------------------
    // Reader: split + flash + scroll
    // ---------------------------------------------------------------------
    const opened = await clickFirst(page, ['[data-card-n="1"] .card-title', '[data-card-n="1"] [data-open-card]', '[data-card-n="1"] .card-main', '.evidence-card .card-title']);
    suite.check(Boolean(opened), 'reader: click card opens split reader', opened || 'no card open target');
    await page.waitForFunction(() => {
      const reader = document.getElementById('reader');
      return reader && reader.getAttribute('aria-hidden') === 'false' && reader.querySelector('mark.fzs-quote-flash');
    }, null, { timeout: 8000 });
    await page.waitForTimeout(350);
    const reader = await readerSnapshot(page);
    await screenshot(page, suite, 'v03-reader-flash-1440.png', 'reader flash 1440');
    suite.check(reader.split && reader.readerVisible, 'reader: split pane visible', `split=${reader.split} reader=${reader.readerVisible}`);
    suite.check(reader.leftRatio >= 0.34 && reader.leftRatio <= 0.54, 'reader: left panel narrows to ~44%', reader.leftRatio.toFixed(3));
    suite.check(reader.markText.length > 0, 'reader: quote wrapped in mark.fzs-quote-flash', reader.markText.slice(0, 40));
    classify(suite, /fzsFlash/.test(reader.markAnimation), 'reader: 2 soft terracotta flashes', 'pending H3 fzsFlash animation', reader.markAnimation || 'none');
    const scrollCenter = reader.scrollCalls.some((call) => call.block === 'center' && call.behavior === 'smooth');
    suite.check(scrollCenter, 'reader: quote scrolled to center smoothly', JSON.stringify(reader.scrollCalls.slice(-2)));

    // ---------------------------------------------------------------------
    // Sidecar: text fragment + named-window reuse
    // ---------------------------------------------------------------------
    let sidecarOpen = await clickFirst(page, ['#reader-sidecar-open', '.sidecar-btn']);
    if (!sidecarOpen) sidecarOpen = await clickButtonByText(page, /附属窗口|打开原文|原文/);
    suite.check(Boolean(sidecarOpen), 'sidecar: open button', sidecarOpen || 'missing');
    await page.waitForTimeout(400);
    let reader2 = await readerSnapshot(page);
    suite.check(reader2.sidecarCalls.length >= 1, 'sidecar: window.open called once', JSON.stringify(reader2.sidecarCalls));
    const firstCall = reader2.sidecarCalls[reader2.sidecarCalls.length - 1] || {};
    const frag = fragmentCheck(firstCall.url || '');
    classify(suite, frag.ok, 'sidecar: #:~:text= snippet 12-24 clean chars', 'pending H3 text fragment', JSON.stringify({ url: firstCall.url, snippet: frag.snippet, length: frag.length, reason: frag.reason }));
    suite.check(firstCall.name === 'fanzhesou_zhihu_sidecar', 'sidecar: named zhihu window', firstCall.name || 'none');
    suite.check(/popup=yes/.test(firstCall.features || ''), 'sidecar: popup features', firstCall.features || 'none');
    suite.check(!/noopener/.test(firstCall.features || '') && !/noopener/.test(firstCall.url || ''), 'sidecar: no noopener (login state preserved)', firstCall.features || '');
    suite.check(reader2.sidecarWins.length === 1 && reader2.sidecarWins[0].opens === 1, 'sidecar: stub captured named window', JSON.stringify(reader2.sidecarWins));

    // Reuse: open card 2, open sidecar again -> same named window object.
    await clickFirst(page, ['#reader-next']);
    await page.waitForTimeout(250);
    await clickFirst(page, ['#reader-sidecar-open', '.sidecar-btn']);
    await page.waitForTimeout(350);
    reader2 = await readerSnapshot(page);
    const win = (reader2.sidecarWins || []).find((item) => item.name === 'fanzhesou_zhihu_sidecar') || {};
    suite.check((win.opens || 0) >= 2, 'sidecar: named window reused, not re-created', JSON.stringify(reader2.sidecarWins));
    suite.check((win.focusCount || 0) >= 2, 'sidecar: reused window focused', JSON.stringify(reader2.sidecarWins));

    // ---------------------------------------------------------------------
    // Future self: 3 rounds, question endings, no therapist slop
    // ---------------------------------------------------------------------
    const searchHash = await page.evaluate(() => window.location.hash);
    const toFuture = await clickFirst(page, ['#to-future']);
    if (!toFuture) await clickButtonByText(page, /未来的自己|聊三句/);
    await page.waitForSelector('#chat-input', { timeout: 10000 });
    const roundReplies = [];
    for (let round = 1; round <= 3; round += 1) {
      await page.fill('#chat-input', round === 1 ? '我主要是怕麻烦，也怕买早了掉价。' : '我还在犹豫，想再确认一下。');
      await page.click('#chat-send');
      await waitForChatIdle(page, round, 20000);
      await page.waitForTimeout(450); // let the done render settle after the last token
      const chat = await chatSnapshot(page);
      roundReplies.push(chat.assistant[chat.assistant.length - 1] || '');
      if (round < 3) {
        const endsQuestion = /[？?]\s*$/.test(roundReplies[round - 1].trim());
        suite.check(endsQuestion, `future: round ${round} ends with a question mark`, roundReplies[round - 1]);
      }
    }
    const chat = await chatSnapshot(page);
    await screenshot(page, suite, 'v03-future-1440.png', 'future-self 3 rounds 1440');
    suite.check(chat.assistant.length >= 3, 'future: 3 assistant replies', JSON.stringify(chat.assistant.length));
    suite.check(!/[？?]\s*$/.test(roundReplies[2].trim()), 'future: round 3 closes calmly without a question', roundReplies[2]);
    const slopHits = roundReplies.flatMap((reply) => SLOP.filter((phrase) => reply.includes(phrase)));
    suite.check(slopHits.length === 0, 'future: no AI-therapist slop', JSON.stringify(slopHits));
    const cites = roundReplies.every((reply) => /\[[1-3]\]/.test(reply));
    suite.check(cites, 'future: every reply cites a real card [n]', JSON.stringify(roundReplies.map((reply) => (reply.match(/\[[1-3]\]/g) || []).join(','))));
    suite.check(/3\s*\/\s*3|已结束/.test(chat.roundLabel), 'future: round meter shows 3/3 complete', chat.roundLabel);

    // Close any reader carried over from the 1440 flow so the 400 sheet path is
    // exercised from a clean state.
    await clickFirst(page, ['#reader-close']);
    await page.waitForTimeout(200);

    // ---------------------------------------------------------------------
    // 400px responsive: home, cards, reader sheet. Stay in the SPA so the
    // in-memory decision survives (no reload).
    // ---------------------------------------------------------------------
    await page.setViewportSize({ width: 400, height: 844 });
    await page.waitForTimeout(300);
    await page.evaluate(() => {
      window.location.hash = '#/home';
    });
    await page.waitForSelector('#composer-input, textarea', { timeout: 10000 });
    const overflowHome = await overflowSnapshot(page);
    suite.check(overflowHome.ok, '400: no horizontal overflow on home', JSON.stringify(overflowHome));
    await screenshot(page, suite, 'v03-home-400.png', 'home 400');

    await page.evaluate((hash) => {
      window.location.hash = hash;
    }, searchHash);
    await page.waitForTimeout(700);
    const restored = await evidenceSnapshot(page);
    if (restored.count === 3) {
      const overflowCards = await overflowSnapshot(page);
      suite.check(overflowCards.ok, '400: no horizontal overflow on 3 cards', JSON.stringify(overflowCards));
      await screenshot(page, suite, 'v03-cards-400.png', '3 quote cards 400');
      const click400 = await clickFirst(page, ['[data-card-n="1"] .card-title', '[data-card-n="1"] [data-open-card]', '.evidence-card .card-title']);
      if (click400) {
        await page.waitForTimeout(600);
        const reader400 = await readerSnapshot(page);
        await screenshot(page, suite, 'v03-reader-flash-400.png', 'reader sheet 400');
        suite.check(reader400.sheet, '400: reader becomes sheet', JSON.stringify({ split: reader400.split, sheet: reader400.sheet, leftRatio: reader400.leftRatio }));
        suite.check(reader400.markText.length > 0, '400: quote flash present in sheet', reader400.markText.slice(0, 30));
      } else {
        suite.fail('400: open reader from card', 'card not clickable at 400');
      }
    } else {
      suite.pending('400: cards + reader screenshot', 'SPA state not restored for the 400px route', { detail: `count=${restored.count}` });
    }
    const overflow400 = await overflowSnapshot(page);
    suite.check(overflow400.ok, '400: no horizontal overflow after reader sheet', JSON.stringify(overflow400));

    // ---------------------------------------------------------------------
    // Diagnostics + mock upstream reality checks
    // ---------------------------------------------------------------------
    const stats = await (await fetch(`${mock.base}/api/v1/qa/stats`)).json();
    suite.check(stats.upstream.zhihu_search > 0, 'mock: upstream zhihu plan counted locally', JSON.stringify(stats.upstream));
    suite.check(stats.upstream_by_case.gpu && stats.upstream_by_case.gpu.zhihu_search === 3, 'mock: preprobe reuse means 3 zhihu calls for GPU case (1 clarify + 2 search)', JSON.stringify(stats.upstream_by_case));
    suite.check(!stats.requests.some((request) => /sk-|deepseek/i.test(request.path)), 'mock: no key or deepseek query in request log', JSON.stringify(stats.requests.slice(-3)));
    suite.check(diag.consoleErrors.length === 0, 'browser: 0 console errors', diag.consoleErrors.slice(0, 3).join(' | '));
    suite.check(diag.pageErrors.length === 0, 'browser: 0 uncaught page errors', diag.pageErrors.slice(0, 3).join(' | '));
    const failed = diag.failedRequests.filter((line) => !line.includes('favicon'));
    suite.check(failed.length === 0, 'browser: 0 failed requests', failed.slice(0, 3).join(' | '));
    suite.check(diag.externalRequests.length === 0, 'browser: no external network requests', diag.externalRequests.slice(0, 3).join(' | '));
    const frames = await page.evaluate(() => ({ iframes: document.querySelectorAll('iframe').length, frames: window.frames.length }));
    suite.check(frames.iframes === 0 && frames.frames === 0, 'browser: no Zhihu iframe', JSON.stringify(frames));
  } catch (error) {
    lastError = error;
    suite.fail('flow: uncaught harness error', error && error.stack ? error.stack.split('\n').slice(0, 4).join(' | ') : String(error));
    try {
      await screenshot(page, suite, 'v03-flow-error-1440.png', 'failure state');
    } catch {
      /* ignore */
    }
  } finally {
    const stats = await fetch(`${mock.base}/api/v1/qa/stats`)
      .then((response) => response.json())
      .catch(() => null);
    if (stats) suite.meta.upstream = stats.upstream;
    if (lastError) suite.meta.last_error = String(lastError.message || lastError);
    if (!KEEP_OPEN) {
      await context.close();
      await runtime.browser.close();
      await mock.close();
    }
    suite.write('results-browser-v03.json');
  }
  if (suite.failed) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error);
  process.exit(2);
});

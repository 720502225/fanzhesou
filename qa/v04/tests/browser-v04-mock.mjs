// Zero-billable v0.4 browser acceptance (mock mode).
//
// Serves the real web/ directory only. `?mock=1` makes web/mock.js intercept
// same-origin /api/v1 requests inside the browser, so there is no backend,
// Zhihu or DeepSeek traffic. Drives Chrome for Testing 159 (Playwright).
//
// Covers compare + buy: contract payload, evidence/regret/cost groups,
// risk badges + optional avoided fold, reader split + 10-24 text fragment,
// 10 real chat rounds + dynamic chips, 400px sheet.

import fs from 'node:fs';
import path from 'node:path';
import { Suite, PROJECT_ROOT, EVIDENCE_DIR, relPath } from '../lib/common.mjs';
import { evaluateCaseContract, AI_SLOP } from '../lib/contract.mjs';
import { startStaticServer, collectDiagnostics } from '../../lib/browser.mjs';
import { launchQaBrowser, installV03Init } from '../../v03/lib/page.mjs';

const STRICT = process.argv.includes('--strict') || process.env.QA_STRICT === '1';
const SLOP = AI_SLOP;
const DEFAULT_SUGGESTIONS = ['这个坑我能避开吗？', '展开说说这一条', '那我还该不该现在决定？'];

function classify(suite, ok, label, detail) {
  return ok ? suite.pass(label, detail) : STRICT ? suite.fail(label, detail) : suite.fail(label, detail);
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
  return Object.values(state.decisions).sort((a, b) => String(b.createdAt).localeCompare(String(a.createdAt)))[0] || null;
}

async function waitForSearch(page) {
  await page.waitForFunction(
    () => document.querySelectorAll('.evidence-card:not(.is-skeleton)').length >= 3 && document.querySelector('#to-future'),
    null,
    { timeout: 30000 },
  );
  await page.waitForFunction(() => document.querySelectorAll('.regret-point').length >= 1, null, { timeout: 10000 });
}

async function answerClarify(page) {
  const count = await page.locator('.clarify-q').count();
  for (let index = 0; index < count; index += 1) {
    const chip = page.locator('.clarify-q').nth(index).locator('.chip').first();
    if (await chip.count()) await chip.click();
  }
  await page.click('#clarify-submit');
  return count;
}

async function searchCase(page, text) {
  await page.fill('#composer-input', text);
  await page.click('#composer-submit');
  await page.waitForSelector('.clarify-q', { timeout: 15000 });
  const questions = await page.evaluate(() =>
    [...document.querySelectorAll('.clarify-q .q-text')].map((node) => String(node.textContent || '').trim()),
  );
  await answerClarify(page);
  await waitForSearch(page);
  const state = await readState(page);
  return { state, decision: latestDecision(state), questions };
}

async function evidenceGroups(page) {
  return page.evaluate(() =>
    [...document.querySelectorAll('.evidence-group')].map((group) => ({
      title: String(group.querySelector('.evidence-group-title')?.textContent || '').trim(),
      cards: [...group.querySelectorAll('.evidence-card')].map((card) => Number(card.dataset.cardN)),
    })),
  );
}

async function regretGroups(page) {
  return page.evaluate(() =>
    [...document.querySelectorAll('.regret-group')].map((group) => ({
      title: String(group.querySelector('.regret-group-title')?.textContent || '').trim(),
      points: group.querySelectorAll('.regret-point').length,
      folds: group.querySelectorAll('.avoided-fold').length,
    })),
  );
}

async function costGroups(page) {
  return page.evaluate(() =>
    [...document.querySelectorAll('.cost-group')].map((group) => ({
      title: String(group.querySelector('.cost-group-title')?.textContent || '').trim(),
      cells: [...group.querySelectorAll('.exit-cell')].map((cell) => ({
        label: String(cell.querySelector('.exit-label')?.textContent || '').trim(),
        value: String(cell.querySelector('.exit-value')?.textContent || '').trim(),
      })),
    })),
  );
}

async function badgeCounts(page) {
  return page.evaluate(() => ({
    hit: document.querySelectorAll('.regret-point .risk-badge-hit').length,
    avoided: document.querySelectorAll('.regret-point .risk-badge-avoided').length,
    uncertain: document.querySelectorAll('.regret-point .risk-badge-uncertain').length,
    folds: document.querySelectorAll('.avoided-fold').length,
    summary: document.querySelectorAll('.risk-summary').length,
  }));
}

function fragmentFromUrl(url) {
  const marker = '#:~:text=';
  const index = String(url || '').indexOf(marker);
  if (index < 0) return '';
  try {
    return decodeURIComponent(String(url).slice(index + marker.length).split('&')[0]);
  } catch {
    return String(url).slice(index + marker.length);
  }
}

async function suiteContractChecks(suite, tag, decision) {
  const search = decision.search || {};
  const payload = {
    case: tag,
    text: decision.text || '',
    plan: search.plan || null,
    cards: search.cards || [],
    points: search.regret || [],
    option_regrets: search.optionRegrets || [],
    exit_cost: search.exitCost || null,
    summary: search.summary || '',
    verification: search.verification || (search.done && search.done.verification) || null,
    search_done: search.done || null,
  };
  const checks = evaluateCaseContract(payload);
  for (const item of checks) classify(suite, item.ok, `[${tag}] ${item.label}`, item.detail);
  return { payload, failed: checks.filter((item) => !item.ok) };
}

async function chatRound(page, text, expected) {
  await page.fill('#chat-input', text);
  await page.click('#chat-send');
  await page.waitForFunction(
    (count) => document.querySelectorAll('.assistant-meta').length >= count,
    expected,
    { timeout: 30000 },
  );
  await page.waitForTimeout(120);
}

async function main() {
  const suite = new Suite('browser-v04-mock', {
    mode: 'zero-billable',
    base: 'web/?mock=1 (client-side mock, no backend)',
    billable_calls: 0,
    strict: STRICT,
  });
  const server = await startStaticServer(path.join(PROJECT_ROOT, 'web'));
  const runtime = await launchQaBrowser();
  suite.pass('chrome: version', runtime.version, { executable: relPath(runtime.executablePath) });
  suite.check(/^159\./.test(runtime.version), 'chrome: Chrome for Testing 159', runtime.version);

  const compareContext = await runtime.browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' });
  await installV03Init(compareContext);
  const comparePage = await compareContext.newPage();
  const diagCompare = collectDiagnostics(comparePage);
  let lastError = null;

  try {
    // ---------------------------------------------------------------
    // Compare case
    // ---------------------------------------------------------------
    await comparePage.goto(`${server.base}/?mock=1`, { waitUntil: 'domcontentloaded', timeout: 20000 });
    await comparePage.waitForSelector('#composer-input', { timeout: 15000 });
    suite.check(await comparePage.locator('#mock-banner:not([hidden])').count() === 1, 'mock: banner visible, no backend needed');
    await comparePage.fill('#composer-input', '我现在想买一块显卡打游戏，我买A卡还是N卡');
    await comparePage.click('#composer-submit');
    await comparePage.waitForSelector('.clarify-q', { timeout: 15000 });
    const questions = await comparePage.evaluate(() =>
      [...document.querySelectorAll('.clarify-q .q-text')].map((node) => String(node.textContent || '').trim()),
    );
    suite.check(questions.length >= 2 && questions.length <= 3, 'compare: clarify 2-3 questions', `${questions.length}`);
    suite.check(questions.some((question) => /显卡|A卡|N卡|光追/.test(question)), 'compare: domain questions', questions.join(' | '));
    await comparePage.screenshot({ path: path.join(EVIDENCE_DIR, 'v04-mock-compare-clarify-1440.png'), animations: 'disabled' });
    suite.addArtifact('v04-mock-compare-clarify-1440.png', 'compare clarify 1440');
    await answerClarify(comparePage);
    await waitForSearch(comparePage);
    const state = await readState(comparePage);
    const decision = latestDecision(state);
    suite.check(Boolean(decision), 'compare: decision stored in session state');
    if (!decision) throw new Error('compare decision missing');
    const comparePayload = await suiteContractChecks(suite, 'compare', decision);

    const groups = await evidenceGroups(comparePage);
    suite.check(groups.length === 2, 'compare: two evidence groups rendered', groups.map((group) => group.title).join(' | '));
    suite.check(groups.every((group) => group.cards.length >= 1 && group.title.includes('证据')), 'compare: each evidence group has cards', JSON.stringify(groups.map((group) => group.cards.length)));
    const regrets = await regretGroups(comparePage);
    suite.check(regrets.length === 2, 'compare: two regret groups rendered', regrets.map((group) => group.title).join(' | '));
    suite.check(regrets.every((group) => group.points >= 2 && group.points <= 3), 'compare: 2-3 regret points per group', regrets.map((group) => group.points).join(','));
    const costs = await costGroups(comparePage);
    suite.check(costs.length === 2, 'compare: two cost groups rendered', costs.map((group) => group.title).join(' | '));
    suite.check(costs.every((group) => group.cells.length === 3), 'compare: 3 cost columns per option', costs.map((group) => group.cells.length).join(','));
    suite.check(costs.flatMap((group) => group.cells).length === 6, 'compare: six cost columns total');
    suite.check(costs.flatMap((group) => group.cells).every((cell) => cell.value.length > 0), 'compare: every cost column has a value');
    const badges = await badgeCounts(comparePage);
    const points = comparePayload.payload.points;
    const avoided = points.filter((point) => point.user_match === 'avoided').length;
    suite.check(badges.hit === points.filter((point) => point.user_match === 'hit').length, 'compare: hit badges match points', `${badges.hit}`);
    suite.check(badges.avoided === avoided, 'compare: avoided badges match points', `${badges.avoided}/${avoided}`);
    suite.check(avoided > 0 && badges.folds >= 1, 'compare: avoided fold present when avoided risk exists', `${badges.folds}`);
    suite.check(badges.summary === 1, 'compare: risk summary rendered');
    await comparePage.screenshot({ path: path.join(EVIDENCE_DIR, 'v04-mock-compare-cards-1440.png'), animations: 'disabled' });
    suite.addArtifact('v04-mock-compare-cards-1440.png', 'compare cards 1440');

    // Reader + sidecar + fragment.
    await comparePage.locator('.evidence-card .card-title').first().click();
    await comparePage.waitForSelector('.workbench.is-split', { timeout: 8000 });
    await comparePage.waitForSelector('mark.fzs-quote-flash', { timeout: 8000 });
    const markText = (await comparePage.locator('mark.fzs-quote-flash').first().textContent()).trim();
    suite.check(markText.length > 0, 'compare: reader quote mark rendered', markText.slice(0, 40));
    suite.check((await comparePage.locator('iframe').count()) === 0, 'compare: reader never iframes Zhihu');
    await comparePage.screenshot({ path: path.join(EVIDENCE_DIR, 'v04-mock-compare-reader-1440.png'), animations: 'disabled' });
    suite.addArtifact('v04-mock-compare-reader-1440.png', 'compare reader 1440');
    await comparePage.click('#reader-sidecar-open');
    await comparePage.waitForFunction(() => (window.__fzsSidecarCalls || []).length > 0, null, { timeout: 8000 });
    const sidecar = await comparePage.evaluate(() => window.__fzsSidecarCalls[window.__fzsSidecarCalls.length - 1]);
    const fragment = fragmentFromUrl(sidecar.url);
    const chars = Array.from(fragment);
    const quote = comparePayload.payload.cards[0]?.quote || '';
    suite.check(chars.length >= 10 && chars.length <= 24, 'compare: text fragment 10-24 chars', `${chars.length}`);
    suite.check(String(quote).replace(/\s+/g, '').includes(fragment), 'compare: fragment is native quote substring', fragment);
    suite.check(sidecar.name === 'fanzhesou_zhihu_sidecar', 'compare: named sidecar window', sidecar.name);
    suite.check(/popup=yes/.test(sidecar.features) && !/noopener/.test(sidecar.features), 'compare: sidecar keeps opener/login', sidecar.features);
    await comparePage.click('#reader-close');

    // 10-round chat: real 10 rounds, dynamic chips in rounds 1-2.
    await comparePage.click('#to-future');
    await comparePage.waitForSelector('#chat-input', { timeout: 15000 });
    const label0 = (await comparePage.locator('.round-label').first().textContent()).trim();
    suite.check(label0.includes('最多 10 轮'), 'compare: 10-round guard label', label0);
    const chips0 = (await comparePage.locator('.suggest-chip').allTextContents()).map((value) => value.trim()).filter(Boolean);
    suite.check(chips0.length >= 2 && chips0.length <= 3, 'compare: initial 2-3 chips', `${chips0.length}`);
    await chatRound(comparePage, '电源我查过850W够用，别再说电源，主要玩光追3A。', 1);
    let current = await readState(comparePage);
    let chatDecision = latestDecision(current);
    let assistant = (chatDecision?.chat?.messages || []).filter((item) => item.role === 'assistant' && item.content);
    const reply1 = assistant[assistant.length - 1]?.content || '';
    const chips1 = (await comparePage.locator('.suggest-chip').allTextContents()).map((value) => value.trim()).filter(Boolean);
    suite.check(reply1.length >= 25 && reply1.length <= 260, 'compare: chat reply 1 natural length', `${reply1.length}`);
    suite.check(!SLOP.some((phrase) => reply1.includes(phrase)), 'compare: chat reply 1 no slop');
    suite.check(chips1.length >= 2 && chips1.length <= 3, 'compare: 2-3 chips after round 1', `${chips1.length}`);
    suite.check(JSON.stringify(chips1) !== JSON.stringify(DEFAULT_SUGGESTIONS), 'compare: chips are contextual, not defaults', chips1.join(' | '));
    await chatRound(comparePage, chips1[0] || '那我再想想。', 2);
    current = await readState(comparePage);
    chatDecision = latestDecision(current);
    assistant = (chatDecision?.chat?.messages || []).filter((item) => item.role === 'assistant' && item.content);
    const reply2 = assistant[assistant.length - 1]?.content || '';
    const chips2 = (await comparePage.locator('.suggest-chip').allTextContents()).map((value) => value.trim()).filter(Boolean);
    suite.check(JSON.stringify(chips1) !== JSON.stringify(chips2), 'compare: chips change with context', `${chips1.join('/')} -> ${chips2.join('/')}`);
    suite.check(reply2.length >= 25 && reply2.length <= 260, 'compare: chat reply 2 natural length', `${reply2.length}`);
    suite.check((await comparePage.locator('#future-cta .outcome-panel').count()) === 1, 'compare: persistent close/archive CTA');
    for (let round = 3; round <= 10; round += 1) {
      await chatRound(comparePage, `继续聊，第 ${round} 轮。`, round);
    }
    const completeLabel = (await comparePage.locator('.round-label').first().textContent()).trim();
    suite.check(completeLabel.includes('10 轮') && completeLabel.includes('已到上限'), 'compare: 10th round reaches the cap', completeLabel);
    suite.check(await comparePage.locator('#chat-input').isDisabled(), 'compare: input disabled at round 10');
    suite.check((await comparePage.locator('#chat-input').getAttribute('placeholder')) === '已到 10 轮上限', 'compare: round-10 placeholder');
    suite.check((await comparePage.locator('.suggest-chip').count()) === 0, 'compare: no chips after the cap');
    await comparePage.screenshot({ path: path.join(EVIDENCE_DIR, 'v04-mock-compare-future-1440.png'), animations: 'disabled' });
    suite.addArtifact('v04-mock-compare-future-1440.png', 'compare future 10 rounds 1440');

    // 400px sheet from the search view.
    await comparePage.locator('.back-link').first().click();
    await comparePage.waitForSelector('.evidence-card', { timeout: 15000 });
    await comparePage.setViewportSize({ width: 400, height: 844 });
    await comparePage.waitForTimeout(300);
    await comparePage.locator('.evidence-card .card-title').first().click();
    await comparePage.waitForSelector('.reader.is-sheet-open', { timeout: 8000 });
    const overflow = await comparePage.evaluate(() => {
      const reader = document.getElementById('reader');
      return {
        scrollWidth: document.documentElement.scrollWidth,
        clientWidth: document.documentElement.clientWidth,
        bodyScrollWidth: document.body.scrollWidth,
        readerWidth: reader ? Math.round(reader.getBoundingClientRect().width) : 0,
      };
    });
    suite.check(overflow.scrollWidth <= 401 && overflow.clientWidth === 400 && overflow.bodyScrollWidth <= 401, 'compare: 400 reader no horizontal overflow', JSON.stringify(overflow));
    suite.check(overflow.readerWidth >= 380, 'compare: 400 reader sheet fills width', `${overflow.readerWidth}`);
    await comparePage.screenshot({ path: path.join(EVIDENCE_DIR, 'v04-mock-compare-reader-400.png'), animations: 'disabled' });
    suite.addArtifact('v04-mock-compare-reader-400.png', 'compare reader sheet 400');
    await comparePage.click('#reader-close');

    suite.check(diagCompare.consoleErrors.length === 0, 'compare: 0 console errors', diagCompare.consoleErrors.slice(0, 2).join(' | '));
    suite.check(diagCompare.pageErrors.length === 0, 'compare: 0 page errors', diagCompare.pageErrors.slice(0, 2).join(' | '));
    suite.check(diagCompare.externalRequests.length === 0, 'compare: no external network requests', diagCompare.externalRequests.slice(0, 2).join(' | '));
  } catch (error) {
    lastError = error;
    suite.fail('compare: flow completed', String(error.message || error).slice(0, 240));
    await comparePage.screenshot({ path: path.join(EVIDENCE_DIR, 'v04-mock-compare-error.png'), animations: 'disabled' }).catch(() => {});
  } finally {
    await compareContext.close().catch(() => {});
  }

  // ---------------------------------------------------------------
  // Buy case (fresh mock store/context)
  // ---------------------------------------------------------------
  const buyContext = await runtime.browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' });
  await installV03Init(buyContext);
  const buyPage = await buyContext.newPage();
  const diagBuy = collectDiagnostics(buyPage);
  try {
    await buyPage.goto(`${server.base}/?mock=1`, { waitUntil: 'domcontentloaded', timeout: 20000 });
    await buyPage.waitForSelector('#composer-input', { timeout: 15000 });
    await buyPage.fill('#composer-input', '预算 4000，租房养猫，想买一台带基站的扫地机器人，值不值得？');
    await buyPage.click('#composer-submit');
    await buyPage.waitForSelector('.clarify-q', { timeout: 15000 });
    const questions = await buyPage.evaluate(() =>
      [...document.querySelectorAll('.clarify-q .q-text')].map((node) => String(node.textContent || '').trim()),
    );
    suite.check(questions.length >= 2 && questions.length <= 3, 'buy: clarify 2-3 questions', `${questions.length}`);
    suite.check(questions.some((question) => /扫地|地面|机器|家务|猫|基站|拖布|后悔/.test(question)), 'buy: domain questions', questions.join(' | '));
    await answerClarify(buyPage);
    await waitForSearch(buyPage);
    const state = await readState(buyPage);
    const decision = latestDecision(state);
    suite.check(Boolean(decision), 'buy: decision stored');
    if (!decision) throw new Error('buy decision missing');
    const buyPayload = await suiteContractChecks(suite, 'buy', decision);
    const regrets = await regretGroups(buyPage);
    suite.check(regrets.length === 1, 'buy: one regret group', String(regrets.length));
    const points = buyPayload.payload.points;
    suite.check(points.length >= 3 && points.length <= 4, 'buy: 3-4 points', String(points.length));
    suite.check((await buyPage.locator('.evidence-card').count()) >= 3 && (await buyPage.locator('.evidence-card').count()) <= 6, 'buy: 3-6 cards', String(await buyPage.locator('.evidence-card').count()));
    const badges = await badgeCounts(buyPage);
    suite.check(badges.summary === 1, 'buy: risk summary rendered');
    suite.check(badges.hit >= 1, 'buy: at least one hit badge', String(badges.hit));
    if (points.some((point) => point.user_match === 'avoided')) {
      suite.check(badges.folds >= 1, 'buy: avoided fold present when avoided risk exists', String(badges.folds));
    } else {
      suite.check(badges.folds === 0, 'buy: no avoided fold when no avoided risk exists', String(badges.folds));
    }
    const cells = await buyPage.evaluate(() =>
      [...document.querySelectorAll('.exit-cell')].map((cell) => ({
        label: String(cell.querySelector('.exit-label')?.textContent || '').trim(),
        value: String(cell.querySelector('.exit-value')?.textContent || '').trim(),
      })),
    );
    suite.check(cells.length === 3, 'buy: 3 cost columns', String(cells.length));
    suite.check(cells.every((cell) => cell.value.length > 0), 'buy: every cost column has a value');
    await buyPage.screenshot({ path: path.join(EVIDENCE_DIR, 'v04-mock-buy-cards-1440.png'), animations: 'disabled' });
    suite.addArtifact('v04-mock-buy-cards-1440.png', 'buy cards 1440');
    await buyPage.locator('.evidence-card .card-title').first().click();
    await buyPage.waitForSelector('mark.fzs-quote-flash', { timeout: 8000 });
    suite.check((await buyPage.locator('iframe').count()) === 0, 'buy: reader never iframes');
    await buyPage.click('#reader-close');
    suite.check(diagBuy.consoleErrors.length === 0, 'buy: 0 console errors', diagBuy.consoleErrors.slice(0, 2).join(' | '));
    suite.check(diagBuy.pageErrors.length === 0, 'buy: 0 page errors', diagBuy.pageErrors.slice(0, 2).join(' | '));
    suite.check(diagBuy.externalRequests.length === 0, 'buy: no external network requests', diagBuy.externalRequests.slice(0, 2).join(' | '));
  } catch (error) {
    lastError = lastError || error;
    suite.fail('buy: flow completed', String(error.message || error).slice(0, 240));
    await buyPage.screenshot({ path: path.join(EVIDENCE_DIR, 'v04-mock-buy-error.png'), animations: 'disabled' }).catch(() => {});
  } finally {
    await buyContext.close().catch(() => {});
    await runtime.browser.close().catch(() => {});
    await new Promise((resolve) => server.server.close(() => resolve()));
  }

  if (lastError) suite.meta.last_error = String(lastError.message || lastError);
  suite.write('results-browser-v04.json');
  if (suite.failed) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error);
  process.exit(2);
});

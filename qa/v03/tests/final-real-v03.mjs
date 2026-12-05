// FINAL v0.3 real acceptance + raw metrics for FREEZE.
//
// Authorized by parent: exactly two cases, fresh browser profile each, no retries,
// max 10 new Zhihu calls, hard stop at total ledger 36/40. Hot list may use at
// most one upstream call (backend cache). No app edits.
//
// Writes only qa/v03/evidence/**. Final sign-off goes to qa/v03/FINAL_QA.md.

import fs from 'node:fs';
import path from 'node:path';
import { Suite, DEFAULT_BASE, EVIDENCE_DIR, relPath } from '../lib/common.mjs';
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
  overflowSnapshot,
} from '../lib/page.mjs';
import { CASES } from '../lib/fixtures.mjs';
import { readLedger, ledgerDelta, readHealth } from '../lib/ledger.mjs';
import { readSseResponse } from '../../lib/util.mjs';

const BASE = process.env.QA_BASE || DEFAULT_BASE;
const HARD_STOP = Number(process.env.QA_HARD_STOP || 36);
const MAX_NEW = Number(process.env.QA_MAX_NEW || 10);
const ONLY_CASE = (process.argv.find((arg) => arg.startsWith('--case=')) || '').split('=')[1] || '';
const SHOT_PREFIX = ONLY_CASE ? `final-real-${ONLY_CASE}-rerun` : 'final-real';
const RESULT_FILE = ONLY_CASE ? `results-final-real-v03-${ONLY_CASE}-rerun.json` : 'results-final-real-v03.json';
const RAW_FILE = ONLY_CASE ? `METRICS_RAW_${ONLY_CASE}_rerun.json` : 'METRICS_RAW.json';
const SLOP = ['你真正在意的是', '先别纠结', '把预算上限', '我不替你做决定', '我不替你下结论', '不妨先', '理性权衡', '给自己留出', '止损时间写下来'];
const REVIEW_TITLE = /测评|评测|推荐榜|排行榜|选购指南|横评|实测对比|闭眼入|保姆级|种草|导购/;
const GPU_RELEVANCE = /GTA6|显卡|GPU|N\s*卡|A\s*卡|RTX|RX|5070|9070|光追|DLSS|4K|2K|显存|驱动|首发/i;
const OFFTOPIC_TITLE = /负债|戒网瘾|网瘾|抑郁|闲鱼|网贷|股票|股市|减肥|学区房|彩礼|相亲/i;

function shotName(suffix) {
  return `${SHOT_PREFIX}-${suffix}.png`;
}

function fragmentCheck(rawUrl) {
  const marker = '#:~:text=';
  const index = String(rawUrl).indexOf(marker);
  if (index < 0) return { ok: false, snippet: '', reason: 'no fragment' };
  let snippet = '';
  try {
    snippet = decodeURIComponent(String(rawUrl).slice(index + marker.length).split('&')[0]);
  } catch {
    snippet = String(rawUrl).slice(index + marker.length);
  }
  const chars = Array.from(snippet);
  return { ok: chars.length >= 12 && chars.length <= 24, snippet, length: chars.length, reason: `${chars.length} chars` };
}

function cookieHeader(cookies) {
  return cookies
    .filter((cookie) => cookie.name === 'fzs_uid' || cookie.name === 'fzs_session')
    .map((cookie) => `${cookie.name}=${cookie.value}`)
    .join('; ');
}

async function readAppState(page) {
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

async function warmSearch(base, decisionId, answers, cookie) {
  const started = Date.now();
  const response = await fetch(`${base}/api/v1/decisions/${decisionId}/search`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'text/event-stream', ...(cookie ? { Cookie: cookie } : {}) },
    body: JSON.stringify({ answers, include_collections: false, regenerate: false }),
    signal: AbortSignal.timeout(120000),
  });
  if (!response.ok) return { status: response.status, body: await response.json().catch(() => null), elapsed_ms: Date.now() - started, frames: [] };
  const frames = await readSseResponse(response, null, { timeoutMs: 120000 });
  return {
    status: response.status,
    elapsed_ms: Date.now() - started,
    frames,
    meta: frames.find((frame) => frame.event === 'meta')?.data,
    done: frames.find((frame) => frame.event === 'done')?.data,
    evidence: frames.find((frame) => frame.event === 'evidence')?.data,
  };
}

async function cancelWarm(base, decisionId, answers, cookie) {
  const controller = new AbortController();
  const started = Date.now();
  let cancelMs = null;
  try {
    const response = await fetch(`${base}/api/v1/decisions/${decisionId}/search`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'text/event-stream', ...(cookie ? { Cookie: cookie } : {}) },
      body: JSON.stringify({ answers, include_collections: false }),
      signal: controller.signal,
    });
    const reader = response.body.getReader();
    await reader.read();
    cancelMs = Date.now() - started;
    controller.abort();
    await reader.read().catch(() => {});
  } catch {
    cancelMs = cancelMs ?? Date.now() - started;
  }
  return { cancel_ms: cancelMs };
}

async function main() {
  if (process.env.QA_ALLOW_BILLABLE !== '1') {
    console.error('REFUSED: set QA_ALLOW_BILLABLE=1 only after FREEZE approval.');
    process.exitCode = 3;
    return;
  }
  const suite = new Suite('final-real-v03', {
    base: BASE,
    mode: 'real-billable',
    authorization: 'two cases, fresh profile each, no retries, max 10 new Zhihu, hard stop 36/40',
  });
  const health = await readHealth(BASE);
  suite.meta.health = health;
  suite.check(health.ok === true, 'real: backend healthy', JSON.stringify({ version: health.version, storage: health.storage, cache: health.cache }));
  const version03 = String(health.version).startsWith('0.3');
  suite.check(version03, 'real: /healthz version is 0.3.x', `version=${health.version}`);

  let previous = await readLedger();
  const startTotal = previous.total;
  suite.meta.ledger_start = previous;
  suite.check(startTotal < HARD_STOP, 'real: start ledger below hard stop', `${startTotal}/${HARD_STOP}`);
  suite.check(HARD_STOP - startTotal >= (ONLY_CASE ? 3 : 6), 'real: enough headroom for selected case(s)', `room=${HARD_STOP - startTotal}`);
  const steps = [];
  async function ledgerStep(caseKey, phase) {
    const current = await readLedger();
    const delta = ledgerDelta(previous, current);
    steps.push({ case: caseKey, phase, total: current.total, delta: delta.delta, delta_total: delta.total });
    previous = current;
    if (current.total > HARD_STOP) throw new Error(`HARD STOP: ledger ${current.total}/40 exceeds ${HARD_STOP}`);
    return { current, delta };
  }

  const runtime = await launchQaBrowser();
  suite.pass('real: Chrome for Testing', runtime.version, { executable: relPath(runtime.executablePath) });
  const caseResults = {};

  try {
    const selectedCases = [CASES.gpu, CASES.vacuum].filter((caseData) => !ONLY_CASE || caseData.key === ONLY_CASE);
    if (!selectedCases.length) throw new Error(`unknown --case=${ONLY_CASE}`);
    for (const caseData of selectedCases) {
      const context = await runtime.browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' });
      await installV03Init(context);
      const page = await context.newPage();
      const diag = diagnosticsFor(page);
      const screenshots = [];
      const caseKey = caseData.key;
      const result = { case: caseKey, text: caseData.text, steps: [], screenshots };
      caseResults[caseKey] = result;

      await page.goto(`${BASE}/`, { waitUntil: 'domcontentloaded', timeout: 30000 });
      await page.waitForSelector('#composer-input, textarea', { timeout: 20000 });
      await page.waitForTimeout(1200);
      const cats = await categoriesSnapshot(page);
      result.categories = cats.labelsPresent;
      suite.check(cats.labelsPresent.length === 4, `[${caseKey}] home 4 categories`, JSON.stringify(cats.labelsPresent));
      const homeStep = await ledgerStep(caseKey, 'home');
      result.steps.push({ phase: 'home', ...homeStep.delta.delta });
      screenshots.push(await screenshot(page, suite, `${SHOT_PREFIX}-home-1440.png`, `${caseKey} home 1440`));

      await page.fill('#composer-input, textarea', caseData.text);
      await clickFirst(page, ['#composer-submit', '.composer-submit']);
      await page.waitForSelector('.clarify-q', { timeout: 90000 });
      const clarifyStep = await ledgerStep(caseKey, 'clarify');
      result.steps.push({ phase: 'clarify', ...clarifyStep.delta.delta });
      const questions = await page.evaluate(() => [...document.querySelectorAll('.clarify-q .q-text')].map((node) => node.textContent.trim()));
      result.questions = questions;
      suite.check(questions.length >= 2 && questions.length <= 3, `[${caseKey}] 2-3 clarify questions`, `${questions.length}`);
      suite.check(questions.some((question) => caseData.domainTokens.some((token) => question.includes(token))), `[${caseKey}] domain-specific questions`, questions.join(' | '));
      screenshots.push(await screenshot(page, suite, `${SHOT_PREFIX}-clarify-1440.png`, `${caseKey} clarify 1440`));

      const qCount = await page.locator('.clarify-q').count();
      for (let index = 0; index < qCount; index += 1) {
        const chip = page.locator('.clarify-q').nth(index).locator('.chip').first();
        if ((await chip.count()) > 0) await chip.click();
      }
      const beforeSearchTotal = previous.total;
      if (beforeSearchTotal > HARD_STOP - 3) throw new Error(`HARD STOP projection: ${beforeSearchTotal}/${HARD_STOP} before ${caseKey} search`);
      await clickFirst(page, ['#clarify-submit']);
      await waitForEvidence(page, 180000);
      const searchStep = await ledgerStep(caseKey, 'search');
      result.steps.push({ phase: 'search', ...searchStep.delta.delta });

      const state = await readAppState(page);
      const decision = state ? Object.values(state.decisions || {}).sort((a, b) => String(b.createdAt).localeCompare(String(a.createdAt)))[0] : null;
      if (!decision) throw new Error(`${caseKey}: app state missing decision after search`);
      result.decision_id = decision.id;
      result.answers = decision.answers;
      result.search_done = decision.search?.done || null;
      result.zhihu_calls_reported = decision.search?.done?.zhihu_calls ?? null;
      result.plan_zhihu_calls_reported = decision.search?.done?.plan_zhihu_calls ?? null;

      const evidence = await evidenceSnapshot(page);
      result.cards = evidence.cards;
      result.card_count = evidence.count;
      const stateCards = new Map((decision.search?.cards || []).map((card) => [String(card.n), card]));
      result.state_cards = [...stateCards.values()].map((card) => ({
        n: card.n,
        title: card.title,
        url: card.url,
        source_kind: card.source_kind,
        quote: card.quote,
        content_text_length: String(card.content_text || '').length,
        summary: card.summary,
      }));
      const cardDetails = evidence.cards.map((card) => {
        const source = stateCards.get(String(card.n)) || {};
        const haystack = [card.title, card.quote, source.title, source.summary].filter(Boolean).join(' ');
        return {
          n: card.n,
          title: card.title,
          quote: card.quote,
          meta: card.meta,
          source_kind: source.source_kind || '',
          url: source.url || '',
          quote_exact: Boolean(source.content_text && card.quote && String(source.content_text).includes(card.quote)),
          comment_rescue: source.source_kind === 'zhihu_comment' || /知乎高赞评论/.test(card.meta),
          gpu_relevant: GPU_RELEVANCE.test(haystack),
          offtopic_title_or_quote: OFFTOPIC_TITLE.test(`${card.title} ${card.quote}`),
          review_or_ad: REVIEW_TITLE.test(card.title),
          quote_clamp: card.quoteStyle?.webkitLineClamp || '',
        };
      });
      result.card_details = cardDetails;
      result.comment_rescue_count = cardDetails.filter((card) => card.comment_rescue).length;
      result.gpu_relevant_count = cardDetails.filter((card) => card.gpu_relevant).length;
      suite.check(evidence.count === 3, `[${caseKey}] exactly 3 quote cards`, `${evidence.count}`);
      suite.check(cardDetails.every((card) => card.quote_exact), `[${caseKey}] every quote is an exact source substring`, JSON.stringify(cardDetails.map((card) => ({ n: card.n, exact: card.quote_exact }))));
      suite.check(cardDetails.every((card) => ['zhihu_argument', 'zhihu_comment', 'global'].includes(card.source_kind)), `[${caseKey}] source_kind present`, JSON.stringify(cardDetails.map((card) => card.source_kind)));
      suite.pass(`[${caseKey}] comment rescue`, `${result.comment_rescue_count}/3 cards are zhihu_comment`);
      if (caseKey === 'gpu') {
        suite.check(cardDetails.every((card) => card.gpu_relevant), '[gpu] every card visibly about 显卡/GPU/N卡/A卡/RTX/5070/GTA6', JSON.stringify(cardDetails.map((card) => ({ n: card.n, title: card.title, quote: card.quote.slice(0, 40), ok: card.gpu_relevant }))));
        suite.check(cardDetails.every((card) => !card.offtopic_title_or_quote), '[gpu] no 负债/戒网瘾/闲鱼 title or quote', JSON.stringify(cardDetails.map((card) => card.title)));
        suite.check(cardDetails.every((card) => !card.review_or_ad), '[gpu] no review/ad title', JSON.stringify(cardDetails.map((card) => card.title)));
      }
      suite.check(evidence.cards.every((card) => card.quote && card.text.length > 0), `[${caseKey}] quote-only cards`);
      suite.check(evidence.cards.every((card) => !card.text.includes('【摘要')), `[${caseKey}] no summary poster`);
      suite.check(evidence.cards.every((card) => /知乎真实吐槽|知乎高赞评论|外站反馈/.test(card.meta)), `[${caseKey}] source label`, JSON.stringify(evidence.cards.map((card) => card.meta)));
      suite.check(evidence.cards.every((card) => !REVIEW_TITLE.test(card.title)), `[${caseKey}] no review/ad title`, JSON.stringify(evidence.cards.map((card) => card.title)));
      suite.check(evidence.cards.every((card) => card.quoteStyle?.webkitLineClamp === '2'), `[${caseKey}] quote 2-line clamp`, JSON.stringify(evidence.cards.map((card) => card.quoteStyle?.webkitLineClamp)));
      screenshots.push(await screenshot(page, suite, `${SHOT_PREFIX}-cards-1440.png`, `${caseKey} 3 cards 1440`));

      await clickFirst(page, ['[data-card-n="1"] .card-title', '[data-card-n="1"] [data-open-card]', '.evidence-card .card-title']);
      await page.waitForFunction(() => document.getElementById('reader')?.getAttribute('aria-hidden') === 'false', null, { timeout: 20000 });
      await page.waitForTimeout(700);
      const reader = await readerSnapshot(page);
      result.reader = { leftRatio: reader.leftRatio, markText: reader.markText, animation: reader.markAnimation, scroll: reader.scrollCalls.slice(-2) };
      suite.check(reader.split && reader.leftRatio >= 0.34 && reader.leftRatio <= 0.54, `[${caseKey}] split reader ~44%`, reader.leftRatio.toFixed(3));
      suite.check(reader.markText.length > 0 && /fzsFlash/.test(reader.markAnimation), `[${caseKey}] reader quote flash`, reader.markAnimation);
      suite.check(reader.scrollCalls.some((call) => call.block === 'center' && call.behavior === 'smooth'), `[${caseKey}] scroll center smooth`);
      screenshots.push(await screenshot(page, suite, `${SHOT_PREFIX}-reader-1440.png`, `${caseKey} reader flash 1440`));

      await clickFirst(page, ['#reader-sidecar-open', '.sidecar-btn']);
      await page.waitForTimeout(600);
      const reader2 = await readerSnapshot(page);
      const call = reader2.sidecarCalls[reader2.sidecarCalls.length - 1] || {};
      const frag = fragmentCheck(call.url || '');
      result.sidecar = { url: call.url, name: call.name, features: call.features, fragment: frag };
      suite.check(frag.ok, `[${caseKey}] sidecar #:~:text= 12-24 clean chars`, JSON.stringify(frag));
      suite.check(call.name === 'fanzhesou_zhihu_sidecar', `[${caseKey}] named sidecar`, call.name);
      await clickFirst(page, ['#reader-close']);

      // Warm cache and cancel metrics (both must add 0 upstream calls).
      const cookies = await context.cookies();
      const cookie = cookieHeader(cookies);
      const warm = await warmSearch(BASE, decision.id, decision.answers || [], cookie);
      result.warm = { status: warm.status, elapsed_ms: warm.elapsed_ms, meta: warm.meta, done: warm.done, evidence_count: warm.evidence?.cards?.length || 0 };
      const warmStep = await ledgerStep(caseKey, 'warm');
      result.steps.push({ phase: 'warm', ...warmStep.delta.delta });
      suite.check(warm.status === 200 && warm.done?.cache_hit === true, `[${caseKey}] warm cache hit`, JSON.stringify(warm.done));
      suite.check(warm.evidence?.cards?.length === 3, `[${caseKey}] warm still exactly 3 cards`);
      suite.check((warmStep.delta.delta.zhihu_search || 0) === 0, `[${caseKey}] warm adds 0 zhihu calls`, JSON.stringify(warmStep.delta.delta));

      const cancelled = await cancelWarm(BASE, decision.id, decision.answers || [], cookie);
      await ledgerStep(caseKey, 'cancel');
      result.cancel = cancelled;
      suite.check(cancelled.cancel_ms !== null && cancelled.cancel_ms < 2000, `[${caseKey}] cancel latency < 2s`, `${cancelled.cancel_ms}ms`);

      const searchHash = await page.evaluate(() => window.location.hash);
      await clickFirst(page, ['#to-future']);
      await page.waitForSelector('#chat-input', { timeout: 20000 });
      const replies = [];
      for (let round = 1; round <= 3; round += 1) {
        await page.fill('#chat-input', round === 1 ? '我主要是怕麻烦，也怕买早了掉价。' : '我还在犹豫，想再确认一下。');
        await page.click('#chat-send');
        await waitForChatIdle(page, round, 120000);
        await page.waitForTimeout(500);
        const chat = await chatSnapshot(page);
        replies.push(chat.assistant[chat.assistant.length - 1] || '');
      }
      result.replies = replies;
      suite.check(/[？?]\s*$/.test(replies[0].trim()), `[${caseKey}] round 1 question mark`, replies[0]);
      suite.check(/[？?]\s*$/.test(replies[1].trim()), `[${caseKey}] round 2 question mark`, replies[1]);
      suite.check(!/[？?]\s*$/.test(replies[2].trim()), `[${caseKey}] round 3 calm close`, replies[2]);
      const slopHits = replies.flatMap((reply) => SLOP.filter((phrase) => reply.includes(phrase)));
      suite.check(slopHits.length === 0, `[${caseKey}] no therapist slop`, JSON.stringify(slopHits));
      suite.check(replies.every((reply) => /\[[1-3]\]/.test(reply)), `[${caseKey}] each reply cites [n]`, JSON.stringify(replies.map((reply) => (reply.match(/\[[1-3]\]/g) || []).join(','))));
      screenshots.push(await screenshot(page, suite, `${SHOT_PREFIX}-future-1440.png`, `${caseKey} future 3 rounds 1440`));

      if (caseKey === 'gpu') {
        await page.setViewportSize({ width: 400, height: 844 });
        await page.waitForTimeout(300);
        await page.evaluate(() => {
          window.location.hash = '#/home';
        });
        await page.waitForSelector('#composer-input, textarea', { timeout: 15000 });
        const homeOverflow = await overflowSnapshot(page);
        suite.check(homeOverflow.ok, 'gpu 400 home no overflow', JSON.stringify(homeOverflow));
        screenshots.push(await screenshot(page, suite, `${SHOT_PREFIX}-home-400.png`, 'gpu home 400'));
        await page.evaluate((hash) => {
          window.location.hash = hash;
        }, searchHash);
        await page.waitForTimeout(800);
        const cards400 = await evidenceSnapshot(page);
        if (cards400.count === 3) {
          screenshots.push(await screenshot(page, suite, `${SHOT_PREFIX}-cards-400.png`, 'gpu 3 cards 400'));
          await clickFirst(page, ['[data-card-n="1"] .card-title', '.evidence-card .card-title']);
          await page.waitForTimeout(700);
          const r400 = await readerSnapshot(page);
          suite.check(r400.sheet, 'gpu 400 reader sheet', JSON.stringify({ split: r400.split, sheet: r400.sheet }));
          screenshots.push(await screenshot(page, suite, `${SHOT_PREFIX}-reader-400.png`, 'gpu reader 400'));
        } else {
          suite.fail('gpu 400 cards restored', `count=${cards400.count}`);
        }
        const overflow = await overflowSnapshot(page);
        suite.check(overflow.ok, 'gpu 400 reader no overflow', JSON.stringify(overflow));
        await page.setViewportSize({ width: 1440, height: 900 });
      }

      result.consoleErrors = diag.consoleErrors.slice(0, 5);
      result.pageErrors = diag.pageErrors.slice(0, 5);
      result.failedRequests = diag.failedRequests.slice(0, 5);
      result.externalRequests = diag.externalRequests.slice(0, 5);
      suite.check(diag.consoleErrors.length === 0, `[${caseKey}] 0 console errors`, diag.consoleErrors.slice(0, 3).join(' | '));
      suite.check(diag.pageErrors.length === 0, `[${caseKey}] 0 page errors`, diag.pageErrors.slice(0, 3).join(' | '));
      suite.check(diag.externalRequests.length === 0, `[${caseKey}] no external requests`, diag.externalRequests.slice(0, 3).join(' | '));

      const end = await readLedger();
      result.ledger_end = end.values;
      await context.close();
    }

    const finalLedger = await readLedger();
    const totalDelta = finalLedger.total - startTotal;
    const hotDelta = steps.reduce((sum, step) => sum + (step.delta.hot_list || 0), 0);
    const nonHotDelta = totalDelta - hotDelta;
    suite.meta.ledger_end = finalLedger;
    suite.meta.steps = steps;
    suite.meta.cases = caseResults;
    suite.meta.new_total = totalDelta;
    suite.meta.hot_delta = hotDelta;
    suite.meta.non_hot_delta = nonHotDelta;
    suite.check(hotDelta <= 1, 'real: hot list used at most 1 call/cache', `hot=${hotDelta}`);
    suite.check(nonHotDelta <= MAX_NEW, `real: <=${MAX_NEW} new non-hot data-API calls`, `non_hot=${nonHotDelta}`);
    suite.check(finalLedger.total <= HARD_STOP, `real: total ledger <=${HARD_STOP}/40`, `${finalLedger.total}/40`);
    suite.check(Object.keys(caseResults).length === (ONLY_CASE ? 1 : 2), 'real: requested case count completed', JSON.stringify(Object.keys(caseResults)));
    const raw = {
      generated_at: new Date().toISOString(),
      run_label: ONLY_CASE ? `${ONLY_CASE}-rerun` : 'two-case-final',
      health,
      ledger_start: suite.meta.ledger_start,
      ledger_end: finalLedger,
      total_new: totalDelta,
      hot_new: hotDelta,
      non_hot_new: nonHotDelta,
      steps,
      cases: caseResults,
      version_warning: version03 ? null : `healthz version=${health.version} (expected 0.3.x)`,
    };
    fs.writeFileSync(path.join(EVIDENCE_DIR, RAW_FILE), `${JSON.stringify(raw, null, 2)}\n`, 'utf8');
    suite.meta.metrics_raw = path.join('qa', 'v03', 'evidence', RAW_FILE);
  } catch (error) {
    suite.fail('real: flow aborted', error?.message || String(error));
    const finalLedger = await readLedger().catch(() => null);
    if (finalLedger) {
      suite.meta.ledger_end = finalLedger;
      suite.meta.new_total = finalLedger.total - startTotal;
      fs.writeFileSync(
        path.join(EVIDENCE_DIR, RAW_FILE),
        `${JSON.stringify({ generated_at: new Date().toISOString(), run_label: ONLY_CASE ? `${ONLY_CASE}-rerun` : 'two-case-final', health, ledger_start: suite.meta.ledger_start, ledger_end: finalLedger, total_new: finalLedger.total - startTotal, steps, cases: caseResults, aborted: error?.message || String(error) }, null, 2)}\n`,
        'utf8',
      );
    }
    suite.meta.steps = steps;
    suite.meta.cases = caseResults;
  } finally {
    await runtime.browser.close();
    suite.write(RESULT_FILE);
  }
  if (suite.failed) process.exitCode = 1;
}

let resultTotal = 0;
void resultTotal;

main().catch((error) => {
  console.error(error);
  process.exit(2);
});

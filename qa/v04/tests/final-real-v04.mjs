// FanZheSou v0.4 real acceptance harness.
//
// Authorized only with QA_ALLOW_BILLABLE=1. Writes only qa/v04/evidence.
//
// v0.4 contract enforced here (state + rendered DOM):
//   * clarify 2-3 domain questions
//   * 3-8 minimum-cover cards (buy <=6); atomic evidence_id + quote; no
//     review/ad/buying-guide sources; no noise; option attribution not contradicted
//   * compare: two options, 2-3 regret points per option, two evidence groups,
//     two cost groups = 6 cost columns with honest fallbacks
//   * buy: 3-4 points, 3 cost columns
//   * hit / avoided / uncertain risk badges; avoided is optional
//   * 10-round chat guard, 2-3 dynamic chips, 25-260 char replies
//   * reader split + mark flash; 10-24 char native text fragment; 400 sheet
//   * warm cache 0 calls; cancel <2s and 0 calls; Redis ledger delta
//
// A failure in any phase persists the checks already collected to
// results-final-real-v04-partial.json (and a per-phase progress file), so a
// browser crash no longer erases the run.

import fs from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { launchQaBrowser } from '../../v03/lib/page.mjs';
import { PROJECT_ROOT } from '../lib/common.mjs';
import { evaluateCaseContract, AI_SLOP } from '../lib/contract.mjs';
import { atomicWriteJson, buildMetricsRaw, computeCounts, ledgerDelta, quotaDateKey } from '../lib/result-store.mjs';

const BASE = process.env.QA_BASE || 'http://127.0.0.1:8080';
const MAX_NEW = Number(process.env.QA_MAX_NEW || 16);
const ONLY_CASE = (process.argv.find((arg) => arg.startsWith('--case=')) || '').split('=')[1] || '';
const CONTINUE_AFTER_FAIL = process.env.QA_CONTINUE_AFTER_FAIL === '1';
const REDIS_CONTAINER = process.env.QA_REDIS_CONTAINER || 'fanzhesou-redis';
const EVIDENCE = path.resolve('qa/v04/evidence');
const RESULTS_FILE = path.join(EVIDENCE, 'results-final-real-v04.json');
const PROGRESS_FILE = path.join(EVIDENCE, 'results-final-real-v04-progress.json');
const PARTIAL_FILE = path.join(EVIDENCE, 'results-final-real-v04-partial.json');
const METRICS_FILE = path.join(EVIDENCE, 'METRICS_RAW_v04.json');
const RUN_ID = new Date().toISOString().replace(/[:.]/g, '-');
const NOISE = /矿卡|二手|捡漏|翻新/i;
const DEFAULT_SUGGESTIONS = ['这个坑我能避开吗？', '展开说说这一条', '那我还该不该现在决定？'];

fs.mkdirSync(EVIDENCE, { recursive: true });

const checks = [];
let activeCase = null;

function normalizeDetail(detail) {
  if (detail === undefined || detail === null) return '';
  return typeof detail === 'string' ? detail : JSON.stringify(detail);
}

function check(ok, label, detail = '') {
  const item = { status: ok ? 'PASS' : 'FAIL', label, detail: normalizeDetail(detail) };
  checks.push(item);
  if (activeCase) {
    if (!Array.isArray(activeCase.checks)) activeCase.checks = [];
    activeCase.checks.push(item);
  }
  console.log(`${item.status}  ${label}${item.detail ? `  [${item.detail}]` : ''}`);
  return ok;
}

function fail(message) {
  throw new Error(message);
}

function head(list, count = 3) {
  return list.slice(0, count).join(', ');
}

// ---------------------------------------------------------------------------
// Redis ledger (read-only). The date is derived from server time, not hardcoded.
// ---------------------------------------------------------------------------
async function health() {
  const res = await fetch(`${BASE}/healthz`, { signal: AbortSignal.timeout(5000) });
  return res.json();
}

function ledger(dateKey) {
  const names = ['zhihu_search', 'global_search', 'hot_list', 'question_discovery', 'user_data'];
  const keys = names.map((name) => `zp:quota:${dateKey}:${name}`);
  try {
    const out = execFileSync(
      'docker',
      ['exec', REDIS_CONTAINER, 'redis-cli', '--raw', 'MGET', ...keys],
      { encoding: 'utf8', timeout: 15000 },
    );
    const values = out
      .trim()
      .split(/\r?\n/)
      .map((value) => Number(value || 0));
    const map = {};
    names.forEach((name, index) => {
      map[name] = Number.isFinite(values[index]) ? values[index] : 0;
    });
    return { values: map, total: names.reduce((sum, name) => sum + (map[name] || 0), 0), available: true, date_key: dateKey };
  } catch (error) {
    return {
      values: Object.fromEntries(names.map((name) => [name, 0])),
      total: 0,
      available: false,
      date_key: dateKey,
      error: String(error.message || error).slice(0, 240),
    };
  }
}

// ---------------------------------------------------------------------------
// SSE helpers
// ---------------------------------------------------------------------------
async function querySse(decisionId, answers, cookie) {
  const started = Date.now();
  const res = await fetch(`${BASE}/api/v1/decisions/${decisionId}/search`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'text/event-stream', ...(cookie ? { Cookie: cookie } : {}) },
    body: JSON.stringify({ answers, include_collections: false }),
    signal: AbortSignal.timeout(180000),
  });
  const text = await res.text();
  const frames = [];
  for (const block of text.split(/\n\n+/)) {
    let event = '';
    let data = '';
    for (const line of block.split(/\n/)) {
      if (line.startsWith('event: ')) event = line.slice(7);
      if (line.startsWith('data: ')) data += line.slice(6);
    }
    if (!event) continue;
    let parsed = data;
    try {
      parsed = JSON.parse(data);
    } catch {
      /* keep text */
    }
    frames.push({ event, data: parsed });
  }
  return {
    status: res.status,
    elapsed_ms: Date.now() - started,
    frames,
    meta: frames.find((frame) => frame.event === 'meta')?.data,
    done: frames.find((frame) => frame.event === 'done')?.data,
    evidence: frames.find((frame) => frame.event === 'evidence')?.data,
    plan: frames.find((frame) => frame.event === 'plan')?.data,
    summary: frames.find((frame) => frame.event === 'summary')?.data,
    regret: frames.find((frame) => frame.event === 'regret')?.data,
  };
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

async function waitForState(page, attempts = 20) {
  for (let index = 0; index < attempts; index += 1) {
    const state = await readState(page);
    if (state && state.decisions && Object.keys(state.decisions).length) return state;
    await page.waitForTimeout(100);
  }
  return null;
}

function latestDecision(state) {
  if (!state || !state.decisions) return null;
  return Object.values(state.decisions).sort((a, b) => String(b.createdAt).localeCompare(String(a.createdAt)))[0] || null;
}

function decisionById(state, id) {
  if (!state || !state.decisions) return null;
  return Object.values(state.decisions).find((item) => item.id === id) || null;
}

async function waitForEvidence(page) {
  await page.waitForFunction(
    () => document.querySelectorAll('.evidence-card:not(.is-skeleton)').length >= 3,
    null,
    { timeout: 180000 },
  );
  await page.waitForSelector('#to-future', { timeout: 180000 });
  await page.waitForFunction(
    () => document.querySelectorAll('.regret-point').length >= 1,
    null,
    { timeout: 30000 },
  );
}

async function chooseAnswers(page) {
  const count = await page.locator('.clarify-q').count();
  let answered = 0;
  for (let index = 0; index < count; index += 1) {
    const chip = page.locator('.clarify-q').nth(index).locator('.chip').first();
    if (await chip.count()) {
      await chip.click();
      answered += 1;
    }
  }
  return { count, answered };
}

async function sendChat(page, text, expectedAssistant) {
  await page.fill('#chat-input', text);
  await page.click('#chat-send');
  await page.waitForFunction(
    (expected) => document.querySelectorAll('.assistant-meta').length >= expected,
    expectedAssistant,
    { timeout: 120000 },
  );
}

async function suggestions(page) {
  return (await page.locator('.suggest-chip').allTextContents()).map((value) => value.trim()).filter(Boolean);
}

function fragmentFromUrl(rawUrl) {
  const marker = '#:~:text=';
  const index = String(rawUrl || '').indexOf(marker);
  if (index < 0) return '';
  try {
    return decodeURIComponent(String(rawUrl).slice(index + marker.length).split('&')[0]);
  } catch {
    return String(rawUrl).slice(index + marker.length);
  }
}

function fragmentMatchesQuote(fragment, quote) {
  const clean = String(quote || '').replace(/[\s\u3000]+/g, '');
  return Boolean(fragment) && clean.includes(fragment);
}

// ---------------------------------------------------------------------------
// DOM snapshots used by DOM-only contract checks.
// ---------------------------------------------------------------------------
async function evidenceGroups(page) {
  return page.evaluate(() =>
    [...document.querySelectorAll('.evidence-group')].map((group) => ({
      title: String(group.querySelector('.evidence-group-title')?.textContent || '').trim(),
      cards: [...group.querySelectorAll('.evidence-card')].map((card) => Number(card.dataset.cardN)),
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

async function regretGroups(page) {
  return page.evaluate(() =>
    [...document.querySelectorAll('.regret-group')].map((group) => ({
      title: String(group.querySelector('.regret-group-title')?.textContent || '').trim(),
      points: group.querySelectorAll('.regret-point').length,
      folds: group.querySelectorAll('.avoided-fold').length,
    })),
  );
}

async function badgeCounts(page) {
  return page.evaluate(() => ({
    // Scope to regret rows: the cost panel also uses a risk badge as a hint,
    // which is not a risk point and must not inflate these counts.
    hit: document.querySelectorAll('.regret-point .risk-badge-hit').length,
    avoided: document.querySelectorAll('.regret-point .risk-badge-avoided').length,
    uncertain: document.querySelectorAll('.regret-point .risk-badge-uncertain').length,
    avoidsFolds: document.querySelectorAll('.avoided-fold').length,
    summary: document.querySelectorAll('.risk-summary').length,
  }));
}

// ---------------------------------------------------------------------------
// Case runner
// ---------------------------------------------------------------------------
async function runCase(runtime, caseData, result) {
  const tag = result.case;
  const context = await runtime.browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' });
  await context.addInitScript(() => {
    window.__sidecarCalls = window.__sidecarCalls || [];
    const realOpen = window.open;
    window.open = function (url, name, features) {
      window.__sidecarCalls.push({ url: String(url || ''), name: String(name || ''), features: String(features || '') });
      return { focus() {}, closed: false, close() {} };
    };
    void realOpen;
  });
  const page = await context.newPage();
  const consoleErrors = [];
  const pageErrors = [];
  page.on('console', (message) => {
    if (message.type() === 'error') consoleErrors.push(message.text());
  });
  page.on('pageerror', (error) => pageErrors.push(String(error)));
  const screenshots = [];
  const shot = async (name) => {
    const file = path.join(EVIDENCE, `v04-${tag}-${name}.png`);
    await page.screenshot({ path: file, animations: 'disabled' });
    screenshots.push(path.basename(file));
    result.screenshots = screenshots.slice();
    return path.basename(file);
  };
  const phase = (name) => {
    result.phase = name;
    runtime.progress();
  };

  result.status = 'running';
  result.phase = 'bootstrap';
  result.consoleErrors = consoleErrors;
  result.pageErrors = pageErrors;
  result.screenshots = screenshots;
  result.checks = [];

  try {
    phase('clarify');
    const beforeAll = ledger(runtime.dateKey);
    result.ledger_start = beforeAll;
    check(beforeAll.available, `[${tag}] Redis ledger readable for ${runtime.dateKey}`, beforeAll.available ? `${beforeAll.total}` : beforeAll.error);

    await page.goto(`${BASE}/`, { waitUntil: 'domcontentloaded', timeout: 30000 });
    await page.waitForSelector('#composer-input', { timeout: 20000 });
    await page.fill('#composer-input', caseData.text);
    await page.click('#composer-submit');
    await page.waitForSelector('.clarify-q', { timeout: 120000 });
    const questions = await page.evaluate(() =>
      [...document.querySelectorAll('.clarify-q .q-text')].map((node) => String(node.textContent || '').trim()),
    );
    result.questions = questions;
    check(questions.length >= 2 && questions.length <= 3, `[${tag}] clarify 2-3 questions`, `${questions.length}`);
    check(
      questions.some((question) => caseData.tokens.some((token) => question.includes(token))),
      `[${tag}] domain questions`,
      questions.join(' | '),
    );
    const { count: questionCount, answered } = await chooseAnswers(page);
    check(answered >= 2 && answered === questionCount, `[${tag}] every clarify question answered`, `${answered}/${questionCount}`);
    await shot('clarify-1440');

    phase('search');
    const searchStarted = Date.now();
    await page.click('#clarify-submit');
    await waitForEvidence(page);
    result.search_elapsed_ms = Date.now() - searchStarted;
    const afterSearch = ledger(runtime.dateKey);
    result.ledger_after_search = afterSearch;
    const searchDelta = afterSearch.total - beforeAll.total;
    result.ledger_delta = ledgerDelta(beforeAll, afterSearch);
    check(afterSearch.available && beforeAll.available, `[${tag}] ledger readable before and after search`, `${beforeAll.total}->${afterSearch.total}`);
    check(searchDelta <= MAX_NEW, `[${tag}] new API calls <=${MAX_NEW}`, String(searchDelta));
    await shot('search-1440');

    phase('state');
    const state = await waitForState(page);
    const decision = latestDecision(state);
    if (!decision) fail(`${tag}: app state missing after search`);
    result.decision_id = decision.id;
    const search = decision.search || {};
    result.search_done = search.done || null;
    result.plan = search.plan || null;
    result.summary = search.summary || '';
    result.cards = search.cards || [];
    result.points = search.regret || [];
    result.option_regrets = search.optionRegrets || [];
    result.exit_cost = search.exitCost || null;
    result.verification = search.verification || (search.done && search.done.verification) || null;

    // The reusable deterministic contract (also exercised by the zero-billable
    // evidence audit). DOM-only assertions follow below.
    const contractChecks = evaluateCaseContract(result);
    for (const item of contractChecks) check(item.ok, `[${tag}] ${item.label}`, item.detail);
    result.contract = {
      checks: contractChecks.length,
      fail: contractChecks.filter((item) => !item.ok).length,
    };

    // Evidence groups / regret groups / cost grid / risk badges.
    phase('dom');
    const groups = await evidenceGroups(page);
    if (caseData.mode === 'compare') {
      check(groups.length === 2, `[${tag}] two evidence groups rendered`, groups.map((group) => group.title).join(' | '));
      const labels = (result.plan && result.plan.options ? result.plan.options : []).map((option) => option.label);
      for (const label of labels) {
        const group = groups.find((item) => item.title.includes(label));
        const expected = result.cards.filter((card) => card.option === label).length;
        check(Boolean(group), `[${tag}] evidence group for ${label}`, groups.map((item) => item.title).join(' | '));
        if (group) check(group.cards.length === expected, `[${tag}] ${label} evidence group card count`, `${group.cards.length}/${expected}`);
      }
      const groupCards = groups.reduce((sum, group) => sum + group.cards.length, 0);
      check(groupCards === result.cards.length, `[${tag}] evidence groups cover every card`, `${groupCards}/${result.cards.length}`);
      check(!(await page.locator('.evidence-group-title', { hasText: '补充证据' }).count()), `[${tag}] no unattributed supplement group`);
    }

    const regrets = await regretGroups(page);
    check(regrets.length === (caseData.mode === 'compare' ? 2 : 1), `[${tag}] regret groups rendered`, `${regrets.length}`);
    const renderedPoints = regrets.reduce((sum, group) => sum + group.points, 0);
    check(renderedPoints === result.points.length, `[${tag}] every regret point rendered`, `${renderedPoints}/${result.points.length}`);
    if (caseData.mode === 'compare') {
      for (const label of (result.plan?.options || []).map((option) => option.label)) {
        const group = regrets.find((item) => item.title.includes(label));
        const expected = result.points.filter((point) => point.option === label).length;
        check(Boolean(group), `[${tag}] regret group for ${label}`, regrets.map((item) => item.title).join(' | '));
        if (group) check(group.points === expected, `[${tag}] ${label} rendered point count`, `${group.points}/${expected}`);
      }
    }

    const costs = await costGroups(page);
    if (caseData.mode === 'compare') {
      check(costs.length === 2, `[${tag}] two cost groups rendered`, costs.map((group) => group.title).join(' | '));
      check(costs.every((group) => group.cells.length === 3), `[${tag}] 3 cost columns per option`, costs.map((group) => group.cells.length).join(','));
      const allCells = costs.flatMap((group) => group.cells);
      check(allCells.length === 6, `[${tag}] six cost columns total`, String(allCells.length));
      check(allCells.every((cell) => cell.value && cell.value.length > 0 && cell.label), `[${tag}] every cost column has label + value`, allCells.map((cell) => `${cell.label}=${cell.value.slice(0, 18)}`).join(' | '));
      for (const label of (result.plan?.options || []).map((option) => option.label)) {
        check(costs.some((group) => group.title.includes(label)), `[${tag}] cost group for ${label}`, costs.map((group) => group.title).join(' | '));
      }
    } else {
      check(costs.length === 0, `[${tag}] buy mode renders one flat cost grid (no compare groups)`, String(costs.length));
      const buyCells = await page.evaluate(() =>
        [...document.querySelectorAll('.exit-cell')].map((cell) => ({
          label: String(cell.querySelector('.exit-label')?.textContent || '').trim(),
          value: String(cell.querySelector('.exit-value')?.textContent || '').trim(),
        })),
      );
      check(buyCells.length === 3, `[${tag}] 3 buy cost columns`, String(buyCells.length));
      check(buyCells.every((cell) => cell.value && cell.value.length > 0 && cell.label), `[${tag}] every buy cost column has label + value`, buyCells.map((cell) => `${cell.label}=${cell.value.slice(0, 18)}`).join(' | '));
    }

    const badges = await badgeCounts(page);
    const hitCount = result.points.filter((point) => point.user_match === 'hit').length;
    const avoidedCount = result.points.filter((point) => point.user_match === 'avoided').length;
    const uncertainCount = result.points.filter((point) => point.user_match === 'uncertain').length;
    check(badges.summary >= 1, `[${tag}] risk summary rendered`, String(badges.summary));
    check(badges.hit === hitCount, `[${tag}] hit badges match points`, `${badges.hit}/${hitCount}`);
    check(badges.uncertain === uncertainCount, `[${tag}] uncertain badges match points`, `${badges.uncertain}/${uncertainCount}`);
    check(badges.avoided === avoidedCount, `[${tag}] avoided badges match points`, `${badges.avoided}/${avoidedCount}`);
    if (avoidedCount === 0) {
      check(badges.avoidsFolds === 0, `[${tag}] no avoided fold when no avoided risk exists`, String(badges.avoidsFolds));
    } else {
      const groupsWithAvoided = regrets.filter((group) => group.folds > 0).length;
      check(badges.avoidsFolds === groupsWithAvoided && badges.avoidsFolds >= 1, `[${tag}] avoided fold only where avoided risk exists`, `${badges.avoidsFolds}/${groupsWithAvoided}`);
    }

    // Reader split + native text fragment + sidecar.
    phase('reader');
    await page.locator('.evidence-card .card-title').first().click();
    await page.waitForSelector('.workbench.is-split', { timeout: 10000 });
    await page.waitForSelector('mark.fzs-quote-flash', { timeout: 10000 });
    const markText = (await page.locator('mark.fzs-quote-flash').first().textContent()).trim();
    check(markText.length > 0, `[${tag}] reader quote mark rendered`, markText.slice(0, 40));
    check((await page.locator('iframe').count()) === 0, `[${tag}] reader never iframes Zhihu`);
    await shot('reader-1440');
    await page.click('#reader-sidecar-open');
    await page.waitForFunction(() => (window.__sidecarCalls || []).length > 0, null, { timeout: 10000 });
    const sidecar = await page.evaluate(() => window.__sidecarCalls[window.__sidecarCalls.length - 1]);
    const fragment = fragmentFromUrl(sidecar.url);
    const firstCard = result.cards[0] || {};
    result.fragment = fragment;
    result.fragment_length = Array.from(fragment).length;
    check(Array.from(fragment).length >= 10 && Array.from(fragment).length <= 24, `[${tag}] text fragment 10-24 chars`, `${Array.from(fragment).length}`);
    check(fragmentMatchesQuote(fragment, firstCard.quote), `[${tag}] text fragment is a native substring of the card quote`, `${fragment}`);
    check(sidecar.name === 'fanzhesou_zhihu_sidecar', `[${tag}] named Zhihu sidecar window`, sidecar.name);
    check(/popup=yes/.test(sidecar.features) && !/noopener/.test(sidecar.features), `[${tag}] sidecar keeps opener/login`, sidecar.features);
    await page.click('#reader-close');

    // Free-form chat: two rounds, dynamic chips, no repeated excluded risk.
    phase('chat');
    await page.click('#to-future');
    await page.waitForSelector('#chat-input', { timeout: 20000 });
    const roundLabel = (await page.locator('.round-label').first().textContent()).trim();
    check(roundLabel.includes('最多 10 轮'), `[${tag}] free-form chat 10-round guard`, roundLabel);
    const sourceGuard = runtime.chatGuard;
    check(sourceGuard.appMaxRounds === 10 && sourceGuard.serverMaxRounds === 10, `[${tag}] max rounds are 10 in web + server source`, JSON.stringify(sourceGuard));

    await sendChat(page, caseData.chat, 1);
    const stateAfterFirst = await waitForState(page);
    const decisionAfterFirst = decisionById(stateAfterFirst, decision.id);
    const messagesAfterFirst = (decisionAfterFirst?.chat?.messages || []).filter((item) => item.role === 'assistant' && item.content);
    const firstReply = messagesAfterFirst[messagesAfterFirst.length - 1]?.content || '';
    const firstChips = await suggestions(page);
    result.replies = [firstReply];
    result.chips_round1 = firstChips;
    check(firstReply.length >= 25 && firstReply.length <= 260, `[${tag}] free reply natural length`, `${firstReply.length}`);
    check(!AI_SLOP.some((phrase) => firstReply.includes(phrase)), `[${tag}] free reply no template/AI slop`);
    check(!firstReply.includes('...') && !firstReply.includes('……'), `[${tag}] no ellipsis truncation`);
    check(firstChips.length >= 2 && firstChips.length <= 3, `[${tag}] 2-3 dynamic suggestion chips`, `${firstChips.length}`);
    check(
      firstChips.length > 0 && JSON.stringify(firstChips) !== JSON.stringify(DEFAULT_SUGGESTIONS),
      `[${tag}] suggestion chips are contextual, not the static fallback`,
      firstChips.join(' | '),
    );
    const firstCites = [...firstReply.matchAll(/\[(\d+)\]/g)].map((match) => Number(match[1]));
    const cardNs = new Set(result.cards.map((card) => card.n));
    check(firstCites.every((n) => cardNs.has(n)), `[${tag}] reply citations resolve to real cards`, JSON.stringify(firstCites));
    check(!caseData.excludeRepeat.test(firstReply), `[${tag}] reply does not repeat a risk the user excluded`, firstReply.slice(0, 100));

    // Round 2: clicking a chip is both a chat round and a dynamic-chip test.
    const secondText = firstChips[0] || '那我再想想。';
    const sendButton = page.locator('.suggest-chip').first();
    if (await sendButton.count()) await sendButton.click();
    else await sendChat(page, secondText, 2);
    await page.waitForFunction(() => document.querySelectorAll('.assistant-meta').length >= 2, null, { timeout: 120000 });
    const stateAfterSecond = await waitForState(page);
    const decisionAfterSecond = decisionById(stateAfterSecond, decision.id);
    const assistantMessages = (decisionAfterSecond?.chat?.messages || []).filter((item) => item.role === 'assistant' && item.content);
    const secondReply = assistantMessages[assistantMessages.length - 1]?.content || '';
    const secondChips = await suggestions(page);
    result.replies = assistantMessages.map((item) => item.content);
    result.chips_round2 = secondChips;
    check(secondReply.length >= 25 && secondReply.length <= 260, `[${tag}] second reply natural length`, `${secondReply.length}`);
    check(!AI_SLOP.some((phrase) => secondReply.includes(phrase)), `[${tag}] second reply no template/AI slop`);
    check(secondChips.length >= 2 && secondChips.length <= 3, `[${tag}] 2-3 dynamic chips after round 2`, `${secondChips.length}`);
    check(JSON.stringify(firstChips) !== JSON.stringify(secondChips), `[${tag}] chips change with context`, `${firstChips.join('/')} -> ${secondChips.join('/')}`);
    check((await page.locator('.suggest-chip').count()) >= 2, `[${tag}] chips remain clickable before the 10-round cap`);
    const secondCites = [...secondReply.matchAll(/\[(\d+)\]/g)].map((match) => Number(match[1]));
    check(secondCites.every((n) => cardNs.has(n)), `[${tag}] second reply citations resolve to real cards`, JSON.stringify(secondCites));
    const nextRoundLabel = (await page.locator('.round-label').first().textContent()).trim();
    check(nextRoundLabel.includes('第 3 轮') && nextRoundLabel.includes('最多 10 轮'), `[${tag}] round counter advances under the 10-round cap`, nextRoundLabel);
    check((await page.locator('#future-cta .outcome-panel').count()) === 1, `[${tag}] persistent close/archive CTA`);
    check((await page.locator('#outcome-dissuaded').count()) === 1 && (await page.locator('#outcome-committed').count()) === 1, `[${tag}] both outcome actions available`);
    await shot('future-1440');

    // Warm cache + cancel: both must spend zero new upstream calls.
    phase('warm-cancel');
    const cookies = await context.cookies();
    const cookie = cookies
      .filter((item) => item.name === 'fzs_uid' || item.name === 'fzs_session')
      .map((item) => `${item.name}=${item.value}`)
      .join('; ');
    const answers = decisionAfterSecond?.answers || decision.answers || [];
    const beforeWarm = ledger(runtime.dateKey);
    const warm = await querySse(decision.id, answers, cookie);
    const afterWarm = ledger(runtime.dateKey);
    result.warm = { elapsed_ms: warm.elapsed_ms, done: warm.done, meta: warm.meta, ledger: afterWarm };
    check(warm.status === 200 && warm.done?.cache_hit === true, `[${tag}] warm cache hit`, warm.done?.cache_hit);
    check(afterWarm.total === beforeWarm.total, `[${tag}] warm adds 0 calls`, `${beforeWarm.total}->${afterWarm.total}`);
    check(Number(warm.done?.llm_calls || 0) === 0 && Number(warm.done?.zhihu_calls || 0) === 0, `[${tag}] warm spends 0 LLM/Zhihu calls`, JSON.stringify({ llm: warm.done?.llm_calls, zhihu: warm.done?.zhihu_calls }));
    check(warm.evidence?.cards?.length === result.cards.length, `[${tag}] warm keeps every card`, `${warm.evidence?.cards?.length}/${result.cards.length}`);
    const controller = new AbortController();
    const cancelStart = Date.now();
    try {
      const response = await fetch(`${BASE}/api/v1/decisions/${decision.id}/search`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'text/event-stream', ...(cookie ? { Cookie: cookie } : {}) },
        body: JSON.stringify({ answers, include_collections: false }),
        signal: controller.signal,
      });
      const reader = response.body.getReader();
      await reader.read();
      result.cancel = { cancel_ms: Date.now() - cancelStart };
      controller.abort();
      await reader.read().catch(() => {});
    } catch {
      result.cancel = { cancel_ms: Date.now() - cancelStart };
    }
    check(result.cancel.cancel_ms < 2000, `[${tag}] cancel latency <2s`, `${result.cancel.cancel_ms}ms`);
    const afterCancel = ledger(runtime.dateKey);
    result.ledger_after_cancel = afterCancel;
    check(afterCancel.total === afterWarm.total, `[${tag}] cancel adds 0 calls`, `${afterWarm.total}->${afterCancel.total}`);

    // 400px reader sheet, reached by going back to the search view first.
    phase('mobile-400');
    const backLink = page.locator('.back-link').first();
    if (await backLink.count()) await backLink.click();
    await page.waitForSelector('.evidence-card', { timeout: 20000 });
    await page.setViewportSize({ width: 400, height: 844 });
    await page.waitForTimeout(300);
    await page.locator('.evidence-card .card-title').first().click();
    await page.waitForSelector('.reader.is-sheet-open', { timeout: 10000 });
    const overflow = await page.evaluate(() => {
      const reader = document.getElementById('reader');
      return {
        scrollWidth: document.documentElement.scrollWidth,
        clientWidth: document.documentElement.clientWidth,
        bodyScrollWidth: document.body.scrollWidth,
        readerWidth: reader ? Math.round(reader.getBoundingClientRect().width) : 0,
      };
    });
    result.mobile_400 = overflow;
    check(overflow.scrollWidth <= 401 && overflow.clientWidth === 400 && overflow.bodyScrollWidth <= 401, `[${tag}] 400 reader no horizontal overflow`, JSON.stringify(overflow));
    check(overflow.readerWidth >= 380, `[${tag}] 400 reader sheet fills the viewport width`, `${overflow.readerWidth}`);
    await shot('reader-400');
    await page.click('#reader-close');

    phase('diagnostics');
    check(consoleErrors.length === 0, `[${tag}] 0 console errors`, head(consoleErrors, 2));
    check(pageErrors.length === 0, `[${tag}] 0 page errors`, head(pageErrors, 2));
    result.consoleErrors = consoleErrors;
    result.pageErrors = pageErrors;

    const afterAll = ledger(runtime.dateKey);
    result.ledger_end = afterAll;
    result.new_calls = afterAll.total - beforeAll.total;
    check(result.new_calls <= MAX_NEW, `[${tag}] total new calls <=${MAX_NEW}`, `${result.new_calls}`);
    result.status = 'complete';
    result.finished_at = new Date().toISOString();
    result.screenshots = screenshots.slice();
    return result;
  } catch (error) {
    result.status = 'failed';
    result.error = {
      phase: result.phase,
      message: error && error.message ? String(error.message) : String(error),
      stack: error && error.stack ? String(error.stack).split('\n').slice(0, 5).join('\n') : '',
    };
    result.screenshots = screenshots.slice();
    check(false, `[${tag}] harness completed every phase`, `${result.phase}: ${result.error.message}`.slice(0, 300));
    result.finished_at = new Date().toISOString();
    throw error;
  } finally {
    await context.close().catch(() => {});
  }
}

// ---------------------------------------------------------------------------
// Suite persistence
// ---------------------------------------------------------------------------
function persist(results, kind) {
  results.finished_at = new Date().toISOString();
  results.status = results.status || 'running';
  results.counts = computeCounts(results.checks || checks);
  const end = ledger(results.date_key);
  results.ledger_end = end;
  if (results.baseline && results.baseline.available && end.available) {
    results.total_new = end.total - results.baseline.total;
  }
  const snapshot = JSON.parse(JSON.stringify(results));
  if (kind === 'progress') {
    atomicWriteJson(PROGRESS_FILE, snapshot);
    return snapshot;
  }
  if (kind === 'partial') {
    atomicWriteJson(RESULTS_FILE, snapshot);
    atomicWriteJson(PARTIAL_FILE, snapshot);
  } else {
    atomicWriteJson(RESULTS_FILE, snapshot);
    if (fs.existsSync(PARTIAL_FILE)) fs.rmSync(PARTIAL_FILE, { force: true });
  }
  atomicWriteJson(METRICS_FILE, buildMetricsRaw(snapshot));
  return snapshot;
}

function readChatGuard() {
  const app = fs.readFileSync(path.join(PROJECT_ROOT, 'web', 'app.js'), 'utf8');
  const handlers = fs.readFileSync(path.join(PROJECT_ROOT, 'cmd', 'server', 'handlers_search.go'), 'utf8');
  const appMatch = /const MAX_ROUNDS = (\d+);/.exec(app);
  const serverMatch = /const maxSimulationRounds\s*=\s*(\d+)/.exec(handlers);
  return {
    appMaxRounds: appMatch ? Number(appMatch[1]) : null,
    serverMaxRounds: serverMatch ? Number(serverMatch[1]) : null,
  };
}

async function main() {
  if (process.env.QA_ALLOW_BILLABLE !== '1') {
    console.error('REFUSED: set QA_ALLOW_BILLABLE=1 after explicit approval.');
    process.exitCode = 3;
    return;
  }
  const startedAt = new Date();
  const healthInfo = await health();
  const dateKey = (healthInfo && healthInfo.quota_date) || quotaDateKey(healthInfo.time);
  const baseline = ledger(dateKey);
  const results = {
    suite: 'final-real-v04',
    run_id: RUN_ID,
    contract_version: 'v0.4',
    status: 'running',
    started_at: startedAt.toISOString(),
    base: BASE,
    max_new: MAX_NEW,
    date_key: dateKey,
    health: healthInfo,
    baseline,
    cases: {},
    checks,
  };
  const chatGuard = readChatGuard();
  check(healthInfo.ok === true, 'real: backend healthy', JSON.stringify({ version: healthInfo.version, storage: healthInfo.storage, cache: healthInfo.cache }));
  check(String(healthInfo.version).startsWith('0.4'), 'real: /healthz version is 0.4.x', healthInfo.version);
  check(baseline.available, 'real: ledger snapshot', baseline.available ? `${baseline.total}` : baseline.error);
  check(chatGuard.appMaxRounds === 10 && chatGuard.serverMaxRounds === 10, 'real: 10-round chat guard in web + server source', JSON.stringify(chatGuard));

  const cases = [
    {
      key: 'gpu_compare',
      mode: 'compare',
      text: '我现在想买一块显卡打游戏，我买A卡还是N卡',
      tokens: ['显卡', 'A卡', 'N卡', '光追', '显存', '驱动', '电源'],
      chat: '电源查过了，850W够用，别再说电源。我就想买新卡。',
      excludeRepeat: /电源.{0,8}(不够|带不动|要换|功率不足)/,
    },
    {
      key: 'vacuum',
      mode: 'buy',
      text: '预算 4000，租房养猫，想买一台带基站的扫地机器人，值不值得？',
      tokens: ['扫地机器人', '猫', '基站', '租房', '拖布', '维护'],
      chat: '基站我每周刷，拖布有三块轮换，这两个坑别再重复了。',
      excludeRepeat: /(基站|拖布).{0,8}(会|容易|还是|可能).{0,8}(发霉|闷|臭|异味)/,
    },
  ].filter((item) => !ONLY_CASE || item.key === ONLY_CASE);
  if (!cases.length) fail(`unknown --case=${ONLY_CASE}`);

  let runtime = null;
  try {
    runtime = await launchQaBrowser();
  } catch (error) {
    results.status = 'failed';
    results.error = { phase: 'browser-launch', message: String(error.message || error) };
    check(false, 'real: Chrome for Testing 159 launched', String(error.message || error));
    persist(results, 'partial');
    console.error(error.stack || error.message || String(error));
    process.exitCode = 1;
    return;
  }
  check(runtime.version.startsWith('159.'), 'real: Chrome for Testing 159', runtime.version);
  const context = {
    browser: runtime.browser,
    version: runtime.version,
    dateKey,
    chatGuard,
    progress: () => persist(results, 'progress'),
  };

  let fatal = null;
  try {
    for (const caseData of cases) {
      const result = {
        case: caseData.key,
        text: caseData.text,
        status: 'pending',
        phase: 'created',
        checks: [],
        screenshots: [],
      };
      results.cases[caseData.key] = result;
      activeCase = result;
      persist(results, 'progress');
      try {
        await runCase(context, caseData, result);
        result.status = 'complete';
        activeCase = null;
        persist(results, 'progress');
      } catch (error) {
        activeCase = null;
        results.status = 'failed';
        if (!result.error) {
          result.status = 'failed';
          result.error = {
            phase: result.phase || 'setup',
            message: error && error.message ? String(error.message) : String(error),
            stack: error && error.stack ? String(error.stack).split('\n').slice(0, 6).join('\n') : '',
          };
          const failItem = {
            status: 'FAIL',
            label: `[${caseData.key}] harness completed every phase`,
            detail: `${result.phase || 'setup'}: ${result.error.message}`.slice(0, 300),
          };
          result.checks.push(failItem);
          checks.push(failItem);
        }
        results.error = {
          case: caseData.key,
          phase: result.error.phase,
          message: result.error.message,
          stack: result.error.stack,
        };
        persist(results, 'partial');
        fatal = error;
        if (!CONTINUE_AFTER_FAIL) break;
      }
    }
  } catch (error) {
    fatal = fatal || error;
    results.status = 'failed';
    results.error = { phase: 'suite', message: String(error.message || error) };
  } finally {
    activeCase = null;
    await runtime.browser.close().catch(() => {});
  }

  if (!fatal) results.status = 'complete';
  const endLedger = ledger(dateKey);
  const totalNew = endLedger.available && baseline.available ? endLedger.total - baseline.total : null;
  check(totalNew !== null && totalNew <= MAX_NEW, `real: total new calls <=${MAX_NEW}`, totalNew === null ? 'ledger unavailable' : String(totalNew));
  results.ledger_end = endLedger;
  results.total_new = totalNew;
  const finalSnapshot = persist(results, fatal ? 'partial' : 'final');
  const pass = checks.every((item) => item.status === 'PASS') && finalSnapshot.status === 'complete';
  console.log(`\nRESULT final-real-v04: ${finalSnapshot.counts.pass} passed, ${finalSnapshot.counts.fail} failed, new ${finalSnapshot.total_new ?? 'n/a'}/${MAX_NEW}, status ${finalSnapshot.status}`);
  if (fatal) {
    console.error(fatal.stack || fatal.message || String(fatal));
    console.error(`PARTIAL saved: ${PARTIAL_FILE}`);
  }
  if (!pass) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error.stack || error.message || String(error));
  process.exitCode = 1;
});

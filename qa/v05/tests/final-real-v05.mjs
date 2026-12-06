// FanZheSou v0.5 real acceptance harness (two cases, billable).
//
// Refuses to run unless QA_ALLOW_BILLABLE=1. Writes only qa/v05/evidence.
// Cap: QA_MAX_NEW new Zhihu/global calls per run, default 12 (<= 12 required).
//
// Cases:
//   1) compare 我想学计算机，不知道是做软件还是做硬件？
//      — two top summary cards, two original-quote groups titled 选{option}的后悔点,
//        quote-first cards, no 证据 word, no chips, no cost/dataset sections,
//        two chat branch tabs with isolated messages, compare reply has no 想买.
//   2) buy 预算 4000，租房养猫，想买一台带基站的扫地机器人，值不值得？
//      — verifies the consumer opening guide text and the single 知乎用户的后悔点
//        group, with one branch tab.
//
// The DOM contract lives in lib/ui.mjs (shared with the mock browser suite); the
// deterministic payload contract lives in lib/contract.mjs (shared with the
// zero-billable evidence audit). Neither is duplicated here.
//
// Not in this gate (keeps the call budget small): warm-cache replay and cancel
// latency — v0.4 rules, not part of the v0.5 contract.
//
// A failure in any phase persists the checks already collected to
// results-final-real-v05-partial.json and a per-phase progress file.

import fs from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { launchQaBrowser } from '../../v03/lib/page.mjs';
import { evaluateCaseContract, failedChecks, resolveBranches } from '../lib/contract.mjs';
import {
  checkChatAfterReload,
  checkChatBranches,
  checkResult400,
  checkResultLayout,
  openChat,
  payloadFromDecision,
  withRenderedTopCards,
  backToResult,
  waitForResult,
} from '../lib/ui.mjs';
import { atomicWriteJson, buildMetricsRaw, computeCounts, ledgerDelta, quotaDateKey } from '../lib/result-store.mjs';

const BASE = process.env.QA_BASE || 'http://127.0.0.1:8080';
const MAX_NEW = Number(process.env.QA_MAX_NEW || 12);
const MAX_NEW_PER_CASE = Number(process.env.QA_MAX_NEW_PER_CASE || 6);
const ONLY_CASE = (process.argv.find((arg) => arg.startsWith('--case=')) || '').split('=')[1] || '';
const CONTINUE_AFTER_FAIL = process.env.QA_CONTINUE_AFTER_FAIL === '1';
const REDIS_CONTAINER = process.env.QA_REDIS_CONTAINER || 'fanzhesou-redis';
const EVIDENCE = path.resolve('qa/v05/evidence');
const RESULTS_FILE = path.join(EVIDENCE, 'results-final-real-v05.json');
const PROGRESS_FILE = path.join(EVIDENCE, 'results-final-real-v05-progress.json');
const PARTIAL_FILE = path.join(EVIDENCE, 'results-final-real-v05-partial.json');
const METRICS_FILE = path.join(EVIDENCE, 'METRICS_RAW_v05.json');
const RUN_ID = new Date().toISOString().replace(/[:.]/g, '-');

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

/** Suite-shaped adapter so lib/ui.mjs checks land in this harness's log. */
function checker() {
  return {
    check: (ok, label, detail) => check(Boolean(ok), label, detail),
    pass: (label, detail) => check(true, label, detail),
    fail: (label, detail) => check(false, label, detail),
    pending: (label, detail) => check(true, `PENDING ${label}`, detail),
  };
}

function fail(message) {
  throw new Error(message);
}

function head(list, count = 3) {
  return list.slice(0, count).join(', ');
}

// ---------------------------------------------------------------------------
// Redis ledger (read-only). The date comes from /healthz, never hardcoded.
// ---------------------------------------------------------------------------
async function health() {
  const res = await fetch(`${BASE}/healthz`, { signal: AbortSignal.timeout(5000) });
  return res.json();
}

function ledger(dateKey) {
  const names = ['zhihu_search', 'global_search', 'hot_list', 'question_discovery', 'user_data'];
  const keys = names.map((name) => `zp:quota:${dateKey}:${name}`);
  try {
    const out = execFileSync('docker', ['exec', REDIS_CONTAINER, 'redis-cli', '--raw', 'MGET', ...keys], {
      encoding: 'utf8',
      timeout: 15000,
    });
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

// waitForResult is the shared state-first helper from lib/ui.mjs.

// ---------------------------------------------------------------------------
// Case runner
// ---------------------------------------------------------------------------
async function runCase(runtime, caseData, result) {
  const tag = result.case;
  const context = await runtime.browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' });
  const page = await context.newPage();
  const consoleErrors = [];
  const pageErrors = [];
  page.on('console', (message) => {
    if (message.type() === 'error') consoleErrors.push(message.text());
  });
  page.on('pageerror', (error) => pageErrors.push(String(error)));
  const screenshots = [];
  const shot = async (name) => {
    const file = path.join(EVIDENCE, `v05-${tag}-${name}.png`);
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
    await page.waitForSelector('.clarify-q', { timeout: 180000 });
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
    await waitForResult(page);
    result.search_elapsed_ms = Date.now() - searchStarted;
    const afterSearch = ledger(runtime.dateKey);
    result.ledger_after_search = afterSearch;
    const searchDelta = afterSearch.total - beforeAll.total;
    result.ledger_delta = ledgerDelta(beforeAll, afterSearch);
    check(afterSearch.available && beforeAll.available, `[${tag}] ledger readable before and after search`, `${beforeAll.total}->${afterSearch.total}`);
    check(searchDelta <= MAX_NEW_PER_CASE, `[${tag}] search new calls <=${MAX_NEW_PER_CASE}`, String(searchDelta));
    await shot('search-1440');

    phase('state');
    // waitForResult already required app search.status === 'done', so the state
    // write is complete; a tiny stability poll only covers storage flush.
    let state = null;
    for (let index = 0; index < 10 && !state; index += 1) {
      state = await readState(page);
      if (!state) await page.waitForTimeout(100);
    }
    const decision = latestDecision(state);
    if (!decision) fail(`${tag}: app state missing after search`);
    result.decision_id = decision.id;
    const payload = await withRenderedTopCards(page, payloadFromDecision(decision));
    result.plan = payload.plan;
    result.cards = payload.cards;
    result.points = payload.points;
    result.top_summary_cards = payload.top_summary_cards;
    result.option_summaries = payload.option_summaries || [];
    result.summary = payload.summary;
    result.exit_cost = payload.exit_cost;
    result.dataset = payload.dataset;
    result.verification = payload.verification;
    result.search_done = payload.search_done;
    result.branches = resolveBranches(payload).map((branch) => branch.label);
    check(payload.cards.length > 0, `[${tag}] payload carries original-quote cards`, `${payload.cards.length}`);
    check(payload.top_summary_cards.length > 0, `[${tag}] payload carries rendered summary cards`, `${payload.top_summary_cards.length}`);

    const contractChecks = evaluateCaseContract(payload);
    for (const item of contractChecks) check(item.ok, `[${tag}] ${item.label}`, item.detail);
    result.contract = {
      checks: contractChecks.length,
      fail: failedChecks(contractChecks).length,
    };

    phase('dom');
    const ui = checker();
    const layout = await checkResultLayout(ui, page, tag, payload);
    result.chrome_length = layout.chrome.length;
    result.rendered_cards = layout.cards.length;
    await shot('result-1440');

    phase('chat');
    await openChat(page);
    const chat = await checkChatBranches(ui, page, tag, payload, caseData.messages, caseData.guideExpect, { observeWire: true });
    result.replies = chat.replies;
    result.branch_tabs = chat.tabs.length;
    result.active_branch = chat.activeWire;
    result.simulate_branches = chat.simulateBranches;
    await shot('chat-1440');

    phase('chat-reload');
    const reloaded = await checkChatAfterReload(ui, page, tag, payload, caseData.messages);
    result.reload_kept_history = reloaded.visibleText.includes(caseData.messages.first.slice(0, 8));
    await shot('chat-reload-1440');

    phase('mobile-400');
    await backToResult(page);
    result.mobile_400 = await checkResult400(ui, page, tag);
    await shot('result-400');
    await page.setViewportSize({ width: 1440, height: 900 }).catch(() => {});

    phase('diagnostics');
    check(consoleErrors.length === 0, `[${tag}] 0 console errors`, head(consoleErrors, 2));
    check(pageErrors.length === 0, `[${tag}] 0 page errors`, head(pageErrors, 2));
    result.consoleErrors = consoleErrors;
    result.pageErrors = pageErrors;

    const afterAll = ledger(runtime.dateKey);
    result.ledger_end = afterAll;
    result.new_calls = afterAll.total - beforeAll.total;
    check(result.new_calls <= MAX_NEW_PER_CASE, `[${tag}] total new calls for this case <=${MAX_NEW_PER_CASE}`, `${result.new_calls}`);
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
    suite: 'final-real-v05',
    run_id: RUN_ID,
    contract_version: 'v0.5',
    status: 'running',
    started_at: startedAt.toISOString(),
    base: BASE,
    max_new: MAX_NEW,
    max_new_per_case: MAX_NEW_PER_CASE,
    date_key: dateKey,
    health: healthInfo,
    baseline,
    // Placeholders: filled by the run itself; published numbers go to README.
    placeholders: {
      compare_checks: null,
      buy_checks: null,
      total_new_calls: null,
      note: 'Fill qa/v05/README.md from this JSON after the authorized run; never pre-fill it.',
    },
    cases: {},
    checks,
  };
  check(healthInfo.ok === true, 'real: backend healthy', JSON.stringify({ version: healthInfo.version, storage: healthInfo.storage, cache: healthInfo.cache }));
  check(String(healthInfo.version).startsWith('0.5'), 'real: /healthz version is 0.5.x', healthInfo.version);
  check(baseline.available, 'real: ledger snapshot', baseline.available ? `${baseline.total}` : baseline.error);
  check(MAX_NEW <= 12 && MAX_NEW > 0, 'real: new-call cap <= 12', String(MAX_NEW));
  check(MAX_NEW_PER_CASE > 0 && MAX_NEW_PER_CASE <= MAX_NEW, 'real: per-case cap <= total cap', `${MAX_NEW_PER_CASE}/${MAX_NEW}`);

  // The budget is unverifiable and the run would be unauthorized without a
  // healthy 0.5 backend and a readable ledger: fail closed instead of spending.
  const fatalPreflight = [];
  if (healthInfo.ok !== true) fatalPreflight.push('backend unhealthy');
  if (!String(healthInfo.version).startsWith('0.5')) fatalPreflight.push(`version ${healthInfo.version}`);
  if (!baseline.available) fatalPreflight.push('ledger unreadable');
  if (fatalPreflight.length) {
    results.status = 'failed';
    results.error = { phase: 'preflight', message: fatalPreflight.join('; ') };
    check(false, 'real: preflight gates (healthy 0.5 backend + ledger)', fatalPreflight.join('; '));
    persist(results, 'partial');
    console.error(`REFUSED to spend calls: ${fatalPreflight.join('; ')}`);
    process.exitCode = 1;
    return;
  }

  const cases = [
    {
      key: 'cs_compare',
      mode: 'compare',
      text: '我想学计算机，不知道是做软件还是做硬件？',
      tokens: ['计算机', '软件', '硬件', '代码', '编程', '电', '实验'],
      messages: { first: '软件这边最该提前知道的是什么？', second: '硬件这边最该提前知道的是什么？' },
      guideExpect: { includes: ['倾向选'] },
    },
    {
      key: 'vacuum_buy',
      mode: 'buy_or_not',
      text: '预算 4000，租房养猫，想买一台带基站的扫地机器人，值不值得？',
      tokens: ['扫地机器人', '猫', '基站', '租房', '拖布', '维护'],
      messages: { first: '基站和拖布我都能自己维护，还有什么没算到的？' },
      guideExpect: { exact: '说说你为什么想买它，或者觉得自己能避开哪个坑？', includes: ['想买'], excludes: ['想选这条路'] },
    },
  ].filter((item) => !ONLY_CASE || item.key === ONLY_CASE);
  if (!cases.length) fail(`unknown --case=${ONLY_CASE}`);

  let runtime = null;
  try {
    runtime = await launchQaBrowser();
  } catch (error) {
    results.status = 'failed';
    results.error = { phase: 'browser-launch', message: String(error.message || error) };
    check(false, 'real: Chrome launched', String(error.message || error));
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
    progress: () => persist(results, 'progress'),
  };

  let fatal = null;
  let spentCalls = 0;
  try {
    for (const caseData of cases) {
      // Enforce the total cap BEFORE spending on the next case.
      if (spentCalls >= MAX_NEW) {
        check(false, `real: budget available before case ${caseData.key}`, `${spentCalls}/${MAX_NEW} new calls already spent`);
        results.status = 'failed';
        results.error = { phase: 'budget', message: `total cap ${MAX_NEW} reached before ${caseData.key}` };
        break;
      }
      const result = {
        case: caseData.key,
        mode: caseData.mode,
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
        spentCalls += Number(result.new_calls || 0);
        result.status = 'complete';
        results.placeholders[`${caseData.key}_checks`] = computeCounts(result.checks);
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
  results.placeholders.total_new_calls = totalNew;
  const finalSnapshot = persist(results, fatal ? 'partial' : 'final');
  const pass = checks.every((item) => item.status === 'PASS') && finalSnapshot.status === 'complete';
  console.log(
    `\nRESULT final-real-v05: ${finalSnapshot.counts.pass} passed, ${finalSnapshot.counts.fail} failed, new ${finalSnapshot.total_new ?? 'n/a'}/${MAX_NEW}, status ${finalSnapshot.status}`,
  );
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

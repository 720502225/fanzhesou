// Zero-billable v0.5 browser acceptance (mock mode).
//
// Serves the real web/ directory read-only. `?mock=1` makes web/mock.js
// intercept same-origin /api/v1 requests inside the browser, so there is no
// backend, Zhihu or DeepSeek traffic. Drives Chrome for Testing (Playwright).
//
// v0.5 coverage:
//   compare: two top summary cards, two original-quote groups titled
//            选{option}的后悔点, quote-first cards, no CSS clamp, no 证据 word,
//            no cost/dataset sections, no suggestion chips, two chat branch tabs
//            with isolated messages, no 想买 in replies, 400px layout.
//   buy:     one summary card, 知乎用户的后悔点 group, consumer opening guide
//            text, single branch tab, 400px layout.
//
// The DOM contract lives in lib/ui.mjs and is shared with the real harness.
// PRECONDITION (owner: web/mock.js): the mock must serve the v0.5 payload —
// cards/points name their option, top cards render, chat simulate accepts the
// `branch` wire. The suite fails honestly at preflight if the mock is v0.4.

import path from 'node:path';
import { Suite, PROJECT_ROOT, EVIDENCE_DIR, relPath } from '../lib/common.mjs';
import { evaluateCaseContract, failedChecks, resolveBranches } from '../lib/contract.mjs';
import {
  backToResult,
  checkChatAfterReload,
  checkChatBranches,
  checkResult400,
  checkResultLayout,
  openChat,
  payloadFromDecision,
  payloadPreflight,
  searchCase,
  withRenderedTopCards,
} from '../lib/ui.mjs';
import { startStaticServer, collectDiagnostics } from '../../lib/browser.mjs';
import { launchQaBrowser, installV03Init } from '../../v03/lib/page.mjs';

const BASE_TEXT_COMPARE = '我想学计算机，不知道是做软件还是做硬件？';
const BASE_TEXT_BUY = '预算 4000，租房养猫，想买一台带基站的扫地机器人，值不值得？';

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

function classifyContract(suite, tag, payload) {
  const checks = evaluateCaseContract(payload);
  for (const item of checks) {
    if (item.ok) suite.pass(`[${tag}] ${item.label}`, item.detail);
    else suite.fail(`[${tag}] ${item.label}`, item.detail);
  }
  return { checks, failed: failedChecks(checks) };
}

async function shot(page, suite, name, note) {
  const file = path.join(EVIDENCE_DIR, name);
  await page.screenshot({ path: file, animations: 'disabled' });
  suite.addArtifact(file, note);
  console.log(`SHOT  ${relPath(file)}`);
  return file;
}

async function brandNewContext(runtime) {
  const context = await runtime.browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' });
  await installV03Init(context);
  return context;
}

async function openCase(suite, runtime, server, spec) {
  const context = await brandNewContext(runtime);
  const page = await context.newPage();
  const baseUrl = `${server.base}/?mock=1`;
  const diag = collectDiagnostics(page);
  const tag = spec.tag;
  try {
    await page.goto(baseUrl, { waitUntil: 'domcontentloaded', timeout: 20000 });
    await page.waitForSelector('#composer-input', { timeout: 15000 });
    suite.check((await page.locator('#mock-banner:not([hidden])').count()) === 1, `${tag}: mock banner visible, no backend needed`);

    const questions = await searchCase(page, baseUrl, spec.text);
    suite.check(questions.length >= 2 && questions.length <= 3, `${tag}: clarify 2-3 questions`, `${questions.length}`);
    suite.check(questions.some((question) => spec.tokens.some((token) => question.includes(token))), `${tag}: domain clarify questions`, questions.join(' | '));

    const state = await readState(page);
    const decision = latestDecision(state);
    suite.check(Boolean(decision), `${tag}: decision stored in session state`);
    if (!decision) throw new Error('mock decision missing');
    const payload = await withRenderedTopCards(page, payloadFromDecision(decision));

    const preflight = payloadPreflight(payload);
    suite.check(!preflight, `${tag}: mock payload is v0.5 (option grouping + rendered summaries)`, preflight || 'ok');
    if (preflight) {
      suite.pending(`${tag}: v0.5 contract/DOM assertions skipped`, preflight);
      await shot(page, suite, `v05-mock-${spec.key}-preflight-1440.png`, `${tag} preflight failure`);
      return;
    }

    classifyContract(suite, tag, payload);
    suite.check(resolveBranches(payload).length === (spec.mode === 'compare' ? 2 : 1), `${tag}: ${spec.mode === 'compare' ? 2 : 1} branch(es) resolve from the payload`);
    const layout = await checkResultLayout(suite, page, tag, payload);
    suite.check(layout.chrome.length > 0, `${tag}: result page rendered copy for the 证据 check`, `${layout.chrome.length} runes`);
    await shot(page, suite, `v05-mock-${spec.key}-result-1440.png`, `${tag} result layout 1440`);

    await openChat(page);
    await checkChatBranches(suite, page, tag, payload, spec.messages, spec.guideExpect);
    await shot(page, suite, `v05-mock-${spec.key}-chat-1440.png`, `${tag} chat branches 1440`);

    await checkChatAfterReload(suite, page, tag, payload, spec.messages);
    await shot(page, suite, `v05-mock-${spec.key}-chat-reload-1440.png`, `${tag} chat reload 1440`);

    await backToResult(page);
    await checkResult400(suite, page, tag);
    await shot(page, suite, `v05-mock-${spec.key}-400.png`, `${tag} result 400`);

    suite.check(diag.consoleErrors.length === 0, `${tag}: 0 console errors`, diag.consoleErrors.slice(0, 2).join(' | '));
    suite.check(diag.pageErrors.length === 0, `${tag}: 0 page errors`, diag.pageErrors.slice(0, 2).join(' | '));
    suite.check(diag.externalRequests.length === 0, `${tag}: no external network requests`, diag.externalRequests.slice(0, 2).join(' | '));
  } catch (error) {
    suite.fail(`${tag}: flow completed`, String(error.message || error).slice(0, 260));
    await shot(page, suite, `v05-mock-${spec.key}-error.png`, `${tag} error`).catch(() => {});
  } finally {
    await context.close().catch(() => {});
  }
}

async function main() {
  const suite = new Suite('browser-v05-mock', {
    mode: 'zero-billable',
    base: 'web/?mock=1 (client-side mock, no backend)',
    billable_calls: 0,
    precondition: 'web/mock.js must serve the v0.5 payload and chat branch wire',
  });
  const server = await startStaticServer(path.join(PROJECT_ROOT, 'web'));
  const runtime = await launchQaBrowser();
  suite.pass('chrome: version', runtime.version, { executable: relPath(runtime.executablePath) });
  try {
    await openCase(suite, runtime, server, {
      key: 'compare',
      tag: 'compare',
      mode: 'compare',
      // web/mock.js routes the GPU compare scenario (A卡/N卡); the computer
      // software-vs-hardware question is a real-backend scenario.
      text: '我现在想买一块显卡打游戏，我买A卡还是N卡',
      tokens: ['显卡', 'A卡', 'N卡', '光追', '显存', '驱动', '电源'],
      messages: { first: 'A卡这边最该提前知道的是什么？', second: 'N卡这边最该提前知道的是什么？' },
      guideExpect: { includes: ['倾向选'] },
    });
    await openCase(suite, runtime, server, {
      key: 'buy',
      tag: 'buy',
      mode: 'buy_or_not',
      text: BASE_TEXT_BUY,
      tokens: ['扫地机器人', '猫', '基站', '拖布', '地面', '机器'],
      messages: { first: '基站我每周刷，拖布有三块轮换，这两个坑别再重复了。' },
      guideExpect: { includes: ['想买'], excludes: ['想选这条路'] },
    });
  } finally {
    await runtime.browser.close().catch(() => {});
    await new Promise((resolve) => server.server.close(() => resolve()));
  }
  suite.write('results-browser-v05.json');
  if (suite.failed) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error);
  process.exit(2);
});

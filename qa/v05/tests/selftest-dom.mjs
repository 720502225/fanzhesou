// Zero-billable DOM self-test for the shared v0.5 checks.
//
// Serves synthetic pages that reproduce the v0.5 result + chat markup and runs
// the SAME functions the real/mock suites use (lib/ui.mjs). It proves:
//   * conforming result/buy/chat pages pass with 0 failures;
//   * mutated pages (CSS line clamp, suggestion chip, 证据 in chrome copy,
//     branch messages leaking across tabs) are rejected for the intended reason.
//
// This is harness self-validation, never acceptance evidence: the markup,
// messages and quotes are synthetic, no backend/API/Zhihu traffic happens.
//
// Usage: node qa/v05/tests/selftest-dom.mjs

import fs from 'node:fs';
import path from 'node:path';
import { EVIDENCE_DIR } from '../lib/common.mjs';
import { COMPARE_FIXTURE, BUY_FIXTURE } from '../lib/fixtures-v05.mjs';
import { checkChatBranches, checkResult400, checkResultLayout } from '../lib/ui.mjs';
import { startStaticServer } from '../../lib/browser.mjs';
import { launchQaBrowser } from '../../v03/lib/page.mjs';

const DIR = path.join(EVIDENCE_DIR, 'selftest-dom');

class Recorder {
  constructor() {
    this.items = [];
  }
  pass(label, detail) {
    this.items.push({ ok: true, label, detail });
    return true;
  }
  fail(label, detail) {
    this.items.push({ ok: false, label, detail });
    return false;
  }
  check(ok, label, detail) {
    return ok ? this.pass(label, detail) : this.fail(label, detail);
  }
  get failures() {
    return this.items.filter((item) => !item.ok);
  }
}

function escapeHtml(value) {
  return String(value)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

function cardHtml(card) {
  return `
    <article class="evidence-card" data-card-n="${card.n}">
      <div class="card-main">
        <blockquote class="card-quote">${escapeHtml(card.quote)}</blockquote>
        <p class="card-source"><button class="card-title" type="button">${escapeHtml(card.title)}</button><span class="card-source-meta">2025 年</span></p>
      </div>
    </article>`;
}

function comparePage(mutate = false, extra = {}) {
  const labels = ['软件', '硬件'];
  const groups = labels
    .map((label) => {
      const cards = COMPARE_FIXTURE.cards.filter((card) => card.branch === label);
      return `<div class="quote-group" data-option="${label}">
        <div class="results-head quote-group-head"><h2 class="results-title quote-group-title">选${label}的后悔点</h2><span class="results-count mono">${cards.length} 条原话</span></div>
        <div class="evidence-list">${cards
          .map((card) =>
            cardHtml(extra.quoteMismatch && card.n === 1 ? { ...card, quote: '这是被篡改过的另一句原话，并不是卡片上的内容。' } : card),
          )
          .join('')}</div>
      </div>`;
    })
    .join('');
  const tops = COMPARE_FIXTURE.top_summary_cards
    .map((card) => `<article class="top-regret-card"><p class="top-regret-label">选${card.label}</p><p class="top-regret-text">${escapeHtml(card.text)}</p></article>`)
    .join('');
  const noise = [
    mutate ? '<p>这里出现了证据两个字</p><span class="suggest-chip">继续问</span>' : '',
    extra.datasetStrip ? '<div class="dataset-strip">12 条真实反馈</div>' : '',
  ].join('');
  const stage = extra.datasetStage
    ? '<ol class="stage-list"><li class="stage-item is-done" data-stage="dataset">真实反馈</li></ol>'
    : '';
  const style = mutate
    ? '<style>.card-quote{display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;line-clamp:2;overflow:hidden;max-height:40px}</style>'
    : '<style>.card-quote{margin:0;font-size:15px}</style>';
  return `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>selftest</title>${style}</head>
  <body><main id="view-root">
    <section class="results-section top-regret-section" aria-labelledby="top-regret-title">
      <h2 class="results-title" id="top-regret-title">你最可能后悔的点</h2>
      <div class="top-regret-grid is-compare">${tops}</div>
    </section>
    <section class="results-section quote-section">${groups}</section>
    ${stage}
    ${noise}
  </main></body></html>`;
}

function buyPage() {
  const cards = BUY_FIXTURE.cards.map((card) => cardHtml(card)).join('');
  return `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>selftest</title>
  <style>.card-quote{margin:0;font-size:15px}</style></head><body><main id="view-root">
    <section class="results-section top-regret-section"><h2 class="results-title" id="top-regret-title">你最可能后悔的点</h2>
      <article class="top-regret-card"><p class="top-regret-text">${escapeHtml(BUY_FIXTURE.top_summary_cards[0].text)}</p></article>
    </section>
    <section class="results-section quote-section"><div class="results-head"><h2 class="results-title" id="quote-title">知乎用户的后悔点</h2></div>
      <div class="evidence-list">${cards}</div>
    </section>
  </main></body></html>`;
}

/**
 * Synthetic chat page. compare: 软件/硬件 tabs with per-branch histories (or a
 * shared list to prove isolation is enforced). buy_or_not: one tab whose wire is
 * `default` (the backend token); `opts.wire` can force a wrong token.
 */
function chatPage(mode = 'compare', opts = {}) {
  const compare = mode === 'compare';
  const wire = compare ? null : opts.wire || 'default';
  const tabsHtml = compare
    ? "<button class=\"branch-tab\" type=\"button\" data-branch=\"软件\" aria-pressed=\"true\">选了软件后悔的你</button>\n      <button class=\"branch-tab\" type=\"button\" data-branch=\"硬件\" aria-pressed=\"false\">选了硬件后悔的你</button>"
    : `<button class="branch-tab" type="button" data-branch="${wire}" aria-pressed="true">买了后悔的你</button>`;
  const branchInit = compare
    ? opts.leaky
      ? "var shared = []; var branches = { '软件': shared, '硬件': shared };"
      : "var branches = { '软件': [], '硬件': [] };"
    : `var branches = { '${wire}': [] };`;
  const activeInit = compare ? "'软件'" : `'${wire}'`;
  const guideExpr = compare
    ? "'说说你为什么倾向选「' + active + '」，或者觉得自己能避开它的坑？'"
    : "'说说你为什么想买它，或者觉得自己能避开哪个坑？'";
  const replyExpr = compare
    ? "active + '这边最要紧的是课表和实验时间，这件事要提前算进去。'"
    : "'机器省的是每天扫一遍的时间，基站和拖布照样要你自己上手。'";
  return `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>selftest-chat</title></head><body>
  <main id="view-root"><div class="view future-view">
    <div class="branch-tabs" id="branch-tabs" role="group">
      ${tabsHtml}
    </div>
    <div class="chat-shell">
      <div class="chat-log" id="chat-log"></div>
      <form class="chat-form" id="chat-form"><textarea id="chat-input" rows="1"></textarea><button class="send-btn" id="chat-send" type="submit">↑</button></form>
    </div>
  </div></main>
  <script>
  (function () {
    ${branchInit}
    var active = ${activeInit};
    var log = document.getElementById('chat-log');
    var input = document.getElementById('chat-input');
    var tabs = Array.prototype.slice.call(document.querySelectorAll('.branch-tab'));
    function render() {
      tabs.forEach(function (tab) { tab.setAttribute('aria-pressed', String(tab.dataset.branch === active)); });
      log.replaceChildren();
      var messages = branches[active];
      if (!messages.length) {
        var intro = document.createElement('div');
        intro.className = 'chat-intro';
        var p = document.createElement('p');
        p.className = 'serif';
        p.textContent = ${guideExpr};
        intro.append(p);
        log.append(intro);
      }
      messages.forEach(function (msg) {
        var row = document.createElement('div');
        if (msg.role === 'user') {
          row.className = 'chat-msg is-user';
          var bubble = document.createElement('p');
          bubble.className = 'chat-user-bubble';
          bubble.textContent = msg.content;
          row.append(bubble);
        } else {
          row.className = 'chat-msg';
          var body = document.createElement('div');
          body.className = 'assistant-body';
          body.textContent = msg.content;
          var meta = document.createElement('div');
          meta.className = 'assistant-meta';
          meta.textContent = '第 1 轮';
          row.append(body, meta);
        }
        log.append(row);
      });
    }
    tabs.forEach(function (tab) {
      tab.addEventListener('click', function () { active = tab.dataset.branch; render(); });
    });
    document.getElementById('chat-form').addEventListener('submit', function (event) {
      event.preventDefault();
      var text = input.value.trim();
      if (!text) return;
      branches[active].push({ role: 'user', content: text });
      branches[active].push({ role: 'assistant', content: ${replyExpr} });
      input.value = '';
      render();
    });
    render();
  })();
  </script>
  </body></html>`;
}

function payloadFor(fixture) {
  return {
    plan: fixture.plan,
    cards: fixture.cards,
    points: fixture.points,
    top_summary_cards: fixture.top_summary_cards,
  };
}

async function main() {
  let failed = 0;
  const results = [];
  const record = (ok, label, detail) => {
    results.push({ ok, label, detail });
    if (!ok) failed += 1;
    console.log(`${ok ? 'PASS' : 'FAIL'}  ${label}${detail ? `  [${detail}]` : ''}`);
  };
  fs.rmSync(DIR, { recursive: true, force: true });
  fs.mkdirSync(DIR, { recursive: true });
  fs.writeFileSync(path.join(DIR, 'compare.html'), comparePage(false), 'utf8');
  fs.writeFileSync(path.join(DIR, 'compare-mutated.html'), comparePage(true), 'utf8');
  fs.writeFileSync(path.join(DIR, 'compare-dataset.html'), comparePage(false, { datasetStage: true, datasetStrip: true }), 'utf8');
  fs.writeFileSync(path.join(DIR, 'compare-quote-mismatch.html'), comparePage(false, { quoteMismatch: true }), 'utf8');
  fs.writeFileSync(path.join(DIR, 'buy.html'), buyPage(), 'utf8');
  fs.writeFileSync(path.join(DIR, 'chat.html'), chatPage('compare', { leaky: false }), 'utf8');
  fs.writeFileSync(path.join(DIR, 'chat-leaky.html'), chatPage('compare', { leaky: true }), 'utf8');
  fs.writeFileSync(path.join(DIR, 'chat-buy.html'), chatPage('buy', { wire: 'default' }), 'utf8');
  fs.writeFileSync(path.join(DIR, 'chat-buy-wrong-wire.html'), chatPage('buy', { wire: 'buy' }), 'utf8');

  const server = await startStaticServer(DIR);
  const runtime = await launchQaBrowser();
  const chatMessages = {
    first: '软件这边最该提前知道的是什么？',
    second: '硬件这边最该提前知道的是什么？',
  };
  try {
    const context = await runtime.browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' });
    const page = await context.newPage();

    await page.goto(`${server.base}/compare.html`, { waitUntil: 'domcontentloaded' });
    const conforming = new Recorder();
    await checkResultLayout(conforming, page, 'selftest-compare', payloadFor(COMPARE_FIXTURE));
    record(conforming.failures.length === 0, 'compare: conforming result page passes the DOM contract', conforming.failures.map((item) => item.label).join(' | ') || `${conforming.items.length} checks`);
    const collapsed = new Recorder();
    await checkResult400(collapsed, page, 'selftest-compare-400');
    record(collapsed.failures.length === 0, 'compare: conforming page passes the 400px check', collapsed.failures.map((item) => item.label).join(' | ') || `${collapsed.items.length} checks`);

    await page.goto(`${server.base}/buy.html`, { waitUntil: 'domcontentloaded' });
    const buy = new Recorder();
    await checkResultLayout(buy, page, 'selftest-buy', payloadFor(BUY_FIXTURE));
    record(buy.failures.length === 0, 'buy: conforming result page passes the DOM contract', buy.failures.map((item) => item.label).join(' | ') || `${buy.items.length} checks`);

    await page.goto(`${server.base}/compare-mutated.html`, { waitUntil: 'domcontentloaded' });
    const mutated = new Recorder();
    await checkResultLayout(mutated, page, 'selftest-mutated', payloadFor(COMPARE_FIXTURE));
    const labels = mutated.failures.map((item) => item.label).join(' | ');
    record(mutated.failures.length > 0, 'mutated: page is rejected', `${mutated.failures.length} failures`);
    record(/line clamp/.test(labels), 'mutated: CSS line clamp is detected', labels.slice(0, 160));
    record(/suggestion chips/.test(labels), 'mutated: suggestion chip is detected', labels.slice(0, 160));
    record(/no visible word/.test(labels), 'mutated: 证据 in chrome copy is detected', labels.slice(0, 160));

    await page.goto(`${server.base}/compare-dataset.html`, { waitUntil: 'domcontentloaded' });
    const datasetPage = new Recorder();
    await checkResultLayout(datasetPage, page, 'selftest-dataset', payloadFor(COMPARE_FIXTURE));
    const datasetLabels = datasetPage.failures.map((item) => item.label).join(' | ');
    record(/dataset feedback strip/.test(datasetLabels), 'mutated: dataset feedback strip is detected', datasetLabels.slice(0, 160));
    record(/dataset stage/.test(datasetLabels), 'mutated: dataset pipeline stage is detected', datasetLabels.slice(0, 160));

    await page.goto(`${server.base}/compare-quote-mismatch.html`, { waitUntil: 'domcontentloaded' });
    const quoteMismatch = new Recorder();
    await checkResultLayout(quoteMismatch, page, 'selftest-quote-mismatch', payloadFor(COMPARE_FIXTURE));
    record(
      quoteMismatch.failures.some((item) => /rendered quote equals the sourced quote/.test(item.label)),
      'mutated: rendered quote that differs from the sourced quote is rejected',
      quoteMismatch.failures.map((item) => item.label).join(' | ').slice(0, 160),
    );

    await page.goto(`${server.base}/chat.html`, { waitUntil: 'domcontentloaded' });
    const chat = new Recorder();
    await checkChatBranches(chat, page, 'selftest-chat', payloadFor(COMPARE_FIXTURE), chatMessages, { includes: ['倾向选'] });
    record(chat.failures.length === 0, 'chat: conforming branch page passes the chat contract', chat.failures.map((item) => item.label).join(' | ') || `${chat.items.length} checks`);

    await page.goto(`${server.base}/chat-leaky.html`, { waitUntil: 'domcontentloaded' });
    const leaky = new Recorder();
    await checkChatBranches(leaky, page, 'selftest-chat-leaky', payloadFor(COMPARE_FIXTURE), chatMessages, { includes: ['倾向选'] });
    const leakyLabels = leaky.failures.map((item) => item.label).join(' | ');
    record(leaky.failures.length > 0 && /does not show|isolat/.test(leakyLabels), 'chat: leaked branch messages are rejected', leakyLabels.slice(0, 200));

    // Buy branch: one tab whose wire token must be the backend `default` token.
    await page.goto(`${server.base}/chat-buy.html`, { waitUntil: 'domcontentloaded' });
    const buyChat = new Recorder();
    await checkChatBranches(buyChat, page, 'selftest-buy-chat', payloadFor(BUY_FIXTURE), { first: '基站和拖布我都能自己维护。' }, { includes: ['想买'] });
    record(buyChat.failures.length === 0, 'chat: buy branch default token + consumer guide pass', buyChat.failures.map((item) => item.label).join(' | ') || `${buyChat.items.length} checks`);

    await page.goto(`${server.base}/chat-buy-wrong-wire.html`, { waitUntil: 'domcontentloaded' });
    const wrongWire = new Recorder();
    await checkChatBranches(wrongWire, page, 'selftest-buy-wrong-wire', payloadFor(BUY_FIXTURE), { first: '基站和拖布我都能自己维护。' }, { includes: ['想买'] });
    const wrongWireLabels = wrongWire.failures.map((item) => item.label).join(' | ');
    record(wrongWire.failures.length > 0 && /default token/.test(wrongWireLabels), 'chat: a non-default buy branch token is rejected', wrongWireLabels.slice(0, 200));

    await context.close().catch(() => {});
  } finally {
    await runtime.browser.close().catch(() => {});
    await new Promise((resolve) => server.server.close(() => resolve()));
    fs.rmSync(DIR, { recursive: true, force: true });
  }

  console.log(`\nSELFTEST dom: ${results.length - failed} passed, ${failed} failed`);
  if (failed) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error);
  process.exit(2);
});

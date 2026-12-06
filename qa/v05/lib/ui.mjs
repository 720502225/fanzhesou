// Shared v0.5 UI helpers + DOM contract checks.
//
// Used by both the authorized real harness (real backend) and the browser mock
// suite (web/?mock=1). Keeping the DOM assertions in one place means the mock
// run and the real run cannot drift apart.
//
// Result page contract:
//   * result DOM is not considered ready until real (non-skeleton) quote cards
//     exist AND the app's search.status is `done` — a skeleton `.quote-section`
//     must never satisfy the wait;
//   * one `.top-regret-card` per option (compare 2 / buy_or_not 1), label `选{A}`,
//     one clean sentence in `.top-regret-text`;
//   * compare: two `.quote-group`s titled `选{A}的后悔点`; buy: `#quote-title`
//     heading `知乎用户的后悔点`;
//   * cards `article.evidence-card[data-card-n]` with `blockquote.card-quote`
//     before `.card-source`; never CSS line-clamped or clipped; the rendered
//     quote must equal the sourced quote; DOM [n] cite chips must resolve;
//   * no visible word 证据, no cost/dataset section (incl. the `dataset` stage),
//     no suggestion chips.
//
// Chat page contract:
//   * branch tabs `.branch-tab[data-branch]` (compare: option labels; buy:
//     the backend token `default`), exactly one `aria-pressed="true"`, opening
//     guide in `.chat-intro .serif`;
//   * the POST /simulate body `branch` is inspected on the real run;
//   * messages are isolated per branch and survive a reload;
//   * no suggestion chips; compare replies never contain 想买.

import { BANNED_UI_WORD, BUY_BRANCH_WIRE, generatedTextIssue, hasAiSlop, runeLen } from './contract.mjs';
import {
  SEL,
  branchTabs,
  buyTitleSnapshot,
  cardsSnapshot,
  countAny,
  domOrder,
  overflowOk,
  overflowSnapshot,
  quoteGroupsSnapshot,
  resultChromeText,
  resultSectionHeadings,
  textOfFirst,
  topCardsSnapshot,
} from './dom.mjs';

/** Copy that must not appear in result-page chrome (v0.5 removals). */
export const BLOCKED_RESULT_COPY = ['反悔亏多少钱', '白搭多少时间', '得多折腾啥', '后悔比例', '平均反悔代价', '本站真实反馈', '真实反馈库'];
export const TOP_TEXT_MAX = 100;

function compactOf(value) {
  return String(value === undefined || value === null ? '' : value).replace(/[\s\u3000]+/g, '');
}

export function modeOf(payload) {
  const plan = (payload && payload.plan) || {};
  return String(plan.decision_mode || (payload && payload.mode) || '').trim();
}

export function isCompareMode(payload) {
  return modeOf(payload) === 'compare';
}

export function labelsOf(payload) {
  const plan = (payload && payload.plan) || {};
  const options = Array.isArray(plan.options) ? plan.options : [];
  return options.map((option) => String((option && (option.label || option)) || '').trim()).filter(Boolean);
}

/** Branch labels: compare = plan options; buy_or_not = [''] (single group). */
export function expectedBranchLabels(payload) {
  return isCompareMode(payload) ? labelsOf(payload) : [''];
}

export function payloadFromDecision(decision) {
  const search = (decision && decision.search) || {};
  return {
    case: decision?.text || '',
    text: decision?.text || '',
    plan: search.plan || null,
    branches: search.branches || undefined,
    cards: search.cards || [],
    points: search.regret || [],
    top_summary_cards: search.topSummaryCards || search.top_summary_cards,
    option_summaries: search.optionSummaries || search.option_summaries,
    option_regrets: search.optionRegrets || search.option_regrets,
    summary: search.summary || '',
    exit_cost: search.exitCost || search.exit_cost || null,
    dataset: search.dataset || null,
    verification: search.verification || (search.done && search.done.verification) || null,
    search_done: search.done || null,
  };
}

/**
 * v0.5 payload preflight. Compare needs an option label on every card/point;
 * buy_or_not cards legitimately carry option:'' / no option, so grouping is not
 * required there.
 */
export function payloadPreflight(payload) {
  const compare = isCompareMode(payload);
  const cards = Array.isArray(payload.cards) ? payload.cards : [];
  const points = Array.isArray(payload.points) ? payload.points : [];
  if (!cards.length) return 'payload has no cards';
  if (!points.length) return 'payload has no regret points';
  if (compare) {
    const labels = labelsOf(payload);
    if (labels.length !== 2) return `compare plan has ${labels.length} options`;
    const missing = cards.concat(points).filter((item) => !String(item?.branch || item?.option || '').trim());
    if (missing.length) return `${missing.length} cards/points have no option label in compare mode`;
    const missingLabels = labels.filter((label) => !cards.some((card) => String(card?.branch || card?.option || '').trim() === label));
    if (missingLabels.length) return `no cards for option(s): ${missingLabels.join(',')}`;
  }
  return '';
}

// ---------------------------------------------------------------------------
// Navigation / interaction helpers
// ---------------------------------------------------------------------------

/** Wait until the app itself reports the search as done (not a skeleton). */
export async function waitForSearchDone(page, timeoutMs = 60000) {
  await page.waitForFunction(
    () => {
      try {
        const raw = sessionStorage.getItem('fzs.state.v1');
        if (!raw) return false;
        const state = JSON.parse(raw);
        if (!state || !state.decisions) return false;
        const latest = Object.values(state.decisions).sort((a, b) => String(b.createdAt).localeCompare(String(a.createdAt)))[0];
        return Boolean(latest && latest.search && latest.search.status === 'done');
      } catch {
        return false;
      }
    },
    null,
    { timeout: timeoutMs },
  );
}

export async function waitForResult(page, timeoutMs = 180000) {
  // State first: the quote section renders skeletons immediately, so a DOM-only
  // predicate can resolve before the first real card/state is committed.
  await waitForSearchDone(page, timeoutMs);
  await page.waitForFunction(
    () => Boolean(document.getElementById('top-regret-title')) && document.querySelectorAll('.evidence-card:not(.is-skeleton)').length > 0,
    null,
    { timeout: timeoutMs },
  );
  await page.waitForTimeout(150);
}

export async function answerClarify(page) {
  const count = await page.locator('.clarify-q').count();
  for (let index = 0; index < count; index += 1) {
    const chip = page.locator('.clarify-q').nth(index).locator('.chip').first();
    if (await chip.count()) await chip.click();
  }
  await page.click('#clarify-submit');
  return count;
}

export async function openChat(page) {
  const toFuture = await page.locator('#to-future').count();
  if (!toFuture) throw new Error('no #to-future chat entry on the result page');
  await page.click('#to-future');
  await page.waitForSelector('#chat-input', { timeout: 30000 });
  await page.waitForTimeout(200);
}

/** Composer -> clarify -> search -> result page. Returns the clarify questions. */
export async function searchCase(page, baseUrl, text) {
  await page.goto(baseUrl, { waitUntil: 'domcontentloaded', timeout: 30000 });
  await page.waitForSelector('#composer-input', { timeout: 20000 });
  await page.fill('#composer-input', text);
  await page.click('#composer-submit');
  await page.waitForSelector('.clarify-q', { timeout: 180000 });
  const questions = await page.evaluate(() =>
    [...document.querySelectorAll('.clarify-q .q-text')].map((node) => String(node.textContent || '').trim()),
  );
  await answerClarify(page);
  await waitForResult(page);
  return questions;
}

export async function backToResult(page) {
  const back = page.locator('.back-link').first();
  if (await back.count()) await back.click();
  await waitForResult(page);
}

export async function clickBranch(page, wire) {
  const byData = page.locator(`.branch-tab[data-branch="${wire}"], [role="tab"][data-branch="${wire}"]`);
  if (await byData.count()) {
    await byData.first().click();
  } else {
    const tab = page.locator(SEL.branchTab.join(',')).filter({ hasText: wire }).first();
    if (!(await tab.count())) throw new Error(`branch tab ${wire} not found`);
    await tab.click();
  }
  await page.waitForTimeout(300);
}

export async function chatSnapshot(page) {
  return page.evaluate(() => {
    const uniq = (nodes) => [...new Set(nodes.map((node) => String(node.textContent || '').replace(/\s+/g, ' ').trim()).filter(Boolean))];
    const intro = document.querySelector('.chat-intro');
    const log = document.querySelector('#chat-log');
    return {
      user: uniq([...document.querySelectorAll('.chat-msg.is-user .chat-user-bubble, .chat-user-bubble')]),
      assistant: uniq([...document.querySelectorAll('.assistant-body')]),
      assistantMeta: document.querySelectorAll('.assistant-meta').length,
      chips: document.querySelectorAll('.suggest-chip').length,
      introVisible: Boolean(intro) && intro.getBoundingClientRect().height > 0,
      visibleText: String(log?.innerText || '').replace(/\s+/g, ' ').trim(),
    };
  });
}

export async function sendChat(page, text, expectedAssistant) {
  await page.fill('#chat-input', text);
  await page.click('#chat-send');
  await page.waitForFunction(
    (expected) => document.querySelectorAll('.assistant-meta').length >= expected,
    expectedAssistant,
    { timeout: 180000 },
  );
  await page.waitForTimeout(250);
}

// ---------------------------------------------------------------------------
// Result-page DOM contract
// ---------------------------------------------------------------------------

/**
 * Record the rendered top summary cards into the payload so the saved evidence
 * can be re-audited later (the text is derived from the first point by the UI).
 */
export async function withRenderedTopCards(page, payload) {
  const cards = await topCardsSnapshot(page);
  payload.top_summary_cards = cards.map((card) => ({
    label: String(card.label || '').replace(/^选/, '').trim(),
    text: card.text,
  }));
  return payload;
}

/** DOM [n] cite chips must resolve to real cards (no orphans). */
export async function citeChipSnapshot(page) {
  return page.evaluate(() => {
    const nodes = [...document.querySelectorAll('.cite-chip')];
    return nodes.map((node) => ({
      text: String(node.textContent || '').trim(),
      n: Number((String(node.textContent || '').match(/\d+/) || [])[0]),
      visible: node.getBoundingClientRect().height > 0,
    }));
  });
}

export async function checkResultLayout(suite, page, tag, payload) {
  const compare = isCompareMode(payload);
  const labels = expectedBranchLabels(payload);

  const headings = await resultSectionHeadings(page);
  suite.check(headings.top.includes('后悔'), `[${tag}] result page opens with the 后悔 heading`, headings.top);

  // One top summary card per option.
  const topCards = await topCardsSnapshot(page);
  suite.check(topCards.length === labels.length, `[${tag}] ${labels.length} top summary card(s) — one per option`, `${topCards.length}`);
  for (const card of topCards) {
    suite.check(runeLen(card.text) >= 6 && runeLen(card.text) <= TOP_TEXT_MAX, `[${tag}] summary card text is 6-${TOP_TEXT_MAX} runes`, `${runeLen(card.text)}`);
    const issue = generatedTextIssue(card.text, 'summary card');
    suite.check(!issue, `[${tag}] summary card copy is clean`, issue || card.text.slice(0, 48));
    suite.check(!card.text.includes(BANNED_UI_WORD), `[${tag}] summary card has no ${BANNED_UI_WORD}`, card.text.slice(0, 48));
  }
  if (compare) {
    for (const label of labels) {
      suite.check(topCards.some((card) => card.label === `选${label}`), `[${tag}] summary card labelled 选${label}`, topCards.map((card) => card.label).join(','));
    }
    const topOrder = await domOrder(page, SEL.topCard, SEL.quoteGroup);
    suite.check(topOrder === -1 || topOrder === 0, `[${tag}] summary cards sit above the original-quote groups`, String(topOrder));
  } else {
    const buyOrder = await domOrder(page, SEL.topCard, SEL.buyTitle);
    suite.check(buyOrder === -1 || buyOrder === 0, `[${tag}] summary card sits above the 后悔点 list`, String(buyOrder));
  }

  // Original-quote groups + titles.
  if (compare) {
    const groups = await quoteGroupsSnapshot(page);
    suite.check(groups.length === 2, `[${tag}] two original-quote groups rendered`, groups.map((group) => group.title).join(' | '));
    suite.check(groups.every((group) => group.visible), `[${tag}] both options' quote groups are visible`, groups.map((group) => `${group.title}:${group.visible}`).join(','));
    for (const label of labels) {
      const wanted = `选${label}的后悔点`;
      const group = groups.find((item) => item.title === wanted);
      suite.check(Boolean(group), `[${tag}] group title is "${wanted}"`, groups.map((item) => item.title).join(' | '));
      if (group) suite.check(group.cards.length >= 1, `[${tag}] ${wanted} renders >= 1 quote card`, `${group.cards.length}`);
    }
    suite.check(groups.every((group) => !group.title.includes(BANNED_UI_WORD)), `[${tag}] group titles have no ${BANNED_UI_WORD}`, groups.map((group) => group.title).join(' | '));
  } else {
    const title = await buyTitleSnapshot(page);
    suite.check(title.text === '知乎用户的后悔点', `[${tag}] buy group title is 知乎用户的后悔点`, title.text);
    suite.check(!title.text.includes(BANNED_UI_WORD), `[${tag}] buy group title has no ${BANNED_UI_WORD}`, title.text);
  }

  // Quote cards: rendered set, exact quote text, quote-first DOM, no clamp.
  const cards = await cardsSnapshot(page);
  const sourcedByN = new Map((payload.cards || []).map((card) => [Number(card.n), card]));
  const rendered = new Set(cards.map((card) => Number(card.n)).filter((n) => Number.isFinite(n)));
  suite.check(cards.length >= sourcedByN.size, `[${tag}] every sourced card is rendered`, `${cards.length}/${sourcedByN.size}`);
  const missing = [...sourcedByN.keys()].filter((n) => !rendered.has(n));
  suite.check(missing.length === 0, `[${tag}] no sourced card is missing from the DOM`, missing.join(','));
  for (const card of cards) {
    const sourced = sourcedByN.get(Number(card.n));
    suite.check(card.quoteFirst !== false, `[${tag}] card #${card.n} quote-first DOM (quote before source row)`, card.quote.slice(0, 24));
    suite.check(card.clamp === 'none', `[${tag}] card #${card.n} quote has no CSS line clamp`, `clamp=${card.clamp}`);
    suite.check(card.clipped === false, `[${tag}] card #${card.n} quote text is not clipped`, `clipped=${card.clipped}`);
    suite.check(runeLen(card.quote) >= 10, `[${tag}] card #${card.n} shows a full quote`, `${runeLen(card.quote)}`);
    if (sourced) {
      suite.check(compactOf(card.quote) === compactOf(sourced.quote), `[${tag}] card #${card.n} rendered quote equals the sourced quote`, `dom=${compactOf(card.quote).length} src=${compactOf(sourced.quote).length}`);
    } else {
      suite.fail(`[${tag}] card #${card.n} resolves to a sourced card`, 'not in payload');
    }
  }

  // DOM [n] chips must not orphan.
  const chips = await citeChipSnapshot(page);
  const orphanChips = chips.filter((chip) => Number.isFinite(chip.n) && !sourcedByN.has(chip.n));
  suite.check(orphanChips.length === 0, `[${tag}] DOM cite chips resolve to real cards`, orphanChips.map((chip) => chip.text).join(',') || `${chips.length} chips`);

  // Removed v0.4 sections and the banned word.
  const chrome = await resultChromeText(page);
  suite.check(!chrome.includes(BANNED_UI_WORD), `[${tag}] no visible word ${BANNED_UI_WORD} on the result page`, chrome.slice(0, 160));
  for (const copy of BLOCKED_RESULT_COPY) suite.check(!chrome.includes(copy), `[${tag}] no "${copy}" copy on the result page`, chrome.slice(0, 120));
  suite.check((await countAny(page, SEL.chip)) === 0, `[${tag}] no suggestion chips on the result page`, String(await countAny(page, SEL.chip)));
  suite.check((await countAny(page, SEL.costCell)) === 0, `[${tag}] no cost cells rendered`, String(await countAny(page, SEL.costCell)));
  suite.check((await countAny(page, SEL.costGroup)) === 0, `[${tag}] no cost groups rendered`, String(await countAny(page, SEL.costGroup)));
  suite.check((await countAny(page, SEL.dataset)) === 0, `[${tag}] no dataset feedback strip rendered`, String(await countAny(page, SEL.dataset)));
  const datasetStage = await countAny(page, ['.stage-item[data-stage="dataset"]']);
  suite.check(datasetStage === 0, `[${tag}] no dataset stage in the result pipeline`, String(datasetStage));
  return { cards, chrome, topCards, chips };
}

/** 400px result page: no horizontal overflow, quotes unclamped, summary visible. */
export async function checkResult400(suite, page, tag) {
  await page.setViewportSize({ width: 400, height: 844 });
  await page.waitForTimeout(300);
  const overflow = await overflowSnapshot(page);
  suite.check(overflowOk(overflow), `[${tag}] 400 result page has no horizontal overflow`, JSON.stringify(overflow));
  const tops = (await topCardsSnapshot(page)).filter((card) => card.visible);
  suite.check(tops.length >= 1, `[${tag}] 400 summary card stays visible`, String(tops.length));
  const cards = (await cardsSnapshot(page)).filter((card) => card.visible);
  suite.check(cards.length > 0, `[${tag}] 400 quote cards stay rendered`, String(cards.length));
  suite.check(cards.every((card) => card.clamp === 'none' && card.clipped === false), `[${tag}] 400 quotes are not clamped or clipped`, cards.map((card) => `${card.n}:${card.clamp}/${card.clipped}`).join(','));
  return overflow;
}

// ---------------------------------------------------------------------------
// Chat branch contract
// ---------------------------------------------------------------------------

function wireCollector(page) {
  const branches = [];
  const handler = (request) => {
    try {
      if (request.method() !== 'POST' || !/\/simulate$/.test(new URL(request.url()).pathname)) return;
      const body = request.postDataJSON();
      if (body && typeof body.branch === 'string') branches.push(body.branch);
    } catch {
      /* not JSON: ignore */
    }
  };
  page.on('request', handler);
  return {
    branches,
    stop() {
      page.off('request', handler);
    },
  };
}

/**
 * Verify branch tabs, opening guide text, per-branch message isolation and the
 * compare-only "no 想买" rule. `messages.first` is sent in the initially active
 * branch, `messages.second` in the other compare branch (ignored for buy).
 * With `options.observeWire` the POST /simulate `branch` body is asserted too.
 */
export async function checkChatBranches(suite, page, tag, payload, messages, guideExpect = {}, options = {}) {
  const compare = isCompareMode(payload);
  const labels = expectedBranchLabels(payload);
  const wire = options.observeWire ? wireCollector(page) : null;

  try {
    const tabs = await branchTabs(page);
    suite.check(tabs.length === labels.length, `[${tag}] ${labels.length} branch tab(s) in chat`, tabs.map((tab) => `${tab.branch}:${tab.text}`).join(' | '));
    suite.check(tabs.filter((tab) => tab.active).length === 1, `[${tag}] exactly one active branch tab`, tabs.map((tab) => `${tab.branch}:${tab.active}`).join(','));
    if (compare) {
      for (const label of labels) {
        suite.check(tabs.some((tab) => tab.branch === label), `[${tag}] branch tab for ${label}`, tabs.map((tab) => tab.branch).join(','));
        suite.check(tabs.some((tab) => tab.branch === label && tab.text.includes(label)), `[${tag}] branch tab ${label} is labelled with the option`, tabs.map((tab) => tab.text).join(' | '));
      }
    } else {
      // Backend buy branch token is `default` (web maps legacy aliases onto it).
      suite.check(tabs.length === 1 && tabs[0].branch === BUY_BRANCH_WIRE, `[${tag}] buy branch tab uses the backend ${BUY_BRANCH_WIRE} token`, tabs.map((tab) => tab.branch).join(','));
    }
    const activeWire = tabs.find((tab) => tab.active)?.branch || tabs[0]?.branch || '';
    const activeLabel = activeWire;

    const guide = await textOfFirst(page, SEL.guide);
    suite.check(Boolean(guide), `[${tag}] opening guide text present`, guide.slice(0, 80));
    if (guide) {
      const issue = generatedTextIssue(guide, 'opening guide');
      suite.check(!issue, `[${tag}] opening guide copy is clean`, issue || guide.slice(0, 60));
      suite.check(runeLen(guide) >= 8 && runeLen(guide) <= 160, `[${tag}] opening guide is 8-160 runes`, `${runeLen(guide)}`);
      for (const needle of guideExpect.includes || []) {
        suite.check(guide.includes(needle), `[${tag}] opening guide mentions "${needle}"`, guide.slice(0, 80));
      }
      for (const needle of guideExpect.excludes || []) {
        suite.check(!guide.includes(needle), `[${tag}] opening guide is not the "${needle}" variant`, guide.slice(0, 80));
      }
      if (guideExpect.exact) {
        suite.check(guide === guideExpect.exact, `[${tag}] opening guide is the exact expected text`, guide);
      }
    }

    const chat0 = await chatSnapshot(page);
    suite.check(chat0.chips === 0, `[${tag}] no suggestion chips in chat`, String(chat0.chips));
    suite.check(chat0.introVisible, `[${tag}] chat opens on the guide before any message`, JSON.stringify({ intro: chat0.introVisible }));

    const checkReply = (label, chat, reply) => {
      suite.check(Boolean(reply), `[${tag}] ${label} chat reply rendered`, reply.slice(0, 60));
      suite.check(runeLen(reply) >= 10, `[${tag}] ${label} reply has real content (>=10 runes)`, `${runeLen(reply)}`);
      suite.check(!hasAiSlop(reply), `[${tag}] ${label} reply has no template/AI slop`, reply.slice(0, 80));
      if (compare) suite.check(!reply.includes('想买'), `[${tag}] ${label} compare reply has no 想买`, reply.slice(0, 100));
      suite.check(chat.chips === 0, `[${tag}] ${label} no suggestion chips after the reply`, String(chat.chips));
    };

    const firstMsg = messages.first;
    await sendChat(page, firstMsg, 1);
    const chat1 = await chatSnapshot(page);
    const reply1 = chat1.assistant[chat1.assistant.length - 1] || '';
    suite.check(chat1.user.some((text) => text.includes(firstMsg.slice(0, 8))), `[${tag}] user message rendered in the active branch`, firstMsg);
    suite.check(!chat1.introVisible, `[${tag}] guide is replaced by the conversation`, JSON.stringify({ intro: chat1.introVisible }));
    checkReply('branch 1', chat1, reply1);

    let replyOther = null;
    let otherLabel = null;
    if (compare && labels.length >= 2) {
      const other = labels.find((label) => label !== activeLabel) || labels[1];
      otherLabel = other;
      await clickBranch(page, other);
      const chatOther = await chatSnapshot(page);
      suite.check(!chatOther.visibleText.includes(firstMsg.slice(0, 8)), `[${tag}] ${other} chat does not show ${activeLabel} messages`, chatOther.visibleText.slice(0, 120));
      suite.check(chatOther.introVisible, `[${tag}] ${other} chat opens on its own guide`, JSON.stringify({ intro: chatOther.introVisible }));
      await sendChat(page, messages.second, 1);
      const chatOther2 = await chatSnapshot(page);
      replyOther = chatOther2.assistant[chatOther2.assistant.length - 1] || '';
      suite.check(!chatOther2.visibleText.includes(firstMsg.slice(0, 8)), `[${tag}] ${other} chat stays isolated after replying`, chatOther2.visibleText.slice(0, 120));
      checkReply(`branch ${other}`, chatOther2, replyOther);

      await clickBranch(page, activeWire);
      const chatBack = await chatSnapshot(page);
      suite.check(chatBack.visibleText.includes(firstMsg.slice(0, 8)), `[${tag}] ${activeLabel} messages survive the branch switch`, chatBack.visibleText.slice(0, 120));
      suite.check(!chatBack.visibleText.includes(messages.second.slice(0, 8)), `[${tag}] ${activeLabel} chat does not show ${other} messages`, chatBack.visibleText.slice(0, 120));
    }

    if (wire) {
      const observed = wire.branches.slice();
      if (observed.length) {
        if (compare) {
          suite.check(observed[0] === activeLabel, `[${tag}] simulate body branch is ${activeLabel}`, observed.join(','));
          if (otherLabel) suite.check(observed.includes(otherLabel), `[${tag}] simulate body branch is ${otherLabel} for the other branch`, observed.join(','));
        } else {
          suite.check(observed.every((value) => value === BUY_BRANCH_WIRE), `[${tag}] simulate body branch is ${BUY_BRANCH_WIRE}`, observed.join(','));
        }
      } else {
        suite.fail(`[${tag}] simulate branch body observed on the real backend`, 'no POST /simulate request captured');
      }
    }

    return { tabs, activeWire, replies: [reply1, replyOther].filter(Boolean), simulateBranches: wire ? wire.branches.slice() : [] };
  } finally {
    if (wire) wire.stop();
  }
}

/**
 * Reload the page and verify the active branch's history survives and the other
 * branch stays isolated. Must run while the chat route is open.
 */
export async function checkChatAfterReload(suite, page, tag, payload, messages) {
  const compare = isCompareMode(payload);
  const labels = expectedBranchLabels(payload);
  await page.reload({ waitUntil: 'domcontentloaded', timeout: 30000 });
  await page.waitForSelector('#chat-input', { timeout: 20000 });
  await page.waitForTimeout(400);
  const chat = await chatSnapshot(page);
  suite.check(chat.visibleText.includes(messages.first.slice(0, 8)), `[${tag}] reload keeps the active branch history`, chat.visibleText.slice(0, 120));
  suite.check(chat.chips === 0, `[${tag}] reload keeps suggestion chips absent`, String(chat.chips));
  if (compare && labels.length >= 2) {
    const tabs = await branchTabs(page);
    const other = labels.find((label) => label !== tabs.find((tab) => tab.active)?.branch) || labels[1];
    await clickBranch(page, other);
    const otherChat = await chatSnapshot(page);
    suite.check(!otherChat.visibleText.includes(messages.first.slice(0, 8)), `[${tag}] reload keeps ${other} branch isolated`, otherChat.visibleText.slice(0, 120));
    await clickBranch(page, tabs.find((tab) => tab.active)?.branch || labels[0]);
  }
  return chat;
}

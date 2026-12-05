// Playwright helpers for the zero-billable v0.3 browser flow. The harness serves
// web/ read-only and uses a local mock backend; no external network is allowed.

import path from 'node:path';
import { loadPlaywright, findChromium, collectDiagnostics, noHorizontalOverflow, overflowOk } from '../../lib/browser.mjs';
import { EVIDENCE_DIR, relPath } from './common.mjs';

export async function launchQaBrowser() {
  const playwright = loadPlaywright();
  const executablePath = findChromium(playwright.chromium);
  if (!executablePath) throw new Error('Chrome for Testing 159 executable not found');
  const browser = await playwright.chromium.launch({
    headless: true,
    executablePath,
    args: ['--no-sandbox', '--disable-dev-shm-usage', '--font-render-hinting=none'],
  });
  return { browser, executablePath, version: browser.version(), playwright };
}

export async function installV03Init(context) {
  await context.addInitScript(() => {
    window.__fzsSidecarCalls = [];
    window.__fzsSidecarWins = Object.create(null);
    window.__fzsScrollCalls = [];
    const originalOpen = window.open;
    window.open = function qaSidecarStub(url, name, features) {
      const key = String(name || '');
      const opened = window.__fzsSidecarWins[key] || {
        name: key,
        opens: 0,
        urls: [],
        focusCount: 0,
        closed: false,
        focus() {
          this.focusCount += 1;
        },
      };
      opened.opens += 1;
      opened.lastUrl = String(url || '');
      opened.urls.push(opened.lastUrl);
      opened.features = String(features || '');
      window.__fzsSidecarWins[key] = opened;
      window.__fzsSidecarCalls.push({ url: String(url || ''), name: key, features: String(features || ''), at: Date.now() });
      return opened;
    };
    const originalScroll = Element.prototype.scrollIntoView;
    Element.prototype.scrollIntoView = function qaScrollSpy(options) {
      window.__fzsScrollCalls.push({
        tag: this.tagName,
        className: typeof this.className === 'string' ? this.className : '',
        text: String(this.textContent || '').slice(0, 60),
        block: options && options.block ? String(options.block) : '',
        behavior: options && options.behavior ? String(options.behavior) : '',
        at: Date.now(),
      });
      if (typeof originalScroll === 'function') return originalScroll.apply(this, arguments);
      return undefined;
    };
    void originalOpen;
  });
}

export function diagnosticsFor(page) {
  return collectDiagnostics(page);
}

export async function screenshot(page, suite, filename, note) {
  const file = path.join(EVIDENCE_DIR, filename);
  await page.screenshot({ path: file, fullPage: false, animations: 'disabled' });
  suite.addArtifact(file, note);
  console.log(`SHOT  ${relPath(file)}`);
  return file;
}

export async function categoriesSnapshot(page) {
  return page.evaluate(() => {
    const labels = ['消费大件', '职业升学', '技术选型', '生活大事'];
    const text = (document.body && document.body.innerText) || '';
    const nodes = [...document.querySelectorAll('[data-category], .category-card, .category-tab, .home-category, [class*="category-"]')]
      .filter((node) => node instanceof HTMLElement && node.offsetParent !== null)
      .map((node) => ({
        tag: node.tagName,
        cls: String(node.className || ''),
        category: node.dataset ? node.dataset.category || '' : '',
        text: String(node.innerText || '').trim().slice(0, 120),
      }));
    return {
      labelsPresent: labels.filter((label) => text.includes(label)),
      labelsMissing: labels.filter((label) => !text.includes(label)),
      categoryNodes: nodes.slice(0, 24),
      categoryCount: nodes.filter((node) => node.category || /消费大件|职业升学|技术选型|生活大事/.test(node.text)).length,
      bodyText: text.slice(0, 3000),
    };
  });
}

export async function evidenceSnapshot(page) {
  return page.evaluate(() => {
    function pick(node, selectors) {
      for (const selector of selectors) {
        const el = node.querySelector(selector);
        if (el && String(el.textContent || '').trim()) return el;
      }
      return null;
    }
    const lists = [...document.querySelectorAll('[data-evidence-count], .evidence-list')];
    const scope = lists[0] || document;
    const cards = [...scope.querySelectorAll('.evidence-card, [data-card-n]')].filter((card) => {
      if (card.classList && card.classList.contains('is-skeleton')) return false;
      return card instanceof HTMLElement && card.offsetParent !== null;
    });
    const seen = new Set();
    const out = [];
    for (const card of cards) {
      const key = card.dataset && card.dataset.cardN ? `n:${card.dataset.cardN}` : String(card.innerText || '').slice(0, 80);
      if (seen.has(key)) continue;
      seen.add(key);
      const quoteNode = pick(card, ['.card-quote', 'blockquote', '[data-quote]', '.quote']);
      const titleNode = pick(card, ['.card-title', 'h3', 'h2']);
      const metaNode = pick(card, ['.card-meta-line', '.card-meta', '.source-pill']);
      let style = null;
      if (quoteNode) {
        const cs = getComputedStyle(quoteNode);
        style = {
          webkitLineClamp: cs.webkitLineClamp || '',
          lineClamp: cs.lineClamp || '',
          display: cs.display,
          overflow: cs.overflow,
          lineHeight: cs.lineHeight,
          height: quoteNode.getBoundingClientRect().height,
          clientHeight: quoteNode.clientHeight,
          scrollHeight: quoteNode.scrollHeight,
          clientWidth: quoteNode.clientWidth,
          textLength: Array.from(String(quoteNode.textContent || '')).length,
          animationName: cs.animationName,
        };
      }
      out.push({
        n: card.dataset && card.dataset.cardN ? card.dataset.cardN : '',
        title: titleNode ? String(titleNode.textContent || '').trim() : '',
        quote: quoteNode ? String(quoteNode.textContent || '').trim() : '',
        meta: metaNode ? String(metaNode.textContent || '').trim() : '',
        text: String(card.innerText || '').trim(),
        quoteStyle: style,
        hasSummaryNode: Boolean(card.querySelector('.card-summary')),
        hasLink: Boolean(card.querySelector('a[href], .orig-link')),
        openTarget: Boolean(card.querySelector('[data-open-card]')),
      });
    }
    return {
      count: out.length,
      declaredCount: lists[0] ? lists[0].dataset.evidenceCount || '' : '',
      cards: out.slice(0, 5),
      groupText: String((document.querySelector('#evidence-slot') || document).innerText || '').slice(0, 1600),
    };
  });
}

export async function readerSnapshot(page) {
  return page.evaluate(() => {
    const reader = document.getElementById('reader');
    const workbench = document.getElementById('workbench');
    const main = document.querySelector('#view-root, .main-col');
    const mark = reader ? reader.querySelector('mark.fzs-quote-flash') : null;
    const cs = reader ? getComputedStyle(reader) : null;
    const markCs = mark ? getComputedStyle(mark) : null;
    return {
      exists: Boolean(reader),
      hidden: reader ? reader.getAttribute('aria-hidden') : null,
      inert: reader ? Boolean(reader.inert) : null,
      split: workbench ? workbench.classList.contains('is-split') : false,
      sheet: reader ? reader.classList.contains('is-sheet-open') : false,
      mainWidth: main ? main.getBoundingClientRect().width : 0,
      viewportWidth: window.innerWidth,
      leftRatio: main ? main.getBoundingClientRect().width / window.innerWidth : 0,
      splitVar: workbench ? getComputedStyle(workbench).getPropertyValue('--split-left').trim() : '',
      readerVisible: reader ? reader.getBoundingClientRect().width > 0 && cs.visibility !== 'hidden' && cs.display !== 'none' : false,
      markText: mark ? String(mark.textContent || '').trim() : '',
      markClass: mark ? String(mark.className || '') : '',
      markAnimation: markCs ? markCs.animationName : '',
      markAnimationIterations: markCs ? markCs.animationIterationCount : '',
      scrollCalls: (window.__fzsScrollCalls || []).slice(-12),
      sidecarCalls: (window.__fzsSidecarCalls || []).slice(-8),
      sidecarWins: Object.entries(window.__fzsSidecarWins || {}).map(([name, value]) => ({
        name,
        opens: value.opens,
        focusCount: value.focusCount,
        lastUrl: value.lastUrl,
        features: value.features,
      })),
    };
  });
}

export async function chatSnapshot(page) {
  return page.evaluate(() => {
    const assistant = [...document.querySelectorAll('.chat-msg:not(.is-user) .assistant-body')].map((node) =>
      String(node.textContent || '').trim(),
    );
    const user = [...document.querySelectorAll('.chat-msg.is-user')].map((node) => String(node.textContent || '').trim());
    const input = document.getElementById('chat-input');
    const round = document.getElementById('round-indicator');
    return {
      assistant,
      user,
      roundLabel: round ? String(round.textContent || '').trim() : '',
      inputDisabled: input ? input.disabled : null,
      suggestionCount: document.querySelectorAll('.suggest-chip').length,
      bodyText: String((document.getElementById('chat-log') || document).innerText || '').slice(0, 2400),
    };
  });
}

export async function waitForEvidence(page, timeout = 15000) {
  await page.waitForFunction(
    () => {
      const list = document.querySelector('[data-evidence-count], .evidence-list');
      if (!list) return false;
      const cards = [...list.querySelectorAll('.evidence-card')].filter((card) => !card.classList.contains('is-skeleton'));
      const done = document.body.innerText.includes('反搜完成') || document.body.innerText.includes('每张一句原话');
      return cards.length > 0 && done;
    },
    null,
    { timeout },
  );
}

export async function waitForChatIdle(page, expectedReplies, timeout = 20000) {
  await page.waitForFunction(
    (expected) => {
      const nodes = [...document.querySelectorAll('.chat-msg:not(.is-user) .assistant-body')].filter(
        (node) => String(node.textContent || '').trim().length > 0,
      );
      if (nodes.length < expected) return false;
      const input = document.getElementById('chat-input');
      return !input || !input.disabled || input.placeholder.includes('3 轮');
    },
    expectedReplies,
    { timeout },
  );
}

export async function clickFirst(page, selectors) {
  for (const selector of selectors) {
    const locator = page.locator(selector).first();
    if ((await locator.count()) > 0 && (await locator.isVisible().catch(() => false))) {
      await locator.click();
      return selector;
    }
  }
  return null;
}

export async function clickButtonByText(page, pattern) {
  const roleLocator = page.getByRole('button', { name: pattern }).first();
  if ((await roleLocator.count()) > 0 && (await roleLocator.isVisible().catch(() => false))) {
    await roleLocator.click();
    return true;
  }
  const linkLocator = page.getByRole('link', { name: pattern }).first();
  if ((await linkLocator.count()) > 0 && (await linkLocator.isVisible().catch(() => false))) {
    await linkLocator.click();
    return true;
  }
  return false;
}

export async function overflowSnapshot(page) {
  const sizes = await noHorizontalOverflow(page);
  return { ...sizes, ok: overflowOk(sizes) };
}

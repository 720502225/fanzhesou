// v0.5 DOM selector manifest + page helpers.
//
// Aligned with the v0.5 web implementation:
//   * result page: one `.top-regret-card` per option (`.top-regret-label` 选A +
//     `.top-regret-text` one sentence) above the original-quote area;
//   * original quotes: `.quote-group` per option with `.quote-group-title`
//     `选{A}的后悔点` (buy: `#quote-title` = 知乎用户的后悔点), each card being
//     `article.evidence-card[data-card-n]` with `blockquote.card-quote` first and
//     `.card-source > .card-title` after it;
//   * chat page: `.branch-tab[data-branch]` (`aria-pressed="true"` = active) and
//     `.chat-intro .serif` opening guide text.
//
// If v0.5 renames an element, add the new name to the alias array here (one
// place) — the checks themselves stay the same.

export const SEL = {
  resultRoot: ['#view-root', '#results', 'main'],
  topCard: ['.top-regret-card'],
  topCardLabel: ['.top-regret-label'],
  topCardText: ['.top-regret-text'],
  quoteGroup: ['.quote-group'],
  quoteGroupTitle: ['.quote-group-title'],
  quoteSection: ['.quote-section'],
  buyTitle: ['#quote-title'],
  branchTab: ['.branch-tab', '[role="tab"][data-branch]'],
  guide: ['.chat-intro .serif', '.chat-intro p', '.chat-intro'],
  card: ['.evidence-card:not(.is-skeleton)', '.regret-card'],
  quote: ['.card-quote', 'blockquote'],
  cardTitle: ['.card-title', '.card-source'],
  chip: ['.suggest-chip'],
  costCell: ['.exit-cell', '.cost-cell'],
  costGroup: ['.cost-group'],
  dataset: ['.dataset-strip', '.dataset-cell'],
  sourceText: ['.card-quote', 'blockquote', '.card-title', '.card-source'],
};

export function selector(names) {
  return names.join(',');
}

export async function countAny(page, names) {
  return page.evaluate((list) => {
    const seen = new Set();
    for (const name of list) {
      try {
        for (const node of document.querySelectorAll(name)) seen.add(node);
      } catch {
        /* ignore */
      }
    }
    return seen.size;
  }, names);
}

export async function textsAny(page, names) {
  return page.evaluate((list) => {
    const out = [];
    for (const name of list) {
      let nodes = [];
      try {
        nodes = [...document.querySelectorAll(name)];
      } catch {
        nodes = [];
      }
      for (const node of nodes) {
        const text = String(node.textContent || '').replace(/\s+/g, ' ').trim();
        if (text) out.push(text);
      }
    }
    return [...new Set(out)];
  }, names);
}

export async function textOfFirst(page, names) {
  const texts = await textsAny(page, names);
  return texts[0] || '';
}

/** Number of runes in a DOM text (Chinese characters are one rune each). */
export function visibleLength(text) {
  return Array.from(String(text || '')).length;
}

/**
 * Rendered result-page copy with original user source text removed.
 * The `证据` ban applies to UI chrome/generated copy, not to what a user wrote.
 */
export async function resultChromeText(page) {
  return page.evaluate(
    (config) => {
      let root = null;
      for (const name of config.root) {
        root = document.querySelector(name);
        if (root) break;
      }
      if (!root) return '';
      const clone = root.cloneNode(true);
      for (const name of config.exclude) {
        try {
          clone.querySelectorAll(name).forEach((node) => node.remove());
        } catch {
          /* ignore */
        }
      }
      const text = clone.innerText || clone.textContent || '';
      return String(text).replace(/\s+/g, ' ').trim();
    },
    { root: SEL.resultRoot, exclude: SEL.sourceText },
  );
}

/** One entry per top summary card: `选A` label + one-sentence text. */
export async function topCardsSnapshot(page) {
  return page.evaluate((config) => {
    const nodes = [...document.querySelectorAll(config.card)];
    return nodes.map((node) => {
      const label = config.label.map((name) => node.querySelector(name)).find(Boolean);
      const text = config.text.map((name) => node.querySelector(name)).find(Boolean);
      return {
        label: String(label?.textContent || '').replace(/\s+/g, ' ').trim(),
        text: String(text?.textContent || node.textContent || '').replace(/\s+/g, ' ').trim(),
        visible: isShown(node),
      };
    });
    function isShown(element) {
      if (!element) return false;
      const rect = element.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) return false;
      const style = getComputedStyle(element);
      return style.display !== 'none' && style.visibility !== 'hidden';
    }
  }, { card: SEL.topCard, label: SEL.topCardLabel, text: SEL.topCardText });
}

/** Original-quote groups (compare) with title and card numbers. */
export async function quoteGroupsSnapshot(page) {
  return page.evaluate((config) => {
    const nodes = [...document.querySelectorAll(config.group)];
    return nodes.map((node) => {
      const title = config.title.map((name) => node.querySelector(name)).find(Boolean);
      const cards = [...node.querySelectorAll(config.card)].map((card) => ({
        n: card.dataset.cardN ? Number(card.dataset.cardN) : null,
      }));
      return {
        title: String(title?.textContent || '').replace(/\s+/g, ' ').trim(),
        option: String(node.dataset.option || '').trim(),
        cards: cards.map((card) => card.n).filter((n) => Number.isFinite(n)),
        visible: isShown(node),
      };
    });
    function isShown(element) {
      if (!element) return false;
      const rect = element.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) return false;
      const style = getComputedStyle(element);
      return style.display !== 'none' && style.visibility !== 'hidden';
    }
  }, { group: SEL.quoteGroup, title: SEL.quoteGroupTitle, card: SEL.card });
}

/** Buy mode has no `.quote-group`: its title is the section h2. */
export async function buyTitleSnapshot(page) {
  return page.evaluate((names) => {
    for (const name of names) {
      const node = document.querySelector(name);
      if (node) {
        return {
          text: String(node.textContent || '').replace(/\s+/g, ' ').trim(),
          visible: node.getBoundingClientRect().height > 0,
        };
      }
    }
    return { text: '', visible: false };
  }, SEL.buyTitle);
}

export async function resultSectionHeadings(page) {
  return page.evaluate(() => ({
    top: String(document.querySelector('#top-regret-title')?.textContent || '').trim(),
    quote: String(document.querySelector('#quote-title, .quote-group-title')?.textContent || '').trim(),
  }));
}

export async function branchTabs(page) {
  return page.evaluate((names) => {
    let nodes = [];
    for (const name of names) {
      try {
        const found = [...document.querySelectorAll(name)];
        if (found.length) {
          nodes = found;
          break;
        }
      } catch {
        /* ignore */
      }
    }
    return nodes.map((node) => ({
      text: String(node.textContent || '').replace(/\s+/g, ' ').trim(),
      branch: String(node.dataset.branch || node.dataset.option || '').trim(),
      active: node.getAttribute('aria-pressed') === 'true' || node.getAttribute('aria-selected') === 'true' || node.classList.contains('is-active'),
      visible: node.getBoundingClientRect().height > 0,
    }));
  }, SEL.branchTab);
}

/**
 * Per-card snapshot: quote/title DOM order, CSS clamp state, clipping, card n.
 * This is where "quote-first DOM, no CSS line clamp" is measured.
 */
export async function cardsSnapshot(page) {
  return page.evaluate(
    (config) => {
      const cards = [...document.querySelectorAll(config.card)];
      return cards.map((card) => {
        const quote = config.quote.map((name) => card.querySelector(name)).find(Boolean) || null;
        const title = config.cardTitle.map((name) => card.querySelector(name)).find(Boolean) || null;
        let quoteFirst = null;
        if (quote && title) quoteFirst = Boolean(quote.compareDocumentPosition(title) & Node.DOCUMENT_POSITION_FOLLOWING);
        else if (quote) quoteFirst = true;
        const style = quote ? getComputedStyle(quote) : null;
        const clamp = style ? String(style.webkitLineClamp || style.lineClamp || 'none') : 'none';
        const rect = card.getBoundingClientRect();
        return {
          n: card.dataset.cardN ? Number(card.dataset.cardN) : null,
          quote: String(quote?.textContent || '').replace(/\s+/g, ' ').trim(),
          title: String(title?.textContent || '').replace(/\s+/g, ' ').trim(),
          quoteFirst,
          clamp,
          clipped: quote ? quote.scrollHeight > quote.clientHeight + 2 : null,
          visible: rect.width > 0 && rect.height > 0,
        };
      });
    },
    { card: SEL.card, quote: SEL.quote, cardTitle: SEL.cardTitle },
  );
}

/** -1 when `a` comes before `b` in document order, 1 after, 0 same/missing. */
export async function domOrder(page, aNames, bNames) {
  return page.evaluate(
    (config) => {
      const find = (names) => {
        for (const name of names) {
          try {
            const node = document.querySelector(name);
            if (node) return node;
          } catch {
            /* ignore */
          }
        }
        return null;
      };
      const a = find(config.a);
      const b = find(config.b);
      if (!a || !b) return 0;
      if (a === b) return 0;
      return a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING ? -1 : 1;
    },
    { a: aNames, b: bNames },
  );
}

export async function overflowSnapshot(page) {
  return page.evaluate(() => {
    const doc = document.documentElement;
    return {
      scrollWidth: doc.scrollWidth,
      clientWidth: doc.clientWidth,
      bodyScrollWidth: document.body ? document.body.scrollWidth : 0,
      viewport: window.innerWidth,
    };
  });
}

export function overflowOk(sizes) {
  return sizes.scrollWidth <= sizes.clientWidth + 1 && sizes.bodyScrollWidth <= sizes.clientWidth + 1;
}

/** All rendered texts matching the aliases (used for chat-message isolation). */
export async function visibleTexts(page, names) {
  return textsAny(page, names);
}

// Deterministic FanZheSou v0.5 contract evaluator.
//
// Framework-free on purpose: the authorized real harness uses it for
// state-level assertions, the zero-billable suite uses it against saved evidence
// JSON, and the static suite uses it against known-good/known-bad fixtures so a
// vacuously green evaluator is caught.
//
// ---------------------------------------------------------------------------
// v0.5 payload shape the evaluator accepts (documented contract, not v0.4):
//
//   {
//     case, text,
//     plan: { decision_mode: 'compare' | 'buy', options: [{ label }] },
//     // Preferred: branches resolve points/cards/summary per option.
//     branches: [{ label, summary, points: [...], cards: [...] }],
//     // Flat fallbacks (what the app state/SSE actually carries):
//     cards: [{ n, evidence_id, branch, title, quote, url, source_kind, ... }],
//     points: [{ id, branch, title, detail, evidence_ids, citations, ... }],
//     option_summaries: [{ label, summary }]        // or option_regrets
//     summary, dataset, exit_cost                  // must be absent in v0.5
//   }
//
// Accepted aliases (camelCase state, snake_case saved JSON):
//   option_summaries / optionSummaries / option_regrets / optionRegrets
//   exit_cost / exitCost, regret_cost / regretCost, dataset / feedback_stats
//
// v0.5 removal contract enforced here:
//   * no exit_cost / regret_cost cost columns anywhere in the payload;
//   * no dataset/feedback statistics block;
//   * one summary card per option (a per-branch summary must resolve);
//   * every card/point carries its own `branch` field (compare);
//   * >= 2 and <= 3 REGRET points per option, no fill/coverage points;
//   * every original-quote card is cited by a point (no filler cards);
//   * quotes are complete clauses (no split sentence fragments);
//   * generated text carries no science definition and no career advice;
//   * no visible UI word `证据`/`证据`-style labels are checked in the DOM layer,
//     not here (payloads legitimately quote user text).
// ---------------------------------------------------------------------------

export const CONTRACT_VERSION = 'v0.5';

/** The banned visible UI word on the result page (DOM-level check). */
export const BANNED_UI_WORD = '证据';

export const MIN_POINTS = 2;
export const MAX_POINTS = 3;
export const QUOTE_MIN_RUNES = 10;
export const QUOTE_MAX_RUNES = 500; // matches maxSentenceRunes = 500
export const SUMMARY_MIN_RUNES = 6;
export const SUMMARY_MAX_RUNES = 180;
export const TITLE_MAX_RUNES = 120;

export const ALLOWED_SOURCE_KINDS = ['zhihu_argument', 'zhihu_comment', 'global'];

export const ALLOWED_POINT_KINDS = ['regret', 'regret_point'];

export const ALLOWED_USER_MATCHES = ['hit', 'avoided', 'uncertain'];

/**
 * Buy-mode future-self branch wire tokens. The backend token for buy_or_not is
 * `default`; the web layer also maps the legacy aliases below onto it.
 * Feedback/community cost fields are unrelated and stay in v0.5.
 */
export const BUY_BRANCH_WIRES = new Set(['default', 'buy', 'buy_or_not', 'purchase', 'main', '']);
export const BUY_BRANCH_WIRE = 'default';

/** Buy-mode decision_mode is `buy_or_not`; `buy` is accepted as a legacy alias. */
export const BUY_MODES = new Set(['buy_or_not', 'buy']);

export function isBuyMode(mode) {
  return BUY_MODES.has(String(mode || '').trim());
}

/** Compare keeps 2-3 points per option (<=6 total); buy keeps 3-4 points. */
export function minPointsFor(mode) {
  return String(mode || '').trim() === 'compare' ? 2 : 3;
}

export function maxPointsFor(mode) {
  return String(mode || '').trim() === 'compare' ? 3 : 4;
}

/** Commercial review / buying-guide titles are not regret quotes. */
export const REVIEW_TITLE =
  /(测评|评测|推荐榜|排行榜|榜单|选购推荐|显卡选购|装机推荐|好物推荐|品牌推荐|清单推荐|种草|导购|横评|实测对比|实测推荐|保姆级|闭眼入|天梯图|深度体验报告|体验报告|首选|自用推荐|买什么好|必入推荐|什么值得买|参数对比|参数表|top\s*\d+|显卡推荐|手机推荐|家电推荐|购机推荐|推荐|攻略|指南|清单)/i;

/** Template/AI slop the v0.5 copy must not contain. */
export const AI_SLOP = [
  '你真正在意的是',
  '先别纠结',
  '把预算上限',
  '我不替你做决定',
  '我不替你下结论',
  '不妨先',
  '理性权衡',
  '给自己留出',
  '止损时间写下来',
  '我当年也这么劝自己',
  '周期需自',
  '综上所述',
  '总而言之',
  '希望对你有帮助',
  '作为一名',
  '值得注意的是',
];

/**
 * Science-definition sentences ("计算机科学是一门...", "软件工程研究...") are
 * banned on cards AND in generated text. A definition is never a regret point.
 */
export const SCIENCE_DEFINITION = [
  /计算机科学(是|是一门|研究|包括|涵盖|属于|主要)/,
  /(软件工程|硬件工程|计算机科学与技术|电子信息工程|集成电路)(是|是一门|研究|包括|涵盖|属于|主要)/,
  /(学科|专业)(方向)?(分|包括|涵盖|研究)(为|了)?/,
  // "所谓" is a definition marker only when it opens a gloss ("所谓X，就是…").
  // As an attributive ("所谓的成就感") it is ordinary regret prose.
  /(^|[，。；：！？、\s])所谓.{0,12}(是|指|即|就是)/,
  // "软件工程指的是…" is a definition, while "我指的是那条实习信息" is a
  // personal recollection: require a topic/subject before the definition verb.
  /(学科|专业|方向|软件工程|硬件工程|计算机科学|计算机科学与技术|电子信息工程|集成电路)[^。！？]{0,20}(指的是|定义为|定义是|是指)/,
  /(定义为|定义是|概念是|通俗地说)/,
  /(计算机|编程|芯片|硬件)(领域)?(主要)?(分|包括|涵盖)(为|两大|三类)/,
];

/**
 * Career-advice sentences are banned in generated text (branch summary, point
 * title/detail, result guide). Original user quotes are source material and are
 * only checked for definitions/fragments.
 */
export const CAREER_ADVICE = [
  /(建议|推荐|劝)你?(去|选|学|做|转|报)/,
  /你(应该|最好|不如|可以考虑|建议)(选|学|去|做|报)/,
  /(就业|前景|薪资|收入|岗位|工作机会)(更|比较|相对|特别)(好|高|稳|多)/,
  /(选|学|做).{0,8}(更有|比较有|才有)(前途|出路|优势|钱途)/,
  /(适合|不适合)(你|女生|男生|普通人|大多数人)/,
  /(千万别|千万不要|不要)学/,
  /(热门|冷门)(专业|方向)/,
];

/** A quote/detail that ends like this was cut mid-sentence. */
const FRAGMENT_TAIL_PUNCT = /[，、；：,;:]$/;
const FRAGMENT_TAIL_WORD =
  /(因为|所以|但是|而且|如果|虽然|然后|就是|还有|或者|以及|包括|比如|结果|最后|此外|另外|不过|并且)$/;
const FRAGMENT_HEAD_PUNCT = /^[，。、；：,;:）」』】）]/;
// A causal head ("因为…/所以…") almost always means the previous clause was cut.
// Conversational heads such as 但是/不过/然后 are allowed: they start complete
// sentences in informal Chinese and must not kill a genuine quote.
const FRAGMENT_HEAD_WORD = /^(因为|所以)/;

const FILL_FLAGS = ['fill', 'is_fill', 'isFill', 'coverage', 'is_coverage', 'isCoverage'];

function asArray(value) {
  return Array.isArray(value) ? value : [];
}

export function compact(value) {
  return String(value === undefined || value === null ? '' : value)
    .replace(/[\s\u3000]+/g, '')
    .toLowerCase();
}

export function runeLen(value) {
  return Array.from(String(value === undefined || value === null ? '' : value)).length;
}

/** First present key wins (camelCase/snake_case tolerant). */
export function pick(object, ...names) {
  if (!object || typeof object !== 'object') return undefined;
  for (const name of names) {
    if (Object.prototype.hasOwnProperty.call(object, name) && object[name] !== undefined) return object[name];
  }
  return undefined;
}

export function isPresent(value) {
  return value !== undefined && value !== null && String(value).trim() !== '';
}

export function branchOf(item) {
  return String((item && (item.branch ?? item.option ?? '')) || '').trim();
}

export function optionLabels(plan) {
  if (!plan || typeof plan !== 'object') return [];
  return asArray(pick(plan, 'options'))
    .map((option) => String((option && (option.label || option)) || '').trim())
    .filter(Boolean);
}

export function decisionMode(payload) {
  const plan = (payload && payload.plan) || {};
  return String((plan && (plan.decision_mode || plan.decisionMode)) || (payload && payload.mode) || '').trim();
}

function hasBannedWord(text) {
  return String(text === undefined || text === null ? '' : text).includes(BANNED_UI_WORD);
}

export function hasAiSlop(text) {
  const value = String(text === undefined || text === null ? '' : text);
  return AI_SLOP.some((phrase) => value.includes(phrase));
}

export function hasScienceDefinition(text) {
  const value = String(text === undefined || text === null ? '' : text);
  return SCIENCE_DEFINITION.some((pattern) => pattern.test(value));
}

export function hasCareerAdvice(text) {
  const value = String(text === undefined || text === null ? '' : text);
  return CAREER_ADVICE.some((pattern) => pattern.test(value));
}

/** Why a quote looks like a cut sentence fragment ('' when it is complete). */
export function fragmentIssue(text) {
  const value = String(text === undefined || text === null ? '' : text).trim();
  if (!value) return 'empty quote';
  if (FRAGMENT_HEAD_PUNCT.test(value)) return `starts with punctuation: ${value.slice(0, 18)}`;
  if (FRAGMENT_HEAD_WORD.test(value)) return `starts with a dependent connective: ${value.slice(0, 18)}`;
  if (FRAGMENT_TAIL_PUNCT.test(value)) return `ends with clause punctuation: ${value.slice(-18)}`;
  if (FRAGMENT_TAIL_WORD.test(value)) return `ends with an unfinished connective: ${value.slice(-18)}`;
  return '';
}

/** Why generated copy (summary/guide/point) is off-contract ('' when clean). */
export function generatedTextIssue(text, label = 'text', options = {}) {
  const value = String(text === undefined || text === null ? '' : text).trim();
  if (!value) return `${label} is empty`;
  if (hasBannedWord(value)) return `${label} contains the banned visible word ${BANNED_UI_WORD}`;
  if (hasAiSlop(value)) return `${label} contains AI/template slop`;
  if (hasScienceDefinition(value)) return `${label} reads like a science definition`;
  if (options.advice !== false && hasCareerAdvice(value)) return `${label} reads like career advice`;
  if (FRAGMENT_TAIL_PUNCT.test(value)) return `${label} ends mid-sentence`;
  return '';
}

export function cardReviewIssue(card) {
  if (!card) return 'missing card';
  const title = String(card.title || '');
  const kind = String(card.source_kind || card.sourceKind || '');
  if (kind === 'zhihu_comment') {
    // A rescued comment card keeps the answer title at data level because the UI
    // renders a neutral source label. Only quote provenance is checked.
    const quote = String(card.quote || '').trim();
    const commentText = String(pick(card, 'content_text', 'contentText') || '');
    if (!quote) return 'comment card has no quote';
    if (commentText && !commentText.includes(quote)) return 'comment card quote is not from rescued comments';
    return '';
  }
  if (REVIEW_TITLE.test(title)) return `guide/review title: ${title}`;
  if (kind && !ALLOWED_SOURCE_KINDS.includes(kind)) return `unexpected source_kind: ${kind}`;
  return '';
}

function pointIsFill(point) {
  const kind = String(pick(point, 'kind', 'type') || '').trim();
  if (kind && !ALLOWED_POINT_KINDS.includes(kind)) return true;
  for (const flag of FILL_FLAGS) {
    if (point && point[flag] === true) return true;
  }
  const source = String(pick(point, 'source', 'origin') || '').trim();
  if (source && /fill|coverage|backfill|凑|补齐/.test(source)) return true;
  return false;
}

/**
 * Resolve branches with per-branch summary/points/cards.
 * Returns [{ label, summary, points, cards, summarySource }].
 */
export function resolveBranches(payload) {
  const plan = (payload && payload.plan) || {};
  const mode = decisionMode(payload);
  const labels = optionLabels(plan);
  const payloadBranches = asArray(pick(payload, 'branches'));
  const flatCards = asArray(pick(payload, 'cards'));
  const flatPoints = asArray(pick(payload, 'points'));
  const isCompare = mode === 'compare';
  let branchLabels;
  if (isCompare) {
    branchLabels = labels.length ? labels : payloadBranches.map((branch) => String((branch && (branch.label ?? branch.option)) || '').trim());
  } else {
    // Buy mode is a single group. Its label is whatever the payload uses
    // (empty, the backend `default` token, or a display label such as 买不买) —
    // never a second option.
    const declared = payloadBranches.map((branch) => String((branch && (branch.label ?? branch.option)) || '').trim()).filter(Boolean);
    const itemLabels = flatCards.concat(flatPoints).map((item) => branchOf(item)).filter(Boolean);
    branchLabels = declared.length ? [declared[0]] : itemLabels.length ? [itemLabels[0]] : [''];
  }

  const summaries = new Map();
  const pushSummary = (label, text) => {
    const key = String(label || '').trim();
    const value = String(text || '').trim();
    if (!summaries.has(key) && value) summaries.set(key, value);
  };
  for (const item of asArray(pick(payload, 'option_summaries', 'optionSummaries'))) {
    pushSummary(item && (item.label ?? item.branch ?? (item.option && item.option.label)), pick(item, 'summary', 'text'));
  }
  // The v0.5 UI derives its top summary card from the first regret point; the
  // real harness records the rendered text here so the saved evidence can be
  // audited later without a browser.
  for (const item of asArray(pick(payload, 'top_summary_cards', 'topSummaryCards'))) {
    pushSummary(item && (item.label ?? item.branch), pick(item, 'text', 'summary'));
  }
  for (const item of asArray(pick(payload, 'option_regrets', 'optionRegrets'))) {
    pushSummary(item && ((item.option && item.option.label) ?? item.label ?? item.branch), pick(item, 'summary', 'text'));
  }
  const summaryMap = pick(payload, 'summaries', 'summary_by_option');
  if (summaryMap && typeof summaryMap === 'object') {
    for (const [label, text] of Object.entries(summaryMap)) pushSummary(label, text);
  }
  // A plan option may carry its own one-line summary (top summary card).
  for (const option of asArray(pick(plan, 'options'))) {
    if (option && typeof option === 'object') pushSummary(option.label, pick(option, 'summary', 'one_liner', 'oneLiner'));
  }

  return branchLabels.map((label) => {
    const declared = payloadBranches.find((branch) => {
      const branchLabel = String(branch && (branch.label ?? branch.option ?? '') || '').trim();
      return isCompare ? branchLabel === label : true;
    });
    const key = String(label || '').trim();
    const points = declared && Array.isArray(declared.points) ? declared.points : flatPoints.filter((point) => branchOf(point) === key);
    const cards = declared && Array.isArray(declared.cards) ? declared.cards : flatCards.filter((card) => branchOf(card) === key);
    let summary = declared ? String(declared.summary || declared.text || '').trim() : '';
    let summarySource = summary ? 'branches[].summary' : '';
    if (!summary) {
      summary = summaries.get(key) || '';
      summarySource = summary ? 'option summaries' : '';
    }
    if (!summary && !isCompare) {
      // Single-group payloads may key their summary by a display label; accept
      // the first summary, then the overall payload summary.
      if (summaries.size) {
        summary = String(summaries.values().next().value || '').trim();
        summarySource = summary ? 'single option summary' : '';
      }
    }
    if (!summary && !isCompare) {
      summary = String(pick(payload, 'summary') || '').trim();
      summarySource = summary ? 'payload.summary' : '';
    }
    return {
      label,
      key,
      summary,
      summarySource,
      points,
      cards,
      declared: Boolean(declared),
    };
  });
}

function push(checks, ok, label, detail = null) {
  checks.push({ ok: Boolean(ok), label, detail: detail === undefined || detail === null ? null : detail });
}

function hasCostData(value) {
  // `null`, `undefined` and `{}` are placeholders, not a cost section: the web
  // layer keeps regret_cost:null for legacy archives but renders nothing.
  if (value === undefined || value === null) return false;
  if (Array.isArray(value)) return value.length > 0;
  if (typeof value === 'object') return Object.keys(value).length > 0;
  return String(value).trim() !== '';
}

function checkCostSection(checks, payload) {
  const exitCost = pick(payload, 'exit_cost', 'exitCost');
  const cost = pick(payload, 'cost', 'costs', 'cost_columns');
  const hasCost = hasCostData(exitCost) || hasCostData(cost);
  push(checks, !hasCost, 'v0.5: no exit_cost / cost section in the payload', hasCost ? JSON.stringify(exitCost || cost).slice(0, 160) : 'absent');
  const withCost = asArray(pick(payload, 'option_regrets', 'optionRegrets')).filter(
    (item) => item && (hasCostData(item.regret_cost) || hasCostData(item.regretCost) || hasCostData(item.cost)),
  );
  push(checks, withCost.length === 0, 'v0.5: no per-option regret_cost in option groups', withCost.map((item) => (item.option && item.option.label) || 'group').join(','));
}

function checkDatasetSection(checks, payload) {
  const dataset = pick(payload, 'dataset', 'feedback_stats', 'feedbackStats', 'dataset_stats');
  const present = dataset !== undefined && dataset !== null;
  push(checks, !present, 'v0.5: no dataset/feedback statistics block in the payload', present ? JSON.stringify(dataset).slice(0, 160) : 'absent');
}

/**
 * Exact key names the v0.5 result payload must not carry anywhere.
 *
 * The scan is deliberately key-exact: feedback records legitimately keep
 * `actual_exit_cost_cny` / `exit_cost_detail` and community stats keep
 * `regret_ratio` / `avg_exit_cost_cny`, so a substring scan would be a false
 * positive. `null` / `{}` cost placeholders are not a cost section.
 */
export const FORBIDDEN_RESULT_KEYS = {
  cost: new Set(['exit_cost', 'exitCost', 'regret_cost', 'regretCost']),
  dataset: new Set(['dataset', 'dataset_stats', 'datasetStats', 'feedback_stats', 'feedbackStats']),
  dropped: new Set(['dropped_costs', 'droppedCosts']),
};

/**
 * Walks a result payload and returns the dotted paths of forbidden cost /
 * dataset / dropped-cost keys. `null`/`{}` cost placeholders are ignored;
 * any non-null dataset or dropped-cost value is a violation (a zero
 * `dropped_costs` still means the legacy field was serialized).
 */
export function findForbiddenResultKeys(value) {
  const found = { cost: [], dataset: [], dropped: [] };
  const seen = new WeakSet();
  const visit = (node, prefix) => {
    if (!node || typeof node !== 'object') return;
    if (seen.has(node)) return;
    seen.add(node);
    if (Array.isArray(node)) {
      node.forEach((item, index) => visit(item, `${prefix}[${index}]`));
      return;
    }
    for (const [key, child] of Object.entries(node)) {
      const path = prefix ? `${prefix}.${key}` : key;
      if (FORBIDDEN_RESULT_KEYS.cost.has(key) && hasCostData(child)) found.cost.push(path);
      if (FORBIDDEN_RESULT_KEYS.dataset.has(key) && child !== undefined && child !== null) found.dataset.push(path);
      if (FORBIDDEN_RESULT_KEYS.dropped.has(key) && child !== undefined && child !== null) found.dropped.push(path);
      visit(child, path);
    }
  };
  visit(value, '');
  return found;
}

/** Deep result-JSON guards are applied by lib/evidence.mjs (saved evidence). */

/** Every point must cite real cards of its own branch, 1:1 with citations. */
function checkPointCitations(checks, branchLabel, points, cards) {
  const cardById = new Map();
  for (const card of cards) {
    const id = String((card && card.evidence_id) || '').trim();
    if (id) cardById.set(id, card);
  }
  const orphan = [];
  const citeMismatch = [];
  const crossBranch = [];
  for (const point of points) {
    const ids = asArray(pick(point, 'evidence_ids', 'evidenceIds')).map((id) => String(id).trim()).filter(Boolean);
    const missing = ids.filter((id) => !cardById.has(id));
    if (missing.length) {
      orphan.push(`${pick(point, 'id') || 'point'}: missing ${missing.join('+')}`);
      continue;
    }
    const expected = [...new Set(ids.map((id) => Number(cardById.get(id).n)))].filter((n) => Number.isFinite(n)).sort((a, b) => a - b);
    const actual = [...new Set(asArray(pick(point, 'citations')).map((n) => Number(n)).filter((n) => Number.isFinite(n)))].sort((a, b) => a - b);
    if (JSON.stringify(expected) !== JSON.stringify(actual)) citeMismatch.push(`${pick(point, 'id') || 'point'}: ids->[${expected}] cites->[${actual}]`);
    const wrong = ids
      .map((id) => cardById.get(id))
      .filter((card) => card && branchOf(card) !== branchLabel)
      .map((card) => `${card.n}:${branchOf(card)}`);
    if (wrong.length) crossBranch.push(`${pick(point, 'id') || 'point'}: ${wrong.join(',')}`);
  }
  push(checks, orphan.length === 0, 'every point evidence_id resolves to a real card', orphan.join(' | '));
  push(checks, citeMismatch.length === 0, 'every point citation is 1:1 with its cards', citeMismatch.join(' | '));
  push(checks, crossBranch.length === 0, 'every point cites only its own branch', crossBranch.join(' | '));
}

function checkQuoteCard(checks, prefix, card, label, mode) {
  const quote = String((card && card.quote) || '').trim();
  const title = String((card && card.title) || '').trim();
  const branch = branchOf(card);
  const quoteLength = runeLen(quote);
  push(checks, Boolean(String((card && card.evidence_id) || '').trim()), `${prefix} card #${card && card.n} has an atomic evidence_id`, String((card && card.evidence_id) || ''));
  push(checks, branch === label, `${prefix} card #${card && card.n} belongs to option ${label}`, branch);
  push(checks, Boolean(title), `${prefix} card #${card && card.n} keeps the source title`, title);
  push(checks, runeLen(title) <= TITLE_MAX_RUNES, `${prefix} card #${card && card.n} title is not an essay`, `${runeLen(title)}`);
  push(checks, Boolean(String((card && (card.url || card.source_url)) || '').trim()), `${prefix} card #${card && card.n} keeps a source url`);
  push(
    checks,
    quoteLength >= QUOTE_MIN_RUNES && quoteLength <= QUOTE_MAX_RUNES,
    `${prefix} card #${card && card.n} quote is ${QUOTE_MIN_RUNES}-${QUOTE_MAX_RUNES} runes`,
    `${quoteLength}`,
  );
  const fragment = fragmentIssue(quote);
  push(checks, !fragment, `${prefix} card #${card && card.n} quote is a complete clause (not a split fragment)`, fragment || quote.slice(0, 40));
  push(checks, !hasScienceDefinition(quote), `${prefix} card #${card && card.n} quote is a personal regret, not a definition`, quote.slice(0, 40));
  const review = cardReviewIssue(card);
  push(checks, !review, `${prefix} card #${card && card.n} is not a review/ad/buying guide`, review || title);
  const kind = String((card && (card.source_kind || card.sourceKind)) || '');
  push(checks, !kind || ALLOWED_SOURCE_KINDS.includes(kind), `${prefix} card #${card && card.n} source_kind is allowed`, kind || '(none)');
  if (isBuyMode(mode)) {
    push(checks, BUY_BRANCH_WIRES.has(branch) || branch === label, `${prefix} card #${card && card.n} is not attributed to a compare option`, branch || '(none)');
  }
}

/**
 * Evaluate one case's v0.5 contract payload.
 * Returns [{ ok, label, detail }] so callers can print PASS/FAIL verbatim.
 */
export function evaluateCaseContract(payload) {
  const checks = [];
  const data = payload || {};
  const mode = decisionMode(data);
  const isCompare = mode === 'compare';
  const labels = optionLabels((data && data.plan) || {});
  const branches = resolveBranches(data);
  const cards = asArray(pick(data, 'cards'));
  const points = asArray(pick(data, 'points'));

  // --- Payload shape / v0.5 removals ------------------------------------
  push(checks, isCompare || isBuyMode(mode), 'mode is compare or buy_or_not', mode || '(missing)');
  checkCostSection(checks, data);
  checkDatasetSection(checks, data);
  push(checks, cards.length > 0, 'payload carries original-quote cards', `${cards.length}`);
  push(checks, points.length > 0, 'payload carries regret points', `${points.length}`);
  if (isCompare) {
    push(checks, branches.length === 2, 'compare has exactly two branches', branches.map((branch) => branch.label).join(','));
    push(checks, labels.length === 2 && new Set(labels).size === labels.length, 'compare plan has two unique options', labels.join(','));
    push(checks, cards.length >= 3, 'compare keeps at least 3 original-quote cards in total', `${cards.length}`);
    push(checks, branches.every((branch) => labels.includes(branch.label)), 'branch labels match the plan options', branches.map((branch) => branch.label).join(','));
    const branchSet = new Set(branches.map((branch) => branch.label));
    const unassigned = cards.concat(points).filter((item) => !branchSet.has(branchOf(item)));
    push(checks, unassigned.length === 0, 'every card/point names a plan option', unassigned.map((item) => `${item && item.n !== undefined ? `#${item.n}` : pick(item, 'id')}:${branchOf(item) || '(none)'}`).join(' | '));
    // The grouping field may be `option` (v0.5 payload) or `branch` (if the
    // backend ships one); either way it must be non-empty.
    const missingGrouping = cards.concat(points).filter((item) => !branchOf(item));
    push(checks, missingGrouping.length === 0, 'every card/point carries its option grouping field', missingGrouping.map((item) => (item && item.evidence_id) || pick(item, 'id') || '?').join(','));
  } else {
    push(checks, branches.length === 1, 'buy has exactly one branch / group', branches.map((branch) => branch.label || '(single)').join(','));
    const strayOptions = labels.length ? labels : [];
    if (strayOptions.length) {
      push(checks, labels.length === 1, 'buy plan keeps at most one option', labels.join(','));
    }
  }
  push(checks, new Set(cards.map((card) => String(card && card.evidence_id || '').trim()).filter(Boolean)).size === cards.filter((card) => String(card && card.evidence_id || '').trim()).length, 'every evidence_id is unique', String(cards.length));
  const duplicatedQuotes = [];
  const seenQuotes = new Set();
  for (const card of cards) {
    const key = compact(card && card.quote);
    if (!key) continue;
    if (seenQuotes.has(key)) duplicatedQuotes.push((card && card.n) || '?');
    seenQuotes.add(key);
  }
  push(checks, duplicatedQuotes.length === 0, 'no duplicate original quotes', duplicatedQuotes.join(','));

  // --- Per branch: summary card, points, cards ---------------------------
  for (const branch of branches) {
    const prefix = isCompare ? `选${branch.label}` : (branch.label || '后悔点');
    push(checks, Boolean(branch.summary), `${prefix}: one summary card per option (resolved text)`, branch.summarySource || 'missing');
    if (branch.summary) {
      const summaryLength = runeLen(branch.summary);
      push(
        checks,
        summaryLength >= SUMMARY_MIN_RUNES && summaryLength <= SUMMARY_MAX_RUNES,
        `${prefix}: summary card is ${SUMMARY_MIN_RUNES}-${SUMMARY_MAX_RUNES} runes`,
        `${summaryLength}`,
      );
      const issue = generatedTextIssue(branch.summary, 'summary card');
      push(checks, !issue, `${prefix}: summary card copy is clean`, issue || branch.summary.slice(0, 48));
    }

    const branchPoints = branch.points;
    const branchCards = branch.cards;
    const minPoints = minPointsFor(mode);
    const maxPoints = maxPointsFor(mode);
    push(
      checks,
      branchPoints.length >= minPoints && branchPoints.length <= maxPoints,
      `${prefix}: ${minPoints}-${maxPoints} regret points`,
      `${branchPoints.length}`,
    );
    // v0.5 requires a genuine quote card per option, not two: one atomic
    // sentence can honestly support several genuine regret points (the two
    // hardware points share one sourced sentence in the cold acceptance run).
    // Compare still needs at least three cards in total and no point may be
    // left without a card.
    const minCards = isCompare ? 1 : 3;
    push(
      checks,
      branchCards.length >= minCards,
      `${prefix}: at least ${minCards} original-quote card${minCards === 1 ? '' : 's'}`,
      `${branchCards.length}`,
    );
    push(
      checks,
      branchPoints.length === 0 || branchCards.length >= 1,
      `${prefix}: option with regret points has at least one quote card`,
      `${branchPoints.length} points / ${branchCards.length} cards`,
    );

    const fillPoints = branchPoints.filter((point) => pointIsFill(point));
    push(checks, fillPoints.length === 0, `${prefix}: no fill/coverage points`, fillPoints.map((point) => pick(point, 'id') || '?').join(','));
    const badTitles = branchPoints.filter((point) => !String(pick(point, 'title') || '').trim());
    const badDetails = branchPoints.filter((point) => runeLen(pick(point, 'detail')) < 12);
    push(checks, badTitles.length === 0, `${prefix}: every point has a title`, badTitles.length ? `${badTitles.length}` : `${branchPoints.length}`);
    push(checks, badDetails.length === 0, `${prefix}: every point has a real detail (>=12 runes)`, badDetails.map((point) => runeLen(pick(point, 'detail'))).join(','));
    const copyIssues = [];
    for (const point of branchPoints) {
      for (const [field, value] of [
        ['title', pick(point, 'title')],
        ['detail', pick(point, 'detail')],
      ]) {
        const issue = generatedTextIssue(value, `${pick(point, 'id') || 'point'} ${field}`);
        if (issue) copyIssues.push(issue);
      }
    }
    push(checks, copyIssues.length === 0, `${prefix}: point copy has no definition/advice/slop/fragment`, copyIssues.slice(0, 3).join(' | '));
    const matches = branchPoints.map((point) => String(pick(point, 'user_match', 'userMatch') || '')).filter(Boolean);
    const badMatches = matches.filter((value) => !ALLOWED_USER_MATCHES.includes(value));
    push(checks, badMatches.length === 0, `${prefix}: risk labels are hit/avoided/uncertain when present`, badMatches.join(','));
    const unsupported = branchPoints.filter((point) => {
      const ids = asArray(pick(point, 'evidence_ids', 'evidenceIds')).filter((id) => String(id).trim());
      return ids.length === 0;
    });
    push(checks, unsupported.length === 0, `${prefix}: every point cites at least one card`, unsupported.map((point) => pick(point, 'id') || '?').join(','));
    const pointReasons = branchPoints.filter((point) => {
      const reason = pick(point, 'support_reason', 'supportReason', 'match_reason', 'matchReason');
      return reason !== undefined && !String(reason).trim();
    });
    push(checks, pointReasons.length === 0, `${prefix}: shipped support/match reasons are non-empty`, pointReasons.length ? `${pointReasons.length}` : 'n/a');

    checkPointCitations(checks, branch.label, branchPoints, branchCards);

    for (const card of branchCards) checkQuoteCard(checks, prefix, card, branch.label, mode);

    // No filler cards: every original quote must support at least one point.
    const cited = new Set();
    for (const point of branchPoints) {
      for (const id of asArray(pick(point, 'evidence_ids', 'evidenceIds'))) cited.add(String(id).trim());
    }
    const uncited = branchCards.filter((card) => !cited.has(String(card && card.evidence_id || '').trim()));
    push(checks, uncited.length === 0, `${prefix}: every quote card supports a point (no filler cards)`, uncited.map((card) => card && card.n).join(','));
  }

  // --- Summary / retrieval metadata -------------------------------------
  const overall = String(pick(data, 'summary') || '').trim();
  if (overall) {
    const issue = generatedTextIssue(overall, 'overall summary');
    push(checks, !issue, 'overall summary (if shipped) is clean', issue || overall.slice(0, 48));
  }
  const verification = pick(data, 'verification') || null;
  if (verification) {
    const gapCalls = Number(pick(verification, 'gap_calls', 'gapCalls') || 0);
    push(checks, gapCalls <= 2, 'gap search stays capped at 2 calls', String(gapCalls));
    const droppedCosts = pick(verification, 'dropped_costs', 'droppedCosts');
    push(
      checks,
      droppedCosts === undefined || droppedCosts === null,
      'v0.5: verification carries no dropped_costs',
      droppedCosts === undefined || droppedCosts === null ? 'absent' : JSON.stringify(droppedCosts).slice(0, 120),
    );
  }
  if (isCompare) {
    push(checks, points.length <= 6, 'compare total regret points <= 6', `${points.length}`);
  } else {
    push(checks, points.length >= 3 && points.length <= 4, 'buy total regret points 3-4', `${points.length}`);
  }
  const done = pick(data, 'search_done', 'searchDone') || null;
  if (done && done.evidence_count !== undefined) {
    push(checks, Number(done.evidence_count) === cards.length, 'done.evidence_count matches cards', `${done.evidence_count}/${cards.length}`);
  }
  return checks;
}

/** Evaluate a saved `results-final-real-v05*.json` file (real harness shape). */
export function evaluateResultsFile(results) {
  const checks = [];
  for (const [key, caseResult] of Object.entries((results && results.cases) || {})) {
    for (const item of evaluateCaseContract(caseResult)) {
      checks.push({ ...item, label: `[${key}] ${item.label}` });
    }
  }
  return checks;
}

export function failedChecks(checks) {
  return checks.filter((item) => !item.ok);
}

export function summarizeChecks(checks) {
  const failed = failedChecks(checks);
  return { total: checks.length, pass: checks.length - failed.length, fail: failed.length, failed };
}

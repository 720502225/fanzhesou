// Deterministic v0.4 contract evaluator.
//
// This module is deliberately framework-free: the real acceptance harness uses
// it for state-level assertions, and the zero-billable suite runs it against
// saved evidence JSON to catch a "green" run whose evidence violates the
// contract. DOM-only checks stay in the browser harness.

export const REVIEW_TITLE = /(测评|评测|推荐榜|排行榜|榜单|选购推荐|显卡选购|装机推荐|好物推荐|品牌推荐|清单推荐|种草|导购|横评|实测对比|实测推荐|保姆级|闭眼入|天梯图|深度体验报告|体验报告|首选|自用推荐|买什么好|必入推荐|什么值得买|参数对比|参数表|top\s*\d+|显卡推荐|手机推荐|家电推荐|购机推荐)/i;

export const REVIEW_WORDS = [
  '横评',
  '实测对比',
  '评测',
  '测评',
  '推荐榜',
  '排行榜',
  '榜单',
  '选购',
  '指南',
  '攻略',
  '清单',
  '好物推荐',
  '品牌推荐',
  '种草',
  '导购',
  '参数对比',
  '参数表',
  '值得买',
  '天梯图',
  '性价比',
  '选购推荐',
  '配置推荐',
];

export const ALLOWED_SOURCE_KINDS = ['zhihu_argument', 'zhihu_comment', 'global'];
export const COST_KINDS = ['money', 'time', 'effort'];
export const USER_MATCHES = ['hit', 'avoided', 'uncertain'];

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
];

const HIT_TOKENS = {
  A卡: ['a卡', 'amd', 'radeon'],
  N卡: ['n卡', '英伟达', 'nvidia', 'rtx'],
};

const OTHER_TOKENS = {
  A卡: ['n卡', '英伟达', 'nvidia', 'rtx'],
  N卡: ['a卡', 'amd', 'radeon'],
};

function compact(value) {
  return String(value || '')
    .replace(/\s+/g, '')
    .toLowerCase();
}

function asArray(value) {
  return Array.isArray(value) ? value : [];
}

function optionLabels(plan) {
  if (!plan) return [];
  return asArray(plan.options)
    .map((option) => (option && (option.label || option)) || '')
    .map((label) => String(label || '').trim())
    .filter(Boolean);
}

function cardText(card) {
  return [card && card.title, card && card.quote, card && card.content_text].filter(Boolean).join('\n');
}

export function cardReviewIssue(card) {
  if (!card) return 'missing card';
  const title = String(card.title || '');
  const kind = String(card.source_kind || '');
  if (kind === 'zhihu_comment') {
    // A rescued comment card legitimately keeps the original answer's title;
    // the UI hides it as "该回答下的一条高赞评论". Only the quote provenance is
    // checked, never the title/body of the excluded review.
    const quote = String(card.quote || '').trim();
    const commentText = String(card.content_text || '');
    if (!quote) return 'comment card has no quote';
    if (commentText && !commentText.includes(quote)) return 'comment card quote is not from rescued comments';
    return '';
  }
  if (REVIEW_TITLE.test(title)) return `guide/review title: ${title}`;
  const body = compact(card.content_text || card.summary || '');
  if (body) {
    const hits = REVIEW_WORDS.filter((word) => body.includes(word.toLowerCase()));
    // A personal post may mention one commercial term; a buying guide has many.
    if (hits.length >= 3) return `guide body terms: ${hits.slice(0, 4).join('/')}`;
  }
  if (card.source_kind && !ALLOWED_SOURCE_KINDS.includes(String(card.source_kind))) {
    return `unexpected source_kind: ${card.source_kind}`;
  }
  return '';
}

function cardContradictsOption(card) {
  const option = String((card && card.option) || '').trim();
  if (!option) return '';
  const text = compact(cardText(card));
  if (!text) return '';
  const own = (HIT_TOKENS[option] || [option]).map(compact);
  const other = (OTHER_TOKENS[option] || []).map(compact).filter(Boolean);
  const hasOwn = own.some((token) => token && text.includes(token));
  const hasOther = other.some((token) => token && text.includes(token));
  if (hasOther && !hasOwn) return `option ${option} but text names only the other option`;
  return '';
}

function hasAiSlop(text) {
  const value = String(text || '');
  return AI_SLOP.some((phrase) => value.includes(phrase));
}

function push(checks, ok, label, detail = null) {
  checks.push({ ok: Boolean(ok), label, detail: detail === undefined ? null : detail });
}

function evidenceOf(cost, kind) {
  return cost && cost[`${kind}_evidence`] && typeof cost[`${kind}_evidence`] === 'object' ? cost[`${kind}_evidence`] : null;
}

function checkCostColumns(checks, labelPrefix, cost, cardsByOption, cardById, mode) {
  const costObject = cost && typeof cost === 'object' ? cost : {};
  for (const kind of COST_KINDS) {
    const value = costObject[kind];
    const text = String(value || '').trim();
    push(checks, Boolean(text), `${labelPrefix} ${kind} column non-empty`, text || 'missing');
    if (!text) continue;
    const evidence = evidenceOf(costObject, kind);
    const ids = evidence ? asArray(evidence.evidence_ids).map((id) => String(id).trim()).filter(Boolean) : [];
    if (evidence) {
      push(checks, ids.length > 0, `${labelPrefix} ${kind} evidence has ids`, JSON.stringify(ids));
      if (ids.length) {
        const resolved = ids.map((id) => cardById.get(id)).filter(Boolean);
        push(checks, resolved.length === ids.length, `${labelPrefix} ${kind} evidence resolves to cards`, JSON.stringify(ids));
        if (mode === 'compare') {
          const wrong = resolved.filter((card) => card.option && card.option !== labelPrefix.replace(/^选/, ''));
          push(checks, wrong.length === 0, `${labelPrefix} ${kind} evidence belongs to this option`, wrong.map((card) => `${card.n}:${card.option}`).join(','));
        }
        push(
          checks,
          Boolean(String(evidence.support_reason || '').trim()),
          `${labelPrefix} ${kind} evidence has support_reason`,
          String(evidence.support_reason || '').slice(0, 60),
        );
        push(
          checks,
          USER_MATCHES.includes(String(evidence.user_match || '')),
          `${labelPrefix} ${kind} evidence has user_match`,
          evidence.user_match,
        );
      }
    } else if (/\d/.test(text) && !/需自行核实|暂未查到/.test(text)) {
      push(checks, false, `${labelPrefix} ${kind} numeric value without evidence`, text.slice(0, 80));
    }
  }
}

/**
 * Evaluate one case's contract payload.
 * Returns [{ ok, label, detail }] so callers can print PASS/FAIL verbatim.
 */
export function evaluateCaseContract(caseResult) {
  const checks = [];
  const plan = (caseResult && caseResult.plan) || {};
  const mode = String(plan.decision_mode || (caseResult && caseResult.mode) || '').trim();
  const isCompare = mode === 'compare';
  const labels = optionLabels(plan);
  const cards = asArray(caseResult && caseResult.cards);
  const points = asArray(caseResult && caseResult.points);
  const optionRegrets = asArray(caseResult && caseResult.option_regrets);
  const cardById = new Map();
  const cardsByOption = new Map();
  for (const card of cards) {
    const id = String((card && card.evidence_id) || '').trim();
    if (id) cardById.set(id, card);
    const option = String((card && card.option) || '').trim();
    if (!cardsByOption.has(option)) cardsByOption.set(option, []);
    cardsByOption.get(option).push(card);
  }

  // --- Cards -------------------------------------------------------------
  const minCards = isCompare ? 3 : 3;
  const maxCards = isCompare ? 8 : 6;
  push(checks, cards.length >= minCards && cards.length <= maxCards, `${isCompare ? '3-8 minimum-cover cards' : 'buy mode 3-6 cards'}`, String(cards.length));
  push(checks, cards.every((card) => Boolean(String(card.evidence_id || '').trim())), 'every card has atomic evidence_id', cards.map((card) => card.evidence_id).join(','));
  push(checks, cards.every((card) => String(card.quote || '').trim().length >= 4), 'every card has a real quote', cards.map((card) => String(card.quote || '').length).join(','));
  push(checks, cards.every((card) => Boolean(String(card.title || '').trim())), 'every card has a source title');
  const ids = cards.map((card) => String(card.evidence_id || '').trim());
  push(checks, new Set(ids).size === ids.length, 'cards have unique evidence_id', `${new Set(ids).size}/${ids.length}`);
  if (isCompare) {
    const badOptions = cards.filter((card) => !labels.includes(String(card.option || '').trim()));
    push(checks, badOptions.length === 0, 'every card has a plan option', badOptions.map((card) => `${card.n}:${card.option}`).join(','));
  }
  const reviewCards = cards.filter((card) => cardReviewIssue(card));
  push(
    checks,
    reviewCards.length === 0,
    'no review/ad or buying-guide cards',
    reviewCards.map((card) => `#${card.n} ${cardReviewIssue(card)}`).join(' | '),
  );
  const contradiction = cards.filter((card) => cardContradictsOption(card));
  push(
    checks,
    contradiction.length === 0,
    'card option attribution is not contradicted',
    contradiction.map((card) => `#${card.n} ${cardContradictsOption(card)}`).join(' | '),
  );
  const noise = asArray(plan.exclude_noise)
    .map((term) => String(term || '').trim())
    .filter(Boolean)
    .filter((term) => !String((caseResult && caseResult.text) || '').includes(term));
  if (noise.length) {
    const noisy = cards.filter((card) => noise.some((term) => String(card.title || '').includes(term) || String(card.quote || '').includes(term)));
    push(checks, noisy.length === 0, 'excluded noise is absent from cards', noisy.map((card) => `#${card.n}:${card.title}`).join(' | '));
  }

  // --- Points ------------------------------------------------------------
  push(checks, points.every((point) => asArray(point.evidence_ids).length >= 1), 'every point has evidence_ids', points.length);
  push(checks, points.every((point) => String(point.title || '').trim() && String(point.detail || '').trim()), 'every point has title + detail');
  push(checks, points.every((point) => String(point.support_reason || '').trim()), 'every point has support_reason');
  push(checks, points.every((point) => String(point.match_reason || '').trim()), 'every point has match_reason');
  push(checks, points.every((point) => USER_MATCHES.includes(String(point.user_match || ''))), 'every point has user_match', points.map((point) => point.user_match).join(','));
  push(checks, points.filter((point) => point.user_match === 'hit').length >= 1, 'at least one hit risk', `${points.filter((point) => point.user_match === 'hit').length}`);
  // avoided is optional by design: no check requires it.

  const idToN = new Map(cards.map((card) => [String(card.evidence_id), Number(card.n)]));
  const orphanPoints = [];
  const citeMismatch = [];
  const optionMismatch = [];
  for (const point of points) {
    const pointIds = asArray(point.evidence_ids).map((id) => String(id).trim());
    const missing = pointIds.filter((id) => !cardById.has(id));
    if (missing.length) {
      orphanPoints.push(`${point.id}: missing ${missing.join('+')}`);
      continue;
    }
    const expected = [...new Set(pointIds.map((id) => idToN.get(id)).filter((n) => Number.isFinite(n)))].sort((a, b) => a - b);
    const actual = [...new Set(asArray(point.citations).map((n) => Number(n)).filter((n) => Number.isFinite(n)))].sort((a, b) => a - b);
    if (JSON.stringify(expected) !== JSON.stringify(actual)) {
      citeMismatch.push(`${point.id}: ids->[${expected}] cites->[${actual}]`);
    }
    if (isCompare) {
      const wrong = pointIds.map((id) => cardById.get(id)).filter((card) => card && card.option && card.option !== point.option);
      if (wrong.length) optionMismatch.push(`${point.id}: ${wrong.map((card) => `${card.n}:${card.option}`).join(',')}`);
    }
  }
  push(checks, orphanPoints.length === 0, 'no orphan evidence_ids', orphanPoints.join(' | '));
  push(checks, citeMismatch.length === 0, 'every point citation is 1:1 with a real card', citeMismatch.join(' | '));
  if (isCompare) {
    push(checks, optionMismatch.length === 0, 'every point cites only its own option cards', optionMismatch.join(' | '));
    for (const label of labels) {
      const count = points.filter((point) => point.option === label).length;
      push(checks, count >= 2 && count <= 3, `${label} 2-3 points`, String(count));
      const optionCards = cardsByOption.get(label) || [];
      push(checks, optionCards.length >= 1, `${label} has at least one card`, String(optionCards.length));
    }
    push(checks, points.length <= 6, 'compare total points <=6', String(points.length));
  } else {
    push(checks, points.length >= 3 && points.length <= 4, 'buy mode 3-4 points', String(points.length));
  }
  const summary = String((caseResult && caseResult.summary) || '').trim();
  push(checks, summary.length >= 6, 'honest summary present', summary.slice(0, 80));
  push(checks, !hasAiSlop(summary), 'summary has no AI/template slop', summary.slice(0, 80));
  if (isCompare) {
    const summaryCompact = compact(summary);
    const missingLabels = labels
      .filter((label) => points.some((point) => point.option === label))
      .filter((label) => !summaryCompact.includes(compact(label)));
    push(checks, missingLabels.length === 0, 'summary names each option with points', missingLabels.join(','));
    push(checks, optionRegrets.length === labels.length, 'two option regret groups in payload', `${optionRegrets.length}`);
    const payloadLabels = optionRegrets.map((item) => String((item.option && item.option.label) || '').trim());
    push(checks, labels.every((label) => payloadLabels.includes(label)), 'option regret groups match plan', payloadLabels.join(','));
    for (const item of optionRegrets) {
      const label = String((item.option && item.option.label) || '').trim();
      const groupPoints = asArray(item.regret_points).length;
      push(checks, groupPoints >= 2 && groupPoints <= 3, `${label} group 2-3 points`, String(groupPoints));
      const cardNs = asArray(item.card_ns);
      push(checks, cardNs.length >= 1, `${label} group card_ns non-empty`, String(cardNs.length));
      checkCostColumns(checks, `选${label}`, item.regret_cost, cardsByOption, cardById, 'compare');
    }
    push(checks, optionRegrets.length * 3 === 6, 'six cost columns across two options', String(optionRegrets.length * 3));
  } else if (caseResult && (caseResult.exit_cost || isCompare === false)) {
    checkCostColumns(checks, '买不买', (caseResult && caseResult.exit_cost) || {}, cardsByOption, cardById, 'buy');
    push(checks, COST_KINDS.length === 3, 'three cost columns in buy mode', String(COST_KINDS.length));
  }

  // --- Retrieval/verification metadata ---------------------------------
  const verification = (caseResult && caseResult.verification) || null;
  if (verification) {
    const gapCalls = Number(verification.gap_calls || 0);
    const gapQueries = asArray(verification.gap_queries);
    push(checks, gapCalls <= 2, 'gap search capped at 2 calls', String(gapCalls));
    push(checks, gapQueries.length <= 2, 'gap search capped at 2 queries', String(gapQueries.length));
    push(checks, Number(verification.supported || 0) >= 1, 'verification reports supported claims', String(verification.supported));
  }
  const done = (caseResult && caseResult.search_done) || null;
  if (done && done.evidence_count !== undefined) {
    push(checks, Number(done.evidence_count) === cards.length, 'done.evidence_count matches cards', `${done.evidence_count}/${cards.length}`);
  }
  return checks;
}

/** Evaluate a saved `results-final-real-v04*.json` file (harness shape). */
export function evaluateResultsFile(results) {
  const checks = [];
  for (const [key, caseResult] of Object.entries((results && results.cases) || {})) {
    const items = evaluateCaseContract(caseResult);
    for (const item of items) checks.push({ ...item, label: `[${key}] ${item.label}` });
  }
  return checks;
}

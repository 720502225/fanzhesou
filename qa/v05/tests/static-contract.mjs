// Zero-billable v0.5 static + saved-evidence contract gate.
//
// 1) evaluator self-test against lib/fixtures-v05.mjs (known-good payloads must
//    pass; every known-bad mutation must fail) — proves the contract is not
//    vacuously green;
// 2) saved-evidence audit self-test against synthetic results objects: absent
//    evidence is PENDING, a single-case diagnostic is PENDING for the missing
//    case, and cost/dataset/dropped_costs/orphan citations/empty cards FAIL;
// 3) v0.5 source guards: branch field on card/point structs, no
//    fillMissingPoints, maxSentenceRunes = 500, no exit_cost/dataset section,
//    no suggestion chips, no quote CSS clamp, required v0.5 UI markers;
// 4) saved-evidence audit with the same evaluator as the real harness;
// 5) persistence self-tests (atomic writes, PENDING-aware counts, status
//    collision, metrics projection, ledger math).
//
// `--self-test` runs only (1), (2) and (5): no source guard, no backend, no
// evidence needed. That mode is for validating this harness itself, never
// acceptance.
//
// A FAIL means the tree does not satisfy the v0.5 contract. A PENDING means the
// thing cannot be decided with what is present (e.g. the authorized real run has
// not produced evidence yet) — it is never counted as a pass.

import fs from 'node:fs';
import path from 'node:path';
import { Suite, PROJECT_ROOT, EVIDENCE_DIR, readText, readJson, relPath } from '../lib/common.mjs';
import {
  AI_SLOP,
  BANNED_UI_WORD,
  evaluateCaseContract,
  failedChecks,
  findForbiddenResultKeys,
  fragmentIssue,
  hasScienceDefinition,
  hasCareerAdvice,
  resolveBranches,
  isBuyMode,
} from '../lib/contract.mjs';
import { evaluateEvidence, evidenceCounts } from '../lib/evidence.mjs';
import { COMPARE_FIXTURE, BUY_FIXTURE, MUTATIONS, FRAGMENT_PROBES, BUY_CHAT_BRANCH, clone } from '../lib/fixtures-v05.mjs';
import { BUY_BRANCH_WIRES } from '../lib/contract.mjs';
import { atomicWriteJson, computeCounts, ledgerDelta, quotaDateKey, summarizeCase } from '../lib/result-store.mjs';

const SELF_TEST = process.argv.includes('--self-test');
const WRITE_SELF_TEST = process.argv.includes('--write');

const APP = path.join(PROJECT_ROOT, 'web', 'app.js');
const CSS = path.join(PROJECT_ROOT, 'web', 'styles.css');
const MOCK = path.join(PROJECT_ROOT, 'web', 'mock.js');
const FILTER = path.join(PROJECT_ROOT, 'internal', 'search', 'filter.go');
const MODEL = path.join(PROJECT_ROOT, 'internal', 'model', 'product.go');
const HARNESS = path.join(PROJECT_ROOT, 'qa', 'v05', 'tests', 'final-real-v05.mjs');
const BROWSER_SUITE = path.join(PROJECT_ROOT, 'qa', 'v05', 'tests', 'browser-v05-mock.mjs');
const UI_MODULE = path.join(PROJECT_ROOT, 'qa', 'v05', 'lib', 'ui.mjs');
const RUN_ALL = path.join(PROJECT_ROOT, 'qa', 'v05', 'run-all.ps1');

function textOf(file) {
  return readText(file) || '';
}

function sourceCheck(suite, label, file, pattern, detail = '') {
  const text = textOf(file);
  const ok = typeof pattern === 'string' ? text.includes(pattern) : pattern.test(text);
  suite.check(ok, label, detail || relPath(file), { file: relPath(file) });
  return ok;
}

function sourceAbsent(suite, label, file, pattern, detail = '') {
  const text = textOf(file);
  const ok = typeof pattern === 'string' ? !text.includes(pattern) : !pattern.test(text);
  const matches = typeof pattern === 'string' ? (ok ? '' : pattern) : (text.match(pattern) || []).slice(0, 3).join(' / ');
  suite.check(ok, label, ok ? detail || relPath(file) : `found: ${matches}`, { file: relPath(file) });
  return ok;
}

// ---------------------------------------------------------------------------
// 1) Evaluator self-test
// ---------------------------------------------------------------------------
function fixtureSelfTest(suite) {
  for (const [name, fixture] of [
    ['compare', COMPARE_FIXTURE],
    ['buy', BUY_FIXTURE],
  ]) {
    const checks = evaluateCaseContract(clone(fixture));
    const failed = failedChecks(checks);
    suite.check(
      checks.length > 0 && failed.length === 0,
      `fixture: ${name} payload satisfies the v0.5 contract`,
      failed.length ? `${failed.length}/${checks.length}: ${failed.slice(0, 3).map((item) => item.label).join(' | ')}` : `${checks.length} checks`,
      { fixture: name },
    );
    if (failed.length) {
      for (const item of failed.slice(0, 8)) suite.fail(`fixture: ${name} ${item.label}`, String(item.detail || '').slice(0, 200), { fixture: name });
    }
  }

  const compare = evaluateCaseContract(clone(COMPARE_FIXTURE));
  const requiredLabels = ['one summary card', 'regret points', 'original-quote cards', 'complete clause', 'no fill/coverage points', 'no filler cards'];
  for (const needle of requiredLabels) {
    suite.check(
      compare.some((item) => item.label.includes(needle)),
      `fixture: contract still asserts "${needle}"`,
      `${compare.filter((item) => item.label.includes(needle)).length} checks`,
    );
  }

  for (const [name, mutation] of Object.entries(MUTATIONS)) {
    const payload = mutation.apply(clone(COMPARE_FIXTURE));
    const checks = evaluateCaseContract(payload);
    const failed = failedChecks(checks);
    // Match against label + detail: the reason often lives in the detail.
    const labels = failed.map((item) => `${item.label} ${item.detail || ''}`).join(' | ');
    const hit = mutation.expect.some((needle) => labels.includes(needle));
    suite.check(failed.length > 0 && hit, `mutation ${name} is rejected for the intended reason`, failed.length ? labels.slice(0, 240) : 'payload wrongly passed');
  }

  for (const probe of FRAGMENT_PROBES) {
    const issue = fragmentIssue(probe.text);
    suite.check(
      probe.ok ? issue === '' : issue !== '',
      `fragment: ${probe.ok ? 'complete' : 'cut'} clause "${probe.text.slice(0, 18)}"`,
      issue || 'accepted',
    );
  }

  suite.check(fragmentIssue('我们学校软件方向的实习基本靠自己投。') === '', 'fragment: complete clause is accepted');
  suite.check(hasScienceDefinition('计算机科学是一门研究计算的学科。'), 'copy: definition detector fires');
  suite.check(!hasScienceDefinition('学硬件的人后悔动手课和实验时间。'), 'copy: regret copy is not a definition');
  // Regression: "所谓的X" as an attributive is regret prose, not a definition.
  suite.check(
    !hasScienceDefinition('不是单纯觉得累，也不是觉得工资低，而是每天面对代码、需求、Bug、加班和项目的时候，我很难产生所谓的成就感。'),
    'copy: attributive 所谓的 is not a definition',
  );
  suite.check(hasScienceDefinition('所谓的软件工程，就是研究如何构建和维护软件系统。'), 'copy: 所谓 definition gloss still fires');
  suite.check(hasScienceDefinition('软件工程指的是用工程方法开发和维护软件。'), 'copy: subject + 指的是 is still a definition');
  suite.check(!hasScienceDefinition('我指的是软件方向的实习要自己找，不是学校安排的。'), 'copy: personal 我指的是 is not a definition');
  suite.check(hasCareerAdvice('建议你选软件方向，就业岗位更多。'), 'copy: career-advice detector fires');
  suite.check(!hasCareerAdvice('学软件的人后悔课表和加班。'), 'copy: regret copy is not advice');

  const branches = resolveBranches(clone(COMPARE_FIXTURE));
  suite.check(branches.length === 2 && branches.every((branch) => branch.points.length === 2 && branch.cards.length === 2), 'fixture: two branches resolve 2 points + 2 cards each', `${branches.length}`);
  // v0.5 allows one genuine atomic quote sentence to support several regret
  // points on the same option; the compare group must not be empty.
  const oneCard = clone(COMPARE_FIXTURE);
  oneCard.cards = oneCard.cards.filter((card) => card.n !== 4);
  oneCard.branches[1].cards = oneCard.branches[1].cards.filter((card) => card.n !== 4);
  for (const point of oneCard.points.filter((item) => item.branch === '硬件')) {
    point.evidence_ids = ['HW-C1'];
    point.citations = [3];
  }
  for (const point of oneCard.branches[1].points) {
    point.evidence_ids = ['HW-C1'];
    point.citations = [3];
  }
  const oneCardFailed = failedChecks(evaluateCaseContract(oneCard));
  suite.check(
    oneCardFailed.length === 0,
    'fixture: one quote card supporting multiple regret points is accepted',
    oneCardFailed.slice(0, 3).map((item) => item.label).join(' | ') || 'one card / two points',
  );
  const noCards = clone(COMPARE_FIXTURE);
  noCards.cards = noCards.cards.filter((card) => card.branch !== '硬件');
  noCards.branches[1].cards = [];
  const noCardsFailed = failedChecks(evaluateCaseContract(noCards));
  suite.check(
    noCardsFailed.some((item) => item.label.includes('option with regret points has at least one quote card')),
    'fixture: an option with regret points but no quote card is rejected',
    noCardsFailed.slice(0, 3).map((item) => item.label).join(' | '),
  );
  const buyBranches = resolveBranches(clone(BUY_FIXTURE));
  suite.check(buyBranches.length === 1 && buyBranches[0].points.length === 3 && buyBranches[0].cards.length === 3, 'fixture: buy resolves one group with 3 points + 3 cards', JSON.stringify(buyBranches.map((branch) => [branch.points.length, branch.cards.length])));
  suite.check(AI_SLOP.length > 0 && BANNED_UI_WORD === '证据', 'contract: banned word + slop list loaded', `${BANNED_UI_WORD}/${AI_SLOP.length}`);
  suite.check(BUY_CHAT_BRANCH === 'default' && BUY_BRANCH_WIRES.has(BUY_CHAT_BRANCH), 'contract: buy future-self branch token is default', BUY_CHAT_BRANCH);
  suite.check(isBuyMode('buy_or_not') && !isBuyMode('compare'), 'contract: buy_or_not is the buy mode', 'buy_or_not');
}

// ---------------------------------------------------------------------------
// 2) Saved-evidence audit self-test (synthetic results objects, no files)
// ---------------------------------------------------------------------------
function evidenceCase(fixture) {
  const caseResult = clone(fixture);
  caseResult.status = 'complete';
  caseResult.phase = 'diagnostics';
  // The real harness stores branch labels (not the branch objects) in the case
  // JSON, so the audit resolves the flat cards/points exactly like the saved
  // evidence. Keep that shape here.
  caseResult.branches = (fixture.branches || []).map((branch) => (branch && branch.label) ?? '');
  caseResult.new_calls = 0;
  caseResult.screenshots = [];
  return caseResult;
}

function evidenceBase() {
  return {
    suite: 'final-real-v05',
    contract_version: 'v0.5',
    status: 'complete',
    max_new: 12,
    total_new: 4,
    baseline: { values: { zhihu_search: 1, global_search: 0 }, total: 1 },
    ledger_end: { values: { zhihu_search: 5, global_search: 0 }, total: 5 },
    cases: {
      cs_compare: evidenceCase(COMPARE_FIXTURE),
      vacuum_buy: evidenceCase(BUY_FIXTURE),
    },
  };
}

function evidenceFailures(results, options = {}) {
  const items = evaluateEvidence(results, options);
  const failed = items.filter((entry) => entry.status === 'FAIL');
  return { items, counts: evidenceCounts(items), failed, text: failed.map((entry) => `${entry.label} ${entry.detail || ''}`).join(' | ') };
}

function evidenceSelfTest(suite) {
  const clean = evidenceFailures(evidenceBase());
  suite.check(clean.counts.fail === 0 && clean.counts.pending === 0, 'evidence: known-good two-case results object audits clean', JSON.stringify(clean.counts));

  const missing = evaluateEvidence(null);
  suite.check(
    missing.length === 1 && missing[0].status === 'PENDING' && !missing.some((entry) => entry.status === 'PASS'),
    'evidence: absent evidence is PENDING, never PASS',
    `${missing.length} item`,
  );

  const single = evidenceBase();
  delete single.cases.vacuum_buy;
  const singleResult = evidenceFailures(single);
  suite.check(
    singleResult.counts.fail === 0 &&
      singleResult.counts.pending === 1 &&
      singleResult.items.some((entry) => entry.status === 'PENDING' && entry.label.includes('vacuum_buy')),
    'evidence: single-case diagnostic is PENDING for the missing case, not FAIL',
    JSON.stringify(singleResult.counts),
  );

  const failedSingle = evidenceBase();
  delete failedSingle.cases.vacuum_buy;
  failedSingle.status = 'failed';
  const failedSingleResult = evidenceFailures(failedSingle);
  suite.check(failedSingleResult.counts.fail > 0, 'evidence: failed single-case run FAILS, not PENDING', JSON.stringify(failedSingleResult.counts));

  const partial = evidenceFailures(evidenceBase(), { partialPresent: true });
  suite.check(partial.counts.fail > 0 && /partial/.test(partial.text), 'evidence: leftover partial file FAILS', partial.text.slice(0, 160));

  const mutations = [
    ['exit_cost', (results) => { results.cases.cs_compare.exit_cost = { money: '约 3000 元' }; }, 'exit_cost'],
    ['top-level cost', (results) => { results.exit_cost = { money: '约 3000 元' }; }, 'exit_cost'],
    ['dataset', (results) => { results.cases.cs_compare.dataset = { total: 12 }; }, 'no dataset'],
    ['dropped_costs', (results) => { results.cases.cs_compare.verification = { dropped_costs: 2 }; }, 'no dropped_costs'],
    ['cache-hit replay', (results) => { results.cases.cs_compare.search_done = { cache_hit: true }; }, 'cache-hit'],
    [
      'raw FAIL row',
      (results) => {
        results.checks = [{ status: 'FAIL', label: '[synthetic] DOM check', detail: 'synthetic' }];
      },
      'raw run recorded 0 failed checks',
    ],
    ['regret_cost', (results) => { results.cases.cs_compare.points[0].regret_cost = { money: '约 3000 元' }; }, 'regret_cost'],
    [
      'orphan citations',
      (results) => {
        results.cases.cs_compare.points[0].evidence_ids = ['MISSING-CARD'];
        results.cases.cs_compare.points[0].citations = [99];
      },
      'resolves to a real card',
    ],
    [
      'empty cards/points',
      (results) => {
        results.cases.cs_compare.cards = [];
        results.cases.cs_compare.points = [];
        results.cases.cs_compare.branches = [];
      },
      'original-quote cards',
    ],
  ];
  for (const [name, apply, needle] of mutations) {
    const results = evidenceBase();
    apply(results);
    const audit = evidenceFailures(results);
    suite.check(
      audit.counts.fail > 0 && audit.text.includes(needle),
      `evidence mutation ${name} FAILS for the intended reason`,
      audit.text.slice(0, 240),
    );
  }

  const safe = evidenceBase();
  safe.cases.cs_compare.feedback = [
    { actual_exit_cost_cny: 1500, exit_cost_detail: '转卖亏 900，耗材 600', complaint_text: 'synthetic' },
  ];
  safe.cases.cs_compare.community = { regret_ratio: 0.4, avg_exit_cost_cny: 1200 };
  const safeAudit = evidenceFailures(safe);
  suite.check(safeAudit.counts.fail === 0, 'evidence: feedback/community cost fields are not flagged', safeAudit.text.slice(0, 200));
  suite.check(
    findForbiddenResultKeys({ feedback: [{ actual_exit_cost_cny: 1500, exit_cost_detail: 'x' }], community: { regret_ratio: 0.4 } }).cost.length === 0,
    'evidence: forbidden-key scan is exact, not a substring scan',
    'feedback/community allowed',
  );
}

// ---------------------------------------------------------------------------
// 3) Source guards
// ---------------------------------------------------------------------------
function webGuards(suite) {
  sourceCheck(suite, 'web: branch tabs rendered', APP, /branch-tab/, 'compare branch tabs in chat');
  sourceCheck(suite, 'web: one summary card per option', APP, /top-regret-card/, 'top-regret-card');
  sourceCheck(suite, 'web: compare quote group title', APP, /quote-group-title/, 'quote-group-title');
  sourceCheck(suite, 'web: compare group title 选{option}的后悔点', APP, /的后悔点/, 'group title wording');
  sourceCheck(suite, 'web: buy group title 知乎用户的后悔点', APP, '知乎用户的后悔点', 'buy group title');
  sourceCheck(suite, 'web: opening guide text helper', APP, /chatGuideText/, 'chat intro guide');
  sourceCheck(suite, 'web: consumer buy guide copy', APP, '说说你为什么想买它', 'GUIDE_BUY_CONSUMER');
  sourceCheck(suite, 'web: result copy scrubs legacy 证据/cost words', APP, /RESULT_(WORD_FIXES|BANNED_RE)/, 'resultSafeText scrub');
  sourceCheck(suite, 'web: quote card element exists', APP, /card-quote/, 'card-quote element');

  // Quote must be created before the source title inside the card builder.
  const app = textOf(APP);
  const builderStart = Math.max(
    app.indexOf('function buildQuoteCard'),
    app.indexOf('function buildEvidenceCard'),
    app.indexOf('function buildCard'),
  );
  if (builderStart >= 0) {
    const nextFunction = app.indexOf('\nfunction ', builderStart + 10);
    const slice = app.slice(builderStart, nextFunction > 0 ? nextFunction : app.length);
    const quoteAt = slice.indexOf('card-quote');
    const titleAt = slice.indexOf('card-title');
    suite.check(quoteAt >= 0 && titleAt > quoteAt, 'web: quote comes before the source title in the card DOM', `quote@${quoteAt} title@${titleAt}`);
  } else {
    suite.pending('web: card builder found for DOM-order check', 'no buildQuoteCard/buildEvidenceCard builder in app.js — add it to the static guard');
  }

  // v0.5 removed sections / chips (result-page render code, not archive pages).
  sourceAbsent(suite, 'web: no suggestion chips', APP, /suggest-chip/, 'chips removed');
  sourceAbsent(suite, 'web: no cost section (exit-cell)', APP, /exit-cell/, 'cost grid removed');
  sourceAbsent(suite, 'web: no cost section (cost-group)', APP, /cost-group/, 'compare cost groups removed');
  sourceAbsent(suite, 'web: no 反悔亏多少钱 copy', APP, '反悔亏多少钱', 'cost copy removed');
  sourceAbsent(suite, 'web: no dataset feedback strip', APP, /dataset-strip/, 'feedback stats removed');
  sourceAbsent(suite, 'web: no evidence-title anchor', APP, "id: 'evidence-title'", 'anchor renamed');
  sourceAbsent(suite, 'web: no 补充证据 group', APP, '补充证据', 'supplement group removed');
  sourceCheck(suite, 'web: dataset stage is filtered from the result pipeline', APP, /key === 'dataset'/, 'legacy stage accepted but not rendered');
  sourceAbsent(suite, 'web: dataset is not in the result stage order', APP, /STAGE_ORDER\s*=\s*\[[^\]]*['"]dataset['"]/, 'result pipeline starts at zhihu/global');
  // Positive guards: the feedback form and community stats must keep their own
  // cost fields in v0.5 (removing them would be over-scrubbing, not a fix).
  sourceCheck(suite, 'web: feedback form keeps actual_exit_cost_cny', APP, 'actual_exit_cost_cny', 'feedback cost field stays');
  sourceCheck(suite, 'web: feedback form keeps exit_cost_detail', APP, 'exit_cost_detail', 'feedback cost detail stays');
  sourceCheck(suite, 'web: community stats keep regret_ratio', APP, 'regret_ratio', 'community feedback stat stays');
  sourceCheck(suite, 'web: community stats keep avg_exit_cost_cny', APP, 'avg_exit_cost_cny', 'community feedback stat stays');

  // CSS: quote/card elements must not be line-clamped.
  const css = textOf(CSS);
  const rules = css
    .split('}')
    .map((chunk) => {
      const brace = chunk.lastIndexOf('{');
      return brace < 0 ? null : { selector: chunk.slice(0, brace).trim().split('\n').slice(-1)[0], body: chunk.slice(brace + 1) };
    })
    .filter(Boolean);
  const clampedQuoteRules = rules.filter(
    (rule) => /card-quote|regret-card|quote-card|top-regret-text/.test(rule.selector) && /line-clamp/.test(rule.body),
  );
  suite.check(clampedQuoteRules.length === 0, 'styles: quote/card elements are not CSS line-clamped', clampedQuoteRules.map((rule) => rule.selector).join(' | '));
  const clampCount = (css.match(/line-clamp/g) || []).length;
  suite.check(/card-quote/.test(css), 'styles: quote card has its own rule', `${clampCount} line-clamp declarations overall`);
  suite.check(/\.top-regret-card|\.top-regret-text/.test(css), 'styles: top summary card styled', 'top-regret-card');

  // Mock fixture must be updated to the v0.5 branch shape before the browser suite.
  const mock = textOf(MOCK);
  suite.check(/\bbranch\b/.test(mock), 'mock: web/mock.js carries the v0.5 branch field', /\bbranch\b/.test(mock) ? 'ok' : 'update web/mock.js chat branch fixtures for v0.5 or browser-v05-mock.mjs will fail at preflight');
  // Result-payload only: feedback records (actual_exit_cost_cny /
  // exit_cost_detail) and community feedback stats (regret_ratio) stay in v0.5.
  sourceAbsent(suite, 'mock: no result-payload exit_cost/dataset seeds', MOCK, /(SEED_EXIT_COST|SEED_DATASET)/, 'feedback cost fields stay');
  sourceAbsent(suite, 'mock: no bare exit_cost key in search fixtures', MOCK, /(?<![A-Za-z0-9_])exit_cost\s*:/, 'actual_exit_cost_cny / exit_cost_detail stay');
  sourceAbsent(suite, 'mock: no dataset: key in search fixtures', MOCK, /(?<![A-Za-z0-9_])dataset\s*:/, 'legacy stage: dataset and feedback stats stay');
}

function goFiles() {
  const roots = [path.join(PROJECT_ROOT, 'internal'), path.join(PROJECT_ROOT, 'cmd')];
  const out = [];
  for (const root of roots) {
    const stack = [root];
    while (stack.length) {
      const dir = stack.pop();
      let entries = [];
      try {
        entries = fs.readdirSync(dir, { withFileTypes: true });
      } catch {
        continue;
      }
      for (const entry of entries) {
        const full = path.join(dir, entry.name);
        if (entry.isDirectory()) stack.push(full);
        else if (entry.isFile() && entry.name.endsWith('.go')) out.push(full);
      }
    }
  }
  return out;
}

/** Very small Go struct scanner: name + body, brace-balanced. */
function goStructs(text) {
  const out = [];
  const re = /type\s+(\w+)\s+struct\s*\{/g;
  let match;
  while ((match = re.exec(text))) {
    let depth = 1;
    let index = re.lastIndex;
    while (index < text.length && depth > 0) {
      const char = text[index];
      if (char === '{') depth += 1;
      else if (char === '}') depth -= 1;
      index += 1;
    }
    out.push({ name: match[1], body: text.slice(re.lastIndex, index - 1) });
  }
  return out;
}

function goGuards(suite) {
  const files = goFiles();
  suite.check(files.length > 0, 'go: sources found for static audit', `${files.length} files`);
  const withFile = files.map((file) => ({ file, name: relPath(file), text: textOf(file) }));
  const combined = withFile.map((entry) => `${entry.name}\n${entry.text}`).join('\n');
  const structs = [];
  for (const entry of withFile) {
    for (const struct of goStructs(entry.text)) structs.push({ ...struct, file: entry.name });
  }
  const names = (list) => list.map((struct) => `${struct.name}(${struct.file})`).join(',') || `${list.length}`;

  // v0.5: the future-self chat is per branch — the branch must ride the wire.
  const simulateRequests = structs.filter((struct) => /json:"message"/.test(struct.body) && /json:"round"/.test(struct.body));
  if (simulateRequests.length) {
    const missing = simulateRequests.filter((struct) => !/json:"branch"/.test(struct.body));
    suite.check(missing.length === 0, 'go: simulate request carries `branch`', missing.length ? names(missing) : `${simulateRequests.length} structs`);
  } else {
    suite.pending('go: simulate request struct found', 'no struct with json:"message"+json:"round" — update this guard');
  }
  const simulateReplies = structs.filter((struct) => /json:"reply(,|")/.test(struct.body) && /json:"citations(,|")/.test(struct.body));
  if (simulateReplies.length) {
    const missing = simulateReplies.filter((struct) => !/json:"branch(,|")/.test(struct.body));
    suite.check(missing.length === 0, 'go: simulate reply/meta carry `branch`', missing.length ? names(missing) : `${simulateReplies.length} structs`);
  } else {
    suite.pending('go: simulate reply struct found', 'no struct with json:"reply"+json:"citations" — update this guard');
  }

  // Payload items must name their option so the two compare groups can be built.
  const cardStructs = structs.filter((struct) => /model\//.test(struct.file) && /json:"evidence_id(,|")/.test(struct.body) && /json:"quote(,|")/.test(struct.body));
  if (cardStructs.length) {
    const missing = cardStructs.filter((struct) => !/json:"option(,|")/.test(struct.body) && !/json:"branch(,|")/.test(struct.body));
    suite.check(missing.length === 0, 'go: card struct names its option (or branch)', missing.length ? names(missing) : `${cardStructs.length} structs`);
  } else {
    suite.pending('go: card struct found (`evidence_id`)', 'no struct with json:"evidence_id"+"quote" — payload shape changed; update this guard');
  }
  const pointStructs = structs.filter((struct) => /model\//.test(struct.file) && /json:"detail(,|")/.test(struct.body) && /json:"citations(,|")/.test(struct.body));
  if (pointStructs.length) {
    const missing = pointStructs.filter((struct) => !/json:"option(,|")/.test(struct.body) && !/json:"branch(,|")/.test(struct.body));
    suite.check(missing.length === 0, 'go: regret-point struct names its option (or branch)', missing.length ? names(missing) : `${pointStructs.length} structs`);
  } else {
    suite.pending('go: regret-point struct found (`citations`)', 'no struct with json:"detail"+"citations" — update this guard');
  }

  // v0.5 removals: only the RESULT payload must stop serializing the cost board
  // and the feedback dataset strip. Feedback/community cost fields and the
  // engine's internal LLM selection payload legitimately keep their own tags.
  suite.check(!/fillMissingPoints/.test(combined), 'go: no fillMissingPoints hard-fitting', /fillMissingPoints/.test(combined) ? 'still present' : 'absent');
  const fieldTag = (body, field) => {
    const match = new RegExp(`\\b${field}\\s+[^\\s\`]+\\s+\`json:"([^"]*)"\``).exec(body);
    return match ? match[1] : null;
  };
  const searchStructs = structs.filter((struct) => /json:"cards(,|")/.test(struct.body));
  if (searchStructs.length) {
    const withDataset = searchStructs.filter((struct) => /json:"dataset(,|")/.test(struct.body));
    suite.check(withDataset.length === 0, 'go: search payload struct has no `dataset` feedback stats', withDataset.length ? names(withDataset) : `${searchStructs.length} structs`);
    const withCost = searchStructs.filter((struct) => /json:"exit_cost(,|")/.test(struct.body));
    suite.check(withCost.length === 0, 'go: search payload struct has no `exit_cost`', withCost.length ? names(withCost) : `${searchStructs.length} structs`);
    const keptField = searchStructs.filter((struct) =>
      ['ExitCost', 'Dataset'].some((field) => {
        const tag = fieldTag(struct.body, field);
        return tag !== null && tag !== '-';
      }),
    );
    suite.check(keptField.length === 0, 'go: SearchResult keeps ExitCost/Dataset only as json:"-"', keptField.length ? names(keptField) : `${searchStructs.length} structs`);
  } else {
    suite.pending('go: search payload struct found (`cards`)', 'no struct with json:"cards" — update this guard');
  }
  const optionRegretStructs = structs.filter((struct) => /json:"regret_points(,|")/.test(struct.body) && /json:"option(,|")/.test(struct.body));
  if (optionRegretStructs.length) {
    const emitting = optionRegretStructs.filter((struct) => {
      const tag = fieldTag(struct.body, 'RegretCost');
      return tag !== null && tag !== '-';
    });
    suite.check(emitting.length === 0, 'go: OptionRegret keeps RegretCost only as json:"-"', emitting.length ? names(emitting) : `${optionRegretStructs.length} structs`);
  } else {
    suite.pending('go: OptionRegret struct found', 'no struct with json:"regret_points"+"option" — update this guard');
  }
  const feedbackStructs = structs.filter((struct) => /json:"complaint_text(,|")/.test(struct.body));
  if (feedbackStructs.length) {
    const missing = feedbackStructs.filter((struct) => !/json:"actual_exit_cost_cny(,|")/.test(struct.body) || !/json:"exit_cost_detail(,|")/.test(struct.body));
    suite.check(missing.length === 0, 'go: feedback cost fields remain (actual_exit_cost_cny / exit_cost_detail)', missing.length ? names(missing) : `${feedbackStructs.length} structs`);
  } else {
    suite.pending('go: Feedback struct found', 'no struct with json:"complaint_text" — update this guard');
  }
  const verificationStruct = structs.find((struct) => struct.name === 'VerificationStats');
  if (verificationStruct) {
    const droppedTag = fieldTag(verificationStruct.body, 'DroppedCosts');
    suite.check(droppedTag === '-', 'go: VerificationStats keeps DroppedCosts only as json:"-"', droppedTag === null ? 'field missing' : droppedTag);
  } else {
    suite.pending('go: VerificationStats struct found', 'no type VerificationStats — update this guard');
  }
  suite.check(!/json:"dropped_costs"/.test(combined), 'go: no dropped_costs JSON tag in the result payload', /json:"dropped_costs"/.test(combined) ? 'still present' : 'absent');
  const feedbackStats = structs.find((struct) => struct.name === 'FeedbackStats');
  if (feedbackStats) {
    const ratioTag = fieldTag(feedbackStats.body, 'RegretRatio');
    const avgTag = fieldTag(feedbackStats.body, 'AvgExitCostCNY');
    suite.check(
      ratioTag === 'regret_ratio' && avgTag === 'avg_exit_cost_cny',
      'go: community FeedbackStats keeps regret_ratio / avg_exit_cost_cny',
      `${ratioTag}/${avgTag}`,
    );
  } else {
    suite.pending('go: FeedbackStats struct found', 'no type FeedbackStats — update this guard');
  }

  const filter = textOf(FILTER);
  suite.check(/maxSentenceRunes\s*=\s*500/.test(filter), 'go: maxSentenceRunes = 500 (whole sentences, not 20-68 rune windows)', /maxSentenceRunes\s*=\s*\d+/.exec(filter)?.[0] || 'not found');
  suite.check(/maxSentenceRunes\s*=\s*500/.test(combined) && !/maxSentenceRunes\s*=\s*68/.test(combined), 'go: old 68-rune window constant is gone', /maxSentenceRunes\s*=\s*68/.test(combined) ? 'still 68' : 'ok');
}

function harnessGuards(suite) {
  sourceCheck(suite, 'harness: refuses without QA_ALLOW_BILLABLE=1', HARNESS, /QA_ALLOW_BILLABLE !== '1'/, 'billable gate');
  sourceCheck(suite, 'harness: new-call cap defaults to 12', HARNESS, /QA_MAX_NEW \|\| 12/, 'QA_MAX_NEW');
  sourceCheck(suite, 'harness: uses the shared v0.5 contract evaluator', HARNESS, /evaluateCaseContract/, 'single evaluator');
  sourceCheck(suite, 'harness: atomic result persistence', HARNESS, /atomicWriteJson/, 'atomic writes');
  sourceCheck(suite, 'harness: partial result file on failure', HARNESS, /results-final-real-v05-partial\.json/, 'partial contract');
  sourceCheck(suite, 'harness: per-phase progress file', HARNESS, /results-final-real-v05-progress\.json/, 'progress contract');
  sourceCheck(suite, 'harness: compare case text', HARNESS, '我想学计算机，不知道是做软件还是做硬件？', 'real case 1');
  sourceCheck(suite, 'harness: shares the DOM contract with the mock suite', HARNESS, /checkResultLayout/, 'lib/ui.mjs shared checks');
  sourceCheck(suite, 'browser: uses the shared DOM contract', BROWSER_SUITE, /checkResultLayout/, 'lib/ui.mjs shared checks');
  sourceCheck(suite, 'browser: branch switch isolation covered', UI_MODULE, /branch tab/i, 'branch tabs + isolation');
  sourceCheck(suite, 'browser: no-chips assertion covered', UI_MODULE, /suggest-chip/, 'chips absent');
  sourceCheck(suite, 'browser: quote DOM equality covered', UI_MODULE, /rendered quote equals the sourced quote/, 'quote text check');
  sourceCheck(suite, 'browser: simulate branch wire covered', UI_MODULE, /simulate body branch/, 'branch wire check');
  sourceCheck(suite, 'browser: per-branch reload isolation covered', UI_MODULE, /reload keeps the active branch history/, 'reload history');
  sourceCheck(suite, 'browser: reload isolation between branches covered', UI_MODULE, /branch isolated/, 'cross-branch reload check');
  sourceCheck(suite, 'browser: chat chips absent after reload', UI_MODULE, /reload keeps suggestion chips absent/, 'chat chips');
  sourceCheck(suite, 'harness: 400px result checks the shared helper', HARNESS, /checkResult400/, 'lib/ui.mjs 400px checks');
  sourceCheck(suite, 'harness: captures the 400px screenshot', HARNESS, "shot('result-400')", 'result-400.png');
  sourceCheck(suite, 'browser: captures the 400px screenshot', BROWSER_SUITE, /-400\.png/, 'mock result-400.png');
  const uiText = textOf(UI_MODULE);
  const stateAt = uiText.indexOf('await waitForSearchDone(page, timeoutMs)');
  const domAt = uiText.indexOf("document.getElementById('top-regret-title')");
  suite.check(
    stateAt >= 0 && domAt > stateAt,
    'harness: result readiness is state-first (search.status done before DOM)',
    `state@${stateAt} dom@${domAt}`,
  );
  suite.check(
    !/waitForFunction/.test(textOf(HARNESS)) && /waitForResult\(page\)/.test(textOf(HARNESS)),
    'harness: no duplicate DOM-only result wait',
    /waitForFunction/.test(textOf(HARNESS)) ? 'waitForFunction still in final-real-v05.mjs' : 'shared helper only',
  );
  sourceCheck(suite, 'runner: zero-billable only', RUN_ALL, /QA_ZERO_BILLABLE/, 'zero-billable env');
  const runAll = textOf(RUN_ALL);
  suite.check(!/node[^\n]*final-real/.test(runAll), 'runner: never invokes the billable real harness', /node[^\n]*final-real/.test(runAll) ? 'found final-real invocation' : 'ok');
  const stepScripts = [...runAll.matchAll(/script\s*=\s*'([^']+)'/g)].map((match) => match[1]);
  suite.check(
    stepScripts.length >= 2 && stepScripts.every((script) => /qa\\v05\\tests\\(static-contract|selftest-dom|browser-v05-mock)\.mjs$/.test(script)),
    'runner: step list is the three zero-billable suites',
    stepScripts.join(', '),
  );
  suite.check(stepScripts.every((script) => !/final-real/.test(script)), 'runner: no step script is the billable harness', `${stepScripts.length} steps`);
}

// ---------------------------------------------------------------------------
// 3) Saved-evidence audit
// ---------------------------------------------------------------------------
function evidenceAudit(suite) {
  const names = fs.existsSync(EVIDENCE_DIR)
    ? fs.readdirSync(EVIDENCE_DIR).filter((name) => /^results-final-real-v05.*\.json$/.test(name) && !name.includes('progress')).sort()
    : [];
  const currentName = 'results-final-real-v05.json';
  const partialName = 'results-final-real-v05-partial.json';
  if (!names.length) {
    const [missing] = evaluateEvidence(null, { file: currentName });
    suite.pending(missing.label, missing.detail, { evidence: 'absent' });
    suite.meta.evidence_status = 'absent';
    return;
  }
  const current = names.includes(currentName) ? currentName : names[names.length - 1];
  const results = readJson(path.join(EVIDENCE_DIR, current));
  if (!results) {
    suite.fail(`evidence: ${current} parses`, 'invalid JSON', { evidence: true, file: current });
    return;
  }
  const partialPresent = fs.existsSync(path.join(EVIDENCE_DIR, partialName));
  const items = evaluateEvidence(results, { file: current, partialPresent });
  for (const entry of items) {
    const extra = { evidence: true, file: current };
    if (entry.status === 'PASS') suite.pass(entry.label, entry.detail, extra);
    else if (entry.status === 'PENDING') suite.pending(entry.label, entry.detail, extra);
    else suite.fail(entry.label, entry.detail, extra);
  }
  suite.meta.evidence_status = String(results.status || 'unknown');
  suite.meta.evidence_file = current;
  suite.meta.evidence_counts = evidenceCounts(items);
}

// ---------------------------------------------------------------------------
// 4) Persistence self-test
// ---------------------------------------------------------------------------
function persistenceSelfTest(suite) {
  const dir = path.join(EVIDENCE_DIR, 'selftest');
  const partial = path.join(dir, 'partial-selftest.json');
  const synthetic = {
    suite: 'selftest',
    contract_version: 'v0.5',
    run_id: 'selftest',
    status: 'failed',
    started_at: new Date().toISOString(),
    cases: {
      compare: {
        status: 'failed',
        phase: 'chat',
        error: { phase: 'chat', message: 'synthetic browser failure' },
        checks: [
          { status: 'PASS', label: 'before crash' },
          { status: 'PENDING', label: 'needs a later run' },
          { status: 'FAIL', label: 'after crash', detail: 'synthetic' },
        ],
      },
    },
    checks: [
      { status: 'PASS', label: 'before crash' },
      { status: 'PENDING', label: 'needs a later run' },
      { status: 'FAIL', label: 'after crash', detail: 'synthetic' },
    ],
  };
  try {
    atomicWriteJson(partial, synthetic);
    const loaded = readJson(partial);
    suite.check(Boolean(loaded), 'persist: partial result file is valid JSON', relPath(partial));
    suite.check(loaded?.status === 'failed' && loaded?.cases?.compare?.error?.phase === 'chat', 'persist: failure phase and error are retained');
    suite.check(loaded?.cases?.compare?.checks?.length === 3, 'persist: checks collected before the crash are retained', `${loaded?.cases?.compare?.checks?.length}`);
    const counts = computeCounts(loaded.checks);
    suite.check(counts.fail === 1, 'persist: counts include the terminal failure', JSON.stringify(counts));
    suite.check(counts.pending === 1 && counts.pass === 1, 'persist: PENDING is counted separately, never as a pass', JSON.stringify(counts));
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }

  suite.check(quotaDateKey('2026-12-05T14:40:19Z') === '2026-12-05', 'ledger: quota day comes from server UTC time', quotaDateKey('2026-12-05T14:40:19Z'));
  const delta = ledgerDelta({ values: { a: 2, b: 1 } }, { values: { a: 5, b: 1 } });
  suite.check(delta.total === 3 && delta.delta.a === 3 && delta.delta.b === 0, 'ledger: per-channel delta math', JSON.stringify(delta));

  // Extra fields must never overwrite the check status (the saved-evidence
  // status check used to pass `{status:'complete'}` and be counted as a FAIL).
  const probe = new Suite('status-collision-selftest');
  probe.check(true, 'extra status field cannot override PASS', 'detail', { status: 'complete' });
  suite.check(
    probe.counts.pass === 1 && probe.counts.fail === 0 && probe.items[0].status === 'PASS',
    'persist: extra fields cannot overwrite PASS/FAIL/PENDING status',
    JSON.stringify(probe.counts),
  );

  // Metrics projection must read the v0.5 grouping key (`option`) and the
  // rendered top summary cards, not only `branch`/`option_summaries`.
  const projection = summarizeCase({
    status: 'complete',
    plan: { decision_mode: 'compare' },
    cards: [
      { n: 1, option: '软件', quote: '软件这边课表排得很满。' },
      { n: 2, branch: '软件', quote: '实习要自己找。' },
      { n: 3, option: '硬件', quote: '实验课占满周末。' },
    ],
    points: [{ option: '软件' }, { branch: '硬件' }],
    top_summary_cards: [{ label: '软件', text: 'x' }, { label: '硬件', text: 'y' }],
    option_summaries: [],
  });
  suite.check(
    projection.card_branches['软件'] === 2 && projection.card_branches['硬件'] === 1,
    'metrics: card_branches counts branch/option grouping',
    JSON.stringify(projection.card_branches),
  );
  suite.check(
    projection.points_by_branch['软件'] === 1 && projection.points_by_branch['硬件'] === 1,
    'metrics: points_by_branch counts branch/option grouping',
    JSON.stringify(projection.points_by_branch),
  );
  suite.check(projection.summary_cards === 2, 'metrics: summary_cards counts rendered top cards', String(projection.summary_cards));
}

async function main() {
  const suite = new Suite('static-contract-v05', {
    mode: SELF_TEST ? 'selftest' : 'zero-billable',
    billable_calls: 0,
    note: SELF_TEST
      ? 'Harness self-test only: evaluator fixtures, fragment probes, persistence. No source guards, no evidence, no backend.'
      : 'Source guards + saved-evidence audit + evaluator/persistence self-tests. No API or browser.',
  });
  try {
    fixtureSelfTest(suite);
    evidenceSelfTest(suite);
    persistenceSelfTest(suite);
    if (!SELF_TEST) {
      webGuards(suite);
      goGuards(suite);
      harnessGuards(suite);
      evidenceAudit(suite);
    }
  } catch (error) {
    suite.fail('static: harness completed', String(error.message || error));
  }
  if (SELF_TEST) {
    console.log(`\nSELFTEST static-contract-v05: ${suite.counts.pass} passed, ${suite.counts.fail} failed, ${suite.counts.pending} pending`);
    if (WRITE_SELF_TEST) suite.write('results-static-selftest-v05.json');
    if (suite.failed) process.exitCode = 1;
    return;
  }
  suite.write('results-static-contract-v05.json');
  if (suite.failed) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error);
  process.exit(2);
});

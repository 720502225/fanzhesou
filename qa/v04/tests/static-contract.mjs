// Zero-billable v0.4 static + evidence contract gate.
//
// 1) source-level contract: 10-round guard, 6 cost columns, reader/fragment,
//    partial-result persistence, no "avoided required" rule;
// 2) saved-evidence audit with the same evaluator the real harness uses;
// 3) pure persistence/quota-date self-tests (no browser, no API).

import fs from 'node:fs';
import path from 'node:path';
import { Suite, PROJECT_ROOT, EVIDENCE_DIR, readText, readJson, relPath } from '../lib/common.mjs';
import { evaluateResultsFile, cardReviewIssue, REVIEW_TITLE } from '../lib/contract.mjs';
import { atomicWriteJson, computeCounts, ledgerDelta, quotaDateKey } from '../lib/result-store.mjs';

const HARNESS = path.join(PROJECT_ROOT, 'qa', 'v04', 'tests', 'final-real-v04.mjs');
const APP = path.join(PROJECT_ROOT, 'web', 'app.js');
const HANDLERS = path.join(PROJECT_ROOT, 'cmd', 'server', 'handlers_search.go');
const SIMULATE = path.join(PROJECT_ROOT, 'internal', 'engine', 'simulate.go');
const PLANNER = path.join(PROJECT_ROOT, 'internal', 'engine', 'planner.go');
const VERIFIER = path.join(PROJECT_ROOT, 'internal', 'engine', 'verifier.go');
const SEARCH_V04 = path.join(PROJECT_ROOT, 'internal', 'engine', 'search_v04.go');
const GENERATOR = path.join(PROJECT_ROOT, 'internal', 'engine', 'generator.go');
const FILTER = path.join(PROJECT_ROOT, 'internal', 'search', 'filter.go');

function sourceCheck(suite, label, file, pattern, detail = '') {
  const text = readText(file) || '';
  const match = typeof pattern === 'string' ? text.includes(pattern) : pattern.test(text);
  suite.check(match, label, detail || relPath(file), { file: relPath(file) });
}

function persistenceSelfTest(suite) {
  const dir = path.join(EVIDENCE_DIR, 'selftest');
  const partial = path.join(dir, 'partial-selftest.json');
  const synthetic = {
    suite: 'selftest',
    run_id: 'selftest',
    status: 'failed',
    started_at: new Date().toISOString(),
    baseline: { values: { zhihu_search: 1 }, total: 1, available: true },
    ledger_end: { values: { zhihu_search: 2 }, total: 2, available: true },
    total_new: 1,
    cases: {
      case_a: {
        status: 'failed',
        phase: 'chat',
        error: { phase: 'chat', message: 'synthetic browser failure' },
        checks: [
          { status: 'PASS', label: 'before crash', detail: '' },
          { status: 'FAIL', label: 'after crash', detail: 'synthetic' },
        ],
      },
    },
    checks: [
      { status: 'PASS', label: 'before crash', detail: '' },
      { status: 'FAIL', label: 'after crash', detail: 'synthetic' },
    ],
  };
  atomicWriteJson(partial, synthetic);
  const loaded = readJson(partial);
  suite.check(Boolean(loaded), 'persist: partial result file is valid JSON', relPath(partial));
  suite.check(loaded?.status === 'failed' && loaded?.cases?.case_a?.error?.phase === 'chat', 'persist: failure phase and error are retained');
  suite.check(loaded?.cases?.case_a?.checks?.length === 2, 'persist: checks collected before the crash are retained', `${loaded?.cases?.case_a?.checks?.length}`);
  suite.check(computeCounts(loaded.checks).fail === 1, 'persist: counts include the terminal failure', JSON.stringify(computeCounts(loaded.checks)));
  fs.rmSync(dir, { recursive: true, force: true });

  suite.check(quotaDateKey('2026-12-05T14:40:19Z') === '2026-12-05', 'ledger: quota day comes from server UTC time', quotaDateKey('2026-12-05T14:40:19Z'));
  const delta = ledgerDelta({ values: { a: 2, b: 1 } }, { values: { a: 5, b: 1 } });
  suite.check(delta.total === 3 && delta.delta.a === 3 && delta.delta.b === 0, 'ledger: per-channel delta math', JSON.stringify(delta));
}

function evidenceAudit(suite) {
  const files = fs.existsSync(EVIDENCE_DIR)
    ? fs.readdirSync(EVIDENCE_DIR).filter((name) => /^results-final-real-v04.*\.json$/.test(name) && !name.includes('progress')).sort()
    : [];
  suite.check(files.length > 0, 'evidence: v0.4 real result files present', files.join(', '));
  const currentName = 'results-final-real-v04.json';
  const current = files.find((name) => name === currentName);
  suite.check(Boolean(current), 'evidence: current run file present', currentName);
  // Archived runs are kept for the audit trail but never used for signature.
  for (const name of files.filter((item) => item !== currentName)) {
    const archived = readJson(path.join(EVIDENCE_DIR, name));
    const archivedChecks = archived ? evaluateResultsFile(archived) : [];
    const archivedFailed = archivedChecks.filter((item) => !item.ok).length;
    suite.pass(
      `evidence: ${name} archived (informational)`,
      archived ? `${archivedChecks.length} checks, ${archivedFailed} stale-contract issues` : 'invalid JSON',
      { file: name, archived: true },
    );
  }
  if (!current) return;
  const results = readJson(path.join(EVIDENCE_DIR, current));
  if (!results) {
    suite.fail(`evidence: ${current} parses`, 'invalid JSON');
    return;
  }
  const checks = evaluateResultsFile(results);
  const failed = checks.filter((item) => !item.ok);
  const caseKeys = Object.keys(results.cases || {});
  suite.check(
    failed.length === 0,
    `evidence: ${current} satisfies the v0.4 contract`,
    failed.length
      ? `${failed.length}/${checks.length} failed: ${failed.slice(0, 3).map((item) => item.label).join(' | ')}`
      : `${checks.length} checks, cases=${caseKeys.join(',')}`,
    { file: current, failed: failed.map((item) => item.label), cases: caseKeys },
  );
  for (const item of failed.slice(0, 6)) {
    suite.fail(`evidence: ${current} ${item.label}`, String(item.detail || '').slice(0, 220), { file: current, evidence: true });
  }
}

function sourceSuite(suite) {
  sourceCheck(suite, 'web: MAX_ROUNDS is 10', APP, /const MAX_ROUNDS = 10;/);
  sourceCheck(suite, 'server: maxSimulationRounds is 10', HANDLERS, /maxSimulationRounds = 10/);
  sourceCheck(suite, 'server: maxAgentRounds is 10', SIMULATE, /maxAgentRounds = 10/);
  sourceCheck(suite, 'ui: 10-round label', APP, /最多 \$\{MAX_ROUNDS\} 轮/);
  sourceCheck(suite, 'ui: cost grid renders three columns', APP, /反悔亏多少钱[\s\S]{0,400}白搭多少时间[\s\S]{0,400}得多折腾啥/);
  sourceCheck(suite, 'ui: compare cost groups', APP, /cost-group-title/);
  sourceCheck(suite, 'ui: evidence groups', APP, /evidence-group-title/);
  sourceCheck(suite, 'ui: risk badges hit/avoided/uncertain', APP, /risk-badge-hit[\s\S]{0,300}risk-badge-avoided[\s\S]{0,300}risk-badge-uncertain/);
  sourceCheck(suite, 'ui: avoided fold', APP, /avoided-fold/);
  sourceCheck(suite, 'ui: text fragment 10-24 native clause', APP, /length >= 10[\s\S]{0,200}length > 24/);
  sourceCheck(suite, 'ui: 400 reader sheet class', APP, /is-sheet-open/);
  sourceCheck(suite, 'engine: compare max cards 8 / buy 6', PLANNER, /return 8[\s\S]{0,80}return 6/);
  sourceCheck(suite, 'engine: missing-option fill exists', SEARCH_V04, /fillMissingPoints/);
  sourceCheck(suite, 'engine: gap is capped to one round', GENERATOR, /if len\(out\) == 2/);
  sourceCheck(suite, 'engine: gap queries allocate one per deficient option', VERIFIER, /deficient := make\(\[\]PlanOption/);
  sourceCheck(suite, 'engine: gap prioritizes a zero-point option', VERIFIER, /count == 0/);
  sourceCheck(suite, 'engine: planner queries interleave options', PLANNER, /maxQueries/);
  sourceCheck(suite, 'engine: review/ad classifier exists', FILTER, /func IsReviewOrAd/);
  sourceCheck(suite, 'engine: conservative title-only guide markers', FILTER, /reviewTitlePhrases/);
  sourceCheck(suite, 'harness: partial result persistence', HARNESS, /results-final-real-v04-partial\.json/);
  sourceCheck(suite, 'harness: atomic persistence helper', HARNESS, /atomicWriteJson/);
  sourceCheck(suite, 'harness: failed phase + error retained', HARNESS, /result\.error = \{[\s\S]{0,120}phase: result\.phase/);
  sourceCheck(suite, 'harness: results JSON carries health', HARNESS, /health: healthInfo/);
  sourceCheck(suite, 'harness: per-phase progress file', HARNESS, /results-final-real-v04-progress\.json/);
  sourceCheck(suite, 'harness: uses shared v0.4 contract evaluator', HARNESS, /evaluateCaseContract/);
  sourceCheck(suite, 'harness: avoided fold is optional', HARNESS, /if \(avoidedCount === 0\)[\s\S]{0,160}no avoided fold/);
  sourceCheck(suite, 'harness: six cost columns checked', HARNESS, /six cost columns total/);
  sourceCheck(suite, 'harness: 400 step returns to search first', HARNESS, /backLink\.click\(\)[\s\S]{0,200}evidence-card/);
  sourceCheck(suite, 'harness: dynamic chips compared across rounds', HARNESS, /chips change with context/);
  sourceCheck(suite, 'harness: review-title guard used by evidence evaluator', path.join(PROJECT_ROOT, 'qa', 'v04', 'lib', 'contract.mjs'), /REVIEW_TITLE/);
  suite.check(REVIEW_TITLE.test('2026年10月显卡选购推荐 - 知乎'), 'contract: guide title is flagged', '2026年10月显卡选购推荐');
  suite.check(REVIEW_TITLE.test('26年3月,什么显卡值得买?(含天梯图) - 知乎'), 'contract: 天梯图 guide is flagged', '含天梯图');
  suite.check(!REVIEW_TITLE.test('AMD显卡7800XT掉驱动记录 - 知乎'), 'contract: genuine regret title is not flagged');
  suite.check(!REVIEW_TITLE.test('深度体验后我后悔了：A卡换N卡三个月 - 知乎'), 'contract: genuine "深度体验后后悔" title is not flagged');
  suite.check(!REVIEW_TITLE.test('我的选卡经历和踩过的坑 - 知乎'), 'contract: genuine "选卡经历" title is not flagged');
  const commentCard = {
    n: 1,
    source_kind: 'zhihu_comment',
    title: '2026年10月显卡选购推荐 - 知乎',
    quote: '基站清洗盘两个月没刷，打开的时候已经发霉了。',
    content_text: '基站清洗盘两个月没刷，打开的时候已经发霉了。\n卡扣里全是灰泥。',
  };
  suite.check(cardReviewIssue(commentCard) === '', 'contract: comment card may keep the guide title if its quote is rescued', cardReviewIssue(commentCard));
  suite.check(cardReviewIssue({ ...commentCard, content_text: '正文与评论无关' }) !== '', 'contract: comment card quote must come from rescued comments');
  suite.check(cardReviewIssue({ ...commentCard, source_kind: 'zhihu_argument' }) !== '', 'contract: argument card with guide title still fails');
}

async function main() {
  const suite = new Suite('static-contract-v04', {
    mode: 'zero-billable',
    billable_calls: 0,
    note: 'Source contract + saved-evidence audit + persistence self-test. No API or browser.',
  });
  try {
    sourceSuite(suite);
    persistenceSelfTest(suite);
    evidenceAudit(suite);
  } catch (error) {
    suite.fail('static: harness completed', String(error.message || error));
  }
  suite.write('results-static-contract-v04.json');
  if (suite.failed) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error);
  process.exit(2);
});

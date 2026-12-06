// Saved-evidence audit for the v0.5 zero-billable gate.
//
// The authorized real harness writes one canonical JSON file; this module
// re-checks it with the same payload evaluator the live run used. It never runs
// a backend, never touches the network and never writes files.
//
// Honest status rules:
//   * no evidence file at all                         -> PENDING (never PASS);
//   * a complete single-case diagnostic run (--case=) -> PENDING for the
//     missing case, but every contract violation in the recorded case FAILS;
//   * a full two-case run                             -> both cases required;
//   * a failed/partial/truncated run                   -> FAIL.
//
// PENDING is never a pass: run-all keeps printing the pending count and the
// README only claims a full acceptance signature once both cases are audited.

import { evaluateCaseContract, failedChecks, findForbiddenResultKeys } from './contract.mjs';

export const EVIDENCE_CURRENT_FILE = 'results-final-real-v05.json';
export const EVIDENCE_PARTIAL_FILE = 'results-final-real-v05-partial.json';
export const EVIDENCE_PROGRESS_FILE = 'results-final-real-v05-progress.json';
export const EVIDENCE_SUITE = 'final-real-v05';
export const EXPECTED_CASE_KEYS = ['cs_compare', 'vacuum_buy'];
export const EVIDENCE_MAX_NEW = 12;

const RUN_HINT =
  "$env:QA_ALLOW_BILLABLE='1'; $env:QA_MAX_NEW='12'; node qa/v05/tests/final-real-v05.mjs";

function item(status, label, detail = null) {
  return { status, label, detail: detail === undefined || detail === null ? null : detail };
}

function pass(label, detail) {
  return item('PASS', label, detail);
}

function fail(label, detail) {
  return item('FAIL', label, detail);
}

function pending(label, detail) {
  return item('PENDING', label, detail);
}

function check(ok, label, detail) {
  return ok ? pass(label, detail) : fail(label, detail);
}

function withFile(items, file) {
  return items.map((entry) => ({ ...entry, evidence: true, file }));
}

function forbiddenPaths(found, kind) {
  return (found && found[kind]) || [];
}

/**
 * Audit one saved results object.
 *
 * `results === null/undefined` means "no saved evidence" → exactly one PENDING.
 * `options.partialPresent` is the caller's filesystem fact (a leftover
 * `results-final-real-v05-partial.json` must fail the audit).
 */
export function evaluateEvidence(results, options = {}) {
  const file = options.file || EVIDENCE_CURRENT_FILE;
  const partialPresent = Boolean(options.partialPresent);

  if (results === undefined || results === null) {
    return [
      pending(
        'evidence: saved v0.5 real-run evidence not present yet',
        `run: ${RUN_HINT} — this audit then re-checks ${EVIDENCE_CURRENT_FILE} with the same evaluator`,
      ),
    ];
  }
  if (typeof results !== 'object' || Array.isArray(results)) {
    return [fail(`evidence: ${file} is a JSON object`, Array.isArray(results) ? 'array' : typeof results)];
  }

  const items = [];
  const status = String(results.status || 'unknown');
  items.push(check(status === 'complete', `evidence: ${file} status is complete`, status));
  items.push(
    check(
      results.suite === EVIDENCE_SUITE,
      `evidence: ${file} is the ${EVIDENCE_SUITE} suite`,
      results.suite || '(missing)',
    ),
  );
  items.push(
    check(
      !partialPresent,
      'evidence: no partial result left behind',
      partialPresent ? `${EVIDENCE_PARTIAL_FILE} exists` : 'none',
    ),
  );

  const casesObject =
    results.cases && typeof results.cases === 'object' && !Array.isArray(results.cases) ? results.cases : {};
  const caseKeys = Object.keys(casesObject);
  if (!caseKeys.length) {
    items.push(fail('evidence: at least one v0.5 case recorded', 'results.cases is empty — this is not acceptance evidence'));
  } else {
    const missing = EXPECTED_CASE_KEYS.filter((key) => !caseKeys.includes(key));
    if (!missing.length) {
      items.push(pass('evidence: both v0.5 cases ran (cs_compare + vacuum_buy)', caseKeys.join(',')));
    } else if (status === 'complete' && caseKeys.length === 1 && EXPECTED_CASE_KEYS.includes(caseKeys[0])) {
      // A `--case=...` diagnostic is a complete single-case run. It is still
      // not acceptance evidence, so the missing case is PENDING, never PASS.
      items.push(
        pending(
          `evidence: full two-case run not present yet (missing ${missing.join(', ')})`,
          `found ${caseKeys[0]} only — a single-case diagnostic; the final evidence must contain both ${EXPECTED_CASE_KEYS.join(' + ')}. Run: ${RUN_HINT}`,
        ),
      );
    } else {
      items.push(
        fail(
          'evidence: both v0.5 cases ran (cs_compare + vacuum_buy)',
          `found ${caseKeys.join(',') || '(none)'}; missing ${missing.join(', ')}`,
        ),
      );
    }
  }

  const contractVersion = String(results.contract_version || '');
  items.push(check(contractVersion === 'v0.5', 'evidence: run declares contract_version v0.5', contractVersion || '(missing)'));

  // Acceptance evidence must come from a fresh search, not a cached replay:
  // a cache hit spends no Zhihu/global calls and proves nothing about the live
  // v0.5 pipeline.
  const cacheHits = caseKeys.filter((key) => {
    const caseResult = casesObject[key];
    return (
      Boolean(caseResult && caseResult.cache_hit === true) ||
      Boolean(caseResult && caseResult.search_done && caseResult.search_done.cache_hit === true) ||
      Boolean(caseResult && caseResult.plan && caseResult.plan.cache_hit === true)
    );
  });
  items.push(
    check(cacheHits.length === 0, 'evidence: no case is a cache-hit replay', cacheHits.length ? cacheHits.join(', ') : 'cache_hit=false'),
  );

  const maxNew = Number(results.max_new || 0);
  items.push(check(maxNew > 0 && maxNew <= EVIDENCE_MAX_NEW, `evidence: new-call budget <= ${EVIDENCE_MAX_NEW}`, String(maxNew)));

  const totalNew = Number(results.total_new);
  items.push(
    check(
      Number.isFinite(totalNew) && totalNew >= 0 && totalNew <= EVIDENCE_MAX_NEW,
      `evidence: total_new <= ${EVIDENCE_MAX_NEW}`,
      Number.isFinite(totalNew) ? String(totalNew) : 'missing',
    ),
  );

  // Deep, key-exact scan of the whole results object. This catches a cost or
  // dataset field nested on a card/point/branch as well as at case top level.
  const forbidden = findForbiddenResultKeys(results);
  items.push(
    check(
      forbiddenPaths(forbidden, 'cost').length === 0,
      'evidence: no exit_cost/regret_cost key in the result JSON',
      forbiddenPaths(forbidden, 'cost').slice(0, 8).join(', '),
    ),
  );
  items.push(
    check(
      forbiddenPaths(forbidden, 'dataset').length === 0,
      'evidence: no dataset/feedback-stats key in the result JSON',
      forbiddenPaths(forbidden, 'dataset').slice(0, 8).join(', '),
    ),
  );
  items.push(
    check(
      forbiddenPaths(forbidden, 'dropped').length === 0,
      'evidence: no dropped_costs key in the result JSON',
      forbiddenPaths(forbidden, 'dropped').slice(0, 8).join(', '),
    ),
  );

  const baseline = results.baseline && results.baseline.values;
  const ledgerEnd = results.ledger_end && results.ledger_end.values;
  items.push(
    check(
      Boolean(baseline) && Boolean(ledgerEnd),
      'evidence: ledger snapshot retained',
      baseline && ledgerEnd ? `${Object.keys(baseline).length} channels` : 'baseline/ledger_end missing',
    ),
  );

  // A clean re-evaluation is not enough if the live harness itself recorded a
  // FAIL row (DOM/chat/ledger checks are not re-runnable from JSON). The raw
  // evidence must literally contain zero failures.
  const storedChecks = [
    ...(Array.isArray(results.checks) ? results.checks : []),
    ...caseKeys.flatMap((key) => (Array.isArray(casesObject[key] && casesObject[key].checks) ? casesObject[key].checks : [])),
  ];
  const storedFailures = storedChecks.filter((entry) => entry && entry.status !== 'PASS' && entry.status !== 'PENDING');
  items.push(
    check(
      storedFailures.length === 0,
      'evidence: raw run recorded 0 failed checks',
      `${storedFailures.length} fail / ${storedChecks.length} stored checks`,
    ),
  );

  for (const key of caseKeys) {
    const caseResult = casesObject[key];
    const caseStatus = String((caseResult && caseResult.status) || 'unknown');
    items.push(check(caseStatus === 'complete', `evidence: [${key}] case status is complete`, caseStatus));

    const contractChecks = evaluateCaseContract(caseResult);
    items.push(
      check(contractChecks.length > 0, `evidence: [${key}] payload contract was evaluated`, `${contractChecks.length} checks`),
    );
    const failed = failedChecks(contractChecks);
    items.push(
      check(
        failed.length === 0,
        `evidence: [${key}] payload satisfies the v0.5 contract`,
        failed.length
          ? `${failed.length}/${contractChecks.length}: ${failed
              .slice(0, 3)
              .map((entry) => entry.label)
              .join(' | ')}`
          : `${contractChecks.length} checks`,
      ),
    );
    for (const entry of failed.slice(0, 8)) {
      items.push(fail(`evidence: [${key}] ${entry.label}`, String(entry.detail || '').slice(0, 220)));
    }
  }

  return withFile(items, file);
}

/** PASS/FAIL/PENDING counts for an evidence item list (PENDING is not PASS). */
export function evidenceCounts(items) {
  const counts = { total: items.length, pass: 0, fail: 0, pending: 0 };
  for (const entry of items) {
    if (entry.status === 'PASS') counts.pass += 1;
    else if (entry.status === 'PENDING') counts.pending += 1;
    else counts.fail += 1;
  }
  return counts;
}

// Static + unit v0.3 gate.
//
// 1) source contract scan (H0/H1/H2/H3) with file:line evidence;
// 2) exported Go unit contract suite in qa/v03/gotest;
// 3) engine overlay suite injected with `go test -overlay` into package engine
//    (no application file is edited).
//
// Pre-freeze, a missing source pattern is PENDING rather than FAIL. `--strict`
// (or QA_STRICT=1) is the FREEZE gate: every PENDING becomes a FAIL.
//
// Usage: node qa/v03/tests/static-unit.mjs [--strict] [--no-go]

import fs from 'node:fs';
import path from 'node:path';
import {
  Suite,
  PROJECT_ROOT,
  EVIDENCE_DIR,
  collectSources,
  matchEvidence,
  readText,
  relPath,
  runWsl,
  parseGoTest,
  winToWsl,
} from '../lib/common.mjs';
import { staticChecks, customChecks, OWNER_LABELS } from '../lib/source-spec.mjs';

const STRICT = process.argv.includes('--strict') || process.env.QA_STRICT === '1';
const NO_GO = process.argv.includes('--no-go');

function evaluateStatic(suite) {
  for (const check of staticChecks) {
    const files = collectSources(check.paths);
    if (!files.length) {
      suite.pending(`${check.id} — ${check.title}`, `source not found: ${check.paths.join(', ')}`, { owner: check.owner });
      continue;
    }
    const missing = [];
    const matched = [];
    for (const [label, regex] of check.all || []) {
      const hit = matchEvidence(files, regex);
      if (hit) matched.push({ label, ...hit });
      else missing.push(label);
    }
    const forbidden = [];
    for (const [label, regex] of check.forbid || []) {
      const hit = matchEvidence(files, regex);
      if (hit) forbidden.push({ label, ...hit });
    }
    const ok = missing.length === 0 && forbidden.length === 0;
    const detail = ok
      ? `${matched.length} patterns @ ${matched.slice(0, 2).map((item) => `${item.file}:${item.line}`).join(', ')}`
      : [
          missing.length ? `missing: ${missing.join(', ')}` : '',
          forbidden.length ? `forbidden: ${forbidden.map((item) => `${item.label}@${item.file}:${item.line}`).join(', ')}` : '',
        ]
          .filter(Boolean)
          .join('; ');
    const extra = { owner: check.owner, matched: matched.slice(0, 6), forbidden };
    if (ok) suite.pass(`${check.id} — ${check.title}`, detail, extra);
    else if (STRICT) suite.fail(`${check.id} — ${check.title}`, detail, extra);
    else suite.pending(`${check.id} — ${check.title}`, detail, extra);
  }

  for (const check of customChecks) {
    const read = (p) => readText(path.resolve(PROJECT_ROOT, p));
    let result;
    try {
      result = check.run(read);
    } catch (error) {
      result = { ok: false, detail: String(error.message || error) };
    }
    if (result.ok) suite.pass(`${check.id} — ${check.title}`, result.detail, { owner: check.owner });
    else if (STRICT) suite.fail(`${check.id} — ${check.title}`, result.detail, { owner: check.owner });
    else suite.pending(`${check.id} — ${check.title}`, result.detail, { owner: check.owner });
  }
}

function buildOverlay() {
  const dir = path.join(PROJECT_ROOT, 'qa', 'v03', 'go_overlay');
  const replace = {};
  for (const entry of fs.readdirSync(dir)) {
    if (!entry.endsWith('_test.go.txt')) continue;
    const synthetic = path.join(PROJECT_ROOT, 'internal', 'engine', `qa_v03_${entry.replace(/\.txt$/, '')}`);
    replace[winToWsl(synthetic)] = winToWsl(path.join(dir, entry));
  }
  const file = path.join(EVIDENCE_DIR, 'overlay-engine.json');
  fs.writeFileSync(file, `${JSON.stringify({ Replace: replace }, null, 2)}\n`, 'utf8');
  return file;
}

async function runGoSuite(suite) {
  const gotest = await runWsl(
    `cd ${winToWsl(PROJECT_ROOT)} && go test -count=1 -v ./qa/v03/gotest 2>&1`,
    { timeoutMs: 180000 },
  );
  fs.writeFileSync(path.join(EVIDENCE_DIR, 'go-gotest.log'), gotest.stdout + gotest.stderr, 'utf8');
  const parsed = parseGoTest(gotest.stdout + gotest.stderr);
  for (const test of parsed.tests) {
    if (test.status === 'PASS') suite.pass(`go: ${test.name}`, null, { layer: 'go-unit' });
    else if (test.status === 'SKIP') suite.skip(`go: ${test.name}`, 'skipped by test');
    else if (/Pending/i.test(test.name)) suite.pending(`go: ${test.name}`, 'v0.3 pending feature test failed', { layer: 'go-unit' });
    else suite.fail(`go: ${test.name}`, 'unit contract failed', { layer: 'go-unit' });
  }
  if (!gotest.ok && parsed.tests.length === 0) {
    suite.fail('go: unit suite compiled and ran', (gotest.stderr || gotest.stdout).split('\n').slice(-6).join(' | '));
  } else if (gotest.ok) {
    suite.pass('go: unit suite exit 0');
  } else {
    suite.fail('go: unit suite exit 0', `go test exit=${gotest.code}`);
  }

  const overlay = buildOverlay();
  const overlayRun = await runWsl(
    `cd ${winToWsl(PROJECT_ROOT)} && go test -vet=off -count=1 -v -overlay ${winToWsl(overlay)} ./internal/engine -run 'TestOverlayHarnessSmoke|TestQAOverlay|TestV03' 2>&1`,
    { timeoutMs: 180000 },
  );
  fs.writeFileSync(path.join(EVIDENCE_DIR, 'go-overlay.log'), overlayRun.stdout + overlayRun.stderr, 'utf8');
  const overlayParsed = parseGoTest(overlayRun.stdout + overlayRun.stderr);
  for (const test of overlayParsed.tests) {
    if (test.status === 'PASS') suite.pass(`overlay: ${test.name}`, null, { layer: 'go-overlay' });
    else if (test.status === 'SKIP') suite.skip(`overlay: ${test.name}`, 'skipped by test');
    else if (/Pending/i.test(test.name)) suite.pending(`overlay: ${test.name}`, 'v0.3 pending feature test failed', { layer: 'go-overlay' });
    else suite.fail(`overlay: ${test.name}`, 'behavioral contract failed', { layer: 'go-overlay' });
  }
  if (overlayParsed.tests.length === 0) {
    suite.fail('overlay: harness compiled and ran', (overlayRun.stderr || overlayRun.stdout).split('\n').slice(-8).join(' | '));
  } else if (overlayRun.ok) {
    suite.pass('overlay: engine contract exit 0', `${overlayParsed.tests.length} tests`);
  } else {
    suite.fail('overlay: engine contract exit 0', `go test exit=${overlayRun.code}`);
  }
}

async function main() {
  const suite = new Suite('static-unit-v03', {
    owners: OWNER_LABELS,
    strict: STRICT,
    billable_calls: 0,
    note: 'Go runs in WSL; overlay test injection does not modify application files.',
  });
  evaluateStatic(suite);
  if (!NO_GO) await runGoSuite(suite);
  else suite.skip('go/layers', '--no-go requested');
  suite.write('results-static-unit-v03.json');
  if (suite.failed) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error);
  process.exit(2);
});

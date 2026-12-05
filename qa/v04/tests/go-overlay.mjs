// Zero-billable v0.4 Go gate.
//
// 1) runs the repository's existing engine/search unit tests (no network), and
// 2) injects qa/v04/go_overlay tests into package engine with `go test -overlay`.
//
// Go runs in WSL on this host. No application file is edited.

import fs from 'node:fs';
import path from 'node:path';
import { Suite, PROJECT_ROOT, EVIDENCE_DIR, runWsl, winToWsl, parseGoTest } from '../lib/common.mjs';

const OVERLAY_FILE = path.join(EVIDENCE_DIR, 'overlay-engine-v04.json');

function buildOverlay() {
  const source = path.join(PROJECT_ROOT, 'qa', 'v04', 'go_overlay', 'v04_engine_overlay_test.go.txt');
  const synthetic = path.join(PROJECT_ROOT, 'internal', 'engine', 'qa_v04_overlay_test.go');
  const replace = { [winToWsl(synthetic)]: winToWsl(source) };
  fs.writeFileSync(OVERLAY_FILE, `${JSON.stringify({ Replace: replace }, null, 2)}\n`, 'utf8');
  return OVERLAY_FILE;
}

function recordTests(suite, parsed, layer) {
  for (const test of parsed.tests) {
    if (test.status === 'PASS') suite.pass(`${layer}: ${test.name}`, null, { layer });
    else if (test.status === 'SKIP') suite.pass(`${layer}: ${test.name} (skipped)`, null, { layer });
    else {
      const knownBug = /TestV04CompareQueriesInterleaveOptions|TestV04GapQueriesBalanceBothOptions|TestV04ReviewClassifierRejectsBuyingGuideTitles/.test(test.name);
      suite.fail(`${layer}: ${test.name}`, knownBug ? 'v0.4 contract regression (see qa/v04/ASSESSMENT.md)' : 'v0.4 contract failed', {
        layer,
        known_bug: knownBug,
      });
    }
  }
}

async function main() {
  const suite = new Suite('go-overlay-v04', {
    mode: 'zero-billable',
    billable_calls: 0,
    note: 'Existing package tests + injected engine overlay; Go runs in WSL.',
  });
  try {
    const baseRun = await runWsl(
      `cd ${winToWsl(PROJECT_ROOT)} && go test -count=1 ./internal/engine ./internal/search 2>&1`,
      { timeoutMs: 180000 },
    );
    fs.writeFileSync(path.join(EVIDENCE_DIR, 'go-unit-v04.log'), `${baseRun.stdout}${baseRun.stderr}`, 'utf8');
    const baseParsed = parseGoTest(`${baseRun.stdout}${baseRun.stderr}`);
    recordTests(suite, baseParsed, 'go-unit');
    suite.check(baseRun.ok, 'go: existing engine/search unit tests exit 0', (baseRun.stderr || baseRun.stdout).split('\n').slice(-5).join(' | '));

    const overlay = buildOverlay();
    const overlayRun = await runWsl(
      `cd ${winToWsl(PROJECT_ROOT)} && go test -vet=off -count=1 -v -overlay ${winToWsl(overlay)} ./internal/engine -run 'TestV04' 2>&1`,
      { timeoutMs: 180000 },
    );
    fs.writeFileSync(path.join(EVIDENCE_DIR, 'go-overlay-v04.log'), `${overlayRun.stdout}${overlayRun.stderr}`, 'utf8');
    const overlayParsed = parseGoTest(`${overlayRun.stdout}${overlayRun.stderr}`);
    if (!overlayParsed.tests.length) {
      suite.fail('overlay: v0.4 tests compiled and ran', `${overlayRun.stderr || overlayRun.stdout}`.split('\n').slice(-8).join(' | '));
    } else {
      recordTests(suite, overlayParsed, 'overlay');
      suite.check(overlayRun.ok, 'overlay: engine contract exit 0', overlayParsed.tests.length ? `${overlayParsed.tests.length} tests` : '');
    }
  } catch (error) {
    suite.fail('go: harness completed', String(error.message || error));
  }
  suite.write('results-go-overlay-v04.json');
  if (suite.failed) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error);
  process.exit(2);
});

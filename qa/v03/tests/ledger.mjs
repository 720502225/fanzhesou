// Zero-billable Redis ledger snapshot. Read-only; never increments or deletes.
// Usage: node qa/v03/tests/ledger.mjs [YYYY-MM-DD]

import fs from 'node:fs';
import path from 'node:path';
import { EVIDENCE_DIR, relPath } from '../lib/common.mjs';
import { readLedger, ledgerDate } from '../lib/ledger.mjs';

const date = process.argv[2] || ledgerDate();
const snapshot = await readLedger({ date });
const file = path.join(EVIDENCE_DIR, 'ledger-snapshot.json');
fs.writeFileSync(file, `${JSON.stringify(snapshot, null, 2)}\n`, 'utf8');
console.log(JSON.stringify(snapshot, null, 2));
console.log(`WROTE ${relPath(file)}`);
if (snapshot.errors.length) process.exitCode = 1;

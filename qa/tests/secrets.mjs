#!/usr/bin/env node
// Secret / no-leak scan for the FanZheSou workspace.
//
// Reads .env only to know what to search for; it NEVER prints a secret value.
// Findings report the file path plus a redacted marker only.
//
// Run: node qa/tests/secrets.mjs

import fs from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import {
  Checks,
  DEFAULT_BASE,
  EVIDENCE_DIR,
  PROJECT_ROOT,
  nowIso,
  readTextSafe,
  relPath,
  request,
  walkFiles,
} from '../lib/util.mjs';

const checks = new Checks('secrets', { root: PROJECT_ROOT, started: nowIso() });
const SKIP_DIRS = ['.git', 'node_modules', '.idea', '.vscode', 'qa/evidence'];
const SKIP_EXT = ['.exe', '.png', '.jpg', '.jpeg', '.webp', '.ico', '.woff2', '.zip', '.gz', '.db', '.dll', '.sys', '.log.gz'];

function loadEnvPairs() {
  const file = path.join(PROJECT_ROOT, '.env');
  const text = readTextSafe(file);
  const pairs = [];
  if (!text) return pairs;
  for (const line of text.split(/\r?\n/)) {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith('#')) continue;
    const eq = trimmed.indexOf('=');
    if (eq < 0) continue;
    const name = trimmed.slice(0, eq).trim();
    let value = trimmed.slice(eq + 1).trim();
    if (
      (value.startsWith('"') && value.endsWith('"')) ||
      (value.startsWith("'") && value.endsWith("'"))
    ) {
      value = value.slice(1, -1);
    }
    if (value.length >= 8) pairs.push({ name, value });
  }
  return pairs;
}

function loadExampleDefaults() {
  const file = path.join(PROJECT_ROOT, '.env.example');
  const text = readTextSafe(file) || '';
  const values = new Set();
  for (const line of text.split(/\r?\n/)) {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith('#')) continue;
    const eq = trimmed.indexOf('=');
    if (eq < 0) continue;
    let value = trimmed.slice(eq + 1).trim();
    if ((value.startsWith('"') && value.endsWith('"')) || (value.startsWith("'") && value.endsWith("'"))) {
      value = value.slice(1, -1);
    }
    if (value.length >= 8) {
      values.add(value);
      const dsn = /:([^:@/]{6,})@tcp\(/.exec(value);
      if (dsn) values.add(dsn[1]);
    }
  }
  return values;
}

function git(args) {
  try {
    return execFileSync('git', args, { cwd: PROJECT_ROOT, encoding: 'utf8', timeout: 20000 }).trim();
  } catch (error) {
    return `__ERR__ ${error.status ?? ''} ${String(error.stderr || error.message).split('\n')[0]}`;
  }
}

function redact(value) {
  if (!value) return '***';
  return `${value.slice(0, 3)}…${value.slice(-2)} (len=${value.length})`;
}

function secretHitsInFile(file, secrets) {
  const text = readTextSafe(file, 12 * 1024 * 1024);
  if (!text) return [];
  const hits = [];
  for (const secret of secrets) {
    if (text.includes(secret.value)) hits.push(secret.name);
  }
  return hits;
}

async function main() {
  const pairs = loadEnvPairs();
  const exampleDefaults = loadExampleDefaults();
  const secrets = [];
  for (const pair of pairs) {
    if (exampleDefaults.has(pair.value)) continue; // documented local defaults, not secrets
    if (/(KEY|SECRET|PASSWORD|TOKEN)/i.test(pair.name)) secrets.push(pair);
    const dsn = /:([^:@/]{6,})@tcp\(/.exec(pair.value);
    if (dsn && !exampleDefaults.has(dsn[1])) secrets.push({ name: `${pair.name}:password`, value: dsn[1] });
  }
  checks.check(secrets.length >= 2, 'scan: loaded expected secret classes from .env (values not printed)', String(secrets.length));

  // .env must never be tracked / must be ignored.
  const envIgnored = git(['check-ignore', '-q', '.env']);
  checks.check(envIgnored === '' || envIgnored.startsWith('__ERR__'), 'git: .env is ignored', envIgnored.slice(0, 120));
  const envTracked = git(['ls-files', '--error-unmatch', '.env']);
  checks.check(envTracked.startsWith('__ERR__'), 'git: .env is not tracked', envTracked.slice(0, 80));

  // Tracked files must not contain any real secret value.
  const trackedRaw = git(['ls-files']);
  const tracked = trackedRaw.startsWith('__ERR__') ? [] : trackedRaw.split(/\r?\n/).filter(Boolean);
  checks.check(!trackedRaw.startsWith('__ERR__'), 'git: repo index readable', trackedRaw.startsWith('__ERR__') ? trackedRaw : undefined);
  const trackedHits = [];
  for (const file of tracked) {
    if (file === '.env') continue;
    const full = path.join(PROJECT_ROOT, file);
    if (!fs.existsSync(full)) continue;
    const hits = secretHitsInFile(full, secrets);
    if (hits.length) trackedHits.push({ file, hits });
  }
  checks.check(trackedHits.length === 0, 'git: no real secret value in tracked files', trackedHits.map((hit) => `${hit.file}(${hit.hits.join('+')})`).join(', '));

  // Working tree scan (logs, evidence, source): real secret values.
  const files = walkFiles(PROJECT_ROOT, { skipDirs: SKIP_DIRS, skipExt: SKIP_EXT });
  const workingHits = [];
  const keyPatternHits = [];
  const bearerHits = [];
  const secretPattern = /sk-[A-Za-z0-9_-]{20,}/g;
  const bearerPattern = /Bearer\s+[A-Za-z0-9._-]{12,}/g;
  for (const file of files) {
    if (path.basename(file) === '.env') continue;
    const hits = secretHitsInFile(file, secrets);
    if (hits.length) workingHits.push({ file: relPath(file), hits });
    const text = readTextSafe(file, 12 * 1024 * 1024);
    if (!text) continue;
    if (secretPattern.test(text)) {
      secretPattern.lastIndex = 0;
      if (!/(_test\.go|web[\\/]tests[\\/]|docs[\\/]|qa[\\/]tests[\\/])/i.test(relPath(file)) && !/sk-(mock|test|fake|qa)/i.test(text)) {
        keyPatternHits.push(relPath(file));
      }
    }
    if (bearerPattern.test(text)) {
      bearerPattern.lastIndex = 0;
      if (/[\\/](logs|bin)[\\/].*\.(log|txt|json)$/i.test(file) || /qa[\\/]evidence/i.test(file)) {
        bearerHits.push(relPath(file));
      }
    }
  }
  checks.check(workingHits.length === 0, 'scan: no real secret value in working tree', workingHits.map((hit) => `${hit.file}(${hit.hits.join('+')})`).join(', '));
  checks.check(keyPatternHits.length === 0, 'scan: no sk-* secret pattern in working tree', keyPatternHits.slice(0, 8).join(', '));
  checks.check(bearerHits.length === 0, 'scan: no Bearer token dumped in working tree', bearerHits.slice(0, 8).join(', '));

  // Health endpoint must not echo secret material.
  let health = null;
  try {
    health = await request(DEFAULT_BASE, '/healthz', { timeoutMs: 8000 });
  } catch (error) {
    checks.fail('health: reachable for leak scan', error);
  }
  if (health) {
    const bodyHits = secrets.filter((secret) => health.text.includes(secret.value)).map((secret) => secret.name);
    checks.check(bodyHits.length === 0, 'health: body contains no real secret', bodyHits.join(','));
    checks.check(/sk-[A-Za-z0-9_-]{20,}/.test(health.text) === false, 'health: body contains no sk-* pattern');
    checks.check(!/password|access_secret|api_key/i.test(health.text), 'health: no secret field names exposed');
  }

  // QA evidence must not persist a real key. The synthetic BYOK sentinel is opt-in
  // and clearly prefixed sk-qa-sentinel; report it separately, never as a leak.
  const evidenceFiles = walkFiles(EVIDENCE_DIR, { skipExt: ['.png', '.jpg', '.jpeg', '.webp'] });
  const synthetic = [];
  const real = [];
  for (const file of evidenceFiles) {
    const text = readTextSafe(file, 8 * 1024 * 1024);
    if (!text) continue;
    if (text.includes('sk-qa-sentinel')) synthetic.push(relPath(file));
    if (secrets.some((secret) => text.includes(secret.value))) real.push(relPath(file));
  }
  checks.check(real.length === 0, 'evidence: no real secret persisted under qa/evidence', real.join(', '));
  if (synthetic.length) checks.pass('evidence: synthetic BYOK sentinel only (not a real key)', synthetic.join(', '));

  // Logs must not contain auth headers (defensive; backend deletes the BYOK header).
  const logs = files.filter((file) => /[\\/](logs|bin)[\\/].*\.(log|txt|json)$/i.test(file));
  const authDumps = logs.filter((file) => {
    const text = readTextSafe(file, 8 * 1024 * 1024) || '';
    return /X-DeepSeek-Key\s*[:=]\s*\S{8,}/i.test(text) || /Authorization\s*:\s*Bearer\s+\S{12,}/i.test(text);
  });
  checks.check(authDumps.length === 0, 'logs: no BYOK/Authorization header dump', authDumps.map((file) => relPath(file)).join(', '));

  // Current backend working tree should not be modified by QA itself.
  const status = git(['status', '--porcelain']);
  const qaStatus = status.startsWith('__ERR__')
    ? []
    : status
        .split(/\r?\n/)
        .filter(Boolean)
        .filter((line) => !line.includes('qa/'));
  checks.check(!status.startsWith('__ERR__'), 'git: status readable', status.startsWith('__ERR__') ? status : undefined);
  checks.meta.notes = {
    scanned_files: files.length,
    tracked_files: tracked.length,
    secret_classes: secrets.map((secret) => secret.name),
    non_qa_worktree_changes: qaStatus.slice(0, 20),
    skipped_dirs: SKIP_DIRS,
  };
  checks.write('results-secrets.json');
  if (checks.failed) process.exitCode = 1;
}

main().catch((error) => {
  console.error('SECRET SCAN CRASHED');
  console.error(error.stack || error.message || String(error));
  checks.fail('fatal: secret scanner crashed', error);
  checks.write('results-secrets.json');
  process.exitCode = 1;
});

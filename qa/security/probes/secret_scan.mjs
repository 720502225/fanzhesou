#!/usr/bin/env node
/**
 * F6 independent secret-leak scan (read-only).
 *
 * Loads the real secret values from .env into memory, then searches:
 *   - working tree (tracked + untracked, incl. binaries/screenshots/logs)
 *   - every git commit tree and all git objects (incl. dangling)
 *   - logs/
 *   - MySQL text columns
 *   - Redis string values
 * Only file/key/column locations are printed, never the secret value itself.
 */
import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..', '..');
const envPath = path.join(root, '.env');
const env = {};
for (const line of fs.readFileSync(envPath, 'utf8').split(/\r?\n/)) {
  const m = line.match(/^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*)\s*$/);
  if (!m) continue;
  let v = m[2].trim();
  if ((v.startsWith('"') && v.endsWith('"')) || (v.startsWith("'") && v.endsWith("'"))) v = v.slice(1, -1);
  env[m[1]] = v;
}

const needles = [];
function addNeedle(label, value, minLen = 8) {
  const v = String(value || '').trim();
  if (v.length >= minLen) needles.push({ label, value: v });
}
addNeedle('DEEPSEEK_API_KEY', env.DEEPSEEK_API_KEY, 20);
addNeedle('ZHIHU_ACCESS_SECRET', env.ZHIHU_ACCESS_SECRET, 20);
addNeedle('ZHIHU_OAUTH_APP_KEY', env.ZHIHU_OAUTH_APP_KEY, 8);
addNeedle('REDIS_PASSWORD', env.REDIS_PASSWORD, 8);
const dsn = env.MYSQL_DSN || '';
const dsnPw = (dsn.match(/^[^:]+:([^@]+)@/) || [])[1] || '';
addNeedle('MYSQL_DSN_PASSWORD', dsnPw, 8);

const hits = new Map(); // label -> Set(location)
function hit(label, location) {
  if (!hits.has(label)) hits.set(label, new Set());
  hits.get(label).add(location);
}
function scanBuffer(label, buf, location) {
  const b = Buffer.isBuffer(buf) ? buf : Buffer.from(String(buf));
  for (const n of needles) {
    if (n.label === label || label === 'all') {
      if (b.includes(Buffer.from(n.value))) hit(n.label, location);
    }
  }
}

// 1. working tree, tracked + untracked, excluding .env/.git/node_modules/own probes
const SKIP_DIRS = new Set(['.git', 'node_modules', '.idea', '.vscode', 'qa/security']);
let filesScanned = 0;
function walk(dir) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const abs = path.join(dir, entry.name);
    const rel = path.relative(root, abs).replace(/\\/g, '/');
    if (entry.isDirectory()) {
      if (SKIP_DIRS.has(rel) || SKIP_DIRS.has(entry.name)) continue;
      walk(abs);
    } else if (entry.isFile()) {
      if (rel === '.env') continue;
      filesScanned++;
      scanBuffer('all', fs.readFileSync(abs), `worktree:${rel}`);
    }
  }
}
walk(root);

// 2. git commits/trees + all objects
function git(args, opts = {}) {
  const r = spawnSync('git', args, { cwd: root, maxBuffer: 256 * 1024 * 1024, ...opts });
  if (r.status !== 0) throw new Error(`git ${args.join(' ')} failed: ${r.stderr}`);
  return r.stdout;
}
const commits = git(['rev-list', '--all']).toString('utf8').trim().split(/\s+/).filter(Boolean);
for (const sha of commits) {
  const tree = git(['ls-tree', '-r', '-z', '--full-tree', sha]);
  for (const rec of tree.toString('utf8').split('\0')) {
    if (!rec) continue;
    const tab = rec.indexOf('\t');
    const meta = rec.slice(0, tab).split(' ');
    const file = rec.slice(tab + 1);
    if (meta[1] !== 'blob') continue;
    const body = git(['cat-file', 'blob', meta[2]]);
    scanBuffer('all', body, `commit:${sha.slice(0, 8)}:${file}`);
  }
}
const objects = git(['cat-file', '--batch-all-objects', '--batch']);
let off = 0;
while (off < objects.length) {
  const nl = objects.indexOf(0x0a, off);
  if (nl < 0) break;
  const header = objects.slice(off, nl).toString('utf8').split(' ');
  off = nl + 1;
  const size = Number(header[2]);
  if (!Number.isFinite(size) || header[1] !== 'blob') {
    if (Number.isFinite(size)) off += size + 1;
    else break;
    continue;
  }
  const body = objects.slice(off, off + size);
  off += size + 1;
  if (needles.some((n) => body.includes(Buffer.from(n.value)))) {
    scanBuffer('all', body, `git-object:${header[0].slice(0, 12)}`);
  }
}

// 3. logs/
if (fs.existsSync(path.join(root, 'logs'))) {
  for (const entry of fs.readdirSync(path.join(root, 'logs'), { withFileTypes: true })) {
    if (!entry.isFile()) continue;
    scanBuffer('all', fs.readFileSync(path.join(root, 'logs', entry.name)), `logs:${entry.name}`);
  }
}

// 4. MySQL text columns (read-only SELECT)
const textCols = [
  ['decisions', 'decision_text'], ['decisions', 'result_json'], ['decisions', 'sim_json'],
  ['decisions', 'clarify_json'], ['decisions', 'answers_json'],
  ['decision_feedback', 'topic'], ['decision_feedback', 'decision_summary'],
  ['decision_feedback', 'complaint_text'], ['decision_feedback', 'exit_cost_detail'],
  ['decision_messages', 'content'],
];
for (const [table, col] of textCols) {
  const sql = `SELECT IFNULL(GROUP_CONCAT(${col} SEPARATOR '\\n'),'') FROM ${table}`;
  const r = spawnSync('docker', ['exec', 'fanzhesou-mysql', 'mysql', '-ufanzhesou', '-pfanzhesou_local_pw',
    '-D', 'fanzhesou', '--default-character-set=utf8mb4', '-N', '-e', sql], { maxBuffer: 64 * 1024 * 1024 });
  if (r.status !== 0) { console.error('mysql scan failed', table, col); continue; }
  scanBuffer('all', r.stdout, `mysql:${table}.${col}`);
}

// 5. Redis string values (read-only)
const scan = spawnSync('docker', ['exec', 'fanzhesou-redis', 'redis-cli', '--scan', '--pattern', '*'], { maxBuffer: 16 * 1024 * 1024 });
const keys = scan.stdout.toString('utf8').split(/\r?\n/).filter(Boolean);
for (const key of keys) {
  const type = spawnSync('docker', ['exec', 'fanzhesou-redis', 'redis-cli', 'TYPE', key]).stdout.toString('utf8').trim();
  if (type === 'string') {
    const val = spawnSync('docker', ['exec', 'fanzhesou-redis', 'redis-cli', 'GET', key], { maxBuffer: 16 * 1024 * 1024 }).stdout;
    scanBuffer('all', val, `redis:${key}`);
  }
}

const summary = {
  scanned_files: filesScanned,
  needle_labels: needles.map((n) => n.label),
  commits: commits.length,
  redis_keys: keys.length,
  hits: Object.fromEntries([...hits.entries()].map(([k, v]) => [k, [...v]])),
};
console.log(JSON.stringify(summary, null, 2));
process.exitCode = Object.keys(summary.hits).length ? 2 : 0;

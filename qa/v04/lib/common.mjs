// FanZheSou v0.4 QA shared utilities.
// Writes only under qa/v04/**. Never calls Zhihu/DeepSeek by itself.

import fs from 'node:fs';
import path from 'node:path';
import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';

export const V04_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
export const PROJECT_ROOT = path.resolve(V04_ROOT, '..', '..');
export const WEB_DIR = path.join(PROJECT_ROOT, 'web');
export const EVIDENCE_DIR = path.join(V04_ROOT, 'evidence');

fs.mkdirSync(EVIDENCE_DIR, { recursive: true });

export function nowIso() {
  return new Date().toISOString();
}

export function relPath(file) {
  return path.relative(PROJECT_ROOT, file).split(path.sep).join('/');
}

export function readText(file) {
  try {
    return fs.readFileSync(file, 'utf8');
  } catch {
    return null;
  }
}

export function readJson(file, fallback = null) {
  try {
    return JSON.parse(fs.readFileSync(file, 'utf8'));
  } catch {
    return fallback;
  }
}

export function winToWsl(file) {
  const abs = path.resolve(file);
  const match = /^([A-Za-z]):[\\/](.*)$/.exec(abs);
  if (!match) return abs.replaceAll('\\', '/');
  return `/mnt/${match[1].toLowerCase()}/${match[2].replaceAll('\\', '/')}`;
}

export function runProcess(command, args, options = {}) {
  const { cwd = PROJECT_ROOT, timeoutMs = 180000, env = process.env } = options;
  return new Promise((resolve) => {
    const child = spawn(command, args, { cwd, windowsHide: true, env });
    let stdout = '';
    let stderr = '';
    let settled = false;
    const timer = setTimeout(() => {
      if (settled) return;
      settled = true;
      try {
        child.kill();
      } catch {
        /* ignore */
      }
      resolve({ ok: false, code: -1, stdout, stderr: `${stderr}\nTIMEOUT ${timeoutMs}ms`, timedOut: true });
    }, timeoutMs);
    child.stdout.on('data', (chunk) => {
      stdout += chunk;
    });
    child.stderr.on('data', (chunk) => {
      stderr += chunk;
    });
    child.on('error', (error) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      resolve({ ok: false, code: -1, stdout, stderr: `${stderr}\n${error.message}`, error });
    });
    child.on('close', (code) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      resolve({ ok: code === 0, code, stdout, stderr, timedOut: false });
    });
  });
}

/** WSL runs Go on this host; the localhost-proxy warning is not a failure. */
export async function runWsl(bashCommand, options = {}) {
  const result = await runProcess('wsl', ['-e', 'bash', '-lc', bashCommand], {
    ...options,
    env: { ...process.env, WSL_UTF8: '1' },
  });
  if (result.stderr) {
    result.stderr = result.stderr
      .split('\n')
      .filter((line) => !line.includes('localhost') && !line.includes('NAT') && !line.includes('代理'))
      .join('\n')
      .trim();
  }
  return result;
}

export function parseGoTest(output) {
  const tests = [];
  const re = /^--- (PASS|FAIL|SKIP): (\S+)/gm;
  let match;
  while ((match = re.exec(output))) tests.push({ status: match[1], name: match[2] });
  const ok = /\nok\s+\S+\s/.test(output) || /^ok\s+/m.test(output);
  return { tests, ok };
}

export class Suite {
  constructor(name, meta = {}) {
    this.name = name;
    this.meta = meta;
    this.startedAt = nowIso();
    this.startedMs = Date.now();
    this.items = [];
    this.artifacts = [];
  }

  pass(label, detail = null, extra = {}) {
    this.items.push({ status: 'PASS', label, detail: detail === undefined ? null : detail, ...extra });
    console.log(`PASS  ${label}${detail ? `  [${detail}]` : ''}`);
    return true;
  }

  fail(label, detail = null, extra = {}) {
    this.items.push({ status: 'FAIL', label, detail: detail === undefined ? null : detail, ...extra });
    console.log(`FAIL  ${label}${detail ? `  — ${detail}` : ''}`);
    return false;
  }

  check(condition, label, detail = null, extra = {}) {
    return condition ? this.pass(label, detail, extra) : this.fail(label, detail, extra);
  }

  addArtifact(file, note = null) {
    const absolute = path.isAbsolute(file) ? file : path.join(EVIDENCE_DIR, file);
    this.artifacts.push({ file: relPath(absolute), note });
    return absolute;
  }

  get counts() {
    const counts = { total: this.items.length, pass: 0, fail: 0 };
    for (const item of this.items) {
      if (item.status === 'PASS') counts.pass += 1;
      else counts.fail += 1;
    }
    return counts;
  }

  get failed() {
    return this.counts.fail > 0;
  }

  summary() {
    const counts = this.counts;
    return `${this.name}: ${counts.pass} passed, ${counts.fail} failed (${Date.now() - this.startedMs}ms)`;
  }

  write(filename) {
    const file = path.join(EVIDENCE_DIR, filename || `results-${this.name}.json`);
    const payload = {
      suite: this.name,
      meta: this.meta,
      started_at: this.startedAt,
      finished_at: nowIso(),
      duration_ms: Date.now() - this.startedMs,
      counts: this.counts,
      checks: this.items,
      artifacts: this.artifacts,
    };
    fs.writeFileSync(file, `${JSON.stringify(payload, null, 2)}\n`, 'utf8');
    console.log(`\nRESULT ${this.summary()}`);
    console.log(`WROTE ${relPath(file)}`);
    return file;
  }
}

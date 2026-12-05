// Agent H4 — FanZheSou v0.3 QA shared harness utilities.
// Writes only under qa/v03/**. Never calls Zhihu/DeepSeek.

import fs from 'node:fs';
import path from 'node:path';
import { spawn } from 'node:child_process';

export const V03_ROOT = path.resolve(path.dirname(new URL(import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, '$1')), '..');
export const PROJECT_ROOT = path.resolve(V03_ROOT, '..', '..');
export const WEB_DIR = path.join(PROJECT_ROOT, 'web');
export const EVIDENCE_DIR = path.join(V03_ROOT, 'evidence');
export const FIXTURE_DIR = path.join(V03_ROOT, 'fixtures');
export const DEFAULT_BASE = process.env.QA_BASE || 'http://127.0.0.1:8080';
export const DEFAULT_BROWSER_BASE = process.env.QA_WEB_BASE || 'http://127.0.0.1:8080';

fs.mkdirSync(EVIDENCE_DIR, { recursive: true });

export function nowIso() {
  return new Date().toISOString();
}

export function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

export function relPath(p) {
  return path.relative(PROJECT_ROOT, p).split(path.sep).join('/');
}

export function winToWsl(p) {
  const abs = path.resolve(p);
  const m = /^([A-Za-z]):[\\/](.*)$/.exec(abs);
  if (!m) return abs.replaceAll('\\', '/');
  return `/mnt/${m[1].toLowerCase()}/${m[2].replaceAll('\\', '/')}`;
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

// Recursively collect source files under project-relative paths.
export function collectSources(paths, extensions = ['.go', '.js', '.mjs', '.css', '.html']) {
  const out = [];
  const visit = (full) => {
    let stat;
    try {
      stat = fs.statSync(full);
    } catch {
      return;
    }
    if (stat.isFile()) {
      if (extensions.includes(path.extname(full).toLowerCase())) out.push(full);
      return;
    }
    if (!stat.isDirectory()) return;
    for (const entry of fs.readdirSync(full)) {
      if (entry === 'node_modules' || entry === '.git' || entry === 'evidence') continue;
      visit(path.join(full, entry));
    }
  };
  for (const p of paths) visit(path.resolve(PROJECT_ROOT, p));
  return out;
}

export function lineAt(text, index) {
  return text.slice(0, Math.max(0, index)).split('\n').length;
}

export function matchEvidence(files, regex) {
  for (const file of files) {
    const text = readText(file);
    if (!text) continue;
    regex.lastIndex = 0;
    const match = regex.exec(text);
    if (!match) continue;
    const line = lineAt(text, match.index);
    const lineText = text.split('\n')[line - 1] || '';
    return { file: relPath(file), line, snippet: lineText.trim().slice(0, 180), match: match[0] };
  }
  return null;
}

export class Suite {
  constructor(name, meta = {}) {
    this.name = name;
    this.meta = meta;
    this.startedAt = nowIso();
    this.startedMs = Date.now();
    this.items = [];
    this.artifacts = [];
    this.pendingCount = 0;
  }

  pass(label, detail, extra = {}) {
    this.items.push({ status: 'PASS', label, detail: detail ?? null, ...extra });
    console.log(`PASS  ${label}${detail ? `  [${detail}]` : ''}`);
    return true;
  }

  fail(label, detail, extra = {}) {
    this.items.push({ status: 'FAIL', label, detail: detail ?? null, ...extra });
    console.log(`FAIL  ${label}${detail ? `  — ${detail}` : ''}`);
    return false;
  }

  pending(label, reason, extra = {}) {
    this.items.push({ status: 'PENDING', label, detail: reason ?? null, ...extra });
    this.pendingCount += 1;
    console.log(`PEND  ${label}${reason ? `  — ${reason}` : ''}`);
    return true;
  }

  skip(label, reason) {
    this.items.push({ status: 'SKIP', label, detail: reason ?? null });
    console.log(`SKIP  ${label}${reason ? `  — ${reason}` : ''}`);
    return true;
  }

  check(condition, label, detail, extra = {}) {
    return condition ? this.pass(label, detail, extra) : this.fail(label, detail, extra);
  }

  // For v0.3 features that the current in-progress build has not shipped yet.
  pendingCheck(condition, label, reason, detail, extra = {}) {
    if (condition) return this.pass(label, detail, extra);
    return this.pending(label, reason, extra);
  }

  addArtifact(file, note) {
    const p = path.isAbsolute(file) ? file : path.join(EVIDENCE_DIR, file);
    this.artifacts.push({ file: relPath(p), note: note || null });
    return p;
  }

  get counts() {
    const counts = { total: this.items.length, pass: 0, fail: 0, pending: 0, skip: 0 };
    for (const item of this.items) {
      if (item.status === 'PASS') counts.pass += 1;
      else if (item.status === 'FAIL') counts.fail += 1;
      else if (item.status === 'PENDING') counts.pending += 1;
      else counts.skip += 1;
    }
    return counts;
  }

  get failed() {
    return this.counts.fail > 0;
  }

  summary() {
    const c = this.counts;
    return `${this.name}: ${c.pass} passed, ${c.fail} failed, ${c.pending} pending, ${c.skip} skipped (${Date.now() - this.startedMs}ms)`;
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

export function runProcess(command, args, options = {}) {
  const { cwd = PROJECT_ROOT, timeoutMs = 180000, input = null } = options;
  return new Promise((resolve) => {
    const child = spawn(command, args, { cwd, windowsHide: true });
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
    if (input !== null) child.stdin.end(input);
  });
}

// Go runs in WSL on this host; keep the bash command single-quoted by callers.
export async function runWsl(bashCommand, options = {}) {
  const args = ['-e', 'bash', '-lc', bashCommand];
  const result = await runProcess('wsl', args, options);
  // WSL prints a localhost-proxy warning on stderr; it is not a test failure.
  if (result.stderr) {
    result.stderr = result.stderr
      .split('\n')
      .filter((line) => !line.includes('localhost') && !line.includes('NAT'))
      .join('\n')
      .trim();
  }
  return result;
}

export function parseGoTest(output) {
  const tests = [];
  const re = /^--- (PASS|FAIL|SKIP): (\S+)/gm;
  let m;
  while ((m = re.exec(output))) tests.push({ status: m[1], name: m[2] });
  const ok = /\nok\s+\S+\s/.test(output) || /^ok\s+/m.test(output);
  return { tests, ok };
}

export function sseTextFrame(event, data) {
  return `event: ${event}\ndata: ${JSON.stringify(data)}\n\n`;
}

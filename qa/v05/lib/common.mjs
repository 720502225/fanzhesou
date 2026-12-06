// FanZheSou v0.5 QA shared utilities.
//
// Writes only under qa/v05/**. Never calls Zhihu/DeepSeek by itself.
//
// Differences from qa/v04/lib/common.mjs:
//   * v0.5 root/evidence paths;
//   * third PENDING status, so a zero-billable gate can honestly say
//     "saved real-run evidence not present yet" without faking a PASS;
//   * no WSL/Go-test helpers: the v0.5 gate does not run the Go toolchain
//     (it reads Go sources statically instead).

import fs from 'node:fs';
import path from 'node:path';
import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';

export const V05_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
export const PROJECT_ROOT = path.resolve(V05_ROOT, '..', '..');
export const WEB_DIR = path.join(PROJECT_ROOT, 'web');
export const EVIDENCE_DIR = path.join(V05_ROOT, 'evidence');
export const CONTRACT_VERSION = 'v0.5';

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

/** Recursive list of files under `dir` whose path/name passes `filter`. */
export function walkFiles(dir, filter = () => true) {
  const out = [];
  const visit = (current) => {
    let entries = [];
    try {
      entries = fs.readdirSync(current, { withFileTypes: true });
    } catch {
      return;
    }
    for (const entry of entries) {
      const full = path.join(current, entry.name);
      if (entry.isDirectory()) {
        if (entry.name === 'node_modules' || entry.name === '.git') continue;
        visit(full);
      } else if (entry.isFile() && filter(full, entry.name)) {
        out.push(full);
      }
    }
  };
  visit(dir);
  return out;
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

/**
 * Minimal suite runner with PASS / FAIL / PENDING.
 *
 * PENDING is deliberately NOT a pass: it records "cannot be decided with the
 * evidence present" (e.g. the authorized real run has not happened yet). The
 * gate exits non-zero only on FAIL, and the summary always prints the pending
 * count so a green run is never mistaken for a full signature.
 */
export class Suite {
  constructor(name, meta = {}) {
    this.name = name;
    this.meta = meta;
    this.startedAt = nowIso();
    this.startedMs = Date.now();
    this.items = [];
    this.artifacts = [];
  }

  // Extra fields go FIRST on purpose: a caller passing `{ status: 'complete' }`
  // must not overwrite the item's PASS/FAIL/PENDING status (that bug counted a
  // successful saved-evidence status check as a failure).
  pass(label, detail = null, extra = {}) {
    this.items.push({ ...extra, status: 'PASS', label, detail: detail === undefined ? null : detail });
    console.log(`PASS  ${label}${detail ? `  [${detail}]` : ''}`);
    return true;
  }

  fail(label, detail = null, extra = {}) {
    this.items.push({ ...extra, status: 'FAIL', label, detail: detail === undefined ? null : detail });
    console.log(`FAIL  ${label}${detail ? `  — ${detail}` : ''}`);
    return false;
  }

  pending(label, detail = null, extra = {}) {
    this.items.push({ ...extra, status: 'PENDING', label, detail: detail === undefined ? null : detail });
    console.log(`PENDING  ${label}${detail ? `  [${detail}]` : ''}`);
    return true;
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
    const counts = { total: this.items.length, pass: 0, fail: 0, pending: 0 };
    for (const item of this.items) {
      if (item.status === 'PASS') counts.pass += 1;
      else if (item.status === 'PENDING') counts.pending += 1;
      else counts.fail += 1;
    }
    return counts;
  }

  get failed() {
    return this.counts.fail > 0;
  }

  get pendingCount() {
    return this.counts.pending;
  }

  summary() {
    const counts = this.counts;
    return `${this.name}: ${counts.pass} passed, ${counts.fail} failed, ${counts.pending} pending (${Date.now() - this.startedMs}ms)`;
  }

  write(filename) {
    const file = path.join(EVIDENCE_DIR, filename || `results-${this.name}.json`);
    const payload = {
      suite: this.name,
      contract_version: CONTRACT_VERSION,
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

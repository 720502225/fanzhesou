// FanZheSou QA harness — shared utilities (independent of web/tests).
// Writes only under qa/evidence. Never prints secret values.

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

export const QA_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
export const PROJECT_ROOT = path.resolve(QA_ROOT, '..');
export const EVIDENCE_DIR = path.join(QA_ROOT, 'evidence');
export const WEB_DIR = path.join(PROJECT_ROOT, 'web');
export const DEFAULT_BASE = process.env.QA_BASE || 'http://127.0.0.1:8080';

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

export class AssertionError extends Error {}

export function assert(condition, message) {
  if (!condition) throw new AssertionError(message);
}

export function assertEqual(actual, expected, label) {
  if (actual !== expected) {
    throw new AssertionError(`${label}: expected ${JSON.stringify(expected)}, got ${JSON.stringify(actual)}`);
  }
}

export function assertDeepEqual(actual, expected, label) {
  const a = JSON.stringify(actual);
  const b = JSON.stringify(expected);
  if (a !== b) throw new AssertionError(`${label}: expected ${b}, got ${a}`);
}

// A small sequential suite recorder. Flow-critical helpers use must()/step(),
// independent checks use check()/checkStep().
export class Checks {
  constructor(name, meta = {}) {
    this.name = name;
    this.meta = meta;
    this.startedAt = nowIso();
    this.startedMs = Date.now();
    this.items = [];
    this.artifacts = [];
  }

  pass(label, detail) {
    this.items.push({ status: 'PASS', label, detail: detail ?? null, ms: Date.now() - this.startedMs });
    console.log(`PASS  ${label}${detail ? `  [${detail}]` : ''}`);
  }

  fail(label, error, detail) {
    const message = error instanceof Error ? error.message : String(error);
    this.items.push({ status: 'FAIL', label, detail: detail ?? message, ms: Date.now() - this.startedMs });
    console.log(`FAIL  ${label}  — ${message}`);
  }

  skip(label, reason) {
    this.items.push({ status: 'SKIP', label, detail: reason, ms: Date.now() - this.startedMs });
    console.log(`SKIP  ${label}  — ${reason}`);
  }

  check(condition, label, detail) {
    if (condition) this.pass(label, detail);
    else this.fail(label, new Error('assertion failed'), detail);
    return Boolean(condition);
  }

  must(condition, message) {
    if (!condition) throw new AssertionError(message);
  }

  step(label, fn) {
    try {
      const detail = fn();
      this.pass(label, detail);
      return true;
    } catch (error) {
      this.fail(label, error);
      return false;
    }
  }

  async stepAsync(label, fn) {
    try {
      const detail = await fn();
      this.pass(label, typeof detail === 'string' ? detail : undefined);
      return true;
    } catch (error) {
      this.fail(label, error);
      return false;
    }
  }

  addArtifact(file, note) {
    const p = path.isAbsolute(file) ? file : path.join(EVIDENCE_DIR, file);
    this.artifacts.push({ file: relPath(p), note: note || null });
    return p;
  }

  get counts() {
    const counts = { total: this.items.length, pass: 0, fail: 0, skip: 0 };
    for (const item of this.items) {
      if (item.status === 'PASS') counts.pass += 1;
      else if (item.status === 'FAIL') counts.fail += 1;
      else counts.skip += 1;
    }
    return counts;
  }

  get failed() {
    return this.counts.fail > 0;
  }

  summary() {
    const counts = this.counts;
    return `${this.name}: ${counts.pass} passed, ${counts.fail} failed, ${counts.skip} skipped (${Date.now() - this.startedMs}ms)`;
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

// Cookie jar good enough for the QA scenarios (HttpOnly cookies included because
// we parse Set-Cookie directly rather than relying on a browser).
export class CookieJar {
  constructor() {
    this.cookies = new Map();
  }

  setFromResponse(headers) {
    const setCookies =
      typeof headers.getSetCookie === 'function'
        ? headers.getSetCookie()
        : headers.get('set-cookie')
          ? [headers.get('set-cookie')]
          : [];
    for (const raw of setCookies) {
      const first = raw.split(';')[0];
      const eq = first.indexOf('=');
      if (eq <= 0) continue;
      const name = first.slice(0, eq).trim();
      const value = first.slice(eq + 1).trim();
      if (!name) continue;
      if (value === '' || /max-age=0/i.test(raw)) this.cookies.delete(name);
      else this.cookies.set(name, { value, raw });
    }
    return setCookies;
  }

  header() {
    return [...this.cookies.entries()].map(([name, entry]) => `${name}=${entry.value}`).join('; ');
  }

  get(name) {
    return this.cookies.get(name)?.value;
  }

  has(name) {
    return this.cookies.has(name);
  }

  raw(name) {
    return this.cookies.get(name)?.raw;
  }
}

export async function request(base, endpoint, options = {}) {
  const { method = 'GET', body, headers = {}, jar, timeoutMs = 20000, redirect = 'manual' } = options;
  const url = `${base.replace(/\/$/, '')}${endpoint}`;
  const finalHeaders = { Accept: 'application/json, text/event-stream, text/html;q=0.9, */*;q=0.8', ...headers };
  if (body !== undefined && !finalHeaders['Content-Type'] && !finalHeaders['content-type']) {
    finalHeaders['Content-Type'] = 'application/json';
  }
  if (jar) {
    const cookie = jar.header();
    if (cookie) finalHeaders.Cookie = cookie;
  }
  const response = await fetch(url, {
    method,
    headers: finalHeaders,
    body: body === undefined ? undefined : typeof body === 'string' ? body : JSON.stringify(body),
    redirect,
    signal: AbortSignal.timeout(timeoutMs),
  });
  if (jar) jar.setFromResponse(response.headers);
  const text = await response.text();
  let json = null;
  if ((response.headers.get('content-type') || '').includes('application/json')) {
    try {
      json = JSON.parse(text);
    } catch {
      json = null;
    }
  }
  return {
    url,
    status: response.status,
    headers: response.headers,
    contentType: response.headers.get('content-type') || '',
    text,
    json,
    setCookies: response.headers.getSetCookie ? response.headers.getSetCookie() : [],
  };
}

export function parseSseFrames(text) {
  // Parse a complete SSE payload (used for fixtures / buffered evidence).
  const frames = [];
  for (const block of text.split(/\r?\n\r?\n/)) {
    if (!block.trim()) continue;
    const frame = { event: 'message', data: null, comments: [], raw: block };
    const dataLines = [];
    for (const line of block.split(/\r?\n/)) {
      if (line.startsWith(':')) frame.comments.push(line.slice(1).trim());
      else if (line.startsWith('event:')) frame.event = line.slice(6).trim();
      else if (line.startsWith('data:')) dataLines.push(line.slice(5).trim());
    }
    if (dataLines.length) {
      const raw = dataLines.join('\n');
      try {
        frame.data = JSON.parse(raw);
      } catch {
        frame.data = raw;
      }
    }
    frames.push(frame);
  }
  return frames;
}

// Streaming SSE reader used by the (gated) real search/simulate tests.
export async function readSseResponse(response, onFrame, options = {}) {
  const decoder = new TextDecoder();
  const timeoutMs = options.timeoutMs || 180000;
  const started = Date.now();
  let buffer = '';
  const frames = [];
  const reader = response.body.getReader();
  try {
    for (;;) {
      if (Date.now() - started > timeoutMs) throw new Error(`SSE timeout after ${timeoutMs}ms`);
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      let idx;
      while ((idx = buffer.search(/\r?\n\r?\n/)) >= 0) {
        const block = buffer.slice(0, idx);
        buffer = buffer.slice(idx + (buffer[idx] === '\r' ? 4 : 2));
        if (!block.trim()) continue;
        const frame = { event: 'message', data: null, comments: [], raw: block, at_ms: Date.now() - started };
        const dataLines = [];
        for (const line of block.split(/\r?\n/)) {
          if (line.startsWith(':')) frame.comments.push(line.slice(1).trim());
          else if (line.startsWith('event:')) frame.event = line.slice(6).trim();
          else if (line.startsWith('data:')) dataLines.push(line.slice(5).trim());
        }
        if (dataLines.length) {
          const raw = dataLines.join('\n');
          try {
            frame.data = JSON.parse(raw);
          } catch {
            frame.data = raw;
          }
        }
        frames.push(frame);
        if (onFrame) await onFrame(frame);
      }
    }
  } finally {
    reader.releaseLock();
  }
  return frames;
}

export function fileSize(p) {
  try {
    return fs.statSync(p).size;
  } catch {
    return 0;
  }
}

export function walkFiles(root, options = {}) {
  const { skipDirs = [], skipExt = [], maxBytes = 8 * 1024 * 1024 } = options;
  const out = [];
  const stack = [root];
  while (stack.length) {
    const dir = stack.pop();
    let entries;
    try {
      entries = fs.readdirSync(dir, { withFileTypes: true });
    } catch {
      continue;
    }
    for (const entry of entries) {
      const full = path.join(dir, entry.name);
      if (entry.isDirectory()) {
        if (skipDirs.includes(entry.name)) continue;
        stack.push(full);
      } else if (entry.isFile()) {
        if (skipExt.some((ext) => entry.name.toLowerCase().endsWith(ext))) continue;
        let stat;
        try {
          stat = fs.statSync(full);
        } catch {
          continue;
        }
        if (stat.size > maxBytes) continue;
        out.push(full);
      }
    }
  }
  return out;
}

export function readTextSafe(file, maxBytes = 8 * 1024 * 1024) {
  try {
    if (fs.statSync(file).size > maxBytes) return null;
    return fs.readFileSync(file, 'utf8');
  } catch {
    return null;
  }
}

export function mask(value) {
  if (!value) return '';
  if (value.length <= 6) return '***';
  return `${value.slice(0, 3)}…${value.slice(-2)} (len=${value.length})`;
}

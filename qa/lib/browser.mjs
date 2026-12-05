// Playwright resolution + local static server for mock-mode UI QA.
// The harness never edits web/; it only serves it read-only and drives Chromium.

import http from 'node:http';
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';
import { EVIDENCE_DIR, WEB_DIR, relPath } from './util.mjs';

const require = createRequire(import.meta.url);

export function loadPlaywright() {
  const candidates = [
    process.env.QA_PLAYWRIGHT_MODULE,
    process.env.PLAYWRIGHT_MODULE,
    'D:/projects/zhiparry/tools/browser/node_modules/playwright-core',
    'playwright-core',
    'playwright',
  ].filter(Boolean);
  const errors = [];
  for (const candidate of candidates) {
    try {
      const mod = require(candidate);
      if (mod && mod.chromium) return mod;
    } catch (error) {
      errors.push(`${candidate}: ${error.message}`);
    }
  }
  throw new Error(`Playwright not found. Tried:\n${errors.join('\n')}`);
}

export function findChromium(chromium) {
  const localAppData = process.env.LOCALAPPDATA || path.join(process.env.USERPROFILE || '', 'AppData', 'Local');
  const cached = [];
  try {
    const base = path.join(localAppData, 'ms-playwright');
    for (const entry of fs.readdirSync(base)) {
      if (!entry.startsWith('chromium-')) continue;
      const exe = path.join(base, entry, 'chrome-win64', 'chrome.exe');
      if (fs.existsSync(exe)) cached.push(exe);
    }
  } catch {
    /* ignore */
  }
  const candidates = [
    process.env.QA_CHROME_PATH,
    process.env.CHROME_PATH,
    (() => {
      try {
        return chromium.executablePath();
      } catch {
        return null;
      }
    })(),
    ...cached.reverse(),
    'C:/Program Files/Google/Chrome/Application/chrome.exe',
    'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',
  ].filter(Boolean);
  return candidates.find((candidate) => fs.existsSync(candidate)) || null;
}

const MIME = {
  '.html': 'text/html; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.mjs': 'text/javascript; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.webp': 'image/webp',
  '.ico': 'image/x-icon',
  '.woff2': 'font/woff2',
};

export function startStaticServer(root = WEB_DIR) {
  const server = http.createServer((req, res) => {
    try {
      const url = new URL(req.url, 'http://127.0.0.1');
      let requestPath = decodeURIComponent(url.pathname);
      if (requestPath === '/') requestPath = '/index.html';
      const filePath = path.resolve(root, `.${requestPath}`);
      if (!filePath.startsWith(root + path.sep) && filePath !== root) {
        res.writeHead(403);
        res.end('forbidden');
        return;
      }
      if (!fs.existsSync(filePath) || !fs.statSync(filePath).isFile()) {
        res.writeHead(404, { 'Content-Type': 'text/plain; charset=utf-8' });
        res.end('not found');
        return;
      }
      res.writeHead(200, {
        'Content-Type': MIME[path.extname(filePath).toLowerCase()] || 'application/octet-stream',
        'Cache-Control': 'no-store',
      });
      fs.createReadStream(filePath).pipe(res);
    } catch (error) {
      res.writeHead(500, { 'Content-Type': 'text/plain; charset=utf-8' });
      res.end(String(error));
    }
  });
  return new Promise((resolve) => {
    server.listen(0, '127.0.0.1', () => {
      const { port } = server.address();
      resolve({ server, base: `http://127.0.0.1:${port}` });
    });
  });
}

export async function launchBrowser(playwright) {
  const executablePath = findChromium(playwright.chromium);
  const browser = await playwright.chromium.launch({
    headless: true,
    executablePath: executablePath || undefined,
    args: ['--no-sandbox', '--disable-dev-shm-usage'],
  });
  return { browser, executablePath };
}

export function collectDiagnostics(page) {
  const diag = {
    consoleErrors: [],
    pageErrors: [],
    failedRequests: [],
    externalRequests: [],
    responses: [],
  };
  page.on('console', (message) => {
    if (message.type() === 'error') diag.consoleErrors.push(message.text());
  });
  page.on('pageerror', (error) => diag.pageErrors.push(error.message));
  page.on('requestfailed', (request) => {
    if (!request.url().startsWith('data:')) {
      diag.failedRequests.push(`${request.method()} ${request.url()} :: ${request.failure()?.errorText || 'failed'}`);
    }
  });
  page.on('request', (request) => {
    const url = request.url();
    if (!url.startsWith('http://') && !url.startsWith('https://')) return;
    let host = '';
    try {
      host = new URL(url).hostname;
    } catch {
      return;
    }
    if (host !== '127.0.0.1' && host !== 'localhost') diag.externalRequests.push(url);
  });
  page.on('response', (response) => {
    if (!response.url().startsWith('data:')) {
      diag.responses.push({ url: response.url(), status: response.status(), type: response.request().resourceType() });
    }
  });
  return diag;
}

export function assertCleanDiagnostics(diag, checks, label, options = {}) {
  const { allowExternal = false, allowFailed = [] } = options;
  checks.check(diag.consoleErrors.length === 0, `${label}: no console errors`, diag.consoleErrors.slice(0, 3).join(' | '));
  checks.check(diag.pageErrors.length === 0, `${label}: no uncaught page errors`, diag.pageErrors.slice(0, 3).join(' | '));
  const unexpectedFailed = diag.failedRequests.filter((line) => !allowFailed.some((needle) => line.includes(needle)));
  checks.check(unexpectedFailed.length === 0, `${label}: no failed network requests`, unexpectedFailed.slice(0, 3).join(' | '));
  if (!allowExternal) {
    checks.check(diag.externalRequests.length === 0, `${label}: no external network requests`, diag.externalRequests.slice(0, 3).join(' | '));
  }
}

export async function screenshot(page, checks, name, options = {}) {
  const { fullPage = false, note } = options;
  const file = path.join(EVIDENCE_DIR, name);
  await page.screenshot({ path: file, fullPage, animations: 'disabled' });
  checks.addArtifact(file, note);
  console.log(`SHOT  ${relPath(file)}`);
  return file;
}

export async function noHorizontalOverflow(page) {
  return page.evaluate(() => {
    const doc = document.documentElement;
    return {
      scrollWidth: doc.scrollWidth,
      clientWidth: doc.clientWidth,
      bodyScrollWidth: document.body ? document.body.scrollWidth : 0,
      viewport: window.innerWidth,
    };
  });
}

export function overflowOk(sizes) {
  return sizes.scrollWidth <= sizes.clientWidth + 1 && sizes.bodyScrollWidth <= sizes.clientWidth + 1;
}

export function installSidecarStub(context) {
  return context.addInitScript(() => {
    window.__fzsSidecarCalls = [];
    window.__fzsSidecarFocus = 0;
    const originalOpen = window.open;
    window.open = function fzsSidecarStub(url, name, features) {
      window.__fzsSidecarCalls.push({
        url: String(url || ''),
        name: String(name || ''),
        features: String(features || ''),
        at: Date.now(),
      });
      return {
        closed: false,
        focus() {
          window.__fzsSidecarFocus += 1;
        },
        location: { href: String(url || '') },
      };
    };
    void originalOpen;
  });
}

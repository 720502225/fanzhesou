#!/usr/bin/env node
/**
 * FanZheSou web static contract checks.
 *
 * No dependencies, no network. Run from anywhere:
 *   node web/tests/check_static.mjs
 */
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const webRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const passes = [];
const failures = [];

function check(condition, label, detail = '') {
  if (condition) passes.push(label);
  else failures.push(detail ? `${label} — ${detail}` : label);
}

const REVIEW_WORD_RE = /(测评|评测|推荐|排行榜|选购指南|横评|实测|对比|闭眼入|保姆级|种草|导购)/;

function read(relativePath) {
  const full = path.join(webRoot, relativePath);
  if (!fs.existsSync(full)) {
    failures.push(`missing file: ${relativePath}`);
    return '';
  }
  return fs.readFileSync(full, 'utf8');
}

const files = {
  html: read('index.html'),
  css: read('styles.css'),
  app: read('app.js'),
  mock: read('mock.js'),
  readme: read('README.md'),
  smoke: read('tests/smoke.mjs'),
};

const productFiles = {
  'index.html': files.html,
  'styles.css': files.css,
  'app.js': files.app,
  'mock.js': files.mock,
};

/* ---------------------------------------------------------------------------
   Files and shell
   ------------------------------------------------------------------------- */

for (const name of ['index.html', 'styles.css', 'app.js', 'mock.js', 'README.md']) {
  check(fs.existsSync(path.join(webRoot, name)), `file exists: ${name}`);
}
check(fs.existsSync(path.join(webRoot, 'tests/check_static.mjs')), 'file exists: tests/check_static.mjs');
check(fs.existsSync(path.join(webRoot, 'tests/smoke.mjs')), 'file exists: tests/smoke.mjs');

check(/^<!doctype html>/i.test(files.html.trim()), 'HTML starts with doctype');
check(/<html[^>]*lang="zh-CN"/i.test(files.html), 'HTML language is zh-CN');
check(/<meta[^>]*name="viewport"[^>]*width=device-width/i.test(files.html), 'responsive viewport meta');
check(/<meta[^>]*name="theme-color"[^>]*#FAF9F5/i.test(files.html), 'theme-color is warm canvas');
check(/<title>[^<]*反着搜[^<]*<\/title>/i.test(files.html), 'document title names the product');
check(/先看后悔，再做决定/.test(files.html), 'tagline 先看后悔，再做决定 is present');
check(/<main[^>]*id="main"/i.test(files.html), 'semantic main landmark');
check(/class="skip-link"/.test(files.html), 'skip link exists');
check(/<script[^>]*type="module"[^>]*src="app\.js"/i.test(files.html), 'app.js is loaded as a module');
check(/<link[^>]*rel="stylesheet"[^>]*href="styles\.css"/i.test(files.html), 'local stylesheet only');

/* ---------------------------------------------------------------------------
   Required stable IDs (shell) and dynamic hooks
   ------------------------------------------------------------------------- */

const requiredShellIds = [
  'app-header',
  'brand-link',
  'main-nav',
  'nav-home',
  'nav-archive',
  'nav-community',
  'quota-chip',
  'key-button',
  'auth-chip',
  'main',
  'workbench',
  'view-root',
  'split-divider',
  'reader',
  'reader-title',
  'reader-count',
  'reader-meta',
  'reader-source-chip',
  'reader-sidecar-open',
  'reader-sidecar-label',
  'reader-prev',
  'reader-next',
  'reader-close',
  'direct-sidecar-toggle',
  'reader-announcer',
  'sheet-backdrop',
  'key-dialog',
  'key-form',
  'key-input',
  'key-save',
  'key-cancel',
  'key-clear',
  'key-reveal',
  'key-dialog-status',
  'quota-dialog',
  'quota-message',
  'quota-open-key',
  'quota-dismiss',
  'quota-close',
  'account-dialog',
  'account-summary',
  'logout-button',
  'toast-region',
  'mock-banner',
];

const htmlIds = new Set(Array.from(files.html.matchAll(/\bid="([^"]+)"/g), (match) => match[1]));
for (const id of requiredShellIds) check(htmlIds.has(id), `shell id present: #${id}`);
const allHtmlIds = Array.from(files.html.matchAll(/\bid="([^"]+)"/g), (match) => match[1]);
check(allHtmlIds.length === new Set(allHtmlIds).size, 'no duplicate id declarations in index.html');

const requiredDynamicIds = [
  'composer-form',
  'composer-input',
  'composer-submit',
  'clarify-form',
  'clarify-submit',
  'stop-search',
  'retry-search',
  'evidence-slot',
  'reader-sidecar-open',
  'to-future',
  'chat-input',
  'chat-send',
  'feedback-form',
  'standalone-feedback-form',
  'outcome-dissuaded',
  'outcome-committed',
  'quota-dialog',
];
for (const id of requiredDynamicIds) {
  check(
    files.app.includes(`'${id}'`) || files.app.includes(`"${id}"`) || files.app.includes(id),
    `dynamic hook exists in app.js: ${id}`,
  );
}

check(/type="password"/.test(files.html), 'DeepSeek key field is a password input');
check(/autocomplete="off"/.test(files.html), 'key field disables autocomplete');
check(/aria-labelledby="key-dialog-title"/.test(files.html), 'key dialog has labelled heading');
check(/aria-labelledby="quota-dialog-title"/.test(files.html), 'quota dialog has labelled heading');
check(/role="separator"/.test(files.html), 'split divider has separator role');
check(/aria-orientation="vertical"/.test(files.html), 'split divider orientation is declared');
check(/inert/.test(files.html), 'closed reader starts inert');
check(/aria-live="polite"/.test(files.html), 'live region present');

/* ---------------------------------------------------------------------------
   Visual tokens
   ------------------------------------------------------------------------- */

const tokens = ['#FAF9F5', '#F4F3EE', '#FFFFFF', '#141413', '#D97757', '#DEDCD1'];
for (const token of tokens) {
  check(
    new RegExp(token.replace('#', '#'), 'i').test(files.css),
    `palette token present in CSS: ${token}`,
  );
}
check(/(?:--accent:\s*#D97757)/i.test(files.css), 'terracotta is the accent token');
check((files.css.match(/#D97757/gi) || []).length === 1, 'terracotta hex is defined once, not sprayed across the UI');
check((files.css.match(/#FAF9F5/gi) || []).length === 1, 'canvas hex is defined once');
check(/--font-serif[\s\S]{0,220}Source Serif 4/.test(files.css), 'serif reading stack includes Source Serif 4');
check(/Noto Serif SC/.test(files.css) && /Songti SC|STSong|SimSun/.test(files.css), 'CJK serif local fallbacks included');
check(/--font-mono[\s\S]{0,160}monospace/.test(files.css), 'mono stack for citations');
check(/--reading-width:\s*760px/.test(files.css), 'single centered reading column is 760px');
check(/border-radius:\s*var\(--radius-lg\)/.test(files.css), 'composer/card large radius token used');
check(/--radius-lg:\s*16px/.test(files.css), '16px radius token for composer/reader');
check(/box-shadow:\s*var\(--shadow-card\)/.test(files.css), 'soft card shadow is used');
check(!/linear-gradient|radial-gradient|conic-gradient/i.test(files.css), 'no gradients');
check(!/background-image\s*:\s*url\(/i.test(files.css), 'no background image / poster cards');
check(!/@font-face/i.test(files.css), 'no downloaded font faces');
check((files.css.match(/--accent-soft/g) || []).length > 0, 'accent is used only as a small soft surface');

/* ---------------------------------------------------------------------------
   No external resources / no embedded frames / opener preserved
   ------------------------------------------------------------------------- */

const forbiddenFrameToken = 'if' + 'rame';
const forbiddenOpenerTokens = ['no' + 'opener', 'noreferrer', 'opener' + ' = null', 'opener' + '=null'];
for (const [name, content] of Object.entries(productFiles)) {
  check(!new RegExp(`<${forbiddenFrameToken}`, 'i').test(content), `no embedded frame element in ${name}`);
  for (const token of forbiddenOpenerTokens) {
    check(!content.includes(token), `no opener-cutting token (${token.replace(/noopener/, 'opener-cut')}) in ${name}`);
  }
  check(!/<script[^>]+src=["']https?:\/\//i.test(content), `no external script in ${name}`);
  check(!/<link[^>]+href=["']https?:\/\//i.test(content), `no external stylesheet in ${name}`);
}

check(!/@import/i.test(files.css), 'CSS has no @import');
check(!/url\(\s*["']?https?:\/\//i.test(files.css), 'CSS has no remote url()');
check(!/cdn\.|unpkg|jsdelivr|cdnjs|fonts\.googleapis|fonts\.gstatic/i.test(Object.values(productFiles).join('\n')), 'no CDN/webfont hosts referenced');
check(!/<img\b/i.test(files.html), 'no image/poster markup in the shell');
check(!/\b(window|document)\.write\(/.test(files.app), 'no document.write');
check(!/innerHTML|outerHTML|insertAdjacentHTML/.test(files.app + files.mock), 'no HTML-string injection APIs');
check(!/target\s*=\s*["']_blank/i.test(files.html + files.app), 'no raw target=_blank links');
check(/window\.open\(/.test(files.app), 'sidecar uses window.open');
check(files.app.includes("'fanzhesou_zhihu_sidecar'"), 'sidecar uses the required named window');
check(/screen\.availWidth/.test(files.app) && /screen\.availHeight/.test(files.app), 'sidecar positions with screen.avail*');
check(/resizable=yes/.test(files.app) && /scrollbars=yes/.test(files.app), 'sidecar feature string includes resizable/scrollbars');
check(/isZhihuHost|zhihu\.com/i.test(files.app), 'Zhihu host validation exists');
check(/url\.protocol !== 'https:'/.test(files.app), 'sidecar requires https');
check(/function cleanZhihuUrl/.test(files.app), 'Zhihu clean URL helper exists');
check(/fzs\.sidecar\.direct/.test(files.app), 'direct sidecar toggle is persisted');
check(files.app.includes('在右侧附属窗口打开知乎原页（保持登录态）'), 'required sidecar button copy exists');

/* ---------------------------------------------------------------------------
   API contract surface
   ------------------------------------------------------------------------- */

for (const endpoint of [
  '/hot-decisions',
  '/decisions/clarify',
  '/search`',
  '/simulate`',
  '/outcome`',
  '/feedback',
  '/decisions?limit=20',
  '/quota/me',
  '/auth/me',
  '/auth/logout',
]) {
  check(files.app.includes(endpoint), `API surface present: ${endpoint}`);
}
check(/X-DeepSeek-Key/.test(files.app), 'X-DeepSeek-Key header name present');
check(/headers\['X-DeepSeek-Key'\]\s*=\s*state\.key/.test(files.app), 'key is attached as a request header');
check(/localStorage\.setItem\(STORAGE\.key/.test(files.app), 'key persists in localStorage');
check(files.app.includes("key: 'fzs.deepseekKey'"), 'key storage key is explicit');
check(!/deepseek[_ -]?key\s*[=:]/i.test(files.app), 'no DeepSeek key URL/body parameter pattern');
check(/type: 'password'|type: 'password'/.test(files.app) || /keyInput\.type = 'password'/.test(files.app), 'key input is reset to password');
check(/new EventSource/.test(files.app) === false, 'SSE uses fetch streaming, not EventSource (POST body + headers)');
for (const event of ['meta', 'stage', 'dataset', 'evidence', 'regret', 'exit_cost', 'done', 'error', 'token']) {
  check(files.app.includes(`'${event}'`), `SSE event handled: ${event}`);
}
check(/free_quota_exceeded/.test(files.app), '402 quota code handled');
check(/402/.test(files.app), 'HTTP 402 path exists');
check(files.app.includes('2 次免费体验已用完'), 'canonical quota message is present');
check(/credentials: 'same-origin'/.test(files.app), 'anonymous cookie identity uses same-origin credentials');
check(/AbortController/.test(files.app), 'AbortController used for cancellation');
check(/abortSearch|abortChat/.test(files.app), 'abort cleanup helpers exist');
check(/function openEvidence/.test(files.app) && /function closeReader/.test(files.app) && /isSplitAvailable/.test(files.app), 'reader state is managed');
check(/250ms/.test(files.css), 'split transition is 250ms');

/* ---------------------------------------------------------------------------
   Accessibility / motion / responsive
   ------------------------------------------------------------------------- */

check(/@media \(max-width: 899px\)/.test(files.css), 'no-split breakpoint at 899px');
check(/@media \(max-width: 400px\)/.test(files.css), 'explicit 400px layout');
check(/reader\.is-sheet-open/.test(files.css), 'mobile reader overlay sheet styles exist');
check(/prefers-reduced-motion/.test(files.css), 'reduced motion media query exists');
check(/prefers-contrast/.test(files.css), 'high contrast media query exists');
check(/aria-pressed/.test(files.app), 'choice chips expose aria-pressed');
check(/aria-current/.test(files.app), 'navigation exposes aria-current');
check(/aria-modal/.test(files.app), 'mobile reader sheet becomes modal');
check(/inert\s*=\s*true|\.inert = true/.test(files.app), 'background inert handling exists');
check(/focus\(\{ preventScroll: true \}\)|focus\(\{preventScroll:true\}\)/.test(files.app), 'focus restoration moves without scrolling');
check(/Escape/.test(files.app), 'Escape closes the reader/sheet');
check(/keydown/.test(files.app) && /ArrowLeft/.test(files.app), 'divider supports arrow-key resizing');
check(/overflow-wrap:\s*anywhere/.test(files.css), 'long text wrapping guard');
check(/@media \(max-width: 760px\)/.test(files.css), 'mobile header/content layout at 760px');
check(/@media \(max-width: 560px\)/.test(files.css), 'narrow layout at 560px');

/* ---------------------------------------------------------------------------
   Mock harness
   --------------------------------------------------------------------------- */

check(/bootParams\.get\('mock'\) === '1'/.test(files.app), 'mock mode gated to exact ?mock=1');
check(/await import\('\.\/mock\.js'\)/.test(files.app), 'mock.js imported only by that gate');
check(/window\.__FZS_MOCK__/.test(files.mock), 'mock exposes a namespaced handle');
check(/Mock mode blocks external network requests\./.test(files.mock), 'mock refuses external fetches');
check(/sseResponse/.test(files.mock) && /ReadableStream/.test(files.mock), 'mock simulates SSE with a readable stream');
check(files.mock.includes('由利') && files.mock.includes('扫地机器人'), 'mock contains realistic Yola/robot-vacuum data');
check(files.mock.includes('content_text') && files.mock.includes('comments'), 'mock evidences include reader fields');
check(/402/.test(files.mock) && /QUOTA_MESSAGE/.test(files.mock), 'mock has 402 quota path');
check(/X-DeepSeek-Key/.test(files.mock), 'mock recognizes BYOK header');
check(/requestLog/.test(files.mock), 'mock records header/body/url key booleans for verification');
check(/演示模式/.test(files.app), 'mock banner copy is explicit in the app shell');
check(!/XMLHttpRequest/.test(files.mock), 'mock uses fetch interception only');
check(!/fetch\(\s*["']https?:\/\//.test(files.mock), 'mock performs no external fetch');

/* ---------------------------------------------------------------------------
   v0.3 evidence cards / quote reader / decision pool
   ------------------------------------------------------------------------- */

check(files.app.includes('const MAX_EVIDENCE = 3'), 'v0.3 evidence cap is exactly 3');
check(/\.slice\(0,\s*MAX_EVIDENCE\)/.test(files.app), 'evidence normalization slices to the 3-card cap');
check(/source_kind/.test(files.app) && /highlight_quote/.test(files.app), 'v0.3 source_kind and highlight_quote are parsed');
check(/function normalizeQuote/.test(files.app), 'quotes are normalized to one line');
check(/QUOTE_FALLBACK/.test(files.app), 'missing quote has one explicit fallback');
check(!/class:\s*'card-summary'/.test(files.app), 'evidence cards never render summary paragraphs');
check(!/card\.summary\s*\?/.test(files.app), 'summary is never conditionally rendered as a card body');
check(!/reader-highlight/.test(files.app), 'reader no longer shows the old summary blockquote');
check(!/class:\s*'card-foot'/.test(files.app), 'cards only carry metadata/title/quote');
check(files.css.includes('.card-quote'), 'quote card style exists');
check(/\.card-quote[\s\S]{0,420}-webkit-line-clamp:\s*2/.test(files.css), 'card quote clamps to 2 lines (webkit)');
check(/\.card-quote[\s\S]{0,420}\n\s*line-clamp:\s*2/.test(files.css), 'card quote clamps to 2 lines (standard)');
check(/\.card-quote[\s\S]{0,420}border-left:\s*2px solid var\(--accent\)/.test(files.css), 'card quote has a 2px terracotta rule');
check(/\.card-quote[\s\S]{0,420}font-family:\s*var\(--font-serif\)/.test(files.css), 'card quote uses the warm serif stack');
check(/function displayQuote/.test(files.app), 'card body renders exactly one quote');
check(
  files.app.includes('知乎真实吐槽') && files.app.includes('知乎高赞评论') && files.app.includes('外站反馈'),
  'v0.3 source labels exist',
);
check(/card-meta-line/.test(files.app) && /card-meta-line/.test(files.css), 'small gray metadata line exists');
check(/function evidenceHost/.test(files.app), 'external metadata shows the host');
check(/REVIEW_TITLE_RE/.test(files.app) && /function displayEvidenceTitle/.test(files.app), 'review/ad titles are guarded out of the UI');
check(
  /scrollIntoView\(\{\s*block:\s*'center',\s*behavior:\s*'smooth'\s*\}\)/.test(files.app),
  'reader centers the quote with a smooth scroll',
);
check(/mark\.fzs-quote-flash/.test(files.css) && /@keyframes fzsFlash/.test(files.css), 'quote flash mark and keyframes exist');
check(/animation:\s*fzsFlash[^;]*\s2;/.test(files.css), 'quote flashes exactly twice, then settles');
check(/#:~:text=/.test(files.app), 'sidecar URL uses a text fragment');
check(
  /function buildTextFragmentUrl/.test(files.app) && /encodeURIComponent\(snippet\)/.test(files.app),
  'text fragment is encoded from a clean snippet',
);
check(
  /function textFragmentSnippet/.test(files.app) && /length < 12/.test(files.app) && /slice\(0, 24\)/.test(files.app),
  'fragment snippet is 12–24 chars',
);
check(
  /const name = zhihu \? SIDECAR_NAME : SOURCE_SIDECAR_NAME/.test(files.app),
  'text-fragment sidecar reuses the named windows',
);
check(
  /const rightHalf = availLeft \+ Math\.round\(availWidth \* 0\.5\)/.test(files.app),
  'sidecar targets the right half of screen.avail*',
);
check(!/noopener|noreferrer/.test(files.app), 'sidecar keeps the opener relationship');
check(/fzs\.sidecar\.direct/.test(files.app), 'sidecar preference persists in localStorage');
for (const label of ['消费大件', '职业升学', '技术选型', '生活大事', '真实回访']) {
  check(files.app.includes(label), `home pool category: ${label}`);
}
check(/HOME_CATEGORIES/.test(files.app) && /FALLBACK_POOL/.test(files.app), 'category groups + curated fallback exist');
check(
  /function homeCategoryKey/.test(files.app) && /state\.hot\.degraded/.test(files.app),
  'hot items use the API category with an honest degraded state',
);
check(/pool-group/.test(files.app) && /pool-group/.test(files.css), 'four category groups are rendered and styled');
check(/pinned-item/.test(files.app) && /pinned-item/.test(files.css), 'real-feedback topics are pinned');
check(
  /没有原句就不放卡片，也不拿摘要凑数/.test(files.app),
  'empty evidence renders an honest empty state, not fake cards',
);

const mockCards = files.mock.slice(files.mock.indexOf('const SEED_CARDS = ['), files.mock.indexOf('const SEED_REGRET = ['));
check((mockCards.match(/\bn:\s*[123],/g) || []).length === 3, 'mock has exactly 3 evidence cards');
check(
  /source_kind:\s*'zhihu_argument'/.test(mockCards) &&
    /source_kind:\s*'zhihu_comment'/.test(mockCards) &&
    /source_kind:\s*'global'/.test(mockCards),
  'mock cards cover argument, comment rescue and global sources',
);
check((mockCards.match(/\bquote:\s*'/g) || []).length === 3, 'every mock card carries one quote');
const mockTitles = Array.from(mockCards.matchAll(/\btitle:\s*'([^']*)'/g), (match) => match[1]);
check(
  mockTitles.length === 3 &&
    mockTitles.every((title) => !REVIEW_WORD_RE.test(title)),
  'mock card titles are real-regret, not review titles',
);
check(
  Array.from(mockCards.matchAll(/\bcontent_text:\s*'/g)).length === 3,
  'every mock card keeps real body content for the reader',
);
check(/category:\s*'feedback'/.test(files.mock), 'mock hot pool pins real-feedback topics');
for (const category of ['purchase', 'career', 'tech', 'life']) {
  check(new RegExp(`category:\\s*'${category}'`).test(files.mock), `mock hot pool has ${category} items`);
}
check(
  /buildSearchPayload\(\{ empty: MOCK_PARAMS\.get\('empty'\) === '1' \}\)/.test(files.mock),
  'mock can simulate empty evidence honestly',
);
check(/SEED_DATASET_EMPTY/.test(files.mock), 'empty evidence also carries an empty dataset');

/* ---------------------------------------------------------------------------
   README and state mapping
   ------------------------------------------------------------------------- */

for (const route of ['#/home', '#/clarify/new', '#/clarify/:decisionId', '#/search/:decisionId', '#/future/:decisionId', '#/archive', '#/community']) {
  check(files.readme.includes(route), `README maps route ${route}`);
}
check(/X-DeepSeek-Key/.test(files.readme), 'README documents key transport');
check(/fanzhesou_zhihu_sidecar/.test(files.readme), 'README documents sidecar name');
check(/mock=1/.test(files.readme), 'README documents mock mode');
check(/Integration assumptions/i.test(files.readme), 'README carries integration assumptions');
check(/not been|not yet|pending/i.test(files.readme), 'README does not claim finished backend integration');
check(/check_static\.mjs/.test(files.readme) && /smoke\.mjs/.test(files.readme), 'README documents tests');

/* ---------------------------------------------------------------------------
   Report
   ------------------------------------------------------------------------- */

console.log('');
console.log('FanZheSou web static checks');
console.log('────────────────────────────');
for (const pass of passes) console.log('PASS  ' + pass);
if (failures.length) {
  console.log('');
  for (const failure of failures) console.log('FAIL  ' + failure);
  console.log('');
  console.log(`RESULT: ${passes.length} passed, ${failures.length} failed`);
  process.exit(1);
}
console.log('');
console.log(`RESULT: ${passes.length} passed, 0 failed`);

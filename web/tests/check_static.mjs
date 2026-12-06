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

const REVIEW_WORD_RE = /(深度体验|体验报告|首选|选购建议|选购推荐|天梯图|测评|评测|推荐|排行榜|选购指南|横评|实测|对比|闭眼入|保姆级|种草|导购)/;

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
  'welcome-button',
  'welcome-dialog',
  'welcome-oauth-slot',
  'welcome-key-input',
  'welcome-key-reveal',
  'welcome-key-save',
  'welcome-key-status',
  'welcome-free',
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
  'top-regret-slot',
  'quote-slot',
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
check(/aria-labelledby="welcome-title"/.test(files.html), 'welcome dialog has labelled heading');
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
check(
  files.app.includes('免费体验已用完') &&
    files.app.includes('不占免费次数') &&
    files.app.includes('知乎检索仍使用站方额度'),
  'canonical quota message is present',
);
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

check(files.app.includes('const MAX_EVIDENCE = 8'), 'v0.4 display cap is 8 (buy<=6/compare<=8)');
check(/\.slice\(0,\s*MAX_EVIDENCE\)/.test(files.app), 'evidence normalization slices to the display cap');
check(/source_kind/.test(files.app) && /highlight_quote/.test(files.app), 'v0.3 source_kind and highlight_quote are parsed');
check(/evidence_id/.test(files.app) && /source_id/.test(files.app), 'v0.4 atomic evidence/source ids are parsed');
check(/function normalizeQuote/.test(files.app), 'quotes are normalized to one line');
check(/QUOTE_FALLBACK/.test(files.app), 'missing quote has one explicit fallback');
check(!/class:\s*'card-summary'/.test(files.app), 'evidence cards never render summary paragraphs');
check(!/card\.summary\s*\?/.test(files.app), 'summary is never conditionally rendered as a card body');
check(!/reader-highlight/.test(files.app), 'reader no longer shows the old summary blockquote');
check(!/class:\s*'card-foot'/.test(files.app), 'cards only carry metadata/title/quote');
check(files.css.includes('.card-quote'), 'quote card style exists');
check(!/\.card-quote \{[\s\S]{0,520}line-clamp/.test(files.css), 'v0.5 card quote is never line-clamped');
check(!/\.card-quote \{[\s\S]{0,520}-webkit-box/.test(files.css), 'v0.5 card quote is not a clipped -webkit-box');
check(/\.card-quote \{[\s\S]{0,520}font-size:\s*16\.5px/.test(files.css), 'v0.5 quote is full-size 16.5px serif');
check(/\.card-quote \{[\s\S]{0,520}border-left:\s*2px solid var\(--accent\)/.test(files.css), 'card quote has a 2px terracotta rule');
check(/\.card-quote \{[\s\S]{0,520}font-family:\s*var\(--font-serif\)/.test(files.css), 'card quote uses the warm serif stack');
check(/\.card-quote \{[\s\S]{0,520}color:\s*var\(--text\)/.test(files.css), 'card quote uses the ink text color (#141413)');
check(/function displayQuote/.test(files.app), 'card body renders exactly one quote');
check(
  files.app.includes('知乎真实吐槽') && files.app.includes('知乎高赞评论') && files.app.includes('外站反馈'),
  'v0.3 source labels exist',
);
check(
  /--text-warm:\s*#5E5D59/.test(files.css) &&
    /\.card-source \{[\s\S]{0,300}color:\s*var\(--text-warm\)/.test(files.css) &&
    /\.card-source \{[\s\S]{0,300}font-size:\s*12\.5px/.test(files.css) &&
    /\.card-source \{[\s\S]{0,300}font-weight:\s*400/.test(files.css),
  'v0.5 source row is 12.5px warm gray #5E5D59, not bold',
);
check(
  /\.card-title \{[\s\S]{0,420}font-weight:\s*400/.test(files.css) &&
    !/\.card-title \{[\s\S]{0,420}font-weight:\s*600/.test(files.css),
  'the original title in the source row is no longer a bold headline',
);
check(
  /h\('blockquote', \{ class: 'card-quote'[\s\S]{0,900}class: 'card-source'/.test(files.app),
  'v0.5 quote comes first and the source row follows it in DOM order',
);
check(
  /function renderTopRegret/.test(files.app) &&
    /function buildTopRegretCard/.test(files.app) &&
    /class: 'top-regret-card'/.test(files.app) &&
    /\.top-regret-card \{[\s\S]{0,300}background:\s*var\(--surface\)/.test(files.css),
  'v0.5 top section renders clean warm-white summary cards',
);
check(
  /h\('h2', \{ class: 'results-title', id: 'top-regret-title' \}, '你最可能后悔的点'\)/.test(files.app),
  'v0.5 top section is titled 你最可能后悔的点',
);
check(
  /function summarySentence/.test(files.app) &&
    files.app.includes("replace(/[\\[［]\\s*\\d{1,2}\\s*[\\]］]/g, '')") &&
    /function summaryCitation/.test(files.app) &&
    /body\.append\(makeCiteChip\(n, decision\)\)/.test(files.app),
  'top summary strips [n] markers from the sentence and keeps one small citation chip',
);
check(
  /h\('h2', \{ class: 'results-title', id: 'quote-title' \}, '知乎用户的后悔点'\)/.test(files.app) &&
    /`选\$\{label\}的后悔点`/.test(files.app),
  'v0.5 quote area uses 知乎用户的后悔点 / 选{label}的后悔点 titles',
);
check(
  !/补充证据/.test(files.app) && !/每张卡只保留一句原文/.test(files.app) && !/class: 'cost-group/.test(files.app),
  'no 补充证据 group, old 证据 footnote or cost groups remain',
);
check(
  !/function renderDataset/.test(files.app) && !/class: 'dataset-strip'/.test(files.app),
  'v0.5 removes the result-page dataset statistics strip',
);
check(
  !/function renderExitCost/.test(files.app) && !/class: 'exit-cell'/.test(files.app),
  'v0.5 removes the 反悔代价 result section',
);
check(
  /event === 'dataset'[\s\S]{0,220}v0\.5 removed|v0\.5 removed the result-page 本站真实反馈统计栏/.test(files.app) &&
    /event === 'exit_cost'[\s\S]{0,160}v0\.5 removed/.test(files.app),
  'legacy dataset/exit_cost SSE events are accepted but ignored',
);
check(/function evidenceHost/.test(files.app), 'external metadata shows the host');
check(
  /RESULT_WORD_FIXES/.test(files.app) &&
    /function resultSafeText/.test(files.app) &&
    /event === 'dataset'[\s\S]{0,900}renderStages/.test(files.app) === false,
  'result page sanitizes legacy 证据/反悔代价/退出成本 text',
);
check(
  /function localizeReaderShell/.test(files.app) &&
    files.app.includes("kicker.textContent = '原话阅读'") &&
    files.app.includes("'上一条原话'"),
  'split reader shell copy is rewritten to 原话 (no 证据)',
);
check(
  !/h\('h2'[^\n]*'证据'/.test(files.app) &&
    !/h\('h2'[^\n]*'反悔代价'/.test(files.app),
  'no 证据/反悔代价 heading remains anywhere in the app DOM',
);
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
  /function textFragmentSnippet/.test(files.app) && /length >= 10/.test(files.app) && /slice\(0, 24\)/.test(files.app),
  'fragment snippet is a native 10–24 char clause',
);
check(
  /split\(\/\[，。！？、；：/.test(files.app),
  'fragment snippet splits on native punctuation instead of deleting it mid-sentence',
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
check((mockCards.match(/\bn:\s*\d+,/g) || []).length >= 3, 'mock has at least 3 evidence cards');
check(
  /source_kind:\s*'zhihu_argument'/.test(mockCards) &&
    /source_kind:\s*'zhihu_comment'/.test(mockCards) &&
    /source_kind:\s*'global'/.test(mockCards),
  'mock cards cover argument, comment rescue and global sources',
);
check((mockCards.match(/\bquote:\s*'/g) || []).length >= 3, 'every mock card carries one quote');
const mockTitles = Array.from(mockCards.matchAll(/\btitle:\s*'([^']*)'/g), (match) => match[1]);
check(
  mockTitles.length >= 3 &&
    mockTitles.every((title) => !REVIEW_WORD_RE.test(title)),
  'mock card titles are real-regret, not review titles',
);
check(
  Array.from(mockCards.matchAll(/\bcontent_text:\s*'/g)).length >= 3,
  'every mock card keeps real body content for the reader',
);
check(/category:\s*'feedback'/.test(files.mock), 'mock hot pool pins real-feedback topics');
for (const category of ['purchase', 'career', 'tech', 'life']) {
  check(new RegExp(`category:\\s*'${category}'`).test(files.mock), `mock hot pool has ${category} items`);
}
check(
  /empty: MOCK_PARAMS\.get\('empty'\) === '1'/.test(files.mock) &&
    /reviewTitle: MOCK_PARAMS\.get\('reviewtitle'\) === '1'/.test(files.mock) &&
    /mostlyAvoided: MOCK_PARAMS\.get\('mostlyavoided'\) === '1'/.test(files.mock),
  'mock can simulate empty evidence, review titles and mostly-avoided risks honestly',
);
check(!/SEED_DATASET|SEED_EXIT_COST/.test(files.mock), 'v0.5 mock drops dataset stats and exit-cost fixtures');
check(
  !/regret_cost/.test(files.mock) && /SEED_NAS_PLAN/.test(files.mock) && /SEED_NAS_CARDS/.test(files.mock),
  'v0.5 mock adds a software-vs-hardware compare without cost payloads',
);
check(
  /const SEED_NAS_REGRET = \[/.test(files.mock) &&
    files.mock.includes('自建 NAS') &&
    files.mock.includes('网盘会员'),
  'v0.5 mock compare has 自建 NAS / 网盘会员 options for branches',
);
check(
  /const SEED_NAS_CARDS = \[[\s\S]{0,3200}content_text:/.test(files.mock) &&
    /const SEED_NAS_CARDS = \[[\s\S]{0,3600}comments:/.test(files.mock),
  'v0.5 NAS cards keep reader body content and comments',
);
check(
  /function simulateReply\(decisionText, message, round, branch/.test(files.mock) &&
    /sameBranch\(branch, '自建 NAS'\)/.test(files.mock) &&
    /sameBranch\(branch, '网盘会员'\)/.test(files.mock) &&
    /sameBranch\(branch, 'A卡'\)/.test(files.mock) &&
    /sameBranch\(branch, 'N卡'\)/.test(files.mock),
  'v0.5 mock replies are isolated per compare branch',
);
check(
  /allowedBranches = branchOptions\.length[\s\S]{0,140}: \['default'\]/.test(files.mock) &&
    /decision\.messages\.push\([\s\S]{0,260}content: replyText\.reply, round, branch, citations/.test(files.mock),
  'v0.5 mock accepts the default branch token and stores sim_messages[].branch',
);

/* ---------------------------------------------------------------------------
   v0.4 acceptance: compare, risk badges/fold, external titles, 10-round chat
   ------------------------------------------------------------------------- */

// Review-like real title from the vacuum audit, incl. 深度体验报告/首选.
const AUDIT_REVIEW_TITLE =
  '科沃斯T90S Pro扫地机器人深度体验报告|扫拖机器人为什么首选滚筒洗地?科沃斯的滚筒强在哪? - 知乎';
check(
  /const REVIEW_TITLE_RE = \/\(深度体验\|体验报告[\s\S]{0,160}选购建议[\s\S]{0,60}首选\)/.test(files.app),
  'review-title guard covers 深度体验/体验报告/首选/选购建议',
);
check(
  /const REVIEW_TITLE_RE = \/\([\s\S]{0,220}选购推荐[\s\S]{0,40}天梯图/.test(files.app),
  'review-title guard covers 选购推荐/天梯图',
);
check(
  /function displayEvidenceTitle[\s\S]{0,520}reviewLike[\s\S]{0,180}REVIEW_TITLE_FALLBACK_EXTERNAL[\s\S]{0,120}REVIEW_TITLE_FALLBACK_DEFAULT/.test(files.app),
  'review-like titles fall back to a neutral title instead of posing as regret',
);
check(
  /const reviewLike = Boolean\(title\) && REVIEW_TITLE_RE\.test\(title\);/.test(files.app),
  'review-like detection is conservative (no regret-word exception bypasses the guard)',
);
check(
  /if \(title && !reviewLike\) return title;/.test(files.app),
  'external evidence keeps its cleaned real title unless it is review-like',
);
check(
  !productFiles['app.js'].includes('外站用户的原话') &&
    !productFiles['mock.js'].includes('外站用户的原话') &&
    !productFiles['index.html'].includes('外站用户的原话'),
  'no generic 外站用户的原话 hostile-title fallback remains',
);
check(files.mock.includes(AUDIT_REVIEW_TITLE), 'mock seeds the real vacuum audit review title');
check(
  /reviewTitle: MOCK_PARAMS\.get\('reviewtitle'\) === '1'/.test(files.mock) &&
    /SEED_REVIEW_TITLE_CARD/.test(files.mock),
  'review-title card is opt-in and marked with the real audit title',
);
check(
  files.mock.includes('Robot vacuums help, but they are not a hands-off appliance'),
  'mock keeps a genuine external title for provenance checks',
);

// v0.5 compare quote groups and quote-first cards.
check(/class: 'quote-group', dataset: \{ option: label \}/.test(files.app), 'v0.5 quote cards are grouped by option');
check(
  /h\('h2', \{ class: 'results-title quote-group-title'[\s\S]{0,120}`选\$\{label\}的后悔点`/.test(files.app),
  'compare quote groups are titled 选{label}的后悔点',
);
check(
  /const cardNsByOption = new Map\(\)/.test(files.app) &&
    /assigned\.has\(card\.n\)/.test(files.app) &&
    /card_ns/.test(files.app),
  'option_regrets.card_ns assigns quotes when cards carry no option label',
);
check(
  /function optionKey/.test(files.app) &&
    /optionKey\(card\.option\) === optionKey\(label\)/.test(files.app) &&
    /optionKey\(point\.option\) === optionKey\(option\.label\)/.test(files.app),
  'option labels are matched ignoring spaces/case across plan/cards/regrets',
);
check(
  /const isCompare = compareOptions\.length >= 2 && groups\.length >= 2/.test(files.app) &&
    /if \(isCompare\) \{[\s\S]{0,600}buildTopRegretCard/.test(files.app),
  'v0.5 top section renders exactly one summary card per compare option',
);
check(
  /function firstAcceptedPoint/.test(files.app) &&
    /list\.find\(\(point\) => point && point\.user_match !== 'avoided'\)/.test(files.app),
  'top summary uses the first accepted (not ruled-out) regret point',
);
check(
  /\.top-regret-grid\.is-compare \{ grid-template-columns: repeat\(2, minmax\(0, 1fr\)\); \}/.test(files.css),
  'compare summary cards sit side by side',
);

// Risk badges and avoided fold (v0.4 honesty kept below the quote area).
check(files.app.includes('贴合你的情况') && /risk-badge-hit/.test(files.css), 'hit risks are labelled 贴合你的情况 and styled');
check(files.app.includes('需你核对') && /risk-badge-uncertain/.test(files.css), 'uncertain risks are labelled 需你核对 and styled');
check(
  /risk-badge-hit \{ color: #8a4b35; background: #f4e5dd;/.test(files.css),
  'hit badge uses the warm terracotta surface',
);
check(!/\$\{riskBadge\(/.test(files.app), 'risk badges are appended as DOM nodes, never stringified');
check(
  /class: 'avoided-fold'/.test(files.app) && !/class: 'avoided-fold'[^)]*open: true/.test(files.app),
  'avoided fold is a closed <details> by default',
);
check(
  /已为你排除 \$\{avoided\.length\} 个常见坑/.test(files.app) &&
    files.app.includes("'· 展开核对'"),
  'avoided fold summary has the exact one-line exclusion + 展开核对 copy',
);
check(
  /function buildAvoidedEvidence/.test(files.app) &&
    /class: 'avoided-evidence-card'/.test(files.app) &&
    /\.avoided-evidence-card/.test(files.css),
  'expanded avoided fold carries clickable original-quote cards',
);
check(
  /function buildAvoidedEvidence[\s\S]{0,900}openEvidence\(decision\.id, card\.n/.test(files.app),
  'avoided-fold quote cards open the reader',
);
check(
  /\.avoided-fold-summary \{[\s\S]{0,320}background: #f1efe8/.test(files.css) &&
    /\.avoided-fold-text \{[\s\S]{0,200}white-space: nowrap/.test(files.css),
  'avoided fold summary is warm-gray and stays one line with truncation',
);
check(
  !/risk-summary|HARD_SELL_RE/.test(files.app),
  'v0.5 removes the model summary block and its hard-sell guard',
);
check(/mostlyAvoided/.test(files.mock), 'mock can still rule out most risks to exercise the fold');

// v0.5 future-self branches.
check(files.app.includes('const MAX_ROUNDS = 10'), 'future chat guard is 10 rounds');
check(!/3\s*轮对话|最多 3 轮|三句/.test(files.app), 'no stale 3-round lock copy remains');
check(
  /const round = Number\(branch\.round\) \+ 1;/.test(files.app) && /if \(round > MAX_ROUNDS\) return;/.test(files.app),
  'client blocks an 11th round within a branch',
);
check(
  /const BUY_BRANCH_WIRE = 'default';/.test(files.app) &&
    /const BUY_OR_NOT_BRANCH_WIRES = new Set\(\['buy', 'buy_or_not'/.test(files.app) &&
    files.app.includes("'default'"),
  'buy_or_not branch wire token is default (legacy buy tokens still normalize)',
);
check(
  /function chatBranchDefs/.test(files.app) &&
    /`选了\$\{label\}后悔的你`/.test(files.app) &&
    /class: 'branch-tabs'/.test(files.app) &&
    /class: 'branch-tab'/.test(files.app) &&
    /\.branch-tab\.is-active/.test(files.css),
  'v0.5 renders one branch tab per compare option with an active state',
);
check(files.app.includes("const BUY_BRANCH_LABEL = '买了后悔的你';"), 'buy_or_not gets one default branch tab');
check(
  /branch: def\.wire/.test(files.app) && /data-branch/.test(files.app),
  'POST /simulate carries the selected branch token',
);
check(
  /function selectChatBranch[\s\S]{0,420}renderFutureUI\(decision, state\.futureUI\.refs\)/.test(files.app) &&
    /chatBranchState\(decision, def\)/.test(files.app),
  'switching branches re-renders only that branch state, keeping history isolated',
);
check(
  /const history = branch\.messages[\s\S]{0,900}\{ message, round, history, branch: def\.wire \}/.test(files.app),
  'chat history is scoped to the active branch and branch is sent',
);
check(
  !/suggest-chip|suggest-row|dynamicSuggestions|turnSuggestions/.test(files.app + files.css),
  'v0.5 has no suggestion chips, rows or suggestion generators',
);
check(
  files.app.includes("const GUIDE_BUY_CONSUMER = '说说你为什么想买它，或者觉得自己能避开哪个坑？';"),
  'buy consumer first guide text is exact',
);
check(
  files.app.includes("const GUIDE_BUY_NON_CONSUMER = '说说你为什么想选这条路，或者觉得自己能避开哪个坑？';"),
  'buy non-consumer first guide text is exact',
);
check(
  /const GUIDE_COMPARE = \(label\) => `说说你为什么倾向选「\$\{label\}」，或者觉得自己能避开它的坑？`;/.test(files.app) &&
    /GUIDE_COMPARE/.test(files.app),
  'compare first guide text is 倾向选 (never 想买)',
);
check(
  /function archiveChatGroups/.test(files.app) &&
    /class: 'disclosure archive-chat-group'/.test(files.app) &&
    /ingestArchiveChat\(decision, messages\)/.test(files.app),
  'archive chat messages are grouped by sim_messages[].branch',
);
check(
  /function buyBranchDef\(\) \{[\s\S]{0,200}key: BUY_BRANCH_WIRE, wire: BUY_BRANCH_WIRE/.test(files.app),
  'buy branch token is defined once and reused by defs/send/archive',
);
check(
  /#future-cta \{ position: sticky; bottom: 0;/.test(files.css) &&
    /\.outcome-panel-sticky/.test(files.css),
  '劝退/决定冲 CTA is sticky and persistent while chatting',
);
check(
  /function detectCorrection/.test(files.mock) &&
    /这条我记下了/.test(files.mock) &&
    /不再拿它劝你|不再重复劝/.test(files.mock),
  'mock model visibly acknowledges user corrections instead of repeating the risk',
);
check(!/微软小冰/.test(Object.values(productFiles).join('\n')), 'no 微软小冰 template copy anywhere');
check(
  /round < 1 \|\| round > 10/.test(files.mock),
  'mock server also guards the 10-round chat limit',
);
check(
  /allowedBranches = branchOptions\.length[\s\S]{0,120}: \['default'\]/.test(files.mock) &&
    /sameBranch\(item\.branch \|\| 'default', branch\)/.test(files.mock),
  'mock validates and isolates messages per branch',
);

// Text fragments must be native or keep punctuation, never concatenated.
check(
  /const cleaned = normalizeQuote\(quote\);\n  if \(!cleaned\) return '';/.test(files.app),
  'fragment snippet keeps the native quote text (does not strip spaces first)',
);
check(
  /return runes\.slice\(0, 24\)\.join\(''\);/.test(files.app) &&
    /native slice of the original text/.test(files.app),
  'fragment fallback preserves punctuation instead of deleting it mid-sentence',
);
check(
  /const cleaned = normalizeQuote\(quote\);/.test(files.app) &&
    !/normalizeQuote\(quote\)[\s\S]{0,80}\.replace\(\/\[\\s\\u3000\]\+\/g, ''\)/.test(files.app),
  'fragment snippet never concatenates punctuation-stripped text',
);

/* ---------------------------------------------------------------------------
   v0.6 first-visit welcome modal + backend summary top cards
   ------------------------------------------------------------------------- */

check(
  /id="welcome-key-input"[^>]*type="password"[^>]*placeholder="sk-\.\.\."/.test(files.html),
  'welcome key input is a password field with the sk-... placeholder',
);
check(
  /id="welcome-key-save"[^>]*>保存 Key（不占免费次数）</.test(files.html),
  'welcome key save copy is exact',
);
check(
  (files.html.match(/匿名与登录用户的知乎检索都由站方额度支持；BYOK 只替换 DeepSeek Key。/g) || []).length >= 2,
  'welcome and key dialogs disclose the zhihu quota scope',
);
check(
  !/不限次数|BYOK · 无限|继续无限使用/.test(files.app + files.html + files.mock),
  'no unlimited/BYOK-unlimited wording in web sources',
);
check(
  /id="welcome-free"[^>]*>暂不配置，先免费体验 2 次 →</.test(files.html),
  'welcome bottom CTA closes to the free path',
);
check(
  files.app.includes("const WELCOME_SEEN = 'fzs.welcome.seen.v1';") &&
    /sessionStorage\.getItem\(WELCOME_SEEN\) === '1'/.test(files.app) &&
    /sessionStorage\.setItem\(WELCOME_SEEN, '1'\)/.test(files.app),
  'welcome shows once per browser session via sessionStorage',
);
check(
  /function maybeShowWelcome/.test(files.app) &&
    /function openWelcomeDialog/.test(files.app) &&
    /function closeWelcomeDialog/.test(files.app),
  'welcome modal opens on first visit and can be reopened/closed',
);
check(
  /dom\.welcomeButton\.addEventListener\('click', openWelcomeDialog\)/.test(files.app),
  'topbar welcome/account button reopens the modal',
);
check(
  /fetch\('\/healthz'/.test(files.app) &&
    /typeof data\.oauth_enabled === 'boolean'/.test(files.app),
  'welcome OAuth slot reads oauth_enabled from /healthz',
);
check(
  files.app.includes('使用知乎账号登录') &&
    files.app.includes('`${API_BASE}/auth/zhihu/login`'),
  'enabled OAuth slot links to /api/v1/auth/zhihu/login',
);
check(
  files.app.includes('知乎登录（待绑定赛事 AppID/Key 后自动启用）') &&
    /disabled: true/.test(files.app),
  'disabled OAuth slot keeps the neutral, disabled label',
);
check(
  /function saveWelcomeKey[\s\S]{0,1400}localStorage\.setItem\(STORAGE\.key, raw\)/.test(files.app) &&
    /function saveWelcomeKey[\s\S]{0,1400}renderKeyButton\(\)/.test(files.app),
  'welcome key save uses the existing localStorage key and updates the topbar',
);
check(
  /function topSummaryText/.test(files.app) &&
    /function topSummaryForOption/.test(files.app) &&
    /summary: topSummaryForOption\(search, option\.label\)/.test(files.app) &&
    /summary: textValue\(search\.summary, ''\)/.test(files.app),
  'top cards use SearchResult.summary and option_regrets[].summary when present',
);
check(
  /const synthesis = topSummaryText\(summary\);/.test(files.app) &&
    /!synthesis && point/.test(files.app),
  'top cards only fall back to the first accepted regret point (old payloads)',
);
check(
  /normalizeOptionRegrets[\s\S]{0,420}summary: textValue\(item\.summary, ''\)/.test(files.app),
  'option_regrets normalize the new summary field',
);
check(
  /RESULT_BANNED_RE = \/\(反悔代价\|使用代价\|退出成本\|证据\)\//.test(files.app),
  'result text guard also bans 使用代价',
);
check(
  (files.mock.match(/summary: mockSummary\(/g) || []).length >= 4 &&
    /MOCK_PARAMS\.get\('summary'\) === '0'/.test(files.mock),
  'mock ships buy/compare summaries and a legacy no-summary mode',
);
check(
  /url\.pathname === '\/healthz'/.test(files.mock) &&
    /oauth_enabled: Boolean\(store\.auth\.oauthEnabled\)/.test(files.mock) &&
    /MOCK_PARAMS\.get\('oauth'\) === '1'/.test(files.mock),
  'mock serves /healthz oauth modes and honors ?oauth=1/?oauth=0',
);
check(
  /runWelcome/.test(files.smoke) &&
    /#welcome-dialog\[open\]/.test(files.smoke) &&
    /#welcome-oauth-disabled/.test(files.smoke) &&
    /#welcome-key-input/.test(files.smoke) &&
    /#welcome-free/.test(files.smoke),
  'smoke covers first-visit modal, reopen, disabled OAuth, key save and free CTA',
);
check(
  /assertTopSummary[\s\S]{0,3000}not the first quote/.test(files.smoke) &&
    /使用代价/.test(files.smoke) &&
    /runLegacySummary/.test(files.smoke),
  'smoke asserts top summaries are synthesis, not the first quote, plus old-payload fallback',
);
check(
  !files.mock.includes('使用代价'),
  'mock never ships the banned 使用代价 phrase',
);

check(
  /function buildReaderDocument[\s\S]{0,900}Number\(card\.votes\) > 0[\s\S]{0,80}未提供/.test(files.app) &&
    /赞同[\s\S]{0,120}Number\(card\.votes\) > 0/.test(files.app),
  'reader metadata treats zero/missing votes as 未提供 (never 赞同 0)',
);
check(
  /votes: 0,/.test(files.mock) && /comment candidates carry no inherited upvote count/.test(files.mock),
  'mock comment cards carry no inherited upvote count',
);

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

#!/usr/bin/env node
// FanZheSou v0.6 acceptance harness — three REAL decision cases (billable).
//
// Zero dependencies: node >= 20 builtins + global fetch. Nothing under qa/v05 is
// touched by this file.
//
// ---------------------------------------------------------------------------
// WHAT IT MEASURES (v0.6.0 contract)
// ---------------------------------------------------------------------------
// Fix 1 — batched stance gate. v0.5 sent the whole atomic pool (197/154
//   sentences) in ONE DeepSeek completion, hit max_tokens, judged only 52/48 and
//   left every later article with "missing judgment". v0.6 packs 2-3 articles and
//   <=35 sentences per call, runs up to 4 calls concurrently, asks only for
//   {"picked":[{"id","stance","option"}]}, keeps <=1 card per article (2 only
//   while fewer than 3 articles survived) and must report missing_count = 0.
//   Asserted from the search trace: stance_gate.batches[].sentence_count,
//   .article_ids, stance_gate.missing_count / .stats.missing_count, and the final
//   cards per article.
// Fix 2 — Clarify. One LLM call produces exactly 3 GAR-style questions: never
//   "什么时候买 / 等新款 / 买哪款 / 为什么"; large-ticket decisions ask financial
//   capacity AND the category hard constraint (EV charging / charger / parking /
//   space); compare asks all three on asymmetric A/B axes; small consumer goods
//   ask idle / maintenance cost. The planner then turns the answers into precise
//   negative queries: at least one of 后悔/劝退/吃灰/闲置/返厂/退货/换回/吐槽 and
//   none of 避坑/踩坑/攻略/实录/值得买.
// Fix 3 — the top summary must synthesize several points across articles, must
//   not restate card #1 and must not fall back to the v0.5 「选X最可能后悔：」
//   template; compare mode gets one summary per option.
// Fix 4 — candidate order is native Answer > Article/专栏 > zhihu_comment, a
//   rescued comment never inherits the excluded advertorial's upvotes (votes = 0)
//   and is never ranked by votes.
//
// ---------------------------------------------------------------------------
// COST / SAFETY
// ---------------------------------------------------------------------------
// A normal invocation makes three real searches: real Zhihu calls and real
// DeepSeek calls. Each case uses its OWN anonymous fzs_uid cookie, because the
// free quota is 2 decisions per identity — reusing one cookie would 402 the third
// case. `--dry-run` makes ZERO HTTP requests: it only prints the plan, the answer
// strategy and the assertions that a real run would make.
//
// The 16-call budget is asserted on every data-API call the three searches made:
// the backend's done.zhihu_calls (zhihu_search) plus every global/github
// retrieval entry recorded in the trace (done.zhihu_calls does NOT count
// global_search). The log prints exactly `zhihu_calls=<total>/16` plus the
// breakdown.
//
// ---------------------------------------------------------------------------
// USAGE
// ---------------------------------------------------------------------------
//   node qa/v06/tests/three-cases.mjs --dry-run
//   node qa/v06/tests/three-cases.mjs
//   node qa/v06/tests/three-cases.mjs --base-url=http://127.0.0.1:8080
//   node qa/v06/tests/three-cases.mjs --only=显卡
//   node qa/v06/tests/three-cases.mjs --answers-file=qa/v06/answers.json
//   node qa/v06/tests/three-cases.mjs --out=qa/v06/evidence/results-v06.json
//
// Results JSON + a human-readable .log are written next to each other. Exit code
// is non-zero when any assertion FAILs (PENDING never fails; it is used only for
// the whole-suite budget check when `--only` ran a subset).
//
// Run it from the repository root: the default trace directory and the default
// output path are resolved from the repository root, not from the cwd.

import fs from 'node:fs';
import path from 'node:path';
import os from 'node:os';
import crypto from 'node:crypto';
import { fileURLToPath } from 'node:url';

const HERE = path.dirname(fileURLToPath(import.meta.url));
const REPO_ROOT = path.resolve(HERE, '..', '..', '..');
const STARTED_AT = new Date();
const RUN_ID = STARTED_AT.toISOString().replace(/[:.]/g, '-');

// ---------------------------------------------------------------------------
// 1. Contract constants
// ---------------------------------------------------------------------------

const VERSION = 'v0.6.0';

// Fix 1 thresholds (mirror internal/engine/semantic_gate.go).
const STANCE_MAX_SENTENCES = 35;
const STANCE_MAX_ARTICLES = 3;
const STANCE_SPARSE_ARTICLES = 3;
const STANCE_SPARSE_ARTICLE_CAP = 2;

// Total data-API budget for the whole three-case run.
const ZHIHU_BUDGET = 16;

// Fix 2 — Clarify question gates.
const QUESTION_BANNED = ['什么时候买', '等新款', '买哪款', '为什么'];
// Large-ticket: financial capacity words (decision tone, not salary probing).
const FINANCIAL_WORDS = [
  '全款', '分期', '月供', '首付', '积蓄', '这笔钱', '预算', '现金流',
  '拿得出', '负担', '贷款', '一次性付',
];
// Large-ticket car: category hard constraints (charging / charger / parking / space).
const CAR_CONSTRAINT_WORDS = [
  '充电', '充电桩', '私桩', '家充', '车位', '停车', '小区', '补能',
  '后排', '空间', '续航',
];
// Small consumer goods: idle / maintenance / consumable cost.
const SMALL_CONSUMER_WORDS = [
  '闲置', '吃灰', '用一次', '使用频', '多久用', '维护', '清理', '耗材',
  '换一次', '打理',
];
// Fix 2 — compare axes. The two lists are deliberately disjoint so "A卡 掉驱动"
// and "N卡 显存" can never be counted as the same asymmetric axis.
const COMPARE_AXES = {
  A卡: ['掉驱动', '光追', 'FSR', '画质', '功耗', '散热', '二手', '折价'],
  N卡: ['显存', '供电', '12VHPWR', '返厂', '电源', '生态', 'CUDA', '噪音'],
};
// Fix 2 — planner query vocabulary.
const PREFERRED_NEGATIVE = ['后悔', '劝退', '吃灰', '闲置', '返厂', '退货', '换回', '吐槽'];
const BANNED_GENERIC = ['避坑', '踩坑', '攻略', '实录', '值得买'];
// Fix 3 — the exact v0.5 template the v0.6 summary gate must reject.
const OLD_SUMMARY_TEMPLATE_RE = /选[^。；\n]{0,24}最可能后悔\s*[：:]/;

// ---------------------------------------------------------------------------
// 2. The three cases
// ---------------------------------------------------------------------------

const CASES = [
  {
    id: 'su7_buy',
    title: '大额消费（车）：最新款小米 SU7 买不买',
    query: '我要买一个最新款的小米SU7，怎么说',
    expected_mode: 'buy_or_not',
    fallback_answer: '还在犹豫，钱怎么出、充电条件都得再想想',
    large_ticket: true,
    small_consumer: false,
    proves: '大批量车型池下，Clarify 仍然问「钱 + 充电/车位/空间」；planner 把这些答案变成后悔类查询；stance gate 分批不丢句；摘要综合多篇。',
  },
  {
    id: 'gpu_compare',
    title: '二选一（compare）：显卡 A 卡还是 N 卡',
    query: '我买显卡a卡还是n卡',
    expected_mode: 'compare',
    fallback_answer: '两边都怕，还没认真比较过',
    large_ticket: false,
    small_consumer: false,
    proves: 'compare 三问落在 A/B 不对称轴上；每选项独立成卡/成点；每选项一条摘要；批量 gate 的 option 隔离。',
  },
  {
    id: 'vacuum_buy',
    title: '小额消费：要不要买扫地机器人',
    query: '我要不要买一个扫地机器人',
    expected_mode: 'buy_or_not',
    fallback_answer: '用得不多，主要怕买回来吃灰',
    large_ticket: false,
    small_consumer: true,
    proves: '小额消费只问闲置/维护成本，不问存款；候选排序 Answer > Article > 评论；顶部摘要不是卡 1 复述。',
  },
];

// ---------------------------------------------------------------------------
// 3. Assertion catalogue (id -> title / group). Every check is recorded with a
//    PASS/FAIL status and an evidence string; a check never throws out of the run.
// ---------------------------------------------------------------------------

const ASSERTIONS = {
  question_count: {
    group: 'spec',
    title: 'Clarify 恰好返回 3 个问题',
    criterion: 'clarify.questions.length === 3',
  },
  question_no_timing: {
    group: 'spec',
    title: '问题不含「什么时候买 / 等新款 / 买哪款 / 为什么」',
    criterion: '每个 question.text 不含 什么时候买|等新款|买哪款|为什么',
  },
  large_ticket: {
    group: 'spec',
    title: '大额消费同时问到财务能力与品类硬约束',
    criterion: 'case 1：≥1 题命中 全款/分期/积蓄/这笔钱/月供…，且 ≥1 题命中 充电/充电桩/车位/停车/小区/空间…',
  },
  compare_asymmetric: {
    group: 'spec',
    title: 'compare 三问落在 A/B 不对称轴上',
    criterion: 'A卡 与 N卡 都出现，且两侧各自命中自己的专属硬伤轴（掉驱动/光追… vs 显存/供电/返厂…）',
  },
  planner_negative_terms: {
    group: 'spec',
    title: 'planner 查询含后悔类词、不含攻略类词',
    criterion: 'planner.plan.{buy_queries,options[].queries,global_query} 含 ≥1 个 后悔/劝退/吃灰/闲置/返厂/退货/换回/吐槽，且 0 个 避坑/踩坑/攻略/实录/值得买',
  },
  stance_batch_limits: {
    group: 'spec',
    title: 'stance gate 每批 ≤3 篇 / ≤35 句，且批次非空',
    criterion: '∀ batch: sentence_count <= 35 && article_ids.length <= 3；batches.length >= 1',
  },
  stance_missing_zero: {
    group: 'spec',
    title: 'stance gate missing_count = 0',
    criterion: 'stance_gate.missing_count === 0 且 stats.missing_count === 0',
  },
  stance_card_per_article: {
    group: 'spec',
    title: '每篇最多 1 张卡（distinct_articles < 3 时最多 2）',
    criterion: 'distinct_articles >= 3 ? max(cards per article) <= 1 : max(cards per article) <= 2',
  },
  top_summary_diverse: {
    group: 'spec',
    title: '顶部摘要非空、非卡 1 复述、无 v0.5 模板',
    criterion: 'summary 非空 && summary !== 第一张卡的 summary/title && 不匹配 /选…最可能后悔：/',
  },
  zhihu_budget: {
    group: 'spec',
    title: '三用例 data API 调用总数 ≤ 16',
    criterion: 'Σ done.zhihu_calls + Σ trace global/github 检索条目 <= 16',
  },
  small_consumer: {
    group: 'extra',
    title: '小额消费问到闲置 / 维护成本',
    criterion: 'case 3：≥1 题命中 闲置/吃灰/维护/清理/耗材/多久用…',
  },
  candidate_order: {
    group: 'extra',
    title: '候选排序 Answer > Article > 评论，评论 votes = 0',
    criterion: 'filter_funnel.surviving_candidates 的 source rank 单调不减；zhihu_comment 的 votes 全为 0；global 排在 zhihu 之后',
  },
  cards_and_points: {
    group: 'extra',
    title: '卡片与后悔点非空（compare 两侧都要有）',
    criterion: 'cards >= 1 && points >= 1；compare 时每个 option 至少 1 卡 1 点',
  },
  mode_correct: {
    group: 'extra',
    title: 'decision_mode 符合预期',
    criterion: 'case 1/3 = buy_or_not，case 2 = compare',
  },
  option_summaries_distinct: {
    group: 'extra',
    title: 'compare 每个选项各一条摘要且互不相同',
    criterion: 'option_regrets[].summary 覆盖全部选项、非空、去重后数量 = 选项数',
  },
};

// ---------------------------------------------------------------------------
// 4. CLI
// ---------------------------------------------------------------------------

function parseArgs(argv) {
  const opts = {
    baseUrl: 'http://127.0.0.1:8080',
    only: '',
    answersFile: '',
    dryRun: false,
    selfTest: false,
    out: path.join('qa', 'v06', 'evidence', 'results-v06.json'),
    tracesDir: '',
    clarifyTimeoutMs: 120000,
    searchTimeoutMs: 600000,
    traceWaitMs: 8000,
    help: false,
  };
  for (const arg of argv) {
    if (arg === '--dry-run') {
      opts.dryRun = true;
      continue;
    }
    if (arg === '--self-test') {
      opts.selfTest = true;
      continue;
    }
    if (arg === '--help' || arg === '-h') {
      opts.help = true;
      continue;
    }
    if (!arg.startsWith('--')) {
      console.error(`忽略未知位置参数: ${arg}`);
      continue;
    }
    const eq = arg.indexOf('=');
    const flag = eq >= 0 ? arg.slice(0, eq) : arg;
    const value = eq >= 0 ? arg.slice(eq + 1) : '';
    switch (flag) {
      case '--base-url':
        opts.baseUrl = value.replace(/\/+$/, '') || opts.baseUrl;
        break;
      case '--only':
        opts.only = value;
        break;
      case '--answers-file':
        opts.answersFile = value;
        break;
      case '--out':
        opts.out = value;
        break;
      case '--traces-dir':
        opts.tracesDir = value;
        break;
      case '--clarify-timeout-ms':
        opts.clarifyTimeoutMs = Number(value) || opts.clarifyTimeoutMs;
        break;
      case '--search-timeout-ms':
        opts.searchTimeoutMs = Number(value) || opts.searchTimeoutMs;
        break;
      case '--trace-wait-ms':
        opts.traceWaitMs = Number(value) || opts.traceWaitMs;
        break;
      default:
        console.error(`未知参数: ${arg}`);
        opts.help = true;
    }
  }
  return opts;
}

const HELP = `FanZheSou v0.6 三用例验收 harness

用法:
  node qa/v06/tests/three-cases.mjs [选项]

选项:
  --dry-run                只打印计划与断言，不发起任何 HTTP 请求（0 次计费调用）
  --self-test              用合成 fixture 自检断言逻辑（0 次 HTTP 调用）
  --base-url=<url>         后端地址，默认 http://127.0.0.1:8080
  --only=<子串>            只跑 case id / 标题 / 提问 命中该子串的用例（诊断用）
  --answers-file=<路径>    覆盖默认「每题选第一个 chip」的回答
  --out=<路径>             结果 JSON 路径，默认 qa/v06/evidence/results-v06.json
  --traces-dir=<路径>      trace 目录覆盖，默认 <repo>/logs/traces + <temp>/fanzhesou-traces
  --clarify-timeout-ms=    单个 clarify 请求超时，默认 120000
  --search-timeout-ms=     search SSE 总超时，默认 600000
  --trace-wait-ms=         search done 之后等 trace 落盘的时长，默认 8000
  -h, --help               打印本帮助

三个用例（真实计费；每个用例使用独立匿名 fzs_uid）:
  1) 我要买一个最新款的小米SU7，怎么说      (buy_or_not, 大额消费)
  2) 我买显卡a卡还是n卡                     (compare)
  3) 我要不要买一个扫地机器人               (buy_or_not, 小额消费)

预算: 三个用例合计 <= ${ZHIHU_BUDGET} 次 data API 调用（zhihu_search + global_search）。
`;

// ---------------------------------------------------------------------------
// 5. Small utilities
// ---------------------------------------------------------------------------

function pad(value, width) {
  const text = String(value);
  return text.length >= width ? text : text + ' '.repeat(width - text.length);
}

function truncate(value, max = 120) {
  const text = String(value == null ? '' : value);
  return text.length <= max ? text : `${text.slice(0, max)}…`;
}

function clone(value) {
  return JSON.parse(JSON.stringify(value));
}

function unique(list) {
  return [...new Set(list)];
}

function ensureDir(dir) {
  fs.mkdirSync(dir, { recursive: true });
}

function sha256(buffer) {
  return crypto.createHash('sha256').update(buffer).digest('hex');
}

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function containsAny(text, needles) {
  const haystack = String(text == null ? '' : text);
  return needles.filter((needle) => needle && haystack.includes(needle));
}

function questionUnits(question) {
  return [String(question.text || ''), ...(question.chips || []).map(String)];
}

function questionHaystack(question) {
  return questionUnits(question).join(' ');
}

// ---------------------------------------------------------------------------
// 6. HTTP: JSON + SSE, with a manual cookie jar (no third-party cookie support)
// ---------------------------------------------------------------------------

function readSetCookies(response) {
  if (typeof response.headers.getSetCookie === 'function') {
    return response.headers.getSetCookie();
  }
  const raw = response.headers.get('set-cookie');
  if (!raw) return [];
  return raw.split(/,\s*(?=[^;,]+=)/);
}

// cookieFromSetCookies keeps the anonymous identity alive across
// clarify -> search -> archive. Without it the archive read would mint a new
// fzs_uid and 404 the decision.
function cookieFromSetCookies(setCookies) {
  for (const line of setCookies || []) {
    const match = /^\s*([^=;\s]+)=([^;]*)/.exec(String(line));
    if (match && match[1] === 'fzs_uid' && match[2]) {
      return `fzs_uid=${match[2]}`;
    }
  }
  return '';
}

async function postJSON(url, body, options = {}) {
  const headers = { 'content-type': 'application/json' };
  if (options.cookie) headers.cookie = options.cookie;
  const response = await fetch(url, {
    method: 'POST',
    headers,
    body: JSON.stringify(body),
    signal: AbortSignal.timeout(options.timeoutMs || 120000),
  });
  const raw = await response.text().catch(() => '');
  let json = null;
  try {
    json = JSON.parse(raw);
  } catch {
    json = null;
  }
  return {
    status: response.status,
    ok: response.ok,
    json,
    text: truncate(raw, 400),
    setCookies: readSetCookies(response),
  };
}

async function getJSON(url, options = {}) {
  const headers = {};
  if (options.cookie) headers.cookie = options.cookie;
  const response = await fetch(url, {
    method: 'GET',
    headers,
    signal: AbortSignal.timeout(options.timeoutMs || 60000),
  });
  const raw = await response.text().catch(() => '');
  let json = null;
  try {
    json = JSON.parse(raw);
  } catch {
    json = null;
  }
  return {
    status: response.status,
    ok: response.ok,
    json,
    text: truncate(raw, 400),
    setCookies: readSetCookies(response),
  };
}

function parseSSEFrame(frame) {
  let event = 'message';
  const dataLines = [];
  for (const line of frame.split('\n')) {
    if (line.startsWith(':')) continue; // heartbeat comment
    if (line.startsWith('event:')) {
      event = line.slice(6).trim();
      continue;
    }
    if (line.startsWith('data:')) {
      dataLines.push(line.slice(5).replace(/^ /, ''));
    }
  }
  if (dataLines.length === 0) return null;
  const raw = dataLines.join('\n');
  let data = raw;
  try {
    data = JSON.parse(raw);
  } catch {
    data = raw;
  }
  return { event, data, raw };
}

// streamSearch posts the answers and parses the SSE stream into an ordered event
// list. A non-SSE error body (402/401/503) is returned as a plain HTTP result so
// the caller can report the exact status instead of a parse error.
async function streamSearch(url, answers, options = {}) {
  const headers = { 'content-type': 'application/json', accept: 'text/event-stream' };
  if (options.cookie) headers.cookie = options.cookie;
  const response = await fetch(url, {
    method: 'POST',
    headers,
    body: JSON.stringify({ answers }),
    signal: AbortSignal.timeout(options.timeoutMs || 600000),
  });
  const setCookies = readSetCookies(response);
  const contentType = response.headers.get('content-type') || '';
  if (!response.ok || !contentType.includes('text/event-stream')) {
    const raw = await response.text().catch(() => '');
    return {
      status: response.status,
      contentType,
      events: [],
      setCookies,
      streamed: false,
      body: truncate(raw, 400),
      timedOut: false,
    };
  }
  const events = [];
  const decoder = new TextDecoder();
  let buffer = '';
  let timedOut = false;
  const reader = response.body.getReader();
  try {
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true }).replace(/\r\n/g, '\n');
      for (;;) {
        const index = buffer.indexOf('\n\n');
        if (index < 0) break;
        const frame = buffer.slice(0, index);
        buffer = buffer.slice(index + 2);
        const parsed = parseSSEFrame(frame);
        if (parsed) events.push(parsed);
      }
    }
    const tail = parseSSEFrame(buffer);
    if (tail) events.push(tail);
  } catch (error) {
    timedOut = error && (error.name === 'TimeoutError' || error.name === 'AbortError');
    if (!timedOut) {
      events.push({ event: 'client_error', data: { message: String(error && error.message ? error.message : error) }, raw: '' });
    }
  } finally {
    try {
      reader.releaseLock();
    } catch {
      /* already released */
    }
  }
  return { status: response.status, contentType, events, setCookies, streamed: true, body: '', timedOut };
}

function eventData(events, name) {
  for (let index = events.length - 1; index >= 0; index -= 1) {
    if (events[index].event === name) return events[index].data;
  }
  return null;
}

// ---------------------------------------------------------------------------
// 7. Trace discovery + projection
// ---------------------------------------------------------------------------

const TRACE_FILE_RE = /^(\d{8}_\d{6})_(search|clarify|simulate)_(.+)\.json$/;

function traceDirs(override) {
  const dirs = [];
  if (override) dirs.push(path.resolve(override));
  const fromEnv = (process.env.TRACE_LOG_DIR || '').trim();
  if (fromEnv) dirs.push(path.isAbsolute(fromEnv) ? fromEnv : path.join(REPO_ROOT, fromEnv));
  dirs.push(path.join(REPO_ROOT, 'logs', 'traces'));
  dirs.push(path.join(os.tmpdir(), 'fanzhesou-traces'));
  return unique(dirs);
}

// findSearchTrace returns the newest search trace written for this decision. The
// search handler finalizes its trace after the SSE stream closes, so this polls
// for a moment instead of racing the writer.
async function findSearchTrace(options) {
  const { decisionId, dirs, sinceMs, waitMs } = options;
  const deadline = Date.now() + Math.max(0, waitMs);
  let best = null;
  for (;;) {
    best = scanTraceDirs(dirs, decisionId, sinceMs);
    if (best || Date.now() >= deadline) return best;
    await sleep(250);
  }
}

// scanTraceDirs only returns a trace whose filename carries this decision id.
// v0.6.0 fixed a false-PASS: the previous `exact || fallback` returned the newest
// foreign search trace (shared logs/traces, 5s mtime window) whenever the current
// decision's trace was not flushed yet, so a slow/failed finalize could make every
// trace assertion read someone else's run and still pass. A missing trace must
// now fail loudly instead.
function scanTraceDirs(dirs, decisionId, sinceMs) {
  let exact = null;
  for (const dir of dirs) {
    let entries = [];
    try {
      entries = fs.readdirSync(dir, { withFileTypes: true });
    } catch {
      continue;
    }
    for (const entry of entries) {
      if (!entry.isFile()) continue;
      const match = TRACE_FILE_RE.exec(entry.name);
      if (!match || match[2] !== 'search') continue;
      if (match[3] !== decisionId) continue;
      const file = path.join(dir, entry.name);
      let stat;
      try {
        stat = fs.statSync(file);
      } catch {
        continue;
      }
      if (sinceMs && stat.mtimeMs + 5000 < sinceMs) continue;
      const candidate = { file, mtimeMs: stat.mtimeMs, size: stat.size };
      if (!exact || candidate.mtimeMs > exact.mtimeMs) exact = candidate;
    }
  }
  return exact;
}

function loadTrace(file) {
  const bytes = fs.readFileSync(file);
  let doc = null;
  try {
    doc = JSON.parse(bytes.toString('utf8'));
  } catch {
    doc = null;
  }
  return { file, bytes: bytes.length, sha256: sha256(bytes), doc };
}

function plannerQueries(trace) {
  const plan = trace && trace.planner && trace.planner.plan ? trace.planner.plan : {};
  const queries = [];
  for (const query of plan.buy_queries || []) queries.push(String(query));
  for (const option of plan.options || []) {
    for (const query of option.queries || []) queries.push(String(query));
  }
  if (plan.global_query) queries.push(String(plan.global_query));
  return unique(queries);
}

function globalRetrievalCalls(trace) {
  const rows = (trace && trace.raw_retrieval) || [];
  return rows.filter((row) => row && (row.source === 'global' || row.source === 'github')).length;
}

function stanceBatches(trace) {
  const section = (trace && trace.stance_gate) || {};
  return Array.isArray(section.batches) ? section.batches : [];
}

function stanceMissing(trace) {
  const section = (trace && trace.stance_gate) || {};
  const stats = section.stats || {};
  return {
    top: typeof section.missing_count === 'number' ? section.missing_count : null,
    stats: typeof stats.missing_count === 'number' ? stats.missing_count : null,
  };
}

function survivingCandidates(trace) {
  const funnel = (trace && trace.filter_funnel) || {};
  return Array.isArray(funnel.surviving_candidates) ? funnel.surviving_candidates : [];
}

function traceCardCount(trace) {
  const output = (trace && trace.final_output) || {};
  return Array.isArray(output.cards) ? output.cards.length : 0;
}

// ---------------------------------------------------------------------------
// 8. Result projection (archive payload is authoritative for cards/points)
// ---------------------------------------------------------------------------

function cardArticleKey(card) {
  if (card.source_id) return String(card.source_id);
  if (card.evidence_id) return String(card.evidence_id).split('_')[0];
  if (card.url) return String(card.url);
  return `card-${card.n}`;
}

function projectResult(payload, done) {
  const result = (payload && payload.result) || null;
  const evidence = (result && result.evidence) || [];
  const optionRegrets = (result && result.option_regrets) || [];
  const points = optionRegrets.length > 0
    ? optionRegrets.reduce((sum, option) => sum + ((option.regret_points || []).length), 0)
    : ((result && result.regret_points) || []).length;
  const cardArticles = evidence.map((card) => ({
    n: card.n,
    article: cardArticleKey(card),
    option: card.option || '',
  }));
  const perArticle = {};
  for (const card of cardArticles) {
    perArticle[card.article] = (perArticle[card.article] || 0) + 1;
  }
  const optionSummaries = optionRegrets
    .map((option) => ({
      option: (option.option && option.option.label) || option.option || '',
      summary: option.summary || '',
    }))
    .filter((option) => option.option);
  return {
    mode: (result && result.decision_mode) || (done && done.decision_mode) || '',
    cards: evidence.length,
    distinct_articles: Object.keys(perArticle).length,
    per_article: perArticle,
    card_articles: cardArticles,
    points,
    option_summaries: optionSummaries,
    top_summary: (result && result.summary) || '',
    options: ((result && result.options) || []).map((option) => option.label),
    evidence,
    option_regrets: optionRegrets,
    result_present: Boolean(result),
  };
}

// ---------------------------------------------------------------------------
// 9. The runner
// ---------------------------------------------------------------------------

const checks = [];
const logLines = [];
let healthInfo = null;

function log(line = '') {
  logLines.push(line);
  console.log(line);
}

function record(caseId, id, ok, evidence, extra = {}) {
  const meta = ASSERTIONS[id] || { group: 'extra', title: id };
  const entry = {
    case: caseId,
    id,
    title: meta.title,
    group: meta.group,
    status: ok ? 'PASS' : 'FAIL',
    evidence: truncate(evidence, 900),
    ...extra,
  };
  checks.push(entry);
  log(`${entry.status}  [${caseId}] ${meta.title}  [${entry.evidence}]`);
  return { ok: Boolean(ok), evidence: entry.evidence };
}

function pending(caseId, id, evidence) {
  const meta = ASSERTIONS[id] || { group: 'spec', title: id };
  const entry = {
    case: caseId,
    id,
    title: meta.title,
    group: meta.group,
    status: 'PENDING',
    evidence: truncate(evidence, 900),
  };
  checks.push(entry);
  log(`PENDING  [${caseId}] ${meta.title}  [${entry.evidence}]`);
}

function answersForCase(questions, caseDef, overrides) {
  const override = overrides[caseDef.id] || overrides[caseDef.query] || null;
  if (override) {
    if (Array.isArray(override)) {
      return override.map((item, index) => {
        if (typeof item === 'string') {
          return { question_id: `q${index + 1}`, chip: item, extra: '' };
        }
        return {
          question_id: String(item.question_id || `q${index + 1}`),
          chip: String(item.chip || item.answer || ''),
          extra: String(item.extra || ''),
        };
      });
    }
    if (override && Array.isArray(override.answers)) {
      return answersForCase(questions, caseDef, { [caseDef.id]: override.answers });
    }
  }
  return questions.map((question, index) => {
    const chips = Array.isArray(question.chips) ? question.chips.filter(Boolean) : [];
    const chip = chips.length > 0 ? String(chips[0]) : caseDef.fallback_answer;
    return { question_id: String(question.id || `q${index + 1}`), chip, extra: '' };
  });
}

function loadAnswersFile(file) {
  if (!file) return {};
  try {
    const parsed = JSON.parse(fs.readFileSync(path.resolve(file), 'utf8'));
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      throw new Error('answers 文件必须是 JSON 对象');
    }
    return parsed;
  } catch (error) {
    console.error(`读取 --answers-file 失败，改用「第一个 chip」: ${error.message}`);
    return {};
  }
}

async function runCase(caseDef, opts, overrides) {
  const startedMs = Date.now();
  const startedAt = new Date().toISOString();
  const record_ = {
    case: caseDef.id,
    title: caseDef.title,
    query: caseDef.query,
    expected_mode: caseDef.expected_mode,
    proves: caseDef.proves,
    started_at: startedAt,
    finished_at: null,
    decision_id: null,
    mode: null,
    clarify_questions: [],
    question_count: 0,
    clarify_degraded: null,
    answers: [],
    answer_policy: '',
    cards: 0,
    distinct_articles: 0,
    per_article: {},
    card_articles: [],
    points: 0,
    option_summaries: [],
    options: [],
    top_summary: '',
    zhihu_calls: 0,
    llm_calls: 0,
    global_calls: 0,
    gap_search_used: null,
    elapsed_ms: 0,
    elapsed_wall_ms: 0,
    trace_file: null,
    trace_sha256: null,
    trace_bytes: 0,
    trace_summary: {},
    evidence: [],
    option_regrets: [],
    http: {},
    assertions: [],
    error: null,
    status: 'FAIL',
  };
  const expectedIds = expectedAssertions(caseDef);
  const caseAssertions = [];
  const originalRecord = record;
  // Local recorder so every assertion of this case lands in record_.assertions too.
  const rec = (id, ok, evidence) => {
    const result = originalRecord(caseDef.id, id, ok, evidence);
    caseAssertions.push({ id, status: ok ? 'PASS' : 'FAIL', evidence: result.evidence, group: (ASSERTIONS[id] || {}).group || 'extra' });
    return result;
  };
  const recSafe = (id, fn) => {
    try {
      const outcome = fn();
      if (!outcome) return;
      rec(id, outcome.ok, outcome.evidence);
    } catch (error) {
      rec(id, false, `断言执行异常: ${error && error.message ? error.message : error}`);
    }
  };

  log('');
  log(`== 用例 ${caseDef.id} — ${caseDef.title} ==`);
  log(`   query: ${caseDef.query}`);

  let cookie = '';
  try {
    // ---- 1. clarify -------------------------------------------------------
    const clarifyUrl = `${opts.baseUrl}/api/v1/decisions/clarify`;
    const clarify = await postJSON(clarifyUrl, { decision_text: caseDef.query, source: 'manual' }, {
      timeoutMs: opts.clarifyTimeoutMs,
    });
    record_.http.clarify = { status: clarify.status, ok: clarify.ok };
    const freshCookie = cookieFromSetCookies(clarify.setCookies);
    if (freshCookie) cookie = freshCookie;
    if (!clarify.ok || !clarify.json) {
      throw new Error(`clarify HTTP ${clarify.status}: ${clarify.text}`);
    }
    const questions = Array.isArray(clarify.json.questions) ? clarify.json.questions : [];
    record_.decision_id = clarify.json.decision_id || null;
    record_.clarify_questions = questions.map((question) => ({
      id: question.id || '',
      text: question.text || '',
      chips: Array.isArray(question.chips) ? question.chips : [],
      allow_extra: Boolean(question.allow_extra),
    }));
    record_.question_count = questions.length;
    record_.clarify_degraded = Boolean(clarify.json.degraded);
    log(`   clarify: decision_id=${record_.decision_id} questions=${record_.question_count} degraded=${record_.clarify_degraded}`);
    for (const question of record_.clarify_questions) {
      log(`     ${question.id}: ${question.text}  chips=[${question.chips.join(' / ')}]`);
    }
    if (!record_.decision_id) {
      throw new Error('clarify 响应缺少 decision_id');
    }

    // ---- 2. answers -------------------------------------------------------
    const answers = answersForCase(questions, caseDef, overrides);
    record_.answers = answers;
    record_.answer_policy = answers.some((answer) => !answer.chip) ? 'fallback' : (opts.answersFile ? 'answers-file' : 'first-chip');
    log(`   回答: ${answers.map((answer) => `${answer.question_id}=${answer.chip}`).join(' | ')}`);

    // ---- 3. search (SSE) --------------------------------------------------
    const searchUrl = `${opts.baseUrl}/api/v1/decisions/${encodeURIComponent(record_.decision_id)}/search`;
    const searchStarted = Date.now();
    const stream = await streamSearch(searchUrl, answers, {
      cookie,
      timeoutMs: opts.searchTimeoutMs,
    });
    record_.elapsed_wall_ms = Date.now() - searchStarted;
    record_.http.search = {
      status: stream.status,
      content_type: stream.contentType,
      events: stream.events.map((event) => event.event),
      timed_out: stream.timedOut,
      body: stream.body,
    };
    const streamedCookie = cookieFromSetCookies(stream.setCookies);
    if (streamedCookie) cookie = streamedCookie;
    log(`   search: HTTP ${stream.status} events=[${unique(stream.events.map((event) => event.event)).join(', ')}] wall=${record_.elapsed_wall_ms}ms`);
    if (!stream.streamed) {
      throw new Error(`search HTTP ${stream.status}: ${stream.body}`);
    }
    const metaEvent = eventData(stream.events, 'meta');
    const done = eventData(stream.events, 'done');
    const errorEvent = eventData(stream.events, 'error');
    if (errorEvent) {
      throw new Error(`search SSE error: ${truncate(JSON.stringify(errorEvent), 240)}`);
    }
    if (!done) {
      throw new Error(`search SSE 没有 done 事件（timedOut=${stream.timedOut}）`);
    }
    record_.llm_calls = Number(done.llm_calls || 0);
    record_.zhihu_calls = Number(done.zhihu_calls || 0);
    record_.elapsed_ms = Number(done.elapsed_ms || 0);
    record_.gap_search_used = Boolean(done.verification && done.verification.gap_search_used);
    log(`   done: mode=${done.decision_mode || '?'} cards=${done.evidence_count} zhihu_calls=${record_.zhihu_calls} llm_calls=${record_.llm_calls} elapsed=${record_.elapsed_ms}ms gap=${record_.gap_search_used} quota_mode=${metaEvent && metaEvent.mode ? metaEvent.mode : '?'}`);

    // ---- 4. archive -------------------------------------------------------
    const archive = await getJSON(`${opts.baseUrl}/api/v1/decisions/${encodeURIComponent(record_.decision_id)}`, {
      cookie,
    });
    record_.http.archive = { status: archive.status, ok: archive.ok };
    if (!archive.ok || !archive.json) {
      log(`   archive: HTTP ${archive.status} — 用 done 事件兜底`);
    } else {
      const projected = projectResult(archive.json, done);
      record_.mode = projected.mode;
      record_.cards = projected.cards;
      record_.distinct_articles = projected.distinct_articles;
      record_.per_article = projected.per_article;
      record_.card_articles = projected.card_articles;
      record_.points = projected.points;
      record_.option_summaries = projected.option_summaries;
      record_.top_summary = projected.top_summary;
      record_.options = projected.options;
      record_.result_present = projected.result_present;
      record_.evidence = projected.evidence;
      record_.option_regrets = projected.option_regrets;
      if (!record_.mode) record_.mode = (done && done.decision_mode) || '';
      if (!record_.top_summary) record_.top_summary = (done && done.summary) || '';
    }
    if (!record_.mode) record_.mode = (done && done.decision_mode) || '';
    log(`   result: mode=${record_.mode} cards=${record_.cards} distinct_articles=${record_.distinct_articles} points=${record_.points} options=[${record_.options.join(', ')}]`);
    for (const summary of record_.option_summaries) {
      log(`     option_summary ${summary.option}: ${summary.summary}`);
    }
    log(`     top_summary: ${record_.top_summary}`);

    // ---- 5. trace ---------------------------------------------------------
    const dirs = traceDirs(opts.tracesDir);
    const found = await findSearchTrace({
      decisionId: record_.decision_id,
      dirs,
      sinceMs: searchStarted,
      waitMs: opts.traceWaitMs,
    });
    if (found) {
      const trace = loadTrace(found.file);
      record_.trace_file = path.relative(REPO_ROOT, found.file) || found.file;
      record_.trace_sha256 = trace.sha256;
      record_.trace_bytes = trace.bytes;
      const doc = trace.doc || {};
      record_.trace_summary = {
        pool_sentences: ((doc.atomic_pool && doc.atomic_pool.sentences) || []).length,
        planner_used_fallback: Boolean(doc.planner && doc.planner.used_fallback),
        planner_queries: plannerQueries(doc),
        stance_batches: stanceBatches(doc).length,
        batch_sizes: stanceBatches(doc).map((batch) => Number(batch.sentence_count || 0)),
        batch_articles: stanceBatches(doc).map((batch) => (batch.article_ids || []).length),
        stance_missing: stanceMissing(doc),
        stance_stats: (doc.stance_gate && doc.stance_gate.stats) || null,
        global_retrieval_calls: globalRetrievalCalls(doc),
        surviving_candidates: survivingCandidates(doc).length,
        candidates: survivingCandidates(doc),
        final_cards: traceCardCount(doc),
        timings_ms: (doc.final_output && doc.final_output.timings_ms) || null,
      };
      record_.global_calls = record_.trace_summary.global_retrieval_calls;
      log(`   trace: ${record_.trace_file} sha256=${trace.sha256.slice(0, 12)}… bytes=${trace.bytes}`);
      log(`     batches=${record_.trace_summary.stance_batches} sizes=[${record_.trace_summary.batch_sizes.join(',')}] articles=[${record_.trace_summary.batch_articles.join(',')}] missing=${JSON.stringify(record_.trace_summary.stance_missing)}`);
      log(`     planner queries: ${record_.trace_summary.planner_queries.join(' | ') || '(空)'}`);
    } else {
      log(`   trace: 未找到（已扫描 ${dirs.join(' ; ')}）`);
    }
  } catch (error) {
    record_.error = String(error && error.message ? error.message : error);
    log(`   !! 用例中断: ${record_.error}`);
  }

  // ---- 6. assertions ------------------------------------------------------
  // Every expected assertion is recorded exactly once: the ones the run could not
  // reach become FAIL with the abort reason, never silently disappear.
  const recordedIds = new Set(caseAssertions.map((item) => item.id));
  const missingAssertion = (id, evidence) => {
    const meta = ASSERTIONS[id] || { title: id, group: 'extra' };
    const reason = record_.error ? `用例中断，未执行：${record_.error}` : `未执行（无数据）：${evidence || '缺少 payload'}`;
    rec(id, false, reason);
  };

  for (const id of expectedIds) {
    if (recordedIds.has(id)) continue;
    try {
      evaluateAssertion(id, caseDef, record_, (checkId, ok, evidence) => rec(
        checkId,
        ok,
        record_.error ? `用例中断(${record_.error})；${evidence}` : evidence,
      ));
    } catch (error) {
      missingAssertion(id, String(error && error.message ? error.message : error));
    }
  }

  record_.assertions = caseAssertions;
  record_.finished_at = new Date().toISOString();
  record_.duration_ms = Date.now() - startedMs;
  const failed = caseAssertions.filter((item) => item.status === 'FAIL').length;
  record_.status = failed === 0 ? 'PASS' : 'FAIL';
  log(`   => ${record_.status}（${caseAssertions.filter((item) => item.status === 'PASS').length} PASS / ${failed} FAIL）`);
  return record_;
}

// evaluateAssertion is the single dispatcher used for every expected assertion of
// a case. It is idempotent: the runner calls it for ids that were not already
// recorded while streaming.
function evaluateAssertion(id, caseDef, run, rec) {
  const questions = run.clarify_questions || [];
  switch (id) {
    case 'question_count':
      return rec(id, questions.length === 3, `questions=${questions.length} ids=${questions.map((q) => q.id).join('|') || '(空)'} texts=${truncate(questions.map((q) => q.text).join(' / '), 260)}`);
    case 'question_no_timing': {
      const hits = [];
      for (const question of questions) {
        for (const term of QUESTION_BANNED) {
          if (String(question.text || '').includes(term)) hits.push(`${question.id}:${term}`);
        }
      }
      const texts = truncate(questions.map((q) => q.text).join(' / '), 260);
      return rec(id, hits.length === 0, hits.length === 0 ? `无禁用词；questions=${texts}` : `命中 ${hits.join(', ')}；questions=${texts}`);
    }
    case 'large_ticket': {
      const financial = questions.filter((q) => containsAny(questionHaystack(q), FINANCIAL_WORDS).length > 0);
      const category = questions.filter((q) => containsAny(questionHaystack(q), CAR_CONSTRAINT_WORDS).length > 0);
      const finWords = unique(financial.flatMap((q) => containsAny(questionHaystack(q), FINANCIAL_WORDS)));
      const catWords = unique(category.flatMap((q) => containsAny(questionHaystack(q), CAR_CONSTRAINT_WORDS)));
      const ok = financial.length >= 1 && category.length >= 1;
      return rec(id, ok, `财务能力: q=${financial.map((q) => q.id).join(',') || '无'} 命中=${finWords.join('/') || '无'}；品类约束: q=${category.map((q) => q.id).join(',') || '无'} 命中=${catWords.join('/') || '无'}`);
    }
    case 'compare_asymmetric': {
      const units = [];
      for (const question of questions) units.push(...questionUnits(question));
      const labels = Object.keys(COMPARE_AXES);
      const present = labels.filter((label) => units.some((unit) => unit.includes(label)));
      const axesFor = (label) => {
        const own = units.filter((unit) => unit.includes(label));
        return unique(own.flatMap((unit) => containsAny(unit, COMPARE_AXES[label])));
      };
      const aHits = axesFor('A卡');
      const nHits = axesFor('N卡');
      const ok = present.length === labels.length && aHits.length > 0 && nHits.length > 0;
      return rec(id, ok, `出现标签=${present.join('/') || '无'}；A卡轴=${aHits.join('/') || '无'}；N卡轴=${nHits.join('/') || '无'}；units=${truncate(units.join(' | '), 300)}`);
    }
    case 'planner_negative_terms': {
      const queries = (run.trace_summary && run.trace_summary.planner_queries) || [];
      const joined = queries.join(' ');
      const preferred = containsAny(joined, PREFERRED_NEGATIVE);
      const banned = containsAny(joined, BANNED_GENERIC);
      const ok = queries.length > 0 && preferred.length >= 1 && banned.length === 0;
      return rec(id, ok, `planner 查询(${queries.length})=${truncate(queries.join(' | '), 420) || '(空，trace 缺失?)'}；后悔类命中=${preferred.join('/') || '无'}；攻略类命中=${banned.join('/') || '无'}`);
    }
    case 'stance_batch_limits': {
      const batches = (run.trace_summary && run.trace_summary.batch_sizes) || [];
      const rows = batches.map((size, index) => ({
        index,
        size: Number(size || 0),
        articles: Number(((run.trace_summary && run.trace_summary.batch_articles) || [])[index] || 0),
      }));
      const bad = rows.filter((row) => row.size > STANCE_MAX_SENTENCES || row.articles > STANCE_MAX_ARTICLES);
      const ok = rows.length >= 1 && bad.length === 0;
      return rec(id, ok, rows.length === 0 ? 'trace 中没有 stance_gate.batches（gate 未运行或 trace 缺失）' : `batches=${rows.length} 详情=${rows.map((row) => `#${row.index}:${row.size}句/${row.articles}篇`).join(' ')}；超限=${bad.length}`);
    }
    case 'stance_missing_zero': {
      const missing = (run.trace_summary && run.trace_summary.stance_missing) || { top: null, stats: null };
      const stats = (run.trace_summary && run.trace_summary.stance_stats) || {};
      const ok = missing.top === 0 && missing.stats === 0;
      return rec(id, ok, `stance_gate.missing_count=${missing.top === null ? '缺失' : missing.top} stats.missing_count=${missing.stats === null ? '缺失' : missing.stats}；judged=${stats.judged == null ? '?' : stats.judged} picked=${stats.picked == null ? '?' : stats.picked} rejected=${stats.rejected == null ? '?' : stats.rejected} pool=${(run.trace_summary && run.trace_summary.pool_sentences) || '?'}`);
    }
    case 'stance_card_per_article': {
      const perArticle = run.per_article || {};
      const counts = Object.values(perArticle).map(Number);
      const maxCards = counts.length > 0 ? Math.max(...counts) : 0;
      const sparse = run.distinct_articles < STANCE_SPARSE_ARTICLES;
      const cap = sparse ? STANCE_SPARSE_ARTICLE_CAP : 1;
      const ok = run.cards >= 1 && maxCards <= cap;
      return rec(id, ok, `cards=${run.cards} distinct_articles=${run.distinct_articles} 每篇卡数=${JSON.stringify(perArticle)} 上限=${cap}（${sparse ? 'distinct<3' : 'distinct>=3'}）`);
    }
    case 'top_summary_diverse': {
      const summary = String(run.top_summary || '').trim();
      const evidence = (run.evidence || [])[0] || null;
      const headline = evidence ? String(evidence.summary || '').trim() : '';
      const title = evidence ? String(evidence.title || '').trim() : '';
      const template = OLD_SUMMARY_TEMPLATE_RE.test(summary) || /最可能后悔\s*[：:]/.test(summary);
      const restates = summary !== '' && ((headline !== '' && summary === headline) || (title !== '' && summary === title));
      const ok = summary !== '' && !restates && !template;
      const reasons = [];
      if (summary === '') reasons.push('摘要为空');
      if (restates) reasons.push('与第一张卡的 summary/标题完全相同');
      if (template) reasons.push('命中 v0.5 模板「选…最可能后悔：」');
      return rec(id, ok, reasons.length > 0 ? `${reasons.join('；')}；summary=${truncate(summary, 220)}` : `summary=${truncate(summary, 300)}；第一张卡 summary=${truncate(headline, 80) || '(空)'} title=${truncate(title, 60) || '(空)'}`);
    }
    case 'small_consumer': {
      const hits = questions.filter((q) => containsAny(questionHaystack(q), SMALL_CONSUMER_WORDS).length > 0);
      const words = unique(hits.flatMap((q) => containsAny(questionHaystack(q), SMALL_CONSUMER_WORDS)));
      return rec(id, hits.length >= 1, `命中=${words.join('/') || '无'}；questions=${truncate(questions.map((q) => q.text).join(' / '), 260)}`);
    }
    case 'candidate_order': {
      const candidates = (run.trace_summary && run.trace_summary.candidates) || [];
      if (candidates.length === 0) {
        return rec(id, false, 'trace 中没有 filter_funnel.surviving_candidates（trace 缺失或漏斗为空）');
      }
      const rankOf = (candidate) => {
        const kind = String(candidate.source_kind || '');
        if (kind === 'zhihu_comment') return 2;
        if (kind === 'global') return 9; // family boundary, checked separately
        const type = String(candidate.content_type || '').toLowerCase();
        if (type === '' || type === 'answer') return 0;
        return 1;
      };
      const ranks = candidates.map(rankOf);
      const monotonic = ranks.every((rank, index) => index === 0 || ranks[index - 1] <= rank);
      const zhihuIndexes = candidates.map((candidate, index) => (String(candidate.source_kind || '') === 'global' ? -1 : index)).filter((index) => index >= 0);
      const globalIndexes = candidates.map((candidate, index) => (String(candidate.source_kind || '') === 'global' ? index : -1)).filter((index) => index >= 0);
      const familyOk = globalIndexes.length === 0 || zhihuIndexes.length === 0 || Math.min(...globalIndexes) > Math.max(...zhihuIndexes);
      const commentVotes = candidates.filter((candidate) => String(candidate.source_kind || '') === 'zhihu_comment').map((candidate) => Number(candidate.votes || 0));
      const votesOk = commentVotes.every((votes) => votes === 0);
      const ok = monotonic && familyOk && votesOk;
      return rec(id, ok, `候选 ${candidates.length} 个 rank=[${ranks.join(',')}] 单调=${monotonic} zhihu在前=${familyOk} 评论votes=[${commentVotes.join(',') || '无评论'}] votes全0=${votesOk}；details=${truncate(candidates.map((candidate) => `${candidate.key || '?'}:${candidate.source_kind}/${candidate.content_type}/${candidate.votes}`).join(' '), 320)}`);
    }
    case 'cards_and_points': {
      const options = run.options || [];
      const perOptionCards = {};
      for (const card of run.card_articles || []) {
        const option = card.option || '';
        perOptionCards[option] = (perOptionCards[option] || 0) + 1;
      }
      const perOptionPoints = {};
      for (const option of run.option_regrets || []) {
        const label = (option.option && option.option.label) || '';
        perOptionPoints[label] = (option.regret_points || []).length;
      }
      const compare = run.mode === 'compare';
      let ok = run.cards >= 1 && run.points >= 1;
      const notes = [];
      if (compare) {
        for (const option of options) {
          const cards = perOptionCards[option] || 0;
          const points = perOptionPoints[option] || 0;
          if (cards < 1 || points < 1) {
            ok = false;
            notes.push(`${option}: 卡=${cards} 点=${points}`);
          }
        }
      }
      return rec(id, ok, `mode=${run.mode || '?'} cards=${run.cards} points=${run.points}${compare ? ` 选项覆盖=${JSON.stringify(perOptionPoints)}${notes.length ? ` 缺口=${notes.join('；')}` : ''}` : ''}`);
    }
    case 'mode_correct': {
      const expected = caseDef.expected_mode;
      const ok = run.mode === expected;
      return rec(id, ok, `期望=${expected} 实际=${run.mode || '(缺失)'}`);
    }
    case 'option_summaries_distinct': {
      const summaries = run.option_summaries || [];
      const options = run.options || [];
      const texts = summaries.map((item) => String(item.summary || '').trim()).filter(Boolean);
      const covered = options.every((option) => summaries.some((item) => item.option === option && String(item.summary || '').trim() !== ''));
      const ok = options.length >= 2 && covered && unique(texts).length === texts.length && texts.length >= options.length;
      return rec(id, ok, `options=[${options.join(',')}] summaries=${JSON.stringify(summaries)} 覆盖=${covered} 去重后=${unique(texts).length}/${texts.length}`);
    }
    default:
      return rec(id, false, `未知断言 id: ${id}`);
  }
}

function expectedAssertions(caseDef) {
  const ids = [
    'question_count',
    'question_no_timing',
    'planner_negative_terms',
    'stance_batch_limits',
    'stance_missing_zero',
    'stance_card_per_article',
    'top_summary_diverse',
    'candidate_order',
    'cards_and_points',
    'mode_correct',
  ];
  if (caseDef.large_ticket) ids.push('large_ticket');
  if (caseDef.small_consumer) ids.push('small_consumer');
  if (caseDef.expected_mode === 'compare') {
    ids.push('compare_asymmetric');
    ids.push('option_summaries_distinct');
  }
  return ids;
}

// ---------------------------------------------------------------------------
// 10. Budget + summary
// ---------------------------------------------------------------------------

function budgetCheck(results, opts) {
  const executed = results.filter((item) => item.decision_id);
  const zhihu = executed.reduce((sum, item) => sum + Number(item.zhihu_calls || 0), 0);
  const global = executed.reduce((sum, item) => sum + Number(item.global_calls || 0), 0);
  const total = zhihu + global;
  // The whole-suite budget is only meaningful when all three cases really ran,
  // each one produced a done event, and each one left a trace. A crashed case or
  // a missing trace would silently under-count the global calls, so it stays
  // PENDING instead of passing a number that is too low.
  const withoutTrace = executed.filter((item) => !item.trace_file).length;
  const complete = executed.length === CASES.length
    && executed.every((item) => item.http && item.http.search && item.http.search.status === 200)
    && withoutTrace === 0;
  const notes = [];
  if (executed.length !== CASES.length) notes.push(`仅 ${executed.length}/${CASES.length} 用例完成`);
  if (withoutTrace > 0) notes.push(`${withoutTrace} 个用例缺 trace（global 调用数会被低估）`);
  const evidence = `zhihu=${zhihu} + global=${global} = ${total}/${ZHIHU_BUDGET}${notes.length > 0 ? `（${notes.join('；')}，未覆盖完整预算）` : ''}`;
  log('');
  log(`zhihu_calls=${total}/${ZHIHU_BUDGET}`);
  log(`zhihu_calls_breakdown zhihu=${zhihu} global=${global} total=${total}`);
  if (!complete) {
    pending('all', 'zhihu_budget', evidence);
    return { zhihu, global, total, status: 'PENDING', evidence };
  }
  const ok = total <= ZHIHU_BUDGET;
  record('all', 'zhihu_budget', ok, evidence);
  return { zhihu, global, total, status: ok ? 'PASS' : 'FAIL', evidence };
}

function countsOf(list) {
  const counts = { pass: 0, fail: 0, pending: 0 };
  for (const item of list) {
    if (item.status === 'PASS') counts.pass += 1;
    else if (item.status === 'FAIL') counts.fail += 1;
    else counts.pending += 1;
  }
  return counts;
}

function writeOutputs(results, opts, budget) {
  const outPath = path.resolve(opts.out);
  const logPath = outPath.replace(/\.json$/i, '') + '.log';
  const finishedAt = new Date().toISOString();
  const allChecks = results.flatMap((item) => item.assertions.map((assertion) => ({
    case: item.case,
    ...assertion,
    title: (ASSERTIONS[assertion.id] || {}).title || assertion.id,
  })));
  const globalChecks = checks.filter((check) => check.case === 'all');
  const flat = allChecks.concat(globalChecks.map((check) => ({
    case: check.case,
    id: check.id,
    title: check.title,
    group: check.group,
    status: check.status,
    evidence: check.evidence,
  })));
  const counts = countsOf(flat);
  const payload = {
    suite: 'fanzhesou-v06-three-cases',
    version: VERSION,
    run_id: RUN_ID,
    started_at: STARTED_AT.toISOString(),
    finished_at: finishedAt,
    base_url: opts.baseUrl,
    dry_run: false,
    health: healthInfo,
    budget: {
      zhihu_calls_max: ZHIHU_BUDGET,
      zhihu_calls: budget.zhihu,
      global_calls: budget.global,
      data_api_calls: budget.total,
      status: budget.status,
    },
    counts,
    status: counts.fail === 0 ? (counts.pending === 0 ? 'PASS' : 'PENDING') : 'FAIL',
    cases: results.map((item) => ({
      case: item.case,
      title: item.title,
      query: item.query,
      expected_mode: item.expected_mode,
      decision_id: item.decision_id,
      mode: item.mode,
      clarify_questions: item.clarify_questions,
      question_count: item.question_count,
      answers: item.answers,
      cards: item.cards,
      distinct_articles: item.distinct_articles,
      per_article: item.per_article,
      points: item.points,
      option_summaries: item.option_summaries,
      top_summary: item.top_summary,
      zhihu_calls: item.zhihu_calls,
      llm_calls: item.llm_calls,
      global_calls: item.global_calls,
      gap_search_used: item.gap_search_used,
      elapsed_ms: item.elapsed_ms,
      elapsed_wall_ms: item.elapsed_wall_ms,
      trace_file: item.trace_file,
      trace_sha256: item.trace_sha256,
      trace_bytes: item.trace_bytes,
      trace_summary: item.trace_summary,
      http: item.http,
      status: item.status,
      error: item.error,
      duration_ms: item.duration_ms,
    })),
    asserts: flat,
  };
  ensureDir(path.dirname(outPath));
  const tmp = `${outPath}.tmp`;
  fs.writeFileSync(tmp, `${JSON.stringify(payload, null, 2)}\n`, 'utf8');
  fs.renameSync(tmp, outPath);
  const header = [
    `# FanZheSou ${VERSION} 三用例验收 — ${payload.status}（${counts.pass} PASS / ${counts.fail} FAIL / ${counts.pending} PENDING）`,
    `# run_id: ${RUN_ID}  base_url: ${opts.baseUrl}`,
    `# started: ${payload.started_at}  finished: ${finishedAt}`,
    `# zhihu_calls: ${budget.total}/${ZHIHU_BUDGET}（zhihu=${budget.zhihu} + global=${budget.global}）`,
    `# 证据: ${path.relative(REPO_ROOT, outPath)}（真实 UGC 引文，按 .gitignore 不入库）`,
    '',
  ].join('\n');
  fs.writeFileSync(logPath, `${header}${logLines.join('\n')}\n`, 'utf8');
  return { outPath, logPath, payload, counts };
}

// ---------------------------------------------------------------------------
// 12. Dry-run: print the plan and every assertion, make no request
// ---------------------------------------------------------------------------

function printDryRun(opts, selected) {
  const dirs = traceDirs(opts.tracesDir);
  const outPath = path.resolve(opts.out);
  const line = '='.repeat(78);
  log(line);
  log(`FanZheSou ${VERSION} 验收 harness — qa/v06/tests/three-cases.mjs`);
  log(`模式        : DRY-RUN（不发起任何 HTTP 请求，0 次计费调用）`);
  log(`base_url    : ${opts.baseUrl}`);
  log(`仓库根      : ${REPO_ROOT}`);
  log(`结果文件    : ${outPath}（dry-run 不写）`);
  log(`日志文件    : ${outPath.replace(/\.json$/i, '')}.log（dry-run 不写）`);
  log(`trace 目录  : ${dirs.join(' ; ')}`);
  log(`调用预算    : ${CASES.length} 个用例合计 <= ${ZHIHU_BUDGET} 次 data API 调用（zhihu_search + global_search）`);
  log(`匿名身份    : 每个用例一个全新 fzs_uid（免费额度 2 次/身份，复用会让第 3 个用例 402）`);
  log(`超时        : clarify=${opts.clarifyTimeoutMs}ms search=${opts.searchTimeoutMs}ms trace-wait=${opts.traceWaitMs}ms`);
  if (opts.only) log(`--only      : ${opts.only}（只跑命中该子串的用例；整包预算断言将记为 PENDING）`);
  if (opts.answersFile) log(`--answers   : ${opts.answersFile}（覆盖默认「第一个 chip」）`);
  log(line);
  selected.forEach((caseDef, index) => {
    log('');
    log(`用例 ${index + 1}/${selected.length}  ${caseDef.id} — ${caseDef.title}`);
    log(`  query      : ${caseDef.query}`);
    log(`  预期 mode  : ${caseDef.expected_mode}`);
    log(`  HTTP 计划  :`);
    log(`    1) POST ${opts.baseUrl}/api/v1/decisions/clarify`);
    log(`       body {"decision_text":${JSON.stringify(caseDef.query)},"source":"manual"} → 记录 decision_id / questions，保存响应里的 fzs_uid`);
    log(`    2) POST ${opts.baseUrl}/api/v1/decisions/{decision_id}/search`);
    log(`       body {"answers":[{"question_id":"q1","chip":"<第一个 chip>"},…]} → 解析 SSE（meta/stage/evidence/regret/summary/done）`);
    log(`    3) GET  ${opts.baseUrl}/api/v1/decisions/{decision_id} → 归档 clarify/result（卡片、后悔点、摘要）`);
    log(`    4) 读取 ${dirs[0]}/*_search_{decision_id}.json → planner / stance_gate / filter_funnel / final_output`);
    log(`  回答策略    : 每题取 chips[0]；没有 chip 时用自然回答「${caseDef.fallback_answer}」`);
    log(`  该用例证明  : ${caseDef.proves}`);
    log(`  断言        : ${expectedAssertions(caseDef).map((id) => `${id}[${(ASSERTIONS[id] || {}).group || 'extra'}]`).join(', ')}`);
  });
  log('');
  log(line);
  log('断言清单（真实运行时逐条 PASS/FAIL，evidence 会写入 results JSON）');
  log(line);
  const order = ['question_count', 'question_no_timing', 'large_ticket', 'compare_asymmetric', 'small_consumer', 'planner_negative_terms', 'stance_batch_limits', 'stance_missing_zero', 'stance_card_per_article', 'top_summary_diverse', 'option_summaries_distinct', 'candidate_order', 'cards_and_points', 'mode_correct', 'zhihu_budget'];
  for (const id of order) {
    const meta = ASSERTIONS[id];
    log(`  ${pad(id, 24)} ${pad(`[${meta.group}]`, 8)} ${meta.title}`);
    log(`  ${''.padEnd(24)} 判据: ${meta.criterion}`);
  }
  log('');
  log('预算数学');
  log('  基础调用（不含补搜）:');
  log('    case 2 compare : 2 选项 × 2 条查询 = 4 次 zhihu_search + 1 次 global_search = 5');
  log('    case 1 buy     : 3 条查询 + 1 次 global_search = 4（小米SU7 非技术决策，不发 github）');
  log('    case 3 buy     : 3 条查询 + 1 次 global_search = 4（扫地机器人 非技术决策，不发 github）');
  log('    小计            = 13');
  log('  最坏情况: 最多 1 轮补搜（≤2 条 zhihu_search）= 15；技术类 buy_or_not 才会再发 1 次 github = 16。');
  log('  因此三个用例的硬上限是 16，超过即 FAIL。');
  log('  计数口径: 每个用例的 done.zhihu_calls（zhihu_search）加上 trace.raw_retrieval 里 source=global/github 的条目。');
  log('  只有 3 个用例全部跑完且 search 均为 200 才判定；--only 诊断跑记为 PENDING。');
  log('');
  log('产物（真实运行时）');
  log(`  ${outPath}`);
  log(`  ${outPath.replace(/\.json$/i, '')}.log`);
  log(`  logs/traces/*_search_<decision_id>.json（trace，仓库 gitignore）`);
  log('');
  log(`DRY-RUN OK：0 次 HTTP 调用。真实运行请去掉 --dry-run（会计费）。`);
}

// ---------------------------------------------------------------------------
// 12b. Self-test: synthetic fixtures prove the assertion machinery itself works
//      (no HTTP, no backend). Run with `--self-test`.
// ---------------------------------------------------------------------------

function fixtureBase(overrides) {
  const base = {
    clarify_questions: [],
    trace_summary: {
      pool_sentences: 42,
      planner_queries: [],
      batch_sizes: [30, 12],
      batch_articles: [3, 2],
      stance_missing: { top: 0, stats: 0 },
      stance_stats: { judged: 42, picked: 9, rejected: 33 },
      candidates: [
        { key: 'k1', source_kind: 'zhihu_argument', content_type: 'answer', votes: 120 },
        { key: 'k2', source_kind: 'zhihu_argument', content_type: 'article', votes: 80 },
        { key: 'k3', source_kind: 'zhihu_comment', content_type: 'answer', votes: 0 },
        { key: 'k4', source_kind: 'global', content_type: '', votes: 30 },
      ],
    },
    mode: 'buy_or_not',
    cards: 3,
    distinct_articles: 3,
    per_article: { P1: 1, P2: 1, P3: 1 },
    card_articles: [
      { n: 1, article: 'P1', option: '' },
      { n: 2, article: 'P2', option: '' },
      { n: 3, article: 'P3', option: '' },
    ],
    points: 3,
    option_regrets: [],
    option_summaries: [],
    options: [],
    top_summary: '这笔钱怎么出、充电条件和后排空间，是你最可能后悔的三笔账。',
    evidence: [{ summary: '卡一摘要', title: '卡一标题', quote: '卡一原句' }],
  };
  const merged = { ...base, ...overrides };
  merged.trace_summary = { ...base.trace_summary, ...(overrides && overrides.trace_summary ? overrides.trace_summary : {}) };
  return merged;
}

function evaluateFixture(caseDef, run) {
  const out = {};
  for (const id of expectedAssertions(caseDef)) {
    const collector = (checkId, ok, evidence) => {
      out[checkId] = { status: ok ? 'PASS' : 'FAIL', evidence };
      return { ok, evidence };
    };
    evaluateAssertion(id, caseDef, run, collector);
  }
  return out;
}

function runSelfTest() {
  let passed = 0;
  let failed = 0;
  const expect = (name, actual, expected) => {
    const problems = [];
    for (const [id, status] of Object.entries(expected)) {
      const got = actual[id] ? actual[id].status : 'MISSING';
      if (got !== status) problems.push(`${id}: 期望 ${status} 实得 ${got}（${actual[id] ? truncate(actual[id].evidence, 120) : '无记录'}）`);
    }
    if (problems.length === 0) {
      passed += 1;
      log(`PASS  selftest ${name}`);
    } else {
      failed += 1;
      log(`FAIL  selftest ${name}  [${problems.join('；')}]`);
    }
  };

  const allPass = (actual) => Object.fromEntries(Object.keys(actual).map((id) => [id, 'PASS']));

  // 1. Well-formed buy case — every assertion must pass.
  const goodBuy = fixtureBase({
    clarify_questions: [
      { id: 'q1', text: '这笔钱是全款轻松拿下，还是需要分期/动用大部分积蓄？', chips: ['全款轻松', '需要分期', '动用大部分积蓄'] },
      { id: 'q2', text: '你平时靠什么充电，有没有私人充电桩？', chips: ['有私人充电桩', '小区能装但没装', '只能公共充电'] },
      { id: 'q3', text: '后排经常坐满人吗，空间对你重要吗？', chips: ['经常坐满人', '偶尔坐人', '基本自己开'] },
    ],
    trace_summary: {
      planner_queries: [
        '小米SU7 充电 续航 后悔',
        '小米SU7 后排 空间 后悔',
        '小米SU7 分期 月供 后悔',
      ],
    },
  });
  expect('good-buy', evaluateFixture(CASES[0], goodBuy), allPass(evaluateFixture(CASES[0], goodBuy)));

  // 2. Well-formed compare case — asymmetric axes + per-option summaries.
  const goodCompare = fixtureBase({
    clarify_questions: [
      { id: 'q1', text: 'A卡和N卡，你更怕哪一边的翻车？', chips: ['A卡掉驱动', 'N卡显存不够', '两边都怕'] },
      { id: 'q2', text: '你更离不开A卡的独有能力，还是N卡的？', chips: ['A卡独有能力', 'N卡独有能力', '两边都要'] },
      { id: 'q3', text: '如果选错要换回另一边，你最能够承受哪种损失？', chips: ['折价换卡', '重装驱动', '时间精力'] },
    ],
    trace_summary: {
      planner_queries: ['A卡 掉驱动 换回 N卡', 'N卡 显存不够 换回 A卡'],
    },
    mode: 'compare',
    options: ['A卡', 'N卡'],
    distinct_articles: 2,
    per_article: { P1: 1, P2: 1 },
    card_articles: [
      { n: 1, article: 'P1', option: 'A卡' },
      { n: 2, article: 'P2', option: 'N卡' },
    ],
    points: 2,
    option_regrets: [
      { option: { label: 'A卡' }, regret_points: [{ title: 'A卡点' }], summary: '你怕折腾驱动，A卡的代价主要在这里。' },
      { option: { label: 'N卡' }, regret_points: [{ title: 'N卡点' }], summary: '你常玩显存吃紧的新作，N卡同价位显存是硬伤。' },
    ],
    option_summaries: [
      { option: 'A卡', summary: '你怕折腾驱动，A卡的代价主要在这里。' },
      { option: 'N卡', summary: '你常玩显存吃紧的新作，N卡同价位显存是硬伤。' },
    ],
    top_summary: '两边的代价不同：A卡是驱动折腾，N卡是同价位显存吃紧。',
    evidence: [{ summary: 'A卡卡一摘要', title: 'A卡卡一标题' }],
  });
  expect('good-compare', evaluateFixture(CASES[1], goodCompare), allPass(evaluateFixture(CASES[1], goodCompare)));

  // 3. Broken buy case — timing questions, one giant batch, missing sentences,
  //    card stacking on one article, template summary, poisoned queries.
  const badBuy = fixtureBase({
    clarify_questions: [
      { id: 'q1', text: '什么时候买最新款最合适？', chips: ['马上买', '再等等', '看情况'] },
      { id: 'q2', text: '你为什么要买扫地机器人？', chips: ['图省事', '家里脏', '别人都有'] },
      { id: 'q3', text: '买哪款配置更划算？', chips: ['入门款', '旗舰款', '还没定'] },
    ],
    trace_summary: {
      planner_queries: ['扫地机器人 避坑 攻略 值得买'],
      batch_sizes: [40],
      batch_articles: [4],
      stance_missing: { top: 2, stats: 2 },
      candidates: [
        { key: 'k1', source_kind: 'zhihu_comment', content_type: 'answer', votes: 120 },
        { key: 'k2', source_kind: 'zhihu_argument', content_type: 'answer', votes: 10 },
      ],
    },
    per_article: { P1: 2, P2: 1, P3: 1 },
    top_summary: '选扫地机器人最可能后悔：使用代价',
  });
  const badBuyResult = evaluateFixture(CASES[2], badBuy);
  expect('bad-buy', badBuyResult, {
    question_count: 'PASS',
    question_no_timing: 'FAIL',
    small_consumer: 'FAIL',
    planner_negative_terms: 'FAIL',
    stance_batch_limits: 'FAIL',
    stance_missing_zero: 'FAIL',
    stance_card_per_article: 'FAIL',
    top_summary_diverse: 'FAIL',
    candidate_order: 'FAIL',
    cards_and_points: 'PASS',
    mode_correct: 'PASS',
  });

  // 4. Generic compare questions must not look asymmetric.
  const genericCompare = fixtureBase({
    clarify_questions: [
      { id: 'q1', text: 'A卡和N卡哪个更适合你？', chips: ['A卡', 'N卡', '都行'] },
      { id: 'q2', text: '你平时的预算大概多少？', chips: ['3000以内', '3000-5000', '5000以上'] },
      { id: 'q3', text: '你打算用几年？', chips: ['1-2年', '2-3年', '3年以上'] },
    ],
    trace_summary: { planner_queries: ['显卡 后悔 吐槽'] },
    mode: 'compare',
    options: ['A卡', 'N卡'],
    distinct_articles: 2,
    per_article: { P1: 1, P2: 1 },
    card_articles: [
      { n: 1, article: 'P1', option: 'A卡' },
      { n: 2, article: 'P2', option: 'N卡' },
    ],
    points: 2,
    option_regrets: [
      { option: { label: 'A卡' }, regret_points: [{ title: 'A' }] },
      { option: { label: 'N卡' }, regret_points: [{ title: 'N' }] },
    ],
    option_summaries: [{ option: 'A卡', summary: '同一句摘要' }, { option: 'N卡', summary: '同一句摘要' }],
    top_summary: '两边各有各的后悔，先看原句。',
    evidence: [{ summary: '卡一摘要', title: '卡一标题' }],
  });
  expect('generic-compare', evaluateFixture(CASES[1], genericCompare), {
    compare_asymmetric: 'FAIL',
    option_summaries_distinct: 'FAIL',
    stance_card_per_article: 'PASS',
    top_summary_diverse: 'PASS',
  });

  // 5. A rescued comment ranked above a native answer must fail.
  const badOrder = fixtureBase({
    trace_summary: {
      planner_queries: ['扫地机器人 吃灰 闲置 后悔'],
      candidates: [
        { key: 'k1', source_kind: 'zhihu_comment', content_type: 'answer', votes: 900 },
        { key: 'k2', source_kind: 'zhihu_argument', content_type: 'answer', votes: 10 },
      ],
    },
    clarify_questions: [
      { id: 'q1', text: '买回来你大概多久用一次？', chips: ['每天都用', '每周几次', '大概率吃灰'] },
      { id: 'q2', text: '维护、清理或耗材，你能接受到什么程度？', chips: ['愿意每周弄', '每月一次', '完全不想动手'] },
      { id: 'q3', text: '家里现在有替代方案吗？', chips: ['已有同类', '可以手动做', '完全没替代'] },
    ],
  });
  expect('bad-candidate-order', evaluateFixture(CASES[2], badOrder), { candidate_order: 'FAIL' });

  log('');
  log(`SELFTEST: ${passed} passed, ${failed} failed（0 次 HTTP 调用）`);
  return failed === 0 ? 0 : 1;
}

// ---------------------------------------------------------------------------
// 13. main
// ---------------------------------------------------------------------------

async function main() {
  const opts = parseArgs(process.argv.slice(2));
  if (opts.help) {
    process.stdout.write(HELP);
    return 0;
  }
  const selected = CASES.filter((caseDef) => {
    if (!opts.only) return true;
    const needle = opts.only.toLowerCase();
    return caseDef.id.toLowerCase().includes(needle)
      || caseDef.title.toLowerCase().includes(needle)
      || caseDef.query.toLowerCase().includes(needle);
  });
  if (selected.length === 0) {
    console.error(`--only=${opts.only} 没有命中任何用例（可选: ${CASES.map((item) => item.id).join(', ')}）`);
    return 2;
  }
  if (opts.selfTest) {
    return runSelfTest();
  }
  if (opts.dryRun) {
    printDryRun(opts, selected);
    return 0;
  }

  logLines.length = 0;
  log(`# FanZheSou ${VERSION} 三用例验收 — run_id=${RUN_ID}`);
  log(`# base_url=${opts.baseUrl}  cases=${selected.length}/${CASES.length}  开始=${STARTED_AT.toISOString()}`);
  log(`# 计费: 每个用例 1 次 clarify + 1 次 search（真实 Zhihu/DeepSeek 调用）`);
  log('');

  // Preflight: /healthz only, no billable work. A dead backend must not spend
  // anything, so this happens before the first clarify.
  let health = null;
  try {
    const response = await fetch(`${opts.baseUrl}/healthz`, { signal: AbortSignal.timeout(5000) });
    health = await response.json().catch(() => null);
    healthInfo = {
      status: response.status,
      version: health && health.version ? health.version : '',
      storage: health && health.storage ? health.storage : '',
      cache: health && health.cache ? health.cache : '',
    };
    log(`preflight /healthz: HTTP ${response.status} version=${healthInfo.version || '?'} storage=${healthInfo.storage || '?'} cache=${healthInfo.cache || '?'}`);
  } catch (error) {
    log(`preflight /healthz 失败: ${error && error.message ? error.message : error}`);
    log('后端未启动时不做任何计费调用。请先 scripts\\start.ps1 启动后端，再重跑本 harness。');
    return 2;
  }

  const overrides = loadAnswersFile(opts.answersFile);
  const results = [];
  for (const caseDef of selected) {
    // eslint-disable-next-line no-await-in-loop
    const run = await runCase(caseDef, opts, overrides);
    results.push(run);
  }

  const budget = budgetCheck(results, opts);
  const { outPath, logPath, counts } = writeOutputs(results, opts, budget);

  log('');
  log('='.repeat(78));
  log('用例汇总');
  log('='.repeat(78));
  for (const item of results) {
    const pass = item.assertions.filter((assertion) => assertion.status === 'PASS').length;
    const fail = item.assertions.filter((assertion) => assertion.status === 'FAIL').length;
    log(`  ${pad(item.case, 14)} ${pad(item.status, 5)} 断言 ${pass}/${pass + fail}  cards=${item.cards} points=${item.points} zhihu=${item.zhihu_calls} llm=${item.llm_calls} trace=${item.trace_sha256 ? item.trace_sha256.slice(0, 12) : '缺失'}`);
  }
  log('');
  log(`zhihu_calls=${budget.total}/${ZHIHU_BUDGET}`);
  log(`counts: ${counts.pass} PASS / ${counts.fail} FAIL / ${counts.pending} PENDING`);
  log(`results: ${path.relative(REPO_ROOT, outPath)}`);
  log(`log:     ${path.relative(REPO_ROOT, logPath)}`);
  if (counts.fail > 0) {
    log(`RESULT: FAIL（${counts.fail} 条断言失败）`);
    return 1;
  }
  log(`RESULT: ${counts.pending > 0 ? 'PASS（含 PENDING：预算断言未覆盖整包）' : 'PASS'}`);
  return 0;
}

main()
  .then((code) => {
    process.exitCode = code;
  })
  .catch((error) => {
    console.error(`FATAL: ${error && error.stack ? error.stack : error}`);
    process.exitCode = 1;
  });

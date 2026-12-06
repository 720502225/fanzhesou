/* =============================================================================
   FanZheSou Web UI
   Vanilla ES module. No build step, no external assets, no inline HTML injection.
   The single API base is same-origin `/api/v1`; mock.js is imported only when
   the page URL carries `?mock=1`.
   ========================================================================== */

const bootParams = new URLSearchParams(window.location.search);
if (bootParams.get('mock') === '1') {
  await import('./mock.js');
}

const API_BASE = '/api/v1';
const SIDECAR_NAME = 'fanzhesou_zhihu_sidecar';
const SOURCE_SIDECAR_NAME = 'fanzhesou_source_sidecar';
const SIDECAR_LABEL_ZHIHU = '在右侧附属窗口打开知乎原页（保持登录态）';
const SIDECAR_LABEL_SOURCE = '在右侧附属窗口打开原文';
const FALLBACK_QUOTA_MESSAGE = '免费体验已用完，填入你的 DeepSeek Key 可继续；不占免费次数，DeepSeek 费用由你的账户承担，知乎检索仍使用站方额度';
const ZHI_NU_QUESTION_RE = /^https?:\/\/(?:www\.)?zhihu\.com\/question\/\d+(?:\/answer\/\d+)?\/?(?:\?[^\s#]*)?(?:#[^\s]*)?$/i;
const STORAGE = {
  key: 'fzs.deepseekKey',
  state: 'fzs.state.v1',
  split: 'fzs.split.ratio',
  direct: 'fzs.sidecar.direct',
};
/* v0.6 first-visit welcome is once per browser session, reopenable from the topbar. */
const WELCOME_SEEN = 'fzs.welcome.seen.v1';
const WELCOME_OAUTH_DISABLED_COPY = '知乎登录（待绑定赛事 AppID/Key 后自动启用）';
const STAGE_ORDER = ['zhihu', 'global', 'compose', 'verify'];
const STAGE_FALLBACK = {
  zhihu: '知乎体验',
  global: '全网评测',
  compose: '归纳后悔点',
  verify: '核对引用',
};
const SOURCE_LABELS = {
  zhihu: '知乎',
  global: '全球评测',
  github: 'GitHub',
  official: '官方',
  manual: '手动输入',
  hot: '热门话题',
};
const VERDICT_LABELS = {
  regret_heavy: '后悔，劝退',
  regret_mild: '有点后悔',
  worth_it: '不后悔，值得',
};
const LOCAL_EVERGREEN = [
  '扫地机器人到底值不值得买？',
  '想换新手机，但旧的还能用',
  '冲动办了健身年卡怎么办？',
];
const MAX_ROUNDS = 10;
/* v0.4 minimum-covering set: buy_or_not <=6, compare <=8. */
const MAX_EVIDENCE = 8;
const QUOTE_FALLBACK = '正文里没有可单独引用的原句，点开右侧核对原文的具体说法。';
const SOURCE_KIND_LABELS = {
  zhihu_argument: '知乎真实吐槽',
  zhihu_comment: '知乎高赞评论',
  global: '外站反馈',
};
const REVIEW_TITLE_RE = /(深度体验|体验报告|深度评测|选购建议|选购推荐|天梯图|测评|评测|推荐|排行榜|选购指南|横评|实测|对比|闭眼入|保姆级|种草|导购|首选)/;
const REVIEW_TITLE_FALLBACK_EXTERNAL = '外站讨论里的一条真实反馈';
const REVIEW_TITLE_FALLBACK_DEFAULT = '一条真实使用反馈';

/* v0.5 future-self branches. buy_or_not gets one default branch (wire token
   `default`, per the S3 contract); compare gets one branch per option, whose
   wire token is the exact option label. `wire` is what
   POST /simulate sends as `branch` and what GET decision returns in
   sim_messages[].branch. */
const BUY_BRANCH_WIRE = 'default';
const BUY_BRANCH_LABEL = '买了后悔的你';
const BUY_OR_NOT_BRANCH_WIRES = new Set(['buy', 'buy_or_not', 'purchase', 'default', 'main', '']);
const GUIDE_BUY_CONSUMER = '说说你为什么想买它，或者觉得自己能避开哪个坑？';
const GUIDE_BUY_NON_CONSUMER = '说说你为什么想选这条路，或者觉得自己能避开哪个坑？';
const GUIDE_COMPARE = (label) => `说说你为什么倾向选「${label}」，或者觉得自己能避开它的坑？`;
const CONSUMER_RE = /(买|购|入手|下单|剁手|换新|预算|家电|数码|手机|电脑|显卡|相机|耳机|平板|手表|扫地|洗地|家具)/;
const NON_CONSUMER_RE = /(读研|考研|考博|留学|辞职|裸辞|转行|跳槽|搬(?:家|去|到)|城市|回老家|结婚|离婚|生(?:孩子|娃)|养(?:猫|狗|宠物)|考公|考编|编制|公务员|职业|工作|升职|创业|开店)/;
/* v0.5 result page never shows these words, even if a legacy backend sends
   them in a stage detail or summary string. Identifiers in code may keep them. */
const RESULT_WORD_FIXES = [
  [/反悔代价/g, '代价'],
  [/使用代价/g, '实际代价'],
  [/退出成本/g, '退出花销'],
  [/证据/g, '原话'],
];
const RESULT_BANNED_RE = /(反悔代价|使用代价|退出成本|证据)/;
const HOME_CATEGORIES = [
  { key: 'purchase', label: '消费大件', note: '房、车、家电与数码' },
  { key: 'career', label: '职业升学', note: '工作、读研与转行' },
  { key: 'tech', label: '技术选型', note: '设备、方案与工具' },
  { key: 'life', label: '生活大事', note: '搬家、养宠与长期安排' },
];
const CATEGORY_ALIASES = {
  purchase: 'purchase',
  big_purchase: 'purchase',
  consumer: 'purchase',
  消费大件: 'purchase',
  消费: 'purchase',
  career: 'career',
  job: 'career',
  education: 'career',
  职业升学: 'career',
  升学: 'career',
  tech: 'tech',
  technology: 'tech',
  技术选型: 'tech',
  life: 'life',
  major_life: 'life',
  生活大事: 'life',
  feedback: 'feedback',
  real_feedback: 'feedback',
  真实回访: 'feedback',
};
/* Curated pool used only when the recommendation API is empty/degraded. It is
   labelled as editor-picked, never as live popularity. */
const FALLBACK_POOL = {
  purchase: [
    { title: '想买一台带基站的扫地机器人，家里有猫，值不值？', hint: '猫毛 / 基站 / 耗材' },
    { title: '预算三十万，要不要现在把油车换成电车？', hint: '通勤 / 充电 / 折旧' },
  ],
  career: [
    { title: '30 岁想辞职读研，值不值？', hint: '收入中断 / 机会成本' },
    { title: '要不要从大厂回二线城市生活？', hint: '房价 / 工作机会 / 家人' },
  ],
  tech: [
    { title: '想换显卡玩还没发售的 GTA6，现在买 N 卡还是等 A 卡？', hint: '规格 / 驱动 / 掉价' },
    { title: '自建 NAS 还是继续买网盘会员？', hint: '硬盘 / 电费 / 维护' },
  ],
  life: [
    { title: '租房养猫，要不要先买齐智能家电？', hint: '搬家 / 猫毛 / 闲置' },
    { title: '要不要为了工作搬去另一个城市？', hint: '房租 / 通勤 / 社交' },
  ],
};
const FALLBACK_PINNED = [
  { title: '扫地机器人｜真实回访', hint: '用了 8 个月的真实反馈' },
  { title: '由利 Yola X5｜真实回访', hint: '耗材与拖布负担' },
  { title: '洗地机｜真实回访', hint: '不后悔的人怎么说' },
];
const isMock = Boolean(window.__FZS_MOCK__ && window.__FZS_MOCK__.enabled);

/* ---------------------------------------------------------------------------
   DOM
   ------------------------------------------------------------------------- */

const dom = {
  main: document.getElementById('main'),
  header: document.getElementById('app-header'),
  footer: document.querySelector('.site-footer'),
  workbench: document.getElementById('workbench'),
  viewRoot: document.getElementById('view-root'),
  divider: document.getElementById('split-divider'),
  reader: document.getElementById('reader'),
  readerTitle: document.getElementById('reader-title'),
  readerMeta: document.getElementById('reader-meta'),
  readerCount: document.getElementById('reader-count'),
  readerBody: document.getElementById('reader-body'),
  readerSourceChip: document.getElementById('reader-source-chip'),
  readerSidecarOpen: document.getElementById('reader-sidecar-open'),
  readerSidecarLabel: document.getElementById('reader-sidecar-label'),
  readerPrev: document.getElementById('reader-prev'),
  readerNext: document.getElementById('reader-next'),
  readerClose: document.getElementById('reader-close'),
  directToggle: document.getElementById('direct-sidecar-toggle'),
  readerAnnouncer: document.getElementById('reader-announcer'),
  sheetBackdrop: document.getElementById('sheet-backdrop'),
  quotaChip: document.getElementById('quota-chip'),
  keyButton: document.getElementById('key-button'),
  welcomeButton: document.getElementById('welcome-button'),
  welcomeDialog: document.getElementById('welcome-dialog'),
  welcomeOauthSlot: document.getElementById('welcome-oauth-slot'),
  welcomeKeyInput: document.getElementById('welcome-key-input'),
  welcomeKeySave: document.getElementById('welcome-key-save'),
  welcomeKeyReveal: document.getElementById('welcome-key-reveal'),
  welcomeKeyStatus: document.getElementById('welcome-key-status'),
  welcomeFree: document.getElementById('welcome-free'),
  authChip: document.getElementById('auth-chip'),
  keyDialog: document.getElementById('key-dialog'),
  keyForm: document.getElementById('key-form'),
  keyInput: document.getElementById('key-input'),
  keySave: document.getElementById('key-save'),
  keyCancel: document.getElementById('key-cancel'),
  keyClear: document.getElementById('key-clear'),
  keyClose: document.getElementById('key-close'),
  keyReveal: document.getElementById('key-reveal'),
  keyDialogStatus: document.getElementById('key-dialog-status'),
  quotaDialog: document.getElementById('quota-dialog'),
  quotaMessage: document.getElementById('quota-message'),
  quotaOpenKey: document.getElementById('quota-open-key'),
  quotaDismiss: document.getElementById('quota-dismiss'),
  quotaClose: document.getElementById('quota-close'),
  accountDialog: document.getElementById('account-dialog'),
  accountSummary: document.getElementById('account-summary'),
  accountClose: document.getElementById('account-close'),
  accountCancel: document.getElementById('account-cancel'),
  logoutButton: document.getElementById('logout-button'),
  toastRegion: document.getElementById('toast-region'),
  mockBanner: document.getElementById('mock-banner'),
  nav: {
    home: document.getElementById('nav-home'),
    archive: document.getElementById('nav-archive'),
    community: document.getElementById('nav-community'),
  },
};

const liveRegion = document.createElement('p');
liveRegion.className = 'visually-hidden';
liveRegion.setAttribute('aria-live', 'polite');
liveRegion.setAttribute('aria-atomic', 'true');
document.body.append(liveRegion);

/* index.html is a shared shell (not owned by this change), so the few legacy
   证据 strings it ships are rewritten here: the split reader is part of the
   result page and must use the v0.5 原话 vocabulary too. */
function localizeReaderShell() {
  const kicker = dom.reader && dom.reader.querySelector('.reader-kicker');
  if (kicker) kicker.textContent = '原话阅读';
  if (dom.readerTitle && dom.readerTitle.textContent.trim() === '证据') dom.readerTitle.textContent = '原句';
  if (dom.readerPrev) {
    dom.readerPrev.setAttribute('aria-label', '上一条原话');
    dom.readerPrev.title = '上一条原话';
  }
  if (dom.readerNext) {
    dom.readerNext.setAttribute('aria-label', '下一条原话');
    dom.readerNext.title = '下一条原话';
  }
  const empty = dom.readerBody && dom.readerBody.querySelector('.reader-empty p');
  if (empty) {
    empty.replaceChildren(
      '从左侧选择一条原话，或在后悔点里点 ',
      h('span', { class: 'mono' }, '[n]'),
      '，这里会显示原文，并把要引用的那句原话划亮。',
    );
  }
}

localizeReaderShell();

/* ---------------------------------------------------------------------------
   State
   ------------------------------------------------------------------------- */

function emptySearch() {
  return {
    status: 'idle',
    stages: {},
    stageOrder: [],
    cards: [],
    regret: [],
    optionRegrets: [],
    plan: null,
    summary: '',
    verification: null,
    done: null,
    error: null,
    startedAt: null,
  };
}

function emptyBranch() {
  return { messages: [], round: 0 };
}

function emptyChat() {
  return {
    branches: Object.create(null),
    activeBranch: '',
    busy: false,
    complete: false,
    error: null,
  };
}

function emptyDecision(id) {
  return {
    id: String(id),
    text: '',
    source: 'manual',
    createdAt: new Date().toISOString(),
    clarify: { questions: [] },
    answers: [],
    search: emptySearch(),
    chat: emptyChat(),
    outcome: null,
    feedbackSubmitted: false,
  };
}

/* Future-self chat branches: buy_or_not has one default branch; compare has
   one branch per option. Messages, round and completion are per branch. */
function buyBranchDef() {
  return { key: BUY_BRANCH_WIRE, wire: BUY_BRANCH_WIRE, label: BUY_BRANCH_LABEL, optionLabel: '', isBuy: true };
}

function chatBranchDefs(decision) {
  const search = (decision && decision.search) || {};
  const plan = search.plan;
  const options = plan && plan.decision_mode === 'compare' && Array.isArray(plan.options) ? plan.options : [];
  const defs = [];
  for (const option of options) {
    const label = textValue(option && option.label, '');
    if (!label) continue;
    defs.push({
      key: label,
      wire: label,
      label: `选了${label}后悔的你`,
      optionLabel: label,
      isBuy: false,
    });
  }
  return defs.length ? defs : [buyBranchDef()];
}

function resolveChatBranch(defs, raw) {
  const list = Array.isArray(defs) ? defs : [];
  const value = textValue(raw, '').trim();
  if (!value) return list[0] || buyBranchDef();
  const key = optionKey(value);
  const match = list.find((def) => optionKey(def.wire) === key || optionKey(def.key) === key);
  if (match) return match;
  if (list.length === 1 && list[0].isBuy && BUY_OR_NOT_BRANCH_WIRES.has(key)) return list[0];
  return null;
}

function syntheticBranchDef(raw) {
  const value = textValue(raw, '').trim();
  if (!value || BUY_OR_NOT_BRANCH_WIRES.has(optionKey(value))) return null;
  return { key: value, wire: value, label: `选了${value}后悔的你`, optionLabel: value, isBuy: false, synthetic: true };
}

function activeChatBranch(decision) {
  const defs = chatBranchDefs(decision);
  const active = resolveChatBranch(defs, decision && decision.chat && decision.chat.activeBranch);
  const chosen = active || defs[0];
  if (decision && decision.chat && chosen && decision.chat.activeBranch !== chosen.wire) {
    decision.chat.activeBranch = chosen.wire;
  }
  return chosen;
}

function chatBranchState(decision, def) {
  const chat = decision.chat;
  if (!chat.branches || typeof chat.branches !== 'object') chat.branches = Object.create(null);
  const branch = def || activeChatBranch(decision);
  const key = branch.wire;
  if (!chat.branches[key]) chat.branches[key] = emptyBranch();
  if (!Array.isArray(chat.branches[key].messages)) chat.branches[key].messages = [];
  if (!Number.isFinite(Number(chat.branches[key].round))) chat.branches[key].round = 0;
  return chat.branches[key];
}

function normalizeChatState(rawChat, search) {
  const chat = rawChat && typeof rawChat === 'object' ? rawChat : {};
  const defs = chatBranchDefs({ search: search || {} });
  const branches = Object.create(null);
  const ensure = (key) => {
    if (!branches[key]) branches[key] = { messages: [], round: 0 };
    return branches[key];
  };
  if (chat.branches && typeof chat.branches === 'object') {
    for (const [key, value] of Object.entries(chat.branches)) {
      if (!value || typeof value !== 'object') continue;
      const target = ensure(textValue(key, ''));
      target.messages = (Array.isArray(value.messages) ? value.messages : [])
        .filter((message) => message && typeof message === 'object')
        .map((message) => ({ ...message, branch: textValue(message.branch, key) }));
      target.round = Math.max(Number(value.round) || 0, target.messages.filter((m) => m.role === 'assistant').length);
    }
  }
  const legacy = Array.isArray(chat.messages) ? chat.messages : [];
  for (const message of legacy) {
    if (!message || typeof message !== 'object') continue;
    const def = resolveChatBranch(defs, message.branch) || syntheticBranchDef(message.branch) || defs[0];
    ensure(def.wire).messages.push({ ...message, branch: def.wire });
  }
  for (const value of Object.values(branches)) {
    value.round = Math.max(Number(value.round) || 0, value.messages.filter((m) => m.role === 'assistant').length);
  }
  const active = resolveChatBranch(defs, chat.activeBranch);
  return {
    branches,
    activeBranch: active && branches[active.wire] ? active.wire : defs[0].wire,
    busy: false,
    complete: false,
    error: null,
  };
}

function chatGuideText(decision, def) {
  const plan = decision && decision.search && decision.search.plan;
  if (plan && plan.decision_mode === 'compare') {
    const name = textValue(def && (def.optionLabel || def.wire), '这个选项');
    return GUIDE_COMPARE(name);
  }
  return isConsumerDecision(decision) ? GUIDE_BUY_CONSUMER : GUIDE_BUY_NON_CONSUMER;
}

function decisionCategoryKey(decision) {
  const plan = (decision && decision.search && decision.search.plan) || {};
  const raw = textValue(plan.category || plan.category_key || plan.categoryKey, '');
  return CATEGORY_ALIASES[raw] || CATEGORY_ALIASES[raw.toLowerCase()] || '';
}

function isConsumerDecision(decision) {
  const category = decisionCategoryKey(decision);
  if (category === 'purchase' || category === 'tech') return true;
  if (category === 'career' || category === 'life') return false;
  const text = textValue(decision && decision.text, '');
  if (CONSUMER_RE.test(text)) return true;
  if (NON_CONSUMER_RE.test(text)) return false;
  return true;
}

/* One group per compare option (or a single group for buy_or_not). */
function regretGroups(decision) {
  const search = (decision && decision.search) || {};
  const points = search.regret || [];
  const plan = search.plan;
  const compareOptions =
    plan && plan.decision_mode === 'compare' && Array.isArray(plan.options) && plan.options.length >= 2
      ? plan.options.filter((option) => option && textValue(option.label, ''))
      : [];
  if (Array.isArray(search.optionRegrets) && search.optionRegrets.length) {
    const groups = search.optionRegrets
      .filter((item) => item && item.option && textValue(item.option.label, ''))
      .map((item) => ({ label: textValue(item.option.label, ''), points: item.regret_points || [] }));
    if (groups.length) return { compareOptions, groups };
  }
  if (compareOptions.length) {
    return {
      compareOptions,
      groups: compareOptions.map((option) => ({
        label: textValue(option.label, ''),
        points: points.filter((point) => optionKey(point.option) === optionKey(option.label)),
      })),
    };
  }
  return { compareOptions: [], groups: [{ label: '', points }] };
}

/* Backend branch replies are renumbered 1..N within the branch's own card
   list (branch local citations). Resolution order: the branch's own cards by
   option, then option_regrets.card_ns, then all cards, always sorted by the
   real n so local index 1 is the first branch card. */
function branchCardsFor(decision, def) {
  const search = (decision && decision.search) || {};
  const cards = (search.cards || []).slice().sort((a, b) => a.n - b.n);
  if (!def || def.isBuy) return cards;
  const label = def.optionLabel || def.wire;
  const assigned = new Set();
  for (const item of search.optionRegrets || []) {
    if (!item || !item.option || optionKey(item.option.label) !== optionKey(label)) continue;
    for (const n of item.card_ns || []) assigned.add(Number(n));
  }
  const own = cards.filter((card) =>
    card.option ? optionKey(card.option) === optionKey(label) : assigned.has(card.n),
  );
  return own.length ? own : cards;
}

/* Local [n] in a branch reply maps to that branch's Nth card. */
function branchCitationResolver(decision, def) {
  const list = branchCardsFor(decision, def);
  return (n) => list[Number(n) - 1] || null;
}

const state = {
  key: loadStoredKey(),
  decisions: Object.create(null),
  draft: { text: '', source: 'manual' },
  pendingClarify: null,
  quota: { mode: 'free', remaining: 2, limit: 2 },
  auth: { status: 'idle', logged_in: false, oauth_enabled: false, name: '', uid: '' },
  welcome: { oauthEnabled: false },
  hot: { status: 'idle', items: [], degraded: false, error: null, loadedAt: 0 },
  route: null,
  renderTicket: 0,
  hasRendered: false,
  viewAbort: null,
  searchAbort: null,
  searchDecisionId: null,
  searchSeq: 0,
  searchUI: null,
  chatAbort: null,
  chatDecisionId: null,
  chatSeq: 0,
  futureUI: null,
  reader: {
    open: false,
    decisionId: null,
    n: null,
    mode: null,
    lastTrigger: null,
  },
  split: { ratio: loadStoredRatio(), dragging: null },
  directSidecar: loadStoredDirect(),
  archiveFetched: new Set(),
  archiveError: Object.create(null),
  communityAbort: null,
  community: { q: '', verdict: '' },
  storageWarned: false,
};

loadPersistedState();
renderHeaderDefaults();

/* ---------------------------------------------------------------------------
   Utilities
   ------------------------------------------------------------------------- */

function h(tag, props, ...children) {
  const node = document.createElement(tag);
  if (props) {
    for (const [key, value] of Object.entries(props)) {
      if (value === null || value === undefined || value === false) continue;
      if (key === 'class') node.className = value;
      else if (key === 'text') node.textContent = value;
      else if (key === 'dataset') Object.assign(node.dataset, value);
      else if (key === 'style' && typeof value === 'object') Object.assign(node.style, value);
      else if (key === 'on' && typeof value === 'object') {
        for (const [eventName, handler] of Object.entries(value)) {
          node.addEventListener(eventName, handler);
        }
      } else if (['value', 'checked', 'disabled', 'hidden', 'inert', 'open', 'selected'].includes(key)) {
        node[key] = value;
      } else if (key === 'for') {
        node.htmlFor = value;
      } else {
        node.setAttribute(key, value === true ? '' : String(value));
      }
    }
  }
  appendChildren(node, children);
  return node;
}

function appendChildren(node, children) {
  for (const child of children.flat(Infinity)) {
    if (child === null || child === undefined || child === false) continue;
    node.append(child && child.nodeType ? child : document.createTextNode(String(child)));
  }
}

function textValue(value, fallback = '') {
  if (value === null || value === undefined || value === '') return fallback;
  if (typeof value === 'string') return value;
  if (typeof value === 'number') return String(value);
  if (Array.isArray(value)) {
    const joined = value.map((entry) => textValue(entry)).filter(Boolean).join('、');
    return joined || fallback;
  }
  return fallback || String(value);
}

function formatInt(value) {
  if (value === null || value === undefined || value === '') return '—';
  const number = Number(value);
  return Number.isFinite(number) ? number.toLocaleString('zh-CN') : String(value);
}

function formatMoney(value) {
  if (value === null || value === undefined || value === '') return '—';
  if (typeof value === 'number') return '¥' + formatInt(value);
  const text = String(value).trim();
  if (!text) return '—';
  return text;
}

function formatRatio(value) {
  if (value === null || value === undefined || value === '') return '—';
  let number = Number(value);
  if (!Number.isFinite(number)) return String(value);
  if (number >= 0 && number <= 1) number *= 100;
  return Math.round(number) + '%';
}

function formatDate(value) {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return String(value);
  return new Intl.DateTimeFormat('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit' })
    .format(date)
    .replace(/\//g, '.');
}

function shortText(value, max = 54) {
  const text = textValue(value).replace(/\s+/g, ' ').trim();
  if (!text) return '';
  return Array.from(text).length > max ? Array.from(text).slice(0, max).join('') + '…' : text;
}

function errorMessage(error) {
  if (!error) return '未知错误';
  if (error instanceof ApiError) return error.message || '请求失败';
  if (error.name === 'TypeError') return '网络连接失败，请检查后端服务是否启动。';
  if (error.name === 'AbortError') return '请求已取消。';
  return error.message || String(error);
}

function sourceLabel(type) {
  return SOURCE_LABELS[type] || (type ? String(type) : '来源');
}

function normalizeQuote(value) {
  return textValue(value).replace(/\s+/g, ' ').trim();
}

/* The result page never renders 证据/反悔代价/退出成本, even if a legacy
   backend sends those words inside a stage detail or generated summary. */
function resultSafeText(value) {
  let text = textValue(value);
  if (!RESULT_BANNED_RE.test(text)) return text;
  for (const [pattern, replacement] of RESULT_WORD_FIXES) text = text.replace(pattern, replacement);
  return text;
}

function normalizeSourceKind(kind, type, url) {
  const raw = String(kind || '').trim();
  if (SOURCE_KIND_LABELS[raw]) return raw;
  const parsed = safeHttpsUrl(url);
  if (type === 'zhihu' || (parsed && isZhihuHost(parsed.hostname))) return 'zhihu_argument';
  return 'global';
}

function sourceKindLabel(card) {
  const kind = card && SOURCE_KIND_LABELS[card.source_kind] ? card.source_kind : normalizeSourceKind('', card && card.source_type, card && card.url);
  return SOURCE_KIND_LABELS[kind];
}

function evidenceHost(card) {
  const url = safeHttpsUrl(card && card.url);
  return url ? url.hostname.replace(/^www\./i, '') : '';
}

/* Option labels come from two places (plan.options and option_regrets[].option),
   so compare them without spaces/case: "A 卡" and "A卡" are the same option. */
function optionKey(value) {
  return textValue(value, '').replace(/[\s\u3000]+/g, '').toLowerCase();
}

/* A review/ad title is never shown as a v0.3 quote card title. Comment-rescued
   cards keep the comment, not the promotional headline. */
function searchModePill(search) {
  if (!search || !search.plan) return null;
  const mode = search.plan.decision_mode;
  if (mode === 'compare' && Array.isArray(search.plan.options) && search.plan.options.length) {
    return h('span', { class: 'pill is-compare' }, `对比：${search.plan.options.map((option) => option.label).join(' vs ')}`);
  }
  if (mode === 'buy_or_not') return h('span', { class: 'pill' }, '买不买');
  return null;
}

/* Review/ad headlines (including the real vacuum title "科沃斯T90S Pro…深度体验
   报告|…为什么首选滚筒洗地?") never pose as a genuine regret post. They get a
   neutral generic title, but the card itself is kept: the backend already
   decided that the source's quoted sentence is usable evidence. Real external
   titles are otherwise rendered verbatim (cleaned, never a generic host label). */
function displayEvidenceTitle(card) {
  if (!card) return '原话';
  const title = textValue(card.title, '');
  const reviewLike = Boolean(title) && REVIEW_TITLE_RE.test(title);
  if (title && !reviewLike) return title;
  if (card.source_kind === 'zhihu_comment') return '该回答下的一条高赞评论';
  if (card.source_kind === 'global') return REVIEW_TITLE_FALLBACK_EXTERNAL;
  return REVIEW_TITLE_FALLBACK_DEFAULT;
}

function displayQuote(card) {
  if (!card) return QUOTE_FALLBACK;
  const quote = normalizeQuote(card.quote);
  return quote || QUOTE_FALLBACK;
}

function evidenceMetaParts(card) {
  const parts = [sourceKindLabel(card)];
  if (card.source_kind !== 'zhihu_argument' && card.source_kind !== 'zhihu_comment') {
    const host = evidenceHost(card);
    if (host) parts.push(host);
  }
  const year = evidenceYear(card);
  if (year) parts.push(`${year} 年`);
  if (Number.isFinite(Number(card.votes)) && Number(card.votes) > 0) {
    parts.push(`${formatInt(card.votes)} 赞同`);
  }
  return parts;
}

function verdictLabel(verdict) {
  return VERDICT_LABELS[verdict] || (verdict ? String(verdict) : '未填写');
}

function truncateHashId(id) {
  return encodeURIComponent(String(id));
}

function isZhihuQuestionUrl(value) {
  return ZHI_NU_QUESTION_RE.test(String(value || '').trim());
}

function looksLikeUrl(value) {
  return /^https?:\/\//i.test(String(value || '').trim());
}

function safeHttpsUrl(raw) {
  try {
    const url = new URL(String(raw || ''));
    if (url.protocol !== 'https:') return null;
    if (url.username || url.password) return null;
    return url;
  } catch {
    return null;
  }
}

function isZhihuHost(hostname) {
  const host = String(hostname || '').toLowerCase();
  return host === 'zhihu.com' || host.endsWith('.zhihu.com');
}

function cleanZhihuUrl(raw) {
  const url = safeHttpsUrl(raw);
  if (!url || !isZhihuHost(url.hostname)) return null;
  url.hash = '';
  for (const key of Array.from(url.searchParams.keys())) {
    if (/^utm_/i.test(key) || /^(spm|share|share_code|from|ref|source)$/i.test(key)) {
      url.searchParams.delete(key);
    }
  }
  return url.href;
}

function cleanExternalUrl(raw) {
  const url = safeHttpsUrl(raw);
  if (!url) return null;
  url.hash = '';
  return url.href;
}

function citationNumbers(text) {
  const numbers = [];
  const re = /[\[［](\d{1,2})[\]］]/g;
  let match;
  while ((match = re.exec(String(text || ''))) !== null) {
    const n = Number(match[1]);
    if (Number.isFinite(n) && !numbers.includes(n)) numbers.push(n);
  }
  return numbers;
}

function debounce(fn, wait) {
  let timer = null;
  return function debounced(...args) {
    if (timer) clearTimeout(timer);
    timer = setTimeout(() => {
      timer = null;
      fn.apply(this, args);
    }, wait);
  };
}

function loadStoredKey() {
  try {
    const raw = localStorage.getItem(STORAGE.key);
    if (!raw) return null;
    const key = raw.trim();
    return /^[A-Za-z0-9_.-]{8,512}$/.test(key) ? key : null;
  } catch {
    return null;
  }
}

function maskKey(key) {
  if (!key) return '';
  const visibleTail = key.slice(-4);
  return key.slice(0, 3) + '…' + visibleTail;
}

function loadStoredRatio() {
  try {
    const raw = Number(localStorage.getItem(STORAGE.split));
    if (Number.isFinite(raw) && raw >= 0.3 && raw <= 0.62) return raw;
  } catch {
    /* storage unavailable */
  }
  return 0.44;
}

function loadStoredDirect() {
  try {
    return localStorage.getItem(STORAGE.direct) === '1';
  } catch {
    return false;
  }
}

function saveStoredRatio(ratio) {
  try {
    localStorage.setItem(STORAGE.split, String(ratio));
  } catch {
    /* storage unavailable */
  }
}

function loadPersistedState() {
  try {
    const raw = sessionStorage.getItem(STORAGE.state);
    if (!raw) return;
    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== 'object' || !parsed.decisions) return;
    for (const [id, record] of Object.entries(parsed.decisions)) {
      const normalized = normalizeStoredDecision(record);
      if (normalized) state.decisions[normalized.id] = normalized;
    }
  } catch {
    /* corrupt or unavailable storage is non-fatal */
  }
}

function normalizeStoredDecision(raw) {
  if (!raw || typeof raw !== 'object' || !raw.id) return null;
  const id = String(raw.id);
  const base = emptyDecision(id);
  const search = raw.search && typeof raw.search === 'object' ? raw.search : {};
  const chat = raw.chat && typeof raw.chat === 'object' ? raw.chat : {};
  return {
    ...base,
    ...raw,
    id,
    clarify: {
      ...base.clarify,
      ...(raw.clarify && typeof raw.clarify === 'object' ? raw.clarify : {}),
      questions: Array.isArray(raw.clarify && raw.clarify.questions) ? raw.clarify.questions : [],
    },
    answers: Array.isArray(raw.answers) ? raw.answers : [],
    search: {
      ...emptySearch(),
      ...search,
      stages: search.stages && typeof search.stages === 'object' ? search.stages : {},
      stageOrder: Array.isArray(search.stageOrder) ? search.stageOrder : [],
      cards: normalizeCards(search.cards),
      regret: normalizeRegret(search.regret),
      optionRegrets: normalizeOptionRegrets(search.optionRegrets),
      plan: search.plan && typeof search.plan === 'object' ? search.plan : null,
      summary: textValue(search.summary, ''),
      verification: search.verification && typeof search.verification === 'object' ? search.verification : null,
      done: search.done || null,
      error: search.error || null,
    },
    chat: normalizeChatState(chat, {
      ...emptySearch(),
      ...search,
      plan: search.plan && typeof search.plan === 'object' ? search.plan : null,
    }),
    outcome: raw.outcome === 'dissuaded' || raw.outcome === 'committed' ? raw.outcome : null,
    feedbackSubmitted: Boolean(raw.feedbackSubmitted),
  };
}

function saveDecisions() {
  try {
    const sorted = Object.values(state.decisions)
      .sort((a, b) => new Date(b.createdAt || 0) - new Date(a.createdAt || 0))
      .slice(0, 12);
    const payload = { v: 1, decisions: Object.create(null) };
    for (const decision of sorted) payload.decisions[decision.id] = decision;
    sessionStorage.setItem(STORAGE.state, JSON.stringify(payload));
  } catch {
    if (!state.storageWarned) {
      state.storageWarned = true;
      showToast('本页记录无法写入浏览器存储，刷新后可能丢失。');
    }
  }
}

function getDecision(id) {
  if (!id) return null;
  return state.decisions[String(id)] || null;
}

function upsertDecision(patch) {
  if (!patch || !patch.id) return null;
  const id = String(patch.id);
  const existing = getDecision(id);
  const base = existing || emptyDecision(id);
  const merged = {
    ...base,
    ...patch,
    id,
    clarify: {
      ...base.clarify,
      ...(patch.clarify || {}),
      questions: Array.isArray(patch.clarify && patch.clarify.questions)
        ? patch.clarify.questions
        : base.clarify.questions,
    },
    answers: Array.isArray(patch.answers) ? patch.answers : base.answers,
    search: patch.search
      ? {
          ...emptySearch(),
          ...base.search,
          ...patch.search,
          cards: normalizeCards(patch.search.cards || base.search.cards),
          regret: normalizeRegret(patch.search.regret || base.search.regret),
        }
      : base.search,
    chat: patch.chat
      ? normalizeChatState(
          {
            ...emptyChat(),
            ...base.chat,
            ...patch.chat,
          },
          mergedSearchPlan(base.search, patch.search),
        )
      : base.chat,
    feedbackSubmitted: patch.feedbackSubmitted !== undefined ? Boolean(patch.feedbackSubmitted) : base.feedbackSubmitted,
  };
  state.decisions[id] = merged;
  return merged;
}

function mergedSearchPlan(baseSearch, patchSearch) {
  const plan = (patchSearch && patchSearch.plan) || (baseSearch && baseSearch.plan);
  return plan && typeof plan === 'object' ? plan : null;
}

function normalizeCards(cards) {
  const seen = new Set();
  const normalized = [];
  (Array.isArray(cards) ? cards : []).forEach((card, index) => {
    if (!card || typeof card !== 'object') return;
    const n = Number(card.n) || index + 1;
    if (seen.has(n)) return;
    const title = textValue(card.title, `原话 ${n}`);
    const quote = normalizeQuote(card.quote || card.highlight_quote || '');
    const contentText = textValue(card.content_text, '');
    // v0.3: never render a summary-only card. A card needs one quotable
    // sentence or real body content; otherwise it is not usable evidence.
    if (!quote && !contentText) return;
    seen.add(n);
    normalized.push({
      ...card,
      n,
      evidence_id: textValue(card.evidence_id, ''),
      source_id: textValue(card.source_id, ''),
      option: textValue(card.option, ''),
      title,
      url: typeof card.url === 'string' ? card.url : '',
      source_type: textValue(card.source_type, ''),
      source_kind: normalizeSourceKind(card.source_kind, card.source_type, card.url),
      summary: textValue(card.summary, ''),
      quote,
      content_text: contentText,
      author: textValue(card.author, ''),
      comments: Array.isArray(card.comments) ? card.comments.map((entry) => textValue(entry)).filter(Boolean) : [],
    });
  });
  return normalized
    .sort((a, b) => a.n - b.n)
    .slice(0, MAX_EVIDENCE);
}

function normalizeRegret(points) {
  return (Array.isArray(points) ? points : [])
    .filter((point) => point && typeof point === 'object')
    .map((point) => ({
      ...point,
      id: textValue(point.id, ''),
      option: textValue(point.option, ''),
      title: textValue(point.title, '后悔点'),
      detail: textValue(point.detail, ''),
      evidence_ids: Array.isArray(point.evidence_ids) ? point.evidence_ids.map((id) => textValue(id)).filter(Boolean) : [],
      support_reason: textValue(point.support_reason, ''),
      user_match: normalizeUserMatch(point.user_match),
      match_reason: textValue(point.match_reason, ''),
      citations: Array.isArray(point.citations)
        ? point.citations.map((n) => Number(n)).filter((n) => Number.isFinite(n))
        : citationNumbers(point.detail),
    }));
}

function normalizeUserMatch(value) {
  const text = textValue(value, '').toLowerCase();
  if (text === 'hit' || text === 'avoided') return text;
  return 'uncertain';
}

function normalizeOptionRegrets(incoming) {
  return (Array.isArray(incoming) ? incoming : [])
    .filter((item) => item && typeof item === 'object')
    .map((item) => ({
      option: item.option && typeof item.option === 'object' ? item.option : { label: '', expanded: '' },
      summary: textValue(item.summary, ''),
      regret_points: normalizeRegret(item.regret_points || item.regretPoints),
      card_ns: Array.isArray(item.card_ns) ? item.card_ns.map((n) => Number(n)).filter((n) => Number.isFinite(n)) : [],
    }))
    .filter((item) => item.option && item.option.label);
}

function normalizeArchiveItem(raw) {
  if (!raw || typeof raw !== 'object') return null;
  const id = raw.id || raw.decision_id;
  if (!id) return null;
  return {
    id: String(id),
    text: textValue(raw.decision_text || raw.text || raw.title || raw.summary || raw.topic, '未命名决定'),
    outcome: raw.outcome === 'dissuaded' || raw.outcome === 'committed' ? raw.outcome : null,
    status: textValue(raw.status, ''),
    createdAt: raw.created_at || raw.createdAt || '',
    evidenceCount: Number.isFinite(Number(raw.evidence_count))
      ? Number(raw.evidence_count)
      : Array.isArray(raw.evidence)
        ? raw.evidence.length
        : null,
  };
}

/* ---------------------------------------------------------------------------
   API + SSE
   ------------------------------------------------------------------------- */

class ApiError extends Error {
  constructor(status, payload, message) {
    super(message || (payload && payload.message) || `请求失败（${status}）`);
    this.name = 'ApiError';
    this.status = status;
    this.payload = payload || null;
    this.code = (payload && payload.code) || '';
  }
}

class QuotaError extends ApiError {
  constructor(status, payload, message) {
    super(status, payload, message || (payload && payload.message) || FALLBACK_QUOTA_MESSAGE);
    this.name = 'QuotaError';
  }
}

function apiHeaders(extra) {
  const headers = Object.assign({ Accept: 'application/json' }, extra || {});
  if (state.key) headers['X-DeepSeek-Key'] = state.key;
  return headers;
}

async function errorFromResponse(response) {
  let payload = null;
  try {
    payload = await response.json();
  } catch {
    /* not JSON */
  }
  const message = payload && typeof payload.message === 'string' ? payload.message : '';
  if (response.status === 402) {
    return new QuotaError(response.status, payload, message || FALLBACK_QUOTA_MESSAGE);
  }
  return new ApiError(response.status, payload, message || `请求失败（HTTP ${response.status}）`);
}

async function requestJSON(path, options = {}) {
  const method = options.method || 'GET';
  const headers = apiHeaders(options.body ? { 'Content-Type': 'application/json' } : {});
  const response = await fetch(API_BASE + path, {
    method,
    credentials: 'same-origin',
    headers,
    body: options.body ? JSON.stringify(options.body) : undefined,
    signal: options.signal,
  });
  if (!response.ok) throw await errorFromResponse(response);
  if (response.status === 204) return null;
  const contentType = response.headers.get('content-type') || '';
  if (!contentType.includes('application/json')) {
    const text = await response.text();
    return text ? { message: text } : null;
  }
  return response.json();
}

function parseSSEBlock(block, onEvent) {
  let event = 'message';
  const dataLines = [];
  for (const line of block.split('\n')) {
    if (!line || line.startsWith(':')) continue;
    const colon = line.indexOf(':');
    const field = colon === -1 ? line : line.slice(0, colon);
    let value = colon === -1 ? '' : line.slice(colon + 1);
    if (value.startsWith(' ')) value = value.slice(1);
    if (field === 'event') event = value.trim() || 'message';
    else if (field === 'data') dataLines.push(value);
  }
  if (!dataLines.length) return;
  let data = null;
  const raw = dataLines.join('\n');
  try {
    data = JSON.parse(raw);
  } catch {
    data = raw;
  }
  onEvent(event, data);
}

async function streamSSE(path, body, onEvent, options = {}) {
  const response = await fetch(API_BASE + path, {
    method: 'POST',
    credentials: 'same-origin',
    headers: apiHeaders({
      'Content-Type': 'application/json',
      Accept: 'text/event-stream',
    }),
    body: JSON.stringify(body),
    signal: options.signal,
  });
  if (!response.ok) throw await errorFromResponse(response);
  const contentType = response.headers.get('content-type') || '';
  if (!contentType.includes('text/event-stream')) {
    let payload = null;
    try {
      payload = await response.json();
    } catch {
      /* ignore */
    }
    throw new ApiError(response.status, payload, (payload && payload.message) || '服务没有返回流式响应。');
  }
  if (!response.body) throw new ApiError(response.status, null, '当前浏览器不支持流式读取。');
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  try {
    while (true) {
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true }).replace(/\r\n/g, '\n').replace(/\r/g, '\n');
      let index = buffer.indexOf('\n\n');
      while (index !== -1) {
        const block = buffer.slice(0, index);
        buffer = buffer.slice(index + 2);
        if (block.trim()) parseSSEBlock(block, onEvent);
        index = buffer.indexOf('\n\n');
      }
    }
    buffer += decoder.decode();
    if (buffer.trim()) parseSSEBlock(buffer, onEvent);
  } finally {
    try {
      reader.releaseLock();
    } catch {
      /* already released */
    }
  }
}

function updateQuotaFromPayload(payload) {
  if (!payload || typeof payload !== 'object') return;
  if (payload.quota && typeof payload.quota === 'object') {
    const quota = payload.quota;
    state.quota = {
      mode: quota.mode === 'byok' ? 'byok' : 'free',
      remaining: Number.isFinite(Number(quota.remaining)) ? Number(quota.remaining) : state.quota.remaining,
      limit: Number.isFinite(Number(quota.limit)) ? Number(quota.limit) : state.quota.limit,
    };
  }
  if (payload.quota_remaining !== undefined && Number.isFinite(Number(payload.quota_remaining))) {
    state.quota = { ...state.quota, remaining: Number(payload.quota_remaining) };
  }
  if (payload.mode === 'byok' || payload.mode === 'free') {
    state.quota = { ...state.quota, mode: payload.mode };
  }
  renderQuotaChip();
}

/* ---------------------------------------------------------------------------
   Header, quota, key, auth
   ------------------------------------------------------------------------- */

function renderHeaderDefaults() {
  renderQuotaChip();
  renderKeyButton();
  renderAuthChip();
}

function renderQuotaChip() {
  if (!dom.quotaChip) return;
  const quota = state.quota || {};
  let label;
  if (quota.mode === 'byok') {
    label = '自带 Key · 不占免费次数';
  } else {
    const remaining = Number.isFinite(Number(quota.remaining)) ? Number(quota.remaining) : 0;
    const limit = Number.isFinite(Number(quota.limit)) ? Number(quota.limit) : 2;
    label = `免费 ${remaining}/${limit}`;
  }
  dom.quotaChip.textContent = label;
  dom.quotaChip.classList.toggle('is-byok', quota.mode === 'byok');
  dom.quotaChip.classList.toggle('is-exhausted', quota.mode !== 'byok' && Number(quota.remaining) <= 0);
  dom.quotaChip.title =
    quota.mode === 'byok'
      ? '已使用你配置的 DeepSeek Key，不消耗免费次数。'
      : '每次新的反搜消耗 1 次免费额度；查看档案与填写反馈不消耗。';
}

function renderKeyButton() {
  if (!dom.keyButton) return;
  dom.keyButton.textContent = state.key ? 'Key 已配置' : '配置 Key';
  dom.keyButton.classList.toggle('is-configured', Boolean(state.key));
  dom.keyButton.setAttribute(
    'aria-label',
    state.key ? '管理已保存的 DeepSeek API Key' : '配置 DeepSeek API Key',
  );
}

function initialOf(name) {
  const chars = Array.from(textValue(name, '知'));
  return chars[0] || '知';
}

function renderAuthChip() {
  if (!dom.authChip) return;
  dom.authChip.replaceChildren();
  const auth = state.auth || {};
  if (auth.logged_in) {
    const name = textValue(auth.name, '已登录');
    const button = h(
      'button',
      {
        class: 'auth-chip',
        type: 'button',
        title: '账号信息与退出登录',
        'aria-haspopup': 'dialog',
        on: { click: openAccountDialog },
      },
      h('span', { class: 'auth-avatar', 'aria-hidden': 'true' }, initialOf(name)),
      h('span', { text: name }),
    );
    dom.authChip.append(button);
  } else if (auth.oauth_enabled) {
    dom.authChip.append(
      h(
        'a',
        { class: 'auth-chip', href: `${API_BASE}/auth/zhihu/login`, title: '使用知乎账号登录（可选）' },
        '知乎登录',
      ),
    );
  } else {
    const title =
      auth.status === 'error'
        ? '登录服务暂时不可用，当前可以匿名使用核心功能。'
        : '当前未启用知乎登录，所有核心功能免登录可用。';
    dom.authChip.append(h('span', { class: 'auth-chip is-muted', title }, '免登录畅玩'));
  }
}

async function refreshQuota() {
  try {
    const data = await requestJSON('/quota/me');
    if (data && typeof data === 'object') {
      state.quota = {
        mode: data.mode === 'byok' ? 'byok' : 'free',
        remaining: Number.isFinite(Number(data.remaining)) ? Number(data.remaining) : state.quota.remaining,
        limit: Number.isFinite(Number(data.limit)) ? Number(data.limit) : state.quota.limit,
      };
      renderQuotaChip();
    }
  } catch {
    /* The chip keeps its last known honest value. */
  }
}

async function refreshAuth() {
  try {
    const data = await requestJSON('/auth/me');
    if (data && typeof data === 'object') {
      state.auth = {
        status: 'ready',
        logged_in: Boolean(data.logged_in),
        oauth_enabled: Boolean(data.oauth_enabled),
        name: textValue(data.name, ''),
        uid: textValue(data.uid, ''),
      };
    }
  } catch {
    state.auth = { ...state.auth, status: 'error' };
  }
  renderAuthChip();
  if (dom.welcomeDialog && dom.welcomeDialog.open) renderWelcomeOauth();
}

function openAccountDialog() {
  dom.accountSummary.replaceChildren();
  const auth = state.auth;
  const name = textValue(auth.name, '知乎用户');
  dom.accountSummary.append(
    h('strong', {}, name),
    h('p', { style: { marginTop: '6px' } }, '已连接知乎账号。档案与反馈会按当前账号保存。'),
    auth.uid ? h('p', { class: 'mono' }, `UID ${auth.uid}`) : null,
  );
  showDialog(dom.accountDialog);
}

async function logout() {
  dom.logoutButton.disabled = true;
  try {
    await requestJSON('/auth/logout', { method: 'POST', body: {} });
    state.auth = { status: 'ready', logged_in: false, oauth_enabled: true, name: '', uid: '' };
    renderAuthChip();
    closeDialog(dom.accountDialog);
    showToast('已退出登录。');
    await refreshAuth();
    await refreshQuota();
  } catch (error) {
    showToast(errorMessage(error));
  } finally {
    dom.logoutButton.disabled = false;
  }
}

/* ---------------------------------------------------------------------------
   v0.6 first-visit welcome / account dialog
   ------------------------------------------------------------------------- */

function welcomeSeen() {
  try {
    return sessionStorage.getItem(WELCOME_SEEN) === '1';
  } catch {
    return false;
  }
}

function markWelcomeSeen() {
  try {
    sessionStorage.setItem(WELCOME_SEEN, '1');
  } catch {
    /* storage unavailable: the topbar entry can still reopen the dialog */
  }
}

/* OAuth is optional: /healthz is the source of truth, /auth/me is the fallback.
   Any failure keeps the slot neutral and disabled — never a 500 dead end. */
async function loadOauthEnabled() {
  try {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), 1600);
    try {
      const response = await fetch('/healthz', {
        headers: { Accept: 'application/json' },
        credentials: 'same-origin',
        cache: 'no-store',
        signal: controller.signal,
      });
      if (response.ok) {
        const data = await response.json();
        if (data && typeof data.oauth_enabled === 'boolean') return data.oauth_enabled;
      }
    } finally {
      clearTimeout(timer);
    }
  } catch {
    /* /healthz unavailable: fall through to the existing app config */
  }
  if (state.auth.status === 'ready') return Boolean(state.auth.oauth_enabled);
  try {
    const data = await requestJSON('/auth/me');
    if (data && typeof data.oauth_enabled === 'boolean') return data.oauth_enabled;
  } catch {
    /* unknown state stays neutral and disabled */
  }
  return false;
}

function renderWelcomeOauth() {
  if (!dom.welcomeOauthSlot) return;
  dom.welcomeOauthSlot.replaceChildren();
  if (state.auth && state.auth.logged_in) {
    dom.welcomeOauthSlot.append(
      h(
        'p',
        { class: 'welcome-oauth-note welcome-oauth-account' },
        `已连接知乎账号：${textValue(state.auth.name, '知乎用户')}。档案与反馈会按当前账号保存。`,
      ),
      h('p', { class: 'welcome-oauth-note' }, '要换账号时，在右上角的账号入口退出登录即可。'),
    );
    return;
  }
  if (state.welcome.oauthEnabled) {
    dom.welcomeOauthSlot.append(
      h(
        'a',
        { class: 'btn btn-primary welcome-oauth-btn', id: 'welcome-oauth-login', href: `${API_BASE}/auth/zhihu/login` },
        '使用知乎账号登录',
      ),
      h(
        'p',
        { class: 'welcome-oauth-note' },
        '可选：登录后档案按知乎账号保存，也能匹配你收藏的知乎内容；不登录同样能用全部核心功能。',
      ),
    );
    return;
  }
  dom.welcomeOauthSlot.append(
    h(
      'button',
      {
        class: 'btn btn-quiet welcome-oauth-btn',
        id: 'welcome-oauth-disabled',
        type: 'button',
        disabled: true,
        title: '知乎 OAuth 尚未配置，绑定赛事 AppID/Key 后自动启用。',
      },
      WELCOME_OAUTH_DISABLED_COPY,
    ),
    h(
      'p',
      { class: 'welcome-oauth-note' },
      '当前还没绑定知乎 OAuth 的赛事 AppID/Key，入口先置灰留位；不登录也能完整使用全部核心功能。',
    ),
  );
}

function openWelcomeDialog() {
  if (!dom.welcomeDialog) return;
  renderWelcomeOauth();
  dom.welcomeKeyInput.value = '';
  dom.welcomeKeyInput.type = 'password';
  dom.welcomeKeyReveal.textContent = '显示';
  dom.welcomeKeyReveal.setAttribute('aria-pressed', 'false');
  dom.welcomeKeyStatus.textContent = state.key
    ? `当前已保存：${maskKey(state.key)}（只在本机，可在这里替换）`
    : '';
  showDialog(dom.welcomeDialog);
  requestAnimationFrame(() => {
    if (dom.welcomeDialog.open) dom.welcomeDialog.focus();
  });
}

function closeWelcomeDialog() {
  markWelcomeSeen();
  closeDialog(dom.welcomeDialog);
}

/* Shared post-key-change work for both the welcome dialog and the classic key dialog. */
function refreshAfterKeyChange() {
  refreshQuota();
  if (state.route && state.route.name === 'search') {
    const dec = getDecision(state.route.id);
    if (dec && (dec.search.status === 'quota' || dec.search.status === 'error')) {
      renderRoute({ focus: false });
    }
  }
}

function saveWelcomeKey() {
  const raw = dom.welcomeKeyInput.value.trim();
  if (!raw) {
    dom.welcomeKeyStatus.textContent = '请先输入 API Key；不想配置就点下面的免费体验。';
    dom.welcomeKeyInput.focus();
    return;
  }
  if (!/^[A-Za-z0-9_.-]{8,512}$/.test(raw)) {
    dom.welcomeKeyStatus.textContent = 'Key 格式看起来不对，只允许字母、数字、点、下划线和短横线。';
    dom.welcomeKeyInput.focus();
    return;
  }
  try {
    localStorage.setItem(STORAGE.key, raw);
  } catch {
    dom.welcomeKeyStatus.textContent = '无法写入本机存储，请检查浏览器隐私设置。';
    return;
  }
  state.key = raw;
  dom.welcomeKeyInput.value = '';
  dom.welcomeKeyStatus.textContent = `已保存：${maskKey(raw)}（只在本机）。`;
  renderKeyButton();
  markWelcomeSeen();
  closeDialog(dom.welcomeDialog);
  showToast('Key 已保存在本机，不消耗免费次数。');
  refreshAfterKeyChange();
}

async function maybeShowWelcome() {
  if (welcomeSeen()) return;
  state.welcome.oauthEnabled = await loadOauthEnabled();
  if (welcomeSeen()) return;
  markWelcomeSeen();
  openWelcomeDialog();
  announce('欢迎：可以登录知乎账号，或填入自己的 DeepSeek Key；也可以直接免费体验 2 次。');
}

function showDialog(dialog) {
  if (!dialog || dialog.open) return;
  dialog.showModal();
}

function closeDialog(dialog) {
  if (dialog && dialog.open) dialog.close();
}

function bindDialogOutsideClose(dialog) {
  dialog.addEventListener('click', (event) => {
    if (event.target !== dialog) return;
    const rect = dialog.getBoundingClientRect();
    const outside =
      event.clientX < rect.left ||
      event.clientX > rect.right ||
      event.clientY < rect.top ||
      event.clientY > rect.bottom;
    if (outside) dialog.close();
  });
}

function openKeyDialog() {
  dom.keyInput.value = '';
  dom.keyInput.type = 'password';
  dom.keyReveal.textContent = '显示';
  dom.keyReveal.setAttribute('aria-pressed', 'false');
  dom.keyClear.hidden = !state.key;
  dom.keyDialogStatus.textContent = state.key
    ? `当前已保存：${maskKey(state.key)}（只在本机）`
    : '当前没有保存 Key。';
  showDialog(dom.keyDialog);
  requestAnimationFrame(() => dom.keyInput.focus());
}

function saveKeyFromDialog() {
  const raw = dom.keyInput.value.trim();
  if (!raw) {
    dom.keyDialogStatus.textContent = '请先输入 API Key。';
    dom.keyInput.focus();
    return;
  }
  if (!/^[A-Za-z0-9_.-]{8,512}$/.test(raw)) {
    dom.keyDialogStatus.textContent = 'Key 格式看起来不对，只允许字母、数字、点、下划线和短横线。';
    dom.keyInput.focus();
    return;
  }
  try {
    localStorage.setItem(STORAGE.key, raw);
  } catch {
    dom.keyDialogStatus.textContent = '无法写入本机存储，请检查浏览器隐私设置。';
    return;
  }
  state.key = raw;
  renderKeyButton();
  dom.keyDialogStatus.textContent = `已保存：${maskKey(raw)}。只随请求头发送。`;
  dom.keyClear.hidden = false;
  showToast('Key 已保存在本机，不消耗免费次数。');
  closeDialog(dom.keyDialog);
  refreshAfterKeyChange();
}

function clearStoredKey() {
  try {
    localStorage.removeItem(STORAGE.key);
  } catch {
    /* ignore */
  }
  state.key = null;
  renderKeyButton();
  dom.keyInput.value = '';
  dom.keyClear.hidden = true;
  dom.keyDialogStatus.textContent = '已从本机清除。';
  refreshAfterKeyChange();
  showToast('已清除本机 Key。');
}

function showQuotaDialog(message) {
  dom.quotaMessage.textContent = message || FALLBACK_QUOTA_MESSAGE;
  showDialog(dom.quotaDialog);
}

/* ---------------------------------------------------------------------------
   Toasts / announcements / clipboard
   --------------------------------------------------------------------------- */

function showToast(message, duration = 3600) {
  if (!dom.toastRegion) return;
  while (dom.toastRegion.children.length >= 3) dom.toastRegion.firstElementChild.remove();
  const toast = h('div', { class: 'toast', text: message });
  dom.toastRegion.append(toast);
  setTimeout(() => toast.remove(), duration);
}

function announce(message) {
  liveRegion.textContent = '';
  requestAnimationFrame(() => {
    liveRegion.textContent = message;
  });
}

async function copyText(text, successMessage = '已复制。') {
  const value = String(text || '');
  if (!value) return;
  let copied = false;
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(value);
      copied = true;
    }
  } catch {
    copied = false;
  }
  if (!copied) {
    const textarea = document.createElement('textarea');
    textarea.value = value;
    textarea.setAttribute('readonly', '');
    textarea.style.position = 'fixed';
    textarea.style.left = '-9999px';
    textarea.style.opacity = '0';
    document.body.append(textarea);
    textarea.select();
    try {
      copied = document.execCommand('copy');
    } catch {
      copied = false;
    }
    textarea.remove();
  }
  showToast(copied ? successMessage : '复制失败，请手动选择文本。');
}

/* ---------------------------------------------------------------------------
   Router
   --------------------------------------------------------------------------- */

function parseRoute() {
  const raw = window.location.hash || '#/home';
  let path = raw.replace(/^#\/?/, '');
  let queryString = '';
  const queryIndex = path.indexOf('?');
  if (queryIndex !== -1) {
    queryString = path.slice(queryIndex + 1);
    path = path.slice(0, queryIndex);
  }
  const parts = path.split('/').filter(Boolean);
  const query = new URLSearchParams(queryString);
  const name = parts[0] || 'home';
  if (name === 'clarify' && parts[1] === 'new') return { name: 'clarify-new', id: null, query };
  if (name === 'clarify') return { name: 'clarify', id: parts[1] ? decodeURIComponent(parts.slice(1).join('/')) : null, query };
  if (name === 'search') return { name: 'search', id: parts[1] ? decodeURIComponent(parts.slice(1).join('/')) : null, query };
  if (name === 'future') return { name: 'future', id: parts[1] ? decodeURIComponent(parts.slice(1).join('/')) : null, query };
  if (name === 'archive' && parts[1]) {
    return { name: 'archive-detail', id: decodeURIComponent(parts.slice(1).join('/')), query };
  }
  if (name === 'archive') return { name: 'archive', id: null, query };
  if (name === 'community') return { name: 'community', id: null, query };
  if (name === 'home' || name === '') return { name: 'home', id: null, query };
  return { name: 'notfound', id: null, query };
}

function go(path) {
  const target = path.startsWith('#') ? path : '#' + (path.startsWith('/') ? path : '/' + path);
  if (window.location.hash === target) {
    renderRoute({ focus: false });
    return;
  }
  window.location.hash = target;
}

function titleFor(route) {
  const base = '反着搜 FanZheSou';
  switch (route.name) {
    case 'clarify-new':
      return `准备问题 · ${base}`;
    case 'clarify':
      return `先问清楚 · ${base}`;
    case 'search': {
      const dec = getDecision(route.id);
      return dec && dec.text ? `反搜：${shortText(dec.text, 28)} · ${base}` : `反搜结果 · ${base}`;
    }
    case 'future':
      return `未来的自己 · ${base}`;
    case 'archive':
      return `我的档案 · ${base}`;
    case 'archive-detail':
      return `决定档案 · ${base}`;
    case 'community':
      return `公开后悔档案 · ${base}`;
    case 'notfound':
      return `页面不存在 · ${base}`;
    default:
      return `${base} · 先看后悔，再做决定`;
  }
}

function setActiveNav(route) {
  const active =
    route.name === 'archive' || route.name === 'archive-detail'
      ? 'archive'
      : route.name === 'community'
        ? 'community'
        : 'home';
  for (const [key, link] of Object.entries(dom.nav)) {
    if (!link) continue;
    if (key === active) link.setAttribute('aria-current', 'page');
    else link.removeAttribute('aria-current');
  }
}

function focusRouteHeading() {
  const heading = dom.viewRoot.querySelector('#view-title');
  if (heading) heading.focus({ preventScroll: true });
  window.scrollTo({ top: 0, left: 0, behavior: 'auto' });
}

function abortForRoute(nextRoute) {
  if (state.viewAbort) {
    state.viewAbort.abort();
    state.viewAbort = null;
  }
  const keepSearch = nextRoute.name === 'search' && nextRoute.id === state.searchDecisionId;
  if (state.searchAbort && !keepSearch) abortSearch('route');
  const keepChat = nextRoute.name === 'future' && nextRoute.id === state.chatDecisionId;
  if (state.chatAbort && !keepChat) abortChat('route');
  if (state.communityAbort) {
    state.communityAbort.abort();
    state.communityAbort = null;
  }
  if (state.reader.open) closeReader({ restoreFocus: false });
  state.searchUI = null;
  state.futureUI = null;
}

function onHashChange() {
  const next = parseRoute();
  abortForRoute(next);
  renderRoute({ focus: true });
}

function renderRoute(options = {}) {
  const route = parseRoute();
  state.route = route;
  const ticket = ++state.renderTicket;
  document.title = titleFor(route);
  setActiveNav(route);
  let view;
  try {
    view = buildView(route, ticket);
  } catch (error) {
    console.error(error);
    view = buildFatalView(error);
  }
  if (ticket !== state.renderTicket) return;
  dom.viewRoot.replaceChildren(view);
  if (!state.hasRendered) {
    state.hasRendered = true;
    window.scrollTo({ top: 0, left: 0, behavior: 'auto' });
    return;
  }
  if (options.focus !== false) focusRouteHeading();
  else window.scrollTo({ top: 0, left: 0, behavior: 'auto' });
}

function viewTicket() {
  return state.renderTicket;
}

function stillOn(name, id) {
  const route = parseRoute();
  if (route.name !== name) return false;
  if (id && route.id !== id) return false;
  return true;
}

function buildView(route, ticket) {
  switch (route.name) {
    case 'home':
      return buildHomeView(ticket);
    case 'clarify-new':
      return buildClarifyPendingView();
    case 'clarify':
      return buildClarifyView(route.id);
    case 'search':
      return buildSearchView(route.id);
    case 'future':
      return buildFutureView(route.id);
    case 'archive':
      return buildArchiveListView(ticket);
    case 'archive-detail':
      return buildArchiveDetailView(route.id, ticket);
    case 'community':
      return buildCommunityView(route, ticket);
    default:
      return buildNotFoundView();
  }
}

function buildNotFoundView() {
  const view = h('div', { class: 'view' });
  view.append(
    h('div', { class: 'view-head' }, h('h1', { class: 'view-title', id: 'view-title', tabindex: '-1' }, '没有这个页面')),
    h(
      'div',
      { class: 'empty-state' },
      h('p', { class: 'empty-title' }, '页面可能已经移动'),
      h('p', { class: 'empty-copy' }, '返回首页，重新说出你的纠结。'),
      h('div', { class: 'empty-actions' }, h('button', { class: 'btn btn-primary', type: 'button', on: { click: () => go('/home') } }, '回首页')),
    ),
  );
  return view;
}

function buildFatalView(error) {
  const view = h('div', { class: 'view' });
  view.append(
    h('div', { class: 'view-head' }, h('h1', { class: 'view-title', id: 'view-title', tabindex: '-1' }, '页面没有加载起来')),
    h(
      'div',
      { class: 'error-state' },
      h('p', { class: 'error-title' }, '前端遇到了一个错误'),
      h('p', { class: 'error-copy' }, errorMessage(error)),
      h(
        'div',
        { class: 'error-actions' },
        h('button', { class: 'btn btn-primary', type: 'button', on: { click: () => window.location.reload() } }, '刷新重试'),
        h('button', { class: 'btn btn-quiet', type: 'button', on: { click: () => go('/home') } }, '回首页'),
      ),
    ),
  );
  return view;
}

function buildBackLink(label, path) {
  return h('button', { class: 'back-link', type: 'button', on: { click: () => go(path) } }, label);
}

/* ---------------------------------------------------------------------------
   Home
   --------------------------------------------------------------------------- */

function buildHomeView(ticket) {
  const view = h('div', { class: 'view view-home' });

  const hero = h(
    'div',
    { class: 'home-hero' },
    h('p', { class: 'hero-kicker' }, 'REVERSE SEARCH / 反着搜'),
    h('h1', { class: 'home-title', id: 'view-title', tabindex: '-1' }, '买之前，先看看别人怎么后悔。'),
    h('p', { class: 'home-sub' }, '把犹豫拆开：真实的后悔点、原话怎么说，再和未来的自己接着聊。不替你决定，只把代价说清楚。'),
  );

  const textarea = h('textarea', {
    id: 'composer-input',
    name: 'decision',
    rows: 2,
    maxlength: 1000,
    placeholder: '说说你在纠结什么，比如：想买一台扫地机器人，值不值？也可以直接粘贴知乎问题链接。',
    'aria-describedby': 'composer-hint',
  });
  textarea.value = state.draft.text || '';

  const charCounter = h('span', { class: 'char-counter mono', 'aria-hidden': 'true' }, `${Array.from(state.draft.text || '').length}/1000`);
  const urlBadge = h('div', { class: 'composer-url-badge', hidden: true }, '已识别知乎问题链接');
  const errorSlot = h('div', { id: 'composer-error', class: 'composer-error', hidden: true });

  const submitButton = h(
    'button',
    { class: 'btn btn-primary composer-submit', type: 'submit', id: 'composer-submit' },
    '开始反搜',
    h('span', { class: 'btn-arrow', 'aria-hidden': 'true' }, '↑'),
  );

  const form = h(
    'form',
    { class: 'composer', id: 'composer-form', novalidate: true },
    textarea,
    urlBadge,
    h(
      'div',
      { class: 'composer-bar' },
      h(
        'p',
        { class: 'composer-hint', id: 'composer-hint' },
        'Enter 发送 · Shift + Enter 换行',
        h('span', { class: 'mono' }, '·'),
        '支持知乎问题链接',
      ),
      h('div', { class: 'composer-meta' }, charCounter, submitButton),
    ),
    errorSlot,
  );

  textarea.addEventListener('input', () => {
    const count = Array.from(textarea.value).length;
    charCounter.textContent = `${count}/1000`;
    const trimmed = textarea.value.trim();
    const isUrl = looksLikeUrl(trimmed);
    urlBadge.hidden = !isZhihuQuestionUrl(trimmed);
    hideComposerError(errorSlot);
    autoGrowTextarea(textarea, 190);
  });
  textarea.addEventListener('keydown', (event) => {
    if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) {
      event.preventDefault();
      form.requestSubmit();
    }
  });

  form.addEventListener('submit', (event) => {
    event.preventDefault();
    const text = textarea.value.trim();
    if (!text) {
      showComposerError(errorSlot, '先说一句你在纠结什么。');
      textarea.focus();
      return;
    }
    if (Array.from(text).length > 1000) {
      showComposerError(errorSlot, '最多 1000 个字，删减一下再试。');
      textarea.focus();
      return;
    }
    if (looksLikeUrl(text) && !isZhihuQuestionUrl(text)) {
      showComposerError(errorSlot, '只支持知乎问题链接；也可以直接输入你的纠结，不用链接。');
      textarea.focus();
      return;
    }
    const source = isZhihuQuestionUrl(text) ? 'zhihu' : 'manual';
    submitButton.disabled = true;
    submitButton.textContent = '正在准备…';
    beginClarify(text, source);
  });

  const quickSlot = h('div', { class: 'quick-row', 'aria-label': '常青问题' });
  renderQuickChips(quickSlot, null, ticket);

  const pinnedSlot = h('div', { class: 'pinned-strip', id: 'pinned-reviews' });
  const poolSlot = h('div', { class: 'pool-body', id: 'decision-pool', 'aria-busy': 'false' });
  const poolNote = h('p', { class: 'pool-note', id: 'pool-note', role: 'note', hidden: true });
  const poolSection = h(
    'section',
    { class: 'section home-pool', 'aria-labelledby': 'pool-title' },
    h(
      'div',
      { class: 'section-head' },
      h(
        'div',
        {},
        h('p', { class: 'eyebrow' }, 'DECISION POOL / 决策池'),
        h('h2', { class: 'section-title', id: 'pool-title' }, '按你在纠结的事，挑一类'),
      ),
      h('p', { class: 'section-note' }, '真实个人决策，不做新闻热榜'),
    ),
    pinnedSlot,
    poolSlot,
    poolNote,
  );

  view.append(hero, form, quickSlot, poolSection);
  loadHomeRecommendations({ poolSlot, pinnedSlot, quickSlot, poolNote, ticket });
  requestAnimationFrame(() => autoGrowTextarea(textarea, 190));
  return view;
}

function autoGrowTextarea(textarea, maxHeight) {
  textarea.style.height = 'auto';
  const next = Math.min(textarea.scrollHeight, maxHeight);
  textarea.style.height = next + 'px';
}

function showComposerError(slot, message) {
  slot.replaceChildren(h('p', { class: 'form-error' }, message));
  slot.hidden = false;
}

function hideComposerError(slot) {
  slot.hidden = true;
  slot.replaceChildren();
}

function renderQuickChips(container, items, ticket) {
  if (ticket !== undefined && ticket !== viewTicket()) return;
  container.replaceChildren(h('span', { class: 'quick-label' }, '常青问题'));
  const source = Array.isArray(items) ? items.filter((item) => item && item.kind === 'evergreen').slice(0, 3) : [];
  const chips =
    source.length > 0
      ? source.map((item) => ({ label: textValue(item.title), value: textValue(item.title) }))
      : LOCAL_EVERGREEN.map((label) => ({ label, value: label }));
  for (const chip of chips) {
    container.append(
      h(
        'button',
        {
          class: 'chip quick-chip',
          type: 'button',
          on: {
            click: () => {
              const input = document.getElementById('composer-input');
              if (!input) return;
              input.value = chip.value;
              input.dispatchEvent(new Event('input', { bubbles: true }));
              input.focus();
              input.setSelectionRange(input.value.length, input.value.length);
            },
          },
        },
        chip.label,
      ),
    );
  }
}

function homeCategoryKey(item) {
  if (!item || typeof item !== 'object') return '';
  const raw = String(item.category || '').trim();
  if (!raw) return '';
  return CATEGORY_ALIASES[raw] || CATEGORY_ALIASES[raw.toLowerCase()] || '';
}

function homeItemButton(item, extraClass) {
  const title = textValue(item && item.title, '一个正在纠结的决定');
  const hint = textValue((item && (item.decision_hint || item.summary)) || '', '');
  return h(
    'button',
    {
      class: `pool-card${extraClass ? ' ' + extraClass : ''}`,
      type: 'button',
      'aria-label': `开始反搜：${title}`,
      on: {
        click: (event) => {
          const button = event.currentTarget;
          if (button.disabled) return;
          button.disabled = true;
          beginClarify(title, 'hot');
        },
      },
    },
    h('span', { class: 'pool-title' }, title),
    hint ? h('span', { class: 'pool-hint' }, hint) : null,
    h('span', { class: 'pool-arrow', 'aria-hidden': 'true' }, '↗'),
  );
}

function homeFallbackGroups() {
  return HOME_CATEGORIES.map((category) => ({
    ...category,
    items: (FALLBACK_POOL[category.key] || []).map((item) => ({ ...item, category: category.key })),
  }));
}

function renderPinnedReviews(pinnedSlot, pinned) {
  pinnedSlot.replaceChildren();
  if (!pinned.length) {
    pinnedSlot.hidden = true;
    return;
  }
  pinnedSlot.hidden = false;
  pinnedSlot.append(
    h(
      'p',
      { class: 'pinned-label' },
      h('span', { class: 'pin-dot', 'aria-hidden': 'true' }),
      '真实回访 · 已归档的真实反馈',
    ),
    h(
      'div',
      { class: 'pinned-row' },
      ...pinned.slice(0, 4).map((item) => homeItemButton(item, 'pinned-item')),
    ),
  );
}

async function loadHomeRecommendations({ poolSlot, pinnedSlot, quickSlot, poolNote, ticket }) {
  const now = Date.now();
  if (state.hot.status === 'ready' && now - state.hot.loadedAt < 10 * 60 * 1000) {
    renderHomeRecommendations({ poolSlot, pinnedSlot, quickSlot, poolNote, ticket });
    return;
  }
  poolSlot.setAttribute('aria-busy', 'true');
  poolSlot.replaceChildren(
    h(
      'div',
      { class: 'pool-loading' },
      h('div', { class: 'loading-row' }, h('span', { class: 'spinner' }), '正在取真实的个人决策池…'),
    ),
  );
  const controller = new AbortController();
  state.viewAbort = controller;
  try {
    const data = await requestJSON('/hot-decisions', { signal: controller.signal });
    if (ticket !== viewTicket()) return;
    const items = data && Array.isArray(data.items) ? data.items : [];
    state.hot = {
      status: 'ready',
      items,
      degraded: Boolean(data && data.degraded),
      error: null,
      loadedAt: Date.now(),
    };
    renderHomeRecommendations({ poolSlot, pinnedSlot, quickSlot, poolNote, ticket });
  } catch (error) {
    if (error.name === 'AbortError' || ticket !== viewTicket()) return;
    state.hot = { status: 'error', items: [], degraded: true, error, loadedAt: 0 };
    if (!stillOn('home')) return;
    renderHomeRecommendations({ poolSlot, pinnedSlot, quickSlot, poolNote, ticket });
  } finally {
    if (state.viewAbort === controller) state.viewAbort = null;
  }
}

function renderHomeRecommendations({ poolSlot, pinnedSlot, quickSlot, poolNote, ticket }) {
  if (ticket !== viewTicket()) return;
  const items = state.hot.items || [];
  renderQuickChips(quickSlot, items, ticket);
  poolSlot.setAttribute('aria-busy', 'false');

  const live = items.filter((item) => item && item.kind !== 'evergreen');
  const pinned = live.filter((item) => homeCategoryKey(item) === 'feedback');
  const groups = HOME_CATEGORIES.map((category) => ({
    ...category,
    items: live.filter((item) => homeCategoryKey(item) === category.key),
  }));
  const known = new Set(['feedback', ...HOME_CATEGORIES.map((category) => category.key)]);
  const extra = live.filter((item) => !known.has(homeCategoryKey(item)));
  const hasLive = pinned.length > 0 || groups.some((group) => group.items.length > 0) || extra.length > 0;

  const pinnedItems = hasLive ? pinned : FALLBACK_PINNED.map((item) => ({ ...item, category: 'feedback' }));
  const visibleGroups = hasLive ? groups : homeFallbackGroups();
  renderPinnedReviews(pinnedSlot, pinnedItems);

  const grid = h('div', { class: 'category-grid' });
  for (const group of visibleGroups) {
    grid.append(
      h(
        'section',
        { class: 'pool-group', dataset: { category: group.key }, 'aria-labelledby': `pool-${group.key}` },
        h(
          'div',
          { class: 'pool-group-head' },
          h(
            'div',
            { class: 'pool-group-copy' },
            h('h3', { class: 'pool-group-title', id: `pool-${group.key}` }, group.label),
            h('span', { class: 'pool-group-note' }, group.note),
          ),
          h('span', { class: 'pool-group-count mono' }, String(group.items.length).padStart(2, '0')),
        ),
        group.items.length
          ? h('div', { class: 'pool-list' }, ...group.items.slice(0, 3).map((item) => homeItemButton(item)))
          : h('p', { class: 'pool-empty' }, '这类暂时没有新决策，可以先自己写一句。'),
      ),
    );
  }
  poolSlot.replaceChildren(grid);

  if (extra.length) {
    poolSlot.append(
      h(
        'div',
        { class: 'pool-supplement' },
        h('p', { class: 'pool-supplement-label' }, '最近大家还在纠结'),
        h('div', { class: 'pool-list' }, ...extra.slice(0, 3).map((item) => homeItemButton(item))),
      ),
    );
  }

  if (!hasLive) {
    poolNote.hidden = false;
    poolNote.textContent =
      state.hot.status === 'error'
        ? '决策池接口暂时不可用，下面是编辑精选的常青决策，不是实时热度。可以直接在输入框里写你的纠结。'
        : '这次没有拿到实时的个人决策池，下面是编辑精选的常青决策，不是实时热度。';
  } else if (state.hot.degraded) {
    poolNote.hidden = false;
    poolNote.textContent = '推荐服务这次返回的是降级结果，可能不完整；常青问题仍然可以正常反搜。';
  } else {
    poolNote.hidden = true;
    poolNote.textContent = '';
  }
}

/* ---------------------------------------------------------------------------
   Clarify
   --------------------------------------------------------------------------- */

let pendingClarifySeq = 0;

function beginClarify(text, source) {
  const pending = {
    text,
    source,
    status: 'loading',
    error: null,
    seq: ++pendingClarifySeq,
  };
  state.draft = { text, source };
  state.pendingClarify = pending;
  go('/clarify/new');
  startClarifyRequest(pending);
}

async function startClarifyRequest(pending) {
  pending.status = 'loading';
  pending.error = null;
  if (stillOn('clarify-new')) renderRoute({ focus: false });
  try {
    const data = await requestJSON('/decisions/clarify', {
      method: 'POST',
      body: { decision_text: pending.text, source: pending.source },
    });
    if (state.pendingClarify !== pending) return;
    if (!data || !data.decision_id || !Array.isArray(data.questions) || !data.questions.length) {
      throw new ApiError(200, data, '后端返回的问题格式不完整。');
    }
    const decision = upsertDecision({
      id: String(data.decision_id),
      text: pending.text,
      source: pending.source,
      clarify: { questions: data.questions, matched_collections: data.matched_collections || [] },
      createdAt: new Date().toISOString(),
    });
    updateQuotaFromPayload(data);
    saveDecisions();
    state.pendingClarify = null;
    if (stillOn('clarify-new')) {
      go(`/clarify/${truncateHashId(decision.id)}`);
    } else if (stillOn('clarify', decision.id)) {
      renderRoute({ focus: false });
    }
  } catch (error) {
    if (state.pendingClarify !== pending) return;
    pending.status = 'error';
    pending.error = error;
    if (stillOn('clarify-new')) renderRoute({ focus: false });
    else showToast(errorMessage(error));
  }
}

function buildClarifyPendingView() {
  const pending = state.pendingClarify;
  const view = h('div', { class: 'view' });
  const text = pending ? pending.text : state.draft.text;
  view.append(
    buildBackLink('回到首页修改', '/home'),
    h('div', { class: 'view-head with-back' },
      h('h1', { class: 'view-title', id: 'view-title', tabindex: '-1' }, '先问清楚'),
      h('p', { class: 'view-sub' }, '问题正在按你的纠结生成。先看看是不是这件事，再决定怎么反搜。'),
    ),
    text ? h('div', { class: 'decision-quote' }, text) : null,
  );

  if (!pending) {
    view.append(
      h(
        'div',
        { class: 'empty-state' },
        h('p', { class: 'empty-title' }, '这次提问还没有准备好'),
        h('p', { class: 'empty-copy' }, '页面可能刷新过。回到首页重新提交一次就好。'),
        h('div', { class: 'empty-actions' }, h('button', { class: 'btn btn-primary', type: 'button', on: { click: () => go('/home') } }, '回首页')),
      ),
    );
    return view;
  }

  if (pending.status === 'error') {
    view.append(
      h(
        'div',
        { class: 'error-state' },
        h('p', { class: 'error-title' }, '问题没有生成出来'),
        h('p', { class: 'error-copy' }, errorMessage(pending.error)),
        h(
          'div',
          { class: 'error-actions' },
          h(
            'button',
            {
              class: 'btn btn-primary',
              type: 'button',
              on: {
                click: (event) => {
                  event.currentTarget.disabled = true;
                  startClarifyRequest(pending);
                },
              },
            },
            '再试一次',
          ),
          h('button', { class: 'btn btn-quiet', type: 'button', on: { click: () => go('/home') } }, '回去改问题'),
        ),
      ),
    );
    return view;
  }

  const skeleton = h('div', { class: 'clarify-skeleton', role: 'status', 'aria-label': '正在生成问题' });
  for (let i = 0; i < 2; i += 1) {
    skeleton.append(
      h(
        'div',
        { class: 'clarify-skeleton-card' },
        h('div', { class: 'skeleton', style: { width: '58%', height: '18px' } }),
        h('div', { class: 'skeleton', style: { width: '92%', height: '32px' } }),
        h('div', { class: 'skeleton', style: { width: '72%', height: '32px' } }),
      ),
    );
  }
  skeleton.append(h('div', { class: 'loading-row' }, h('span', { class: 'spinner' }), '正在生成 2–3 个问题…'));
  view.append(skeleton);
  return view;
}

function buildClarifyView(id) {
  const decision = getDecision(id);
  if (!decision || !decision.clarify.questions.length) {
    return buildMissingDecisionView('这次的问题没有找到', '回到首页重新提交，就能重新生成。');
  }

  const answers = new Map();
  const view = h('div', { class: 'view' });
  const questionForms = [];

  view.append(
    buildBackLink('回到首页修改', '/home'),
    h(
      'div',
      { class: 'view-head with-back' },
      h('h1', { class: 'view-title', id: 'view-title', tabindex: '-1' }, '先把这件事说清楚'),
      h('p', { class: 'view-sub' }, '回答两三个问题。选项会决定往哪一层搜，真实处境会让原话更接近你。'),
    ),
    h(
      'div',
      { class: 'decision-quote' },
      textValue(decision.text),
      h(
        'div',
        { class: 'quote-meta' },
        h('span', { class: 'pill' }, decision.source === 'zhihu' ? '知乎问题' : decision.source === 'hot' ? '热门话题' : '手动输入'),
        h('span', {}, '反搜会围绕这件事展开'),
      ),
    ),
  );

  const errorSlot = h('div', { id: 'clarify-error', hidden: true });
  const progress = h('span', { class: 'clarify-progress', id: 'clarify-progress' }, '');
  const submit = h('button', { class: 'btn btn-primary', type: 'submit', id: 'clarify-submit' }, '开始反搜');
  const form = h(
    'form',
    { class: 'clarify-form', id: 'clarify-form', novalidate: true },
    errorSlot,
  );

  const updateProgress = () => {
    let answered = 0;
    for (const qf of questionForms) {
      const value = answers.get(qf.qid) || { chip: '', extra: '' };
      if (value.chip || value.extra.trim()) answered += 1;
    }
    progress.textContent = `${answered}/${questionForms.length} 已作答`;
    submit.disabled = false;
  };

  decision.clarify.questions.forEach((question, index) => {
    const qid = String(question.id || `q${index + 1}`);
    const fieldset = h('fieldset', { class: 'clarify-q', dataset: { qid } });
    fieldset.append(
      h(
        'div',
        { class: 'q-head' },
        h('span', { class: 'q-index' }, String(index + 1).padStart(2, '0')),
        h('span', { class: 'q-text' }, textValue(question.text, `问题 ${index + 1}`)),
      ),
    );

    const chipRow = h('div', { class: 'chip-row' });
    const chips = Array.isArray(question.chips) ? question.chips : [];
    const extraId = `clarify-extra-${index}`;
    const qError = h('p', { class: 'q-error', hidden: true });
    const qf = { qid, extra: null };

    for (const chipLabel of chips) {
      const label = textValue(chipLabel);
      if (!label) continue;
      const chip = h(
        'button',
        {
          class: 'chip',
          type: 'button',
          'aria-pressed': 'false',
          on: {
            click: () => {
              const current = answers.get(qid) || { chip: '', extra: '' };
              current.chip = current.chip === label ? '' : label;
              answers.set(qid, current);
              for (const other of chipRow.children) {
                other.setAttribute('aria-pressed', other.textContent === current.chip ? 'true' : 'false');
              }
              fieldset.classList.remove('q-is-missing');
              qError.hidden = true;
              updateProgress();
            },
          },
        },
        label,
      );
      chipRow.append(chip);
    }
    fieldset.append(chipRow);

    if (question.allow_extra !== false) {
      const input = h('input', {
        id: extraId,
        class: 'text-input',
        type: 'text',
        maxlength: 300,
        placeholder: '用自己的话补一句（可选）',
        'aria-label': '补充说明，可选',
      });
      input.value = '';
      input.addEventListener('input', () => {
        const current = answers.get(qid) || { chip: '', extra: '' };
        current.extra = input.value;
        answers.set(qid, current);
        fieldset.classList.remove('q-is-missing');
        qError.hidden = true;
        updateProgress();
      });
      fieldset.append(
        h('div', { class: 'q-extra' }, h('label', { class: 'field-label', for: extraId }, '补充一句', h('span', { class: 'optional' }, '可选')), input),
      );
    }
    fieldset.append(qError);
    form.append(fieldset);
    questionForms.push({ ...qf, fieldset, qError });
  });

  updateProgress();

  const quotaNote =
    state.quota.mode === 'byok'
      ? '将使用你配置的 DeepSeek Key，不消耗免费次数。'
      : state.key
        ? '已配置 Key；后端会按 BYOK 模式处理，不消耗免费次数。'
        : `本次会消耗 1 次免费额度（当前剩余 ${Number(state.quota.remaining) || 0} 次）。`;

  form.append(
    h(
      'div',
      { class: 'clarify-foot' },
      h('p', { class: 'clarify-note' }, '反搜只使用公开内容与本站真实反馈；没有公开依据的地方会标注“需自行核实”。'),
      h(
        'div',
        { class: 'clarify-actions' },
        progress,
        submit,
      ),
    ),
    h('p', { class: 'fine-print' }, quotaNote),
  );

  form.addEventListener('submit', (event) => {
    event.preventDefault();
    const built = [];
    let firstMissing = null;
    for (const qf of questionForms) {
      const value = answers.get(qf.qid) || { chip: '', extra: '' };
      if (!value.chip && !value.extra.trim()) {
        qf.fieldset.classList.add('q-is-missing');
        qf.qError.hidden = false;
        qf.qError.replaceChildren(h('span', { class: 'form-error' }, '选一个选项，或自己补一句。'));
        if (!firstMissing) firstMissing = qf;
      } else {
        built.push({ question_id: qf.qid, chip: value.chip || '', extra: value.extra.trim() });
      }
    }
    if (firstMissing) {
      errorSlot.hidden = false;
      errorSlot.replaceChildren(h('p', { class: 'form-error', role: 'alert' }, '还有问题没有作答，补完再开始。'));
      const focusTarget = firstMissing.fieldset.querySelector('.chip, input');
      if (focusTarget) focusTarget.focus();
      return;
    }
    errorSlot.hidden = true;
    errorSlot.replaceChildren();
    submit.disabled = true;
    submit.textContent = '正在开始…';
    decision.answers = built;
    decision.search = emptySearch();
    decision.search.status = 'streaming';
    saveDecisions();
    go(`/search/${truncateHashId(decision.id)}`);
    startSearchFor(decision);
  });

  view.append(form);
  return view;
}

function buildMissingDecisionView(title, copy) {
  const view = h('div', { class: 'view' });
  view.append(
    h('div', { class: 'view-head' }, h('h1', { class: 'view-title', id: 'view-title', tabindex: '-1' }, title)),
    h(
      'div',
      { class: 'empty-state' },
      h('p', { class: 'empty-title' }, '没有找到这份记录'),
      h('p', { class: 'empty-copy' }, copy),
      h(
        'div',
        { class: 'empty-actions' },
        h('button', { class: 'btn btn-primary', type: 'button', on: { click: () => go('/home') } }, '回首页'),
        h('button', { class: 'btn btn-quiet', type: 'button', on: { click: () => go('/archive') } }, '看我的档案'),
      ),
    ),
  );
  return view;
}

/* ---------------------------------------------------------------------------
   Search / SSE
   --------------------------------------------------------------------------- */

function abortSearch(reason) {
  const controller = state.searchAbort;
  if (!controller) return;
  state.searchSeq += 1;
  state.searchAbort = null;
  const decisionId = state.searchDecisionId;
  state.searchDecisionId = null;
  const decision = getDecision(decisionId);
  if (decision && decision.search.status === 'streaming') {
    decision.search.status = reason === 'user' ? 'stopped' : 'interrupted';
    if (reason === 'route') decision.search.error = { message: '离开了搜索页，连接已中断。' };
    saveDecisions();
  }
  controller.abort();
  if (state.searchUI && stillOn('search', state.searchUI.decisionId)) refreshCurrentSearchView();
}

async function startSearchFor(decision, options = {}) {
  if (!decision || !decision.id) return;
  if (state.searchAbort) return;
  const seq = ++state.searchSeq;
  const controller = new AbortController();
  state.searchAbort = controller;
  state.searchDecisionId = decision.id;
  const previousCards = options.keepCards === false ? [] : decision.search.cards || [];
  decision.search = {
    ...emptySearch(),
    status: 'streaming',
    cards: options.keepCards === false ? [] : previousCards,
    startedAt: Date.now(),
  };
  saveDecisions();
  refreshCurrentSearchView();
  try {
    await streamSSE(
      `/decisions/${truncateHashId(decision.id)}/search`,
      {
        answers: decision.answers || [],
        include_collections: false,
        regenerate: Boolean(options.regenerate),
      },
      (event, data) => {
        if (seq !== state.searchSeq) return;
        handleSearchEvent(decision, event, data);
      },
      { signal: controller.signal },
    );
    if (seq === state.searchSeq && decision.search.status === 'streaming') {
      if (decision.search.cards.length) {
        decision.search.status = 'partial';
        decision.search.error = { message: '连接提前结束，已保留部分原话。' };
      } else {
        decision.search.status = 'error';
        decision.search.error = { message: '连接提前结束，没有收到原话。' };
      }
      saveDecisions();
      refreshCurrentSearchView();
    }
  } catch (error) {
    if (seq !== state.searchSeq) return;
    if (error.name === 'AbortError') {
      if (decision.search.status === 'streaming') {
        decision.search.status = 'interrupted';
        decision.search.error = { message: '搜索已中断。' };
      }
    } else if (error instanceof QuotaError) {
      decision.search.status = 'quota';
      decision.search.error = {
        code: 'free_quota_exceeded',
        message: error.message || FALLBACK_QUOTA_MESSAGE,
        payload: error.payload,
      };
      state.quota = { ...state.quota, mode: 'free', remaining: 0 };
      renderQuotaChip();
      showQuotaDialog(error.message || FALLBACK_QUOTA_MESSAGE);
    } else {
      decision.search.status = 'error';
      decision.search.error = { message: errorMessage(error) };
    }
    saveDecisions();
    refreshCurrentSearchView();
  } finally {
    if (state.searchAbort === controller) {
      state.searchAbort = null;
      state.searchDecisionId = null;
    }
    refreshQuota();
  }
}

function handleSearchEvent(decision, event, data) {
  const search = decision.search;
  if (event === 'meta') {
    search.meta = data && typeof data === 'object' ? { ...(search.meta || {}), ...data } : search.meta;
    updateQuotaFromPayload(data);
    if (data && data.cache_hit !== undefined) search.cacheHit = Boolean(data.cache_hit);
  } else if (event === 'plan') {
    search.plan = data && typeof data === 'object' ? data : null;
  } else if (event === 'summary') {
    search.summary = data && typeof data === 'object' ? textValue(data.summary, '') : '';
  } else if (event === 'stage') {
    if (!data || typeof data !== 'object') return;
    const key = textValue(data.stage, '');
    if (!key) return;
    search.stages[key] = {
      status: textValue(data.status, 'running'),
      label: textValue(data.label, STAGE_FALLBACK[key] || key),
      detail: textValue(data.detail, ''),
    };
    if (!search.stageOrder.includes(key)) search.stageOrder.push(key);
  } else if (event === 'dataset') {
    // v0.5 removed the result-page 本站真实反馈统计栏. The legacy SSE event is
    // accepted so the v0.4 backend contract still parses, but nothing renders.
  } else if (event === 'evidence') {
    const incoming = normalizeCards(data && data.cards);
    const merged = new Map((search.cards || []).map((card) => [card.n, card]));
    for (const card of incoming) merged.set(card.n, card);
    search.cards = Array.from(merged.values())
      .sort((a, b) => a.n - b.n)
      .slice(0, MAX_EVIDENCE);
  } else if (event === 'evidence_append') {
    const incoming = normalizeCards(data && data.cards);
    if (data && data.replace) {
      // The gap round rebuilds the minimum-cover set and can renumber cards.
      // Replace the whole list so every citation points at the refreshed card.
      search.cards = incoming.sort((a, b) => a.n - b.n).slice(0, MAX_EVIDENCE);
    } else {
      const merged = new Map((search.cards || []).map((card) => [card.n, card]));
      for (const card of incoming) merged.set(card.n, card);
      search.cards = Array.from(merged.values())
        .sort((a, b) => a.n - b.n)
        .slice(0, MAX_EVIDENCE);
    }
  } else if (event === 'regret') {
    search.regret = normalizeRegret(data && data.points);
  } else if (event === 'regret_append') {
    const incoming = normalizeRegret(data && data.points);
    if (data && data.replace) {
      search.regret = incoming;
    } else {
      const merged = new Map((search.regret || []).map((point) => [point.id || point.title + point.detail, point]));
      for (const point of incoming) {
        merged.set(point.id || point.title + point.detail, point);
      }
      search.regret = Array.from(merged.values());
    }
  } else if (event === 'exit_cost') {
    // v0.5 removed the 反悔代价 section; keep accepting the legacy event.
  } else if (event === 'done') {
    search.done = data && typeof data === 'object' ? data : null;
    search.status = 'done';
    if (search.done) {
      if (search.done.cache_hit !== undefined) search.cacheHit = Boolean(search.done.cache_hit);
      if (search.done.decision_mode) {
        search.plan = {
          ...(search.plan || {}),
          decision_mode: search.done.decision_mode,
          options: Array.isArray(search.done.options) ? search.done.options : (search.plan && search.plan.options) || [],
        };
      }
      if (search.done.summary) search.summary = search.done.summary;
      if (search.done.verification) search.verification = search.done.verification;
      if (Array.isArray(search.done.option_regrets) && search.done.option_regrets.length) {
        search.optionRegrets = normalizeOptionRegrets(search.done.option_regrets);
      }
      updateQuotaFromPayload(search.done);
    }
  } else if (event === 'error') {
    const code = data && data.code;
    search.error = data && typeof data === 'object' ? data : { message: '搜索出错。' };
    if (code === 'free_quota_exceeded') {
      search.status = 'quota';
      state.quota = { ...state.quota, mode: 'free', remaining: 0 };
      renderQuotaChip();
      showQuotaDialog(search.error.message || FALLBACK_QUOTA_MESSAGE);
    } else {
      search.status = 'error';
    }
  }
  saveDecisions();
  refreshCurrentSearchView();
}

function buildSearchView(decisionId) {
  const decision = getDecision(decisionId);
  if (!decision) return buildMissingDecisionView('这次反搜没有找到', '回到首页可以重新开始。');

  if (decision.search.status === 'streaming' && !state.searchAbort) {
    decision.search.status = 'interrupted';
    decision.search.error = { message: '页面刷新后连接已断开，可以重新搜索。' };
    saveDecisions();
  } else if (decision.search.status === 'idle' && !decision.search.cards.length) {
    decision.search.status = 'interrupted';
    decision.search.error = { message: '这次还没有开始搜索，点“重新搜索”开始。' };
    saveDecisions();
  }

  const view = h('div', { class: 'view view-search' });
  const cards = decision.search.cards || [];
  view.append(
    buildBackLink('回到首页', '/home'),
    h(
      'div',
      { class: 'view-head with-back search-top' },
      h('h1', { class: 'view-title', id: 'view-title', tabindex: '-1' }, '反搜结果'),
      h(
        'div',
        { class: 'search-decision' },
        h(
          'div',
          {},
          h('p', { class: 'search-decision-text' }, textValue(decision.text, '你的决定')),
          h(
            'div',
            { class: 'search-decision-meta' },
            h('span', { class: 'pill is-accent-dot' }, decision.source === 'zhihu' ? '知乎问题' : decision.source === 'hot' ? '热门话题' : '手动输入'),
            searchModePill(decision.search),
            cards.length ? h('span', { class: 'mono' }, `${cards.length} 条原话`) : null,
            h('span', {}, '只引用公开原话与真实反馈'),
          ),
        ),
      ),
    ),
  );

  const statusLine = h('div', { class: 'status-line', id: 'search-status', role: 'status', 'aria-live': 'polite' });
  const stopButton = h(
    'button',
    { class: 'btn btn-quiet btn-small', type: 'button', id: 'stop-search' },
    '停止',
  );
  const retryButton = h(
    'button',
    { class: 'btn btn-primary btn-small', type: 'button', id: 'retry-search' },
    '重新搜索',
  );
  stopButton.addEventListener('click', () => {
    stopButton.disabled = true;
    stopButton.textContent = '正在停止…';
    abortSearch('user');
  });
  retryButton.addEventListener('click', () => {
    const current = getDecision(decisionId);
    if (!current) return;
    if (current.search.status === 'quota' && !state.key) {
      openKeyDialog();
      return;
    }
    retryButton.disabled = true;
    startSearchFor(current, { regenerate: false });
  });

  view.append(
    h(
      'div',
      { class: 'search-toolbar' },
      statusLine,
      h('div', { class: 'toolbar-actions' }, retryButton, stopButton),
    ),
  );

  const errorSlot = h('div', { id: 'search-error-slot' });
  const stageList = h('ol', { class: 'stage-list', id: 'stage-list' });
  const stagePanel = h(
    'div',
    { class: 'search-panel', id: 'stage-panel' },
    h('p', { class: 'eyebrow' }, 'SEARCH PROGRESS / 反搜进度'),
    stageList,
  );
  const topSlot = h('div', { id: 'top-regret-slot' });
  const quoteSlot = h('div', { id: 'quote-slot' });
  const avoidedSlot = h('div', { id: 'avoided-slot' });
  const ctaSlot = h('div', { id: 'search-cta' });

  quoteSlot.addEventListener('click', (event) => {
    const original = event.target.closest('[data-orig-n]');
    if (original) {
      event.preventDefault();
      event.stopPropagation();
      const n = Number(original.dataset.origN);
      const current = getDecision(decisionId);
      const card = current && current.search.cards.find((item) => item.n === n);
      if (!card) return;
      openEvidence(decisionId, n, original);
      if (state.directSidecar) openSidecarFor(card);
      return;
    }
    const opener = event.target.closest('[data-open-card]');
    if (!opener) {
      const cardEl = event.target.closest('[data-card-n]');
      if (!cardEl) return;
      openCardFromList(cardEl);
      return;
    }
    openCardFromList(opener);
  });

  function openCardFromList(target) {
    const n = Number(target.dataset.openCard || target.dataset.cardN);
    if (!Number.isFinite(n)) return;
    const current = getDecision(decisionId);
    const card = current && current.search.cards.find((item) => item.n === n);
    if (!card) return;
    openEvidence(decisionId, n, target);
    if (state.directSidecar) openSidecarFor(card);
  }

  view.append(errorSlot, stagePanel, topSlot, quoteSlot, avoidedSlot, ctaSlot);

  const refs = {
    statusLine,
    stopButton,
    retryButton,
    stageList,
    errorSlot,
    topSlot,
    quoteSlot,
    avoidedSlot,
    ctaSlot,
  };
  state.searchUI = { decisionId, refs };
  refreshSearchUI(decision, refs);
  return view;
}

function refreshCurrentSearchView() {
  const ui = state.searchUI;
  if (!ui) return;
  if (!stillOn('search', ui.decisionId)) return;
  const decision = getDecision(ui.decisionId);
  if (!decision) return;
  refreshSearchUI(decision, ui.refs);
}

function retrySearchFromPanel(decision) {
  if (decision.search.status === 'quota' && !state.key) {
    openKeyDialog();
    return;
  }
  startSearchFor(decision, { regenerate: false });
}

function refreshSearchUI(decision, refs) {
  const search = decision.search;
  const status = search.status;
  const cards = search.cards || [];
  const isStreaming = status === 'streaming';
  const done = search.done || {};
  const meta = search.meta || {};

  refs.statusLine.replaceChildren();
  if (isStreaming) {
    refs.statusLine.append(h('span', { class: 'spinner', 'aria-hidden': 'true' }));
    refs.statusLine.append(h('strong', {}, '正在反搜'));
    refs.statusLine.append(h('span', { class: 'mono' }, cards.length ? `${cards.length} 条原话` : '连接中'));
  } else if (status === 'done') {
    refs.statusLine.append(h('strong', {}, '反搜完成'));
    const bits = [];
    if (cards.length) bits.push(`${cards.length} 条原话`);
    else if (Number.isFinite(Number(done.evidence_count))) bits.push(`${done.evidence_count} 条原话`);
    if (done.cache_hit || meta.cache_hit) bits.push('缓存命中');
    if (Number.isFinite(Number(done.elapsed_ms))) bits.push(`${(Number(done.elapsed_ms) / 1000).toFixed(1)}s`);
    if (bits.length) refs.statusLine.append(h('span', { class: 'mono' }, bits.join(' · ')));
  } else if (status === 'stopped') {
    refs.statusLine.append(h('strong', {}, '已停止'));
    refs.statusLine.append(h('span', { class: 'mono' }, `已保留 ${cards.length} 条原话`));
  } else if (status === 'interrupted') {
    refs.statusLine.append(h('strong', {}, '连接中断'));
    refs.statusLine.append(h('span', { class: 'mono' }, cards.length ? `已保留 ${cards.length} 条原话` : '可以重新搜索'));
  } else if (status === 'quota') {
    refs.statusLine.append(h('strong', {}, '免费次数用完了'));
    refs.statusLine.append(h('span', { class: 'mono' }, '填入 Key 可继续'));
  } else if (status === 'error') {
    refs.statusLine.append(h('strong', {}, '反搜失败'));
  } else if (status === 'partial') {
    refs.statusLine.append(h('strong', {}, '部分结果'));
    refs.statusLine.append(h('span', { class: 'mono' }, `${cards.length} 条原话`));
  } else {
    refs.statusLine.append(h('strong', {}, '准备反搜'));
  }

  refs.stopButton.hidden = !isStreaming;
  refs.stopButton.disabled = false;
  refs.stopButton.textContent = '停止';
  const canRetry = ['stopped', 'interrupted', 'error', 'quota', 'partial'].includes(status);
  refs.retryButton.hidden = !canRetry;
  refs.retryButton.disabled = false;
  refs.retryButton.textContent =
    status === 'quota' && !state.key ? '填入 Key 继续' : status === 'partial' ? '重新搜索' : '重新搜索';

  renderSearchError(decision, refs.errorSlot);
  renderStages(decision, refs.stageList);
  renderTopRegret(decision, refs.topSlot);
  renderQuoteCards(decision, refs.quoteSlot);
  renderAvoidedFold(decision, refs.avoidedSlot);
  renderSearchCTA(decision, refs.ctaSlot);
  applyActiveEvidence();
}

function renderSearchError(decision, slot) {
  slot.replaceChildren();
  const search = decision.search;
  if (search.status === 'quota') {
    const message = resultSafeText((search.error && search.error.message) || FALLBACK_QUOTA_MESSAGE);
    slot.append(
      h(
        'div',
        { class: 'error-state', role: 'alert' },
        h('p', { class: 'error-title' }, '免费次数已用完'),
        h('p', { class: 'error-copy' }, message),
        h(
          'div',
          { class: 'error-actions' },
          h(
            'button',
            {
              class: 'btn btn-primary btn-small',
              type: 'button',
              on: {
                click: () => {
                  if (!state.key) {
                    openKeyDialog();
                    return;
                  }
                  retrySearchFromPanel(decision);
                },
              },
            },
            state.key ? '用 Key 重新搜索' : '填入 DeepSeek Key',
          ),
        ),
      ),
    );
  } else if (search.status === 'error') {
    slot.append(
      h(
        'div',
        { class: 'error-state', role: 'alert' },
        h('p', { class: 'error-title' }, '这次没有搜完'),
        h('p', { class: 'error-copy' }, resultSafeText((search.error && search.error.message) || '请求失败，请稍后重试。')),
        h(
          'div',
          { class: 'error-actions' },
          h(
            'button',
            { class: 'btn btn-primary btn-small', type: 'button', on: { click: () => retrySearchFromPanel(decision) } },
            '重新搜索',
          ),
        ),
      ),
    );
  } else if (search.status === 'stopped') {
    slot.append(
      h(
        'div',
        { class: 'notice' },
        h('span', {}, h('strong', {}, '已停止。'), `保留 ${search.cards.length} 条已收到的原话，可以继续阅读，也可以重新搜索。`),
        h(
          'button',
          { class: 'btn btn-quiet btn-small', type: 'button', on: { click: () => retrySearchFromPanel(decision) } },
          '重新搜索',
        ),
      ),
    );
  } else if (search.status === 'interrupted') {
    slot.append(
      h(
        'div',
        { class: 'notice' },
        h('span', {}, h('strong', {}, '连接中断。'), resultSafeText((search.error && search.error.message) || '可以重新搜索。')),
        h(
          'button',
          { class: 'btn btn-quiet btn-small', type: 'button', on: { click: () => retrySearchFromPanel(decision) } },
          '重新搜索',
        ),
      ),
    );
  } else if (search.status === 'partial') {
    slot.append(
      h(
        'div',
        { class: 'notice' },
        h('span', {}, h('strong', {}, '只收到部分结果。'), resultSafeText((search.error && search.error.message) || '可以重新搜索补齐。')),
        h(
          'button',
          { class: 'btn btn-quiet btn-small', type: 'button', on: { click: () => retrySearchFromPanel(decision) } },
          '重新搜索',
        ),
      ),
    );
  }
}

function renderStages(decision, list) {
  const search = decision.search;
  const stages = search.stages || {};
  const order = [];
  for (const key of STAGE_ORDER) order.push(key);
  // v0.5 removed the 本站真实反馈/dataset statistics block, including its stage:
  // the legacy SSE stage is accepted but never rendered in the result pipeline.
  for (const key of Object.keys(stages)) {
    if (key === 'dataset' || order.includes(key)) continue;
    order.push(key);
  }
  const hasAny = Object.keys(stages).some((key) => key !== 'dataset');
  list.replaceChildren();

  if (!hasAny) {
    if (search.status === 'streaming') {
      list.append(h('li', { class: 'loading-row' }, h('span', { class: 'spinner' }), '正在连接检索服务…'));
    } else {
      list.append(h('li', { class: 'loading-row' }, '本次没有返回阶段数据。'));
    }
    return;
  }

  for (const key of order) {
    if (key === 'dataset') continue;
    const info = stages[key];
    if (!info && !STAGE_ORDER.includes(key)) continue;
    const status = info ? info.status : 'pending';
    const label = resultSafeText(info ? info.label : STAGE_FALLBACK[key] || key);
    const detail = resultSafeText(info ? info.detail : '');
    const stateLabel =
      status === 'running'
        ? '进行中'
        : status === 'done'
          ? '完成'
          : status === 'skipped'
            ? '跳过'
            : status === 'error'
              ? '出错'
              : '等待';
    const dot = status === 'done' ? '✓' : status === 'skipped' ? '—' : status === 'error' ? '!' : '';
    list.append(
      h(
        'li',
        { class: `stage-item is-${status}`, dataset: { stage: key } },
        h('span', { class: 'stage-dot', 'aria-hidden': 'true' }, dot),
        h('span', { class: 'stage-label' }, label),
        h('span', { class: 'stage-state' }, stateLabel),
        detail ? h('span', { class: 'stage-detail' }, detail) : null,
      ),
    );
  }
}

/* v0.5 top result section: one clean warm-white card per option (buy_or_not
   has exactly one) holding a single sentence from the first accepted regret
   point. Citation markers are stripped from the sentence; one small [n] chip
   points at the original quote card rendered below. */
function firstAcceptedPoint(points) {
  const list = Array.isArray(points) ? points : [];
  return list.find((point) => point && point.user_match !== 'avoided') || null;
}

function summarySentence(point) {
  const raw = textValue(point && point.detail, '');
  const stripped = raw
    .replace(/[\[［]\s*\d{1,2}\s*[\]］]/g, '')
    .replace(/\s+/g, ' ')
    .replace(/\s+([，。！？；：、,.!?;:])/g, '$1')
    .trim();
  if (!stripped) return resultSafeText(textValue(point && point.title, ''));
  const match = stripped.match(/^[\s\S]*?[。！？!?]/);
  let sentence = (match ? match[0] : stripped).trim();
  const runes = Array.from(sentence);
  if (runes.length > 80) sentence = runes.slice(0, 78).join('') + '…';
  return resultSafeText(sentence);
}

function summaryCitation(decision, point) {
  const cardNs = new Set(
    ((decision && decision.search && decision.search.cards) || []).map((card) => Number(card.n)),
  );
  const candidates = [...((point && point.citations) || []), ...citationNumbers(point && point.detail)];
  const unique = [];
  for (const value of candidates) {
    const n = Number(value);
    if (!Number.isFinite(n) || unique.includes(n)) continue;
    unique.push(n);
  }
  return unique.find((n) => cardNs.has(n)) ?? (unique.length ? unique[0] : null);
}

/* v0.6 top cards prefer the backend synthesis: `SearchResult.summary` for
   buy_or_not and `option_regrets[].summary` for compare. The first accepted
   regret point is only the fallback for old payloads; its detail is never
   presented as the top synthesis when a real summary exists. */
function topSummaryText(value) {
  const raw = textValue(value, '')
    .replace(/[\[［]\s*\d{1,2}\s*[\]］]/g, '')
    .replace(/\s+/g, ' ')
    .trim();
  if (!raw) return '';
  const safe = resultSafeText(raw);
  const runes = Array.from(safe);
  if (runes.length <= 120) return safe;
  return runes.slice(0, 118).join('').replace(/[，。；：、,.!?！？;\s]+$/, '') + '…';
}

function topSummaryForOption(search, label) {
  const key = optionKey(label);
  for (const item of (search && search.optionRegrets) || []) {
    if (!item || !item.option) continue;
    if (optionKey(item.option.label) !== key) continue;
    const summary = topSummaryText(item.summary);
    if (summary) return summary;
  }
  return '';
}

function buildTopRegretCard(decision, { label, point, summary, fallback }) {
  const card = h('article', { class: 'top-regret-card' });
  if (label) card.append(h('p', { class: 'top-regret-label' }, `选${label}`));
  const synthesis = topSummaryText(summary);
  const body = synthesis
    ? h('p', { class: 'top-regret-text' }, synthesis)
    : h('p', { class: 'top-regret-text' }, point ? summarySentence(point) : resultSafeText(fallback));
  if (!synthesis && point) {
    const n = summaryCitation(decision, point);
    if (n !== null) {
      body.append(document.createTextNode(' '));
      body.append(makeCiteChip(n, decision));
    }
  }
  card.append(body);
  return card;
}

function renderTopRegret(decision, slot) {
  const search = decision.search;
  slot.replaceChildren();
  const points = search.regret || [];
  if (!points.length) {
    if (search.status === 'streaming') {
      slot.append(h('div', { class: 'loading-row' }, h('span', { class: 'spinner' }), '正在归纳你最可能后悔的点…'));
    } else if (['done', 'partial', 'stopped', 'interrupted'].includes(search.status)) {
      slot.append(h('p', { class: 'results-note' }, '这次没有生成能被原句支撑的后悔点，不拿空话凑数。'));
    }
    return;
  }
  const { compareOptions, groups } = regretGroups(decision);
  const isCompare = compareOptions.length >= 2 && groups.length >= 2;
  const section = h('section', { class: 'results-section top-regret-section', 'aria-labelledby': 'top-regret-title' });
  section.append(
    h(
      'div',
      { class: 'results-head' },
      h('h2', { class: 'results-title', id: 'top-regret-title' }, '你最可能后悔的点'),
      h('span', { class: 'results-count mono' }, isCompare ? `${compareOptions.length} 个选项` : '一句话'),
    ),
  );
  const grid = h('div', { class: `top-regret-grid${isCompare ? ' is-compare' : ' is-single'}` });
  if (isCompare) {
    for (const option of compareOptions) {
      const group = groups.find((item) => optionKey(item.label) === optionKey(option.label)) || { points: [] };
      grid.append(
        buildTopRegretCard(decision, {
          label: textValue(option.label, ''),
          point: firstAcceptedPoint(group.points),
          summary: topSummaryForOption(search, option.label),
          fallback: '按你确认的条件，这一组的常见坑基本都排除了。',
        }),
      );
    }
  } else {
    const all = groups.flatMap((group) => group.points);
    grid.append(
      buildTopRegretCard(decision, {
        point: firstAcceptedPoint(all),
        summary: textValue(search.summary, ''),
        fallback: '按你确认的条件，这次常见的坑基本都排除了。',
      }),
    );
  }
  section.append(grid);
  slot.append(section);
}

/* v0.5 original-quote area: quote first (full text, never clamped), then a
   one-line source row with the original title and year/votes. */
function renderQuoteCards(decision, slot) {
  const search = decision.search;
  const cards = search.cards || [];
  slot.replaceChildren();
  const { compareOptions } = regretGroups(decision);
  const isCompare = compareOptions.length >= 2;

  const section = h('section', { class: 'results-section quote-section' });
  if (!cards.length) {
    section.setAttribute('aria-label', '原话检索');
    if (search.status === 'streaming') {
      const skeletonList = h('div', { class: 'evidence-list', 'aria-hidden': 'true' });
      for (let i = 0; i < MAX_EVIDENCE; i += 1) {
        skeletonList.append(
          h(
            'div',
            { class: 'evidence-card is-skeleton' },
            h(
              'div',
              { style: { padding: '15px 17px' } },
              h('div', { class: 'skeleton', style: { width: '88%', height: '18px', marginBottom: '10px' } }),
              h('div', { class: 'skeleton', style: { width: '96%', height: '18px', marginBottom: '9px' } }),
              h('div', { class: 'skeleton', style: { width: '64%', height: '12px' } }),
            ),
          ),
        );
      }
      section.append(skeletonList, h('div', { class: 'loading-row' }, h('span', { class: 'spinner' }), '正在筛出可引用的原句…'));
      slot.append(section);
    } else if (['done', 'partial', 'stopped', 'interrupted'].includes(search.status)) {
      const emptyTitle = search.status === 'done' ? '这次没有可引用的原句' : '还没有收到带原句的反馈';
      section.append(
        h(
          'div',
          { class: 'empty-state' },
          h('p', { class: 'empty-title' }, emptyTitle),
          h('p', { class: 'empty-copy' }, '没有原句就不放卡片，也不拿摘要凑数。可以换个说法，或直接看看公开后悔档案。'),
          h(
            'div',
            { class: 'empty-actions' },
            h('button', { class: 'btn btn-primary btn-small', type: 'button', on: { click: () => retrySearchFromPanel(decision) } }, '重新搜索'),
            h('button', { class: 'btn btn-quiet btn-small', type: 'button', on: { click: () => go('/community') } }, '看公开后悔档案'),
          ),
        ),
      );
      slot.append(section);
    }
    return;
  }

  if (isCompare) {
    section.setAttribute('aria-label', '按选项分组的原话');
    const used = new Set();
    const cardNsByOption = new Map();
    for (const item of search.optionRegrets || []) {
      if (!item || !item.option || !item.option.label) continue;
      cardNsByOption.set(optionKey(item.option.label), new Set(item.card_ns || []));
    }
    let index = 0;
    for (const option of compareOptions) {
      const label = textValue(option.label, '');
      const groupCards = cards.filter((card) => {
        if (card.option) return optionKey(card.option) === optionKey(label);
        // v0.4 option_regrets carry card_ns; use it when the card itself has no option.
        const assigned = cardNsByOption.get(optionKey(label));
        return Boolean(assigned && assigned.has(card.n));
      });
      groupCards.forEach((card) => used.add(card.n));
      if (!groupCards.length) continue;
      index += 1;
      const block = h('div', { class: 'quote-group', dataset: { option: label } });
      block.append(
        h(
          'div',
          { class: 'results-head quote-group-head' },
          h('h2', { class: 'results-title quote-group-title', id: `quote-title-${index}` }, `选${label}的后悔点`),
          h('span', { class: 'results-count mono' }, `${groupCards.length} 条原话`),
        ),
      );
      const groupList = h('div', { class: 'evidence-list' });
      for (const card of groupCards) groupList.append(buildQuoteCard(decision, card));
      block.append(groupList);
      section.append(block);
    }
    const rest = cards.filter((card) => !used.has(card.n));
    if (rest.length) {
      const restList = h('div', { class: 'evidence-list quote-rest' });
      for (const card of rest) restList.append(buildQuoteCard(decision, card));
      section.append(restList);
    }
  } else {
    section.setAttribute('aria-labelledby', 'quote-title');
    section.append(
      h(
        'div',
        { class: 'results-head' },
        h('h2', { class: 'results-title', id: 'quote-title' }, '知乎用户的后悔点'),
        h('span', { class: 'results-count mono' }, `${cards.length} 条原话`),
      ),
    );
    const list = h('div', { class: 'evidence-list', dataset: { evidenceCount: String(cards.length) } });
    for (const card of cards) list.append(buildQuoteCard(decision, card));
    section.append(list);
  }
  section.append(
    h('p', { class: 'quote-footnote' }, '每张卡只保留一句原话；同一篇文章若支撑两条结论，会出现两张指向不同原句的卡。'),
  );
  slot.append(section);
}

function buildQuoteCard(decision, card) {
  const title = displayEvidenceTitle(card);
  const quote = displayQuote(card);
  const validUrl = Boolean(card.url) && Boolean(safeHttpsUrl(card.url));
  const metaBits = [];
  const year = evidenceYear(card);
  if (year) metaBits.push(`${year} 年`);
  if (Number.isFinite(Number(card.votes)) && Number(card.votes) > 0) metaBits.push(`${formatInt(card.votes)} 赞同`);
  const main = h(
    'div',
    { class: 'card-main', dataset: { openCard: String(card.n) } },
    h('blockquote', { class: 'card-quote', title: quote }, quote),
    h(
      'p',
      { class: 'card-source' },
      h(
        'button',
        {
          class: 'card-title',
          type: 'button',
          dataset: { openCard: String(card.n) },
          'aria-label': `打开原话 ${card.n}：${title}`,
        },
        title,
      ),
      metaBits.length ? h('span', { class: 'card-source-meta' }, `· ${metaBits.join(' · ')}`) : null,
    ),
  );
  const actions = h('div', { class: 'card-actions' });
  if (validUrl) {
    actions.append(
      h(
        'button',
        {
          class: 'orig-link',
          type: 'button',
          dataset: { origN: String(card.n) },
          title: state.directSidecar ? '打开原文并联动右侧附属窗口' : '打开原文（右侧阅读）',
          'aria-label': `打开原话 ${card.n}：${title}`,
        },
        '原文',
      ),
    );
  }
  return h('article', { class: 'evidence-card', dataset: { cardN: String(card.n) } }, main, actions);
}

/* v0.4 honesty kept in a compact, collapsed fold: once the user's confirmed
   conditions rule most common pitfalls out, say how many were excluded instead
   of silently dropping them. It sits after the original-quote area and never
   adds badges to the top summary card. */
function renderAvoidedFold(decision, slot) {
  slot.replaceChildren();
  const points = decision.search.regret || [];
  const avoided = points.filter((point) => point && point.user_match === 'avoided');
  if (!avoided.length) return;
  const labels =
    shortText(avoided.slice(0, 2).map((point) => point.title).join('、'), 30) + (avoided.length > 2 ? ' 等' : '');
  const details = h('details', { class: 'avoided-fold', dataset: { avoidedCount: String(avoided.length) } });
  details.append(
    h(
      'summary',
      { class: 'avoided-fold-summary' },
      h('span', { class: 'avoided-fold-text' }, `✓ 按你选的条件，已为你排除 ${avoided.length} 个常见坑（${labels}）`),
      h('span', { class: 'avoided-fold-action' }, '· 展开核对'),
    ),
  );
  const inner = h('div', { class: 'avoided-fold-body' });
  for (const point of avoided) {
    inner.append(buildRegretPoint(decision, point));
    const refs = buildAvoidedEvidence(decision, point);
    if (refs) inner.append(refs);
  }
  details.append(inner);
  slot.append(h('section', { class: 'results-section avoided-section', 'aria-label': '已排除的常见坑' }, details));
}

/* The fold is not a dead end: each ruled-out risk keeps a compact, clickable
   original-quote card so the user can check the sentence behind it. */
function buildAvoidedEvidence(decision, point) {
  const numbers = new Set([...(point.citations || []), ...citationNumbers(point.detail)]);
  const cards = (decision.search.cards || []).filter((card) => numbers.has(card.n));
  if (!cards.length) return null;
  const wrap = h('div', { class: 'avoided-evidence' }, h('p', { class: 'avoided-evidence-label' }, '核对依据'));
  for (const card of cards) {
    wrap.append(
      h(
        'button',
        {
          class: 'avoided-evidence-card',
          type: 'button',
          'aria-label': `打开原话 ${card.n}：${displayEvidenceTitle(card)}`,
          on: {
            click: (event) => {
              event.preventDefault();
              event.stopPropagation();
              openEvidence(decision.id, card.n, event.currentTarget);
              if (state.directSidecar) openSidecarFor(card);
            },
          },
        },
        h('span', { class: 'avoided-evidence-n mono' }, `[${card.n}]`),
        h('span', { class: 'avoided-evidence-text' }, shortText(displayQuote(card), 42)),
      ),
    );
  }
  return wrap;
}

function buildRegretPoint(decision, point) {
  const detail = h('p', { class: 'regret-point-detail' });
  renderRichText(detail, resultSafeText(point.detail || ''), decision);
  const missingCitations = (point.citations || []).filter((n) => !citationNumbers(point.detail).includes(n));
  if (missingCitations.length) {
    detail.append(h('span', { class: 'point-cites' }, ' 引用 ', ...missingCitations.map((n) => makeCiteChip(n, decision))));
  }
  const row = h(
    'div',
    { class: `regret-point risk-${point.user_match || 'uncertain'}` },
    h(
      'div',
      { class: 'regret-point-head' },
      h('h3', { class: 'regret-point-title' }, resultSafeText(point.title)),
      riskBadge(point),
    ),
    detail,
  );
  if (point.match_reason) {
    row.append(h('p', { class: 'risk-match-reason' }, `对应你的回答：${resultSafeText(point.match_reason)}`));
  }
  if (point.support_reason) {
    row.append(h('p', { class: 'risk-support-reason' }, `原句依据：${resultSafeText(point.support_reason)}`));
  }
  return row;
}

function riskBadge(point) {
  if (point.user_match === 'hit') {
    return h('span', { class: 'risk-badge risk-badge-hit' }, '贴合你的情况');
  }
  if (point.user_match === 'avoided') {
    return h('span', { class: 'risk-badge risk-badge-avoided' }, '按你条件风险较低');
  }
  return h('span', { class: 'risk-badge risk-badge-uncertain' }, '需你核对');
}

function evidenceYear(card) {
  if (card && card.year !== undefined && card.year !== null && card.year !== '') return String(card.year);
  if (card && card.created_at) {
    const date = new Date(card.created_at);
    if (!Number.isNaN(date.getTime())) return String(date.getFullYear());
  }
  return '';
}

function renderSearchCTA(decision, slot) {
  slot.replaceChildren();
  const search = decision.search;
  if (!['done', 'partial', 'stopped'].includes(search.status)) return;
  if (!search.cards.length) return;
  if (decision.outcome) {
    slot.append(
      h(
        'div',
        { class: 'next-step' },
        h('h2', { class: 'next-step-title' }, '这个决定已经记下'),
        h('p', { class: 'next-step-copy' }, `结果：${decision.outcome === 'dissuaded' ? '决定不买了' : '还是决定买'}。可以去档案补充真实反馈。`),
        h(
          'div',
          { class: 'next-step-actions' },
          h('button', { class: 'btn btn-primary', type: 'button', on: { click: () => go(`/archive/${truncateHashId(decision.id)}`) } }, '打开档案'),
          h('button', { class: 'btn btn-quiet', type: 'button', on: { click: () => go('/community') } }, '看公开后悔档案'),
        ),
      ),
    );
    return;
  }
  slot.append(
    h(
      'div',
      { class: 'next-step' },
      h('h2', { class: 'next-step-title' }, '下一步：和未来的自己聊明白'),
      h('p', { class: 'next-step-copy' }, '它只根据上面的原话回应你，不会固定三问；你纠正过的坑会被划掉。随时可以停下来建档。'),
      h(
        'div',
        { class: 'next-step-actions' },
        h(
          'button',
          { class: 'btn btn-primary', type: 'button', id: 'to-future', on: { click: () => go(`/future/${truncateHashId(decision.id)}`) } },
          '进入对话',
          h('span', { class: 'btn-arrow', 'aria-hidden': 'true' }, '→'),
        ),
        h('button', { class: 'btn btn-quiet', type: 'button', on: { click: () => go('/archive') } }, '先看我的档案'),
      ),
      h('p', { class: 'next-step-note' }, state.quota.mode === 'byok' ? `使用你的 Key，不额外消耗免费次数；最多 ${MAX_ROUNDS} 轮对话。` : `最多 ${MAX_ROUNDS} 轮对话，不额外消耗免费次数。`),
    ),
  );
}

/* ---------------------------------------------------------------------------
   Rich text + citations
   --------------------------------------------------------------------------- */

function makeCiteChip(n, decision, resolveN) {
  const local = Number(n);
  const card =
    typeof resolveN === 'function'
      ? resolveN(local)
      : decision && decision.search.cards.find((item) => item.n === local);
  const label = `[${local}]`;
  if (!card) {
    return h('span', { class: 'cite-chip is-missing', title: '原话编号没有找到' }, label);
  }
  const title = displayEvidenceTitle(card);
  return h(
    'button',
    {
      class: 'cite-chip',
      type: 'button',
      dataset: { citeN: String(card.n) },
      'aria-label': `查看原话 ${card.n}：${title}`,
      title: `原话 ${card.n}：${title}`,
      on: {
        click: () => openEvidence(decision.id, card.n),
      },
    },
    label,
  );
}

function renderRichText(container, text, decision, resolveN) {
  container.replaceChildren();
  const raw = String(text || '');
  const re = /[\[［](\d{1,2})[\]］]/g;
  let lastIndex = 0;
  let match;
  while ((match = re.exec(raw)) !== null) {
    if (match.index > lastIndex) container.append(document.createTextNode(raw.slice(lastIndex, match.index)));
    container.append(makeCiteChip(Number(match[1]), decision, resolveN));
    lastIndex = match.index + match[0].length;
  }
  if (lastIndex < raw.length) container.append(document.createTextNode(raw.slice(lastIndex)));
}

/* ---------------------------------------------------------------------------
   Split reader and Zhihu sidecar
   --------------------------------------------------------------------------- */

function isSplitAvailable() {
  return window.matchMedia('(min-width: 900px)').matches;
}

function clamp(value, min, max) {
  return Math.min(Math.max(value, min), max);
}

function splitBounds() {
  const width = window.innerWidth;
  const min = Math.max(340, Math.min(520, width * 0.32));
  const max = Math.min(width * 0.62, width - 432);
  return { min: Math.max(340, Math.min(min, max)), max: Math.max(min, max) };
}

function splitWidthForRatio() {
  const bounds = splitBounds();
  return Math.round(clamp(window.innerWidth * state.split.ratio, bounds.min, bounds.max));
}

function setSplitWidth(px) {
  if (!dom.workbench) return;
  dom.workbench.style.setProperty('--split-left', px + 'px');
  const percent = Math.round((px / window.innerWidth) * 100);
  dom.divider.setAttribute('aria-valuenow', String(percent));
  dom.divider.setAttribute('aria-valuetext', `左侧 ${percent}%`);
}

function applyActiveEvidence() {
  if (!dom.viewRoot) return;
  const cards = dom.viewRoot.querySelectorAll('[data-card-n]');
  for (const card of cards) {
    const isActive =
      state.reader.open && Number(card.dataset.cardN) === Number(state.reader.n) && state.reader.decisionId === currentReaderDecisionId();
    card.classList.toggle('is-active', Boolean(isActive));
  }
}

function currentReaderDecisionId() {
  const route = parseRoute();
  if (route.name === 'search' || route.name === 'future' || route.name === 'archive-detail') return route.id;
  return state.reader.decisionId;
}

function applyReaderPresentation() {
  if (!state.reader.open) return;
  const split = isSplitAvailable();
  state.reader.mode = split ? 'split' : 'sheet';
  if (split) {
    dom.reader.classList.remove('is-sheet-open');
    dom.sheetBackdrop.hidden = true;
    document.body.classList.remove('has-sheet');
    dom.reader.removeAttribute('role');
    dom.reader.removeAttribute('aria-modal');
    if (dom.header) dom.header.inert = false;
    if (dom.footer) dom.footer.inert = false;
    if (dom.viewRoot) dom.viewRoot.inert = false;
    setSplitWidth(splitWidthForRatio());
  } else {
    dom.reader.classList.add('is-sheet-open');
    dom.sheetBackdrop.hidden = false;
    document.body.classList.add('has-sheet');
    dom.reader.setAttribute('role', 'dialog');
    dom.reader.setAttribute('aria-modal', 'true');
    if (dom.header) dom.header.inert = true;
    if (dom.footer) dom.footer.inert = true;
    if (dom.viewRoot) dom.viewRoot.inert = true;
  }
}

function openEvidence(decisionId, n, trigger) {
  const decision = getDecision(decisionId);
  if (!decision) return;
  const card = decision.search.cards.find((item) => item.n === Number(n));
  if (!card) {
    showToast('没有找到这条原话。');
    return;
  }
  const isSame = state.reader.open && state.reader.decisionId === decision.id && Number(state.reader.n) === Number(n);
  state.reader = {
    open: true,
    decisionId: decision.id,
    n: Number(n),
    mode: state.reader.mode,
    lastTrigger: trigger || state.reader.lastTrigger || document.activeElement,
  };
  if (!isSame) setSplitWidth(splitWidthForRatio());
  dom.workbench.classList.add('is-split');
  dom.divider.hidden = false;
  dom.divider.tabIndex = 0;
  dom.reader.inert = false;
  dom.reader.setAttribute('aria-hidden', 'false');
  applyReaderPresentation();
  renderReader(card);
  applyActiveEvidence();
  announce(`已在右侧打开原话 ${n}：${displayEvidenceTitle(card)}`);
  if (!isSplitAvailable()) {
    requestAnimationFrame(() => dom.readerClose.focus());
  }
}

function renderReader(card) {
  const decision = getDecision(state.reader.decisionId);
  if (!decision || !card) return;
  const cards = decision.search.cards;
  const index = cards.findIndex((item) => item.n === card.n);
  const title = displayEvidenceTitle(card);
  dom.readerCount.textContent = `${index + 1} / ${cards.length}`;
  dom.readerTitle.textContent = title;
  dom.readerPrev.disabled = index <= 0;
  dom.readerNext.disabled = index >= cards.length - 1;
  dom.readerPrev.title = index > 0 ? `上一条：[${cards[index - 1].n}] ${displayEvidenceTitle(cards[index - 1])}` : '已经是第一条';
  dom.readerNext.title =
    index < cards.length - 1 ? `下一条：[${cards[index + 1].n}] ${displayEvidenceTitle(cards[index + 1])}` : '已经是最后一条';
  dom.readerSourceChip.textContent = sourceKindLabel(card);

  dom.readerMeta.replaceChildren();
  const metaBits = evidenceMetaParts(card).slice();
  if (card.author) metaBits.push(`作者 ${card.author}`);
  if (card.comments.length) metaBits.push(`${card.comments.length} 条评论摘录`);
  if (!metaBits.length) metaBits.push('后端没有提供作者与互动数据');
  for (const bit of metaBits) dom.readerMeta.append(h('span', {}, bit));

  const zhihu = Boolean(cleanZhihuUrl(card.url));
  const external = Boolean(cleanExternalUrl(card.url));
  dom.readerSidecarLabel.textContent = zhihu ? SIDECAR_LABEL_ZHIHU : external ? SIDECAR_LABEL_SOURCE : '原文链接不可用';
  dom.readerSidecarOpen.disabled = !external;
  dom.readerSidecarOpen.title = external
    ? zhihu
      ? '在新的命名窗口打开知乎原页，并用文本片段定位到这句原话'
      : '在命名附属窗口打开原文，并定位到这句原话'
    : '这条原话没有有效的 https 原文链接';

  dom.directToggle.checked = state.directSidecar;
  dom.readerBody.replaceChildren(buildReaderDocument(card, decision));
  scrollReaderToQuote();
}

function locateQuote(content, quote) {
  if (!content || !quote) return null;
  let index = content.indexOf(quote);
  let length = quote.length;
  if (index < 0) {
    const trimmed = quote.replace(/[。！？!?；;，,、…\s]+$/u, '');
    if (Array.from(trimmed).length >= 6) {
      index = content.indexOf(trimmed);
      length = trimmed.length;
    }
  }
  if (index < 0) return null;
  return { index, length };
}

function appendTextWithQuote(container, content, match) {
  if (!match) {
    container.append(document.createTextNode(content));
    return;
  }
  if (match.index > 0) container.append(document.createTextNode(content.slice(0, match.index)));
  container.append(h('mark', { class: 'fzs-quote-flash' }, content.slice(match.index, match.index + match.length)));
  const rest = content.slice(match.index + match.length);
  if (rest) container.append(document.createTextNode(rest));
}

function scrollReaderToQuote() {
  requestAnimationFrame(() => {
    const mark = dom.readerBody.querySelector('mark.fzs-quote-flash');
    if (!mark) return;
    try {
      mark.scrollIntoView({ block: 'center', behavior: 'smooth' });
    } catch {
      mark.scrollIntoView();
    }
  });
}

function buildReaderDocument(card, decision) {
  const doc = h('article', { class: 'reader-doc', 'aria-labelledby': 'reader-title' });
  const quote = normalizeQuote(card.quote);
  const content = textValue(card.content_text, '');
  const match = locateQuote(content, quote);
  const host = evidenceHost(card);

  const dl = h('dl', { class: 'reader-meta-grid' });
  const rows = [
    ['来源', sourceKindLabel(card) + (host ? ` · ${host}` : '')],
    ['作者', textValue(card.author, '未提供')],
    ['年份', evidenceYear(card) ? evidenceYear(card) + ' 年' : '未提供'],
    ['赞同', Number.isFinite(Number(card.votes)) && Number(card.votes) > 0 ? formatInt(card.votes) : '未提供'],
    ['评论摘录', card.comments.length ? `${card.comments.length} 条` : '无'],
    ['发布时间', card.created_at ? formatDate(card.created_at) : '未提供'],
  ];
  for (const [label, value] of rows) {
    dl.append(h('div', {}, h('dt', {}, label), h('dd', {}, value)));
  }
  doc.append(dl);

  if (quote && !match) {
    doc.append(h('h3', { class: 'reader-body-title' }, '摘录原句'));
    doc.append(
      h('blockquote', { class: 'reader-quote-lead' }, h('mark', { class: 'fzs-quote-flash' }, quote)),
    );
  }

  doc.append(h('h3', { class: 'reader-body-title' }, '原文内容'));
  const contentNode = h('div', { class: 'reader-content' });
  if (content) {
    appendTextWithQuote(contentNode, content, match);
  } else if (quote) {
    contentNode.append(h('mark', { class: 'fzs-quote-flash' }, quote));
  } else {
    contentNode.append('后端没有返回这篇的正文摘录，可以在附属窗口打开原页阅读。');
  }
  doc.append(contentNode);

  if (card.comments.length) {
    doc.append(h('h3', { class: 'reader-body-title' }, '评论摘录'));
    const list = h('ul', { class: 'reader-comments' });
    for (const comment of card.comments) list.append(h('li', {}, comment));
    doc.append(list);
  }

  const actions = h('div', { class: 'reader-actions' });
  const copyPayload = [
    displayEvidenceTitle(card),
    displayQuote(card),
    card.author ? `作者：${card.author}` : '',
    card.url || '',
  ]
    .filter(Boolean)
    .join('\n');
  actions.append(
    h(
      'button',
      {
        class: 'btn btn-quiet',
        type: 'button',
        on: { click: () => copyText(copyPayload, '原句与来源已复制。') },
      },
      '复制原句',
    ),
  );
  if (cleanExternalUrl(card.url)) {
    actions.append(
      h(
        'button',
        {
          class: 'btn btn-quiet',
          type: 'button',
          on: { click: () => openSidecarFor(card) },
        },
        '打开原文窗口',
      ),
    );
  }
  doc.append(actions);
  doc.append(
    h(
      'p',
      { class: 'reader-footnote' },
      '划亮的是来源原句，正文与评论来自后端检索结果，未做改写；原始内容以来源页面为准，这里不内嵌第三方页面。',
    ),
  );
  return doc;
}

function closeReader(options = {}) {
  if (!state.reader.open) return;
  const trigger = state.reader.lastTrigger;
  state.reader = { open: false, decisionId: null, n: null, mode: null, lastTrigger: trigger };
  dom.workbench.classList.remove('is-split');
  dom.reader.classList.remove('is-sheet-open');
  dom.reader.inert = true;
  dom.reader.setAttribute('aria-hidden', 'true');
  dom.reader.removeAttribute('role');
  dom.reader.removeAttribute('aria-modal');
  dom.divider.hidden = true;
  dom.divider.tabIndex = -1;
  dom.sheetBackdrop.hidden = true;
  document.body.classList.remove('has-sheet');
  if (dom.header) dom.header.inert = false;
  if (dom.footer) dom.footer.inert = false;
  if (dom.viewRoot) dom.viewRoot.inert = false;
  applyActiveEvidence();
  if (options.restoreFocus !== false) {
    if (trigger && document.contains(trigger) && !trigger.closest('[inert]')) {
      try {
        trigger.focus({ preventScroll: true });
      } catch {
        /* trigger may be gone */
      }
    } else {
      const heading = dom.viewRoot.querySelector('#view-title');
      if (heading) heading.focus({ preventScroll: true });
    }
  }
  announce('已收起分屏。');
}

function stepReader(delta) {
  const decision = getDecision(state.reader.decisionId);
  if (!decision) return;
  const cards = decision.search.cards;
  const index = cards.findIndex((item) => item.n === Number(state.reader.n));
  const next = cards[index + delta];
  if (!next) return;
  openEvidence(decision.id, next.n);
}

function currentReaderCard() {
  const decision = getDecision(state.reader.decisionId);
  if (!decision) return null;
  return decision.search.cards.find((item) => item.n === Number(state.reader.n)) || null;
}

function textFragmentSnippet(quote) {
  const cleaned = normalizeQuote(quote);
  if (!cleaned) return '';
  // Chrome matches #:~:text= against the page's native text. Never delete
  // punctuation from the middle and concatenate the remainder: that produces a
  // fragment which does not exist on the page. Use the longest native
  // punctuation-free clause of 10-24 characters instead.
  const clauses = cleaned
    .split(/[，。！？、；：,.!?;:"'“”‘’「」『』（）()《》〈〉【】\[\]{}…—–\-·~`@#$%^&*+=|\\/<>]+/u)
    .map((part) => part.trim())
    .filter((part) => Array.from(part).length >= 10);
  let best = '';
  for (const clause of clauses) {
    if (Array.from(clause).length > 24) continue;
    if (Array.from(clause).length > Array.from(best).length) best = clause;
  }
  if (best) return best;
  // No clean 10-24 char clause (short clauses, English punctuation, …): keep a
  // native slice of the original text. It may contain punctuation, which the
  // text-fragment spec accepts; what it must not be is a fabricated
  // punctuation-stripped concatenation.
  const runes = Array.from(cleaned);
  if (runes.length < 10) return '';
  // All-punctuation / all-whitespace slices (e.g. a row of "……", "——" or a
  // link made only of symbols) would match anywhere on a long page, so they
  // degrade to a plain URL instead of highlighting the wrong paragraph.
  if (!/[\p{L}\p{N}]/u.test(runes.slice(0, 24).join(''))) return '';
  return runes.slice(0, 24).join('');
}

/* cleanUrl already drops any existing fragment; the snippet is native page
   text (punctuation kept when no clean clause exists) encoded for Chromium. */
function buildTextFragmentUrl(rawUrl, quote) {
  const clean = cleanZhihuUrl(rawUrl) || cleanExternalUrl(rawUrl);
  if (!clean) return null;
  const snippet = textFragmentSnippet(quote);
  if (!snippet) return clean;
  const url = new URL(clean);
  url.hash = '';
  // The scroll-to-text-fragment standard requires every directive value to be
  // percent-encoded, including the URL-safe dash, because Chromium splits the
  // directive on commas and hyphens. encodeURIComponent already escapes
  // commas/&/= but leaves `-` and `!'()*~` bare, so escape them too: a snippet
  // that kept native punctuation must never be re-parsed as a delimiter.
  let encoded = '';
  try {
    encoded = encodeURIComponent(snippet).replace(
      /[!'()*~,-]/g,
      (ch) => `%${ch.charCodeAt(0).toString(16).toUpperCase()}`,
    );
  } catch {
    // A malformed string (lone surrogate from a bad payload) cannot be
    // URL-encoded: degrade to the plain original URL instead of throwing inside
    // the sidecar click handler.
    return clean;
  }
  return url.href + '#:~:text=' + encoded;
}

function sidecarFeatures() {
  const screenObj = window.screen || {};
  const availWidth = window.screen.availWidth || 1440;
  const availHeight = window.screen.availHeight || 900;
  const availLeft = Number.isFinite(screenObj.availLeft) ? screenObj.availLeft : 0;
  const availTop = Number.isFinite(screenObj.availTop) ? screenObj.availTop : 0;
  const width = Math.min(780, Math.max(420, Math.round(availWidth * 0.42)));
  const height = Math.min(1000, Math.max(520, Math.round(availHeight * 0.86)));
  // Prefer the right half of the available screen, without covering this window.
  const windowX = Number.isFinite(window.screenX) ? window.screenX : 0;
  const outerWidth = window.outerWidth || Math.round(window.innerWidth) || availWidth;
  const rightHalf = availLeft + Math.round(availWidth * 0.5);
  let left = Math.max(rightHalf, Math.round(windowX + outerWidth + 12));
  if (left + width > availLeft + availWidth) left = Math.max(availLeft, availLeft + availWidth - width);
  let top = Math.round(availTop + Math.max(0, (availHeight - height) / 2));
  if (top + height > availTop + availHeight) top = Math.max(availTop, availTop + availHeight - height);
  return `popup=yes,width=${width},height=${height},left=${left},top=${top},resizable=yes,scrollbars=yes`;
}

function openSidecarFor(card) {
  if (!card) return;
  const zhihu = Boolean(cleanZhihuUrl(card.url));
  const clean = buildTextFragmentUrl(card.url, card.quote);
  if (!clean) {
    showToast('这条原话没有可打开的有效 https 原文链接。');
    return;
  }
  const name = zhihu ? SIDECAR_NAME : SOURCE_SIDECAR_NAME;
  let opened = null;
  try {
    opened = window.open(clean, name, sidecarFeatures());
  } catch {
    opened = null;
  }
  if (!opened) {
    showToast('浏览器拦截了附属窗口，请允许本站弹出窗口后重试。');
    announce('附属窗口被浏览器拦截。');
    return;
  }
  try {
    opened.focus();
  } catch {
    /* cross-origin focus is still allowed, but guard older engines */
  }
  const message = zhihu
    ? '已在右侧命名窗口打开知乎原页，并定位到这句原话。'
    : '已在命名附属窗口打开原文，并定位到这句原话。';
  showToast(message);
  announce(message);
}

function bindReaderEvents() {
  dom.readerClose.addEventListener('click', () => closeReader());
  dom.readerPrev.addEventListener('click', () => stepReader(-1));
  dom.readerNext.addEventListener('click', () => stepReader(1));
  dom.readerSidecarOpen.addEventListener('click', () => {
    const card = currentReaderCard();
    if (card) openSidecarFor(card);
  });
  dom.directToggle.addEventListener('change', () => {
    state.directSidecar = dom.directToggle.checked;
    try {
      localStorage.setItem(STORAGE.direct, state.directSidecar ? '1' : '0');
    } catch {
      /* ignore */
    }
    showToast(state.directSidecar ? '已开启：点原帖会同时联动右侧真窗口。' : '已关闭：点原帖只打开右侧阅读。');
  });
  dom.sheetBackdrop.addEventListener('click', () => closeReader());

  const skipLink = document.querySelector('.skip-link');
  if (skipLink) {
    skipLink.addEventListener('click', (event) => {
      event.preventDefault();
      dom.main.focus({ preventScroll: true });
      dom.main.scrollIntoView({ block: 'start' });
    });
  }

  dom.divider.addEventListener('pointerdown', (event) => {
    if (event.button !== 0) return;
    const main = dom.workbench.querySelector('.main-col');
    if (!main) return;
    state.split.dragging = {
      pointerId: event.pointerId,
      startX: event.clientX,
      startLeft: main.getBoundingClientRect().width,
    };
    try {
      dom.divider.setPointerCapture(event.pointerId);
    } catch {
      /* ignore */
    }
    document.body.classList.add('is-resizing');
    event.preventDefault();
  });
  const endDrag = (event) => {
    if (!state.split.dragging) return;
    if (event && state.split.dragging.pointerId !== event.pointerId) return;
    state.split.dragging = null;
    document.body.classList.remove('is-resizing');
    try {
      if (dom.divider.hasPointerCapture(event.pointerId)) dom.divider.releasePointerCapture(event.pointerId);
    } catch {
      /* ignore */
    }
    const main = dom.workbench.querySelector('.main-col');
    if (main) {
      state.split.ratio = clamp(main.getBoundingClientRect().width / window.innerWidth, 0.3, 0.62);
      saveStoredRatio(state.split.ratio);
    }
  };
  dom.divider.addEventListener('pointermove', (event) => {
    if (!state.split.dragging) return;
    const bounds = splitBounds();
    const next = clamp(
      state.split.dragging.startLeft + (event.clientX - state.split.dragging.startX),
      bounds.min,
      bounds.max,
    );
    setSplitWidth(next);
    const main = dom.workbench.querySelector('.main-col');
    if (main) state.split.ratio = clamp(main.getBoundingClientRect().width / window.innerWidth, 0.3, 0.62);
    event.preventDefault();
  });
  dom.divider.addEventListener('pointerup', endDrag);
  dom.divider.addEventListener('pointercancel', endDrag);
  dom.divider.addEventListener('keydown', (event) => {
    if (!state.reader.open) return;
    const step = event.shiftKey ? 48 : 16;
    if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
      event.preventDefault();
      const main = dom.workbench.querySelector('.main-col');
      const current = main ? main.getBoundingClientRect().width : splitWidthForRatio();
      const bounds = splitBounds();
      setSplitWidth(clamp(current + (event.key === 'ArrowRight' ? step : -step), bounds.min, bounds.max));
      const updated = dom.workbench.querySelector('.main-col');
      if (updated) state.split.ratio = clamp(updated.getBoundingClientRect().width / window.innerWidth, 0.3, 0.62);
      saveStoredRatio(state.split.ratio);
    } else if (event.key === 'Home') {
      event.preventDefault();
      state.split.ratio = 0.44;
      setSplitWidth(splitWidthForRatio());
      saveStoredRatio(state.split.ratio);
    }
  });

  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape') {
      if (document.querySelector('dialog[open]')) return;
      if (state.reader.open) {
        event.preventDefault();
        closeReader();
      }
      return;
    }
    if (event.key !== 'Tab' || !state.reader.open || isSplitAvailable()) return;
    const focusables = Array.from(
      dom.reader.querySelectorAll(
        'button:not([disabled]), a[href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
      ),
    ).filter((element) => element.offsetParent !== null || element === document.activeElement);
    if (!focusables.length) return;
    const first = focusables[0];
    const last = focusables[focusables.length - 1];
    if (event.shiftKey && document.activeElement === first) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && document.activeElement === last) {
      event.preventDefault();
      first.focus();
    }
  });

  let resizeTimer = null;
  window.addEventListener('resize', () => {
    if (resizeTimer) clearTimeout(resizeTimer);
    resizeTimer = setTimeout(() => {
      if (state.reader.open) {
        if (isSplitAvailable()) {
          setSplitWidth(splitWidthForRatio());
          if (state.reader.mode !== 'split') {
            applyReaderPresentation();
          }
        } else if (state.reader.mode !== 'sheet') {
          applyReaderPresentation();
          requestAnimationFrame(() => dom.readerClose.focus());
        }
      }
    }, 120);
  });
}

/* ---------------------------------------------------------------------------
   Future self chat
   --------------------------------------------------------------------------- */

function streamingChatBranch(decision) {
  const branches = (decision && decision.chat && decision.chat.branches) || {};
  for (const [key, value] of Object.entries(branches)) {
    if (!value || !Array.isArray(value.messages)) continue;
    const last = value.messages[value.messages.length - 1];
    if (last && last.role === 'assistant' && last.status === 'streaming') return { key, branch: value, last };
  }
  return null;
}

function abortChat(reason) {
  const controller = state.chatAbort;
  if (!controller) return;
  state.chatSeq += 1;
  state.chatAbort = null;
  const decisionId = state.chatDecisionId;
  state.chatDecisionId = null;
  const decision = getDecision(decisionId);
  if (decision) {
    const streaming = streamingChatBranch(decision);
    if (streaming) {
      streaming.last.status = streaming.last.content ? 'partial' : 'error';
      if (reason === 'route') streaming.last.error = '离开页面后，这轮回复中断了。';
    }
    decision.chat.busy = false;
    saveDecisions();
  }
  controller.abort();
  if (state.futureUI && stillOn('future', state.futureUI.decisionId)) {
    const current = getDecision(state.futureUI.decisionId);
    if (current) renderFutureUI(current, state.futureUI.refs);
  }
}

function buildFutureView(decisionId) {
  const decision = getDecision(decisionId);
  if (!decision) return buildMissingDecisionView('这份对话没有找到', '回到首页重新反搜，再和未来的自己聊。');

  const chat = decision.chat;
  if (chat.busy && !state.chatAbort) {
    const streaming = streamingChatBranch(decision);
    if (streaming) {
      streaming.last.status = streaming.last.content ? 'partial' : 'error';
      streaming.last.error = '页面刷新后连接中断了。';
    }
    chat.busy = false;
    saveDecisions();
  }

  const defs = chatBranchDefs(decision);
  const active = activeChatBranch(decision);
  chatBranchState(decision, active);

  const roundMeter = h('div', { class: 'round-meter', id: 'round-indicator' });
  const copyChatButton = h('button', { class: 'btn btn-quiet btn-small', type: 'button' }, '复制对话');
  copyChatButton.addEventListener('click', () => {
    const chunks = [];
    for (const def of defs) {
      const branch = chatBranchState(decision, def);
      const messages = branch.messages.filter((message) => message.content);
      if (!messages.length) continue;
      const lines = messages.map((message) => `${message.role === 'user' ? '你' : '未来的你'}：${message.content}`);
      chunks.push(`${def.label}\n${lines.join('\n\n')}`);
    }
    copyText(chunks.join('\n\n\n') || '还没有可复制的对话。', '对话已复制。');
  });

  const head = h(
    'div',
    { class: 'view-head future-head' },
    h(
      'div',
      {},
      h('h1', { class: 'view-title', id: 'view-title', tabindex: '-1' }, '和未来的自己聊聊'),
      h('p', { class: 'view-sub' }, '不是固定三问，也不是劝退客服。你纠正过的坑，它会记住并划掉。'),
    ),
    h('div', { class: 'round-meter' }, roundMeter, copyChatButton),
  );

  const context = h(
    'div',
    { class: 'chat-context' },
    h('span', { class: 'serif' }, shortText(decision.text, 100)),
    h(
      'span',
      { style: { marginLeft: '8px' } },
      h('button', { class: 'btn btn-ghost btn-small', type: 'button', on: { click: () => go(`/search/${truncateHashId(decision.id)}`) } }, '查看原话'),
    ),
  );

  const tabs = h('div', { class: 'branch-tabs', id: 'branch-tabs', role: 'group', 'aria-label': '后悔分支' });
  for (const def of defs) {
    tabs.append(
      h(
        'button',
        {
          class: 'branch-tab',
          type: 'button',
          dataset: { branch: def.wire },
          'aria-pressed': String(def.wire === active.wire),
          on: { click: () => selectChatBranch(decision, def.wire) },
        },
        def.label,
      ),
    );
  }

  const log = h('div', { class: 'chat-log', id: 'chat-log', 'aria-label': '未来自我对话' });
  const chatInput = h('textarea', {
    id: 'chat-input',
    rows: 1,
    maxlength: 500,
    placeholder: '说说你的真实想法…',
    'aria-label': '给未来的自己发消息',
  });
  const sendButton = h('button', { class: 'send-btn', type: 'submit', id: 'chat-send', 'aria-label': '发送' }, '↑');
  const chatForm = h(
    'form',
    { class: 'chat-form', id: 'chat-form' },
    chatInput,
    sendButton,
  );
  const composerNote = h('div', { class: 'chat-composer-note', id: 'chat-composer-note' });
  const composer = h('div', { class: 'chat-composer' }, chatForm, composerNote);
  const shell = h('div', { class: 'chat-shell' }, tabs, context, log, composer);
  const cta = h('div', { id: 'future-cta' });
  const warning = h('div', { id: 'future-warning' });
  const view = h('div', { class: 'view future-view' }, buildBackLink('回到反搜结果', `/search/${truncateHashId(decision.id)}`), head, warning, shell, cta);

  chatInput.addEventListener('input', () => autoGrowTextarea(chatInput, 120));
  chatInput.addEventListener('keydown', (event) => {
    if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) {
      event.preventDefault();
      chatForm.requestSubmit();
    }
  });
  chatForm.addEventListener('submit', (event) => {
    event.preventDefault();
    const text = chatInput.value.trim();
    if (!text) return;
    if (chatInput.disabled) return;
    chatInput.value = '';
    autoGrowTextarea(chatInput, 120);
    sendFutureMessage(decision, text);
  });

  const refs = { log, tabs, chatInput, sendButton, chatForm, composerNote, cta, roundMeter, warning, copyChatButton };
  state.futureUI = { decisionId, refs };
  renderFutureUI(decision, refs);
  return view;
}

function selectChatBranch(decision, wire) {
  const defs = chatBranchDefs(decision);
  const def = resolveChatBranch(defs, wire);
  if (!decision || !def) return;
  decision.chat.activeBranch = def.wire;
  chatBranchState(decision, def);
  saveDecisions();
  if (state.futureUI && state.futureUI.decisionId === decision.id) {
    renderFutureUI(decision, state.futureUI.refs);
  }
}

function renderFutureUI(decision, refs) {
  const chat = decision.chat;
  const cards = decision.search.cards || [];
  const def = activeChatBranch(decision);
  const branch = chatBranchState(decision, def);
  const round = Number(branch.round) || 0;
  const complete = round >= MAX_ROUNDS;
  const canChat = cards.length > 0;
  const busy = Boolean(chat.busy);

  if (refs.tabs) {
    for (const tab of refs.tabs.querySelectorAll('[data-branch]')) {
      const isActive = optionKey(tab.dataset.branch) === optionKey(def.wire);
      tab.classList.toggle('is-active', isActive);
      tab.setAttribute('aria-pressed', String(isActive));
    }
  }

  refs.roundMeter.replaceChildren();
  refs.roundMeter.append(
    h('span', { class: 'round-label' }, complete ? `${round} 轮 · 已到上限` : `第 ${round + 1} 轮 · 最多 ${MAX_ROUNDS} 轮`),
    h('span', { class: 'mono round-hint' }, '随时可以停下来建档'),
  );

  refs.warning.replaceChildren();
  if (!canChat) {
    refs.warning.append(
      h(
        'div',
        { class: 'error-state', role: 'alert' },
        h('p', { class: 'error-title' }, '还没有可引用的原话'),
        h('p', { class: 'error-copy' }, '先完成一次反搜，未来的自己才能围绕真实原话追问。'),
        h(
          'div',
          { class: 'error-actions' },
          h('button', { class: 'btn btn-primary btn-small', type: 'button', on: { click: () => go(`/search/${truncateHashId(decision.id)}`) } }, '去完成反搜'),
        ),
      ),
    );
  }

  refs.log.replaceChildren();
  if (!branch.messages.length) {
    refs.log.append(
      h(
        'div',
        { class: 'chat-intro' },
        h('p', { class: 'serif' }, chatGuideText(decision, def)),
        h('p', { style: { marginTop: '3px' } }, '别急着说服自己。说真实的那一句，后面的追问才有用。'),
      ),
    );
  }
  branch.messages.forEach((message, index) => {
    refs.log.append(buildChatMessage(decision, message, index, def));
  });

  const inputDisabled = busy || complete || !canChat;
  refs.chatInput.disabled = inputDisabled;
  refs.sendButton.disabled = inputDisabled;
  refs.chatInput.placeholder = complete ? `已到 ${MAX_ROUNDS} 轮上限` : busy ? '正在回复…' : !canChat ? '先完成反搜' : '说真实想法，或者直接反驳它…';
  refs.composerNote.replaceChildren();
  if (complete) {
    refs.composerNote.append(h('span', {}, `已聊 ${round} 轮，到上限了。`), h('span', { class: 'mono' }, `${cards.length} 条原话引用可用`));
  } else if (busy) {
    refs.composerNote.append(h('span', { class: 'loading-row', style: { padding: '0' } }, h('span', { class: 'spinner' }), '正在按原话回复…'));
  } else {
    refs.composerNote.append(
      h('span', {}, `第 ${round + 1} 轮 · 最多 ${MAX_ROUNDS} 轮，不强制问句。`),
      h('span', { class: 'mono' }, 'Enter 发送 · Shift + Enter 换行'),
    );
  }

  refs.cta.replaceChildren();
  if (!decision.outcome && cards.length) {
    refs.cta.append(
      h(
        'div',
        { class: 'outcome-panel outcome-panel-sticky' },
        h('p', { class: 'outcome-panel-title' }, complete ? '聊完了，劝退还是决定冲？' : '随时可以收口：劝退自己，还是决定冲？'),
        h('p', { class: 'outcome-panel-copy' }, '记录不是评判，只是给下一次犹豫留一份记录；查看档案与反馈都不消耗额度。'),
        buildOutcomeActions(decision),
      ),
    );
  } else if (decision.outcome) {
    refs.cta.append(
      h(
        'div',
        { class: 'outcome-panel' },
        h('p', { class: 'outcome-panel-title' }, decision.outcome === 'dissuaded' ? '已记录：这次不买了' : '已记录：还是决定买'),
        h('p', { class: 'outcome-panel-copy' }, '可以去档案补充真实反馈，或看看别人的公开后悔样本。'),
        h(
          'div',
          { class: 'outcome-actions' },
          h('button', { class: 'btn btn-primary', type: 'button', on: { click: () => go(`/archive/${truncateHashId(decision.id)}`) } }, '打开档案'),
          h('button', { class: 'btn btn-quiet', type: 'button', on: { click: () => go('/community') } }, '公开后悔档案'),
        ),
      ),
    );
  }

  if (!cards.length) {
    refs.chatInput.disabled = true;
    refs.sendButton.disabled = true;
  }
}

function buildChatMessage(decision, message, index, def) {
  if (message.role === 'user') {
    return h(
      'div',
      { class: 'chat-msg is-user', dataset: { messageIndex: String(index) } },
      h('p', { class: 'chat-user-bubble' }, message.content || ''),
    );
  }
  const body = h('div', { class: 'assistant-body' });
  renderRichText(body, message.content || '', decision, branchCitationResolver(decision, def));
  if (message.status === 'streaming') {
    if (!message.content) {
      body.append(h('span', { class: 'typing-dots', 'aria-label': '正在回复' }, h('span'), h('span'), h('span')));
    } else {
      body.append(h('span', { class: 'typing-caret', 'aria-hidden': 'true' }));
    }
  }
  const row = h(
    'div',
    { class: 'chat-msg', dataset: { messageIndex: String(index) } },
    h('span', { class: 'assistant-avatar', 'aria-hidden': 'true' }, '未'),
    h(
      'div',
      { style: { minWidth: '0', flex: '1' } },
      body,
      message.status === 'done'
        ? h(
            'div',
            { class: 'assistant-meta' },
            h('span', {}, `第 ${message.round || ''} 轮`),
            message.citations && message.citations.length
              ? h('span', {}, '引用 ' + message.citations.length + ' 条原话')
              : h('span', {}, '本轮没有引用'),
          )
        : null,
      message.status === 'error' || message.status === 'partial'
        ? h(
            'div',
            { class: 'chat-inline-error' },
            h('span', {}, message.error || (message.status === 'partial' ? '回复中断，已保留部分文字。' : '这一轮没有回复成功。')),
            h(
              'button',
              {
                class: 'btn btn-quiet',
                type: 'button',
                on: {
                  click: () => retryChatMessage(decision, index),
                },
              },
              '重试本轮',
            ),
          )
        : null,
    ),
  );
  return row;
}

function retryChatMessage(decision, messageIndex) {
  const def = activeChatBranch(decision);
  const branch = chatBranchState(decision, def);
  const assistant = branch.messages[messageIndex];
  if (!assistant || assistant.role !== 'assistant') return;
  const user = branch.messages[messageIndex - 1];
  if (!user || user.role !== 'user') {
    showToast('这一轮缺少你的原话，无法重试。');
    return;
  }
  const text = user.content;
  branch.messages.splice(messageIndex - 1, 2);
  branch.round = Math.max(0, (Number(assistant.round) || branch.round) - 1);
  decision.chat.busy = false;
  decision.chat.complete = false;
  saveDecisions();
  sendFutureMessage(decision, text);
}

async function sendFutureMessage(decision, text) {
  if (!decision || !text || !text.trim()) return;
  const chat = decision.chat;
  if (chat.busy) return;
  const def = activeChatBranch(decision);
  const branch = chatBranchState(decision, def);
  const round = Number(branch.round) + 1;
  if (round > MAX_ROUNDS) return;
  const cards = decision.search.cards || [];
  if (!cards.length) {
    showToast('还没有可引用的原话，先完成反搜。');
    return;
  }
  const message = text.trim();
  if (!state.futureUI || state.futureUI.decisionId !== decision.id) return;

  const userMessage = { role: 'user', content: message, round, branch: def.wire };
  const assistant = { role: 'assistant', content: '', round, branch: def.wire, status: 'streaming', citations: [] };
  const history = branch.messages
    .filter((item) => item.content)
    .map((item) => ({ role: item.role, content: item.content }));
  branch.messages.push(userMessage, assistant);
  branch.round = round;
  chat.busy = true;
  chat.complete = false;
  chat.error = null;
  saveDecisions();
  const refs = state.futureUI.refs;
  renderFutureUI(decision, refs);
  refs.chatInput.focus();

  const seq = ++state.chatSeq;
  const controller = new AbortController();
  state.chatAbort = controller;
  state.chatDecisionId = decision.id;
  const isActiveBranch = () => optionKey(chat.activeBranch) === optionKey(def.wire);

  try {
    await streamSSE(
      `/decisions/${truncateHashId(decision.id)}/simulate`,
      { message, round, history, branch: def.wire },
      (event, data) => {
        if (seq !== state.chatSeq) return;
        if (event === 'meta') {
          updateQuotaFromPayload(data);
        } else if (event === 'token') {
          const token =
            typeof data === 'string'
              ? data
              : data && typeof data === 'object'
                ? textValue(data.token || data.text || data.content, '')
                : '';
          if (!token) return;
          assistant.content += token;
          if (!isActiveBranch()) return;
          const messageRow = refs.log.querySelector(`[data-message-index="${branch.messages.length - 1}"] .assistant-body`);
          if (messageRow) {
            renderRichText(messageRow, assistant.content, decision, branchCitationResolver(decision, def));
            messageRow.append(h('span', { class: 'typing-caret', 'aria-hidden': 'true' }));
          }
        } else if (event === 'done') {
          if (data && typeof data === 'object' && typeof data.reply === 'string' && data.reply.trim()) {
            assistant.content = data.reply;
          }
          assistant.status = 'done';
          assistant.citations =
            data && Array.isArray(data.citations)
              ? data.citations
              : Array.isArray(data && data.citations_done)
                ? data.citations_done
                : citationNumbers(assistant.content);
          // v0.5: backend suggestions are accepted by the contract but never
          // rendered as chips; the conversation keeps its own momentum.
          // Per-branch round: never let another branch's counter advance this
          // one. The client's round is the branch-local round from the contract.
          branch.round = round;
          chat.complete = false;
          chat.busy = false;
          updateQuotaFromPayload(data);
          saveDecisions();
          renderFutureUI(decision, refs);
          announce(`第 ${branch.round} 轮回复完成。`);
          refreshQuota();
        } else if (event === 'error') {
          assistant.status = 'error';
          assistant.error = data && data.message ? data.message : '这一轮没有回复成功。';
          chat.busy = false;
          saveDecisions();
          renderFutureUI(decision, refs);
        }
      },
      { signal: controller.signal },
    );
    if (seq === state.chatSeq && assistant.status === 'streaming') {
      assistant.status = assistant.content ? 'partial' : 'error';
      assistant.error = '连接提前结束。';
      chat.busy = false;
      saveDecisions();
      renderFutureUI(decision, refs);
    }
  } catch (error) {
    if (seq !== state.chatSeq) return;
    if (error.name === 'AbortError') {
      if (assistant.status === 'streaming') {
        assistant.status = assistant.content ? 'partial' : 'error';
        assistant.error = '这轮回复被中断了。';
      }
    } else {
      assistant.status = assistant.content ? 'partial' : 'error';
      assistant.error = errorMessage(error);
    }
    chat.busy = false;
    saveDecisions();
    renderFutureUI(decision, refs);
  } finally {
    if (state.chatAbort === controller) {
      state.chatAbort = null;
      state.chatDecisionId = null;
    }
  }
}

/* ---------------------------------------------------------------------------
   Outcome
   --------------------------------------------------------------------------- */

function buildOutcomeActions(decision) {
  return h(
    'div',
    { class: 'outcome-actions' },
    h(
      'button',
      {
        class: 'btn btn-primary',
        type: 'button',
        id: 'outcome-dissuaded',
        dataset: { outcome: 'dissuaded' },
        on: { click: (event) => recordOutcome(decision, 'dissuaded', event.currentTarget) },
      },
      '我决定不买了',
    ),
    h(
      'button',
      {
        class: 'btn btn-quiet',
        type: 'button',
        id: 'outcome-committed',
        dataset: { outcome: 'committed' },
        on: { click: (event) => recordOutcome(decision, 'committed', event.currentTarget) },
      },
      '我还是决定买',
    ),
  );
}

async function recordOutcome(decision, outcome, triggerButton) {
  if (!decision || !outcome) return;
  const buttons = Array.from(document.querySelectorAll('[data-outcome]'));
  buttons.forEach((button) => {
    button.disabled = true;
  });
  const original = triggerButton ? triggerButton.textContent : '';
  if (triggerButton) triggerButton.textContent = '正在记录…';
  try {
    const data = await requestJSON(`/decisions/${truncateHashId(decision.id)}/outcome`, {
      method: 'POST',
      body: { outcome, saved_cost_cny: 0 },
    });
    decision.outcome = outcome;
    applyArchivePayload(decision, data);
    saveDecisions();
    showToast(outcome === 'dissuaded' ? '已记录：这次不买了。' : '已记录：还是决定买。');
    if (stillOn('archive-detail', decision.id)) renderRoute({ focus: false });
    else go(`/archive/${truncateHashId(decision.id)}`);
  } catch (error) {
    showToast(errorMessage(error));
    buttons.forEach((button) => {
      button.disabled = false;
    });
    if (triggerButton) triggerButton.textContent = original;
  }
}

/* ---------------------------------------------------------------------------
   Archive
   --------------------------------------------------------------------------- */

function buildArchiveListView(ticket) {
  const view = h('div', { class: 'view' });
  const listSlot = h('div', { id: 'archive-list-slot' });
  view.append(
    h(
      'div',
      { class: 'view-head' },
      h('h1', { class: 'view-title', id: 'view-title', tabindex: '-1' }, '我的决定档案'),
      h('p', { class: 'view-sub' }, '记录做过的决定和真实反馈。查看档案不消耗额度；未登录时按本机匿名身份保存。'),
    ),
    h(
      'div',
      { class: 'archive-toolbar' },
      h('span', { class: 'results-count mono', id: 'archive-count' }, '载入中'),
      h(
        'div',
        { class: 'toolbar-actions' },
        h('button', { class: 'btn btn-quiet btn-small', type: 'button', on: { click: () => go('/home') } }, '新反搜'),
        h(
          'button',
          { class: 'btn btn-quiet btn-small', type: 'button', id: 'archive-refresh', on: { click: () => loadArchiveList(ticket, listSlot) } },
          '刷新',
        ),
      ),
    ),
    listSlot,
  );
  loadArchiveList(ticket, listSlot);
  return view;
}

async function loadArchiveList(ticket, slot) {
  if (!slot) return;
  slot.replaceChildren();
  slot.append(
    h(
      'div',
      { class: 'archive-list', 'aria-hidden': 'true' },
      ...Array.from({ length: 2 }, () =>
        h(
          'div',
          { class: 'archive-card' },
          h('div', { class: 'skeleton', style: { flex: '1', height: '16px' } }),
          h('div', { class: 'skeleton', style: { width: '72px', height: '20px' } }),
        ),
      ),
    ),
    h('div', { class: 'loading-row' }, h('span', { class: 'spinner' }), '正在取你的档案…'),
  );
  const controller = new AbortController();
  state.viewAbort = controller;
  try {
    const data = await requestJSON('/decisions?limit=20', { signal: controller.signal });
    if (ticket !== viewTicket() || !stillOn('archive')) return;
    const itemsRaw = Array.isArray(data) ? data : data && (data.items || data.decisions) ? data.items || data.decisions : [];
    const items = itemsRaw.map(normalizeArchiveItem).filter(Boolean);
    const countEl = document.getElementById('archive-count');
    if (countEl) countEl.textContent = `${items.length} 份档案`;
    slot.replaceChildren();
    if (!items.length) {
      slot.append(
        h(
          'div',
          { class: 'empty-state' },
          h('p', { class: 'empty-title' }, '还没有档案'),
          h('p', { class: 'empty-copy' }, '先反搜一个决定，和未来的自己聊明白后记下结果，它就会出现在这里。'),
          h(
            'div',
            { class: 'empty-actions' },
            h('button', { class: 'btn btn-primary', type: 'button', on: { click: () => go('/home') } }, '去反搜'),
            h('button', { class: 'btn btn-quiet', type: 'button', on: { click: () => go('/community') } }, '看看别人的后悔档案'),
          ),
        ),
      );
      return;
    }
    const list = h('div', { class: 'archive-list' });
    for (const item of items) {
      list.append(
        h(
          'button',
          {
            class: 'archive-card',
            type: 'button',
            on: { click: () => go(`/archive/${truncateHashId(item.id)}`) },
          },
          h(
            'span',
            { class: 'archive-main' },
            h('span', { class: 'archive-title' }, shortText(item.text, 92)),
            h(
              'span',
              { class: 'archive-meta' },
              item.createdAt ? h('span', { class: 'mono' }, formatDate(item.createdAt)) : null,
              item.status ? h('span', { class: 'pill' }, archiveStatusLabel(item.status)) : null,
              item.evidenceCount !== null ? h('span', { class: 'mono' }, `${item.evidenceCount} 条原话`) : null,
              item.outcome ? outcomePill(item.outcome) : h('span', { class: 'pill' }, '未记录结果'),
            ),
          ),
          h('span', { class: 'archive-arrow', 'aria-hidden': 'true' }, '→'),
        ),
      );
    }
    slot.append(list);
  } catch (error) {
    if (error.name === 'AbortError' || ticket !== viewTicket() || !stillOn('archive')) return;
    slot.replaceChildren(
      h(
        'div',
        { class: 'error-state', role: 'alert' },
        h('p', { class: 'error-title' }, '档案没有加载出来'),
        h('p', { class: 'error-copy' }, errorMessage(error)),
        h(
          'div',
          { class: 'error-actions' },
          h(
            'button',
            { class: 'btn btn-primary btn-small', type: 'button', on: { click: () => loadArchiveList(ticket, slot) } },
            '重新加载',
          ),
          h('button', { class: 'btn btn-quiet btn-small', type: 'button', on: { click: () => go('/home') } }, '回首页'),
        ),
      ),
    );
  } finally {
    if (state.viewAbort === controller) state.viewAbort = null;
  }
}

function archiveStatusLabel(status) {
  const map = { clarifying: '准备中', searching: '反搜中', done: '已完成', archived: '已归档', failed: '失败' };
  return map[status] || status || '记录';
}

function outcomePill(outcome) {
  if (!outcome) return h('span', { class: 'pill' }, '未记录');
  return h(
    'span',
    { class: `outcome-badge ${outcome === 'dissuaded' ? 'is-dissuaded' : 'is-committed'}` },
    outcome === 'dissuaded' ? '决定不买' : '决定买',
  );
}

function buildArchiveDetailView(id, ticket) {
  let decision = getDecision(id);
  if (!decision && state.archiveError[id]) {
    return buildArchiveErrorView(id, state.archiveError[id]);
  }
  if (!decision && !state.archiveFetched.has(id)) {
    state.archiveFetched.add(id);
    fetchArchiveDetail(id, ticket);
  } else if (decision && !state.archiveFetched.has(id) && !(decision.search.cards || []).length) {
    state.archiveFetched.add(id);
    fetchArchiveDetail(id, ticket);
  }

  if (!decision) {
    const view = h('div', { class: 'view' });
    view.append(
      h('div', { class: 'view-head' }, h('h1', { class: 'view-title', id: 'view-title', tabindex: '-1' }, '决定档案')),
      h('div', { class: 'loading-row' }, h('span', { class: 'spinner' }), '正在取档案…'),
      h(
        'div',
        { class: 'empty-state', style: { marginTop: '16px' } },
        h('p', { class: 'empty-title' }, '档案还在路上'),
        h('p', { class: 'empty-copy' }, '如果长时间没有出现，可以回到档案列表再试。'),
        h('div', { class: 'empty-actions' }, h('button', { class: 'btn btn-quiet', type: 'button', on: { click: () => go('/archive') } }, '回档案列表')),
      ),
    );
    return view;
  }

  decision = ensureDecisionShape(decision);
  return buildArchiveDetailContent(decision);
}

function ensureDecisionShape(decision) {
  return upsertDecision(decision);
}

function buildArchiveErrorView(id, message) {
  const view = h('div', { class: 'view' });
  view.append(
    h('div', { class: 'view-head' }, h('h1', { class: 'view-title', id: 'view-title', tabindex: '-1' }, '决定档案')),
    h(
      'div',
      { class: 'error-state', role: 'alert' },
      h('p', { class: 'error-title' }, '这份档案没有加载出来'),
      h('p', { class: 'error-copy' }, message || '请稍后再试。'),
      h(
        'div',
        { class: 'error-actions' },
        h(
          'button',
          {
            class: 'btn btn-primary btn-small',
            type: 'button',
            on: {
              click: () => {
                delete state.archiveError[id];
                state.archiveFetched.delete(id);
                renderRoute({ focus: false });
              },
            },
          },
          '重新加载',
        ),
        h('button', { class: 'btn btn-quiet btn-small', type: 'button', on: { click: () => go('/archive') } }, '回档案列表'),
      ),
    ),
  );
  return view;
}

function buildArchiveDetailContent(decision) {
  const view = h('div', { class: 'view' });
  const cards = decision.search.cards || [];
  const points = decision.search.regret || [];
  view.append(
    buildBackLink('回我的档案', '/archive'),
    h(
      'div',
      { class: 'view-head with-back' },
      h('h1', { class: 'view-title', id: 'view-title', tabindex: '-1' }, '决定档案'),
      h(
        'div',
        { class: 'quote-meta' },
        h('span', { class: 'mono' }, formatDate(decision.createdAt)),
        decision.outcome ? outcomePill(decision.outcome) : h('span', { class: 'pill' }, '还没记录结果'),
        h('span', { class: 'pill' }, `${cards.length} 条原话`),
      ),
    ),
    h(
      'div',
      { class: 'decision-quote' },
      textValue(decision.text, '未命名决定'),
      h(
        'div',
        { class: 'quote-meta' },
        h('span', { class: 'pill' }, decision.source === 'zhihu' ? '知乎问题' : decision.source === 'hot' ? '热门话题' : '手动输入'),
        decision.outcome
          ? h('span', {}, decision.outcome === 'dissuaded' ? '你记录了：决定不买' : '你记录了：还是决定买')
          : h('span', {}, '还没有记录最后的选择'),
      ),
    ),
  );

  if (!decision.outcome) {
    view.append(
      h(
        'div',
        { class: 'outcome-panel' },
        h('p', { class: 'outcome-panel-title' }, '这个决定最后怎么了？'),
        h('p', { class: 'outcome-panel-copy' }, '记录结果只用于整理你的档案，不消耗额度，也不影响别人。'),
        buildOutcomeActions(decision),
      ),
    );
  }

  if (points.length) {
    const section = h('section', { class: 'archive-section' });
    section.append(h('h2', { class: 'archive-section-title' }, '后悔点'));
    const panel = h('div', { class: 'regret-panel' });
    for (const point of points) {
      panel.append(buildRegretPoint(decision, point));
    }
    section.append(panel);
    view.append(section);
  }

  if (cards.length) {
    const section = h('section', { class: 'archive-section' });
    section.append(h('h2', { class: 'archive-section-title' }, '原话'));
    const panel = h('div', { class: 'summary-panel' });
    const list = h('ol', { class: 'archive-evidence' });
    for (const card of cards.slice(0, MAX_EVIDENCE)) {
      list.append(
        h(
          'li',
          { dataset: { cardN: String(card.n) } },
          h('span', { class: 'n-badge' }, `[${card.n}]`),
          h(
            'span',
            { class: 'archive-evidence-body' },
            h(
              'button',
              {
                class: 'btn btn-ghost btn-small archive-evidence-title',
                type: 'button',
                on: { click: () => openEvidence(decision.id, card.n) },
              },
              displayEvidenceTitle(card),
            ),
            h(
              'span',
              { class: 'card-meta' },
              `${sourceKindLabel(card)}${evidenceYear(card) ? ' · ' + evidenceYear(card) + ' 年' : ''}`,
            ),
            h('span', { class: 'archive-quote' }, displayQuote(card)),
          ),
        ),
      );
    }
    panel.append(list);
    section.append(panel);
    view.append(section);
  }

  const chatGroups = archiveChatGroups(decision);
  if (chatGroups.length) {
    const section = h('section', { class: 'archive-section' });
    section.append(h('h2', { class: 'archive-section-title' }, '未来自我对话'));
    for (const group of chatGroups) {
      const details = h('details', { class: 'disclosure archive-chat-group', dataset: { branch: group.key } });
      details.append(
        h('summary', {}, `${group.label} · 展开 ${group.messages.length} 条对话`),
        h(
          'div',
          { class: 'disclosure-body' },
          ...group.messages.map((message) => {
            const body = h('p', { class: 'regret-point-detail', style: { marginTop: '8px' } });
            renderRichText(body, message.content, decision, branchCitationResolver(decision, group.def));
            return h(
              'div',
              {},
              h('p', { class: 'card-meta', style: { marginTop: '8px' } }, message.role === 'user' ? '你' : '未来的你'),
              body,
            );
          }),
        ),
      );
      section.append(details);
    }
    view.append(section);
  }

  const feedbackSection = h('section', { class: 'archive-section', id: 'feedback-section' });
  feedbackSection.append(h('h2', { class: 'archive-section-title' }, '补充真实反馈'));
  if (decision.feedbackSubmitted) {
    feedbackSection.append(buildFeedbackSuccessPanel({ communityLink: true, id: 'feedback-success' }));
  } else {
    feedbackSection.append(
      h(
        'p',
        { class: 'view-sub', style: { marginBottom: '10px' } },
        '用过一段时间再回来写。真实的后悔点会进入公开档案，帮到下一个犹豫的人。',
      ),
      buildFeedbackForm({
        decision,
        standalone: false,
        onSuccess: () => {
          decision.feedbackSubmitted = true;
          saveDecisions();
          renderRoute({ focus: false });
        },
      }),
    );
  }
  view.append(feedbackSection);

  return view;
}

async function fetchArchiveDetail(id, ticket) {
  delete state.archiveError[id];
  try {
    const data = await requestJSON(`/decisions/${truncateHashId(id)}`, {});
    if (ticket !== viewTicket() || !stillOn('archive-detail', id)) return;
    if (!data || typeof data !== 'object') return;
    const decision = upsertDecision({
      id,
      text: textValue(data.decision_text || data.text || (getDecision(id) && getDecision(id).text), '未命名决定'),
      createdAt: data.created_at || (getDecision(id) && getDecision(id).createdAt) || new Date().toISOString(),
    });
    applyArchivePayload(decision, data);
    saveDecisions();
    renderRoute({ focus: false });
  } catch (error) {
    if (error.name === 'AbortError' || ticket !== viewTicket() || !stillOn('archive-detail', id)) return;
    state.archiveError[id] = errorMessage(error);
    saveDecisions();
    renderRoute({ focus: false });
  }
}

function applyArchivePayload(decision, data) {
  if (!decision || !data || typeof data !== 'object') return decision;
  const source = data.decision && typeof data.decision === 'object' ? data.decision : data;
  const result = source.result && typeof source.result === 'object' ? source.result : source;
  if (source.decision_text || source.text) decision.text = textValue(source.decision_text || source.text, decision.text);
  if (source.created_at || source.createdAt) decision.createdAt = source.created_at || source.createdAt;
  if (source.outcome === 'dissuaded' || source.outcome === 'committed') decision.outcome = source.outcome;
  if (source.feedback_submitted !== undefined) decision.feedbackSubmitted = Boolean(source.feedback_submitted);
  if (Array.isArray(result.evidence)) decision.search.cards = normalizeCards(result.evidence);
  else if (Array.isArray(source.evidence)) decision.search.cards = normalizeCards(source.evidence);
  else if (Array.isArray(source.cards)) decision.search.cards = normalizeCards(source.cards);
  else if (source.search && Array.isArray(source.search.cards)) decision.search.cards = normalizeCards(source.search.cards);
  const regret = result.regret_points || source.regret_points || source.regret || (source.search && source.search.regret);
  if (Array.isArray(regret)) decision.search.regret = normalizeRegret(regret);
  const decisionMode = textValue(result.decision_mode || source.decision_mode, '');
  const planOptions = Array.isArray(result.options) ? result.options : Array.isArray(source.options) ? source.options : null;
  if (decisionMode || planOptions) {
    decision.search.plan = {
      ...(decision.search.plan || {}),
      ...(decisionMode ? { decision_mode: decisionMode } : {}),
      ...(planOptions ? { options: planOptions } : {}),
    };
  }
  const messages =
    source.sim_messages ||
    result.sim_messages ||
    source.messages ||
    source.chat_messages ||
    (source.chat && source.chat.messages);
  if (Array.isArray(messages) && messages.length) {
    ingestArchiveChat(decision, messages);
  }
  return decision;
}

/* Archive chat is grouped by sim_messages[].branch: one disclosure per branch
   (the buy default branch, or each compare option). */
function ingestArchiveChat(decision, messages) {
  const defs = chatBranchDefs(decision);
  const branches = Object.create(null);
  const usable = messages.filter(
    (message) => message && ['user', 'assistant', 'future_self'].includes(message.role),
  );
  usable.forEach((message, index) => {
    const def = resolveChatBranch(defs, message.branch) || syntheticBranchDef(message.branch) || defs[0];
    const key = def.wire;
    if (!branches[key]) branches[key] = emptyBranch();
    branches[key].messages.push({
      role: message.role === 'future_self' ? 'assistant' : message.role,
      content: textValue(message.content),
      round: Number(message.round) || Math.ceil((index + 1) / 2),
      status: message.role === 'future_self' || message.role === 'assistant' ? 'done' : undefined,
      citations: Array.isArray(message.citations) ? message.citations : [],
      branch: key,
    });
  });
  for (const value of Object.values(branches)) {
    value.round = Math.max(value.round, value.messages.filter((message) => message.role === 'assistant').length);
  }
  decision.chat.branches = branches;
  decision.chat.activeBranch = branches[defs[0].wire] ? defs[0].wire : Object.keys(branches)[0] || defs[0].wire;
}

function archiveChatGroups(decision) {
  const defs = chatBranchDefs(decision);
  const groups = [];
  const seen = new Set();
  const branchMessages = (key) => {
    const branch = decision.chat.branches && decision.chat.branches[key];
    return branch && Array.isArray(branch.messages) ? branch.messages.filter((message) => message.content) : [];
  };
  for (const def of defs) {
    seen.add(optionKey(def.wire));
    const messages = branchMessages(def.wire);
    if (messages.length) groups.push({ key: def.wire, label: def.label, def, messages });
  }
  for (const [key, value] of Object.entries(decision.chat.branches || {})) {
    if (seen.has(optionKey(key))) continue;
    const messages = value && Array.isArray(value.messages) ? value.messages.filter((message) => message.content) : [];
    if (!messages.length) continue;
    const def = syntheticBranchDef(key);
    groups.push({ key, label: def ? def.label : BUY_BRANCH_LABEL, def: def || buyBranchDef(), messages });
  }
  return groups;
}

/* ---------------------------------------------------------------------------
   Feedback forms
   --------------------------------------------------------------------------- */

function buildFeedbackForm({ decision = null, standalone = false, onSuccess }) {
  const prefix = standalone ? 'sfb' : 'fb';
  const form = h('form', {
    class: 'feedback-form',
    id: standalone ? 'standalone-feedback-form' : 'feedback-form',
    novalidate: true,
  });
  const topicValue = decision ? shortText(decision.text, 42) : '';
  const topic = h('input', {
    class: 'text-input',
    id: `${prefix}-topic`,
    name: 'topic',
    type: 'text',
    maxlength: 80,
    placeholder: '例如：扫地机器人',
    autocomplete: 'off',
  });
  topic.value = topicValue;

  const verdict = h('select', { class: 'text-select', id: `${prefix}-verdict`, name: 'verdict' });
  verdict.append(
    h('option', { value: '' }, '选一个'),
    h('option', { value: 'regret_heavy' }, '后悔，劝退'),
    h('option', { value: 'regret_mild' }, '有点后悔'),
    h('option', { value: 'worth_it' }, '不后悔，值得'),
  );

  const usage = h('input', {
    class: 'text-input',
    id: `${prefix}-usage`,
    name: 'usage_duration',
    type: 'text',
    maxlength: 40,
    placeholder: '例如：3 个月 / 半年',
  });

  const cost = h('input', {
    class: 'text-input',
    id: `${prefix}-cost`,
    name: 'actual_exit_cost_cny',
    type: 'number',
    min: '0',
    step: '1',
    inputmode: 'numeric',
    placeholder: '例如：1200',
  });

  const costDetail = h('input', {
    class: 'text-input',
    id: `${prefix}-cost-detail`,
    name: 'exit_cost_detail',
    type: 'text',
    maxlength: 300,
    placeholder: '转卖折价、耗材、维修…',
  });

  const complaint = h('textarea', {
    class: 'text-area',
    id: `${prefix}-complaint`,
    name: 'complaint_text',
    maxlength: 1000,
    rows: 4,
    placeholder: '给后来人的大实话：用了多久，最烦的是什么，哪些后悔点说中了…',
  });

  const error = h('p', { class: 'form-error', id: `${prefix}-error`, role: 'alert', hidden: true });
  const submit = h('button', { class: 'btn btn-primary', type: 'submit', id: `${prefix}-submit` }, '提交真实反馈');

  form.append(
    h(
      'div',
      { class: 'form-grid' },
      h('div', { class: 'field' }, h('label', { class: 'field-label', for: `${prefix}-topic` }, '主题', h('span', { class: 'optional' }, '必填')), topic),
      h('div', { class: 'field' }, h('label', { class: 'field-label', for: `${prefix}-verdict` }, '结果', h('span', { class: 'optional' }, '必填')), verdict),
      h('div', { class: 'field' }, h('label', { class: 'field-label', for: `${prefix}-usage` }, '用了多久', h('span', { class: 'optional' }, '可选')), usage),
      h('div', { class: 'field' }, h('label', { class: 'field-label', for: `${prefix}-cost` }, '实际反悔代价（元）', h('span', { class: 'optional' }, '可选')), cost),
      h('div', { class: 'field field-full' }, h('label', { class: 'field-label', for: `${prefix}-cost-detail` }, '成本明细', h('span', { class: 'optional' }, '可选')), costDetail),
      h('div', { class: 'field field-full' }, h('label', { class: 'field-label', for: `${prefix}-complaint` }, '给后来人的大实话', h('span', { class: 'optional' }, '必填')), complaint),
    ),
  );

  const regretTitles = decision && decision.search && decision.search.regret
    ? decision.search.regret.map((point) => textValue(point.title)).filter(Boolean)
    : [];
  if (regretTitles.length) {
    const checks = h('div', { class: 'check-row' });
    for (const title of regretTitles) {
      checks.append(
        h(
          'label',
          { class: 'check-chip' },
          h('input', { type: 'checkbox', name: 'hit_regret_points', value: title }),
          title,
        ),
      );
    }
    form.append(
      h(
        'fieldset',
        { class: 'field' },
        h('legend', { class: 'field-label' }, '哪些后悔点说中了？', h('span', { class: 'optional' }, '可多选')),
        checks,
      ),
    );
  }

  form.append(error);
  form.append(
    h(
      'div',
      { class: 'form-actions' },
      submit,
      h('p', { class: 'fine-print' }, '反馈会进入公开后悔档案，请勿填写隐私信息。提交后当前版本不支持编辑。'),
    ),
  );

  form.addEventListener('submit', async (event) => {
    event.preventDefault();
    error.hidden = true;
    error.replaceChildren();
    const payload = {
      topic: topic.value.trim(),
      decision_summary: decision ? textValue(decision.text) : '',
      verdict: verdict.value,
      usage_duration: usage.value.trim(),
      actual_exit_cost_cny: cost.value.trim() === '' ? 0 : Number(cost.value),
      exit_cost_detail: costDetail.value.trim(),
      hit_regret_points: Array.from(form.querySelectorAll('input[name="hit_regret_points"]:checked')).map(
        (input) => input.value,
      ),
      complaint_text: complaint.value.trim(),
    };
    if (!payload.topic) {
      showFormError(error, '主题不能为空。');
      topic.focus();
      return;
    }
    if (!payload.verdict) {
      showFormError(error, '先选一个真实结果。');
      verdict.focus();
      return;
    }
    if (!Number.isFinite(payload.actual_exit_cost_cny) || payload.actual_exit_cost_cny < 0) {
      showFormError(error, '反悔代价请填一个不小于 0 的数字。');
      cost.focus();
      return;
    }
    if (payload.complaint_text.length < 6) {
      showFormError(error, '给后来人的大实话再多写一点，至少 6 个字。');
      complaint.focus();
      return;
    }
    submit.disabled = true;
    const original = submit.textContent;
    submit.textContent = '提交中…';
    try {
      await requestJSON(
        decision ? `/decisions/${truncateHashId(decision.id)}/feedback` : '/feedback',
        { method: 'POST', body: payload },
      );
      showToast('反馈已提交，会进入公开后悔档案。');
      if (standalone) {
        form.replaceWith(
          buildFeedbackSuccessPanel({
            communityLink: true,
            id: 'standalone-feedback-success',
          }),
        );
      }
      if (onSuccess) onSuccess();
    } catch (err) {
      showFormError(error, errorMessage(err));
      submit.disabled = false;
      submit.textContent = original;
    }
  });

  return form;
}

function showFormError(error, message) {
  error.hidden = false;
  error.replaceChildren(document.createTextNode(message));
}

function buildFeedbackSuccessPanel({ communityLink = false, id = 'feedback-success' } = {}) {
  const panel = h('div', { class: 'feedback-success', id });
  panel.append(
    h('p', { class: 'empty-title' }, '谢谢，这份大实话会帮到下一个人。'),
    h('p', { class: 'empty-copy' }, '反馈已经进入公开后悔档案；样本有限，但每一条都来自真实经历。'),
    h(
      'div',
      { class: 'feedback-success-actions' },
      communityLink
        ? h('button', { class: 'btn btn-primary btn-small', type: 'button', on: { click: () => go('/community') } }, '看公开后悔档案')
        : null,
      h('button', { class: 'btn btn-quiet btn-small', type: 'button', on: { click: () => go('/home') } }, '回首页'),
    ),
  );
  return panel;
}

/* ---------------------------------------------------------------------------
   Community / public feedback
   --------------------------------------------------------------------------- */

function buildCommunityView(route, ticket) {
  const q = route.query.get('q') || '';
  const verdict = route.query.get('verdict') || '';
  state.community = { q, verdict };

  const statsSlot = h('div', { id: 'community-stats-slot' });
  const statusSlot = h('div', { class: 'filter-status', id: 'community-status' });
  const listSlot = h('div', { id: 'community-list-slot' });

  const queryInput = h('input', {
    class: 'text-input',
    id: 'community-query',
    type: 'search',
    name: 'q',
    maxlength: 60,
    placeholder: '按关键词搜，例如：扫地机器人、拖布',
    'aria-label': '按关键词筛选公开反馈',
  });
  queryInput.value = q;
  const verdictSelect = h('select', { class: 'text-select', id: 'community-verdict', name: 'verdict', 'aria-label': '按结果筛选' });
  verdictSelect.append(
    h('option', { value: '' }, '全部结果'),
    h('option', { value: 'regret_heavy' }, '后悔，劝退'),
    h('option', { value: 'regret_mild' }, '有点后悔'),
    h('option', { value: 'worth_it' }, '不后悔，值得'),
  );
  verdictSelect.value = verdict;

  const filterForm = h(
    'form',
    { class: 'community-filter', id: 'community-filter', role: 'search', 'aria-label': '筛选公开后悔档案' },
    queryInput,
    verdictSelect,
    h('button', { class: 'btn btn-primary btn-small', type: 'submit' }, '筛选'),
    statusSlot,
  );

  const standaloneFormSlot = h('div', { id: 'standalone-feedback-slot' });
  const standaloneDetails = h(
    'details',
    { class: 'disclosure standalone-feedback', id: 'standalone-feedback' },
    h('summary', {}, '直接贡献一条后悔样本（无需先反搜）'),
    h(
      'div',
      { class: 'disclosure-body' },
      h('p', { class: 'view-sub', style: { margin: '10px 0' } }, '用过、后悔过，就可以写。真实经历比漂亮的总结更有用。'),
      buildFeedbackForm({
        decision: null,
        standalone: true,
        onSuccess: () => {
          loadCommunity(ticket, { statsSlot, listSlot, statusSlot, q: state.community.q, verdict: state.community.verdict });
        },
      }),
    ),
  );
  standaloneFormSlot.append(standaloneDetails);

  const view = h('div', { class: 'view' });
  view.append(
    h(
      'div',
      { class: 'view-head' },
      h('h1', { class: 'view-title', id: 'view-title', tabindex: '-1' }, '公开后悔档案'),
      h('p', { class: 'view-sub' }, '看看别人真实后悔的地方。样本来自用户主动提交，有限，但每个数字都有出处。'),
    ),
    statsSlot,
    h('p', { class: 'community-note' }, '「后悔比例」与「平均反悔代价」只根据已提交的反馈计算，不是平台宣称的行业数据。'),
    filterForm,
    listSlot,
    standaloneFormSlot,
  );

  const runLoad = () =>
    loadCommunity(ticket, { statsSlot, listSlot, statusSlot, q: state.community.q, verdict: state.community.verdict });

  const debounced = debounce(() => {
    state.community.q = queryInput.value.trim();
    updateCommunityHash(state.community.q, state.community.verdict);
    runLoad();
  }, 350);

  queryInput.addEventListener('input', debounced);
  verdictSelect.addEventListener('change', () => {
    state.community.verdict = verdictSelect.value;
    updateCommunityHash(state.community.q, state.community.verdict);
    runLoad();
  });
  filterForm.addEventListener('submit', (event) => {
    event.preventDefault();
    state.community.q = queryInput.value.trim();
    state.community.verdict = verdictSelect.value;
    updateCommunityHash(state.community.q, state.community.verdict);
    runLoad();
  });

  runLoad();
  return view;
}

function updateCommunityHash(q, verdict) {
  const params = new URLSearchParams();
  if (q) params.set('q', q);
  if (verdict) params.set('verdict', verdict);
  const suffix = params.toString();
  history.replaceState(null, '', `#/community${suffix ? '?' + suffix : ''}`);
}

async function loadCommunity(ticket, refs) {
  if (!refs || !refs.listSlot) return;
  if (ticket !== viewTicket() || !stillOn('community')) return;
  if (state.communityAbort) state.communityAbort.abort();
  const controller = new AbortController();
  state.communityAbort = controller;
  refs.statusSlot.textContent = '正在更新…';
  if (!refs.listSlot.querySelector('.feedback-card')) {
    refs.listSlot.replaceChildren(
      h(
        'div',
        { class: 'feedback-list', 'aria-hidden': 'true' },
        ...Array.from({ length: 2 }, () =>
          h(
            'div',
            { class: 'feedback-card' },
            h('div', { class: 'skeleton', style: { width: '32%', height: '18px', marginBottom: '10px' } }),
            h('div', { class: 'skeleton', style: { width: '92%', height: '14px', marginBottom: '6px' } }),
            h('div', { class: 'skeleton', style: { width: '70%', height: '14px' } }),
          ),
        ),
      ),
      h('div', { class: 'loading-row' }, h('span', { class: 'spinner' }), '正在取公开反馈…'),
    );
  }
  const params = new URLSearchParams();
  if (state.community.q) params.set('q', state.community.q);
  if (state.community.verdict) params.set('verdict', state.community.verdict);
  params.set('limit', '30');
  try {
    const data = await requestJSON('/feedback?' + params.toString(), { signal: controller.signal });
    if (ticket !== viewTicket() || !stillOn('community') || state.communityAbort !== controller) return;
    const items = Array.isArray(data) ? data : data && Array.isArray(data.items) ? data.items : [];
    const stats = data && data.stats && typeof data.stats === 'object' ? data.stats : null;
    renderCommunityStats(refs.statsSlot, stats);
    refs.statusSlot.textContent = `${items.length} 条反馈`;
    refs.listSlot.replaceChildren();
    if (!items.length) {
      refs.listSlot.append(
        h(
          'div',
          { class: 'empty-state' },
          h('p', { class: 'empty-title' }, '还没有符合条件的反馈'),
          h('p', { class: 'empty-copy' }, '换个关键词，或者直接贡献第一条真实样本。'),
          h(
            'div',
            { class: 'empty-actions' },
            h(
              'button',
              {
                class: 'btn btn-quiet btn-small',
                type: 'button',
                on: {
                  click: () => {
                    state.community = { q: '', verdict: '' };
                    renderRoute({ focus: false });
                  },
                },
              },
              '清空筛选',
            ),
          ),
        ),
      );
      return;
    }
    const list = h('div', { class: 'feedback-list' });
    for (const item of items) list.append(buildFeedbackCard(item));
    refs.listSlot.append(list);
  } catch (error) {
    if (error.name === 'AbortError' || ticket !== viewTicket() || !stillOn('community')) return;
    refs.statusSlot.textContent = '加载失败';
    refs.listSlot.replaceChildren(
      h(
        'div',
        { class: 'error-state', role: 'alert' },
        h('p', { class: 'error-title' }, '公开档案没有加载出来'),
        h('p', { class: 'error-copy' }, errorMessage(error)),
        h(
          'div',
          { class: 'error-actions' },
          h(
            'button',
            {
              class: 'btn btn-primary btn-small',
              type: 'button',
              on: { click: () => loadCommunity(ticket, { ...refs, q: state.community.q, verdict: state.community.verdict }) },
            },
            '重新加载',
          ),
        ),
      ),
    );
  } finally {
    if (state.communityAbort === controller) state.communityAbort = null;
  }
}

function renderCommunityStats(slot, stats) {
  slot.replaceChildren();
  const total = stats && stats.total !== undefined ? stats.total : null;
  const ratio = stats && stats.regret_ratio !== undefined ? stats.regret_ratio : null;
  const avg = stats && stats.avg_exit_cost_cny !== undefined ? stats.avg_exit_cost_cny : null;
  slot.append(
    h(
      'div',
      { class: 'community-stats' },
      h(
        'div',
        { class: 'stat-cell' },
        h('p', { class: 'stat-value' }, total === null ? '—' : formatInt(total)),
        h('p', { class: 'stat-label' }, '条公开反馈'),
      ),
      h(
        'div',
        { class: 'stat-cell' },
        h('p', { class: 'stat-value' }, ratio === null ? '—' : formatRatio(ratio)),
        h('p', { class: 'stat-label' }, '后悔比例'),
      ),
      h(
        'div',
        { class: 'stat-cell' },
        h('p', { class: 'stat-value' }, avg === null ? '—' : formatMoney(avg)),
        h('p', { class: 'stat-label' }, '平均反悔代价'),
      ),
    ),
  );
}

function buildFeedbackCard(item) {
  if (!item || typeof item !== 'object') return h('div');
  const topic = textValue(item.topic || item.decision_summary, '一个真实决定');
  const verdict = textValue(item.verdict, '');
  const complaint = textValue(item.complaint_text || item.complaint, '');
  const usage = textValue(item.usage_duration, '');
  const cost = item.actual_exit_cost_cny;
  const createdAt = item.created_at || item.createdAt;
  const hitPoints = Array.isArray(item.hit_regret_points) ? item.hit_regret_points : [];
  const card = h('article', { class: 'feedback-card' });
  card.append(
    h(
      'div',
      { class: 'feedback-card-head' },
      h('h2', { class: 'feedback-topic' }, topic),
      verdict ? h('span', { class: `verdict-pill ${verdict === 'regret_heavy' ? 'is-heavy' : verdict === 'regret_mild' ? 'is-mild' : ''}` }, verdictLabel(verdict)) : null,
    ),
    h(
      'div',
      { class: 'feedback-meta' },
      usage ? h('span', {}, `用了 ${usage}`) : null,
      cost !== undefined && cost !== null && cost !== '' ? h('span', { class: 'mono' }, `反悔代价 ${formatMoney(cost)}`) : null,
      createdAt ? h('span', { class: 'mono' }, formatDate(createdAt)) : null,
    ),
    complaint ? h('p', { class: 'feedback-complaint' }, complaint) : null,
  );
  if (hitPoints.length) {
    const tags = h('div', { class: 'feedback-tags' });
    for (const point of hitPoints.slice(0, 8)) tags.append(h('span', { class: 'feedback-tag' }, textValue(point)));
    card.append(tags);
  }
  return card;
}

/* ---------------------------------------------------------------------------
   Global bindings
   --------------------------------------------------------------------------- */

function bindHeaderEvents() {
  dom.keyButton.addEventListener('click', openKeyDialog);
  dom.welcomeButton.addEventListener('click', openWelcomeDialog);
  dom.welcomeFree.addEventListener('click', closeWelcomeDialog);
  dom.welcomeKeySave.addEventListener('click', saveWelcomeKey);
  dom.welcomeKeyInput.addEventListener('keydown', (event) => {
    if (event.key !== 'Enter' || event.isComposing) return;
    event.preventDefault();
    saveWelcomeKey();
  });
  dom.welcomeKeyReveal.addEventListener('click', () => {
    const showing = dom.welcomeKeyInput.type === 'text';
    dom.welcomeKeyInput.type = showing ? 'password' : 'text';
    dom.welcomeKeyReveal.textContent = showing ? '显示' : '隐藏';
    dom.welcomeKeyReveal.setAttribute('aria-pressed', showing ? 'false' : 'true');
    dom.welcomeKeyInput.focus();
  });
  dom.welcomeDialog.addEventListener('close', markWelcomeSeen);
  bindDialogOutsideClose(dom.welcomeDialog);
  dom.keyForm.addEventListener('submit', (event) => {
    event.preventDefault();
    saveKeyFromDialog();
  });
  dom.keyReveal.addEventListener('click', () => {
    const showing = dom.keyInput.type === 'text';
    dom.keyInput.type = showing ? 'password' : 'text';
    dom.keyReveal.textContent = showing ? '显示' : '隐藏';
    dom.keyReveal.setAttribute('aria-pressed', showing ? 'false' : 'true');
    dom.keyInput.focus();
  });
  dom.keyClear.addEventListener('click', clearStoredKey);
  dom.keyCancel.addEventListener('click', () => closeDialog(dom.keyDialog));
  dom.keyClose.addEventListener('click', () => closeDialog(dom.keyDialog));
  dom.keyDialog.addEventListener('close', () => {
    dom.keyInput.value = '';
    dom.keyInput.type = 'password';
    dom.keyReveal.textContent = '显示';
    dom.keyReveal.setAttribute('aria-pressed', 'false');
  });
  bindDialogOutsideClose(dom.keyDialog);

  dom.quotaOpenKey.addEventListener('click', () => {
    closeDialog(dom.quotaDialog);
    openKeyDialog();
  });
  dom.quotaDismiss.addEventListener('click', () => closeDialog(dom.quotaDialog));
  dom.quotaClose.addEventListener('click', () => closeDialog(dom.quotaDialog));
  bindDialogOutsideClose(dom.quotaDialog);

  dom.accountClose.addEventListener('click', () => closeDialog(dom.accountDialog));
  dom.accountCancel.addEventListener('click', () => closeDialog(dom.accountDialog));
  dom.logoutButton.addEventListener('click', logout);
  bindDialogOutsideClose(dom.accountDialog);

  document.addEventListener('click', (event) => {
    const link = event.target.closest('a[href^="#/"]');
    if (!link) return;
    // Let the browser update the hash; nothing else to do. This handler exists so
    // future intercepted links have one obvious place to live.
  });
}

function bindGlobalKeys() {
  document.addEventListener('keydown', (event) => {
    if (event.key !== 'Escape') return;
    if (document.querySelector('dialog[open]')) return;
    if (state.reader.open) {
      event.preventDefault();
      closeReader();
    }
  });
}

async function init() {
  if (window.__FZS_MOCK__ && window.__FZS_MOCK__.enabled) {
    dom.mockBanner.hidden = false;
    dom.mockBanner.replaceChildren(
      h('strong', {}, '演示模式'),
      document.createTextNode(' · 本地模拟数据，未连接真实后端；SSE、免费额度与 BYOK 路径均为模拟。'),
      h(
        'a',
        {
          href: (() => {
            const url = new URL(window.location.href);
            url.search = '';
            return url.href;
          })(),
        },
        '退出演示',
      ),
    );
  }

  bindHeaderEvents();
  bindReaderEvents();
  bindGlobalKeys();

  if (!window.location.hash || window.location.hash === '#') {
    history.replaceState(null, '', '#/home');
  }

  state.route = parseRoute();
  document.title = titleFor(state.route);
  setActiveNav(state.route);
  renderRoute({ focus: false });
  refreshQuota();
  refreshAuth();
  maybeShowWelcome();

  window.addEventListener('hashchange', onHashChange);
}

init();

// Static v0.3 source-contract checks. These are deliberately source-level and
// broad; behavioral proof lives in qa/v03/gotest, the engine overlay suite and
// the Playwright flow. A missing pattern is PENDING before FREEZE, FAIL with
// --strict after freeze.

export const OWNER_LABELS = {
  H0: 'H0 contract/types',
  H1: 'H1 evidence funnel & hot pool',
  H2: 'H2 clarify preprobe & future-self',
  H3: 'H3 web v0.3',
  F4: 'F4 QA gates',
};

const reviewWords = ['测评', '评测', '推荐', '排行榜', '选购指南', '横评', '实测', '闭眼入', '保姆级'];

export const staticChecks = [
  // -------------------------------------------------------------------------
  // H0 — contract / shared types
  // -------------------------------------------------------------------------
  {
    id: 'H0-preprobe-contract',
    owner: 'H0',
    title: 'preprobe cache package (key prefix, 6h TTL, Load/Save)',
    paths: ['internal/preprobe'],
    all: [
      ['KeyPrefix', /KeyPrefix\s*=\s*"engine:preprobe:v1:"/],
      ['TTL', /6\s*\*\s*time\.Hour/],
      ['Load', /func\s+Load\(/],
      ['Save', /func\s+Save\(/],
    ],
  },
  {
    id: 'H0-evidence-card-fields',
    owner: 'H0',
    title: 'EvidenceCard quote/source_kind/highlight fields + HotDecision category',
    paths: ['internal/model'],
    all: [
      ['Quote', /Quote\s+string\s+`json:"quote/],
      ['SourceKind', /SourceKind\s+string\s+`json:"source_kind/],
      ['Category', /Category\s+string\s+`json:"category/],
    ],
  },
  {
    id: 'F4-cache-interface',
    owner: 'F4',
    title: 'model.Cache still Get/Set (preprobe contract)',
    paths: ['internal/model/types.go'],
    all: [
      ['Get', /Get\(ctx context\.Context, key string\) \(\[\]byte, bool, error\)/],
      ['Set', /Set\(ctx context\.Context, key string, value \[\]byte, ttl time\.Duration\) error/],
    ],
  },

  // -------------------------------------------------------------------------
  // H1 — evidence funnel
  // -------------------------------------------------------------------------
  {
    id: 'H1-filter-core',
    owner: 'H1',
    title: 'review/ad classifier + numbered split + exact pick + top3',
    paths: ['internal/search'],
    all: [
      ['IsReviewOrAd', /func\s+IsReviewOrAd\(/],
      ['SplitNumbered', /func\s+SplitNumbered\(/],
      ['PickByID', /func\s+PickByID\(/],
      ['TopThree', /func\s+TopThree\(/],
      ['IsLowValueSentence', /func\s+IsLowValueSentence\(/],
    ],
  },
  {
    id: 'H1-comment-rescue',
    owner: 'H1',
    title: 'comment rescue as zhihu_comment candidates (max 3 samples)',
    paths: ['internal/search'],
    all: [
      ['zhihu_comment literal', /zhihu_comment/],
      ['rescue function', /func\s+\w*[Rr]escue\w*\(/],
      ['comment cap 3', /len\([^)]*\)\s*==\s*3|>\s*3|:\s*3/],
    ],
  },
  {
    id: 'H1-review-words',
    owner: 'H1',
    title: 'commercial review/ad markers block answer body',
    paths: ['internal/search'],
    all: reviewWords.map((word) => [`marker ${word}`, new RegExp(word)]),
  },
  {
    id: 'H1-numbered-input',
    owner: 'H1',
    title: 'AI selection input is numbered [S1..]/[C1..] and exact-ID extracted',
    paths: ['internal/search', 'internal/engine'],
    all: [
      ['S-prefix', /"S"|S%d|S1/],
      ['C-prefix', /"C"|C%d|C1/],
      ['exact ID extraction', /PickByID|regret_sentence_id|SentenceID|sentence_id/],
      ['20-68 window', /20,?\s*68|20\s*[,，]\s*68|maxRune\w*\s*=\s*68|68/],
    ],
  },
  {
    id: 'H1-top3-exact',
    owner: 'H1',
    title: 'exactly 3 cards; zhihu votes first, global fill, dedupe',
    paths: ['internal/search', 'internal/engine'],
    all: [
      ['TopThree call', /TopThree\(/],
      ['3-card cap', /:\s*3|==\s*3|topThree\s*=\s*3|maxCards\s*=\s*3/],
      ['global fill', /[Gg]lobal/],
    ],
  },
  {
    id: 'H1-search-preprobe-reuse',
    owner: 'H1',
    title: 'Search loads the clarify preprobe and reuses it instead of a 4th query',
    paths: ['internal/engine/search.go', 'internal/engine/preprobe.go', 'internal/engine/cards.go', 'internal/engine/compose.go'],
    all: [
      ['preprobe.Load', /preprobe\.Load\(/],
      ['preprobe consume', /preprobeItems|loadPreprobeItems|preprobeUsed/],
      ['preprobe.Save (clarify side)', /preprobe\.Save\(/],
    ],
  },
  {
    id: 'H1-search-funnel-wiring',
    owner: 'H1',
    title: 'Search applies review filter, sentence selection and comment rescue',
    paths: ['internal/engine/search.go', 'internal/engine/cards.go', 'internal/engine/compose.go'],
    all: [
      ['candidate funnel', /BuildCandidates|IsReviewOrAd|reviewFilter/],
      ['sentence selection', /PickByID|SplitNumbered|regret_sentence_id|deterministicChoices/],
      ['comment rescue', /zhihu_comment|RescueComment|commentCandidates/],
    ],
  },
  {
    id: 'H1-singleflight',
    owner: 'H1',
    title: 'duplicate concurrent searches coalesce upstream calls',
    paths: ['internal/engine/search.go', 'internal/search', 'go.mod'],
    all: [
      ['singleflight', /singleflight/],
      ['dedupe call', /\.Do\(|Group/],
    ],
  },
  {
    id: 'H1-hot-four-categories',
    owner: 'H1',
    title: 'home pool: 4 category keys (purchase/career/tech/life) + pinned feedback',
    paths: ['cmd/server', 'internal/engine', 'internal/model'],
    all: [
      ['purchase', /categoryPurchase|"purchase"/],
      ['career', /categoryCareer|"career"/],
      ['tech', /categoryTech|"tech"/],
      ['life', /categoryLife|"life"/],
      ['pinned feedback', /pinned|真实回访|Feedback.*[Pp]in/],
    ],
  },

  // -------------------------------------------------------------------------
  // H2 — clarify preprobe + future self
  // -------------------------------------------------------------------------
  {
    id: 'H2-clarify-preprobe',
    owner: 'H2',
    title: 'clarify runs <=1.8s preprobe (real feedback + one zhihu_search) and caches raw',
    paths: ['internal/engine/clarify.go', 'internal/engine/preprobe.go'],
    all: [
      ['clarifyPreprobe', /func\s+\(s \*Service\)\s+clarifyPreprobe\(/],
      ['preprobe.Save', /preprobe\.Save\(/],
      ['FeedbackForTopic', /FeedbackForTopic\(/],
      ['regret query', /后悔[^\n"]*劝退[^\n"]*踩坑|后悔 劝退 踩坑/],
      ['regret_signals', /regret_signals|<regret_signals>/],
      ['1.8s budget', /preprobeDeadline\s*=\s*(?:1[0-9]{3}|[0-9]{3,4})\s*\*\s*time\.Millisecond/],
      ['degraded', /degraded|Degraded/],
    ],
  },
  {
    id: 'H2-domain-questions',
    owner: 'H2',
    title: 'domain-specific clarify fallback (GPU/vacuum) before generic bank',
    paths: ['internal/engine/clarify.go', 'internal/engine/scenario.go'],
    all: [
      ['domain fallback', /domainFallbackQuestions\(/],
      ['decision-specific', /decisionText|topic|deriveTopic/],
      ['domain fallback used first', /domainFallbackQuestions\([^)]*\)[\s\S]{0,400}?scenarioQuestions\(/],
    ],
  },
  {
    id: 'H2-sim-prompt-context',
    owner: 'H2',
    title: 'simulate user prompt includes clarify answers + regret points + exit cost',
    paths: ['internal/engine/simulate.go'],
    all: [
      ['clarify answers', /ClarifyAnswer|answersFromDecision|AnswersJSON/],
      ['regret points', /RegretPoints|RegretPoint/],
      ['exit cost', /ExitCost|exit_cost/],
      ['evidence cards', /Evidence|cards/],
    ],
  },
  {
    id: 'H2-question-mark-rounds',
    owner: 'H2',
    title: 'round 1/2 replies end in a question mark (validSimReply + fallback)',
    paths: ['internal/engine/simulate.go'],
    all: [
      ['question-mark helper', /endsWithQuestionMark\(|HasSuffix\([^\n]*[？?]/],
      ['round-aware check', /round\s*==\s*1|round\s*<\s*3|round\s*!=\s*3|round\s*==\s*2|round\s*<=\s*2/],
    ],
  },
  {
    id: 'H2-therapist-slop',
    owner: 'H2',
    title: 'new AI-therapist slop list blocked in verify/slop.go',
    paths: ['internal/verify/slop.go'],
    all: [
      ['你真正在意的是', /你真正在意的是/],
      ['先别纠结', /先别纠结/],
      ['把预算上限', /把预算上限/],
      ['写下来', /写下来/],
      ['我不替你做决定', /我不替你做决定/],
      ['我不替你下结论', /我不替你下结论/],
      ['不妨先', /不妨先/],
      ['理性权衡', /理性权衡/],
      ['给自己留出', /给自己留出/],
      ['止损时间写下来', /止损时间写下来/],
    ],
  },

  // -------------------------------------------------------------------------
  // H3 — web v0.3
  // -------------------------------------------------------------------------
  {
    id: 'H3-three-cards',
    owner: 'H3',
    title: 'UI renders exactly 3 compact quote cards',
    paths: ['web/app.js'],
    all: [
      ['MAX_EVIDENCE=3', /MAX_EVIDENCE\s*=\s*3/],
      ['evidence count dataset/label', /evidenceCount|每张一句原话|3 条/],
      ['card loop', /for\s*\(const card of cards\)/],
    ],
  },
  {
    id: 'H3-quote-only',
    owner: 'H3',
    title: 'cards display one quote only (no summary poster)',
    paths: ['web/app.js'],
    all: [
      ['displayQuote', /displayQuote\(/],
      ['card-quote element', /class:\s*'card-quote'/],
      ['source_kind labels', /知乎真实吐槽/],
      ['知乎高赞评论', /知乎高赞评论/],
      ['外站反馈', /外站反馈/],
    ],
    forbid: [['no card-summary poster', /class:\s*'card-summary'/]],
  },
  {
    id: 'H3-two-line-clamp',
    owner: 'H3',
    title: 'quote is clamped to exactly 2 lines in CSS',
    paths: ['web/styles.css'],
    all: [
      ['card-quote clamp 2', /\.card-quote[^{}]*\{[^}]*-webkit-line-clamp:\s*2\b/],
      ['display -webkit-box', /display:\s*-webkit-box/],
      ['overflow hidden', /overflow:\s*hidden/],
    ],
  },
  {
    id: 'H3-reader-flash',
    owner: 'H3',
    title: 'reader highlights quote with mark + smooth center scroll + 2 flashes',
    paths: ['web/app.js', 'web/styles.css'],
    all: [
      ['mark class', /fzs-quote-flash/],
      ['scroll center smooth', /scrollIntoView\(\{[^}]*block:\s*'center'/],
      ['keyframes fzsFlash', /@keyframes\s+fzsFlash/],
      ['2 iterations', /animation[^;]*fzsFlash[^;]*2|animation-iteration-count:\s*2/],
    ],
  },
  {
    id: 'H3-text-fragment',
    owner: 'H3',
    title: 'sidecar URL carries Chromium #:~:text= snippet of 12-24 clean chars',
    paths: ['web/app.js'],
    all: [
      ['#:~:text=', /#:~:text=/],
      ['snippet helper', /textFragmentSnippet\(/],
      ['min 12', /<\s*12|< 12|length\s*<\s*12/],
      ['max 24', /slice\(0,\s*24\)|24\)/],
      ['encodeURIComponent', /encodeURIComponent\(snippet\)/],
    ],
  },
  {
    id: 'H3-sidecar-reuse',
    owner: 'H3',
    title: 'named sidecar window reused, no noopener, popup features',
    paths: ['web/app.js'],
    all: [
      ['named constant', /fanzhesou_zhihu_sidecar/],
      ['window.open named', /window\.open\(\s*clean\s*,\s*name\s*,/],
      ['popup features', /popup=yes/],
    ],
    forbid: [['no noopener', /noopener/]],
  },
  {
    id: 'H3-home-categories',
    owner: 'H3',
    title: 'home shows 4 real decision categories + pinned feedback topics',
    paths: ['web/app.js', 'web/index.html'],
    all: [
      ['消费大件', /消费大件/],
      ['职业升学', /职业升学/],
      ['技术选型', /技术选型/],
      ['生活大事', /生活大事/],
      ['category used in DOM', /data-category|category-tab|home-cat|HOME_CATEGORIES\.(map|forEach)/],
      ['pinned feedback pool', /FALLBACK_PINNED|pinned/],
    ],
  },
  {
    id: 'H3-responsive-400',
    owner: 'H3',
    title: 'responsive 400px layout (media query, no horizontal overflow)',
    paths: ['web/styles.css'],
    all: [
      ['mobile media query', /@media[^{]*max-width:\s*(400|480|560|640|720|768)px/],
      ['reader sheet mode', /is-sheet-open|reader-sheet/],
    ],
  },
  {
    id: 'H3-no-iframe',
    owner: 'H3',
    title: 'no Zhihu iframe / no poster-card pattern',
    paths: ['web/index.html', 'web/app.js'],
    forbid: [
      ['iframe tag', /<iframe\b/i],
      ['iframe creation', /createElement\(['"]iframe['"]\)/],
    ],
  },
];

// Extract a Go function body and apply behavioral source checks that regex-only
// patterns cannot express safely.
export function goFunctionBody(text, name) {
  if (!text) return null;
  const marker = new RegExp(`func\\s+(?:\\([^)]*\\)\\s*)?${name}\\s*\\(`);
  const match = marker.exec(text);
  if (!match) return null;
  const start = text.indexOf('{', match.index);
  if (start < 0) return null;
  let depth = 0;
  for (let i = start; i < text.length; i += 1) {
    const ch = text[i];
    if (ch === '{') depth += 1;
    else if (ch === '}') {
      depth -= 1;
      if (depth === 0) return text.slice(start, i + 1);
    }
  }
  return null;
}

export function jsFunctionBody(text, name) {
  if (!text) return null;
  const marker = new RegExp(`function\\s+${name}\\s*\\(`);
  const match = marker.exec(text);
  if (!match) return null;
  const start = text.indexOf('{', match.index);
  if (start < 0) return null;
  let depth = 0;
  for (let i = start; i < text.length; i += 1) {
    const ch = text[i];
    if (ch === '{') depth += 1;
    else if (ch === '}') {
      depth -= 1;
      if (depth === 0) return text.slice(start, i + 1);
    }
  }
  return null;
}

// Custom checks receive a read(path) helper and return {ok, detail}.
export const customChecks = [
  {
    id: 'H2-sim-prompt-body-context',
    owner: 'H2',
    title: 'buildSimulateUserPrompt body carries answers + regret points + exit cost',
    run(read) {
      const body = goFunctionBody(read('internal/engine/simulate.go'), 'buildSimulateUserPrompt');
      if (!body) return { ok: false, detail: 'function buildSimulateUserPrompt not found' };
      const missing = [];
      if (!/RegretPoints|RegretPoint|regret/i.test(body)) missing.push('regret points');
      if (!/ExitCost|exit_cost|Exit/i.test(body)) missing.push('exit cost');
      if (!/answer|Answer|Clarify/i.test(body)) missing.push('clarify answers');
      if (!/Evidence|cards|Card/i.test(body)) missing.push('evidence cards');
      return { ok: missing.length === 0, detail: missing.length ? `missing ${missing.join(', ')}` : 'answers+regrets+exit+cards present' };
    },
  },
  {
    id: 'H2-question-mark-body',
    owner: 'H2',
    title: 'validSimReply (or its rewrite) enforces ? on rounds 1/2',
    run(read) {
      const text = read('internal/engine/simulate.go') || '';
      const body = goFunctionBody(text, 'validSimReply') || '';
      const hasMark = /HasSuffix\([^\n]*[？?]/.test(body) || /questionMark|QuestionMark/.test(body);
      const roundAware = /round\s*(==|!=|<|<=|>|>=)\s*[123]/.test(body) || /round\s*[!=]=\s*3/.test(body);
      return {
        ok: hasMark && roundAware,
        detail: hasMark ? (roundAware ? 'question-mark + round aware' : 'question mark but no round gating') : 'no question-mark enforcement in validSimReply',
      };
    },
  },
  {
    id: 'H3-sidecar-no-undefined-url',
    owner: 'H3',
    title: 'openSidecarFor has no undefined `url` variable',
    run(read) {
      const body = jsFunctionBody(read('web/app.js'), 'openSidecarFor');
      if (!body) return { ok: false, detail: 'function openSidecarFor not found' };
      const declares = /\b(const|let|var)\s+url\b/.test(body) || /\bfrom\s+url\b/.test(body);
      const uses = /\burl\s*\?/.test(body) || /'[^']*'\s*:\s*[^;]*url/.test(body);
      return { ok: declares || !uses, detail: declares ? 'url declared' : uses ? 'uses undeclared url (ReferenceError)' : 'no bare url use' };
    },
  },
  {
    id: 'H2-fallback-body-clean',
    owner: 'H2',
    title: 'fallbackSimReply body emits no therapist slop',
    run(read) {
      const body = goFunctionBody(read('internal/engine/simulate.go'), 'fallbackSimReply');
      if (!body) return { ok: false, detail: 'fallbackSimReply not found' };
      const banned = ['你真正在意的是', '先别纠结', '把预算上限', '写下来', '我不替你做决定', '我不替你下结论', '不妨先', '理性权衡', '给自己留出', '止损时间写下来'];
      const hits = banned.filter((phrase) => body.includes(phrase));
      return { ok: hits.length === 0, detail: hits.length ? `fallback contains ${hits.join(', ')}` : 'fallback body clean' };
    },
  },
  {
    id: 'H3-two-line-clamp-block',
    owner: 'H3',
    title: '.card-quote rule sets -webkit-line-clamp:2 and line height',
    run(read) {
      const css = read('web/styles.css') || '';
      const m = /\.card-quote[^{}]*\{([^}]*)\}/.exec(css);
      if (!m) return { ok: false, detail: '.card-quote rule not found' };
      const block = m[1];
      const clamp = /-webkit-line-clamp:\s*2\b/.test(block);
      const box = /display:\s*-webkit-box/.test(block);
      return { ok: clamp && box, detail: clamp ? (box ? 'clamp 2 + webkit box' : 'clamp 2 but no webkit box') : 'no clamp:2 in .card-quote' };
    },
  },
  {
    id: 'H3-home-categories-rendered',
    owner: 'H3',
    title: 'HOME_CATEGORIES is actually rendered (not just declared)',
    run(read) {
      const app = read('web/app.js') || '';
      const uses = (app.match(/HOME_CATEGORIES/g) || []).length;
      const rendered = /data-category|category-tab|home-cat|HOME_CATEGORIES\.(map|forEach)/.test(app);
      return { ok: uses >= 2 && rendered, detail: `declarations/usages=${uses}, rendered=${rendered}` };
    },
  },
];

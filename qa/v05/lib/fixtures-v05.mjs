// Canonical v0.5 payload fixtures for the harness's own contract test.
//
// These are SYNTHETIC examples that document the v0.5 wire shape:
//   compare: 2 branches, 2 regret points + 2 original-quote cards each;
//   buy: 1 group, 2 regret points + 3 original-quote cards.
//
// They are NOT acceptance evidence. The static suite asserts:
//   * every fixture passes the evaluator with 0 failures (the evaluator is not
//     vacuously green);
//   * each mutation below fails the evaluator for the intended reason.
//
// When the real v0.5 backend ships, keep the evaluator's alias handling in
// lib/contract.mjs and align these fixtures with the actual JSON keys.

export const GROUP_TITLE_BUY = '知乎用户的后悔点';
export const groupTitleCompare = (label) => `选${label}的后悔点`;

/**
 * Buy-mode future-self branch token used by the backend (`POST /simulate`
 * `branch`). The web layer maps `buy` / `buy_or_not` / `purchase` / `main` / ''
 * onto it. Result cards still carry option '' for buy; this token is chat-only.
 */
export const BUY_CHAT_BRANCH = 'default';

export const OPENING_GUIDE_SAMPLE =
  '先把两边公开后悔的点摆出来，都是知乎用户的原话，看完再决定要不要往下问。';

export const COMPARE_CARDS = [
  {
    n: 1,
    evidence_id: 'SW-C1',
    source_id: 'SW1',
    branch: '软件',
    title: '计算机专业读了一年，我把课表贴出来劝退',
    url: 'https://www.zhihu.com/question/1000001/answer/2000001',
    source_kind: 'zhihu_argument',
    quote: '软件这边最难受的是课表排得太满，凌晨一点还在改实验报告，第二天八点又有课。',
  },
  {
    n: 2,
    evidence_id: 'SW-C2',
    source_id: 'SW2',
    branch: '软件',
    title: '从计算机转到软工之后，我才知道实习要自己找',
    url: 'https://www.zhihu.com/question/1000002/answer/2000002',
    source_kind: 'zhihu_argument',
    quote: '我们学校软件方向的实习基本靠自己投，没人管你，大三暑假才开始找已经有点晚了。',
  },
  {
    n: 3,
    evidence_id: 'HW-C1',
    source_id: 'HW1',
    branch: '硬件',
    title: '硬件方向大三实验课记录，焊板子焊到怀疑人生',
    url: 'https://www.zhihu.com/question/1000003/answer/2000003',
    source_kind: 'zhihu_comment',
    quote: '大二下开始每周两个下午泡实验室，焊板子焊到手指起泡，回到宿舍还要接着写模电作业。',
  },
  {
    n: 4,
    evidence_id: 'HW-C2',
    source_id: 'HW2',
    branch: '硬件',
    title: '选了硬件之后，我后悔没早点学编程',
    url: 'https://www.zhihu.com/question/1000004/answer/2000004',
    source_kind: 'zhihu_argument',
    quote: '毕业设计要做一块电源板，画图、打样、调试全是我一个人，那半年基本没有周末。',
  },
];

export const COMPARE_POINTS = [
  {
    id: 'SW-P1',
    branch: '软件',
    kind: 'regret',
    title: '课表被实验报告填满',
    detail: '同一届的人说，大一就开始排满 C 语言和数据结构，交完作业还要写实验报告。',
    evidence_ids: ['SW-C1'],
    citations: [1],
  },
  {
    id: 'SW-P2',
    branch: '软件',
    kind: 'regret',
    title: '实习要自己找',
    detail: '学校不管实习投递，大三暑假才开始投简历，很多人发现时间已经不太够。',
    evidence_ids: ['SW-C2'],
    citations: [2],
  },
  {
    id: 'HW-P1',
    branch: '硬件',
    kind: 'regret',
    title: '实验时间占满周末',
    detail: '同组的人说，大二下每周两个下午泡实验室，回宿舍还要继续写模电数电作业。',
    evidence_ids: ['HW-C1'],
    citations: [3],
  },
  {
    id: 'HW-P2',
    branch: '硬件',
    kind: 'regret',
    title: '毕业设计全落在一个人身上',
    detail: '有人做一块电源板，画图、打样、调试全靠自己，那半年几乎没有周末。',
    evidence_ids: ['HW-C2'],
    citations: [4],
  },
];

export const BUY_CARDS = [
  {
    n: 1,
    evidence_id: 'VC-C1',
    source_id: 'VC1',
    branch: '',
    title: '扫地机器人用了八个月，基站清洗才是每天的成本',
    url: 'https://www.zhihu.com/question/3000001/answer/4000001',
    source_kind: 'zhihu_argument',
    quote: '基站清洗盘两个月没刷，打开的时候已经发霉了，那味道洗了三遍才下去。',
  },
  {
    n: 2,
    evidence_id: 'VC-C2',
    source_id: 'VC2',
    branch: '',
    title: '养猫家庭的扫地机器人半年记录',
    url: 'https://www.zhihu.com/question/3000002/answer/4000002',
    source_kind: 'zhihu_comment',
    quote: '猫毛缠在主刷上要每周拆一次，不拆的话吸力明显下降，还得拿剪刀慢慢剪。',
  },
  {
    n: 3,
    evidence_id: 'VC-C3',
    source_id: 'VC3',
    branch: '',
    title: '拖布晾不干这件事，我忍了半年',
    url: 'https://www.zhihu.com/question/3000003/answer/4000003',
    source_kind: 'zhihu_argument',
    quote: '拖布如果没及时晾干，第二天会有一股闷味，我现在每次用完都拆下来挂阳台。',
  },
];

export const BUY_POINTS = [
  {
    id: 'VC-P1',
    branch: '',
    kind: 'regret',
    title: '基站清洗是每周固定开销',
    detail: '有人说清洗盘两个月没刷就发霉，清理一次要拆卡扣、刷缝隙，至少十几分钟。',
    evidence_ids: ['VC-C1'],
    citations: [1],
  },
  {
    id: 'VC-P2',
    branch: '',
    kind: 'regret',
    title: '拖布和主刷都要人管',
    detail: '养猫的人每周拆主刷剪毛，拖布用完还得拆下来晾，机器省下的是每天扫一遍的时间。',
    evidence_ids: ['VC-C2', 'VC-C3'],
    citations: [2, 3],
  },
  {
    id: 'VC-P3',
    branch: '',
    kind: 'regret',
    title: '耗材和维修是长期账',
    detail: '有人算过耗材一年两百多，基站水泵坏一次还要几百，买之前基本没人提醒。',
    evidence_ids: ['VC-C1'],
    citations: [1],
  },
];

export const COMPARE_FIXTURE = {
  case: 'fixture-compare',
  text: '我想学计算机，不知道是做软件还是做硬件？',
  plan: {
    decision_mode: 'compare',
    options: [{ label: '软件' }, { label: '硬件' }],
  },
  cards: COMPARE_CARDS,
  points: COMPARE_POINTS,
  // What the v0.5 result page renders in each option's top summary card (one
  // sentence from the first accepted point). The real harness records the
  // rendered text so the saved evidence can be re-audited without a browser.
  top_summary_cards: [
    { label: '软件', text: '课表被实验报告填满，实习还要自己找。' },
    { label: '硬件', text: '实验时间占满周末，毕业设计常常一个人扛。' },
  ],
  option_summaries: [
    { label: '软件', summary: '学软件的人后悔课表和加班，但实习和岗位要靠自己早准备。' },
    { label: '硬件', summary: '学硬件的人后悔动手课和实验时间，毕业设计常常一个人扛。' },
  ],
  branches: [
    {
      label: '软件',
      summary: '学软件的人后悔课表和加班，但实习和岗位要靠自己早准备。',
      points: COMPARE_POINTS.filter((point) => point.branch === '软件'),
      cards: COMPARE_CARDS.filter((card) => card.branch === '软件'),
    },
    {
      label: '硬件',
      summary: '学硬件的人后悔动手课和实验时间，毕业设计常常一个人扛。',
      points: COMPARE_POINTS.filter((point) => point.branch === '硬件'),
      cards: COMPARE_CARDS.filter((card) => card.branch === '硬件'),
    },
  ],
};

export const BUY_FIXTURE = {
  case: 'fixture-buy',
  text: '预算 4000，租房养猫，想买一台带基站的扫地机器人，值不值得？',
  // v0.5 buy decision mode is `buy_or_not`; the future-self branch wire is `default`.
  plan: { decision_mode: 'buy_or_not', options: [] },
  cards: BUY_CARDS,
  points: BUY_POINTS,
  top_summary_cards: [
    { label: '', text: '机器省的是每天扫一遍的时间，基站和拖布的清理照样要你自己上手。' },
  ],
  branches: [
    {
      label: '',
      summary: '先说结论：机器省的是每天扫一遍的时间，基站和拖布的清理照样要你自己上手。',
      points: BUY_POINTS,
      cards: BUY_CARDS,
    },
  ],
};

export function clone(value) {
  return JSON.parse(JSON.stringify(value));
}

// Fixtures carry the same card/point both flat and inside `branches`, so a
// mutation must patch both views; otherwise it silently patches a copy.
function setCardQuote(payload, index, quote) {
  const target = payload.cards[index];
  target.quote = quote;
  for (const branch of payload.branches) {
    for (const card of branch.cards) if (card.evidence_id === target.evidence_id) card.quote = quote;
  }
}

function setPointField(payload, index, field, value) {
  const target = payload.points[index];
  target[field] = value;
  for (const branch of payload.branches) {
    for (const point of branch.points) if (point.id === target.id) point[field] = value;
  }
}

function setBranchSummary(payload, index, summary) {
  payload.branches[index].summary = summary;
  const optionSummary = payload.option_summaries && payload.option_summaries[index];
  if (optionSummary) optionSummary.summary = summary;
}

/** Known-bad payloads: each must fail for its intended reason. */
export const MUTATIONS = {
  missingGroupingField: {
    expect: ['names a plan option', 'grouping field'],
    apply(payload) {
      delete payload.cards[0].branch;
      delete payload.points[0].branch;
      return payload;
    },
  },
  missingSummaryCard: {
    expect: ['summary card'],
    apply(payload) {
      delete payload.top_summary_cards;
      delete payload.option_summaries;
      for (const branch of payload.branches) delete branch.summary;
      return payload;
    },
  },
  costSection: {
    expect: ['no exit_cost'],
    apply(payload) {
      payload.exit_cost = { money: '约 3000 元' };
      return payload;
    },
  },
  datasetStats: {
    expect: ['no dataset'],
    apply(payload) {
      payload.dataset = { total: 12, regret_ratio: 0.5 };
      return payload;
    },
  },
  splitFragmentQuote: {
    expect: ['split fragment', 'complete clause'],
    apply(payload) {
      setCardQuote(payload, 0, '软件这边的课表排得太满，凌晨一点还在改实验报告，');
      return payload;
    },
  },
  definitionSummary: {
    expect: ['definition'],
    apply(payload) {
      setBranchSummary(payload, 0, '计算机科学是一门研究计算与信息的学科，下面分几个方向。');
      return payload;
    },
  },
  careerAdvicePoint: {
    expect: ['career advice'],
    apply(payload) {
      setPointField(payload, 0, 'detail', '建议你选软件方向，就业岗位更多也更稳。');
      return payload;
    },
  },
  onlyOnePoint: {
    expect: ['2-3 regret points'],
    apply(payload) {
      payload.branches[0].points = payload.branches[0].points.slice(0, 1);
      return payload;
    },
  },
  fillPoint: {
    expect: ['fill/coverage'],
    apply(payload) {
      setPointField(payload, 0, 'kind', 'fill');
      return payload;
    },
  },
  uncitedCard: {
    expect: ['no filler cards'],
    apply(payload) {
      const extra = clone(COMPARE_CARDS[1]);
      extra.n = 99;
      extra.evidence_id = 'SW-C99';
      extra.quote = '我们学校软件方向的实习基本靠自己投，没人管你。';
      payload.cards.push(extra);
      payload.branches[0].cards.push(extra);
      return payload;
    },
  },
  crossBranchCard: {
    expect: ['resolves to a real card', 'no filler cards'],
    apply(payload) {
      setPointField(payload, 0, 'evidence_ids', ['HW-C1']);
      setPointField(payload, 0, 'citations', [3]);
      return payload;
    },
  },
  bannedEvidenceWord: {
    expect: ['banned visible word'],
    apply(payload) {
      setBranchSummary(payload, 0, '这条证据整理自公开内容，先说软件这边的后悔点。');
      return payload;
    },
  },
};

/** fragmentIssue probes: complete clauses pass, cut clauses fail. */
export const FRAGMENT_PROBES = [
  { text: '软件这边最难受的是课表排得太满。', ok: true },
  { text: '我们学校软件方向的实习基本靠自己投。', ok: true },
  { text: '那半年基本没有周末！', ok: true },
  { text: '但是我还是后悔了。', ok: true },
  { text: '课表排得太满，', ok: false, why: 'clause punctuation' },
  { text: '因为课表排得太满', ok: false, why: 'dependent head connective' },
  { text: '，课表排得太满。', ok: false, why: 'leading punctuation' },
  { text: '实习基本靠自己投，然后', ok: false, why: 'unfinished connective' },
];

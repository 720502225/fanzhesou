/* =============================================================================
   FanZheSou local demo harness — loaded ONLY when the page URL has ?mock=1.
   This file never calls a real API or external network. It wraps window.fetch
   for same-origin /api/v1 requests and simulates JSON + SSE responses so the UI
   flow (clarify → search → future self → archive → feedback) can be reviewed
   before the Go backend is wired.
   ========================================================================== */

const MOCK_PARAMS = new URLSearchParams(window.location.search);
const MOCK_STORE_KEY = 'fzs.mock.server.v1';
const MOCK_MAX_DECISIONS = 12;
const MOCK_MAX_FEEDBACK = 40;
const realFetch = window.fetch.bind(window);

const QUOTA_MESSAGE = '2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用';

const SEED_CARDS = [
  {
    n: 1,
    evidence_id: 'P1_S1',
    source_id: 'P1',
    option: '',
    title: '由利 Yola X5 用了八个月，主刷和拖布才是最烦的',
    url: 'https://www.zhihu.com/question/612345678/answer/1987654321',
    source_type: 'zhihu',
    source_kind: 'zhihu_argument',
    quote: '主刷缠毛比想象中严重，平均三周就要拆一次，用剪刀清理大概十分钟。',
    content_text:
      '家里两只长毛猫，由利 Yola X5 用了八个月，说几个真实感受。\n\n好的部分：每天定时跑客厅，地面浮毛确实少了，床底的灰也能带出来，尘盒两天一倒。\n\n后悔的部分：主刷缠毛比想象中严重，平均三周就要拆一次，用剪刀清理大概十分钟。拖布如果没及时晾干，第二天会有闷味，我现在每次用完都拆下来挂阳台。边角和沙发腿附近还是要人工补，宣传里的“贴边清扫”别期待太高。\n\n如果你和我一样懒，机器帮你省的是每天扫一遍的十分钟，不是所有家务。',
    summary: '长测八个月：浮毛变少，但主刷缠毛、拖布闷味和边角补扫是每天都要面对的成本。',
    author: '阿茶',
    votes: 2841,
    year: 2025,
    created_at: '2025-03-18T09:12:00+08:00',
    old_warning: false,
    comments: [
      '同款，主刷缠毛是真的，客服说属于正常损耗。',
      '拖布味我也有，后来买了三块轮换。',
      '边角确实不行，最后还是买了吸尘器补。',
    ],
  },
  {
    n: 2,
    evidence_id: 'P2_C1',
    source_id: 'P2',
    option: '',
    title: '回答是品牌合作，评论区里才有人说真话',
    url: 'https://www.zhihu.com/question/598765432/answer/1765432109',
    source_type: 'zhihu',
    source_kind: 'zhihu_comment',
    quote: '基站清洗盘两个月没刷，打开的时候已经发霉了，味道比拖布还重。',
    content_text:
      '这条证据只保留评论区原话。原回答带品牌合作标注，正文按规则不作为证据。\n\n评论区高赞：「基站清洗盘两个月没刷，打开的时候已经发霉了，味道比拖布还重。」\n\n下面还有人跟帖：把清洗盘拆下来才发现卡扣里全是灰泥，所谓自清洁只是把脏东西集中到一个地方，还是要人去倒、去刷。',
    summary: '原回答是品牌合作内容，正文被排除；评论区里的真实使用反馈被保留下来。',
    author: '评论区',
    votes: 1203,
    year: 2024,
    created_at: '2024-11-02T20:30:00+08:00',
    old_warning: false,
    comments: ['同款基站，清洗盘不刷真的会发霉。', '我每周刷一次，卡扣里还是会积灰泥。'],
  },
  {
    n: 3,
    evidence_id: 'P3_S1',
    source_id: 'P3',
    option: '',
    title: 'Robot vacuums help, but they are not a hands-off appliance',
    url: 'https://www.nytimes.com/wirecutter/reviews/best-robot-vacuums/',
    source_type: 'global',
    source_kind: 'global',
    quote: 'Brushes, filters, mops, and base-station cleaning add recurring cost and time that the sticker price hides.',
    content_text:
      'Robot vacuums are good at keeping floors tidy between deeper cleans, but they do not replace them. Brushes, filters, mops, and base-station cleaning add recurring cost and time that the sticker price hides. Expect to clear hair from rollers regularly, especially in homes with pets, and budget for replacement parts. A robot vacuum can still be worthwhile—just not as a hands-off appliance.',
    summary: 'Long-term testing: robot vacuums maintain floors between deep cleans and add recurring maintenance cost.',
    author: 'Wirecutter',
    votes: null,
    year: 2025,
    created_at: '2025-02-05T00:00:00Z',
    old_warning: false,
    comments: [],
  },
];

const SEED_COMPARE_PLAN = {
  decision_mode: 'compare',
  core_entity: '显卡',
  options: [
    { label: 'A卡', expanded: 'AMD Radeon 显卡' },
    { label: 'N卡', expanded: '英伟达 NVIDIA RTX 显卡' },
  ],
  queries: ['AMD Radeon 显卡 后悔 踩坑', 'AMD Radeon 显卡 缺点 真实体验', '英伟达 NVIDIA RTX 显卡 后悔 踩坑', '英伟达 NVIDIA RTX 显卡 缺点 真实体验'],
  exclude_noise: ['矿卡', '二手', '捡漏'],
};

const SEED_COMPARE_CARDS = [
  {
    n: 1, evidence_id: 'P1_S1', source_id: 'P1', option: 'A卡',
    title: 'A 卡更新驱动后黑屏，光追也不稳', url: 'https://www.zhihu.com/question/880001/answer/1',
    source_type: 'zhihu', source_kind: 'zhihu_argument',
    quote: '更新完驱动直接黑屏，重装两次才好，光追一开帧数掉得厉害。',
    content_text: '更新完驱动直接黑屏，重装两次才好，光追一开帧数掉得厉害。后来干脆把光追关了。',
    summary: 'A 卡驱动和光追是真实使用代价。', author: '真实用户', votes: 520, year: 2026,
    created_at: '2026-03-01T10:00:00+08:00', old_warning: false, comments: ['同款，驱动回退才稳定。'],
  },
  {
    n: 2, evidence_id: 'P2_S1', source_id: 'P2', option: 'A卡',
    title: 'A 卡 FSR 画质取舍', url: 'https://www.zhihu.com/question/880002/answer/1',
    source_type: 'zhihu', source_kind: 'zhihu_argument',
    quote: '开 FSR 后画面发糊，暗部细节也丢了，最后还是换回 N 卡。',
    content_text: '开 FSR 后画面发糊，暗部细节也丢了，最后还是换回 N 卡。',
    summary: 'FSR 画质是 A 卡的取舍。', author: '真实用户', votes: 410, year: 2026,
    created_at: '2026-02-01T10:00:00+08:00', old_warning: false, comments: ['FSR 性能档确实糊。'],
  },
  {
    n: 3, evidence_id: 'P3_S1', source_id: 'P3', option: 'N卡',
    title: 'N 卡同价位显存更小，新游戏容易爆', url: 'https://www.zhihu.com/question/990001/answer/1',
    source_type: 'zhihu', source_kind: 'zhihu_argument',
    quote: '同价位只有 8G 显存，新游戏材质一开就爆显存，只能降纹理。',
    content_text: '同价位只有 8G 显存，新游戏材质一开就爆显存，只能降纹理。',
    summary: '同价位 N 卡显存更小。', author: '真实用户', votes: 460, year: 2026,
    created_at: '2026-01-20T10:00:00+08:00', old_warning: false, comments: ['8G 确实紧张。'],
  },
  {
    n: 4, evidence_id: 'P4_S1', source_id: 'P4', option: 'N卡',
    title: 'N 卡 12VHPWR 供电接口踩坑', url: 'https://www.zhihu.com/question/990002/answer/1',
    source_type: 'zhihu', source_kind: 'zhihu_argument',
    quote: '12VHPWR 没插紧，接口烧了，售后说是人为损坏，扯皮很久。',
    content_text: '12VHPWR 没插紧，接口烧了，售后说是人为损坏，扯皮很久。',
    summary: '供电接口是 N 卡的真实风险。', author: '真实用户', votes: 380, year: 2026,
    created_at: '2026-01-10T10:00:00+08:00', old_warning: false, comments: ['一定要插到底。'],
  },
];

const SEED_COMPARE_REGRET = [
  { id: 'p1', option: 'A卡', title: '驱动和光追更折腾', detail: 'A 卡更新驱动黑屏，光追也不稳 [1]。', citations: [1], evidence_ids: ['P1_S1'], support_reason: '原句直接描述驱动翻车。', user_match: 'hit', match_reason: '你主要玩光追 3A' },
  { id: 'p2', option: 'A卡', title: 'FSR 画质取舍', detail: '开 FSR 后画质发糊，最后还是换卡 [2]。', citations: [2], evidence_ids: ['P2_S1'], support_reason: '原句描述 FSR 画质代价。', user_match: 'uncertain', match_reason: '你还没确认能否接受 FSR' },
  { id: 'p3', option: 'N卡', title: '同价位显存更小', detail: 'N 卡同价位只有 8G 显存，新游戏容易爆 [3]。', citations: [3], evidence_ids: ['P3_S1'], support_reason: '原句直接描述显存不足。', user_match: 'hit', match_reason: '你主要玩光追 3A' },
  { id: 'p4', option: 'N卡', title: '12VHPWR 供电风险', detail: '供电接口没插紧会烧，售后扯皮 [4]。', citations: [4], evidence_ids: ['P4_S1'], support_reason: '原句描述供电接口翻车。', user_match: 'avoided', match_reason: '你确认电源 850W 够用' },
];

const SEED_COMPARE_COST_A = {
  money: '换卡折价约 800–1,500 元', time: '驱动折腾约 2 个晚上', effort: '回退驱动、调光追、排查黑屏',
  notes: '按公开经历和二手折价区间整理，需自行核实。',
  money_evidence: { evidence_ids: ['P1_S1'], support_reason: '原句提到换卡和重装。', user_match: 'hit', match_reason: '你主要玩光追 3A' },
  time_evidence: { evidence_ids: ['P1_S1'], support_reason: '原句提到重装两次。', user_match: 'hit', match_reason: '你主要玩光追 3A' },
  effort_evidence: { evidence_ids: ['P2_S1'], support_reason: '原句提到 FSR 画质取舍。', user_match: 'uncertain', match_reason: '还没确认能否接受' },
};
const SEED_COMPARE_COST_N = {
  money: '同价位溢价约 1,000 元', time: '显存不够要降纹理，约 1 小时/游戏', effort: '查供电、换线、和售后扯皮',
  notes: '按公开经历整理，需自行核实。',
  money_evidence: { evidence_ids: ['P3_S1'], support_reason: '原句提到同价位显存小。', user_match: 'hit', match_reason: '你主要玩光追 3A' },
  time_evidence: { evidence_ids: ['P3_S1'], support_reason: '原句提到降纹理。', user_match: 'hit', match_reason: '你主要玩光追 3A' },
  effort_evidence: { evidence_ids: ['P4_S1'], support_reason: '原句提到供电接口售后。', user_match: 'avoided', match_reason: '你确认电源 850W 够用' },
};


const SEED_REGRET = [
  {
    id: 'p1',
    option: '',
    title: '猫毛和长发会缠主刷，清理频率比宣传高',
    detail: '长测用户八个月里平均三周拆一次主刷，用剪刀清理大概十分钟。[1]',
    citations: [1],
    evidence_ids: ['P1_S1'],
    support_reason: '原句直接给出了拆主刷的频率和耗时。',
    user_match: 'hit',
    match_reason: '你确认家里有长毛猫',
  },
  {
    id: 'p2',
    option: '',
    title: '拖布和基站容易闷出味道',
    detail: '拖布不及时晾干会发闷，基站清洗盘两个月不刷就会发霉。[2]',
    citations: [2],
    evidence_ids: ['P2_C1'],
    support_reason: '评论原句描述了清洗盘发霉。',
    user_match: 'hit',
    match_reason: '你租房只能用水箱，清洗频率会更高',
  },
  {
    id: 'p3',
    option: '',
    title: '边角和家具腿附近仍需人工补扫',
    detail: '贴边清扫更多是宣传口径，沙发腿和墙角还是要自己补。[1][3]',
    citations: [1, 3],
    evidence_ids: ['P1_S1', 'P3_S1'],
    support_reason: '两处原句都提到边角需要人工补。',
    user_match: 'uncertain',
    match_reason: '你家地面材质还需要你核对',
  },
  {
    id: 'p4',
    option: '',
    title: '耗材与额外清洁时间会把总成本抬高',
    detail: '主刷、滤网、拖布和基站清洁都是持续支出，标价里看不出来。[1][3]',
    citations: [1, 3],
    evidence_ids: ['P1_S1', 'P3_S1'],
    support_reason: '原句列出主刷、滤网和基站清洁的持续成本。',
    user_match: 'avoided',
    match_reason: '你确认每周能留出清洁时间',
  },
];

/* Real vacuum review-style title reported by the v0.4 UI audit. The backend
   review classifier will filter/flag these, but if one reaches the client the
   title must never pose as a genuine regret post; the card still renders with
   a neutral fallback title. Enabled only with ?reviewtitle=1. */
const SEED_REVIEW_TITLE_CARD = {
  n: 9,
  evidence_id: 'P9_S1',
  source_id: 'P9',
  option: '',
  title: '科沃斯T90S Pro扫地机器人深度体验报告|扫拖机器人为什么首选滚筒洗地?科沃斯的滚筒强在哪? - 知乎',
  url: 'https://www.zhihu.com/question/612345678/answer/2100000001',
  source_type: 'zhihu',
  source_kind: 'zhihu_argument',
  quote: '基站清洗盘还是要自己拆下来刷，滚筒自清洁只是把脏东西集中到一处。',
  content_text:
    '用了一个月，滚筒自清洁确实省事，拖布不用天天手洗。但基站清洗盘还是要自己拆下来刷，滚筒自清洁只是把脏东西集中到一处。边角和沙发腿附近仍然要人工补，别把宣传口径当成完整答案。',
  summary: '长测一个月：滚筒自清洁省事，但基站清洗盘、边角和补扫仍要人做。',
  author: '真实用户',
  votes: 320,
  year: 2026,
  created_at: '2026-02-12T10:00:00+08:00',
  old_warning: false,
  comments: ['同款，清洗盘不刷真的有味。'],
};

const SEED_DATASET = {
  total: 42,
  regret_ratio: 0.62,
  avg_exit_cost_cny: 980,
  quotes: ['买了八个月，最烦的是拆主刷。', '拖布味道比扫地本身更劝退。'],
};

const SEED_DATASET_EMPTY = {
  total: 0,
  regret_ratio: 0,
  avg_exit_cost_cny: 0,
  quotes: [],
};

const SEED_EXIT_COST = {
  money: '约 ¥900–1,600',
  time: '每周 20–40 分钟清理维护',
  effort: '每月拆洗主刷、每周刷基站、晾晒拖布，地图丢失时重新建图',
  notes: '金额来自公开长测与二手行情区间，不是本站统计；具体以购买价、耗材和当地回收价为准，需自行核实。',
  money_evidence: { evidence_ids: ['P3_S1'], support_reason: '原句提到耗材和基站清洁的持续成本。', user_match: 'uncertain', match_reason: '还要按你的购买价核对' },
  time_evidence: { evidence_ids: ['P1_S1'], support_reason: '原句给出三周拆一次、约十分钟。', user_match: 'hit', match_reason: '你确认家里有长毛猫' },
  effort_evidence: { evidence_ids: ['P2_C1'], support_reason: '评论原句提到清洗盘要刷。', user_match: 'hit', match_reason: '你租房只能用水箱' },
};

const SEED_HOT = [
  {
    id: 'feedback:robot-vacuum',
    title: '扫地机器人｜真实回访',
    url: 'https://www.zhihu.com/question/612345678',
    summary: '用了 8 个月，猫毛、拖布和耗材是主要负担。',
    kind: 'hot',
    category: 'feedback',
    decision_hint: '真实反馈 / 耗材',
  },
  {
    id: 'feedback:yola-x5',
    title: '由利 Yola X5｜真实回访',
    url: 'https://www.zhihu.com/question/612345678/answer/1987654321',
    summary: '耗材约 300，二手折价约 600。',
    kind: 'hot',
    category: 'feedback',
    decision_hint: '真实反馈 / 折价',
  },
  {
    id: 'feedback:washer',
    title: '洗地机｜真实回访',
    url: 'https://www.zhihu.com/question/555555555',
    summary: '不后悔的人：当场处理掉在地上的饭，比等扫地机快。',
    kind: 'hot',
    category: 'feedback',
    decision_hint: '真实反馈 / 场景',
  },
  {
    id: 'hot:purchase-robot',
    title: '想买由利 Yola X5 扫地机器人，家里有猫，值不值得？',
    url: 'https://www.zhihu.com/question/612345678',
    summary: '预算三千，主要想解决猫毛和每天扫地的十分钟。',
    kind: 'hot',
    category: 'purchase',
    decision_hint: '猫毛 / 耗材 / 边角',
  },
  {
    id: 'hot:purchase-car',
    title: '预算二十万，要不要现在买第一辆车？',
    url: 'https://www.zhihu.com/question/577777777',
    summary: '通勤单程十八公里，地铁要换两次，停车位每月六百。',
    kind: 'hot',
    category: 'purchase',
    decision_hint: '通勤 / 停车 / 折旧',
  },
  {
    id: 'hot:career-master',
    title: '30 岁想辞职读研，值不值得？',
    url: 'https://www.zhihu.com/question/566666666',
    summary: '存款够两年，但担心毕业后年龄和岗位都变了。',
    kind: 'hot',
    category: 'career',
    decision_hint: '收入中断 / 机会成本',
  },
  {
    id: 'hot:career-city',
    title: '要不要从大厂回二线城市生活？',
    url: 'https://www.zhihu.com/question/555555555',
    summary: '父母年纪大了，房价低一半，但工作机会也少一半。',
    kind: 'hot',
    category: 'career',
    decision_hint: '房价 / 工作机会 / 家人',
  },
  {
    id: 'hot:tech-gpu',
    title: '想换显卡玩还没发售的 GTA6，现在买 N 卡还是等 A 卡？',
    url: 'https://www.zhihu.com/question/544444444',
    summary: '现在的卡还能用，但担心新游戏发布后带不动。',
    kind: 'hot',
    category: 'tech',
    decision_hint: '规格 / 驱动 / 掉价',
  },
  {
    id: 'hot:tech-nas',
    title: '自建 NAS 还是继续买网盘会员？',
    url: 'https://www.zhihu.com/question/533333333',
    summary: '照片和素材越来越多，网盘限速，自建又怕维护。',
    kind: 'hot',
    category: 'tech',
    decision_hint: '硬盘 / 电费 / 维护',
  },
  {
    id: 'hot:life-cat',
    title: '租房养猫，要不要先买齐智能家电？',
    url: 'https://www.zhihu.com/question/522222222',
    summary: '四十平，房东不让改硬装，搬家时东西越多越麻烦。',
    kind: 'hot',
    category: 'life',
    decision_hint: '搬家 / 猫毛 / 闲置',
  },
  {
    id: 'hot:life-move',
    title: '要不要为了工作搬去另一个城市？',
    url: 'https://www.zhihu.com/question/511111111',
    summary: '新机会涨薪三成，但对象的工作和租房都要重来。',
    kind: 'hot',
    category: 'life',
    decision_hint: '房租 / 通勤 / 社交',
  },
  {
    id: 'evergreen:worth-it',
    title: '扫地机器人到底值不值得买？',
    url: 'https://www.zhihu.com/question/444444444',
    summary: '先看每天能帮你省什么，再看你要为它做什么。',
    kind: 'evergreen',
    decision_hint: '决策入门',
  },
  {
    id: 'evergreen:phone',
    title: '想换新手机，但旧的还能用',
    url: 'https://www.zhihu.com/question/433333333',
    summary: '电池和存储先撑不住的时候，才是真的该换。',
    kind: 'evergreen',
    decision_hint: '换机周期',
  },
  {
    id: 'evergreen:gym',
    title: '冲动办了健身年卡怎么办？',
    url: 'https://www.zhihu.com/question/422222222',
    summary: '先把去一次的成本算清楚，再决定要不要续。',
    kind: 'evergreen',
    decision_hint: '沉没成本',
  },
];

const SEED_FEEDBACK = [
  {
    id: 'seed-feedback-1',
    topic: '扫地机器人',
    decision_summary: '给有猫的家里买一台扫拖机器人',
    verdict: 'regret_heavy',
    usage_duration: '8 个月',
    actual_exit_cost_cny: 1500,
    exit_cost_detail: '转卖亏 900，耗材和维修 600',
    hit_regret_points: ['猫毛和长发会缠主刷', '拖布和基站容易闷出味道'],
    complaint_text:
      '猫毛缠主刷比想象中严重，三周拆一次；拖布不晾就发闷。地面浮毛是少了，但每周多了一项清理机器的家务。后来二手卖掉，算上耗材差不多亏一千五。',
    created_at: daysAgo(6),
  },
  {
    id: 'seed-feedback-2',
    topic: '由利 Yola X5',
    decision_summary: '预算三千，想改善出租屋的猫毛和地面浮毛',
    verdict: 'regret_mild',
    usage_duration: '5 个月',
    actual_exit_cost_cny: 900,
    exit_cost_detail: '耗材约 300，二手折价约 600',
    hit_regret_points: ['拖布和基站容易闷出味道', '耗材与维修会把总成本抬高'],
    complaint_text:
      '整体能用，每天跑一次确实干净些。最烦的是拖布和基站清洗盘，不刷就有味。滤网换得比页面写的快。买之前以为解放双手，实际只是把扫地换成清理机器。',
    created_at: daysAgo(14),
  },
  {
    id: 'seed-feedback-3',
    topic: '洗地机',
    decision_summary: '厨房和客厅局部清洁，选洗地机还是扫地机器人',
    verdict: 'worth_it',
    usage_duration: '1 年',
    actual_exit_cost_cny: 0,
    exit_cost_detail: '没有转卖，耗材一年约 200',
    hit_regret_points: [],
    complaint_text:
      '我没后悔。家里有小孩，吃饭掉一地，洗地机当场处理更快。扫地机器人也有，但厨房还是洗地机顺手。缺点是要自己推，但比蹲下来擦强。',
    created_at: daysAgo(22),
  },
  {
    id: 'seed-feedback-4',
    topic: '扫地机器人',
    decision_summary: '租房四十平，买带基站的扫拖一体机',
    verdict: 'regret_heavy',
    usage_duration: '3 个月',
    actual_exit_cost_cny: 1200,
    exit_cost_detail: '退货折损和搬运 1200',
    hit_regret_points: ['边角和家具腿附近仍需人工补扫'],
    complaint_text:
      '基站太占地方，房东不让改上下水，每次手动加水。搬家的那天最崩溃，机器没坏，人先累了。小户型还是先量尺，再想清楚要不要基站。',
    created_at: daysAgo(31),
  },
];

function daysAgo(days) {
  return new Date(Date.now() - days * 86400000).toISOString();
}

function loadStore() {
  let stored = null;
  try {
    const raw = sessionStorage.getItem(MOCK_STORE_KEY);
    stored = raw ? JSON.parse(raw) : null;
  } catch {
    stored = null;
  }
  const forcedQuotaRaw = MOCK_PARAMS.get('quota');
  const forcedQuota = forcedQuotaRaw === null || forcedQuotaRaw === '' ? NaN : Number(forcedQuotaRaw);
  const initialRemaining = Number.isFinite(forcedQuota) && forcedQuota >= 0 ? Math.floor(forcedQuota) : 2;
  const store =
    stored && typeof stored === 'object'
      ? stored
      : {
          quota: { remaining: initialRemaining, limit: 2 },
          decisions: [],
          feedback: [],
          seq: 1,
          auth: {
            oauthEnabled: MOCK_PARAMS.get('oauth') === '1',
            loggedIn: MOCK_PARAMS.get('logged') === '1',
          },
        };
  if (!store.quota || typeof store.quota !== 'object') store.quota = { remaining: initialRemaining, limit: 2 };
  store.quota.limit = 2;
  if (MOCK_PARAMS.has('quota') && Number.isFinite(forcedQuota) && forcedQuota >= 0) {
    store.quota.remaining = Math.floor(forcedQuota);
  }
  if (!Array.isArray(store.decisions)) store.decisions = [];
  if (!Array.isArray(store.feedback)) store.feedback = [];
  if (!store.auth) {
    store.auth = {
      oauthEnabled: MOCK_PARAMS.get('oauth') === '1',
      loggedIn: MOCK_PARAMS.get('logged') === '1',
    };
  }
  if (MOCK_PARAMS.has('oauth')) store.auth.oauthEnabled = MOCK_PARAMS.get('oauth') === '1';
  if (MOCK_PARAMS.has('logged')) store.auth.loggedIn = MOCK_PARAMS.get('logged') === '1';
  return store;
}

const store = loadStore();

function saveStore() {
  store.decisions = store.decisions.slice(-MOCK_MAX_DECISIONS);
  store.feedback = store.feedback.slice(-MOCK_MAX_FEEDBACK);
  try {
    sessionStorage.setItem(MOCK_STORE_KEY, JSON.stringify(store));
  } catch {
    try {
      store.decisions = store.decisions.map((decision) => ({ ...decision, payload: null }));
      sessionStorage.setItem(MOCK_STORE_KEY, JSON.stringify(store));
    } catch {
      /* demo storage is best-effort */
    }
  }
}

/* ---------------------------------------------------------------------------
   Response helpers
   --------------------------------------------------------------------------- */

function jsonResponse(status, payload, delay = 180, signal) {
  return sleep(delay, signal).then(
    () =>
      new Response(JSON.stringify(payload), {
        status,
        headers: { 'Content-Type': 'application/json; charset=utf-8', 'Cache-Control': 'no-store' },
      }),
  );
}

function sleep(ms, signal) {
  return new Promise((resolve, reject) => {
    if (signal && signal.aborted) {
      reject(new DOMException('Aborted', 'AbortError'));
      return;
    }
    let timer = null;
    const onAbort = () => {
      if (timer) clearTimeout(timer);
      signal.removeEventListener('abort', onAbort);
      reject(new DOMException('Aborted', 'AbortError'));
    };
    timer = setTimeout(() => {
      if (signal) signal.removeEventListener('abort', onAbort);
      resolve();
    }, ms);
    if (signal) signal.addEventListener('abort', onAbort, { once: true });
  });
}

function sseResponse(steps, signal) {
  const encoder = new TextEncoder();
  let closed = false;
  let controllerRef = null;
  const timers = [];

  const cleanup = () => {
    while (timers.length) clearTimeout(timers.pop());
  };
  const onAbort = () => {
    if (closed) return;
    closed = true;
    cleanup();
    if (signal) signal.removeEventListener('abort', onAbort);
    if (controllerRef) {
      try {
        controllerRef.error(new DOMException('Mock stream aborted', 'AbortError'));
      } catch {
        /* stream already closed */
      }
    }
  };

  if (signal) {
    if (signal.aborted) onAbort();
    else signal.addEventListener('abort', onAbort, { once: true });
  }

  const stream = new ReadableStream({
    start(controller) {
      controllerRef = controller;
      if (closed) {
        try {
          controller.error(new DOMException('Aborted', 'AbortError'));
        } catch {
          /* ignore */
        }
        return;
      }
      let elapsed = 0;
      for (const step of steps) {
        elapsed += Math.max(0, Number(step.delay) || 0);
        timers.push(
          setTimeout(() => {
            if (closed) return;
            if (step.event === '#close') {
              closed = true;
              cleanup();
              if (signal) signal.removeEventListener('abort', onAbort);
              try {
                controller.close();
              } catch {
                /* ignore */
              }
              return;
            }
            try {
              controller.enqueue(
                encoder.encode(`event: ${step.event}\ndata: ${JSON.stringify(step.data === undefined ? null : step.data)}\n\n`),
              );
            } catch {
              closed = true;
              cleanup();
            }
          }, elapsed),
        );
      }
    },
    cancel() {
      closed = true;
      cleanup();
      if (signal) signal.removeEventListener('abort', onAbort);
    },
  });

  return new Response(stream, {
    status: 200,
    headers: {
      'Content-Type': 'text/event-stream; charset=utf-8',
      'Cache-Control': 'no-store',
      'X-Accel-Buffering': 'no',
      'X-Decision-ID': 'mock',
    },
  });
}

function quotaPayload(mode) {
  return {
    mode,
    remaining: store.quota.remaining,
    limit: store.quota.limit,
  };
}

function currentMode(hasKey) {
  return hasKey ? 'byok' : 'free';
}

function findDecision(id) {
  return store.decisions.find((decision) => decision.id === id) || null;
}

function createDecision(text, source) {
  const id = 'mock-' + Date.now().toString(36) + '-' + store.seq;
  store.seq += 1;
  const decision = {
    id,
    text,
    source,
    status: 'clarifying',
    outcome: null,
    created_at: new Date().toISOString(),
    charged: false,
    feedbackSubmitted: false,
    payload: null,
    messages: [],
  };
  store.decisions.push(decision);
  saveStore();
  return decision;
}

function buildClarifyQuestions(text, source) {
  if (/显卡|A卡|N卡|GTA6|RTX|AMD/i.test(String(text || ''))) {
    return [
      { id: 'q1', text: '你主要玩光追 3A，还是竞技网游？', chips: ['光追 3A', '竞技网游', '两者都玩', '还会做 AI/渲染'], allow_extra: true },
      { id: 'q2', text: '你现在的电源和机箱够上这张卡吗？', chips: ['850W 够用', '电源要换', '机箱限长不确定', '还没量过'], allow_extra: true },
      { id: 'q3', text: '选 A 还是 N，你更怕哪种后悔？', chips: ['A 卡掉驱动', 'N 卡显存小', '买早了掉价', '等太久没卡用'], allow_extra: true },
    ];
  }
  return [
    {
      id: 'q1',
      text: '你家地面和居住情况更接近哪种？',
      chips: ['全屋硬地板', '地毯和硬地板都有', '有猫有狗，毛发多', '租的房子，面积不大'],
      allow_extra: true,
    },
    {
      id: 'q2',
      text: '你最想让机器替你解决什么？',
      chips: ['每天地面浮毛', '拖地和洗拖布', '床底沙发底积灰', '只是想少干点家务'],
      allow_extra: true,
    },
    {
      id: 'q3',
      text: source === 'zhihu' || text.includes('Yola') || text.includes('由利')
        ? '如果一年后后悔，你猜最可能因为哪件事？'
        : '如果一年后后悔，你猜最可能因为什么？',
      chips: ['清理机器比扫地还累', '耗材和维修超预算', '边角扫不干净', '用两个月就闲置'],
      allow_extra: true,
    },
  ];
}

function buildSearchPayload(options = {}) {
  if (options.empty) {
    return {
      cards: [],
      regret: [],
      optionRegrets: [],
      plan: { decision_mode: 'buy_or_not', core_entity: '扫地机器人', options: [] },
      summary: '',
      exitCost: null,
      dataset: { ...SEED_DATASET_EMPTY, quotes: [] },
    };
  }
  const text = String(options.text || '');
  if (/显卡|A卡|N卡|GTA6|RTX|AMD/i.test(text)) {
    return {
      cards: SEED_COMPARE_CARDS.map((card) => ({ ...card, highlight_quote: card.quote, comments: [...card.comments] })),
      regret: SEED_COMPARE_REGRET.map((point) => ({ ...point, citations: [...point.citations], evidence_ids: [...point.evidence_ids] })),
      optionRegrets: [
        { option: { label: 'A卡', expanded: 'AMD Radeon 显卡' }, regret_points: SEED_COMPARE_REGRET.filter((point) => point.option === 'A卡').map((point) => ({ ...point, citations: [...point.citations], evidence_ids: [...point.evidence_ids] })), regret_cost: { ...SEED_COMPARE_COST_A }, card_ns: [1, 2] },
        { option: { label: 'N卡', expanded: '英伟达 NVIDIA RTX 显卡' }, regret_points: SEED_COMPARE_REGRET.filter((point) => point.option === 'N卡').map((point) => ({ ...point, citations: [...point.citations], evidence_ids: [...point.evidence_ids] })), regret_cost: { ...SEED_COMPARE_COST_N }, card_ns: [3, 4] },
      ],
      plan: { ...SEED_COMPARE_PLAN, options: [...SEED_COMPARE_PLAN.options], queries: [...SEED_COMPARE_PLAN.queries], exclude_noise: [...SEED_COMPARE_PLAN.exclude_noise] },
      summary: '选 A 卡最可能后悔驱动和光追折腾；选 N 卡最可能后悔同价位显存小和供电接口。',
      exitCost: { ...SEED_COMPARE_COST_A },
      dataset: { ...SEED_DATASET, quotes: Array.isArray(SEED_DATASET.quotes) ? [...SEED_DATASET.quotes] : [] },
    };
  }
  const mostlyAvoided = Boolean(options.mostlyAvoided);
  const regret = SEED_REGRET.map((point, index) => {
    const clone = { ...point, citations: [...point.citations], evidence_ids: [...point.evidence_ids] };
    if (mostlyAvoided && index > 0) {
      clone.user_match = 'avoided';
      clone.match_reason = '你确认这项可以接受，已划掉';
    }
    return clone;
  });
  const cards = SEED_CARDS.slice(0, 3).map((card) => ({
    ...card,
    quote: card.quote,
    highlight_quote: card.quote,
    comments: [...card.comments],
  }));
  if (options.reviewTitle) {
    cards.push({ ...SEED_REVIEW_TITLE_CARD, highlight_quote: SEED_REVIEW_TITLE_CARD.quote, comments: [...SEED_REVIEW_TITLE_CARD.comments] });
  }
  return {
    cards,
    regret,
    optionRegrets: [],
    plan: { decision_mode: 'buy_or_not', core_entity: '扫地机器人', options: [] },
    summary: mostlyAvoided
      ? '建议谨慎购买，这些风险不小，别急着下单。'
      : '按你给的条件，清理和耗材是主要反悔代价；已把按你条件可避开的项折叠。',
    exitCost: { ...SEED_EXIT_COST },
    dataset: {
      ...SEED_DATASET,
      quotes: Array.isArray(SEED_DATASET.quotes) ? [...SEED_DATASET.quotes] : [],
    },
  };
}

function buildSearchSteps(decision, hasKey) {
  const payload = decision.payload || buildSearchPayload({ text: decision.text });
  const mode = currentMode(hasKey);
  const steps = [];
  const push = (delay, event, data) => steps.push({ delay, event, data });

  push(40, 'meta', {
    decision_id: decision.id,
    mode,
    quota_remaining: store.quota.remaining,
    cache_hit: false,
  });
  push(30, 'plan', payload.plan);
  push(30, 'summary', { summary: payload.summary, decision_mode: payload.plan.decision_mode });
  push(60, 'stage', {
    stage: 'dataset',
    status: 'running',
    label: '真实反馈库',
    detail: '按主题查本站反馈与后悔点',
  });
  push(200, 'dataset', payload.dataset);
  push(180, 'stage', {
    stage: 'dataset',
    status: 'done',
    label: '真实反馈库',
    detail: `命中 ${payload.dataset.total} 条真实反馈`,
  });
  push(60, 'stage', {
    stage: 'zhihu',
    status: 'running',
    label: '知乎体验',
    detail: '检索长测、翻车与售后回答',
  });
  push(520, 'stage', {
    stage: 'zhihu',
    status: 'done',
    label: '知乎体验',
    detail: payload.cards.length ? '筛出 2 条知乎原句，1 条来自评论区' : '没有找到可引用的原句',
  });
  push(40, 'evidence', { cards: payload.cards });
  push(60, 'stage', {
    stage: 'global',
    status: 'running',
    label: '外站反馈',
    detail: '补充海外长测与官方耗材说明',
  });
  push(340, 'stage', {
    stage: 'global',
    status: 'done',
    label: '外站反馈',
    detail: payload.cards.length ? '补入 1 条外站原句，去重后保留 3 条' : '没有找到合格的外站原句',
  });
  push(50, 'stage', {
    stage: 'compose',
    status: 'running',
    label: '归纳后悔点',
    detail: '只归纳证据里出现过的坑',
  });
  push(260, 'regret', { points: payload.regret });
  push(60, 'exit_cost', payload.exitCost);
  push(90, 'stage', {
    stage: 'compose',
    status: 'done',
    label: '归纳后悔点',
    detail: `归纳出 ${payload.regret.length} 个后悔点${payload.regret.length ? '，全部带引用' : ''}`,
  });
  push(50, 'stage', {
    stage: 'verify',
    status: 'running',
    label: '核对引用',
    detail: '检查 [n] 是否指向真实卡片',
  });
  push(200, 'stage', {
    stage: 'verify',
    status: 'done',
    label: '核对引用',
    detail: payload.cards.length
      ? `${payload.cards.length} 条证据、${payload.regret.length} 个后悔点引用有效`
      : '没有可引用的证据，按真实空结果返回',
  });
  push(110, 'done', {
    decision_id: decision.id,
    evidence_count: payload.cards.length,
    cache_hit: false,
    elapsed_ms: 2360,
    llm_calls: 3,
    zhihu_calls: 3,
    quota_remaining: store.quota.remaining,
    decision_mode: payload.plan.decision_mode,
    options: payload.plan.options,
    option_regrets: payload.optionRegrets,
    summary: payload.summary,
    verification: { supported: payload.regret.length, partial: 0, unsupported: 0, gap_search_used: false },
  });
  push(30, '#close');
  return steps;
}

const CORRECTION_RULES = [
  { re: /电源|850W|供电/i, label: '电源' },
  { re: /基站|清洗盘/i, label: '基站清洗' },
  { re: /拖布|轮换/i, label: '拖布' },
  { re: /猫毛|长毛猫|掉毛/i, label: '猫毛' },
  { re: /边角|补扫|人工补/i, label: '边角补扫' },
  { re: /耗材|滤网|预算/i, label: '耗材' },
];

function detectCorrection(message) {
  const text = String(message || '');
  const handled = /(查过|确认|够用|接受|没问题|每周|有三块|会刷|别再说|不用再|已经|可以划掉|能接受|别再重复)/.test(text);
  if (!handled) return null;
  const rule = CORRECTION_RULES.find((item) => item.re.test(text));
  return rule ? rule.label : '这一点';
}

function simulateReply(decisionText, message, round) {
  const domain = /显卡|A卡|N卡|GTA6|RTX|AMD|光追|显存/i.test(`${decisionText} ${message}`);
  const correction = detectCorrection(message);
  if (domain) {
    if (correction) {
      return {
        reply:
          `好，${correction}这条我记下了，后面不再拿它劝你。剩下值得核对的是 A 卡驱动和光追折腾 [1]，` +
          '以及 N 卡同价位显存更小 [3]。你更怕哪一种？',
        citations: [1, 3],
        suggestions: ['那显存我该选多大？', 'A 卡驱动现在还严重吗？', '先别下单，我再核对 12VHPWR'],
      };
    }
    if (round === 1) {
      return {
        reply:
          '你更在意光追画质还是显存余量？A 卡驱动和光追折腾是原句里的真实代价 [1]，' +
          'N 卡同价位显存小也是 [3]。先说你的优先级，我再按证据追问。',
        citations: [1, 3],
        suggestions: ['我更在意光追画质', '我更怕显存不够', 'A 卡和 N 卡哪个掉价快？'],
      };
    }
    return {
      reply:
        `第 ${round} 轮记下了。按现有两条证据，A 卡的代价是驱动和光追折腾 [1]，N 卡是显存更小 [3]。` +
        '你更怕哪一边，我就只顺着那边追问，不重复已经说清的坑。',
      citations: [1, 3],
      suggestions:
        round % 2 === 0
          ? ['我还是想买 N 卡', '那 A 卡驱动问题能接受吗？', '先别买，等 GTA6 发布再看']
          : ['我更怕显存不够', 'A 卡掉驱动能退换吗？', '那还是等新卡发布'],
    };
  }
  if (correction) {
    return {
      reply:
        `好，${correction}这条我记下了，接下来不再重复劝。剩下更现实的是拆洗频率、耗材支出和边角补扫 [1][3]。` +
        '这些里哪一项你已经能接受？',
      citations: [1, 3],
      suggestions: ['拆洗频率我能接受', '耗材预算我算过', '那还是先不买了'],
    };
  }
  if (round === 1) {
    return {
      reply:
        '你担心猫毛和清洁频率，这个很具体。主刷两三周拆一次、拖布要晾干，靠勤快能缓解，但不会消失 [1][2]。' +
        '你更在意每天的时间，还是每月拆洗那一次？',
      citations: [1, 2],
      suggestions: ['基站我每周刷', '拖布我有三块轮换', '边角我接受人工补'],
    };
  }
  if (round === 2) {
    return {
      reply:
        '按证据看，最现实的是拆洗频率、耗材和边角补扫 [1][3]。你刚才说的我听到了，' +
        '先说说哪一项你最不能接受，我再只围绕它追问。',
      citations: [1, 3],
      suggestions: ['耗材我算过能接受', '边角我接受人工补', '那还是先不买了'],
    };
  }
  return {
    reply:
      `第 ${round} 轮记下了。按现有证据，拆洗时间、耗材和边角补扫仍是主要代价 [1][3]；` +
      '你可以挑一个最想再确认的点，或者直接收口。',
    citations: [1, 3],
    suggestions:
      round % 2 === 0
        ? ['那就不买了', '还是决定冲', '我再去核对一下耗材']
        : ['拆洗频率我能接受', '耗材预算我算过', '还是先不买'],
  };
}

function buildSimulateSteps(decision, round, message, hasKey) {
  const { reply, citations, suggestions } = simulateReply(decision.text, message, round);
  const steps = [];
  const mode = currentMode(hasKey);
  steps.push({
    delay: 50,
    event: 'meta',
    data: { decision_id: decision.id, round, mode, quota_remaining: store.quota.remaining },
  });
  const chars = Array.from(reply);
  for (let index = 0; index < chars.length; index += 3) {
    steps.push({
      delay: 16,
      event: 'token',
      data: { token: chars.slice(index, index + 3).join('') },
    });
  }
  steps.push({
    delay: 70,
    event: 'done',
    data: {
      round,
      reply,
      citations_done: citations,
      citations,
      suggestions,
      quota_remaining: store.quota.remaining,
    },
  });
  steps.push({ delay: 20, event: '#close' });
  return steps;
}

function archiveFor(decision, includeDetail = true) {
  const payload = decision.payload;
  const archive = {
    id: decision.id,
    decision_text: decision.text,
    source: decision.source,
    status: decision.status,
    outcome: decision.outcome,
    created_at: decision.created_at,
    evidence_count: payload ? payload.cards.length : 0,
    feedback_submitted: Boolean(decision.feedbackSubmitted),
  };
  if (includeDetail) {
    archive.evidence = payload ? payload.cards : [];
    archive.regret_points = payload ? payload.regret : [];
    archive.exit_cost = payload ? payload.exitCost : null;
    archive.messages = Array.isArray(decision.messages) ? decision.messages : [];
  }
  return archive;
}

function allFeedback() {
  return [...SEED_FEEDBACK, ...store.feedback];
}

function feedbackStats() {
  const items = allFeedback();
  const regretCount = items.filter((item) => item.verdict === 'regret_heavy' || item.verdict === 'regret_mild').length;
  const costs = items
    .map((item) => Number(item.actual_exit_cost_cny))
    .filter((value) => Number.isFinite(value) && value >= 0);
  return {
    total: items.length,
    regret_ratio: items.length ? Number((regretCount / items.length).toFixed(4)) : 0,
    avg_exit_cost_cny: costs.length ? Math.round(costs.reduce((sum, value) => sum + value, 0) / costs.length) : 0,
  };
}

function filterFeedback(query, verdict, limit) {
  const q = String(query || '').trim().toLowerCase();
  let items = allFeedback();
  if (verdict) items = items.filter((item) => item.verdict === verdict);
  if (q) {
    items = items.filter((item) =>
      [item.topic, item.decision_summary, item.complaint_text, ...(item.hit_regret_points || [])]
        .join(' ')
        .toLowerCase()
        .includes(q),
    );
  }
  items = items
    .slice()
    .sort((a, b) => new Date(b.created_at || 0) - new Date(a.created_at || 0))
    .slice(0, Math.max(1, Math.min(100, Number(limit) || 30)));
  return items;
}

function validateFeedback(body) {
  if (!body || typeof body !== 'object') return '请求体为空。';
  if (!String(body.topic || '').trim()) return '主题不能为空。';
  if (!['regret_heavy', 'regret_mild', 'worth_it'].includes(body.verdict)) return '结果取值不合法。';
  if (!String(body.complaint_text || '').trim()) return '大实话不能为空。';
  return '';
}

/* ---------------------------------------------------------------------------
   API router
   --------------------------------------------------------------------------- */

function headerValue(headers, name) {
  return headers.get(name) || headers.get(name.toLowerCase()) || '';
}

async function handleMockFetch(input, init = {}) {
  const url = new URL(input instanceof Request ? input.url : String(input), window.location.href);
  if (!url.pathname.startsWith('/api/v1/')) {
    if (url.origin === window.location.origin) {
      return realFetch(input, init);
    }
    throw new TypeError('Mock mode blocks external network requests.');
  }

  const method = String((init && init.method) || (input instanceof Request ? input.method : 'GET')).toUpperCase();
  const headers = new Headers(
    (init && init.headers) || (input instanceof Request ? input.headers : undefined),
  );
  const keyHeader = headerValue(headers, 'X-DeepSeek-Key');
  let bodyText = '';
  if (init && typeof init.body === 'string') bodyText = init.body;
  let body = {};
  if (bodyText) {
    try {
      body = JSON.parse(bodyText);
    } catch {
      return jsonResponse(400, { code: 'bad_json', message: '请求体不是合法 JSON。' }, 40, init.signal);
    }
  }

  window.__FZS_MOCK__.requestLog.push({
    method,
    path: url.pathname,
    at: Date.now(),
    hasKeyHeader: Boolean(keyHeader),
    keyInBody: Boolean(keyHeader && bodyText.includes(keyHeader)),
    keyInUrl: Boolean(keyHeader && url.href.includes(keyHeader)),
    bodyKeys: body && typeof body === 'object' ? Object.keys(body) : [],
  });
  if (window.__FZS_MOCK__.requestLog.length > 120) window.__FZS_MOCK__.requestLog.shift();

  const path = url.pathname;
  const hasKey = Boolean(keyHeader);

  if (path === '/api/v1/hot-decisions' && method === 'GET') {
    const failHot = MOCK_PARAMS.get('hotfail') === '1';
    const items = failHot ? SEED_HOT.filter((item) => item.kind === 'evergreen') : SEED_HOT;
    return jsonResponse(
      200,
      {
        items,
        cached: true,
        oauth_enabled: Boolean(store.auth.oauthEnabled),
        degraded: failHot,
      },
      220,
      init.signal,
    );
  }

  if (path === '/api/v1/quota/me' && method === 'GET') {
    return jsonResponse(
      200,
      {
        ...quotaPayload(currentMode(hasKey)),
        daily_global_remaining: 200,
      },
      120,
      init.signal,
    );
  }

  if (path === '/api/v1/auth/me' && method === 'GET') {
    return jsonResponse(
      200,
      {
        logged_in: Boolean(store.auth.loggedIn),
        oauth_enabled: Boolean(store.auth.oauthEnabled),
        uid: store.auth.loggedIn ? '10001' : undefined,
        name: store.auth.loggedIn ? '林一' : undefined,
        avatar_url: '',
      },
      160,
      init.signal,
    );
  }

  if (path === '/api/v1/auth/logout' && method === 'POST') {
    store.auth.loggedIn = false;
    saveStore();
    return jsonResponse(200, { ok: true }, 120, init.signal);
  }

  if (path === '/api/v1/auth/zhihu/login' && method === 'GET') {
    if (!store.auth.oauthEnabled) {
      return jsonResponse(404, { code: 'oauth_disabled', message: '演示模式未启用 OAuth。' }, 80, init.signal);
    }
    store.auth.loggedIn = true;
    saveStore();
    const target = new URL(window.location.href);
    target.searchParams.set('mock', '1');
    target.searchParams.set('oauth', '1');
    target.searchParams.set('logged', '1');
    target.hash = '#/home';
    return Promise.resolve(Response.redirect(target.href, 302));
  }

  if (path === '/api/v1/decisions/clarify' && method === 'POST') {
    const text = String(body.decision_text || '').trim();
    if (!text) {
      return jsonResponse(422, { code: 'invalid_decision', message: '先说一句你在纠结什么。' }, 80, init.signal);
    }
    if (Array.from(text).length > 1000) {
      return jsonResponse(422, { code: 'invalid_decision', message: '决定最多 1000 个字。' }, 80, init.signal);
    }
    const source = ['manual', 'zhihu', 'hot'].includes(body.source) ? body.source : 'manual';
    const decision = createDecision(text, source);
    return jsonResponse(
      200,
      {
        decision_id: decision.id,
        questions: buildClarifyQuestions(text, source),
        matched_collections: [],
        oauth_enabled: Boolean(store.auth.oauthEnabled),
        quota: quotaPayload(currentMode(hasKey)),
      },
      280,
      init.signal,
    );
  }

  const searchMatch = path.match(/^\/api\/v1\/decisions\/([^/]+)\/search$/);
  if (searchMatch && method === 'POST') {
    const decision = findDecision(decodeURIComponent(searchMatch[1]));
    if (!decision) {
      return jsonResponse(404, { code: 'not_found', message: '没有找到这个决定。' }, 100, init.signal);
    }
    if (!decision.charged && !hasKey) {
      if (store.quota.remaining <= 0) {
        return jsonResponse(
          402,
          {
            code: 'free_quota_exceeded',
            remaining: 0,
            message: QUOTA_MESSAGE,
          },
          160,
          init.signal,
        );
      }
      store.quota.remaining -= 1;
      decision.charged = true;
    }
    if (hasKey) decision.charged = true;
    decision.status = 'done';
    if (!decision.payload) {
      decision.payload = buildSearchPayload({
        empty: MOCK_PARAMS.get('empty') === '1',
        reviewTitle: MOCK_PARAMS.get('reviewtitle') === '1',
        mostlyAvoided: MOCK_PARAMS.get('mostlyavoided') === '1',
        text: decision.text,
      });
    }
    saveStore();
    const steps = buildSearchSteps(decision, hasKey);
    return sseResponse(steps, init.signal);
  }

  const simulateMatch = path.match(/^\/api\/v1\/decisions\/([^/]+)\/simulate$/);
  if (simulateMatch && method === 'POST') {
    const decision = findDecision(decodeURIComponent(simulateMatch[1]));
    if (!decision) {
      return jsonResponse(404, { code: 'not_found', message: '没有找到这个决定。' }, 100, init.signal);
    }
    const round = Number(body.round);
    if (!Number.isInteger(round) || round < 1 || round > 10) {
      return jsonResponse(422, { code: 'invalid_round', message: '最多只能聊 10 轮。' }, 80, init.signal);
    }
    const message = String(body.message || '').trim();
    if (!message) {
      return jsonResponse(422, { code: 'invalid_message', message: '消息不能为空。' }, 80, init.signal);
    }
    const replyText = simulateReply(decision.text, message, round);
    if (!Array.isArray(decision.messages)) decision.messages = [];
    decision.messages = decision.messages.filter((item) => Number(item.round) !== round);
    decision.messages.push(
      { role: 'user', content: message, round },
      { role: 'assistant', content: replyText.reply, round, citations: replyText.citations },
    );
    saveStore();
    return sseResponse(buildSimulateSteps(decision, round, message, hasKey), init.signal);
  }

  const outcomeMatch = path.match(/^\/api\/v1\/decisions\/([^/]+)\/outcome$/);
  if (outcomeMatch && method === 'POST') {
    const decision = findDecision(decodeURIComponent(outcomeMatch[1]));
    if (!decision) {
      return jsonResponse(404, { code: 'not_found', message: '没有找到这个决定。' }, 100, init.signal);
    }
    if (!['dissuaded', 'committed'].includes(body.outcome)) {
      return jsonResponse(422, { code: 'invalid_outcome', message: '结果只能是 dissuaded 或 committed。' }, 80, init.signal);
    }
    decision.outcome = body.outcome;
    decision.status = 'archived';
    saveStore();
    return jsonResponse(200, archiveFor(decision, true), 260, init.signal);
  }

  const decisionFeedbackMatch = path.match(/^\/api\/v1\/decisions\/([^/]+)\/feedback$/);
  if (decisionFeedbackMatch && method === 'POST') {
    const decision = findDecision(decodeURIComponent(decisionFeedbackMatch[1]));
    if (!decision) {
      return jsonResponse(404, { code: 'not_found', message: '没有找到这个决定。' }, 100, init.signal);
    }
    const issue = validateFeedback(body);
    if (issue) return jsonResponse(422, { code: 'invalid_feedback', message: issue }, 80, init.signal);
    const item = {
      id: 'mock-fb-' + Date.now().toString(36) + '-' + store.seq,
      topic: String(body.topic).trim(),
      decision_summary: String(body.decision_summary || decision.text || '').slice(0, 300),
      verdict: body.verdict,
      usage_duration: String(body.usage_duration || ''),
      actual_exit_cost_cny: Number(body.actual_exit_cost_cny) || 0,
      exit_cost_detail: String(body.exit_cost_detail || ''),
      hit_regret_points: Array.isArray(body.hit_regret_points) ? body.hit_regret_points.map(String).slice(0, 10) : [],
      complaint_text: String(body.complaint_text).trim(),
      created_at: new Date().toISOString(),
    };
    store.seq += 1;
    store.feedback.push(item);
    decision.feedbackSubmitted = true;
    saveStore();
    return jsonResponse(200, { ok: true, id: item.id, stats: feedbackStats() }, 260, init.signal);
  }

  if (path === '/api/v1/feedback' && method === 'POST') {
    const issue = validateFeedback(body);
    if (issue) return jsonResponse(422, { code: 'invalid_feedback', message: issue }, 80, init.signal);
    const item = {
      id: 'mock-fb-' + Date.now().toString(36) + '-' + store.seq,
      topic: String(body.topic).trim(),
      decision_summary: String(body.decision_summary || '').slice(0, 300),
      verdict: body.verdict,
      usage_duration: String(body.usage_duration || ''),
      actual_exit_cost_cny: Number(body.actual_exit_cost_cny) || 0,
      exit_cost_detail: String(body.exit_cost_detail || ''),
      hit_regret_points: Array.isArray(body.hit_regret_points) ? body.hit_regret_points.map(String).slice(0, 10) : [],
      complaint_text: String(body.complaint_text).trim(),
      created_at: new Date().toISOString(),
    };
    store.seq += 1;
    store.feedback.push(item);
    saveStore();
    return jsonResponse(200, { ok: true, id: item.id, stats: feedbackStats() }, 260, init.signal);
  }

  if (path === '/api/v1/feedback' && method === 'GET') {
    const q = url.searchParams.get('q') || '';
    const verdict = url.searchParams.get('verdict') || '';
    const limit = url.searchParams.get('limit') || '30';
    const items = filterFeedback(q, verdict, limit);
    return jsonResponse(
      200,
      {
        items,
        stats: feedbackStats(),
        degraded: false,
      },
      240,
      init.signal,
    );
  }

  if (path === '/api/v1/decisions' && method === 'GET') {
    const limit = Math.max(1, Math.min(50, Number(url.searchParams.get('limit')) || 20));
    const items = store.decisions
      .slice()
      .sort((a, b) => new Date(b.created_at || 0) - new Date(a.created_at || 0))
      .slice(0, limit)
      .map((decision) => archiveFor(decision, false));
    return jsonResponse(200, { items }, 220, init.signal);
  }

  const decisionMatch = path.match(/^\/api\/v1\/decisions\/([^/]+)$/);
  if (decisionMatch && method === 'GET') {
    const decision = findDecision(decodeURIComponent(decisionMatch[1]));
    if (!decision) {
      return jsonResponse(404, { code: 'not_found', message: '没有找到这个决定。' }, 120, init.signal);
    }
    return jsonResponse(200, archiveFor(decision, true), 220, init.signal);
  }

  return jsonResponse(
    404,
    { code: 'mock_not_found', message: `演示模式未实现：${method} ${url.pathname}` },
    80,
    init.signal,
  );
}

window.__FZS_MOCK__ = {
  enabled: true,
  version: 'fzs-mock-0.4',
  requestLog: [],
  getQuota() {
    return { ...store.quota };
  },
  getMode() {
    return store.quota.remaining;
  },
};

window.fetch = async function mockFetch(input, init = {}) {
  const target = input instanceof Request ? input.url : String(input);
  const parsed = new URL(target, window.location.href);
  if (!parsed.pathname.startsWith('/api/v1/')) {
    return realFetch(input, init);
  }
  return handleMockFetch(input, init);
};

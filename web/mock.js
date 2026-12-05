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
    title: '由利 Yola X5 用了八个月，猫毛才是真正的对手',
    url: 'https://www.zhihu.com/question/612345678/answer/1987654321',
    source_type: 'zhihu',
    summary:
      '每天跑一遍能压住地板浮毛，但主刷每三周就要拆一次。拖布阴干不及时会有味道，边角还是得自己补。',
    content_text:
      '家里两只长毛猫，买之前最担心扫地机被猫毛卡死。用了八个月，说几个真实感受。\n\n好的部分：每天定时跑客厅，地面浮毛确实少了，床底的灰也能带出来，尘盒两天一倒。\n\n后悔的部分：主刷缠毛比想象中严重，平均三周拆一次，用剪刀清理大概十分钟。拖布如果没及时晾干，第二天会有闷味，我现在每次用完都拆下来挂阳台。边角和沙发腿附近还是要人工补，宣传里的“贴边清扫”别期待太高。\n\n如果你和我一样懒，机器帮你省的是每天扫一遍的十分钟，不是所有家务。',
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
    title: '扫地机器人拖布发臭，我试了三种解决办法',
    url: 'https://www.zhihu.com/question/598765432/answer/1765432109',
    source_type: 'zhihu',
    summary:
      '每天洗拖布、开热风烘干、备两块轮换，味道才压住。基站自清洁不等于不用管。',
    content_text:
      '拖布发臭不是个例。我的做法：一是每次拖完把拖布拆下来冲洗，不要留在基站里闷着；二是开启热风烘干，没有烘干功能就放阳台；三是买两块拖布轮换，别有味道了才想起洗。基站清洗盘每周刷一次，不然底下会积一层灰泥。\n\n这些事加起来每周大概二十分钟。买之前以为“自清洁”就是全自动，用下来发现它只是把脏东西集中到一个地方，还是得人去倒、去刷。',
    author: '陆小满',
    votes: 1203,
    year: 2024,
    created_at: '2024-11-02T20:30:00+08:00',
    old_warning: false,
    comments: ['热风烘干很有用，但拖布还是要定期换。', '基站清洗盘我一个月才刷，已经发霉了。'],
  },
  {
    n: 3,
    title: '为什么我把带基站的扫地机器人退了',
    url: 'https://www.zhihu.com/question/587654321/answer/1654321098',
    source_type: 'zhihu',
    summary:
      '基站占地、清洗盘发霉、上下水改装麻烦。租房用户尤其要想清楚，搬家时它比机器本身更难带走。',
    content_text:
      '租房，四十多平，看到“自动集尘、自动洗拖布”就下单了。到货才发现基站比想象中占地方，放在客厅角落，扫地机回充要留出空间。上下水改装要打孔，房东不同意，只能手动加水倒水。\n\n用了一个月，基站清洗盘开始有味道，拖布也要自己晾。所谓自动，只是把几个步骤合在一起。退货时运费和包装折腾了两天。\n\n小户型或者租房，先量好基站尺寸，再想清楚搬家时怎么带走。',
    author: '白桃',
    votes: 876,
    year: 2024,
    created_at: '2024-06-12T11:05:00+08:00',
    old_warning: false,
    comments: ['上下水改装确实是大坑。', '同租房，我最后买了不带基站的。'],
  },
  {
    n: 4,
    title: 'The Best Robot Vacuums',
    url: 'https://www.nytimes.com/wirecutter/reviews/best-robot-vacuums/',
    source_type: 'global',
    summary:
      '长期评测认为扫拖一体机更适合日常维持，不适合替代深度清洁；维护耗材和清理频率必须算进使用成本。',
    content_text:
      'Robot vacuums are best at keeping floors tidy between deeper cleans, not replacing them. Our long-term testing shows that brushes, filters, mops, and base-station cleaning add recurring cost and time. Models with self-emptying bases reduce one chore but introduce another: maintaining the base. Expect to clear hair from rollers regularly, especially in homes with pets, and budget for replacement parts. A robot vacuum can still be worthwhile—just not as a hands-off appliance.',
    author: 'Wirecutter',
    votes: null,
    year: 2025,
    created_at: '2025-02-05T00:00:00Z',
    old_warning: false,
    comments: [],
  },
  {
    n: 5,
    title: 'Robot Vacuum Maintenance Costs Add Up',
    url: 'https://www.consumerreports.org/home-garden/vacuum-cleaners/robot-vacuum-maintenance-costs-a1234567890/',
    source_type: 'global',
    summary:
      '滤网、主刷、拖布和电池是持续支出；早期机型的配件供应和地图稳定性也影响长期体验。',
    content_text:
      'Maintenance is part of ownership. Replacement filters, brushes, mop pads, and eventually batteries can add a meaningful yearly cost. Older robot vacuums may also lose app support or replacement-part availability. Before buying, check how long the model has been on the market, whether consumables are easy to buy, and how much a replacement battery costs. A lower purchase price does not always mean a lower total cost.',
    author: 'Consumer Reports',
    votes: null,
    year: 2021,
    created_at: '2021-09-14T00:00:00Z',
    old_warning: true,
    comments: [],
  },
  {
    n: 6,
    title: 'home-assistant/core: robot vacuum cloud dependency notes',
    url: 'https://github.com/home-assistant/core/discussions/123456',
    source_type: 'github',
    summary:
      '社区讨论指出，不少扫地机依赖厂商云服务；断网、换区或账号异常时地图可能丢失，需要重新建图。',
    content_text:
      'Several integrations depend on the vendor cloud. When the cloud session expires or the device changes region, the stored map may become unavailable and the robot needs to remap the home. For large homes this can take multiple runs and battery cycles. Local-only control is the exception, not the default. If you care about offline behavior, verify support before buying and keep the app account stable.',
    author: 'home-assistant community',
    votes: null,
    year: 2025,
    created_at: '2025-01-22T00:00:00Z',
    old_warning: false,
    comments: [],
  },
  {
    n: 7,
    title: '由利 X5 耗材更换与保养说明',
    url: 'https://www.yolasmart.com/pages/x5-maintenance',
    source_type: 'official',
    summary:
      '官方建议主刷 6–12 个月更换、滤网 3–6 个月、拖布按频率约 3 个月；实际以官方页面和当地售后为准。',
    content_text:
      '耗材更换周期建议：主刷 6–12 个月，视毛发缠绕和磨损情况提前更换；滤网 3–6 个月，宠物家庭可缩短；拖布建议约 3 个月更换，日常用后清洗并晾干；基站清洗盘建议每周清洁。以上为常规建议，实际周期取决于使用频率、地面材质与宠物情况。购买配件请以官方渠道和当地售后信息为准。',
    author: '由利官方',
    votes: null,
    year: 2025,
    created_at: '2025-04-01T00:00:00Z',
    old_warning: false,
    comments: [],
  },
  {
    n: 8,
    title: '宠物家庭扫地机器人半年使用报告：能买，但别神化',
    url: 'https://www.zhihu.com/question/601234567/answer/1823456789',
    source_type: 'zhihu',
    summary:
      '两只猫的家庭，扫地机把地面浮毛控制住了，但主刷、尘盒和滤网清理频率明显上升；买的是机器，不是保洁。',
    content_text:
      '半年下来，最大的收益是地面浮毛肉眼可见地少了，猫跑过不再一团团飞。代价是主刷和尘盒清理更频繁，滤网两个月就换了一次。\n\n机器适合每天维持，不适合替代周末大扫除。沙发腿、墙角、猫爬架下面这些地方，它进不去就是进不去。还有一点：机器工作时猫会追，前两周需要适应。\n\n结论是能买，但别把它当成不用管的保洁。先想清楚你愿不愿意每月花时间拆洗。',
    author: '两只猫的铲屎官',
    votes: 1960,
    year: 2024,
    created_at: '2024-08-20T16:40:00+08:00',
    old_warning: false,
    comments: ['猫追机器人这段太真实了。', '滤网两个月一换，成本别忘了算。'],
  },
];

const SEED_REGRET = [
  {
    title: '猫毛和长发会缠主刷，清理频率比宣传高',
    detail: '两位长测用户都提到主刷缠绕，需要定期拆洗；家里有猫时更明显。[1][8]',
    citations: [1, 8],
  },
  {
    title: '拖布和基站容易闷出味道',
    detail: '拖布不及时晾干会发闷，基站清洗盘也要每周刷；自清洁不等于免维护。[2][7]',
    citations: [2, 7],
  },
  {
    title: '边角和家具腿附近仍需人工补扫',
    detail: '贴边清扫在实测里更多是宣传口径，沙发腿、墙角仍要自己补。[1][3]',
    citations: [1, 3],
  },
  {
    title: '耗材与维修会把总成本抬高',
    detail: '主刷、滤网、拖布都是持续支出，二手折价也要算进退出成本。[4][5][7]',
    citations: [4, 5, 7],
  },
];

const SEED_DATASET = {
  total: 42,
  regret_ratio: 0.62,
  avg_exit_cost_cny: 980,
  quotes: [
    '买了八个月，最烦的是拆主刷。',
    '拖布味道比扫地本身更劝退。',
  ],
};

const SEED_EXIT_COST = {
  money: '约 ¥900–1,600',
  time: '每周 20–40 分钟清理维护',
  effort: '每月拆洗主刷、每周刷基站、晾晒拖布，地图丢失时重新建图',
  notes: '金额来自公开长测与二手行情区间，不是本站统计；具体以购买价、耗材和当地回收价为准，需自行核实。',
};

const SEED_HOT = [
  {
    id: 'hot:yola-x5-cat',
    title: '想买由利 Yola X5 扫地机器人，家里有猫，值不值？',
    url: 'https://www.zhihu.com/question/612345678',
    summary: '预算三千，主要想解决猫毛和每天扫地的十分钟。',
    kind: 'hot',
    decision_hint: '猫毛 / 耗材 / 边角',
  },
  {
    id: 'hot:mop-smell',
    title: '扫地机器人拖布发臭，是机器的问题还是我的问题？',
    url: 'https://www.zhihu.com/question/598765432',
    summary: '基站自清洁用了两个月，打开还是一股味道。',
    kind: 'hot',
    decision_hint: '基站清洁 / 拖布晾晒',
  },
  {
    id: 'hot:idle-two-months',
    title: '双十一买的扫地机器人，用了两个月就闲置了',
    url: 'https://www.zhihu.com/question/577777777',
    summary: '新鲜感过去之后，清理机器比扫地还累。',
    kind: 'hot',
    decision_hint: '闲置 / 使用习惯',
  },
  {
    id: 'hot:rental-base',
    title: '租房有必要买带基站的扫地机器人吗？',
    url: 'https://www.zhihu.com/question/566666666',
    summary: '四十平，房东不让改上下水，搬家还要带走基站。',
    kind: 'hot',
    decision_hint: '搬家 / 上下水',
  },
  {
    id: 'hot:washer-vs-robot',
    title: '洗地机和扫地机器人，只能选一个怎么选？',
    url: 'https://www.zhihu.com/question/555555555',
    summary: '预算三千，不想两样都买，也不可能天天手拖。',
    kind: 'hot',
    decision_hint: '拖地 / 预算',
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
    id: 'evergreen:pets',
    title: '宠物家庭怎么选扫拖机器人？',
    url: 'https://www.zhihu.com/question/433333333',
    summary: '猫毛、除臭、主刷清理，是宠物家庭绕不开的三件事。',
    kind: 'evergreen',
    decision_hint: '猫毛 / 除臭',
  },
  {
    id: 'evergreen:small-home',
    title: '小户型扫地机器人会闲置吗？',
    url: 'https://www.zhihu.com/question/422222222',
    summary: '面积小，手动扫也不慢，机器的意义要先想清楚。',
    kind: 'evergreen',
    decision_hint: '面积 / 收纳',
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

function buildSearchPayload() {
  return {
    cards: SEED_CARDS.map((card) => ({
      ...card,
      comments: [...card.comments],
    })),
    regret: SEED_REGRET.map((point) => ({ ...point, citations: [...point.citations] })),
    exitCost: { ...SEED_EXIT_COST },
    dataset: {
      ...SEED_DATASET,
      quotes: Array.isArray(SEED_DATASET.quotes) ? [...SEED_DATASET.quotes] : [],
    },
  };
}

function buildSearchSteps(decision, hasKey) {
  const payload = decision.payload || buildSearchPayload();
  const mode = currentMode(hasKey);
  const steps = [];
  const push = (delay, event, data) => steps.push({ delay, event, data });

  push(40, 'meta', {
    decision_id: decision.id,
    mode,
    quota_remaining: store.quota.remaining,
    cache_hit: false,
  });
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
    detail: '筛出 5 条可引用回答',
  });
  push(40, 'evidence', { cards: payload.cards });
  push(60, 'stage', {
    stage: 'global',
    status: 'running',
    label: '全网评测',
    detail: '补充海外评测与官方耗材说明',
  });
  push(340, 'stage', {
    stage: 'global',
    status: 'done',
    label: '全网评测',
    detail: '补入 3 条来源，去重后保留 8 条',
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
    detail: '归纳出 4 个后悔点，全部带引用',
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
    detail: '8 条证据、4 个后悔点引用有效',
  });
  push(110, 'done', {
    decision_id: decision.id,
    evidence_count: payload.cards.length,
    cache_hit: false,
    elapsed_ms: 2360,
    llm_calls: 2,
    zhihu_calls: 3,
    quota_remaining: store.quota.remaining,
  });
  push(30, '#close');
  return steps;
}

function simulateReply(round) {
  if (round === 1) {
    return {
      reply:
        '你说想克服猫毛和清洁频率。具体到由利 X5，主刷两三周拆一次、拖布要晾干这两件事，靠勤快能缓解，但不会消失。[1][2]',
      citations: [1, 2],
    };
  }
  if (round === 2) {
    return {
      reply:
        '最容易被低估的坑是基站和拖布：清洗盘不刷会发霉，拖布不晾会发闷。边角实测仍要人工补，别把宣传里的贴边当成零死角。[2][3][7]',
      citations: [2, 3, 7],
    };
  }
  return {
    reply:
      '三轮聊完，结论不该由机器替你写。按现有证据，你每月要留出清洁时间，也要接受耗材支出；如果这两点做不到，先别下单。[1][4][7]',
    citations: [1, 4, 7],
  };
}

function buildSimulateSteps(decision, round, hasKey) {
  const { reply, citations } = simulateReply(round);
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
    if (!decision.payload) decision.payload = buildSearchPayload();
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
    if (!Number.isInteger(round) || round < 1 || round > 3) {
      return jsonResponse(422, { code: 'invalid_round', message: '最多只能聊 3 轮。' }, 80, init.signal);
    }
    const message = String(body.message || '').trim();
    if (!message) {
      return jsonResponse(422, { code: 'invalid_message', message: '消息不能为空。' }, 80, init.signal);
    }
    const replyText = simulateReply(round);
    if (!Array.isArray(decision.messages)) decision.messages = [];
    decision.messages = decision.messages.filter((item) => Number(item.round) !== round);
    decision.messages.push(
      { role: 'user', content: message, round },
      { role: 'assistant', content: replyText.reply, round, citations: replyText.citations },
    );
    saveStore();
    return sseResponse(buildSimulateSteps(decision, round, hasKey), init.signal);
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
  version: 'fzs-mock-0.1',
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

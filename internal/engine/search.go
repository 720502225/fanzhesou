package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"fanzhesou/internal/model"
	"fanzhesou/internal/preprobe"
	"fanzhesou/internal/search"
	"fanzhesou/internal/zhihu"
)

type searchItem struct {
	item   zhihu.Item
	origin int // 0..2 zhihu angles, 3 global, 4 github
}

type retrievalOutcome struct {
	items            []searchItem
	zhihuSearchCalls int
	globalCalls      int
	failures         int
	tech             bool
	preprobeUsed     bool
	hasZhihu         bool
}

type funnelResult struct {
	result           model.SearchResult
	fromCache        bool
	zhihuSearchCalls int
	globalCalls      int
	llmCalls         int
	fallbackUsed     bool
}

// FlightStats exposes the process-wide singleflight counters so H4 metrics can
// prove that concurrent identical searches avoided duplicate upstream fan-out.
type FlightStats struct {
	Executions           int64
	Followers            int64
	UpstreamCallsAvoided int64
}

var (
	flightExecutions   atomic.Int64
	flightFollowers    atomic.Int64
	flightCallsAvoided atomic.Int64
)

// FlightMetrics returns a snapshot of the cold-retrieval singleflight counters.
func FlightMetrics() FlightStats {
	return FlightStats{
		Executions:           flightExecutions.Load(),
		Followers:            flightFollowers.Load(),
		UpstreamCallsAvoided: flightCallsAvoided.Load(),
	}
}

// Search runs the v0.3 strict 3-card real-regret funnel and emits the contract
// events dataset, stage, evidence, regret and exit_cost. The server adds
// meta/done. It degrades rather than failing when a source or the LLM is
// unavailable; only invalid input or a cancelled context returns an error.
func (s *Service) Search(ctx context.Context, decision *model.Decision, answers []model.ClarifyAnswer, byokKey string, emit func(event string, data any)) (model.SearchResult, error) {
	if !validDecision(decision) {
		return model.SearchResult{}, ErrInvalidDecision
	}
	if err := ctx.Err(); err != nil {
		return model.SearchResult{}, err
	}
	now := s.now()
	topic := deriveTopic(decision.DecisionText)
	facets := answerFacets(answers)

	dataset := s.dataset(ctx, topic, emit)
	if err := ctx.Err(); err != nil {
		return model.SearchResult{}, err
	}

	key := searchCacheKey(decision.DecisionText, answers)
	if cached, ok := s.loadCachedSearch(ctx, key, dataset); ok {
		cached.DecisionID = decision.ID
		emitCachedSearchEvents(emit, cached)
		return cached, nil
	}

	// Report progress immediately for every caller; a follower then blocks on the
	// shared flight while its own SSE heartbeats keep the connection alive.
	emitStage(emit, "zhihu", "running", "知乎反向搜索", "真实后悔角度")
	emitStage(emit, "global", "running", "全网实时信息", "用户吐槽与踩坑")

	var leader bool
	flightKey := retrievalFlightKey(topic, answers)
	// singleflight.Group collapses concurrent identical cold retrievals: the
	// leader performs one Zhihu/global/LLM fan-out and followers reuse its result
	// with cache_hit=true and zero upstream calls.
	value, err, _ := s.flight.Do(flightKey, func() (any, error) {
		leader = true
		flightExecutions.Add(1)
		// Double-check the cache inside the flight: a caller may have joined just
		// after another leader finished and wrote its result.
		if cached, ok := s.loadCachedSearch(ctx, key, dataset); ok {
			return &funnelResult{result: cached, fromCache: true}, nil
		}
		return s.runFunnel(ctx, decision, answers, topic, facets, dataset, now, byokKey, emit)
	})
	if err != nil {
		return model.SearchResult{}, err
	}
	flight, ok := value.(*funnelResult)
	if !ok || flight == nil {
		return model.SearchResult{}, errors.New("engine: empty search result")
	}

	out := cloneSearchResult(flight.result)
	out.DecisionID = decision.ID
	out.Dataset = cloneDataset(dataset)
	switch {
	case flight.fromCache:
		out.CacheHit = true
		out.LLMCalls = 0
		out.ZhihuCalls = 0
	case !leader:
		// A follower spent no upstream call and no LLM dispatch of its own. From
		// the user's perspective this is a cache hit: the same result was reused.
		out.CacheHit = true
		out.LLMCalls = 0
		out.ZhihuCalls = 0
		flightFollowers.Add(1)
		flightCallsAvoided.Add(int64(flight.zhihuSearchCalls + flight.globalCalls + flight.llmCalls))
	}

	verifyDetail := "引用、URL、年份与数字均通过确定性校验"
	if flight.fallbackUsed {
		verifyDetail = "未通过校验的文本已用卡片摘要保守替代"
	}
	switch {
	case flight.fromCache:
		emitCachedSearchEvents(emit, out)
	case !leader:
		emitFollowerSearchEvents(emit, out)
	default:
		// runFunnel already emitted the fetch stages and compose running.
		emitStage(emit, "compose", "done", "整理后悔点与退出成本", composeDetail(flight.llmCalls, len(out.Evidence)))
		emitStage(emit, "verify", "running", "引用与数字核验", "")
		emitStage(emit, "verify", "done", "引用与数字核验", verifyDetail)
		emitEvent(emit, "evidence", evidenceEvent{Cards: out.Evidence})
		emitEvent(emit, "regret", regretEvent{Points: out.RegretPoints})
		emitEvent(emit, "exit_cost", out.ExitCost)
	}
	return out, nil
}

func composeDetail(llmCalls, evidenceCount int) string {
	if evidenceCount == 0 {
		return "没有可用真实来源，不生成后悔点"
	}
	if llmCalls > 0 {
		return "DeepSeek 1 次，候选筛选与引用已校验"
	}
	return "未调用 AI，按候选句确定性选取"
}

func emitCachedSearchEvents(emit func(event string, data any), result model.SearchResult) {
	emitStage(emit, "zhihu", "skipped", "知乎反向搜索", "6小时缓存命中")
	emitStage(emit, "global", "skipped", "全网实时信息", "6小时缓存命中")
	emitStage(emit, "compose", "done", "整理后悔点与退出成本", "使用缓存结果")
	emitStage(emit, "verify", "done", "引用与数字核验", "缓存结果已通过校验")
	emitEvent(emit, "evidence", evidenceEvent{Cards: result.Evidence})
	emitEvent(emit, "regret", regretEvent{Points: result.RegretPoints})
	emitEvent(emit, "exit_cost", result.ExitCost)
}

func emitFollowerSearchEvents(emit func(event string, data any), result model.SearchResult) {
	detail := "并发合并：复用同主题正在进行的上游检索，本次未新增调用"
	emitStage(emit, "zhihu", "skipped", "知乎反向搜索", detail)
	emitStage(emit, "global", "skipped", "全网实时信息", detail)
	emitStage(emit, "compose", "done", "整理后悔点与退出成本", "并发合并：复用同主题结果")
	emitStage(emit, "verify", "done", "引用与数字核验", "复用结果已通过校验")
	emitEvent(emit, "evidence", evidenceEvent{Cards: result.Evidence})
	emitEvent(emit, "regret", regretEvent{Points: result.RegretPoints})
	emitEvent(emit, "exit_cost", result.ExitCost)
}

func (s *Service) loadCachedSearch(ctx context.Context, key string, dataset model.DatasetStats) (model.SearchResult, bool) {
	data, ok := s.cacheGet(ctx, key)
	if !ok {
		return model.SearchResult{}, false
	}
	var cached model.SearchResult
	if err := json.Unmarshal(data, &cached); err != nil || len(cached.Evidence) == 0 {
		return model.SearchResult{}, false
	}
	cached.CacheHit = true
	cached.LLMCalls = 0
	cached.ZhihuCalls = 0
	cached.Dataset = cloneDataset(dataset)
	return cached, true
}

func cloneSearchResult(in model.SearchResult) model.SearchResult {
	out := in
	out.Evidence = make([]model.EvidenceCard, len(in.Evidence))
	for index, card := range in.Evidence {
		if card.Comments != nil {
			card.Comments = append([]string(nil), card.Comments...)
		}
		out.Evidence[index] = card
	}
	out.RegretPoints = make([]model.RegretPoint, len(in.RegretPoints))
	for index, point := range in.RegretPoints {
		if point.Citations != nil {
			point.Citations = append([]int(nil), point.Citations...)
		}
		out.RegretPoints[index] = point
	}
	out.Dataset = cloneDataset(in.Dataset)
	return out
}

func cloneDataset(in model.DatasetStats) model.DatasetStats {
	out := in
	if in.Quotes != nil {
		out.Quotes = append([]string(nil), in.Quotes...)
	}
	return out
}

// retrievalFlightKey dedupes concurrent cold retrievals by the shared decision
// topic and the user's clarify answers. The user key is deliberately absent: two
// users asking the same thing must share one upstream fan-out.
func retrievalFlightKey(topic string, answers []model.ClarifyAnswer) string {
	normalized := make([]string, 0, len(answers))
	for _, answer := range answers {
		normalized = append(normalized, answer.QuestionID+"\x1f"+answer.Chip+"\x1f"+answer.Extra)
	}
	sort.Strings(normalized)
	parts := append([]string{"flight-v1", strings.TrimSpace(topic)}, normalized...)
	return cacheKey("engine:flight:v1:", parts...)
}

// runFunnel performs the cold retrieval + evidence selection. It emits the fetch
// stages and the compose "running" stage for the leader; evidence/regret/exit are
// emitted by Search after selection so the event always reflects the final cards.
func (s *Service) runFunnel(
	ctx context.Context,
	decision *model.Decision,
	answers []model.ClarifyAnswer,
	topic string,
	facets []string,
	dataset model.DatasetStats,
	now time.Time,
	byokKey string,
	emit func(event string, data any),
) (*funnelResult, error) {
	outcome := s.fetchRetrieval(ctx, decision.DecisionText, topic, facets, now, emit)
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	funnel := &funnelResult{
		zhihuSearchCalls: outcome.zhihuSearchCalls,
		globalCalls:      outcome.globalCalls,
	}
	degraded := !outcome.hasZhihu || outcome.failures > 0

	candidates := search.BuildCandidates(sourceItems(outcome.items, topic))
	if len(candidates) == 0 {
		degraded = true
		funnel.result = model.SearchResult{
			DecisionID:   decision.ID,
			Evidence:     []model.EvidenceCard{},
			RegretPoints: []model.RegretPoint{},
			ExitCost:     fallbackExitCost(dataset, nil),
			Dataset:      dataset,
			GeneratedAt:  now.UTC().Format(time.RFC3339),
			ZhihuCalls:   outcome.zhihuSearchCalls,
			Degraded:     true,
		}
		return funnel, nil
	}

	emitStage(emit, "compose", "running", "整理后悔点与退出成本", fmt.Sprintf("%d 个候选来源", len(candidates)))
	composed := s.selectEvidence(ctx, decision, answers, candidates, dataset, byokKey, now)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	funnel.llmCalls = composed.llmCalls
	funnel.fallbackUsed = composed.fallbackUsed
	if composed.fallbackUsed || len(composed.cards) < minEvidenceCards {
		degraded = true
	}
	funnel.result = model.SearchResult{
		DecisionID:   decision.ID,
		Evidence:     composed.cards,
		RegretPoints: composed.points,
		ExitCost:     composed.cost,
		Dataset:      dataset,
		GeneratedAt:  now.UTC().Format(time.RFC3339),
		LLMCalls:     composed.llmCalls,
		ZhihuCalls:   outcome.zhihuSearchCalls,
		Degraded:     degraded,
	}
	if len(funnel.result.Evidence) > 0 {
		if data, err := json.Marshal(funnel.result); err == nil {
			s.cacheSet(ctx, searchCacheKey(decision.DecisionText, answers), data, searchCacheTTL)
		}
	}
	return funnel, nil
}

// fetchRetrieval runs the 3-angle reverse search, reusing the Clarify pre-probe
// cache as one of the three angles (2 new zhihu_search calls in that case). It
// never double counts and never plans a banned buying-guide query.
func (s *Service) fetchRetrieval(
	ctx context.Context,
	decisionText, topic string,
	facets []string,
	now time.Time,
	emit func(event string, data any),
) retrievalOutcome {
	client := s.deps.Zhihu
	outcome := retrievalOutcome{tech: isTechDecision(decisionText)}
	if client == nil || !client.HasSecret() {
		emitStage(emit, "zhihu", "skipped", "知乎反向搜索", "未配置知乎凭证，跳过真实检索")
		emitStage(emit, "global", "skipped", "全网实时信息", "未配置知乎凭证，跳过真实检索")
		return outcome
	}
	outcome.hasZhihu = true

	preprobeItems, preprobeUsed := s.loadPreprobeItems(ctx, decisionText)
	queries := buildRegretQueries(topic, facets)
	if preprobeUsed && len(queries) > 0 {
		// The cached Clarify probe already represents the first angle; spend only
		// the remaining two.
		queries = queries[1:]
	}
	outcome.preprobeUsed = preprobeUsed
	outcome.zhihuSearchCalls = len(queries)

	var mu sync.Mutex
	var items []searchItem
	failures := 0
	add := func(resp *zhihu.SearchResponse, origin int) {
		if resp == nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		for _, item := range resp.Items {
			items = append(items, searchItem{item: item, origin: origin})
		}
	}

	if preprobeUsed {
		for _, item := range preprobeItems {
			item.IsGlobal = false
			items = append(items, searchItem{item: item, origin: 0})
		}
	}

	globalCalls := 1
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(4)
	for index, query := range queries {
		origin := index
		query := query
		g.Go(func() error {
			resp, err := client.Search(gctx, query, 10)
			if err != nil {
				mu.Lock()
				failures++
				mu.Unlock()
				return nil
			}
			add(resp, origin)
			return nil
		})
	}
	g.Go(func() error {
		resp, err := client.GlobalSearch(gctx, globalComplaintQuery(topic), 10, "realtime", "")
		if err != nil {
			mu.Lock()
			failures++
			mu.Unlock()
			return nil
		}
		add(resp, 3)
		return nil
	})
	if outcome.tech {
		globalCalls++
		g.Go(func() error {
			resp, err := client.GlobalSearch(gctx, githubQuery(topic), 5, "realtime", "host=github.com")
			if err != nil {
				mu.Lock()
				failures++
				mu.Unlock()
				return nil
			}
			add(resp, 4)
			return nil
		})
	}
	_ = g.Wait()

	sort.SliceStable(items, func(i, j int) bool {
		if items[i].origin != items[j].origin {
			return items[i].origin < items[j].origin
		}
		if items[i].item.VoteUpCount != items[j].item.VoteUpCount {
			return items[i].item.VoteUpCount > items[j].item.VoteUpCount
		}
		return items[i].item.ContentID < items[j].item.ContentID
	})
	outcome.items = items
	outcome.globalCalls = globalCalls
	outcome.failures = failures

	zhihuCount := countOrigin(items, 0, 1, 2)
	zhihuDetail := fmt.Sprintf("%d 次查询，%d 条结果", outcome.zhihuSearchCalls, zhihuCount)
	if preprobeUsed {
		zhihuDetail += "，复用澄清预探（未重复调用）"
	}
	if failures > 0 {
		zhihuDetail += "，部分查询失败"
	}
	emitStage(emit, "zhihu", "done", "知乎反向搜索", zhihuDetail)

	globalDetail := fmt.Sprintf("%d 次查询，%d 条结果", globalCalls, countOrigin(items, 3, 4))
	if outcome.tech {
		globalDetail += "，含 GitHub 技术源"
	}
	if failures > 0 {
		globalDetail += "，部分查询失败"
	}
	emitStage(emit, "global", "done", "全网实时信息", globalDetail)
	return outcome
}

func (s *Service) loadPreprobeItems(ctx context.Context, decisionText string) ([]zhihu.Item, bool) {
	if s.deps.Cache == nil || strings.TrimSpace(decisionText) == "" {
		return nil, false
	}
	data, ok := preprobe.Load(ctx, s.deps.Cache, decisionText)
	if !ok {
		return nil, false
	}
	items := decodePreprobeItems(data)
	if len(items) == 0 {
		return nil, false
	}
	return items, true
}

// decodePreprobeItems accepts both the Go-marshalled []zhihu.Item payload and a
// raw search envelope, because Clarify may cache either form.
func decodePreprobeItems(data []byte) []zhihu.Item {
	var items []zhihu.Item
	if err := json.Unmarshal(data, &items); err == nil && hasUsablePreprobeItem(items) {
		return items
	}
	var wrapped struct {
		Items []zhihu.Item `json:"Items"`
		Data  struct {
			Items []zhihu.Item `json:"Items"`
		} `json:"Data"`
	}
	if err := json.Unmarshal(data, &wrapped); err == nil {
		if len(wrapped.Items) == 0 {
			wrapped.Items = wrapped.Data.Items
		}
		if hasUsablePreprobeItem(wrapped.Items) {
			return wrapped.Items
		}
	}
	return nil
}

func hasUsablePreprobeItem(items []zhihu.Item) bool {
	for _, item := range items {
		if strings.TrimSpace(item.Title) != "" && itemURL(item) != "" {
			return true
		}
	}
	return false
}

func countOrigin(items []searchItem, origins ...int) int {
	set := map[int]bool{}
	for _, origin := range origins {
		set[origin] = true
	}
	n := 0
	for _, item := range items {
		if set[item.origin] {
			n++
		}
	}
	return n
}

func (s *Service) dataset(ctx context.Context, topic string, emit func(event string, data any)) model.DatasetStats {
	emitStage(emit, "dataset", "running", "真实反馈", "")
	stats := model.DatasetStats{Quotes: []string{}, Source: "empty"}
	if s.deps.Store == nil {
		emitStage(emit, "dataset", "done", "真实反馈", "暂无同主题反馈（不编造统计）")
		emitEvent(emit, "dataset", stats)
		return stats
	}
	feedback, feedbackErr := s.deps.Store.FeedbackForTopic(ctx, topic, 5)
	summary, statsErr := s.deps.Store.FeedbackStats(ctx, topic)
	if statsErr == nil {
		stats.Total = summary.Total
		stats.RegretRatio = summary.RegretRatio
		stats.AvgExitCostCNY = summary.AvgExitCostCNY
	}
	if feedbackErr == nil && len(feedback) > 0 {
		if stats.Total == 0 {
			stats.Total = len(feedback)
		}
		for _, item := range feedback {
			quote := clampText(item.ComplaintText, 90)
			if quote == "" {
				continue
			}
			stats.Quotes = append(stats.Quotes, quote)
			if len(stats.Quotes) == 3 {
				break
			}
		}
	}
	if stats.Total > 0 {
		stats.Source = "real"
	}
	detail := "暂无同主题反馈（不编造统计）"
	if stats.Total > 0 {
		detail = fmt.Sprintf("%d 条同主题反馈", stats.Total)
	}
	if statsErr != nil && feedbackErr != nil {
		detail = "反馈库暂不可用，按空数据处理"
	}
	emitStage(emit, "dataset", "done", "真实反馈", detail)
	emitEvent(emit, "dataset", stats)
	return stats
}

func answerFacets(answers []model.ClarifyAnswer) []string {
	if len(answers) == 0 {
		return nil
	}
	out := make([]string, 0, 2)
	add := func(raw string) {
		if len(out) >= 2 {
			return
		}
		facet := cleanFacet(raw)
		if facet == "" {
			return
		}
		for _, existing := range out {
			if existing == facet {
				return
			}
		}
		out = append(out, facet)
	}
	for _, answer := range answers {
		add(answer.Extra)
	}
	for _, answer := range answers {
		add(answer.Chip)
	}
	return out
}

func searchCacheKey(decisionText string, answers []model.ClarifyAnswer) string {
	parts := make([]string, 0, len(answers)+2)
	parts = append(parts, "search-v5", decisionText)
	normalized := make([]string, 0, len(answers))
	for _, answer := range answers {
		normalized = append(normalized, answer.QuestionID+"\x1f"+answer.Chip+"\x1f"+answer.Extra)
	}
	sort.Strings(normalized)
	parts = append(parts, normalized...)
	return cacheKey("engine:search:v5:", parts...)
}

// bannedQueryWords must never appear in a reverse query: they turn the search
// into a shopping/review feed instead of real regret testimony.
var bannedQueryWords = []string{
	"测评", "评测", "推荐", "排行榜", "榜单", "选购指南", "选购", "对比",
	"横评", "实测", "闭眼入", "保姆级", "种草", "导购", "top5", "top10",
	"怎么选", "如何选", "值得买", "优惠券", "国补",
}

// buildRegretQueries is the fixed 3-angle first-person regret plan. The first
// query carries the user's key context; all three use complaint language and
// none contains a shopping-guide word.
func buildRegretQueries(topic string, facets []string) []string {
	core := sanitizeQueryCore(topic)
	if core == "" {
		core = "这个决定"
	}
	context := make([]string, 0, 2)
	for _, facet := range facets {
		cleaned := sanitizeQueryCore(facet)
		if cleaned == "" {
			continue
		}
		context = append(context, cleaned)
		if len(context) == 2 {
			break
		}
	}
	first := strings.TrimSpace(core + " " + strings.Join(context, " ") + " 后悔 劝退")
	queries := []string{
		first,
		core + " 踩坑 吐槽 崩溃",
		core + " 闲置 避雷 真实体验",
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(queries))
	for _, query := range queries {
		query = strings.Join(strings.Fields(query), " ")
		if query == "" || seen[query] {
			continue
		}
		seen[query] = true
		out = append(out, truncatePlain(query, 100))
	}
	return out
}

func sanitizeQueryCore(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	for _, banned := range bannedQueryWords {
		for {
			index := strings.Index(lower, banned)
			if index < 0 {
				break
			}
			s = s[:index] + " " + s[index+len(banned):]
			lower = strings.ToLower(s)
		}
	}
	return strings.Join(strings.Fields(s), " ")
}

func truncatePlain(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

func globalComplaintQuery(topic string) string {
	core := sanitizeQueryCore(topic)
	if core == "" {
		core = "这个决定"
	}
	return truncatePlain(core+" 后悔 吐槽 避雷 真实体验", 100)
}

// sourceItems filters raw retrieval items through the v0.3 relevance gate before
// the review classifier runs. A candidate that is not about this decision can
// never become a card, no matter how many regret words it contains.
func sourceItems(items []searchItem, topic string) []search.SourceItem {
	if len(items) == 0 {
		return nil
	}
	genericTopic := topic == "" || topic == "这个决定"
	out := make([]search.SourceItem, 0, len(items))
	for _, entry := range items {
		item := entry.item
		if !usableItem(item) {
			continue
		}
		if relevanceScore(item, topic, genericTopic) <= 0 {
			continue
		}
		published := item.Published()
		year := 0
		if !published.IsZero() {
			year = published.Year()
		}
		out = append(out, search.SourceItem{
			ContentID: item.ContentID,
			Title:     item.Title,
			URL:       itemURL(item),
			Body:      itemText(item),
			Comments:  append([]string(nil), item.Comments...),
			Votes:     item.VoteUpCount,
			Year:      year,
			Author:    item.AuthorName,
			Published: published,
			IsGlobal:  item.IsGlobal || entry.origin >= 3,
		})
	}
	return out
}

func usableItem(item zhihu.Item) bool {
	if itemURL(item) == "" {
		return false
	}
	if strings.Contains(strings.ToLower(item.ContentType), "video") {
		return false
	}
	title := strings.TrimSpace(item.Title)
	text := itemText(item)
	if title == "" && text == "" {
		return false
	}
	joined := title + " " + text
	for _, ad := range []string{"本文为广告", "广告推广", "商务合作请联系", "点击购买"} {
		if strings.Contains(joined, ad) {
			return false
		}
	}
	return true
}

func itemURL(item zhihu.Item) string {
	if url := strings.TrimSpace(item.CleanURL); url != "" {
		return url
	}
	return strings.TrimSpace(item.URL)
}

func itemText(item zhihu.Item) string {
	if text := strings.TrimSpace(item.CleanContentText); text != "" {
		return text
	}
	return strings.TrimSpace(item.ContentText)
}

var regretKeywords = []string{
	"后悔", "踩坑", "劝退", "缺点", "翻车", "闲置", "吃灰", "维修", "维护",
	"耗材", "清理", "噪音", "占地方", "折价", "二手", "转卖", "贵", "超支",
	"麻烦", "时间成本", "售后", "故障", "退货", "不适合", "鸡肋", "坑",
}

func relevanceScore(item zhihu.Item, topic string, genericTopic bool) int {
	title := strings.ToLower(strings.TrimSpace(item.Title))
	text := strings.ToLower(itemText(item))
	haystack := title + "\x00" + text
	score := 0
	if !genericTopic {
		// A card whose title is primarily another appliance must not enter a
		// product search just because its body mentions the target in passing.
		if topicIsProduct(topic) {
			if titleProduct, ok := canonicalProductIn(title); ok {
				topicProduct, _, _ := productFamilyFor(topic)
				if titleProduct != topicProduct {
					titleHasTopic := false
					for _, alias := range topicAliases(topic) {
						if alias != "" && strings.Contains(title, alias) {
							titleHasTopic = true
							break
						}
					}
					if !titleHasTopic {
						return 0
					}
				}
			}
		}
		// Hard gate: product topics require an explicit product alias. Bigram
		// overlap alone ("机器" inside an air-conditioner post) is not enough.
		if !textMatchesTopic(haystack, topic) {
			return 0
		}
		score += 6
		aliases := topicAliases(topic)
		for _, alias := range aliases {
			if alias == "" {
				continue
			}
			if strings.Contains(title, alias) {
				score += 4
			}
			if strings.Contains(text, alias) {
				score += 2
			}
		}
	}
	regretHits := 0
	for _, keyword := range regretKeywords {
		if strings.Contains(haystack, keyword) {
			regretHits++
		}
	}
	if regretHits > 4 {
		regretHits = 4
	}
	score += regretHits
	if item.VoteUpCount >= 1000 {
		score += 2
	} else if item.VoteUpCount >= 100 {
		score++
	}
	if item.IsGlobal && score > 0 {
		score++
	}
	if genericTopic && regretHits == 0 && !item.IsGlobal {
		return 0
	}
	return score
}

func topicBigrams(topic string) []string {
	runes := []rune(strings.TrimSpace(topic))
	if len(runes) < 2 {
		return nil
	}
	out := make([]string, 0, len(runes)-1)
	for i := 0; i+1 < len(runes); i++ {
		out = append(out, string(runes[i:i+2]))
	}
	return out
}

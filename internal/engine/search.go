package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"

	"fanzhesou/internal/model"
	"fanzhesou/internal/preprobe"
	"fanzhesou/internal/trace"
	"fanzhesou/internal/zhihu"
)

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

// Search runs the v0.5 planning-informed funnel and emits the contract events
// plan, stage, evidence, evidence_append, regret, regret_append and summary. The
// server adds meta/done. It degrades rather than failing when a source or the LLM
// is unavailable; only invalid input or a cancelled context returns an error.
func (s *Service) Search(ctx context.Context, decision *model.Decision, answers []model.ClarifyAnswer, byokKey string, emit func(event string, data any)) (result model.SearchResult, err error) {
	// Trace installation is the only non-behavioural side effect: the collector
	// records what the funnel decided and is written once, after Search returns.
	if recorder := trace.FromContext(ctx); recorder != nil && recorder.Enabled() {
		tr := newSearchTrace(recorder)
		ctx = withSearchTrace(ctx, tr)
		defer func() { tr.finalize(result, err) }()
	}
	if !validDecision(decision) {
		return model.SearchResult{}, ErrInvalidDecision
	}
	if err := ctx.Err(); err != nil {
		return model.SearchResult{}, err
	}
	now := s.now()
	plan, plannerCalls, _ := s.planDecision(ctx, decision, answers, byokKey, "search")
	// v0.5 keeps feedback records for the archive/community pages, but no longer
	// feeds same-topic feedback into search, generation or the result page.
	if err := ctx.Err(); err != nil {
		return model.SearchResult{}, err
	}
	emitEvent(emit, "plan", planEventFor(plan))

	key := searchCacheKeyV04(decision.DecisionText, answers, plan)
	if cached, ok := s.loadCachedSearch(ctx, key); ok {
		cached.DecisionID = decision.ID
		cached.LLMCalls = 0
		cached.ZhihuCalls = 0
		if tr := searchTraceFrom(ctx); tr != nil {
			tr.noteCacheHit("search")
		}
		emitCachedSearchEvents(emit, cached)
		return cached, nil
	}

	emitStage(emit, "zhihu", "running", "知乎反向搜索", planSearchDetail(plan))
	emitStage(emit, "global", "running", "全网实时信息", "用户吐槽与踩坑")

	var leader bool
	flightKey := retrievalFlightKeyV04(plan, answers)
	value, err, _ := s.flight.Do(flightKey, func() (any, error) {
		leader = true
		flightExecutions.Add(1)
		if cached, ok := s.loadCachedSearch(ctx, key); ok {
			if tr := searchTraceFrom(ctx); tr != nil {
				tr.noteCacheHit("search")
			}
			return &funnelResultV04{result: cached, first: cached}, nil
		}
		return s.runFunnelV04(ctx, decision, answers, plan, now, byokKey, emit)
	})
	if err != nil {
		return model.SearchResult{}, err
	}
	flight, ok := value.(*funnelResultV04)
	if !ok || flight == nil {
		return model.SearchResult{}, errors.New("engine: empty search result")
	}

	out := cloneSearchResult(flight.result)
	out.DecisionID = decision.ID
	out.LLMCalls += plannerCalls
	switch {
	case flight.first.GeneratedAt == out.GeneratedAt && !leader:
		if tr := searchTraceFrom(ctx); tr != nil {
			tr.noteCacheHit("flight")
		}
		out.CacheHit = true
		out.LLMCalls = 0
		out.ZhihuCalls = 0
	case !leader:
		if tr := searchTraceFrom(ctx); tr != nil {
			tr.noteCacheHit("flight")
		}
		out.CacheHit = true
		out.LLMCalls = 0
		out.ZhihuCalls = 0
		flightFollowers.Add(1)
		flightCallsAvoided.Add(int64(flight.result.ZhihuCalls + flight.result.LLMCalls))
	case flight.gapUsed:
		// The first pass already emitted accepted evidence; append only the gap.
		emitStage(emit, "compose", "done", "整理后悔点", "第一轮已通过校验，增量补搜仅追加新结论")
		verifyDetail := "补搜后复核新结论"
		if detail := stanceGateDetail(flight.gapGateStats); detail != "" {
			verifyDetail += "（" + detail + "）"
		}
		emitStage(emit, "verify", "running", "语义核验", verifyDetail)
		emitFirstPass(emit, flight.first)
		emitGapAppend(emit, out)
		emitStage(emit, "verify", "done", "语义核验", verifyV04Detail(out.Verification))
	default:
		detail := composeV04Detail(out.LLMCalls, len(out.Evidence))
		if flight.gapSearched {
			// The gap queries reached Zhihu but produced no accepted claim; say so
			// instead of pretending no gap round ran (zhihu_calls still shows it).
			detail += "；补搜已执行但未追加新结论"
		}
		emitStage(emit, "compose", "done", "整理后悔点", detail)
		emitStage(emit, "verify", "running", "语义核验", "")
		emitFirstPass(emit, out)
		emitStage(emit, "verify", "done", "语义核验", verifyV04Detail(out.Verification))
	}
	if !leader {
		emitCachedSearchEvents(emit, out)
	}
	if len(out.Evidence) > 0 {
		if data, err := json.Marshal(out); err == nil {
			s.cacheSet(ctx, key, data, searchCacheTTL)
		}
	}
	return out, nil
}

func emitFirstPass(emit func(event string, data any), result model.SearchResult) {
	if len(result.Evidence) == 0 {
		return
	}
	emitEvent(emit, "evidence", evidenceEvent{Cards: result.Evidence})
	emitEvent(emit, "regret", regretEvent{Points: result.RegretPoints})
	if strings.TrimSpace(result.Summary) != "" {
		emitEvent(emit, "summary", summaryEvent{Summary: result.Summary, Mode: result.Mode})
	}
}

func emitGapAppend(emit func(event string, data any), final model.SearchResult) {
	// The incremental round re-runs the minimum-cover build. Card numbers are
	// not stable across that rebuild: a new gap sentence can take N6 while an
	// existing card moves to N7. Appending only cards whose N is new therefore
	// leaves stale cards at N6/N7 and makes the new points cite the wrong cells.
	// Refresh the complete lists instead; the web client merges by N/ID.
	if len(final.Evidence) > 0 {
		emitEvent(emit, "evidence_append", evidenceAppendEvent{Cards: final.Evidence, Replace: true})
	}
	if len(final.RegretPoints) > 0 {
		emitEvent(emit, "regret_append", regretAppendEvent{Points: final.RegretPoints, Replace: true})
	}
	if strings.TrimSpace(final.Summary) != "" {
		emitEvent(emit, "summary", summaryEvent{Summary: final.Summary, Mode: final.Mode})
	}
}

func composeV04Detail(llmCalls, evidenceCount int) string {
	if evidenceCount == 0 {
		return "没有可用真实来源，不生成后悔点"
	}
	if llmCalls > 0 {
		return fmt.Sprintf("DeepSeek %d 次，含规划/生成/语义核验", llmCalls)
	}
	return "未调用 AI，按候选句确定性选取"
}

func verifyV04Detail(stats model.VerificationStats) string {
	if stats.GapSearchUsed {
		return fmt.Sprintf("已核验：支持 %d / 收窄 %d / 丢弃 %d；补搜 %d 次，仅追加增量", stats.Supported, stats.Partial, stats.Unsupported, stats.GapCalls)
	}
	return fmt.Sprintf("已核验：支持 %d / 收窄 %d / 丢弃 %d", stats.Supported, stats.Partial, stats.Unsupported)
}

// stanceGateDetail renders one gate pass for a stage event. Every stanceStats
// counter is reported so the stats are never computed and dropped: Judged is the
// number of sentences with one well-formed judgment, Regret/Negative are the
// sentences kept, and Rejected is the number the gate did not keep.
func stanceGateDetail(stats stanceStats) string {
	if stats.Judged == 0 && stats.Rejected == 0 {
		return ""
	}
	return fmt.Sprintf("语义闸门判定 %d：REGRET %d / NEGATIVE %d / 丢弃 %d", stats.Judged, stats.Regret, stats.Negative, stats.Rejected)
}

func planSearchDetail(plan QueryPlan) string {
	if plan.isCompare() {
		return "对比检索 · " + strings.Join(plan.optionLabels(), " vs ")
	}
	return "单方案反搜 · " + plan.CoreEntity
}

func planEventFor(plan QueryPlan) planEvent {
	options, _ := plan.summaryModel()
	queries := make([]string, 0)
	seen := map[string]bool{}
	for _, query := range plan.queries() {
		if query.Query == "" || seen[query.Query] {
			continue
		}
		seen[query.Query] = true
		queries = append(queries, query.Query)
	}
	return planEvent{Mode: plan.Mode, CoreEntity: plan.CoreEntity, Options: options, Queries: queries, ExcludeNoise: plan.ExcludeNoise}
}

func emitCachedSearchEvents(emit func(event string, data any), result model.SearchResult) {
	emitStage(emit, "zhihu", "skipped", "知乎反向搜索", "6小时缓存命中")
	emitStage(emit, "global", "skipped", "全网实时信息", "6小时缓存命中")
	emitStage(emit, "compose", "done", "整理后悔点", "使用缓存结果")
	emitStage(emit, "verify", "done", "语义核验", "缓存结果已通过两级校验")
	emitEvent(emit, "evidence", evidenceEvent{Cards: result.Evidence})
	emitEvent(emit, "regret", regretEvent{Points: result.RegretPoints})
	if strings.TrimSpace(result.Summary) != "" {
		emitEvent(emit, "summary", summaryEvent{Summary: result.Summary, Mode: result.Mode})
	}
}

func (s *Service) loadCachedSearch(ctx context.Context, key string) (model.SearchResult, bool) {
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
	out.RegretPoints = cloneRegretPoints(in.RegretPoints)
	out.Options = append([]model.DecisionOption(nil), in.Options...)
	out.OptionRegrets = make([]model.OptionRegret, len(in.OptionRegrets))
	for index, option := range in.OptionRegrets {
		option.RegretPoints = cloneRegretPoints(option.RegretPoints)
		option.CardNs = append([]int(nil), option.CardNs...)
		out.OptionRegrets[index] = option
	}
	out.Verification.GapQueries = append([]string(nil), in.Verification.GapQueries...)
	return out
}

func cloneRegretPoints(in []model.RegretPoint) []model.RegretPoint {
	out := make([]model.RegretPoint, len(in))
	for index, point := range in {
		if point.Citations != nil {
			point.Citations = append([]int(nil), point.Citations...)
		}
		point.EvidenceIDs = append([]string(nil), point.EvidenceIDs...)
		out[index] = point
	}
	return out
}

func retrievalFlightKeyV04(plan QueryPlan, answers []model.ClarifyAnswer) string {
	normalized := make([]string, 0, len(answers))
	for _, answer := range answers {
		normalized = append(normalized, answer.QuestionID+"\x1f"+answer.Chip+"\x1f"+answer.Extra)
	}
	sort.Strings(normalized)
	parts := append([]string{"flight-v4", plan.Mode, plan.CoreEntity, strings.Join(plan.optionLabels(), "|")}, normalized...)
	return cacheKey("engine:flight:v5:", parts...)
}

func searchCacheKeyV04(decisionText string, answers []model.ClarifyAnswer, plan QueryPlan) string {
	parts := make([]string, 0, len(answers)+8)
	queries := make([]string, 0, 6)
	for _, query := range plan.queries() {
		queries = append(queries, query.Option+"\x1f"+query.Query)
	}
	// The plan's actual queries are part of the key: the planner can return the
	// same labels but different angles, and an old cached card set must not mask
	// a retrieval/classifier fix. Version bumped for the v0.4 evidence fixes.
	parts = append(parts, "search-v9", decisionText, plan.Mode, plan.CoreEntity,
		strings.Join(plan.optionLabels(), "|"),
		strings.Join(queries, "|"),
		plan.GlobalQuery,
		strings.Join(plan.ExcludeNoise, "|"))
	normalized := make([]string, 0, len(answers))
	for _, answer := range answers {
		normalized = append(normalized, answer.QuestionID+"\x1f"+answer.Chip+"\x1f"+answer.Extra)
	}
	sort.Strings(normalized)
	parts = append(parts, normalized...)
	return cacheKey("engine:search:v10:", parts...)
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

// bannedQueryWords must never appear in a reverse query: they turn the search
// into a shopping/review feed instead of real regret testimony.
var bannedQueryWords = []string{
	"测评", "评测", "推荐", "排行榜", "榜单", "选购指南", "选购", "对比",
	"横评", "实测", "闭眼入", "保姆级", "种草", "导购", "top5", "top10",
	"怎么选", "如何选", "值得买", "优惠券", "国补",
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

func usableItem(item zhihu.Item) bool {
	ok, _ := usableItemDetail(item)
	return ok
}

// usableItemDetail is usableItem plus the exact reason an item was rejected.
// The boolean is identical to usableItem; the reason is observation-only.
func usableItemDetail(item zhihu.Item) (bool, string) {
	if itemURL(item) == "" {
		return false, "missing url"
	}
	if strings.Contains(strings.ToLower(item.ContentType), "video") {
		return false, "video content_type: " + item.ContentType
	}
	title := strings.TrimSpace(item.Title)
	text := itemText(item)
	if title == "" && text == "" {
		return false, "empty title and body"
	}
	joined := title + " " + text
	for _, ad := range []string{"本文为广告", "广告推广", "商务合作请联系", "点击购买"} {
		if strings.Contains(joined, ad) {
			return false, "ad phrase: " + ad
		}
	}
	return true, ""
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

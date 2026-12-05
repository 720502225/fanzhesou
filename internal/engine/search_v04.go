package engine

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"fanzhesou/internal/model"
	"fanzhesou/internal/search"
	"fanzhesou/internal/zhihu"
)

type searchItemV04 struct {
	item   zhihu.Item
	origin int
	option string
}

type retrievalOutcomeV04 struct {
	items            []searchItemV04
	zhihuSearchCalls int
	globalCalls      int
	failures         int
	tech             bool
	preprobeUsed     bool
	hasZhihu         bool
}

type funnelResultV04 struct {
	result     model.SearchResult
	first      model.SearchResult
	firstCards int
	gapUsed    bool
}

type planEvent struct {
	Mode         string                 `json:"decision_mode"`
	CoreEntity   string                 `json:"core_entity"`
	Options      []model.DecisionOption `json:"options,omitempty"`
	Queries      []string               `json:"queries,omitempty"`
	ExcludeNoise []string               `json:"exclude_noise,omitempty"`
}

type summaryEvent struct {
	Summary string `json:"summary"`
	Mode    string `json:"decision_mode"`
}

type evidenceAppendEvent struct {
	Cards []model.EvidenceCard `json:"cards"`
	// Replace marks a refresh of the whole card list. The gap round renumbers
	// cards, so an N-only append would leave stale cards at existing positions.
	Replace bool `json:"replace,omitempty"`
}

type regretAppendEvent struct {
	Points []model.RegretPoint `json:"points"`
	// Replace marks a refresh of the whole point list, including narrowed or
	// dropped first-pass points that an append-only merge would keep stale.
	Replace bool `json:"replace,omitempty"`
}

// runFunnelV04 performs one planning-informed retrieval and the two-level
// verifier, then optionally one incremental gap round. It intentionally keeps
// the first pass separate from the final result so the HTTP layer can stream
// accepted conclusions before an incremental append.
func (s *Service) runFunnelV04(
	ctx context.Context,
	decision *model.Decision,
	answers []model.ClarifyAnswer,
	plan QueryPlan,
	dataset model.DatasetStats,
	now time.Time,
	byokKey string,
	emit func(event string, data any),
) (*funnelResultV04, error) {
	outcome := s.fetchRetrievalV04(ctx, decision.DecisionText, plan, now, emit)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	candidates := search.BuildCandidates(sourceItemsV04(outcome.items, plan, decision.DecisionText))
	if len(candidates) == 0 {
		empty := emptySearchResult(decision.ID, dataset, now)
		return &funnelResultV04{result: empty, first: empty}, nil
	}
	pool := search.BuildAtomicPool(candidates)
	emitStage(emit, "compose", "running", "整理后悔点与反悔代价", fmt.Sprintf("%d 个来源 / %d 个原子句", len(candidates), len(pool)))

	llmCalls := 0
	degraded := false
	payload, calls, err := s.generateClaims(ctx, decision, answers, plan, pool, dataset, byokKey, nil)
	llmCalls += calls
	if err != nil || len(payload.Points) == 0 {
		degraded = true
		payload = deterministicGeneration(plan, pool, dataset)
	}
	level1 := level1Filter(payload, plan, pool)
	if len(level1.Points) == 0 && len(level1.Costs) == 0 {
		degraded = true
		payload = deterministicGeneration(plan, pool, dataset)
		level1 = level1Filter(payload, plan, pool)
	}
	// A model may under-fill one side of a comparison even though the pool
	// already has valid sentences for it. Fill from the same atomic pool before
	// spending a补搜 call; these points still go through both verifier levels.
	level1 = fillMissingPoints(plan, pool, level1)
	stats := level1.Stats
	accepted := level1
	verifierQueries := []string(nil)
	if s.llmConfigured(byokKey) {
		verified, gaps, verifyCalls, verifyErr := s.verifyClaims(ctx, decision, answers, plan, level1, search.AtomicByID(pool), byokKey)
		llmCalls += verifyCalls
		if verifyErr != nil {
			degraded = true
			stats.Supported = len(level1.Points) + len(level1.Costs)
		} else {
			accepted = verified
			verifierQueries = gaps
			stats = verified.Stats
		}
	} else {
		degraded = true
		stats.Supported = len(level1.Points) + len(level1.Costs)
	}
	// Post-verification top-up: if a verifier row omission dropped the only N卡
	// point, refill it deterministically from the same atomic pool. The fill
	// points are exact quotes, so they do not need another semantic pass.
	beforeFill := len(accepted.Points)
	accepted = fillMissingPoints(plan, pool, accepted)
	if added := len(accepted.Points) - beforeFill; added > 0 {
		stats.Supported += added
	}
	accepted = backfillCosts(plan, accepted, search.AtomicByID(pool))

	cards, points, cost, optionRegrets, summary, stats := finalizeBuild(plan, accepted, pool, dataset, now, stats)
	first := buildResult(decision.ID, plan, dataset, cards, points, cost, optionRegrets, summary, stats, now, outcome, llmCalls, degraded)
	first.LLMCalls = llmCalls
	first.ZhihuCalls = outcome.zhihuSearchCalls
	first.Degraded = degraded

	result := first
	gapUsed := false
	gapQueriesUsed := []string(nil)
	gapCallsUsed := 0
	gap := computeGaps(plan, accepted, verifierQueries)
	if len(gap.Items) > 0 && len(gap.Queries) > 0 && s.deps.Zhihu != nil && s.deps.Zhihu.HasSecret() {
		gapUsed = true
		gapQueriesUsed = append([]string(nil), gap.Queries...)
		newItems, gapCalls, _ := s.fetchGapQueries(ctx, plan, gap.Queries)
		gapCallsUsed = gapCalls
		if len(newItems) > 0 {
			gapCandidates := search.BuildCandidates(sourceItemsV04(newItems, plan, decision.DecisionText))
			gapPool := prefixAtomicPool(search.BuildAtomicPool(gapCandidates), "G1")
			if len(gapPool) > 0 {
				gapPayload, gapGenerateCalls, gapErr := s.generateClaims(ctx, decision, answers, plan, gapPool, dataset, byokKey, &gap)
				llmCalls += gapGenerateCalls
				if gapErr == nil && len(gapPayload.Points) > 0 {
					gapLevel1 := level1Filter(gapPayload, plan, gapPool)
					merged := mergeLevel1(accepted, gapLevel1)
					allPool := append(append([]search.AtomicSentence{}, pool...), gapPool...)
					merged = fillMissingPoints(plan, allPool, merged)
					gapStats := stats
					gapStats.Level1Rejected += gapLevel1.Stats.Level1Rejected
					if s.llmConfigured(byokKey) {
						verified, _, verifyCalls2, verifyErr2 := s.verifyClaims(ctx, decision, answers, plan, merged, search.AtomicByID(allPool), byokKey)
						llmCalls += verifyCalls2
						if verifyErr2 == nil {
							merged = verified
							gapStats = verified.Stats
							gapStats.Level1Rejected += gapLevel1.Stats.Level1Rejected
						}
					}
					// Same post-verification top-up contract as the first pass.
					beforeGapFill := len(merged.Points)
					merged = fillMissingPoints(plan, allPool, merged)
					if added := len(merged.Points) - beforeGapFill; added > 0 {
						gapStats.Supported += added
					}
					merged = backfillCosts(plan, merged, search.AtomicByID(allPool))
					cards2, points2, cost2, options2, summary2, gapStats := finalizeBuild(plan, merged, allPool, dataset, now, gapStats)
					result = buildResult(decision.ID, plan, dataset, cards2, points2, cost2, options2, summary2, gapStats, now, outcome, llmCalls, degraded)
					result.LLMCalls = llmCalls
					result.ZhihuCalls = outcome.zhihuSearchCalls + gapCalls
					result.Degraded = degraded
				}
			}
		}
	}
	if gapUsed {
		// The stats always report the queries that actually reached Zhihu, not the
		// verifier's suggestions that were trimmed away by the two-query cap.
		result.Verification.GapSearchUsed = true
		result.Verification.GapQueries = append([]string(nil), gapQueriesUsed...)
		result.Verification.GapCalls = gapCallsUsed
		result.LLMCalls = llmCalls
		result.ZhihuCalls = outcome.zhihuSearchCalls + gapCallsUsed
	}
	if len(result.Evidence) == 0 {
		degraded = true
		result.Degraded = true
	}
	return &funnelResultV04{result: result, first: first, firstCards: len(first.Evidence), gapUsed: gapUsed}, nil
}

func buildResult(
	decisionID string,
	plan QueryPlan,
	dataset model.DatasetStats,
	cards []model.EvidenceCard,
	points []model.RegretPoint,
	cost model.ExitCost,
	optionRegrets []model.OptionRegret,
	summary string,
	stats model.VerificationStats,
	now time.Time,
	outcome retrievalOutcomeV04,
	llmCalls int,
	degraded bool,
) model.SearchResult {
	options, core := plan.summaryModel()
	return model.SearchResult{
		DecisionID:    decisionID,
		Mode:          plan.Mode,
		CoreEntity:    core,
		Options:       options,
		OptionRegrets: optionRegrets,
		Summary:       summary,
		Evidence:      cards,
		RegretPoints:  points,
		ExitCost:      cost,
		Dataset:       dataset,
		Verification:  stats,
		GeneratedAt:   now.UTC().Format(time.RFC3339),
		LLMCalls:      llmCalls,
		ZhihuCalls:    outcome.zhihuSearchCalls,
		Degraded:      degraded,
	}
}

func emptySearchResult(decisionID string, dataset model.DatasetStats, now time.Time) model.SearchResult {
	return model.SearchResult{
		DecisionID:   decisionID,
		Evidence:     []model.EvidenceCard{},
		RegretPoints: []model.RegretPoint{},
		ExitCost:     fallbackExitCost(dataset, nil),
		Dataset:      dataset,
		GeneratedAt:  now.UTC().Format(time.RFC3339),
		Degraded:     true,
	}
}

func (s *Service) fetchRetrievalV04(
	ctx context.Context,
	decisionText string,
	plan QueryPlan,
	now time.Time,
	emit func(event string, data any),
) retrievalOutcomeV04 {
	client := s.deps.Zhihu
	outcome := retrievalOutcomeV04{tech: isTechDecision(decisionText)}
	if client == nil || !client.HasSecret() {
		emitStage(emit, "zhihu", "skipped", "知乎反向搜索", "未配置知乎凭证，跳过真实检索")
		emitStage(emit, "global", "skipped", "全网实时信息", "未配置知乎凭证，跳过真实检索")
		return outcome
	}
	outcome.hasZhihu = true
	preprobeItems, preprobeUsed := s.loadPreprobeItems(ctx, decisionText)
	outcome.preprobeUsed = preprobeUsed
	if preprobeUsed {
		for _, item := range preprobeItems {
			item.IsGlobal = false
			outcome.items = append(outcome.items, searchItemV04{item: item, origin: 0})
		}
	}
	queries := plan.queries()
	if len(queries) > 6 {
		queries = queries[:6]
	}
	if preprobeUsed && len(queries) > 0 {
		// Clarify already spent one zhihu_search on the pre-probe. Reuse that
		// angle and execute only the remaining plan queries.
		queries = queries[1:]
	}
	outcome.zhihuSearchCalls = len(queries)

	var mu = make(chan struct{}, 1)
	mu <- struct{}{}
	var items []searchItemV04
	failures := 0
	add := func(resp *zhihu.SearchResponse, origin int, option string) {
		if resp == nil {
			return
		}
		<-mu
		for _, item := range resp.Items {
			items = append(items, searchItemV04{item: item, origin: origin, option: option})
		}
		mu <- struct{}{}
	}

	globalCalls := 1
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(6)
	for index, query := range queries {
		origin := index
		queryCopy := query
		g.Go(func() error {
			resp, err := client.Search(gctx, queryCopy.Query, 10)
			if err != nil {
				<-mu
				failures++
				mu <- struct{}{}
				return nil
			}
			add(resp, origin, queryCopy.Option)
			return nil
		})
	}
	globalQuery := plan.GlobalQuery
	if strings.TrimSpace(globalQuery) == "" {
		globalQuery = globalComplaintQuery(plan.CoreEntity)
	}
	g.Go(func() error {
		resp, err := client.GlobalSearch(gctx, globalQuery, 10, "realtime", "")
		if err != nil {
			<-mu
			failures++
			mu <- struct{}{}
			return nil
		}
		add(resp, 3, "")
		return nil
	})
	if outcome.tech && !plan.isCompare() {
		globalCalls++
		g.Go(func() error {
			resp, err := client.GlobalSearch(gctx, githubQuery(plan.CoreEntity), 5, "realtime", "host=github.com")
			if err != nil {
				<-mu
				failures++
				mu <- struct{}{}
				return nil
			}
			add(resp, 4, "")
			return nil
		})
	}
	_ = g.Wait()
	outcome.items = append(outcome.items, items...)
	sort.SliceStable(outcome.items, func(i, j int) bool {
		if outcome.items[i].origin != outcome.items[j].origin {
			return outcome.items[i].origin < outcome.items[j].origin
		}
		if outcome.items[i].item.VoteUpCount != outcome.items[j].item.VoteUpCount {
			return outcome.items[i].item.VoteUpCount > outcome.items[j].item.VoteUpCount
		}
		return outcome.items[i].item.ContentID < outcome.items[j].item.ContentID
	})
	outcome.globalCalls = globalCalls
	outcome.failures = failures
	zhihuCount := countV04(outcome.items, 0, 1)
	zhihuDetail := fmt.Sprintf("%d 次查询，%d 条结果", outcome.zhihuSearchCalls, zhihuCount)
	if preprobeUsed {
		zhihuDetail += "，复用澄清预探（未重复调用）"
	}
	if failures > 0 {
		zhihuDetail += "，部分查询失败"
	}
	emitStage(emit, "zhihu", "done", "知乎反向搜索", zhihuDetail)
	globalDetail := fmt.Sprintf("%d 次查询，%d 条结果", globalCalls, countV04(outcome.items, 3, 4))
	if outcome.tech && !plan.isCompare() {
		globalDetail += "，含 GitHub 技术源"
	}
	if failures > 0 {
		globalDetail += "，部分查询失败"
	}
	emitStage(emit, "global", "done", "全网实时信息", globalDetail)
	return outcome
}

func (s *Service) fetchGapQueries(ctx context.Context, plan QueryPlan, queries []string) ([]searchItemV04, int, int) {
	client := s.deps.Zhihu
	if client == nil || !client.HasSecret() || len(queries) == 0 {
		return nil, 0, 0
	}
	items := make([]searchItemV04, 0)
	calls := 0
	failures := 0
	for _, query := range queries {
		option := optionForQuery(plan, query)
		resp, err := client.Search(ctx, query, 8)
		calls++
		if err != nil {
			failures++
			continue
		}
		for _, item := range resp.Items {
			items = append(items, searchItemV04{item: item, origin: 0, option: option})
		}
	}
	return items, calls, failures
}

func optionForQuery(plan QueryPlan, query string) string {
	lower := strings.ToLower(query)
	for _, option := range plan.Options {
		if strings.Contains(lower, strings.ToLower(option.Label)) || strings.Contains(lower, strings.ToLower(option.Expanded)) {
			return option.Label
		}
	}
	return ""
}

func dropQuery(queries []plannedQuery, query string) []plannedQuery {
	query = strings.TrimSpace(strings.ToLower(query))
	out := queries[:0]
	removed := false
	for _, candidate := range queries {
		if !removed && strings.ToLower(strings.TrimSpace(candidate.Query)) == query {
			removed = true
			continue
		}
		out = append(out, candidate)
	}
	return out
}

func countV04(items []searchItemV04, origins ...int) int {
	allowed := map[int]bool{}
	for _, origin := range origins {
		allowed[origin] = true
	}
	n := 0
	for _, item := range items {
		if allowed[item.origin] {
			n++
		}
	}
	return n
}

func sourceItemsV04(items []searchItemV04, plan QueryPlan, decisionText string) []search.SourceItem {
	if len(items) == 0 {
		return nil
	}
	genericTopic := plan.CoreEntity == "" || plan.CoreEntity == "这个决定"
	out := make([]search.SourceItem, 0, len(items))
	for _, entry := range items {
		item := entry.item
		if !usableItem(item) {
			continue
		}
		if relevanceScore(item, plan.CoreEntity, genericTopic) <= 0 {
			continue
		}
		text := item.Title + "\x00" + itemText(item)
		if isNoise(item.Title, plan.ExcludeNoise, decisionText) {
			continue
		}
		option := entry.option
		if plan.isCompare() {
			// Reverse queries can overlap and the same result may arrive from
			// both an A-card query and an N-card query. Prefer the option that
			// the title actually names; otherwise keep the query option.
			if named := optionNamedIn(text, plan); named != "" {
				if option == "" || !strings.Contains(strings.ToLower(text), strings.ToLower(option)) {
					option = named
				}
			}
			option = normalizeOptionLabel(plan, option)
		} else {
			option = ""
		}
		published := item.Published()
		year := 0
		if !published.IsZero() {
			year = published.Year()
		}
		out = append(out, search.SourceItem{
			ContentID: item.ContentID,
			Option:    option,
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

func isNoise(text string, noise []string, decisionText string) bool {
	lower := strings.ToLower(text)
	decisionLower := strings.ToLower(decisionText)
	for _, raw := range noise {
		term := strings.ToLower(strings.TrimSpace(raw))
		if term == "" || strings.Contains(decisionLower, term) {
			continue
		}
		if strings.Contains(lower, term) {
			return true
		}
	}
	return false
}

func optionNamedIn(text string, plan QueryPlan) string {
	lower := strings.ToLower(text)
	best := ""
	bestIndex := len(lower) + 1
	for _, option := range plan.Options {
		needles := []string{option.Label, option.Expanded}
		needles = append(needles, optionTokens(option)...)
		for _, needle := range needles {
			needle = strings.ToLower(strings.TrimSpace(needle))
			if needle == "" {
				continue
			}
			if index := strings.Index(lower, needle); index >= 0 && index < bestIndex {
				best = option.Label
				bestIndex = index
			}
		}
	}
	return best
}

// prefixAtomicPool gives the incremental round globally unique IDs. It also
// prevents a new high-vote source from renumbering the cards already shown.
func prefixAtomicPool(pool []search.AtomicSentence, prefix string) []search.AtomicSentence {
	out := make([]search.AtomicSentence, 0, len(pool))
	for _, sentence := range pool {
		sentence.ID = prefix + "_" + sentence.ID
		sentence.SourceKey = prefix + "_" + sentence.SourceKey
		out = append(out, sentence)
	}
	return out
}

func mergeLevel1(base, extra level1Result) level1Result {
	out := base
	for _, point := range extra.Points {
		point.ID = "g" + point.ID
		if !hasPoint(out.Points, point) {
			out.Points = append(out.Points, point)
		}
	}
	for _, cost := range extra.Costs {
		cost.ID = "g" + cost.ID
		if !hasCost(out.Costs, cost) {
			out.Costs = append(out.Costs, cost)
		}
	}
	return out
}

func hasPoint(points []generatedPoint, candidate generatedPoint) bool {
	for _, point := range points {
		if strings.EqualFold(point.Title, candidate.Title) && strings.EqualFold(point.Detail, candidate.Detail) {
			return true
		}
	}
	return false
}

func hasCost(costs []generatedCost, candidate generatedCost) bool {
	for _, cost := range costs {
		if cost.Option == candidate.Option && cost.Kind == candidate.Kind && strings.EqualFold(cost.Value, candidate.Value) {
			return true
		}
	}
	return false
}

// fillMissingPoints is the deterministic coverage guarantee. When a compare
// option has fewer than two accepted points but the atomic pool already holds a
// usable exact sentence for it, Go adds a quote-only point. These fillers are
// verified by construction (exact pool sentence), so the batch verifier is never
// allowed to erase them; the function is also called again after verification so
// a verifier row omission cannot leave one side of a comparison empty.
func fillMissingPoints(plan QueryPlan, pool []search.AtomicSentence, accepted level1Result) level1Result {
	if !plan.isCompare() {
		if len(accepted.Points) >= 3 {
			return accepted
		}
	} else if comparePointsCovered(plan, accepted.Points) {
		return accepted
	}
	used := map[string]bool{}
	existingIDs := map[string]bool{}
	for _, point := range accepted.Points {
		existingIDs[strings.ToLower(strings.TrimSpace(point.ID))] = true
		for _, id := range point.EvidenceIDs {
			used[strings.ToUpper(strings.TrimSpace(id))] = true
		}
	}
	for _, cost := range accepted.Costs {
		for _, id := range cost.EvidenceIDs {
			used[strings.ToUpper(strings.TrimSpace(id))] = true
		}
	}
	fillCounter := 0
	nextFillID := func() string {
		for {
			fillCounter++
			id := fmt.Sprintf("fill%d", fillCounter)
			if existingIDs[strings.ToLower(id)] {
				continue
			}
			existingIDs[strings.ToLower(id)] = true
			return id
		}
	}
	for _, sentence := range pool {
		id := strings.ToUpper(strings.TrimSpace(sentence.ID))
		if id == "" || used[id] {
			continue
		}
		option := optionForAtomicSentence(plan, sentence)
		if plan.isCompare() {
			if option == "" {
				continue
			}
			if countPointsForOption(accepted.Points, option) >= 2 {
				continue
			}
		} else if len(accepted.Points) >= 3 {
			break
		}
		if search.IsLowValueSentence(sentence.Text) {
			continue
		}
		card := cardFromAtomic(sentence, time.Now())
		accepted.Points = append(accepted.Points, generatedPoint{
			ID:            nextFillID(),
			Option:        option,
			Title:         deterministicTitle(card, map[string]bool{}),
			Detail:        "原文提到：" + clampText(sentence.Text, 100),
			EvidenceIDs:   []string{sentence.ID},
			SupportReason: "原句直接描述了这一代价。",
			UserMatch:     "uncertain",
			MatchReason:   "用户尚未在澄清中确认这一条件。",
		})
		used[id] = true
	}
	return accepted
}

func comparePointsCovered(plan QueryPlan, points []generatedPoint) bool {
	for _, option := range plan.Options {
		if countPointsForOption(points, option.Label) < 2 {
			return false
		}
	}
	return true
}

// optionForAtomicSentence resolves a pool sentence to a plan option. A source
// with a valid non-empty option wins; an empty/unknown source option may be
// inferred from the sentence text. This is the only place text inference is
// allowed, and it never overrides a source-side mismatch.
func optionForAtomicSentence(plan QueryPlan, sentence search.AtomicSentence) string {
	if label := normalizeOptionLabel(plan, sentence.Source.Option); label != "" {
		return label
	}
	for _, option := range plan.Options {
		if optionMentionedIn(sentence.Text, option) {
			return option.Label
		}
	}
	return ""
}

func deterministicGeneration(plan QueryPlan, pool []search.AtomicSentence, dataset model.DatasetStats) generationPayload {
	if len(pool) == 0 {
		return generationPayload{}
	}
	type ranked struct {
		sentence search.AtomicSentence
		score    int
	}
	list := make([]ranked, 0, len(pool))
	for _, sentence := range pool {
		score := 0
		for _, keyword := range regretKeywords {
			if strings.Contains(sentence.Text, keyword) {
				score++
			}
		}
		list = append(list, ranked{sentence: sentence, score: score})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].sentence.Source.Votes != list[j].sentence.Source.Votes {
			return list[i].sentence.Source.Votes > list[j].sentence.Source.Votes
		}
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		return list[i].sentence.Source.Year > list[j].sentence.Source.Year
	})
	limit := 3
	if plan.isCompare() {
		limit = 4
	}
	usedSource := map[string]bool{}
	usedOption := map[string]int{}
	payload := generationPayload{}
	for _, entry := range list {
		sentence := entry.sentence
		sourceKey := sentence.SourceKey
		if usedSource[sourceKey] {
			continue
		}
		option := ""
		if plan.isCompare() {
			option = optionForAtomicSentence(plan, sentence)
		}
		if plan.isCompare() && option == "" {
			continue
		}
		if plan.isCompare() && usedOption[option] >= 3 {
			continue
		}
		card := cardFromAtomic(sentence, time.Now())
		title := deterministicTitle(card, map[string]bool{})
		payload.Points = append(payload.Points, generatedPoint{
			Option:        option,
			Title:         title,
			Detail:        "有用户原话提到：" + clampText(sentence.Text, 72),
			EvidenceIDs:   []string{sentence.ID},
			SupportReason: "原句直接描述了这一代价。",
			UserMatch:     "uncertain",
			MatchReason:   "用户尚未在澄清中确认这一条件。",
		})
		usedSource[sourceKey] = true
		usedOption[option]++
		if len(payload.Points) >= limit {
			break
		}
	}
	payload.Summary = "以下结论直接来自原子句池；未确认的条件按需核对处理。"
	return payload
}

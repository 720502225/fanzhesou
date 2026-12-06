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
	"fanzhesou/internal/trace"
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
	hasZhihu         bool
}

type funnelResultV04 struct {
	result model.SearchResult
	first  model.SearchResult
	// gapUsed is true only when the incremental round actually added a card or
	// regret point to the first pass. A gap search that spent queries but
	// contributed nothing keeps it false, so neither the SSE flow nor
	// verification.gap_search_used claims an increment that never happened.
	gapUsed bool
	// gapSearched records that the gap queries did reach Zhihu even when they
	// added nothing; it only drives progress copy and diagnostics.
	gapSearched bool
	gapCalls    int
	// gapGateStats is the second (gap-round) stance-gate pass. It is reported in
	// the verify stage detail instead of being computed and discarded.
	gapGateStats stanceStats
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
	now time.Time,
	byokKey string,
	emit func(event string, data any),
) (*funnelResultV04, error) {
	tr := searchTraceFrom(ctx)
	outcome := s.fetchRetrievalV04(ctx, decision.DecisionText, plan, now, emit)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	filterStarted := time.Now()
	sourceItems, sourceDrops := sourceItemsV04Observed(outcome.items, plan, decision.DecisionText)
	var candidateObs search.CandidateObservation
	candidates := search.BuildCandidatesObserved(sourceItems, &candidateObs)
	if len(candidates) == 0 {
		if tr != nil {
			tr.addTiming("filter", time.Since(filterStarted))
			tr.recordFilterDrops(sourceDrops)
			tr.recordCandidateObservation(candidateObs)
		}
		empty := emptySearchResult(decision.ID, now)
		return &funnelResultV04{result: empty, first: empty}, nil
	}
	pool := search.BuildAtomicPool(candidates)
	rawPool := pool
	if tr != nil {
		tr.addTiming("filter", time.Since(filterStarted))
		tr.recordFilterDrops(sourceDrops)
		tr.recordCandidateObservation(candidateObs)
		tr.recordAtomicPool(pool, candidateObs)
	}
	rawPoolCount := len(pool)
	llmCalls := 0
	gatedPool, gateStats, gateCalls, gateErr := s.gateSemanticPool(ctx, decision, plan, pool, byokKey)
	llmCalls += gateCalls
	if gateErr != nil || len(gatedPool) == 0 {
		// The stance gate is a hard door in v0.5. If it is unavailable or rejects
		// everything, return an honest empty result rather than bypassing it with
		// definitions, study advice or neutral introductions.
		empty := emptySearchResult(decision.ID, now)
		if gateErr != nil {
			empty.Degraded = true
		}
		return &funnelResultV04{result: empty, first: empty}, nil
	}
	pool = gatedPool
	// The first pass spends exactly one batch gate call. gateStats is surfaced
	// here (judged/kept/dropped) rather than computed and thrown away; the only
	// possible second batch is the bounded gap-round gate below.
	emitStage(emit, "compose", "running", "整理后悔点", fmt.Sprintf("%d 个来源 / %d 个原子句（%s）", len(candidates), rawPoolCount, stanceGateDetail(gateStats)))

	degraded := false
	payload, calls, err := s.generateClaims(ctx, decision, answers, plan, pool, byokKey, nil)
	llmCalls += calls
	if err != nil || len(payload.Points) == 0 {
		degraded = true
		payload = deterministicGeneration(plan, pool)
		if tr != nil {
			tr.setGeneratorFallback(true)
		}
	}
	level1Rejects := make([]level1Rejection, 0, 4)
	observeLevel1 := func(rejection level1Rejection) {
		level1Rejects = append(level1Rejects, rejection)
	}
	verifierLevel1Started := time.Now()
	level1 := level1FilterObserved(payload, plan, pool, observeLevel1)
	if len(level1.Points) == 0 {
		degraded = true
		payload = deterministicGeneration(plan, pool)
		if tr != nil {
			tr.setGeneratorFallback(true)
		}
		level1 = level1FilterObserved(payload, plan, pool, observeLevel1)
	}
	if tr != nil {
		tr.addTiming("verifier", time.Since(verifierLevel1Started))
		tr.recordLevel1Rejections(level1Rejects)
	}
	// A model may under-fill one side of a comparison. v0.5 deliberately does
	// NOT backfill points from the pool: every card must pass the batch semantic
	// stance gate, so an under-filled option stays under-filled rather than
	// shipping a definition, study tip or neutral introduction as a "regret".
	stats := level1.Stats
	accepted := level1
	verifierQueries := []string(nil)
	if s.llmConfigured(byokKey) {
		verified, gaps, verifyCalls, verifyErr := s.verifyClaims(ctx, decision, answers, plan, level1, search.AtomicByID(pool), byokKey)
		llmCalls += verifyCalls
		if verifyErr != nil {
			degraded = true
			stats.Supported = len(level1.Points)
		} else {
			accepted = verified
			verifierQueries = gaps
			stats = verified.Stats
		}
	} else {
		degraded = true
		stats.Supported = len(level1.Points)
	}
	cards, points, optionRegrets, summary, stats := finalizeBuild(plan, accepted, pool, now, stats)
	first := buildResult(decision.ID, plan, cards, points, optionRegrets, summary, stats, now, outcome, llmCalls, degraded)
	first.LLMCalls = llmCalls
	first.ZhihuCalls = outcome.zhihuSearchCalls
	first.Degraded = degraded

	// Compare mode has one bounded repair round instead of the generic gap
	// round: it re-judges only a missing side, may spend at most one new query
	// per missing side, and fails closed if a side is still empty. The generic
	// gap round never runs for compare, so repair + gap can never double-spend
	// the incremental retrieval budget.
	if plan.isCompare() {
		repairStarted := time.Now()
		repair, repairErr := s.repairCompareCoverage(ctx, decision, plan, byokKey, rawPool, pool, accepted, stats, first, now, outcome, llmCalls, degraded)
		if tr != nil {
			tr.addTiming("gap", time.Since(repairStarted))
			tr.recordGapSearch(gapTraceData{
				Triggered:        repair.report.FocusedGateCalls > 0 || repair.report.SearchCalls > 0,
				TriggerItems:     repair.report.TriggerItems,
				Queries:          repair.report.Queries,
				PlannedQueries:   repair.report.Queries,
				QueryTargets:     repair.report.QueryTargets,
				RawCount:         repair.report.RawCount,
				GateStats:        repair.report.GateStats,
				Contributed:      repair.report.Contributed,
				Calls:            repair.report.SearchCalls,
				MissingSides:     repair.report.MissingBefore,
				CoverageAfter:    repair.report.CoverageAfter,
				FocusedGateCalls: repair.report.FocusedGateCalls,
				SearchedSides:    repair.report.SearchedSides,
				Skipped:          repair.report.Skipped,
				FromPool:         repair.report.FromPool,
			})
		}
		if repairErr != nil {
			return nil, repairErr
		}
		finalOut := repair.result
		finalOut.LLMCalls = llmCalls + repair.report.FocusedGateCalls
		finalOut.ZhihuCalls = outcome.zhihuSearchCalls + repair.report.SearchCalls
		if repair.report.Contributed {
			finalOut.Verification.GapSearchUsed = true
			finalOut.Verification.GapQueries = append([]string(nil), repair.report.Queries...)
			finalOut.Verification.GapCalls = repair.report.SearchCalls
		} else {
			finalOut.Verification.GapSearchUsed = false
			finalOut.Verification.GapQueries = nil
			finalOut.Verification.GapCalls = 0
		}
		if len(finalOut.Evidence) == 0 {
			finalOut.Degraded = true
		}
		return &funnelResultV04{
			result:       finalOut,
			first:        first,
			gapUsed:      repair.report.Contributed,
			gapSearched:  repair.report.FocusedGateCalls > 0 || repair.report.SearchCalls > 0,
			gapCalls:     repair.report.SearchCalls,
			gapGateStats: repair.report.GateStats,
		}, nil
	}

	result := first
	gapSearched := false
	gapContributed := false
	gapQueriesUsed := []string(nil)
	gapCallsUsed := 0
	gapGateStats := stanceStats{}
	gapRawCount := 0
	gapStarted := time.Now()
	// The gap round is the "second phase": its gate/generator/verifier calls must
	// not overwrite the first-pass trace sections.
	gapCtx := ctx
	if tr != nil {
		gapCtx = withSearchTracePhase(ctx, tracePhaseGap)
	}
	gap := computeGaps(plan, accepted, verifierQueries)
	if len(gap.Items) > 0 && len(gap.Queries) > 0 && s.deps.Zhihu != nil && s.deps.Zhihu.HasSecret() {
		gapSearched = true
		gapQueriesUsed = append([]string(nil), gap.Queries...)
		newItems, gapCalls, _ := s.fetchGapQueries(gapCtx, plan, gap.Queries, gap.Targets)
		gapCallsUsed = gapCalls
		gapRawCount = len(newItems)
		if len(newItems) > 0 {
			gapCandidates := search.BuildCandidates(sourceItemsV04(newItems, plan, decision.DecisionText))
			gapPool := prefixAtomicPool(search.BuildAtomicPool(gapCandidates), "G1")
			if len(gapPool) > 0 {
				// Second and final gate batch of this search: the G1_ sentences are
				// new, so the first-pass judgments cannot cover them. This is one
				// batch for this invocation, and at most one extra batch per search
				// because the gap round itself is capped at one.
				gapGated, gapStatsG, gapGateCalls, gapGateErr := s.gateSemanticPool(gapCtx, decision, plan, gapPool, byokKey)
				llmCalls += gapGateCalls
				gapGateStats = gapStatsG
				if gapGateErr != nil || len(gapGated) == 0 {
					// No pass through the stance door means no incremental cards.
					gapPool = nil
				} else {
					gapPool = gapGated
				}
			}
			if len(gapPool) > 0 {
				gapPayload, gapGenerateCalls, gapErr := s.generateClaims(gapCtx, decision, answers, plan, gapPool, byokKey, &gap)
				llmCalls += gapGenerateCalls
				if gapErr == nil && len(gapPayload.Points) > 0 {
					gapLevel1 := level1Filter(gapPayload, plan, gapPool)
					merged := mergeLevel1(accepted, gapLevel1)
					allPool := append(append([]search.AtomicSentence{}, pool...), gapPool...)
					gapStats := stats
					gapStats.Level1Rejected += gapLevel1.Stats.Level1Rejected
					if s.llmConfigured(byokKey) {
						verified, _, verifyCalls2, verifyErr2 := s.verifyClaims(gapCtx, decision, answers, plan, merged, search.AtomicByID(allPool), byokKey)
						llmCalls += verifyCalls2
						if verifyErr2 == nil {
							merged = verified
							gapStats = verified.Stats
							gapStats.Level1Rejected += gapLevel1.Stats.Level1Rejected
						}
					}
					cards2, points2, options2, summary2, gapStats := finalizeBuild(plan, merged, allPool, now, gapStats)
					final := buildResult(decision.ID, plan, cards2, points2, options2, summary2, gapStats, now, outcome, llmCalls, degraded)
					final.LLMCalls = llmCalls
					final.ZhihuCalls = outcome.zhihuSearchCalls + gapCalls
					final.Degraded = degraded
					gapContributed = resultGainedOver(first, final)
					result = final
				}
			}
		}
	}
	if tr != nil {
		tr.addTiming("gap", time.Since(gapStarted))
		tr.recordGapSearch(gapTraceData{
			Triggered:      gapSearched,
			TriggerItems:   gap.Items,
			Queries:        gapQueriesUsed,
			PlannedQueries: gap.Queries,
			RawCount:       gapRawCount,
			GateStats:      gapGateStats,
			Contributed:    gapContributed,
			Calls:          gapCallsUsed,
		})
	}
	if gapSearched {
		// The gap queries were spent whether or not they contributed, so the
		// top-level zhihu_calls always includes them (honest cost audit). The
		// verification fields only advertise an incremental round when the final
		// result actually gained a card or point: a gap round that added nothing
		// must not report gap_search_used (or the queries/calls it claims).
		result.LLMCalls = llmCalls
		result.ZhihuCalls = outcome.zhihuSearchCalls + gapCallsUsed
		if gapContributed {
			result.Verification.GapSearchUsed = true
			result.Verification.GapQueries = append([]string(nil), gapQueriesUsed...)
			result.Verification.GapCalls = gapCallsUsed
		}
	}
	if len(result.Evidence) == 0 {
		degraded = true
		result.Degraded = true
	}
	return &funnelResultV04{
		result:       result,
		first:        first,
		gapUsed:      gapContributed,
		gapSearched:  gapSearched,
		gapCalls:     gapCallsUsed,
		gapGateStats: gapGateStats,
	}, nil
}

// resultGainedOver reports whether final contains an evidence card or regret
// point that the first pass did not have. Card numbers can be renumbered by the
// gap rebuild, so stable IDs/keys are compared instead of N.
func resultGainedOver(first, final model.SearchResult) bool {
	seenCards := make(map[string]bool, len(first.Evidence))
	for _, card := range first.Evidence {
		if id := strings.ToUpper(strings.TrimSpace(card.EvidenceID)); id != "" {
			seenCards[id] = true
		}
	}
	for _, card := range final.Evidence {
		id := strings.ToUpper(strings.TrimSpace(card.EvidenceID))
		if id == "" || !seenCards[id] {
			return true
		}
	}
	seenPoints := make(map[string]bool, len(first.RegretPoints))
	for _, point := range first.RegretPoints {
		seenPoints[regretPointKey(point)] = true
	}
	for _, point := range final.RegretPoints {
		if !seenPoints[regretPointKey(point)] {
			return true
		}
	}
	return false
}

func regretPointKey(point model.RegretPoint) string {
	return strings.ToLower(strings.TrimSpace(point.Option + "\x00" + point.Title + "\x00" + point.Detail))
}

func buildResult(
	decisionID string,
	plan QueryPlan,
	cards []model.EvidenceCard,
	points []model.RegretPoint,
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
		Verification:  stats,
		GeneratedAt:   now.UTC().Format(time.RFC3339),
		LLMCalls:      llmCalls,
		ZhihuCalls:    outcome.zhihuSearchCalls,
		Degraded:      degraded,
	}
}

func emptySearchResult(decisionID string, now time.Time) model.SearchResult {
	return model.SearchResult{
		DecisionID:   decisionID,
		Evidence:     []model.EvidenceCard{},
		RegretPoints: []model.RegretPoint{},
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
	started := time.Now()
	tr := searchTraceFrom(ctx)
	if tr != nil {
		defer func() { tr.addTiming("retrieval", time.Since(started)) }()
	}
	client := s.deps.Zhihu
	outcome := retrievalOutcomeV04{tech: isTechDecision(decisionText)}
	if client == nil || !client.HasSecret() {
		if tr != nil {
			tr.recordDispatchedQueries(dispatchedQueriesFor(plan, outcome.tech, false))
		}
		emitStage(emit, "zhihu", "skipped", "知乎反向搜索", "未配置知乎凭证，跳过真实检索")
		emitStage(emit, "global", "skipped", "全网实时信息", "未配置知乎凭证，跳过真实检索")
		return outcome
	}
	outcome.hasZhihu = true
	queries := plan.queries()
	if len(queries) > 6 {
		queries = queries[:6]
	}
	// Every planned query is a real dispatch. v0.6 removed the clarify
	// pre-probe, so nothing can replace, reorder or skip the planner's first
	// precise angle.
	outcome.zhihuSearchCalls = len(queries)
	if tr != nil {
		tr.recordDispatchedQueries(dispatchedQueriesFor(plan, outcome.tech, true))
	}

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

	// Per-query observations are written by exactly one goroutine each and read
	// only after g.Wait, so the trace needs no lock and cannot affect retrieval.
	type queryObservation struct {
		query   plannedQuery
		elapsed time.Duration
		err     error
		items   []zhihu.Item
	}
	observations := make([]queryObservation, len(queries))
	globalQuery := plan.GlobalQuery
	if strings.TrimSpace(globalQuery) == "" {
		globalQuery = globalComplaintQuery(plan.CoreEntity)
	}
	var globalObs queryObservation
	githubDispatched := outcome.tech && !plan.isCompare()
	var githubObs queryObservation

	globalCalls := 1
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(6)
	for index, query := range queries {
		origin := index
		queryCopy := query
		g.Go(func() error {
			queryStarted := time.Now()
			resp, err := client.Search(gctx, queryCopy.Query, 10)
			elapsed := time.Since(queryStarted)
			if err != nil {
				<-mu
				failures++
				mu <- struct{}{}
				observations[index] = queryObservation{query: queryCopy, elapsed: elapsed, err: err}
				return nil
			}
			add(resp, origin, queryCopy.Option)
			observations[index] = queryObservation{query: queryCopy, elapsed: elapsed, items: resp.Items}
			return nil
		})
	}
	g.Go(func() error {
		queryStarted := time.Now()
		resp, err := client.GlobalSearch(gctx, globalQuery, 10, "realtime", "")
		elapsed := time.Since(queryStarted)
		if err != nil {
			<-mu
			failures++
			mu <- struct{}{}
			globalObs = queryObservation{query: plannedQuery{Query: globalQuery}, elapsed: elapsed, err: err}
			return nil
		}
		add(resp, 3, "")
		globalObs = queryObservation{query: plannedQuery{Query: globalQuery}, elapsed: elapsed, items: resp.Items}
		return nil
	})
	if outcome.tech && !plan.isCompare() {
		globalCalls++
		githubQueryText := githubQuery(plan.CoreEntity)
		g.Go(func() error {
			queryStarted := time.Now()
			resp, err := client.GlobalSearch(gctx, githubQueryText, 5, "realtime", "host=github.com")
			elapsed := time.Since(queryStarted)
			if err != nil {
				<-mu
				failures++
				mu <- struct{}{}
				githubObs = queryObservation{query: plannedQuery{Query: githubQueryText}, elapsed: elapsed, err: err}
				return nil
			}
			add(resp, 4, "")
			githubObs = queryObservation{query: plannedQuery{Query: githubQueryText}, elapsed: elapsed, items: resp.Items}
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
	if tr != nil {
		for _, observation := range observations {
			tr.appendRawQuery(traceRawQueryObservation(observation.query, "zhihu", observation.elapsed, observation.err, observation.items))
		}
		tr.appendRawQuery(traceRawQueryObservation(globalObs.query, "global", globalObs.elapsed, globalObs.err, globalObs.items))
		if githubDispatched {
			tr.appendRawQuery(traceRawQueryObservation(githubObs.query, "github", githubObs.elapsed, githubObs.err, githubObs.items))
		}
	}
	zhihuCount := countV04(outcome.items, 0, 1)
	zhihuDetail := fmt.Sprintf("%d 次查询，%d 条结果", outcome.zhihuSearchCalls, zhihuCount)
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

func (s *Service) fetchGapQueries(ctx context.Context, plan QueryPlan, queries []string, targets []string) ([]searchItemV04, int, int) {
	client := s.deps.Zhihu
	if client == nil || !client.HasSecret() || len(queries) == 0 {
		return nil, 0, 0
	}
	tr := searchTraceFrom(ctx)
	items := make([]searchItemV04, 0)
	calls := 0
	failures := 0
	for index, query := range queries {
		option := ""
		if index < len(targets) {
			option = targets[index]
		}
		if option == "" {
			option = optionForQuery(plan, query)
		}
		queryStarted := time.Now()
		resp, err := client.Search(ctx, query, 8)
		elapsed := time.Since(queryStarted)
		calls++
		if err != nil {
			failures++
			if tr != nil {
				tr.appendRawQuery(traceRawQueryObservation(plannedQuery{Query: query, Option: option}, "gap", elapsed, err, nil))
			}
			continue
		}
		for _, item := range resp.Items {
			items = append(items, searchItemV04{item: item, origin: 0, option: option})
		}
		if tr != nil {
			tr.appendRawQuery(traceRawQueryObservation(plannedQuery{Query: query, Option: option}, "gap", elapsed, nil, resp.Items))
		}
	}
	return items, calls, failures
}

// optionForQuery resolves which compare option a query targets by its subject,
// not by any later mention. The 21:12 trace showed "英伟达 NVIDIA RTX 显卡 …
// 换回 A卡" being attributed to A卡 simply because "A卡" appeared at the end,
// which mislabeled the whole gap round. The earliest option mention wins, and a
// mention at the start of the query is preferred over any later one.
func optionForQuery(plan QueryPlan, query string) string {
	lower := strings.ToLower(strings.TrimSpace(query))
	if lower == "" {
		return ""
	}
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
			index := strings.Index(lower, needle)
			if index < 0 {
				continue
			}
			if index < bestIndex {
				best = option.Label
				bestIndex = index
			}
		}
	}
	return best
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
	out, _ := sourceItemsV04Observed(items, plan, decisionText)
	return out
}

// sourceItemsV04Observed is sourceItemsV04 plus the observation-only record of
// every item the source funnel rejected (usableItem / relevanceScore / isNoise).
// The returned SourceItems and their order are identical to sourceItemsV04.
func sourceItemsV04Observed(items []searchItemV04, plan QueryPlan, decisionText string) ([]search.SourceItem, []search.CandidateDrop) {
	if len(items) == 0 {
		return nil, nil
	}
	genericTopic := plan.CoreEntity == "" || plan.CoreEntity == "这个决定"
	out := make([]search.SourceItem, 0, len(items))
	drops := make([]search.CandidateDrop, 0)
	for _, entry := range items {
		item := entry.item
		if ok, reason := usableItemDetail(item); !ok {
			drops = append(drops, sourceItemDropV04(entry, "usableItem", reason))
			continue
		}
		if score := relevanceScore(item, plan.CoreEntity, genericTopic); score <= 0 {
			drops = append(drops, sourceItemDropV04(entry, "relevanceScore", "relevanceScore=0"))
			continue
		}
		text := item.Title + "\x00" + itemText(item)
		if noise, term := isNoiseDetail(item.Title, plan.ExcludeNoise, decisionText); noise {
			drops = append(drops, sourceItemDropV04(entry, "isNoise", "isNoise hit: "+term))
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
			ContentID:   item.ContentID,
			Option:      option,
			Title:       item.Title,
			URL:         itemURL(item),
			Body:        itemText(item),
			ContentType: item.ContentType,
			Comments:    append([]string(nil), item.Comments...),
			Votes:       item.VoteUpCount,
			Year:        year,
			Author:      item.AuthorName,
			Published:   published,
			IsGlobal:    item.IsGlobal || entry.origin >= 3,
		})
	}
	return out, drops
}

// sourceItemDropV04 builds one funnel-drop record for a retrieval item. The
// source is derived from the retrieval origin, never from a rewritten item.
func sourceItemDropV04(entry searchItemV04, stage, reason string) search.CandidateDrop {
	return search.CandidateDrop{
		ContentID: entry.item.ContentID,
		Title:     entry.item.Title,
		Source:    sourceForOriginV04(entry.origin),
		Stage:     stage,
		Reason:    reason,
	}
}

// sourceForOriginV04 names the retrieval origin: 0..2 planned Zhihu queries,
// 3 the realtime global query and 4 the GitHub global query.
func sourceForOriginV04(origin int) string {
	switch origin {
	case 3:
		return "global"
	case 4:
		return "github"
	default:
		return "zhihu"
	}
}

func isNoise(text string, noise []string, decisionText string) bool {
	hit, _ := isNoiseDetail(text, noise, decisionText)
	return hit
}

// isNoiseDetail is isNoise plus the noise term that matched. The boolean is
// identical to isNoise; the term is observation-only.
func isNoiseDetail(text string, noise []string, decisionText string) (bool, string) {
	lower := strings.ToLower(text)
	decisionLower := strings.ToLower(decisionText)
	for _, raw := range noise {
		term := strings.ToLower(strings.TrimSpace(raw))
		if term == "" || strings.Contains(decisionLower, term) {
			continue
		}
		if strings.Contains(lower, term) {
			return true, strings.TrimSpace(raw)
		}
	}
	return false, ""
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

func deterministicGeneration(plan QueryPlan, pool []search.AtomicSentence) generationPayload {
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

// ---------------------------------------------------------------------------
// v0.5 search trace (observation only)
//
// The collector below records what the deterministic search funnel did. Nothing
// in this block may change a decision: every write happens after the decision it
// describes, all methods are nil-safe, and a search without an enabled recorder
// never allocates a collector.
// ---------------------------------------------------------------------------

const (
	// tracePhaseFirst is the main pass. The phase key's zero value means the same
	// thing, so only the incremental gap round has to be marked explicitly.
	tracePhaseFirst = "first"
	tracePhaseGap   = "gap"
)

// searchTraceContextKey carries the per-search collector. It is private to the
// engine so a caller cannot accidentally inject a half-filled collector.
type searchTraceContextKey struct{}

// searchTracePhaseKey marks the funnel phase a context belongs to.
type searchTracePhaseKey struct{}

func withSearchTrace(ctx context.Context, tr *searchTrace) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, searchTraceContextKey{}, tr)
}

// searchTraceFrom returns the collector carried by ctx, or nil. It is safe for a
// nil context and for contexts that only carry a trace.Recorder.
func searchTraceFrom(ctx context.Context) *searchTrace {
	if ctx == nil {
		return nil
	}
	tr, _ := ctx.Value(searchTraceContextKey{}).(*searchTrace)
	return tr
}

func withSearchTracePhase(ctx context.Context, phase string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, searchTracePhaseKey{}, phase)
}

func searchTracePhase(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	phase, _ := ctx.Value(searchTracePhaseKey{}).(string)
	return phase
}

// searchTrace accumulates one search's observation data and writes the nine
// engine-owned sections once, when Search returns. The recorder framework owns
// the tenth section (request) and its Finalize call.
type searchTrace struct {
	rec     *trace.Recorder
	started time.Time

	cacheHits  map[string]bool
	planner    plannerTraceSection
	rawQueries []rawQueryTrace
	filter     filterFunnelTrace
	pool       atomicPoolTraceSection
	stance     stanceGateTraceSection
	generator  generatorTraceSection
	verifier   verifierTraceSection
	gap        gapSearchTraceSection
	timings    map[string]int64
}

func newSearchTrace(rec *trace.Recorder) *searchTrace {
	return &searchTrace{
		rec:       rec,
		started:   time.Now(),
		cacheHits: map[string]bool{},
		timings:   map[string]int64{},
	}
}

func (t *searchTrace) addTiming(name string, elapsed time.Duration) {
	if t == nil || name == "" {
		return
	}
	t.timings[name] += elapsed.Milliseconds()
}

// noteCacheHit records one cache layer that answered without a real call. The
// names are planner, preprobe, search and flight.
func (t *searchTrace) noteCacheHit(name string) {
	if t == nil || name == "" {
		return
	}
	t.cacheHits[name] = true
}

// recordPlanner stores the plan itself. It is called once, from planDecision.
func (t *searchTrace) recordPlanner(elapsed time.Duration, plan QueryPlan, usedFallback bool, planSource string, cacheHit bool) {
	if t == nil {
		return
	}
	t.addTiming("planner", elapsed)
	t.planner.UsedFallback = usedFallback
	t.planner.ElapsedMS = elapsed.Milliseconds()
	t.planner.CacheHit = cacheHit
	t.planner.PlanSource = planSource
	t.planner.Plan = plannerPlanTraceFor(plan)
	if cacheHit {
		t.noteCacheHit("planner")
	}
}

func (t *searchTrace) recordDispatchedQueries(queries []dispatchedQueryTrace) {
	if t == nil {
		return
	}
	t.planner.DispatchedQueries = queries
}

func (t *searchTrace) appendRawQuery(entry rawQueryTrace) {
	if t == nil {
		return
	}
	t.rawQueries = append(t.rawQueries, entry)
}

func (t *searchTrace) recordFilterDrops(drops []search.CandidateDrop) {
	if t == nil || len(drops) == 0 {
		return
	}
	for _, drop := range drops {
		t.filter.Dropped = append(t.filter.Dropped, filterDroppedTrace{
			ContentID: drop.ContentID,
			Title:     drop.Title,
			Source:    drop.Source,
			Stage:     drop.Stage,
			Reason:    drop.Reason,
		})
	}
}

func (t *searchTrace) recordCandidateObservation(obs search.CandidateObservation) {
	if t == nil {
		return
	}
	// BuildCandidates reports the stage/reason of every dedupe, review/ad,
	// candidate-cap and sentenceSplit rejection; the engine reports the
	// usableItem/relevanceScore/isNoise rejections of the source stage.
	t.recordFilterDrops(obs.Dropped)
	for _, rescued := range obs.RescuedComments {
		t.filter.RescuedComments = append(t.filter.RescuedComments, filterRescuedCommentTrace{
			ContentID:     rescued.ContentID,
			Title:         rescued.Title,
			Source:        rescued.Source,
			CommentCount:  rescued.CommentCount,
			SentenceCount: rescued.SentenceCount,
		})
	}
	for _, surviving := range obs.Surviving {
		t.filter.SurvivingCandidates = append(t.filter.SurvivingCandidates, filterSurvivingCandidateTrace{
			Key:           surviving.Key,
			SourceKey:     surviving.SourceKey,
			Option:        surviving.Option,
			SourceKind:    surviving.SourceKind,
			ContentType:   surviving.ContentType,
			Title:         surviving.Title,
			Votes:         surviving.Votes,
			Year:          surviving.Year,
			SentenceCount: surviving.SentenceCount,
		})
	}
}

func (t *searchTrace) recordAtomicPool(pool []search.AtomicSentence, obs search.CandidateObservation) {
	if t == nil {
		return
	}
	bySource := make(map[string]int, 3)
	sentences := make([]atomicSentenceTrace, 0, len(pool))
	for _, sentence := range pool {
		bySource[sentence.Source.SourceKind]++
		sentences = append(sentences, atomicSentenceTrace{
			ID:        sentence.ID,
			SourceKey: sentence.SourceKey,
			Option:    sentence.Source.Option,
			Title:     sentence.Source.Title,
			Text:      sentence.Text,
		})
	}
	t.pool = atomicPoolTraceSection{
		// RawCount counts the sentences the surviving sources produced before the
		// low-value filter, so RawCount-DroppedLowValueCount is the pool size.
		RawCount:             obs.SurvivingSentences + obs.LowValueSentences,
		DroppedLowValueCount: obs.LowValueSentences,
		BySourceCounts:       bySource,
		Sentences:            sentences,
	}
}

func (t *searchTrace) recordStanceGate(
	elapsed time.Duration,
	kept []search.AtomicSentence,
	stats stanceStats,
	callErr error,
	pool []search.AtomicSentence,
	expected []string,
	verdicts []stanceVerdict,
	batches []stanceBatchTrace,
) {
	if t == nil {
		return
	}
	t.addTiming("stance_gate", elapsed)
	keptIDs := make(map[string]bool, len(kept))
	keptBySource := make(map[string]int, len(kept))
	for _, sentence := range kept {
		keptIDs[sentence.ID] = true
		keptBySource[sentence.SourceKey]++
	}
	judgments := make([]stanceJudgmentTrace, 0, len(pool))
	for index, sentence := range pool {
		var verdict stanceVerdict
		if index < len(verdicts) {
			verdict = verdicts[index]
		}
		expectedOption := ""
		if index < len(expected) {
			expectedOption = expected[index]
		}
		entry := stanceJudgmentTrace{
			ID:            sentence.ID,
			SourceKey:     sentence.SourceKey,
			Option:        expectedOption,
			Stance:        verdict.stance,
			Kept:          keptIDs[sentence.ID],
			DropReason:    verdict.reason,
			TextPreview80: truncateRunes(strings.TrimSpace(sentence.Text), 80),
		}
		if !entry.Kept && entry.DropReason == "" {
			if callErr != nil {
				// The gate never produced a judgment, so the per-sentence
				// verdicts are absent, not "missing" from the model.
				entry.DropReason = "judgment unavailable (gate error)"
			} else {
				entry.DropReason = "not kept"
			}
		}
		judgments = append(judgments, entry)
	}
	if batches == nil {
		batches = []stanceBatchTrace{}
	}
	t.stance = stanceGateTraceSection{
		ElapsedMS: elapsed.Milliseconds(),
		Error:     errorString(callErr),
		Stats: stanceStatsTrace{
			Batches:      stats.Batches,
			Judged:       stats.Judged,
			Picked:       stats.Picked,
			Regret:       stats.Regret,
			Negative:     stats.Negative,
			Rejected:     stats.Rejected,
			MissingCount: stats.MissingCount,
		},
		MissingCount: stats.MissingCount,
		KeptBySource: keptBySource,
		Batches:      batches,
		Judgments:    judgments,
	}
}

func (t *searchTrace) recordGenerator(elapsed time.Duration, callErr error, payload generationPayload) {
	if t == nil {
		return
	}
	t.addTiming("generator", elapsed)
	t.generator.ElapsedMS = elapsed.Milliseconds()
	t.generator.Error = errorString(callErr)
	t.generator.RawPoints = len(payload.Points)
	t.generator.RawSummary = payload.Summary
}

// setGeneratorFallback marks that deterministicGeneration replaced (or had to
// rescue) the model output. It is set by the funnel, not by generateClaims.
func (t *searchTrace) setGeneratorFallback(used bool) {
	if t == nil {
		return
	}
	t.generator.UsedFallback = used
}

func (t *searchTrace) recordLevel1Rejections(rejections []level1Rejection) {
	if t == nil || len(rejections) == 0 {
		return
	}
	for _, rejection := range rejections {
		t.verifier.Level1Rejected = append(t.verifier.Level1Rejected, verifierRejectionTrace{
			ID:     rejection.ID,
			Title:  rejection.Title,
			Reason: rejection.Reason,
		})
	}
}

func (t *searchTrace) recordVerifierLevel2(
	elapsed time.Duration,
	callErr error,
	checks []verifierCheck,
	gapQueries []string,
	rejected []verifierRejectionTrace,
) {
	if t == nil {
		return
	}
	t.addTiming("verifier", elapsed)
	tracedChecks := make([]verifierCheckTrace, 0, len(checks))
	for _, check := range checks {
		tracedChecks = append(tracedChecks, verifierCheckTrace{
			ID:       check.ID,
			Status:   check.Status,
			Reason:   check.Reason,
			Narrowed: check.Narrowed,
		})
	}
	t.verifier.Level2ElapsedMS = elapsed.Milliseconds()
	t.verifier.Level2Error = errorString(callErr)
	t.verifier.Checks = tracedChecks
	t.verifier.GapQueries = nonNilStrings(gapQueries)
	t.verifier.Level2Rejected = nonNilRejections(rejected)
}

func (t *searchTrace) recordGapSearch(data gapTraceData) {
	if t == nil {
		return
	}
	coverage := data.CoverageAfter
	if coverage == nil {
		coverage = map[string]int{}
	}
	queryTargets := data.QueryTargets
	if queryTargets == nil {
		queryTargets = []string{}
	}
	t.gap = gapSearchTraceSection{
		Triggered:        data.Triggered,
		TriggerItems:     nonNilStrings(data.TriggerItems),
		Queries:          nonNilStrings(data.Queries),
		PlannedQueries:   nonNilStrings(data.PlannedQueries),
		QueryTargets:     queryTargets,
		RawCount:         data.RawCount,
		MissingSides:     nonNilStrings(data.MissingSides),
		CoverageAfter:    coverage,
		FocusedGateCalls: data.FocusedGateCalls,
		SearchedSides:    nonNilStrings(data.SearchedSides),
		Skipped:          nonNilStrings(data.Skipped),
		FromPool:         data.FromPool,
		GateStats: stanceStatsTrace{
			Batches:      data.GateStats.Batches,
			Judged:       data.GateStats.Judged,
			Picked:       data.GateStats.Picked,
			Regret:       data.GateStats.Regret,
			Negative:     data.GateStats.Negative,
			Rejected:     data.GateStats.Rejected,
			MissingCount: data.GateStats.MissingCount,
		},
		Contributed: data.Contributed,
		Calls:       data.Calls,
	}
}

// finalize writes the nine engine-owned top-level sections in one pass and
// merges the two request keys the engine knows (cache_hits and degraded). The
// handler owns request defaults and Recorder.Finalize.
func (t *searchTrace) finalize(result model.SearchResult, searchErr error) {
	if t == nil || t.rec == nil {
		return
	}
	if t.planner.DispatchedQueries == nil {
		t.planner.DispatchedQueries = []dispatchedQueryTrace{}
	}
	if t.rawQueries == nil {
		t.rawQueries = []rawQueryTrace{}
	}
	if t.filter.Dropped == nil {
		t.filter.Dropped = []filterDroppedTrace{}
	}
	if t.filter.RescuedComments == nil {
		t.filter.RescuedComments = []filterRescuedCommentTrace{}
	}
	if t.filter.SurvivingCandidates == nil {
		t.filter.SurvivingCandidates = []filterSurvivingCandidateTrace{}
	}
	if t.pool.BySourceCounts == nil {
		t.pool.BySourceCounts = map[string]int{}
	}
	if t.pool.Sentences == nil {
		t.pool.Sentences = []atomicSentenceTrace{}
	}
	if t.stance.Judgments == nil {
		t.stance.Judgments = []stanceJudgmentTrace{}
	}
	if t.stance.Batches == nil {
		t.stance.Batches = []stanceBatchTrace{}
	}
	if t.stance.KeptBySource == nil {
		t.stance.KeptBySource = map[string]int{}
	}
	if t.verifier.Level1Rejected == nil {
		t.verifier.Level1Rejected = []verifierRejectionTrace{}
	}
	if t.verifier.Checks == nil {
		t.verifier.Checks = []verifierCheckTrace{}
	}
	if t.verifier.Level2Rejected == nil {
		t.verifier.Level2Rejected = []verifierRejectionTrace{}
	}
	if t.verifier.GapQueries == nil {
		t.verifier.GapQueries = []string{}
	}

	output := finalOutputTrace{
		Summary:      result.Summary,
		RegretPoints: nonNilRegretPoints(result.RegretPoints),
		Cards:        finalCardsFor(result.Evidence),
		TimingsMS:    map[string]int64{"planner": 0, "retrieval": 0, "filter": 0, "stance_gate": 0, "generator": 0, "verifier": 0, "gap": 0},
		Degraded:     result.Degraded,
		CacheHit:     result.CacheHit,
		Error:        errorString(searchErr),
	}
	for name, ms := range t.timings {
		output.TimingsMS[name] = ms
	}
	output.TimingsMS["total"] = time.Since(t.started).Milliseconds()

	t.rec.Set("planner", t.planner)
	t.rec.Set("raw_retrieval", t.rawQueries)
	t.rec.Set("filter_funnel", t.filter)
	t.rec.Set("atomic_pool", t.pool)
	t.rec.Set("stance_gate", t.stance)
	t.rec.Set("generator", t.generator)
	t.rec.Set("verifier", t.verifier)
	t.rec.Set("gap_search", t.gap)
	t.rec.Set("final_output", output)
	t.rec.Merge("request", map[string]any{
		"cache_hits": map[string]any{
			"planner":  t.cacheHits["planner"],
			"preprobe": t.cacheHits["preprobe"],
			"search":   t.cacheHits["search"],
			"flight":   t.cacheHits["flight"],
		},
		"degraded": result.Degraded,
	})
}

// ---- trace section shapes (stable JSON keys) ----

type plannerOptionTrace struct {
	Label    string   `json:"label"`
	Expanded string   `json:"expanded"`
	Queries  []string `json:"queries"`
}

type plannerPlanTrace struct {
	Mode         string               `json:"mode"`
	CoreEntity   string               `json:"core_entity"`
	Options      []plannerOptionTrace `json:"options"`
	BuyQueries   []string             `json:"buy_queries"`
	GlobalQuery  string               `json:"global_query"`
	ExcludeNoise []string             `json:"exclude_noise"`
	ClarifyFocus []string             `json:"clarify_focus"`
}

type dispatchedQueryTrace struct {
	Query      string `json:"query"`
	Option     string `json:"option"`
	Source     string `json:"source"`
	Dispatched bool   `json:"dispatched"`
}

type plannerTraceSection struct {
	UsedFallback      bool                   `json:"used_fallback"`
	ElapsedMS         int64                  `json:"elapsed_ms"`
	CacheHit          bool                   `json:"cache_hit"`
	PlanSource        string                 `json:"plan_source"`
	Plan              plannerPlanTrace       `json:"plan"`
	DispatchedQueries []dispatchedQueryTrace `json:"dispatched_queries"`
}

type rawItemTrace struct {
	ContentID      string `json:"content_id"`
	ContentType    string `json:"content_type"`
	Title          string `json:"title"`
	URL            string `json:"url"`
	Votes          int    `json:"votes"`
	Year           int    `json:"year"`
	BodyLen        int    `json:"body_len"`
	CommentsCount  int    `json:"comments_count"`
	CommentSamples int    `json:"comment_samples"`
	BodyPreview150 string `json:"body_preview_150"`
}

type rawQueryTrace struct {
	Query     string         `json:"query"`
	Source    string         `json:"source"`
	Option    string         `json:"option"`
	ElapsedMS int64          `json:"elapsed_ms"`
	Error     string         `json:"error"`
	Count     int            `json:"count"`
	Items     []rawItemTrace `json:"items"`
}

type filterDroppedTrace struct {
	ContentID string `json:"content_id"`
	Title     string `json:"title"`
	Source    string `json:"source"`
	Stage     string `json:"stage"`
	Reason    string `json:"reason"`
}

type filterRescuedCommentTrace struct {
	ContentID     string `json:"content_id"`
	Title         string `json:"title"`
	Source        string `json:"source"`
	CommentCount  int    `json:"comment_count"`
	SentenceCount int    `json:"sentence_count"`
}

type filterSurvivingCandidateTrace struct {
	Key           string `json:"key"`
	SourceKey     string `json:"source_key"`
	Option        string `json:"option"`
	SourceKind    string `json:"source_kind"`
	ContentType   string `json:"content_type"`
	Title         string `json:"title"`
	Votes         int    `json:"votes"`
	Year          int    `json:"year"`
	SentenceCount int    `json:"sentence_count"`
}

type filterFunnelTrace struct {
	Dropped             []filterDroppedTrace            `json:"dropped"`
	RescuedComments     []filterRescuedCommentTrace     `json:"rescued_comments"`
	SurvivingCandidates []filterSurvivingCandidateTrace `json:"surviving_candidates"`
}

type atomicSentenceTrace struct {
	ID        string `json:"id"`
	SourceKey string `json:"source_key"`
	Option    string `json:"option"`
	Title     string `json:"title"`
	Text      string `json:"text"`
}

type atomicPoolTraceSection struct {
	RawCount             int                   `json:"raw_count"`
	DroppedLowValueCount int                   `json:"dropped_low_value_count"`
	BySourceCounts       map[string]int        `json:"by_source_counts"`
	Sentences            []atomicSentenceTrace `json:"sentences"`
}

type stanceStatsTrace struct {
	Batches      int `json:"batches"`
	Judged       int `json:"judged"`
	Picked       int `json:"picked"`
	Regret       int `json:"regret"`
	Negative     int `json:"negative"`
	Rejected     int `json:"rejected"`
	MissingCount int `json:"missing_count"`
}

// stanceBatchTrace is one stance-gate LLM call. It exists so a truncated or
// failed batch is visible in the trace instead of only shrinking the pool: the
// sentence count, the articles it carried, its elapsed time, its error, whether
// the provider cut it off at max_tokens and the ids it picked are recorded for
// every batch.
type stanceBatchTrace struct {
	Index         int      `json:"index"`
	ArticleIDs    []string `json:"article_ids"`
	SentenceCount int      `json:"sentence_count"`
	ElapsedMS     int64    `json:"elapsed_ms"`
	Error         string   `json:"error"`
	Attempts      int      `json:"attempts"`
	Truncated     bool     `json:"truncated"`
	Picked        []string `json:"picked"`
}

type stanceJudgmentTrace struct {
	ID        string `json:"id"`
	SourceKey string `json:"source_key"`
	Option    string `json:"option"`
	Stance    string `json:"stance"`
	// Reason is kept for schema stability: the v0.6 contract no longer asks the
	// model for reasons (they cost completion tokens without changing a
	// decision), so it stays empty.
	Reason        string `json:"reason"`
	Kept          bool   `json:"kept"`
	DropReason    string `json:"drop_reason"`
	TextPreview80 string `json:"text_preview_80"`
}

type stanceGateTraceSection struct {
	ElapsedMS    int64                 `json:"elapsed_ms"`
	Error        string                `json:"error"`
	Stats        stanceStatsTrace      `json:"stats"`
	MissingCount int                   `json:"missing_count"`
	KeptBySource map[string]int        `json:"kept_by_source"`
	Batches      []stanceBatchTrace    `json:"batches"`
	Judgments    []stanceJudgmentTrace `json:"judgments"`
}

type generatorTraceSection struct {
	ElapsedMS    int64  `json:"elapsed_ms"`
	UsedFallback bool   `json:"used_fallback"`
	Error        string `json:"error"`
	RawPoints    int    `json:"raw_points"`
	RawSummary   string `json:"raw_summary"`
}

type verifierCheckTrace struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Reason   string `json:"reason"`
	Narrowed string `json:"narrowed"`
}

type verifierRejectionTrace struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Reason string `json:"reason"`
}

type verifierTraceSection struct {
	Level1Rejected  []verifierRejectionTrace `json:"level1_rejected"`
	Level2ElapsedMS int64                    `json:"level2_elapsed_ms"`
	Level2Error     string                   `json:"level2_error"`
	Checks          []verifierCheckTrace     `json:"checks"`
	GapQueries      []string                 `json:"verifier_gap_queries"`
	Level2Rejected  []verifierRejectionTrace `json:"level2_rejected"`
}

type gapTraceData struct {
	Triggered        bool
	TriggerItems     []string
	Queries          []string
	PlannedQueries   []string
	QueryTargets     []string
	RawCount         int
	GateStats        stanceStats
	Contributed      bool
	Calls            int
	MissingSides     []string
	CoverageAfter    map[string]int
	FocusedGateCalls int
	SearchedSides    []string
	Skipped          []string
	FromPool         bool
}

type gapSearchTraceSection struct {
	Triggered        bool             `json:"triggered"`
	TriggerItems     []string         `json:"trigger_items"`
	Queries          []string         `json:"queries"`
	PlannedQueries   []string         `json:"planned_queries"`
	QueryTargets     []string         `json:"query_targets"`
	RawCount         int              `json:"raw_count"`
	GateStats        stanceStatsTrace `json:"gate_stats"`
	Contributed      bool             `json:"contributed"`
	Calls            int              `json:"calls"`
	MissingSides     []string         `json:"missing_sides"`
	CoverageAfter    map[string]int   `json:"coverage_after"`
	FocusedGateCalls int              `json:"focused_gate_calls"`
	SearchedSides    []string         `json:"searched_sides"`
	Skipped          []string         `json:"skipped"`
	FromPool         bool             `json:"from_pool"`
}

type finalCardTrace struct {
	N          int    `json:"n"`
	EvidenceID string `json:"evidence_id"`
	SourceKey  string `json:"source_key"`
	SourceKind string `json:"source_kind"`
	Option     string `json:"option"`
	Title      string `json:"title"`
	Votes      int    `json:"votes"`
	Year       int    `json:"year"`
	Quote      string `json:"quote"`
}

type finalOutputTrace struct {
	Summary      string              `json:"summary"`
	RegretPoints []model.RegretPoint `json:"regret_points"`
	Cards        []finalCardTrace    `json:"cards"`
	TimingsMS    map[string]int64    `json:"timings_ms"`
	Degraded     bool                `json:"degraded"`
	CacheHit     bool                `json:"cache_hit"`
	Error        string              `json:"error,omitempty"`
}

// ---- trace helpers ----

func plannerPlanTraceFor(plan QueryPlan) plannerPlanTrace {
	options := make([]plannerOptionTrace, 0, len(plan.Options))
	for _, option := range plan.Options {
		options = append(options, plannerOptionTrace{
			Label:    option.Label,
			Expanded: option.Expanded,
			Queries:  append([]string{}, option.Queries...),
		})
	}
	return plannerPlanTrace{
		Mode:         plan.Mode,
		CoreEntity:   plan.CoreEntity,
		Options:      options,
		BuyQueries:   append([]string{}, plan.BuyQueries...),
		GlobalQuery:  plan.GlobalQuery,
		ExcludeNoise: append([]string{}, plan.ExcludeNoise...),
		ClarifyFocus: append([]string{}, plan.ClarifyFocus...),
	}
}

// dispatchedQueriesFor lists the plan's executable queries plus the global and
// GitHub dispatches. reachable is false when no Zhihu client is configured.
// Every planned query is a real dispatch; v0.6 removed the clarify pre-probe
// that used to replace the first angle, so nothing can mark a planned query as
// skipped.
func dispatchedQueriesFor(plan QueryPlan, tech, reachable bool) []dispatchedQueryTrace {
	queries := plan.queries()
	if len(queries) > 6 {
		queries = queries[:6]
	}
	out := make([]dispatchedQueryTrace, 0, len(queries)+2)
	for _, query := range queries {
		out = append(out, dispatchedQueryTrace{
			Query:      query.Query,
			Option:     query.Option,
			Source:     "zhihu",
			Dispatched: reachable,
		})
	}
	globalQuery := plan.GlobalQuery
	if strings.TrimSpace(globalQuery) == "" {
		globalQuery = globalComplaintQuery(plan.CoreEntity)
	}
	out = append(out, dispatchedQueryTrace{Query: globalQuery, Source: "global", Dispatched: reachable})
	if tech && !plan.isCompare() {
		out = append(out, dispatchedQueryTrace{Query: githubQuery(plan.CoreEntity), Source: "github", Dispatched: reachable})
	}
	return out
}

func traceRawQueryObservation(query plannedQuery, source string, elapsed time.Duration, callErr error, items []zhihu.Item) rawQueryTrace {
	return rawQueryTrace{
		Query:     query.Query,
		Source:    source,
		Option:    query.Option,
		ElapsedMS: elapsed.Milliseconds(),
		Error:     errorString(callErr),
		Count:     len(items),
		Items:     traceRawItems(items),
	}
}

// traceRawItems converts raw retrieval items for the trace. body_len and
// body_preview_150 are rune counts, so a CJK body is not cut at 150 bytes.
func traceRawItems(items []zhihu.Item) []rawItemTrace {
	out := make([]rawItemTrace, 0, len(items))
	for _, item := range items {
		body := itemText(item)
		year := 0
		if published := item.Published(); !published.IsZero() {
			year = published.Year()
		}
		out = append(out, rawItemTrace{
			ContentID:      item.ContentID,
			ContentType:    item.ContentType,
			Title:          item.Title,
			URL:            itemURL(item),
			Votes:          item.VoteUpCount,
			Year:           year,
			BodyLen:        len([]rune(body)),
			CommentsCount:  item.CommentCount,
			CommentSamples: len(item.Comments),
			BodyPreview150: truncateRunes(body, 150),
		})
	}
	return out
}

func finalCardsFor(cards []model.EvidenceCard) []finalCardTrace {
	out := make([]finalCardTrace, 0, len(cards))
	for _, card := range cards {
		out = append(out, finalCardTrace{
			N:          card.N,
			EvidenceID: card.EvidenceID,
			SourceKey:  card.SourceID,
			SourceKind: card.SourceKind,
			Option:     card.Option,
			Title:      card.Title,
			Votes:      card.Votes,
			Year:       card.Year,
			Quote:      card.Quote,
		})
	}
	return out
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func nonNilRejections(in []verifierRejectionTrace) []verifierRejectionTrace {
	if in == nil {
		return []verifierRejectionTrace{}
	}
	return in
}

func nonNilRegretPoints(in []model.RegretPoint) []model.RegretPoint {
	if in == nil {
		return []model.RegretPoint{}
	}
	return in
}

// errorString renders one call error for the trace. Errors are short by contract
// and capped here so a pathological provider reply cannot bloat the file.
func errorString(err error) string {
	if err == nil {
		return ""
	}
	return truncateRunes(strings.TrimSpace(err.Error()), 300)
}

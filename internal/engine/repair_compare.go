package engine

// Compare-mode coverage repair (v0.6).
//
// The 21:12 acceptance run returned a three-card A卡-only comparison: the N卡
// plan searched "显存不够 换回 A卡" and "折价 出二手 后悔", which retrieved switch
// tutorials, price news and resale commentary. The stance gate correctly
// rejected every N卡 candidate, so the final result had no N卡 card while the UI
// still presented the decision as a two-sided comparison.
//
// This file adds one bounded, deterministic repair round that runs only when a
// compare side has zero cards after the normal pass:
//
//  1. Re-judge that side's own hard-flaw candidates from the first-pass pool with
//     a focused one-batch gate. Only sentences that already passed the
//     deterministic doors (verbatim in source, self-contained, not advertorial)
//     and mention the side's own failure mechanism are eligible.
//  2. If the focused pass still finds nothing, run at most one new query per
//     missing side (at most two total). The query is a genuinely new hard-flaw
//     angle, never a repeat of a first-pass dispatch, and fetched items are
//     de-duplicated against everything already seen.
//  3. If the side is still empty, fail closed with ErrCompareCoverage instead of
//     returning a one-sided compare result.
//
// Every card produced here is a real candidate sentence: points are built from
// the exact quote (no model rewrite, no synthetic facts), and finalizeBuild still
// runs the verbatim grounding gate. The repair never calls the generator or the
// verifier, so its incremental cost is bounded by the focused gate calls and the
// supplement searches.

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"fanzhesou/internal/model"
	"fanzhesou/internal/search"
)

type compareRepairReport struct {
	MissingBefore    []string
	MissingAfter     []string
	TriggerItems     []string
	Queries          []string
	QueryTargets     []string
	SearchedSides    []string
	Skipped          []string
	CoverageAfter    map[string]int
	RawCount         int
	FocusedGateCalls int
	SearchCalls      int
	GateStats        stanceStats
	FromPool         bool
	Contributed      bool
}

type compareRepairOutcome struct {
	result   model.SearchResult
	accepted level1Result
	pool     []search.AtomicSentence
	stats    model.VerificationStats
	report   compareRepairReport
}

var repairFailureCues = []string{
	"后悔", "翻车", "踩坑", "退货", "返厂", "烧", "坏", "花屏", "黑屏", "掉驱动",
	"爆显存", "闪退", "折腾", "难受", "亏", "闲置", "吃灰", "噪音", "贵", "不值",
	"劝退", "别买", "千万别", "被坑", "扯皮", "维修", "故障", "失望", "发热",
	"功耗", "掉帧", "卡顿", "爆", "踩雷", "避雷",
}

// repairForbiddenTopics keep tutorials, market reports and advertorials out of
// the repair pool even when they mention a failure mechanism word.
var repairForbiddenTopics = []string{
	"教程", "如何", "怎么", "安装", "更换", "推荐", "选购", "排行", "实测", "测评",
	"日报", "行情", "价格", "报价", "回收", "二手", "折价", "转卖", "矿卡", "跑分",
	"参数", "首发", "导购", "软文", "盘点", "汇总",
}

func compareMissingSides(plan QueryPlan, cards []model.EvidenceCard) []PlanOption {
	missing := make([]PlanOption, 0, len(plan.Options))
	for _, option := range plan.Options {
		count := 0
		for _, card := range cards {
			if card.Option == option.Label {
				count++
			}
		}
		if count == 0 {
			missing = append(missing, option)
		}
	}
	return missing
}

func compareCoverageCounts(plan QueryPlan, cards []model.EvidenceCard) map[string]int {
	out := make(map[string]int, len(plan.Options))
	for _, option := range plan.Options {
		out[option.Label] = 0
	}
	for _, card := range cards {
		if _, ok := out[card.Option]; ok {
			out[card.Option]++
		}
	}
	return out
}

func addStanceStats(total *stanceStats, part stanceStats) {
	total.Batches += part.Batches
	total.Judged += part.Judged
	total.Picked += part.Picked
	total.Regret += part.Regret
	total.Negative += part.Negative
	total.Rejected += part.Rejected
	total.MissingCount += part.MissingCount
}

// repairSideCandidates returns the first-pass sentences that may legitimately be
// re-judged for one missing compare side. The doors are deterministic so a
// tutorial, market report, advertorial or cross-option sentence never reaches the
// focused prompt.
func repairSideCandidates(plan QueryPlan, pool []search.AtomicSentence, option PlanOption) []search.AtomicSentence {
	out := make([]search.AtomicSentence, 0, 8)
	seen := map[string]bool{}
	for _, sentence := range pool {
		if optionForAtomicSentence(plan, sentence) != option.Label {
			continue
		}
		if stanceSourceRejection(plan, sentence) != "" {
			continue
		}
		if !repairCandidateText(plan, option, sentence.Text) {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(sentence.Text))
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, sentence)
	}
	return capRepairPool(out, stanceBatchMaxArticles, stanceBatchMaxSentences)
}

func repairCandidateText(plan QueryPlan, option PlanOption, text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return false
	}
	axes := optionFailureAxesFor(option)
	tokens := append([]string{}, axes.primaryTokens...)
	tokens = append(tokens, axes.secondaryTokens...)
	tokens = append(tokens, axes.tertiaryTokens...)
	if len(tokens) == 0 || !containsAny(lower, tokens) {
		return false
	}
	if !containsAny(lower, repairFailureCues) {
		return false
	}
	if containsAny(lower, repairForbiddenTopics) {
		return false
	}
	for _, other := range plan.Options {
		if other.Label == option.Label {
			continue
		}
		for _, needle := range append([]string{other.Label, other.Expanded}, optionTokens(other)...) {
			needle = strings.ToLower(strings.TrimSpace(needle))
			if len([]rune(needle)) >= 2 && strings.Contains(lower, needle) {
				return false
			}
		}
	}
	return true
}

func capRepairPool(pool []search.AtomicSentence, maxArticles, maxSentences int) []search.AtomicSentence {
	if len(pool) == 0 {
		return nil
	}
	out := make([]search.AtomicSentence, 0, len(pool))
	articles := map[string]bool{}
	for _, sentence := range pool {
		key := strings.TrimSpace(sentence.SourceKey)
		if key == "" {
			key = strings.TrimSpace(sentence.Source.ContentID)
		}
		if !articles[key] {
			if len(articles) >= maxArticles {
				continue
			}
			articles[key] = true
		}
		out = append(out, sentence)
		if len(out) >= maxSentences {
			break
		}
	}
	return out
}

// repairPointsFromSentences builds honest, quote-backed points from sentences
// that already passed the focused stance gate. It never paraphrases: detail is
// the exact sentence text, so the final grounding gate accepts it.
func repairPointsFromSentences(plan QueryPlan, sentences []search.AtomicSentence, now time.Time, start int) []generatedPoint {
	usedTitles := map[string]bool{}
	out := make([]generatedPoint, 0, len(sentences))
	for _, sentence := range sentences {
		option := optionForAtomicSentence(plan, sentence)
		if option == "" {
			continue
		}
		title := deterministicTitle(cardFromAtomic(sentence, now), usedTitles)
		if title == "" || isGenericPointTitle(title) || isGenericSummaryTitle(title) {
			// A concrete mechanism title keeps the rebuilt per-option/top summary
			// from filtering the repair point as generic. It is derived from the
			// plan's own axis, never from a fabricated fact.
			axes := optionFailureAxesFor(planOptionByLabel(plan, option))
			title = "原句提到的具体硬伤"
			if axes.primaryPhrase != "" {
				title = option + "的" + axes.primaryPhrase
			}
		}
		usedTitles[title] = true
		id := fmt.Sprintf("repair-%s-%s", sanitizeIDPart(option), strconv.Itoa(start+len(out)+1))
		out = append(out, generatedPoint{
			ID:            id,
			Option:        option,
			Title:         clampText(title, 24),
			Detail:        clampText(sentence.Text, 120),
			EvidenceIDs:   []string{sentence.ID},
			SupportReason: "原句直接描述了该选项自己的硬伤。",
			UserMatch:     "uncertain",
			MatchReason:   "这条来自缺失侧的定向补判，用户尚未确认该条件。",
		})
		if len(out) >= 2 {
			break
		}
	}
	return out
}

func sanitizeIDPart(value string) string {
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= 0x80:
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "option"
	}
	return b.String()
}

// repairCompareCoverage runs the bounded missing-side round. It returns the
// rebuilt result plus a report for the trace, or ErrCompareCoverage if a side is
// still empty after one focused pass and at most one new query.
func (s *Service) repairCompareCoverage(
	ctx context.Context,
	decision *model.Decision,
	plan QueryPlan,
	byokKey string,
	rawPool []search.AtomicSentence,
	gatedPool []search.AtomicSentence,
	accepted level1Result,
	stats model.VerificationStats,
	first model.SearchResult,
	now time.Time,
	outcome retrievalOutcomeV04,
	llmCalls int,
	degraded bool,
) (compareRepairOutcome, error) {
	report := compareRepairReport{CoverageAfter: map[string]int{}}
	missing := compareMissingSides(plan, first.Evidence)
	report.MissingBefore = optionLabelsOf(missing)
	for _, option := range missing {
		report.TriggerItems = append(report.TriggerItems, fmt.Sprintf("选项 %s（%s）的有效后悔点只有0条，定向补判/补搜", option.Label, option.Expanded))
	}
	if len(missing) == 0 {
		report.CoverageAfter = compareCoverageCounts(plan, first.Evidence)
		return compareRepairOutcome{result: first, accepted: accepted, pool: gatedPool, stats: stats, report: report}, nil
	}

	seenItems := map[string]bool{}
	for _, sentence := range rawPool {
		for _, key := range itemKeys(sentence.Source.ContentID, sentence.Source.URL) {
			seenItems[key] = true
		}
	}
	var extraSentences []search.AtomicSentence
	var extraPoints []generatedPoint
	poolIDs := map[string]bool{}
	for _, sentence := range gatedPool {
		poolIDs[strings.ToUpper(strings.TrimSpace(sentence.ID))] = true
	}
	addRepairSentences := func(sentences []search.AtomicSentence) {
		for _, sentence := range sentences {
			id := strings.ToUpper(strings.TrimSpace(sentence.ID))
			if id == "" || poolIDs[id] {
				// A pool-side repair sentence may already be in the first-pass
				// gated pool (gate kept it but no card used it). Never append the
				// same ID twice: AtomicByID keeps only the last copy.
				continue
			}
			poolIDs[id] = true
			extraSentences = append(extraSentences, sentence)
		}
	}
	searches := 0
	focusCtx := ctx
	if searchTraceFrom(ctx) != nil {
		focusCtx = withSearchTracePhase(ctx, tracePhaseGap)
	}

	for _, option := range missing {
		candidates := repairSideCandidates(plan, rawPool, option)
		if len(candidates) > 0 {
			report.FromPool = true
			kept, gateStats, calls, err := s.gateSemanticPoolFocused(focusCtx, decision, plan, candidates, byokKey, option.Label)
			report.FocusedGateCalls += calls
			addStanceStats(&report.GateStats, gateStats)
			if err != nil {
				report.Skipped = append(report.Skipped, fmt.Sprintf("选项 %s 首轮候选补判失败：%v", option.Label, err))
			}
			if len(kept) > 0 {
				addRepairSentences(kept)
				extraPoints = append(extraPoints, repairPointsFromSentences(plan, kept, now, len(extraPoints))...)
				continue
			}
		}
		query := gapQueryForOption(plan, option)
		if query == "" {
			report.Skipped = append(report.Skipped, fmt.Sprintf("选项 %s 没有新的硬伤检索角度，跳过补搜", option.Label))
			continue
		}
		if searches >= 2 {
			// Hard cap: at most two supplement searches per search invocation,
			// regardless of how many compare options are missing.
			report.Skipped = append(report.Skipped, fmt.Sprintf("选项 %s 的补搜被总量上限（2 次）拦下", option.Label))
			continue
		}
		if s.deps.Zhihu == nil || !s.deps.Zhihu.HasSecret() {
			report.Skipped = append(report.Skipped, fmt.Sprintf("选项 %s 需要补搜但知乎不可用，跳过", option.Label))
			continue
		}
		searches++
		report.Queries = append(report.Queries, query)
		report.QueryTargets = append(report.QueryTargets, option.Label)
		report.SearchedSides = append(report.SearchedSides, option.Label)
		items, calls, _ := s.fetchRepairQuery(focusCtx, plan, option, query, seenItems)
		report.SearchCalls += calls
		report.RawCount += len(items)
		if len(items) == 0 {
			continue
		}
		fresh := search.BuildAtomicPool(search.BuildCandidates(sourceItemsV04(items, plan, decision.DecisionText)))
		// BuildAtomicPool always starts at P1. Without a per-round prefix, a
		// supplement sentence P1_S1 would overwrite the first pass's P1_S1 in the
		// combined pool (AtomicByID keeps the last copy), so an A卡 point could
		// cite the N卡 repair quote. Prefix every supplement sentence first; R1/R2
		// keep two missing-side searches apart as well.
		fresh = prefixAtomicPool(fresh, "R"+strconv.Itoa(searches))
		candidates = repairSideCandidates(plan, fresh, option)
		if len(candidates) == 0 {
			continue
		}
		kept, gateStats, gateCalls, err := s.gateSemanticPoolFocused(focusCtx, decision, plan, candidates, byokKey, option.Label)
		report.FocusedGateCalls += gateCalls
		addStanceStats(&report.GateStats, gateStats)
		if err != nil {
			report.Skipped = append(report.Skipped, fmt.Sprintf("选项 %s 补搜补判失败：%v", option.Label, err))
			continue
		}
		if len(kept) > 0 {
			addRepairSentences(kept)
			extraPoints = append(extraPoints, repairPointsFromSentences(plan, kept, now, len(extraPoints))...)
		}
	}

	result := first
	if len(extraPoints) > 0 {
		accepted.Points = append(accepted.Points, extraPoints...)
		stats.Supported += len(extraPoints)
		// The first-pass summary was written before this side had any card, so it
		// may explicitly say the missing side had no evidence. Keeping it would
		// contradict the repaired card set; clear the top summary and every
		// repaired side's option summary so resolveFinalSummaries rebuilds them
		// from the new, distinct points.
		accepted.Summary = ""
		for _, side := range report.MissingBefore {
			delete(accepted.OptionSummaries, side)
		}
		allPool := append(append([]search.AtomicSentence{}, gatedPool...), extraSentences...)
		cards, points, optionRegrets, summary, builtStats := finalizeBuild(plan, accepted, allPool, now, stats)
		result = buildResult(decision.ID, plan, cards, points, optionRegrets, summary, builtStats, now, outcome, llmCalls+report.FocusedGateCalls, degraded)
		result.LLMCalls = llmCalls + report.FocusedGateCalls
		result.ZhihuCalls = outcome.zhihuSearchCalls + report.SearchCalls
		result.Degraded = degraded
		report.Contributed = true
	}
	report.MissingAfter = optionLabelsOf(compareMissingSides(plan, result.Evidence))
	report.CoverageAfter = compareCoverageCounts(plan, result.Evidence)
	if len(report.MissingAfter) > 0 {
		return compareRepairOutcome{result: first, accepted: accepted, pool: gatedPool, stats: stats, report: report},
			fmt.Errorf("%w: missing %s after one repair round", ErrCompareCoverage, strings.Join(report.MissingAfter, "、"))
	}
	return compareRepairOutcome{
		result:   result,
		accepted: accepted,
		pool:     append(append([]search.AtomicSentence{}, gatedPool...), extraSentences...),
		stats:    stats,
		report:   report,
	}, nil
}

func (s *Service) fetchRepairQuery(ctx context.Context, plan QueryPlan, option PlanOption, query string, seen map[string]bool) ([]searchItemV04, int, int) {
	client := s.deps.Zhihu
	if client == nil || !client.HasSecret() {
		return nil, 0, 0
	}
	tr := searchTraceFrom(ctx)
	started := time.Now()
	resp, err := client.Search(ctx, query, 8)
	elapsed := time.Since(started)
	failures := 0
	if err != nil {
		failures = 1
		if tr != nil {
			tr.appendRawQuery(traceRawQueryObservation(plannedQuery{Query: query, Option: option.Label}, "gap", elapsed, err, nil))
		}
		return nil, 1, failures
	}
	out := make([]searchItemV04, 0, len(resp.Items))
	for _, item := range resp.Items {
		keyed := false
		for _, key := range itemKeys(item.ContentID, itemURL(item)) {
			if seen[key] {
				keyed = true
				break
			}
		}
		if keyed {
			continue
		}
		for _, key := range itemKeys(item.ContentID, itemURL(item)) {
			seen[key] = true
		}
		out = append(out, searchItemV04{item: item, origin: 0, option: option.Label})
	}
	if tr != nil {
		tr.appendRawQuery(traceRawQueryObservation(plannedQuery{Query: query, Option: option.Label}, "gap", elapsed, nil, resp.Items))
	}
	return out, 1, failures
}

func itemKeys(contentID, url string) []string {
	out := make([]string, 0, 2)
	if id := strings.ToLower(strings.TrimSpace(contentID)); id != "" {
		out = append(out, "id:"+id)
	}
	if normalized := strings.ToLower(strings.TrimSpace(url)); normalized != "" {
		out = append(out, "url:"+normalized)
	}
	return out
}

func optionLabelsOf(options []PlanOption) []string {
	out := make([]string, 0, len(options))
	for _, option := range options {
		out = append(out, option.Label)
	}
	return out
}

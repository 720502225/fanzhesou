package engine

import (
	"strings"
	"testing"

	"fanzhesou/internal/model"
)

func TestPlannerFallbackDetectsGPUCompare(t *testing.T) {
	plan := fallbackPlan("我现在想买一块显卡打游戏，我买A卡还是N卡", nil)
	if plan.Mode != "compare" || len(plan.Options) != 2 {
		t.Fatalf("plan = %+v, want compare with 2 options", plan)
	}
	if plan.Options[0].Label != "A卡" || plan.Options[1].Label != "N卡" {
		t.Fatalf("options = %+v", plan.Options)
	}
	if !strings.Contains(plan.Options[0].Expanded, "AMD") || !strings.Contains(plan.Options[1].Expanded, "NVIDIA") {
		t.Fatalf("expanded options = %+v", plan.Options)
	}
	if len(plan.Options[0].Queries) != 2 || len(plan.Options[1].Queries) != 2 {
		t.Fatalf("queries per option = %+v", plan.Options)
	}
	joined := ""
	for _, query := range plan.queries() {
		joined += query.Query + " "
	}
	if !strings.Contains(joined, "AMD") || !strings.Contains(joined, "NVIDIA") {
		t.Fatalf("option queries do not expand both sides: %s", joined)
	}
	if !strings.Contains(joined, "换回") {
		t.Fatalf("compare queries lack switch-back asymmetry: %s", joined)
	}
	if !strings.Contains(joined, "掉驱动") || !strings.Contains(joined, "显存不够") {
		t.Fatalf("compare queries lack option-specific failure mechanisms: %s", joined)
	}
	for _, option := range plan.Options {
		other := "N卡"
		if option.Label == "N卡" {
			other = "A卡"
		}
		optionJoined := strings.Join(option.Queries, " ")
		if !strings.Contains(optionJoined, "换回") || !strings.Contains(optionJoined, other) {
			t.Errorf("option %s queries lack asymmetric 换回 %s: %v", option.Label, other, option.Queries)
		}
	}
	assertNoPlanPoisonOrTiming(t, plan)
	if len(plan.ExcludeNoise) == 0 {
		t.Fatal("new-card GPU case must exclude 二手/矿卡 noise")
	}
	for _, noise := range []string{"矿卡", "二手", "捡漏"} {
		if !containsAny(strings.Join(plan.ExcludeNoise, " "), []string{noise}) {
			t.Errorf("noise list missing %q: %v", noise, plan.ExcludeNoise)
		}
	}
}

func TestPlannerFallbackKeepsExplicitSecondHand(t *testing.T) {
	plan := fallbackPlan("预算900，想买一张二手显卡，A卡还是N卡", nil)
	if len(plan.ExcludeNoise) != 0 {
		t.Fatalf("explicit second-hand decision must not exclude 二手: %v", plan.ExcludeNoise)
	}
}

func TestPlannerFallbackIgnoresTrailingContextAfterSecondOption(t *testing.T) {
	plan := fallbackPlan("想买N卡还是A卡，主要玩GTA6", nil)
	if plan.Mode != "compare" || len(plan.Options) != 2 {
		t.Fatalf("plan = %+v, want compare with 2 options", plan)
	}
	if plan.Options[0].Label != "N卡" || plan.Options[1].Label != "A卡" {
		t.Fatalf("trailing context leaked into option labels: %+v", plan.Options)
	}
}

func TestPlannerNormalizeExpandsAndCapsQueries(t *testing.T) {
	in := QueryPlan{
		Mode:       " compare ",
		CoreEntity: "显卡",
		Options: []PlanOption{
			{Label: "A卡", Expanded: "AMD Radeon 显卡", Queries: []string{"A卡 后悔", "A卡 踩坑", "A卡 测评"}},
			{Label: "N卡", Expanded: "NVIDIA RTX 显卡", Queries: []string{"N卡 后悔"}},
			{Label: "其他", Expanded: "其他"},
		},
	}
	plan := normalizePlan(in, "买A卡还是N卡", nil)
	if plan.Mode != "compare" || len(plan.Options) != 2 {
		t.Fatalf("plan = %+v", plan)
	}
	if len(plan.Options[0].Queries) != 2 || len(plan.Options[1].Queries) != 2 {
		t.Fatalf("queries per option = %+v", plan.Options)
	}
	for _, option := range plan.Options {
		for _, query := range option.Queries {
			if containsAny(query, bannedQueryWords) {
				t.Errorf("banned shopping word in query %q", query)
			}
		}
		other := "N卡"
		if option.Label == "N卡" {
			other = "A卡"
		}
		if !strings.Contains(strings.Join(option.Queries, " "), "换回 "+other) {
			t.Errorf("option %s lost the asymmetric switch-back query: %v", option.Label, option.Queries)
		}
	}
	assertNoPlanPoisonOrTiming(t, plan)
	if len(plan.ClarifyFocus) != 0 {
		t.Logf("clarify focus is optional: %v", plan.ClarifyFocus)
	}
}

func TestPlannerNormalizeForcesOptionExpansion(t *testing.T) {
	plan := normalizePlan(QueryPlan{
		Mode:       "compare",
		CoreEntity: "显卡",
		Options: []PlanOption{
			{Label: "A卡", Expanded: "AMD Radeon 显卡", Queries: []string{"A卡 掉驱动 游戏闪退 后悔", "A卡 光追 FSR 画质糊 劝退"}},
			{Label: "N卡", Expanded: "英伟达 NVIDIA RTX 显卡", Queries: []string{"N卡 650W电源 带不动 后悔", "N卡 同价位 显存小 光追掉帧 踩坑"}},
		},
	}, "我现在想买一块显卡打游戏，我买A卡还是N卡", nil)
	if len(plan.Options) != 2 {
		t.Fatalf("options = %+v", plan.Options)
	}
	for _, option := range plan.Options {
		if len(option.Queries) != 2 {
			t.Fatalf("option %s queries = %v, want 2", option.Label, option.Queries)
		}
		joined := strings.ToLower(strings.Join(option.Queries, " "))
		if !strings.Contains(joined, strings.ToLower(option.Expanded)) {
			t.Errorf("option %s queries lack expanded phrase %q: %v", option.Label, option.Expanded, option.Queries)
		}
		if !containsAny(joined, []string{"后悔", "吐槽", "劝退"}) {
			t.Errorf("option %s queries lost regret language: %v", option.Label, option.Queries)
		}
		other := "N卡"
		if option.Label == "N卡" {
			other = "A卡"
		}
		if !strings.Contains(joined, "换回") || !strings.Contains(joined, strings.ToLower(other)) {
			t.Errorf("option %s queries lack asymmetric 换回 %s: %v", option.Label, other, option.Queries)
		}
	}
	assertNoPlanPoisonOrTiming(t, plan)
}

func TestPlannerAnswerRiskFacetsFeedBuyQueries(t *testing.T) {
	answers := []model.ClarifyAnswer{
		{QuestionID: "q1", Chip: "没有私桩"},
		{QuestionID: "q2", Chip: "一家五口"},
		{QuestionID: "q3", Chip: "需要分期"},
	}
	plan := normalizePlan(QueryPlan{
		Mode:       "buy_or_not",
		CoreEntity: "小米SU7",
		BuyQueries: []string{"小米SU7 后悔 劝退", "小米SU7 长期 吐槽 后悔", "小米SU7 真实体验 后悔"},
	}, "想买小米SU7", answers)
	joined := strings.Join(plan.BuyQueries, " ")
	for _, want := range []string{"没私桩 充电", "后排 空间", "分期 月供"} {
		if !strings.Contains(joined, want) {
			t.Errorf("answer-driven query term %q missing: %v", want, plan.BuyQueries)
		}
	}
	if len(plan.BuyQueries) != 3 {
		t.Fatalf("buy queries = %v, want 3", plan.BuyQueries)
	}
	assertNoPlanPoisonOrTiming(t, plan)
}

func TestPlannerSU7QueriesNoPoisonOrTiming(t *testing.T) {
	answers := []model.ClarifyAnswer{
		{QuestionID: "q1", Chip: "没有私桩"},
		{QuestionID: "q2", Chip: "后排经常坐人"},
		{QuestionID: "q3", Chip: "需要分期"},
	}
	plan := fallbackPlan("想买小米SU7，担心充电不方便", answers)
	if plan.CoreEntity != "小米SU7" {
		t.Fatalf("core entity = %q, want 小米SU7", plan.CoreEntity)
	}
	if plan.Mode != "buy_or_not" {
		t.Fatalf("mode = %q, want buy_or_not", plan.Mode)
	}
	if len(plan.BuyQueries) != 3 {
		t.Fatalf("buy queries = %v, want 3", plan.BuyQueries)
	}
	for _, wanted := range []string{"小米SU7", "没私桩 充电", "后排 空间", "分期 月供"} {
		if !strings.Contains(strings.Join(plan.BuyQueries, " "), wanted) {
			t.Errorf("SU7 plan missing %q: %v", wanted, plan.BuyQueries)
		}
	}
	assertNoPlanPoisonOrTiming(t, plan)
}

func TestPlannerStripsPoisonAndTimingTerms(t *testing.T) {
	cleaned := cleanPlanQuery("小米SU7 最新款 避坑 攻略 实录 值得买")
	if containsAny(cleaned, []string{"最新款", "避坑", "踩坑", "攻略", "实录", "值得买"}) {
		t.Fatalf("poison/timing terms survived: %q", cleaned)
	}
	if !containsAny(cleaned, []string{"后悔", "吐槽"}) {
		t.Errorf("poison replacement lost the regret angle: %q", cleaned)
	}
	for _, raw := range []string{
		"小米SU7 什么时候买 等新款 买哪款",
		"小米SU7 最新款 等不等新款",
	} {
		if cleaned := cleanPlanQuery(raw); containsAny(cleaned, plannerTimingBiasTerms) {
			t.Errorf("timing bias survived: %q -> %q", raw, cleaned)
		}
	}
	plan := normalizePlan(QueryPlan{
		Mode:       "buy_or_not",
		CoreEntity: "小米SU7",
		BuyQueries: []string{
			"小米SU7 最新款 避坑 踩坑 攻略",
			"小米SU7 什么时候买 等新款 买哪款",
			"小米SU7 值得买 实录 后悔",
		},
	}, "想买小米SU7", nil)
	if len(plan.BuyQueries) < 2 {
		t.Fatalf("normalized buy queries = %v, want 2..3", plan.BuyQueries)
	}
	assertNoPlanPoisonOrTiming(t, plan)
}

func TestPlannerAnswerRiskFacetsSkipSatisfiedAnswers(t *testing.T) {
	if facets := answerRiskFacets([]model.ClarifyAnswer{
		{Chip: "全款轻松"},
		{Chip: "有私人充电桩"},
		{Chip: "后排不常坐人"},
	}); len(facets) != 0 {
		t.Fatalf("satisfied answers must not become risk facets: %v", facets)
	}
	facets := answerRiskFacets([]model.ClarifyAnswer{
		{Chip: "没有私桩"},
		{Chip: "家里有长毛猫"},
		{Chip: "需要分期"},
	})
	joined := strings.Join(facets, "|")
	for _, want := range []string{"没私桩 充电", "维护 清理", "分期 月供"} {
		if !strings.Contains(joined, want) {
			t.Errorf("risk facet %q missing: %v", want, facets)
		}
	}
}

// The v0.6 acceptance run produced a compare plan whose N卡 side was searched
// only on transactional facets ("掉价 出二手 后悔"), which pulled price news and
// left the N卡 side without usable testimony. normalizePlan must force the
// option's hardware failure mechanism into at least one query.
func TestPlannerNormalizeForcesCompareMechanismQuery(t *testing.T) {
	plan := normalizePlan(QueryPlan{
		Mode:       "compare",
		CoreEntity: "显卡",
		Options: []PlanOption{
			{Label: "A卡", Expanded: "AMD Radeon 显卡", Queries: []string{"AMD Radeon 显卡 折价 出二手 后悔", "AMD Radeon 显卡 价格 虚高 后悔"}},
			{Label: "N卡", Expanded: "英伟达 NVIDIA RTX 显卡", Queries: []string{"英伟达 NVIDIA RTX 显卡 掉价 出二手 后悔", "英伟达 NVIDIA RTX 显卡 价格 虚高 后悔"}},
		},
	}, "我买显卡a卡还是n卡", nil)
	if len(plan.Options) != 2 {
		t.Fatalf("options = %+v", plan.Options)
	}
	for _, option := range plan.Options {
		joined := strings.ToLower(strings.Join(option.Queries, " "))
		if !containsAny(joined, []string{"掉驱动", "显存", "驱动"}) {
			t.Errorf("option %s queries lost the failure mechanism: %v", option.Label, option.Queries)
		}
	}
	assertNoPlanPoisonOrTiming(t, plan)
}

// The 21:12 acceptance plan wrote the N卡 primary as "显存不够 换回 A卡" and the
// second query as the transactional "折价 出二手 后悔". normalizePlan must replace
// the transactional angle with the option's own secondary hard flaw, keep the
// switch-back query, and never let the primary name the other option.
func TestPlannerNormalizeReplacesTransactionalCompareQuery(t *testing.T) {
	plan := normalizePlan(QueryPlan{
		Mode:       "compare",
		CoreEntity: "显卡",
		Options: []PlanOption{
			{Label: "A卡", Expanded: "AMD Radeon 显卡", Queries: []string{"AMD Radeon 显卡 掉驱动 黑屏 换回 N卡", "AMD Radeon 显卡 光追 画质 后悔"}},
			{Label: "N卡", Expanded: "英伟达 NVIDIA RTX 显卡", Queries: []string{"英伟达 NVIDIA RTX 显卡 显存不够 换回 A卡", "英伟达 NVIDIA RTX 显卡 折价 出二手 后悔"}},
		},
	}, "我买显卡a卡还是n卡", nil)
	if len(plan.Options) != 2 {
		t.Fatalf("options = %+v", plan.Options)
	}
	var nQueries []string
	for _, option := range plan.Options {
		if option.Label != "N卡" {
			continue
		}
		if len(option.Queries) != 2 {
			t.Fatalf("N卡 queries = %v, want 2", option.Queries)
		}
		nQueries = option.Queries
		joined := strings.ToLower(strings.Join(option.Queries, " "))
		if !containsAny(joined, []string{"供电", "返厂", "烧接口"}) {
			t.Errorf("N卡 lost its own secondary hard-flaw axis: %v", option.Queries)
		}
		if !strings.Contains(joined, "换回") || !strings.Contains(joined, "a卡") {
			t.Errorf("N卡 lost the asymmetric switch-back query: %v", option.Queries)
		}
		primary := strings.ToLower(option.Queries[0])
		if strings.Contains(primary, "换回") || strings.Contains(primary, "折价") ||
			strings.Contains(primary, "二手") || strings.Contains(primary, "价格") {
			t.Errorf("N卡 primary query still contains switch-back/trade words: %q", option.Queries[0])
		}
		if strings.Contains(primary, "a卡") {
			t.Errorf("N卡 primary query names the other option: %q", option.Queries[0])
		}
		if !containsAny(primary, []string{"显存", "爆显存", "显存不足"}) {
			t.Errorf("N卡 primary query lost its own hard flaw: %q", option.Queries[0])
		}
	}
	if len(nQueries) != 2 {
		t.Fatalf("N卡 option not found: %+v", plan.Options)
	}
	assertNoPlanPoisonOrTiming(t, plan)
}

// Every compare option's first dispatched query must be an own-side hard flaw,
// never a transactional or cross-option query, even when the model writes only
// resale facets for both sides.
func TestPlannerComparePrimaryIsOwnSideHardFlaw(t *testing.T) {
	plan := normalizePlan(QueryPlan{
		Mode:       "compare",
		CoreEntity: "显卡",
		Options: []PlanOption{
			{Label: "A卡", Expanded: "AMD Radeon 显卡", Queries: []string{"AMD Radeon 显卡 折价 出二手 后悔", "AMD Radeon 显卡 价格 虚高 后悔"}},
			{Label: "N卡", Expanded: "英伟达 NVIDIA RTX 显卡", Queries: []string{"英伟达 NVIDIA RTX 显卡 掉价 出二手 后悔", "英伟达 NVIDIA RTX 显卡 价格 虚高 后悔"}},
		},
	}, "我买显卡a卡还是n卡", nil)
	for _, option := range plan.Options {
		primary := strings.ToLower(option.Queries[0])
		other := "n卡"
		if option.Label == "N卡" {
			other = "a卡"
		}
		if strings.Contains(primary, other) || containsAny(primary, compareTradeWords) {
			t.Errorf("%s primary = %q, want own-side hard flaw without %q/trade words", option.Label, option.Queries[0], other)
		}
		if !containsAny(primary, []string{"掉驱动", "驱动", "显存"}) {
			t.Errorf("%s primary = %q, want its own failure mechanism", option.Label, option.Queries[0])
		}
	}
}

// assertNoPlanPoisonOrTiming pins the v0.6 query hygiene contract for every
// entity/option query and the global query.
func assertNoPlanPoisonOrTiming(t *testing.T, plan QueryPlan) {
	t.Helper()
	var queries []string
	queries = append(queries, plan.BuyQueries...)
	queries = append(queries, plan.GlobalQuery)
	for _, option := range plan.Options {
		queries = append(queries, option.Queries...)
	}
	forbidden := []string{
		"最新款", "等新款", "等不等新款", "什么时候买", "什么时候入手", "买哪款", "哪款配置",
		"避坑", "踩坑", "攻略", "实录", "值得买",
	}
	for _, query := range queries {
		for _, term := range forbidden {
			if strings.Contains(query, term) {
				t.Errorf("plan query %q contains forbidden term %q", query, term)
			}
		}
	}
}

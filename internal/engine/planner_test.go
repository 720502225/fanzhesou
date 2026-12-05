package engine

import (
	"strings"
	"testing"

	"fanzhesou/internal/model"
)

func TestFallbackPlannerDetectsGPUCompare(t *testing.T) {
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
	queries := plan.queries()
	if len(queries) < 2 {
		t.Fatalf("queries = %+v", queries)
	}
	joined := ""
	for _, query := range queries {
		joined += query.Query + " "
	}
	if !strings.Contains(joined, "AMD") || !strings.Contains(joined, "NVIDIA") {
		t.Fatalf("option queries do not expand both sides: %s", joined)
	}
	if !containsAny(joined, []string{"后悔", "踩坑"}) {
		t.Fatalf("queries lack regret language: %s", joined)
	}
	if len(plan.ExcludeNoise) == 0 {
		t.Fatal("new-card GPU case must exclude 二手/矿卡 noise")
	}
	for _, noise := range []string{"矿卡", "二手", "捡漏"} {
		if !containsAny(strings.Join(plan.ExcludeNoise, " "), []string{noise}) {
			t.Errorf("noise list missing %q: %v", noise, plan.ExcludeNoise)
		}
	}
}

func TestFallbackPlannerKeepsExplicitSecondHand(t *testing.T) {
	plan := fallbackPlan("预算900，想买一张二手显卡，A卡还是N卡", nil)
	if len(plan.ExcludeNoise) != 0 {
		t.Fatalf("explicit second-hand decision must not exclude 二手: %v", plan.ExcludeNoise)
	}
}

func TestNormalizePlanExpandsAndCapsQueries(t *testing.T) {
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
	}
	if len(plan.ClarifyFocus) != 0 {
		t.Logf("clarify focus is optional: %v", plan.ClarifyFocus)
	}
}

func TestNormalizePlanForcesOptionExpansion(t *testing.T) {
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
		if !containsAny(joined, []string{"后悔", "踩坑", "劝退"}) {
			t.Errorf("option %s queries lost regret language: %v", option.Label, option.Queries)
		}
	}
}

func TestFirstAnswerFacetFeedsBuyQuery(t *testing.T) {
	plan := normalizePlan(QueryPlan{
		Mode:       "buy_or_not",
		CoreEntity: "扫地机器人",
		BuyQueries: []string{"扫地机器人 后悔 劝退", "扫地机器人 踩坑 吐槽 崩溃"},
	}, "预算4000，租房养猫，想买扫地机器人", []model.ClarifyAnswer{{QuestionID: "q1", Chip: "租房"}})
	if !strings.Contains(plan.BuyQueries[0], "租房") {
		t.Fatalf("first query lost the answer facet: %v", plan.BuyQueries)
	}
}

package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"fanzhesou/internal/model"
	"fanzhesou/internal/search"
)

func v04Answers() []model.ClarifyAnswer {
	return []model.ClarifyAnswer{
		{QuestionID: "q1", Chip: "主要玩光追3A"},
		{QuestionID: "q2", Chip: "电源850W够用"},
	}
}

func v04CompareItems() []map[string]any {
	return []map[string]any{
		fakeZhihuItem("a-1", "A卡 掉驱动 后悔 真实体验", "https://www.zhihu.com/question/1001/answer/1", 2026, 500, "A卡更新驱动后黑屏，光追也不稳，折腾了两天。"),
		fakeZhihuItem("a-2", "A卡 FSR 光追 劝退", "https://www.zhihu.com/question/1002/answer/1", 2026, 420, "A卡光追性能弱，开 FSR 后画质糊，最后还是换回 N 卡。"),
		fakeZhihuItem("n-1", "N卡 同价位 显存小 后悔", "https://www.zhihu.com/question/2001/answer/1", 2026, 460, "N卡同价位只有 8G 显存，新游戏一开材质就爆显存。"),
		fakeZhihuItem("n-2", "N卡 12VHPWR 供电 踩坑", "https://www.zhihu.com/question/2002/answer/1", 2026, 410, "N卡 12VHPWR 接口没插紧，烧了接口，售后扯皮很久。"),
		fakeZhihuItem("noise-1", "N卡 二手矿卡 900元捡漏翻车", "https://www.zhihu.com/question/3001/answer/1", 2026, 900, "二手矿卡用了一个月就花屏，贪便宜捡漏最后亏大了。"),
	}
}

func v04SimZhihu(t *testing.T, custom []map[string]any) (*fakeZhihu, *fakeCache, *Service) {
	t.Helper()
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	if custom != nil {
		zhihuFake.setCustom(custom)
	}
	llm := newFakeLLM(t, func(system, user string) string {
		switch {
		case strings.Contains(system, "检索规划器"):
			return `{"decision_mode":"compare","core_entity":"显卡","options":[{"label":"A卡","expanded":"AMD Radeon 显卡","queries":["AMD Radeon 显卡 后悔 踩坑","AMD Radeon 显卡 缺点 真实体验"]},{"label":"N卡","expanded":"英伟达 NVIDIA RTX 显卡","queries":["英伟达 NVIDIA RTX 显卡 后悔 踩坑","英伟达 NVIDIA RTX 显卡 缺点 真实体验"]}],"global_query":"显卡 后悔 吐槽 避雷 真实体验","exclude_noise":["矿卡","二手","捡漏"],"clarify_focus":["主要玩什么","电源够不够"]}`
		case strings.Contains(system, "证据生成器"):
			return v04GenerationJSON(user)
		case strings.Contains(system, "语义核验器"):
			return v04VerifierJSON(user)
		default:
			return defaultLLMReply(system, user)
		}
	})
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	return zhihuFake, cache, svc
}

func v04GenerationJSON(user string) string {
	byOption := map[string][]string{}
	current := ""
	for _, line := range strings.Split(user, "\n") {
		if strings.Contains(line, "<来源 ") {
			current = ""
			if idx := strings.Index(line, "选项="); idx >= 0 {
				current = strings.TrimSpace(line[idx+len("选项="):])
				if end := strings.IndexAny(current, " >"); end >= 0 {
					current = current[:end]
				}
			}
		}
		for _, id := range uniquePattern(line, `P[0-9]+_[SC][0-9]+`, 4) {
			if current != "" {
				byOption[current] = append(byOption[current], id)
			}
		}
	}
	if len(byOption["A卡"]) < 2 || len(byOption["N卡"]) < 2 {
		return `{}`
	}
	a, n := byOption["A卡"], byOption["N卡"]
	points := []map[string]any{
		{"id": "p1", "option": "A卡", "title": "驱动和光追更折腾", "detail": "A 卡更新驱动黑屏，光追也不稳 [1]。", "evidence_ids": []string{a[0]}, "support_reason": "原句直接描述了驱动翻车。", "user_match": "hit", "match_reason": "你主要玩光追 3A"},
		{"id": "p2", "option": "A卡", "title": "FSR 画质取舍", "detail": "开 FSR 后画质发糊，最后还是换卡 [2]。", "evidence_ids": []string{a[1]}, "support_reason": "原句描述了 FSR 画质代价。", "user_match": "uncertain", "match_reason": "你还没有确认能否接受 FSR"},
		{"id": "p3", "option": "N卡", "title": "同价位显存更小", "detail": "N 卡同价位只有 8G 显存，新游戏容易爆 [3]。", "evidence_ids": []string{n[0]}, "support_reason": "原句直接描述显存不足。", "user_match": "hit", "match_reason": "你主要玩光追 3A"},
		{"id": "p4", "option": "N卡", "title": "12VHPWR 供电风险", "detail": "供电接口没插紧会烧，售后扯皮 [4]。", "evidence_ids": []string{n[1]}, "support_reason": "原句描述了供电接口翻车。", "user_match": "avoided", "match_reason": "你确认电源 850W 够用"},
	}
	costs := make([]map[string]any, 0, 6)
	for _, option := range []string{"A卡", "N卡"} {
		optionIDs := a
		if option == "N卡" {
			optionIDs = n
		}
		for index, kind := range []string{"money", "time", "effort"} {
			costs = append(costs, map[string]any{
				"id": "c-" + option + "-" + kind, "option": option, "kind": kind,
				"value": "这笔代价需自行核实", "evidence_ids": []string{optionIDs[index%len(optionIDs)]},
				"support_reason": "原句提到持续成本。", "user_match": "uncertain", "match_reason": "还没有确认这项",
			})
		}
	}
	data, _ := json.Marshal(map[string]any{"points": points, "costs": costs, "summary": "两边各有各的后悔。"})
	return string(data)
}

func v04VerifierJSON(user string) string {
	ids := uniquePattern(user, `id="([^"]+)"`, 30)
	checks := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		checks = append(checks, map[string]any{"id": id, "status": "SUPPORTED", "reason": "原句支撑结论。", "narrowed": ""})
	}
	data, _ := json.Marshal(map[string]any{"checks": checks, "gap_queries": []string{}})
	return string(data)
}

func TestSearchCompareEndToEnd(t *testing.T) {
	zhihuFake, _, svc := v04SimZhihu(t, v04CompareItems())
	emit, captured := captureEvents()
	result, err := svc.Search(context.Background(), testDecision("我现在想买一块显卡打游戏，我买A卡还是N卡"), v04Answers(), "", emit)
	if err != nil {
		t.Fatalf("Search compare: %v", err)
	}
	if result.Mode != "compare" || len(result.Options) != 2 {
		t.Fatalf("mode/options = %s/%v, want compare with 2 options", result.Mode, result.Options)
	}
	if len(result.OptionRegrets) != 2 {
		t.Fatalf("option regrets = %d, want 2", len(result.OptionRegrets))
	}
	for _, option := range result.OptionRegrets {
		if len(option.RegretPoints) < 2 {
			for _, card := range result.Evidence {
				t.Logf("card %d option=%q id=%s title=%s", card.N, card.Option, card.EvidenceID, card.Title)
			}
			t.Logf("options=%+v points=%+v", result.Options, result.RegretPoints)
			t.Errorf("option %s has %d points, want >=2", option.Option.Label, len(option.RegretPoints))
		}
	}
	if len(result.Evidence) < 4 || len(result.Evidence) > 8 {
		t.Fatalf("evidence = %d, want 4..8", len(result.Evidence))
	}
	cardNs := map[int]bool{}
	cardIDs := map[string]bool{}
	for _, card := range result.Evidence {
		cardNs[card.N] = true
		cardIDs[card.EvidenceID] = true
		if strings.Contains(card.Title, "矿卡") || strings.Contains(card.Quote, "矿卡") {
			t.Fatalf("noise card leaked: %s / %s", card.Title, card.Quote)
		}
	}
	for _, point := range result.RegretPoints {
		for _, n := range point.Citations {
			if !cardNs[n] {
				t.Errorf("point %s cites missing card [%d]", point.ID, n)
			}
		}
		for _, id := range point.EvidenceIDs {
			if !cardIDs[id] {
				t.Errorf("point %s retains orphan evidence id %s", point.ID, id)
			}
		}
		if point.UserMatch == "" || point.SupportReason == "" || point.MatchReason == "" {
			t.Errorf("point %s missing companion fields: %+v", point.ID, point)
		}
	}
	if result.Verification.Supported == 0 {
		t.Errorf("verification stats not populated: %+v", result.Verification)
	}
	if eventIndex(captured, "plan") < 0 || eventIndex(captured, "summary") < 0 {
		t.Errorf("missing v0.4 plan/summary events: %v", captured.names)
	}
	for _, stage := range captured.stages {
		if stage.Stage == "global" && stage.Status == "done" && strings.Contains(stage.Detail, "GitHub") {
			t.Errorf("compare mode did not call GitHub but stage claims it did: %q", stage.Detail)
		}
	}
	if !strings.Contains(strings.Join(planQueriesFromRecords(zhihuFake.recordsSnapshot()), " "), "AMD Radeon") {
		t.Errorf("compare queries do not contain expanded AMD option: %v", planQueriesFromRecords(zhihuFake.recordsSnapshot()))
	}
	if !strings.Contains(strings.Join(planQueriesFromRecords(zhihuFake.recordsSnapshot()), " "), "NVIDIA") {
		t.Errorf("compare queries do not contain expanded NVIDIA option")
	}
}

func TestSearchBuyEndToEnd(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	llm := newFakeLLM(t, func(system, user string) string {
		switch {
		case strings.Contains(system, "检索规划器"):
			return `{"decision_mode":"buy_or_not","core_entity":"扫地机器人","queries":["扫地机器人 基站 清洗 后悔","扫地机器人 养猫 缠毛 劝退","扫地机器人 吃灰 真实体验"],"global_query":"扫地机器人 后悔 吐槽 避雷 真实体验","exclude_noise":["测评","广告"],"clarify_focus":["谁清理基站","能否接上下水"]}`
		case strings.Contains(system, "证据生成器"):
			return `{"points":[{"id":"p1","option":"","title":"基站清洗比想象中脏","detail":"基站底槽积垢要蹲着刷 [1]。","evidence_ids":["P1_C1"],"support_reason":"原句描述了基站清洗。","user_match":"hit","match_reason":"你租房只能用水箱"},{"id":"p2","option":"","title":"滚刷缠毛","detail":"长毛猫的毛会缠滚刷 [2]。","evidence_ids":["P2_S1"],"support_reason":"原句描述了缠毛。","user_match":"hit","match_reason":"你家有长毛猫"},{"id":"p3","option":"","title":"用几次就吃灰","detail":"新鲜劲过了就不想开机 [3]。","evidence_ids":["P3_S1"],"support_reason":"原句描述了闲置。","user_match":"uncertain","match_reason":"你还没确认使用频率"}],"costs":[{"id":"c1","option":"","kind":"money","value":"耗材一年约六百元","evidence_ids":["P1_C1"],"support_reason":"原句提到耗材支出。","user_match":"hit","match_reason":"你租房养猫"},{"id":"c2","option":"","kind":"time","value":"基站清洗要花时间","evidence_ids":["P2_S1"],"support_reason":"原句提到清洗耗时。","user_match":"hit","match_reason":"你家的猫毛多"},{"id":"c3","option":"","kind":"effort","value":"要自己剪滚刷","evidence_ids":["P3_S1"],"support_reason":"原句提到维护。","user_match":"uncertain","match_reason":"还没确认"}],"summary":"最可能后悔的是基站清洗和缠毛。"}`
		case strings.Contains(system, "语义核验器"):
			return v04VerifierJSON(user)
		default:
			return defaultLLMReply(system, user)
		}
	})
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	result, err := svc.Search(context.Background(), testDecision("预算4000，租房养猫，想买一台带基站的扫地机器人"), []model.ClarifyAnswer{{QuestionID: "q1", Chip: "家里有长毛猫"}, {QuestionID: "q2", Chip: "租房不能接上下水"}}, "", nil)
	if err != nil {
		t.Fatalf("Search buy: %v", err)
	}
	if result.Mode != "buy_or_not" || len(result.Options) != 0 {
		t.Fatalf("mode/options = %s/%v", result.Mode, result.Options)
	}
	if len(result.Evidence) != 3 || len(result.RegretPoints) != 3 {
		for _, card := range result.Evidence {
			t.Logf("card %d id=%s title=%s quote=%s", card.N, card.EvidenceID, card.Title, card.Quote)
		}
		for _, point := range result.RegretPoints {
			t.Logf("point %s ids=%v title=%s", point.ID, point.EvidenceIDs, point.Title)
		}
		t.Fatalf("evidence/points = %d/%d, want 3/3", len(result.Evidence), len(result.RegretPoints))
	}
	if result.RegretPoints[0].UserMatch != "hit" || result.RegretPoints[2].UserMatch != "uncertain" {
		t.Errorf("user_match lost: %+v", result.RegretPoints)
	}
	if result.ExitCost.MoneyEvidence == nil || len(result.ExitCost.MoneyEvidence.EvidenceIDs) == 0 {
		t.Errorf("money evidence companion missing: %+v", result.ExitCost)
	}
}

func TestAtomicPoolAndMinimumCoveringSetKeepsSameSourceSentenceCards(t *testing.T) {
	source := search.Candidate{
		ContentID: "one", Title: "一篇长文", URL: "https://example.test/one", SourceKind: "zhihu_argument", FromZhihu: true,
		Sentences: []search.SplitSentence{{ID: "S1", Text: "第一个具体后悔句，维修要自己掏钱。"}, {ID: "S2", Text: "第二个具体后悔句，清理也要时间。"}},
	}
	pool := search.BuildAtomicPool([]search.Candidate{source})
	if len(pool) != 2 || pool[0].ID != "P1_S1" || pool[1].ID != "P1_S2" {
		t.Fatalf("atomic pool ids = %+v", pool)
	}
	accepted := level1Result{
		Points: []generatedPoint{
			{ID: "p1", Title: "维修", Detail: "维修要自己掏钱 [1]。", EvidenceIDs: []string{"P1_S1"}, SupportReason: "原句", UserMatch: "hit", MatchReason: "你说过怕维修"},
			{ID: "p2", Title: "清理", Detail: "清理也占时间 [2]。", EvidenceIDs: []string{"P1_S2"}, SupportReason: "原句", UserMatch: "uncertain", MatchReason: "还没确认"},
		},
	}
	cards, points, _, _, _, _ := finalizeBuild(QueryPlan{Mode: "buy_or_not", CoreEntity: "扫地机器人"}, accepted, pool, model.DatasetStats{}, time.Now(), model.VerificationStats{})
	if len(cards) != 2 || len(points) != 2 {
		t.Fatalf("cards/points = %d/%d, want 2/2", len(cards), len(points))
	}
	if cards[0].URL != cards[1].URL {
		t.Fatal("same source should produce two cards sharing one URL")
	}
	if cards[0].Quote != "第一个具体后悔句，维修要自己掏钱。" || cards[1].Quote != "第二个具体后悔句，清理也要时间。" {
		t.Fatalf("quotes not exact: %q / %q", cards[0].Quote, cards[1].Quote)
	}
	for _, point := range points {
		if len(point.Citations) != 1 || len(point.EvidenceIDs) != 1 {
			t.Errorf("point not 1:1 mapped: %+v", point)
		}
	}
}

func TestLevel1RejectsMissingIDsAndSlop(t *testing.T) {
	pool := []search.AtomicSentence{{ID: "P1_S1", Text: "真实原句，维修要自己掏钱。", Source: search.Candidate{Title: "来源", URL: "https://example.test/1"}}}
	payload := generationPayload{Points: []generatedPoint{
		{ID: "p1", Title: "维修", Detail: "原句说维修要花钱 [1]。", EvidenceIDs: []string{"P9_S9"}, SupportReason: "x", UserMatch: "hit"},
		{ID: "p2", Title: "你真正在意的是", Detail: "先别纠结，写下来。", EvidenceIDs: []string{"P1_S1"}, SupportReason: "x", UserMatch: "hit"},
		{ID: "p3", Title: "有效结论", Detail: "原句说维修要花钱 [1]。", EvidenceIDs: []string{"P1_S1"}, SupportReason: "原句", UserMatch: "hit", MatchReason: "你说过怕维修"},
	}}
	out := level1Filter(payload, QueryPlan{Mode: "buy_or_not", CoreEntity: "扫地机器人"}, pool)
	if len(out.Points) != 1 || out.Points[0].ID != "p3" {
		t.Fatalf("level1 kept = %+v, want only p3", out.Points)
	}
	if out.Stats.Level1Rejected < 2 {
		t.Errorf("level1 rejected = %d, want >=2", out.Stats.Level1Rejected)
	}
}

func TestLevel1EnforcesSourceOptionConsistency(t *testing.T) {
	plan := v04TestComparePlan()
	pool := search.BuildAtomicPool([]search.Candidate{
		{ContentID: "a", Option: "A卡", Title: "A卡来源", URL: "https://example.test/a", SourceKind: "zhihu_argument", FromZhihu: true,
			Sentences: []search.SplitSentence{{ID: "S1", Text: "A卡更新驱动后黑屏，折腾了两天。"}}},
		{ContentID: "u", Title: "未标选项来源", URL: "https://example.test/u", SourceKind: "zhihu_argument", FromZhihu: true,
			Sentences: []search.SplitSentence{{ID: "S1", Text: "同价位显存只有8G，新游戏容易爆显存。"}}},
		{ContentID: "n", Option: "N卡", Title: "N卡来源", URL: "https://example.test/n", SourceKind: "zhihu_argument", FromZhihu: true,
			Sentences: []search.SplitSentence{{ID: "S1", Text: "N卡12VHPWR接口没插紧，烧了接口售后扯皮。"}}},
	})
	payload := generationPayload{Points: []generatedPoint{
		{ID: "p1", Option: "N卡", Title: "显存与供电", Detail: "原句提到显存不足和供电接口风险。", EvidenceIDs: []string{"P1_S1", "P2_S1", "P3_S1"}, SupportReason: "原句", UserMatch: "hit", MatchReason: "你怕显存小"},
		{ID: "p2", Option: "N卡", Title: "只有错误来源", Detail: "原句提到驱动黑屏和折腾。", EvidenceIDs: []string{"P1_S1"}, SupportReason: "原句", UserMatch: "hit", MatchReason: "你怕折腾"},
	}}
	out := level1Filter(payload, plan, pool)
	if len(out.Points) != 1 || out.Points[0].ID != "p1" {
		t.Fatalf("level1 points = %+v, want only p1 (p2 has only an A卡 source)", out.Points)
	}
	ids := out.Points[0].EvidenceIDs
	if len(ids) != 2 {
		t.Fatalf("evidence ids = %v, want source-consistent empty-option + N卡 ids", ids)
	}
	for _, id := range ids {
		if id == "P1_S1" {
			t.Errorf("A卡 source leaked into an N卡 claim: %v", ids)
		}
	}
}

func TestComputeGapsOnlyForMissingCompareCoverage(t *testing.T) {
	plan := QueryPlan{Mode: "compare", CoreEntity: "显卡", Options: []PlanOption{
		{Label: "A卡", Expanded: "AMD Radeon 显卡"}, {Label: "N卡", Expanded: "NVIDIA RTX 显卡"},
	}}
	accepted := level1Result{
		Points: []generatedPoint{
			{Option: "A卡", EvidenceIDs: []string{"P1_S1"}}, {Option: "A卡", EvidenceIDs: []string{"P1_S2"}},
			{Option: "N卡", EvidenceIDs: []string{"P2_S1"}},
		},
		Costs: []generatedCost{{Option: "A卡", Kind: "money", EvidenceIDs: []string{"P1_S1"}}},
	}
	gap := computeGaps(plan, accepted, []string{"NVIDIA RTX 显卡 真实后悔"})
	if len(gap.Queries) == 0 || len(gap.Queries) > 2 {
		t.Fatalf("gap queries = %v, want 1..2", gap.Queries)
	}
	if !strings.Contains(strings.Join(gap.Queries, " "), "NVIDIA") {
		t.Errorf("gap queries do not target the missing option: %v", gap.Queries)
	}
	if len(computeGaps(plan, level1Result{}, nil).Items) == 0 {
		t.Error("empty coverage must produce gap items")
	}
}

func v04TestComparePlan() QueryPlan {
	return QueryPlan{
		Mode:       "compare",
		CoreEntity: "显卡",
		Options: []PlanOption{
			{Label: "A卡", Expanded: "AMD Radeon 显卡", Queries: []string{"A卡 掉驱动 后悔", "A卡 光追 画质 劝退"}},
			{Label: "N卡", Expanded: "英伟达 NVIDIA RTX 显卡", Queries: []string{"N卡 650W电源 带不动 后悔", "N卡 同价位 显存小 光追掉帧 踩坑"}},
		},
	}
}

func v04TestCandidate(contentID, option, text string) search.Candidate {
	return search.Candidate{
		ContentID:  contentID,
		Option:     option,
		Title:      "真实使用记录 " + contentID,
		URL:        "https://example.test/" + contentID,
		SourceKind: "zhihu_argument",
		FromZhihu:  true,
		Sentences:  []search.SplitSentence{{ID: "S1", Text: text}},
	}
}

func TestFillMissingComparePointsAndVerifierOmission(t *testing.T) {
	plan := v04TestComparePlan()
	pool := search.BuildAtomicPool([]search.Candidate{
		{
			ContentID: "a", Option: "A卡", Title: "A卡掉驱动记录", URL: "https://example.test/a",
			SourceKind: "zhihu_argument", FromZhihu: true,
			Sentences: []search.SplitSentence{
				{ID: "S1", Text: "A卡更新驱动后黑屏，折腾了两天。"},
				{ID: "S2", Text: "A卡光追画质糊，最后还是换回N卡。"},
			},
		},
		{
			ContentID: "n", Option: "N卡", Title: "N卡显存与供电记录", URL: "https://example.test/n",
			SourceKind: "zhihu_argument", FromZhihu: true,
			Sentences: []search.SplitSentence{
				{ID: "S1", Text: "N卡同价位只有8G显存，新游戏容易爆显存。"},
				{ID: "S2", Text: "N卡12VHPWR接口没插紧，烧了接口售后扯皮。"},
			},
		},
	})
	accepted := level1Result{Points: []generatedPoint{
		{ID: "p1", Option: "A卡", Title: "驱动折腾", Detail: "A卡更新驱动后黑屏，折腾了两天。", EvidenceIDs: []string{"P1_S1"}, SupportReason: "原句", UserMatch: "hit", MatchReason: "你怕掉驱动"},
		{ID: "p2", Option: "A卡", Title: "光追画质", Detail: "A卡光追画质糊，最后还是换回N卡。", EvidenceIDs: []string{"P1_S2"}, SupportReason: "原句", UserMatch: "uncertain", MatchReason: "还没确认"},
	}}
	filled := fillMissingPoints(plan, pool, accepted)
	if got := countPointsForOption(filled.Points, "N卡"); got != 2 {
		t.Fatalf("N卡 fill points = %d, want 2: %+v", got, filled.Points)
	}
	for _, point := range filled.Points {
		if point.Option != "N卡" {
			continue
		}
		if !strings.Contains(strings.ToLower(point.ID), "fill") {
			t.Errorf("fill point id = %q, want deterministic fill id", point.ID)
		}
		if len(point.EvidenceIDs) != 1 || !strings.HasPrefix(point.EvidenceIDs[0], "P2_") {
			t.Errorf("fill point evidence = %v, want one N卡 pool id", point.EvidenceIDs)
		}
	}
	if again := fillMissingPoints(plan, pool, filled); len(again.Points) != len(filled.Points) {
		t.Fatalf("fill is not idempotent: %d -> %d", len(filled.Points), len(again.Points))
	}

	// A batch verifier that returns rows only for the original A卡 points must not
	// erase the deterministic fill points. This is the f877 failure mode.
	llm := newFakeLLM(t, func(system, user string) string {
		if strings.Contains(system, "语义核验器") {
			return `{"checks":[{"id":"p1","status":"SUPPORTED","reason":"原句支撑结论。","narrowed":""},{"id":"p2","status":"SUPPORTED","reason":"原句支撑结论。","narrowed":""}],"gap_queries":[]}`
		}
		return defaultLLMReply(system, user)
	})
	svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)
	verified, _, _, err := svc.verifyClaims(context.Background(), testDecision("显卡 A卡还是N卡"), nil, plan, filled, search.AtomicByID(pool), "")
	if err != nil {
		t.Fatalf("verifyClaims: %v", err)
	}
	if got := countPointsForOption(verified.Points, "N卡"); got != 2 {
		t.Fatalf("verifier row omission erased N卡 fill points: %d left: %+v", got, verified.Points)
	}
}

func TestComputeGapsTargetsMissingOptionBeforeVerifierQueries(t *testing.T) {
	plan := v04TestComparePlan()
	completeCosts := make([]generatedCost, 0, 6)
	for _, option := range []string{"A卡", "N卡"} {
		for _, kind := range []string{"money", "time", "effort"} {
			completeCosts = append(completeCosts, generatedCost{Option: option, Kind: kind, Value: "x", EvidenceIDs: []string{"P1_S1"}})
		}
	}
	missingN := level1Result{
		Points: []generatedPoint{
			{Option: "A卡", EvidenceIDs: []string{"P1_S1"}},
			{Option: "A卡", EvidenceIDs: []string{"P1_S2"}},
		},
		Costs: completeCosts,
	}
	gap := computeGaps(plan, missingN, []string{"A卡 掉驱动 换卡 经历", "A卡 排查 多久"})
	if len(gap.Queries) != 2 {
		t.Fatalf("gap queries = %v, want 2", gap.Queries)
	}
	for _, query := range gap.Queries {
		if !strings.Contains(query, "N卡") {
			t.Fatalf("gap query %q does not target the missing N卡 option: %v", query, gap.Queries)
		}
	}
	if !strings.Contains(strings.Join(gap.Items, " "), "N卡") {
		t.Fatalf("gap items do not mention N卡: %v", gap.Items)
	}

	// Both sides short: one slot each so a single option cannot eat both calls.
	bothShort := level1Result{
		Points: []generatedPoint{{Option: "A卡", EvidenceIDs: []string{"P1_S1"}}},
		Costs:  completeCosts,
	}
	gapBoth := computeGaps(plan, bothShort, []string{"verifier 建议"})
	if len(gapBoth.Queries) != 2 {
		t.Fatalf("both-short gap queries = %v", gapBoth.Queries)
	}
	joined := strings.Join(gapBoth.Queries, " | ")
	if !strings.Contains(joined, "A卡") || !strings.Contains(joined, "N卡") {
		t.Fatalf("both-short gap queries must cover both options: %v", gapBoth.Queries)
	}

	// 0-point N卡 plus A卡 cost gap: N卡 must still get its own query, with the
	// 0-point option first. Both options are deficient, so one slot each.
	costGapA := level1Result{
		Points: []generatedPoint{
			{Option: "A卡", EvidenceIDs: []string{"P1_S1"}},
			{Option: "A卡", EvidenceIDs: []string{"P1_S2"}},
		},
	}
	gapMixed := computeGaps(plan, costGapA, []string{"verifier 建议"})
	if len(gapMixed.Queries) != 2 {
		t.Fatalf("mixed gap queries = %v, want 2", gapMixed.Queries)
	}
	if !containsAny(gapMixed.Queries[0], []string{"N卡", "NVIDIA", "英伟达"}) {
		t.Fatalf("0-point N卡 must get the first gap slot: %v", gapMixed.Queries)
	}
	if !strings.Contains(gapMixed.Queries[1], "A卡") {
		t.Fatalf("A卡 cost gap lost its slot: %v", gapMixed.Queries)
	}
	if strings.Contains(strings.Join(gapMixed.Queries, " "), "verifier 建议") {
		t.Fatalf("verifier suggestion displaced a planned deficient-option query: %v", gapMixed.Queries)
	}
}

func TestGapSearchTargetsMissingOptionAndReportsActualQueries(t *testing.T) {
	// Only A卡 sources exist. The N卡 option can never be filled from this pool,
	// so the one gap round must actually search the N卡 planned queries.
	items := []map[string]any{
		fakeZhihuItem("a-1", "A卡 掉驱动 后悔 真实体验", "https://www.zhihu.com/question/1001/answer/1", 2026, 500, "A卡更新驱动后黑屏，折腾了两天。"),
		fakeZhihuItem("a-2", "A卡 FSR 光追 劝退", "https://www.zhihu.com/question/1002/answer/1", 2026, 420, "A卡光追性能弱，开FSR后画质糊。"),
	}
	zhihuFake, _, svc := v04SimZhihu(t, items)
	result, err := svc.Search(context.Background(), testDecision("我现在想买一块显卡打游戏，我买A卡还是N卡"), v04Answers(), "", nil)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if !result.Verification.GapSearchUsed {
		t.Fatalf("gap search not used: %+v", result.Verification)
	}
	if len(result.Verification.GapQueries) != 2 {
		t.Fatalf("gap queries = %v, want 2", result.Verification.GapQueries)
	}
	for index, query := range result.Verification.GapQueries {
		if index == 0 && !containsAny(query, []string{"N卡", "NVIDIA", "英伟达"}) {
			t.Fatalf("first gap query %q does not target the 0-point N卡 option: %v", query, result.Verification.GapQueries)
		}
		if index == 1 && !containsAny(query, []string{"A卡", "AMD", "Radeon"}) {
			t.Fatalf("second gap query %q does not cover the A卡 cost gap: %v", query, result.Verification.GapQueries)
		}
	}
	records := planQueriesFromRecords(zhihuFake.recordsSnapshot())
	used := records[len(records)-len(result.Verification.GapQueries):]
	for index := range used {
		if used[index] != result.Verification.GapQueries[index] {
			t.Fatalf("stats report %q but Zhihu actually searched %q", result.Verification.GapQueries, used)
		}
	}
}

func TestEvidenceIDsCappedAtTwoEverywhere(t *testing.T) {
	plan := QueryPlan{Mode: "buy_or_not", CoreEntity: "扫地机器人"}
	pool := search.BuildAtomicPool([]search.Candidate{
		{
			ContentID: "one", Title: "一篇长文", URL: "https://example.test/one", SourceKind: "zhihu_argument", FromZhihu: true,
			Sentences: []search.SplitSentence{
				{ID: "S1", Text: "第一个具体后悔句，维修要自己掏钱。"},
				{ID: "S2", Text: "第二个具体后悔句，清理也要时间。"},
				{ID: "S3", Text: "第三个具体后悔句，耗材也不便宜。"},
				{ID: "S4", Text: "第四个具体后悔句，转手折价一半。"},
			},
		},
	})
	payload := generationPayload{Points: []generatedPoint{{
		ID: "p1", Title: "维护成本", Detail: "原句提到维修、清理和耗材都要花钱。", EvidenceIDs: []string{"P1_S1", "P1_S2", "P1_S3", "P1_S4"},
		SupportReason: "原句", UserMatch: "hit", MatchReason: "你说过怕维护",
	}}}
	level1 := level1Filter(payload, plan, pool)
	if len(level1.Points) != 1 || len(level1.Points[0].EvidenceIDs) != 2 {
		t.Fatalf("level1 evidence ids = %+v, want capped at 2", level1.Points)
	}
	raw := level1Result{Points: []generatedPoint{{
		ID: "p1", Title: "维护成本", Detail: "原句提到维修、清理和耗材都要花钱。", EvidenceIDs: []string{"P1_S1", "P1_S2", "P1_S3", "P1_S4"},
		SupportReason: "原句", UserMatch: "hit", MatchReason: "你说过怕维护",
	}}}
	cards, points, _, _, _, _ := finalizeBuild(plan, raw, pool, model.DatasetStats{}, time.Now(), model.VerificationStats{})
	if len(cards) != 2 || len(points) != 1 || len(points[0].EvidenceIDs) > 2 || len(points[0].Citations) > 2 {
		t.Fatalf("finalize cards/points = %d/%d ids=%v citations=%v, want 2/1 with <=2", len(cards), len(points), points[0].EvidenceIDs, points[0].Citations)
	}
}

func TestSearchCacheKeySeparatesPlanQueries(t *testing.T) {
	first := v04TestComparePlan()
	second := v04TestComparePlan()
	second.Options[1].Queries[0] = "N卡 显存 爆显存 后悔"
	keyA := searchCacheKeyV04("显卡 A卡还是N卡", v04Answers(), first)
	keyB := searchCacheKeyV04("显卡 A卡还是N卡", v04Answers(), second)
	if keyA == keyB {
		t.Fatal("cache key must change when the planned queries change")
	}
	if !strings.Contains(keyA, "engine:search:v9:") {
		t.Fatalf("cache key version not bumped: %q", keyA)
	}
}

func TestFinalizeBuildHasNoOrphanCards(t *testing.T) {
	plan := v04TestComparePlan()
	candidates := make([]search.Candidate, 0, 7)
	points := make([]generatedPoint, 0, 7)
	for index := 0; index < 7; index++ {
		option := "A卡"
		if index%2 == 1 {
			option = "N卡"
		}
		contentID := "s" + string(rune('0'+index))
		candidates = append(candidates, v04TestCandidate(contentID, option, "买回来三个月就闲置了，清理一次要半小时。"+contentID))
		points = append(points, generatedPoint{
			ID: "p" + string(rune('1'+index)), Option: option,
			Title: "闲置与清理", Detail: "原句提到闲置和清理都要花时间。", EvidenceIDs: []string{"P" + string(rune('1'+index)) + "_S1"},
			SupportReason: "原句", UserMatch: "uncertain", MatchReason: "还没确认",
		})
	}
	pool := search.BuildAtomicPool(candidates)
	cards, finalPoints, _, optionRegrets, _, buildStats := finalizeBuild(plan, level1Result{Points: points}, pool, model.DatasetStats{}, time.Now(), model.VerificationStats{})
	if buildStats.DroppedPoints == 0 {
		t.Errorf("dropped points not reported when >6 compare points are truncated")
	}
	if len(finalPoints) > 6 || len(cards) > 8 {
		t.Fatalf("points/cards = %d/%d, want <=6/<=8", len(finalPoints), len(cards))
	}
	cardNs := map[int]bool{}
	for _, card := range cards {
		cardNs[card.N] = true
	}
	cited := map[int]bool{}
	for _, point := range finalPoints {
		for _, n := range point.Citations {
			if !cardNs[n] {
				t.Errorf("orphan citation [%d] on point %q", n, point.Title)
			}
			cited[n] = true
		}
	}
	for _, option := range optionRegrets {
		if len(option.RegretPoints) < 2 {
			t.Errorf("option %s has %d points after card budgeting, want >=2", option.Option.Label, len(option.RegretPoints))
		}
		for _, n := range option.CardNs {
			if !cardNs[n] {
				t.Errorf("option %s lists missing card %d", option.Option.Label, n)
			}
		}
	}
	for _, card := range cards {
		if !cited[card.N] {
			t.Errorf("orphan card %d (id=%s) is not cited by any point", card.N, card.EvidenceID)
		}
	}
}

func TestGenerationPayloadNormalizesRealModelSchema(t *testing.T) {
	raw := `{
		"regret_points":[{"id":"p1","option":"A卡（AMD Radeon 显卡）","title":"驱动折腾","detail":"A卡更新驱动后黑屏，折腾了两天。","evidence_ids":["P1_S1"],"support_reason":"原句描述了驱动翻车。","user_match":"hit","match_reason":"你怕掉驱动"}],
		"costs":[{"option":"A卡（AMD Radeon 显卡）","money":"暂未查到公开实例，需自行核实","time":"暂未查到公开实例，需自行核实","effort":"暂未查到公开实例，需自行核实"}]
	}`
	var payload generationPayload
	if err := decodeJSONObject(raw, &payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if len(payload.Points) != 1 || len(payload.Costs) != 3 {
		t.Fatalf("points/costs = %d/%d, want 1/3 grouped-cost rows: %+v", len(payload.Points), len(payload.Costs), payload.Costs)
	}
	for _, cost := range payload.Costs {
		if cost.Option != "A卡（AMD Radeon 显卡）" || (cost.Kind != "money" && cost.Kind != "time" && cost.Kind != "effort") {
			t.Fatalf("grouped cost not normalized into a flat row: %+v", cost)
		}
	}
	plan := v04TestComparePlan()
	pool := search.BuildAtomicPool([]search.Candidate{{
		ContentID: "a", Option: "A卡", Title: "A卡掉驱动记录", URL: "https://example.test/a",
		SourceKind: "zhihu_argument", FromZhihu: true,
		Sentences: []search.SplitSentence{{ID: "S1", Text: "A卡更新驱动后黑屏，折腾了两天。"}},
	}})
	level1 := level1Filter(payload, plan, pool)
	if len(level1.Points) != 1 || level1.Points[0].Option != "A卡" {
		t.Fatalf("expanded option label not normalized: %+v", level1.Points)
	}
	if len(level1.Costs) != 3 {
		t.Fatalf("honest grouped costs = %d, want 3: %+v", len(level1.Costs), level1.Costs)
	}
	for _, cost := range level1.Costs {
		if cost.Option != "A卡" {
			t.Errorf("cost option = %q, want A卡", cost.Option)
		}
	}
}

func TestVerifierCaveatDowngradesOverclaimToExactQuote(t *testing.T) {
	plan := v04TestComparePlan()
	overclaim := "同价位显存更小，开高画质和光追时先撞显存墙"
	pool := search.BuildAtomicPool([]search.Candidate{{
		ContentID: "n", Option: "N卡", Title: "N卡显存记录", URL: "https://example.test/n",
		SourceKind: "zhihu_argument", FromZhihu: true,
		Sentences: []search.SplitSentence{
			{ID: "S1", Text: "需要注意：7650GRE、9060XT、5060、5060Ti等显卡的显存位宽是128bit，主玩3A的话，不建议搭配4K显示器。"},
			{ID: "S2", Text: "N卡价格普遍很贵，追求性价比可以看更便宜的型号。"},
		},
	}})
	level1 := level1Result{Points: []generatedPoint{
		{ID: "p1", Option: "N卡", Title: overclaim, Detail: "N卡同价位显存小，开高画质和光追会先撞显存墙。", EvidenceIDs: []string{"P1_S1"}, SupportReason: "原句", UserMatch: "hit", MatchReason: "你怕显存小"},
		{ID: "p2", Option: "N卡", Title: "同性能要多掏钱", Detail: "同性能A卡更便宜，为光追DLSS要多付一笔。", EvidenceIDs: []string{"P1_S2"}, SupportReason: "原句", UserMatch: "uncertain", MatchReason: "没回答预算"},
	}}
	llm := newFakeLLM(t, func(system, user string) string {
		if strings.Contains(system, "语义核验器") {
			return `{"checks":[
				{"id":"p1","status":"SUPPORTED","reason":"原句只列了128bit位宽并建议主玩3A不搭4K，未提“开高画质和光追先撞显存墙”。","narrowed":""},
				{"id":"p2","status":"SUPPORTED","reason":"原句只说N卡价格贵，未直接断言同性能A卡更便宜。","narrowed":"N卡价格普遍偏贵。"}
			],"gap_queries":[]}`
		}
		return defaultLLMReply(system, user)
	})
	svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)
	verified, _, _, err := svc.verifyClaims(context.Background(), testDecision("显卡 A卡还是N卡"), nil, plan, level1, search.AtomicByID(pool), "")
	if err != nil {
		t.Fatalf("verifyClaims: %v", err)
	}
	if verified.Stats.Supported != 0 || verified.Stats.Partial != 2 {
		t.Fatalf("stats supported/partial = %d/%d, want 0/2: %+v", verified.Stats.Supported, verified.Stats.Partial, verified.Stats)
	}
	byID := map[string]generatedPoint{}
	for _, point := range verified.Points {
		byID[point.ID] = point
	}
	first, ok := byID["p1"]
	if !ok {
		t.Fatalf("narrowed p1 dropped: %+v", verified.Points)
	}
	if first.Detail != "需要注意：7650GRE、9060XT、5060、5060Ti等显卡的显存位宽是128bit，主玩3A的话，不建议搭配4K显示器。" {
		t.Errorf("p1 detail = %q, want the exact source quote", first.Detail)
	}
	if strings.Contains(first.Title, "显存墙") || strings.Contains(first.Detail, "显存墙") {
		t.Errorf("p1 still overclaims: title=%q detail=%q", first.Title, first.Detail)
	}
	second, ok := byID["p2"]
	if !ok || second.Detail != "N卡价格普遍偏贵。" {
		t.Fatalf("p2 narrowed detail = %+v, want verifier narrowed text", second)
	}
}

func TestBackfillCostsLinksAcceptedPointEvidence(t *testing.T) {
	plan := v04TestComparePlan()
	pool := search.BuildAtomicPool([]search.Candidate{
		{ContentID: "a", Option: "A卡", Title: "A卡成本记录", URL: "https://example.test/a", SourceKind: "zhihu_argument", FromZhihu: true,
			Sentences: []search.SplitSentence{
				{ID: "S1", Text: "A卡用了半年，二手折价一半，维修还花了钱。"},
				{ID: "S2", Text: "折腾了两天，每天都要排查驱动，时间成本不低。"},
			}},
		{ContentID: "n", Option: "N卡", Title: "N卡价格记录", URL: "https://example.test/n", SourceKind: "zhihu_argument", FromZhihu: true,
			Sentences: []search.SplitSentence{{ID: "S1", Text: "N卡价格普遍很贵，同价位显存还更小。"}}},
	})
	accepted := level1Result{Points: []generatedPoint{
		{ID: "p1", Option: "A卡", Title: "折价与维修", Detail: "原句提到折价和维修。", EvidenceIDs: []string{"P1_S1"}, SupportReason: "原句", UserMatch: "hit", MatchReason: "你怕超支"},
		{ID: "p2", Option: "A卡", Title: "排查时间", Detail: "原句提到每天排查。", EvidenceIDs: []string{"P1_S2"}, SupportReason: "原句", UserMatch: "hit", MatchReason: "你怕折腾"},
		{ID: "p3", Option: "N卡", Title: "价格更贵", Detail: "原句提到价格贵。", EvidenceIDs: []string{"P2_S1"}, SupportReason: "原句", UserMatch: "uncertain", MatchReason: "没回答预算"},
	}}
	filled := backfillCosts(plan, accepted, search.AtomicByID(pool))
	for _, kind := range []string{"money", "time", "effort"} {
		if !hasCostBucket(filled.Costs, "A卡", kind) {
			t.Errorf("A卡 %s cost not backfilled: %+v", kind, filled.Costs)
		}
	}
	if !hasCostBucket(filled.Costs, "N卡", "money") {
		t.Errorf("N卡 money cost not backfilled: %+v", filled.Costs)
	}
	if hasCostBucket(filled.Costs, "N卡", "time") || hasCostBucket(filled.Costs, "N卡", "effort") {
		t.Errorf("N卡 time/effort has no marker and must stay unsourced: %+v", filled.Costs)
	}
	for _, cost := range filled.Costs {
		if len(cost.EvidenceIDs) == 0 {
			continue
		}
		if !strings.Contains(cost.Value, "有用户提到") || !strings.Contains(cost.Value, "需自行核实") {
			t.Errorf("backfilled value not conservative: %q", cost.Value)
		}
		if cost.SupportReason == "" || cost.MatchReason == "" || cost.UserMatch == "" {
			t.Errorf("backfilled cost missing companion fields: %+v", cost)
		}
	}
	_, _, _, optionRegrets, _, _ := finalizeBuild(plan, filled, pool, model.DatasetStats{}, time.Now(), model.VerificationStats{})
	for _, option := range optionRegrets {
		cost := option.RegretCost
		for name, value := range map[string]string{"money": cost.Money, "time": cost.Time, "effort": cost.Effort} {
			link := map[string]*model.CostEvidence{"money": cost.MoneyEvidence, "time": cost.TimeEvidence, "effort": cost.EffortEvidence}[name]
			if value == "暂未查到公开实例，需自行核实" {
				continue
			}
			if link == nil || len(link.EvidenceIDs) == 0 {
				t.Errorf("%s %s value %q has no evidence link", option.Option.Label, name, value)
			}
		}
	}
}

func TestFinalizeBuildDropsEvidenceIDsMissingFromPool(t *testing.T) {
	plan := QueryPlan{Mode: "buy_or_not", CoreEntity: "扫地机器人"}
	pool := search.BuildAtomicPool([]search.Candidate{{
		ContentID: "one", Title: "一篇长文", URL: "https://example.test/one", SourceKind: "zhihu_argument", FromZhihu: true,
		Sentences: []search.SplitSentence{
			{ID: "S1", Text: "第一个具体后悔句，维修要自己掏钱。"},
			{ID: "S2", Text: "第二个具体后悔句，清理也要时间。"},
		},
	}})
	raw := level1Result{Points: []generatedPoint{
		{
			// One valid ID plus a stale/gap ID that never made it into the pool:
			// the final point must keep only the card-backed ID, not an orphan.
			ID: "p1", Title: "维护成本", Detail: "原句提到维修要自己掏钱，还有清理时间。",
			EvidenceIDs:   []string{"P1_S1", "G1_P5_S1"},
			SupportReason: "原句提到维修和清理。", UserMatch: "hit", MatchReason: "你怕维护",
		},
		{
			ID: "p2", Title: "不存在的依据", Detail: "这一段引用的句子完全不在池子里。",
			EvidenceIDs:   []string{"G1_P1_S6"},
			SupportReason: "原句", UserMatch: "uncertain", MatchReason: "占位",
		},
	}}
	cards, points, _, _, _, stats := finalizeBuild(plan, raw, pool, model.DatasetStats{}, time.Now(), model.VerificationStats{})
	if len(cards) != 1 || len(points) != 1 {
		t.Fatalf("cards/points = %d/%d, want 1/1 and no orphan: cards=%+v points=%+v", len(cards), len(points), cards, points)
	}
	if got := points[0].EvidenceIDs; len(got) != 1 || got[0] != "P1_S1" {
		t.Errorf("point evidence ids = %v, want [P1_S1]", got)
	}
	if got := points[0].Citations; len(got) != 1 || got[0] != 1 {
		t.Errorf("point citations = %v, want [1]", got)
	}
	if stats.DroppedPoints != 1 {
		t.Errorf("dropped points = %d, want 1 for the fully orphaned point", stats.DroppedPoints)
	}
}

func TestEmitGapAppendRefreshesFullLists(t *testing.T) {
	first := model.SearchResult{
		Evidence: []model.EvidenceCard{
			{N: 1, EvidenceID: "P1_S1", Title: "旧卡片"},
			{N: 2, EvidenceID: "P1_S2", Title: "会被重排的卡片"},
		},
		RegretPoints: []model.RegretPoint{
			{ID: "p1", Title: "第一轮结论"},
			{ID: "p2", Title: "第一轮会被收窄的结论"},
		},
	}
	final := model.SearchResult{
		Evidence: []model.EvidenceCard{
			{N: 1, EvidenceID: "P1_S1", Title: "旧卡片"},
			{N: 2, EvidenceID: "G1_P5_S1", Title: "补搜卡片"},
			{N: 3, EvidenceID: "P1_S2", Title: "被重排到第 3 位的卡片"},
		},
		RegretPoints: []model.RegretPoint{
			{ID: "p1", Title: "第一轮结论"},
			{ID: "p2", Title: "收窄后的结论"},
			{ID: "gp1", Title: "补搜结论", Citations: []int{2}},
		},
	}
	events := map[string]any{}
	emitGapAppend(func(event string, data any) { events[event] = data }, first, final)

	evidence, ok := events["evidence_append"].(evidenceAppendEvent)
	if !ok || !evidence.Replace {
		t.Fatalf("evidence_append = %#v, want a full replace refresh", events["evidence_append"])
	}
	if len(evidence.Cards) != len(final.Evidence) {
		t.Fatalf("evidence_append cards = %d, want full %d-card list", len(evidence.Cards), len(final.Evidence))
	}
	regret, ok := events["regret_append"].(regretAppendEvent)
	if !ok || !regret.Replace {
		t.Fatalf("regret_append = %#v, want a full replace refresh", events["regret_append"])
	}
	if len(regret.Points) != len(final.RegretPoints) {
		t.Fatalf("regret_append points = %d, want full %d-point list", len(regret.Points), len(final.RegretPoints))
	}
}

func TestFinalizeBuildCapsCompareOptionAtThree(t *testing.T) {
	plan := v04TestComparePlan()
	candidates := []search.Candidate{
		v04TestCandidate("a1", "A卡", "A卡第一条后悔句，驱动折腾两天。"),
		v04TestCandidate("a2", "A卡", "A卡第二条后悔句，光追画质差一截。"),
		v04TestCandidate("a3", "A卡", "A卡第三条后悔句，二手折价厉害。"),
		v04TestCandidate("a4", "A卡", "A卡第四条后悔句，风扇噪音偏大。"),
		v04TestCandidate("n1", "N卡", "N卡第一条后悔句，同价位显存更小。"),
		v04TestCandidate("n2", "N卡", "N卡第二条后悔句，电源接口要换。"),
	}
	points := []generatedPoint{
		{ID: "a1", Option: "A卡", Title: "驱动折腾", Detail: "A卡驱动要折腾两天。", EvidenceIDs: []string{"P1_S1"}, SupportReason: "原句", UserMatch: "hit", MatchReason: "你怕折腾"},
		{ID: "a2", Option: "A卡", Title: "光追差", Detail: "A卡光追画质差一截。", EvidenceIDs: []string{"P2_S1"}, SupportReason: "原句", UserMatch: "hit", MatchReason: "你开光追"},
		{ID: "a3", Option: "A卡", Title: "折价", Detail: "A卡二手折价厉害。", EvidenceIDs: []string{"P3_S1"}, SupportReason: "原句", UserMatch: "uncertain", MatchReason: "可能换卡"},
		{ID: "a4", Option: "A卡", Title: "噪音", Detail: "A卡风扇噪音偏大。", EvidenceIDs: []string{"P4_S1"}, SupportReason: "原句", UserMatch: "uncertain", MatchReason: "可能在意"},
		{ID: "n1", Option: "N卡", Title: "显存小", Detail: "N卡同价位显存更小。", EvidenceIDs: []string{"P5_S1"}, SupportReason: "原句", UserMatch: "hit", MatchReason: "你怕爆显存"},
		{ID: "n2", Option: "N卡", Title: "接口", Detail: "N卡电源接口要换。", EvidenceIDs: []string{"P6_S1"}, SupportReason: "原句", UserMatch: "hit", MatchReason: "你电源旧"},
	}
	pool := search.BuildAtomicPool(candidates)
	_, finalPoints, _, _, _, stats := finalizeBuild(plan, level1Result{Points: points}, pool, model.DatasetStats{}, time.Now(), model.VerificationStats{})
	counts := map[string]int{}
	for _, point := range finalPoints {
		counts[point.Option]++
	}
	if counts["A卡"] != 3 || counts["N卡"] != 2 || len(finalPoints) != 5 {
		t.Fatalf("per-option points = %+v (total %d), want A卡=3 N卡=2 total=5", counts, len(finalPoints))
	}
	if stats.DroppedPoints != 1 {
		t.Fatalf("dropped points = %d, want 1 (the fourth A卡 point)", stats.DroppedPoints)
	}
}

func planQueriesFromRecords(records []zhihuRecord) []string {
	out := make([]string, 0, len(records))
	for _, record := range records {
		if strings.Contains(record.Path, "zhihu_search") {
			out = append(out, record.Query)
		}
	}
	return out
}

func assertNoOrphan(t *testing.T, result model.SearchResult) {
	t.Helper()
	cards := map[int]bool{}
	for _, card := range result.Evidence {
		cards[card.N] = true
	}
	for _, point := range result.RegretPoints {
		for _, n := range point.Citations {
			if !cards[n] {
				t.Errorf("orphan citation [%d] on point %q", n, point.Title)
			}
		}
	}
}

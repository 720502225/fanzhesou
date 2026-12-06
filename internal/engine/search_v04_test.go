package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"fanzhesou/internal/model"
	"fanzhesou/internal/search"
	"fanzhesou/internal/trace"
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

// staleNCardRepairGenerationJSON is the first-pass generator fixture for the
// repair test: it answers with an A卡 point but writes an explicitly stale top
// and N卡 option summary ("候选句没有直接给出N卡…") before repair. Repair must
// clear both instead of keeping copy that contradicts the new N卡 card.
func staleNCardRepairGenerationJSON(user string) string {
	ids := uniquePattern(user, `P[0-9]+_[SC][0-9]+`, 1)
	points := make([]map[string]any, 0, 1)
	if len(ids) > 0 {
		points = append(points, map[string]any{
			"id": "p1", "option": "A卡", "title": "驱动代价",
			"detail":         "原句提到A卡更新驱动后黑屏，折腾了两天。",
			"evidence_ids":   []string{ids[0]},
			"support_reason": "原句直接描述了A卡的驱动代价。",
			"user_match":     "hit", "match_reason": "你主要玩光追3A",
		})
	}
	const stale = "候选句没有直接给出N卡的使用经历，暂时无法判断N卡。"
	data, _ := json.Marshal(map[string]any{
		"points":           points,
		"summary":          "A卡的驱动代价能确认；" + stale,
		"option_summaries": map[string]string{"A卡": "A卡的驱动和光追代价需要核对。", "N卡": stale},
	})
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
			return buyGenerationJSON(user)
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
}

// buyGenerationJSON is the buy-mode fake generator reply. It cites the first
// sentence of the first three distinct sources the engine actually put in the
// prompt instead of hardcoding P-numbers: candidate ordering (native Answer,
// then Article/专栏, then rescued comment) is owned by internal/search, so a
// rescued comment can move from P1 to P8 without changing the end-to-end
// contract this test pins (three grounded cards and points).
func buyGenerationJSON(user string) string {
	ids := make([]string, 0, 3)
	seen := map[string]bool{}
	for _, id := range uniquePattern(user, `P[0-9]+_[SC][0-9]+`, 24) {
		source := id
		if index := strings.Index(id, "_"); index > 0 {
			source = id[:index]
		}
		if seen[source] {
			continue
		}
		seen[source] = true
		ids = append(ids, id)
		if len(ids) == 3 {
			break
		}
	}
	if len(ids) < 3 {
		return `{}`
	}
	points := []map[string]any{
		{"id": "p1", "option": "", "title": "基站清洗比想象中脏", "detail": "基站底槽积垢要蹲着刷，水箱也不能一直不洗。", "evidence_ids": []string{ids[0]}, "support_reason": "原句描述了基站清洗。", "user_match": "hit", "match_reason": "你租房只能用水箱"},
		{"id": "p2", "option": "", "title": "滚刷缠毛", "detail": "长毛猫的毛会缠在滚刷上，剪一次要花不少时间。", "evidence_ids": []string{ids[1]}, "support_reason": "原句描述了缠毛。", "user_match": "hit", "match_reason": "你家有长毛猫"},
		{"id": "p3", "option": "", "title": "用几次就吃灰", "detail": "新鲜劲过了就不想开机，最后放在角落吃灰。", "evidence_ids": []string{ids[2]}, "support_reason": "原句描述了闲置。", "user_match": "uncertain", "match_reason": "你还没确认使用频率"},
	}
	data, _ := json.Marshal(map[string]any{"points": points, "summary": "最可能后悔的是基站清洗和缠毛。"})
	return string(data)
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
	cards, points, _, _, _ := finalizeBuild(QueryPlan{Mode: "buy_or_not", CoreEntity: "扫地机器人"}, accepted, pool, time.Now(), model.VerificationStats{})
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

func TestComputeGapsTargetsMissingOptionBeforeVerifierQueries(t *testing.T) {
	plan := v04TestComparePlan()
	missingN := level1Result{
		Points: []generatedPoint{
			{Option: "A卡", EvidenceIDs: []string{"P1_S1"}},
			{Option: "A卡", EvidenceIDs: []string{"P1_S2"}},
		},
	}
	gap := computeGaps(plan, missingN, []string{"A卡 掉驱动 换卡 经历", "A卡 排查 多久"})
	if len(gap.Queries) == 0 || len(gap.Queries) > 2 {
		t.Fatalf("gap queries = %v, want 1..2 for the only deficient option", gap.Queries)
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
	}
	gapBoth := computeGaps(plan, bothShort, []string{"verifier 建议"})
	if len(gapBoth.Queries) != 2 {
		t.Fatalf("both-short gap queries = %v", gapBoth.Queries)
	}
	joined := strings.Join(gapBoth.Queries, " | ")
	if !strings.Contains(joined, "A卡") || !strings.Contains(joined, "N卡") {
		t.Fatalf("both-short gap queries must cover both options: %v", gapBoth.Queries)
	}
}

// TestOptionForQueryUsesSubjectNotLaterMention pins the 21:12 gap attribution
// bug: "英伟达 NVIDIA RTX 显卡 … 换回 A卡" was assigned to A卡 because "A卡"
// appeared at the end, which re-labeled the whole N卡 gap pool.
func TestOptionForQueryUsesSubjectNotLaterMention(t *testing.T) {
	plan := v04TestComparePlan()
	cases := map[string]string{
		"英伟达 NVIDIA RTX 显卡 显存不够 换回 A卡": "N卡",
		"AMD Radeon 显卡 掉驱动 换回 N卡":      "A卡",
		"N卡 烧接口 售后 扯皮 后悔":              "N卡",
		"A卡 光追 画质 后悔":                  "A卡",
		"显卡 后悔 吐槽":                     "",
	}
	for query, want := range cases {
		if got := optionForQuery(plan, query); got != want {
			t.Errorf("optionForQuery(%q) = %q, want %q", query, got, want)
		}
	}
}

// TestCompareRepairRejudgesExistingPoolBeforeSearch proves the deterministic
// fallback order: when the first gate only kept one side but the raw pool already
// contains a real, self-contained hard-flaw sentence for the missing side, the
// focused second gate re-judges that exact pool sentence. No extra Zhihu call is
// spent, the card is a real pool sentence, and the trace records the missing
// side plus post-repair coverage.
func TestCompareRepairRejudgesExistingPoolBeforeSearch(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	zhihuFake.setCustom([]map[string]any{
		fakeZhihuItem("a-1", "A卡 掉驱动 后悔 真实体验", "https://www.zhihu.com/question/1001/answer/1", 2026, 500, "A卡更新驱动后黑屏，折腾了两天。"),
		fakeZhihuItem("n-1", "N卡 12VHPWR 供电 售后 后悔", "https://www.zhihu.com/question/2001/answer/1", 2026, 460, "N卡 12VHPWR 接口烧了，售后扯皮很久，后悔没早查。"),
	})
	llm := newFakeLLM(t, func(system, user string) string {
		switch {
		case strings.Contains(system, "检索规划器"):
			return `{"decision_mode":"compare","core_entity":"显卡","options":[{"label":"A卡","expanded":"AMD Radeon 显卡","queries":["AMD Radeon 显卡 后悔 踩坑","AMD Radeon 显卡 缺点 真实体验"]},{"label":"N卡","expanded":"英伟达 NVIDIA RTX 显卡","queries":["英伟达 NVIDIA RTX 显卡 后悔 踩坑","英伟达 NVIDIA RTX 显卡 缺点 真实体验"]}],"global_query":"显卡 后悔 吐槽 避雷 真实体验","exclude_noise":["矿卡","二手","捡漏"],"clarify_focus":["主要玩什么","电源够不够"]}`
		case strings.Contains(system, "补判立场判定器"):
			rows := stancePromptRows(user)
			picks := make([]testStancePick, 0, len(rows))
			for _, row := range rows {
				if row.ExpectedOption == "N卡" {
					picks = append(picks, testStancePick{ID: row.ID, Stance: stanceMajorNeg, Option: "N卡"})
				}
			}
			return stancePickedJSON(picks...)
		case strings.Contains(system, "立场判定器"):
			rows := stancePromptRows(user)
			picks := make([]testStancePick, 0, len(rows))
			for _, row := range rows {
				if row.ExpectedOption == "A卡" {
					picks = append(picks, testStancePick{ID: row.ID, Stance: stanceRegret, Option: "A卡"})
				}
			}
			return stancePickedJSON(picks...)
		case strings.Contains(system, "证据生成器"):
			return v04GenerationJSON(user)
		case strings.Contains(system, "语义核验器"):
			return v04VerifierJSON(user)
		default:
			return defaultLLMReply(system, user)
		}
	})
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	recorder := trace.New(trace.EndpointSearch, "dec-repair", true, t.TempDir())
	ctx := trace.WithRecorder(context.Background(), recorder)
	result, err := svc.Search(ctx, testDecision("我现在想买一块显卡打游戏，我买A卡还是N卡"), v04Answers(), "", nil)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	perOption := map[string]int{}
	for _, card := range result.Evidence {
		perOption[card.Option]++
	}
	if perOption["A卡"] == 0 || perOption["N卡"] == 0 {
		t.Fatalf("final cards per option = %+v, want both sides present", perOption)
	}
	if len(result.Verification.GapQueries) != 0 || result.Verification.GapCalls != 0 {
		t.Fatalf("pool-only repair must not spend a search: %+v", result.Verification)
	}
	records := planQueriesFromRecords(zhihuFake.recordsSnapshot())
	if len(records) != 4 {
		t.Fatalf("zhihu records = %v, want only the 4 first-pass queries", records)
	}
	if got := stanceCallCount(llm); got != 2 {
		t.Fatalf("stance gate calls = %d, want first pass + one focused repair", got)
	}
	gap := traceSectionObject(t, recorder, "gap_search")
	if triggered, _ := gap["triggered"].(bool); !triggered {
		t.Fatalf("gap_search.triggered = false, want the repair recorded: %+v", gap)
	}
	if fromPool, _ := gap["from_pool"].(bool); !fromPool {
		t.Fatalf("gap_search.from_pool = false, want the pool repair path: %+v", gap)
	}
	missingSides, _ := gap["missing_sides"].([]any)
	if len(missingSides) != 1 || missingSides[0] != "N卡" {
		t.Fatalf("gap_search.missing_sides = %v, want [N卡]", missingSides)
	}
	if queries, _ := gap["queries"].([]any); len(queries) != 0 {
		t.Fatalf("gap_search.queries = %v, want no search for a pool repair", queries)
	}
	coverage, _ := gap["coverage_after"].(map[string]any)
	if n, _ := coverage["N卡"].(float64); n < 1 {
		t.Fatalf("gap_search.coverage_after = %v, want N卡 >= 1", coverage)
	}
	if calls, _ := gap["focused_gate_calls"].(float64); calls != 1 {
		t.Fatalf("gap_search.focused_gate_calls = %v, want 1", gap["focused_gate_calls"])
	}
}

// compare coverage contract: when the targeted supplement still finds no N卡
// testimony, Search must fail closed instead of returning a one-sided compare,
// and the one supplement query it really spent must be new (never a repeat of a
// first-pass dispatch) and visible in the Zhihu call audit.
func TestCompareRepairFailsClosedAndAuditsOnlyNewQuery(t *testing.T) {
	// Only A卡 sources exist. The N卡 supplement is answered with the same A卡
	// pool, so N卡 must still be considered missing.
	items := []map[string]any{
		fakeZhihuItem("a-1", "A卡 掉驱动 后悔 真实体验", "https://www.zhihu.com/question/1001/answer/1", 2026, 500, "A卡更新驱动后黑屏，折腾了两天。"),
		fakeZhihuItem("a-2", "A卡 FSR 光追 劝退", "https://www.zhihu.com/question/1002/answer/1", 2026, 420, "A卡光追性能弱，开FSR后画质糊。"),
	}
	zhihuFake, _, svc := v04SimZhihu(t, items)
	_, err := svc.Search(context.Background(), testDecision("我现在想买一块显卡打游戏，我买A卡还是N卡"), v04Answers(), "", nil)
	if !errors.Is(err, ErrCompareCoverage) {
		t.Fatalf("Search error = %v, want ErrCompareCoverage (never a one-sided compare)", err)
	}
	records := planQueriesFromRecords(zhihuFake.recordsSnapshot())
	if len(records) != 5 {
		t.Fatalf("zhihu records = %v, want 4 first-pass queries + exactly 1 new N卡 supplement", records)
	}
	firstPass := map[string]bool{}
	for _, query := range records[:4] {
		firstPass[query] = true
	}
	supplement := records[4]
	if firstPass[supplement] {
		t.Fatalf("supplement query %q repeats a first-pass dispatch: %v", supplement, records)
	}
	if !containsAny(supplement, []string{"N卡", "NVIDIA", "英伟达"}) {
		t.Fatalf("supplement query %q does not target the deficient N卡 option", supplement)
	}
	for _, first := range records[:4] {
		for _, bad := range []string{"折价", "出二手"} {
			if strings.Contains(first, bad) {
				t.Errorf("first-pass query %q still contains transactional word %q", first, bad)
			}
		}
	}
}

// gapGenerationJSON is the fake model's incremental-round answer: it only emits
// claims that cite the G1_ gap sentences the prompt carries.
func gapGenerationJSON(user string) string {
	ids := uniquePattern(user, `G1_P[0-9]+_[SC][0-9]+`, 4)
	if len(ids) < 2 {
		return `{}`
	}
	points := []map[string]any{
		{"id": "gp1", "option": "N卡", "title": "同价位显存更小", "detail": "N 卡同价位只有 8G 显存，新游戏一开材质就爆显存。", "evidence_ids": []string{ids[0]}, "support_reason": "原句直接描述显存不足。", "user_match": "hit", "match_reason": "你主要玩光追 3A"},
		{"id": "gp2", "option": "N卡", "title": "供电接口风险", "detail": "供电接口没插紧会烧，售后扯皮很久。", "evidence_ids": []string{ids[1]}, "support_reason": "原句描述了供电接口翻车。", "user_match": "uncertain", "match_reason": "你还没有确认电源接口"},
	}
	data, _ := json.Marshal(map[string]any{"points": points, "summary": "补搜到的 N 卡代价。"})
	return string(data)
}

// stanceCallCount counts how many batch stance-gate calls the fake model saw.
func stanceCallCount(llm *fakeLLM) int {
	llm.mu.Lock()
	defer llm.mu.Unlock()
	count := 0
	for _, system := range llm.systems {
		if strings.Contains(system, "立场判定器") {
			count++
		}
	}
	return count
}

// TestCompareRepairAddsMissingSideWithOneNewSearch is the positive half of the
// compare coverage contract: the first pass has only A卡 evidence, the focused
// repair spends exactly one genuinely new N卡 hard-flaw query and one focused
// gate call, both sides end up with cards, and the repair is advertised honestly
// in verification and the streaming stage.
func TestCompareRepairAddsMissingSideWithOneNewSearch(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	aOnly := []map[string]any{
		fakeZhihuItem("a-1", "A卡 掉驱动 后悔 真实体验", "https://www.zhihu.com/question/1001/answer/1", 2026, 500, "A卡更新驱动后黑屏，折腾了两天。"),
		fakeZhihuItem("a-2", "A卡 FSR 光追 劝退", "https://www.zhihu.com/question/1002/answer/1", 2026, 420, "A卡光追性能弱，开FSR后画质糊。"),
	}
	zhihuFake.setCustom(aOnly)
	// Both first-pass N卡 queries return only A卡 sources, so N卡 stays empty.
	// The repair's new tertiary N卡 query returns real N卡 testimony.
	zhihuFake.setQuerySequence(map[string][][]map[string]any{
		"英伟达 NVIDIA RTX 显卡 显存不够 爆显存 后悔":        {aOnly},
		"英伟达 NVIDIA RTX 显卡 供电 烧接口 返厂 后悔 换回 A卡": {aOnly},
		"N卡 烧接口 售后 扯皮 后悔": {
			{
				fakeZhihuItem("n-1", "N卡 12VHPWR 供电 售后 后悔", "https://www.zhihu.com/question/2001/answer/1", 2026, 460, "N卡 12VHPWR 接口烧了，售后扯皮很久，后悔没早查。"),
			},
		},
	})
	llm := newFakeLLM(t, func(system, user string) string {
		switch {
		case strings.Contains(system, "检索规划器"):
			return `{"decision_mode":"compare","core_entity":"显卡","options":[{"label":"A卡","expanded":"AMD Radeon 显卡","queries":["AMD Radeon 显卡 后悔 踩坑","AMD Radeon 显卡 缺点 真实体验"]},{"label":"N卡","expanded":"英伟达 NVIDIA RTX 显卡","queries":["英伟达 NVIDIA RTX 显卡 后悔 踩坑","英伟达 NVIDIA RTX 显卡 缺点 真实体验"]}],"global_query":"显卡 后悔 吐槽 避雷 真实体验","exclude_noise":["矿卡","二手","捡漏"],"clarify_focus":["主要玩什么","电源够不够"]}`
		case strings.Contains(system, "立场判定器"):
			return stanceGateJSON(user)
		case strings.Contains(system, "证据生成器"):
			return staleNCardRepairGenerationJSON(user)
		case strings.Contains(system, "语义核验器"):
			return v04VerifierJSON(user)
		default:
			return defaultLLMReply(system, user)
		}
	})
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	emit, captured := captureEvents()
	recorder := trace.New(trace.EndpointSearch, "dec-repair-search", true, t.TempDir())
	ctx := trace.WithRecorder(context.Background(), recorder)
	result, err := svc.Search(ctx, testDecision("我现在想买一块显卡打游戏，我买A卡还是N卡"), v04Answers(), "", emit)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if !result.Verification.GapSearchUsed {
		t.Fatalf("repair added N卡 evidence but did not report gap_search_used: %+v", result.Verification)
	}
	if len(result.Verification.GapQueries) != 1 || result.Verification.GapCalls != 1 {
		t.Fatalf("repair stats = %+v, want exactly 1 new query / 1 call", result.Verification)
	}
	if result.Verification.GapQueries[0] != "N卡 烧接口 售后 扯皮 后悔" {
		t.Fatalf("repair query = %q, want the new N卡 tertiary angle", result.Verification.GapQueries[0])
	}
	gap := traceSectionObject(t, recorder, "gap_search")
	if missing, _ := gap["missing_sides"].([]any); len(missing) != 1 || missing[0] != "N卡" {
		t.Fatalf("gap_search.missing_sides = %v, want [N卡]", gap["missing_sides"])
	}
	if queries, _ := gap["queries"].([]any); len(queries) != 1 || queries[0] != "N卡 烧接口 售后 扯皮 后悔" {
		t.Fatalf("gap_search.queries = %v, want the one new N卡 query", gap["queries"])
	}
	if targets, _ := gap["query_targets"].([]any); len(targets) != 1 || targets[0] != "N卡" {
		t.Fatalf("gap_search.query_targets = %v, want [N卡]", gap["query_targets"])
	}
	coverage, _ := gap["coverage_after"].(map[string]any)
	if a, _ := coverage["A卡"].(float64); a < 1 {
		t.Fatalf("gap_search.coverage_after = %v, want A卡 >= 1", coverage)
	}
	if n, _ := coverage["N卡"].(float64); n < 1 {
		t.Fatalf("gap_search.coverage_after = %v, want N卡 >= 1", coverage)
	}
	if calls, _ := gap["calls"].(float64); calls != 1 {
		t.Fatalf("gap_search.calls = %v, want 1 supplement call", gap["calls"])
	}
	// The first pass wrote its summary before N卡 had any card, so it may say the
	// N卡 side has no evidence. Repair must clear it and rebuild from the final,
	// both-sided point set.
	if strings.TrimSpace(result.Summary) == "" {
		t.Fatal("repaired compare result has an empty summary")
	}
	if len(result.Evidence) > 0 && strings.Contains(result.Summary, result.Evidence[0].Quote) {
		t.Fatalf("summary repeats card 1's quote: %q", result.Summary)
	}
	for _, stale := range []string{"候选句没有", "没有 N 卡", "没有N卡", "无法判断 N 卡", "无法判断N卡", "N卡没有"} {
		if strings.Contains(result.Summary, stale) {
			t.Fatalf("summary kept the stale pre-repair claim %q: %q", stale, result.Summary)
		}
	}
	if strings.Contains(result.Summary, "候选句没有直接给出N卡") {
		t.Fatalf("summary kept the exact stale N卡 fixture: %q", result.Summary)
	}
	if !strings.Contains(result.Summary, "N卡") {
		t.Fatalf("repaired summary does not cover the N卡 side: %q", result.Summary)
	}
	nSummary := ""
	for _, option := range result.OptionRegrets {
		if option.Option.Label != "N卡" {
			continue
		}
		nSummary = option.Summary
	}
	if strings.TrimSpace(nSummary) == "" {
		t.Fatalf("N卡 option summary is empty after repair: %+v", result.OptionRegrets)
	}
	if strings.Contains(nSummary, "候选句没有直接给出N卡") {
		t.Fatalf("N卡 option summary kept the exact stale fixture: %q", nSummary)
	}
	if !containsAny(nSummary, []string{"供电", "显存", "硬伤"}) {
		t.Fatalf("N卡 option summary does not cover the repaired N卡 angle: %q", nSummary)
	}
	for _, stale := range []string{"没有", "暂无", "未找到", "无法判断"} {
		if strings.Contains(nSummary, stale) {
			t.Fatalf("N卡 option summary kept stale copy %q: %q", stale, nSummary)
		}
	}
	perOption := map[string]int{}
	for _, card := range result.Evidence {
		perOption[card.Option]++
	}
	if perOption["A卡"] == 0 || perOption["N卡"] == 0 {
		t.Fatalf("final cards per option = %+v, want both sides present", perOption)
	}
	// One batch for the first pass plus one focused batch for the N卡 repair.
	if got := stanceCallCount(llm); got != 2 {
		t.Fatalf("stance gate calls = %d, want exactly 2 (first pass + one focused repair)", got)
	}
	// The repair may not re-run the old gap round or duplicate first-pass queries.
	records := planQueriesFromRecords(zhihuFake.recordsSnapshot())
	if len(records) != 5 {
		t.Fatalf("zhihu records = %v, want 4 first-pass queries + exactly 1 repair query", records)
	}
	for _, first := range records[:4] {
		for _, banned := range []string{"折价", "出二手"} {
			if strings.Contains(first, banned) {
				t.Errorf("first-pass query %q still contains transactional word %q", first, banned)
			}
		}
	}
	gapGateSurfaced := false
	for _, stage := range captured.stages {
		if stage.Stage == "verify" && stage.Status == "running" && strings.Contains(stage.Detail, "语义闸门判定") {
			gapGateSurfaced = true
		}
	}
	if !gapGateSurfaced {
		t.Fatalf("repair gate stats were not surfaced in a stage detail: %+v", captured.stages)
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
	cards, points, _, _, _ := finalizeBuild(plan, raw, pool, time.Now(), model.VerificationStats{})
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
	if !strings.Contains(keyA, "engine:search:v12:") {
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
	cards, finalPoints, optionRegrets, _, buildStats := finalizeBuild(plan, level1Result{Points: points}, pool, time.Now(), model.VerificationStats{})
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
	// A real v0.4-era model reply still carries a grouped cost block; the v0.5
	// payload has no cost field, so encoding/json ignores it and only the point
	// is normalized. Legacy `points` is still accepted as an alias.
	raw := `{
		"regret_points":[{"id":"p1","option":"A卡（AMD Radeon 显卡）","title":"驱动折腾","detail":"A卡更新驱动后黑屏，折腾了两天。","evidence_ids":["P1_S1"],"support_reason":"原句描述了驱动翻车。","user_match":"hit","match_reason":"你怕掉驱动"}],
		"costs":[{"option":"A卡（AMD Radeon 显卡）","money":"暂未查到公开实例，需自行核实","time":"暂未查到公开实例，需自行核实","effort":"暂未查到公开实例，需自行核实"}]
	}`
	var payload generationPayload
	if err := decodeJSONObject(raw, &payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if len(payload.Points) != 1 {
		t.Fatalf("points = %d, want 1: %+v", len(payload.Points), payload.Points)
	}
	legacy := generationPayload{}
	if err := decodeJSONObject(`{"points":[{"id":"p1","title":"旧别名","detail":"旧别名细节够八个汉字。"}]}`, &legacy); err != nil {
		t.Fatalf("decode legacy points alias: %v", err)
	}
	if len(legacy.LegacyPoints) != 1 {
		t.Fatalf("legacy points alias not decoded: %+v", legacy)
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
	cards, points, _, _, stats := finalizeBuild(plan, raw, pool, time.Now(), model.VerificationStats{})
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
	emitGapAppend(func(event string, data any) { events[event] = data }, final)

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
	_, finalPoints, _, _, stats := finalizeBuild(plan, level1Result{Points: points}, pool, time.Now(), model.VerificationStats{})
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

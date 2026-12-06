package engine

// v0.6 top-summary tests. They never call a live model: the generator prompt /
// candidate picker, the deterministic summary gate, the fallback copy and the
// verifier pass-through are all exercised as pure functions or with the fake
// httptest LLM used by the rest of the engine suite.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"fanzhesou/internal/model"
	"fanzhesou/internal/search"
	"fanzhesou/internal/verify"
)

func summaryComparePool() []search.AtomicSentence {
	return search.BuildAtomicPool([]search.Candidate{
		v04TestCandidate("a1", "A卡", "A卡更新驱动后黑屏，光追也不稳，折腾了两天。"),
		v04TestCandidate("a2", "A卡", "A卡光追性能弱，开 FSR 后画质糊，最后还是换回 N 卡。"),
		v04TestCandidate("n1", "N卡", "N卡同价位只有 8G 显存，新游戏一开材质就爆显存。"),
		v04TestCandidate("n2", "N卡", "N卡 12VHPWR 接口没插紧，烧了接口，售后扯皮很久。"),
	})
}

func summaryCompareAccepted(pool []search.AtomicSentence) level1Result {
	return level1Result{
		Points: []generatedPoint{
			{ID: "p1", Option: "A卡", Title: "驱动和光追更折腾", Detail: "A卡更新驱动黑屏，光追也不稳 [1]。", EvidenceIDs: []string{"P1_S1"}, SupportReason: "原句描述了驱动和光追收拾不了。", UserMatch: "hit", MatchReason: "你主要玩光追3A"},
			{ID: "p2", Option: "A卡", Title: "FSR 画质取舍", Detail: "开 FSR 后画质发糊 [2]。", EvidenceIDs: []string{"P2_S1"}, SupportReason: "原句描述了 FSR 画质代价。", UserMatch: "uncertain", MatchReason: "还没有确认能否接受 FSR"},
			{ID: "p3", Option: "N卡", Title: "同价位显存更小", Detail: "N卡同价位只有 8G 显存，新游戏容易爆 [3]。", EvidenceIDs: []string{"P3_S1"}, SupportReason: "原句直接描述显存不足。", UserMatch: "hit", MatchReason: "你主要玩光追3A"},
			{ID: "p4", Option: "N卡", Title: "12VHPWR 供电风险", Detail: "供电接口没插紧会烧 [4]。", EvidenceIDs: []string{"P4_S1"}, SupportReason: "原句描述了供电接口翻车。", UserMatch: "avoided", MatchReason: "你确认电源够用"},
		},
		Summary: "你主要玩光追3A，A卡更可能让你在驱动和光追上折腾。你确认过电源够用，N卡的供电风险已经避开，但同价位显存仍要核对。",
		OptionSummaries: map[string]string{
			"A卡": "你主要玩光追3A，A卡最可能让你后悔的是驱动黑屏和 FSR 画质取舍。",
			"N卡": "你确认过电源够用，N卡的供电风险已经避开；同价位显存更小仍需要你核对。",
		},
	}
}

func TestFinalizeBuildCompareUsesDistinctOptionSummaries(t *testing.T) {
	plan := v04TestComparePlan()
	pool := summaryComparePool()
	accepted := summaryCompareAccepted(pool)
	cards, points, options, top, _ := finalizeBuild(plan, accepted, pool, time.Now(), model.VerificationStats{})
	if len(cards) < 4 || len(points) < 4 {
		t.Fatalf("cards/points = %d/%d, want both options covered", len(cards), len(points))
	}
	if len(options) != 2 {
		t.Fatalf("option regrets = %d, want 2", len(options))
	}
	if top != accepted.Summary {
		t.Fatalf("top summary was replaced despite being valid:\n got %q\nwant %q", top, accepted.Summary)
	}
	firstQuote := cards[0].Quote
	seen := map[string]bool{}
	for _, option := range options {
		summary := strings.TrimSpace(option.Summary)
		if summary == "" {
			t.Fatalf("option %s has no summary", option.Option.Label)
		}
		if summary == firstQuote {
			t.Fatalf("option %s summary repeats card 1 quote: %q", option.Option.Label, summary)
		}
		normalized := normalizeSummaryText(summary)
		if strings.Contains(normalized, normalizeSummaryText(firstQuote)) {
			t.Fatalf("option %s summary contains card 1 quote: %q", option.Option.Label, summary)
		}
		if seen[normalized] {
			t.Fatalf("option %s summary is not distinct: %q", option.Option.Label, summary)
		}
		seen[normalized] = true
		if strings.Contains(summary, "使用代价") {
			t.Fatalf("option %s summary kept the generic 使用代价 copy: %q", option.Option.Label, summary)
		}
		if oldCompareSummaryTemplateRE.MatchString(summary) {
			t.Fatalf("option %s summary used the old template: %q", option.Option.Label, summary)
		}
	}
	if options[0].Summary != accepted.OptionSummaries["A卡"] || options[1].Summary != accepted.OptionSummaries["N卡"] {
		t.Fatalf("model per-option summaries were not kept: %+v", options)
	}
}

func TestFinalizeBuildBuySummaryCoversTwoAngles(t *testing.T) {
	plan := QueryPlan{Mode: "buy_or_not", CoreEntity: "扫地机器人"}
	pool := search.BuildAtomicPool([]search.Candidate{
		v04TestCandidate("i1", "", "新鲜劲过了就闲置，转手还折价不少。"),
		v04TestCandidate("m1", "", "耗材和清理比想象中费时间，基站要天天洗。"),
		v04TestCandidate("b1", "", "配件和维修让总成本超出预算。"),
	})
	accepted := level1Result{
		Points: []generatedPoint{
			{ID: "p1", Title: "闲置吃灰", Detail: "买回来没多久就闲置 [1]。", EvidenceIDs: []string{"P1_S1"}, SupportReason: "原句描述了闲置。", UserMatch: "hit", MatchReason: "你还没确认使用频率"},
			{ID: "p2", Title: "清理耗材", Detail: "耗材和清理很费时间 [2]。", EvidenceIDs: []string{"P2_S1"}, SupportReason: "原句描述了维护成本。", UserMatch: "uncertain", MatchReason: "还没有确认谁清理"},
			{ID: "p3", Title: "转手折价", Detail: "二手出手还要折价 [3]。", EvidenceIDs: []string{"P3_S1"}, SupportReason: "原句描述了转手折价。", UserMatch: "uncertain", MatchReason: "还没有确认预算"},
		},
		Summary: "你还没有确认使用频率，闲置风险不能直接排除。清理耗材和转手折价这两笔成本也不会因为买了就消失。",
	}
	_, _, _, summary, _ := finalizeBuild(plan, accepted, pool, time.Now(), model.VerificationStats{})
	if summary != accepted.Summary {
		t.Fatalf("buy summary was replaced despite being valid:\n got %q\nwant %q", summary, accepted.Summary)
	}
	if got := summarySentenceCount(summary); got < 2 || got > 3 {
		t.Fatalf("buy summary has %d sentences, want 2-3: %q", got, summary)
	}
	angles := 0
	for _, angle := range []string{"闲置", "清理", "转手折价", "耗材"} {
		if strings.Contains(summary, angle) {
			angles++
		}
	}
	if angles < 2 {
		t.Fatalf("buy summary covers %d point angles, want >=2: %q", angles, summary)
	}
	if strings.Contains(summary, "使用代价") || oldBuySummaryTemplateRE.MatchString(summary) {
		t.Fatalf("buy summary kept old/template copy: %q", summary)
	}
}

func TestFinalizeBuildSummaryGateRejectsInvalidCopy(t *testing.T) {
	plan := v04TestComparePlan()
	pool := summaryComparePool()
	accepted := summaryCompareAccepted(pool)
	firstQuote := pool[0].Text
	cases := []struct {
		name     string
		summary  string
		option   map[string]string
		wantKept bool
	}{
		{name: "empty", summary: ""},
		{name: "ai slop", summary: "数据显示大多数人都会后悔使用代价。"},
		{name: "old template", summary: "选A卡最可能后悔：使用代价"},
		{name: "card 1 quote", summary: firstQuote},
		{name: "citation outside cards", summary: "两边都可能后悔 [9]。"},
		{name: "deterministic placeholder", summary: "以下结论直接来自原子句池；未确认的条件按需核对处理。"},
		{name: "valid synthesis", summary: "两边都有具体代价；你主要玩光追3A，A卡的折腾更贴近你的使用场景。", wantKept: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := accepted
			input.Summary = tc.summary
			_, _, options, summary, _ := finalizeBuild(plan, input, pool, time.Now(), model.VerificationStats{})
			if tc.wantKept {
				if summary != tc.summary {
					t.Fatalf("valid summary was replaced: got %q want %q", summary, tc.summary)
				}
				return
			}
			if summary == tc.summary {
				t.Fatalf("invalid summary survived: %q", summary)
			}
			assertCleanFallbackSummary(t, summary, options)
		})
	}

	// A per-option summary that repeats card 1 or is empty/sloppy must fall back
	// without touching the other option's valid summary.
	input := accepted
	input.OptionSummaries = map[string]string{
		"A卡": firstQuote,
		"N卡": "",
	}
	_, _, options, _, _ := finalizeBuild(plan, input, pool, time.Now(), model.VerificationStats{})
	if len(options) != 2 {
		t.Fatalf("option regrets = %d, want 2", len(options))
	}
	for _, option := range options {
		if option.Summary == firstQuote || strings.TrimSpace(option.Summary) == "" {
			t.Fatalf("option %s kept an invalid summary: %q", option.Option.Label, option.Summary)
		}
	}
}

func TestFinalizeBuildSummaryFallbackListsDistinctTitles(t *testing.T) {
	plan := v04TestComparePlan()
	pool := summaryComparePool()
	accepted := summaryCompareAccepted(pool)
	accepted.Summary = ""
	accepted.OptionSummaries = nil
	_, points, options, summary, _ := finalizeBuild(plan, accepted, pool, time.Now(), model.VerificationStats{})
	if len(points) == 0 {
		t.Fatal("fallback test needs accepted points")
	}
	assertCleanFallbackSummary(t, summary, options)
	if direct := buildSearchSummary(plan, points, options); direct != summary {
		t.Fatalf("buildSearchSummary fallback = %q, finalize = %q", direct, summary)
	}
	for _, option := range options {
		if !strings.Contains(summary, option.Option.Label+"：") {
			t.Fatalf("compare fallback does not list %s: %q", option.Option.Label, summary)
		}
		if !strings.Contains(option.Summary, option.Option.Label) {
			t.Fatalf("per-option fallback does not name %s: %q", option.Option.Label, option.Summary)
		}
	}
	if summary == options[0].Summary || options[0].Summary == options[1].Summary {
		t.Fatalf("fallback summaries are not distinct: top=%q A=%q N=%q", summary, options[0].Summary, options[1].Summary)
	}

	// Buy fallback must also be deterministic, 2 sentences and title-based.
	buyPlan := QueryPlan{Mode: "buy_or_not", CoreEntity: "扫地机器人"}
	buyPool := search.BuildAtomicPool([]search.Candidate{
		v04TestCandidate("b1", "", "买回来就闲置，转手折价。"),
		v04TestCandidate("b2", "", "清理耗材很费时间。"),
	})
	buyAccepted := level1Result{Points: []generatedPoint{
		{ID: "p1", Title: "闲置吃灰", Detail: "原句提到闲置 [1]。", EvidenceIDs: []string{"P1_S1"}, SupportReason: "原句", UserMatch: "uncertain", MatchReason: "还没确认"},
		{ID: "p2", Title: "清理耗材", Detail: "原句提到清理 [2]。", EvidenceIDs: []string{"P2_S1"}, SupportReason: "原句", UserMatch: "uncertain", MatchReason: "还没确认"},
	}}
	_, _, _, buySummary, _ := finalizeBuild(buyPlan, buyAccepted, buyPool, time.Now(), model.VerificationStats{})
	if !strings.Contains(buySummary, "闲置吃灰") || !strings.Contains(buySummary, "清理耗材") {
		t.Fatalf("buy fallback does not list distinct point titles: %q", buySummary)
	}
	if got := summarySentenceCount(buySummary); got != 2 {
		t.Fatalf("buy fallback has %d sentences, want 2: %q", got, buySummary)
	}
	if strings.Contains(buySummary, "使用代价") || strings.Contains(buySummary, "最可能后悔：") {
		t.Fatalf("buy fallback kept old template copy: %q", buySummary)
	}
}

func assertCleanFallbackSummary(t *testing.T, summary string, options []model.OptionRegret) {
	t.Helper()
	if strings.TrimSpace(summary) == "" {
		t.Fatal("fallback summary is empty")
	}
	if strings.Contains(summary, "使用代价") {
		t.Fatalf("fallback summary contains 使用代价: %q", summary)
	}
	if oldCompareSummaryTemplateRE.MatchString(summary) || oldBuySummaryTemplateRE.MatchString(summary) {
		t.Fatalf("fallback summary matches an old template: %q", summary)
	}
	maxCardN := 0
	for _, option := range options {
		for _, n := range option.CardNs {
			if n > maxCardN {
				maxCardN = n
			}
		}
	}
	if bad := verify.InvalidCitations(summary, maxCardN); len(bad) > 0 {
		t.Fatalf("fallback summary cites cards outside the set (%v): %q", bad, summary)
	}
}

func summarySentenceCount(value string) int {
	count := 0
	for _, r := range value {
		switch r {
		case '。', '！', '？', '!', '?':
			count++
		}
	}
	if count == 0 && strings.TrimSpace(value) != "" {
		count = 1
	}
	return count
}

func v04TestCandidateTwoSentences(contentID, option, first, second string) search.Candidate {
	candidate := v04TestCandidate(contentID, option, first)
	candidate.Sentences = []search.SplitSentence{
		{ID: "S1", Text: first},
		{ID: "S2", Text: second},
	}
	return candidate
}

// TestFinalizeBuildPerArticleCapAfterThirdSourceAppears is the repair/gap
// regression: the first pass legitimately kept two cards from one source while
// only two sources existed; a later round adds a third source. The final result
// must tighten to one card per source instead of leaving a 2-card article in a
// 3-source comparison, and cards/points/citations must stay in sync.
func TestFinalizeBuildPerArticleCapAfterThirdSourceAppears(t *testing.T) {
	plan := v04TestComparePlan()
	pool := search.BuildAtomicPool([]search.Candidate{
		v04TestCandidateTwoSentences("a1", "A卡",
			"A卡更新驱动后黑屏，折腾了两天，售后也不管。",
			"A卡光追性能弱，开 FSR 后画质糊。"),
		v04TestCandidate("a2", "A卡", "A卡驱动折腾，最后换回 N 卡。"),
		v04TestCandidate("n1", "N卡", "N卡同价位只有 8G 显存，新游戏一开材质就爆显存。"),
	})
	// P1 has two valid sentences (S1/S2). Before the third N卡 source appears,
	// its two points would both become cards; after P3 exists, the final cap must
	// keep only one of them.
	accepted := level1Result{Points: []generatedPoint{
		{ID: "p1", Option: "A卡", Title: "驱动黑屏", Detail: "A卡更新驱动黑屏 [1]。", EvidenceIDs: []string{"P1_S1"}, SupportReason: "原句", UserMatch: "hit", MatchReason: "r"},
		{ID: "p2", Option: "A卡", Title: "光追画质", Detail: "A卡光追弱 [2]。", EvidenceIDs: []string{"P1_S2"}, SupportReason: "原句", UserMatch: "hit", MatchReason: "r"},
		{ID: "p3", Option: "A卡", Title: "换回 N卡", Detail: "A卡驱动折腾 [3]。", EvidenceIDs: []string{"P2_S1"}, SupportReason: "原句", UserMatch: "hit", MatchReason: "r"},
		{ID: "p4", Option: "N卡", Title: "显存爆了", Detail: "N卡显存容易爆 [4]。", EvidenceIDs: []string{"P3_S1"}, SupportReason: "原句", UserMatch: "hit", MatchReason: "r"},
	}}
	cards, points, _, _, _ := finalizeBuild(plan, accepted, pool, time.Now(), model.VerificationStats{})
	perSource := map[string]int{}
	for _, card := range cards {
		perSource[card.SourceID]++
	}
	if len(perSource) != 3 {
		t.Fatalf("cards per source = %v, want 3 distinct sources", perSource)
	}
	for source, count := range perSource {
		if count > 1 {
			t.Fatalf("source %s kept %d cards with 3 distinct sources: %v", source, count, perSource)
		}
	}
	options := map[string]bool{}
	for _, card := range cards {
		options[card.Option] = true
	}
	if !options["A卡"] || !options["N卡"] {
		t.Fatalf("final cards = %+v, want both compare sides", cards)
	}
	cardNs := map[int]bool{}
	for _, card := range cards {
		cardNs[card.N] = true
	}
	for _, point := range points {
		if len(point.Citations) == 0 {
			t.Fatalf("point %s has no citation", point.ID)
		}
		for _, n := range point.Citations {
			if !cardNs[n] {
				t.Fatalf("point %s cites missing card %d: cards=%+v", point.ID, n, cards)
			}
		}
	}
}

// TestFinalizeBuildPerArticleCapBuyGapAppend covers the buy_or_not gap path: a
// later gap append introduces a third article after one article had two cards,
// and the final build must still cap that article at one card.
func TestFinalizeBuildPerArticleCapBuyGapAppend(t *testing.T) {
	plan := QueryPlan{Mode: "buy_or_not", CoreEntity: "扫地机器人"}
	pool := search.BuildAtomicPool([]search.Candidate{
		v04TestCandidateTwoSentences("a1", "",
			"买回来没多久就闲置，转手折价不少。",
			"清理和耗材比想象中费时间。"),
		v04TestCandidate("a2", "", "噪音大，晚上不敢开。"),
		v04TestCandidate("g1", "", "维修要自己掏钱，售后还拖。"),
	})
	accepted := level1Result{Points: []generatedPoint{
		{ID: "p1", Title: "闲置吃灰", Detail: "买回来闲置 [1]。", EvidenceIDs: []string{"P1_S1"}, SupportReason: "原句", UserMatch: "hit", MatchReason: "r"},
		{ID: "p2", Title: "清理耗材", Detail: "清理费时间 [2]。", EvidenceIDs: []string{"P1_S2"}, SupportReason: "原句", UserMatch: "uncertain", MatchReason: "r"},
		{ID: "p3", Title: "噪音", Detail: "噪音大 [3]。", EvidenceIDs: []string{"P2_S1"}, SupportReason: "原句", UserMatch: "uncertain", MatchReason: "r"},
		{ID: "p4", Title: "售后维修", Detail: "售后拖 [4]。", EvidenceIDs: []string{"P3_S1"}, SupportReason: "原句", UserMatch: "uncertain", MatchReason: "r"},
	}}
	cards, _, _, _, _ := finalizeBuild(plan, accepted, pool, time.Now(), model.VerificationStats{})
	perSource := map[string]int{}
	for _, card := range cards {
		perSource[card.SourceID]++
	}
	if len(perSource) != 3 {
		t.Fatalf("cards per source = %v, want 3 distinct sources", perSource)
	}
	for source, count := range perSource {
		if count > 1 {
			t.Fatalf("buy gap source %s kept %d cards: %v", source, count, perSource)
		}
	}
	if len(cards) != 3 {
		t.Fatalf("buy cards = %d, want 3 (one per source)", len(cards))
	}
}

func TestFinalizeBuildKeepsFinalCardBudgetAtSix(t *testing.T) {
	plan := v04TestComparePlan()
	candidates := make([]search.Candidate, 0, 8)
	points := make([]generatedPoint, 0, 8)
	for index := 0; index < 8; index++ {
		option := "A卡"
		if index%2 == 1 {
			option = "N卡"
		}
		contentID := "budget" + string(rune('0'+index))
		candidates = append(candidates, v04TestCandidate(contentID, option, option+"第"+string(rune('0'+index))+"条真实后悔句，具体折腾了很久。"))
		points = append(points, generatedPoint{
			ID: "p" + string(rune('1'+index)), Option: option, Title: "具体代价" + string(rune('0'+index)),
			Detail: "原句描述了具体代价。", EvidenceIDs: []string{"P" + string(rune('1'+index)) + "_S1"},
			SupportReason: "原句", UserMatch: "uncertain", MatchReason: "还没确认",
		})
	}
	pool := search.BuildAtomicPool(candidates)
	cards, finalPoints, options, summary, stats := finalizeBuild(plan, level1Result{Points: points}, pool, time.Now(), model.VerificationStats{})
	if len(cards) > maxFinalCards {
		t.Fatalf("cards = %d, want <= %d", len(cards), maxFinalCards)
	}
	if len(finalPoints) > maxFinalCards {
		t.Fatalf("points = %d, want <= %d", len(finalPoints), maxFinalCards)
	}
	if len(cards) < 3 {
		t.Fatalf("cards = %d, want the 3-6 card contract", len(cards))
	}
	if stats.DroppedPoints == 0 {
		t.Fatal("card budget did not report the dropped points")
	}
	assertCleanFallbackSummary(t, summary, options)
}

func TestGenerationPayloadAndOldArchiveDecodeSummaries(t *testing.T) {
	var legacy generationPayload
	if err := decodeJSONObject(`{"points":[{"id":"p1","title":"旧别名","detail":"旧别名细节够八个汉字。","evidence_ids":["P1_S1"]}]}`, &legacy); err != nil {
		t.Fatalf("decode legacy payload: %v", err)
	}
	if legacy.Summary != "" || legacy.OptionSummaries != nil {
		t.Fatalf("legacy payload invented summary fields: %+v", legacy)
	}

	var modern generationPayload
	if err := decodeJSONObject(`{"regret_points":[],"summary":"顶部摘要。","option_summaries":{"A卡":"A卡摘要。","N卡":"N卡摘要。"}}`, &modern); err != nil {
		t.Fatalf("decode summary payload: %v", err)
	}
	if modern.Summary != "顶部摘要。" || modern.OptionSummaries["A卡"] != "A卡摘要。" || modern.OptionSummaries["N卡"] != "N卡摘要。" {
		t.Fatalf("summary fields not decoded: %+v", modern)
	}

	// A pre-v0.6 archive has option_regrets without a summary field. It must
	// decode with an empty Summary and marshal that field back as omitted.
	oldArchive := `{"decision_mode":"compare","summary":"旧摘要","option_regrets":[{"option":{"label":"A卡"},"regret_points":[],"card_ns":[1]}],"evidence":[],"regret_points":[]}`
	var result model.SearchResult
	if err := json.Unmarshal([]byte(oldArchive), &result); err != nil {
		t.Fatalf("decode old archive: %v", err)
	}
	if len(result.OptionRegrets) != 1 || result.OptionRegrets[0].Summary != "" {
		t.Fatalf("old archive option summary = %+v, want empty", result.OptionRegrets)
	}
	if result.Summary != "旧摘要" {
		t.Fatalf("old archive top summary = %q, want 旧摘要", result.Summary)
	}
	raw, err := json.Marshal(model.SearchResult{
		OptionRegrets: []model.OptionRegret{{Option: model.DecisionOption{Label: "A卡"}, Summary: "新摘要。"}},
	})
	if err != nil {
		t.Fatalf("marshal new archive: %v", err)
	}
	if !strings.Contains(string(raw), `"option_regrets":[{"option":{"label":"A卡"},"regret_points":null,"summary":"新摘要。"}]`) {
		t.Fatalf("option summary not serialized: %s", raw)
	}
}

func TestLevel1CarriesSummariesThroughVerifyClaims(t *testing.T) {
	plan := v04TestComparePlan()
	pool := summaryComparePool()
	payload := generationPayload{
		Points: []generatedPoint{
			{ID: "p1", Option: "A卡", Title: "驱动和光追更折腾", Detail: "A卡更新驱动后黑屏，光追也不稳，折腾了两天。", EvidenceIDs: []string{"P1_S1"}, SupportReason: "原句直接描述了驱动翻车。", UserMatch: "hit", MatchReason: "你主要玩光追3A"},
		},
		Summary: "两边各有各的后悔。",
		OptionSummaries: map[string]string{
			"A卡（AMD Radeon 显卡）": "你主要玩光追3A，A卡的驱动和光追更折腾。",
			"N卡":                "N卡这一侧同价位显存更小，还要核对。",
		},
	}
	level1 := level1Filter(payload, plan, pool)
	if level1.Summary != payload.Summary {
		t.Fatalf("level1 top summary = %q, want %q", level1.Summary, payload.Summary)
	}
	if level1.OptionSummaries["A卡"] != payload.OptionSummaries["A卡（AMD Radeon 显卡）"] || level1.OptionSummaries["N卡"] != payload.OptionSummaries["N卡"] {
		t.Fatalf("level1 option summaries = %+v", level1.OptionSummaries)
	}

	llm := newFakeLLM(t, func(system, user string) string {
		if !strings.Contains(system, "语义核验器") {
			return defaultLLMReply(system, user)
		}
		return `{"checks":[{"id":"p1","status":"PARTIAL","reason":"原句只描述了驱动和光追，没有提到别的。","narrowed":"A卡更新驱动后黑屏，折腾了两天。"}],"gap_queries":[]}`
	})
	svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)
	verified, _, _, err := svc.verifyClaims(context.Background(), testDecision("显卡 A卡还是N卡"), nil, plan, level1, search.AtomicByID(pool), "")
	if err != nil {
		t.Fatalf("verifyClaims: %v", err)
	}
	if len(verified.Points) != 1 || verified.Points[0].Detail != "A卡更新驱动后黑屏，折腾了两天。" {
		t.Fatalf("verifier no longer narrows points: %+v", verified.Points)
	}
	// The verifier narrowed the point, but the summary must pass through byte for
	// byte: it is never narrowed back to a quote and never dropped.
	if verified.Summary != payload.Summary {
		t.Fatalf("verifier changed top summary: got %q want %q", verified.Summary, payload.Summary)
	}
	if verified.OptionSummaries["A卡"] != payload.OptionSummaries["A卡（AMD Radeon 显卡）"] || verified.OptionSummaries["N卡"] != payload.OptionSummaries["N卡"] {
		t.Fatalf("verifier changed option summaries: %+v", verified.OptionSummaries)
	}
	if strings.Contains(llm.lastUser(), payload.Summary) {
		t.Fatal("verifier prompt leaked the summary; it must only judge point claims")
	}
}

func TestSearchCompareCarriesOptionSummariesEndToEnd(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	zhihuFake.setCustom(v04CompareItems())
	modelSummary := "两边各有各的后悔，你主要玩光追3A，A卡的折腾更贴近你的使用场景。"
	optionSummaries := map[string]string{
		"A卡": "你主要玩光追3A，A卡最可能让你后悔的是驱动黑屏和 FSR 画质取舍。",
		"N卡": "你确认过电源够用，N卡的供电风险已经避开；同价位显存更小仍需要你核对。",
	}
	llm := newFakeLLM(t, func(system, user string) string {
		switch {
		case strings.Contains(system, "检索规划器"):
			return `{"decision_mode":"compare","core_entity":"显卡","options":[{"label":"A卡","expanded":"AMD Radeon 显卡","queries":["AMD Radeon 显卡 后悔 踩坑","AMD Radeon 显卡 缺点 真实体验"]},{"label":"N卡","expanded":"英伟达 NVIDIA RTX 显卡","queries":["英伟达 NVIDIA RTX 显卡 后悔 踩坑","英伟达 NVIDIA RTX 显卡 缺点 真实体验"]}],"global_query":"显卡 后悔 吐槽 避雷 真实体验","exclude_noise":["矿卡","二手","捡漏"],"clarify_focus":["主要玩什么","电源够不够"]}`
		case strings.Contains(system, "证据生成器"):
			return `{"points":[
				{"id":"p1","option":"A卡","title":"驱动和光追更折腾","detail":"A卡更新驱动黑屏，光追也不稳 [1]。","evidence_ids":["P1_S1"],"support_reason":"原句描述了驱动翻车。","user_match":"hit","match_reason":"你主要玩光追3A"},
				{"id":"p2","option":"A卡","title":"FSR 画质取舍","detail":"开 FSR 后画质发糊 [2]。","evidence_ids":["P2_S1"],"support_reason":"原句描述了 FSR 画质代价。","user_match":"uncertain","match_reason":"还没有确认能否接受 FSR"},
				{"id":"p3","option":"N卡","title":"同价位显存更小","detail":"N卡同价位只有 8G 显存，新游戏容易爆 [3]。","evidence_ids":["P3_S1"],"support_reason":"原句直接描述显存不足。","user_match":"hit","match_reason":"你主要玩光追3A"},
				{"id":"p4","option":"N卡","title":"12VHPWR 供电风险","detail":"供电接口没插紧会烧 [4]。","evidence_ids":["P4_S1"],"support_reason":"原句描述了供电接口翻车。","user_match":"avoided","match_reason":"你确认电源够用"}
			],"summary":"` + modelSummary + `","option_summaries":{"A卡":"` + optionSummaries["A卡"] + `","N卡":"` + optionSummaries["N卡"] + `"}}`
		case strings.Contains(system, "语义核验器"):
			return v04VerifierJSON(user)
		default:
			return defaultLLMReply(system, user)
		}
	})
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	result, err := svc.Search(context.Background(), testDecision("我现在想买一块显卡打游戏，我买A卡还是N卡"), v04Answers(), "", nil)
	if err != nil {
		t.Fatalf("Search compare: %v", err)
	}
	if result.Summary != modelSummary {
		t.Fatalf("SearchResult.Summary = %q, want model top summary %q", result.Summary, modelSummary)
	}
	if len(result.OptionRegrets) != 2 {
		t.Fatalf("option regrets = %d, want 2", len(result.OptionRegrets))
	}
	gotSummaries := map[string]string{}
	for _, option := range result.OptionRegrets {
		gotSummaries[option.Option.Label] = option.Summary
	}
	for label, want := range optionSummaries {
		if got := gotSummaries[label]; got != want {
			t.Fatalf("option %s summary = %q, want %q", label, got, want)
		}
	}
	if gotSummaries["A卡"] == gotSummaries["N卡"] {
		t.Fatalf("option summaries are identical: %q", gotSummaries["A卡"])
	}
	if len(result.Evidence) == 0 {
		t.Fatal("no evidence cards")
	}
	for label, summary := range gotSummaries {
		if summary == result.Evidence[0].Quote {
			t.Fatalf("option %s summary repeats card 1 quote", label)
		}
	}
}

func TestGeneratorCandidatesAreDiversifiedAndShuffled(t *testing.T) {
	plan := v04TestComparePlan()
	candidates := make([]search.Candidate, 0, 20)
	for source := 0; source < 10; source++ {
		for sentence := 0; sentence < 2; sentence++ {
			option := "A卡"
			if source%2 == 1 {
				option = "N卡"
			}
			candidates = append(candidates, v04TestCandidate(
				"c"+string(rune('a'+source))+string(rune('0'+sentence)),
				option,
				option+"真实后悔句，来源"+string(rune('a'+source))+"，编号"+string(rune('0'+sentence))+"，具体折腾很久。",
			))
		}
	}
	pool := search.BuildAtomicPool(candidates)
	picked := generatorCandidateSentences(plan, pool)
	if len(picked) == 0 || len(picked) > generatorCandidateLimit {
		t.Fatalf("picked candidates = %d, want 1..%d", len(picked), generatorCandidateLimit)
	}
	perOption := map[string]int{}
	perSource := map[string]int{}
	for _, sentence := range picked {
		perSource[sentence.SourceKey]++
		if perSource[sentence.SourceKey] > generatorMaxPerSource {
			t.Fatalf("source %s contributed %d candidates, want <=%d", sentence.SourceKey, perSource[sentence.SourceKey], generatorMaxPerSource)
		}
		if option := optionForAtomicSentence(plan, sentence); option != "" {
			perOption[option]++
		}
	}
	for _, option := range plan.Options {
		if perOption[option.Label] < 2 {
			t.Fatalf("option %s has %d candidates, want >=2", option.Label, perOption[option.Label])
		}
	}
	if len(picked) >= len(pool) {
		t.Fatalf("candidate picker did not reduce a %d-sentence pool", len(pool))
	}
	// Stable hash order: deterministic across calls, and not the original
	// vote/source order.
	again := generatorCandidateSentences(plan, pool)
	if len(again) != len(picked) {
		t.Fatalf("candidate picker is not deterministic: %d vs %d", len(picked), len(again))
	}
	for index := range picked {
		if again[index].ID != picked[index].ID {
			t.Fatalf("candidate picker is not deterministic at %d: %s vs %s", index, picked[index].ID, again[index].ID)
		}
	}
	original := make([]string, 0, len(picked))
	pickedSet := make(map[string]bool, len(picked))
	for _, sentence := range picked {
		pickedSet[sentence.ID] = true
	}
	for _, sentence := range pool {
		if pickedSet[sentence.ID] {
			original = append(original, sentence.ID)
		}
	}
	pickedIDs := make([]string, 0, len(picked))
	for _, sentence := range picked {
		pickedIDs = append(pickedIDs, sentence.ID)
	}
	if strings.Join(original, ",") == strings.Join(pickedIDs, ",") {
		t.Fatal("candidate order was not shuffled")
	}

	prompt := buildGeneratorUserPrompt(testDecision("显卡 A卡还是N卡"), v04Answers(), plan, pool, nil)
	for _, needle := range []string{"候选原句", "打乱", "option_summaries", "3-6", "比较候选句"} {
		if !strings.Contains(prompt, needle) {
			t.Fatalf("generator prompt missing %q:\n%s", needle, prompt)
		}
	}
	if !strings.Contains(generatorSystemPrompt, `"option_summaries":{`) {
		t.Fatalf("generator system prompt schema lacks option_summaries:\n%s", generatorSystemPrompt)
	}
}

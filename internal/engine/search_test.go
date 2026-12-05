package engine

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"fanzhesou/internal/model"
	"fanzhesou/internal/preprobe"
	"fanzhesou/internal/verify"
	"fanzhesou/internal/zhihu"
)

func searchTestAnswers() []model.ClarifyAnswer {
	return []model.ClarifyAnswer{{QuestionID: "q1", Chip: "租房"}}
}

func assertThreeQuoteCards(t *testing.T, result model.SearchResult) {
	t.Helper()
	if len(result.Evidence) != 3 {
		t.Fatalf("evidence = %d, want exactly 3 (degraded=%v): %+v", len(result.Evidence), result.Degraded, result.Evidence)
	}
	seenURLs := map[string]bool{}
	for index, card := range result.Evidence {
		if card.N != index+1 {
			t.Errorf("card[%d].N = %d", index, card.N)
		}
		if strings.TrimSpace(card.Quote) == "" {
			t.Errorf("card[%d] has no quote: %+v", index, card)
			continue
		}
		if len([]rune(card.Quote)) > 80 {
			t.Errorf("card[%d] quote looks like a paragraph: %q", index, card.Quote)
		}
		if strings.Contains(card.Quote, "\n") {
			t.Errorf("card[%d] quote contains multiple lines: %q", index, card.Quote)
		}
		switch card.SourceKind {
		case "zhihu_argument", "zhihu_comment", "global":
		default:
			t.Errorf("card[%d].SourceKind = %q", index, card.SourceKind)
		}
		if card.Title == "" || !strings.HasPrefix(card.URL, "https://") {
			t.Errorf("card[%d] missing title/url: %+v", index, card)
		}
		if seenURLs[card.URL] {
			t.Errorf("duplicate card URL %q", card.URL)
		}
		seenURLs[card.URL] = true
		if len(card.Comments) > 3 {
			t.Errorf("card[%d] comments = %d, want <=3", index, len(card.Comments))
		}
	}
}

func assertGroundedResult(t *testing.T, decisionText string, result model.SearchResult) {
	t.Helper()
	if len(result.RegretPoints) < 3 || len(result.RegretPoints) > 4 {
		t.Fatalf("regret points = %d, want 3..4", len(result.RegretPoints))
	}
	corpus := buildEvidenceCorpus(decisionText, nil, result.Evidence, result.Dataset, nil)
	allowed := cardURLs(result.Evidence)
	for _, point := range result.RegretPoints {
		if verify.ContainsAISlop(point.Title) || verify.ContainsAISlop(point.Detail) {
			t.Errorf("slop point: %+v", point)
		}
		citations := verify.ParseCitations(point.Detail)
		if len(citations) < 1 || len(citations) > 2 {
			t.Errorf("point citations = %v", citations)
		}
		if len(verify.InvalidCitations(point.Detail, len(result.Evidence))) > 0 {
			t.Errorf("invalid point citations: %v", citations)
		}
		if ok, reason := verify.GroundedText(point.Title, len(result.Evidence), allowed, corpus); !ok {
			t.Errorf("point title not grounded (%s): %q", reason, point.Title)
		}
		if ok, reason := verify.GroundedText(point.Detail, len(result.Evidence), allowed, corpus); !ok {
			t.Errorf("point detail not grounded (%s): %q", reason, point.Detail)
		}
	}
	for name, field := range map[string]string{
		"money": result.ExitCost.Money, "time": result.ExitCost.Time,
		"effort": result.ExitCost.Effort, "notes": result.ExitCost.Notes,
	} {
		if strings.TrimSpace(field) == "" {
			t.Errorf("exit cost %s is empty", name)
		}
		if verify.ContainsAISlop(field) {
			t.Errorf("exit cost %s slop: %q", name, field)
		}
		if ok, reason := verify.GroundedText(field, len(result.Evidence), allowed, corpus); !ok {
			t.Errorf("exit cost %s not grounded (%s): %q", name, reason, field)
		}
	}
}

func TestSearchFunnelEmitsThreeQuoteCardsAndNewQueryPlan(t *testing.T) {
	store := newFakeStore()
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	llm := newFakeLLM(t, nil)
	svc := newService(t, store, cache, llm, newZhihuClient(t, zhihuFake, cache))

	emit, captured := captureEvents()
	decisionText := "想买一台扫地机器人，预算三千，租房"
	result, err := svc.Search(context.Background(), testDecision(decisionText), searchTestAnswers(), "", emit)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}

	if eventIndex(captured, "dataset") < 0 ||
		eventIndex(captured, "evidence") < 0 ||
		eventIndex(captured, "regret") < 0 ||
		eventIndex(captured, "exit_cost") < 0 {
		t.Fatalf("missing contract events: %v", captured.names)
	}
	if eventIndex(captured, "dataset") > eventIndex(captured, "evidence") ||
		eventIndex(captured, "evidence") > eventIndex(captured, "regret") ||
		eventIndex(captured, "regret") > eventIndex(captured, "exit_cost") {
		t.Fatalf("event order is wrong: %v", captured.names)
	}
	if len(captured.dataset) != 1 || captured.dataset[0].Total != 0 || captured.dataset[0].Source != "empty" {
		t.Fatalf("empty feedback must be honest: %+v", captured.dataset)
	}
	assertThreeQuoteCards(t, result)
	if len(captured.cards) != len(result.Evidence) {
		t.Errorf("evidence event cards = %d, result = %d", len(captured.cards), len(result.Evidence))
	}
	if result.LLMCalls != 1 {
		t.Errorf("result.LLMCalls = %d, want 1", result.LLMCalls)
	}
	// ZhihuCalls counts zhihu_search dispatches only: 3 fresh angles here.
	if result.ZhihuCalls != 3 {
		t.Errorf("result.ZhihuCalls = %d, want 3", result.ZhihuCalls)
	}
	if got := zhihuFake.callCount(); got != 4 {
		t.Fatalf("zhihu HTTP calls = %d, want 4 (3 zhihu_search + 1 global)", got)
	}
	assertGroundedResult(t, decisionText, result)

	stages := map[string]string{}
	for _, stage := range captured.stages {
		stages[stage.Stage] = stage.Status
	}
	for _, name := range []string{"dataset", "zhihu", "global", "compose", "verify"} {
		if stages[name] == "" {
			t.Errorf("missing stage %q: %+v", name, captured.stages)
		}
	}

	var zhihuQueries, globalQueries []zhihuRecord
	for _, record := range zhihuFake.recordsSnapshot() {
		if strings.Contains(record.Path, "global_search") {
			globalQueries = append(globalQueries, record)
		} else {
			zhihuQueries = append(zhihuQueries, record)
		}
	}
	if len(zhihuQueries) != 3 || len(globalQueries) != 1 {
		t.Fatalf("queries = %d zhihu, %d global", len(zhihuQueries), len(globalQueries))
	}
	wantQueries := []string{
		"扫地机器人 租房 后悔 劝退",
		"扫地机器人 踩坑 吐槽 崩溃",
		"扫地机器人 闲置 避雷 真实体验",
	}
	got := map[string]bool{}
	for _, record := range zhihuQueries {
		got[record.Query] = true
	}
	for _, want := range wantQueries {
		if !got[want] {
			t.Errorf("missing exact regret query %q; got %v", want, got)
		}
	}
	for _, record := range zhihuQueries {
		for _, banned := range bannedQueryWords {
			if strings.Contains(strings.ToLower(record.Query), banned) {
				t.Errorf("query %q contains banned shopping word %q", record.Query, banned)
			}
		}
	}
	global := globalQueries[0]
	if global.SearchDB != "realtime" {
		t.Errorf("global SearchDB = %q, want realtime", global.SearchDB)
	}
	for _, word := range []string{"后悔", "吐槽", "避雷"} {
		if !strings.Contains(global.Query, word) {
			t.Errorf("global user-complaint query missing %q: %q", word, global.Query)
		}
	}

	userPrompt := llm.lastUser()
	for _, want := range []string{"k1", "S1:", "</候选>", "regret_sentence_id"} {
		if want == "regret_sentence_id" {
			continue
		}
		if !strings.Contains(userPrompt, want) {
			t.Errorf("selection prompt missing %q", want)
		}
	}

	blob, _ := json.Marshal(struct {
		Result model.SearchResult
		Events *capturedEvents
	}{result, captured})
	for _, secret := range []string{"sk-test-secret", "z-secret"} {
		if strings.Contains(string(blob), secret) {
			t.Errorf("secret leaked into result/events: %s", secret)
		}
	}
}

func TestSearchReviewArticleBodyExcludedButCommentsRescued(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	llm := newFakeLLM(t, nil)
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	decisionText := "想买一台扫地机器人，家里有猫"

	result, err := svc.Search(context.Background(), testDecision(decisionText), nil, "", nil)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	var commentCard *model.EvidenceCard
	for index := range result.Evidence {
		card := result.Evidence[index]
		if card.SourceKind == "zhihu_comment" {
			commentCard = &result.Evidence[index]
			if !strings.Contains(card.Title, "横评") {
				t.Errorf("comment card title = %q", card.Title)
			}
			if !strings.Contains(strings.Join(card.Comments, "\n"), card.Quote) {
				t.Errorf("quote %q is not one of the rescued original comments %v", card.Quote, card.Comments)
			}
			for _, body := range []string{"多型号参数对比", "选购指南", "推荐榜"} {
				if strings.Contains(card.ContentText, body) || strings.Contains(card.Summary, body) {
					t.Errorf("review body leaked into comment card: %q / %q", card.ContentText, card.Summary)
				}
			}
			continue
		}
		if strings.Contains(card.Title, "横评") {
			t.Errorf("review article body became an answer card: %+v", card)
		}
	}
	if commentCard == nil {
		t.Fatalf("review comments were not rescued: %+v", result.Evidence)
	}
	if len(commentCard.Comments) != 3 {
		t.Errorf("rescued comment samples = %d, want 3", len(commentCard.Comments))
	}
}

func TestSearchNumberedSentenceIDExtractedVerbatim(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	llm := newFakeLLM(t, func(system, _ string) string {
		if strings.Contains(system, "证据整理器") {
			return `{"candidates":[{"candidate_id":"k2","is_real_regret":true,"regret_sentence_id":"S2"}],"regret_points":[
{"title":"清理要花时间","detail":"有用户提到清理一次要半小时，噪音也大 [1]。","citations":[1]},
{"title":"预算外支出","detail":"配件和维修是额外支出 [2]。","citations":[2]},
{"title":"维护持续投入","detail":"耗材和售后也要持续花钱 [3]。","citations":[3]}
],"exit_cost":{"money":"二手折价需自行核实","time":"处理周期需自行核实","effort":"清洁和打包自己来","notes":"个体差异大"}}`
		}
		return defaultLLMReply(system, "")
	})
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	decisionText := "想买一台扫地机器人，预算三千"
	result, err := svc.Search(context.Background(), testDecision(decisionText), nil, "", nil)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(result.Evidence) != 3 {
		t.Fatalf("evidence = %d, want 3", len(result.Evidence))
	}
	first := result.Evidence[0]
	if first.Title != "扫地机器人 买后后悔踩坑" {
		t.Fatalf("first card = %q, want the k2 answer", first.Title)
	}
	want := "清理一次要半小时，噪音还大。"
	if first.Quote != want {
		t.Fatalf("quote = %q, want exact S2 %q", first.Quote, want)
	}
	if !strings.Contains(llm.lastUser(), "S2: "+want) {
		t.Fatalf("selection prompt does not expose the exact numbered sentence: %q", llm.lastUser())
	}
	assertGroundedResult(t, decisionText, result)
}

func TestSearchSlogansAndSpecDumpsNeverBecomeQuotes(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	zhihuFake.setCustom([]map[string]any{
		fakeZhihuItem("spec-1", "扫地机器人 后悔 真实体验", "https://www.zhihu.com/question/700/answer/1", 2025, 2000,
			"谢邀。后悔死了。吸力8000Pa，续航180分钟。买回来三个月就闲置了，清洁一次要半小时。"),
	})
	llm := newFakeLLM(t, nil)
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	result, err := svc.Search(context.Background(), testDecision("想买一台扫地机器人"), nil, "", nil)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	assertThreeQuoteCards(t, result)
	want := "买回来三个月就闲置了，清洁一次要半小时。"
	if result.Evidence[0].Quote != want {
		t.Fatalf("top quote = %q, want the only concrete sentence %q", result.Evidence[0].Quote, want)
	}
	for _, card := range result.Evidence {
		for _, bad := range []string{"谢邀", "后悔死了", "8000Pa", "吸力", "续航180分钟"} {
			if strings.Contains(card.Quote, bad) {
				t.Errorf("low-value text %q leaked into quote %q", bad, card.Quote)
			}
		}
	}
}

func TestSearchMoreThanThreeCandidatesKeepsTopVotes(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	var custom []map[string]any
	for _, votes := range []int{100, 200, 300, 400, 500} {
		custom = append(custom, fakeZhihuItem(
			"vote-"+itoa(votes),
			"扫地机器人 后悔 真实体验 "+itoa(votes),
			"https://www.zhihu.com/question/"+itoa(1000+votes)+"/answer/1",
			2025, votes,
			"买回来三个月就闲置了，清洁一次要半小时。",
		))
	}
	zhihuFake.setCustom(custom)
	llm := newFakeLLM(t, func(system, _ string) string {
		if strings.Contains(system, "证据整理器") {
			return `{"candidates":[
{"candidate_id":"k1","is_real_regret":true,"regret_sentence_id":"S1"},
{"candidate_id":"k2","is_real_regret":true,"regret_sentence_id":"S1"},
{"candidate_id":"k3","is_real_regret":true,"regret_sentence_id":"S1"},
{"candidate_id":"k4","is_real_regret":true,"regret_sentence_id":"S1"},
{"candidate_id":"k5","is_real_regret":true,"regret_sentence_id":"S1"}],
"regret_points":[
{"title":"闲置比想象中快","detail":"有用户提到买回来三个月就闲置 [1]。","citations":[1]},
{"title":"清理很花时间","detail":"清洁一次要半小时 [2]。","citations":[2]},
{"title":"维护要持续投入","detail":"耗材和维修都要额外花钱 [3]。","citations":[3]}
],"exit_cost":{"money":"二手折价需自行核实","time":"处理周期需自行核实","effort":"清洁和打包自己来","notes":"个体差异大"}}`
		}
		return defaultLLMReply(system, "")
	})
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	result, err := svc.Search(context.Background(), testDecision("想买一台扫地机器人"), nil, "", nil)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	assertThreeQuoteCards(t, result)
	wantVotes := []int{500, 400, 300}
	for index, want := range wantVotes {
		if result.Evidence[index].Votes != want {
			t.Errorf("card[%d].Votes = %d, want %d", index, result.Evidence[index].Votes, want)
		}
	}
}

func TestSearchGlobalFallbackFillsToThree(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	zhihuFake.setFewZhihu(true)
	llm := newFakeLLM(t, nil)
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	result, err := svc.Search(context.Background(), testDecision("想买一台扫地机器人"), nil, "", nil)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	assertThreeQuoteCards(t, result)
	if len(result.Evidence) != 3 {
		t.Fatalf("evidence = %d, want the global fallback to reach 3", len(result.Evidence))
	}
	zhihuCards, globalCards := 0, 0
	for _, card := range result.Evidence {
		switch card.SourceKind {
		case "zhihu_argument", "zhihu_comment":
			zhihuCards++
		case "global":
			globalCards++
		}
	}
	if zhihuCards != 1 || globalCards != 2 {
		t.Fatalf("zhihu/global cards = %d/%d, want 1/2: %+v", zhihuCards, globalCards, result.Evidence)
	}
	for _, card := range result.Evidence {
		if card.SourceKind == "global" && !strings.HasPrefix(card.SourceType, "global") && card.SourceType != "official" {
			t.Errorf("global card source_type = %q", card.SourceType)
		}
	}
}

func TestSearchPreprobeReuseSpendsOnlyTwoZhihuSearches(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	llm := newFakeLLM(t, nil)
	client := newZhihuClient(t, zhihuFake, cache)
	svc := newService(t, newFakeStore(), cache, llm, client)
	decisionText := "想买一台扫地机器人，租房，预算三千"

	preItems := []zhihu.Item{
		{
			Title:            "扫地机器人 后悔 闲置 真实体验",
			CleanContentText: "买回来三个月就闲置了，清洁一次要半小时。",
			ContentID:        "preprobe-1",
			CleanURL:         "https://www.zhihu.com/question/777/answer/1",
			VoteUpCount:      9000,
			AuthorName:       "预探用户",
			Comments:         []string{"耗材一年花了六百多，比想象中贵。"},
		},
	}
	raw, err := json.Marshal(preItems)
	if err != nil {
		t.Fatalf("marshal preprobe: %v", err)
	}
	if err := preprobe.Save(context.Background(), cache, decisionText, raw); err != nil {
		t.Fatalf("save preprobe: %v", err)
	}

	emit, captured := captureEvents()
	result, err := svc.Search(context.Background(), testDecision(decisionText), searchTestAnswers(), "", emit)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if result.ZhihuCalls != 2 {
		t.Errorf("result.ZhihuCalls = %d, want 2 (preprobe reused as one angle)", result.ZhihuCalls)
	}
	if got := client.Calls(); got != 3 {
		t.Errorf("client.Calls = %d, want 3 (2 zhihu_search + 1 global)", got)
	}
	zhihuSearches := 0
	for _, record := range zhihuFake.recordsSnapshot() {
		if strings.Contains(record.Path, "zhihu_search") {
			zhihuSearches++
		}
	}
	if zhihuSearches != 2 {
		t.Fatalf("zhihu_search dispatches = %d, want 2", zhihuSearches)
	}
	assertThreeQuoteCards(t, result)
	if result.Evidence[0].Title != preItems[0].Title {
		t.Errorf("preprobe item was not reused as evidence: %+v", result.Evidence)
	}
	found := false
	for _, stage := range captured.stages {
		if stage.Stage == "zhihu" && stage.Status == "done" && strings.Contains(stage.Detail, "复用澄清预探") {
			found = true
		}
	}
	if !found {
		t.Errorf("zhihu stage detail must report the preprobe reuse: %+v", captured.stages)
	}
}

func TestSearchConcurrentIdenticalSearchesShareOneUpstreamSet(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	llm := newFakeLLM(t, func(system, user string) string {
		if strings.Contains(system, "证据整理器") {
			time.Sleep(120 * time.Millisecond)
		}
		return defaultLLMReply(system, user)
	})
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	decision := testDecision("想买一台扫地机器人，租房")
	answers := searchTestAnswers()

	before := FlightMetrics()
	const callers = 5
	results := make([]model.SearchResult, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for index := 0; index < callers; index++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			results[index], errs[index] = svc.Search(context.Background(), decision, answers, "", nil)
		}(index)
	}
	close(start)
	wg.Wait()

	for index := 0; index < callers; index++ {
		if errs[index] != nil {
			t.Fatalf("caller %d: %v", index, errs[index])
		}
		if len(results[index].Evidence) != 3 {
			t.Errorf("caller %d evidence = %d, want 3", index, len(results[index].Evidence))
		}
	}
	if got := zhihuFake.callCount(); got != 4 {
		t.Fatalf("upstream HTTP calls = %d, want exactly one fan-out (4)", got)
	}
	if got := llm.callCount(); got != 1 {
		t.Fatalf("LLM calls = %d, want exactly 1", got)
	}
	totalZhihuCalls := 0
	cacheHits := 0
	for _, result := range results {
		totalZhihuCalls += result.ZhihuCalls
		if result.CacheHit {
			cacheHits++
		}
	}
	if totalZhihuCalls != 3 {
		t.Errorf("sum(result.ZhihuCalls) = %d, want 3 (one leader, followers 0)", totalZhihuCalls)
	}
	if cacheHits != callers-1 {
		t.Errorf("cache-hit followers = %d, want %d", cacheHits, callers-1)
	}

	after := FlightMetrics()
	if after.Executions-before.Executions != 1 {
		t.Errorf("flight executions delta = %d, want 1", after.Executions-before.Executions)
	}
	if after.Followers-before.Followers < callers-1 {
		t.Errorf("flight followers delta = %d, want >= %d", after.Followers-before.Followers, callers-1)
	}
	if after.UpstreamCallsAvoided-before.UpstreamCallsAvoided <= 0 {
		t.Errorf("upstream calls avoided delta = %d, want > 0", after.UpstreamCallsAvoided-before.UpstreamCallsAvoided)
	}
}

func TestSearchCacheHitAndLiveDataset(t *testing.T) {
	store := newFakeStore()
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	llm := newFakeLLM(t, nil)
	svc := newService(t, store, cache, llm, newZhihuClient(t, zhihuFake, cache))
	decision := testDecision("想买一台扫地机器人，预算三千")
	answers := []model.ClarifyAnswer{{QuestionID: "q1", Chip: "有猫"}}

	if _, err := svc.Search(context.Background(), decision, answers, "", nil); err != nil {
		t.Fatalf("first Search: %v", err)
	}
	firstZhihuCalls := zhihuFake.callCount()
	firstLLMCalls := llm.callCount()
	store.setStats(model.FeedbackStats{Total: 2, RegretRatio: 0.5, AvgExitCostCNY: 1200})

	emit, captured := captureEvents()
	cached, err := svc.Search(context.Background(), decision, answers, "", emit)
	if err != nil {
		t.Fatalf("cached Search: %v", err)
	}
	if !cached.CacheHit {
		t.Fatal("CacheHit = false, want true")
	}
	if cached.LLMCalls != 0 || cached.ZhihuCalls != 0 {
		t.Errorf("cache hit calls = %d llm, %d zhihu; want 0/0", cached.LLMCalls, cached.ZhihuCalls)
	}
	if got := zhihuFake.callCount(); got != firstZhihuCalls {
		t.Errorf("zhihu calls after cache = %d, want %d", got, firstZhihuCalls)
	}
	if got := llm.callCount(); got != firstLLMCalls {
		t.Errorf("LLM calls after cache = %d, want %d", got, firstLLMCalls)
	}
	if cached.Dataset.Total != 2 || cached.Dataset.Source != "real" {
		t.Errorf("cached dataset not live: %+v", cached.Dataset)
	}
	if len(captured.dataset) != 1 || captured.dataset[0].Total != 2 {
		t.Errorf("cache hit dataset event = %+v", captured.dataset)
	}
	assertThreeQuoteCards(t, cached)
	if len(captured.cards) == 0 || len(captured.points) == 0 {
		t.Errorf("cache hit must still emit evidence/regret")
	}
	if captured.cost.Money == "" {
		t.Error("cache hit must still emit exit_cost")
	}

	cache.mu.Lock()
	v5Key := false
	for key := range cache.values {
		if strings.HasPrefix(key, "engine:search:v5:") {
			v5Key = true
		}
	}
	cache.mu.Unlock()
	if !v5Key {
		t.Error("search result must be cached under the v5 namespace")
	}
}

func TestSearchMalformedLLMUsesGroundedFallback(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	llm := newFakeLLM(t, func(system, _ string) string {
		if strings.Contains(system, "证据整理器") {
			return "not json at all"
		}
		return defaultLLMReply(system, "")
	})
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	decisionText := "想买一台扫地机器人，预算三千"
	emit, captured := captureEvents()
	result, err := svc.Search(context.Background(), testDecision(decisionText), nil, "", emit)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if !result.Degraded {
		t.Error("malformed LLM result must be Degraded")
	}
	if result.LLMCalls != 1 {
		t.Errorf("LLMCalls = %d, want 1", result.LLMCalls)
	}
	assertThreeQuoteCards(t, result)
	assertGroundedResult(t, decisionText, result)
	if !strings.Contains(result.ExitCost.Money, "需自行核实") && !strings.Contains(result.ExitCost.Time, "需自行核实") {
		t.Errorf("fallback exit cost must mark unsupported fields: %+v", result.ExitCost)
	}
	if len(captured.points) != len(result.RegretPoints) || len(captured.cards) != len(result.Evidence) {
		t.Errorf("events do not match result")
	}
}

func TestSearchSlopOutputNeverEscapes(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	llm := newFakeLLM(t, func(system, _ string) string {
		if strings.Contains(system, "证据整理器") {
			return `{"candidates":[{"candidate_id":"k1","is_real_regret":true,"regret_sentence_id":"S1"}],"regret_points":[
{"title":"这句话稳","detail":"这方案很稳，我记下了 [1]。","citations":[1]},
{"title":"睡吧","detail":"声音没抖，认了 [2]。","citations":[2]},
{"title":"很平","detail":"比刚才重，掂量一下 [3]。","citations":[3]}
],"exit_cost":{"money":"很稳","time":"睡吧","effort":"认了","notes":"这句接得漂亮"}}`
		}
		return defaultLLMReply(system, "")
	})
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	result, err := svc.Search(context.Background(), testDecision("想买一台扫地机器人"), nil, "", nil)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(result.RegretPoints) < 3 {
		t.Fatalf("slop output should be replaced by fallback points, got %d", len(result.RegretPoints))
	}
	blob, _ := json.Marshal(result)
	if verify.ContainsAISlop(string(blob)) {
		t.Errorf("AI slop escaped into result: %s", blob)
	}
}

func TestSearchNoSourcesHonestEmpty(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	zhihuFake.setEmpty(true)
	store := newFakeStore()
	llm := newFakeLLM(t, nil)
	svc := newService(t, store, cache, llm, newZhihuClient(t, zhihuFake, cache))
	emit, captured := captureEvents()
	result, err := svc.Search(context.Background(), testDecision("想买一台扫地机器人"), nil, "", emit)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(result.Evidence) != 0 || len(result.RegretPoints) != 0 {
		t.Fatalf("no-source result must be empty: %d cards, %d points", len(result.Evidence), len(result.RegretPoints))
	}
	if !result.Degraded {
		t.Error("no-source result must be Degraded")
	}
	if result.ExitCost.Money == "" || result.ExitCost.Time == "" || result.ExitCost.Effort == "" {
		t.Errorf("empty exit cost: %+v", result.ExitCost)
	}
	if !strings.Contains(result.ExitCost.Money, "需自行核实") {
		t.Errorf("unsupported money must be marked: %q", result.ExitCost.Money)
	}
	if result.LLMCalls != 0 {
		t.Errorf("LLM must not be called without candidates, calls=%d", result.LLMCalls)
	}
	if len(captured.cards) != 0 || len(captured.points) != 0 {
		t.Errorf("events must honestly emit empty arrays")
	}
	if len(captured.dataset) != 1 || captured.dataset[0].Total != 0 {
		t.Errorf("dataset must be honest: %+v", captured.dataset)
	}
}

func TestSearchTechDecisionAddsGitHubButStaysAtFiveCalls(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	llm := newFakeLLM(t, nil)
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	_, err := svc.Search(context.Background(), testDecision("扫地机器人 开源项目 部署 要不要跟"), nil, "", nil)
	if err != nil {
		t.Fatalf("Search tech: %v", err)
	}
	if got := zhihuFake.callCount(); got != maxZhihuCallsPerDecision {
		t.Fatalf("tech calls = %d, want %d", got, maxZhihuCallsPerDecision)
	}
	foundGitHub := false
	for _, record := range zhihuFake.recordsSnapshot() {
		if strings.Contains(record.Filter, "host=github.com") {
			foundGitHub = true
			if !strings.Contains(record.Query, "github") {
				t.Errorf("github query = %q", record.Query)
			}
		}
	}
	if !foundGitHub {
		t.Error("tech decision did not dispatch a GitHub host query")
	}
}

func TestSearch4000RobotVacuumRejectsAirConditionerCards(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	zhihuFake.setMixed(true)
	llm := newFakeLLM(t, nil)
	store := newFakeStore()
	svc := newService(t, store, cache, llm, newZhihuClient(t, zhihuFake, cache))
	decision := testDecision("4000元预算，想买一台全能扫地机器人，家里有猫")
	answers := []model.ClarifyAnswer{{QuestionID: "q1", Chip: "4000元预算"}}
	emit, captured := captureEvents()
	result, err := svc.Search(context.Background(), decision, answers, "", emit)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if topic := deriveTopic(decision.DecisionText); topic != "扫地机器人" {
		t.Fatalf("deriveTopic = %q, want 扫地机器人", topic)
	}
	store.mu.Lock()
	lastTopic := store.lastTopic
	store.mu.Unlock()
	if lastTopic != "扫地机器人" {
		t.Errorf("feedback topic = %q, want 扫地机器人", lastTopic)
	}
	assertThreeQuoteCards(t, result)
	for _, card := range result.Evidence {
		haystack := card.Title + "\x00" + card.Quote + "\x00" + card.Summary + "\x00" + card.ContentText
		if strings.Contains(haystack, "空调") {
			t.Errorf("air-conditioner card leaked: %q / %q", card.Title, card.Summary)
		}
		if !textMatchesTopic(haystack, "扫地机器人") {
			t.Errorf("card does not mention the product: %q / %q", card.Title, card.Summary)
		}
	}
	if len(captured.cards) != len(result.Evidence) {
		t.Errorf("event cards = %d, result = %d", len(captured.cards), len(result.Evidence))
	}

	wantQueries := map[string]bool{
		"扫地机器人 后悔 劝退":      true,
		"扫地机器人 踩坑 吐槽 崩溃":   true,
		"扫地机器人 闲置 避雷 真实体验": true,
	}
	seen := map[string]bool{}
	for _, record := range zhihuFake.recordsSnapshot() {
		if strings.Contains(record.Path, "global_search") {
			if !strings.Contains(record.Query, "扫地机器人") {
				t.Errorf("global query missing product: %q", record.Query)
			}
			continue
		}
		seen[record.Query] = true
		if strings.Contains(record.Query, "4000") {
			t.Errorf("budget leaked into reverse query: %q", record.Query)
		}
	}
	for query := range wantQueries {
		if !seen[query] {
			t.Errorf("missing exact reverse query %q; got %v", query, seen)
		}
	}
	if got := zhihuFake.callCount(); got != 4 {
		t.Errorf("calls = %d, want 4", got)
	}
}

func TestBuildRegretQueriesBansShoppingWords(t *testing.T) {
	queries := buildRegretQueries("扫地机器人推荐 测评 对比", []string{"选购指南 横评", "实测"})
	if len(queries) != 3 {
		t.Fatalf("queries = %d, want 3: %v", len(queries), queries)
	}
	for _, query := range queries {
		for _, banned := range bannedQueryWords {
			if strings.Contains(strings.ToLower(query), banned) {
				t.Errorf("query %q contains banned word %q", query, banned)
			}
		}
		if !strings.Contains(query, "扫地机器人") {
			t.Errorf("query %q lost the topic after sanitizing", query)
		}
	}
	if !strings.Contains(queries[0], "后悔 劝退") {
		t.Errorf("first query = %q, want regret language", queries[0])
	}
	if !strings.Contains(queries[1], "踩坑 吐槽 崩溃") {
		t.Errorf("second query = %q", queries[1])
	}
	if !strings.Contains(queries[2], "闲置 避雷 真实体验") {
		t.Errorf("third query = %q", queries[2])
	}
}

func TestSearchNoZhihuCredentialsHonestDegraded(t *testing.T) {
	cache := newFakeCache()
	llm := newFakeLLM(t, nil)
	svc := newService(t, newFakeStore(), cache, llm, nil)
	emit, captured := captureEvents()
	result, err := svc.Search(context.Background(), testDecision("想买一台扫地机器人"), nil, "", emit)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(result.Evidence) != 0 || !result.Degraded {
		t.Fatalf("no client must be honest+degraded: %+v", result)
	}
	if result.ZhihuCalls != 0 || result.LLMCalls != 0 {
		t.Errorf("no client calls = %d/%d, want 0/0", result.ZhihuCalls, result.LLMCalls)
	}
	if len(captured.stages) == 0 {
		t.Error("stage events must still explain the degradation")
	}
}

func itoa(value int) string {
	data, _ := json.Marshal(value)
	return string(data)
}

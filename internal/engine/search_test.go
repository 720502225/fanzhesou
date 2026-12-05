package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"fanzhesou/internal/model"
	"fanzhesou/internal/verify"
)

func TestSearchEmitsContractEventsAndCapsCalls(t *testing.T) {
	store := newFakeStore()
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	llm := newFakeLLM(t, nil)
	svc := newService(t, store, cache, llm, newZhihuClient(t, zhihuFake, cache))
	answers := []model.ClarifyAnswer{{QuestionID: "q1", Chip: "租房"}}

	emit, captured := captureEvents()
	result, err := svc.Search(context.Background(), testDecision("想买一台扫地机器人，预算三千，租房"), answers, "", emit)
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
	if len(captured.dataset) != 1 {
		t.Fatalf("dataset events = %d, want 1", len(captured.dataset))
	}
	if captured.dataset[0].Total != 0 || captured.dataset[0].Source != "empty" || len(captured.dataset[0].Quotes) != 0 {
		t.Fatalf("empty feedback must be honest: %+v", captured.dataset[0])
	}
	if got := zhihuFake.callCount(); got != 4 {
		t.Fatalf("zhihu calls = %d, want 4 (3 reverse + 1 global)", got)
	}
	if result.ZhihuCalls != 4 {
		t.Errorf("result.ZhihuCalls = %d, want 4", result.ZhihuCalls)
	}
	if result.LLMCalls != 1 {
		t.Errorf("result.LLMCalls = %d, want 1", result.LLMCalls)
	}
	if len(result.Evidence) < minEvidenceCards || len(result.Evidence) > maxEvidenceCards {
		t.Fatalf("evidence = %d, want 6..10", len(result.Evidence))
	}
	if len(captured.cards) != len(result.Evidence) {
		t.Errorf("evidence event cards = %d, result = %d", len(captured.cards), len(result.Evidence))
	}
	seenIDs := map[string]bool{}
	seenURLs := map[string]bool{}
	hasGlobal, hasZhihu := false, false
	for index, card := range result.Evidence {
		if card.N != index+1 {
			t.Errorf("card[%d].N = %d", index, card.N)
		}
		if card.ContentID != "" {
			if seenIDs[card.ContentID] {
				t.Errorf("duplicate ContentID %q", card.ContentID)
			}
			seenIDs[card.ContentID] = true
		}
		if seenURLs[card.URL] {
			t.Errorf("duplicate URL %q", card.URL)
		}
		seenURLs[card.URL] = true
		if len(card.Comments) > 3 {
			t.Errorf("card comments = %d, want <=3", len(card.Comments))
		}
		switch card.SourceType {
		case "global", "official":
			hasGlobal = true
		case "zhihu":
			hasZhihu = true
		}
	}
	if !hasGlobal || !hasZhihu {
		t.Errorf("source labels missing: global=%v zhihu=%v", hasGlobal, hasZhihu)
	}

	if len(result.RegretPoints) < 3 || len(result.RegretPoints) > 4 {
		t.Fatalf("regret points = %d, want 3..4", len(result.RegretPoints))
	}
	corpus := buildEvidenceCorpus("想买一台扫地机器人，预算三千，租房", answers, result.Evidence, result.Dataset, nil)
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

	stages := map[string]bool{}
	for _, stage := range captured.stages {
		stages[stage.Stage] = true
	}
	for _, name := range []string{"dataset", "zhihu", "global", "compose", "verify"} {
		if !stages[name] {
			t.Errorf("missing stage %q: %+v", name, captured.stages)
		}
	}

	records := zhihuFake.recordsSnapshot()
	var zhihuQueries, globalQueries []zhihuRecord
	for _, record := range records {
		if strings.Contains(record.Path, "global_search") {
			globalQueries = append(globalQueries, record)
		} else {
			zhihuQueries = append(zhihuQueries, record)
		}
	}
	if len(zhihuQueries) != 3 || len(globalQueries) != 1 {
		t.Fatalf("queries = %d zhihu, %d global", len(zhihuQueries), len(globalQueries))
	}
	angles := []string{"后悔", "缺点", "闲置"}
	for _, angle := range angles {
		found := false
		for _, record := range zhihuQueries {
			if strings.Contains(record.Query, angle) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("no reverse query contains angle %q: %+v", angle, zhihuQueries)
		}
	}
	for _, record := range zhihuQueries {
		if !strings.Contains(record.Query, "扫地机器人") || !strings.Contains(record.Query, "租房") {
			t.Errorf("query missing topic/answer facet: %q", record.Query)
		}
	}
	global := globalQueries[0]
	if global.SearchDB != "realtime" || !strings.Contains(global.Query, "政策") {
		t.Errorf("global query = %+v", global)
	}
	year := time.Now().Year()
	if !strings.Contains(global.Query, "政策") ||
		!(strings.Contains(global.Query, itoa(year)) || strings.Contains(global.Query, itoa(year-1))) {
		t.Errorf("global query missing policy/year: %q", global.Query)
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
	if len(captured.cards) == 0 || len(captured.points) == 0 {
		t.Errorf("cache hit must still emit evidence/regret")
	}
	if captured.cost.Money == "" {
		t.Error("cache hit must still emit exit_cost")
	}
}

func TestSearchMalformedLLMUsesGroundedFallback(t *testing.T) {
	store := newFakeStore()
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	llm := newFakeLLM(t, func(system, _ string) string {
		if strings.Contains(system, "证据整理器") {
			return "not json at all"
		}
		return defaultLLMReply(system, "")
	})
	svc := newService(t, store, cache, llm, newZhihuClient(t, zhihuFake, cache))
	emit, captured := captureEvents()
	result, err := svc.Search(context.Background(), testDecision("想买一台扫地机器人，预算三千"), nil, "", emit)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if !result.Degraded {
		t.Error("malformed LLM result must be Degraded")
	}
	if result.LLMCalls != 1 {
		t.Errorf("LLMCalls = %d, want 1", result.LLMCalls)
	}
	if len(result.RegretPoints) < 3 || len(result.RegretPoints) > 4 {
		t.Fatalf("fallback points = %d, want 3..4", len(result.RegretPoints))
	}
	if !strings.Contains(result.ExitCost.Money, "需自行核实") && !strings.Contains(result.ExitCost.Time, "需自行核实") {
		t.Errorf("fallback exit cost must mark unsupported fields: %+v", result.ExitCost)
	}
	corpus := buildEvidenceCorpus("想买一台扫地机器人，预算三千", nil, result.Evidence, result.Dataset, nil)
	allowed := cardURLs(result.Evidence)
	for _, point := range result.RegretPoints {
		if len(verify.InvalidCitations(point.Detail, len(result.Evidence))) > 0 {
			t.Errorf("fallback point citation invalid: %+v", point)
		}
		if verify.ContainsAISlop(point.Detail) {
			t.Errorf("fallback point contains slop: %q", point.Detail)
		}
		if ok, reason := verify.GroundedText(point.Detail, len(result.Evidence), allowed, corpus); !ok {
			t.Errorf("fallback point not grounded (%s): %q", reason, point.Detail)
		}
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
			return `{"regret_points":[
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
		t.Errorf("LLM must not be called without cards, calls=%d", result.LLMCalls)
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
	if len(result.Evidence) < minEvidenceCards || len(result.Evidence) > maxEvidenceCards {
		t.Fatalf("evidence = %d, want 6..10", len(result.Evidence))
	}
	for _, card := range result.Evidence {
		haystack := card.Title + "\x00" + card.Summary + "\x00" + card.ContentText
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
		"扫地机器人 后悔 踩坑":      true,
		"扫地机器人 缺点 劝退 真实体验": true,
		"扫地机器人 闲置 维护成本 翻车": true,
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

func itoa(value int) string {
	data, _ := json.Marshal(value)
	return string(data)
}

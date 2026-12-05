package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"fanzhesou/internal/model"
	"fanzhesou/internal/preprobe"
	"fanzhesou/internal/verify"
	"fanzhesou/internal/zhihu"
)

func addClarifyFeedback(t *testing.T, store *fakeStore) {
	t.Helper()
	err := store.AddFeedback(context.Background(), &model.Feedback{
		Topic:           "扫地机器人",
		DecisionSummary: "租房养猫想买扫地机器人",
		Verdict:         "regret_heavy",
		UsageDuration:   "3个月",
		ExitCostDetail:  "二手转卖折价，滚刷还要另买",
		ComplaintText:   "养猫后滚刷总缠毛，清理比想象中费时间，后悔没先确认门槛。",
	})
	if err != nil {
		t.Fatalf("seed feedback: %v", err)
	}
}

func TestClarifyPreprobeCachesZhihuAndReusesIt(t *testing.T) {
	store := newFakeStore()
	addClarifyFeedback(t, store)
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	client := newZhihuClient(t, zhihuFake, cache)
	llm := newFakeLLM(t, defaultLLMReply)
	svc := newService(t, store, cache, llm, client)
	decision := testDecision("想买一台扫地机器人，租房，家里有长毛猫")

	questions, meta, err := svc.ClarifyWithMeta(context.Background(), decision, "")
	if err != nil {
		t.Fatalf("ClarifyWithMeta: %v", err)
	}
	if len(questions) < 2 || len(questions) > 3 {
		t.Fatalf("questions = %d, want 2..3", len(questions))
	}
	if meta.Degraded {
		t.Error("healthy pre-probe must not be degraded")
	}
	if meta.Topic != "扫地机器人" {
		t.Errorf("topic = %q, want 扫地机器人", meta.Topic)
	}
	if got := zhihuFake.callCount(); got != 1 {
		t.Fatalf("zhihu calls = %d, want exactly 1 pre-probe search", got)
	}
	if got := client.Calls(); got != 1 {
		t.Fatalf("client.Calls = %d, want 1", got)
	}
	records := zhihuFake.recordsSnapshot()
	if len(records) != 1 || records[0].Path != "/api/v1/content/zhihu_search" {
		t.Fatalf("pre-probe only calls zhihu_search: %+v", records)
	}
	if !strings.Contains(records[0].Query, "扫地机器人") || !strings.Contains(records[0].Query, "后悔 劝退 踩坑") {
		t.Errorf("pre-probe query = %q", records[0].Query)
	}

	// Raw items are cached under the shared internal/preprobe key for Search.
	raw, ok, err := cache.Get(context.Background(), preprobe.Key(decision.DecisionText))
	if err != nil || !ok {
		t.Fatalf("preprobe cache missing: ok=%v err=%v", ok, err)
	}
	var cachedItems []zhihu.Item
	if err := json.Unmarshal(raw, &cachedItems); err != nil {
		t.Fatalf("preprobe cache is not []zhihu.Item: %v", err)
	}
	if len(cachedItems) == 0 {
		t.Fatal("preprobe cache must contain the real search items")
	}
	if strings.Contains(string(raw), "z-secret") {
		t.Error("preprobe cache leaked the zhihu secret")
	}

	userPrompt := llm.lastUser()
	if !strings.Contains(userPrompt, "<regret_signals>") {
		t.Errorf("clarify prompt missing regret signals block: %q", userPrompt)
	}
	if !strings.Contains(userPrompt, "养猫后滚刷总缠毛") {
		t.Errorf("clarify prompt missing real feedback complaint: %q", userPrompt)
	}
	if !strings.Contains(userPrompt, "买后后悔踩坑") && !strings.Contains(userPrompt, "后悔") {
		t.Errorf("clarify prompt missing real zhihu regret signal: %q", userPrompt)
	}
	if !strings.Contains(userPrompt, "标题：") {
		t.Errorf("clarify prompt missing real zhihu titles: %q", userPrompt)
	}
	if strings.Contains(userPrompt, "z-secret") {
		t.Error("zhihu secret leaked into clarify prompt")
	}

	// Second call must load the pre-probe cache and the clarify v3 cache: one
	// zhihu call total, one LLM call total.
	questions2, meta2, err := svc.ClarifyWithMeta(context.Background(), decision, "")
	if err != nil {
		t.Fatalf("cached ClarifyWithMeta: %v", err)
	}
	if len(questions2) < 2 {
		t.Fatalf("cached questions = %d", len(questions2))
	}
	if got := zhihuFake.callCount(); got != 1 {
		t.Errorf("second clarify spent extra zhihu quota: calls=%d", got)
	}
	if got := llm.callCount(); got != 2 {
		t.Errorf("second clarify missed clarify cache: llm calls=%d, want 2 (planner+clarify from first call)", got)
	}
	if !meta2.PreprobeCacheHit {
		t.Error("second clarify should report preprobe cache hit")
	}
}

func TestClarifyPreprobeTimeoutGracefulAndFeedbackGrounded(t *testing.T) {
	store := newFakeStore()
	addClarifyFeedback(t, store)
	cache := newFakeCache()

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(3 * time.Second):
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(slow.Close)
	client := zhihu.New(zhihu.Options{
		AccessSecret: "z-secret",
		BaseURL:      slow.URL,
		Cache:        cache,
		LocalLimit:   35,
	})
	llm := newFakeLLM(t, defaultLLMReply)
	svc := newService(t, store, cache, llm, client)
	decision := testDecision("租房养猫，想买一台扫地机器人")

	start := time.Now()
	questions, meta, err := svc.ClarifyWithMeta(context.Background(), decision, "")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("timeout ClarifyWithMeta: %v", err)
	}
	if elapsed > 2600*time.Millisecond {
		t.Fatalf("pre-probe %v exceeded the 1.8s budget by too much", elapsed)
	}
	if len(questions) < 2 {
		t.Fatalf("fallback questions = %d, want >=2", len(questions))
	}
	if !meta.Degraded {
		t.Error("timed-out zhihu pre-probe must be degraded")
	}
	userPrompt := llm.lastUser()
	if !strings.Contains(userPrompt, "养猫后滚刷总缠毛") {
		t.Errorf("timeout must continue with feedback signals: %q", userPrompt)
	}
	if strings.Contains(userPrompt, "z-secret") {
		t.Error("zhihu secret leaked into clarify prompt")
	}
	if len(verify.InvalidCitations(userPrompt, 99)) > 0 {
		t.Error("clarify prompt contains invalid citation markers")
	}
}

func TestClarifyPreprobeWithoutZhihuContinuesDegraded(t *testing.T) {
	store := newFakeStore()
	addClarifyFeedback(t, store)
	llm := newFakeLLM(t, defaultLLMReply)
	svc := newService(t, store, newFakeCache(), llm, nil)

	questions, meta, err := svc.ClarifyWithMeta(context.Background(), testDecision("租房养猫，想买扫地机器人"), "")
	if err != nil {
		t.Fatalf("ClarifyWithMeta without zhihu: %v", err)
	}
	if len(questions) < 2 {
		t.Fatalf("questions = %d", len(questions))
	}
	if !meta.Degraded {
		t.Error("missing zhihu credentials must be degraded")
	}
	if !strings.Contains(llm.lastUser(), "养猫后滚刷总缠毛") {
		t.Errorf("feedback signals missing without zhihu: %q", llm.lastUser())
	}
}

func TestClarifyDemoModeStillCachesPreprobeForSearch(t *testing.T) {
	store := newFakeStore()
	addClarifyFeedback(t, store)
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	client := newZhihuClient(t, zhihuFake, cache)
	svc := New(Deps{
		Store:             store,
		Cache:             cache,
		Zhihu:             client,
		AllowDemoFallback: true,
	})
	decision := testDecision("租房养猫，想买一台扫地机器人")
	questions, err := svc.Clarify(context.Background(), decision, "")
	if err != nil {
		t.Fatalf("demo Clarify: %v", err)
	}
	if len(questions) < 2 {
		t.Fatalf("demo questions = %d", len(questions))
	}
	if got := zhihuFake.callCount(); got != 1 {
		t.Fatalf("demo pre-probe zhihu calls = %d, want 1", got)
	}
	if _, ok, _ := cache.Get(context.Background(), preprobe.Key(decision.DecisionText)); !ok {
		t.Fatal("demo pre-probe did not cache raw items for Search")
	}
}

func TestBuildRegretSignalsCapsCommentsAndLength(t *testing.T) {
	items := []zhihu.Item{
		{
			Title:       "<em>扫地机器人</em> 买后后悔",
			ContentText: "<p>买回来用不了几次就闲置。</p><p>清理也很麻烦。</p>",
			VoteUpCount: 500,
			Comments:    []string{"评论一", "评论二", "评论三", "评论四"},
		},
		{Title: "第二篇劝退", ContentText: "维护成本高。", VoteUpCount: 100},
	}
	feedback := []model.Feedback{
		{Topic: "扫地机器人", ComplaintText: "养猫后滚刷缠毛，后悔没先确认门槛。"},
	}
	signals := buildRegretSignals(items, feedback)
	if signals == "" {
		t.Fatal("signals must not be empty")
	}
	if !strings.Contains(signals, "买后后悔") {
		t.Errorf("title missing from signals: %q", signals)
	}
	if !strings.Contains(signals, "闲置") {
		t.Errorf("body snippet missing from signals: %q", signals)
	}
	if !strings.Contains(signals, "评论一") || !strings.Contains(signals, "评论二") || !strings.Contains(signals, "评论三") {
		t.Errorf("first three comments missing from signals: %q", signals)
	}
	if strings.Contains(signals, "评论四") {
		t.Errorf("signals must cap at three comments: %q", signals)
	}
	if strings.Contains(signals, "<em>") || strings.Contains(signals, "<p>") {
		t.Errorf("signals must strip HTML: %q", signals)
	}
	if !strings.Contains(signals, "同主题反馈") || !strings.Contains(signals, "养猫后滚刷缠毛") {
		t.Errorf("feedback complaint missing from signals: %q", signals)
	}
	if len([]rune(signals)) > preprobeSignalLimit {
		t.Errorf("signals = %d runes, want <= %d", len([]rune(signals)), preprobeSignalLimit)
	}
}

func TestPreprobeCoreTopicForAcceptanceDomains(t *testing.T) {
	cases := map[string]string{
		"想买一台扫地机器人，租房养猫":     "扫地机器人",
		"想买N卡还是A卡，主要跑CUDA训练": "显卡",
		"想换机箱和850W电源带4090":   "电脑电源 机箱",
		"要不要预购GTA6，怕发售跳票":    "GTA6",
	}
	for text, want := range cases {
		if got := preprobeCoreTopic(text); got != want {
			t.Errorf("preprobeCoreTopic(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestClarifyPromptAndExampleAreDomainSpecific(t *testing.T) {
	for _, want := range []string{"<regret_signals>", "CUDA", "扫地机器人", "门槛", "未发售", "电源"} {
		if !strings.Contains(clarifySystemPrompt, want) {
			t.Errorf("clarifySystemPrompt missing %q", want)
		}
	}
	for _, want := range []string{"CUDA/AI训练", "扫地机器人", "猫狗掉毛"} {
		if !strings.Contains(clarifyExample, want) {
			t.Errorf("clarifyExample missing %q", want)
		}
	}
}

func TestDomainFallbackQuestionsForAcceptanceCases(t *testing.T) {
	for _, text := range []string{
		"想买N卡还是A卡，主要玩GTA6",
		"租房养猫，想买扫地机器人",
		"想换机箱和850W电源",
	} {
		questions := validateQuestions(domainFallbackQuestions(text, ""), text)
		if len(questions) != 3 {
			t.Fatalf("%q domain fallback questions = %d, want 3", text, len(questions))
		}
		for _, question := range questions {
			if verify.ContainsAISlop(question.Text) || identityQuestionRE.MatchString(question.Text) {
				t.Errorf("%q blocked question: %q", text, question.Text)
			}
			if len(question.Chips) < 3 || len(question.Chips) > 4 {
				t.Errorf("%q chips = %v", text, question.Chips)
			}
		}
	}
}

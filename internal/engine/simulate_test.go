package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"fanzhesou/internal/gateway"
	"fanzhesou/internal/model"
	"fanzhesou/internal/verify"
)

const compareCorrectionReply = "电源这块可以划掉，850W 够用就不用再纠结。剩下是机箱长度，有些非公版卡偏长，装不进去只能换箱 [1]。这个先量清楚再决定。"

func agentReply(reply string, suggestions ...string) string {
	if len(suggestions) == 0 {
		suggestions = []string{"那这个坑我能避开吗？", "展开说说这一条", "电源我查过够用"}
	}
	return marshalAgentReply(reply, suggestions, []int{1})
}

func agentReplyWithoutSuggestions(reply string) string {
	return marshalAgentReply(reply, nil, []int{1})
}

func marshalAgentReply(reply string, suggestions []string, citations []int) string {
	payload := map[string]any{"reply": reply}
	if suggestions != nil {
		payload["suggestions"] = suggestions
	}
	if citations != nil {
		payload["citations"] = citations
	}
	data, _ := json.Marshal(payload)
	return string(data)
}

func lengthReply(n int) string {
	seed := []rune("先把最坏的结果算清楚，再决定要不要现在买。")
	if n <= 0 {
		return ""
	}
	out := make([]rune, 0, n+len(seed))
	for len(out) < n {
		out = append(out, seed...)
	}
	return string(out[:n])
}

func llmUserAt(llm *fakeLLM, index int) string {
	llm.mu.Lock()
	defer llm.mu.Unlock()
	if index < 0 || index >= len(llm.users) {
		return ""
	}
	return llm.users[index]
}

func testCompareResult() model.SearchResult {
	return model.SearchResult{
		Mode:       "compare",
		CoreEntity: "显卡",
		Options: []model.DecisionOption{
			{Label: "A卡", Expanded: "AMD Radeon 显卡"},
			{Label: "N卡", Expanded: "英伟达 NVIDIA RTX 显卡"},
		},
		Evidence: sampleCards(),
		RegretPoints: []model.RegretPoint{
			{
				ID: "p1", Option: "N卡", Title: "电源接口不够",
				Detail: "原句提到供电接口没插紧会烧 [1]。", Citations: []int{1},
				SupportReason: "原句描述了供电接口翻车", UserMatch: "avoided", MatchReason: "你确认电源850W够用",
			},
			{
				ID: "p2", Option: "A卡", Title: "掉驱动",
				Detail: "有人从 2023 到 2024 的驱动全试过，照样掉 [2]。", Citations: []int{2},
				SupportReason: "原句描述了掉驱动", UserMatch: "hit", MatchReason: "你主要玩光追 3A",
			},
		},
		OptionRegrets: []model.OptionRegret{
			{
				Option: model.DecisionOption{Label: "A卡"},
				RegretCost: model.ExitCost{
					Money: "二手折价约800元", Time: "处理周期约2周", Effort: "清洁打包挂二手",
					Notes:         "来自公开讨论，个体差异大",
					MoneyEvidence: &model.CostEvidence{UserMatch: "uncertain", MatchReason: "没有公开价格"},
				},
			},
			{
				Option: model.DecisionOption{Label: "N卡"},
				RegretCost: model.ExitCost{
					Money: "同价位溢价", Time: "等货约1周", Effort: "自己装机",
				},
			},
		},
		ExitCost: model.ExitCost{
			Money: "总代价约800元", Time: "两周", Effort: "自己折腾", Notes: "个体差异很大",
		},
	}
}

func TestBuildAgentUserPromptCarriesV04Context(t *testing.T) {
	decision := testDecision("我想买一块显卡打游戏，我买A卡还是N卡")
	decision.AnswersJSON = `[{"question_id":"q2","chip":"电源850W够用","extra":"机箱限长350mm"}]`
	result := testCompareResult()
	history := []model.SimMessage{
		{Role: "user", Content: "我主要玩光追 3A", Round: 1},
		{Role: "future_self", Content: "光追这块 N 卡省心，但同价位显存少 [2]。", Round: 1},
	}
	prompt := buildAgentUserPrompt(decision, result, history, "电源查过了，850W够用，别再说电源。我就想买新卡。", 2)

	for _, want := range []string{
		"<decision>我想买一块显卡打游戏，我买A卡还是N卡</decision>",
		"【决策模式】\ncompare / 显卡",
		"选项：A卡（AMD Radeon 显卡）；N卡（英伟达 NVIDIA RTX 显卡）；",
		"电源850W够用",
		"机箱限长350mm",
		"【已核验后悔点（含用户匹配）】",
		"依据=原句描述了供电接口翻车",
		"匹配=avoided（你确认电源850W够用）",
		"匹配=hit（你主要玩光追 3A）",
		"钱=二手折价约800元",
		"时间=处理周期约2周",
		"折腾=清洁打包挂二手",
		"备注：来自公开讨论，个体差异大",
		"钱匹配=uncertain（没有公开价格）",
		"【最小证据卡片】",
		"原句=有用户说买回来两周就闲置",
		"【完整对话历史】",
		"我主要玩光追 3A",
		"这是第2轮，最多10轮",
		"明确划掉，不要复读",
		"这是二选一",
		"用户已经排除的条件不要再当成风险提",
		"回答不必以问句结尾",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("simulate prompt missing %q:\n%s", want, prompt)
		}
	}
	for _, forbidden := range []string{"第3轮", "60-140", "60–140", "最后一个字符必须是", "必须有问号", "必须用问号"} {
		if strings.Contains(prompt, forbidden) {
			t.Errorf("simulate prompt still contains legacy rule %q:\n%s", forbidden, prompt)
		}
	}
}

func TestSimulateCompareCorrectionAcknowledgesExcludedPower(t *testing.T) {
	store := newFakeStore()
	store.setMessages([]model.SimMessage{
		{Role: "user", Content: "我主要玩光追 3A", Round: 1},
		{Role: "future_self", Content: "光追这块 N 卡省心，但同价位显存少 [2]。", Round: 1},
	})
	llm := newFakeLLM(t, func(system, user string) string {
		if !strings.Contains(system, "未来自我 Agent") {
			return defaultLLMReply(system, user)
		}
		return agentReply(compareCorrectionReply, "机箱限长我查一下", "那就选短卡版本")
	})
	svc := newService(t, store, newFakeCache(), llm, nil)
	decision := testDecision("我想买一块显卡打游戏，我买A卡还是N卡")
	message := "电源查过了，850W够用，别再说电源。我就想买新卡。"

	reply, citations, suggestions, err := svc.Simulate(context.Background(), decision, testCompareResult(), message, 2, "")
	if err != nil {
		t.Fatalf("Simulate: %v", err)
	}
	if reply != compareCorrectionReply {
		t.Fatalf("reply changed:\n got: %q\nwant: %q", reply, compareCorrectionReply)
	}
	if !strings.Contains(reply, "划掉") || !strings.Contains(reply, "机箱") {
		t.Fatalf("reply did not acknowledge the exclusion and move on: %q", reply)
	}
	for _, repeated := range []string{"电源不够", "换电源", "再查电源", "电源接口不够"} {
		if strings.Contains(reply, repeated) {
			t.Fatalf("reply repeated the excluded power risk %q: %q", repeated, reply)
		}
	}
	if len(citations) != 1 || citations[0] != 1 {
		t.Fatalf("citations = %v, want [1]", citations)
	}
	if len(suggestions) != 2 {
		t.Fatalf("suggestions = %v, want 2", suggestions)
	}

	prompt := llm.lastUser()
	for _, want := range []string{
		"【决策模式】\ncompare / 显卡",
		"选项：A卡",
		"匹配=avoided（你确认电源850W够用）",
		message,
		"这是第2轮，最多10轮",
		"这是二选一",
		"明确划掉，不要复读",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("compare-correction prompt missing %q:\n%s", want, prompt)
		}
	}
	if got := strings.Count(prompt, message); got != 1 {
		t.Fatalf("current message appears %d times in prompt, want 1 (history must stop before this round)", got)
	}
}

func TestSimulateRetainsTenRoundsOfHistory(t *testing.T) {
	store := newFakeStore()
	messages := make([]model.SimMessage, 0, 19)
	for round := 1; round <= 9; round++ {
		messages = append(messages,
			model.SimMessage{Role: "user", Content: fmt.Sprintf("第%d轮用户问题", round), Round: round},
			model.SimMessage{Role: "future_self", Content: fmt.Sprintf("第%d轮未来回复", round), Round: round},
		)
	}
	messages = append(messages, model.SimMessage{Role: "user", Content: "第10轮当前消息", Round: 10})
	store.setMessages(messages)

	llm := newFakeLLM(t, func(system, user string) string {
		if !strings.Contains(system, "未来自我 Agent") {
			return defaultLLMReply(system, user)
		}
		return agentReply("这轮先不重复以前的坑。机箱长度和显卡供电接口还没确认 [1]。先量一下机箱再决定。", "机箱限长我查一下", "供电接口我看看")
	})
	svc := newService(t, store, newFakeCache(), llm, nil)
	decision := testDecision("我想买一块显卡打游戏，我买A卡还是N卡")

	if _, _, _, err := svc.Simulate(context.Background(), decision, testCompareResult(), "第10轮当前消息", 10, ""); err != nil {
		t.Fatalf("Simulate round 10: %v", err)
	}
	prompt := llm.lastUser()
	for _, want := range []string{
		"第1轮用户问题", "第1轮未来回复",
		"第9轮用户问题", "第9轮未来回复",
		"第10轮当前消息",
		"这是第10轮，最多10轮",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("history prompt missing %q:\n%s", want, prompt)
		}
	}
	if got := strings.Count(prompt, "第10轮当前消息"); got != 1 {
		t.Fatalf("current round message appears %d times in prompt, want 1", got)
	}
	if got := strings.Count(prompt, "用户（第"); got != 9 {
		t.Fatalf("prompt has %d history user lines, want 9 (server pre-saved current round must be filtered):\n%s", got, prompt)
	}
	if got := strings.Count(prompt, "未来的我（第"); got != 9 {
		t.Fatalf("prompt has %d history future-self lines, want 9:\n%s", got, prompt)
	}
}

func TestSanitizeHistoryKeepsFullTenRounds(t *testing.T) {
	history := make([]model.SimMessage, 0, 20)
	for round := 1; round <= maxAgentRounds; round++ {
		history = append(history,
			model.SimMessage{Role: "user", Content: fmt.Sprintf("u%d", round), Round: round},
			model.SimMessage{Role: "future_self", Content: fmt.Sprintf("f%d", round), Round: round},
		)
	}
	if got := len(sanitizeHistory(history)); got != 20 {
		t.Fatalf("sanitizeHistory kept %d messages, want 20 (ten full rounds)", got)
	}
	prior := historyBeforeRound(sanitizeHistory(history), 10)
	if got := len(prior); got != 18 {
		t.Fatalf("historyBeforeRound(round=10) kept %d messages, want 18", got)
	}
}

func TestSimulateRepairsInvalidCitations(t *testing.T) {
	store := newFakeStore()
	llm := newFakeLLM(t, func(system, user string) string {
		if !strings.Contains(system, "未来自我 Agent") {
			return defaultLLMReply(system, user)
		}
		return marshalAgentReply(
			"电源接口和机箱长度都得先确认 [1]［99］[0]；掉驱动 [2] 也真实存在。先把最坏的结果算清楚再决定。",
			[]string{"电源这块划掉", "机箱限长我查一下"},
			[]int{99},
		)
	})
	svc := newService(t, store, newFakeCache(), llm, nil)
	decision := testDecision("我想买一块显卡打游戏，我买A卡还是N卡")

	reply, citations, _, err := svc.Simulate(context.Background(), decision, testCompareResult(), "电源查过了", 1, "")
	if err != nil {
		t.Fatalf("Simulate: %v", err)
	}
	for _, bad := range []string{"[99]", "［99］", "[0]"} {
		if strings.Contains(reply, bad) {
			t.Fatalf("out-of-range citation %q not removed: %q", bad, reply)
		}
	}
	if !strings.Contains(reply, "[1]") || !strings.Contains(reply, "[2]") {
		t.Fatalf("valid citations were dropped: %q", reply)
	}
	if len(verify.InvalidCitations(reply, len(testCompareResult().Evidence))) != 0 {
		t.Fatalf("reply still has invalid citations: %q", reply)
	}
	if len(citations) != 2 || citations[0] != 1 || citations[1] != 2 {
		t.Fatalf("citations = %v, want [1 2]", citations)
	}
}

func TestSimulateRepairsCitationBeforeLengthCheck(t *testing.T) {
	store := newFakeStore()
	calls := 0
	llm := newFakeLLM(t, func(system, user string) string {
		if !strings.Contains(system, "未来自我 Agent") {
			return defaultLLMReply(system, user)
		}
		calls++
		if calls == 1 {
			// 25 runes before repair, 21 after the invalid marker is removed.
			return agentReply(strings.Repeat("好", 21) + "[99]")
		}
		return agentReply(compareCorrectionReply)
	})
	svc := newService(t, store, newFakeCache(), llm, nil)
	decision := testDecision("我想买一块显卡打游戏，我买A卡还是N卡")

	reply, _, _, err := svc.Simulate(context.Background(), decision, testCompareResult(), "电源查过了", 1, "")
	if err != nil {
		t.Fatalf("Simulate: %v", err)
	}
	if calls != 2 {
		t.Fatalf("LLM calls = %d, want 2 (repair shortened the reply below 25)", calls)
	}
	if reply != compareCorrectionReply {
		t.Fatalf("reply = %q, want rewritten reply %q", reply, compareCorrectionReply)
	}
	if !strings.Contains(llmUserAt(llm, 1), "回复长度 21") {
		t.Fatalf("retry prompt did not explain the repaired length:\n%s", llmUserAt(llm, 1))
	}
}

func TestSimulateMalformedJSONIsNeverReturnedAsDialogue(t *testing.T) {
	store := newFakeStore()
	calls := 0
	llm := newFakeLLM(t, func(system, user string) string {
		if !strings.Contains(system, "未来自我 Agent") {
			return defaultLLMReply(system, user)
		}
		calls++
		return `{这不是合法 JSON，只是一段被截断的模型输出`
	})
	svc := newService(t, store, newFakeCache(), llm, nil)
	decision := testDecision("我想买一块显卡打游戏，我买A卡还是N卡")

	reply, citations, suggestions, err := svc.Simulate(context.Background(), decision, testCompareResult(), "电源查过了", 1, "")
	if !errors.Is(err, ErrSimulationBlocked) {
		t.Fatalf("error = %v, want ErrSimulationBlocked", err)
	}
	if calls != 2 {
		t.Fatalf("LLM calls = %d, want exactly 2", calls)
	}
	if reply != "" || citations != nil || suggestions != nil {
		t.Fatalf("malformed JSON leaked as dialogue: reply=%q citations=%v suggestions=%v", reply, citations, suggestions)
	}
}

func TestSimulateRetriesOnceOnSlopThenSucceeds(t *testing.T) {
	store := newFakeStore()
	calls := 0
	llm := newFakeLLM(t, func(system, user string) string {
		if !strings.Contains(system, "未来自我 Agent") {
			return defaultLLMReply(system, user)
		}
		calls++
		if calls == 1 {
			return agentReply("你真正在意的是预算，先别纠结，写下来就好了。这段话故意触发治疗师腔。")
		}
		return agentReply(compareCorrectionReply, "机箱限长我查一下", "那就选短卡版本")
	})
	svc := newService(t, store, newFakeCache(), llm, nil)
	decision := testDecision("我想买一块显卡打游戏，我买A卡还是N卡")

	reply, _, _, err := svc.Simulate(context.Background(), decision, testCompareResult(), "预算已经定了", 1, "")
	if err != nil {
		t.Fatalf("Simulate: %v", err)
	}
	if calls != 2 {
		t.Fatalf("LLM calls = %d, want 2 (one silent retry)", calls)
	}
	if verify.ContainsAISlop(reply) {
		t.Fatalf("reply still has slop: %q", reply)
	}
	if !strings.Contains(llmUserAt(llm, 1), "命中 AI 味黑名单") {
		t.Fatalf("retry prompt did not include the block reason:\n%s", llmUserAt(llm, 1))
	}
	if !strings.Contains(llmUserAt(llm, 1), "<rejected_reply>") {
		t.Fatalf("retry prompt did not include the rejected material:\n%s", llmUserAt(llm, 1))
	}
}

func TestSimulateBlocksAfterOneSlopRewrite(t *testing.T) {
	store := newFakeStore()
	calls := 0
	llm := newFakeLLM(t, func(system, user string) string {
		if !strings.Contains(system, "未来自我 Agent") {
			return defaultLLMReply(system, user)
		}
		calls++
		if calls == 1 {
			return agentReply("你真正在意的是预算，先别纠结，写下来就好了。这段话故意触发治疗师腔。")
		}
		return agentReply("你真正在意的是预算，先别纠结。")
	})
	svc := newService(t, store, newFakeCache(), llm, nil)
	decision := testDecision("我想买一块显卡打游戏，我买A卡还是N卡")

	reply, citations, suggestions, err := svc.Simulate(context.Background(), decision, testCompareResult(), "预算已经定了", 1, "")
	if !errors.Is(err, ErrSimulationBlocked) {
		t.Fatalf("error = %v, want ErrSimulationBlocked", err)
	}
	if calls != 2 {
		t.Fatalf("LLM calls = %d, want exactly 2 (one rewrite attempt)", calls)
	}
	if reply != "" || citations != nil || suggestions != nil {
		t.Fatalf("blocked path leaked output: reply=%q citations=%v suggestions=%v", reply, citations, suggestions)
	}
}

func TestSimulateReturnsHonestErrorInsteadOfTemplate(t *testing.T) {
	store := newFakeStore()
	llm := newFakeLLM(t, func(system, user string) string {
		if !strings.Contains(system, "未来自我 Agent") {
			return defaultLLMReply(system, user)
		}
		return agentReply("你真正在意的是预算，先别纠结。")
	})
	svc := newService(t, store, newFakeCache(), llm, nil)
	decision := testDecision("我想买一块显卡打游戏，我买A卡还是N卡")

	reply, citations, suggestions, err := svc.Simulate(context.Background(), decision, testCompareResult(), "预算已经定了", 1, "")
	if !errors.Is(err, ErrSimulationBlocked) {
		t.Fatalf("error = %v, want ErrSimulationBlocked", err)
	}
	if reply != "" || citations != nil || suggestions != nil {
		t.Fatalf("template fallback leaked: reply=%q citations=%v suggestions=%v", reply, citations, suggestions)
	}
}

func TestSimulateNoKeyIsHonestUnavailable(t *testing.T) {
	// AllowDemoFallback must not resurrect an old template in the free-form Agent.
	svc := New(Deps{Store: newFakeStore(), AllowDemoFallback: true})
	decision := testDecision("要不要买一台扫地机器人")
	result := model.SearchResult{Evidence: sampleCards()}
	reply, citations, suggestions, err := svc.Simulate(context.Background(), decision, result, "要不要买", 1, "")
	if !errors.Is(err, ErrLLMUnavailable) {
		t.Fatalf("error = %v, want ErrLLMUnavailable", err)
	}
	if reply != "" || citations != nil || suggestions != nil {
		t.Fatalf("no-key path returned fake dialogue: reply=%q citations=%v suggestions=%v", reply, citations, suggestions)
	}
}

type errorProvider struct {
	mu    sync.Mutex
	calls int
	err   error
}

func (p *errorProvider) Analyze(context.Context, string, string, string) (gateway.AnalysisResponse, gateway.Usage, error) {
	p.mu.Lock()
	p.calls++
	p.mu.Unlock()
	return gateway.AnalysisResponse{}, gateway.Usage{}, p.err
}

func (p *errorProvider) Stream(context.Context, string, string, string) (gateway.StreamReader, error) {
	return nil, errors.New("stream is not used by Simulate")
}

func (p *errorProvider) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func TestSimulateProviderErrorReturnsHonestError(t *testing.T) {
	wantErr := errors.New("upstream unavailable")
	provider := &errorProvider{err: wantErr}
	svc := New(Deps{Store: newFakeStore(), Provider: provider, AllowDemoFallback: true})
	decision := testDecision("我想买一块显卡打游戏，我买A卡还是N卡")

	reply, citations, suggestions, err := svc.Simulate(context.Background(), decision, testCompareResult(), "电源查过了", 1, "")
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want %v", err, wantErr)
	}
	if reply != "" || citations != nil || suggestions != nil {
		t.Fatalf("provider error leaked fake dialogue: reply=%q citations=%v suggestions=%v", reply, citations, suggestions)
	}
	if got := provider.callCount(); got != 1 {
		t.Fatalf("provider calls = %d, want 1 (no retry on transport error)", got)
	}
}

func TestSimulateEnforcesLengthWithoutTruncation(t *testing.T) {
	decision := testDecision("我想买一块显卡打游戏，我买A卡还是N卡")
	result := testCompareResult()

	t.Run("exact max is returned verbatim", func(t *testing.T) {
		want := lengthReply(maxAgentReplyRunes)
		llm := newFakeLLM(t, func(system, user string) string {
			if !strings.Contains(system, "未来自我 Agent") {
				return defaultLLMReply(system, user)
			}
			return agentReply(want)
		})
		svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)
		reply, _, _, err := svc.Simulate(context.Background(), decision, result, "电源查过了", 1, "")
		if err != nil {
			t.Fatalf("Simulate: %v", err)
		}
		if reply != want {
			t.Fatalf("reply was altered: got %d runes, want %d", len([]rune(reply)), len([]rune(want)))
		}
		if strings.Contains(reply, "…") || strings.Contains(reply, "...") {
			t.Fatalf("reply was truncated with an ellipsis: %q", reply)
		}
	})

	t.Run("overlong is rewritten once to exact max", func(t *testing.T) {
		want := lengthReply(maxAgentReplyRunes)
		calls := 0
		llm := newFakeLLM(t, func(system, user string) string {
			if !strings.Contains(system, "未来自我 Agent") {
				return defaultLLMReply(system, user)
			}
			calls++
			if calls == 1 {
				return agentReply(lengthReply(maxAgentReplyRunes + 1))
			}
			return agentReply(want)
		})
		svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)
		reply, _, _, err := svc.Simulate(context.Background(), decision, result, "电源查过了", 1, "")
		if err != nil {
			t.Fatalf("Simulate: %v", err)
		}
		if calls != 2 {
			t.Fatalf("LLM calls = %d, want 2", calls)
		}
		if reply != want || len([]rune(reply)) != maxAgentReplyRunes {
			t.Fatalf("reply length = %d, want %d verbatim", len([]rune(reply)), maxAgentReplyRunes)
		}
	})

	t.Run("overlong twice is blocked", func(t *testing.T) {
		calls := 0
		llm := newFakeLLM(t, func(system, user string) string {
			if !strings.Contains(system, "未来自我 Agent") {
				return defaultLLMReply(system, user)
			}
			calls++
			return agentReply(lengthReply(maxAgentReplyRunes + 1))
		})
		svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)
		reply, _, _, err := svc.Simulate(context.Background(), decision, result, "电源查过了", 1, "")
		if !errors.Is(err, ErrSimulationBlocked) {
			t.Fatalf("error = %v, want ErrSimulationBlocked", err)
		}
		if calls != 2 {
			t.Fatalf("LLM calls = %d, want exactly 2", calls)
		}
		if reply != "" {
			t.Fatalf("blocked overlong reply leaked: %q", reply)
		}
	})

	t.Run("too short twice is blocked", func(t *testing.T) {
		calls := 0
		llm := newFakeLLM(t, func(system, user string) string {
			if !strings.Contains(system, "未来自我 Agent") {
				return defaultLLMReply(system, user)
			}
			calls++
			return agentReply(lengthReply(minAgentReplyRunes - 1))
		})
		svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)
		reply, _, _, err := svc.Simulate(context.Background(), decision, result, "电源查过了", 1, "")
		if !errors.Is(err, ErrSimulationBlocked) {
			t.Fatalf("error = %v, want ErrSimulationBlocked", err)
		}
		if calls != 2 {
			t.Fatalf("LLM calls = %d, want exactly 2", calls)
		}
		if reply != "" {
			t.Fatalf("blocked short reply leaked: %q", reply)
		}
	})
}

func TestSimulateSuggestionsAreValidatedAndToppedUp(t *testing.T) {
	decision := testDecision("我想买一块显卡打游戏，我买A卡还是N卡")
	result := testCompareResult()

	t.Run("partial model chips are topped up from evidence", func(t *testing.T) {
		llm := newFakeLLM(t, func(system, user string) string {
			if !strings.Contains(system, "未来自我 Agent") {
				return defaultLLMReply(system, user)
			}
			return agentReply(compareCorrectionReply, "好", strings.Repeat("超长建议", 7), "你真正在意的是预算")
		})
		svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)
		_, _, suggestions, err := svc.Simulate(context.Background(), decision, result, "电源查过了", 1, "")
		if err != nil {
			t.Fatalf("Simulate: %v", err)
		}
		if len(suggestions) != 3 {
			t.Fatalf("suggestions = %v, want 3", suggestions)
		}
		if suggestions[0] != "好" {
			t.Fatalf("suggestions = %v, want the valid model chip first", suggestions)
		}
		foundDerived := false
		for _, suggestion := range suggestions {
			if len([]rune(suggestion)) > maxSuggestionRunes || verify.ContainsAISlop(suggestion) || strings.ContainsAny(suggestion, "\r\n\t") {
				t.Fatalf("invalid suggestion survived: %q", suggestion)
			}
			if strings.Contains(suggestion, "选A卡") || strings.Contains(suggestion, "选N卡") {
				foundDerived = true
			}
		}
		if !foundDerived {
			t.Fatalf("suggestions were not derived from the compare options: %v", suggestions)
		}
	})

	t.Run("model chips are capped at three", func(t *testing.T) {
		llm := newFakeLLM(t, func(system, user string) string {
			if !strings.Contains(system, "未来自我 Agent") {
				return defaultLLMReply(system, user)
			}
			return agentReply(compareCorrectionReply, "一", "二", "三", "四")
		})
		svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)
		_, _, suggestions, err := svc.Simulate(context.Background(), decision, result, "电源查过了", 1, "")
		if err != nil {
			t.Fatalf("Simulate: %v", err)
		}
		if len(suggestions) != 3 {
			t.Fatalf("suggestions = %v, want 3", suggestions)
		}
	})

	t.Run("omitted suggestions are derived, not scripted", func(t *testing.T) {
		llm := newFakeLLM(t, func(system, user string) string {
			if !strings.Contains(system, "未来自我 Agent") {
				return defaultLLMReply(system, user)
			}
			return agentReplyWithoutSuggestions(compareCorrectionReply)
		})
		svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)
		_, _, suggestions, err := svc.Simulate(context.Background(), decision, result, "电源查过了", 1, "")
		if err != nil {
			t.Fatalf("Simulate: %v", err)
		}
		if len(suggestions) != 3 {
			t.Fatalf("suggestions = %v, want 3 derived chips", suggestions)
		}
		for _, suggestion := range suggestions {
			if strings.Contains(suggestion, "我半年前") || strings.Contains(suggestion, "先别纠结") {
				t.Fatalf("scripted persona chip leaked: %q", suggestion)
			}
		}
	})
}

func TestDynamicSuggestionsDeriveFromResult(t *testing.T) {
	compareChips := dynamicSuggestions(testCompareResult(), "我主要玩光追")
	if len(compareChips) != 3 {
		t.Fatalf("compare chips = %v, want 3", compareChips)
	}
	if compareChips[0] != "选A卡最怕什么？" || compareChips[1] != "选N卡最怕什么？" {
		t.Fatalf("compare chips did not derive from option labels: %v", compareChips)
	}
	if !strings.Contains(compareChips[2], "电源接口不够") {
		t.Fatalf("compare chips did not derive from a regret point: %v", compareChips)
	}

	buyChips := dynamicSuggestions(model.SearchResult{
		Evidence:     sampleCards(),
		RegretPoints: []model.RegretPoint{{Title: "维护要持续花时间"}},
	}, "我怕买早掉价")
	if len(buyChips) < 2 || len(buyChips) > 3 {
		t.Fatalf("buy chips = %v, want 2..3", buyChips)
	}
	if !strings.Contains(buyChips[0], "维护要持续花时间") {
		t.Fatalf("buy chips did not derive from the regret point: %v", buyChips)
	}
	for _, chip := range append(compareChips, buyChips...) {
		if strings.Contains(chip, "我半年前") || strings.Contains(chip, "先别纠结") || verify.ContainsAISlop(chip) {
			t.Fatalf("dynamic chip looks like a dialogue script: %q", chip)
		}
	}
}

func TestSimulatePromptsHaveNoLegacyRules(t *testing.T) {
	prompts := simulateSystemPrompt + "\n" + simulateExample
	for _, forbidden := range []string{
		"三年后的自己", "fallbackSimReply", "60-140", "60–140",
		"第3轮", "三轮", "3轮", "3 轮", "最后一个字符必须是", "必须有问号", "必须用问号",
	} {
		if strings.Contains(prompts, forbidden) {
			t.Errorf("simulate prompt still contains legacy content %q", forbidden)
		}
	}
	for _, want := range []string{"未来自我 Agent", "25-260", "2-3 个", "compare", "不要每轮追问", "严禁复读", "回答可以是陈述"} {
		if !strings.Contains(prompts, want) {
			t.Errorf("simulate prompt missing v0.4 rule %q", want)
		}
	}
}

func TestRepairBlockedReplyRemovesSlopWithoutThirdCall(t *testing.T) {
	result := model.SearchResult{Evidence: sampleCards()}
	raw := `{"reply":"行，那电源这块可以先划掉，850W 够用就别再纠结了。你还没排除的是机箱长度，5070 有些非公版很长，装不进去只能换箱 [1]。这个先量一下再决定。","suggestions":["机箱限长我查一下","那就选短卡版本"]}`
	reply, suggestions, ok := repairBlockedReply(raw, result)
	if !ok {
		t.Fatal("deterministic repair should salvage a reply whose only defect is filler")
	}
	if verify.ContainsAISlop(reply) {
		t.Fatalf("repaired reply still contains slop: %q", reply)
	}
	if strings.Contains(reply, "行，") {
		t.Fatalf("repaired reply kept the sentence-initial filler: %q", reply)
	}
	if len([]rune(reply)) < minAgentReplyRunes || len([]rune(reply)) > maxAgentReplyRunes {
		t.Fatalf("repaired reply length = %d", len([]rune(reply)))
	}
	citations := verify.ParseCitations(reply)
	if len(citations) != 1 || citations[0] != 1 {
		t.Fatalf("repaired citations = %v, want [1]", citations)
	}
	if len(suggestions) != 2 {
		t.Fatalf("repaired suggestions = %v, want 2", suggestions)
	}
}

func TestRepairBlockedReplyStillFailsClosed(t *testing.T) {
	result := model.SearchResult{Evidence: sampleCards()}
	for _, raw := range []string{
		`{"reply":"太短了"}`,
		`{"reply":"` + strings.Repeat("这段废话没有任何信息，只是把长度堆到超过上限。", 12) + `"}`,
		`{"reply":"","suggestions":[]}`,
	} {
		if reply, _, ok := repairBlockedReply(raw, result); ok {
			t.Fatalf("repair should fail closed for %q, got %q", raw, reply)
		}
	}
}

func TestSimulateRoundCapsAndValidation(t *testing.T) {
	svc := New(Deps{Store: newFakeStore(), AllowDemoFallback: true})
	decision := testDecision("要不要买一台扫地机器人")
	result := model.SearchResult{Evidence: sampleCards()}
	if _, _, _, err := svc.Simulate(context.Background(), nil, result, "要不要买", 1, ""); !errors.Is(err, ErrInvalidDecision) {
		t.Fatalf("nil decision error = %v", err)
	}
	if _, _, _, err := svc.Simulate(context.Background(), decision, model.SearchResult{}, "要不要买", 1, ""); !errors.Is(err, ErrNoEvidence) {
		t.Fatalf("no evidence error = %v", err)
	}
	if _, _, _, err := svc.Simulate(context.Background(), decision, result, "要不要买", 0, ""); !errors.Is(err, ErrInvalidRound) {
		t.Fatalf("round 0 error = %v", err)
	}
	if _, _, _, err := svc.Simulate(context.Background(), decision, result, "要不要买", 11, ""); !errors.Is(err, ErrInvalidRound) {
		t.Fatalf("round 11 error = %v", err)
	}
	if _, _, _, err := svc.Simulate(context.Background(), decision, result, "   ", 1, ""); !errors.Is(err, ErrInvalidMessage) {
		t.Fatalf("empty message error = %v", err)
	}
}

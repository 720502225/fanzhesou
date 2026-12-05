package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"fanzhesou/internal/model"
	"fanzhesou/internal/verify"
)

func v03AnswersJSON() string {
	return `[{"question_id":"q1","chip":"租房不方便","extra":"只能放阳台"},{"question_id":"q2","chip":"家里有长毛猫","extra":"掉毛多"}]`
}

func v03Result() model.SearchResult {
	return model.SearchResult{
		Evidence: sampleCards(),
		RegretPoints: []model.RegretPoint{
			{Title: "闲置比想象中快", Detail: "买回来两周就闲置，转手还要折价 [1]。", Citations: []int{1}},
			{Title: "维护要持续花时间", Detail: "清理和耗材更换比下单前预估的麻烦 [2]。", Citations: []int{2}},
		},
		ExitCost: model.ExitCost{
			Money:  "二手折价约800元",
			Time:   "处理周期约2周",
			Effort: "清洁打包挂二手",
			Notes:  "来自公开讨论，个体差异大",
		},
	}
}

func validSimulationReply(round int) string {
	switch round {
	case 2:
		return "你说想先租一台试试，我当年也这么想。可维护和清理比想象中占时间 [2]。还有转手折价这笔账 [1]。我当时也这样想过。如果只试一个月，你打算怎么处理耗材和清洁？"
	case 3:
		return "我半年前也做了同样的选择。现在最直接的成本是清理和耗材，每周都要花时间 [2]。如果三个月内你确实用不上，就别急着开始；接不住这个成本，就先按最坏情况准备。"
	default:
		return "我半年前也觉得自己每周都会用。真买回来，清理和耗材比想象中费时间 [2]。你说你租房、地方不大，这确实是个现实问题。你算过每次清理要花多久吗？"
	}
}

func v03SimResponder(system, user string) string {
	if !strings.Contains(system, "未来自己") {
		return defaultLLMReply(system, user)
	}
	round := 1
	if strings.Contains(user, "这是第2轮") {
		round = 2
	} else if strings.Contains(user, "这是第3轮") {
		round = 3
	}
	data, _ := json.Marshal(map[string]any{
		"reply":     validSimulationReply(round),
		"citations": []int{1, 2},
	})
	return string(data)
}

func TestBuildSimulateUserPromptIncludesEveryGroundedInput(t *testing.T) {
	decision := testDecision("要不要买一台扫地机器人")
	decision.AnswersJSON = v03AnswersJSON()
	result := v03Result()
	history := []model.SimMessage{
		{Role: "user", Content: "我担心租的房子放不下", Round: 1},
		{Role: "future_self", Content: "我也担心过，后来发现占地是问题 [1]。", Round: 1},
	}
	prompt := buildSimulateUserPrompt(decision, result, history, "那我要不要先租一台", 2)

	for _, want := range []string{
		"租房不方便",      // clarify chip
		"只能放阳台",      // clarify extra
		"闲置比想象中快",    // regret title
		"买回来两周就闲置",   // regret detail
		"二手折价约800元",  // exit cost money
		"处理周期约2周",    // exit cost time
		"清洁打包挂二手",    // exit cost effort
		"买回来就吃灰",     // evidence card title
		"我担心租的房子放不下", // history user
		"那我要不要先租一台",  // current message
		"这是第2轮",      // round marker
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("simulate prompt missing %q:\n%s", want, prompt)
		}
	}
	if !strings.Contains(prompt, "【澄清回答】") || !strings.Contains(prompt, "【后悔点】") || !strings.Contains(prompt, "【退出成本】") {
		t.Error("simulate prompt must keep the labelled grounded sections")
	}
}

func TestValidSimReplyRequiresQuestionInRoundsOneTwo(t *testing.T) {
	cards := sampleCards()
	result := v03Result()
	corpus := buildEvidenceCorpus("要不要买一台扫地机器人", answersFromDecision(&model.Decision{AnswersJSON: v03AnswersJSON()}), cards, result.Dataset, simGroundingExtras(result))
	allowed := cardURLs(cards)

	for round := 1; round <= 3; round++ {
		reply := validSimulationReply(round)
		if !validSimReply(reply, round, cards, corpus, allowed, nil) {
			t.Errorf("round %d valid reply rejected: %q", round, reply)
		}
	}

	noQuestion := strings.TrimSuffix(validSimulationReply(1), "？") + "。"
	if validSimReply(noQuestion, 1, cards, corpus, allowed, nil) {
		t.Errorf("round 1 reply without question mark accepted: %q", noQuestion)
	}
	noQuestion2 := strings.TrimSuffix(validSimulationReply(2), "？") + "。"
	if validSimReply(noQuestion2, 2, cards, corpus, allowed, nil) {
		t.Errorf("round 2 reply without question mark accepted: %q", noQuestion2)
	}
	english := strings.TrimSuffix(validSimulationReply(1), "？") + "?"
	if !validSimReply(english, 1, cards, corpus, allowed, nil) {
		t.Errorf("round 1 English question mark rejected: %q", english)
	}

	// Round 3 must not be forced to end with a question mark.
	round3 := validSimulationReply(3)
	if endsWithQuestionMark(round3) {
		t.Fatalf("round 3 fixture should not end with ?")
	}
	if !validSimReply(round3, 3, cards, corpus, allowed, nil) {
		t.Errorf("round 3 cost close rejected: %q", round3)
	}
	round3Question := strings.TrimSuffix(round3, "。") + "？"
	if validSimReply(round3Question, 3, cards, corpus, allowed, nil) {
		t.Errorf("round 3 question close accepted: %q", round3Question)
	}
}

func TestSimulateAcceptsValidModelReplyWithQuestions(t *testing.T) {
	llm := newFakeLLM(t, v03SimResponder)
	svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)
	decision := testDecision("要不要买一台扫地机器人")
	decision.AnswersJSON = v03AnswersJSON()
	result := v03Result()

	for round := 1; round <= 3; round++ {
		reply, citations, err := svc.Simulate(context.Background(), decision, result, "我担心买回来吃灰", round, "")
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		if reply != validSimulationReply(round) {
			t.Errorf("round %d did not accept the valid model reply:\n got: %q\nwant: %q", round, reply, validSimulationReply(round))
		}
		if len(citations) < 1 || len(citations) > 2 {
			t.Errorf("round %d citations = %v", round, citations)
		}
		if round < 3 && !endsWithQuestionMark(reply) {
			t.Errorf("round %d reply lacks final question mark: %q", round, reply)
		}
	}
}

func TestSimulateFallbackIncludesAnswersRegretsExitAndAsks(t *testing.T) {
	svc := New(Deps{Store: newFakeStore(), AllowDemoFallback: true})
	decision := testDecision("要不要买一台扫地机器人")
	decision.AnswersJSON = v03AnswersJSON()
	result := v03Result()
	cards := result.Evidence
	corpus := buildEvidenceCorpus(decision.DecisionText, answersFromDecision(decision), cards, result.Dataset, simGroundingExtras(result))
	allowed := cardURLs(cards)

	for round := 1; round <= 3; round++ {
		reply, citations, err := svc.Simulate(context.Background(), decision, result, "我担心租的房子放不下", round, "")
		if err != nil {
			t.Fatalf("round %d fallback: %v", round, err)
		}
		if verify.ContainsAISlop(reply) {
			t.Errorf("round %d fallback contains slop: %q", round, reply)
		}
		if total := utf8.RuneCountInString(reply); total < 60 || total > 140 {
			t.Errorf("round %d fallback total = %d: %q", round, total, reply)
		}
		if han := countHan(reply); han < 60 || han > 140 {
			t.Errorf("round %d fallback Han = %d: %q", round, han, reply)
		}
		if len(citations) < 1 || len(citations) > 2 {
			t.Errorf("round %d fallback citations = %v", round, citations)
		}
		if len(verify.InvalidCitations(reply, len(cards))) > 0 {
			t.Errorf("round %d fallback citation out of range: %q", round, reply)
		}
		if ok, reason := verify.GroundedText(reply, len(cards), allowed, corpus); !ok {
			t.Errorf("round %d fallback not grounded (%s): %q", round, reason, reply)
		}
		if !strings.Contains(reply, "租房不方便") {
			t.Errorf("round %d fallback dropped clarify answers: %q", round, reply)
		}
		if !strings.Contains(reply, "闲置") && !strings.Contains(reply, "折价") {
			t.Errorf("round %d fallback dropped regret/exit facts: %q", round, reply)
		}
		if round <= 2 && !endsWithQuestionMark(reply) {
			t.Errorf("round %d fallback must ask a question: %q", round, reply)
		}
		if round == 3 {
			if endsWithQuestionMark(reply) {
				t.Errorf("round 3 fallback must not ask a question: %q", reply)
			}
			if !hasClosure(reply) {
				t.Errorf("round 3 fallback lacks cost closure: %q", reply)
			}
		}
	}
}

func TestSimulateRejectsTherapistSlopAndFallbackIsClean(t *testing.T) {
	slopReply := "你真正在意的是价格还是使用频率。我半年前也买了。把预算上限写下来，先别纠结，我不替你做决定。后来清理和耗材比想象中费时间 [2]。你算过每次清理要花多久吗？"
	if len([]rune(slopReply)) < 60 || countHan(slopReply) < 60 {
		t.Fatal("slop fixture too short for the test")
	}
	llm := newFakeLLM(t, func(system, _ string) string {
		if strings.Contains(system, "未来自己") {
			data, _ := json.Marshal(map[string]any{"reply": slopReply, "citations": []int{2}})
			return string(data)
		}
		return defaultLLMReply(system, "")
	})
	svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)
	decision := testDecision("要不要买一台扫地机器人")
	result := v03Result()
	reply, citations, err := svc.Simulate(context.Background(), decision, result, "我担心买回来吃灰", 1, "")
	if err != nil {
		t.Fatalf("Simulate slop fallback: %v", err)
	}
	if reply == slopReply {
		t.Fatal("therapist-slop model reply escaped the verifier")
	}
	if verify.ContainsAISlop(reply) {
		t.Errorf("fallback leaked therapist slop: %q", reply)
	}
	if !endsWithQuestionMark(reply) {
		t.Errorf("round 1 fallback must end with a question: %q", reply)
	}
	if len(citations) == 0 {
		t.Error("fallback citations missing")
	}
}

func TestSimulateFallbackSanitizesSlopInputs(t *testing.T) {
	svc := New(Deps{Store: newFakeStore(), AllowDemoFallback: true})
	decision := testDecision("要不要买一台扫地机器人")
	decision.AnswersJSON = `[{"question_id":"q1","chip":"先别纠结"}]`
	result := v03Result()
	result.ExitCost = model.ExitCost{
		Money:  "把预算上限写下来",
		Time:   "你真正在意的是时间",
		Effort: "我不替你做决定",
	}
	for round := 1; round <= 3; round++ {
		reply, _, err := svc.Simulate(context.Background(), decision, result, "我担心买回来吃灰", round, "")
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		if verify.ContainsAISlop(reply) {
			t.Errorf("round %d fallback leaked slop from inputs: %q", round, reply)
		}
	}
}

func TestSimulateSystemPromptEncodesV03Role(t *testing.T) {
	for _, want := range []string{
		"六个月前", "同样的选择", "付代价", "第一人称",
		"最后一个字符必须是中文？或英文?", "不同的退出成本",
		"不要提问", "澄清回答", "后悔点", "退出成本",
	} {
		if !strings.Contains(simulateSystemPrompt, want) {
			t.Errorf("simulateSystemPrompt missing %q", want)
		}
	}
	if strings.Contains(simulateSystemPrompt, "把预算上限写下来") {
		t.Error("simulateSystemPrompt must not contain the consultant template")
	}
	if !strings.Contains(fmt.Sprint(simulateExample), "[2]") {
		t.Error("simulate example must show a grounded citation")
	}
}

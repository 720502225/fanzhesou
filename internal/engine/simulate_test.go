package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"fanzhesou/internal/model"
	"fanzhesou/internal/verify"
)

func simResponder(system, user string) string {
	if strings.Contains(system, "三年后的自己") {
		switch {
		case strings.Contains(user, "这是第3轮"):
			return simJSON(3)
		case strings.Contains(user, "这是第2轮"):
			return simJSON(2)
		default:
			return simJSON(1)
		}
	}
	return defaultLLMReply(system, user)
}

func assertGroundedReply(t *testing.T, reply string, citations []int, cards []model.EvidenceCard, corpus string, allowed []string, round int) {
	t.Helper()
	if reply == "" {
		t.Fatal("empty reply")
	}
	total := utf8.RuneCountInString(reply)
	han := countHan(reply)
	if total < 60 || total > 140 {
		t.Errorf("reply total runes = %d, want 60..140: %q", total, reply)
	}
	if han < 60 || han > 140 {
		t.Errorf("reply Han = %d, want 60..140: %q", han, reply)
	}
	if verify.ContainsAISlop(reply) {
		t.Errorf("reply contains slop: %q", reply)
	}
	parsed := verify.ParseCitations(reply)
	if len(parsed) < 1 || len(parsed) > 2 {
		t.Errorf("reply citations = %v, want 1..2: %q", parsed, reply)
	}
	if len(citations) < 1 || len(citations) > 2 {
		t.Errorf("returned citations = %v", citations)
	}
	if len(verify.InvalidCitations(reply, len(cards))) > 0 {
		t.Errorf("invalid citations in reply: %q", reply)
	}
	if ok, reason := verify.GroundedText(reply, len(cards), allowed, corpus); !ok {
		t.Errorf("reply not grounded (%s): %q", reason, reply)
	}
	if round == 3 && !hasClosure(reply) {
		t.Errorf("round 3 reply lacks closure: %q", reply)
	}
}

func TestSimulateThreeRoundsGroundedAndHistory(t *testing.T) {
	store := newFakeStore()
	llm := newFakeLLM(t, simResponder)
	svc := newService(t, store, newFakeCache(), llm, nil)
	decision := testDecision("要不要买一台扫地机器人")
	cards := sampleCards()
	result := model.SearchResult{Evidence: cards}
	corpus := buildEvidenceCorpus(decision.DecisionText, nil, cards, result.Dataset, nil)
	allowed := cardURLs(cards)

	// Store history for round 2 to verify it reaches the prompt.
	store.setMessages([]model.SimMessage{
		{Role: "user", Content: "我担心买回来吃灰", Round: 1},
		{Role: "future_self", Content: "先算清楚转手要亏多少，再决定 [1]。", Citations: []int{1}, Round: 1},
	})
	for round := 1; round <= 3; round++ {
		reply, citations, err := svc.Simulate(context.Background(), decision, result, "我担心买回来吃灰，要不要先租一台试试", round, "")
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		assertGroundedReply(t, reply, citations, cards, corpus, allowed, round)
		if strings.Contains(reply, "sk-test-secret") {
			t.Error("secret leaked into reply")
		}
		if round == 2 {
			userPrompt := llm.lastUser()
			if !strings.Contains(userPrompt, "我担心买回来吃灰") || !strings.Contains(userPrompt, "第1轮") {
				t.Errorf("history missing from round 2 prompt: %q", userPrompt)
			}
			if !strings.Contains(userPrompt, "这是第2轮") {
				t.Errorf("round marker missing from prompt: %q", userPrompt)
			}
		}
	}
	if got := llm.callCount(); got != 3 {
		t.Errorf("LLM calls = %d, want 3", got)
	}
}

func TestSimulateFallbackAllRoundsWithoutLLM(t *testing.T) {
	svc := New(Deps{Store: newFakeStore(), AllowDemoFallback: true})
	decision := testDecision("要不要买一台扫地机器人")
	cards := sampleCards()
	result := model.SearchResult{Evidence: cards}
	corpus := buildEvidenceCorpus(decision.DecisionText, nil, cards, result.Dataset, nil)
	allowed := cardURLs(cards)
	for round := 1; round <= 3; round++ {
		reply, citations, err := svc.Simulate(context.Background(), decision, result, "我担心买回来吃灰", round, "")
		if err != nil {
			t.Fatalf("round %d fallback: %v", round, err)
		}
		assertGroundedReply(t, reply, citations, cards, corpus, allowed, round)
	}
}

func TestSimulateBlocksSlopAndInvalidText(t *testing.T) {
	replies := []string{
		// Long enough, but full of role-play slop.
		`{"reply":"这句话稳。你先别急着买。我后来发现真正麻烦的不是下单，而是买回来用不了几次就闲置 [1]。如果三个月内你确实用不上，就先别买，把省下的钱留作缓冲。等一周再决定。","citations":[1]}`,
		"not json",
		// Valid prose but fabricated citation.
		`{"reply":"你先别急着买。我后来发现真正麻烦的不是下单，而是买回来用不了几次就闲置 [99]。如果三个月内你确实用不上，就先别买，把省下的钱留作缓冲。等一周再决定。","citations":[99]}`,
	}
	for index, raw := range replies {
		llm := newFakeLLM(t, func(system, _ string) string {
			if strings.Contains(system, "三年后的自己") {
				return raw
			}
			return defaultLLMReply(system, "")
		})
		svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)
		decision := testDecision("要不要买一台扫地机器人")
		cards := sampleCards()
		result := model.SearchResult{Evidence: cards}
		corpus := buildEvidenceCorpus(decision.DecisionText, nil, cards, result.Dataset, nil)
		reply, citations, err := svc.Simulate(context.Background(), decision, result, "我担心买回来吃灰", 1, "")
		if err != nil {
			t.Fatalf("case %d: %v", index, err)
		}
		assertGroundedReply(t, reply, citations, cards, corpus, cardURLs(cards), 1)
	}
}

func TestSimulateRejectsNoEvidenceAndBadRound(t *testing.T) {
	svc := New(Deps{Store: newFakeStore(), AllowDemoFallback: true})
	decision := testDecision("要不要买一台扫地机器人")
	if _, _, err := svc.Simulate(context.Background(), decision, model.SearchResult{}, "要不要买", 1, ""); !errors.Is(err, ErrNoEvidence) {
		t.Fatalf("no evidence error = %v, want ErrNoEvidence", err)
	}
	cards := sampleCards()
	result := model.SearchResult{Evidence: cards}
	if _, _, err := svc.Simulate(context.Background(), decision, result, "要不要买", 0, ""); !errors.Is(err, ErrInvalidRound) {
		t.Fatalf("round 0 error = %v, want ErrInvalidRound", err)
	}
	if _, _, err := svc.Simulate(context.Background(), decision, result, "要不要买", 4, ""); !errors.Is(err, ErrInvalidRound) {
		t.Fatalf("round 4 error = %v, want ErrInvalidRound", err)
	}
	if _, _, err := svc.Simulate(context.Background(), decision, result, "   ", 1, ""); !errors.Is(err, ErrInvalidMessage) {
		t.Fatalf("empty message error = %v, want ErrInvalidMessage", err)
	}
}

func TestSimulateNoKeyRespectsDemoFallback(t *testing.T) {
	svc := New(Deps{Store: newFakeStore()})
	decision := testDecision("要不要买一台扫地机器人")
	result := model.SearchResult{Evidence: sampleCards()}
	if _, _, err := svc.Simulate(context.Background(), decision, result, "要不要买", 1, ""); !errors.Is(err, ErrLLMUnavailable) {
		t.Fatalf("Simulate without key/demo = %v, want ErrLLMUnavailable", err)
	}
}

func TestSimulateUsesSimJSONHistoryWhenStoreEmpty(t *testing.T) {
	store := newFakeStore()
	llm := newFakeLLM(t, simResponder)
	svc := newService(t, store, newFakeCache(), llm, nil)
	decision := testDecision("要不要买一台扫地机器人")
	decision.SimJSON = `{"messages":[{"role":"user","content":"我担心买回来吃灰","round":1},{"role":"future_self","content":"先把转手成本算清楚 [1]。","round":1}]}`
	result := model.SearchResult{Evidence: sampleCards()}
	if _, _, err := svc.Simulate(context.Background(), decision, result, "那我要不要先租一台", 2, ""); err != nil {
		t.Fatalf("Simulate: %v", err)
	}
	if !strings.Contains(llm.lastUser(), "我担心买回来吃灰") {
		t.Errorf("SimJSON history missing from prompt: %q", llm.lastUser())
	}
}

func TestSimulateRoundThreeFallbackHasClosure(t *testing.T) {
	svc := New(Deps{Store: newFakeStore(), AllowDemoFallback: true})
	decision := testDecision("该不该辞职去读研")
	cards := sampleCards()
	result := model.SearchResult{Evidence: cards}
	reply, citations, err := svc.Simulate(context.Background(), decision, result, "我担心读完找不到工作", 3, "")
	if err != nil {
		t.Fatalf("round 3 fallback: %v", err)
	}
	if !hasClosure(reply) {
		t.Errorf("round 3 fallback lacks closure: %q", reply)
	}
	if len(citations) < 1 || len(citations) > 2 {
		t.Errorf("citations = %v", citations)
	}
}

package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"fanzhesou/internal/verify"
)

func TestClarifyShapeSelfHealAndCache(t *testing.T) {
	store := newFakeStore()
	cache := newFakeCache()
	llm := newFakeLLM(t, func(string, string) string {
		return "```json\n" + clarifyJSON + "\n```\n以上是问题。"
	})
	svc := newService(t, store, cache, llm, nil)

	questions, err := svc.Clarify(context.Background(), testDecision("想买一台扫地机器人，预算三千，租房"), "")
	if err != nil {
		t.Fatalf("Clarify: %v", err)
	}
	if len(questions) != 3 {
		t.Fatalf("questions = %d, want 3", len(questions))
	}
	for index, question := range questions {
		if question.ID != "q"+string(rune('1'+index)) {
			t.Errorf("question %d id = %q", index, question.ID)
		}
		if utf8.RuneCountInString(question.Text) > 80 {
			t.Errorf("question too long: %q", question.Text)
		}
		if countHan(question.Text) == 0 {
			t.Errorf("question not Chinese: %q", question.Text)
		}
		if verify.ContainsAISlop(question.Text) {
			t.Errorf("question contains slop: %q", question.Text)
		}
		if len(question.Chips) < 3 || len(question.Chips) > 4 {
			t.Errorf("chips = %d: %v", len(question.Chips), question.Chips)
		}
		for _, chip := range question.Chips {
			if utf8.RuneCountInString(chip) > 20 || verify.ContainsAISlop(chip) {
				t.Errorf("bad chip %q", chip)
			}
		}
		if !question.AllowExtra {
			t.Error("AllowExtra must be true")
		}
	}

	// The second call must come from the six-hour clarification cache.
	if _, err := svc.Clarify(context.Background(), testDecision("想买一台扫地机器人，预算三千，租房"), ""); err != nil {
		t.Fatalf("cached Clarify: %v", err)
	}
	if got := llm.callCount(); got != 2 {
		t.Fatalf("LLM calls = %d, want 2 (planner + clarify; second call cache-hit)", got)
	}
}

func TestClarifyFallsBackToScenarioBank(t *testing.T) {
	cache := newFakeCache()
	llm := newFakeLLM(t, func(string, string) string {
		return `{"questions":[{"id":"q1","text":"请先定义你说的值不值得？","chips":["是","否","看情况"]}]}`
	})
	svc := newService(t, newFakeStore(), cache, llm, nil)

	questions, err := svc.Clarify(context.Background(), testDecision("该不该辞职去读研"), "")
	if err != nil {
		t.Fatalf("Clarify fallback: %v", err)
	}
	if len(questions) != 3 {
		t.Fatalf("fallback questions = %d, want 3", len(questions))
	}
	for _, question := range questions {
		if verify.ContainsAISlop(question.Text) || !isHighSignalQuestion(question.Text, deriveTopic("该不该辞职去读研")) {
			t.Errorf("fallback question is low quality: %q", question.Text)
		}
	}
	if got := llm.callCount(); got != 2 {
		t.Fatalf("LLM calls = %d, want 2 (planner + clarify fallback)", got)
	}
}

func TestClarifyMalformedJSONFallsBack(t *testing.T) {
	llm := newFakeLLM(t, func(string, string) string { return "this is not json" })
	svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)
	questions, err := svc.Clarify(context.Background(), testDecision("要不要买一台咖啡机"), "")
	if err != nil {
		t.Fatalf("Clarify malformed fallback: %v", err)
	}
	if len(questions) != 3 {
		t.Fatalf("questions = %d, want 3", len(questions))
	}
}

func TestClarifyNoKeyRespectsDemoFallback(t *testing.T) {
	cache := newFakeCache()
	offline := New(Deps{Store: newFakeStore(), Cache: cache})
	if _, err := offline.Clarify(context.Background(), testDecision("要不要买扫地机器人"), ""); !errors.Is(err, ErrLLMUnavailable) {
		t.Fatalf("Clarify without key/demo = %v, want ErrLLMUnavailable", err)
	}
	demo := New(Deps{Store: newFakeStore(), Cache: cache, AllowDemoFallback: true})
	questions, err := demo.Clarify(context.Background(), testDecision("要不要买扫地机器人"), "")
	if err != nil || len(questions) < 2 {
		t.Fatalf("demo Clarify = %d, %v", len(questions), err)
	}
}

func TestScenarioBankShapeForEveryCategory(t *testing.T) {
	decisions := []string{
		"要不要买一台扫地机器人",
		"该不该辞职去读研",
		"要不要报一个三万块的课程",
		"要不要在杭州买房",
		"要不要拿十万块开咖啡店",
		"要不要和对象结婚",
		"要不要搬去另一个城市",
	}
	for _, text := range decisions {
		questions := validateQuestions(scenarioQuestions(text), text)
		if len(questions) < 2 || len(questions) > 3 {
			t.Fatalf("%q scenario questions = %d", text, len(questions))
		}
		for _, question := range questions {
			if utf8.RuneCountInString(question.Text) > 80 {
				t.Errorf("%q question too long: %q", text, question.Text)
			}
			if verify.ContainsAISlop(question.Text) || identityQuestionRE.MatchString(question.Text) {
				t.Errorf("%q question blocked: %q", text, question.Text)
			}
			if len(question.Chips) < 3 || len(question.Chips) > 4 {
				t.Errorf("%q chips = %v", text, question.Chips)
			}
			if strings.Contains(question.Text, "可以展开") || strings.Contains(question.Text, "请先定义") {
				t.Errorf("%q generic question: %q", text, question.Text)
			}
		}
	}
}

func TestScenarioBankNeverInfersIdentity(t *testing.T) {
	for _, question := range scenarioQuestions("要不要辞职") {
		if identityQuestionRE.MatchString(question.Text) {
			t.Errorf("identity question: %q", question.Text)
		}
		for _, chip := range question.Chips {
			if len([]rune(chip)) > 20 {
				t.Errorf("chip too long: %q", chip)
			}
		}
	}
}

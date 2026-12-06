package engine

import (
	"context"
	"strings"
	"testing"

	"fanzhesou/internal/preprobe"
	"fanzhesou/internal/verify"
)

// v0.6 Clarify is a single heuristic LLM call: it must never dispatch the old
// Zhihu pre-probe, and it must not write the shared preprobe cache that Search
// used to reuse.
func TestClarifySkipsZhihuPreprobeAndMakesOneLLMCall(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	client := newZhihuClient(t, zhihuFake, cache)
	llm := newFakeLLM(t, defaultLLMReply)
	svc := newService(t, newFakeStore(), cache, llm, client)
	decision := testDecision("想买一台扫地机器人，租房，家里有长毛猫")

	questions, meta, err := svc.ClarifyWithMeta(context.Background(), decision, "")
	if err != nil {
		t.Fatalf("ClarifyWithMeta: %v", err)
	}
	if len(questions) != 3 {
		t.Fatalf("questions = %d, want exactly 3", len(questions))
	}
	if got := zhihuFake.callCount(); got != 0 {
		t.Fatalf("zhihu calls = %d, want 0 (no Clarify pre-probe)", got)
	}
	if got := client.Calls(); got != 0 {
		t.Fatalf("zhihu client calls = %d, want 0", got)
	}
	if got := llm.callCount(); got != 1 {
		t.Fatalf("LLM calls = %d, want exactly 1 heuristic clarify call", got)
	}
	if meta.PreprobeQuery != "" || len(meta.PreprobeTitles) != 0 {
		t.Fatalf("preprobe trace fields must stay empty: query=%q titles=%v", meta.PreprobeQuery, meta.PreprobeTitles)
	}
	if meta.PreprobeCacheHit || meta.Degraded {
		t.Fatalf("meta = %+v, want no preprobe cache hit and no preprobe degradation", meta)
	}
	if meta.Topic != "扫地机器人" {
		t.Errorf("topic = %q, want 扫地机器人", meta.Topic)
	}
	if _, ok, _ := cache.Get(context.Background(), preprobe.Key(decision.DecisionText)); ok {
		t.Fatal("Clarify must not cache pre-probe items for Search anymore")
	}

	// The second call is still served from the clarify cache: no Zhihu, no LLM.
	questions2, _, err := svc.ClarifyWithMeta(context.Background(), decision, "")
	if err != nil {
		t.Fatalf("cached ClarifyWithMeta: %v", err)
	}
	if len(questions2) != 3 {
		t.Fatalf("cached questions = %d, want 3", len(questions2))
	}
	if got := zhihuFake.callCount(); got != 0 {
		t.Errorf("second clarify spent zhihu quota: calls=%d", got)
	}
	if got := llm.callCount(); got != 1 {
		t.Errorf("second clarify missed clarify cache: llm calls=%d, want 1", got)
	}
}

func TestClarifyPromptIsHeuristicWorldKnowledge(t *testing.T) {
	for _, want := range []string{
		"买不买", "全款", "分期", "私人充电桩", "空间", "不对称", "换回",
		"3 个", "小额消费", "3 年后的底线", "什么时候买", "等不等新款", "买哪款配置",
	} {
		if !strings.Contains(clarifySystemPrompt, want) {
			t.Errorf("clarifySystemPrompt missing %q", want)
		}
	}
	for _, want := range []string{"全款轻松", "私人充电桩", "后排", "A卡和N卡", "换回", "吃灰"} {
		if !strings.Contains(clarifyExample, want) {
			t.Errorf("clarifyExample missing %q", want)
		}
	}
	prompt := buildClarifyUserPrompt("想买一台扫地机器人", "", fallbackPlan("想买一台扫地机器人", nil))
	if strings.Contains(prompt, "<regret_signals>") {
		t.Errorf("v0.6 clarify prompt must not contain retrieval signals: %q", prompt)
	}
	if !strings.Contains(prompt, "3 个") {
		t.Errorf("clarify user prompt missing the 3-question contract: %q", prompt)
	}
}

func TestPreprobeCoreTopicForAcceptanceDomains(t *testing.T) {
	cases := map[string]string{
		"想买一台扫地机器人，租房养猫":     "扫地机器人",
		"想买N卡还是A卡，主要跑CUDA训练": "显卡",
		"想换机箱和850W电源带4090":   "电脑电源 机箱",
		"要不要预购GTA6，怕发售跳票":    "GTA6",
		"想买小米SU7，担心没私桩":      "小米SU7",
		"纠结要不要买小米SU7":        "小米SU7",
	}
	for text, want := range cases {
		if got := preprobeCoreTopic(text); got != want {
			t.Errorf("preprobeCoreTopic(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestPreprobeModelTokenOnlyCopiesText(t *testing.T) {
	cases := map[string]string{
		"小米SU7":       "小米SU7",
		"想买小米SU7":     "小米SU7",
		"纠结要不要买小米SU7": "小米SU7",
		"想买iPhone15":  "iPhone15",
		"帮我看看SU7":     "SU7",
		"想买一台扫地机器人":   "",
		"预算4000家里养猫":  "",
	}
	for text, want := range cases {
		if got := preprobeModelToken(text); got != want {
			t.Errorf("preprobeModelToken(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestPreprobeDomainFallbackQuestionsForAcceptanceCases(t *testing.T) {
	for _, text := range []string{
		"租房养猫，想买扫地机器人",
		"想换机箱和850W电源",
		"小米SU7要不要买，担心充电",
		"买A卡还是N卡打游戏",
		"该不该辞职去读研",
		"要不要报一个三万块的课程",
		"要不要在杭州买房",
		"要不要买一台咖啡机",
	} {
		questions := validateQuestions(domainFallbackQuestions(text, ""), text)
		if len(questions) != 3 {
			t.Fatalf("%q domain fallback questions = %d, want 3", text, len(questions))
		}
		for _, question := range questions {
			if verify.ContainsAISlop(question.Text) || identityQuestionRE.MatchString(question.Text) {
				t.Errorf("%q blocked question: %q", text, question.Text)
			}
			if containsAny(question.Text, timingBiasQuestionMarkers) {
				t.Errorf("%q timing-biased question: %q", text, question.Text)
			}
			if len(question.Chips) < 3 || len(question.Chips) > 4 {
				t.Errorf("%q chips = %v", text, question.Chips)
			}
		}
	}
}

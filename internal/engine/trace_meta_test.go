package engine

import (
	"context"
	"strings"
	"testing"
)

// TestClarifyWithMetaExposesPreprobeTrace pins the observation contract the
// v0.5 clarify trace relies on: the exact pre-probe query, the raw returned
// titles and the fallback flag are reported without changing any question.
func TestClarifyWithMetaExposesPreprobeTrace(t *testing.T) {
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
	if len(questions) < 2 {
		t.Fatalf("questions = %d, want at least 2", len(questions))
	}
	if meta.PreprobeQuery == "" || !strings.Contains(meta.PreprobeQuery, "后悔") {
		t.Fatalf("preprobe query = %q, want the bounded regret query", meta.PreprobeQuery)
	}
	if len(meta.PreprobeTitles) == 0 {
		t.Fatal("preprobe raw titles are empty, want the returned Zhihu titles")
	}
	for _, title := range meta.PreprobeTitles {
		if strings.TrimSpace(title) == "" {
			t.Fatalf("preprobe titles contain an empty entry: %v", meta.PreprobeTitles)
		}
		if runeLenEngine(title) > 120 {
			t.Fatalf("preprobe title was not capped for the trace: %q", title)
		}
	}
	if meta.UsedFallback {
		t.Fatal("a healthy model answer must not be reported as fallback")
	}
	if got := zhihuFake.callCount(); got != 1 {
		t.Fatalf("zhihu calls = %d, want exactly 1 pre-probe", got)
	}

	// A second call is still served from the clarify cache, and the trace meta
	// stays available (titles came from the cached pre-probe items).
	_, meta2, err := svc.ClarifyWithMeta(context.Background(), decision, "")
	if err != nil {
		t.Fatalf("cached ClarifyWithMeta: %v", err)
	}
	if len(meta2.PreprobeTitles) == 0 {
		t.Fatal("cached clarify lost the raw preprobe titles")
	}
}

// TestClarifyWithMetaReportsFallback keeps used_fallback honest for the
// deterministic bank path.
func TestClarifyWithMetaReportsFallback(t *testing.T) {
	llm := newFakeLLM(t, func(system, user string) string {
		if strings.Contains(system, "决策澄清助手") {
			return `{"questions":[{"id":"q1","text":"请先定义你说的值不值？","chips":["是","否","看情况"]}]}`
		}
		return defaultLLMReply(system, user)
	})
	svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)

	questions, meta, err := svc.ClarifyWithMeta(context.Background(), testDecision("该不该辞职去读研"), "")
	if err != nil {
		t.Fatalf("ClarifyWithMeta: %v", err)
	}
	if len(questions) < 2 {
		t.Fatalf("fallback questions = %d, want at least 2", len(questions))
	}
	if !meta.UsedFallback {
		t.Fatal("low-quality model output must be reported as used_fallback")
	}
}

// TestSimulateWithMetaExposesRawRetryFinal pins raw_reply/retry_triggered/
// retry_reason/final_reply: the first rejected output is kept even though the
// caller only receives the successful rewrite.
func TestSimulateWithMetaExposesRawRetryFinal(t *testing.T) {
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
	svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)
	decision := testDecision("我想买一块显卡打游戏，我买A卡还是N卡")

	meta, citations, _, err := svc.SimulateWithMeta(context.Background(), decision, testCompareResult(), "A卡", "预算已经定了", 1, "")
	if err != nil {
		t.Fatalf("SimulateWithMeta: %v", err)
	}
	if strings.TrimSpace(meta.RawReply) == "" {
		t.Fatal("raw_reply is empty, want the first model output")
	}
	if meta.RawReply == meta.FinalReply {
		t.Fatal("raw_reply must keep the rejected first output, not the rewrite")
	}
	if !meta.RetryTriggered {
		t.Fatal("retry_triggered = false, want true after a slop rejection")
	}
	if !strings.Contains(meta.RetryReason, "AI 味") {
		t.Fatalf("retry_reason = %q, want the hard-check reason", meta.RetryReason)
	}
	if meta.FinalReply != compareCorrectionReply {
		t.Fatalf("final_reply = %q, want the successful rewrite", meta.FinalReply)
	}
	if len(citations) == 0 {
		t.Fatal("citations are empty after a successful rewrite")
	}

	// The wrapper keeps the historic Simulate contract byte-for-byte.
	reply, wrapperCitations, _, err := svc.Simulate(context.Background(), decision, testCompareResult(), "A卡", "预算已经定了", 1, "")
	if err != nil {
		t.Fatalf("Simulate wrapper: %v", err)
	}
	if reply != meta.FinalReply || len(wrapperCitations) != len(citations) {
		t.Fatalf("Simulate wrapper = %q/%v, want %q/%v", reply, wrapperCitations, meta.FinalReply, citations)
	}
}

// TestSimulateWithMetaBlockedKeepsRaw proves the trace still sees the rejected
// model output when the reply is ultimately blocked.
func TestSimulateWithMetaBlockedKeepsRaw(t *testing.T) {
	llm := newFakeLLM(t, func(system, user string) string {
		if !strings.Contains(system, "未来自我 Agent") {
			return defaultLLMReply(system, user)
		}
		return agentReply("你真正在意的是预算，先别纠结。")
	})
	svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)
	decision := testDecision("我想买一块显卡打游戏，我买A卡还是N卡")

	meta, citations, suggestions, err := svc.SimulateWithMeta(context.Background(), decision, testCompareResult(), "A卡", "预算已经定了", 1, "")
	if err == nil || !strings.Contains(err.Error(), "simulation reply blocked") {
		t.Fatalf("error = %v, want ErrSimulationBlocked", err)
	}
	if meta.RawReply == "" {
		t.Fatal("blocked path lost raw_reply")
	}
	if !meta.RetryTriggered || meta.RetryReason == "" {
		t.Fatalf("blocked path retry meta = %+v, want triggered with a reason", meta)
	}
	if meta.FinalReply != "" || citations != nil || suggestions != nil {
		t.Fatalf("blocked path leaked output: meta=%+v citations=%v suggestions=%v", meta, citations, suggestions)
	}
}

// runeLenEngine avoids importing the server's runeLen helper into engine tests.
func runeLenEngine(s string) int { return len([]rune(s)) }

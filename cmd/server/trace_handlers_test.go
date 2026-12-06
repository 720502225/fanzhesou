package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fanzhesou/internal/config"
	"fanzhesou/internal/engine"
	"fanzhesou/internal/model"
)

// traceTestEnv enables the v0.5 trace recorder with a per-test directory. The
// fake engine keeps every call in-process: no DeepSeek/Zhihu/Redis traffic.
func traceTestEnv(t *testing.T) (*testEnv, string) {
	t.Helper()
	dir := t.TempDir()
	env := newTestEnv(t, func(cfg *config.Config) {
		cfg.TraceLogEnabled = true
		cfg.TraceLogDir = dir
	}, nil)
	return env, dir
}

func readLatestTrace(t *testing.T, dir, endpoint string) map[string]json.RawMessage {
	t.Helper()
	path := filepath.Join(dir, "latest_"+endpoint+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("decode %s: %v\n%s", path, err, data)
	}
	return doc
}

func decodeTraceSection[T any](t *testing.T, doc map[string]json.RawMessage, section string) T {
	t.Helper()
	raw, ok := doc[section]
	if !ok {
		t.Fatalf("trace is missing section %q: %v", section, traceSectionNames(doc))
	}
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("decode section %q: %v (%s)", section, err, raw)
	}
	return value
}

func traceSectionNames(doc map[string]json.RawMessage) []string {
	names := make([]string, 0, len(doc))
	for name := range doc {
		names = append(names, name)
	}
	return names
}

type searchTraceRequest struct {
	TraceID        string                `json:"trace_id"`
	Timestamp      string                `json:"timestamp"`
	DecisionID     string                `json:"decision_id"`
	DecisionText   string                `json:"decision_text"`
	ClarifyAnswers []model.ClarifyAnswer `json:"clarify_answers"`
	CacheHits      map[string]bool       `json:"cache_hits"`
	Degraded       bool                  `json:"degraded"`
}

// TestSearchHandlerWritesTraceRequestSection pins the handler-owned half of the
// search trace: all ten sections exist, the request carries correlation/input
// fields, and the final degraded/cache_hits merge keeps initial keys.
func TestSearchHandlerWritesTraceRequestSection(t *testing.T) {
	env, dir := traceTestEnv(t)
	decisionID, cookies := env.createDecision()
	if w := env.search(decisionID, cookies, nil); w.Code != http.StatusOK {
		t.Fatalf("search status = %d body=%s", w.Code, w.Body.String())
	}

	doc := readLatestTrace(t, dir, "search")
	wantSections := []string{
		"request", "planner", "raw_retrieval", "filter_funnel", "atomic_pool",
		"stance_gate", "generator", "verifier", "gap_search", "final_output",
	}
	if len(doc) != len(wantSections) {
		t.Fatalf("search trace has %d sections, want %d: %v", len(doc), len(wantSections), traceSectionNames(doc))
	}
	for _, section := range wantSections {
		if _, ok := doc[section]; !ok {
			t.Errorf("search trace missing section %q: %v", section, traceSectionNames(doc))
		}
	}

	request := decodeTraceSection[searchTraceRequest](t, doc, "request")
	if request.TraceID == "" {
		t.Error("request.trace_id is empty")
	}
	if _, err := time.Parse(time.RFC3339, request.Timestamp); err != nil {
		t.Errorf("request.timestamp = %q, want RFC3339: %v", request.Timestamp, err)
	}
	if request.DecisionID != decisionID {
		t.Errorf("request.decision_id = %q, want %q", request.DecisionID, decisionID)
	}
	if !strings.Contains(request.DecisionText, "扫地机器人") {
		t.Errorf("request.decision_text = %q, want the decision text", request.DecisionText)
	}
	if len(request.ClarifyAnswers) != 1 || request.ClarifyAnswers[0].QuestionID != "q1" || request.ClarifyAnswers[0].Chip != "全亏" {
		t.Errorf("request.clarify_answers = %+v", request.ClarifyAnswers)
	}
	for _, lane := range []string{"planner", "preprobe", "search"} {
		if _, ok := request.CacheHits[lane]; !ok {
			t.Errorf("request.cache_hits missing %q: %+v", lane, request.CacheHits)
		}
	}
	// The fake engine wrote planner/preprobe=true before returning; the
	// handler's final Merge must keep them and only correct the search lane.
	if !request.CacheHits["planner"] || !request.CacheHits["preprobe"] {
		t.Errorf("handler merge dropped engine cache_hits: %+v", request.CacheHits)
	}
	if request.CacheHits["search"] {
		t.Error("request.cache_hits.search = true, want false for a fresh fake search")
	}
	var planner map[string]any
	if err := json.Unmarshal(doc["planner"], &planner); err != nil || len(planner) == 0 {
		t.Errorf("planner section = %s, want the fake engine's section", doc["planner"])
	}
	if request.Degraded {
		t.Error("request.degraded = true, want false for the fake result")
	}
}

type clarifyTraceRequest struct {
	DecisionID   string `json:"decision_id"`
	DecisionText string `json:"decision_text"`
	Source       string `json:"source"`
}

type clarifyTracePreprobe struct {
	Queries      []string `json:"queries"`
	RawTitles    []string `json:"raw_titles"`
	UsedFallback bool     `json:"used_fallback"`
	Degraded     bool     `json:"degraded"`
}

type clarifyTraceTiming struct {
	ElapsedMS int64 `json:"elapsed_ms"`
}

// TestClarifyHandlerWritesLatestClarifyTrace checks the clarify schema:
// request/preprobe/questions/timing, including the pre-probe query, raw Zhihu
// titles and the fallback flag exposed by ClarifyWithMeta.
func TestClarifyHandlerWritesLatestClarifyTrace(t *testing.T) {
	env, dir := traceTestEnv(t)
	const query = "扫地机器人 后悔 劝退 踩坑"
	titles := []string{"买回来就吃灰的扫地机器人", "清理和维护比想象中贵"}
	env.engine.mu.Lock()
	env.engine.clarifyMeta = engine.ClarifyMeta{
		Degraded:       false,
		PreprobeQuery:  query,
		PreprobeTitles: titles,
		UsedFallback:   true,
	}
	env.engine.mu.Unlock()

	w := env.do(httpRequest{method: http.MethodPost, path: "/api/v1/decisions/clarify",
		body: `{"decision_text":"要不要买一台扫地机器人","source":"manual"}`})
	if w.Code != http.StatusOK {
		t.Fatalf("clarify status = %d body=%s", w.Code, w.Body.String())
	}
	var resp model.ClarifyResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("clarify json: %v", err)
	}

	doc := readLatestTrace(t, dir, "clarify")
	if len(doc) != 4 {
		t.Fatalf("clarify trace has %d sections, want 4: %v", len(doc), traceSectionNames(doc))
	}
	request := decodeTraceSection[clarifyTraceRequest](t, doc, "request")
	if request.DecisionID != resp.DecisionID {
		t.Errorf("request.decision_id = %q, want %q", request.DecisionID, resp.DecisionID)
	}
	if request.DecisionText != "要不要买一台扫地机器人" {
		t.Errorf("request.decision_text = %q", request.DecisionText)
	}
	if request.Source != "manual" {
		t.Errorf("request.source = %q, want manual", request.Source)
	}

	preprobe := decodeTraceSection[clarifyTracePreprobe](t, doc, "preprobe")
	if len(preprobe.Queries) != 1 || preprobe.Queries[0] != query {
		t.Errorf("preprobe.queries = %v, want [%q]", preprobe.Queries, query)
	}
	if len(preprobe.RawTitles) != len(titles) {
		t.Fatalf("preprobe.raw_titles = %v, want %v", preprobe.RawTitles, titles)
	}
	for i, title := range titles {
		if preprobe.RawTitles[i] != title {
			t.Errorf("preprobe.raw_titles[%d] = %q, want %q", i, preprobe.RawTitles[i], title)
		}
	}
	if !preprobe.UsedFallback {
		t.Error("preprobe.used_fallback = false, want true from ClarifyMeta")
	}
	if preprobe.Degraded {
		t.Error("preprobe.degraded = true, want false")
	}

	questions := decodeTraceSection[[]model.ClarifyQuestion](t, doc, "questions")
	if len(questions) != 2 || questions[0].ID != "q1" {
		t.Errorf("questions = %+v, want the two fake questions", questions)
	}
	timing := decodeTraceSection[clarifyTraceTiming](t, doc, "timing")
	if timing.ElapsedMS < 0 {
		t.Errorf("timing.elapsed_ms = %d, want >= 0", timing.ElapsedMS)
	}
}

// TestClarifyHandlerTraceFallbackFlag covers the handler-level fallback bank:
// when the engine fails, the trace still records questions and used_fallback.
func TestClarifyHandlerTraceFallbackFlag(t *testing.T) {
	env, dir := traceTestEnv(t)
	env.engine.mu.Lock()
	env.engine.clarifyErr = errors.New("fixture engine unavailable")
	env.engine.mu.Unlock()

	w := env.do(httpRequest{method: http.MethodPost, path: "/api/v1/decisions/clarify",
		body: `{"decision_text":"要不要报一个训练营","source":"manual"}`})
	if w.Code != http.StatusOK {
		t.Fatalf("clarify fallback status = %d body=%s", w.Code, w.Body.String())
	}
	doc := readLatestTrace(t, dir, "clarify")
	preprobe := decodeTraceSection[clarifyTracePreprobe](t, doc, "preprobe")
	if !preprobe.UsedFallback {
		t.Error("handler fallback must set used_fallback=true")
	}
	if !preprobe.Degraded {
		t.Error("handler fallback must set preprobe.degraded=true")
	}
	questions := decodeTraceSection[[]model.ClarifyQuestion](t, doc, "questions")
	if len(questions) != 3 || questions[0].ID != "q1" {
		t.Errorf("fallback questions = %+v, want the three-question bank", questions)
	}
}

type simulateTraceRequest struct {
	DecisionID  string `json:"decision_id"`
	Branch      string `json:"branch"`
	Round       int    `json:"round"`
	UserMessage string `json:"user_message"`
}

type simulateTraceCard struct {
	N          int    `json:"n"`
	EvidenceID string `json:"evidence_id"`
	Option     string `json:"option"`
	Title      string `json:"title"`
	Quote      string `json:"quote"`
}

type simulateTraceTiming struct {
	ElapsedMS int64 `json:"elapsed_ms"`
}

// TestSimulateHandlerWritesLatestSimulateTrace checks the simulate schema and
// the raw/retry/final observation exposed by SimulateWithMeta.
func TestSimulateHandlerWritesLatestSimulateTrace(t *testing.T) {
	env, dir := traceTestEnv(t)
	decisionID, cookies := env.createDecision()
	if w := env.search(decisionID, cookies, nil); w.Code != http.StatusOK {
		t.Fatalf("search status = %d body=%s", w.Code, w.Body.String())
	}
	env.engine.mu.Lock()
	env.engine.simMeta = engine.SimulateMeta{
		RawReply:       `{"reply":"被拦截的原始回复，带治疗师腔。"}`,
		RetryTriggered: true,
		RetryReason:    "命中 AI 味黑名单：先别纠结",
		FinalReply:     env.engine.reply,
	}
	env.engine.mu.Unlock()

	w := env.do(httpRequest{
		method: http.MethodPost, path: "/api/v1/decisions/" + decisionID + "/simulate",
		body:    `{"message":"我该退吗","round":1}`,
		cookies: cookies,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("simulate status = %d body=%s", w.Code, w.Body.String())
	}

	doc := readLatestTrace(t, dir, "simulate")
	wantSections := []string{
		"request", "cards", "history_rounds", "raw_reply",
		"retry_triggered", "retry_reason", "final_reply", "timing",
	}
	if len(doc) != len(wantSections) {
		t.Fatalf("simulate trace has %d sections, want %d: %v", len(doc), len(wantSections), traceSectionNames(doc))
	}
	for _, section := range wantSections {
		if _, ok := doc[section]; !ok {
			t.Errorf("simulate trace missing section %q: %v", section, traceSectionNames(doc))
		}
	}

	request := decodeTraceSection[simulateTraceRequest](t, doc, "request")
	if request.DecisionID != decisionID || request.Branch != defaultSimulationBranch || request.Round != 1 {
		t.Errorf("simulate request = %+v", request)
	}
	if request.UserMessage != "我该退吗" {
		t.Errorf("request.user_message = %q", request.UserMessage)
	}
	cards := decodeTraceSection[[]simulateTraceCard](t, doc, "cards")
	if len(cards) != 1 || cards[0].N != 1 || cards[0].Title == "" {
		t.Errorf("cards = %+v, want the one fake branch card", cards)
	}
	history := decodeTraceSection[[]map[string]any](t, doc, "history_rounds")
	if len(history) != 0 {
		t.Errorf("round 1 history_rounds = %v, want empty", history)
	}
	var rawReply, retryReason, finalReply string
	if err := json.Unmarshal(doc["raw_reply"], &rawReply); err != nil {
		t.Fatalf("raw_reply: %v", err)
	}
	if err := json.Unmarshal(doc["retry_reason"], &retryReason); err != nil {
		t.Fatalf("retry_reason: %v", err)
	}
	if err := json.Unmarshal(doc["final_reply"], &finalReply); err != nil {
		t.Fatalf("final_reply: %v", err)
	}
	var retryTriggered bool
	if err := json.Unmarshal(doc["retry_triggered"], &retryTriggered); err != nil {
		t.Fatalf("retry_triggered: %v", err)
	}
	if !strings.Contains(rawReply, "被拦截的原始回复") {
		t.Errorf("raw_reply = %q, want the first model output", rawReply)
	}
	if !retryTriggered || retryReason == "" {
		t.Errorf("retry_triggered=%v retry_reason=%q, want true/non-empty", retryTriggered, retryReason)
	}
	if finalReply != env.engine.reply {
		t.Errorf("final_reply = %q, want %q", finalReply, env.engine.reply)
	}
	timing := decodeTraceSection[simulateTraceTiming](t, doc, "timing")
	if timing.ElapsedMS < 0 {
		t.Errorf("timing.elapsed_ms = %d, want >= 0", timing.ElapsedMS)
	}
}

// TestSimulateHandlerTraceBranchCards proves compare mode records only the
// chosen branch's cards, renumbered like the prompt material.
func TestSimulateHandlerTraceBranchCards(t *testing.T) {
	env, dir := traceTestEnv(t)
	decisionID, cookies := env.createDecision()
	env.setEngineResult(compareServerResult())
	if w := env.search(decisionID, cookies, nil); w.Code != http.StatusOK {
		t.Fatalf("search status = %d body=%s", w.Code, w.Body.String())
	}
	w := env.do(httpRequest{
		method: http.MethodPost, path: "/api/v1/decisions/" + decisionID + "/simulate",
		body:    `{"message":"A卡第一轮","round":1,"branch":"A卡"}`,
		cookies: cookies,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("simulate status = %d body=%s", w.Code, w.Body.String())
	}

	doc := readLatestTrace(t, dir, "simulate")
	cards := decodeTraceSection[[]simulateTraceCard](t, doc, "cards")
	if len(cards) != 2 {
		t.Fatalf("A卡 cards = %+v, want the two A卡 cards", cards)
	}
	for i, card := range cards {
		if card.Option != "A卡" {
			t.Errorf("card %d option = %q, want A卡", i, card.Option)
		}
		if card.N != i+1 {
			t.Errorf("card %d n = %d, want %d (branch-renumbered)", i, card.N, i+1)
		}
	}
	request := decodeTraceSection[simulateTraceRequest](t, doc, "request")
	if request.Branch != "A卡" {
		t.Errorf("request.branch = %q, want A卡", request.Branch)
	}
}

// TestTraceFilesNeverContainSecrets sends a fixture BYOK key, anonymous cookie
// and OAuth session token through all three endpoints and asserts none reaches
// disk, including the Recorder's redaction layer.
func TestTraceFilesNeverContainSecrets(t *testing.T) {
	env, dir := traceTestEnv(t)
	const (
		byokKey    = "sk-fixture-secret-key-1234567890"
		sessionTok = "z-secret-oauth-session-token-123456"
	)
	decisionID, cookies := env.createDecision()
	allCookies := append([]*http.Cookie{}, cookies...)
	allCookies = append(allCookies, &http.Cookie{Name: config.SessionCookieName, Value: sessionTok})
	headers := map[string]string{"X-DeepSeek-Key": byokKey}

	if w := env.search(decisionID, allCookies, headers); w.Code != http.StatusOK {
		t.Fatalf("search status = %d body=%s", w.Code, w.Body.String())
	}
	if w := env.do(httpRequest{
		method: http.MethodPost, path: "/api/v1/decisions/" + decisionID + "/simulate",
		body:    `{"message":"我该退吗","round":1}`,
		cookies: allCookies, headers: headers,
	}); w.Code != http.StatusOK {
		t.Fatalf("simulate status = %d body=%s", w.Code, w.Body.String())
	}

	secrets := []string{byokKey, sessionTok, "z-secret"}
	for _, cookie := range allCookies {
		if cookie.Name == config.UIDCookieName && cookie.Value != "" {
			secrets = append(secrets, cookie.Value)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read trace dir: %v", err)
	}
	found := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "latest_") {
			continue
		}
		found++
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		for _, secret := range secrets {
			if strings.Contains(string(data), secret) {
				t.Fatalf("%s contains a secret fixture (%q)", entry.Name(), secret)
			}
		}
	}
	if found != 3 {
		t.Fatalf("found %d latest_*.json files, want 3 (clarify/search/simulate)", found)
	}
}

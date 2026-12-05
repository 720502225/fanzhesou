package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"fanzhesou/internal/auth"
	"fanzhesou/internal/config"
	"fanzhesou/internal/model"
	"fanzhesou/internal/quota"
	"fanzhesou/internal/repo"
	"fanzhesou/internal/store"
	"fanzhesou/internal/zhihu"
)

type fakeEngine struct {
	mu          sync.Mutex
	clarify     []model.ClarifyQuestion
	clarifyErr  error
	result      model.SearchResult
	searchErr   error
	reply       string
	citations   []int
	simErr      error
	lastByok    string
	lastAnswers []model.ClarifyAnswer
	simCalls    int
}

func (f *fakeEngine) Clarify(context.Context, *model.Decision, string) ([]model.ClarifyQuestion, error) {
	if f.clarifyErr != nil {
		return nil, f.clarifyErr
	}
	if f.clarify == nil {
		return nil, fmt.Errorf("no clarify configured")
	}
	return f.clarify, nil
}

func (f *fakeEngine) Search(_ context.Context, d *model.Decision, answers []model.ClarifyAnswer, byok string, emit func(string, any)) (model.SearchResult, error) {
	f.mu.Lock()
	f.lastByok = byok
	f.lastAnswers = append([]model.ClarifyAnswer(nil), answers...)
	f.mu.Unlock()
	if f.searchErr != nil {
		return model.SearchResult{}, f.searchErr
	}
	emit("stage", gin.H{"stage": "zhihu", "status": "done"})
	emit("evidence", gin.H{"cards": f.result.Evidence})
	return f.result, nil
}

func (f *fakeEngine) Simulate(_ context.Context, _ *model.Decision, _ model.SearchResult, _ string, _ int, byok string) (string, []int, []string, error) {
	f.mu.Lock()
	f.simCalls++
	f.lastByok = byok
	f.mu.Unlock()
	if f.simErr != nil {
		return "", nil, nil, f.simErr
	}
	return f.reply, f.citations, []string{"这个坑我能避开吗？", "展开说说"}, nil
}

type testEnv struct {
	t      *testing.T
	router *gin.Engine
	store  *repo.MemoryStore
	cache  *store.MemoryCache
	engine *fakeEngine
	cfg    config.Config
	logs   *bytes.Buffer
	server *Server
}

func testConfig() config.Config {
	return config.Config{
		Root:               filepath.Join(".", "test-root"),
		Env:                "test",
		Addr:               "127.0.0.1:0",
		DeepSeekModel:      "deepseek-chat",
		FreeDecisionQuota:  2,
		DailyFreeGlobalCap: 200,
		OAuthRedirectURI:   config.DefaultOAuthRedirectURI,
		SessionCookieTTL:   time.Hour,
		UIDCookieTTL:       time.Hour,
		OAuthStateTTL:      10 * time.Minute,
		CORSOrigins:        []string{"http://127.0.0.1:8080"},
		WebDir:             filepath.Join(".", "test-web-missing"),
	}
}

func newTestEnv(t *testing.T, tweak func(*config.Config), oauth *auth.OAuth, zhClients ...*zhihu.Client) *testEnv {
	t.Helper()
	cfg := testConfig()
	if tweak != nil {
		tweak(&cfg)
	}
	st := repo.NewMemoryStore()
	cache := store.NewMemoryCache()
	zhClient := zhihu.New(zhihu.Options{})
	if len(zhClients) > 0 && zhClients[0] != nil {
		zhClient = zhClients[0]
	}
	engine := &fakeEngine{
		clarify: []model.ClarifyQuestion{
			{ID: "q1", Text: "如果三个月后退出，你能收回多少成本？", Chips: []string{"全亏", "回一半", "几乎无损"}, AllowExtra: true},
			{ID: "q2", Text: "最坏会影响你哪个部分？", Chips: []string{"现金流", "时间", "心情"}, AllowExtra: true},
		},
		result: model.SearchResult{
			Evidence: []model.EvidenceCard{
				{N: 1, Title: "真实证据", URL: "https://www.zhihu.com/question/1/answer/2", SourceType: "zhihu", Summary: "摘要", Votes: 10},
			},
			RegretPoints: []model.RegretPoint{{Title: "后悔点", Detail: "细节", Citations: []int{1}}},
			ExitCost:     model.ExitCost{Money: "1000 元", Time: "2 周", Effort: "低"},
			LLMCalls:     1, ZhihuCalls: 2,
		},
		reply:     "如果当时先算清退出成本，我会少花这笔钱。",
		citations: []int{1},
	}
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	if oauth == nil {
		oauth = auth.New(auth.Options{})
	}
	qm := quota.New(quota.Options{Cache: cache, Store: st, FreeLimit: cfg.FreeDecisionQuota, GlobalCap: cfg.DailyFreeGlobalCap})
	sessions := auth.NewSessionStore(cache, cfg.SessionCookieTTL)
	server := NewServer(Deps{
		Config: cfg, Store: st, Cache: cache,
		Zhihu: zhClient, Engine: engine, Quota: qm,
		OAuth: oauth, Sessions: sessions,
		StorageMode: repo.ModeMemory, CacheMode: "memory", EngineMode: "fake",
		Logger: logger, Version: "test",
	})
	return &testEnv{t: t, router: server.Router(), store: st, cache: cache, engine: engine, cfg: cfg, logs: logs, server: server}
}

type httpRequest struct {
	method  string
	path    string
	body    string
	cookies []*http.Cookie
	headers map[string]string
}

func (e *testEnv) do(req httpRequest) *httptest.ResponseRecorder {
	e.t.Helper()
	var body io.Reader
	if req.body != "" {
		body = strings.NewReader(req.body)
	}
	r := httptest.NewRequest(req.method, req.path, body)
	if req.body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range req.headers {
		r.Header.Set(k, v)
	}
	for _, c := range req.cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	e.router.ServeHTTP(w, r)
	return w
}

func findCookie(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func countSetCookies(w *httptest.ResponseRecorder, name string) int {
	count := 0
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			count++
		}
	}
	return count
}

// decodeSSEEvent finds one named event in a recorded SSE body and unmarshals its
// data payload. It lets server tests assert the real done contract instead of
// substring-matching the whole stream.
func decodeSSEEvent(t *testing.T, body, event string, dst any) {
	t.Helper()
	prefix := "event: " + event
	for _, frame := range strings.Split(body, "\n\n") {
		lines := strings.Split(frame, "\n")
		eventAt := -1
		for index, line := range lines {
			if line == prefix {
				eventAt = index
				break
			}
		}
		if eventAt < 0 {
			continue
		}
		var data strings.Builder
		for _, line := range lines[eventAt+1:] {
			if strings.HasPrefix(line, "data:") {
				data.WriteString(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
			}
		}
		if data.Len() == 0 {
			continue
		}
		if err := json.Unmarshal([]byte(data.String()), dst); err != nil {
			t.Fatalf("decode SSE %s: %v (frame=%q)", event, err, frame)
		}
		return
	}
	t.Fatalf("missing SSE event %q in body:\n%s", event, body)
}

func (e *testEnv) createDecision() (string, []*http.Cookie) {
	e.t.Helper()
	return e.createDecisionAs(nil)
}

// createDecisionAs keeps the same fzs_uid cookie so several decisions belong to
// one quota owner.
func (e *testEnv) createDecisionAs(cookies []*http.Cookie) (string, []*http.Cookie) {
	e.t.Helper()
	w := e.do(httpRequest{method: http.MethodPost, path: "/api/v1/decisions/clarify",
		body: `{"decision_text":"要不要买一台扫地机器人","source":"manual"}`, cookies: cookies})
	if w.Code != http.StatusOK {
		e.t.Fatalf("clarify status = %d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		DecisionID string `json:"decision_id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		e.t.Fatalf("clarify json: %v", err)
	}
	uid := findCookie(w, config.UIDCookieName)
	if uid == nil {
		for _, c := range cookies {
			if c.Name == config.UIDCookieName {
				uid = c
				break
			}
		}
	}
	if uid == nil {
		e.t.Fatal("clarify must set the fzs_uid cookie")
	}
	return resp.DecisionID, []*http.Cookie{uid}
}

func TestHotDecisionsCuratedFallbackIsFourCategories(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	w := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/hot-decisions"})
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	var resp hotResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json: %v body=%s", err, w.Body.String())
	}
	if len(resp.Items) < hotPoolMin || len(resp.Items) > hotPoolMax {
		t.Fatalf("items = %d, want %d..%d", len(resp.Items), hotPoolMin, hotPoolMax)
	}
	categories := map[string]bool{}
	kinds := map[string]int{}
	for _, item := range resp.Items {
		kinds[item.Kind]++
		categories[item.Category] = true
		if !strings.HasPrefix(item.URL, "https://") {
			t.Fatalf("unsafe url %q", item.URL)
		}
		if item.Category == "" || item.Hint == "" || item.DecisionHint == "" {
			t.Fatalf("hot item missing v0.3 fields: %+v", item)
		}
	}
	for _, category := range hotCategoryOrder() {
		if !categories[category] {
			t.Fatalf("missing category %q: %+v", category, resp.Items)
		}
	}
	if kinds["evergreen"] != 3 || kinds["hot"] != 4 {
		t.Fatalf("curated kinds = hot:%d evergreen:%d, want 4/3", kinds["hot"], kinds["evergreen"])
	}
	if !resp.Degraded || resp.Cached {
		t.Fatalf("degraded/cached = %v/%v, want true/false", resp.Degraded, resp.Cached)
	}
	// Second call must hit the cache and keep reporting the degraded state.
	w2 := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/hot-decisions"})
	var resp2 hotResponse
	_ = json.Unmarshal(w2.Body.Bytes(), &resp2)
	if !resp2.Cached {
		t.Fatal("second hot-decisions call must be cached")
	}
	if !resp2.Degraded {
		t.Fatal("cached curated-only response must stay degraded=true")
	}
	if len(resp2.Items) != len(resp.Items) {
		t.Fatalf("cached items = %d, want %d", len(resp2.Items), len(resp.Items))
	}
}

func TestClarifyCreatesDecisionAndQuota(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	w := env.do(httpRequest{method: http.MethodPost, path: "/api/v1/decisions/clarify",
		body: `{"decision_text":"要不要报一个 6999 元的训练营","source":"manual"}`})
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
	}
	var resp model.ClarifyResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json: %v", err)
	}
	if resp.DecisionID == "" || len(resp.Questions) != 2 {
		t.Fatalf("resp = %+v", resp)
	}
	if resp.OAuthEnabled {
		t.Fatal("oauth_enabled must be false without config")
	}
	if resp.Quota.Mode != "free" || resp.Quota.Limit != 2 || resp.Quota.Remaining != 2 {
		t.Fatalf("quota = %+v", resp.Quota)
	}
	if len(resp.MatchedCollections) != 0 {
		t.Fatal("anonymous clarify must not return collections")
	}
	if resp.Degraded {
		t.Fatal("named engine should not be degraded")
	}
}

func (e *testEnv) search(decisionID string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do(httpRequest{
		method: http.MethodPost, path: "/api/v1/decisions/" + decisionID + "/search",
		body: `{"answers":[{"question_id":"q1","chip":"全亏"}]}`, cookies: cookies, headers: headers,
	})
}

func TestSearchChargesQuotaOnceAndBlocksThird(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	d1, cookies := env.createDecision()
	w := env.search(d1, cookies, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("search status = %d body=%s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, event := range []string{"event: meta", "event: stage", "event: evidence", "event: done"} {
		if !strings.Contains(body, event) {
			t.Errorf("SSE missing %q: %s", event, body)
		}
	}
	if got := w.Header().Get("Content-Type"); !strings.Contains(got, "text/event-stream") {
		t.Errorf("content-type = %q", got)
	}
	if got := w.Header().Get("X-Accel-Buffering"); got != "no" {
		t.Errorf("X-Accel-Buffering = %q", got)
	}
	if got := w.Header().Get("X-Decision-ID"); got != d1 {
		t.Errorf("X-Decision-ID = %q, want %q", got, d1)
	}

	q := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/quota/me", cookies: cookies})
	var state model.QuotaState
	_ = json.Unmarshal(q.Body.Bytes(), &state)
	if state.Remaining != 1 || state.Limit != 2 || state.DailyGlobalRemaining != 199 {
		t.Fatalf("quota after first search = %+v", state)
	}

	// Retrying the same decision must not charge again.
	w = env.search(d1, cookies, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("retry status = %d", w.Code)
	}
	q = env.do(httpRequest{method: http.MethodGet, path: "/api/v1/quota/me", cookies: cookies})
	_ = json.Unmarshal(q.Body.Bytes(), &state)
	if state.Remaining != 1 {
		t.Fatalf("retry charged twice: %+v", state)
	}

	d2, _ := env.createDecisionAs(cookies)
	if w := env.search(d2, cookies, nil); w.Code != http.StatusOK {
		t.Fatalf("second search status = %d body=%s", w.Code, w.Body.String())
	}
	d3, _ := env.createDecisionAs(cookies)
	w = env.search(d3, cookies, nil)
	if w.Code != http.StatusPaymentRequired {
		t.Fatalf("third search status = %d body=%s, want 402", w.Code, w.Body.String())
	}
	wantBody := `{"code":"free_quota_exceeded","remaining":0,"message":"2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用"}`
	if strings.TrimSpace(w.Body.String()) != wantBody {
		t.Fatalf("402 body = %s", w.Body.String())
	}
	if got := w.Header().Get("Content-Type"); !strings.Contains(got, "application/json") {
		t.Fatalf("402 content-type = %q (must not be SSE)", got)
	}
	// A charged decision stays retryable even at zero remaining.
	if w := env.search(d1, cookies, nil); w.Code != http.StatusOK {
		t.Fatalf("charged-decision retry at zero remaining = %d", w.Code)
	}
}

func TestByokBypassesQuotaAndNeverLeaks(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	d, cookies := env.createDecision()
	const key = "sk-test-secret-key-123456"
	w := env.search(d, cookies, map[string]string{"X-DeepSeek-Key": key})
	if w.Code != http.StatusOK {
		t.Fatalf("byok search status = %d body=%s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), key) {
		t.Fatal("response body echoed X-DeepSeek-Key")
	}
	env.engine.mu.Lock()
	gotKey := env.engine.lastByok
	env.engine.mu.Unlock()
	if gotKey != key {
		t.Fatalf("engine byok key = %q", gotKey)
	}

	q := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/quota/me", cookies: cookies,
		headers: map[string]string{"X-DeepSeek-Key": key}})
	var state model.QuotaState
	_ = json.Unmarshal(q.Body.Bytes(), &state)
	if state.Mode != "byok" || state.Remaining != 2 {
		t.Fatalf("byok quota = %+v", state)
	}
	if strings.Contains(q.Body.String(), key) {
		t.Fatal("quota response echoed the key")
	}
	if strings.Contains(env.logs.String(), key) {
		t.Fatal("logs contain the BYOK key")
	}
}

func TestSimulateTenRoundCapPersistsHistoryAndSuggestions(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	d, cookies := env.createDecision()
	if w := env.search(d, cookies, nil); w.Code != http.StatusOK {
		t.Fatalf("search status = %d", w.Code)
	}
	for round := 1; round <= 10; round++ {
		w := env.do(httpRequest{
			method: http.MethodPost, path: "/api/v1/decisions/" + d + "/simulate",
			body:    fmt.Sprintf(`{"message":"我该退吗","round":%d}`, round),
			cookies: cookies,
		})
		if w.Code != http.StatusOK {
			t.Fatalf("round %d status = %d body=%s", round, w.Code, w.Body.String())
		}
		body := w.Body.String()
		if !strings.Contains(body, "event: token") || !strings.Contains(body, "event: done") {
			t.Fatalf("round %d missing token/done: %s", round, body)
		}
		var done simulateDone
		decodeSSEEvent(t, body, "done", &done)
		if done.Round != round {
			t.Fatalf("round %d done.round = %d", round, done.Round)
		}
		if done.Reply != env.engine.reply {
			t.Fatalf("round %d done.reply = %q, want %q", round, done.Reply, env.engine.reply)
		}
		if len(done.Suggestions) != 2 || done.Suggestions[0] == "" || done.Suggestions[1] == "" {
			t.Fatalf("round %d done.suggestions = %v, want 2 non-empty chips", round, done.Suggestions)
		}
		if len(done.Citations) != 1 || done.Citations[0] != 1 || !done.CitationsDone {
			t.Fatalf("round %d citations = %v citations_done=%v", round, done.Citations, done.CitationsDone)
		}

		messages, err := env.store.ListMessages(context.Background(), d)
		if err != nil {
			t.Fatalf("round %d ListMessages: %v", round, err)
		}
		if len(messages) != round*2 {
			t.Fatalf("round %d persisted %d messages, want %d", round, len(messages), round*2)
		}
	}
	// The server must persist both the user turn and the future-self turn,
	// including citations/suggestions, and mirror them into Decision.SimJSON.
	messages, err := env.store.ListMessages(context.Background(), d)
	if err != nil {
		t.Fatalf("ListMessages after ten rounds: %v", err)
	}
	if len(messages) != 20 {
		t.Fatalf("persisted %d messages after ten rounds, want 20", len(messages))
	}
	for index, message := range messages {
		wantRound := index/2 + 1
		wantRole := "user"
		if index%2 == 1 {
			wantRole = "future_self"
		}
		if message.Role != wantRole || message.Round != wantRound {
			t.Fatalf("message %d = role:%q round:%d, want role:%q round:%d", index, message.Role, message.Round, wantRole, wantRound)
		}
		if message.Content == "" {
			t.Fatalf("message %d has empty content", index)
		}
		if message.Role == "future_self" {
			if len(message.Suggestions) != 2 || len(message.Citations) != 1 || message.Citations[0] != 1 {
				t.Fatalf("future_self round %d not persisted with citations/suggestions: %+v", message.Round, message)
			}
		}
	}
	decision, err := env.store.GetDecision(context.Background(), d, "")
	if err != nil {
		t.Fatalf("GetDecision: %v", err)
	}
	if decision.Status != model.DecisionSimulated {
		t.Fatalf("decision status = %q, want %q", decision.Status, model.DecisionSimulated)
	}
	var mirrored []model.SimMessage
	if err := json.Unmarshal([]byte(decision.SimJSON), &mirrored); err != nil {
		t.Fatalf("Decision.SimJSON: %v", err)
	}
	if len(mirrored) != len(messages) {
		t.Fatalf("Decision.SimJSON has %d messages, store has %d", len(mirrored), len(messages))
	}

	w := env.do(httpRequest{
		method: http.MethodPost, path: "/api/v1/decisions/" + d + "/simulate",
		body: `{"message":"第十一轮","round":11}`, cookies: cookies,
	})
	if w.Code != http.StatusConflict {
		t.Fatalf("11th round status = %d, want 409", w.Code)
	}
	if !strings.Contains(w.Body.String(), "round_limit") {
		t.Fatalf("11th round body = %s, want round_limit", w.Body.String())
	}
	afterCap, err := env.store.ListMessages(context.Background(), d)
	if err != nil {
		t.Fatalf("ListMessages after cap: %v", err)
	}
	if len(afterCap) != 20 {
		t.Fatalf("11th round persisted %d messages, want 20", len(afterCap))
	}
}

func TestSimulateDerivesRoundFromPersistedHistory(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	d, cookies := env.createDecision()
	if w := env.search(d, cookies, nil); w.Code != http.StatusOK {
		t.Fatalf("search status = %d", w.Code)
	}
	for wantRound := 1; wantRound <= 2; wantRound++ {
		w := env.do(httpRequest{
			method: http.MethodPost, path: "/api/v1/decisions/" + d + "/simulate",
			body:    `{"message":"我该退吗"}`,
			cookies: cookies,
		})
		if w.Code != http.StatusOK {
			t.Fatalf("round %d status = %d body=%s", wantRound, w.Code, w.Body.String())
		}
		var done simulateDone
		decodeSSEEvent(t, w.Body.String(), "done", &done)
		if done.Round != wantRound {
			t.Fatalf("omitted round derived %d, want %d", done.Round, wantRound)
		}
		messages, err := env.store.ListMessages(context.Background(), d)
		if err != nil {
			t.Fatalf("round %d ListMessages: %v", wantRound, err)
		}
		if len(messages) != wantRound*2 {
			t.Fatalf("round %d persisted %d messages, want %d", wantRound, len(messages), wantRound*2)
		}
	}
	w := env.do(httpRequest{
		method: http.MethodPost, path: "/api/v1/decisions/" + d + "/simulate",
		body:    `{"message":"跳一轮","round":4}`,
		cookies: cookies,
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("non-contiguous round status = %d, want 400", w.Code)
	}
	if !strings.Contains(w.Body.String(), "bad_round") {
		t.Fatalf("non-contiguous round body = %s, want bad_round", w.Body.String())
	}
	messages, err := env.store.ListMessages(context.Background(), d)
	if err != nil {
		t.Fatalf("ListMessages after bad round: %v", err)
	}
	if len(messages) != 4 {
		t.Fatalf("bad round persisted %d messages, want 4", len(messages))
	}
}

func TestFeedbackStatsAreRealAndImmediate(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	d, cookies := env.createDecision()
	payload := `{"topic":"扫地机器人","decision_summary":"买了扫地机器人","verdict":"regret_heavy","usage_duration":"3个月","actual_exit_cost_cny":1200,"exit_cost_detail":"二手卖了 500","hit_regret_points":["耗材贵"],"complaint_text":"给后来人的大实话：先算耗材"}`
	w := env.do(httpRequest{method: http.MethodPost, path: "/api/v1/decisions/" + d + "/feedback",
		body: payload, cookies: cookies})
	if w.Code != http.StatusOK {
		t.Fatalf("feedback status = %d body=%s", w.Code, w.Body.String())
	}
	// Public archive search sees it immediately and computes real stats.
	w = env.do(httpRequest{method: http.MethodGet, path: "/api/v1/feedback?q=" + url.QueryEscape("扫地机器人")})
	if w.Code != http.StatusOK {
		t.Fatalf("feedback list status = %d", w.Code)
	}
	var resp struct {
		Items []model.Feedback    `json:"items"`
		Stats model.FeedbackStats `json:"stats"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json: %v", err)
	}
	if len(resp.Items) != 1 || resp.Stats.Total != 1 || resp.Stats.RegretRatio != 1 || resp.Stats.AvgExitCostCNY != 1200 {
		t.Fatalf("resp = %+v", resp)
	}
	// Public (non-decision) feedback with worth_it shifts the ratio.
	pub := `{"topic":"扫地机器人","decision_summary":"小户型真香","verdict":"worth_it","complaint_text":"还行"}`
	if w := env.do(httpRequest{method: http.MethodPost, path: "/api/v1/feedback", body: pub}); w.Code != http.StatusOK {
		t.Fatalf("public feedback status = %d body=%s", w.Code, w.Body.String())
	}
	w = env.do(httpRequest{method: http.MethodGet, path: "/api/v1/feedback?q=" + url.QueryEscape("扫地机器人")})
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Stats.Total != 2 || resp.Stats.RegretRatio != 0.5 {
		t.Fatalf("stats after second feedback = %+v", resp.Stats)
	}
}

func TestCORSAllowlistAndSecurityHeaders(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	w := env.do(httpRequest{method: http.MethodOptions, path: "/api/v1/hot-decisions",
		headers: map[string]string{"Origin": "http://127.0.0.1:8080"}})
	if w.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "http://127.0.0.1:8080" {
		t.Fatalf("ACAO = %q", got)
	}
	bad := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/hot-decisions",
		headers: map[string]string{"Origin": "https://evil.example.com"}})
	if got := bad.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("disallowed origin got ACAO %q", got)
	}
	if got := bad.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("missing security header: %q", got)
	}
}

// TestOAuthFlowWithMockServer covers state cookie, authorization_code and code,
// big uid, /me and logout.
func TestOAuthFlowWithMockServer(t *testing.T) {
	var tokenCalls, userCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/token":
			tokenCalls++
			_ = r.ParseForm()
			if r.PostForm.Get("grant_type") != "authorization_code" {
				t.Errorf("grant_type = %q", r.PostForm.Get("grant_type"))
			}
			_, _ = fmt.Fprint(w, `{"access_token":"oauth-token-value","expires_in":3600}`)
		case "/user":
			userCalls++
			_, _ = fmt.Fprint(w, `{"uid":1234567890123456789,"name":"测试用户","avatar_url":"https://pic1.zhimg.com/a.jpg"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oauth := auth.New(auth.Options{
		AppID: "app-id", AppKey: "app-key", RedirectURI: "http://127.0.0.1:8080/api/v1/auth/zhihu/callback",
		AuthorizeURL: "https://openapi.zhihu.com/authorize", TokenURL: srv.URL + "/token", UserURL: srv.URL + "/user",
	})
	env := newTestEnv(t, func(cfg *config.Config) {
		cfg.OAuthAppID = "app-id"
		cfg.OAuthAppKey = "app-key"
	}, oauth)

	login := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/auth/zhihu/login"})
	if login.Code != http.StatusFound {
		t.Fatalf("login status = %d body=%s", login.Code, login.Body.String())
	}
	stateCookie := findCookie(login, config.OAuthStateCookieName)
	if stateCookie == nil || stateCookie.Value == "" {
		t.Fatal("login must set the CSRF state cookie")
	}
	location, err := url.Parse(login.Header().Get("Location"))
	if err != nil {
		t.Fatalf("location: %v", err)
	}
	if location.Query().Get("app_id") != "app-id" || location.Query().Get("state") != stateCookie.Value {
		t.Fatalf("authorize location = %s", location.String())
	}
	if strings.Contains(login.Header().Get("Location"), "app-key") {
		t.Fatal("app key leaked in authorize redirect")
	}

	// Wrong state is rejected.
	bad := env.do(httpRequest{method: http.MethodGet,
		path:    "/api/v1/auth/zhihu/callback?authorization_code=abc&state=wrong",
		cookies: []*http.Cookie{stateCookie}})
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("wrong state status = %d", bad.Code)
	}

	// Fresh login, then the preferred authorization_code parameter.
	login = env.do(httpRequest{method: http.MethodGet, path: "/api/v1/auth/zhihu/login"})
	stateCookie = findCookie(login, config.OAuthStateCookieName)
	cb := env.do(httpRequest{method: http.MethodGet,
		path:    "/api/v1/auth/zhihu/callback?authorization_code=code-1&state=" + stateCookie.Value,
		cookies: []*http.Cookie{stateCookie}})
	if cb.Code != http.StatusFound {
		t.Fatalf("callback status = %d body=%s", cb.Code, cb.Body.String())
	}
	sessionCookie := findCookie(cb, config.SessionCookieName)
	if sessionCookie == nil || sessionCookie.Value == "" {
		t.Fatal("callback must set fzs_session")
	}
	if tokenCalls != 1 || userCalls != 1 {
		t.Fatalf("token/user calls = %d/%d", tokenCalls, userCalls)
	}

	me := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/auth/me",
		cookies: []*http.Cookie{sessionCookie}})
	var user model.AuthUser
	if err := json.Unmarshal(me.Body.Bytes(), &user); err != nil {
		t.Fatalf("me json: %v", err)
	}
	if !user.LoggedIn || user.UID != "1234567890123456789" || user.Name != "测试用户" || !user.OAuthEnabled {
		t.Fatalf("me = %+v", user)
	}
	if strings.Contains(me.Body.String(), "oauth-token-value") {
		t.Fatal("/me leaked the access token")
	}

	// Logout invalidates the Redis session.
	lo := env.do(httpRequest{method: http.MethodPost, path: "/api/v1/auth/logout",
		cookies: []*http.Cookie{sessionCookie}})
	if lo.Code != http.StatusOK {
		t.Fatalf("logout status = %d", lo.Code)
	}
	me2 := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/auth/me",
		cookies: []*http.Cookie{sessionCookie}})
	_ = json.Unmarshal(me2.Body.Bytes(), &user)
	if user.LoggedIn {
		t.Fatal("session must be dead after logout")
	}

	// The plain `code` parameter is accepted too.
	login = env.do(httpRequest{method: http.MethodGet, path: "/api/v1/auth/zhihu/login"})
	stateCookie = findCookie(login, config.OAuthStateCookieName)
	cb2 := env.do(httpRequest{method: http.MethodGet,
		path:    "/api/v1/auth/zhihu/callback?code=code-2&state=" + stateCookie.Value,
		cookies: []*http.Cookie{stateCookie}})
	if cb2.Code != http.StatusFound {
		t.Fatalf("code callback status = %d body=%s", cb2.Code, cb2.Body.String())
	}
	if tokenCalls != 2 {
		t.Fatalf("token calls after code flow = %d", tokenCalls)
	}
}

func TestOAuthDisabledPaths(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	login := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/auth/zhihu/login"})
	if login.Code != http.StatusOK || !strings.Contains(login.Body.String(), `"oauth_enabled":false`) {
		t.Fatalf("disabled login = %d %s", login.Code, login.Body.String())
	}
	me := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/auth/me"})
	if !strings.Contains(me.Body.String(), `"oauth_enabled":false`) {
		t.Fatalf("me = %s", me.Body.String())
	}
	cb := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/auth/zhihu/callback?code=x"})
	if cb.Code != http.StatusBadRequest {
		t.Fatalf("disabled callback = %d", cb.Code)
	}
}

func TestSearchBeforeEngineIsNotReady(t *testing.T) {
	cfg := testConfig()
	st := repo.NewMemoryStore()
	cache := store.NewMemoryCache()
	logs := &bytes.Buffer{}
	server := NewServer(Deps{
		Config: cfg, Store: st, Cache: cache,
		Zhihu: zhihu.New(zhihu.Options{}), Engine: notReadyEngine{},
		Quota: quota.New(quota.Options{Cache: cache, Store: st, FreeLimit: 2, GlobalCap: 200}),
		OAuth: auth.New(auth.Options{}), Sessions: auth.NewSessionStore(cache, time.Hour),
		StorageMode: repo.ModeMemory, CacheMode: "memory", EngineMode: "unavailable",
		Logger: slog.New(slog.NewTextHandler(logs, nil)), Version: "test",
	})
	// Clarify still works via safe fallback questions.
	w := httptest.NewRecorder()
	server.Router().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/decisions/clarify",
		strings.NewReader(`{"decision_text":"要不要换个工作"}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("clarify fallback status = %d", w.Code)
	}
	var resp model.ClarifyResponse
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if len(resp.Questions) < 2 || !resp.Degraded {
		t.Fatalf("fallback clarify = %+v", resp)
	}
	uid := findCookie(w, config.UIDCookieName)
	search := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/decisions/"+resp.DecisionID+"/search", strings.NewReader(`{}`))
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(uid)
	server.Router().ServeHTTP(search, r)
	if search.Code != http.StatusServiceUnavailable {
		t.Fatalf("search without engine = %d", search.Code)
	}
}

// TestNoCookieSearchResolvesIdentityOnce is the Q-1 regression: a no-cookie
// request used to resolve identity twice (once in the handler, once in
// getDecision), emit two fzs_uid cookies and split ownership/quota. Search and
// simulate must mint exactly one anonymous owner, fail closed on another
// owner's decision, and never charge the fresh identity.
func TestNoCookieSearchResolvesIdentityOnce(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	decisionID, _ := env.createDecision() // owned by a different anon cookie

	w := env.search(decisionID, nil, nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("no-cookie search on another owner's decision = %d, want 404 body=%s", w.Code, w.Body.String())
	}
	if got := countSetCookies(w, config.UIDCookieName); got != 1 {
		t.Fatalf("no-cookie search set %d fzs_uid cookies, want exactly 1", got)
	}
	uid := findCookie(w, config.UIDCookieName)
	if uid == nil || uid.Value == "" {
		t.Fatal("no-cookie search must mint one fzs_uid cookie")
	}

	// The ownership failure happened before Charge, so the fresh anonymous owner
	// still has the full free quota (no split/double charge).
	q := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/quota/me", cookies: []*http.Cookie{uid}})
	var state model.QuotaState
	if err := json.Unmarshal(q.Body.Bytes(), &state); err != nil {
		t.Fatalf("quota json: %v body=%s", err, q.Body.String())
	}
	if state.Remaining != env.cfg.FreeDecisionQuota {
		t.Fatalf("fresh identity quota = %+v, want remaining %d", state, env.cfg.FreeDecisionQuota)
	}

	sim := env.do(httpRequest{
		method: http.MethodPost, path: "/api/v1/decisions/" + decisionID + "/simulate",
		body: `{"message":"我该退吗","round":1}`,
	})
	if sim.Code != http.StatusNotFound {
		t.Fatalf("no-cookie simulate on another owner's decision = %d, want 404 body=%s", sim.Code, sim.Body.String())
	}
	if got := countSetCookies(sim, config.UIDCookieName); got != 1 {
		t.Fatalf("no-cookie simulate set %d fzs_uid cookies, want exactly 1", got)
	}
}

// TestBYOKHeaderStrippedOnEveryEndpoint proves the router-level middleware hands
// handlers only the validated context value and never the raw header, so
// clarify/archive/feedback/hot/auth cannot forward X-DeepSeek-Key.
func TestBYOKHeaderStrippedOnEveryEndpoint(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	const key = "sk-test-secret-key-123456"
	var headerAfter, contextKey string
	var hadContext bool
	env.router.POST("/api/v1/__byok_probe", func(c *gin.Context) {
		headerAfter = c.Request.Header.Get("X-DeepSeek-Key")
		if value, ok := c.Get(byokContextKey); ok {
			contextKey, _ = value.(string)
			hadContext = true
		}
		c.Status(http.StatusNoContent)
	})

	w := env.do(httpRequest{method: http.MethodPost, path: "/api/v1/__byok_probe",
		headers: map[string]string{"X-DeepSeek-Key": key}})
	if w.Code != http.StatusNoContent {
		t.Fatalf("probe status = %d", w.Code)
	}
	if headerAfter != "" {
		t.Fatalf("raw X-DeepSeek-Key reached the handler: %q", headerAfter)
	}
	if !hadContext || contextKey != key {
		t.Fatalf("validated BYOK context = %q/%v, want the key", contextKey, hadContext)
	}

	// An invalid key is stripped as well and must not be promoted to context.
	headerAfter, contextKey, hadContext = "", "", false
	w = env.do(httpRequest{method: http.MethodPost, path: "/api/v1/__byok_probe",
		headers: map[string]string{"X-DeepSeek-Key": "short"}})
	if w.Code != http.StatusNoContent {
		t.Fatalf("invalid-key probe status = %d", w.Code)
	}
	if headerAfter != "" {
		t.Fatalf("invalid raw key reached the handler: %q", headerAfter)
	}
	if hadContext || contextKey != "" {
		t.Fatalf("invalid key was promoted to context: %q/%v", contextKey, hadContext)
	}
}

// TestOversizedQuestionIDIsCapped covers a client-supplied question_id that is
// far longer than any server-generated q1..q3 id. It must be truncated to a
// UTF-8-safe bound before prompts/persistence, without panicking.
func TestOversizedQuestionIDIsCapped(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	decisionID, cookies := env.createDecision()
	longID := strings.Repeat("问", 400)
	body, err := json.Marshal(map[string]any{
		"answers": []map[string]string{{"question_id": longID, "chip": "全亏"}},
	})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	w := env.do(httpRequest{method: http.MethodPost,
		path: "/api/v1/decisions/" + decisionID + "/search",
		body: string(body), cookies: cookies})
	if w.Code != http.StatusOK {
		t.Fatalf("oversized question_id search = %d body=%s", w.Code, w.Body.String())
	}
	env.engine.mu.Lock()
	answers := append([]model.ClarifyAnswer(nil), env.engine.lastAnswers...)
	env.engine.mu.Unlock()
	if len(answers) != 1 {
		t.Fatalf("engine answers = %+v, want 1", answers)
	}
	got := answers[0].QuestionID
	if !utf8.ValidString(got) {
		t.Fatalf("capped question_id is not valid UTF-8: %q", got)
	}
	if runeLen(got) > maxQuestionIDRunes {
		t.Fatalf("capped question_id has %d runes, want <= %d", runeLen(got), maxQuestionIDRunes)
	}
	if runeLen(got) <= 100 {
		t.Fatalf("question_id was rejected instead of capped: %q", got)
	}
}

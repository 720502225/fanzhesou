package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"fanzhesou/internal/engine"
	"fanzhesou/internal/model"
	"fanzhesou/internal/quota"
	"fanzhesou/internal/trace"
)

type searchRequest struct {
	Answers            []model.ClarifyAnswer `json:"answers"`
	IncludeCollections bool                  `json:"include_collections"`
	Regenerate         bool                  `json:"regenerate"`
}

// maxQuestionIDRunes bounds a client-supplied clarification question id before
// it is echoed into prompts or persisted. The server's own ids are q1..q3, so
// 128 runes is already generous; the cap is UTF-8 safe.
const maxQuestionIDRunes = 128

type searchMeta struct {
	DecisionID     string `json:"decision_id"`
	Mode           string `json:"mode"`
	QuotaRemaining int    `json:"quota_remaining"`
	CacheHit       bool   `json:"cache_hit"`
}

type searchDone struct {
	DecisionID     string                  `json:"decision_id"`
	EvidenceCount  int                     `json:"evidence_count"`
	CacheHit       bool                    `json:"cache_hit"`
	ElapsedMS      int64                   `json:"elapsed_ms"`
	LLMCalls       int                     `json:"llm_calls"`
	ZhihuCalls     int                     `json:"zhihu_calls"`
	QuotaRemaining int                     `json:"quota_remaining"`
	Mode           string                  `json:"decision_mode,omitempty"`
	Options        []model.DecisionOption  `json:"options,omitempty"`
	OptionRegrets  []model.OptionRegret    `json:"option_regrets,omitempty"`
	Summary        string                  `json:"summary,omitempty"`
	Verification   model.VerificationStats `json:"verification"`
}

// regretCount reports how many regret points one search produced. buy_or_not
// stores them at the top level, compare stores them per option.
func regretCount(result model.SearchResult) int {
	if len(result.OptionRegrets) > 0 {
		n := 0
		for _, opt := range result.OptionRegrets {
			n += len(opt.RegretPoints)
		}
		return n
	}
	return len(result.RegretPoints)
}

func engineUnavailable(e Engine) bool {
	switch e.(type) {
	case notReadyEngine, *notReadyEngine, nil:
		return true
	default:
		return false
	}
}

// handleSearch streams the dual-track reverse search.
func (s *Server) handleSearch(c *gin.Context) {
	started := time.Now()
	ctx := c.Request.Context()

	var req searchRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "请求内容不是合法 JSON"})
		return
	}
	if len(req.Answers) > 8 {
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "回答数量过多"})
		return
	}
	for i := range req.Answers {
		req.Answers[i].QuestionID = truncateRunes(strings.TrimSpace(req.Answers[i].QuestionID), maxQuestionIDRunes)
		req.Answers[i].Chip = truncateRunes(strings.TrimSpace(req.Answers[i].Chip), 80)
		req.Answers[i].Extra = truncateRunes(strings.TrimSpace(req.Answers[i].Extra), 300)
	}

	key, byok := byokKey(c)

	if engineUnavailable(s.engine) {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"code": "engine_unavailable", "message": "搜索服务暂未就绪，请稍后再试",
		})
		return
	}

	// All 402/quota/auth checks happen before the first SSE byte. Identity is
	// resolved once and reused for the decision lookup so a no-cookie request
	// cannot mint two fzs_uid cookies or charge a different owner.
	ident := s.currentIdentity(c)
	d, ok := s.getDecisionFor(c, ident)
	if !ok {
		return
	}
	// v0.6.1 BYOK abuse guard. This must run before the first SSE byte and
	// before any engine/Zhihu/DeepSeek call: BYOK is not free search, it only
	// replaces the DeepSeek key. Identity limit 25 and IP limit 50 are separate
	// UTC-day counters; anonymous free searches never enter this branch.
	if byok && s.quota != nil {
		allowed, code, _, limit, qerr := s.quota.AllowByokSearch(ctx, ident.UserKey, c.ClientIP(), s.cfg.ByokDailySearchLimit, s.cfg.ByokDailyIPLimit)
		if qerr != nil {
			s.logger.Error("byok daily limit check failed", "error", qerr)
			c.JSON(http.StatusServiceUnavailable, gin.H{"code": "quota_unavailable", "message": "额度服务暂不可用"})
			return
		}
		if !allowed {
			scope := "身份"
			if code == "byok_ip_limit" {
				scope = "IP"
			}
			c.JSON(http.StatusTooManyRequests, gin.H{
				"code":    code,
				"message": fmt.Sprintf("今日 BYOK 搜索次数已达上限（%d 次/%s，UTC 日），请明日 00:00 UTC 后再试", limit, scope),
			})
			return
		}
	}

	// v0.5 trace: the identity and decision are resolved, so the search trace
	// can be created before any quota/external work. The recorder rides on the
	// context for internal/engine/search, which fills the other nine sections.
	// This handler owns only the request section; Finalize runs on every return.
	tr := trace.New("search", d.ID, s.cfg.TraceLogEnabled, s.cfg.TraceLogDir)
	defer tr.Finalize()
	ctx = trace.WithRecorder(ctx, tr)
	answers := req.Answers
	if answers == nil {
		answers = []model.ClarifyAnswer{}
	}
	tr.Set("request", map[string]any{
		"decision_id":     d.ID,
		"decision_text":   d.DecisionText,
		"clarify_answers": answers,
		"cache_hits": map[string]any{
			"planner":  false,
			"preprobe": false,
			"search":   false,
		},
		"degraded": false,
	})

	remaining := 0
	mode := quota.ModeFree
	if byok {
		mode = quota.ModeByok
		if state, err := s.quota.StatusFor(ctx, ident.UserKey, true); err == nil {
			remaining = state.Remaining
		}
	} else {
		// Charge at successful search start, before any external LLM/Zhihu call.
		// The repo flag makes the charge idempotent per decision; a decision that
		// fails after this point keeps its charge (explicit policy: the free slot
		// covers the search attempt, not the engine outcome).
		state, err := s.quota.Charge(ctx, ident.UserKey, d.ID)
		if err != nil {
			switch {
			case errors.Is(err, quota.ErrExceeded), errors.Is(err, quota.ErrGlobalCap):
				s.writeFreeQuotaExceeded(c)
			default:
				s.logger.Error("quota charge failed", "error", err)
				c.JSON(http.StatusServiceUnavailable, gin.H{"code": "quota_unavailable", "message": "额度服务暂不可用"})
			}
			return
		}
		remaining = state.Remaining
	}

	c.Header("X-Decision-ID", d.ID)
	stream := s.newSSE(c)
	defer stream.close()

	engineCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	metaSent := false
	doneSent := false
	emit := func(name string, data any) {
		switch name {
		case "meta":
			if metaSent {
				return
			}
			metaSent = true
		case "done":
			doneSent = true
		}
		if err := stream.send(name, data); err != nil {
			cancel()
		}
	}

	emit("meta", searchMeta{DecisionID: d.ID, Mode: mode, QuotaRemaining: remaining, CacheHit: false})

	result, searchErr := s.engine.Search(engineCtx, d, req.Answers, key, emit)
	if searchErr != nil {
		s.logger.Warn("search failed", "decision_id", d.ID, "error", searchErr)
		emit("error", errorEvent{
			Code: "search_failed", Message: "这次搜索没能完成，可以重试或换个说法", Retryable: true,
			QuotaRemaining: intPtr(remaining),
		})
		return
	}

	// Merge only the fields this handler owns so the search engine's
	// request.cache_hits.planner/preprobe and any other request keys survive.
	tr.Merge("request", map[string]any{
		"degraded": result.Degraded,
		"cache_hits": map[string]any{
			"search": result.CacheHit,
		},
	})

	d.Status = model.DecisionSearched
	if raw, err := json.Marshal(req.Answers); err == nil {
		d.AnswersJSON = string(raw)
	}
	if raw, err := json.Marshal(result); err == nil {
		d.ResultJSON = string(raw)
	}
	if err := s.store.UpdateDecision(ctx, d); err != nil {
		s.logger.Warn("persist search result failed", "decision_id", d.ID, "error", err)
	}

	elapsedMS := time.Since(started).Milliseconds()
	// Counts and flags only: the decision topic, answers and summary never enter
	// the log. degraded=true means curated/fallback evidence without live signals.
	s.logger.Info("search done",
		"decision_id", d.ID,
		"mode", result.Mode,
		"evidence_count", len(result.Evidence),
		"regret_count", regretCount(result),
		"llm_calls", result.LLMCalls,
		"zhihu_calls", result.ZhihuCalls,
		"elapsed_ms", elapsedMS,
		"cache_hit", result.CacheHit,
		"degraded", result.Degraded,
	)

	if !doneSent {
		emit("done", searchDone{
			DecisionID:     d.ID,
			EvidenceCount:  len(result.Evidence),
			CacheHit:       result.CacheHit,
			ElapsedMS:      elapsedMS,
			LLMCalls:       result.LLMCalls,
			ZhihuCalls:     result.ZhihuCalls,
			QuotaRemaining: remaining,
			Mode:           result.Mode,
			Options:        result.Options,
			OptionRegrets:  result.OptionRegrets,
			Summary:        result.Summary,
			Verification:   result.Verification,
		})
	}
}

type simulateRequest struct {
	Message string             `json:"message"`
	Round   int                `json:"round"`
	Branch  string             `json:"branch"`
	History []model.SimMessage `json:"history"`
}

type simulateMeta struct {
	DecisionID string `json:"decision_id"`
	Round      int    `json:"round"`
	Mode       string `json:"mode"`
	Branch     string `json:"branch"`
}

// simulateDone is the final SSE payload of one future-self turn. v0.5 removed
// the per-round quick-reply chips: this struct deliberately has no `suggestions`
// field, so the value can never ship even if the engine still derives one (the
// engine's third return value is ignored on purpose and nothing is persisted).
type simulateDone struct {
	Round          int    `json:"round"`
	Branch         string `json:"branch"`
	Reply          string `json:"reply"`
	Citations      []int  `json:"citations"`
	CitationsDone  bool   `json:"citations_done"`
	QuotaRemaining int    `json:"quota_remaining"`
}

const maxSimulationRounds = 10

// maxSimulationBranchRunes matches decision_messages.branch VARCHAR(64).
const maxSimulationBranchRunes = 64

const defaultSimulationBranch = "default"

// normalizeSimulationBranch validates the optional request branch against the
// persisted result. compare requires an exact option label; buy_or_not only
// accepts the default branch and normalizes an omitted branch to it.
func normalizeSimulationBranch(result model.SearchResult, raw string) (string, bool) {
	branch := strings.TrimSpace(raw)
	if runeLen(branch) > maxSimulationBranchRunes {
		return "", false
	}
	if strings.EqualFold(strings.TrimSpace(result.Mode), "compare") {
		if branch == "" {
			return "", false
		}
		for _, option := range result.Options {
			if label := strings.TrimSpace(option.Label); label != "" && label == branch {
				return branch, true
			}
		}
		return "", false
	}
	if branch == "" || branch == defaultSimulationBranch {
		return defaultSimulationBranch, true
	}
	return "", false
}

func normalizeSimulationMessageBranch(branch string) string {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return defaultSimulationBranch
	}
	return branch
}

// simulateMetaEngine is the observation-only extension engine.Service already
// implements. The base Engine contract is unchanged; a fake without it still
// works and the trace records only the final reply.
type simulateMetaEngine interface {
	SimulateWithMeta(ctx context.Context, decision *model.Decision, result model.SearchResult, branch string, message string, round int, byokKey string) (engine.SimulateMeta, []int, []string, error)
}

// simulateTraceCards records the branch-visible evidence cards in the same
// order/numbering the model prompt sees. compare keeps only the chosen option's
// cards and renumbers 1..N; buy_or_not keeps every card. It never changes the
// result passed to the engine.
func simulateTraceCards(result model.SearchResult, branch string) []map[string]any {
	cards := make([]map[string]any, 0, len(result.Evidence))
	compare := strings.EqualFold(strings.TrimSpace(result.Mode), "compare")
	position := 0
	for _, card := range result.Evidence {
		if compare && strings.TrimSpace(card.Option) != branch {
			continue
		}
		position++
		n := card.N
		if compare || n <= 0 {
			// compare material is renumbered 1..N for the selected branch; a
			// card without an explicit number falls back to its position.
			n = position
		}
		cards = append(cards, map[string]any{
			"n":           n,
			"evidence_id": card.EvidenceID,
			"option":      card.Option,
			"title":       card.Title,
			"quote":       card.Quote,
		})
	}
	return cards
}

// simulateTraceHistory lists the prior messages of this branch, so the trace
// shows exactly what history the round was built on.
func simulateTraceHistory(messages []model.SimMessage, branch string) []map[string]any {
	out := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		if normalizeSimulationMessageBranch(m.Branch) != branch {
			continue
		}
		out = append(out, map[string]any{"round": m.Round, "role": m.Role})
	}
	return out
}

// handleSimulate streams one free-form future-self Agent turn. It never charges
// quota: the 10-round cap is the limit.
func (s *Server) handleSimulate(c *gin.Context) {
	started := time.Now()
	ctx := c.Request.Context()
	if engineUnavailable(s.engine) {
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "engine_unavailable", "message": "模拟服务暂未就绪"})
		return
	}
	var req simulateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "请求内容不是合法 JSON"})
		return
	}
	message := strings.TrimSpace(req.Message)
	if runeLen(message) < 1 || runeLen(message) > 1000 {
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "消息需在 1 到 1000 字之间"})
		return
	}

	key, byok := byokKey(c)
	ident := s.currentIdentity(c)
	d, ok := s.getDecisionFor(c, ident)
	if !ok {
		return
	}

	var result model.SearchResult
	if raw := strings.TrimSpace(d.ResultJSON); raw != "" && raw != "{}" {
		if err := json.Unmarshal([]byte(raw), &result); err != nil || len(result.Evidence) == 0 {
			c.JSON(http.StatusConflict, gin.H{"code": "no_search", "message": "先完成一次反向搜索，再来和未来的自己聊"})
			return
		}
	} else {
		c.JSON(http.StatusConflict, gin.H{"code": "no_search", "message": "先完成一次反向搜索，再来和未来的自己聊"})
		return
	}

	branch, ok := normalizeSimulationBranch(result, req.Branch)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_branch", "message": "branch 必须是该决策的一个有效选项"})
		return
	}

	existing, err := s.store.ListMessages(ctx, d.ID)
	if err != nil {
		s.logger.Error("load messages failed", "decision_id", d.ID, "error", err)
	}
	futureSelf := 0
	for _, m := range existing {
		if normalizeSimulationMessageBranch(m.Branch) != branch {
			continue
		}
		if m.Role == "future_self" {
			futureSelf++
		}
	}
	if futureSelf >= maxSimulationRounds {
		c.JSON(http.StatusConflict, gin.H{"code": "round_limit", "message": "这个决策已经聊满 10 轮了，可以先看看归档"})
		return
	}
	round := req.Round
	if round <= 0 {
		round = futureSelf + 1
	}
	if round != futureSelf+1 || round > maxSimulationRounds {
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_round", "message": "轮次不连续，请从第 1 轮开始"})
		return
	}

	// v0.5 trace: branch/round are validated and the prior history is loaded, so
	// no rejected request produces a file. Sections are filled after the turn,
	// but the recorder is attached now for any engine-side observation.
	tr := trace.New("simulate", d.ID, s.cfg.TraceLogEnabled, s.cfg.TraceLogDir)
	defer tr.Finalize()
	ctx = trace.WithRecorder(ctx, tr)
	tr.Set("request", map[string]any{
		"decision_id":  d.ID,
		"branch":       branch,
		"round":        round,
		"user_message": message,
	})
	tr.Set("cards", simulateTraceCards(result, branch))
	tr.Set("history_rounds", simulateTraceHistory(existing, branch))
	recordSimTrace := func(final string, simMeta engine.SimulateMeta) {
		tr.Set("raw_reply", simMeta.RawReply)
		tr.Set("retry_triggered", simMeta.RetryTriggered)
		tr.Set("retry_reason", simMeta.RetryReason)
		tr.Set("final_reply", final)
		tr.Set("timing", map[string]any{"elapsed_ms": time.Since(started).Milliseconds()})
	}

	mode := quota.ModeFree
	if byok {
		mode = quota.ModeByok
	}
	remaining := 0
	if state, err := s.quota.StatusFor(ctx, ident.UserKey, byok); err == nil {
		remaining = state.Remaining
	}

	if ms, ok := s.store.(messageStore); ok {
		if err := ms.SaveMessageFor(ctx, d.ID, &model.SimMessage{Role: "user", Branch: branch, Content: message, Round: round}); err != nil {
			s.logger.Warn("save user message failed", "decision_id", d.ID, "error", err)
		}
	}

	c.Header("X-Decision-ID", d.ID)
	stream := s.newSSE(c)
	defer stream.close()
	_ = stream.send("meta", simulateMeta{DecisionID: d.ID, Round: round, Mode: mode, Branch: branch})

	var reply string
	var citations []int
	var simMeta engine.SimulateMeta
	var simErr error
	if metaEngine, ok := s.engine.(simulateMetaEngine); ok {
		simMeta, citations, _, simErr = metaEngine.SimulateWithMeta(ctx, d, result, branch, message, round, key)
		reply = simMeta.FinalReply
	} else {
		reply, citations, _, simErr = s.engine.Simulate(ctx, d, result, branch, message, round, key)
		simMeta.FinalReply = reply
	}
	if simErr != nil {
		recordSimTrace("", simMeta)
		s.logger.Warn("simulate failed", "decision_id", d.ID, "error", simErr)
		msg := "对话服务暂时不可用，请重试"
		if !errors.Is(simErr, engine.ErrLLMUnavailable) && !errors.Is(simErr, engine.ErrSimulationBlocked) {
			msg = "这一轮没有回复成功，请重试"
		}
		_ = stream.send("error", errorEvent{
			Code: "simulate_failed", Message: msg, Retryable: true,
			QuotaRemaining: intPtr(remaining),
		})
		return
	}
	reply = strings.TrimSpace(reply)
	if reply == "" {
		recordSimTrace("", simMeta)
		_ = stream.send("error", errorEvent{Code: "simulate_empty", Message: "这次没有生成内容，可以换个问法", Retryable: true})
		return
	}

	if ms, ok := s.store.(messageStore); ok {
		if err := ms.SaveMessageFor(ctx, d.ID, &model.SimMessage{
			Role: "future_self", Branch: branch, Content: reply, Citations: citations, Round: round,
		}); err != nil {
			s.logger.Warn("save reply failed", "decision_id", d.ID, "error", err)
		}
	}

	// Emit the reply in small chunks so the browser renders it progressively.
	for _, chunk := range chunkRunes(reply, 24) {
		if err := stream.send("token", gin.H{"text": chunk}); err != nil {
			break
		}
	}

	if msgs, err := s.store.ListMessages(ctx, d.ID); err == nil {
		if raw, err := json.Marshal(msgs); err == nil {
			d.SimJSON = string(raw)
		}
	}
	d.Status = model.DecisionSimulated
	if err := s.store.UpdateDecision(ctx, d); err != nil {
		s.logger.Warn("persist simulation failed", "decision_id", d.ID, "error", err)
	}
	// Record the reply actually streamed (after trimming), with the engine's raw
	// output and retry decision alongside it.
	recordSimTrace(reply, simMeta)

	// Branch label and counts only; neither the user message nor the reply is logged.
	s.logger.Info("simulate done",
		"decision_id", d.ID,
		"branch", branch,
		"round", round,
		"citations_count", len(citations),
	)

	_ = stream.send("done", simulateDone{
		Round: round, Branch: branch, Reply: reply, Citations: citations, CitationsDone: len(citations) > 0, QuotaRemaining: remaining,
	})
}

func chunkRunes(s string, size int) []string {
	if size <= 0 {
		return []string{s}
	}
	r := []rune(s)
	if len(r) == 0 {
		return nil
	}
	out := make([]string, 0, (len(r)+size-1)/size)
	for i := 0; i < len(r); i += size {
		end := i + size
		if end > len(r) {
			end = len(r)
		}
		out = append(out, string(r[i:end]))
	}
	return out
}

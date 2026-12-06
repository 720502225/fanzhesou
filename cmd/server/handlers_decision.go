package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"fanzhesou/internal/engine"
	"fanzhesou/internal/model"
	"fanzhesou/internal/quota"
	"fanzhesou/internal/trace"
)

// clarifyByokEngine lets a real engine use the browser-supplied DeepSeek key for
// the one heuristic clarify call. It is optional so old fakes/tests keep working.
type clarifyByokEngine interface {
	ClarifyByok(ctx context.Context, decision *model.Decision, background string, byokKey string) ([]model.ClarifyQuestion, error)
	ClarifyWithMetaByok(ctx context.Context, decision *model.Decision, background string, byokKey string) ([]model.ClarifyQuestion, engine.ClarifyMeta, error)
}

// clarifyMetaEngine is the observation-only extension engine.Service already
// implements. The base Engine contract stays unchanged, so a test fake without
// ClarifyWithMeta still works; the handler then records only the fields it can
// observe itself.
type clarifyMetaEngine interface {
	ClarifyWithMeta(ctx context.Context, decision *model.Decision, background string) ([]model.ClarifyQuestion, engine.ClarifyMeta, error)
}

var zhihuQuestionURLRE = regexp.MustCompile(`https?://(?:www\.)?zhihu\.com/question/\d+`)

type clarifyRequest struct {
	DecisionText string `json:"decision_text"`
	Source       string `json:"source"`
}

func (s *Server) handleClarify(c *gin.Context) {
	started := time.Now()
	ctx := c.Request.Context()
	var req clarifyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "请求内容不是合法 JSON"})
		return
	}
	text := strings.TrimSpace(req.DecisionText)
	if runeLen(text) < 1 || runeLen(text) > 1000 {
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "决策描述需在 1 到 1000 字之间"})
		return
	}
	source := strings.TrimSpace(req.Source)
	switch source {
	case "", "manual":
		source = "manual"
	case "zhihu", "hot":
	default:
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "source 只能是 manual|zhihu|hot"})
		return
	}

	// v0.6.1 abuse guard: count clarify per client IP per UTC day before any
	// Zhihu question fetch or DeepSeek call. It protects both anonymous
	// server-key use and BYOK (BYOK only replaces DeepSeek, not the retrieval
	// budget or the clarify call itself).
	if s.quota != nil {
		allowed, _, qerr := s.quota.AllowClarifyIP(ctx, c.ClientIP(), s.cfg.ClarifyDailyIPLimit)
		if qerr != nil {
			s.logger.Error("clarify daily limit check failed", "error", qerr)
			c.JSON(http.StatusServiceUnavailable, gin.H{"code": "quota_unavailable", "message": "额度服务暂不可用"})
			return
		}
		if !allowed {
			c.JSON(http.StatusTooManyRequests, gin.H{
				"code":    "clarify_daily_limit",
				"message": fmt.Sprintf("今日 Clarify 次数已达上限（%d 次/IP，UTC 日），请明日 00:00 UTC 后再试", s.cfg.ClarifyDailyIPLimit),
			})
			return
		}
	}
	key, byok := byokKey(c)

	ident := s.currentIdentity(c)
	decision := &model.Decision{
		UserKey:      ident.UserKey,
		DecisionText: text,
		Status:       model.DecisionClarifying,
	}
	background := ""
	degraded := false
	if link := zhihuQuestionURLRE.FindString(text); link != "" {
		decision.SourceURL = normalizeQuestionURL(link)
		if s.zhihu != nil && s.zhihu.HasSecret() {
			if answers, err := s.zhihu.QuestionAnswers(ctx, decision.SourceURL, 5); err == nil && answers != nil {
				parts := make([]string, 0, len(answers.Items))
				for _, a := range answers.Items {
					if a.CleanSummary != "" {
						parts = append(parts, strings.TrimSpace(a.CleanSummary))
					}
					if len(parts) >= 5 {
						break
					}
				}
				background = truncateRunes(strings.Join(parts, "\n"), 1200)
			} else if err != nil {
				degraded = true
			}
		}
	}

	// ClarifyWithMeta is the engine-side observation hook: the pre-probe query,
	// the raw returned Zhihu titles and the fallback flag. A plain Engine (the
	// not-ready placeholder or an older fake) is still accepted; the trace then
	// simply has no pre-probe detail.
	var clarifyMeta engine.ClarifyMeta
	var questions []model.ClarifyQuestion
	var err error
	switch {
	case byok:
		if byokEngine, ok := s.engine.(clarifyByokEngine); ok {
			questions, clarifyMeta, err = byokEngine.ClarifyWithMetaByok(ctx, decision, background, key)
		} else if metaEngine, ok := s.engine.(clarifyMetaEngine); ok {
			questions, clarifyMeta, err = metaEngine.ClarifyWithMeta(ctx, decision, background)
		} else {
			questions, err = s.engine.Clarify(ctx, decision, background)
		}
	default:
		if metaEngine, ok := s.engine.(clarifyMetaEngine); ok {
			questions, clarifyMeta, err = metaEngine.ClarifyWithMeta(ctx, decision, background)
		} else {
			questions, err = s.engine.Clarify(ctx, decision, background)
		}
	}
	handlerFallback := false
	rawQuestionCount := len(questions)
	if err != nil || len(questions) == 0 {
		questions = fallbackClarifyQuestions()
		degraded = true
		handlerFallback = true
	}
	questions = sanitizeClarifyQuestions(questions)
	// sanitizeClarifyQuestions itself falls back to the deterministic bank when
	// fewer than two usable questions remain.
	if !handlerFallback && rawQuestionCount < 2 {
		handlerFallback = true
	}

	if err := s.store.CreateDecision(ctx, decision); err != nil {
		s.logger.Error("create decision failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"code": "storage_error", "message": "创建决策失败"})
		return
	}
	if raw, err := json.Marshal(questions); err == nil {
		decision.ClarifyJSON = string(raw)
		if err := s.store.UpdateDecision(ctx, decision); err != nil {
			s.logger.Warn("persist clarify questions failed", "error", err)
		}
	}

	// The decision now exists, so the clarify trace can carry a real
	// decision_id. Finalize writes latest_clarify.json; nothing in the response
	// or generation flow depends on the recorder.
	tr := trace.New("clarify", decision.ID, s.cfg.TraceLogEnabled, s.cfg.TraceLogDir)
	defer tr.Finalize()
	ctx = trace.WithRecorder(ctx, tr)
	recordClarifyTrace(tr, decision, text, source, clarifyMeta, questions, handlerFallback, time.Since(started))

	matched := s.matchCollections(ctx, ident, text)
	state, qerr := s.quota.StatusFor(ctx, ident.UserKey, false)
	if qerr != nil {
		s.logger.Warn("quota status failed", "error", qerr)
		state = model.QuotaState{Mode: quota.ModeFree, Limit: s.cfg.FreeDecisionQuota, Remaining: s.cfg.FreeDecisionQuota}
	}
	c.JSON(http.StatusOK, model.ClarifyResponse{
		DecisionID:         decision.ID,
		Questions:          questions,
		MatchedCollections: matched,
		OAuthEnabled:       s.cfg.OAuthEnabled(),
		Quota:              state,
		Background:         background,
		Degraded:           degraded,
	})
}

// recordClarifyTrace fills the four clarify sections. It is observation-only:
// the request/preprobe/questions/timing values never flow back into the
// response or the persisted decision. trace.Finalize adds trace_id and the
// recorder timestamp and writes latest_clarify.json.
func recordClarifyTrace(tr *trace.Recorder, decision *model.Decision, text, source string, meta engine.ClarifyMeta, questions []model.ClarifyQuestion, handlerFallback bool, elapsed time.Duration) {
	queries := make([]string, 0, 1)
	if query := strings.TrimSpace(meta.PreprobeQuery); query != "" {
		queries = append(queries, query)
	}
	titles := append([]string(nil), meta.PreprobeTitles...)
	if titles == nil {
		titles = []string{}
	}
	tr.Set("request", map[string]any{
		"decision_id":   decision.ID,
		"decision_text": text,
		"source":        source,
	})
	tr.Set("preprobe", map[string]any{
		"queries":       queries,
		"raw_titles":    titles,
		"used_fallback": meta.UsedFallback || handlerFallback,
		"degraded":      meta.Degraded || handlerFallback,
	})
	tr.Set("questions", questions)
	tr.Set("timing", map[string]any{"elapsed_ms": elapsed.Milliseconds()})
}

func sanitizeClarifyQuestions(in []model.ClarifyQuestion) []model.ClarifyQuestion {
	out := make([]model.ClarifyQuestion, 0, 3)
	seen := map[string]struct{}{}
	for _, q := range in {
		if len(out) >= 3 {
			break
		}
		text := strings.TrimSpace(q.Text)
		if text == "" || runeLen(text) > 120 {
			continue
		}
		id := strings.TrimSpace(q.ID)
		if id == "" {
			id = "q" + string(rune('1'+len(out)))
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		chips := make([]string, 0, 4)
		for _, chip := range q.Chips {
			chip = strings.TrimSpace(chip)
			if chip == "" || runeLen(chip) > 40 {
				continue
			}
			chips = append(chips, chip)
			if len(chips) == 4 {
				break
			}
		}
		if len(chips) < 3 {
			continue
		}
		out = append(out, model.ClarifyQuestion{ID: id, Text: text, Chips: chips, AllowExtra: true})
	}
	if len(out) < 2 {
		return fallbackClarifyQuestions()
	}
	return out
}

func fallbackClarifyQuestions() []model.ClarifyQuestion {
	return []model.ClarifyQuestion{
		{ID: "q1", Text: "如果之后反悔，你大概会亏多少？", Chips: []string{"基本全亏", "能回一半", "几乎无损"}, AllowExtra: true},
		{ID: "q2", Text: "这笔支出最坏会影响你哪个部分？", Chips: []string{"现金流", "时间和精力", "居住空间"}, AllowExtra: true},
		{ID: "q3", Text: "你现在更在意哪种代价？", Chips: []string{"钱", "时间", "折腾"}, AllowExtra: true},
	}
}

func normalizeQuestionURL(raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.Replace(raw, "http://", "https://", 1)
	return raw
}

// matchCollections only runs for an OAuth-logged-in user with a real session token.
// It never falls back to the Access Secret owner's data.
func (s *Server) matchCollections(ctx context.Context, ident identity, text string) []model.MatchedCollection {
	if !ident.LoggedIn || s.zhihu == nil || ident.Session.AccessToken == "" {
		return []model.MatchedCollection{}
	}
	// Clarify enrichment must not fail because the client closed the connection.
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	favlists, err := s.zhihu.UserFavlists(cctx, ident.Session.AccessToken, 50)
	if err != nil || len(favlists) == 0 {
		return []model.MatchedCollection{}
	}
	lowerText := strings.ToLower(text)
	type scored struct {
		item  model.MatchedCollection
		score int
	}
	candidates := make([]scored, 0, len(favlists))
	for _, fav := range favlists {
		title := strings.TrimSpace(fav.Title)
		if title == "" {
			continue
		}
		score := ngramMatchScore(strings.ToLower(title), lowerText)
		if score < 2 {
			continue
		}
		candidates = append(candidates, scored{
			item: model.MatchedCollection{
				Title:  truncateRunes(title, 60),
				URL:    fav.CleanURL,
				Reason: "收藏夹标题与你的决策主题相关",
			},
			score: score,
		})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].item.Title < candidates[j].item.Title
	})
	out := make([]model.MatchedCollection, 0, 3)
	for _, cand := range candidates {
		if len(out) >= 3 {
			break
		}
		out = append(out, cand.item)
	}
	return out
}

// ngramMatchScore counts how many 2-grams of needle appear in haystack.
func ngramMatchScore(needle, haystack string) int {
	r := []rune(needle)
	if len(r) < 2 {
		return 0
	}
	seen := map[string]struct{}{}
	score := 0
	for i := 0; i+1 < len(r); i++ {
		gram := string(r[i : i+2])
		if strings.TrimSpace(gram) == "" {
			continue
		}
		if _, ok := seen[gram]; ok {
			continue
		}
		seen[gram] = struct{}{}
		if strings.Contains(haystack, gram) {
			score++
		}
	}
	return score
}

// ---- quota ----

func (s *Server) handleQuotaMe(c *gin.Context) {
	ident := s.currentIdentity(c)
	_, byok := byokKey(c)
	state, err := s.quota.StatusFor(c.Request.Context(), ident.UserKey, byok)
	if err != nil {
		s.logger.Error("quota status failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"code": "quota_error", "message": "额度读取失败"})
		return
	}
	c.JSON(http.StatusOK, state)
}

// quotaExceededBody is the exact 402 contract body.
type quotaExceededBody struct {
	Code      string `json:"code"`
	Remaining int    `json:"remaining"`
	Message   string `json:"message"`
}

const freeQuotaMessage = "免费体验已用完，填入你的 DeepSeek Key 可继续；不占免费次数，DeepSeek 费用由你的账户承担，知乎检索仍使用站方额度"

func (s *Server) writeFreeQuotaExceeded(c *gin.Context) {
	c.JSON(http.StatusPaymentRequired, quotaExceededBody{
		Code:      "free_quota_exceeded",
		Remaining: 0,
		Message:   freeQuotaMessage,
	})
}

// ---- decisions archive ----

type decisionArchive struct {
	model.Decision
	Clarify  []model.ClarifyQuestion `json:"clarify,omitempty"`
	Result   *model.SearchResult     `json:"result,omitempty"`
	Messages []model.SimMessage      `json:"sim_messages,omitempty"`
}

func (s *Server) handleListDecisions(c *gin.Context) {
	ident := s.currentIdentity(c)
	limit := clampInt(c.Query("limit"), 20, 1, 100)
	items, err := s.store.ListDecisions(c.Request.Context(), ident.UserKey, limit)
	if err != nil {
		s.logger.Error("list decisions failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"code": "storage_error", "message": "读取决策列表失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (s *Server) handleGetDecision(c *gin.Context) {
	d, _, ok := s.getDecision(c)
	if !ok {
		return
	}
	archive := decisionArchive{Decision: *d}
	if raw := strings.TrimSpace(d.ClarifyJSON); raw != "" && raw != "[]" {
		_ = json.Unmarshal([]byte(raw), &archive.Clarify)
	}
	if raw := strings.TrimSpace(d.ResultJSON); raw != "" && raw != "{}" {
		var result model.SearchResult
		if err := json.Unmarshal([]byte(raw), &result); err == nil && len(result.Evidence) > 0 {
			archive.Result = &result
		}
	}
	if msgs, err := s.store.ListMessages(c.Request.Context(), d.ID); err == nil {
		archive.Messages = msgs
	}
	c.JSON(http.StatusOK, archive)
}

type outcomeRequest struct {
	Outcome      string  `json:"outcome"`
	SavedCostCNY float64 `json:"saved_cost_cny"`
}

func (s *Server) handleOutcome(c *gin.Context) {
	d, _, ok := s.getDecision(c)
	if !ok {
		return
	}
	var req outcomeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "请求内容不是合法 JSON"})
		return
	}
	switch req.Outcome {
	case "dissuaded":
		d.Status = model.DecisionDissuaded
	case "committed":
		d.Status = model.DecisionCommitted
	default:
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "outcome 只能是 dissuaded|committed"})
		return
	}
	if req.SavedCostCNY < 0 || req.SavedCostCNY > 1e9 {
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "saved_cost_cny 超出范围"})
		return
	}
	d.Outcome = req.Outcome
	d.SavedCostCNY = req.SavedCostCNY
	if err := s.store.UpdateDecision(c.Request.Context(), d); err != nil {
		s.logger.Error("update outcome failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"code": "storage_error", "message": "保存结果失败"})
		return
	}
	s.handleGetDecision(c)
}

// ---- message store extension ----

type messageStore interface {
	SaveMessageFor(ctx context.Context, decisionID string, m *model.SimMessage) error
}

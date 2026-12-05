package main

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"fanzhesou/internal/model"
	"fanzhesou/internal/quota"
)

var zhihuQuestionURLRE = regexp.MustCompile(`https?://(?:www\.)?zhihu\.com/question/\d+`)

type clarifyRequest struct {
	DecisionText string `json:"decision_text"`
	Source       string `json:"source"`
}

func (s *Server) handleClarify(c *gin.Context) {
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

	questions, err := s.engine.Clarify(ctx, decision, background)
	if err != nil || len(questions) == 0 {
		questions = fallbackClarifyQuestions()
		degraded = true
	}
	questions = sanitizeClarifyQuestions(questions)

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
		{ID: "q1", Text: "如果三个月后想退出，你能收回多少成本？", Chips: []string{"基本全亏", "能回一半", "几乎无损"}, AllowExtra: true},
		{ID: "q2", Text: "这笔支出最坏会影响你哪个部分？", Chips: []string{"现金流", "时间和精力", "居住空间"}, AllowExtra: true},
		{ID: "q3", Text: "你现在更在意哪种成本？", Chips: []string{"钱", "时间", "心情"}, AllowExtra: true},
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

const freeQuotaMessage = "2 次免费体验已用完，填入你的 DeepSeek API Key 即可继续无限使用"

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

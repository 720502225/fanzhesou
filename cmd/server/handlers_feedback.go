package main

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"fanzhesou/internal/model"
)

type feedbackRequest struct {
	Topic             string   `json:"topic"`
	DecisionSummary   string   `json:"decision_summary"`
	Verdict           string   `json:"verdict"`
	UsageDuration     string   `json:"usage_duration"`
	ActualExitCostCNY float64  `json:"actual_exit_cost_cny"`
	ExitCostDetail    string   `json:"exit_cost_detail"`
	HitRegretPoints   []string `json:"hit_regret_points"`
	ComplaintText     string   `json:"complaint_text"`
}

var validVerdicts = map[string]struct{}{
	"regret_heavy": {}, "regret_mild": {}, "worth_it": {},
}

// buildFeedback validates and normalizes the shared feedback payload.
func (s *Server) buildFeedback(c *gin.Context, body feedbackRequest, decisionID, source string) (*model.Feedback, bool) {
	body.Topic = strings.TrimSpace(body.Topic)
	body.DecisionSummary = strings.TrimSpace(body.DecisionSummary)
	body.Verdict = strings.TrimSpace(body.Verdict)
	body.UsageDuration = truncateRunes(strings.TrimSpace(body.UsageDuration), 64)
	body.ExitCostDetail = truncateRunes(strings.TrimSpace(body.ExitCostDetail), 500)
	body.ComplaintText = strings.TrimSpace(body.ComplaintText)

	if n := runeLen(body.Topic); n < 1 || n > 120 {
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "topic 需在 1 到 120 字之间"})
		return nil, false
	}
	if n := runeLen(body.ComplaintText); n < 1 || n > 2000 {
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "complaint_text 需在 1 到 2000 字之间"})
		return nil, false
	}
	body.DecisionSummary = truncateRunes(body.DecisionSummary, 500)
	if body.DecisionSummary == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "decision_summary 不能为空"})
		return nil, false
	}
	if _, ok := validVerdicts[body.Verdict]; !ok {
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "verdict 只能是 regret_heavy|regret_mild|worth_it"})
		return nil, false
	}
	if body.ActualExitCostCNY < 0 || body.ActualExitCostCNY > 1e9 {
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "actual_exit_cost_cny 超出范围"})
		return nil, false
	}
	points := make([]string, 0, 8)
	for _, p := range body.HitRegretPoints {
		p = truncateRunes(strings.TrimSpace(p), 120)
		if p == "" {
			continue
		}
		points = append(points, p)
		if len(points) == 8 {
			break
		}
	}
	ident := s.currentIdentity(c)
	return &model.Feedback{
		DecisionID:      decisionID,
		UserKey:         ident.UserKey,
		Topic:           body.Topic,
		DecisionSummary: body.DecisionSummary,
		Verdict:         body.Verdict,
		UsageDuration:   body.UsageDuration,
		ActualExitCNY:   body.ActualExitCostCNY,
		ExitCostDetail:  body.ExitCostDetail,
		HitRegretPoints: points,
		ComplaintText:   body.ComplaintText,
		Source:          source,
	}, true
}

// addFeedback persists a feedback row and returns it with the fresh topic stats.
func (s *Server) addFeedback(c *gin.Context, f *model.Feedback) {
	if err := s.store.AddFeedback(c.Request.Context(), f); err != nil {
		s.logger.Error("add feedback failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"code": "storage_error", "message": "反馈保存失败"})
		return
	}
	stats, err := s.store.FeedbackStats(c.Request.Context(), f.Topic)
	if err != nil {
		s.logger.Warn("feedback stats failed", "error", err)
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "feedback": f, "stats": stats})
}

func (s *Server) handleDecisionFeedback(c *gin.Context) {
	d, _, ok := s.getDecision(c)
	if !ok {
		return
	}
	var body feedbackRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "请求内容不是合法 JSON"})
		return
	}
	if strings.TrimSpace(body.Topic) == "" {
		body.Topic = truncateRunes(strings.TrimSpace(d.DecisionText), 120)
	}
	if strings.TrimSpace(body.DecisionSummary) == "" {
		body.DecisionSummary = truncateRunes(strings.TrimSpace(d.DecisionText), 500)
	}
	f, ok := s.buildFeedback(c, body, d.ID, "archived")
	if !ok {
		return
	}
	s.addFeedback(c, f)
}

func (s *Server) handlePublicFeedback(c *gin.Context) {
	var body feedbackRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "请求内容不是合法 JSON"})
		return
	}
	f, ok := s.buildFeedback(c, body, "", "public")
	if !ok {
		return
	}
	s.addFeedback(c, f)
}

func (s *Server) handleListFeedback(c *gin.Context) {
	q := truncateRunes(strings.TrimSpace(c.Query("q")), 200)
	verdict := strings.TrimSpace(c.Query("verdict"))
	if verdict != "" {
		if _, ok := validVerdicts[verdict]; !ok {
			c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "verdict 参数不合法"})
			return
		}
	}
	limit := clampInt(c.Query("limit"), 20, 1, 100)
	items, err := s.store.ListFeedback(c.Request.Context(), q, verdict, limit)
	if err != nil {
		s.logger.Error("list feedback failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"code": "storage_error", "message": "反馈读取失败"})
		return
	}
	stats, err := s.store.FeedbackStats(c.Request.Context(), q)
	if err != nil {
		s.logger.Warn("feedback stats failed", "error", err)
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "stats": stats})
}

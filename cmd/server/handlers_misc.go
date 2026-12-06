package main

import (
	"net/http"
	"runtime"
	"time"

	"github.com/gin-gonic/gin"
)

// handleHealth is a secret-free readiness snapshot. It deliberately does not
// include the DSN, Redis password, API keys or the OAuth app key.
func (s *Server) handleHealth(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"ok":      true,
		"version": s.version,
		"time":    s.now().UTC().Format(time.RFC3339),
		// quota_date is the server's local day bucket used by the Redis quota
		// counters. It is deliberately explicit: deriving it from the UTC
		// timestamp in a +08:00 demo breaks the ledger right after local
		// midnight, when the UTC date is still yesterday.
		"quota_date":          s.now().Format("2006-01-02"),
		"go":                  runtime.Version(),
		"storage":             s.storageMode,
		"cache":               s.cacheMode,
		"engine":              s.engineMode,
		"oauth_enabled":       s.cfg.OAuthEnabled(),
		"zhihu_configured":    s.cfg.ZhihuConfigured(),
		"deepseek_server_key": s.cfg.DeepSeekConfigured(),
		// Static numeric caps only (never per-user remaining or secrets), so an
		// operator/QA can verify the v0.6.1 .env without calling a paid API.
		"limits": gin.H{
			"zhihu_max_calls":         s.cfg.ZhihuMaxCalls,
			"global_max_calls":        s.cfg.GlobalMaxCalls,
			"hot_list_max_calls":      s.cfg.HotListMaxCalls,
			"question_max_calls":      s.cfg.QuestionMaxCalls,
			"user_data_max_calls":     s.cfg.UserDataMaxCalls,
			"byok_daily_search_limit": s.cfg.ByokDailySearchLimit,
			"byok_daily_ip_limit":     s.cfg.ByokDailyIPLimit,
			"clarify_daily_ip_limit":  s.cfg.ClarifyDailyIPLimit,
		},
	})
}

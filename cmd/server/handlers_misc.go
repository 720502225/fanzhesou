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
		"ok":                  true,
		"version":             s.version,
		"time":                s.now().UTC().Format(time.RFC3339),
		"go":                  runtime.Version(),
		"storage":             s.storageMode,
		"cache":               s.cacheMode,
		"engine":              s.engineMode,
		"oauth_enabled":       s.cfg.OAuthEnabled(),
		"zhihu_configured":    s.cfg.ZhihuConfigured(),
		"deepseek_server_key": s.cfg.DeepSeekConfigured(),
	})
}

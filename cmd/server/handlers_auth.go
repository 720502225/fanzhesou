package main

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"fanzhesou/internal/auth"
	"fanzhesou/internal/config"
	"fanzhesou/internal/model"
)

func (s *Server) handleOAuthLogin(c *gin.Context) {
	if !s.cfg.OAuthEnabled() || s.oauth == nil || !s.oauth.Enabled() {
		c.JSON(http.StatusOK, gin.H{
			"oauth_enabled": false,
			"message":       "知乎登录未配置，匿名也可以完整使用",
		})
		return
	}
	state, err := auth.NewState()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "oauth_error", "message": "登录初始化失败"})
		return
	}
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     config.OAuthStateCookieName,
		Value:    state,
		Path:     "/api/v1/auth/zhihu",
		MaxAge:   int(s.cfg.OAuthStateTTL.Seconds()),
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	c.Redirect(http.StatusFound, s.oauth.BuildAuthorizeURL(state))
}

func (s *Server) handleOAuthCallback(c *gin.Context) {
	// authorization_code is preferred; code is accepted for compatibility.
	code := strings.TrimSpace(c.Query("authorization_code"))
	if code == "" {
		code = strings.TrimSpace(c.Query("code"))
	}
	state := strings.TrimSpace(c.Query("state"))
	cookieState := cookieValue(c, config.OAuthStateCookieName)
	s.clearStateCookie(c)

	if !s.cfg.OAuthEnabled() || s.oauth == nil || !s.oauth.Enabled() {
		c.JSON(http.StatusBadRequest, gin.H{"code": "oauth_disabled", "message": "知乎登录未配置"})
		return
	}
	if code == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": "oauth_missing_code", "message": "知乎授权缺少 code"})
		return
	}
	if cookieState == "" || state == "" || subtle.ConstantTimeCompare([]byte(cookieState), []byte(state)) != 1 {
		c.JSON(http.StatusBadRequest, gin.H{"code": "oauth_state_invalid", "message": "登录状态已过期，请重新发起登录"})
		return
	}

	token, err := s.oauth.ExchangeCode(c.Request.Context(), code)
	if err != nil {
		s.logger.Warn("oauth exchange failed", "error", err)
		c.JSON(http.StatusBadRequest, gin.H{"code": "oauth_exchange_failed", "message": "知乎授权失败，请重试"})
		return
	}
	user, err := s.oauth.FetchUser(c.Request.Context(), token.AccessToken)
	if err != nil {
		s.logger.Warn("oauth user fetch failed", "error", err)
		c.JSON(http.StatusBadRequest, gin.H{"code": "oauth_user_failed", "message": "暂时拿不到知乎身份，请重试"})
		return
	}
	if strings.TrimSpace(user.UID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": "oauth_user_failed", "message": "暂时拿不到知乎身份，请重试"})
		return
	}

	sessionID, err := auth.NewSessionID()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "oauth_error", "message": "登录会话创建失败"})
		return
	}
	sess := auth.Session{
		AccessToken: token.AccessToken,
		UID:         user.UID,
		Name:        user.Name,
		AvatarURL:   auth.SanitizeAvatarURL(user.AvatarURL),
		ExpiresAt:   token.ExpiresAt,
	}
	if err := s.sessions.Save(c.Request.Context(), sessionID, sess); err != nil {
		s.logger.Error("save oauth session failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"code": "oauth_error", "message": "登录会话保存失败"})
		return
	}
	s.setSessionCookie(c, sessionID)
	c.Redirect(http.StatusFound, "/?login=1")
}

func (s *Server) handleAuthMe(c *gin.Context) {
	out := model.AuthUser{OAuthEnabled: s.cfg.OAuthEnabled()}
	if sess, ok, err := s.sessions.Load(c.Request.Context(), cookieValue(c, config.SessionCookieName)); err == nil && ok {
		out.LoggedIn = true
		out.UID = sess.UID
		out.Name = sess.Name
		out.AvatarURL = auth.SanitizeAvatarURL(sess.AvatarURL)
	}
	c.JSON(http.StatusOK, out)
}

func (s *Server) handleLogout(c *gin.Context) {
	if sessionID := cookieValue(c, config.SessionCookieName); sessionID != "" {
		if err := s.sessions.Delete(c.Request.Context(), sessionID); err != nil {
			s.logger.Warn("delete session failed", "error", err)
		}
	}
	s.clearSessionCookie(c)
	c.JSON(http.StatusOK, gin.H{"logged_in": false, "oauth_enabled": s.cfg.OAuthEnabled()})
}

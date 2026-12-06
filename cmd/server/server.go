package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"fanzhesou/internal/auth"
	"fanzhesou/internal/config"
	"fanzhesou/internal/model"
	"fanzhesou/internal/quota"
	"fanzhesou/internal/repo"
	"fanzhesou/internal/zhihu"
)

// Engine is the narrow contract cmd/server consumes from internal/engine (F2).
// engine.Service satisfies it exactly; tests inject fakes.
type Engine interface {
	Clarify(ctx context.Context, decision *model.Decision, background string) ([]model.ClarifyQuestion, error)
	Search(ctx context.Context, decision *model.Decision, answers []model.ClarifyAnswer, byokKey string, emit func(string, any)) (model.SearchResult, error)
	Simulate(ctx context.Context, decision *model.Decision, result model.SearchResult, branch string, message string, round int, byokKey string) (reply string, citations []int, suggestions []string, err error)
}

// ErrEngineUnavailable is returned by the placeholder when F2 is not linked yet.
var ErrEngineUnavailable = errors.New("engine: not available")

// notReadyEngine keeps the API up (clarify falls back to safe questions, search and
// simulate report a typed error) until internal/engine is linked by buildEngine.
type notReadyEngine struct{}

func (notReadyEngine) Clarify(context.Context, *model.Decision, string) ([]model.ClarifyQuestion, error) {
	return nil, ErrEngineUnavailable
}
func (notReadyEngine) Search(context.Context, *model.Decision, []model.ClarifyAnswer, string, func(string, any)) (model.SearchResult, error) {
	return model.SearchResult{}, ErrEngineUnavailable
}
func (notReadyEngine) Simulate(context.Context, *model.Decision, model.SearchResult, string, string, int, string) (string, []int, []string, error) {
	return "", nil, nil, ErrEngineUnavailable
}

// Deps is everything the HTTP layer needs. All fields except Config are fakeable.
type Deps struct {
	Config      config.Config
	Store       model.ProductStore
	Cache       model.Cache
	Zhihu       *zhihu.Client
	Engine      Engine
	Quota       *quota.Manager
	OAuth       *auth.OAuth
	Sessions    *auth.SessionStore
	StorageMode string
	CacheMode   string
	EngineMode  string
	Logger      *slog.Logger
	Version     string
	Now         func() time.Time
}

// Server owns the Gin router and its dependencies.
type Server struct {
	cfg      config.Config
	store    model.ProductStore
	cache    model.Cache
	zhihu    *zhihu.Client
	engine   Engine
	quota    *quota.Manager
	oauth    *auth.OAuth
	sessions *auth.SessionStore
	logger   *slog.Logger
	now      func() time.Time
	version  string

	storageMode string
	cacheMode   string
	engineMode  string

	router *gin.Engine
}

// NewServer builds the router. It never performs network I/O beyond cache setup done
// by main.
func NewServer(deps Deps) *Server {
	s := &Server{
		cfg:         deps.Config,
		store:       deps.Store,
		cache:       deps.Cache,
		zhihu:       deps.Zhihu,
		engine:      deps.Engine,
		quota:       deps.Quota,
		oauth:       deps.OAuth,
		sessions:    deps.Sessions,
		logger:      deps.Logger,
		now:         deps.Now,
		version:     deps.Version,
		storageMode: deps.StorageMode,
		cacheMode:   deps.CacheMode,
		engineMode:  deps.EngineMode,
	}
	if s.logger == nil {
		s.logger = slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.engine == nil {
		s.engine = notReadyEngine{}
	}
	if s.quota == nil {
		s.quota = quota.New(quota.Options{
			Cache: deps.Cache, Store: deps.Store,
			FreeLimit: deps.Config.FreeDecisionQuota, GlobalCap: deps.Config.DailyFreeGlobalCap,
		})
	}
	s.router = s.buildRouter()
	return s
}

// Router returns the configured Gin engine.
func (s *Server) Router() *gin.Engine { return s.router }

func (s *Server) buildRouter() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.RedirectTrailingSlash = false
	r.HandleMethodNotAllowed = false
	r.Use(s.requestLog(), s.recovery(), s.byokMiddleware(), s.securityHeaders(), s.cors(), s.bodyLimit(), s.ipRateLimit())

	r.GET("/healthz", s.handleHealth)
	r.GET("/api/v1/healthz", s.handleHealth)

	api := r.Group("/api/v1")
	{
		api.GET("/hot-decisions", s.handleHotDecisions)

		api.POST("/decisions/clarify", s.handleClarify)
		api.GET("/decisions", s.handleListDecisions)
		api.GET("/decisions/:id", s.handleGetDecision)
		api.POST("/decisions/:id/search", s.handleSearch)
		api.POST("/decisions/:id/simulate", s.handleSimulate)
		api.POST("/decisions/:id/outcome", s.handleOutcome)
		api.POST("/decisions/:id/feedback", s.handleDecisionFeedback)

		api.POST("/feedback", s.handlePublicFeedback)
		api.GET("/feedback", s.handleListFeedback)

		api.GET("/quota/me", s.handleQuotaMe)

		api.GET("/auth/zhihu/login", s.handleOAuthLogin)
		api.GET("/auth/zhihu/callback", s.handleOAuthCallback)
		api.GET("/auth/me", s.handleAuthMe)
		api.POST("/auth/logout", s.handleLogout)
	}

	if idx := webIndex(s.cfg); fileExists(idx) {
		index := idx
		dir := s.cfg.WebDir
		r.GET("/", func(c *gin.Context) { c.File(index) })
		r.StaticFS("/static", http.Dir(dir))
		// Keep the documented root-relative asset URLs working (index.html
		// references ./styles.css and ./app.js); static-only NoRoute would
		// otherwise return index.html with a text/html MIME and break the UI.
		for _, name := range []string{"styles.css", "app.js", "mock.js", "favicon.svg", "favicon.ico"} {
			file := filepath.Join(dir, name)
			if fileExists(file) {
				r.StaticFile("/"+name, file)
			}
		}
		r.NoRoute(func(c *gin.Context) {
			if strings.HasPrefix(c.Request.URL.Path, "/api/") || c.Request.Method != http.MethodGet {
				c.JSON(http.StatusNotFound, gin.H{"code": "not_found", "message": "接口不存在"})
				return
			}
			c.File(index)
		})
	} else {
		r.NoRoute(func(c *gin.Context) {
			c.JSON(http.StatusNotFound, gin.H{"code": "not_found", "message": "接口不存在"})
		})
	}
	return r
}

// ---- middleware ----

// requestLog emits one structured line per request. Only method, path, status,
// latency and response bytes are recorded: headers, query strings, cookies,
// bodies and BYOK keys are never read. Health probes stay at debug so the info
// stream is dominated by real /api/v1 traffic. The middleware finishes after the
// handler returns, which for SSE means after the stream is closed.
func (s *Server) requestLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		started := time.Now()
		c.Next()

		path := truncateRunes(c.Request.URL.Path, 256)
		level := slog.LevelDebug
		switch {
		case path == "/healthz" || path == "/api/v1/healthz":
			level = slog.LevelDebug
		case strings.HasPrefix(path, "/api/v1/"):
			level = slog.LevelInfo
		}
		size := c.Writer.Size()
		if size < 0 {
			size = 0
		}
		s.logger.Log(context.Background(), level, "http request",
			"method", c.Request.Method,
			"path", path,
			"status", c.Writer.Status(),
			"latency_ms", time.Since(started).Milliseconds(),
			"bytes", size,
		)
	}
}

func (s *Server) recovery() gin.HandlerFunc {
	return gin.CustomRecovery(func(c *gin.Context, recovered any) {
		s.logger.Error("panic recovered", "path", c.FullPath())
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{
			"code": "internal_error", "message": "服务开小差了，请稍后重试",
		})
	})
}

func (s *Server) securityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		c.Next()
	}
}

// cors allows only the configured local origins. Wildcards are never used because
// session cookies are sent with credentials.
func (s *Server) cors() gin.HandlerFunc {
	allowed := make(map[string]struct{}, len(s.cfg.CORSOrigins))
	for _, origin := range s.cfg.CORSOrigins {
		allowed[origin] = struct{}{}
	}
	return func(c *gin.Context) {
		origin := strings.TrimSpace(c.GetHeader("Origin"))
		if origin != "" {
			if _, ok := allowed[origin]; ok {
				h := c.Writer.Header()
				h.Set("Access-Control-Allow-Origin", origin)
				h.Set("Access-Control-Allow-Credentials", "true")
				h.Set("Vary", "Origin")
				h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
				h.Set("Access-Control-Allow-Headers", "Content-Type, X-DeepSeek-Key")
				h.Set("Access-Control-Max-Age", "600")
			}
			if c.Request.Method == http.MethodOptions {
				c.AbortWithStatus(http.StatusNoContent)
				return
			}
		}
		c.Next()
	}
}

// bodyLimit caps local request bodies at 1MB.
func (s *Server) bodyLimit() gin.HandlerFunc {
	const maxBody = 1 << 20
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodPost || c.Request.Method == http.MethodPut || c.Request.Method == http.MethodPatch {
			if c.Request.Body != nil {
				c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBody)
			}
		}
		c.Next()
	}
}

const ipRateLimitPerMinute = 120

// ipRateLimit uses model.Cache's atomic fixed window. It fails open when the cache
// is down: availability beats a best-effort abuse guard on a local demo.
func (s *Server) ipRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		if s.cache == nil || !strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.Next()
			return
		}
		ip := c.ClientIP()
		allowed, _, err := s.cache.AllowIP(c.Request.Context(), ip, ipRateLimitPerMinute, time.Minute)
		if err == nil && !allowed {
			c.Header("Retry-After", "60")
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"code": "rate_limited", "message": "请求过于频繁，请稍后再试",
			})
			return
		}
		c.Next()
	}
}

// ---- identity / cookies ----

const identityContextKey = "fzs.identity"

type identity struct {
	UserKey  string
	UID      string
	Session  auth.Session
	LoggedIn bool
}

// currentIdentity resolves the Zhihu session first, then the anonymous cookie,
// creating fzs_uid on first contact. The result is cached on the Gin context so
// every request resolves identity exactly once: a later call can neither emit a
// second fzs_uid cookie nor split ownership/quota between two anonymous users.
func (s *Server) currentIdentity(c *gin.Context) identity {
	if cached, ok := c.Get(identityContextKey); ok {
		if ident, ok := cached.(identity); ok {
			return ident
		}
	}
	var ident identity
	if sess, ok, err := s.sessions.Load(c.Request.Context(), cookieValue(c, config.SessionCookieName)); err == nil && ok {
		ident = identity{UserKey: "zhihu:" + sess.UID, UID: sess.UID, Session: sess, LoggedIn: true}
	} else {
		uid := s.ensureUID(c)
		ident = identity{UserKey: "anon:" + uid, UID: uid}
	}
	c.Set(identityContextKey, ident)
	return ident
}

func (s *Server) ensureUID(c *gin.Context) string {
	raw := cookieValue(c, config.UIDCookieName)
	if isUUID(raw) {
		return raw
	}
	uid := uuid.NewString()
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     config.UIDCookieName,
		Value:    uid,
		Path:     "/",
		MaxAge:   int(s.cfg.UIDCookieTTL.Seconds()),
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	return uid
}

func cookieValue(c *gin.Context, name string) string {
	for _, cookie := range c.Request.Cookies() {
		if cookie.Name == name {
			return cookie.Value
		}
	}
	return ""
}

func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	_, err := uuid.Parse(s)
	return err == nil
}

func (s *Server) setSessionCookie(c *gin.Context, sessionID string) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     config.SessionCookieName,
		Value:    sessionID,
		Path:     "/",
		MaxAge:   int(s.cfg.SessionCookieTTL.Seconds()),
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearSessionCookie(c *gin.Context) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     config.SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearStateCookie(c *gin.Context) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     config.OAuthStateCookieName,
		Value:    "",
		Path:     "/api/v1/auth/zhihu",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

// ---- helpers ----

const byokContextKey = "fzs.byok"

// byokMiddleware extracts X-DeepSeek-Key exactly once, keeps only the validated
// value on the request context, and always removes the raw header. Endpoints
// that never use BYOK (clarify/archive/feedback/hot/auth) therefore cannot
// forward it to an LLM, a log or a proxy.
func (s *Server) byokMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		raw := strings.TrimSpace(c.GetHeader("X-DeepSeek-Key"))
		c.Request.Header.Del("X-DeepSeek-Key")
		if key := validBYOKKey(raw); key != "" {
			c.Set(byokContextKey, key)
		}
		c.Next()
	}
}

// validBYOKKey is the single validation contract for a user-supplied DeepSeek
// key: 8..512 printable ASCII bytes. Invalid keys are treated as absent.
func validBYOKKey(key string) string {
	if len(key) < 8 || len(key) > 512 {
		return ""
	}
	for _, r := range key {
		if r < 0x21 || r > 0x7e {
			return ""
		}
	}
	return key
}

// byokKey reads the validated key from the request context. The header is also
// deleted here as defense in depth for a handler mounted without the middleware.
// The value is never logged, echoed, persisted or attached to an error.
func byokKey(c *gin.Context) (string, bool) {
	if value, ok := c.Get(byokContextKey); ok {
		if key, ok := value.(string); ok && key != "" {
			return key, true
		}
	}
	raw := strings.TrimSpace(c.GetHeader("X-DeepSeek-Key"))
	c.Request.Header.Del("X-DeepSeek-Key")
	key := validBYOKKey(raw)
	return key, key != ""
}

// getDecision resolves identity once for handlers that only need the decision.
func (s *Server) getDecision(c *gin.Context) (*model.Decision, identity, bool) {
	ident := s.currentIdentity(c)
	d, ok := s.getDecisionFor(c, ident)
	return d, ident, ok
}

// getDecisionFor loads a decision for an already-resolved identity. Callers that
// resolved identity themselves use this to avoid the Q-1 double resolution.
func (s *Server) getDecisionFor(c *gin.Context, ident identity) (*model.Decision, bool) {
	id := c.Param("id")
	if strings.TrimSpace(id) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": "bad_request", "message": "缺少决策 id"})
		return nil, false
	}
	d, err := s.store.GetDecision(c.Request.Context(), id, ident.UserKey)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"code": "not_found", "message": "决策不存在或不属于当前用户"})
			return nil, false
		}
		s.logger.Error("get decision failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"code": "storage_error", "message": "读取决策失败"})
		return nil, false
	}
	return d, true
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// webIndex resolves the SPA entry point.
func webIndex(cfg config.Config) string {
	return filepath.Join(cfg.WebDir, "index.html")
}

func clampInt(raw string, def, min, max int) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return def
	}
	if n < min {
		return min
	}
	if n > max {
		return max
	}
	return n
}

func runeLen(s string) int { return len([]rune(s)) }

func truncateRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// staticCacheKey builds a versioned cache key; model.Cache adds its namespace.
func staticCacheKey(parts ...string) string {
	clean := make([]string, 0, len(parts)+1)
	clean = append(clean, "fzs:v1")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		clean = append(clean, path.Clean("/" + p)[1:])
	}
	return strings.Join(clean, ":")
}

// sseWriteGuard serializes event writes for one stream.
type sseWriteGuard struct {
	mu     sync.Mutex
	closed bool
}

func (g *sseWriteGuard) do(fn func() error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return fmt.Errorf("sse: closed")
	}
	return fn()
}

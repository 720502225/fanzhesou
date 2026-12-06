// Command server is the FanZheSou HTTP API.
//
// It wires config, repo (MySQL + memory fallback), cache (Redis + memory), the
// Zhihu client, the quota ledger, OAuth, the decision engine and the static web UI.
// Secrets are never logged: config implements redaction, X-DeepSeek-Key is deleted
// from the request header the moment it is read, and no body is ever logged.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"fanzhesou/internal/auth"
	"fanzhesou/internal/config"
	"fanzhesou/internal/quota"
	"fanzhesou/internal/repo"
	"fanzhesou/internal/store"
	"fanzhesou/internal/zhihu"

	"fanzhesou/internal/model"
)

const version = "0.5.0"

func main() {
	root := strings.TrimSpace(os.Getenv("FZS_ROOT"))
	if root == "" {
		wd, err := os.Getwd()
		if err != nil {
			fatal("resolve working directory", err)
		}
		root = wd
	}
	cfg, err := config.Load(root)
	if err != nil {
		fatal("load config", err)
	}
	logger, closeLog := newLogger(root, cfg.LogLevel)
	defer func() { _ = closeLog() }()
	slog.SetDefault(logger)

	cache, cacheMode := buildCache(cfg, logger)
	defer func() { _ = cache.Close() }()

	zh := zhihu.New(zhihu.Options{
		AccessSecret: cfg.ZhihuAccessSecret,
		Cache:        cache,
		Limits: map[string]int{
			zhihu.APIIDZhihuSearch:       cfg.ZhihuMaxCalls,
			zhihu.APIIDGlobalSearch:      cfg.GlobalMaxCalls,
			zhihu.APIIDHotList:           cfg.HotListMaxCalls,
			zhihu.APIIDQuestionDiscovery: cfg.QuestionMaxCalls,
			zhihu.APIIDUserData:          cfg.UserDataMaxCalls,
		},
		Logger: loggerWriter{logger: logger},
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	productStore, storeMode := repo.New(ctx, cfg.MySQLDSN, cfg.SchemaPath)
	defer func() { _ = productStore.Close() }()

	qm := quota.New(quota.Options{
		Cache:     cache,
		Store:     productStore,
		FreeLimit: cfg.FreeDecisionQuota,
		GlobalCap: cfg.DailyFreeGlobalCap,
	})

	oauth := auth.New(auth.Options{
		AppID:       cfg.OAuthAppID,
		AppKey:      cfg.OAuthAppKey,
		RedirectURI: cfg.OAuthRedirectURI,
	})
	sessions := auth.NewSessionStore(cache, cfg.SessionCookieTTL)

	engine, engineMode := buildEngine(engineDeps{
		Store:             productStore,
		Cache:             cache,
		Zhihu:             zh,
		DeepSeekBaseURL:   cfg.DeepSeekBaseURL,
		DeepSeekModel:     cfg.DeepSeekModel,
		DeepSeekKey:       cfg.DeepSeekAPIKey,
		AllowDemoFallback: cfg.AllowDemoFallback,
		Logger:            logger,
	})

	srv := NewServer(Deps{
		Config:      cfg,
		Store:       productStore,
		Cache:       cache,
		Zhihu:       zh,
		Engine:      engine,
		Quota:       qm,
		OAuth:       oauth,
		Sessions:    sessions,
		StorageMode: storeMode,
		CacheMode:   cacheMode,
		EngineMode:  engineMode,
		Logger:      logger,
		Version:     version,
	})

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Router(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	logger.Info("fanzhesou api starting",
		"addr", cfg.Addr,
		"storage", storeMode,
		"cache", cacheMode,
		"engine", engineMode,
		"oauth_enabled", cfg.OAuthEnabled(),
		"zhihu_configured", cfg.ZhihuConfigured(),
		"trace_enabled", cfg.TraceLogEnabled,
		"trace_dir", cfg.TraceLogDir,
		"config", cfg,
	)

	errCh := make(chan error, 1)
	go func() {
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			fatal("http server", err)
		}
	case <-ctx.Done():
		logger.Info("shutdown requested")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown failed", "error", err)
		}
	}
	logger.Info("fanzhesou api stopped")
}

func buildCache(cfg config.Config, logger *slog.Logger) (model.Cache, string) {
	if strings.TrimSpace(cfg.RedisAddr) != "" {
		redisCache, err := store.NewRedis(context.Background(), cfg.RedisAddr, cfg.RedisPassword)
		if err == nil {
			logger.Info("redis cache connected", "addr", cfg.RedisAddr)
			return redisCache, "redis"
		}
		logger.Warn("redis unavailable, using in-memory cache", "addr", cfg.RedisAddr)
	}
	return store.NewMemoryCache(), "memory"
}

// newLogger builds the process logger. Logs always go to stdout (captured as
// logs\server.out.log by scripts\start.ps1) and, when possible, are appended to
// FZS_LOG_FILE (default logs/server.log) so a restart does not lose history.
// The returned closer releases the file; it is a no-op when the file cannot be
// opened, in which case a warning is printed and logging continues on stdout.
func newLogger(root, level string) (*slog.Logger, func() error) {
	var lvl slog.Level
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: lvl}
	noopClose := func() error { return nil }

	rawPath := strings.TrimSpace(os.Getenv("FZS_LOG_FILE"))
	if rawPath == "" {
		rawPath = filepath.Join("logs", "server.log")
	}
	logPath := rawPath
	if !filepath.IsAbs(logPath) {
		logPath = filepath.Join(root, logPath)
	}
	if abs, err := filepath.Abs(logPath); err == nil {
		logPath = abs
	}

	openFile := func() (*os.File, error) {
		if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
			return nil, err
		}
		return os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	}
	file, err := openFile()
	if err != nil {
		logger := slog.New(slog.NewTextHandler(os.Stdout, opts))
		logger.Warn("runtime log file unavailable, logging to stdout only", "log_file", logPath, "error", err)
		return logger, noopClose
	}

	logger := slog.New(slog.NewTextHandler(io.MultiWriter(os.Stdout, file), opts))
	logger.Info("runtime log file active", "log_file", logPath, "log_level", lvl.String())
	return logger, file.Close
}

func fatal(msg string, err error) {
	fmt.Fprintf(os.Stderr, "fanzhesou: %s: %v\n", msg, err)
	os.Exit(1)
}

// loggerWriter adapts slog to the zhihu.Logger interface without ever logging
// secrets (the client only passes api names and failure classes).
type loggerWriter struct{ logger *slog.Logger }

func (l loggerWriter) Printf(format string, args ...any) {
	l.logger.Debug("zhihu client", "detail", fmt.Sprintf(format, args...))
}

// ensure the engine interface type is referenced even when the F2 package is absent.
var _ Engine = (*notReadyEngine)(nil)

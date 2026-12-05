package main

import (
	"log/slog"
	"strings"

	"fanzhesou/internal/engine"
	"fanzhesou/internal/model"
	"fanzhesou/internal/zhihu"
)

// engineDeps mirrors engine.Deps (F2) without exposing the engine package to tests.
type engineDeps struct {
	Store             model.ProductStore
	Cache             model.Cache
	Zhihu             *zhihu.Client
	DeepSeekBaseURL   string
	DeepSeekModel     string
	DeepSeekKey       string
	AllowDemoFallback bool
	Logger            *slog.Logger
}

// buildEngine wires the real decision engine. The mode label is secret-free and
// only reflects which LLM credential path is active.
func buildEngine(d engineDeps) (Engine, string) {
	svc := engine.New(engine.Deps{
		Store:             d.Store,
		Cache:             d.Cache,
		Zhihu:             d.Zhihu,
		DeepSeekBaseURL:   d.DeepSeekBaseURL,
		DeepSeekModel:     d.DeepSeekModel,
		DeepSeekKey:       d.DeepSeekKey,
		AllowDemoFallback: d.AllowDemoFallback,
	})
	mode := "unavailable"
	switch {
	case strings.TrimSpace(d.DeepSeekKey) != "":
		mode = "deepseek"
	case d.AllowDemoFallback:
		mode = "demo-fallback"
	}
	return svc, mode
}

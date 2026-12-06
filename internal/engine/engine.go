// Package engine implements the fanzhesou decision loop: clarification
// questions, dual-track reverse evidence search, regret/exit-cost composition
// and the grounded three-round future-self simulator.
//
// Every model output passes the deterministic verifier in internal/verify
// before it can reach the caller. The service never writes secrets to logs,
// cache values or returned text, and it never performs real external I/O in
// tests (the zhihu client and gateway are injectable).
package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"golang.org/x/sync/singleflight"

	"fanzhesou/internal/gateway"
	"fanzhesou/internal/model"
	"fanzhesou/internal/verify"
	"fanzhesou/internal/zhihu"
)

const (
	searchCacheTTL  = 6 * time.Hour
	clarifyCacheTTL = 6 * time.Hour

	// v0.3 evidence funnel: exactly three quote-only cards (fewer is honest when
	// sources are truly insufficient, never zero-by-fabrication).
	minEvidenceCards = 3
	maxEvidenceCards = 3

	// maxZhihuCallsPerDecision is the product hard budget for one search: up to
	// six planned zhihu_search dispatches (three compare options x two angles)
	// plus at most two global_search dispatches.
	maxZhihuCallsPerDecision = 8
)

var (
	// ErrInvalidDecision is returned when the decision or its text is empty.
	ErrInvalidDecision = errors.New("engine: decision is required")
	// ErrInvalidRound is returned for a simulator round outside 1..10.
	ErrInvalidRound = errors.New("engine: round must be between 1 and 10")
	// ErrInvalidMessage is returned when the user's simulator message is empty.
	ErrInvalidMessage = errors.New("engine: message is required")
	// ErrSimulationBlocked is returned when the model's reply still fails the
	// anti-slop/citation checks after one silent retry. The server reports an
	// honest unavailable message rather than a template reply.
	ErrSimulationBlocked = errors.New("engine: simulation reply blocked")
	// ErrNoEvidence is returned when simulation is requested without any real
	// evidence card to cite.
	ErrNoEvidence = errors.New("engine: no evidence cards available")
	// ErrLLMUnavailable is returned when a generation path requires DeepSeek
	// but neither a configured key nor an injected provider is available.
	ErrLLMUnavailable = errors.New("engine: deepseek is not configured")
	// ErrCompareCoverage is returned when a compare search still has no real
	// evidence for one side after the bounded repair round. Emitting a one-sided
	// comparison would present an asymmetric decision as if both sides had been
	// searched, so the search fails closed instead.
	ErrCompareCoverage = errors.New("engine: compare mode is missing evidence for one option; refusing to return a one-sided comparison")
)

// Deps is the engine's dependency set. Provider is optional and exists so tests
// can inject a fake gateway.Provider without any external call; production
// leaves it nil and lets New build a real gateway.Client from the URL/model.
type Deps struct {
	Store model.ProductStore
	Cache model.Cache
	Zhihu *zhihu.Client

	DeepSeekBaseURL string
	DeepSeekModel   string
	DeepSeekKey     string

	AllowDemoFallback bool

	// Provider is an optional gateway override for tests.
	Provider gateway.Provider
}

// Service is the decision and simulation engine.
type Service struct {
	deps             Deps
	provider         gateway.Provider
	providerInjected bool
	now              func() time.Time

	// flight collapses concurrent identical cold retrievals. The key is
	// topic+answers (never the user key), so two users opening the same decision
	// share one upstream Zhihu/LLM fan-out.
	flight singleflight.Group
}

// New builds a Service. It performs no network I/O and never panics.
func New(d Deps) *Service {
	s := &Service{deps: d, now: time.Now}
	if d.Provider != nil {
		s.provider = d.Provider
		s.providerInjected = true
	} else {
		s.provider = gateway.NewClient(gateway.Options{
			BaseURL: d.DeepSeekBaseURL,
			Model:   d.DeepSeekModel,
		})
	}
	return s
}

// analyze performs one non-streaming JSON completion. It returns the number of
// LLM dispatches (0 when no call was possible) so Search can report llm_calls.
func (s *Service) analyze(ctx context.Context, byokKey, system, user string) (string, int, error) {
	if s == nil || s.provider == nil {
		return "", 0, ErrLLMUnavailable
	}
	key := strings.TrimSpace(byokKey)
	if key == "" {
		key = strings.TrimSpace(s.deps.DeepSeekKey)
	}
	if key == "" && !s.providerInjected {
		return "", 0, ErrLLMUnavailable
	}
	resp, _, err := s.provider.Analyze(ctx, key, system, user)
	if err != nil {
		return "", 1, err
	}
	return strings.TrimSpace(resp.Content), 1, nil
}

func (s *Service) llmConfigured(byokKey string) bool {
	if s == nil || s.provider == nil {
		return false
	}
	if s.providerInjected {
		return true
	}
	return strings.TrimSpace(byokKey) != "" || strings.TrimSpace(s.deps.DeepSeekKey) != ""
}

func (s *Service) demoFallbackAllowed() bool {
	return s != nil && s.deps.AllowDemoFallback
}

func (s *Service) cacheGet(ctx context.Context, key string) ([]byte, bool) {
	if s == nil || s.deps.Cache == nil {
		return nil, false
	}
	data, ok, err := s.deps.Cache.Get(ctx, key)
	if err != nil || !ok || len(data) == 0 {
		return nil, false
	}
	return data, true
}

func (s *Service) cacheSet(ctx context.Context, key string, value []byte, ttl time.Duration) {
	if s == nil || s.deps.Cache == nil || len(value) == 0 {
		return
	}
	_ = s.deps.Cache.Set(ctx, key, value, ttl)
}

// cacheKey hashes length-prefixed parts so two different inputs can never
// collide through separator injection.
func cacheKey(prefix string, parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		fmt.Fprintf(h, "%d:", len(part))
		h.Write([]byte(part))
	}
	return prefix + hex.EncodeToString(h.Sum(nil))
}

func emitEvent(emit func(event string, data any), event string, data any) {
	if emit != nil {
		emit(event, data)
	}
}

type stageEvent struct {
	Stage  string `json:"stage"`
	Status string `json:"status"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
}

func emitStage(emit func(event string, data any), stage, status, label, detail string) {
	emitEvent(emit, "stage", stageEvent{Stage: stage, Status: status, Label: label, Detail: detail})
}

type evidenceEvent struct {
	Cards []model.EvidenceCard `json:"cards"`
}

type regretEvent struct {
	Points []model.RegretPoint `json:"points"`
}

func copyQuestions(in []model.ClarifyQuestion) []model.ClarifyQuestion {
	if len(in) == 0 {
		return nil
	}
	out := make([]model.ClarifyQuestion, len(in))
	for i, q := range in {
		out[i] = model.ClarifyQuestion{
			ID:         q.ID,
			Text:       q.Text,
			Chips:      append([]string(nil), q.Chips...),
			AllowExtra: q.AllowExtra,
		}
	}
	return out
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max == 1 {
		return "…"
	}
	return string(runes[:max-1]) + "…"
}

func clampText(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	s = strings.TrimSpace(s)
	return truncateRunes(s, max)
}

func countHan(s string) int {
	n := 0
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			n++
		}
	}
	return n
}

func validDecision(d *model.Decision) bool {
	return d != nil && strings.TrimSpace(d.DecisionText) != ""
}

// decodeJSONObject is the shared self-heal step: gateway.ExtractJSON tolerates
// fences, prose, truncation, trailing commas and full-width lookalikes.
func decodeJSONObject(raw string, dst any) error {
	data, err := gateway.ExtractJSON(raw)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return err
	}
	return nil
}

func sanitizeGenerated(s string) string {
	return verify.SanitizeText(s)
}

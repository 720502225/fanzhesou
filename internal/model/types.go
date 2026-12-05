// Package model holds the wire contracts and persistence records shared by all
// fanzhesou modules. This file is owned by the orchestrator: do not rename fields
// or change JSON names without updating docs/api_contract.md first.
package model

import (
	"context"
	"time"
)

type Style string

const (
	StyleAuto   Style = "auto"
	StyleLogic  Style = "logic"
	StyleFact   Style = "fact"
	StylePolite Style = "polite"
)

func (s Style) Valid() bool {
	switch s {
	case StyleAuto, StyleLogic, StyleFact, StylePolite:
		return true
	default:
		return false
	}
}

type Route string

const (
	RouteLogic Route = "logic_debate"
	RouteTroll Route = "bad_faith_troll"
	RouteFact  Route = "fact_claim"
)

func (r Route) Valid() bool {
	switch r {
	case RouteLogic, RouteTroll, RouteFact:
		return true
	default:
		return false
	}
}

func (r Route) Label() string {
	switch r {
	case RouteLogic:
		return "逻辑对线"
	case RouteTroll:
		return "反钓鱼降维"
	case RouteFact:
		return "事实核验"
	default:
		return "战局分析"
	}
}

type RunStatus string

const (
	StatusQueued    RunStatus = "queued"
	StatusRunning   RunStatus = "running"
	StatusCompleted RunStatus = "completed"
	StatusCancelled RunStatus = "cancelled"
	StatusFailed    RunStatus = "failed"
)

type Message struct {
	MsgID        string `json:"msg_id"`
	DomID        string `json:"dom_id,omitempty"`
	Role         string `json:"role"` // question | answer | comment | reply
	AuthorName   string `json:"author_name,omitempty"`
	AuthorSlug   string `json:"author_slug,omitempty"`
	Content      string `json:"content"`
	ReplyToMsgID string `json:"reply_to_msg_id,omitempty"`
}

type DebateRequest struct {
	TargetQuote      string    `json:"target_quote"`
	TargetFullText   string    `json:"target_full_text,omitempty"`
	TargetMsgID      string    `json:"target_msg_id,omitempty"`
	Messages         []Message `json:"messages,omitempty"`
	QuestionTitle    string    `json:"question_title"`
	SourceURL        string    `json:"source_url"`
	ContextComments  []string  `json:"context_comments"`
	ExtraRequirement string    `json:"extra_requirement"`
	Style            Style     `json:"style"`
	PageKind         string    `json:"page_kind"`
}

type DebateSession struct {
	ID               string    `json:"id"`
	QuestionTitle    string    `json:"question_title"`
	TargetQuote      string    `json:"target_quote"`
	SourceURL        string    `json:"source_url"`
	ContextJSON      string    `json:"context_json"`
	Style            Style     `json:"style"`
	ExtraRequirement string    `json:"extra_requirement"`
	PageKind         string    `json:"page_kind"`
	CreatedAt        time.Time `json:"created_at"`
}

type DebateRun struct {
	ID           string     `json:"id"`
	SessionID    string     `json:"session_id"`
	Status       RunStatus  `json:"status"`
	Stage        string     `json:"stage"`
	Route        Route      `json:"route,omitempty"`
	XrayJSON     string     `json:"xray_json,omitempty"`
	ResultJSON   string     `json:"result_json,omitempty"`
	ErrorCode    string     `json:"error_code,omitempty"`
	ErrorMessage string     `json:"error_message,omitempty"`
	ZhihuCalls   int        `json:"zhihu_calls"`
	LLMCalls     int        `json:"llm_calls"`
	CacheHit     bool       `json:"cache_hit"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	CompletedAt  *time.Time `json:"completed_at,omitempty"`
}

type ArgumentUnit struct {
	ID              string    `json:"id"`
	SourceURL       string    `json:"source_url"`
	SourceURLHash   string    `json:"source_url_hash"`
	SourceTitle     string    `json:"source_title"`
	Quote           string    `json:"quote"`
	Approach        string    `json:"approach"`
	Analogy         string    `json:"analogy"`
	Tags            string    `json:"tags"`
	QualityScore    float64   `json:"quality_score"`
	FactVerified    bool      `json:"fact_verified"`
	EvidenceType    string    `json:"evidence_type"`
	AuthorityLevel  string    `json:"authority_level,omitempty"`
	VoteUpCount     int       `json:"vote_up_count,omitempty"`
	SourcePublished time.Time `json:"source_published,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type LLMTraceLog struct {
	ID               string    `json:"id"`
	RunID            string    `json:"run_id"`
	Stage            string    `json:"stage"`
	Model            string    `json:"model"`
	PromptTokens     int       `json:"prompt_tokens"`
	CompletionTokens int       `json:"completion_tokens"`
	CachedTokens     int       `json:"cached_tokens"`
	CacheHit         bool      `json:"cache_hit"`
	TTFTMS           int64     `json:"ttft_ms"`
	CreatedAt        time.Time `json:"created_at"`
}

type Flaw struct {
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Severity string `json:"severity"` // high | medium | low
}

type Xray struct {
	IntentType  string `json:"intent_type"`  // logic_sophistry | troll_bait | fact_assertion
	IntentLabel string `json:"intent_label"` // 逻辑诡辩 | 纯搞心态钓鱼 | 事实数据断言
	CoreClaim   string `json:"core_claim"`
	Summary     string `json:"summary"`
	Flaws       []Flaw `json:"flaws"`
}

type Card struct {
	ID               string  `json:"id"`
	UnitID           string  `json:"unit_id,omitempty"`
	Flaw             string  `json:"flaw"`
	Approach         string  `json:"approach"`
	Analogy          string  `json:"analogy"`
	Quote            string  `json:"quote"`
	QuoteVerified    bool    `json:"quote_verified"`
	SourceTitle      string  `json:"source_title,omitempty"`
	SourceURL        string  `json:"source_url,omitempty"`
	AuthorName       string  `json:"author_name,omitempty"`
	VoteUpCount      int     `json:"vote_up_count,omitempty"`
	PublishedAt      string  `json:"published_at,omitempty"`
	EvidenceType     string  `json:"evidence_type,omitempty"`
	FactBadge        bool    `json:"fact_badge"`
	FreshnessWarning bool    `json:"freshness_warning"`
	SourceAgeYears   float64 `json:"source_age_years,omitempty"`
	SourceDate       string  `json:"source_date,omitempty"`
}

type ResultMeta struct {
	ElapsedMS   int64  `json:"elapsed_ms"`
	LLMCalls    int    `json:"llm_calls"`
	ZhihuCalls  int    `json:"zhihu_calls"`
	CacheHit    bool   `json:"cache_hit"`
	LocalHits   int    `json:"local_hits"`
	GeneratedAt string `json:"generated_at"`
	Engine      string `json:"engine"` // deepseek | deterministic-fallback
	Notice      string `json:"notice,omitempty"`
}

type DebateResult struct {
	RunID            string     `json:"run_id"`
	Route            Route      `json:"route"`
	Xray             Xray       `json:"xray"`
	Cards            []Card     `json:"cards"`
	CardsEmptyReason string     `json:"cards_empty_reason,omitempty"`
	LogicFallback    *Xray      `json:"logic_fallback,omitempty"`
	Openers          []string   `json:"openers"`
	Meta             ResultMeta `json:"meta"`
}

type FeedbackRequest struct {
	RunID   string `json:"run_id"`
	CardID  string `json:"card_id"`
	Verdict string `json:"verdict"` // up | down
}

// EvidenceRequest is the narrow contract between the Go state machine and the
// retrieval/arsenal engine. T3 implements it; T4 consumes it.
type EvidenceRequest struct {
	Route          Route
	CoreClaim      string
	TargetQuote    string
	TargetFullText string
	TargetMsgID    string
	Messages       []Message
	Question       string
	Context        string
	Style          Style
	QueryTerms     []string
	Limit          int
	NeedGlobal     bool
}

type Evidence struct {
	ID               string    `json:"id"`
	UnitID           string    `json:"unit_id,omitempty"`
	SourceURL        string    `json:"source_url"`
	SourceTitle      string    `json:"source_title"`
	Quote            string    `json:"quote"`
	Approach         string    `json:"approach"`
	Analogy          string    `json:"analogy"`
	Tags             []string  `json:"tags,omitempty"`
	QualityScore     float64   `json:"quality_score"`
	FactVerified     bool      `json:"fact_verified"`
	EvidenceType     string    `json:"evidence_type"` // local_argument | zhihu_argument | global_fact
	AuthorName       string    `json:"author_name,omitempty"`
	AuthorityLevel   string    `json:"authority_level,omitempty"`
	VoteUpCount      int       `json:"vote_up_count,omitempty"`
	SourcePublished  time.Time `json:"source_published,omitempty"`
	SourceAgeYears   float64   `json:"source_age_years,omitempty"`
	FreshnessWarning bool      `json:"freshness_warning,omitempty"`
}

type EvidenceResult struct {
	Items      []Evidence `json:"items"`
	CacheHit   bool       `json:"cache_hit"`
	LocalHits  int        `json:"local_hits"`
	ZhihuCalls int        `json:"zhihu_calls"`
	Skipped    bool       `json:"skipped"`
	SkipReason string     `json:"skip_reason,omitempty"`
}

// Store is implemented by T2 (MySQL + in-memory fallback).
type Store interface {
	CreateDebateSession(ctx context.Context, s *DebateSession) error
	CreateDebateRun(ctx context.Context, r *DebateRun) error
	UpdateDebateRun(ctx context.Context, r *DebateRun) error
	GetDebateRun(ctx context.Context, id string) (*DebateRun, error)
	SaveArgumentUnit(ctx context.Context, u *ArgumentUnit) error
	SearchArgumentUnits(ctx context.Context, terms []string, limit int) ([]ArgumentUnit, error)
	GetArgumentUnit(ctx context.Context, id string) (*ArgumentUnit, error)
	AdjustArgumentQuality(ctx context.Context, id string, delta float64) error
	LogLLMTrace(ctx context.Context, t *LLMTraceLog) error
	Ping(ctx context.Context) error
	Close() error
}

// Cache is implemented by T2 (Redis + in-memory fallback).
type Cache interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
	IncrQuota(ctx context.Context, day, api string, limit int) (int, error)
	GetQuota(ctx context.Context, day, api string) (int, error)
	AllowIP(ctx context.Context, ip string, limit int, window time.Duration) (bool, int, error)
	AppendTurn(ctx context.Context, sessionID, text string, ttl time.Duration) error
	GetTurns(ctx context.Context, sessionID string, limit int) ([]string, error)
	Ping(ctx context.Context) error
	Close() error
}

// EvidenceEngine is implemented by T3 and consumed by T4.
type EvidenceEngine interface {
	Find(ctx context.Context, req EvidenceRequest) (EvidenceResult, error)
}

// SSEEvent is the only event envelope the Chrome extension understands.
type SSEEvent struct {
	Event string `json:"event"`
	Data  any    `json:"data"`
}

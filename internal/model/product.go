package model

import (
	"context"
	"time"
)

type DecisionStatus string

const (
	DecisionClarifying DecisionStatus = "clarifying"
	DecisionSearched   DecisionStatus = "searched"
	DecisionSimulated  DecisionStatus = "simulated"
	DecisionDissuaded  DecisionStatus = "dissuaded"
	DecisionCommitted  DecisionStatus = "committed"
)

type ClarifyQuestion struct {
	ID         string   `json:"id"`
	Text       string   `json:"text"`
	Chips      []string `json:"chips"`
	AllowExtra bool     `json:"allow_extra"`
}

type ClarifyAnswer struct {
	QuestionID string `json:"question_id"`
	Chip       string `json:"chip"`
	Extra      string `json:"extra,omitempty"`
}

type MatchedCollection struct {
	Title  string `json:"title"`
	URL    string `json:"url,omitempty"`
	Reason string `json:"reason"`
}

type ClarifyResponse struct {
	DecisionID         string              `json:"decision_id"`
	Questions          []ClarifyQuestion   `json:"questions"`
	MatchedCollections []MatchedCollection `json:"matched_collections"`
	OAuthEnabled       bool                `json:"oauth_enabled"`
	Quota              QuotaState          `json:"quota"`
	Background         string              `json:"background,omitempty"`
	Degraded           bool                `json:"degraded,omitempty"`
}

type Decision struct {
	ID           string         `json:"id"`
	UserKey      string         `json:"-"`
	DecisionText string         `json:"decision_text"`
	SourceURL    string         `json:"source_url,omitempty"`
	ClarifyJSON  string         `json:"-"`
	AnswersJSON  string         `json:"-"`
	Status       DecisionStatus `json:"status"`
	ResultJSON   string         `json:"-"`
	SimJSON      string         `json:"-"`
	Outcome      string         `json:"outcome,omitempty"`
	SavedCostCNY float64        `json:"saved_cost_cny,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
}

type EvidenceCard struct {
	N           int      `json:"n"`
	ContentID   string   `json:"content_id,omitempty"`
	Title       string   `json:"title"`
	URL         string   `json:"url"`
	SourceType  string   `json:"source_type"`           // zhihu | global | github | official
	SourceKind  string   `json:"source_kind,omitempty"` // zhihu_argument | zhihu_comment | global
	Summary     string   `json:"summary"`
	Quote       string   `json:"quote,omitempty"` // one verbatim why-regret sentence
	ContentText string   `json:"content_text,omitempty"`
	Author      string   `json:"author,omitempty"`
	Votes       int      `json:"votes"`
	Year        int      `json:"year"`
	CreatedAt   string   `json:"created_at,omitempty"`
	OldWarning  bool     `json:"old_warning"`
	Comments    []string `json:"comments,omitempty"`
}

type RegretPoint struct {
	Title     string `json:"title"`
	Detail    string `json:"detail"`
	Citations []int  `json:"citations"`
}

type ExitCost struct {
	Money  string `json:"money"`
	Time   string `json:"time"`
	Effort string `json:"effort"`
	Notes  string `json:"notes,omitempty"`
}

type DatasetStats struct {
	Total          int      `json:"total"`
	RegretRatio    float64  `json:"regret_ratio"`
	AvgExitCostCNY float64  `json:"avg_exit_cost_cny"`
	Quotes         []string `json:"quotes"`
	Source         string   `json:"source"` // real | empty
}

type SearchResult struct {
	DecisionID   string         `json:"decision_id"`
	Evidence     []EvidenceCard `json:"evidence"`
	RegretPoints []RegretPoint  `json:"regret_points"`
	ExitCost     ExitCost       `json:"exit_cost"`
	Dataset      DatasetStats   `json:"dataset"`
	GeneratedAt  string         `json:"generated_at"`
	CacheHit     bool           `json:"cache_hit"`
	LLMCalls     int            `json:"llm_calls"`
	ZhihuCalls   int            `json:"zhihu_calls"`
	Degraded     bool           `json:"degraded,omitempty"`
}

type SimMessage struct {
	Role      string    `json:"role"` // user | future_self
	Content   string    `json:"content"`
	Citations []int     `json:"citations,omitempty"`
	Round     int       `json:"round"`
	CreatedAt time.Time `json:"created_at"`
}

type Feedback struct {
	ID              string    `json:"id"`
	DecisionID      string    `json:"decision_id,omitempty"`
	UserKey         string    `json:"-"`
	Topic           string    `json:"topic"`
	DecisionSummary string    `json:"decision_summary"`
	Verdict         string    `json:"verdict"` // regret_heavy | regret_mild | worth_it
	UsageDuration   string    `json:"usage_duration"`
	ActualExitCNY   float64   `json:"actual_exit_cost_cny,omitempty"`
	ExitCostDetail  string    `json:"exit_cost_detail,omitempty"`
	HitRegretPoints []string  `json:"hit_regret_points,omitempty"`
	ComplaintText   string    `json:"complaint_text"`
	Source          string    `json:"source"` // archived | public
	CreatedAt       time.Time `json:"created_at"`
}

type FeedbackStats struct {
	Total          int     `json:"total"`
	RegretRatio    float64 `json:"regret_ratio"`
	AvgExitCostCNY float64 `json:"avg_exit_cost_cny"`
}

type QuotaState struct {
	Mode                 string `json:"mode"` // free | byok
	Remaining            int    `json:"remaining"`
	Limit                int    `json:"limit"`
	DailyGlobalRemaining int    `json:"daily_global_remaining"`
}

type AuthUser struct {
	LoggedIn     bool   `json:"logged_in"`
	OAuthEnabled bool   `json:"oauth_enabled"`
	UID          string `json:"uid,omitempty"`
	Name         string `json:"name,omitempty"`
	AvatarURL    string `json:"avatar_url,omitempty"`
}

type HotDecision struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	URL          string `json:"url"`
	Summary      string `json:"summary"`
	Kind         string `json:"kind"`               // hot | evergreen
	Category     string `json:"category,omitempty"` // purchase | career | tech | life | feedback
	DecisionHint string `json:"decision_hint"`
}

// ProductStore is implemented by internal/repo (MySQL + memory fallback) and
// consumed by the decision engine and HTTP layer.
type ProductStore interface {
	CreateDecision(ctx context.Context, d *Decision) error
	GetDecision(ctx context.Context, id, userKey string) (*Decision, error)
	UpdateDecision(ctx context.Context, d *Decision) error
	ListDecisions(ctx context.Context, userKey string, limit int) ([]Decision, error)
	AddFeedback(ctx context.Context, f *Feedback) error
	FeedbackForTopic(ctx context.Context, topic string, limit int) ([]Feedback, error)
	FeedbackStats(ctx context.Context, topic string) (FeedbackStats, error)
	ListFeedback(ctx context.Context, q, verdict string, limit int) ([]Feedback, error)
	SaveMessage(ctx context.Context, m *SimMessage) error
	ListMessages(ctx context.Context, decisionID string) ([]SimMessage, error)
	Close() error
}

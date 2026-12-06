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
	EvidenceID  string   `json:"evidence_id,omitempty"` // P1_S2 / P1_C1 atomic sentence id
	SourceID    string   `json:"source_id,omitempty"`   // P1 shared article id
	Option      string   `json:"option,omitempty"`      // compare option label, empty for buy_or_not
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

type CostEvidence struct {
	EvidenceIDs   []string `json:"evidence_ids"`
	SupportReason string   `json:"support_reason,omitempty"`
	UserMatch     string   `json:"user_match,omitempty"` // hit | avoided | uncertain
	MatchReason   string   `json:"match_reason,omitempty"`
}

type RegretPoint struct {
	ID            string   `json:"id,omitempty"`
	Option        string   `json:"option,omitempty"`
	Title         string   `json:"title"`
	Detail        string   `json:"detail"`
	Citations     []int    `json:"citations"`
	EvidenceIDs   []string `json:"evidence_ids,omitempty"`
	SupportReason string   `json:"support_reason,omitempty"`
	UserMatch     string   `json:"user_match,omitempty"` // hit | avoided | uncertain
	MatchReason   string   `json:"match_reason,omitempty"`
}

type ExitCost struct {
	Money  string `json:"money"`
	Time   string `json:"time"`
	Effort string `json:"effort"`
	Notes  string `json:"notes,omitempty"`

	MoneyEvidence  *CostEvidence `json:"money_evidence,omitempty"`
	TimeEvidence   *CostEvidence `json:"time_evidence,omitempty"`
	EffortEvidence *CostEvidence `json:"effort_evidence,omitempty"`
}

type DecisionOption struct {
	Label    string `json:"label"`
	Expanded string `json:"expanded,omitempty"`
}

// OptionRegret is the compare-mode display unit: one option's validated regret
// points, the model-written 1-2 sentence summary for this option, and the
// 1-based card numbers it references.
type OptionRegret struct {
	Option       DecisionOption `json:"option"`
	RegretPoints []RegretPoint  `json:"regret_points"`
	// Summary is the per-option top summary (v0.6). It is omitted from archives
	// written before v0.6, so every old row still decodes unchanged.
	Summary string `json:"summary,omitempty"`
	// RegretCost is kept only for decoding legacy archives. v0.5 no longer
	// serializes or renders the 反悔代价 board.
	RegretCost ExitCost `json:"-"`
	CardNs     []int    `json:"card_ns,omitempty"`
}

// VerificationStats records what the v0.4 two-level verifier actually did, so
// reports can distinguish "no gap", "one incremental round", and "honest drop".
type VerificationStats struct {
	Level1Rejected int      `json:"level1_rejected"`
	Supported      int      `json:"supported"`
	Partial        int      `json:"partial"`
	Unsupported    int      `json:"unsupported"`
	GapSearchUsed  bool     `json:"gap_search_used"`
	GapQueries     []string `json:"gap_queries,omitempty"`
	GapCalls       int      `json:"gap_calls"`
	DroppedPoints  int      `json:"dropped_points"`
	// Cost counters are retained internally for legacy decoding only.
	DroppedCosts int `json:"-"`
}

type DatasetStats struct {
	Total          int      `json:"total"`
	RegretRatio    float64  `json:"regret_ratio"`
	AvgExitCostCNY float64  `json:"avg_exit_cost_cny"`
	Quotes         []string `json:"quotes"`
	Source         string   `json:"source"` // real | empty
}

type SearchResult struct {
	DecisionID    string           `json:"decision_id"`
	Mode          string           `json:"decision_mode,omitempty"` // buy_or_not | compare
	CoreEntity    string           `json:"core_entity,omitempty"`
	Options       []DecisionOption `json:"options,omitempty"`
	OptionRegrets []OptionRegret   `json:"option_regrets,omitempty"`
	Summary       string           `json:"summary,omitempty"`
	Evidence      []EvidenceCard   `json:"evidence"`
	RegretPoints  []RegretPoint    `json:"regret_points"`
	// Legacy v0.4 fields kept only so old archives can decode; v0.5 never
	// serializes the 反悔代价 board or the feedback dataset strip.
	ExitCost     ExitCost          `json:"-"`
	Dataset      DatasetStats      `json:"-"`
	Verification VerificationStats `json:"verification"`
	GeneratedAt  string            `json:"generated_at"`
	CacheHit     bool              `json:"cache_hit"`
	LLMCalls     int               `json:"llm_calls"`
	ZhihuCalls   int               `json:"zhihu_calls"`
	Degraded     bool              `json:"degraded,omitempty"`
}

type SimMessage struct {
	Role        string    `json:"role"` // user | future_self
	Branch      string    `json:"branch,omitempty"`
	Content     string    `json:"content"`
	Citations   []int     `json:"citations,omitempty"`
	Suggestions []string  `json:"suggestions,omitempty"`
	Round       int       `json:"round"`
	CreatedAt   time.Time `json:"created_at"`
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

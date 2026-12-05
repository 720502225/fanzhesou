package repo

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"fanzhesou/internal/model"
)

var _ model.ProductStore = (*MemoryStore)(nil)
var _ FreeChargeStore = (*MemoryStore)(nil)

// NewMemoryStore returns an empty thread-safe store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		decisions:   make(map[string]model.Decision),
		freeCharged: make(map[string]bool),
		messages:    make(map[string][]model.SimMessage),
	}
}

func (s *MemoryStore) ensureOpen() error {
	if s.closed {
		return ErrClosed
	}
	return nil
}

func (s *MemoryStore) CreateDecision(ctx context.Context, d *model.Decision) error {
	if d == nil {
		return ErrInvalidArgument
	}
	if err := ctxErr(ctx); err != nil {
		return err
	}
	if strings.TrimSpace(d.DecisionText) == "" {
		return ErrInvalidArgument
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return err
	}
	if d.ID == "" {
		d.ID = uuid.NewString()
	}
	if _, exists := s.decisions[d.ID]; exists {
		return ErrInvalidArgument
	}
	now := nowUTC()
	d.CreatedAt, d.UpdatedAt = now, now
	if d.Status == "" {
		d.Status = model.DecisionClarifying
	}
	if d.ClarifyJSON == "" {
		d.ClarifyJSON = "[]"
	}
	if d.AnswersJSON == "" {
		d.AnswersJSON = "[]"
	}
	stored := *d
	s.decisions[d.ID] = stored
	return nil
}

func (s *MemoryStore) GetDecision(ctx context.Context, id, userKey string) (*model.Decision, error) {
	if err := ctxErr(ctx); err != nil {
		return nil, err
	}
	id, err := requireID(id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	d, ok := s.decisions[id]
	if !ok {
		return nil, ErrNotFound
	}
	if userKey != "" && d.UserKey != userKey {
		return nil, ErrNotFound
	}
	out := d
	return &out, nil
}

func (s *MemoryStore) UpdateDecision(ctx context.Context, d *model.Decision) error {
	if d == nil {
		return ErrInvalidArgument
	}
	if err := ctxErr(ctx); err != nil {
		return err
	}
	id, err := requireID(d.ID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return err
	}
	if _, ok := s.decisions[id]; !ok {
		return ErrNotFound
	}
	stored := *d
	stored.UpdatedAt = nowUTC()
	s.decisions[id] = stored
	return nil
}

func (s *MemoryStore) ListDecisions(ctx context.Context, userKey string, limit int) ([]model.Decision, error) {
	if err := ctxErr(ctx); err != nil {
		return nil, err
	}
	limit = DefaultListLimit(limit)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	out := make([]model.Decision, 0, len(s.decisions))
	for _, d := range s.decisions {
		if userKey != "" && d.UserKey != userKey {
			continue
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) AddFeedback(ctx context.Context, f *model.Feedback) error {
	if f == nil {
		return ErrInvalidArgument
	}
	if err := ctxErr(ctx); err != nil {
		return err
	}
	if strings.TrimSpace(f.Topic) == "" || strings.TrimSpace(f.ComplaintText) == "" {
		return ErrInvalidArgument
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return err
	}
	if f.ID == "" {
		f.ID = uuid.NewString()
	}
	f.CreatedAt = nowUTC()
	if f.Source == "" {
		f.Source = "public"
	}
	s.feedback = append(s.feedback, cloneFeedback(*f))
	return nil
}

func (s *MemoryStore) FeedbackForTopic(ctx context.Context, topic string, limit int) ([]model.Feedback, error) {
	if err := ctxErr(ctx); err != nil {
		return nil, err
	}
	limit = DefaultListLimit(limit)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	query := normalizeQuery(topic)
	out := make([]scoredFeedback, 0, len(s.feedback))
	for _, f := range s.feedback {
		score := feedbackScore(f, query)
		if score < 0 {
			continue
		}
		out = append(out, scoredFeedback{feedback: f, score: score})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].score != out[j].score {
			return out[i].score > out[j].score
		}
		if !out[i].feedback.CreatedAt.Equal(out[j].feedback.CreatedAt) {
			return out[i].feedback.CreatedAt.After(out[j].feedback.CreatedAt)
		}
		return out[i].feedback.ID < out[j].feedback.ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	res := make([]model.Feedback, 0, len(out))
	for _, it := range out {
		res = append(res, cloneFeedback(it.feedback))
	}
	return res, nil
}

func (s *MemoryStore) FeedbackStats(ctx context.Context, topic string) (model.FeedbackStats, error) {
	if err := ctxErr(ctx); err != nil {
		return model.FeedbackStats{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return model.FeedbackStats{}, err
	}
	query := normalizeQuery(topic)
	var total, regret, costCount int
	var costSum float64
	for _, f := range s.feedback {
		if feedbackScore(f, query) < 0 {
			continue
		}
		total++
		switch f.Verdict {
		case "regret_heavy", "regret_mild":
			regret++
		}
		if f.ActualExitCNY != 0 || f.ExitCostDetail != "" {
			// The column is NOT NULL only when the user supplied a value; the memory
			// store cannot distinguish zero from unset, so only non-zero values are
			// averaged. MySQL uses the nullable column for exact semantics.
			if f.ActualExitCNY != 0 {
				costCount++
				costSum += f.ActualExitCNY
			}
		}
	}
	return buildStats(total, regret, costCount, costSum), nil
}

func (s *MemoryStore) ListFeedback(ctx context.Context, q, verdict string, limit int) ([]model.Feedback, error) {
	if err := ctxErr(ctx); err != nil {
		return nil, err
	}
	limit = DefaultListLimit(limit)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	query := normalizeQuery(q)
	verdict = strings.TrimSpace(verdict)
	out := make([]model.Feedback, 0, len(s.feedback))
	for _, f := range s.feedback {
		if verdict != "" && f.Verdict != verdict {
			continue
		}
		if feedbackScore(f, query) < 0 {
			continue
		}
		out = append(out, cloneFeedback(f))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) SaveMessage(ctx context.Context, m *model.SimMessage) error {
	// model.SimMessage carries no DecisionID, so the interface call can only land in
	// the orphan bucket. HTTP handlers use SaveMessageFor (concrete extension) which
	// keeps the real decision association.
	return s.SaveMessageFor(ctx, "", m)
}

// SaveMessageFor stores one conversation turn for a decision. It is the concrete
// extension used by cmd/server; the model.SimMessage type has no DecisionID field.
func (s *MemoryStore) SaveMessageFor(ctx context.Context, decisionID string, m *model.SimMessage) error {
	if m == nil {
		return ErrInvalidArgument
	}
	if err := ctxErr(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return err
	}
	if decisionID != "" {
		if _, ok := s.decisions[decisionID]; !ok {
			return ErrNotFound
		}
	}
	stored := *m
	if stored.Role == "" {
		stored.Role = "future_self"
	}
	stored.CreatedAt = nowUTC()
	if stored.Citations != nil {
		stored.Citations = append([]int(nil), stored.Citations...)
	}
	s.messages[decisionID] = append(s.messages[decisionID], stored)
	return nil
}

func (s *MemoryStore) ListMessages(ctx context.Context, decisionID string) ([]model.SimMessage, error) {
	if err := ctxErr(ctx); err != nil {
		return nil, err
	}
	decisionID = strings.TrimSpace(decisionID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	stored := s.messages[decisionID]
	out := make([]model.SimMessage, len(stored))
	copy(out, stored)
	if out == nil {
		out = []model.SimMessage{}
	}
	return out, nil
}

func (s *MemoryStore) SetFreeCharged(ctx context.Context, decisionID string, charged bool) (bool, error) {
	if err := ctxErr(ctx); err != nil {
		return false, err
	}
	decisionID, err := requireID(decisionID)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return false, err
	}
	if _, ok := s.decisions[decisionID]; !ok {
		return false, ErrNotFound
	}
	current := s.freeCharged[decisionID]
	if current == charged {
		return false, nil
	}
	s.freeCharged[decisionID] = charged
	return true, nil
}

// FreeCharged reports whether a decision already consumed a free slot.
func (s *MemoryStore) FreeCharged(ctx context.Context, decisionID string) (bool, error) {
	if err := ctxErr(ctx); err != nil {
		return false, err
	}
	decisionID, err := requireID(decisionID)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return false, err
	}
	if _, ok := s.decisions[decisionID]; !ok {
		return false, ErrNotFound
	}
	return s.freeCharged[decisionID], nil
}

func (s *MemoryStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.decisions = nil
	s.freeCharged = nil
	s.feedback = nil
	s.messages = nil
	return nil
}

type scoredFeedback struct {
	feedback model.Feedback
	score    int
}

// buildStats computes the contract's real statistics. Empty datasets stay
// zero-valued (the API surfaces source=empty rather than fabricating numbers).
func buildStats(total, regret, costCount int, costSum float64) model.FeedbackStats {
	stats := model.FeedbackStats{Total: total}
	if total > 0 {
		stats.RegretRatio = round4(float64(regret) / float64(total))
	}
	if costCount > 0 {
		stats.AvgExitCostCNY = round2(costSum / float64(costCount))
	}
	return stats
}

func round2(v float64) float64 { return float64(int64(v*100+0.5)) / 100 }
func round4(v float64) float64 { return float64(int64(v*10000+0.5)) / 10000 }

func cloneFeedback(f model.Feedback) model.Feedback {
	out := f
	if f.HitRegretPoints != nil {
		out.HitRegretPoints = append([]string(nil), f.HitRegretPoints...)
	}
	return out
}

// normalizeQuery turns a free-text topic into lower-cased tokens. CJK runs are
// kept whole and additionally expanded into 2-grams so a short query still hits.
func normalizeQuery(q string) []string {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return nil
	}
	fields := strings.FieldsFunc(q, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(",，。;；:：!?！？、/\\|()（）[]【】\"'", r)
	})
	seen := map[string]struct{}{}
	out := make([]string, 0, len(fields)*3)
	add := func(s string) {
		if len([]rune(s)) < 2 {
			return
		}
		if _, ok := seen[s]; ok {
			return
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	for _, f := range fields {
		add(f)
		runes := []rune(f)
		if hasCJK(runes) && len(runes) > 2 {
			for i := 0; i+1 < len(runes); i++ {
				add(string(runes[i : i+2]))
			}
		}
	}
	return out
}

func hasCJK(runes []rune) bool {
	for _, r := range runes {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// feedbackScore returns -1 when the record does not match; otherwise a positive
// relevance score. An empty query matches everything with score 0.
func feedbackScore(f model.Feedback, tokens []string) int {
	if len(tokens) == 0 {
		return 0
	}
	haystack := strings.ToLower(strings.Join([]string{
		f.Topic, f.DecisionSummary, f.ComplaintText,
		strings.Join(f.HitRegretPoints, " "), f.ExitCostDetail,
	}, " "))
	score := 0
	for _, t := range tokens {
		if strings.Contains(haystack, t) {
			score++
		}
	}
	if score == 0 {
		return -1
	}
	return score
}

func ctxErr(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}

// jsonStrings marshals a string slice for the *_json columns. nil becomes [].
func jsonStrings(v []string) string {
	if v == nil {
		v = []string{}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func parseJSONStrings(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

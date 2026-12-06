package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"fanzhesou/internal/model"
)

var _ model.ProductStore = (*MySQLStore)(nil)
var _ FreeChargeStore = (*MySQLStore)(nil)

const decisionColumns = `id, user_key, decision_text, source_url, clarify_json, answers_json, status, result_json, sim_json, outcome, saved_cost_cny, free_charged, created_at, updated_at`

const feedbackColumns = `id, decision_id, user_key, topic, decision_summary, verdict, usage_duration, actual_exit_cost_cny, exit_cost_detail, hit_regret_points_json, complaint_text, source, created_at`

func (s *MySQLStore) ensureOpen() error {
	if s == nil || s.closed || s.db == nil {
		return ErrClosed
	}
	return nil
}

func (s *MySQLStore) CreateDecision(ctx context.Context, d *model.Decision) error {
	if d == nil {
		return ErrInvalidArgument
	}
	if err := s.ensureOpen(); err != nil {
		return err
	}
	if strings.TrimSpace(d.DecisionText) == "" {
		return ErrInvalidArgument
	}
	if d.ID == "" {
		d.ID = uuid.NewString()
	}
	now := nowUTC()
	if d.CreatedAt.IsZero() {
		d.CreatedAt = now
	}
	d.UpdatedAt = now
	if d.Status == "" {
		d.Status = model.DecisionClarifying
	}
	if d.ClarifyJSON == "" {
		d.ClarifyJSON = "[]"
	}
	if d.AnswersJSON == "" {
		d.AnswersJSON = "[]"
	}
	if d.ResultJSON == "" {
		d.ResultJSON = "{}"
	}
	if d.SimJSON == "" {
		d.SimJSON = "[]"
	}
	execCtx, cancel := opCtx(ctx)
	defer cancel()
	_, err := s.db.ExecContext(execCtx, `INSERT INTO decisions (`+decisionColumns+`)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		d.ID, d.UserKey, d.DecisionText, d.SourceURL, d.ClarifyJSON, d.AnswersJSON,
		string(d.Status), d.ResultJSON, d.SimJSON, d.Outcome, d.SavedCostCNY,
		false, d.CreatedAt, d.UpdatedAt)
	if err != nil {
		return fmt.Errorf("repo: create decision: %w", err)
	}
	return nil
}

func (s *MySQLStore) GetDecision(ctx context.Context, id, userKey string) (*model.Decision, error) {
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	id, err := requireID(id)
	if err != nil {
		return nil, err
	}
	execCtx, cancel := opCtx(ctx)
	defer cancel()
	row := s.db.QueryRowContext(execCtx, `SELECT `+decisionColumns+` FROM decisions WHERE id = ?`, id)
	d, err := scanDecision(row)
	if err != nil {
		return nil, err
	}
	if userKey != "" && d.UserKey != userKey {
		return nil, ErrNotFound
	}
	return d, nil
}

func (s *MySQLStore) UpdateDecision(ctx context.Context, d *model.Decision) error {
	if d == nil {
		return ErrInvalidArgument
	}
	if err := s.ensureOpen(); err != nil {
		return err
	}
	id, err := requireID(d.ID)
	if err != nil {
		return err
	}
	d.UpdatedAt = nowUTC()
	execCtx, cancel := opCtx(ctx)
	defer cancel()
	res, err := s.db.ExecContext(execCtx, `UPDATE decisions SET
			decision_text = ?, source_url = ?, clarify_json = ?, answers_json = ?,
			status = ?, result_json = ?, sim_json = ?, outcome = ?, saved_cost_cny = ?,
			updated_at = ?
		WHERE id = ?`,
		d.DecisionText, d.SourceURL, d.ClarifyJSON, d.AnswersJSON, string(d.Status),
		d.ResultJSON, d.SimJSON, d.Outcome, d.SavedCostCNY, d.UpdatedAt, id)
	if err != nil {
		return fmt.Errorf("repo: update decision: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// MySQL reports 0 changed rows when values are identical, so verify existence.
		exists, err := s.decisionExists(execCtx, id)
		if err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
	}
	return nil
}

func (s *MySQLStore) decisionExists(ctx context.Context, id string) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM decisions WHERE id = ?`, id).Scan(&one)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("repo: check decision: %w", err)
	}
	return true, nil
}

func (s *MySQLStore) ListDecisions(ctx context.Context, userKey string, limit int) ([]model.Decision, error) {
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	limit = DefaultListLimit(limit)
	execCtx, cancel := opCtx(ctx)
	defer cancel()
	rows, err := s.db.QueryContext(execCtx, `SELECT `+decisionColumns+`
		FROM decisions WHERE user_key = ? ORDER BY created_at DESC, id ASC LIMIT ?`, userKey, limit)
	if err != nil {
		return nil, fmt.Errorf("repo: list decisions: %w", err)
	}
	defer rows.Close()
	out := make([]model.Decision, 0, limit)
	for rows.Next() {
		d, err := scanDecision(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("repo: list decisions: %w", err)
	}
	return out, nil
}

func (s *MySQLStore) AddFeedback(ctx context.Context, f *model.Feedback) error {
	if f == nil {
		return ErrInvalidArgument
	}
	if err := s.ensureOpen(); err != nil {
		return err
	}
	if strings.TrimSpace(f.Topic) == "" || strings.TrimSpace(f.ComplaintText) == "" {
		return ErrInvalidArgument
	}
	if f.ID == "" {
		f.ID = uuid.NewString()
	}
	if f.CreatedAt.IsZero() {
		f.CreatedAt = nowUTC()
	}
	if f.Source == "" {
		f.Source = "public"
	}
	var decisionID any
	if strings.TrimSpace(f.DecisionID) != "" {
		decisionID = f.DecisionID
	}
	var cost any
	if f.ActualExitCNY != 0 {
		cost = f.ActualExitCNY
	}
	execCtx, cancel := opCtx(ctx)
	defer cancel()
	_, err := s.db.ExecContext(execCtx, `INSERT INTO decision_feedback (`+feedbackColumns+`)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		f.ID, decisionID, f.UserKey, f.Topic, f.DecisionSummary, f.Verdict,
		f.UsageDuration, cost, f.ExitCostDetail, jsonStrings(f.HitRegretPoints),
		f.ComplaintText, f.Source, f.CreatedAt)
	if err != nil {
		return fmt.Errorf("repo: add feedback: %w", err)
	}
	return nil
}

// feedbackMatchClause is the ngram FULLTEXT predicate. It is only valid when all
// three indexed columns are listed.
func feedbackMatchClause() string {
	return `MATCH(topic, decision_summary, complaint_text) AGAINST (? IN NATURAL LANGUAGE MODE)`
}

func (s *MySQLStore) FeedbackForTopic(ctx context.Context, topic string, limit int) ([]model.Feedback, error) {
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	limit = DefaultListLimit(limit)
	topic = strings.TrimSpace(topic)
	execCtx, cancel := opCtx(ctx)
	defer cancel()

	query := `SELECT ` + feedbackColumns + ` FROM decision_feedback`
	args := []any{}
	if topic != "" {
		query += ` WHERE ` + feedbackMatchClause()
		args = append(args, topic)
	}
	query += ` ORDER BY created_at DESC, id ASC LIMIT ?`
	args = append(args, limit)
	out, err := s.queryFeedback(execCtx, query, args...)
	if err != nil {
		return nil, err
	}
	if len(out) > 0 || topic == "" {
		return out, nil
	}
	// Ngram FULLTEXT can legitimately miss very short queries; a bounded LIKE
	// fallback keeps same-topic feedback visible. It never fabricates rows.
	likeQuery, likeArgs := likeFeedbackQuery(topic, "", limit)
	return s.queryFeedback(execCtx, likeQuery, likeArgs...)
}

func (s *MySQLStore) FeedbackStats(ctx context.Context, topic string) (model.FeedbackStats, error) {
	if err := s.ensureOpen(); err != nil {
		return model.FeedbackStats{}, err
	}
	topic = strings.TrimSpace(topic)
	execCtx, cancel := opCtx(ctx)
	defer cancel()
	query := `SELECT COUNT(*) AS total,
			COALESCE(SUM(verdict IN ('regret_heavy','regret_mild')), 0) AS regret,
			COUNT(actual_exit_cost_cny) AS cost_count,
			COALESCE(SUM(actual_exit_cost_cny), 0) AS cost_sum
		FROM decision_feedback`
	args := []any{}
	if topic != "" {
		query += ` WHERE ` + feedbackMatchClause()
		args = append(args, topic)
	}
	var total, regret, costCount int
	var costSum float64
	if err := s.db.QueryRowContext(execCtx, query, args...).Scan(&total, &regret, &costCount, &costSum); err != nil {
		return model.FeedbackStats{}, fmt.Errorf("repo: feedback stats: %w", err)
	}
	return buildStats(total, regret, costCount, costSum), nil
}

func (s *MySQLStore) ListFeedback(ctx context.Context, q, verdict string, limit int) ([]model.Feedback, error) {
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	limit = DefaultListLimit(limit)
	execCtx, cancel := opCtx(ctx)
	defer cancel()
	query, args := feedbackFilterQuery(q, verdict, limit)
	out, err := s.queryFeedback(execCtx, query, args...)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 && strings.TrimSpace(q) != "" {
		likeQuery, likeArgs := likeFeedbackQuery(q, verdict, limit)
		return s.queryFeedback(execCtx, likeQuery, likeArgs...)
	}
	return out, nil
}

func (s *MySQLStore) queryFeedback(ctx context.Context, query string, args ...any) ([]model.Feedback, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("repo: query feedback: %w", err)
	}
	defer rows.Close()
	out := make([]model.Feedback, 0, len(args)+1)
	for rows.Next() {
		f, err := scanFeedback(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("repo: query feedback: %w", err)
	}
	return out, nil
}

func (s *MySQLStore) SaveMessage(ctx context.Context, m *model.SimMessage) error {
	return s.SaveMessageFor(ctx, "", m)
}

// SaveMessageFor is the concrete path used by cmd/server.
func (s *MySQLStore) SaveMessageFor(ctx context.Context, decisionID string, m *model.SimMessage) error {
	if m == nil {
		return ErrInvalidArgument
	}
	if err := s.ensureOpen(); err != nil {
		return err
	}
	if m.Role == "" {
		m.Role = "future_self"
	}
	branch := normalizeMessageBranch(m.Branch)
	m.Branch = branch
	execCtx, cancel := opCtx(ctx)
	defer cancel()
	_, err := s.db.ExecContext(execCtx, `INSERT INTO decision_messages
		(id, decision_id, branch, role, content, citations_json, suggestions_json, round, created_at)
		VALUES (?,?,?,?,?,?,?,?,?)`,
		uuid.NewString(), decisionID, branch, m.Role, m.Content, jsonInts(m.Citations),
		jsonStrings(m.Suggestions), m.Round, nowUTC())
	if err != nil {
		return fmt.Errorf("repo: save message: %w", err)
	}
	return nil
}

func (s *MySQLStore) ListMessages(ctx context.Context, decisionID string) ([]model.SimMessage, error) {
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	execCtx, cancel := opCtx(ctx)
	defer cancel()
	rows, err := s.db.QueryContext(execCtx, `SELECT branch, role, content, citations_json, suggestions_json, round, created_at
		FROM decision_messages WHERE decision_id = ? ORDER BY round ASC, created_at ASC, id ASC`,
		strings.TrimSpace(decisionID))
	if err != nil {
		return nil, fmt.Errorf("repo: list messages: %w", err)
	}
	defer rows.Close()
	out := make([]model.SimMessage, 0, 6)
	for rows.Next() {
		var (
			branch, role, content, citationsRaw string
			suggestionsRaw                      sql.NullString
			round                               int
			createdAt                           = nowUTC()
		)
		if err := rows.Scan(&branch, &role, &content, &citationsRaw, &suggestionsRaw, &round, &createdAt); err != nil {
			return nil, fmt.Errorf("repo: scan message: %w", err)
		}
		out = append(out, model.SimMessage{
			Role: role, Branch: normalizeMessageBranch(branch), Content: content,
			Citations: parseJSONInts(citationsRaw), Suggestions: parseJSONStrings(suggestionsRaw.String),
			Round: round, CreatedAt: createdAt,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("repo: list messages: %w", err)
	}
	return out, nil
}

func (s *MySQLStore) SetFreeCharged(ctx context.Context, decisionID string, charged bool) (bool, error) {
	if err := s.ensureOpen(); err != nil {
		return false, err
	}
	id, err := requireID(decisionID)
	if err != nil {
		return false, err
	}
	execCtx, cancel := opCtx(ctx)
	defer cancel()
	var (
		res sql.Result
		q   string
	)
	if charged {
		q = `UPDATE decisions SET free_charged = 1 WHERE id = ? AND free_charged = 0`
	} else {
		q = `UPDATE decisions SET free_charged = 0 WHERE id = ? AND free_charged = 1`
	}
	res, err = s.db.ExecContext(execCtx, q, id)
	if err != nil {
		return false, fmt.Errorf("repo: set free charged: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("repo: set free charged: %w", err)
	}
	return n > 0, nil
}

// FreeCharged reports whether a decision already consumed a free slot.
func (s *MySQLStore) FreeCharged(ctx context.Context, decisionID string) (bool, error) {
	if err := s.ensureOpen(); err != nil {
		return false, err
	}
	id, err := requireID(decisionID)
	if err != nil {
		return false, err
	}
	execCtx, cancel := opCtx(ctx)
	defer cancel()
	var charged bool
	err = s.db.QueryRowContext(execCtx, `SELECT free_charged FROM decisions WHERE id = ?`, id).Scan(&charged)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("repo: read free charged: %w", err)
	}
	return charged, nil
}

// DeleteDecision removes a decision and its messages; feedback rows keep their
// dataset value with decision_id set to NULL. It is a privacy helper not exposed by
// the product contract yet.
func (s *MySQLStore) DeleteDecision(ctx context.Context, id, userKey string) error {
	if err := s.ensureOpen(); err != nil {
		return err
	}
	id, err := requireID(id)
	if err != nil {
		return err
	}
	execCtx, cancel := opCtx(ctx)
	defer cancel()
	if userKey != "" {
		if _, err := s.db.ExecContext(execCtx, `DELETE FROM decisions WHERE id = ? AND user_key = ?`, id, userKey); err != nil {
			return fmt.Errorf("repo: delete decision: %w", err)
		}
		_, _ = s.db.ExecContext(execCtx, `DELETE FROM decision_messages WHERE decision_id = ?`, id)
		return nil
	}
	if _, err := s.db.ExecContext(execCtx, `DELETE FROM decisions WHERE id = ?`, id); err != nil {
		return fmt.Errorf("repo: delete decision: %w", err)
	}
	_, _ = s.db.ExecContext(execCtx, `DELETE FROM decision_messages WHERE decision_id = ?`, id)
	return nil
}

func (s *MySQLStore) DeleteFeedback(ctx context.Context, id, userKey string) error {
	if err := s.ensureOpen(); err != nil {
		return err
	}
	id, err := requireID(id)
	if err != nil {
		return err
	}
	execCtx, cancel := opCtx(ctx)
	defer cancel()
	if userKey != "" {
		if _, err := s.db.ExecContext(execCtx, `DELETE FROM decision_feedback WHERE id = ? AND user_key = ?`, id, userKey); err != nil {
			return fmt.Errorf("repo: delete feedback: %w", err)
		}
		return nil
	}
	if _, err := s.db.ExecContext(execCtx, `DELETE FROM decision_feedback WHERE id = ?`, id); err != nil {
		return fmt.Errorf("repo: delete feedback: %w", err)
	}
	return nil
}

func (s *MySQLStore) Close() error {
	if s == nil || s.closed {
		return nil
	}
	s.closed = true
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanDecision(row rowScanner) (*model.Decision, error) {
	var (
		d          model.Decision
		status     string
		freeCharge bool
	)
	err := row.Scan(&d.ID, &d.UserKey, &d.DecisionText, &d.SourceURL, &d.ClarifyJSON,
		&d.AnswersJSON, &status, &d.ResultJSON, &d.SimJSON, &d.Outcome, &d.SavedCostCNY,
		&freeCharge, &d.CreatedAt, &d.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repo: scan decision: %w", err)
	}
	d.Status = model.DecisionStatus(status)
	return &d, nil
}

func scanFeedback(row rowScanner) (*model.Feedback, error) {
	var (
		f             model.Feedback
		decisionID    sql.NullString
		actualCost    sql.NullFloat64
		hitPointsJSON string
	)
	err := row.Scan(&f.ID, &decisionID, &f.UserKey, &f.Topic, &f.DecisionSummary,
		&f.Verdict, &f.UsageDuration, &actualCost, &f.ExitCostDetail, &hitPointsJSON,
		&f.ComplaintText, &f.Source, &f.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repo: scan feedback: %w", err)
	}
	if decisionID.Valid {
		f.DecisionID = decisionID.String
	}
	if actualCost.Valid {
		f.ActualExitCNY = actualCost.Float64
	}
	f.HitRegretPoints = parseJSONStrings(hitPointsJSON)
	return &f, nil
}

func jsonInts(v []int) string {
	if len(v) == 0 {
		return "[]"
	}
	var b strings.Builder
	b.WriteByte('[')
	for i, n := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(fmt.Sprintf("%d", n))
	}
	b.WriteByte(']')
	return b.String()
}

func parseJSONInts(raw string) []int {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	var out []int
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

// likeFeedbackQuery builds a bounded LIKE filter used when FULLTEXT cannot match
// (too-short CJK queries) or returns nothing. Tokens are capped and escaped.
func likeFeedbackQuery(q, verdict string, limit int) (string, []any) {
	query := `SELECT ` + feedbackColumns + ` FROM decision_feedback WHERE 1=1`
	args := []any{}
	tokens := normalizeQuery(q)
	for i, token := range tokens {
		if i >= 4 {
			break
		}
		pattern := "%" + escapeLike(token) + "%"
		query += ` AND (topic LIKE ? ESCAPE '\\' OR decision_summary LIKE ? ESCAPE '\\' OR complaint_text LIKE ? ESCAPE '\\')`
		args = append(args, pattern, pattern, pattern)
	}
	if verdict != "" {
		query += ` AND verdict = ?`
		args = append(args, verdict)
	}
	query += ` ORDER BY created_at DESC, id ASC LIMIT ?`
	args = append(args, limit)
	return query, args
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "%", `\%`)
	s = strings.ReplaceAll(s, "_", `\_`)
	return s
}

// feedbackFilterQuery uses FULLTEXT for archive search and falls back to LIKE for
// queries that ngram cannot tokenize.
func feedbackFilterQuery(q, verdict string, limit int) (string, []any) {
	q = strings.TrimSpace(q)
	query := `SELECT ` + feedbackColumns + ` FROM decision_feedback WHERE 1=1`
	args := []any{}
	if q != "" {
		query += ` AND ` + feedbackMatchClause()
		args = append(args, q)
	}
	if verdict != "" {
		query += ` AND verdict = ?`
		args = append(args, verdict)
	}
	query += ` ORDER BY created_at DESC, id ASC LIMIT ?`
	args = append(args, limit)
	return query, args
}

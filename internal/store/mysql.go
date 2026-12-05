package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"fanzhesou/internal/model"
)

var _ model.Store = (*MySQLStore)(nil)

// Connection-pool sizing for the single-demo-night workload. Deliberately small: the
// MySQL container runs under a 384 MiB hard limit.
const (
	mysqlMaxOpenConns    = 10
	mysqlMaxIdleConns    = 5
	mysqlConnMaxLifetime = 5 * time.Minute
	mysqlConnMaxIdleTime = 2 * time.Minute
	mysqlPingTimeout     = 3 * time.Second
)

// defaultUnitQuality mirrors the column default in migrations/schema.sql.
const defaultUnitQuality = 0.5

// MySQLStore is the production model.Store implementation (database/sql, no ORM).
type MySQLStore struct {
	db       *sql.DB
	fallback fulltextFallback
}

// NewMySQL opens the pool, verifies connectivity with a 3s ping and returns the store.
// The DSN is treated as a secret: it is never logged or included in returned errors.
func NewMySQL(ctx context.Context, dsn string) (*MySQLStore, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, fmt.Errorf("%w: mysql dsn is empty", ErrInvalidArgument)
	}
	mc, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, fmt.Errorf("store: parse mysql dsn: %w", err)
	}
	// The store depends on these regardless of how the DSN was supplied.
	mc.ParseTime = true
	mc.Loc = time.UTC

	connector, err := mysql.NewConnector(mc)
	if err != nil {
		return nil, fmt.Errorf("store: create mysql connector: %w", err)
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(mysqlMaxOpenConns)
	db.SetMaxIdleConns(mysqlMaxIdleConns)
	db.SetConnMaxLifetime(mysqlConnMaxLifetime)
	db.SetConnMaxIdleTime(mysqlConnMaxIdleTime)

	pingCtx, cancel := withTimeout(ctx, mysqlPingTimeout)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: mysql ping failed (is the mysql container up?): %w", err)
	}
	return &MySQLStore{db: db}, nil
}

// DB exposes the underlying pool so the server can call ApplySchema at startup.
func (s *MySQLStore) DB() *sql.DB {
	if s == nil {
		return nil
	}
	return s.db
}

// EnsureSchema applies migrations/schema.sql idempotently through the store's pool.
func (s *MySQLStore) EnsureSchema(ctx context.Context, schemaPath string) error {
	if s == nil || s.db == nil {
		return ErrClosed
	}
	if err := ApplySchema(ctx, s.db, schemaPath); err != nil {
		return err
	}
	// A freshly applied schema may have restored the FULLTEXT index.
	s.fallback.reset()
	return nil
}

// CreateDebateSession inserts a session, assigning id/created_at when absent.
func (s *MySQLStore) CreateDebateSession(ctx context.Context, session *model.DebateSession) error {
	if s == nil || s.db == nil {
		return ErrClosed
	}
	if session == nil {
		return fmt.Errorf("%w: nil debate session", ErrInvalidArgument)
	}
	rec := *session
	if strings.TrimSpace(rec.ID) == "" {
		rec.ID = newID()
	}
	rec.CreatedAt = normalizeTimestamp(rec.CreatedAt)
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = nowUTC()
	}

	ctx, cancel := withTimeout(ctx, opTimeout)
	defer cancel()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO debate_session
			(id, question_title, target_quote, source_url, context_json, style, extra_requirement, page_kind, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		truncateRunes(rec.ID, 36),
		truncateRunes(rec.QuestionTitle, 512),
		truncateRunes(rec.TargetQuote, textRuneLimit),
		truncateRunes(rec.SourceURL, 1024),
		rec.ContextJSON,
		truncateRunes(string(rec.Style), 16),
		truncateRunes(rec.ExtraRequirement, 1024),
		truncateRunes(rec.PageKind, 16),
		rec.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("store: create debate session: %w", mapMySQLError(err))
	}
	*session = rec
	return nil
}

// CreateDebateRun inserts a run; the session must already exist (FK is enforced).
func (s *MySQLStore) CreateDebateRun(ctx context.Context, run *model.DebateRun) error {
	if s == nil || s.db == nil {
		return ErrClosed
	}
	if run == nil {
		return fmt.Errorf("%w: nil debate run", ErrInvalidArgument)
	}
	rec := *run
	if strings.TrimSpace(rec.ID) == "" {
		rec.ID = newID()
	}
	if strings.TrimSpace(rec.SessionID) == "" {
		return fmt.Errorf("%w: debate run requires a session id", ErrInvalidArgument)
	}
	rec.Status = normalizeRunStatus(rec.Status)
	rec.CreatedAt = normalizeTimestamp(rec.CreatedAt)
	rec.UpdatedAt = normalizeTimestamp(rec.UpdatedAt)
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = nowUTC()
	}
	if rec.UpdatedAt.IsZero() {
		rec.UpdatedAt = rec.CreatedAt
	}
	rec.CompletedAt = normalizeTimePtr(rec.CompletedAt)

	ctx, cancel := withTimeout(ctx, opTimeout)
	defer cancel()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO debate_run
			(id, session_id, status, stage, route, xray_json, result_json, error_code, error_message,
			 zhihu_calls, llm_calls, cache_hit, created_at, updated_at, completed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		truncateRunes(rec.ID, 36),
		truncateRunes(rec.SessionID, 36),
		truncateRunes(string(rec.Status), 24),
		truncateRunes(rec.Stage, 32),
		truncateRunes(string(rec.Route), 32),
		rec.XrayJSON,
		rec.ResultJSON,
		truncateRunes(rec.ErrorCode, 64),
		truncateRunes(rec.ErrorMessage, 1024),
		nonNegative(rec.ZhihuCalls),
		nonNegative(rec.LLMCalls),
		boolToTinyInt(rec.CacheHit),
		rec.CreatedAt,
		rec.UpdatedAt,
		timePtrToSQL(rec.CompletedAt),
	)
	if err != nil {
		return fmt.Errorf("store: create debate run: %w", mapMySQLError(err))
	}
	*run = rec
	return nil
}

// UpdateDebateRun persists every mutable field of an existing run.
func (s *MySQLStore) UpdateDebateRun(ctx context.Context, run *model.DebateRun) error {
	if s == nil || s.db == nil {
		return ErrClosed
	}
	if run == nil {
		return fmt.Errorf("%w: nil debate run", ErrInvalidArgument)
	}
	if strings.TrimSpace(run.ID) == "" {
		return fmt.Errorf("%w: debate run id is required", ErrInvalidArgument)
	}
	rec := *run
	rec.Status = normalizeRunStatus(rec.Status)
	rec.UpdatedAt = nowUTC()
	rec.CompletedAt = normalizeTimePtr(rec.CompletedAt)

	ctx, cancel := withTimeout(ctx, opTimeout)
	defer cancel()
	res, err := s.db.ExecContext(ctx, `
		UPDATE debate_run SET
			status = ?, stage = ?, route = ?, xray_json = ?, result_json = ?,
			error_code = ?, error_message = ?, zhihu_calls = ?, llm_calls = ?, cache_hit = ?,
			updated_at = ?, completed_at = ?
		WHERE id = ?`,
		truncateRunes(string(rec.Status), 24),
		truncateRunes(rec.Stage, 32),
		truncateRunes(string(rec.Route), 32),
		rec.XrayJSON,
		rec.ResultJSON,
		truncateRunes(rec.ErrorCode, 64),
		truncateRunes(rec.ErrorMessage, 1024),
		nonNegative(rec.ZhihuCalls),
		nonNegative(rec.LLMCalls),
		boolToTinyInt(rec.CacheHit),
		rec.UpdatedAt,
		timePtrToSQL(rec.CompletedAt),
		truncateRunes(rec.ID, 36),
	)
	if err != nil {
		return fmt.Errorf("store: update debate run: %w", mapMySQLError(err))
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update debate run rows: %w", err)
	}
	if affected == 0 {
		// Either the row does not exist, or the update was a no-op within one ms tick.
		exists, err := s.runExists(ctx, rec.ID)
		if err != nil {
			return err
		}
		if !exists {
			return fmt.Errorf("%w: debate run %s", ErrNotFound, rec.ID)
		}
	}
	*run = rec
	return nil
}

// GetDebateRun loads a run by id.
func (s *MySQLStore) GetDebateRun(ctx context.Context, id string) (*model.DebateRun, error) {
	if s == nil || s.db == nil {
		return nil, ErrClosed
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: debate run id is required", ErrInvalidArgument)
	}
	ctx, cancel := withTimeout(ctx, opTimeout)
	defer cancel()
	row := s.db.QueryRowContext(ctx, `
		SELECT id, session_id, status, stage, route, xray_json, result_json, error_code, error_message,
		       zhihu_calls, llm_calls, cache_hit, created_at, updated_at, completed_at
		FROM debate_run WHERE id = ?`, id)

	var (
		rec          model.DebateRun
		status       string
		route        string
		zhihuCalls   int
		llmCalls     int
		cacheHit     int64
		completedRaw sql.NullTime
	)
	if err := row.Scan(
		&rec.ID, &rec.SessionID, &status, &rec.Stage, &route, &rec.XrayJSON, &rec.ResultJSON,
		&rec.ErrorCode, &rec.ErrorMessage, &zhihuCalls, &llmCalls, &cacheHit,
		&rec.CreatedAt, &rec.UpdatedAt, &completedRaw,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: debate run %s", ErrNotFound, id)
		}
		return nil, fmt.Errorf("store: get debate run: %w", err)
	}
	rec.Status = model.RunStatus(status)
	rec.Route = model.Route(route)
	rec.ZhihuCalls = zhihuCalls
	rec.LLMCalls = llmCalls
	rec.CacheHit = cacheHit != 0
	if completedRaw.Valid {
		t := completedRaw.Time.UTC()
		rec.CompletedAt = &t
	}
	return &rec, nil
}

// SaveArgumentUnit upserts by source_url_hash. On duplicate: richer content wins (only
// when the incoming quality_score is strictly higher), the score never decreases, and
// updated_at always advances. Mirrors the in-memory store exactly.
func (s *MySQLStore) SaveArgumentUnit(ctx context.Context, unit *model.ArgumentUnit) error {
	if s == nil || s.db == nil {
		return ErrClosed
	}
	if unit == nil {
		return fmt.Errorf("%w: nil argument unit", ErrInvalidArgument)
	}
	rec := sanitizeUnit(unit)
	rec.UpdatedAt = nowUTC()
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = rec.UpdatedAt
	}

	ctx, cancel := withTimeout(ctx, opTimeout)
	defer cancel()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO argument_unit
			(id, source_url, source_url_hash, source_title, quote, approach, analogy, tags,
			 quality_score, fact_verified, evidence_type, authority_level, vote_up_count,
			 source_published, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			source_url      = IF(VALUES(quality_score) > quality_score, VALUES(source_url), source_url),
			source_title    = IF(VALUES(quality_score) > quality_score, VALUES(source_title), source_title),
			quote           = IF(VALUES(quality_score) > quality_score, VALUES(quote), quote),
			approach        = IF(VALUES(quality_score) > quality_score, VALUES(approach), approach),
			analogy         = IF(VALUES(quality_score) > quality_score, VALUES(analogy), analogy),
			tags            = IF(VALUES(quality_score) > quality_score, VALUES(tags), tags),
			evidence_type   = IF(VALUES(quality_score) > quality_score, VALUES(evidence_type), evidence_type),
			authority_level = IF(VALUES(quality_score) > quality_score, VALUES(authority_level), authority_level),
			fact_verified   = IF(VALUES(quality_score) > quality_score, VALUES(fact_verified), fact_verified),
			vote_up_count   = GREATEST(vote_up_count, VALUES(vote_up_count)),
			source_published = COALESCE(source_published, VALUES(source_published)),
			quality_score   = GREATEST(quality_score, VALUES(quality_score)),
			updated_at      = VALUES(updated_at)`,
		rec.ID,
		rec.SourceURL,
		rec.SourceURLHash,
		rec.SourceTitle,
		rec.Quote,
		rec.Approach,
		rec.Analogy,
		rec.Tags,
		rec.QualityScore,
		boolToTinyInt(rec.FactVerified),
		rec.EvidenceType,
		rec.AuthorityLevel,
		nonNegative(rec.VoteUpCount),
		timeToSQL(rec.SourcePublished),
		rec.CreatedAt,
		rec.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("store: save argument unit: %w", mapMySQLError(err))
	}
	*unit = rec
	return nil
}

// SearchArgumentUnits searches quote/approach/analogy/tags with the ngram FULLTEXT index
// and transparently falls back to LIKE when the index or parser is unavailable.
func (s *MySQLStore) SearchArgumentUnits(ctx context.Context, terms []string, limit int) ([]model.ArgumentUnit, error) {
	if s == nil || s.db == nil {
		return nil, ErrClosed
	}
	clean := normalizeTerms(terms)
	limit = clampSearchLimit(limit)

	ctx, cancel := withTimeout(ctx, opTimeout)
	defer cancel()

	if len(clean) == 0 {
		return s.queryUnits(ctx,
			"SELECT "+unitColumns+" FROM argument_unit"+
				" ORDER BY quality_score DESC, updated_at DESC, id ASC LIMIT ?", limit)
	}

	if !s.fallback.disabledAt(time.Now()) {
		query, args, ok := fulltextSearchQuery(clean, limit)
		if ok {
			units, err := s.queryUnits(ctx, query, args...)
			if err == nil {
				return units, nil
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, fmt.Errorf("store: search argument units: %w", ctxErr)
			}
			if s.fallback.disable(time.Now()) {
				slog.Default().Warn("store: FULLTEXT ngram search unavailable, using LIKE fallback",
					"error", err)
			}
		}
	}

	query, args := likeSearchQuery(clean, limit)
	units, err := s.queryUnits(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: search argument units: %w", err)
	}
	return units, nil
}

// GetArgumentUnit loads a single unit by id.
func (s *MySQLStore) GetArgumentUnit(ctx context.Context, id string) (*model.ArgumentUnit, error) {
	if s == nil || s.db == nil {
		return nil, ErrClosed
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: argument unit id is required", ErrInvalidArgument)
	}
	ctx, cancel := withTimeout(ctx, opTimeout)
	defer cancel()
	row := s.db.QueryRowContext(ctx, "SELECT "+unitColumns+" FROM argument_unit WHERE id = ?", id)
	unit, err := scanUnit(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: argument unit %s", ErrNotFound, id)
		}
		return nil, fmt.Errorf("store: get argument unit: %w", err)
	}
	return &unit, nil
}

// AdjustArgumentQuality applies a clamped delta to an existing unit atomically.
func (s *MySQLStore) AdjustArgumentQuality(ctx context.Context, id string, delta float64) error {
	if s == nil || s.db == nil {
		return ErrClosed
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("%w: argument unit id is required", ErrInvalidArgument)
	}
	if math.IsNaN(delta) || math.IsInf(delta, 0) {
		return fmt.Errorf("%w: quality delta must be finite", ErrInvalidArgument)
	}

	ctx, cancel := withTimeout(ctx, opTimeout)
	defer cancel()
	res, err := s.db.ExecContext(ctx, `
		UPDATE argument_unit
		SET quality_score = LEAST(1.000, GREATEST(0.000, quality_score + ?)), updated_at = ?
		WHERE id = ?`, delta, nowUTC(), id)
	if err != nil {
		return fmt.Errorf("store: adjust argument quality: %w", mapMySQLError(err))
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: adjust argument quality rows: %w", err)
	}
	if affected == 0 {
		// A zero delta can report 0 changed rows; only report not-found when absent.
		exists, err := s.unitExists(ctx, id)
		if err != nil {
			return err
		}
		if !exists {
			return fmt.Errorf("%w: argument unit %s", ErrNotFound, id)
		}
	}
	return nil
}

// LogLLMTrace appends token/latency metadata. Prompt text, keys and bodies are never
// accepted by this method by design.
func (s *MySQLStore) LogLLMTrace(ctx context.Context, trace *model.LLMTraceLog) error {
	if s == nil || s.db == nil {
		return ErrClosed
	}
	if trace == nil {
		return fmt.Errorf("%w: nil llm trace", ErrInvalidArgument)
	}
	rec := *trace
	if strings.TrimSpace(rec.ID) == "" {
		rec.ID = newID()
	}
	rec.CreatedAt = normalizeTimestamp(rec.CreatedAt)
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = nowUTC()
	}

	ctx, cancel := withTimeout(ctx, opTimeout)
	defer cancel()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO llm_trace_log
			(id, run_id, stage, model, prompt_tokens, completion_tokens, cached_tokens, cache_hit, ttft_ms, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		truncateRunes(rec.ID, 36),
		truncateRunes(rec.RunID, 36),
		truncateRunes(rec.Stage, 32),
		truncateRunes(rec.Model, 64),
		nonNegative(rec.PromptTokens),
		nonNegative(rec.CompletionTokens),
		nonNegative(rec.CachedTokens),
		boolToTinyInt(rec.CacheHit),
		rec.TTFTMS,
		rec.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("store: log llm trace: %w", mapMySQLError(err))
	}
	*trace = rec
	return nil
}

// Ping verifies the pool is usable (used by /healthz).
func (s *MySQLStore) Ping(ctx context.Context) error {
	if s == nil || s.db == nil {
		return ErrClosed
	}
	ctx, cancel := withTimeout(ctx, pingTimeout)
	defer cancel()
	if err := s.db.PingContext(ctx); err != nil {
		return fmt.Errorf("store: mysql ping: %w", err)
	}
	return nil
}

// Close releases the pool. It is safe to call more than once.
func (s *MySQLStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	err := s.db.Close()
	s.db = nil
	return err
}

// --- internal helpers -------------------------------------------------------------

// textRuneLimit bounds TEXT columns (~60 KiB UTF-8) so oversized evidence can never make
// a strict-mode insert fail.
const textRuneLimit = 20000

func (s *MySQLStore) runExists(ctx context.Context, id string) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, "SELECT 1 FROM debate_run WHERE id = ?", id).Scan(&one)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	default:
		return false, fmt.Errorf("store: check debate run exists: %w", err)
	}
}

func (s *MySQLStore) unitExists(ctx context.Context, id string) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, "SELECT 1 FROM argument_unit WHERE id = ?", id).Scan(&one)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	default:
		return false, fmt.Errorf("store: check argument unit exists: %w", err)
	}
}

// queryUnits runs a projection query and scans every row.
func (s *MySQLStore) queryUnits(ctx context.Context, query string, args ...any) ([]model.ArgumentUnit, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	units := make([]model.ArgumentUnit, 0, 8)
	for rows.Next() {
		unit, err := scanUnit(rows)
		if err != nil {
			return nil, err
		}
		units = append(units, unit)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if units == nil {
		units = []model.ArgumentUnit{}
	}
	return units, nil
}

// rowScanner is satisfied by both *sql.Row and *sql.Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanUnit(scanner rowScanner) (model.ArgumentUnit, error) {
	var (
		unit         model.ArgumentUnit
		quality      float64
		factVerified int64
		voteUp       int
		published    sql.NullTime
	)
	err := scanner.Scan(
		&unit.ID, &unit.SourceURL, &unit.SourceURLHash, &unit.SourceTitle, &unit.Quote,
		&unit.Approach, &unit.Analogy, &unit.Tags, &quality, &factVerified,
		&unit.EvidenceType, &unit.AuthorityLevel, &voteUp, &published,
		&unit.CreatedAt, &unit.UpdatedAt,
	)
	if err != nil {
		return model.ArgumentUnit{}, err
	}
	unit.QualityScore = clampQuality(quality)
	unit.FactVerified = factVerified != 0
	unit.VoteUpCount = voteUp
	if published.Valid {
		unit.SourcePublished = published.Time.UTC()
	}
	unit.CreatedAt = unit.CreatedAt.UTC()
	unit.UpdatedAt = unit.UpdatedAt.UTC()
	return unit, nil
}

// sanitizeUnit normalizes a unit for persistence: identifiers, hash, ranges, truncation.
func sanitizeUnit(unit *model.ArgumentUnit) model.ArgumentUnit {
	rec := *unit
	if strings.TrimSpace(rec.ID) == "" {
		rec.ID = newID()
	}
	rec.SourceURL = truncateRunes(strings.TrimSpace(rec.SourceURL), 1024)
	rec.SourceTitle = truncateRunes(strings.TrimSpace(rec.SourceTitle), 512)
	rec.Quote = truncateRunes(rec.Quote, textRuneLimit)
	rec.Approach = truncateRunes(rec.Approach, textRuneLimit)
	rec.Analogy = truncateRunes(rec.Analogy, textRuneLimit)
	rec.Tags = truncateRunes(rec.Tags, textRuneLimit)
	rec.EvidenceType = truncateRunes(strings.TrimSpace(rec.EvidenceType), 32)
	rec.AuthorityLevel = truncateRunes(strings.TrimSpace(rec.AuthorityLevel), 32)

	hash := strings.TrimSpace(rec.SourceURLHash)
	if !isLowerHex64(hash) {
		hash = hashSourceURL(rec.SourceURL, rec.Quote, rec.Approach)
	}
	rec.SourceURLHash = hash

	if rec.QualityScore == 0 {
		rec.QualityScore = defaultUnitQuality
	}
	rec.QualityScore = clampQuality(rec.QualityScore)
	if rec.VoteUpCount < 0 {
		rec.VoteUpCount = 0
	}
	rec.SourcePublished = normalizeTimestamp(rec.SourcePublished)
	rec.CreatedAt = normalizeTimestamp(rec.CreatedAt)
	rec.UpdatedAt = normalizeTimestamp(rec.UpdatedAt)
	return rec
}

func isLowerHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func nonNegative(n int) int {
	if n < 0 {
		return 0
	}
	return n
}

func boolToTinyInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// timeToSQL renders a time for a DATETIME column; the zero time becomes NULL.
func timeToSQL(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC()
}

func timePtrToSQL(t *time.Time) any {
	if t == nil || t.IsZero() {
		return nil
	}
	return t.UTC()
}

func normalizeTimePtr(t *time.Time) *time.Time {
	if t == nil || t.IsZero() {
		return nil
	}
	v := t.UTC()
	return &v
}

func normalizeRunStatus(status model.RunStatus) model.RunStatus {
	switch status {
	case model.StatusQueued, model.StatusRunning, model.StatusCompleted, model.StatusCancelled, model.StatusFailed:
		return status
	default:
		return model.StatusQueued
	}
}

// mapMySQLError maps duplicate-key and FK violations onto the store sentinels.
func mapMySQLError(err error) error {
	if err == nil {
		return nil
	}
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		switch me.Number {
		case 1062: // ER_DUP_ENTRY
			return fmt.Errorf("%w: %s", ErrExists, me.Message)
		case 1452: // ER_NO_REFERENCED_ROW_2
			return fmt.Errorf("%w: referenced session does not exist: %s", ErrNotFound, me.Message)
		}
	}
	return err
}

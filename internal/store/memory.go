package store

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"

	"fanzhesou/internal/model"
)

var _ model.Store = (*MemoryStore)(nil)

// MemoryStore is a zero-dependency, thread-safe model.Store used by the offline demo,
// by the deterministic fallback engine and by unit tests. Its semantics intentionally
// mirror MySQLStore (same upsert rule, same ordering, same sentinel errors) so switching
// backends never changes gateway behaviour.
type MemoryStore struct {
	mu       sync.RWMutex
	sessions map[string]model.DebateSession
	runs     map[string]model.DebateRun
	units    map[string]model.ArgumentUnit
	byHash   map[string]string // source_url_hash -> unit id
	traces   []model.LLMTraceLog
	maxTrace int
	closed   bool
}

// NewMemoryStore returns an empty, ready-to-use in-memory store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		sessions: make(map[string]model.DebateSession),
		runs:     make(map[string]model.DebateRun),
		units:    make(map[string]model.ArgumentUnit),
		byHash:   make(map[string]string),
		maxTrace: defaultMaxTraces,
	}
}

// CreateDebateSession stores a session. Duplicate ids return ErrExists.
func (m *MemoryStore) CreateDebateSession(ctx context.Context, session *model.DebateSession) error {
	if err := checkCtx(ctx); err != nil {
		return err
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

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if _, ok := m.sessions[rec.ID]; ok {
		return fmt.Errorf("%w: debate session %s", ErrExists, rec.ID)
	}
	m.sessions[rec.ID] = rec
	*session = rec
	return nil
}

// CreateDebateRun stores a run; like the MySQL FK, the parent session must exist.
func (m *MemoryStore) CreateDebateRun(ctx context.Context, run *model.DebateRun) error {
	if err := checkCtx(ctx); err != nil {
		return err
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

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if _, ok := m.sessions[rec.SessionID]; !ok {
		return fmt.Errorf("%w: debate session %s", ErrNotFound, rec.SessionID)
	}
	if _, ok := m.runs[rec.ID]; ok {
		return fmt.Errorf("%w: debate run %s", ErrExists, rec.ID)
	}
	m.runs[rec.ID] = cloneRun(rec)
	*run = cloneRun(rec)
	return nil
}

// UpdateDebateRun replaces the mutable fields of an existing run.
func (m *MemoryStore) UpdateDebateRun(ctx context.Context, run *model.DebateRun) error {
	if err := checkCtx(ctx); err != nil {
		return err
	}
	if run == nil {
		return fmt.Errorf("%w: nil debate run", ErrInvalidArgument)
	}
	if strings.TrimSpace(run.ID) == "" {
		return fmt.Errorf("%w: debate run id is required", ErrInvalidArgument)
	}
	rec := cloneRun(*run)
	rec.Status = normalizeRunStatus(rec.Status)
	rec.UpdatedAt = nowUTC()
	rec.CompletedAt = normalizeTimePtr(rec.CompletedAt)

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	current, ok := m.runs[rec.ID]
	if !ok {
		return fmt.Errorf("%w: debate run %s", ErrNotFound, rec.ID)
	}
	rec.CreatedAt = current.CreatedAt
	rec.SessionID = current.SessionID
	m.runs[rec.ID] = cloneRun(rec)
	*run = cloneRun(rec)
	return nil
}

// GetDebateRun returns a deep copy of a run.
func (m *MemoryStore) GetDebateRun(ctx context.Context, id string) (*model.DebateRun, error) {
	if err := checkCtx(ctx); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: debate run id is required", ErrInvalidArgument)
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed {
		return nil, ErrClosed
	}
	rec, ok := m.runs[id]
	if !ok {
		return nil, fmt.Errorf("%w: debate run %s", ErrNotFound, id)
	}
	out := cloneRun(rec)
	return &out, nil
}

// SaveArgumentUnit upserts by source_url_hash with the same "better score wins" rule as
// the SQL implementation.
func (m *MemoryStore) SaveArgumentUnit(ctx context.Context, unit *model.ArgumentUnit) error {
	if err := checkCtx(ctx); err != nil {
		return err
	}
	if unit == nil {
		return fmt.Errorf("%w: nil argument unit", ErrInvalidArgument)
	}
	rec := sanitizeUnit(unit)
	rec.UpdatedAt = nowUTC()
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = rec.UpdatedAt
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if existingID, ok := m.byHash[rec.SourceURLHash]; ok {
		existing, ok := m.units[existingID]
		if !ok {
			// Index drift is impossible under the lock; self-heal defensively.
			delete(m.byHash, rec.SourceURLHash)
		} else {
			existing = mergeUnit(existing, rec)
			m.units[existingID] = existing
			*unit = existing
			return nil
		}
	}
	if _, ok := m.units[rec.ID]; ok {
		return fmt.Errorf("%w: argument unit %s", ErrExists, rec.ID)
	}
	m.units[rec.ID] = rec
	m.byHash[rec.SourceURLHash] = rec.ID
	*unit = rec
	return nil
}

// mergeUnit applies the SQL ON DUPLICATE KEY UPDATE rules to two unit versions.
func mergeUnit(current, incoming model.ArgumentUnit) model.ArgumentUnit {
	merged := current
	richer := incoming.QualityScore > current.QualityScore
	if richer {
		merged.SourceURL = incoming.SourceURL
		merged.SourceTitle = incoming.SourceTitle
		merged.Quote = incoming.Quote
		merged.Approach = incoming.Approach
		merged.Analogy = incoming.Analogy
		merged.Tags = incoming.Tags
		merged.EvidenceType = incoming.EvidenceType
		merged.AuthorityLevel = incoming.AuthorityLevel
		merged.FactVerified = incoming.FactVerified
	}
	if incoming.VoteUpCount > merged.VoteUpCount {
		merged.VoteUpCount = incoming.VoteUpCount
	}
	if merged.SourcePublished.IsZero() && !incoming.SourcePublished.IsZero() {
		merged.SourcePublished = incoming.SourcePublished
	}
	if incoming.QualityScore > merged.QualityScore {
		merged.QualityScore = incoming.QualityScore
	}
	merged.UpdatedAt = incoming.UpdatedAt
	return merged
}

// SearchArgumentUnits performs a deterministic, case-insensitive substring search over
// quote/approach/analogy/tags, mirroring the SQL ordering.
func (m *MemoryStore) SearchArgumentUnits(ctx context.Context, terms []string, limit int) ([]model.ArgumentUnit, error) {
	if err := checkCtx(ctx); err != nil {
		return nil, err
	}
	clean := normalizeTerms(terms)
	limit = clampSearchLimit(limit)

	m.mu.RLock()
	if m.closed {
		m.mu.RUnlock()
		return nil, ErrClosed
	}
	units := make([]model.ArgumentUnit, 0, len(m.units))
	for id, unit := range m.units {
		if !unitMatchesTerms(&unit, clean) {
			continue
		}
		copyUnit := unit
		copyUnit.ID = id
		units = append(units, copyUnit)
	}
	m.mu.RUnlock()

	sortUnits(units)
	if len(units) > limit {
		units = units[:limit]
	}
	if units == nil {
		units = []model.ArgumentUnit{}
	}
	return units, nil
}

// GetArgumentUnit returns a copy of one unit by id.
func (m *MemoryStore) GetArgumentUnit(ctx context.Context, id string) (*model.ArgumentUnit, error) {
	if err := checkCtx(ctx); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: argument unit id is required", ErrInvalidArgument)
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed {
		return nil, ErrClosed
	}
	unit, ok := m.units[id]
	if !ok {
		return nil, fmt.Errorf("%w: argument unit %s", ErrNotFound, id)
	}
	return &unit, nil
}

// AdjustArgumentQuality adds delta to the score, clamped to [0,1].
func (m *MemoryStore) AdjustArgumentQuality(ctx context.Context, id string, delta float64) error {
	if err := checkCtx(ctx); err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("%w: argument unit id is required", ErrInvalidArgument)
	}
	if math.IsNaN(delta) || math.IsInf(delta, 0) {
		return fmt.Errorf("%w: quality delta must be finite", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	unit, ok := m.units[id]
	if !ok {
		return fmt.Errorf("%w: argument unit %s", ErrNotFound, id)
	}
	unit.QualityScore = clampQuality(unit.QualityScore + delta)
	unit.UpdatedAt = nowUTC()
	m.units[id] = unit
	return nil
}

// LogLLMTrace appends a trace entry, keeping the newest defaultMaxTraces entries.
func (m *MemoryStore) LogLLMTrace(ctx context.Context, trace *model.LLMTraceLog) error {
	if err := checkCtx(ctx); err != nil {
		return err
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

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	m.traces = append(m.traces, rec)
	if len(m.traces) > m.maxTrace {
		// Re-slice into a fresh backing array so old trace data can be collected.
		trimmed := make([]model.LLMTraceLog, m.maxTrace)
		copy(trimmed, m.traces[len(m.traces)-m.maxTrace:])
		m.traces = trimmed
	}
	*trace = rec
	return nil
}

// Ping always succeeds until the store is closed.
func (m *MemoryStore) Ping(ctx context.Context) error {
	if err := checkCtx(ctx); err != nil {
		return err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed {
		return ErrClosed
	}
	return nil
}

// Close marks the store closed and drops all data. Safe to call multiple times.
func (m *MemoryStore) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	m.sessions = nil
	m.runs = nil
	m.units = nil
	m.byHash = nil
	m.traces = nil
	return nil
}

// checkCtx rejects an already-cancelled context so in-memory calls respect cancellation
// just like the SQL calls do.
func checkCtx(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

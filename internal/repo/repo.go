// Package repo implements model.ProductStore for FanZheSou.
//
// Two implementations satisfy the contract:
//
//	New(ctx, dsn, schemaPath)   MySQL when reachable, in-memory fallback otherwise
//	NewMemoryStore()            zero-dependency store for tests and offline demos
//
// The constructor never panics: if MySQL is down or the schema cannot be applied it
// degrades to memory and reports the mode so /healthz can expose it. The MySQL
// implementation uses database/sql with the go-sql-driver only, no ORM. Feedback
// search uses the ngram FULLTEXT index created by migrations/schema.sql, so a
// same-topic post is visible to the next search immediately (no cache in between).
//
// No DSN, password or key is ever logged by this package.
package repo

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"fanzhesou/internal/model"
)

// Store modes returned by New.
const (
	ModeMySQL  = "mysql"
	ModeMemory = "memory"
)

// Sentinel errors. The HTTP layer translates them; callers use errors.Is.
var (
	ErrNotFound        = errors.New("repo: not found")
	ErrClosed          = errors.New("repo: closed")
	ErrInvalidArgument = errors.New("repo: invalid argument")
)

const (
	defaultListLimit = 20
	maxListLimit     = 100
	opTimeout        = 5 * time.Second
)

// FreeChargeStore is the optional idempotence surface used by internal/quota.
// Charged=true atomically flips free_charged 0->1 and reports whether this call won
// the race; Charged=false reverts a reservation that could not be honoured.
type FreeChargeStore interface {
	SetFreeCharged(ctx context.Context, decisionID string, charged bool) (bool, error)
}

// FreeChargeReader is the read side of the same flag. cmd/server uses it to decide
// whether a search retry still needs quota (it does not).
type FreeChargeReader interface {
	FreeCharged(ctx context.Context, decisionID string) (bool, error)
}

// MySQLStore is the database-backed ProductStore.
type MySQLStore struct {
	db     *sql.DB
	closed bool
}

// MemoryStore is the thread-safe ProductStore fallback.
type MemoryStore struct {
	mu          sync.Mutex
	decisions   map[string]model.Decision
	freeCharged map[string]bool
	feedback    []model.Feedback
	messages    map[string][]model.SimMessage
	closed      bool
}

// New builds the best available store. It returns the implementation and the mode
// ("mysql" or "memory"). An empty DSN, an unreachable server or a schema failure all
// degrade to memory instead of taking the API down.
func New(ctx context.Context, dsn, schemaPath string) (model.ProductStore, string) {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return NewMemoryStore(), ModeMemory
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return NewMemoryStore(), ModeMemory
	}
	db.SetMaxOpenConns(16)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(30 * time.Minute)
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return NewMemoryStore(), ModeMemory
	}
	if strings.TrimSpace(schemaPath) != "" {
		if err := ApplySchema(ctx, db, schemaPath); err != nil {
			_ = db.Close()
			return NewMemoryStore(), ModeMemory
		}
	}
	if err := ensureSuggestionsColumn(ctx, db); err != nil {
		_ = db.Close()
		return NewMemoryStore(), ModeMemory
	}
	if err := ensureBranchColumn(ctx, db); err != nil {
		_ = db.Close()
		return NewMemoryStore(), ModeMemory
	}
	if err := ensureBranchIndex(ctx, db); err != nil {
		_ = db.Close()
		return NewMemoryStore(), ModeMemory
	}
	return &MySQLStore{db: db}, ModeMySQL
}

// NewMySQL is the explicit constructor used by integration tests and cmd/server when
// a hard failure must be surfaced instead of a silent memory fallback.
func NewMySQL(ctx context.Context, dsn, schemaPath string) (*MySQLStore, error) {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(16)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(30 * time.Minute)
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if strings.TrimSpace(schemaPath) != "" {
		if err := ApplySchema(ctx, db, schemaPath); err != nil {
			_ = db.Close()
			return nil, err
		}
	}
	if err := ensureSuggestionsColumn(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := ensureBranchColumn(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := ensureBranchIndex(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &MySQLStore{db: db}, nil
}

// DB exposes the underlying handle for health checks.
func (s *MySQLStore) DB() *sql.DB { return s.db }

// DefaultListLimit clamps a caller-supplied page size.
func DefaultListLimit(limit int) int {
	if limit <= 0 {
		return defaultListLimit
	}
	if limit > maxListLimit {
		return maxListLimit
	}
	return limit
}

func opCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithTimeout(ctx, opTimeout)
}

func nowUTC() time.Time { return time.Now().UTC() }

func requireID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", ErrInvalidArgument
	}
	return id, nil
}

// defaultMessageBranch is the persisted branch for buy_or_not conversations and
// for every row that predates branch-isolated future-self chats.
const defaultMessageBranch = "default"

// normalizeMessageBranch keeps the stored value aligned with the API contract:
// the default branch is never stored as an empty string.
func normalizeMessageBranch(branch string) string {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return defaultMessageBranch
	}
	return branch
}

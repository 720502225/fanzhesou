// Package store implements fanzhesou persistence and caching.
//
// Four concrete implementations satisfy the contracts in internal/model:
//
//	NewMySQL(ctx, dsn)          *MySQLStore   model.Store (MySQL 8.0, no ORM)
//	NewMemoryStore()            *MemoryStore  model.Store (zero-dependency demo/tests)
//	NewRedis(ctx, addr, passwd) *RedisCache   model.Cache (go-redis/v9)
//	NewMemoryCache()            *MemoryCache  model.Cache (thread-safe fallback)
//
// Every query carries a context timeout; every method returns typed sentinel errors so
// the HTTP layer can distinguish "not found" from infrastructure failure. Neither the
// DSN nor any secret is ever logged here.
package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"fanzhesou/internal/model"
)

// Sentinel errors returned by the stores. Callers compare them with errors.Is.
var (
	// ErrNotFound means the requested record does not exist.
	ErrNotFound = errors.New("store: not found")
	// ErrExists means a record with the same primary key already exists.
	ErrExists = errors.New("store: already exists")
	// ErrClosed means the store/cache has been closed.
	ErrClosed = errors.New("store: closed")
	// ErrInvalidArgument means the caller passed an unusable argument.
	ErrInvalidArgument = errors.New("store: invalid argument")
)

const (
	defaultSearchLimit = 10
	maxSearchLimit     = 50
	maxSearchTerms     = 8
	maxTermRunes       = 64
	turnHistoryLimit   = 6
	turnTTL            = 30 * time.Minute
	quotaTTL           = 36 * time.Hour
	rateLimitWindow    = time.Minute
	defaultMaxTraces   = 2000

	opTimeout         = 5 * time.Second
	pingTimeout       = 2 * time.Second
	schemaStmtTimeout = 30 * time.Second
)

// nowUTC returns the canonical timestamp used for every persisted record. All writes and
// comparisons in this package are UTC so that MySQL DATETIME values round-trip cleanly.
func nowUTC() time.Time { return time.Now().UTC() }

// normalizeTimestamp converts t to UTC, leaving the zero value untouched (which means
// "NULL" in nullable columns).
func normalizeTimestamp(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return t.UTC()
}

func newID() string { return uuid.NewString() }

// hashSourceURL derives the 64-char dedupe key stored in argument_unit.source_url_hash.
// When a unit has no source URL (purely local argument) the hash is derived from its
// content so identical content still dedupes while distinct local units do not collide.
func hashSourceURL(sourceURL, quote, approach string) string {
	url := strings.TrimSpace(sourceURL)
	if url != "" {
		sum := sha256.Sum256([]byte(url))
		return hex.EncodeToString(sum[:])
	}
	h := sha256.New()
	h.Write([]byte("local\x00"))
	h.Write([]byte(strings.TrimSpace(quote)))
	h.Write([]byte{0})
	h.Write([]byte(strings.TrimSpace(approach)))
	return hex.EncodeToString(h.Sum(nil))
}

// clampQuality keeps quality_score inside the contract range [0,1].
func clampQuality(q float64) float64 {
	switch {
	case q != q: // NaN
		return 0
	case q < 0:
		return 0
	case q > 1:
		return 1
	default:
		return q
	}
}

// clampSearchLimit normalizes the LIMIT argument.
func clampSearchLimit(limit int) int {
	if limit <= 0 {
		return defaultSearchLimit
	}
	if limit > maxSearchLimit {
		return maxSearchLimit
	}
	return limit
}

// normalizeTerms trims, dedupes (case-insensitively) and bounds a search term list.
func normalizeTerms(terms []string) []string {
	out := make([]string, 0, len(terms))
	seen := make(map[string]struct{}, len(terms))
	for _, raw := range terms {
		term := strings.Join(strings.Fields(raw), " ")
		if term == "" {
			continue
		}
		if r := []rune(term); len(r) > maxTermRunes {
			term = string(r[:maxTermRunes])
		}
		key := strings.ToLower(term)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, term)
		if len(out) >= maxSearchTerms {
			break
		}
	}
	return out
}

// sortUnits orders units deterministically: quality DESC, updated_at DESC, id ASC.
func sortUnits(units []model.ArgumentUnit) {
	sort.SliceStable(units, func(i, j int) bool {
		if units[i].QualityScore != units[j].QualityScore {
			return units[i].QualityScore > units[j].QualityScore
		}
		if !units[i].UpdatedAt.Equal(units[j].UpdatedAt) {
			return units[i].UpdatedAt.After(units[j].UpdatedAt)
		}
		return units[i].ID < units[j].ID
	})
}

// withTimeout derives a bounded context for a single database round trip.
func withTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if d <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, d)
}

// cloneRun returns a deep copy of a run (CompletedAt is the only pointer field).
func cloneRun(r model.DebateRun) model.DebateRun {
	out := r
	if r.CompletedAt != nil {
		t := *r.CompletedAt
		out.CompletedAt = &t
	}
	return out
}

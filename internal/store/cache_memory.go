package store

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"fanzhesou/internal/model"
)

var _ model.Cache = (*MemoryCache)(nil)

// MemoryCache is the thread-safe, zero-dependency model.Cache used whenever Redis is
// unavailable. It implements the full contract (fingerprints, atomic daily quota, IP
// rate limiting, session turn window) with time-based expiry and no background
// goroutines: expired entries are dropped on access and by a periodic in-lock sweep.
type MemoryCache struct {
	mu     sync.Mutex
	now    func() time.Time
	values map[string]memValue
	quotas map[string]memCounter
	limits map[string]memCounter
	turns  map[string]memTurns
	ops    uint64
	closed bool
}

type memValue struct {
	data      []byte
	expiresAt time.Time
}

type memCounter struct {
	count     int
	expiresAt time.Time
}

type memTurns struct {
	items     []string
	expiresAt time.Time
}

// NewMemoryCache returns an empty, ready-to-use in-memory cache.
func NewMemoryCache() *MemoryCache {
	return &MemoryCache{
		now:    time.Now,
		values: make(map[string]memValue),
		quotas: make(map[string]memCounter),
		limits: make(map[string]memCounter),
		turns:  make(map[string]memTurns),
	}
}

// Get returns a deep copy of the cached value.
func (c *MemoryCache) Get(ctx context.Context, key string) ([]byte, bool, error) {
	if err := checkCtx(ctx); err != nil {
		return nil, false, err
	}
	k, err := namespacedKey(key)
	if err != nil {
		return nil, false, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ensureOpenLocked(); err != nil {
		return nil, false, err
	}
	c.ops++
	c.sweepLocked()
	now := c.now()

	entry, ok := c.values[k]
	if !ok {
		return nil, false, nil
	}
	if isExpired(now, entry.expiresAt) {
		delete(c.values, k)
		return nil, false, nil
	}
	return cloneBytes(entry.data), true, nil
}

// Set stores a deep copy of value with an optional TTL (<=0 means no expiry).
func (c *MemoryCache) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	if err := checkCtx(ctx); err != nil {
		return err
	}
	k, err := namespacedKey(key)
	if err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ensureOpenLocked(); err != nil {
		return err
	}
	c.ops++
	c.sweepLocked()

	entry := memValue{data: cloneBytes(value)}
	if ttl > 0 {
		entry.expiresAt = c.now().Add(ttl)
	}
	c.values[k] = entry
	return nil
}

// IncrQuota atomically increments the daily counter, refusing to exceed limit while still
// returning the current used count.
func (c *MemoryCache) IncrQuota(ctx context.Context, day, api string, limit int) (int, error) {
	if err := checkCtx(ctx); err != nil {
		return 0, err
	}
	if err := validateQuotaParts(day, api); err != nil {
		return 0, err
	}
	if limit < 0 {
		limit = 0
	}
	k := QuotaKey(day, api)

	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ensureOpenLocked(); err != nil {
		return 0, err
	}
	c.ops++
	c.sweepLocked()

	now := c.now()
	entry, ok := c.quotas[k]
	if ok && isExpired(now, entry.expiresAt) {
		ok = false
		delete(c.quotas, k)
	}
	if !ok {
		entry = memCounter{}
	}
	if limit > 0 && entry.count >= limit {
		entry.expiresAt = now.Add(quotaTTL)
		c.quotas[k] = entry
		return entry.count, nil
	}
	entry.count++
	entry.expiresAt = now.Add(quotaTTL)
	c.quotas[k] = entry
	return entry.count, nil
}

// GetQuota returns the current daily counter (0 when absent or expired).
func (c *MemoryCache) GetQuota(ctx context.Context, day, api string) (int, error) {
	if err := checkCtx(ctx); err != nil {
		return 0, err
	}
	if err := validateQuotaParts(day, api); err != nil {
		return 0, err
	}
	k := QuotaKey(day, api)

	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ensureOpenLocked(); err != nil {
		return 0, err
	}
	c.ops++
	c.sweepLocked()

	entry, ok := c.quotas[k]
	if !ok {
		return 0, nil
	}
	if isExpired(c.now(), entry.expiresAt) {
		delete(c.quotas, k)
		return 0, nil
	}
	return entry.count, nil
}

// AllowDaily atomically consumes one slot from a UTC-day counter and reports
// whether the request is within limit. It never increments past the limit.
func (c *MemoryCache) AllowDaily(ctx context.Context, day, api string, limit int) (bool, int, error) {
	if err := checkCtx(ctx); err != nil {
		return false, 0, err
	}
	if err := validateQuotaParts(day, api); err != nil {
		return false, 0, err
	}
	k := QuotaKey(day, api)

	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ensureOpenLocked(); err != nil {
		return false, 0, err
	}
	c.ops++
	c.sweepLocked()

	now := c.now()
	entry, ok := c.quotas[k]
	if ok && isExpired(now, entry.expiresAt) {
		ok = false
		delete(c.quotas, k)
	}
	if !ok {
		entry = memCounter{}
	}
	if limit > 0 && entry.count >= limit {
		entry.expiresAt = now.Add(quotaTTL)
		c.quotas[k] = entry
		return false, entry.count, nil
	}
	entry.count++
	entry.expiresAt = now.Add(quotaTTL)
	c.quotas[k] = entry
	return true, entry.count, nil
}

// AllowIP applies the same fixed-window per-IP limit as RedisCache.
func (c *MemoryCache) AllowIP(ctx context.Context, ip string, limit int, window time.Duration) (bool, int, error) {
	if err := checkCtx(ctx); err != nil {
		return false, 0, err
	}
	if window <= 0 {
		window = rateLimitWindow
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ensureOpenLocked(); err != nil {
		return false, 0, err
	}
	c.ops++
	c.sweepLocked()

	now := c.now()
	k := RateLimitKey(normalizeRateLimitIP(ip), rateLimitBucket(now, window))
	entry, ok := c.limits[k]
	if ok && isExpired(now, entry.expiresAt) {
		ok = false
		delete(c.limits, k)
	}
	if !ok {
		entry = memCounter{expiresAt: now.Add(window)}
	}
	entry.count++
	c.limits[k] = entry

	allowed := limit <= 0 || entry.count <= limit
	return allowed, entry.count, nil
}

// AppendTurn appends a turn, keeps only the newest turnHistoryLimit entries and refreshes
// the session TTL.
func (c *MemoryCache) AppendTurn(ctx context.Context, sessionID, text string, ttl time.Duration) error {
	if err := checkCtx(ctx); err != nil {
		return err
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return fmt.Errorf("%w: session id is required", ErrInvalidArgument)
	}
	if ttl <= 0 {
		ttl = turnTTL
	}
	if r := []rune(text); len(r) > maxTurnRunes {
		text = string(r[:maxTurnRunes])
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ensureOpenLocked(); err != nil {
		return err
	}
	c.ops++
	c.sweepLocked()

	k := SessionMemoryKey(sessionID)
	now := c.now()
	entry := c.turns[k]
	if isExpired(now, entry.expiresAt) {
		entry = memTurns{}
	}
	entry.items = append(entry.items, text)
	if len(entry.items) > turnHistoryLimit {
		// Copy into a fresh slice so the dropped turns become collectable.
		kept := make([]string, turnHistoryLimit)
		copy(kept, entry.items[len(entry.items)-turnHistoryLimit:])
		entry.items = kept
	}
	entry.expiresAt = now.Add(ttl)
	c.turns[k] = entry
	return nil
}

// GetTurns returns a copy of the newest turns in chronological order.
func (c *MemoryCache) GetTurns(ctx context.Context, sessionID string, limit int) ([]string, error) {
	if err := checkCtx(ctx); err != nil {
		return nil, err
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, fmt.Errorf("%w: session id is required", ErrInvalidArgument)
	}
	if limit <= 0 {
		limit = turnHistoryLimit
	}
	if limit > 50 {
		limit = 50
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ensureOpenLocked(); err != nil {
		return nil, err
	}
	c.ops++
	c.sweepLocked()

	k := SessionMemoryKey(sessionID)
	entry, ok := c.turns[k]
	if !ok || isExpired(c.now(), entry.expiresAt) {
		if ok {
			delete(c.turns, k)
		}
		return []string{}, nil
	}
	items := entry.items
	if len(items) > limit {
		items = items[len(items)-limit:]
	}
	out := make([]string, len(items))
	copy(out, items)
	return out, nil
}

// Ping succeeds until the cache is closed.
func (c *MemoryCache) Ping(ctx context.Context) error {
	if err := checkCtx(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ensureOpenLocked()
}

// Close marks the cache closed and drops all entries. Safe to call multiple times.
func (c *MemoryCache) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	c.values = nil
	c.quotas = nil
	c.limits = nil
	c.turns = nil
	return nil
}

func (c *MemoryCache) ensureOpenLocked() error {
	if c.closed {
		return ErrClosed
	}
	return nil
}

// sweepLocked removes expired entries every 64 operations so idle keys cannot accumulate.
// It runs under the cache lock and is O(number of keys); the demo keeps these maps small.
func (c *MemoryCache) sweepLocked() {
	if c.ops%64 != 0 {
		return
	}
	now := c.now()
	for k, v := range c.values {
		if isExpired(now, v.expiresAt) {
			delete(c.values, k)
		}
	}
	for k, v := range c.quotas {
		if isExpired(now, v.expiresAt) {
			delete(c.quotas, k)
		}
	}
	for k, v := range c.limits {
		if isExpired(now, v.expiresAt) {
			delete(c.limits, k)
		}
	}
	for k, v := range c.turns {
		if isExpired(now, v.expiresAt) {
			delete(c.turns, k)
		}
	}
}

// isExpired reports whether an expiry timestamp has passed. The zero time never expires.
func isExpired(now, expiresAt time.Time) bool {
	if expiresAt.IsZero() {
		return false
	}
	return !now.Before(expiresAt)
}

// cloneBytes returns an independent copy so callers can never mutate cached memory.
func cloneBytes(b []byte) []byte {
	if b == nil {
		return nil
	}
	out := make([]byte, len(b))
	copy(out, b)
	return out
}

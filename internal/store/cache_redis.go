package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"fanzhesou/internal/model"
)

var _ model.Cache = (*RedisCache)(nil)

const (
	redisDialTimeout  = 3 * time.Second
	redisIOTimeout    = 2 * time.Second
	redisPoolSize     = 8
	redisMinIdleConns = 1
	maxTurnRunes      = 4000
)

// Lua scripts. Each one is a single-key script, so it stays atomic on any Redis
// deployment (including cluster) and cannot be split across round trips.

// quotaScript enforces the local hard budget while always reporting the used count.
// Returns {used, incremented}.
var quotaScript = redis.NewScript(`
local used = tonumber(redis.call("GET", KEYS[1]) or "0")
local limit = tonumber(ARGV[1])
local ttl = tonumber(ARGV[2])
if limit > 0 and used >= limit then
  if ttl > 0 then redis.call("EXPIRE", KEYS[1], ttl) end
  return {used, 0}
end
local next = redis.call("INCR", KEYS[1])
if ttl > 0 then redis.call("EXPIRE", KEYS[1], ttl) end
if limit > 0 and next > limit then
  redis.call("DECR", KEYS[1])
  return {next - 1, 0}
end
return {next, 1}
`)

// rateLimitScript is a fixed-window counter: INCR, expire on first hit, self-heal TTL.
var rateLimitScript = redis.NewScript(`
local count = redis.call("INCR", KEYS[1])
if count == 1 then
  redis.call("PEXPIRE", KEYS[1], ARGV[1])
  return count
end
if redis.call("PTTL", KEYS[1]) < 0 then
  redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
return count
`)

// appendTurnScript appends one conversation turn, trims to the newest N and refreshes TTL.
var appendTurnScript = redis.NewScript(`
local count = redis.call("RPUSH", KEYS[1], ARGV[1])
local maxLen = tonumber(ARGV[2])
if maxLen > 0 and count > maxLen then
  redis.call("LTRIM", KEYS[1], -maxLen, -1)
end
local ttl = tonumber(ARGV[3])
if ttl > 0 then redis.call("EXPIRE", KEYS[1], ttl) end
return count
`)

// RedisCache is the go-redis/v9 model.Cache implementation. All keys are prefixed zp:.
type RedisCache struct {
	client *redis.Client
	closed atomic.Bool
}

// NewRedis connects to Redis and verifies the connection with a 3s ping. The password is
// a secret and is never logged or returned in errors.
func NewRedis(ctx context.Context, addr, password string) (*RedisCache, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil, fmt.Errorf("%w: redis address is empty", ErrInvalidArgument)
	}
	client := redis.NewClient(&redis.Options{
		Addr:         addr,
		Password:     password,
		DB:           0,
		DialTimeout:  redisDialTimeout,
		ReadTimeout:  redisIOTimeout,
		WriteTimeout: redisIOTimeout,
		PoolSize:     redisPoolSize,
		MinIdleConns: redisMinIdleConns,
		MaxRetries:   1,
	})

	pingCtx, cancel := withTimeout(ctx, redisDialTimeout)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("store: redis ping failed (is the redis container up?): %w", err)
	}
	return &RedisCache{client: client}, nil
}

// Get returns a copy of the cached value.
func (c *RedisCache) Get(ctx context.Context, key string) ([]byte, bool, error) {
	if err := c.ensureOpen(); err != nil {
		return nil, false, err
	}
	k, err := namespacedKey(key)
	if err != nil {
		return nil, false, err
	}
	ctx, cancel := withTimeout(ctx, opTimeout)
	defer cancel()

	raw, err := c.client.Get(ctx, k).Bytes()
	switch {
	case errors.Is(err, redis.Nil):
		return nil, false, nil
	case err != nil:
		return nil, false, fmt.Errorf("store: cache get: %w", err)
	}
	out := make([]byte, len(raw))
	copy(out, raw)
	return out, true, nil
}

// Set stores a value with an optional TTL (<=0 means no expiry).
func (c *RedisCache) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	if err := c.ensureOpen(); err != nil {
		return err
	}
	k, err := namespacedKey(key)
	if err != nil {
		return err
	}
	ctx, cancel := withTimeout(ctx, opTimeout)
	defer cancel()

	expiration := ttl
	if expiration < 0 {
		expiration = 0
	}
	if err := c.client.Set(ctx, k, value, expiration).Err(); err != nil {
		return fmt.Errorf("store: cache set: %w", err)
	}
	return nil
}

// IncrQuota atomically increments the daily counter and returns the used count. When the
// local limit is reached the counter is not incremented and the current used count is
// still returned (callers can show "35/35" instead of erroring).
func (c *RedisCache) IncrQuota(ctx context.Context, day, api string, limit int) (int, error) {
	if err := c.ensureOpen(); err != nil {
		return 0, err
	}
	if err := validateQuotaParts(day, api); err != nil {
		return 0, err
	}
	if limit < 0 {
		limit = 0
	}
	ctx, cancel := withTimeout(ctx, opTimeout)
	defer cancel()

	raw, err := quotaScript.Run(ctx, c.client, []string{QuotaKey(day, api)},
		limit, positiveSeconds(quotaTTL)).Result()
	if err != nil {
		return 0, fmt.Errorf("store: incr quota: %w", err)
	}
	values, err := scriptInts(raw)
	if err != nil {
		return 0, err
	}
	if len(values) < 1 {
		return 0, fmt.Errorf("store: incr quota: unexpected script reply %v", raw)
	}
	return int(values[0]), nil
}

// AllowDaily atomically consumes one slot from a UTC-day counter. quotaScript
// returns {used, incremented}; incremented=0 means the limit rejected the call.
func (c *RedisCache) AllowDaily(ctx context.Context, day, api string, limit int) (bool, int, error) {
	if err := c.ensureOpen(); err != nil {
		return false, 0, err
	}
	if err := validateQuotaParts(day, api); err != nil {
		return false, 0, err
	}
	if limit < 0 {
		limit = 0
	}
	ctx, cancel := withTimeout(ctx, opTimeout)
	defer cancel()

	raw, err := quotaScript.Run(ctx, c.client, []string{QuotaKey(day, api)},
		limit, positiveSeconds(quotaTTL)).Result()
	if err != nil {
		return false, 0, fmt.Errorf("store: allow daily: %w", err)
	}
	values, err := scriptInts(raw)
	if err != nil {
		return false, 0, err
	}
	if len(values) < 2 {
		return false, 0, fmt.Errorf("store: allow daily: unexpected script reply %v", raw)
	}
	return values[1] == 1, int(values[0]), nil
}

// GetQuota returns the current daily counter (0 when absent).
func (c *RedisCache) GetQuota(ctx context.Context, day, api string) (int, error) {
	if err := c.ensureOpen(); err != nil {
		return 0, err
	}
	if err := validateQuotaParts(day, api); err != nil {
		return 0, err
	}
	ctx, cancel := withTimeout(ctx, opTimeout)
	defer cancel()

	raw, err := c.client.Get(ctx, QuotaKey(day, api)).Result()
	switch {
	case errors.Is(err, redis.Nil):
		return 0, nil
	case err != nil:
		return 0, fmt.Errorf("store: get quota: %w", err)
	}
	used, convErr := strconv.Atoi(raw)
	if convErr != nil {
		// Corrupt counter: report 0 rather than breaking /api/v1/quota.
		return 0, nil
	}
	return used, nil
}

// AllowIP applies a fixed-window per-IP rate limit and returns (allowed, used, error).
func (c *RedisCache) AllowIP(ctx context.Context, ip string, limit int, window time.Duration) (bool, int, error) {
	if err := c.ensureOpen(); err != nil {
		return false, 0, err
	}
	if window <= 0 {
		window = rateLimitWindow
	}
	key := RateLimitKey(normalizeRateLimitIP(ip), rateLimitBucket(time.Now(), window))

	ctx, cancel := withTimeout(ctx, opTimeout)
	defer cancel()
	raw, err := rateLimitScript.Run(ctx, c.client, []string{key}, window.Milliseconds()).Result()
	if err != nil {
		return false, 0, fmt.Errorf("store: ip rate limit: %w", err)
	}
	used, err := scriptInt64(raw)
	if err != nil {
		return false, 0, err
	}
	allowed := limit <= 0 || used <= int64(limit)
	return allowed, int(used), nil
}

// AppendTurn appends a conversation turn, keeps only the newest turnHistoryLimit entries
// and refreshes the session TTL.
func (c *RedisCache) AppendTurn(ctx context.Context, sessionID, text string, ttl time.Duration) error {
	if err := c.ensureOpen(); err != nil {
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

	ctx, cancel := withTimeout(ctx, opTimeout)
	defer cancel()
	if err := appendTurnScript.Run(ctx, c.client, []string{SessionMemoryKey(sessionID)},
		text, turnHistoryLimit, positiveSeconds(ttl)).Err(); err != nil {
		return fmt.Errorf("store: append turn: %w", err)
	}
	return nil
}

// GetTurns returns the newest turns in chronological order (oldest first).
func (c *RedisCache) GetTurns(ctx context.Context, sessionID string, limit int) ([]string, error) {
	if err := c.ensureOpen(); err != nil {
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
	ctx, cancel := withTimeout(ctx, opTimeout)
	defer cancel()

	values, err := c.client.LRange(ctx, SessionMemoryKey(sessionID), int64(-limit), -1).Result()
	if err != nil {
		return nil, fmt.Errorf("store: get turns: %w", err)
	}
	if values == nil {
		values = []string{}
	}
	return values, nil
}

// Ping verifies the Redis connection (used by /healthz).
func (c *RedisCache) Ping(ctx context.Context) error {
	if err := c.ensureOpen(); err != nil {
		return err
	}
	ctx, cancel := withTimeout(ctx, pingTimeout)
	defer cancel()
	if err := c.client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("store: redis ping: %w", err)
	}
	return nil
}

// Close releases the Redis client. Safe to call multiple times.
func (c *RedisCache) Close() error {
	if c == nil {
		return nil
	}
	if c.closed.Swap(true) {
		return nil
	}
	if c.client == nil {
		return nil
	}
	return c.client.Close()
}

func (c *RedisCache) ensureOpen() error {
	if c == nil || c.closed.Load() || c.client == nil {
		return ErrClosed
	}
	return nil
}

// validateQuotaParts keeps day/api from breaking the zp:quota:<day>:<api> namespace.
func validateQuotaParts(day, api string) error {
	day = strings.TrimSpace(day)
	api = strings.TrimSpace(api)
	if day == "" || api == "" {
		return fmt.Errorf("%w: quota day and api are required", ErrInvalidArgument)
	}
	if strings.ContainsAny(day, ": \t\r\n\x00") || strings.ContainsAny(api, ": \t\r\n\x00") {
		return fmt.Errorf("%w: quota day/api contains invalid characters", ErrInvalidArgument)
	}
	return nil
}

// scriptInts normalizes a Lua table reply into int64 values.
func scriptInts(raw any) ([]int64, error) {
	items, ok := raw.([]any)
	if !ok {
		if n, ok := raw.(int64); ok {
			return []int64{n}, nil
		}
		return nil, fmt.Errorf("store: unexpected redis script reply %T", raw)
	}
	out := make([]int64, 0, len(items))
	for _, item := range items {
		n, err := toInt64(item)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// scriptInt64 normalizes a single Lua number reply.
func scriptInt64(raw any) (int64, error) {
	return toInt64(raw)
}

func toInt64(v any) (int64, error) {
	switch n := v.(type) {
	case int64:
		return n, nil
	case int:
		return int64(n), nil
	case string:
		parsed, err := strconv.ParseInt(n, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("store: invalid numeric redis reply %q: %w", n, err)
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("store: unexpected redis reply type %T", v)
	}
}

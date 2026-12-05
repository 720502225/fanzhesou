package store

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Cache key namespace from docs/api_contract.md §4. Every key written by RedisCache or
// MemoryCache lives under this prefix.
const cacheKeyPrefix = "zp:"

// Exported key builders for the retrieval layer. Passing a bare key to Get/Set also works:
// the caches add the "zp:" prefix when it is missing (and never double it).
func FingerprintKey(hash string) string { return cacheKeyPrefix + "fp:" + hash }
func ArsenalKey(hash string) string     { return cacheKeyPrefix + "ammo:" + hash }

// QuotaKey is the daily atomic counter key: zp:quota:<YYYY-MM-DD>:<api>.
func QuotaKey(day, api string) string { return cacheKeyPrefix + "quota:" + day + ":" + api }

// RateLimitKey is the fixed-window IP counter key: zp:rl:<ip>:<bucket>.
func RateLimitKey(ip string, bucket int64) string {
	return cacheKeyPrefix + "rl:" + ip + ":" + strconv.FormatInt(bucket, 10)
}

// SessionMemoryKey is the conversation window key: zp:mem:<session_id>.
func SessionMemoryKey(sessionID string) string { return cacheKeyPrefix + "mem:" + sessionID }

// namespacedKey validates and normalizes a caller-supplied cache key.
func namespacedKey(key string) (string, error) {
	k := strings.TrimSpace(key)
	if k == "" {
		return "", fmt.Errorf("%w: cache key is empty", ErrInvalidArgument)
	}
	if len(k) > 512 {
		return "", fmt.Errorf("%w: cache key is longer than 512 bytes", ErrInvalidArgument)
	}
	if strings.ContainsAny(k, "\r\n\x00") {
		return "", fmt.Errorf("%w: cache key contains control characters", ErrInvalidArgument)
	}
	if strings.HasPrefix(k, cacheKeyPrefix) {
		return k, nil
	}
	return cacheKeyPrefix + k, nil
}

// rateLimitBucket returns the fixed-window bucket index for t.
func rateLimitBucket(t time.Time, window time.Duration) int64 {
	if window <= 0 {
		window = rateLimitWindow
	}
	return t.UnixNano() / int64(window)
}

// normalizeRateLimitIP keeps keys bounded and avoids control characters.
func normalizeRateLimitIP(ip string) string {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return "unknown"
	}
	if r := []rune(ip); len(r) > 64 {
		ip = string(r[:64])
	}
	return strings.Map(func(r rune) rune {
		switch r {
		case ':', ' ', '\t', '\r', '\n', '/', '\\':
			return '_'
		default:
			return r
		}
	}, ip)
}

// positiveSeconds converts a TTL to whole seconds, never below 1.
func positiveSeconds(ttl time.Duration) int {
	seconds := int(ttl / time.Second)
	if seconds <= 0 {
		return 1
	}
	return seconds
}

package store

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// TestRedisCacheIntegration exercises the real Redis backend (compose container).
// Skipped unless ZP_TEST_REDIS_ADDR is set:
//
//	ZP_TEST_REDIS_ADDR=127.0.0.1:16379 go test ./internal/store -run TestRedisCacheIntegration -v
func TestRedisCacheIntegration(t *testing.T) {
	addr := strings.TrimSpace(os.Getenv("ZP_TEST_REDIS_ADDR"))
	if addr == "" {
		t.Skip("ZP_TEST_REDIS_ADDR not set; skipping live Redis test")
	}
	password := os.Getenv("ZP_TEST_REDIS_PASSWORD")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	cache, err := NewRedis(ctx, addr, password)
	if err != nil {
		t.Fatalf("NewRedis: %v", err)
	}
	defer func() { _ = cache.Close() }()

	raw := redis.NewClient(&redis.Options{Addr: addr, Password: password})
	defer func() { _ = raw.Close() }()
	cleanup := func(keys ...string) {
		if len(keys) == 0 {
			return
		}
		if err := raw.Del(context.Background(), keys...).Err(); err != nil {
			t.Logf("cleanup %v: %v", keys, err)
		}
	}

	if err := cache.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}

	// --- fingerprint cache -------------------------------------------------------
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	fpKey := FingerprintKey("integration-" + suffix)
	cleanup(fpKey)
	if !strings.HasPrefix(fpKey, "zp:fp:") {
		t.Fatalf("fingerprint key = %q, want zp:fp: prefix", fpKey)
	}
	if _, ok, err := cache.Get(ctx, fpKey); err != nil || ok {
		t.Fatalf("Get missing = ok:%v err:%v", ok, err)
	}
	payload := []byte(`{"route":"logic_debate"}`)
	if err := cache.Set(ctx, fpKey, payload, 2*time.Minute); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, ok, err := cache.Get(ctx, fpKey)
	if err != nil || !ok {
		t.Fatalf("Get = ok:%v err:%v", ok, err)
	}
	if string(got) != string(payload) {
		t.Fatalf("value = %q, want %q", got, payload)
	}
	if ttl := raw.TTL(ctx, fpKey).Val(); ttl <= 0 || ttl > 2*time.Minute {
		t.Fatalf("TTL = %v, want 0<ttl<=2m", ttl)
	}
	// Bare keys must be namespaced once.
	bareKey := "ammo:bare-" + suffix
	cleanup(ArsenalKey("bare-" + suffix))
	if err := cache.Set(ctx, bareKey, []byte("v"), time.Minute); err != nil {
		t.Fatalf("Set bare key: %v", err)
	}
	if n := raw.Exists(ctx, ArsenalKey("bare-"+suffix)).Val(); n != 1 {
		t.Fatalf("bare key not namespaced, exists=%d", n)
	}

	// --- daily quota (hard local limit, returned used count) ---------------------
	day := "test-" + suffix
	quotaKey := QuotaKey(day, "zhihu_search")
	cleanup(quotaKey)
	if _, err := cache.GetQuota(ctx, day, "zhihu_search"); err != nil {
		t.Fatalf("GetQuota empty: %v", err)
	}
	for want := 1; want <= 2; want++ {
		used, err := cache.IncrQuota(ctx, day, "zhihu_search", 2)
		if err != nil {
			t.Fatalf("IncrQuota: %v", err)
		}
		if used != want {
			t.Fatalf("used = %d, want %d", used, want)
		}
	}
	used, err := cache.IncrQuota(ctx, day, "zhihu_search", 2)
	if err != nil {
		t.Fatalf("IncrQuota at limit: %v", err)
	}
	if used != 2 {
		t.Fatalf("used at limit = %d, want 2", used)
	}
	if got := raw.Get(ctx, quotaKey).Val(); got != "2" {
		t.Fatalf("redis counter = %q, want 2", got)
	}
	if ttl := raw.TTL(ctx, quotaKey).Val(); ttl <= 0 || ttl > quotaTTL+time.Minute {
		t.Fatalf("quota TTL = %v, want 0<ttl<=36h", ttl)
	}

	// Atomic under concurrency: never exceeds the limit even with racing callers.
	concDay := "conc-" + suffix
	concKey := QuotaKey(concDay, "global_search")
	cleanup(concKey)
	var wg sync.WaitGroup
	var mu sync.Mutex
	maxSeen := 0
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := cache.IncrQuota(ctx, concDay, "global_search", 5)
			if err != nil {
				t.Errorf("IncrQuota: %v", err)
				return
			}
			mu.Lock()
			if n > maxSeen {
				maxSeen = n
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	if maxSeen != 5 {
		t.Fatalf("max used = %d, want 5", maxSeen)
	}
	if got := raw.Get(ctx, concKey).Val(); got != "5" {
		t.Fatalf("atomic counter = %q, want 5", got)
	}

	// --- per-IP fixed window ------------------------------------------------------
	ip := "10.255.255.7-" + suffix
	for want := 1; want <= 2; want++ {
		allowed, used, err := cache.AllowIP(ctx, ip, 2, time.Minute)
		if err != nil {
			t.Fatalf("AllowIP: %v", err)
		}
		if !allowed || used != want {
			t.Fatalf("AllowIP = allowed:%v used:%d, want true/%d", allowed, used, want)
		}
	}
	allowed, used, err := cache.AllowIP(ctx, ip, 2, time.Minute)
	if err != nil {
		t.Fatalf("AllowIP at limit: %v", err)
	}
	if allowed {
		t.Fatal("third request in the same window must be rejected")
	}
	if used != 3 {
		t.Fatalf("used = %d, want 3", used)
	}
	// Clean every bucket key for this IP.
	rlPrefix := cacheKeyPrefix + "rl:" + normalizeRateLimitIP(ip) + ":"
	cleanup(raw.Keys(ctx, rlPrefix+"*").Val()...)

	// --- session turn window ------------------------------------------------------
	sessionID := "integration-session-" + suffix
	turnKey := SessionMemoryKey(sessionID)
	cleanup(turnKey)
	for i := 1; i <= 8; i++ {
		if err := cache.AppendTurn(ctx, sessionID, fmt.Sprintf("turn-%d", i), time.Minute); err != nil {
			t.Fatalf("AppendTurn: %v", err)
		}
	}
	turns, err := cache.GetTurns(ctx, sessionID, 0)
	if err != nil {
		t.Fatalf("GetTurns: %v", err)
	}
	if len(turns) != turnHistoryLimit {
		t.Fatalf("turns = %d, want %d: %v", len(turns), turnHistoryLimit, turns)
	}
	if turns[0] != "turn-3" || turns[len(turns)-1] != "turn-8" {
		t.Fatalf("turn window = %v, want turn-3..turn-8", turns)
	}
	if n := raw.LLen(ctx, turnKey).Val(); n != turnHistoryLimit {
		t.Fatalf("redis list length = %d, want %d", n, turnHistoryLimit)
	}
	if ttl := raw.TTL(ctx, turnKey).Val(); ttl <= 0 || ttl > time.Minute {
		t.Fatalf("turn TTL = %v, want 0<ttl<=1m", ttl)
	}
	missing, err := cache.GetTurns(ctx, "missing-session-"+suffix, 0)
	if err != nil {
		t.Fatalf("GetTurns missing: %v", err)
	}
	if len(missing) != 0 {
		t.Fatalf("missing turns = %v", missing)
	}
}

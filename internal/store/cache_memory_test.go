package store

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// fakeClock is a manually advanced clock for deterministic expiry tests.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{t: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)}
}

func (f *fakeClock) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.t
}

func (f *fakeClock) advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.t = f.t.Add(d)
}

func newTestMemoryCache() (*MemoryCache, *fakeClock) {
	clock := newFakeClock()
	cache := NewMemoryCache()
	cache.now = clock.now
	return cache, clock
}

func TestMemoryCacheSetGetDeepCopy(t *testing.T) {
	cache, _ := newTestMemoryCache()
	ctx := context.Background()

	if _, ok, err := cache.Get(ctx, "fp:abc"); err != nil || ok {
		t.Fatalf("Get on empty cache = ok:%v err:%v", ok, err)
	}

	value := []byte(`{"cards":[]}`)
	if err := cache.Set(ctx, "fp:abc", value, 10*time.Minute); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, ok, err := cache.Get(ctx, "fp:abc")
	if err != nil || !ok {
		t.Fatalf("Get = ok:%v err:%v", ok, err)
	}
	if string(got) != string(value) {
		t.Fatalf("value = %q, want %q", got, value)
	}

	// Mutating the caller's buffer or the returned copy must not corrupt the cache.
	value[0] = 'X'
	got[1] = 'Y'
	again, ok, err := cache.Get(ctx, "fp:abc")
	if err != nil || !ok {
		t.Fatalf("second Get = ok:%v err:%v", ok, err)
	}
	if string(again) != `{"cards":[]}` {
		t.Fatalf("cache returned aliased bytes: %q", again)
	}

	// Caller-supplied bare keys are namespaced exactly once.
	cache.mu.Lock()
	_, bare := cache.values["fp:abc"]
	_, namespaced := cache.values["zp:fp:abc"]
	cache.mu.Unlock()
	if bare || !namespaced {
		t.Fatalf("key namespace wrong: bare=%v namespaced=%v", bare, namespaced)
	}
	if err := cache.Set(ctx, "zp:fp:xyz", []byte("v"), 0); err != nil {
		t.Fatalf("Set namespaced: %v", err)
	}
	cache.mu.Lock()
	_, doubled := cache.values["zp:zp:fp:xyz"]
	cache.mu.Unlock()
	if doubled {
		t.Fatal("cache must not double the zp: prefix")
	}
}

func TestMemoryCacheTTLExpiry(t *testing.T) {
	cache, clock := newTestMemoryCache()
	ctx := context.Background()

	if err := cache.Set(ctx, "k", []byte("v"), time.Minute); err != nil {
		t.Fatalf("Set: %v", err)
	}
	clock.advance(59 * time.Second)
	if _, ok, err := cache.Get(ctx, "k"); err != nil || !ok {
		t.Fatalf("value must still be cached before TTL: ok:%v err:%v", ok, err)
	}
	clock.advance(2 * time.Second)
	if _, ok, err := cache.Get(ctx, "k"); err != nil || ok {
		t.Fatalf("value must expire: ok:%v err:%v", ok, err)
	}
	cache.mu.Lock()
	_, present := cache.values["zp:k"]
	cache.mu.Unlock()
	if present {
		t.Fatal("expired entry must be dropped on access")
	}

	// TTL <= 0 means no expiry.
	if err := cache.Set(ctx, "forever", []byte("v"), 0); err != nil {
		t.Fatalf("Set: %v", err)
	}
	clock.advance(365 * 24 * time.Hour)
	if _, ok, _ := cache.Get(ctx, "forever"); !ok {
		t.Fatal("zero TTL must not expire")
	}
}

func TestMemoryCacheQuota(t *testing.T) {
	cache, clock := newTestMemoryCache()
	ctx := context.Background()
	const day = "2026-12-05"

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
		t.Fatalf("used at limit = %d, want 2 (must not overflow the hard cap)", used)
	}
	current, err := cache.GetQuota(ctx, day, "zhihu_search")
	if err != nil {
		t.Fatalf("GetQuota: %v", err)
	}
	if current != 2 {
		t.Fatalf("GetQuota = %d, want 2", current)
	}

	// A different API has an independent counter.
	other, err := cache.IncrQuota(ctx, day, "global_search", 35)
	if err != nil {
		t.Fatalf("IncrQuota other api: %v", err)
	}
	if other != 1 {
		t.Fatalf("other api counter = %d, want 1", other)
	}

	// TTL (36h) makes yesterday's counter disappear.
	clock.advance(37 * time.Hour)
	after, err := cache.GetQuota(ctx, day, "zhihu_search")
	if err != nil {
		t.Fatalf("GetQuota after TTL: %v", err)
	}
	if after != 0 {
		t.Fatalf("GetQuota after TTL = %d, want 0", after)
	}
}

func TestMemoryCacheQuotaConcurrent(t *testing.T) {
	cache, _ := newTestMemoryCache()
	ctx := context.Background()
	const limit = 5
	const workers = 40

	var wg sync.WaitGroup
	var mu sync.Mutex
	maxSeen := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			used, err := cache.IncrQuota(ctx, "2026-12-05", "zhihu_search", limit)
			if err != nil {
				t.Errorf("IncrQuota: %v", err)
				return
			}
			mu.Lock()
			if used > maxSeen {
				maxSeen = used
			}
			mu.Unlock()
		}()
	}
	wg.Wait()

	if maxSeen != limit {
		t.Fatalf("max used = %d, want %d", maxSeen, limit)
	}
	final, err := cache.GetQuota(ctx, "2026-12-05", "zhihu_search")
	if err != nil {
		t.Fatalf("GetQuota: %v", err)
	}
	if final != limit {
		t.Fatalf("final used = %d, want %d", final, limit)
	}
}

func TestMemoryCacheQuotaValidation(t *testing.T) {
	cache, _ := newTestMemoryCache()
	ctx := context.Background()
	if _, err := cache.IncrQuota(ctx, "", "zhihu_search", 1); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("empty day error = %v", err)
	}
	if _, err := cache.IncrQuota(ctx, "2026-12-05", "bad:api", 1); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("colon api error = %v", err)
	}
}

func TestMemoryCacheAllowIP(t *testing.T) {
	cache, clock := newTestMemoryCache()
	ctx := context.Background()

	for want := 1; want <= 2; want++ {
		allowed, used, err := cache.AllowIP(ctx, "127.0.0.1", 2, time.Minute)
		if err != nil {
			t.Fatalf("AllowIP: %v", err)
		}
		if !allowed || used != want {
			t.Fatalf("AllowIP = allowed:%v used:%d, want true/%d", allowed, used, want)
		}
	}
	allowed, used, err := cache.AllowIP(ctx, "127.0.0.1", 2, time.Minute)
	if err != nil {
		t.Fatalf("AllowIP at limit: %v", err)
	}
	if allowed {
		t.Fatal("third request in the same window must be rejected")
	}
	if used != 3 {
		t.Fatalf("used = %d, want 3", used)
	}

	// Different IPs are independent.
	allowed, _, err = cache.AllowIP(ctx, "10.0.0.1", 2, time.Minute)
	if err != nil {
		t.Fatalf("AllowIP: %v", err)
	}
	if !allowed {
		t.Fatal("a different IP must have its own window")
	}

	// Next window resets the counter.
	clock.advance(61 * time.Second)
	allowed, used, err = cache.AllowIP(ctx, "127.0.0.1", 2, time.Minute)
	if err != nil {
		t.Fatalf("AllowIP next window: %v", err)
	}
	if !allowed || used != 1 {
		t.Fatalf("new window = allowed:%v used:%d, want true/1", allowed, used)
	}

	// limit <= 0 means unlimited but still counted.
	allowed, used, err = cache.AllowIP(ctx, "unlimited-host", 0, time.Minute)
	if err != nil {
		t.Fatalf("AllowIP unlimited: %v", err)
	}
	if !allowed || used != 1 {
		t.Fatalf("unlimited = allowed:%v used:%d", allowed, used)
	}
}

func TestMemoryCacheTurns(t *testing.T) {
	cache, clock := newTestMemoryCache()
	ctx := context.Background()
	const session = "sess-1"

	for i := 1; i <= 8; i++ {
		if err := cache.AppendTurn(ctx, session, "turn-"+itoa(i), 0); err != nil {
			t.Fatalf("AppendTurn: %v", err)
		}
	}
	turns, err := cache.GetTurns(ctx, session, 0)
	if err != nil {
		t.Fatalf("GetTurns: %v", err)
	}
	if len(turns) != turnHistoryLimit {
		t.Fatalf("turns = %d, want %d", len(turns), turnHistoryLimit)
	}
	if turns[0] != "turn-3" || turns[len(turns)-1] != "turn-8" {
		t.Fatalf("turn window = %v, want turn-3..turn-8", turns)
	}

	lastThree, err := cache.GetTurns(ctx, session, 3)
	if err != nil {
		t.Fatalf("GetTurns limit: %v", err)
	}
	if len(lastThree) != 3 || lastThree[0] != "turn-6" || lastThree[2] != "turn-8" {
		t.Fatalf("last three = %v", lastThree)
	}

	// Mutating the returned slice must not affect the cache.
	lastThree[0] = "mutated"
	again, _ := cache.GetTurns(ctx, session, 3)
	if again[0] != "turn-6" {
		t.Fatalf("turns are aliased: %v", again)
	}

	// Missing session returns an empty slice, never nil.
	missing, err := cache.GetTurns(ctx, "nope", 0)
	if err != nil {
		t.Fatalf("GetTurns missing: %v", err)
	}
	if missing == nil || len(missing) != 0 {
		t.Fatalf("missing turns = %#v, want empty slice", missing)
	}

	clock.advance(turnTTL + time.Minute)
	expired, err := cache.GetTurns(ctx, session, 0)
	if err != nil {
		t.Fatalf("GetTurns expired: %v", err)
	}
	if len(expired) != 0 {
		t.Fatalf("turns must expire after TTL: %v", expired)
	}
}

func TestMemoryCacheKeyBuilders(t *testing.T) {
	cases := map[string]string{
		FingerprintKey("abc"):                  "zp:fp:abc",
		ArsenalKey("abc"):                      "zp:ammo:abc",
		QuotaKey("2026-12-05", "zhihu_search"): "zp:quota:2026-12-05:zhihu_search",
		RateLimitKey("127.0.0.1", 123):         "zp:rl:127.0.0.1:123",
		SessionMemoryKey("sess-1"):             "zp:mem:sess-1",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("key = %q, want %q", got, want)
		}
	}
	if !hasKeyPrefix("anything") {
		t.Fatal("all cache keys must be namespaced")
	}
}

func hasKeyPrefix(key string) bool {
	k, err := namespacedKey(key)
	return err == nil && len(k) > len(cacheKeyPrefix) && k[:len(cacheKeyPrefix)] == cacheKeyPrefix
}

func TestMemoryCacheRejectsBadKeys(t *testing.T) {
	cache, _ := newTestMemoryCache()
	ctx := context.Background()
	if _, _, err := cache.Get(ctx, ""); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("Get empty key error = %v", err)
	}
	if err := cache.Set(ctx, "bad\nkey", []byte("v"), 0); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("Set control-char key error = %v", err)
	}
	if err := cache.AppendTurn(ctx, "", "x", 0); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("AppendTurn empty session error = %v", err)
	}
}

func TestMemoryCacheClosedAndCancelled(t *testing.T) {
	cache, _ := newTestMemoryCache()
	ctx := context.Background()
	if err := cache.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	if err := cache.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := cache.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if err := cache.Ping(ctx); !errors.Is(err, ErrClosed) {
		t.Fatalf("Ping after close = %v, want ErrClosed", err)
	}
	if _, _, err := cache.Get(ctx, "k"); !errors.Is(err, ErrClosed) {
		t.Fatalf("Get after close = %v, want ErrClosed", err)
	}

	fresh, _ := newTestMemoryCache()
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := fresh.Ping(cancelled); err == nil {
		t.Fatal("Ping must respect a cancelled context")
	}
}

func TestMemoryCacheConcurrentMixedOps(t *testing.T) {
	cache, _ := newTestMemoryCache()
	ctx := context.Background()
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			key := "fp:" + itoa(worker)
			for i := 0; i < 50; i++ {
				if err := cache.Set(ctx, key, []byte("value"), time.Minute); err != nil {
					t.Errorf("Set: %v", err)
					return
				}
				if _, _, err := cache.Get(ctx, key); err != nil {
					t.Errorf("Get: %v", err)
					return
				}
				if _, err := cache.IncrQuota(ctx, "2026-12-05", "zhihu_search", 35); err != nil {
					t.Errorf("IncrQuota: %v", err)
					return
				}
				if _, _, err := cache.AllowIP(ctx, "127.0.0.1", 60, time.Minute); err != nil {
					t.Errorf("AllowIP: %v", err)
					return
				}
				if err := cache.AppendTurn(ctx, "shared-session", "turn", time.Minute); err != nil {
					t.Errorf("AppendTurn: %v", err)
					return
				}
			}
		}(w)
	}
	wg.Wait()

	used, err := cache.GetQuota(ctx, "2026-12-05", "zhihu_search")
	if err != nil {
		t.Fatalf("GetQuota: %v", err)
	}
	if used != 35 {
		t.Fatalf("quota used = %d, want capped 35", used)
	}
	turns, err := cache.GetTurns(ctx, "shared-session", 0)
	if err != nil {
		t.Fatalf("GetTurns: %v", err)
	}
	if len(turns) != turnHistoryLimit {
		t.Fatalf("turns = %d, want %d", len(turns), turnHistoryLimit)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

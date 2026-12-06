// Package quota implements FanZheSou's free-decision ledger.
//
// Rules (docs/api_contract.md §Quota):
//   - an anonymous user gets FreeLimit (2) charged decisions;
//   - a decision is charged at most once, at the first successful search; the
//     decisions.free_charged flag is flipped atomically by internal/repo so retries
//     and concurrent tabs cannot double-charge;
//   - BYOK requests never touch the ledger;
//   - a global daily cap (200) protects the whole product;
//   - viewing archives and posting feedback never cost quota.
//
// Counters live in model.Cache (Redis in production, memory in tests) and are
// incremented through the atomic IncrQuota primitive only. Nothing here logs user keys
// or keys material.
package quota

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"fanzhesou/internal/model"
)

// Mode labels returned to the browser.
const (
	ModeFree = "free"
	ModeByok = "byok"
)

// Charge errors. Both map to the contract's exact 402 body.
var (
	ErrExceeded  = errors.New("quota: free decisions exhausted")
	ErrGlobalCap = errors.New("quota: daily global free cap reached")
)

const dayLayout = "2006-01-02"

// freeChargeStore mirrors repo.FreeChargeStore without importing internal/repo
// (structural typing keeps the packages independent).
type freeChargeStore interface {
	SetFreeCharged(ctx context.Context, decisionID string, charged bool) (bool, error)
}

type freeChargeReader interface {
	FreeCharged(ctx context.Context, decisionID string) (bool, error)
}

// Options configures a Manager.
type Options struct {
	Cache     model.Cache
	Store     model.ProductStore
	FreeLimit int
	GlobalCap int
	// Now is injectable for deterministic day buckets in tests.
	Now func() time.Time
}

// Manager is the quota facade used by the HTTP layer.
type Manager struct {
	cache     model.Cache
	store     model.ProductStore
	freeLimit int
	globalCap int
	now       func() time.Time
	mu        sync.Mutex // serializes the charge sequence inside this process
	dailyMu   sync.Mutex // serializes the fallback daily-allow sequence
}

// dailyLimiter is optionally implemented by store caches so one UTC-day counter
// can be consumed atomically without changing the shared model.Cache interface.
type dailyLimiter interface {
	AllowDaily(ctx context.Context, day, api string, limit int) (bool, int, error)
}

// New builds a Manager. Invalid limits fall back to the product defaults.
func New(opts Options) *Manager {
	m := &Manager{
		cache:     opts.Cache,
		store:     opts.Store,
		freeLimit: opts.FreeLimit,
		globalCap: opts.GlobalCap,
		now:       opts.Now,
	}
	if m.freeLimit <= 0 {
		m.freeLimit = 2
	}
	if m.globalCap <= 0 {
		m.globalCap = 200
	}
	if m.now == nil {
		m.now = time.Now
	}
	return m
}

// Limit returns the per-user free decision limit.
func (m *Manager) Limit() int { return m.freeLimit }

// Status returns the current quota state for a free user.
func (m *Manager) Status(ctx context.Context, userKey string) (model.QuotaState, error) {
	state := model.QuotaState{Mode: ModeFree, Limit: m.freeLimit}
	if m.cache == nil {
		state.Remaining = m.freeLimit
		state.DailyGlobalRemaining = m.globalCap
		return state, nil
	}
	day := m.day()
	used, err := m.cache.GetQuota(ctx, day, userAPI(userKey))
	if err != nil {
		return state, fmt.Errorf("quota: read free counter: %w", err)
	}
	globalUsed, err := m.cache.GetQuota(ctx, day, globalAPI)
	if err != nil {
		return state, fmt.Errorf("quota: read global counter: %w", err)
	}
	state.Remaining = clampRemaining(m.freeLimit, used)
	state.DailyGlobalRemaining = clampRemaining(m.globalCap, globalUsed)
	return state, nil
}

// StatusFor renders the state for either mode. BYOK does not consume the free
// decision counters, but it is bounded separately by the per-identity and
// per-IP UTC-day abuse limits enforced before search starts.
func (m *Manager) StatusFor(ctx context.Context, userKey string, byok bool) (model.QuotaState, error) {
	state, err := m.Status(ctx, userKey)
	if err != nil {
		return state, err
	}
	if byok {
		state.Mode = ModeByok
	}
	return state, nil
}

// Available reports whether a free search may start. It is used to emit the 402
// before any SSE header is written.
func (m *Manager) Available(ctx context.Context, userKey string) (bool, model.QuotaState, error) {
	state, err := m.Status(ctx, userKey)
	if err != nil {
		return false, state, err
	}
	ok := state.Remaining > 0 && state.DailyGlobalRemaining > 0
	return ok, state, nil
}

// Charge reserves one free decision. It is a no-op when this decision was already
// charged, which makes search retries safe. The caller must not call it for BYOK.
func (m *Manager) Charge(ctx context.Context, userKey, decisionID string) (model.QuotaState, error) {
	decisionID = strings.TrimSpace(decisionID)
	if decisionID == "" {
		return model.QuotaState{}, fmt.Errorf("quota: decision id is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	state, err := m.Status(ctx, userKey)
	if err != nil {
		return state, err
	}
	// A decision already charged by an earlier attempt is always retryable, even
	// when the user's remaining count has since dropped to zero.
	if reader, ok := m.store.(freeChargeReader); ok {
		if charged, readErr := reader.FreeCharged(ctx, decisionID); readErr == nil && charged {
			return m.Status(ctx, userKey)
		}
	}
	if state.Remaining <= 0 {
		return state, ErrExceeded
	}
	if state.DailyGlobalRemaining <= 0 {
		return state, ErrGlobalCap
	}

	if fs, ok := m.store.(freeChargeStore); ok {
		newly, err := fs.SetFreeCharged(ctx, decisionID, true)
		if err != nil {
			return state, fmt.Errorf("quota: mark decision charged: %w", err)
		}
		if !newly {
			// Already charged by an earlier attempt: idempotent success.
			return m.Status(ctx, userKey)
		}
		succeeded := false
		defer func() {
			// Any failure after the mark rolls the flag back so a later retry may
			// charge again instead of accepting a free ride.
			if !succeeded {
				_, _ = fs.SetFreeCharged(ctx, decisionID, false)
			}
		}()
		if err := m.increment(ctx, userKey, state); err != nil {
			return state, err
		}
		succeeded = true
		return m.Status(ctx, userKey)
	}

	if err := m.increment(ctx, userKey, state); err != nil {
		return state, err
	}
	return m.Status(ctx, userKey)
}

// increment consumes one slot in the global daily bucket and one in the user bucket.
func (m *Manager) increment(ctx context.Context, userKey string, state model.QuotaState) error {
	if m.cache == nil {
		return nil
	}
	day := m.day()
	globalBefore, err := m.cache.GetQuota(ctx, day, globalAPI)
	if err != nil {
		return fmt.Errorf("quota: read global counter: %w", err)
	}
	if globalBefore >= m.globalCap {
		return ErrGlobalCap
	}
	globalAfter, err := m.cache.IncrQuota(ctx, day, globalAPI, m.globalCap)
	if err != nil {
		return fmt.Errorf("quota: increment global counter: %w", err)
	}
	if globalAfter <= globalBefore {
		return ErrGlobalCap
	}

	userBefore := m.freeLimit - state.Remaining
	usedAfter, err := m.cache.IncrQuota(ctx, day, userAPI(userKey), m.freeLimit)
	if err != nil {
		return fmt.Errorf("quota: increment free counter: %w", err)
	}
	if usedAfter <= userBefore {
		return ErrExceeded
	}
	return nil
}

// AlreadyCharged reports whether this decision already consumed a free slot.
// Used to let a search retry through the 402 pre-check.
func (m *Manager) AlreadyCharged(ctx context.Context, decisionID string) (bool, error) {
	reader, ok := m.store.(freeChargeReader)
	if !ok || strings.TrimSpace(decisionID) == "" {
		return false, nil
	}
	charged, err := reader.FreeCharged(ctx, decisionID)
	if err != nil {
		// A decision that does not exist cannot be pre-charged; the caller
		// already loaded it, so treat a lookup failure as "not charged".
		return false, nil
	}
	return charged, nil
}

// Daily abuse-limit scopes used by the HTTP layer. The identity/IP subjects are
// hashed before they become cache keys, so raw cookies/IPs never enter Redis.
const (
	scopeByokUser  = "byok_user"
	scopeByokIP    = "byok_ip"
	scopeClarifyIP = "clarify_ip"
	codeByokUser   = "byok_daily_limit"
	codeByokIP     = "byok_ip_limit"
	codeClarifyIP  = "clarify_daily_limit"
	dailyAPIPrefix = "daily_"
)

// AllowDaily consumes one slot in one UTC-day counter. It returns (allowed, used,
// error); used is the count after a successful increment or the current count
// when the limit rejected the request. A nil cache is a no-op demo mode.
func (m *Manager) AllowDaily(ctx context.Context, scope, subject string, limit int) (bool, int, error) {
	if limit <= 0 || m.cache == nil {
		return true, 0, nil
	}
	day := m.day()
	api := dailyAPI(scope, subject)
	if limiter, ok := m.cache.(dailyLimiter); ok {
		return limiter.AllowDaily(ctx, day, api, limit)
	}
	// Fallback for test doubles or third-party caches: serialize check-then-incr
	// inside this process. Production MemoryCache/RedisCache take the atomic path.
	m.dailyMu.Lock()
	defer m.dailyMu.Unlock()
	before, err := m.cache.GetQuota(ctx, day, api)
	if err != nil {
		return false, 0, fmt.Errorf("quota: read daily counter: %w", err)
	}
	if before >= limit {
		return false, before, nil
	}
	after, err := m.cache.IncrQuota(ctx, day, api, limit)
	if err != nil {
		return false, before, fmt.Errorf("quota: increment daily counter: %w", err)
	}
	if after <= before {
		return false, after, nil
	}
	return true, after, nil
}

// AllowByokSearch enforces the v0.6.1 BYOK abuse caps before any external call:
// per identity (25) then per client IP (50), both per UTC day. It returns one of
// the stable codes above so the handler can emit the exact 429 body.
func (m *Manager) AllowByokSearch(ctx context.Context, userKey, ip string, identityLimit, ipLimit int) (bool, string, int, int, error) {
	ok, used, err := m.AllowDaily(ctx, scopeByokUser, userKey, identityLimit)
	if err != nil {
		return false, "", used, identityLimit, err
	}
	if !ok {
		return false, codeByokUser, used, identityLimit, nil
	}
	ok, used, err = m.AllowDaily(ctx, scopeByokIP, normalizedIP(ip), ipLimit)
	if err != nil {
		return false, "", used, ipLimit, err
	}
	if !ok {
		return false, codeByokIP, used, ipLimit, nil
	}
	return true, "", 0, 0, nil
}

// AllowClarifyIP enforces the per-IP UTC-day clarify cap. It applies to BYOK and
// service-key clarify alike: both can spend the server's upstream budget.
func (m *Manager) AllowClarifyIP(ctx context.Context, ip string, limit int) (bool, int, error) {
	return m.AllowDaily(ctx, scopeClarifyIP, normalizedIP(ip), limit)
}

func dailyAPI(scope, subject string) string {
	sum := sha256.Sum256([]byte("fzs-daily\x00" + strings.TrimSpace(scope) + "\x00" + strings.TrimSpace(subject)))
	return dailyAPIPrefix + strings.TrimSpace(scope) + "_" + hex.EncodeToString(sum[:8])
}

func normalizedIP(ip string) string {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return "unknown"
	}
	return ip
}

// GlobalRemaining returns today's remaining global free slots.
func (m *Manager) GlobalRemaining(ctx context.Context) (int, error) {
	if m.cache == nil {
		return m.globalCap, nil
	}
	used, err := m.cache.GetQuota(ctx, m.day(), globalAPI)
	if err != nil {
		return 0, fmt.Errorf("quota: read global counter: %w", err)
	}
	return clampRemaining(m.globalCap, used), nil
}

// Day returns the current quota day bucket (UTC) for logs/tests.
func (m *Manager) Day() string { return m.day() }

func (m *Manager) day() string { return m.now().UTC().Format(dayLayout) }

const globalAPI = "free_global"

// userAPI derives an opaque counter name. Raw user keys (which can contain "anon:"
// or "zhihu:") never enter a Redis key.
func userAPI(userKey string) string {
	sum := sha256.Sum256([]byte("fzs\x00" + strings.TrimSpace(userKey)))
	return "free_user_" + hex.EncodeToString(sum[:8])
}

func clampRemaining(limit, used int) int {
	if used < 0 {
		used = 0
	}
	if used >= limit {
		return 0
	}
	return limit - used
}

// ParseLimit is a small helper for tests that build limit strings.
func ParseLimit(raw string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n <= 0 {
		return def
	}
	return n
}

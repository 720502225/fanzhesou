// Package zhihu is a small, dependency-light client for Zhihu's official
// developer open-platform HTTP APIs: zhihu_search, global_search and quota.
//
// Hard rules encoded here (see docs/api_contract.md):
//   - official developer HTTP APIs only, never HTML scraping;
//   - Authorization: Bearer <access secret>, second-level X-Request-Timestamp,
//     Content-Type: application/json;
//   - every data API dispatch is preceded by a local quota reservation so the
//     hard local budget cannot be exceeded even under concurrency;
//   - the transport always has Proxy == nil: ambient HTTP(S)_PROXY settings
//     must never hijack developer.zhihu.com calls;
//   - 5s per-request timeout, no retry on 30001/30002, at most one retry on
//     transient network/5xx failures, and every dispatched call is counted.
package zhihu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fanzhesou/internal/model"
)

const (
	// DefaultBaseURL is the official developer platform origin.
	DefaultBaseURL = "https://developer.zhihu.com"
	// DefaultLocalLimit is the product-wide hard call budget (ZHIHU_MAX_CALLS).
	DefaultLocalLimit = 35
	// DefaultTimeout is the per-request deadline.
	DefaultTimeout = 5 * time.Second

	// APIIDZhihuSearch / APIIDGlobalSearch match the quota API identifiers.
	APIIDZhihuSearch  = "zhihu_search"
	APIIDGlobalSearch = "global_search"

	pathZhihuSearch  = "/api/v1/content/zhihu_search"
	pathGlobalSearch = "/api/v1/content/global_search"
	pathQuota        = "/api/v1/quota"

	dayLayout            = "2006-01-02"
	defaultCount         = 10
	maxZhihuSearchCount  = 10
	maxGlobalSearchCount = 20
	maxResponseBytes     = 4 << 20
	maxAPIMessageRunes   = 200
	maxQueryRunes        = 512
)

// retryDelay is the single retry backoff. It is a variable so tests can shrink it.
var retryDelay = 120 * time.Millisecond

// dataAPIs are the billed endpoints. The quota endpoint is free and is not
// counted against the business budget or Calls().
var dataAPIs = []string{APIIDZhihuSearch, APIIDGlobalSearch}

// quotaLocks serializes the budget check-then-increment per shared cache, not
// per Client. Two Client values (or more) backed by the same model.Cache share
// one lock, which closes the audit finding F-07 cap bypass: without it, both
// clients can read used=limit-1 and the second increment refusal is
// indistinguishable from a successful increment on old cache implementations.
// Keys are cache identities (pointers); a non-pointer cache falls back to the
// process-wide key 0. The map holds one mutex per cache for the process
// lifetime, which is negligible.
var quotaLocks sync.Map // uintptr -> *sync.Mutex

func quotaLockFor(cache model.Cache) *sync.Mutex {
	key := uintptr(0)
	if cache != nil {
		v := reflect.ValueOf(cache)
		switch v.Kind() {
		case reflect.Ptr, reflect.Map, reflect.Slice, reflect.Chan, reflect.Func, reflect.UnsafePointer:
			if v.Pointer() != 0 {
				key = v.Pointer()
			}
		}
	}
	actual, _ := quotaLocks.LoadOrStore(key, &sync.Mutex{})
	return actual.(*sync.Mutex)
}

// Logger is the minimal logging surface used for best-effort diagnostics.
// Secrets and raw request URLs are never passed to it.
type Logger interface {
	Printf(format string, args ...any)
}

// Options configures a Client. Only AccessSecret is strictly required in
// production; every other field has a safe default.
type Options struct {
	// AccessSecret is the Zhihu open-platform Access Secret. Never log it.
	AccessSecret string
	// BaseURL defaults to https://developer.zhihu.com (override in tests).
	BaseURL string
	// HTTPClient is an optional caller client. Its transport is cloned with
	// Proxy forced to nil so environment proxies cannot intercept API calls.
	HTTPClient *http.Client
	// Cache is the Redis/in-memory quota ledger. When nil an internal atomic
	// counter is used.
	Cache model.Cache
	// LocalLimit is the hard local budget; values <= 0 default to 35.
	LocalLimit int
	// Logger receives best-effort diagnostics. Never receives secrets.
	Logger Logger
	// Now is injectable for deterministic date buckets in tests.
	Now func() time.Time
}

// Client talks to the Zhihu developer open platform.
type Client struct {
	secret   string
	base     *url.URL
	baseErr  error
	hc       *http.Client
	cache    model.Cache
	limit    int
	logger   Logger
	now      func() time.Time
	calls    atomic.Int64
	counter  *localCounter
	budgetMu *sync.Mutex // shared per cache; serializes the reservation check-then-increment
}

// New builds a Client. It never panics and never performs network I/O.
func New(opts Options) *Client {
	c := &Client{
		secret:   strings.TrimSpace(opts.AccessSecret),
		cache:    opts.Cache,
		limit:    opts.LocalLimit,
		logger:   opts.Logger,
		now:      opts.Now,
		budgetMu: quotaLockFor(opts.Cache),
	}
	if c.limit <= 0 {
		c.limit = DefaultLocalLimit
	}
	if c.now == nil {
		c.now = time.Now
	}
	base := strings.TrimSpace(opts.BaseURL)
	if base == "" {
		base = DefaultBaseURL
	}
	parsed, err := url.Parse(base)
	switch {
	case err != nil:
		c.baseErr = fmt.Errorf("%w: invalid base url", ErrInvalidArgument)
	case parsed.Scheme != "http" && parsed.Scheme != "https":
		c.baseErr = fmt.Errorf("%w: base url must be http(s)", ErrInvalidArgument)
	case parsed.Host == "":
		c.baseErr = fmt.Errorf("%w: base url has no host", ErrInvalidArgument)
	default:
		parsed.RawQuery = ""
		parsed.Fragment = ""
		c.base = parsed
	}
	c.hc = newHTTPClient(opts.HTTPClient)
	c.counter = newLocalCounter()
	return c
}

// newHTTPClient guarantees a no-proxy transport. A caller-provided transport is
// cloned with Proxy forced to nil; an opaque custom RoundTripper is honoured as
// given (it is the caller's explicit choice, not ambient configuration).
func newHTTPClient(provided *http.Client) *http.Client {
	transport := &http.Transport{
		Proxy:                 nil, // explicit: never use HTTP_PROXY/HTTPS_PROXY
		DialContext:           (&net.Dialer{Timeout: DefaultTimeout, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   8,
		MaxConnsPerHost:       8,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   DefaultTimeout,
		ExpectContinueTimeout: time.Second,
	}
	if provided == nil {
		return &http.Client{Transport: transport, Timeout: DefaultTimeout}
	}
	copied := *provided
	if copied.Timeout <= 0 || copied.Timeout > DefaultTimeout {
		copied.Timeout = DefaultTimeout
	}
	switch t := copied.Transport.(type) {
	case nil:
		copied.Transport = transport
	case *http.Transport:
		clone := t.Clone()
		clone.Proxy = nil // ambient proxies must not hijack official API calls
		copied.Transport = clone
	default:
		// Custom RoundTripper (tests/instrumentation): kept as-is.
	}
	return &copied
}

// HasSecret reports whether an access secret is configured.
func (c *Client) HasSecret() bool { return c != nil && c.secret != "" }

// Calls returns the number of data API dispatches (including retries) made by
// this client. Quota lookups are not counted because they are free.
func (c *Client) Calls() int {
	if c == nil {
		return 0
	}
	return int(c.calls.Load())
}

// LocalLimit returns the configured hard local budget.
func (c *Client) LocalLimit() int {
	if c == nil {
		return 0
	}
	return c.limit
}

// Search calls GET /api/v1/content/zhihu_search.
func (c *Client) Search(ctx context.Context, query string, count int) (*SearchResponse, error) {
	query = strings.TrimSpace(query)
	if err := validateQuery(query); err != nil {
		return nil, err
	}
	if os.Getenv("ZP_LOG_ZHIPU_QUERIES") == "1" {
		log.Printf("zhihu_search query=%q", query)
	}
	data, err := c.doData(ctx, APIIDZhihuSearch, func() (*http.Request, error) {
		q := url.Values{}
		q.Set("Query", query)
		q.Set("Count", strconv.Itoa(clampCount(count, defaultCount, maxZhihuSearchCount)))
		return c.newRequest(pathZhihuSearch, q)
	})
	if err != nil {
		return nil, err
	}
	return parseSearchResponse(data, false)
}

// GlobalSearch calls GET /api/v1/content/global_search.
//
// searchDB must be empty, "all", "realtime" or "static"; filter is the advanced
// expression (host/publish_time). Both are URL-encoded automatically.
func (c *Client) GlobalSearch(ctx context.Context, query string, count int, searchDB, filter string) (*SearchResponse, error) {
	query = strings.TrimSpace(query)
	if err := validateQuery(query); err != nil {
		return nil, err
	}
	if os.Getenv("ZP_LOG_ZHIPU_QUERIES") == "1" {
		log.Printf("global_search query=%q searchdb=%q", query, searchDB)
	}
	searchDB = strings.ToLower(strings.TrimSpace(searchDB))
	switch searchDB {
	case "", "all", "realtime", "static":
	default:
		return nil, fmt.Errorf("%w: searchDB must be all|realtime|static", ErrInvalidArgument)
	}
	filter = strings.TrimSpace(filter)
	data, err := c.doData(ctx, APIIDGlobalSearch, func() (*http.Request, error) {
		q := url.Values{}
		q.Set("Query", query)
		q.Set("Count", strconv.Itoa(clampCount(count, defaultCount, maxGlobalSearchCount)))
		if searchDB != "" {
			q.Set("SearchDB", searchDB)
		}
		if filter != "" {
			q.Set("Filter", filter)
		}
		return c.newRequest(pathGlobalSearch, q)
	})
	if err != nil {
		return nil, err
	}
	return parseSearchResponse(data, true)
}

// Quota calls GET /api/v1/quota for every API id.
//
// The endpoint does not consume business quota and is therefore not counted by
// Calls(). Its values are eventually consistent; local counters stay
// authoritative for the hard budget.
func (c *Client) Quota(ctx context.Context) ([]QuotaItem, error) {
	return c.QuotaFor(ctx)
}

// QuotaFor calls GET /api/v1/quota with an explicit APIIDs filter.
func (c *Client) QuotaFor(ctx context.Context, apiIDs ...string) ([]QuotaItem, error) {
	if !c.HasSecret() {
		return nil, ErrNoSecret
	}
	ids := make([]string, 0, len(apiIDs))
	for _, id := range apiIDs {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	query := url.Values{}
	if len(ids) > 0 {
		query.Set("APIIDs", strings.Join(ids, ","))
	}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		req, err := c.newRequest(pathQuota, query)
		if err != nil {
			return nil, err
		}
		data, err := c.execute(ctx, req) // free call: no reservation, no Calls() bump
		if err == nil {
			return parseQuotaResponse(data)
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !IsTransient(err) || attempt == 1 {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(retryDelay):
		}
	}
	return nil, lastErr
}

// LocalUsed returns today's local dispatch count for one API.
func (c *Client) LocalUsed(ctx context.Context, api string) int {
	if c == nil {
		return 0
	}
	day := c.now().Format(dayLayout)
	if c.cache != nil {
		if n, err := c.cache.GetQuota(ctx, day, api); err == nil {
			return n
		}
	}
	return c.counter.get(day, api)
}

// LocalUsedTotal returns today's local dispatch count across all billed APIs.
func (c *Client) LocalUsedTotal(ctx context.Context) int {
	total := 0
	for _, api := range dataAPIs {
		total += c.LocalUsed(ctx, api)
	}
	return total
}

// doData runs one quota-guarded data call with at most one transient retry.
func (c *Client) doData(ctx context.Context, api string, build func() (*http.Request, error)) (json.RawMessage, error) {
	if !c.HasSecret() {
		return nil, ErrNoSecret
	}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		req, err := build()
		if err != nil {
			return nil, err
		}
		// Reserve budget before dispatch: a reservation is never refunded, so a
		// crash or timeout can only under-spend, never exceed the hard cap.
		if err := c.reserve(ctx, api); err != nil {
			return nil, err
		}
		c.calls.Add(1)
		data, err := c.execute(ctx, req)
		if err == nil {
			return data, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !IsTransient(err) || attempt == 1 {
			return nil, err
		}
		if c.logger != nil {
			c.logger.Printf("zhihu: %s transient failure, retrying once: %v", api, err)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(retryDelay):
		}
	}
	return nil, lastErr
}

// reserve enforces the hard local budget and counts one dispatch.
//
// The check-then-increment sequence is serialized per shared cache inside this
// process (see quotaLockFor), so sibling queries and separate Client values
// backed by the same model.Cache can never race through the admission check.
// The counter is incremented right before dispatch and is never refunded: a
// crash or timeout can only under-spend, never exceed the cap.
//
// Counter contract: store.MemoryCache/RedisCache refuse to increment at the cap
// and return the *current* count (equal to the pre-check value), so "no
// increment happened" is detected with counted <= used as well as with
// counted > limit (the literal spec semantics). The product-wide total across
// both billed APIs is enforced too, because the night budget (35) is global.
func (c *Client) reserve(ctx context.Context, api string) error {
	c.budgetMu.Lock()
	defer c.budgetMu.Unlock()

	day := c.now().Format(dayLayout)
	used, err := c.usedOf(ctx, day, api)
	if err != nil {
		return err
	}
	other := 0
	for _, sibling := range dataAPIs {
		if sibling == api {
			continue
		}
		n, err := c.usedOf(ctx, day, sibling)
		if err != nil {
			return err
		}
		other += n
	}
	if used >= c.limit || used+other >= c.limit {
		return &BudgetError{API: api, Day: day, Used: used + 1, Total: used + other + 1, Limit: c.limit}
	}
	counted, err := c.incr(ctx, day, api)
	if err != nil {
		return err
	}
	if counted <= used || counted > c.limit || counted+other > c.limit {
		return &BudgetError{API: api, Day: day, Used: counted, Total: counted + other, Limit: c.limit}
	}
	return nil
}

func (c *Client) incr(ctx context.Context, day, api string) (int, error) {
	if c.cache == nil {
		return c.counter.incr(day, api), nil
	}
	n, err := c.cache.IncrQuota(ctx, day, api, c.limit)
	if err != nil {
		// Fail closed: without a trustworthy counter we must not spend the
		// hard budget. Retrieval degrades to local evidence instead.
		return 0, fmt.Errorf("%w: %v", ErrCounterUnavailable, err)
	}
	return n, nil
}

func (c *Client) usedOf(ctx context.Context, day, api string) (int, error) {
	if c.cache == nil {
		return c.counter.get(day, api), nil
	}
	n, err := c.cache.GetQuota(ctx, day, api)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrCounterUnavailable, err)
	}
	return n, nil
}

// execute performs exactly one HTTP attempt and maps the response onto typed
// errors. Headers are attached here so every retry gets a fresh timestamp.
func (c *Client) execute(ctx context.Context, req *http.Request) (json.RawMessage, error) {
	op := req.URL.Path
	reqCtx, cancel := context.WithTimeout(ctx, DefaultTimeout)
	defer cancel()
	req = req.WithContext(reqCtx)
	req.Header.Set("Authorization", "Bearer "+c.secret)
	req.Header.Set("X-Request-Timestamp", strconv.FormatInt(c.now().Unix(), 10))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "fanzhesou/1.0 (official developer api)")

	resp, err := c.hc.Do(req)
	if err != nil {
		// Strip *url.Error: its text embeds the full query string.
		return nil, &TransientError{Op: op, Err: netCause(err)}
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		_ = resp.Body.Close()
	}()

	status := resp.StatusCode
	if status >= http.StatusInternalServerError {
		return nil, &TransientError{Op: op, HTTPStatus: status, Reason: "server error"}
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if readErr != nil {
		return nil, &TransientError{Op: op, HTTPStatus: status, Err: readErr}
	}
	switch status {
	case http.StatusTooManyRequests:
		return nil, &APIError{Op: op, Code: CodeRateLimited, HTTPStatus: status, Message: "http 429"}
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, &APIError{Op: op, Code: CodeUnauthorized, HTTPStatus: status, Message: "http " + strconv.Itoa(status)}
	}
	data, err := decodeEnvelope(op, status, body)
	if err != nil {
		return nil, err
	}
	if status >= http.StatusBadRequest {
		return nil, &APIError{Op: op, HTTPStatus: status, Message: "http " + strconv.Itoa(status)}
	}
	return data, nil
}

func (c *Client) newRequest(path string, q url.Values) (*http.Request, error) {
	if c.baseErr != nil {
		return nil, c.baseErr
	}
	u := *c.base
	u.Path = strings.TrimRight(u.Path, "/") + path
	u.RawQuery = q.Encode()
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("%w: build request: %v", ErrInvalidArgument, err)
	}
	return req, nil
}

func netCause(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return ue.Err
	}
	return err
}

func validateQuery(query string) error {
	if query == "" {
		return fmt.Errorf("%w: query must not be empty", ErrInvalidArgument)
	}
	if len([]rune(query)) > maxQueryRunes {
		return fmt.Errorf("%w: query exceeds %d runes", ErrInvalidArgument, maxQueryRunes)
	}
	return nil
}

func clampCount(n, def, max int) int {
	if n <= 0 {
		return def
	}
	if n > max {
		return max
	}
	return n
}

// localCounter is the in-memory fallback used when no model.Cache is wired.
// It rolls over at midnight local time.
type localCounter struct {
	mu     sync.Mutex
	day    string
	counts map[string]int
}

func newLocalCounter() *localCounter {
	return &localCounter{counts: map[string]int{}}
}

func (l *localCounter) incr(day, api string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.rollLocked(day)
	l.counts[api]++
	return l.counts[api]
}

func (l *localCounter) get(day, api string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.day != day {
		return 0
	}
	return l.counts[api]
}

func (l *localCounter) rollLocked(day string) {
	if l.day == day {
		return
	}
	l.day = day
	l.counts = map[string]int{}
}

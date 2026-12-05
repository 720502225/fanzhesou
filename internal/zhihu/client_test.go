package zhihu

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeCache is an in-memory model.Cache used to observe quota reservations.
type fakeCache struct {
	mu           sync.Mutex
	kv           map[string][]byte
	quota        map[string]int
	incrCalls    int
	getCalls     int
	failIncr     bool
	failGet      bool
	forceIncr    int
	lastLimit    int
	enforceLimit bool
}

func newFakeCache() *fakeCache {
	return &fakeCache{kv: map[string][]byte{}, quota: map[string]int{}}
}

func quotaKey(day, api string) string { return day + "|" + api }

func (f *fakeCache) Get(_ context.Context, key string) ([]byte, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.kv[key]
	return v, ok, nil
}

func (f *fakeCache) Set(_ context.Context, key string, value []byte, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kv[key] = value
	return nil
}

func (f *fakeCache) IncrQuota(_ context.Context, day, api string, limit int) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.incrCalls++
	f.lastLimit = limit
	if f.failIncr {
		return 0, errors.New("redis unavailable")
	}
	if f.forceIncr > 0 {
		return f.forceIncr, nil
	}
	k := quotaKey(day, api)
	if f.enforceLimit && f.quota[k] >= limit {
		// Mirrors store.MemoryCache/RedisCache: refuse to exceed the cap and
		// return the current count instead of incrementing.
		return f.quota[k], nil
	}
	f.quota[k]++
	return f.quota[k], nil
}

func (f *fakeCache) GetQuota(_ context.Context, day, api string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getCalls++
	if f.failGet {
		return 0, errors.New("redis unavailable")
	}
	return f.quota[quotaKey(day, api)], nil
}

func (f *fakeCache) AllowIP(context.Context, string, int, time.Duration) (bool, int, error) {
	return true, 1, nil
}
func (f *fakeCache) AppendTurn(context.Context, string, string, time.Duration) error { return nil }
func (f *fakeCache) GetTurns(context.Context, string, int) ([]string, error)         { return nil, nil }
func (f *fakeCache) Ping(context.Context) error                                      { return nil }
func (f *fakeCache) Close() error                                                    { return nil }

func fixedNow() time.Time { return time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC) }

func speedUpRetries(t *testing.T) {
	t.Helper()
	old := retryDelay
	retryDelay = time.Millisecond
	t.Cleanup(func() { retryDelay = old })
}

func searchHandler(t *testing.T, status int, body string, hits *atomic.Int32) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			hits.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
}

// roundTripFunc lets a test inject a transport failure without real network.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const successItemJSON = `{
  "Title": "RAG 评测方法综述",
  "ContentType": "Answer",
  "ContentID": "123456789",
  "ContentText": "本文介绍了主流 RAG 评测框架 &amp; 对比。",
  "Url": "https://zhuanlan.zhihu.com/p/123456789?utm_medium=openapi_platform&utm_source=c2f012356e63",
  "CommentCount": 15,
  "VoteUpCount": 128,
  "AuthorName": "张三",
  "AuthorAvatar": "https://picx.zhimg.com/example.jpg",
  "AuthorBadge": "",
  "AuthorBadgeText": "",
  "AuthorSignature": "RAG 爱好者",
  "EditTime": 1710000000,
  "CreateTime": 1700000000,
  "CommentInfoList": [{"Content": "第一条评论"}, {"Content": "   "}, {"Content": "第二条评论"}, {"Content": "第三条评论"}, {"Content": "第四条评论"}],
  "AuthorityLevel": "2",
  "RankingScore": 1.55
}`

func successBody(item string) string {
	return `{"Code":0,"Message":"success","Data":{"HasMore":false,"SearchHashId":"abc-hash","Items":[` + item + `]}}`
}

func TestSearch_AuthTimestampHeadersAndNormalization(t *testing.T) {
	var gotAuth, gotTimestamp, gotContentType, gotQuery, gotCount string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotTimestamp = r.Header.Get("X-Request-Timestamp")
		gotContentType = r.Header.Get("Content-Type")
		gotQuery = r.URL.Query().Get("Query")
		gotCount = r.URL.Query().Get("Count")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, successBody(successItemJSON))
	}))
	defer srv.Close()

	c := New(Options{AccessSecret: "test-secret", BaseURL: srv.URL, Cache: newFakeCache(), Now: fixedNow})
	resp, err := c.Search(context.Background(), "RAG 评测", 5)
	if err != nil {
		t.Fatalf("Search() error: %v", err)
	}

	if gotAuth != "Bearer test-secret" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	if gotContentType != "application/json" {
		t.Fatalf("Content-Type = %q", gotContentType)
	}
	if gotTimestamp != strconv.FormatInt(fixedNow().Unix(), 10) {
		t.Fatalf("X-Request-Timestamp = %q, want second-level epoch %d", gotTimestamp, fixedNow().Unix())
	}
	if len(gotTimestamp) != 10 {
		t.Fatalf("timestamp %q is not second level", gotTimestamp)
	}
	if gotQuery != "RAG 评测" {
		t.Fatalf("Query = %q", gotQuery)
	}
	if gotCount != "5" {
		t.Fatalf("Count = %q", gotCount)
	}

	if len(resp.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(resp.Items))
	}
	it := resp.Items[0]
	if it.ContentType != "answer" || !it.IsAnswer() {
		t.Fatalf("ContentType = %q (case-insensitive normalization failed)", it.ContentType)
	}
	if it.CreateTime.Unix() != 1700000000 {
		t.Fatalf("CreateTime = %v", it.CreateTime.Unix())
	}
	if it.EditTime.Unix() != 1710000000 {
		t.Fatalf("EditTime = %v", it.EditTime.Unix())
	}
	if it.CommentCount != 15 || it.CommentSamples != 3 {
		t.Fatalf("CommentCount=%d CommentSamples=%d, want 15/3", it.CommentCount, it.CommentSamples)
	}
	if len(it.Comments) != 3 || it.Comments[0] != "第一条评论" || it.Comments[2] != "第三条评论" {
		t.Fatalf("Comments = %#v", it.Comments)
	}
	if it.AuthorBadgeText != "" || it.AuthorSignature != "RAG 爱好者" {
		t.Fatalf("badge=%q signature=%q", it.AuthorBadgeText, it.AuthorSignature)
	}
	if it.AuthorityLevel != "2" {
		t.Fatalf("AuthorityLevel = %q", it.AuthorityLevel)
	}
	if it.RankingScore != 1.55 {
		t.Fatalf("RankingScore = %v", it.RankingScore)
	}
	if it.URL == "" || !strings.Contains(it.URL, "utm_medium") {
		t.Fatalf("URL must preserve tracking parameters: %q", it.URL)
	}
	if it.CleanURL != "https://zhuanlan.zhihu.com/p/123456789" {
		t.Fatalf("CleanURL = %q", it.CleanURL)
	}
	if it.CleanContentText != "本文介绍了主流 RAG 评测框架 & 对比。" {
		t.Fatalf("CleanContentText = %q", it.CleanContentText)
	}
	if resp.HasMore || resp.SearchHashID != "abc-hash" {
		t.Fatalf("HasMore=%v SearchHashID=%q", resp.HasMore, resp.SearchHashID)
	}
	if c.Calls() != 1 {
		t.Fatalf("Calls() = %d, want 1", c.Calls())
	}
	if c.HasSecret() != true {
		t.Fatal("HasSecret() = false")
	}
}

func TestSearch_MissingCommentInfoList(t *testing.T) {
	item := `{"Title":"没有评论字段的回答","ContentType":"answer","ContentID":"1","ContentText":"这是一段足够长的内容摘要，用来验证评论字段整个缺失时依然可以正常解析。","Url":"https://www.zhihu.com/question/1/answer/2","CommentCount":0,"VoteUpCount":0,"EditTime":1710000000,"AuthorityLevel":"3"}`
	srv := httptest.NewServer(searchHandler(t, http.StatusOK, successBody(item), nil))
	defer srv.Close()

	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: newFakeCache()})
	resp, err := c.Search(context.Background(), "缺失字段", 5)
	if err != nil {
		t.Fatalf("Search() error: %v", err)
	}
	it := resp.Items[0]
	if it.Comments != nil || it.CommentSamples != 0 || it.HasComments() {
		t.Fatalf("Comments = %#v", it.Comments)
	}
	if !it.CreateTime.IsZero() {
		t.Fatalf("CreateTime = %v, want zero when absent", it.CreateTime)
	}
	if it.Published().Unix() != 1710000000 {
		t.Fatalf("Published() should fall back to EditTime, got %v", it.Published())
	}
}

func TestSearch_RateLimitDoesNotRetry(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(searchHandler(t, http.StatusOK,
		`{"Code":30001,"Message":"rate limit exceeded","Data":null}`, &hits))
	defer srv.Close()

	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: newFakeCache()})
	_, err := c.Search(context.Background(), "限流", 5)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !IsRateLimited(err) || !IsThrottled(err) || !IsFatal(err) {
		t.Fatalf("error not classified as rate limited: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("upstream hits = %d, want 1 (no retry on 30001)", hits.Load())
	}
	if c.Calls() != 1 {
		t.Fatalf("Calls() = %d, want 1", c.Calls())
	}
}

func TestSearch_QuotaExhausted30002DoesNotRetry(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(searchHandler(t, http.StatusOK,
		`{"Code":30002,"Message":"quota exhausted","Data":null}`, &hits))
	defer srv.Close()

	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: newFakeCache()})
	_, err := c.Search(context.Background(), "额度", 5)
	if !IsQuotaExhausted(err) || !IsFatal(err) {
		t.Fatalf("error = %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("upstream hits = %d, want 1", hits.Load())
	}
}

func TestSearch_ServerErrorRetriesExactlyOnce(t *testing.T) {
	speedUpRetries(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, "bad gateway")
			return
		}
		_, _ = io.WriteString(w, successBody(successItemJSON))
	}))
	defer srv.Close()
	cache := newFakeCache()
	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: cache})
	resp, err := c.Search(context.Background(), "重试", 5)
	if err != nil {
		t.Fatalf("Search() error: %v", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("upstream hits = %d, want 2", hits.Load())
	}
	if c.Calls() != 2 {
		t.Fatalf("Calls() = %d, want 2 (each dispatch counted)", c.Calls())
	}
	if len(resp.Items) != 1 {
		t.Fatalf("items = %d", len(resp.Items))
	}
	if cache.incrCalls != 2 {
		t.Fatalf("quota reservations = %d, want 2", cache.incrCalls)
	}
}

func TestSearch_NetworkErrorRetriesExactlyOnce(t *testing.T) {
	speedUpRetries(t)
	var attempts atomic.Int32
	rt := roundTripFunc(func(*http.Request) (*http.Response, error) {
		attempts.Add(1)
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
	})
	c := New(Options{
		AccessSecret: "s",
		BaseURL:      "http://127.0.0.1:1",
		HTTPClient:   &http.Client{Transport: rt},
		Cache:        newFakeCache(),
	})
	_, err := c.Search(context.Background(), "网络错误", 5)
	if err == nil || !IsTransient(err) {
		t.Fatalf("error = %v, want transient", err)
	}
	if attempts.Load() != 2 {
		t.Fatalf("attempts = %d, want 2", attempts.Load())
	}
	if c.Calls() != 2 {
		t.Fatalf("Calls() = %d, want 2", c.Calls())
	}
}

func TestSearch_InternalError90001DoesNotRetry(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(searchHandler(t, http.StatusOK,
		`{"Code":90001,"Message":"request failed","Data":null}`, &hits))
	defer srv.Close()
	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: newFakeCache()})
	_, err := c.Search(context.Background(), "内部错误", 5)
	if !errors.Is(err, ErrServer) {
		t.Fatalf("error = %v, want ErrServer", err)
	}
	if IsFatal(err) {
		t.Fatalf("90001 must not be fatal for the whole run: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d, want 1", hits.Load())
	}
}

func TestBudget_RefusedBeforeRequest(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(searchHandler(t, http.StatusOK, successBody(successItemJSON), &hits))
	defer srv.Close()
	cache := newFakeCache()
	cache.forceIncr = DefaultLocalLimit + 1
	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: cache, LocalLimit: DefaultLocalLimit, Now: fixedNow})

	_, err := c.Search(context.Background(), "预算", 5)
	var budget *BudgetError
	if !errors.As(err, &budget) {
		t.Fatalf("error = %v, want *BudgetError", err)
	}
	if !IsBudgetExceeded(err) || !IsFatal(err) {
		t.Fatalf("budget error classification broken: %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("upstream hits = %d, want 0 (budget must stop the request)", hits.Load())
	}
	if c.Calls() != 0 {
		t.Fatalf("Calls() = %d, want 0", c.Calls())
	}
	if budget.Limit != DefaultLocalLimit || budget.API != APIIDZhihuSearch {
		t.Fatalf("budget = %+v", budget)
	}
}

func TestBudget_AtomicFallbackWithoutCache(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(searchHandler(t, http.StatusOK, successBody(successItemJSON), &hits))
	defer srv.Close()
	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, LocalLimit: 1, Now: fixedNow})
	if _, err := c.Search(context.Background(), "第一次", 5); err != nil {
		t.Fatalf("first call: %v", err)
	}
	_, err := c.Search(context.Background(), "第二次", 5)
	if !IsBudgetExceeded(err) {
		t.Fatalf("second call error = %v, want budget", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d, want 1", hits.Load())
	}
	if c.LocalUsed(context.Background(), APIIDZhihuSearch) != 1 {
		t.Fatalf("LocalUsed = %d, want 1", c.LocalUsed(context.Background(), APIIDZhihuSearch))
	}
}

func TestBudget_CompatibleWithRefusingCounter(t *testing.T) {
	// store.MemoryCache / store.RedisCache refuse to increment at the cap and
	// return the current count; the client must still stop exactly at the cap.
	var hits atomic.Int32
	srv := httptest.NewServer(searchHandler(t, http.StatusOK, successBody(successItemJSON), &hits))
	defer srv.Close()
	cache := newFakeCache()
	cache.enforceLimit = true
	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: cache, LocalLimit: 2, Now: fixedNow})

	for i := 0; i < 2; i++ {
		if _, err := c.Search(context.Background(), "允许调用", 5); err != nil {
			t.Fatalf("call %d: %v", i+1, err)
		}
	}
	_, err := c.Search(context.Background(), "超出预算", 5)
	if !IsBudgetExceeded(err) {
		t.Fatalf("third call error = %v, want budget", err)
	}
	if hits.Load() != 2 || c.Calls() != 2 {
		t.Fatalf("hits=%d calls=%d, want 2/2 (hard cap)", hits.Load(), c.Calls())
	}
}

func TestBudget_TwoClientsSharingCacheRespectCap(t *testing.T) {
	// Audit F-07 regression: two Client values backed by the same cache must
	// not both pass the admission check for the last budget slot. The lock is
	// shared per cache, so exactly one dispatch may happen.
	day := fixedNow().Format(dayLayout)
	for trial := 0; trial < 10; trial++ {
		var hits atomic.Int32
		srv := httptest.NewServer(searchHandler(t, http.StatusOK, successBody(successItemJSON), &hits))
		cache := newFakeCache()
		cache.enforceLimit = true
		for i := 0; i < 3; i++ {
			if _, err := cache.IncrQuota(context.Background(), day, APIIDZhihuSearch, 4); err != nil {
				srv.Close()
				t.Fatalf("trial %d prefill: %v", trial, err)
			}
		}
		opts := Options{AccessSecret: "s", BaseURL: srv.URL, Cache: cache, LocalLimit: 4, Now: fixedNow}
		clients := []*Client{New(opts), New(opts)}
		start := make(chan struct{})
		var wg sync.WaitGroup
		var success, budget atomic.Int32
		for _, client := range clients {
			wg.Add(1)
			go func(c *Client) {
				defer wg.Done()
				<-start
				_, err := c.Search(context.Background(), "并发预算", 5)
				switch {
				case err == nil:
					success.Add(1)
				case IsBudgetExceeded(err):
					budget.Add(1)
				}
			}(client)
		}
		close(start)
		wg.Wait()
		srv.Close()
		if success.Load() != 1 || budget.Load() != 1 || hits.Load() != 1 {
			t.Fatalf("trial %d: success=%d budget=%d upstream_hits=%d, want 1/1/1 (cap bypass)",
				trial, success.Load(), budget.Load(), hits.Load())
		}
	}
}

// TestBudget_PerAPICapsAreIndependent verifies the v2 contract: each Zhihu API has
// its own daily budget, so exhausting zhihu_search must not block global_search.
func TestBudget_PerAPICapsAreIndependent(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(searchHandler(t, http.StatusOK, successBody(successItemJSON), &hits))
	defer srv.Close()
	cache := newFakeCache()
	cache.quota[quotaKey(fixedNow().Format(dayLayout), APIIDZhihuSearch)] = DefaultLocalLimit
	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: cache, LocalLimit: DefaultLocalLimit, Now: fixedNow})

	if _, err := c.GlobalSearch(context.Background(), "全网", 5, "static", ""); err != nil {
		t.Fatalf("global_search must be independent of zhihu_search: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d, want 1", hits.Load())
	}

	// Hot list has a much smaller independent cap.
	hot := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: cache, Now: fixedNow,
		Limits: map[string]int{APIIDHotList: 1}})
	if err := hot.reserve(context.Background(), APIIDHotList); err != nil {
		t.Fatalf("first hot_list reservation: %v", err)
	}
	if err := hot.reserve(context.Background(), APIIDHotList); !IsBudgetExceeded(err) {
		t.Fatalf("second hot_list reservation error = %v, want budget exceeded", err)
	}
}

func TestHotListAndQuestionAnswers(t *testing.T) {
	var gotPath, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case pathHotList:
			_, _ = io.WriteString(w, `{"Code":0,"Message":"success","Data":{"Total":1,"Items":[{"Title":"热榜标题","Url":"https://www.zhihu.com/question/1?utm_medium=openapi_platform","ThumbnailUrl":"https://pic1.zhimg.com/x.jpg","Summary":"热榜摘要"}]}}`)
		case pathQuestionAnswers:
			_, _ = io.WriteString(w, `{"Code":0,"Message":"success","Data":{"Items":[{"ContentType":"answer","ContentToken":"456","Url":"https://www.zhihu.com/question/1/answer/456","Summary":"回答摘要"}],"Paging":{"IsEnd":true,"Totals":1}}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: newFakeCache(), Now: fixedNow})

	hot, err := c.HotList(context.Background(), 30)
	if err != nil {
		t.Fatalf("HotList: %v", err)
	}
	if gotPath != pathHotList || !strings.Contains(gotQuery, "Limit=30") {
		t.Fatalf("hot path/query = %s?%s", gotPath, gotQuery)
	}
	if len(hot.Items) != 1 || hot.Items[0].CleanURL == "" || strings.Contains(hot.Items[0].CleanURL, "utm_") {
		t.Fatalf("hot item not normalized: %+v", hot.Items)
	}

	answers, err := c.QuestionAnswers(context.Background(), "https://www.zhihu.com/question/1", 5)
	if err != nil {
		t.Fatalf("QuestionAnswers: %v", err)
	}
	if gotPath != pathQuestionAnswers || !strings.Contains(gotQuery, "QuestionUrl=") {
		t.Fatalf("answers path/query = %s?%s", gotPath, gotQuery)
	}
	if len(answers.Items) != 1 || answers.Items[0].ContentToken != "456" || !answers.IsEnd {
		t.Fatalf("answers not normalized: %+v", answers)
	}
	if _, err := c.QuestionAnswers(context.Background(), "https://evil.example.com/question/1", 5); err == nil {
		t.Fatal("non-zhihu question URL must be rejected")
	}
}

func TestUserDataSendsOAuthToken(t *testing.T) {
	var gotAuth, gotOAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotOAuth = r.Header.Get("X-OAuth-Token")
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == pathUserFavlists {
			_, _ = io.WriteString(w, `{"Code":0,"Message":"success","Data":{"Items":[{"UrlToken":1234567890123456789,"Url":"https://www.zhihu.com/collection/1","Title":"装修避坑","Description":"","IsPublic":true}]}}`)
			return
		}
		_, _ = io.WriteString(w, `{"Code":0,"Message":"success","Data":{"Items":[{"ContentType":"answer","Url":"https://www.zhihu.com/question/1/answer/2","Title":"收藏内容","Summary":"摘要","LikeCount":3,"CommentCount":1,"FavoriteCount":2}]}}`)
	}))
	defer srv.Close()
	c := New(Options{AccessSecret: "access-secret", BaseURL: srv.URL, Cache: newFakeCache(), Now: fixedNow})
	favs, err := c.UserFavlists(context.Background(), "oauth-token-value", 20)
	if err != nil {
		t.Fatalf("UserFavlists: %v", err)
	}
	if gotAuth != "Bearer access-secret" || gotOAuth != "oauth-token-value" {
		t.Fatalf("headers = %q / %q", gotAuth, gotOAuth)
	}
	if len(favs) != 1 || favs[0].URLToken != "1234567890123456789" {
		t.Fatalf("favlists = %+v", favs)
	}
	cols, err := c.UserCollections(context.Background(), "oauth-token-value", 20)
	if err != nil {
		t.Fatalf("UserCollections: %v", err)
	}
	if len(cols) != 1 || cols[0].Title != "收藏内容" || cols[0].LikeCount != 3 {
		t.Fatalf("collections = %+v", cols)
	}
	if _, err := c.UserFavlists(context.Background(), "", 20); err == nil {
		t.Fatal("empty oauth token must be rejected")
	}
}

func TestBudget_CounterUnavailableFailsClosed(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(searchHandler(t, http.StatusOK, successBody(successItemJSON), &hits))
	defer srv.Close()
	cache := newFakeCache()
	cache.failIncr = true
	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: cache})
	_, err := c.Search(context.Background(), "计数器", 5)
	if !errors.Is(err, ErrCounterUnavailable) {
		t.Fatalf("error = %v, want ErrCounterUnavailable", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("hits = %d, want 0", hits.Load())
	}
}

func TestTransport_NoProxy(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:9")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")
	t.Setenv("http_proxy", "http://127.0.0.1:9")
	t.Setenv("https_proxy", "http://127.0.0.1:9")

	c := New(Options{AccessSecret: "s"})
	tr, ok := c.hc.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport type = %T", c.hc.Transport)
	}
	if tr.Proxy != nil {
		t.Fatal("API transport must have Proxy == nil")
	}

	provided := &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment}}
	c2 := New(Options{AccessSecret: "s", HTTPClient: provided})
	tr2 := c2.hc.Transport.(*http.Transport)
	if tr2.Proxy != nil {
		t.Fatal("cloned transport must have Proxy == nil")
	}
	if provided.Transport.(*http.Transport).Proxy == nil {
		t.Fatal("caller transport must not be mutated")
	}
	if c2.hc == provided {
		t.Fatal("caller client must be copied, not reused")
	}
}

func TestCleanURL_StripsTracking(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://www.zhihu.com/question/1?utm_medium=x&utm_source=y", "https://www.zhihu.com/question/1"},
		{"https://zhuanlan.zhihu.com/p/2?share_code=z&utm_psn=1", "https://zhuanlan.zhihu.com/p/2"},
		{"https://example.com/a?b=1&utm_campaign=c", "https://example.com/a?b=1"},
		{"HTTPS://WWW.ZHIHU.COM/Question/9", "https://www.zhihu.com/Question/9"},
		{"javascript:alert(1)", ""},
		{"ftp://example.com/x", ""},
		{"https://user:pass@www.zhihu.com/question/1", ""},
		{"not a url", ""},
		{"", ""},
		{"https://", ""},
	}
	for _, tc := range cases {
		if got := cleanURL(tc.in); got != tc.want {
			t.Errorf("cleanURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestItem_InvalidURLIsNotSurfaced(t *testing.T) {
	item := `{"Title":"坏链接","ContentType":"answer","ContentID":"1","ContentText":"一段足够长的摘要用来验证非法链接不会出现在规范化结果里。","Url":"javascript:alert(1)","EditTime":1710000000,"AuthorityLevel":"2"}`
	srv := httptest.NewServer(searchHandler(t, http.StatusOK, successBody(item), nil))
	defer srv.Close()
	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: newFakeCache()})
	resp, err := c.Search(context.Background(), "坏链接", 5)
	if err != nil {
		t.Fatalf("Search error: %v", err)
	}
	if got := resp.Items[0].URL; got != "" {
		t.Fatalf("URL = %q, want empty for a non-http(s) URL", got)
	}
	if got := resp.Items[0].CleanURL; got != "" {
		t.Fatalf("CleanURL = %q, want empty", got)
	}
}

func TestSearch_MalformedResponseIsTyped(t *testing.T) {
	cases := []string{
		`{"Code":0,"Message":"success","Data":`,
		`not-json-at-all`,
		`{"Code":0,"Message":"success"}`,
		`{"Code":0,"Message":"success","Data":{"Items":[{"Title":123}]}}`,
	}
	for _, body := range cases {
		srv := httptest.NewServer(searchHandler(t, http.StatusOK, body, nil))
		c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: newFakeCache()})
		_, err := c.GlobalSearch(context.Background(), "坏响应", 5, "", "")
		srv.Close()
		if err == nil {
			t.Fatalf("body %q: expected error", body)
		}
		if !errors.Is(err, ErrBadResponse) {
			t.Fatalf("body %q: error = %v, want ErrBadResponse", body, err)
		}
		if IsTransient(err) {
			t.Fatalf("body %q: malformed response must not be retried", body)
		}
	}
}

func TestSearch_ContextCancelStopsWithoutRetry(t *testing.T) {
	speedUpRetries(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(120 * time.Millisecond)
		_, _ = io.WriteString(w, successBody(successItemJSON))
	}))
	defer srv.Close()
	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: newFakeCache()})
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	_, err := c.Search(ctx, "取消", 5)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want context deadline", err)
	}
	if got := c.Calls(); got != 1 {
		t.Fatalf("Calls() = %d, want 1 (no retry after caller cancel)", got)
	}
	if hits.Load() > 1 {
		t.Fatalf("hits = %d, want at most 1", hits.Load())
	}
}

func TestNoSecret(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(searchHandler(t, http.StatusOK, successBody(successItemJSON), &hits))
	defer srv.Close()
	c := New(Options{BaseURL: srv.URL, Cache: newFakeCache()})
	if c.HasSecret() {
		t.Fatal("HasSecret() = true")
	}
	if _, err := c.Search(context.Background(), "x", 5); !errors.Is(err, ErrNoSecret) {
		t.Fatalf("Search error = %v, want ErrNoSecret", err)
	}
	if _, err := c.Quota(context.Background()); !errors.Is(err, ErrNoSecret) {
		t.Fatalf("Quota error = %v, want ErrNoSecret", err)
	}
	if hits.Load() != 0 || c.Calls() != 0 {
		t.Fatalf("hits=%d calls=%d, want 0/0", hits.Load(), c.Calls())
	}
}

func TestSearch_EmptyQueryIsRejectedLocally(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(searchHandler(t, http.StatusOK, successBody(successItemJSON), &hits))
	defer srv.Close()
	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: newFakeCache()})
	if _, err := c.Search(context.Background(), "   ", 5); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("error = %v, want ErrInvalidArgument", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("empty query must not reach upstream")
	}
}

func TestGlobalSearch_ParamsAndCountClamp(t *testing.T) {
	var gotSearchDB, gotFilter, gotCount string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		gotSearchDB = q.Get("SearchDB")
		gotFilter = q.Get("Filter")
		gotCount = q.Get("Count")
		_, _ = io.WriteString(w, `{"Code":0,"Message":"success","Data":{"HasMore":false,"Items":[`+successItemJSON+`]}}`)
	}))
	defer srv.Close()
	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: newFakeCache()})
	resp, err := c.GlobalSearch(context.Background(), "官方 数据", 99, "realtime", `host=="example.com" AND publish_time>=1778494631`)
	if err != nil {
		t.Fatalf("GlobalSearch error: %v", err)
	}
	if gotSearchDB != "realtime" {
		t.Fatalf("SearchDB = %q", gotSearchDB)
	}
	if gotFilter != `host=="example.com" AND publish_time>=1778494631` {
		t.Fatalf("Filter = %q", gotFilter)
	}
	if gotCount != "20" {
		t.Fatalf("Count = %q, want clamp to 20", gotCount)
	}
	if len(resp.Items) != 1 || !resp.Items[0].IsGlobal {
		t.Fatalf("global flag not set: %+v", resp.Items)
	}
}

func TestSearch_CountClampZhihu(t *testing.T) {
	var gotCount string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCount = r.URL.Query().Get("Count")
		_, _ = io.WriteString(w, successBody(successItemJSON))
	}))
	defer srv.Close()
	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: newFakeCache()})
	if _, err := c.Search(context.Background(), "x", 50); err != nil {
		t.Fatal(err)
	}
	if gotCount != "10" {
		t.Fatalf("Count = %q, want 10", gotCount)
	}
}

func TestGlobalSearch_InvalidSearchDB(t *testing.T) {
	c := New(Options{AccessSecret: "s", BaseURL: "http://127.0.0.1:1", Cache: newFakeCache()})
	_, err := c.GlobalSearch(context.Background(), "x", 5, "bogus", "")
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("error = %v, want ErrInvalidArgument", err)
	}
	if c.Calls() != 0 {
		t.Fatalf("invalid argument must not dispatch")
	}
}

func TestQuota_ParsesAndDoesNotConsumeBudget(t *testing.T) {
	var gotAPIIDs string
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		gotAPIIDs = r.URL.Query().Get("APIIDs")
		_, _ = io.WriteString(w, `{"Code":0,"Message":"success","Data":[
			{"APIID":"zhihu_search","APIName":"知乎搜索","TotalQuota":5000,"TotalUsed":15,"RemainingQuota":4985},
			{"APIID":"global_search","APIName":"全网搜索","TotalQuota":5000,"TotalUsed":6,"RemainingQuota":4994}
		]}`)
	}))
	defer srv.Close()
	cache := newFakeCache()
	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: cache, Now: fixedNow})
	items, err := c.QuotaFor(context.Background(), "zhihu_search", "global_search")
	if err != nil {
		t.Fatalf("Quota error: %v", err)
	}
	if gotAPIIDs != "zhihu_search,global_search" {
		t.Fatalf("APIIDs = %q", gotAPIIDs)
	}
	if len(items) != 2 {
		t.Fatalf("items = %d", len(items))
	}
	if items[0].APIID != "zhihu_search" || items[0].TotalUsed != 15 || items[0].RemainingQuota != 4985 || items[0].APIName != "知乎搜索" {
		t.Fatalf("item[0] = %+v", items[0])
	}
	if cache.incrCalls != 0 {
		t.Fatalf("quota endpoint must not reserve business budget (incr=%d)", cache.incrCalls)
	}
	if c.Calls() != 0 {
		t.Fatalf("Calls() = %d, want 0", c.Calls())
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d", hits.Load())
	}
	// The quota endpoint is also free when the local ledger already hit the cap.
	cache.forceIncr = DefaultLocalLimit + 1
	if _, err := c.Quota(context.Background()); err != nil {
		t.Fatalf("quota lookup must not be blocked by the data budget: %v", err)
	}
}

func TestQuota_WrappedItemsShape(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"Code":0,"Message":"success","Data":{"Items":[{"APIID":"hot_list","TotalQuota":100,"TotalUsed":0,"RemainingQuota":100}]}}`)
	}))
	defer srv.Close()
	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: newFakeCache()})
	items, err := c.Quota(context.Background())
	if err != nil {
		t.Fatalf("Quota error: %v", err)
	}
	if len(items) != 1 || items[0].APIID != "hot_list" {
		t.Fatalf("items = %+v", items)
	}
}

func TestQuota_RateLimitedIsTyped(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(searchHandler(t, http.StatusTooManyRequests, `{"Code":30001,"Message":"rate limit exceeded"}`, &hits))
	defer srv.Close()
	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: newFakeCache()})
	_, err := c.Quota(context.Background())
	if !IsRateLimited(err) {
		t.Fatalf("error = %v, want rate limited", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d, want 1", hits.Load())
	}
}

func TestEpochTimeAndFlexibleFields(t *testing.T) {
	if got := epochTime(1710000000).Unix(); got != 1710000000 {
		t.Fatalf("seconds: %d", got)
	}
	if got := epochTime(1710000000000).Unix(); got != 1710000000 {
		t.Fatalf("millis: %d", got)
	}
	if got := epochTime(0); !got.IsZero() {
		t.Fatalf("zero should be zero time, got %v", got)
	}

	item := `{"Title":"数字权威等级","ContentType":"article","ContentText":"正文内容足够长的一段摘要用来验证弹性字段解析不会失败。","Url":"https://zhuanlan.zhihu.com/p/9","AuthorityLevel":4,"RankingScore":"1.4","CommentCount":"3","CreateTime":"1710000001"}`
	srv := httptest.NewServer(searchHandler(t, http.StatusOK, successBody(item), nil))
	defer srv.Close()
	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: newFakeCache()})
	resp, err := c.Search(context.Background(), "x", 5)
	if err != nil {
		t.Fatalf("Search error: %v", err)
	}
	it := resp.Items[0]
	if it.AuthorityLevel != "4" || it.RankingScore != 1.4 || it.CommentCount != 3 || it.CreateTime.Unix() != 1710000001 {
		t.Fatalf("flexible fields = %+v", it)
	}
}

func TestLocalUsedAndLimitDefaults(t *testing.T) {
	srv := httptest.NewServer(searchHandler(t, http.StatusOK, successBody(successItemJSON), nil))
	defer srv.Close()
	cache := newFakeCache()
	c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: cache, Now: fixedNow})
	if c.LocalLimit() != DefaultLocalLimit {
		t.Fatalf("LocalLimit() = %d, want default %d", c.LocalLimit(), DefaultLocalLimit)
	}
	for i := 0; i < 2; i++ {
		if _, err := c.Search(context.Background(), "x", 5); err != nil {
			t.Fatal(err)
		}
	}
	if got := c.LocalUsed(context.Background(), APIIDZhihuSearch); got != 2 {
		t.Fatalf("LocalUsed = %d, want 2", got)
	}
	if got := c.LocalUsedTotal(context.Background()); got != 2 {
		t.Fatalf("LocalUsedTotal = %d, want 2", got)
	}
}

func TestSearch_CorruptTextDropped(t *testing.T) {
	// Audit F-01/F-03 regression: corrupted source text must never become an
	// item (and therefore never a quote).
	cases := []struct {
		name string
		item string
	}{
		{
			name: "replacement_character",
			item: `{"Title":"坏正文","ContentType":"answer","ContentID":"1","ContentText":"这是一段足够长的正文，用来验证替换字符不会成为证据。\ufffd","Url":"https://www.zhihu.com/question/1/answer/1"}`,
		},
		{
			name: "private_use_area",
			item: `{"Title":"私有区标题","ContentType":"answer","ContentID":"2","ContentText":"正文正常但标题包含私用区字符，应当整条丢弃。","Url":"https://www.zhihu.com/question/1/answer/2"}`,
		},
		{
			name: "control_character",
			item: `{"Title":"控制字符","ContentType":"answer","ContentID":"3","ContentText":"正文包含控制字符\u0000以及足够长的内容，不应成为证据。","Url":"https://www.zhihu.com/question/1/answer/3"}`,
		},
	}
	// The private-use-area title needs a real PUA rune in the JSON string.
	cases[1].item = strings.Replace(cases[1].item, "私有区标题", "私\uE123标题", 1)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(searchHandler(t, http.StatusOK, successBody(tc.item), nil))
			defer srv.Close()
			c := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: newFakeCache()})
			resp, err := c.Search(context.Background(), "坏文本", 5)
			if err != nil {
				t.Fatalf("Search error: %v", err)
			}
			if len(resp.Items) != 0 {
				t.Fatalf("corrupt item surfaced: %+v", resp.Items)
			}
		})
	}

	// Invalid UTF-8 bytes inside a JSON string are converted to U+FFFD by the
	// JSON decoder; the item must still be rejected.
	invalidUTF8 := "{\"Title\":\"坏字节\",\"ContentType\":\"answer\",\"ContentID\":\"4\",\"ContentText\":\"一段足够长但包含非法字节的正文内容用于测试。\xff\xfe\",\"Url\":\"https://www.zhihu.com/question/1/answer/4\"}"
	srv := httptest.NewServer(searchHandler(t, http.StatusOK, successBody(invalidUTF8), nil))
	resp, err := New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: newFakeCache()}).Search(context.Background(), "坏字节", 5)
	srv.Close()
	if err != nil {
		t.Fatalf("Search error: %v", err)
	}
	if len(resp.Items) != 0 {
		t.Fatalf("invalid UTF-8 item surfaced: %+v", resp.Items)
	}

	// A corrupt comment sample is dropped, but the clean item survives.
	item := `{"Title":"正常标题","ContentType":"answer","ContentID":"5","ContentText":"这是一段干净且足够长的正文内容，用来验证评论过滤不会误伤正文。","Url":"https://www.zhihu.com/question/1/answer/5","CommentInfoList":[{"Content":"这是干净的评论"},{"Content":"坏评论\ufffd"}]}`
	srv = httptest.NewServer(searchHandler(t, http.StatusOK, successBody(item), nil))
	resp, err = New(Options{AccessSecret: "s", BaseURL: srv.URL, Cache: newFakeCache()}).Search(context.Background(), "评论", 5)
	srv.Close()
	if err != nil {
		t.Fatalf("Search error: %v", err)
	}
	if len(resp.Items) != 1 {
		t.Fatalf("clean item dropped: %+v", resp.Items)
	}
	if len(resp.Items[0].Comments) != 1 || resp.Items[0].Comments[0] != "这是干净的评论" {
		t.Fatalf("corrupt comment sample surfaced: %#v", resp.Items[0].Comments)
	}
}

func TestTextIsClean(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"plain", "这是一段正常的正文，包含 English 和 2023 年。", true},
		{"newlines_tabs", "第一行\n第二行\t列", true},
		{"replacement", "坏\ufffd字符", false},
		{"pua_bmp", "坏\uE123字符", false},
		{"pua_supplementary", "坏\uF0001字符", false},
		{"nul", "坏\x00字符", false},
		{"del", "坏\x7f字符", false},
		{"c1", "坏\u0085字符", false},
		{"invalid_utf8", "坏\xff字符", false},
		{"empty", "", true},
	}
	for _, tc := range cases {
		if got := textIsClean(tc.in); got != tc.want {
			t.Fatalf("%s: textIsClean = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestInvalidBaseURL(t *testing.T) {
	c := New(Options{AccessSecret: "s", BaseURL: "ftp://example.com"})
	if _, err := c.Search(context.Background(), "x", 5); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("error = %v, want ErrInvalidArgument", err)
	}
}

func TestErrorClassificationHelpers(t *testing.T) {
	if IsFatal(nil) {
		t.Fatal("nil must not be fatal")
	}
	if IsFatal(&TransientError{Op: "x"}) {
		t.Fatal("transient must not be fatal")
	}
	if !IsFatal(&BudgetError{API: APIIDZhihuSearch, Limit: 35}) {
		t.Fatal("budget must be fatal for the run")
	}
	if !IsFatal(&APIError{Code: CodeUnauthorized}) {
		t.Fatal("20001 must be fatal")
	}
	if !IsThrottled(&APIError{Code: CodeQuotaExhausted}) {
		t.Fatal("30002 must be throttled")
	}
	if !errors.Is(&APIError{HTTPStatus: 503}, ErrServer) {
		t.Fatal("503 should map to ErrServer")
	}
	if IsTransient(&APIError{HTTPStatus: 503}) {
		t.Fatal("HTTP status errors are mapped by the client; APIError itself is not transient")
	}
}

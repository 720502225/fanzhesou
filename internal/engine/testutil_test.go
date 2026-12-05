package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"fanzhesou/internal/model"
	"fanzhesou/internal/zhihu"
)

type fakeStore struct {
	mu        sync.Mutex
	feedback  []model.Feedback
	stats     model.FeedbackStats
	messages  []model.SimMessage
	lastTopic string
}

func newFakeStore() *fakeStore { return &fakeStore{} }

func (s *fakeStore) CreateDecision(context.Context, *model.Decision) error { return nil }
func (s *fakeStore) GetDecision(context.Context, string, string) (*model.Decision, error) {
	return nil, nil
}
func (s *fakeStore) UpdateDecision(context.Context, *model.Decision) error { return nil }
func (s *fakeStore) ListDecisions(context.Context, string, int) ([]model.Decision, error) {
	return nil, nil
}
func (s *fakeStore) AddFeedback(_ context.Context, feedback *model.Feedback) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.feedback = append(s.feedback, *feedback)
	return nil
}
func (s *fakeStore) FeedbackForTopic(_ context.Context, topic string, limit int) ([]model.Feedback, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastTopic = topic
	if limit > 0 && len(s.feedback) > limit {
		return append([]model.Feedback(nil), s.feedback[:limit]...), nil
	}
	return append([]model.Feedback(nil), s.feedback...), nil
}
func (s *fakeStore) FeedbackStats(context.Context, string) (model.FeedbackStats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats, nil
}
func (s *fakeStore) ListFeedback(context.Context, string, string, int) ([]model.Feedback, error) {
	return nil, nil
}
func (s *fakeStore) SaveMessage(_ context.Context, message *model.SimMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = append(s.messages, *message)
	return nil
}
func (s *fakeStore) ListMessages(context.Context, string) ([]model.SimMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]model.SimMessage(nil), s.messages...), nil
}
func (s *fakeStore) Close() error { return nil }

func (s *fakeStore) setStats(stats model.FeedbackStats) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stats = stats
}

func (s *fakeStore) setMessages(messages []model.SimMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = append([]model.SimMessage(nil), messages...)
}

type fakeCache struct {
	mu     sync.Mutex
	values map[string][]byte
	quotas map[string]int
}

func newFakeCache() *fakeCache {
	return &fakeCache{values: map[string][]byte{}, quotas: map[string]int{}}
}

func (c *fakeCache) Get(_ context.Context, key string) ([]byte, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	value, ok := c.values[key]
	return append([]byte(nil), value...), ok, nil
}
func (c *fakeCache) Set(_ context.Context, key string, value []byte, _ time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.values[key] = append([]byte(nil), value...)
	return nil
}
func (c *fakeCache) IncrQuota(_ context.Context, day, api string, limit int) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := day + "|" + api
	if c.quotas[key] >= limit {
		return c.quotas[key], nil
	}
	c.quotas[key]++
	return c.quotas[key], nil
}
func (c *fakeCache) GetQuota(_ context.Context, day, api string) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.quotas[day+"|"+api], nil
}
func (c *fakeCache) AllowIP(context.Context, string, int, time.Duration) (bool, int, error) {
	return true, 0, nil
}
func (c *fakeCache) AppendTurn(context.Context, string, string, time.Duration) error { return nil }
func (c *fakeCache) GetTurns(context.Context, string, int) ([]string, error)         { return nil, nil }
func (c *fakeCache) Ping(context.Context) error                                      { return nil }
func (c *fakeCache) Close() error                                                    { return nil }

type fakeLLM struct {
	server  *httptest.Server
	mu      sync.Mutex
	calls   int
	systems []string
	users   []string
	auth    []string
	reply   func(system, user string) string
}

func newFakeLLM(t *testing.T, reply func(system, user string) string) *fakeLLM {
	t.Helper()
	if reply == nil {
		reply = defaultLLMReply
	}
	f := &fakeLLM{reply: reply}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		var payload struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(body, &payload)
		system, user := "", ""
		for _, message := range payload.Messages {
			switch message.Role {
			case "system":
				system = message.Content
			case "user":
				user = message.Content
			}
		}
		f.mu.Lock()
		f.calls++
		f.systems = append(f.systems, system)
		f.users = append(f.users, user)
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.mu.Unlock()

		content := f.reply(system, user)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":    "fake",
			"model": "deepseek-chat",
			"choices": []any{map[string]any{
				"index":         0,
				"message":       map[string]string{"content": content},
				"finish_reason": "stop",
			}},
			"usage": map[string]int{"prompt_tokens": 10, "completion_tokens": 10, "total_tokens": 20},
		})
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeLLM) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeLLM) lastUser() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.users) == 0 {
		return ""
	}
	return f.users[len(f.users)-1]
}

type zhihuRecord struct {
	Path     string
	Query    string
	SearchDB string
	Filter   string
}

type fakeZhihu struct {
	server    *httptest.Server
	mu        sync.Mutex
	calls     int
	records   []zhihuRecord
	empty     bool
	mixed     bool
	fewZhihu  bool
	custom    []map[string]any
	responseD time.Duration
}

func newFakeZhihu(t *testing.T) *fakeZhihu {
	t.Helper()
	f := &fakeZhihu{}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.calls++
		index := f.calls
		f.records = append(f.records, zhihuRecord{
			Path: r.URL.Path, Query: r.URL.Query().Get("Query"),
			SearchDB: r.URL.Query().Get("SearchDB"), Filter: r.URL.Query().Get("Filter"),
		})
		empty := f.empty
		mixed := f.mixed
		fewZhihu := f.fewZhihu
		custom := f.custom
		responseDelay := f.responseD
		f.mu.Unlock()
		if responseDelay > 0 {
			time.Sleep(responseDelay)
		}
		w.Header().Set("Content-Type", "application/json")
		if empty {
			_ = json.NewEncoder(w).Encode(map[string]any{"Code": 0, "Message": "", "Data": map[string]any{"Items": []any{}}})
			return
		}
		var items []map[string]any
		switch r.URL.Path {
		case "/api/v1/content/global_search":
			filter := r.URL.Query().Get("Filter")
			if strings.Contains(filter, "github.com") {
				items = []map[string]any{fakeZhihuItem("github-1", "扫地机器人 部署踩坑", "https://github.com/example/repo", 2026, 800, "开源项目里记录了部署和维护的坑。")}
			} else {
				items = []map[string]any{
					fakeZhihuItem("global-1", "扫地机器人 买后吐槽 后悔踩坑", "https://news.example.com/complaint-2026", 2026, 300, "用了两个月就闲置，清理麻烦，售后也不管，转手折价一半。"),
					fakeZhihuItem("global-2", "扫地机器人 补贴与售后吐槽", "https://www.gov.cn/policy/2026", 2025, 120, "官方页面只讲补贴，真实用户反馈维修和耗材都不便宜。"),
				}
			}
		default:
			shared := fakeZhihuItem("shared-1", "扫地机器人 买后后悔踩坑", "https://www.zhihu.com/question/100/answer/1", 2024, 5200, "买回来用不了几次就闲置，维修和耗材也麻烦。清理一次要半小时，噪音还大。转手折价一半都没人要。")
			if custom != nil {
				items = append([]map[string]any(nil), custom...)
				break
			}
			if fewZhihu {
				items = []map[string]any{shared}
				break
			}
			items = []map[string]any{
				shared,
				fakeZhihuItem(fmt.Sprintf("z-%d-a", index), "扫地机器人 缺点劝退真实体验", fmt.Sprintf("https://www.zhihu.com/question/%d/answer/%d", 200+index, 10+index), 2025, 900, "清理麻烦，噪音明显，转手折价快。"),
				fakeZhihuItem(fmt.Sprintf("z-%d-b", index), "扫地机器人 闲置维护翻车", fmt.Sprintf("https://www.zhihu.com/question/%d/answer/%d", 300+index, 20+index), 2026, 300, "维护成本不低，实际使用频率没有想象中高。"),
				fakeZhihuReviewItem(index),
			}
			if mixed {
				items = append(items,
					fakeZhihuItem(fmt.Sprintf("ac-%d-a", index), "4000元预算空调推荐", fmt.Sprintf("https://www.zhihu.com/question/%d/answer/%d", 400+index, 30+index), 2026, 1800, "4000元预算买空调，机器安静，制冷快。"),
					fakeZhihuItem(fmt.Sprintf("ac-%d-b", index), "空调和机器怎么选", fmt.Sprintf("https://www.zhihu.com/question/%d/answer/%d", 500+index, 40+index), 2025, 700, "空调机器耗电，安装和售后也要考虑。"),
				)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"Code": 0, "Message": "", "Data": map[string]any{"Items": items}})
	}))
	t.Cleanup(f.server.Close)
	return f
}

// fakeZhihuReviewItem is a commercial roundup. Its body must never become
// evidence; only the concrete regret comments may be rescued.
func fakeZhihuReviewItem(index int) map[string]any {
	return map[string]any{
		"Title":       "扫地机器人横评：五款机型实测对比",
		"ContentType": "answer",
		"ContentID":   "review-1",
		"ContentText": "五款扫地机器人横评，多型号参数对比，附选购指南和推荐榜。",
		"Url":         "https://www.zhihu.com/question/999/answer/1",
		"VoteUpCount": 8000,
		"AuthorName":  "测评号",
		"CreateTime":  int64(1735689600),
		"EditTime":    int64(1735689600),
		"CommentInfoList": []map[string]string{
			{"Content": "买回来三个月就闲置了，清洁一次要半小时。"},
			{"Content": "耗材一年花了六百多，比想象中贵。"},
			{"Content": "噪音大，晚上根本不敢开。"},
		},
	}
}

func fakeZhihuItem(id, title, url string, year, votes int, text string) map[string]any {
	created := int64(1767225600)
	switch year {
	case 2024:
		created = 1710000000
	case 2025:
		created = 1735689600
	}
	return map[string]any{
		"Title":       title,
		"ContentType": "answer",
		"ContentID":   id,
		"ContentText": text,
		"Url":         url,
		"VoteUpCount": votes,
		"AuthorName":  "真实用户",
		"CreateTime":  created,
		"EditTime":    created,
		"CommentInfoList": []map[string]string{
			{"Content": "第一条评论"}, {"Content": "第二条评论"}, {"Content": "第三条评论"}, {"Content": "第四条评论"},
		},
	}
}

func (f *fakeZhihu) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeZhihu) recordsSnapshot() []zhihuRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]zhihuRecord(nil), f.records...)
}

func (f *fakeZhihu) setEmpty(empty bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.empty = empty
}

func (f *fakeZhihu) setMixed(mixed bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mixed = mixed
}

func (f *fakeZhihu) setFewZhihu(few bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fewZhihu = few
}

func (f *fakeZhihu) setCustom(items []map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.custom = append([]map[string]any(nil), items...)
}

func (f *fakeZhihu) setResponseDelay(delay time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.responseD = delay
}

func newZhihuClient(t *testing.T, f *fakeZhihu, cache *fakeCache) *zhihu.Client {
	t.Helper()
	return zhihu.New(zhihu.Options{
		AccessSecret: "z-secret",
		BaseURL:      f.server.URL,
		Cache:        cache,
		LocalLimit:   35,
	})
}

const clarifyJSON = `{"questions":[
{"id":"q1","text":"关于“扫地机器人”，这笔钱占你未来6个月可支配现金的多少？","chips":["不到10%","10%-30%","30%-50%","超过50%"],"allow_extra":true},
{"id":"q2","text":"买回来最可能的使用频率是？","chips":["每天都用","每周几次","每月几次","大概率吃灰"],"allow_extra":true},
{"id":"q3","text":"如果三个月后想出手，你能接受亏多少？","chips":["原价9折以上","7-9折","5-7折","半价以下可接受"],"allow_extra":true}
]}`

// selectionJSON mirrors the single v0.3 Search LLM payload: per-candidate
// judgement + exact sentence id, then regret points and exit cost.
const selectionJSON = `{"candidates":[
{"candidate_id":"k1","is_real_regret":true,"regret_sentence_id":"S1"},
{"candidate_id":"k2","is_real_regret":true,"regret_sentence_id":"S1"},
{"candidate_id":"k3","is_real_regret":true,"regret_sentence_id":"S1"}
],"regret_points":[
{"title":"闲置比想象中快","detail":"有用户提到买回来没多久就吃灰，转手还要折价 [1]。","citations":[1]},
{"title":"维护要持续花时间","detail":"清理和耗材更换被反复提到，比下单前预估的麻烦 [2]。","citations":[2]},
{"title":"预算容易被低估","detail":"配件和维修是额外支出，实际总成本高于标价 [3]。","citations":[3]}
],"exit_cost":{"money":"二手折价和维修费用需自行核实","time":"处理周期需自行核实","effort":"清洁、打包、挂二手都要自己来","notes":"来自公开讨论和个体经验，差异很大"}}`

func defaultLLMReply(system, _ string) string {
	switch {
	case strings.Contains(system, "决策澄清助手"):
		return clarifyJSON
	case strings.Contains(system, "证据整理器"):
		return selectionJSON
	case strings.Contains(system, "三年后的自己"):
		return simJSON(1)
	default:
		return "{}"
	}
}

func simJSON(round int) string {
	var reply string
	switch round {
	case 2:
		reply = "你还在权衡，说明你已经感觉到闲置不是小问题。清理和耗材更换也会持续占时间 [2]。我不替你下结论，但如果你三个月内用不上，这件事就不值得现在做。"
	case 3:
		reply = "三轮聊到这里，我不替你做决定。真正麻烦的是买回来用不了几次就闲置 [1]。如果最坏的结果你能接住，就去做；接不住，就先补退出方案。至少今晚，把预算上限和止损时间写下来。"
	default:
		reply = "你先别急着买。我后来发现，真正麻烦的不是下单，而是买回来用不了几次就闲置 [1]。如果三个月内你确实用不上，就先别买，把省下的钱留作缓冲。等一周再决定，也比买回来吃灰强。"
	}
	data, _ := json.Marshal(map[string]any{"reply": reply, "citations": []int{1}})
	return string(data)
}

func newService(t *testing.T, store *fakeStore, cache *fakeCache, llm *fakeLLM, zhihuClient *zhihu.Client) *Service {
	t.Helper()
	deps := Deps{
		Store:             store,
		Cache:             cache,
		Zhihu:             zhihuClient,
		DeepSeekBaseURL:   llm.server.URL,
		DeepSeekModel:     "deepseek-chat",
		DeepSeekKey:       "sk-test-secret",
		AllowDemoFallback: true,
	}
	return New(deps)
}

func testDecision(text string) *model.Decision {
	return &model.Decision{ID: "dec-1", DecisionText: text, Status: model.DecisionClarifying}
}

func sampleCards() []model.EvidenceCard {
	return []model.EvidenceCard{
		{N: 1, ContentID: "c1", Title: "买回来就吃灰", URL: "https://www.zhihu.com/question/1/answer/1", SourceType: "zhihu", Summary: "有用户说买回来两周就闲置，转手折价不少。", Year: 2024, Votes: 300, ContentText: "有用户说买回来两周就闲置，转手折价不少。"},
		{N: 2, ContentID: "c2", Title: "维护清理麻烦", URL: "https://www.zhihu.com/question/2/answer/2", SourceType: "zhihu", Summary: "清理和耗材更换比想象中费时间。", Year: 2025, Votes: 200, ContentText: "清理和耗材更换比想象中费时间。"},
		{N: 3, ContentID: "c3", Title: "预算超支", URL: "https://www.zhihu.com/question/3/answer/3", SourceType: "global", Summary: "配件和维修让总成本超出预算。", Year: 2026, Votes: 100, ContentText: "配件和维修让总成本超出预算。"},
	}
}

type capturedEvents struct {
	names   []string
	dataset []model.DatasetStats
	cards   []model.EvidenceCard
	points  []model.RegretPoint
	cost    model.ExitCost
	stages  []stageEvent
}

func captureEvents() (func(string, any), *capturedEvents) {
	captured := &capturedEvents{}
	return func(name string, data any) {
		captured.names = append(captured.names, name)
		switch name {
		case "dataset":
			if value, ok := data.(model.DatasetStats); ok {
				captured.dataset = append(captured.dataset, value)
			}
		case "evidence":
			if value, ok := data.(evidenceEvent); ok {
				captured.cards = value.Cards
			}
		case "regret":
			if value, ok := data.(regretEvent); ok {
				captured.points = value.Points
			}
		case "exit_cost":
			if value, ok := data.(model.ExitCost); ok {
				captured.cost = value
			}
		case "stage":
			if value, ok := data.(stageEvent); ok {
				captured.stages = append(captured.stages, value)
			}
		}
	}, captured
}

func eventIndex(captured *capturedEvents, name string) int {
	for index, event := range captured.names {
		if event == name {
			return index
		}
	}
	return -1
}

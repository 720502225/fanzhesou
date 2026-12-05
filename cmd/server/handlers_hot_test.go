package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"fanzhesou/internal/model"
	"fanzhesou/internal/zhihu"
)

const hotListPath = "/api/v1/content/hot_list"

// realHotTitles are verbatim titles observed from a real hot_list response. The
// news-heavy list must not leak macro politics, hard news or celebrity gossip
// into the personal decision pool.
var realHotTitles = []string{
	"怎样看待腾讯向员工致歉，取消对外部模型额度比例限制，承认前期调研不充分？",
	"小林制药保健品致数百人死亡、上千人肾损伤，暴露出哪些问题？跨境消费者被排除出赔偿名单，还能成功维权吗？",
	"如何看待特朗普称「中国在过去 4 年里建成了 11 座核电站，而美国在 40 年里才建成了一座」？",
	"DeepSeek 明确高危领域达标模型无充足安全缓冲证据将停止开源，落地难点有哪些？",
	"大批星二代依托父辈行业资源扎堆出道，观众真的会买账吗？",
}

var decisionHotTitles = []string{
	"预算 5000 元，扫地机器人和洗地机怎么选？",
	"28 岁要不要辞职去读研？",
	"晚上跑步要不要买双专业跑鞋？",
}

func fixtureHotServer(t *testing.T, titles []string) *httptest.Server {
	t.Helper()
	items := make([]map[string]any, 0, len(titles))
	for i, title := range titles {
		items = append(items, map[string]any{
			"Title":   title,
			"Url":     fmt.Sprintf("https://www.zhihu.com/question/9000000000000000%02d", i),
			"Summary": "fixture summary",
		})
	}
	payload, err := json.Marshal(map[string]any{
		"Code": 0, "Message": "success",
		"Data": map[string]any{"Total": len(items), "Items": items},
	})
	if err != nil {
		t.Fatalf("marshal fixture: %v", err)
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != hotListPath {
			t.Errorf("unexpected upstream path %q", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(payload)
	}))
}

func fixtureZhihuClient(serverURL string) *zhihu.Client {
	return zhihu.New(zhihu.Options{AccessSecret: "test-secret", BaseURL: serverURL})
}

func TestStrictPersonalHotSignalTable(t *testing.T) {
	accept := []struct {
		title    string
		category string
	}{
		{"预算 5000 元，扫地机器人和洗地机怎么选？", categoryPurchase},
		{"28 岁要不要辞职去读研？", categoryCareer},
		{"年付会员真的比月付划算吗？", categoryPurchase},
		{"第一次租房，有哪些避坑经验？", categoryLife},
		{"新能源车降价，现在值得入手吗？", categoryPurchase},
		{"被裁员后要不要接受降薪 offer？", categoryCareer},
		{"要不要跟风换 AI 编程工具？", categoryTech},
		{"要不要为了通勤搬家？", categoryLife},
	}
	for _, testCase := range accept {
		t.Run("accept:"+testCase.title, func(t *testing.T) {
			category, hint, ok := strictPersonalHotSignal(testCase.title)
			if !ok {
				t.Fatalf("expected a personal decision card: %q", testCase.title)
			}
			if category != testCase.category {
				t.Fatalf("category = %q, want %q", category, testCase.category)
			}
			if hint == "" {
				t.Fatalf("hint is empty for %q", testCase.title)
			}
		})
	}

	reject := append([]string{
		"",
		"年轻人为什么不愿结婚",
		"如何看待年轻人开始反向消费？",
		"怎样看待腾讯向员工致歉，取消对外部模型额度比例限制？",
		"和美国相比，中国制造业的优势在哪里？",
		"某明星塌房后首次回应",
	}, realHotTitles...)
	for _, title := range reject {
		t.Run("reject:"+title, func(t *testing.T) {
			if category, hint, ok := strictPersonalHotSignal(title); ok {
				t.Fatalf("non-personal title accepted (%s / %s): %q", category, hint, title)
			}
		})
	}
}

func TestHotDecisionsCuratedFourCategories(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	w := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/hot-decisions"})
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	var resp hotResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json: %v body=%s", err, w.Body.String())
	}
	if len(resp.Items) < hotPoolMin || len(resp.Items) > hotPoolMax {
		t.Fatalf("items = %d, want %d..%d", len(resp.Items), hotPoolMin, hotPoolMax)
	}
	categories := map[string]int{}
	kinds := map[string]int{}
	for _, item := range resp.Items {
		kinds[item.Kind]++
		categories[item.Category]++
		if !strings.HasPrefix(item.URL, "https://www.zhihu.com/search") {
			t.Errorf("curated URL = %q, want a real Zhihu search URL", item.URL)
		}
		if item.Title == "" || item.Summary == "" || item.ID == "" {
			t.Errorf("incomplete curated card: %+v", item)
		}
		if item.DecisionHint == "" || item.Hint == "" || item.Hint != item.DecisionHint {
			t.Errorf("hint fields mismatch: %+v", item)
		}
	}
	for _, category := range hotCategoryOrder() {
		if categories[category] == 0 {
			t.Errorf("missing category %q from the home pool: %v", category, categories)
		}
	}
	if kinds["hot"] != 4 || kinds["evergreen"] != 3 {
		t.Errorf("curated kinds = hot:%d evergreen:%d, want 4/3", kinds["hot"], kinds["evergreen"])
	}
	if !resp.Degraded {
		t.Error("curated-only pool with no live signal must be degraded=true")
	}
	if resp.Cached {
		t.Error("first call must not be cached")
	}

	w2 := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/hot-decisions"})
	var resp2 hotResponse
	if err := json.Unmarshal(w2.Body.Bytes(), &resp2); err != nil {
		t.Fatalf("json2: %v", err)
	}
	if !resp2.Cached {
		t.Fatal("second hot-decisions call must be served from cache")
	}
	if !resp2.Degraded {
		t.Fatal("cached degraded state must be preserved")
	}
	if len(resp2.Items) != len(resp.Items) {
		t.Fatalf("cached items = %d, want %d", len(resp2.Items), len(resp.Items))
	}
}

func TestHotDecisionsPinsRealFeedbackTopics(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	ctx := context.Background()
	feed := []struct {
		topic   string
		summary string
	}{
		{"扫地机器人", "买回来三个月就闲置，清洁比想象中费时间。"},
		{"扫地机器人", "耗材一年花了六百多，滚刷还要另买。"},
		{"辞职读研", "辞职后收入断档，比预期更难熬。"},
		{"租房养猫", "房东不让养猫，押金还扣了。"},
	}
	for _, item := range feed {
		if err := env.store.AddFeedback(ctx, &model.Feedback{
			Topic:           item.topic,
			DecisionSummary: item.topic + " 的真实决定",
			Verdict:         "regret_heavy",
			ComplaintText:   item.summary,
			Source:          "public",
		}); err != nil {
			t.Fatalf("seed feedback: %v", err)
		}
	}

	w := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/hot-decisions"})
	var resp hotResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json: %v", err)
	}
	pins := make([]hotItem, 0, hotPinsMax)
	for _, item := range resp.Items {
		if item.Kind == "feedback" {
			pins = append(pins, item)
		}
	}
	if len(pins) == 0 || len(pins) > hotPinsMax {
		t.Fatalf("feedback pins = %d, want 1..%d: %+v", len(pins), hotPinsMax, resp.Items)
	}
	top := pins[0]
	if !strings.Contains(top.Title, "扫地机器人") {
		t.Fatalf("most frequent feedback topic must be pinned first, got %q", top.Title)
	}
	if !strings.Contains(top.Hint, "2 条") && !strings.Contains(top.DecisionHint, "2 条") {
		t.Errorf("pin hint should mention the real feedback count: %+v", top)
	}
	if !strings.HasPrefix(top.URL, "https://www.zhihu.com/search") {
		t.Errorf("pin URL = %q, want a real Zhihu search URL", top.URL)
	}
	if top.Category != categoryFeedback {
		t.Errorf("pin category = %q, want the feedback lane", top.Category)
	}
	if top.Summary == "" {
		t.Errorf("pin summary must carry a real complaint excerpt: %+v", top)
	}
	if resp.Degraded {
		t.Error("pinned real feedback must not be degraded")
	}
	if len(resp.Items) < hotPoolMin || len(resp.Items) > hotPoolMax {
		t.Errorf("items = %d, want %d..%d", len(resp.Items), hotPoolMin, hotPoolMax)
	}
	categories := map[string]bool{}
	for _, item := range resp.Items {
		if item.Category != categoryFeedback {
			categories[item.Category] = true
		}
	}
	for _, category := range hotCategoryOrder() {
		if !categories[category] {
			t.Errorf("pins must not crowd out category %q: %+v", category, categories)
		}
	}
	seenTopics := map[string]bool{}
	for _, pin := range pins {
		if seenTopics[pin.Title] {
			t.Errorf("duplicate pinned topic: %q", pin.Title)
		}
		seenTopics[pin.Title] = true
	}
}

func TestHotDecisionsStrictlyFiltersNewsHeavyHotList(t *testing.T) {
	titles := append([]string{realHotTitles[0], realHotTitles[3], "美国宣布加征关税"}, decisionHotTitles...)
	srv := fixtureHotServer(t, titles)
	defer srv.Close()
	env := newTestEnv(t, nil, nil, fixtureZhihuClient(srv.URL))

	w := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/hot-decisions"})
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
	}
	var resp hotResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json: %v", err)
	}
	live := 0
	for _, item := range resp.Items {
		if !strings.HasPrefix(item.URL, "https://www.zhihu.com/question/") {
			continue // curated category/evergreen card
		}
		live++
		if item.Kind != "hot" {
			t.Fatalf("live hot card kind = %q", item.Kind)
		}
		found := false
		for _, title := range decisionHotTitles {
			if item.Title == title {
				found = true
			}
		}
		if !found {
			t.Fatalf("non-decision hot title leaked into the pool: %q", item.Title)
		}
		if item.Category == "" || item.Hint == "" || item.DecisionHint != item.Hint {
			t.Fatalf("hot card framing incomplete: %+v", item)
		}
	}
	if live != 1 {
		t.Fatalf("live hot cards = %d, want 1 supplement slot (base pool is 7)", live)
	}
	for _, rejected := range []string{realHotTitles[0], realHotTitles[3], "美国宣布加征关税"} {
		for _, item := range resp.Items {
			if item.Title == rejected {
				t.Fatalf("news/macro title leaked into the pool: %q", rejected)
			}
		}
	}
	if resp.Degraded {
		t.Error("a live hot supplement must not be degraded")
	}
	if len(resp.Items) != hotPoolMax {
		t.Fatalf("items = %d, want %d with a live supplement", len(resp.Items), hotPoolMax)
	}
}

func TestHotDecisionsHardNewsOnlyIsDegradedButNeverEmpty(t *testing.T) {
	srv := fixtureHotServer(t, []string{realHotTitles[1], realHotTitles[4], "日本地震已致多人死亡"})
	defer srv.Close()
	env := newTestEnv(t, nil, nil, fixtureZhihuClient(srv.URL))

	w := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/hot-decisions"})
	var resp hotResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json: %v", err)
	}
	if len(resp.Items) < hotPoolMin || len(resp.Items) > hotPoolMax {
		t.Fatalf("items = %d, want %d..%d", len(resp.Items), hotPoolMin, hotPoolMax)
	}
	for _, item := range resp.Items {
		if strings.HasPrefix(item.URL, "https://www.zhihu.com/question/") {
			t.Fatalf("hard news/gossip must never become a live hot card: %+v", item)
		}
		if !strings.HasPrefix(item.URL, "https://") {
			t.Fatalf("unsafe URL %q", item.URL)
		}
	}
	for _, news := range []string{realHotTitles[1], realHotTitles[4], "日本地震已致多人死亡"} {
		for _, item := range resp.Items {
			if item.Title == news {
				t.Fatalf("hard news/gossip leaked into the pool: %q", news)
			}
		}
	}
	if !resp.Degraded {
		t.Fatal("no live personal signal must be degraded=true")
	}
}

func TestHotDecisionsCacheKeepsFilteredResult(t *testing.T) {
	srv := fixtureHotServer(t, append([]string{realHotTitles[0]}, decisionHotTitles...))
	defer srv.Close()
	env := newTestEnv(t, nil, nil, fixtureZhihuClient(srv.URL))

	_ = env.do(httpRequest{method: http.MethodGet, path: "/api/v1/hot-decisions"})
	w := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/hot-decisions"})
	var resp hotResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json: %v", err)
	}
	if !resp.Cached {
		t.Fatal("second call must be served from cache")
	}
	live := 0
	for _, item := range resp.Items {
		if item.Kind == "hot" && strings.HasPrefix(item.URL, "https://www.zhihu.com/question/") {
			live++
		}
	}
	if live != 1 {
		t.Fatalf("cached live hot cards = %d, want 1", live)
	}
}

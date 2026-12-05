package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"fanzhesou/internal/zhihu"
)

const hotListPath = "/api/v1/content/hot_list"

// realHotTitles are verbatim titles observed from a real hot_list response. The
// news-heavy list must still produce decision-framed cards without rewriting the
// real title or URL.
var realHotTitles = []string{
	"怎样看待腾讯向员工致歉，取消对外部模型额度比例限制，承认前期调研不充分？",
	"小林制药保健品致数百人死亡、上千人肾损伤，暴露出哪些问题？跨境消费者被排除出赔偿名单，还能成功维权吗？",
	"如何看待特朗普称「中国在过去 4 年里建成了 11 座核电站，而美国在 40 年里才建成了一座」？",
	"DeepSeek 明确高危领域达标模型无充足安全缓冲证据将停止开源，落地难点有哪些？",
	"大批星二代依托父辈行业资源扎堆出道，观众真的会买账吗？",
}

var hardNewsTitles = []string{
	"小林制药保健品致数百人死亡、上千人肾损伤，暴露出哪些问题？",
	"日本地震已致多人死亡",
	"某品牌手机发生爆炸事故",
	"某明星塌房后首次回应",
}

var decisionTitles = []string{
	"预算 5000 元，扫地机器人和洗地机怎么选？",
	"28 岁要不要辞职去读研？",
	"第一次租房，有哪些避坑经验？",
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

type expectedCard struct {
	title string
	hint  string
}

func TestDecisionHotSignalTable(t *testing.T) {
	accept := []expectedCard{
		// Explicit personal-decision wording.
		{"预算 5000 元，扫地机器人和洗地机怎么选？", "这类产品还值不值得买，先算清价格和退出成本"},
		{"28 岁要不要辞职去读研？", "要不要继续留/接这个 offer，先算清收入和退路"},
		{"年付会员真的比月付划算吗？", "这类产品还值不值得买，先算清价格和退出成本"},
		{"第一次租房，有哪些避坑经验？", "要不要为它改变生活，先算清通勤和现金流"},
		{"新能源车降价，现在值得入手吗？", "这类产品还值不值得买，先算清价格和退出成本"},
		{"被裁员后要不要接受降薪 offer？", "要不要继续留/接这个 offer，先算清收入和退路"},
		// Question-form news that fits a category gets a curated decision lens.
		{realHotTitles[0], "要不要把工作/业务交给 AI，先算替代与维护成本"},
		{realHotTitles[2], "要不要调整你的行业或资产选择，先算清周期风险"},
		{realHotTitles[3], "要不要把工作/业务交给 AI，先算替代与维护成本"},
		{"年轻人为什么不愿结婚？", "要不要为它改变生活，先算清通勤和现金流"},
		{"如何看待年轻人开始反向消费？", "这类产品还值不值得买，先算清价格和退出成本"},
	}
	for _, tc := range accept {
		t.Run("accept:"+tc.title, func(t *testing.T) {
			hint, ok := decisionHotSignal(tc.title)
			if !ok {
				t.Fatalf("expected a decision-framed hot card, got rejected: %q", tc.title)
			}
			if hint != tc.hint {
				t.Fatalf("hint = %q, want %q", hint, tc.hint)
			}
		})
	}

	reject := []string{
		"",
		realHotTitles[1], // 小林制药: deaths are hard news
		realHotTitles[4], // 星二代: celebrity gossip
		"公司年会抽奖，大家都中了什么？",
		"年轻人为什么不愿结婚", // not question form and no choice wording
		"日本地震已致多人死亡",
		"日本地震后要不要捐款？", // hard news beats a strong phrase
		"某品牌手机发生爆炸事故",
		"某明星塌房后首次回应",
	}
	for _, title := range reject {
		t.Run("reject:"+title, func(t *testing.T) {
			if hint, ok := decisionHotSignal(title); ok {
				t.Fatalf("hard news/gossip/uncategorised title accepted with hint %q: %q", hint, title)
			}
		})
	}
}

func TestHotHandlerFramesNewsHeavyHotList(t *testing.T) {
	srv := fixtureHotServer(t, realHotTitles)
	defer srv.Close()
	env := newTestEnv(t, nil, nil, fixtureZhihuClient(srv.URL))

	w := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/hot-decisions"})
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	var resp hotResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json: %v", err)
	}

	hot := 0
	evergreen := 0
	foundTitles := map[string]string{}
	for _, item := range resp.Items {
		switch item.Kind {
		case "hot":
			hot++
			foundTitles[item.Title] = item.DecisionHint
			if !strings.HasPrefix(item.URL, "https://www.zhihu.com/question/") {
				t.Fatalf("hot card must keep the real hot URL, got %q", item.URL)
			}
			if item.DecisionHint == "" {
				t.Fatalf("hot card %q missing decision_hint", item.Title)
			}
		case "evergreen":
			evergreen++
		}
	}
	if hot != 3 {
		t.Fatalf("hot decision cards = %d, want 3 (titles=%v)", hot, foundTitles)
	}
	// Real titles are preserved verbatim; only the hint is curated.
	wantTitles := map[string]string{
		realHotTitles[0]: "要不要把工作/业务交给 AI，先算替代与维护成本",
		realHotTitles[2]: "要不要调整你的行业或资产选择，先算清周期风险",
		realHotTitles[3]: "要不要把工作/业务交给 AI，先算替代与维护成本",
	}
	for title, wantHint := range wantTitles {
		gotHint, ok := foundTitles[title]
		if !ok {
			t.Fatalf("missing real hot title %q", title)
		}
		if gotHint != wantHint {
			t.Fatalf("hint for %q = %q, want %q", title, gotHint, wantHint)
		}
	}
	for _, rejected := range []string{realHotTitles[1], realHotTitles[4]} {
		if _, ok := foundTitles[rejected]; ok {
			t.Fatalf("hard news/gossip leaked into hot cards: %q", rejected)
		}
	}
	if evergreen != 3 {
		t.Fatalf("evergreen = %d, want 3", evergreen)
	}
	if resp.Degraded {
		t.Fatal("3 decision-framed hot cards must not be degraded")
	}
}

func TestHotHandlerHardNewsOnlyIsDegraded(t *testing.T) {
	srv := fixtureHotServer(t, hardNewsTitles)
	defer srv.Close()
	env := newTestEnv(t, nil, nil, fixtureZhihuClient(srv.URL))

	w := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/hot-decisions"})
	var resp hotResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json: %v", err)
	}
	if len(resp.Items) != 3 {
		t.Fatalf("items = %d, want 3 evergreen only", len(resp.Items))
	}
	for _, item := range resp.Items {
		if item.Kind != "evergreen" {
			t.Fatalf("hard-news-only hot list must return only evergreen, got %+v", item)
		}
	}
	if !resp.Degraded {
		t.Fatal("hard-news-only hot list must be degraded=true")
	}
}

func TestHotHandlerPartialDecisionCardsDegraded(t *testing.T) {
	// Two frameable hot items plus hard news: keep both real cards, top up with
	// evergreen, and stay honest that the hot section is incomplete.
	titles := []string{realHotTitles[0], realHotTitles[3], hardNewsTitles[1], hardNewsTitles[2]}
	srv := fixtureHotServer(t, titles)
	defer srv.Close()
	env := newTestEnv(t, nil, nil, fixtureZhihuClient(srv.URL))

	w := env.do(httpRequest{method: http.MethodGet, path: "/api/v1/hot-decisions"})
	var resp hotResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json: %v", err)
	}
	hot, evergreen := 0, 0
	for _, item := range resp.Items {
		switch item.Kind {
		case "hot":
			hot++
		case "evergreen":
			evergreen++
		}
	}
	if hot != 2 || evergreen != 3 {
		t.Fatalf("hot/evergreen = %d/%d, want 2/3", hot, evergreen)
	}
	if !resp.Degraded {
		t.Fatal("fewer than 3 hot decision cards must be degraded=true")
	}
}

func TestHotHandlerCachesFilteredResult(t *testing.T) {
	srv := fixtureHotServer(t, realHotTitles)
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
	hot := 0
	for _, item := range resp.Items {
		if item.Kind == "hot" {
			hot++
		}
	}
	if hot != 3 {
		t.Fatalf("cached filter result hot cards = %d, want 3", hot)
	}
}

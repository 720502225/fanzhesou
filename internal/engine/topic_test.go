package engine

import (
	"testing"

	"fanzhesou/internal/zhihu"
)

func TestDeriveTopicKeepsProductNotBudgetClause(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{"4000元预算，想买一台全能扫地机器人，家里有猫", "扫地机器人"},
		{"预算4000，想买一台扫地机器人", "扫地机器人"},
		{"想买一台全能扫地机器人，预算3000，租房", "扫地机器人"},
		{"4000元预算，想买一台空调", "空调"},
		{"该不该辞职去读研", "辞职去读研"},
		{"要不要买一台咖啡机", "咖啡机"},
		{"要不要买一台扫拖一体机", "扫地机器人"},
		{"预算 8000，想玩明年发售的 GTA6，现在换 RTX 5070 还是等 A 卡？", "显卡"},
		{"想买N卡还是A卡，主要玩GTA6", "显卡"},
		{"N 卡还是 A 卡，哪个更值", "显卡"},
		{"4000元预算", "这个决定"},
		{"家里有猫", "这个决定"},
	}
	for _, testCase := range cases {
		if got := deriveTopic(testCase.text); got != testCase.want {
			t.Errorf("deriveTopic(%q) = %q, want %q", testCase.text, got, testCase.want)
		}
	}
}

func TestRelevanceRequiresProductKeywordNotBigramNoise(t *testing.T) {
	// The old filter accepted this because "机器" is a bigram of "扫地机器人".
	airConditioner := "4000元预算空调推荐，机器安静，制冷快。"
	if textMatchesTopic(airConditioner, "扫地机器人") {
		t.Fatal("air-conditioner text matched 扫地机器人 via the 机器 bigram")
	}
	if textMatchesTopic("空调和机器怎么选", "扫地机器人") {
		t.Fatal("air-conditioner comparison matched 扫地机器人")
	}
	if !textMatchesTopic("扫地机器人 买后后悔踩坑", "扫地机器人") {
		t.Fatal("exact product title should match")
	}
	if !textMatchesTopic("扫拖一体机 用起来怎么样", "扫地机器人") {
		t.Fatal("product alias should match")
	}
	if !textMatchesTopic("扫地机 维护成本", "扫地机器人") {
		t.Fatal("short product alias should match")
	}
	if relevanceScore(fakeItemForRelevance("4000元空调", airConditioner), "扫地机器人", false) != 0 {
		t.Fatal("air-conditioner item should score zero for 扫地机器人")
	}
	if relevanceScore(fakeItemForRelevance("4000元空调推荐", "顺便提一句，扫地机器人也还行。"), "扫地机器人", false) != 0 {
		t.Fatal("air-conditioner title must be rejected even if the body mentions 扫地机器人")
	}
	if relevanceScore(fakeItemForRelevance("扫地机器人 真实体验", "用了一个月，清理麻烦。"), "扫地机器人", false) == 0 {
		t.Fatal("robot-vacuum card should be relevant")
	}
}

func TestGPURelevanceRejectsUnrelatedRegretPosts(t *testing.T) {
	unrelated := fakeItemForRelevance(
		"你的负债有多少? - 知乎",
		"2020年开始投资股市炒短线想挣快钱已经清仓亏损，后悔没有早点止损。",
	)
	if relevanceScore(unrelated, "显卡", false) != 0 {
		t.Fatal("unrelated regret post must not become GPU evidence")
	}
	gpu := fakeItemForRelevance(
		"RTX 5070 买后后悔，显存和光追才是坑",
		"为了 GTA6 提前换卡，结果发现 8G 显存根本不够用。",
	)
	if relevanceScore(gpu, "显卡", false) == 0 {
		t.Fatal("GPU post should pass the GPU relevance gate")
	}
}

func fakeItemForRelevance(title, text string) (item zhihu.Item) {
	item.Title = title
	item.CleanContentText = text
	return item
}

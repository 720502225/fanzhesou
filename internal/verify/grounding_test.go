package verify

import (
	"reflect"
	"testing"
)

func TestParseCitations(t *testing.T) {
	got := ParseCitations("先说结论 [1]，再看 [2] 和 [1]，最后 [9]。")
	want := []int{1, 2, 9}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseCitations = %v, want %v", got, want)
	}
	if got := ParseCitations("没有引用"); got != nil {
		t.Fatalf("ParseCitations without citations = %v", got)
	}
	if got := ParseCitations("全角 ［2］"); !reflect.DeepEqual(got, []int{2}) {
		t.Fatalf("ParseCitations fullwidth = %v", got)
	}
}

func TestInvalidCitations(t *testing.T) {
	got := InvalidCitations("引用 [1] [3] [0] [99]", 3)
	want := []int{0, 99}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("InvalidCitations = %v, want %v", got, want)
	}
	if got := InvalidCitations("引用 [0]", 3); !reflect.DeepEqual(got, []int{0}) {
		t.Fatalf("InvalidCitations zero = %v", got)
	}
}

func TestFabricatedURLs(t *testing.T) {
	allowed := []string{
		"https://www.zhihu.com/question/1/answer/2?utm_source=x",
		"https://example.com/article/3",
	}
	good := "见 https://zhihu.com/question/1/answer/2 和 https://example.com/article/3 。"
	if bad := FabricatedURLs(good, allowed); len(bad) != 0 {
		t.Fatalf("good URLs reported fabricated: %v", bad)
	}
	badText := "见 https://zhihu.com/question/1/answer/999 和 https://fake.example.com/x"
	bad := FabricatedURLs(badText, allowed)
	if len(bad) != 2 {
		t.Fatalf("FabricatedURLs = %v, want 2", bad)
	}
	if bad := FabricatedURLs("没有链接", allowed); len(bad) != 0 {
		t.Fatalf("no URL should not be fabricated: %v", bad)
	}
}

func TestNumericClaims(t *testing.T) {
	got := NumericClaims("2024 年花了 3000 元，用了 6 个月，省了 3-6 个月，续航 12%，赞 123。")
	want := []string{"2024年", "3000元", "6个月", "3-6个月", "12%", "123"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("NumericClaims = %v, want %v", got, want)
	}
	if got := NumericClaims("引用 [1] 和链接 https://example.com/2024/3000"); len(got) != 0 {
		t.Fatalf("citations/URL digits should be ignored: %v", got)
	}
}

func TestFabricatedNumbers(t *testing.T) {
	corpus := "2024年发布，价格3000元，使用6个月，平均退出成本约1200元，3-6个月，12%，123"
	if bad := FabricatedNumbers("2024 年花 3000 元，用了 6 个月，省 3-6 个月，续航 12%。", corpus); len(bad) != 0 {
		t.Fatalf("supported numbers reported fabricated: %v", bad)
	}
	bad := FabricatedNumbers("2025 年花了 5000 元，用了 9 个月。", corpus)
	if len(bad) != 3 {
		t.Fatalf("FabricatedNumbers = %v, want 3", bad)
	}
	if got := FabricatedNumbers("引用 [1] 没有数字。", corpus); len(got) != 0 {
		t.Fatalf("citation is not a numeric claim: %v", got)
	}
}

func TestGroundedText(t *testing.T) {
	allowed := []string{"https://example.com/a"}
	corpus := "2024年，价格3000元，使用6个月，来源 https://example.com/a"
	if ok, reason := GroundedText("2024 年价格 3000 元，用了 6 个月 [1]。", 2, allowed, corpus); !ok {
		t.Fatalf("GroundedText good text failed: %s", reason)
	}
	if ok, reason := GroundedText("这方案很稳 [1]。", 2, allowed, corpus); ok || reason != "anti_slop" {
		t.Fatalf("GroundedText slop = %v, %q", ok, reason)
	}
	if ok, reason := GroundedText("价格 5000 元 [1]。", 2, allowed, corpus); ok || reason != "fabricated_number" {
		t.Fatalf("GroundedText fabricated number = %v, %q", ok, reason)
	}
	if ok, reason := GroundedText("见 https://fake.example/x [1]。", 2, allowed, corpus); ok || reason != "fabricated_url" {
		t.Fatalf("GroundedText fabricated URL = %v, %q", ok, reason)
	}
	if ok, reason := GroundedText("引用 [9]。", 2, allowed, corpus); ok || reason != "citation_out_of_range" {
		t.Fatalf("GroundedText bad citation = %v, %q", ok, reason)
	}
}

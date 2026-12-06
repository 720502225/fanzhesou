package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"fanzhesou/internal/model"
	"fanzhesou/internal/search"
)

// TestCompareRepairCapsSupplementSearchesAtTwo drives the repair directly with
// three missing compare options and a fake Zhihu that only ever returns one
// unrelated source. At most two supplement queries may reach Zhihu; the third
// side is skipped with an explicit reason and the call still fails closed.
func TestCompareRepairCapsSupplementSearchesAtTwo(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	zhihuFake.setCustom([]map[string]any{
		fakeZhihuItem("a-1", "A卡 掉驱动 后悔 真实体验", "https://www.zhihu.com/question/1001/answer/1", 2026, 500, "A卡更新驱动后黑屏，折腾了两天。"),
	})
	llm := newFakeLLM(t, func(system, user string) string {
		if strings.Contains(system, "补判立场判定器") {
			return stancePickedJSON()
		}
		return defaultLLMReply(system, user)
	})
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	plan := QueryPlan{
		Mode:       "compare",
		CoreEntity: "设备",
		Options: []PlanOption{
			{Label: "A卡", Expanded: "AMD Radeon 显卡", Queries: []string{"A卡 掉驱动 后悔", "A卡 光追 画质 后悔"}},
			{Label: "N卡", Expanded: "英伟达 NVIDIA RTX 显卡", Queries: []string{"N卡 显存不够 后悔", "N卡 供电 返厂 后悔"}},
			{Label: "Mac", Expanded: "Mac 电脑", Queries: []string{"Mac 后悔 吐槽", "Mac 缺点 真实体验"}},
		},
	}
	raw := search.BuildAtomicPool([]search.Candidate{{
		ContentID: "a-1", Option: "A卡", Title: "A卡真实记录", URL: "https://example.test/a", SourceKind: "zhihu_argument", FromZhihu: true,
		Body:      "A卡更新驱动后黑屏，折腾了两天。",
		Sentences: []search.SplitSentence{{ID: "S1", Text: "A卡更新驱动后黑屏，折腾了两天。"}},
	}})
	first := emptySearchResult("dec-1", time.Now())
	first.Mode = "compare"
	outcome := retrievalOutcomeV04{hasZhihu: true, zhihuSearchCalls: 6}
	repair, err := svc.repairCompareCoverage(context.Background(), &model.Decision{ID: "dec-1", DecisionText: "买A卡、N卡还是Mac"}, plan, "", raw, raw, level1Result{}, model.VerificationStats{}, first, time.Now(), outcome, 0, false)
	if !errors.Is(err, ErrCompareCoverage) {
		t.Fatalf("repair error = %v, want ErrCompareCoverage", err)
	}
	if repair.report.SearchCalls != 2 {
		t.Fatalf("supplement search calls = %d, want at most/at exactly 2", repair.report.SearchCalls)
	}
	if len(repair.report.Queries) != 2 {
		t.Fatalf("supplement queries = %v, want 2", repair.report.Queries)
	}
	if got := zhihuFake.callCount(); got != 2 {
		t.Fatalf("fake Zhihu calls = %d, want 2 (third missing side must be skipped)", got)
	}
	skipped := strings.Join(repair.report.Skipped, " ")
	if !strings.Contains(skipped, "上限") {
		t.Fatalf("repair report does not record the cap skip: %v", repair.report.Skipped)
	}
}

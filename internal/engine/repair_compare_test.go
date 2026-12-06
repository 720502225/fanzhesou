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

// TestCompareRepairPoolIDsDoNotCollide reproduces the live P0-R2 failure: the
// first-pass pool has A卡 P1_S1 and the supplement BuildAtomicPool would also
// start at P1_S1 for its N卡 sentence. Without a per-round prefix, the combined
// pool's last copy overwrote the first, so the A卡 point cited the N卡 quote.
// The repair must namespace supplement IDs (R1…), keep both cards, and keep every
// point's citation on its own side's original sentence.
func TestCompareRepairPoolIDsDoNotCollide(t *testing.T) {
	cache := newFakeCache()
	zhihuFake := newFakeZhihu(t)
	zhihuFake.setCustom([]map[string]any{
		fakeZhihuItem("n-1", "N卡 12VHPWR 供电 售后 后悔", "https://www.zhihu.com/question/2001/answer/1", 2026, 460, "N卡 12VHPWR 接口烧了，售后扯皮很久，后悔没早查。"),
	})
	llm := newFakeLLM(t, func(system, user string) string {
		if strings.Contains(system, "补判立场判定器") {
			rows := stancePromptRows(user)
			picks := make([]testStancePick, 0, len(rows))
			for _, row := range rows {
				picks = append(picks, testStancePick{ID: row.ID, Stance: stanceMajorNeg, Option: "N卡"})
			}
			return stancePickedJSON(picks...)
		}
		return defaultLLMReply(system, user)
	})
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	plan := v04TestComparePlan()
	aText := "A卡更新驱动后黑屏，折腾了两天。"
	nText := "N卡 12VHPWR 接口烧了，售后扯皮很久，后悔没早查。"
	aPool := search.BuildAtomicPool([]search.Candidate{{
		ContentID: "a-1", Option: "A卡", Title: "A卡真实记录", URL: "https://example.test/a", SourceKind: "zhihu_argument", FromZhihu: true,
		Body:      aText,
		Sentences: []search.SplitSentence{{ID: "S1", Text: aText}},
	}})
	if len(aPool) != 1 || aPool[0].ID != "P1_S1" {
		t.Fatalf("first-pass pool = %+v, want one P1_S1 sentence", aPool)
	}
	first := model.SearchResult{
		Mode: "compare",
		Evidence: []model.EvidenceCard{{
			N: 1, EvidenceID: "P1_S1", SourceID: "P1", Option: "A卡",
			Quote: aText, ContentText: aText, Title: "A卡真实记录",
		}},
		RegretPoints: []model.RegretPoint{{
			ID: "p1", Option: "A卡", Title: "驱动代价", Detail: aText,
			Citations: []int{1}, EvidenceIDs: []string{"P1_S1"},
		}},
	}
	accepted := level1Result{Points: []generatedPoint{{
		ID: "p1", Option: "A卡", Title: "驱动代价", Detail: aText,
		EvidenceIDs: []string{"P1_S1"}, SupportReason: "原句", UserMatch: "hit", MatchReason: "r",
	}}}
	outcome := retrievalOutcomeV04{hasZhihu: true, zhihuSearchCalls: 4}
	repair, err := svc.repairCompareCoverage(context.Background(), &model.Decision{ID: "dec-1", DecisionText: "买A卡还是N卡"}, plan, "", aPool, aPool, accepted, model.VerificationStats{}, first, time.Now(), outcome, 0, false)
	if err != nil {
		t.Fatalf("repair: %v", err)
	}
	// Every card must carry its own side's verbatim quote, and no two cards may
	// share an evidence id.
	seenIDs := map[string]bool{}
	for _, card := range repair.result.Evidence {
		if seenIDs[card.EvidenceID] {
			t.Fatalf("duplicate evidence id %s after repair: %+v", card.EvidenceID, repair.result.Evidence)
		}
		seenIDs[card.EvidenceID] = true
		switch card.Option {
		case "A卡":
			if card.Quote != aText || !strings.Contains(card.ContentText, aText) {
				t.Fatalf("A卡 card quote/source mismatch: %+v", card)
			}
		case "N卡":
			if card.Quote != nText || !strings.Contains(card.ContentText, nText) {
				t.Fatalf("N卡 card quote/source mismatch: %+v", card)
			}
		default:
			t.Fatalf("card without a compare option: %+v", card)
		}
	}
	byN := map[int]model.EvidenceCard{}
	for _, card := range repair.result.Evidence {
		byN[card.N] = card
	}
	if len(byN) != 2 {
		t.Fatalf("cards = %+v, want one A卡 + one N卡", repair.result.Evidence)
	}
	for _, point := range repair.result.RegretPoints {
		for _, n := range point.Citations {
			card, ok := byN[n]
			if !ok {
				t.Fatalf("point %s cites missing card %d", point.ID, n)
			}
			if card.Option != point.Option {
				t.Fatalf("point %s (%s) cites card %d (%s): cross-side citation", point.ID, point.Option, n, card.Option)
			}
		}
	}
}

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

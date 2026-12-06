package engine

// Zero-billable tests for the v0.6 batched stance gate: the 197-sentence pool
// that overflowed max_tokens in v0.5 is split into bounded concurrent batches,
// every sentence is judged, a failed batch is retried once and then reported as
// missing instead of silently shrinking the judgment, and the trace records one
// entry per batch.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"fanzhesou/internal/gateway"
	"fanzhesou/internal/model"
	"fanzhesou/internal/search"
	"fanzhesou/internal/trace"
)

// stanceFakeProvider is a fake gateway.Provider for tests that need to control
// the finish reason, the per-call reply and the observed concurrency.
type stanceFakeProvider struct {
	mu       sync.Mutex
	calls    int
	users    []string
	reply    func(callIndex int, system, user string) (content, finishReason string)
	delay    time.Duration
	inFlight int32
	peak     int32

	// overlap makes the first `overlap` concurrent calls wait for each other, so
	// a test can prove the gate really runs batches concurrently. A 2s fallback
	// keeps a serial implementation slow instead of hung.
	overlap     int
	arrived     int32
	overlapCh   chan struct{}
	overlapOnce sync.Once
}

func (p *stanceFakeProvider) Analyze(ctx context.Context, key, system, user string) (gateway.AnalysisResponse, gateway.Usage, error) {
	current := atomic.AddInt32(&p.inFlight, 1)
	for {
		highest := atomic.LoadInt32(&p.peak)
		if current <= highest || atomic.CompareAndSwapInt32(&p.peak, highest, current) {
			break
		}
	}
	defer atomic.AddInt32(&p.inFlight, -1)
	if p.overlap > 0 {
		if int(atomic.AddInt32(&p.arrived, 1)) >= p.overlap {
			p.overlapOnce.Do(func() { close(p.overlapCh) })
		}
		select {
		case <-p.overlapCh:
		case <-time.After(2 * time.Second):
		}
	}
	p.mu.Lock()
	p.calls++
	index := p.calls
	p.users = append(p.users, user)
	p.mu.Unlock()
	if p.delay > 0 {
		time.Sleep(p.delay)
	}
	content, finish := p.reply(index, system, user)
	return gateway.AnalysisResponse{Content: content, Model: "fake", FinishReason: finish}, gateway.Usage{}, nil
}

func (p *stanceFakeProvider) Stream(context.Context, string, string, string) (gateway.StreamReader, error) {
	return nil, errors.New("stance fake provider has no stream")
}

func (p *stanceFakeProvider) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func (p *stanceFakeProvider) prompts() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.users...)
}

func (p *stanceFakeProvider) peakConcurrency() int {
	return int(atomic.LoadInt32(&p.peak))
}

func newStanceProviderService(t *testing.T, reply func(callIndex int, system, user string) (content, finishReason string)) (*Service, *stanceFakeProvider) {
	t.Helper()
	provider := &stanceFakeProvider{reply: reply}
	// The provider is injected, so the service needs no DeepSeek key.
	return New(Deps{Provider: provider}), provider
}

// stancePickedRowsReply picks every row of the prompt with the stance chosen by
// stanceFor, which is exactly the "all sentences covered, picks only" answer the
// v0.6 contract expects.
func stancePickedRowsReply(user string, stanceFor func(row testStanceRow) string) string {
	rows := stancePromptRows(user)
	picks := make([]testStancePick, 0, len(rows))
	for _, row := range rows {
		picks = append(picks, testStancePick{ID: row.ID, Stance: stanceFor(row), Option: row.ExpectedOption})
	}
	return stancePickedJSON(picks...)
}

// stanceBulkPool builds `total` sentences spread over articles of ten sentences:
// enough to reproduce the 197-sentence v0.5 trace.
func stanceBulkPool(total int) []search.AtomicSentence {
	const perArticle = 10
	out := make([]search.AtomicSentence, 0, total)
	for article := 1; len(out) < total; article++ {
		for sentence := 1; sentence <= perArticle && len(out) < total; sentence++ {
			out = append(out, stanceTestSentence(
				fmt.Sprintf("P%d_S%d", article, sentence),
				"",
				fmt.Sprintf("真实使用记录 %d", article),
				fmt.Sprintf("第%d篇第%d句：买回来就后悔，维修一次要八百块。", article, sentence),
				1000-article,
			))
		}
	}
	return out
}

// stanceTraceContext installs a search trace collector so the test can read the
// stance_gate section without encoding the whole document.
func stanceTraceContext(t *testing.T) (context.Context, *searchTrace) {
	t.Helper()
	recorder := trace.New(trace.EndpointSearch, "dec-gate", true, t.TempDir())
	tr := newSearchTrace(recorder)
	return withSearchTrace(context.Background(), tr), tr
}

// TestSemanticGateBatchesLongPool is the v0.6 root-cause regression test: a
// 197-sentence pool that used to overflow one completion budget is judged in
// full by several bounded concurrent batches, missing_count is 0, each batch
// stays inside the article/sentence caps, every article is assessed, and the
// merge keeps REGRET-carrying articles first with at most one sentence each.
func TestSemanticGateBatchesLongPool(t *testing.T) {
	stanceIdentityShuffle(t)
	pool := stanceBulkPool(197)
	if len(pool) != 197 {
		t.Fatalf("fixture pool = %d sentences, want 197", len(pool))
	}

	service, provider := newStanceProviderService(t, func(callIndex int, system, user string) (string, string) {
		if !strings.Contains(system, "立场判定器") {
			return `{"picked":[]}`, "stop"
		}
		return stancePickedRowsReply(user, func(row testStanceRow) string {
			// The last article is the only REGRET carrier, so the merge must
			// rank it before every MAJOR_NEG article.
			if strings.HasPrefix(row.ID, "P20_") {
				return stanceRegret
			}
			return stanceMajorNeg
		}), "stop"
	})
	provider.overlap = 2
	provider.overlapCh = make(chan struct{})

	kept, stats, calls, err := service.gateSemanticPool(
		context.Background(), &model.Decision{DecisionText: "要不要买扫地机器人"}, stanceTestBuyPlan(), pool, "")
	if err != nil {
		t.Fatalf("gate returned error: %v", err)
	}
	const wantBatches = 7 // 18 full articles / 3 per batch = 6, plus P19+P20
	requireStanceStats(t, stats, stanceStats{
		Batches:      wantBatches,
		Judged:       197,
		Picked:       197,
		Regret:       1,
		Negative:     5,
		Rejected:     191,
		MissingCount: 0,
	})
	if calls != wantBatches || provider.callCount() != wantBatches {
		t.Fatalf("llm calls = %d/%d, want %d", calls, provider.callCount(), wantBatches)
	}
	if stats.Judged+stats.MissingCount != len(pool) {
		t.Fatalf("judged %d + missing %d != pool %d", stats.Judged, stats.MissingCount, len(pool))
	}
	if peak := provider.peakConcurrency(); peak < 2 || peak > stanceBatchConcurrency {
		t.Fatalf("observed batch concurrency = %d, want 2..%d", peak, stanceBatchConcurrency)
	}

	// Every sentence was covered exactly once, every batch stayed inside both
	// caps, and every article reached a batch.
	judgedIDs := map[string]bool{}
	articles := map[string]bool{}
	batches := 0
	for _, prompt := range provider.prompts() {
		rows := stancePromptRows(prompt)
		if len(rows) == 0 || len(rows) > stanceBatchMaxSentences {
			t.Fatalf("batch %d carried %d sentences, want 1..%d", batches, len(rows), stanceBatchMaxSentences)
		}
		articleIDs := stancePromptArticleIDs(prompt)
		if len(articleIDs) < 1 || len(articleIDs) > stanceBatchMaxArticles {
			t.Fatalf("batch %d carried %d articles, want 1..%d", batches, len(articleIDs), stanceBatchMaxArticles)
		}
		for _, row := range rows {
			if judgedIDs[row.ID] {
				t.Fatalf("sentence %s was judged twice", row.ID)
			}
			judgedIDs[row.ID] = true
		}
		for _, article := range articleIDs {
			articles[article] = true
		}
		batches++
	}
	if len(judgedIDs) != 197 {
		t.Fatalf("batches covered %d distinct sentences, want 197", len(judgedIDs))
	}
	if len(articles) != 20 {
		t.Fatalf("batches covered %d articles, want every one of the 20", len(articles))
	}
	for _, sentence := range pool {
		if !judgedIDs[sentence.ID] {
			t.Fatalf("sentence %s was never sent for judgment", sentence.ID)
		}
	}

	// REGRET-carrying article first, then at most one sentence per article.
	requireStanceIDs(t, kept, "P20_S1", "P1_S1", "P2_S1", "P3_S1", "P4_S1", "P5_S1")
	perArticle := map[string]int{}
	for _, sentence := range kept {
		perArticle[sentence.SourceKey]++
	}
	if len(perArticle) != 6 {
		t.Fatalf("kept %d articles, want %d", len(perArticle), stanceMaxArticles)
	}
	for key, count := range perArticle {
		if count != 1 {
			t.Fatalf("article %s kept %d sentences, want at most 1", key, count)
		}
	}
}

// TestSemanticGateRetriesFailedBatchOnce proves a call/JSON failure is retried
// once with the identical prompt, and a successful retry still reports a
// complete judgment (missing_count 0) with attempts=2 in the trace.
func TestSemanticGateRetriesFailedBatchOnce(t *testing.T) {
	stanceIdentityShuffle(t)
	pool := []search.AtomicSentence{
		stanceTestSentence("P1_S1", "", "真实记录", "买回来就后悔，维修要自己掏钱。", 500),
		stanceTestSentence("P1_S2", "", "真实记录", "耗材一年要六百多，比想象中贵。", 400),
	}
	service, provider := newStanceProviderService(t, func(callIndex int, system, user string) (string, string) {
		if callIndex == 1 {
			return "这不是 JSON，只是一段说明", "stop"
		}
		return stancePickedRowsReply(user, func(testStanceRow) string { return stanceRegret }), "stop"
	})
	ctx, tr := stanceTraceContext(t)

	kept, stats, calls, err := service.gateSemanticPool(ctx, &model.Decision{DecisionText: "要不要买扫地机器人"}, stanceTestBuyPlan(), pool, "")
	if err != nil {
		t.Fatalf("retry must recover the batch: %v", err)
	}
	requireStanceIDs(t, kept, "P1_S1", "P1_S2")
	requireStanceStats(t, stats, stanceStats{Batches: 1, Judged: 2, Picked: 2, Regret: 2, Rejected: 0, MissingCount: 0})
	if calls != 2 || provider.callCount() != 2 {
		t.Fatalf("llm calls = %d/%d, want 1 initial + 1 retry", calls, provider.callCount())
	}
	prompts := provider.prompts()
	if len(prompts) != 2 || prompts[0] != prompts[1] {
		t.Fatal("the retry must resend the identical batch prompt")
	}
	if len(tr.stance.Batches) != 1 {
		t.Fatalf("trace batches = %d, want 1", len(tr.stance.Batches))
	}
	batch := tr.stance.Batches[0]
	if batch.Attempts != 2 || batch.Error != "" || batch.Truncated || batch.SentenceCount != 2 {
		t.Fatalf("trace batch = %+v, want attempts=2/error=\"\"/truncated=false/sentences=2", batch)
	}
	if strings.Join(batch.ArticleIDs, ",") != "P1" {
		t.Fatalf("trace batch articles = %v, want [P1]", batch.ArticleIDs)
	}
	if strings.Join(batch.Picked, ",") != "P1_S1,P1_S2" {
		t.Fatalf("trace batch picked = %v, want both ids", batch.Picked)
	}
}

// TestSemanticGateReportsMissingAfterRetry is the honesty half of the batch
// contract: when one batch keeps failing after its retry, its sentences are
// reported as missing, the successful batches still contribute, and the gate
// does not claim a complete judgment.
func TestSemanticGateReportsMissingAfterRetry(t *testing.T) {
	stanceIdentityShuffle(t)
	pool := make([]search.AtomicSentence, 0, 8)
	for article := 1; article <= 4; article++ {
		for sentence := 1; sentence <= 2; sentence++ {
			pool = append(pool, stanceTestSentence(
				fmt.Sprintf("P%d_S%d", article, sentence), "", fmt.Sprintf("真实记录 %d", article),
				fmt.Sprintf("第%d篇第%d句：买回来就后悔，维修一次要八百块。", article, sentence), 100))
		}
	}
	service, provider := newStanceProviderService(t, func(callIndex int, system, user string) (string, string) {
		if strings.Contains(user, `"article":"P4"`) {
			return "这不是 JSON。", "stop"
		}
		return stancePickedRowsReply(user, func(testStanceRow) string { return stanceRegret }), "stop"
	})
	ctx, tr := stanceTraceContext(t)

	kept, stats, calls, err := service.gateSemanticPool(ctx, &model.Decision{DecisionText: "要不要买扫地机器人"}, stanceTestBuyPlan(), pool, "")
	if err != nil {
		t.Fatalf("a partial batch failure must not be an error: %v", err)
	}
	// Batch 0 carries P1..P3 (6 sentences), batch 1 carries P4 (2 sentences)
	// and fails twice. Three distinct articles survive, so the cap is one each.
	requireStanceIDs(t, kept, "P1_S1", "P2_S1", "P3_S1")
	requireStanceStats(t, stats, stanceStats{Batches: 2, Judged: 6, Picked: 6, Regret: 3, Rejected: 5, MissingCount: 2})
	if calls != 3 || provider.callCount() != 3 {
		t.Fatalf("llm calls = %d/%d, want 1 + 2 attempts", calls, provider.callCount())
	}
	if stats.Judged+stats.MissingCount != len(pool) {
		t.Fatalf("judged %d + missing %d != pool %d", stats.Judged, stats.MissingCount, len(pool))
	}
	if tr.stance.MissingCount != 2 || tr.stance.Stats.MissingCount != 2 {
		t.Fatalf("trace missing_count = %d/%d, want 2", tr.stance.MissingCount, tr.stance.Stats.MissingCount)
	}
	if len(tr.stance.Batches) != 2 {
		t.Fatalf("trace batches = %d, want 2", len(tr.stance.Batches))
	}
	if failed := tr.stance.Batches[1]; failed.Error == "" || failed.Attempts != 2 || failed.SentenceCount != 2 ||
		strings.Join(failed.ArticleIDs, ",") != "P4" || len(failed.Picked) != 0 {
		t.Fatalf("failed batch trace = %+v, want P4/2 sentences/2 attempts/error/no picks", failed)
	}
	missingReasons := 0
	for _, judgment := range tr.stance.Judgments {
		if judgment.Kept {
			continue
		}
		if strings.Contains(judgment.DropReason, "missing judgment") {
			missingReasons++
		}
	}
	if missingReasons != 2 {
		t.Fatalf("trace judgments with a missing-judgment reason = %d, want 2", missingReasons)
	}
}

// TestSemanticGateTruncatedBatchIsRetriedAndReported proves a max_tokens cut is
// not treated as a complete judgment: it is retried once, and a batch that is
// still truncated reports every sentence as missing and fails closed.
func TestSemanticGateTruncatedBatchIsRetriedAndReported(t *testing.T) {
	pool := []search.AtomicSentence{
		stanceTestSentence("P1_S1", "", "真实记录", "买回来就后悔，维修要自己掏钱。", 500),
		stanceTestSentence("P1_S2", "", "真实记录", "耗材一年要六百多，比想象中贵。", 400),
	}
	// Every attempt is cut off at max_tokens: the pass must fail closed.
	service, provider := newStanceProviderService(t, func(int, string, string) (string, string) {
		return `{"picked":[]}`, "length"
	})
	ctx, tr := stanceTraceContext(t)
	kept, stats, calls, err := service.gateSemanticPool(ctx, &model.Decision{DecisionText: "要不要买扫地机器人"}, stanceTestBuyPlan(), pool, "")
	if !errors.Is(err, errStanceBatchTruncated) {
		t.Fatalf("error = %v, want errStanceBatchTruncated", err)
	}
	if len(kept) != 0 {
		t.Fatalf("truncated pass kept %v", stanceIDs(kept))
	}
	requireStanceStats(t, stats, stanceStats{Batches: 1, Judged: 0, Picked: 0, Rejected: 2, MissingCount: 2})
	if calls != 2 || provider.callCount() != 2 {
		t.Fatalf("llm calls = %d/%d, want 1 initial + 1 retry", calls, provider.callCount())
	}
	if len(tr.stance.Batches) != 1 || !tr.stance.Batches[0].Truncated || tr.stance.Batches[0].Attempts != 2 {
		t.Fatalf("trace batch = %+v, want truncated with 2 attempts", tr.stance.Batches)
	}
	if !strings.Contains(tr.stance.Batches[0].Error, "truncated") {
		t.Fatalf("trace batch error = %q, want a truncation error", tr.stance.Batches[0].Error)
	}

	// First attempt truncated, retry usable: the batch succeeds and reports the
	// truncation for diagnostics without marking anything missing.
	retryService, retryProvider := newStanceProviderService(t, func(callIndex int, system, user string) (string, string) {
		if callIndex == 1 {
			return `{"picked":[]}`, "length"
		}
		return stancePickedRowsReply(user, func(testStanceRow) string { return stanceRegret }), "stop"
	})
	retryCtx, retryTrace := stanceTraceContext(t)
	kept, stats, calls, err = retryService.gateSemanticPool(retryCtx, &model.Decision{DecisionText: "要不要买扫地机器人"}, stanceTestBuyPlan(), pool, "")
	if err != nil {
		t.Fatalf("retry after truncation must recover: %v", err)
	}
	requireStanceIDs(t, kept, "P1_S1", "P1_S2")
	requireStanceStats(t, stats, stanceStats{Batches: 1, Judged: 2, Picked: 2, Regret: 2, Rejected: 0, MissingCount: 0})
	if calls != 2 || retryProvider.callCount() != 2 {
		t.Fatalf("retry llm calls = %d/%d, want 2", calls, retryProvider.callCount())
	}
	if !retryTrace.stance.Batches[0].Truncated || retryTrace.stance.Batches[0].Error != "" {
		t.Fatalf("recovered batch trace = %+v, want truncated=true/error=\"\"", retryTrace.stance.Batches[0])
	}
}

// TestSemanticGateSparsePoolAllowsTwoPerArticle keeps the diversity rule: fewer
// than three distinct articles with picks means an article may contribute two
// sentences, which is what stops a two-source pool from producing a lone card.
func TestSemanticGateSparsePoolAllowsTwoPerArticle(t *testing.T) {
	stanceIdentityShuffle(t)
	pool := []search.AtomicSentence{
		stanceTestSentence("P1_S1", "A卡", "A卡真实使用记录", "买回来就后悔，维修要自己掏钱。", 500),
		stanceTestSentence("P1_S2", "A卡", "A卡真实使用记录", "驱动掉了三次，等驱动等了一周。", 400),
		stanceTestSentence("P2_S1", "N卡", "N卡真实使用记录", "N卡的显存只有8G，跑新游戏容易爆显存。", 300),
		stanceTestSentence("P2_S2", "N卡", "N卡真实使用记录", "供电接口烧了，售后扯皮很久。", 200),
	}
	reply := stancePickedJSON(
		testStancePick{"P1_S1", stanceRegret, "A卡"},
		testStancePick{"P1_S2", stanceMajorNeg, "A卡"},
		testStancePick{"P2_S1", stanceRegret, "N卡"},
		testStancePick{"P2_S2", stanceMajorNeg, "N卡"},
	)
	service, _ := newStanceGateService(t, func(system, user string) string { return reply })

	kept, stats, _, err := service.gateSemanticPool(context.Background(), &model.Decision{DecisionText: "A卡还是N卡"}, stanceTestComparePlan(), pool, "")
	if err != nil {
		t.Fatalf("gate returned error: %v", err)
	}
	// Two articles < stanceSparseArticles, so two picks per article survive.
	requireStanceIDs(t, kept, "P1_S1", "P1_S2", "P2_S1", "P2_S2")
	requireStanceStats(t, stats, stanceStats{Batches: 1, Judged: 4, Picked: 4, Regret: 2, Negative: 2, Rejected: 0, MissingCount: 0})
}

// TestSemanticGateAppliesConfiguredShuffle proves the merge result is passed
// through the shuffle seam (so the generator cannot follow retrieval order) and
// that the default shuffle is a deterministic permutation: two identical
// searches build the identical prompt.
func TestSemanticGateAppliesConfiguredShuffle(t *testing.T) {
	pool := []search.AtomicSentence{
		stanceTestSentence("P1_S1", "", "真实记录一", "买回来就后悔，维修要自己掏钱。", 500),
		stanceTestSentence("P2_S1", "", "真实记录二", "耗材一年要六百多，比想象中贵。", 400),
		stanceTestSentence("P3_S1", "", "真实记录三", "噪音大，晚上根本不敢开。", 300),
	}
	mergeOrder := []string{"P1_S1", "P2_S1", "P3_S1"}
	service, _ := newStanceGateService(t, func(system, user string) string {
		return stancePickedRowsReply(user, func(testStanceRow) string { return stanceRegret })
	})

	// Default shuffle: deterministic across two identical runs, and always a
	// permutation of the merge order.
	first, _, _, err := service.gateSemanticPool(context.Background(), &model.Decision{DecisionText: "要不要买扫地机器人"}, stanceTestBuyPlan(), pool, "")
	if err != nil {
		t.Fatalf("gate returned error: %v", err)
	}
	second, _, _, err := service.gateSemanticPool(context.Background(), &model.Decision{DecisionText: "要不要买扫地机器人"}, stanceTestBuyPlan(), pool, "")
	if err != nil {
		t.Fatalf("gate returned error: %v", err)
	}
	if strings.Join(stanceIDs(first), ",") != strings.Join(stanceIDs(second), ",") {
		t.Fatalf("default shuffle is not deterministic: %v vs %v", stanceIDs(first), stanceIDs(second))
	}
	requireStanceIDSet(t, first, mergeOrder...)

	// A configured shuffle is applied to the merge result, not to raw pool order.
	previous := stanceShuffle
	t.Cleanup(func() { stanceShuffle = previous })
	stanceShuffle = func(in []search.AtomicSentence) []search.AtomicSentence {
		out := append([]search.AtomicSentence(nil), in...)
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
		return out
	}
	reversed, _, _, err := service.gateSemanticPool(context.Background(), &model.Decision{DecisionText: "要不要买扫地机器人"}, stanceTestBuyPlan(), pool, "")
	if err != nil {
		t.Fatalf("gate returned error: %v", err)
	}
	requireStanceIDs(t, reversed, "P3_S1", "P2_S1", "P1_S1")

	// Identity hook pins the underlying merge order and keeps shuffleStanceKept
	// honest about not mutating its input.
	stanceShuffle = func(in []search.AtomicSentence) []search.AtomicSentence {
		return append([]search.AtomicSentence(nil), in...)
	}
	merged, _, _, err := service.gateSemanticPool(context.Background(), &model.Decision{DecisionText: "要不要买扫地机器人"}, stanceTestBuyPlan(), pool, "")
	if err != nil {
		t.Fatalf("gate returned error: %v", err)
	}
	requireStanceIDs(t, merged, mergeOrder...)

	shuffled := shuffleStanceKept(merged)
	again := shuffleStanceKept(merged)
	if strings.Join(stanceIDs(shuffled), ",") != strings.Join(stanceIDs(again), ",") {
		t.Fatalf("shuffle is not deterministic: %v vs %v", stanceIDs(shuffled), stanceIDs(again))
	}
	requireStanceIDSet(t, shuffled, mergeOrder...)
	if strings.Join(stanceIDs(merged), ",") != strings.Join(mergeOrder, ",") {
		t.Fatalf("shuffle mutated its input: %v", stanceIDs(merged))
	}
}

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fanzhesou/internal/model"
	"fanzhesou/internal/trace"
)

// traceFixedNow makes two runs of the fake engine produce byte-identical
// results, so the trace can be proved behaviour-neutral.
func traceFixedNow() time.Time {
	return time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
}

// traceTestService wires the existing fake-engine path with deterministic
// retrieval items and a fixed clock.
func traceTestService(t *testing.T, reply func(system, user string) string, items []map[string]any) *Service {
	t.Helper()
	cache := newFakeCache()
	llm := newFakeLLM(t, reply)
	zhihuFake := newFakeZhihu(t)
	if items != nil {
		zhihuFake.setCustom(items)
	}
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	svc.now = traceFixedNow
	return svc
}

func runTraceSearch(t *testing.T, svc *Service, decisionText string, recorder *trace.Recorder) (model.SearchResult, error) {
	t.Helper()
	ctx := context.Background()
	if recorder != nil {
		ctx = trace.WithRecorder(ctx, recorder)
	}
	return svc.Search(ctx, testDecision(decisionText), nil, "", nil)
}

func traceSectionObject(t *testing.T, recorder *trace.Recorder, section string) map[string]any {
	t.Helper()
	value, ok := recorder.Get(section)
	if !ok {
		t.Fatalf("trace: missing section %q", section)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("trace: marshal %q: %v", section, err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("trace: section %q is not an object: %v", section, err)
	}
	return out
}

func traceSectionArray(t *testing.T, recorder *trace.Recorder, section string) []any {
	t.Helper()
	value, ok := recorder.Get(section)
	if !ok {
		t.Fatalf("trace: missing section %q", section)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("trace: marshal %q: %v", section, err)
	}
	var out []any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("trace: section %q is not an array: %v", section, err)
	}
	return out
}

func traceRequireKeys(t *testing.T, object map[string]any, where string, keys ...string) {
	t.Helper()
	for _, key := range keys {
		if _, ok := object[key]; !ok {
			t.Fatalf("trace: %s missing key %q (have %v)", where, key, traceObjectKeys(object))
		}
	}
}

func traceObjectKeys(object map[string]any) []string {
	out := make([]string, 0, len(object))
	for key := range object {
		out = append(out, key)
	}
	return out
}

func traceNumber(t *testing.T, value any) float64 {
	t.Helper()
	number, ok := value.(float64)
	if !ok {
		t.Fatalf("trace: value %v is not a number", value)
	}
	return number
}

func traceString(t *testing.T, value any) string {
	t.Helper()
	text, ok := value.(string)
	if !ok {
		t.Fatalf("trace: value %v is not a string", value)
	}
	return text
}

// traceBuyItems is a deterministic retrieval fixture: three argument items plus
// one commercial roundup whose comments are rescued. Every query returns the
// same list, so dedupe drops are exercised without changing the outcome.
func traceBuyItems() []map[string]any {
	return []map[string]any{
		fakeZhihuItem("t1-a", "扫地机器人 买后后悔 踩坑", "https://www.zhihu.com/question/1/answer/1", 2024, 5200, "买回来用不了几次就闲置，维修和耗材也麻烦。清理一次要半小时，噪音还大。转手折价一半都没人要。"),
		fakeZhihuItem("t1-b", "扫地机器人 缺点 劝退 真实体验", "https://www.zhihu.com/question/2/answer/2", 2025, 900, "清理麻烦，噪音明显，转手折价快。"),
		fakeZhihuItem("t1-c", "扫地机器人 闲置 维护 翻车", "https://www.zhihu.com/question/3/answer/3", 2026, 300, "维护成本不低，实际使用频率没有想象中高。"),
		fakeZhihuReviewItem(0),
	}
}

// TestSearchTraceFillsAllSectionsAndKeepsBehavior runs the existing
// fake-engine path with a Recorder, proves the result is byte-identical to the
// same search without a recorder, and asserts the ten top-level sections and
// their required nested keys.
func TestSearchTraceFillsAllSectionsAndKeepsBehavior(t *testing.T) {
	const decisionText = "预算4000，租房养猫，想买一台带基站的扫地机器人"

	baselineSvc := traceTestService(t, nil, traceBuyItems())
	baseline, err := runTraceSearch(t, baselineSvc, decisionText, nil)
	if err != nil {
		t.Fatalf("baseline Search: %v", err)
	}

	tracedSvc := traceTestService(t, nil, traceBuyItems())
	traceDir := t.TempDir()
	recorder := trace.New(trace.EndpointSearch, "dec-1", true, traceDir)
	recorder.Merge("request", map[string]any{
		"decision_text":   decisionText,
		"clarify_answers": []any{},
	})
	traced, err := runTraceSearch(t, tracedSvc, decisionText, recorder)
	if err != nil {
		t.Fatalf("traced Search: %v", err)
	}

	baselineJSON, err := json.Marshal(baseline)
	if err != nil {
		t.Fatalf("marshal baseline: %v", err)
	}
	tracedJSON, err := json.Marshal(traced)
	if err != nil {
		t.Fatalf("marshal traced: %v", err)
	}
	if string(baselineJSON) != string(tracedJSON) {
		t.Fatalf("recorder changed the search result:\n without trace: %s\n    with trace: %s", baselineJSON, tracedJSON)
	}
	if len(traced.Evidence) == 0 || len(traced.RegretPoints) == 0 {
		t.Fatalf("fixture produced no evidence/points: %+v", traced)
	}

	// 1. request: handler metadata is preserved and the engine merges its keys.
	request := traceSectionObject(t, recorder, "request")
	traceRequireKeys(t, request, "request", "trace_id", "timestamp", "decision_id", "decision_text", "cache_hits", "degraded")
	cacheHits := traceSectionObject(t, recorder, "request")["cache_hits"].(map[string]any)
	traceRequireKeys(t, cacheHits, "request.cache_hits", "planner", "preprobe", "search")

	// 2. planner.
	planner := traceSectionObject(t, recorder, "planner")
	traceRequireKeys(t, planner, "planner", "used_fallback", "elapsed_ms", "plan", "dispatched_queries")
	plan := planner["plan"].(map[string]any)
	traceRequireKeys(t, plan, "planner.plan", "mode", "core_entity", "options", "buy_queries", "global_query", "exclude_noise", "clarify_focus")
	if mode := traceString(t, plan["mode"]); mode != "buy_or_not" {
		t.Fatalf("planner.plan.mode = %q, want buy_or_not", mode)
	}
	dispatched := planner["dispatched_queries"].([]any)
	if len(dispatched) != 4 {
		t.Fatalf("dispatched_queries = %d, want 3 zhihu + 1 global", len(dispatched))
	}
	for _, entry := range dispatched {
		query := entry.(map[string]any)
		// v0.6 removed the Clarify pre-probe, so no planned query can be marked
		// as skipped: every planner query is dispatched for real.
		traceRequireKeys(t, query, "dispatched_queries[]", "query", "option", "source", "dispatched")
		if _, ok := query["skipped_by_preprobe"]; ok {
			t.Fatalf("dispatched_queries[] still carries skipped_by_preprobe: %v", query)
		}
		if query["dispatched"] != true {
			t.Fatalf("planned query was not dispatched: %v", query)
		}
	}

	// 3. raw_retrieval: one entry per actual query, including the global one.
	raw := traceSectionArray(t, recorder, "raw_retrieval")
	if len(raw) != 4 {
		t.Fatalf("raw_retrieval = %d entries, want 4", len(raw))
	}
	sources := make([]string, 0, len(raw))
	for _, entry := range raw {
		query := entry.(map[string]any)
		traceRequireKeys(t, query, "raw_retrieval[]", "query", "source", "option", "elapsed_ms", "error", "count", "items")
		sources = append(sources, traceString(t, query["source"]))
		if count := traceNumber(t, query["count"]); count != float64(len(query["items"].([]any))) {
			t.Fatalf("raw_retrieval count %v != items %d", count, len(query["items"].([]any)))
		}
	}
	if strings.Join(sources, ",") != "zhihu,zhihu,zhihu,global" {
		t.Fatalf("raw_retrieval sources = %v", sources)
	}
	firstItem := raw[0].(map[string]any)["items"].([]any)[0].(map[string]any)
	traceRequireKeys(t, firstItem, "raw_retrieval[].items[]", "content_id", "content_type", "title", "url", "votes", "year", "body_len", "comments_count", "body_preview_150")

	// 4. filter_funnel: dedupe drops, one rescued comment source and the
	// surviving k1..kn candidates.
	funnel := traceSectionObject(t, recorder, "filter_funnel")
	traceRequireKeys(t, funnel, "filter_funnel", "dropped", "rescued_comments", "surviving_candidates")
	dropped := funnel["dropped"].([]any)
	if len(dropped) == 0 {
		t.Fatalf("filter_funnel.dropped is empty")
	}
	for _, entry := range dropped {
		drop := entry.(map[string]any)
		traceRequireKeys(t, drop, "filter_funnel.dropped[]", "content_id", "title", "source", "stage", "reason")
		if stage := traceString(t, drop["stage"]); stage != "dedupe" {
			t.Fatalf("unexpected drop stage %q in happy path: %+v", stage, drop)
		}
	}
	rescued := funnel["rescued_comments"].([]any)
	if len(rescued) != 1 {
		t.Fatalf("rescued_comments = %d, want 1", len(rescued))
	}
	traceRequireKeys(t, rescued[0].(map[string]any), "filter_funnel.rescued_comments[]", "content_id", "title", "comment_count")
	surviving := funnel["surviving_candidates"].([]any)
	if len(surviving) != 6 {
		t.Fatalf("surviving_candidates = %d, want 6", len(surviving))
	}
	for index, entry := range surviving {
		candidate := entry.(map[string]any)
		traceRequireKeys(t, candidate, "filter_funnel.surviving_candidates[]", "key", "source_key", "option", "source_kind", "content_type", "title", "votes", "year", "sentence_count")
		if key := traceString(t, candidate["key"]); key != fmt.Sprintf("k%d", index+1) {
			t.Fatalf("surviving key[%d] = %q", index, key)
		}
		if key := traceString(t, candidate["source_key"]); key != fmt.Sprintf("P%d", index+1) {
			t.Fatalf("surviving source_key[%d] = %q", index, key)
		}
	}
	// v0.6 candidate order: native Answers rank before the rescued comment
	// sample even though the excluded advertorial carries far more votes, so the
	// P-keys (and therefore the pool/card order) are not vote-dominated.
	if kind := traceString(t, surviving[0].(map[string]any)["source_kind"]); kind != "zhihu_argument" {
		t.Fatalf("surviving[0].source_kind = %q, want a native zhihu_argument answer", kind)
	}
	if kind := traceString(t, surviving[3].(map[string]any)["source_kind"]); kind != "zhihu_comment" {
		t.Fatalf("surviving[3].source_kind = %q, want the rescued comment after every answer", kind)
	}

	// 5. atomic_pool.
	pool := traceSectionObject(t, recorder, "atomic_pool")
	traceRequireKeys(t, pool, "atomic_pool", "raw_count", "dropped_low_value_count", "by_source_counts", "sentences")
	sentences := pool["sentences"].([]any)
	if len(sentences) == 0 {
		t.Fatalf("atomic_pool.sentences is empty")
	}
	if rawCount := traceNumber(t, pool["raw_count"]); rawCount != float64(len(sentences))+traceNumber(t, pool["dropped_low_value_count"]) {
		t.Fatalf("raw_count %v != dropped %v + sentences %d", rawCount, pool["dropped_low_value_count"], len(sentences))
	}
	bySource := pool["by_source_counts"].(map[string]any)
	traceRequireKeys(t, bySource, "atomic_pool.by_source_counts", "zhihu_argument", "zhihu_comment", "global")
	for _, entry := range sentences {
		sentence := entry.(map[string]any)
		traceRequireKeys(t, sentence, "atomic_pool.sentences[]", "id", "source_key", "option", "title", "text")
	}

	// 6. stance_gate: one judgment per pool sentence plus one record per batch.
	gate := traceSectionObject(t, recorder, "stance_gate")
	traceRequireKeys(t, gate, "stance_gate", "elapsed_ms", "error", "stats", "missing_count", "kept_by_source", "batches", "judgments")
	gateStats := gate["stats"].(map[string]any)
	traceRequireKeys(t, gateStats, "stance_gate.stats", "batches", "judged", "picked", "regret", "negative", "rejected", "missing_count")
	if judged := traceNumber(t, gateStats["judged"]); judged != float64(len(sentences)) {
		t.Fatalf("stance_gate.stats.judged = %v, want %d", judged, len(sentences))
	}
	if picked := traceNumber(t, gateStats["picked"]); picked != float64(len(sentences)) {
		t.Fatalf("stance_gate.stats.picked = %v, want %d (the fake picks every judged sentence)", picked, len(sentences))
	}
	if missing := traceNumber(t, gate["missing_count"]); missing != 0 {
		t.Fatalf("stance_gate.missing_count = %v, want 0 for a complete pass", missing)
	}
	if missing := traceNumber(t, gateStats["missing_count"]); missing != 0 {
		t.Fatalf("stance_gate.stats.missing_count = %v, want 0", missing)
	}
	judgments := gate["judgments"].([]any)
	if len(judgments) != len(sentences) {
		t.Fatalf("stance_gate.judgments = %d, want %d", len(judgments), len(sentences))
	}
	keptBySource := gate["kept_by_source"].(map[string]any)
	if len(keptBySource) == 0 {
		t.Fatalf("stance_gate.kept_by_source is empty")
	}
	keptSentences := 0
	for _, entry := range judgments {
		judgment := entry.(map[string]any)
		traceRequireKeys(t, judgment, "stance_gate.judgments[]", "id", "source_key", "option", "stance", "reason", "kept", "drop_reason", "text_preview_80")
		if kept, _ := judgment["kept"].(bool); kept {
			keptSentences++
		}
	}
	keptBySourceTotal := 0
	for _, count := range keptBySource {
		keptBySourceTotal += int(traceNumber(t, count))
	}
	if keptBySourceTotal != keptSentences || keptSentences == 0 {
		t.Fatalf("stance_gate.kept_by_source sums to %d, kept judgments = %d", keptBySourceTotal, keptSentences)
	}
	// Every batch record names its articles, its covered sentence count, its
	// picked ids and its truncation state; together the batches covered every
	// judged sentence.
	batches := gate["batches"].([]any)
	if len(batches) == 0 {
		t.Fatalf("stance_gate.batches is empty")
	}
	if want := traceNumber(t, gateStats["batches"]); want != float64(len(batches)) {
		t.Fatalf("stance_gate.stats.batches = %v, batch records = %d", want, len(batches))
	}
	covered := 0
	for _, entry := range batches {
		batch := entry.(map[string]any)
		traceRequireKeys(t, batch, "stance_gate.batches[]", "index", "article_ids", "sentence_count", "elapsed_ms", "error", "attempts", "truncated", "picked")
		articles := batch["article_ids"].([]any)
		if len(articles) < 1 || len(articles) > stanceBatchMaxArticles {
			t.Fatalf("batch articles = %d, want 1..%d: %+v", len(articles), stanceBatchMaxArticles, batch)
		}
		count := traceNumber(t, batch["sentence_count"])
		if count < 1 || count > stanceBatchMaxSentences {
			t.Fatalf("batch sentences = %v, want 1..%d", count, stanceBatchMaxSentences)
		}
		if elapsed := traceNumber(t, batch["elapsed_ms"]); elapsed < 0 {
			t.Fatalf("batch elapsed_ms = %v", elapsed)
		}
		if errText := traceString(t, batch["error"]); errText != "" {
			t.Fatalf("batch error = %q, want none", errText)
		}
		if truncated, _ := batch["truncated"].(bool); truncated {
			t.Fatalf("batch truncated = true on the happy path")
		}
		if picked := len(batch["picked"].([]any)); picked != int(count) {
			t.Fatalf("batch picked = %d, covered sentences = %v", picked, count)
		}
		covered += int(count)
	}
	if covered != int(traceNumber(t, gateStats["judged"])) {
		t.Fatalf("batch sentence counts sum to %d, judged = %v", covered, gateStats["judged"])
	}

	// 7. generator: raw model output was captured before level1/fallback.
	generator := traceSectionObject(t, recorder, "generator")
	traceRequireKeys(t, generator, "generator", "elapsed_ms", "used_fallback", "error", "raw_points", "raw_summary")
	if fallback := generator["used_fallback"].(bool); fallback {
		t.Fatalf("generator.used_fallback = true on the happy path")
	}
	if points := traceNumber(t, generator["raw_points"]); points <= 0 {
		t.Fatalf("generator.raw_points = %v", points)
	}
	if summary := traceString(t, generator["raw_summary"]); summary == "" {
		t.Fatalf("generator.raw_summary is empty")
	}

	// 8. verifier: level-2 checks and gap queries.
	verifier := traceSectionObject(t, recorder, "verifier")
	traceRequireKeys(t, verifier, "verifier", "level1_rejected", "level2_elapsed_ms", "level2_error", "checks", "verifier_gap_queries")
	if checks := verifier["checks"].([]any); len(checks) == 0 {
		t.Fatalf("verifier.checks is empty while points were verified")
	}
	for _, entry := range verifier["checks"].([]any) {
		check := entry.(map[string]any)
		traceRequireKeys(t, check, "verifier.checks[]", "id", "status", "reason", "narrowed")
	}

	// 9. gap_search: present even though this fixture needs no gap round.
	gap := traceSectionObject(t, recorder, "gap_search")
	traceRequireKeys(t, gap, "gap_search", "triggered", "trigger_items", "queries", "raw_count", "gate_stats", "contributed")
	if gap["triggered"].(bool) {
		t.Fatalf("gap_search.triggered = true on a fully covered search")
	}

	// 10. final_output mirrors the returned result and carries all timings.
	finalOutput := traceSectionObject(t, recorder, "final_output")
	traceRequireKeys(t, finalOutput, "final_output", "summary", "regret_points", "cards", "timings_ms")
	cards := finalOutput["cards"].([]any)
	if len(cards) != len(traced.Evidence) {
		t.Fatalf("final_output.cards = %d, want %d", len(cards), len(traced.Evidence))
	}
	for _, entry := range cards {
		card := entry.(map[string]any)
		traceRequireKeys(t, card, "final_output.cards[]", "n", "evidence_id", "source_key", "source_kind", "option", "title", "votes", "year", "quote")
	}
	points := finalOutput["regret_points"].([]any)
	if len(points) != len(traced.RegretPoints) {
		t.Fatalf("final_output.regret_points = %d, want %d", len(points), len(traced.RegretPoints))
	}
	timings := finalOutput["timings_ms"].(map[string]any)
	traceRequireKeys(t, timings, "final_output.timings_ms", "planner", "retrieval", "filter", "stance_gate", "generator", "verifier", "gap", "total")

	// The handler owns Finalize; the engine test calls it once to prove the
	// sections encode end-to-end as the ten top-level keys and keep the
	// request metadata the handler wrote before Search.
	if err := recorder.Finalize(); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	payload, err := os.ReadFile(filepath.Join(traceDir, "latest_search.json"))
	if err != nil {
		t.Fatalf("read finalized trace: %v", err)
	}
	var document map[string]any
	if err := json.Unmarshal(payload, &document); err != nil {
		t.Fatalf("decode finalized trace: %v", err)
	}
	for _, section := range []string{"request", "planner", "raw_retrieval", "filter_funnel", "atomic_pool", "stance_gate", "generator", "verifier", "gap_search", "final_output"} {
		if _, ok := document[section]; !ok {
			t.Fatalf("finalized trace missing section %q", section)
		}
	}
	finalRequest := document["request"].(map[string]any)
	traceRequireKeys(t, finalRequest, "finalized request", "trace_id", "timestamp", "decision_id", "decision_text", "clarify_answers", "cache_hits", "degraded")
	if finalizedDropped := document["filter_funnel"].(map[string]any)["dropped"].([]any); len(finalizedDropped) == 0 {
		t.Fatalf("finalized filter_funnel.dropped is empty")
	}
	if finalizedCards := document["final_output"].(map[string]any)["cards"].([]any); len(finalizedCards) != len(traced.Evidence) {
		t.Fatalf("finalized cards = %d, want %d", len(finalizedCards), len(traced.Evidence))
	}
}

// traceOnePointGeneratorReply makes the generator return exactly one point per
// call, so a buy_or_not search with fewer than three accepted points triggers
// the bounded gap round deterministically.
func traceOnePointGeneratorReply(system, user string) string {
	if !strings.Contains(system, "证据生成器") {
		return defaultLLMReply(system, user)
	}
	ids := uniquePattern(user, `(?:G1_)?P[0-9]+_[SC][0-9]+`, 1)
	if len(ids) == 0 {
		return `{}`
	}
	data, _ := json.Marshal(map[string]any{
		"regret_points": []map[string]any{{
			"id":             "p1",
			"title":          "使用代价",
			"detail":         "原句提到一个具体代价：" + ids[0],
			"evidence_ids":   []string{ids[0]},
			"support_reason": "原句直接描述了这一代价。",
			"user_match":     "uncertain",
			"match_reason":   "用户尚未确认这一条件。",
		}},
		"summary": "单条结论的生成结果。",
	})
	return string(data)
}

// TestSearchTraceRecordsGapRound drives the one incremental gap round: the
// section must show the trigger items, the spent queries, the second gate's
// stats, the raw count and whether it contributed.
func TestSearchTraceRecordsGapRound(t *testing.T) {
	const decisionText = "预算4000，租房养猫，想买一台带基站的扫地机器人"
	items := []map[string]any{
		fakeZhihuItem("solo-1", "扫地机器人 买后后悔 踩坑", "https://www.zhihu.com/question/1/answer/1", 2025, 5200, "买回来用不了几次就闲置，维修和耗材也麻烦。"),
	}
	svc := traceTestService(t, traceOnePointGeneratorReply, items)
	recorder := trace.New(trace.EndpointSearch, "dec-1", true, t.TempDir())
	result, err := runTraceSearch(t, svc, decisionText, recorder)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if !result.Verification.GapSearchUsed {
		t.Fatalf("fixture did not trigger the gap round: %+v", result.Verification)
	}

	gap := traceSectionObject(t, recorder, "gap_search")
	traceRequireKeys(t, gap, "gap_search", "triggered", "trigger_items", "queries", "raw_count", "gate_stats", "contributed")
	if !gap["triggered"].(bool) {
		t.Fatalf("gap_search.triggered = false")
	}
	if len(gap["trigger_items"].([]any)) == 0 {
		t.Fatalf("gap_search.trigger_items is empty")
	}
	if len(gap["queries"].([]any)) == 0 {
		t.Fatalf("gap_search.queries is empty")
	}
	if rawCount := traceNumber(t, gap["raw_count"]); rawCount <= 0 {
		t.Fatalf("gap_search.raw_count = %v", rawCount)
	}
	gateStats := gap["gate_stats"].(map[string]any)
	traceRequireKeys(t, gateStats, "gap_search.gate_stats", "judged", "regret", "negative", "rejected")
	if judged := traceNumber(t, gateStats["judged"]); judged <= 0 {
		t.Fatalf("gap_search.gate_stats.judged = %v", judged)
	}
	if !gap["contributed"].(bool) {
		t.Fatalf("gap_search.contributed = false although verification.gap_search_used is true")
	}

	// The gap calls are real queries, so they appear in raw_retrieval with
	// source=gap and help explain the second gate batch.
	raw := traceSectionArray(t, recorder, "raw_retrieval")
	gapQueries := 0
	for _, entry := range raw {
		if source := traceString(t, entry.(map[string]any)["source"]); source == "gap" {
			gapQueries++
		}
	}
	if gapQueries == 0 {
		t.Fatalf("raw_retrieval has no gap entries")
	}
	finalOutput := traceSectionObject(t, recorder, "final_output")
	if cards := finalOutput["cards"].([]any); len(cards) != len(result.Evidence) {
		t.Fatalf("finalized cards = %d, evidence = %d", len(cards), len(result.Evidence))
	}
	// The gap round must not overwrite the first-pass gate/generator/verifier
	// sections: they still describe the first batch only.
	gate := traceSectionObject(t, recorder, "stance_gate")
	pool := traceSectionObject(t, recorder, "atomic_pool")
	if judgments := gate["judgments"].([]any); len(judgments) != len(pool["sentences"].([]any)) {
		t.Fatalf("stance_gate.judgments = %d, atomic pool = %d (gap batch leaked into the first-pass section)", len(judgments), len(pool["sentences"].([]any)))
	}
	// The gap round must not contribute to the first-pass missing count either.
	if missing := traceNumber(t, gate["missing_count"]); missing != 0 {
		t.Fatalf("first-pass stance_gate.missing_count = %v, want 0", missing)
	}
}

// TestSearchPlannerFirstQueryIsDispatched pins the v0.6 no-preprobe contract:
// Clarify does not spend a Zhihu call, so Search executes every planned query
// (including the first angle) instead of treating it as already probed.
func TestSearchPlannerFirstQueryIsDispatched(t *testing.T) {
	const decisionText = "预算4000，租房养猫，想买一台带基站的扫地机器人"
	cache := newFakeCache()
	llm := newFakeLLM(t, nil)
	zhihuFake := newFakeZhihu(t)
	zhihuFake.setCustom(traceBuyItems())
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	svc.now = traceFixedNow

	if _, err := svc.Clarify(context.Background(), testDecision(decisionText), ""); err != nil {
		t.Fatalf("Clarify: %v", err)
	}
	if callsAfterClarify := zhihuFake.callCount(); callsAfterClarify != 0 {
		t.Fatalf("Clarify zhihu calls = %d, want 0 (no pre-probe)", callsAfterClarify)
	}

	recorder := trace.New(trace.EndpointSearch, "dec-1", true, t.TempDir())
	result, err := runTraceSearch(t, svc, decisionText, recorder)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(result.Evidence) == 0 {
		t.Fatalf("search produced no evidence")
	}
	// All 3 planned queries plus the one global query dispatch for real.
	wantCalls := 3 + 1
	if got := zhihuFake.callCount(); got != wantCalls {
		t.Fatalf("zhihu calls = %d, want %d (all planned queries dispatched)", got, wantCalls)
	}

	planner := traceSectionObject(t, recorder, "planner")
	dispatched := planner["dispatched_queries"].([]any)
	if len(dispatched) != 4 {
		t.Fatalf("dispatched_queries = %d, want 3 planned + 1 global", len(dispatched))
	}
	first := dispatched[0].(map[string]any)
	if first["dispatched"] != true {
		t.Fatalf("first planned query = %v, want dispatched", first)
	}
	if skipped, ok := first["skipped_by_preprobe"].(bool); ok && skipped {
		t.Fatalf("first planned query = %v, must not be skipped by a pre-probe", first)
	}
	if source := traceString(t, first["source"]); source != "zhihu" {
		t.Fatalf("first planned query source = %q", source)
	}

	raw := traceSectionArray(t, recorder, "raw_retrieval")
	if len(raw) != 4 {
		t.Fatalf("raw_retrieval = %d, want 3 zhihu + 1 global", len(raw))
	}
	for _, entry := range raw {
		if source := traceString(t, entry.(map[string]any)["source"]); source == "preprobe" {
			t.Fatalf("raw_retrieval still contains a pre-probe entry: %v", entry)
		}
	}
	cacheHits := traceSectionObject(t, recorder, "request")["cache_hits"].(map[string]any)
	if hit, ok := cacheHits["preprobe"].(bool); ok && hit {
		t.Fatalf("cache_hits = %v, want preprobe false", cacheHits)
	}
}

// traceDropItems returns a fixture that exercises every filter-funnel stage the
// spec names: usableItem, relevanceScore, isNoise, dedupe, IsReviewOrAd and
// candidate_cap.
func traceDropItems() []map[string]any {
	video := fakeZhihuItem("drop-video", "扫地机器人 后悔 视频", "https://www.zhihu.com/question/video/answer/1", 2025, 400, "买回来就后悔，清理也麻烦。")
	video["ContentType"] = "zvideo"
	missingURL := fakeZhihuItem("drop-nourl", "扫地机器人 后悔 无链接", "", 2025, 300, "买回来就后悔，清理也麻烦。")
	ad := fakeZhihuItem("drop-ad", "扫地机器人 后悔 广告", "https://www.zhihu.com/question/ad/answer/1", 2025, 200, "本文为广告，点击购买，后悔也晚了。")
	irrelevant := fakeZhihuItem("drop-ac", "4000元预算空调推荐", "https://www.zhihu.com/question/ac/answer/1", 2026, 1800, "4000元预算买空调，机器安静，制冷快。")
	noise := fakeZhihuItem("drop-noise", "扫地机器人 矿卡 后悔", "https://www.zhihu.com/question/noise/answer/1", 2025, 100, "买回来就后悔，清理也麻烦。")
	reviewWithoutComments := map[string]any{
		"Title":       "扫地机器人横评：五款机型实测对比",
		"ContentType": "answer",
		"ContentID":   "drop-review",
		"ContentText": "五款扫地机器人横评，多型号参数对比，附选购指南和推荐榜。",
		"Url":         "https://www.zhihu.com/question/review/answer/2",
		"VoteUpCount": 8000,
		"CreateTime":  int64(1735689600),
		"EditTime":    int64(1735689600),
	}
	items := []map[string]any{video, missingURL, ad, irrelevant, noise, reviewWithoutComments}
	for index := 0; index < 11; index++ {
		items = append(items, fakeZhihuItem(
			fmt.Sprintf("ok-%d", index),
			"扫地机器人 后悔 踩坑 记录",
			fmt.Sprintf("https://www.zhihu.com/question/ok%d/answer/1", index),
			2025, 900-index,
			"买回来就后悔，清理麻烦，转手折价。",
		))
	}
	// A fifth copy of ok-0 with more votes: dedupe must keep this one and drop
	// the earlier copy, never emit two candidates.
	items = append(items, fakeZhihuItem("ok-0", "扫地机器人 后悔 踩坑 记录", "https://www.zhihu.com/question/ok0/answer/1", 2025, 950, "买回来就后悔，清理麻烦，转手折价。"))
	return items
}

// traceDropPlannerReply keeps 矿卡 as an effective exclude_noise term (the
// default fake planner's 测评/广告 are review words and are normalized away).
func traceDropPlannerReply(system, user string) string {
	if !strings.Contains(system, "检索规划器") {
		return defaultLLMReply(system, user)
	}
	data, _ := json.Marshal(map[string]any{
		"decision_mode": "buy_or_not",
		"core_entity":   "扫地机器人",
		"queries":       []string{"扫地机器人 后悔 劝退", "扫地机器人 踩坑 吐槽", "扫地机器人 闲置 避雷"},
		"global_query":  "扫地机器人 后悔 吐槽 避雷 真实体验",
		"exclude_noise": []string{"矿卡"},
		"clarify_focus": []string{"具体使用场景"},
	})
	return string(data)
}

// TestSearchTraceRecordsEveryFilterDropStage proves the funnel records the exact
// stage and reason for every rejection instead of only counting survivors.
func TestSearchTraceRecordsEveryFilterDropStage(t *testing.T) {
	const decisionText = "预算4000，租房养猫，想买一台带基站的扫地机器人"
	svc := traceTestService(t, traceDropPlannerReply, traceDropItems())
	recorder := trace.New(trace.EndpointSearch, "dec-1", true, t.TempDir())
	result, err := runTraceSearch(t, svc, decisionText, recorder)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(result.Evidence) == 0 {
		t.Fatalf("fixture produced no evidence")
	}

	funnel := traceSectionObject(t, recorder, "filter_funnel")
	dropped := funnel["dropped"].([]any)
	stages := map[string][]string{}
	for _, entry := range dropped {
		drop := entry.(map[string]any)
		stage := traceString(t, drop["stage"])
		stages[stage] = append(stages[stage], traceString(t, drop["reason"]))
	}
	for _, stage := range []string{"usableItem", "relevanceScore", "isNoise", "dedupe", "IsReviewOrAd", "candidate_cap"} {
		if len(stages[stage]) == 0 {
			t.Fatalf("no %q drops recorded: %v", stage, stages)
		}
	}
	wantReasons := map[string][]string{
		"usableItem":     {"video content_type: zvideo", "missing url", "ad phrase: 本文为广告"},
		"relevanceScore": {"relevanceScore=0"},
		"isNoise":        {"isNoise hit: 矿卡"},
		"IsReviewOrAd":   {"title hit: 横评"},
		"dedupe":         {"duplicate of ok-0"},
		"candidate_cap":  {"zhihu candidate cap 9 exceeded"},
	}
	for stage, wanted := range wantReasons {
		joined := strings.Join(stages[stage], "\n")
		for _, reason := range wanted {
			if !strings.Contains(joined, reason) {
				t.Fatalf("stage %q reasons missing %q:\n%s", stage, reason, joined)
			}
		}
	}
	for _, entry := range dropped {
		drop := entry.(map[string]any)
		traceRequireKeys(t, drop, "filter_funnel.dropped[]", "content_id", "title", "source", "stage", "reason")
		if traceString(t, drop["source"]) == "" {
			t.Fatalf("drop missing source: %+v", drop)
		}
	}
}

// TestSearchTraceSectionsPresentWhenNothingRan keeps the schema stable on an
// early error: every section exists and every required nested key is present
// with an empty value instead of a missing key.
func TestSearchTraceSectionsPresentWhenNothingRan(t *testing.T) {
	svc := traceTestService(t, nil, traceBuyItems())
	recorder := trace.New(trace.EndpointSearch, "dec-empty", true, t.TempDir())
	_, err := svc.Search(trace.WithRecorder(context.Background(), recorder),
		&model.Decision{ID: "dec-empty", DecisionText: "   "}, nil, "", nil)
	if !errors.Is(err, ErrInvalidDecision) {
		t.Fatalf("Search error = %v, want ErrInvalidDecision", err)
	}

	request := traceSectionObject(t, recorder, "request")
	traceRequireKeys(t, request, "request", "trace_id", "timestamp", "decision_id", "cache_hits", "degraded")

	planner := traceSectionObject(t, recorder, "planner")
	traceRequireKeys(t, planner, "planner", "used_fallback", "elapsed_ms", "plan", "dispatched_queries")
	traceRequireKeys(t, planner["plan"].(map[string]any), "planner.plan", "mode", "core_entity", "options", "buy_queries", "global_query", "exclude_noise", "clarify_focus")
	if dispatched := planner["dispatched_queries"].([]any); len(dispatched) != 0 {
		t.Fatalf("planner.dispatched_queries = %v, want []", dispatched)
	}
	if raw := traceSectionArray(t, recorder, "raw_retrieval"); len(raw) != 0 {
		t.Fatalf("raw_retrieval = %v, want []", raw)
	}
	funnel := traceSectionObject(t, recorder, "filter_funnel")
	traceRequireKeys(t, funnel, "filter_funnel", "dropped", "rescued_comments", "surviving_candidates")
	for _, key := range []string{"dropped", "rescued_comments", "surviving_candidates"} {
		if len(funnel[key].([]any)) != 0 {
			t.Fatalf("filter_funnel.%s = %v, want []", key, funnel[key])
		}
	}
	pool := traceSectionObject(t, recorder, "atomic_pool")
	traceRequireKeys(t, pool, "atomic_pool", "raw_count", "dropped_low_value_count", "by_source_counts", "sentences")
	if len(pool["sentences"].([]any)) != 0 || len(pool["by_source_counts"].(map[string]any)) != 0 {
		t.Fatalf("atomic_pool = %+v, want empty", pool)
	}
	gate := traceSectionObject(t, recorder, "stance_gate")
	traceRequireKeys(t, gate, "stance_gate", "elapsed_ms", "error", "stats", "missing_count", "kept_by_source", "batches", "judgments")
	traceRequireKeys(t, gate["stats"].(map[string]any), "stance_gate.stats", "batches", "judged", "picked", "regret", "negative", "rejected", "missing_count")
	if len(gate["judgments"].([]any)) != 0 || len(gate["batches"].([]any)) != 0 {
		t.Fatalf("stance_gate = %+v, want empty judgments and batches", gate)
	}
	generator := traceSectionObject(t, recorder, "generator")
	traceRequireKeys(t, generator, "generator", "elapsed_ms", "used_fallback", "error", "raw_points", "raw_summary")
	verifier := traceSectionObject(t, recorder, "verifier")
	traceRequireKeys(t, verifier, "verifier", "level1_rejected", "level2_elapsed_ms", "level2_error", "checks", "verifier_gap_queries")
	gap := traceSectionObject(t, recorder, "gap_search")
	traceRequireKeys(t, gap, "gap_search", "triggered", "trigger_items", "queries", "raw_count", "gate_stats", "contributed")
	traceRequireKeys(t, gap["gate_stats"].(map[string]any), "gap_search.gate_stats", "judged", "regret", "negative", "rejected")
	finalOutput := traceSectionObject(t, recorder, "final_output")
	traceRequireKeys(t, finalOutput, "final_output", "summary", "regret_points", "cards", "timings_ms")
	timings := finalOutput["timings_ms"].(map[string]any)
	traceRequireKeys(t, timings, "final_output.timings_ms", "planner", "retrieval", "filter", "stance_gate", "generator", "verifier", "gap", "total")
	if len(finalOutput["cards"].([]any)) != 0 || len(finalOutput["regret_points"].([]any)) != 0 {
		t.Fatalf("final_output = %+v, want empty lists", finalOutput)
	}
	if traceString(t, finalOutput["error"]) == "" {
		t.Fatalf("final_output.error is empty on a failed search")
	}
}

// TestSearchTraceRecordsCacheHits proves the planner and search caches are
// reported without changing cache behaviour or spending a second call.
func TestSearchTraceRecordsCacheHits(t *testing.T) {
	const decisionText = "预算4000，租房养猫，想买一台带基站的扫地机器人"
	cache := newFakeCache()
	llm := newFakeLLM(t, nil)
	zhihuFake := newFakeZhihu(t)
	zhihuFake.setCustom(traceBuyItems())
	svc := newService(t, newFakeStore(), cache, llm, newZhihuClient(t, zhihuFake, cache))
	svc.now = traceFixedNow

	first := trace.New(trace.EndpointSearch, "dec-1", true, t.TempDir())
	if _, err := runTraceSearch(t, svc, decisionText, first); err != nil {
		t.Fatalf("first Search: %v", err)
	}
	llmCalls := llm.callCount()
	zhihuCalls := zhihuFake.callCount()

	second := trace.New(trace.EndpointSearch, "dec-1", true, t.TempDir())
	result, err := runTraceSearch(t, svc, decisionText, second)
	if err != nil {
		t.Fatalf("second Search: %v", err)
	}
	if !result.CacheHit {
		t.Fatalf("second Search did not report cache_hit")
	}
	if llm.callCount() != llmCalls || zhihuFake.callCount() != zhihuCalls {
		t.Fatalf("cache hit spent calls: llm %d->%d, zhihu %d->%d", llmCalls, llm.callCount(), zhihuCalls, zhihuFake.callCount())
	}
	cacheHits := traceSectionObject(t, second, "request")["cache_hits"].(map[string]any)
	if !cacheHits["planner"].(bool) || !cacheHits["search"].(bool) {
		t.Fatalf("cache_hits = %v, want planner and search true", cacheHits)
	}
	finalOutput := traceSectionObject(t, second, "final_output")
	if !finalOutput["cache_hit"].(bool) {
		t.Fatalf("final_output.cache_hit = false on a cached search")
	}
	if cards := finalOutput["cards"].([]any); len(cards) != len(result.Evidence) || len(cards) == 0 {
		t.Fatalf("cached final_output.cards = %d, evidence = %d", len(cards), len(result.Evidence))
	}
	// The first run read everything cold.
	firstCacheHits := traceSectionObject(t, first, "request")["cache_hits"].(map[string]any)
	if firstCacheHits["planner"].(bool) || firstCacheHits["search"].(bool) {
		t.Fatalf("first run cache_hits = %v, want false", firstCacheHits)
	}
}

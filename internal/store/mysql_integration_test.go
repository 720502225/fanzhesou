package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"fanzhesou/internal/model"
)

// TestMySQLStoreIntegration exercises the real MySQL backend (compose container).
// It is skipped unless ZP_TEST_MYSQL_DSN is set, so `go test ./...` never needs a DB:
//
//	ZP_TEST_MYSQL_DSN='fanzhesou:fanzhesou_local_pw@tcp(127.0.0.1:13306)/fanzhesou?parseTime=true&charset=utf8mb4' \
//	  go test ./internal/store -run TestMySQLStoreIntegration -v
func TestMySQLStoreIntegration(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("ZP_TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("ZP_TEST_MYSQL_DSN not set; skipping live MySQL test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	st, err := NewMySQL(ctx, dsn)
	if err != nil {
		t.Fatalf("NewMySQL: %v", err)
	}
	defer func() { _ = st.Close() }()

	schemaPath := filepath.Join("..", "..", "migrations", "schema.sql")
	if err := st.EnsureSchema(ctx, schemaPath); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}
	// Idempotency: applying twice must not fail or duplicate anything.
	if err := st.EnsureSchema(ctx, schemaPath); err != nil {
		t.Fatalf("second EnsureSchema: %v", err)
	}

	tables := queryStrings(t, ctx, st,
		`SELECT TABLE_NAME FROM information_schema.TABLES
		 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_TYPE = 'BASE TABLE' ORDER BY TABLE_NAME`)
	wantTables := []string{"argument_unit", "debate_run", "debate_session", "llm_trace_log"}
	if !slices.Equal(tables, wantTables) {
		t.Fatalf("tables = %v, want exactly %v", tables, wantTables)
	}

	indexes := queryStrings(t, ctx, st,
		`SELECT INDEX_NAME FROM information_schema.STATISTICS
		 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'argument_unit' AND INDEX_TYPE = 'FULLTEXT'`)
	if !slices.Contains(indexes, fulltextIndexName) {
		t.Fatalf("FULLTEXT ngram index missing, indexes = %v", indexes)
	}

	// --- sessions / runs ---------------------------------------------------------
	session := &model.DebateSession{
		QuestionTitle:    "集成测试问题",
		TargetQuote:      "对方把充分条件说成必要条件",
		SourceURL:        "https://www.zhihu.com/question/1/answer/2",
		ContextJSON:      `["父评论"]`,
		Style:            model.StyleLogic,
		ExtraRequirement: "客气一点",
		PageKind:         "answer",
	}
	if err := st.CreateDebateSession(ctx, session); err != nil {
		t.Fatalf("CreateDebateSession: %v", err)
	}
	dupSession := *session
	if err := st.CreateDebateSession(ctx, &dupSession); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate session error = %v, want ErrExists", err)
	}

	run := &model.DebateRun{
		SessionID: session.ID,
		Status:    model.StatusRunning,
		Stage:     "analyze",
		Route:     model.RouteLogic,
		XrayJSON:  `{"intent_type":"logic_sophistry"}`,
	}
	if err := st.CreateDebateRun(ctx, run); err != nil {
		t.Fatalf("CreateDebateRun: %v", err)
	}
	dupRun := *run
	if err := st.CreateDebateRun(ctx, &dupRun); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate run error = %v, want ErrExists", err)
	}
	orphan := &model.DebateRun{SessionID: "00000000-0000-0000-0000-000000000000"}
	if err := st.CreateDebateRun(ctx, orphan); !errors.Is(err, ErrNotFound) {
		t.Fatalf("FK violation error = %v, want ErrNotFound", err)
	}

	completed := time.Now().UTC().Truncate(time.Millisecond)
	run.Status = model.StatusCompleted
	run.Stage = "verify"
	run.ResultJSON = `{"cards":[],"openers":[]}`
	run.LLMCalls = 2
	run.ZhihuCalls = 1
	run.CacheHit = true
	run.CompletedAt = &completed
	if err := st.UpdateDebateRun(ctx, run); err != nil {
		t.Fatalf("UpdateDebateRun: %v", err)
	}
	gotRun, err := st.GetDebateRun(ctx, run.ID)
	if err != nil {
		t.Fatalf("GetDebateRun: %v", err)
	}
	if gotRun.Status != model.StatusCompleted || gotRun.Route != model.RouteLogic || !gotRun.CacheHit {
		t.Fatalf("run not persisted: %+v", gotRun)
	}
	if gotRun.CompletedAt == nil || gotRun.CompletedAt.Sub(completed).Abs() > time.Millisecond {
		t.Fatalf("completed_at = %v, want ~%v", gotRun.CompletedAt, completed)
	}
	if _, err := st.GetDebateRun(ctx, "missing-run"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing run error = %v, want ErrNotFound", err)
	}

	// --- argument units / upsert / search ----------------------------------------
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	url := "https://zhuanlan.zhihu.com/p/integration-" + suffix
	unit := &model.ArgumentUnit{
		SourceURL:    url,
		SourceTitle:  "集成测试来源",
		Quote:        "对方把充分条件说成必要条件",
		Approach:     "指出条件倒置，要求给出反例",
		Analogy:      "像把钥匙当成门本身",
		Tags:         "逻辑,条件倒置",
		QualityScore: 0.6,
		EvidenceType: "zhihu_argument",
		VoteUpCount:  12,
	}
	if err := st.SaveArgumentUnit(ctx, unit); err != nil {
		t.Fatalf("SaveArgumentUnit: %v", err)
	}
	if !isLowerHex64(unit.SourceURLHash) || unit.ID == "" {
		t.Fatalf("unit not normalized: %+v", unit)
	}
	cleanupIDs := []string{unit.ID}

	worse := &model.ArgumentUnit{
		SourceURL:    url,
		Quote:        "更差的重复引用",
		Approach:     "更差的论证",
		QualityScore: 0.3,
	}
	if err := st.SaveArgumentUnit(ctx, worse); err != nil {
		t.Fatalf("SaveArgumentUnit duplicate: %v", err)
	}
	loaded, err := st.GetArgumentUnit(ctx, unit.ID)
	if err != nil {
		t.Fatalf("GetArgumentUnit: %v", err)
	}
	if loaded.Quote != "对方把充分条件说成必要条件" || loaded.QualityScore != 0.6 {
		t.Fatalf("worse duplicate overwrote the row: %+v", loaded)
	}

	better := &model.ArgumentUnit{
		SourceURL:       url,
		SourceTitle:     "更好的来源",
		Quote:           "对方把充分条件说成必要条件",
		Approach:        "指出条件倒置并给出形式化反例",
		Analogy:         "像把钥匙当成门本身",
		Tags:            "逻辑,条件倒置",
		QualityScore:    0.9,
		FactVerified:    true,
		EvidenceType:    "global_fact",
		VoteUpCount:     30,
		SourcePublished: time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC),
	}
	if err := st.SaveArgumentUnit(ctx, better); err != nil {
		t.Fatalf("SaveArgumentUnit better: %v", err)
	}
	loaded, err = st.GetArgumentUnit(ctx, unit.ID)
	if err != nil {
		t.Fatalf("GetArgumentUnit: %v", err)
	}
	if loaded.QualityScore != 0.9 || !loaded.FactVerified || loaded.Approach == "" {
		t.Fatalf("better duplicate was not applied: %+v", loaded)
	}
	if loaded.SourcePublished.IsZero() {
		t.Fatalf("source_published lost: %+v", loaded)
	}

	// Second matching unit to verify ordering.
	second := &model.ArgumentUnit{
		SourceURL:    "https://zhuanlan.zhihu.com/p/integration-2-" + suffix,
		Quote:        "另一个条件倒置的例子",
		Approach:     "同样指出条件倒置",
		Analogy:      "把必要条件当充分条件",
		Tags:         "条件倒置",
		QualityScore: 0.75,
		EvidenceType: "zhihu_argument",
	}
	if err := st.SaveArgumentUnit(ctx, second); err != nil {
		t.Fatalf("SaveArgumentUnit second: %v", err)
	}
	cleanupIDs = append(cleanupIDs, second.ID)

	results, err := st.SearchArgumentUnits(ctx, []string{"条件倒置"}, 10)
	if err != nil {
		t.Fatalf("SearchArgumentUnits (FULLTEXT): %v", err)
	}
	foundTop := false
	for i, r := range results {
		if i > 0 && r.QualityScore > results[i-1].QualityScore {
			t.Fatalf("results not ordered by quality: %v", []float64{results[0].QualityScore, results[i].QualityScore})
		}
		if r.ID == unit.ID {
			foundTop = true
		}
	}
	if !foundTop {
		t.Fatalf("FULLTEXT search did not find the seeded unit (got %d rows)", len(results))
	}

	// A single-rune term cannot use ngram: this exercises the LIKE fallback on real SQL.
	fallback, err := st.SearchArgumentUnits(ctx, []string{"倒"}, 10)
	if err != nil {
		t.Fatalf("SearchArgumentUnits (LIKE fallback): %v", err)
	}
	if len(fallback) == 0 {
		t.Fatal("LIKE fallback returned no rows")
	}

	// --- quality feedback ---------------------------------------------------------
	if err := st.AdjustArgumentQuality(ctx, unit.ID, 0.5); err != nil {
		t.Fatalf("AdjustArgumentQuality: %v", err)
	}
	loaded, _ = st.GetArgumentUnit(ctx, unit.ID)
	if loaded.QualityScore != 1 {
		t.Fatalf("quality = %v, want clamped 1", loaded.QualityScore)
	}
	if err := st.AdjustArgumentQuality(ctx, unit.ID, -2); err != nil {
		t.Fatalf("AdjustArgumentQuality down: %v", err)
	}
	loaded, _ = st.GetArgumentUnit(ctx, unit.ID)
	if loaded.QualityScore != 0 {
		t.Fatalf("quality = %v, want clamped 0", loaded.QualityScore)
	}
	if err := st.AdjustArgumentQuality(ctx, "missing-unit", 0.1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing unit adjust error = %v, want ErrNotFound", err)
	}

	// --- traces / ping ------------------------------------------------------------
	trace := &model.LLMTraceLog{RunID: run.ID, Stage: "compose", Model: "deepseek-chat", PromptTokens: 100, CompletionTokens: 50, CachedTokens: 20, CacheHit: true, TTFTMS: 420}
	if err := st.LogLLMTrace(ctx, trace); err != nil {
		t.Fatalf("LogLLMTrace: %v", err)
	}
	if trace.ID == "" {
		t.Fatal("trace id must be assigned")
	}
	if got := queryStrings(t, ctx, st, "SELECT RUN_ID FROM llm_trace_log WHERE id = ?", trace.ID); len(got) != 1 || got[0] != run.ID {
		t.Fatalf("trace row not persisted: %v", got)
	}
	if err := st.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}

	// Cleanup so repeated smoke runs stay clean.
	cleanupCtx, cancelCleanup := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelCleanup()
	for _, id := range cleanupIDs {
		if _, err := st.DB().ExecContext(cleanupCtx, "DELETE FROM argument_unit WHERE id = ?", id); err != nil {
			t.Logf("cleanup unit %s: %v", id, err)
		}
	}
	if _, err := st.DB().ExecContext(cleanupCtx, "DELETE FROM llm_trace_log WHERE run_id = ?", run.ID); err != nil {
		t.Logf("cleanup traces: %v", err)
	}
	if _, err := st.DB().ExecContext(cleanupCtx, "DELETE FROM debate_run WHERE id = ?", run.ID); err != nil {
		t.Logf("cleanup run: %v", err)
	}
	if _, err := st.DB().ExecContext(cleanupCtx, "DELETE FROM debate_session WHERE id = ?", session.ID); err != nil {
		t.Logf("cleanup session: %v", err)
	}
}

// queryStrings runs a single-column query and returns the stringified rows.
func queryStrings(t *testing.T, ctx context.Context, st *MySQLStore, query string, args ...any) []string {
	t.Helper()
	rows, err := st.DB().QueryContext(ctx, query, args...)
	if err != nil {
		t.Fatalf("query %q: %v", summarizeStatement(query), err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, value)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return out
}

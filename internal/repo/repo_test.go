package repo

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	"fanzhesou/internal/model"
)

func newDecision(userKey, text string) *model.Decision {
	return &model.Decision{UserKey: userKey, DecisionText: text, Status: model.DecisionClarifying}
}

func TestMemoryDecisionLifecycle(t *testing.T) {
	ctx := context.Background()
	s := NewMemoryStore()
	defer s.Close()

	d := newDecision("anon:user-1", "要不要买扫地机器人")
	if err := s.CreateDecision(ctx, d); err != nil {
		t.Fatalf("CreateDecision: %v", err)
	}
	if d.ID == "" || d.CreatedAt.IsZero() {
		t.Fatal("CreateDecision must assign an id and timestamps")
	}
	got, err := s.GetDecision(ctx, d.ID, "anon:user-1")
	if err != nil {
		t.Fatalf("GetDecision: %v", err)
	}
	if got.DecisionText != d.DecisionText || got.Status != model.DecisionClarifying {
		t.Fatalf("GetDecision = %+v", got)
	}
	if _, err := s.GetDecision(ctx, d.ID, "anon:other"); err != ErrNotFound {
		t.Fatalf("cross-user read error = %v, want ErrNotFound", err)
	}

	got.Status = model.DecisionSearched
	got.ResultJSON = `{"evidence":[]}`
	if err := s.UpdateDecision(ctx, got); err != nil {
		t.Fatalf("UpdateDecision: %v", err)
	}
	reloaded, _ := s.GetDecision(ctx, d.ID, "anon:user-1")
	if reloaded.Status != model.DecisionSearched || reloaded.ResultJSON == "" {
		t.Fatalf("update not persisted: %+v", reloaded)
	}

	list, err := s.ListDecisions(ctx, "anon:user-1", 20)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListDecisions = %v, %v", list, err)
	}
	if _, err := s.ListDecisions(ctx, "anon:other", 20); err != nil {
		t.Fatalf("ListDecisions(other): %v", err)
	}
}

func TestMemoryFreeChargedIdempotence(t *testing.T) {
	ctx := context.Background()
	s := NewMemoryStore()
	d := newDecision("anon:u", "测试")
	if err := s.CreateDecision(ctx, d); err != nil {
		t.Fatalf("CreateDecision: %v", err)
	}
	first, err := s.SetFreeCharged(ctx, d.ID, true)
	if err != nil || !first {
		t.Fatalf("first SetFreeCharged = %v, %v", first, err)
	}
	second, err := s.SetFreeCharged(ctx, d.ID, true)
	if err != nil || second {
		t.Fatalf("second SetFreeCharged = %v, %v (must be a no-op)", second, err)
	}
	charged, err := s.FreeCharged(ctx, d.ID)
	if err != nil || !charged {
		t.Fatalf("FreeCharged = %v, %v", charged, err)
	}
	reverted, err := s.SetFreeCharged(ctx, d.ID, false)
	if err != nil || !reverted {
		t.Fatalf("revert = %v, %v", reverted, err)
	}
	charged, _ = s.FreeCharged(ctx, d.ID)
	if charged {
		t.Fatal("revert did not clear the flag")
	}
}

func seedFeedback(t *testing.T, s *MemoryStore) {
	t.Helper()
	ctx := context.Background()
	rows := []model.Feedback{
		{UserKey: "anon:a", Topic: "扫地机器人", DecisionSummary: "买了高端扫地机器人", Verdict: "regret_heavy", ActualExitCNY: 1000, ComplaintText: "每天还要倒尘盒，早知道不买", HitRegretPoints: []string{"耗材贵"}},
		{UserKey: "anon:b", Topic: "扫地机器人", DecisionSummary: "买给父母", Verdict: "regret_mild", ActualExitCNY: 500, ComplaintText: "老人不会用，吃灰"},
		{UserKey: "anon:c", Topic: "扫地机器人", DecisionSummary: "租房小户型", Verdict: "worth_it", ComplaintText: "小户型真香"},
		{UserKey: "anon:d", Topic: "健身年卡", DecisionSummary: "办了年卡", Verdict: "regret_heavy", ActualExitCNY: 2000, ComplaintText: "去了三次"},
	}
	for i := range rows {
		if err := s.AddFeedback(ctx, &rows[i]); err != nil {
			t.Fatalf("AddFeedback: %v", err)
		}
	}
}

func TestMemoryFeedbackStatsAndSearch(t *testing.T) {
	ctx := context.Background()
	s := NewMemoryStore()
	seedFeedback(t, s)

	stats, err := s.FeedbackStats(ctx, "扫地机器人")
	if err != nil {
		t.Fatalf("FeedbackStats: %v", err)
	}
	if stats.Total != 3 {
		t.Fatalf("Total = %d, want 3", stats.Total)
	}
	if want := 2.0 / 3.0; stats.RegretRatio < want-0.001 || stats.RegretRatio > want+0.001 {
		t.Fatalf("RegretRatio = %v, want %v", stats.RegretRatio, want)
	}
	if stats.AvgExitCostCNY != 750 {
		t.Fatalf("AvgExitCostCNY = %v, want 750 (only non-null costs)", stats.AvgExitCostCNY)
	}

	// Same-topic feedback is visible to the very next search (no cache).
	items, err := s.FeedbackForTopic(ctx, "扫地机器人", 10)
	if err != nil || len(items) != 3 {
		t.Fatalf("FeedbackForTopic = %d items, %v", len(items), err)
	}
	// A brand new post must be visible immediately.
	fresh := &model.Feedback{Topic: "扫地机器人", DecisionSummary: "刚买就降价", Verdict: "regret_mild", ComplaintText: "保价失败", ActualExitCNY: 300}
	if err := s.AddFeedback(ctx, fresh); err != nil {
		t.Fatalf("AddFeedback fresh: %v", err)
	}
	items, _ = s.FeedbackForTopic(ctx, "扫地机器人", 10)
	if len(items) != 4 {
		t.Fatalf("immediate visibility failed: got %d items", len(items))
	}
	stats, _ = s.FeedbackStats(ctx, "扫地机器人")
	if stats.Total != 4 || stats.AvgExitCostCNY < 600 {
		t.Fatalf("stats after fresh post = %+v", stats)
	}

	// Ngram-ish token search still finds other topics.
	other, err := s.FeedbackForTopic(ctx, "健身年卡", 10)
	if err != nil || len(other) != 1 || other[0].Topic != "健身年卡" {
		t.Fatalf("other topic = %+v, %v", other, err)
	}
	if _, err := s.FeedbackForTopic(ctx, "完全不存在的主题xyz", 10); err != nil {
		t.Fatalf("no-match query must not error: %v", err)
	}

	// Filtered list.
	regret, err := s.ListFeedback(ctx, "", "regret_heavy", 10)
	if err != nil || len(regret) != 2 {
		t.Fatalf("ListFeedback(regret_heavy) = %d, %v", len(regret), err)
	}
}

func TestMemoryFeedbackDoesNotLeakSlices(t *testing.T) {
	ctx := context.Background()
	s := NewMemoryStore()
	seedFeedback(t, s)
	items, err := s.FeedbackForTopic(ctx, "扫地机器人", 10)
	if err != nil || len(items) == 0 {
		t.Fatalf("FeedbackForTopic: %v", err)
	}
	var seeded *model.Feedback
	for i := range items {
		if len(items[i].HitRegretPoints) > 0 {
			seeded = &items[i]
			break
		}
	}
	if seeded == nil {
		t.Fatal("seed must carry hit points")
	}
	seeded.HitRegretPoints[0] = "tampered"
	again, _ := s.FeedbackForTopic(ctx, "扫地机器人", 10)
	for _, f := range again {
		if len(f.HitRegretPoints) > 0 && f.HitRegretPoints[0] == "tampered" {
			t.Fatal("store leaked its internal slice")
		}
	}
}

func TestMemoryMessages(t *testing.T) {
	ctx := context.Background()
	s := NewMemoryStore()
	d := newDecision("anon:u", "测试")
	if err := s.CreateDecision(ctx, d); err != nil {
		t.Fatalf("CreateDecision: %v", err)
	}
	if err := s.SaveMessageFor(ctx, d.ID, &model.SimMessage{Role: "user", Branch: "A卡", Content: "你好", Round: 1}); err != nil {
		t.Fatalf("SaveMessageFor: %v", err)
	}
	if err := s.SaveMessageFor(ctx, d.ID, &model.SimMessage{Role: "future_self", Branch: "A卡", Content: "后悔了", Citations: []int{1}, Suggestions: []string{"这个坑我能避开吗？", "展开说说"}, Round: 1}); err != nil {
		t.Fatalf("SaveMessageFor: %v", err)
	}
	if err := s.SaveMessageFor(ctx, d.ID, &model.SimMessage{Role: "future_self", Branch: "N卡", Content: "另一条路的后悔", Round: 1}); err != nil {
		t.Fatalf("SaveMessageFor N卡: %v", err)
	}
	msgs, err := s.ListMessages(ctx, d.ID)
	if err != nil || len(msgs) != 3 {
		t.Fatalf("ListMessages = %+v, %v", msgs, err)
	}
	if msgs[0].Branch != "A卡" || msgs[1].Branch != "A卡" || msgs[2].Branch != "N卡" {
		t.Fatalf("message branches did not round-trip: %+v", msgs)
	}
	if len(msgs[1].Citations) != 1 || len(msgs[1].Suggestions) != 2 {
		t.Fatalf("ListMessages lost citations/suggestions: %+v", msgs[1])
	}
	// The interface method without a decision id must not crash.
	if err := s.SaveMessage(ctx, &model.SimMessage{Role: "future_self", Content: "orphan"}); err != nil {
		t.Fatalf("SaveMessage: %v", err)
	}
}

func TestNormalizeMessageBranch(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", "default"},
		{"   ", "default"},
		{"default", "default"},
		{"A卡", "A卡"},
		{"  A卡  ", "A卡"},
	} {
		if got := normalizeMessageBranch(tc.in); got != tc.want {
			t.Fatalf("normalizeMessageBranch(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSchemaDeclaresMessageBranch(t *testing.T) {
	raw, err := os.ReadFile("../../migrations/schema.sql")
	if err != nil {
		t.Fatalf("read schema: %v", err)
	}
	schema := string(raw)
	if !strings.Contains(schema, "branch         VARCHAR(64)  NOT NULL DEFAULT 'default'") {
		t.Fatalf("schema.sql lacks the decision_messages.branch column:\n%s", schema)
	}
	if _, err := SplitStatements(schema); err != nil {
		t.Fatalf("schema.sql does not split cleanly: %v", err)
	}
}

func TestSplitStatements(t *testing.T) {
	script := `-- comment with ; semicolon
CREATE TABLE a (x INT DEFAULT 0);
/* block; comment */
INSERT INTO a (x) VALUES ('semi;colon'), ("double;quote");
CREATE TABLE ` + "`b`" + ` (y VARCHAR(10) DEFAULT 'it''s');
`
	stmts, err := SplitStatements(script)
	if err != nil {
		t.Fatalf("SplitStatements: %v", err)
	}
	if len(stmts) != 3 {
		t.Fatalf("got %d statements: %#v", len(stmts), stmts)
	}
	if stmts[1] != `INSERT INTO a (x) VALUES ('semi;colon'), ("double;quote")` {
		t.Fatalf("quoted semicolons split incorrectly: %q", stmts[1])
	}
	if _, err := SplitStatements("SELECT 'unterminated;"); err == nil {
		t.Fatal("unterminated quote must error")
	}
}

func TestNewFallsBackToMemory(t *testing.T) {
	ctx := context.Background()
	if s, mode := New(ctx, "", "migrations/schema.sql"); mode != ModeMemory || s == nil {
		t.Fatalf("empty dsn: mode = %q", mode)
	}
	if s, mode := New(ctx, "not-a-dsn", "migrations/schema.sql"); mode != ModeMemory || s == nil {
		t.Fatalf("bad dsn: mode = %q", mode)
	}
	if s, mode := New(ctx, "fanzhesou:pw@tcp(127.0.0.1:1)/fanzhesou?timeout=200ms", ""); mode != ModeMemory || s == nil {
		t.Fatalf("unreachable dsn: mode = %q", mode)
	}
}

// TestBranchMigrationUpgradesLegacyTable exercises the upgrade path that a fresh
// CREATE TABLE cannot: a v0.4 decision_messages table without `branch` or
// suggestions_json must gain both, old rows must read the 'default' branch, the
// (decision_id, branch, round, created_at) index must be created, and a second
// startup run must be a no-op.
//
// It is destructive and therefore doubly opt-in: FZS_MYSQL_TEST_DSN must point at
// a scratch database and FZS_MYSQL_MIGRATION_TEST=1 must be set. As a safety net
// the test refuses to touch a database that also contains the product decisions /
// decision_feedback tables (i.e. the demo or production schema).
func TestBranchMigrationUpgradesLegacyTable(t *testing.T) {
	dsn := os.Getenv("FZS_MYSQL_TEST_DSN")
	if dsn == "" || os.Getenv("FZS_MYSQL_MIGRATION_TEST") != "1" {
		t.Skip("set FZS_MYSQL_TEST_DSN to a scratch MySQL database and FZS_MYSQL_MIGRATION_TEST=1 for the destructive upgrade test")
	}
	ctx := context.Background()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping scratch DB: %v", err)
	}
	var productTables int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema = DATABASE() AND table_name IN ('decisions', 'decision_feedback')`).Scan(&productTables); err != nil {
		t.Fatalf("inspect scratch DB: %v", err)
	}
	if productTables > 0 {
		t.Fatalf("refusing to run a destructive migration test against a database with product tables")
	}
	t.Cleanup(func() { _, _ = db.ExecContext(context.Background(), `DROP TABLE IF EXISTS decision_messages`) })

	for index, stmt := range []string{
		`DROP TABLE IF EXISTS decision_messages`,
		`CREATE TABLE decision_messages (
			id CHAR(36) NOT NULL,
			decision_id CHAR(36) NOT NULL DEFAULT '',
			role VARCHAR(16) NOT NULL DEFAULT 'future_self',
			content TEXT NOT NULL,
			citations_json TEXT NOT NULL,
			round TINYINT UNSIGNED NOT NULL DEFAULT 0,
			created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
			PRIMARY KEY (id),
			KEY idx_messages_decision_round (decision_id, round, created_at)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`INSERT INTO decision_messages (id, decision_id, role, content, citations_json, round)
			VALUES ('legacy-message-1', 'legacy-decision', 'future_self', '旧对话', '[]', 1)`,
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("legacy fixture statement %d: %v", index+1, err)
		}
	}

	if err := ensureSuggestionsColumn(ctx, db); err != nil {
		t.Fatalf("ensureSuggestionsColumn: %v", err)
	}
	if err := ensureBranchColumn(ctx, db); err != nil {
		t.Fatalf("ensureBranchColumn: %v", err)
	}
	if err := ensureBranchIndex(ctx, db); err != nil {
		t.Fatalf("ensureBranchIndex: %v", err)
	}

	var branchDefault string
	if err := db.QueryRowContext(ctx, `SELECT COLUMN_DEFAULT FROM information_schema.columns
		WHERE table_schema = DATABASE() AND table_name = 'decision_messages' AND column_name = 'branch'`).Scan(&branchDefault); err != nil {
		t.Fatalf("branch column missing after upgrade: %v", err)
	}
	if branchDefault != "default" {
		t.Fatalf("branch column default = %q, want default", branchDefault)
	}
	var suggestionsCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema = DATABASE() AND table_name = 'decision_messages' AND column_name = 'suggestions_json'`).Scan(&suggestionsCount); err != nil || suggestionsCount != 1 {
		t.Fatalf("suggestions_json missing after upgrade: count=%d err=%v", suggestionsCount, err)
	}
	var branch string
	if err := db.QueryRowContext(ctx, `SELECT branch FROM decision_messages WHERE id = 'legacy-message-1'`).Scan(&branch); err != nil {
		t.Fatalf("read legacy row: %v", err)
	}
	if branch != "default" {
		t.Fatalf("legacy row branch = %q, want the default backfill", branch)
	}

	rows, err := db.QueryContext(ctx, `SELECT column_name FROM information_schema.statistics
		WHERE table_schema = DATABASE() AND table_name = 'decision_messages'
		AND index_name = 'idx_messages_decision_branch' ORDER BY seq_in_index`)
	if err != nil {
		t.Fatalf("read branch index: %v", err)
	}
	defer rows.Close()
	columns := make([]string, 0, 4)
	for rows.Next() {
		var column string
		if err := rows.Scan(&column); err != nil {
			t.Fatalf("scan branch index: %v", err)
		}
		columns = append(columns, column)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate branch index: %v", err)
	}
	if got := strings.Join(columns, ","); got != "decision_id,branch,round,created_at" {
		t.Fatalf("branch index columns = %q, want decision_id,branch,round,created_at", got)
	}

	// Re-running the startup helpers must be a no-op, not an error.
	if err := ensureSuggestionsColumn(ctx, db); err != nil {
		t.Fatalf("second ensureSuggestionsColumn: %v", err)
	}
	if err := ensureBranchColumn(ctx, db); err != nil {
		t.Fatalf("second ensureBranchColumn: %v", err)
	}
	if err := ensureBranchIndex(ctx, db); err != nil {
		t.Fatalf("second ensureBranchIndex: %v", err)
	}
}

// TestMySQLIntegration is opt-in: FZS_MYSQL_TEST_DSN must point at the docker MySQL.
func TestMySQLIntegration(t *testing.T) {
	dsn := os.Getenv("FZS_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("set FZS_MYSQL_TEST_DSN to run the MySQL integration test")
	}
	ctx := context.Background()
	s, err := NewMySQL(ctx, dsn, "../../migrations/schema.sql")
	if err != nil {
		t.Fatalf("NewMySQL: %v", err)
	}
	defer s.Close()

	d := newDecision("anon:mysql-test", "MySQL 集成测试")
	if err := s.CreateDecision(ctx, d); err != nil {
		t.Fatalf("CreateDecision: %v", err)
	}
	defer func() { _ = s.DeleteDecision(ctx, d.ID, "") }()

	// free_charged must be an atomic once-only flag persisted in MySQL.
	if newly, err := s.SetFreeCharged(ctx, d.ID, true); err != nil || !newly {
		t.Fatalf("SetFreeCharged first = %v, %v", newly, err)
	}
	if newly, err := s.SetFreeCharged(ctx, d.ID, true); err != nil || newly {
		t.Fatalf("SetFreeCharged second = %v, %v (must be a no-op)", newly, err)
	}
	if charged, err := s.FreeCharged(ctx, d.ID); err != nil || !charged {
		t.Fatalf("FreeCharged = %v, %v", charged, err)
	}
	if reverted, err := s.SetFreeCharged(ctx, d.ID, false); err != nil || !reverted {
		t.Fatalf("SetFreeCharged revert = %v, %v", reverted, err)
	}

	charg := &model.Feedback{
		UserKey: "anon:mysql-test", Topic: "集成测试主题", DecisionSummary: "摘要",
		Verdict: "regret_heavy", ActualExitCNY: 123.45, ComplaintText: "很后悔",
		HitRegretPoints: []string{"贵"},
	}
	if err := s.AddFeedback(ctx, charg); err != nil {
		t.Fatalf("AddFeedback: %v", err)
	}
	defer func() { _ = s.DeleteFeedback(ctx, charg.ID, "") }()

	stats, err := s.FeedbackStats(ctx, "集成测试主题")
	if err != nil {
		t.Fatalf("FeedbackStats: %v", err)
	}
	if stats.Total < 1 || stats.AvgExitCostCNY <= 0 {
		t.Fatalf("stats = %+v", stats)
	}
	items, err := s.FeedbackForTopic(ctx, "集成测试主题", 5)
	if err != nil {
		t.Fatalf("FeedbackForTopic: %v", err)
	}
	found := false
	for _, f := range items {
		if f.ID == charg.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("just-written feedback not visible through ngram search")
	}
	if err := s.SaveMessageFor(ctx, d.ID, &model.SimMessage{Role: "future_self", Branch: "A卡", Content: "我会后悔", Round: 1}); err != nil {
		t.Fatalf("SaveMessageFor: %v", err)
	}
	if err := s.SaveMessageFor(ctx, d.ID, &model.SimMessage{Role: "future_self", Branch: "N卡", Content: "另一条路也会后悔", Round: 1}); err != nil {
		t.Fatalf("SaveMessageFor N卡: %v", err)
	}
	if err := s.SaveMessageFor(ctx, d.ID, &model.SimMessage{Role: "future_self", Content: "默认分支", Round: 1}); err != nil {
		t.Fatalf("SaveMessageFor default: %v", err)
	}
	msgs, err := s.ListMessages(ctx, d.ID)
	if err != nil || len(msgs) != 3 {
		t.Fatalf("ListMessages = %+v, %v", msgs, err)
	}
	branches := map[string]bool{}
	for _, message := range msgs {
		branches[message.Branch] = true
	}
	for _, want := range []string{"A卡", "N卡", "default"} {
		if !branches[want] {
			t.Fatalf("branch %q missing from ListMessages: %+v", want, msgs)
		}
	}
}

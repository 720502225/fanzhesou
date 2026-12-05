package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestSplitStatementsBasic(t *testing.T) {
	got, err := SplitStatements("CREATE TABLE a (id INT);\nCREATE TABLE b (id INT);\n")
	if err != nil {
		t.Fatalf("SplitStatements: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("statements = %d, want 2: %#v", len(got), got)
	}
	if got[0] != "CREATE TABLE a (id INT)" || got[1] != "CREATE TABLE b (id INT)" {
		t.Fatalf("statements = %#v", got)
	}
}

func TestSplitStatementsCommentsAndStrings(t *testing.T) {
	script := `
-- a line comment; with a semicolon
CREATE TABLE t (
  id INT,
  note VARCHAR(40) DEFAULT 'a;b'
);
# another comment; also with semicolon
INSERT INTO t VALUES ('it''s; fine', "double; quoted", ` + "`back;tick`" + `);
/* block comment; with semicolon */
SELECT 1;
`
	got, err := SplitStatements(script)
	if err != nil {
		t.Fatalf("SplitStatements: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("statements = %d, want 3:\n%#v", len(got), got)
	}
	if !strings.Contains(got[1], "'it''s; fine'") {
		t.Fatalf("literal with semicolon was split: %q", got[1])
	}
	if !strings.Contains(got[1], "`back;tick`") {
		t.Fatalf("backtick literal with semicolon was split: %q", got[1])
	}
	if strings.Contains(got[0], "line comment") || strings.Contains(got[2], "block comment") {
		t.Fatalf("comments were not stripped: %#v", got)
	}
}

func TestSplitStatementsEscapedQuote(t *testing.T) {
	script := `INSERT INTO t VALUES ('a\';b');
INSERT INTO t VALUES ("c\";d");`
	got, err := SplitStatements(script)
	if err != nil {
		t.Fatalf("SplitStatements: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("statements = %d, want 2: %#v", len(got), got)
	}
	if !strings.Contains(got[0], `'a\';b'`) {
		t.Fatalf("escaped single quote mishandled: %q", got[0])
	}
	if !strings.Contains(got[1], `"c\";d"`) {
		t.Fatalf("escaped double quote mishandled: %q", got[1])
	}
}

func TestSplitStatementsExecutableComment(t *testing.T) {
	got, err := SplitStatements("/*!40101 SET NAMES utf8mb4 */;\nSELECT 2;")
	if err != nil {
		t.Fatalf("SplitStatements: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("statements = %d, want 2: %#v", len(got), got)
	}
	if got[0] != "/*!40101 SET NAMES utf8mb4 */" {
		t.Fatalf("executable comment mangled: %q", got[0])
	}
}

func TestSplitStatementsEdgeCases(t *testing.T) {
	cases := []struct {
		name    string
		script  string
		want    int
		wantErr bool
	}{
		{"empty", "", 0, false},
		{"comments only", "-- one;\n/* two; */\n# three\n", 0, false},
		{"no trailing semicolon", "SELECT 1", 1, false},
		{"blank statements", ";;; SELECT 1;;", 1, false},
		{"crlf", "SELECT 1;\r\nSELECT 2;\r\n", 2, false},
		{"double dash inside string", "SELECT '--not a comment';", 1, false},
		{"unterminated single quote", "SELECT 'oops;", 0, true},
		{"unterminated double quote", `SELECT "oops;`, 0, true},
		{"unterminated backtick", "SELECT `oops;", 0, true},
		{"unterminated block comment", "SELECT 1; /* oops", 0, true},
		{"unterminated executable comment", "/*!40101 SET NAMES utf8mb4", 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SplitStatements(tc.script)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("want error, got %#v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("SplitStatements: %v", err)
			}
			if len(got) != tc.want {
				t.Fatalf("statements = %d, want %d: %#v", len(got), tc.want, got)
			}
		})
	}
}

var createTableRe = regexp.MustCompile(`(?i)^CREATE TABLE IF NOT EXISTS ([a-z_]+)`)

func TestSchemaFileContract(t *testing.T) {
	path := filepath.Join("..", "..", "migrations", "schema.sql")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	statements, err := SplitStatements(string(raw))
	if err != nil {
		t.Fatalf("SplitStatements: %v", err)
	}
	if len(statements) != 4 {
		t.Fatalf("schema must contain exactly 4 statements, got %d", len(statements))
	}

	wantTables := map[string]bool{
		"debate_session": false,
		"debate_run":     false,
		"argument_unit":  false,
		"llm_trace_log":  false,
	}
	for _, stmt := range statements {
		match := createTableRe.FindStringSubmatch(stmt)
		if match == nil {
			t.Fatalf("statement is not an idempotent CREATE TABLE: %q", summarizeStatement(stmt))
		}
		name := match[1]
		if _, ok := wantTables[name]; !ok {
			t.Fatalf("unexpected table %q", name)
		}
		wantTables[name] = true
		if !strings.Contains(stmt, "ENGINE=InnoDB") {
			t.Errorf("%s must use InnoDB", name)
		}
		if !strings.Contains(stmt, "utf8mb4") {
			t.Errorf("%s must use utf8mb4", name)
		}
	}
	for name, seen := range wantTables {
		if !seen {
			t.Errorf("missing table %q", name)
		}
	}

	schema := string(raw)
	for _, want := range []string{
		"FULLTEXT KEY ft_argument (quote, approach, analogy, tags) WITH PARSER ngram",
		"UNIQUE KEY uq_unit_url_hash (source_url_hash)",
		"quality_score    DECIMAL(4,3)",
		"KEY idx_run_status_created (status, created_at)",
		"CONSTRAINT fk_run_session FOREIGN KEY (session_id)",
		"KEY idx_trace_run (run_id, created_at)",
	} {
		if !strings.Contains(schema, want) {
			t.Errorf("schema.sql missing %q", want)
		}
	}

	// Forbidden content is checked on executable statements only: the header comment
	// intentionally documents that triggers/procedures are not used.
	executable := strings.ToUpper(strings.Join(statements, "\n"))
	for _, forbidden := range []string{
		"CREATE TRIGGER", "DELIMITER", "CREATE PROCEDURE",
		"PROMPT_TEXT", "PROMPT_JSON", "API_KEY", "REQUEST_BODY",
	} {
		if strings.Contains(executable, forbidden) {
			t.Errorf("schema statements must not contain %q", forbidden)
		}
	}
}

func TestStripNgramParser(t *testing.T) {
	stmt := "CREATE TABLE t (id INT, FULLTEXT KEY ft (a) WITH PARSER ngram)"
	stripped, ok := stripNgramParser(stmt)
	if !ok {
		t.Fatal("expected the ngram clause to be detected")
	}
	if strings.Contains(strings.ToUpper(stripped), "WITH PARSER NGRAM") {
		t.Fatalf("clause not stripped: %q", stripped)
	}
	if !strings.Contains(stripped, "FULLTEXT KEY ft (a)") {
		t.Fatalf("index definition damaged: %q", stripped)
	}
	if _, ok := stripNgramParser("CREATE TABLE t (id INT)"); ok {
		t.Fatal("plain statement must not report an ngram clause")
	}
}

func TestSummarizeStatement(t *testing.T) {
	if got := summarizeStatement("SELECT\n  1"); got != "SELECT 1" {
		t.Fatalf("summarize = %q", got)
	}
	long := strings.Repeat("长", 200)
	got := summarizeStatement(long)
	if len([]rune(got)) != 123 { // 120 runes + "..."
		t.Fatalf("summary rune length = %d", len([]rune(got)))
	}
	if !strings.HasSuffix(got, "...") {
		t.Fatal("long statement summary must be truncated")
	}
}

func TestApplySchemaArgumentValidation(t *testing.T) {
	ctx := context.Background()
	if err := ApplySchema(ctx, nil, "x.sql"); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("nil db error = %v", err)
	}
	if err := ApplySchema(ctx, &sql.DB{}, ""); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("empty path error = %v", err)
	}
	if err := ApplySchema(ctx, &sql.DB{}, filepath.Join(t.TempDir(), "missing.sql")); err == nil {
		t.Fatal("missing schema file must fail")
	}
	broken := filepath.Join(t.TempDir(), "broken.sql")
	if err := os.WriteFile(broken, []byte("SELECT 'unterminated;"), 0o600); err != nil {
		t.Fatalf("write broken schema: %v", err)
	}
	if err := ApplySchema(ctx, &sql.DB{}, broken); err == nil {
		t.Fatal("schema with an unterminated literal must fail before touching the DB")
	}
	empty := filepath.Join(t.TempDir(), "empty.sql")
	if err := os.WriteFile(empty, []byte("-- only comments\n"), 0o600); err != nil {
		t.Fatalf("write empty schema: %v", err)
	}
	if err := ApplySchema(ctx, &sql.DB{}, empty); err == nil {
		t.Fatal("schema without statements must fail")
	}
}

func TestEnsureSchemaRequiresOpenStore(t *testing.T) {
	var st *MySQLStore
	if err := st.EnsureSchema(context.Background(), "x.sql"); !errors.Is(err, ErrClosed) {
		t.Fatalf("nil store EnsureSchema error = %v", err)
	}
	if st.DB() != nil {
		t.Fatal("nil store DB must be nil")
	}
}

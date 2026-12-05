package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/go-sql-driver/mysql"
)

// fulltextIndexName is the ngram index required by docs/api_contract.md §4.
const fulltextIndexName = "ft_argument"

// ApplySchema applies migrations/schema.sql to db. It is idempotent: the file only uses
// CREATE TABLE IF NOT EXISTS, and a missing ngram FULLTEXT index on a pre-existing table
// is added when possible.
//
// The backend (not docker-entrypoint) is responsible for this because Docker Desktop's
// Linux VM cannot bind-mount /mnt/d. A server without the ngram parser still starts:
// the FULLTEXT step is reported as a warning and search degrades to LIKE.
func ApplySchema(ctx context.Context, db *sql.DB, schemaPath string) error {
	if db == nil {
		return fmt.Errorf("%w: nil *sql.DB", ErrInvalidArgument)
	}
	schemaPath = strings.TrimSpace(schemaPath)
	if schemaPath == "" {
		return fmt.Errorf("%w: schema path is empty", ErrInvalidArgument)
	}
	raw, err := os.ReadFile(schemaPath)
	if err != nil {
		return fmt.Errorf("store: read schema %s: %w", schemaPath, err)
	}
	statements, err := SplitStatements(string(raw))
	if err != nil {
		return fmt.Errorf("store: parse schema %s: %w", schemaPath, err)
	}
	if len(statements) == 0 {
		return fmt.Errorf("store: schema %s contains no executable statements", schemaPath)
	}
	for i, stmt := range statements {
		if err := execSchemaStatement(ctx, db, stmt); err != nil {
			return fmt.Errorf("store: apply schema statement %d/%d (%q): %w",
				i+1, len(statements), summarizeStatement(stmt), err)
		}
	}
	if err := ensureArgumentFulltext(ctx, db); err != nil {
		slog.Default().Warn("store: argument_unit FULLTEXT ngram index unavailable; searches fall back to LIKE",
			"error", err)
	}
	return nil
}

// execSchemaStatement runs one DDL statement, retrying once without the ngram parser
// clause so a parser-less MySQL build still gets the four core tables.
func execSchemaStatement(ctx context.Context, db *sql.DB, stmt string) error {
	ctx, cancel := withTimeout(ctx, schemaStmtTimeout)
	defer cancel()
	_, err := db.ExecContext(ctx, stmt)
	if err == nil {
		return nil
	}
	stripped, ok := stripNgramParser(stmt)
	if !ok {
		return err
	}
	if _, retryErr := db.ExecContext(ctx, stripped); retryErr != nil {
		return fmt.Errorf("%w (retry without ngram parser failed: %v)", err, retryErr)
	}
	slog.Default().Warn("store: ngram parser unavailable; created argument_unit without FULLTEXT index",
		"error", err)
	return nil
}

// ensureArgumentFulltext adds the ngram FULLTEXT index when an older table lacks it.
func ensureArgumentFulltext(ctx context.Context, db *sql.DB) error {
	ctx, cancel := withTimeout(ctx, schemaStmtTimeout)
	defer cancel()

	var count int
	err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'argument_unit' AND INDEX_NAME = ?`,
		fulltextIndexName).Scan(&count)
	if err != nil {
		return fmt.Errorf("inspect argument_unit index: %w", err)
	}
	if count > 0 {
		return nil
	}
	_, err = db.ExecContext(ctx, `
		ALTER TABLE argument_unit
		ADD FULLTEXT KEY `+fulltextIndexName+` (quote, approach, analogy, tags) WITH PARSER ngram`)
	if err != nil {
		var me *mysql.MySQLError
		if errors.As(err, &me) && me.Number == 1061 { // duplicate key name: concurrent apply
			return nil
		}
		return fmt.Errorf("add FULLTEXT ngram index: %w", err)
	}
	return nil
}

// stripNgramParser removes the "WITH PARSER ngram" clause from a DDL statement.
func stripNgramParser(stmt string) (string, bool) {
	// The marker is ASCII, so upper-casing preserves byte offsets in stmt.
	const marker = "WITH PARSER NGRAM"
	idx := strings.Index(strings.ToUpper(stmt), marker)
	if idx < 0 {
		return "", false
	}
	return stmt[:idx] + stmt[idx+len(marker):], true
}

// summarizeStatement renders a short, single-line description of a statement for error
// messages. It never contains secrets (schemas only).
func summarizeStatement(stmt string) string {
	flat := strings.Join(strings.Fields(stmt), " ")
	const limit = 120
	runes := []rune(flat)
	if len(runes) <= limit {
		return flat
	}
	return string(runes[:limit]) + "..."
}

// SplitStatements splits a MySQL script into individual statements.
//
// It is deliberately more careful than strings.Split(";"):
//   - semicolons inside '...', "..." and `...` literals are ignored,
//   - backslash escapes and doubled-quote escapes are honoured,
//   - `-- `, `#` and `/* ... */` comments (which may contain semicolons) are removed,
//   - MySQL executable comments (`/*! ... */`) are preserved verbatim,
//   - empty/comment-only statements are dropped.
//
// The parser does not implement the mysql client's DELIMITER command: schema.sql must
// not contain triggers or stored procedures (it does not, by contract).
func SplitStatements(script string) ([]string, error) {
	var (
		statements []string
		current    strings.Builder
	)
	flush := func() {
		stmt := strings.TrimSpace(current.String())
		current.Reset()
		if stmt != "" {
			statements = append(statements, stmt)
		}
	}

	i, n := 0, len(script)
	for i < n {
		c := script[i]
		switch {
		case c == '-' && i+1 < n && script[i+1] == '-' && (i+2 == n || script[i+2] <= ' '):
			i = skipLineComment(script, i)
			current.WriteByte(' ')
		case c == '#':
			i = skipLineComment(script, i)
			current.WriteByte(' ')
		case c == '/' && i+1 < n && script[i+1] == '*':
			if i+2 < n && script[i+2] == '!' {
				// Executable comment: preserve the whole construct as statement text.
				rel := strings.Index(script[i+2:], "*/")
				if rel < 0 {
					return nil, fmt.Errorf("unterminated executable comment at byte %d", i)
				}
				stop := i + 2 + rel + 2
				current.WriteString(script[i:stop])
				i = stop
				continue
			}
			rel := strings.Index(script[i+2:], "*/")
			if rel < 0 {
				return nil, fmt.Errorf("unterminated block comment at byte %d", i)
			}
			i += 2 + rel + 2
			current.WriteByte(' ')
		case c == '\'' || c == '"' || c == '`':
			stop, err := scanQuoted(script, i)
			if err != nil {
				return nil, err
			}
			current.WriteString(script[i:stop])
			i = stop
		case c == ';':
			flush()
			i++
		default:
			current.WriteByte(c)
			i++
		}
	}
	flush()
	return statements, nil
}

// skipLineComment returns the index just past the next newline (or len(script)).
func skipLineComment(script string, start int) int {
	if nl := strings.IndexByte(script[start:], '\n'); nl >= 0 {
		return start + nl + 1
	}
	return len(script)
}

// scanQuoted returns the index just past the closing quote of the literal at start.
func scanQuoted(script string, start int) (int, error) {
	quote := script[start]
	for i := start + 1; i < len(script); i++ {
		c := script[i]
		if c == '\\' && quote != '`' {
			i++ // skip escaped byte
			continue
		}
		if c != quote {
			continue
		}
		if i+1 < len(script) && script[i+1] == quote { // doubled quote escape
			i++
			continue
		}
		return i + 1, nil
	}
	return 0, fmt.Errorf("unterminated %q literal starting at byte %d", string(quote), start)
}

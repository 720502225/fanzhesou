package repo

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"time"
)

// ApplySchema reads schemaPath and executes every statement. The file is
// idempotent by design (CREATE TABLE IF NOT EXISTS, CREATE INDEX only after a check),
// so applying it at every startup is safe.
func ApplySchema(ctx context.Context, db *sql.DB, schemaPath string) error {
	if db == nil {
		return fmt.Errorf("%w: nil database", ErrInvalidArgument)
	}
	raw, err := os.ReadFile(schemaPath)
	if err != nil {
		return fmt.Errorf("repo: read schema %s: %w", schemaPath, err)
	}
	stmts, err := SplitStatements(string(raw))
	if err != nil {
		return fmt.Errorf("repo: parse schema %s: %w", schemaPath, err)
	}
	execCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for i, stmt := range stmts {
		if _, err := db.ExecContext(execCtx, stmt); err != nil {
			return fmt.Errorf("repo: schema statement %d failed: %w", i+1, err)
		}
	}
	return nil
}

// ensureSuggestionsColumn upgrades an existing demo database in place. New
// databases get the column from schema.sql; the information_schema check keeps
// startup idempotent without relying on MySQL-version-specific ADD IF NOT EXISTS.
func ensureSuggestionsColumn(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return nil
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema = DATABASE() AND table_name = 'decision_messages' AND column_name = 'suggestions_json'`).Scan(&count); err != nil {
		return fmt.Errorf("repo: inspect message columns: %w", err)
	}
	if count > 0 {
		return nil
	}
	if _, err := db.ExecContext(ctx, `ALTER TABLE decision_messages ADD COLUMN suggestions_json TEXT NULL`); err != nil {
		return fmt.Errorf("repo: add suggestions_json: %w", err)
	}
	return nil
}

// ensureBranchColumn adds the per-branch conversation column to a database that
// predates branch-isolated future-self chats. It is idempotent through
// information_schema exactly like ensureSuggestionsColumn. Existing rows read
// 'default', so old conversations remain the buy_or_not/default branch; a
// compare conversation starts a fresh branch history.
func ensureBranchColumn(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return nil
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema = DATABASE() AND table_name = 'decision_messages' AND column_name = 'branch'`).Scan(&count); err != nil {
		return fmt.Errorf("repo: inspect message branch column: %w", err)
	}
	if count > 0 {
		return nil
	}
	if _, err := db.ExecContext(ctx, `ALTER TABLE decision_messages ADD COLUMN branch VARCHAR(64) NOT NULL DEFAULT 'default' AFTER decision_id`); err != nil {
		return fmt.Errorf("repo: add branch column: %w", err)
	}
	return nil
}

// ensureBranchIndex adds the branch-history lookup index to an upgraded DB.
// CREATE TABLE IF NOT EXISTS in schema.sql does not alter an existing table, so
// the index needs its own idempotent information_schema check.
func ensureBranchIndex(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return nil
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.statistics
		WHERE table_schema = DATABASE() AND table_name = 'decision_messages' AND index_name = 'idx_messages_decision_branch'`).Scan(&count); err != nil {
		return fmt.Errorf("repo: inspect message branch index: %w", err)
	}
	if count > 0 {
		return nil
	}
	if _, err := db.ExecContext(ctx, `ALTER TABLE decision_messages ADD INDEX idx_messages_decision_branch (decision_id, branch, round, created_at)`); err != nil {
		return fmt.Errorf("repo: add message branch index: %w", err)
	}
	return nil
}

// SplitStatements splits a MySQL script on top-level semicolons while respecting
// single/double-quoted strings, backticks and MySQL comments. DELIMITER is not
// supported on purpose: the schema must stay statement-per-semicolon.
func SplitStatements(script string) ([]string, error) {
	var (
		out      []string
		b        strings.Builder
		inSingle bool
		inDouble bool
		inBack   bool
		inLine   bool
		inBlock  bool
		escaped  bool
	)
	runes := []rune(script)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		if inLine {
			if c == '\n' {
				inLine = false
				b.WriteRune('\n')
			}
			continue
		}
		if inBlock {
			if c == '*' && i+1 < len(runes) && runes[i+1] == '/' {
				inBlock = false
				i++
			}
			continue
		}
		if escaped && (inSingle || inDouble) {
			b.WriteRune(c)
			escaped = false
			continue
		}
		if (inSingle || inDouble) && c == '\\' {
			b.WriteRune(c)
			escaped = true
			continue
		}
		switch {
		case inSingle:
			b.WriteRune(c)
			if c == '\'' {
				if i+1 < len(runes) && runes[i+1] == '\'' {
					b.WriteRune(runes[i+1])
					i++
					continue
				}
				inSingle = false
			}
			continue
		case inDouble:
			b.WriteRune(c)
			if c == '"' {
				inDouble = false
			}
			continue
		case inBack:
			b.WriteRune(c)
			if c == '`' {
				inBack = false
			}
			continue
		}
		switch {
		case c == '-' && i+1 < len(runes) && runes[i+1] == '-' &&
			(i+2 >= len(runes) || runes[i+2] == ' ' || runes[i+2] == '\t' || runes[i+2] == '\n' || runes[i+2] == '\r'):
			inLine = true
			i++
		case c == '#':
			inLine = true
		case c == '/' && i+1 < len(runes) && runes[i+1] == '*':
			inBlock = true
			i++
		case c == '\'':
			inSingle = true
			b.WriteRune(c)
		case c == '"':
			inDouble = true
			b.WriteRune(c)
		case c == '`':
			inBack = true
			b.WriteRune(c)
		case c == ';':
			stmt := strings.TrimSpace(b.String())
			b.Reset()
			if stmt != "" {
				out = append(out, stmt)
			}
		default:
			b.WriteRune(c)
		}
	}
	if inSingle || inDouble || inBack || inBlock {
		return nil, fmt.Errorf("unterminated quote or comment")
	}
	if tail := strings.TrimSpace(b.String()); tail != "" {
		out = append(out, tail)
	}
	return out, nil
}

package store

import (
	"strings"
	"sync"
	"time"

	"fanzhesou/internal/model"
)

// unitColumns is the shared projection for every argument_unit read. Keep it in sync with
// the order used by scanUnit.
const unitColumns = `id, source_url, source_url_hash, source_title, quote, approach, analogy, tags,
	quality_score, fact_verified, evidence_type, authority_level, vote_up_count,
	source_published, created_at, updated_at`

// fulltextSearchQuery builds the ngram FULLTEXT query. It returns ok=false when no term
// can produce ngram tokens (single-rune terms), in which case the caller must use LIKE.
//
// Safety: every term becomes a *quoted phrase* in boolean mode, so a caller-supplied term
// can never inject boolean operators into the MATCH ... AGAINST expression.
func fulltextSearchQuery(terms []string, limit int) (query string, args []any, ok bool) {
	phrase, ok := fulltextPhrase(terms)
	if !ok {
		return "", nil, false
	}
	query = "SELECT " + unitColumns + " FROM argument_unit" +
		" WHERE MATCH(quote, approach, analogy, tags) AGAINST (? IN BOOLEAN MODE)" +
		" ORDER BY quality_score DESC, updated_at DESC, id ASC LIMIT ?"
	return query, []any{phrase, limit}, true
}

// fulltextPhrase renders normalized terms as a boolean-mode OR of quoted phrases.
func fulltextPhrase(terms []string) (string, bool) {
	var b strings.Builder
	count := 0
	for _, term := range terms {
		clean := sanitizeFulltextTerm(term)
		// The ngram parser uses bigrams by default (ngram_token_size=2); a shorter term
		// cannot match, so it must be handled by the LIKE path instead.
		if len([]rune(clean)) < 2 {
			continue
		}
		if count > 0 {
			b.WriteByte(' ')
		}
		b.WriteByte('"')
		b.WriteString(clean)
		b.WriteByte('"')
		count++
	}
	return b.String(), count > 0
}

// sanitizeFulltextTerm strips every character with meaning to the boolean fulltext
// parser, collapsing the rest to single spaces inside a phrase.
func sanitizeFulltextTerm(term string) string {
	var b strings.Builder
	b.Grow(len(term))
	for _, r := range term {
		switch r {
		case '"', '\'', '`', '+', '-', '>', '<', '(', ')', '~', '*', '@', '\\', '%', '_', ';', ':', '!', '$':
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// likeSearchQuery builds the graceful fallback query used when the ngram FULLTEXT index
// or parser is unavailable. It is fully parameterized; LIKE wildcards inside user terms
// are escaped so a term can only ever match literal text.
func likeSearchQuery(terms []string, limit int) (query string, args []any) {
	clauses := make([]string, 0, len(terms))
	args = make([]any, 0, len(terms)*4+1)
	for _, term := range terms {
		pattern := "%" + escapeLike(term) + "%"
		clauses = append(clauses, "(quote LIKE ? OR approach LIKE ? OR analogy LIKE ? OR tags LIKE ?)")
		args = append(args, pattern, pattern, pattern, pattern)
	}
	query = "SELECT " + unitColumns + " FROM argument_unit"
	if len(clauses) > 0 {
		query += " WHERE (" + strings.Join(clauses, " OR ") + ")"
	}
	query += " ORDER BY quality_score DESC, updated_at DESC, id ASC LIMIT ?"
	args = append(args, limit)
	return query, args
}

// escapeLike escapes the MySQL LIKE metacharacters in a literal term.
func escapeLike(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 4)
	for _, r := range s {
		if r == '\\' || r == '%' || r == '_' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// unitMatchesTerms reports whether any term appears in the searchable unit fields.
// Used by the in-memory store so both backends share the same semantics.
func unitMatchesTerms(u *model.ArgumentUnit, terms []string) bool {
	if len(terms) == 0 {
		return true
	}
	haystack := strings.ToLower(strings.Join([]string{u.Quote, u.Approach, u.Analogy, u.Tags}, "\x00"))
	for _, term := range terms {
		if strings.Contains(haystack, strings.ToLower(term)) {
			return true
		}
	}
	return false
}

// fulltextFallback remembers that the server could not serve MATCH ... AGAINST so the
// store stops paying for a failing query on every retrieval. It retries after a cool-down
// so a schema applied later in the process lifetime can still enable FULLTEXT.
type fulltextFallback struct {
	mu       sync.Mutex
	retryAt  time.Time
	loggedAt time.Time
}

const fulltextRetryCooldown = 60 * time.Second

// disabledAt reports whether FULLTEXT is currently in its cool-down.
func (f *fulltextFallback) disabledAt(now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return now.Before(f.retryAt)
}

// disable enters the cool-down and reports whether the caller should emit a log line.
// A call inside an existing cool-down is a no-op so a burst of failures cannot extend it
// and the warning is logged at most once per window.
func (f *fulltextFallback) disable(now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if now.Before(f.retryAt) {
		return false
	}
	f.retryAt = now.Add(fulltextRetryCooldown)
	shouldLog := now.Sub(f.loggedAt) >= fulltextRetryCooldown
	if shouldLog {
		f.loggedAt = now
	}
	return shouldLog
}

// reset clears the cool-down (used by tests and after a successful schema apply).
func (f *fulltextFallback) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.retryAt = time.Time{}
	f.loggedAt = time.Time{}
}

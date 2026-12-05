package store

import (
	"strings"
	"testing"
	"time"

	"fanzhesou/internal/model"
)

func TestFulltextPhrase(t *testing.T) {
	phrase, ok := fulltextPhrase([]string{"偷换概念", "逻辑谬误"})
	if !ok {
		t.Fatal("expected a boolean phrase")
	}
	want := `"偷换概念" "逻辑谬误"`
	if phrase != want {
		t.Fatalf("phrase = %q, want %q", phrase, want)
	}

	// Single-rune terms cannot match ngram bigrams and must be dropped.
	phrase, ok = fulltextPhrase([]string{"偷", "概念"})
	if !ok || phrase != `"概念"` {
		t.Fatalf("phrase = %q ok=%v", phrase, ok)
	}
	if _, ok := fulltextPhrase([]string{"偷", "a"}); ok {
		t.Fatal("all-single-rune terms must report ok=false so LIKE is used")
	}
	if _, ok := fulltextPhrase(nil); ok {
		t.Fatal("empty term list must report ok=false")
	}
}

func TestFulltextPhraseSanitizesOperators(t *testing.T) {
	terms := []string{`+偷换概念`, `-逻辑`, `"引号"`, `*通配*`, `(括号)`, `~排除`, `a@b`, "back\\slash"}
	phrase, ok := fulltextPhrase(terms)
	if !ok {
		t.Fatal("expected a phrase")
	}
	for _, banned := range []string{"+", "-", "*", "(", ")", "~", "@", "\\"} {
		if strings.Contains(phrase, banned) {
			t.Fatalf("phrase %q still contains operator %q", phrase, banned)
		}
	}
	want := `"偷换概念" "逻辑" "引号" "通配" "括号" "排除" "a b" "back slash"`
	if phrase != want {
		t.Fatalf("phrase = %q, want %q", phrase, want)
	}
	// Every emitted token must be wrapped in quotes and separated by spaces.
	if !strings.HasPrefix(phrase, `"`) || !strings.HasSuffix(phrase, `"`) {
		t.Fatalf("phrase is not quoted: %q", phrase)
	}
	if strings.Count(phrase, `"`)%2 != 0 {
		t.Fatalf("unbalanced quotes in %q", phrase)
	}
}

func TestSanitizeFulltextTerm(t *testing.T) {
	cases := map[string]string{
		"偷换概念":                  "偷换概念",
		"  multiple   spaces  ": "multiple spaces",
		"co-op":                 "co op",
		"a+b":                   "a b",
		"'quoted'":              "quoted",
		"100%_off":              "100 off",
		"tab\tinside":           "tab inside",
		"":                      "",
	}
	for in, want := range cases {
		if got := sanitizeFulltextTerm(in); got != want {
			t.Errorf("sanitizeFulltextTerm(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFulltextSearchQuery(t *testing.T) {
	query, args, ok := fulltextSearchQuery([]string{"偷换概念"}, 5)
	if !ok {
		t.Fatal("expected the fulltext query to be usable")
	}
	for _, want := range []string{
		"MATCH(quote, approach, analogy, tags)",
		"AGAINST (? IN BOOLEAN MODE)",
		"ORDER BY quality_score DESC, updated_at DESC, id ASC",
		"LIMIT ?",
	} {
		if !strings.Contains(query, want) {
			t.Errorf("query missing %q:\n%s", want, query)
		}
	}
	if len(args) != 2 {
		t.Fatalf("args = %#v, want 2", args)
	}
	if args[0] != `"偷换概念"` {
		t.Fatalf("fulltext arg = %#v", args[0])
	}
	if args[1] != 5 {
		t.Fatalf("limit arg = %#v, want 5", args[1])
	}
}

func TestLikeSearchQuerySafety(t *testing.T) {
	terms := []string{"100%", "a_b", `back\slash`, "O'Reilly"}
	query, args := likeSearchQuery(terms, 7)

	if strings.Count(query, "?") != len(terms)*4+1 {
		t.Fatalf("placeholder count = %d, want %d:\n%s", strings.Count(query, "?"), len(terms)*4+1, query)
	}
	if !strings.Contains(query, "ORDER BY quality_score DESC, updated_at DESC, id ASC") {
		t.Fatalf("query missing deterministic ordering:\n%s", query)
	}
	if strings.Contains(query, "O'Reilly") || strings.Contains(query, "100%") {
		t.Fatal("terms must be parameterized, never interpolated into SQL")
	}
	if len(args) != len(terms)*4+1 {
		t.Fatalf("args = %d, want %d", len(args), len(terms)*4+1)
	}
	wantPatterns := []string{`%100\%%`, `%a\_b%`, `%back\\slash%`, "%O'Reilly%"}
	for i, want := range wantPatterns {
		if args[i*4] != want {
			t.Errorf("pattern[%d] = %#v, want %q", i, args[i*4], want)
		}
	}
	if args[len(args)-1] != 7 {
		t.Fatalf("limit arg = %#v, want 7", args[len(args)-1])
	}
}

func TestLikeSearchQueryWithoutTerms(t *testing.T) {
	query, args := likeSearchQuery(nil, 3)
	if strings.Contains(query, "WHERE") {
		t.Fatalf("term-less query must not filter:\n%s", query)
	}
	if len(args) != 1 || args[0] != 3 {
		t.Fatalf("args = %#v", args)
	}
}

func TestEscapeLike(t *testing.T) {
	cases := map[string]string{
		"plain":   "plain",
		"100%":    `100\%`,
		"a_b":     `a\_b`,
		`back\sl`: `back\\sl`,
		"偷换概念":    "偷换概念",
	}
	for in, want := range cases {
		if got := escapeLike(in); got != want {
			t.Errorf("escapeLike(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeTerms(t *testing.T) {
	got := normalizeTerms([]string{"  Logic ", "logic", "", "   ", "偷换概念", "偷换概念"})
	if len(got) != 2 {
		t.Fatalf("normalized = %#v, want 2 unique terms", got)
	}
	if got[0] != "Logic" || got[1] != "偷换概念" {
		t.Fatalf("normalized = %#v", got)
	}

	many := make([]string, 0, 20)
	for i := 0; i < 20; i++ {
		many = append(many, "term-"+itoa(i))
	}
	if out := normalizeTerms(many); len(out) != maxSearchTerms {
		t.Fatalf("terms = %d, want capped %d", len(out), maxSearchTerms)
	}

	long := strings.Repeat("长", maxTermRunes+10)
	out := normalizeTerms([]string{long})
	if len(out) != 1 || len([]rune(out[0])) != maxTermRunes {
		t.Fatalf("long term not truncated: %d runes", len([]rune(out[0])))
	}
}

func TestUnitMatchesTerms(t *testing.T) {
	unit := &model.ArgumentUnit{
		Quote:    "Apple pie",
		Approach: "Category error",
		Analogy:  "把水果当蔬菜",
		Tags:     "逻辑,谬误",
	}
	if !unitMatchesTerms(unit, []string{"apple"}) {
		t.Error("case-insensitive quote match failed")
	}
	if !unitMatchesTerms(unit, []string{"不存在", "category"}) {
		t.Error("any-term matching failed")
	}
	if !unitMatchesTerms(unit, []string{"蔬菜"}) {
		t.Error("analogy match failed")
	}
	if !unitMatchesTerms(unit, []string{"谬误"}) {
		t.Error("tags match failed")
	}
	if unitMatchesTerms(unit, []string{"完全无关"}) {
		t.Error("false positive")
	}
	if !unitMatchesTerms(unit, nil) {
		t.Error("empty terms must match everything")
	}
}

func TestClampSearchLimit(t *testing.T) {
	cases := map[int]int{0: defaultSearchLimit, -3: defaultSearchLimit, 5: 5, maxSearchLimit: maxSearchLimit, 999: maxSearchLimit}
	for in, want := range cases {
		if got := clampSearchLimit(in); got != want {
			t.Errorf("clampSearchLimit(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestFulltextFallbackLifecycle(t *testing.T) {
	var f fulltextFallback
	now := time.Now()
	if f.disabledAt(now) {
		t.Fatal("a fresh fallback must allow FULLTEXT")
	}
	if !f.disable(now) {
		t.Fatal("first disable must log")
	}
	if !f.disabledAt(now.Add(30 * time.Second)) {
		t.Fatal("fallback must stay disabled inside the cool-down")
	}
	if f.disable(now.Add(30 * time.Second)) {
		t.Fatal("second disable inside the cool-down must not log again")
	}
	if f.disabledAt(now.Add(fulltextRetryCooldown + time.Second)) {
		t.Fatal("fallback must retry after the cool-down")
	}
	if !f.disable(now.Add(fulltextRetryCooldown + time.Second)) {
		t.Fatal("a failure after the cool-down must log again")
	}
	f.reset()
	if f.disabledAt(now) {
		t.Fatal("reset must re-enable FULLTEXT")
	}
}

package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"fanzhesou/internal/model"
)

func TestNewMySQLRejectsBadDSN(t *testing.T) {
	ctx := context.Background()
	if _, err := NewMySQL(ctx, "   "); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("empty dsn error = %v", err)
	}
	if _, err := NewMySQL(ctx, "definitely-not-a-dsn"); err == nil {
		t.Fatal("invalid dsn must fail")
	}
}

func TestNewMySQLConnectionRefused(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	started := time.Now()
	_, err := NewMySQL(ctx, "fanzhesou:super-secret-pw@tcp(127.0.0.1:1)/fanzhesou?timeout=300ms")
	if err == nil {
		t.Fatal("connecting to a closed port must fail")
	}
	if elapsed := time.Since(started); elapsed > 4*time.Second {
		t.Fatalf("ping failure took %v, expected the 3s cap", elapsed)
	}
	if strings.Contains(err.Error(), "super-secret-pw") {
		t.Fatalf("error leaks the DSN password: %v", err)
	}
}

func TestMapMySQLError(t *testing.T) {
	if err := mapMySQLError(nil); err != nil {
		t.Fatalf("nil error = %v", err)
	}
	dup := mapMySQLError(&mysql.MySQLError{Number: 1062, Message: "Duplicate entry"})
	if !errors.Is(dup, ErrExists) {
		t.Fatalf("1062 -> %v, want ErrExists", dup)
	}
	fk := mapMySQLError(&mysql.MySQLError{Number: 1452, Message: "Cannot add or update a child row"})
	if !errors.Is(fk, ErrNotFound) {
		t.Fatalf("1452 -> %v, want ErrNotFound", fk)
	}
	other := errors.New("boom")
	if got := mapMySQLError(other); got != other {
		t.Fatalf("unrelated error was rewritten: %v", got)
	}
	plain := mapMySQLError(&mysql.MySQLError{Number: 1213, Message: "deadlock"})
	if errors.Is(plain, ErrExists) || errors.Is(plain, ErrNotFound) {
		t.Fatalf("deadlock must not be mapped to a sentinel: %v", plain)
	}
}

func TestSanitizeUnit(t *testing.T) {
	longTitle := strings.Repeat("题", 600)
	longURL := "https://www.zhihu.com/question/" + strings.Repeat("1", 1200)
	unit := &model.ArgumentUnit{
		SourceURL:      longURL,
		SourceURLHash:  "not-a-hash",
		SourceTitle:    longTitle,
		Quote:          "引用",
		Approach:       "论证",
		Analogy:        "类比",
		Tags:           "标签",
		QualityScore:   2.5,
		EvidenceType:   strings.Repeat("e", 80),
		AuthorityLevel: strings.Repeat("a", 80),
		VoteUpCount:    -3,
	}
	rec := sanitizeUnit(unit)
	if len([]rune(rec.SourceTitle)) != 512 {
		t.Fatalf("SourceTitle runes = %d, want 512", len([]rune(rec.SourceTitle)))
	}
	if len(rec.SourceURL) != 1024 {
		t.Fatalf("SourceURL length = %d, want 1024", len(rec.SourceURL))
	}
	if !isLowerHex64(rec.SourceURLHash) {
		t.Fatalf("SourceURLHash = %q, want derived 64 hex chars", rec.SourceURLHash)
	}
	if rec.QualityScore != 1 {
		t.Fatalf("QualityScore = %v, want clamped 1", rec.QualityScore)
	}
	if len(rec.EvidenceType) != 32 || len(rec.AuthorityLevel) != 32 {
		t.Fatalf("evidence/authority not truncated: %d/%d", len(rec.EvidenceType), len(rec.AuthorityLevel))
	}
	if rec.VoteUpCount != 0 {
		t.Fatalf("VoteUpCount = %d, want 0", rec.VoteUpCount)
	}

	// A caller-provided valid hash is preserved.
	valid := &model.ArgumentUnit{SourceURLHash: strings.Repeat("a", 64), Quote: "q", Approach: "a"}
	if got := sanitizeUnit(valid); got.SourceURLHash != strings.Repeat("a", 64) {
		t.Fatalf("valid hash was replaced: %q", got.SourceURLHash)
	}

	// Zero quality falls back to the schema default.
	defaulted := &model.ArgumentUnit{Quote: "q", Approach: "a"}
	if got := sanitizeUnit(defaulted); got.QualityScore != defaultUnitQuality {
		t.Fatalf("default quality = %v, want %v", got.QualityScore, defaultUnitQuality)
	}

	// Uppercase hex is not accepted as a canonical hash; it is re-derived.
	upper := &model.ArgumentUnit{SourceURL: "https://zhuanlan.zhihu.com/p/1", SourceURLHash: strings.Repeat("A", 64), Quote: "q", Approach: "a"}
	if got := sanitizeUnit(upper); got.SourceURLHash == strings.Repeat("A", 64) {
		t.Fatal("uppercase hash must be normalized/re-derived")
	}
}

func TestHashSourceURL(t *testing.T) {
	urlHash := hashSourceURL("https://zhuanlan.zhihu.com/p/1", "q", "a")
	if !isLowerHex64(urlHash) {
		t.Fatalf("url hash = %q", urlHash)
	}
	if urlHash != hashSourceURL("https://zhuanlan.zhihu.com/p/1", "different", "content") {
		t.Fatal("URL hash must depend only on the URL")
	}
	localA := hashSourceURL("", "引用甲", "论证甲")
	localB := hashSourceURL("", "引用乙", "论证乙")
	if localA == localB {
		t.Fatal("different local units must hash differently")
	}
	if !isLowerHex64(localA) || localA != hashSourceURL("", "引用甲", "论证甲") {
		t.Fatal("local hash must be stable")
	}
}

func TestTruncateRunes(t *testing.T) {
	if got := truncateRunes("你好世界", 2); got != "你好" {
		t.Fatalf("truncateRunes = %q", got)
	}
	if got := truncateRunes("abc", 10); got != "abc" {
		t.Fatalf("truncateRunes = %q", got)
	}
	if got := truncateRunes("abc", 0); got != "" {
		t.Fatalf("truncateRunes(0) = %q", got)
	}
	if got := truncateRunes("abc", -1); got != "" {
		t.Fatalf("truncateRunes(-1) = %q", got)
	}
}

func TestNormalizeRunStatus(t *testing.T) {
	cases := map[model.RunStatus]model.RunStatus{
		model.StatusQueued:       model.StatusQueued,
		model.StatusRunning:      model.StatusRunning,
		model.StatusCompleted:    model.StatusCompleted,
		model.StatusCancelled:    model.StatusCancelled,
		model.StatusFailed:       model.StatusFailed,
		model.RunStatus("weird"): model.StatusQueued,
		model.RunStatus(""):      model.StatusQueued,
	}
	for in, want := range cases {
		if got := normalizeRunStatus(in); got != want {
			t.Errorf("normalizeRunStatus(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsLowerHex64(t *testing.T) {
	if !isLowerHex64(strings.Repeat("0", 64)) {
		t.Fatal("64 zeros must be valid")
	}
	if isLowerHex64(strings.Repeat("0", 63)) || isLowerHex64(strings.Repeat("0", 65)) {
		t.Fatal("length must be exactly 64")
	}
	if isLowerHex64(strings.Repeat("G", 64)) {
		t.Fatal("non-hex characters must be rejected")
	}
}

func TestQualityClamp(t *testing.T) {
	cases := map[float64]float64{
		0:    0,
		0.5:  0.5,
		1:    1,
		-1:   0,
		2:    1,
		0.58: 0.58,
	}
	for in, want := range cases {
		if got := clampQuality(in); got != want {
			t.Errorf("clampQuality(%v) = %v, want %v", in, got, want)
		}
	}
}

func TestTimeHelpers(t *testing.T) {
	if got := timeToSQL(time.Time{}); got != nil {
		t.Fatalf("zero time must map to NULL, got %v", got)
	}
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skipf("no tzdata: %v", err)
	}
	local := time.Date(2026, 12, 5, 12, 0, 0, 0, tokyo)
	asAny := timeToSQL(local)
	converted, ok := asAny.(time.Time)
	if !ok {
		t.Fatalf("timeToSQL type = %T", asAny)
	}
	if converted.Location() != time.UTC {
		t.Fatalf("timeToSQL must normalize to UTC, got %v", converted.Location())
	}
	if !converted.Equal(local) {
		t.Fatal("timeToSQL changed the instant")
	}
	if got := timePtrToSQL(nil); got != nil {
		t.Fatalf("nil time ptr must map to NULL, got %v", got)
	}
	if got := normalizeTimePtr(nil); got != nil {
		t.Fatalf("normalizeTimePtr(nil) = %v", got)
	}
	ptr := normalizeTimePtr(&local)
	if ptr == nil || ptr.Location() != time.UTC || !ptr.Equal(local) {
		t.Fatalf("normalizeTimePtr = %v", ptr)
	}
}

func TestMySQLStoreNilSafety(t *testing.T) {
	var st *MySQLStore
	ctx := context.Background()
	if err := st.CreateDebateSession(ctx, &model.DebateSession{}); !errors.Is(err, ErrClosed) {
		t.Fatalf("nil store CreateDebateSession = %v", err)
	}
	if _, err := st.GetDebateRun(ctx, "x"); !errors.Is(err, ErrClosed) {
		t.Fatalf("nil store GetDebateRun = %v", err)
	}
	if _, err := st.SearchArgumentUnits(ctx, []string{"x"}, 1); !errors.Is(err, ErrClosed) {
		t.Fatalf("nil store Search = %v", err)
	}
	if err := st.Ping(ctx); !errors.Is(err, ErrClosed) {
		t.Fatalf("nil store Ping = %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("nil store Close = %v", err)
	}

	// An open store with a closed pool must also fail cleanly.
	st2 := &MySQLStore{}
	if err := st2.CreateDebateRun(ctx, &model.DebateRun{}); !errors.Is(err, ErrClosed) {
		t.Fatalf("closed store CreateDebateRun = %v", err)
	}
	if err := st2.SaveArgumentUnit(ctx, &model.ArgumentUnit{}); !errors.Is(err, ErrClosed) {
		t.Fatalf("closed store SaveArgumentUnit = %v", err)
	}
}

package store

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"testing"
	"time"

	"fanzhesou/internal/model"
)

func newSession(t *testing.T, st *MemoryStore) *model.DebateSession {
	t.Helper()
	session := &model.DebateSession{
		QuestionTitle:    "为什么会有逻辑诡辩？",
		TargetQuote:      "你说的都对，但我就是不听",
		SourceURL:        "https://www.zhihu.com/question/1/answer/2",
		ContextJSON:      `["父评论一"]`,
		Style:            model.StyleLogic,
		ExtraRequirement: "",
		PageKind:         "answer",
	}
	if err := st.CreateDebateSession(context.Background(), session); err != nil {
		t.Fatalf("CreateDebateSession: %v", err)
	}
	return session
}

func TestMemoryStoreSessionAndRunLifecycle(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	session := newSession(t, st)
	if len(session.ID) != 36 {
		t.Fatalf("session ID = %q, want a uuid", session.ID)
	}
	if session.CreatedAt.IsZero() {
		t.Fatal("session CreatedAt must be assigned")
	}

	run := &model.DebateRun{SessionID: session.ID, Status: model.StatusQueued, Stage: "analyze"}
	if err := st.CreateDebateRun(ctx, run); err != nil {
		t.Fatalf("CreateDebateRun: %v", err)
	}
	if len(run.ID) != 36 {
		t.Fatalf("run ID = %q, want a uuid", run.ID)
	}

	got, err := st.GetDebateRun(ctx, run.ID)
	if err != nil {
		t.Fatalf("GetDebateRun: %v", err)
	}
	if got.Status != model.StatusQueued || got.SessionID != session.ID {
		t.Fatalf("unexpected run: %+v", got)
	}
	if got.CompletedAt != nil {
		t.Fatal("fresh run must not have completed_at")
	}

	completed := time.Now().UTC()
	got.Status = model.StatusCompleted
	got.Stage = "verify"
	got.Route = model.RouteLogic
	got.ResultJSON = `{"cards":[]}`
	got.LLMCalls = 2
	got.ZhihuCalls = 1
	got.CacheHit = true
	got.CompletedAt = &completed
	if err := st.UpdateDebateRun(ctx, got); err != nil {
		t.Fatalf("UpdateDebateRun: %v", err)
	}

	updated, err := st.GetDebateRun(ctx, run.ID)
	if err != nil {
		t.Fatalf("GetDebateRun after update: %v", err)
	}
	if updated.Status != model.StatusCompleted || updated.ResultJSON != `{"cards":[]}` {
		t.Fatalf("update not persisted: %+v", updated)
	}
	if updated.CompletedAt == nil || !updated.CompletedAt.Equal(completed) {
		t.Fatalf("completed_at = %v, want %v", updated.CompletedAt, completed)
	}
	if !updated.CreatedAt.Equal(run.CreatedAt) {
		t.Fatalf("CreatedAt must not change on update")
	}

	// Mutating the returned copy must not corrupt the stored record (deep copy).
	*updated.CompletedAt = time.Now().Add(-time.Hour)
	again, err := st.GetDebateRun(ctx, run.ID)
	if err != nil {
		t.Fatalf("GetDebateRun: %v", err)
	}
	if !again.CompletedAt.Equal(completed) {
		t.Fatalf("store returned an aliased CompletedAt pointer")
	}
}

func TestMemoryStoreSentinelErrors(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	session := newSession(t, st)

	if err := st.CreateDebateSession(ctx, session); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate session error = %v, want ErrExists", err)
	}
	if _, err := st.GetDebateRun(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing run error = %v, want ErrNotFound", err)
	}
	if err := st.CreateDebateRun(ctx, &model.DebateRun{SessionID: "missing-session"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing session FK error = %v, want ErrNotFound", err)
	}
	if err := st.CreateDebateRun(ctx, &model.DebateRun{SessionID: session.ID, ID: "dup-run"}); err != nil {
		t.Fatalf("CreateDebateRun: %v", err)
	}
	if err := st.CreateDebateRun(ctx, &model.DebateRun{SessionID: session.ID, ID: "dup-run"}); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate run error = %v, want ErrExists", err)
	}
	if _, err := st.GetArgumentUnit(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing unit error = %v, want ErrNotFound", err)
	}
	if err := st.AdjustArgumentQuality(ctx, "missing", 0.1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("adjust missing unit error = %v, want ErrNotFound", err)
	}
}

func TestMemoryStoreArgumentUnitUpsert(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	first := &model.ArgumentUnit{
		SourceURL:    "https://zhuanlan.zhihu.com/p/100",
		SourceTitle:  "原文标题",
		Quote:        "第一版引用",
		Approach:     "指出偷换概念",
		Analogy:      "像把苹果说成橘子",
		Tags:         "偷换概念,逻辑",
		QualityScore: 0.8,
	}
	if err := st.SaveArgumentUnit(ctx, first); err != nil {
		t.Fatalf("SaveArgumentUnit: %v", err)
	}
	if first.SourceURLHash == "" || len(first.SourceURLHash) != 64 {
		t.Fatalf("source_url_hash = %q, want 64 hex chars", first.SourceURLHash)
	}
	if first.ID == "" {
		t.Fatal("unit id must be assigned")
	}
	createdBefore := first.UpdatedAt

	// Lower-quality duplicate: content and score stay, updated_at advances.
	time.Sleep(2 * time.Millisecond)
	worse := &model.ArgumentUnit{
		SourceURL:    first.SourceURL,
		Quote:        "更差的重复引用",
		Approach:     "更差的论证",
		QualityScore: 0.4,
	}
	if err := st.SaveArgumentUnit(ctx, worse); err != nil {
		t.Fatalf("SaveArgumentUnit duplicate: %v", err)
	}
	got, err := st.GetArgumentUnit(ctx, first.ID)
	if err != nil {
		t.Fatalf("GetArgumentUnit: %v", err)
	}
	if got.Quote != "第一版引用" || got.QualityScore != 0.8 {
		t.Fatalf("worse duplicate must not overwrite: %+v", got)
	}
	if !got.UpdatedAt.After(createdBefore) {
		t.Fatalf("updated_at must advance on duplicate (before=%v after=%v)", createdBefore, got.UpdatedAt)
	}
	if got.ID != first.ID {
		t.Fatalf("upsert must keep the original id")
	}

	// Better duplicate: richer content wins.
	time.Sleep(2 * time.Millisecond)
	better := &model.ArgumentUnit{
		SourceURL:    first.SourceURL,
		SourceTitle:  "更好的标题",
		Quote:        "更好的引用",
		Approach:     "更好的论证",
		Analogy:      "更好的类比",
		Tags:         "偷换概念",
		QualityScore: 0.95,
		FactVerified: true,
		EvidenceType: "zhihu_argument",
		VoteUpCount:  42,
	}
	if err := st.SaveArgumentUnit(ctx, better); err != nil {
		t.Fatalf("SaveArgumentUnit better: %v", err)
	}
	got, err = st.GetArgumentUnit(ctx, first.ID)
	if err != nil {
		t.Fatalf("GetArgumentUnit: %v", err)
	}
	if got.Quote != "更好的引用" || got.QualityScore != 0.95 || !got.FactVerified {
		t.Fatalf("better duplicate must overwrite: %+v", got)
	}
	if got.VoteUpCount != 42 {
		t.Fatalf("vote_up_count = %d, want 42", got.VoteUpCount)
	}
	if got.CreatedAt.IsZero() {
		t.Fatal("created_at must be preserved")
	}
}

func TestMemoryStoreUpsertPreservesSourcePublished(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	published := time.Date(2024, 3, 4, 0, 0, 0, 0, time.UTC)

	first := &model.ArgumentUnit{
		SourceURL:       "https://www.zhihu.com/question/9/answer/9",
		Quote:           "引用",
		Approach:        "论证",
		QualityScore:    0.6,
		SourcePublished: published,
	}
	if err := st.SaveArgumentUnit(ctx, first); err != nil {
		t.Fatalf("SaveArgumentUnit: %v", err)
	}
	second := &model.ArgumentUnit{
		SourceURL:    first.SourceURL,
		Quote:        "引用二",
		Approach:     "论证二",
		QualityScore: 0.7,
	}
	if err := st.SaveArgumentUnit(ctx, second); err != nil {
		t.Fatalf("SaveArgumentUnit: %v", err)
	}
	got, err := st.GetArgumentUnit(ctx, first.ID)
	if err != nil {
		t.Fatalf("GetArgumentUnit: %v", err)
	}
	if !got.SourcePublished.Equal(published) {
		t.Fatalf("source_published = %v, want %v (COALESCE semantics)", got.SourcePublished, published)
	}
}

func TestMemoryStoreQualityDefaults(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	unit := &model.ArgumentUnit{Quote: "没有质量的单元", Approach: "论证"}
	if err := st.SaveArgumentUnit(ctx, unit); err != nil {
		t.Fatalf("SaveArgumentUnit: %v", err)
	}
	if unit.QualityScore != defaultUnitQuality {
		t.Fatalf("quality = %v, want default %v", unit.QualityScore, defaultUnitQuality)
	}

	over := &model.ArgumentUnit{Quote: "越界质量", Approach: "论证", QualityScore: 3.2}
	if err := st.SaveArgumentUnit(ctx, over); err != nil {
		t.Fatalf("SaveArgumentUnit: %v", err)
	}
	if over.QualityScore != 1 {
		t.Fatalf("quality = %v, want clamped 1", over.QualityScore)
	}
}

func TestMemoryStoreSearchOrderingAndFilters(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	units := []*model.ArgumentUnit{
		{Quote: "偷换概念的高分单元", Approach: "指出概念替换", QualityScore: 0.9, Tags: "逻辑,偷换概念"},
		{Quote: "无关内容", Approach: "无关论证", QualityScore: 0.99, Tags: "其他"},
		{Quote: "中分单元", Approach: "偷换概念的反例", QualityScore: 0.5, Tags: "逻辑"},
		{Quote: "低分单元", Approach: "类比不当", Analogy: "像把水说成油", QualityScore: 0.7, Tags: "偷换概念"},
	}
	for _, unit := range units {
		if err := st.SaveArgumentUnit(ctx, unit); err != nil {
			t.Fatalf("SaveArgumentUnit: %v", err)
		}
	}

	results, err := st.SearchArgumentUnits(ctx, []string{"偷换概念"}, 10)
	if err != nil {
		t.Fatalf("SearchArgumentUnits: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("got %d results, want 3: %+v", len(results), results)
	}
	if results[0].QualityScore != 0.9 || results[1].QualityScore != 0.7 || results[2].QualityScore != 0.5 {
		t.Fatalf("results not ordered by quality desc: %v, %v, %v",
			results[0].QualityScore, results[1].QualityScore, results[2].QualityScore)
	}

	limited, err := st.SearchArgumentUnits(ctx, []string{"偷换概念"}, 2)
	if err != nil {
		t.Fatalf("SearchArgumentUnits limit: %v", err)
	}
	if len(limited) != 2 {
		t.Fatalf("limit ignored: got %d", len(limited))
	}

	none, err := st.SearchArgumentUnits(ctx, []string{"根本不存在的词"}, 10)
	if err != nil {
		t.Fatalf("SearchArgumentUnits: %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("expected no matches, got %d", len(none))
	}

	all, err := st.SearchArgumentUnits(ctx, nil, 10)
	if err != nil {
		t.Fatalf("SearchArgumentUnits empty terms: %v", err)
	}
	if len(all) != len(units) {
		t.Fatalf("empty terms must return all units, got %d", len(all))
	}

	caseInsensitive, err := st.SearchArgumentUnits(ctx, []string{"逻辑"}, 10)
	if err != nil {
		t.Fatalf("SearchArgumentUnits: %v", err)
	}
	if len(caseInsensitive) != 2 {
		t.Fatalf("tag search got %d, want 2", len(caseInsensitive))
	}
}

func TestMemoryStoreSearchMatchesAllFieldsAndCase(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	unit := &model.ArgumentUnit{
		Quote:    "Apple pie is not a vegetable",
		Approach: "category error",
		Analogy:  "把水果当蔬菜",
		Tags:     "CategoryError",
	}
	if err := st.SaveArgumentUnit(ctx, unit); err != nil {
		t.Fatalf("SaveArgumentUnit: %v", err)
	}
	for _, term := range []string{"apple", "CATEGORY ERROR", "蔬菜", "CategoryError"} {
		results, err := st.SearchArgumentUnits(ctx, []string{term}, 5)
		if err != nil {
			t.Fatalf("SearchArgumentUnits(%q): %v", term, err)
		}
		if len(results) != 1 {
			t.Fatalf("term %q matched %d units, want 1", term, len(results))
		}
	}
}

func TestMemoryStoreAdjustQuality(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	unit := &model.ArgumentUnit{Quote: "调整质量", Approach: "论证", QualityScore: 0.5}
	if err := st.SaveArgumentUnit(ctx, unit); err != nil {
		t.Fatalf("SaveArgumentUnit: %v", err)
	}
	if err := st.AdjustArgumentQuality(ctx, unit.ID, 0.08); err != nil {
		t.Fatalf("AdjustArgumentQuality: %v", err)
	}
	got, _ := st.GetArgumentUnit(ctx, unit.ID)
	if math.Abs(got.QualityScore-0.58) > 1e-9 {
		t.Fatalf("quality = %v, want 0.58", got.QualityScore)
	}

	if err := st.AdjustArgumentQuality(ctx, unit.ID, 1); err != nil {
		t.Fatalf("AdjustArgumentQuality: %v", err)
	}
	got, _ = st.GetArgumentUnit(ctx, unit.ID)
	if got.QualityScore != 1 {
		t.Fatalf("quality = %v, want clamped 1", got.QualityScore)
	}

	if err := st.AdjustArgumentQuality(ctx, unit.ID, -5); err != nil {
		t.Fatalf("AdjustArgumentQuality: %v", err)
	}
	got, _ = st.GetArgumentUnit(ctx, unit.ID)
	if got.QualityScore != 0 {
		t.Fatalf("quality = %v, want clamped 0", got.QualityScore)
	}

	if err := st.AdjustArgumentQuality(ctx, unit.ID, math.NaN()); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("NaN delta error = %v, want ErrInvalidArgument", err)
	}
}

func TestMemoryStoreLLMTraceTrim(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	st.maxTrace = 3
	for i := 0; i < 5; i++ {
		trace := &model.LLMTraceLog{RunID: fmt.Sprintf("run-%d", i), Stage: "compose", Model: "deepseek-chat", PromptTokens: i}
		if err := st.LogLLMTrace(ctx, trace); err != nil {
			t.Fatalf("LogLLMTrace: %v", err)
		}
		if trace.ID == "" || trace.CreatedAt.IsZero() {
			t.Fatal("trace id/created_at must be assigned")
		}
	}
	st.mu.RLock()
	defer st.mu.RUnlock()
	if len(st.traces) != 3 {
		t.Fatalf("traces = %d, want 3", len(st.traces))
	}
	if st.traces[len(st.traces)-1].RunID != "run-4" {
		t.Fatalf("newest trace = %q, want run-4", st.traces[len(st.traces)-1].RunID)
	}
}

func TestMemoryStoreEmptyURLLocalUnitsDoNotCollide(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	a := &model.ArgumentUnit{Quote: "引用甲", Approach: "论证甲"}
	b := &model.ArgumentUnit{Quote: "引用乙", Approach: "论证乙"}
	if err := st.SaveArgumentUnit(ctx, a); err != nil {
		t.Fatalf("SaveArgumentUnit: %v", err)
	}
	if err := st.SaveArgumentUnit(ctx, b); err != nil {
		t.Fatalf("SaveArgumentUnit: %v", err)
	}
	if a.ID == b.ID {
		t.Fatal("distinct local units must not share an id/hash")
	}
	if a.SourceURLHash == b.SourceURLHash {
		t.Fatal("distinct local units must not share a content hash")
	}
}

func TestMemoryStoreClosedAndCancelled(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	if err := st.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if err := st.Ping(ctx); !errors.Is(err, ErrClosed) {
		t.Fatalf("Ping after close = %v, want ErrClosed", err)
	}
	if _, err := st.GetDebateRun(ctx, "x"); !errors.Is(err, ErrClosed) {
		t.Fatalf("Get after close = %v, want ErrClosed", err)
	}

	fresh := NewMemoryStore()
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := fresh.Ping(cancelled); err == nil {
		t.Fatal("Ping must respect a cancelled context")
	}
}

func TestMemoryStoreConcurrency(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	var wg sync.WaitGroup
	const workers = 8
	const perWorker = 40

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			session := &model.DebateSession{TargetQuote: fmt.Sprintf("quote-%d", worker), Style: model.StyleAuto}
			if err := st.CreateDebateSession(ctx, session); err != nil {
				t.Errorf("CreateDebateSession: %v", err)
				return
			}
			run := &model.DebateRun{SessionID: session.ID}
			if err := st.CreateDebateRun(ctx, run); err != nil {
				t.Errorf("CreateDebateRun: %v", err)
				return
			}
			for i := 0; i < perWorker; i++ {
				unit := &model.ArgumentUnit{
					SourceURL:    fmt.Sprintf("https://zhuanlan.zhihu.com/p/%d-%d", worker, i),
					Quote:        fmt.Sprintf("并发单元-%d-%d", worker, i),
					Approach:     "论证",
					QualityScore: 0.5,
				}
				if err := st.SaveArgumentUnit(ctx, unit); err != nil {
					t.Errorf("SaveArgumentUnit: %v", err)
					return
				}
				if err := st.AdjustArgumentQuality(ctx, unit.ID, 0.01); err != nil {
					t.Errorf("AdjustArgumentQuality: %v", err)
					return
				}
				if _, err := st.SearchArgumentUnits(ctx, []string{"并发单元"}, 5); err != nil {
					t.Errorf("SearchArgumentUnits: %v", err)
					return
				}
				run.Stage = fmt.Sprintf("stage-%d", i)
				if err := st.UpdateDebateRun(ctx, run); err != nil {
					t.Errorf("UpdateDebateRun: %v", err)
					return
				}
			}
		}(w)
	}
	wg.Wait()

	results, err := st.SearchArgumentUnits(ctx, []string{"并发单元"}, maxSearchLimit)
	if err != nil {
		t.Fatalf("SearchArgumentUnits: %v", err)
	}
	if len(results) != maxSearchLimit {
		t.Fatalf("results = %d, want %d", len(results), maxSearchLimit)
	}
}

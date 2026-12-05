package quota

import (
	"context"
	"errors"
	"testing"
	"time"

	"fanzhesou/internal/model"
	"fanzhesou/internal/repo"
	"fanzhesou/internal/store"
)

func newManager(t *testing.T, limit, cap int) (*Manager, *repo.MemoryStore, *store.MemoryCache) {
	t.Helper()
	st := repo.NewMemoryStore()
	cache := store.NewMemoryCache()
	now := func() time.Time { return time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC) }
	return New(Options{Cache: cache, Store: st, FreeLimit: limit, GlobalCap: cap, Now: now}), st, cache
}

func createDecision(t *testing.T, st *repo.MemoryStore, userKey string) *model.Decision {
	t.Helper()
	d := &model.Decision{UserKey: userKey, DecisionText: "测试决策", Status: model.DecisionClarifying}
	if err := st.CreateDecision(context.Background(), d); err != nil {
		t.Fatalf("CreateDecision: %v", err)
	}
	return d
}

func TestChargeLifecycleAndIdempotence(t *testing.T) {
	ctx := context.Background()
	m, st, _ := newManager(t, 2, 200)

	state, err := m.Status(ctx, "anon:u1")
	if err != nil || state.Remaining != 2 || state.Limit != 2 || state.Mode != ModeFree {
		t.Fatalf("initial state = %+v, %v", state, err)
	}

	d1 := createDecision(t, st, "anon:u1")
	state, err = m.Charge(ctx, "anon:u1", d1.ID)
	if err != nil || state.Remaining != 1 {
		t.Fatalf("first charge = %+v, %v", state, err)
	}
	// Retry of the same decision must not double-charge.
	state, err = m.Charge(ctx, "anon:u1", d1.ID)
	if err != nil || state.Remaining != 1 {
		t.Fatalf("idempotent retry = %+v, %v", state, err)
	}
	if charged, _ := m.AlreadyCharged(ctx, d1.ID); !charged {
		t.Fatal("AlreadyCharged = false after charge")
	}

	d2 := createDecision(t, st, "anon:u1")
	if state, err = m.Charge(ctx, "anon:u1", d2.ID); err != nil || state.Remaining != 0 {
		t.Fatalf("second charge = %+v, %v", state, err)
	}

	d3 := createDecision(t, st, "anon:u1")
	if _, err := m.Charge(ctx, "anon:u1", d3.ID); !errors.Is(err, ErrExceeded) {
		t.Fatalf("third charge error = %v, want ErrExceeded", err)
	}
	// A refused charge must not leave the decision marked.
	if charged, _ := m.AlreadyCharged(ctx, d3.ID); charged {
		t.Fatal("refused charge left free_charged=true")
	}
	state, _ = m.Status(ctx, "anon:u1")
	if state.Remaining != 0 {
		t.Fatalf("remaining after refusal = %d", state.Remaining)
	}
}

func TestByokDoesNotDecrement(t *testing.T) {
	ctx := context.Background()
	m, _, _ := newManager(t, 2, 200)
	state, err := m.StatusFor(ctx, "anon:byok", true)
	if err != nil {
		t.Fatalf("StatusFor: %v", err)
	}
	if state.Mode != ModeByok || state.Remaining != 2 {
		t.Fatalf("byok state = %+v", state)
	}
	// Calling status twice must never touch counters.
	if again, _ := m.StatusFor(ctx, "anon:byok", true); again.Remaining != 2 {
		t.Fatalf("byok status decremented: %+v", again)
	}
}

func TestGlobalDailyCap(t *testing.T) {
	ctx := context.Background()
	m, st, _ := newManager(t, 10, 1)
	d1 := createDecision(t, st, "anon:a")
	if _, err := m.Charge(ctx, "anon:a", d1.ID); err != nil {
		t.Fatalf("first charge: %v", err)
	}
	d2 := createDecision(t, st, "anon:b")
	if _, err := m.Charge(ctx, "anon:b", d2.ID); !errors.Is(err, ErrGlobalCap) {
		t.Fatalf("second charge error = %v, want ErrGlobalCap", err)
	}
	if charged, _ := m.AlreadyCharged(ctx, d2.ID); charged {
		t.Fatal("global-cap refusal left the decision charged")
	}
	state, _ := m.Status(ctx, "anon:a")
	if state.DailyGlobalRemaining != 0 {
		t.Fatalf("DailyGlobalRemaining = %d", state.DailyGlobalRemaining)
	}
}

func TestSameDecisionConcurrentCharge(t *testing.T) {
	ctx := context.Background()
	m, st, _ := newManager(t, 2, 200)
	d := createDecision(t, st, "anon:race")
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func() {
			_, err := m.Charge(ctx, "anon:race", d.ID)
			errs <- err
		}()
	}
	for i := 0; i < 8; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent retry errored: %v", err)
		}
	}
	state, _ := m.Status(ctx, "anon:race")
	if state.Remaining != 1 {
		t.Fatalf("remaining = %d, want 1 (exactly one charge)", state.Remaining)
	}
}

package engine

import (
	"strings"
	"testing"
	"time"

	"fanzhesou/internal/model"
	"fanzhesou/internal/search"
)

// TestPrefixAtomicPoolNamespacesRepairIDs pins the P0-R2 fix at the helper
// boundary: every repair-round pool starts numbering at P1 again, so the pool
// must be namespaced before it is merged into the first-pass pool.
func TestPrefixAtomicPoolNamespacesRepairIDs(t *testing.T) {
	first := []search.AtomicSentence{{ID: "P1_S1", SourceKey: "P1", Text: "A卡原句"}}
	repair := []search.AtomicSentence{{ID: "P1_S1", SourceKey: "P1", Text: "N卡补搜原句"}}

	firstPrefixed := prefixAtomicPool(first, "R1")
	repairPrefixed := prefixAtomicPool(repair, "R2")

	if firstPrefixed[0].ID != "R1_P1_S1" || firstPrefixed[0].SourceKey != "R1_P1" {
		t.Fatalf("first prefix = %+v, want R1_P1_S1/R1_P1", firstPrefixed[0])
	}
	if repairPrefixed[0].ID != "R2_P1_S1" || repairPrefixed[0].SourceKey != "R2_P1" {
		t.Fatalf("repair prefix = %+v, want R2_P1_S1/R2_P1", repairPrefixed[0])
	}
	if firstPrefixed[0].ID == repairPrefixed[0].ID {
		t.Fatalf("prefixed repair IDs still collide: %q", firstPrefixed[0].ID)
	}
	if first[0].ID != "P1_S1" || repair[0].ID != "P1_S1" {
		t.Fatalf("prefixAtomicPool mutated its input: %+v / %+v", first, repair)
	}
}

// TestAtomicIndexFirstKeepsFirstDuplicate is the final defense-in-depth check:
// if a duplicate ID ever reaches finalize, the first claim's source must win,
// not the last appended repair sentence.
func TestAtomicIndexFirstKeepsFirstDuplicate(t *testing.T) {
	pool := []search.AtomicSentence{
		{ID: "P1_S1", SourceKey: "P1", Text: "A卡首轮原句"},
		{ID: "P1_S1", SourceKey: "P1", Text: "N卡补搜原句"},
	}
	index := atomicIndexFirst(pool)
	got, ok := index["P1_S1"]
	if !ok {
		t.Fatal("atomicIndexFirst lost P1_S1")
	}
	if got.Text != "A卡首轮原句" {
		t.Fatalf("atomicIndexFirst kept %q, want the first copy", got.Text)
	}
}

// TestFinalizeBuildDoesNotCrossWireDuplicateID proves the user-visible
// consequence of the P0-R2 fix: even if a duplicate ID reaches finalize, the
// claim must cite the first source sentence, not a later repair sentence.
func TestFinalizeBuildDoesNotCrossWireDuplicateID(t *testing.T) {
	plan := QueryPlan{Mode: "buy_or_not", CoreEntity: "显卡"}
	pool := []search.AtomicSentence{
		{ID: "P1_S1", SourceKey: "P1", Text: "首轮原句：A卡更新驱动后黑屏。"},
		{ID: "P1_S1", SourceKey: "P1", Text: "补搜原句：N卡接口烧了，售后扯皮。"},
	}
	accepted := level1Result{Points: []generatedPoint{{
		ID: "p1", Title: "驱动代价",
		Detail:        "首轮原句提到 A 卡驱动黑屏。",
		EvidenceIDs:   []string{"P1_S1"},
		SupportReason: "原句",
		UserMatch:     "hit",
		MatchReason:   "你主要玩 3A",
	}}}
	cards, points, _, _, _ := finalizeBuild(plan, accepted, pool, time.Now(), model.VerificationStats{})
	if len(cards) != 1 || len(points) != 1 {
		t.Fatalf("cards/points = %d/%d, want 1/1", len(cards), len(points))
	}
	if cards[0].Quote != "首轮原句：A卡更新驱动后黑屏。" {
		t.Fatalf("card quote = %q, want the first source sentence", cards[0].Quote)
	}
	if strings.Contains(cards[0].Quote, "N卡接口烧了") {
		t.Fatalf("card quote was cross-wired to the duplicate repair sentence: %q", cards[0].Quote)
	}
}

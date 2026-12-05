package search

import "strings"

// AtomicSentence is one exact, globally numbered source sentence. Multiple
// atomic sentences can share one Source (same article/answer); the source
// metadata is copied so a card can be built from an ID without re-reading the
// original item.
type AtomicSentence struct {
	ID         string // P1_S2 / P1_C1
	SourceKey  string // P1
	SentenceID string // S2 / C1
	Text       string
	Source     Candidate
}

// BuildAtomicPool flattens the filtered source candidates into one pool. IDs are
// source-scoped and stable for a search: P1_S1, P1_S2, P1_C1, P2_S1...
func BuildAtomicPool(candidates []Candidate) []AtomicSentence {
	out := make([]AtomicSentence, 0)
	for index, candidate := range candidates {
		sourceKey := "P" + itoa(index+1)
		for _, sentence := range candidate.Sentences {
			text := strings.TrimSpace(sentence.Text)
			id := strings.TrimSpace(sentence.ID)
			if text == "" || id == "" {
				continue
			}
			out = append(out, AtomicSentence{
				ID:         sourceKey + "_" + id,
				SourceKey:  sourceKey,
				SentenceID: id,
				Text:       text,
				Source:     candidate,
			})
		}
	}
	return out
}

// AtomicByID builds a lookup table for verifier and minimum-cover operations.
func AtomicByID(pool []AtomicSentence) map[string]AtomicSentence {
	index := make(map[string]AtomicSentence, len(pool))
	for _, sentence := range pool {
		index[strings.ToUpper(sentence.ID)] = sentence
	}
	return index
}

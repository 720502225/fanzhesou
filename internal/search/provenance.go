package search

import "strings"

// SentenceInSource reports whether sentence is a verbatim (whitespace-cleaned)
// substring of the candidate's own evidence text: the answer/article body for a
// normal argument, or one of the rescued comment samples for a zhihu_comment
// source. It is the deterministic provenance check the engine runs before a
// candidate sentence may be sent to the stance gate.
//
// The source text is cleaned with the same cleanSourceText pass that produced
// the sentence, so markup/newline normalization cannot cause a false negative.
// A sentence that cannot be located in the source fails closed.
func SentenceInSource(source Candidate, sentence string) bool {
	sentence = strings.TrimSpace(sentence)
	if sentence == "" {
		return false
	}
	needle := cleanSourceText(sentence)
	if needle == "" {
		return false
	}
	// Prefer the same whitespace normalization on both sides. Sentences are
	// trimmed fragments of the cleaned source, so an exact substring match is the
	// normal case; the collapsed-whitespace form keeps a legitimate comment from
	// being killed only because two internal spaces differ.
	needleCollapsed := strings.Join(strings.Fields(needle), " ")
	if source.SourceKind == "zhihu_comment" {
		for _, comment := range source.Comments {
			if sourceTextContains(comment, needle, needleCollapsed) {
				return true
			}
		}
		return false
	}
	return sourceTextContains(source.Body, needle, needleCollapsed)
}

func sourceTextContains(raw, needle, needleCollapsed string) bool {
	if strings.TrimSpace(raw) == "" {
		return false
	}
	cleaned := cleanSourceText(raw)
	if cleaned == "" {
		return false
	}
	if strings.Contains(cleaned, needle) {
		return true
	}
	return strings.Contains(strings.Join(strings.Fields(cleaned), " "), needleCollapsed)
}

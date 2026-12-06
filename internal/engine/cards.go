package engine

import (
	"strings"
	"time"

	"fanzhesou/internal/model"
	"fanzhesou/internal/search"
)

const cardContentRunes = 1600

// cardContentWindow keeps the selected quote inside content_text. A long source
// (especially a global article) can have its strongest regret sentence beyond
// the 1600-rune display cap; a plain prefix would omit the quote and the reader
// could not highlight it. When that happens, show a bounded window around the
// quote instead of the prefix.
func cardContentWindow(content, quote string, max int) string {
	content = strings.TrimSpace(content)
	if content == "" || max <= 0 {
		return ""
	}
	runes := []rune(content)
	if len(runes) <= max {
		return content
	}
	quote = strings.TrimSpace(quote)
	quoteRunes := []rune(quote)
	if quote == "" || len(quoteRunes) > max {
		return truncateRunes(content, max)
	}
	byteStart := strings.Index(content, quote)
	if byteStart < 0 {
		return truncateRunes(content, max)
	}
	quoteStart := len([]rune(content[:byteStart]))
	quoteEnd := quoteStart + len(quoteRunes)
	if quoteEnd <= max {
		return truncateRunes(content, max)
	}
	windowStart := quoteStart - 320
	if windowStart < 0 {
		windowStart = 0
	}
	limit := max
	if windowStart > 0 {
		limit-- // leading ellipsis
	}
	if windowStart+limit < len(runes) {
		limit-- // trailing ellipsis
	}
	if quoteEnd-windowStart > limit {
		windowStart = quoteEnd - limit
	}
	if windowStart < 0 {
		windowStart = 0
	}
	windowEnd := windowStart + limit
	if windowEnd > len(runes) {
		windowEnd = len(runes)
	}
	out := string(runes[windowStart:windowEnd])
	if windowStart > 0 {
		out = "…" + out
	}
	if windowEnd < len(runes) {
		out += "…"
	}
	return out
}

func cardFromCandidate(candidate search.Candidate, now time.Time) model.EvidenceCard {
	body := strings.TrimSpace(candidate.Body)
	summarySource := body
	contentText := body
	if candidate.SourceKind == "zhihu_comment" {
		// The review/ad body is not evidence. Only the rescued comment text is
		// exposed to the reader and to the deterministic verifier corpus.
		joined := strings.Join(candidate.Comments, "\n")
		summarySource = joined
		contentText = joined
	}
	summary := clampText(summarySource, 240)
	if summary == "" {
		summary = clampText(candidate.Title, 240)
	}
	title := clampText(candidate.Title, 160)
	if title == "" {
		title = clampText(summary, 160)
	}
	if title == "" {
		title = "真实用户反馈"
	}
	year, createdAt, oldWarning := cardTime(candidate, now)
	card := model.EvidenceCard{
		ContentID:   strings.TrimSpace(candidate.ContentID),
		Title:       title,
		URL:         strings.TrimSpace(candidate.URL),
		SourceType:  sourceTypeForCandidate(candidate),
		SourceKind:  candidate.SourceKind,
		Summary:     summary,
		Quote:       candidate.Quote,
		ContentText: cardContentWindow(contentText, candidate.Quote, cardContentRunes),
		Author:      clampText(candidate.Author, 60),
		Votes:       candidate.Votes,
		Year:        year,
		CreatedAt:   createdAt,
		OldWarning:  oldWarning,
	}
	comments := make([]string, 0, 3)
	for _, comment := range candidate.Comments {
		comment = clampText(comment, 120)
		if comment == "" {
			continue
		}
		comments = append(comments, comment)
		if len(comments) == 3 {
			break
		}
	}
	if len(comments) > 0 {
		card.Comments = comments
	}
	return card
}

func cardTime(candidate search.Candidate, now time.Time) (int, string, bool) {
	if !candidate.Published.IsZero() {
		return candidate.Published.Year(),
			candidate.Published.UTC().Format(time.RFC3339),
			now.Sub(candidate.Published) > 2*365*24*time.Hour
	}
	year := candidate.Year
	oldWarning := year > 0 && now.Year()-year > 2
	return year, "", oldWarning
}

func sourceTypeForCandidate(candidate search.Candidate) string {
	if candidate.FromZhihu {
		return "zhihu"
	}
	lower := strings.ToLower(candidate.URL)
	if strings.Contains(lower, "github.com") {
		return "github"
	}
	for _, marker := range []string{".gov.cn", ".edu.cn", "gov.cn/", "edu.cn/"} {
		if strings.Contains(lower, marker) {
			return "official"
		}
	}
	return "global"
}

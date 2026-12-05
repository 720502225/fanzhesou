package verify

import (
	"net/url"
	"regexp"
	"sort"
	"strings"
)

var (
	citationRE = regexp.MustCompile(`[\[［]\s*(\d{1,3})\s*[\]］]`)
	urlRE      = regexp.MustCompile(`https?://[^\s<>"'，。；！？、）】》]+`)
	yearRE     = regexp.MustCompile(`(?:19|20)\d{2}`)
	// standaloneNumberRE deliberately requires three digits: a lone "3" is far
	// more often a list marker or a claim the surrounding unit already covers.
	standaloneNumberRE = regexp.MustCompile(`\b\d{3,}\b`)

	unitAlternation = `块钱|块|万元|万|千元|千|百元|百|元|个月|月|年|周|星期|天|日|小时|分钟|次|%|％|GB|TB|MB|kg|公斤|斤|克|km|公里|平米|平方米|平|人|位|条|台|件|份|折|倍|岁`
	rangeNumberRE   = regexp.MustCompile(`\d+(?:\.\d+)?\s*[-~～至到]\s*\d+(?:\.\d+)?\s*(?:` + unitAlternation + `)`)
	unitNumberRE    = regexp.MustCompile(`\d+(?:\.\d+)?\s*(?:` + unitAlternation + `)`)
)

// ParseCitations returns the unique 1-based evidence indexes cited as [n] or
// ［n］, preserving their first appearance order.
func ParseCitations(s string) []int {
	matches := citationRE.FindAllStringSubmatch(s, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[int]bool, len(matches))
	out := make([]int, 0, len(matches))
	for _, match := range matches {
		n := 0
		for _, r := range match[1] {
			if r < '0' || r > '9' {
				n = -1
				break
			}
			n = n*10 + int(r-'0')
		}
		if n < 0 || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	return out
}

// InvalidCitations returns cited indexes outside 1..max. A max of zero means
// nothing can be cited.
func InvalidCitations(s string, max int) []int {
	var bad []int
	for _, n := range ParseCitations(s) {
		if n < 1 || n > max {
			bad = append(bad, n)
		}
	}
	return bad
}

// ExtractURLs returns the http(s) URLs found in s with trailing prose
// punctuation removed.
func ExtractURLs(s string) []string {
	raw := urlRE.FindAllString(s, -1)
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, item := range raw {
		item = strings.TrimRight(item, ".,;:!?)]}」』、")
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

// NormalizeURL canonicalises a URL for comparison: scheme-insensitive, lower
// host without a leading www., no tracking parameters, no fragment and no
// trailing slash.
func NormalizeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return raw
	}
	host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	path := strings.TrimRight(u.Path, "/")
	if path == "" {
		path = "/"
	}
	values := u.Query()
	for key := range values {
		lower := strings.ToLower(key)
		if strings.HasPrefix(lower, "utm_") || lower == "share_code" || lower == "spm" {
			values.Del(key)
		}
	}
	query := values.Encode()
	if query != "" {
		return host + path + "?" + query
	}
	return host + path
}

// FabricatedURLs returns generated URLs that do not match any allowed evidence
// URL. URLs in s must already be complete http(s) links.
func FabricatedURLs(s string, allowed []string) []string {
	urls := ExtractURLs(s)
	if len(urls) == 0 {
		return nil
	}
	allowedSet := make(map[string]bool, len(allowed))
	for _, item := range allowed {
		if item == "" {
			continue
		}
		allowedSet[NormalizeURL(item)] = true
		allowedSet[item] = true
	}
	var bad []string
	for _, item := range urls {
		key := NormalizeURL(item)
		if allowedSet[key] || allowedSet[item] {
			continue
		}
		bad = append(bad, item)
	}
	return bad
}

// NumericClaims extracts the numeric claims in s: years, number+unit phrases
// (including ranges such as 3-6个月) and standalone integers of three or more
// digits. Citation indexes and URL digits are ignored.
func NumericClaims(s string) []string {
	text := normalizeNumericText(s)
	text = urlRE.ReplaceAllString(text, " ")
	text = citationRE.ReplaceAllString(text, " ")

	var claims []numericClaim
	// Ranges first; a range and its trailing number overlap, so record the span
	// and skip contained unit matches below.
	for _, loc := range rangeNumberRE.FindAllStringIndex(text, -1) {
		claim := normalizeClaim(text[loc[0]:loc[1]])
		claims = append(claims, numericClaim{start: loc[0], end: loc[1], text: claim})
	}
	for _, loc := range unitNumberRE.FindAllStringIndex(text, -1) {
		if coveredByClaim(loc, claims) {
			continue
		}
		claim := normalizeClaim(text[loc[0]:loc[1]])
		claims = append(claims, numericClaim{start: loc[0], end: loc[1], text: claim})
	}
	for _, loc := range yearRE.FindAllStringIndex(text, -1) {
		if coveredByClaim(loc, claims) {
			continue
		}
		claims = append(claims, numericClaim{start: loc[0], end: loc[1], text: text[loc[0]:loc[1]]})
	}
	for _, loc := range standaloneNumberRE.FindAllStringIndex(text, -1) {
		if coveredByClaim(loc, claims) {
			continue
		}
		claims = append(claims, numericClaim{start: loc[0], end: loc[1], text: normalizeClaim(text[loc[0]:loc[1]])})
	}
	sort.SliceStable(claims, func(i, j int) bool { return claims[i].start < claims[j].start })

	out := make([]string, 0, len(claims))
	seen := map[string]bool{}
	for _, claim := range claims {
		if claim.text == "" || seen[claim.text] {
			continue
		}
		seen[claim.text] = true
		out = append(out, claim.text)
	}
	return out
}

type numericClaim struct {
	start int
	end   int
	text  string
}

func coveredByClaim(span []int, claims []numericClaim) bool {
	for _, claim := range claims {
		if span[0] >= claim.start && span[1] <= claim.end {
			return true
		}
	}
	return false
}

// FabricatedNumbers returns numeric claims that have no textual support in the
// evidence corpus. Matching is deliberately literal after normalising digits,
// spaces and digit separators; it never invents support.
func FabricatedNumbers(s, corpus string) []string {
	claims := NumericClaims(s)
	if len(claims) == 0 {
		return nil
	}
	compactCorpus := compactNumeric(corpus)
	var bad []string
	for _, claim := range claims {
		if strings.Contains(compactCorpus, compactNumeric(claim)) {
			continue
		}
		bad = append(bad, claim)
	}
	return bad
}

// GroundedText runs the complete deterministic verifier. It checks anti-slop,
// citation range, URL provenance and numeric support. It does not require at
// least one citation; callers that need a citation use ParseCitations.
func GroundedText(s string, maxCitation int, allowedURLs []string, corpus string) (bool, string) {
	if ContainsAISlop(s) {
		return false, "anti_slop"
	}
	if len(InvalidCitations(s, maxCitation)) > 0 {
		return false, "citation_out_of_range"
	}
	if len(FabricatedURLs(s, allowedURLs)) > 0 {
		return false, "fabricated_url"
	}
	if len(FabricatedNumbers(s, corpus)) > 0 {
		return false, "fabricated_number"
	}
	return true, ""
}

func normalizeNumericText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= '０' && r <= '９':
			b.WriteRune('0' + (r - '０'))
		case r == '．':
			b.WriteRune('.')
		case r == '％':
			b.WriteRune('%')
		case r == '，':
			b.WriteRune(',')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func normalizeClaim(s string) string {
	s = normalizeNumericText(s)
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, ",", "")
	s = strings.TrimSpace(s)
	return s
}

func compactNumeric(s string) string {
	s = normalizeNumericText(s)
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "\t", "")
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, ",", "")
	return s
}

package search

import (
	"sort"
	"strings"

	"fanzhesou/internal/verify"
)

// BuildCandidates applies the v0.3 evidence funnel to normalized retrieval
// items:
//
//   - items are de-duplicated by ContentID then canonical URL;
//   - a review/ad Zhihu item never contributes its body, but up to three
//     CommentInfoList samples are rescued as one zhihu_comment candidate;
//   - a normal Zhihu answer becomes a zhihu_argument candidate whose sentences
//     are [S1]..[Sn] from the body;
//   - global_search items become global candidates with the same sentence
//     selection and review filter;
//   - the prompt stays bounded: at most 9 Zhihu candidates then 3 global ones.
//
// Candidates are ordered by source (Zhihu first) and VoteUpCount so the k1..kn
// IDs are stable for tests and for the AI selection contract.
func BuildCandidates(items []SourceItem) []Candidate {
	if len(items) == 0 {
		return nil
	}
	unique := dedupeSourceItems(items)
	zhihu := make([]Candidate, 0, len(unique))
	global := make([]Candidate, 0, len(unique))
	for _, item := range unique {
		candidate, ok := candidateFromSource(item)
		if !ok {
			continue
		}
		if candidate.FromZhihu {
			zhihu = append(zhihu, candidate)
		} else {
			global = append(global, candidate)
		}
	}
	sortCandidates(zhihu)
	sortCandidates(global)
	if len(zhihu) > maxZhihuCandidates {
		zhihu = zhihu[:maxZhihuCandidates]
	}
	if len(global) > maxGlobalCandidates {
		global = global[:maxGlobalCandidates]
	}
	out := make([]Candidate, 0, len(zhihu)+len(global))
	out = append(out, zhihu...)
	out = append(out, global...)
	for index := range out {
		out[index].Key = "k" + itoa(index+1)
	}
	return out
}

func dedupeSourceItems(items []SourceItem) []SourceItem {
	out := make([]SourceItem, 0, len(items))
	index := map[string]int{}
	for _, item := range items {
		item.Title = strings.TrimSpace(item.Title)
		item.URL = strings.TrimSpace(item.URL)
		item.Body = strings.TrimSpace(item.Body)
		if item.URL == "" {
			continue
		}
		key := strings.TrimSpace(item.ContentID)
		if key == "" {
			key = strings.TrimSpace(normalizeURL(item.URL))
		}
		if key == "" {
			continue
		}
		key = strings.ToLower(key)
		if existing, ok := index[key]; ok {
			// The same item can arrive from several reverse queries. Keep the
			// richer/higher-vote copy instead of emitting duplicate candidates.
			if item.Votes > out[existing].Votes || (item.Votes == out[existing].Votes && len(item.Body) > len(out[existing].Body)) {
				out[existing] = item
			}
			continue
		}
		index[key] = len(out)
		out = append(out, item)
	}
	return out
}

func candidateFromSource(item SourceItem) (Candidate, bool) {
	title := strings.TrimSpace(item.Title)
	body := strings.TrimSpace(item.Body)
	review := IsReviewOrAd(title, body)
	comments := clampComments(item.Comments)
	base := Candidate{
		ContentID:    strings.TrimSpace(item.ContentID),
		Option:       strings.TrimSpace(item.Option),
		Title:        title,
		URL:          strings.TrimSpace(item.URL),
		Comments:     comments,
		Votes:        item.Votes,
		Year:         item.Year,
		Author:       strings.TrimSpace(item.Author),
		Published:    item.Published,
		IsReviewOrAd: review,
		FromZhihu:    !item.IsGlobal,
	}
	if review {
		if item.IsGlobal {
			// The comment-rescue contract is Zhihu-specific; a global
			// review/ad page is excluded outright.
			return Candidate{}, false
		}
		sentences := RescueComments(comments)
		if len(sentences) == 0 {
			return Candidate{}, false
		}
		base.SourceKind = "zhihu_comment"
		base.Body = "" // review body is never answer evidence
		base.Sentences = sentences
		return base, true
	}
	sentences := SplitNumbered(body, "S")
	if len(sentences) == 0 {
		return Candidate{}, false
	}
	base.Body = body
	base.Sentences = sentences
	if item.IsGlobal {
		base.SourceKind = "global"
	} else {
		base.SourceKind = "zhihu_argument"
	}
	return base, true
}

func clampComments(comments []string) []string {
	if len(comments) == 0 {
		return nil
	}
	out := make([]string, 0, maxRescuedComments)
	for _, comment := range comments {
		comment = strings.Join(strings.Fields(comment), " ")
		if comment == "" {
			continue
		}
		out = append(out, comment)
		if len(out) == maxRescuedComments {
			break
		}
	}
	return out
}

func sortCandidates(candidates []Candidate) {
	sort.SliceStable(candidates, func(i, j int) bool {
		left, right := candidates[i], candidates[j]
		if left.Votes != right.Votes {
			return left.Votes > right.Votes
		}
		if left.Year != right.Year {
			return left.Year > right.Year
		}
		if left.ContentID != right.ContentID {
			return left.ContentID < right.ContentID
		}
		return left.URL < right.URL
	})
}

func normalizeURL(raw string) string {
	return verify.NormalizeURL(raw)
}

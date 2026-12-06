package search

import (
	"sort"
	"strings"

	"fanzhesou/internal/verify"
)

// CandidateDrop is one retrieval item or candidate that the deterministic
// evidence funnel removed. It exists only for diagnostics (the search trace):
// collecting a drop never changes which candidates are built.
//
// Stage is the funnel step that made the decision. The engine records
// usableItem/relevanceScore/isNoise; this package records dedupe, IsReviewOrAd,
// candidate_cap and sentenceSplit. Reason names the exact marker, score or cap
// that rejected the item.
type CandidateDrop struct {
	ContentID string
	Title     string
	Source    string // zhihu | global | github
	Stage     string
	Reason    string
}

// RescuedComment records one review/ad item that survived only through its
// comment samples (Candidate.SourceKind == zhihu_comment).
type RescuedComment struct {
	ContentID string
	Title     string
	Source    string
	// CommentCount is the number of comment samples the candidate actually
	// contributed (clamped to the contract cap).
	CommentCount int
	// SentenceCount is the number of numbered comment sentences ([C1]..[Ck]).
	SentenceCount int
}

// SurvivingCandidate is one candidate that reached the atomic pool. SourceKey is
// the P1..Pn key BuildAtomicPool assigns by candidate order, so it matches the
// atomic sentence IDs (P1_S1...) in the same trace.
type SurvivingCandidate struct {
	Key           string
	SourceKey     string
	Option        string
	SourceKind    string
	ContentType   string
	Title         string
	Votes         int
	Year          int
	SentenceCount int
}

// CandidateObservation collects the funnel's decision data. A nil observation
// disables recording; every field is additive and never read back by the build.
type CandidateObservation struct {
	Dropped         []CandidateDrop
	RescuedComments []RescuedComment
	Surviving       []SurvivingCandidate
	// LowValueSentences counts source fragments discarded as low-value while
	// splitting the surviving candidates (see SplitStats).
	LowValueSentences int
	// SurvivingSentences counts accepted numbered sentences across the surviving
	// candidates, i.e. the raw atomic sentences before the pool flatten.
	SurvivingSentences int
}

func (o *CandidateObservation) addDrops(drops []CandidateDrop) {
	if o == nil || len(drops) == 0 {
		return
	}
	o.Dropped = append(o.Dropped, drops...)
}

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
// Candidates are ordered by source family (Zhihu first), then by source type
// within the family (native Answers, then Articles/专栏, then rescued comment
// samples), then by VoteUpCount and Year, so the k1..kn IDs are stable for
// tests and for the AI selection contract. A rescued comment candidate has no
// vote count of its own and therefore never inherits the excluded review/ad
// item's VoteUpCount.
func BuildCandidates(items []SourceItem) []Candidate {
	return BuildCandidatesObserved(items, nil)
}

// BuildCandidatesObserved is BuildCandidates plus the observation-only funnel
// record. The returned candidates, their order and their keys are identical to
// BuildCandidates; the observation is written after every decision is made and
// is never consulted while building.
func BuildCandidatesObserved(items []SourceItem, obs *CandidateObservation) []Candidate {
	if len(items) == 0 {
		return nil
	}
	unique, dedupeDrops := dedupeSourceItemsObserved(items)
	obs.addDrops(dedupeDrops)
	// Low-value sentence drops are attributed to the source item key so only the
	// candidates that survive the cap contribute to the pool's raw count.
	lowValueByKey := make(map[string]int, len(unique))
	zhihu := make([]Candidate, 0, len(unique))
	global := make([]Candidate, 0, len(unique))
	for _, item := range unique {
		reviewReason := ReviewOrAdReason(item.Title, item.Body)
		stats := &SplitStats{}
		candidate, ok := candidateFromSource(item, reviewReason, stats)
		lowValueByKey[sourceItemKey(item)] += stats.LowValue
		if !ok {
			source := "zhihu"
			if item.IsGlobal {
				source = "global"
			}
			stage, reason := "sentenceSplit", "no usable sentence"
			if reviewReason != "" {
				stage = "IsReviewOrAd"
				if item.IsGlobal {
					reason = reviewReason + " (global review/ad page excluded)"
				} else {
					reason = reviewReason + " (no usable comment sample rescued)"
				}
			}
			obs.addDrops([]CandidateDrop{{
				ContentID: item.ContentID,
				Title:     item.Title,
				Source:    source,
				Stage:     stage,
				Reason:    reason,
			}})
			continue
		}
		if candidate.IsReviewOrAd {
			if obs != nil {
				obs.RescuedComments = append(obs.RescuedComments, RescuedComment{
					ContentID:     candidate.ContentID,
					Title:         candidate.Title,
					Source:        sourceOfCandidate(candidate),
					CommentCount:  len(candidate.Comments),
					SentenceCount: len(candidate.Sentences),
				})
			}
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
		obs.addDrops(candidateCapDrops(zhihu[maxZhihuCandidates:], "zhihu candidate cap 9 exceeded"))
		zhihu = zhihu[:maxZhihuCandidates]
	}
	if len(global) > maxGlobalCandidates {
		obs.addDrops(candidateCapDrops(global[maxGlobalCandidates:], "global candidate cap 3 exceeded"))
		global = global[:maxGlobalCandidates]
	}
	out := make([]Candidate, 0, len(zhihu)+len(global))
	out = append(out, zhihu...)
	out = append(out, global...)
	for index := range out {
		out[index].Key = "k" + itoa(index+1)
	}
	if obs != nil {
		for index, candidate := range out {
			obs.Surviving = append(obs.Surviving, SurvivingCandidate{
				Key:           candidate.Key,
				SourceKey:     "P" + itoa(index+1),
				Option:        candidate.Option,
				SourceKind:    candidate.SourceKind,
				ContentType:   candidate.ContentType,
				Title:         candidate.Title,
				Votes:         candidate.Votes,
				Year:          candidate.Year,
				SentenceCount: len(candidate.Sentences),
			})
			obs.SurvivingSentences += len(candidate.Sentences)
			obs.LowValueSentences += lowValueByKey[sourceItemKey(SourceItem{
				ContentID: candidate.ContentID,
				URL:       candidate.URL,
			})]
		}
	}
	return out
}

// candidateCapDrops describes the candidates removed by the prompt-size cap.
func candidateCapDrops(dropped []Candidate, reason string) []CandidateDrop {
	out := make([]CandidateDrop, 0, len(dropped))
	for _, candidate := range dropped {
		out = append(out, CandidateDrop{
			ContentID: candidate.ContentID,
			Title:     candidate.Title,
			Source:    sourceOfCandidate(candidate),
			Stage:     "candidate_cap",
			Reason:    reason,
		})
	}
	return out
}

// sourceOfCandidate maps a candidate back to its retrieval source family.
func sourceOfCandidate(candidate Candidate) string {
	if candidate.FromZhihu {
		return "zhihu"
	}
	return "global"
}

// sourceItemKey reproduces the dedupe key of dedupeSourceItemsObserved so a
// surviving candidate can be matched back to the stats collected for its item.
func sourceItemKey(item SourceItem) string {
	key := strings.TrimSpace(item.ContentID)
	if key == "" {
		key = strings.TrimSpace(normalizeURL(item.URL))
	}
	return strings.ToLower(key)
}

// dedupeSourceItems keeps the richer copy of each item. It is the no-observation
// wrapper; BuildCandidatesObserved uses the observed variant.
func dedupeSourceItems(items []SourceItem) []SourceItem {
	out, _ := dedupeSourceItemsObserved(items)
	return out
}

func dedupeSourceItemsObserved(items []SourceItem) ([]SourceItem, []CandidateDrop) {
	out := make([]SourceItem, 0, len(items))
	drops := make([]CandidateDrop, 0)
	index := map[string]int{}
	for _, item := range items {
		item.Title = strings.TrimSpace(item.Title)
		item.URL = strings.TrimSpace(item.URL)
		item.Body = strings.TrimSpace(item.Body)
		source := "zhihu"
		if item.IsGlobal {
			source = "global"
		}
		if item.URL == "" {
			drops = append(drops, CandidateDrop{
				ContentID: item.ContentID, Title: item.Title, Source: source,
				Stage: "dedupe", Reason: "empty url",
			})
			continue
		}
		key := strings.TrimSpace(item.ContentID)
		if key == "" {
			key = strings.TrimSpace(normalizeURL(item.URL))
		}
		if key == "" {
			drops = append(drops, CandidateDrop{
				ContentID: item.ContentID, Title: item.Title, Source: source,
				Stage: "dedupe", Reason: "empty content id and url",
			})
			continue
		}
		key = strings.ToLower(key)
		if existing, ok := index[key]; ok {
			// The same item can arrive from several reverse queries. Keep the
			// richer/higher-vote copy instead of emitting duplicate candidates.
			if item.Votes > out[existing].Votes || (item.Votes == out[existing].Votes && len(item.Body) > len(out[existing].Body)) {
				out[existing] = item
			}
			drops = append(drops, CandidateDrop{
				ContentID: item.ContentID, Title: item.Title, Source: source,
				Stage: "dedupe", Reason: "duplicate of " + key + " (kept richer copy)",
			})
			continue
		}
		index[key] = len(out)
		out = append(out, item)
	}
	return out, drops
}

func candidateFromSource(item SourceItem, reviewReason string, stats *SplitStats) (Candidate, bool) {
	title := strings.TrimSpace(item.Title)
	body := strings.TrimSpace(item.Body)
	review := reviewReason != ""
	comments := clampComments(item.Comments)
	base := Candidate{
		ContentID:    strings.TrimSpace(item.ContentID),
		Option:       strings.TrimSpace(item.Option),
		Title:        title,
		URL:          strings.TrimSpace(item.URL),
		ContentType:  strings.ToLower(strings.TrimSpace(item.ContentType)),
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
		sentences := RescueCommentsWithStats(comments, stats)
		if len(sentences) == 0 {
			return Candidate{}, false
		}
		base.SourceKind = "zhihu_comment"
		base.Body = "" // review body is never answer evidence
		base.Sentences = sentences
		// The comment samples have no vote count of their own: the review/ad
		// answer's VoteUpCount belongs to the excluded body, not to the rescued
		// comment. Keeping it would both misreport the comment and let the
		// advertorial outrank native answers inside the pool.
		base.Votes = 0
		return base, true
	}
	sentences := SplitNumberedWithStats(body, "S", stats)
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

// sortCandidates orders one source family. The primary key is the source type
// (native Answer, then Article/专栏, then rescued comment), so a comment card
// can never jump ahead of an answer just because the excluded advertorial had
// more votes; votes and year only order candidates inside the same type.
func sortCandidates(candidates []Candidate) {
	sort.SliceStable(candidates, func(i, j int) bool {
		left, right := candidates[i], candidates[j]
		if leftRank, rightRank := candidateSourceRank(left), candidateSourceRank(right); leftRank != rightRank {
			return leftRank < rightRank
		}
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

package zhihu

import "time"

// SearchResponse is the normalized payload shared by zhihu_search and
// global_search. Both endpoints return `Data:{HasMore, Items, ...}`.
type SearchResponse struct {
	HasMore      bool   // server currently always returns false; never paginate
	SearchHashID string // zhihu_search only
	EmptyReason  string // zhihu_search only, present when Items is empty
	Items        []Item
}

// Item is one normalized search result.
//
// Field pitfalls this type deliberately absorbs (measured against the real
// developer API, see docs/zhihu_field_notes in the probe report):
//   - ContentType casing is inconsistent ("Answer" / "answer"), so it is
//     lower-cased here; compare with Answer types via IsAnswer.
//   - Both CreateTime (undocumented but always present) and EditTime are
//     10-digit second timestamps; both are parsed into time.Time.
//   - CommentInfoList may be missing entirely (not just empty), only carries
//     Content, and never returns more than 3 samples. CommentCount is the
//     total and is independent from CommentSamples.
//   - AuthorityLevel is a *string* ("1".."4") and is heavily skewed; it must
//     never be treated as proof.
//   - RankingScore is a float but is not 0..1 and is only comparable inside
//     one response.
//   - URL carries open-platform UTM tracking. URL preserves the original for
//     traceability while CleanURL is the display value with tracking stripped.
type Item struct {
	Title            string
	ContentType      string // lower-cased: answer | article | question | zvideo ...
	ContentID        string
	ContentText      string // summary exactly as returned; may contain <em> tags
	CleanContentText string // markup/zero-width stripped summary used for quotes
	URL              string // original URL, tracking parameters preserved; "" when not http(s)
	CleanURL         string // display URL, tracking parameters removed; "" when not http(s)
	CommentCount     int    // total comments reported by Zhihu, not the sample size
	CommentSamples   int    // len(Comments); probe shows a maximum of 3
	Comments         []string
	VoteUpCount      int
	AuthorName       string
	AuthorBadge      string
	AuthorBadgeText  string
	AuthorSignature  string // undocumented but present in practice
	AuthorityLevel   string // "1".."4" weak signal, sorting/score only
	RankingScore     float64
	CreateTime       time.Time // published time; zero when the API omitted it
	EditTime         time.Time // last edit; zero when the API omitted it
	HasMore          bool      // response-level HasMore copied onto each item
	IsGlobal         bool      // true when served by global_search
}

// Published returns the best available publication time. Some responses omit
// CreateTime, so EditTime is the fallback.
func (i Item) Published() time.Time {
	if !i.CreateTime.IsZero() {
		return i.CreateTime
	}
	return i.EditTime
}

// IsAnswer reports whether the item is an Answer, tolerating casing drift.
func (i Item) IsAnswer() bool { return i.ContentType == "answer" }

// HasComments reports whether the API returned comment samples for this item.
func (i Item) HasComments() bool { return len(i.Comments) > 0 }

// QuotaItem is one row of GET /api/v1/quota.
//
// Quota is eventually consistent: the probe observed TotalUsed staying at 0 for
// minutes after 25 real calls. Local atomic counters (model.Cache) are the
// source of truth for the hard budget; this endpoint is only for reconciliation.
type QuotaItem struct {
	APIID          string
	APIName        string
	TotalQuota     int64
	TotalUsed      int64
	RemainingQuota int64
}

// HotItem is one normalized hot_list row.
type HotItem struct {
	Title        string
	URL          string // original tracking URL
	CleanURL     string // display URL with tracking params stripped
	ThumbnailURL string // empty when Zhihu returned none
	Summary      string // raw summary
	CleanSummary string // normalized summary safe for quotes
}

// HotListResponse is the normalized hot_list payload.
type HotListResponse struct {
	Total int
	Items []HotItem
}

// QuestionAnswer is one normalized question_answers row.
type QuestionAnswer struct {
	ContentType  string // always "answer" from the official API
	ContentToken string
	URL          string
	CleanURL     string
	Summary      string
	CleanSummary string
}

// QuestionAnswersResponse is the normalized question_answers payload.
type QuestionAnswersResponse struct {
	Items      []QuestionAnswer
	IsEnd      bool
	NextOffset int64
	Total      int64 // Paging.Totals; may be absent (0)
}

// Favlist is one user_favlists row. URLToken is kept as a string to preserve the
// int64 precision the official API returns.
type Favlist struct {
	URLToken    string
	URL         string
	CleanURL    string
	Title       string
	Description string
	IsPublic    bool
}

// CollectionItem is one user_collections row.
type CollectionItem struct {
	ContentType   string
	URL           string
	CleanURL      string
	Title         string
	Summary       string
	CleanSummary  string
	Author        string
	LikeCount     int
	CommentCount  int
	FavoriteCount int
	CreatedAt     time.Time
	FavTime       time.Time
}

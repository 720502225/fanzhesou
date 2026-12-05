package zhihu

import (
	"bytes"
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxCommentSamples = 3
	// trackingKeys are query parameters Zhihu appends for attribution. They are
	// stripped from CleanURL but preserved in URL.
	trackingKeyShareCode = "share_code"
	trackingKeySPS       = "spm"
)

var (
	emTagRE       = regexp.MustCompile(`(?i)</?em\s*>`)
	zeroWidthRune = map[rune]bool{
		'\u200b': true, '\u200c': true, '\u200d': true, '\u2060': true, '\ufeff': true,
	}
)

// envelope is the OpenAPI response frame: {Code, Message, Data}.
type envelope struct {
	Code    int             `json:"Code"`
	Message string          `json:"Message"`
	Data    json.RawMessage `json:"Data"`
}

// flexString accepts a JSON string or a JSON number. AuthorityLevel is
// documented as a string but the platform has been observed sending numbers.
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		*f = ""
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = flexString(s)
		return nil
	}
	*f = flexString(string(b))
	return nil
}

// flexFloat accepts a JSON number or a numeric string (RankingScore).
type flexFloat float64

func (f *flexFloat) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		*f = 0
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil {
			*f = 0
			return nil
		}
		*f = flexFloat(v)
		return nil
	}
	var v float64
	if err := json.Unmarshal(b, &v); err != nil {
		// Tolerate odd field encodings: one bad item must not kill the response.
		*f = 0
		return nil
	}
	*f = flexFloat(v)
	return nil
}

// flexInt64 accepts JSON numbers, numeric strings and null. Counts and epoch
// fields are int32/int64 in the docs but are decoded defensively.
type flexInt64 int64

func (f *flexInt64) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		*f = 0
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			*f = 0
			return nil
		}
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			*f = 0
			return nil
		}
		*f = flexInt64(v)
		return nil
	}
	var v float64
	if err := json.Unmarshal(b, &v); err != nil {
		*f = 0
		return nil
	}
	*f = flexInt64(v)
	return nil
}

type rawComment struct {
	Content string `json:"Content"`
}

type rawItem struct {
	Title           string       `json:"Title"`
	ContentType     string       `json:"ContentType"`
	ContentID       string       `json:"ContentID"`
	ContentText     string       `json:"ContentText"`
	URL             string       `json:"Url"`
	CommentCount    flexInt64    `json:"CommentCount"`
	VoteUpCount     flexInt64    `json:"VoteUpCount"`
	AuthorName      string       `json:"AuthorName"`
	AuthorAvatar    string       `json:"AuthorAvatar"`
	AuthorBadge     string       `json:"AuthorBadge"`
	AuthorBadgeText string       `json:"AuthorBadgeText"`
	AuthorSignature string       `json:"AuthorSignature"`
	AuthorityLevel  flexString   `json:"AuthorityLevel"`
	RankingScore    flexFloat    `json:"RankingScore"`
	CreateTime      flexInt64    `json:"CreateTime"`
	EditTime        flexInt64    `json:"EditTime"`
	CommentInfoList []rawComment `json:"CommentInfoList"`
}

type rawSearchData struct {
	HasMore      bool       `json:"HasMore"`
	SearchHashID flexString `json:"SearchHashId"`
	EmptyReason  flexString `json:"EmptyReason"`
	Items        []*rawItem `json:"Items"`
}

type rawQuotaItem struct {
	APIID          flexString `json:"APIID"`
	APIName        flexString `json:"APIName"`
	TotalQuota     flexInt64  `json:"TotalQuota"`
	TotalUsed      flexInt64  `json:"TotalUsed"`
	RemainingQuota flexInt64  `json:"RemainingQuota"`
}

// decodeEnvelope validates the {Code, Message, Data} frame and returns the raw
// Data payload. A non-zero Code is always an error, even on HTTP 200.
func decodeEnvelope(op string, status int, body []byte) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, &ResponseError{Op: op, Status: status, Reason: "empty body"}
	}
	var env envelope
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return nil, &ResponseError{Op: op, Status: status, Reason: "invalid json envelope", Err: err}
	}
	if env.Code != CodeOK {
		return nil, &APIError{Op: op, Code: env.Code, HTTPStatus: status, Message: sanitizeMessage(env.Message)}
	}
	if len(env.Data) == 0 || bytes.Equal(bytes.TrimSpace(env.Data), []byte("null")) {
		return nil, &ResponseError{Op: op, Status: status, Reason: "missing Data field"}
	}
	return env.Data, nil
}

// parseSearchResponse normalizes search Data. Items may be missing or null on
// an empty result set; that is not an error. Items whose title or summary carries
// corrupted text (U+FFFD replacement runes, private-use area runes, control
// characters, invalid UTF-8) are dropped entirely so corrupted quotes can never
// reach the evidence layer.
func parseSearchResponse(data json.RawMessage, isGlobal bool) (*SearchResponse, error) {
	var raw rawSearchData
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, &ResponseError{Op: "search", Status: 200, Reason: "invalid search data", Err: err}
	}
	resp := &SearchResponse{
		HasMore:      raw.HasMore,
		SearchHashID: strings.TrimSpace(string(raw.SearchHashID)),
		EmptyReason:  strings.TrimSpace(string(raw.EmptyReason)),
		Items:        make([]Item, 0, len(raw.Items)),
	}
	for _, ri := range raw.Items {
		if ri == nil {
			continue
		}
		item, ok := normalizeItem(ri, raw.HasMore, isGlobal)
		if !ok {
			continue
		}
		resp.Items = append(resp.Items, item)
	}
	return resp, nil
}

// normalizeItem returns ok=false when the item carries text that cannot be
// displayed as a trustworthy quote or title.
func normalizeItem(ri *rawItem, hasMore, isGlobal bool) (Item, bool) {
	title := normalizeText(ri.Title)
	contentText := strings.TrimSpace(ri.ContentText)
	if !textIsClean(title) || !textIsClean(contentText) {
		return Item{}, false
	}
	governedText := normalizeText(contentText)
	if !textIsClean(governedText) {
		return Item{}, false
	}
	rawURL := strings.TrimSpace(ri.URL)
	displayURL := cleanURL(rawURL)
	if displayURL == "" {
		// Invalid scheme/host: never surface it, so no caller can render or
		// hash a dangerous link.
		rawURL = ""
	}
	comments := normalizeComments(ri.CommentInfoList)
	return Item{
		Title:            title,
		ContentType:      strings.ToLower(strings.TrimSpace(ri.ContentType)),
		ContentID:        strings.TrimSpace(ri.ContentID),
		ContentText:      contentText,
		CleanContentText: governedText,
		URL:              rawURL,
		CleanURL:         displayURL,
		CommentCount:     int(ri.CommentCount),
		CommentSamples:   len(comments),
		Comments:         comments,
		VoteUpCount:      int(ri.VoteUpCount),
		AuthorName:       strings.TrimSpace(ri.AuthorName),
		AuthorBadge:      strings.TrimSpace(ri.AuthorBadge),
		AuthorBadgeText:  strings.TrimSpace(ri.AuthorBadgeText),
		AuthorSignature:  strings.TrimSpace(ri.AuthorSignature),
		AuthorityLevel:   strings.TrimSpace(string(ri.AuthorityLevel)),
		RankingScore:     float64(ri.RankingScore),
		CreateTime:       epochTime(int64(ri.CreateTime)),
		EditTime:         epochTime(int64(ri.EditTime)),
		HasMore:          hasMore,
		IsGlobal:         isGlobal,
	}, true
}

// normalizeComments trims samples, drops empties and hard-caps at 3. The
// CommentInfoList key may be absent entirely (nil here), which is valid.
// Corrupted samples are skipped: a single bad comment must not surface as a
// quote, but it also must not discard an otherwise clean item.
func normalizeComments(raw []rawComment) []string {
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, maxCommentSamples)
	for _, c := range raw {
		content := normalizeText(c.Content)
		if content == "" || !textIsClean(content) {
			continue
		}
		out = append(out, content)
		if len(out) == maxCommentSamples {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// textIsClean reports whether s is safe to display as a quote or title.
//
// Rejected: invalid UTF-8, U+FFFD replacement runes (how corrupted upstream
// bytes appear after JSON decoding), private-use-area runes (U+E000–U+F8FF and
// the supplementary PUA planes) and control characters other than \t \r \n.
// The audit finding F-01 showed a live global_search source arriving with
// U+FFFD and PUA glyphs; such text must never become evidence.
func textIsClean(s string) bool {
	if s == "" {
		return true
	}
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		switch {
		case r == utf8.RuneError:
			return false
		case r >= 0xE000 && r <= 0xF8FF:
			return false
		case r >= 0xF0000 && r <= 0x10FFFD:
			return false
		case r < 0x20 && r != '\n' && r != '\r' && r != '\t':
			return false
		case r == 0x7F, r >= 0x80 && r <= 0x9F:
			return false
		}
	}
	return true
}

// normalizeText strips <em> highlight tags, resolves HTML entities and removes
// zero-width characters. Quotes are always cut from this normalized text so a
// verbatim check against CleanContentText always passes.
func normalizeText(s string) string {
	if s == "" {
		return ""
	}
	s = emTagRE.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.Map(func(r rune) rune {
		if zeroWidthRune[r] {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// epochTime accepts 10-digit second timestamps and defensively handles
// millisecond/microsecond values. Non-positive values become the zero time.
func epochTime(v int64) time.Time {
	switch {
	case v <= 0:
		return time.Time{}
	case v > 1_000_000_000_000_000:
		return time.Unix(v/1_000_000, 0)
	case v > 1_000_000_000_000:
		return time.Unix(v/1000, 0)
	default:
		return time.Unix(v, 0)
	}
}

// cleanURL returns the display URL with open-platform tracking parameters
// removed, or "" when the URL is not a valid http(s) URL. Invalid URLs are
// never surfaced: callers must not render or hash them.
func cleanURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	if u.Hostname() == "" {
		return ""
	}
	u.Scheme = scheme
	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""
	if u.RawQuery != "" {
		values := u.Query()
		for key := range values {
			lower := strings.ToLower(key)
			if strings.HasPrefix(lower, "utm_") || lower == trackingKeyShareCode || lower == trackingKeySPS || lower == "utm_psn" {
				values.Del(key)
			}
		}
		u.RawQuery = values.Encode()
	}
	return u.String()
}

// parseQuotaResponse accepts the documented shape (Data is an array of quota
// items) and tolerates a wrapped `{Items:[...]}` shape.
func parseQuotaResponse(data json.RawMessage) ([]QuotaItem, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, &ResponseError{Op: "quota", Status: 200, Reason: "empty quota data"}
	}
	var items []rawQuotaItem
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return nil, &ResponseError{Op: "quota", Status: 200, Reason: "invalid quota array", Err: err}
		}
	} else {
		var wrapped struct {
			Items []rawQuotaItem `json:"Items"`
		}
		if err := json.Unmarshal(trimmed, &wrapped); err != nil {
			return nil, &ResponseError{Op: "quota", Status: 200, Reason: "invalid quota data", Err: err}
		}
		items = wrapped.Items
	}
	out := make([]QuotaItem, 0, len(items))
	for _, it := range items {
		id := strings.TrimSpace(string(it.APIID))
		if id == "" {
			continue
		}
		out = append(out, QuotaItem{
			APIID:          id,
			APIName:        strings.TrimSpace(string(it.APIName)),
			TotalQuota:     int64(it.TotalQuota),
			TotalUsed:      int64(it.TotalUsed),
			RemainingQuota: int64(it.RemainingQuota),
		})
	}
	return out, nil
}

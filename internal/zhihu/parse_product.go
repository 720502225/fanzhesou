package zhihu

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// rawHotData / rawHotItem mirror GET /api/v1/content/hot_list.
type rawHotData struct {
	Total flexInt64     `json:"Total"`
	Items []*rawHotItem `json:"Items"`
}

type rawHotItem struct {
	Title        string `json:"Title"`
	URL          string `json:"Url"`
	ThumbnailURL string `json:"ThumbnailUrl"`
	Summary      string `json:"Summary"`
}

// rawQuestionData mirrors GET /api/v1/content/question_answers.
type rawQuestionData struct {
	Items  []*rawQuestionAnswer `json:"Items"`
	Paging struct {
		IsEnd      bool      `json:"IsEnd"`
		NextOffset flexInt64 `json:"NextOffset"`
		Totals     flexInt64 `json:"Totals"`
	} `json:"Paging"`
}

type rawQuestionAnswer struct {
	ContentType  string `json:"ContentType"`
	ContentToken string `json:"ContentToken"`
	URL          string `json:"Url"`
	Summary      string `json:"Summary"`
}

// rawFavlist / rawCollection mirror GET /api/v1/user/favlists and
// /api/v1/user/collections.
type rawFavlistData struct {
	Items []*rawFavlist `json:"Items"`
}

type rawFavlist struct {
	URLToken    flexString `json:"UrlToken"`
	URL         string     `json:"Url"`
	Title       string     `json:"Title"`
	Description string     `json:"Description"`
	IsPublic    bool       `json:"IsPublic"`
}

type rawCollectionData struct {
	Items []*rawCollection `json:"Items"`
}

type rawCollection struct {
	ContentType   string     `json:"ContentType"`
	URL           string     `json:"Url"`
	Title         string     `json:"Title"`
	Summary       string     `json:"Summary"`
	CreatedAt     flexInt64  `json:"CreatedAt"`
	FavTime       flexInt64  `json:"FavTime"`
	LikeCount     flexInt64  `json:"LikeCount"`
	CommentCount  flexInt64  `json:"CommentCount"`
	FavoriteCount flexInt64  `json:"FavoriteCount"`
	Author        *rawAuthor `json:"Author"`
}

type rawAuthor struct {
	Name string `json:"Name"`
	URL  string `json:"Url"`
}

func parseHotListResponse(data json.RawMessage) (*HotListResponse, error) {
	var raw rawHotData
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, &ResponseError{Op: "hot_list", Status: 200, Reason: "invalid hot list data", Err: err}
	}
	resp := &HotListResponse{Total: int(raw.Total), Items: make([]HotItem, 0, len(raw.Items))}
	for _, ri := range raw.Items {
		if ri == nil {
			continue
		}
		title := normalizeText(ri.Title)
		summary := normalizeText(ri.Summary)
		if !textIsClean(title) || !textIsClean(summary) {
			continue
		}
		rawURL := strings.TrimSpace(ri.URL)
		clean := cleanURL(rawURL)
		if clean == "" {
			rawURL = ""
		}
		resp.Items = append(resp.Items, HotItem{
			Title:        title,
			URL:          rawURL,
			CleanURL:     clean,
			ThumbnailURL: safeImageURL(ri.ThumbnailURL),
			Summary:      strings.TrimSpace(ri.Summary),
			CleanSummary: summary,
		})
	}
	if resp.Total <= 0 {
		resp.Total = len(resp.Items)
	}
	return resp, nil
}

func parseQuestionAnswersResponse(data json.RawMessage) (*QuestionAnswersResponse, error) {
	var raw rawQuestionData
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, &ResponseError{Op: "question_answers", Status: 200, Reason: "invalid question answers data", Err: err}
	}
	resp := &QuestionAnswersResponse{
		Items:      make([]QuestionAnswer, 0, len(raw.Items)),
		IsEnd:      raw.Paging.IsEnd,
		NextOffset: int64(raw.Paging.NextOffset),
		Total:      int64(raw.Paging.Totals),
	}
	for _, ri := range raw.Items {
		if ri == nil {
			continue
		}
		summary := normalizeText(ri.Summary)
		if !textIsClean(summary) {
			continue
		}
		rawURL := strings.TrimSpace(ri.URL)
		clean := cleanURL(rawURL)
		if clean == "" {
			rawURL = ""
		}
		resp.Items = append(resp.Items, QuestionAnswer{
			ContentType:  strings.ToLower(strings.TrimSpace(ri.ContentType)),
			ContentToken: strings.TrimSpace(ri.ContentToken),
			URL:          rawURL,
			CleanURL:     clean,
			Summary:      strings.TrimSpace(ri.Summary),
			CleanSummary: summary,
		})
	}
	return resp, nil
}

func parseFavlists(data json.RawMessage) ([]Favlist, error) {
	var raw rawFavlistData
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, &ResponseError{Op: "user_favlists", Status: 200, Reason: "invalid favlists data", Err: err}
	}
	out := make([]Favlist, 0, len(raw.Items))
	for _, ri := range raw.Items {
		if ri == nil {
			continue
		}
		title := normalizeText(ri.Title)
		if title == "" || !textIsClean(title) {
			continue
		}
		out = append(out, Favlist{
			URLToken:    strings.TrimSpace(string(ri.URLToken)),
			URL:         safeRawURL(ri.URL),
			CleanURL:    cleanURL(ri.URL),
			Title:       title,
			Description: normalizeText(ri.Description),
			IsPublic:    ri.IsPublic,
		})
	}
	return out, nil
}

func parseCollections(data json.RawMessage) ([]CollectionItem, error) {
	var raw rawCollectionData
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, &ResponseError{Op: "user_collections", Status: 200, Reason: "invalid collections data", Err: err}
	}
	out := make([]CollectionItem, 0, len(raw.Items))
	for _, ri := range raw.Items {
		if ri == nil {
			continue
		}
		title := normalizeText(ri.Title)
		summary := normalizeText(ri.Summary)
		if (title != "" && !textIsClean(title)) || !textIsClean(summary) {
			continue
		}
		item := CollectionItem{
			ContentType:   strings.ToLower(strings.TrimSpace(ri.ContentType)),
			URL:           safeRawURL(ri.URL),
			CleanURL:      cleanURL(ri.URL),
			Title:         title,
			Summary:       strings.TrimSpace(ri.Summary),
			CleanSummary:  summary,
			LikeCount:     int(ri.LikeCount),
			CommentCount:  int(ri.CommentCount),
			FavoriteCount: int(ri.FavoriteCount),
			CreatedAt:     epochTime(int64(ri.CreatedAt)),
			FavTime:       epochTime(int64(ri.FavTime)),
		}
		if ri.Author != nil {
			item.Author = normalizeText(ri.Author.Name)
		}
		out = append(out, item)
	}
	return out, nil
}

// safeRawURL returns the URL only when it is a valid http(s) URL.
func safeRawURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if cleanURL(raw) == "" {
		return ""
	}
	return raw
}

// safeImageURL allows only https image URLs; anything else becomes "".
func safeImageURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return ""
	}
	return u.String()
}

// QuestionIDFromURL extracts the numeric question id from an official question
// URL. It returns "" when the URL is not a question URL.
func QuestionIDFromURL(raw string) string {
	if !isZhihuQuestionURL(raw) {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 2 {
		return ""
	}
	return parts[1]
}

// String renders a response for debugging without exposing credentials.
func (r *HotListResponse) String() string {
	if r == nil {
		return "hot_list{}"
	}
	return fmt.Sprintf("hot_list{total=%d items=%d}", r.Total, len(r.Items))
}

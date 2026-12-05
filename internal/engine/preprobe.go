package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html"
	"regexp"
	"sort"
	"strings"
	"time"

	"fanzhesou/internal/model"
	"fanzhesou/internal/preprobe"
	"fanzhesou/internal/zhihu"
)

const (
	// preprobeDeadline is the product-level budget for the whole Clarify
	// pre-probe (feedback lookup + one zhihu_search). It leaves headroom under
	// the 1.8s cap for scheduling/JSON overhead; Clarify never blocks longer
	// than this before falling back to feedback-only signals.
	preprobeDeadline = 1750 * time.Millisecond

	preprobeSearchCount  = 8
	preprobeFeedbackCap  = 5
	preprobeSignalLimit  = 1200
	preprobeItemsBudget  = 860
	preprobeFeedBudget   = 320
	preprobeCommentLimit = 3
)

// preprobeOutcome is the Clarify-side view of the shared pre-probe. Items are
// cached raw in Redis by internal/preprobe for Search to reuse without spending
// a second zhihu quota unit.
type preprobeOutcome struct {
	Topic    string
	Items    []zhihu.Item
	Feedback []model.Feedback
	Signals  string
	Degraded bool
	CacheHit bool
}

type preprobeFeedbackResult struct {
	feedback []model.Feedback
	err      error
}

type preprobeSearchResult struct {
	items []zhihu.Item
	ok    bool
	err   error
}

var (
	preprobeTagRE        = regexp.MustCompile(`<[^>]*>`)
	preprobeSpaceRE      = regexp.MustCompile(`[\s\x{00a0}]+`)
	preprobeASCIITitleRE = regexp.MustCompile(`[A-Za-z][A-Za-z0-9:+._-]{2,19}`)
)

var preprobeRegretWords = []string{
	"后悔", "劝退", "踩坑", "缺点", "翻车", "闲置", "吃灰", "维修", "维护",
	"耗材", "清理", "噪音", "占地方", "折价", "二手", "转卖", "贵", "超支",
	"麻烦", "时间成本", "售后", "故障", "退货", "不适合", "鸡肋", "坑",
}

var preprobeGPUWords = []string{
	"显卡", "gpu", "n卡", "a卡", "cuda", "rocm", "4090", "4080", "4070",
	"7900", "7800", "5070", "5080", "光追", "渲染", "显存",
}

var preprobePSUWords = []string{
	"电源", "psu", "机箱", "额定功率", "金牌电源", "850w", "1000w", "1200w",
	"供电", "风道",
}

var preprobeGameWords = []string{
	"gta", "游戏", "预购", "未发售", "跳票", "前作", "通关",
}

var preprobeClausePrefixes = []string{
	"我想问一下", "我想问问", "我想问", "想问一下", "想问", "请问一下", "请问",
	"求建议", "求问", "求助", "大家觉得", "帮我看看", "帮我", "想请教", "请教",
	"我想", "准备", "打算", "在考虑", "考虑", "最近", "纠结",
	"要不要", "该不该", "是否应该", "是否值得", "值不值得", "应不应该",
	"可不可以", "能不能", "是否会", "是否", "想", "为",
	"买", "选", "换", "去", "做", "搞", "弄",
}

var preprobeClauseSuffixes = []string{
	"还来得及", "来得及", "值得吗", "值不值", "合适吗", "怎么办", "怎么选",
	"如何选", "好不好", "怎么样", "如何", "吗", "呢", "啊", "吧", "呀", "么",
}

// clarifyPreprobe runs the bounded pre-probe. On a cache hit it avoids the
// zhihu call entirely and still refreshes the live feedback complaints so the
// prompt reflects same-topic feedback submitted since the cached search.
func (s *Service) clarifyPreprobe(ctx context.Context, decisionText string, plan QueryPlan) preprobeOutcome {
	topic := plan.CoreEntity
	if topic == "" {
		topic = preprobeCoreTopic(decisionText)
	}
	out := preprobeOutcome{Topic: topic}

	if items, ok := s.loadPreprobeItems(ctx, decisionText); ok {
		out.Items = items
		out.CacheHit = true
		feedbackCtx, cancel := context.WithTimeout(ctx, preprobeDeadline)
		feedback, err := s.preprobeFeedback(feedbackCtx, topic)
		cancel()
		if err == nil {
			out.Feedback = feedback
		} else {
			out.Degraded = true
		}
		out.Signals = buildRegretSignals(out.Items, out.Feedback)
		return out
	}

	probeCtx, cancel := context.WithTimeout(ctx, preprobeDeadline)
	defer cancel()

	feedbackCh := make(chan preprobeFeedbackResult, 1)
	go func() {
		feedback, err := s.preprobeFeedback(probeCtx, topic)
		feedbackCh <- preprobeFeedbackResult{feedback: feedback, err: err}
	}()

	var searchCh chan preprobeSearchResult
	if s.deps.Zhihu != nil && s.deps.Zhihu.HasSecret() {
		searchCh = make(chan preprobeSearchResult, 1)
		go func() {
			resp, err := s.deps.Zhihu.Search(probeCtx, plan.preprobeQuery(), preprobeSearchCount)
			result := preprobeSearchResult{ok: err == nil && resp != nil, err: err}
			if result.ok {
				result.items = resp.Items
			}
			searchCh <- result
		}()
	}

	var feedbackResult preprobeFeedbackResult
	var searchResult preprobeSearchResult
	feedbackPending, searchPending := true, searchCh != nil
	for feedbackPending || searchPending {
		select {
		case feedbackResult = <-feedbackCh:
			feedbackPending = false
		case searchResult = <-searchCh:
			searchPending = false
		case <-probeCtx.Done():
			// Drain anything that raced the deadline; buffered channels keep
			// the producer goroutines from leaking.
			select {
			case feedbackResult = <-feedbackCh:
			default:
			}
			select {
			case searchResult = <-searchCh:
			default:
			}
			feedbackPending, searchPending = false, false
		}
	}

	out.Feedback = feedbackResult.feedback
	out.Degraded = searchCh == nil
	if feedbackResult.err != nil {
		out.Degraded = true
	}
	if searchCh != nil {
		if !searchResult.ok || searchResult.err != nil {
			out.Degraded = true
		} else {
			out.Items = searchResult.items
			if out.Items == nil {
				out.Items = []zhihu.Item{}
			}
			// Save with the parent context: the probe context is intentionally
			// short-lived and may already be cancelled.
			if data, err := json.Marshal(out.Items); err == nil {
				_ = preprobe.Save(ctx, s.deps.Cache, decisionText, data)
			}
		}
	}
	out.Signals = buildRegretSignals(out.Items, out.Feedback)
	return out
}

func (s *Service) preprobeFeedback(ctx context.Context, topic string) ([]model.Feedback, error) {
	if s == nil || s.deps.Store == nil {
		return nil, nil
	}
	feedback, err := s.deps.Store.FeedbackForTopic(ctx, topic, preprobeFeedbackCap)
	if err != nil {
		return nil, err
	}
	if len(feedback) > preprobeFeedbackCap {
		feedback = feedback[:preprobeFeedbackCap]
	}
	return feedback, nil
}

// preprobeCoreTopic is a deliberately local, dependency-light noun extraction:
// it must keep working even if the Search/evidence funnel is rewritten.
func preprobeCoreTopic(text string) string {
	clean := strings.TrimSpace(urlInTextRE.ReplaceAllString(text, " "))
	if clean == "" {
		return "这个决定"
	}
	lower := strings.ToLower(clean)
	if canonical, ok := canonicalProductIn(clean); ok {
		return canonical
	}
	if containsAny(lower, preprobePSUWords) {
		return "电脑电源 机箱"
	}
	if containsAny(lower, preprobeGPUWords) {
		return "显卡"
	}
	if containsAny(lower, preprobeGameWords) {
		if title := preprobeASCIITitleRE.FindString(clean); title != "" {
			return title
		}
		return "游戏"
	}
	if topic := deriveTopic(clean); topic != "" && topic != "这个决定" {
		return truncateRunes(topic, 28)
	}
	if clause := preprobeFirstClause(clean); clause != "" {
		return clause
	}
	return "这个决定"
}

func preprobeFirstClause(text string) string {
	clauses := strings.FieldsFunc(text, func(r rune) bool {
		switch r {
		case '，', ',', '。', '！', '？', '!', '?', '；', ';', '\n':
			return true
		default:
			return false
		}
	})
	for _, clause := range clauses {
		clause = strings.TrimSpace(clause)
		clause = preprobeStripPrefixes(clause)
		clause = preprobeStripSuffixes(clause)
		clause = strings.Trim(clause, " \t\r\n，。；：、,.!?;:“”\"'《》()（）")
		if len([]rune(clause)) >= 2 {
			return truncateRunes(clause, 24)
		}
	}
	return ""
}

func preprobeStripPrefixes(s string) string {
	for pass := 0; pass < 4; pass++ {
		changed := false
		for _, prefix := range preprobeClausePrefixes {
			if !strings.HasPrefix(s, prefix) {
				continue
			}
			rest := strings.TrimSpace(strings.TrimPrefix(s, prefix))
			if len([]rune(rest)) >= 2 {
				s = rest
				changed = true
				break
			}
		}
		if !changed {
			break
		}
	}
	return s
}

func preprobeStripSuffixes(s string) string {
	for pass := 0; pass < 3; pass++ {
		changed := false
		for _, suffix := range preprobeClauseSuffixes {
			if !strings.HasSuffix(s, suffix) {
				continue
			}
			rest := strings.TrimSpace(strings.TrimSuffix(s, suffix))
			if len([]rune(rest)) >= 2 {
				s = rest
				changed = true
				break
			}
		}
		if !changed {
			break
		}
	}
	return s
}

func preprobeQuery(topic string) string {
	core := strings.TrimSpace(topic)
	if core == "" {
		core = "这个决定"
	}
	return clampText(core+" 后悔 劝退 踩坑", 100)
}

// buildRegretSignals extracts a compact, real-only evidence block for the
// Clarify prompt: top zhihu titles/snippets and at most three comments, plus
// same-topic feedback complaints. It never invents text.
func buildRegretSignals(items []zhihu.Item, feedback []model.Feedback) string {
	if len(items) == 0 && len(feedback) == 0 {
		return ""
	}
	sorted := append([]zhihu.Item(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].VoteUpCount != sorted[j].VoteUpCount {
			return sorted[i].VoteUpCount > sorted[j].VoteUpCount
		}
		return sorted[i].Title < sorted[j].Title
	})

	commentsUsed := 0
	var itemEntries []string
	for _, item := range sorted {
		title := preprobePlainText(item.Title)
		body := preprobePlainText(preprobeItemText(item))
		snippet := preprobeRegretSnippet(body)
		var comments []string
		if commentsUsed < preprobeCommentLimit {
			for _, comment := range preprobeRankComments(item.Comments) {
				comment = preprobePlainText(comment)
				if comment == "" {
					continue
				}
				comments = append(comments, clampText(comment, 64))
				commentsUsed++
				if commentsUsed == preprobeCommentLimit {
					break
				}
			}
		}
		parts := make([]string, 0, 3)
		if title != "" {
			parts = append(parts, "标题："+clampText(title, 80))
		}
		if snippet != "" {
			parts = append(parts, "正文："+snippet)
		}
		if len(comments) > 0 {
			parts = append(parts, "评论："+strings.Join(comments, " / "))
		}
		if len(parts) == 0 {
			continue
		}
		itemEntries = append(itemEntries, "- [知乎] "+strings.Join(parts, " | "))
	}

	var feedbackEntries []string
	for _, item := range feedback {
		text := preprobePlainText(item.ComplaintText)
		if text == "" {
			text = preprobePlainText(item.ExitCostDetail)
		}
		text = clampText(text, 110)
		if text == "" {
			continue
		}
		entry := "- [同主题反馈] " + text
		if note := clampText(preprobePlainText(item.ExitCostDetail), 60); note != "" && !strings.Contains(text, note) {
			entry += "（反悔代价：" + note + "）"
		}
		feedbackEntries = append(feedbackEntries, entry)
	}

	itemText := capSignalEntries(itemEntries, preprobeItemsBudget)
	feedbackText := capSignalEntries(feedbackEntries, preprobeFeedBudget)
	switch {
	case itemText == "":
		return truncateRunes(feedbackText, preprobeSignalLimit)
	case feedbackText == "":
		return truncateRunes(itemText, preprobeSignalLimit)
	default:
		return truncateRunes(itemText+"\n"+feedbackText, preprobeSignalLimit)
	}
}

func capSignalEntries(entries []string, budget int) string {
	var b strings.Builder
	used := 0
	for _, entry := range entries {
		if entry == "" {
			continue
		}
		add := len([]rune(entry))
		if used > 0 {
			add++
		}
		if used+add > budget {
			continue
		}
		if used > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(entry)
		used += add
	}
	return b.String()
}

func preprobeItemText(item zhihu.Item) string {
	if text := strings.TrimSpace(item.CleanContentText); text != "" {
		return text
	}
	return strings.TrimSpace(item.ContentText)
}

func preprobePlainText(s string) string {
	s = html.UnescapeString(s)
	s = preprobeTagRE.ReplaceAllString(s, " ")
	s = strings.ReplaceAll(s, "\u200b", "")
	s = strings.ReplaceAll(s, "\u200c", "")
	s = strings.ReplaceAll(s, "\u200d", "")
	s = strings.ReplaceAll(s, "\ufeff", "")
	s = preprobeSpaceRE.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func preprobeRegretSnippet(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	sentences := splitSentences(text)
	best := ""
	for _, sentence := range sentences {
		sentence = strings.TrimSpace(sentence)
		if len([]rune(sentence)) < 8 {
			continue
		}
		if containsAny(strings.ToLower(sentence), preprobeRegretWords) {
			best = sentence
			break
		}
	}
	if best == "" {
		for _, sentence := range sentences {
			sentence = strings.TrimSpace(sentence)
			if len([]rune(sentence)) >= 8 {
				best = sentence
				break
			}
		}
	}
	if best == "" {
		best = text
	}
	return clampText(best, 110)
}

func preprobeRankComments(comments []string) []string {
	if len(comments) == 0 {
		return nil
	}
	out := make([]string, 0, len(comments))
	for _, comment := range comments {
		if containsAny(strings.ToLower(comment), preprobeRegretWords) {
			out = append(out, comment)
		}
	}
	for _, comment := range comments {
		if containsAny(strings.ToLower(comment), preprobeRegretWords) {
			continue
		}
		out = append(out, comment)
	}
	return out
}

func preprobeSignature(signals string) string {
	sum := sha256.Sum256([]byte(strings.Join(strings.Fields(signals), " ")))
	return hex.EncodeToString(sum[:8])
}

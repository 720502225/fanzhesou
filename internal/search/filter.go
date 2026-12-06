// Package search owns the v0.3 evidence funnel shared by Search and Clarify:
// the review/ad classifier, the numbered sentence arrays ([S1]..[Sn] /
// [C1]..[Ck]), the exact quote-by-id extractor, comment rescue and the final
// top-3 selection.
//
// The package is deliberately model-independent: it never calls an LLM, never
// touches the network and never rewrites a source sentence. Everything here is
// deterministic so an AI selection can be validated against the original text.
package search

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"fanzhesou/internal/verify"
)

// SplitSentence is one exact, numbered source sentence. Text is always the
// original substring (only outer whitespace is trimmed), never a paraphrase.
type SplitSentence struct {
	ID   string // S1..Sn for answer bodies, C1..Ck for comment samples
	Text string
}

// Candidate is one evidence source that can become a card. A review/ad Zhihu
// item never contributes its body; only its rescued comment samples are used and
// SourceKind is then zhihu_comment.
type Candidate struct {
	Key          string // stable AI-facing id: k1..kn
	Option       string // compare option label, empty for buy_or_not
	ContentID    string
	Title        string
	URL          string
	SourceKind   string // zhihu_argument | zhihu_comment | global
	ContentType  string // raw source content type: answer | article | question ... (observation only)
	Body         string // answer body; empty for rescued-comment candidates
	Comments     []string
	Votes        int
	Year         int
	Author       string
	Published    time.Time
	IsReviewOrAd bool
	Sentences    []SplitSentence
	FromZhihu    bool

	// Quote/QuoteID are filled after the AI selection (or by the deterministic
	// fallback) and hold the exact original sentence that becomes the card quote.
	Quote   string
	QuoteID string
}

// SourceItem is the normalized input to BuildCandidates. It exists so the
// engine can feed Zhihu search items (and any other retrieval source) without
// this package importing a network client.
type SourceItem struct {
	ContentID   string
	Option      string
	Title       string
	URL         string
	Body        string
	Comments    []string
	Votes       int
	Year        int
	Author      string
	Published   time.Time
	IsGlobal    bool
	ContentType string // raw source content type copied onto Candidate (observation only)
}

const (
	// maxSentenceRunes is the upper bound of one card: a complete source
	// sentence up to this length is always kept whole. Only a continuous
	// segment longer than this (necessarily without sentence-final punctuation)
	// falls back to clause-level windows; see windowsFor.
	maxSentenceRunes = 500
	// minSentenceRunes is the smallest fragment a >maxSentenceRunes fallback
	// window may produce, so a dangling tail is never emitted as its own card.
	minSentenceRunes = 20
	// maxRescuedComments is the contract cap: at most 3 CommentInfoList samples.
	maxRescuedComments = 3
	// maxRescuedCommentSentences bounds the comment sentence array so a single
	// long comment cannot flood the AI selection prompt.
	maxRescuedCommentSentences = 6
	// BuildCandidates keeps the prompt bounded: 9 Zhihu candidates plus 3 global
	// fallback candidates.
	maxZhihuCandidates  = 9
	maxGlobalCandidates = 3
)

// reviewWords are commercial-review / buying-guide markers. A title hit alone is
// enough; a body needs two hits so a genuine regret post that mentions "导购" or
// "测评" once while complaining is not discarded.
var reviewWords = []string{
	"横评", "实测对比", "评测", "测评", "推荐榜", "排行榜", "榜单",
	"选购指南", "选购攻略", "选购清单", "保姆级", "闭眼入", "清单推荐",
	"好物推荐", "品牌推荐", "种草", "导购", "参数对比", "多型号", "参数表",
	"top5", "top 5", "top10", "top 10",
	"优惠券", "国补", "领券", "618", "双11", "双十一", "购物节", "红黑榜",
}

// reviewTitlePhrases are conservative guide/report markers that are decisive in
// a title but too ambiguous in a body ("深度体验后我后悔了" is a genuine regret
// post, "深度体验报告" is a commercial roundup). They catch the Zhihu shopping
// guides that otherwise leak in as evidence: "2026年10月显卡选购推荐",
// "26年3月,什么显卡值得买?(含天梯图)", "…深度体验报告|…为什么首选滚筒洗地?".
var reviewTitlePhrases = []string{
	"选购推荐", "显卡选购", "装机推荐", "天梯图",
	"深度体验报告", "体验报告", "首选",
	// Personal-sounding roundups still sell products: "…买什么好?十年铲屎经验
	// 自用推荐…" is a multi-product buying guide, not a regret post.
	"自用推荐", "买什么好", "必入推荐", "什么值得买",
	// "…照着功能适配选不踩坑(附…实测推荐)" is a roundup even though it uses
	// a friendly, first-person voice.
	"实测推荐",
}

// reviewBodyWords are too common in a title ("后悔清单") to reject on their own,
// but three together in the body are a buying-guide signature. The QA contract
// counts the same vocabulary, so backend and gate agree.
var reviewBodyWords = []string{"选购", "指南", "清单"}

// reviewTitlePairs catch "...什么…值得买" / "...哪款…值得买" buying-guide
// questions without excluding a neutral "这件东西值得买吗" personal thread.
var reviewTitlePairs = [][2]string{
	{"值得买", "什么"},
	{"值得买", "哪款"},
	{"值得买", "哪个"},
	{"值得买", "怎么选"},
	{"值得买", "推荐"},
}

// adPhrases are unambiguous commercial disclosures. Any single occurrence makes
// the item an ad, regardless of how many review words it also carries.
var adPhrases = []string{
	"本文为广告", "广告推广", "商务合作请联系", "点击购买", "购买链接",
	"领券下单", "优惠码", "赞助内容", "带货佣金", "下单立减", "限时优惠",
	"官方旗舰店", "品牌方提供",
}

// IsReviewOrAd applies the hard review/ad classifier. Review/ad items must not
// contribute their answer body as regret evidence; Search may still rescue their
// comment samples via RescueComments.
func IsReviewOrAd(title, body string) bool {
	return reviewOrAdReason(title, body) != ""
}

// ReviewOrAdReason is the observation-only variant of IsReviewOrAd: it returns the
// exact marker that classified the item, or "" when the item is not a review/ad.
// The keep/drop decision is identical to IsReviewOrAd; callers use the reason only
// for diagnostics and never gate on its wording.
func ReviewOrAdReason(title, body string) string {
	return reviewOrAdReason(title, body)
}

// reviewOrAdReason implements the classifier and names the deciding marker so a
// trace can explain why a source was excluded instead of just counting it.
func reviewOrAdReason(title, body string) string {
	title = strings.ToLower(strings.TrimSpace(title))
	body = strings.ToLower(strings.TrimSpace(body))
	if title == "" && body == "" {
		return ""
	}
	haystack := title + "\n" + body
	for _, phrase := range adPhrases {
		if strings.Contains(haystack, phrase) {
			return "ad phrase: " + phrase
		}
	}
	titleHits, bodyHits := 0, 0
	titleReason := ""
	bodyWords := make([]string, 0, 2)
	for _, word := range reviewWords {
		if strings.Contains(title, word) {
			titleHits++
			if titleReason == "" {
				titleReason = "title hit: " + word
			}
			continue // one title hit is already decisive; keep the body count honest
		}
		if strings.Contains(body, word) {
			bodyHits++
			bodyWords = append(bodyWords, word)
		}
	}
	for _, word := range reviewBodyWords {
		if strings.Contains(body, word) {
			bodyHits++
			bodyWords = append(bodyWords, word)
		}
	}
	if phrase := reviewTitlePhraseHit(title); phrase != "" {
		titleHits++
		if titleReason == "" {
			titleReason = "title phrase hit: " + phrase
		}
	}
	if titleHits >= 1 {
		return titleReason
	}
	if bodyHits >= 2 {
		return fmt.Sprintf("body hits: %d (%s)", bodyHits, strings.Join(bodyWords, ", "))
	}
	return ""
}

// reviewTitleHit applies the conservative title-only guide markers.
func reviewTitleHit(title string) bool {
	return reviewTitlePhraseHit(title) != ""
}

// reviewTitlePhraseHit returns the first decisive title-only guide marker, or "".
func reviewTitlePhraseHit(title string) string {
	for _, phrase := range reviewTitlePhrases {
		if strings.Contains(title, phrase) {
			return phrase
		}
	}
	for _, pair := range reviewTitlePairs {
		if strings.Contains(title, pair[0]) && strings.Contains(title, pair[1]) {
			return pair[0] + "…" + pair[1]
		}
	}
	return ""
}

var (
	// rawSentenceRE splits strictly on sentence-final punctuation and newlines,
	// keeping the punctuation at the end of each sentence. Commas and semicolons
	// are clause pauses, not sentence boundaries: a complete original sentence is
	// never cut in half here. This is the one splitter shared by article bodies
	// (SplitNumbered) and rescued comments (RescueComments).
	rawSentenceRE = regexp.MustCompile(`[^。！？!?\n]+[。！？!?]*`)
	// naturalPausePunct are the clause-level pauses used only by the
	// >maxSentenceRunes fallback in windowsFor.
	naturalPausePunct = "；;，,、"
)

// SplitStats counts the source fragments a splitter discarded before numbering.
// It is observation-only: no split/keep decision depends on it, and a nil stats
// pointer disables the accounting entirely.
type SplitStats struct {
	// LowValue counts fragments dropped by IsLowValueSentence (slogans, greetings,
	// parameter dumps and short lines without a concrete loss).
	LowValue int
}

// SplitNumbered breaks a source text into numbered sentences [prefix]1..n.
// Sentences are cut only on sentence-final punctuation (。！？!?) or newlines, so
// a complete source sentence is kept whole even when it contains many commas or
// semicolons; only a >maxSentenceRunes segment without a sentence ender is
// split by windowsFor. Low-value lines (short slogans, greetings, parameter-only
// spec dumps) are dropped before numbering, so an AI sees a contiguous, exact
// array.
func SplitNumbered(text, prefix string) []SplitSentence {
	return splitNumberedFrom(text, prefix, 1, nil)
}

// SplitNumberedWithStats is SplitNumbered plus the discarded-fragment counters.
// The returned sentences are identical to SplitNumbered's.
func SplitNumberedWithStats(text, prefix string, stats *SplitStats) []SplitSentence {
	return splitNumberedFrom(text, prefix, 1, stats)
}

func splitNumberedFrom(text, prefix string, start int, stats *SplitStats) []SplitSentence {
	text = cleanSourceText(text)
	if text == "" {
		return nil
	}
	parts := rawSentenceRE.FindAllString(text, -1)
	out := make([]SplitSentence, 0, len(parts))
	seen := map[string]bool{}
	for _, part := range parts {
		part = trimSentence(part)
		if part == "" {
			continue
		}
		for _, sentence := range windowsFor(part) {
			sentence = trimSentence(sentence)
			if sentence == "" {
				continue
			}
			if IsLowValueSentence(sentence) {
				if stats != nil {
					stats.LowValue++
				}
				continue
			}
			if seen[sentence] {
				continue
			}
			seen[sentence] = true
			out = append(out, SplitSentence{ID: prefix + itoa(start+len(out)), Text: sentence})
		}
	}
	return out
}

// windowsFor is a fallback for one raw segment that has no sentence-final
// punctuation. A segment of at most maxSentenceRunes runes is returned unchanged
// so an ordinary full sentence is never cut. A longer segment is split at the
// last semicolon or natural pause (；;，,、) at or before maxSentenceRunes, or
// hard-cut at maxSentenceRunes when there is none. The tail is always kept, and
// a tail shorter than minSentenceRunes is merged backwards so no empty or short
// fragment becomes a card of its own.
func windowsFor(segment string) []string {
	runes := []rune(segment)
	if len(runes) <= maxSentenceRunes {
		return []string{segment}
	}
	var out []string
	for len(runes) > maxSentenceRunes {
		cut := maxSentenceRunes
		for index := maxSentenceRunes; index >= minSentenceRunes; index-- {
			if strings.ContainsRune(naturalPausePunct, runes[index-1]) {
				cut = index
				break
			}
		}
		if remaining := len(runes) - cut; remaining < minSentenceRunes {
			// Do not emit a dangling tail such as "。" on its own: move the cut
			// backwards so the tail is a usable fragment instead.
			cut = len(runes) - minSentenceRunes
		}
		out = append(out, string(runes[:cut]))
		runes = runes[cut:]
	}
	if len(runes) > 0 {
		out = append(out, string(runes))
	}
	return out
}

func trimSentence(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimLeft(s, "　 \t，,、；;：:")
	return strings.TrimSpace(s)
}

// RescueComments converts up to three CommentInfoList samples into numbered
// [C1]..[Ck] sentences using the same splitter and window fallback as article
// bodies, so a rescued comment keeps its complete original sentences. Comments
// without a concrete loss/cause are dropped, and the total is capped so a single
// thread cannot dominate the prompt. A review/ad article whose comments produce
// no usable sentence yields nil (no card).
func RescueComments(comments []string) []SplitSentence {
	return rescueCommentsObserved(comments, nil)
}

// RescueCommentsWithStats is RescueComments plus the discarded-fragment counters.
// The rescued sentences are identical to RescueComments'.
func RescueCommentsWithStats(comments []string, stats *SplitStats) []SplitSentence {
	return rescueCommentsObserved(comments, stats)
}

func rescueCommentsObserved(comments []string, stats *SplitStats) []SplitSentence {
	if len(comments) == 0 {
		return nil
	}
	var out []SplitSentence
	seen := map[string]bool{}
	rescuedComments := 0
	for _, raw := range comments {
		if rescuedComments >= maxRescuedComments || len(out) >= maxRescuedCommentSentences {
			break
		}
		text := cleanSourceText(raw)
		if text == "" {
			continue
		}
		contributed := false
		for _, part := range rawSentenceRE.FindAllString(text, -1) {
			part = trimSentence(part)
			if part == "" {
				continue
			}
			for _, sentence := range windowsFor(part) {
				sentence = trimSentence(sentence)
				if sentence == "" {
					continue
				}
				if IsLowValueSentence(sentence) {
					if stats != nil {
						stats.LowValue++
					}
					continue
				}
				if seen[sentence] {
					continue
				}
				seen[sentence] = true
				contributed = true
				out = append(out, SplitSentence{ID: "C" + itoa(len(out)+1), Text: sentence})
				if len(out) >= maxRescuedCommentSentences {
					return out
				}
			}
		}
		if contributed {
			rescuedComments++
		}
	}
	return out
}

var sloganPhrases = []string{
	"后悔死了", "千万别买", "太坑了", "谁买谁后悔", "垃圾", "避雷", "血亏",
	"气死", "无语", "智商税", "冤种", "别交智商税", "买了就后悔", "劝退所有人",
}

var greetingPrefixes = []string{
	"谢邀", "泻药", "先说结论", "利益相关", "匿了", "不请自来", "人在美国",
	"刚下飞机", "以上", "码字不易", "更新一下", "利益无关",
}

// IsLowValueSentence rejects pure emotional slogans, greetings, and
// parameter-only spec lines that contain no loss or cause. A short line is kept
// only when it names a concrete cost (>=8 runes).
func IsLowValueSentence(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return true
	}
	runes := []rune(s)
	length := len(runes)
	trimmed := strings.TrimRight(s, "。！？!?；; ")
	for _, greeting := range greetingPrefixes {
		if strings.HasPrefix(trimmed, greeting) {
			return true
		}
	}
	if isParameterOnly(s) {
		return true
	}
	emotional := false
	for _, slogan := range sloganPhrases {
		if strings.Contains(s, slogan) {
			emotional = true
			break
		}
	}
	if length < 12 {
		return !hasConcreteLoss(s) || length < 8
	}
	if emotional && !hasConcreteLoss(s) {
		return true
	}
	return false
}

func hasConcreteLoss(s string) bool {
	for _, word := range []string{
		"因为", "结果", "后来", "最后", "退", "修", "坏", "故障", "贵", "花了",
		"损失", "浪费", "麻烦", "时间", "耗材", "噪音", "吵", "兼容", "售后",
		"闲置", "吃灰", "换", "卡", "掉", "延", "重", "脏", "堵", "折价", "二手",
		"转卖", "超支", "预算", "鸡肋", "不实用", "清理", "维护", "搬家", "占地方",
	} {
		if strings.Contains(s, word) {
			return true
		}
	}
	return false
}

// isParameterOnly detects spec-sheet lines such as "吸力8000Pa，续航180分钟" or
// "尺寸350×350×100mm，重量4.5kg" that name numbers but no loss or cause.
func isParameterOnly(s string) bool {
	runes := []rune(s)
	han, digits, latin := 0, 0, 0
	for _, r := range runes {
		switch {
		case unicode.Is(unicode.Han, r):
			han++
		case r >= '0' && r <= '9':
			digits++
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			latin++
		}
	}
	if digits == 0 {
		return false
	}
	lower := strings.ToLower(s)
	spec := false
	for _, word := range []string{
		"吸力", "pa", "续航", "分钟", "mah", "尺寸", "重量", "kg", "功率",
		"w", "容量", "升", "l", "分辨率", "刷新率", "hz", "英寸", "参数",
		"电压", "电池", "型号", "mm", "cm", "db", "分贝", "转速", "档位",
	} {
		if strings.Contains(lower, word) {
			spec = true
			break
		}
	}
	if spec && han*2 <= len(runes) {
		return true
	}
	// "8000Pa 180分钟 350×350" style dumps: almost no prose at all.
	if han <= 4 && digits >= 4 {
		return true
	}
	return false
}

// PainScore ranks how concrete and loss-bearing one sentence is. It is used for
// the exact-id fallback and for deterministic global fallback ordering.
func PainScore(s string) int {
	s = strings.TrimSpace(s)
	if s == "" || IsLowValueSentence(s) {
		return 0
	}
	score := 0
	for _, word := range []string{
		"后悔", "踩坑", "劝退", "翻车", "闲置", "吃灰", "浪费", "退", "维修",
		"维护", "坏", "故障", "贵", "超支", "花了", "损失", "麻烦", "耗材",
		"噪音", "吵", "脏", "清理", "堵", "卡", "占地方", "折价", "二手",
		"转卖", "鸡肋", "不实用", "时间", "兼容", "售后", "搬家",
	} {
		if strings.Contains(s, word) {
			score++
		}
	}
	if score > 5 {
		score = 5
	}
	if hasASCIIDigit(s) {
		score += 2
	}
	for _, cause := range []string{"因为", "结果", "后来", "最后", "才发现", "一开始"} {
		if strings.Contains(s, cause) {
			score++
			break
		}
	}
	if len([]rune(s)) >= 20 {
		score++
	}
	return score
}

func hasASCIIDigit(s string) bool {
	for _, r := range s {
		if r >= '0' && r <= '9' {
			return true
		}
	}
	return false
}

// PickByID extracts one exact sentence by its numbered ID. When the ID is empty
// or unknown, it falls back to the highest-PainScore sentence (never a rewrite).
func PickByID(sentences []SplitSentence, id string) (SplitSentence, bool) {
	id = strings.TrimSpace(id)
	if id != "" {
		for _, sentence := range sentences {
			if strings.EqualFold(sentence.ID, id) {
				return sentence, true
			}
		}
	}
	best := SplitSentence{}
	bestScore := -1
	for _, sentence := range sentences {
		if strings.TrimSpace(sentence.Text) == "" || IsLowValueSentence(sentence.Text) {
			continue
		}
		score := PainScore(sentence.Text)
		if score > bestScore {
			best, bestScore = sentence, score
		}
	}
	if best.Text == "" {
		return SplitSentence{}, false
	}
	return best, true
}

// TopThree orders selected candidates and returns at most three cards: Zhihu
// arguments/comments first, ordered by VoteUpCount, then global user complaints
// by quality (PainScore of the picked quote, then votes). URLs are de-duplicated;
// a candidate without a selected quote is never returned.
func TopThree(candidates []Candidate) []Candidate {
	eligible := make([]Candidate, 0, len(candidates))
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate.URL) == "" || strings.TrimSpace(candidate.Quote) == "" {
			continue
		}
		eligible = append(eligible, candidate)
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		left, right := eligible[i], eligible[j]
		if left.FromZhihu != right.FromZhihu {
			return left.FromZhihu
		}
		if left.FromZhihu {
			if left.Votes != right.Votes {
				return left.Votes > right.Votes
			}
			if leftScore, rightScore := PainScore(left.Quote), PainScore(right.Quote); leftScore != rightScore {
				return leftScore > rightScore
			}
			if left.Year != right.Year {
				return left.Year > right.Year
			}
			return left.ContentID < right.ContentID
		}
		if leftScore, rightScore := PainScore(left.Quote), PainScore(right.Quote); leftScore != rightScore {
			return leftScore > rightScore
		}
		if left.Votes != right.Votes {
			return left.Votes > right.Votes
		}
		if left.Year != right.Year {
			return left.Year > right.Year
		}
		return left.ContentID < right.ContentID
	})
	seen := map[string]bool{}
	out := make([]Candidate, 0, 3)
	for _, candidate := range eligible {
		key := verify.NormalizeURL(candidate.URL)
		if key == "" {
			key = strings.TrimSpace(candidate.URL)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, candidate)
		if len(out) == 3 {
			break
		}
	}
	return out
}

// cleanSourceText removes the few markup fragments the Zhihu client can leave in
// summaries and comments, then normalizes whitespace.
func cleanSourceText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	for _, marker := range []string{"<br>", "<br/>", "<br />", "</p>", "<p>", "</em>", "<em>"} {
		s = strings.ReplaceAll(s, marker, " ")
	}
	s = strings.Map(func(r rune) rune {
		switch r {
		case '\u200b', '\u200c', '\u200d', '\ufeff', '\u00a0':
			return ' '
		}
		return r
	}, s)
	// Preserve paragraph/newline boundaries: the v0.5 splitter treats a newline
	// as a sentence boundary. Collapsing every newline into a space before the
	// regex would merge two independent lines into one card.
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.Join(strings.Fields(line), " ")
		if line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

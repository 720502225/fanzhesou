// Package verify contains the deterministic, model-independent checks that guard
// every piece of generated copy in fanzhesou.
//
// The anti-slop rules are intentionally conservative about normal technical
// Chinese: "稳定性", "稳态", "稳定器", "平稳" and "确认了" must all pass. The
// blocked phrases are either empty discourse markers, debate-class labels or the
// intimate role-play register that the product explicitly forbids.
package verify

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// phraseRule is one literal slop phrase plus the context that makes it
// legitimate. notBefore/notAfter hold runes that, when adjacent, mean this is an
// ordinary word rather than the blocked phrase (for example 认了 inside 确认了).
type phraseRule struct {
	phrase    string
	repl      string
	notBefore string
	notAfter  string
	keep      bool // keep the phrase in SanitizeText (no replacement)
}

var typeAExact = []string{
	"诚然",
	"综上所述",
	"不可否认",
	"概念偷换",
	"诉诸权威",
	"举证责任",
	"我们先把事实对齐",
	"可以具体说说依据吗",
	"可以展开说说吗",
	// A small set of high-frequency filler that is just as empty in short
	// product copy. Kept deliberately short to avoid rejecting real prose.
	"总的来说",
	"总而言之",
	"众所周知",
	"毋庸置疑",
	"数据显示",
	"据统计",
	"调查显示",
	"研究显示",
	"业内公认",
	"权威认证",
	"因人而异",
	"视情况而定",
	"没有标准答案",
	"取决于具体情况",
	"需要综合考虑",
	"双刃剑",
	"建议咨询专业人士",
	"理性看待",
	"保持理性",
	"辩证地看",
	"从某种程度上说",
	"在一定程度上",
	"值得注意的是",
	"普遍认为",
	// AI-therapist register added by the v0.3 future-self rewrite. These are
	// exact phrases only: ordinary technical prose such as "稳定性" and even a
	// plain "权衡" must keep passing.
	"你真正在意的是",
	"先别纠结",
	"把预算上限",
	"写下来",
	"我不替你做决定",
	"我不替你下结论",
	"不妨先",
	"理性权衡",
	"给自己留出",
	"止损时间写下来",
}

// therapistReplacements gives SanitizeText a neutral, non-consultant rewrite for
// the v0.3 therapist phrases before the exact-phrase sweep removes leftovers.
// Order matters: longer phrases run first.
var therapistReplacements = []struct {
	phrase string
	repl   string
}{
	{"把预算上限和止损时间写下来", "先确认预算和止损线"},
	{"止损时间写下来", "止损时间"},
	{"把预算上限", "预算上限"},
	{"写下来", "确认清楚"},
	{"你真正在意的是", "你在意的是"},
	{"先别纠结", "先看清"},
	{"我不替你做决定", "决定由你来下"},
	{"我不替你下结论", "结论由你判断"},
	{"不妨先", "可以先"},
	{"理性权衡", "按成本判断"},
	{"给自己留出", "留出"},
}

var typeARegex = []struct {
	re   *regexp.Regexp
	repl string
}{
	// "你说的有道理，但是..." is the canonical fake-concession opener.
	{regexp.MustCompile(`你说的?有道理[，,\s]*(?:但是|但|不过|可是|然而)`), "但"},
	{regexp.MustCompile(`你说得有道理[，,\s]*(?:但是|但|不过|可是|然而)`), "但"},
	{regexp.MustCompile(`你说得对[，,\s]*(?:但是|但|不过|可是|然而)`), "但"},
	{regexp.MustCompile(`(?:我们)?先把事实(?:对齐|理清|捋清|摆出来)`), ""},
	// "can you expand / can you give evidence" fake-empathy asks.
	{regexp.MustCompile(`(?:可以|能|能否|可不可以)?\s*(?:具体|详细)?\s*(?:说说|说一下|讲讲|谈谈)(?:你的|您的)?(?:依据|理由|证据)(?:吗|呢|么)?`), ""},
	{regexp.MustCompile(`(?:可以|能|能否|可不可以)?\s*(?:展开|具体|详细)\s*(?:说说|讲讲|谈谈|聊聊)(?:吗|呢|么)?`), ""},
	// Unsupported generalisations about a group of people.
	{regexp.MustCompile(`(?:大多数|绝大部分|多数)人(?:都)?(?:认为|觉得|选择|后悔|建议)`), ""},
}

var typeBPhrases = []phraseRule{
	// Role-play register: intimate, knowing, or physically descriptive.
	{phrase: "这句话稳", repl: "这句话稳定", notAfter: "定态健妥"},
	{phrase: "这话稳", repl: "这话稳定", notAfter: "定态健妥"},
	{phrase: "很稳", repl: "稳定", notAfter: "定态健妥步"},
	{phrase: "挺稳", repl: "稳定", notAfter: "定态健妥"},
	{phrase: "真稳", repl: "稳定", notAfter: "定态健妥"},
	{phrase: "太稳", repl: "稳定", notAfter: "定态健妥"},
	{phrase: "贼稳", repl: "稳定"},
	{phrase: "好稳", repl: "稳定"},
	{phrase: "很平", repl: "平稳", notAfter: "静稳坦常庸价淡凡"},
	{phrase: "稳了", repl: "稳定了"},
	{phrase: "稳得很", repl: "很稳定"},
	{phrase: "稳稳", repl: "稳定"},
	{phrase: "比之前的都重", repl: "程度更深", notAfter: "了"},
	{phrase: "比之前都重", repl: "程度更深", notAfter: "了"},
	{phrase: "比刚才重", repl: "程度更深", notAfter: "了"},
	{phrase: "比刚才轻", repl: "程度更轻", notAfter: "了"},
	{phrase: "比刚才沉", repl: "程度更深", notAfter: "了"},
	{phrase: "比刚才平稳", repl: "程度更深"},
	{phrase: "比刚才稳", repl: "程度更深"},
	{phrase: "我记下了", repl: ""},
	{phrase: "收下了", repl: ""},
	{phrase: "不催", repl: "", notAfter: "促"},
	{phrase: "掂量", repl: "权衡"},
	{phrase: "不拦", repl: "不阻止", notAfter: "截阻挡"},
	{phrase: "睡吧", repl: "先休息"},
	{phrase: "认了", repl: "接受", notBefore: "确承否默公追", notAfter: "吗么呢解真"},
	{phrase: "我跟你说", repl: ""},
	{phrase: "我跟您说", repl: ""},
	{phrase: "接得漂亮", repl: "回应得具体"},
}

var typeBRegex = []struct {
	re   *regexp.Regexp
	repl string
}{
	// Sentence-initial "行，..." / "行吧" is a register marker, not content.
	{regexp.MustCompile(`(^|[。！？!?；;\n])\s*行[，,]\s*`), "$1"},
	{regexp.MustCompile(`(^|[。！？!?；;\n])\s*行吧(?:[，,]\s*)?`), "$1"},
	// 声音没抖 / 声音没颤: physical telepathy.
	{regexp.MustCompile(`声音(?:也|都|还)?没(?:有)?(?:抖|颤)`), "语气平稳"},
	// 什么心思都写着: mind-reading.
	{regexp.MustCompile(`什么(?:心思|想法|算盘|情绪|底牌)都写(?:着|在|满|出来)`), "想法很明显"},
}

// technicalDefineNouns keeps "请先定义变量/接口" usable in engineering prose.
var technicalDefineNouns = []string{
	"变量", "接口", "函数", "类型", "常量", "协议", "参数", "字段",
	"结构体", "枚举", "泛型", "宏", "表", "索引", "状态机", "回调",
}

// AISlopMatch returns the first blocked phrase/rule found in s, or "" when the
// text is clean. It is diagnostic only: ContainsAISlop remains authoritative and
// callers must not treat the human-readable label as a parser.
func AISlopMatch(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	for _, phrase := range typeAExact {
		if phrase == "我们先把事实对齐" {
			if typeARegex[3].re.MatchString(s) {
				return phrase
			}
			continue
		}
		if strings.Contains(s, phrase) {
			return phrase
		}
	}
	if containsPleaseDefineSlop(s) {
		return "请先定义"
	}
	for _, rule := range typeARegex {
		if rule.re.MatchString(s) {
			return "regex:" + rule.re.String()
		}
	}
	for _, rule := range typeBPhrases {
		if phrasePresent(s, rule.phrase, rule.notBefore, rule.notAfter) {
			return rule.phrase
		}
	}
	for _, rule := range typeBRegex {
		if rule.re.MatchString(s) {
			return "regex:" + rule.re.String()
		}
	}
	if containsStandaloneStable(s) {
		return "稳"
	}
	return ""
}

// ContainsAISlop reports whether s contains one of the blocked phrases.
func ContainsAISlop(s string) bool {
	if strings.TrimSpace(s) == "" {
		return false
	}
	for _, phrase := range typeAExact {
		if phrase == "我们先把事实对齐" {
			if typeARegex[3].re.MatchString(s) {
				return true
			}
			continue
		}
		if strings.Contains(s, phrase) {
			return true
		}
	}
	if containsPleaseDefineSlop(s) {
		return true
	}
	for _, rule := range typeARegex {
		if rule.re.MatchString(s) {
			return true
		}
	}
	for _, rule := range typeBPhrases {
		if phrasePresent(s, rule.phrase, rule.notBefore, rule.notAfter) {
			return true
		}
	}
	for _, rule := range typeBRegex {
		if rule.re.MatchString(s) {
			return true
		}
	}
	return containsStandaloneStable(s)
}

// SanitizeText removes the blocked phrases deterministically. It never calls an
// LLM and never returns text that still contains a blocked phrase; when nothing
// safe remains it returns the empty string. Ordinary text is returned unchanged
// apart from trimming and whitespace/punctuation cleanup.
func SanitizeText(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	out := s
	// Fake-concession openers read better as a short "但" than as a hole.
	out = typeARegex[0].re.ReplaceAllString(out, "但")
	out = typeARegex[1].re.ReplaceAllString(out, "但")
	out = typeARegex[2].re.ReplaceAllString(out, "但")
	for i := 3; i < len(typeARegex); i++ {
		out = typeARegex[i].re.ReplaceAllString(out, "")
	}
	for _, rule := range therapistReplacements {
		out = strings.ReplaceAll(out, rule.phrase, rule.repl)
	}
	for _, phrase := range typeAExact {
		out = strings.ReplaceAll(out, phrase, "")
	}
	out = replacePleaseDefineSlop(out)
	for _, rule := range typeBPhrases {
		out = replacePhraseContext(out, rule.phrase, rule.repl, rule.notBefore, rule.notAfter)
	}
	for _, rule := range typeBRegex {
		out = rule.re.ReplaceAllString(out, rule.repl)
	}
	out = replaceStandaloneStable(out)
	out = cleanText(out)
	if out == "" || out == "但" || out == "但是" {
		return ""
	}
	if ContainsAISlop(out) {
		return ""
	}
	return out
}

// PromptBlacklist returns the compact blacklist embedded in every generation
// prompt. The Go verifier remains authoritative.
func PromptBlacklist() string {
	return "禁止使用：诚然、综上所述、不可否认、概念偷换、诉诸权威、举证责任、请先定义、你说的有道理但是、我们先把事实对齐、可以具体说说依据吗、可以展开说说吗；" +
		"也不要用“这句话稳/这话稳/很稳/比之前的都重/比刚才重/我记下了/收下了/行，……/什么心思都写着/这句接得漂亮/认了/掂量/不拦/睡吧/声音没抖/很平/我跟你说”；" +
		"不要用心理治疗师口吻：“你真正在意的是/先别纠结/把预算上限/写下来/我不替你做决定/我不替你下结论/不妨先/理性权衡/给自己留出/止损时间写下来”。"
}

// phrasePresent reports whether phrase occurs without being part of an ordinary
// adjacent word.
func phrasePresent(s, phrase, notBefore, notAfter string) bool {
	if phrase == "" {
		return false
	}
	for offset := 0; offset <= len(s)-len(phrase); {
		idx := strings.Index(s[offset:], phrase)
		if idx < 0 {
			return false
		}
		start := offset + idx
		end := start + len(phrase)
		if phraseAllowed(s, start, end, notBefore, notAfter) {
			return true
		}
		offset = end
	}
	return false
}

func replacePhraseContext(s, phrase, repl, notBefore, notAfter string) string {
	if phrase == "" {
		return s
	}
	var b strings.Builder
	offset := 0
	for offset <= len(s)-len(phrase) {
		idx := strings.Index(s[offset:], phrase)
		if idx < 0 {
			break
		}
		start := offset + idx
		end := start + len(phrase)
		b.WriteString(s[offset:start])
		if phraseAllowed(s, start, end, notBefore, notAfter) {
			b.WriteString(repl)
		} else {
			b.WriteString(phrase)
		}
		offset = end
	}
	b.WriteString(s[offset:])
	return b.String()
}

func phraseAllowed(s string, start, end int, notBefore, notAfter string) bool {
	if notBefore != "" && start > 0 {
		r, size := utf8.DecodeLastRuneInString(s[:start])
		if size > 0 && strings.ContainsRune(notBefore, r) {
			return false
		}
	}
	if notAfter != "" && end < len(s) {
		r, _ := utf8.DecodeRuneInString(s[end:])
		if strings.ContainsRune(notAfter, r) {
			return false
		}
	}
	return true
}

// containsPleaseDefineSlop blocks the fake-clarification opener "请先定义" but
// leaves "请先定义变量/接口" alone.
func containsPleaseDefineSlop(s string) bool {
	const phrase = "请先定义"
	for offset := 0; offset <= len(s)-len(phrase); {
		idx := strings.Index(s[offset:], phrase)
		if idx < 0 {
			return false
		}
		end := offset + idx + len(phrase)
		rest := strings.TrimLeft(s[end:], " \t\r\n，,：:")
		technical := false
		for _, noun := range technicalDefineNouns {
			if strings.HasPrefix(rest, noun) {
				technical = true
				break
			}
		}
		if !technical {
			return true
		}
		offset = end
	}
	return false
}

func replacePleaseDefineSlop(s string) string {
	const phrase = "请先定义"
	var b strings.Builder
	offset := 0
	for offset <= len(s)-len(phrase) {
		idx := strings.Index(s[offset:], phrase)
		if idx < 0 {
			break
		}
		start := offset + idx
		end := start + len(phrase)
		b.WriteString(s[offset:start])
		rest := strings.TrimLeft(s[end:], " \t\r\n，,：:")
		technical := false
		for _, noun := range technicalDefineNouns {
			if strings.HasPrefix(rest, noun) {
				technical = true
				break
			}
		}
		if technical {
			b.WriteString(phrase)
		}
		offset = end
	}
	b.WriteString(s[offset:])
	return b.String()
}

// stableWordSuffixes are runes that turn a lone 稳 into an ordinary technical
// word: 稳定、稳态、稳健、稳妥、稳步、稳压、稳增、稳控、稳住了.
const stableWordSuffixes = "定态健妥步压增益控住"

// stableWordPrefixes are runes that make 稳 ordinary when it ends a word:
// 平稳、安稳、沉稳、站稳、把稳、手稳.
const stableWordPrefixes = "平安沉站把口手嘴"

func standaloneStableAt(runes []rune, i int) bool {
	if i < 0 || i >= len(runes) || runes[i] != '稳' {
		return false
	}
	if i+1 < len(runes) {
		next := runes[i+1]
		if strings.ContainsRune(stableWordSuffixes, next) {
			return false
		}
		if unicode.Is(unicode.Han, next) {
			// 稳如、稳中、稳赚 … are ordinary compounds, not the lone "稳".
			return false
		}
		// Next is punctuation/space/end: boundary.
	}
	if i > 0 {
		prev := runes[i-1]
		if prev == '不' || strings.ContainsRune(stableWordPrefixes, prev) {
			return false
		}
	}
	return true
}

func containsStandaloneStable(s string) bool {
	runes := []rune(s)
	for i := range runes {
		if standaloneStableAt(runes, i) {
			return true
		}
	}
	return false
}

func replaceStandaloneStable(s string) string {
	runes := []rune(s)
	var b strings.Builder
	b.Grow(len(s))
	for i, r := range runes {
		if r == '稳' && standaloneStableAt(runes, i) {
			b.WriteString("稳定")
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func cleanText(s string) string {
	s = strings.ReplaceAll(s, "\u00a0", " ")
	s = strings.Join(strings.Fields(s), " ")
	for _, pair := range [][2]string{
		{" ，", "，"}, {" 。", "。"}, {" ；", "；"}, {" ：", "："},
		{"、 ", "、"}, {"  ", " "},
	} {
		s = strings.ReplaceAll(s, pair[0], pair[1])
	}
	for pass := 0; pass < 4; pass++ {
		before := s
		for _, pair := range [][2]string{
			{"，，", "，"}, {"。。", "。"}, {"，。", "。"}, {"。，", "。"},
			{"；。", "。"}, {"：。", "。"}, {"、、", "、"},
		} {
			s = strings.ReplaceAll(s, pair[0], pair[1])
		}
		if s == before {
			break
		}
	}
	s = strings.Trim(s, " \t\r\n")
	s = strings.TrimLeft(s, "，。；：、,.!?;:")
	if s == "" {
		return ""
	}
	hasContent := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			hasContent = true
			break
		}
	}
	if !hasContent {
		return ""
	}
	return s
}

package engine

// v0.6 removed the Clarify-time Zhihu pre-probe. The old bounded search (one
// zhihu_search, a 1.75s deadline, cached raw items and a regret-signal prompt
// block) no longer exists: Clarify is a single heuristic LLM call.
//
// What remains here is the dependency-light noun extraction and vocabulary that
// the deterministic planner/Clarify fallback still use. It performs no network
// I/O and knows nothing about Zhihu credentials.

import (
	"regexp"
	"strings"
)

var (
	preprobeASCIITitleRE = regexp.MustCompile(`[A-Za-z][A-Za-z0-9:+._-]{2,19}`)
	// preprobeModelTokenRE finds a model-like token such as 小米SU7, iPhone15 or
	// SU7. A short Han prefix is kept so a brand stays attached to its model.
	preprobeModelTokenRE = regexp.MustCompile(`[\p{Han}]{0,4}[A-Za-z]+[0-9][A-Za-z0-9]*`)
)

// preprobeModelStemPrefixes are intent/verb fragments that can end up in the
// captured Han prefix ("想买小米SU7" -> "小米SU7").
var preprobeModelStemPrefixes = []string{
	"要买", "想买", "去买", "打算买", "准备买", "考虑买", "要不要买", "买",
	"想换", "要换", "换", "想选", "选", "入手",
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
	if token := preprobeModelToken(clean); token != "" {
		return token
	}
	if topic := deriveTopic(clean); topic != "" && topic != "这个决定" {
		return truncateRunes(topic, 28)
	}
	if clause := preprobeFirstClause(clean); clause != "" {
		return clause
	}
	return "这个决定"
}

// preprobeModelToken extracts a product model such as 小米SU7 from a sentence
// that has no generic product noun. It never invents a model: the token is
// copied from the text after stripping only intent/verb prefixes.
func preprobeModelToken(text string) string {
	token := preprobeModelTokenRE.FindString(text)
	if token == "" {
		return ""
	}
	token = stripPrefixLoop(token, preprobeModelStemPrefixes)
	token = stripPrefixLoop(token, preprobeClausePrefixes)
	token = stripPrefixLoop(token, preprobeModelStemPrefixes)
	token = strings.TrimSpace(strings.Trim(token, "，。；：、,.!?;:“”\"'《》()（）"))
	if len([]rune(token)) < 3 {
		return ""
	}
	return truncateRunes(token, 24)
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

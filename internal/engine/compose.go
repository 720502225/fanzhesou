package engine

import (
	"encoding/json"
	"regexp"
	"strings"

	"fanzhesou/internal/model"
)

// formatAnswersForPrompt renders the user's clarification answers for a prompt.
func formatAnswersForPrompt(decision *model.Decision, answers []model.ClarifyAnswer) string {
	if len(answers) == 0 {
		return "（未回答，按决定文本分析）"
	}
	questionText := map[string]string{}
	if decision != nil && strings.TrimSpace(decision.ClarifyJSON) != "" {
		var list []model.ClarifyQuestion
		if err := json.Unmarshal([]byte(decision.ClarifyJSON), &list); err == nil {
			for _, q := range list {
				questionText[q.ID] = q.Text
			}
		} else {
			var wrapped clarifyPayload
			if err := json.Unmarshal([]byte(decision.ClarifyJSON), &wrapped); err == nil {
				for _, q := range wrapped.Questions {
					questionText[q.ID] = q.Text
				}
			}
		}
	}
	var b strings.Builder
	for _, answer := range answers {
		b.WriteString("- ")
		b.WriteString(answer.QuestionID)
		if text := questionText[answer.QuestionID]; text != "" {
			b.WriteString("（")
			b.WriteString(truncateRunes(text, 50))
			b.WriteString("）")
		}
		b.WriteString(": ")
		b.WriteString(clampText(answer.Chip, 30))
		if strings.TrimSpace(answer.Extra) != "" {
			b.WriteString("；补充：")
			b.WriteString(clampText(answer.Extra, 60))
		}
		b.WriteByte('\n')
	}
	return strings.TrimSpace(b.String())
}

func isGenericPointTitle(title string) bool {
	switch strings.TrimSpace(title) {
	case "总结", "风险提示", "注意事项", "需要谨慎", "综合考虑", "建议", "结论", "分析", "权衡", "提醒":
		return true
	default:
		return false
	}
}

var citationLikeRE = regexp.MustCompile(`[\[［]\s*\d{1,3}\s*[\]］]`)

// deterministicTitle derives a short, keyword-based title from a card. It never
// invents a fact: the title only groups words already present on the card.
func deterministicTitle(card model.EvidenceCard, used map[string]bool) string {
	haystack := strings.ToLower(card.Title + "\x00" + card.Quote + "\x00" + card.Summary + "\x00" + card.ContentText)
	type group struct {
		title    string
		keywords []string
	}
	groups := []group{
		{"驱动与黑屏", []string{"掉驱动", "驱动", "黑屏", "花屏", "闪退", "闪屏"}},
		{"供电与返厂", []string{"供电", "烧接口", "接口", "返厂", "返修", "12VHPWR"}},
		{"显存与性能", []string{"显存", "爆显存", "掉帧", "卡顿", "光追", "画质", "FSR"}},
		{"闲置与吃灰", []string{"闲置", "吃灰", "用不上"}},
		{"维护和耗材", []string{"维修", "维护", "耗材", "清理", "清洗", "保养"}},
		{"转手折价", []string{"折价", "二手", "转卖", "出手", "回收"}},
		{"使用条件", []string{"噪音", "占地方", "空间", "搬家", "安装"}},
		{"预算外支出", []string{"超支", "预算", "贵", "价格", "配件"}},
		{"时间成本", []string{"时间", "麻烦", "折腾", "费时"}},
		{"售后故障", []string{"售后", "故障", "退货", "坏了"}},
		{"体验落差", []string{"后悔", "劝退", "缺点", "踩坑", "翻车", "鸡肋"}},
	}
	for _, entry := range groups {
		for _, keyword := range entry.keywords {
			if strings.Contains(haystack, keyword) && !used[entry.title] {
				return entry.title
			}
		}
	}
	for _, fallback := range []string{"使用代价", "另一个使用代价", "被反复提到的代价"} {
		if !used[fallback] {
			return fallback
		}
	}
	return "使用代价"
}

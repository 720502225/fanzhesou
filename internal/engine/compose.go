package engine

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"fanzhesou/internal/model"
	"fanzhesou/internal/verify"
)

type composePointJSON struct {
	Title     string `json:"title"`
	Detail    string `json:"detail"`
	Citations []int  `json:"citations"`
}

type exitCostJSON struct {
	Money  string `json:"money"`
	Time   string `json:"time"`
	Effort string `json:"effort"`
	Notes  string `json:"notes"`
}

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

func formatDatasetForPrompt(dataset model.DatasetStats) string {
	if dataset.Total <= 0 {
		return "暂无同主题反馈。不要编造任何统计数字。"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "共 %d 条同主题反馈；后悔比例 %.2f；平均退出成本 %.0f 元。\n", dataset.Total, dataset.RegretRatio, dataset.AvgExitCostCNY)
	for _, quote := range dataset.Quotes {
		b.WriteString("原话：")
		b.WriteString(truncateRunes(quote, 100))
		b.WriteByte('\n')
	}
	return strings.TrimSpace(b.String())
}

func validateLLMPoints(in []composePointJSON, cards []model.EvidenceCard, corpus string, allowed []string) []model.RegretPoint {
	if len(in) == 0 {
		return nil
	}
	out := make([]model.RegretPoint, 0, len(in))
	seen := map[string]bool{}
	for _, candidate := range in {
		point, ok := validateOnePoint(candidate, cards, corpus, allowed)
		if !ok || seen[point.Detail] {
			continue
		}
		seen[point.Detail] = true
		out = append(out, point)
	}
	return out
}

func validateOnePoint(candidate composePointJSON, cards []model.EvidenceCard, corpus string, allowed []string) (model.RegretPoint, bool) {
	rawTitle := strings.TrimSpace(candidate.Title)
	rawDetail := strings.TrimSpace(candidate.Detail)
	if rawTitle == "" || rawDetail == "" {
		return model.RegretPoint{}, false
	}
	if len([]rune(rawTitle)) > 24 || len([]rune(rawDetail)) > 120 {
		return model.RegretPoint{}, false
	}
	if verify.ContainsAISlop(rawTitle) || verify.ContainsAISlop(rawDetail) {
		return model.RegretPoint{}, false
	}
	if countHan(rawTitle) == 0 || countHan(rawDetail) < 8 {
		return model.RegretPoint{}, false
	}
	title := clampText(rawTitle, 24)
	detail := clampText(rawDetail, 120)
	if isGenericPointTitle(title) {
		return model.RegretPoint{}, false
	}
	citations := verify.ParseCitations(detail)
	if len(citations) == 0 || len(citations) > 2 {
		return model.RegretPoint{}, false
	}
	if len(verify.InvalidCitations(detail, len(cards))) > 0 {
		return model.RegretPoint{}, false
	}
	if ok, _ := verify.GroundedText(title, len(cards), allowed, corpus); !ok {
		return model.RegretPoint{}, false
	}
	if ok, _ := verify.GroundedText(detail, len(cards), allowed, corpus); !ok {
		return model.RegretPoint{}, false
	}
	return model.RegretPoint{Title: title, Detail: detail, Citations: citations}, true
}

func isGenericPointTitle(title string) bool {
	switch strings.TrimSpace(title) {
	case "总结", "风险提示", "注意事项", "需要谨慎", "综合考虑", "建议", "结论", "分析", "权衡", "提醒":
		return true
	default:
		return false
	}
}

func deterministicPoints(cards []model.EvidenceCard, corpus string, allowed []string, target int, existing []model.RegretPoint) []model.RegretPoint {
	if target <= 0 {
		return existing
	}
	out := append([]model.RegretPoint(nil), existing...)
	if len(out) >= target {
		return out
	}
	usedDetails := map[string]bool{}
	usedTitles := map[string]bool{}
	for _, point := range out {
		usedDetails[point.Detail] = true
		usedTitles[point.Title] = true
	}
	for _, card := range rankCardsForRegret(cards) {
		if len(out) >= target {
			break
		}
		point, ok := deterministicPointFromCard(card, cards, corpus, allowed, usedTitles)
		if !ok || usedDetails[point.Detail] {
			continue
		}
		usedDetails[point.Detail] = true
		usedTitles[point.Title] = true
		out = append(out, point)
	}
	return out
}

func rankCardsForRegret(cards []model.EvidenceCard) []model.EvidenceCard {
	type ranked struct {
		card  model.EvidenceCard
		score int
	}
	list := make([]ranked, 0, len(cards))
	for _, card := range cards {
		haystack := strings.ToLower(card.Title + "\x00" + card.Quote + "\x00" + card.Summary + "\x00" + card.ContentText)
		score := 0
		for _, keyword := range regretKeywords {
			if strings.Contains(haystack, keyword) {
				score++
			}
		}
		if card.Votes >= 1000 {
			score += 2
		} else if card.Votes >= 100 {
			score++
		}
		list = append(list, ranked{card: card, score: score})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		return list[i].card.Votes > list[j].card.Votes
	})
	out := make([]model.EvidenceCard, 0, len(list))
	for _, entry := range list {
		out = append(out, entry.card)
	}
	return out
}

var citationLikeRE = regexp.MustCompile(`[\[［]\s*\d{1,3}\s*[\]］]`)

func deterministicPointFromCard(card model.EvidenceCard, cards []model.EvidenceCard, corpus string, allowed []string, usedTitles map[string]bool) (model.RegretPoint, bool) {
	source := card.Quote
	if strings.TrimSpace(source) == "" {
		source = card.Summary
	}
	if strings.TrimSpace(source) == "" {
		source = card.ContentText
	}
	if strings.TrimSpace(source) == "" {
		source = card.Title
	}
	snippet := source
	for _, url := range verify.ExtractURLs(snippet) {
		snippet = strings.ReplaceAll(snippet, url, "")
	}
	snippet = citationLikeRE.ReplaceAllString(snippet, "")
	snippet = verify.SanitizeText(snippet)
	snippet = clampText(snippet, 80)
	snippet = strings.Trim(snippet, "，。；：、,.!?;: ")
	if snippet == "" {
		return model.RegretPoint{}, false
	}
	title := deterministicTitle(card, usedTitles)
	detail := fmt.Sprintf("有用户提到：%s [%d]", snippet, card.N)
	if len([]rune(detail)) > 120 {
		return model.RegretPoint{}, false
	}
	return validateOnePoint(composePointJSON{Title: title, Detail: detail, Citations: []int{card.N}}, cards, corpus, allowed)
}

func deterministicTitle(card model.EvidenceCard, used map[string]bool) string {
	haystack := strings.ToLower(card.Title + "\x00" + card.Quote + "\x00" + card.Summary + "\x00" + card.ContentText)
	type group struct {
		title    string
		keywords []string
	}
	groups := []group{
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

func composeExitCost(raw exitCostJSON, cards []model.EvidenceCard, dataset model.DatasetStats, corpus string, allowed []string, fallback model.ExitCost) (model.ExitCost, bool) {
	fallbackUsed := false
	money, ok := acceptCostField(raw.Money, 60, true, cards, corpus, allowed, fallback.Money)
	if !ok {
		fallbackUsed = true
	}
	timeCost, ok := acceptCostField(raw.Time, 60, true, cards, corpus, allowed, fallback.Time)
	if !ok {
		fallbackUsed = true
	}
	effort, ok := acceptCostField(raw.Effort, 80, false, cards, corpus, allowed, fallback.Effort)
	if !ok {
		fallbackUsed = true
	}
	notes, ok := acceptCostField(raw.Notes, 120, false, cards, corpus, allowed, fallback.Notes)
	if !ok || strings.TrimSpace(notes) == "" {
		notes = fallback.Notes
		fallbackUsed = true
	}
	return model.ExitCost{Money: money, Time: timeCost, Effort: effort, Notes: notes}, fallbackUsed
}

func acceptCostField(raw string, max int, needsNumber bool, cards []model.EvidenceCard, corpus string, allowed []string, fallback string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, false
	}
	if len([]rune(raw)) > max {
		raw = truncateRunes(raw, max)
	}
	if verify.ContainsAISlop(raw) {
		return fallback, false
	}
	if ok, _ := verify.GroundedText(raw, len(cards), allowed, corpus); !ok {
		return fallback, false
	}
	clean := clampText(raw, max)
	if clean == "" {
		return fallback, false
	}
	if isVagueCost(clean) && !strings.Contains(clean, "需自行核实") {
		return fallback, false
	}
	if needsNumber && !strings.Contains(clean, "需自行核实") && len(verify.NumericClaims(clean)) == 0 {
		candidate := strings.TrimRight(clean, "。.") + "，需自行核实。"
		if len([]rune(candidate)) > max {
			return fallback, false
		}
		clean = candidate
		if ok, _ := verify.GroundedText(clean, len(cards), allowed, corpus); !ok {
			return fallback, false
		}
	}
	return clean, true
}

func isVagueCost(s string) bool {
	trimmed := strings.Trim(s, "。.!！ ")
	switch trimmed {
	case "较高", "较低", "一般", "看情况", "不确定", "因人而异", "视情况而定", "不好说", "不好估计", "需要看情况":
		return true
	default:
		return false
	}
}

func fallbackExitCost(dataset model.DatasetStats, cards []model.EvidenceCard) model.ExitCost {
	cost := model.ExitCost{
		Money:  "二手折价和维修费用需自行核实",
		Time:   "处理周期需自行核实",
		Effort: "转手和日常维护的精力需自行核实",
		Notes:  "金额与周期来自公开讨论或同主题反馈，个体差异大；缺少证据的项已标需自行核实。",
	}
	if dataset.Total > 0 && dataset.AvgExitCostCNY > 0 {
		cost.Money = fmt.Sprintf("同主题反馈平均退出成本约%.0f元（%d条样本）", dataset.AvgExitCostCNY, dataset.Total)
	}
	haystack := ""
	for _, card := range cards {
		haystack += card.Title + "\x00" + card.Quote + "\x00" + card.Summary + "\x00" + card.ContentText + "\x00"
	}
	switch {
	case containsAny(haystack, []string{"二手", "转卖", "折价", "出手"}):
		cost.Effort = "清洁、打包、挂二手和沟通买家都要自己来"
	case containsAny(haystack, []string{"维护", "清理", "维修", "耗材"}):
		cost.Effort = "日常清洁、耗材更换和保养要持续投入"
	case containsAny(haystack, []string{"搬家", "占地方", "空间"}):
		cost.Effort = "搬运、安置和腾空间都要额外投入"
	}
	return cost
}

func cardURLs(cards []model.EvidenceCard) []string {
	out := make([]string, 0, len(cards))
	for _, card := range cards {
		if card.URL == "" {
			continue
		}
		out = append(out, card.URL, verify.NormalizeURL(card.URL))
	}
	return out
}

func buildEvidenceCorpus(decisionText string, answers []model.ClarifyAnswer, cards []model.EvidenceCard, dataset model.DatasetStats, extras []string) string {
	var b strings.Builder
	b.WriteString(decisionText)
	b.WriteString("\n")
	for _, answer := range answers {
		b.WriteString(answer.QuestionID)
		b.WriteString(" ")
		b.WriteString(answer.Chip)
		b.WriteString(" ")
		b.WriteString(answer.Extra)
		b.WriteString("\n")
	}
	for _, card := range cards {
		b.WriteString(card.Title)
		b.WriteString("\n")
		b.WriteString(card.Quote)
		b.WriteString("\n")
		b.WriteString(card.Summary)
		b.WriteString("\n")
		b.WriteString(card.ContentText)
		b.WriteString("\n")
		b.WriteString(card.Author)
		b.WriteString("\n")
		b.WriteString(card.CreatedAt)
		b.WriteString("\n")
		b.WriteString(card.URL)
		b.WriteString("\n")
		fmt.Fprintf(&b, "%d %d年 %d赞\n", card.Votes, card.Year, card.Votes)
		for _, comment := range card.Comments {
			b.WriteString(comment)
			b.WriteString("\n")
		}
	}
	if dataset.Total > 0 {
		fmt.Fprintf(&b, "同主题反馈 %d 条 后悔比例 %.2f 平均退出成本 %.0f元 %.2f %.0f\n",
			dataset.Total, dataset.RegretRatio, dataset.AvgExitCostCNY, dataset.AvgExitCostCNY, dataset.AvgExitCostCNY)
		for _, quote := range dataset.Quotes {
			b.WriteString(quote)
			b.WriteString("\n")
		}
	}
	for _, extra := range extras {
		b.WriteString(extra)
		b.WriteString("\n")
	}
	return b.String()
}

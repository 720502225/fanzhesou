package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"fanzhesou/internal/model"
	"fanzhesou/internal/verify"
)

// QueryPlan is the v0.4 retrieval brain. It is intentionally small and
// inspectable: mode, core entity, per-option queries, one global query, and the
// noise terms that must not enter this user's evidence.
type QueryPlan struct {
	Mode         string       `json:"decision_mode"` // buy_or_not | compare
	CoreEntity   string       `json:"core_entity"`
	Options      []PlanOption `json:"options,omitempty"`
	BuyQueries   []string     `json:"queries,omitempty"`
	GlobalQuery  string       `json:"global_query"`
	ExcludeNoise []string     `json:"exclude_noise,omitempty"`
	ClarifyFocus []string     `json:"clarify_focus,omitempty"`
}

type PlanOption struct {
	Label    string   `json:"label"`
	Expanded string   `json:"expanded,omitempty"`
	Queries  []string `json:"queries,omitempty"`
}

type plannedQuery struct {
	Query  string
	Option string
}

const plannerCacheTTL = 6 * time.Hour

var plannerSystemPrompt = `你是“反着搜”的检索规划器。你不回答用户的问题，只把决定拆成能搜到真实后悔经历的查询计划。

先判断 decision_mode：
- buy_or_not：用户在决定“买不买/做不做/值不值得”。
- compare：用户在二选一或多选一，例如“买A卡还是N卡打游戏”“选甲Offer还是乙Offer”。

规则：
1. compare 必须拆出 options，最多3个；每个 option 的 label 是用户原话里的短标签（如 A卡、N卡、甲Offer），expanded 是自动展开的行话（如 AMD Radeon 显卡、英伟达 NVIDIA RTX 显卡）。每个 option 给 2 条精准知乎查询，专门搜“选了它之后的真实后悔/踩坑”；两条必须打在不同失败机制上，不要都写“后悔吗 知乎”。例如 A卡查驱动/FSR/光追踩坑，N卡查同价位显存小/12VHPWR供电/溢价。
2. buy_or_not 给 3 条精准知乎查询，围绕产品型号、使用场景、反问答案与真实反悔。
3. 查询必须是第一人称后悔/踩坑语言；禁止出现：测评、评测、推荐、排行榜、选购指南、对比、横评、实测、闭眼入、保姆级、种草、导购、怎么选、值得买。
4. exclude_noise 给出这次应排除的偏题噪声词（例如用户买新卡打游戏时排除矿卡、二手、捡漏、900元老卡）；如果用户本人明确问二手/矿卡，就不要排除。
5. global_query 搜“全网真实吐槽/后悔经历”，不要写成商品导购。
6. clarify_focus 给 2-3 个真正会改变结论的澄清维度；compare 要问“选 A 还是 B 的分水岭”，不要问成“买不买”。
7. 只输出 JSON，不要 Markdown，不要解释。不要编造用户身份、经历或统计。
8. ` + verify.PromptBlacklist() + `

输出结构（compare）：
{"decision_mode":"compare","core_entity":"显卡","options":[{"label":"A卡","expanded":"AMD Radeon 显卡","queries":["A卡 游戏 掉驱动 后悔","A卡 光追 FSR 画质 劝退"]},{"label":"N卡","expanded":"英伟达 NVIDIA RTX 显卡","queries":["N卡 同价位 显存小 后悔","N卡 12VHPWR 供电 踩坑"]}],"global_query":"显卡 A卡 N卡 后悔 代价 真实体验","exclude_noise":["矿卡","二手","捡漏"],"clarify_focus":["你主要玩什么类型游戏","电源和机箱是否够用","你更怕掉驱动还是溢价"]}

输出结构（buy_or_not）：
{"decision_mode":"buy_or_not","core_entity":"扫地机器人","queries":["扫地机器人 基站 清洗 后悔","扫地机器人 养猫 缠毛 劝退","扫地机器人 吃灰 真实体验"],"global_query":"扫地机器人 后悔 代价 真实体验","exclude_noise":["测评","广告"],"clarify_focus":["家里谁清理基站","能不能接上下水","是否愿意每天维护"]}`

// planDecision performs the single lightweight planning call and always returns
// a usable plan: LLM output is validated, otherwise a deterministic planner
// handles the same mode/option/noise contract.
func (s *Service) planDecision(ctx context.Context, decision *model.Decision, answers []model.ClarifyAnswer, byokKey, purpose string) (QueryPlan, int, error) {
	if decision == nil || strings.TrimSpace(decision.DecisionText) == "" {
		return QueryPlan{}, 0, ErrInvalidDecision
	}
	started := time.Now()
	// The collector is only installed by Search, so the Clarify call keeps
	// recording nothing even though it shares this function.
	traceRecorder := searchTraceFrom(ctx)
	recordPlan := func(plan QueryPlan, usedFallback bool, source string, cacheHit bool) {
		if traceRecorder == nil {
			return
		}
		traceRecorder.recordPlanner(time.Since(started), plan, usedFallback, source, cacheHit)
	}
	key := cacheKey("engine:planner:v1:", strings.TrimSpace(decision.DecisionText), formatPlanAnswers(answers), purpose)
	if data, ok := s.cacheGet(ctx, key); ok {
		var cached QueryPlan
		if json.Unmarshal(data, &cached) == nil {
			if plan := normalizePlan(cached, decision.DecisionText, answers); plan.Mode != "" {
				// A cache hit does not reveal whether the stored plan originally
				// came from the model or the fallback, so plan_source= cache is the
				// honest trace value and used_fallback stays false.
				recordPlan(plan, false, "cache", true)
				return plan, 0, nil
			}
		}
	}

	llmCalls := 0
	if s.llmConfigured(byokKey) {
		raw, calls, err := s.analyze(ctx, byokKey, plannerSystemPrompt, buildPlannerUserPrompt(decision, answers))
		llmCalls = calls
		if err == nil && strings.TrimSpace(raw) != "" {
			var parsed QueryPlan
			if decodeErr := decodeJSONObject(raw, &parsed); decodeErr == nil {
				if plan := normalizePlan(parsed, decision.DecisionText, answers); plan.Mode != "" {
					if data, marshalErr := json.Marshal(plan); marshalErr == nil {
						s.cacheSet(ctx, key, data, plannerCacheTTL)
					}
					recordPlan(plan, false, "llm", false)
					return plan, llmCalls, nil
				}
			}
		}
	}
	plan := fallbackPlan(decision.DecisionText, answers)
	if data, err := json.Marshal(plan); err == nil {
		s.cacheSet(ctx, key, data, plannerCacheTTL)
	}
	recordPlan(plan, true, "fallback", false)
	return plan, llmCalls, nil
}

func buildPlannerUserPrompt(decision *model.Decision, answers []model.ClarifyAnswer) string {
	var b strings.Builder
	b.WriteString("【决定】\n<decision>")
	b.WriteString(truncateRunes(decision.DecisionText, 1200))
	b.WriteString("</decision>\n\n【用户澄清回答】\n<answers>\n")
	b.WriteString(formatAnswersForPrompt(decision, answers))
	b.WriteString("\n</answers>\n\n请输出 planning JSON。")
	return b.String()
}

func formatPlanAnswers(answers []model.ClarifyAnswer) string {
	parts := make([]string, 0, len(answers))
	for _, answer := range answers {
		parts = append(parts, answer.QuestionID+"="+answer.Chip+"|"+answer.Extra)
	}
	return strings.Join(parts, "\x1f")
}

var compareSplitRE = regexp.MustCompile(`(?i)(?:还是|或者|or|vs\.?|对比|二选一)\s*`)

// fallbackPlan is the no-LLM planner. It still detects the two decision modes
// and expands common GPU shorthand, so a provider outage never collapses a
// compare decision into "这个决定".
func fallbackPlan(decisionText string, answers []model.ClarifyAnswer) QueryPlan {
	text := strings.TrimSpace(decisionText)
	core := fallbackCoreEntity(text)
	options := detectOptions(text)
	if len(options) >= 2 {
		for index := range options {
			options[index].Queries = optionQueries(options[index])
		}
		return normalizePlan(QueryPlan{
			Mode:         "compare",
			CoreEntity:   core,
			Options:      options,
			GlobalQuery:  core + " 后悔 代价 真实体验",
			ExcludeNoise: fallbackNoise(text),
			ClarifyFocus: fallbackClarifyFocus(text, true),
		}, text, answers)
	}
	return normalizePlan(QueryPlan{
		Mode:         "buy_or_not",
		CoreEntity:   core,
		BuyQueries:   []string{core + " 后悔 劝退", core + " 踩坑 吐槽 崩溃", core + " 闲置 避雷 真实体验"},
		GlobalQuery:  core + " 后悔 吐槽 避雷 真实体验",
		ExcludeNoise: fallbackNoise(text),
		ClarifyFocus: fallbackClarifyFocus(text, false),
	}, text, answers)
}

func fallbackCoreEntity(text string) string {
	if core := preprobeCoreTopic(text); core != "" && core != "这个决定" {
		return truncateRunes(core, 24)
	}
	if topic := deriveTopic(text); topic != "" && topic != "这个决定" {
		return truncateRunes(topic, 24)
	}
	return "这个决定"
}

func detectOptions(text string) []PlanOption {
	parts := compareSplitRE.Split(text, 2)
	if len(parts) != 2 {
		// "选甲Offer还是乙Offer" is already covered; "A、B 两个选一个" is not
		// reliably separable without an LLM, so leave it to buy_or_not fallback.
		return nil
	}
	left := cleanOptionLabel(parts[0])
	right := cleanOptionLabel(parts[1])
	if left == "" || right == "" || left == right {
		return nil
	}
	out := []PlanOption{optionForLabel(left), optionForLabel(right)}
	if len([]rune(out[0].Label)) > 12 || len([]rune(out[1].Label)) > 12 {
		return nil
	}
	return out
}

func cleanOptionLabel(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "，。；：！？、,.!?;: ")
	// Keep only the final clause: "我现在想买一块显卡打游戏，我买A卡" -> "我买A卡".
	if idx := strings.LastIndexAny(s, "，,。；;"); idx >= 0 {
		s = strings.TrimSpace(s[idx+1:])
	}
	// Drop the user's verb/context immediately before the option noun.
	for _, verb := range []string{"购买", "买", "选", "换", "用"} {
		if idx := strings.LastIndex(s, verb); idx >= 0 {
			rest := strings.TrimSpace(s[idx+len(verb):])
			if len([]rune(rest)) >= 1 {
				s = rest
			}
			break
		}
	}
	s = stripPrefixLoop(s, []string{"一块", "一张", "一台", "一个", "我就", "我"})
	s = stripSuffixLoop(s, []string{"打游戏", "玩游戏", "主要玩", "用来", "好", "呢", "吗"})
	s = strings.TrimSpace(s)
	if len([]rune(s)) < 1 || len([]rune(s)) > 20 {
		return ""
	}
	return s
}

func optionForLabel(label string) PlanOption {
	lower := strings.ToLower(label)
	switch {
	case containsAny(lower, []string{"a卡", "a 卡", "amd", "radeon"}):
		return PlanOption{Label: "A卡", Expanded: "AMD Radeon 显卡"}
	case containsAny(lower, []string{"n卡", "n 卡", "nvidia", "英伟达", "rtx", "gtx"}):
		return PlanOption{Label: "N卡", Expanded: "英伟达 NVIDIA RTX 显卡"}
	default:
		return PlanOption{Label: label, Expanded: label}
	}
}

func optionQueries(option PlanOption) []string {
	base := strings.TrimSpace(option.Expanded)
	if base == "" {
		base = option.Label
	}
	return []string{
		base + " 后悔 踩坑",
		base + " 缺点 真实体验 劝退",
	}
}

func fallbackNoise(text string) []string {
	lower := strings.ToLower(text)
	if containsAny(lower, []string{"二手", "矿卡", "捡漏", "闲鱼", "翻新"}) {
		return nil
	}
	if containsAny(lower, []string{"显卡", "gpu", "a卡", "n卡", "rtx", "amd"}) {
		return []string{"矿卡", "二手", "捡漏", "900元", "老卡翻新"}
	}
	return nil
}

func fallbackClarifyFocus(text string, compare bool) []string {
	if compare {
		return []string{"你主要用它做什么", "你更怕哪种后悔", "你的预算和现有条件"}
	}
	return []string{"你的具体使用场景", "你最担心哪种代价", "你的预算和时间条件"}
}

func normalizePlan(in QueryPlan, decisionText string, answers []model.ClarifyAnswer) QueryPlan {
	plan := QueryPlan{
		Mode:         strings.ToLower(strings.TrimSpace(in.Mode)),
		CoreEntity:   clampText(in.CoreEntity, 24),
		GlobalQuery:  cleanPlanQuery(in.GlobalQuery),
		ExcludeNoise: normalizeNoise(in.ExcludeNoise),
		ClarifyFocus: normalizeFocus(in.ClarifyFocus),
	}
	// Never exclude a term the user explicitly asked about (e.g. "二手显卡").
	if len(plan.ExcludeNoise) > 0 {
		decisionLower := strings.ToLower(decisionText)
		filtered := plan.ExcludeNoise[:0]
		for _, noise := range plan.ExcludeNoise {
			if strings.Contains(decisionLower, strings.ToLower(noise)) {
				continue
			}
			filtered = append(filtered, noise)
		}
		plan.ExcludeNoise = filtered
	}
	if plan.Mode != "compare" {
		plan.Mode = "buy_or_not"
	}
	if plan.CoreEntity == "" || plan.CoreEntity == "这个决定" {
		plan.CoreEntity = fallbackCoreEntity(decisionText)
	}
	if canonical, ok := canonicalProductIn(plan.CoreEntity); ok {
		plan.CoreEntity = canonical
	}
	if plan.Mode == "compare" {
		for _, option := range in.Options {
			label := clampText(option.Label, 12)
			expanded := clampText(option.Expanded, 30)
			if label == "" || label == "其他" || label == "都行" {
				continue
			}
			if expanded == "" {
				expanded = label
			}
			queries := cleanPlanQueries(option.Queries, 2)
			if len(queries) < 2 {
				for _, fallbackQuery := range optionQueries(PlanOption{Label: label, Expanded: expanded}) {
					if len(queries) == 2 {
						break
					}
					seen := false
					for _, existing := range queries {
						if existing == fallbackQuery {
							seen = true
							break
						}
					}
					if !seen {
						queries = append(queries, fallbackQuery)
					}
				}
			}
			queries = ensureOptionExpansion(queries, expanded)
			plan.Options = append(plan.Options, PlanOption{Label: label, Expanded: expanded, Queries: queries})
			if len(plan.Options) == 3 {
				break
			}
		}
		if len(plan.Options) < 2 {
			return fallbackPlan(decisionText, answers)
		}
		if plan.GlobalQuery == "" {
			plan.GlobalQuery = plan.CoreEntity + " 后悔 吐槽 避雷 真实体验"
		}
		return plan
	}
	plan.BuyQueries = cleanPlanQueries(in.BuyQueries, 3)
	if len(plan.BuyQueries) == 0 && len(in.Options) > 0 {
		plan.BuyQueries = cleanPlanQueries(in.Options[0].Queries, 3)
	}
	if len(plan.BuyQueries) == 0 {
		plan.BuyQueries = []string{
			plan.CoreEntity + " 后悔 劝退",
			plan.CoreEntity + " 踩坑 真实体验",
			plan.CoreEntity + " 长期使用 缺点",
		}
	}
	// Make the fallback query reflect the user's first clarify answer. The LLM
	// planner normally does this itself; a provider outage must not throw the
	// answer away.
	if facet := firstAnswerFacet(answers); facet != "" && !strings.Contains(plan.BuyQueries[0], facet) {
		plan.BuyQueries[0] = cleanPlanQuery(plan.CoreEntity + " " + facet + " " + stripLeadingCore(plan.BuyQueries[0], plan.CoreEntity))
	}
	if plan.GlobalQuery == "" {
		plan.GlobalQuery = plan.CoreEntity + " 后悔 吐槽 避雷 真实体验"
	}
	return plan
}

func firstAnswerFacet(answers []model.ClarifyAnswer) string {
	for _, answer := range answers {
		for _, raw := range []string{answer.Extra, answer.Chip} {
			value := cleanFacet(raw)
			if value != "" {
				return value
			}
		}
	}
	return ""
}

func stripLeadingCore(query, core string) string {
	query = strings.TrimSpace(query)
	core = strings.TrimSpace(core)
	if core != "" && strings.HasPrefix(query, core) {
		return strings.TrimSpace(strings.TrimPrefix(query, core))
	}
	return query
}

// ensureOptionExpansion makes the retrieval query carry the option's expanded
// jargon even when the model wrote only the label ("N卡 650W电源 带不动 后悔").
// The expansion is appended to the first query; if truncation would drop it, the
// expanded form is prepended instead. Query count stays at the plan's 2-query cap.
func ensureOptionExpansion(queries []string, expanded string) []string {
	expanded = strings.TrimSpace(expanded)
	if len(queries) == 0 || expanded == "" {
		return queries
	}
	lowerExpanded := strings.ToLower(expanded)
	for _, query := range queries {
		if strings.Contains(strings.ToLower(query), lowerExpanded) {
			return queries
		}
	}
	first := cleanPlanQuery(queries[0] + " " + expanded)
	if first == "" || !strings.Contains(strings.ToLower(first), lowerExpanded) {
		first = cleanPlanQuery(expanded + " " + queries[0])
	}
	if first == "" {
		return queries
	}
	out := append([]string(nil), queries...)
	out[0] = first
	return out
}

func cleanPlanQueries(in []string, limit int) []string {
	out := make([]string, 0, limit)
	seen := map[string]bool{}
	for _, raw := range in {
		query := cleanPlanQuery(raw)
		if query == "" || seen[query] {
			continue
		}
		seen[query] = true
		out = append(out, query)
		if len(out) == limit {
			break
		}
	}
	return out
}

func cleanPlanQuery(raw string) string {
	query := sanitizeQueryCore(raw)
	query = strings.Join(strings.Fields(query), " ")
	query = strings.ReplaceAll(query, "知乎", " ")
	query = strings.Join(strings.Fields(query), " ")
	query = truncateRunes(query, 80)
	if query == "" || verify.ContainsAISlop(query) {
		return ""
	}
	return query
}

func normalizeNoise(in []string) []string {
	out := make([]string, 0, 8)
	seen := map[string]bool{}
	for _, raw := range in {
		value := clampText(raw, 16)
		if value == "" || seen[value] || isReviewNoise(value) {
			continue
		}
		seen[value] = true
		out = append(out, value)
		if len(out) == 8 {
			break
		}
	}
	return out
}

// isReviewNoise keeps shopping-guide words out of exclude_noise: the review/ad
// classifier already handles them, and a body that merely says "推荐" must not
// be deleted from an otherwise genuine regret post.
func isReviewNoise(value string) bool {
	lower := strings.ToLower(value)
	for _, banned := range bannedQueryWords {
		if strings.Contains(lower, strings.ToLower(banned)) {
			return true
		}
	}
	return false
}

func normalizeFocus(in []string) []string {
	out := make([]string, 0, 3)
	seen := map[string]bool{}
	for _, raw := range in {
		value := clampText(raw, 40)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
		if len(out) == 3 {
			break
		}
	}
	return out
}

// queries returns the executable query plan. Compare-mode options alternate so
// both sides are represented even when the per-decision budget is tight.
func (p QueryPlan) queries() []plannedQuery {
	if p.Mode == "compare" {
		maxQueries := 0
		for _, option := range p.Options {
			if len(option.Queries) > maxQueries {
				maxQueries = len(option.Queries)
			}
		}
		out := make([]plannedQuery, 0, 6)
		for index := 0; index < maxQueries; index++ {
			for _, option := range p.Options {
				if index >= len(option.Queries) {
					continue
				}
				out = append(out, plannedQuery{Query: option.Queries[index], Option: option.Label})
				if len(out) == 6 {
					return out
				}
			}
		}
		return out
	}
	out := make([]plannedQuery, 0, len(p.BuyQueries))
	for _, query := range p.BuyQueries {
		out = append(out, plannedQuery{Query: query})
	}
	return out
}

func (p QueryPlan) primaryQuery() string {
	if qs := p.queries(); len(qs) > 0 {
		return qs[0].Query
	}
	core := p.CoreEntity
	if core == "" {
		core = "这个决定"
	}
	return core + " 后悔 劝退 踩坑"
}

// preprobeQuery is deliberately a little broader than the first search query:
// Clarify runs before answers exist, so the pre-probe needs all three regret
// angles in one compact query.
func (p QueryPlan) preprobeQuery() string {
	if p.isCompare() && len(p.Options) > 0 && len(p.Options[0].Queries) > 0 {
		return p.Options[0].Queries[0]
	}
	core := p.CoreEntity
	if core == "" {
		core = "这个决定"
	}
	return core + " 后悔 劝退 踩坑"
}

func (p QueryPlan) optionLabels() []string {
	out := make([]string, 0, len(p.Options))
	for _, option := range p.Options {
		out = append(out, option.Label)
	}
	return out
}

// normalizeOptionLabel maps a raw option string onto the plan's short label.
// Empty stays empty (a source is allowed to have no option); an unknown label
// also becomes empty so it cannot silently become a fabricated compare side.
func normalizeOptionLabel(plan QueryPlan, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	for _, option := range plan.Options {
		if strings.EqualFold(raw, option.Label) {
			return option.Label
		}
	}
	return matchPlanOption(raw, plan)
}

// optionMentionedIn checks a source sentence for an option by label, expanded
// name, and distinctive expanded tokens ("英伟达", "NVIDIA", "RTX", "AMD",
// "Radeon"). The generic core noun ("显卡") is ignored so an A卡 sentence that
// merely says "显卡" is not mislabeled as the other option.
func optionMentionedIn(text string, option PlanOption) bool {
	lower := strings.ToLower(text)
	for _, needle := range []string{option.Label, option.Expanded} {
		needle = strings.ToLower(strings.TrimSpace(needle))
		if needle != "" && strings.Contains(lower, needle) {
			return true
		}
	}
	for _, token := range optionTokens(option) {
		if strings.Contains(lower, strings.ToLower(token)) {
			return true
		}
	}
	return false
}

func optionTokens(option PlanOption) []string {
	fields := strings.FieldsFunc(option.Expanded, func(r rune) bool {
		switch r {
		case ' ', '　', '/', '、', '，', ',', '(', ')', '（', '）':
			return true
		default:
			return false
		}
	})
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if len([]rune(field)) < 3 || strings.EqualFold(field, "显卡") {
			continue
		}
		out = append(out, field)
	}
	return out
}

func (p QueryPlan) isCompare() bool { return p.Mode == "compare" && len(p.Options) >= 2 }

func (p QueryPlan) maxCards() int {
	if p.isCompare() {
		return 8
	}
	return 6
}

func (p QueryPlan) summaryModel() ([]model.DecisionOption, string) {
	options := make([]model.DecisionOption, 0, len(p.Options))
	for _, option := range p.Options {
		options = append(options, model.DecisionOption{Label: option.Label, Expanded: option.Expanded})
	}
	return options, p.CoreEntity
}

func planPromptDetail(p QueryPlan) string {
	parts := []string{p.Mode, p.CoreEntity}
	for _, option := range p.Options {
		parts = append(parts, option.Label+"="+option.Expanded)
	}
	return truncateRunes(strings.Join(parts, " · "), 120)
}

func fmtPlanForPrompt(p QueryPlan) string {
	var b strings.Builder
	fmt.Fprintf(&b, "模式=%s 核心实体=%s\n", p.Mode, p.CoreEntity)
	for _, option := range p.Options {
		fmt.Fprintf(&b, "选项：%s（%s）\n", option.Label, option.Expanded)
	}
	if len(p.ExcludeNoise) > 0 {
		fmt.Fprintf(&b, "排除噪声：%s\n", strings.Join(p.ExcludeNoise, "、"))
	}
	if len(p.ClarifyFocus) > 0 {
		fmt.Fprintf(&b, "澄清重点：%s\n", strings.Join(p.ClarifyFocus, "；"))
	}
	return strings.TrimSpace(b.String())
}

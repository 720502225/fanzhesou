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

var plannerSystemPrompt = `你是“反着搜”的检索规划器。你不回答用户的问题，只把决定和用户已经给出的澄清回答，翻译成能搜到真实后悔经历的查询计划。

先判断 decision_mode：
- buy_or_not：用户在决定“买不买/做不做/值不值得”。
- compare：用户在二选一或多选一，例如“买A卡还是N卡打游戏”“选甲Offer还是乙Offer”。

硬规则：
1. 用户澄清回答是硬约束，不是背景。每个回答都要翻译成一条具体的负面检索词，不要原样照抄回答：
   - 回答“没有私桩/小区装不了充电桩” → 小米SU7 没私桩 充电 后悔
   - 回答“要分期/动用大部分积蓄” → 小米SU7 分期 月供 后悔
   - 回答“一家五口/后排常坐人” → 小米SU7 后排 空间 后悔
   - 回答“租房/不能接上下水” → 扫地机器人 租房 上下水 后悔
   最多使用 3 个回答；回答与决定无关时忽略。
2. buy_or_not 给 3 条精准查询，围绕产品型号 + 用户回答里的硬伤 + 后悔语言。禁止出现：最新款、什么时候买、等新款、买哪款、怎么选、如何选、值得买——这些词会把检索推向“买新的/导购”，问不出反悔。
3. compare 必须拆出 options，最多3个；label 是用户原话里的短标签（A卡、N卡、甲Offer），expanded 是自动展开的行话（AMD Radeon 显卡、英伟达 NVIDIA RTX 显卡）。每个 option 给 2 条查询，顺序固定：
   - 第一条只写**该选项自身**的硬伤/后悔/返厂/烧接口/显存/驱动，绝不能出现另一边的名字，也不能写折价/出二手/价格/溢价/转卖这类交易词；
   - 第二条写另一个不同的自身硬伤轴，并在结尾带“换回”+另一边的短标签，说明选它之后什么情况下会换回另一边。
   例如：
   - A卡：AMD显卡 掉驱动 黑屏 后悔；AMD显卡 光追 FSR 画质 后悔 换回 N卡
   - N卡：N卡 显存不足 爆显存 后悔；N卡 12VHPWR 供电 烧接口 返厂 后悔 换回 A卡
   不要两边都写同一句“后悔吗”，也不要把 compare 写成“买不买”；不要把“换回 A卡”写进 N卡的第一条查询，那会召回换卡教程而不是 N卡后悔。
4. 查询必须是第一人称后悔/劝退语言；禁用导购词：测评、评测、推荐、排行榜、选购指南、对比、横评、实测、闭眼入、保姆级、种草、导购。也禁用“避坑、踩坑、攻略、实录、值得买”这类攻略/避雷词；改用：后悔、劝退、吃灰、闲置、返厂、退货、换回、吐槽。
5. exclude_noise 给出这次应排除的偏题噪声词（例如用户买新卡打游戏时排除矿卡、二手、捡漏、900元老卡）；如果用户本人明确问二手/矿卡，就不要排除。
6. global_query 搜“全网真实吐槽/后悔经历”，不要写成商品导购，不要出现第 2/3/4 条里的禁用词。
7. clarify_focus 给 2-3 个真正会改变结论的澄清维度；compare 要问“选 A 还是 B 的分水岭”，不要问成“买不买”。
8. 只输出 JSON，不要 Markdown，不要解释。不要编造用户身份、经历或统计。
9. ` + verify.PromptBlacklist() + `

输出结构（compare）：
{"decision_mode":"compare","core_entity":"显卡","options":[{"label":"A卡","expanded":"AMD Radeon 显卡","queries":["AMD Radeon 显卡 掉驱动 黑屏 后悔","AMD Radeon 显卡 光追 画质 后悔 换回 N卡"]},{"label":"N卡","expanded":"英伟达 NVIDIA RTX 显卡","queries":["英伟达 NVIDIA RTX 显卡 显存不足 爆显存 后悔","英伟达 NVIDIA RTX 显卡 供电 烧接口 返厂 后悔 换回 A卡"]}],"global_query":"显卡 A卡 N卡 后悔 吐槽 真实体验","exclude_noise":["矿卡","二手","捡漏"],"clarify_focus":["你主要玩什么类型游戏","你的电源和机箱能不能装下","你更怕掉驱动还是显存不够"]}

输出结构（buy_or_not）：
{"decision_mode":"buy_or_not","core_entity":"小米SU7","queries":["小米SU7 没私桩 充电 后悔","小米SU7 后排 空间 后悔","小米SU7 分期 月供 后悔"],"global_query":"小米SU7 后悔 吐槽 真实体验","exclude_noise":["测评","广告"],"clarify_focus":["你的充电条件","后排是否常坐人","这笔钱怎么出"]}`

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
	key := cacheKey("engine:planner:v2:", strings.TrimSpace(decision.DecisionText), formatPlanAnswers(answers), purpose)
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
	b.WriteString("\n</answers>\n\n把每个回答翻译成具体的负面检索词（见规则 1），不要原样照抄；然后输出 planning JSON。")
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

// fallbackPlan is the no-LLM planner. It still detects the two decision modes,
// expands common GPU shorthand, and turns the user's clarify answers into
// precise negative query terms, so a provider outage never collapses the plan
// into "这个决定" or drops the risks the user already named.
func fallbackPlan(decisionText string, answers []model.ClarifyAnswer) QueryPlan {
	text := strings.TrimSpace(decisionText)
	core := fallbackCoreEntity(text)
	options := detectOptions(text)
	if len(options) >= 2 {
		for index := range options {
			options[index].Queries = optionQueries(options[index], options[(index+1)%len(options)], answers, index)
		}
		return normalizePlan(QueryPlan{
			Mode:         "compare",
			CoreEntity:   core,
			Options:      options,
			GlobalQuery:  core + " 后悔 吐槽 真实体验",
			ExcludeNoise: fallbackNoise(text),
			ClarifyFocus: fallbackClarifyFocus(text, true),
		}, text, answers)
	}
	return normalizePlan(QueryPlan{
		Mode:         "buy_or_not",
		CoreEntity:   core,
		BuyQueries:   buildBuyQueries(text, core, answerRiskFacets(answers)),
		GlobalQuery:  core + " 后悔 吐槽 真实体验",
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
	right := cleanOptionLabelRight(parts[1])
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
	// The left side ends with the first option: "我想买显卡，我买A卡" -> "我买A卡".
	return cleanOptionToken(s, true)
}

func cleanOptionLabelRight(s string) string {
	// The right side starts with the second option: "A卡，主要玩GTA6" -> "A卡".
	return cleanOptionToken(s, false)
}

func cleanOptionToken(s string, keepLastClause bool) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "，。；：！？、,.!?;: ")
	if keepLastClause {
		if idx := strings.LastIndexAny(s, "，,。；;"); idx >= 0 {
			s = strings.TrimSpace(s[idx+1:])
		}
	} else if idx := strings.IndexAny(s, "，,。；;"); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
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

// optionQueries builds the deterministic 2-query compare plan for one option.
// Every query is asymmetric: the first spells out the failure mechanism that
// makes the buyer switch back to the other side ("换回"), the second searches a
// different regret angle (answer-driven when the user answered).
func optionQueries(option, other PlanOption, answers []model.ClarifyAnswer, index int) []string {
	base := strings.TrimSpace(option.Expanded)
	if base == "" {
		base = option.Label
	}
	otherLabel := strings.TrimSpace(other.Label)
	if otherLabel == "" {
		otherLabel = "另一边"
	}
	primary := optionFailureMechanism(option)
	switchQuery := cleanPlanQuery(base + " " + primary + " 换回 " + otherLabel)
	if switchQuery == "" {
		switchQuery = cleanPlanQuery(base + " 后悔 换回 " + otherLabel)
	}

	secondary := optionSecondaryMechanism(option)
	if facets := answerRiskFacets(answers); len(facets) > 0 {
		secondary = facets[index%len(facets)]
	}
	secondQuery := cleanPlanQuery(base + " " + secondary + " 后悔")
	if secondQuery == "" {
		secondQuery = cleanPlanQuery(base + " 长期使用 吐槽")
	}
	return []string{switchQuery, secondQuery}
}

// optionFailureMechanism is the deterministic "why I switched back" risk for
// the two dominant GPU options; other compare labels get a neutral regret axis.
func optionFailureMechanism(option PlanOption) string {
	lower := strings.ToLower(option.Label + " " + option.Expanded)
	switch {
	case containsAny(lower, []string{"a卡", "a 卡", "amd", "radeon"}):
		return "掉驱动"
	case containsAny(lower, []string{"n卡", "n 卡", "nvidia", "英伟达", "rtx"}):
		return "显存不够"
	default:
		return "长期使用"
	}
}

func optionSecondaryMechanism(option PlanOption) string {
	lower := strings.ToLower(option.Label + " " + option.Expanded)
	switch {
	case containsAny(lower, []string{"a卡", "a 卡", "amd", "radeon"}):
		return "光追 画质"
	case containsAny(lower, []string{"n卡", "n 卡", "nvidia", "英伟达", "rtx"}):
		return "供电 返厂"
	default:
		return "长期使用"
	}
}

// buildBuyQueries is the deterministic answer-driven buy plan. It keeps 3
// queries: one per risk the user already acknowledged, then category-aware
// defaults for the remaining angles.
func buildBuyQueries(decisionText, core string, facets []string) []string {
	out := make([]string, 0, 3)
	seen := map[string]bool{}
	appendUnique := func(query string) {
		query = cleanPlanQuery(query)
		if query == "" || seen[query] || len(out) >= 3 {
			return
		}
		seen[query] = true
		out = append(out, query)
	}
	regretWords := []string{"后悔", "劝退", "吐槽"}
	for index, facet := range facets {
		appendUnique(core + " " + facet + " " + regretWords[index%len(regretWords)])
	}
	for _, query := range defaultBuyQueries(decisionText, core) {
		appendUnique(query)
	}
	return out
}

// defaultBuyQueries is the no-answer fallback per decision type. Cars and other
// large-ticket decisions lead with the hard constraints (charging/space/money),
// small consumer purchases lead with idle/maintenance pain.
func defaultBuyQueries(decisionText, core string) []string {
	switch {
	case plannerIsCarDecision(decisionText):
		return []string{
			core + " 充电 续航 后悔",
			core + " 后排 空间 后悔",
			core + " 分期 月供 后悔",
		}
	case plannerIsLargeTicketStudy(decisionText):
		return []string{
			core + " 学费 回报 后悔",
			core + " 脱产 时间 后悔",
			core + " 分期 压力 吐槽",
		}
	case classifyDecision(decisionText) == categoryHousing:
		return []string{
			core + " 月供 压力 后悔",
			core + " 通勤 后悔 吐槽",
			core + " 转手 折价 吐槽",
		}
	case classifyDecision(decisionText) == categoryPurchase:
		return []string{
			core + " 吃灰 闲置 后悔",
			core + " 维护 清理 吐槽",
			core + " 返厂 退货 后悔",
		}
	default:
		return []string{
			core + " 后悔 劝退",
			core + " 长期 吐槽 后悔",
			core + " 真实体验 后悔",
		}
	}
}

// plannerIsCarDecision detects a car (especially an EV) decision around model
// names such as 小米SU7 that are not in the generic product dictionary.
func plannerIsCarDecision(text string) bool {
	lower := strings.ToLower(text)
	return containsAny(lower, []string{
		"汽车", "新能源车", "纯电", "增程", "插混", "suv", "轿车", "提车", "试驾",
		"买车", "换车", "车贷", "油车", "新车", "充电桩", "私桩", "家充",
		"小米su7", "su7", "model y", "model 3",
		"比亚迪", "特斯拉", "蔚来", "小鹏", "理想l", "问界", "极氪", "领克",
		"智界", "深蓝", "零跑", "哪吒", "汉ev", "海豹",
	})
}

// plannerIsLargeTicketStudy separates expensive overseas/training/elective
// decisions (must ask cash capacity) from ordinary 读研/考研 (must ask the
// three-year bottom line).
func plannerIsLargeTicketStudy(text string) bool {
	lower := strings.ToLower(text)
	if !containsAny(lower, []string{"留学", "海外", "mba", "emba", "培训", "报班", "课程", "择校", "进修", "游学", "硕士", "本科", "国际学校"}) {
		return false
	}
	return containsAny(lower, []string{"万", "学费", "总花费", "预算", "贷款", "积蓄", "脱产", "出国"}) ||
		containsAny(lower, []string{"留学", "海外", "mba", "emba", "国际学校", "择校"})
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
		for index, option := range in.Options {
			label := clampText(option.Label, 12)
			expanded := clampText(option.Expanded, 30)
			if label == "" || label == "其他" || label == "都行" {
				continue
			}
			if expanded == "" {
				expanded = label
			}
			view := PlanOption{Label: label, Expanded: expanded}
			other := otherPlanOption(in.Options, index)
			queries := cleanPlanQueries(option.Queries, 2)
			if len(queries) < 2 {
				for _, fallbackQuery := range optionQueries(view, other, answers, len(plan.Options)) {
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
			queries = normalizeCompareQueries(queries, view, other)
			queries = ensureAsymmetricQuery(queries, view, other)
			plan.Options = append(plan.Options, PlanOption{Label: label, Expanded: expanded, Queries: queries})
			if len(plan.Options) == 3 {
				break
			}
		}
		if len(plan.Options) < 2 {
			return fallbackPlan(decisionText, answers)
		}
		if plan.GlobalQuery == "" {
			plan.GlobalQuery = plan.CoreEntity + " 后悔 吐槽 真实体验"
		}
		return plan
	}
	plan.BuyQueries = cleanPlanQueries(in.BuyQueries, 3)
	if len(plan.BuyQueries) == 0 && len(in.Options) > 0 {
		plan.BuyQueries = cleanPlanQueries(in.Options[0].Queries, 3)
	}
	if len(plan.BuyQueries) == 0 {
		plan.BuyQueries = defaultBuyQueries(decisionText, plan.CoreEntity)
	}
	plan.BuyQueries = padBuyQueries(plan.BuyQueries, decisionText, plan.CoreEntity)
	// The LLM planner normally translates answers itself; a provider outage or a
	// lazy model must not throw the user's stated risks away.
	plan.BuyQueries = applyAnswerRiskFacets(plan.BuyQueries, plan.CoreEntity, answers)
	if plan.GlobalQuery == "" {
		plan.GlobalQuery = plan.CoreEntity + " 后悔 吐槽 真实体验"
	}
	return plan
}

// otherPlanOption returns the next valid compare side, used for the "换回"
// asymmetry query. Empty when the plan has no second usable option.
func otherPlanOption(options []PlanOption, index int) PlanOption {
	if len(options) < 2 {
		return PlanOption{}
	}
	for offset := 1; offset < len(options); offset++ {
		candidate := options[(index+offset)%len(options)]
		label := clampText(candidate.Label, 12)
		if label == "" || label == "其他" || label == "都行" {
			continue
		}
		expanded := clampText(candidate.Expanded, 30)
		if expanded == "" {
			expanded = label
		}
		return PlanOption{Label: label, Expanded: expanded}
	}
	return PlanOption{}
}

func padBuyQueries(queries []string, decisionText, core string) []string {
	out := append([]string(nil), queries...)
	if len(out) >= 3 {
		return out[:3]
	}
	seen := make(map[string]bool, len(out))
	for _, query := range out {
		seen[query] = true
	}
	for _, candidate := range defaultBuyQueries(decisionText, core) {
		query := cleanPlanQuery(candidate)
		if query == "" || seen[query] {
			continue
		}
		seen[query] = true
		out = append(out, query)
		if len(out) == 3 {
			break
		}
	}
	return out
}

// applyAnswerRiskFacets rewrites up to one buy query per clarified risk so the
// plan always carries the precise negative term the answer implies.
func applyAnswerRiskFacets(queries []string, core string, answers []model.ClarifyAnswer) []string {
	facets := answerRiskFacets(answers)
	if len(facets) == 0 {
		return queries
	}
	out := append([]string(nil), queries...)
	for index, facet := range facets {
		token := strings.Fields(facet)[0]
		if anyQueryContains(out, token) {
			continue
		}
		if len(out) == 0 {
			if query := cleanPlanQuery(core + " " + facet + " 后悔"); query != "" {
				out = append(out, query)
			}
			continue
		}
		target := index
		if target >= len(out) {
			target = len(out) - 1
		}
		replaced := cleanPlanQuery(core + " " + facet + " " + stripLeadingCore(out[target], core))
		if replaced == "" || !strings.Contains(replaced, token) {
			replaced = cleanPlanQuery(core + " " + facet + " 后悔")
		}
		if replaced != "" {
			out[target] = replaced
		}
	}
	return out
}

func anyQueryContains(queries []string, token string) bool {
	if strings.TrimSpace(token) == "" {
		return false
	}
	for _, query := range queries {
		if strings.Contains(query, token) {
			return true
		}
	}
	return false
}

// answerRiskFacets translates the user's clarify answers into short negative
// search terms. It deliberately skips answers that describe a satisfied
// condition ("全款轻松", "有私桩"), because they are not risks to search.
func answerRiskFacets(answers []model.ClarifyAnswer) []string {
	out := make([]string, 0, 3)
	seen := map[string]bool{}
	for _, answer := range answers {
		raw := strings.TrimSpace(answer.Extra)
		if raw == "" {
			raw = strings.TrimSpace(answer.Chip)
		}
		facet := riskFacetForAnswer(raw)
		if facet == "" || seen[facet] {
			continue
		}
		seen[facet] = true
		out = append(out, facet)
		if len(out) == 3 {
			break
		}
	}
	return out
}

var satisfiedAnswerWords = []string{
	"全款轻松", "全款", "不影响生活", "完全够", "够用", "有私桩", "有私人充电桩",
	"有充电桩", "私人充电桩", "家充", "固定车位", "确定定居", "已经达标", "可以脱产",
	"完全能接受", "每天都用", "每周几次", "不需要分期", "没有压力", "轻松拿下",
	"不常坐人", "基本自己开", "不常开",
}

type answerRiskRule struct {
	facet string
	words []string
}

// answerRiskRules is ordered: the first matching risk wins. It is heuristic
// world knowledge, not a user profile; it only chooses which regret term to
// search, never asserts a fact about the user.
var answerRiskRules = []answerRiskRule{
	{"没私桩 充电", []string{"没有私桩", "没私桩", "无私人充电桩", "不能装桩", "装不了充电桩", "小区不能装", "没有固定车位", "无固定车位", "公共充电", "只能公共充电", "公司充电", "单位充电"}},
	{"分期 月供", []string{"需要分期", "分期", "贷款", "月供", "大部分积蓄", "动用大部分积蓄", "掏空积蓄", "首付借", "借钱", "压力大", "吃力"}},
	{"后排 空间", []string{"后排", "空间", "一家五口", "一家四口", "坐满", "常坐人", "接送孩子", "有孩子", "带娃", "老人"}},
	{"续航 长途", []string{"续航", "长途", "高速", "跨城", "回老家", "自驾"}},
	{"通勤 频率", []string{"通勤", "每天开", "上下班"}},
	{"吃灰 闲置", []string{"吃灰", "闲置", "偶尔用", "很少用", "用得少", "大概率吃灰", "不用"}},
	{"维护 清理", []string{"维护", "清理", "保养", "耗材", "清洗", "洗基站", "缠毛", "掉毛", "长毛", "宠物", "猫", "狗"}},
	{"上下水 水箱", []string{"上下水", "接上下水", "水箱", "接水", "换水"}},
	{"门槛 地毯", []string{"门槛", "地毯", "台阶", "爬坡"}},
	{"游戏 光追", []string{"游戏", "光追", "3a", "gta", "渲染", "帧数", "画质"}},
	{"显存 训练", []string{"显存", "训练", "模型", "炼丹"}},
	{"电源 供电", []string{"电源", "功率", "供电", "机箱", "瓦"}},
	{"驱动 折腾", []string{"驱动", "cuda", "rocm", "兼容", "黑屏", "闪退"}},
	{"租房 搬家", []string{"租房", "搬家", "不能打孔", "不能安装"}},
	{"发售 跳票", []string{"未发售", "预售", "预购", "跳票", "发售", "前作"}},
	{"预算 超支", []string{"超支", "太贵", "价格", "预算"}},
}

func riskFacetForAnswer(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	lower := strings.ToLower(raw)
	if isSatisfiedAnswer(lower) {
		return ""
	}
	for _, rule := range answerRiskRules {
		if containsAny(lower, rule.words) {
			return rule.facet
		}
	}
	return cleanFacet(raw)
}

// isSatisfiedAnswer recognizes answers that describe a satisfied condition. A
// positive phrase inside a negation ("没有私桩") is not satisfaction, so the
// short window before the phrase is checked for a negation.
func isSatisfiedAnswer(lower string) bool {
	for _, phrase := range satisfiedAnswerWords {
		index := strings.Index(lower, phrase)
		if index < 0 {
			continue
		}
		if index > 0 && beforeHasNegation(lower[:index]) {
			continue
		}
		return true
	}
	return false
}

func beforeHasNegation(s string) bool {
	runes := []rune(s)
	if len(runes) > 4 {
		runes = runes[len(runes)-4:]
	}
	return strings.ContainsAny(string(runes), "没无不必非缺")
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

// compareTradeWords are transactional/resale facets that pull price news, used
// listings and "how to sell" posts instead of the option's own failure story.
// They may not appear in a compare option's primary (first dispatched) query.
var compareTradeWords = []string{
	"折价", "出二手", "二手", "转卖", "转手", "掉价", "保值", "溢价", "价格", "回收",
}

// optionFailureAxes splits one compare option's failure story into the primary
// hardware mechanism and a different secondary mechanism. The two axes are
// deliberately distinct so a plan cannot satisfy the mechanism contract with one
// token and leave the other query on a transactional facet.
type optionFailureAxes struct {
	primaryTokens   []string
	primaryPhrase   string
	secondaryTokens []string
	secondaryPhrase string
	tertiaryTokens  []string
	tertiaryPhrase  string
}

func optionFailureAxesFor(option PlanOption) optionFailureAxes {
	lower := strings.ToLower(option.Label + " " + option.Expanded)
	switch {
	case containsAny(lower, []string{"a卡", "a 卡", "amd", "radeon"}):
		return optionFailureAxes{
			primaryTokens:   []string{"掉驱动", "驱动", "黑屏", "花屏", "闪退"},
			primaryPhrase:   "掉驱动 黑屏 后悔",
			secondaryTokens: []string{"光追", "画质", "fsr", "掉帧"},
			secondaryPhrase: "光追 画质 FSR 后悔",
			tertiaryTokens:  []string{"返修", "售后", "扯皮", "换新", "维修"},
			tertiaryPhrase:  "驱动 返修 售后 后悔",
		}
	case containsAny(lower, []string{"n卡", "n 卡", "nvidia", "英伟达", "rtx"}):
		return optionFailureAxes{
			primaryTokens:   []string{"显存", "爆显存", "显存不足"},
			primaryPhrase:   "显存不够 爆显存 后悔",
			secondaryTokens: []string{"供电", "烧接口", "返厂", "12vhpwr", "电源", "接口"},
			secondaryPhrase: "供电 烧接口 返厂 后悔",
			tertiaryTokens:  []string{"返修", "售后", "扯皮", "换新", "维修"},
			tertiaryPhrase:  "烧接口 售后 扯皮 后悔",
		}
	default:
		return optionFailureAxes{}
	}
}

// gapQueryForOption returns one query for a missing compare side that is a
// different angle from every query the first pass already dispatched. It returns
// "" when no genuinely new query exists: spending a duplicate query and calling
// it a gap round is worse than skipping it.
func gapQueryForOption(plan QueryPlan, option PlanOption) string {
	dispatched := map[string]bool{}
	for _, query := range plan.queries() {
		dispatched[strings.ToLower(strings.TrimSpace(query.Query))] = true
	}
	axes := optionFailureAxesFor(option)
	candidates := make([]string, 0, 4)
	label := strings.TrimSpace(option.Label)
	expanded := strings.TrimSpace(option.Expanded)
	if expanded == "" {
		expanded = label
	}
	for _, phrase := range []string{axes.tertiaryPhrase, axes.secondaryPhrase, axes.primaryPhrase} {
		if phrase == "" {
			continue
		}
		// Prefer the short user-style label for retrieval; fall back to the
		// expanded jargon when the label is empty.
		base := label
		if base == "" {
			base = expanded
		}
		candidates = append(candidates, cleanPlanQuery(base+" "+phrase))
	}
	if len(candidates) == 0 {
		if label == "" {
			return ""
		}
		candidates = append(candidates, cleanPlanQuery(label+" 后悔 踩坑 真实体验"))
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if dispatched[strings.ToLower(strings.TrimSpace(candidate))] {
			continue
		}
		return candidate
	}
	return ""
}

// normalizeCompareQueries enforces the v0.6 compare query contract
// deterministically (not by prompt): the first dispatched query is the option's
// own primary hard flaw, free of the other option and of resale/price words; the
// second query carries a different secondary mechanism and the asymmetric
// "换回另一边" angle. This fixes the 21:12 acceptance plan
// "显存不够 换回 A卡" + "折价 出二手 后悔", whose N卡 side retrieved switch
// tutorials and price news but no N卡 regret.
func normalizeCompareQueries(queries []string, option, other PlanOption) []string {
	axes := optionFailureAxesFor(option)
	if axes.primaryPhrase == "" {
		return queries
	}
	expanded := strings.TrimSpace(option.Expanded)
	if expanded == "" {
		expanded = strings.TrimSpace(option.Label)
	}
	if expanded == "" {
		return queries
	}
	out := append([]string(nil), queries...)
	if len(out) == 0 {
		out = append(out, cleanPlanQuery(expanded+" "+axes.primaryPhrase))
	}
	otherLabel := strings.TrimSpace(other.Label)

	primaryIndex := -1
	for index, query := range out {
		if compareQueryHasPrimary(query, axes, other) {
			primaryIndex = index
			break
		}
	}
	if primaryIndex < 0 {
		target := weakestCompareQueryIndex(out, -1, other, axes)
		if target < 0 {
			target = len(out) - 1
		}
		out[target] = cleanPlanQuery(expanded + " " + axes.primaryPhrase)
		primaryIndex = target
	}
	// A primary candidate that still names the other option or a resale facet is
	// not an own-side hard flaw: replace it with the deterministic primary.
	if !compareQueryHasPrimary(out[primaryIndex], axes, other) {
		out[primaryIndex] = cleanPlanQuery(expanded + " " + axes.primaryPhrase)
	}

	secondaryIndex := -1
	for index, query := range out {
		if index == primaryIndex {
			continue
		}
		if containsAny(strings.ToLower(query), axes.secondaryTokens) &&
			!containsAny(strings.ToLower(query), compareTradeWords) {
			secondaryIndex = index
			break
		}
	}
	if secondaryIndex < 0 {
		target := weakestCompareQueryIndex(out, primaryIndex, other, axes)
		if target < 0 {
			// Only one query survived: keep the primary only and let
			// ensureAsymmetricQuery add the switch-back angle afterwards.
			if len(out) == 1 {
				return out
			}
			target = 0
			if target == primaryIndex {
				target = len(out) - 1
			}
		}
		query := expanded + " " + axes.secondaryPhrase
		if otherLabel != "" {
			query += " 换回 " + otherLabel
		}
		out[target] = cleanPlanQuery(query)
		secondaryIndex = target
	}

	// Keep at least one "换回另一边" query even when the model already supplied
	// clean primary/secondary queries without it.
	if otherLabel != "" && secondaryIndex >= 0 && !containsSwitchBack(out[secondaryIndex], other) {
		out[secondaryIndex] = cleanPlanQuery(out[secondaryIndex] + " 换回 " + otherLabel)
	}

	// The first dispatched query must be the precise own-side angle.
	if primaryIndex != 0 {
		out[0], out[primaryIndex] = out[primaryIndex], out[0]
	}
	if len(out) > 2 {
		out = out[:2]
	}
	return out
}

func compareQueryHasPrimary(query string, axes optionFailureAxes, other PlanOption) bool {
	lower := strings.ToLower(strings.TrimSpace(query))
	if lower == "" {
		return false
	}
	if !containsAny(lower, axes.primaryTokens) {
		return false
	}
	if containsAny(lower, compareTradeWords) {
		return false
	}
	if containsSwitchBack(lower, other) {
		return false
	}
	// Naming the other option inside the primary query is exactly what turned
	// "N卡 显存不够 换回 A卡" into A卡 switch tutorials.
	for _, needle := range []string{other.Label, other.Expanded} {
		needle = strings.ToLower(strings.TrimSpace(needle))
		if needle != "" && strings.Contains(lower, needle) {
			return false
		}
	}
	for _, token := range optionTokens(other) {
		if token != "" && strings.Contains(lower, strings.ToLower(token)) {
			return false
		}
	}
	return true
}

func containsSwitchBack(query string, other PlanOption) bool {
	lower := strings.ToLower(strings.TrimSpace(query))
	if !strings.Contains(lower, "换回") {
		return false
	}
	label := strings.ToLower(strings.TrimSpace(other.Label))
	if label == "" {
		return true
	}
	if strings.Contains(lower, label) {
		return true
	}
	for _, token := range optionTokens(other) {
		if token != "" && strings.Contains(lower, strings.ToLower(token)) {
			return true
		}
	}
	return false
}

// weakestCompareQueryIndex picks the transaction-contaminated query first, then
// one that names the other option / switches back, then one with no mechanism
// token at all, then the last query that is not the primary.
func weakestCompareQueryIndex(queries []string, primaryIndex int, other PlanOption, axes optionFailureAxes) int {
	best := -1
	bestScore := 1 << 30
	for index, query := range queries {
		if index == primaryIndex {
			continue
		}
		lower := strings.ToLower(strings.TrimSpace(query))
		score := 3
		switch {
		case containsAny(lower, compareTradeWords):
			score = 0
		case containsSwitchBack(lower, other) || compareQueryNamesOther(lower, other):
			score = 1
		case !containsAny(lower, axes.primaryTokens) && !containsAny(lower, axes.secondaryTokens):
			score = 2
		}
		if score <= bestScore {
			best = index
			bestScore = score
		}
	}
	return best
}

func compareQueryNamesOther(query string, other PlanOption) bool {
	lower := strings.ToLower(query)
	for _, needle := range []string{other.Label, other.Expanded} {
		needle = strings.ToLower(strings.TrimSpace(needle))
		if needle != "" && strings.Contains(lower, needle) {
			return true
		}
	}
	for _, token := range optionTokens(other) {
		if token != "" && strings.Contains(lower, strings.ToLower(token)) {
			return true
		}
	}
	return false
}

// ensureAsymmetricQuery guarantees every compare option carries at least one
// "换回另一边" query. The LLM normally writes it itself; this keeps the
// asymmetric A-vs-B contract when it does not.
func ensureAsymmetricQuery(queries []string, option, other PlanOption) []string {
	otherLabel := strings.TrimSpace(other.Label)
	if otherLabel == "" {
		return queries
	}
	for _, query := range queries {
		if strings.Contains(query, "换回") && optionMentionedIn(query, other) {
			return queries
		}
	}
	out := append([]string(nil), queries...)
	for index := range out {
		candidate := cleanPlanQuery(out[index] + " 换回 " + otherLabel)
		if candidate == "" || !strings.Contains(candidate, "换回") {
			continue
		}
		if strings.Contains(strings.ToLower(candidate), strings.ToLower(otherLabel)) || optionMentionedIn(candidate, other) {
			out[index] = candidate
			return out
		}
	}
	base := strings.TrimSpace(option.Expanded)
	if base == "" {
		base = option.Label
	}
	candidate := cleanPlanQuery(base + " 后悔 换回 " + otherLabel)
	if candidate == "" {
		return queries
	}
	if len(out) == 0 {
		return []string{candidate}
	}
	out[0] = candidate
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

// plannerPoisonTerms are shopping-guide/avoid-list words that turn a reverse
// search into a "how to buy" feed. They are replaced with a regret term instead
// of being deleted so the query keeps a negative angle.
var plannerPoisonReplacements = []struct {
	old string
	new string
}{
	{"避坑", "后悔"},
	{"踩坑", "吐槽"},
	{"攻略", "吐槽"},
	{"实录", "吐槽"},
}

// plannerTimingBiasTerms bias retrieval toward buying the newest model and must
// never enter a plan query.
var plannerTimingBiasTerms = []string{
	"最新款", "最新型号", "等新款", "等不等新款", "什么时候买", "什么时候入手",
	"何时买", "何时入手", "买哪款", "买哪款配置", "哪款配置",
}

func cleanPlanQuery(raw string) string {
	query := sanitizeQueryCore(raw)
	for _, replacement := range plannerPoisonReplacements {
		query = strings.ReplaceAll(query, replacement.old, replacement.new)
	}
	for _, term := range plannerTimingBiasTerms {
		query = strings.ReplaceAll(query, term, " ")
	}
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
	return core + " 后悔 劝退 吐槽"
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

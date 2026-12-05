package engine

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type decisionCategory int

const (
	categoryGeneral decisionCategory = iota
	categoryPurchase
	categoryCareer
	categoryEducation
	categoryHousing
	categoryBusiness
	categoryRelationship
)

var urlInTextRE = regexp.MustCompile(`https?://[^\s<>"'，。；！？、）】》]+`)

var categoryKeywords = []struct {
	category decisionCategory
	words    []string
}{
	{categoryRelationship, []string{"结婚", "离婚", "分手", "复合", "同居", "生娃", "生育", "彩礼", "伴侣", "恋爱"}},
	{categoryHousing, []string{"买房", "卖房", "租房", "搬家", "定居", "落户", "装修", "通勤", "城市", "房子"}},
	{categoryEducation, []string{"读研", "考研", "留学", "读博", "申硕", "进修", "报班", "培训", "证书", "专业", "学校", "大学", "课程"}},
	{categoryCareer, []string{"辞职", "跳槽", "offer", "工作", "转行", "裸辞", "考公", "编制", "入职", "离职", "加班", "远程"}},
	{categoryBusiness, []string{"创业", "开店", "副业", "投资", "理财", "基金", "股票", "加盟", "生意", "合伙", "项目"}},
	{categoryPurchase, []string{"买", "购", "入手", "值不值", "换新", "预算", "型号", "家电", "手机", "电脑", "相机", "车", "机器人", "咖啡机", "耳机", "显示器", "家具", "跑鞋"}},
}

func classifyDecision(text string) decisionCategory {
	lower := strings.ToLower(text)
	for _, entry := range categoryKeywords {
		for _, word := range entry.words {
			if strings.Contains(lower, word) {
				return entry.category
			}
		}
	}
	return categoryGeneral
}

var politePrefixes = []string{
	"我想问一下", "我想问问", "我想问", "想问一下", "想问", "请问一下", "请问",
	"求建议", "求问", "求助", "大家觉得", "帮我看看", "帮我",
	"想请教", "请教",
}

var intentPrefixes = []string{
	"我想", "准备", "打算", "在考虑", "考虑", "最近", "纠结", "想",
}

var modalPrefixes = []string{
	"要不要", "该不该", "是否应该", "是否值得", "值不值得", "值不值",
	"应不应该", "可不可以", "能不能", "是否会", "是否",
}

var verbPrefixes = []string{
	"购买", "入手", "参加", "报名", "买", "换", "选", "报", "去", "做", "搞", "弄",
}

var measurePrefixes = []string{
	"一台", "一个", "一款", "一辆", "一套", "一双", "一部", "一件", "一份",
	"一只", "一条", "一次", "一门", "一张", "一瓶", "一盒", "一箱", "一节", "一支", "一把",
}

// marketingPrefixes are adjectives buyers put before a product noun. They are
// removed before a fallback topic is built ("全能扫地机器人" -> "扫地机器人").
var marketingPrefixes = []string{
	"全能", "高端", "平价", "入门", "旗舰", "最新", "大容量", "家用", "智能", "便携", "专业", "全自动",
}

var topicSuffixes = []string{
	"还来得及", "来得及", "值得吗", "值不值", "合适吗", "怎么办", "怎么选", "如何选",
	"好不好", "怎么样", "如何", "吗", "呢", "啊", "吧", "呀", "么",
}

// productFamilies maps the many ways a product is written to one stable topic
// noun. The canonical form is what reverse queries and relevance checks use;
// without this, a budget clause such as "4000元预算" became the topic and the
// search filled up with air conditioners.
var productFamilies = []struct {
	canonical string
	aliases   []string
}{
	{"扫地机器人", []string{"扫地机器人", "扫拖机器人", "扫拖一体机", "扫地拖地机器人", "机器人吸尘器", "扫地机", "扫拖一体"}},
	{"吸尘器", []string{"吸尘器", "手持吸尘器", "无线吸尘器"}},
	{"洗地机", []string{"洗地机", "拖地机"}},
	{"空调", []string{"中央空调", "空调扇", "空调"}},
	{"冰箱", []string{"冰箱"}},
	{"洗衣机", []string{"洗衣机"}},
	{"烘干机", []string{"烘干机"}},
	{"洗碗机", []string{"洗碗机"}},
	{"电视", []string{"电视机", "电视"}},
	{"投影仪", []string{"投影仪", "投影机"}},
	{"热水器", []string{"热水器"}},
	{"微波炉", []string{"微波炉"}},
	{"烤箱", []string{"烤箱"}},
	{"空气净化器", []string{"空气净化器", "净化器"}},
	{"新风机", []string{"新风机"}},
	{"加湿器", []string{"加湿器"}},
	{"除湿机", []string{"除湿机"}},
	{"风扇", []string{"电风扇", "风扇"}},
	{"取暖器", []string{"取暖器", "电暖器"}},
	{"咖啡机", []string{"咖啡机"}},
	{"显示器", []string{"显示器"}},
	// GPU decisions often contain no generic product noun: "RTX 5070 还是
	// A 卡" only names the models. Without this family the topic fell back to
	// "这个决定", which disabled the relevance gate and let unrelated high-vote
	// regret posts become evidence.
	{"显卡", []string{
		"独立显卡", "显卡", "n卡", "n 卡", "a卡", "a 卡", "rtx", "gtx", "gpu",
		"rtx 5090", "rtx5090", "rtx 5080", "rtx5080", "rtx 5070", "rtx5070",
		"rtx 5060", "rtx5060", "rtx 4090", "rtx4090", "rtx 4080", "rtx4080",
		"rtx 4070", "rtx4070", "rtx 4060", "rtx4060",
		"rx 9070", "rx9070", "rx 7900", "rx7900", "rx 7800", "rx7800",
	}},
	{"笔记本电脑", []string{"笔记本电脑", "笔记本"}},
	{"手机", []string{"手机"}},
	{"相机", []string{"微单", "单反", "相机"}},
	{"耳机", []string{"耳机"}},
	{"音箱", []string{"音箱", "音响"}},
	{"平板电脑", []string{"平板电脑", "平板"}},
	{"智能手表", []string{"智能手表", "手表"}},
	{"跑鞋", []string{"跑鞋"}},
	{"汽车", []string{"新能源车", "汽车", "轿车", "SUV"}},
	{"电动车", []string{"电动车", "电瓶车"}},
	{"自行车", []string{"自行车"}},
	{"婴儿车", []string{"婴儿车"}},
	{"沙发", []string{"沙发"}},
	{"床垫", []string{"床垫"}},
	{"衣柜", []string{"衣柜"}},
	{"餐桌", []string{"餐桌"}},
	{"椅子", []string{"椅子", "电竞椅", "人体工学椅"}},
	{"净水器", []string{"净水器"}},
	{"油烟机", []string{"油烟机"}},
	{"燃气灶", []string{"燃气灶"}},
	{"按摩椅", []string{"按摩椅"}},
	{"键盘", []string{"机械键盘", "键盘"}},
	{"鼠标", []string{"鼠标"}},
	{"路由器", []string{"路由器"}},
	{"NAS", []string{"NAS", "nas"}},
	{"打印机", []string{"打印机"}},
}

type productTerm struct {
	term      string
	canonical string
}

var productTerms = buildProductTerms()

func buildProductTerms() []productTerm {
	var terms []productTerm
	for _, family := range productFamilies {
		for _, alias := range family.aliases {
			terms = append(terms, productTerm{term: strings.ToLower(alias), canonical: family.canonical})
		}
	}
	sort.SliceStable(terms, func(i, j int) bool {
		left, right := len([]rune(terms[i].term)), len([]rune(terms[j].term))
		if left != right {
			return left > right
		}
		return terms[i].term < terms[j].term
	})
	return terms
}

// canonicalProductIn finds the earliest product mention, preferring the longest
// alias at the same position ("扫地机器人" over "扫地机").
func canonicalProductIn(text string) (string, bool) {
	lower := strings.ToLower(text)
	bestPos := -1
	bestLen := 0
	best := ""
	for _, term := range productTerms {
		idx := strings.Index(lower, term.term)
		if idx < 0 {
			continue
		}
		termLen := len([]rune(term.term))
		if bestPos < 0 || idx < bestPos || (idx == bestPos && termLen > bestLen) {
			bestPos = idx
			bestLen = termLen
			best = term.canonical
		}
	}
	return best, best != ""
}

func productFamilyFor(topic string) (string, []string, bool) {
	topic = strings.ToLower(strings.TrimSpace(topic))
	if topic == "" {
		return "", nil, false
	}
	for _, family := range productFamilies {
		if strings.ToLower(family.canonical) == topic {
			return family.canonical, family.aliases, true
		}
		for _, alias := range family.aliases {
			if strings.ToLower(alias) == topic {
				return family.canonical, family.aliases, true
			}
		}
	}
	return "", nil, false
}

func topicAliases(topic string) []string {
	if canonical, aliases, ok := productFamilyFor(topic); ok {
		out := make([]string, 0, len(aliases)+1)
		out = append(out, strings.ToLower(canonical))
		for _, alias := range aliases {
			out = append(out, strings.ToLower(alias))
		}
		return out
	}
	return []string{strings.ToLower(strings.TrimSpace(topic))}
}

func topicIsProduct(topic string) bool {
	_, _, ok := productFamilyFor(topic)
	return ok
}

// textMatchesTopic is the relevance gate. Product topics require an explicit
// product alias in the title/summary/content; bigram overlap such as "机器"
// alone must never let an air-conditioner card through. Non-product topics may
// use a two-thirds bigram overlap.
func textMatchesTopic(text, topic string) bool {
	haystack := strings.ToLower(text)
	topic = strings.TrimSpace(topic)
	if topic == "" {
		return false
	}
	for _, alias := range topicAliases(topic) {
		if alias != "" && strings.Contains(haystack, alias) {
			return true
		}
	}
	if topicIsProduct(topic) {
		return false
	}
	if strings.Contains(haystack, strings.ToLower(topic)) {
		return true
	}
	bigrams := topicBigrams(topic)
	if len(bigrams) == 0 {
		return false
	}
	matched := 0
	for _, bigram := range bigrams {
		if strings.Contains(haystack, strings.ToLower(bigram)) {
			matched++
		}
	}
	required := (len(bigrams)*2 + 2) / 3
	if required < 2 {
		required = 2
	}
	return matched >= required
}

// deriveTopic turns a free-form decision sentence into the short topic used for
// feedback lookup and search queries. Product decisions resolve to the stable
// product noun (扫地机器人), never to an adjacent budget/context clause.
func deriveTopic(text string) string {
	text = urlInTextRE.ReplaceAllString(text, " ")
	text = strings.TrimSpace(text)
	if text == "" {
		return "这个决定"
	}

	category := classifyDecision(text)
	purchaseIntent := containsAny(text, []string{
		"买", "购买", "入手", "预算", "值不值", "值得买", "换新", "想要", "想买", "选",
	})
	if canonical, ok := canonicalProductIn(text); ok {
		// A GPU comparison is a purchase decision even without words such as
		// "买/预算": "N 卡还是 A 卡，主要玩 GTA6" still needs the GPU topic so
		// the relevance gate rejects unrelated regret posts.
		if canonical == "显卡" {
			return canonical
		}
		if category == categoryPurchase || (category == categoryGeneral && purchaseIntent) {
			if !isTechDecision(text) || purchaseIntent {
				return canonical
			}
		}
	}

	clauses := splitTopicClauses(text)
	best := ""
	bestScore := -1 << 30
	for _, clause := range clauses {
		cleaned := cleanTopicClause(clause)
		if cleaned == "" {
			continue
		}
		score := topicClauseScore(cleaned)
		if score > bestScore {
			bestScore = score
			best = cleaned
		}
	}
	best = strings.Trim(best, " \t\r\n，。；：、,.!?;:“”\"'《》()（）")
	best = strings.Join(strings.Fields(best), " ")
	if best == "" || !isUsefulTopic(best) {
		return "这个决定"
	}
	return truncateRunes(best, 28)
}

func isUsefulTopic(topic string) bool {
	if _, ok := canonicalProductIn(topic); ok {
		return true
	}
	if containsAny(topic, topicDecisionNouns) || containsAny(topic, topicProductHints) {
		return true
	}
	if containsASCIIDigit(topic) || containsAny(topic, topicBudgetNoise) {
		return false
	}
	return len([]rune(topic)) >= 2
}

func splitTopicClauses(text string) []string {
	raw := strings.FieldsFunc(text, func(r rune) bool {
		switch r {
		case '，', ',', '。', '！', '？', '!', '?', '；', ';', '\n':
			return true
		default:
			return false
		}
	})
	out := make([]string, 0, len(raw))
	for _, clause := range raw {
		clause = strings.TrimSpace(clause)
		if clause != "" {
			out = append(out, clause)
		}
	}
	if len(out) == 0 {
		return []string{strings.TrimSpace(text)}
	}
	return out
}

func cleanTopicClause(clause string) string {
	clause = strings.TrimSpace(clause)
	clause = stripPrefixLoop(clause, politePrefixes)
	clause = stripPrefixLoop(clause, intentPrefixes)
	clause = stripPrefixLoop(clause, modalPrefixes)
	clause = stripPrefixLoop(clause, verbPrefixes)
	clause = stripPrefixLoop(clause, measurePrefixes)
	clause = stripPrefixLoop(clause, marketingPrefixes)
	clause = stripSuffixLoop(clause, topicSuffixes)
	return strings.TrimSpace(clause)
}

var topicDecisionNouns = []string{
	"辞职", "跳槽", "读研", "考研", "留学", "读博", "买房", "卖房", "租房",
	"搬家", "定居", "落户", "装修", "结婚", "离婚", "分手", "生娃", "创业",
	"开店", "副业", "投资", "理财", "转行", "考公", "工作", "offer", "城市",
}

var topicBudgetNoise = []string{
	"预算", "价格", "元", "块钱", "家里", "有猫", "有狗", "岁",
	"月薪", "年薪", "存款", "首付", "工资",
}

func topicClauseScore(clause string) int {
	score := 0
	_, hasProduct := canonicalProductIn(clause)
	if hasProduct {
		score += 100
	}
	if containsAny(clause, topicProductHints) {
		score += 30
	}
	hasDecisionNoun := containsAny(clause, topicDecisionNouns)
	if hasDecisionNoun {
		score += 40
	}
	if !hasProduct && !hasDecisionNoun {
		if containsAny(clause, topicBudgetNoise) {
			score -= 50
		}
		if containsASCIIDigit(clause) {
			score -= 20
		}
	}
	length := len([]rune(clause))
	switch {
	case length >= 2 && length <= 28:
		score += 10
	case length > 28:
		score += 2
	}
	return score
}

var topicProductHints = []string{
	"机", "器", "仪", "车", "房", "课", "班", "鞋", "包", "表", "电脑", "手机",
	"家电", "家具", "设备", "工具", "课程", "服务",
}

func stripPrefixLoop(s string, prefixes []string) string {
	for pass := 0; pass < 4; pass++ {
		changed := false
		for _, prefix := range prefixes {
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

func stripSuffixLoop(s string, suffixes []string) string {
	for pass := 0; pass < 3; pass++ {
		changed := false
		for _, suffix := range suffixes {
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

var genericAnswerChips = map[string]bool{
	"其他": true, "其它": true, "看情况": true, "都可以": true, "无所谓": true,
	"随便": true, "不确定": true, "不知道": true, "还没想好": true, "不适用": true,
	"没有": true, "无": true, "是的": true, "不是": true, "对": true, "否": true,
}

// answerFacets extracts at most two short, non-generic answer fragments that
// make the reverse queries specific to this user. The model-typed version lives
// in search.go; this helper only cleans a single fragment.
func cleanFacet(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "，。；：、,.!?;:“”\"'《》()（）")
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return ""
	}
	if genericAnswerChips[s] || isNoisyFacet(s) {
		return ""
	}
	if len([]rune(s)) > 14 {
		s = truncateRunes(s, 14)
	}
	if len([]rune(s)) < 2 {
		return ""
	}
	return s
}

// isNoisyFacet keeps budget/quantity answers out of the reverse query. A query
// like "扫地机器人 4000元预算 后悔 踩坑" pulls shopping and air-conditioner
// content; the user's budget is already represented in the decision text.
func isNoisyFacet(s string) bool {
	if containsASCIIDigit(s) {
		return true
	}
	return containsAny(s, []string{"预算", "价格", "月薪", "年薪", "存款", "首付"})
}

func containsASCIIDigit(s string) bool {
	for _, r := range s {
		if r >= '0' && r <= '9' {
			return true
		}
	}
	return false
}

func buildZhihuQueries(topic string, facets []string) []string {
	core := strings.TrimSpace(topic)
	if len(facets) > 0 {
		core = strings.TrimSpace(core + " " + strings.Join(facets, " "))
	}
	core = clampText(core, 60)
	queries := []string{
		core + " 后悔 踩坑",
		core + " 缺点 劝退 真实体验",
		core + " 闲置 维护成本 翻车",
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(queries))
	for _, q := range queries {
		q = strings.Join(strings.Fields(q), " ")
		if q == "" || seen[q] {
			continue
		}
		seen[q] = true
		out = append(out, truncateRunes(q, 100))
	}
	return out
}

func globalQuery(topic string, category decisionCategory, now time.Time) string {
	years := "2025 2026"
	if year := now.Year(); year != 2025 && year != 2026 {
		years = fmt.Sprintf("2025 2026 %d", year)
	}
	switch category {
	case categoryPurchase, categoryHousing, categoryBusiness:
		return clampText(topic+" 价格 政策 "+years, 100)
	default:
		return clampText(topic+" 政策 补贴 "+years, 100)
	}
}

func githubQuery(topic string) string {
	return clampText(topic+" github", 100)
}

var techChineseTokens = []string{
	"编程", "代码", "开发", "程序员", "框架", "开源", "部署", "数据库", "后端", "前端",
	"算法", "大模型", "机器学习", "服务器", "云服务", "芯片", "显卡", "运维", "接口",
}

var techLatinTokens = []string{
	"github", "golang", "python", "java", "react", "vue", "kubernetes", "k8s",
	"docker", "api", "sdk", "sql", "nosql", "linux", "nas", "gpu", "ai",
}

func isTechDecision(text string) bool {
	lower := strings.ToLower(text)
	for _, token := range techChineseTokens {
		if strings.Contains(lower, token) {
			return true
		}
	}
	for _, token := range techLatinTokens {
		if containsLatinToken(lower, token) {
			return true
		}
	}
	return false
}

func containsLatinToken(text, token string) bool {
	for offset := 0; offset <= len(text)-len(token); {
		idx := strings.Index(text[offset:], token)
		if idx < 0 {
			return false
		}
		start := offset + idx
		end := start + len(token)
		beforeOK := start == 0 || !isLatinWordRune(lastRune(text[:start]))
		afterOK := end == len(text) || !isLatinWordRune(firstRune(text[end:]))
		if beforeOK && afterOK {
			return true
		}
		offset = start + 1
	}
	return false
}

func lastRune(s string) rune {
	r, _ := utf8.DecodeLastRuneInString(s)
	return r
}

func firstRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

func isLatinWordRune(r rune) bool {
	return r == '_' ||
		(r >= 'a' && r <= 'z') ||
		(r >= 'A' && r <= 'Z') ||
		(r >= '0' && r <= '9')
}

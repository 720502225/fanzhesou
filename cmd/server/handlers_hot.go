package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"fanzhesou/internal/model"
)

const (
	hotCacheTTL         = 30 * time.Minute
	hotDegradedCacheTTL = 5 * time.Minute

	// The v0.3 home pool is 4 personal decision categories + up to 3 pinned
	// real-feedback topics, optionally supplemented by a strictly filtered
	// hot_list. 5-8 cards keeps the section scannable on 1440 and 400 widths.
	hotPoolMin  = 5
	hotPoolMax  = 8
	hotPinsMax  = 3
	hotLiveMax  = 3
	hotSourceV4 = "hot-decisions:v4"
)

// hotItem mirrors model.HotDecision and adds the v0.3 `hint` alias next to the
// contract's `decision_hint`, so both the frozen contract and the new frontend
// field name resolve to the same curated lens.
type hotItem struct {
	model.HotDecision
	Hint string `json:"hint,omitempty"`
}

type hotResponse struct {
	Items        []hotItem `json:"items"`
	Cached       bool      `json:"cached"`
	OAuthEnabled bool      `json:"oauth_enabled"`
	Degraded     bool      `json:"degraded,omitempty"`
}

func newHotItem(id, title, rawURL, summary, kind, category, hint string) hotItem {
	item := model.HotDecision{
		ID:           id,
		Title:        title,
		URL:          rawURL,
		Summary:      summary,
		Kind:         kind,
		Category:     category,
		DecisionHint: hint,
	}
	return hotItem{HotDecision: item, Hint: hint}
}

// curatedPrompt is one hand-written personal decision prompt. It contains no
// statistics and no fabricated content; the URL is a real Zhihu search URL.
type curatedPrompt struct {
	slug     string
	category string
	title    string
	summary  string
	query    string
	hint     string
}

// curatedHotPrompts is the evergreen personal decision pool. The order is
// deliberately category-interleaved so the first four entries cover all four
// categories before any duplicate category is added.
func curatedHotPrompts() []curatedPrompt {
	return []curatedPrompt{
		{
			slug:     "robot-vacuum",
			category: categoryPurchase,
			title:    "扫地机器人买回来会吃灰吗？",
			summary:  "先看真实吃灰案例，再算耗材、清理时间和转手折价。",
			query:    "扫地机器人 后悔 吃灰",
			hint:     "先算清耗材、清理时间和转手价",
		},
		{
			slug:     "job-hop",
			category: categoryCareer,
			title:    "要不要为了涨薪跳槽？",
			summary:  "先算清空窗期、试用期，以及旧工作里那些不用付钱的便利。",
			query:    "跳槽 后悔 涨薪",
			hint:     "先算清收入、空窗期和退路",
		},
		{
			slug:     "ai-coding-tool",
			category: categoryTech,
			title:    "要不要跟风换 AI 编程工具？",
			summary:  "先算清迁移时间、维护成本，以及被工具替代的那部分能力。",
			query:    "AI编程工具 后悔 踩坑",
			hint:     "先算清迁移时间、维护成本和替代风险",
		},
		{
			slug:     "commute-move",
			category: categoryLife,
			title:    "要不要为了通勤搬家？",
			summary:  "先算清房租差、押金和一年内换工作的可能性。",
			query:    "搬家 通勤 后悔",
			hint:     "先算清现金流、通勤和最坏后果",
		},
		{
			slug:     "annual-membership",
			category: categoryPurchase,
			title:    "年付会员真的更划算吗？",
			summary:  "用不满的次数，才是年付真正的单价。",
			query:    "年付会员 后悔 用不上",
			hint:     "按过去三个月的真实使用频率折算",
		},
		{
			slug:     "grad-school",
			category: categoryCareer,
			title:    "要不要辞职去读研？",
			summary:  "先算清两三年不工作的时间和机会成本，再决定交不交报名费。",
			query:    "辞职读研 后悔",
			hint:     "先算清时间、收入和退路",
		},
		{
			slug:     "home-nas",
			category: categoryTech,
			title:    "要不要自己折腾 NAS 私有云？",
			summary:  "硬盘、备份和故障恢复都要长期自己扛。",
			query:    "NAS 后悔 吃灰",
			hint:     "先算清硬件、维护时间和数据风险",
		},
		{
			slug:     "fitness-coach",
			category: categoryLife,
			title:    "要不要报高价健身私教课？",
			summary:  "先看自己能坚持三个月的概率，再决定付不付一年的钱。",
			query:    "健身私教 后悔 办卡",
			hint:     "先算清到店频率和长期成本",
		},
	}
}

const (
	categoryPurchase = "purchase"
	categoryCareer   = "career"
	categoryTech     = "tech"
	categoryLife     = "life"
	categoryFeedback = "feedback"
)

func hotCategoryOrder() []string {
	return []string{categoryPurchase, categoryCareer, categoryTech, categoryLife}
}

func hintForCategory(category string) string {
	switch category {
	case categoryPurchase:
		return "先算清价格、耗材和转手折价"
	case categoryCareer:
		return "先算清收入、空窗期和退路"
	case categoryTech:
		return "先算清迁移时间、维护成本和替代风险"
	case categoryLife:
		return "先算清现金流、通勤和最坏后果"
	default:
		return "先算清长期成本再决定"
	}
}

func zhihuSearchURL(query string) string {
	return "https://www.zhihu.com/search?type=content&q=" + url.QueryEscape(strings.TrimSpace(query))
}

func (s *Server) handleHotDecisions(c *gin.Context) {
	ctx := c.Request.Context()
	// v4 key: earlier versions cached 3-5 news-framed cards, so the 4-category
	// personal pool must start from a clean cache namespace.
	key := staticCacheKey(hotSourceV4)
	if s.cache != nil {
		if raw, ok, err := s.cache.Get(ctx, key); err == nil && ok {
			var cached hotResponse
			if err := json.Unmarshal(raw, &cached); err == nil && len(cached.Items) > 0 {
				cached.Cached = true
				cached.OAuthEnabled = s.cfg.OAuthEnabled()
				c.JSON(http.StatusOK, cached)
				return
			}
		}
	}

	resp := hotResponse{OAuthEnabled: s.cfg.OAuthEnabled()}
	pins, storeErr := s.hotFeedbackPins(ctx)
	items := append([]hotItem(nil), pins...)

	// One curated personal decision prompt per category. These are kind "hot" so
	// the frontend renders them inside the four category groups.
	curated := curatedHotPrompts()
	seenCategory := map[string]bool{}
	for _, prompt := range curated {
		if seenCategory[prompt.category] {
			continue
		}
		seenCategory[prompt.category] = true
		items = append(items, curatedHotItem(prompt))
	}

	// Classic evergreen quick starts occupy the remaining composer-chip slots.
	for _, prompt := range evergreenQuickPrompts() {
		if len(items) >= hotPoolMax {
			break
		}
		items = append(items, evergreenHotItem(prompt))
	}

	// Only a strictly personal-executable hot_list item is allowed to supplement
	// the pool, and only when there is still room after the curated cards.
	liveAdded := 0
	liveUpstream := false
	if s.zhihu != nil && s.zhihu.HasSecret() && len(items) < hotPoolMax {
		liveItems, ok := s.strictHotItems(ctx)
		liveUpstream = ok
		for _, item := range liveItems {
			if len(items) >= hotPoolMax {
				break
			}
			if hotItemPresent(items, item.ID) {
				continue
			}
			items = append(items, item)
			liveAdded++
			if liveAdded >= hotLiveMax {
				break
			}
		}
	}
	if len(items) > hotPoolMax {
		items = items[:hotPoolMax]
	}
	if len(items) < hotPoolMin && len(curated) > 0 {
		// Trimming can never drop below the four category cards plus one fill, but
		// keep the invariant explicit for custom curated pools.
		for _, prompt := range curated {
			if len(items) >= hotPoolMin {
				break
			}
			items = append(items, curatedHotItem(prompt))
		}
	}
	resp.Items = items
	// Degraded means "no live personal signal at all": only curated prompts.
	// An empty feedback table plus an unavailable hot_list is honest degradation,
	// never a 500.
	resp.Degraded = len(pins) == 0 && liveAdded == 0
	if storeErr != nil && !liveUpstream {
		resp.Degraded = true
	}

	if s.cache != nil && len(items) > 0 {
		ttl := hotCacheTTL
		if resp.Degraded {
			ttl = hotDegradedCacheTTL
		}
		if raw, err := json.Marshal(hotResponse{Items: items, Degraded: resp.Degraded}); err == nil {
			_ = s.cache.Set(ctx, key, raw, ttl)
		}
	}
	c.JSON(http.StatusOK, resp)
}

func curatedHotItem(prompt curatedPrompt) hotItem {
	return newHotItem(
		"evergreen:"+prompt.slug,
		prompt.title,
		zhihuSearchURL(prompt.query),
		prompt.summary,
		"hot",
		prompt.category,
		prompt.hint,
	)
}

// evergreenQuickPrompts are the three classic quick starts. They stay kind
// "evergreen" so the frontend renders them as composer chips instead of
// category cards; their URLs are real Zhihu search URLs.
func evergreenQuickPrompts() []curatedPrompt {
	return []curatedPrompt{
		{
			slug:     "training-camp",
			category: categoryCareer,
			title:    "要不要报一个高价训练营？",
			summary:  "先算清学完用不上的沉没成本，再决定交不交钱。",
			query:    "高价训练营 后悔 值不值",
			hint:     "先写下三个月后可能后悔的那个点",
		},
		{
			slug:     "appliance",
			category: categoryPurchase,
			title:    "扫地机器人到底值不值得买？",
			summary:  "买回去吃灰的比例，比广告里高得多。",
			query:    "扫地机器人 后悔",
			hint:     "先算清耗材、维修和转手价",
		},
		{
			slug:     "subscription",
			category: categoryPurchase,
			title:    "年付会员是不是更划算？",
			summary:  "用不满的次数，才是年付真正的单价。",
			query:    "年付会员 后悔 值得吗",
			hint:     "按过去三个月的真实使用频率折算",
		},
	}
}

func evergreenHotItem(prompt curatedPrompt) hotItem {
	return newHotItem(
		"evergreen:"+prompt.slug,
		prompt.title,
		zhihuSearchURL(prompt.query),
		prompt.summary,
		"evergreen",
		prompt.category,
		prompt.hint,
	)
}

func hotItemPresent(items []hotItem, id string) bool {
	for _, item := range items {
		if item.ID == id {
			return true
		}
	}
	return false
}

// hotFeedbackPins pins up to three topics that real users actually submitted
// feedback for. The count and complaint excerpt are real DB values; nothing is
// extrapolated and no URL is invented (the link is a real Zhihu search URL).
func (s *Server) hotFeedbackPins(ctx context.Context) ([]hotItem, error) {
	if s.store == nil {
		return nil, nil
	}
	feedback, err := s.store.ListFeedback(ctx, "", "", 30)
	if err != nil {
		return nil, err
	}
	type pinStat struct {
		topic   string
		count   int
		latest  time.Time
		summary string
	}
	stats := map[string]*pinStat{}
	order := make([]string, 0, len(feedback))
	for _, item := range feedback {
		topic := strings.TrimSpace(item.Topic)
		if topic == "" || len([]rune(topic)) > 40 {
			continue
		}
		key := strings.ToLower(topic)
		stat, ok := stats[key]
		if !ok {
			stat = &pinStat{topic: topic}
			stats[key] = stat
			order = append(order, key)
		}
		stat.count++
		if item.CreatedAt.After(stat.latest) {
			stat.latest = item.CreatedAt
		}
		if stat.summary == "" {
			if complaint := strings.TrimSpace(item.ComplaintText); complaint != "" {
				stat.summary = truncateRunes(complaint, 90)
			}
		}
	}
	list := make([]*pinStat, 0, len(order))
	for _, key := range order {
		list = append(list, stats[key])
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].count != list[j].count {
			return list[i].count > list[j].count
		}
		if !list[i].latest.Equal(list[j].latest) {
			return list[i].latest.After(list[j].latest)
		}
		return list[i].topic < list[j].topic
	})
	out := make([]hotItem, 0, hotPinsMax)
	for _, stat := range list {
		if len(out) >= hotPinsMax {
			break
		}
		summary := stat.summary
		if summary == "" {
			summary = "已有真实用户反馈，点开先看后悔点。"
		}
		hint := "先看真实反馈再决定"
		if stat.count > 1 {
			hint = fmt.Sprintf("已有 %d 条同主题真实反馈，先看后悔点再决定", stat.count)
		}
		// The pinned slot is a separate UI lane keyed by category=feedback; the
		// topic itself is kept verbatim in the title/summary.
		out = append(out, newHotItem(
			"feedback:"+shortHash(strings.ToLower(stat.topic)),
			truncateRunes(stat.topic, 60)+"：后来人后悔吗？",
			zhihuSearchURL(stat.topic+" 后悔 劝退"),
			summary,
			"feedback",
			categoryFeedback,
			hint,
		))
	}
	return out, nil
}

// strictHotItems converts a real hot_list into decision cards only when a title
// is an explicitly personal, executable choice. Macro politics, hard news,
// celebrity gossip and buying-guide/roundup posts are all dropped.
func (s *Server) strictHotItems(ctx context.Context) ([]hotItem, bool) {
	hot, err := s.zhihu.HotList(ctx, 30)
	if err != nil || hot == nil {
		return nil, false
	}
	out := make([]hotItem, 0, hotLiveMax)
	for _, item := range hot.Items {
		if len(out) >= hotLiveMax {
			break
		}
		link := strings.TrimSpace(item.CleanURL)
		if link == "" {
			link = strings.TrimSpace(item.URL)
		}
		title := truncateRunes(strings.TrimSpace(item.Title), 120)
		if link == "" || !strings.HasPrefix(link, "https://") || title == "" {
			continue
		}
		category, hint, ok := strictPersonalHotSignal(title)
		if !ok {
			continue
		}
		summary := usableHotSummary(item.CleanSummary)
		if summary == "" {
			summary = usableHotSummary(item.Summary)
		}
		out = append(out, newHotItem("hot:"+shortHash(link), title, link, summary, "hot", category, hint))
	}
	return out, true
}

func usableHotSummary(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	stripped := strings.NewReplacer("[图片]", "", "[视频]", "", "…", "", "...", "", " ", "", "\u200b", "").Replace(raw)
	if strings.TrimSpace(stripped) == "" {
		return ""
	}
	return truncateRunes(raw, 160)
}

// strictPersonalHotSignal accepts only explicit personal-choice questions that
// map to one of the four executable categories.
func strictPersonalHotSignal(title string) (category, hint string, ok bool) {
	text := strings.ToLower(strings.TrimSpace(title))
	if text == "" {
		return "", "", false
	}
	if containsAnyToken(text, hotHardNews) != "" {
		return "", "", false
	}
	if containsAnyToken(text, hotMacroPolitics) != "" {
		return "", "", false
	}
	if containsAnyToken(text, hotGossipNegative) != "" {
		return "", "", false
	}
	category = personalCategoryFor(text)
	if category == "" {
		return "", "", false
	}
	if containsAnyToken(text, hotPersonalChoice) == "" {
		return "", "", false
	}
	return category, hintForCategory(category), true
}

// personalCategoryFor maps a topic/title onto the four executable categories.
// Priority is purchase, career, tech, life; unrecognised macro/industry topics
// return "" and are dropped by the caller.
func personalCategoryFor(text string) string {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return ""
	}
	for _, group := range hotPersonalCategories {
		if containsAnyToken(lower, group.tokens) != "" {
			return group.name
		}
	}
	return ""
}

type hotPersonalCategory struct {
	name   string
	tokens []string
}

// Priority order resolves overlapping titles: a personal purchase beats a broad
// career/tech word in the same sentence.
var hotPersonalCategories = []hotPersonalCategory{
	{name: categoryPurchase, tokens: []string{
		"买", "购", "入手", "预算", "值不值", "性价比", "平替", "家电", "手机",
		"电脑", "相机", "耳机", "扫地机器人", "洗地机", "空调", "冰箱", "洗衣机",
		"装修", "家具", "会员", "订阅", "课程", "报班", "训练营", "健身",
		"私教", "年卡", "新能源", "显卡", "游戏本", "手表", "床垫", "显示器",
	}},
	{name: categoryCareer, tokens: []string{
		"辞职", "跳槽", "offer", "裁员", "降薪", "加班", "读研", "考研",
		"考公", "留学", "应届", "求职", "副业", "转行", "裸辞", "晋升",
		"实习", "校招", "毕业", "工作",
	}},
	{name: categoryTech, tokens: []string{
		"ai", "人工智能", "大模型", "编程", "程序员", "代码", "开源", "服务器",
		"nas", "云计算", "软件", "算法", "docker", "linux", "工具", "框架",
	}},
	{name: categoryLife, tokens: []string{
		"租房", "搬家", "买房", "结婚", "生育", "离婚", "养猫", "养狗", "宠物",
		"城市", "通勤", "落户", "减肥", "医美", "牙齿", "睡眠", "脱发",
		"养老", "学区", "独居",
	}},
}

// Explicit personal-choice wording. A hot title without one of these is news or
// commentary, not an executable decision.
var hotPersonalChoice = []string{
	"要不要", "该不该", "值不值", "值不值得", "值得买", "值得入手", "值得去",
	"怎么选", "如何选", "选哪个", "哪个好", "有没必要", "有必要吗", "推荐吗",
	"踩坑", "避坑", "买不买", "换不换", "去不去", "能买吗", "划算吗",
	"该买", "该选", "哪个值得", "怎么买", "如何买", "选哪", "求推荐",
	"还要不要", "该不该去", "该不该买", "该不该换",
}

// Hard news and disasters: never a decision card.
var hotHardNews = []string{
	"死亡", "去世", "遇难", "死伤", "身亡", "重伤", "事故", "爆炸", "火灾",
	"地震", "台风", "洪水", "坍塌", "坠机", "判刑", "被判", "立案", "警方",
	"通缉", "杀人", "犯罪", "性侵", "自杀", "战争", "冲突", "恐袭",
}

// Macro politics / international finance / national policy. These are not
// personal, executable decisions for this product.
var hotMacroPolitics = []string{
	"美国", "特朗普", "拜登", "俄乌", "俄罗斯", "乌克兰", "以色列", "伊朗",
	"关税", "美联储", "央行", "降息", "加息", "汇率", "股市", "a股",
	"gdp", "政策", "国务院", "两会", "选举", "总统", "国际", "全球",
	"核电站", "制造业", "产业", "经济",
}

// Celebrity / entertainment gossip: rejected unless it also carries explicit
// personal-choice wording AND a personal category (still unlikely by design).
var hotGossipNegative = []string{
	"明星", "星二代", "网红", "塌房", "出轨", "恋情", "绯闻", "综艺",
	"电视剧", "电影", "演唱会", "选秀", "偶像", "粉丝", "婚礼", "八卦",
	"官宣", "热搜",
}

// shortHash gives hot items a stable id from their URL/topic.
func shortHash(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:6])
}

func containsAnyToken(text string, tokens []string) string {
	for _, token := range tokens {
		if token != "" && strings.Contains(text, token) {
			return token
		}
	}
	return ""
}

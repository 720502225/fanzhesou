package main

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"fanzhesou/internal/model"
)

const (
	hotCacheTTL         = 30 * time.Minute
	hotDegradedCacheTTL = 5 * time.Minute
	hotItemLimit        = 5
)

type hotResponse struct {
	Items        []model.HotDecision `json:"items"`
	Cached       bool                `json:"cached"`
	OAuthEnabled bool                `json:"oauth_enabled"`
	Degraded     bool                `json:"degraded,omitempty"`
}

// evergreenCards are stable, hand-written decision prompts. They contain no
// statistics and no fabricated Zhihu content: the URL is a Zhihu search URL.
func evergreenCards() []model.HotDecision {
	mk := func(slug, title, summary, hint, query string) model.HotDecision {
		return model.HotDecision{
			ID:           "evergreen:" + slug,
			Title:        title,
			URL:          "https://www.zhihu.com/search?type=content&q=" + url.QueryEscape(query),
			Summary:      summary,
			Kind:         "evergreen",
			DecisionHint: hint,
		}
	}
	return []model.HotDecision{
		mk("training-camp", "要不要报一个高价训练营？", "先算清学完用不上的沉没成本，再决定交不交钱。", "先写下三个月后可能后悔的那个点", "高价训练营 值不值"),
		mk("appliance", "扫地机器人到底值不值得买？", "买回去吃灰的比例，比广告里高得多。", "先算清耗材、维修和转手价", "扫地机器人 后悔"),
		mk("subscription", "年付会员是不是更划算？", "用不满的次数，才是年付真正的单价。", "按过去三个月的真实使用频率折算", "年付会员 值得吗"),
	}
}

func (s *Server) handleHotDecisions(c *gin.Context) {
	ctx := c.Request.Context()
	// v3 key: earlier versions cached news/degraded payloads under v1/v2, so the
	// decision-framed handler must start from a clean cache namespace.
	key := staticCacheKey("hot-decisions:v3")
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
	hotItems := make([]model.HotDecision, 0, hotItemLimit)
	if s.zhihu != nil && s.zhihu.HasSecret() {
		hot, err := s.zhihu.HotList(ctx, 30)
		if err == nil && hot != nil {
			for _, item := range hot.Items {
				if len(hotItems) >= hotItemLimit {
					break
				}
				link := strings.TrimSpace(item.CleanURL)
				if link == "" {
					continue
				}
				title := truncateRunes(strings.TrimSpace(item.Title), 120)
				if title == "" {
					continue
				}
				// Only real hot URLs are used. The relevance filter keeps the
				// card decision-shaped: news/commentary items are dropped rather
				// than relabelled with a fabricated decision title.
				hint, ok := decisionHotSignal(title)
				if !ok {
					continue
				}
				hotItems = append(hotItems, model.HotDecision{
					ID:           "hot:" + shortHash(link),
					Title:        title,
					URL:          link,
					Summary:      truncateRunes(strings.TrimSpace(item.CleanSummary), 160),
					Kind:         "hot",
					DecisionHint: hint,
				})
			}
		}
		// Contract: 3-5 hot decision cards. Fewer than 3 is honest degradation:
		// keep any real decision-like cards and top up with the evergreen trio.
		if len(hotItems) < 3 {
			resp.Degraded = true
		}
	} else {
		resp.Degraded = true
	}
	items := append(hotItems, evergreenCards()...)
	resp.Items = items

	if s.cache != nil {
		ttl := hotCacheTTL
		if resp.Degraded {
			ttl = hotDegradedCacheTTL
		}
		// Cache the degraded flag too: a cached evergreen-only response must keep
		// telling the UI that upstream was unavailable.
		if raw, err := json.Marshal(hotResponse{Items: items, Degraded: resp.Degraded}); err == nil {
			_ = s.cache.Set(ctx, key, raw, ttl)
		}
	}
	c.JSON(http.StatusOK, resp)
}

// shortHash gives hot items a stable id from their URL.
func shortHash(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:6])
}

// decisionHotSignal decides whether a real hot-list title can be framed as a
// decision prompt, and returns the category-based framing hint.
//
// Two tiers, both preserving the real title and URL verbatim:
//  1. explicit personal-choice wording ("要不要/该不该/怎么选/值得买…");
//  2. question-form hot items that fit a decision category, even without personal
//     wording. This is the news-heavy case: the card keeps the real hot question
//     and the hint supplies the decision lens (AI/tech, career, education,
//     housing/city/life, health/consumer, industry).
//
// Hard news (death, disasters, crime, war) and celebrity gossip are never framed.
func decisionHotSignal(title string) (hint string, ok bool) {
	text := strings.ToLower(strings.TrimSpace(title))
	if text == "" {
		return "", false
	}
	if containsAnyToken(text, hotHardNews) != "" {
		return "", false
	}
	strong := containsAnyToken(text, hotStrongChoice)
	category, _ := hotCategoryOf(text)
	question := isHotQuestionForm(text)
	gossip := containsAnyToken(text, hotGossipNegative)

	if strong != "" {
		if gossip != "" && category == "" {
			return "", false
		}
		if category == "" && !question {
			return "", false
		}
		return hintForHotCategory(category), true
	}
	if gossip != "" {
		return "", false
	}
	if category != "" && question {
		return hintForHotCategory(category), true
	}
	return "", false
}

// hintForHotCategory maps a decision domain to the curated decision lens. The hot
// title is never rewritten; only this hint is added.
func hintForHotCategory(category string) string {
	switch category {
	case "ai_tech":
		return "要不要把工作/业务交给 AI，先算替代与维护成本"
	case "career":
		return "要不要继续留/接这个 offer，先算清收入和退路"
	case "education":
		return "要不要为它投入几年，先算清时间和机会成本"
	case "housing_life":
		return "要不要为它改变生活，先算清通勤和现金流"
	case "health_consumer":
		return "这类产品还值不值得买，先算清价格和退出成本"
	case "industry":
		return "要不要调整你的行业或资产选择，先算清周期风险"
	default:
		return "先算清退出成本再决定"
	}
}

// hotCategoryOf returns the first matching decision domain (priority-ordered).
// Tokens are multi-character on purpose: single characters like 买 or 车 produce
// too many news false positives.
func hotCategoryOf(text string) (string, string) {
	for _, group := range hotCategoryGroups {
		if containsAnyToken(text, group.tokens) != "" {
			return group.name, group.hint
		}
	}
	return "", ""
}

func containsAnyToken(text string, tokens []string) string {
	for _, token := range tokens {
		if strings.Contains(text, token) {
			return token
		}
	}
	return ""
}

// isHotQuestionForm reports whether a hot title is phrased as a question. Most hot
// titles end in "？"; the token list covers the ones that do not.
func isHotQuestionForm(text string) bool {
	if strings.ContainsAny(text, "？?") {
		return true
	}
	for _, marker := range []string{
		"吗", "是否", "如何", "怎么", "哪些", "该不该", "要不要",
		"能不能", "会不会", "值不值", "有没有", "多久", "多少", "哪一",
	} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

type hotCategoryGroup struct {
	name   string
	hint   string
	tokens []string
}

// Priority order resolves titles that span domains. Consumer products come
// before AI/tech so "扫地机器人怎么选" is framed as a purchase, while an AI model
// story still reaches the AI/tech lens.
var hotCategoryGroups = []hotCategoryGroup{
	{name: "health_consumer", hint: "这类产品还值不值得买，先算清价格和退出成本", tokens: []string{
		"保健品", "药品", "医保", "医疗", "医美", "食品", "消费", "购买",
		"选购", "入手", "退款", "退货", "年卡", "会员", "订阅", "报班",
		"课程", "训练营", "装修", "家电", "手机", "汽车", "新能源",
		"扫地机器人", "洗地机", "相机", "电脑", "耳机", "宠物", "后悔",
		"智商税", "平替", "性价比", "笔记本", "平板", "手表", "家具",
		"床垫", "冰箱", "空调", "洗衣机", "净水器", "健身", "减肥", "体检",
		"牙齿", "睡眠", "脱发", "品牌", "产品", "价格", "涨价", "降价",
		"直播带货", "电商", "基金", "黄金", "股票", "保险", "理财", "存款",
	}},
	{name: "ai_tech", hint: "要不要把工作/业务交给 AI，先算替代与维护成本", tokens: []string{
		"ai", "人工智能", "大模型", "模型", "算法", "算力", "芯片", "半导体",
		"开源", "deepseek", "chatgpt", "机器人", "自动驾驶", "科技", "互联网",
		"程序员", "代码", "软件", "云计算", "服务器", "研发", "专利", "智能",
		"数字化", "大厂", "平台经济",
	}},
	{name: "career", hint: "要不要继续留/接这个 offer，先算清收入和退路", tokens: []string{
		"职场", "工资", "薪资", "涨薪", "降薪", "辞退", "裁员", "开除",
		"离职", "辞职", "跳槽", "招聘", "面试", "offer", "加班", "晋升",
		"副业", "应届", "校招", "实习", "裸辞", "试用期", "社保", "公积金",
		"员工", "同事", "老板", "年终奖", "失业", "就业", "考公",
	}},
	{name: "education", hint: "要不要为它投入几年，先算清时间和机会成本", tokens: []string{
		"教育", "升学", "考研", "高考", "志愿", "专业", "留学", "学校",
		"学费", "读研", "读博", "复读", "专升本", "考编", "招生", "学历",
		"文凭", "补课", "培训", "老师", "学生",
	}},
	{name: "housing_life", hint: "要不要为它改变生活，先算清通勤和现金流", tokens: []string{
		"房产", "房价", "楼市", "买房", "租房", "房贷", "城市", "落户",
		"定居", "搬家", "移民", "通勤", "物业", "小区", "学区", "结婚",
		"离婚", "生育", "二胎", "带娃", "养老", "婚房", "彩礼",
	}},
	{name: "industry", hint: "要不要调整你的行业或资产选择，先算清周期风险", tokens: []string{
		"核电", "能源", "电力", "石油", "油价", "关税", "出口", "进口",
		"制造业", "产业", "经济", "物价", "利率", "汇率", "政策", "国际",
		"全球", "贸易", "美国", "特朗普", "劳动力",
	}},
}

// Strong choice phrases that make a title a decision prompt by themselves.
var hotStrongChoice = []string{
	"要不要", "该不该", "值不值", "值不值得", "值得买", "值得入手", "值得去吗",
	"值得吗", "怎么选", "如何选", "选哪个", "哪个好", "有没必要", "有必要吗",
	"推荐吗", "踩坑", "避坑", "买不买", "换不换", "去不去", "能买吗", "划算吗",
	"该买", "该选", "哪个值得", "怎么买", "如何买", "求推荐", "选哪",
}

// Hard news: never a decision card, regardless of category or choice wording.
var hotHardNews = []string{
	"死亡", "去世", "遇难", "死伤", "身亡", "重伤", "事故", "爆炸", "火灾",
	"地震", "台风", "洪水", "坍塌", "坠机", "判刑", "被判", "立案", "警方",
	"通缉", "杀人", "犯罪", "性侵", "自杀", "战争", "冲突", "恐袭",
}

// Celebrity/entertainment gossip: rejected unless the title carries an explicit
// personal-choice phrase (e.g. a concert ticket decision).
var hotGossipNegative = []string{
	"明星", "星二代", "网红", "塌房", "出轨", "恋情", "绯闻", "综艺",
	"电视剧", "电影", "演唱会", "选秀", "偶像", "粉丝", "婚礼", "八卦",
}

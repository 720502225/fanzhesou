package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"fanzhesou/internal/model"
	"fanzhesou/internal/verify"
	"fanzhesou/internal/zhihu"
)

type searchItem struct {
	item   zhihu.Item
	origin int // 0..2 zhihu angles, 3 global, 4 github
}

type fetchOutcome struct {
	items    []searchItem
	calls    int
	failures int
	tech     bool
}

// Search runs the dual-track reverse search and emits the contract events
// dataset, stage, evidence, regret and exit_cost. The server adds meta/done.
// It degrades rather than failing when a source or the LLM is unavailable; only
// invalid input or a cancelled context returns an error.
func (s *Service) Search(ctx context.Context, decision *model.Decision, answers []model.ClarifyAnswer, byokKey string, emit func(event string, data any)) (model.SearchResult, error) {
	if !validDecision(decision) {
		return model.SearchResult{}, ErrInvalidDecision
	}
	if err := ctx.Err(); err != nil {
		return model.SearchResult{}, err
	}
	now := s.now()
	topic := deriveTopic(decision.DecisionText)
	facets := answerFacets(answers)

	dataset := s.dataset(ctx, topic, emit)
	if err := ctx.Err(); err != nil {
		return model.SearchResult{}, err
	}

	key := searchCacheKey(decision.DecisionText, answers)
	if data, ok := s.cacheGet(ctx, key); ok {
		var cached model.SearchResult
		if err := json.Unmarshal(data, &cached); err == nil && len(cached.Evidence) > 0 {
			cached.DecisionID = decision.ID
			cached.Dataset = dataset
			cached.CacheHit = true
			cached.LLMCalls = 0
			cached.ZhihuCalls = 0
			emitStage(emit, "zhihu", "skipped", "知乎反向搜索", "6小时缓存命中")
			emitStage(emit, "global", "skipped", "全网实时信息", "6小时缓存命中")
			emitStage(emit, "compose", "done", "整理后悔点与退出成本", "使用缓存结果")
			emitStage(emit, "verify", "done", "引用与数字核验", "缓存结果已通过校验")
			emitEvent(emit, "evidence", evidenceEvent{Cards: cached.Evidence})
			emitEvent(emit, "regret", regretEvent{Points: cached.RegretPoints})
			emitEvent(emit, "exit_cost", cached.ExitCost)
			return cached, nil
		}
	}

	hasZhihu := s.deps.Zhihu != nil && s.deps.Zhihu.HasSecret()
	degraded := !hasZhihu
	outcome := fetchOutcome{tech: isTechDecision(decision.DecisionText)}

	if hasZhihu {
		emitStage(emit, "zhihu", "running", "知乎反向搜索", "3 个反向角度")
		emitStage(emit, "global", "running", "全网实时信息", "价格/政策/年份")
		outcome = s.fetchSources(ctx, decision.DecisionText, topic, facets, now)
		if err := ctx.Err(); err != nil {
			return model.SearchResult{}, err
		}
		zhihuDetail := fmt.Sprintf("3 次查询，%d 条结果", countOrigin(outcome.items, 0, 1, 2))
		if outcome.failures > 0 {
			zhihuDetail += "，部分查询失败"
			degraded = true
		}
		emitStage(emit, "zhihu", "done", "知乎反向搜索", zhihuDetail)
		globalCount := countOrigin(outcome.items, 3, 4)
		globalDetail := fmt.Sprintf("1-2 次查询，%d 条结果", globalCount)
		if outcome.failures > 0 {
			globalDetail += "，部分查询失败"
		}
		if outcome.tech {
			globalDetail += "，含 GitHub 技术源"
		}
		emitStage(emit, "global", "done", "全网实时信息", globalDetail)
	} else {
		emitStage(emit, "zhihu", "skipped", "知乎反向搜索", "未配置知乎凭证，跳过真实检索")
		emitStage(emit, "global", "skipped", "全网实时信息", "未配置知乎凭证，跳过真实检索")
	}

	cards := buildEvidenceCards(outcome.items, topic, decision.DecisionText, now)
	if cards == nil {
		cards = []model.EvidenceCard{}
	}
	if len(cards) < minEvidenceCards {
		degraded = true
	}
	emitStage(emit, "compose", "running", "整理后悔点与退出成本", "")
	emitEvent(emit, "evidence", evidenceEvent{Cards: cards})

	points, exitCost, llmCalls, fallbackUsed, err := s.composeSearch(ctx, decision, answers, cards, dataset, byokKey)
	if err != nil {
		return model.SearchResult{}, err
	}
	if points == nil {
		points = []model.RegretPoint{}
	}
	if fallbackUsed {
		degraded = true
	}
	emitStage(emit, "compose", "done", "整理后悔点与退出成本", composeDetail(llmCalls))
	emitStage(emit, "verify", "running", "引用与数字核验", "")
	verifyDetail := "引用、URL、年份与数字均通过确定性校验"
	if fallbackUsed {
		verifyDetail = "未通过校验的文本已用卡片摘要保守替代"
	}
	emitStage(emit, "verify", "done", "引用与数字核验", verifyDetail)
	emitEvent(emit, "regret", regretEvent{Points: points})
	emitEvent(emit, "exit_cost", exitCost)

	result := model.SearchResult{
		DecisionID:   decision.ID,
		Evidence:     cards,
		RegretPoints: points,
		ExitCost:     exitCost,
		Dataset:      dataset,
		GeneratedAt:  now.UTC().Format(time.RFC3339),
		CacheHit:     false,
		LLMCalls:     llmCalls,
		ZhihuCalls:   outcome.calls,
		Degraded:     degraded,
	}
	if len(cards) > 0 {
		if data, err := json.Marshal(result); err == nil {
			s.cacheSet(ctx, key, data, searchCacheTTL)
		}
	}
	return result, nil
}

func composeDetail(llmCalls int) string {
	if llmCalls > 0 {
		return "DeepSeek 1 次，结构化输出已校验"
	}
	return "使用卡片确定性摘要"
}

func countOrigin(items []searchItem, origins ...int) int {
	set := map[int]bool{}
	for _, origin := range origins {
		set[origin] = true
	}
	n := 0
	for _, item := range items {
		if set[item.origin] {
			n++
		}
	}
	return n
}

func (s *Service) dataset(ctx context.Context, topic string, emit func(event string, data any)) model.DatasetStats {
	emitStage(emit, "dataset", "running", "真实反馈", "")
	stats := model.DatasetStats{Quotes: []string{}, Source: "empty"}
	if s.deps.Store == nil {
		emitStage(emit, "dataset", "done", "真实反馈", "暂无同主题反馈（不编造统计）")
		emitEvent(emit, "dataset", stats)
		return stats
	}
	feedback, feedbackErr := s.deps.Store.FeedbackForTopic(ctx, topic, 5)
	summary, statsErr := s.deps.Store.FeedbackStats(ctx, topic)
	if statsErr == nil {
		stats.Total = summary.Total
		stats.RegretRatio = summary.RegretRatio
		stats.AvgExitCostCNY = summary.AvgExitCostCNY
	}
	if feedbackErr == nil && len(feedback) > 0 {
		if stats.Total == 0 {
			stats.Total = len(feedback)
		}
		for _, item := range feedback {
			quote := clampText(item.ComplaintText, 90)
			if quote == "" {
				continue
			}
			stats.Quotes = append(stats.Quotes, quote)
			if len(stats.Quotes) == 3 {
				break
			}
		}
	}
	if stats.Total > 0 {
		stats.Source = "real"
	}
	detail := "暂无同主题反馈（不编造统计）"
	if stats.Total > 0 {
		detail = fmt.Sprintf("%d 条同主题反馈", stats.Total)
	}
	if statsErr != nil && feedbackErr != nil {
		detail = "反馈库暂不可用，按空数据处理"
	}
	emitStage(emit, "dataset", "done", "真实反馈", detail)
	emitEvent(emit, "dataset", stats)
	return stats
}

func answerFacets(answers []model.ClarifyAnswer) []string {
	if len(answers) == 0 {
		return nil
	}
	out := make([]string, 0, 2)
	add := func(raw string) {
		if len(out) >= 2 {
			return
		}
		facet := cleanFacet(raw)
		if facet == "" {
			return
		}
		for _, existing := range out {
			if existing == facet {
				return
			}
		}
		out = append(out, facet)
	}
	for _, answer := range answers {
		add(answer.Extra)
	}
	for _, answer := range answers {
		add(answer.Chip)
	}
	return out
}

func searchCacheKey(decisionText string, answers []model.ClarifyAnswer) string {
	parts := make([]string, 0, len(answers)+1)
	parts = append(parts, "search-v2", decisionText)
	normalized := make([]string, 0, len(answers))
	for _, answer := range answers {
		normalized = append(normalized, answer.QuestionID+"\x1f"+answer.Chip+"\x1f"+answer.Extra)
	}
	sort.Strings(normalized)
	parts = append(parts, normalized...)
	return cacheKey("engine:search:v2:", parts...)
}

func (s *Service) fetchSources(ctx context.Context, decisionText, topic string, facets []string, now time.Time) fetchOutcome {
	client := s.deps.Zhihu
	outcome := fetchOutcome{tech: isTechDecision(decisionText)}
	if client == nil || !client.HasSecret() {
		return outcome
	}
	queries := buildZhihuQueries(topic, facets)
	if len(queries) > 3 {
		queries = queries[:3]
	}
	before := client.Calls()

	var mu sync.Mutex
	var items []searchItem
	failures := 0
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(4)
	add := func(resp *zhihu.SearchResponse, origin int) {
		if resp == nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		for _, item := range resp.Items {
			items = append(items, searchItem{item: item, origin: origin})
		}
	}
	for index, query := range queries {
		origin := index
		query := query
		g.Go(func() error {
			resp, err := client.Search(gctx, query, 10)
			if err != nil {
				mu.Lock()
				failures++
				mu.Unlock()
				return nil
			}
			add(resp, origin)
			return nil
		})
	}
	g.Go(func() error {
		resp, err := client.GlobalSearch(gctx, globalQuery(topic, classifyDecision(decisionText), now), 10, "realtime", "")
		if err != nil {
			mu.Lock()
			failures++
			mu.Unlock()
			return nil
		}
		add(resp, 3)
		return nil
	})
	if outcome.tech {
		g.Go(func() error {
			resp, err := client.GlobalSearch(gctx, githubQuery(topic), 5, "realtime", "host=github.com")
			if err != nil {
				mu.Lock()
				failures++
				mu.Unlock()
				return nil
			}
			add(resp, 4)
			return nil
		})
	}
	_ = g.Wait()

	sort.SliceStable(items, func(i, j int) bool {
		return items[i].origin < items[j].origin
	})
	outcome.items = items
	outcome.calls = client.Calls() - before
	outcome.failures = failures
	if outcome.calls > maxZhihuCallsPerDecision {
		// The client can count one internal transient retry as two dispatches.
		// We cannot un-spend it, but the logical query plan is still capped at 5.
		outcome.failures++
	}
	return outcome
}

func buildEvidenceCards(items []searchItem, topic, decisionText string, now time.Time) []model.EvidenceCard {
	if len(items) == 0 {
		return nil
	}
	deduped := dedupeSearchItems(items)
	genericTopic := topic == "" || topic == "这个决定"
	scored := make([]struct {
		item  searchItem
		score int
		index int
	}, 0, len(deduped))
	for index, item := range deduped {
		score := relevanceScore(item.item, topic, genericTopic)
		if score <= 0 {
			continue
		}
		scored = append(scored, struct {
			item  searchItem
			score int
			index int
		}{item: item, score: score, index: index})
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		left, right := scored[i].item.item, scored[j].item.item
		if left.VoteUpCount != right.VoteUpCount {
			return left.VoteUpCount > right.VoteUpCount
		}
		leftTime, rightTime := left.Published(), right.Published()
		if !leftTime.Equal(rightTime) {
			return leftTime.After(rightTime)
		}
		return scored[i].item.origin < scored[j].item.origin
	})
	if len(scored) > maxEvidenceCards {
		scored = scored[:maxEvidenceCards]
	}
	// Keep at least one global/news card when one exists, so the evidence set
	// never looks like a Zhihu-only sample.
	hasGlobal := false
	bestGlobal := -1
	for _, entry := range scored {
		if entry.item.item.IsGlobal {
			hasGlobal = true
			break
		}
	}
	if !hasGlobal {
		for index, entry := range deduped {
			if !entry.item.IsGlobal || relevanceScore(entry.item, topic, genericTopic) <= 0 {
				continue
			}
			if bestGlobal < 0 || entry.item.VoteUpCount > deduped[bestGlobal].item.VoteUpCount {
				bestGlobal = index
			}
		}
		if bestGlobal >= 0 && len(scored) > 0 {
			replacement := searchItem{item: deduped[bestGlobal].item, origin: deduped[bestGlobal].origin}
			scored[len(scored)-1] = struct {
				item  searchItem
				score int
				index int
			}{item: replacement, score: relevanceScore(replacement.item, topic, genericTopic), index: bestGlobal}
		}
	}
	cards := make([]model.EvidenceCard, 0, len(scored))
	for _, entry := range scored {
		card, ok := cardFromItem(entry.item, now)
		if !ok {
			continue
		}
		cards = append(cards, card)
		if len(cards) == maxEvidenceCards {
			break
		}
	}
	for index := range cards {
		cards[index].N = index + 1
	}
	return cards
}

func dedupeSearchItems(items []searchItem) []searchItem {
	out := make([]searchItem, 0, len(items))
	seenID := map[string]bool{}
	seenURL := map[string]bool{}
	for _, entry := range items {
		if !usableItem(entry.item) {
			continue
		}
		id := strings.TrimSpace(entry.item.ContentID)
		urlKey := verify.NormalizeURL(entry.item.CleanURL)
		if id != "" && seenID[id] {
			continue
		}
		if urlKey != "" && seenURL[urlKey] {
			continue
		}
		if id != "" {
			seenID[id] = true
		}
		if urlKey != "" {
			seenURL[urlKey] = true
		}
		out = append(out, entry)
	}
	return out
}

func usableItem(item zhihu.Item) bool {
	if strings.TrimSpace(item.CleanURL) == "" {
		return false
	}
	if strings.Contains(strings.ToLower(item.ContentType), "video") {
		return false
	}
	title := strings.TrimSpace(item.Title)
	text := itemText(item)
	if title == "" && text == "" {
		return false
	}
	joined := title + " " + text
	for _, ad := range []string{"本文为广告", "广告推广", "商务合作请联系", "点击购买"} {
		if strings.Contains(joined, ad) {
			return false
		}
	}
	return true
}

func itemText(item zhihu.Item) string {
	if text := strings.TrimSpace(item.CleanContentText); text != "" {
		return text
	}
	return strings.TrimSpace(item.ContentText)
}

var regretKeywords = []string{
	"后悔", "踩坑", "劝退", "缺点", "翻车", "闲置", "吃灰", "维修", "维护",
	"耗材", "清理", "噪音", "占地方", "折价", "二手", "转卖", "贵", "超支",
	"麻烦", "时间成本", "售后", "故障", "退货", "不适合", "鸡肋", "坑",
}

func relevanceScore(item zhihu.Item, topic string, genericTopic bool) int {
	title := strings.ToLower(strings.TrimSpace(item.Title))
	text := strings.ToLower(itemText(item))
	haystack := title + "\x00" + text
	score := 0
	if !genericTopic {
		// A card whose title is primarily another appliance must not enter a
		// product search just because its body mentions the target in passing.
		if topicIsProduct(topic) {
			if titleProduct, ok := canonicalProductIn(title); ok {
				topicProduct, _, _ := productFamilyFor(topic)
				if titleProduct != topicProduct {
					titleHasTopic := false
					for _, alias := range topicAliases(topic) {
						if alias != "" && strings.Contains(title, alias) {
							titleHasTopic = true
							break
						}
					}
					if !titleHasTopic {
						return 0
					}
				}
			}
		}
		// Hard gate: product topics require an explicit product alias. Bigram
		// overlap alone ("机器" inside an air-conditioner post) is not enough.
		if !textMatchesTopic(haystack, topic) {
			return 0
		}
		score += 6
		aliases := topicAliases(topic)
		for _, alias := range aliases {
			if alias == "" {
				continue
			}
			if strings.Contains(title, alias) {
				score += 4
			}
			if strings.Contains(text, alias) {
				score += 2
			}
		}
	}
	regretHits := 0
	for _, keyword := range regretKeywords {
		if strings.Contains(haystack, keyword) {
			regretHits++
		}
	}
	if regretHits > 4 {
		regretHits = 4
	}
	score += regretHits
	if item.VoteUpCount >= 1000 {
		score += 2
	} else if item.VoteUpCount >= 100 {
		score++
	}
	if item.IsGlobal && score > 0 {
		score++
	}
	if genericTopic && regretHits == 0 && !item.IsGlobal {
		return 0
	}
	return score
}

func topicBigrams(topic string) []string {
	runes := []rune(strings.TrimSpace(topic))
	if len(runes) < 2 {
		return nil
	}
	out := make([]string, 0, len(runes)-1)
	for i := 0; i+1 < len(runes); i++ {
		out = append(out, string(runes[i:i+2]))
	}
	return out
}

func cardFromItem(entry searchItem, now time.Time) (model.EvidenceCard, bool) {
	item := entry.item
	url := strings.TrimSpace(item.CleanURL)
	if url == "" {
		url = strings.TrimSpace(item.URL)
	}
	if url == "" {
		return model.EvidenceCard{}, false
	}
	text := itemText(item)
	summary := clampText(text, 240)
	if summary == "" {
		summary = clampText(item.Title, 240)
	}
	contentText := truncateRunes(text, 1600)
	published := item.Published()
	year := 0
	createdAt := ""
	oldWarning := true
	if !published.IsZero() {
		year = published.Year()
		createdAt = published.UTC().Format(time.RFC3339)
		oldWarning = now.Sub(published) > 2*365*24*time.Hour
	}
	comments := make([]string, 0, 3)
	for _, comment := range item.Comments {
		comment = clampText(comment, 120)
		if comment == "" {
			continue
		}
		comments = append(comments, comment)
		if len(comments) == 3 {
			break
		}
	}
	if len(comments) == 0 {
		comments = nil
	}
	return model.EvidenceCard{
		ContentID:   strings.TrimSpace(item.ContentID),
		Title:       clampText(item.Title, 160),
		URL:         url,
		SourceType:  sourceType(entry),
		Summary:     summary,
		ContentText: contentText,
		Author:      clampText(item.AuthorName, 60),
		Votes:       item.VoteUpCount,
		Year:        year,
		CreatedAt:   createdAt,
		OldWarning:  oldWarning,
		Comments:    comments,
	}, true
}

func sourceType(entry searchItem) string {
	if entry.origin == 4 || strings.Contains(strings.ToLower(entry.item.CleanURL), "github.com") {
		return "github"
	}
	if entry.item.IsGlobal {
		lower := strings.ToLower(entry.item.CleanURL)
		for _, marker := range []string{".gov.cn", ".edu.cn", "gov.cn/", "edu.cn/"} {
			if strings.Contains(lower, marker) {
				return "official"
			}
		}
		return "global"
	}
	return "zhihu"
}

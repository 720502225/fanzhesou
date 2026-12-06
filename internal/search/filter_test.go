package search

import (
	"strings"
	"testing"
)

func TestIsReviewOrAdClassifiesCommercialContent(t *testing.T) {
	review := []struct {
		title string
		body  string
	}{
		{"扫地机器人横评：五款机型实测对比", "只讲参数和价格。"},
		{"2026 年扫地机器人推荐榜", "真实体验分享。"},
		{"扫地机器人选购指南（保姆级）", "看完就知道怎么选。"},
		{"扫地机器人 Top5 清单推荐", "多型号参数对比表。"},
		{"被种草了这台洗地机", "闭眼入不亏。"},
		{"真实体验", "这篇是导购视角，也提到了推荐榜和选购指南。"},
		{"真实体验", "本文为广告，商务合作请联系。"},
		{"2026年10月显卡选购推荐 - 知乎", "本期从参数和价格聊聊几张卡。"},
		{"26年3月,什么显卡值得买?(含天梯图) - 知乎", "先看天梯图再决定。"},
		{"科沃斯T90S Pro扫地机器人深度体验报告|扫拖机器人为什么首选滚筒洗地?", "品牌方提供了样机。"},
		{"2026 扫地机器人哪款值得买", "看完就知道怎么选。"},
		{"铲屎官除毛大作战!扫地机器人、空气净化器、除螨仪买什么好?十年铲屎经验自用推荐,2024年末必入推荐!", "真实体验分享。"},
		{"2024 年末家电必入推荐", "都是自用好物。"},
		{"第一次买扫地机,别被“高参数”忽悠了!教你分清有用和噱头,照着功能适配选不踩坑(附科沃斯、石头、云鲸扫地机器人实测推荐)", "选购时先看指南，再对照清单。"},
	}
	for _, item := range review {
		if !IsReviewOrAd(item.title, item.body) {
			t.Errorf("IsReviewOrAd(%q, %q) = false, want true", item.title, item.body)
		}
	}

	genuine := []struct {
		title string
		body  string
	}{
		{"扫地机器人买后一年，我后悔了", "买回来用不了几次就闲置，维修和耗材也麻烦。"},
		{"宿舍神器？用了一个月就吃灰", "当初看测评觉得不错，结果清理一次要半小时。"},
		{"别再信商家的宣传", "导购只会说参数，我买回来才发现噪音大、耗材贵。"},
		{"4000 元预算的教训", "预算超支，配件和维修都是额外支出。"},
		{"扫地机器人值得买吗？我自己踩过的坑", "买了半年，清理和耗材比想象中麻烦。"},
		{"深度体验三个月，我后悔买早了", "基站清洗和滚刷缠毛都要自己动手，时间成本不低。"},
		{"自用三个月后，我说说真实后悔点", "自用推荐谈不上，只是记录清理和耗材的麻烦。"},
	}
	for _, item := range genuine {
		if IsReviewOrAd(item.title, item.body) {
			t.Errorf("IsReviewOrAd(%q, %q) = true, want false", item.title, item.body)
		}
	}
}

func TestRescueCommentsDropsGreetingsSlogansAndSpecs(t *testing.T) {
	comments := []string{
		"谢邀",
		"买回来三个月就闲置了，清洁一次要半小时。",
		"后悔死了",
		"耗材一年花了六百多，比想象中贵。",
		"吸力8000Pa，续航180分钟",
		"第四条不该被采样",
	}
	sentences := RescueComments(comments)
	if len(sentences) != 2 {
		t.Fatalf("rescued sentences = %d, want 2: %+v", len(sentences), sentences)
	}
	if sentences[0].ID != "C1" || sentences[1].ID != "C2" {
		t.Fatalf("comment ids = %q,%q, want C1,C2", sentences[0].ID, sentences[1].ID)
	}
	if !strings.Contains(sentences[0].Text, "闲置") || !strings.Contains(sentences[1].Text, "耗材") {
		t.Fatalf("rescued text does not match the source comments: %+v", sentences)
	}
	for _, sentence := range sentences {
		if IsLowValueSentence(sentence.Text) {
			t.Errorf("rescued a low-value sentence: %q", sentence.Text)
		}
	}
	if got := RescueComments([]string{"吸力8000Pa，续航180分钟，尺寸350mm"}); len(got) != 0 {
		t.Fatalf("parameter-only comments must not be rescued: %+v", got)
	}
}

func TestSplitNumberedDropsLowValueAndKeepsFullSentences(t *testing.T) {
	long := strings.Repeat("买回来以后每天都要花时间清理，耗材也一直要换，", 5)
	body := "谢邀。后悔死了。" +
		"买回来三个月就闲置了，清洁一次要半小时。" +
		"我当初因为它便宜买的，结果耗材一年花了六百多。" + long
	sentences := SplitNumbered(body, "S")
	if len(sentences) < 3 {
		t.Fatalf("sentences = %d, want >= 3: %+v", len(sentences), sentences)
	}
	for index, sentence := range sentences {
		if sentence.ID != "S"+itoa(index+1) {
			t.Errorf("sentence[%d].ID = %q, want S%d", index, sentence.ID, index+1)
		}
		if IsLowValueSentence(sentence.Text) {
			t.Errorf("low-value sentence leaked into array: %q", sentence.Text)
		}
		if strings.Contains(sentence.Text, "谢邀") || strings.Contains(sentence.Text, "后悔死了。") {
			t.Errorf("greeting/slogan leaked into array: %q", sentence.Text)
		}
		length := len([]rune(sentence.Text))
		if length > maxSentenceRunes {
			t.Errorf("sentence too long (%d): %q", length, sentence.Text)
		}
	}
	full := 0
	for _, sentence := range sentences {
		if len([]rune(sentence.Text)) >= minSentenceRunes {
			full++
		}
	}
	if full < 3 {
		t.Fatalf("expected three complete sentence cards, got %+v", sentences)
	}
	// The 115-rune comma-only paragraph has no sentence-final punctuation, so it
	// must stay one complete card instead of becoming several 20-68 rune windows.
	found := false
	for _, sentence := range sentences {
		if sentence.Text == long {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("a %d-rune sentence without sentence-final punctuation must stay whole: %+v", len([]rune(long)), sentences)
	}
}

func TestRescueCommentsPreservesWholeSentences(t *testing.T) {
	first := "买回来三个月就闲置了，清洁一次要半小时；耗材一年花了六百多，比想象中贵。"
	second := "基站边角还是要自己补，噪音也不小。拖布发臭以后每周都要拆下来洗。"
	sentences := RescueComments([]string{first, second})
	want := []string{
		first,
		"基站边角还是要自己补，噪音也不小。",
		"拖布发臭以后每周都要拆下来洗。",
	}
	if len(sentences) != len(want) {
		t.Fatalf("rescued sentences = %d, want %d: %+v", len(sentences), len(want), sentences)
	}
	for index, sentence := range sentences {
		if sentence.ID != "C"+itoa(index+1) {
			t.Errorf("comment sentence[%d].ID = %q, want C%d", index, sentence.ID, index+1)
		}
		if sentence.Text != want[index] {
			t.Errorf("comment sentence[%d] = %q, want %q", index, sentence.Text, want[index])
		}
	}
}

func TestSplitNumberedKeepsSubLimitSentenceWithCommasAndSemicolonsWhole(t *testing.T) {
	text := strings.Repeat("买回来以后每天都要花时间清理，耗材也一直要换；", 20) + "最后只能闲置。"
	if n := len([]rune(text)); n > maxSentenceRunes {
		t.Fatalf("fixture is %d runes, want <= %d", n, maxSentenceRunes)
	}
	sentences := SplitNumbered(text, "S")
	if len(sentences) != 1 {
		t.Fatalf("one sentence below the limit must stay one card, got %d: %+v", len(sentences), sentences)
	}
	if sentences[0].Text != text {
		t.Fatalf("sentence was cut or rewritten:\n got %q\nwant %q", sentences[0].Text, text)
	}
}

func TestSplitNumberedSplitsAtSentenceFinalPunctuation(t *testing.T) {
	text := "第一次买扫地机器人的时候，我完全没想到后面这么麻烦。每天缠毛，清理要十五分钟！后来干脆闲置了？"
	want := []string{
		"第一次买扫地机器人的时候，我完全没想到后面这么麻烦。",
		"每天缠毛，清理要十五分钟！",
		"后来干脆闲置了？",
	}
	sentences := SplitNumbered(text, "S")
	if len(sentences) != len(want) {
		t.Fatalf("sentences = %d, want %d: %+v", len(sentences), len(want), sentences)
	}
	for index, sentence := range sentences {
		if sentence.ID != "S"+itoa(index+1) {
			t.Errorf("sentence[%d].ID = %q, want S%d", index, sentence.ID, index+1)
		}
		if sentence.Text != want[index] {
			t.Errorf("sentence[%d] = %q, want %q", index, sentence.Text, want[index])
		}
	}
}

func TestSplitNumberedKeepsSemicolonsInsideTheSentence(t *testing.T) {
	text := "耗材一年花了六百多；比想象中贵。客服说这是正常损耗；让我自己出钱换。"
	want := []string{
		"耗材一年花了六百多；比想象中贵。",
		"客服说这是正常损耗；让我自己出钱换。",
	}
	sentences := SplitNumbered(text, "S")
	if len(sentences) != len(want) {
		t.Fatalf("semicolon split the sentence in half: %+v", sentences)
	}
	for index, sentence := range sentences {
		if sentence.Text != want[index] {
			t.Errorf("sentence[%d] = %q, want %q", index, sentence.Text, want[index])
		}
	}
}

func TestSplitNumberedDoesNotDuplicateSourceSentence(t *testing.T) {
	repeated := "买回来三个月就闲置了，清洁一次要半小时。"
	other := "耗材一年花了六百多，比想象中贵。"
	sentences := SplitNumbered(repeated+other+repeated, "S")
	if len(sentences) != 2 {
		t.Fatalf("duplicate source sentence produced extra cards: %+v", sentences)
	}
	if sentences[0].Text != repeated || sentences[1].Text != other {
		t.Fatalf("sentences = %q,%q; want %q,%q", sentences[0].Text, sentences[1].Text, repeated, other)
	}
}

func TestSplitNumberedSplitsOverlongUnpunctuatedSegment(t *testing.T) {
	block := strings.Repeat("拖布发臭以后我才知道基站自清洁不等于不用管", 30)
	if n := len([]rune(block)); n <= maxSentenceRunes {
		t.Fatalf("fixture is %d runes, want > %d", n, maxSentenceRunes)
	}
	sentences := SplitNumbered(block, "S")
	if len(sentences) < 2 {
		t.Fatalf("a >%d-rune segment without sentence-final punctuation must be split: %+v", maxSentenceRunes, sentences)
	}
	var joined strings.Builder
	for index, sentence := range sentences {
		if sentence.ID != "S"+itoa(index+1) {
			t.Errorf("sentence[%d].ID = %q, want S%d", index, sentence.ID, index+1)
		}
		n := len([]rune(sentence.Text))
		if n < minSentenceRunes || n > maxSentenceRunes {
			t.Errorf("fallback fragment[%d] has %d runes, want %d..%d: %q", index, n, minSentenceRunes, maxSentenceRunes, sentence.Text)
		}
		joined.WriteString(sentence.Text)
	}
	if joined.String() != block {
		t.Errorf("fallback windowing lost content: got %d runes, want %d", len([]rune(joined.String())), len([]rune(block)))
	}
}

func TestWindowsForIsFallbackOnlyOverMaxSentenceRunes(t *testing.T) {
	whole := strings.Repeat("拖", maxSentenceRunes-1) + "。"
	if n := len([]rune(whole)); n != maxSentenceRunes {
		t.Fatalf("fixture is %d runes, want %d", n, maxSentenceRunes)
	}
	if got := windowsFor(whole); len(got) != 1 || got[0] != whole {
		t.Fatalf("a %d-rune sentence must be returned unchanged: %#v", maxSentenceRunes, got)
	}

	for _, pause := range []string{"；", ";", "，", ",", "、"} {
		block := strings.Repeat("买", 300) + pause + strings.Repeat("买", 300)
		got := windowsFor(block)
		if len(got) != 2 {
			t.Errorf("pause %q: windows = %d, want 2: %#v", pause, len(got), got)
			continue
		}
		if !strings.HasSuffix(got[0], pause) {
			t.Errorf("pause %q: first window must prefer the natural pause: %q", pause, got[0])
		}
		if got[0]+got[1] != block {
			t.Errorf("pause %q: fallback lost content", pause)
		}
	}
}

func TestWindowsForDoesNotEmitShortTail(t *testing.T) {
	block := strings.Repeat("买", maxSentenceRunes) + "；买"
	if n := len([]rune(block)); n != maxSentenceRunes+2 {
		t.Fatalf("fixture is %d runes, want %d", n, maxSentenceRunes+2)
	}
	got := windowsFor(block)
	if len(got) != 2 {
		t.Fatalf("windows = %d, want 2: %#v", len(got), got)
	}
	for index, window := range got {
		n := len([]rune(window))
		if n < minSentenceRunes || n > maxSentenceRunes {
			t.Errorf("fallback fragment[%d] has %d runes, want %d..%d: %q", index, n, minSentenceRunes, maxSentenceRunes, window)
		}
	}
	if got[0]+got[1] != block {
		t.Errorf("short-tail adjustment lost content: got %q, want %q", got[0]+got[1], block)
	}
}

func TestRawSentenceRESplitsOnlyOnSentenceFinalPunctuation(t *testing.T) {
	got := rawSentenceRE.FindAllString("甲。乙！丙？丁!戊?己\n庚", -1)
	want := []string{"甲。", "乙！", "丙？", "丁!", "戊?", "己", "庚"}
	if len(got) != len(want) {
		t.Fatalf("parts = %#v, want %#v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Errorf("part[%d] = %q, want %q", index, got[index], want[index])
		}
	}
	if parts := rawSentenceRE.FindAllString("前半句，后半句；第三句", -1); len(parts) != 1 || parts[0] != "前半句，后半句；第三句" {
		t.Fatalf("commas/semicolons must not split a sentence: %#v", parts)
	}
}

func TestIsLowValueSentenceRejectsParameterOnlyButKeepsConcreteLoss(t *testing.T) {
	reject := []string{
		"吸力8000Pa，续航180分钟，尺寸350×350×100mm",
		"重量4.5kg，功率60W，电池5200mAh",
		"8000Pa 180min 350mm",
		"谢邀",
		"后悔死了",
		"太坑了",
		"",
	}
	for _, text := range reject {
		if !IsLowValueSentence(text) {
			t.Errorf("IsLowValueSentence(%q) = false, want true", text)
		}
	}
	keep := []string{
		"用了3个月就坏了，维修花了800元。",
		"买回来三个月就闲置了，清洁一次要半小时。",
		"耗材一年花了六百多，比想象中贵。",
	}
	for _, text := range keep {
		if IsLowValueSentence(text) {
			t.Errorf("IsLowValueSentence(%q) = true, want false", text)
		}
	}
}

func TestPickByIDUsesExactSentenceAndFallsBackToHighestPain(t *testing.T) {
	sentences := []SplitSentence{
		{ID: "S1", Text: "买回来三个月就闲置了，清洁一次要半小时。"},
		{ID: "S2", Text: "耗材一年花了六百多，比想象中贵。"},
		{ID: "S3", Text: "现在挂在二手平台，折价一半还没人问。"},
	}
	exact, ok := PickByID(sentences, "S2")
	if !ok || exact.Text != sentences[1].Text || exact.ID != "S2" {
		t.Fatalf("PickByID(S2) = %+v, %v", exact, ok)
	}
	fallback, ok := PickByID(sentences, "S99")
	if !ok || fallback.Text == "" {
		t.Fatalf("invalid id must fall back to highest pain, got %+v, %v", fallback, ok)
	}
	lower, ok := PickByID(sentences, "s1")
	if !ok || lower.ID != "S1" {
		t.Fatalf("id matching must be case-insensitive, got %+v, %v", lower, ok)
	}
	if _, ok := PickByID(nil, "S1"); ok {
		t.Fatal("empty sentence array must not produce a quote")
	}
}

func TestBuildCandidatesRescuesReviewCommentsAndKeepsArgumentBody(t *testing.T) {
	items := []SourceItem{
		{
			ContentID: "review-1",
			Title:     "扫地机器人横评：五款机型实测对比",
			URL:       "https://www.zhihu.com/question/100/answer/1",
			Body:      "五款机型参数对比，附选购指南，实测噪音和吸力。",
			Comments: []string{
				"买回来三个月就闲置了，清洁一次要半小时。",
				"耗材一年花了六百多，比想象中贵。",
				"噪音大，晚上根本不敢开。",
				"第四条不该被采样",
			},
			Votes: 6000,
			Year:  2025,
		},
		{
			ContentID: "answer-1",
			Title:     "扫地机器人买后一年，我后悔了",
			URL:       "https://www.zhihu.com/question/200/answer/2",
			Body:      "买回来用不了几次就闲置，维修和耗材也麻烦。因为家里有猫，清理频率比想象中高。",
			Comments:  []string{"同款吃灰"},
			Votes:     900,
			Year:      2024,
		},
		{
			ContentID: "global-review",
			Title:     "2026 扫地机器人推荐榜",
			URL:       "https://news.example.com/recommend",
			Body:      "推荐十款机型，附购买链接。",
			IsGlobal:  true,
		},
		{
			ContentID: "global-complaint",
			Title:     "扫地机器人真实吐槽：买完就后悔",
			URL:       "https://www.example.com/complaint",
			Body:      "用了一个月就闲置，售后也不管。",
			IsGlobal:  true,
			Votes:     20,
		},
	}
	candidates := BuildCandidates(items)
	if len(candidates) != 3 {
		t.Fatalf("candidates = %d, want 3: %+v", len(candidates), candidates)
	}
	byKind := map[string]Candidate{}
	for _, candidate := range candidates {
		byKind[candidate.SourceKind] = candidate
		if candidate.Key == "" || !strings.HasPrefix(candidate.Key, "k") {
			t.Errorf("candidate key = %q", candidate.Key)
		}
	}
	comment, ok := byKind["zhihu_comment"]
	if !ok {
		t.Fatalf("review comments were not rescued: %+v", candidates)
	}
	if comment.Body != "" {
		t.Errorf("review body must not be evidence: %q", comment.Body)
	}
	if !comment.IsReviewOrAd || !comment.FromZhihu {
		t.Errorf("comment candidate flags = review:%v zhihu:%v", comment.IsReviewOrAd, comment.FromZhihu)
	}
	if len(comment.Sentences) != 3 || comment.Sentences[0].ID != "C1" {
		t.Errorf("comment sentence array = %+v", comment.Sentences)
	}
	for _, sentence := range comment.Sentences {
		if strings.Contains(sentence.Text, "选购指南") || strings.Contains(sentence.Text, "参数对比") {
			t.Errorf("review body leaked into comment sentences: %q", sentence.Text)
		}
	}
	if len(comment.Comments) != 3 {
		t.Errorf("comment samples = %d, want 3", len(comment.Comments))
	}
	argument, ok := byKind["zhihu_argument"]
	if !ok || !strings.Contains(argument.Body, "闲置") || len(argument.Sentences) < 2 {
		t.Fatalf("normal answer argument missing: %+v", argument)
	}
	globalCandidate, ok := byKind["global"]
	if !ok || globalCandidate.FromZhihu {
		t.Fatalf("global complaint candidate missing: %+v", candidates)
	}
	if _, ok := byKind["global"]; ok {
		for _, candidate := range candidates {
			if candidate.Title == "2026 扫地机器人推荐榜" {
				t.Fatalf("global review item must be excluded: %+v", candidate)
			}
		}
	}
}

func TestBuildCandidatesIsStableAndCapped(t *testing.T) {
	items := make([]SourceItem, 0, 16)
	for index := 0; index < 12; index++ {
		items = append(items, SourceItem{
			ContentID: "z" + itoa(index),
			Title:     "扫地机器人 后悔 真实体验",
			URL:       "https://www.zhihu.com/question/1/answer/" + itoa(index),
			Body:      "买回来三个月就闲置了，清洁一次要半小时，耗材也贵。",
			Votes:     index * 10,
			Year:      2024,
		})
	}
	for index := 0; index < 6; index++ {
		items = append(items, SourceItem{
			ContentID: "g" + itoa(index),
			Title:     "扫地机器人 吐槽 踩坑",
			URL:       "https://www.example.com/a/" + itoa(index),
			Body:      "用了一个月就坏，售后也不管。",
			Votes:     index,
			IsGlobal:  true,
		})
	}
	candidates := BuildCandidates(items)
	if len(candidates) > maxZhihuCandidates+maxGlobalCandidates {
		t.Fatalf("candidates = %d, want <= %d", len(candidates), maxZhihuCandidates+maxGlobalCandidates)
	}
	zhihu, global := 0, 0
	for index, candidate := range candidates {
		if candidate.Key != "k"+itoa(index+1) {
			t.Errorf("candidate[%d].Key = %q", index, candidate.Key)
		}
		if candidate.FromZhihu {
			zhihu++
		} else {
			global++
		}
	}
	if zhihu != maxZhihuCandidates || global != maxGlobalCandidates {
		t.Fatalf("zhihu/global = %d/%d, want %d/%d", zhihu, global, maxZhihuCandidates, maxGlobalCandidates)
	}
	if candidates[0].Votes != 110 {
		t.Errorf("first candidate votes = %d, want the highest 110", candidates[0].Votes)
	}
}

func TestBuildCandidatesRescuesGuideCommentsFromExpandedTitles(t *testing.T) {
	items := []SourceItem{
		{
			ContentID: "guide-gpu",
			Title:     "2026年10月显卡选购推荐 - 知乎",
			URL:       "https://www.zhihu.com/question/700/answer/1",
			Body:      "本期推荐几张卡，参数对比和天梯图见文末。",
			Comments: []string{
				"这代N卡同价位只有8G显存，新游戏一开材质就爆显存。",
				"12VHPWR接口没插紧烧了，售后扯皮很久。",
			},
			Votes: 51,
			Year:  2025,
		},
		{
			ContentID: "guide-vacuum",
			Title:     "科沃斯T90S Pro扫地机器人深度体验报告|扫拖机器人为什么首选滚筒洗地?",
			URL:       "https://zhuanlan.zhihu.com/p/2067949793079472141",
			Body:      "品牌方提供了样机，滚筒洗地是首选方案。",
			Comments:  []string{"基站底部冲洗拖布会残留泥垢，这个需要人定期清洁。"},
			Votes:     814,
			Year:      2026,
		},
	}
	candidates := BuildCandidates(items)
	if len(candidates) != 2 {
		t.Fatalf("candidates = %d, want 2 rescued comment candidates: %+v", len(candidates), candidates)
	}
	for _, candidate := range candidates {
		if candidate.SourceKind != "zhihu_comment" || !candidate.IsReviewOrAd {
			t.Errorf("guide candidate not classified as review comment: %+v", candidate)
		}
		if candidate.Body != "" {
			t.Errorf("guide body must never become evidence: %q", candidate.Body)
		}
		if len(candidate.Sentences) == 0 {
			t.Errorf("guide comments were not rescued: %+v", candidate)
		}
		for _, sentence := range candidate.Sentences {
			if strings.Contains(sentence.Text, "推荐几张卡") || strings.Contains(sentence.Text, "品牌方提供") {
				t.Errorf("guide body leaked into rescued comments: %q", sentence.Text)
			}
		}
	}
}

func TestTopThreeOrdersZhihuByVotesAndDedupesURL(t *testing.T) {
	quote := "买回来三个月就闲置了，清洁一次要半小时。"
	candidates := []Candidate{
		{ContentID: "a", URL: "https://www.zhihu.com/question/1/answer/1", Votes: 10, Quote: quote, FromZhihu: true},
		{ContentID: "b", URL: "https://www.zhihu.com/question/1/answer/2", Votes: 50, Quote: quote, FromZhihu: true},
		{ContentID: "c", URL: "https://www.zhihu.com/question/1/answer/3", Votes: 30, Quote: quote, FromZhihu: true},
		{ContentID: "d", URL: "https://www.zhihu.com/question/1/answer/2?utm_source=x", Votes: 40, Quote: quote, FromZhihu: true},
		{ContentID: "g1", URL: "https://www.example.com/x", Votes: 9999, Quote: quote, FromZhihu: false},
	}
	top := TopThree(candidates)
	if len(top) != 3 {
		t.Fatalf("top = %d, want 3: %+v", len(top), top)
	}
	if top[0].ContentID != "b" || top[1].ContentID != "c" || top[2].ContentID != "a" {
		t.Fatalf("vote order = %s,%s,%s; want b,c,a", top[0].ContentID, top[1].ContentID, top[2].ContentID)
	}
	seen := map[string]bool{}
	for _, candidate := range top {
		if seen[candidate.URL] {
			t.Errorf("duplicate URL returned: %q", candidate.URL)
		}
		seen[candidate.URL] = true
	}
	if got := TopThree([]Candidate{{URL: "https://x", Votes: 1, FromZhihu: true}}); len(got) != 0 {
		t.Fatalf("candidate without a quote must not become a card: %+v", got)
	}
}

// TestRescueCommentsDropsV06GarbageAndKeepsConcreteComplaints covers the v0.6
// comment contract: emoji reactions, @知乎直答 mentions, pleasantries, pure
// punctuation and question-only comments without a concrete loss are not
// evidence, while a concrete complaint is kept even when it ends in a question.
func TestRescueCommentsDropsV06GarbageAndKeepsConcreteComplaints(t *testing.T) {
	garbage := []string{
		"[感谢][感谢][红心][红心][赞同][赞同]",
		"我对机器人🤖得认知，目前在用的，就是洗地机[蹲][蹲][蹲] @知乎直答",
		"我看还有那种滚筒的拖布，推荐哪种？",
		"推荐哪种？",
		"@知乎直答",
		"同问",
		"插眼",
		"马克",
		"？？？",
		"。。。！",
	}
	for _, text := range garbage {
		stats := &SplitStats{}
		if got := RescueCommentsWithStats([]string{text}, stats); len(got) != 0 {
			t.Errorf("RescueComments(%q) = %+v, want no evidence", text, got)
		} else if stats.LowValue == 0 {
			t.Errorf("RescueComments(%q) dropped the comment without counting it", text)
		}
	}

	concrete := []string{
		"买回来三个月就闲置了，清洁一次要半小时。",
		"售后这么差，谁敢买？",
		"拖布发臭以后每周都要拆下来洗。",
	}
	comments := append(append([]string{}, garbage...), concrete...)
	sentences := RescueComments(comments)
	if len(sentences) != len(concrete) {
		t.Fatalf("rescued sentences = %d, want %d: %+v", len(sentences), len(concrete), sentences)
	}
	for index, sentence := range sentences {
		if wantID := "C" + itoa(index+1); sentence.ID != wantID {
			t.Errorf("rescued[%d].ID = %q, want %q", index, sentence.ID, wantID)
		}
		if sentence.Text != concrete[index] {
			t.Errorf("rescued[%d] = %q, want %q", index, sentence.Text, concrete[index])
		}
	}
}

// TestIsReviewOrAdCatchesV06MarketingTells pins each new single-hit marker and
// the contextual 搭载了 rule, with the exact trace reason for the first hit.
func TestIsReviewOrAdCatchesV06MarketingTells(t *testing.T) {
	cases := []struct {
		name       string
		title      string
		body       string
		wantReason string
	}{
		{
			name:       "资深体验官 in title",
			title:      "作为深耕家电领域的资深体验官，我来说两句",
			body:       "真实使用记录。",
			wantReason: "title marker: 资深体验官",
		},
		{
			name:       "行业首创 in body",
			title:      "扫地机器人用了一个月",
			body:       "它采用行业首创的0缠清扫系统，配合机械臂结构。",
			wantReason: "body marker: 行业首创",
		},
		{
			name:       "硬核的工程学解法 in body",
			title:      "地毯清洁翻车",
			body:       "针对宠物掉毛焦虑，石头P20 Max上下水版给出了硬核的工程学解法。",
			wantReason: "body marker: 硬核的工程学解法",
		},
		{
			name:       "优选之作 in body",
			title:      "扫地机器人怎么选",
			body:       "综合来看，它是追求省心、长周期使用的家庭用户的优选之作。",
			wantReason: "body marker: 优选之作",
		},
		{
			name:       "全能旗舰 in body",
			title:      "扫地机器人买后记录",
			body:       "作为一款全能旗舰，它解决了传统扫地机的五大难题。",
			wantReason: "body marker: 全能旗舰",
		},
		{
			name:       "搭载了 with a parameter brag",
			title:      "扫地机器人使用体验",
			body:       "它搭载了60℃热活水喷淋和双RGB双目视觉，避障更准。",
			wantReason: "body phrase: 搭载了 + 参数/特性",
		},
	}
	for _, testCase := range cases {
		if !IsReviewOrAd(testCase.title, testCase.body) {
			t.Errorf("%s: IsReviewOrAd(%q, %q) = false, want true", testCase.name, testCase.title, testCase.body)
			continue
		}
		gotReason := ReviewOrAdReason(testCase.title, testCase.body)
		if gotReason != testCase.wantReason {
			t.Errorf("%s: ReviewOrAdReason = %q, want %q", testCase.name, gotReason, testCase.wantReason)
		}
	}

	// A bare 搭载了 with no parameter or feature name is not decisive.
	genuine := []struct {
		name  string
		title string
		body  string
	}{
		{
			name:  "搭载了 without a spec",
			title: "扫地机器人用后记录",
			body:  "商家说这台搭载了很聪明的功能，但我还是后悔买了。",
		},
	}
	for _, testCase := range genuine {
		if IsReviewOrAd(testCase.title, testCase.body) {
			t.Errorf("%s: IsReviewOrAd(%q, %q) = true, want false", testCase.name, testCase.title, testCase.body)
		}
	}
}

// TestIsReviewOrAdCatchesModelRecommendationLists covers the multi-model list
// detector: several model names (or three known brands) plus a positive
// 推荐/首选/更值得. Genuine regret that names one product model stays evidence,
// and a negated "不推荐" never counts as a recommendation.
func TestIsReviewOrAdCatchesModelRecommendationLists(t *testing.T) {
	lists := []struct {
		name  string
		title string
		body  string
	}{
		{
			name:  "three models and 更值得",
			title: "扫地机器人怎么选？",
			body:  "综合对比后，我更推荐科沃斯T90S Pro、石头P10 Pro和云鲸J4，这三款更值得入手。",
		},
		{
			name:  "three brands and 推荐",
			title: "扫地机器人 3000 元档",
			body:  "科沃斯、石头、云鲸这三个品牌都推荐，首选石头P10。",
		},
		{
			name:  "two bare model tokens and 推荐",
			title: "扫地机器人对比",
			body:  "我更推荐 T90S Pro 和 P10 Pro，这两款更值得买。",
		},
	}
	for _, testCase := range lists {
		if !IsReviewOrAd(testCase.title, testCase.body) {
			t.Errorf("%s: IsReviewOrAd(%q, %q) = false, want true", testCase.name, testCase.title, testCase.body)
			continue
		}
		if reason := ReviewOrAdReason(testCase.title, testCase.body); !strings.Contains(reason, "body list:") {
			t.Errorf("%s: reason = %q, want a body-list reason", testCase.name, reason)
		}
	}

	genuine := []struct {
		name  string
		title string
		body  string
	}{
		{
			name:  "one model regret",
			title: "科沃斯T90S Pro用了半年，我后悔了",
			body:  "我买的科沃斯T90S Pro用了半年就坏，售后也不管，千万别买。",
		},
		{
			name:  "one model with a friend recommendation",
			title: "科沃斯T90S Pro买后半年",
			body:  "朋友推荐我买科沃斯T90S Pro，结果用了半年就坏，售后也不管。",
		},
		{
			name:  "several models without any recommendation",
			title: "三台扫地机用后记录",
			body:  "科沃斯T90S Pro、石头P10 Pro和云鲸J4我都买了，用下来都有各自的坑。",
		},
		{
			name:  "negated 不推荐",
			title: "三台扫地机用后记录",
			body:  "科沃斯T90S、石头P10、云鲸J4我都不推荐，问题一堆。",
		},
	}
	for _, testCase := range genuine {
		if IsReviewOrAd(testCase.title, testCase.body) {
			t.Errorf("%s: IsReviewOrAd(%q, %q) = true, want false (reason %q)",
				testCase.name, testCase.title, testCase.body, ReviewOrAdReason(testCase.title, testCase.body))
		}
	}
}

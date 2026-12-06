package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"fanzhesou/internal/model"
	"fanzhesou/internal/verify"
)

func TestClarifyShapeSelfHealAndCache(t *testing.T) {
	store := newFakeStore()
	cache := newFakeCache()
	llm := newFakeLLM(t, func(string, string) string {
		return "```json\n" + clarifyJSON + "\n```\n以上是问题。"
	})
	svc := newService(t, store, cache, llm, nil)

	questions, err := svc.Clarify(context.Background(), testDecision("想买一台扫地机器人，预算三千，租房"), "")
	if err != nil {
		t.Fatalf("Clarify: %v", err)
	}
	if len(questions) != 3 {
		t.Fatalf("questions = %d, want 3", len(questions))
	}
	for index, question := range questions {
		if question.ID != "q"+string(rune('1'+index)) {
			t.Errorf("question %d id = %q", index, question.ID)
		}
		if utf8.RuneCountInString(question.Text) > 80 {
			t.Errorf("question too long: %q", question.Text)
		}
		if countHan(question.Text) == 0 {
			t.Errorf("question not Chinese: %q", question.Text)
		}
		if verify.ContainsAISlop(question.Text) {
			t.Errorf("question contains slop: %q", question.Text)
		}
		if containsAny(question.Text, timingBiasQuestionMarkers) {
			t.Errorf("question is buy-timing biased: %q", question.Text)
		}
		if len(question.Chips) < 3 || len(question.Chips) > 4 {
			t.Errorf("chips = %d: %v", len(question.Chips), question.Chips)
		}
		for _, chip := range question.Chips {
			if utf8.RuneCountInString(chip) > 20 || verify.ContainsAISlop(chip) {
				t.Errorf("bad chip %q", chip)
			}
		}
		if !question.AllowExtra {
			t.Error("AllowExtra must be true")
		}
	}

	// The second call must come from the six-hour clarification cache. v0.6
	// Clarify is a single heuristic LLM call: no planner call, no pre-probe.
	if _, err := svc.Clarify(context.Background(), testDecision("想买一台扫地机器人，预算三千，租房"), ""); err != nil {
		t.Fatalf("cached Clarify: %v", err)
	}
	if got := llm.callCount(); got != 1 {
		t.Fatalf("LLM calls = %d, want 1 (single heuristic clarify; second call cache-hit)", got)
	}
}

func TestClarifyFallsBackToScenarioBank(t *testing.T) {
	cache := newFakeCache()
	llm := newFakeLLM(t, func(string, string) string {
		return `{"questions":[{"id":"q1","text":"请先定义你说的值不值得？","chips":["是","否","看情况"]}]}`
	})
	svc := newService(t, newFakeStore(), cache, llm, nil)

	questions, err := svc.Clarify(context.Background(), testDecision("该不该辞职去读研"), "")
	if err != nil {
		t.Fatalf("Clarify fallback: %v", err)
	}
	if len(questions) != 3 {
		t.Fatalf("fallback questions = %d, want 3", len(questions))
	}
	joined := ""
	for _, question := range questions {
		joined += question.Text + " "
		if verify.ContainsAISlop(question.Text) || !isHighSignalQuestion(question.Text, deriveTopic("该不该辞职去读研")) {
			t.Errorf("fallback question is low quality: %q", question.Text)
		}
	}
	if !containsAny(joined, []string{"三年", "不能接受", "试错"}) {
		t.Errorf("career/study fallback must ask the 3-year bottom line: %q", joined)
	}
	if got := llm.callCount(); got != 1 {
		t.Fatalf("LLM calls = %d, want 1 (single clarify call)", got)
	}
}

func TestClarifyMalformedJSONFallsBack(t *testing.T) {
	llm := newFakeLLM(t, func(string, string) string { return "this is not json" })
	svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)
	questions, err := svc.Clarify(context.Background(), testDecision("要不要买一台咖啡机"), "")
	if err != nil {
		t.Fatalf("Clarify malformed fallback: %v", err)
	}
	if len(questions) != 3 {
		t.Fatalf("questions = %d, want 3", len(questions))
	}
}

func TestClarifyNoKeyRespectsDemoFallback(t *testing.T) {
	cache := newFakeCache()
	offline := New(Deps{Store: newFakeStore(), Cache: cache})
	if _, err := offline.Clarify(context.Background(), testDecision("要不要买扫地机器人"), ""); !errors.Is(err, ErrLLMUnavailable) {
		t.Fatalf("Clarify without key/demo = %v, want ErrLLMUnavailable", err)
	}
	demo := New(Deps{Store: newFakeStore(), Cache: cache, AllowDemoFallback: true})
	questions, err := demo.Clarify(context.Background(), testDecision("要不要买扫地机器人"), "")
	if err != nil || len(questions) != 3 {
		t.Fatalf("demo Clarify = %d, %v", len(questions), err)
	}
}

func TestClarifyScenarioBankShapeForEveryCategory(t *testing.T) {
	decisions := []string{
		"要不要买一台扫地机器人",
		"该不该辞职去读研",
		"要不要报一个三万块的课程",
		"要不要在杭州买房",
		"要不要拿十万块开咖啡店",
		"要不要和对象结婚",
		"要不要搬去另一个城市",
	}
	for _, text := range decisions {
		questions := validateQuestions(scenarioQuestions(text), text)
		if len(questions) != 3 {
			t.Fatalf("%q scenario questions = %d", text, len(questions))
		}
		for _, question := range questions {
			if utf8.RuneCountInString(question.Text) > 80 {
				t.Errorf("%q question too long: %q", text, question.Text)
			}
			if verify.ContainsAISlop(question.Text) || identityQuestionRE.MatchString(question.Text) {
				t.Errorf("%q question blocked: %q", text, question.Text)
			}
			if len(question.Chips) < 3 || len(question.Chips) > 4 {
				t.Errorf("%q chips = %v", text, question.Chips)
			}
			if strings.Contains(question.Text, "可以展开") || strings.Contains(question.Text, "请先定义") {
				t.Errorf("%q generic question: %q", text, question.Text)
			}
		}
	}
}

func TestClarifyScenarioBankNeverInfersIdentity(t *testing.T) {
	for _, question := range scenarioQuestions("要不要辞职") {
		if identityQuestionRE.MatchString(question.Text) {
			t.Errorf("identity question: %q", question.Text)
		}
		for _, chip := range question.Chips {
			if len([]rune(chip)) > 20 {
				t.Errorf("chip too long: %q", chip)
			}
		}
	}
}

func TestClarifyCarQuestionsCoverMoneyChargingAndSpace(t *testing.T) {
	text := "想买小米SU7，担心没私桩，一家五口"
	questions := validateQuestions(domainFallbackQuestions(text, ""), text)
	if len(questions) != 3 {
		t.Fatalf("car fallback questions = %d, want 3", len(questions))
	}
	if !strings.Contains(questions[0].Text, "全款") || !strings.Contains(questions[0].Text, "分期") {
		t.Errorf("large-ticket q1 must ask financial capacity without probing privacy: %q", questions[0].Text)
	}
	if !strings.Contains(questions[1].Text, "充电") {
		t.Errorf("car q2 must ask charging conditions: %q", questions[1].Text)
	}
	if !strings.Contains(questions[2].Text, "空间") && !strings.Contains(questions[2].Text, "后排") {
		t.Errorf("car q3 must ask space/passengers: %q", questions[2].Text)
	}
	for _, question := range questions {
		if containsAny(question.Text, timingBiasQuestionMarkers) {
			t.Errorf("car question is buy-timing biased: %q", question.Text)
		}
	}
}

func TestClarifyCompareQuestionsAreAsymmetric(t *testing.T) {
	text := "买A卡还是N卡，主要打游戏"
	questions := validateQuestions(domainFallbackQuestions(text, ""), text)
	if len(questions) != 3 {
		t.Fatalf("compare fallback questions = %d, want 3", len(questions))
	}
	bothSides := 0
	for _, question := range questions {
		if strings.Contains(question.Text, "A卡") && strings.Contains(question.Text, "N卡") {
			bothSides++
		}
		if strings.Contains(question.Text, "买不买") || strings.Contains(question.Text, "要不要买") {
			t.Errorf("compare question collapsed to buy_or_not: %q", question.Text)
		}
	}
	if bothSides < 2 {
		t.Errorf("compare questions must span both options, got %d of 3: %+v", bothSides, questions)
	}
	if !strings.Contains(questions[2].Text, "换回") {
		t.Errorf("compare fallback must ask the switch-back cost: %q", questions[2].Text)
	}
}

func TestClarifySmallConsumerDoesNotAskSavings(t *testing.T) {
	text := "要不要买一台咖啡机"
	questions := validateQuestions(domainFallbackQuestions(text, ""), text)
	if len(questions) != 3 {
		t.Fatalf("small consumer fallback questions = %d, want 3", len(questions))
	}
	joined := ""
	for _, question := range questions {
		joined += question.Text + " "
	}
	if containsAny(joined, []string{"存款", "积蓄", "月薪", "年薪", "可支配现金"}) {
		t.Errorf("small consumer questions must not probe savings: %q", joined)
	}
	if !containsAny(joined, []string{"多久用一次", "维护", "替代"}) {
		t.Errorf("small consumer questions must ask idle/maintenance/frequency: %q", joined)
	}
}

func TestClarifyRejectsBuyTimingQuestions(t *testing.T) {
	text := "想买小米SU7"
	valid := func(id, question string, chips ...string) model.ClarifyQuestion {
		return model.ClarifyQuestion{ID: id, Text: question, Chips: chips, AllowExtra: true}
	}
	good := []model.ClarifyQuestion{
		valid("q1", "这笔钱是全款轻松拿下，还是需要分期/动用大部分积蓄？", "全款轻松", "需要分期", "动用大部分积蓄", "还没算过"),
		valid("q2", "你平时靠什么充电，有没有私人充电桩？", "有私人充电桩", "小区能装但没装", "只能公共充电", "公司单位能充"),
	}
	if got := validateQuestions(append(append([]model.ClarifyQuestion(nil), good...),
		valid("q3", "你打算什么时候买这辆车？", "本月", "下月", "年底", "没定")), text); len(got) != 0 {
		t.Errorf("a 3-question set with a buy-timing question must be rejected, got %+v", got)
	}
	full := append(append([]model.ClarifyQuestion(nil), good...),
		valid("q3", "后排经常坐满人吗，空间对你重要吗？", "经常坐满人", "偶尔坐人", "基本自己开", "主要接送孩子"))
	if got := validateQuestions(full, text); len(got) != 3 {
		t.Errorf("control set without timing bias should pass, got %d", len(got))
	}
	selection := append(append([]model.ClarifyQuestion(nil), good...),
		valid("q3", "A卡和N卡怎么选？", "看评测", "问朋友", "自己试", "还没想"))
	if got := validateQuestions(selection, "想买A卡还是N卡"); len(got) != 0 {
		t.Errorf("purchase selection question must be rejected: %+v", got)
	}
	for _, question := range []string{"要不要等新款？", "买哪款配置更划算？", "你打算什么时候入手？"} {
		if isHighSignalQuestion(question, "汽车") {
			t.Errorf("buy-timing question passed high-signal check: %q", question)
		}
	}
}

func TestClarifyVagueMarkersAllowDecisionFraming(t *testing.T) {
	for _, marker := range []string{"要不要", "能不能接受", "为什么"} {
		for _, vague := range vagueClarifyMarkers {
			if vague == marker {
				t.Errorf("vagueClarifyMarkers still blocks %q", marker)
			}
		}
	}
	for _, text := range []string{
		"这台车你能不能接受没有私桩？",
		"要不要为了这个功能现在就换？",
	} {
		if !isHighSignalQuestion(text, "汽车") {
			t.Errorf("decision framing rejected: %q", text)
		}
	}
}

func TestClarifyIdentityRegexOnlyBlocksPrivacyProbes(t *testing.T) {
	blocked := []string{
		"你今年多大？",
		"你的年龄是多少？",
		"你的性别是？",
		"你结婚了吗？",
		"有孩子吗？",
		"你的月薪是多少？",
		"你月薪3万吗？",
	}
	for _, text := range blocked {
		if !identityQuestionRE.MatchString(text) {
			t.Errorf("privacy probe not blocked: %q", text)
		}
	}
	allowed := []string{
		"这笔钱是全款轻松拿下，还是需要分期/动用大部分积蓄？",
		"买车后预算压力大不大，月供能承受吗？",
		"首付和月供占家庭现金流多少？",
		"后排经常坐满人吗，空间对你重要吗？",
	}
	for _, text := range allowed {
		if identityQuestionRE.MatchString(text) {
			t.Errorf("financial-capacity question wrongly blocked: %q", text)
		}
	}
}

// The v0.6 acceptance run caught a cache-poisoning failure: a keyless demo
// instance wrote deterministic fallback questions into the shared Redis under a
// key that carried no engine mode, and the later LLM-backed run was served those
// cached questions. A fallback answer must never be cached.
func TestClarifyFallbackIsNotCached(t *testing.T) {
	ctx := context.Background()
	cache := newFakeCache()
	demo := New(Deps{Store: newFakeStore(), Cache: cache, AllowDemoFallback: true})
	fallbackQuestions, err := demo.Clarify(ctx, testDecision("要不要买扫地机器人"), "")
	if err != nil || len(fallbackQuestions) != 3 {
		t.Fatalf("demo Clarify = %d, %v", len(fallbackQuestions), err)
	}

	llm := newFakeLLM(t, func(string, string) string { return clarifyJSON })
	svc := newService(t, newFakeStore(), cache, llm, nil)
	questions, err := svc.Clarify(ctx, testDecision("要不要买扫地机器人"), "")
	if err != nil || len(questions) != 3 {
		t.Fatalf("LLM-backed Clarify = %d, %v", len(questions), err)
	}
	if got := llm.callCount(); got != 1 {
		t.Fatalf("LLM calls = %d, want 1: a cached fallback must not be served to an LLM-backed service", got)
	}
}

func TestClarifySmallConsumerFallbackAsksIdleAndMaintenance(t *testing.T) {
	text := "要不要买一台扫地机器人"
	questions := validateQuestions(domainFallbackQuestions(text, ""), text)
	if len(questions) != 3 {
		t.Fatalf("fallback questions = %d, want 3", len(questions))
	}
	joined := ""
	for _, question := range questions {
		joined += question.Text + " "
		if identityQuestionRE.MatchString(question.Text) {
			t.Errorf("small-consumer fallback probes identity: %q", question.Text)
		}
	}
	if !containsAny(joined, []string{"多久用一次", "吃灰", "用一次"}) {
		t.Errorf("small-consumer fallback must ask about usage frequency/idle: %q", joined)
	}
	if !containsAny(joined, []string{"维护", "清理", "耗材"}) {
		t.Errorf("small-consumer fallback must ask about maintenance cost: %q", joined)
	}
}

// The same acceptance run showed the model answering a cheap everyday purchase
// with a large-ticket payment question and no upkeep question. The deterministic
// guard must correct that on the model path too, while keeping one of the
// model's own category questions.
func TestClarifyLargeTicketDeviceKeepsFinancialAndHardConstraint(t *testing.T) {
	devices := []string{
		"我预算2万想买一台相机",
		"想买一台投影仪放客厅",
		"2万预算买一台笔记本",
	}
	for _, text := range devices {
		if isSmallConsumerDecision(text) {
			t.Errorf("%q was misclassified as a small everyday purchase", text)
		}
		questions := validateQuestions(domainFallbackQuestions(text, ""), text)
		if len(questions) != 3 {
			t.Fatalf("%q fallback questions = %d, want 3", text, len(questions))
		}
		joined := ""
		for _, question := range questions {
			joined += question.Text + " "
		}
		if !containsAny(joined, []string{"全款", "分期", "积蓄", "月供", "首付"}) {
			t.Errorf("%q must ask financial capacity: %q", text, joined)
		}
		if !containsAny(joined, []string{"画幅", "镜头", "亮度", "投射", "性能", "重量", "屏幕", "便携"}) {
			t.Errorf("%q must ask its category hard constraint: %q", text, joined)
		}
		guarded := applyClarifyGuards(questions, text, fallbackPlan(text, nil))
		if len(guarded) != 3 {
			t.Fatalf("%q guarded questions = %d, want 3", text, len(guarded))
		}
		guardedJoined := ""
		for _, question := range guarded {
			guardedJoined += question.Text + " "
		}
		if !containsAny(guardedJoined, []string{"全款", "分期", "积蓄", "月供"}) {
			t.Errorf("%q guard collapsed the financial question: %q", text, guardedJoined)
		}
	}
}

func TestClarifyCarGuardRequiresMoneyChargingAndSpace(t *testing.T) {
	text := "想买小米SU7"
	modelQuestions := []model.ClarifyQuestion{
		{ID: "q1", Text: "你平时靠什么充电，有没有固定车位？", Chips: []string{"有固定车位", "只能公共充电", "公司能充"}, AllowExtra: true},
		{ID: "q2", Text: "后排经常坐满人吗，空间对你重要吗？", Chips: []string{"经常坐满", "偶尔坐人", "基本自己开"}, AllowExtra: true},
		{ID: "q3", Text: "你更喜欢哪一种车身颜色？", Chips: []string{"白色", "黑色", "灰色"}, AllowExtra: true},
	}
	guarded := applyClarifyGuards(modelQuestions, text, fallbackPlan(text, nil))
	if len(guarded) != 3 {
		t.Fatalf("car guarded questions = %d, want 3", len(guarded))
	}
	joined := ""
	for _, question := range guarded {
		joined += question.Text + " "
	}
	for _, want := range []string{"全款", "分期", "充电", "空间"} {
		if !strings.Contains(joined, want) {
			t.Errorf("car guard lost %q: %q", want, joined)
		}
	}
}

func TestClarifyHousingGuardRequiresMoneySettlementAndCommute(t *testing.T) {
	text := "要不要在杭州买房"
	modelQuestions := []model.ClarifyQuestion{
		{ID: "q1", Text: "通勤和学区你最看重哪个？", Chips: []string{"通勤时间", "学区", "居住面积"}, AllowExtra: true},
		{ID: "q2", Text: "你喜欢什么样的装修风格？", Chips: []string{"简约", "原木", "现代"}, AllowExtra: true},
		{ID: "q3", Text: "未来3-5年你确定定居这个城市吗？", Chips: []string{"确定定居", "可能换城市", "还没想好"}, AllowExtra: true},
	}
	guarded := applyClarifyGuards(modelQuestions, text, fallbackPlan(text, nil))
	if len(guarded) != 3 {
		t.Fatalf("housing guarded questions = %d, want 3", len(guarded))
	}
	joined := ""
	for _, question := range guarded {
		joined += question.Text + " "
	}
	for _, want := range []string{"全款", "分期", "定居", "通勤", "学区"} {
		if !strings.Contains(joined, want) {
			t.Errorf("housing guard lost %q: %q", want, joined)
		}
	}
}

func TestClarifyGuardsLeaveCareerQuestionsAlone(t *testing.T) {
	text := "该不该辞职去读研"
	questions := validateQuestions(domainFallbackQuestions(text, ""), text)
	if len(questions) != 3 {
		t.Fatalf("career fallback questions = %d, want 3", len(questions))
	}
	guarded := applyClarifyGuards(questions, text, fallbackPlan(text, nil))
	if len(guarded) != 3 {
		t.Fatalf("career guarded questions = %d, want 3", len(guarded))
	}
	for index := range questions {
		if guarded[index].Text != questions[index].Text {
			t.Errorf("career question %d was rewritten: %q -> %q", index, questions[index].Text, guarded[index].Text)
		}
	}
}

func TestClarifyGuardsStillKeepVacuumSmallConsumerBank(t *testing.T) {
	text := "要不要买一台扫地机器人"
	if !isSmallConsumerDecision(text) {
		t.Fatalf("%q must remain a small-consumer decision", text)
	}
	questions := validateQuestions(domainFallbackQuestions(text, ""), text)
	joined := ""
	for _, question := range questions {
		joined += question.Text + " "
	}
	if !containsAny(joined, []string{"多久用一次", "维护", "清理"}) {
		t.Fatalf("vacuum questions lost idle/upkeep: %q", joined)
	}
	if containsAny(joined, []string{"全款", "分期", "积蓄", "月供"}) {
		t.Fatalf("vacuum questions probe payment capacity: %q", joined)
	}
}

// The acceptance run showed the model answering a cheap everyday purchase with
// a large-ticket payment question and no upkeep question. The deterministic guard
// must correct that on the model path too, while keeping one category question.
func TestClarifySmallConsumerLlmAnswerIsCorrected(t *testing.T) {
	llm := newFakeLLM(t, func(string, string) string {
		return `{"questions":[
{"id":"q1","text":"这笔钱是全款轻松拿下，还是需要分期或动用大部分积蓄？","chips":["全款轻松","需要分期","动用大部分积蓄","还没算过总账"],"allow_extra":true},
{"id":"q2","text":"如果买回来一年只用几次，你能接受它占着钱和空间吗？","chips":["能接受","会心疼钱","会嫌占地方","完全不能接受"],"allow_extra":true},
{"id":"q3","text":"不买它的话，你现在的替代方案够用吗？","chips":["完全够用","勉强凑合","明显不够","根本没有替代"],"allow_extra":true}]}`
	})
	svc := newService(t, newFakeStore(), newFakeCache(), llm, nil)
	questions, err := svc.Clarify(context.Background(), testDecision("我要不要买一个扫地机器人"), "")
	if err != nil {
		t.Fatalf("Clarify: %v", err)
	}
	if len(questions) != 3 {
		t.Fatalf("questions = %d, want 3", len(questions))
	}
	joined := ""
	for _, question := range questions {
		joined += question.Text + " "
	}
	if containsAny(joined, []string{"全款", "分期", "积蓄", "月供", "首付"}) {
		t.Errorf("small-consumer questions must not probe payment capacity: %q", joined)
	}
	if !containsAny(joined, []string{"多久用一次"}) {
		t.Errorf("small-consumer questions must ask usage frequency: %q", joined)
	}
	if !containsAny(joined, []string{"维护", "清理", "耗材"}) {
		t.Errorf("small-consumer questions must ask upkeep: %q", joined)
	}
}

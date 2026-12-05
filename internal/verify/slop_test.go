package verify

import (
	"strings"
	"testing"
)

func TestContainsAISlopTherapistRegister(t *testing.T) {
	blocked := []string{
		"你真正在意的是价格，还是使用频率？",
		"先别纠结买不买，先看成本。",
		"把预算上限写下来。",
		"把预算上限和止损时间写下来。",
		"写下来，三个月后再看。",
		"我不替你做决定。",
		"我不替你下结论。",
		"不妨先租一台试试。",
		"你要理性权衡利弊。",
		"给自己留出三个月的缓冲。",
		"至少今晚，把止损时间写下来。",
	}
	for _, text := range blocked {
		if !ContainsAISlop(text) {
			t.Errorf("expected therapist slop in %q", text)
		}
	}
}

func TestPromptBlacklistMentionsTherapistPhrases(t *testing.T) {
	blacklist := PromptBlacklist()
	for _, phrase := range []string{
		"你真正在意的是", "先别纠结", "把预算上限", "写下来",
		"我不替你做决定", "我不替你下结论", "不妨先", "理性权衡",
		"给自己留出", "止损时间写下来",
	} {
		if !strings.Contains(blacklist, phrase) {
			t.Errorf("PromptBlacklist missing therapist phrase %q", phrase)
		}
	}
}

func TestSanitizeTextTherapistPhrasesBecomeNeutral(t *testing.T) {
	cases := []string{
		"你真正在意的是价格，还是使用频率？",
		"先别纠结买不买，先看成本。",
		"把预算上限和止损时间写下来。",
		"我不替你做决定，你理性权衡吧。",
		"不妨先给自己留出三个月的缓冲。",
	}
	for _, input := range cases {
		got := SanitizeText(input)
		if got == "" {
			t.Errorf("SanitizeText(%q) returned empty", input)
			continue
		}
		if ContainsAISlop(got) {
			t.Errorf("SanitizeText(%q) still contains slop: %q", input, got)
		}
	}
}

func TestNormalTechnicalTextStillPassesTherapistRules(t *testing.T) {
	allowed := []string{
		"线上系统稳定性不能全靠 AI 保证。",
		"稳定器、稳态和稳定性是三个不同概念。",
		"确认了订单金额和退款政策。",
		"我跟踪了三个月的二手成交价。",
		"我把测试结果同步到了文档里。",
		"这个方案的成本是 3000 元，周期 6 个月。",
	}
	for _, text := range allowed {
		if ContainsAISlop(text) {
			t.Errorf("normal technical sentence was flagged: %q", text)
		}
		if got := SanitizeText(text); got != text {
			t.Errorf("SanitizeText(%q) = %q, want unchanged", text, got)
		}
	}
}

func TestContainsAISlopTypeA(t *testing.T) {
	blocked := []string{
		"诚然，这个方案更便宜。",
		"综上所述，我建议再等等。",
		"不可否认，价格确实低。",
		"你这属于概念偷换。",
		"这是诉诸权威，不是证据。",
		"谁主张谁承担举证责任。",
		"请先定义你说的“值得”。",
		"你说的有道理，但是预算不够。",
		"你说得有道理，但我不认同。",
		"我们先把事实对齐。",
		"先把事实理清再讨论。",
		"可以具体说说依据吗？",
		"能具体说说你的理由吗？",
		"可以展开说说吗？",
		"不妨展开讲讲。",
		"总的来说，还要再想想。",
		"总而言之，谨慎一点。",
		"众所周知，早买早享受。",
		"毋庸置疑，这是最优解。",
		"数据显示，大多数人都后悔了。",
		"据统计，退货率很高。",
		"调查显示用户很满意。",
		"研究显示这种选择更好。",
		"业内公认的权威认证。",
		"因人而异，看你自己。",
		"视情况而定，没有标准答案。",
		"这取决于具体情况。",
		"需要综合考虑各方面因素。",
		"这是一把双刃剑。",
		"建议咨询专业人士。",
		"保持理性，理性看待。",
		"要辩证地看这个问题。",
		"从某种程度上说，值得一试。",
		"值得注意的是，价格有波动。",
		"普遍认为早买更划算。",
	}
	for _, text := range blocked {
		if !ContainsAISlop(text) {
			t.Errorf("expected AI slop in %q", text)
		}
	}
}

func TestContainsAISlopTypeB(t *testing.T) {
	blocked := []string{
		"这句话稳。",
		"这话稳，我懂。",
		"这方案很稳。",
		"挺稳的。",
		"真稳。",
		"太稳了。",
		"稳了。",
		"稳得很。",
		"稳。",
		"价格稳。",
		"比之前的都重。",
		"比之前都重。",
		"比刚才重。",
		"比刚才轻。",
		"比刚才沉。",
		"比刚才平稳。",
		"比刚才稳。",
		"我记下了。",
		"收下了。",
		"不催你。",
		"你再掂量掂量。",
		"不拦你。",
		"睡吧。",
		"认了。",
		"我认了。",
		"行，我懂了。",
		"行，那就这样。",
		"行吧，听你的。",
		"什么心思都写在脸上。",
		"这句接得漂亮。",
		"声音没抖。",
		"声音没有颤。",
		"很平。",
		"我跟你说，这事不简单。",
		"我跟您说句实话。",
	}
	for _, text := range blocked {
		if !ContainsAISlop(text) {
			t.Errorf("expected AI slop in %q", text)
		}
	}
}

func TestContainsAISlopNormalTechnicalTextPasses(t *testing.T) {
	allowed := []string{
		"线上系统稳定性不能全靠 AI 保证。",
		"稳态误差控制在 0.5% 以内。",
		"稳压器需要定期更换。",
		"稳定器可以减少电压波动。",
		"价格稳定在 2500 元附近。",
		"价格平稳，没有明显波动。",
		"这句话稳定了团队的预期。",
		"确认了订单金额和退款政策。",
		"承认了预算超支，但还在可控范围。",
		"我跟踪了三个月的二手成交价。",
		"我跟同事核算过维护成本。",
		"不拦截正常请求，只限制异常流量。",
		"请先定义变量，再写测试。",
		"请先定义接口，再实现服务。",
		"执行，然后测试。",
		"比刚才重了三公斤。",
		"平稳的价格更省心。",
		"稳定器、稳态和稳定性是三个不同概念。",
		"系统运行稳定，CPU 占用 12%。",
		"这个方案的成本是 3000 元，周期 6 个月。",
	}
	for _, text := range allowed {
		if ContainsAISlop(text) {
			t.Errorf("normal technical sentence was flagged: %q", text)
		}
	}
}

func TestSanitizeTextRemovesSlop(t *testing.T) {
	cases := []string{
		"诚然，这个方案更便宜。",
		"综上所述，我建议再等等。",
		"你说的有道理，但是预算不够。",
		"可以展开说说吗？",
		"请先定义你的问题。",
		"行，我懂了。",
		"我记下了。",
		"这方案很稳，价格也稳。",
		"比刚才重，也比我预想的贵。",
		"声音没抖，什么心思都写着。",
		"我跟你说，这事得掂量掂量。",
		"睡吧，明天再说。",
		"认了。",
	}
	for _, input := range cases {
		got := SanitizeText(input)
		if got != "" && ContainsAISlop(got) {
			t.Errorf("SanitizeText(%q) still contains slop: %q", input, got)
		}
	}
}

func TestSanitizeTextKeepsNormalText(t *testing.T) {
	cases := []string{
		"线上系统稳定性不能全靠 AI 保证。",
		"价格稳定在 2500 元附近。",
		"确认了订单金额和退款政策。",
		"我跟同事核算过维护成本。",
		"请先定义变量，再写测试。",
		"这个方案的成本是 3000 元，周期 6 个月。",
	}
	for _, input := range cases {
		if got := SanitizeText(input); got != input {
			t.Errorf("SanitizeText(%q) = %q, want unchanged", input, got)
		}
	}
}

func TestSanitizeTextConcession(t *testing.T) {
	got := SanitizeText("你说的有道理，但是预算不够。")
	if got == "" || ContainsAISlop(got) {
		t.Fatalf("SanitizeText concession = %q", got)
	}
	if !strings.Contains(got, "但") || !strings.Contains(got, "预算不够") {
		t.Fatalf("SanitizeText concession lost content: %q", got)
	}
}

func TestPromptBlacklistMentionsCorePhrases(t *testing.T) {
	blacklist := PromptBlacklist()
	for _, phrase := range []string{"诚然", "综上所述", "请先定义", "我记下了", "声音没抖", "很稳"} {
		if !strings.Contains(blacklist, phrase) {
			t.Errorf("PromptBlacklist missing %q", phrase)
		}
	}
}

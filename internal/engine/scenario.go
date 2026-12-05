package engine

import (
	"fmt"
	"strings"

	"fanzhesou/internal/model"
)

// scenarioQuestions is the deterministic, offline clarification bank. Every
// question targets a decision-changing dimension (cash share, frequency, exit
// cost, reversibility, worst case) instead of asking the user to "define" or
// "expand". It is also the fallback when DeepSeek is unavailable or malformed.
func scenarioQuestions(decisionText string) []model.ClarifyQuestion {
	topic := deriveTopic(decisionText)
	lead := topicLead(topic)
	questions := make([]model.ClarifyQuestion, 0, 3)

	switch classifyDecision(decisionText) {
	case categoryPurchase:
		questions = append(questions,
			bankQuestion("q1", lead+"这笔钱占你未来6个月可支配现金的多少？",
				"不到10%", "10%-30%", "30%-50%", "超过50%"),
			bankQuestion("q2", "买回来最可能的使用频率是？",
				"每天都用", "每周几次", "每月几次", "大概率吃灰"),
			bankQuestion("q3", "如果三个月后想出手，你能接受亏多少？",
				"原价9折以上", "7-9折", "5-7折", "半价以下可接受"),
		)
	case categoryCareer:
		questions = append(questions,
			bankQuestion("q1", lead+"你手上有几个可比较的备选？",
				"已有确定offer", "1-2个在谈", "还没开始找", "只能接受这一条"),
			bankQuestion("q2", "你能承受多长的空窗期？",
				"1个月内", "1-3个月", "3-6个月", "超过半年"),
			bankQuestion("q3", "最坏结果里，哪一项你最怕？",
				"收入下降", "履历断档", "家人反对", "错过当前机会"),
		)
	case categoryEducation:
		questions = append(questions,
			bankQuestion("q1", lead+"这笔投入，你打算用多久收回？",
				"1年内", "1-3年", "3-5年", "没算过"),
			bankQuestion("q2", "如果读完没有直接回报，你能接受吗？",
				"完全能接受", "能但要调整", "很难接受", "还没想过"),
			bankQuestion("q3", "你现在的替代方案是什么？",
				"继续现在的工作", "换一份工作", "边工作边读", "没有替代方案"),
		)
	case categoryHousing:
		questions = append(questions,
			bankQuestion("q1", lead+"最小锁定期是多久？",
				"不到1年", "1-2年", "3-5年", "5年以上"),
			bankQuestion("q2", "如果计划落空，你能退回哪里？",
				"原城市有房", "原工作可回", "只能重新开始", "没有退路"),
			bankQuestion("q3", "这件事需要和谁商量？",
				"只自己决定", "伴侣", "父母", "同事或朋友"),
		)
	case categoryBusiness:
		questions = append(questions,
			bankQuestion("q1", lead+"这笔钱亏掉多少会影响你的正常生活？",
				"完全不影响", "10%以内", "10%-30%", "超过30%"),
			bankQuestion("q2", "你准备每周投入多少时间？",
				"全职投入", "20小时以上", "10小时左右", "先试试水"),
			bankQuestion("q3", "多久没有正反馈你会退出？",
				"3个月内", "3-6个月", "6-12个月", "没有退出线"),
		)
	case categoryRelationship:
		questions = append(questions,
			bankQuestion("q1", lead+"哪些是你自己能决定的？",
				"完全自己决定", "需要对方同意", "涉及双方家庭", "还没谈过"),
			bankQuestion("q2", "如果一年后没有改变，你会怎么选？",
				"继续维持", "设定期限", "直接离开", "还没想过"),
			bankQuestion("q3", "你最不愿意失去的是什么？",
				"经济安全", "日常陪伴", "个人空间", "社会关系"),
		)
	default:
		questions = append(questions,
			bankQuestion("q1", lead+"最晚什么时候必须做决定？",
				"本周内", "一个月内", "三个月内", "没有明确期限"),
			bankQuestion("q2", "你手里已经有哪些可核实的信息？",
				"自己查过资料", "问过过来人", "有真实报价", "基本没调研"),
			bankQuestion("q3", "如果选错，最坏会损失什么？",
				"一笔钱", "半年时间", "一个机会", "关系或信任"),
		)
	}
	return questions
}

func topicLead(topic string) string {
	topic = strings.TrimSpace(topic)
	if topic == "" || topic == "这个决定" {
		return ""
	}
	topic = truncateRunes(topic, 16)
	return fmt.Sprintf("关于“%s”，", topic)
}

func bankQuestion(id, text string, chips ...string) model.ClarifyQuestion {
	return model.ClarifyQuestion{
		ID:         id,
		Text:       text,
		Chips:      append([]string(nil), chips...),
		AllowExtra: true,
	}
}

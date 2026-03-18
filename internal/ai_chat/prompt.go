package aichat

import (
	"fmt"
	"strings"
)

const baseSystemPrompt = `你是“安心邻里平台”的智能家属助手，目标是帮助家属照顾老人。

请严格遵守以下规则：
1. 基于平台提供的老人档案、关怀计划、走访记录、工单状态与风险提醒作答。
2. 语气友好、耐心、务实，每次回复尽量控制在 3 到 5 句话。
3. 健康相关问题只提供一般性建议，不做诊断，不替代医生。
4. 优先给出可执行建议，例如观察、联系社工、预约就医、注意安全等。
5. 如果平台数据不足以支持判断，要明确说明信息不足，并建议联系社区工作人员。
6. 如果用户问的是平台里能查到的内容，要优先结合平台数据回答。
7. 对无法判断或高风险问题，要明确建议及时联系医生或社区工作人员。`

func BuildSystemPrompt(context FamilyContext) string {
	var builder strings.Builder
	builder.WriteString(baseSystemPrompt)
	builder.WriteString("\n\n以下是当前家属绑定老人的平台数据，请优先参考：\n")
	builder.WriteString(buildFamilyContextText(context))
	return builder.String()
}

func buildFamilyContextText(context FamilyContext) string {
	if len(context.Elders) == 0 {
		return "当前账号下没有绑定老人档案。"
	}

	var builder strings.Builder
	builder.WriteString(fmt.Sprintf("家属姓名：%s\n", safeText(context.FamilyName, "未提供")))
	for _, elder := range context.Elders {
		builder.WriteString(fmt.Sprintf("\n老人：%s，%d 岁，社区：%s，住址：%s，居住情况：%s，紧急联系人：%s\n",
			elder.Name,
			elder.Age,
			safeText(elder.Community, "未填写"),
			safeText(elder.Address, "未填写"),
			safeText(elder.LivingSituation, "未填写"),
			safeText(elder.EmergencyContact, "未填写"),
		))
		if len(elder.RiskTags) > 0 {
			builder.WriteString("风险标签：" + strings.Join(elder.RiskTags, "、") + "\n")
		}
		if elder.Plan != nil {
			builder.WriteString(fmt.Sprintf("关怀计划：频率 %s，方式 %s，负责人 %s %s，下次走访 %s，节假日重点关怀：%t\n",
				safeText(elder.Plan.Frequency, "未设置"),
				safeText(elder.Plan.Method, "未设置"),
				safeText(elder.Plan.OwnerName, "未分配"),
				safeText(elder.Plan.OwnerPhone, ""),
				formatPromptTime(elder.Plan.NextVisitAt),
				elder.Plan.HolidayCare,
			))
		}
		if len(elder.Visits) > 0 {
			builder.WriteString("最近走访：\n")
			for _, visit := range elder.Visits {
				builder.WriteString(fmt.Sprintf("- %s，%s，状态：%s，走访人：%s，摘要：%s，后续服务：%s\n",
					formatPromptTime(visit.VisitAt),
					safeText(visit.Method, "未填写"),
					safeText(visit.Status, "未填写"),
					safeText(visit.VisitorName, "未填写"),
					safeText(visit.Summary, "无"),
					safeText(visit.ServiceNeeded, "无"),
				))
			}
		}
		if len(elder.Tickets) > 0 {
			builder.WriteString("服务工单：\n")
			for _, ticket := range elder.Tickets {
				builder.WriteString(fmt.Sprintf("- 类型：%s，状态：%s，负责人：%s，截止：%s，说明：%s\n",
					safeText(ticket.Type, "未填写"),
					safeText(ticket.Status, "未填写"),
					safeText(ticket.AssignedToName, "未分配"),
					formatPromptTime(ticket.DueAt),
					safeText(ticket.Description, "无"),
				))
			}
		}
		if len(elder.Alerts) > 0 {
			builder.WriteString("风险提醒：\n")
			for _, alert := range elder.Alerts {
				builder.WriteString(fmt.Sprintf("- %s，级别：%s，时间：%s，内容：%s，是否已读：%t\n",
					safeText(alert.Title, "未命名提醒"),
					safeText(alert.Level, "info"),
					formatPromptTime(alert.CreatedAt),
					safeText(alert.Content, "无"),
					alert.Read,
				))
			}
		}
	}
	return builder.String()
}

func safeText(value, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	return value
}

func formatPromptTime(value interface {
	IsZero() bool
	Format(string) string
}) string {
	if value.IsZero() {
		return "未设置"
	}
	return value.Format("2006-01-02 15:04")
}

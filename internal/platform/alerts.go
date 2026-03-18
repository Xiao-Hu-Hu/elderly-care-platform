package platform

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
)

func computeAlerts(snapshot DataSnapshot, now time.Time) []AlertMessage {
	alerts := make([]AlertMessage, 0)
	rule := snapshot.AlertRule

	for _, elder := range snapshot.Elders {
		lastVisit := time.Time{}
		badCount := 0

		recentVisits := visitsByElder(snapshot.Visits, elder.ID)
		slices.SortFunc(recentVisits, func(a, b VisitRecord) int {
			if a.VisitAt.After(b.VisitAt) {
				return -1
			}
			if a.VisitAt.Before(b.VisitAt) {
				return 1
			}
			return 0
		})

		for i, visit := range recentVisits {
			if i == 0 {
				lastVisit = visit.VisitAt
			}
			if i < rule.ConsecutiveBadRecords && (visit.NeedFollowUp || strings.Contains(visit.Status, "不佳")) {
				badCount++
			}
		}

		if !lastVisit.IsZero() && now.Sub(lastVisit) > time.Duration(rule.NoVisitDays)*24*time.Hour {
			alerts = append(alerts, AlertMessage{
				ID:         autoAlertID("elder", elder.ID, RoleWorker, "long-no-visit"),
				Title:      "长期未走访提醒",
				Content:    fmt.Sprintf("%s 已超过 %d 天未走访，请尽快安排关怀。", elder.Name, rule.NoVisitDays),
				Level:      AlertWarning,
				TargetRole: RoleWorker,
				SourceType: "elder",
				SourceID:   elder.ID,
				Auto:       true,
				CreatedAt:  now,
			})
		}

		if badCount >= rule.ConsecutiveBadRecords {
			alerts = append(alerts, AlertMessage{
				ID:         autoAlertID("elder", elder.ID, RoleAdmin, "risk-upgrade"),
				Title:      "风险升级提醒",
				Content:    fmt.Sprintf("%s 连续 %d 次走访状态不佳，需要重点跟进。", elder.Name, rule.ConsecutiveBadRecords),
				Level:      AlertCritical,
				TargetRole: RoleAdmin,
				SourceType: "elder",
				SourceID:   elder.ID,
				Auto:       true,
				CreatedAt:  now,
			})
		}
	}

	for _, ticket := range snapshot.Tickets {
		if ticket.Status == TicketDone || ticket.Status == TicketClosed {
			continue
		}
		if now.After(ticket.DueAt.Add(time.Duration(rule.TicketOverdueHours) * time.Hour)) {
			alerts = append(alerts, AlertMessage{
				ID:         autoAlertID("ticket", ticket.ID, RoleAdmin, "ticket-overdue"),
				Title:      "工单超时提醒",
				Content:    fmt.Sprintf("工单 %s 当前状态为 %s，已超过截止时间，请尽快处理。", ticket.ID, ticket.Status),
				Level:      AlertWarning,
				TargetRole: RoleAdmin,
				SourceType: "ticket",
				SourceID:   ticket.ID,
				Auto:       true,
				CreatedAt:  now,
			})
			if role := assignedRole(snapshot.Users, ticket.AssignedToID); role != "" {
				alerts = append(alerts, AlertMessage{
					ID:         autoAlertID("ticket", ticket.ID, role, "ticket-overdue"),
					Title:      "工单超时提醒",
					Content:    fmt.Sprintf("你负责的工单 %s 已超出截止时间，请尽快处理。", ticket.ID),
					Level:      AlertWarning,
					TargetRole: role,
					SourceType: "ticket",
					SourceID:   ticket.ID,
					Auto:       true,
					CreatedAt:  now,
				})
			}
		}
	}

	return alerts
}

func assignedRole(users []User, userID string) Role {
	for _, user := range users {
		if user.ID == userID {
			return user.Role
		}
	}
	return ""
}

func autoAlertID(sourceType, sourceID string, role Role, code string) string {
	sum := sha1.Sum([]byte(strings.Join([]string{sourceType, sourceID, string(role), code}, "|")))
	return "alert-auto-" + hex.EncodeToString(sum[:8])
}

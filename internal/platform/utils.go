package platform

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"
)

const defaultSeedPassword = "123456"

var idSeq atomic.Uint64

func seedSnapshot() DataSnapshot {
	now := time.Now()
	passwordHash := mustHashPassword(defaultSeedPassword)

	admin := User{ID: "u-admin", Name: "张主任", Phone: "13800000001", PasswordHash: passwordHash, Role: RoleAdmin}
	worker := User{ID: "u-worker", Name: "李社工", Phone: "13800000002", PasswordHash: passwordHash, Role: RoleWorker}
	volunteer := User{ID: "u-volunteer", Name: "王志愿者", Phone: "13800000003", PasswordHash: passwordHash, Role: RoleVolunteer}
	family := User{ID: "u-family", Name: "陈女士", Phone: "13800000004", PasswordHash: passwordHash, Role: RoleFamily}

	elder1 := ElderProfile{
		ID:               "elder-1",
		Name:             "刘秀英",
		Age:              78,
		Address:          "幸福里小区 3 栋 2 单元 402",
		Community:        "幸福里社区",
		LivingSituation:  "独居",
		EmergencyContact: "陈女士 13800000004",
		RiskTags:         StringList{"独居", "高龄", "慢病"},
		CreatedAt:        now.Add(-72 * time.Hour),
	}
	elder2 := ElderProfile{
		ID:               "elder-2",
		Name:             "周建国",
		Age:              82,
		Address:          "和睦苑 8 栋 601",
		Community:        "和睦苑社区",
		LivingSituation:  "与配偶同住",
		EmergencyContact: "周先生 13800000005",
		RiskTags:         StringList{"高龄", "行动不便"},
		CreatedAt:        now.Add(-96 * time.Hour),
	}

	visits := []VisitRecord{
		{ID: "visit-1", ElderID: elder1.ID, VisitorID: worker.ID, VisitorName: worker.Name, VisitAt: now.Add(-10 * 24 * time.Hour), Method: "上门", Summary: "情绪一般，血压波动，需要继续观察。", Status: "状态不佳", NeedFollowUp: true, ServiceNeeded: "陪诊", CreatedAt: now.Add(-10 * 24 * time.Hour)},
		{ID: "visit-2", ElderID: elder1.ID, VisitorID: volunteer.ID, VisitorName: volunteer.Name, VisitAt: now.Add(-6 * 24 * time.Hour), Method: "电话", Summary: "反映这两天腿脚不适，希望有人协助复诊。", Status: "状态不佳", NeedFollowUp: true, ServiceNeeded: "陪诊", CreatedAt: now.Add(-6 * 24 * time.Hour)},
		{ID: "visit-3", ElderID: elder2.ID, VisitorID: worker.ID, VisitorName: worker.Name, VisitAt: now.Add(-2 * 24 * time.Hour), Method: "上门", Summary: "精神状态稳定，冰箱食品不足。", Status: "稳定", NeedFollowUp: false, ServiceNeeded: "物资帮扶", CreatedAt: now.Add(-2 * 24 * time.Hour)},
	}

	plans := []CarePlan{
		{ID: "plan-1", ElderID: elder1.ID, Frequency: "每周一次", Method: "电话+上门", OwnerID: worker.ID, NextVisitAt: now.Add(24 * time.Hour), HolidayCare: true, CreatedAt: now.Add(-20 * 24 * time.Hour), LastModified: now.Add(-6 * 24 * time.Hour)},
		{ID: "plan-2", ElderID: elder2.ID, Frequency: "每两周一次", Method: "上门", OwnerID: volunteer.ID, NextVisitAt: now.Add(12 * 24 * time.Hour), HolidayCare: false, CreatedAt: now.Add(-20 * 24 * time.Hour), LastModified: now.Add(-2 * 24 * time.Hour)},
	}

	tickets := []ServiceTicket{
		{ID: "ticket-1", ElderID: elder1.ID, RequesterID: family.ID, RequesterName: family.Name, Type: "陪诊", Description: "本周五需要协助复诊，希望安排志愿者陪同。", Priority: "高", Status: TicketAssigned, AssignedToID: volunteer.ID, AssignedToName: volunteer.Name, DueAt: now.Add(-4 * time.Hour), CreatedAt: now.Add(-30 * time.Hour), UpdatedAt: now.Add(-10 * time.Hour)},
		{ID: "ticket-2", ElderID: elder2.ID, RequesterID: worker.ID, RequesterName: worker.Name, Type: "物资帮扶", Description: "帮助采购生活用品并送达。", Priority: "中", Status: TicketDoing, AssignedToID: worker.ID, AssignedToName: worker.Name, DueAt: now.Add(20 * time.Hour), CreatedAt: now.Add(-12 * time.Hour), UpdatedAt: now.Add(-2 * time.Hour)},
	}

	logs := []TicketActionLog{
		{ID: "log-1", TicketID: "ticket-1", ActorID: family.ID, ActorName: family.Name, Action: "创建工单", Remark: "家属发起", CreatedAt: now.Add(-30 * time.Hour)},
		{ID: "log-2", TicketID: "ticket-1", ActorID: admin.ID, ActorName: admin.Name, Action: "状态更新为 assigned", Remark: "分派给志愿者", CreatedAt: now.Add(-28 * time.Hour)},
		{ID: "log-3", TicketID: "ticket-2", ActorID: worker.ID, ActorName: worker.Name, Action: "创建工单", Remark: "现场发现需求", CreatedAt: now.Add(-12 * time.Hour)},
	}

	return DataSnapshot{
		Users:      []User{admin, worker, volunteer, family},
		Elders:     []ElderProfile{elder1, elder2},
		Bindings:   []FamilyBinding{{ID: "bind-1", ElderID: elder1.ID, FamilyID: family.ID, Relation: "女儿", CreatedBy: admin.ID}},
		Plans:      plans,
		Visits:     visits,
		Tickets:    tickets,
		TicketLogs: logs,
		AlertRule:  AlertRule{ID: 1, NoVisitDays: 5, TicketOverdueHours: 0, ConsecutiveBadRecords: 2},
	}
}

func newID(prefix string) string {
	return fmt.Sprintf("%s-%d-%d", prefix, time.Now().UnixNano(), idSeq.Add(1))
}

func visitsByElder(visits []VisitRecord, elderID string) []VisitRecord {
	result := make([]VisitRecord, 0)
	for _, visit := range visits {
		if visit.ElderID == elderID {
			result = append(result, visit)
		}
	}
	return result
}

func cleanupTags(tags StringList) StringList {
	result := make(StringList, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag != "" {
			result = append(result, tag)
		}
	}
	return result
}

func nextVisitTime(frequency string, base time.Time) time.Time {
	switch frequency {
	case "每周一次":
		return base.Add(7 * 24 * time.Hour)
	case "每两周一次":
		return base.Add(14 * 24 * time.Hour)
	case "每月一次":
		return base.Add(30 * 24 * time.Hour)
	default:
		return base.Add(7 * 24 * time.Hour)
	}
}

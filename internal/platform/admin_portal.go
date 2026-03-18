package platform

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func (s *Server) buildAdminPortalPage(snapshot DataSnapshot, user User, flash string) PageData {
	base := s.basePageData(user)
	base.Title = "管理员管理端"
	base.PortalName = "管理员端"
	base.Flash = flash
	base.MetricCards = buildAdminPortalMetricCards(snapshot)
	base.PendingApprovals = pendingApprovalTickets(buildTicketViews(snapshot))
	base.Alerts = buildAdminAlertViews(snapshot, 4)
	base.Visits = latestStaffVisits(snapshot, 8)
	base.AlertsTitle = "风险提示"
	base.VisitsTitle = "最新走访记录"
	return base
}

func (s *Server) handleAdminFamilies(c *gin.Context) {
	user := currentUserFromContext(c)
	snapshot := s.store.Snapshot()

	data := s.basePageData(user)
	data.Title = "家属绑定老人明细"
	data.Flash = c.Query("flash")
	data.FamilyGroups = buildFamilyGroups(snapshot)
	data.MetricCards = []MetricCard{
		{
			Label:    "家属绑定老人总数",
			Value:    strconv.Itoa(countBoundElders(snapshot.Bindings)),
			Subtitle: "按家属查看老人档案和家属信息",
		},
	}
	c.HTML(http.StatusOK, "admin_family_detail.gohtml", data)
}

func (s *Server) handleAdminStaff(c *gin.Context) {
	user := currentUserFromContext(c)
	snapshot := s.store.Snapshot()

	data := s.basePageData(user)
	data.Title = "员工明细"
	data.Flash = c.Query("flash")
	data.StaffSections = buildStaffSections(snapshot)
	data.MetricCards = []MetricCard{
		{
			Label:    "员工总数",
			Value:    strconv.Itoa(countStaff(snapshot.Users)),
			Subtitle: "查看员工详情和负责工单",
		},
	}
	c.HTML(http.StatusOK, "admin_staff_detail.gohtml", data)
}

func (s *Server) handleAdminVisits(c *gin.Context) {
	user := currentUserFromContext(c)
	snapshot := s.store.Snapshot()

	data := s.basePageData(user)
	data.Title = "走访记录总览"
	data.Flash = c.Query("flash")
	data.Visits = latestStaffVisits(snapshot, 0)
	c.HTML(http.StatusOK, "admin_visits.gohtml", data)
}

func (s *Server) handleAdminAlerts(c *gin.Context) {
	user := currentUserFromContext(c)
	snapshot := s.store.Snapshot()

	data := s.basePageData(user)
	data.Title = "风险提示总览"
	data.Flash = c.Query("flash")
	data.Alerts = buildAdminAlertViews(snapshot, 0)
	data.AlertsTitle = "风险提示"
	c.HTML(http.StatusOK, "admin_alerts.gohtml", data)
}

func (s *Server) handleAdminTicketReview(c *gin.Context) {
	user := currentUserFromContext(c)
	if user.Role != RoleAdmin {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("仅管理员可审批工单"))
		return
	}

	approve := c.PostForm("decision") == "approve"
	if err := s.store.ReviewTicketStatusChange(c.PostForm("ticket_id"), approve, user, strings.TrimSpace(c.PostForm("remark"))); err != nil {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape(err.Error())+"#approvals")
		return
	}

	flash := "工单状态申请已驳回"
	if approve {
		flash = "工单状态申请已审批通过"
	}
	c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape(flash)+"#approvals")
}

func (s *Server) handleCreateAlert(c *gin.Context) {
	user := currentUserFromContext(c)
	if user.Role != RoleAdmin {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("仅管理员可发布风险提示"))
		return
	}

	title := strings.TrimSpace(c.PostForm("title"))
	content := strings.TrimSpace(c.PostForm("content"))
	level := AlertLevel(c.PostForm("level"))
	target := c.PostForm("target_role")
	if title == "" || content == "" {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("标题和内容不能为空")+"#alerts")
		return
	}

	targetRoles := []Role{Role(target)}
	if target == "all" {
		targetRoles = []Role{RoleFamily, RoleWorker, RoleVolunteer, RoleAdmin}
	}
	for _, role := range targetRoles {
		if err := s.store.PublishAlert(AlertMessage{
			Title:      title,
			Content:    content,
			Level:      level,
			TargetRole: role,
			SourceType: "manual",
			SourceID:   "manual",
			CreatedAt:  time.Now(),
		}); err != nil {
			c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape(err.Error())+"#alerts")
			return
		}
	}

	c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("风险提示已发布")+"#alerts")
}

func buildAdminPortalMetricCards(snapshot DataSnapshot) []MetricCard {
	ticketViews := buildTicketViews(snapshot)
	return []MetricCard{
		{
			Label:    "家属绑定老人总数",
			Value:    strconv.Itoa(countBoundElders(snapshot.Bindings)),
			Subtitle: "点击查看家属维度详情",
			Href:     "/families",
		},
		{
			Label:    "员工总数",
			Value:    strconv.Itoa(countStaff(snapshot.Users)),
			Subtitle: "点击查看员工详情和负责工单",
			Href:     "/staff",
		},
		{
			Label:    "待审批工单",
			Value:    strconv.Itoa(len(pendingApprovalTickets(ticketViews))),
			Subtitle: "社工和志愿者提交后等待管理员审批",
			Href:     "/#approvals",
		},
		{
			Label:    "风险提示",
			Value:    strconv.Itoa(len(buildAdminAlertViews(snapshot, 0))),
			Subtitle: "包含手动发布和自动超期提醒",
			Href:     "/#alerts",
		},
	}
}

func buildFamilyGroups(snapshot DataSnapshot) []FamilyGroupView {
	users := userMap(snapshot.Users)
	elderViews := buildElderViews(snapshot)
	elderLookup := map[string]ElderProfileView{}
	for _, elder := range elderViews {
		elderLookup[elder.ID] = elder
	}

	grouped := map[string][]ElderProfileView{}
	for _, binding := range snapshot.Bindings {
		if elder, ok := elderLookup[binding.ElderID]; ok {
			grouped[binding.FamilyID] = append(grouped[binding.FamilyID], elder)
		}
	}

	result := make([]FamilyGroupView, 0, len(grouped))
	for familyID, elders := range grouped {
		result = append(result, FamilyGroupView{
			Family: users[familyID],
			Elders: elders,
		})
	}
	slices.SortFunc(result, func(a, b FamilyGroupView) int {
		if len(a.Elders) != len(b.Elders) {
			return len(b.Elders) - len(a.Elders)
		}
		return strings.Compare(a.Family.Name, b.Family.Name)
	})
	return result
}

func buildStaffGroups(snapshot DataSnapshot) []StaffGroupView {
	ticketViews := buildTicketViews(snapshot)
	visitCount := map[string]int{}
	for _, visit := range snapshot.Visits {
		if role := assignedRole(snapshot.Users, visit.VisitorID); role == RoleWorker || role == RoleVolunteer {
			visitCount[visit.VisitorID]++
		}
	}

	result := make([]StaffGroupView, 0)
	for _, user := range snapshot.Users {
		if user.Role != RoleWorker && user.Role != RoleVolunteer {
			continue
		}
		result = append(result, StaffGroupView{
			Staff:      user,
			Tickets:    filterTicketViewsByAssignedUser(ticketViews, user.ID),
			VisitCount: visitCount[user.ID],
		})
	}
	slices.SortFunc(result, func(a, b StaffGroupView) int {
		if a.Staff.Role != b.Staff.Role {
			return strings.Compare(string(a.Staff.Role), string(b.Staff.Role))
		}
		return strings.Compare(a.Staff.Name, b.Staff.Name)
	})
	return result
}

func buildStaffSections(snapshot DataSnapshot) []StaffSectionView {
	groups := buildStaffGroups(snapshot)
	workers := make([]StaffGroupView, 0)
	volunteers := make([]StaffGroupView, 0)
	for _, group := range groups {
		switch group.Staff.Role {
		case RoleWorker:
			workers = append(workers, group)
		case RoleVolunteer:
			volunteers = append(volunteers, group)
		}
	}

	return []StaffSectionView{
		{Title: "社工", Groups: workers},
		{Title: "志愿者", Groups: volunteers},
	}
}

func pendingApprovalTickets(tickets []TicketView) []TicketView {
	result := make([]TicketView, 0)
	for _, ticket := range tickets {
		if ticket.PendingStatus != "" {
			result = append(result, ticket)
		}
	}
	return result
}

func latestStaffVisits(snapshot DataSnapshot, limit int) []VisitView {
	visits := buildVisitViews(snapshot)
	result := make([]VisitView, 0, len(visits))
	for _, visit := range visits {
		role := assignedRole(snapshot.Users, visit.VisitorID)
		if role == RoleWorker || role == RoleVolunteer {
			result = append(result, visit)
		}
	}
	if limit > 0 && len(result) > limit {
		return result[:limit]
	}
	return result
}

func countBoundElders(bindings []FamilyBinding) int {
	unique := map[string]bool{}
	for _, binding := range bindings {
		unique[binding.ElderID] = true
	}
	return len(unique)
}

func countStaff(users []User) int {
	count := 0
	for _, user := range users {
		if user.Role == RoleWorker || user.Role == RoleVolunteer {
			count++
		}
	}
	return count
}

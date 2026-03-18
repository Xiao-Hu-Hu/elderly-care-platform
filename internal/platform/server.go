package platform

import (
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	aichat "elderly-care-platform/internal/ai_chat"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

//go:embed templates/*.gohtml static/*
var assets embed.FS

type Server struct {
	store          Repository
	engine         *gin.Engine
	templates      *template.Template
	jwtSecret      string
	tokenTTL       time.Duration
	mode           PortalMode
	authCookieName string
	publicAddr     string
	adminAddr      string
	aiChatHandler  *aichat.Handler
}

type MetricCard struct {
	Label    string
	Value    string
	Subtitle string
	Href     string
}

type PortalMode string

const (
	PortalPublic PortalMode = "public"
	PortalAdmin  PortalMode = "admin"
)

type PageData struct {
	Title            string
	PortalName       string
	PortalHeadline   string
	PortalIntro      string
	PortalHint       string
	ShowRegister     bool
	Role             Role
	CurrentUser      User
	RoleLabel        string
	Flash            string
	Popup            string
	NowDateTime      string
	IsFamily         bool
	IsStaff          bool
	IsAdmin          bool
	MetricCards      []MetricCard
	Elders           []ElderProfileView
	Plans            []PlanView
	Visits           []VisitView
	Tickets          []TicketView
	FlowTickets      []TicketView
	Alerts           []AlertView
	Logs             []TicketActionLog
	PlanOwners       []User
	PlanCandidates   []ElderProfileView
	FamilyGroups     []FamilyGroupView
	StaffGroups      []StaffGroupView
	StaffSections    []StaffSectionView
	PendingApprovals []TicketView
	DetailElder      *ElderProfileView
	DetailPlan       *PlanView
	DetailVisit      *VisitView
	DetailTicket     *TicketView
	BackPath         string
	CanEdit          bool
	CanCancel        bool
	SummaryTitle     string
	SummaryTip       string
	FlowTitle        string
	VisitsTitle      string
	LogsTitle        string
	AlertsTitle      string
	VisitsScope      string
	VisitToggleHref  string
	VisitToggleLabel string
	AlertsScope      string
	AlertToggleHref  string
	AlertToggleLabel string
}

type FamilyGroupView struct {
	Family User
	Elders []ElderProfileView
}

type StaffGroupView struct {
	Staff      User
	Tickets    []TicketView
	VisitCount int
}

type StaffSectionView struct {
	Title  string
	Groups []StaffGroupView
}

type AlertView struct {
	AlertMessage
	IsRead    bool
	ReadCount int
	ReadTotal int
}

type ElderProfileView struct {
	ElderProfile
	FamilyNames  string
	FamilyPhones string
}

type PlanView struct {
	CarePlan
	ElderName  string
	OwnerName  string
	OwnerPhone string
}

type VisitView struct {
	VisitRecord
	ElderName    string
	FamilyNames  string
	FamilyPhones string
}

type TicketView struct {
	ServiceTicket
	ElderName      string
	AssignedPhone  string
	RequesterPhone string
	FamilyNames    string
	FamilyPhones   string
}

func NewServer(store Repository, cfg Config) *Server {
	return newServer(store, cfg, PortalPublic)
}

func NewPublicServer(store Repository, cfg Config) *Server {
	return newServer(store, cfg, PortalPublic)
}

func NewAdminServer(store Repository, cfg Config) *Server {
	return newServer(store, cfg, PortalAdmin)
}

func newServer(store Repository, cfg Config, mode PortalMode) *Server {
	gin.SetMode(gin.ReleaseMode)
	engine := gin.Default()
	tpl := template.Must(template.New("").Funcs(template.FuncMap{
		"formatTime": func(value any) string {
			var t time.Time
			switch v := value.(type) {
			case time.Time:
				t = v
			case *time.Time:
				if v == nil {
					return "-"
				}
				t = *v
			default:
				return "-"
			}
			if t.IsZero() {
				return "-"
			}
			return t.Format("2006-01-02 15:04")
		},
		"join":            strings.Join,
		"roleText":        displayRoleLabel,
		"ticketIsClosed":  func(status TicketStatus) bool { return status == TicketClosed },
		"ticketBadgeText": displayTicketClosureBadgeText,
		"ticketClosureBadgeText": func(reason string) string {
			if reason == ticketClosureCancelled {
				return "已取消"
			}
			return "已结案"
		},
		"ticketClosureBadgeClass": func(reason string) string {
			if reason == ticketClosureCancelled {
				return "status-cancelled"
			}
			return "status-closed"
		},
		"ticketStatusText":   displayTicketStatusLabel,
		"ticketNextStatuses": ticketNextStatuses,
	}).ParseFS(assets, "templates/*.gohtml"))

	server := &Server{
		store:      store,
		engine:     engine,
		templates:  tpl,
		jwtSecret:  cfg.JWTSecret,
		tokenTTL:   time.Duration(cfg.JWTExpireHour) * time.Hour,
		mode:       mode,
		publicAddr: cfg.ServerAddr,
		adminAddr:  cfg.AdminAddr,
	}
	server.aiChatHandler = newAIChatHandler(store, cfg)
	if mode == PortalAdmin {
		server.authCookieName = "admin_access_token"
	} else {
		server.authCookieName = "public_access_token"
	}
	server.registerRoutes()
	return server
}

func (s *Server) Engine() *gin.Engine {
	return s.engine
}

func (s *Server) registerRoutes() {
	staticFS := mustSubFS(assets, "static")
	s.engine.SetHTMLTemplate(s.templates)
	s.engine.StaticFS("/static", http.FS(staticFS))

	if s.mode == PortalAdmin {
		s.registerAdminRoutes()
		return
	}
	s.registerPublicRoutes()
}

func mustSubFS(fsys fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(fsys, dir)
	if err != nil {
		panic(err)
	}
	return sub
}

func (s *Server) handleLoginPage(c *gin.Context) {
	if _, err := s.authenticateRequest(c); err == nil {
		c.Redirect(http.StatusSeeOther, "/")
		return
	}
	s.renderLoginPage(c, http.StatusOK, c.Query("flash"))
}

func (s *Server) handleRegisterPage(c *gin.Context) {
	c.HTML(http.StatusOK, "register.gohtml", s.registerPageData(c.Query("flash")))
}

func (s *Server) handleRegister(c *gin.Context) {
	input := RegisterInput{
		Phone:    strings.TrimSpace(c.PostForm("phone")),
		Name:     strings.TrimSpace(c.PostForm("name")),
		Password: c.PostForm("password"),
		Role:     Role(c.PostForm("role")),
	}

	if err := ValidateRegisterInput(input); err != nil {
		c.HTML(http.StatusBadRequest, "register.gohtml", s.registerPageData(err.Error()))
		return
	}

	if _, err := s.store.GetUserByPhone(input.Phone); err == nil {
		c.HTML(http.StatusConflict, "register.gohtml", s.registerPageData("该手机号已注册"))
		return
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		c.HTML(http.StatusInternalServerError, "register.gohtml", s.registerPageData("注册失败，请稍后重试"))
		return
	}

	passwordHash, err := HashPassword(input.Password)
	if err != nil {
		c.HTML(http.StatusInternalServerError, "register.gohtml", s.registerPageData("鐎靛棛鐖滄径鍕倞婢惰精瑙﹂敍宀冾嚞缁嬪秴鎮楅柌宥堢槸"))
		return
	}

	user := User{
		ID:           newID("user"),
		Name:         input.Name,
		Phone:        input.Phone,
		PasswordHash: passwordHash,
		Role:         input.Role,
	}
	if err := s.store.RegisterUser(user); err != nil {
		flash := "注册失败，请稍后重试"
		if errors.Is(err, ErrPhoneAlreadyExists) {
			flash = "该手机号已注册"
		}
		c.HTML(http.StatusBadRequest, "register.gohtml", s.registerPageData(flash))
		return
	}

	c.Redirect(http.StatusSeeOther, "/login?popup="+url.QueryEscape("注册成功"))
}

func (s *Server) handleLogin(c *gin.Context) {
	phone := strings.TrimSpace(c.PostForm("phone"))
	password := c.PostForm("password")
	if phone == "" || password == "" {
		s.renderLoginPage(c, http.StatusBadRequest, "请输入手机号和密码")
		return
	}

	user, err := s.store.GetUserByPhone(phone)
	if err != nil || CheckPassword(user.PasswordHash, password) != nil {
		s.renderLoginPage(c, http.StatusUnauthorized, "手机号或密码错误")
		return
	}
	if s.mode == PortalAdmin && user.Role != RoleAdmin {
		s.renderLoginPage(c, http.StatusForbidden, "该入口仅管理员可用，请访问 "+s.publicLoginURL())
		return
	}
	if s.mode == PortalPublic && user.Role == RoleAdmin {
		s.renderLoginPage(c, http.StatusForbidden, "管理员请访问 "+s.adminLoginURL())
		return
	}

	token, err := s.issueToken(user)
	if err != nil {
		s.renderLoginPage(c, http.StatusInternalServerError, "登录失败，请稍后重试")
		return
	}

	s.setAuthCookie(c, token)
	c.Header("Authorization", "Bearer "+token)
	c.Redirect(http.StatusSeeOther, "/")
}

func (s *Server) handleLogout(c *gin.Context) {
	s.clearAuthCookie(c)
	c.Redirect(http.StatusSeeOther, "/login?flash="+url.QueryEscape("已退出登录"))
}

func (s *Server) handleIndex(c *gin.Context) {
	user := currentUserFromContext(c)
	snapshot := s.store.Snapshot()
	if s.mode == PortalAdmin {
		if user.Role != RoleAdmin {
			s.clearAuthCookie(c)
			c.Redirect(http.StatusSeeOther, s.publicLoginURL()+"?flash="+url.QueryEscape("请从公共端登录"))
			return
		}
		data := s.buildAdminPortalPage(snapshot, user, c.Query("flash"))
		data.Popup = c.Query("popup")
		c.HTML(http.StatusOK, "admin_layout.gohtml", data)
		return
	}
	if user.Role == RoleAdmin {
		s.clearAuthCookie(c)
		c.Redirect(http.StatusSeeOther, s.adminLoginURL()+"?flash="+url.QueryEscape("管理员请访问独立管理端"))
		return
	}
	data := s.buildDashboardPage(snapshot, user, c.Query("flash"), c.Query("visit_scope"), c.Query("alert_scope"))
	data.Popup = c.Query("popup")
	c.HTML(http.StatusOK, "layout.gohtml", data)
}

func (s *Server) handleElderDetail(c *gin.Context) {
	user := currentUserFromContext(c)
	snapshot := s.store.Snapshot()
	view, ok := findElderView(buildElderViews(snapshot), c.Param("id"))
	if !ok || !canAccessElder(user, snapshot, view.ID) {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("无权查看该老人档案"))
		return
	}

	data := s.basePageData(user)
	data.Title = "老人档案详情"
	data.DetailElder = &view
	data.BackPath = "/#elders"
	if back := strings.TrimSpace(c.Query("back")); back != "" {
		data.BackPath = back
	}
	if s.mode == PortalAdmin {
		data.BackPath = "/families"
	}
	data.CanEdit = user.Role == RoleFamily
	data.Flash = c.Query("flash")
	c.HTML(http.StatusOK, "elder_detail.gohtml", data)
}

func (s *Server) handleUpdateElder(c *gin.Context) {
	user := currentUserFromContext(c)
	snapshot := s.store.Snapshot()
	elderID := c.Param("id")
	if !canAccessElder(user, snapshot, elderID) || user.Role != RoleFamily {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("无权修改该老人档案"))
		return
	}

	age, _ := strconv.Atoi(c.PostForm("age"))
	elder := ElderProfile{
		ID:               elderID,
		Name:             strings.TrimSpace(c.PostForm("name")),
		Age:              age,
		Address:          strings.TrimSpace(c.PostForm("address")),
		Community:        strings.TrimSpace(c.PostForm("community")),
		LivingSituation:  strings.TrimSpace(c.PostForm("living_situation")),
		EmergencyContact: strings.TrimSpace(c.PostForm("emergency_contact")),
		RiskTags:         StringList(strings.Split(c.PostForm("risk_tags"), ",")),
	}
	if err := s.store.UpdateElder(elder); err != nil {
		c.Redirect(http.StatusSeeOther, "/elders/"+elderID+"?flash="+url.QueryEscape("更新失败，请稍后重试"))
		return
	}
	c.Redirect(http.StatusSeeOther, "/elders/"+elderID+"?flash="+url.QueryEscape("老人档案已更新"))
}

func (s *Server) handleDeleteElder(c *gin.Context) {
	user := currentUserFromContext(c)
	snapshot := s.store.Snapshot()
	elderID := c.Param("id")
	if !canAccessElder(user, snapshot, elderID) || user.Role != RoleFamily {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("无权删除该老人档案"))
		return
	}

	if err := s.store.DeleteElder(elderID); err != nil {
		c.Redirect(http.StatusSeeOther, "/elders/"+elderID+"?flash="+url.QueryEscape("删除失败，请稍后重试"))
		return
	}
	c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("老人档案已删除"))
}
func (s *Server) handlePlanDetail(c *gin.Context) {
	user := currentUserFromContext(c)
	snapshot := s.store.Snapshot()
	view, ok := findPlanViewForDetail(snapshot, c.Param("id"))
	if !ok || !canAccessPlan(user, snapshot, view.ID) {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("无权查看该关怀计划"))
		return
	}

	data := s.basePageData(user)
	data.Title = "关怀计划详情"
	data.DetailPlan = &view
	data.BackPath = "/#plans"
	if s.mode == PortalAdmin {
		data.BackPath = "/staff"
	}
	data.CanEdit = (user.Role == RoleFamily || user.Role == RoleAdmin) && !view.IsCanceled
	data.CanCancel = user.Role == RoleFamily && !view.IsCanceled
	data.PlanOwners = selectablePlanOwners(snapshot.Users)
	data.Flash = c.Query("flash")
	c.HTML(http.StatusOK, "plan_detail.gohtml", data)
}

func (s *Server) handleUpdatePlan(c *gin.Context) {
	user := currentUserFromContext(c)
	snapshot := s.store.Snapshot()
	planID := c.Param("id")
	if !canAccessPlan(user, snapshot, planID) || !(user.Role == RoleFamily || user.Role == RoleAdmin) {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("无权修改该关怀计划"))
		return
	}

	nextVisitAt, _ := time.Parse("2006-01-02T15:04", c.PostForm("next_visit_at"))
	plan := CarePlan{
		ID:          planID,
		Frequency:   c.PostForm("frequency"),
		Method:      strings.TrimSpace(c.PostForm("method")),
		OwnerID:     c.PostForm("owner_id"),
		NextVisitAt: nextVisitAt,
		HolidayCare: c.PostForm("holiday_care") == "on",
	}
	if err := s.store.UpdatePlan(plan); err != nil {
		c.Redirect(http.StatusSeeOther, "/plans/"+planID+"?flash="+url.QueryEscape("更新失败，请稍后重试"))
		return
	}
	c.Redirect(http.StatusSeeOther, "/plans/"+planID+"?flash="+url.QueryEscape("关怀计划已更新"))
}

func (s *Server) handleCancelPlan(c *gin.Context) {
	user := currentUserFromContext(c)
	snapshot := s.store.Snapshot()
	planID := c.Param("id")
	if !canAccessPlan(user, snapshot, planID) || user.Role != RoleFamily {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("无权取消该关怀计划"))
		return
	}

	if err := s.store.CancelPlan(planID, user); err != nil {
		flash := "取消关怀计划失败，请稍后重试"
		if errors.Is(err, ErrPlanAlreadyCanceled) {
			flash = "该关怀计划已取消"
		}
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape(flash))
		return
	}

	c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("关怀计划已取消，关联工单已同步结案"))
}

func (s *Server) handleVisitDetail(c *gin.Context) {
	user := currentUserFromContext(c)
	snapshot := s.store.Snapshot()
	view, ok := findVisitView(buildVisitViews(snapshot), c.Param("id"))
	if !ok || !canAccessVisit(user, snapshot, view.ID) {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("无权查看该走访记录"))
		return
	}

	data := s.basePageData(user)
	data.Title = "走访记录详情"
	data.DetailVisit = &view
	data.BackPath = "/#visits"
	if back := strings.TrimSpace(c.Query("back")); back != "" {
		data.BackPath = back
	}
	if s.mode == PortalAdmin {
		data.BackPath = "/visits"
	}
	data.Flash = c.Query("flash")
	c.HTML(http.StatusOK, "visit_detail.gohtml", data)
}

func (s *Server) handleTicketDetail(c *gin.Context) {
	user := currentUserFromContext(c)
	snapshot := s.store.Snapshot()
	view, ok := findTicketView(buildTicketViews(snapshot), c.Param("id"))
	if !ok || !canAccessTicket(user, snapshot, view.ID) {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("无权查看该工单"))
		return
	}

	data := s.basePageData(user)
	data.Title = "工单详情"
	data.DetailTicket = &view
	if back := strings.TrimSpace(c.Query("back")); back != "" {
		data.BackPath = back
	} else if user.Role == RoleFamily {
		data.BackPath = "/#dashboard"
	} else if s.mode == PortalAdmin {
		data.BackPath = "/"
	} else {
		data.BackPath = "/staff/tickets"
	}
	data.Flash = c.Query("flash")
	c.HTML(http.StatusOK, "ticket_detail.gohtml", data)
}

func (s *Server) handleCreateElder(c *gin.Context) {
	user := currentUserFromContext(c)
	if user.Role != RoleAdmin && user.Role != RoleFamily {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("瑜版挸澧犵憴鎺曞娑撳秴褰查弬鏉款杻閼颁椒姹夊锝嗩攳"))
		return
	}

	age, _ := strconv.Atoi(c.PostForm("age"))
	elder := ElderProfile{
		Name:             c.PostForm("name"),
		Age:              age,
		Address:          c.PostForm("address"),
		Community:        c.PostForm("community"),
		LivingSituation:  c.PostForm("living_situation"),
		EmergencyContact: c.PostForm("emergency_contact"),
		RiskTags:         StringList(strings.Split(c.PostForm("risk_tags"), ",")),
	}
	familyID := c.PostForm("family_id")
	if user.Role == RoleFamily {
		familyID = user.ID
	}
	if err := s.store.AddElder(elder, familyID); err != nil {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape(err.Error()))
		return
	}
	c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("老人档案已新增"))
}

func (s *Server) handleCreatePlan(c *gin.Context) {
	user := currentUserFromContext(c)
	if user.Role != RoleAdmin && user.Role != RoleFamily {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("当前角色不可创建关怀计划"))
		return
	}

	if user.Role == RoleFamily {
		snapshot := s.store.Snapshot()
		if !boundElderIDSet(snapshot, user.ID)[c.PostForm("elder_id")] {
			c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("只能为自己绑定的老人创建关怀计划"))
			return
		}
	}

	nextVisitAt, _ := time.Parse("2006-01-02T15:04", c.PostForm("next_visit_at"))
	plan := CarePlan{
		ElderID:     c.PostForm("elder_id"),
		Frequency:   c.PostForm("frequency"),
		Method:      c.PostForm("method"),
		OwnerID:     c.PostForm("owner_id"),
		NextVisitAt: nextVisitAt,
		HolidayCare: c.PostForm("holiday_care") == "on",
	}
	if err := s.store.AddPlan(plan, user); err != nil {
		flash := err.Error()
		if errors.Is(err, ErrPlanAlreadyExists) {
			flash = "同一位老人只能创建一个关怀计划"
		}
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape(flash))
		return
	}
	c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("关怀计划已创建"))
}

func (s *Server) handleCreateVisit(c *gin.Context) {
	user := currentUserFromContext(c)
	if user.Role != RoleWorker && user.Role != RoleVolunteer && user.Role != RoleAdmin {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("当前角色不可提交走访记录"))
		return
	}

	visitAt, _ := time.Parse("2006-01-02T15:04", c.PostForm("visit_at"))
	visit := VisitRecord{
		ElderID:       c.PostForm("elder_id"),
		VisitorID:     user.ID,
		VisitorName:   user.Name,
		VisitAt:       visitAt,
		Method:        c.PostForm("method"),
		Summary:       c.PostForm("summary"),
		Status:        c.PostForm("status"),
		NeedFollowUp:  c.PostForm("need_follow_up") == "on",
		ServiceNeeded: c.PostForm("service_needed"),
	}

	if user.Role == RoleWorker || user.Role == RoleVolunteer {
		snapshot := s.store.Snapshot()
		if !elderInSet(visit.ElderID, activeAssignedElderIDSet(snapshot.Tickets, user.ID)) {
			c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("只能为自己负责工单的老人提交走访记录"))
			return
		}
	}

	if err := s.store.AddVisit(visit); err != nil {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape(err.Error()))
		return
	}
	c.Redirect(http.StatusSeeOther, withFlash("/#visits", "走访记录已提交"))
}

func (s *Server) handleCreateTicket(c *gin.Context) {
	user := currentUserFromContext(c)
	if user.Role != RoleAdmin {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("瑜版挸澧犵憴鎺曞娑撳秴褰查崚娑樼紦閺堝秴濮熷銉ュ礋"))
		return
	}

	dueAt, _ := time.Parse("2006-01-02T15:04", c.PostForm("due_at"))
	ticket := ServiceTicket{
		ElderID:       c.PostForm("elder_id"),
		RequesterID:   user.ID,
		RequesterName: user.Name,
		Type:          c.PostForm("type"),
		Description:   c.PostForm("description"),
		Priority:      c.PostForm("priority"),
		Status:        TicketSubmitted,
		DueAt:         dueAt,
	}
	if err := s.store.AddTicket(ticket); err != nil {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape(err.Error()))
		return
	}
	c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("服务工单已创建"))
}

func (s *Server) handleUpdateTicket(c *gin.Context) {
	user := currentUserFromContext(c)
	snapshot := s.store.Snapshot()
	ticketID := c.PostForm("ticket_id")
	if !canAccessTicket(user, snapshot, ticketID) || (user.Role != RoleWorker && user.Role != RoleVolunteer) {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("无权提交该工单状态变更"))
		return
	}

	if err := s.store.RequestTicketStatusChange(ticketID, TicketStatus(c.PostForm("status")), user, c.PostForm("remark")); err != nil {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape(err.Error()))
		return
	}
	c.Redirect(http.StatusSeeOther, "/?popup="+url.QueryEscape("申请已提交，等待管理员审批")+"#flow")
}

func (s *Server) handleReadAlert(c *gin.Context) {
	user := currentUserFromContext(c)
	if err := s.store.MarkAlertRead(c.PostForm("alert_id"), user.ID); err != nil {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape(err.Error()))
		return
	}
	target := strings.TrimSpace(c.PostForm("redirect_to"))
	if target == "" {
		target = "/#alerts"
	}
	c.Redirect(http.StatusSeeOther, withFlash(target, "提醒已标记为已读"))
}

func (s *Server) basePageData(user User) PageData {
	return PageData{
		Role:        user.Role,
		CurrentUser: user,
		RoleLabel:   roleLabel(user.Role),
		IsFamily:    user.Role == RoleFamily,
		IsStaff:     user.Role == RoleWorker || user.Role == RoleVolunteer,
		IsAdmin:     user.Role == RoleAdmin,
	}
}

func (s *Server) buildDashboardPage(snapshot DataSnapshot, user User, flash, visitScope, alertScope string) PageData {
	base := s.basePageData(user)
	base.Title = "老年人社区服务与关怀平台"
	base.Flash = flash
	base.NowDateTime = time.Now().Format("2006-01-02T15:04")
	base.AlertsTitle = "风险提醒"

	switch user.Role {
	case RoleFamily:
		return buildFamilyPage(base, snapshot, user, visitScope, alertScope)
	case RoleWorker, RoleVolunteer:
		return buildStaffPage(base, snapshot, user)
	default:
		return buildAdminPage(base, snapshot)
	}
}

func buildFamilyPage(base PageData, snapshot DataSnapshot, user User, visitScope, alertScope string) PageData {
	elderViews := buildElderViews(snapshot)
	planViews := buildPlanViews(snapshot)
	visitViews := buildVisitViews(snapshot)
	ticketViews := buildTicketViews(snapshot)

	boundIDs := boundElderIDSet(snapshot, user.ID)
	base.Elders = filterElderViewsByIDs(elderViews, boundIDs)
	base.Plans = filterPlanViewsByElderIDs(planViews, boundIDs)
	base.Tickets = filterTicketViewsByElderIDs(ticketViews, boundIDs)

	allVisits := filterVisitViewsByElderIDs(visitViews, boundIDs)
	recentVisits, historyVisits := splitVisitViewsByWindow(allVisits, 7*24*time.Hour)
	base.VisitsScope = "recent"
	base.VisitsTitle = "近 7 天走访记录"
	base.VisitToggleHref = "/?visit_scope=history#visits"
	base.VisitToggleLabel = "历史记录"
	base.Visits = recentVisits
	if visitScope == "history" {
		base.VisitsScope = "history"
		base.VisitsTitle = "历史走访记录"
		base.VisitToggleHref = "/?visit_scope=recent#visits"
		base.VisitToggleLabel = "查看近 7 天"
		base.Visits = historyVisits
	}

	allAlerts := filterFamilyAlerts(snapshot, user, boundIDs, ticketIDSet(base.Tickets))
	base.AlertsScope = "current"
	base.AlertsTitle = "风险提醒"
	base.AlertToggleHref = "/?alert_scope=history#alerts"
	base.AlertToggleLabel = "历史提醒"
	base.Alerts = allAlerts
	if alertScope == "history" {
		base.AlertsScope = "history"
		base.AlertsTitle = "历史提醒记录"
		base.AlertToggleHref = "/?alert_scope=current#alerts"
		base.AlertToggleLabel = "当前提醒"
		base.Alerts = readAlerts(allAlerts)
	}

	base.MetricCards = buildFamilyDashboardMetricCards(base.Elders, allVisits, base.Tickets, allAlerts)
	base.PlanOwners = selectablePlanOwners(snapshot.Users)
	base.PlanCandidates = availablePlanElders(base.Elders, base.Plans)
	base.SummaryTitle = "服务订单"
	base.SummaryTip = "展示自己绑定老人的全部服务订单，可查看详情，已结案订单会单独标记。"
	return base
}

func buildStaffPage(base PageData, snapshot DataSnapshot, user User) PageData {
	ticketViews := buildTicketViews(snapshot)
	visitViews := buildVisitViews(snapshot)
	base.Tickets = filterTicketViewsByAssignedUser(ticketViews, user.ID)
	base.FlowTickets = activeTicketViews(base.Tickets)
	elderIDs := assignedElderIDSet(snapshot.Tickets, user.ID)
	base.Elders = filterElderViewsByIDs(buildElderViews(snapshot), elderIDs)
	base.Visits = filterVisitViewsByElderIDs(visitViews, elderIDs)
	base.Logs = reverseLogs(filterLogsByTicketIDs(snapshot.TicketLogs, ticketIDSet(base.Tickets)))
	base.Alerts = filterStaffAlerts(snapshot, user, elderIDs, ticketIDSet(base.Tickets))
	base.MetricCards = buildStaffMetricCards(base.Tickets, elderIDs, base.Alerts)
	base.SummaryTitle = "统计摘要"
	base.SummaryTip = "只展示自己负责工单的类型，点击可查看工单详情。"
	base.FlowTitle = "工单流转"
	base.VisitsTitle = "走访记录"
	base.LogsTitle = "最近工单日志"
	return base
}

func buildAdminPage(base PageData, snapshot DataSnapshot) PageData {
	base.Elders = buildElderViews(snapshot)
	base.Plans = buildPlanViews(snapshot)
	base.Visits = buildVisitViews(snapshot)
	base.Tickets = buildTicketViews(snapshot)
	base.FlowTickets = base.Tickets
	base.Alerts = buildAdminAlertViews(snapshot, 0)
	base.Logs = reverseLogs(snapshot.TicketLogs)
	base.PlanOwners = selectablePlanOwners(snapshot.Users)
	base.MetricCards = buildAdminMetricCards(snapshot)
	base.SummaryTitle = "统计摘要"
	base.SummaryTip = "展示系统整体工单分布。"
	base.FlowTitle = "工单流转"
	base.VisitsTitle = "走访记录"
	base.LogsTitle = "最近工单日志"
	return base
}

func buildFamilyMetricCards(elders []ElderProfileView, visits []VisitView, tickets []TicketView, alerts []AlertView) []MetricCard {
	recentVisits := 0
	for _, visit := range visits {
		if visit.VisitAt.After(time.Now().Add(-7 * 24 * time.Hour)) {
			recentVisits++
		}
	}
	openTickets := 0
	for _, ticket := range tickets {
		if ticket.Status != TicketDone && ticket.Status != TicketClosed {
			openTickets++
		}
	}
	return []MetricCard{
		{Label: "绑定老人数量", Value: strconv.Itoa(len(elders)), Subtitle: "当前账号可查看的老人总数"},
		{Label: "近 7 天走访", Value: strconv.Itoa(recentVisits), Subtitle: fmt.Sprintf("累计走访记录 %d 条", len(visits))},
		{Label: "服务订单数量", Value: strconv.Itoa(len(tickets)), Subtitle: fmt.Sprintf("处理中 %d 单", openTickets)},
		{Label: "风险提醒", Value: strconv.Itoa(len(alerts)), Subtitle: "仅统计自己绑定老人的提醒"},
	}
}

func buildFamilyDashboardMetricCards(elders []ElderProfileView, visits []VisitView, tickets []TicketView, alerts []AlertView) []MetricCard {
	recentVisits := 0
	for _, visit := range visits {
		if visit.VisitAt.After(time.Now().Add(-7 * 24 * time.Hour)) {
			recentVisits++
		}
	}
	openTickets := 0
	for _, ticket := range tickets {
		if ticket.Status != TicketDone && ticket.Status != TicketClosed {
			openTickets++
		}
	}
	return []MetricCard{
		{Label: "绑定老人数量", Value: strconv.Itoa(len(elders)), Subtitle: "当前账号可查看的老人总数", Href: "/#elders"},
		{Label: "近 7 天走访", Value: strconv.Itoa(recentVisits), Subtitle: fmt.Sprintf("累计走访记录 %d 条", len(visits)), Href: "/?visit_scope=recent#visits"},
		{Label: "服务订单数量", Value: strconv.Itoa(len(tickets)), Subtitle: fmt.Sprintf("处理中 %d 单", openTickets), Href: "/#summary"},
		{Label: "风险提醒", Value: strconv.Itoa(len(alerts)), Subtitle: "仅统计自己绑定老人的提醒", Href: "/?alert_scope=current#alerts"},
	}
}

func buildStaffMetricCards(tickets []TicketView, elderIDs map[string]bool, alerts []AlertView) []MetricCard {
	doing := 0
	done := 0
	unread := 0
	for _, ticket := range tickets {
		if ticket.Status == TicketDoing || ticket.Status == TicketAssigned || ticket.Status == TicketReviewing || ticket.Status == TicketSubmitted {
			doing++
		}
		if ticket.Status == TicketDone || ticket.Status == TicketClosed {
			done++
		}
	}
	for _, alert := range alerts {
		if !alert.IsRead {
			unread++
		}
	}
	return []MetricCard{
		{Label: "服务老人数量", Value: strconv.Itoa(len(elderIDs)), Subtitle: "自己负责工单覆盖的老人数量", Href: "/staff/elders"},
		{Label: "负责工单数量", Value: strconv.Itoa(len(tickets)), Subtitle: fmt.Sprintf("已完成 %d 单", done), Href: "/staff/tickets"},
		{Label: "进行中工单", Value: strconv.Itoa(doing), Subtitle: "仅统计自己当前负责的工单", Href: "/staff/tickets?scope=doing"},
		{Label: "相关提醒", Value: strconv.Itoa(unread), Subtitle: fmt.Sprintf("历史提醒共 %d 条", len(alerts)), Href: "/staff/alerts"},
	}
}

func buildAdminMetricCards(snapshot DataSnapshot) []MetricCard {
	allVisits := buildVisitViews(snapshot)
	allTickets := buildTicketViews(snapshot)
	recentVisits := 0
	for _, visit := range allVisits {
		if visit.VisitAt.After(time.Now().Add(-7 * 24 * time.Hour)) {
			recentVisits++
		}
	}
	openTickets := 0
	for _, ticket := range allTickets {
		if ticket.Status != TicketDone && ticket.Status != TicketClosed {
			openTickets++
		}
	}
	return []MetricCard{
		{Label: "老人总数", Value: strconv.Itoa(len(snapshot.Elders)), Subtitle: "系统内全部老人档案"},
		{Label: "近 7 天走访", Value: strconv.Itoa(recentVisits), Subtitle: fmt.Sprintf("总走访记录 %d 条", len(allVisits))},
		{Label: "未闭环工单", Value: strconv.Itoa(openTickets), Subtitle: fmt.Sprintf("工单总数 %d 单", len(allTickets))},
		{Label: "提醒总数", Value: strconv.Itoa(len(snapshot.Alerts)), Subtitle: "系统当前全部提醒"},
	}
}

func buildElderViews(snapshot DataSnapshot) []ElderProfileView {
	users := userMap(snapshot.Users)
	familyNames := map[string][]string{}
	familyPhones := map[string][]string{}
	for _, binding := range snapshot.Bindings {
		if family, ok := users[binding.FamilyID]; ok {
			familyNames[binding.ElderID] = append(familyNames[binding.ElderID], family.Name)
			familyPhones[binding.ElderID] = append(familyPhones[binding.ElderID], family.Phone)
		}
	}

	result := make([]ElderProfileView, 0, len(snapshot.Elders))
	for _, elder := range snapshot.Elders {
		result = append(result, ElderProfileView{
			ElderProfile: elder,
			FamilyNames:  strings.Join(familyNames[elder.ID], " / "),
			FamilyPhones: strings.Join(familyPhones[elder.ID], " / "),
		})
	}
	slices.SortFunc(result, func(a, b ElderProfileView) int { return strings.Compare(a.Name, b.Name) })
	return result
}

func buildPlanViews(snapshot DataSnapshot) []PlanView {
	elders := elderMap(snapshot.Elders)
	users := userMap(snapshot.Users)
	result := make([]PlanView, 0, len(snapshot.Plans))
	for _, plan := range snapshot.Plans {
		if plan.IsCanceled {
			continue
		}
		owner := users[plan.OwnerID]
		result = append(result, PlanView{
			CarePlan:   plan,
			ElderName:  elders[plan.ElderID].Name,
			OwnerName:  owner.Name,
			OwnerPhone: owner.Phone,
		})
	}
	slices.SortFunc(result, func(a, b PlanView) int {
		if a.NextVisitAt.Before(b.NextVisitAt) {
			return -1
		}
		if a.NextVisitAt.After(b.NextVisitAt) {
			return 1
		}
		return 0
	})
	return result
}

func buildVisitViews(snapshot DataSnapshot) []VisitView {
	elders := elderMap(snapshot.Elders)
	users := userMap(snapshot.Users)
	familyNames := map[string][]string{}
	familyPhones := map[string][]string{}
	for _, binding := range snapshot.Bindings {
		if family, ok := users[binding.FamilyID]; ok {
			familyNames[binding.ElderID] = append(familyNames[binding.ElderID], family.Name)
			familyPhones[binding.ElderID] = append(familyPhones[binding.ElderID], family.Phone)
		}
	}

	result := make([]VisitView, 0, len(snapshot.Visits))
	for _, visit := range snapshot.Visits {
		result = append(result, VisitView{
			VisitRecord:  visit,
			ElderName:    elders[visit.ElderID].Name,
			FamilyNames:  strings.Join(familyNames[visit.ElderID], " / "),
			FamilyPhones: strings.Join(familyPhones[visit.ElderID], " / "),
		})
	}
	slices.SortFunc(result, func(a, b VisitView) int {
		if a.VisitAt.After(b.VisitAt) {
			return -1
		}
		if a.VisitAt.Before(b.VisitAt) {
			return 1
		}
		return 0
	})
	return result
}

func buildTicketViews(snapshot DataSnapshot) []TicketView {
	elders := elderMap(snapshot.Elders)
	users := userMap(snapshot.Users)
	familyNames := map[string][]string{}
	familyPhones := map[string][]string{}
	for _, binding := range snapshot.Bindings {
		if family, ok := users[binding.FamilyID]; ok {
			familyNames[binding.ElderID] = append(familyNames[binding.ElderID], family.Name)
			familyPhones[binding.ElderID] = append(familyPhones[binding.ElderID], family.Phone)
		}
	}

	result := make([]TicketView, 0, len(snapshot.Tickets))
	for _, ticket := range snapshot.Tickets {
		assigned := users[ticket.AssignedToID]
		requester := users[ticket.RequesterID]
		result = append(result, TicketView{
			ServiceTicket:  ticket,
			ElderName:      elders[ticket.ElderID].Name,
			AssignedPhone:  assigned.Phone,
			RequesterPhone: requester.Phone,
			FamilyNames:    strings.Join(familyNames[ticket.ElderID], " / "),
			FamilyPhones:   strings.Join(familyPhones[ticket.ElderID], " / "),
		})
	}
	slices.SortFunc(result, func(a, b TicketView) int {
		if a.UpdatedAt.After(b.UpdatedAt) {
			return -1
		}
		if a.UpdatedAt.Before(b.UpdatedAt) {
			return 1
		}
		return 0
	})
	return result
}

func selectablePlanOwners(users []User) []User {
	result := make([]User, 0)
	for _, user := range users {
		if user.Role == RoleWorker || user.Role == RoleVolunteer {
			result = append(result, user)
		}
	}
	slices.SortFunc(result, func(a, b User) int { return strings.Compare(a.Name, b.Name) })
	return result
}

func userMap(users []User) map[string]User {
	result := map[string]User{}
	for _, user := range users {
		result[user.ID] = user
	}
	return result
}

func elderMap(elders []ElderProfile) map[string]ElderProfile {
	result := map[string]ElderProfile{}
	for _, elder := range elders {
		result[elder.ID] = elder
	}
	return result
}

func boundElderIDSet(snapshot DataSnapshot, familyID string) map[string]bool {
	result := map[string]bool{}
	for _, binding := range snapshot.Bindings {
		if binding.FamilyID == familyID {
			result[binding.ElderID] = true
		}
	}
	return result
}

func assignedElderIDSet(tickets []ServiceTicket, userID string) map[string]bool {
	result := map[string]bool{}
	for _, ticket := range tickets {
		if ticket.AssignedToID == userID {
			result[ticket.ElderID] = true
		}
	}
	return result
}

func activeAssignedElderIDSet(tickets []ServiceTicket, userID string) map[string]bool {
	result := map[string]bool{}
	for _, ticket := range tickets {
		if ticket.AssignedToID == userID && ticket.Status != TicketDone && ticket.Status != TicketClosed {
			result[ticket.ElderID] = true
		}
	}
	return result
}

func ticketIDSet(tickets []TicketView) map[string]bool {
	result := map[string]bool{}
	for _, ticket := range tickets {
		result[ticket.ID] = true
	}
	return result
}

func elderInSet(elderID string, set map[string]bool) bool {
	return set[elderID]
}

func filterElderViewsByIDs(elders []ElderProfileView, elderIDs map[string]bool) []ElderProfileView {
	result := make([]ElderProfileView, 0)
	for _, elder := range elders {
		if elderIDs[elder.ID] {
			result = append(result, elder)
		}
	}
	return result
}

func filterPlanViewsByElderIDs(plans []PlanView, elderIDs map[string]bool) []PlanView {
	result := make([]PlanView, 0)
	for _, plan := range plans {
		if elderIDs[plan.ElderID] {
			result = append(result, plan)
		}
	}
	return result
}

func filterVisitViewsByElderIDs(visits []VisitView, elderIDs map[string]bool) []VisitView {
	result := make([]VisitView, 0)
	for _, visit := range visits {
		if elderIDs[visit.ElderID] {
			result = append(result, visit)
		}
	}
	return result
}

func filterTicketViewsByElderIDs(tickets []TicketView, elderIDs map[string]bool) []TicketView {
	result := make([]TicketView, 0)
	for _, ticket := range tickets {
		if elderIDs[ticket.ElderID] {
			result = append(result, ticket)
		}
	}
	return result
}

func filterTicketViewsByAssignedUser(tickets []TicketView, userID string) []TicketView {
	result := make([]TicketView, 0)
	for _, ticket := range tickets {
		if ticket.AssignedToID == userID {
			result = append(result, ticket)
		}
	}
	return result
}

func activeTicketViews(tickets []TicketView) []TicketView {
	result := make([]TicketView, 0)
	for _, ticket := range tickets {
		if ticket.Status == TicketDone || ticket.Status == TicketClosed {
			continue
		}
		result = append(result, ticket)
	}
	return result
}

func availablePlanElders(elders []ElderProfileView, plans []PlanView) []ElderProfileView {
	planned := map[string]bool{}
	for _, plan := range plans {
		planned[plan.ElderID] = true
	}

	result := make([]ElderProfileView, 0)
	for _, elder := range elders {
		if !planned[elder.ID] {
			result = append(result, elder)
		}
	}
	return result
}

func filterLogsByTicketIDs(logs []TicketActionLog, ticketIDs map[string]bool) []TicketActionLog {
	result := make([]TicketActionLog, 0)
	for _, log := range logs {
		if ticketIDs[log.TicketID] {
			result = append(result, log)
		}
	}
	return result
}

func filterFamilyAlerts(snapshot DataSnapshot, user User, elderIDs map[string]bool, ticketIDs map[string]bool) []AlertView {
	return buildAlertViews(snapshot, user, func(alert AlertMessage) bool {
		if alert.SourceType == "manual" {
			return alert.TargetRole == RoleFamily
		}
		return (alert.SourceType == "elder" && elderIDs[alert.SourceID]) ||
			(alert.SourceType == "ticket" && ticketIDs[alert.SourceID])
	})
}

func filterStaffAlerts(snapshot DataSnapshot, user User, elderIDs map[string]bool, ticketIDs map[string]bool) []AlertView {
	return buildAlertViews(snapshot, user, func(alert AlertMessage) bool {
		if alert.SourceType == "manual" {
			return alert.TargetRole == user.Role
		}
		return (alert.SourceType == "elder" && elderIDs[alert.SourceID]) ||
			(alert.SourceType == "ticket" && ticketIDs[alert.SourceID])
	})
}

func findElderView(elders []ElderProfileView, elderID string) (ElderProfileView, bool) {
	for _, elder := range elders {
		if elder.ID == elderID {
			return elder, true
		}
	}
	return ElderProfileView{}, false
}

func findPlanView(plans []PlanView, planID string) (PlanView, bool) {
	for _, plan := range plans {
		if plan.ID == planID {
			return plan, true
		}
	}
	return PlanView{}, false
}

func findPlanViewForDetail(snapshot DataSnapshot, planID string) (PlanView, bool) {
	elders := elderMap(snapshot.Elders)
	users := userMap(snapshot.Users)
	for _, plan := range snapshot.Plans {
		if plan.ID != planID {
			continue
		}
		owner := users[plan.OwnerID]
		return PlanView{
			CarePlan:   plan,
			ElderName:  elders[plan.ElderID].Name,
			OwnerName:  owner.Name,
			OwnerPhone: owner.Phone,
		}, true
	}
	return PlanView{}, false
}

func findVisitView(visits []VisitView, visitID string) (VisitView, bool) {
	for _, visit := range visits {
		if visit.ID == visitID {
			return visit, true
		}
	}
	return VisitView{}, false
}

func findTicketView(tickets []TicketView, ticketID string) (TicketView, bool) {
	for _, ticket := range tickets {
		if ticket.ID == ticketID {
			return ticket, true
		}
	}
	return TicketView{}, false
}

func canAccessElder(user User, snapshot DataSnapshot, elderID string) bool {
	switch user.Role {
	case RoleFamily:
		return boundElderIDSet(snapshot, user.ID)[elderID]
	case RoleWorker, RoleVolunteer:
		return assignedElderIDSet(snapshot.Tickets, user.ID)[elderID]
	case RoleAdmin:
		return true
	default:
		return false
	}
}

func canAccessPlan(user User, snapshot DataSnapshot, planID string) bool {
	for _, plan := range snapshot.Plans {
		if plan.ID != planID {
			continue
		}
		switch user.Role {
		case RoleFamily:
			return boundElderIDSet(snapshot, user.ID)[plan.ElderID]
		case RoleAdmin:
			return true
		default:
			return false
		}
	}
	return false
}

func canAccessVisit(user User, snapshot DataSnapshot, visitID string) bool {
	for _, visit := range snapshot.Visits {
		if visit.ID != visitID {
			continue
		}
		switch user.Role {
		case RoleFamily:
			return boundElderIDSet(snapshot, user.ID)[visit.ElderID]
		case RoleWorker, RoleVolunteer:
			return assignedElderIDSet(snapshot.Tickets, user.ID)[visit.ElderID]
		case RoleAdmin:
			return true
		default:
			return false
		}
	}
	return false
}

func canAccessTicket(user User, snapshot DataSnapshot, ticketID string) bool {
	for _, ticket := range snapshot.Tickets {
		if ticket.ID != ticketID {
			continue
		}
		switch user.Role {
		case RoleFamily:
			return boundElderIDSet(snapshot, user.ID)[ticket.ElderID]
		case RoleWorker, RoleVolunteer:
			return ticket.AssignedToID == user.ID
		case RoleAdmin:
			return true
		default:
			return false
		}
	}
	return false
}

func reverseLogs(logs []TicketActionLog) []TicketActionLog {
	result := append([]TicketActionLog(nil), logs...)
	slices.SortFunc(result, func(a, b TicketActionLog) int {
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		if a.CreatedAt.Before(b.CreatedAt) {
			return 1
		}
		return 0
	})
	if len(result) > 8 {
		return result[:8]
	}
	return result
}

func buildAlertViews(snapshot DataSnapshot, user User, match func(AlertMessage) bool) []AlertView {
	userReadSet := alertReadUserSet(snapshot.AlertReads, user.ID)
	readCounts := alertReadCountMap(snapshot.AlertReads)
	readTotals := alertReadTotalMap(snapshot.Users)
	result := make([]AlertView, 0)
	for _, alert := range snapshot.Alerts {
		if !match(alert) {
			continue
		}
		result = append(result, AlertView{
			AlertMessage: alert,
			IsRead:       userReadSet[alert.ID],
			ReadCount:    readCounts[alert.ID],
			ReadTotal:    readTotals[alert.TargetRole],
		})
	}
	sortAlertViews(result)
	return result
}

func buildAdminAlertViews(snapshot DataSnapshot, limit int) []AlertView {
	readCounts := alertReadCountMap(snapshot.AlertReads)
	readTotals := alertReadTotalMap(snapshot.Users)
	result := make([]AlertView, 0, len(snapshot.Alerts))
	for _, alert := range snapshot.Alerts {
		result = append(result, AlertView{
			AlertMessage: alert,
			ReadCount:    readCounts[alert.ID],
			ReadTotal:    readTotals[alert.TargetRole],
		})
	}
	slices.SortFunc(result, func(a, b AlertView) int {
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		if a.CreatedAt.Before(b.CreatedAt) {
			return 1
		}
		return 0
	})
	if limit > 0 && len(result) > limit {
		return result[:limit]
	}
	return result
}

func unreadAlerts(alerts []AlertView) []AlertView {
	result := make([]AlertView, 0, len(alerts))
	for _, alert := range alerts {
		if !alert.IsRead {
			result = append(result, alert)
		}
	}
	return result
}

func readAlerts(alerts []AlertView) []AlertView {
	result := make([]AlertView, 0, len(alerts))
	for _, alert := range alerts {
		if alert.IsRead {
			result = append(result, alert)
		}
	}
	return result
}

func splitVisitViewsByWindow(visits []VisitView, window time.Duration) ([]VisitView, []VisitView) {
	cutoff := time.Now().Add(-window)
	recent := make([]VisitView, 0, len(visits))
	history := make([]VisitView, 0, len(visits))
	for _, visit := range visits {
		if visit.VisitAt.Before(cutoff) {
			history = append(history, visit)
			continue
		}
		recent = append(recent, visit)
	}
	return recent, history
}

func alertReadUserSet(reads []AlertReadRecord, userID string) map[string]bool {
	result := map[string]bool{}
	for _, read := range reads {
		if read.UserID == userID {
			result[read.AlertID] = true
		}
	}
	return result
}

func alertReadCountMap(reads []AlertReadRecord) map[string]int {
	result := map[string]int{}
	for _, read := range reads {
		result[read.AlertID]++
	}
	return result
}

func alertReadTotalMap(users []User) map[Role]int {
	result := map[Role]int{}
	for _, user := range users {
		result[user.Role]++
	}
	return result
}

func sortAlertViews(alerts []AlertView) {
	slices.SortFunc(alerts, func(a, b AlertView) int {
		if a.IsRead != b.IsRead {
			if a.IsRead {
				return 1
			}
			return -1
		}
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		if a.CreatedAt.Before(b.CreatedAt) {
			return 1
		}
		return 0
	})
}

func withFlash(target, flash string) string {
	if flash == "" {
		return target
	}
	base, fragment, hasFragment := strings.Cut(target, "#")
	separator := "?"
	if strings.Contains(base, "?") {
		separator = "&"
	}
	result := base + separator + "flash=" + url.QueryEscape(flash)
	if hasFragment {
		result += "#" + fragment
	}
	return result
}

func displayTicketStatusLabel(status TicketStatus) string {
	switch status {
	case TicketSubmitted:
		return "\u5f85\u63d0\u4ea4"
	case TicketReviewing:
		return "\u5ba1\u6838\u4e2d"
	case TicketAssigned:
		return "\u5df2\u5206\u6d3e"
	case TicketDoing:
		return "\u670d\u52a1\u4e2d"
	case TicketDone:
		return "\u5df2\u5b8c\u6210"
	case TicketClosed:
		return "\u5df2\u7ed3\u6848"
	default:
		return string(status)
	}
}

func displayTicketClosureBadgeText(reason string) string {
	if reason == ticketClosureCancelled {
		return "\u5df2\u53d6\u6d88"
	}
	return "\u5df2\u7ed3\u6848"
}

func displayRoleLabel(role Role) string {
	switch role {
	case RoleAdmin:
		return "\u7ba1\u7406\u5458"
	case RoleWorker:
		return "\u793e\u5de5"
	case RoleVolunteer:
		return "\u5fd7\u613f\u8005"
	case RoleFamily:
		return "\u5bb6\u5c5e"
	default:
		return "\u5e73\u53f0\u7528\u6237"
	}
}

func ticketStatusLabel(status TicketStatus) string {
	switch status {
	case TicketSubmitted:
		return "待提交"
	case TicketReviewing:
		return "审核中"
	case TicketAssigned:
		return "已分派"
	case TicketDoing:
		return "服务中"
	case TicketDone:
		return "已完成"
	case TicketClosed:
		return "已结案"
	default:
		return string(status)
	}
}

func ticketNextStatuses(current TicketStatus) []TicketStatus {
	order := []TicketStatus{
		TicketSubmitted,
		TicketReviewing,
		TicketAssigned,
		TicketDoing,
		TicketDone,
		TicketClosed,
	}
	for i, status := range order {
		if status == current {
			return order[i:]
		}
	}
	return order
}

func roleLabel(role Role) string {
	switch role {
	case RoleAdmin:
		return "管理员"
	case RoleWorker:
		return "社工"
	case RoleVolunteer:
		return "志愿者"
	case RoleFamily:
		return "家属"
	default:
		return "平台用户"
	}
}

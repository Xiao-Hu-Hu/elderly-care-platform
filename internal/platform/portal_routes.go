package platform

import "strings"

func (s *Server) registerPublicRoutes() {
	s.engine.GET("/login", s.handleLoginPage)
	s.engine.POST("/login", s.handleLogin)
	s.engine.GET("/register", s.handleRegisterPage)
	s.engine.POST("/register", s.handleRegister)
	s.engine.POST("/logout", s.handleLogout)

	protected := s.engine.Group("/")
	protected.Use(s.requireAuth())
	protected.GET("/", s.handleIndex)
	protected.GET("/dashboard", s.handleIndex)
	protected.GET("/staff/elders", s.handleStaffElders)
	protected.GET("/staff/tickets", s.handleStaffTickets)
	protected.GET("/staff/alerts", s.handleStaffAlerts)
	protected.GET("/elders/:id", s.handleElderDetail)
	protected.POST("/elders/:id/update", s.handleUpdateElder)
	protected.POST("/elders/:id/delete", s.handleDeleteElder)
	protected.POST("/elders/create", s.handleCreateElder)
	protected.GET("/plans/:id", s.handlePlanDetail)
	protected.POST("/plans/:id/update", s.handleUpdatePlan)
	protected.POST("/plans/:id/cancel", s.handleCancelPlan)
	protected.POST("/plans/create", s.handleCreatePlan)
	protected.GET("/visits/:id", s.handleVisitDetail)
	protected.POST("/visits/create", s.handleCreateVisit)
	protected.GET("/tickets/:id", s.handleTicketDetail)
	protected.POST("/tickets/update", s.handleUpdateTicket)
	protected.POST("/alerts/read", s.handleReadAlert)
	if s.aiChatHandler != nil {
		s.aiChatHandler.RegisterRoutes(protected)
	}
}

func (s *Server) registerAdminRoutes() {
	s.engine.GET("/login", s.handleLoginPage)
	s.engine.POST("/login", s.handleLogin)
	s.engine.POST("/logout", s.handleLogout)

	protected := s.engine.Group("/")
	protected.Use(s.requireAuth())
	protected.GET("/", s.handleIndex)
	protected.GET("/dashboard", s.handleIndex)
	protected.GET("/families", s.handleAdminFamilies)
	protected.GET("/staff", s.handleAdminStaff)
	protected.GET("/visits", s.handleAdminVisits)
	protected.GET("/alerts", s.handleAdminAlerts)
	protected.GET("/elders/:id", s.handleElderDetail)
	protected.GET("/plans/:id", s.handlePlanDetail)
	protected.GET("/visits/:id", s.handleVisitDetail)
	protected.GET("/tickets/:id", s.handleTicketDetail)
	protected.POST("/tickets/create", s.handleCreateTicket)
	protected.POST("/tickets/review", s.handleAdminTicketReview)
	protected.POST("/alerts/create", s.handleCreateAlert)
	protected.POST("/alerts/read", s.handleReadAlert)
}

func (s *Server) publicLoginURL() string {
	return localPortalURL(s.publicAddr, "/login", ":8080")
}

func (s *Server) adminLoginURL() string {
	return localPortalURL(s.adminAddr, "/login", ":9000")
}

func localPortalURL(addr, path, fallback string) string {
	if strings.TrimSpace(addr) == "" {
		addr = fallback
	}
	if strings.HasPrefix(addr, "http://") || strings.HasPrefix(addr, "https://") {
		return strings.TrimRight(addr, "/") + path
	}
	if strings.HasPrefix(addr, ":") {
		return "http://localhost" + addr + path
	}
	return "http://" + addr + path
}

package platform

import (
	"net/http"
	"net/url"

	"github.com/gin-gonic/gin"
)

func (s *Server) handleStaffElders(c *gin.Context) {
	user := currentUserFromContext(c)
	if user.Role != RoleWorker && user.Role != RoleVolunteer {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("仅社工和志愿者可查看该页面"))
		return
	}

	snapshot := s.store.Snapshot()
	data := s.basePageData(user)
	data.Title = "服务老人明细"
	data.Flash = c.Query("flash")
	data.Elders = filterElderViewsByIDs(buildElderViews(snapshot), assignedElderIDSet(snapshot.Tickets, user.ID))
	c.HTML(http.StatusOK, "staff_elders.gohtml", data)
}

func (s *Server) handleStaffTickets(c *gin.Context) {
	user := currentUserFromContext(c)
	if user.Role != RoleWorker && user.Role != RoleVolunteer {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("仅社工和志愿者可查看该页面"))
		return
	}

	snapshot := s.store.Snapshot()
	allTickets := filterTicketViewsByAssignedUser(buildTicketViews(snapshot), user.ID)
	scope := c.DefaultQuery("scope", "all")
	tickets := allTickets
	if scope == "doing" {
		filtered := make([]TicketView, 0)
		for _, ticket := range allTickets {
			if ticket.Status == TicketSubmitted || ticket.Status == TicketReviewing || ticket.Status == TicketAssigned || ticket.Status == TicketDoing {
				filtered = append(filtered, ticket)
			}
		}
		tickets = filtered
	}

	data := s.basePageData(user)
	data.Title = "负责工单明细"
	if scope == "doing" {
		data.Title = "进行中工单明细"
	}
	data.Flash = c.Query("flash")
	data.Tickets = tickets
	c.HTML(http.StatusOK, "staff_tickets.gohtml", data)
}

func (s *Server) handleStaffAlerts(c *gin.Context) {
	user := currentUserFromContext(c)
	if user.Role != RoleWorker && user.Role != RoleVolunteer {
		c.Redirect(http.StatusSeeOther, "/?flash="+url.QueryEscape("仅社工和志愿者可查看该页面"))
		return
	}

	snapshot := s.store.Snapshot()
	tickets := filterTicketViewsByAssignedUser(buildTicketViews(snapshot), user.ID)
	alerts := filterStaffAlerts(snapshot, user, assignedElderIDSet(snapshot.Tickets, user.ID), ticketIDSet(tickets))

	data := s.basePageData(user)
	data.Title = "相关提醒历史"
	data.Flash = c.Query("flash")
	data.Alerts = alerts
	c.HTML(http.StatusOK, "staff_alerts.gohtml", data)
}

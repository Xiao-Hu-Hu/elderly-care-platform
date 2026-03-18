package platform

import (
	"context"
	"time"

	aichat "elderly-care-platform/internal/ai_chat"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

type aiChatContextProvider struct {
	store Repository
}

func newAIChatHandler(store Repository, cfg Config) *aichat.Handler {
	var sessionStore aichat.SessionStore
	if cfg.RedisAddr != "" {
		sessionStore = aichat.NewRedisSessionStore(redis.NewClient(&redis.Options{
			Addr:     cfg.RedisAddr,
			Password: cfg.RedisPassword,
			DB:       cfg.RedisDB,
		}))
	} else {
		sessionStore = aichat.NewMemorySessionStore()
	}

	service := aichat.NewService(
		sessionStore,
		aichat.NewDeepSeekClient(aichat.DeepSeekConfig{
			BaseURL: cfg.AIChatBaseURL,
			APIKey:  cfg.AIChatAPIKey,
			Model:   cfg.AIChatModel,
			Timeout: time.Duration(cfg.AIChatTimeout) * time.Second,
		}),
		aiChatContextProvider{store: store},
		time.Duration(cfg.AIChatTTLMin)*time.Minute,
	)

	return aichat.NewHandler(service, func(c *gin.Context) (aichat.AuthUser, bool) {
		user := currentUserFromContext(c)
		if user.ID == "" {
			return aichat.AuthUser{}, false
		}
		return aichat.AuthUser{
			ID:   user.ID,
			Name: user.Name,
			Role: string(user.Role),
		}, true
	})
}

func (p aiChatContextProvider) BuildFamilyContext(_ context.Context, userID string) (aichat.FamilyContext, error) {
	snapshot := p.store.Snapshot()
	users := userMap(snapshot.Users)
	boundIDs := boundElderIDSet(snapshot, userID)
	elderViews := filterElderViewsByIDs(buildElderViews(snapshot), boundIDs)
	planViews := filterPlanViewsByElderIDs(buildPlanViews(snapshot), boundIDs)
	visitViews := filterVisitViewsByElderIDs(buildVisitViews(snapshot), boundIDs)
	ticketViews := filterTicketViewsByElderIDs(buildTicketViews(snapshot), boundIDs)
	alertViews := filterFamilyAlerts(snapshot, users[userID], boundIDs, ticketIDSet(ticketViews))

	plansByElder := map[string]PlanView{}
	for _, plan := range planViews {
		plansByElder[plan.ElderID] = plan
	}

	visitsByElder := map[string][]VisitView{}
	for _, visit := range visitViews {
		if len(visitsByElder[visit.ElderID]) >= 5 {
			continue
		}
		visitsByElder[visit.ElderID] = append(visitsByElder[visit.ElderID], visit)
	}

	ticketsByElder := map[string][]TicketView{}
	for _, ticket := range ticketViews {
		if len(ticketsByElder[ticket.ElderID]) >= 5 {
			continue
		}
		ticketsByElder[ticket.ElderID] = append(ticketsByElder[ticket.ElderID], ticket)
	}

	alertsByElder := map[string][]aichat.AlertContext{}
	for _, alert := range alertViews {
		elderID := ""
		if alert.SourceType == "elder" {
			elderID = alert.SourceID
		} else if alert.SourceType == "ticket" {
			for _, ticket := range ticketViews {
				if ticket.ID == alert.SourceID {
					elderID = ticket.ElderID
					break
				}
			}
		}
		if elderID == "" || len(alertsByElder[elderID]) >= 5 {
			continue
		}
		alertsByElder[elderID] = append(alertsByElder[elderID], aichat.AlertContext{
			Title:     alert.Title,
			Content:   alert.Content,
			Level:     string(alert.Level),
			CreatedAt: alert.CreatedAt,
			Read:      alert.IsRead,
		})
	}

	result := aichat.FamilyContext{
		FamilyName: users[userID].Name,
		Elders:     make([]aichat.ElderContext, 0, len(elderViews)),
	}
	for _, elder := range elderViews {
		item := aichat.ElderContext{
			Name:             elder.Name,
			Age:              elder.Age,
			Community:        elder.Community,
			Address:          elder.Address,
			LivingSituation:  elder.LivingSituation,
			EmergencyContact: elder.EmergencyContact,
			RiskTags:         append([]string(nil), elder.RiskTags...),
			Alerts:           alertsByElder[elder.ID],
		}
		if plan, ok := plansByElder[elder.ID]; ok {
			item.Plan = &aichat.PlanContext{
				Frequency:   plan.Frequency,
				Method:      plan.Method,
				OwnerName:   plan.OwnerName,
				OwnerPhone:  plan.OwnerPhone,
				NextVisitAt: plan.NextVisitAt,
				HolidayCare: plan.HolidayCare,
			}
		}
		for _, visit := range visitsByElder[elder.ID] {
			item.Visits = append(item.Visits, aichat.VisitContext{
				VisitAt:       visit.VisitAt,
				Method:        visit.Method,
				Status:        visit.Status,
				Summary:       visit.Summary,
				NeedFollowUp:  visit.NeedFollowUp,
				ServiceNeeded: visit.ServiceNeeded,
				VisitorName:   visit.VisitorName,
			})
		}
		for _, ticket := range ticketsByElder[elder.ID] {
			item.Tickets = append(item.Tickets, aichat.TicketContext{
				Type:           ticket.Type,
				Status:         ticketStatusLabel(ticket.Status),
				AssignedToName: ticket.AssignedToName,
				DueAt:          ticket.DueAt,
				Description:    ticket.Description,
				Closed:         ticket.Status == TicketClosed || ticket.Status == TicketDone,
			})
		}
		result.Elders = append(result.Elders, item)
	}
	return result, nil
}

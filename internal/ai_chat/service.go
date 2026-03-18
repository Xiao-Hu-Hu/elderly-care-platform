package aichat

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	RoleFamily            = "family"
	defaultSessionID      = "default"
	defaultSessionHistory = 20
)

type Message struct {
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

type SendInput struct {
	UserID    string
	SessionID string
	Message   string
}

type SendResult struct {
	SessionID string    `json:"session_id"`
	Response  string    `json:"response"`
	Messages  []Message `json:"messages"`
}

type FamilyContext struct {
	FamilyName string
	Elders     []ElderContext
}

type ElderContext struct {
	Name             string
	Age              int
	Community        string
	Address          string
	LivingSituation  string
	EmergencyContact string
	RiskTags         []string
	Plan             *PlanContext
	Visits           []VisitContext
	Tickets          []TicketContext
	Alerts           []AlertContext
}

type PlanContext struct {
	Frequency   string
	Method      string
	OwnerName   string
	OwnerPhone  string
	NextVisitAt time.Time
	HolidayCare bool
}

type VisitContext struct {
	VisitAt       time.Time
	Method        string
	Status        string
	Summary       string
	NeedFollowUp  bool
	ServiceNeeded string
	VisitorName   string
}

type TicketContext struct {
	Type           string
	Status         string
	AssignedToName string
	DueAt          time.Time
	Description    string
	Closed         bool
}

type AlertContext struct {
	Title     string
	Content   string
	Level     string
	CreatedAt time.Time
	Read      bool
}

type ContextProvider interface {
	BuildFamilyContext(ctx context.Context, userID string) (FamilyContext, error)
}

type SessionStore interface {
	GetHistory(ctx context.Context, userID, sessionID string) ([]Message, error)
	SaveHistory(ctx context.Context, userID, sessionID string, messages []Message, ttl time.Duration) error
	ClearSession(ctx context.Context, userID, sessionID string) error
}

type ChatClient interface {
	GenerateReply(ctx context.Context, systemPrompt string, history []Message, userMessage string) (string, error)
	StreamReply(ctx context.Context, systemPrompt string, history []Message, userMessage string, onDelta func(string) error) (string, error)
}

type Service struct {
	store        SessionStore
	client       ChatClient
	contexts     ContextProvider
	sessionTTL   time.Duration
	historyLimit int
}

func NewService(store SessionStore, client ChatClient, contexts ContextProvider, sessionTTL time.Duration) *Service {
	if sessionTTL <= 0 {
		sessionTTL = 24 * time.Hour
	}
	return &Service{
		store:        store,
		client:       client,
		contexts:     contexts,
		sessionTTL:   sessionTTL,
		historyLimit: defaultSessionHistory,
	}
}

func (s *Service) Send(ctx context.Context, input SendInput) (SendResult, error) {
	ctxData, err := s.prepareSendContext(ctx, input)
	if err != nil {
		return SendResult{}, err
	}

	reply, err := s.client.GenerateReply(ctx, ctxData.systemPrompt, ctxData.history, ctxData.userMessage)
	if err != nil {
		return SendResult{}, err
	}

	return s.finalizeSend(ctx, ctxData, reply)
}

func (s *Service) SendStream(ctx context.Context, input SendInput, onDelta func(string) error) (SendResult, error) {
	ctxData, err := s.prepareSendContext(ctx, input)
	if err != nil {
		return SendResult{}, err
	}

	reply, err := s.client.StreamReply(ctx, ctxData.systemPrompt, ctxData.history, ctxData.userMessage, onDelta)
	if err != nil {
		return SendResult{}, err
	}

	return s.finalizeSend(ctx, ctxData, reply)
}

func (s *Service) History(ctx context.Context, userID, sessionID string) ([]Message, string, error) {
	sessionID = normalizeSessionID(sessionID)
	history, err := s.store.GetHistory(ctx, userID, sessionID)
	if err != nil {
		return nil, sessionID, err
	}
	return history, sessionID, nil
}

func (s *Service) Clear(ctx context.Context, userID, sessionID string) error {
	return s.store.ClearSession(ctx, userID, normalizeSessionID(sessionID))
}

type preparedSendContext struct {
	sessionID    string
	history      []Message
	systemPrompt string
	userID       string
	userMessage  string
}

func (s *Service) prepareSendContext(ctx context.Context, input SendInput) (preparedSendContext, error) {
	if strings.TrimSpace(input.UserID) == "" {
		return preparedSendContext{}, errors.New("缺少用户信息")
	}
	if strings.TrimSpace(input.Message) == "" {
		return preparedSendContext{}, errors.New("消息不能为空")
	}

	sessionID := normalizeSessionID(input.SessionID)
	history, err := s.store.GetHistory(ctx, input.UserID, sessionID)
	if err != nil {
		return preparedSendContext{}, fmt.Errorf("读取会话历史失败: %w", err)
	}

	familyContext, err := s.contexts.BuildFamilyContext(ctx, input.UserID)
	if err != nil {
		return preparedSendContext{}, fmt.Errorf("加载平台上下文失败: %w", err)
	}

	return preparedSendContext{
		sessionID:    sessionID,
		history:      history,
		systemPrompt: BuildSystemPrompt(familyContext),
		userID:       input.UserID,
		userMessage:  strings.TrimSpace(input.Message),
	}, nil
}

func (s *Service) finalizeSend(ctx context.Context, prepared preparedSendContext, reply string) (SendResult, error) {
	now := time.Now()
	history := append(prepared.history,
		Message{Role: "user", Content: prepared.userMessage, CreatedAt: now},
		Message{Role: "assistant", Content: strings.TrimSpace(reply), CreatedAt: now},
	)
	history = trimHistory(history, s.historyLimit)
	if err := s.store.SaveHistory(ctx, prepared.userID, prepared.sessionID, history, s.sessionTTL); err != nil {
		return SendResult{}, fmt.Errorf("保存会话历史失败: %w", err)
	}

	return SendResult{
		SessionID: prepared.sessionID,
		Response:  strings.TrimSpace(reply),
		Messages:  history,
	}, nil
}

func normalizeSessionID(sessionID string) string {
	if strings.TrimSpace(sessionID) == "" {
		return defaultSessionID
	}
	return strings.TrimSpace(sessionID)
}

func trimHistory(history []Message, limit int) []Message {
	if limit <= 0 || len(history) <= limit {
		return history
	}
	return append([]Message(nil), history[len(history)-limit:]...)
}

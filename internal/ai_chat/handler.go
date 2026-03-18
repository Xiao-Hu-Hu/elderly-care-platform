package aichat

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

type AuthUser struct {
	ID   string
	Name string
	Role string
}

type UserResolver func(c *gin.Context) (AuthUser, bool)

type Handler struct {
	service      *Service
	resolveUser  UserResolver
	defaultError string
}

func NewHandler(service *Service, resolveUser UserResolver) *Handler {
	return &Handler{
		service:      service,
		resolveUser:  resolveUser,
		defaultError: "AI 聊天助手服务暂不可用",
	}
}

func (h *Handler) RegisterRoutes(group *gin.RouterGroup) {
	group.POST("/api/v1/ai-chat/send", h.handleSend)
	group.GET("/api/v1/ai-chat/history", h.handleHistory)
	group.POST("/api/v1/ai-chat/clear", h.handleClear)
}

func (h *Handler) handleSend(c *gin.Context) {
	user, ok := h.resolveFamilyUser(c)
	if !ok {
		return
	}

	var req struct {
		UserID    string `json:"user_id"`
		Message   string `json:"message"`
		SessionID string `json:"session_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeJSON(c, http.StatusBadRequest, 1, "请求参数错误", nil)
		return
	}
	if req.UserID != "" && req.UserID != user.ID {
		writeJSON(c, http.StatusForbidden, 1, "无权使用其他用户的会话", nil)
		return
	}

	c.Writer.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	result, err := h.service.SendStream(c.Request.Context(), SendInput{
		UserID:    user.ID,
		SessionID: req.SessionID,
		Message:   req.Message,
	}, func(delta string) error {
		return writeSSE(c, streamEvent{
			Type:  "delta",
			Delta: delta,
		})
	})
	if err != nil {
		_ = writeSSE(c, streamEvent{
			Type:    "error",
			Message: err.Error(),
		})
		return
	}

	_ = writeSSE(c, streamEvent{
		Type:      "done",
		SessionID: result.SessionID,
		Response:  result.Response,
		Messages:  result.Messages,
	})
}

func (h *Handler) handleHistory(c *gin.Context) {
	user, ok := h.resolveFamilyUser(c)
	if !ok {
		return
	}

	history, sessionID, err := h.service.History(c.Request.Context(), user.ID, c.Query("session_id"))
	if err != nil {
		writeJSON(c, http.StatusInternalServerError, 1, h.defaultError, nil)
		return
	}
	writeJSON(c, http.StatusOK, 0, "success", gin.H{
		"session_id": sessionID,
		"messages":   history,
	})
}

func (h *Handler) handleClear(c *gin.Context) {
	user, ok := h.resolveFamilyUser(c)
	if !ok {
		return
	}

	var req struct {
		SessionID string `json:"session_id"`
	}
	_ = c.ShouldBindJSON(&req)
	if err := h.service.Clear(c.Request.Context(), user.ID, req.SessionID); err != nil {
		writeJSON(c, http.StatusInternalServerError, 1, h.defaultError, nil)
		return
	}
	writeJSON(c, http.StatusOK, 0, "success", gin.H{
		"session_id": normalizeSessionID(req.SessionID),
	})
}

func (h *Handler) resolveFamilyUser(c *gin.Context) (AuthUser, bool) {
	user, ok := h.resolveUser(c)
	if !ok || strings.TrimSpace(user.ID) == "" {
		writeJSON(c, http.StatusUnauthorized, 1, "请先登录", nil)
		return AuthUser{}, false
	}
	if user.Role != RoleFamily {
		writeJSON(c, http.StatusForbidden, 1, "仅家属端可使用 AI 聊天助手", nil)
		return AuthUser{}, false
	}
	return user, true
}

type streamEvent struct {
	Type      string    `json:"type"`
	Delta     string    `json:"delta,omitempty"`
	Message   string    `json:"message,omitempty"`
	SessionID string    `json:"session_id,omitempty"`
	Response  string    `json:"response,omitempty"`
	Messages  []Message `json:"messages,omitempty"`
}

func writeSSE(c *gin.Context, payload streamEvent) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := c.Writer.Write([]byte("data: ")); err != nil {
		return err
	}
	if _, err := c.Writer.Write(data); err != nil {
		return err
	}
	if _, err := c.Writer.Write([]byte("\n\n")); err != nil {
		return err
	}
	c.Writer.Flush()
	return nil
}

func writeJSON(c *gin.Context, status, code int, message string, data any) {
	c.JSON(status, gin.H{
		"code":    code,
		"message": message,
		"data":    data,
	})
}

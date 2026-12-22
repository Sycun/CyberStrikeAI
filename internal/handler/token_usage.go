package handler

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/security"
	"cyberstrike-ai/internal/usage/query"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// GetTokenUsageStats returns model token usage aggregates for dashboard views.
func (h *ConversationHandler) GetTokenUsageStats(c *gin.Context) {
	h.readUsage(c, c.Query("conversation_id"))
}

// GetConversationTokenUsageStats always uses the authorized path parameter.
func (h *ConversationHandler) GetConversationTokenUsageStats(c *gin.Context) {
	h.readUsage(c, c.Param("id"))
}

func (h *ConversationHandler) readUsage(c *gin.Context, conversationID string) {
	session, ok := security.CurrentSession(c)
	if !ok || (session.Scope != database.RBACScopeAll && strings.TrimSpace(session.UserID) == "") {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该资源"})
		return
	}
	days, _ := strconv.Atoi(strings.TrimSpace(c.Query("days")))
	limit, _ := strconv.Atoi(strings.TrimSpace(c.Query("limit")))
	window := query.NewWindow(time.Now(), days, limit, c.Query("since"), c.Query("until"))
	stats, err := h.db.GetModelTokenUsageStats(database.ModelTokenUsageFilter{
		ConversationID: strings.TrimSpace(conversationID), ProjectID: strings.TrimSpace(c.Query("project_id")),
		Access: database.RBACListAccess{UserID: session.UserID, Scope: session.Scope},
		Since:  window.Since, Until: window.Until, TodayStart: window.TodayStart,
		Days: window.Days, Limit: window.Limit,
	})
	if err != nil {
		h.logger.Error("获取Token用量统计失败", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, stats)
}

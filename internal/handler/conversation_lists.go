package handler

import (
	"errors"
	"net/http"
	"strconv"

	"cyberstrike-ai/internal/conversation"
	"cyberstrike-ai/internal/conversation/list"
	"cyberstrike-ai/internal/security"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// RegisterConversationListRoutes keeps both list views on the protected API group.
func RegisterConversationListRoutes(protected gin.IRoutes, chat *ConversationHandler, project *ProjectHandler) {
	protected.GET("/conversations", chat.ListConversations)
	protected.GET("/projects/:id/conversations", project.ListProjectConversations)
}

func listPagination(c *gin.Context, defaultLimit int) (limit, offset int) {
	limit = defaultLimit
	if value, ok := c.GetQuery("limit"); ok {
		limit, _ = strconv.Atoi(value)
	}
	offset, _ = strconv.Atoi(c.Query("offset"))
	return
}

// ListConversations serves the chat sidebar, including optional project groups.
func (h *ConversationHandler) ListConversations(c *gin.Context) {
	session, _ := security.CurrentSession(c)
	limit, offset := listPagination(c, list.DefaultChatLimit)
	result, err := list.Chat(h.history, list.ChatQuery{
		Filter: conversation.ChatFilter{
			UserID:    session.UserID,
			Scope:     session.Scope,
			Search:    c.Query("search"),
			ProjectID: c.Query("project_id"),
			Archived:  c.Query("archived"),
		},
		Limit:          limit,
		Offset:         offset,
		SortBy:         c.Query("sort_by"),
		GroupByProject: c.Query("group_by_project") == "1",
	})
	if err != nil {
		if !errors.Is(err, conversation.ErrArchiveFilter) {
			h.logger.Error("获取对话列表失败", zap.Error(err))
		}
		writeConversationListError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// ListProjectConversations serves the project panel with active and archived totals.
func (h *ProjectHandler) ListProjectConversations(c *gin.Context) {
	limit, offset := listPagination(c, list.DefaultProjectLimit)
	result, err := list.Project(h.history, list.ProjectQuery{
		ProjectID: c.Param("id"),
		Archived:  c.Query("archived"),
		Limit:     limit,
		Offset:    offset,
	})
	if err != nil {
		writeConversationListError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func writeConversationListError(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, conversation.ErrArchiveFilter):
		status = http.StatusBadRequest
	case errors.Is(err, list.ErrProjectNotFound):
		status = http.StatusNotFound
	}
	c.JSON(status, gin.H{"error": err.Error()})
}

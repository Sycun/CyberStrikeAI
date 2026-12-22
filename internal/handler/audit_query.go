package handler

import (
	"errors"
	"net/http"
	"strconv"

	"cyberstrike-ai/internal/audit/query"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/security"

	"github.com/gin-gonic/gin"
)

func auditFilterFromQuery(c *gin.Context) query.Filter {
	filter := query.Filter{
		Actor:         c.Query("actor"),
		Level:         c.Query("level"),
		Category:      c.Query("category"),
		Action:        c.Query("action"),
		Result:        c.Query("result"),
		Query:         c.Query("q"),
		ResourceType:  c.Query("resource_type"),
		ResourceID:    c.Query("resource_id"),
		RelatedUserID: c.Query("related_user_id"),
	}
	if since := c.Query("since"); since != "" {
		if t, err := database.ParseRFC3339Time(since); err == nil {
			filter.Since = &t
		}
	}
	if until := c.Query("until"); until != "" {
		if t, err := database.ParseRFC3339Time(until); err == nil {
			filter.Until = &t
		}
	}
	return filter
}

func auditPaginationFromQuery(c *gin.Context) (page, pageSize int) {
	page, _ = strconv.Atoi(c.Query("page"))
	pageSize, _ = strconv.Atoi(c.Query("page_size"))
	return page, pageSize
}

func auditAccess(c *gin.Context) query.Access {
	session, ok := security.CurrentSession(c)
	if !ok {
		return query.Access{}
	}
	return query.Access{All: session.Scope == database.RBACScopeAll, Username: session.Username}
}

func auditQueryError(c *gin.Context, err error) {
	code := http.StatusInternalServerError
	switch {
	case errors.Is(err, query.ErrForbidden):
		code = http.StatusForbidden
	case errors.Is(err, query.ErrNotFound):
		code = http.StatusNotFound
	}
	c.JSON(code, gin.H{"error": err.Error()})
}

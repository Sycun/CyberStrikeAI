package handler

import (
	"net/http"
	"time"

	"cyberstrike-ai/internal/audit"
	"cyberstrike-ai/internal/audit/query"
	"cyberstrike-ai/internal/database"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// AuditHandler serves platform audit log APIs.
type AuditHandler struct {
	history audit.History
	audit   *audit.Service
	logger  *zap.Logger
}

// NewAuditHandler creates an audit log handler.
func NewAuditHandler(db *database.DB, auditSvc *audit.Service, logger *zap.Logger) *AuditHandler {
	return &AuditHandler{history: audit.History{DB: db}, audit: auditSvc, logger: logger}
}

// Meta GET /api/audit/meta
func (h *AuditHandler) Meta(c *gin.Context) {
	enabled := false
	retentionDays := 0
	if h.audit != nil {
		enabled = h.audit.Enabled()
		retentionDays = h.audit.RetentionDays()
	}
	c.JSON(http.StatusOK, gin.H{
		"enabled":           enabled,
		"retention_days":    retentionDays,
		"default_page_size": query.DefaultPageSize,
		"max_page_size":     query.MaxPageSize,
		"max_export":        query.MaxExport,
	})
}

// Summary GET /api/audit/summary
func (h *AuditHandler) Summary(c *gin.Context) {
	if h.history.DB == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database unavailable"})
		return
	}
	stats, err := query.Summary(h.history, auditAccess(c), auditFilterFromQuery(c), time.Now())
	if err != nil {
		auditQueryError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"total":     stats.Total,
		"failures":  stats.Failures,
		"recent_7d": stats.Recent7d,
		"has_filters": c.Query("category") != "" || c.Query("action") != "" || c.Query("result") != "" ||
			c.Query("q") != "" || c.Query("since") != "" || c.Query("until") != "",
	})
}

// ListLogs GET /api/audit/logs
func (h *AuditHandler) ListLogs(c *gin.Context) {
	if h.history.DB == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database unavailable"})
		return
	}
	page, size := auditPaginationFromQuery(c)
	result, err := query.List(h.history, auditAccess(c), auditFilterFromQuery(c), page, size)
	if err != nil {
		auditQueryError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// GetLog GET /api/audit/logs/:id
func (h *AuditHandler) GetLog(c *gin.Context) {
	if h.history.DB == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database unavailable"})
		return
	}
	row, err := query.Detail(h.history, auditAccess(c), c.Param("id"))
	if err != nil {
		auditQueryError(c, err)
		return
	}
	audit.ApplyResourceAvailability(h.history.DB, row)
	c.JSON(http.StatusOK, gin.H{"log": row})
}

// ExportLogs GET /api/audit/logs/export — JSON or CSV (?format=csv), max 5000 rows.
func (h *AuditHandler) ExportLogs(c *gin.Context) {
	if h.history.DB == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database unavailable"})
		return
	}
	logs, err := query.Export(h.history, auditAccess(c), auditFilterFromQuery(c))
	if err != nil {
		auditQueryError(c, err)
		return
	}
	if c.Query("format") == "csv" {
		if err := writeAuditLogsCSV(c, logs); err != nil && h.logger != nil {
			h.logger.Warn("writing audit CSV", zap.Error(err))
		}
		return
	}
	c.Header("Content-Disposition", `attachment; filename="audit-logs.json"`)
	c.JSON(http.StatusOK, gin.H{
		"exported_at": time.Now().UTC().Format(time.RFC3339),
		"logs":        logs,
	})
}

// RegisterAuditRoutes mounts the existing read-only endpoints on the protected group.
func RegisterAuditRoutes(protected gin.IRoutes, h *AuditHandler) {
	protected.GET("/audit/meta", h.Meta)
	protected.GET("/audit/summary", h.Summary)
	protected.GET("/audit/logs", h.ListLogs)
	protected.GET("/audit/logs/export", h.ExportLogs)
	protected.GET("/audit/logs/:id", h.GetLog)
}

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/security"
	"github.com/gin-gonic/gin"
)

// SetDB attaches the application database for persisting external MCP trust baselines.
func (h *ExternalMCPHandler) SetDB(db *database.DB) {
	h.db = db
}

// GetExternalMCPTrust GET /api/external-mcp/:name/trust
func (h *ExternalMCPHandler) GetExternalMCPTrust(c *gin.Context) {
	name := strings.TrimSpace(c.Param("name"))
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing external MCP name"})
		return
	}
	configs := h.manager.GetConfigs()
	if _, exists := configs[name]; !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "external MCP configuration not found"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	tools, err := h.manager.GetServerTools(ctx, name)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "failed to get external MCP tool list: " + err.Error()})
		return
	}

	var approvedSHA, approvedBy, approvedAt string
	var approvedItems []mcp.ToolFingerprint
	if h.db != nil {
		if snap, err := h.db.GetExternalMCPTrustSnapshot(name); err == nil && snap != nil {
			approvedSHA = snap.CatalogSHA256
			approvedBy = snap.ApprovedBy
			approvedAt = snap.ApprovedAt.UTC().Format(time.RFC3339)
			_ = json.Unmarshal([]byte(snap.ToolsJSON), &approvedItems)
		}
	}
	diff := mcp.DiffToolCatalog(name, approvedSHA, approvedItems, tools)
	diff.ApprovedBy = approvedBy
	diff.ApprovedAt = approvedAt
	c.JSON(http.StatusOK, diff)
}

// ApproveExternalMCPTrust POST /api/external-mcp/:name/trust/approve
func (h *ExternalMCPHandler) ApproveExternalMCPTrust(c *gin.Context) {
	name := strings.TrimSpace(c.Param("name"))
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing external MCP name"})
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database is not initialized"})
		return
	}
	configs := h.manager.GetConfigs()
	if _, exists := configs[name]; !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "external MCP configuration not found"})
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	_ = c.ShouldBindJSON(&req)

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	tools, err := h.manager.GetServerTools(ctx, name)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "failed to get external MCP tool list: " + err.Error()})
		return
	}
	catalogSHA, items := mcp.CatalogFingerprint(tools)
	toolsJSON, _ := json.Marshal(items)
	approver := "operator"
	if s, ok := security.CurrentSession(c); ok && strings.TrimSpace(s.Username) != "" {
		approver = s.Username
	}
	now := time.Now().UTC()
	if err := h.db.SaveExternalMCPTrustSnapshot(database.ExternalMCPTrustSnapshot{
		ServerName:    name,
		CatalogSHA256: catalogSHA,
		ToolsJSON:     string(toolsJSON),
		ApprovedBy:    approver,
		ApprovedAt:    now,
		Note:          req.Note,
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save external MCP trust baseline: " + err.Error()})
		return
	}
	if h.audit != nil {
		h.audit.RecordOK(c, "mcp", "approve_external_mcp_trust", "approve external MCP tool descriptions and schema baseline", "external_mcp", name,
			gin.H{"catalog_sha256": catalogSHA, "tool_count": len(items), "note": req.Note})
	}
	diff := mcp.DiffToolCatalog(name, catalogSHA, items, tools)
	diff.ApprovedBy = approver
	diff.ApprovedAt = now.Format(time.RFC3339)
	c.JSON(http.StatusOK, diff)
}

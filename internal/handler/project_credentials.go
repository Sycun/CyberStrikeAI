package handler

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"cyberstrike-ai/internal/database"
	"github.com/gin-gonic/gin"
)

// ListCredentials GET /api/projects/:id/credentials
func (h *ProjectHandler) ListCredentials(c *gin.Context) {
	projectID := strings.TrimSpace(c.Param("id"))
	if _, err := h.db.GetProject(projectID); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "project not found"})
		return
	}
	items, err := h.db.ListProjectCredentials(projectID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read project credentials: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"credentials": items})
}

// CreateCredential POST /api/projects/:id/credentials
func (h *ProjectHandler) CreateCredential(c *gin.Context) {
	projectID := strings.TrimSpace(c.Param("id"))
	if _, err := h.db.GetProject(projectID); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "project not found"})
		return
	}
	var in database.ProjectCredentialInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid credential parameters"})
		return
	}
	item, err := h.db.CreateProjectCredential(projectID, in)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if h.audit != nil {
		h.audit.RecordOK(c, "project", "create_project_credential", "create encrypted project credential", "project", projectID,
			gin.H{"credential_id": item.ID, "label": item.Label, "auth_kind": item.AuthKind, "target_scope": item.TargetScope})
	}
	c.JSON(http.StatusCreated, gin.H{"credential": item})
}

// UpdateCredential PUT /api/projects/:id/credentials/:credId
func (h *ProjectHandler) UpdateCredential(c *gin.Context) {
	projectID := strings.TrimSpace(c.Param("id"))
	credID := strings.TrimSpace(c.Param("credId"))
	var in database.ProjectCredentialInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid credential parameters"})
		return
	}
	item, err := h.db.UpdateProjectCredential(projectID, credID, in)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "credential not found"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if h.audit != nil {
		h.audit.RecordOK(c, "project", "update_project_credential", "update encrypted project credential", "project", projectID,
			gin.H{"credential_id": item.ID, "label": item.Label, "revision": item.Revision})
	}
	c.JSON(http.StatusOK, gin.H{"credential": item})
}

// RevokeCredential POST /api/projects/:id/credentials/:credId/revoke
func (h *ProjectHandler) RevokeCredential(c *gin.Context) {
	projectID := strings.TrimSpace(c.Param("id"))
	credID := strings.TrimSpace(c.Param("credId"))
	var req struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&req)
	item, err := h.db.RevokeProjectCredential(projectID, credID, req.Reason)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "credential not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if h.audit != nil {
		h.audit.RecordOK(c, "project", "revoke_project_credential", "revoke encrypted project credential", "project", projectID,
			gin.H{"credential_id": item.ID, "reason": item.RevokedReason})
	}
	c.JSON(http.StatusOK, gin.H{"credential": item})
}

// DeleteCredential DELETE /api/projects/:id/credentials/:credId
func (h *ProjectHandler) DeleteCredential(c *gin.Context) {
	projectID := strings.TrimSpace(c.Param("id"))
	credID := strings.TrimSpace(c.Param("credId"))
	if err := h.db.DeleteProjectCredential(projectID, credID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "credential not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if h.audit != nil {
		h.audit.RecordOK(c, "project", "delete_project_credential", "delete encrypted project credential", "project", projectID,
			gin.H{"credential_id": credID})
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

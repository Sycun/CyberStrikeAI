package handler

import (
	"net/http"

	"cyberstrike-ai/internal/deepassessment"
	"github.com/gin-gonic/gin"
)

func (h *AgentHandler) taskExclusionGuard(t *deepassessment.Task) *deepassessment.ExclusionGuard {
	if h == nil || t == nil {
		return nil
	}
	var denyConstraints []deepassessment.AssessmentConstraint
	if h.deepAssessments != nil && h.deepAssessments.Store != nil {
		if cov, err := h.deepAssessments.Store.Coverage(t.ID); err == nil {
			denyConstraints = cov.Constraints
		}
	}
	projectExclude := ""
	if h.db != nil && t.ProjectID != "" {
		if proj, err := h.db.GetProject(t.ProjectID); err == nil && proj != nil {
			_, projectExclude = projectScopeHosts(proj.ScopeJSON)
		}
	}
	return deepassessment.BuildExclusionGuard(t, denyConstraints, projectExclude)
}

func (h *AgentHandler) DeepAssessmentCredentials(c *gin.Context) {
	id := c.Param("id")
	if _, err := h.deepAssessments.Store.Get(id); err != nil {
		deepAssessmentError(c, err)
		return
	}
	switch c.Request.Method {
	case http.MethodGet:
		items, err := h.deepAssessments.Store.ListCredentials(id)
		if err != nil {
			deepAssessmentError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"credentials": items})
	case http.MethodPost, http.MethodPut:
		var req struct {
			Revision int64 `json:"revision"`
			deepassessment.CredentialInput
		}
		if !deepAssessmentBody(c, &req) {
			return
		}
		credID := c.Param("credId")
		item, err := h.deepAssessments.Store.SaveCredential(id, credID, req.Revision, req.CredentialInput)
		if err != nil {
			deepAssessmentError(c, err)
			return
		}
		if h.audit != nil {
			action := "create_assessment_credential"
			if credID != "" {
				action = "update_assessment_credential"
			}
			h.audit.RecordOK(c, "task", action, "Save deep assessment test credential (encrypted and redacted)", "deep_assessment", id,
				gin.H{"credential_id": item.ID, "label": item.Label, "role_tag": item.RoleTag, "auth_kind": item.AuthKind})
		}
		status := http.StatusOK
		if credID == "" {
			status = http.StatusCreated
		}
		c.JSON(status, gin.H{"credential": item})
	case http.MethodDelete:
		if !deepAssessmentBody(c, nil) {
			return
		}
		credID := c.Param("credId")
		if err := h.deepAssessments.Store.DeleteCredential(id, credID); err != nil {
			deepAssessmentError(c, err)
			return
		}
		if h.audit != nil {
			h.audit.RecordOK(c, "task", "delete_assessment_credential", "Delete deep assessment test credential", "deep_assessment", id,
				gin.H{"credential_id": credID})
		}
		c.JSON(http.StatusOK, gin.H{"deleted": true})
	}
}

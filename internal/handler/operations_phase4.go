package handler

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"cyberstrike-ai/internal/adgraph"
	"cyberstrike-ai/internal/androidintel"
	"cyberstrike-ai/internal/binaryintel"
	"cyberstrike-ai/internal/cloudgraph"
	"cyberstrike-ai/internal/codegraph"
	"cyberstrike-ai/internal/purpleteam"
	"cyberstrike-ai/internal/security"

	"github.com/gin-gonic/gin"
)

func (h *OperationsHandler) allowedOfflineRoots() []string {
	ws := "tmp/workspace"
	if h != nil && h.Config != nil {
		h.Config.mu.RLock()
		if h.Config.config != nil && strings.TrimSpace(h.Config.config.Agent.WorkspaceRootDir) != "" {
			ws = strings.TrimSpace(h.Config.config.Agent.WorkspaceRootDir)
		}
		h.Config.mu.RUnlock()
	}
	absWS, err := filepath.Abs(ws)
	if err != nil {
		cwd, _ := os.Getwd()
		absWS = filepath.Join(cwd, "tmp", "workspace")
	}
	absUploads, _ := filepath.Abs("chat_uploads")
	return []string{absWS, absUploads}
}

func (h *OperationsHandler) initPhase4Engines() {
	if h == nil || h.DB == nil {
		return
	}
	rootsFn := h.allowedOfflineRoots
	h.CodeGraph = codegraph.NewService(rootsFn)
	h.ADGraph = adgraph.NewService(rootsFn)
	h.CloudGraph = cloudgraph.NewService(rootsFn)
	h.BinaryIntel = binaryintel.NewService(rootsFn)
	h.AndroidIntel = androidintel.NewService(rootsFn)
	h.PurpleTeam = purpleteam.NewService(h.DB, h.Store, func() (cfg purpleteamConfigAlias) {
		return h.Store.Config().PurpleTeam
	})
}

type purpleteamConfigAlias = configPurpleTeamAlias

func (h *OperationsHandler) registerPhase4Tools() {
	if h == nil || h.Config == nil || h.Config.mcpServer == nil {
		return
	}
	srv := h.Config.mcpServer
	if h.CodeGraph != nil {
		h.CodeGraph.RegisterMCPTools(srv)
	}
	if h.ADGraph != nil {
		h.ADGraph.RegisterMCPTools(srv)
	}
	if h.CloudGraph != nil {
		h.CloudGraph.RegisterMCPTools(srv)
	}
	if h.BinaryIntel != nil {
		h.BinaryIntel.RegisterMCPTools(srv)
	}
	if h.AndroidIntel != nil {
		h.AndroidIntel.RegisterMCPTools(srv)
	}
	if h.PurpleTeam != nil {
		h.PurpleTeam.RegisterMCPTools(srv)
	}
}

func (h *OperationsHandler) registerPhase4Routes(r *gin.RouterGroup) {
	if h == nil || r == nil {
		return
	}
	r.POST("/purple-team/alerts", h.IngestPurpleTeamAlert)
	r.GET("/purple-team/alerts", h.GetPurpleTeamCorrelation)
	r.GET("/purple-team/correlation", h.GetPurpleTeamCorrelation)
	r.POST("/purple-team/cve-validate", h.RunPurpleTeamCVEValidation)
}

func (h *OperationsHandler) IngestPurpleTeamAlert(c *gin.Context) {
	s, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
		return
	}
	var in purpleteam.AlertInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "告警格式无效: " + err.Error()})
		return
	}
	if in.ProjectID != "" && (!security.SessionHasPermission(c, "project:read") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("project:read"), "project", in.ProjectID)) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权写入该项目紫队遥测"})
		return
	}
	alert, err := h.PurpleTeam.IngestAlert(c.Request.Context(), in)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	h.record(c, "purple_alert_ingest", "接入紫队防御告警并完成证据对账", gin.H{
		"alert_id":            alert.ID,
		"source":              alert.Source,
		"matched_evidence_id": alert.MatchedEvidenceID,
		"dwell_time_ms":       alert.DwellTimeMS,
	})
	c.JSON(http.StatusCreated, alert)
}

func (h *OperationsHandler) GetPurpleTeamCorrelation(c *gin.Context) {
	s, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
		return
	}
	projID := strings.TrimSpace(c.Query("project_id"))
	if projID != "" && (!security.SessionHasPermission(c, "project:read") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("project:read"), "project", projID)) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权查看该项目紫队对账结果"})
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	rep, err := h.PurpleTeam.Correlate(c.Request.Context(), projID, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, rep)
}

func (h *OperationsHandler) RunPurpleTeamCVEValidation(c *gin.Context) {
	s, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
		return
	}
	var in purpleteam.CVEValidationInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数无效: " + err.Error()})
		return
	}
	if in.ProjectID != "" && (!security.SessionHasPermission(c, "project:read") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("project:read"), "project", in.ProjectID)) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该项目"})
		return
	}
	res, err := h.PurpleTeam.ValidateCVEControl(c.Request.Context(), s.UserID, in)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	h.record(c, "purple_cve_validate", "执行非破坏性紫队安全控制验证", gin.H{
		"run_id":   res.ID,
		"cve_id":   res.CVEID,
		"outcome":  res.ControlOutcome,
		"evidence": res.EvidenceID,
	})
	c.JSON(http.StatusOK, res)
}

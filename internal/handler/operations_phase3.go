package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"cyberstrike-ai/internal/authctx"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/mcp/builtin"
	"cyberstrike-ai/internal/oob"
	"cyberstrike-ai/internal/security"
	"cyberstrike-ai/internal/sessionvault"
	"cyberstrike-ai/internal/telemetry"
	"cyberstrike-ai/internal/trafficintel"
	"cyberstrike-ai/internal/wireverify"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func (h *OperationsHandler) initPhase3Engines() {
	if h == nil || h.DB == nil || h.Store == nil {
		return
	}
	vault := sessionvault.Default()
	h.Vault = vault

	ti := trafficintel.New(
		h.DB.DB,
		func() bool {
			v := h.Store.Config().TrafficIntelEnabled
			return v == nil || *v
		},
		func() int { return h.Store.Config().LoginGuardMaxFailures },
	)
	trafficintel.SetDefault(ti)
	h.TrafficIntel = ti
	h.Store.OnRecord(ti.ObserveExchange)

	wv := wireverify.NewEngine(h.DB, h.Store, vault, h.Governor)
	h.WireVerify = wv

	var log *zap.Logger
	if h.Config != nil {
		log = h.Config.logger
	}
	oobSvc := oob.NewService(h.DB.DB, h.Store.Config().OOB, log)
	oob.SetDefault(oobSvc)
	h.OOB = oobSvc
	if h.Store.Config().OOB.Enabled {
		if err := oobSvc.Start(); err != nil && log != nil {
			log.Warn("OOB 回调引擎启动失败", zap.Error(err))
		}
	}

	exp := telemetry.NewExporter(h.Store.Config().OTelEndpoint, h.Store.Config().OTelServiceName)
	telemetry.SetDefault(exp)
	h.Telemetry = exp
}

func (h *OperationsHandler) reconfigurePhase3Engines(next config.OperationsConfig) {
	if h == nil {
		return
	}
	if h.OOB != nil {
		if err := h.OOB.ConfigureAndRestart(next.OOB); err != nil && h.Config != nil && h.Config.logger != nil {
			h.Config.logger.Warn("热更新 OOB 回调引擎失败", zap.Error(err))
		}
	}
	if h.Telemetry != nil {
		h.Telemetry.Configure(next.OTelEndpoint, next.OTelServiceName)
	}
}

// SetOOBAssessmentHooks binds deep-assessment conversation attribution and async OOB hit wakeup.
func (h *OperationsHandler) SetOOBAssessmentHooks(
	resolver func(convID string) (string, string),
	onHit oob.HitWakeHook,
) {
	if h == nil {
		return
	}
	h.oobAssessResolver = resolver
	if h.OOB != nil && onHit != nil {
		h.OOB.OnHit(onHit)
	}
	if h.Config != nil && h.Config.mcpServer != nil && h.OOB != nil {
		h.OOB.RegisterMCPTools(h.Config.mcpServer, h.oobAssessResolver)
	}
}

func (h *OperationsHandler) registerPhase3Tools() {
	if h == nil || h.Config == nil || h.Config.mcpServer == nil {
		return
	}
	srv := h.Config.mcpServer
	if h.Vault != nil {
		srv.RegisterTool(mcp.Tool{
			Name:             builtin.ToolBrowserSessions,
			ShortDescription: "列出当前操作员已同步到内存保险箱的浏览器实时登录会话标签（不暴露 Cookie/Token 原文）",
			Description:      "只读查看浏览器双窗口伴侣扩展或手动同步到内存 SessionVault 的会话标签、窗口类型（普通/无痕）、授权站点范围与过期时间，供 auth_matrix 或确定性校验盲复用。",
			Annotations:      map[string]bool{"readOnlyHint": true},
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		}, func(ctx context.Context, _ map[string]any) (*mcp.ToolResult, error) {
			p, _ := authctx.PrincipalFromContext(ctx)
			items := h.Vault.List(p.UserID, mcp.MCPProjectIDFromContext(ctx))
			raw, _ := json.Marshal(map[string]any{
				"count":           len(items),
				"sessions":        items,
				"reserved_labels": []string{"anon"},
			})
			return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: string(raw)}}}, nil
		})
	}
	if h.WireVerify != nil {
		h.WireVerify.RegisterMCPTools(srv)
	}
	if h.TrafficIntel != nil {
		h.TrafficIntel.RegisterMCPTools(srv)
	}
	if h.OOB != nil {
		h.OOB.RegisterMCPTools(srv, h.oobAssessResolver)
	}
}

func (h *OperationsHandler) registerPhase3Routes(r *gin.RouterGroup) {
	if h == nil || r == nil {
		return
	}
	r.GET("/traffic/sessions", h.ListTrafficSessions)
	r.POST("/traffic/sessions", h.UpsertTrafficSession)
	r.PUT("/traffic/sessions/:label", h.UpsertTrafficSession)
	r.DELETE("/traffic/sessions/:label", h.DeleteTrafficSession)
	r.GET("/traffic/leads", h.ListTrafficLeads)

	r.GET("/oob/status", h.GetOOBStatus)
	r.POST("/oob/probe", h.CreateOOBProbe)
	r.GET("/oob/hits", h.ListOOBHits)
}

func (h *OperationsHandler) ListTrafficSessions(c *gin.Context) {
	s, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
		return
	}
	projectID := strings.TrimSpace(c.Query("project_id"))
	items := []sessionvault.SessionMeta{}
	if h.Vault != nil {
		items = h.Vault.List(s.UserID, projectID)
	}
	c.JSON(http.StatusOK, gin.H{"sessions": items, "count": len(items)})
}

func (h *OperationsHandler) UpsertTrafficSession(c *gin.Context) {
	s, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
		return
	}
	var in sessionvault.SyncInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "会话同步参数无效: " + err.Error()})
		return
	}
	if pathLabel := strings.TrimSpace(c.Param("label")); pathLabel != "" {
		in.Label = pathLabel
	}
	if in.ProjectID != "" {
		if !security.SessionHasPermission(c, "project:read") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("project:read"), "project", in.ProjectID) {
			c.JSON(http.StatusForbidden, gin.H{"error": "无权绑定该项目"})
			return
		}
	}
	meta, err := h.Vault.Put(s.UserID, in)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	h.record(c, "session_sync", "同步内存实时测试会话（不落盘凭据）", gin.H{
		"label":        meta.Label,
		"jar":          meta.Jar,
		"sites":        meta.Sites,
		"cookie_count": meta.CookieCount,
	})
	c.JSON(http.StatusOK, meta)
}

func (h *OperationsHandler) DeleteTrafficSession(c *gin.Context) {
	s, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
		return
	}
	label := strings.TrimSpace(c.Param("label"))
	deleted := false
	if h.Vault != nil {
		deleted = h.Vault.Delete(s.UserID, label)
	}
	h.record(c, "session_delete", "销毁内存实时测试会话", gin.H{"label": label, "deleted": deleted})
	c.JSON(http.StatusOK, gin.H{"deleted": deleted, "label": label})
}

func (h *OperationsHandler) ListTrafficLeads(c *gin.Context) {
	s, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
		return
	}
	projID := strings.TrimSpace(c.Query("project_id"))
	convID := strings.TrimSpace(c.Query("conversation_id"))
	if projID != "" && (!security.SessionHasPermission(c, "project:read") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("project:read"), "project", projID)) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权查看该项目流量线索"})
		return
	}
	if convID != "" && (!security.SessionHasPermission(c, "chat:read") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("chat:read"), "conversation", convID)) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权查看该对话流量线索"})
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	leads, err := h.TrafficIntel.ListLeads(c.Request.Context(), projID, convID, strings.TrimSpace(c.Query("kind")), limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"leads": leads, "count": len(leads)})
}

func (h *OperationsHandler) GetOOBStatus(c *gin.Context) {
	if h.OOB == nil {
		c.JSON(http.StatusOK, gin.H{"enabled": false})
		return
	}
	c.JSON(http.StatusOK, h.OOB.Status())
}

func (h *OperationsHandler) CreateOOBProbe(c *gin.Context) {
	s, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
		return
	}
	var req struct {
		ProjectID      string `json:"project_id"`
		ConversationID string `json:"conversation_id"`
		AssessmentID   string `json:"assessment_id"`
		StepID         string `json:"step_id"`
		Note           string `json:"note"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.ProjectID != "" && (!security.SessionHasPermission(c, "project:read") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("project:read"), "project", req.ProjectID)) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该项目"})
		return
	}
	if req.ConversationID != "" && (!security.SessionHasPermission(c, "chat:read") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("chat:read"), "conversation", req.ConversationID)) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该对话"})
		return
	}
	tok, err := h.OOB.IssueProbe(c.Request.Context(), oob.IssueInput{
		OwnerUserID:    s.UserID,
		ProjectID:      req.ProjectID,
		ConversationID: req.ConversationID,
		AssessmentID:   req.AssessmentID,
		StepID:         req.StepID,
		Note:           req.Note,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, tok)
}

func (h *OperationsHandler) ListOOBHits(c *gin.Context) {
	s, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
		return
	}
	projID := strings.TrimSpace(c.Query("project_id"))
	convID := strings.TrimSpace(c.Query("conversation_id"))
	if projID != "" && (!security.SessionHasPermission(c, "project:read") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("project:read"), "project", projID)) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该项目"})
		return
	}
	if convID != "" && (!security.SessionHasPermission(c, "chat:read") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("chat:read"), "conversation", convID)) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该对话"})
		return
	}
	hits, err := h.OOB.CheckHits(c.Request.Context(), strings.TrimSpace(c.Query("token")), convID, projID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"hits": hits, "confirmed_hits": len(hits)})
}

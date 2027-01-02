package handler

import (
	"context"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"cyberstrike-ai/internal/adgraph"
	"cyberstrike-ai/internal/androidintel"
	"cyberstrike-ai/internal/assetenrich"
	"cyberstrike-ai/internal/audit"
	"cyberstrike-ai/internal/binaryintel"
	"cyberstrike-ai/internal/cloudgraph"
	"cyberstrike-ai/internal/codegraph"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/egressgw"
	"cyberstrike-ai/internal/evidence"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/oob"
	"cyberstrike-ai/internal/project"
	"cyberstrike-ai/internal/purpleteam"
	"cyberstrike-ai/internal/sandbox"
	"cyberstrike-ai/internal/security"
	"cyberstrike-ai/internal/sessionvault"
	"cyberstrike-ai/internal/telemetry"
	"cyberstrike-ai/internal/trafficintel"
	"cyberstrike-ai/internal/webresearch"
	"cyberstrike-ai/internal/wireverify"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

type configPurpleTeamAlias = config.PurpleTeamConfig

type OperationsHandler struct {
	Store             *evidence.Store
	Research          *webresearch.Service
	Governor          *project.NoiseGovernor
	Egress            *egressgw.Gateway
	Enrich            *assetenrich.Engine
	Vault             *sessionvault.Vault
	OOB               *oob.Service
	TrafficIntel      *trafficintel.Engine
	WireVerify        *wireverify.Engine
	Telemetry         *telemetry.Exporter
	CodeGraph         *codegraph.Service
	ADGraph           *adgraph.Service
	CloudGraph        *cloudgraph.Service
	BinaryIntel       *binaryintel.Service
	AndroidIntel      *androidintel.Service
	PurpleTeam        *purpleteam.Service
	oobAssessResolver func(convID string) (string, string)
	ExternalMCP       *mcp.ExternalMCPManager
	DB                *database.DB
	Config            *ConfigHandler
}

func (h *ConfigHandler) Operations() *OperationsHandler {
	if h == nil {
		return nil
	}
	return h.operations
}

func (h *ConfigHandler) SetExternalMCPManager(mgr *mcp.ExternalMCPManager) {
	if h != nil && h.operations != nil {
		h.operations.ExternalMCP = mgr
	}
}

func (h *ConfigHandler) InitOperations(db *database.DB) error {
	key, e := db.SecretKey()
	if e != nil {
		return e
	}
	store, e := evidence.New(db.DB, key, h.config.Operations)
	if e != nil {
		return e
	}
	gov := project.NewNoiseGovernor()
	ops := &OperationsHandler{Store: store, Governor: gov, DB: db, Config: h}
	ops.Research = &webresearch.Service{
		Store:    store,
		Governor: gov,
		Proxy:    func() string { return h.webSearch.Config().ProxyURL },
		TestProxy: func(ctx context.Context) config.ProxyConfig {
			h.mu.RLock()
			base := h.config.Proxy
			h.mu.RUnlock()
			return security.ResolveHTTPProxyPolicy(ctx, base)
		},
		NoisePolicy: func(ctx context.Context) string {
			return ops.resolveNoiseProfile(ctx)
		},
	}
	caDir := ""
	if dbPath := strings.TrimSpace(db.DBPath()); dbPath != "" && dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		caDir = filepath.Join(filepath.Dir(dbPath), "egress_ca")
	}
	egw := egressgw.New(egressgw.Options{
		DB:               db,
		Evidence:         store,
		Governor:         gov,
		AllowPrivateHTTP: func() bool { return store.Config().AllowPrivateHTTP },
		MITMEnabled:      func() bool { return store.Config().Sandbox.EgressMITMEnabled },
		MITMCADir:        caDir,
		NoiseResolver: func(ctx context.Context, b egressgw.ScopeBinding) string {
			c := evidence.WithIdentity(ctx, evidence.Identity{
				OwnerID:        b.OwnerUserID,
				ProjectID:      b.ProjectID,
				ConversationID: b.ConversationID,
			})
			return ops.resolveNoiseProfile(c)
		},
	})
	egressgw.SetDefault(egw)
	ops.Egress = egw

	enrichEng := assetenrich.New(assetenrich.Options{
		DB:               db,
		Governor:         gov,
		Enabled:          func() bool { return store.Config().AssetEnrichEnabled },
		HTTPProbeEnabled: func() bool { return store.Config().AssetEnrichHTTPProbe },
		AllowPrivateHTTP: func() bool { return store.Config().AllowPrivateHTTP },
	})
	assetenrich.SetDefault(enrichEng)
	ops.Enrich = enrichEng
	db.SetAssetUpsertHook(enrichEng.Enqueue)

	base := h.config.Agent.WorkspaceRootDir
	if base == "" {
		base = "tmp/workspace"
	}
	base, _ = filepath.Abs(base)
	sb := sandbox.New(base, func() config.SandboxConfig { return store.Config().Sandbox }, db.DBPath())
	sb.SetEgressBinder(egw)
	reconcileCtx, stopReconcile := context.WithTimeout(context.Background(), 15*time.Second)
	defer stopReconcile()
	if err := sb.Reconcile(reconcileCtx); err != nil {
		if h.logger != nil {
			h.logger.Warn("启动时未能核对历史任务沙箱容器；Docker 恢复前沙箱任务将拒绝执行", zap.Error(err))
		}
	}
	sandbox.SetDefault(sb)
	if _, err := db.Exec(`CREATE TRIGGER IF NOT EXISTS operation_evidence_conversation_cleanup AFTER DELETE ON conversations BEGIN DELETE FROM operation_evidence WHERE conversation_id=OLD.id; END;
 CREATE TRIGGER IF NOT EXISTS operation_evidence_project_cleanup AFTER DELETE ON projects BEGIN DELETE FROM operation_evidence WHERE project_id=OLD.id; END;`); err != nil {
		return err
	}
	h.operations = ops
	evidence.SetDefault(store)
	ops.initPhase3Engines()
	ops.initPhase4Engines()
	ops.RegisterTools()
	_, _ = store.Purge(context.Background())
	return nil
}
func (h *OperationsHandler) RegisterTools() {
	h.Research.Register(h.Config.mcpServer)
	h.registerEvidenceTools()
	h.registerPhase3Tools()
	h.registerPhase4Tools()
}
func (h *ConfigHandler) RegisterOperationsRoutes(r *gin.RouterGroup) {
	if h.operations == nil {
		return
	}
	o := h.operations
	r.GET("/config/operations", o.GetConfig)
	r.GET("/config/backup", o.BackupStatus)
	r.POST("/config/backup/export", o.BackupExport)
	r.POST("/config/backup/inspect", o.BackupInspect)
	r.GET("/config/operations/sandbox", o.SandboxStatus)
	r.GET("/config/operations/health", o.Health)
	r.PUT("/config/operations", o.UpdateConfig)
	r.GET("/evidence", o.List)
	r.GET("/evidence/review", o.ReviewTimeline)
	r.GET("/evidence/:id", o.Get)
	r.GET("/evidence/:id/export", o.Export)
	r.POST("/evidence/request", o.Send)
	r.POST("/evidence/import", o.Import)
	r.POST("/evidence/:id/bind", o.Bind)
	r.DELETE("/evidence/:id", o.Delete)
	o.registerPhase3Routes(r)
	o.registerPhase4Routes(r)
}
func maskOperationsSecrets(cfg config.OperationsConfig) config.OperationsConfig {
	if strings.TrimSpace(cfg.OOB.InteractshToken) != "" {
		cfg.OOB.InteractshToken = maskedSecret
	}
	if strings.TrimSpace(cfg.PurpleTeam.WebhookSharedSecret) != "" {
		cfg.PurpleTeam.WebhookSharedSecret = maskedSecret
	}
	if strings.TrimSpace(cfg.Sandbox.DockerProxyToken) != "" {
		cfg.Sandbox.DockerProxyToken = maskedSecret
	}
	return cfg
}

func (h *OperationsHandler) GetConfig(c *gin.Context) {
	c.JSON(200, maskOperationsSecrets(h.Store.Config()))
}

func (h *OperationsHandler) UpdateConfig(c *gin.Context) {
	var next config.OperationsConfig
	if c.ShouldBindJSON(&next) != nil {
		c.JSON(400, gin.H{"error": "无效的能力配置"})
		return
	}
	prev := h.Store.Config()
	if next.OOB.InteractshToken == maskedSecret {
		if prev.OOB.InteractshToken != "" && !sameAIChannelEndpointOrigin(next.OOB.InteractshServerURL, prev.OOB.InteractshServerURL) {
			c.JSON(400, gin.H{"error": "Interactsh 地址已变更，请重新填写 Interactsh Token"})
			return
		}
		next.OOB.InteractshToken = prev.OOB.InteractshToken
	}
	if next.PurpleTeam.WebhookSharedSecret == maskedSecret {
		next.PurpleTeam.WebhookSharedSecret = prev.PurpleTeam.WebhookSharedSecret
	}
	if next.Sandbox.DockerProxyToken == maskedSecret {
		if prev.Sandbox.DockerProxyToken != "" && !sameAIChannelEndpointOrigin(next.Sandbox.DockerProxyURL, prev.Sandbox.DockerProxyURL) {
			c.JSON(400, gin.H{"error": "Docker 代理地址已变更，请重新填写代理凭据"})
			return
		}
		next.Sandbox.DockerProxyToken = prev.Sandbox.DockerProxyToken
	}
	next = evidence.Normalize(next)
	if e := evidence.Validate(next); e != nil {
		c.JSON(400, gin.H{"error": e.Error()})
		return
	}
	h.Config.mu.Lock()
	defer h.Config.mu.Unlock()
	if e := saveConfigSection(h.Config.configPath, "operations", next); e != nil {
		c.JSON(500, gin.H{"error": "保存能力配置失败"})
		return
	}
	h.Config.config.Operations = next
	h.Store.Configure(next)
	h.reconfigurePhase3Engines(next)
	h.RegisterTools()
	h.record(c, "configure", "更新全局研究、记录与执行能力", nil)
	c.JSON(200, maskOperationsSecrets(next))
}
func (h *OperationsHandler) visible(c *gin.Context, r evidence.Record) bool {
	s, ok := security.CurrentSession(c)
	if !ok || !security.SessionHasPermission(c, "monitor:read") {
		return false
	}
	// Model wire data may include the entire prompt; only global config readers
	// can inspect it, including records with no conversation (background services).
	if r.Kind == "llm" {
		return security.SessionHasPermission(c, "config:read") && s.ScopeFor("config:read") == database.RBACScopeAll && s.ScopeFor("monitor:read") == database.RBACScopeAll
	}
	scope := s.ScopeFor("monitor:read")
	if scope == database.RBACScopeAll {
		return true
	}
	if r.ConversationID != "" {
		return h.DB.UserCanAccessResource(s.UserID, scope, "conversation", r.ConversationID)
	}
	if r.ProjectID != "" {
		return security.SessionHasPermission(c, "project:read") && h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("project:read"), "project", r.ProjectID)
	}
	return r.OwnerID != "" && r.OwnerID == s.UserID
}
func (h *OperationsHandler) List(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if limit < 1 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	session, ok := security.CurrentSession(c)
	if !ok || !security.SessionHasPermission(c, "monitor:read") {
		c.JSON(403, gin.H{"error": "无权查看记录"})
		return
	}
	visibility := &evidence.Visibility{UserID: session.UserID, AllHTTP: session.ScopeFor("monitor:read") == database.RBACScopeAll, OwnConversations: session.ScopeFor("monitor:read") == database.RBACScopeOwn, LLM: security.SessionHasPermission(c, "config:read") && session.ScopeFor("config:read") == database.RBACScopeAll && session.ScopeFor("monitor:read") == database.RBACScopeAll, ProjectRead: security.SessionHasPermission(c, "project:read"), AllProjects: session.ScopeFor("project:read") == database.RBACScopeAll, OwnProjects: session.ScopeFor("project:read") == database.RBACScopeOwn}
	rows, e := h.Store.ListFiltered(c.Request.Context(), evidence.ListFilter{
		Kind:            c.Query("kind"),
		ConversationID:  c.Query("conversation_id"),
		VulnerabilityID: c.Query("vulnerability_id"),
		AssessmentID:    c.Query("assessment_id"),
		ExecutionID:     c.Query("execution_id"),
	}, limit, offset, visibility)
	if e != nil {
		c.JSON(500, gin.H{"error": "读取记录失败"})
		return
	}
	hasMore := len(rows) > limit
	rows = rows[:min(len(rows), limit)]
	out := []evidence.Record{}
	for _, r := range rows {
		if h.visible(c, r) {
			out = append(out, r)
		}
	}
	c.JSON(200, gin.H{"items": out, "next_offset": offset + len(rows), "has_more": hasMore})
}
func (h *OperationsHandler) authorized(c *gin.Context, body bool) (evidence.Record, bool) {
	r, e := h.Store.Get(c.Request.Context(), c.Param("id"), false)
	if e != nil || !h.visible(c, r) {
		c.JSON(404, gin.H{"error": "记录不存在或无权访问"})
		return r, false
	}
	if body {
		r, e = h.Store.Get(c.Request.Context(), r.ID, true)
		if e != nil {
			c.JSON(500, gin.H{"error": "记录校验失败"})
			return r, false
		}
	}
	return r, true
}
func (h *OperationsHandler) Get(c *gin.Context) {
	if r, ok := h.authorized(c, true); ok {
		r = evidence.Redacted(r)
		c.JSON(200, gin.H{"record": r, "request_text": string(r.Payload.Request), "response_text": string(r.Payload.Response)})
	}
}
func (h *OperationsHandler) Export(c *gin.Context) {
	if r, ok := h.authorized(c, true); ok {
		c.Header("Content-Disposition", `attachment; filename="evidence-`+r.ID+`.json"`)
		h.record(c, "export", "导出脱敏诊断或 HTTP 证据", gin.H{"id": r.ID})
		c.JSON(200, evidence.Redacted(r))
	}
}
func (h *OperationsHandler) Send(c *gin.Context) {
	var req struct {
		webresearch.Request
		ConversationID string `json:"conversation_id"`
		ProjectID      string `json:"project_id"`
		ReplayOf       string `json:"replay_of"`
	}
	if c.ShouldBindJSON(&req) != nil {
		c.JSON(400, gin.H{"error": "请求格式无效"})
		return
	}
	s, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(401, gin.H{"error": "未登录"})
		return
	}
	id := evidence.Identity{OwnerID: s.UserID}
	if req.ConversationID != "" {
		if !security.SessionHasPermission(c, "chat:read") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("chat:read"), "conversation", req.ConversationID) {
			c.JSON(403, gin.H{"error": "无权访问该对话"})
			return
		}
		id.ConversationID = req.ConversationID
		_ = h.DB.QueryRow(`SELECT COALESCE(project_id,'') FROM conversations WHERE id=?`, req.ConversationID).Scan(&id.ProjectID)
	}
	if req.ProjectID != "" {
		if !security.SessionHasPermission(c, "project:read") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("project:read"), "project", req.ProjectID) {
			c.JSON(403, gin.H{"error": "无权访问该项目"})
			return
		}
		if id.ProjectID != "" && id.ProjectID != req.ProjectID {
			c.JSON(409, gin.H{"error": "项目与会话归属不一致"})
			return
		}
		id.ProjectID = req.ProjectID
	}
	if req.ReplayOf != "" {
		original, e := h.Store.Get(c.Request.Context(), req.ReplayOf, false)
		if e != nil || original.Kind != "http" || !h.visible(c, original) {
			c.JSON(404, gin.H{"error": "原始证据不存在或无权访问"})
			return
		}
		if req.ProjectID != "" && req.ProjectID != original.ProjectID {
			c.JSON(409, gin.H{"error": "重发须保留原始证据的项目归属"})
			return
		}
		if req.ConversationID == "" {
			id.ConversationID = original.ConversationID
			id.ProjectID = original.ProjectID
		}
	}
	if scopeErr := project.EvaluateProjectScope(h.DB, c.Request.Context(), id.ProjectID, id.ConversationID, "http_request", map[string]any{"url": req.URL}); scopeErr != nil {
		c.JSON(403, gin.H{"error": scopeErr.Error()})
		return
	}
	if h.TrafficIntel != nil {
		if guardErr := h.TrafficIntel.CheckLoginGuard(id.ProjectID, req.URL, req.Method); guardErr != nil {
			c.JSON(429, gin.H{"error": guardErr.Error()})
			return
		}
	}
	ctx := evidence.WithIdentity(c.Request.Context(), id)
	out, e := h.Research.Send(ctx, req.Request, false)
	if e != nil {
		c.JSON(400, gin.H{"error": e.Error()})
		return
	}
	h.record(c, "http_request", "手动发送 HTTP 请求", gin.H{"evidence_id": out.EvidenceID, "replay_of": req.ReplayOf, "method": req.Method})
	c.JSON(200, out)
}

func parseFlexibleHeaders(raw map[string]any) http.Header {
	headers := make(http.Header)
	for k, v := range raw {
		key := strings.TrimSpace(k)
		if key == "" || v == nil {
			continue
		}
		switch val := v.(type) {
		case string:
			headers.Add(key, val)
		case []any:
			for _, item := range val {
				if s, ok := item.(string); ok {
					headers.Add(key, s)
				}
			}
		}
	}
	return headers
}

func (h *OperationsHandler) Import(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<20)
	var req struct {
		Source          string         `json:"source"`
		Method          string         `json:"method"`
		URL             string         `json:"url"`
		Status          int            `json:"status"`
		DurationMS      int64          `json:"duration_ms"`
		RequestHeaders  map[string]any `json:"request_headers"`
		RequestBody     string         `json:"request_body"`
		ResponseHeaders map[string]any `json:"response_headers"`
		ResponseBody    string         `json:"response_body"`
		Truncated       bool           `json:"truncated"`
		ConversationID  string         `json:"conversation_id"`
		ProjectID       string         `json:"project_id"`
		Note            string         `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": "导入请求格式无效"})
		return
	}
	s, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(401, gin.H{"error": "未登录"})
		return
	}
	rawURL := strings.TrimSpace(req.URL)
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		c.JSON(400, gin.H{"error": "仅支持导入有效的 http(s) URL"})
		return
	}
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = "GET"
	}
	if len(method) > 16 {
		c.JSON(400, gin.H{"error": "HTTP 方法无效"})
		return
	}
	source := strings.TrimSpace(req.Source)
	switch source {
	case "", "external_import":
		source = "external_import"
	case "browser_extension", "burp_suite":
	default:
		c.JSON(400, gin.H{"error": "不支持的导入来源（仅允许 browser_extension / burp_suite / external_import）"})
		return
	}
	if req.Status < 0 || req.Status > 999 {
		c.JSON(400, gin.H{"error": "HTTP 状态码无效"})
		return
	}
	if req.DurationMS < 0 {
		req.DurationMS = 0
	}
	note := strings.TrimSpace(req.Note)
	if len(note) > 2000 {
		note = note[:2000]
	}

	id := evidence.Identity{OwnerID: s.UserID}
	if req.ConversationID != "" {
		if !security.SessionHasPermission(c, "chat:read") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("chat:read"), "conversation", req.ConversationID) {
			c.JSON(403, gin.H{"error": "无权访问该对话"})
			return
		}
		id.ConversationID = req.ConversationID
		_ = h.DB.QueryRow(`SELECT COALESCE(project_id,'') FROM conversations WHERE id=?`, req.ConversationID).Scan(&id.ProjectID)
	}
	if req.ProjectID != "" {
		if !security.SessionHasPermission(c, "project:read") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("project:read"), "project", req.ProjectID) {
			c.JSON(403, gin.H{"error": "无权访问该项目"})
			return
		}
		if id.ProjectID != "" && id.ProjectID != req.ProjectID {
			c.JSON(409, gin.H{"error": "项目与会话归属不一致"})
			return
		}
		id.ProjectID = req.ProjectID
	}

	rec := evidence.Record{
		Identity:   id,
		Kind:       "http",
		Source:     source,
		Method:     method,
		URL:        u.String(),
		Status:     req.Status,
		DurationMS: req.DurationMS,
		Truncated:  req.Truncated,
		Provenance: &evidence.Provenance{
			CaptureMode:     evidence.CaptureModeExternalImport,
			Importer:        source,
			ClientTruncated: req.Truncated,
			Note:            note,
		},
	}
	evID, err := h.Store.SaveExplicit(c.Request.Context(), rec, evidence.Payload{
		RequestHeaders:  parseFlexibleHeaders(req.RequestHeaders),
		Request:         []byte(req.RequestBody),
		ResponseHeaders: parseFlexibleHeaders(req.ResponseHeaders),
		Response:        []byte(req.ResponseBody),
	})
	if err != nil {
		c.JSON(500, gin.H{"error": "导入 HTTP 证据失败: " + err.Error()})
		return
	}
	saved, err := h.Store.Get(c.Request.Context(), evID, false)
	if err != nil {
		saved = rec
		saved.ID = evID
	}
	h.record(c, "evidence_import", "导入外部 HTTP 证据", gin.H{"evidence_id": evID, "source": source, "method": method, "project_id": id.ProjectID, "conversation_id": id.ConversationID})
	c.JSON(201, gin.H{"evidence_id": evID, "record": saved})
}
func (h *OperationsHandler) Bind(c *gin.Context) {
	r, ok := h.authorized(c, false)
	if !ok {
		return
	}
	var req struct {
		VulnerabilityID string `json:"vulnerability_id"`
		Role            string `json:"role"`
		Note            string `json:"note"`
	}
	if c.ShouldBindJSON(&req) != nil {
		c.JSON(400, gin.H{"error": "参数无效"})
		return
	}
	s, _ := security.CurrentSession(c)
	if !security.SessionHasPermission(c, "vulnerability:write") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("vulnerability:write"), "vulnerability", req.VulnerabilityID) {
		c.JSON(403, gin.H{"error": "无权绑定该漏洞"})
		return
	}
	v, e := h.DB.GetVulnerability(req.VulnerabilityID)
	if e != nil || r.Kind != "http" || (r.Source == "web_fetch" && req.Role != "supporting") || v.Archived || !((r.ProjectID != "" && r.ProjectID == v.ProjectID) || (r.ConversationID != "" && r.ConversationID == v.ConversationID)) {
		c.JSON(409, gin.H{"error": "仅可关联同项目或同对话的 HTTP 证据，归档漏洞只读"})
		return
	}
	if e = h.Store.Bind(c.Request.Context(), r.ID, v.ID, req.Role, req.Note); e != nil {
		c.JSON(400, gin.H{"error": e.Error()})
		return
	}
	h.record(c, "bind", "绑定漏洞 HTTP 证据", gin.H{"evidence_id": r.ID, "vulnerability_id": v.ID, "role": req.Role})
	c.JSON(200, gin.H{"success": true})
}
func (h *OperationsHandler) Delete(c *gin.Context) {
	r, ok := h.authorized(c, false)
	if !ok {
		return
	}
	if e := h.Store.Delete(c.Request.Context(), r.ID); e != nil {
		c.JSON(409, gin.H{"error": e.Error()})
		return
	}
	h.record(c, "delete", "删除未绑定记录", gin.H{"id": r.ID})
	c.JSON(200, gin.H{"success": true})
}
func (h *OperationsHandler) record(c *gin.Context, action, message string, detail map[string]interface{}) {
	if h.Config.audit != nil {
		h.Config.audit.Record(c, audit.Entry{Category: "operations", Action: action, Message: message, Result: "success", Detail: detail})
	}
}

func (h *OperationsHandler) SandboxStatus(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	c.JSON(200, sandbox.Default().Status(ctx))
}

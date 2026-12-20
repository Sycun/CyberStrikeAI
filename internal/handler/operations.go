package handler

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"cyberstrike-ai/internal/audit"
	"cyberstrike-ai/internal/authctx"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/evidence"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/project"
	"cyberstrike-ai/internal/sandbox"
	"cyberstrike-ai/internal/security"
	"cyberstrike-ai/internal/webresearch"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gopkg.in/yaml.v3"
	"time"
)

type OperationsHandler struct {
	Store       *evidence.Store
	Research    *webresearch.Service
	Governor    *project.NoiseGovernor
	ExternalMCP *mcp.ExternalMCPManager
	DB          *database.DB
	Config      *ConfigHandler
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
	base := h.config.Agent.WorkspaceRootDir
	if base == "" {
		base = "tmp/workspace"
	}
	base, _ = filepath.Abs(base)
	sb := sandbox.New(base, func() config.SandboxConfig { return store.Config().Sandbox }, db.DBPath())
	reconcileCtx, stopReconcile := context.WithTimeout(context.Background(), 15*time.Second)
	defer stopReconcile()
	if err := sb.Reconcile(reconcileCtx); err != nil {
		if h.logger != nil {
			h.logger.Warn("could not reconcile historical task sandbox containers at startup; sandbox tasks will refuse to run until Docker recovers", zap.Error(err))
		}
	}
	sandbox.SetDefault(sb)
	if _, err := db.Exec(`CREATE TRIGGER IF NOT EXISTS operation_evidence_conversation_cleanup AFTER DELETE ON conversations BEGIN DELETE FROM operation_evidence WHERE conversation_id=OLD.id; END;
 CREATE TRIGGER IF NOT EXISTS operation_evidence_project_cleanup AFTER DELETE ON projects BEGIN DELETE FROM operation_evidence WHERE project_id=OLD.id; END;`); err != nil {
		return err
	}
	h.operations = ops
	evidence.SetDefault(store)
	ops.RegisterTools()
	_, _ = store.Purge(context.Background())
	return nil
}
func (h *OperationsHandler) RegisterTools() {
	h.Research.Register(h.Config.mcpServer)
	h.registerEvidenceTools()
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
}
func (h *OperationsHandler) GetConfig(c *gin.Context) { c.JSON(200, h.Store.Config()) }
func (h *OperationsHandler) UpdateConfig(c *gin.Context) {
	var next config.OperationsConfig
	if c.ShouldBindJSON(&next) != nil {
		c.JSON(400, gin.H{"error": "Invalid capabilities configuration"})
		return
	}
	next = evidence.Normalize(next)
	if e := evidence.Validate(next); e != nil {
		c.JSON(400, gin.H{"error": e.Error()})
		return
	}
	h.Config.mu.Lock()
	defer h.Config.mu.Unlock()
	if e := saveConfigSection(h.Config.configPath, "operations", next); e != nil {
		c.JSON(500, gin.H{"error": "Failed to save capabilities configuration"})
		return
	}
	h.Config.config.Operations = next
	h.Store.Configure(next)
	h.RegisterTools()
	h.record(c, "configure", "Updated global research, recording, and execution capabilities", nil)
	c.JSON(200, next)
}
func saveConfigSection(path, key string, value any) error {
	configFileMu.Lock()
	defer configFileMu.Unlock()
	root, e := loadYAMLDocument(path)
	if e != nil {
		return e
	}
	if e = ensureMap(root.Content[0], key).Encode(value); e != nil {
		return e
	}
	data, e := yaml.Marshal(root)
	if e != nil {
		return e
	}
	file, e := os.CreateTemp(filepath.Dir(path), ".settings-*.yaml")
	if e != nil {
		return e
	}
	defer os.Remove(file.Name())
	if _, e = file.Write(data); e != nil {
		file.Close()
		return e
	}
	if e = file.Sync(); e != nil {
		file.Close()
		return e
	}
	if e = file.Close(); e != nil {
		return e
	}
	return os.Rename(file.Name(), path)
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
		c.JSON(403, gin.H{"error": "You do not have permission to view records"})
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
		c.JSON(500, gin.H{"error": "Failed to read records"})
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
		c.JSON(404, gin.H{"error": "Record does not exist or is not accessible"})
		return r, false
	}
	if body {
		r, e = h.Store.Get(c.Request.Context(), r.ID, true)
		if e != nil {
			c.JSON(500, gin.H{"error": "Record validation failed"})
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
		h.record(c, "export", "Exported redacted diagnostics or HTTP evidence", gin.H{"id": r.ID})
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
		c.JSON(400, gin.H{"error": "Invalid request format"})
		return
	}
	s, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(401, gin.H{"error": "Not signed in"})
		return
	}
	id := evidence.Identity{OwnerID: s.UserID}
	if req.ConversationID != "" {
		if !security.SessionHasPermission(c, "chat:read") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("chat:read"), "conversation", req.ConversationID) {
			c.JSON(403, gin.H{"error": "You do not have permission to access this conversation"})
			return
		}
		id.ConversationID = req.ConversationID
		_ = h.DB.QueryRow(`SELECT COALESCE(project_id,'') FROM conversations WHERE id=?`, req.ConversationID).Scan(&id.ProjectID)
	}
	if req.ProjectID != "" {
		if !security.SessionHasPermission(c, "project:read") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("project:read"), "project", req.ProjectID) {
			c.JSON(403, gin.H{"error": "You do not have permission to access this project"})
			return
		}
		if id.ProjectID != "" && id.ProjectID != req.ProjectID {
			c.JSON(409, gin.H{"error": "Project and conversation ownership do not match"})
			return
		}
		id.ProjectID = req.ProjectID
	}
	if req.ReplayOf != "" {
		original, e := h.Store.Get(c.Request.Context(), req.ReplayOf, false)
		if e != nil || original.Kind != "http" || !h.visible(c, original) {
			c.JSON(404, gin.H{"error": "Original evidence does not exist or is not accessible"})
			return
		}
		if req.ProjectID != "" && req.ProjectID != original.ProjectID {
			c.JSON(409, gin.H{"error": "Replays must preserve the original evidence's project ownership"})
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
	ctx := evidence.WithIdentity(c.Request.Context(), id)
	out, e := h.Research.Send(ctx, req.Request, false)
	if e != nil {
		c.JSON(400, gin.H{"error": e.Error()})
		return
	}
	h.record(c, "http_request", "Manually sent HTTP request", gin.H{"evidence_id": out.EvidenceID, "replay_of": req.ReplayOf, "method": req.Method})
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
		c.JSON(400, gin.H{"error": "Invalid import request format"})
		return
	}
	s, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(401, gin.H{"error": "Not signed in"})
		return
	}
	rawURL := strings.TrimSpace(req.URL)
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		c.JSON(400, gin.H{"error": "Only valid http(s) URLs can be imported"})
		return
	}
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = "GET"
	}
	if len(method) > 16 {
		c.JSON(400, gin.H{"error": "Invalid HTTP method"})
		return
	}
	source := strings.TrimSpace(req.Source)
	switch source {
	case "", "external_import":
		source = "external_import"
	case "browser_extension", "burp_suite":
	default:
		c.JSON(400, gin.H{"error": "Unsupported import source (only browser_extension / burp_suite / external_import are allowed)"})
		return
	}
	if req.Status < 0 || req.Status > 999 {
		c.JSON(400, gin.H{"error": "Invalid HTTP status code"})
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
			c.JSON(403, gin.H{"error": "You do not have permission to access this conversation"})
			return
		}
		id.ConversationID = req.ConversationID
		_ = h.DB.QueryRow(`SELECT COALESCE(project_id,'') FROM conversations WHERE id=?`, req.ConversationID).Scan(&id.ProjectID)
	}
	if req.ProjectID != "" {
		if !security.SessionHasPermission(c, "project:read") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("project:read"), "project", req.ProjectID) {
			c.JSON(403, gin.H{"error": "You do not have permission to access this project"})
			return
		}
		if id.ProjectID != "" && id.ProjectID != req.ProjectID {
			c.JSON(409, gin.H{"error": "Project and conversation ownership do not match"})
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
		c.JSON(500, gin.H{"error": "Failed to import HTTP evidence: " + err.Error()})
		return
	}
	saved, err := h.Store.Get(c.Request.Context(), evID, false)
	if err != nil {
		saved = rec
		saved.ID = evID
	}
	h.record(c, "evidence_import", "Imported external HTTP evidence", gin.H{"evidence_id": evID, "source": source, "method": method, "project_id": id.ProjectID, "conversation_id": id.ConversationID})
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
		c.JSON(400, gin.H{"error": "Invalid parameters"})
		return
	}
	s, _ := security.CurrentSession(c)
	if !security.SessionHasPermission(c, "vulnerability:write") || !h.DB.UserCanAccessResource(s.UserID, s.ScopeFor("vulnerability:write"), "vulnerability", req.VulnerabilityID) {
		c.JSON(403, gin.H{"error": "You do not have permission to bind this vulnerability"})
		return
	}
	v, e := h.DB.GetVulnerability(req.VulnerabilityID)
	if e != nil || r.Kind != "http" || (r.Source == "web_fetch" && req.Role != "supporting") || v.Archived || !((r.ProjectID != "" && r.ProjectID == v.ProjectID) || (r.ConversationID != "" && r.ConversationID == v.ConversationID)) {
		c.JSON(409, gin.H{"error": "HTTP evidence can only be bound to vulnerabilities in the same project or conversation; archived vulnerabilities are read-only"})
		return
	}
	if e = h.Store.Bind(c.Request.Context(), r.ID, v.ID, req.Role, req.Note); e != nil {
		c.JSON(400, gin.H{"error": e.Error()})
		return
	}
	h.record(c, "bind", "Bound HTTP evidence to vulnerability", gin.H{"evidence_id": r.ID, "vulnerability_id": v.ID, "role": req.Role})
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
	h.record(c, "delete", "Deleted unbound record", gin.H{"id": r.ID})
	c.JSON(200, gin.H{"success": true})
}
func (h *OperationsHandler) record(c *gin.Context, action, message string, detail map[string]interface{}) {
	if h.Config.audit != nil {
		h.Config.audit.Record(c, audit.Entry{Category: "operations", Action: action, Message: message, Result: "success", Detail: detail})
	}
}

// identityForRuntime establishes ownership from host context, never from model output.
func identityForRuntime(ctx context.Context, conversation string) evidence.Identity {
	p, _ := authctx.PrincipalFromContext(ctx)
	return evidence.Identity{OwnerID: p.UserID, ConversationID: conversation, ProjectID: mcp.MCPProjectIDFromContext(ctx), ExecutionID: mcp.MCPExecutionIDFromContext(ctx)}
}

func (h *OperationsHandler) SandboxStatus(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	c.JSON(200, sandbox.Default().Status(ctx))
}

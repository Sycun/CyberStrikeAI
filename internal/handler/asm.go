package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"cyberstrike-ai/internal/asm"
	"cyberstrike-ai/internal/audit"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/security"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

type ASMHandler struct {
	service      *asm.Service
	logger       *zap.Logger
	audit        *audit.Service
	db           *database.DB
	agentHandler *AgentHandler
}

func NewASMHandler(service *asm.Service, logger *zap.Logger) *ASMHandler {
	return &ASMHandler{service: service, logger: logger}
}

func (h *ASMHandler) SetAudit(service *audit.Service) { h.audit = service }

// SetAgentProvisioning wires task-center scans to durable Agent conversations and project checks.
func (h *ASMHandler) SetAgentProvisioning(db *database.DB, agentHandler *AgentHandler) {
	h.db = db
	h.agentHandler = agentHandler
}

type asmResourceRequest struct {
	Name              string                         `json:"name" binding:"required"`
	Provider          string                         `json:"provider" binding:"required"`
	BaseURL           string                         `json:"base_url" binding:"required"`
	Username          string                         `json:"username"`
	Credential        string                         `json:"credential"`
	AuthType          string                         `json:"auth_type"`
	VerifyTLS         *bool                          `json:"verify_tls"`
	Enabled           *bool                          `json:"enabled"`
	AgentContinuation *asm.AgentContinuationSettings `json:"agent_continuation"`
}

type asmResourcePatchRequest struct {
	Name              *string                        `json:"name"`
	Provider          *string                        `json:"provider"`
	BaseURL           *string                        `json:"base_url"`
	Username          *string                        `json:"username"`
	Credential        *string                        `json:"credential"`
	AuthType          *string                        `json:"auth_type"`
	VerifyTLS         *bool                          `json:"verify_tls"`
	Enabled           *bool                          `json:"enabled"`
	AgentContinuation *asm.AgentContinuationSettings `json:"agent_continuation"`
}

type asmTaskRequest struct {
	Name         string                      `json:"name"`
	Target       string                      `json:"target" binding:"required"`
	ProjectID    string                      `json:"project_id"`
	AutoIngest   *bool                       `json:"auto_ingest"`
	Options      map[string]interface{}      `json:"options"`
	AgentTrigger *asmTaskAgentTriggerRequest `json:"agent_trigger"`
}

type asmTaskAgentTriggerRequest struct {
	Enabled        bool   `json:"enabled"`
	ProjectID      string `json:"project_id"`
	RoleName       string `json:"role_name"`
	AgentMode      string `json:"agent_mode"`
	ReviewMode     string `json:"review_mode"`
	Reviewer       string `json:"reviewer"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	Prompt         string `json:"prompt"`
}

type asmTemplateRequest struct {
	Name           string                 `json:"name"`
	PresetID       string                 `json:"preset_id"`
	BaseTemplateID string                 `json:"base_template_id"`
	Options        map[string]interface{} `json:"options"`
}

type asmImportAssetsRequest struct {
	ProjectID        string   `json:"project_id"`
	CollectionName   string   `json:"collection_name"`
	CreateCollection bool     `json:"create_collection"`
	AssetTypes       []string `json:"asset_types"`
	ItemKeys         []string `json:"item_keys"`
}

type asmImportVulnerabilitiesRequest struct {
	ProjectID        string   `json:"project_id"`
	ResultTypes      []string `json:"result_types"`
	ItemKeys         []string `json:"item_keys"`
	MinSeverity      string   `json:"min_severity"`
	IncludeExposures bool     `json:"include_exposures"`
}

func (h *ASMHandler) List(c *gin.Context) {
	items, err := h.service.ListResources(false)
	if err != nil {
		h.logger.Error("failed to list ASM resources", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"resources": items, "providers": h.service.Providers()})
}

func (h *ASMHandler) Create(c *gin.Context) {
	var req asmResourceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request parameters: " + err.Error()})
		return
	}
	item, err := h.service.CreateResource(asm.CreateResourceInput{
		Name: req.Name, Provider: req.Provider, BaseURL: req.BaseURL,
		Username: req.Username, Credential: req.Credential, AuthType: req.AuthType,
		VerifyTLS: req.VerifyTLS, Enabled: req.Enabled, AgentContinuation: req.AgentContinuation,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if h.audit != nil {
		h.audit.Record(c, audit.Entry{Category: "asm", Action: "create", Result: "success", ResourceType: "asm_resource", ResourceID: item.ID, Message: "Created ASM resource", Detail: map[string]interface{}{"provider": item.Provider, "name": item.Name}})
	}
	c.JSON(http.StatusCreated, item)
}

func (h *ASMHandler) Update(c *gin.Context) {
	var req asmResourcePatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request parameters: " + err.Error()})
		return
	}
	item, err := h.service.UpdateResource(c.Param("id"), asm.UpdateResourceInput{
		Name: req.Name, Provider: req.Provider, BaseURL: req.BaseURL,
		Username: req.Username, Credential: req.Credential, AuthType: req.AuthType,
		VerifyTLS: req.VerifyTLS, Enabled: req.Enabled, AgentContinuation: req.AgentContinuation,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if h.audit != nil {
		h.audit.Record(c, audit.Entry{Category: "asm", Action: "update", Result: "success", ResourceType: "asm_resource", ResourceID: item.ID, Message: "Updated ASM resource", Detail: map[string]interface{}{"provider": item.Provider, "name": item.Name}})
	}
	c.JSON(http.StatusOK, item)
}

func (h *ASMHandler) Delete(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if err := h.service.DeleteResource(id); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	if h.audit != nil {
		h.audit.Record(c, audit.Entry{Category: "asm", Action: "delete", Result: "success", ResourceType: "asm_resource", ResourceID: id, Message: "Deleted ASM resource"})
	}
	c.JSON(http.StatusOK, gin.H{"message": "ASM resource deleted"})
}

func (h *ASMHandler) Test(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	result, err := h.service.TestConnection(c.Request.Context(), id)
	if err != nil {
		if h.audit != nil {
			h.audit.Record(c, audit.Entry{Category: "asm", Action: "test", Result: "failure", ResourceType: "asm_resource", ResourceID: id, Message: "ASM connection test failed", Detail: map[string]interface{}{"error": err.Error()}})
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	if h.audit != nil {
		h.audit.Record(c, audit.Entry{Category: "asm", Action: "test", Result: "success", ResourceType: "asm_resource", ResourceID: id, Message: "ASM connection test succeeded"})
	}
	c.JSON(http.StatusOK, gin.H{"message": "Connection successful", "result": result})
}

func (h *ASMHandler) TaskProfile(c *gin.Context) {
	result, err := h.service.GetTaskProfile(c.Request.Context(), c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *ASMHandler) TaskOptions(c *gin.Context) {
	result, err := h.service.ListTaskOptions(c.Request.Context(), c.Param("id"), asm.TaskOptionFilter{
		Kind: c.Query("kind"), Query: c.Query("query"), ID: c.Query("option_id"),
		Page: asmQueryInt(c, "page", 1), PageSize: asmQueryInt(c, "page_size", 100),
	})
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *ASMHandler) CreateTask(c *gin.Context) {
	var req asmTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid task parameters: " + err.Error()})
		return
	}
	scopeProjectID := strings.TrimSpace(req.ProjectID)
	if scopeProjectID == "" && req.AgentTrigger != nil && req.AgentTrigger.Enabled {
		scopeProjectID = strings.TrimSpace(req.AgentTrigger.ProjectID)
	}
	if scopeProjectID != "" && h.db != nil {
		if session, ok := security.CurrentSession(c); ok {
			if !session.Permissions["project:read"] || !h.db.UserCanAccessResource(session.UserID, session.ScopeFor("project:read"), "project", scopeProjectID) {
				c.JSON(http.StatusForbidden, gin.H{"error": "You do not have permission to access the selected project"})
				return
			}
		}
		if err := asm.ValidateProjectTargetScope(h.db, scopeProjectID, req.Target); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	if err := h.validateTaskAgentTrigger(c, req.AgentTrigger); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	resourceID := strings.TrimSpace(c.Param("id"))
	creationSource := "task_center"
	if req.AgentTrigger != nil && req.AgentTrigger.Enabled {
		creationSource = "task_center_auto_agent"
	}
	ownerUserID := ""
	if session, ok := security.CurrentSession(c); ok {
		ownerUserID = session.UserID
	}
	result, err := h.service.CreateTask(c.Request.Context(), resourceID, asm.TaskRequest{
		Name: req.Name, Target: req.Target, Options: req.Options,
		ProjectID: scopeProjectID, AutoIngest: req.AutoIngest,
		CreationSource: creationSource, OwnerUserID: ownerUserID,
	})
	if err != nil {
		if h.audit != nil {
			h.audit.Record(c, audit.Entry{Category: "asm", Action: "create_task", Result: "failure", ResourceType: "asm_resource", ResourceID: resourceID, Message: "failed to create ASM task manually", Detail: map[string]interface{}{"error": err.Error()}})
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	if req.AgentTrigger != nil && req.AgentTrigger.Enabled {
		result, err = h.provisionTaskCenterAgent(c, resourceID, req, result)
		if err != nil {
			h.logger.Error("ASM task created, but failed to configure automatic Agent", zap.String("resource_id", resourceID), zap.Error(err))
			object := asmTaskResultObject(result)
			object["agent_continuation"] = map[string]interface{}{
				"status": "failed", "trigger_source": "task_center", "message": err.Error(),
			}
			result = object
		}
	}
	if h.audit != nil {
		h.audit.Record(c, audit.Entry{Category: "asm", Action: "create_task", Result: "success", ResourceType: "asm_resource", ResourceID: resourceID, Message: "Created task from ASM task center", Detail: map[string]interface{}{"name": req.Name, "target": req.Target, "project_id": scopeProjectID}})
	}
	c.JSON(http.StatusCreated, result)
}

func asmTaskResultObject(value interface{}) map[string]interface{} {
	if object, ok := value.(map[string]interface{}); ok {
		return object
	}
	raw, _ := json.Marshal(value)
	object := map[string]interface{}{}
	_ = json.Unmarshal(raw, &object)
	return object
}

func (h *ASMHandler) validateTaskAgentTrigger(c *gin.Context, trigger *asmTaskAgentTriggerRequest) error {
	if trigger == nil || !trigger.Enabled {
		return nil
	}
	if h.db == nil || h.agentHandler == nil {
		return fmt.Errorf("The Agent auto-analysis service is not ready yet")
	}
	session, ok := security.CurrentSession(c)
	if !ok || strings.TrimSpace(session.UserID) == "" {
		return fmt.Errorf("You must be signed in to configure Agent auto-analysis")
	}
	for _, permission := range []string{"agent:execute", "chat:read", "chat:write"} {
		if !session.Permissions[permission] {
			return fmt.Errorf("The current user lacks the %s permission", permission)
		}
	}
	projectID := strings.TrimSpace(trigger.ProjectID)
	if projectID != "" && (!session.Permissions["project:read"] || !h.db.UserCanAccessResource(session.UserID, session.ScopeFor("project:read"), "project", projectID)) {
		return fmt.Errorf("You do not have permission to create an Agent conversation in the selected project")
	}
	mode := config.NormalizeAgentMode(trigger.AgentMode)
	switch mode {
	case "single":
	case "deep", "plan_execute", "supervisor":
		if h.agentHandler.config == nil || !h.agentHandler.config.MultiAgent.Enabled {
			return fmt.Errorf("Multi-agent mode is not enabled on this system; mode %s cannot be used", mode)
		}
	default:
		return fmt.Errorf("unsupported Agent mode: %s", trigger.AgentMode)
	}
	role := strings.TrimSpace(trigger.RoleName)
	if role != "" && role != "Default" {
		if h.agentHandler.config == nil || h.agentHandler.config.Roles == nil {
			return fmt.Errorf("role %s does not exist", role)
		}
		cfg, exists := h.agentHandler.config.Roles[role]
		if !exists || !cfg.Enabled {
			return fmt.Errorf("role %s does not exist or is not enabled", role)
		}
	}
	reviewMode := strings.ToLower(strings.TrimSpace(trigger.ReviewMode))
	if reviewMode == "" {
		reviewMode = "off"
	}
	if reviewMode != "off" && reviewMode != "approval" && reviewMode != "review_edit" {
		return fmt.Errorf("unsupported review mode: %s", reviewMode)
	}
	reviewer := strings.ToLower(strings.TrimSpace(trigger.Reviewer))
	if reviewer == "" {
		reviewer = "human"
	}
	if reviewer != "human" && reviewer != "audit_agent" {
		return fmt.Errorf("unsupported reviewer: %s", reviewer)
	}
	if trigger.TimeoutSeconds < 0 || trigger.TimeoutSeconds > 86400 {
		return fmt.Errorf("Approval timeout must be between 0 and 86400 seconds")
	}
	if len([]rune(strings.TrimSpace(trigger.Prompt))) > 8000 {
		return fmt.Errorf("Agent prompt cannot exceed 8000 characters")
	}
	return nil
}

func (h *ASMHandler) provisionTaskCenterAgent(c *gin.Context, resourceID string, req asmTaskRequest, result interface{}) (interface{}, error) {
	trigger := req.AgentTrigger
	session, ok := security.CurrentSession(c)
	if trigger == nil || !trigger.Enabled || !ok {
		return result, nil
	}
	mode := config.NormalizeAgentMode(trigger.AgentMode)
	role := strings.TrimSpace(trigger.RoleName)
	if role == "" {
		role = "Default"
	}
	titleSource := strings.TrimSpace(req.Name)
	if titleSource == "" {
		titleSource = strings.TrimSpace(req.Target)
	}
	projectID := strings.TrimSpace(trigger.ProjectID)
	if projectID == "" {
		projectID = strings.TrimSpace(req.ProjectID)
	}
	meta := audit.ConversationCreateMeta("asm_task_center_auto_agent")
	meta.ProjectID = projectID
	meta.RoleName = role
	meta.AgentMode = mode
	meta.ClientIP = c.ClientIP()
	conv, err := h.db.CreateConversation(safeTruncateString("ASM auto-analysis · "+titleSource, 100), meta)
	if err != nil {
		return result, fmt.Errorf("failed to create auto-analysis conversation: %w", err)
	}
	cleanup := func() {
		_, _ = h.db.Exec("DELETE FROM hitl_conversation_configs WHERE conversation_id = ?", conv.ID)
		_ = h.db.DeleteConversation(conv.ID)
	}
	if err = h.db.SetResourceOwner("conversation", conv.ID, session.UserID); err != nil {
		cleanup()
		return result, fmt.Errorf("failed to set owner of auto-analysis conversation: %w", err)
	}
	if err = h.db.AssignResourceToUser(session.UserID, "conversation", conv.ID); err != nil {
		cleanup()
		return result, fmt.Errorf("failed to authorize auto-analysis conversation: %w", err)
	}
	reviewMode := strings.ToLower(strings.TrimSpace(trigger.ReviewMode))
	if reviewMode == "" {
		reviewMode = "off"
	}
	reviewer := strings.ToLower(strings.TrimSpace(trigger.Reviewer))
	if reviewer == "" {
		reviewer = "human"
	}
	if h.agentHandler.hitlManager != nil {
		hitl := &HITLRequest{
			Enabled: reviewMode != "off", Mode: reviewMode, Reviewer: reviewer,
			TimeoutSeconds: trigger.TimeoutSeconds, SensitiveTools: []string{},
		}
		if err = h.agentHandler.hitlManager.SaveConversationConfig(conv.ID, hitl); err != nil {
			cleanup()
			return result, fmt.Errorf("failed to save auto-analysis review settings: %w", err)
		}
	}
	linked, err := h.service.AttachManualAgentContinuation(resourceID, result, asm.ManualAgentContinuationInput{
		ConversationID: conv.ID, OwnerUserID: session.UserID, Prompt: trigger.Prompt,
	})
	if err != nil {
		cleanup()
		return result, fmt.Errorf("failed to create Agent continuation: %w", err)
	}
	return linked, nil
}

func (h *ASMHandler) CreateTemplate(c *gin.Context) {
	var req asmTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid template parameters: " + err.Error()})
		return
	}
	resourceID := strings.TrimSpace(c.Param("id"))
	result, err := h.service.CreateTemplate(c.Request.Context(), resourceID, asm.TemplateRequest{
		Name: req.Name, PresetID: req.PresetID, BaseTemplateID: req.BaseTemplateID, Options: req.Options,
	})
	if err != nil {
		if h.audit != nil {
			h.audit.Record(c, audit.Entry{Category: "asm", Action: "create_template", Result: "failure", ResourceType: "asm_resource", ResourceID: resourceID, Message: "failed to create ASM scan template", Detail: map[string]interface{}{"name": req.Name, "preset_id": req.PresetID, "error": err.Error()}})
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	if h.audit != nil {
		h.audit.Record(c, audit.Entry{Category: "asm", Action: "create_template", Result: "success", ResourceType: "asm_resource", ResourceID: resourceID, Message: "Created ASM scan template", Detail: map[string]interface{}{"name": req.Name, "preset_id": req.PresetID, "base_template_id": req.BaseTemplateID}})
	}
	c.JSON(http.StatusCreated, result)
}

func asmQueryInt(c *gin.Context, key string, fallback int) int {
	value, err := strconv.Atoi(strings.TrimSpace(c.Query(key)))
	if err != nil || value < 1 {
		return fallback
	}
	return value
}

func (h *ASMHandler) ListTaskHistory(c *gin.Context) {
	page, err := h.service.ListTaskHistory(asm.TaskHistoryFilter{
		Provider: c.Query("provider"), ResourceID: c.Query("resource_id"),
		ProjectID: c.Query("project_id"),
		Status:    c.Query("status"), Query: c.Query("query"),
		Page: asmQueryInt(c, "page", 1), PageSize: asmQueryInt(c, "page_size", 20),
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, page)
}

func (h *ASMHandler) ListAgentContinuations(c *gin.Context) {
	access := database.RBACListAccess{}
	if session, ok := security.CurrentSession(c); ok {
		access = database.RBACListAccess{UserID: session.UserID, Scope: session.Scope}
	}
	statuses := make([]string, 0)
	for _, value := range strings.Split(c.Query("status"), ",") {
		if status := strings.TrimSpace(value); status != "" {
			statuses = append(statuses, status)
		}
	}
	page, err := h.service.ListAgentContinuations(asm.AgentContinuationHistoryFilter{
		Statuses: statuses, Query: c.Query("query"),
		Page: asmQueryInt(c, "page", 1), PageSize: asmQueryInt(c, "page_size", 50), Access: access,
	})
	if err != nil {
		h.logger.Error("failed to list ASM Agent continuation statuses", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, page)
}

func (h *ASMHandler) GetTaskHistory(c *gin.Context) {
	item, err := h.service.GetTaskHistory(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *ASMHandler) SyncTaskHistory(c *gin.Context) {
	item, err := h.service.SyncTaskHistory(c.Request.Context(), c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error(), "task": item})
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *ASMHandler) StopTaskHistory(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	item, err := h.service.StopTaskHistory(c.Request.Context(), id)
	if err != nil {
		if h.audit != nil {
			h.audit.Record(c, audit.Entry{Category: "asm", Action: "stop_task", Result: "failure", ResourceType: "asm_task", ResourceID: id, Message: "failed to stop ASM task", Detail: map[string]interface{}{"error": err.Error()}})
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error(), "task": item})
		return
	}
	if h.audit != nil {
		h.audit.Record(c, audit.Entry{Category: "asm", Action: "stop_task", Result: "success", ResourceType: "asm_task", ResourceID: id, Message: "Stopped task from ASM task center"})
	}
	c.JSON(http.StatusOK, item)
}

func (h *ASMHandler) TaskHistoryResults(c *gin.Context) {
	result, err := h.service.ListTaskHistoryResults(c.Request.Context(), c.Param("id"), asm.AssetFilter{
		Type: c.Query("asset_type"), Query: c.Query("query"),
		Page: asmQueryInt(c, "page", 1), PageSize: asmQueryInt(c, "page_size", 50),
	})
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *ASMHandler) TaskHistoryResultDetail(c *gin.Context) {
	result, err := h.service.GetTaskHistoryResultDetail(c.Request.Context(), c.Param("id"), asm.AssetDetailFilter{
		Type: c.Query("asset_type"), Key: c.Query("key"),
	})
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *ASMHandler) SyncTaskResults(c *gin.Context) {
	result, err := h.service.RequestTaskResultsSync(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusAccepted, result)
}

func (h *ASMHandler) SyncTaskScreenshots(c *gin.Context) {
	result, err := h.service.SyncTaskScreenshots(c.Request.Context(), c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error(), "result": result})
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *ASMHandler) ScreenshotContent(c *gin.Context) {
	item, err := h.service.GetScreenshotFile(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.Header("Content-Type", item.ContentType)
	c.Header("Content-Disposition", "inline")
	c.Header("Cache-Control", "private, max-age=3600")
	c.Header("X-Content-Type-Options", "nosniff")
	c.File(item.FilePath)
}

func (h *ASMHandler) ImportTaskAssets(c *gin.Context) {
	var req asmImportAssetsRequest
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid asset import request: " + err.Error()})
			return
		}
	}
	projectID := strings.TrimSpace(req.ProjectID)
	owner, allowGlobal := "", false
	if session, ok := security.CurrentSession(c); ok {
		owner = session.UserID
		allowGlobal = session.ScopeFor("asset:write") == database.RBACScopeAll
		if projectID != "" && h.db != nil && !h.db.UserCanAccessResource(session.UserID, session.ScopeFor("asset:write"), "project", projectID) {
			c.JSON(http.StatusForbidden, gin.H{"error": "You do not have permission to import assets into the selected project"})
			return
		}
	}
	taskID := strings.TrimSpace(c.Param("id"))
	result, err := h.service.ImportTaskAssets(c.Request.Context(), asm.ImportTaskAssetsRequest{
		TaskID:           taskID,
		ProjectID:        projectID,
		CollectionName:   req.CollectionName,
		CreateCollection: req.CreateCollection,
		AssetTypes:       req.AssetTypes,
		ItemKeys:         req.ItemKeys,
		OwnerUserID:      owner,
		AllowGlobal:      allowGlobal,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if h.audit != nil {
		h.audit.Record(c, audit.Entry{Category: "asm", Action: "import_assets", Result: "success", ResourceType: "asm_task", ResourceID: taskID, Message: "Imported unified asset library from ASM task", Detail: map[string]interface{}{"project_id": projectID, "created": result.Created, "updated": result.Updated}})
	}
	c.JSON(http.StatusOK, result)
}

func (h *ASMHandler) ImportTaskVulnerabilities(c *gin.Context) {
	var req asmImportVulnerabilitiesRequest
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid vulnerability import request: " + err.Error()})
			return
		}
	}
	projectID := strings.TrimSpace(req.ProjectID)
	owner := ""
	if session, ok := security.CurrentSession(c); ok {
		owner = session.UserID
		if projectID != "" && h.db != nil && !h.db.UserCanAccessResource(session.UserID, session.ScopeFor("vulnerability:write"), "project", projectID) {
			c.JSON(http.StatusForbidden, gin.H{"error": "You do not have permission to import vulnerabilities into the selected project"})
			return
		}
	}
	taskID := strings.TrimSpace(c.Param("id"))
	result, err := h.service.ImportTaskVulnerabilities(c.Request.Context(), asm.ImportTaskVulnerabilitiesRequest{
		TaskID:           taskID,
		ProjectID:        projectID,
		ResultTypes:      req.ResultTypes,
		ItemKeys:         req.ItemKeys,
		MinSeverity:      req.MinSeverity,
		IncludeExposures: req.IncludeExposures,
		OwnerUserID:      owner,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if h.audit != nil {
		h.audit.Record(c, audit.Entry{Category: "asm", Action: "import_vulnerabilities", Result: "success", ResourceType: "asm_task", ResourceID: taskID, Message: "Imported vulnerability management data from ASM task", Detail: map[string]interface{}{"project_id": projectID, "created": result.Created, "skipped_duplicate": result.SkippedDuplicate}})
	}
	c.JSON(http.StatusOK, result)
}

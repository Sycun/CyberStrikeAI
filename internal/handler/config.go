package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"cyberstrike-ai/internal/agents"
	"cyberstrike-ai/internal/audit"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/knowledge"
	"cyberstrike-ai/internal/llm"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/mcp/builtin"
	"cyberstrike-ai/internal/modelmeta"
	"cyberstrike-ai/internal/openai"
	"cyberstrike-ai/internal/security"
	"cyberstrike-ai/internal/toolguard"
	"cyberstrike-ai/internal/typesafe"
	"cyberstrike-ai/internal/websearch"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gopkg.in/yaml.v3"
)

// KnowledgeToolRegistrar is the knowledge base tool registrar interface
type KnowledgeToolRegistrar func() error

// VulnerabilityToolRegistrar is the vulnerability tool registrar interface
type VulnerabilityToolRegistrar func() error

// WebshellToolRegistrar is the WebShell tool registrar interface (re-registered on ApplyConfig)
type WebshellToolRegistrar func() error

// SkillsToolRegistrar is the Skills tool registrar interface
type SkillsToolRegistrar func() error

// BatchTaskToolRegistrar is the batch task MCP tool registrar (re-registered on ApplyConfig)
type BatchTaskToolRegistrar func() error

// ASMToolRegistrar is the ASM MCP tool registrar (re-registered on ApplyConfig)
type ASMToolRegistrar func() error

// C2ToolRegistrar is the C2 MCP tool registrar (called after ClearTools during ApplyConfig)
type C2ToolRegistrar func() error

// C2Runtime starts or stops the C2 subsystem according to configuration during ApplyConfig (implemented by internal/app.App)
type C2Runtime interface {
	ReconcileC2AfterConfigApply() error
}

// RetrieverUpdater is the retriever update interface
type RetrieverUpdater interface {
	UpdateConfig(config *knowledge.RetrievalConfig)
}

// KnowledgeInitializer is the knowledge base initializer interface
type KnowledgeInitializer func() (*KnowledgeHandler, error)

// AppUpdater is the app update interface (used to update knowledge base components in the app)
type AppUpdater interface {
	UpdateKnowledgeComponents(handler *KnowledgeHandler, manager interface{}, retriever interface{}, indexer interface{})
}

// RobotRestarter restarts robot connections (used to restart DingTalk/Lark long connections after configuration is applied)
type RobotRestarter interface {
	RestartRobotConnections()
}

// ConfigHandler is the configuration handler
type ConfigHandler struct {
	operations                 *OperationsHandler
	webSearch                  *websearch.Service
	configPath                 string
	config                     *config.Config
	mcpServer                  *mcp.Server
	executor                   *security.Executor
	agent                      AgentUpdater               // Agent interface, used to update agent configuration
	attackChainHandler         AttackChainUpdater         // Attack chain handler interface, used to update configuration
	externalMCPMgr             *mcp.ExternalMCPManager    // External MCP manager
	knowledgeToolRegistrar     KnowledgeToolRegistrar     // Knowledge base tool registrar (optional)
	vulnerabilityToolRegistrar VulnerabilityToolRegistrar // Vulnerability tool registrar (optional)
	webshellToolRegistrar      WebshellToolRegistrar      // WebShell tool registrar (optional)
	skillsToolRegistrar        SkillsToolRegistrar        // Skills tool registrar (optional)
	batchTaskToolRegistrar     BatchTaskToolRegistrar     // Batch task MCP tools (optional)
	asmToolRegistrar           ASMToolRegistrar           // ASM MCP tools (optional)
	c2ToolRegistrar            C2ToolRegistrar            // C2 MCP tools (optional)
	c2Runtime                  C2Runtime                  // C2 start/stop control (optional)
	retrieverUpdater           RetrieverUpdater           // Retriever updater (optional)
	knowledgeInitializer       KnowledgeInitializer       // Knowledge base initializer (optional)
	appUpdater                 AppUpdater                 // App updater (optional)
	robotRestarter             RobotRestarter             // Robot connection restarter (optional); restarts DingTalk/Lark on ApplyConfig
	audit                      *audit.Service
	db                         *database.DB
	logger                     *zap.Logger
	mu                         sync.RWMutex
	toolGuard                  *toolguard.Manager
	toolGuardRevision          string                    // protected by mu; advanced only after a successful save
	lastEmbeddingSnapshot      *embeddingRuntimeSnapshot // Previous applied embedding runtime configuration (used to detect changes)
}

// embeddingRuntimeSnapshot captures the effective embedding endpoint used to
// initialize the knowledge base so ApplyConfig can detect both direct
// knowledge.embedding updates and changes to the referenced/default AI channel.
type embeddingRuntimeSnapshot struct {
	ChannelID string
	Provider  string
	Model     string
	BaseURL   string
	APIKey    string
	Headers   string
}

func resolveEmbeddingRuntimeSnapshot(cfg *config.Config) *embeddingRuntimeSnapshot {
	if cfg == nil || !cfg.Knowledge.Enabled {
		return nil
	}
	emb := cfg.Knowledge.Embedding
	snap := &embeddingRuntimeSnapshot{
		ChannelID: strings.TrimSpace(emb.ChannelID),
		Provider:  strings.TrimSpace(emb.Provider),
		Model:     strings.TrimSpace(emb.Model),
		BaseURL:   strings.TrimSpace(emb.BaseURL),
		APIKey:    strings.TrimSpace(emb.APIKey),
	}
	if eff, ok := cfg.EmbeddingOpenAIConfig(); ok {
		snap.Provider = strings.TrimSpace(eff.Provider)
		snap.Model = strings.TrimSpace(eff.Model)
		snap.BaseURL = strings.TrimSpace(eff.BaseURL)
		snap.APIKey = strings.TrimSpace(eff.APIKey)
		if len(eff.Headers) > 0 {
			if raw, err := json.Marshal(eff.Headers); err == nil {
				snap.Headers = string(raw)
			}
		}
	}
	return snap
}

func embeddingRuntimeSnapshotEqual(a, b *embeddingRuntimeSnapshot) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (h *ConfigHandler) SetDB(db *database.DB) {
	h.db = db
}

func (h *ConfigHandler) validateRobotServiceAccounts(robots config.RobotsConfig) error {
	if h.db == nil {
		return fmt.Errorf("RBAC service unavailable; cannot validate robot service accounts")
	}
	for platform, userID := range robots.ServiceAccountUserIDs() {
		user, err := h.db.GetRBACUserByID(userID)
		if err != nil {
			return fmt.Errorf("The user referenced by robots.%s.auth.service_user_id does not exist", platform)
		}
		if !user.Enabled {
			return fmt.Errorf("The user referenced by robots.%s.auth.service_user_id is disabled", platform)
		}
	}
	return nil
}

// AttackChainUpdater is the attack chain handler update interface
type AttackChainUpdater interface {
	UpdateConfig(cfg *config.OpenAIConfig)
}

// AgentUpdater is the agent update interface
type AgentUpdater interface {
	UpdateConfig(cfg *config.OpenAIConfig)
	UpdateMaxIterations(maxIterations int)
	UpdateToolDescriptionMode(mode string)
}

// NewConfigHandler creates a new configuration handler
func NewConfigHandler(configPath string, cfg *config.Config, mcpServer *mcp.Server, executor *security.Executor, agent AgentUpdater, attackChainHandler AttackChainUpdater, externalMCPMgr *mcp.ExternalMCPManager, logger *zap.Logger) *ConfigHandler {
	// Save the initial effective embedding runtime configuration (if the knowledge base is enabled)
	lastEmbeddingSnapshot := resolveEmbeddingRuntimeSnapshot(cfg)
	search := websearch.New(cfg.WebSearch)
	search.Register(mcpServer)
	return &ConfigHandler{
		webSearch:             search,
		configPath:            configPath,
		config:                cfg,
		mcpServer:             mcpServer,
		executor:              executor,
		agent:                 agent,
		attackChainHandler:    attackChainHandler,
		externalMCPMgr:        externalMCPMgr,
		logger:                logger,
		lastEmbeddingSnapshot: lastEmbeddingSnapshot,
	}
}

// SetKnowledgeToolRegistrar sets the knowledge base tool registrar
func (h *ConfigHandler) SetKnowledgeToolRegistrar(registrar KnowledgeToolRegistrar) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.knowledgeToolRegistrar = registrar
}

// SetVulnerabilityToolRegistrar sets the vulnerability tool registrar
func (h *ConfigHandler) SetVulnerabilityToolRegistrar(registrar VulnerabilityToolRegistrar) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.vulnerabilityToolRegistrar = registrar
}

// SetWebshellToolRegistrar sets the WebShell tool registrar
func (h *ConfigHandler) SetWebshellToolRegistrar(registrar WebshellToolRegistrar) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.webshellToolRegistrar = registrar
}

// SetSkillsToolRegistrar sets the Skills tool registrar
func (h *ConfigHandler) SetSkillsToolRegistrar(registrar SkillsToolRegistrar) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.skillsToolRegistrar = registrar
}

// SetBatchTaskToolRegistrar sets the batch task MCP tool registrar
func (h *ConfigHandler) SetBatchTaskToolRegistrar(registrar BatchTaskToolRegistrar) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.batchTaskToolRegistrar = registrar
}

// SetASMToolRegistrar sets the ASM MCP tool registrar
func (h *ConfigHandler) SetASMToolRegistrar(registrar ASMToolRegistrar) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asmToolRegistrar = registrar
}

// SetC2ToolRegistrar sets the C2 MCP tool registrar
func (h *ConfigHandler) SetC2ToolRegistrar(registrar C2ToolRegistrar) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.c2ToolRegistrar = registrar
}

// SetC2Runtime sets the C2 runtime (started/stopped on Apply)
func (h *ConfigHandler) SetC2Runtime(rt C2Runtime) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.c2Runtime = rt
}

// SetRetrieverUpdater sets the retriever updater
func (h *ConfigHandler) SetRetrieverUpdater(updater RetrieverUpdater) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.retrieverUpdater = updater
}

// SetKnowledgeInitializer sets the knowledge base initializer
func (h *ConfigHandler) SetKnowledgeInitializer(initializer KnowledgeInitializer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.knowledgeInitializer = initializer
}

// SetAppUpdater sets the app updater
func (h *ConfigHandler) SetAppUpdater(updater AppUpdater) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.appUpdater = updater
}

// SetRobotRestarter sets the robot connection restarter (used to restart DingTalk/Lark long connections during ApplyConfig)
func (h *ConfigHandler) SetRobotRestarter(restarter RobotRestarter) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.robotRestarter = restarter
}

// SetAudit wires platform audit logging.
func (h *ConfigHandler) SetAudit(s *audit.Service) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.audit = s
}

// ApplyWechatRobotBinding writes the configuration after a WeChat iLink QR-code binding succeeds and restarts robot connections
func (h *ConfigHandler) ApplyWechatRobotBinding(wc config.RobotWechatConfig) error {
	h.mu.Lock()
	wc.Enabled = true
	h.config.Robots.Wechat = wc
	h.mu.Unlock()
	if err := h.saveConfig(); err != nil {
		return err
	}
	if h.robotRestarter != nil {
		h.robotRestarter.RestartRobotConnections()
	}
	h.logger.Info("WeChat robot binding saved",
		zap.String("ilink_bot_id", wc.ILinkBotID),
		zap.Bool("enabled", wc.Enabled),
	)
	return nil
}

// GetConfigResponse is the get-config response
type GetConfigResponse struct {
	Proxy        config.ProxyConfig        `json:"proxy"`
	AgentRuntime config.AgentRuntimeConfig `json:"agent_runtime"`
	AI           config.AIConfig           `json:"ai"`
	OpenAI       config.OpenAIConfig       `json:"openai"`
	Vision       config.VisionConfig       `json:"vision"`
	FOFA         config.FofaConfig         `json:"fofa"`
	ZoomEye      config.SpaceSearchConfig  `json:"zoomeye"`
	Quake        config.SpaceSearchConfig  `json:"quake"`
	Shodan       config.SpaceSearchConfig  `json:"shodan"`
	MCP          config.MCPConfig          `json:"mcp"`
	Tools        []ToolConfigInfo          `json:"tools"`
	Agent        config.AgentConfig        `json:"agent"`
	Hitl         config.HitlConfig         `json:"hitl,omitempty"`
	Knowledge    config.KnowledgeConfig    `json:"knowledge"`
	Robots       config.RobotsConfig       `json:"robots,omitempty"`
	MultiAgent   config.MultiAgentPublic   `json:"multi_agent,omitempty"`
	C2           config.C2Public           `json:"c2"`

	ContextWindowDefaults map[string]int  `json:"context_window_defaults,omitempty"`
	ImageInputDefaults    map[string]bool `json:"image_input_defaults,omitempty"`
}

// ToolConfigInfo holds tool configuration information
type ToolConfigInfo struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Enabled     bool                   `json:"enabled"`
	IsExternal  bool                   `json:"is_external,omitempty"`  // Whether this is an external MCP tool
	ExternalMCP string                 `json:"external_mcp,omitempty"` // External MCP name (if this is an external tool)
	RoleEnabled *bool                  `json:"role_enabled,omitempty"` // Whether this tool is enabled in the current role (nil means no role specified or all tools are used)
	InputSchema map[string]interface{} `json:"input_schema,omitempty"` // Tool parameter JSON Schema (used by the frontend to display details)
}

// GetConfig returns the current configuration
func (h *ConfigHandler) GetConfig(c *gin.Context) {
	includeToolsStr := strings.ToLower(strings.TrimSpace(c.DefaultQuery("include_tools", "1")))
	includeTools := includeToolsStr != "0" && includeToolsStr != "false" && includeToolsStr != "no"

	h.mu.RLock()
	// Only copy the in-memory configuration snapshot quickly under the read lock; avoid external MCP network probes or disk scans while holding the lock.
	var tools []ToolConfigInfo
	var mcpServer *mcp.Server
	var externalMCPMgr *mcp.ExternalMCPManager
	pickDesc := h.pickToolDescription
	if includeTools {
		configToolMap := make(map[string]bool, len(h.config.Security.Tools))
		tools = make([]ToolConfigInfo, 0, len(h.config.Security.Tools))
		for _, tool := range h.config.Security.Tools {
			configToolMap[tool.Name] = true
			tools = append(tools, ToolConfigInfo{
				Name:        tool.Name,
				Description: pickDesc(tool.ShortDescription, tool.Description),
				Enabled:     tool.Enabled,
				IsExternal:  false,
			})
		}
		mcpServer = h.mcpServer
		externalMCPMgr = h.externalMCPMgr
		if mcpServer != nil {
			for _, mcpTool := range mcpServer.GetAllTools() {
				if configToolMap[mcpTool.Name] {
					continue
				}
				tools = append(tools, ToolConfigInfo{
					Name:        mcpTool.Name,
					Description: pickDesc(mcpTool.ShortDescription, mcpTool.Description),
					Enabled:     true,
					IsExternal:  false,
				})
			}
		}
	}

	yamlSubAgents := append(h.config.MultiAgent.SubAgents[:0:0], h.config.MultiAgent.SubAgents...)
	agentsDir := strings.TrimSpace(h.config.AgentsDir)
	if agentsDir == "" {
		agentsDir = "agents"
	}
	if !filepath.IsAbs(agentsDir) {
		agentsDir = filepath.Join(filepath.Dir(h.configPath), agentsDir)
	}
	effectiveRuntime := config.EffectiveRuntimeForChannel(h.config.MultiAgent.Runtime, h.config.OpenAI)
	builtinAlwaysVisible := builtin.GetAllBuiltinTools()
	if !effectiveRuntime.ToolSearchIncludeBuiltinsEffective() {
		builtinAlwaysVisible = []string{builtin.ToolGetToolExecution, builtin.ToolWaitToolExecution, builtin.ToolCancelToolExecution}
	}
	failoverChannels := append([]string{}, h.config.MultiAgent.Runtime.ModelFailoverChannels...)
	multiPub := config.MultiAgentPublic{
		Enabled:                      h.config.MultiAgent.Enabled,
		RobotDefaultAgentMode:        config.NormalizeRobotAgentMode(h.config.MultiAgent),
		BatchUseMultiAgent:           h.config.MultiAgent.BatchUseMultiAgent,
		SubAgentCount:                len(yamlSubAgents),
		Orchestration:                config.NormalizeMultiAgentOrchestration(h.config.MultiAgent.Orchestration),
		PlanExecuteLoopMaxIterations: h.config.MultiAgent.PlanExecuteLoopMaxIterations,
		ModelRetryMaxRetries:         h.config.MultiAgent.Runtime.ModelRetryMaxRetries,
		ModelRetryMaxBackoffSec:      h.config.MultiAgent.Runtime.ModelRetryMaxBackoffSec,
		ModelFailoverChannels:        failoverChannels,
		ModelFailoverMaxRetries:      h.config.MultiAgent.Runtime.ModelFailoverMaxRetries,
		ToolSearchAlwaysVisibleTools: append([]string(nil), h.config.MultiAgent.Runtime.ToolSearchAlwaysVisibleTools...),
		ToolSearchAlwaysVisibleEffectiveTools: mergeToolNameLists(
			h.config.MultiAgent.Runtime.ToolSearchAlwaysVisibleTools,
			builtinAlwaysVisible,
		),
	}

	windowDefaults := make(map[string]int)
	imageDefaults := make(map[string]bool)
	for id, channel := range h.config.AI.Channels {
		model := channel.ToOpenAIConfig()
		if window := model.DefaultContextWindow(); window > 0 {
			windowDefaults[id] = window
		}
		model.ImageInput = ""
		if capability := model.ImageInputCapability(); capability != nil {
			imageDefaults[id] = *capability
		}
	}
	if len(h.config.AI.Channels) == 0 {
		if window := h.config.OpenAI.DefaultContextWindow(); window > 0 {
			windowDefaults[""] = window
		}
		model := h.config.OpenAI
		model.ImageInput = ""
		if capability := model.ImageInputCapability(); capability != nil {
			imageDefaults[""] = *capability
		}
	}

	respModel := GetConfigResponse{
		Proxy:        h.config.Proxy,
		AgentRuntime: h.config.AgentRuntime,
		AI:           h.config.AI,
		OpenAI:       h.config.OpenAI,
		Vision:       h.config.Vision,
		FOFA:         h.config.FOFA,
		ZoomEye:      h.config.ZoomEye,
		Quake:        h.config.Quake,
		Shodan:       h.config.Shodan,
		MCP:          h.config.MCP,
		Tools:        tools,
		Agent:        h.config.Agent,
		Hitl:         h.config.Hitl,
		Knowledge:    h.config.Knowledge,
		C2:           h.config.C2.Public(),
		Robots:       h.config.Robots,
		MultiAgent:   multiPub,

		ContextWindowDefaults: windowDefaults,
		ImageInputDefaults:    imageDefaults,
	}
	h.mu.RUnlock()

	// Perform external MCP tool reads outside the lock (bound to the request Context so disconnecting or navigating away aborts immediately) and scan the sub-agent directory.
	if includeTools && externalMCPMgr != nil {
		externalTools := h.getExternalMCPToolsWithManager(c.Request.Context(), externalMCPMgr, pickDesc)
		if len(externalTools) > 0 {
			respModel.Tools = append(respModel.Tools, externalTools...)
		}
	}
	if load, err := agents.LoadMarkdownAgentsDir(agentsDir); err == nil {
		respModel.MultiAgent.SubAgentCount = len(agents.MergeYAMLAndMarkdown(yamlSubAgents, load.SubAgents))
	}

	response, err := maskedConfigResponse(respModel)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to serialize configuration"})
		return
	}
	c.JSON(http.StatusOK, response)
}

// GetToolsResponse is the get-tools response (paginated)
type GetToolsResponse struct {
	Tools        []ToolConfigInfo `json:"tools"`
	Total        int              `json:"total"`
	TotalEnabled int              `json:"total_enabled"` // Total number of enabled tools
	Page         int              `json:"page"`
	PageSize     int              `json:"page_size"`
	TotalPages   int              `json:"total_pages"`
}

// GetTools returns the tool list (supports pagination and search)
func (h *ConfigHandler) GetTools(c *gin.Context) {
	c.Header("Cache-Control", "no-store, no-cache, must-revalidate")

	// Parse pagination parameters
	page := 1
	pageSize := 20
	if pageStr := c.Query("page"); pageStr != "" {
		if p, err := strconv.Atoi(pageStr); err == nil && p > 0 {
			page = p
		}
	}
	if pageSizeStr := c.Query("page_size"); pageSizeStr != "" {
		if ps, err := strconv.Atoi(pageSizeStr); err == nil && ps > 0 && ps <= 100 {
			pageSize = ps
		}
	}

	// Parse search parameters
	searchTerm := c.Query("search")
	searchTermLower := ""
	if searchTerm != "" {
		searchTermLower = strings.ToLower(searchTerm)
	}

	// Parse status filter: tool_filter=on|off (preferred for role dialogs, avoiding conflicts with gateway/proxy special handling of enabled)
	// For backward compatibility with the legacy enabled=true|false parameter
	var filterEnabled *bool
	toolFilter := strings.TrimSpace(strings.ToLower(c.Query("tool_filter")))
	switch toolFilter {
	case "on", "1", "true", "enabled":
		v := true
		filterEnabled = &v
	case "off", "0", "false", "disabled":
		v := false
		filterEnabled = &v
	default:
		enabledFilter := strings.TrimSpace(c.Query("enabled"))
		if enabledFilter == "true" {
			v := true
			filterEnabled = &v
		} else if enabledFilter == "false" {
			v := false
			filterEnabled = &v
		}
	}

	includeExternal := true
	if v := strings.TrimSpace(strings.ToLower(c.Query("include_external"))); v == "0" || v == "false" || v == "no" {
		includeExternal = false
	}
	refreshExternal := false
	if v := strings.TrimSpace(strings.ToLower(c.Query("refresh_external"))); v == "1" || v == "true" || v == "yes" {
		refreshExternal = true
	}

	// Filter by external MCP name (links the left-hand card on the MCP management page to the right-hand tool list)
	externalMCPFilter := strings.TrimSpace(c.Query("external_mcp"))

	// Release the lock immediately after snapshotting configuration to avoid external MCP network I/O blocking the entire configuration subsystem
	h.mu.RLock()
	securityTools := append([]config.ToolConfig(nil), h.config.Security.Tools...)
	roles := h.config.Roles
	toolDescriptionMode := h.config.Security.ToolDescriptionMode
	mcpServer := h.mcpServer
	externalMCPMgr := h.externalMCPMgr
	h.mu.RUnlock()

	pickDesc := func(shortDesc, fullDesc string) string {
		return pickToolDescriptionWithMode(toolDescriptionMode, shortDesc, fullDesc)
	}

	// Parse the role parameter to filter tools and mark enabled status
	roleName := c.Query("role")
	var roleToolsSet map[string]bool // Tool set configured for the role
	var roleUsesAllTools bool = true // Whether the role uses all tools (default role)
	if roleName != "" && roleName != "Default" && roles != nil {
		if role, exists := roles[roleName]; exists && role.Enabled {
			if len(role.Tools) > 0 {
				// The role has a configured tool list; use only these tools
				roleToolsSet = make(map[string]bool)
				for _, toolKey := range role.Tools {
					roleToolsSet[toolKey] = true
				}
				roleUsesAllTools = false
			}
		}
	}

	// Get all internal tools and apply search filtering
	configToolMap := make(map[string]bool)
	allTools := make([]ToolConfigInfo, 0, len(securityTools))
	for _, tool := range securityTools {
		configToolMap[tool.Name] = true
		toolInfo := ToolConfigInfo{
			Name:        tool.Name,
			Description: pickDesc(tool.ShortDescription, tool.Description),
			Enabled:     tool.Enabled,
			IsExternal:  false,
		}

		// Mark tool status according to role configuration
		if roleName != "" {
			if roleUsesAllTools {
				// Role uses all tools; mark enabled tools as role_enabled=true
				if tool.Enabled {
					roleEnabled := true
					toolInfo.RoleEnabled = &roleEnabled
				} else {
					roleEnabled := false
					toolInfo.RoleEnabled = &roleEnabled
				}
			} else {
				// Role has a configured tool list; check whether the tool is in the list
				// Internal tools use the tool name as the key
				if roleToolsSet[tool.Name] {
					roleEnabled := tool.Enabled // The tool must be in the role's list and enabled itself
					toolInfo.RoleEnabled = &roleEnabled
				} else {
					// Not in the role's list; mark as false
					roleEnabled := false
					toolInfo.RoleEnabled = &roleEnabled
				}
			}
		}

		// Apply search filtering when a keyword is provided
		if searchTermLower != "" {
			nameLower := strings.ToLower(toolInfo.Name)
			descLower := strings.ToLower(toolInfo.Description)
			if !strings.Contains(nameLower, searchTermLower) && !strings.Contains(descLower, searchTermLower) {
				continue // No match; skip
			}
		}

		// Status filter
		if filterEnabled != nil && toolInfo.Enabled != *filterEnabled {
			continue
		}

		allTools = append(allTools, toolInfo)
	}

	// Get all registered tools from the MCP server (including directly registered tools such as knowledge retrieval tools)
	if mcpServer != nil {
		mcpTools := mcpServer.GetAllTools()
		for _, mcpTool := range mcpTools {
			// Skip tools already present in the configuration file (to avoid duplicates)
			if configToolMap[mcpTool.Name] {
				continue
			}

			description := pickDesc(mcpTool.ShortDescription, mcpTool.Description)

			toolInfo := ToolConfigInfo{
				Name:        mcpTool.Name,
				Description: description,
				Enabled:     true,
				IsExternal:  false,
			}

			// Mark tool status according to role configuration
			if roleName != "" {
				if roleUsesAllTools {
					// Role uses all tools; directly registered tools are enabled by default
					roleEnabled := true
					toolInfo.RoleEnabled = &roleEnabled
				} else {
					// Role has a configured tool list; check whether the tool is in the list
					// Internal tools use the tool name as the key
					if roleToolsSet[mcpTool.Name] {
						roleEnabled := true // In the role's list and the tool itself is enabled
						toolInfo.RoleEnabled = &roleEnabled
					} else {
						// Not in the role's list; mark as false
						roleEnabled := false
						toolInfo.RoleEnabled = &roleEnabled
					}
				}
			}

			// Apply search filtering when a keyword is provided
			if searchTermLower != "" {
				nameLower := strings.ToLower(toolInfo.Name)
				descLower := strings.ToLower(toolInfo.Description)
				if !strings.Contains(nameLower, searchTermLower) && !strings.Contains(descLower, searchTermLower) {
					continue // No match; skip
				}
			}

			// Status filter
			if filterEnabled != nil && toolInfo.Enabled != *filterEnabled {
				continue
			}

			allTools = append(allTools, toolInfo)
		}
	}

	// Get external MCP tools (may use cache; does not hold the config lock)
	if includeExternal && externalMCPMgr != nil {
		if refreshExternal {
			externalMCPMgr.InvalidateAllToolCaches()
		}
		ctx := context.Background()
		externalTools := h.getExternalMCPToolsWithManager(ctx, externalMCPMgr, pickDesc)

		// Apply search filtering and role configuration
		for _, toolInfo := range externalTools {
			// Search filter
			if searchTermLower != "" {
				nameLower := strings.ToLower(toolInfo.Name)
				descLower := strings.ToLower(toolInfo.Description)
				if !strings.Contains(nameLower, searchTermLower) && !strings.Contains(descLower, searchTermLower) {
					continue // No match; skip
				}
			}

			// Mark tool status according to role configuration
			if roleName != "" {
				if roleUsesAllTools {
					// Role uses all tools; mark enabled tools as role_enabled=true
					roleEnabled := toolInfo.Enabled
					toolInfo.RoleEnabled = &roleEnabled
				} else {
					// Role has a configured tool list; check whether the tool is in the list
					// External tools use the "mcpName::toolName" format as the key
					externalToolKey := fmt.Sprintf("%s::%s", toolInfo.ExternalMCP, toolInfo.Name)
					if roleToolsSet[externalToolKey] {
						roleEnabled := toolInfo.Enabled // The tool must be in the role's list and enabled itself
						toolInfo.RoleEnabled = &roleEnabled
					} else {
						// Not in the role's list; mark as false
						roleEnabled := false
						toolInfo.RoleEnabled = &roleEnabled
					}
				}
			}

			// Status filter
			if filterEnabled != nil && toolInfo.Enabled != *filterEnabled {
				continue
			}

			allTools = append(allTools, toolInfo)
		}
	}

	// If the role has a configured tool list, filter tools (keep only tools in the list, but retain other tools and mark them disabled)
	// Note: we do not filter tools out directly here; we keep all tools and mark their status via the role_enabled field
	// This lets the frontend show all tools and mark which ones are available in the current role

	if externalMCPFilter != "" {
		filtered := make([]ToolConfigInfo, 0)
		for _, tool := range allTools {
			if tool.IsExternal && tool.ExternalMCP == externalMCPFilter {
				filtered = append(filtered, tool)
			}
		}
		allTools = filtered
	}

	// Sort uniformly by name before pagination, avoiding identical first pages for "All" and "Enabled only" caused by configuration file ordering
	sort.SliceStable(allTools, func(i, j int) bool {
		key := func(t ToolConfigInfo) string {
			if t.IsExternal && t.ExternalMCP != "" {
				return strings.ToLower(t.ExternalMCP + "::" + t.Name)
			}
			return strings.ToLower(t.Name)
		}
		return key(allTools[i]) < key(allTools[j])
	})

	total := len(allTools)
	// Count enabled tools (enabled tools in the role)
	totalEnabled := 0
	for _, tool := range allTools {
		if tool.RoleEnabled != nil && *tool.RoleEnabled {
			totalEnabled++
		} else if tool.RoleEnabled == nil && tool.Enabled {
			// If no role is specified, count all enabled tools
			totalEnabled++
		}
	}

	totalPages := (total + pageSize - 1) / pageSize
	if totalPages == 0 {
		totalPages = 1
	}

	// Calculate pagination range
	offset := (page - 1) * pageSize
	end := offset + pageSize
	if end > total {
		end = total
	}

	var tools []ToolConfigInfo
	if offset < total {
		tools = allTools[offset:end]
	} else {
		tools = []ToolConfigInfo{}
	}

	c.JSON(http.StatusOK, GetToolsResponse{
		Tools:        tools,
		Total:        total,
		TotalEnabled: totalEnabled,
		Page:         page,
		PageSize:     pageSize,
		TotalPages:   totalPages,
	})
}

// UpdateConfigRequest is the update-config request
type UpdateConfigRequest struct {
	Proxy          *config.ProxyConfig         `json:"proxy,omitempty"`
	AgentRuntime   *AgentRuntimeUpdate         `json:"agent_runtime,omitempty"`
	AI             *config.AIConfig            `json:"ai,omitempty"`
	AIChannel      *AIChannelUpdate            `json:"ai_channel,omitempty"`
	OpenAI         *config.OpenAIConfig        `json:"openai,omitempty"`
	Vision         *config.VisionConfig        `json:"vision,omitempty"`
	FOFA           *config.FofaConfig          `json:"fofa,omitempty"`
	ZoomEye        *config.SpaceSearchConfig   `json:"zoomeye,omitempty"`
	Quake          *config.SpaceSearchConfig   `json:"quake,omitempty"`
	Shodan         *config.SpaceSearchConfig   `json:"shodan,omitempty"`
	MCP            *config.MCPConfig           `json:"mcp,omitempty"`
	Tools          []ToolEnableStatus          `json:"tools,omitempty"`
	Agent          *AgentConfigUpdate          `json:"agent,omitempty"`
	Hitl           *config.HitlConfig          `json:"hitl,omitempty"`
	HitlAuditModel *HitlAuditModelUpdate       `json:"hitl_audit_model,omitempty"`
	Knowledge      *config.KnowledgeConfig     `json:"knowledge,omitempty"`
	Robots         *config.RobotsConfig        `json:"robots,omitempty"`
	MultiAgent     *config.MultiAgentAPIUpdate `json:"multi_agent,omitempty"`
	C2             *config.C2APIUpdate         `json:"c2,omitempty"`
	Storage        *config.StorageConfig       `json:"storage,omitempty"`
}

// AgentConfigUpdate is the agent section for PATCH /api/config: only fields present in the JSON (non-nil pointers) overwrite the in-memory configuration.
// This avoids the legacy full-struct replacement of *AgentConfig overwriting omitted integer fields with zero after deserialization (for example, tool_timeout_minutes becoming 0).
type AgentConfigUpdate struct {
	MaxIterations                      *int    `json:"max_iterations,omitempty"`
	ToolTimeoutMinutes                 *int    `json:"tool_timeout_minutes,omitempty"`
	ToolWaitTimeoutSeconds             *int    `json:"tool_wait_timeout_seconds,omitempty"`
	ExternalMCPMaxConcurrentPerServer  *int    `json:"external_mcp_max_concurrent_per_server,omitempty"`
	ExternalMCPMaxConcurrentTotal      *int    `json:"external_mcp_max_concurrent_total,omitempty"`
	ExternalMCPCircuitFailureThreshold *int    `json:"external_mcp_circuit_failure_threshold,omitempty"`
	ExternalMCPCircuitCooldownSeconds  *int    `json:"external_mcp_circuit_cooldown_seconds,omitempty"`
	SystemPromptPath                   *string `json:"system_prompt_path,omitempty"`
}

func applyAgentConfigUpdate(dst *config.AgentConfig, src *AgentConfigUpdate) {
	if dst == nil || src == nil {
		return
	}
	if src.MaxIterations != nil {
		dst.MaxIterations = *src.MaxIterations
	}
	if src.ToolTimeoutMinutes != nil {
		dst.ToolTimeoutMinutes = *src.ToolTimeoutMinutes
	}
	if src.ToolWaitTimeoutSeconds != nil {
		dst.ToolWaitTimeoutSeconds = *src.ToolWaitTimeoutSeconds
	}
	if src.ExternalMCPMaxConcurrentPerServer != nil {
		dst.ExternalMCPMaxConcurrentPerServer = *src.ExternalMCPMaxConcurrentPerServer
	}
	if src.ExternalMCPMaxConcurrentTotal != nil {
		dst.ExternalMCPMaxConcurrentTotal = *src.ExternalMCPMaxConcurrentTotal
	}
	if src.ExternalMCPCircuitFailureThreshold != nil {
		dst.ExternalMCPCircuitFailureThreshold = *src.ExternalMCPCircuitFailureThreshold
	}
	if src.ExternalMCPCircuitCooldownSeconds != nil {
		dst.ExternalMCPCircuitCooldownSeconds = *src.ExternalMCPCircuitCooldownSeconds
	}
	if src.SystemPromptPath != nil {
		dst.SystemPromptPath = *src.SystemPromptPath
	}
}

// ToolEnableStatus represents a tool's enabled status
type ToolEnableStatus struct {
	Name        string `json:"name"`
	Enabled     bool   `json:"enabled"`
	IsExternal  bool   `json:"is_external,omitempty"`  // Whether this is an external MCP tool
	ExternalMCP string `json:"external_mcp,omitempty"` // External MCP name (if this is an external tool)
}

// UpdateConfig updates configuration
func (h *ConfigHandler) UpdateConfig(c *gin.Context) {
	var req UpdateConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request parameters: " + err.Error()})
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	channelUpdate := req.AIChannel != nil
	if channelUpdate {
		if req.AI != nil || req.OpenAI != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "ai_channel cannot be updated together with ai or openai"})
			return
		}
		ai, err := req.AIChannel.merge(h.config)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		req.AI, req.AIChannel = ai, nil
	}
	auditModelUpdate := req.HitlAuditModel != nil
	if auditModelUpdate {
		if req.Hitl != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "hitl_audit_model cannot be updated together with hitl"})
			return
		}
		hitl, err := req.HitlAuditModel.merge(h.config)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		req.Hitl, req.HitlAuditModel = hitl, nil
	}
	knowledgeEmbeddingKeyMasked := req.Knowledge != nil && req.Knowledge.Embedding.APIKey == maskedSecret
	if err := restoreConfigRequestSecrets(&req, h.config); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if auditModelUpdate && req.Hitl.EffectiveAuditBackend() == config.HitlAuditBackendTypeSafe && strings.TrimSpace(req.Hitl.AuditModel.APIKey) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "TypeSafe API Key cannot be empty"})
		return
	}
	if req.OpenAI != nil {
		if err := config.ValidateContextSettings("openai", req.OpenAI.ContextWindow, req.OpenAI.ContextProfile); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	if req.AI != nil {
		for id, ch := range req.AI.Channels {
			if err := config.ValidateContextSettings("ai.channels."+id, ch.ContextWindow, ch.ContextProfile); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
		}
	}

	previousEmbeddingBaseURL := ""
	if eff, ok := h.config.EmbeddingOpenAIConfig(); ok {
		previousEmbeddingBaseURL = strings.TrimRight(eff.OpenAIBaseURL(), "/")
		if previousEmbeddingBaseURL == "" {
			previousEmbeddingBaseURL = "https://api.openai.com/v1"
		}
	}

	previousProxy := h.config.Proxy
	previousRuntime := h.config.AgentRuntime
	previousAI, previousOpenAI := h.config.AI, h.config.OpenAI
	previousVision := h.config.Vision
	previousKnowledge := h.config.Knowledge
	previousHitl := cloneHitlConfig(h.config.Hitl)
	saved := false
	defer func() {
		if !saved {
			h.config.Proxy = previousProxy
			h.config.AgentRuntime = previousRuntime
			h.config.Vision = previousVision
			h.config.Knowledge = previousKnowledge
			if channelUpdate {
				h.config.AI, h.config.OpenAI = previousAI, previousOpenAI
			}
			if auditModelUpdate {
				h.config.Hitl = previousHitl
			}
		}
	}()
	if req.Proxy != nil {
		if err := req.Proxy.Validate(); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		h.config.Proxy = *req.Proxy

	}
	if req.AgentRuntime != nil {
		updated := h.config.AgentRuntime
		applyAgentRuntimeUpdate(&updated, req.AgentRuntime)
		if err := updated.Validate(); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if h.db != nil {
			// Keep both roots even if a later save fails: active workers may still
			// write to the previous root while new requests use the updated one.
			if err := h.db.SetAgentSessionDir(h.config.AgentSessionDir()); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			candidate := *h.config
			candidate.AgentRuntime = updated
			if err := h.db.SetAgentSessionDir(candidate.AgentSessionDir()); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
		}
		h.config.AgentRuntime = updated
	}

	// Update OpenAI configuration (if ai and openai are submitted together, use the multi-channel ai and ai.default_channel so the old openai cannot overwrite the newly switched default channel)
	if req.AI != nil {
		h.config.AI = *req.AI
		h.config.ApplyDefaultAIChannel()
		h.logger.Info("Updating AI channel configuration",
			zap.String("default_channel", h.config.AI.DefaultChannel),
			zap.Int("channels", len(h.config.AI.Channels)),
		)
	} else if req.OpenAI != nil {
		h.config.OpenAI = *req.OpenAI
		h.config.AI.EnsureDefaultFromOpenAI(h.config.OpenAI)
		if def := config.NormalizeAIChannelID(h.config.AI.DefaultChannel); def != "" {
			name := "Default"
			if prev, ok := h.config.AI.Channels[def]; ok && strings.TrimSpace(prev.Name) != "" {
				name = prev.Name
			}
			h.config.AI.Channels[def] = config.AIChannelFromOpenAI(def, name, h.config.OpenAI)
		}
		h.logger.Info("Updating OpenAI configuration",
			zap.String("base_url", h.config.OpenAI.BaseURL),
			zap.String("model", h.config.OpenAI.Model),
		)
	}

	if req.Vision != nil {
		rawChannelID := strings.TrimSpace(req.Vision.ChannelID)
		if rawChannelID != "" {
			normID := config.NormalizeAIChannelID(rawChannelID)
			if _, ok := h.config.AI.Channels[normID]; !ok {
				c.JSON(http.StatusBadRequest, gin.H{"error": "The model channel selected for vision analysis does not exist; refresh the configuration and select again"})
				return
			}
			req.Vision.ChannelID = normID
		} else {
			req.Vision.ChannelID = ""
		}
		candidate := *h.config
		candidate.Vision = *req.Vision
		effVision, ok := candidate.VisionOpenAIConfig()
		if req.Vision.Enabled && (!ok || strings.TrimSpace(effVision.Model) == "") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "To enable vision analysis, enter a vision model name or select an AI channel with a configured model"})
			return
		}
		h.config.Vision = *req.Vision
		h.logger.Info("Updating Vision configuration",
			zap.Bool("enabled", h.config.Vision.Enabled),
			zap.String("channel_id", h.config.Vision.ChannelID),
			zap.String("model", effVision.Model),
		)
	}

	// Update FOFA configuration
	if req.FOFA != nil {
		h.config.FOFA = *req.FOFA
		h.logger.Info("Updating FOFA configuration", zap.String("base_url", h.config.FOFA.BaseURL))
	}
	if req.ZoomEye != nil {
		h.config.ZoomEye = *req.ZoomEye
		h.logger.Info("Updating ZoomEye configuration", zap.String("base_url", h.config.ZoomEye.BaseURL))
	}
	if req.Quake != nil {
		h.config.Quake = *req.Quake
		h.logger.Info("Updating Quake configuration", zap.String("base_url", h.config.Quake.BaseURL))
	}
	if req.Shodan != nil {
		h.config.Shodan = *req.Shodan
		h.logger.Info("Updating Shodan configuration", zap.String("base_url", h.config.Shodan.BaseURL))
	}

	// Update MCP configuration
	if req.MCP != nil {
		h.config.MCP = *req.MCP
		h.logger.Info("Updating MCP configuration",
			zap.Bool("enabled", h.config.MCP.Enabled),
			zap.String("host", h.config.MCP.Host),
			zap.Int("port", h.config.MCP.Port),
		)
	}

	// Update agent configuration (merge by field so partial JSON does not write omitted fields as 0)
	if req.Agent != nil {
		applyAgentConfigUpdate(&h.config.Agent, req.Agent)
		h.logger.Info("Updating agent configuration",
			zap.Int("max_iterations", h.config.Agent.MaxIterations),
			zap.Int("tool_timeout_minutes", h.config.Agent.ToolTimeoutMinutes),
			zap.Int("tool_wait_timeout_seconds", h.config.Agent.ToolWaitTimeoutSeconds),
			zap.Int("external_mcp_max_concurrent_per_server", h.config.Agent.ExternalMCPMaxConcurrentPerServer),
			zap.Int("external_mcp_max_concurrent_total", h.config.Agent.ExternalMCPMaxConcurrentTotal),
			zap.Int("external_mcp_circuit_failure_threshold", h.config.Agent.ExternalMCPCircuitFailureThreshold),
			zap.Int("external_mcp_circuit_cooldown_seconds", h.config.Agent.ExternalMCPCircuitCooldownSeconds),
		)
		if h.agent != nil && req.Agent.MaxIterations != nil {
			h.agent.UpdateMaxIterations(h.config.Agent.MaxIterations)
		}
		if h.executor != nil {
			h.executor.SetToolOutputMaxBytes(h.config.MultiAgent.Runtime.ReductionMaxLengthForTruncEffective())
			h.executor.SetToolOutputSpillRoot(h.config.MultiAgent.Runtime.ReductionRootDir)
		}
		if h.mcpServer != nil {
			h.mcpServer.ConfigureHTTPToolCallTimeoutFromAgentMinutes(h.config.Agent.ToolTimeoutMinutes)
			h.mcpServer.ConfigureToolWaitTimeoutSeconds(h.config.Agent.ToolWaitTimeoutSeconds)
			h.mcpServer.ConfigureToolResultMaxBytes(h.config.MultiAgent.Runtime.ReductionMaxLengthForTruncEffective())
			h.mcpServer.ConfigureToolResultSpillRoot(h.config.MultiAgent.Runtime.ReductionRootDir)
		}
		if h.externalMCPMgr != nil {
			h.externalMCPMgr.ConfigureToolWaitTimeoutSeconds(h.config.Agent.ToolWaitTimeoutSeconds)
			h.externalMCPMgr.ConfigureToolResultMaxBytes(h.config.MultiAgent.Runtime.ReductionMaxLengthForTruncEffective())
			h.externalMCPMgr.ConfigureToolResultSpillRoot(h.config.MultiAgent.Runtime.ReductionRootDir)
			h.externalMCPMgr.ConfigureResilience(mcp.ExternalMCPResilienceConfig{
				MaxConcurrentPerServer:  h.config.Agent.ExternalMCPMaxConcurrentPerServer,
				MaxConcurrentTotal:      h.config.Agent.ExternalMCPMaxConcurrentTotal,
				CircuitFailureThreshold: h.config.Agent.ExternalMCPCircuitFailureThreshold,
				CircuitCooldown:         time.Duration(h.config.Agent.ExternalMCPCircuitCooldownSeconds) * time.Second,
			})
		}
	}

	if req.Hitl != nil {
		h.config.Hitl.AuditBackend = req.Hitl.EffectiveAuditBackend()
		h.config.Hitl.AuditModel = req.Hitl.AuditModel
		h.config.Hitl.ToolWhitelist = mergeHitlToolWhitelistSlice(nil, req.Hitl.ToolWhitelist)
		if strings.TrimSpace(req.Hitl.DefaultMode) != "" {
			h.config.Hitl.DefaultMode = req.Hitl.EffectiveDefaultMode()
		}
		h.config.Hitl.DefaultReviewer = req.Hitl.EffectiveDefaultReviewer()
		if req.Hitl.DefaultTimeoutSeconds != nil {
			v := req.Hitl.EffectiveDefaultTimeoutSeconds()
			h.config.Hitl.DefaultTimeoutSeconds = &v
		}
		h.config.Hitl.AuditAgentPrompt = strings.TrimSpace(req.Hitl.AuditAgentPrompt)
		h.config.Hitl.AuditAgentPromptReviewEdit = strings.TrimSpace(req.Hitl.AuditAgentPromptReviewEdit)
		if req.Hitl.RetentionDays != nil {
			v := *req.Hitl.RetentionDays
			if v < 0 {
				v = 0
			}
			h.config.Hitl.RetentionDays = &v
		}
		h.logger.Info("Updating HITL configuration",
			zap.String("audit_backend", h.config.Hitl.AuditBackend),
			zap.String("default_reviewer", h.config.Hitl.DefaultReviewer),
			zap.Int("tool_whitelist", len(h.config.Hitl.ToolWhitelist)),
		)
	}

	if req.Storage != nil {
		st := &h.config.Storage
		if req.Storage.AutoClean != nil {
			v := *req.Storage.AutoClean
			st.AutoClean = &v
		}
		if req.Storage.IntervalMinutes != nil {
			v := *req.Storage.IntervalMinutes
			if v < 5 {
				v = 5
			}
			st.IntervalMinutes = &v
		}
		if req.Storage.OrphanGraceDays != nil {
			v := *req.Storage.OrphanGraceDays
			if v < 0 {
				v = 0
			}
			st.OrphanGraceDays = &v
		}
		if req.Storage.ActiveGraceHours != nil {
			v := *req.Storage.ActiveGraceHours
			if v < 1 {
				v = 1
			}
			st.ActiveGraceHours = &v
		}
		if req.Storage.Categories != nil {
			if st.Categories == nil {
				st.Categories = make(map[string]config.StorageCategoryConfig, len(req.Storage.Categories))
			}
			// Accept only category keys from the registry; ignore unregistered keys so they are not written to config.yaml.
			for _, key := range config.StorageCategoryOrder {
				patch, ok := req.Storage.Categories[key]
				if !ok {
					continue
				}
				cur := st.Categories[key]
				if patch.Enabled != nil {
					v := *patch.Enabled
					cur.Enabled = &v
				}
				if patch.RetentionDays != nil {
					v := *patch.RetentionDays
					if v < 0 {
						v = 0
					}
					cur.RetentionDays = &v
				}
				st.Categories[key] = cur
			}
		}
		h.logger.Info("Updating workspace cleanup configuration",
			zap.Bool("auto_clean", st.AutoCleanEffective()),
			zap.Int("interval_minutes", st.IntervalMinutesEffective()),
			zap.Int("orphan_grace_days", st.OrphanGraceDaysEffective()),
			zap.Int("active_grace_hours", st.ActiveGraceHoursEffective()),
		)
	}

	// Update Knowledge configuration
	if req.Knowledge != nil {
		rawChannelID := strings.TrimSpace(req.Knowledge.Embedding.ChannelID)
		if rawChannelID != "" {
			normID := config.NormalizeAIChannelID(rawChannelID)
			if _, ok := h.config.AI.Channels[normID]; !ok {
				c.JSON(http.StatusBadRequest, gin.H{"error": "The model channel selected for knowledge embeddings does not exist; refresh the configuration and select again"})
				return
			}
			req.Knowledge.Embedding.ChannelID = normID
		} else {
			req.Knowledge.Embedding.ChannelID = ""
		}
		if knowledgeEmbeddingKeyMasked {
			candidate := *h.config
			candidate.Knowledge = *req.Knowledge
			if eff, ok := candidate.EmbeddingOpenAIConfig(); ok {
				currentBase := strings.TrimRight(eff.OpenAIBaseURL(), "/")
				if currentBase == "" {
					currentBase = "https://api.openai.com/v1"
				}
				if previousEmbeddingBaseURL != "" && currentBase != previousEmbeddingBaseURL {
					c.JSON(http.StatusBadRequest, gin.H{"error": "Embedding endpoint changed; re-enter the API key"})
					return
				}
			}
		}
		h.config.Knowledge = *req.Knowledge
		h.logger.Info("Updating Knowledge configuration",
			zap.Bool("enabled", h.config.Knowledge.Enabled),
			zap.String("base_path", h.config.Knowledge.BasePath),
			zap.String("embedding_channel_id", h.config.Knowledge.Embedding.ChannelID),
			zap.String("embedding_model", h.config.Knowledge.Embedding.Model),
			zap.Int("retrieval_top_k", h.config.Knowledge.Retrieval.TopK),
			zap.Float64("similarity_threshold", h.config.Knowledge.Retrieval.SimilarityThreshold),
		)
	}

	// Update robot configuration
	if req.Robots != nil {
		if err := config.ValidateWecomConfig(req.Robots.Wecom); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if err := config.ValidateRobotsAuthorization(*req.Robots); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if err := h.validateRobotServiceAccounts(*req.Robots); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		h.config.Robots = *req.Robots
		h.logger.Info("Updating robot configuration",
			zap.Bool("wechat_enabled", h.config.Robots.Wechat.Enabled),
			zap.Bool("wecom_enabled", h.config.Robots.Wecom.Enabled),
			zap.Bool("dingtalk_enabled", h.config.Robots.Dingtalk.Enabled),
			zap.Bool("lark_enabled", h.config.Robots.Lark.Enabled),
			zap.Bool("telegram_enabled", h.config.Robots.Telegram.Enabled),
			zap.Bool("slack_enabled", h.config.Robots.Slack.Enabled),
			zap.Bool("discord_enabled", h.config.Robots.Discord.Enabled),
			zap.Bool("qq_enabled", h.config.Robots.QQ.Enabled),
		)
	}

	if req.C2 != nil {
		v := req.C2.Enabled
		h.config.C2.Enabled = &v
		h.logger.Info("Updating C2 configuration", zap.Bool("enabled", v))
	}

	// Multi-agent scalars (sub_agents etc. are still maintained in config.yaml; pointer fields are updated incrementally as needed, preserving existing values when omitted)
	if req.MultiAgent != nil {
		if req.MultiAgent.Enabled != nil {
			h.config.MultiAgent.Enabled = *req.MultiAgent.Enabled
		}
		if req.MultiAgent.BatchUseMultiAgent != nil {
			h.config.MultiAgent.BatchUseMultiAgent = *req.MultiAgent.BatchUseMultiAgent
		}
		if req.MultiAgent.RobotDefaultAgentMode != nil {
			if mode := strings.TrimSpace(*req.MultiAgent.RobotDefaultAgentMode); mode != "" {
				h.config.MultiAgent.RobotDefaultAgentMode = mode
			} else {
				h.config.MultiAgent.RobotDefaultAgentMode = "single"
			}
		}
		if req.MultiAgent.PlanExecuteLoopMaxIterations != nil {
			h.config.MultiAgent.PlanExecuteLoopMaxIterations = *req.MultiAgent.PlanExecuteLoopMaxIterations
		}

		modelRetryMaxRetries := req.MultiAgent.ModelRetryMaxRetries
		modelRetryMaxBackoffSec := req.MultiAgent.ModelRetryMaxBackoffSec
		modelFailoverChannels := req.MultiAgent.ModelFailoverChannels
		modelFailoverMaxRetries := req.MultiAgent.ModelFailoverMaxRetries
		toolSearchAlwaysVisibleTools := req.MultiAgent.ToolSearchAlwaysVisibleTools
		if rt := req.MultiAgent.Runtime; rt != nil {
			if rt.ModelRetryMaxRetries != nil {
				modelRetryMaxRetries = rt.ModelRetryMaxRetries
			}
			if rt.ModelRetryMaxBackoffSec != nil {
				modelRetryMaxBackoffSec = rt.ModelRetryMaxBackoffSec
			}
			if rt.ModelFailoverChannels != nil {
				modelFailoverChannels = rt.ModelFailoverChannels
			}
			if rt.ModelFailoverMaxRetries != nil {
				modelFailoverMaxRetries = rt.ModelFailoverMaxRetries
			}
			if rt.ToolSearchAlwaysVisibleTools != nil {
				toolSearchAlwaysVisibleTools = rt.ToolSearchAlwaysVisibleTools
			}
		}

		if modelRetryMaxRetries != nil {
			v := *modelRetryMaxRetries
			if v < 0 {
				v = 0
			}
			h.config.MultiAgent.Runtime.ModelRetryMaxRetries = v
		}
		if modelRetryMaxBackoffSec != nil {
			v := *modelRetryMaxBackoffSec
			if v < 0 {
				v = 0
			}
			h.config.MultiAgent.Runtime.ModelRetryMaxBackoffSec = v
		}
		if modelFailoverChannels != nil {
			h.config.MultiAgent.Runtime.ModelFailoverChannels = dedupeTrimmedStringList(*modelFailoverChannels)
		}
		if modelFailoverMaxRetries != nil {
			v := *modelFailoverMaxRetries
			if v < 0 {
				v = 0
			}
			h.config.MultiAgent.Runtime.ModelFailoverMaxRetries = v
		}
		if toolSearchAlwaysVisibleTools != nil {
			h.config.MultiAgent.Runtime.ToolSearchAlwaysVisibleTools = dedupeToolNameList(*toolSearchAlwaysVisibleTools)
		}
		h.logger.Info("Updating multi-agent configuration",
			zap.Bool("enabled", h.config.MultiAgent.Enabled),
			zap.String("robot_default_agent_mode", config.NormalizeRobotAgentMode(h.config.MultiAgent)),
			zap.Bool("batch_use_multi_agent", h.config.MultiAgent.BatchUseMultiAgent),
			zap.Int("plan_execute_loop_max_iterations", h.config.MultiAgent.PlanExecuteLoopMaxIterations),
			zap.Int("summarization_user_intent_ledger_max_runes", h.config.MultiAgent.Runtime.SummarizationUserIntentLedgerMaxRunesEffective()),
			zap.Int("summarization_user_intent_ledger_entry_max_runes", h.config.MultiAgent.Runtime.SummarizationUserIntentLedgerEntryMaxRunesEffective()),
			zap.Int("latest_user_message_max_runes", h.config.MultiAgent.Runtime.LatestUserMessageMaxRunesEffective()),
			zap.Int("latest_user_message_head_runes", h.config.MultiAgent.Runtime.LatestUserMessageHeadRunesEffective()),
			zap.Int("latest_user_message_tail_runes", h.config.MultiAgent.Runtime.LatestUserMessageTailRunesEffective()),
			zap.Int("model_retry_max_retries", h.config.MultiAgent.Runtime.ModelRetryMaxRetries),
			zap.Int("model_retry_max_backoff_sec", h.config.MultiAgent.Runtime.ModelRetryMaxBackoffSec),
			zap.Int("model_failover_channels", len(h.config.MultiAgent.Runtime.ModelFailoverChannels)),
			zap.Int("model_failover_max_retries", h.config.MultiAgent.Runtime.ModelFailoverMaxRetries),
			zap.Int("tool_search_always_visible_tools", len(h.config.MultiAgent.Runtime.ToolSearchAlwaysVisibleTools)),
		)
	}

	// Update tool enabled status
	if req.Tools != nil {
		// Separate internal tools and external tools
		internalToolMap := make(map[string]bool)
		// External tool status: MCP name -> tool name -> enabled status
		externalMCPToolMap := make(map[string]map[string]bool)

		for _, toolStatus := range req.Tools {
			if toolStatus.IsExternal && toolStatus.ExternalMCP != "" {
				// External tools: save the independent state of each tool
				mcpName := toolStatus.ExternalMCP
				if externalMCPToolMap[mcpName] == nil {
					externalMCPToolMap[mcpName] = make(map[string]bool)
				}
				externalMCPToolMap[mcpName][toolStatus.Name] = toolStatus.Enabled
			} else {
				// Internal tools
				internalToolMap[toolStatus.Name] = toolStatus.Enabled
			}
		}

		// Update internal tool status
		for i := range h.config.Security.Tools {
			if enabled, ok := internalToolMap[h.config.Security.Tools[i].Name]; ok {
				h.config.Security.Tools[i].Enabled = enabled
				h.logger.Info("Updating tool enabled status",
					zap.String("tool", h.config.Security.Tools[i].Name),
					zap.Bool("enabled", enabled),
				)
			}
		}

		// Update external MCP tool status
		if h.externalMCPMgr != nil {
			for mcpName, toolStates := range externalMCPToolMap {
				// Update tool enabled status in configuration
				if h.config.ExternalMCP.Servers == nil {
					h.config.ExternalMCP.Servers = make(map[string]config.ExternalMCPServerConfig)
				}
				cfg, exists := h.config.ExternalMCP.Servers[mcpName]
				if !exists {
					h.logger.Warn("External MCP configuration does not exist", zap.String("mcp", mcpName))
					continue
				}

				// Initialize the ToolEnabled map
				if cfg.ToolEnabled == nil {
					cfg.ToolEnabled = make(map[string]bool)
				}

				// Update each tool's enabled status
				for toolName, enabled := range toolStates {
					cfg.ToolEnabled[toolName] = enabled
					h.logger.Info("Updating external tool enabled status",
						zap.String("mcp", mcpName),
						zap.String("tool", toolName),
						zap.Bool("enabled", enabled),
					)
				}

				// Check whether any tool is enabled; if so, enable the MCP
				hasEnabledTool := false
				for _, enabled := range cfg.ToolEnabled {
					if enabled {
						hasEnabledTool = true
						break
					}
				}

				// If the MCP was previously disabled but a tool is now enabled, enable the MCP
				// If the MCP was already enabled, keep it enabled (allowing some tools to be disabled)
				if !cfg.ExternalMCPEnable && hasEnabledTool {
					cfg.ExternalMCPEnable = true
					h.logger.Info("Automatically enabling external MCP (a tool is enabled)", zap.String("mcp", mcpName))
				}

				h.config.ExternalMCP.Servers[mcpName] = cfg
			}

			// Synchronize the configuration in externalMCPMgr so GetConfigs() returns the latest configuration
			// Update once outside the loop to avoid repeated calls
			h.externalMCPMgr.LoadConfigs(&h.config.ExternalMCP)

			// Handle MCP connection status (start asynchronously to avoid blocking)
			for mcpName := range externalMCPToolMap {
				cfg := h.config.ExternalMCP.Servers[mcpName]
				// If the MCP should be enabled, ensure the client is started
				if cfg.ExternalMCPEnable {
					// Start the external MCP (if not started) asynchronously to avoid blocking
					client, exists := h.externalMCPMgr.GetClient(mcpName)
					if !exists || !client.IsConnected() {
						go func(name string) {
							if err := h.externalMCPMgr.StartClient(name); err != nil {
								h.logger.Warn("Failed to start external MCP",
									zap.String("mcp", name),
									zap.Error(err),
								)
							} else {
								h.logger.Info("Starting external MCP",
									zap.String("mcp", name),
								)
							}
						}(mcpName)
					}
				}
			}
		}
	}

	h.config.NormalizeAIProviderProfiles()

	// Save configuration to file
	if err := h.saveConfig(); err != nil {
		h.logger.Error("Failed to save configuration", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save configuration: " + err.Error()})
		return
	}

	saved = true
	if req.Proxy != nil && h.executor != nil {
		h.executor.SetProxyConfig(h.config.Proxy)
	}
	if h.audit != nil {
		h.audit.RecordOK(c, "config", "update", "Updated in-memory configuration", "config", "", nil)
	}
	c.JSON(http.StatusOK, gin.H{"message": "Configuration updated"})
}

// TestOpenAIRequest is the OpenAI connection test request
type TestOpenAIRequest struct {
	CredentialScope     string            `json:"credential_scope,omitempty"`
	ChannelID           string            `json:"channel_id,omitempty"`
	Provider            string            `json:"provider"`
	BaseURL             string            `json:"base_url"`
	APIKey              string            `json:"api_key"`
	Model               string            `json:"model"`
	Headers             map[string]string `json:"headers,omitempty"`
	ContextWindow       int               `json:"context_window,omitempty"`
	MaxTotalTokens      int               `json:"max_total_tokens,omitempty"`
	MaxCompletionTokens int               `json:"max_completion_tokens,omitempty"`
	ContextProfile      string            `json:"context_profile,omitempty"`
	TestImage           bool              `json:"test_image,omitempty"`
}

// DetectContextRequest probes model metadata without issuing a completion.
type DetectContextRequest = TestOpenAIRequest

func probeModelContext(ctx context.Context, provider, baseURL, apiKey, model string, headers map[string]string) modelmeta.ContextInfo {
	if llm.IsClaudeProvider(provider) {
		return modelmeta.ContextInfo{}
	}
	cfg := &config.OpenAIConfig{Provider: provider, BaseURL: baseURL, APIKey: apiKey, Model: model, Headers: headers}
	if resolved := strings.TrimRight(cfg.OpenAIBaseURL(), "/"); resolved != "" {
		baseURL = resolved
		cfg.BaseURL = resolved
	}
	sessionID := openai.SessionIDFromContext(ctx)
	if sessionID == "" {
		sessionID = "connect-test"
	}
	headers = openai.ResolveModelHeaders(cfg, sessionID)
	probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return modelmeta.DetectContext(probeCtx, baseURL, model, apiKey, &http.Client{
		Timeout:       5 * time.Second,
		Transport:     contextProbeTransport{headers: headers},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	})
}

func addModelContextToResponse(resp gin.H, info modelmeta.ContextInfo, maxTotalTokens, maxCompletionTokens int, contextProfile string) {
	addModelContextToResponseWithConfigured(resp, info, 0, maxTotalTokens, maxCompletionTokens, contextProfile)
}

func addModelContextToResponseWithConfigured(resp gin.H, info modelmeta.ContextInfo, configuredWindow, maxTotalTokens, maxCompletionTokens int, contextProfile string) {
	if info.Backend != "" {
		resp["context_backend"] = info.Backend
	}
	if info.ContextWindow > 0 {
		resp["context_window"] = info.ContextWindow
	}
	if info.Source != "" {
		resp["context_source"] = info.Source
	}
	if info.Loaded {
		resp["context_loaded"] = true
	}
	if info.RuntimeSlots > 0 {
		resp["context_slots"] = info.RuntimeSlots
	}
	if info.RuntimeUnknown {
		resp["context_runtime_unknown"] = true
	}
	profile := config.NormalizeContextProfile(contextProfile)
	if profile == "" || profile == "local_auto" {
		if info.IsLocalBackend() {
			profile = "local_auto"
		} else if info.Source != "" {
			profile = ""
		}
	}
	resp["context_profile"] = profile
	isLocal := profile == "local" || profile == "local_auto"
	effectiveWindow := info.ContextWindow
	usedFallbackWindow := false
	if effectiveWindow <= 0 && !info.RuntimeUnknown && !isLocal && configuredWindow > 0 {
		effectiveWindow = configuredWindow
		usedFallbackWindow = true
	}
	oa := config.OpenAIConfig{
		ContextWindow:       effectiveWindow,
		ContextProfile:      profile,
		MaxTotalTokens:      maxTotalTokens,
		MaxCompletionTokens: maxCompletionTokens,
	}
	if profile == "local_auto" && info.RuntimeUnknown {
		oa.ContextWindow = 0
	}
	if effectiveWindow > 0 || profile != "" {
		resp["effective_max_total_tokens"] = oa.EffectiveMaxTotalTokens()
	}
	warnings := make([]string, 0, len(info.Warnings)+2)
	for _, w := range info.Warnings {
		if usedFallbackWindow && w == modelmeta.WarningContextUnknown {
			continue
		}
		warnings = append(warnings, w)
	}
	if effectiveWindow > 0 && maxTotalTokens > effectiveWindow {
		warnings = append(warnings, modelmeta.WarningBudgetExceedsWindow)
	}
	warnings = append(warnings, oa.ContextBudgetWarnings()...)
	if len(warnings) > 0 {
		resp["context_warnings"] = dedupeContextWarnings(warnings)
	}
}

func dedupeContextWarnings(warnings []string) []string {
	out := make([]string, 0, len(warnings))
	seen := make(map[string]struct{}, len(warnings))
	for _, code := range warnings {
		code = strings.TrimSpace(code)
		if code == "" {
			continue
		}
		if _, ok := seen[code]; ok {
			continue
		}
		seen[code] = struct{}{}
		out = append(out, code)
	}
	return out
}

// DetectContext probes local inference metadata (context window, runtime source).
func (h *ConfigHandler) DetectContext(c *gin.Context) {
	var req DetectContextRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request parameters: " + err.Error()})
		return
	}
	resolvedKey, resolveErr := h.resolveProbeSecret(req.APIKey, req.ChannelID, req.BaseURL, req.CredentialScope)
	if resolveErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": resolveErr.Error()})
		return
	}
	req.APIKey = resolvedKey
	resolvedHeaders, headerErr := h.resolveProbeHeaders(req)
	if headerErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": headerErr.Error()})
		return
	}
	if llm.IsClaudeProvider(req.Provider) {
		c.JSON(http.StatusOK, gin.H{
			"success":   false,
			"supported": false,
			"error":     "Claude (Anthropic Messages API) does not provide context window probing; enter it manually",
		})
		return
	}
	if strings.TrimSpace(req.Model) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Model cannot be empty"})
		return
	}
	baseURL := probeBaseURL(req.Provider, req.BaseURL)
	info := probeModelContext(c.Request.Context(), req.Provider, baseURL, req.APIKey, req.Model, resolvedHeaders)
	if info.ProbeFailed {
		errMsg := "Unable to reach the model metadata endpoint; cannot detect the context window automatically. Check the service status or Base URL, or enter it manually"
		if info.ProbeStatus > 0 {
			errMsg = fmt.Sprintf("The model metadata endpoint returned HTTP %d; cannot detect the context window automatically. Check the service status or enter it manually", info.ProbeStatus)
		}
		c.JSON(http.StatusOK, gin.H{
			"success":     false,
			"model":       req.Model,
			"error":       errMsg,
			"status_code": info.ProbeStatus,
		})
		return
	}
	resp := gin.H{"success": true, "model": req.Model}
	addModelContextToResponseWithConfigured(resp, info, req.ContextWindow, req.MaxTotalTokens, req.MaxCompletionTokens, req.ContextProfile)
	if info.ContextWindow <= 0 && !info.RuntimeUnknown {
		warnings, _ := resp["context_warnings"].([]string)
		resp["context_warnings"] = dedupeContextWarnings(append([]string{modelmeta.WarningContextUnknown}, warnings...))
	}
	c.JSON(http.StatusOK, resp)
}

// TestOpenAI tests whether the OpenAI API connection is available
func (h *ConfigHandler) TestOpenAI(c *gin.Context) {
	var req TestOpenAIRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request parameters: " + err.Error()})
		return
	}
	h.testOpenAI(c, req)
}

func (h *ConfigHandler) testOpenAI(c *gin.Context, req TestOpenAIRequest) {
	resolvedKey, resolveErr := h.resolveProbeSecret(req.APIKey, req.ChannelID, req.BaseURL, req.CredentialScope)
	if resolveErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": resolveErr.Error()})
		return
	}
	req.APIKey = resolvedKey
	resolvedHeaders, headerErr := h.resolveProbeHeaders(req)
	if headerErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": headerErr.Error()})
		return
	}
	if strings.TrimSpace(req.APIKey) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "API Key cannot be empty"})
		return
	}
	if strings.TrimSpace(req.Model) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Model cannot be empty"})
		return
	}
	if req.TestImage {
		h.testChannelImage(c, req, resolvedHeaders)
		return
	}

	baseURL := probeBaseURL(req.Provider, req.BaseURL)

	// Identify local servers before the completion so the first connection
	// test already uses the output-limit field supported by that backend.
	metadata := gin.H{}
	addModelContextToResponseWithConfigured(metadata, probeModelContext(c.Request.Context(), req.Provider, baseURL, req.APIKey, req.Model, resolvedHeaders), req.ContextWindow, req.MaxTotalTokens, req.MaxCompletionTokens, req.ContextProfile)
	detectedProfile, _ := metadata["context_profile"].(string)
	maxTokensField := (config.OpenAIConfig{ContextProfile: detectedProfile}).OutputLimitField()
	payload := map[string]interface{}{
		"model": req.Model,
		"messages": []map[string]string{
			{"role": "user", "content": "Hi"},
		},
		maxTokensField: 5,
	}

	// OpenAI-compatible channels use the internal client; Claude channels use the agenticclaude Agent directly below.
	tmpCfg := &config.OpenAIConfig{
		Provider: req.Provider,
		BaseURL:  baseURL,
		APIKey:   strings.TrimSpace(req.APIKey),
		Model:    req.Model,
		Headers:  resolvedHeaders,
	}
	client := openai.NewClient(tmpCfg, nil, h.logger)

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	// A connection test has no real conversation context, so fill %session_id% with an explicit probe value
	// so channels with a session placeholder still send custom headers during testing.
	ctx = openai.WithSessionID(ctx, "connect-test")

	start := time.Now()

	var chatResp struct {
		ID     string `json:"id"`
		Object string `json:"object"`
		Model  string `json:"model"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
		Choices []struct {
			FinishReason       string `json:"finish_reason"`
			NativeFinishReason string `json:"native_finish_reason"`
			Error              *struct {
				Message string `json:"message"`
			} `json:"error"`
			Message *struct {
				Role             string          `json:"role"`
				Content          json.RawMessage `json:"content"`
				Refusal          string          `json:"refusal"`
				ReasoningContent string          `json:"reasoning_content"`
				Reasoning        string          `json:"reasoning"`
				ReasoningDetails json.RawMessage `json:"reasoning_details"`
				ToolCalls        json.RawMessage `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	err := client.ChatCompletion(ctx, payload, &chatResp)
	latency := time.Since(start)

	if err != nil {
		if apiErr, ok := err.(*openai.APIError); ok {
			c.JSON(http.StatusOK, gin.H{
				"success":     false,
				"error":       fmt.Sprintf("API returned error (HTTP %d): %s", apiErr.StatusCode, apiErr.Body),
				"status_code": apiErr.StatusCode,
			})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"error":   "Connection failed: " + err.Error(),
		})
		return
	}

	// A gateway can send HTTP 200 before generation fails.
	if chatResp.Error != nil {
		message := strings.TrimSpace(chatResp.Error.Message)
		if message == "" {
			message = "The provider returned an error without a message."
		}
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"error":   fmt.Sprintf("Model %q: %s", req.Model, message),
		})
		return
	}
	for _, choice := range chatResp.Choices {
		if choice.Error != nil {
			message := strings.TrimSpace(choice.Error.Message)
			if message == "" {
				message = "The provider returned an error without a message."
			}
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"error":   fmt.Sprintf("Model %q: %s", req.Model, message),
			})
			return
		}
	}

	if len(chatResp.Choices) == 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"error":   "API response is missing the choices field; check whether the Base URL path is correct",
		})
		return
	}
	if chatResp.ID == "" && chatResp.Model == "" {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"error":   "API response format is unexpected; check whether the Base URL is correct",
		})
		return
	}
	first := chatResp.Choices[0]
	finishReason := strings.ToLower(strings.TrimSpace(first.FinishReason))
	nativeReason := strings.ToLower(strings.TrimSpace(first.NativeFinishReason))
	if finishReason == "error" || finishReason == "network_error" || nativeReason == "error" || nativeReason == "malformed_response" {
		reason := strings.TrimSpace(first.FinishReason)
		if reason == "" {
			reason = strings.TrimSpace(first.NativeFinishReason)
		}
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"error":   fmt.Sprintf("Model %q: generation failed (finish_reason=%s)", req.Model, reason),
		})
		return
	}
	msg := first.Message
	hasMessageFields := msg != nil && (strings.TrimSpace(msg.Role) != "" ||
		(len(msg.Content) > 0 && string(msg.Content) != "null") ||
		strings.TrimSpace(msg.Refusal) != "" ||
		strings.TrimSpace(msg.ReasoningContent) != "" ||
		strings.TrimSpace(msg.Reasoning) != "" ||
		(len(msg.ReasoningDetails) > 0 && string(msg.ReasoningDetails) != "null") ||
		(len(msg.ToolCalls) > 0 && string(msg.ToolCalls) != "null"))
	if !hasMessageFields {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"error":   "API response is missing a valid choices[0].message field; check the Base URL or provider compatibility",
		})
		return
	}
	refusal := strings.TrimSpace(msg.Refusal)
	if finishReason == "content_filter" || nativeReason == "content_filter" || refusal != "" {
		detail := refusal
		if detail == "" {
			detail = "finish_reason=content_filter"
		} else if finishReason == "content_filter" || nativeReason == "content_filter" {
			detail = "content_filter: " + detail
		}
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"error":   fmt.Sprintf("Model %q: %s", req.Model, detail),
		})
		return
	}

	metadata["success"] = true
	metadata["model"] = chatResp.Model
	metadata["latency_ms"] = latency.Milliseconds()
	c.JSON(http.StatusOK, metadata)
}

// TestTypeSafeRequest tests the TypeSafe / Jev connection.
type TestTypeSafeRequest struct {
	CredentialScope string `json:"credential_scope,omitempty"`
	ChannelID       string `json:"channel_id,omitempty"`
	BaseURL         string `json:"base_url"`
	APIKey          string `json:"api_key"`
	Model           string `json:"model"`
}

// TestTypeSafe verifies that TypeSafe System One is available using a minimal Noul.
func (h *ConfigHandler) TestTypeSafe(c *gin.Context) {
	var req TestTypeSafeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request parameters: " + err.Error()})
		return
	}
	h.testTypeSafe(c, req)
}

func (h *ConfigHandler) testTypeSafe(c *gin.Context, req TestTypeSafeRequest) {
	resolvedKey, resolveErr := h.resolveProbeSecret(req.APIKey, req.ChannelID, req.BaseURL, req.CredentialScope)
	if resolveErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": resolveErr.Error()})
		return
	}
	req.APIKey = resolvedKey
	if strings.TrimSpace(req.APIKey) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "TypeSafe API Key cannot be empty"})
		return
	}

	client := typesafe.NewClient(req.BaseURL, req.APIKey, req.Model, nil)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	start := time.Now()
	result, err := client.SystemOne(ctx, "connectivity ping", map[string]typesafe.Question{
		"ok": typesafe.Noul("Is this a connectivity test ping?", "Yes, this is only a ping.", "No."),
	})
	if err != nil {
		if apiErr, ok := err.(*typesafe.APIError); ok {
			c.JSON(http.StatusOK, gin.H{
				"success":     false,
				"error":       fmt.Sprintf("API returned error (HTTP %d): %s", apiErr.StatusCode, apiErr.Body),
				"status_code": apiErr.StatusCode,
			})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"error":   "Connection failed: " + err.Error(),
		})
		return
	}
	model := strings.TrimSpace(req.Model)
	if result != nil && strings.TrimSpace(result.Model) != "" {
		model = result.Model
	}
	if model == "" {
		model = config.TypeSafeDefaultModel
	}
	c.JSON(http.StatusOK, gin.H{
		"success":    true,
		"model":      model,
		"latency_ms": time.Since(start).Milliseconds(),
	})
}

// ListModelsRequest is the list-models request (OpenAI-compatible GET /models).
type ListModelsRequest struct {
	ContextProfile  string `json:"context_profile,omitempty"`
	CredentialScope string `json:"credential_scope,omitempty"`
	ChannelID       string `json:"channel_id,omitempty"`
	Provider        string `json:"provider"`
	BaseURL         string `json:"base_url"`
	APIKey          string `json:"api_key"`
}

// ListModels proxies a request to the upstream GET /models and returns the list of available model IDs.
func (h *ConfigHandler) ListModels(c *gin.Context) {
	var req ListModelsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request parameters: " + err.Error()})
		return
	}

	resolvedKey, resolveErr := h.resolveProbeSecret(req.APIKey, req.ChannelID, req.BaseURL, req.CredentialScope)
	if resolveErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": resolveErr.Error()})
		return
	}
	req.APIKey = resolvedKey
	requestedProvider := strings.TrimSpace(req.Provider)
	provider := requestedProvider
	if provider == "" {
		provider = "openai"
	}
	if strings.EqualFold(provider, "claude") {
		c.JSON(http.StatusOK, gin.H{
			"success":   false,
			"supported": false,
			"error":     "Claude (Anthropic Messages API) does not support automatic model listing; enter the model manually",
		})
		return
	}

	if strings.TrimSpace(req.APIKey) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "API Key cannot be empty"})
		return
	}

	rawBaseURL := strings.TrimSuffix(strings.TrimSpace(req.BaseURL), "/")

	var storedHeaders map[string]string
	var storedProvider string
	h.mu.RLock()
	if h.config != nil {
		var stored config.OpenAIConfig
		var hasStored bool
		if chID := strings.TrimSpace(req.ChannelID); chID != "" {
			if ch, ok := h.config.AI.Channels[chID]; ok {
				stored = ch.ToOpenAIConfig()
				storedProvider = stored.Provider
				hasStored = true
			}
		} else if req.CredentialScope == "openai" {
			stored = h.config.OpenAI
			storedProvider = stored.Provider
			hasStored = true
		}
		if hasStored && sameChannelHeaderIdentity(provider, rawBaseURL, req.APIKey, stored.Provider, stored.BaseURL, stored.APIKey) {
			storedHeaders = config.ExpandHeaderMap(stored.Headers)
		}
	}
	h.mu.RUnlock()

	baseProvider := provider
	if rawBaseURL == "" && config.IsOpenCodeProviderName(storedProvider) &&
		(requestedProvider == "" || strings.EqualFold(requestedProvider, "openai") || strings.EqualFold(requestedProvider, "openai_compatible")) {
		baseProvider = storedProvider
		provider = storedProvider
	}
	baseURL := probeBaseURL(baseProvider, rawBaseURL)

	tmpCfg := &config.OpenAIConfig{
		Provider: provider,
		BaseURL:  baseURL,
		APIKey:   strings.TrimSpace(req.APIKey),
		Headers:  storedHeaders,
	}
	client := openai.NewClient(tmpCfg, nil, h.logger)

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	ctx = openai.WithSessionID(ctx, "connect-test")

	models, err := client.ListModels(ctx)
	if err != nil {
		if apiErr, ok := err.(*openai.APIError); ok {
			c.JSON(http.StatusOK, gin.H{
				"success":   false,
				"supported": true,
				"error":     fmt.Sprintf("API returned error (HTTP %d): %s", apiErr.StatusCode, apiErr.Body),
			})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"success":   false,
			"supported": true,
			"error":     err.Error(),
		})
		return
	}

	// Use the same defaults as the saved-channel view for unsaved model selections.
	type modelDefaults struct {
		ContextWindow int   `json:"context_window,omitempty"`
		ImageInput    *bool `json:"image_input,omitempty"`
	}
	defaults := make(map[string]modelDefaults)
	for _, id := range models {
		model := config.OpenAIConfig{BaseURL: baseURL, Provider: provider, Model: id, ContextProfile: req.ContextProfile}
		entry := modelDefaults{ContextWindow: model.DefaultContextWindow(), ImageInput: model.ImageInputCapability()}
		if entry.ContextWindow > 0 || entry.ImageInput != nil {
			defaults[id] = entry
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success":        true,
		"supported":      true,
		"models":         models,
		"model_defaults": defaults,
		"count":          len(models),
	})
}

func normalizeChannelProbeProvider(raw string) string {
	switch p := strings.ToLower(strings.TrimSpace(raw)); p {
	case "", "openai", "openai_compatible":
		return "openai"
	case "claude", "anthropic":
		return "claude"
	default:
		return p
	}
}

func sameChannelHeaderIdentity(providerA, urlA, keyA, providerB, urlB, keyB string) bool {
	pa := normalizeChannelProbeProvider(providerA)
	pb := normalizeChannelProbeProvider(providerB)
	return pa == pb &&
		probeHeaderURL(pa, urlA) == probeHeaderURL(pb, urlB) &&
		strings.TrimSpace(keyA) == strings.TrimSpace(keyB)
}

// TestVisionRequest tests Vision model connectivity and image recognition; it can reuse any configured AI channel directly or use standalone override parameters.
type TestVisionRequest struct {
	ChannelID string              `json:"channel_id,omitempty"`
	Vision    config.VisionConfig `json:"vision"`
	OpenAI    config.OpenAIConfig `json:"openai,omitempty"`
}

// TestVision tests a vision model's image recognition ability by sending a synthetic captcha image and verifying the read result.
func (h *ConfigHandler) TestVision(c *gin.Context) {
	var req TestVisionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request parameters: " + err.Error()})
		return
	}
	selectedChannelID := strings.TrimSpace(req.Vision.ChannelID)
	if selectedChannelID == "" {
		selectedChannelID = strings.TrimSpace(req.ChannelID)
	}

	var storedBase config.OpenAIConfig
	var runtime config.AgentRuntimeConfig
	h.mu.RLock()
	if h.config != nil {
		runtime = h.config.AgentRuntime
		switch {
		case strings.TrimSpace(req.Vision.ChannelID) != "":
			ch, _, ok := h.config.AI.ResolveChannel(req.Vision.ChannelID)
			if !ok {
				h.mu.RUnlock()
				c.JSON(http.StatusBadRequest, gin.H{"error": "The model channel selected for vision analysis does not exist; refresh the configuration and select again"})
				return
			}
			storedBase = ch
		case strings.TrimSpace(req.ChannelID) != "":
			ch, _, ok := h.config.AI.ResolveChannel(req.ChannelID)
			if !ok {
				h.mu.RUnlock()
				c.JSON(http.StatusBadRequest, gin.H{"error": "Channel no longer exists; refresh the configuration and try again"})
				return
			}
			storedBase = ch
		default:
			storedBase, _, _ = h.config.ResolveAIChannel("")
		}
	}
	h.mu.RUnlock()

	base := storedBase
	hasOpenAIOverride := strings.TrimSpace(req.OpenAI.Provider) != "" ||
		strings.TrimSpace(req.OpenAI.BaseURL) != "" ||
		strings.TrimSpace(req.OpenAI.APIKey) != "" ||
		strings.TrimSpace(req.OpenAI.Model) != ""
	if hasOpenAIOverride {
		mainKey, mainErr := h.resolveProbeSecret(req.OpenAI.APIKey, selectedChannelID, req.OpenAI.BaseURL, "openai")
		if mainErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": mainErr.Error()})
			return
		}
		req.OpenAI.APIKey = mainKey
		effProvider := req.OpenAI.Provider
		if strings.TrimSpace(effProvider) == "" {
			effProvider = storedBase.Provider
		}
		effURL := req.OpenAI.BaseURL
		if strings.TrimSpace(effURL) == "" {
			effURL = storedBase.BaseURL
		}
		effKey := req.OpenAI.APIKey
		if strings.TrimSpace(effKey) == "" {
			effKey = storedBase.APIKey
		}
		if !sameChannelHeaderIdentity(effProvider, effURL, effKey, storedBase.Provider, storedBase.BaseURL, storedBase.APIKey) {
			base.Headers = nil
		}
		if strings.TrimSpace(req.OpenAI.Provider) != "" {
			base.Provider = strings.TrimSpace(req.OpenAI.Provider)
		}
		if strings.TrimSpace(req.OpenAI.BaseURL) != "" {
			base.BaseURL = strings.TrimSpace(req.OpenAI.BaseURL)
		}
		if strings.TrimSpace(req.OpenAI.APIKey) != "" {
			base.APIKey = strings.TrimSpace(req.OpenAI.APIKey)
		}
		if strings.TrimSpace(req.OpenAI.Model) != "" {
			base.Model = strings.TrimSpace(req.OpenAI.Model)
		}
	}

	h.mu.RLock()
	restoreErr := restoreConfigRequestSecrets(&req, h.config)
	h.mu.RUnlock()
	if restoreErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": restoreErr.Error()})
		return
	}
	oa := req.Vision.OpenAICfgEffective(base)
	if strings.TrimSpace(oa.APIKey) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "API Key cannot be empty (select a model channel with a configured key or enter a standalone API key)"})
		return
	}
	if strings.TrimSpace(oa.Model) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Vision model cannot be empty (enter a vision model name or select a channel with a configured model)"})
		return
	}

	h.runVisionImageProbe(c, runtime, oa, req.Vision.DetailEffective())
}

// TestEmbeddingRequest tests the knowledge base embedding model connection. It
// can reuse any configured AI channel (embedding.channel_id or legacy top-level
// channel_id) or use explicit embedding overrides/custom OpenAI-compatible endpoint.
type TestEmbeddingRequest struct {
	ChannelID string                 `json:"channel_id,omitempty"`
	Embedding config.EmbeddingConfig `json:"embedding"`
	OpenAI    config.OpenAIConfig    `json:"openai,omitempty"`
}

// TestEmbedding tests connectivity to the knowledge base Embedding model API.
func (h *ConfigHandler) TestEmbedding(c *gin.Context) {
	var req TestEmbeddingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request parameters: " + err.Error()})
		return
	}

	embeddingChannelID := strings.TrimSpace(req.Embedding.ChannelID)
	requestChannelID := strings.TrimSpace(req.ChannelID)
	selectedChannelID := embeddingChannelID
	if selectedChannelID == "" {
		selectedChannelID = requestChannelID
	}

	var storedBase config.OpenAIConfig
	var storedEmbeddingKey string
	var storedEmbeddingBaseURL string
	h.mu.RLock()
	if h.config != nil {
		storedEmbeddingKey = strings.TrimSpace(h.config.Knowledge.Embedding.APIKey)
		if eff, ok := h.config.EmbeddingOpenAIConfig(); ok {
			storedEmbeddingBaseURL = strings.TrimRight(eff.OpenAIBaseURL(), "/")
		}
		switch {
		case embeddingChannelID != "":
			ch, _, ok := h.config.AI.ResolveChannel(embeddingChannelID)
			if !ok {
				h.mu.RUnlock()
				c.JSON(http.StatusBadRequest, gin.H{"error": "The model channel selected for knowledge embeddings does not exist; refresh the configuration and select again"})
				return
			}
			storedBase = ch
		case requestChannelID != "":
			ch, _, ok := h.config.AI.ResolveChannel(requestChannelID)
			if !ok {
				h.mu.RUnlock()
				c.JSON(http.StatusBadRequest, gin.H{"error": "Channel no longer exists; refresh the configuration and try again"})
				return
			}
			storedBase = ch
		default:
			storedBase, _, _ = h.config.ResolveAIChannel("")
		}
	}
	h.mu.RUnlock()

	// Compatibility with legacy callers that pass explicit top-level openai connection fields.
	if strings.TrimSpace(req.OpenAI.Provider) != "" ||
		strings.TrimSpace(req.OpenAI.BaseURL) != "" ||
		strings.TrimSpace(req.OpenAI.APIKey) != "" ||
		strings.TrimSpace(req.OpenAI.Model) != "" {
		mainKey, mainErr := h.resolveProbeSecret(req.OpenAI.APIKey, selectedChannelID, req.OpenAI.BaseURL, "openai")
		if mainErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": mainErr.Error()})
			return
		}
		req.OpenAI.APIKey = mainKey
		effProvider := strings.TrimSpace(req.OpenAI.Provider)
		if effProvider == "" {
			effProvider = storedBase.Provider
		}
		effURL := strings.TrimSpace(req.OpenAI.BaseURL)
		if effURL == "" {
			effURL = storedBase.BaseURL
		}
		effKey := strings.TrimSpace(req.OpenAI.APIKey)
		if effKey == "" {
			effKey = storedBase.APIKey
		}
		if !sameChannelHeaderIdentity(effProvider, effURL, effKey, storedBase.Provider, storedBase.BaseURL, storedBase.APIKey) {
			storedBase.Headers = nil
		}
		if strings.TrimSpace(req.OpenAI.Provider) != "" {
			storedBase.Provider = strings.TrimSpace(req.OpenAI.Provider)
		}
		if strings.TrimSpace(req.OpenAI.BaseURL) != "" {
			storedBase.BaseURL = strings.TrimSpace(req.OpenAI.BaseURL)
		}
		if strings.TrimSpace(req.OpenAI.APIKey) != "" {
			storedBase.APIKey = strings.TrimSpace(req.OpenAI.APIKey)
		}
	}

	restoredSavedKey := false
	if req.Embedding.APIKey == maskedSecret {
		if storedEmbeddingKey == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Field api_key has no saved credential; enter a new value"})
			return
		}
		req.Embedding.APIKey = storedEmbeddingKey
		restoredSavedKey = true
	}

	effectiveOA := req.Embedding.OpenAICfgEffective(storedBase)
	if strings.TrimSpace(effectiveOA.Model) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Embedding model name cannot be empty"})
		return
	}
	if strings.TrimSpace(effectiveOA.APIKey) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "API Key cannot be empty (enter an embedding model API Key or reuse a configured AI channel)"})
		return
	}
	if restoredSavedKey && storedEmbeddingBaseURL != "" {
		effectiveBaseURL := strings.TrimRight(effectiveOA.OpenAIBaseURL(), "/")
		if effectiveBaseURL == "" {
			effectiveBaseURL = "https://api.openai.com/v1"
		}
		if effectiveBaseURL != storedEmbeddingBaseURL {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Embedding endpoint changed; re-enter the API key"})
			return
		}
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	start := time.Now()
	modelName, dims, err := knowledge.ProbeEmbedding(ctx, &config.KnowledgeConfig{
		Embedding: req.Embedding,
	}, &storedBase, h.logger)
	latency := time.Since(start)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"error":   "Connection failed: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success":    true,
		"model":      modelName,
		"dimensions": dims,
		"latency_ms": latency.Milliseconds(),
	})
}

// ApplyConfig applies configuration (reloads and restarts related services)
func (h *ConfigHandler) ApplyConfig(c *gin.Context) {
	// First check whether the knowledge base needs dynamic initialization (run outside the lock to avoid blocking other requests)
	var needInitKnowledge bool
	var knowledgeInitializer KnowledgeInitializer

	h.mu.RLock()
	needInitKnowledge = h.config.Knowledge.Enabled && h.knowledgeToolRegistrar == nil && h.knowledgeInitializer != nil
	if needInitKnowledge {
		knowledgeInitializer = h.knowledgeInitializer
	}
	h.mu.RUnlock()

	// Perform dynamic knowledge base initialization outside the lock if needed (this is time-consuming)
	if needInitKnowledge {
		h.logger.Info("Knowledge base changed from disabled to enabled; starting dynamic initialization of knowledge base components")
		if _, err := knowledgeInitializer(); err != nil {
			h.logger.Error("Failed to dynamically initialize knowledge base", zap.Error(err))
			if h.audit != nil {
				h.audit.RecordFail(c, "config", "apply", "Failed to apply configuration: initializing knowledge base", map[string]interface{}{"error": err.Error()})
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to initialize knowledge base: " + err.Error()})
			return
		}
		h.logger.Debug("Dynamic knowledge base initialization complete; tools registered")
	}

	// Check whether the effective embedding model/channel configuration changed (must run outside the lock to avoid blocking)
	var needReinitKnowledge bool
	var reinitKnowledgeInitializer KnowledgeInitializer
	h.mu.RLock()
	if h.config.Knowledge.Enabled && h.knowledgeInitializer != nil && h.lastEmbeddingSnapshot != nil {
		currentSnapshot := resolveEmbeddingRuntimeSnapshot(h.config)
		if !embeddingRuntimeSnapshotEqual(currentSnapshot, h.lastEmbeddingSnapshot) {
			needReinitKnowledge = true
			reinitKnowledgeInitializer = h.knowledgeInitializer
			h.logger.Info("Embedding model configuration changed; knowledge base components need to be reinitialized",
				zap.String("old_model", h.lastEmbeddingSnapshot.Model),
				zap.String("new_model", currentSnapshot.Model),
				zap.String("old_base_url", h.lastEmbeddingSnapshot.BaseURL),
				zap.String("new_base_url", currentSnapshot.BaseURL),
				zap.String("old_channel_id", h.lastEmbeddingSnapshot.ChannelID),
				zap.String("new_channel_id", currentSnapshot.ChannelID),
			)
		}
	}
	h.mu.RUnlock()

	// Reinitialize the knowledge base outside the lock if needed (embedding model configuration changed)
	if needReinitKnowledge {
		h.logger.Info("Starting reinitialization of knowledge base components (embedding model configuration changed)")
		if _, err := reinitKnowledgeInitializer(); err != nil {
			h.logger.Error("Failed to reinitialize knowledge base", zap.Error(err))
			if h.audit != nil {
				h.audit.RecordFail(c, "config", "apply", "Failed to apply configuration: reinitializing knowledge base", map[string]interface{}{"error": err.Error()})
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to reinitialize knowledge base: " + err.Error()})
			return
		}
		h.logger.Info("Knowledge base components reinitialized")
	}

	// C2: start/stop according to configuration before ClearTools (then c2ToolRegistrar registers MCP tools)
	h.mu.RLock()
	c2Rt := h.c2Runtime
	h.mu.RUnlock()
	if c2Rt != nil {
		if err := c2Rt.ReconcileC2AfterConfigApply(); err != nil {
			h.logger.Error("Failed to apply C2 configuration", zap.Error(err))
			if h.audit != nil {
				h.audit.RecordFail(c, "config", "apply", "Failed to apply configuration: C2", map[string]interface{}{"error": err.Error()})
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to start C2: " + err.Error()})
			return
		}
	}

	// Now acquire the write lock and perform the fast operations
	h.mu.Lock()
	defer h.mu.Unlock()

	// Update the recorded effective embedding runtime configuration (if the knowledge base is enabled)
	if h.config.Knowledge.Enabled {
		h.lastEmbeddingSnapshot = resolveEmbeddingRuntimeSnapshot(h.config)
		h.logger.Info("Updated recorded embedding model configuration")
	}

	// Reload tool configuration from the tools directory (adding/modifying/deleting YAML files no longer requires a restart)
	if err := config.ReloadSecurityToolsFromDir(h.config, h.configPath); err != nil {
		h.logger.Error("Failed to reload tool configuration", zap.Error(err))
		if h.audit != nil {
			h.audit.RecordFail(c, "config", "apply", "Failed to apply configuration: reloading tools", map[string]interface{}{"error": err.Error()})
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to reload tool configuration: " + err.Error()})
		return
	}
	h.logger.Debug("Reloaded tool configuration from the tools directory", zap.Int("tools_count", len(h.config.Security.Tools)))

	// Re-register tools (according to the new enabled status)
	h.logger.Debug("Re-registering tools")

	// Clear tools from the MCP server
	h.mcpServer.ClearTools()

	// Re-register security tools
	h.executor.SetProxyConfig(h.config.Proxy)
	h.executor.SetToolOutputMaxBytes(h.config.MultiAgent.Runtime.ReductionMaxLengthForTruncEffective())
	h.executor.SetToolOutputSpillRoot(h.config.MultiAgent.Runtime.ReductionRootDir)
	h.executor.RegisterTools(h.mcpServer)
	mcp.RegisterExecutionControlTools(h.mcpServer, h.externalMCPMgr)
	if h.webSearch != nil {
		h.webSearch.Register(h.mcpServer)
	}
	if h.operations != nil {
		h.operations.RegisterTools()
	}

	// Re-register vulnerability recording tools (built-in tools that must be registered)
	if h.vulnerabilityToolRegistrar != nil {
		h.logger.Info("Re-registering vulnerability recording tools")
		if err := h.vulnerabilityToolRegistrar(); err != nil {
			h.logger.Error("Failed to re-register vulnerability recording tools", zap.Error(err))
		} else {
			h.logger.Info("Vulnerability recording tools re-registered")
		}
	}

	// Re-register WebShell tools (built-in tools that must be registered)
	if h.webshellToolRegistrar != nil {
		h.logger.Info("Re-registering WebShell tools")
		if err := h.webshellToolRegistrar(); err != nil {
			h.logger.Error("Failed to re-register WebShell tools", zap.Error(err))
		} else {
			h.logger.Info("WebShell tools re-registered")
		}
	}

	// Re-register Skills tools (built-in tools that must be registered)
	if h.skillsToolRegistrar != nil {
		h.logger.Info("Re-registering Skills tools")
		if err := h.skillsToolRegistrar(); err != nil {
			h.logger.Error("Failed to re-register Skills tools", zap.Error(err))
		} else {
			h.logger.Info("Skills tools re-registered")
		}
	}

	// Re-register batch task MCP tools
	if h.batchTaskToolRegistrar != nil {
		h.logger.Info("Re-registering batch task MCP tools")
		if err := h.batchTaskToolRegistrar(); err != nil {
			h.logger.Error("Failed to re-register batch task MCP tools", zap.Error(err))
		} else {
			h.logger.Info("Batch task MCP tools re-registered")
		}
	}

	// Re-register ASM MCP tools (ApplyConfig clears tools first, so built-in ASM tools must be restored in sync)
	if h.asmToolRegistrar != nil {
		h.logger.Info("Re-registering ASM MCP tools")
		if err := h.asmToolRegistrar(); err != nil {
			h.logger.Error("Failed to re-register ASM MCP tools", zap.Error(err))
		} else {
			h.logger.Info("ASM MCP tools re-registered")
		}
	}

	// Re-register C2 MCP tools (only when C2 is started)
	if h.c2ToolRegistrar != nil {
		h.logger.Info("Re-registering C2 MCP tools")
		if err := h.c2ToolRegistrar(); err != nil {
			h.logger.Error("Failed to re-register C2 MCP tools", zap.Error(err))
		} else {
			h.logger.Info("C2 MCP tools processed")
		}
	}

	// If the knowledge base is enabled, re-register knowledge base tools
	if h.config.Knowledge.Enabled && h.knowledgeToolRegistrar != nil {
		h.logger.Info("Re-registering knowledge base tools")
		if err := h.knowledgeToolRegistrar(); err != nil {
			h.logger.Error("Failed to re-register knowledge base tools", zap.Error(err))
		} else {
			h.logger.Info("Knowledge base tools re-registered")
		}
	}

	// Update the Agent's OpenAI configuration
	if h.agent != nil {
		h.agent.UpdateConfig(&h.config.OpenAI)
		h.agent.UpdateMaxIterations(h.config.Agent.MaxIterations)
		h.agent.UpdateToolDescriptionMode(h.config.Security.ToolDescriptionMode)
		h.logger.Info("Agent configuration updated")
	}
	if h.mcpServer != nil {
		h.mcpServer.ConfigureHTTPToolCallTimeoutFromAgentMinutes(h.config.Agent.ToolTimeoutMinutes)
		h.mcpServer.ConfigureToolWaitTimeoutSeconds(h.config.Agent.ToolWaitTimeoutSeconds)
		h.mcpServer.ConfigureToolResultMaxBytes(h.config.MultiAgent.Runtime.ReductionMaxLengthForTruncEffective())
		h.mcpServer.ConfigureToolResultSpillRoot(h.config.MultiAgent.Runtime.ReductionRootDir)
	}
	if h.executor != nil {
		h.executor.SetToolOutputMaxBytes(h.config.MultiAgent.Runtime.ReductionMaxLengthForTruncEffective())
		h.executor.SetToolOutputSpillRoot(h.config.MultiAgent.Runtime.ReductionRootDir)
	}
	if h.externalMCPMgr != nil {
		h.externalMCPMgr.ConfigureToolWaitTimeoutSeconds(h.config.Agent.ToolWaitTimeoutSeconds)
		h.externalMCPMgr.ConfigureToolResultMaxBytes(h.config.MultiAgent.Runtime.ReductionMaxLengthForTruncEffective())
		h.externalMCPMgr.ConfigureToolResultSpillRoot(h.config.MultiAgent.Runtime.ReductionRootDir)
		h.externalMCPMgr.ConfigureResilience(mcp.ExternalMCPResilienceConfig{
			MaxConcurrentPerServer:  h.config.Agent.ExternalMCPMaxConcurrentPerServer,
			MaxConcurrentTotal:      h.config.Agent.ExternalMCPMaxConcurrentTotal,
			CircuitFailureThreshold: h.config.Agent.ExternalMCPCircuitFailureThreshold,
			CircuitCooldown:         time.Duration(h.config.Agent.ExternalMCPCircuitCooldownSeconds) * time.Second,
		})
	}

	// Update AttackChainHandler's OpenAI and runtime configuration
	if h.attackChainHandler != nil {
		if rtUpdater, ok := h.attackChainHandler.(interface {
			SetAgentRuntime(config.AgentRuntimeConfig)
		}); ok {
			rtUpdater.SetAgentRuntime(h.config.AgentRuntime)
		}
		h.attackChainHandler.UpdateConfig(&h.config.OpenAI)
		h.logger.Info("AttackChainHandler configuration updated")
	}

	// Update retriever configuration (if the knowledge base is enabled)
	if h.config.Knowledge.Enabled && h.retrieverUpdater != nil {
		if rtUpdater, ok := h.retrieverUpdater.(interface {
			SetAgentRuntime(config.AgentRuntimeConfig)
		}); ok {
			rtUpdater.SetAgentRuntime(h.config.AgentRuntime)
		}
		retrievalConfig := knowledge.RetrievalConfigFromYAML(h.config.Knowledge.Retrieval)
		h.retrieverUpdater.UpdateConfig(retrievalConfig)
		h.logger.Info("Retriever configuration updated",
			zap.Int("top_k", retrievalConfig.TopK),
			zap.Float64("similarity_threshold", retrievalConfig.SimilarityThreshold),
		)
	}

	// Update the recorded embedding model configuration (if the knowledge base is enabled)
	if h.config.Knowledge.Enabled {
		h.lastEmbeddingSnapshot = resolveEmbeddingRuntimeSnapshot(h.config)
	}

	// Restart DingTalk/Lark long connections so robot configuration changes from the frontend take effect immediately (without restarting the service)
	if h.robotRestarter != nil {
		h.robotRestarter.RestartRobotConnections()
		h.logger.Info("Triggered robot connection restart (DingTalk/Lark)")
	}

	h.logger.Info("Configuration applied",
		zap.Int("tools_count", len(h.config.Security.Tools)),
	)

	if h.audit != nil {
		h.audit.Record(c, audit.Entry{
			Category: "config",
			Action:   "apply",
			Result:   "success",
			Message:  "Configuration applied",
			Detail: map[string]interface{}{
				"tools_count":       len(h.config.Security.Tools),
				"knowledge_enabled": h.config.Knowledge.Enabled,
				"c2_enabled":        h.config.C2.EnabledEffective(),
			},
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"message":     "Configuration applied",
		"tools_count": len(h.config.Security.Tools),
	})
}

// SetUpdateSource records the one-click update source (a single repository URL; empty = revert to the official repository).
// Uses the same write path as other settings: back up the old file, modify only the update section of the YAML document, and write atomically.
func (h *ConfigHandler) SetUpdateSource(repo string) error {
	h.mu.RLock()
	cur := h.config.Update
	h.mu.RUnlock()
	cur.Repo = repo
	return h.SetUpdateConfig(cur)
}

// SetUpdateConfig records the one-click update repository URL, target branch, and optional update proxy (leave blank to revert to the official repository/default branch/system environment respectively).
func (h *ConfigHandler) SetUpdateConfig(cfg config.UpdateConfig) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	previous := h.config.Update
	h.config.Update = config.UpdateConfig{
		Repo:    strings.TrimSpace(cfg.Repo),
		Channel: strings.ToLower(strings.TrimSpace(cfg.Channel)),
		Branch:  strings.TrimSpace(cfg.Branch),
		Proxy:   strings.TrimSpace(cfg.Proxy),
	}
	if err := h.saveConfig(); err != nil {
		h.config.Update = previous
		return err
	}
	return nil
}

// UpdateSource reads the current configured update source URL (under a read lock; the update handler reads it per request, so saves take effect immediately).
func (h *ConfigHandler) UpdateSource() string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.config.Update.Repo
}

// GetUpdateConfig reads the currently configured update repository and target branch.
func (h *ConfigHandler) GetUpdateConfig() config.UpdateConfig {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.config.Update
}

// saveConfig saves configuration to file
func (h *ConfigHandler) saveConfig() error {
	configFileMu.Lock()
	defer configFileMu.Unlock()
	h.config.NormalizeAIProviderProfiles()

	// Read the existing configuration file and create a backup
	data, err := os.ReadFile(h.configPath)
	if err != nil {
		return fmt.Errorf("Failed to read configuration file: %w", err)
	}

	if err := os.WriteFile(h.configPath+".backup", data, 0644); err != nil {
		h.logger.Warn("Failed to create configuration backup", zap.Error(err))
	}

	root, err := loadYAMLDocument(h.configPath)
	if err != nil {
		return fmt.Errorf("Failed to parse configuration file: %w", err)
	}

	updateProxyConfig(root, h.config.Proxy)
	updateAgentConfig(root, h.config.Agent)
	updateAgentRuntimeConfig(root, h.config.AgentRuntime)
	updateMCPConfig(root, h.config.MCP)
	if err := updateAIConfig(root, h.config.AI); err != nil {
		return err
	}
	removeKeyFromMap(root.Content[0], "openai")
	updateVisionConfig(root, h.config.Vision)
	updateUpdateSourceConfig(root, h.config.Update)
	updateFOFAConfig(root, h.config.FOFA)
	updateSpaceSearchConfig(root, "zoomeye", h.config.ZoomEye)
	updateSpaceSearchConfig(root, "quake", h.config.Quake)
	updateSpaceSearchConfig(root, "shodan", h.config.Shodan)
	updateKnowledgeConfig(root, h.config.Knowledge)
	updateC2Config(root, h.config.C2)
	updateRobotsConfig(root, h.config.Robots)
	updateHitlConfig(root, h.config.Hitl)
	updateStorageConfig(root, h.config.Storage)
	updateMultiAgentConfig(root, h.config.MultiAgent)
	// Update external MCP configuration (using the function from external_mcp.go, callable directly within the same package)
	updateExternalMCPConfig(root, h.config.ExternalMCP)

	if err := writeYAMLDocument(h.configPath, root); err != nil {
		return fmt.Errorf("Failed to save configuration file: %w", err)
	}

	// Update the enabled status in tool configuration files
	if h.config.Security.ToolsDir != "" {
		configDir := filepath.Dir(h.configPath)
		toolsDir := h.config.Security.ToolsDir
		if !filepath.IsAbs(toolsDir) {
			toolsDir = filepath.Join(configDir, toolsDir)
		}

		for _, tool := range h.config.Security.Tools {
			toolFile := filepath.Join(toolsDir, tool.Name+".yaml")
			// Check whether the file exists
			if _, err := os.Stat(toolFile); os.IsNotExist(err) {
				// Try the .yml extension
				toolFile = filepath.Join(toolsDir, tool.Name+".yml")
				if _, err := os.Stat(toolFile); os.IsNotExist(err) {
					h.logger.Warn("Tool configuration file does not exist", zap.String("tool", tool.Name))
					continue
				}
			}

			toolDoc, err := loadYAMLDocument(toolFile)
			if err != nil {
				h.logger.Warn("Failed to parse tool configuration", zap.String("tool", tool.Name), zap.Error(err))
				continue
			}

			setBoolInMap(toolDoc.Content[0], "enabled", tool.Enabled)

			if err := writeYAMLDocument(toolFile, toolDoc); err != nil {
				h.logger.Warn("Failed to save tool configuration file", zap.String("tool", tool.Name), zap.Error(err))
				continue
			}

			h.logger.Info("Updating tool configuration", zap.String("tool", tool.Name), zap.Bool("enabled", tool.Enabled))
		}
	}

	h.logger.Info("Configuration saved", zap.String("path", h.configPath))
	return nil
}

func loadYAMLDocument(path string) (*yaml.Node, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	if len(bytes.TrimSpace(data)) == 0 {
		return newEmptyYAMLDocument(), nil
	}

	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}

	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return newEmptyYAMLDocument(), nil
	}

	if doc.Content[0].Kind != yaml.MappingNode {
		root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		doc.Content = []*yaml.Node{root}
	}

	return &doc, nil
}

func newEmptyYAMLDocument() *yaml.Node {
	root := &yaml.Node{
		Kind:    yaml.DocumentNode,
		Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}},
	}
	return root
}

func writeYAMLDocument(path string, doc *yaml.Node) error {
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(2)
	if err := encoder.Encode(doc); err != nil {
		return err
	}
	if err := encoder.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0644)
}

func updateAgentConfig(doc *yaml.Node, agent config.AgentConfig) {
	root := doc.Content[0]
	agentNode := ensureMap(root, "agent")
	setIntInMap(agentNode, "max_iterations", agent.MaxIterations)
	setIntInMap(agentNode, "tool_timeout_minutes", agent.ToolTimeoutMinutes)
	setIntInMap(agentNode, "tool_wait_timeout_seconds", agent.ToolWaitTimeoutSeconds)
	setIntInMap(agentNode, "external_mcp_max_concurrent_per_server", agent.ExternalMCPMaxConcurrentPerServer)
	setIntInMap(agentNode, "external_mcp_max_concurrent_total", agent.ExternalMCPMaxConcurrentTotal)
	setIntInMap(agentNode, "external_mcp_circuit_failure_threshold", agent.ExternalMCPCircuitFailureThreshold)
	setIntInMap(agentNode, "external_mcp_circuit_cooldown_seconds", agent.ExternalMCPCircuitCooldownSeconds)
	setStringInMap(agentNode, "system_prompt_path", agent.SystemPromptPath)
}

func updateMCPConfig(doc *yaml.Node, cfg config.MCPConfig) {
	root := doc.Content[0]
	mcpNode := ensureMap(root, "mcp")
	setBoolInMap(mcpNode, "enabled", cfg.Enabled)
	setStringInMap(mcpNode, "host", cfg.Host)
	setIntInMap(mcpNode, "port", cfg.Port)
}

// updateUpdateSourceConfig writes the one-click update source (repo, channel, branch, and proxy fields in the update section).
// Remove the entire section when all values are default/empty (or channel is only the default stable with no other custom entries); at runtime the official repository stable release and system environment are used.
func updateUpdateSourceConfig(doc *yaml.Node, cfg config.UpdateConfig) {
	root := doc.Content[0]
	repo := strings.TrimSpace(cfg.Repo)
	channel := strings.ToLower(strings.TrimSpace(cfg.Channel))
	branch := strings.TrimSpace(cfg.Branch)
	proxy := strings.TrimSpace(cfg.Proxy)
	if repo == "" && branch == "" && proxy == "" && (channel == "" || channel == "stable") {
		removeKeyFromMap(root, "update")
		return
	}
	node := ensureMap(root, "update")
	if repo != "" {
		setStringInMap(node, "repo", repo)
	} else {
		removeKeyFromMap(node, "repo")
	}
	if channel != "" {
		setStringInMap(node, "channel", channel)
	} else {
		removeKeyFromMap(node, "channel")
	}
	if branch != "" {
		setStringInMap(node, "branch", branch)
	} else {
		removeKeyFromMap(node, "branch")
	}
	if proxy != "" {
		setStringInMap(node, "proxy", proxy)
	} else {
		removeKeyFromMap(node, "proxy")
	}
}

func updateVisionConfig(doc *yaml.Node, cfg config.VisionConfig) {
	root := doc.Content[0]
	visionNode := ensureMap(root, "vision")
	setBoolInMap(visionNode, "enabled", cfg.Enabled)
	if chID := strings.TrimSpace(cfg.ChannelID); chID != "" {
		setStringInMap(visionNode, "channel_id", chID)
	} else {
		removeKeyFromMap(visionNode, "channel_id")
	}
	setStringInMap(visionNode, "api_key", strings.TrimSpace(cfg.APIKey))
	setStringInMap(visionNode, "base_url", strings.TrimSpace(cfg.BaseURL))
	setStringInMap(visionNode, "model", strings.TrimSpace(cfg.Model))
	setStringInMap(visionNode, "provider", strings.TrimSpace(cfg.Provider))
	if cfg.TimeoutSeconds > 0 {
		setIntInMap(visionNode, "timeout_seconds", cfg.TimeoutSeconds)
	} else {
		removeKeyFromMap(visionNode, "timeout_seconds")
	}
	if cfg.MaxImageBytes > 0 {
		setIntInMap(visionNode, "max_image_bytes", int(cfg.MaxImageBytes))
	} else {
		removeKeyFromMap(visionNode, "max_image_bytes")
	}
	if cfg.MaxDimension > 0 {
		setIntInMap(visionNode, "max_dimension", cfg.MaxDimension)
	} else {
		removeKeyFromMap(visionNode, "max_dimension")
	}
	if cfg.JPEGQuality > 0 {
		setIntInMap(visionNode, "jpeg_quality", cfg.JPEGQuality)
	} else {
		removeKeyFromMap(visionNode, "jpeg_quality")
	}
	if cfg.MaxPayloadBytes > 0 {
		setIntInMap(visionNode, "max_payload_bytes", int(cfg.MaxPayloadBytes))
	} else {
		removeKeyFromMap(visionNode, "max_payload_bytes")
	}
	setIntInMap(visionNode, "skip_preprocess_below_bytes", int(cfg.SkipPreprocessBelowBytes))
	if strings.TrimSpace(cfg.Detail) != "" {
		setStringInMap(visionNode, "detail", strings.TrimSpace(cfg.Detail))
	} else {
		removeKeyFromMap(visionNode, "detail")
	}
}

func updateOpenAIConfig(doc *yaml.Node, cfg config.OpenAIConfig) {
	root := doc.Content[0]
	openaiNode := ensureMap(root, "openai")
	if cfg.Provider != "" {
		setStringInMap(openaiNode, "provider", cfg.Provider)
	}
	setStringInMap(openaiNode, "api_key", cfg.APIKey)
	setStringInMap(openaiNode, "base_url", cfg.BaseURL)
	setStringInMap(openaiNode, "model", cfg.Model)
	if cfg.ImageInput != "" {
		setStringInMap(openaiNode, "image_input", cfg.ImageInput)
	} else {
		removeKeyFromMap(openaiNode, "image_input")
	}
	setStringMapInMap(openaiNode, "headers", cfg.Headers)
	if cfg.MaxTotalTokens > 0 {
		setIntInMap(openaiNode, "max_total_tokens", cfg.MaxTotalTokens)
	}
	if cfg.ContextWindow > 0 {
		setIntInMap(openaiNode, "context_window", cfg.ContextWindow)
	} else {
		removeKeyFromMap(openaiNode, "context_window")
	}
	if profile := config.NormalizeContextProfile(cfg.ContextProfile); profile != "" {
		setStringInMap(openaiNode, "context_profile", profile)
	} else {
		removeKeyFromMap(openaiNode, "context_profile")
	}
	rn := ensureMap(openaiNode, "reasoning")
	if strings.TrimSpace(cfg.Reasoning.Mode) != "" {
		setStringInMap(rn, "mode", cfg.Reasoning.Mode)
	}
	if strings.TrimSpace(cfg.Reasoning.Effort) != "" {
		setStringInMap(rn, "effort", cfg.Reasoning.Effort)
	}
	if cfg.Reasoning.AllowClientReasoning != nil {
		setBoolInMap(rn, "allow_client_reasoning", *cfg.Reasoning.AllowClientReasoning)
	}
	if strings.TrimSpace(cfg.Reasoning.Profile) != "" {
		setStringInMap(rn, "profile", cfg.Reasoning.Profile)
	}
}

func updateAIConfig(doc *yaml.Node, cfg config.AIConfig) error {
	root := doc.Content[0]
	aiNode := ensureMap(root, "ai")
	if strings.TrimSpace(cfg.DefaultChannel) != "" {
		setStringInMap(aiNode, "default_channel", config.NormalizeAIChannelID(cfg.DefaultChannel))
	}
	channelsNode := ensureMap(aiNode, "channels")
	channelsNode.Content = nil
	normalized := make(map[string]config.AIChannelConfig, len(cfg.Channels))
	ids := make([]string, 0, len(cfg.Channels))
	for id, ch := range cfg.Channels {
		nid := config.NormalizeAIChannelID(id)
		if nid == "" {
			continue
		}
		if _, exists := normalized[nid]; !exists {
			ids = append(ids, nid)
		}
		normalized[nid] = ch
	}
	sort.Strings(ids)
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		ch := normalized[id]
		keyNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: id}
		channelNode := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		channelsNode.Content = append(channelsNode.Content, keyNode, channelNode)
		setStringInMap(channelNode, "name", ch.Name)
		if strings.TrimSpace(ch.Provider) != "" {
			setStringInMap(channelNode, "provider", ch.Provider)
		}
		setStringInMap(channelNode, "api_key", ch.APIKey)
		setStringInMap(channelNode, "base_url", ch.BaseURL)
		setStringInMap(channelNode, "model", ch.Model)
		if ch.ImageInput != "" {
			setStringInMap(channelNode, "image_input", ch.ImageInput)
		}
		setStringMapInMap(channelNode, "headers", ch.Headers)
		if ch.MaxTotalTokens > 0 {
			setIntInMap(channelNode, "max_total_tokens", ch.MaxTotalTokens)
		}
		if ch.MaxCompletionTokens > 0 {
			setIntInMap(channelNode, "max_completion_tokens", ch.MaxCompletionTokens)
		}
		if ch.ContextWindow > 0 {
			setIntInMap(channelNode, "context_window", ch.ContextWindow)
		} else {
			removeKeyFromMap(channelNode, "context_window")
		}
		if profile := config.NormalizeContextProfile(ch.ContextProfile); profile != "" {
			setStringInMap(channelNode, "context_profile", profile)
		} else {
			removeKeyFromMap(channelNode, "context_profile")
		}
		rn := ensureMap(channelNode, "reasoning")
		if strings.TrimSpace(ch.Reasoning.Mode) != "" {
			setStringInMap(rn, "mode", ch.Reasoning.Mode)
		}
		if strings.TrimSpace(ch.Reasoning.Effort) != "" {
			setStringInMap(rn, "effort", ch.Reasoning.Effort)
		}
		if ch.Reasoning.AllowClientReasoning != nil {
			setBoolInMap(rn, "allow_client_reasoning", *ch.Reasoning.AllowClientReasoning)
		}
		if strings.TrimSpace(ch.Reasoning.Profile) != "" {
			setStringInMap(rn, "profile", ch.Reasoning.Profile)
		}
		if len(ch.Reasoning.ExtraRequestFields) > 0 {
			_, value := ensureKeyValue(rn, "extra_request_fields")
			if err := value.Encode(ch.Reasoning.ExtraRequestFields); err != nil {
				return fmt.Errorf("Failed to save extra request fields for AI channel %s: %w", id, err)
			}
		}
		if len(rn.Content) == 0 {
			removeKeyFromMap(channelNode, "reasoning")
		}
	}
	return nil
}

func updateFOFAConfig(doc *yaml.Node, cfg config.FofaConfig) {
	root := doc.Content[0]
	fofaNode := ensureMap(root, "fofa")
	setStringInMap(fofaNode, "base_url", cfg.BaseURL)
	removeKeyFromMap(fofaNode, "email")
	setStringInMap(fofaNode, "api_key", cfg.APIKey)
}

func updateSpaceSearchConfig(doc *yaml.Node, key string, cfg config.SpaceSearchConfig) {
	root := doc.Content[0]
	node := ensureMap(root, key)
	setStringInMap(node, "base_url", cfg.BaseURL)
	setStringInMap(node, "api_key", cfg.APIKey)
}

func updateKnowledgeConfig(doc *yaml.Node, cfg config.KnowledgeConfig) {
	root := doc.Content[0]
	knowledgeNode := ensureMap(root, "knowledge")
	setBoolInMap(knowledgeNode, "enabled", cfg.Enabled)
	setStringInMap(knowledgeNode, "base_path", cfg.BasePath)

	// Update embedding configuration
	embeddingNode := ensureMap(knowledgeNode, "embedding")
	if chID := strings.TrimSpace(cfg.Embedding.ChannelID); chID != "" {
		setStringInMap(embeddingNode, "channel_id", chID)
	} else {
		removeKeyFromMap(embeddingNode, "channel_id")
	}
	setStringInMap(embeddingNode, "provider", strings.TrimSpace(cfg.Embedding.Provider))
	setStringInMap(embeddingNode, "model", strings.TrimSpace(cfg.Embedding.Model))
	setStringInMap(embeddingNode, "base_url", strings.TrimSpace(cfg.Embedding.BaseURL))
	setStringInMap(embeddingNode, "api_key", strings.TrimSpace(cfg.Embedding.APIKey))

	// Update retrieval configuration
	retrievalNode := ensureMap(knowledgeNode, "retrieval")
	setIntInMap(retrievalNode, "top_k", cfg.Retrieval.TopK)
	setFloatInMap(retrievalNode, "similarity_threshold", cfg.Retrieval.SimilarityThreshold)
	setStringInMap(retrievalNode, "sub_index_filter", cfg.Retrieval.SubIndexFilter)
	mqNode := ensureMap(retrievalNode, "multi_query")
	setIntInMap(mqNode, "max_queries", cfg.Retrieval.MultiQuery.MaxQueries)
	rerankNode := ensureMap(retrievalNode, "rerank")
	setStringInMap(rerankNode, "provider", cfg.Retrieval.Rerank.Provider)
	setStringInMap(rerankNode, "model", cfg.Retrieval.Rerank.Model)
	setStringInMap(rerankNode, "base_url", cfg.Retrieval.Rerank.BaseURL)
	setStringInMap(rerankNode, "api_key", cfg.Retrieval.Rerank.APIKey)
	postNode := ensureMap(retrievalNode, "post_retrieve")
	setIntInMap(postNode, "prefetch_top_k", cfg.Retrieval.PostRetrieve.PrefetchTopK)
	setIntInMap(postNode, "max_context_chars", cfg.Retrieval.PostRetrieve.MaxContextChars)
	setIntInMap(postNode, "max_context_tokens", cfg.Retrieval.PostRetrieve.MaxContextTokens)

	// Update indexing configuration
	indexingNode := ensureMap(knowledgeNode, "indexing")
	setStringInMap(indexingNode, "chunk_strategy", cfg.Indexing.ChunkStrategy)
	setIntInMap(indexingNode, "request_timeout_seconds", cfg.Indexing.RequestTimeoutSeconds)
	setIntInMap(indexingNode, "chunk_size", cfg.Indexing.ChunkSize)
	setIntInMap(indexingNode, "chunk_overlap", cfg.Indexing.ChunkOverlap)
	setIntInMap(indexingNode, "max_chunks_per_item", cfg.Indexing.MaxChunksPerItem)
	setBoolInMap(indexingNode, "prefer_source_file", cfg.Indexing.PreferSourceFile)
	setIntInMap(indexingNode, "batch_size", cfg.Indexing.BatchSize)
	setStringSliceInMap(indexingNode, "sub_indexes", cfg.Indexing.SubIndexes)
	setIntInMap(indexingNode, "max_rpm", cfg.Indexing.MaxRPM)
	setIntInMap(indexingNode, "rate_limit_delay_ms", cfg.Indexing.RateLimitDelayMs)
	setIntInMap(indexingNode, "max_retries", cfg.Indexing.MaxRetries)
	setIntInMap(indexingNode, "retry_delay_ms", cfg.Indexing.RetryDelayMs)
}

func updateC2Config(doc *yaml.Node, cfg config.C2Config) {
	root := doc.Content[0]
	c2Node := ensureMap(root, "c2")
	setBoolInMap(c2Node, "enabled", cfg.EnabledEffective())
}

func mergeHitlToolWhitelistSlice(existing, add []string) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0, len(existing)+len(add))
	for _, list := range [][]string{existing, add} {
		for _, t := range list {
			n := strings.ToLower(strings.TrimSpace(t))
			if n == "" {
				continue
			}
			if _, ok := seen[n]; ok {
				continue
			}
			seen[n] = struct{}{}
			out = append(out, strings.TrimSpace(t))
		}
	}
	return out
}

// SetHitlToolWhitelist writes the entire global approval-exempt tool whitelist to config.yaml (replaces rather than merges).
func (h *ConfigHandler) SetHitlToolWhitelist(tools []string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.config.Hitl.ToolWhitelist = mergeHitlToolWhitelistSlice(nil, tools)
	if err := h.saveConfig(); err != nil {
		return err
	}
	h.logger.Info("HITL global tool whitelist written to configuration file",
		zap.Int("count", len(h.config.Hitl.ToolWhitelist)),
	)
	return nil
}

// MergeHitlToolWhitelistIntoConfig merges approval-exempt tool names submitted from the conversation sidebar into the in-memory configuration and writes them to config.yaml (using the same deduplication rule as the global whitelist: lowercase keys, preserving the original casing of the first occurrence).
func (h *ConfigHandler) MergeHitlToolWhitelistIntoConfig(add []string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	merged := mergeHitlToolWhitelistSlice(h.config.Hitl.ToolWhitelist, add)
	h.config.Hitl.ToolWhitelist = merged
	if err := h.saveConfig(); err != nil {
		return err
	}
	h.logger.Info("HITL global tool whitelist merged into configuration file",
		zap.Int("count", len(merged)),
	)
	return nil
}

func updateHitlConfig(doc *yaml.Node, cfg config.HitlConfig) {
	root := doc.Content[0]
	hitlNode := ensureMap(root, "hitl")
	setStringInMap(hitlNode, "audit_backend", cfg.EffectiveAuditBackend())
	auditModelNode := ensureMap(hitlNode, "audit_model")
	setStringInMap(auditModelNode, "provider", cfg.AuditModel.Provider)
	setStringInMap(auditModelNode, "base_url", cfg.AuditModel.BaseURL)
	setStringInMap(auditModelNode, "api_key", cfg.AuditModel.APIKey)
	setStringInMap(auditModelNode, "model", cfg.AuditModel.Model)
	setStringMapInMap(auditModelNode, "headers", cfg.AuditModel.Headers)
	setStringInMap(ensureMap(auditModelNode, "reasoning"), "profile", cfg.AuditModel.Reasoning.Profile)
	// Flow style [a, b, c] displays on one line, saving lines over block sequences when there are many tools
	setFlowStringSliceInMap(hitlNode, "tool_whitelist", cfg.ToolWhitelist)
	setStringInMap(hitlNode, "default_mode", cfg.EffectiveDefaultMode())
	setStringInMap(hitlNode, "default_reviewer", cfg.EffectiveDefaultReviewer())
	setIntInMap(hitlNode, "default_timeout_seconds", cfg.EffectiveDefaultTimeoutSeconds())
	setIntInMap(hitlNode, "retention_days", cfg.RetentionDaysEffective())
	setStringInMap(hitlNode, "audit_agent_prompt", cfg.AuditAgentPrompt)
	setStringInMap(hitlNode, "audit_agent_prompt_review_edit", cfg.AuditAgentPromptReviewEdit)
}

// updateStorageConfig writes the workspace cleanup policy back to config.yaml, preserving the rest of the file and its comments.
func updateStorageConfig(doc *yaml.Node, cfg config.StorageConfig) {
	root := doc.Content[0]
	storageNode := ensureMap(root, "storage")
	setBoolInMap(storageNode, "auto_clean", cfg.AutoCleanEffective())
	setIntInMap(storageNode, "interval_minutes", cfg.IntervalMinutesEffective())
	setIntInMap(storageNode, "orphan_grace_days", cfg.OrphanGraceDaysEffective())
	setIntInMap(storageNode, "active_grace_hours", cfg.ActiveGraceHoursEffective())

	// Output in a fixed order so the entire file is not reordered on each save due to map iteration order.
	categoriesNode := ensureMap(storageNode, "categories")
	for _, key := range config.StorageCategoryOrder {
		categoryNode := ensureMap(categoriesNode, key)
		setBoolInMap(categoryNode, "enabled", cfg.CategoryEnabled(key))
		setIntInMap(categoryNode, "retention_days", cfg.CategoryRetentionDays(key))
	}
}

// UpdateHitlDefaultConfig updates the global default human-in-the-loop configuration and writes it to config.yaml.
func (h *ConfigHandler) UpdateHitlDefaultConfig(mode, reviewer string, timeoutSeconds int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.config.Hitl.DefaultMode = config.HitlConfig{DefaultMode: mode}.EffectiveDefaultMode()
	h.config.Hitl.DefaultReviewer = config.HitlConfig{DefaultReviewer: reviewer}.EffectiveDefaultReviewer()
	if timeoutSeconds < 0 {
		timeoutSeconds = 0
	}
	h.config.Hitl.DefaultTimeoutSeconds = &timeoutSeconds
	if err := h.saveConfig(); err != nil {
		return err
	}
	h.logger.Info("HITL global default configuration written to configuration file",
		zap.String("default_mode", h.config.Hitl.DefaultMode),
		zap.String("default_reviewer", h.config.Hitl.DefaultReviewer),
		zap.Int("default_timeout_seconds", timeoutSeconds),
	)
	return nil
}

// UpdateHitlDefaultReviewer updates the global default reviewer and writes it to config.yaml.
func (h *ConfigHandler) UpdateHitlDefaultReviewer(reviewer string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.config.Hitl.DefaultReviewer = config.HitlConfig{DefaultReviewer: reviewer}.EffectiveDefaultReviewer()
	if err := h.saveConfig(); err != nil {
		return err
	}
	h.logger.Info("HITL global default reviewer written to configuration file", zap.String("default_reviewer", h.config.Hitl.DefaultReviewer))
	return nil
}

// UpdateHitlAuditAgentStrategy updates the two audit agent prompts (approval and review-edit) and writes them to config.yaml.
func (h *ConfigHandler) UpdateHitlAuditAgentStrategy(approvalPrompt, reviewEditPrompt string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.config.Hitl.AuditAgentPrompt = strings.TrimSpace(approvalPrompt)
	h.config.Hitl.AuditAgentPromptReviewEdit = strings.TrimSpace(reviewEditPrompt)
	if err := h.saveConfig(); err != nil {
		return err
	}
	h.logger.Info("HITL audit agent prompts written to configuration file")
	return nil
}

func updateRobotsConfig(doc *yaml.Node, cfg config.RobotsConfig) {
	root := doc.Content[0]
	robotsNode := ensureMap(root, "robots")

	if cfg.Session.StrictUserIdentity != nil {
		sessionNode := ensureMap(robotsNode, "session")
		setBoolInMap(sessionNode, "strict_user_identity", *cfg.Session.StrictUserIdentity)
	}

	wechatNode := ensureMap(robotsNode, "wechat")
	setBoolInMap(wechatNode, "enabled", cfg.Wechat.Enabled)
	setStringInMap(wechatNode, "bot_token", cfg.Wechat.BotToken)
	setStringInMap(wechatNode, "ilink_bot_id", cfg.Wechat.ILinkBotID)
	setStringInMap(wechatNode, "ilink_user_id", cfg.Wechat.ILinkUserID)
	setStringInMap(wechatNode, "base_url", cfg.Wechat.BaseURL)
	setStringInMap(wechatNode, "bot_type", cfg.Wechat.BotType)
	setStringInMap(wechatNode, "bot_agent", cfg.Wechat.BotAgent)

	wecomNode := ensureMap(robotsNode, "wecom")
	setBoolInMap(wecomNode, "enabled", cfg.Wecom.Enabled)
	setStringInMap(wecomNode, "token", cfg.Wecom.Token)
	setStringInMap(wecomNode, "encoding_aes_key", cfg.Wecom.EncodingAESKey)
	setStringInMap(wecomNode, "corp_id", cfg.Wecom.CorpID)
	setStringInMap(wecomNode, "secret", cfg.Wecom.Secret)
	setIntInMap(wecomNode, "agent_id", int(cfg.Wecom.AgentID))

	dingtalkNode := ensureMap(robotsNode, "dingtalk")
	setBoolInMap(dingtalkNode, "enabled", cfg.Dingtalk.Enabled)
	setStringInMap(dingtalkNode, "client_id", cfg.Dingtalk.ClientID)
	setStringInMap(dingtalkNode, "client_secret", cfg.Dingtalk.ClientSecret)
	setBoolInMap(dingtalkNode, "allow_conversation_id_fallback", cfg.Dingtalk.AllowConversationIDFallback)

	larkNode := ensureMap(robotsNode, "lark")
	setBoolInMap(larkNode, "enabled", cfg.Lark.Enabled)
	setStringInMap(larkNode, "app_id", cfg.Lark.AppID)
	setStringInMap(larkNode, "app_secret", cfg.Lark.AppSecret)
	setStringInMap(larkNode, "verify_token", cfg.Lark.VerifyToken)
	setBoolInMap(larkNode, "allow_chat_id_fallback", cfg.Lark.AllowChatIDFallback)

	telegramNode := ensureMap(robotsNode, "telegram")
	setBoolInMap(telegramNode, "enabled", cfg.Telegram.Enabled)
	setStringInMap(telegramNode, "bot_token", cfg.Telegram.BotToken)
	setStringInMap(telegramNode, "bot_username", cfg.Telegram.BotUsername)
	setBoolInMap(telegramNode, "allow_group_messages", cfg.Telegram.AllowGroupMessages)

	slackNode := ensureMap(robotsNode, "slack")
	setBoolInMap(slackNode, "enabled", cfg.Slack.Enabled)
	setStringInMap(slackNode, "bot_token", cfg.Slack.BotToken)
	setStringInMap(slackNode, "app_token", cfg.Slack.AppToken)

	discordNode := ensureMap(robotsNode, "discord")
	setBoolInMap(discordNode, "enabled", cfg.Discord.Enabled)
	setStringInMap(discordNode, "bot_token", cfg.Discord.BotToken)
	setBoolInMap(discordNode, "allow_guild_messages", cfg.Discord.AllowGuildMessages)

	qqNode := ensureMap(robotsNode, "qq")
	setBoolInMap(qqNode, "enabled", cfg.QQ.Enabled)
	setStringInMap(qqNode, "app_id", cfg.QQ.AppID)
	setStringInMap(qqNode, "client_secret", cfg.QQ.ClientSecret)
	setBoolInMap(qqNode, "sandbox", cfg.QQ.Sandbox)
}

func updateMultiAgentConfig(doc *yaml.Node, cfg config.MultiAgentConfig) {
	root := doc.Content[0]
	maNode := ensureMap(root, "multi_agent")
	setBoolInMap(maNode, "enabled", cfg.Enabled)
	setStringInMap(maNode, "robot_default_agent_mode", config.NormalizeRobotAgentMode(cfg))
	setBoolInMap(maNode, "batch_use_multi_agent", cfg.BatchUseMultiAgent)
	setIntInMap(maNode, "plan_execute_loop_max_iterations", cfg.PlanExecuteLoopMaxIterations)
	migrateConfigMapKey(maNode, "eino_middleware", "runtime")
	migrateConfigMapKey(maNode, "eino_skills", "skills")
	removeKeyFromMap(maNode, "eino_callbacks")
	mwNode := ensureMap(maNode, "runtime")
	for _, key := range []string{"summarization_user_intent_ledger_max_runes", "summarization_user_intent_ledger_entry_max_runes", "latest_user_message_max_runes", "latest_user_message_head_runes", "latest_user_message_tail_runes"} {
		removeKeyFromMap(mwNode, key)
	}
	setIntInMap(mwNode, "model_retry_max_retries", cfg.Runtime.ModelRetryMaxRetries)
	setIntInMap(mwNode, "model_retry_max_backoff_sec", cfg.Runtime.ModelRetryMaxBackoffSec)
	setFlowStringSliceInMap(mwNode, "model_failover_channels", dedupeTrimmedStringList(cfg.Runtime.ModelFailoverChannels))
	setIntInMap(mwNode, "model_failover_max_retries", cfg.Runtime.ModelFailoverMaxRetries)
	setFlowStringSliceInMap(mwNode, "tool_search_always_visible_tools", dedupeToolNameList(cfg.Runtime.ToolSearchAlwaysVisibleTools))
}

func dedupeToolNameList(in []string) []string {
	return dedupeTrimmedStringList(in)
}

func dedupeTrimmedStringList(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, name := range in {
		n := strings.TrimSpace(name)
		if n == "" {
			continue
		}
		key := strings.ToLower(n)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, n)
	}
	return out
}

func mergeToolNameLists(a, b []string) []string {
	return dedupeToolNameList(append(append([]string{}, a...), b...))
}

func ensureMap(parent *yaml.Node, path ...string) *yaml.Node {
	current := parent
	for _, key := range path {
		value := findMapValue(current, key)
		if value == nil {
			keyNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
			mapNode := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			current.Content = append(current.Content, keyNode, mapNode)
			value = mapNode
		}

		if value.Kind != yaml.MappingNode {
			value.Kind = yaml.MappingNode
			value.Tag = "!!map"
			value.Style = 0
			value.Content = nil
		}

		current = value
	}

	return current
}

func findMapValue(mapNode *yaml.Node, key string) *yaml.Node {
	if mapNode == nil || mapNode.Kind != yaml.MappingNode {
		return nil
	}

	for i := 0; i < len(mapNode.Content); i += 2 {
		if mapNode.Content[i].Value == key {
			return mapNode.Content[i+1]
		}
	}
	return nil
}

func ensureKeyValue(mapNode *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
	if mapNode == nil || mapNode.Kind != yaml.MappingNode {
		return nil, nil
	}

	for i := 0; i < len(mapNode.Content); i += 2 {
		if mapNode.Content[i].Value == key {
			return mapNode.Content[i], mapNode.Content[i+1]
		}
	}

	keyNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
	valueNode := &yaml.Node{}
	mapNode.Content = append(mapNode.Content, keyNode, valueNode)
	return keyNode, valueNode
}

func setStringInMap(mapNode *yaml.Node, key, value string) {
	_, valueNode := ensureKeyValue(mapNode, key)
	valueNode.Kind = yaml.ScalarNode
	valueNode.Tag = "!!str"
	valueNode.Style = 0
	valueNode.Value = value
}

// setStringMapInMap writes a map[string]string as a YAML mapping node (keys sorted, empty values removed).
func setStringMapInMap(mapNode *yaml.Node, key string, values map[string]string) {
	if len(values) == 0 {
		removeKeyFromMap(mapNode, key)
		return
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		if strings.TrimSpace(k) == "" {
			continue
		}
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		removeKeyFromMap(mapNode, key)
		return
	}
	sort.Strings(keys)
	mapValue := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, k := range keys {
		mapValue.Content = append(mapValue.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: values[k]})
	}
	_, valueNode := ensureKeyValue(mapNode, key)
	*valueNode = *mapValue
}

func removeKeyFromMap(mapNode *yaml.Node, key string) {
	if mapNode == nil || mapNode.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(mapNode.Content); i += 2 {
		if mapNode.Content[i].Value == key {
			mapNode.Content = append(mapNode.Content[:i], mapNode.Content[i+2:]...)
			return
		}
	}
}

func setStringSliceInMap(mapNode *yaml.Node, key string, values []string) {
	_, valueNode := ensureKeyValue(mapNode, key)
	valueNode.Kind = yaml.SequenceNode
	valueNode.Tag = "!!seq"
	valueNode.Style = 0
	valueNode.Content = nil
	for _, v := range values {
		valueNode.Content = append(valueNode.Content, &yaml.Node{
			Kind:  yaml.ScalarNode,
			Tag:   "!!str",
			Value: v,
		})
	}
}

func setFlowStringSliceInMap(mapNode *yaml.Node, key string, values []string) {
	_, valueNode := ensureKeyValue(mapNode, key)
	valueNode.Kind = yaml.SequenceNode
	valueNode.Tag = "!!seq"
	valueNode.Style = yaml.FlowStyle
	valueNode.Content = nil
	for _, v := range values {
		valueNode.Content = append(valueNode.Content, &yaml.Node{
			Kind:  yaml.ScalarNode,
			Tag:   "!!str",
			Value: v,
		})
	}
}

func setIntInMap(mapNode *yaml.Node, key string, value int) {
	_, valueNode := ensureKeyValue(mapNode, key)
	valueNode.Kind = yaml.ScalarNode
	valueNode.Tag = "!!int"
	valueNode.Style = 0
	valueNode.Value = fmt.Sprintf("%d", value)
}

func findBoolInMap(mapNode *yaml.Node, key string) *bool {
	if mapNode == nil || mapNode.Kind != yaml.MappingNode {
		return nil
	}

	for i := 0; i < len(mapNode.Content); i += 2 {
		if i+1 >= len(mapNode.Content) {
			break
		}
		keyNode := mapNode.Content[i]
		valueNode := mapNode.Content[i+1]

		if keyNode.Kind == yaml.ScalarNode && keyNode.Value == key {
			if valueNode.Kind == yaml.ScalarNode {
				if valueNode.Value == "true" {
					result := true
					return &result
				} else if valueNode.Value == "false" {
					result := false
					return &result
				}
			}
			return nil
		}
	}
	return nil
}

func setBoolInMap(mapNode *yaml.Node, key string, value bool) {
	_, valueNode := ensureKeyValue(mapNode, key)
	valueNode.Kind = yaml.ScalarNode
	valueNode.Tag = "!!bool"
	valueNode.Style = 0
	if value {
		valueNode.Value = "true"
	} else {
		valueNode.Value = "false"
	}
}

func setFloatInMap(mapNode *yaml.Node, key string, value float64) {
	_, valueNode := ensureKeyValue(mapNode, key)
	valueNode.Kind = yaml.ScalarNode
	valueNode.Tag = "!!float"
	valueNode.Style = 0
	// For values between 0.0 and 1.0 (such as similarity_threshold), use %.1f to ensure 0.0 is explicitly serialized as "0.0"
	// For other values, use %g to automatically choose the most suitable format
	if value >= 0.0 && value <= 1.0 {
		valueNode.Value = fmt.Sprintf("%.1f", value)
	} else {
		valueNode.Value = fmt.Sprintf("%g", value)
	}
}

// getExternalMCPTools returns the external MCP tool list (public method)
func (h *ConfigHandler) getExternalMCPTools(ctx context.Context) []ToolConfigInfo {
	if h.externalMCPMgr == nil {
		return nil
	}
	return h.getExternalMCPToolsWithManager(ctx, h.externalMCPMgr, h.pickToolDescription)
}

// getExternalMCPToolsWithManager returns external MCP tools without holding the config lock, for hot paths such as GetTools
func (h *ConfigHandler) getExternalMCPToolsWithManager(
	ctx context.Context,
	mgr *mcp.ExternalMCPManager,
	pickDesc func(shortDesc, fullDesc string) string,
) []ToolConfigInfo {
	var result []ToolConfigInfo
	if mgr == nil {
		return result
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	externalTools, err := mgr.GetAllTools(timeoutCtx)
	if err != nil {
		h.logger.Warn("Failed to get external MCP tools (connection may be down); attempting to return cached tools",
			zap.Error(err),
			zap.String("hint", "If external MCP tools are not displayed, check the connection status or click the refresh button"),
		)
	}

	if len(externalTools) == 0 {
		return result
	}

	externalMCPConfigs := mgr.GetConfigs()

	for _, externalTool := range externalTools {
		mcpName, actualToolName := h.parseExternalToolName(externalTool.Name)
		if mcpName == "" || actualToolName == "" {
			continue
		}

		enabled := h.calculateExternalToolEnabledWithManager(mcpName, actualToolName, externalMCPConfigs, mgr)

		result = append(result, ToolConfigInfo{
			Name:        actualToolName,
			Description: pickDesc(externalTool.ShortDescription, externalTool.Description),
			Enabled:     enabled,
			IsExternal:  true,
			ExternalMCP: mcpName,
		})
	}

	return result
}

// parseExternalToolName parses an external tool name (format: mcpName::toolName)
func (h *ConfigHandler) parseExternalToolName(fullName string) (mcpName, toolName string) {
	idx := strings.Index(fullName, "::")
	if idx > 0 {
		return fullName[:idx], fullName[idx+2:]
	}
	return "", ""
}

// calculateExternalToolEnabled determines whether an external tool is enabled
func (h *ConfigHandler) calculateExternalToolEnabled(mcpName, toolName string, configs map[string]config.ExternalMCPServerConfig) bool {
	return h.calculateExternalToolEnabledWithManager(mcpName, toolName, configs, h.externalMCPMgr)
}

func (h *ConfigHandler) calculateExternalToolEnabledWithManager(
	mcpName, toolName string,
	configs map[string]config.ExternalMCPServerConfig,
	mgr *mcp.ExternalMCPManager,
) bool {
	cfg, exists := configs[mcpName]
	if !exists {
		return false
	}

	if !cfg.ExternalMCPEnable {
		return false
	}

	if cfg.ToolEnabled != nil {
		if toolEnabled, exists := cfg.ToolEnabled[toolName]; exists && !toolEnabled {
			return false
		}
	}

	if mgr == nil {
		return false
	}
	client, exists := mgr.GetClient(mcpName)
	if !exists || !client.IsConnected() {
		return false
	}

	return true
}

// pickToolDescription selects the short or full description according to security.tool_description_mode and limits its length.
// If the caller already holds the h.mu read lock, it must read the mode directly and call pickToolDescriptionWithMode to avoid a nested RLock deadlock.
func (h *ConfigHandler) pickToolDescription(shortDesc, fullDesc string) string {
	return pickToolDescriptionWithMode(h.config.Security.ToolDescriptionMode, shortDesc, fullDesc)
}

func pickToolDescriptionWithMode(mode, shortDesc, fullDesc string) string {
	useFull := strings.TrimSpace(strings.ToLower(mode)) == "full"
	description := shortDesc
	if useFull {
		description = fullDesc
	} else if description == "" {
		description = fullDesc
	}
	if len(description) > 10000 {
		description = description[:10000] + "..."
	}
	return description
}

// GetToolSchema returns a single tool's inputSchema (loaded on demand to avoid returning large schema data in list endpoints)
func (h *ConfigHandler) GetToolSchema(c *gin.Context) {
	toolName := c.Param("name")
	if toolName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Tool name cannot be empty"})
		return
	}

	externalMCP := c.Query("external_mcp")
	if externalMCP != "" {
		h.mu.RLock()
		externalMCPMgr := h.externalMCPMgr
		h.mu.RUnlock()

		if externalMCPMgr != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			externalTools, _ := externalMCPMgr.GetAllTools(ctx)
			fullName := externalMCP + "::" + toolName
			for _, t := range externalTools {
				if t.Name == fullName {
					c.JSON(http.StatusOK, gin.H{"input_schema": t.InputSchema})
					return
				}
			}
		}
		c.JSON(http.StatusNotFound, gin.H{"error": "External tool not found"})
		return
	}

	h.mu.RLock()
	securityTools := append([]config.ToolConfig(nil), h.config.Security.Tools...)
	mcpServer := h.mcpServer
	h.mu.RUnlock()

	for _, tool := range securityTools {
		if tool.Name == toolName {
			c.JSON(http.StatusOK, gin.H{"input_schema": buildInputSchemaFromParams(tool.Parameters)})
			return
		}
	}

	// MCP-registered tools (such as knowledge retrieval)
	if mcpServer != nil {
		for _, mt := range mcpServer.GetAllTools() {
			if mt.Name == toolName {
				c.JSON(http.StatusOK, gin.H{"input_schema": mt.InputSchema})
				return
			}
		}
	}

	c.JSON(http.StatusNotFound, gin.H{"error": "Tool not found"})
}

// buildInputSchemaFromParams builds a JSON Schema from a YAML tool's ParameterConfig (for frontend display).
// It does not depend on MCP server registration status, so all tools (including disabled ones) can return parameter definitions.
func buildInputSchemaFromParams(params []config.ParameterConfig) map[string]interface{} {
	if len(params) == 0 {
		return nil
	}

	properties := make(map[string]interface{})
	required := make([]string, 0)

	for _, p := range params {
		name := strings.TrimSpace(p.Name)
		if name == "" {
			continue
		}
		prop := map[string]interface{}{
			"type":        convertParamType(p.Type),
			"description": p.Description,
		}
		if p.Default != nil {
			prop["default"] = p.Default
		}
		if len(p.Options) > 0 {
			prop["enum"] = p.Options
		}
		properties[name] = prop
		if p.Required {
			required = append(required, name)
		}
	}

	schema := map[string]interface{}{
		"type":       "object",
		"properties": properties,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func convertParamType(t string) string {
	switch strings.TrimSpace(strings.ToLower(t)) {
	case "int", "integer", "number":
		return "number"
	case "bool", "boolean":
		return "boolean"
	case "array", "list":
		return "array"
	default:
		return "string"
	}
}

func updateProxyConfig(doc *yaml.Node, cfg config.ProxyConfig) {
	node := ensureMap(doc.Content[0], "proxy")
	setStringInMap(node, "mode", cfg.Mode)
	setStringInMap(node, "proxy_url", cfg.URL)
	setStringInMap(node, "proxy_pool", cfg.Pool)
	setStringInMap(node, "proxy_source", cfg.Source)
	setStringInMap(node, "strategy", cfg.Strategy)
	setIntInMap(node, "max_attempts", cfg.MaxAttempts)
	setIntInMap(node, "cooldown", cfg.Cooldown)
	setIntInMap(node, "min_switch_interval", cfg.MinSwitchInterval)
}

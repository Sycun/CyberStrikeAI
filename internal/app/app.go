package app

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"cyberstrike-ai/internal/agent"
	"cyberstrike-ai/internal/agentruntime"
	"cyberstrike-ai/internal/asm"
	"cyberstrike-ai/internal/audit"
	"cyberstrike-ai/internal/authctx"
	"cyberstrike-ai/internal/backup"
	"cyberstrike-ai/internal/c2"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/handler"
	"cyberstrike-ai/internal/hitl"
	"cyberstrike-ai/internal/knowledge"
	"cyberstrike-ai/internal/logger"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/mcp/builtin"
	"cyberstrike-ai/internal/monitor"
	"cyberstrike-ai/internal/pluginhub"
	"cyberstrike-ai/internal/sandbox"

	"cyberstrike-ai/internal/robot"
	"cyberstrike-ai/internal/security"
	"cyberstrike-ai/internal/skillpackage"
	"cyberstrike-ai/internal/storage"
	"cyberstrike-ai/internal/toolguard"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"golang.org/x/net/http2"
)

// App represents the application.
type App struct {
	shutdownOnce        sync.Once
	config              *config.Config
	configDir           string
	logger              *logger.Logger
	router              *gin.Engine
	mcpServer           *mcp.Server
	externalMCPMgr      *mcp.ExternalMCPManager
	agent               *agent.Agent
	executor            *security.Executor
	db                  *database.DB
	knowledgeDB         *database.DB // Knowledge base database connection (when using a separate database)
	auth                *security.AuthManager
	knowledgeManager    *knowledge.Manager        // Knowledge base manager (for dynamic initialization)
	knowledgeRetriever  *knowledge.Retriever      // Knowledge base retriever (for dynamic initialization)
	knowledgeIndexer    *knowledge.Indexer        // Knowledge base indexer (for dynamic initialization)
	knowledgeHandler    *handler.KnowledgeHandler // Knowledge base handler (for dynamic initialization)
	agentHandler        *handler.AgentHandler     // Agent handler (for updating the knowledge base manager)
	robotHandler        *handler.RobotHandler     // Robot handler (DingTalk/Lark/WeCom, etc.)
	robotMu             sync.Mutex                // Protects robot long-connection cancel functions
	dingCancel          context.CancelFunc        // DingTalk Stream cancel function, used to restart on configuration changes
	larkCancel          context.CancelFunc        // Lark long-connection cancel function, used to restart on configuration changes
	wechatCancel        context.CancelFunc        // WeChat iLink long-polling cancel function
	telegramCancel      context.CancelFunc        // Telegram long-polling cancel function
	slackCancel         context.CancelFunc        // Slack Socket Mode cancel function
	discordCancel       context.CancelFunc        // Discord Gateway cancel function
	qqCancel            context.CancelFunc        // QQ WebSocket cancel function
	alertCancel         context.CancelFunc        // Vulnerability alert persistent delivery worker
	asmResultSyncCancel context.CancelFunc        // ASM task progress and result sync worker
	c2Manager           *c2.Manager               // C2 manager (nil when C2 is disabled)
	c2Watchdog          *c2.SessionWatchdog       // C2 session watchdog
	c2WatchdogCancel    context.CancelFunc        // Watchdog cancel function
	c2Handler           *handler.C2Handler        // C2 REST (lifecycle synchronized with Manager)
	storageHandler      *handler.StorageHandler   // Workspace storage usage statistics and garbage cleanup
	auditSvc            *audit.Service
	pluginHub           *pluginhub.Manager
	instanceUnlock      func()
}

// New creates a new application.
func New(cfg *config.Config, log *logger.Logger, configPath, updateActivation string) (*App, error) {
	if err := cfg.AgentRuntime.Validate(); err != nil {
		return nil, err
	}
	prepareCtx, cancelPrepare := context.WithTimeout(context.Background(), 5*time.Minute)
	prepareErr := agentruntime.EnsurePiRuntimeWithProxy(prepareCtx, cfg.AgentRuntime.NodePath, cfg.AgentRuntime.WorkerPath, cfg.Update.Proxy)
	cancelPrepare()
	if prepareErr != nil {
		return nil, prepareErr
	}
	toolGuard, err := toolguard.NewManager(cfg.EffectiveToolGuard())
	if err != nil {
		return nil, fmt.Errorf("failed to initialize tool call guard rules: %w", err)
	}

	gin.SetMode(gin.ReleaseMode)
	router := gin.Default()

	// CORS and Gzip compression middleware
	router.Use(corsMiddleware(cfg.Server.CORSAllowedOrigins))
	router.Use(gzipMiddleware())

	// Acquire an exclusive instance lock before initializing the database so a duplicate process cannot run
	// HITL / MCP / deep assessment restart-recovery logic before port binding fails and corrupt active task state of the running instance.
	dbPath := cfg.Database.Path
	if dbPath == "" {
		dbPath = "data/conversations.db"
	}
	instanceUnlock, err := lockDatabaseInstance(dbPath)
	if err != nil {
		return nil, err
	}
	keepInstanceLock := false
	defer func() {
		if !keepInstanceLock {
			instanceUnlock()
		}
	}()

	if err := backup.RecoverInterrupted(cfg, configPath); err != nil {
		return nil, fmt.Errorf("recover interrupted restore: %w", err)
	}
	db, err := database.NewDB(dbPath, log.Logger)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize database: %w", err)
	}
	asmService, err := asm.NewService(db, dbPath, log.Logger)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize ASM resource service: %w", err)
	}

	// Auth manager (attaches RBAC after database initialization)
	authManager := security.NewAuthManager(cfg.Auth.SessionDurationHours)
	if generatedPassword, err := authManager.AttachRBACStore(db); err != nil {
		return nil, fmt.Errorf("failed to initialize RBAC: %w", err)
	} else if generatedPassword != "" {
		config.PrintBootstrapAdminPassword(generatedPassword)
	}
	for platform, userID := range cfg.Robots.ServiceAccountUserIDs() {
		user, userErr := db.GetRBACUserByID(userID)
		if userErr != nil || !user.Enabled {
			return nil, fmt.Errorf("robots.%s.auth.service_user_id must point to an enabled RBAC user", platform)
		}
	}

	auditSvc := audit.NewService(db, cfg, log.Logger)
	audit.RegisterConversationCreateHook(auditSvc)
	auditSvc.PurgeExpired()
	audit.StartRetentionLoop(auditSvc, log.Logger)
	if err := db.PurgeWorkflowPackageLifecycle(time.Now().UTC()); err != nil {
		log.Logger.Warn("failed to purge expired workflow package records", zap.Error(err))
	}
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			if err := db.PurgeWorkflowPackageLifecycle(time.Now().UTC()); err != nil {
				log.Logger.Warn("failed to purge expired workflow package records", zap.Error(err))
			}
		}
	}()

	monitorRetention := monitor.NewService(db, cfg, log.Logger)
	monitorRetention.PurgeExpired()
	monitor.StartRetentionLoop(monitorRetention, log.Logger)

	hitlRetention := hitl.NewService(db, cfg, log.Logger)
	hitlRetention.PurgeExpired()
	hitl.StartRetentionLoop(hitlRetention, log.Logger)

	// Create MCP server (with database persistence)
	mcpServer := mcp.NewServerWithStorage(log.Logger, db)
	mcpServer.SetToolAuthorizer(mcpToolAuthorizer(db))
	mcpServer.SetToolGuard(toolGuard)
	mcpServer.ConfigureHTTPToolCallTimeoutFromAgentMinutes(cfg.Agent.ToolTimeoutMinutes)
	mcpServer.ConfigureToolWaitTimeoutSeconds(cfg.Agent.ToolWaitTimeoutSeconds)
	mcpServer.ConfigureToolResultMaxBytes(cfg.MultiAgent.Runtime.ReductionMaxLengthForTruncEffective())
	mcpServer.ConfigureToolResultSpillRoot(cfg.MultiAgent.Runtime.ReductionRootDir)

	// Create security tool executor
	executor := security.NewExecutor(&cfg.Security, mcpServer, log.Logger)
	executor.SetProxyConfig(cfg.Proxy)
	executor.SetShellNoOutputTimeoutSeconds(cfg.Agent.ShellNoOutputTimeoutSeconds)
	executor.SetToolOutputMaxBytes(cfg.MultiAgent.Runtime.ReductionMaxLengthForTruncEffective())
	executor.SetToolOutputSpillRoot(cfg.MultiAgent.Runtime.ReductionRootDir)

	// Register tools
	executor.RegisterTools(mcpServer)

	// Register vulnerability recording tools
	registerVulnerabilityTools(mcpServer, db, log.Logger)
	registerAssetTools(mcpServer, db, log.Logger)
	registerProjectScopeTools(mcpServer, db, log.Logger)
	registerProjectFactTools(mcpServer, db, cfg, log.Logger)
	registerVisionTools(mcpServer, cfg, log.Logger)
	registerASMTools(mcpServer, asmService, db, log.Logger)

	// Create external MCP manager (uses the same storage as the internal MCP server)
	externalMCPMgr := mcp.NewExternalMCPManagerWithStorage(log.Logger, db)
	externalMCPMgr.SetToolAuthorizer(externalMCPToolAuthorizer(db))
	externalMCPMgr.SetToolGuard(toolGuard)
	externalMCPMgr.ConfigureToolWaitTimeoutSeconds(cfg.Agent.ToolWaitTimeoutSeconds)
	externalMCPMgr.ConfigureToolResultMaxBytes(cfg.MultiAgent.Runtime.ReductionMaxLengthForTruncEffective())
	externalMCPMgr.ConfigureToolResultSpillRoot(cfg.MultiAgent.Runtime.ReductionRootDir)
	externalMCPMgr.ConfigureResilience(mcp.ExternalMCPResilienceConfig{
		MaxConcurrentPerServer:  cfg.Agent.ExternalMCPMaxConcurrentPerServer,
		MaxConcurrentTotal:      cfg.Agent.ExternalMCPMaxConcurrentTotal,
		CircuitFailureThreshold: cfg.Agent.ExternalMCPCircuitFailureThreshold,
		CircuitCooldown:         time.Duration(cfg.Agent.ExternalMCPCircuitCooldownSeconds) * time.Second,
	})
	mcp.RegisterExecutionControlTools(mcpServer, externalMCPMgr)
	if cfg.ExternalMCP.Servers != nil {
		externalMCPMgr.LoadConfigs(&cfg.ExternalMCP)
		// Start all enabled external MCP clients
		externalMCPMgr.StartAllEnabled()
	}

	execReconciler := monitor.NewExecutionReconciler(db, mcpServer, externalMCPMgr, log.Logger)
	execReconciler.ReconcileOnStartup()
	monitor.StartStaleRunningReconcileLoop(execReconciler, log.Logger)

	// Create Agent
	maxIterations := cfg.Agent.MaxIterations
	if maxIterations <= 0 {
		maxIterations = 30 // Default value
	}
	agent := agent.NewAgent(&cfg.OpenAI, &cfg.Agent, mcpServer, externalMCPMgr, log.Logger, maxIterations)
	agent.UpdateToolDescriptionMode(cfg.Security.ToolDescriptionMode)

	// Initialize knowledge base module (if enabled)
	var knowledgeManager *knowledge.Manager
	var knowledgeRetriever *knowledge.Retriever
	var knowledgeIndexer *knowledge.Indexer
	var knowledgeHandler *handler.KnowledgeHandler

	var knowledgeDBConn *database.DB
	if !cfg.Knowledge.Enabled {
		knowledge.RegisterTaxonomyTool(mcpServer, log.Logger)
	}
	log.Logger.Debug("checking knowledge base configuration", zap.Bool("enabled", cfg.Knowledge.Enabled))
	if cfg.Knowledge.Enabled {
		// Determine knowledge base database path
		knowledgeDBPath := cfg.Database.KnowledgeDBPath
		var knowledgeDB *sql.DB

		if knowledgeDBPath != "" {
			// Use a separate knowledge base database
			// Ensure the directory exists
			if err := os.MkdirAll(filepath.Dir(knowledgeDBPath), 0755); err != nil {
				return nil, fmt.Errorf("failed to create knowledge base database directory: %w", err)
			}

			var err error
			knowledgeDBConn, err = database.NewKnowledgeDB(knowledgeDBPath, log.Logger)
			if err != nil {
				return nil, fmt.Errorf("failed to initialize knowledge base database: %w", err)
			}
			knowledgeDB = knowledgeDBConn.DB
			log.Logger.Info("using a separate knowledge base database", zap.String("path", knowledgeDBPath))
		} else {
			// Backward compatibility: use the conversation database
			knowledgeDB = db.DB
			log.Logger.Info("using the conversation database to store knowledge base data (configuring knowledge_db_path is recommended to separate data)")
		}

		// Create knowledge base manager
		knowledgeManager = knowledge.NewManager(knowledgeDB, cfg.Knowledge.BasePath, log.Logger)

		// Create embedder; reuse the selected or default AI channel connection unless explicit embedding overrides are configured.
		baseOpenAI, _, ok := cfg.EmbeddingBaseOpenAI()
		if !ok {
			return nil, fmt.Errorf("knowledge embedding channel %q does not exist", cfg.Knowledge.Embedding.ChannelID)
		}
		embedder, err := knowledge.NewEmbedder(context.Background(), &cfg.Knowledge, &baseOpenAI, log.Logger)
		if err != nil {
			return nil, fmt.Errorf("failed to initialize knowledge base embedder: %w", err)
		}

		// Create retriever (Agent MultiQuery + reranking pipeline)
		retrievalConfig := knowledge.RetrievalConfigFromYAML(cfg.Knowledge.Retrieval)
		knowledgeRetriever = knowledge.NewRetriever(knowledgeDB, embedder, retrievalConfig, log.Logger)
		knowledgeRetriever.SetAgentRuntime(cfg.AgentRuntime)
		if err := knowledge.WireRetrieverPipeline(context.Background(), knowledgeRetriever, &cfg.OpenAI); err != nil {
			return nil, fmt.Errorf("failed to initialize knowledge base retrieval pipeline: %w", err)
		}

		// Create indexer (Agent Compose chain)
		knowledgeIndexer, err = knowledge.NewIndexer(context.Background(), knowledgeDB, embedder, log.Logger, &cfg.Knowledge)
		if err != nil {
			return nil, fmt.Errorf("failed to initialize knowledge base indexer: %w", err)
		}

		// Register knowledge retrieval tool with the MCP server
		knowledge.RegisterKnowledgeTool(mcpServer, knowledgeRetriever, knowledgeManager, log.Logger)

		// Create knowledge base API handler
		knowledgeHandler = handler.NewKnowledgeHandler(knowledgeManager, knowledgeRetriever, knowledgeIndexer, db, log.Logger)
		knowledgeHandler.SetAudit(auditSvc)
		log.Logger.Info("knowledge base module initialized", zap.Bool("handler_created", knowledgeHandler != nil))

		// Scan the knowledge base and build an index (async)
		go func() {
			itemsToIndex, err := knowledgeManager.ScanKnowledgeBase()
			if err != nil {
				log.Logger.Warn("failed to scan knowledge base", zap.Error(err))
				return
			}

			// Check whether an index already exists
			hasIndex, err := knowledgeIndexer.HasIndex()
			if err != nil {
				log.Logger.Warn("failed to check index status", zap.Error(err))
				return
			}

			if hasIndex {
				// If an index exists, index only newly added or updated items
				if len(itemsToIndex) > 0 {
					log.Logger.Info("existing knowledge base index detected; starting incremental indexing", zap.Int("count", len(itemsToIndex)))
					ctx := context.Background()
					consecutiveFailures := 0
					var firstFailureItemID string
					var firstFailureError error
					failedCount := 0

					for _, itemID := range itemsToIndex {
						if err := knowledgeIndexer.IndexItem(ctx, itemID); err != nil {
							failedCount++
							consecutiveFailures++

							if consecutiveFailures == 1 {
								firstFailureItemID = itemID
								firstFailureError = err
								log.Logger.Warn("failed to index knowledge item", zap.String("itemId", itemID), zap.Error(err))
							}

							// Stop incremental indexing immediately after 2 consecutive failures
							if consecutiveFailures >= 2 {
								log.Logger.Error("too many consecutive indexing failures; stopping incremental indexing immediately",
									zap.Int("consecutiveFailures", consecutiveFailures),
									zap.Int("totalItems", len(itemsToIndex)),
									zap.String("firstFailureItemId", firstFailureItemID),
									zap.Error(firstFailureError),
								)
								break
							}
							continue
						}

						// Reset consecutive failure count on success
						if consecutiveFailures > 0 {
							consecutiveFailures = 0
							firstFailureItemID = ""
							firstFailureError = nil
						}
					}
					log.Logger.Info("incremental indexing complete", zap.Int("totalItems", len(itemsToIndex)), zap.Int("failedCount", failedCount))
				} else {
					log.Logger.Info("existing knowledge base index detected; no new or updated items need indexing")
				}
				return
			}

			// Cold start: build an index only for knowledge items without vectors (same semantics as IndexMissing)
			log.Logger.Info("no knowledge base index detected; starting automatic index build")
			ctx := context.Background()
			if err := knowledgeIndexer.IndexMissing(ctx); err != nil {
				log.Logger.Warn("failed to automatically build knowledge base index", zap.Error(err))
			}
		}()
	}

	// The config file path must be passed in by the entrypoint (matching flag -config). Do not use os.Args[1] again, otherwise ./cyberstrike-ai --https would treat --https as the path.
	configPath = strings.TrimSpace(configPath)
	if configPath == "" {
		configPath = "config.yaml"
	}

	skillsDir := skillpackage.SkillsRootFromConfig(cfg.SkillsDir, configPath)
	log.Logger.Debug("Skills directory (Pi skill middleware + Web management API)", zap.String("skillsDir", skillsDir))
	configDir := filepath.Dir(configPath)
	plantaskRel := strings.TrimSpace(cfg.MultiAgent.Runtime.PlantaskRelDir)
	if plantaskRel == "" {
		plantaskRel = ".pi/plantask"
	}
	plantaskBase := filepath.Join(skillsDir, plantaskRel)
	// Keep the old checkpoint directory for cleanup of pre-migration task data.
	checkpointBase := strings.TrimSpace(cfg.MultiAgent.Runtime.CheckpointDir)
	reductionRoot := strings.TrimSpace(cfg.MultiAgent.Runtime.ReductionRootDir)
	workspaceRoot := strings.TrimSpace(cfg.Agent.WorkspaceRootDir)
	db.SetAgentConversationDirs(plantaskBase, checkpointBase, reductionRoot, workspaceRoot)
	if err := db.SetAgentSessionDir(cfg.AgentSessionDir()); err != nil {
		return nil, fmt.Errorf("register Pi session root: %w", err)
	}

	// Workspace garbage cleanup: always reuse the same resolved root directories from above,
	// avoiding re-derivation inside the storage package that could make \"cleaned directories\" and \"actually written directories\" inconsistent.
	workspaceRootDir := strings.TrimSpace(workspaceRoot)
	if workspaceRootDir == "" {
		workspaceRootDir = filepath.Join("tmp", "workspace")
	}
	reductionRootDir := strings.TrimSpace(reductionRoot)
	if reductionRootDir == "" {
		reductionRootDir = filepath.Join("tmp", "reduction")
	}
	diagnosticLogDir := strings.TrimSpace(cfg.Log.DiagnosticDir)
	if diagnosticLogDir == "" {
		diagnosticLogDir = "log"
	}
	// chat_uploads and tmp/c2 are currently fixed paths relative to the process working directory
	// (see handler.chatUploadsRootDirName and c2.NewManager in app/c2_lifecycle.go).
	chatUploadsRoot := "chat_uploads"
	c2Root := filepath.Join("tmp", "c2")
	workflowCheckpointsRoot := filepath.Join(filepath.Dir(dbPath), "workflow-checkpoints")
	knowledgeCleanupPath := ""
	if cfg.Knowledge.Enabled {
		knowledgeCleanupPath = cfg.Database.KnowledgeDBPath
	}
	// Make DeleteConversation also delete uploaded attachments: their chat_upload_artifacts rows are
	// cleared by ON DELETE CASCADE, but previously the on-disk files remained permanently.
	db.SetChatUploadsDir(chatUploadsRoot)
	db.SetProjectCleanupStores(knowledgeCleanupPath, c2Root, workflowCheckpointsRoot)
	storageCleaner := storage.NewCleaner(storage.Options{
		Config: cfg,
		Paths: storage.Paths{
			Workspace:            workspaceRootDir,
			Reduction:            reductionRootDir,
			ConversationArtifact: db.ConversationArtifactsBaseDir(),
			Plantask:             plantaskBase,
			C2:                   c2Root,
			ChatUploads:          chatUploadsRoot,
			WorkflowCheckpoints:  workflowCheckpointsRoot,
			DiagnosticLogs:       diagnosticLogDir,
		},
		Activity: db,
		Logger:   log.Logger,
	})
	storageService := storage.NewService(storageCleaner, cfg, log.Logger)
	storage.StartRetentionLoop(storageService, log.Logger)
	storageHandler := handler.NewStorageHandler(storageCleaner, cfg, log.Logger)
	storageHandler.SetAudit(auditSvc)

	agent.SetPromptBaseDir(configDir)

	agentsDir := cfg.AgentsDir
	if agentsDir == "" {
		agentsDir = "agents"
	}
	if !filepath.IsAbs(agentsDir) {
		agentsDir = filepath.Join(configDir, agentsDir)
	}
	if err := os.MkdirAll(agentsDir, 0755); err != nil {
		log.Logger.Warn("failed to create agents directory", zap.String("path", agentsDir), zap.Error(err))
	}
	markdownAgentsHandler := handler.NewMarkdownAgentsHandler(agentsDir)
	markdownAgentsHandler.SetAudit(auditSvc)
	log.Logger.Debug("multi-agent Markdown sub-agent directory", zap.String("agentsDir", agentsDir))

	// Create handlers
	agentHandler := handler.NewAgentHandler(agent, db, cfg, log.Logger)
	agentHandler.SetAudit(auditSvc)
	agentHandler.SetAgentsMarkdownDir(agentsDir)
	// If the knowledge base is enabled, set the knowledge base manager on AgentHandler to record retrieval logs
	if knowledgeManager != nil {
		agentHandler.SetKnowledgeManager(knowledgeManager)
	}
	monitorHandler := handler.NewMonitorHandler(mcpServer, executor, db, log.Logger)
	monitorHandler.SetAudit(auditSvc)
	monitorHandler.SetMonitorRetention(monitorRetention)
	monitorHandler.SetExternalMCPManager(externalMCPMgr) // Set external MCP manager to retrieve external MCP execution records
	monitorHandler.SetTaskManager(agentHandler.TaskManager())
	monitorHandler.SetAgentHandler(agentHandler)
	notificationHandler := handler.NewNotificationHandler(db, agentHandler, log.Logger)
	authHandler := handler.NewAuthHandler(authManager, cfg, configPath, log.Logger)
	authHandler.SetAudit(auditSvc)
	attackChainHandler := handler.NewAttackChainHandler(db, &cfg.OpenAI, log.Logger)
	attackChainHandler.SetAgentRuntime(cfg.AgentRuntime)
	vulnerabilityHandler := handler.NewVulnerabilityHandler(db, log.Logger)
	vulnerabilityHandler.SetTaskStateProvider(agentHandler)
	assetHandler := handler.NewAssetHandler(db, log.Logger)
	projectHandler := handler.NewProjectHandler(db, log.Logger)
	projectHandler.SetDeletionRuntime(agentHandler)
	projectHandler.SetAudit(auditSvc)
	rbacHandler := handler.NewRBACHandler(db, log.Logger)
	rbacHandler.SetAudit(auditSvc)
	rbacHandler.SetAuthManager(authManager)
	workflowHandler := handler.NewWorkflowHandler(db, log.Logger)
	workflowHandler.SetAudit(auditSvc)
	workflowHandler.SetRuntime(agent, cfg)
	vulnerabilityHandler.SetAudit(auditSvc)
	webshellHandler := handler.NewWebShellHandler(log.Logger, db)
	webshellHandler.SetAudit(auditSvc)
	chatUploadsHandler := handler.NewChatUploadsHandler(log.Logger, db)
	chatUploadsHandler.SetAudit(auditSvc)
	registerWebshellTools(mcpServer, db, webshellHandler, log.Logger)
	registerWebshellManagementTools(mcpServer, db, webshellHandler, log.Logger)
	configHandler := handler.NewConfigHandler(configPath, cfg, mcpServer, executor, agent, attackChainHandler, externalMCPMgr, log.Logger)
	if err := agentHandler.InitDeepAssessments(configHandler.RuntimeConfigSnapshot); err != nil {
		return nil, fmt.Errorf("initialize deep assessments: %w", err)
	}
	mcpServer.SetSurfaceIngest(agentHandler.IngestMCPSurface)
	externalMCPMgr.SetSurfaceIngest(agentHandler.IngestMCPSurface)
	configHandler.SetDB(db)
	if err := configHandler.InitOperations(db); err != nil {
		return nil, fmt.Errorf("initialize operations: %w", err)
	}
	configHandler.SetToolGuard(toolGuard)
	configHandler.SetAudit(auditSvc)
	agentHandler.SetHitlToolWhitelistSaver(configHandler)
	agentHandler.SetHitlAuditStrategySaver(configHandler)
	agentHandler.SetHitlDefaultReviewerSaver(configHandler)
	externalMCPHandler := handler.NewExternalMCPHandler(externalMCPMgr, cfg, configPath, log.Logger)
	externalMCPHandler.SetDB(db)
	configHandler.SetExternalMCPManager(externalMCPMgr)
	externalMCPHandler.SetAudit(auditSvc)
	asmHandler := handler.NewASMHandler(asmService, log.Logger)
	asmHandler.SetAudit(auditSvc)
	asmHandler.SetAgentProvisioning(db, agentHandler)
	roleHandler := handler.NewRoleHandler(cfg, configPath, log.Logger)
	roleHandler.SetDB(db)
	roleHandler.SetAudit(auditSvc)
	skillsHandler := handler.NewSkillsHandler(cfg, configPath, log.Logger)
	skillsHandler.SetAudit(auditSvc)
	fofaHandler := handler.NewFofaHandler(cfg, log.Logger)
	terminalHandler := handler.NewTerminalHandler(log.Logger)
	if db != nil {
		skillsHandler.SetDB(db) // Set database connection to retrieve call statistics
	}

	// ============================================================================
	// Initialize C2 module (can be disabled via configuration to save local deployment resources)
	// ============================================================================
	c2Manager, c2Watchdog, watchdogCancel := setupC2Runtime(cfg, db, agentHandler, log.Logger)
	if c2Manager != nil {
		registerC2Tools(mcpServer, c2Manager, log.Logger, cfg.Server.Port)
	}
	c2Handler := handler.NewC2Handler(c2Manager, log.Logger)
	c2Handler.SetAudit(auditSvc)
	projectHandler.SetDeletionC2(c2Handler)

	// Create OpenAPI handler
	conversationHandler := handler.NewConversationHandler(db, log.Logger)
	conversationHandler.SetAudit(auditSvc)
	conversationHandler.SetTaskStopper(agentHandler)
	conversationHandler.SetTaskStateProvider(agentHandler)
	auditHandler := handler.NewAuditHandler(db, auditSvc, log.Logger)
	robotHandler := handler.NewRobotHandler(cfg, db, agentHandler, log.Logger)
	robotHandler.SetAudit(auditSvc)
	db.SetVulnerabilityCreatedHook(robotHandler.NotifyNewVulnerability)
	openAPIHandler := handler.NewOpenAPIHandler(db, log.Logger, conversationHandler, agentHandler)

	// Create App instance (some fields are populated later)
	pluginHub, err := pluginhub.New(db, cfg.Plugins, configDir, log.Logger)
	if err != nil {
		return nil, fmt.Errorf("initialize plugin runtime: %w", err)
	}
	pluginHub.ConfigureServices(authManager, configHandler.RuntimeConfigSnapshot)
	app := &App{
		pluginHub:          pluginHub,
		config:             cfg,
		configDir:          configDir,
		logger:             log,
		router:             router,
		mcpServer:          mcpServer,
		externalMCPMgr:     externalMCPMgr,
		agent:              agent,
		executor:           executor,
		db:                 db,
		knowledgeDB:        knowledgeDBConn,
		auth:               authManager,
		knowledgeManager:   knowledgeManager,
		knowledgeRetriever: knowledgeRetriever,
		knowledgeIndexer:   knowledgeIndexer,
		knowledgeHandler:   knowledgeHandler,
		agentHandler:       agentHandler,
		robotHandler:       robotHandler,
		c2Manager:          c2Manager,
		c2Watchdog:         c2Watchdog,
		c2WatchdogCancel:   watchdogCancel,
		c2Handler:          c2Handler,
		storageHandler:     storageHandler,
		auditSvc:           auditSvc,
		instanceUnlock:     instanceUnlock,
	}
	// Lark/DingTalk long connections (no public network required) start in the background when enabled; later frontend config application restarts them via RestartRobotConnections
	app.startRobotConnections()
	alertCtx, alertCancel := context.WithCancel(context.Background())
	app.alertCancel = alertCancel
	go robotHandler.RunVulnerabilityAlertWorker(alertCtx)

	asmWorkerCtx, asmWorkerCancel := context.WithCancel(context.Background())
	app.asmResultSyncCancel = asmWorkerCancel
	agentTurnLoops := handler.NewAgentTurnLoopManager(asmWorkerCtx, agentHandler.TaskManager(), log.Logger)
	deliverASMContinuationTurn := func(turnCtx context.Context, continuation *database.ASMAgentContinuation, alreadyClaimed bool) error {
		if !alreadyClaimed {
			claimed, accepted, err := db.ClaimASMAgentContinuationForDelivery(continuation.ID)
			if err != nil {
				return err
			}
			if !accepted {
				if claimed.Status == "agent_consumed" {
					return nil
				}
				if claimed.Status == "user_stopped" {
					return fmt.Errorf("user stopped the source Agent conversation")
				}
				return fmt.Errorf("ASM Agent continuation cannot be executed in its current state: %s", claimed.Status)
			}
			*continuation = *claimed
		}
		prompt, hasPendingResults, err := asmService.PrepareAgentContinuationPrompt(continuation)
		if err != nil {
			return fmt.Errorf("failed to generate ASM Agent continuation prompt: %w", err)
		}
		if !hasPendingResults {
			return nil
		}
		if continuation.Status == "user_stopped" {
			return fmt.Errorf("user stopped the source Agent conversation")
		}

		access, err := db.ResolveRBACAccess(continuation.OwnerUserID)
		if err != nil {
			return fmt.Errorf("failed to restore ASM conversation permissions: %w", err)
		}
		if !access.User.Enabled {
			return fmt.Errorf("the user owning the ASM conversation is disabled")
		}
		conversation, err := db.GetConversation(continuation.ConversationID)
		if err != nil {
			return err
		}
		principal := authctx.NewPrincipalWithScopes(access.User.ID, access.User.Username, access.Scope, access.Permissions, access.PermissionScopes)
		logicalStartedAt := time.Time{}
		if continuation.AgentStartedAt != nil {
			logicalStartedAt = *continuation.AgentStartedAt
		}
		if logicalStartedAt.IsZero() {
			logicalStartedAt, err = db.GetPendingAssistantTurnStartedAt(continuation.ConversationID)
			if err != nil {
				return fmt.Errorf("failed to restore accumulated ASM continuation time: %w", err)
			}
		}
		if !continuation.AgentWasRunning && !logicalStartedAt.IsZero() {
			if _, err = db.FinalizePendingAssistantForASMContinuation(continuation.ConversationID, logicalStartedAt, time.Now().UTC()); err != nil {
				return fmt.Errorf("failed to finalize pending task before ASM continuation: %w", err)
			}
		}
		_, _, err = agentHandler.ProcessMessageForRobotAt(turnCtx, "asm-auto-resume", principal, continuation.ConversationID, prompt, conversation.RoleName, conversation.AgentMode, logicalStartedAt, func() error {
			latest, readErr := db.GetASMAgentContinuation(continuation.ID)
			if readErr != nil {
				return readErr
			}
			if latest.Status == "user_stopped" {
				return fmt.Errorf("user stopped the source Agent conversation")
			}
			now := time.Now().UTC()
			continuation.Status = "completed"
			continuation.CompletedAt = &now
			continuation.LastError = ""
			if updateErr := db.UpdateASMAgentContinuation(continuation); updateErr != nil {
				return updateErr
			}
			latest, readErr = db.GetASMAgentContinuation(continuation.ID)
			if readErr != nil {
				return readErr
			}
			if latest.Status == "user_stopped" {
				return fmt.Errorf("user stopped the source Agent conversation")
			}
			return nil
		})
		return err
	}
	asmService.SetAgentContinuationHooks(
		func(conversationID string) (bool, time.Time) {
			return agentHandler.ConversationTaskRuntimeState(conversationID)
		},
		func(ctx context.Context, continuation *database.ASMAgentContinuation, _ string) error {
			if continuation.DeliveryMode == asm.ContinuationDeliveryNextCheckpoint && continuation.AgentWasRunning {
				prompt, hasPendingResults, err := asmService.PrepareAgentContinuationPrompt(continuation)
				if err != nil {
					return fmt.Errorf("failed to generate ASM Agent continuation prompt: %w", err)
				}
				if !hasPendingResults {
					return nil
				}
				claimed, accepted, err := db.ClaimASMAgentContinuationForDelivery(continuation.ID)
				if err != nil {
					return err
				}
				if !accepted {
					if claimed.Status == "agent_consumed" {
						return nil
					}
					if claimed.Status == "user_stopped" {
						return fmt.Errorf("user stopped the source Agent conversation")
					}
					return fmt.Errorf("ASM Agent continuation cannot be executed in its current state: %s", claimed.Status)
				}
				*continuation = *claimed
				if agentHandler.TaskManager().PushAgentTurnLoopSafePoint(continuation.ConversationID, prompt) {
					now := time.Now().UTC()
					continuation.Status, continuation.CompletedAt, continuation.LastError = "completed", &now, ""
					return db.UpdateASMAgentContinuation(continuation)
				}
				return agentTurnLoops.EnqueueAndWait(ctx, continuation.ConversationID, continuation.ID, func(turnCtx context.Context) error {
					return deliverASMContinuationTurn(turnCtx, continuation, true)
				})
			}
			return agentTurnLoops.EnqueueAndWait(ctx, continuation.ConversationID, continuation.ID, func(turnCtx context.Context) error {
				return deliverASMContinuationTurn(turnCtx, continuation, false)
			})
		},
	)
	asmService.StartResultSyncWorker(asmWorkerCtx, 10*time.Second)

	// Set vulnerability tool registrar (built-in tools; required)
	vulnerabilityRegistrar := func() error {
		registerVulnerabilityTools(mcpServer, db, log.Logger)
		registerAssetTools(mcpServer, db, log.Logger)
		registerProjectScopeTools(mcpServer, db, log.Logger)
		registerProjectFactTools(mcpServer, db, cfg, log.Logger)
		registerVisionTools(mcpServer, cfg, log.Logger)
		return nil
	}
	configHandler.SetVulnerabilityToolRegistrar(vulnerabilityRegistrar)

	// Set WebShell tool registrar (re-registered on ApplyConfig)
	webshellRegistrar := func() error {
		registerWebshellTools(mcpServer, db, webshellHandler, log.Logger)
		registerWebshellManagementTools(mcpServer, db, webshellHandler, log.Logger)
		return nil
	}
	configHandler.SetWebshellToolRegistrar(webshellRegistrar)

	// Skills are provided by the Pi skill middleware (multi-agent); MCP-form skill tools are not registered here
	configHandler.SetSkillsToolRegistrar(func() error { return nil })

	handler.RegisterBatchTaskMCPTools(mcpServer, agentHandler, log.Logger)
	handler.RegisterDeepAssessmentMCPTools(mcpServer, agentHandler, log.Logger)
	batchTaskToolRegistrar := func() error {
		handler.RegisterBatchTaskMCPTools(mcpServer, agentHandler, log.Logger)
		handler.RegisterDeepAssessmentMCPTools(mcpServer, agentHandler, log.Logger)
		return nil
	}
	configHandler.SetBatchTaskToolRegistrar(batchTaskToolRegistrar)
	configHandler.SetASMToolRegistrar(func() error {
		registerASMTools(mcpServer, asmService, db, log.Logger)
		return nil
	})

	// Set knowledge base initializer (for dynamic initialization; must be set after App creation)
	configHandler.SetKnowledgeInitializer(func() (*handler.KnowledgeHandler, error) {
		knowledgeHandler, err := initializeKnowledge(cfg, db, knowledgeDBConn, mcpServer, agentHandler, app, log.Logger)
		if err != nil {
			return nil, err
		}

		// After dynamic initialization, set the knowledge tool registrar and retriever updater
		// so tools can be re-registered on subsequent ApplyConfig calls
		if app.knowledgeRetriever != nil && app.knowledgeManager != nil {
			// Create closures capturing references to knowledgeRetriever and knowledgeManager
			registrar := func() error {
				knowledge.RegisterKnowledgeTool(mcpServer, app.knowledgeRetriever, app.knowledgeManager, log.Logger)
				return nil
			}
			configHandler.SetKnowledgeToolRegistrar(registrar)
			// Set retriever updater so retriever configuration is updated on ApplyConfig
			configHandler.SetRetrieverUpdater(app.knowledgeRetriever)
			log.Logger.Info("knowledge tool registrar and retriever updater set after dynamic initialization")
		}

		return knowledgeHandler, nil
	})

	// If the knowledge base is enabled, set the knowledge tool registrar and retriever updater
	if cfg.Knowledge.Enabled && knowledgeRetriever != nil && knowledgeManager != nil {
		// Create closures capturing references to knowledgeRetriever and knowledgeManager
		registrar := func() error {
			knowledge.RegisterKnowledgeTool(mcpServer, knowledgeRetriever, knowledgeManager, log.Logger)
			return nil
		}
		configHandler.SetKnowledgeToolRegistrar(registrar)
		// Set retriever updater so retriever configuration is updated on ApplyConfig
		configHandler.SetRetrieverUpdater(knowledgeRetriever)
	}

	// Set robot connection restarter so new DingTalk/Lark/WeChat configuration takes effect after the frontend applies it without restarting the service
	configHandler.SetRobotRestarter(app)

	wechatRobotHandler := handler.NewWechatRobotHandler(cfg, configHandler, log.Logger)

	configHandler.SetC2Runtime(app)
	configHandler.SetC2ToolRegistrar(func() error {
		if app.config.C2.EnabledEffective() && app.c2Manager != nil {
			registerC2Tools(mcpServer, app.c2Manager, log.Logger, app.config.Server.Port)
		}
		return nil
	})

	updateHandler := handler.NewUpdateHandler(configDir, log.Logger, auditSvc,
		app.updateRestart(configDir), updateActivation, configHandler.UpdateSource, configHandler.SetUpdateSource).
		WithUpdateConfig(configHandler.GetUpdateConfig, configHandler.SetUpdateConfig)

	// Set up routes (using the App instance to dynamically access handlers)
	setupRoutes(
		router,
		authHandler,
		agentHandler,
		monitorHandler,
		notificationHandler,
		conversationHandler,
		robotHandler,
		wechatRobotHandler,
		configHandler,
		externalMCPHandler,
		asmHandler,
		attackChainHandler,
		app, // Pass App instance to dynamically access knowledgeHandler
		vulnerabilityHandler,
		assetHandler,
		projectHandler,
		workflowHandler,
		webshellHandler,
		chatUploadsHandler,
		roleHandler,
		skillsHandler,
		markdownAgentsHandler,
		fofaHandler,
		terminalHandler,
		app.c2Handler,
		auditHandler,
		auditSvc,
		rbacHandler,
		mcpServer,
		authManager,
		openAPIHandler,
		updateHandler,
	)

	agentHandler.StartDeepAssessmentRecovery()
	keepInstanceLock = true
	return app, nil

}

// mcpHandlerWithAuth forwards to the MCP handler after authentication passes; if auth_header is configured it validates the request header, otherwise it allows the request directly
func (a *App) mcpHandlerWithAuth(w http.ResponseWriter, r *http.Request) {
	cfg := a.config.MCP
	if authHeader := strings.TrimSpace(r.Header.Get("Authorization")); len(authHeader) > 7 && strings.EqualFold(authHeader[:7], "Bearer ") {
		if session, ok := a.auth.ValidateToken(strings.TrimSpace(authHeader[7:])); ok && session.Permissions["mcp:execute"] {
			principal := authctx.NewPrincipalWithScopes(session.UserID, session.Username, session.Scope, session.Permissions, session.PermissionScopes)
			a.mcpServer.HandleHTTP(w, r.WithContext(authctx.WithPrincipal(r.Context(), principal)))
			return
		}
	}
	if !cfg.AllowGlobalAccess || strings.TrimSpace(cfg.AuthHeader) == "" || strings.TrimSpace(cfg.AuthHeaderValue) == "" {
		http.Error(w, "use an authorized user bearer token; global MCP service access is disabled", http.StatusUnauthorized)
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get(cfg.AuthHeader)), []byte(cfg.AuthHeaderValue)) != 1 {
		a.logger.Logger.Debug("MCP authentication failed: header missing or value mismatch", zap.String("header", cfg.AuthHeader))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"unauthorized"}`))
		return
	}
	permissions := make(map[string]bool, len(security.PermissionCatalog))
	for permission := range security.PermissionCatalog {
		permissions[permission] = true
	}
	principal := authctx.NewPrincipal("service:mcp", "mcp-service", database.RBACScopeAll, permissions)
	r = r.WithContext(authctx.WithPrincipal(r.Context(), principal))
	a.mcpServer.HandleHTTP(w, r)
}

// Run starts the application (backward compatible; does not support graceful shutdown)
func (a *App) Run() error {
	return a.RunWithContext(context.Background())
}

// RestoreUpdateSessions consumes the handoff before the new HTTP listener starts.
func (a *App) RestoreUpdateSessions(handoff *os.File) {
	if handoff == nil {
		return
	}
	defer handoff.Close()
	if err := a.auth.RestoreRestartSessions(handoff); err != nil {
		a.logger.Warn("failed to restore login sessions from before the update", zap.Error(err))
	}
}

// RunWithContext starts the application and supports graceful shutdown via context cancellation
func (a *App) RunWithContext(ctx context.Context) error {
	// Start MCP server (if enabled)
	var mcpServer *http.Server
	if a.config.MCP.Enabled {
		mcpAddr := fmt.Sprintf("%s:%d", a.config.MCP.Host, a.config.MCP.Port)
		a.logger.Info("starting MCP server", zap.String("address", mcpAddr))

		mux := http.NewServeMux()
		mux.HandleFunc("/mcp", a.mcpHandlerWithAuth)

		mcpServer = &http.Server{Addr: mcpAddr, Handler: mux}
		go func() {
			if err := mcpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				a.logger.Error("MCP server failed to start", zap.Error(err))
			}
		}()
	}

	// Start main server (optional HTTPS + HTTP/2, see config server.tls_*)
	addr := fmt.Sprintf("%s:%d", a.config.Server.Host, a.config.Server.Port)
	tlsMode, tlsConf, certFile, keyFile, tlsErr := prepareMainServerTLS(&a.config.Server, a.configDir)
	if tlsErr != nil {
		return tlsErr
	}

	var mainHandler http.Handler = a.router
	if a.pluginHub != nil {
		var pluginTLS *tls.Config
		if tlsMode != mainTLSOff {
			pluginTLS, tlsErr = ensureMainTLSConfigCerts(tlsMode, tlsConf, certFile, keyFile)
			if tlsErr != nil {
				return fmt.Errorf("failed to initialize plugin listener certificate: %w", tlsErr)
			}
		}
		if err := a.pluginHub.StartServices(a.config.Server.Host, a.config.Server.Port, pluginTLS); err != nil {
			a.logger.Warn("Plugin model gateway unavailable", zap.Error(err))
		}
		defer a.pluginHub.CloseServices()
		mainHandler = a.pluginHub.WebHandler(mainHandler)
		if err := a.pluginHub.Start(ctx); err != nil {
			a.logger.Warn("Plugin runtime unavailable", zap.Error(err))
		}
	}
	srv := &http.Server{Addr: addr, Handler: mainHandler, ReadHeaderTimeout: 15 * time.Second}
	var mainMux *mainServerMux
	httpRedirect := config.ServerHTTPRedirectEnabled(&a.config.Server)
	if tlsMode != mainTLSOff {
		srv.TLSConfig = tlsConf
		if err := http2.ConfigureServer(srv, &http2.Server{}); err != nil {
			return fmt.Errorf("failed to configure main server HTTP/2: %w", err)
		}
		switch tlsMode {
		case mainTLSFromFiles:
			a.logger.Debug("starting HTTPS main server (HTTP/2 negotiation enabled)",
				zap.String("address", addr),
				zap.String("cert", certFile),
			)
		case mainTLSAutoSelfSigned:
			a.logger.Debug("starting HTTPS main server (automatic self-signed certificate, testing only; HTTP/2 negotiation enabled)",
				zap.String("address", addr),
			)
		}
		if httpRedirect {
			a.logger.Debug("HTTP→HTTPS automatic redirect enabled (same-port sniffing split)", zap.String("address", addr))
		}
	} else {
		a.logger.Debug("starting HTTP main server", zap.String("address", addr))
	}

	// Watch for context cancellation and gracefully shut down the HTTP server
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if mainMux != nil {
			if err := mainMux.Shutdown(shutdownCtx); err != nil {
				a.logger.Error("failed to shut down HTTP/HTTPS split server", zap.Error(err))
			}
		} else if err := srv.Shutdown(shutdownCtx); err != nil {
			a.logger.Error("failed to shut down HTTP server", zap.Error(err))
		}
		if mcpServer != nil {
			if err := mcpServer.Shutdown(shutdownCtx); err != nil {
				a.logger.Error("failed to shut down MCP server", zap.Error(err))
			}
		}
	}()

	var err error
	switch {
	case tlsMode != mainTLSOff && httpRedirect:
		var tlsConfReady *tls.Config
		tlsConfReady, err = ensureMainTLSConfigCerts(tlsMode, tlsConf, certFile, keyFile)
		if err != nil {
			return fmt.Errorf("failed to load TLS certificate: %w", err)
		}
		srv.TLSConfig = tlsConfReady
		var ln net.Listener
		ln, err = net.Listen("tcp", addr)
		if err != nil {
			return err
		}
		mainMux = newMainServerMux(ln, srv, portFromListenAddr(addr), a.logger.Logger)
		err = mainMux.Serve()
	case tlsMode == mainTLSOff:
		err = srv.ListenAndServe()
	case tlsMode == mainTLSFromFiles:
		err = srv.ListenAndServeTLS(certFile, keyFile)
	case tlsMode == mainTLSAutoSelfSigned:
		var ln net.Listener
		ln, err = tls.Listen("tcp", addr, srv.TLSConfig)
		if err == nil {
			err = srv.Serve(ln)
		}
	default:
		err = srv.ListenAndServe()
	}
	if err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

// Shutdown shuts down the application.
func (a *App) Shutdown() {
	a.shutdownOnce.Do(a.shutdown)
}

func (a *App) shutdown() {
	defer func() {
		if sb := sandbox.Default(); sb != nil {
			if err := sb.Close(); err != nil {
				a.logger.Warn("Sandbox cleanup unconfirmed", zap.Error(err))
			}
		}
	}()
	if a.pluginHub != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 32*time.Second)
		if err := a.pluginHub.Close(ctx); err != nil {
			a.logger.Warn("Could not finish plugin runtime cleanup", zap.Error(err))
		}
		cancel()
	}
	if a.agentHandler != nil {
		a.agentHandler.ShutdownTasks()
	}
	if a.alertCancel != nil {
		a.alertCancel()
		a.alertCancel = nil
	}
	if a.asmResultSyncCancel != nil {
		a.asmResultSyncCancel()
		a.asmResultSyncCancel = nil
	}

	// Stop DingTalk/Lark long connections
	a.robotMu.Lock()
	if a.dingCancel != nil {
		a.dingCancel()
		a.dingCancel = nil
	}
	if a.larkCancel != nil {
		a.larkCancel()
		a.larkCancel = nil
	}
	a.robotMu.Unlock()

	a.shutdownC2()

	// Stop all external MCP clients
	if a.externalMCPMgr != nil {
		a.externalMCPMgr.StopAll()
	}
	agentruntime.CloseIdleWorkers()

	// Close knowledge base database connection (if using a separate database)
	if a.knowledgeDB != nil {
		if err := a.knowledgeDB.Close(); err != nil {
			a.logger.Logger.Warn("failed to close knowledge base database connection", zap.Error(err))
		}
	}

	// Close main database connection
	if a.db != nil {
		if err := a.db.Close(); err != nil {
			a.logger.Logger.Warn("failed to close main database connection", zap.Error(err))
		}
	}
	if a.instanceUnlock != nil {
		a.instanceUnlock()
		a.instanceUnlock = nil
	}
}

// startRobotConnections starts DingTalk/Lark long connections from the current configuration (does not close existing connections first; used only for initial startup)
func (a *App) startRobotConnections() {
	a.robotMu.Lock()
	defer a.robotMu.Unlock()
	cfg := a.config
	if cfg.Robots.Lark.Enabled && cfg.Robots.Lark.AppID != "" && cfg.Robots.Lark.AppSecret != "" {
		ctx, cancel := context.WithCancel(context.Background())
		a.larkCancel = cancel
		go robot.StartLark(ctx, cfg.Robots, a.robotHandler, a.logger.Logger)
	}
	if cfg.Robots.Dingtalk.Enabled && cfg.Robots.Dingtalk.ClientID != "" && cfg.Robots.Dingtalk.ClientSecret != "" {
		ctx, cancel := context.WithCancel(context.Background())
		a.dingCancel = cancel
		go robot.StartDing(ctx, cfg.Robots, a.robotHandler, a.logger.Logger)
	}
	if cfg.Robots.Wechat.Enabled && cfg.Robots.Wechat.BotToken != "" {
		ctx, cancel := context.WithCancel(context.Background())
		a.wechatCancel = cancel
		go robot.StartWechat(ctx, cfg.Robots, a.robotHandler, cfg.Version, a.logger.Logger)
	}
	if cfg.Robots.Telegram.Enabled && strings.TrimSpace(cfg.Robots.Telegram.BotToken) != "" {
		ctx, cancel := context.WithCancel(context.Background())
		a.telegramCancel = cancel
		go robot.StartTelegram(ctx, cfg.Robots, a.robotHandler, a.logger.Logger)
	}
	if cfg.Robots.Slack.Enabled && strings.TrimSpace(cfg.Robots.Slack.BotToken) != "" && strings.TrimSpace(cfg.Robots.Slack.AppToken) != "" {
		ctx, cancel := context.WithCancel(context.Background())
		a.slackCancel = cancel
		go robot.StartSlack(ctx, cfg.Robots, a.robotHandler, a.logger.Logger)
	}
	if cfg.Robots.Discord.Enabled && strings.TrimSpace(cfg.Robots.Discord.BotToken) != "" {
		ctx, cancel := context.WithCancel(context.Background())
		a.discordCancel = cancel
		go robot.StartDiscord(ctx, cfg.Robots, a.robotHandler, a.logger.Logger)
	}
	if cfg.Robots.QQ.Enabled && strings.TrimSpace(cfg.Robots.QQ.AppID) != "" && strings.TrimSpace(cfg.Robots.QQ.ClientSecret) != "" {
		ctx, cancel := context.WithCancel(context.Background())
		a.qqCancel = cancel
		go robot.StartQQ(ctx, cfg.Robots, a.robotHandler, a.logger.Logger)
	}
}

// RestartRobotConnections restarts DingTalk/Lark/WeChat long connections so that configuration applied by the frontend takes effect immediately (implements handler.RobotRestarter)
func (a *App) RestartRobotConnections() {
	a.robotMu.Lock()
	if a.dingCancel != nil {
		a.dingCancel()
		a.dingCancel = nil
	}
	if a.larkCancel != nil {
		a.larkCancel()
		a.larkCancel = nil
	}
	if a.wechatCancel != nil {
		a.wechatCancel()
		a.wechatCancel = nil
	}
	if a.telegramCancel != nil {
		a.telegramCancel()
		a.telegramCancel = nil
	}
	if a.slackCancel != nil {
		a.slackCancel()
		a.slackCancel = nil
	}
	if a.discordCancel != nil {
		a.discordCancel()
		a.discordCancel = nil
	}
	if a.qqCancel != nil {
		a.qqCancel()
		a.qqCancel = nil
	}
	a.robotMu.Unlock()
	// Give the old goroutines a little time to exit
	time.Sleep(200 * time.Millisecond)
	a.startRobotConnections()
}

// setupRoutes sets up routes
func pluginAwarePlatformAuth(manager *security.AuthManager, proxy config.PluginProxyConfig) gin.HandlerFunc {
	if proxy.Effective().Mode == "port" {
		return security.AuthMiddlewareWithoutCookie(manager)
	}
	return security.AuthMiddleware(manager)
}

func setupRoutes(
	router *gin.Engine,
	authHandler *handler.AuthHandler,
	agentHandler *handler.AgentHandler,
	monitorHandler *handler.MonitorHandler,
	notificationHandler *handler.NotificationHandler,
	conversationHandler *handler.ConversationHandler,
	robotHandler *handler.RobotHandler,
	wechatRobotHandler *handler.WechatRobotHandler,
	configHandler *handler.ConfigHandler,
	externalMCPHandler *handler.ExternalMCPHandler,
	asmHandler *handler.ASMHandler,
	attackChainHandler *handler.AttackChainHandler,
	app *App, // Pass App instance to dynamically access knowledgeHandler
	vulnerabilityHandler *handler.VulnerabilityHandler,
	assetHandler *handler.AssetHandler,
	projectHandler *handler.ProjectHandler,
	workflowHandler *handler.WorkflowHandler,
	webshellHandler *handler.WebShellHandler,
	chatUploadsHandler *handler.ChatUploadsHandler,
	roleHandler *handler.RoleHandler,
	skillsHandler *handler.SkillsHandler,
	markdownAgentsHandler *handler.MarkdownAgentsHandler,
	fofaHandler *handler.FofaHandler,
	terminalHandler *handler.TerminalHandler,
	c2Handler *handler.C2Handler,
	auditHandler *handler.AuditHandler,
	auditSvc *audit.Service,
	rbacHandler *handler.RBACHandler,
	mcpServer *mcp.Server,
	authManager *security.AuthManager,
	openAPIHandler *handler.OpenAPIHandler,
	updateHandler *handler.UpdateHandler,
) {
	platformAuth := pluginAwarePlatformAuth(authManager, app.config.Plugins.Proxy)
	// API routes
	api := router.Group("/api")

	// Authentication routes
	authRoutes := api.Group("/auth")
	loginRL := security.NewRateLimiter(10, 1*time.Minute)
	{
		authRoutes.POST("/login", security.RateLimitMiddleware(loginRL), authHandler.Login)
		authRoutes.POST("/logout", platformAuth, authHandler.Logout)
		authRoutes.POST("/change-password", platformAuth, security.RequirePermission("auth:self"), authHandler.ChangePassword)
		authRoutes.GET("/validate", updateHandler.SetBootHeader, platformAuth, authHandler.Validate)
		authRoutes.POST("/robot-binding-code", platformAuth, security.RequirePermission("auth:self"), robotHandler.CreateRobotBindingCode)
		authRoutes.GET("/robot-bindings", platformAuth, security.RequirePermission("auth:self"), robotHandler.ListMyRobotBindings)
		authRoutes.DELETE("/robot-bindings/:id", platformAuth, security.RequirePermission("auth:self"), robotHandler.DeleteMyRobotBinding)
	}

	// Robot callbacks (no login required; called by WeCom/DingTalk/Lark servers)
	// Add rate limit: at most 60 requests per IP per minute to prevent abuse
	robotRL := security.NewRateLimiter(60, 1*time.Minute)
	robotGroup := api.Group("/robot")
	robotGroup.Use(security.RateLimitMiddleware(robotRL))
	{
		robotGroup.GET("/wecom", robotHandler.HandleWecomGET)
		robotGroup.POST("/wecom", robotHandler.HandleWecomPOST)
		robotGroup.POST("/dingtalk", robotHandler.HandleDingtalkPOST)
		robotGroup.POST("/lark", robotHandler.HandleLarkPOST)
	}

	protected := api.Group("")
	protected.Use(handler.MaintenanceGate())
	protected.Use(platformAuth)
	protected.Use(security.RBACMiddlewareWithDenyHook(app.db, func(c *gin.Context, reason, permission string) {
		if auditSvc != nil {
			auditSvc.Record(c, audit.Entry{
				Level: "warn", Category: "rbac", Action: "access_denied", Result: "failure",
				Message: "RBAC access denied", ResourceType: "route", ResourceID: c.FullPath(),
				Detail: map[string]interface{}{"reason": reason, "permission": permission, "method": c.Request.Method},
			})
		}
	}))
	handler.NewPluginHandler(app.db, auditSvc, app.pluginHub).Register(protected)
	{
		protected.GET("/rbac/me", rbacHandler.Me)
		protected.GET("/rbac/metadata", rbacHandler.Metadata)
		protected.GET("/rbac/users", rbacHandler.ListUsers)
		protected.POST("/rbac/users", rbacHandler.CreateUser)
		protected.PUT("/rbac/users/:id", rbacHandler.UpdateUser)
		protected.DELETE("/rbac/users/:id", rbacHandler.DeleteUser)
		protected.GET("/rbac/roles", rbacHandler.ListRoles)
		protected.POST("/rbac/roles", rbacHandler.CreateRole)
		protected.PUT("/rbac/roles/:id", rbacHandler.UpdateRole)
		protected.DELETE("/rbac/roles/:id", rbacHandler.DeleteRole)
		protected.GET("/rbac/resource-assignments", rbacHandler.ListResourceAssignments)
		protected.GET("/rbac/resources", rbacHandler.ListAssignableResources)
		protected.POST("/rbac/resource-assignments", rbacHandler.AssignResource)
		protected.DELETE("/rbac/resource-assignments/:id", rbacHandler.DeleteResourceAssignment)

		// Robot test (login required): POST /api/robot/test, body: {"platform":"dingtalk","user_id":"test","text":"help"}, used to verify robot logic
		protected.POST("/robot/test", robotHandler.HandleRobotTest)

		// WeChat iLink QR code binding (login required)
		protected.POST("/robot/wechat/qrcode", wechatRobotHandler.HandleWechatQRCode)
		protected.GET("/robot/wechat/qrcode/status", wechatRobotHandler.HandleWechatQRCodeStatus)
		protected.POST("/robot/wechat/qrcode/verify", wechatRobotHandler.HandleWechatVerifyCode)
		protected.GET("/robot/wechat/status", wechatRobotHandler.HandleWechatStatus)

		// Pi single agent (ChatModelAgent + Runner; does not depend on multi_agent.enabled)
		protected.POST("/agent", agentHandler.SingleAgentLoop)
		protected.POST("/agent/runs", agentHandler.SubmitSingleAgentRun)
		protected.POST("/multi-agent/runs", agentHandler.SubmitMultiAgentRun)
		protected.GET("/agent/runs/:runId", agentHandler.GetAgentRun)
		protected.GET("/multi-agent/runs/:runId", agentHandler.GetAgentRun)
		protected.POST("/agent/stream", agentHandler.SingleAgentLoopStream)
		// Transport aliases for installed older clients; all execute the same Pi handlers.
		protected.POST("/eino-agent", agentHandler.SingleAgentLoop)
		protected.POST("/eino-agent/runs", agentHandler.SubmitSingleAgentRun)
		protected.GET("/eino-agent/runs/:runId", agentHandler.GetAgentRun)
		protected.POST("/eino-agent/stream", agentHandler.SingleAgentLoopStream)
		protected.GET("/hitl/pending", agentHandler.ListHITLPending)
		protected.GET("/hitl/logs", agentHandler.ListHITLLogs)
		protected.DELETE("/hitl/logs", agentHandler.DeleteHITLLogs)
		protected.GET("/hitl/logs/:id", agentHandler.GetHITLLog)
		protected.POST("/hitl/decision", agentHandler.DecideHITLInterrupt)
		protected.POST("/hitl/dismiss", agentHandler.DismissHITLInterrupt)
		protected.GET("/hitl/config/:conversationId", agentHandler.GetHITLConversationConfig)
		protected.PUT("/hitl/config", agentHandler.UpsertHITLConversationConfig)
		protected.PUT("/hitl/config/:conversationId/human-approval", agentHandler.RequireHITLConversationHumanApproval)
		protected.GET("/hitl/tool-whitelist", agentHandler.GetHITLGlobalToolWhitelist)
		protected.PUT("/hitl/tool-whitelist", agentHandler.SetHITLGlobalToolWhitelist)
		protected.POST("/hitl/tool-whitelist", agentHandler.MergeHITLGlobalToolWhitelist)
		protected.GET("/hitl/default-config", agentHandler.GetHITLDefaultConfig)
		protected.PUT("/hitl/default-config", agentHandler.UpdateHITLDefaultConfig)
		protected.GET("/hitl/default-reviewer", agentHandler.GetHITLDefaultReviewer)
		protected.PUT("/hitl/default-reviewer", agentHandler.UpdateHITLDefaultReviewer)
		protected.GET("/hitl/audit-strategy", agentHandler.GetHITLAuditStrategy)
		protected.PUT("/hitl/audit-strategy", agentHandler.UpdateHITLAuditStrategy)
		// Agent Loop cancellation and task list
		protected.POST("/agent-loop/cancel", agentHandler.CancelAgentLoop)
		protected.GET("/agent-loop/tasks", agentHandler.ListAgentTasks)
		protected.GET("/agent-loop/task-events", agentHandler.SubscribeAgentTaskEvents)
		protected.GET("/agent-loop/tasks/completed", agentHandler.ListCompletedTasks)

		// Agent DeepAgent multi-agent (coexists with single agent; requires config.multi_agent.enabled)
		// Multi-agent routes are always registered; availability is determined at runtime by h.config.MultiAgent.Enabled (no restart needed after applying configuration)
		protected.POST("/multi-agent", agentHandler.MultiAgentLoop)
		protected.POST("/multi-agent/stream", agentHandler.MultiAgentLoopStream)
		protected.GET("/multi-agent/markdown-agents", markdownAgentsHandler.ListMarkdownAgents)
		protected.GET("/multi-agent/markdown-agents/:filename", markdownAgentsHandler.GetMarkdownAgent)
		protected.POST("/multi-agent/markdown-agents", markdownAgentsHandler.CreateMarkdownAgent)
		protected.PUT("/multi-agent/markdown-agents/:filename", markdownAgentsHandler.UpdateMarkdownAgent)
		protected.DELETE("/multi-agent/markdown-agents/:filename", markdownAgentsHandler.DeleteMarkdownAgent)

		// Info gathering - FOFA query (backend proxy)
		protected.POST("/fofa/search", fofaHandler.Search)
		// Info gathering - parse natural language into FOFA syntax (requires manual confirmation before querying)
		protected.POST("/fofa/parse", fofaHandler.ParseNaturalLanguage)

		// Asset management
		protected.GET("/assets", assetHandler.List)
		protected.GET("/assets/selection", assetHandler.Selection)
		protected.GET("/assets/stats", assetHandler.Stats)
		protected.GET("/assets/collections", assetHandler.ListCollections)
		protected.GET("/assets/collections/:id", assetHandler.GetCollection)
		protected.GET("/assets/:id/facts", assetHandler.Facts)
		protected.POST("/assets/import", assetHandler.Import)
		protected.POST("/assets/scan-links", assetHandler.RecordScans)
		protected.PUT("/assets/bulk", assetHandler.BulkUpdate)
		protected.PUT("/assets/project-binding", assetHandler.UpdateProjectBinding)
		protected.POST("/assets/batch-delete", assetHandler.BatchDelete)
		protected.POST("/assets/merge", security.RequirePermission("asset:write"), assetHandler.Merge)
		protected.PUT("/assets/:id", assetHandler.Update)
		protected.DELETE("/assets/:id", assetHandler.Delete)

		// Deep assessments have independent APIs, state, permissions and UI.
		protected.GET("/deep-assessments/options", agentHandler.DeepAssessmentOptions)
		protected.GET("/deep-assessments", agentHandler.ListDeepAssessments)
		protected.POST("/deep-assessments", agentHandler.CreateDeepAssessment)
		protected.GET("/deep-assessments/:id", agentHandler.GetDeepAssessment)
		protected.POST("/deep-assessments/:id/question", security.RequirePermission("agent:execute"), agentHandler.AskDeepAssessment)
		protected.GET("/deep-assessments/:id/graph", agentHandler.DeepAssessmentGraph)
		protected.GET("/deep-assessments/:id/assets", agentHandler.DeepAssessmentAssets)
		protected.POST("/deep-assessments/:id/assets", agentHandler.DeepAssessmentAssets)
		protected.GET("/deep-assessments/:id/surface-items", agentHandler.DeepAssessmentSurfaceItems)
		protected.POST("/deep-assessments/:id/surface-items", agentHandler.DeepAssessmentSurfaceItems)
		protected.PUT("/deep-assessments/:id/surface-items/:itemId", agentHandler.DeepAssessmentSurfaceItems)
		protected.GET("/deep-assessments/:id/credentials", agentHandler.DeepAssessmentCredentials)
		protected.POST("/deep-assessments/:id/credentials", agentHandler.DeepAssessmentCredentials)
		protected.PUT("/deep-assessments/:id/credentials/:credId", agentHandler.DeepAssessmentCredentials)
		protected.DELETE("/deep-assessments/:id/credentials/:credId", agentHandler.DeepAssessmentCredentials)
		protected.GET("/deep-assessments/:id/facts", agentHandler.DeepAssessmentFacts)
		protected.GET("/deep-assessments/:id/acceptance", agentHandler.DeepAssessmentAcceptance)
		protected.POST("/deep-assessments/:id/acceptance/auto-link", agentHandler.AutoLinkDeepAssessmentAcceptance)
		protected.GET("/deep-assessments/:id/coverage", agentHandler.DeepAssessmentCoverage)
		protected.GET("/deep-assessments/:id/ledger", agentHandler.DeepAssessmentLedger)
		protected.GET("/deep-assessments/:id/acceptance/sources", agentHandler.DeepAssessmentAcceptanceSources)
		protected.PUT("/deep-assessments/:id/acceptance/:criterion", agentHandler.SaveDeepAssessmentAcceptance)
		protected.GET("/deep-assessments/:id/evidence-path", agentHandler.DeepAssessmentEvidencePath)
		protected.GET("/deep-assessments/:id/evidence-history", agentHandler.DeepAssessmentEvidenceHistory)
		protected.GET("/deep-assessments/:id/endpoint-evidence", agentHandler.DeepAssessmentEndpointEvidence)
		protected.PUT("/deep-assessments/:id/endpoint-evidence", agentHandler.DeepAssessmentEndpointEvidence)
		protected.GET("/deep-assessments/:id/intents", agentHandler.DeepAssessmentIntents)
		protected.GET("/deep-assessments/:id/graph/node", agentHandler.DeepAssessmentNode)
		protected.GET("/deep-assessments/:id/vulnerabilities", agentHandler.DeepAssessmentFindings)
		protected.GET("/deep-assessments/:id/vulnerability-cases", agentHandler.DeepAssessmentVulnerabilityCases)
		protected.POST("/deep-assessments/:id/vulnerabilities/consolidate", agentHandler.ConsolidateDeepAssessmentFindings)
		protected.GET("/deep-assessments/:id/vulnerabilities/:vulnerabilityId", agentHandler.DeepAssessmentFinding)
		protected.GET("/deep-assessments/:id/vulnerabilities/:vulnerabilityId/export", agentHandler.ExportDeepAssessmentFindingMarkdown)
		protected.GET("/deep-assessments/:id/steps/:stepId", agentHandler.DeepAssessmentStep)
		protected.GET("/deep-assessments/:id/events", agentHandler.DeepAssessmentEvents)
		protected.GET("/deep-assessments/:id/receipts", agentHandler.DeepAssessmentReceipts)
		protected.GET("/deep-assessments/:id/report", agentHandler.DeepAssessmentReport)
		protected.POST("/deep-assessments/:id/control/:action", agentHandler.ControlDeepAssessment)
		protected.DELETE("/deep-assessments/:id", agentHandler.DeleteDeepAssessment)
		// Batch task management
		protected.POST("/batch-tasks", agentHandler.CreateBatchQueue)
		protected.GET("/batch-tasks", agentHandler.ListBatchQueues)
		protected.GET("/batch-tasks/:queueId", agentHandler.GetBatchQueue)
		protected.POST("/batch-tasks/:queueId/start", agentHandler.StartBatchQueue)
		protected.POST("/batch-tasks/:queueId/rerun", agentHandler.RerunBatchQueue)
		protected.POST("/batch-tasks/:queueId/pause", agentHandler.PauseBatchQueue)
		protected.PUT("/batch-tasks/:queueId/metadata", agentHandler.UpdateBatchQueueMetadata)
		protected.PUT("/batch-tasks/:queueId/schedule", agentHandler.UpdateBatchQueueSchedule)
		protected.PUT("/batch-tasks/:queueId/schedule-enabled", agentHandler.SetBatchQueueScheduleEnabled)
		protected.DELETE("/batch-tasks/:queueId", agentHandler.DeleteBatchQueue)
		protected.PUT("/batch-tasks/:queueId/tasks/:taskId", agentHandler.UpdateBatchTask)
		protected.POST("/batch-tasks/:queueId/tasks/:taskId/run", agentHandler.RunSingleBatchTask)
		protected.POST("/batch-tasks/:queueId/tasks", agentHandler.AddBatchTask)
		protected.DELETE("/batch-tasks/:queueId/tasks/:taskId", agentHandler.DeleteBatchTask)

		// Conversation history
		protected.GET("/usage/tokens", conversationHandler.GetTokenUsageStats)
		protected.POST("/conversations", conversationHandler.CreateConversation)
		protected.GET("/conversations", conversationHandler.ListConversations)
		protected.GET("/conversations/:id", conversationHandler.GetConversation)
		protected.GET("/conversations/:id/token-usage", conversationHandler.GetConversationTokenUsageStats)
		protected.GET("/conversations/:id/plan-tasks", conversationHandler.GetConversationPlanTasks)
		protected.GET("/messages/:id/process-details", conversationHandler.GetMessageProcessDetails)
		protected.GET("/process-details/:id", conversationHandler.GetProcessDetail)
		protected.PUT("/conversations/:id", conversationHandler.UpdateConversation)
		protected.PUT("/conversations/:id/project", conversationHandler.SetConversationProject)
		protected.DELETE("/conversations/:id", conversationHandler.DeleteConversation)
		protected.POST("/conversations/:id/delete-turn", conversationHandler.DeleteConversationTurn)
		protected.PUT("/conversations/:id/pinned", conversationHandler.UpdateConversationPinned)

		// Monitoring
		protected.GET("/monitor", monitorHandler.Monitor)
		protected.GET("/monitor/execution/:id", monitorHandler.GetExecution)
		protected.POST("/monitor/execution/:id/cancel", monitorHandler.CancelExecution)
		protected.POST("/monitor/executions/names", monitorHandler.BatchGetToolNames)
		protected.DELETE("/monitor/execution/:id", monitorHandler.DeleteExecution)
		protected.DELETE("/monitor/executions", monitorHandler.DeleteExecutions)
		protected.GET("/monitor/stats", monitorHandler.GetStats)
		protected.GET("/monitor/calls-timeline", monitorHandler.GetCallsTimeline)
		protected.GET("/notifications/summary", notificationHandler.GetSummary)
		protected.POST("/notifications/read", notificationHandler.MarkRead)

		// Configuration management
		configHandler.RegisterOperationsRoutes(protected)
		protected.GET("/config", configHandler.GetConfig)
		protected.GET("/config/web-search", configHandler.GetWebSearch)
		protected.PUT("/config/web-search", configHandler.UpdateWebSearch)
		protected.POST("/config/web-search/test", configHandler.TestWebSearch)
		protected.GET("/tool-guard", configHandler.GetToolGuard)
		protected.PUT("/tool-guard", configHandler.UpdateToolGuard)
		protected.POST("/tool-guard/test", configHandler.TestToolGuard)
		protected.GET("/config/tools", configHandler.GetTools)
		protected.GET("/config/tools/:name/schema", configHandler.GetToolSchema)
		protected.PUT("/config", configHandler.UpdateConfig)
		protected.POST("/config/apply", configHandler.ApplyConfig)
		protected.POST("/config/test-openai", configHandler.TestOpenAI)
		protected.POST("/config/detect-context", configHandler.DetectContext)
		protected.POST("/config/test-typesafe", configHandler.TestTypeSafe)
		protected.POST("/config/test-audit-model", configHandler.TestAuditModel)
		protected.POST("/config/test-vision", configHandler.TestVision)
		protected.POST("/config/test-embedding", configHandler.TestEmbedding)
		protected.POST("/config/list-models", configHandler.ListModels)

		// System update (keep this installation's own source up to date: view, check, apply, progress, rollback, adopt, update source)
		protected.GET("/system/update", updateHandler.GetStatus)
		protected.GET("/system/update/branches", updateHandler.Branches)
		protected.GET("/system/update/job", updateHandler.Job)
		protected.POST("/system/update/check", updateHandler.Check)
		protected.POST("/system/update/apply", updateHandler.Apply)
		protected.POST("/system/update/restart", updateHandler.Restart)
		protected.POST("/system/update/rollback", updateHandler.Rollback)
		protected.POST("/system/update/rollback/job", updateHandler.StartRollback)
		protected.POST("/system/update/adopt", updateHandler.Adopt)
		protected.POST("/system/update/source", updateHandler.SaveSource)

		// System settings - terminal (run commands to improve operations efficiency)
		protected.POST("/terminal/run", terminalHandler.RunCommand)
		protected.POST("/terminal/run/stream", terminalHandler.RunCommandStream)
		protected.GET("/terminal/ws", terminalHandler.RunCommandWS)

		// Platform audit logs
		protected.GET("/audit/meta", auditHandler.Meta)
		protected.GET("/audit/summary", auditHandler.Summary)
		protected.GET("/audit/logs", auditHandler.ListLogs)
		protected.GET("/audit/logs/export", auditHandler.ExportLogs)
		protected.GET("/audit/logs/:id", auditHandler.GetLog)

		// Workspace storage usage and garbage cleanup
		protected.GET("/storage/meta", app.storageHandler.Meta)
		protected.GET("/storage/status", app.storageHandler.Status)
		protected.POST("/storage/cleanup", app.storageHandler.Cleanup)

		// External MCP management
		protected.GET("/external-mcp", externalMCPHandler.GetExternalMCPs)
		protected.GET("/external-mcp/stats", externalMCPHandler.GetExternalMCPStats)
		protected.GET("/external-mcp/:name", externalMCPHandler.GetExternalMCP)
		protected.PUT("/external-mcp/:name", externalMCPHandler.AddOrUpdateExternalMCP)
		protected.DELETE("/external-mcp/:name", externalMCPHandler.DeleteExternalMCP)
		protected.POST("/external-mcp/:name/start", externalMCPHandler.StartExternalMCP)
		protected.POST("/external-mcp/:name/stop", externalMCPHandler.StopExternalMCP)
		protected.GET("/external-mcp/:name/trust", externalMCPHandler.GetExternalMCPTrust)
		protected.POST("/external-mcp/:name/trust/approve", externalMCPHandler.ApproveExternalMCPTrust)

		// ASM external attack surface platform unified management, task center, Agent continuation, and deep asset/vulnerability import
		protected.GET("/asm/resources", asmHandler.List)
		protected.POST("/asm/resources", asmHandler.Create)
		protected.PUT("/asm/resources/:id", asmHandler.Update)
		protected.DELETE("/asm/resources/:id", asmHandler.Delete)
		protected.POST("/asm/resources/:id/test", asmHandler.Test)
		protected.GET("/asm/resources/:id/task-profile", security.RequirePermission("mcp:read"), asmHandler.TaskProfile)
		protected.GET("/asm/resources/:id/task-options", security.RequirePermission("mcp:read"), asmHandler.TaskOptions)
		protected.POST("/asm/resources/:id/templates", security.RequirePermission("mcp:write"), asmHandler.CreateTemplate)
		protected.POST("/asm/resources/:id/tasks", security.RequirePermission("mcp:write"), asmHandler.CreateTask)
		protected.GET("/asm/agent-continuations", security.RequirePermission("mcp:read"), asmHandler.ListAgentContinuations)
		protected.GET("/asm/tasks", asmHandler.ListTaskHistory)
		protected.GET("/asm/tasks/:id", asmHandler.GetTaskHistory)
		protected.POST("/asm/tasks/:id/sync", asmHandler.SyncTaskHistory)
		protected.POST("/asm/tasks/:id/stop", security.RequirePermission("mcp:write"), asmHandler.StopTaskHistory)
		protected.GET("/asm/tasks/:id/results", asmHandler.TaskHistoryResults)
		protected.GET("/asm/tasks/:id/results/detail", asmHandler.TaskHistoryResultDetail)
		protected.POST("/asm/tasks/:id/results/sync", asmHandler.SyncTaskResults)
		protected.POST("/asm/tasks/:id/screenshots/sync", asmHandler.SyncTaskScreenshots)
		protected.POST("/asm/tasks/:id/import-assets", security.RequirePermission("mcp:read"), asmHandler.ImportTaskAssets)
		protected.POST("/asm/tasks/:id/import-vulnerabilities", security.RequirePermission("mcp:read"), asmHandler.ImportTaskVulnerabilities)
		protected.GET("/asm/screenshots/:id/content", asmHandler.ScreenshotContent)

		// Attack chain visualization
		protected.GET("/attack-chain/:conversationId", attackChainHandler.GetAttackChain)
		protected.POST("/attack-chain/:conversationId/regenerate", attackChainHandler.RegenerateAttackChain)

		// Knowledge base management (routes always registered; handler accessed dynamically via App instance)
		knowledgeRoutes := protected.Group("/knowledge")
		{
			knowledgeRoutes.GET("/categories", func(c *gin.Context) {
				if app.knowledgeHandler == nil {
					c.JSON(http.StatusOK, gin.H{
						"categories": []string{},
						"enabled":    false,
						"message":    "Knowledge base feature is not enabled; enable knowledge retrieval in system settings",
					})
					return
				}
				app.knowledgeHandler.GetCategories(c)
			})
			knowledgeRoutes.GET("/items", func(c *gin.Context) {
				if app.knowledgeHandler == nil {
					c.JSON(http.StatusOK, gin.H{
						"items":   []interface{}{},
						"enabled": false,
						"message": "Knowledge base feature is not enabled; enable knowledge retrieval in system settings",
					})
					return
				}
				app.knowledgeHandler.GetItems(c)
			})
			knowledgeRoutes.GET("/items/:id", func(c *gin.Context) {
				if app.knowledgeHandler == nil {
					c.JSON(http.StatusOK, gin.H{
						"enabled": false,
						"message": "Knowledge base feature is not enabled; enable knowledge retrieval in system settings",
					})
					return
				}
				app.knowledgeHandler.GetItem(c)
			})
			knowledgeRoutes.POST("/items", func(c *gin.Context) {
				if app.knowledgeHandler == nil {
					c.JSON(http.StatusOK, gin.H{
						"enabled": false,
						"error":   "Knowledge base feature is not enabled; enable knowledge retrieval in system settings",
					})
					return
				}
				app.knowledgeHandler.CreateItem(c)
			})
			knowledgeRoutes.PUT("/items/:id", func(c *gin.Context) {
				if app.knowledgeHandler == nil {
					c.JSON(http.StatusOK, gin.H{
						"enabled": false,
						"error":   "Knowledge base feature is not enabled; enable knowledge retrieval in system settings",
					})
					return
				}
				app.knowledgeHandler.UpdateItem(c)
			})
			knowledgeRoutes.DELETE("/items/:id", func(c *gin.Context) {
				if app.knowledgeHandler == nil {
					c.JSON(http.StatusOK, gin.H{
						"enabled": false,
						"error":   "Knowledge base feature is not enabled; enable knowledge retrieval in system settings",
					})
					return
				}
				app.knowledgeHandler.DeleteItem(c)
			})
			knowledgeRoutes.GET("/index-status", func(c *gin.Context) {
				if app.knowledgeHandler == nil {
					c.JSON(http.StatusOK, gin.H{
						"enabled":          false,
						"total_items":      0,
						"indexed_items":    0,
						"progress_percent": 0,
						"is_complete":      false,
						"message":          "Knowledge base feature is not enabled; enable knowledge retrieval in system settings",
					})
					return
				}
				app.knowledgeHandler.GetIndexStatus(c)
			})
			knowledgeRoutes.POST("/index", func(c *gin.Context) {
				if app.knowledgeHandler == nil {
					c.JSON(http.StatusOK, gin.H{
						"enabled": false,
						"error":   "Knowledge base feature is not enabled; enable knowledge retrieval in system settings",
					})
					return
				}
				app.knowledgeHandler.StartIndex(c)
			})
			knowledgeRoutes.POST("/scan", func(c *gin.Context) {
				if app.knowledgeHandler == nil {
					c.JSON(http.StatusOK, gin.H{
						"enabled": false,
						"error":   "Knowledge base feature is not enabled; enable knowledge retrieval in system settings",
					})
					return
				}
				app.knowledgeHandler.ScanKnowledgeBase(c)
			})
			knowledgeRoutes.GET("/retrieval-logs", func(c *gin.Context) {
				if app.knowledgeHandler == nil {
					c.JSON(http.StatusOK, gin.H{
						"logs":    []interface{}{},
						"enabled": false,
						"message": "Knowledge base feature is not enabled; enable knowledge retrieval in system settings",
					})
					return
				}
				app.knowledgeHandler.GetRetrievalLogs(c)
			})
			knowledgeRoutes.DELETE("/retrieval-logs/:id", func(c *gin.Context) {
				if app.knowledgeHandler == nil {
					c.JSON(http.StatusOK, gin.H{
						"enabled": false,
						"error":   "Knowledge base feature is not enabled; enable knowledge retrieval in system settings",
					})
					return
				}
				app.knowledgeHandler.DeleteRetrievalLog(c)
			})
			knowledgeRoutes.POST("/search", func(c *gin.Context) {
				if app.knowledgeHandler == nil {
					c.JSON(http.StatusOK, gin.H{
						"results": []interface{}{},
						"enabled": false,
						"message": "Knowledge base feature is not enabled; enable knowledge retrieval in system settings",
					})
					return
				}
				app.knowledgeHandler.Search(c)
			})
			knowledgeRoutes.GET("/stats", func(c *gin.Context) {
				if app.knowledgeHandler == nil {
					c.JSON(http.StatusOK, gin.H{
						"enabled":          false,
						"total_categories": 0,
						"total_items":      0,
						"message":          "Knowledge base feature is not enabled; enable knowledge retrieval in system settings",
					})
					return
				}
				app.knowledgeHandler.GetStats(c)
			})
		}

		// Vulnerability management
		protected.GET("/vulnerabilities", vulnerabilityHandler.ListVulnerabilities)
		protected.GET("/vulnerabilities/export", vulnerabilityHandler.ExportVulnerabilities)
		protected.DELETE("/vulnerabilities/batch", vulnerabilityHandler.BatchDeleteVulnerabilities)
		protected.GET("/vulnerabilities/filter-options", vulnerabilityHandler.GetVulnerabilityFilterOptions)
		protected.GET("/vulnerabilities/stats", vulnerabilityHandler.GetVulnerabilityStats)
		protected.POST("/vulnerabilities/cases", vulnerabilityHandler.MergeVulnerabilities)
		protected.POST("/vulnerabilities/cases/:caseID/split", vulnerabilityHandler.DissolveVulnerabilityCase)
		protected.GET("/vulnerabilities/:id/export", vulnerabilityHandler.ExportVulnerabilityMarkdown)
		protected.GET("/vulnerability-alerts/subscription", vulnerabilityHandler.GetMyAlertSubscription)
		protected.PUT("/vulnerability-alerts/subscription", vulnerabilityHandler.UpdateMyAlertSubscription)
		protected.GET("/vulnerabilities/:id", vulnerabilityHandler.GetVulnerability)
		protected.GET("/vulnerabilities/:id/context", vulnerabilityHandler.VulnerabilityContext)
		protected.GET("/vulnerabilities/:id/download", vulnerabilityHandler.DownloadVulnerability)
		protected.POST("/vulnerabilities", vulnerabilityHandler.CreateVulnerability)
		protected.POST("/vulnerabilities/:id/retest", vulnerabilityHandler.CreateRetest)
		protected.PUT("/vulnerabilities/:id", vulnerabilityHandler.UpdateVulnerability)
		protected.PUT("/vulnerabilities/:id/archive", vulnerabilityHandler.SetVulnerabilityArchived)
		protected.DELETE("/vulnerabilities/:id", vulnerabilityHandler.DeleteVulnerability)

		// Project management and fact blackboard
		protected.GET("/projects/dashboard-summary", projectHandler.GetDashboardSummary)
		protected.GET("/projects", projectHandler.ListProjects)
		protected.POST("/projects", projectHandler.CreateProject)
		protected.GET("/projects/:id/stats", projectHandler.GetProjectStats)
		protected.GET("/projects/:id/conversations", projectHandler.ListProjectConversations)
		protected.GET("/projects/:id", projectHandler.GetProject)
		protected.PUT("/projects/:id", projectHandler.UpdateProject)
		protected.GET("/projects/:id/lessons", projectHandler.ListLessons)
		protected.POST("/projects/:id/lessons/extract", projectHandler.ExtractLessons)
		protected.DELETE("/projects/:id", projectHandler.DeleteProject)
		protected.GET("/projects/:id/fact-graph", projectHandler.GetFactGraph)
		protected.GET("/projects/:id/fact-edges", projectHandler.ListFactEdges)
		protected.POST("/projects/:id/fact-edges", projectHandler.CreateFactEdge)
		protected.DELETE("/projects/:id/fact-edges/:edgeId", projectHandler.DeleteFactEdge)
		protected.POST("/projects/:id/promote-attack-chain/:conversationId", projectHandler.PromoteAttackChain)
		protected.GET("/projects/:id/facts", projectHandler.ListFacts)
		protected.POST("/projects/:id/facts", projectHandler.CreateFact)
		protected.PUT("/projects/:id/facts/:factId", projectHandler.UpdateFact)
		protected.DELETE("/projects/:id/facts/:factId", projectHandler.DeleteFact)
		protected.POST("/projects/:id/facts/deprecate", projectHandler.DeprecateFact)
		protected.POST("/projects/:id/facts/restore", projectHandler.RestoreFact)
		protected.GET("/projects/:id/credentials", projectHandler.ListCredentials)
		protected.POST("/projects/:id/credentials", projectHandler.CreateCredential)
		protected.PUT("/projects/:id/credentials/:credId", projectHandler.UpdateCredential)
		protected.POST("/projects/:id/credentials/:credId/revoke", projectHandler.RevokeCredential)
		protected.DELETE("/projects/:id/credentials/:credId", projectHandler.DeleteCredential)

		// WebShell management (proxy execution + connection configuration stored in SQLite)
		protected.GET("/webshell/connections", webshellHandler.ListConnections)
		protected.POST("/webshell/connections", webshellHandler.CreateConnection)
		protected.GET("/webshell/connections/:id/ai-history", webshellHandler.GetAIHistory)
		protected.GET("/webshell/connections/:id/ai-conversations", webshellHandler.ListAIConversations)
		protected.GET("/webshell/connections/:id/state", webshellHandler.GetConnectionState)
		protected.PUT("/webshell/connections/:id", webshellHandler.UpdateConnection)
		protected.PUT("/webshell/connections/:id/state", webshellHandler.SaveConnectionState)
		protected.DELETE("/webshell/connections/:id", webshellHandler.DeleteConnection)
		protected.POST("/webshell/exec", webshellHandler.Exec)
		protected.POST("/webshell/file", webshellHandler.FileOp)

		// C2 management (returns 503 when disabled to avoid nil handler dereference)
		c2Routes := protected.Group("/c2")
		c2Routes.Use(func(c *gin.Context) {
			if app.c2Manager == nil {
				c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
					"error":   "c2_disabled",
					"message": "C2 feature is disabled in system settings",
					"enabled": false,
				})
				return
			}
			c.Next()
		})
		c2Routes.GET("/listeners", c2Handler.ListListeners)
		c2Routes.POST("/listeners", c2Handler.CreateListener)
		c2Routes.GET("/listeners/:id", c2Handler.GetListener)
		c2Routes.PUT("/listeners/:id", c2Handler.UpdateListener)
		c2Routes.DELETE("/listeners/:id", c2Handler.DeleteListener)
		c2Routes.POST("/listeners/:id/start", c2Handler.StartListener)
		c2Routes.POST("/listeners/:id/stop", c2Handler.StopListener)
		c2Routes.GET("/sessions", c2Handler.ListSessions)
		c2Routes.DELETE("/sessions", c2Handler.DeleteSessions)
		c2Routes.GET("/sessions/:id", c2Handler.GetSession)
		c2Routes.DELETE("/sessions/:id", c2Handler.DeleteSession)
		c2Routes.PUT("/sessions/:id/sleep", c2Handler.SetSessionSleep)
		c2Routes.PUT("/sessions/:id/note", c2Handler.SetSessionNote)
		c2Routes.GET("/tasks", c2Handler.ListTasks)
		c2Routes.DELETE("/tasks", c2Handler.DeleteTasks)
		c2Routes.GET("/tasks/:id", c2Handler.GetTask)
		c2Routes.POST("/tasks", c2Handler.CreateTask)
		c2Routes.POST("/tasks/:id/cancel", c2Handler.CancelTask)
		c2Routes.GET("/tasks/:id/wait", c2Handler.WaitTask)
		c2Routes.POST("/sessions/:id/tasks", c2Handler.CreateTask)
		c2Routes.POST("/payloads/oneliner", c2Handler.PayloadOneliner)
		c2Routes.POST("/payloads/build", c2Handler.PayloadBuild)
		c2Routes.GET("/payloads/:id/download", c2Handler.PayloadDownload)
		c2Routes.GET("/events", c2Handler.ListEvents)
		c2Routes.DELETE("/events", c2Handler.DeleteEvents)
		c2Routes.GET("/events/stream", c2Handler.EventStream)
		c2Routes.POST("/files/upload", c2Handler.UploadFileForImplant)
		c2Routes.GET("/files", c2Handler.ListFiles)
		c2Routes.GET("/tasks/:id/result-file", c2Handler.DownloadResultFile)
		c2Routes.GET("/profiles", c2Handler.ListProfiles)
		c2Routes.GET("/profiles/:id", c2Handler.GetProfile)
		c2Routes.POST("/profiles", c2Handler.CreateProfile)
		c2Routes.PUT("/profiles/:id", c2Handler.UpdateProfile)
		c2Routes.DELETE("/profiles/:id", c2Handler.DeleteProfile)

		// Conversation attachment (chat_uploads) management
		protected.GET("/chat-uploads", chatUploadsHandler.List)
		protected.GET("/chat-uploads/export", chatUploadsHandler.Export)
		protected.GET("/chat-uploads/download", chatUploadsHandler.Download)
		protected.GET("/chat-uploads/path", chatUploadsHandler.ResolvePath)
		protected.GET("/chat-uploads/content", chatUploadsHandler.GetContent)
		protected.POST("/chat-uploads", chatUploadsHandler.Upload)
		protected.POST("/chat-uploads/mkdir", chatUploadsHandler.Mkdir)
		protected.DELETE("/chat-uploads", chatUploadsHandler.Delete)
		protected.PUT("/chat-uploads/rename", chatUploadsHandler.Rename)
		protected.PUT("/chat-uploads/content", chatUploadsHandler.PutContent)

		// Role management
		protected.GET("/roles", roleHandler.GetRoles)
		protected.GET("/roles/:name", roleHandler.GetRole)
		protected.POST("/roles", roleHandler.CreateRole)
		protected.PUT("/roles/:name", roleHandler.UpdateRole)
		protected.DELETE("/roles/:name", roleHandler.DeleteRole)

		// Workflow definitions (graph structure is fixed; business fields are stored in graph_json)
		protected.GET("/workflows/runs/pending", workflowHandler.ListPendingRuns)
		protected.GET("/workflows/runs/:runId/replay", workflowHandler.ReplayRun)
		protected.GET("/workflows/runs/:runId", workflowHandler.GetRun)
		protected.POST("/workflows/runs/:runId/resume", workflowHandler.ResumeRun)
		protected.POST("/workflows/validate", workflowHandler.Validate)
		protected.POST("/workflows/dry-run", workflowHandler.DryRun)
		protected.POST("/workflows/generate-draft", workflowHandler.GenerateDraft)
		protected.GET("/workflows/:id/package", workflowHandler.ExportPackage)
		protected.POST("/workflow-package-inspections", workflowHandler.CreatePackageInspection)
		protected.GET("/workflow-package-inspections/:inspectionId", workflowHandler.GetPackageInspection)
		protected.POST("/workflow-package-imports", workflowHandler.ApplyPackageImport)
		protected.GET("/workflow-package-imports/:importId", workflowHandler.GetPackageImport)
		protected.GET("/workflows", workflowHandler.List)
		protected.GET("/workflows/:id", workflowHandler.Get)
		protected.POST("/workflows", workflowHandler.Create)
		protected.PUT("/workflows/:id", workflowHandler.Update)
		protected.DELETE("/workflows/:id", workflowHandler.Delete)

		// Skills management (specific paths must be registered before /skills/:name)
		protected.GET("/skills", skillsHandler.GetSkills)
		protected.GET("/skills/stats", skillsHandler.GetSkillStats)
		protected.DELETE("/skills/stats", skillsHandler.ClearSkillStats)
		protected.GET("/skills/:name/files", skillsHandler.ListSkillPackageFiles)
		protected.GET("/skills/:name/file", skillsHandler.GetSkillPackageFile)
		protected.PUT("/skills/:name/file", skillsHandler.PutSkillPackageFile)
		protected.GET("/skills/:name/bound-roles", skillsHandler.GetSkillBoundRoles)
		protected.POST("/skills", skillsHandler.CreateSkill)
		protected.PUT("/skills/:name", skillsHandler.UpdateSkill)
		protected.DELETE("/skills/:name", skillsHandler.DeleteSkill)
		protected.DELETE("/skills/:name/stats", skillsHandler.ClearSkillStatsByName)
		protected.GET("/skills/:name", skillsHandler.GetSkill)

		// MCP endpoint
		protected.POST("/mcp", func(c *gin.Context) {
			mcpServer.HandleHTTP(c.Writer, c.Request)
		})

		// OpenAPI aggregated result endpoint (optional; gets complete results for a conversation)
		protected.GET("/conversations/:id/results", openAPIHandler.GetConversationResults)
	}

	// OpenAPI spec (authentication required to avoid exposing API structure information)
	protected.GET("/openapi/spec", openAPIHandler.GetOpenAPISpec)

	registerFrontendRoutes(router)
}

func registerFrontendRoutes(router *gin.Engine) {
	// Static files (frontend is a React + Semi Design SPA; build artifacts are in web/static/app)
	// Content-hashed Vite artifacts use long-lived immutable caching to reduce repeated downloads over cross-border and high-latency links.
	// Only explicitly mount current static directories and files so legacy classic frontend assets left on disk after an overwrite upgrade are not served.
	staticGroup := router.Group("/static", staticCacheControlMiddleware())
	staticGroup.Static("/app", "./web/static/app")
	staticGroup.Static("/i18n", "./web/static/i18n")
	staticGroup.Static("/images", "./web/static/images")
	staticGroup.Static("/licenses", "./web/static/licenses")
	staticGroup.StaticFile("/favicon.ico", "./web/static/favicon.ico")
	staticGroup.StaticFile("/logo.png", "./web/static/logo.png")
	staticGroup.StaticFile("/site.webmanifest", "./web/static/site.webmanifest")

	// API docs are merged into the SPA route (#/api-docs); keep a redirect from the legacy URL
	router.GET("/api-docs", func(c *gin.Context) {
		c.Redirect(http.StatusFound, "/#/api-docs")
	})

	// Frontend page
	router.GET("/", func(c *gin.Context) {
		c.Header("Cache-Control", "no-cache")
		c.File("./web/static/app/index.html")
	})
}

// registerWebshellTools registers WebShell-related MCP tools for the AI assistant to run commands and file operations on a specified connection
func registerWebshellTools(mcpServer *mcp.Server, db *database.DB, webshellHandler *handler.WebShellHandler, logger *zap.Logger) {
	if db == nil || webshellHandler == nil {
		logger.Warn("skipping WebShell tool registration: db or webshellHandler is nil")
		return
	}

	// webshell_exec
	execTool := mcp.Tool{
		Name:             builtin.ToolWebshellExec,
		Description:      "Execute a system command on the specified WebShell connection and return its standard output. connection_id is selected by the user in the AI assistant context.",
		ShortDescription: "Execute a command on a WebShell connection",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"connection_id": map[string]interface{}{
					"type":        "string",
					"description": "WebShell connection ID (e.g. ws_xxx)",
				},
				"command": map[string]interface{}{
					"type":        "string",
					"description": "System command to execute",
				},
			},
			"required": []string{"connection_id", "command"},
		},
	}
	execHandler := func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		cid, _ := args["connection_id"].(string)
		cmd, _ := args["command"].(string)
		if cid == "" || cmd == "" {
			return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: "connection_id and command are both required"}}, IsError: true}, nil
		}
		conn, err := db.GetWebshellConnection(cid)
		if err != nil || conn == nil {
			return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: "WebShell connection not found or query failed"}}, IsError: true}, nil
		}
		output, ok, errMsg := webshellHandler.ExecWithConnection(conn, cmd)
		if errMsg != "" {
			return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: errMsg}}, IsError: true}, nil
		}
		if !ok {
			return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: "HTTP status not 200; output:\n" + output}}, IsError: false}, nil
		}
		return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: output}}, IsError: false}, nil
	}
	mcpServer.RegisterTool(execTool, execHandler)

	// webshell_file_list
	listTool := mcp.Tool{
		Name:             builtin.ToolWebshellFileList,
		Description:      "List directory contents on the specified WebShell connection. path defaults to the current directory (.).",
		ShortDescription: "List directory on WebShell",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"connection_id": map[string]interface{}{"type": "string", "description": "WebShell connection ID"},
				"path":          map[string]interface{}{"type": "string", "description": "Directory path; defaults to ."},
			},
			"required": []string{"connection_id"},
		},
	}
	listHandler := func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		cid, _ := args["connection_id"].(string)
		path, _ := args["path"].(string)
		if cid == "" {
			return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: "connection_id is required"}}, IsError: true}, nil
		}
		conn, err := db.GetWebshellConnection(cid)
		if err != nil || conn == nil {
			return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: "WebShell connection not found"}}, IsError: true}, nil
		}
		output, ok, errMsg := webshellHandler.FileOpWithConnection(conn, "list", path, "", "")
		if errMsg != "" {
			return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: errMsg}}, IsError: true}, nil
		}
		return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: output}}, IsError: !ok}, nil
	}
	mcpServer.RegisterTool(listTool, listHandler)

	// webshell_file_read
	readTool := mcp.Tool{
		Name:             builtin.ToolWebshellFileRead,
		Description:      "Read file contents on the specified WebShell connection.",
		ShortDescription: "Read file on WebShell",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"connection_id": map[string]interface{}{"type": "string", "description": "WebShell connection ID"},
				"path":          map[string]interface{}{"type": "string", "description": "File path"},
			},
			"required": []string{"connection_id", "path"},
		},
	}
	readHandler := func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		cid, _ := args["connection_id"].(string)
		path, _ := args["path"].(string)
		if cid == "" || path == "" {
			return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: "connection_id and path are required"}}, IsError: true}, nil
		}
		conn, err := db.GetWebshellConnection(cid)
		if err != nil || conn == nil {
			return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: "WebShell connection not found"}}, IsError: true}, nil
		}
		output, ok, errMsg := webshellHandler.FileOpWithConnection(conn, "read", path, "", "")
		if errMsg != "" {
			return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: errMsg}}, IsError: true}, nil
		}
		return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: output}}, IsError: !ok}, nil
	}
	mcpServer.RegisterTool(readTool, readHandler)

	// webshell_file_write
	writeTool := mcp.Tool{
		Name:             builtin.ToolWebshellFileWrite,
		Description:      "Write file contents on the specified WebShell connection (overwrites existing files).",
		ShortDescription: "Write file on WebShell",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"connection_id": map[string]interface{}{"type": "string", "description": "WebShell connection ID"},
				"path":          map[string]interface{}{"type": "string", "description": "File path"},
				"content":       map[string]interface{}{"type": "string", "description": "Content to write"},
			},
			"required": []string{"connection_id", "path", "content"},
		},
	}
	writeHandler := func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		cid, _ := args["connection_id"].(string)
		path, _ := args["path"].(string)
		content, _ := args["content"].(string)
		if cid == "" || path == "" {
			return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: "connection_id and path are required"}}, IsError: true}, nil
		}
		conn, err := db.GetWebshellConnection(cid)
		if err != nil || conn == nil {
			return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: "WebShell connection not found"}}, IsError: true}, nil
		}
		output, ok, errMsg := webshellHandler.FileOpWithConnection(conn, "write", path, content, "")
		if errMsg != "" {
			return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: errMsg}}, IsError: true}, nil
		}
		if !ok {
			return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: "Write may have failed; output:\n" + output}}, IsError: false}, nil
		}
		return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: "Write succeeded\n" + output}}, IsError: false}, nil
	}
	mcpServer.RegisterTool(writeTool, writeHandler)

	logger.Debug("WebShell tools registered successfully")
}

// registerWebshellManagementTools registers WebShell connection management MCP tools
func registerWebshellManagementTools(mcpServer *mcp.Server, db *database.DB, webshellHandler *handler.WebShellHandler, logger *zap.Logger) {
	if db == nil {
		logger.Warn("skipping WebShell management tool registration: db is nil")
		return
	}
	projectIDFromToolArgs := func(ctx context.Context, args map[string]interface{}) string {
		projectID, _ := args["project_id"].(string)
		projectID = strings.TrimSpace(projectID)
		if projectID == "" {
			projectID = strings.TrimSpace(mcp.MCPProjectIDFromContext(ctx))
		}
		return projectID
	}
	explicitProjectIDFromToolArgs := func(args map[string]interface{}) string {
		projectID, _ := args["project_id"].(string)
		return strings.TrimSpace(projectID)
	}
	authorizeWebshellToolProject := func(principal authctx.Principal, permission, projectID string) *mcp.ToolResult {
		projectID = strings.TrimSpace(projectID)
		if projectID == "" {
			return nil
		}
		if projectID == database.ProjectFilterUnbound {
			return nil
		}
		if !db.UserCanAccessResource(principal.UserID, principal.ScopeFor(permission), "project", projectID) {
			return &mcp.ToolResult{
				Content: []mcp.Content{{Type: "text", Text: "no permission to access project: " + projectID}},
				IsError: true,
			}
		}
		return nil
	}

	// manage_webshell_list - list all webshell connections
	listTool := mcp.Tool{
		Name:             builtin.ToolManageWebshellList,
		Description:      "List saved WebShell connections, returning connection ID, URL, type, owning project, remarks, etc. Filtered by the current conversation's project boundary by default: project conversations see this project; unbound conversations see unbound connections; an explicit project_id filters by the specified project.",
		ShortDescription: "List all WebShell connections",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"project_id": map[string]interface{}{
					"type":        "string",
					"description": "Project ID; when omitted, project conversations default to the current project.",
				},
			},
		},
	}
	listHandler := func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		connections := []database.WebShellConnection{}
		var err error
		if principal, ok := authctx.PrincipalFromContext(ctx); ok {
			projectID := explicitProjectIDFromToolArgs(args)
			if projectID == "" {
				projectID = mcpEffectiveProjectFilter(ctx, db)
			}
			if result := authorizeWebshellToolProject(principal, "webshell:read", projectID); result != nil {
				return result, nil
			}
			connections, err = db.ListWebshellConnectionsForAccess(principal.UserID, principal.ScopeFor("webshell:read"), projectID)
		} else {
			return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: "missing authenticated identity"}}, IsError: true}, nil
		}
		if err != nil {
			return &mcp.ToolResult{
				Content: []mcp.Content{{Type: "text", Text: "failed to get connection list: " + err.Error()}},
				IsError: true,
			}, nil
		}
		if len(connections) == 0 {
			return &mcp.ToolResult{
				Content: []mcp.Content{{Type: "text", Text: "No WebShell connections"}},
				IsError: false,
			}, nil
		}
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("Found %d WebShell connections:\n\n", len(connections)))
		for _, conn := range connections {
			sb.WriteString(fmt.Sprintf("ID: %s\n", conn.ID))
			sb.WriteString(fmt.Sprintf("  URL: %s\n", conn.URL))
			sb.WriteString(fmt.Sprintf("  Type: %s\n", conn.Type))
			sb.WriteString(fmt.Sprintf("  Request method: %s\n", conn.Method))
			sb.WriteString(fmt.Sprintf("  Command parameter: %s\n", conn.CmdParam))
			if conn.ProjectID != "" {
				sb.WriteString(fmt.Sprintf("  Project ID: %s\n", conn.ProjectID))
			} else {
				sb.WriteString("  Project: unbound\n")
			}
			if conn.Remark != "" {
				sb.WriteString(fmt.Sprintf("  Remarks: %s\n", conn.Remark))
			}
			sb.WriteString(fmt.Sprintf("  Created at: %s\n", conn.CreatedAt.Format("2006-01-02 15:04:05")))
			sb.WriteString("\n")
		}
		return &mcp.ToolResult{
			Content: []mcp.Content{{Type: "text", Text: sb.String()}},
			IsError: false,
		}, nil
	}
	mcpServer.RegisterTool(listTool, listHandler)

	// manage_webshell_add - add a new webshell connection
	addTool := mcp.Tool{
		Name:             builtin.ToolManageWebshellAdd,
		Description:      "Add a new WebShell connection to the management system. Supports one-line webshells of types PHP, ASP, ASPX, JSP, etc.",
		ShortDescription: "Add WebShell connection",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"url": map[string]interface{}{
					"type":        "string",
					"description": "Shell URL, e.g. http://target.com/shell.php (required)",
				},
				"password": map[string]interface{}{
					"type":        "string",
					"description": "Connection password/key, e.g. the connection password for Behinder/AntSword",
				},
				"type": map[string]interface{}{
					"type":        "string",
					"description": "Shell type: php, asp, aspx, jsp; default php",
					"enum":        []string{"php", "asp", "aspx", "jsp"},
				},
				"method": map[string]interface{}{
					"type":        "string",
					"description": "Request method: GET or POST; default POST",
					"enum":        []string{"GET", "POST"},
				},
				"cmd_param": map[string]interface{}{
					"type":        "string",
					"description": "Command parameter name; defaults to cmd if omitted",
				},
				"remark": map[string]interface{}{
					"type":        "string",
					"description": "Remark; a descriptive name for easy identification",
				},
			},
			"required": []string{"url"},
		},
	}
	addHandler := func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		urlStr, _ := args["url"].(string)
		if urlStr == "" {
			return &mcp.ToolResult{
				Content: []mcp.Content{{Type: "text", Text: "Error: url parameter is required"}},
				IsError: true,
			}, nil
		}

		password, _ := args["password"].(string)
		shellType, _ := args["type"].(string)
		if shellType == "" {
			shellType = "php"
		}
		method, _ := args["method"].(string)
		if method == "" {
			method = "post"
		}
		cmdParam, _ := args["cmd_param"].(string)
		if cmdParam == "" {
			cmdParam = "cmd"
		}
		remark, _ := args["remark"].(string)
		principal, ok := authctx.PrincipalFromContext(ctx)
		if !ok {
			return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: "missing authenticated identity"}}, IsError: true}, nil
		}
		projectID := projectIDFromToolArgs(ctx, args)
		if result := authorizeWebshellToolProject(principal, "webshell:write", projectID); result != nil {
			return result, nil
		}

		// Generate connection ID
		connID := "ws_" + strings.ReplaceAll(uuid.New().String(), "-", "")[:12]
		conn := &database.WebShellConnection{
			ID:        connID,
			URL:       urlStr,
			Password:  password,
			Type:      strings.ToLower(shellType),
			Method:    strings.ToLower(method),
			CmdParam:  cmdParam,
			Remark:    remark,
			ProjectID: projectID,
			CreatedAt: time.Now(),
		}

		if err := db.CreateWebshellConnection(conn); err != nil {
			return &mcp.ToolResult{
				Content: []mcp.Content{{Type: "text", Text: "failed to add WebShell connection: " + err.Error()}},
				IsError: true,
			}, nil
		}
		_ = db.SetResourceOwner("webshell", conn.ID, principal.UserID)
		_ = db.AssignResourceToUser(principal.UserID, "webshell", conn.ID)
		projectLine := "Project: unbound"
		if conn.ProjectID != "" {
			projectLine = "Project ID: " + conn.ProjectID
		}

		return &mcp.ToolResult{
			Content: []mcp.Content{{
				Type: "text",
				Text: fmt.Sprintf("WebShell connection added successfully!\n\nConnection ID: %s\nURL: %s\nType: %s\nRequest method: %s\nCommand parameter: %s\n%s", conn.ID, conn.URL, conn.Type, conn.Method, conn.CmdParam, projectLine),
			}},
			IsError: false,
		}, nil
	}
	mcpServer.RegisterTool(addTool, addHandler)

	// manage_webshell_update - update a webshell connection
	updateTool := mcp.Tool{
		Name:             builtin.ToolManageWebshellUpdate,
		Description:      "Update an existing WebShell connection's information.",
		ShortDescription: "Update WebShell connection",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"connection_id": map[string]interface{}{
					"type":        "string",
					"description": "WebShell connection ID to update (required)",
				},
				"url": map[string]interface{}{
					"type":        "string",
					"description": "New shell URL",
				},
				"password": map[string]interface{}{
					"type":        "string",
					"description": "New connection password/key",
				},
				"type": map[string]interface{}{
					"type":        "string",
					"description": "New shell type: php, asp, aspx, jsp",
					"enum":        []string{"php", "asp", "aspx", "jsp"},
				},
				"method": map[string]interface{}{
					"type":        "string",
					"description": "New request method: GET or POST",
					"enum":        []string{"GET", "POST"},
				},
				"cmd_param": map[string]interface{}{
					"type":        "string",
					"description": "New command parameter name",
				},
				"remark": map[string]interface{}{
					"type":        "string",
					"description": "New remark",
				},
				"project_id": map[string]interface{}{
					"type":        "string",
					"description": "New owning project ID; pass an empty string to unbind.",
				},
			},
			"required": []string{"connection_id"},
		},
	}
	updateHandler := func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		connID, _ := args["connection_id"].(string)
		if connID == "" {
			return &mcp.ToolResult{
				Content: []mcp.Content{{Type: "text", Text: "Error: connection_id parameter is required"}},
				IsError: true,
			}, nil
		}

		// Get existing connection
		existing, err := db.GetWebshellConnection(connID)
		if err != nil || existing == nil {
			return &mcp.ToolResult{
				Content: []mcp.Content{{Type: "text", Text: "specified WebShell connection not found: " + connID}},
				IsError: true,
			}, nil
		}

		// Update fields (when new values are provided)
		if urlStr, ok := args["url"].(string); ok && urlStr != "" {
			existing.URL = urlStr
		}
		if password, ok := args["password"].(string); ok {
			existing.Password = password
		}
		if shellType, ok := args["type"].(string); ok && shellType != "" {
			existing.Type = strings.ToLower(shellType)
		}
		if method, ok := args["method"].(string); ok && method != "" {
			existing.Method = strings.ToLower(method)
		}
		if cmdParam, ok := args["cmd_param"].(string); ok && cmdParam != "" {
			existing.CmdParam = cmdParam
		}
		if remark, ok := args["remark"].(string); ok {
			existing.Remark = remark
		}
		if projectID, ok := args["project_id"].(string); ok {
			projectID = strings.TrimSpace(projectID)
			if projectID != "" {
				principal, ok := authctx.PrincipalFromContext(ctx)
				if !ok {
					return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: "missing authenticated identity"}}, IsError: true}, nil
				}
				if result := authorizeWebshellToolProject(principal, "webshell:write", projectID); result != nil {
					return result, nil
				}
			}
			existing.ProjectID = projectID
		}

		if err := db.UpdateWebshellConnection(existing); err != nil {
			return &mcp.ToolResult{
				Content: []mcp.Content{{Type: "text", Text: "failed to update WebShell connection: " + err.Error()}},
				IsError: true,
			}, nil
		}

		return &mcp.ToolResult{
			Content: []mcp.Content{{
				Type: "text",
				Text: fmt.Sprintf("WebShell connection updated successfully!\n\nConnection ID: %s\nURL: %s\nType: %s\nRequest method: %s\nCommand parameter: %s\nProject ID: %s\nRemarks: %s", existing.ID, existing.URL, existing.Type, existing.Method, existing.CmdParam, existing.ProjectID, existing.Remark),
			}},
			IsError: false,
		}, nil
	}
	mcpServer.RegisterTool(updateTool, updateHandler)

	// manage_webshell_delete - delete a webshell connection
	deleteTool := mcp.Tool{
		Name:             builtin.ToolManageWebshellDelete,
		Description:      "Delete the specified WebShell connection.",
		ShortDescription: "Delete WebShell connection",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"connection_id": map[string]interface{}{
					"type":        "string",
					"description": "WebShell connection ID to delete (required)",
				},
			},
			"required": []string{"connection_id"},
		},
	}
	deleteHandler := func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		connID, _ := args["connection_id"].(string)
		if connID == "" {
			return &mcp.ToolResult{
				Content: []mcp.Content{{Type: "text", Text: "Error: connection_id parameter is required"}},
				IsError: true,
			}, nil
		}

		if err := db.DeleteWebshellConnection(connID); err != nil {
			return &mcp.ToolResult{
				Content: []mcp.Content{{Type: "text", Text: "failed to delete WebShell connection: " + err.Error()}},
				IsError: true,
			}, nil
		}

		return &mcp.ToolResult{
			Content: []mcp.Content{{
				Type: "text",
				Text: fmt.Sprintf("WebShell connection %s deleted successfully", connID),
			}},
			IsError: false,
		}, nil
	}
	mcpServer.RegisterTool(deleteTool, deleteHandler)

	// manage_webshell_test - test a webshell connection
	testTool := mcp.Tool{
		Name:             builtin.ToolManageWebshellTest,
		Description:      "Test whether the specified WebShell connection is available; attempts to run a simple command (such as whoami or dir).",
		ShortDescription: "Test WebShell connection",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"connection_id": map[string]interface{}{
					"type":        "string",
					"description": "WebShell connection ID to test (required)",
				},
				"command": map[string]interface{}{
					"type":        "string",
					"description": "Test command; defaults to whoami (Linux) or dir (Windows)",
				},
			},
			"required": []string{"connection_id"},
		},
	}
	testHandler := func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		connID, _ := args["connection_id"].(string)
		if connID == "" {
			return &mcp.ToolResult{
				Content: []mcp.Content{{Type: "text", Text: "Error: connection_id parameter is required"}},
				IsError: true,
			}, nil
		}

		// Get connection
		conn, err := db.GetWebshellConnection(connID)
		if err != nil || conn == nil {
			return &mcp.ToolResult{
				Content: []mcp.Content{{Type: "text", Text: "specified WebShell connection not found: " + connID}},
				IsError: true,
			}, nil
		}

		// Determine test command
		testCmd, _ := args["command"].(string)
		if testCmd == "" {
			// Choose default command based on shell type
			if conn.Type == "asp" || conn.Type == "aspx" {
				testCmd = "dir"
			} else {
				testCmd = "whoami"
			}
		}

		// Execute test command
		output, ok, errMsg := webshellHandler.ExecWithConnection(conn, testCmd)
		if errMsg != "" {
			return &mcp.ToolResult{
				Content: []mcp.Content{{Type: "text", Text: fmt.Sprintf("Connection test failed!\n\nConnection ID: %s\nURL: %s\nError: %s", connID, conn.URL, errMsg)}},
				IsError: true,
			}, nil
		}

		if !ok {
			return &mcp.ToolResult{
				Content: []mcp.Content{{Type: "text", Text: fmt.Sprintf("Connection test failed! HTTP status not 200\n\nConnection ID: %s\nURL: %s\nOutput: %s", connID, conn.URL, output)}},
				IsError: true,
			}, nil
		}

		return &mcp.ToolResult{
			Content: []mcp.Content{{
				Type: "text",
				Text: fmt.Sprintf("Connection test succeeded!\n\nConnection ID: %s\nURL: %s\nType: %s\n\nTest command: %s\nOutput:\n%s", connID, conn.URL, conn.Type, testCmd, output),
			}},
			IsError: false,
		}, nil
	}
	mcpServer.RegisterTool(testTool, testHandler)

	logger.Debug("WebShell management tools registered successfully")
}

// initializeKnowledge initializes knowledge base components (for dynamic initialization)
func initializeKnowledge(
	cfg *config.Config,
	db *database.DB,
	knowledgeDBConn *database.DB,
	mcpServer *mcp.Server,
	agentHandler *handler.AgentHandler,
	app *App, // Pass App reference to update knowledge base components
	logger *zap.Logger,
) (*handler.KnowledgeHandler, error) {
	// Determine knowledge base database path
	knowledgeDBPath := cfg.Database.KnowledgeDBPath
	var knowledgeDB *sql.DB

	if knowledgeDBPath != "" {
		// Use a separate knowledge base database
		// Ensure the directory exists
		if err := os.MkdirAll(filepath.Dir(knowledgeDBPath), 0755); err != nil {
			return nil, fmt.Errorf("failed to create knowledge base database directory: %w", err)
		}

		var err error
		knowledgeDBConn, err = database.NewKnowledgeDB(knowledgeDBPath, logger)
		if err != nil {
			return nil, fmt.Errorf("failed to initialize knowledge base database: %w", err)
		}
		knowledgeDB = knowledgeDBConn.DB
		logger.Info("using a separate knowledge base database", zap.String("path", knowledgeDBPath))
	} else {
		// Backward compatibility: use the conversation database
		knowledgeDB = db.DB
		logger.Info("using the conversation database to store knowledge base data (configuring knowledge_db_path is recommended to separate data)")
	}

	// Create knowledge base manager
	knowledgeManager := knowledge.NewManager(knowledgeDB, cfg.Knowledge.BasePath, logger)

	// Create embedder; reuse the selected or default AI channel connection unless explicit embedding overrides are configured.
	baseOpenAI, _, ok := cfg.EmbeddingBaseOpenAI()
	if !ok {
		return nil, fmt.Errorf("knowledge embedding channel %q does not exist", cfg.Knowledge.Embedding.ChannelID)
	}
	embedder, err := knowledge.NewEmbedder(context.Background(), &cfg.Knowledge, &baseOpenAI, logger)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize knowledge base embedder: %w", err)
	}

	// Create retriever (Agent MultiQuery + reranking pipeline)
	retrievalConfig := knowledge.RetrievalConfigFromYAML(cfg.Knowledge.Retrieval)
	knowledgeRetriever := knowledge.NewRetriever(knowledgeDB, embedder, retrievalConfig, logger)
	knowledgeRetriever.SetAgentRuntime(cfg.AgentRuntime)
	if err := knowledge.WireRetrieverPipeline(context.Background(), knowledgeRetriever, &cfg.OpenAI); err != nil {
		return nil, fmt.Errorf("failed to initialize knowledge base retrieval pipeline: %w", err)
	}

	// Create indexer (Agent Compose chain)
	knowledgeIndexer, err := knowledge.NewIndexer(context.Background(), knowledgeDB, embedder, logger, &cfg.Knowledge)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize knowledge base indexer: %w", err)
	}

	// Register knowledge retrieval tool with the MCP server
	knowledge.RegisterKnowledgeTool(mcpServer, knowledgeRetriever, knowledgeManager, logger)

	// Create knowledge base API handler
	knowledgeHandler := handler.NewKnowledgeHandler(knowledgeManager, knowledgeRetriever, knowledgeIndexer, db, logger)
	if app != nil && app.auditSvc != nil {
		knowledgeHandler.SetAudit(app.auditSvc)
	}
	logger.Info("knowledge base module initialized", zap.Bool("handler_created", knowledgeHandler != nil))

	// Set knowledge base manager on AgentHandler to record retrieval logs
	agentHandler.SetKnowledgeManager(knowledgeManager)

	// Update knowledge base components in App (if App is non-nil, this is dynamic initialization)
	if app != nil {
		app.knowledgeManager = knowledgeManager
		app.knowledgeRetriever = knowledgeRetriever
		app.knowledgeIndexer = knowledgeIndexer
		app.knowledgeHandler = knowledgeHandler
		// If using a separate database, update knowledgeDB
		if knowledgeDBPath != "" {
			app.knowledgeDB = knowledgeDBConn
		}
		logger.Info("knowledge base components in App updated")
	}

	// Scan the knowledge base and build an index (async)
	go func() {
		itemsToIndex, err := knowledgeManager.ScanKnowledgeBase()
		if err != nil {
			logger.Warn("failed to scan knowledge base", zap.Error(err))
			return
		}

		// Check whether an index already exists
		hasIndex, err := knowledgeIndexer.HasIndex()
		if err != nil {
			logger.Warn("failed to check index status", zap.Error(err))
			return
		}

		if hasIndex {
			// If an index exists, index only newly added or updated items
			if len(itemsToIndex) > 0 {
				logger.Info("existing knowledge base index detected; starting incremental indexing", zap.Int("count", len(itemsToIndex)))
				ctx := context.Background()
				consecutiveFailures := 0
				var firstFailureItemID string
				var firstFailureError error
				failedCount := 0

				for _, itemID := range itemsToIndex {
					if err := knowledgeIndexer.IndexItem(ctx, itemID); err != nil {
						failedCount++
						consecutiveFailures++

						if consecutiveFailures == 1 {
							firstFailureItemID = itemID
							firstFailureError = err
							logger.Warn("failed to index knowledge item", zap.String("itemId", itemID), zap.Error(err))
						}

						// Stop incremental indexing immediately after 2 consecutive failures
						if consecutiveFailures >= 2 {
							logger.Error("too many consecutive indexing failures; stopping incremental indexing immediately",
								zap.Int("consecutiveFailures", consecutiveFailures),
								zap.Int("totalItems", len(itemsToIndex)),
								zap.String("firstFailureItemId", firstFailureItemID),
								zap.Error(firstFailureError),
							)
							break
						}
						continue
					}

					// Reset consecutive failure count on success
					if consecutiveFailures > 0 {
						consecutiveFailures = 0
						firstFailureItemID = ""
						firstFailureError = nil
					}
				}
				logger.Info("incremental indexing complete", zap.Int("totalItems", len(itemsToIndex)), zap.Int("failedCount", failedCount))
			} else {
				logger.Info("existing knowledge base index detected; no new or updated items need indexing")
			}
			return
		}

		// Cold start: build an index only for knowledge items without vectors (same semantics as IndexMissing)
		logger.Info("no knowledge base index detected; starting automatic index build")
		ctx := context.Background()
		if err := knowledgeIndexer.IndexMissing(ctx); err != nil {
			logger.Warn("failed to automatically build knowledge base index", zap.Error(err))
		}
	}()

	return knowledgeHandler, nil
}

// corsMiddleware allows same-origin requests, valid Chromium extension
// origins, and exact origins explicitly configured by the operator. CORS is
// not an authentication boundary; API access still requires a valid session.
func corsMiddleware(configuredOrigins []string) gin.HandlerFunc {
	allowedOrigins := make(map[string]struct{}, len(configuredOrigins))
	for _, origin := range configuredOrigins {
		if normalized, ok := normalizeCORSOrigin(origin); ok {
			allowedOrigins[normalized] = struct{}{}
		}
	}

	return func(c *gin.Context) {
		origin := strings.TrimSpace(c.GetHeader("Origin"))
		if origin != "" {
			c.Writer.Header().Add("Vary", "Origin")
			normalized, valid := normalizeCORSOrigin(origin)
			_, explicitlyAllowed := allowedOrigins[normalized]
			parsed, _ := url.Parse(origin)
			sameHost := valid && strings.EqualFold(parsed.Host, c.Request.Host)
			browserExtension := valid && isChromiumExtensionOrigin(parsed)
			if !sameHost && !browserExtension && !explicitlyAllowed {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "cross-origin request denied"})
				return
			}
			c.Writer.Header().Set("Access-Control-Allow-Origin", origin)
			c.Writer.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, accept, origin, Cache-Control, X-Requested-With")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS, GET, PUT, DELETE")
		c.Writer.Header().Set("Access-Control-Max-Age", "600")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}

		c.Next()
	}
}

// isChromiumExtensionOrigin accepts only Chrome's canonical 32-character
// extension IDs (letters a-p). It does not allow arbitrary custom schemes or
// web origins, and the extension must separately obtain host permission.
func isChromiumExtensionOrigin(origin *url.URL) bool {
	if origin == nil || !strings.EqualFold(origin.Scheme, "chrome-extension") || origin.Port() != "" {
		return false
	}
	id := strings.ToLower(origin.Hostname())
	if len(id) != 32 {
		return false
	}
	for _, ch := range id {
		if ch < 'a' || ch > 'p' {
			return false
		}
	}
	return true
}

// normalizeCORSOrigin validates and canonicalizes a serialized origin. CORS
// origins never contain credentials, paths, query strings, or fragments.
func normalizeCORSOrigin(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "*" || strings.EqualFold(raw, "null") {
		return "", false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User != nil ||
		(parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", false
	}
	return strings.ToLower(parsed.Scheme) + "://" + strings.ToLower(parsed.Host), true
}

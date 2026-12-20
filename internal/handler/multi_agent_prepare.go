package handler

import (
	"fmt"
	"strings"

	"cyberstrike-ai/internal/agent"
	"cyberstrike-ai/internal/agentruntime"
	"cyberstrike-ai/internal/audit"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/mcp/builtin"
	"cyberstrike-ai/internal/security"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// multiAgentPrepared holds the conversation and message preparation results for a multi-agent request before invoking the Agent.
type multiAgentPrepared struct {
	ConversationID     string
	CreatedNew         bool
	History            []agent.ChatMessage
	FinalMessage       string
	Images             []agentruntime.Image
	RoleTools          []string
	AssistantMessageID string
	UserMessageID      string
}

func chatRequestAgentMode(req *ChatRequest, source string) string {
	if strings.HasPrefix(strings.TrimSpace(source), "multi_agent") {
		return config.NormalizeMultiAgentOrchestration(req.Orchestration)
	}
	return "single"
}

func (h *AgentHandler) prepareMultiAgentSession(req *ChatRequest, c *gin.Context, source string) (*multiAgentPrepared, error) {
	if len(req.Attachments) > maxAttachments {
		return nil, fmt.Errorf("At most %d attachments are allowed", maxAttachments)
	}

	conversationID := strings.TrimSpace(req.ConversationID)
	projectID := strings.TrimSpace(effectiveProjectID(h.config, req.ProjectID))
	webshellID := strings.TrimSpace(req.WebShellConnectionID)
	session, hasSession := security.CurrentSession(c)
	if !hasSession || !session.Permissions["chat:write"] {
		return nil, fmt.Errorf("Access denied to write conversation")
	}
	if req.RequireHumanApproval || (conversationID == "" && req.Hitl != nil) {
		if !session.Permissions["hitl:write"] {
			return nil, fmt.Errorf("Access denied to human-in-the-loop settings")
		}
		if req.RequireHumanApproval && conversationID != "" {
			return nil, fmt.Errorf("Please save the HITL settings first when using an existing conversation")
		}
		if h.hitlManager == nil {
			return nil, fmt.Errorf("Failed to save HITL configuration: HITL is unavailable")
		}
	}
	canAccess := func(resourceType, resourceID string) bool {
		if !hasSession || h.db == nil || strings.TrimSpace(resourceID) == "" {
			return false
		}
		return h.db.UserCanAccessResource(session.UserID, session.Scope, resourceType, resourceID)
	}
	if projectID != "" && (!session.Permissions["project:read"] || !canAccess("project", projectID)) {
		return nil, fmt.Errorf("Access denied to target project")
	}
	if webshellID != "" && (!session.Permissions["webshell:write"] || !canAccess("webshell", webshellID)) {
		return nil, fmt.Errorf("Access denied to this WebShell connection")
	}
	createdNew := false
	if conversationID == "" {
		title := safeTruncateString(req.Message, 50)
		var conv *database.Conversation
		var err error
		meta := audit.ConversationCreateMetaFromGin(c, source)
		meta.ProjectID = projectID
		meta.RoleName = req.Role
		meta.AgentMode = chatRequestAgentMode(req, source)
		if req.RequireHumanApproval {
			timeout := h.hitlEffectiveDefaultTimeoutSeconds()
			req.Hitl = &HITLRequest{Enabled: true, Mode: "approval", Reviewer: "human", TimeoutSeconds: timeout}
		}
		if req.Hitl != nil {
			req.Hitl.Mode = normalizeHitlMode(req.Hitl.Mode)
			req.Hitl.Reviewer = normalizeHitlReviewer(req.Hitl.Reviewer)
			if !req.Hitl.Enabled || req.Hitl.Mode == "off" {
				req.Hitl.Enabled = false
				req.Hitl.Mode = "off"
			}
			if req.Hitl.TimeoutSeconds < 0 {
				req.Hitl.TimeoutSeconds = 0
			}
			meta.HITL = &database.ConversationHITLConfig{
				Enabled: req.Hitl.Enabled, Mode: req.Hitl.Mode, Reviewer: req.Hitl.Reviewer,
				SensitiveTools: req.Hitl.SensitiveTools, TimeoutSeconds: req.Hitl.TimeoutSeconds,
			}
		}
		if webshellID != "" {
			meta.Source = source + "_webshell"
			meta.WebShellConnectionID = webshellID
			conv, err = h.db.CreateConversationWithWebshell(meta.WebShellConnectionID, title, meta)
		} else {
			conv, err = h.db.CreateConversation(title, meta)
		}
		if err != nil {
			return nil, fmt.Errorf("Failed to create conversation: %w", err)
		}
		conversationID = conv.ID
		createdNew = true
		if hasSession {
			_ = h.db.SetResourceOwner("conversation", conversationID, session.UserID)
			_ = h.db.AssignResourceToUser(session.UserID, "conversation", conversationID)
			if projectID != "" && session.Permissions["asset:write"] {
				_, _ = h.db.SyncProjectPrecipitatedAssets(projectID, session.UserID, session.ScopeFor("asset:write") == database.RBACScopeAll)
			}
		} else if projectID != "" {
			_, _ = h.db.SyncProjectPrecipitatedAssets(projectID, "", true)
		}
	} else {
		if exists, err := h.db.ConversationExists(conversationID); err != nil || !exists {
			return nil, fmt.Errorf("Conversation not found")
		}
		if !canAccess("conversation", conversationID) {
			return nil, fmt.Errorf("Access denied to this conversation")
		}
	}
	if h.tasks != nil && h.tasks.GetTask(conversationID) != nil {
		return nil, ErrTaskAlreadyRunning
	}
	if err := h.db.SetConversationRoleName(conversationID, req.Role); err != nil {
		h.logger.Warn("Failed to update conversation role", zap.String("conversationId", conversationID), zap.String("role", req.Role), zap.Error(err))
	}
	if err := h.db.SetConversationAgentMode(conversationID, chatRequestAgentMode(req, source)); err != nil {
		h.logger.Warn("Failed to update conversation mode", zap.String("conversationId", conversationID), zap.String("source", source), zap.String("orchestration", req.Orchestration), zap.Error(err))
	}

	agentHistoryMessages, err := h.loadHistoryFromAgentTrace(conversationID)
	if err != nil {
		historyMessages, getErr := h.db.GetMessages(conversationID)
		if getErr != nil {
			agentHistoryMessages = []agent.ChatMessage{}
		} else {
			agentHistoryMessages = dbMessagesToAgentChatMessages(historyMessages)
		}
	}

	resolvedMessage, resolveErr := h.db.ResolveConversationPlaceholders(conversationID, req.Message)
	if resolveErr != nil {
		return nil, fmt.Errorf("Failed to resolve conversation placeholders: %w", resolveErr)
	}
	req.Message = resolvedMessage
	finalMessage := req.Message
	var roleTools []string
	if webshellID != "" {
		conn, errConn := h.db.GetWebshellConnection(webshellID)
		if errConn != nil || conn == nil {
			h.logger.Warn("WebShell AI assistant: connection not found", zap.String("id", req.WebShellConnectionID), zap.Error(errConn))
			return nil, fmt.Errorf("WebShell connection not found")
		}
		webshellContext := BuildWebshellAssistantContext(conn, WebshellSkillHintMultiAgent, req.Message)
		// In WebShell mode, if a role is also specified, append the role user_prompt (tools remain limited to WebShell-specific tools)
		if req.Role != "" && req.Role != "Default" && h.config != nil && h.config.Roles != nil {
			if role, exists := h.config.Roles[req.Role]; exists && role.Enabled && role.UserPrompt != "" {
				finalMessage = role.UserPrompt + "\n\n" + webshellContext
				h.logger.Info("WebShell + role: applying role prompt (multi-agent)", zap.String("role", req.Role))
			} else {
				finalMessage = webshellContext
			}
		} else {
			finalMessage = webshellContext
		}
		roleTools = []string{
			builtin.ToolWebshellExec,
			builtin.ToolWebshellFileList,
			builtin.ToolWebshellFileRead,
			builtin.ToolWebshellFileWrite,
			builtin.ToolRecordVulnerability,
			builtin.ToolListVulnerabilities,
			builtin.ToolGetVulnerability,
			builtin.ToolUpdateVulnerabilityStatus,
			builtin.ToolGetProjectScope,
			builtin.ToolUpsertProjectFact,
			builtin.ToolGetProjectFact,
			builtin.ToolListProjectFacts,
			builtin.ToolSearchProjectFacts,
			builtin.ToolDeprecateProjectFact,
			builtin.ToolRestoreProjectFact,
			builtin.ToolProjectCredentials,
			builtin.ToolListKnowledgeRiskTypes,
			builtin.ToolSearchKnowledgeBase,
		}
	} else if req.Role != "" && req.Role != "Default" && h.config != nil && h.config.Roles != nil {
		if role, exists := h.config.Roles[req.Role]; exists && role.Enabled {
			if role.UserPrompt != "" {
				finalMessage = role.UserPrompt + "\n\n" + req.Message
			}
			roleTools = role.Tools
		}
	}

	retest, retestErr := h.db.GetVulnerabilityRetest(conversationID)
	if retestErr != nil {
		return nil, fmt.Errorf("Failed to read retest context: %w", retestErr)
	}
	if retest != nil && len(roleTools) > 0 {
		// Retesting requires these tools even when the inherited role has an
		// older tool allowlist. MCP still enforces user and finding permissions.
		roleTools = append(append([]string(nil), roleTools...),
			builtin.ToolGetVulnerability,
			builtin.ToolUpdateVulnerabilityStatus,
			builtin.ToolHTTPRequest,
			builtin.ToolReadHTTPEvidence,
			builtin.ToolBindHTTPEvidence,
		)
	}

	finalMessage, resolveErr = h.db.ResolveConversationPlaceholders(conversationID, finalMessage)
	if resolveErr != nil {
		return nil, fmt.Errorf("Failed to resolve prompt placeholders: %w", resolveErr)
	}

	var savedPaths []string
	if len(req.Attachments) > 0 {
		if err := h.authorizeChatAttachmentPaths(c, req.Attachments); err != nil {
			return nil, err
		}
		var aerr error
		savedPaths, aerr = saveAttachmentsToDateAndConversationDir(req.Attachments, conversationID, h.logger)
		if aerr != nil {
			return nil, fmt.Errorf("Failed to save uploaded file: %w", aerr)
		}
	}
	images, err := loadChatImages(savedPaths)
	if err != nil {
		return nil, err
	}
	finalMessage = appendAttachmentsToMessage(finalMessage, req.Attachments, savedPaths)

	userContent := userMessageContentForStorage(req.Message, req.Attachments, savedPaths)
	userMsgRow, uerr := h.db.AddMessage(conversationID, "user", userContent, nil)
	if uerr != nil {
		h.logger.Error("Failed to save user message", zap.Error(uerr))
		return nil, fmt.Errorf("Failed to save user message: %w", uerr)
	}
	if retest != nil {
		if err := h.db.SetVulnerabilityRetestPrompt(conversationID, ""); err != nil {
			h.logger.Warn("Failed to clear sent retest prompt", zap.Error(err))
		}
	}
	userMessageID := ""
	if userMsgRow != nil {
		userMessageID = userMsgRow.ID
	}

	assistantMsg, aerr := h.db.AddMessage(conversationID, "assistant", "Processing...", nil)
	var assistantMessageID string
	if aerr != nil {
		h.logger.Warn("Failed to create assistant message placeholder", zap.Error(aerr))
	} else if assistantMsg != nil {
		assistantMessageID = assistantMsg.ID
	}

	return &multiAgentPrepared{
		ConversationID:     conversationID,
		CreatedNew:         createdNew,
		History:            agentHistoryMessages,
		FinalMessage:       finalMessage,
		Images:             images,
		RoleTools:          roleTools,
		AssistantMessageID: assistantMessageID,
		UserMessageID:      userMessageID,
	}, nil
}

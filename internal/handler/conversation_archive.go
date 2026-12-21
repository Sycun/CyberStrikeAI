package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/multiagent"
	"cyberstrike-ai/internal/openai"
	"cyberstrike-ai/internal/project"
	"cyberstrike-ai/internal/security"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const (
	maxBatchPlainArchiveCount     = 100
	maxBatchSummarizeArchiveCount = 20
)

// ConversationLedgerSummarizer abstracts Pi-backed LLM generation for project ledger extraction.
type ConversationLedgerSummarizer interface {
	SummarizeConversationLedger(ctx context.Context, conversationID, aiChannelID, systemPrompt, userPrompt string) (*project.ConversationLedgerDraft, error)
}

// SetLedgerSummarizer attaches the Pi-backed LLM summarizer to ConversationHandler.
func (h *ConversationHandler) SetLedgerSummarizer(s ConversationLedgerSummarizer) {
	h.summarizer = s
}

// SummarizeConversationLedger runs a bounded single-shot structured JSON completion via Pi Runtime,
// honoring channel selection, configured failover channels, and transient retries.
func (h *AgentHandler) SummarizeConversationLedger(ctx context.Context, conversationID, aiChannelID, systemPrompt, userPrompt string) (*project.ConversationLedgerDraft, error) {
	if h == nil || h.config == nil {
		return nil, fmt.Errorf("服务器模型配置尚未就绪")
	}
	cfgSnapshot, _, err := h.configForAIChannel(strings.TrimSpace(aiChannelID))
	if err != nil {
		return nil, err
	}
	model := cfgSnapshot.OpenAI
	model.Reasoning.Mode = "off"

	var fallbacks []config.OpenAIConfig
	for _, rawID := range cfgSnapshot.MultiAgent.Runtime.ModelFailoverChannels {
		fbID := strings.TrimSpace(rawID)
		if fbID == "" {
			continue
		}
		if fbCfg, _, ok := cfgSnapshot.ResolveAIChannel(fbID); ok {
			fbCfg.Reasoning.Mode = "off"
			fallbacks = append(fallbacks, fbCfg)
		}
	}

	extra := map[string]any{"temperature": 0}
	provider := strings.ToLower(strings.TrimSpace(model.Provider))
	if (provider == "" || provider == "openai" || provider == "openai_compatible") && !model.OpenAIToolsRequireResponses() {
		extra["response_format"] = map[string]any{"type": "json_object"}
	}

	callCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	callCtx = openai.WithSessionID(callCtx, "conversation-archive-ledger/"+strings.TrimSpace(conversationID))

	maxTokens := 3072
	if eff := model.MaxCompletionTokensEffective(); eff > 0 && eff < maxTokens {
		maxTokens = eff
	}

	raw, err := multiagent.CompleteTextWithRuntime(callCtx, cfgSnapshot.AgentRuntime, model, multiagent.SingleShot{
		SystemPrompt:     systemPrompt,
		Message:          userPrompt,
		MaxTokens:        maxTokens,
		ExtraFields:      extra,
		FallbackChannels: fallbacks,
		RetryMax:         cfgSnapshot.MultiAgent.Runtime.ModelRetryMaxRetries,
		RetryMaxDelaySec: cfgSnapshot.MultiAgent.Runtime.ModelRetryMaxBackoffSec,
	})
	if err != nil {
		return nil, fmt.Errorf("调用模型提炼项目账本失败: %w", err)
	}
	return project.ParseLedgerDraftJSON(raw)
}

type setConversationArchivedRequest struct {
	Archived *bool `json:"archived"`
}

// SetConversationArchived PUT /api/conversations/:id/archive
func (h *ConversationHandler) SetConversationArchived(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "conversation id required"})
		return
	}
	var req setConversationArchivedRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Archived == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "archived 字段必填（true 或 false）"})
		return
	}
	if *req.Archived && h.isConversationTaskRunning(id) {
		c.JSON(http.StatusConflict, gin.H{"error": "对话正在运行任务，请先停止任务后再归档"})
		return
	}

	conv, err := h.db.SetConversationArchived(id, *req.Archived)
	if err != nil {
		h.writeArchiveError(c, err)
		return
	}
	if h.audit != nil {
		action := "restore"
		msg := "恢复归档对话"
		if *req.Archived {
			action = "archive"
			msg = "归档对话"
		}
		h.audit.RecordOK(c, "conversation", action, msg, "conversation", id, map[string]any{
			"archived":   conv.Archived,
			"project_id": conv.ProjectID,
		})
	}
	c.JSON(http.StatusOK, gin.H{
		"archived":     conv.Archived,
		"archivedAt":   conv.ArchivedAt,
		"conversation": conv,
	})
}

type previewArchiveLedgerRequest struct {
	ProjectID   string `json:"projectId"`
	AIChannelID string `json:"aiChannelId"`
}

// PreviewConversationArchiveLedger POST /api/conversations/:id/archive-ledger/preview
func (h *ConversationHandler) PreviewConversationArchiveLedger(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if h.summarizer == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "账本摘要服务尚未初始化"})
		return
	}
	var req previewArchiveLedgerRequest
	_ = c.ShouldBindJSON(&req)

	conv, err := h.db.GetConversationLite(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "对话不存在"})
		return
	}
	projectID := strings.TrimSpace(req.ProjectID)
	if projectID == "" {
		projectID = strings.TrimSpace(conv.ProjectID)
	}
	if projectID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "该对话尚未绑定项目，请先指定目标项目后再提炼项目账本"})
		return
	}

	vis, assetAccess, ok := h.authorizeConversationLedgerAccess(c, id, projectID)
	if !ok {
		return
	}

	preview, err := project.GenerateConversationLedgerPreview(
		c.Request.Context(),
		h.db,
		projectID,
		id,
		vis,
		assetAccess,
		func(ctx context.Context, sys, user string) (*project.ConversationLedgerDraft, error) {
			return h.summarizer.SummarizeConversationLedger(ctx, id, req.AIChannelID, sys, user)
		},
	)
	if err != nil {
		h.writeArchiveLedgerError(c, err)
		return
	}
	c.JSON(http.StatusOK, preview)
}

type commitArchiveLedgerRequest struct {
	ProjectID    string                       `json:"projectId"`
	AIChannelID  string                       `json:"aiChannelId"`
	Digest       string                       `json:"digest"`
	Items        []project.LedgerProposalItem `json:"items"`
	AutoGenerate bool                         `json:"autoGenerate"`
	Archive      *bool                        `json:"archive"`
}

// CommitConversationArchiveLedger POST /api/conversations/:id/archive-ledger/commit
func (h *ConversationHandler) CommitConversationArchiveLedger(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	var req commitArchiveLedgerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	conv, err := h.db.GetConversationLite(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "对话不存在"})
		return
	}

	archive := true
	if req.Archive != nil {
		archive = *req.Archive
	}
	if archive && h.isConversationTaskRunning(id) {
		c.JSON(http.StatusConflict, gin.H{"error": "对话正在运行任务，请先停止任务后再归档"})
		return
	}
	if archive {
		if busyErr := h.db.CheckConversationAssessmentBusy(id); busyErr != nil {
			h.writeArchiveError(c, busyErr)
			return
		}
	}

	projectID := strings.TrimSpace(req.ProjectID)
	if projectID == "" {
		projectID = strings.TrimSpace(conv.ProjectID)
	}
	if projectID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "该对话尚未绑定项目，请先指定目标项目后再沉淀项目账本"})
		return
	}

	vis, assetAccess, ok := h.authorizeConversationLedgerAccess(c, id, projectID)
	if !ok {
		return
	}

	items := req.Items
	digest := req.Digest
	if req.AutoGenerate {
		if h.summarizer == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "账本摘要服务尚未初始化"})
			return
		}
		preview, genErr := project.GenerateConversationLedgerPreview(
			c.Request.Context(),
			h.db,
			projectID,
			id,
			vis,
			assetAccess,
			func(ctx context.Context, sys, user string) (*project.ConversationLedgerDraft, error) {
				return h.summarizer.SummarizeConversationLedger(ctx, id, req.AIChannelID, sys, user)
			},
		)
		if genErr != nil {
			h.writeArchiveLedgerError(c, genErr)
			return
		}
		items = preview.Items
		if strings.TrimSpace(digest) == "" {
			digest = preview.Digest
		}
	}

	session, hasSession := security.CurrentSession(c)
	allowAssetWrite := !hasSession || security.SessionHasPermission(c, "asset:write")
	allowGlobalAssets := !hasSession || session.ScopeFor("asset:write") == database.RBACScopeAll

	result, err := project.CommitConversationLedger(h.db, project.ConversationLedgerCommitOptions{
		ProjectID:            projectID,
		ConversationID:       id,
		Digest:               digest,
		Items:                items,
		ArchiveConversation:  archive,
		BindProjectIfUnbound: true,
		OwnerUserID:          session.UserID,
		AllowAssetWrite:      allowAssetWrite,
		AllowGlobalAssets:    allowGlobalAssets,
	})
	if err != nil {
		h.writeArchiveLedgerError(c, err)
		return
	}

	if h.audit != nil {
		h.audit.RecordOK(c, "conversation", "summarize_archive", "总结对话至项目账本并归档", "conversation", id, map[string]any{
			"project_id":    projectID,
			"archived":      result.Archived,
			"facts_created": result.FactsCreated,
			"facts_updated": result.FactsUpdated,
			"fact_keys":     result.FactKeys,
		})
	}
	c.JSON(http.StatusOK, result)
}

type batchArchiveConversationsRequest struct {
	IDs         []string `json:"ids" binding:"required"`
	Archived    *bool    `json:"archived"`
	Summarize   bool     `json:"summarize"`
	ProjectID   string   `json:"projectId"`
	AIChannelID string   `json:"aiChannelId"`
}

type batchArchiveFailure struct {
	ID    string `json:"id"`
	Error string `json:"error"`
}

// BatchArchiveConversations POST /api/conversations/batch-archive
func (h *ConversationHandler) BatchArchiveConversations(c *gin.Context) {
	var req batchArchiveConversationsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	archived := true
	if req.Archived != nil {
		archived = *req.Archived
	}
	if req.Summarize && !archived {
		c.JSON(http.StatusBadRequest, gin.H{"error": "取消归档时不支持同时执行账本总结"})
		return
	}

	var ids []string
	seen := map[string]bool{}
	for _, raw := range req.IDs {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请至少选择一条对话"})
		return
	}
	limit := maxBatchPlainArchiveCount
	if req.Summarize {
		limit = maxBatchSummarizeArchiveCount
	}
	if len(ids) > limit {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("单次批量操作最多支持 %d 条对话", limit)})
		return
	}
	if req.Summarize && h.summarizer == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "账本摘要服务尚未初始化"})
		return
	}

	session, hasSession := security.CurrentSession(c)
	canReadChat := !hasSession || security.SessionHasPermission(c, "chat:read")
	canWriteProject := !hasSession || security.SessionHasPermission(c, "project:write")
	allowAssetWrite := !hasSession || security.SessionHasPermission(c, "asset:write")
	allowGlobalAssets := !hasSession || session.ScopeFor("asset:write") == database.RBACScopeAll

	var vis database.FactVisibility
	var assetAccess database.RBACListAccess
	if hasSession && session.UserID != "" {
		if resolved, err := h.db.FactVisibilityFor(session.UserID); err == nil {
			vis = resolved
		}
		if security.SessionHasPermission(c, "asset:read") {
			assetAccess = database.RBACListAccess{UserID: session.UserID, Scope: session.ScopeFor("asset:read")}
		}
	} else {
		vis = database.FactVisibility{
			CanReadProjects: true, ProjectScope: database.RBACScopeAll,
			CanReadConversations: true, ConversationScope: database.RBACScopeAll,
		}
		assetAccess = database.RBACListAccess{Scope: database.RBACScopeAll}
	}

	succeeded := make([]string, 0, len(ids))
	failed := make([]batchArchiveFailure, 0)
	factsCreated := 0
	factsUpdated := 0

	for _, id := range ids {
		if hasSession && !h.db.UserCanAccessResource(session.UserID, session.ScopeFor("chat:write"), "conversation", id) {
			failed = append(failed, batchArchiveFailure{ID: id, Error: "无权修改该对话"})
			continue
		}
		if archived && h.isConversationTaskRunning(id) {
			failed = append(failed, batchArchiveFailure{ID: id, Error: "对话正在运行任务"})
			continue
		}

		if !req.Summarize {
			if _, err := h.db.SetConversationArchived(id, archived); err != nil {
				failed = append(failed, batchArchiveFailure{ID: id, Error: err.Error()})
				continue
			}
			succeeded = append(succeeded, id)
			continue
		}

		if !canReadChat || (hasSession && !h.db.UserCanAccessResource(session.UserID, session.ScopeFor("chat:read"), "conversation", id)) {
			failed = append(failed, batchArchiveFailure{ID: id, Error: "无权读取该对话内容"})
			continue
		}
		conv, err := h.db.GetConversationLite(id)
		if err != nil {
			failed = append(failed, batchArchiveFailure{ID: id, Error: err.Error()})
			continue
		}
		if busyErr := h.db.CheckConversationAssessmentBusy(id); busyErr != nil {
			failed = append(failed, batchArchiveFailure{ID: id, Error: busyErr.Error()})
			continue
		}

		targetProjectID := strings.TrimSpace(conv.ProjectID)
		if targetProjectID == "" {
			targetProjectID = strings.TrimSpace(req.ProjectID)
		}
		if targetProjectID == "" {
			failed = append(failed, batchArchiveFailure{ID: id, Error: "对话未绑定项目，无法提炼至项目账本"})
			continue
		}
		if !canWriteProject || (hasSession && !h.db.UserCanAccessResource(session.UserID, session.ScopeFor("project:write"), "project", targetProjectID)) {
			failed = append(failed, batchArchiveFailure{ID: id, Error: "无目标项目写入权限"})
			continue
		}

		preview, genErr := project.GenerateConversationLedgerPreview(
			c.Request.Context(),
			h.db,
			targetProjectID,
			id,
			vis,
			assetAccess,
			func(ctx context.Context, sys, user string) (*project.ConversationLedgerDraft, error) {
				return h.summarizer.SummarizeConversationLedger(ctx, id, req.AIChannelID, sys, user)
			},
		)
		if genErr != nil {
			failed = append(failed, batchArchiveFailure{ID: id, Error: genErr.Error()})
			continue
		}
		commitRes, commitErr := project.CommitConversationLedger(h.db, project.ConversationLedgerCommitOptions{
			ProjectID:            targetProjectID,
			ConversationID:       id,
			Digest:               preview.Digest,
			Items:                preview.Items,
			ArchiveConversation:  true,
			BindProjectIfUnbound: true,
			OwnerUserID:          session.UserID,
			AllowAssetWrite:      allowAssetWrite,
			AllowGlobalAssets:    allowGlobalAssets,
		})
		if commitErr != nil {
			failed = append(failed, batchArchiveFailure{ID: id, Error: commitErr.Error()})
			continue
		}
		factsCreated += commitRes.FactsCreated
		factsUpdated += commitRes.FactsUpdated
		succeeded = append(succeeded, id)
	}

	if h.audit != nil && len(succeeded) > 0 {
		action := "batch_archive"
		if !archived {
			action = "batch_restore"
		} else if req.Summarize {
			action = "batch_summarize_archive"
		}
		h.audit.RecordOK(c, "conversation", action, "批量归档/恢复对话", "conversation", strings.Join(succeeded, ","), map[string]any{
			"count":         len(succeeded),
			"failed":        len(failed),
			"summarize":     req.Summarize,
			"facts_created": factsCreated,
			"facts_updated": factsUpdated,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"succeeded":     succeeded,
		"failed":        failed,
		"archived":      archived,
		"facts_created": factsCreated,
		"facts_updated": factsUpdated,
	})
}

func (h *ConversationHandler) authorizeConversationLedgerAccess(c *gin.Context, conversationID, projectID string) (database.FactVisibility, database.RBACListAccess, bool) {
	session, hasSession := security.CurrentSession(c)
	if !hasSession || session.UserID == "" {
		return database.FactVisibility{
			CanReadProjects:      true,
			ProjectScope:         database.RBACScopeAll,
			CanReadConversations: true,
			ConversationScope:    database.RBACScopeAll,
		}, database.RBACListAccess{Scope: database.RBACScopeAll}, true
	}
	if !security.SessionHasPermission(c, "chat:read") ||
		!h.db.UserCanAccessResource(session.UserID, session.ScopeFor("chat:read"), "conversation", conversationID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "缺少读取该对话内容的权限"})
		return database.FactVisibility{}, database.RBACListAccess{}, false
	}
	if !security.SessionHasPermission(c, "project:write") ||
		!h.db.UserCanAccessResource(session.UserID, session.ScopeFor("project:write"), "project", projectID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "缺少目标项目的写入权限（project:write）"})
		return database.FactVisibility{}, database.RBACListAccess{}, false
	}
	vis, err := h.db.FactVisibilityFor(session.UserID)
	if err != nil {
		vis = database.FactVisibility{
			UserID:               session.UserID,
			CanReadProjects:      true,
			ProjectScope:         session.ScopeFor("project:write"),
			CanReadConversations: true,
			ConversationScope:    session.ScopeFor("chat:read"),
		}
	}
	var assetAccess database.RBACListAccess
	if security.SessionHasPermission(c, "asset:read") {
		assetAccess = database.RBACListAccess{
			UserID: session.UserID,
			Scope:  session.ScopeFor("asset:read"),
		}
	}
	return vis, assetAccess, true
}

func (h *ConversationHandler) isConversationTaskRunning(conversationID string) bool {
	if h.taskState == nil {
		return false
	}
	running, _ := h.taskState.ConversationTaskRuntimeState(conversationID)
	return running
}

func (h *ConversationHandler) writeArchiveError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, database.ErrConversationNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, database.ErrConversationArchiveBusy):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case errors.Is(err, database.ErrWebShellConversationArchiveUnsupported):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	default:
		h.logger.Error("对话归档状态更新失败", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}

func (h *ConversationHandler) writeArchiveLedgerError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, database.ErrProjectNotFound), errors.Is(err, database.ErrConversationNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, project.ErrProjectArchivedForLedger), errors.Is(err, project.ErrConversationProjectClash),
		errors.Is(err, database.ErrWebShellConversationArchiveUnsupported):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, database.ErrConversationArchiveBusy):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	default:
		h.logger.Warn("对话总结至项目账本失败", zap.Error(err))
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
	}
}

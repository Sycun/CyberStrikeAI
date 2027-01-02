package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"cyberstrike-ai/internal/agent"
	"cyberstrike-ai/internal/asm"
	"cyberstrike-ai/internal/authctx"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/deepassessment"
	"cyberstrike-ai/internal/evidence"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/mcp/builtin"
	"cyberstrike-ai/internal/security"
	workflowrunner "cyberstrike-ai/internal/workflow"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// UnifiedTaskView is the cohesive cross-engine task representation shared by
// conversation task cards, the Unified Task Center API, and MCP status tools.
type UnifiedTaskView struct {
	LinkID             string         `json:"link_id,omitempty"`
	TaskKind           string         `json:"task_kind"` // deep_assessment | batch_queue | workflow | asm_scan
	TaskID             string         `json:"task_id"`
	Title              string         `json:"title"`
	Status             string         `json:"status"`
	Phase              string         `json:"phase,omitempty"`
	ProjectID          string         `json:"project_id,omitempty"`
	AgentProfile       string         `json:"agent_profile,omitempty"`
	ProgressDone       int            `json:"progress_done"`
	ProgressTotal      int            `json:"progress_total"`
	HighVulnCount      int            `json:"high_vuln_count"`
	TotalVulnCount     int            `json:"total_vuln_count"`
	PendingHITLCount   int            `json:"pending_hitl_count"`
	AutoStart          bool           `json:"auto_start"`
	SeedFirstIntent    bool           `json:"seed_first_intent"`
	PromotedFromDirect bool           `json:"promoted_from_direct,omitempty"`
	JumpRoute          string         `json:"jump_route"`
	DraftPayload       map[string]any `json:"draft_payload,omitempty"`
	UpdatedAt          time.Time      `json:"updated_at"`
}

func taskJumpRoute(kind, id string) string {
	switch kind {
	case "deep_assessment":
		return "#/deep-assessments?id=" + id
	case "batch_queue":
		return "#/tasks?id=" + id + "&tab=queues"
	case "workflow":
		return "#/workflows?tab=runs&run=" + id
	case "asm_scan":
		return "#/asm-scan?task=" + id
	default:
		return "#/tasks"
	}
}

func (h *AgentHandler) hydrateUnifiedTask(ctx context.Context, principal authctx.Principal, kind, taskID string, link *database.ConversationTaskLink) UnifiedTaskView {
	kind = database.NormalizeUnifiedTaskKind(kind)
	out := UnifiedTaskView{
		TaskKind:  kind,
		TaskID:    taskID,
		Status:    "unknown",
		JumpRoute: taskJumpRoute(kind, taskID),
		UpdatedAt: time.Now().UTC(),
	}
	if link != nil {
		out.LinkID = link.ID
		out.Title = link.Title
		out.Status = link.StatusHint
		out.AutoStart = link.AutoStart
		out.SeedFirstIntent = link.SeedFirstIntent
		out.PromotedFromDirect = link.PromotedFromDirect
		out.DraftPayload = link.DraftPayload
		out.UpdatedAt = link.UpdatedAt
	}
	switch kind {
	case "deep_assessment":
		if h.deepAssessments != nil && h.deepAssessments.Store != nil {
			if t, err := h.deepAssessments.Store.Get(taskID); err == nil && t != nil {
				out.Title = t.Name
				out.Status = t.Status
				out.ProjectID = t.ProjectID
				out.AgentProfile = t.AgentProfile
				out.UpdatedAt = t.UpdatedAt
				done := 0
				for _, s := range t.Steps {
					if s.Status == "completed" || s.Status == "skipped" {
						done++
					}
				}
				out.ProgressDone = done
				out.ProgressTotal = len(t.Steps)
				out.Phase = t.Strategy
				if h.db != nil {
					var total, high int
					_ = h.db.QueryRow(`
						SELECT COUNT(*), COALESCE(SUM(CASE WHEN LOWER(v.severity) IN ('critical','high','严重','高危') THEN 1 ELSE 0 END), 0)
						FROM vulnerabilities v
						JOIN vulnerability_assessment_sources s ON s.vulnerability_id = v.id
						WHERE s.assessment_id = ?
					`, taskID).Scan(&total, &high)
					out.TotalVulnCount = total
					out.HighVulnCount = high
				}
			}
		}
	case "batch_queue":
		if h.db != nil {
			if q, err := h.db.GetBatchQueue(taskID); err == nil && q != nil {
				if strings.TrimSpace(q.Title.String) != "" {
					out.Title = q.Title.String
				} else {
					out.Title = "批量队列 " + q.ID
				}
				out.Status = q.Status
				out.ProjectID = q.ProjectID.String
				out.AgentProfile = q.AgentProfile
				out.UpdatedAt = q.CreatedAt
				if q.CompletedAt.Valid {
					out.UpdatedAt = q.CompletedAt.Time
				} else if q.StartedAt.Valid {
					out.UpdatedAt = q.StartedAt.Time
				}
				if items, tErr := h.db.GetBatchTasks(taskID); tErr == nil {
					out.ProgressTotal = len(items)
					for _, it := range items {
						if it.Status == "completed" || it.Status == "failed" || it.Status == "cancelled" {
							out.ProgressDone++
						}
					}
				}
			}
		}
	case "workflow":
		if h.db != nil {
			if run, err := h.db.GetWorkflowRun(taskID); err == nil && run != nil {
				out.Status = run.Status
				out.ProjectID = run.ProjectID
				if wf, wfErr := h.db.GetWorkflowDefinition(run.WorkflowID); wfErr == nil && wf != nil {
					out.Title = wf.Name
				} else {
					out.Title = "工作流 " + run.WorkflowID
				}
				if nodes, nErr := h.db.ListWorkflowNodeRuns(taskID); nErr == nil {
					out.ProgressTotal = len(nodes)
					for _, n := range nodes {
						if n.Status == "completed" || n.Status == "skipped" {
							out.ProgressDone++
						}
					}
				}
				if strings.TrimSpace(run.PendingHITLNodeID) != "" {
					out.PendingHITLCount = 1
				}
			} else if wf, wfErr := h.db.GetWorkflowDefinition(taskID); wfErr == nil && wf != nil {
				out.Title = wf.Name
				out.JumpRoute = "#/workflows?id=" + wf.ID
				if out.Status == "" || out.Status == "unknown" {
					out.Status = "draft"
				}
			}
		}
	case "asm_scan":
		if h.db != nil {
			if at, err := h.db.GetASMTask(taskID); err == nil && at != nil {
				out.Title = at.Name
				out.Status = at.Status
				out.ProjectID = at.ProjectID
				out.UpdatedAt = at.UpdatedAt
			}
		}
	}
	_ = ctx
	_ = principal
	return out
}

func (h *AgentHandler) emitConversationTaskCard(conversationID string, view UnifiedTaskView) {
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" {
		return
	}
	payload := map[string]interface{}{
		"conversationId": conversationID,
		"task":           view,
	}
	h.publishProgressToTaskEventBus(conversationID, "task_card", view.Title, payload)
}

// RegisterTaskCenterMCPTools registers the unified global task dispatch, status,
// steering, and workflow tools onto the shared MCP server.
func RegisterTaskCenterMCPTools(mcpServer *mcp.Server, h *AgentHandler, asmService *asm.Service, logger *zap.Logger) {
	if mcpServer == nil || h == nil || logger == nil {
		return
	}

	// 1. task_dispatch
	mcpServer.RegisterTool(mcp.Tool{
		Name:             builtin.ToolTaskDispatch,
		ShortDescription: "全局任务调度：立项并派发自主测评/批量队列/ASM测绘/工作流任务",
		Description:      "将安全评估或巡检目标立项派发至后台持久化任务引擎（deep_assessment | batch_queue | asm_scan | workflow），并在当前对话生成可交互的立项/实时状态卡片。默认 auto_start=false 生成草稿预览卡供操作员一键确认启动。",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"task_kind":         map[string]interface{}{"type": "string", "enum": []string{"deep_assessment", "batch_queue", "asm_scan", "workflow"}, "description": "任务类型（默认 deep_assessment）"},
				"title":             map[string]interface{}{"type": "string", "description": "任务名称"},
				"objective":         map[string]interface{}{"type": "string", "description": "deep_assessment 核心评估目标或 workflow 用户输入"},
				"scope":             map[string]interface{}{"type": "string", "description": "目标范围、授权资产或补充排除约束"},
				"criteria":          map[string]interface{}{"type": "string", "description": "可选验收条件"},
				"agent_profile":     map[string]interface{}{"type": "string", "description": "可选剧本 ID（如 bug-bounty-hunter, stealth-red-team, whitebox-patch-audit）"},
				"noise_profile":     map[string]interface{}{"type": "string", "enum": []string{"", "off", "quiet", "balanced", "aggressive"}, "description": "可选扫描噪声档位"},
				"project_id":        map[string]interface{}{"type": "string", "description": "关联项目 ID（空则继承当前对话绑定项目）"},
				"tasks":             map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}, "description": "batch_queue 模式的子任务列表"},
				"workflow_id":       map[string]interface{}{"type": "string", "description": "workflow 模式的工作流定义 ID"},
				"asm_resource_id":   map[string]interface{}{"type": "string", "description": "asm_scan 模式的测绘平台资源 ID"},
				"asm_targets":       map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}, "description": "asm_scan 模式的测绘目标列表"},
				"concurrency":       map[string]interface{}{"type": "integer", "description": "并发度（1-8，默认 2）"},
				"seed_first_intent": map[string]interface{}{"type": "boolean", "description": "是否为自主任务预置首步轻量侦察意图（默认 true）"},
				"auto_start":        map[string]interface{}{"type": "boolean", "description": "是否立即启动后台执行（默认跟随平台 dispatch_auto_start，通常为 false 草稿预览）"},
			},
			"required": []string{"title"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		principal, ok := authctx.PrincipalFromContext(ctx)
		if !ok || principal.UserID == "" {
			return batchMCPTextResult("未登录认证主体", true), nil
		}
		convID := strings.TrimSpace(mcp.MCPConversationIDFromContext(ctx))
		if convID != "" && h.db != nil {
			if _, inAssessment, err := h.db.AssessmentIDForConversation(convID); err == nil && inAssessment {
				return batchMCPTextResult("后台测评 Worker 会话内禁止递归派发新任务", true), nil
			}
		}
		kind := database.NormalizeUnifiedTaskKind(mcpArgString(args, "task_kind"))
		if kind == "" {
			kind = "deep_assessment"
		}
		title := strings.TrimSpace(mcpArgString(args, "title"))
		objective := strings.TrimSpace(mcpArgString(args, "objective"))
		if title == "" {
			title = deepassessment.Clip(objective, 80)
		}
		if title == "" {
			return batchMCPTextResult("title 或 objective 不能为空", true), nil
		}
		autoStart := false
		if h.config != nil {
			autoStart = h.config.MultiAgent.DispatchAutoStart
		}
		if explicit, has := mcpArgBool(args, "auto_start"); has {
			autoStart = explicit
		}
		seedFirst := true
		if explicit, has := mcpArgBool(args, "seed_first_intent"); has {
			seedFirst = explicit
		}
		permForProject := "project:read"
		if kind == "batch_queue" {
			permForProject = "tasks:write"
		}
		projectID, resolveErr := h.resolveMCPToolProjectID(ctx, mcpArgString(args, "project_id"), permForProject, false)
		if resolveErr != nil {
			return batchMCPTextResult(resolveErr.Error(), true), nil
		}

		var taskID, statusHint string
		draftMeta := map[string]any{
			"objective":     objective,
			"scope":         strings.TrimSpace(mcpArgString(args, "scope")),
			"agent_profile": strings.TrimSpace(mcpArgString(args, "agent_profile")),
			"noise_profile": strings.TrimSpace(mcpArgString(args, "noise_profile")),
		}

		switch kind {
		case "deep_assessment":
			if h.deepAssessments == nil {
				return batchMCPTextResult("深度测评引擎未初始化", true), nil
			}
			if objective == "" {
				objective = title
			}
			conc := int(mcpArgFloat(args, "concurrency"))
			if conc <= 0 || conc > 8 {
				conc = 2
			}
			criteria := strings.TrimSpace(mcpArgString(args, "criteria"))
			mode := ""
			if criteria == "" {
				criteria = objective
			} else if criteria != objective {
				mode = deepassessment.AcceptanceModePerItem
			}
			now := time.Now().UTC()
			steps := []deepassessment.Step{}
			if seedFirst {
				targetSummary := strings.TrimSpace(mcpArgString(args, "scope"))
				if targetSummary == "" {
					targetSummary = deepassessment.Clip(objective, 120)
				}
				steps = append(steps, deepassessment.Step{
					ID:          "seed-1",
					Title:       "首轮授权目标存活与暴露面轻量核验",
					Instruction: "在授权边界内对目标（" + targetSummary + "）完成基础连通性、指纹、关键入口与认证边界盘点，沉淀初始资产与事实供规划器展开后续意图。",
					Priority:    50,
					DependsOn:   []string{},
					Status:      "pending",
				})
			}
			t := &deepassessment.Task{
				ID:             uuid.NewString(),
				OwnerID:        principal.UserID,
				ExecutorID:     principal.UserID,
				ProjectID:      projectID,
				Name:           title,
				Objective:      objective,
				Scope:          strings.TrimSpace(mcpArgString(args, "scope")),
				Criteria:       criteria,
				AcceptanceMode: mode,
				AgentProfile:   strings.TrimSpace(mcpArgString(args, "agent_profile")),
				NoiseProfile:   strings.TrimSpace(mcpArgString(args, "noise_profile")),
				Concurrency:    conc,
				AutoResume:     true,
				DecomposeGoals: true,
				Status:         "draft",
				Steps:          steps,
				Guidance:       []string{},
				CreatedAt:      now,
				UpdatedAt:      now,
			}
			if err := h.deepAssessments.Store.Create(t); err != nil {
				return batchMCPTextResult("创建深度测评失败: "+err.Error(), true), nil
			}
			_ = h.syncAssessmentAssets(assessmentActorFromPrincipal(principal), t)
			taskID = t.ID
			statusHint = "draft"
			if autoStart {
				if startErr := h.deepAssessments.Start(t.ID, principal.UserID, t.Revision); startErr == nil {
					statusHint = "running"
				}
			}

		case "batch_queue":
			tasks, errMsg := batchMCPTasksFromArgs(args)
			if errMsg != "" && objective != "" {
				tasks = []string{objective}
				errMsg = ""
			}
			if errMsg != "" {
				return batchMCPTextResult(errMsg, true), nil
			}
			conc := int(mcpArgFloat(args, "concurrency"))
			if conc <= 0 {
				conc = 1
			}
			if conc > 8 {
				conc = 8
			}
			queue, createErr := h.batchTaskManager.CreateBatchQueue(title, "默认", "single", "manual", "", projectID, nil, conc, tasks)
			if createErr != nil {
				return batchMCPTextResult("创建批量任务队列失败: "+createErr.Error(), true), nil
			}
			if h.db != nil {
				_ = h.db.SetResourceOwner("batch_task", queue.ID, principal.UserID)
				_ = h.db.AssignResourceToUser(principal.UserID, "batch_task", queue.ID)
				if prof := strings.TrimSpace(mcpArgString(args, "agent_profile")); prof != "" {
					_ = h.db.SetBatchQueueAgentProfile(queue.ID, prof)
				}
			}
			taskID = queue.ID
			statusHint = "pending"
			if autoStart {
				if ok, startErr := h.startBatchQueueExecution(queue.ID, false); ok && startErr == nil {
					statusHint = "running"
				}
			}

		case "workflow":
			wfID := strings.TrimSpace(mcpArgString(args, "workflow_id"))
			if wfID == "" {
				return batchMCPTextResult("workflow 模式必须指定 workflow_id（可先调用 workflow_list 查看）", true), nil
			}
			wf, wfErr := h.db.GetWorkflowDefinition(wfID)
			if wfErr != nil || wf == nil {
				return batchMCPTextResult("工作流定义不存在: "+wfID, true), nil
			}
			draftMeta["workflow_id"] = wfID
			if !autoStart {
				taskID = wfID
				statusHint = "draft"
			} else {
				run, runErr := h.startStandaloneWorkflowRun(ctx, principal, wf, convID, projectID, objective)
				if runErr != nil {
					return batchMCPTextResult("启动工作流失败: "+runErr.Error(), true), nil
				}
				taskID = run.ID
				statusHint = run.Status
			}

		case "asm_scan":
			if asmService == nil {
				return batchMCPTextResult("ASM 服务未启用", true), nil
			}
			resID := strings.TrimSpace(mcpArgString(args, "asm_resource_id"))
			var targets []string
			if rawTargets, ok := args["asm_targets"].([]interface{}); ok {
				for _, item := range rawTargets {
					if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
						targets = append(targets, strings.TrimSpace(s))
					}
				}
			}
			if len(targets) == 0 && strings.TrimSpace(mcpArgString(args, "scope")) != "" {
				for _, p := range strings.FieldsFunc(mcpArgString(args, "scope"), func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
					if s := strings.TrimSpace(p); s != "" {
						targets = append(targets, s)
					}
				}
			}
			draftMeta["asm_resource_id"] = resID
			draftMeta["asm_targets"] = targets
			if !autoStart || resID == "" || len(targets) == 0 {
				taskID = "draft-asm-" + uuid.NewString()[:8]
				statusHint = "draft"
			} else {
				created, cErr := asmService.CreateTask(ctx, resID, asm.TaskRequest{
					Name:           title,
					Target:         strings.Join(targets, "\n"),
					ProjectID:      projectID,
					ConversationID: convID,
					OwnerUserID:    principal.UserID,
				})
				if cErr != nil {
					return batchMCPTextResult("创建 ASM 测绘任务失败: "+cErr.Error(), true), nil
				}
				rawCreated, _ := json.Marshal(created)
				var meta struct {
					LocalTaskID string `json:"local_task_id"`
					Status      string `json:"status"`
				}
				_ = json.Unmarshal(rawCreated, &meta)
				taskID = meta.LocalTaskID
				if taskID == "" {
					taskID = "asm-" + uuid.NewString()[:8]
				}
				statusHint = meta.Status
				if statusHint == "" {
					statusHint = "running"
				}
			}
		}

		var link *database.ConversationTaskLink
		if convID != "" && h.db != nil {
			link, _ = h.db.UpsertConversationTaskLink(database.ConversationTaskLink{
				ConversationID:  convID,
				TaskKind:        kind,
				TaskID:          taskID,
				Title:           title,
				StatusHint:      statusHint,
				AutoStart:       autoStart,
				SeedFirstIntent: seedFirst,
				DraftPayload:    draftMeta,
				CreatedBy:       principal.UserID,
			})
		}
		view := h.hydrateUnifiedTask(ctx, principal, kind, taskID, link)
		if convID != "" {
			h.emitConversationTaskCard(convID, view)
		}
		return batchMCPJSONResult(map[string]any{
			"dispatched": true,
			"task":       view,
			"message":    fmt.Sprintf("已立项任务 [%s] %s (id=%s, status=%s)", kind, title, taskID, view.Status),
		})
	})

	// 2. task_status
	mcpServer.RegisterTool(mcp.Tool{
		Name:             builtin.ToolTaskStatus,
		ShortDescription: "全局任务状态：查询指定任务或当前会话/项目的全部关联任务状态",
		Description:      "只读查询单个后台任务（task_kind + task_id）或当前对话关联的全部后台任务实时阶段、进度、高危发现计数与跳转路径。",
		Annotations:      map[string]bool{"readOnlyHint": true},
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"task_kind": map[string]interface{}{"type": "string", "enum": []string{"", "deep_assessment", "batch_queue", "asm_scan", "workflow"}},
				"task_id":   map[string]interface{}{"type": "string"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		principal, ok := authctx.PrincipalFromContext(ctx)
		if !ok {
			return batchMCPTextResult("未登录认证主体", true), nil
		}
		kind := database.NormalizeUnifiedTaskKind(mcpArgString(args, "task_kind"))
		taskID := strings.TrimSpace(mcpArgString(args, "task_id"))
		if kind != "" && taskID != "" {
			view := h.hydrateUnifiedTask(ctx, principal, kind, taskID, nil)
			return batchMCPJSONResult(map[string]any{"task": view})
		}
		convID := strings.TrimSpace(mcp.MCPConversationIDFromContext(ctx))
		if convID == "" || h.db == nil {
			return batchMCPJSONResult(map[string]any{"tasks": []UnifiedTaskView{}})
		}
		links, err := h.db.ListConversationTaskLinks(convID)
		if err != nil {
			return batchMCPTextResult("查询任务关联失败: "+err.Error(), true), nil
		}
		views := make([]UnifiedTaskView, 0, len(links))
		for _, l := range links {
			views = append(views, h.hydrateUnifiedTask(ctx, principal, l.TaskKind, l.TaskID, l))
		}
		return batchMCPJSONResult(map[string]any{"tasks": views})
	})

	// 3. task_steer
	mcpServer.RegisterTool(mcp.Tool{
		Name:             builtin.ToolTaskSteer,
		ShortDescription: "全局任务遥控：启动、暂停、取消、重开或向后台任务注入补充方向",
		Description:      "统一控制后台任务生命周期与策略方向（start | pause | cancel | guidance | resolve_deadlock）。",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"task_kind": map[string]interface{}{"type": "string", "enum": []string{"deep_assessment", "batch_queue", "asm_scan", "workflow"}, "description": "任务类型（默认 deep_assessment）"},
				"task_id":   map[string]interface{}{"type": "string", "description": "目标任务 ID"},
				"action":    map[string]interface{}{"type": "string", "enum": []string{"start", "pause", "cancel", "guidance", "resolve_deadlock"}, "description": "控制动作"},
				"guidance":  map[string]interface{}{"type": "string", "description": "action=guidance 时向规划器注入的新方向或优先级要求"},
			},
			"required": []string{"task_id", "action"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		principal, ok := authctx.PrincipalFromContext(ctx)
		if !ok {
			return batchMCPTextResult("未登录认证主体", true), nil
		}
		kind := database.NormalizeUnifiedTaskKind(mcpArgString(args, "task_kind"))
		if kind == "" {
			kind = "deep_assessment"
		}
		taskID := strings.TrimSpace(mcpArgString(args, "task_id"))
		action := strings.ToLower(strings.TrimSpace(mcpArgString(args, "action")))
		guidance := strings.TrimSpace(mcpArgString(args, "guidance"))
		convID := strings.TrimSpace(mcp.MCPConversationIDFromContext(ctx))

		switch kind {
		case "deep_assessment":
			if h.deepAssessments == nil {
				return batchMCPTextResult("深度测评引擎未初始化", true), nil
			}
			t, err := h.deepAssessments.Store.Get(taskID)
			if err != nil {
				return batchMCPTextResult("任务不存在: "+err.Error(), true), nil
			}
			switch action {
			case "start":
				if t.Status == "cancelled" || t.Status == "stopped_no_yield" {
					err = h.deepAssessments.ContinueStopped(taskID, principal.UserID, t.Revision)
				} else {
					err = h.deepAssessments.Start(taskID, principal.UserID, t.Revision)
				}
			case "pause":
				err = h.deepAssessments.Stop(taskID, t.Revision, false)
			case "cancel":
				err = h.deepAssessments.Stop(taskID, t.Revision, true)
			case "resolve_deadlock":
				_ = h.syncAssessmentAssets(assessmentActorFromPrincipal(principal), t)
				_, _, err = h.deepAssessments.ResolveDeadlock(taskID, principal.UserID, t.Revision, true)
			case "guidance":
				if guidance == "" {
					return batchMCPTextResult("guidance 内容不能为空", true), nil
				}
				err = h.deepAssessments.Store.Change(taskID, "", "guidance", guidance, func(cur *deepassessment.Task) error {
					if cur.Archived || cur.Status == "completed" || cur.Status == "cancelled" {
						return fmt.Errorf("当前测评已结束，请重新开启后再追加方向")
					}
					cur.Guidance = append(cur.Guidance, guidance)
					return nil
				})
				if err == nil && h.deepAssessmentRuntime != nil {
					h.deepAssessmentRuntime.steer(taskID, guidance)
				}
			default:
				return batchMCPTextResult("不支持的动作: "+action, true), nil
			}
			if err != nil {
				return batchMCPTextResult("操作深度测评失败: "+err.Error(), true), nil
			}
		case "batch_queue":
			switch action {
			case "start":
				if ok, sErr := h.startBatchQueueExecution(taskID, false); !ok || sErr != nil {
					return batchMCPTextResult(fmt.Sprintf("启动队列失败: exists=%v err=%v", ok, sErr), true), nil
				}
			case "pause", "cancel":
				if !h.batchTaskManager.PauseQueue(taskID) {
					return batchMCPTextResult("队列不存在或非运行态", true), nil
				}
			default:
				return batchMCPTextResult("批量队列仅支持 start / pause / cancel", true), nil
			}
		case "asm_scan":
			if asmService == nil {
				return batchMCPTextResult("ASM 服务未启用", true), nil
			}
			if action == "pause" || action == "cancel" {
				var resID string
				if h.db != nil {
					if at, gErr := h.db.GetASMTask(taskID); gErr == nil && at != nil {
						resID = at.ResourceID
					}
				}
				if resID != "" {
					if _, err := asmService.StopTask(ctx, resID, taskID); err != nil {
						return batchMCPTextResult("停止 ASM 任务失败: "+err.Error(), true), nil
					}
				}
			}
		case "workflow":
			if action == "start" {
				wf, wfErr := h.db.GetWorkflowDefinition(taskID)
				if wfErr != nil || wf == nil {
					return batchMCPTextResult("工作流定义不存在: "+taskID, true), nil
				}
				projID := strings.TrimSpace(mcp.MCPProjectIDFromContext(ctx))
				run, rErr := h.startStandaloneWorkflowRun(ctx, principal, wf, convID, projID, guidance)
				if rErr != nil {
					return batchMCPTextResult("启动工作流失败: "+rErr.Error(), true), nil
				}
				taskID = run.ID
			}
		}

		view := h.hydrateUnifiedTask(ctx, principal, kind, taskID, nil)
		if h.db != nil {
			_ = h.db.UpdateTaskLinkStatus(kind, taskID, view.Status)
		}
		if convID != "" {
			h.emitConversationTaskCard(convID, view)
		}
		return batchMCPJSONResult(map[string]any{"ok": true, "action": action, "task": view})
	})

	// 4. workflow_list
	mcpServer.RegisterTool(mcp.Tool{
		Name:             builtin.ToolWorkflowList,
		ShortDescription: "列出已注册的编排工作流定义",
		Description:      "列出平台当前可用的工作流定义（ID、名称、描述），供指挥官选择并通过 task_dispatch 或 workflow_run 启动。",
		Annotations:      map[string]bool{"readOnlyHint": true},
		InputSchema:      map[string]interface{}{"type": "object", "properties": map[string]interface{}{}},
	}, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		if h.db == nil {
			return batchMCPJSONResult(map[string]any{"workflows": []any{}})
		}
		defs, err := h.db.ListWorkflowDefinitions(false)
		if err != nil {
			return batchMCPTextResult("读取工作流失败: "+err.Error(), true), nil
		}
		items := make([]map[string]any, 0, len(defs))
		for _, d := range defs {
			items = append(items, map[string]any{
				"id":          d.ID,
				"name":        d.Name,
				"description": d.Description,
				"version":     d.Version,
			})
		}
		return batchMCPJSONResult(map[string]any{"workflows": items})
	})

	// 5. workflow_run
	mcpServer.RegisterTool(mcp.Tool{
		Name:             builtin.ToolWorkflowRun,
		ShortDescription: "启动指定的编排工作流",
		Description:      "异步启动指定 ID 的工作流 DAG 并绑定至当前对话任务关联。",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"workflow_id": map[string]interface{}{"type": "string", "description": "工作流定义 ID"},
				"input":       map[string]interface{}{"type": "string", "description": "传递给工作流的输入目标或说明"},
			},
			"required": []string{"workflow_id"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		principal, ok := authctx.PrincipalFromContext(ctx)
		if !ok {
			return batchMCPTextResult("未登录认证主体", true), nil
		}
		wfID := strings.TrimSpace(mcpArgString(args, "workflow_id"))
		wf, err := h.db.GetWorkflowDefinition(wfID)
		if err != nil || wf == nil {
			return batchMCPTextResult("工作流不存在: "+wfID, true), nil
		}
		convID := strings.TrimSpace(mcp.MCPConversationIDFromContext(ctx))
		projID := strings.TrimSpace(mcp.MCPProjectIDFromContext(ctx))
		if projID == "" && convID != "" {
			projID, _ = h.db.GetConversationProjectID(convID)
		}
		run, rErr := h.startStandaloneWorkflowRun(ctx, principal, wf, convID, projID, mcpArgString(args, "input"))
		if rErr != nil {
			return batchMCPTextResult("启动工作流失败: "+rErr.Error(), true), nil
		}
		var link *database.ConversationTaskLink
		if convID != "" {
			link, _ = h.db.UpsertConversationTaskLink(database.ConversationTaskLink{
				ConversationID: convID,
				TaskKind:       "workflow",
				TaskID:         run.ID,
				Title:          wf.Name,
				StatusHint:     run.Status,
				AutoStart:      true,
				CreatedBy:      principal.UserID,
			})
		}
		view := h.hydrateUnifiedTask(ctx, principal, "workflow", run.ID, link)
		if convID != "" {
			h.emitConversationTaskCard(convID, view)
		}
		return batchMCPJSONResult(map[string]any{"run_id": run.ID, "task": view})
	})
}

func (h *AgentHandler) startStandaloneWorkflowRun(ctx context.Context, principal authctx.Principal, wf *database.WorkflowDefinition, parentConvID, projectID, userInput string) (*database.WorkflowRun, error) {
	if h.db == nil || wf == nil {
		return nil, fmt.Errorf("workflow unavailable")
	}
	if strings.TrimSpace(userInput) == "" {
		userInput = "执行工作流: " + wf.Name
	}
	runID := uuid.NewString()
	childConv, err := h.db.CreateConversation("工作流执行 · "+wf.Name, database.ConversationCreateMeta{
		ProjectID: projectID,
		AgentMode: "single",
	})
	if err != nil {
		return nil, err
	}
	_ = h.db.SetResourceOwner("conversation", childConv.ID, principal.UserID)
	_ = h.db.SetConversationParentTask(childConv.ID, "workflow", runID)

	run := &database.WorkflowRun{
		ID:             runID,
		WorkflowID:     wf.ID,
		ConversationID: childConv.ID,
		Status:         "running",
		InputJSON:      fmt.Sprintf(`{"message":%q}`, userInput),
	}
	if err := h.db.CreateWorkflowRun(run); err != nil {
		return nil, err
	}
	go func() {
		bgCtx, cancel := context.WithTimeout(authctx.WithPrincipal(context.Background(), principal), 60*time.Minute)
		defer cancel()
		role := config.RoleConfig{Name: wf.Name, Enabled: true, WorkflowID: wf.ID}
		res, runErr := workflowrunner.RunRoleBoundWorkflow(bgCtx, workflowrunner.RunArgs{
			DB:                h.db,
			Logger:            h.logger,
			Role:              role,
			AppCfg:            h.config,
			Agent:             h.agent,
			ConversationID:    childConv.ID,
			ProjectID:         projectID,
			UserMessage:       userInput,
			History:           []agent.ChatMessage{},
			AgentsMarkdownDir: h.agentsMarkdownDir,
		})
		finalStatus := "completed"
		outJSON := "{}"
		errText := ""
		if runErr != nil {
			finalStatus = "failed"
			errText = runErr.Error()
		} else if res != nil {
			finalStatus = res.Status
			if b, mErr := json.Marshal(res); mErr == nil {
				outJSON = string(b)
			}
		}
		_ = h.db.FinishWorkflowRun(runID, finalStatus, outJSON, errText)
		_ = h.db.UpdateTaskLinkStatus("workflow", runID, finalStatus)
		if parentConvID != "" {
			view := h.hydrateUnifiedTask(context.Background(), principal, "workflow", runID, nil)
			h.emitConversationTaskCard(parentConvID, view)
		}
	}()
	_ = ctx
	return run, nil
}

// ListConversationTaskLinksAPI GET /api/conversations/:id/task-links
func (h *AgentHandler) ListConversationTaskLinksAPI(c *gin.Context) {
	session, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
		return
	}
	convID := strings.TrimSpace(c.Param("id"))
	links, err := h.db.ListConversationTaskLinks(convID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "读取对话任务关联失败"})
		return
	}
	principal := authctx.NewPrincipalWithScopes(session.UserID, session.Username, session.Scope, session.Permissions, session.PermissionScopes)
	views := make([]UnifiedTaskView, 0, len(links))
	for _, l := range links {
		views = append(views, h.hydrateUnifiedTask(c.Request.Context(), principal, l.TaskKind, l.TaskID, l))
	}
	c.JSON(http.StatusOK, gin.H{"items": views})
}

// PromoteConversationToTaskAPI POST /api/conversations/:id/promote-to-task
// Promotes an active or completed direct conversation into a persistent background
// Deep Assessment task, inheriting project binding, captured HTTP evidence, facts, and goals.
func (h *AgentHandler) PromoteConversationToTaskAPI(c *gin.Context) {
	session, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
		return
	}
	if !security.SessionHasPermission(c, "assessments:write") {
		c.JSON(http.StatusForbidden, gin.H{"error": "缺少 assessments:write 权限"})
		return
	}
	var req struct {
		Title        string `json:"title"`
		Objective    string `json:"objective"`
		Scope        string `json:"scope"`
		AgentProfile string `json:"agent_profile"`
		AutoStart    bool   `json:"auto_start"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.AutoStart && !security.SessionHasPermission(c, "agent:execute") {
		c.JSON(http.StatusForbidden, gin.H{"error": "立即启动任务需要 agent:execute 权限"})
		return
	}

	convID := strings.TrimSpace(c.Param("id"))
	conv, err := h.db.GetConversation(convID)
	if err != nil || conv == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "对话不存在"})
		return
	}
	if h.deepAssessments == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "深度测评引擎未初始化"})
		return
	}

	// Collect inherited context from the direct conversation: messages, HTTP evidence, and vulnerabilities.
	var firstUserGoal, lastSummary string
	for _, m := range conv.Messages {
		if m.Role == "user" && firstUserGoal == "" && strings.TrimSpace(m.Content) != "" {
			firstUserGoal = strings.TrimSpace(m.Content)
		}
		if m.Role == "assistant" && strings.TrimSpace(m.Content) != "" && m.Content != "处理中..." {
			lastSummary = deepassessment.Clip(strings.TrimSpace(m.Content), 600)
		}
	}
	objective := strings.TrimSpace(req.Objective)
	if objective == "" {
		objective = firstUserGoal
	}
	if objective == "" {
		objective = conv.Title
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = deepassessment.Clip(conv.Title, 80)
	}
	if title == "" {
		title = deepassessment.Clip(objective, 80)
	}

	var inheritedNotes []string
	if store := evidence.Default(); store != nil {
		if evs, evErr := store.ListFiltered(c.Request.Context(), evidence.ListFilter{Kind: "http", ConversationID: convID}, 12, 0); evErr == nil && len(evs) > 0 {
			lines := make([]string, 0, len(evs))
			for _, rec := range evs {
				lines = append(lines, fmt.Sprintf("%s %s -> HTTP %d (evidence_id=%s)", rec.Method, rec.URL, rec.Status, rec.ID))
			}
			inheritedNotes = append(inheritedNotes, "[继承自直连会话 "+convID+" 的已捕获 HTTP 证据]\n"+strings.Join(lines, "\n"))
		}
	}
	if lastSummary != "" {
		inheritedNotes = append(inheritedNotes, "[直连会话阶段进展摘要]\n"+lastSummary)
	}

	agentProfile := strings.TrimSpace(req.AgentProfile)
	if agentProfile == "" && conv.AgentProfile != "" && conv.AgentProfile != "cyberstrike-dispatch" {
		agentProfile = conv.AgentProfile
	}

	now := time.Now().UTC()
	task := &deepassessment.Task{
		ID:             uuid.NewString(),
		OwnerID:        session.UserID,
		ExecutorID:     session.UserID,
		ProjectID:      conv.ProjectID,
		Name:           title,
		Objective:      objective,
		Scope:          strings.TrimSpace(req.Scope),
		Criteria:       objective,
		AgentProfile:   agentProfile,
		Concurrency:    2,
		AutoResume:     true,
		DecomposeGoals: true,
		Status:         "draft",
		Steps: []deepassessment.Step{{
			ID:          "seed-inherited-1",
			Title:       "复核直连会话既有证据并展开后续深度探索",
			Instruction: "基于直连会话已收集的 HTTP 证据、项目资产与黑板事实建立基线，避免重复基础扫描，直接针对未验证攻击面深入推进。",
			Priority:    50,
			DependsOn:   []string{},
			Status:      "pending",
		}},
		Guidance:  inheritedNotes,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := h.deepAssessments.Store.Create(task); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "升级创建后台任务失败: " + err.Error()})
		return
	}
	principal := authctx.NewPrincipalWithScopes(session.UserID, session.Username, session.Scope, session.Permissions, session.PermissionScopes)
	_ = h.syncAssessmentAssets(assessmentActorFromPrincipal(principal), task)

	statusHint := "draft"
	if req.AutoStart {
		if startErr := h.deepAssessments.Start(task.ID, session.UserID, task.Revision); startErr == nil {
			statusHint = "running"
		}
	}

	link, _ := h.db.UpsertConversationTaskLink(database.ConversationTaskLink{
		ConversationID:     convID,
		TaskKind:           "deep_assessment",
		TaskID:             task.ID,
		Title:              task.Name,
		StatusHint:         statusHint,
		AutoStart:          req.AutoStart,
		SeedFirstIntent:    true,
		PromotedFromDirect: true,
		DraftPayload: map[string]any{
			"promoted_from_conversation": convID,
			"inherited_notes_count":      len(inheritedNotes),
		},
		CreatedBy: session.UserID,
	})
	view := h.hydrateUnifiedTask(c.Request.Context(), principal, "deep_assessment", task.ID, link)
	h.emitConversationTaskCard(convID, view)
	if h.audit != nil {
		h.audit.RecordOK(c, "deep_assessment", "promote_from_chat", "直连对话升级为持久化后台任务", "deep_assessment", task.ID, map[string]interface{}{"conversation_id": convID})
	}
	c.JSON(http.StatusCreated, gin.H{"task": view})
}

// ListUnifiedTasksAPI GET /api/tasks/unified
func (h *AgentHandler) ListUnifiedTasksAPI(c *gin.Context) {
	session, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
		return
	}
	principal := authctx.NewPrincipalWithScopes(session.UserID, session.Username, session.Scope, session.Permissions, session.PermissionScopes)
	projectFilter := strings.TrimSpace(c.Query("project_id"))
	kindFilter := database.NormalizeUnifiedTaskKind(c.Query("kind"))

	items := make([]UnifiedTaskView, 0, 32)
	if (kindFilter == "" || kindFilter == "deep_assessment") && security.SessionHasPermission(c, "assessments:read") && h.deepAssessments != nil {
		if list, err := h.deepAssessments.Store.List(session.UserID, session.ScopeFor("assessments:read"), c.Query("status"), c.Query("keyword"), 30, 0, false); err == nil {
			for _, t := range list {
				if projectFilter != "" && t.ProjectID != projectFilter {
					continue
				}
				items = append(items, h.hydrateUnifiedTask(c.Request.Context(), principal, "deep_assessment", t.ID, nil))
			}
		}
	}
	if (kindFilter == "" || kindFilter == "batch_queue") && security.SessionHasPermission(c, "tasks:read") && h.db != nil {
		if queues, err := h.db.ListBatchQueuesForAccess(30, 0, c.Query("status"), c.Query("keyword"), session.UserID, session.ScopeFor("tasks:read")); err == nil {
			for _, q := range queues {
				if projectFilter != "" && q.ProjectID.String != projectFilter {
					continue
				}
				items = append(items, h.hydrateUnifiedTask(c.Request.Context(), principal, "batch_queue", q.ID, nil))
			}
		}
	}
	if (kindFilter == "" || kindFilter == "workflow") && security.SessionHasPermission(c, "workflow:read") && h.db != nil {
		kw := strings.ToLower(strings.TrimSpace(c.Query("keyword")))
		if runs, err := h.db.ListRecentWorkflowRuns(projectFilter, c.Query("status"), 30); err == nil {
			for _, r := range runs {
				view := h.hydrateUnifiedTask(c.Request.Context(), principal, "workflow", r.ID, nil)
				if kw != "" && !strings.Contains(strings.ToLower(view.Title+" "+view.TaskID), kw) {
					continue
				}
				items = append(items, view)
			}
		}
	}
	if (kindFilter == "" || kindFilter == "asm_scan") && security.SessionHasPermission(c, "mcp:read") && h.db != nil {
		if asmTasks, _, err := h.db.ListASMTasks(database.ASMTaskFilter{ProjectID: projectFilter, Status: c.Query("status"), Query: c.Query("keyword"), Page: 1, PageSize: 20}); err == nil {
			for _, at := range asmTasks {
				items = append(items, h.hydrateUnifiedTask(c.Request.Context(), principal, "asm_scan", at.ID, nil))
			}
		}
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].UpdatedAt.After(items[j].UpdatedAt)
	})
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// ListTaskConversationsAPI GET /api/tasks/:kind/:id/conversations
func (h *AgentHandler) ListTaskConversationsAPI(c *gin.Context) {
	session, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
		return
	}
	kind := database.NormalizeUnifiedTaskKind(c.Param("kind"))
	taskID := strings.TrimSpace(c.Param("id"))
	if kind == "" || taskID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的任务类型或 ID"})
		return
	}
	switch kind {
	case "deep_assessment":
		if !security.SessionHasPermission(c, "assessments:read") || !h.db.UserCanAccessResource(session.UserID, session.ScopeFor("assessments:read"), "deep_assessment", taskID) {
			c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该测评任务"})
			return
		}
	case "batch_queue":
		if !security.SessionHasPermission(c, "tasks:read") || !h.db.UserCanAccessResource(session.UserID, session.ScopeFor("tasks:read"), "batch_task", taskID) {
			c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该批量任务"})
			return
		}
	case "workflow":
		if !security.SessionHasPermission(c, "workflow:read") {
			c.JSON(http.StatusForbidden, gin.H{"error": "无权访问工作流会话"})
			return
		}
	case "asm_scan":
		if !security.SessionHasPermission(c, "mcp:read") {
			c.JSON(http.StatusForbidden, gin.H{"error": "无权访问 ASM 任务"})
			return
		}
	}
	list, err := h.db.ListConversationsByParentTask(kind, taskID, 50)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "读取任务关联会话失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": list})
}

// SteerUnifiedTaskAPI POST /api/tasks/:kind/:id/steer
func (h *AgentHandler) SteerUnifiedTaskAPI(c *gin.Context) {
	session, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
		return
	}
	kind := database.NormalizeUnifiedTaskKind(c.Param("kind"))
	taskID := strings.TrimSpace(c.Param("id"))
	if kind == "" || taskID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的任务类型或 ID"})
		return
	}
	var req struct {
		Action         string `json:"action"`
		Guidance       string `json:"guidance"`
		ConversationID string `json:"conversation_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数格式无效: " + err.Error()})
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	guidance := strings.TrimSpace(req.Guidance)
	principal := authctx.NewPrincipalWithScopes(session.UserID, session.Username, session.Scope, session.Permissions, session.PermissionScopes)

	switch kind {
	case "deep_assessment":
		if !security.SessionHasPermission(c, "assessments:write") || !h.db.UserCanAccessResource(session.UserID, session.ScopeFor("assessments:write"), "deep_assessment", taskID) {
			c.JSON(http.StatusForbidden, gin.H{"error": "无权控制该深度测评任务"})
			return
		}
		if h.deepAssessments == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "深度测评引擎未就绪"})
			return
		}
		t, err := h.deepAssessments.Store.Get(taskID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "测评任务不存在"})
			return
		}
		switch action {
		case "start":
			if t.Status == "cancelled" || t.Status == "stopped_no_yield" {
				err = h.deepAssessments.ContinueStopped(taskID, principal.UserID, t.Revision)
			} else {
				err = h.deepAssessments.Start(taskID, principal.UserID, t.Revision)
			}
		case "pause":
			err = h.deepAssessments.Stop(taskID, t.Revision, false)
		case "cancel":
			err = h.deepAssessments.Stop(taskID, t.Revision, true)
		case "resolve_deadlock":
			_ = h.syncAssessmentAssets(assessmentActorFromPrincipal(principal), t)
			_, _, err = h.deepAssessments.ResolveDeadlock(taskID, principal.UserID, t.Revision, true)
		case "guidance":
			if guidance == "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "补充方向内容不能为空"})
				return
			}
			err = h.deepAssessments.Store.Change(taskID, "", "guidance", guidance, func(cur *deepassessment.Task) error {
				if cur.Archived || cur.Status == "completed" || cur.Status == "cancelled" {
					return fmt.Errorf("当前测评已结束，请重开后再补充方向")
				}
				cur.Guidance = append(cur.Guidance, guidance)
				return nil
			})
			if err == nil && h.deepAssessmentRuntime != nil {
				h.deepAssessmentRuntime.steer(taskID, guidance)
			}
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": "不支持的控制动作: " + action})
			return
		}
		if err != nil {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
	case "batch_queue":
		if !security.SessionHasPermission(c, "tasks:write") || !h.db.UserCanAccessResource(session.UserID, session.ScopeFor("tasks:write"), "batch_task", taskID) {
			c.JSON(http.StatusForbidden, gin.H{"error": "无权控制该批量队列"})
			return
		}
		switch action {
		case "start":
			if ok, sErr := h.startBatchQueueExecution(taskID, false); !ok || sErr != nil {
				c.JSON(http.StatusConflict, gin.H{"error": fmt.Sprintf("启动批量队列失败: %v", sErr)})
				return
			}
		case "pause", "cancel":
			if !h.batchTaskManager.PauseQueue(taskID) {
				c.JSON(http.StatusConflict, gin.H{"error": "队列不存在或当前未处于运行态"})
				return
			}
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": "批量队列仅支持 start / pause / cancel"})
			return
		}
	case "workflow":
		if !security.SessionHasPermission(c, "workflow:execute") {
			c.JSON(http.StatusForbidden, gin.H{"error": "无权执行工作流"})
			return
		}
		if action == "start" {
			wf, wfErr := h.db.GetWorkflowDefinition(taskID)
			if wfErr != nil || wf == nil {
				c.JSON(http.StatusNotFound, gin.H{"error": "工作流定义不存在"})
				return
			}
			var projID string
			if req.ConversationID != "" {
				projID, _ = h.db.GetConversationProjectID(req.ConversationID)
			}
			run, rErr := h.startStandaloneWorkflowRun(c.Request.Context(), principal, wf, req.ConversationID, projID, guidance)
			if rErr != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": rErr.Error()})
				return
			}
			taskID = run.ID
		}
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "当前任务类型暂不支持此控制操作"})
		return
	}

	view := h.hydrateUnifiedTask(c.Request.Context(), principal, kind, taskID, nil)
	if h.db != nil {
		_ = h.db.UpdateTaskLinkStatus(kind, taskID, view.Status)
	}
	if strings.TrimSpace(req.ConversationID) != "" {
		h.emitConversationTaskCard(strings.TrimSpace(req.ConversationID), view)
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "action": action, "task": view})
}

package handler

import (
	"context"
	"fmt"
	"strings"
	"time"

	"cyberstrike-ai/internal/authctx"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/deepassessment"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/mcp/builtin"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// RegisterDeepAssessmentMCPTools registers main-chat / MCP tools for listing, reviewing,
// creating, and steering/reopening deep assessments with fail-closed RBAC checks.
func RegisterDeepAssessmentMCPTools(mcpServer *mcp.Server, h *AgentHandler, logger *zap.Logger) {
	if mcpServer == nil || h == nil || logger == nil {
		return
	}

	rejectWorkerRecursion := func(ctx context.Context) error {
		if h.db == nil {
			return nil
		}
		if convID := strings.TrimSpace(mcp.MCPConversationIDFromContext(ctx)); convID != "" {
			if _, inAssessment, err := h.db.AssessmentIDForConversation(convID); err == nil && inAssessment {
				return fmt.Errorf("Recursive orchestration of other deep assessments is not allowed inside a deep assessment worker session")
			}
		}
		return nil
	}

	// 1. deep_assessment_list
	mcpServer.RegisterTool(mcp.Tool{
		Name:             builtin.ToolDeepAssessmentList,
		Description:      "List, with pagination, the deep assessment tasks the current account has permission to read (including status, planning rounds, token usage, and pending-review counts). Call only when the user mentions deep assessment progress, task listings, or retrospectives.",
		ShortDescription: "List deep assessment tasks",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"status":   map[string]interface{}{"type": "string", "description": "Status filter (optional): draft, running, paused, waiting_progress, stopped_no_yield, completed, cancelled"},
				"keyword":  map[string]interface{}{"type": "string", "description": "Search by name or ID"},
				"archived": map[string]interface{}{"type": "boolean", "description": "Whether to include archived assessments (default false)"},
				"limit":    map[string]interface{}{"type": "integer", "description": "Number of items (1..50, default 20)"},
				"offset":   map[string]interface{}{"type": "integer", "description": "Pagination offset (default 0)"},
			},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		principal, ok := authctx.PrincipalFromContext(ctx)
		if !ok || principal.UserID == "" || !principal.HasPermission("assessments:read") {
			return batchMCPTextResult("Missing assessments:read authorization permission", true), nil
		}
		if h.deepAssessments == nil {
			return batchMCPTextResult("Deep assessment engine is not initialized", true), nil
		}
		limit := int(mcpArgFloat(args, "limit"))
		if limit <= 0 || limit > 50 {
			limit = 20
		}
		offset := max(0, int(mcpArgFloat(args, "offset")))
		archived, _ := args["archived"].(bool)
		list, err := h.deepAssessments.Store.List(principal.UserID, principal.ScopeFor("assessments:read"), mcpArgString(args, "status"), mcpArgString(args, "keyword"), limit+1, offset, archived)
		if err != nil {
			return batchMCPTextResult(fmt.Sprintf("Failed to read deep assessment list: %v", err), true), nil
		}
		hasMore := len(list) > limit
		if hasMore {
			list = list[:limit]
		}
		return batchMCPJSONResult(map[string]interface{}{
			"tasks":       list,
			"offset":      offset,
			"next_offset": offset + len(list),
			"has_more":    hasMore,
		})
	})

	// 2. deep_assessment_review (read-only comprehensive task review)
	mcpServer.RegisterTool(mcp.Tool{
		Name:             builtin.ToolDeepAssessmentReview,
		Description:      "Read-only review of the full progress, intent queue summary, hypothesis and exploitation capability ledgers, coverage gaps, per-criterion acceptance matrix, and linked vulnerability counts of the specified deep assessment (strictly enforces current user permissions; never starts or modifies the task).",
		ShortDescription: "Read-only review of deep assessment progress and outputs",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"assessment_id": map[string]interface{}{"type": "string", "description": "Deep assessment task ID"},
				"step_offset":   map[string]interface{}{"type": "integer", "description": "Intent pagination offset (default 0)"},
			},
			"required": []string{"assessment_id"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		principal, ok := authctx.PrincipalFromContext(ctx)
		if !ok || principal.UserID == "" || !principal.HasPermission("assessments:read") {
			return batchMCPTextResult("Missing assessments:read authorization permission", true), nil
		}
		id := mcpArgString(args, "assessment_id")
		if id == "" || h.db == nil || !h.db.UserCanAccessResource(principal.UserID, principal.ScopeFor("assessments:read"), "deep_assessment", id) {
			return batchMCPTextResult("The deep assessment does not exist or you do not have permission to read it", true), nil
		}
		t, err := h.deepAssessments.Store.Get(id)
		if err != nil {
			return batchMCPTextResult("Failed to read the deep assessment: "+err.Error(), true), nil
		}
		stepOffset := max(0, int(mcpArgFloat(args, "step_offset")))
		intents := intentPage(t, "", stepOffset)
		hyps, _ := h.deepAssessments.Store.ListHypotheses(id, "", 0, 20)
		caps, _ := h.deepAssessments.Store.ListCapabilities(id, "", 0, 20)
		cov, _ := h.deepAssessments.Store.Coverage(id)
		matrix, _ := h.deepAssessments.Store.AcceptanceMatrix(t)

		out := map[string]interface{}{
			"id":                t.ID,
			"name":              t.Name,
			"status":            t.Status,
			"revision":          t.Revision,
			"objective":         t.Objective,
			"scope":             t.Scope,
			"criteria":          t.Criteria,
			"strategy":          deepassessment.Clip(t.Strategy, 2000),
			"summary":           deepassessment.Clip(t.Summary, 2000),
			"rounds":            t.Rounds,
			"tokens_used":       t.TokensUsed,
			"concurrency":       t.Concurrency,
			"capability_policy": t.CapabilityPolicy,
			"proxy_mode":        t.ProxyMode,
			"no_yield_minutes":  t.NoYieldMinutes,
			"intents":           intents,
			"hypotheses":        hyps,
			"capabilities":      caps,
			"coverage_counts":   cov.Counts,
			"coverage_gaps":     cov.Gaps,
			"acceptance":        matrix,
			"stall_diagnostic":  t.StallDiagnostic(),
		}
		if principal.HasPermission("vulnerability:read") {
			access := database.RBACListAccess{UserID: principal.UserID, Scope: principal.ScopeFor("vulnerability:read")}
			distinct, raw, _ := h.db.CountDistinctAssessmentFindings(id, "", access)
			cases, _ := h.db.ListAssessmentCases(id, access)
			out["findings_distinct_total"] = distinct
			out["findings_raw_total"] = raw
			out["finding_cases"] = cases
		}
		return batchMCPJSONResult(out)
	})

	// 3. deep_assessment_create
	mcpServer.RegisterTool(mcp.Tool{
		Name:             builtin.ToolDeepAssessmentCreate,
		Description:      "Create a new deep assessment task (supports an objective, exclusion scope, per-line acceptance criteria, concurrency, capability ledger mode, no-yield stop-loss, and proxy mode; starts execution immediately when auto_start=true).",
		ShortDescription: "Create a deep assessment task",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name":              map[string]interface{}{"type": "string", "description": "Task name"},
				"objective":         map[string]interface{}{"type": "string", "description": "Assessment objective (required)"},
				"scope":             map[string]interface{}{"type": "string", "description": "Supplementary restrictions and exclusion scope"},
				"criteria":          map[string]interface{}{"type": "string", "description": "Acceptance criteria (one per line recommended; leave empty to reuse the objective)"},
				"project_id":        map[string]interface{}{"type": "string", "description": "Optional: linked project ID"},
				"language":          map[string]interface{}{"type": "string", "enum": []string{"zh-CN", "en-US", "ru-RU", "ar-SA"}, "description": "Optional: output language (language for prompts and exploration graph text); leave empty to keep historical default behavior"},
				"concurrency":       map[string]interface{}{"type": "integer", "description": "Worker concurrency (1..16, default 2)"},
				"capability_policy": map[string]interface{}{"type": "string", "enum": []string{"shadow", "strict"}, "description": "Capability ledger gate policy (default shadow)"},
				"no_yield_minutes":  map[string]interface{}{"type": "integer", "description": "Optional no-yield stop-loss in minutes (0 disables)"},
				"proxy_mode":        map[string]interface{}{"type": "string", "enum": []string{"inherit", "direct", "fixed", "pool"}, "description": "Task-level HTTP egress proxy mode"},
				"proxy_url":         map[string]interface{}{"type": "string", "description": "Proxy URL when proxy_mode=fixed"},
				"auto_start":        map[string]interface{}{"type": "boolean", "description": "Whether to start execution immediately after creation (default false saves as draft)"},
			},
			"required": []string{"objective"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		if err := rejectWorkerRecursion(ctx); err != nil {
			return batchMCPTextResult(err.Error(), true), nil
		}
		principal, ok := authctx.PrincipalFromContext(ctx)
		if !ok || principal.UserID == "" || !principal.HasPermission("assessments:write") {
			return batchMCPTextResult("Missing assessments:write permission", true), nil
		}
		autoStart, _ := args["auto_start"].(bool)
		if autoStart && !principal.HasPermission("agent:execute") {
			return batchMCPTextResult("auto_start requires agent:execute permission", true), nil
		}
		objective := strings.TrimSpace(mcpArgString(args, "objective"))
		if objective == "" {
			return batchMCPTextResult("objective cannot be empty", true), nil
		}
		name := strings.TrimSpace(mcpArgString(args, "name"))
		if name == "" {
			name = deepassessment.Clip(objective, 80)
		}
		projectID, resolveErr := h.resolveMCPToolProjectID(ctx, mcpArgString(args, "project_id"), "project:read", false)
		if resolveErr != nil {
			return batchMCPTextResult(resolveErr.Error(), true), nil
		}
		if projectID != "" {
			if !principal.HasPermission("project:read") || !h.db.UserCanAccessResource(principal.UserID, principal.ScopeFor("project:read"), "project", projectID) {
				return batchMCPTextResult("No permission to access the specified project", true), nil
			}
		}
		conc := int(mcpArgFloat(args, "concurrency"))
		if conc == 0 {
			conc = 2
		}
		criteria := strings.TrimSpace(mcpArgString(args, "criteria"))
		languageRaw := strings.TrimSpace(mcpArgString(args, "language"))
		language := deepassessment.NormalizeLanguage(languageRaw)
		if languageRaw != "" && language == "" {
			return batchMCPTextResult("Unsupported output language (options: zh-CN, en-US, ru-RU, ar-SA)", true), nil
		}
		mode := ""
		if criteria == "" {
			criteria = objective
		} else if criteria != objective {
			mode = deepassessment.AcceptanceModePerItem
		}
		proxyMode := strings.ToLower(strings.TrimSpace(mcpArgString(args, "proxy_mode")))
		if proxyMode == "inherit" {
			proxyMode = ""
		}
		var proxyPol *config.ProxyConfig
		if proxyMode == "fixed" {
			proxyPol = &config.ProxyConfig{Mode: "fixed", URL: strings.TrimSpace(mcpArgString(args, "proxy_url"))}
		}
		now := time.Now().UTC()
		t := &deepassessment.Task{
			ID:               uuid.NewString(),
			OwnerID:          principal.UserID,
			ExecutorID:       principal.UserID,
			ProjectID:        projectID,
			Name:             name,
			Objective:        objective,
			Scope:            strings.TrimSpace(mcpArgString(args, "scope")),
			Criteria:         criteria,
			Language:         language,
			AcceptanceMode:   mode,
			Concurrency:      conc,
			AutoResume:       true,
			DecomposeGoals:   true,
			CapabilityPolicy: strings.ToLower(strings.TrimSpace(mcpArgString(args, "capability_policy"))),
			NoYieldMinutes:   int(mcpArgFloat(args, "no_yield_minutes")),
			ProxyMode:        proxyMode,
			ProxyPolicy:      proxyPol,
			Status:           "draft",
			Steps:            []deepassessment.Step{},
			Guidance:         []string{},
			CreatedAt:        now,
			UpdatedAt:        now,
		}
		if err := h.deepAssessments.Store.Create(t); err != nil {
			return batchMCPTextResult("Failed to create deep assessment: "+err.Error(), true), nil
		}
		_ = h.syncAssessmentAssets(assessmentActorFromPrincipal(principal), t)
		if autoStart {
			latest, _ := h.deepAssessments.Store.Get(t.ID)
			if latest != nil {
				if err := h.deepAssessments.Start(t.ID, principal.UserID, latest.Revision); err != nil {
					return batchMCPJSONResult(map[string]interface{}{"task_id": t.ID, "status": "draft", "start_error": err.Error()})
				}
				t, _ = h.deepAssessments.Store.Get(t.ID)
			}
		}
		return batchMCPJSONResult(map[string]interface{}{"task_id": t.ID, "name": t.Name, "status": t.Status, "revision": t.Revision})
	})

	// 4. deep_assessment_steer (start/pause/cancel/reopen/resolve_deadlock/guidance/add_intent/set_proxy/set_concurrency)
	mcpServer.RegisterTool(mcp.Tool{
		Name:             builtin.ToolDeepAssessmentSteer,
		Description:      "Control or guide an existing deep assessment task. Supports start, pause, cancel, reopen (reopen a completed or stopped assessment in place and append an objective or acceptance criteria), resolve_deadlock (clear prerequisite dependency deadlocks in one click, retire blocked branches, and continue execution), guidance (add direction), add_intent (inject a new exploration intent directly), runtime_config (hot-update concurrency, no-yield stop-loss, or egress proxy policy).",
		ShortDescription: "Control, reopen in place, or hot-tune a deep assessment",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"assessment_id":      map[string]interface{}{"type": "string", "description": "Deep assessment task ID"},
				"action":             map[string]interface{}{"type": "string", "enum": []string{"start", "pause", "cancel", "continue_stopped", "reopen", "resolve_deadlock", "guidance", "add_intent", "runtime_config"}, "description": "Action to perform"},
				"message":            map[string]interface{}{"type": "string", "description": "Additional clue or direction note (used with guidance or reopen)"},
				"append_objective":   map[string]interface{}{"type": "string", "description": "New objective to append on reopen"},
				"append_criteria":    map[string]interface{}{"type": "string", "description": "Acceptance criteria to append on reopen"},
				"intent_title":       map[string]interface{}{"type": "string", "description": "Title of the new intent injected by add_intent or reopen"},
				"intent_instruction": map[string]interface{}{"type": "string", "description": "Instruction for the new intent injected by add_intent or reopen"},
				"priority":           map[string]interface{}{"type": "integer", "description": "Priority of the new intent (1..1000, lower is higher priority)"},
				"concurrency":        map[string]interface{}{"type": "integer", "description": "Concurrency to adjust for runtime_config (1..16)"},
				"proxy_mode":         map[string]interface{}{"type": "string", "enum": []string{"inherit", "direct", "fixed", "pool"}, "description": "Task egress proxy mode to switch to for runtime_config"},
				"proxy_url":          map[string]interface{}{"type": "string", "description": "Proxy URL when proxy_mode=fixed"},
				"no_yield_minutes":   map[string]interface{}{"type": "integer", "description": "No-yield stop-loss minutes to adjust for runtime_config (0 disables)"},
				"language":           map[string]interface{}{"type": "string", "description": "Output language to switch to for runtime_config (zh-CN, en-US, ru-RU, ar-SA; empty string clears)"},
			},
			"required": []string{"assessment_id", "action"},
		},
	}, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		if err := rejectWorkerRecursion(ctx); err != nil {
			return batchMCPTextResult(err.Error(), true), nil
		}
		principal, ok := authctx.PrincipalFromContext(ctx)
		if !ok || principal.UserID == "" || !principal.HasPermission("assessments:write") {
			return batchMCPTextResult("Missing assessments:write permission", true), nil
		}
		id := mcpArgString(args, "assessment_id")
		if id == "" || h.db == nil || !h.db.UserCanAccessResource(principal.UserID, principal.ScopeFor("assessments:write"), "deep_assessment", id) {
			return batchMCPTextResult("The deep assessment does not exist or you do not have permission to operate on it", true), nil
		}
		t, err := h.deepAssessments.Store.Get(id)
		if err != nil {
			return batchMCPTextResult("Failed to read the assessment: "+err.Error(), true), nil
		}
		action := strings.ToLower(strings.TrimSpace(mcpArgString(args, "action")))
		switch action {
		case "start":
			if !principal.HasPermission("agent:execute") {
				return batchMCPTextResult("Missing agent:execute permission", true), nil
			}
			err = h.deepAssessments.Start(id, principal.UserID, t.Revision)
		case "continue_stopped":
			if !principal.HasPermission("agent:execute") {
				return batchMCPTextResult("Missing agent:execute permission", true), nil
			}
			err = h.deepAssessments.ContinueStopped(id, principal.UserID, t.Revision)
		case "resolve_deadlock":
			if !principal.HasPermission("agent:execute") {
				return batchMCPTextResult("Missing agent:execute permission", true), nil
			}
			_ = h.syncAssessmentAssets(assessmentActorFromPrincipal(principal), t)
			_, _, err = h.deepAssessments.ResolveDeadlock(id, principal.UserID, t.Revision, true)
		case "pause":
			err = h.deepAssessments.Stop(id, t.Revision, false)
		case "cancel":
			err = h.deepAssessments.Stop(id, t.Revision, true)
		case "guidance":
			note := strings.TrimSpace(mcpArgString(args, "message"))
			if note == "" {
				return batchMCPTextResult("guidance requires a message", true), nil
			}
			err = h.deepAssessments.Store.Change(id, "", "guidance", note, func(cur *deepassessment.Task) error {
				if cur.Archived || cur.Status == "completed" || cur.Status == "cancelled" {
					return fmt.Errorf("The assessment has ended; use action=reopen to add direction and wake it")
				}
				cur.Guidance = append(cur.Guidance, note)
				return nil
			})
			if err == nil && h.deepAssessmentRuntime != nil {
				h.deepAssessmentRuntime.steer(id, note)
			}
		case "add_intent", "reopen":
			if !principal.HasPermission("agent:execute") {
				return batchMCPTextResult("Missing agent:execute permission", true), nil
			}
			var ns *deepassessment.Step
			title := strings.TrimSpace(mcpArgString(args, "intent_title"))
			inst := strings.TrimSpace(mcpArgString(args, "intent_instruction"))
			if action == "add_intent" && (title == "" || inst == "") {
				return batchMCPTextResult("add_intent requires both intent_title and intent_instruction", true), nil
			}
			if title != "" && inst != "" {
				prio := int(mcpArgFloat(args, "priority"))
				if prio <= 0 {
					prio = 50
				}
				ns = &deepassessment.Step{
					ID:          fmt.Sprintf("chat-%d", len(t.Steps)+1),
					Title:       title,
					Instruction: inst,
					Priority:    prio,
					DependsOn:   []string{},
				}
			}
			if action == "add_intent" && deepassessment.Active(t.Status) {
				err = h.deepAssessments.Store.Change(id, "", "intent_added", title, func(cur *deepassessment.Task) error {
					return deepassessment.ApplyProposal(cur, deepassessment.Proposal{
						Strategy: cur.Strategy,
						Summary:  "New exploration intent added from chat: " + title,
						Steps:    []deepassessment.Step{*ns},
						Question: cur.Question,
					})
				})
			} else {
				err = h.deepAssessments.ReopenTask(id, principal.UserID, t.Revision, deepassessment.ReopenInput{
					AppendObjective: mcpArgString(args, "append_objective"),
					AppendCriteria:  mcpArgString(args, "append_criteria"),
					Guidance:        mcpArgString(args, "message"),
					NewStep:         ns,
					AutoStart:       action == "reopen",
				})
			}
		case "runtime_config":
			var upd deepassessment.RuntimeConfigUpdate
			if _, ok := args["concurrency"]; ok {
				c := int(mcpArgFloat(args, "concurrency"))
				upd.Concurrency = &c
			}
			if _, ok := args["no_yield_minutes"]; ok {
				ny := int(mcpArgFloat(args, "no_yield_minutes"))
				upd.NoYieldMinutes = &ny
			}
			if pm := mcpArgString(args, "proxy_mode"); pm != "" {
				upd.ProxyMode = &pm
				if pm == "fixed" {
					upd.ProxyPolicy = &config.ProxyConfig{Mode: "fixed", URL: strings.TrimSpace(mcpArgString(args, "proxy_url"))}
				}
			}
			if _, ok := args["language"]; ok {
				lang := strings.TrimSpace(mcpArgString(args, "language"))
				upd.Language = &lang
			}
			err = h.deepAssessments.UpdateRuntimeConfig(id, t.Revision, upd)
		default:
			return batchMCPTextResult("Unknown action: "+action, true), nil
		}
		if err != nil {
			return batchMCPTextResult("Operation failed: "+err.Error(), true), nil
		}
		updated, _ := h.deepAssessments.Store.Get(id)
		return batchMCPJSONResult(map[string]interface{}{
			"assessment_id": id,
			"status":        updated.Status,
			"revision":      updated.Revision,
			"concurrency":   updated.Concurrency,
			"proxy_mode":    updated.ProxyMode,
			"step_count":    len(updated.Steps),
		})
	})
}

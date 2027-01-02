package handler

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"cyberstrike-ai/internal/assetenrich"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/egressgw"
	"cyberstrike-ai/internal/evidence"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/project"
	"cyberstrike-ai/internal/sandbox"
	"cyberstrike-ai/internal/security"
	"cyberstrike-ai/internal/termsession"
	"github.com/gin-gonic/gin"
)

func (h *OperationsHandler) resolveNoiseProfile(ctx context.Context) string {
	if h == nil || h.DB == nil {
		return ""
	}
	id := evidence.IdentityFrom(ctx)
	convID := strings.TrimSpace(id.ConversationID)
	if convID == "" {
		convID = strings.TrimSpace(mcp.MCPConversationIDFromContext(ctx))
	}
	projID := strings.TrimSpace(id.ProjectID)
	if projID == "" {
		projID = strings.TrimSpace(mcp.MCPProjectIDFromContext(ctx))
	}

	// 1. Prefer active deep-assessment task noise_profile when the conversation belongs to a deep assessment.
	var taskPlaybookNoise string
	if convID != "" {
		var payload string
		err := h.DB.QueryRowContext(ctx, `
			SELECT d.payload
			FROM deep_assessment_sessions s
			JOIN deep_assessments d ON d.id = s.task_id
			WHERE s.conversation_id = ?
			LIMIT 1`, convID).Scan(&payload)
		if err == nil && strings.TrimSpace(payload) != "" {
			var parsed struct {
				NoiseProfile  string                         `json:"noise_profile"`
				ProjectID     string                         `json:"project_id"`
				PinnedProfile *config.PinnedPlaybookSnapshot `json:"pinned_profile"`
			}
			if json.Unmarshal([]byte(payload), &parsed) == nil {
				if p := strings.ToLower(strings.TrimSpace(parsed.NoiseProfile)); p != "" {
					if p == "off" {
						return ""
					}
					if project.ValidNoiseProfile(p) {
						return p
					}
				}
				if parsed.PinnedProfile != nil && parsed.PinnedProfile.Policy != nil {
					taskPlaybookNoise = strings.ToLower(strings.TrimSpace(parsed.PinnedProfile.Policy.DefaultNoiseProfile))
				}
				if projID == "" {
					projID = strings.TrimSpace(parsed.ProjectID)
				}
			}
		}
		if projID == "" {
			if resolved, err := h.DB.GetConversationProjectID(convID); err == nil {
				projID = strings.TrimSpace(resolved)
			}
		}
	}

	// 2. Fallback to the bound project's scope_json noise_profile.
	if projID != "" {
		if proj, err := h.DB.GetProject(projID); err == nil && proj != nil {
			if pn := project.ProjectNoiseProfile(proj.ScopeJSON); pn != "" {
				return pn
			}
		}
	}

	// 3. Fallback to the conversation's or assessment's pinned playbook default_noise_profile.
	if taskPlaybookNoise != "" && taskPlaybookNoise != "off" && project.ValidNoiseProfile(taskPlaybookNoise) {
		return taskPlaybookNoise
	}
	if convID != "" {
		if _, snapJSON, err := h.DB.GetConversationPinnedProfile(convID); err == nil && strings.TrimSpace(snapJSON) != "" {
			var snap config.PinnedPlaybookSnapshot
			if json.Unmarshal([]byte(snapJSON), &snap) == nil && snap.Policy != nil {
				p := strings.ToLower(strings.TrimSpace(snap.Policy.DefaultNoiseProfile))
				if p != "" && p != "off" && project.ValidNoiseProfile(p) {
					return p
				}
			}
		}
	}
	return ""
}

type entryCoverageRow struct {
	Entry         string `json:"entry"`
	Label         string `json:"label"`
	RBAC          string `json:"rbac"`
	HITL          string `json:"hitl"`
	ScopeExclude  string `json:"scope_exclude"`
	StrictTargets string `json:"strict_targets"`
	NoiseGovernor string `json:"noise_governor"`
	HTTPEvidence  string `json:"http_evidence"`
	Sandbox       string `json:"sandbox"`
	Notes         string `json:"notes"`
}

// Health returns live operational readiness, key posture, sandbox status, noise governor state,
// and the cross-entry control coverage matrix.
func (h *OperationsHandler) Health(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	opsCfg := h.Store.Config()
	h.Config.mu.RLock()
	promptGuardEnabled := h.Config.config != nil && h.Config.config.MultiAgent.Runtime.PromptGuardToolResultsEnabled()
	dbPath := ""
	if h.Config.config != nil {
		dbPath = h.Config.config.Database.Path
	}
	h.Config.mu.RUnlock()
	if strings.TrimSpace(dbPath) == "" {
		dbPath = "data/conversations.db"
	}
	absDB, _ := filepath.Abs(dbPath)
	localKeyPath := filepath.Join(filepath.Dir(absDB), "secret.key")
	_, localKeyErr := os.Stat(localKeyPath)

	sbStatus := sandbox.Default().Status(ctx)
	sbStatus["network_mode"] = opsCfg.Sandbox.Network
	sbStatus["image"] = opsCfg.Sandbox.Image
	sbStatus["landlock"] = sandbox.ProbeLandlockStatus(opsCfg.Sandbox.LandlockEnabled)
	sbStatus["host_bypass_note"] = "Go 宿主内置网络工具（http_request / web_fetch / web_search）、独立外部 MCP 服务与受限宿主机 pi_native_grep 不经过容器网络命名空间"

	govSnap := project.NoiseGovernorSnapshot{Hosts: []project.HostNoiseStatus{}}
	if h.Governor != nil {
		govSnap = h.Governor.Snapshot()
	}

	extTrust := map[string]any{
		"configured":      0,
		"trusted":         0,
		"drifted":         0,
		"unreviewed":      0,
		"drifted_servers": []string{},
	}
	if h.ExternalMCP != nil {
		cfgs := h.ExternalMCP.GetConfigs()
		extTrust["configured"] = len(cfgs)
		var snaps map[string]*database.ExternalMCPTrustSnapshot
		if h.DB != nil {
			snaps, _ = h.DB.ListExternalMCPTrustSnapshots()
		}
		trusted, drifted, unreviewed := 0, 0, 0
		driftedNames := []string{}
		for name := range cfgs {
			tools, err := h.ExternalMCP.GetServerTools(ctx, name)
			if err != nil {
				if snaps != nil && snaps[name] != nil {
					trusted++
				} else {
					unreviewed++
				}
				continue
			}
			var approvedSHA string
			var approvedItems []mcp.ToolFingerprint
			if snaps != nil && snaps[name] != nil {
				approvedSHA = snaps[name].CatalogSHA256
				_ = json.Unmarshal([]byte(snaps[name].ToolsJSON), &approvedItems)
			}
			diff := mcp.DiffToolCatalog(name, approvedSHA, approvedItems, tools)
			switch diff.Status {
			case "trusted":
				trusted++
			case "drifted":
				drifted++
				driftedNames = append(driftedNames, name)
			default:
				unreviewed++
			}
		}
		sort.Strings(driftedNames)
		extTrust["trusted"] = trusted
		extTrust["drifted"] = drifted
		extTrust["unreviewed"] = unreviewed
		extTrust["drifted_servers"] = driftedNames
	}

	httpEvMode := "off"
	if opsCfg.RecordHTTP {
		httpEvMode = "enforced (http_request / http-framework-test / web_fetch)"
	}
	sandboxMode := "off"
	if opsCfg.Sandbox.Enabled {
		sandboxMode = "fail-closed (" + opsCfg.Sandbox.Network + ")"
	}

	matrix := []entryCoverageRow{
		{
			Entry: "chat", Label: "普通对话",
			RBAC: "enforced", HITL: "enforced", ScopeExclude: "enforced (bound project)", StrictTargets: "opt-in per project",
			NoiseGovernor: "runtime (http_request) + prompt (scanners)", HTTPEvidence: httpEvMode, Sandbox: sandboxMode,
			Notes: "未绑定项目时不施加项目范围门禁",
		},
		{
			Entry: "multi_agent", Label: "Pi 多代理",
			RBAC: "enforced", HITL: "enforced", ScopeExclude: "enforced (bound project)", StrictTargets: "opt-in per project",
			NoiseGovernor: "runtime (http_request) + prompt (scanners)", HTTPEvidence: httpEvMode, Sandbox: sandboxMode,
			Notes: "子代理继承主会话权限、项目范围与执行回执",
		},
		{
			Entry: "deep_assessment", Label: "深度测评",
			RBAC: "enforced", HITL: "enforced", ScopeExclude: "enforced (task + project)", StrictTargets: "opt-in per project",
			NoiseGovernor: "runtime (http_request) + prompt (scanners)", HTTPEvidence: httpEvMode, Sandbox: sandboxMode,
			Notes: "额外叠加任务 Objective/Scope/deny 排除检查与漏洞回执校验",
		},
		{
			Entry: "workflow", Label: "工作流",
			RBAC: "enforced", HITL: "enforced", ScopeExclude: "enforced (bound project)", StrictTargets: "opt-in per project",
			NoiseGovernor: "runtime (http_request) + prompt (scanners)", HTTPEvidence: httpEvMode, Sandbox: sandboxMode,
			Notes: "复用 Pi 调度与 Go 宿主工具授权链",
		},
		{
			Entry: "batch_task", Label: "批量任务",
			RBAC: "enforced", HITL: "enforced", ScopeExclude: "enforced (bound project)", StrictTargets: "opt-in per project",
			NoiseGovernor: "runtime (http_request) + prompt (scanners)", HTTPEvidence: httpEvMode, Sandbox: sandboxMode,
			Notes: "按绑定项目执行范围与噪音配置",
		},
		{
			Entry: "robot", Label: "机器人入口",
			RBAC: "enforced", HITL: "enforced", ScopeExclude: "enforced (bound project)", StrictTargets: "opt-in per project",
			NoiseGovernor: "runtime (http_request) + prompt (scanners)", HTTPEvidence: httpEvMode, Sandbox: sandboxMode,
			Notes: "复用 Pi 单/多代理执行链",
		},
		{
			Entry: "direct_mcp", Label: "内置/YAML MCP",
			RBAC: "enforced", HITL: "enforced (via Pi)", ScopeExclude: "enforced (bound project)", StrictTargets: "opt-in per project",
			NoiseGovernor: "runtime (http_request)", HTTPEvidence: httpEvMode, Sandbox: sandboxMode + " (YAML CLI)",
			Notes: "统一走 mcpToolAuthorizer + toolGuard",
		},
		{
			Entry: "external_mcp", Label: "外部 MCP",
			RBAC: "enforced (global)", HITL: "enforced (via Pi)", ScopeExclude: "enforced (bound project)", StrictTargets: "opt-in per project",
			NoiseGovernor: "not enforced externally", HTTPEvidence: "not captured automatically", Sandbox: "host / remote (outside container)",
			Notes: "外部进程自身网络与文件系统不受 CSAI 任务容器隔离",
		},
		{
			Entry: "manual_repeater", Label: "手动 HTTP 重发器",
			RBAC: "enforced (agent:execute)", HITL: "human-initiated", ScopeExclude: "enforced (bound project)", StrictTargets: "opt-in per project",
			NoiseGovernor: "runtime (shared per-host)", HTTPEvidence: httpEvMode, Sandbox: "Go host network",
			Notes: "仅点击发送后执行一次，不自动重试或跟随重定向",
		},
		{
			Entry: "plugin_import", Label: "浏览器/Burp 证据导入",
			RBAC: "enforced (agent:execute)", HITL: "human-initiated", ScopeExclude: "n/a (passive import)", StrictTargets: "n/a (passive import)",
			NoiseGovernor: "n/a", HTTPEvidence: "explicit import always saved", Sandbox: "n/a",
			Notes: "写入统一 operation_evidence 并标记 provenance=external_import",
		},
	}

	egwStats := egressgw.GatewayStats{}
	if h.Egress != nil {
		egwStats = h.Egress.Stats()
	} else if defEgw := egressgw.Default(); defEgw != nil {
		egwStats = defEgw.Stats()
	}
	if opsCfg.Sandbox.Network == "egress_enforced" {
		sbStatus["host_bypass_note"] = "容器挂载 --internal 纯内网（物理断公网直连），一切容器出站流量强制经由 Go 宿主受控 Egress 网关（校验会话 Token + TargetScopeGuard + 授权时间窗 + 防 DNS 重绑定 + IMDS 黑名单 + NoiseGovernor）；独立外部 MCP 服务仍在容器外"
	}

	c.JSON(200, gin.H{
		"checked_at": time.Now().UTC().Format(time.RFC3339),
		"switches": gin.H{
			"fetch_enabled":            opsCfg.FetchEnabled,
			"http_enabled":             opsCfg.HTTPEnabled,
			"record_http":              opsCfg.RecordHTTP,
			"record_llm":               opsCfg.RecordLLM,
			"script_review":            opsCfg.ScriptReview,
			"allow_private_http":       opsCfg.AllowPrivateHTTP,
			"sandbox_enabled":          opsCfg.Sandbox.Enabled,
			"sandbox_egress_enforced":  opsCfg.Sandbox.Enabled && opsCfg.Sandbox.Network == "egress_enforced",
			"sandbox_egress_mitm":      opsCfg.Sandbox.Enabled && opsCfg.Sandbox.EgressMITMEnabled,
			"asset_enrich_enabled":     opsCfg.AssetEnrichEnabled,
			"asset_enrich_http_probe":  opsCfg.AssetEnrichHTTPProbe,
			"prompt_guard_tool_result": promptGuardEnabled,
		},
		"backup_posture": gin.H{
			"encrypted_export_required": true,
			"secret_key_excluded":       true,
			"external_secret_key":       strings.TrimSpace(os.Getenv("CSAI_SECRET_KEY")) != "",
			"local_secret_key_present":  localKeyErr == nil,
		},
		"sandbox":            sbStatus,
		"egress_gateway":     egwStats,
		"asset_enrichment":   assetenrich.Default().Stats(),
		"pty_sessions":       termsession.Default().Stats(),
		"noise_governor":     govSnap,
		"external_mcp_trust": extTrust,
		"oob": func() any {
			if h.OOB != nil {
				return h.OOB.Status()
			}
			return map[string]any{"enabled": false}
		}(),
		"otel": func() any {
			if h.Telemetry != nil {
				return h.Telemetry.Status()
			}
			return map[string]any{"enabled": false}
		}(),
		"entry_matrix": matrix,
	})
}

type reviewEvent struct {
	ID        string         `json:"id"`
	Category  string         `json:"category"` // tool_execution | hitl_approval | http_evidence | vulnerability
	Timestamp string         `json:"timestamp"`
	Title     string         `json:"title"`
	Status    string         `json:"status"`
	Summary   string         `json:"summary,omitempty"`
	Detail    map[string]any `json:"detail,omitempty"`
}

// ReviewTimeline aggregates tool executions, HITL decisions, HTTP evidence captures, and vulnerabilities
// for a single conversation into one RBAC-scoped chronological review timeline.
func (h *OperationsHandler) ReviewTimeline(c *gin.Context) {
	session, ok := security.CurrentSession(c)
	if !ok || !security.SessionHasPermission(c, "monitor:read") {
		c.JSON(403, gin.H{"error": "无权查看复盘记录"})
		return
	}
	convID := strings.TrimSpace(c.Query("conversation_id"))
	if convID == "" {
		c.JSON(400, gin.H{"error": "请提供 conversation_id"})
		return
	}
	scope := session.ScopeFor("monitor:read")
	if scope != database.RBACScopeAll && !h.DB.UserCanAccessResource(session.UserID, scope, "conversation", convID) {
		c.JSON(404, gin.H{"error": "会话不存在或无权访问"})
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	if limit < 1 || limit > 300 {
		limit = 100
	}

	projID, _ := h.DB.GetConversationProjectID(convID)
	events := []reviewEvent{}
	summary := map[string]any{
		"tool_executions":       0,
		"running_tools":         0,
		"blocked_tools":         0,
		"failed_tools":          0,
		"hitl_total":            0,
		"hitl_pending":          0,
		"hitl_rejected":         0,
		"http_evidence_count":   0,
		"vulnerabilities_count": 0,
	}

	// 1. Tool executions
	if rows, err := h.DB.QueryContext(c.Request.Context(), `
		SELECT id, tool_name, status, COALESCE(error,''), start_time, COALESCE(duration_ms,0)
		FROM tool_executions
		WHERE conversation_id = ?
		ORDER BY start_time DESC
		LIMIT ?`, convID, limit); err == nil {
		defer rows.Close()
		total, running, blocked, failed := 0, 0, 0, 0
		for rows.Next() {
			var id, toolName, status, errMsg string
			var startTime time.Time
			var durationMS int64
			if rows.Scan(&id, &toolName, &status, &errMsg, &startTime, &durationMS) != nil {
				continue
			}
			total++
			switch status {
			case "running":
				running++
			case "blocked":
				blocked++
			case "failed":
				failed++
			}
			evSummary := errMsg
			if evSummary == "" && durationMS > 0 {
				evSummary = strconv.FormatInt(durationMS, 10) + " ms"
			}
			events = append(events, reviewEvent{
				ID:        "exec:" + id,
				Category:  "tool_execution",
				Timestamp: startTime.UTC().Format(time.RFC3339Nano),
				Title:     toolName,
				Status:    status,
				Summary:   evSummary,
				Detail:    map[string]any{"execution_id": id, "duration_ms": durationMS},
			})
		}
		summary["tool_executions"] = total
		summary["running_tools"] = running
		summary["blocked_tools"] = blocked
		summary["failed_tools"] = failed
	}

	// 2. HITL approvals
	if rows, err := h.DB.QueryContext(c.Request.Context(), `
		SELECT id, tool_name, mode, status, COALESCE(decision,''), COALESCE(decision_comment,''), COALESCE(decided_by,''), created_at
		FROM hitl_interrupts
		WHERE conversation_id = ?
		ORDER BY created_at DESC
		LIMIT ?`, convID, limit); err == nil {
		defer rows.Close()
		total, pending, rejected := 0, 0, 0
		for rows.Next() {
			var id, toolName, mode, status, decision, comment, decidedBy string
			var createdAt time.Time
			if rows.Scan(&id, &toolName, &mode, &status, &decision, &comment, &decidedBy, &createdAt) != nil {
				continue
			}
			total++
			if status == "pending" {
				pending++
			}
			if decision == "reject" || decision == "deny" || status == "rejected" {
				rejected++
			}
			evSummary := strings.TrimSpace(decision + " " + comment)
			if decidedBy != "" {
				evSummary = strings.TrimSpace(evSummary + " (" + decidedBy + ")")
			}
			events = append(events, reviewEvent{
				ID:        "hitl:" + id,
				Category:  "hitl_approval",
				Timestamp: createdAt.UTC().Format(time.RFC3339Nano),
				Title:     "HITL · " + toolName,
				Status:    status,
				Summary:   evSummary,
				Detail:    map[string]any{"interrupt_id": id, "mode": mode, "decision": decision, "decided_by": decidedBy},
			})
		}
		summary["hitl_total"] = total
		summary["hitl_pending"] = pending
		summary["hitl_rejected"] = rejected
	}

	// 3. HTTP evidence captures
	vis := &evidence.Visibility{
		UserID:           session.UserID,
		AllHTTP:          scope == database.RBACScopeAll,
		OwnConversations: scope == database.RBACScopeOwn,
		ProjectRead:      security.SessionHasPermission(c, "project:read"),
		AllProjects:      session.ScopeFor("project:read") == database.RBACScopeAll,
		OwnProjects:      session.ScopeFor("project:read") == database.RBACScopeOwn,
	}
	if evs, err := h.Store.ListFiltered(c.Request.Context(), evidence.ListFilter{Kind: "http", ConversationID: convID}, min(limit, 100), 0, vis); err == nil {
		count := 0
		for _, r := range evs {
			if !h.visible(c, r) {
				continue
			}
			count++
			mode := ""
			if r.Provenance != nil {
				mode = r.Provenance.CaptureMode
			}
			events = append(events, reviewEvent{
				ID:        "ev:" + r.ID,
				Category:  "http_evidence",
				Timestamp: r.CreatedAt,
				Title:     r.Method + " " + r.URL,
				Status:    strconv.Itoa(r.Status),
				Summary:   r.Source + " · " + mode,
				Detail:    map[string]any{"evidence_id": r.ID, "source": r.Source, "capture_mode": mode, "truncated": r.Truncated},
			})
		}
		summary["http_evidence_count"] = count
	}

	// 4. Vulnerabilities linked to this conversation
	if security.SessionHasPermission(c, "vulnerability:read") {
		if rows, err := h.DB.QueryContext(c.Request.Context(), `
			SELECT id, title, severity, status, COALESCE(target,''), created_at
			FROM vulnerabilities
			WHERE conversation_id = ?
			ORDER BY created_at DESC
			LIMIT ?`, convID, limit); err == nil {
			defer rows.Close()
			count := 0
			for rows.Next() {
				var id, title, severity, status, target string
				var createdAt time.Time
				if rows.Scan(&id, &title, &severity, &status, &target, &createdAt) != nil {
					continue
				}
				count++
				events = append(events, reviewEvent{
					ID:        "vuln:" + id,
					Category:  "vulnerability",
					Timestamp: createdAt.UTC().Format(time.RFC3339Nano),
					Title:     title,
					Status:    severity + " / " + status,
					Summary:   target,
					Detail:    map[string]any{"vulnerability_id": id, "severity": severity, "vuln_status": status},
				})
			}
			summary["vulnerabilities_count"] = count
		}
	}

	// 5. Active / recent persistent PTY sessions for this conversation
	activePTYSessions := 0
	for _, ps := range termsession.Default().List(convID) {
		if ps.State != termsession.StateExited {
			activePTYSessions++
		}
		events = append(events, reviewEvent{
			ID:        "pty:" + ps.ID,
			Category:  "pty_session",
			Timestamp: ps.UpdatedAt.UTC().Format(time.RFC3339Nano),
			Title:     "PTY " + ps.ID + " · " + ps.Title,
			Status:    ps.State,
			Summary:   ps.CWD,
			Detail:    map[string]any{"session_id": ps.ID, "state": ps.State, "sandboxed": ps.Sandboxed, "takeover_by": ps.TakeoverBy, "last_prompt": ps.LastPrompt},
		})
	}
	summary["active_pty_sessions"] = activePTYSessions

	sort.Slice(events, func(i, j int) bool {
		return events[i].Timestamp > events[j].Timestamp
	})
	if len(events) > limit {
		events = events[:limit]
	}
	summary["total_events"] = len(events)
	summary["all_stopped"] = summary["running_tools"].(int) == 0 && summary["hitl_pending"].(int) == 0 && activePTYSessions == 0

	c.JSON(200, gin.H{
		"conversation_id": convID,
		"project_id":      projID,
		"summary":         summary,
		"events":          events,
	})
}

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"cyberstrike-ai/internal/authctx"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/mcp/builtin"
	"cyberstrike-ai/internal/project"

	"go.uber.org/zap"
)

func projectIDFromConversation(db *database.DB, ctx context.Context) (string, error) {
	convID := mcpAuthorizationConversationID(ctx)
	if convID == "" {
		return "", fmt.Errorf("unable to determine the current conversation; use project fact tools within a conversation context")
	}
	pid, err := db.GetConversationProjectID(convID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(pid) == "" {
		return "", fmt.Errorf("current conversation is not bound to a project; select a project in the conversation or create a conversation with a project first")
	}
	p, err := db.GetProject(pid)
	if err != nil {
		return "", err
	}
	if p.Status == database.ProjectStatusArchived {
		return "", fmt.Errorf("project is archived; restore the project before using project facts in a conversation")
	}
	return pid, nil
}

func textResult(msg string, isErr bool) *mcp.ToolResult {
	return &mcp.ToolResult{
		Content: []mcp.Content{{Type: "text", Text: msg}},
		IsError: isErr,
	}
}

// registerProjectFactTools registers project blackboard MCP tools.
func registerProjectFactTools(mcpServer *mcp.Server, db *database.DB, cfg *config.Config, logger *zap.Logger) {
	if db == nil || cfg == nil || !cfg.Project.Enabled {
		if logger != nil {
			logger.Info("project blackboard tools not registered (disabled)")
		}
		return
	}

	upsertTool := mcp.Tool{
		Name: builtin.ToolUpsertProjectFact,
		Description: "Write or update project blackboard facts to preserve reproducible context across conversations (not formal vulnerability entries; use record_vulnerability for deliverable vulnerabilities)." +
			"Record findings as you go: call immediately after confirming each new piece of knowledge (port/entry point/credential/exploitable vector), overwrite and update the same fact_key, and do not wait until the conversation ends." +
			"Do not write conclusions only: summary must include what + where + how to verify; body must include reproduction details such as attack chain/requests and responses/commands." +
			"For finding types, suggested fact_key is finding|chain|exploit|poc/<slug>, category corresponds to finding|chain|exploit|poc, and body should follow the attack chain template." +
			"For script outputs use category=note, artifact/<slug>, and record the working-directory-relative path, dependencies, usage, and success evidence in body; for test results use category=note, test/<slug>, and record tested conditions, evidence, and retest triggers in body; do not use deprecated for negative conclusions." +
			"For environment types use target|auth|infra|business/<slug>. Overwrite and update the same fact_key. The current conversation must be bound to a project.",
		ShortDescription: "Write/update project fact (including attack chain body)",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"fact_key": map[string]interface{}{
					"type":        "string",
					"description": "Unique key within the project: target/primary_domain, finding/sqli-login, exploit/upload-rce, etc.",
				},
				"category": map[string]interface{}{
					"type":        "string",
					"description": "target | auth | infra | business | finding | chain | exploit | poc | note",
					"enum":        []string{"target", "auth", "infra", "business", "finding", "chain", "exploit", "poc", "note"},
				},
				"summary": map[string]interface{}{
					"type":        "string",
					"description": "One-line index entry: conclusion + location + trigger/verification points (do not write vague statements such as \"XSS exists\")",
				},
				"body": map[string]interface{}{
					"type": "string",
					"description": "Complete reproducible details (returned only by get_project_fact): must include attack chain steps, raw HTTP/commands, observed responses, evidence, and relations." +
						"Required on first write for finding/exploit categories; recommended to include source evidence for environment categories. Attack chain entries may follow template sections: conclusion, target and entry point, attack chain, exploit/PoC, key evidence, relations, notes." +
						"When updating an existing fact_key, omitting or leaving body empty preserves the existing body in the database (you can update only summary).",
				},
				"confidence": map[string]interface{}{
					"type":        "string",
					"description": "confirmed | tentative | deprecated. Upgrading to confirmed requires also providing confirmation_note.",
					"enum":        []string{"confirmed", "tentative", "deprecated"},
				},
				"confirmation_note": map[string]interface{}{
					"type":        "string",
					"description": "Review note when marking the fact as confirmed. If omitted, the fact cannot be upgraded from another confidence level to confirmed.",
				},
				"pinned": map[string]interface{}{
					"type":        "boolean",
					"description": "Whether to show this fact first in the blackboard index",
				},
				"related_vulnerability_id": map[string]interface{}{
					"type":        "string",
					"description": "Optional: related vulnerability record ID",
				},
				"asset_ids": map[string]interface{}{
					"type":        "array",
					"description": "Optional: asset IDs associated with this fact. When provided, they replace existing associations; when omitted, existing ones are kept. When confirmed with successful tool receipts, they count toward asset observation coverage.",
					"items":       map[string]interface{}{"type": "string"},
				},
				"execution_ids": map[string]interface{}{
					"type":        "array",
					"description": "Optional: successful tool execution IDs (tool_executions.id) supporting this fact. When provided, they replace existing associations; when omitted, existing ones are kept.",
					"items":       map[string]interface{}{"type": "string"},
				},
				"links": map[string]interface{}{
					"type":        "array",
					"description": "Optional: relation edges (from → current fact). finding requires at least 1 {from:target/*, type:discovered_on}; to record an exploit on a finding use {from:exploit/*, type:exploits}. Omit to keep existing edges; pass [] to clear all relation edges.",
					"items": map[string]interface{}{
						"type": "object",
						"properties": map[string]interface{}{
							"from": map[string]interface{}{
								"type":        "string",
								"description": "Source fact_key: stored as from → current fact",
							},
							"type": map[string]interface{}{
								"type":        "string",
								"description": "depends_on | leads_to | enables | exploits | discovered_on | contains | part_of | supports",
							},
							"confidence": map[string]interface{}{
								"type":        "string",
								"description": "confirmed | tentative | deprecated",
							},
						},
						"required": []string{"from", "type"},
					},
				},
			},
			"required": []string{"fact_key", "summary"},
		},
	}

	mcpServer.RegisterTool(upsertTool, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		projectID, err := projectIDFromConversation(db, ctx)
		if err != nil {
			return textResult("Error: "+err.Error(), true), nil
		}
		factKey, _ := args["fact_key"].(string)
		summary, _ := args["summary"].(string)
		if database.IsContextCheckpointKey(factKey) {
			return textResult("Error: note/context-* are system continuation records and cannot be overwritten with the fact write tool; use a distinct fact_key for shared project facts", true), nil
		}
		if strings.TrimSpace(factKey) == "" || strings.TrimSpace(summary) == "" {
			return textResult("Error: fact_key and summary are required", true), nil
		}
		if len([]rune(summary)) > cfg.Project.FactSummaryMaxRunesEffective() {
			return textResult(fmt.Sprintf("Error: summary is too long (max %d characters)", cfg.Project.FactSummaryMaxRunesEffective()), true), nil
		}
		f := &database.ProjectFact{
			ProjectID:              projectID,
			FactKey:                factKey,
			Category:               strArg(args, "category"),
			Summary:                summary,
			Body:                   strArg(args, "body"),
			Confidence:             strArg(args, "confidence"),
			Pinned:                 boolArg(args, "pinned"),
			RelatedVulnerabilityID: strArg(args, "related_vulnerability_id"),
			ConfirmationNote:       strArg(args, "confirmation_note"),
		}
		if convID := mcpAuthorizationConversationID(ctx); convID != "" {
			f.SourceConversationID = convID
		}
		_, hasAssets := args["asset_ids"]
		_, hasExecutions := args["execution_ids"]
		created, err := db.SaveProjectFact(f, stringListArg(args["asset_ids"]), stringListArg(args["execution_ids"]), hasAssets, hasExecutions)
		if err != nil {
			return textResult("Error: "+err.Error(), true), nil
		}
		if _, hasLinks := args["links"]; hasLinks {
			linkInputs, err := project.ParseFactLinkInputs(args["links"])
			if err != nil {
				return textResult("Error: "+err.Error(), true), nil
			}
			convID := mcpAuthorizationConversationID(ctx)
			if err := project.PersistFactLinksFromParsed(db, projectID, created.FactKey, convID, linkInputs, true); err != nil {
				return textResult("Error: failed to save relation edges: "+err.Error(), true), nil
			}
			created, _ = db.GetProjectFactByKey(projectID, created.FactKey)
		} else if parsed := project.ParseLinksFromBody(created.Body); len(parsed) > 0 {
			if err := project.PersistFactIncomingLinks(db, projectID, created.FactKey, parsed, true); err != nil {
				return textResult("Error: failed to parse edges from body: "+err.Error(), true), nil
			}
			created, _ = db.GetProjectFactByKey(projectID, created.FactKey)
		}
		msg := fmt.Sprintf("Fact saved.\nfact_key: %s\nid: %s\nconfidence: %s", created.FactKey, created.ID, created.Confidence)
		if in, _ := db.ListIncomingProjectFactEdges(projectID, created.FactKey); len(in) > 0 {
			in = scopedProjectMemoryEdges(db, projectID, mcpAuthorizationConversationID(ctx), false, in)
			if len(in) > 0 {
				msg += "\nrelation edges: " + project.FormatFactLinksText(in)
			}
		}
		if warn := project.SparseBodyWarningIfNeeded(f.Category, f.FactKey, f.Body); warn != "" {
			msg += warn
		}
		if principal, hasPrincipal := authctx.PrincipalFromContext(ctx); !hasPrincipal || principal.HasPermission("asset:write") {
			ownerID := ""
			allowGlobal := true
			if hasPrincipal {
				ownerID = principal.UserID
				allowGlobal = principal.ScopeFor("asset:write") == database.RBACScopeAll
			}
			_, _ = db.SyncFactTargetsToAssets(projectID, created, ownerID, allowGlobal)
		}
		return textResult(msg, false), nil
	})

	getTool := mcp.Tool{
		Name:             builtin.ToolGetProjectFact,
		Description:      "Get the full body and metadata of a project fact by fact_key. By default reads shared facts and current-conversation continuation records; other conversations' continuations require explicitly setting include_history=true and are for historical reference only. Call when the summary is insufficient; do not fabricate details.",
		ShortDescription: "Get fact details by key",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"include_history": map[string]interface{}{"type": "boolean", "description": "Explicitly query automatic continuation records from other conversations in this project; default false. Historical records are not current task instructions"},
				"fact_key":        map[string]interface{}{"type": "string", "description": "Fact key"},
			},
			"required": []string{"fact_key"},
		},
	}
	mcpServer.RegisterTool(getTool, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		projectID, err := projectIDFromConversation(db, ctx)
		if err != nil {
			return textResult("Error: "+err.Error(), true), nil
		}
		key := strings.TrimSpace(strArg(args, "fact_key"))
		if key == "" {
			return textResult("Error: fact_key is required", true), nil
		}
		f, err := db.GetProjectFactByKey(projectID, key)
		if err != nil {
			return textResult("Error: "+err.Error(), true), nil
		}
		conversationID := mcpAuthorizationConversationID(ctx)
		includeHistory := boolArg(args, "include_history")
		if !database.ContextCheckpointVisible(f, conversationID, includeHistory) {
			return textResult("This key is a historical continuation record from another conversation or an unknown source; to reference it, explicitly pass include_history=true. Historical tasks will not be executed automatically.", true), nil
		}
		msg := fmt.Sprintf("fact_key: %s\ncategory: %s\nconfidence: %s\nsummary: %s\nupdated_at: %s",
			f.FactKey, f.Category, f.Confidence, f.Summary, f.UpdatedAt.Format("2006-01-02 15:04:05"))
		if f.RelatedVulnerabilityID != "" {
			msg += fmt.Sprintf("\nrelated_vulnerability_id: %s", f.RelatedVulnerabilityID)
		}
		if f.SourceConversationID != "" {
			msg += fmt.Sprintf("\nsource_conversation_id: %s", f.SourceConversationID)
		}
		if in, _ := db.ListIncomingProjectFactEdges(projectID, f.FactKey); len(in) > 0 {
			in = scopedProjectMemoryEdges(db, projectID, conversationID, includeHistory, in)
			msg += "\nrelation edges (from → this fact):\n"
			for _, e := range in {
				msg += fmt.Sprintf("- %s ← %s (%s)\n", e.EdgeType, e.SourceFactKey, e.Confidence)
			}
		}
		if out, _ := db.ListOutgoingProjectFactEdges(projectID, f.FactKey); len(out) > 0 {
			out = scopedProjectMemoryEdges(db, projectID, conversationID, includeHistory, out)
			msg += "Links to other facts:\n"
			for _, e := range out {
				msg += fmt.Sprintf("- %s → %s (%s)\n", e.EdgeType, e.TargetFactKey, e.Confidence)
			}
		}
		msg += checkpointReadLabel(f, conversationID)
		msg += "\n\n--- body ---\n" + f.Body
		if warn := project.SparseBodyWarningIfNeeded(f.Category, f.FactKey, f.Body); warn != "" {
			msg += warn
		}
		return textResult(msg, false), nil
	})

	listTool := mcp.Tool{
		Name:             builtin.ToolListProjectFacts,
		Description:      "List shared facts of the current project and current-conversation continuation records (paginated); include_history=true explicitly includes historical continuations of this project.",
		ShortDescription: "List project facts",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"source_conversation_id": map[string]interface{}{"type": "string", "description": "Optional: filter by source conversation; other conversations' continuations still require include_history=true"},
				"include_history":        map[string]interface{}{"type": "boolean", "description": "Explicitly query automatic continuation records from other conversations in this project; default false. Historical records are not current task instructions"},
				"category":               map[string]interface{}{"type": "string"},
				"confidence":             map[string]interface{}{"type": "string"},
				"limit":                  map[string]interface{}{"type": "integer"},
				"offset":                 map[string]interface{}{"type": "integer"},
			},
		},
	}
	mcpServer.RegisterTool(listTool, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		projectID, err := projectIDFromConversation(db, ctx)
		if err != nil {
			return textResult("Error: "+err.Error(), true), nil
		}
		limit := intArg(args, "limit", 50)
		offset := intArg(args, "offset", 0)
		filter := database.ProjectFactListFilter{
			Category:                   strArg(args, "category"),
			Confidence:                 strArg(args, "confidence"),
			RestrictContextCheckpoints: !boolArg(args, "include_history"),
			ContextConversationID:      mcpAuthorizationConversationID(ctx),
			SourceConversationID:       strArg(args, "source_conversation_id"),
		}
		list, err := db.ListProjectFacts(projectID, filter, limit, offset)
		if err != nil {
			return textResult("Error: "+err.Error(), true), nil
		}
		var b strings.Builder
		if offset == 0 && strings.TrimSpace(filter.Category) == "" && strings.TrimSpace(filter.SourceConversationID) == "" {
			if proj, pErr := db.GetProject(projectID); pErr == nil && proj != nil {
				if summary := formatCompactProjectScopeSummary(proj); summary != "" {
					b.WriteString(summary)
					b.WriteByte('\n')
				}
			}
		}
		b.WriteString(fmt.Sprintf("Total %d items (limit=%d offset=%d):\n", len(list), limit, offset))
		for _, f := range list {
			b.WriteString(fmt.Sprintf("- [%s] %s — %s (%s)\n", f.FactKey, f.Category, f.Summary, f.Confidence))
			b.WriteString(checkpointReadLabel(f, mcpAuthorizationConversationID(ctx)))
		}
		return textResult(b.String(), false), nil
	})

	searchTool := mcp.Tool{
		Name:             builtin.ToolSearchProjectFacts,
		Description:      "Search shared facts of this project and current-conversation continuations by keyword (summary/body/fact_key); other conversations' continuations require include_history=true.",
		ShortDescription: "Search project facts",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"source_conversation_id": map[string]interface{}{"type": "string", "description": "Optional: filter by source conversation; other conversations' continuations still require include_history=true"},
				"include_history":        map[string]interface{}{"type": "boolean", "description": "Explicitly query automatic continuation records from other conversations in this project; default false. Historical records are not current task instructions"},
				"query":                  map[string]interface{}{"type": "string"},
				"limit":                  map[string]interface{}{"type": "integer"},
				"offset":                 map[string]interface{}{"type": "integer"},
			},
			"required": []string{"query"},
		},
	}
	mcpServer.RegisterTool(searchTool, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		projectID, err := projectIDFromConversation(db, ctx)
		if err != nil {
			return textResult("Error: "+err.Error(), true), nil
		}
		q := strings.TrimSpace(strArg(args, "query"))
		if q == "" {
			return textResult("Error: query is required", true), nil
		}
		list, err := db.ListProjectFacts(projectID, database.ProjectFactListFilter{Search: q, RestrictContextCheckpoints: !boolArg(args, "include_history"), ContextConversationID: mcpAuthorizationConversationID(ctx), SourceConversationID: strArg(args, "source_conversation_id")}, intArg(args, "limit", 30), intArg(args, "offset", 0))
		if err != nil {
			return textResult("Error: "+err.Error(), true), nil
		}
		var b strings.Builder
		b.WriteString(fmt.Sprintf("Search \"%s\" returned %d matches:\n", q, len(list)))
		for _, f := range list {
			b.WriteString(fmt.Sprintf("- [%s] %s — %s\n", f.FactKey, f.Category, f.Summary))
			b.WriteString(checkpointReadLabel(f, mcpAuthorizationConversationID(ctx)))
		}
		return textResult(b.String(), false), nil
	})

	deprecateTool := mcp.Tool{
		Name:             builtin.ToolDeprecateProjectFact,
		Description:      "Mark a fact as deprecated, excluding it from the blackboard index.",
		ShortDescription: "Deprecate project fact",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"fact_key": map[string]interface{}{"type": "string"},
			},
			"required": []string{"fact_key"},
		},
	}
	mcpServer.RegisterTool(deprecateTool, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		projectID, err := projectIDFromConversation(db, ctx)
		if err != nil {
			return textResult("Error: "+err.Error(), true), nil
		}
		key := strings.TrimSpace(strArg(args, "fact_key"))
		if database.IsContextCheckpointKey(key) {
			f, err := db.GetProjectFactByKey(projectID, key)
			if err != nil || !database.ContextCheckpointVisible(f, mcpAuthorizationConversationID(ctx), false) {
				return textResult("Error: cannot modify automatic continuation records of another conversation", true), nil
			}
		}
		if err := db.DeprecateProjectFact(projectID, key); err != nil {
			return textResult("Error: "+err.Error(), true), nil
		}
		return textResult("Fact marked as deprecated: "+key, false), nil
	})

	restoreTool := mcp.Tool{
		Name:             builtin.ToolRestoreProjectFact,
		Description:      "Restore a deprecated fact to tentative or confirmed so it participates in the blackboard index again.",
		ShortDescription: "Restore deprecated project fact",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"fact_key": map[string]interface{}{"type": "string"},
				"confidence": map[string]interface{}{
					"type":        "string",
					"description": "Confidence after restore: tentative (default) or confirmed",
					"enum":        []string{"tentative", "confirmed"},
				},
			},
			"required": []string{"fact_key"},
		},
	}
	mcpServer.RegisterTool(restoreTool, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		projectID, err := projectIDFromConversation(db, ctx)
		if err != nil {
			return textResult("Error: "+err.Error(), true), nil
		}
		key := strings.TrimSpace(strArg(args, "fact_key"))
		if database.IsContextCheckpointKey(key) {
			f, err := db.GetProjectFactByKey(projectID, key)
			if err != nil || !database.ContextCheckpointVisible(f, mcpAuthorizationConversationID(ctx), false) {
				return textResult("Error: cannot modify automatic continuation records of another conversation", true), nil
			}
		}
		if key == "" {
			return textResult("Error: fact_key is required", true), nil
		}
		conf := strArg(args, "confidence")
		if err := db.RestoreProjectFact(projectID, key, conf); err != nil {
			return textResult("Error: "+err.Error(), true), nil
		}
		if conf == "" {
			conf = "tentative"
		}
		return textResult(fmt.Sprintf("Fact restored to %s: %s", conf, key), false), nil
	})

	credTool := mcp.Tool{
		Name: builtin.ToolProjectCredentials,
		Description: "Query or reveal encrypted test credentials of the currently bound project (strongly validated for expiration, revocation status, purpose restrictions, and target scope)." +
			"action=list returns only masked summaries and status; for action=reveal pass credential_id (plus matching target_url / purpose) to get decrypted credentials. Never write plaintext credentials into summaries or reports.",
		ShortDescription: "List or scope-reveal encrypted project test credentials",
		Annotations:      map[string]bool{"readOnlyHint": true},
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"action":        map[string]interface{}{"type": "string", "enum": []string{"list", "reveal"}, "description": "list returns masked summaries; reveal validates scope/purpose/expiry and returns plaintext credentials"},
				"credential_id": map[string]interface{}{"type": "string", "description": "Credential ID required for action=reveal"},
				"target_url":    map[string]interface{}{"type": "string", "description": "Target URL or host where the credential will be used, for checking the credential's target_scope"},
				"purpose":       map[string]interface{}{"type": "string", "description": "Usage purpose (e.g. http_auth / idor_compare / login); required when the credential has allowed_purposes configured"},
			},
			"required": []string{"action"},
		},
	}
	mcpServer.RegisterTool(credTool, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		projectID, err := projectIDFromConversation(db, ctx)
		if err != nil {
			return textResult("Error: "+err.Error(), true), nil
		}
		action := strings.ToLower(strings.TrimSpace(strArg(args, "action")))
		switch action {
		case "list", "":
			items, err := db.ListProjectCredentials(projectID)
			if err != nil {
				return textResult("Error: "+err.Error(), true), nil
			}
			b, _ := json.Marshal(map[string]any{"credentials": items})
			return textResult(string(b), false), nil
		case "reveal":
			credID := strings.TrimSpace(strArg(args, "credential_id"))
			if credID == "" {
				return textResult("Error: reveal requires credential_id", true), nil
			}
			rev, err := db.RevealProjectCredential(projectID, credID, strArg(args, "target_url"), strArg(args, "purpose"))
			if err != nil {
				return textResult("Error: "+err.Error(), true), nil
			}
			b, _ := json.Marshal(rev)
			return textResult(string(b), false), nil
		default:
			return textResult("Error: action only supports list or reveal", true), nil
		}
	})

	if logger != nil {
		logger.Debug("project blackboard MCP tools registered successfully")
	}
}

func stringListArg(raw interface{}) []string {
	items, ok := raw.([]interface{})
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func strArg(args map[string]interface{}, key string) string {
	if v, ok := args[key].(string); ok {
		return v
	}
	return ""
}

func boolArg(args map[string]interface{}, key string) bool {
	if v, ok := args[key].(bool); ok {
		return v
	}
	return false
}

func intArg(args map[string]interface{}, key string, def int) int {
	switch v := args[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	default:
		return def
	}
}

// History is a read opt-in, not promotion to a confirmed fact or new authorization.
func checkpointReadLabel(f *database.ProjectFact, conversationID string) string {
	if !database.IsContextCheckpointKey(f.FactKey) {
		return ""
	}
	label := "Current conversation work record"
	if strings.TrimSpace(conversationID) == "" || f.SourceConversationID != conversationID {
		label = "Historical reference, not the current task; verify current authorization, targets, and credential validity"
	}
	source := f.SourceConversationID
	if source == "" {
		source = "unknown source"
	}
	return fmt.Sprintf("\n[continuation record: %s; source conversation=%s; updated_at=%s]\n", label, source, f.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"))
}

func scopedProjectMemoryEdges(db *database.DB, projectID, conversationID string, includeHistory bool, edges []*database.ProjectFactEdge) []*database.ProjectFactEdge {
	if includeHistory {
		return edges
	}
	var visible []*database.ProjectFactEdge
	allowed := make(map[string]bool)
	for _, e := range edges {
		keep := true
		for _, key := range []string{e.SourceFactKey, e.TargetFactKey} {
			if !database.IsContextCheckpointKey(key) {
				continue
			}
			ok, seen := allowed[key]
			if !seen {
				f, err := db.GetProjectFactByKey(projectID, key)
				ok = err == nil && database.ContextCheckpointVisible(f, conversationID, false)
				allowed[key] = ok
			}
			if !ok {
				keep = false
				break
			}
		}
		if keep {
			visible = append(visible, e)
		}
	}
	return visible
}

package handler

import (
	"context"
	"encoding/json"
	"fmt"

	"cyberstrike-ai/internal/authctx"
	"cyberstrike-ai/internal/evidence"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/mcp/builtin"
)

func (h *OperationsHandler) toolEvidence(ctx context.Context, id string, body bool) (evidence.Record, error) {
	p, ok := authctx.PrincipalFromContext(ctx)
	if !ok || !p.HasPermission("agent:execute") {
		return evidence.Record{}, fmt.Errorf("agent:execute required")
	}
	r, e := h.Store.Get(ctx, id, false)
	if e != nil || r.Kind != "http" {
		return r, fmt.Errorf("HTTP evidence not found")
	}
	allowed := r.OwnerID == p.UserID && r.OwnerID != ""
	if r.ConversationID != "" {
		allowed = p.HasPermission("chat:read") && h.DB.UserCanAccessResource(p.UserID, p.ScopeFor("chat:read"), "conversation", r.ConversationID)
	}
	if r.ConversationID == "" && r.ProjectID != "" {
		allowed = p.HasPermission("project:read") && h.DB.UserCanAccessResource(p.UserID, p.ScopeFor("project:read"), "project", r.ProjectID)
	}
	if !allowed {
		return r, fmt.Errorf("HTTP evidence access denied")
	}
	if body {
		return h.Store.Get(ctx, id, true)
	}
	return r, nil
}
func (h *OperationsHandler) registerEvidenceTools() {
	server := h.Config.mcpServer
	if server == nil {
		return
	}
	cfg := h.Store.Config()
	if !cfg.HTTPEnabled && !cfg.FetchEnabled && !cfg.RecordHTTP {
		server.UnregisterTool(builtin.ToolReadHTTPEvidence)
		server.UnregisterTool(builtin.ToolBindHTTPEvidence)
		return
	}
	text := map[string]interface{}{"type": "string"}
	server.RegisterTool(mcp.Tool{Name: builtin.ToolReadHTTPEvidence, Description: "Read saved HTTP request and response evidence, verifying conversation permissions; prefer reusing evidence_id to avoid unnecessary replay.", InputSchema: map[string]interface{}{"type": "object", "properties": map[string]interface{}{"evidence_id": text}, "required": []string{"evidence_id"}}}, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		id, _ := args["evidence_id"].(string)
		r, e := h.toolEvidence(ctx, id, true)
		if e != nil {
			return nil, e
		}
		r = evidence.Redacted(r)
		data, _ := json.Marshal(map[string]interface{}{"record": r, "request_text": string(r.Payload.Request), "response_text": string(r.Payload.Response)})
		return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: string(data)}}}, nil
	})
	server.RegisterTool(mcp.Tool{Name: builtin.ToolBindHTTPEvidence, Description: "Link an HTTP evidence_id to a vulnerability in the same project/conversation. role is baseline/proof/verification/supporting; public web page material may only use supporting. First verify the finding, then call record_vulnerability, then bind the original evidence.", InputSchema: map[string]interface{}{"type": "object", "properties": map[string]interface{}{"evidence_id": text, "vulnerability_id": text, "role": map[string]interface{}{"type": "string", "enum": []string{"baseline", "proof", "verification", "supporting"}}, "note": text}, "required": []string{"evidence_id", "vulnerability_id", "role"}}}, func(ctx context.Context, args map[string]interface{}) (*mcp.ToolResult, error) {
		id, _ := args["evidence_id"].(string)
		vid, _ := args["vulnerability_id"].(string)
		role, _ := args["role"].(string)
		note, _ := args["note"].(string)
		r, e := h.toolEvidence(ctx, id, false)
		if e != nil {
			return nil, e
		}
		p, _ := authctx.PrincipalFromContext(ctx)
		if !p.HasPermission("vulnerability:write") || !h.DB.UserCanAccessResource(p.UserID, p.ScopeFor("vulnerability:write"), "vulnerability", vid) {
			return nil, fmt.Errorf("vulnerability write denied")
		}
		v, e := h.DB.GetVulnerability(vid)
		if e != nil {
			return nil, e
		}
		if v.Archived || (r.Source == "web_fetch" && role != "supporting") || !((r.ProjectID != "" && r.ProjectID == v.ProjectID) || (r.ConversationID != "" && r.ConversationID == v.ConversationID)) {
			return nil, fmt.Errorf("evidence scope or purpose mismatch")
		}
		if e = h.Store.Bind(ctx, id, vid, role, note); e != nil {
			return nil, e
		}
		return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: "HTTP evidence linked"}}}, nil
	})
}

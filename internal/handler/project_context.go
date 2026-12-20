package handler

import (
	"context"
	"fmt"
	"strings"

	"cyberstrike-ai/internal/agent"
	"cyberstrike-ai/internal/authctx"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/project"
	"cyberstrike-ai/internal/promptguard"
	"go.uber.org/zap"
)

// agentSessionContextBlock injects the conversation workspace directory and project blackboard (as an appended system prompt block).
// User input is carried by the message history; after compaction, the summarization instruction preserves key constraints.
func (h *AgentHandler) agentSessionContextBlock(conversationID string) string {
	var parts []string
	if ws := h.buildWorkspaceBlock(conversationID); ws != "" {
		parts = append(parts, ws)
	}
	if bb := h.projectBlackboardBlock(conversationID); bb != "" {
		parts = append(parts, bb)
	}
	return strings.Join(parts, "\n\n")
}

func (h *AgentHandler) buildWorkspaceBlock(conversationID string) string {
	if h == nil || h.config == nil {
		return ""
	}
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" {
		return ""
	}
	projectID := h.conversationProjectID(conversationID)
	rel := project.WorkspaceRootDir(h.config.Agent.WorkspaceRootDir, projectID, conversationID)
	abs, err := project.EnsureWorkspace(rel)
	if err != nil {
		if h.logger != nil {
			h.logger.Warn("failed to create conversation workspace directory",
				zap.String("conversationId", conversationID),
				zap.String("projectId", projectID),
				zap.String("path", rel),
				zap.Error(err))
		}
		return ""
	}
	return project.BuildWorkspaceBlock(abs) + "\n\n" + project.BuildWorkspaceInventoryBlock(abs)
}

// projectBlackboardBlock builds the project test scope and fact index block from the conversation ID (for injection into the system prompt).
// Note: project scope_json is an operator authorization scope configured by an admin/user and must remain outside the untrusted CSAI_DATA envelope,
// and must not be disabled by the project.enabled switch (consistent with the EvaluateProjectScope hard gate at all entry points);
// The fact blackboard, asset library, retrieval collection, and handling lessons are runtime-derived data and remain isolated in the CSAI_DATA envelope.
func (h *AgentHandler) projectBlackboardBlock(conversationID string) string {
	if h == nil || h.db == nil || h.config == nil {
		return ""
	}
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" {
		return ""
	}
	projectID, err := h.db.GetConversationProjectID(conversationID)
	if err != nil || strings.TrimSpace(projectID) == "" {
		return ""
	}
	projectID = strings.TrimSpace(projectID)
	proj, err := h.db.GetProject(projectID)
	if err != nil || proj == nil {
		return ""
	}

	var sections []string
	if operatorScope := strings.TrimSpace(project.BuildScopeBlock(proj)); operatorScope != "" {
		sections = append(sections, operatorScope)
	}
	if proj.Status == database.ProjectStatusArchived {
		if h.config.Project.Enabled || len(sections) > 0 {
			sections = append(sections, "The project is archived. Project facts and continuation memory can be viewed in the console.")
		}
		return strings.Join(sections, "\n\n")
	}
	if !h.config.Project.Enabled {
		return strings.Join(sections, "\n\n")
	}

	derived, err := project.BuildProjectDerivedLedgerBlock(h.db, projectID, h.config.Project, conversationID)
	if err != nil {
		if h.logger != nil {
			h.logger.Warn("failed to build project blackboard index", zap.String("conversationId", conversationID), zap.Error(err))
		}
		return strings.Join(sections, "\n\n")
	}
	derived = strings.TrimSpace(derived)
	lessons, lessonErr := h.db.BuildProjectLessonsPrompt(projectID, conversationID)
	if lessonErr != nil && h.logger != nil {
		h.logger.Warn("failed to build project lessons block", zap.String("projectId", projectID), zap.Error(lessonErr))
	}
	lessons = strings.TrimSpace(lessons)
	if derived == "" && lessons == "" {
		return strings.Join(sections, "\n\n")
	}

	env := promptguard.NewEnvelope()
	var framed []string
	framed = append(framed, env.Intro())
	if derived != "" {
		framed = append(framed, env.Wrap("project_blackboard", derived))
	}
	if lessons != "" {
		framed = append(framed, env.Wrap("project_lessons", lessons))
	}
	sections = append(sections, strings.Join(framed, "\n"))
	return strings.Join(sections, "\n\n")
}

// conversationProjectID returns the project ID bound to the conversation; returns an empty string if unbound or the lookup fails.
func (h *AgentHandler) conversationProjectID(conversationID string) string {
	if h == nil || h.db == nil {
		return ""
	}
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" {
		return ""
	}
	projectID, err := h.db.GetConversationProjectID(conversationID)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(projectID)
}

// resolveMCPToolProjectID resolves the target project for task/assessment creation tools:
//   - Bound conversations automatically inherit their bound project (and reject cross-project overrides).
//   - Unbound conversations resolve an explicit project ID or unique accessible project name,
//     or optionally fall back to config.project.default_project_id.
func (h *AgentHandler) resolveMCPToolProjectID(ctx context.Context, explicitRaw, permission string, useDefaultIfUnbound bool) (string, error) {
	if h == nil || h.db == nil {
		return strings.TrimSpace(explicitRaw), nil
	}
	boundID := strings.TrimSpace(mcp.MCPProjectIDFromContext(ctx))
	if boundID == "" {
		convID := strings.TrimSpace(agent.ConversationIDFromContext(ctx))
		if convID == "" {
			convID = strings.TrimSpace(mcp.MCPConversationIDFromContext(ctx))
		}
		if convID != "" {
			boundID = h.conversationProjectID(convID)
		}
	}
	explicit := strings.TrimSpace(explicitRaw)
	if boundID != "" {
		if explicit != "" && explicit != boundID {
			if proj, err := h.db.GetProject(boundID); err != nil || proj == nil || !strings.EqualFold(strings.TrimSpace(proj.Name), explicit) {
				return "", fmt.Errorf("current conversation is bound to project %s and cannot target %s from another project", boundID, explicit)
			}
		}
		return boundID, nil
	}
	if explicit != "" {
		if _, err := h.db.GetProject(explicit); err == nil {
			return explicit, nil
		}
		userID := ""
		scope := database.RBACScopeAll
		if principal, ok := authctx.PrincipalFromContext(ctx); ok {
			userID = principal.UserID
			if permission != "" {
				scope = principal.ScopeFor(permission)
			}
		}
		if candidates, err := h.db.ListProjectsForAccess("", explicit, 50, 0, userID, scope); err == nil {
			var exact []*database.Project
			for _, p := range candidates {
				if p != nil && strings.EqualFold(strings.TrimSpace(p.Name), explicit) {
					exact = append(exact, p)
				}
			}
			if len(exact) == 1 {
				return exact[0].ID, nil
			}
		}
		return explicit, nil
	}
	if useDefaultIfUnbound {
		return strings.TrimSpace(effectiveProjectID(h.config, "")), nil
	}
	return "", nil
}

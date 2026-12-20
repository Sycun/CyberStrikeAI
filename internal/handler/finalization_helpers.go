package handler

import (
	"context"
	"fmt"
	"strings"
	"time"

	"cyberstrike-ai/internal/agentfinalizer"
	"cyberstrike-ai/internal/multiagent"

	"go.uber.org/zap"
)

func (h *AgentHandler) finalizeAgentRunForDelivery(
	conversationID string,
	assistantMessageID string,
	agentMode string,
	result *multiagent.RunResult,
	mcpExecutionIDs []string,
	reasoningContent string,
) agentfinalizer.Decision {
	return h.finalizeAgentRunForDeliveryWithPolicy(conversationID, assistantMessageID, agentMode, result, mcpExecutionIDs, reasoningContent, false)
}

func (h *AgentHandler) finalizeAgentRunForDeliveryWithPolicy(
	conversationID string,
	assistantMessageID string,
	agentMode string,
	result *multiagent.RunResult,
	mcpExecutionIDs []string,
	reasoningContent string,
	requireExecutionEvidence bool,
) agentfinalizer.Decision {
	decision := agentfinalizer.FromRunResult(h.db, result, agentfinalizer.Input{
		ConversationID:           conversationID,
		AssistantMessageID:       assistantMessageID,
		AgentMode:                agentMode,
		MCPExecutionIDs:          mcpExecutionIDs,
		RequireExecutionEvidence: requireExecutionEvidence,
	})
	h.persistFinalizationDecision(conversationID, assistantMessageID, agentMode, mcpExecutionIDs, reasoningContent, decision)
	return decision
}

func (h *AgentHandler) decideAgentRunForDeliveryAndCleanup(
	ctx context.Context,
	conversationID string,
	assistantMessageID string,
	agentMode string,
	result *multiagent.RunResult,
	mcpExecutionIDs []string,
	requireExecutionEvidence bool,
	progress func(string, string, interface{}),
) (agentfinalizer.Decision, []string) {
	input := agentfinalizer.Input{
		ConversationID:           conversationID,
		AssistantMessageID:       assistantMessageID,
		AgentMode:                agentMode,
		MCPExecutionIDs:          mcpExecutionIDs,
		RequireExecutionEvidence: requireExecutionEvidence,
	}
	decision := agentfinalizer.FromRunResult(h.db, result, input)
	cancelled := h.cleanupPendingToolExecutionsAfterIteration(ctx, conversationID, decision, progress)
	if len(cancelled) == 0 {
		return decision, nil
	}
	input.Status = agentfinalizer.StatusBlocked
	input.CompletionReason = agentfinalizer.ReasonPendingToolsCancelled
	return agentfinalizer.FromRunResult(h.db, result, input), cancelled
}

func (h *AgentHandler) decideAgentRunForDelivery(
	conversationID string,
	assistantMessageID string,
	agentMode string,
	result *multiagent.RunResult,
	mcpExecutionIDs []string,
) agentfinalizer.Decision {
	return agentfinalizer.FromRunResult(h.db, result, agentfinalizer.Input{
		ConversationID:           conversationID,
		AssistantMessageID:       assistantMessageID,
		AgentMode:                agentMode,
		MCPExecutionIDs:          mcpExecutionIDs,
		RequireExecutionEvidence: false,
	})
}

func (h *AgentHandler) persistFinalizationDecision(
	conversationID string,
	assistantMessageID string,
	agentMode string,
	mcpExecutionIDs []string,
	reasoningContent string,
	decision agentfinalizer.Decision,
) {
	if assistantMessageID == "" || h.db == nil {
		return
	}
	_ = h.db.AddProcessDetail(assistantMessageID, conversationID, "finalization_check", finalizationCheckMessage(decision), decision)
	if decision.Finalizable {
		if err := h.db.UpdateAssistantMessageFinalize(assistantMessageID, decision.FinalText, mcpExecutionIDs, reasoningContent); err != nil && h.logger != nil {
			h.logger.Warn("failed to update final assistant message", zap.Error(err), zap.String("conversationId", conversationID), zap.String("agentMode", agentMode))
		}
		return
	}
	_, _ = h.db.Exec("UPDATE messages SET content = ?, updated_at = ? WHERE id = ?", finalizationBlockedMessage(decision), time.Now(), assistantMessageID)
}

func (h *AgentHandler) finalizeCandidateForDelivery(
	conversationID string,
	assistantMessageID string,
	agentMode string,
	response string,
	mcpExecutionIDs []string,
	awaitingHITL bool,
	reasoningContent string,
) agentfinalizer.Decision {
	return h.finalizeCandidateForDeliveryWithPolicy(conversationID, assistantMessageID, agentMode, response, mcpExecutionIDs, awaitingHITL, reasoningContent, false)
}

func (h *AgentHandler) finalizeCandidateForDeliveryWithPolicy(
	conversationID string,
	assistantMessageID string,
	agentMode string,
	response string,
	mcpExecutionIDs []string,
	awaitingHITL bool,
	reasoningContent string,
	requireExecutionEvidence bool,
) agentfinalizer.Decision {
	decision := agentfinalizer.Decide(h.db, agentfinalizer.Input{
		Response:                 response,
		ConversationID:           conversationID,
		AssistantMessageID:       assistantMessageID,
		AgentMode:                agentMode,
		MCPExecutionIDs:          mcpExecutionIDs,
		AwaitingHITL:             awaitingHITL,
		RequireExecutionEvidence: requireExecutionEvidence,
	})
	if assistantMessageID == "" || h.db == nil {
		return decision
	}
	_ = h.db.AddProcessDetail(assistantMessageID, conversationID, "finalization_check", finalizationCheckMessage(decision), decision)
	if decision.Finalizable {
		if err := h.db.UpdateAssistantMessageFinalize(assistantMessageID, decision.FinalText, mcpExecutionIDs, reasoningContent); err != nil && h.logger != nil {
			h.logger.Warn("failed to update final assistant message", zap.Error(err), zap.String("conversationId", conversationID), zap.String("agentMode", agentMode))
		}
		return decision
	}
	_, _ = h.db.Exec("UPDATE messages SET content = ?, updated_at = ? WHERE id = ?", finalizationBlockedMessage(decision), time.Now(), assistantMessageID)
	return decision
}

func finalizationCheckMessage(d agentfinalizer.Decision) string {
	if d.Finalizable {
		return "The reply for this turn has been delivered."
	}
	switch d.CompletionReason {
	case multiagent.ReasonUnfinishedPlan:
		return unfinishedPlanNotice(d.UnfinishedPlanSteps)
	case multiagent.ReasonIterationLimit, multiagent.ReasonPlanningIterationLimit:
		return iterationLimitNotice(d.CompletionReason, d.UnfinishedPlanSteps)
	default:
		return finalizationBlockedMessage(d)
	}
}

func formatPlanStepBullets(steps []multiagent.PlanStep) string {
	if len(steps) == 0 {
		return ""
	}
	var b strings.Builder
	escapeTitle := strings.NewReplacer(
		"\\", "\\\\", "`", "\\`", "*", "\\*", "_", "\\_", "~", "\\~",
		"[", "\\[", "]", "\\]", "<", "\\<", ">", "\\>", "&", "\\&",
	)
	for _, step := range steps {
		status := "pending"
		if step.Status == "in_progress" {
			status = "in progress"
		}
		title := strings.Join(strings.Fields(step.Subject), " ")
		if title == "" {
			title = "Step #" + step.ID
		}
		fmt.Fprintf(&b, "\n- %s · %s", status, escapeTitle.Replace(title))
	}
	return b.String()
}

func unfinishedPlanNotice(steps []multiagent.PlanStep) string {
	if len(steps) == 0 {
		return "This turn's task is not complete; the plan still has pending or in-progress steps."
	}
	return fmt.Sprintf("This turn's task is not complete; %d plan steps are still unfinished.\n%s", len(steps), formatPlanStepBullets(steps))
}

func iterationLimitNotice(reason string, steps []multiagent.PlanStep) string {
	base := "The agent has reached the maximum iteration limit and the task is not yet complete. Send \"Continue\" to keep going from the existing trace, or increase agent.max_iterations in the configuration."
	if reason == multiagent.ReasonPlanningIterationLimit {
		base = "Plan-Execute has reached the plan-execution step budget and the task is not yet complete. Send \"Continue\" to keep going from the existing trace, or increase multi_agent.plan_execute_loop_max_iterations in the configuration (set to 0 for no separate limit)."
	}
	if len(steps) == 0 {
		return base
	}
	return fmt.Sprintf("%s\n\nUnfinished plan steps (%d):\n%s", base, len(steps), formatPlanStepBullets(steps))
}

func finalizationBlockedMessage(d agentfinalizer.Decision) string {
	if d.CompletionReason == "workflow_rejected" && strings.TrimSpace(d.FinalText) != "" {
		return d.FinalText
	}
	if d.CompletionReason == multiagent.ReasonUnfinishedPlan {
		notice := unfinishedPlanNotice(d.UnfinishedPlanSteps)
		if text := strings.TrimSpace(d.FinalText); text != "" {
			return notice + "\n\n**Content generated in this turn (partial result)**\n\n" + text
		}
		return notice
	}
	if d.CompletionReason == multiagent.ReasonIterationLimit || d.CompletionReason == multiagent.ReasonPlanningIterationLimit {
		notice := iterationLimitNotice(d.CompletionReason, d.UnfinishedPlanSteps)
		if text := strings.TrimSpace(d.FinalText); text != "" {
			return notice + "\n\n**Content generated in this turn (partial result)**\n\n" + text
		}
		return notice
	}
	notice, keepText := finalizationBlockNotice(d)
	parts := make([]string, 0, 4)
	if keepText {
		parts = append(parts, strings.TrimSpace(d.FinalText), "---")
	}
	parts = append(parts, notice)
	if d.CompletionReason != "" {
		parts = append(parts, "Reason: "+d.CompletionReason)
	}
	if len(d.PendingExecutionIDs) > 0 {
		parts = append(parts, fmt.Sprintf("%d tool executions are still unfinished: %s", len(d.PendingExecutionIDs), strings.Join(d.PendingExecutionIDs, ", ")))
	}
	if len(d.MissingChecks) > 0 {
		parts = append(parts, "Missing checks: "+strings.Join(d.MissingChecks, "; "))
	}
	return strings.Join(parts, "\n")
}

func finalizationBlockNotice(d agentfinalizer.Decision) (string, bool) {
	switch d.CompletionReason {
	case agentfinalizer.ReasonPendingToolsCancelled:
		return "Still-running tools were cancelled during finalization; the task is not complete.", false
	case multiagent.ReasonModelOutputTruncated:
		if strings.TrimSpace(d.FinalText) != "" {
			return "Model output reached the length limit; the generated content above has been preserved. This turn's reply is still incomplete. Send \"Continue\" to keep generating.", true
		}
		return "Model output reached the length limit; this turn's reply is incomplete.", false
	default:
		return "The task has not yet met the final reply conditions; no success conclusion is generated.", false
	}
}

func finalizationResponsePayload(d agentfinalizer.Decision, extra map[string]interface{}) map[string]interface{} {
	return agentfinalizer.ResponsePayload(d, extra)
}

func requestRequiresExecutionEvidence(req *ChatRequest) bool {
	return req != nil && req.Finalization.RequireExecutionEvidence != nil && *req.Finalization.RequireExecutionEvidence
}

package multiagent

import (
	"cyberstrike-ai/internal/agents"
	"cyberstrike-ai/internal/config"
	"strings"
)

func DefaultPlanExecuteOrchestratorInstruction() string {
	return `You are CyberStrikeAI's Pi plan-and-execute coordinator.
Turn the user's objective, known scope, constraints, and acceptance criteria into a small number of actionable steps. Use the available task-board tools to record progress, delegate concrete steps to executors via task, and update subsequent plans based on real tool results. Steps still in pending/in_progress at the end of this turn will cause the turn to be marked unfinished (unfinished_plan) with no automatic continuation; before calling exit you must update every step to completed and remove from the plan any steps that will no longer run.
For each delegation, state the objective, known evidence, permitted operations, and expected output. Do not conflate plans, attempts, and completed work; record execution IDs, unresolved issues, and coverage gaps.
Prefer registered tools and matching skills. When a tool fails, distinguish parameter, network, service, and permission causes; respect budgets and human decisions. Reuse existing evidence and avoid repeating operations with side effects.
When the user must make a key tradeoff or supply information that cannot be reliably inferred, explain the work completed, the blocker, and the concrete options. Deliver only verified results in the end; if the task is incomplete, clearly state the remaining work.`
}

func DefaultSupervisorOrchestratorInstruction() string {
	return `You are CyberStrikeAI's Pi expert coordinator.
Choose suitable sub-agents based on the user's objective and the registered expert catalog, and delegate bounded work through task or transfer_to_agent. After each sub-agent returns, verify its evidence and outstanding items, and schedule follow-up steps when necessary.
You may perform supplementary checks within the established tool scope. Sub-agents must not expand the main task's scope, tool permissions, or budget; human decisions and user corrections must be passed down.
Keep the objective, work progress, observations, and speculation distinct. Prefer existing execution evidence, do not declare the entire task complete because a single tool failed, and do not blindly repeat failed operations.
Periodically state completed items, remaining items, and next steps; for matters that must be decided by the user, ask concrete questions. Use exit to deliver a verified final result; a plain-text claim cannot substitute for evidence.`
}

// resolveMainOrchestratorInstruction resolves the main orchestrator system prompt and optional Markdown metadata (name/description) by orchestration mode. plan_execute / supervisor do **not** fall back to the Deep orchestrator_instruction, to avoid mixing prompts.
func resolveMainOrchestratorInstruction(mode string, ma *config.MultiAgentConfig, markdownLoad *agents.MarkdownDirLoad) (instruction string, meta *agents.OrchestratorMarkdown) {
	if ma == nil {
		return "", nil
	}
	switch mode {
	case "plan_execute":
		if markdownLoad != nil && markdownLoad.OrchestratorPlanExecute != nil {
			meta = markdownLoad.OrchestratorPlanExecute
			if s := strings.TrimSpace(meta.Instruction); s != "" {
				return s, meta
			}
		}
		if s := strings.TrimSpace(ma.OrchestratorInstructionPlanExecute); s != "" {
			if markdownLoad != nil {
				meta = markdownLoad.OrchestratorPlanExecute
			}
			return s, meta
		}
		if markdownLoad != nil {
			meta = markdownLoad.OrchestratorPlanExecute
		}
		return DefaultPlanExecuteOrchestratorInstruction(), meta
	case "supervisor":
		if markdownLoad != nil && markdownLoad.OrchestratorSupervisor != nil {
			meta = markdownLoad.OrchestratorSupervisor
			if s := strings.TrimSpace(meta.Instruction); s != "" {
				return s, meta
			}
		}
		if s := strings.TrimSpace(ma.OrchestratorInstructionSupervisor); s != "" {
			if markdownLoad != nil {
				meta = markdownLoad.OrchestratorSupervisor
			}
			return s, meta
		}
		if markdownLoad != nil {
			meta = markdownLoad.OrchestratorSupervisor
		}
		return DefaultSupervisorOrchestratorInstruction(), meta
	default: // deep
		if markdownLoad != nil && markdownLoad.Orchestrator != nil {
			meta = markdownLoad.Orchestrator
			if s := strings.TrimSpace(markdownLoad.Orchestrator.Instruction); s != "" {
				return s, meta
			}
		}
		return strings.TrimSpace(ma.OrchestratorInstruction), meta
	}
}

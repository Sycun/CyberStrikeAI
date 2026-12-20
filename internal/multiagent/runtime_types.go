package multiagent

import "cyberstrike-ai/internal/agentruntime"

const (
	ReasonModelOutputTruncated   = "model_output_truncated"
	ReasonUnfinishedPlan         = "unfinished_plan"
	ReasonIterationLimit         = "iteration_limit"
	ReasonPlanningIterationLimit = "planning_iteration_limit"
)

type PlanStep struct {
	ID      string `json:"id"`
	Subject string `json:"subject"`
	Status  string `json:"status"`
}

type RunResult struct {
	RuntimeStatus           string // immutable runtime outcome; delivery finalization may update Status separately
	RuntimeCompletionReason string
	UnfinishedPlanSteps     []PlanStep
	Response                string
	MCPExecutionIDs         []string
	LastAgentTraceInput     string // serialized message list (JSON): written by both the native loop and Agent, used to restore context for resume, attack chain, and similar flows
	LastAgentTraceOutput    string // assistant-facing display text for this turn (summary or final reply)
	Finalized               bool
	Status                  string
	CompletionReason        string
	EvidenceVerified        bool
	EvidenceRefs            []string
	PendingExecutionIDs     []string
	MissingChecks           []string
	Usage                   *agentruntime.ToolUsage
}

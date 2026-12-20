package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"cyberstrike-ai/internal/agentruntime"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/deepassessment"
	"cyberstrike-ai/internal/multiagent"
	"cyberstrike-ai/internal/project"
	"github.com/google/uuid"
)

func (r *deepAssessmentRuntime) declaredTargetNames(t *deepassessment.Task) []string {
	var out []string
	seen := map[string]bool{}
	for _, hit := range r.h.declaredAssessmentHits(t) {
		name := hit.Domain
		if name == "" {
			name = hit.IP
		}
		if name != "" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

func (r *deepAssessmentRuntime) Decompose(ctx context.Context, t *deepassessment.Task) (string, error) {
	if _, err := r.principal(t); err != nil {
		return "", err
	}
	cfg, err := r.configuration(t)
	if err != nil {
		return "", err
	}
	targets := r.declaredTargetNames(t)
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if abort := decompositionAbortErr(ctx, nil); abort != nil {
			return "", abort
		}
		question, called, runErr := r.runDecomposeOnce(ctx, cfg, t, targets)
		if runErr == nil && called {
			return question, nil
		}
		if abort := decompositionAbortErr(ctx, runErr); abort != nil {
			return "", abort
		}
		if runErr != nil && errors.Is(runErr, deepassessment.ErrRetryable) {
			return "", runErr
		}
		if runErr != nil {
			lastErr = runErr
		} else {
			lastErr = fmt.Errorf("set_goals structured tool was not called")
		}
	}
	// A canceled decompose must not be recorded as a successful fallback. The
	// process is stopping or the call was aborted; skipping goal creation here
	// would drop the risk-class gate and run the same decompose again on resume.
	if abort := decompositionAbortErr(ctx, lastErr); abort != nil {
		return "", abort
	}
	// Graceful fallback: when the user already wrote a concrete objective, keep
	// the raw objective/criteria and proceed to planning without blocking the task.
	if strings.TrimSpace(t.Objective) != "" {
		_ = r.h.deepAssessments.Store.Change(t.ID, "", "goals_fallback",
			"Goal decomposition did not return a structured tool call; keeping the original objective and proceeding directly to planning (automatic required-risk-class gating disabled): "+deepassessment.Clip(lastErr.Error(), 300),
			func(*deepassessment.Task) error { return nil })
		return "", nil
	}
	return "Please provide a clear, verifiable assessment objective and scope before continuing.", nil
}

// decompositionAbortErr reports that this attempt was canceled. Cancellation is
// not a model failure and must not fall through to the no-goals fallback.
func decompositionAbortErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

func (r *deepAssessmentRuntime) runDecomposeOnce(ctx context.Context, cfg anyConfig, t *deepassessment.Task, targets []string) (string, bool, error) {
	candidates, err := r.candidateConfigurations(t)
	if err != nil {
		return "", false, err
	}
	_ = cfg

	var goalsSaved bool
	var questionOut string
	defs := []agentruntime.Tool{
		{
			Name:        "set_constraints",
			Description: "Extract the allow/deny operation boundaries explicitly declared by the user in the objective or supplementary restrictions (optional; do not call when there is no explicit boundary, and never invent one).",
			Exposure:    "direct",
			Parameters: assessmentObject(map[string]any{
				"constraints": map[string]any{
					"type": "array",
					"items": assessmentObject(map[string]any{
						"id":   assessmentString(),
						"kind": map[string]any{"type": "string", "enum": []string{"allow", "deny"}},
						"text": assessmentString(),
					}, "kind", "text"),
				},
			}, "constraints"),
		},
		{
			Name:        "set_goals",
			Description: "Submit final deliverable subgoals that can be independently verified (do not write intermediate steps such as information gathering, port scanning, or enumeration as subgoals). Set question when the objective is completely missing or severely ambiguous.",
			Exposure:    "direct",
			Parameters: assessmentObject(map[string]any{
				"goals": map[string]any{
					"type": "array",
					"items": assessmentObject(map[string]any{
						"id":         assessmentString(),
						"text":       assessmentString(),
						"risk_class": assessmentString(),
					}, "text"),
				},
				"question": assessmentString(),
			}),
		},
	}

	execute := func(_ context.Context, call agentruntime.ToolCall) (agentruntime.ToolResult, error) {
		if _, err := r.principal(t); err != nil {
			return agentruntime.ToolResult{}, err
		}
		raw, err := json.Marshal(call.Arguments)
		if err != nil {
			return agentruntime.ToolResult{}, err
		}
		switch call.Name {
		case "set_constraints":
			var input struct {
				Constraints []struct {
					ID   string `json:"id"`
					Kind string `json:"kind"`
					Text string `json:"text"`
				} `json:"constraints"`
			}
			if err := decodeDeepAssessmentJSON(string(raw), &input); err != nil {
				return agentruntime.ToolResult{}, err
			}
			items := make([]deepassessment.AssessmentConstraint, 0, len(input.Constraints))
			for _, item := range input.Constraints {
				items = append(items, deepassessment.AssessmentConstraint{ID: item.ID, Kind: item.Kind, Text: item.Text, Origin: "goals"})
			}
			if err := r.h.deepAssessments.Store.SaveConstraints(t.ID, "goals", items, targets); err != nil {
				return agentruntime.ToolResult{}, err
			}
			return agentruntime.ToolResult{Content: "Constraints saved.", StructuredContent: call.Arguments}, nil
		case "set_goals":
			var input struct {
				Goals []struct {
					ID        string `json:"id"`
					Text      string `json:"text"`
					RiskClass string `json:"risk_class"`
				} `json:"goals"`
				Question string `json:"question"`
			}
			if err := decodeDeepAssessmentJSON(string(raw), &input); err != nil {
				return agentruntime.ToolResult{}, err
			}
			q := strings.TrimSpace(input.Question)
			if q != "" && len(input.Goals) == 0 {
				questionOut = deepassessment.Clip(q, 4000)
				goalsSaved = true
				return agentruntime.ToolResult{Content: "Clarification requested.", Terminate: true}, nil
			}
			items := make([]deepassessment.AssessmentGoal, 0, len(input.Goals))
			for _, g := range input.Goals {
				items = append(items, deepassessment.AssessmentGoal{ID: g.ID, Text: g.Text, RiskClass: g.RiskClass})
			}
			if err := r.h.deepAssessments.Store.SaveGoals(t.ID, items); err != nil {
				return agentruntime.ToolResult{}, err
			}
			goalsSaved = true
			return agentruntime.ToolResult{Content: "Goals saved.", StructuredContent: call.Arguments, Terminate: true}, nil
		default:
			return agentruntime.ToolResult{}, fmt.Errorf("unknown tool: %s", call.Name)
		}
	}

	instruction := `You are a decomposer of objectives and operation boundaries for authorized security deep assessments. Identify only the final deliverable outcomes to verify and the user's explicit rules; do not plan probing steps.
1. If the user explicitly states allowed/forbidden operations in "Objective" or "Supplementary restrictions and exclusions" (for example "no password brute force", "test port 443 only", "exclude the payment API"), first call set_constraints to record them (kind is allow or deny); replace references such as "the current target/site/this site" with concrete target hosts; never invent restrictions the user did not mention; skip set_constraints when there are no explicit operation restrictions.
2. Call set_goals to submit final independently verifiable deliverable subgoals:
   - Never write intermediate processes such as "information gathering, asset discovery, port scanning, directory enumeration" as subgoals;
   - If a clear risk category applies, label the standard identifier or category in risk_class (e.g. CWE-89, WSTG-ATHZ-02, idor, sqli); composite/business-logic goals may leave it empty;
   - Do not rewrite or expand objectives the user did not state.`
	scopeText := t.EffectiveScope()
	if scopeText == "" {
		scopeText = "None (no additional restrictions or exclusions declared)"
	}
	contextBlock := fmt.Sprintf("Objective:\n%s\n\nSupplementary restrictions and exclusions:\n%s\n\nOriginal acceptance criteria (keep unchanged):\n%s\n\nIdentified target hosts: %s",
		t.Objective, scopeText, t.Criteria, strings.Join(targets, ", "))
	if strings.TrimSpace(t.ProjectID) != "" && r.h != nil && r.h.db != nil {
		if proj, projErr := r.h.db.GetProject(t.ProjectID); projErr == nil && proj != nil && proj.Status != database.ProjectStatusArchived {
			if projScope := strings.TrimSpace(project.BuildScopeBlock(proj)); projScope != "" {
				contextBlock += "\n\n" + projScope
			}
		}
	}
	if requirement := deepassessment.LanguageRequirement(t.Language); requirement != "" {
		contextBlock = requirement + "\n\n" + contextBlock
	}

	var metricsErr error
	var res *agentruntime.Result
	for idx, cand := range candidates {
		goalsSaved = false
		questionOut = ""
		metricsErr = nil
		candCtx, candCancel := context.WithCancel(multiagent.WithControlLimits(ctx, multiagent.ControlLimits{
			IdleTimeout:    3 * time.Minute,
			MaxDuration:    10 * time.Minute,
			SegmentSeconds: 240,
			WrapupTurns:    2,
		}))
		res, err = multiagent.RunNativeControl(candCtx, cand.cfg, t.ID+"/goals/"+uuid.NewString(),
			instruction+"\nYou must finish by calling set_goals; do not output plain text directly.",
			agentruntime.NativeWorkflow{Context: contextBlock, CompletionTool: "set_goals"}, defs, execute, func(e agentruntime.Event) {
				if e.Type == "session_metrics" {
					var data map[string]any
					if json.Unmarshal(e.Data, &data) == nil {
						if x := r.h.deepAssessments.Store.RecordMetrics(t.ID, "goals", data); x != nil {
							metricsErr = x
							candCancel()
						}
					}
				}
			})
		candCancel()
		if metricsErr != nil {
			return "", false, metricsErr
		}
		resErr, resResp := "", ""
		if res != nil {
			resErr, resResp = res.Error, res.Response
		}
		cause := assessmentCandidateFailureCause(err, resErr, resResp, goalsSaved)
		if cause != nil && idx+1 < len(candidates) && shouldFailoverAssessmentCandidate(cause) && ctx.Err() == nil {
			r.recordFailoverEvent(t.ID, "goals", cand.channel, candidates[idx+1].channel, cause)
			continue
		}
		break
	}
	if err != nil {
		return "", false, assessmentRuntimeError(err)
	}
	if res != nil && res.Error != "" && !goalsSaved {
		return "", false, assessmentRuntimeError(errors.New(res.Error))
	}
	return questionOut, goalsSaved, nil
}

type anyConfig = any

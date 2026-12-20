package handler

import (
	"path/filepath"
	"strings"
	"testing"

	"cyberstrike-ai/internal/agentfinalizer"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/multiagent"

	"go.uber.org/zap"
)

func TestUnfinishedPlanPreservesDraftAndStepDetails(t *testing.T) {
	db, err := database.NewDB(filepath.Join(t.TempDir(), "chat.db"), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	conversation, err := db.CreateConversation("Draft notes", database.ConversationCreateMeta{})
	if err != nil {
		t.Fatal(err)
	}
	message, err := db.AddMessage(conversation.ID, "assistant", "Processing...", nil)
	if err != nil {
		t.Fatal(err)
	}
	const draft = "This is the organized **draft notes**."
	result := &multiagent.RunResult{
		Response:                draft,
		RuntimeStatus:           agentfinalizer.StatusBlocked,
		RuntimeCompletionReason: multiagent.ReasonUnfinishedPlan,
		UnfinishedPlanSteps: []multiagent.PlanStep{
			{ID: "1", Subject: "Verify numbers", Status: "in_progress"},
			{ID: "2", Subject: "Proofread [title]\nand summary", Status: "pending"},
		},
	}
	h := &AgentHandler{db: db}
	decision := h.finalizeAgentRunForDelivery(conversation.ID, message.ID, "single", result, nil, "")
	if decision.Status != agentfinalizer.StatusBlocked || decision.Finalized || decision.Finalizable || decision.EvidenceVerified {
		t.Fatalf("a draft must not be promoted to a completed result: %+v", decision)
	}
	reply := finalizationBlockedMessage(decision)
	for _, want := range []string{"This turn's task is not complete", "in progress · Verify numbers", "pending · Proofread \\[title\\] and summary", "partial result", draft} {
		if !strings.Contains(reply, want) {
			t.Fatalf("reply is missing %q: %q", want, reply)
		}
	}
	if strings.Contains(reply, "agent run status is blocked") {
		t.Fatalf("reply contains a redundant internal status: %q", reply)
	}
	payload := finalizationResponsePayload(decision, nil)
	steps, ok := payload["unfinishedPlanSteps"].([]multiagent.PlanStep)
	if !ok || len(steps) != 2 || steps[1] != result.UnfinishedPlanSteps[1] {
		t.Fatalf("response metadata lost unfinished steps: %+v", payload)
	}
	var saved string
	if err := db.QueryRow("SELECT content FROM messages WHERE id = ?", message.ID).Scan(&saved); err != nil {
		t.Fatal(err)
	}
	if saved != reply {
		t.Fatalf("reloading chat should show the same reply, got %q", saved)
	}
	details, err := db.GetProcessDetails(message.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(details) != 1 || details[0].EventType != "finalization_check" ||
		!strings.Contains(details[0].Message, "Verify numbers") || strings.Contains(details[0].Message, draft) {
		t.Fatalf("expected a concise finalization check, got %+v", details)
	}
}

func TestUnfinishedPlanWithoutDraftShowsOnlyNotice(t *testing.T) {
	for _, response := range []string{"", "(Pi session completed, but no assistant text was captured.)"} {
		result := &multiagent.RunResult{
			Response:                response,
			RuntimeStatus:           agentfinalizer.StatusBlocked,
			RuntimeCompletionReason: multiagent.ReasonUnfinishedPlan,
		}
		reply := finalizationBlockedMessage(agentfinalizer.FromRunResult(nil, result, agentfinalizer.Input{}))
		if reply != "This turn's task is not complete; the plan still has pending or in-progress steps." {
			t.Fatalf("expected only the notice, got %q", reply)
		}
	}
}

func TestIterationLimitPreservesDraftAndUnfinishedStepsWithoutRawBlockedCheck(t *testing.T) {
	for _, reason := range []string{multiagent.ReasonIterationLimit, multiagent.ReasonPlanningIterationLimit} {
		result := &multiagent.RunResult{
			Response:                "Confirmed that the entry service exposes port 8080.",
			RuntimeStatus:           agentfinalizer.StatusBlocked,
			RuntimeCompletionReason: reason,
			UnfinishedPlanSteps: []multiagent.PlanStep{
				{ID: "2", Subject: "Verify weak backend credentials", Status: "in_progress"},
			},
		}
		decision := agentfinalizer.FromRunResult(nil, result, agentfinalizer.Input{})
		if decision.Finalizable || decision.Status != agentfinalizer.StatusBlocked || decision.CompletionReason != reason {
			t.Fatalf("unexpected decision for %s: %+v", reason, decision)
		}
		reply := finalizationBlockedMessage(decision)
		for _, want := range []string{"Continue", "in progress · Verify weak backend credentials", "partial result", "Confirmed that the entry service exposes port 8080."} {
			if !strings.Contains(reply, want) {
				t.Fatalf("reason=%s reply missing %q: %q", reason, want, reply)
			}
		}
		if strings.Contains(reply, "agent run status is blocked") {
			t.Fatalf("reason=%s reply leaked raw internal check: %q", reason, reply)
		}
		checkMsg := finalizationCheckMessage(decision)
		if strings.Contains(checkMsg, "Confirmed that the entry service exposes port 8080.") || !strings.Contains(checkMsg, "Verify weak backend credentials") {
			t.Fatalf("reason=%s expected concise check message, got %q", reason, checkMsg)
		}
	}
}

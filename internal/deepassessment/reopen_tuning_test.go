package deepassessment

import (
	"testing"
	"time"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
)

func TestReopenCompletedTaskHotTuningAndNoYieldStopLoss(t *testing.T) {
	s, task := fixture(t)

	// 1. Hot-update runtime config up to concurrency 12, strict capability policy, proxy pool, and no-yield stop-loss.
	e := NewEngine(s, nil)
	conc := 12
	capPol := CapabilityPolicyStrict
	noYield := 10
	minSev := "high"
	proxyMode := "fixed"
	if err := e.UpdateRuntimeConfig(task.ID, task.Revision, RuntimeConfigUpdate{
		Concurrency:        &conc,
		HasFallbackModels:  true,
		FallbackModels:     []string{"backup-claude", "backup-gemini"},
		CapabilityPolicy:   &capPol,
		NoYieldMinutes:     &noYield,
		NoYieldMinSeverity: &minSev,
		ProxyMode:          &proxyMode,
		ProxyPolicy:        &config.ProxyConfig{URL: "http://127.0.0.1:8080"},
	}); err != nil {
		t.Fatalf("UpdateRuntimeConfig failed: %v", err)
	}
	updated, err := s.Get(task.ID)
	if err != nil || updated.Concurrency != 12 || updated.CapabilityPolicy != CapabilityPolicyStrict || len(updated.FallbackModels) != 2 || updated.ProxyMode != "fixed" {
		t.Fatalf("unexpected updated task: %+v, err=%v", updated, err)
	}

	// 2. Simulate a completed task with an existing step, then test ReopenTask.
	if err := s.Change(task.ID, "", "completed", "Done phase 1", func(cur *Task) error {
		cur.Steps = []Step{{ID: "s1", Title: "Initial recon", Instruction: "Check homepage", DependsOn: []string{}, Status: "completed", Summary: "200 OK"}}
		cur.Status = "completed"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	completedTask, _ := s.Get(task.ID)

	// Empty reopen on completed task must fail.
	if err := e.ReopenTask(task.ID, "owner", completedTask.Revision, ReopenInput{AutoStart: false}); err == nil {
		t.Fatal("expected reopening completed task without additions to fail")
	}

	// Reopen with appended criteria + injected step succeeds and preserves s1!
	if err := e.ReopenTask(task.ID, "owner", completedTask.Revision, ReopenInput{
		AppendCriteria: "Verify unauthorized access to admin endpoints",
		Guidance:       "New finding: /admin-v2 subpath",
		NewStep: &Step{
			ID:          "s2",
			Title:       "Test /admin-v2 authentication",
			Instruction: "Verify access control on /admin-v2",
			Priority:    10,
		},
		AutoStart: false,
	}); err != nil {
		t.Fatalf("ReopenTask failed: %v", err)
	}
	reopened, _ := s.Get(task.ID)
	if reopened.Status != "paused" || reopened.AcceptanceMode != AcceptanceModePerItem || len(reopened.Steps) != 2 || reopened.Steps[0].Status != "completed" || reopened.Steps[1].ID != "s2" {
		t.Fatalf("unexpected reopened state: %+v", reopened)
	}

	// 3. No-Yield Stop-Loss: simulate 15 minutes active runtime with 0 high+ findings -> stops as stopped_no_yield!
	past := time.Now().UTC().Add(-15 * time.Minute)
	if err := s.Change(task.ID, "", "started", "Running", func(cur *Task) error {
		cur.Status = "running"
		cur.RunStartedAt = &past
		cur.NoYieldMinutes = 10
		cur.NoYieldMinSeverity = "high"
		cur.NoYieldBaselineSeconds = 0
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	stopped, err := s.CheckAndApplyNoYieldStop(task.ID)
	if err != nil || !stopped {
		t.Fatalf("expected no-yield stop, got stopped=%t err=%v", stopped, err)
	}
	afterStop, _ := s.Get(task.ID)
	if afterStop.Status != "stopped_no_yield" {
		t.Fatalf("expected status stopped_no_yield, got %q", afterStop.Status)
	}

	// Now attach a high-severity finding and verify CheckAndApplyNoYieldStop does NOT stop!
	v, err := s.DB.CreateVulnerability(&database.Vulnerability{
		Title:    "Admin RCE",
		Severity: "high",
		Status:   "confirmed",
		Target:   "https://target.test/admin-v2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`INSERT INTO vulnerability_assessment_sources(vulnerability_id,assessment_id,assessment_name,step_id,step_title,conversation_id)
		VALUES(?,?,'Test','s2','Admin test','conv-2')`, v.ID, task.ID); err != nil {
		t.Fatal(err)
	}
	past2 := time.Now().UTC().Add(-20 * time.Minute)
	if err := s.Change(task.ID, "", "reopened", "Resume", func(cur *Task) error {
		cur.Status = "running"
		cur.RunStartedAt = &past2
		cur.NoYieldBaselineSeconds = cur.ActiveSeconds
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	stopped2, err := s.CheckAndApplyNoYieldStop(task.ID)
	if err != nil || stopped2 {
		t.Fatalf("expected high finding to satisfy yield check and prevent stop, got stopped=%t err=%v", stopped2, err)
	}
}

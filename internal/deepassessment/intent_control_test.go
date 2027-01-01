package deepassessment

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func retryControlOnConflict(t *testing.T, s *Store, taskID string, op func(revision int64) error) {
	t.Helper()
	var err error
	for attempt := 0; attempt < 20; attempt++ {
		current, getErr := s.Get(taskID)
		if getErr != nil {
			t.Fatal(getErr)
		}
		err = op(current.Revision)
		if !errors.Is(err, ErrConflict) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestIntentPauseAndResumeDoNotCancelSibling(t *testing.T) {
	s, task := fixture(t)
	s.Change(task.ID, "", "seed", "", func(v *Task) error {
		v.Steps = []Step{{ID: "one", Status: "pending"}, {ID: "two", Status: "pending"}}
		return nil
	})
	var one, two atomic.Int32
	e := NewEngine(s, fakeRuntime{plan: func(context.Context, *Task) (Proposal, error) { return Proposal{}, nil }, run: func(ctx context.Context, _ *Task, st Step, _ func(string, string) error) (Outcome, error) {
		if st.ID == "one" {
			one.Add(1)
		} else {
			two.Add(1)
		}
		<-ctx.Done()
		return Outcome{}, ctx.Err()
	}})
	t.Cleanup(e.Close)
	current, _ := s.Get(task.ID)
	if err := e.Start(task.ID, task.OwnerID, current.Revision); err != nil {
		t.Fatal(err)
	}
	current = await(t, s, task.ID, func(v *Task) bool { return one.Load() == 1 && two.Load() == 1 })
	if err := e.ControlStep(task.ID, "one", "pause", "", 0, current.Revision); err != nil {
		t.Fatal(err)
	}
	current = await(t, s, task.ID, func(v *Task) bool { return v.Step("one").Status == "paused" && e.Live(task.ID).Workers == 1 })
	if current.Status != "running" || current.Step("two").Status != "running" || !current.Step("one").UserPaused {
		t.Fatal(current)
	}
	retryControlOnConflict(t, s, task.ID, func(rev int64) error {
		return e.ControlStep(task.ID, "two", "priority", "", 1, rev)
	})
	retryControlOnConflict(t, s, task.ID, func(rev int64) error {
		return e.ControlStep(task.ID, "one", "resume", "", 0, rev)
	})
	current = await(t, s, task.ID, func(v *Task) bool { return one.Load() == 2 })
	if two.Load() != 1 || current.Step("two").Priority != 1 {
		t.Fatal("sibling was restarted", current)
	}
	retryControlOnConflict(t, s, task.ID, func(rev int64) error {
		return e.Stop(task.ID, rev, false)
	})
	await(t, s, task.ID, func(v *Task) bool { return v.Status == "paused" })
}

func TestIntentPauseSurvivesTaskStartAndPlannerCannotRetireIt(t *testing.T) {
	s, task := fixture(t)
	s.Change(task.ID, "", "seed", "", func(v *Task) error {
		v.Steps = []Step{{ID: "held", Instruction: "held", Status: "pending"}, {ID: "other", Instruction: "other", Status: "pending"}}
		return nil
	})
	var held, other atomic.Int32
	e := NewEngine(s, fakeRuntime{plan: func(context.Context, *Task) (Proposal, error) { return Proposal{}, nil }, run: func(ctx context.Context, _ *Task, st Step, _ func(string, string) error) (Outcome, error) {
		if st.ID == "held" {
			held.Add(1)
		} else {
			other.Add(1)
		}
		<-ctx.Done()
		return Outcome{}, ctx.Err()
	}})
	t.Cleanup(e.Close)
	current, _ := s.Get(task.ID)
	if err := e.ControlStep(task.ID, "held", "pause", "", 0, current.Revision); err != nil {
		t.Fatal(err)
	}
	current, _ = s.Get(task.ID)
	if err := ApplyProposal(current, Proposal{Retire: []string{"held"}}); err == nil {
		t.Fatal("planner overrode a user-paused intent")
	}
	current, _ = s.Get(task.ID)
	if err := e.Start(task.ID, task.OwnerID, current.Revision); err != nil {
		t.Fatal(err)
	}
	current = await(t, s, task.ID, func(v *Task) bool { return other.Load() == 1 })
	if held.Load() != 0 || current.Step("held").Status != "paused" {
		t.Fatal(current)
	}
	e.Close()
	if err := s.Recover(); err != nil {
		t.Fatal(err)
	}
	current, _ = s.Get(task.ID)
	if current.Step("held").Status != "paused" {
		t.Fatal(current)
	}
}

func TestIntentResumeCannotUseAnotherExecutorsPendingRecovery(t *testing.T) {
	s, task := fixture(t)
	s.Change(task.ID, "", "seed", "", func(v *Task) error {
		v.Status = "waiting_progress"
		v.Steps = []Step{{ID: "held", Status: "paused", UserPaused: true}}
		return nil
	})
	e := NewEngine(s, fakeRuntime{})
	t.Cleanup(e.Close)
	current, _ := s.Get(task.ID)
	for _, action := range []string{"resume", "guidance"} {
		if err := e.ControlStepAs(task.ID, "held", action, "direction", 100, current.Revision, "different-executor"); err == nil {
			t.Fatal("other executor controlled active recovery", action)
		}
	}
	current, _ = s.Get(task.ID)
	if !current.Step("held").UserPaused || len(current.Step("held").Guidance) > 0 {
		t.Fatal(current)
	}
}

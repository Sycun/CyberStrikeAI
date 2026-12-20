package deepassessment

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

type LivePhase struct {
	Active    bool `json:"active"`
	Planning  bool `json:"planning"`
	Reviewing bool `json:"reviewing"`
	Workers   int  `json:"workers"`
}

func (e *Engine) setPhase(task, phase string, value bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.phases[task]
	if phase == "planning" {
		p.Planning = value
	} else {
		p.Reviewing = value
	}
	e.phases[task] = p
}
func (e *Engine) Live(task string) LivePhase {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.phases[task]
	_, p.Active = e.active[task]
	p.Workers = len(e.workers[task])
	return p
}

// WithIdleGuard holds Engine and Store locks in the canonical Delete order so
// cascading project deletion can atomically verify that no assessment in scope
// has an active scheduler/worker goroutine while committing database changes.
func (e *Engine) WithIdleGuard(fn func(isActive func(taskID string) bool) error) error {
	if e == nil {
		return fn(nil)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.Store != nil {
		e.Store.mu.Lock()
		defer e.Store.mu.Unlock()
	}
	return fn(func(taskID string) bool {
		_, ok := e.active[taskID]
		return ok
	})
}

// User control is persisted before cancellation. A step pause neither cancels
// another worker nor changes the task's manual pause latch.
func (e *Engine) ControlStep(task, step, action, message string, priority int, revision int64) error {
	return e.ControlStepAs(task, step, action, message, priority, revision, "")
}
func (e *Engine) ControlStepAs(task, step, action, message string, priority int, revision int64, actor string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	cancel := e.workers[task][step]
	kind := "intent_" + action
	err := e.Store.Change(task, step, kind, message, func(t *Task) error {
		if t.Archived || t.Status == "completed" || t.Status == "cancelled" || Active(t.Status) && t.Status != "running" {
			return ErrConflict
		}
		automatic := Active(t.Status) || t.Status == "recovering" || t.Status == "waiting_retry" || t.Status == "waiting_progress"
		if actor != "" && (action == "resume" || action == "guidance" || action == "unblock" || action == "retire") && automatic && t.ExecutorID != actor {
			return fmt.Errorf("pause the assessment before continuing with the current account to control intents")
		}
		if revision > t.Revision || (action != "pause" && action != "guidance" && revision != t.Revision) {
			return ErrConflict
		}
		st := t.Step(step)
		if st == nil {
			return fmt.Errorf("unknown intent")
		}
		if st.Status == "completed" || st.Status == "retired" {
			return fmt.Errorf("intent has already finished")
		}
		switch action {
		case "pause":
			if st.Status == "uncertain" || st.Status == "cleanup_unconfirmed" {
				return fmt.Errorf("reconcile the original execution result first")
			}
			if st.Status == "running" && cancel == nil {
				return fmt.Errorf("the execution session state changed; refresh and retry")
			}
			st.UserPaused = true
			if st.Status == "running" || st.Status == "pausing" {
				st.Status = "pausing"
			} else {
				st.Status = "paused"
			}
		case "resume":
			if st.Status != "paused" || cancel != nil {
				return fmt.Errorf("wait for this intent to finish pausing before resuming")
			}
			st.UserPaused = false
			st.Status = "pending"
		case "priority":
			if priority < 1 || priority > 1000 {
				return fmt.Errorf("priority must be between 1 and 1000")
			}
			st.Priority = priority
		case "guidance":
			note := strings.TrimSpace(message)
			if note == "" || utf8.RuneCountInString(note) > 8000 {
				return fmt.Errorf("intent guidance is empty or too long")
			}
			st.Guidance = append(st.Guidance, note)
		case "unblock":
			if st.Status != "pending" || st.UserPaused {
				return fmt.Errorf("only unpaused pending intents can clear blocked prerequisites")
			}
			kept := make([]string, 0, len(st.DependsOn))
			var removed []string
			for _, depID := range st.DependsOn {
				p := t.Step(depID)
				if p == nil || isDirectlyDeadlockedStatus(p.Status) {
					removed = append(removed, depID)
					continue
				}
				kept = append(kept, depID)
			}
			if len(removed) == 0 {
				if _, dead := t.UnmetDependencies(*st); dead {
					return fmt.Errorf("this intent is indirectly blocked by an upstream pending intent; clear the upstream intent's blocked prerequisites first or use \"Resolve blocks\"")
				}
				return fmt.Errorf("this intent has no directly blocked, failed, or retired prerequisite dependencies")
			}
			st.DependsOn = kept
			if strings.TrimSpace(message) == "" {
				t.Summary = fmt.Sprintf("Cleared blocked prerequisite dependencies for intent %s (%s).", st.ID, strings.Join(removed, ", "))
			}
		case "retire":
			if st.UserPaused || cancel != nil || (st.Status != "blocked" && st.Status != "failed" && st.Status != "interrupted" && st.Status != "pending") {
				return fmt.Errorf("the current intent status does not support retiring it directly")
			}
			st.Status = "retired"
			var detachedFrom []string
			for i := range t.Steps {
				other := &t.Steps[i]
				if other.Status != "pending" || len(other.DependsOn) == 0 {
					continue
				}
				filtered := make([]string, 0, len(other.DependsOn))
				changed := false
				for _, depID := range other.DependsOn {
					if depID == st.ID {
						changed = true
						continue
					}
					filtered = append(filtered, depID)
				}
				if changed {
					other.DependsOn = filtered
					detachedFrom = append(detachedFrom, other.ID)
				}
			}
			if len(detachedFrom) > 0 {
				t.Summary = fmt.Sprintf("Retired intent %s and removed it from the prerequisites of downstream pending intents (%s).", st.ID, strings.Join(detachedFrom, ", "))
			} else {
				t.Summary = fmt.Sprintf("Retired intent %s.", st.ID)
			}
		default:
			return fmt.Errorf("unknown intent action")
		}
		return nil
	})
	if err == nil && action == "pause" && cancel != nil {
		cancel()
	}
	return err
}

// ResolveDeadlock retires blocked/failed/interrupted branches and detaches dead
// prerequisites from pending steps in one atomic revision, optionally resuming execution.
func (e *Engine) ResolveDeadlock(id, actor string, revision int64, autoStart bool) ([]string, []string, error) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil, nil, fmt.Errorf("task service is shutting down")
	}
	if _, active := e.active[id]; active {
		e.mu.Unlock()
		return nil, nil, ErrBusy
	}
	e.mu.Unlock()

	var rebound, retired []string
	var targetRev int64
	var canResume bool
	err := e.Store.Change(id, "", "intent_unblocked", "Resolve prerequisite deadlock and clear blocked branches.", func(t *Task) error {
		if t.Archived || Active(t.Status) || t.Status == "completed" || t.Status == "cancelled" {
			return ErrConflict
		}
		if revision > 0 && t.Revision != revision {
			return ErrConflict
		}
		rebound = nil
		retired = nil
		for i := range t.Steps {
			st := &t.Steps[i]
			if !st.UserPaused && (st.Status == "blocked" || st.Status == "failed" || st.Status == "interrupted") {
				st.Status = "retired"
				retired = append(retired, st.ID)
			}
		}
		for i := range t.Steps {
			st := &t.Steps[i]
			if st.Status != "pending" || st.UserPaused || len(st.DependsOn) == 0 {
				continue
			}
			kept := make([]string, 0, len(st.DependsOn))
			changed := false
			for _, depID := range st.DependsOn {
				p := t.Step(depID)
				if p == nil || isDirectlyDeadlockedStatus(p.Status) {
					changed = true
					continue
				}
				kept = append(kept, depID)
			}
			if changed {
				st.DependsOn = kept
				rebound = append(rebound, st.ID)
			}
		}
		if len(rebound) == 0 && len(retired) == 0 {
			return fmt.Errorf("no prerequisite deadlock or blocked intents can be resolved automatically")
		}
		var parts []string
		if len(rebound) > 0 {
			parts = append(parts, fmt.Sprintf("Cleared blocked prerequisites for pending intent %s", formatIDPreview(rebound, 4)))
		}
		if len(retired) > 0 {
			parts = append(parts, fmt.Sprintf("Retired %d blocked/failed intents (%s; existing evidence and receipts preserved)", len(retired), formatIDPreview(retired, 4)))
		}
		t.Summary = strings.Join(parts, "; ") + "."
		if actor != "" {
			t.ExecutorID = actor
		}
		targetRev = t.Revision + 1
		canResume = t.Question == "" && t.Status != "waiting_input" && t.Status != "needs_review"
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if autoStart && canResume {
		if isStoppedStatusStatus, getErr := e.Store.Get(id); getErr == nil && isStoppedStatus(isStoppedStatusStatus.Status) {
			if startErr := e.ContinueStopped(id, actor, targetRev); startErr != nil && !errors.Is(startErr, ErrBusy) && !errors.Is(startErr, ErrConflict) {
				return rebound, retired, startErr
			}
			return rebound, retired, nil
		}
		if startErr := e.Start(id, actor, targetRev); startErr != nil && !errors.Is(startErr, ErrBusy) && !errors.Is(startErr, ErrConflict) {
			return rebound, retired, startErr
		}
	}
	return rebound, retired, nil
}

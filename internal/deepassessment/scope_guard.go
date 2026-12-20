package deepassessment

import (
	"fmt"
	"strings"

	"cyberstrike-ai/internal/project"
)

type ExclusionGuard struct {
	inner *project.TargetScopeGuard
}

type ExclusionViolation struct {
	Matched string `json:"matched"`
	Rule    string `json:"rule"`
}

func (v *ExclusionViolation) Error() string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf("Target scope hard gate blocked: %q matched an exclusion for this assessment (%s)", v.Matched, v.Rule)
}

// BuildExclusionGuard compiles all out-of-scope rules from task objective/scope exclusions,
// project exclude list, and decomposed deny constraints, delegating matching to the shared project.TargetScopeGuard.
func BuildExclusionGuard(t *Task, denyConstraints []AssessmentConstraint, projectExcludeText string) *ExclusionGuard {
	inner := project.NewTargetScopeGuard()

	if t != nil {
		for _, seed := range ExcludedTargets(t.Objective, t.Scope) {
			inner.AddExcludeSeed(seed)
		}
		// Also extract CIDRs/wildcards explicitly mentioned in supplementary Scope exclusion lines.
		for _, line := range strings.Split(t.Scope, "\n") {
			lower := strings.ToLower(line)
			if strings.Contains(lower, "排除") || strings.Contains(lower, "禁止") || strings.Contains(lower, "不得") ||
				strings.Contains(lower, "exclud") || strings.Contains(lower, "out of scope") || strings.Contains(lower, "deny") || strings.Contains(lower, "forbid") {
				inner.AddExcludeText(line)
			}
		}
	}
	inner.AddExcludeText(projectExcludeText)
	for _, c := range denyConstraints {
		if strings.EqualFold(c.Kind, "deny") {
			inner.AddExcludeText(c.Text)
		}
	}
	return &ExclusionGuard{inner: inner}
}

func (g *ExclusionGuard) Empty() bool {
	return g == nil || g.inner.Empty()
}

func wrapExclusionViolation(v *project.ScopeViolation) *ExclusionViolation {
	if v == nil {
		return nil
	}
	return &ExclusionViolation{Matched: v.Matched, Rule: v.Rule}
}

func (g *ExclusionGuard) CheckHostOrIP(candidate string) *ExclusionViolation {
	if g.Empty() {
		return nil
	}
	return wrapExclusionViolation(g.inner.CheckHostOrIP(candidate))
}

func (g *ExclusionGuard) CheckText(text string) *ExclusionViolation {
	if g.Empty() {
		return nil
	}
	return wrapExclusionViolation(g.inner.CheckTextWithMode(text, project.ScopeCheckExcludeOnly))
}

func (g *ExclusionGuard) CheckValue(val any) *ExclusionViolation {
	if g.Empty() {
		return nil
	}
	return wrapExclusionViolation(g.inner.CheckValueWithMode(val, project.ScopeCheckExcludeOnly))
}

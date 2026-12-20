package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"cyberstrike-ai/internal/agentruntime"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/deepassessment"
	"cyberstrike-ai/internal/multiagent"
	"cyberstrike-ai/internal/promptguard"
	"cyberstrike-ai/internal/security"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

var consolidateCooldown sync.Map // taskID -> time.Time

func (h *AgentHandler) DeepAssessmentVulnerabilityCases(c *gin.Context) {
	if !security.SessionHasPermission(c, "vulnerability:read") {
		c.JSON(http.StatusForbidden, gin.H{"error": "Missing vulnerability read permission"})
		return
	}
	id := c.Param("id")
	if _, err := h.deepAssessments.Store.Get(id); err != nil {
		deepAssessmentError(c, err)
		return
	}
	session, _ := security.CurrentSession(c)
	access := database.RBACListAccess{UserID: session.UserID, Scope: session.ScopeFor("vulnerability:read")}
	cases, err := h.db.ListAssessmentCases(id, access)
	if err != nil {
		deepAssessmentError(c, err)
		return
	}
	distinct, raw, err := h.db.CountDistinctAssessmentFindings(id, "", access)
	if err != nil {
		deepAssessmentError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"cases":          cases,
		"distinct_total": distinct,
		"raw_total":      raw,
	})
}

type caseReviewSubmission struct {
	Summary  string `json:"summary"`
	Verdicts []struct {
		FindingID         string `json:"finding_id"`
		Verdict           string `json:"verdict"` // merged | independent
		Reason            string `json:"reason"`
		RootCauseEvidence string `json:"root_cause_evidence"`
	} `json:"verdicts"`
}

func (h *AgentHandler) ConsolidateDeepAssessmentFindings(c *gin.Context) {
	if !deepAssessmentBody(c, nil) {
		return
	}
	session, ok := security.CurrentSession(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Please sign in first"})
		return
	}
	for _, perm := range []string{"assessments:write", "vulnerability:read", "vulnerability:write", "agent:execute"} {
		if !security.SessionHasPermission(c, perm) {
			c.JSON(http.StatusForbidden, gin.H{"error": "Missing permission: " + perm})
			return
		}
	}
	id := c.Param("id")
	task, err := h.deepAssessments.Store.Get(id)
	if err != nil {
		deepAssessmentError(c, err)
		return
	}
	if task.Archived {
		c.JSON(http.StatusConflict, gin.H{"error": "Restore the archived assessment before consolidating findings"})
		return
	}
	now := time.Now()
	if prev, loaded := consolidateCooldown.Load(id); loaded && now.Sub(prev.(time.Time)) < 15*time.Second {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Vulnerability consolidation was triggered too recently; try again later"})
		return
	}
	consolidateCooldown.Store(id, now)

	readAccess := database.RBACListAccess{UserID: session.UserID, Scope: session.ScopeFor("vulnerability:read")}
	writeAccess := database.RBACListAccess{UserID: session.UserID, Scope: session.ScopeFor("vulnerability:write")}
	findings, err := h.db.ListVulnerabilitiesForAccess(100, 0, database.VulnerabilityListFilter{AssessmentID: id}, readAccess)
	if err != nil {
		deepAssessmentError(c, err)
		return
	}
	var eligible []*database.Vulnerability
	for _, f := range findings {
		if f != nil && f.Status != "false_positive" && f.Status != "ignored" && !f.Archived {
			eligible = append(eligible, f)
		}
	}
	if len(eligible) < 2 {
		c.JSON(http.StatusOK, gin.H{
			"merged_cases":   0,
			"distinct_total": len(eligible),
			"raw_total":      len(eligible),
			"mode":           "noop",
			"summary":        "There are fewer than 2 active findings; nothing to consolidate.",
		})
		return
	}

	ctx := multiagent.WithControlLimits(c.Request.Context(), multiagent.ControlLimits{
		IdleTimeout:    2 * time.Minute,
		MaxDuration:    12 * time.Minute,
		SegmentSeconds: 360,
		WrapupTurns:    3,
	})

	mergedCount := 0
	mode := "heuristic_fingerprint"
	summary := ""

	if h.deepAssessmentRuntime != nil && h.deepAssessmentRuntime.snapshot != nil {
		if candidates, cfgErr := h.deepAssessmentRuntime.candidateConfigurations(task); cfgErr == nil && len(candidates) > 0 && (strings.TrimSpace(candidates[0].cfg.OpenAI.Model) != "" || strings.TrimSpace(candidates[0].cfg.OpenAI.BaseURL) != "") {
			aiMerged, aiSummary, aiErr := h.runAICaseConsolidation(ctx, candidates, task, eligible, session.UserID, readAccess, writeAccess)
			if aiErr == nil {
				mergedCount = aiMerged
				mode = "ai"
				summary = aiSummary
			} else if c.Request.Context().Err() != nil {
				deepAssessmentError(c, c.Request.Context().Err())
				return
			}
		}
	}

	if mode != "ai" {
		hMerged, hSummary, hErr := h.deterministicFingerprintConsolidate(id, eligible, session.UserID, writeAccess)
		if hErr != nil {
			deepAssessmentError(c, hErr)
			return
		}
		mergedCount = hMerged
		summary = hSummary
	}

	distinct, raw, _ := h.db.CountDistinctAssessmentFindings(id, "", readAccess)
	cases, _ := h.db.ListAssessmentCases(id, readAccess)
	if h.audit != nil {
		h.audit.RecordOK(c, "vulnerability", "consolidate_assessment_findings", "AI auto-consolidate same-root-cause assessment findings", "deep_assessment", id,
			gin.H{"mode": mode, "merged_cases": mergedCount, "distinct_total": distinct, "raw_total": raw})
	}
	c.JSON(http.StatusOK, gin.H{
		"mode":           mode,
		"merged_cases":   mergedCount,
		"distinct_total": distinct,
		"raw_total":      raw,
		"cases":          cases,
		"summary":        summary,
	})
}

func (h *AgentHandler) runAICaseConsolidation(
	ctx context.Context,
	candidates []assessmentCandidateConfig,
	t *deepassessment.Task,
	eligible []*database.Vulnerability,
	actor string,
	readAccess, writeAccess database.RBACListAccess,
) (int, string, error) {
	allowedIDs := map[string]bool{}
	var digestLines strings.Builder
	for _, f := range eligible {
		allowedIDs[f.ID] = true
		fmt.Fprintf(&digestLines, "- id=%s | severity=%s | type=%s | case_id=%s | target=%s | title=%s\n",
			f.ID, f.Severity, f.Type, f.CaseID, deepassessment.Clip(f.Target, 120), deepassessment.Clip(f.Title, 140))
	}

	env := promptguard.NewEnvelope()
	contextBlock := env.Intro() + "\n" + env.Wrap("assessment_findings", "Scope of same-root-cause findings to consolidate this time (merging is allowed only within this ID set; original records are preserved unmodified):\n"+digestLines.String())
	if requirement := deepassessment.LanguageRequirement(t.Language); requirement != "" {
		contextBlock = requirement + "\n\n" + contextBlock
	}

	completionTool := "complete_finding_case_review"
	defs := []agentruntime.Tool{
		{
			Name:        "search_finding_duplicates",
			Description: "Search candidate duplicate findings in this assessment ranked by root-cause similarity (strong/weak + hit_reasons), respecting split blocks.",
			Parameters:  assessmentObject(map[string]any{"finding_id": assessmentString()}, "finding_id"),
			Exposure:    "direct",
			Annotations: map[string]bool{"readOnlyHint": true},
		},
		{
			Name:        "get_finding_record",
			Description: "Read full details, reproduction steps and evidence of a finding in this assessment.",
			Parameters:  assessmentObject(map[string]any{"finding_id": assessmentString()}, "finding_id"),
			Exposure:    "direct",
			Annotations: map[string]bool{"readOnlyHint": true},
		},
		{
			Name:        "get_finding_case",
			Description: "Read an existing consolidated finding case and its current report_version and member_ids.",
			Parameters:  assessmentObject(map[string]any{"case_id": assessmentString()}, "case_id"),
			Exposure:    "direct",
			Annotations: map[string]bool{"readOnlyHint": true},
		},
		{
			Name:        "merge_finding_records",
			Description: "Directly merge 2..100 finding_ids that share the exact same underlying code/handler/missing-check root cause into a consolidated case.",
			Parameters:  assessmentObject(map[string]any{"finding_ids": assessmentStrings(), "title": assessmentString(), "reason": assessmentString()}, "finding_ids", "title", "reason"),
			Exposure:    "direct",
		},
		{
			Name:        "update_finding_case_report",
			Description: "Save or update the unified Markdown report for a consolidated case (requires overview, impact, preconditions, reproduction steps, PoC, root cause, and remediation).",
			Parameters:  assessmentObject(map[string]any{"case_id": assessmentString(), "version": map[string]any{"type": "integer", "minimum": 0}, "severity": map[string]any{"type": "string", "enum": []string{"critical", "high", "medium", "low", "info"}}, "severity_reason": assessmentString(), "report_markdown": assessmentString()}, "case_id", "version", "severity", "severity_reason", "report_markdown"),
			Exposure:    "direct",
		},
		{
			Name:        completionTool,
			Description: "Submit final consolidation verdicts (merged or independent) for every finding in scope.",
			Parameters: assessmentObject(map[string]any{
				"summary": assessmentString(),
				"verdicts": map[string]any{
					"type": "array",
					"items": assessmentObject(map[string]any{
						"finding_id":          assessmentString(),
						"verdict":             map[string]any{"type": "string", "enum": []string{"merged", "independent"}},
						"reason":              assessmentString(),
						"root_cause_evidence": assessmentString(),
					}, "finding_id", "verdict", "reason", "root_cause_evidence"),
				},
			}, "summary", "verdicts"),
			Exposure: "direct",
		},
	}

	var mergedCases int
	var submission caseReviewSubmission
	submitted := false

	execute := func(_ context.Context, call agentruntime.ToolCall) (agentruntime.ToolResult, error) {
		str := func(k string) string { s, _ := call.Arguments[k].(string); return strings.TrimSpace(s) }
		switch call.Name {
		case "search_finding_duplicates":
			fid := str("finding_id")
			if !allowedIDs[fid] {
				return agentruntime.ToolResult{}, fmt.Errorf("finding_id %q is outside this consolidation scope", fid)
			}
			cands, err := h.db.SearchDuplicateCandidates(t.ID, fid, readAccess)
			if err != nil {
				return agentruntime.ToolResult{}, err
			}
			b, _ := json.Marshal(map[string]any{"candidates": cands})
			return agentruntime.ToolResult{Content: string(b)}, nil
		case "get_finding_record":
			fid := str("finding_id")
			if !allowedIDs[fid] {
				return agentruntime.ToolResult{}, fmt.Errorf("finding_id %q is outside this consolidation scope", fid)
			}
			v, err := h.db.GetVulnerability(fid)
			if err != nil {
				return agentruntime.ToolResult{}, err
			}
			b, _ := json.Marshal(v)
			return agentruntime.ToolResult{Content: string(b)}, nil
		case "get_finding_case":
			detail, err := h.db.GetVulnerabilityCase(str("case_id"), readAccess)
			if err != nil {
				return agentruntime.ToolResult{}, err
			}
			b, _ := json.Marshal(detail)
			return agentruntime.ToolResult{Content: string(b)}, nil
		case "merge_finding_records":
			ids := intentStringList(call.Arguments["finding_ids"])
			for _, id := range ids {
				if !allowedIDs[strings.TrimSpace(id)] {
					return agentruntime.ToolResult{}, fmt.Errorf("vulnerability %q is outside this consolidation scope", id)
				}
			}
			detail, err := h.db.ConsolidateVulnerabilityCase(t.ID, ids, str("title"), str("reason"), actor, false, writeAccess)
			if err != nil {
				return agentruntime.ToolResult{}, err
			}
			mergedCases++
			b, _ := json.Marshal(detail)
			return agentruntime.ToolResult{Content: string(b)}, nil
		case "update_finding_case_report":
			ver := intentInt(call.Arguments["version"])
			detail, err := h.db.UpdateVulnerabilityCaseReport(str("case_id"), ver, str("severity"), str("severity_reason"), str("report_markdown"), actor, writeAccess)
			if err != nil {
				return agentruntime.ToolResult{}, err
			}
			b, _ := json.Marshal(detail)
			return agentruntime.ToolResult{Content: string(b)}, nil
		case completionTool:
			raw, err := json.Marshal(call.Arguments)
			if err != nil {
				return agentruntime.ToolResult{}, err
			}
			if err := decodeDeepAssessmentJSON(string(raw), &submission); err != nil {
				return agentruntime.ToolResult{}, err
			}
			submitted = true
			return agentruntime.ToolResult{Content: "Finding consolidation completed.", StructuredContent: call.Arguments, Terminate: true}, nil
		default:
			return agentruntime.ToolResult{}, fmt.Errorf("unknown consolidation tool %s", call.Name)
		}
	}

	prompt := `You are the same-root-cause finding consolidator for a deep assessment (historical consolidation mode).
Guidelines:
1. Call get_finding_record and search_finding_duplicates for each finding in scope to inspect its record. Never modify the original individual reports, and do not probe targets again.
2. A shared vulnerability category, similar title, same domain, or identical severity is not sufficient to merge! Call merge_finding_records directly only when evidence clearly points to the same backend route/handler, the same vulnerable parameter, or the same missing security check (a shared root cause); records with different code paths or lacking shared-root-cause evidence must remain independent. Never force a merge of a combination that has an existing manual split block (blocked).
3. After merging creates or updates a case_id, call get_finding_case to confirm the current report_version, then call update_finding_case_report to write the complete unified report (including: overview, impact, preconditions, full reproduction steps, evidence and PoC, shared root-cause analysis, and unified remediation recommendations; assign severity based on verified impact).
4. Finally, you must call complete_finding_case_review to submit each finding's verdict (merged or independent), reason, root_cause_evidence, and an overall summary.`

	var res *agentruntime.Result
	var err error
	for idx, cand := range candidates {
		submitted = false
		candCtx, candCancel := context.WithCancel(ctx)
		res, err = multiagent.RunNativeControl(candCtx, cand.cfg, t.ID+"/consolidate/"+uuid.NewString(), prompt, agentruntime.NativeWorkflow{
			Context:        contextBlock,
			CompletionTool: completionTool,
		}, defs, execute, nil)
		candCancel()
		resErr, resResp := "", ""
		if res != nil {
			resErr, resResp = res.Error, res.Response
		}
		cause := assessmentCandidateFailureCause(err, resErr, resResp, submitted)
		if cause != nil && idx+1 < len(candidates) && shouldFailoverAssessmentCandidate(cause) && ctx.Err() == nil {
			h.deepAssessmentRuntime.recordFailoverEvent(t.ID, "consolidate", cand.channel, candidates[idx+1].channel, cause)
			continue
		}
		break
	}
	if err != nil {
		return mergedCases, "", err
	}
	if !submitted {
		return mergedCases, "", fmt.Errorf("consolidation session did not submit %s", completionTool)
	}
	return mergedCases, submission.Summary, nil
}

func (h *AgentHandler) deterministicFingerprintConsolidate(
	assessmentID string,
	eligible []*database.Vulnerability,
	actor string,
	writeAccess database.RBACListAccess,
) (int, string, error) {
	groups := map[string][]*database.Vulnerability{}
	var keys []string
	for _, f := range eligible {
		fp := strings.TrimSpace(f.Fingerprint)
		if fp == "" {
			fp = database.VulnerabilityFingerprint(f.Type, f.Target, f.Title+"\n"+f.Description+"\n"+f.Evidence, nil)
		}
		if fp == "" {
			continue
		}
		if _, exists := groups[fp]; !exists {
			keys = append(keys, fp)
		}
		groups[fp] = append(groups[fp], f)
	}
	mergedCases := 0
	for _, fp := range keys {
		members := groups[fp]
		if len(members) < 2 {
			continue
		}
		ids := make([]string, 0, len(members))
		allSameExistingCase := members[0].CaseID != ""
		highest := members[0].Severity
		for _, m := range members {
			ids = append(ids, m.ID)
			if m.CaseID != members[0].CaseID {
				allSameExistingCase = false
			}
			if severityOrderScore(m.Severity) > severityOrderScore(highest) {
				highest = m.Severity
			}
		}
		if allSameExistingCase {
			continue
		}
		title := members[0].Title
		reason := fmt.Sprintf("Fingerprint exactly matches the same vulnerability category, target asset, and normalized endpoint parameters (%s, %d reports)", fp, len(ids))
		detail, err := h.db.ConsolidateVulnerabilityCase(assessmentID, ids, title, reason, actor, false, writeAccess)
		if err != nil {
			// Respect split blocks or multi-case conflicts without aborting other groups.
			continue
		}
		unified := buildDeterministicCaseReport(detail, members, highest)
		_, _ = h.db.UpdateVulnerabilityCaseReport(detail.ID, detail.ReportVersion, highest, "Severity based on the highest verified impact of same-fingerprint confirmed instances", unified, actor, writeAccess)
		mergedCases++
	}
	return mergedCases, fmt.Sprintf("Same-fingerprint root-cause verification complete; %d independent vulnerability cases newly consolidated.", mergedCases), nil
}

func severityOrderScore(s string) int {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical":
		return 4
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	default:
		return 0
	}
}

func buildDeterministicCaseReport(c *database.VulnerabilityCaseDetail, members []*database.Vulnerability, sev string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Overview\n\nThis case consolidates %d vulnerability reports pointing to the same target endpoint and parameter root cause (case ID: `%s`).\n\n- **Unified severity**: `%s`\n- **Consolidation basis**: %s\n\n## Affected targets and member records\n\n", len(members), c.ID, sev, c.Reason)
	for i, m := range members {
		fmt.Fprintf(&b, "%d. `#%s` **%s** — Target: `%s` (original severity: `%s`, status: `%s`)\n", i+1, m.ID, m.Title, m.Target, m.Severity, m.Status)
	}
	first := members[0]
	if first.Preconditions != "" {
		fmt.Fprintf(&b, "\n## Preconditions\n\n%s\n", first.Preconditions)
	}
	if first.ReproSteps != "" {
		fmt.Fprintf(&b, "\n## Full reproduction steps\n\n%s\n", first.ReproSteps)
	}
	if first.Evidence != "" {
		fmt.Fprintf(&b, "\n## Key verification evidence\n\n```\n%s\n```\n", database.ClipString(first.Evidence, 4000))
	}
	if first.Impact != "" {
		fmt.Fprintf(&b, "\n## Impact and root-cause analysis\n\n%s\n", first.Impact)
	}
	if first.Recommendation != "" {
		fmt.Fprintf(&b, "\n## Unified remediation recommendations\n\n%s\n", first.Recommendation)
	}
	return b.String()
}

func mermaidSafeLabel(text string) string {
	s := strings.Join(strings.Fields(text), " ")
	s = strings.ReplaceAll(s, `"`, `'`)
	s = strings.ReplaceAll(s, "<", "‹")
	s = strings.ReplaceAll(s, ">", "›")
	return database.ClipString(s, 72)
}

func buildSingleVulnerabilityMarkdown(db *database.DB, v *database.Vulnerability, task *deepassessment.Task, readAccess database.RBACListAccess, includeHTTPEvidence bool) ([]byte, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "# #%s %s\n\n", v.ID, strings.ReplaceAll(v.Title, "\n", " "))
	fmt.Fprintf(&b, "- **Generated at**: `%s`\n", time.Now().UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "- **Severity**: `%s`\n", v.Severity)
	fmt.Fprintf(&b, "- **Current status**: `%s` (%s)\n", v.Status, assessmentReportLocales[deepassessment.LanguageEnglish].vulnerabilityDisposition(v.Status))
	if v.Type != "" {
		fmt.Fprintf(&b, "- **Vulnerability type**: `%s`\n", v.Type)
	}
	if v.Target != "" {
		fmt.Fprintf(&b, "- **Target address**: `%s`\n", v.Target)
	}
	if task != nil {
		fmt.Fprintf(&b, "- **Source deep assessment**: %s (`%s`)\n", task.Name, task.ID)
	}
	if v.AssessmentStepID != "" {
		fmt.Fprintf(&b, "- **Source exploration intent**: `%s` %s\n", v.AssessmentStepID, v.AssessmentStepTitle)
	}

	var caseDetail *database.VulnerabilityCaseDetail
	if v.CaseID != "" {
		caseDetail, _ = db.GetVulnerabilityCase(v.CaseID, readAccess)
		if caseDetail != nil {
			fmt.Fprintf(&b, "- **Consolidated case folder**: %s (`%s`, %d reports with shared root cause)\n", caseDetail.Title, caseDetail.ID, len(caseDetail.MemberIDs))
		}
	}

	// Build Mermaid provenance diagram.
	b.WriteString("\n## Evidence provenance graph (Mermaid)\n\n```mermaid\nflowchart LR\n")
	if task != nil {
		fmt.Fprintf(&b, "    Goal[\"Assessment objective: %s\"]\n", mermaidSafeLabel(task.Name))
	}
	if v.Target != "" {
		fmt.Fprintf(&b, "    Target[\"Target asset: %s\"]\n", mermaidSafeLabel(v.Target))
	}
	if v.AssessmentStepID != "" {
		stepLabel := v.AssessmentStepID
		if v.AssessmentStepTitle != "" {
			stepLabel += " · " + v.AssessmentStepTitle
		}
		fmt.Fprintf(&b, "    Step[\"Exploration intent: %s\"]\n", mermaidSafeLabel(stepLabel))
		if task != nil {
			b.WriteString("    Goal --> Step\n")
		}
		if v.Target != "" {
			b.WriteString("    Target -.-> Step\n")
		}
	}
	fmt.Fprintf(&b, "    Finding[\"Vulnerability #%s: %s (%s)\"]\n", mermaidSafeLabel(database.ClipString(v.ID, 12)), mermaidSafeLabel(v.Title), mermaidSafeLabel(v.Severity))
	if v.AssessmentStepID != "" {
		b.WriteString("    Step --> Finding\n")
	} else if v.Target != "" {
		b.WriteString("    Target --> Finding\n")
	}

	// Attach receipt & review nodes if assessment-linked.
	var reviews []database.AssessmentFindingReview
	if task != nil {
		rows, err := db.Query(`SELECT id,step_id,verdict,reason,evidence_json,created_at FROM deep_assessment_finding_reviews WHERE task_id=? AND vulnerability_id=? ORDER BY created_at,id`, task.ID, v.ID)
		if err == nil {
			for rows.Next() {
				var rv database.AssessmentFindingReview
				var evRaw string
				if rows.Scan(&rv.ID, &rv.StepID, &rv.Verdict, &rv.Reason, &evRaw, &rv.CreatedAt) == nil {
					_ = json.Unmarshal([]byte(evRaw), &rv.Evidence)
					reviews = append(reviews, rv)
				}
			}
			rows.Close()
		}
		seenRec := map[string]bool{}
		recIdx := 0
		for i, rv := range reviews {
			revNode := fmt.Sprintf("Rev%d", i+1)
			fmt.Fprintf(&b, "    %s[\"Review %s (%s)\"]\n", revNode, mermaidSafeLabel(rv.StepID), mermaidSafeLabel(rv.Verdict))
			fmt.Fprintf(&b, "    %s --> Finding\n", revNode)
			for _, ref := range rv.Evidence {
				if seenRec[ref] || recIdx >= 6 {
					continue
				}
				seenRec[ref] = true
				recIdx++
				recNode := fmt.Sprintf("Rec%d", recIdx)
				var toolName string
				_ = db.QueryRow(`SELECT tool FROM deep_assessment_calls WHERE task_id=? AND (id=? OR execution_id=?) LIMIT 1`, task.ID, ref, ref).Scan(&toolName)
				label := ref
				if toolName != "" {
					label = toolName + " · " + database.ClipString(ref, 12)
				}
				fmt.Fprintf(&b, "    %s[\"Original receipt: %s\"]\n", recNode, mermaidSafeLabel(label))
				fmt.Fprintf(&b, "    %s --> %s\n", recNode, revNode)
			}
		}
	}
	if caseDetail != nil {
		fmt.Fprintf(&b, "    CaseNode[\"Consolidated case: %s (v%d)\"]\n", mermaidSafeLabel(caseDetail.Title), caseDetail.ReportVersion)
		b.WriteString("    Finding --> CaseNode\n")
	}
	b.WriteString("```\n")

	if caseDetail != nil && strings.TrimSpace(caseDetail.ReportMarkdown) != "" {
		fmt.Fprintf(&b, "\n## Consolidated case unified report (v%d)\n\n%s\n", caseDetail.ReportVersion, caseDetail.ReportMarkdown)
	}

	if q, _ := db.GetVulnerabilityQuality(v.ID); q != nil {
		b.WriteString("\n## Five-dimension adversarial review quality record\n\n")
		for _, item := range []struct{ k, val string }{
			{"Reachability", q.Reachability},
			{"Preconditions", q.Preconditions},
			{"Reproducibility", q.Reproducibility},
			{"Scope", q.Scope},
			{"Impact", q.Impact},
			{"Blocked by", q.BlockedBy},
		} {
			if strings.TrimSpace(item.val) != "" {
				fmt.Fprintf(&b, "- **%s**: %s\n", item.k, item.val)
			}
		}
		fmt.Fprintf(&b, "- **Control reachable**: `%t` · **Vulnerability mechanism invalidated**: `%t`\n", q.ControlReachable, q.MechanismInvalid)
	}

	for _, sec := range []struct{ title, body string }{
		{"Vulnerability description", v.Description},
		{"Preconditions", v.Preconditions},
		{"Reproduction steps", v.ReproSteps},
		{"Verification evidence and packets", v.Evidence},
		{"Impact", v.Impact},
		{"Remediation recommendations", v.Recommendation},
		{"Review notes", v.RetestNotes},
	} {
		if strings.TrimSpace(sec.body) != "" {
			fmt.Fprintf(&b, "\n## %s\n", sec.title)
			reportLiteral(&b, sec.body)
		}
	}
	if includeHTTPEvidence {
		assessmentReportLocales[deepassessment.LanguageEnglish].appendBoundHTTPEvidenceReport(context.Background(), &b, "## Linked original HTTP evidence", v.ID)
	}

	if task != nil && len(reviews) > 0 {
		b.WriteString("\n## Independent review and original receipt excerpts\n")
		for _, rv := range reviews {
			fmt.Fprintf(&b, "\n### Intent `%s` · Verdict `%s` (%s)\n", rv.StepID, rv.Verdict, rv.CreatedAt.UTC().Format(time.RFC3339))
			reportLiteral(&b, rv.Reason)
			for _, ref := range rv.Evidence {
				var cid, tool, status, res string
				if db.QueryRow(`SELECT id,tool,status,result FROM deep_assessment_calls WHERE task_id=? AND (id=? OR execution_id=?) LIMIT 1`, task.ID, ref, ref).Scan(&cid, &tool, &status, &res) == nil {
					fmt.Fprintf(&b, "\n**Original receipt `%s`** (tool `%s`, status `%s`):\n", cid, tool, status)
					reportLiteral(&b, database.ClipString(res, 4000))
				}
			}
		}
	}

	return []byte(b.String()), nil
}

func (h *AgentHandler) ExportDeepAssessmentFindingMarkdown(c *gin.Context) {
	session, ok := security.CurrentSession(c)
	if !ok || !security.SessionHasPermission(c, "vulnerability:read") {
		c.JSON(http.StatusForbidden, gin.H{"error": "Missing vulnerability read permission"})
		return
	}
	vid := c.Param("vulnerabilityId")
	if !h.db.UserCanAccessResource(session.UserID, session.ScopeFor("vulnerability:read"), "vulnerability", vid) {
		c.JSON(http.StatusForbidden, gin.H{"error": "No permission to read this vulnerability"})
		return
	}
	task, err := h.deepAssessments.Store.Get(c.Param("id"))
	if err != nil {
		deepAssessmentError(c, err)
		return
	}
	v, err := h.db.GetVulnerability(vid)
	if err != nil || v.AssessmentID != task.ID {
		deepAssessmentError(c, sql.ErrNoRows)
		return
	}
	access := database.RBACListAccess{UserID: session.UserID, Scope: session.ScopeFor("vulnerability:read")}
	md, err := buildSingleVulnerabilityMarkdown(h.db, v, task, access, security.SessionHasPermission(c, "monitor:read"))
	if err != nil {
		deepAssessmentError(c, err)
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="finding-%s.md"`, v.ID))
	c.Data(http.StatusOK, "text/markdown; charset=utf-8", md)
}

func (h *VulnerabilityHandler) ExportVulnerabilityMarkdown(c *gin.Context) {
	session, ok := security.CurrentSession(c)
	if !ok || !security.SessionHasPermission(c, "vulnerability:read") {
		c.JSON(http.StatusForbidden, gin.H{"error": "Missing vulnerability read permission"})
		return
	}
	vid := c.Param("id")
	if !h.db.UserCanAccessResource(session.UserID, session.ScopeFor("vulnerability:read"), "vulnerability", vid) {
		c.JSON(http.StatusForbidden, gin.H{"error": "No permission to read this vulnerability"})
		return
	}
	v, err := h.db.GetVulnerability(vid)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Vulnerability not found"})
		return
	}
	var task *deepassessment.Task
	if v.AssessmentID != "" {
		s := &deepassessment.Store{DB: h.db}
		task, _ = s.Get(v.AssessmentID)
	}
	access := database.RBACListAccess{UserID: session.UserID, Scope: session.ScopeFor("vulnerability:read")}
	md, err := buildSingleVulnerabilityMarkdown(h.db, v, task, access, security.SessionHasPermission(c, "monitor:read"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="finding-%s.md"`, v.ID))
	c.Data(http.StatusOK, "text/markdown; charset=utf-8", md)
}

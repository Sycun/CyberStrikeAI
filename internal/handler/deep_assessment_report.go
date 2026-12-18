package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/deepassessment"
	"cyberstrike-ai/internal/evidence"
	"cyberstrike-ai/internal/security"
	"github.com/gin-gonic/gin"
)

func (labels *assessmentReportLabels) vulnerabilityDisposition(status string) string {
	switch strings.TrimSpace(status) {
	case "fixed":
		return labels.markedFixed
	case "confirmed":
		return labels.confirmed
	case "false_positive":
		return labels.falsePositive
	case "ignored":
		return labels.ignored
	default:
		return labels.pending
	}
}

func assessmentReportLink(c *gin.Context, task, step, tab string) string {
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	q := url.Values{"assessment_id": {task}, "tab": {tab}}
	if step != "" {
		q.Set("step_id", step)
	}
	return scheme + "://" + c.Request.Host + "/#deep-assessments?" + q.Encode()
}
func (labels *assessmentReportLabels) appendBoundHTTPEvidenceReport(ctx context.Context, b *strings.Builder, heading, vulnerabilityID string) {
	store := evidence.Default()
	if store == nil || vulnerabilityID == "" {
		return
	}
	rows, err := store.ListFiltered(ctx, evidence.ListFilter{Kind: "http", VulnerabilityID: vulnerabilityID}, 20, 0)
	if err != nil || len(rows) == 0 {
		return
	}
	fmt.Fprintf(b, "\n%s\n", heading)
	for _, item := range rows {
		roles := make([]string, 0, len(item.Bindings))
		notes := make([]string, 0, len(item.Bindings))
		for _, bind := range item.Bindings {
			roles = append(roles, bind.Role)
			if strings.TrimSpace(bind.Note) != "" {
				notes = append(notes, bind.Role+": "+strings.TrimSpace(bind.Note))
			}
		}
		roleText := strings.Join(roles, ", ")
		if roleText == "" {
			roleText = "supporting"
		}
		fmt.Fprintf(b, labels.httpEvidence,
			item.ID, roleText, item.Source, item.Method, item.URL, item.Status, item.DurationMS, item.SHA256)
		if len(notes) > 0 {
			fmt.Fprintf(b, labels.notes, strings.Join(notes, labels.separator))
		}
		full, getErr := store.Get(ctx, item.ID, true)
		if getErr != nil || full.Payload == nil {
			continue
		}
		full = evidence.Redacted(full)
		var packet strings.Builder
		fmt.Fprintf(&packet, "[Request] %s %s\n", full.Method, full.URL)
		writeHeaderLines(&packet, full.Payload.RequestHeaders)
		if len(full.Payload.Request) > 0 {
			packet.WriteString("\n" + database.ClipString(string(full.Payload.Request), 2000) + "\n")
		}
		fmt.Fprintf(&packet, "\n[Response] HTTP %d\n", full.Status)
		writeHeaderLines(&packet, full.Payload.ResponseHeaders)
		if len(full.Payload.Response) > 0 {
			packet.WriteString("\n" + database.ClipString(string(full.Payload.Response), 2000))
		}
		if full.Truncated {
			packet.WriteString(labels.truncated)
		}
		reportLiteral(b, strings.TrimSpace(packet.String()))
	}
}

func writeHeaderLines(b *strings.Builder, h http.Header) {
	for k, vals := range h {
		for _, val := range vals {
			fmt.Fprintf(b, "%s: %s\n", k, val)
		}
	}
}

func reportLiteral(b *strings.Builder, text string) {
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	fmt.Fprintf(b, "\n%s\n%s\n%s\n", fence, text, fence)
}

func (h *AgentHandler) appendCoverageLedgerReport(task string, b *strings.Builder, labels *assessmentReportLabels) error {
	ledger, err := h.deepAssessments.Store.Coverage(task)
	if err != nil {
		return err
	}
	outcomes := []struct{ key, label string }{
		{"reported", labels.reported},
		{"no_issue_found", labels.noIssue},
		{"ruled_out", labels.ruledOut},
		{"not_applicable", labels.notApplicable},
		{"needs_follow_up", labels.needsFollowUp},
	}
	b.WriteString(labels.ledger)
	fmt.Fprintf(b, labels.totals, len(ledger.Records), len(ledger.Gaps))
	if len(ledger.Records) > 0 {
		outcomeNames := make(map[string]string, len(outcomes))
		for _, outcome := range outcomes {
			outcomeNames[outcome.key] = outcome.label
			fmt.Fprintf(b, labels.outcomeCount, outcome.label, ledger.Counts[outcome.key])
		}
		for _, record := range ledger.Records {
			text := fmt.Sprintf(labels.record, record.Surface, record.RiskArea, outcomeNames[record.Outcome])
			if record.Evidence != "" {
				text += labels.reference + record.Evidence
			}
			if record.Reason != "" {
				text += labels.reason + record.Reason
			}
			reportLiteral(b, text)
		}
	}
	if len(ledger.Gaps) > 0 {
		b.WriteString(labels.gaps)
		gapNames := map[string]string{
			"needs_follow_up": labels.followUp, "missing_risk_class": labels.missingRisk,
			"missing_evidence": labels.missingEvidence, "missing_reason": labels.missingReason,
		}
		for _, gap := range ledger.Gaps {
			text := fmt.Sprintf("%s · %s", gapNames[gap.Kind], gap.RiskArea)
			if gap.GoalID != "" {
				text += labels.subgoal + gap.GoalID
			} else {
				text += " · " + gap.Surface
			}
			reportLiteral(b, text)
		}
	}
	return nil
}

func (h *AgentHandler) appendAssessmentCoverageReport(c *gin.Context, t *deepassessment.Task, b *strings.Builder, labels *assessmentReportLabels) error {
	if !security.SessionHasPermission(c, "asset:read") {
		return nil
	}
	session, _ := security.CurrentSession(c)
	coverage, err := h.db.AssessmentAssetCoverage(t.ID, t.ProjectID, database.RBACListAccess{UserID: session.UserID, Scope: session.ScopeFor("asset:read")})
	if err != nil {
		return err
	}
	linked, observed := coverage["linked"], coverage["with_observed_evidence"]
	b.WriteString(labels.scope)
	if t.CollectionID != "" {
		if !security.SessionHasPermission(c, "project:read") || !h.db.UserCanAccessResource(session.UserID, session.ScopeFor("project:read"), "project", t.ProjectID) {
			b.WriteString(labels.collectionHidden)
		} else if item, err := h.db.GetAssetCollection(t.CollectionID); err == nil && item.ProjectID == t.ProjectID {
			fmt.Fprintf(b, labels.collection, item.Name, item.ID)
		} else {
			fmt.Fprintf(b, labels.collectionUnavailable, t.CollectionID)
		}
	} else if strings.TrimSpace(t.ProjectID) != "" {
		b.WriteString(labels.projectScope)
	} else {
		b.WriteString(labels.noProject)
	}
	reportLiteral(b, t.Scope)
	vis, _ := h.db.FactVisibilityFor(session.UserID)
	histTotal, histObserved, _ := h.db.ObservationCoverageVisible(database.RBACListAccess{UserID: session.UserID, Scope: session.ScopeFor("asset:read")}, vis, t.CollectionID)
	fmt.Fprintf(b, labels.history, histObserved, histTotal)
	fmt.Fprintf(b, labels.coverage, linked, observed, linked-observed, assessmentReportLink(c, t.ID, "", "assets"))
	return nil
}
func (h *AgentHandler) reportReviews(task, finding string) ([]database.AssessmentFindingReview, error) {
	rows, err := h.db.Query("SELECT id,step_id,verdict,reason,evidence_json,created_at FROM deep_assessment_finding_reviews WHERE task_id=? AND vulnerability_id=? ORDER BY created_at,id", task, finding)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []database.AssessmentFindingReview{}
	for rows.Next() {
		var r database.AssessmentFindingReview
		var evidence string
		if err = rows.Scan(&r.ID, &r.StepID, &r.Verdict, &r.Reason, &evidence, &r.CreatedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(evidence), &r.Evidence); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
func (h *AgentHandler) reportReceipt(b *strings.Builder, c *gin.Context, task, step, ref string, labels *assessmentReportLabels) error {
	var id, tool, state, result, execution string
	err := h.db.QueryRow("SELECT id,tool,status,result,execution_id FROM deep_assessment_calls WHERE task_id=? AND step_id=? AND (id=? OR execution_id=?)", task, step, ref, ref).Scan(&id, &tool, &state, &result, &execution)
	if err != nil {
		fmt.Fprintf(b, labels.receiptUnavailable, ref)
		return nil
	}
	fmt.Fprintf(b, labels.receipt, id, tool, state, assessmentReportLink(c, task, step, "evidence"), execution)
	reportLiteral(b, result)
	return nil
}

func (h *AgentHandler) appendAssessmentFindingsReport(c *gin.Context, t *deepassessment.Task, b *strings.Builder, labels *assessmentReportLabels) error {
	b.WriteString(labels.findings)
	if !security.SessionHasPermission(c, "vulnerability:read") {
		b.WriteString(labels.findingsHidden)
		return nil
	}
	session, _ := security.CurrentSession(c)
	access := database.RBACListAccess{UserID: session.UserID, Scope: session.ScopeFor("vulnerability:read")}
	filter := database.VulnerabilityListFilter{AssessmentID: t.ID, SummaryOnly: true}
	count := 0
	for offset := 0; ; offset += 50 {
		rows, err := h.db.ListVulnerabilitiesByGroupForAccess(50, offset, filter, access, "none", "latest")
		if err != nil {
			return err
		}
		for _, row := range rows {
			if !h.db.UserCanAccessResource(session.UserID, access.Scope, "vulnerability", row.ID) {
				continue
			}
			v, err := h.db.GetVulnerability(row.ID)
			if err != nil {
				return err
			}
			if v.AssessmentID != t.ID {
				continue
			}
			v.AssessmentReviews, err = h.reportReviews(t.ID, v.ID)
			if err != nil {
				return err
			}
			count++
			vis, visErr := h.db.FactVisibilityFor(session.UserID)
			if visErr != nil {
				vis = database.FactVisibility{}
			}
			status, source, err := h.db.RetestConclusion(vis, v.ID)
			if err != nil {
				return err
			}
			conclusion, hint := labels.retestConclusion(status, source)
			fmt.Fprintf(b, labels.finding, count, strings.ReplaceAll(v.Title, "\n", " "), v.ID, v.Severity, v.Status, labels.vulnerabilityDisposition(v.Status), conclusion, v.AssessmentStepID, v.AssessmentStepTitle, assessmentReportLink(c, t.ID, v.AssessmentStepID, "evidence")+"&vulnerability_id="+url.QueryEscape(v.ID))
			if hint != "" {
				fmt.Fprintf(b, "\n%s\n", hint)
			}
			for _, field := range []struct{ name, text string }{{labels.target, v.Target}, {labels.description, v.Description}, {labels.preconditions, v.Preconditions}, {labels.steps, v.ReproSteps}, {labels.proof, v.Evidence}, {labels.impact, v.Impact}, {labels.recommendation, v.Recommendation}, {labels.retestNotes, v.RetestNotes}, {labels.retestHistory, v.RetestLog}} {
				if field.text != "" {
					fmt.Fprintf(b, "\n#### %s\n", field.name)
					reportLiteral(b, field.text)
				}
			}
			if security.SessionHasPermission(c, "monitor:read") {
				labels.appendBoundHTTPEvidenceReport(c.Request.Context(), b, labels.httpHeading, v.ID)
			}
			independent := false
			for _, review := range v.AssessmentReviews {
				independent = independent || review.Verdict != "reported"
			}
			if !independent {
				b.WriteString(labels.noReviews)
			}
			for _, review := range v.AssessmentReviews {
				label := labels.review
				switch review.Verdict {
				case "reported":
					label = labels.registration
				case "inconclusive":
					label = labels.inconclusive
				}
				fmt.Fprintf(b, labels.reviewDetails, label, review.Verdict, review.StepID, review.CreatedAt.Format("2006-01-02T15:04:05Z07:00"), assessmentReportLink(c, t.ID, review.StepID, "evidence"))
				reportLiteral(b, review.Reason)
				for _, ref := range review.Evidence {
					if err := h.reportReceipt(b, c, t.ID, review.StepID, ref, labels); err != nil {
						return fmt.Errorf(labels.receiptError, err)
					}
				}
			}
		}
		if len(rows) < 50 {
			break
		}
	}
	if count == 0 {
		b.WriteString(labels.noFindings)
	}
	return nil
}

func (labels *assessmentReportLabels) retestConclusion(status database.RetestStatus, source string) (string, string) {
	switch status {
	case database.RetestNotRecorded:
		return labels.noRetest, ""
	case database.RetestVerified:
		return labels.verified, ""
	case database.RetestPendingReview:
		if source != "" {
			return labels.checkEvidence, fmt.Sprintf(labels.missingRetestSource, source)
		}
		return labels.checkEvidence, labels.missingRetestData
	default:
		return labels.unverified, ""
	}
}

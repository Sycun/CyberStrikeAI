package handler

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"cyberstrike-ai/internal/deepassessment"
	"github.com/gin-gonic/gin"
)

func (h *AgentHandler) DeepAssessmentAcceptance(c *gin.Context) {
	store := h.deepAssessments.Store
	task, err := store.Get(c.Param("id"))
	if err != nil {
		deepAssessmentError(c, err)
		return
	}
	// Read endpoints stay pure. Legacy tasks that completed before evidence
	// inheritance existed are backfilled by the explicit auto-link action.
	matrix, err := store.AcceptanceMatrix(task)
	if err != nil {
		deepAssessmentError(c, err)
		return
	}
	c.JSON(200, gin.H{"rows": matrix})
}

func (h *AgentHandler) AutoLinkDeepAssessmentAcceptance(c *gin.Context) {
	store := h.deepAssessments.Store
	task, err := store.Get(c.Param("id"))
	if err != nil {
		deepAssessmentError(c, err)
		return
	}
	if task.Archived {
		c.JSON(409, gin.H{"error": "Restore the archived assessment before auto-linking acceptance evidence"})
		return
	}
	if !h.allowAcceptanceAutoLink(task.ID) {
		c.JSON(429, gin.H{"error": "Auto-linking was triggered too recently; try again later"})
		return
	}
	var linked, skipped int
	if h.deepAssessmentRuntime != nil {
		linked, skipped, err = h.deepAssessmentRuntime.AutoLinkAcceptance(c.Request.Context(), task)
	} else {
		linked, skipped, err = heuristicAutoLinkAcceptance(c.Request.Context(), store, task)
	}
	if err != nil {
		deepAssessmentError(c, err)
		return
	}
	matrix, err := store.AcceptanceMatrix(task)
	if err != nil {
		deepAssessmentError(c, err)
		return
	}
	if h.audit != nil {
		h.audit.RecordOK(c, "task", "deep_assessment_acceptance_auto", "Auto-link acceptance evidence", "deep_assessment", task.ID, gin.H{"linked": linked, "skipped": skipped})
	}
	c.JSON(200, gin.H{"rows": matrix, "linked": linked, "skipped": skipped})
}

const acceptanceAutoLinkCooldown = 30 * time.Second

// allowAcceptanceAutoLink prevents repeated manual clicks from launching
// overlapping model-backed matching runs for the same task.
func (h *AgentHandler) allowAcceptanceAutoLink(taskID string) bool {
	h.acceptanceAutoLinkMu.Lock()
	defer h.acceptanceAutoLinkMu.Unlock()
	if h.acceptanceAutoLinkLast == nil {
		h.acceptanceAutoLinkLast = map[string]time.Time{}
	}
	now := time.Now()
	if last, ok := h.acceptanceAutoLinkLast[taskID]; ok && now.Sub(last) < acceptanceAutoLinkCooldown {
		return false
	}
	if len(h.acceptanceAutoLinkLast) > 256 {
		cutoff := now.Add(-10 * time.Minute)
		for id, at := range h.acceptanceAutoLinkLast {
			if at.Before(cutoff) {
				delete(h.acceptanceAutoLinkLast, id)
			}
		}
	}
	h.acceptanceAutoLinkLast[taskID] = now
	return true
}

func (h *AgentHandler) DeepAssessmentAcceptanceSources(c *gin.Context) {
	offset, _ := strconv.Atoi(c.Query("offset"))
	offset = min(max(0, offset), int(^uint(0)>>1)-deepassessment.AcceptanceSourcePageSize)
	sources, err := h.deepAssessments.Store.AcceptanceSources(c.Param("id"), c.Query("kind"), c.Query("q"), offset)
	if err != nil {
		deepAssessmentError(c, err)
		return
	}
	hasMore := len(sources) > deepassessment.AcceptanceSourcePageSize
	sources = sources[:min(len(sources), deepassessment.AcceptanceSourcePageSize)]
	c.JSON(200, gin.H{"sources": sources, "has_more": hasMore, "next_offset": offset + len(sources)})
}

func (h *AgentHandler) SaveDeepAssessmentAcceptance(c *gin.Context) {
	number, _ := strconv.Atoi(c.Param("criterion"))
	var mapping deepassessment.AcceptanceMapping
	if !deepAssessmentBody(c, &mapping) {
		return
	}
	store := h.deepAssessments.Store
	task, err := store.Get(c.Param("id"))
	if err != nil {
		deepAssessmentError(c, err)
		return
	}
	if err = store.SaveAcceptanceMapping(task, number, mapping); err != nil {
		deepAssessmentError(c, err)
		return
	}
	if h.audit != nil {
		h.audit.RecordOK(c, "task", "deep_assessment_acceptance", "Update acceptance evidence links", "deep_assessment", task.ID, gin.H{"criterion": number, "needs_review": mapping.NeedsReview})
	}
	c.JSON(200, gin.H{"saved": true})
}

func (h *AgentHandler) appendAcceptanceReport(c *gin.Context, task *deepassessment.Task, b *strings.Builder, labels *assessmentReportLabels) error {
	matrix, err := h.deepAssessments.Store.AcceptanceMatrix(task)
	if err != nil {
		return err
	}
	statusNames := map[string]string{"has_evidence": labels.hasEvidence, "missing": labels.missing, "needs_review": labels.needsReview}
	counts := map[string]int{}
	for _, row := range matrix {
		counts[row.Status]++
	}
	fmt.Fprintf(b, labels.matrix,
		counts["has_evidence"], counts["missing"], counts["needs_review"])
	matrixURL := assessmentReportLink(c, task.ID, "", "acceptance")
	pathURL := assessmentReportLink(c, task.ID, "", "evidence-path")
	graphURL := assessmentReportLink(c, task.ID, "", "graph")
	receiptsURL := assessmentReportLink(c, task.ID, "", "evidence")
	inline := strings.NewReplacer("\\", "\\\\", "\r", " ", "\n", " ", "[", "\\[", "]", "\\]", "<", "&lt;", ">", "&gt;", "`", "\\`")
	for _, row := range matrix {
		fmt.Fprintf(b, labels.criterion, row.Number, statusNames[row.Status])
		reportLiteral(b, row.Text)
		fmt.Fprintf(b, labels.criterionLink, matrixURL, row.Number)
		fmt.Fprintf(b, labels.graphLink, pathURL, row.Number)
		receipts := make(map[string]deepassessment.AcceptanceSource, len(row.Receipts))
		for _, receipt := range row.Receipts {
			receipts[receipt.ID] = receipt
		}
		writeReceipt := func(id, indent, label string) {
			if receipt, ok := receipts[id]; ok {
				fmt.Fprintf(b, "%s- [%s %s](%s&receipt_id=%s) · %s\n", indent, label, inline.Replace(id), receiptsURL, url.QueryEscape(id), receipt.State)
			}
		}
		for _, fact := range row.Facts {
			fmt.Fprintf(b, labels.factLink, inline.Replace(fact.ID), graphURL, url.QueryEscape(fact.ID), fact.State, inline.Replace(fact.Title))
			for _, id := range fact.ReceiptIDs {
				writeReceipt(id, "  ", labels.receiptLabel)
			}
		}
		for _, id := range row.ReceiptIDs {
			writeReceipt(id, "", labels.directReceipt)
		}
		if row.ReviewNote != "" {
			b.WriteString(labels.reviewNote)
			reportLiteral(b, row.ReviewNote)
		}
	}
	return nil
}

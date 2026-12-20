package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"cyberstrike-ai/internal/agentruntime"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/deepassessment"
	"github.com/gin-gonic/gin"
)

func TestDeepAssessmentAcceptanceMatrix(t *testing.T) {
	h, task := deepAssessmentFixture(t)
	store := h.deepAssessments.Store
	if err := store.Change(task.ID, "", "fixture", "", func(task *deepassessment.Task) error {
		task.Criteria = "1. Verify inventory\r\n\r\n2. Review the mismatch\r\n3. Reconcile remaining records"
		task.Steps = []deepassessment.Step{{ID: "inventory", Status: "running"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	seed := func(id, tool string) {
		t.Helper()
		call := agentruntime.ToolCall{ID: id, Name: tool}
		if err := store.BeginCall(task.ID, "inventory", call); err != nil {
			t.Fatal(err)
		}
		if err := store.FinishCall(call, agentruntime.ToolResult{Content: "fixture output " + id}, false); err != nil {
			t.Fatal(err)
		}
	}
	seed("inventory-receipt", "fixture_read")
	seed("summary-call", "assessment_facts")
	for _, fact := range []deepassessment.Fact{
		{ID: "fact:observed", Confidence: "observed", Summary: "Inventory observed"},
		{ID: "fact:inferred", Confidence: "inferred", Summary: "Inventory inferred"},
	} {
		fact.StepID = "inventory"
		fact.Evidence = []string{"inventory-receipt"}
		if err := store.AddFact(task.ID, &fact); err != nil {
			t.Fatal(err)
		}
	}
	otherTask := *task
	otherTask.ID = "other"
	if err := store.Create(&otherTask); err != nil {
		t.Fatal(err)
	}
	if err := store.BeginCall(otherTask.ID, "", agentruntime.ToolCall{ID: "foreign-receipt", Name: "fixture_read"}); err != nil {
		t.Fatal(err)
	}

	register := func(perms map[string]bool, user string) *gin.Engine {
		r := explorationRouter(h, user, perms)
		r.GET("/api/deep-assessments/:id/acceptance", h.DeepAssessmentAcceptance)
		r.GET("/api/deep-assessments/:id/acceptance/sources", h.DeepAssessmentAcceptanceSources)
		r.PUT("/api/deep-assessments/:id/acceptance/:criterion", h.SaveDeepAssessmentAcceptance)
		r.GET("/api/deep-assessments/:id/receipts", h.DeepAssessmentReceipts)
		r.GET("/api/deep-assessments/:id/report", h.DeepAssessmentReport)
		return r
	}
	router := register(map[string]bool{"assessments:read": true, "assessments:write": true}, task.OwnerID)
	readOnly := register(map[string]bool{"assessments:read": true}, task.OwnerID)
	client := func(r *gin.Engine, method, path, body string, code int) string {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/deep-assessments/task/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	matrix := func() []deepassessment.AcceptanceRow {
		t.Helper()
		body := client(router, "GET", "acceptance", "", 200)
		var response struct {
			Rows []deepassessment.AcceptanceRow
		}
		if err := json.Unmarshal([]byte(body), &response); err != nil || len(response.Rows) != 3 {
			t.Fatal(body, err)
		}
		return response.Rows
	}
	if rows := matrix(); rows[0].Status != "missing" || rows[1].Text != "2. Review the mismatch" || rows[2].Number != 3 {
		t.Fatal(rows)
	}
	body := client(router, "GET", "acceptance/sources?kind=receipt&q=inventory", "", 200)
	if !strings.Contains(body, "inventory-receipt") || strings.Contains(body, "summary-call") || strings.Contains(body, "fixture output") {
		t.Fatal(body)
	}
	client(router, "GET", "acceptance/sources?kind=unknown", "", 400)
	mapping := `{"revision":0,"fact_ids":["fact:observed","fact:observed"],"receipt_ids":["inventory-receipt"]}`
	client(readOnly, "PUT", "acceptance/1", mapping, 403)
	client(router, "PUT", "acceptance/4", mapping, 404)
	for _, id := range []string{"summary-call", "foreign-receipt"} {
		client(router, "PUT", "acceptance/1", fmt.Sprintf(`{"receipt_ids":[%q]}`, id), 400)
	}
	client(router, "PUT", "acceptance/1", mapping, 200)
	client(router, "PUT", "acceptance/1", mapping, 409)
	client(router, "PUT", "acceptance/2", `{"fact_ids":["fact:inferred"],"review_note":"Compare inventory sources"}`, 200)
	rows := matrix()
	if rows[0].Status != "has_evidence" || rows[0].Revision != 1 || len(rows[0].Facts) != 1 || len(rows[0].Receipts) != 1 || len(rows[0].Facts[0].ReceiptIDs) != 1 ||
		rows[1].Status != "needs_review" || rows[1].NeedsReview || rows[2].Status != "missing" {
		t.Fatal(rows)
	}
	client(router, "PUT", "acceptance/1", `{"revision":1,"receipt_ids":["inventory-receipt"],"needs_review":true}`, 200)
	if rows = matrix(); rows[0].Status != "needs_review" || !rows[0].NeedsReview {
		t.Fatal(rows)
	}
	client(router, "PUT", "acceptance/1", `{"revision":2,"fact_ids":["fact:observed"]}`, 200)
	body = client(router, "GET", "report", "", 200)
	for _, expected := range []string{"Evidence matrix", "1 with evidence, 1 missing evidence, 1 awaiting manual review", "Compare inventory sources", "tab=acceptance&criterion=2", "node_id=fact%3Aobserved", "receipt_id=inventory-receipt"} {
		if !strings.Contains(body, expected) {
			t.Fatal("report missing", expected)
		}
	}
	body = client(router, "GET", "receipts?receipt_id=inventory-receipt", "", 200)
	if !strings.Contains(body, "fixture output inventory-receipt") || strings.Contains(body, "summary-call") {
		t.Fatal(body)
	}
	client(router, "GET", "receipts?receipt_id=foreign-receipt", "", 404)
	if _, err := h.db.Exec("DELETE FROM deep_assessment_calls WHERE id='inventory-receipt'"); err != nil {
		t.Fatal(err)
	}
	if rows = matrix(); rows[0].Status != "needs_review" || len(rows[0].Receipts) != 0 {
		t.Fatal(rows)
	}
}

func TestReportKeepsLegacyRetestExecutionReference(t *testing.T) {
	h, task := deepAssessmentFixture(t)
	conv, err := h.db.CreateConversation("legacy", database.ConversationCreateMeta{})
	if err != nil {
		t.Fatal(err)
	}
	vuln, err := h.db.CreateVulnerability(&database.Vulnerability{ConversationID: conv.ID, Title: "legacy", Severity: "low", Status: "fixed", Target: "fixture.example"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.db.Exec(`UPDATE vulnerabilities SET owner_user_id=? WHERE id=?`, task.OwnerID, vuln.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = h.db.Exec(`INSERT INTO vulnerability_assessment_sources(vulnerability_id,assessment_id,assessment_name,step_id,step_title,conversation_id) VALUES(?,?,?,?,?,?)`, vuln.ID, task.ID, task.Name, "inventory", "inventory", conv.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = h.db.Exec(`INSERT INTO deep_assessment_finding_reviews(id,vulnerability_id,task_id,step_id,verdict,reason,evidence_json,created_at) VALUES(?,?,?,?,?,?,?,?)`, "old-review", vuln.ID, task.ID, "retest", "inconclusive", "old retest", `["exec-not-a-call"]`, task.CreatedAt); err != nil {
		t.Fatal(err)
	}
	r := explorationRouter(h, task.OwnerID, map[string]bool{"assessments:read": true, "vulnerability:read": true})
	r.GET("/api/deep-assessments/:id/report", h.DeepAssessmentReport)
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/deep-assessments/task/report", nil)
	r.ServeHTTP(w, req)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "Evidence unavailable") || !strings.Contains(body, "Marked as fixed") || !strings.Contains(body, "No retest recorded") || strings.Contains(body, "Fix verified") {
		t.Fatalf("manual fixed was treated as a verified retest: %d %s", w.Code, body)
	}
}

func TestDeepAssessmentAutoLinkAndAgentAcceptanceTool(t *testing.T) {
	h, task := deepAssessmentFixture(t)
	store := h.deepAssessments.Store

	// 1. Existing single-criterion inherited task with completed tool receipt auto-populates on GET /acceptance.
	if err := store.Change(task.ID, "", "step", "", func(current *deepassessment.Task) error {
		current.Steps = []deepassessment.Step{{ID: "s1", Title: "probe paybillqr", Status: "completed", Evidence: []string{"paybill-call"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	call := agentruntime.ToolCall{ID: "paybill-call", Name: "httpx"}
	if err := store.BeginCall(task.ID, "s1", call); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishCall(call, agentruntime.ToolResult{Content: "200 OK", ExecutionID: "exec-paybill"}, false); err != nil {
		t.Fatal(err)
	}
	register := func(perms map[string]bool) *gin.Engine {
		r := explorationRouter(h, task.OwnerID, perms)
		r.GET("/api/deep-assessments/:id/acceptance", h.DeepAssessmentAcceptance)
		r.POST("/api/deep-assessments/:id/acceptance/auto-link", h.AutoLinkDeepAssessmentAcceptance)
		r.PUT("/api/deep-assessments/:id/acceptance/:criterion", h.SaveDeepAssessmentAcceptance)
		return r
	}
	writer := register(map[string]bool{"assessments:read": true, "assessments:write": true})
	reader := register(map[string]bool{"assessments:read": true})

	// 1. Read endpoints stay pure: GET must not inherit evidence. The explicit
	// auto-link action performs the backfill.
	w := httptest.NewRecorder()
	writer.ServeHTTP(w, httptest.NewRequest("GET", "/api/deep-assessments/"+task.ID+"/acceptance", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"missing"`) || strings.Contains(w.Body.String(), `"source":"agent"`) {
		t.Fatalf("expected pure GET to report missing evidence: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	writer.ServeHTTP(w, httptest.NewRequest("POST", "/api/deep-assessments/"+task.ID+"/acceptance/auto-link", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"has_evidence"`) || !strings.Contains(w.Body.String(), `"source":"agent"`) {
		t.Fatalf("expected auto-link to backfill inherited evidence: %d %s", w.Code, w.Body.String())
	}
	// Repeated clicks are throttled before launching another matching run.
	w = httptest.NewRecorder()
	writer.ServeHTTP(w, httptest.NewRequest("POST", "/api/deep-assessments/"+task.ID+"/acceptance/auto-link", nil))
	if w.Code != 429 {
		t.Fatalf("expected repeated auto-link to be throttled, got %d %s", w.Code, w.Body.String())
	}

	// 2. Read-only caller cannot POST /acceptance/auto-link.
	w = httptest.NewRecorder()
	reader.ServeHTTP(w, httptest.NewRequest("POST", "/api/deep-assessments/"+task.ID+"/acceptance/auto-link", nil))
	if w.Code != 403 {
		t.Fatalf("expected 403 for read-only auto-link, got %d", w.Code)
	}

	// 3. Multi-criterion task: test assessment_acceptance agent tool + POST /acceptance/auto-link heuristic matching.
	h2, multi := deepAssessmentFixture(t)
	store2 := h2.deepAssessments.Store
	if err := store2.Change(multi.ID, "", "multi", "", func(current *deepassessment.Task) error {
		current.AcceptanceMode = deepassessment.AcceptanceModePerItem
		current.Criteria = "Verify unauthorized access to the paybillqr interface\nCheck exposure of the admin console on port 9080"
		current.Steps = []deepassessment.Step{{ID: "s1", Title: "check paybillqr", Status: "running"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	c1 := agentruntime.ToolCall{ID: "c-pay", Name: "httpx"}
	if err := store2.BeginCall(multi.ID, "s1", c1); err != nil {
		t.Fatal(err)
	}
	if err := store2.FinishCall(c1, agentruntime.ToolResult{Content: "paybillqr 200", ExecutionID: "exec-c-pay"}, false); err != nil {
		t.Fatal(err)
	}
	if err := store2.AddFact(multi.ID, &deepassessment.Fact{
		ID: "fact:paybill", StepID: "s1", Confidence: "observed",
		Summary: "The paybillqr interface returns billing details when unauthenticated", Body: "GET /paybillqr.do?busicode=123 -> 200", Evidence: []string{"c-pay"},
	}); err != nil {
		t.Fatal(err)
	}

	// Planner cannot write via assessment_acceptance; Reviewer/Worker can bind using execution_id.
	latestMulti, _ := store2.Get(multi.ID)
	if _, err := h2.deepAssessmentRuntime.intentTool(latestMulti, "planner", agentruntime.ToolCall{
		Name: "assessment_acceptance", Arguments: map[string]any{"criterion": float64(2), "receipt_ids": []any{"exec-c-pay"}},
	}); err == nil {
		t.Fatal("planner should not be allowed to write acceptance mappings")
	}
	if _, err := h2.deepAssessmentRuntime.intentTool(latestMulti, "reviewer", agentruntime.ToolCall{
		Name: "assessment_acceptance", Arguments: map[string]any{"criterion": float64(2), "receipt_ids": []any{"exec-c-pay"}},
	}); err != nil {
		t.Fatalf("reviewer acceptance tool write failed: %v", err)
	}

	// POST /acceptance/auto-link matches criterion 1 from observed fact keywords.
	r2 := explorationRouter(h2, multi.OwnerID, map[string]bool{"assessments:read": true, "assessments:write": true})
	r2.POST("/api/deep-assessments/:id/acceptance/auto-link", h2.AutoLinkDeepAssessmentAcceptance)
	w = httptest.NewRecorder()
	r2.ServeHTTP(w, httptest.NewRequest("POST", "/api/deep-assessments/"+multi.ID+"/acceptance/auto-link", nil))
	if w.Code != 200 {
		t.Fatalf("auto-link failed: %d %s", w.Code, w.Body.String())
	}
	var res struct {
		Linked int                            `json:"linked"`
		Rows   []deepassessment.AcceptanceRow `json:"rows"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Linked < 1 || len(res.Rows) != 2 || res.Rows[0].Status != "needs_review" || res.Rows[1].Status != "has_evidence" {
		t.Fatalf("expected heuristic suggestion + reviewer binding: %+v", res)
	}
	if res.Rows[0].Source != deepassessment.AcceptanceSourceAgent || res.Rows[0].ReviewNote == "" {
		t.Fatalf("expected the heuristic row to be an agent suggestion with a review note: %+v", res.Rows[0])
	}
	latest, err := store2.Get(multi.ID)
	if err != nil {
		t.Fatal(err)
	}
	gate, err := store2.AcceptanceGate(latest)
	if err != nil {
		t.Fatal(err)
	}
	if !gate.Blocking {
		t.Fatalf("a keyword suggestion must keep the gate blocking: %+v", gate)
	}
}

func TestDeepAssessmentAutoLinkHeuristicCannotClearGate(t *testing.T) {
	h, task := deepAssessmentFixture(t)
	store := h.deepAssessments.Store
	if err := store.Change(task.ID, "", "heuristic", "", func(current *deepassessment.Task) error {
		current.AcceptanceMode = deepassessment.AcceptanceModePerItem
		current.Criteria = "Verify unauthorized access to the paybillqr interface\nCheck exposure of the admin console on port 9080"
		current.Steps = []deepassessment.Step{{ID: "s1", Status: "running"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	calls := []struct {
		id, execID string
	}{
		{id: "c-generic", execID: "exec-generic"},
		{id: "c-admin", execID: "exec-admin"},
	}
	for _, item := range calls {
		call := agentruntime.ToolCall{ID: item.id, Name: "httpx"}
		if err := store.BeginCall(task.ID, "s1", call); err != nil {
			t.Fatal(err)
		}
		if err := store.FinishCall(call, agentruntime.ToolResult{Content: "200 OK", ExecutionID: item.execID}, false); err != nil {
			t.Fatal(err)
		}
	}
	for _, fact := range []*deepassessment.Fact{
		{ID: "fact:generic-authz", StepID: "s1", Confidence: "observed", Summary: "The admin interface has unauthorized access", Body: "GET /admin -> 200", Evidence: []string{"c-generic"}},
		{ID: "fact:admin-page", StepID: "s1", Confidence: "observed", Summary: "The admin console page can be accessed directly", Body: "GET /admin/login -> 200", Evidence: []string{"c-admin"}},
	} {
		if err := store.AddFact(task.ID, fact); err != nil {
			t.Fatal(err)
		}
	}
	latest, err := store.Get(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	linked, _, err := heuristicAutoLinkAcceptance(context.Background(), store, latest)
	if err != nil {
		t.Fatal(err)
	}
	if linked != 2 {
		t.Fatalf("expected two keyword suggestions, got %d", linked)
	}
	matrix, err := store.AcceptanceMatrix(latest)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range matrix {
		if row.Source != deepassessment.AcceptanceSourceAgent || row.Status != "needs_review" || row.ReviewNote == "" {
			t.Fatalf("keyword match must stay a reviewable suggestion: %+v", row)
		}
	}
	gate, err := store.AcceptanceGate(latest)
	if err != nil {
		t.Fatal(err)
	}
	if !gate.Blocking {
		t.Fatalf("keyword suggestions must not clear the gate: %+v", gate)
	}
	// Re-running the heuristic must not silently promote suggestions.
	if _, _, err := heuristicAutoLinkAcceptance(context.Background(), store, latest); err != nil {
		t.Fatal(err)
	}
	matrix, err = store.AcceptanceMatrix(latest)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range matrix {
		if row.Status != "needs_review" {
			t.Fatalf("second heuristic run promoted a suggestion: %+v", row)
		}
	}
}

func TestDeepAssessmentAutoLinkPerItemSingleCriterionDoesNotBulkBind(t *testing.T) {
	h, task := deepAssessmentFixture(t)
	store := h.deepAssessments.Store
	if err := store.Change(task.ID, "", "single", "", func(current *deepassessment.Task) error {
		current.AcceptanceMode = deepassessment.AcceptanceModePerItem
		current.Criteria = "Verify unauthorized access to the paybillqr interface"
		current.Steps = []deepassessment.Step{{ID: "s1", Title: "probe host", Instruction: "issue a request", Status: "completed", Evidence: []string{"c-host"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	call := agentruntime.ToolCall{ID: "c-host", Name: "httpx"}
	if err := store.BeginCall(task.ID, "s1", call); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishCall(call, agentruntime.ToolResult{Content: "200 OK", ExecutionID: "exec-host"}, false); err != nil {
		t.Fatal(err)
	}
	latest, err := store.Get(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	linked, _, err := h.deepAssessmentRuntime.AutoLinkAcceptance(context.Background(), latest)
	if err != nil {
		t.Fatal(err)
	}
	if linked != 0 {
		t.Fatalf("per-item single criterion must not bulk-bind unrelated evidence, linked=%d", linked)
	}
	matrix, err := store.AcceptanceMatrix(latest)
	if err != nil {
		t.Fatal(err)
	}
	if len(matrix) != 1 || matrix[0].Status != "missing" || matrix[0].Source != "" {
		t.Fatalf("expected an unlinked per-item criterion, got %+v", matrix)
	}
}

func TestAcceptanceAutoLinkControlToolsAreReadOnly(t *testing.T) {
	var completion bool
	for _, def := range autoLinkControlTools() {
		if def.Name == "assessment_acceptance" {
			t.Fatal("auto-link control session must not expose the writable acceptance tool")
		}
		if def.Name == acceptanceAutoLinkTool {
			completion = true
		}
	}
	if !completion {
		t.Fatalf("auto-link control tools missing %s", acceptanceAutoLinkTool)
	}
}

func TestAcceptanceAutoLinkHonorsCancelledContext(t *testing.T) {
	h, task := deepAssessmentFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := h.deepAssessmentRuntime.AutoLinkAcceptance(ctx, task); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled auto-link should stop before writing, got %v", err)
	}
	rows, err := h.deepAssessments.Store.AcceptanceMatrix(task)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Status != "missing" {
		t.Fatalf("cancelled auto-link wrote acceptance state: %+v", rows)
	}
}

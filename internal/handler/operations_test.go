package handler

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/evidence"
	"cyberstrike-ai/internal/sandbox"
	"cyberstrike-ai/internal/security"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func TestOperationEvidenceAccessAndDeletion(t *testing.T) {
	db, e := database.NewDB(filepath.Join(t.TempDir(), "fixture.db"), zap.NewNop())
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	cp := filepath.Join(t.TempDir(), "config.yaml")
	os.WriteFile(cp, []byte("custom: preserve\n"), 0600)
	cfg := &config.Config{Operations: config.OperationsConfig{RecordHTTP: true, RecordLLM: true}}
	h := NewConfigHandler(cp, cfg, nil, nil, nil, nil, nil, zap.NewNop())
	old, oldSandbox := evidence.Default(), sandbox.Default()
	defer func() { evidence.SetDefault(old); sandbox.SetDefault(oldSandbox) }()
	if e = h.InitOperations(db); e != nil {
		t.Fatal(e)
	}
	conv, e := db.CreateConversation("fixture", database.ConversationCreateMeta{})
	if e != nil {
		t.Fatal(e)
	}
	db.SetResourceOwner("conversation", conv.ID, "owner")
	id, e := h.operations.Store.Save(context.Background(), evidence.Record{Kind: "http", Identity: evidence.Identity{OwnerID: "owner", ConversationID: conv.ID}, URL: "https://example.com"}, evidence.Payload{Response: []byte("private evidence")})
	if e != nil {
		t.Fatal(e)
	}
	get := func(user, kind, scope string) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/api/evidence/"+id, nil)
		c.Params = gin.Params{{Key: "id", Value: id}}
		c.Set(security.ContextSessionKey, security.Session{UserID: user, Scope: scope, Permissions: map[string]bool{"monitor:read": true}})
		h.operations.Get(c)
		return w.Code
	}
	if get("owner", "http", database.RBACScopeOwn) != 200 || get("other", "http", database.RBACScopeOwn) != 404 {
		t.Fatal("evidence scope not enforced")
	}
	for i := 0; i < 5; i++ {
		if _, err := h.operations.Store.Save(context.Background(), evidence.Record{Kind: "http", Identity: evidence.Identity{OwnerID: "other"}}, evidence.Payload{}); err != nil {
			t.Fatal(err)
		}
	}
	listResponse := httptest.NewRecorder()
	listContext, _ := gin.CreateTestContext(listResponse)
	listContext.Request = httptest.NewRequest("GET", "/api/evidence?kind=http&limit=1", nil)
	listContext.Set(security.ContextSessionKey, security.Session{UserID: "owner", Scope: database.RBACScopeOwn, Permissions: map[string]bool{"monitor:read": true}})
	h.operations.List(listContext)
	var page struct {
		Items   []evidence.Record `json:"items"`
		HasMore bool              `json:"has_more"`
	}
	if err := json.Unmarshal(listResponse.Body.Bytes(), &page); err != nil || listResponse.Code != 200 || len(page.Items) != 1 || page.Items[0].ID != id || page.HasMore {
		t.Fatalf("unscoped pagination: %d %s", listResponse.Code, listResponse.Body.String())
	}
	llmID, e := h.operations.Store.Save(context.Background(), evidence.Record{Kind: "llm", Identity: evidence.Identity{OwnerID: "owner", ConversationID: conv.ID}}, evidence.Payload{Request: []byte("model context")})
	if e != nil {
		t.Fatal(e)
	}
	id = llmID
	if get("owner", "llm", database.RBACScopeAll) != 404 {
		t.Fatal("model payload accessible without config permission")
	}
	if _, e = db.Exec(`DELETE FROM conversations WHERE id=?`, conv.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = h.operations.Store.Get(context.Background(), id, false); e == nil {
		t.Fatal("deleted conversation retained evidence")
	}
}
func TestOperationsConfigSaveKeepsUnrelatedYAML(t *testing.T) {
	db, e := database.NewDB(filepath.Join(t.TempDir(), "fixture.db"), zap.NewNop())
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	cp := filepath.Join(t.TempDir(), "config.yaml")
	os.WriteFile(cp, []byte("custom: preserve\n"), 0600)
	h := NewConfigHandler(cp, &config.Config{}, nil, nil, nil, nil, nil, zap.NewNop())
	old, oldSandbox := evidence.Default(), sandbox.Default()
	defer func() { evidence.SetDefault(old); sandbox.SetDefault(oldSandbox) }()
	if e = h.InitOperations(db); e != nil {
		t.Fatal(e)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("PUT", "/api/config/operations", strings.NewReader(`{"fetch_enabled":true,"http_enabled":true}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h.operations.UpdateConfig(c)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	raw, _ := os.ReadFile(cp)
	if !strings.Contains(string(raw), "custom: preserve") || !h.operations.Store.Config().FetchEnabled {
		t.Fatal("configuration not persisted")
	}
}

func TestOperationsEvidenceImportAndRepeaterScopeGuard(t *testing.T) {
	db, e := database.NewDB(filepath.Join(t.TempDir(), "fixture.db"), zap.NewNop())
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	cp := filepath.Join(t.TempDir(), "config.yaml")
	os.WriteFile(cp, []byte("custom: preserve\n"), 0600)
	h := NewConfigHandler(cp, &config.Config{}, nil, nil, nil, nil, nil, zap.NewNop())
	old, oldSandbox := evidence.Default(), sandbox.Default()
	defer func() { evidence.SetDefault(old); sandbox.SetDefault(oldSandbox) }()
	if e = h.InitOperations(db); e != nil {
		t.Fatal(e)
	}

	proj, e := db.CreateProject(&database.Project{
		Name:        "Scoped",
		Description: "desc",
		ScopeJSON:   `{"targets":["https://app.example.com"],"exclude":["pay.example.com"],"strict_targets":true}`,
	})
	if e != nil {
		t.Fatal(e)
	}
	db.SetResourceOwner("project", proj.ID, "owner")

	// 1. Import external HTTP evidence from browser extension (works even when passive RecordHTTP=false).
	importBody := `{"source":"browser_extension","method":"POST","url":"https://app.example.com/api/order","status":200,"duration_ms":42,"request_headers":{"Authorization":"Bearer topsecret","X-Trace":"1"},"request_body":"{\"a\":1}","response_headers":{"Content-Type":"application/json"},"response_body":"{\"ok\":true}","truncated":true,"project_id":"` + proj.ID + `","note":"from devtools"}`
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/evidence/import", strings.NewReader(importBody))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(security.ContextSessionKey, security.Session{
		UserID:      "owner",
		Scope:       database.RBACScopeOwn,
		Permissions: map[string]bool{"agent:execute": true, "project:read": true, "monitor:read": true},
	})
	h.operations.Import(c)
	if w.Code != 201 {
		t.Fatalf("expected 201 from import, got %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		EvidenceID string          `json:"evidence_id"`
		Record     evidence.Record `json:"record"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp.EvidenceID == "" {
		t.Fatalf("invalid import response: %s", w.Body.String())
	}
	if resp.Record.Provenance == nil || resp.Record.Provenance.CaptureMode != evidence.CaptureModeExternalImport || !resp.Record.Truncated || !resp.Record.Provenance.HeadersRedacted {
		t.Fatalf("unexpected imported record provenance: %+v", resp.Record.Provenance)
	}

	// 2. Manual repeater must be blocked by project scope guard (both excluded host and out-of-allowlist host).
	for _, blockedURL := range []string{"https://pay.example.com/charge", "https://outside.other.com/api"} {
		rw := httptest.NewRecorder()
		rc, _ := gin.CreateTestContext(rw)
		rc.Request = httptest.NewRequest("POST", "/api/evidence/request", strings.NewReader(`{"method":"GET","url":"`+blockedURL+`","project_id":"`+proj.ID+`"}`))
		rc.Request.Header.Set("Content-Type", "application/json")
		rc.Set(security.ContextSessionKey, security.Session{
			UserID:      "owner",
			Scope:       database.RBACScopeOwn,
			Permissions: map[string]bool{"agent:execute": true, "project:read": true},
		})
		h.operations.Send(rc)
		if rw.Code != 403 {
			t.Fatalf("expected 403 scope block for %s, got %d: %s", blockedURL, rw.Code, rw.Body.String())
		}
	}
}

func TestOperationsHealthAndReviewTimeline(t *testing.T) {
	db, e := database.NewDB(filepath.Join(t.TempDir(), "fixture.db"), zap.NewNop())
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	cp := filepath.Join(t.TempDir(), "config.yaml")
	os.WriteFile(cp, []byte("custom: preserve\n"), 0600)
	h := NewConfigHandler(cp, &config.Config{Operations: config.OperationsConfig{RecordHTTP: true}}, nil, nil, nil, nil, nil, zap.NewNop())
	old, oldSandbox := evidence.Default(), sandbox.Default()
	defer func() { evidence.SetDefault(old); sandbox.SetDefault(oldSandbox) }()
	if e = h.InitOperations(db); e != nil {
		t.Fatal(e)
	}

	// 1. Health endpoint returns backup posture, noise governor snapshot, and entry matrix.
	hw := httptest.NewRecorder()
	hc, _ := gin.CreateTestContext(hw)
	hc.Request = httptest.NewRequest("GET", "/api/config/operations/health", nil)
	h.operations.Health(hc)
	if hw.Code != 200 {
		t.Fatalf("health returned %d: %s", hw.Code, hw.Body.String())
	}
	var healthBody map[string]any
	if err := json.Unmarshal(hw.Body.Bytes(), &healthBody); err != nil {
		t.Fatal(err)
	}
	if _, ok := healthBody["entry_matrix"]; !ok {
		t.Fatalf("missing entry_matrix in health payload: %s", hw.Body.String())
	}

	// 2. ReviewTimeline aggregates tool_executions, hitl_interrupts, and operation_evidence for owner, and blocks unrelated user.
	conv, e := db.CreateConversation("review-fixture", database.ConversationCreateMeta{})
	if e != nil {
		t.Fatal(e)
	}
	db.SetResourceOwner("conversation", conv.ID, "owner")
	_, _ = db.Exec(`INSERT INTO tool_executions(id, tool_name, arguments, status, start_time, duration_ms, owner_user_id, conversation_id) VALUES('ex-1','http_request','{}','completed',CURRENT_TIMESTAMP,35,'owner',?)`, conv.ID)
	_, _ = db.Exec(`INSERT INTO hitl_interrupts(id, conversation_id, mode, tool_name, status, decision, decided_by, created_at) VALUES('hi-1',?,'review','execute','resolved','approve','owner',CURRENT_TIMESTAMP)`, conv.ID)
	_, e = h.operations.Store.Save(context.Background(), evidence.Record{
		Kind: "http", Source: "http_request", Method: "GET", URL: "https://example.com/health", Status: 200,
		Identity: evidence.Identity{OwnerID: "owner", ConversationID: conv.ID},
	}, evidence.Payload{Response: []byte("ok")})
	if e != nil {
		t.Fatal(e)
	}

	rw := httptest.NewRecorder()
	rc, _ := gin.CreateTestContext(rw)
	rc.Request = httptest.NewRequest("GET", "/api/evidence/review?conversation_id="+conv.ID, nil)
	rc.Set(security.ContextSessionKey, security.Session{
		UserID: "owner", Scope: database.RBACScopeOwn,
		Permissions: map[string]bool{"monitor:read": true, "vulnerability:read": true},
	})
	h.operations.ReviewTimeline(rc)
	if rw.Code != 200 {
		t.Fatalf("review timeline returned %d: %s", rw.Code, rw.Body.String())
	}
	var reviewResp struct {
		Summary map[string]any   `json:"summary"`
		Events  []map[string]any `json:"events"`
	}
	if err := json.Unmarshal(rw.Body.Bytes(), &reviewResp); err != nil {
		t.Fatal(err)
	}
	if len(reviewResp.Events) != 3 {
		t.Fatalf("expected 3 aggregated timeline events (exec+hitl+http), got %d: %s", len(reviewResp.Events), rw.Body.String())
	}

	// Unrelated user with own scope must get 404.
	ow := httptest.NewRecorder()
	oc, _ := gin.CreateTestContext(ow)
	oc.Request = httptest.NewRequest("GET", "/api/evidence/review?conversation_id="+conv.ID, nil)
	oc.Set(security.ContextSessionKey, security.Session{
		UserID: "other", Scope: database.RBACScopeOwn,
		Permissions: map[string]bool{"monitor:read": true},
	})
	h.operations.ReviewTimeline(oc)
	if ow.Code != 404 {
		t.Fatalf("expected 404 for unauthorized reviewer, got %d", ow.Code)
	}
}

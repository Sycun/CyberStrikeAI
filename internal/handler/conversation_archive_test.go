package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/deepassessment"
	"cyberstrike-ai/internal/project"
	"cyberstrike-ai/internal/security"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

type stubTaskStateProvider struct {
	running map[string]bool
}

func (s stubTaskStateProvider) ConversationTaskRuntimeState(conversationID string) (bool, time.Time) {
	if s.running[conversationID] {
		return true, time.Now()
	}
	return false, time.Time{}
}

type stubLedgerSummarizer struct {
	fn func(ctx context.Context, conversationID, aiChannelID, systemPrompt, userPrompt string) (*project.ConversationLedgerDraft, error)
}

func (s stubLedgerSummarizer) SummarizeConversationLedger(ctx context.Context, conversationID, aiChannelID, systemPrompt, userPrompt string) (*project.ConversationLedgerDraft, error) {
	return s.fn(ctx, conversationID, aiChannelID, systemPrompt, userPrompt)
}

func TestConversationArchiveAndLedgerHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger := zap.NewNop()
	db, err := database.NewDB(filepath.Join(t.TempDir(), "handler_archive.db"), logger)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	defer db.Close()

	proj, err := db.CreateProject(&database.Project{Name: "Acme Corp"})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	conv1, err := db.CreateConversation("Chat 1", database.ConversationCreateMeta{ProjectID: proj.ID})
	if err != nil {
		t.Fatalf("CreateConversation 1: %v", err)
	}
	conv2, err := db.CreateConversation("Chat 2", database.ConversationCreateMeta{ProjectID: proj.ID})
	if err != nil {
		t.Fatalf("CreateConversation 2: %v", err)
	}
	_, _ = db.AddMessage(conv1.ID, "user", "test /admin endpoint", nil)
	_, _ = db.AddMessage(conv1.ID, "assistant", "/admin requires mutual TLS client cert.", nil)
	_, _ = db.AddMessage(conv2.ID, "user", "check /api/export", nil)
	_, _ = db.AddMessage(conv2.ID, "assistant", "/api/export rate limited after 10 req/min.", nil)

	state := stubTaskStateProvider{running: map[string]bool{conv1.ID: true}}
	convHandler := NewConversationHandler(db, logger)
	convHandler.SetTaskStateProvider(state)
	convHandler.SetLedgerSummarizer(stubLedgerSummarizer{
		fn: func(_ context.Context, cid, _, _, _ string) (*project.ConversationLedgerDraft, error) {
			return &project.ConversationLedgerDraft{
				Digest: "Summarized " + cid,
				Items: []project.LedgerProposalItem{
					{
						FactKey:  "test/endpoint-" + cid[:8],
						Category: "note",
						Summary:  "Tested endpoint in " + cid[:8] + " — mTLS / rate-limit verified",
						Body:     "## 已测条件\n匿名探测\n\n## 结论与边界\n已排除匿名直连",
					},
				},
			}, nil
		},
	})
	projHandler := NewProjectHandler(db, logger)

	router := gin.New()
	router.GET("/conversations", convHandler.ListConversations)
	router.PUT("/conversations/:id/archive", convHandler.SetConversationArchived)
	router.POST("/conversations/batch-archive", convHandler.BatchArchiveConversations)
	router.POST("/conversations/:id/archive-ledger/preview", convHandler.PreviewConversationArchiveLedger)
	router.POST("/conversations/:id/archive-ledger/commit", convHandler.CommitConversationArchiveLedger)
	router.GET("/projects/:id/conversations", projHandler.ListProjectConversations)

	reqJSON := func(method, path, body string, wantCode int, out any) {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(w, req)
		if w.Code != wantCode {
			t.Fatalf("%s %s: got %d, want %d; body=%s", method, path, w.Code, wantCode, w.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatalf("unmarshal %s %s: %v", method, path, err)
			}
		}
	}

	// Missing archived field -> 400.
	reqJSON(http.MethodPut, "/conversations/"+conv1.ID+"/archive", `{}`, http.StatusBadRequest, nil)
	// Running task -> 409 Conflict.
	reqJSON(http.MethodPut, "/conversations/"+conv1.ID+"/archive", `{"archived":true}`, http.StatusConflict, nil)
	state.running[conv1.ID] = false

	// Preview -> Commit conv1.
	var preview project.ConversationLedgerPreview
	reqJSON(http.MethodPost, "/conversations/"+conv1.ID+"/archive-ledger/preview", `{}`, http.StatusOK, &preview)
	if len(preview.Items) != 1 {
		t.Fatalf("expected 1 preview item, got %+v", preview)
	}

	commitBody, _ := json.Marshal(map[string]any{
		"digest":  preview.Digest,
		"items":   preview.Items,
		"archive": true,
	})
	var commitRes project.ConversationLedgerCommitResult
	reqJSON(http.MethodPost, "/conversations/"+conv1.ID+"/archive-ledger/commit", string(commitBody), http.StatusOK, &commitRes)
	if !commitRes.Archived || commitRes.FactsCreated != 1 {
		t.Fatalf("unexpected commit result: %+v", commitRes)
	}

	// Batch summarize & archive conv2.
	var batchRes struct {
		Succeeded    []string `json:"succeeded"`
		FactsCreated int      `json:"facts_created"`
	}
	reqJSON(http.MethodPost, "/conversations/batch-archive", `{"ids":["`+conv2.ID+`"],"archived":true,"summarize":true}`, http.StatusOK, &batchRes)
	if len(batchRes.Succeeded) != 1 || batchRes.FactsCreated != 1 {
		t.Fatalf("unexpected batch summarize result: %+v", batchRes)
	}

	// Verify active list is now 0, archived list is 2.
	var projConvs struct {
		Conversations []*database.Conversation `json:"conversations"`
		Total         int                      `json:"total"`
		ActiveTotal   int                      `json:"active_total"`
		ArchivedTotal int                      `json:"archived_total"`
	}
	reqJSON(http.MethodGet, "/projects/"+proj.ID+"/conversations", "", http.StatusOK, &projConvs)
	if projConvs.Total != 0 || projConvs.ActiveTotal != 0 || projConvs.ArchivedTotal != 2 {
		t.Fatalf("project active conversations mismatch: %+v", projConvs)
	}
	reqJSON(http.MethodGet, "/projects/"+proj.ID+"/conversations?archived=true", "", http.StatusOK, &projConvs)
	if projConvs.Total != 2 || len(projConvs.Conversations) != 2 {
		t.Fatalf("project archived conversations mismatch: %+v", projConvs)
	}

	// Verify prepareMultiAgentSession blocks new turns on archived conversation until restored.
	agentHandler := &AgentHandler{
		db:     db,
		logger: logger,
		config: &config.Config{},
	}
	wPrep := httptest.NewRecorder()
	cPrep, _ := gin.CreateTestContext(wPrep)
	cPrep.Request = httptest.NewRequest(http.MethodPost, "/api/agent/stream", nil)
	cPrep.Set(security.ContextSessionKey, security.Session{
		UserID:      "u1",
		Scope:       database.RBACScopeAll,
		Permissions: map[string]bool{"chat:write": true, "project:read": true},
	})
	if _, prepErr := agentHandler.prepareMultiAgentSession(&ChatRequest{
		ConversationID: conv1.ID,
		Message:        "continue on archived chat",
	}, cPrep, "agent_stream"); prepErr == nil || !strings.Contains(prepErr.Error(), "已归档") {
		t.Fatalf("expected archived conversation to reject new turn, got err=%v", prepErr)
	}
}

func TestConversationArchiveLedgerEnforcesProjectWriteRBAC(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger := zap.NewNop()
	db, err := database.NewDB(filepath.Join(t.TempDir(), "rbac_ledger.db"), logger)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	defer db.Close()

	proj, _ := db.CreateProject(&database.Project{Name: "Restricted Project"})
	_ = db.SetResourceOwner("project", proj.ID, "alice")
	conv, _ := db.CreateConversation("Bob Chat", database.ConversationCreateMeta{})
	_ = db.SetResourceOwner("conversation", conv.ID, "bob")

	convHandler := NewConversationHandler(db, logger)
	convHandler.SetLedgerSummarizer(stubLedgerSummarizer{
		fn: func(_ context.Context, _, _, _, _ string) (*project.ConversationLedgerDraft, error) {
			return &project.ConversationLedgerDraft{Digest: "ok"}, nil
		},
	})

	router := gin.New()
	router.Use(func(c *gin.Context) {
		session := security.Session{
			UserID: "bob",
			Scope:  database.RBACScopeOwn,
			Permissions: map[string]bool{
				"chat:read":     true,
				"chat:write":    true,
				"project:write": true,
			},
			PermissionScopes: map[string]string{
				"chat:read":     database.RBACScopeOwn,
				"chat:write":    database.RBACScopeOwn,
				"project:write": database.RBACScopeOwn,
			},
		}
		c.Set(security.ContextSessionKey, session)
		c.Next()
	})
	router.POST("/conversations/:id/archive-ledger/preview", convHandler.PreviewConversationArchiveLedger)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/conversations/"+conv.ID+"/archive-ledger/preview", strings.NewReader(`{"projectId":"`+proj.ID+`"}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when user cannot write to target project, got %d: %s", w.Code, w.Body.String())
	}
}

func TestDeepAssessmentSyncLedgerEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, task := deepAssessmentFixture(t)
	proj, err := h.db.CreateProject(&database.Project{Name: "DA Sync Project"})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	stepConv, err := h.db.CreateConversation("DA · Step 1", database.ConversationCreateMeta{ProjectID: proj.ID})
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if err := h.deepAssessments.Store.Change(task.ID, "", "setup", "", func(v *deepassessment.Task) error {
		v.ProjectID = proj.ID
		v.Status = "completed"
		v.Steps = []deepassessment.Step{{
			ID:             "s1",
			Title:          "Test Login",
			Status:         "completed",
			ConversationID: stepConv.ID,
		}}
		return nil
	}); err != nil {
		t.Fatalf("Change task: %v", err)
	}
	if err := h.deepAssessments.Store.SaveCoverage(task.ID, deepassessment.CoverageRecord{
		Surface:  "https://portal.example.com/login",
		RiskArea: "auth_bypass",
		Outcome:  "ruled_out",
		Reason:   "Server validates signed session token on every route",
		StepID:   "s1",
	}); err != nil {
		t.Fatalf("SaveCoverage: %v", err)
	}

	router := gin.New()
	router.POST("/deep-assessments/:id/sync-ledger", h.SyncDeepAssessmentProjectLedger)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/deep-assessments/"+task.ID+"/sync-ledger", strings.NewReader(`{"archiveConversations":true,"syncLedger":true}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("sync-ledger got %d: %s", w.Code, w.Body.String())
	}
	var res project.AssessmentLedgerSyncResult
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if res.ConversationsArchived != 1 || res.FactsCreated != 1 {
		t.Fatalf("unexpected sync result: %+v", res)
	}
	archived, err := h.db.IsConversationArchived(stepConv.ID)
	if err != nil || !archived {
		t.Fatalf("expected step conversation archived, got %v, err=%v", archived, err)
	}
}

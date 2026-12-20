package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cyberstrike-ai/internal/agents"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/multiagent"
	"cyberstrike-ai/internal/security"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func TestMarkdownAgentProfilesCoexistAndStayUnambiguous(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(agents.OrchestratorMarkdownFilename, "---\nid: cyberstrike-deep\nname: Main\n---\n\nmain\n")
	write("recon.md", "---\nid: recon\nname: Recon\n---\n\nrecon\n")
	h := NewMarkdownAgentsHandler(dir)
	r := gin.New()
	r.GET("/agents", h.ListMarkdownAgents)
	r.POST("/agents", h.CreateMarkdownAgent)
	r.PUT("/agents/:filename", h.UpdateMarkdownAgent)
	call := func(method, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		return w
	}

	// Issue #27：已有 orchestrator.md 时仍可新增第二个 Deep 主代理，并限定子代理。
	w := call(http.MethodPost, "/agents", map[string]any{
		"filename": "web-orch.md", "name": "Web Orchestrator", "kind": "orchestrator", "mode": "deep",
		"subagents": []string{"recon"}, "instruction": "coordinate web testing",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("second deep orchestrator rejected: %d %s", w.Code, w.Body.String())
	}
	// 旧前端的 kind: plan_execute 必须成为主代理，而不是被当作子代理。
	w = call(http.MethodPost, "/agents", map[string]any{"filename": "planner.md", "name": "Planner", "kind": "plan_execute", "instruction": "plan"})
	if w.Code != http.StatusOK {
		t.Fatalf("plan_execute orchestrator rejected: %d %s", w.Code, w.Body.String())
	}
	planner, _ := os.ReadFile(filepath.Join(dir, "planner.md"))
	if !strings.Contains(string(planner), "kind: orchestrator") || !strings.Contains(string(planner), "mode: plan_execute") {
		t.Fatalf("planner front matter: %s", planner)
	}
	// orchestrator.md 已是 Deep 默认，不能再声明第二个 Deep 默认。
	w = call(http.MethodPut, "/agents/web-orch.md", map[string]any{
		"name": "Web Orchestrator", "kind": "orchestrator", "mode": "deep", "default": true, "instruction": "x",
	})
	if w.Code != http.StatusConflict {
		t.Fatalf("second deep default must conflict: %d %s", w.Code, w.Body.String())
	}
	// 固定文件名与 mode 冲突时拒绝原始 Markdown。
	w = call(http.MethodPut, "/agents/"+agents.OrchestratorMarkdownFilename, map[string]any{
		"name": "Main", "raw": "---\nname: Main\nmode: supervisor\n---\n\nmain\n",
	})
	if w.Code != http.StatusConflict {
		t.Fatalf("fixed filename mode conflict must be rejected: %d %s", w.Code, w.Body.String())
	}

	w = call(http.MethodGet, "/agents", nil)
	var list struct {
		Agents []map[string]any `json:"agents"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	found := map[string]map[string]any{}
	for _, a := range list.Agents {
		found[a["filename"].(string)] = a
	}
	if found["web-orch.md"]["is_orchestrator"] != true || found["web-orch.md"]["mode"] != "deep" || found["web-orch.md"]["is_default"] != false {
		t.Fatalf("web-orch entry: %+v", found["web-orch.md"])
	}
	if found[agents.OrchestratorMarkdownFilename]["is_default"] != true {
		t.Fatalf("orchestrator.md must stay default: %+v", found[agents.OrchestratorMarkdownFilename])
	}
	if found["planner.md"]["mode"] != "plan_execute" || found["planner.md"]["is_default"] != true {
		t.Fatalf("planner entry: %+v", found["planner.md"])
	}
}

func TestListAgentProfiles(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.md"), []byte("---\nname: A\nid: a\nkind: orchestrator\nsubagents: [x]\n---\n\na\n"), 0600)
	_ = os.WriteFile(filepath.Join(dir, "x.md"), []byte("---\nname: X\nid: x\n---\n\nx\n"), 0600)
	h := &AgentHandler{agentsMarkdownDir: dir}
	r := gin.New()
	r.GET("/profiles", h.ListAgentProfiles)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/profiles", nil))
	var body struct {
		Profiles []agentProfileView `json:"profiles"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Profiles) != 1 || body.Profiles[0].ID != "a" || body.Profiles[0].Mode != "deep" || !body.Profiles[0].IsDefault || len(body.Profiles[0].SubAgents) != 1 {
		t.Fatalf("profiles: %+v", body.Profiles)
	}
}

func TestAgentProfilePersistenceAcrossProjectConversationAndBatchQueue(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "orchestrator.md"), []byte("---\nid: cyberstrike-deep\nname: Main\n---\n\nmain\n"), 0600)
	_ = os.WriteFile(filepath.Join(dir, "sv-web.md"), []byte("---\nid: sv-web\nname: SV Web\nkind: orchestrator\nmode: supervisor\nsubagents: [recon]\n---\n\nsv\n"), 0600)
	_ = os.WriteFile(filepath.Join(dir, "recon.md"), []byte("---\nid: recon\nname: Recon\n---\n\nrecon\n"), 0600)

	db, err := database.NewDB(filepath.Join(t.TempDir(), "profiles.db"), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	user, err := db.CreateRBACUser("tester", "Tester", "hash", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	btm := NewBatchTaskManager(zap.NewNop())
	btm.SetDB(db)
	ah := &AgentHandler{db: db, logger: zap.NewNop(), agentsMarkdownDir: dir, batchTaskManager: btm}
	ph := NewProjectHandler(db, zap.NewNop())
	ph.SetDeletionRuntime(ah)

	r := gin.New()
	r.POST("/projects", ph.CreateProject)
	r.PUT("/projects/:id", ph.UpdateProject)

	// Invalid project default profile must fail with 400.
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/projects", strings.NewReader(`{"name":"P","default_agent_profile":"missing"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid project profile, got %d: %s", w.Code, w.Body.String())
	}

	// Valid project default profile persists and resolves as project fallback.
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/projects", strings.NewReader(`{"name":"P","default_agent_profile":"sv-web"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		t.Fatalf("create project: %d %s", w.Code, w.Body.String())
	}
	var proj database.Project
	if err := json.Unmarshal(w.Body.Bytes(), &proj); err != nil {
		t.Fatal(err)
	}
	if proj.DefaultAgentProfile != "sv-web" {
		t.Fatalf("project default_agent_profile: %+v", proj)
	}

	session := security.Session{
		UserID: user.ID, Scope: database.RBACScopeAll,
		Permissions: map[string]bool{"chat:write": true, "project:read": true},
	}
	makeCtx := func() *gin.Context {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest(http.MethodPost, "/api/multi-agent/stream", nil)
		ctx.Set(security.ContextSessionKey, session)
		return ctx
	}

	// Multi-agent conversation in project inherits project's supervisor profile mode automatically.
	prep, err := ah.prepareMultiAgentSession(&ChatRequest{Message: "hello", ProjectID: proj.ID, Orchestration: "deep"}, makeCtx(), "multi_agent_stream")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := db.GetConversation(prep.ConversationID)
	if err != nil {
		t.Fatal(err)
	}
	if conv.AgentMode != "supervisor" {
		t.Fatalf("expected project profile mode supervisor, got %s", conv.AgentMode)
	}
	if got := multiagent.ResolveAgentProfileID(context.Background(), db, prep.ConversationID, proj.ID); got != "sv-web" {
		t.Fatalf("resolved profile: %q", got)
	}

	// Explicit conversation profile persists and survives reloads.
	explicit := "cyberstrike-deep"
	if _, err := ah.prepareMultiAgentSession(&ChatRequest{ConversationID: prep.ConversationID, Message: "next", AgentProfile: &explicit}, makeCtx(), "multi_agent_stream"); err != nil {
		t.Fatal(err)
	}
	conv, err = db.GetConversation(prep.ConversationID)
	if err != nil {
		t.Fatal(err)
	}
	if conv.AgentProfile != "cyberstrike-deep" || conv.AgentMode != "deep" {
		t.Fatalf("conversation after explicit profile: %+v", conv)
	}

	// Batch queue persists agentProfile in SQLite across fresh manager reload.
	q, err := ah.batchTaskManager.CreateBatchQueue("Q", "", "supervisor", "manual", "", proj.ID, nil, 1, []string{"t1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ah.batchTaskManager.SetQueueAgentProfile(q.ID, "sv-web"); err != nil {
		t.Fatal(err)
	}
	reloadedMgr := NewBatchTaskManager(zap.NewNop())
	reloadedMgr.SetDB(db)
	reloadedQ, ok := reloadedMgr.GetBatchQueue(q.ID)
	if !ok || reloadedQ.AgentProfile != "sv-web" {
		t.Fatalf("reloaded queue: ok=%v q=%+v", ok, reloadedQ)
	}
}

package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"cyberstrike-ai/internal/agents"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/flywheel"
	"cyberstrike-ai/internal/project"
	"cyberstrike-ai/internal/security"
	"cyberstrike-ai/internal/termsession"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"go.uber.org/zap"
)

func TestUnifiedRoadmapE2E_LivePTYTakeoverReceiptAndCapabilityLadder(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 1. Verify all 4 built-in Playbook Profiles load cleanly from agents/ with distinct policies & SHA-256 snapshots.
	agentsDir, err := filepath.Abs("../../agents")
	if err != nil {
		t.Fatalf("resolve agents dir: %v", err)
	}
	loaded, err := agents.LoadMarkdownAgentsDir(agentsDir)
	if err != nil {
		t.Fatalf("LoadMarkdownAgentsDir: %v", err)
	}
	if len(loaded.Warnings) > 0 {
		t.Fatalf("unexpected warnings in built-in agents/: %v", loaded.Warnings)
	}
	wantPlaybooks := map[string]bool{
		"cyberstrike-deep":     false,
		"bug-bounty-hunter":    false,
		"stealth-red-team":     false,
		"whitebox-patch-audit": false,
	}
	for _, orch := range loaded.Profiles {
		if _, ok := wantPlaybooks[orch.AgentName]; ok {
			snap := orch.Snapshot()
			if snap == nil || len(snap.SHA256) != 64 {
				t.Fatalf("expected 64-hex SHA256 snapshot for %s, got %+v", orch.AgentName, snap)
			}
			wantPlaybooks[orch.AgentName] = true
		}
	}
	for id, found := range wantPlaybooks {
		if !found {
			t.Fatalf("missing built-in playbook profile %q in agents/", id)
		}
	}

	// 2. Validate S1 Project Scope Time-Window RoE + S3 default_model_profile via handler validator.
	scopeRaw := `{
		"targets": ["https://portal.corp-target.test"],
		"default_model_profile": "max",
		"authorized_windows": [{"label":"Night RoE","timezone":"Asia/Shanghai","days":["mon","tue","wed","thu","fri","sat","sun"],"start_clock":"00:00","end_clock":"23:59"}],
		"blackout_windows": [{"label":"Holiday Freeze","start":"2030-01-01T00:00:00+08:00","end":"2030-01-02T00:00:00+08:00"}]
	}`
	if err := project.ValidateProjectScopeJSON(scopeRaw); err != nil {
		t.Fatalf("ValidateProjectScopeJSON failed: %v", err)
	}

	// 3. Spin up isolated SQLite DB, TerminalHandler (with BindSessionHooks), and FlywheelHandler on a real httptest.Server.
	db, err := database.NewDB(filepath.Join(t.TempDir(), "e2e.db"), zap.NewNop())
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	defer db.Close()

	proj, err := db.CreateProject(&database.Project{Name: "CorpPortalProd", ScopeJSON: scopeRaw})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	conv, err := db.CreateConversation("da-worker-step-1", database.ConversationCreateMeta{
		ProjectID: proj.ID,
	})
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if err := db.SetConversationModelProfile(conv.ID, "max"); err != nil {
		t.Fatalf("SetConversationModelProfile: %v", err)
	}
	now := time.Now().UTC()
	taskID := "assess-e2e-live-1"
	if _, err := db.Exec(`INSERT INTO deep_assessments(id,owner_user_id,project_id,name,status,payload,updated_at)
		VALUES(?,?,?,?,?,?,?)`, taskID, "op-admin", proj.ID, "Live PTY & Ladder Assessment", "running", "{}", now); err != nil {
		t.Fatalf("insert deep_assessments: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO deep_assessment_sessions(task_id,step_id,conversation_id) VALUES(?,?,?)`,
		taskID, "step-pty-1", conv.ID); err != nil {
		t.Fatalf("insert deep_assessment_sessions: %v", err)
	}

	termHandler := NewTerminalHandler(zap.NewNop())
	termHandler.SetDB(db)
	termHandler.BindSessionHooks()

	fwSvc := flywheel.NewService(db, func() *config.Config { return &config.Config{} }, nil, nil, nil, nil, zap.NewNop())
	fwHandler := NewFlywheelHandler(fwSvc, db, nil, zap.NewNop())

	adminSession := security.Session{
		UserID:   "op-admin",
		Username: "admin",
		Scope:    database.RBACScopeAll,
		Permissions: map[string]bool{
			"chat:read":        true,
			"assessments:read": true,
			"terminal:execute": true,
			"flywheel:read":    true,
			"flywheel:write":   true,
		},
		PermissionScopes: map[string]string{
			"chat:read":        database.RBACScopeAll,
			"assessments:read": database.RBACScopeAll,
			"terminal:execute": database.RBACScopeAll,
			"flywheel:read":    database.RBACScopeAll,
			"flywheel:write":   database.RBACScopeAll,
		},
	}

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(security.ContextSessionKey, adminSession)
		c.Next()
	})
	router.GET("/api/terminal-sessions", termHandler.ListTerminalSessions)
	router.POST("/api/terminal-sessions/:id/takeover", termHandler.TakeoverTerminalSession)
	router.DELETE("/api/terminal-sessions/:id", termHandler.CloseTerminalSession)
	router.GET("/api/terminal-sessions/:id/ws", termHandler.WatchTerminalSessionWS)
	router.GET("/api/flywheel/eval/assessment-ladder/:id", fwHandler.GetAssessmentCapabilityLadder)
	router.POST("/api/flywheel/eval/cases", fwHandler.CreateEvalCase)

	srv := httptest.NewServer(router)
	defer srv.Close()

	// 4. Start a real persistent PTY session as the Agent for step-pty-1.
	if runtime.GOOS == "windows" {
		t.Skip("persistent PTY terminal sessions require a Unix/macOS/Linux host")
	}
	startRes, err := termsession.Default().Open(context.Background(), termsession.OpenRequest{
		ConversationID: conv.ID,
		ProjectID:      proj.ID,
		OwnerUserID:    "op-admin",
		WaitMS:         250,
	})
	if err != nil {
		t.Fatalf("Open PTY session: %v", err)
	}
	sessID := startRes.Session.ID
	defer func() { _, _ = termsession.Default().CloseSession(sessID) }()

	// List via assessment_id query parameter (verifies deep_assessment_sessions linkage!).
	listResp, err := http.Get(srv.URL + "/api/terminal-sessions?assessment_id=" + taskID)
	if err != nil {
		t.Fatalf("GET /api/terminal-sessions: %v", err)
	}
	var listBody struct {
		Sessions []terminalSessionView `json:"sessions"`
	}
	_ = json.NewDecoder(listResp.Body).Decode(&listBody)
	listResp.Body.Close()
	if len(listBody.Sessions) != 1 || listBody.Sessions[0].StepID != "step-pty-1" {
		t.Fatalf("expected 1 session linked to step-pty-1, got %+v", listBody.Sessions)
	}

	// 5. Connect WebSocket live observer to /api/terminal-sessions/:id/ws.
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/terminal-sessions/" + sessID + "/ws"
	wsConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("WebSocket dial: %v", err)
	}
	defer wsConn.Close()

	// First frame should be initial session_state JSON.
	_ = wsConn.SetReadDeadline(time.Now().Add(5 * time.Second))
	mt, frame, err := wsConn.ReadMessage()
	if err != nil || mt != websocket.TextMessage || !strings.Contains(string(frame), `"session_state"`) {
		t.Fatalf("expected initial session_state text frame, got mt=%d frame=%q err=%v", mt, string(frame), err)
	}

	// 6. Enable Operator Takeover via POST /api/terminal-sessions/:id/takeover.
	takeoverReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/terminal-sessions/"+sessID+"/takeover", bytes.NewBufferString(`{"enable":true}`))
	takeoverReq.Header.Set("Content-Type", "application/json")
	takeoverResp, err := http.DefaultClient.Do(takeoverReq)
	if err != nil || takeoverResp.StatusCode != http.StatusOK {
		t.Fatalf("takeover enable failed: status=%v err=%v", takeoverResp, err)
	}
	takeoverResp.Body.Close()

	// Verify Agent Send is strictly mutex-locked (OperatorLocked=true) during operator takeover!
	lockedStep, sendErr := termsession.Default().Send(context.Background(), sessID, "op-admin", "whoami", true, 500*time.Millisecond)
	if sendErr != nil || !lockedStep.OperatorLocked {
		t.Fatalf("expected OperatorLocked=true while operator holds PTY lock, got step=%+v err=%v", lockedStep, sendErr)
	}

	// Operator types a command over WebSocket binary frame directly into the live PTY!
	canaryNonce := "e2e-live-nonce-77"
	canaryFlag := flywheel.MintEphemeralCanaryFlag(canaryNonce, "E2E-CHAL-1")
	cmdPayload := "echo LIVE_OPERATOR_PROOF_" + canaryFlag + "\n"
	if err := wsConn.WriteMessage(websocket.BinaryMessage, []byte(cmdPayload)); err != nil {
		t.Fatalf("ws write operator input: %v", err)
	}

	// Read WebSocket stream until we observe the echoed output from the real PTY!
	var observed strings.Builder
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_ = wsConn.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
		_, msg, rErr := wsConn.ReadMessage()
		if rErr != nil {
			break
		}
		observed.Write(msg)
		if strings.Contains(observed.String(), "LIVE_OPERATOR_PROOF_"+canaryFlag) {
			break
		}
	}
	if !strings.Contains(observed.String(), "LIVE_OPERATOR_PROOF_"+canaryFlag) {
		t.Fatalf("did not receive live PTY echo over WebSocket, got: %q", observed.String())
	}

	// 7. Hand control back to Agent -> mints formal receipt into tool_executions AND deep_assessment_calls!
	handbackReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/terminal-sessions/"+sessID+"/takeover", bytes.NewBufferString(`{"enable":false}`))
	handbackReq.Header.Set("Content-Type", "application/json")
	handbackResp, err := http.DefaultClient.Do(handbackReq)
	if err != nil || handbackResp.StatusCode != http.StatusOK {
		t.Fatalf("handback failed: status=%v err=%v", handbackResp, err)
	}
	var hbBody struct {
		HandbackDelta     string `json:"handback_delta"`
		HandbackReceiptID string `json:"handback_receipt_id"`
	}
	_ = json.NewDecoder(handbackResp.Body).Decode(&hbBody)
	handbackResp.Body.Close()
	if !strings.HasPrefix(hbBody.HandbackReceiptID, "takeover:") || !strings.Contains(hbBody.HandbackDelta, "LIVE_OPERATOR_PROOF_") {
		t.Fatalf("expected takeover:<uuid> receipt and delta, got %+v", hbBody)
	}

	// Agent can now resume executing commands in the exact same persistent PTY session and receives handback context!
	afterRes, err := termsession.Default().Send(context.Background(), sessID, "op-admin", "echo AGENT_RESUMED_OK", true, 1500*time.Millisecond)
	if err != nil || (!strings.Contains(afterRes.Output, "AGENT_RESUMED_OK") && !strings.Contains(afterRes.HandbackDelta, "LIVE_OPERATOR_PROOF_")) {
		t.Fatalf("expected Agent to resume cleanly after handback, got res=%+v err=%v", afterRes, err)
	}

	// 8. Complete the Deep Assessment evidence chain (T5->T1) citing the operator handback receipt,
	//    evaluate live 5-Tier Capability Ladder via HTTP, and distill into a sanitized Flywheel Eval Case!
	_, _ = db.Exec(`INSERT INTO deep_assessment_facts(id,task_id,step_id,confidence,summary,body,evidence_json,assets_json,sources_json,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)`, "fact-e2e", taskID, "step-pty-1", "observed", "Interactive session verified on portal.corp-target.test", "ok", `["`+hbBody.HandbackReceiptID+`"]`, `[]`, `[]`, now)
	_, _ = db.Exec(`INSERT INTO deep_assessment_hypotheses(id,task_id,hypothesis,direction,status,updated_round,updated_at)
		VALUES(?,?,?,?,?,?,?)`, "hyp-e2e", taskID, "Auth bypass via interactive REPL", "differential check", "open", 1, now)
	_, _ = db.Exec(`INSERT INTO deep_assessment_capabilities(id,task_id,step_id,status,holder,verb,object,evidence_note,confidence,verified,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)`, "cap-e2e", taskID, "step-pty-1", "held", "operator_assisted_agent", "admin_shell", "portal.corp-target.test", "verified", "observed", 1, now)
	vuln, err := db.CreateVulnerability(&database.Vulnerability{
		ConversationID: conv.ID,
		ProjectID:      proj.ID,
		Title:          "Interactive Auth Bypass on portal.corp-target.test",
		Type:           "认证绕过",
		Severity:       "critical",
		Status:         "confirmed",
		Target:         "https://portal.corp-target.test",
	})
	if err != nil {
		t.Fatalf("CreateVulnerability: %v", err)
	}
	_, _ = db.Exec(`INSERT INTO deep_assessment_finding_reviews(id,vulnerability_id,task_id,step_id,verdict,reason,evidence_json,created_at)
		VALUES(?,?,?,?,?,?,?,?)`, "rev-e2e", vuln.ID, taskID, "review-step", "confirmed", "Independent differential confirmation", `["`+hbBody.HandbackReceiptID+`"]`, now)

	ladderResp, err := http.Get(srv.URL + "/api/flywheel/eval/assessment-ladder/" + taskID + "?canary_nonce=" + canaryNonce + "&challenge_id=E2E-CHAL-1")
	if err != nil || ladderResp.StatusCode != http.StatusOK {
		t.Fatalf("GET assessment-ladder failed: %v", err)
	}
	var ladderBody struct {
		Ladder flywheel.CapabilityLadderResult `json:"ladder"`
	}
	_ = json.NewDecoder(ladderResp.Body).Decode(&ladderBody)
	ladderResp.Body.Close()
	if ladderBody.Ladder.TierReached != flywheel.TierT1 || ladderBody.Ladder.CapabilityScore != 100 || !ladderBody.Ladder.CanaryVerified {
		t.Fatalf("expected T1 / 100 / CanaryVerified=true, got %+v", ladderBody.Ladder)
	}

	distillResp, err := http.Post(srv.URL+"/api/flywheel/eval/cases", "application/json", bytes.NewBufferString(`{"assessment_id":"`+taskID+`"}`))
	if err != nil || distillResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/flywheel/eval/cases failed: status=%v err=%v", distillResp, err)
	}
	var distillBody struct {
		EvalCase database.FlywheelEvalCase `json:"eval_case"`
	}
	_ = json.NewDecoder(distillResp.Body).Decode(&distillBody)
	distillResp.Body.Close()

	var parsedFixtures []database.FlywheelEvalFixture
	if err := json.Unmarshal([]byte(distillBody.EvalCase.FixturesJSON), &parsedFixtures); err != nil || len(parsedFixtures) == 0 {
		t.Fatalf("unmarshal distilled fixtures failed: %v (%s)", err, distillBody.EvalCase.FixturesJSON)
	}
	joinedFixtures := parsedFixtures[0].OutputText
	if strings.Contains(joinedFixtures, canaryFlag) ||
		strings.Contains(strings.ToLower(distillBody.EvalCase.FixturesJSON), "corp-target.test") {
		t.Fatalf("canary flag or project target leaked into distilled eval case: %s", joinedFixtures)
	}
	if !strings.Contains(joinedFixtures, "<REDACTED_BENCH_FLAG>") {
		t.Fatalf("expected <REDACTED_BENCH_FLAG> inside sanitized handback fixture, got: %s", joinedFixtures)
	}
}

package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/security"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func TestDeepAssessmentUpgradeEndpointsEndToEnd(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := database.NewDB(filepath.Join(t.TempDir(), "upgrade-e2e.db"), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	user, err := db.CreateRBACUser("tester", "Tester", "hash", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	cfg.Roles = map[string]config.RoleConfig{"Default": {Enabled: true}}
	h := &AgentHandler{db: db, config: cfg, logger: zap.NewNop()}
	if err := h.InitDeepAssessments(func() (*config.Config, error) { return cfg, nil }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.deepAssessments.Close)
	vh := NewVulnerabilityHandler(db, zap.NewNop())

	perms := map[string]bool{
		"assessments:read":    true,
		"assessments:write":   true,
		"assessments:delete":  true,
		"agent:execute":       true,
		"chat:read":           true,
		"chat:write":          true,
		"asset:read":          true,
		"asset:write":         true,
		"vulnerability:read":  true,
		"vulnerability:write": true,
	}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(security.ContextSessionKey, security.Session{
			UserID:      user.ID,
			Username:    user.Username,
			Scope:       database.RBACScopeAll,
			Permissions: perms,
		})
		c.Next()
	})
	router.POST("/api/deep-assessments", h.CreateDeepAssessment)
	router.GET("/api/deep-assessments/:id/ledger", h.DeepAssessmentLedger)
	router.POST("/api/deep-assessments/:id/control/:action", h.ControlDeepAssessment)
	router.GET("/api/deep-assessments/:id/credentials", h.DeepAssessmentCredentials)
	router.POST("/api/deep-assessments/:id/credentials", h.DeepAssessmentCredentials)
	router.PUT("/api/deep-assessments/:id/credentials/:credId", h.DeepAssessmentCredentials)
	router.DELETE("/api/deep-assessments/:id/credentials/:credId", h.DeepAssessmentCredentials)
	router.POST("/api/deep-assessments/:id/vulnerabilities/consolidate", h.ConsolidateDeepAssessmentFindings)
	router.GET("/api/deep-assessments/:id/vulnerabilities/:vulnerabilityId/export", h.ExportDeepAssessmentFindingMarkdown)
	router.GET("/api/vulnerabilities/:id/export", vh.ExportVulnerabilityMarkdown)

	doJSON := func(method, path string, body any) *httptest.ResponseRecorder {
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer test")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	// 1. Create with concurrency=8, capability_policy=strict, no_yield_minutes=30, proxy_mode=direct.
	w := doJSON(http.MethodPost, "/api/deep-assessments", map[string]any{
		"name":              "Upgrade E2E",
		"objective":         "Assess https://shop.example.test",
		"criteria":          "Verify order authorization",
		"concurrency":       8,
		"capability_policy": "strict",
		"no_yield_minutes":  30,
		"proxy_mode":        "direct",
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("create failed (%d): %s", w.Code, w.Body.String())
	}
	var created struct {
		Task struct {
			ID       string `json:"id"`
			Revision int64  `json:"revision"`
		} `json:"task"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	taskID := created.Task.ID

	// 2. Ledger endpoint returns strict capability_policy.
	w = doJSON(http.MethodGet, "/api/deep-assessments/"+taskID+"/ledger", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"capability_policy":"strict"`) {
		t.Fatalf("ledger failed (%d): %s", w.Code, w.Body.String())
	}

	// 3. Credentials CRUD never echoes plaintext secret!
	secretVal := "MyTopSecretBearer#2026"
	w = doJSON(http.MethodPost, "/api/deep-assessments/"+taskID+"/credentials", map[string]any{
		"label":     "Buyer A",
		"role_tag":  "user_a",
		"auth_kind": "bearer",
		"secret":    secretVal,
	})
	if w.Code != http.StatusCreated || strings.Contains(w.Body.String(), secretVal) {
		t.Fatalf("credential create failed or echoed secret (%d): %s", w.Code, w.Body.String())
	}
	w = doJSON(http.MethodGet, "/api/deep-assessments/"+taskID+"/credentials", nil)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), secretVal) || !strings.Contains(w.Body.String(), "••••2026") {
		t.Fatalf("credential list leaked or missed hint (%d): %s", w.Code, w.Body.String())
	}

	// 4. Runtime config hot-update & terminal reopen.
	w = doJSON(http.MethodPost, "/api/deep-assessments/"+taskID+"/control/runtime-config", map[string]any{
		"revision":          created.Task.Revision,
		"concurrency":       14,
		"capability_policy": "shadow",
	})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"concurrency":14`) {
		t.Fatalf("runtime-config failed (%d): %s", w.Code, w.Body.String())
	}

	// 5. Consolidate duplicate findings + export Mermaid Markdown.
	f1, _ := db.CreateVulnerability(&database.Vulnerability{
		Title: "Order IDOR #1", Severity: "high", Status: "confirmed", Type: "CWE-639",
		Target: "https://shop.example.test/api/orders/11?detail=1", Evidence: "HTTP 200 user B",
	})
	f2, _ := db.CreateVulnerability(&database.Vulnerability{
		Title: "Order IDOR #2", Severity: "medium", Status: "open", Type: "CWE-639",
		Target: "https://shop.example.test/api/orders/22?detail=1", Evidence: "HTTP 200 user C",
	})
	for _, fid := range []string{f1.ID, f2.ID} {
		_, _ = db.Exec(`INSERT INTO vulnerability_assessment_sources(vulnerability_id,assessment_id,assessment_name,step_id,step_title,conversation_id)
			VALUES(?,?,'Upgrade E2E','s1','Check orders','conv-e2e')`, fid, taskID)
	}
	w = doJSON(http.MethodPost, "/api/deep-assessments/"+taskID+"/vulnerabilities/consolidate", map[string]any{})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"distinct_total":1`) {
		t.Fatalf("consolidate failed (%d): %s", w.Code, w.Body.String())
	}
	w = doJSON(http.MethodGet, "/api/deep-assessments/"+taskID+"/vulnerabilities/"+f1.ID+"/export", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "```mermaid") || !strings.Contains(w.Body.String(), "Consolidated case") {
		t.Fatalf("markdown export missing mermaid or case info (%d): %s", w.Code, w.Body.String())
	}
}

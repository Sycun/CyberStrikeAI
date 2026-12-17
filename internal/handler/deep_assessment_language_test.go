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
	"cyberstrike-ai/internal/deepassessment"
	"cyberstrike-ai/internal/security"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func newDeepAssessmentLanguageTestRouter(t *testing.T) (*AgentHandler, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := database.NewDB(filepath.Join(t.TempDir(), "language-e2e.db"), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	user, err := db.CreateRBACUser("tester", "Tester", "hash", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	cfg.Roles = map[string]config.RoleConfig{"默认": {Enabled: true}}
	h := &AgentHandler{db: db, config: cfg, logger: zap.NewNop()}
	if err := h.InitDeepAssessments(func() (*config.Config, error) { return cfg, nil }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.deepAssessments.Close)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(security.ContextSessionKey, security.Session{
			UserID:   user.ID,
			Username: user.Username,
			Scope:    database.RBACScopeAll,
			Permissions: map[string]bool{
				"assessments:read": true, "assessments:write": true, "assessments:delete": true,
				"agent:execute": true, "chat:read": true, "chat:write": true,
				"asset:read": true, "asset:write": true,
			},
		})
		c.Next()
	})
	router.POST("/api/deep-assessments", h.CreateDeepAssessment)
	router.POST("/api/deep-assessments/:id/control/:action", h.ControlDeepAssessment)
	router.GET("/api/deep-assessments/:id", h.GetDeepAssessment)
	return h, router
}

func deepAssessmentLanguageJSON(t *testing.T, router *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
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

func TestDeepAssessmentLanguageSelectionEndToEnd(t *testing.T) {
	_, router := newDeepAssessmentLanguageTestRouter(t)

	// A supported language is normalized and persisted.
	w := deepAssessmentLanguageJSON(t, router, http.MethodPost, "/api/deep-assessments", map[string]any{
		"name":        "Language E2E",
		"objective":   "Assess https://shop.example.test",
		"criteria":    "Verify order authorization",
		"concurrency": 2,
		"language":    "en-us",
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("create failed (%d): %s", w.Code, w.Body.String())
	}
	var created struct {
		Task struct {
			ID       string `json:"id"`
			Revision int64  `json:"revision"`
			Language string `json:"language"`
		} `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Task.Language != deepassessment.LanguageEnglish {
		t.Fatalf("created language = %q: %s", created.Task.Language, w.Body.String())
	}

	// Runtime config can switch the language at any time.
	w = deepAssessmentLanguageJSON(t, router, http.MethodPost, "/api/deep-assessments/"+created.Task.ID+"/control/runtime-config", map[string]any{
		"revision": created.Task.Revision,
		"language": "ru-RU",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("runtime-config failed (%d): %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"language":"ru-RU"`) {
		t.Fatalf("runtime-config didn't update language: %s", w.Body.String())
	}

	// Unsupported language is rejected at create and runtime-config.
	w = deepAssessmentLanguageJSON(t, router, http.MethodPost, "/api/deep-assessments", map[string]any{
		"name": "Bad Language", "objective": "Assess", "criteria": "Criteria", "concurrency": 1, "language": "de-DE",
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid create language should be 400, got %d: %s", w.Code, w.Body.String())
	}
	// Legacy request without language stays accepted and is not forced to a language.
	w = deepAssessmentLanguageJSON(t, router, http.MethodPost, "/api/deep-assessments", map[string]any{
		"name": "Legacy Language", "objective": "Assess", "criteria": "Criteria", "concurrency": 1,
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("legacy create failed (%d): %s", w.Code, w.Body.String())
	}
}

func TestDeepAssessmentContextInjectsLanguageRequirement(t *testing.T) {
	task := &deepassessment.Task{Name: "Language E2E", Objective: "Assess target", Language: deepassessment.LanguageEnglish}
	if ctx := deepAssessmentContext(task); !strings.Contains(ctx, "Output language requirement") {
		t.Fatalf("English task context missing language requirement: %s", ctx)
	}
	task.Language = ""
	ctx := deepAssessmentContext(task)
	if strings.Contains(ctx, "Output language requirement") || strings.Contains(ctx, "输出语言要求") {
		t.Fatalf("legacy task context must not gain a language requirement: %s", ctx)
	}
}

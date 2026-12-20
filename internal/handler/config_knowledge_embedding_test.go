package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"cyberstrike-ai/internal/config"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func TestKnowledgeEmbeddingReusesConfiguredChannelAndAllowsCustomEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var mu sync.Mutex
	var seenAuth, seenGateway, seenModel []string
	emit := func(r *http.Request, model string) {
		mu.Lock()
		seenAuth = append(seenAuth, r.Header.Get("Authorization"))
		seenGateway = append(seenGateway, r.Header.Get("X-Gateway-Token"))
		seenModel = append(seenModel, model)
		mu.Unlock()
	}
	embedServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/embeddings":
			var body struct {
				Model string   `json:"model"`
				Input []string `json:"input"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			emit(r, body.Model)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":[0.1,0.2,0.3]}]}`))
		case "/v1/models":
			emit(r, "")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"text-embedding-test"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer embedServer.Close()

	customServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		emit(r, body.Model)
		if r.Header.Get("X-Gateway-Token") != "" {
			http.Error(w, "unexpected channel header on custom endpoint", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":[1,2,3]}]}`))
	}))
	defer customServer.Close()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("knowledge:\n  enabled: false\n"), 0o600); err != nil {
		t.Fatalf("write config.yaml: %v", err)
	}

	cfg := &config.Config{
		AI: config.AIConfig{
			DefaultChannel: "primary",
			Channels: map[string]config.AIChannelConfig{
				"primary": {
					Name:     "Primary",
					Provider: "openai_compatible",
					BaseURL:  embedServer.URL + "/v1",
					APIKey:   "sk-primary",
					Model:    "primary-chat",
					Headers:  map[string]string{"X-Gateway-Token": "primary-gw-secret"},
				},
				"embedder": {
					Name:     "Embedder",
					Provider: "openai_compatible",
					BaseURL:  embedServer.URL + "/v1",
					APIKey:   "sk-embed",
					Model:    "chat-model",
					Headers:  map[string]string{"X-Gateway-Token": "embed-gw-secret"},
				},
			},
		},
		Knowledge: config.KnowledgeConfig{Enabled: false},
	}
	cfg.ApplyDefaultAIChannel()
	h := &ConfigHandler{config: cfg, configPath: cfgPath, logger: zap.NewNop()}

	probe := func(body string) (int, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rec)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/api/config/test-embedding", strings.NewReader(body))
		ctx.Request.Header.Set("Content-Type", "application/json")
		h.TestEmbedding(ctx)
		var payload map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &payload)
		return rec.Code, payload
	}

	// 1. Explicit channel selection reuses base_url, api_key, and custom headers.
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/config/test-embedding", strings.NewReader(`{
		"embedding":{"channel_id":"embedder","provider":"","model":"text-embedding-test","base_url":"","api_key":""}
	}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	h.TestEmbedding(ctx)
	if rec.Code != http.StatusOK {
		t.Fatalf("TestEmbedding explicit channel HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var probeResp struct {
		Success    bool   `json:"success"`
		Model      string `json:"model"`
		Dimensions int    `json:"dimensions"`
		Error      string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &probeResp); err != nil || !probeResp.Success || probeResp.Model != "text-embedding-test" || probeResp.Dimensions != 3 {
		t.Fatalf("unexpected explicit channel probe response: %+v err=%v body=%s", probeResp, err, rec.Body.String())
	}
	mu.Lock()
	if len(seenAuth) != 1 || seenAuth[0] != "Bearer sk-embed" || seenGateway[0] != "embed-gw-secret" || seenModel[0] != "text-embedding-test" {
		mu.Unlock()
		t.Fatalf("unexpected explicit channel upstream call: auth=%v gateway=%v model=%v", seenAuth, seenGateway, seenModel)
	}
	mu.Unlock()

	// 2. Empty channel_id follows the default AI channel connection.
	cfg.Knowledge.Embedding = config.EmbeddingConfig{Model: "text-embedding-test"}
	code, payload := probe(`{"embedding":{"provider":"","model":"text-embedding-test","base_url":"","api_key":""}}`)
	if code != http.StatusOK || payload["success"] != true {
		t.Fatalf("expected default channel probe success, code=%d payload=%v", code, payload)
	}
	mu.Lock()
	if len(seenAuth) != 2 || seenAuth[1] != "Bearer sk-primary" || seenGateway[1] != "primary-gw-secret" {
		mu.Unlock()
		t.Fatalf("expected default AI channel headers, auth=%v gateway=%v", seenAuth, seenGateway)
	}
	mu.Unlock()

	// 3. Explicit custom OpenAI-compatible endpoint overrides the channel and does not inherit its headers.
	code, payload = probe(`{"embedding":{"channel_id":"embedder","provider":"openai","model":"custom-embedding","base_url":"` + customServer.URL + `/v1","api_key":"sk-custom"}}`)
	if code != http.StatusOK || payload["success"] != true {
		t.Fatalf("expected custom endpoint probe success, code=%d payload=%v body=%v", code, payload, payload)
	}
	mu.Lock()
	if len(seenAuth) != 3 || seenAuth[2] != "Bearer sk-custom" || seenGateway[2] != "" || seenModel[2] != "custom-embedding" {
		mu.Unlock()
		t.Fatalf("unexpected custom endpoint upstream call: auth=%v gateway=%v model=%v", seenAuth, seenGateway, seenModel)
	}
	mu.Unlock()

	// 4. ListModels against the selected channel restores its saved secret and custom headers.
	rec = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/config/list-models", strings.NewReader(`{
		"channel_id":"embedder","provider":"openai_compatible","base_url":"`+embedServer.URL+`/v1","api_key":"********"
	}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	h.ListModels(ctx)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "text-embedding-test") {
		t.Fatalf("ListModels failed: HTTP %d %s", rec.Code, rec.Body.String())
	}
	mu.Lock()
	if seenAuth[len(seenAuth)-1] != "Bearer sk-embed" || seenGateway[len(seenGateway)-1] != "embed-gw-secret" {
		mu.Unlock()
		t.Fatalf("ListModels did not restore channel headers: auth=%v gateway=%v", seenAuth, seenGateway)
	}
	mu.Unlock()

	// 5. Saving channel_id persists it; deleting the referenced channel is blocked.
	rec = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodPut, "/api/config", strings.NewReader(`{
		"knowledge":{"enabled":false,"base_path":"knowledge_base","embedding":{"channel_id":"embedder","provider":"","model":"text-embedding-test","base_url":"","api_key":""}}
	}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	h.UpdateConfig(ctx)
	if rec.Code != http.StatusOK {
		t.Fatalf("UpdateConfig knowledge channel reuse HTTP %d: %s", rec.Code, rec.Body.String())
	}
	rawSaved, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read config.yaml: %v", err)
	}
	if !strings.Contains(string(rawSaved), "channel_id: embedder") {
		t.Fatalf("expected knowledge embedding channel_id persisted:\n%s", string(rawSaved))
	}

	rec = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodPut, "/api/config", strings.NewReader(`{
		"ai_channel":{"channel_id":"embedder","delete":true}
	}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	h.UpdateConfig(ctx)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "knowledge embeddings") {
		t.Fatalf("expected deleting referenced knowledge embedding channel to fail with 400, got HTTP %d: %s", rec.Code, rec.Body.String())
	}

	// 6. Unknown embedding.channel_id is rejected without mutating live KnowledgeConfig.
	rec = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodPut, "/api/config", strings.NewReader(`{
		"knowledge":{"enabled":false,"base_path":"knowledge_base","embedding":{"channel_id":"ghost-channel","model":"text-embedding-test"}}
	}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	h.UpdateConfig(ctx)
	if rec.Code != http.StatusBadRequest || h.config.Knowledge.Embedding.ChannelID != "embedder" {
		t.Fatalf("expected unknown embedding channel rejected without mutating memory, code=%d channel=%q body=%s", rec.Code, h.config.Knowledge.Embedding.ChannelID, rec.Body.String())
	}

	// 7. A masked saved embedding key works for the same custom endpoint and cannot be redirected to a different endpoint.
	cfg.Knowledge.Embedding = config.EmbeddingConfig{
		Model:   "text-embedding-test",
		BaseURL: customServer.URL + "/v1",
		APIKey:  "sk-saved",
	}
	code, payload = probe(`{"embedding":{"model":"text-embedding-test","base_url":"` + customServer.URL + `/v1","api_key":"********"}}`)
	if code != http.StatusOK || payload["success"] != true {
		t.Fatalf("expected masked saved embedding key success, code=%d payload=%v", code, payload)
	}
	mu.Lock()
	if seenAuth[len(seenAuth)-1] != "Bearer sk-saved" {
		mu.Unlock()
		t.Fatalf("masked saved key not restored, auth=%v", seenAuth)
	}
	mu.Unlock()
	code, payload = probe(`{"embedding":{"model":"text-embedding-test","base_url":"https://other.example.test/v1","api_key":"********"}}`)
	if code != http.StatusBadRequest || !strings.Contains(strings.ToLower(toString(payload["error"])), "endpoint changed") {
		t.Fatalf("expected masked key endpoint change rejection, code=%d payload=%v", code, payload)
	}
}

func toString(value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}

package handler

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cyberstrike-ai/internal/config"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func TestUpdateConfigEditsOneAIChannel(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.yaml")
	initial := `ai:
  default_channel: primary
  channels:
    primary:
      name: Primary
      model: model-one
      api_key: fixture-primary
    secondary:
      name: Secondary
      model: model-two
      api_key: fixture-secondary
      headers:
        X-Gateway-Token: fixture-header
      reasoning:
        extra_request_fields:
          example_option: true
`
	if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	h := &ConfigHandler{configPath: path, config: cfg, logger: zap.NewNop()}
	router := gin.New()
	router.PUT("/config", h.UpdateConfig)
	update := func(body string, status int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, "/config", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("status = %d, want %d: %s", res.Code, status, res.Body.String())
		}
	}

	update(`{"ai_channel":{"channel_id":"secondary","name":"Local","model":"manual-model","context_window":65536}}`, http.StatusOK)
	if cfg.AI.DefaultChannel != "primary" || cfg.OpenAI.Model != "model-one" {
		t.Fatal("editing another channel changed the default")
	}
	update(`{"ai_channel":{"channel_id":"primary","model":"updated-primary"}}`, http.StatusOK)
	update(`{"ai_channel":{"channel_id":"secondary","make_default":true,"api_key":"********"}}`, http.StatusOK)
	update(`{"ai_channel":{"channel_id":"secondary","max_total_tokens":-1}}`, http.StatusBadRequest)
	update(`{"ai_channel":{"channel_id":"missing","model":"unused"}}`, http.StatusBadRequest)
	update(`{"ai_channel":{"create":true,"channel_id":"backup","model":"  "}}`, http.StatusBadRequest)
	update(`{"ai_channel":{"create":true,"channel_id":"backup","model":"backup-model","api_key":"********"}}`, http.StatusBadRequest)
	update(`{"ai_channel":{"create":true,"channel_id":"backup","name":"备用模型","model":"backup-model","context_window":32768}}`, http.StatusOK)
	update(`{"ai_channel":{"create":true,"channel_id":"backup","model":"duplicate"}}`, http.StatusBadRequest)
	update(`{"ai_channel":{"create":true,"channel_id":"Back_up","model":"invalid-id"}}`, http.StatusBadRequest)

	saved, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	secondary := saved.AI.Channels["secondary"]
	if saved.AI.DefaultChannel != "secondary" || saved.OpenAI.Model != "manual-model" || secondary.Name != "Local" || secondary.ContextWindow != 65536 {
		t.Fatal("selected channel edits or new default did not survive reload")
	}
	if saved.OpenAI.APIKey != "fixture-secondary" || secondary.Headers["X-Gateway-Token"] != "fixture-header" ||
		secondary.Reasoning.ExtraRequestFields["example_option"] != true {
		t.Fatal("editing the channel dropped its saved configuration")
	}
	if primary := saved.AI.Channels["primary"]; primary.Model != "updated-primary" || primary.APIKey != "fixture-primary" {
		t.Fatal("editing the other channel overwrote primary")
	}
	backup := saved.AI.Channels["backup"]
	if len(saved.AI.Channels) != 3 || backup.Model != "backup-model" || backup.Name != "备用模型" ||
		backup.ContextWindow != 32768 || backup.APIKey != "" || len(backup.Headers) != 0 {
		t.Fatal("reloaded channel did not retain its own settings")
	}

	h.configPath = filepath.Join(t.TempDir(), "missing.yaml")
	update(`{"ai_channel":{"delete":true,"channel_id":"backup"}}`, http.StatusInternalServerError)
	if _, ok := cfg.AI.Channels["backup"]; !ok {
		t.Fatal("a failed delete removed the channel from memory")
	}
	update(`{"ai_channel":{"channel_id":"secondary","model":"unsaved-model"}}`, http.StatusInternalServerError)
	update(`{"ai_channel":{"create":true,"channel_id":"unsaved","model":"unsaved-model"}}`, http.StatusInternalServerError)
	if _, ok := cfg.AI.Channels["unsaved"]; ok {
		t.Fatal("a failed save left the created channel in memory")
	}
	if cfg.OpenAI.Model != "manual-model" || cfg.AI.Channels["secondary"].Model != "manual-model" {
		t.Fatal("a failed save left the edited model in memory")
	}

	h.configPath = path
	cfg.MultiAgent.Runtime.ModelFailoverChannels = []string{"BACKUP"}
	update(`{"ai_channel":{"delete":true,"channel_id":"backup"}}`, http.StatusBadRequest)
	cfg.MultiAgent.Runtime.ModelFailoverChannels = nil
	update(`{"ai_channel":{"delete":true,"channel_id":"secondary"}}`, http.StatusBadRequest)
	update(`{"ai_channel":{"delete":true,"channel_id":"backup","make_default":true}}`, http.StatusBadRequest)
	update(`{"ai_channel":{"delete":true,"channel_id":"backup","create":true}}`, http.StatusBadRequest)
	update(`{"ai_channel":{"delete":true,"channel_id":"backup","model":"edited"}}`, http.StatusBadRequest)
	update(`{"ai_channel":{"delete":true}}`, http.StatusBadRequest)
	update(`{"ai_channel":{"delete":true,"channel_id":"backup"}}`, http.StatusOK)
	update(`{"ai_channel":{"delete":true,"channel_id":"backup"}}`, http.StatusBadRequest)
	update(`{"ai_channel":{"delete":true,"channel_id":"primary"}}`, http.StatusOK)
	update(`{"ai_channel":{"delete":true,"channel_id":"secondary"}}`, http.StatusBadRequest)
	saved, err = config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if saved.AI.DefaultChannel != "secondary" || len(saved.AI.Channels) != 1 ||
		saved.AI.Channels["secondary"].Headers["X-Gateway-Token"] != "fixture-header" || saved.OpenAI.APIKey != "fixture-secondary" {
		t.Fatal("deletions did not preserve the remaining default channel on reload")
	}
}

func TestCreateChannelAlongsideLegacyMain(t *testing.T) {
	cfg := &config.Config{OpenAI: config.OpenAIConfig{Model: "legacy", APIKey: "fixture-legacy"}}
	model := "added"
	create := AIChannelUpdate{Create: true, ChannelID: "default", Model: &model}
	if _, err := create.merge(cfg); err == nil {
		t.Fatal("created a channel over the implicit default")
	}
	create.ChannelID = "second"
	ai, err := create.merge(cfg)
	if err != nil {
		t.Fatal(err)
	}
	main := ai.Channels[ai.DefaultChannel]
	if main.Model != "legacy" || main.APIKey != "fixture-legacy" || ai.Channels["second"].APIKey != "" {
		t.Fatal("legacy main settings were lost or copied to the new channel")
	}
	h := &ConfigHandler{config: cfg}
	if _, err := h.resolveProbeSecret(maskedSecret, "", cfg.OpenAI.BaseURL, "new_channel"); err == nil {
		t.Fatal("unsaved channel probe inherited the main credential")
	}
}

func TestChannelHeadersPersistWithoutExposingSecrets(t *testing.T) {
	t.Setenv("CSAI_TEST_HEADER", "fixture-expanded")
	path := filepath.Join(t.TempDir(), "config.yaml")
	const initial = `openai:
  model: legacy
  base_url: https://models.invalid/v1
  api_key: fixture-key
  headers:
    X-Token: ${CSAI_TEST_HEADER}
    X-Remove: fixture-remove
`
	if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	initialConfig, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	h := &ConfigHandler{configPath: path, config: initialConfig, logger: zap.NewNop()}
	router := gin.New()
	router.PUT("/config", h.UpdateConfig)
	update := func(patch string, status int) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPut, "/config", strings.NewReader(`{"ai_channel":`+patch+`}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != status || strings.Contains(w.Body.String(), "fixture-") {
			t.Fatalf("unexpected response (status %d, want %d) or exposed value", w.Code, status)
		}
	}
	update(`{"channel_id":"default","api_key":"********","provider":"openai_compatible","base_url":"https://models.invalid/v1/","headers":{"x-token":"********","X-Session":"%session_id%"}}`, 200)
	update(`{"channel_id":"second","create":true,"model":"other","headers":{"X-Token":"fixture-other"}}`, 200)
	update(`{"channel_id":"default","model":"updated"}`, 200)
	update(`{"channel_id":"second","delete":true,"headers":{}}`, 400)
	update(`{"channel_id":"second","headers":{"X-Session":"********"}}`, 400)
	update(`{"channel_id":"default","base_url":"https://other.invalid/"}`, 400)
	update(`{"channel_id":"default","headers":{"Y":"fixture-invalid\r\n"}}`, 400)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "fixture-expanded") || strings.Contains(string(raw), maskedSecret) {
		t.Fatal("saved YAML contains an expanded environment value or a mask")
	}
	saved, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(saved.AI.Channels["default"].Headers, map[string]string{"x-token": "${CSAI_TEST_HEADER}", "X-Session": "%session_id%"}) ||
		saved.OpenAI.Headers["x-token"] != "fixture-expanded" || saved.OpenAI.Model != "updated" ||
		saved.AI.Channels["second"].Headers["X-Token"] != "fixture-other" {
		t.Fatal("headers were lost, expanded on disk or moved between channels")
	}
	masked, err := maskedConfigResponse(configSecretSnapshot(saved))
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(masked)
	if err != nil || strings.Contains(string(body), "fixture-") || strings.Contains(string(body), "CSAI_TEST_HEADER") || strings.Contains(string(body), "%session_id%") {
		t.Fatal("config response disclosed a header")
	}
	update(`{"channel_id":"default","base_url":"https://new.invalid","headers":{}}`, 200)
	update(`{"channel_id":"second","api_key":"fixture-new","headers":{"X-Token":"fixture-fresh"}}`, 200)
	saved, err = config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.OpenAI.Headers) != 0 || len(saved.AI.Channels["default"].Headers) != 0 ||
		saved.AI.Channels["second"].Headers["X-Token"] != "fixture-fresh" {
		t.Fatal("explicit clear or replacement did not survive reload")
	}
}

func TestChannelHeaderMergeBoundaries(t *testing.T) {
	cfg := &config.Config{OpenAI: config.OpenAIConfig{
		Provider: "openai", BaseURL: "https://a.invalid/v1", APIKey: "fixture-api", Model: "m",
		Headers: map[string]string{"X-Key": "fixture-saved"},
	}}
	var legacy AIChannelUpdate
	if err := json.Unmarshal([]byte(`{"api_key":"********","headers":{"x-key":"********","X-Extra":"fixture-extra"}}`), &legacy); err != nil {
		t.Fatal(err)
	}
	ai, err := legacy.merge(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if ai.Channels["default"].Headers["x-key"] != "fixture-saved" || ai.Channels["default"].APIKey != "fixture-api" ||
		!maps.Equal(cfg.OpenAI.Headers, map[string]string{"X-Key": "fixture-saved"}) {
		t.Fatal("legacy secrets were lost or changed in place")
	}
	for _, patch := range []string{
		`{"create":true,"channel_id":"other","model":"other","headers":{"X-Key":"********"}}`,
		`{"headers":{"Rename":"********"}}`,
		`{"headers":{"X-Key":"********","x-key":"fixture-other"}}`,
		`{"headers":{"Bad Key":"fixture-a"}}`,
		`{"headers":{"X-Key":" "}}`,
		`{"headers":{"X-Key":"fixture-value\u0000"}}`,
		`{"headers":{"X-Key":"fixture-a\tb"}}`,
		`{"headers":{"X-Key":"fixture-********"}}`,
		`{"base_url":"https://a.invalid/other","headers":{"X-Key":"********"}}`,
		`{"provider":"claude","headers":{"X-Key":"********"}}`,
		`{"api_key":"fixture-new","headers":{"X-Key":"********"}}`,
		`{"api_key":"fixture-new"}`,
	} {
		var req AIChannelUpdate
		if err := json.Unmarshal([]byte(patch), &req); err != nil {
			t.Fatal(err)
		}
		if _, err := req.merge(cfg); err == nil || strings.Contains(err.Error(), "fixture-") {
			t.Fatalf("unsafe patch accepted or included in error: %s", patch)
		}
	}
}

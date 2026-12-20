package handler

import (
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
	update(`{"ai_channel":{"create":true,"channel_id":"backup","name":"Backup model","model":"backup-model","context_window":32768}}`, http.StatusOK)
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
	if len(saved.AI.Channels) != 3 || backup.Model != "backup-model" || backup.Name != "Backup model" ||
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

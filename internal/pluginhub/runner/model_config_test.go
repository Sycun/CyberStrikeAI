package runner

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cyberstrike-ai/internal/pluginhub/manifest"
)

func TestPluginModelTemplatesAndContainerPreflight(t *testing.T) {
	spec := Spec{Root: t.TempDir(), InstallID: "fixture", VersionID: "version",
		Plan: &manifest.InstallPlan{Platform: manifest.Platform{OS: "linux", Arch: "arm64"}},
		Model: &ModelConfig{GatewayRoot: "http://host.docker.internal:40331", DockerHostMapping: "host.docker.internal:host-gateway",
			Env: map[string]string{"OPENAI_API_KEY": "private-fixture-token"}, Templates: []ModelTemplate{
				{Manifest: manifest.ConfigTemplate{Format: "json", Path: "nested/provider.json"}, Values: map[string]string{"/provider/key": "private-fixture-token"}},
				{Manifest: manifest.ConfigTemplate{Format: "yaml", Path: "settings.yaml"}, Values: map[string]string{"/model": "fixture-model"}},
				{Manifest: manifest.ConfigTemplate{Format: "env", Path: "model.env"}, Values: map[string]string{"API_KEY": "private-fixture-token"}},
			}}}
	if err := os.MkdirAll(spec.VersionDir(), 0700); err != nil {
		t.Fatal(err)
	}
	env, sensitive, err := renderModelConfig(spec)
	if err != nil || len(sensitive) < 2 || env["OPENAI_API_KEY"] != "private-fixture-token" {
		t.Fatalf("model env: %v", err)
	}
	root := env["CSAI_PLUGIN_MODEL_CONFIG_DIR"]
	var config struct{ Provider struct{ Key string } }
	raw, err := os.ReadFile(filepath.Join(root, "nested", "provider.json"))
	if err != nil || json.Unmarshal(raw, &config) != nil || config.Provider.Key != "private-fixture-token" {
		t.Fatal("JSON template not populated")
	}
	info, err := os.Stat(filepath.Join(root, "model.env"))
	if err != nil || info.Mode().Perm()&0077 != 0 && os.PathSeparator == '/' {
		t.Fatal("model config is accessible outside the runner account")
	}
	for _, check := range []struct{ path, text string }{{"settings.yaml", "fixture-model"}, {"model.env", "API_KEY=private-fixture-token"}} {
		raw, err := os.ReadFile(filepath.Join(root, check.path))
		if err != nil || !strings.Contains(string(raw), check.text) {
			t.Fatalf("template %s: %v", check.path, err)
		}
	}
	d := NewDocker()
	checked := false
	d.run = func(_ context.Context, _ io.Writer, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		if !strings.Contains(joined, "--add-host host.docker.internal:host-gateway") ||
			!strings.Contains(joined, "/_csai_gateway/ready") ||
			strings.Contains(joined, "private-fixture-token") {
			t.Fatal("unsafe or incomplete private network preflight")
		}
		checked = true
		return nil, nil
	}
	if err := d.probeModel(context.Background(), spec, containerSpec{image: "fixture@sha256:locked"}, webNetwork(spec)); err != nil || !checked {
		t.Fatalf("container preflight: %v", err)
	}
}

func TestPluginModelDataDirMergeAndSentinelModelsArray(t *testing.T) {
	rootDir := t.TempDir()
	spec := Spec{
		Root:      rootDir,
		InstallID: "sentinel-instance",
		VersionID: "v2.3.7",
		Plan:      &manifest.InstallPlan{Platform: manifest.Platform{OS: "linux", Arch: "amd64"}},
		Model: &ModelConfig{
			GatewayRoot: "http://127.0.0.1:41900",
			Env:         map[string]string{"OPENAI_API_KEY": "csai_p_gen1"},
			Templates: []ModelTemplate{{
				Manifest: manifest.ConfigTemplate{
					Format:    "json",
					Path:      "models.json",
					TargetDir: "data",
					Merge:     true,
					Defaults: map[string]any{
						"/providers/zg-endpoint/name":           "CSAI Model Gateway",
						"/providers/zg-endpoint/models/0/input": []any{"text", "image"},
					},
				},
				Values: map[string]string{
					"/providers/zg-endpoint/baseUrl":       "http://127.0.0.1:41900/v1",
					"/providers/zg-endpoint/apiKey":        "csai_p_gen1",
					"/providers/zg-endpoint/api":           "openai-completions",
					"/providers/zg-endpoint/models/0/id":   "csai-managed",
					"/providers/zg-endpoint/models/0/name": "csai-managed",
				},
			}},
		},
	}
	if err := os.MkdirAll(spec.VersionDir(), 0700); err != nil {
		t.Fatal(err)
	}

	// Generation 1: bootstrap models.json in data/ from scratch.
	env, _, err := renderModelConfig(spec)
	if err != nil {
		t.Fatalf("gen1 renderModelConfig: %v", err)
	}
	if _, hasVersionEnv := env["CSAI_PLUGIN_MODEL_CONFIG_DIR"]; hasVersionEnv {
		t.Fatal("data-only template should not set CSAI_PLUGIN_MODEL_CONFIG_DIR")
	}
	modelsFile := filepath.Join(rootDir, "data", "models.json")
	raw1, err := os.ReadFile(modelsFile)
	if err != nil {
		t.Fatalf("read models.json: %v", err)
	}
	var doc1 struct {
		Providers map[string]struct {
			Name    string `json:"name"`
			BaseURL string `json:"baseUrl"`
			APIKey  string `json:"apiKey"`
			API     string `json:"api"`
			Models  []struct {
				ID    string   `json:"id"`
				Name  string   `json:"name"`
				Input []string `json:"input"`
			} `json:"models"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(raw1, &doc1); err != nil {
		t.Fatalf("unmarshal gen1: %v\n%s", err, string(raw1))
	}
	zg := doc1.Providers["zg-endpoint"]
	if zg.BaseURL != "http://127.0.0.1:41900/v1" || zg.APIKey != "csai_p_gen1" || zg.API != "openai-completions" ||
		zg.Name != "CSAI Model Gateway" || len(zg.Models) != 1 || zg.Models[0].ID != "csai-managed" || len(zg.Models[0].Input) != 2 {
		t.Fatalf("unexpected gen1 zg-endpoint: %+v", zg)
	}

	// Simulate user customizing zg-endpoint.name and adding a second provider zg-model-1 inside Sentinel UI.
	userEdited := `{
  "providers": {
    "zg-endpoint": {
      "name": "My Primary Model",
      "baseUrl": "http://127.0.0.1:41900/v1",
      "apiKey": "csai_p_gen1",
      "api": "openai-completions",
      "models": [{"id": "csai-managed", "name": "csai-managed", "input": ["text"], "reasoning": true}]
    },
    "zg-model-1": {
      "name": "Custom Reviewer",
      "baseUrl": "https://example.com/v1",
      "apiKey": "custom-key",
      "api": "openai-completions",
      "models": [{"id": "qwen-max"}]
    }
  }
}`
	if err := os.WriteFile(modelsFile, []byte(userEdited), 0600); err != nil {
		t.Fatal(err)
	}

	// Generation 2: CSAI switched default channel to Anthropic and restarted Sentinel.
	spec.Model.Templates[0].Values = map[string]string{
		"/providers/zg-endpoint/baseUrl":       "http://127.0.0.1:41902",
		"/providers/zg-endpoint/apiKey":        "csai_p_gen2",
		"/providers/zg-endpoint/api":           "anthropic-messages",
		"/providers/zg-endpoint/models/0/id":   "csai-managed",
		"/providers/zg-endpoint/models/0/name": "csai-managed",
	}
	if _, _, err := renderModelConfig(spec); err != nil {
		t.Fatalf("gen2 renderModelConfig: %v", err)
	}
	raw2, err := os.ReadFile(modelsFile)
	if err != nil {
		t.Fatal(err)
	}
	var doc2 map[string]map[string]any
	if err := json.Unmarshal(raw2, &doc2); err != nil {
		t.Fatal(err)
	}
	if doc2["providers"]["zg-model-1"] == nil {
		t.Fatal("merge dropped user-added provider zg-model-1")
	}
	zg2 := doc2["providers"]["zg-endpoint"].(map[string]any)
	if zg2["name"] != "My Primary Model" {
		t.Fatalf("merge overwrote user-customized name: %v", zg2["name"])
	}
	if zg2["apiKey"] != "csai_p_gen2" || zg2["api"] != "anthropic-messages" || zg2["baseUrl"] != "http://127.0.0.1:41902" {
		t.Fatalf("merge did not refresh gateway credentials: %+v", zg2)
	}
}

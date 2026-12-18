package handler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cyberstrike-ai/internal/config"

	"go.uber.org/zap"
)

// A tool's enabled flag must be written back even when its file name differs
// from its declared name (query-execution-result.yaml declares query_execution_result).
func TestSaveConfigWritesEnabledToToolFileByDeclaredName(t *testing.T) {
	dir := t.TempDir()
	toolsDir := filepath.Join(dir, "tools")
	if err := os.Mkdir(toolsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	toolPath := filepath.Join(toolsDir, "query-execution-result.yaml")
	if err := os.WriteFile(toolPath, []byte("name: \"query_execution_result\"\ncommand: \"internal:query_execution_result\"\nenabled: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("security:\n  tools_dir: tools\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for i := range cfg.Security.Tools {
		if cfg.Security.Tools[i].Name == "query_execution_result" {
			cfg.Security.Tools[i].Enabled = false
			found = true
		}
	}
	if !found {
		t.Fatalf("tool not loaded: %+v", cfg.Security.Tools)
	}

	h := &ConfigHandler{configPath: cfgPath, config: cfg, logger: zap.NewNop()}
	if err := h.saveConfig(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(toolPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "enabled: false") {
		t.Fatalf("enabled flag not persisted:\n%s", data)
	}
	if _, err := os.Stat(filepath.Join(toolsDir, "query_execution_result.yaml")); !os.IsNotExist(err) {
		t.Fatal("saveConfig must not create a second file under the declared name")
	}
}

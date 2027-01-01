package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"sync"

	"cyberstrike-ai/internal/audit"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/security"
	"cyberstrike-ai/internal/storage"
	"go.uber.org/zap/zapcore"
	"gopkg.in/yaml.v3"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"cyberstrike-ai/internal/config"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func storagePatchRequest(r http.Handler, body, base string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest("PUT", "/api/config", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if base != "" {
		req.Header.Set("X-Storage-Base", base)
	}
	r.ServeHTTP(w, req)
	return w
}

func TestStoragePolicyFailedSaveLeavesMemoryUnchanged(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "settings.yaml")
	if err := os.WriteFile(file, []byte("storage: [\n"), 0600); err != nil {
		t.Fatal(err)
	}
	interval, days := 17, 24
	cfg := &config.Config{Storage: config.StorageConfig{IntervalMinutes: &interval, Categories: map[string]config.StorageCategoryConfig{"chat_uploads": {RetentionDays: &days}}}}
	h := &ConfigHandler{configPath: file, config: cfg, logger: zap.NewNop()}
	r := gin.New()
	r.PUT("/api/config", h.UpdateConfig)
	w := storagePatchRequest(r, `{"storage":{"auto_clean":true,"interval_minutes":90,"categories":{"chat_uploads":{"retention_days":1}}}}`, "")
	if w.Code != 500 {
		t.Fatalf("invalid file: %d", w.Code)
	}
	if cfg.Storage.AutoCleanEffective() || cfg.Storage.IntervalMinutesEffective() != 17 || cfg.Storage.CategoryRetentionDays("chat_uploads") != 24 {
		t.Error("failed save published a new retention policy")
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "storage: [\n" {
		t.Fatal("original was changed on parse failure")
	}
}

const settingsFixture = `# operator note
display:
  theme: violet # keep this
private_placeholder: local-test-sentinel
storage:
  auto_clean: false
  interval_minutes: 36
  categories:
    chat_uploads:
      enabled: true
      retention_days: 75
      future: keep
    future:
      retention_days: 12
`

func policyFixture(t *testing.T) (*ConfigHandler, *gin.Engine, *bytes.Buffer) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "settings.yaml")
	if err := os.WriteFile(p, []byte(settingsFixture), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	if err := yaml.Unmarshal([]byte(settingsFixture), cfg); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	logger := zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig()), zapcore.AddSync(&logs), zap.InfoLevel))
	h := &ConfigHandler{configPath: p, config: cfg, logger: logger}
	r := gin.New()
	r.PUT("/api/config", h.UpdateConfig)
	r.GET("/api/storage/meta", NewStorageHandler(nil, cfg, logger).Meta)
	return h, r, &logs
}

func readSettingsTestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestStoragePolicyPatchAndReload(t *testing.T) {
	h, r, logs := policyFixture(t)
	svc := storage.NewService(nil, h.config, zap.NewNop())
	w := storagePatchRequest(r, `{"storage":{"interval_minutes":2,"orphan_grace_days":-1,"active_grace_hours":0,"categories":{"chat_uploads":{"enabled":false,"retention_days":0},"not_registered":{"retention_days":2}}}}`, `{"interval_minutes":36}`)
	if w.Code != 200 || w.Body.String() != `{"message":"配置已更新"}` {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	fresh := readSettingsTestFile(t, h.configPath)
	for _, s := range []string{"# operator note", "theme: violet # keep this", "future: keep", "retention_days: 12", "private_placeholder: local-test-sentinel"} {
		if !strings.Contains(fresh, s) {
			t.Fatal("unrelated setting or comment lost")
		}
	}
	if strings.Contains(fresh, "not_registered") || strings.Contains(logs.String()+w.Body.String(), "local-test-sentinel") {
		t.Fatal("unexpected field or private value in output")
	}
	if readSettingsTestFile(t, h.configPath+".backup") != settingsFixture {
		t.Fatal("backup did not match original bytes")
	}
	for _, f := range []string{h.configPath, h.configPath + ".backup"} {
		info, err := os.Stat(f)
		if err != nil {
			t.Fatalf("stat %s: %v", f, err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
			t.Fatal("unexpected permissions")
		}
	}
	var reloaded config.Config
	if err := yaml.Unmarshal([]byte(fresh), &reloaded); err != nil {
		t.Fatal(err)
	}
	got := h.config.StorageSnapshot()
	if !reflect.DeepEqual(reloaded.Storage, got) || got.CategoryEnabled("chat_uploads") || got.CategoryRetentionDays("chat_uploads") != 0 ||
		got.OrphanGraceDaysEffective() != 0 || got.ActiveGraceHoursEffective() != 1 || svc.AutoCleanEnabled() || svc.Interval().Minutes() != 5 {
		t.Fatal("file, effective reader and published policy disagree")
	}
	meta := restSemanticsRequest(r, "GET", "/api/storage/meta")
	var data config.StorageConfig
	var response struct {
		Interval int `json:"interval_minutes"`
	}
	if err := json.Unmarshal(meta.Body.Bytes(), &response); err != nil || response.Interval != 5 {
		t.Fatal("metadata disagrees")
	}
	if err := json.Unmarshal([]byte(`{"interval_minutes":36}`), &data); err != nil {
		t.Fatal(err)
	}
	if err := h.saveStoragePolicy(data, config.StorageConfig{}); err != nil {
		t.Fatal(err)
	}
	if h.config.StorageSnapshot().CategoryEnabled("chat_uploads") {
		t.Fatal("partial update overwrote explicit false")
	}
}

func TestStoragePolicyRejectsStaleInvalidAndDenied(t *testing.T) {
	h, r, logs := policyFixture(t)
	db := newRESTSemanticsDB(t)
	records := audit.NewService(db, h.config, zap.NewNop())
	h.SetAudit(records)
	if w := storagePatchRequest(r, `{"storage":{"interval_minutes":"invalid"}}`, ""); w.Code != 400 {
		t.Errorf("bad type: %d", w.Code)
	}
	if w := storagePatchRequest(r, `{"storage":{"auto_clean":true}}`, "{"); w.Code != 400 {
		t.Errorf("bad baseline: %d", w.Code)
	}
	if w := storagePatchRequest(r, `{"storage":{"interval_minutes":90}}`, `{"interval_minutes":20}`); w.Code != 400 {
		t.Errorf("stale edit: %d", w.Code)
	}
	restricted := gin.New()
	restricted.Use(func(c *gin.Context) {
		c.Set(security.ContextSessionKey, security.Session{UserID: "viewer", Scope: database.RBACScopeAll, Permissions: map[string]bool{"config:read": true}})
	}, security.RBACMiddlewareWithDenyHook(db, func(c *gin.Context, reason, permission string) {
		records.RecordFail(c, "rbac", "access_denied", "denied", map[string]any{"permission": permission, "reason": reason})
	}))
	restricted.PUT("/api/config", h.UpdateConfig)
	if w := storagePatchRequest(restricted, `{"storage":{"auto_clean":true}}`, ""); w.Code != 403 {
		t.Errorf("denied: %d", w.Code)
	}
	count, err := db.CountAuditLogs(database.ListAuditLogsFilter{Action: "access_denied", Result: "failure"})
	if err != nil || count != 1 {
		t.Fatalf("denial records: %d %v", count, err)
	}
	if readSettingsTestFile(t, h.configPath) != settingsFixture || h.config.StorageSnapshot().AutoCleanEffective() || h.config.StorageSnapshot().IntervalMinutesEffective() != 36 ||
		strings.Contains(logs.String(), "local-test-sentinel") {
		t.Fatal("rejected write changed policy or leaked private data")
	}
}

func TestStoragePolicyFileFailureBoundaries(t *testing.T) {
	for _, step := range []string{"backup", "verify", "replace", "outside edit", "multiple documents", "non-mapping", "invalid policy"} {
		t.Run(step, func(t *testing.T) {
			h, r, logs := policyFixture(t)
			expect := settingsFixture
			switch step {
			case "backup":
				if err := os.Mkdir(h.configPath+".backup", 0700); err != nil {
					t.Fatal(err)
				}
			case "verify", "outside edit":
				f, err := openSettingsFile(h.configPath)
				if err != nil {
					t.Fatal(err)
				}
				denied := errors.New("readback rejected")
				err = f.save(true, func(doc *yaml.Node) error {
					if step == "verify" {
						return denied
					}
					expect += "# manual edit\n"
					return os.WriteFile(h.configPath, []byte(expect), 0600)
				})
				if (step == "verify" && !errors.Is(err, denied)) || (step == "outside edit" && !errors.Is(err, errSettingsConflict)) {
					t.Fatalf("error: %v", err)
				}
			case "replace":
				if err := replaceSettings(filepath.Dir(h.configPath), []byte("staged"), 0600, nil); err == nil {
					t.Fatal("replaced directory")
				}
			default:
				expect = map[string]string{"multiple documents": "a: 1\n---\nb: 2\n", "non-mapping": "- a\n", "invalid policy": "storage:\n  interval_minutes: local-test-sentinel\n"}[step]
				if err := os.WriteFile(h.configPath, []byte(expect), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if step != "verify" && step != "replace" && step != "outside edit" {
				w := storagePatchRequest(r, `{"storage":{"auto_clean":true}}`, "")
				if w.Code != 500 || strings.Contains(w.Body.String()+logs.String(), "local-test-sentinel") {
					t.Fatalf("unexpected error or leaked content: %d", w.Code)
				}
			}
			if readSettingsTestFile(t, h.configPath) != expect || h.config.StorageSnapshot().AutoCleanEffective() {
				t.Fatal("published state changed")
			}
			if matches, err := filepath.Glob(filepath.Join(filepath.Dir(h.configPath), ".settings-*")); err != nil || len(matches) != 0 {
				t.Fatalf("staged file leak: %v", matches)
			}
		})
	}
}

func TestStoragePolicyInterleavedSaves(t *testing.T) {
	for _, order := range []string{"section first", "policy first", "parallel"} {
		t.Run(order, func(t *testing.T) {
			h, r, _ := policyFixture(t)
			section := func() {
				if err := saveConfigSection(h.configPath, "display", map[string]string{"theme": "mint"}); err != nil {
					t.Error(err)
				}
			}
			policy := func() {
				if w := storagePatchRequest(r, `{"storage":{"interval_minutes":50}}`, `{"interval_minutes":36}`); w.Code != 200 {
					t.Errorf("save: %d", w.Code)
				}
			}
			switch order {
			case "section first":
				section()
				policy()
			case "policy first":
				policy()
				section()
			default:
				var wg sync.WaitGroup
				for _, fn := range []func(){section, policy} {
					wg.Add(1)
					go func() { defer wg.Done(); fn() }()
				}
				wg.Wait()
			}
			if w := storagePatchRequest(r, `{"storage":{"auto_clean":true}}`, `{"auto_clean":false}`); w.Code != 200 {
				t.Fatalf("disjoint patch: %d", w.Code)
			}
			if w := storagePatchRequest(r, `{"storage":{"interval_minutes":90}}`, `{"interval_minutes":36}`); w.Code != 400 {
				t.Fatalf("stale overwrite: %d", w.Code)
			}
			text := readSettingsTestFile(t, h.configPath)
			if !strings.Contains(text, "mint") || !strings.Contains(text, "interval_minutes: 50") || !strings.Contains(text, "auto_clean: true") {
				t.Fatal("lost a concurrent change")
			}
			if w := storagePatchRequest(r, `{"storage":{"interval_minutes":36}}`, `{"interval_minutes":50}`); w.Code != 200 {
				t.Fatalf("revert: %d", w.Code)
			}
			if !strings.Contains(readSettingsTestFile(t, h.configPath), "mint") || !h.config.StorageSnapshot().AutoCleanEffective() {
				t.Fatal("rollback lost a later edit")
			}
		})
	}
}

func TestStoragePolicyFullSavePreservesDiskEdits(t *testing.T) {
	h, _, _ := policyFixture(t)
	edited := strings.Replace(settingsFixture, "interval_minutes: 36", "interval_minutes: 55", 1)
	if err := os.WriteFile(h.configPath, []byte(edited), 0600); err != nil {
		t.Fatal(err)
	}
	if err := h.saveConfig(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readSettingsTestFile(t, h.configPath), "interval_minutes: 55") {
		t.Fatal("unrelated save overwrote a manual policy change")
	}
	zero := 0
	patch := config.StorageConfig{OrphanGraceDays: &zero}
	if err := h.saveConfigWithStorage(&patch); err != nil {
		t.Fatal(err)
	}
	state := h.config.StorageSnapshot()
	if state.IntervalMinutesEffective() != 55 || state.OrphanGraceDaysEffective() != 0 || state.CategoryRetentionDays("chat_uploads") != 75 {
		t.Fatal("mixed save did not merge latest settings")
	}
	if got := (UpdateConfigRequest{Storage: &patch, Tools: []ToolEnableStatus{}}).storageOnly(); got {
		t.Fatal("mixed request routed to storage-only path")
	}
}

func TestStoragePolicyConcurrentSameField(t *testing.T) {
	h, r, _ := policyFixture(t)
	start := make(chan struct{})
	result := make(chan int, 2)
	for _, value := range []string{"62", "63"} {
		go func() {
			<-start
			w := storagePatchRequest(r, `{"storage":{"interval_minutes":`+value+`}}`, `{"interval_minutes":36}`)
			result <- w.Code
		}()
	}
	close(start)
	a, b := <-result, <-result
	if !((a == 200 && b == 400) || (a == 400 && b == 200)) {
		t.Fatalf("want one save and one conflict, got %d and %d", a, b)
	}
	var cfg config.Config
	if err := yaml.Unmarshal([]byte(readSettingsTestFile(t, h.configPath)), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Storage.IntervalMinutesEffective() != h.config.StorageSnapshot().IntervalMinutesEffective() {
		t.Fatal("memory differs from disk")
	}
}

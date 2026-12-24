package handler

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cyberstrike-ai/internal/audit"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/security"
	"cyberstrike-ai/internal/storage"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func storageCleanupFixture(t *testing.T, write bool) (*gin.Engine, *database.DB, string) {
	t.Helper()
	h, _, _ := policyFixture(t)
	db := newRESTSemanticsDB(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "2020-01-01", "_manual", "sample.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("temporary document"), 0600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	old := now.AddDate(-2, 0, 0)
	for _, p := range []string{path, filepath.Dir(path), filepath.Dir(filepath.Dir(path))} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	cleaner := storage.NewCleaner(storage.Options{Config: h.config, Paths: storage.Paths{ChatUploads: dir}, Now: func() time.Time { return now }, Logger: zap.NewNop()})
	sh := NewStorageHandler(cleaner, h.config, zap.NewNop())
	sh.SetAudit(audit.NewService(db, h.config, zap.NewNop()))
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set(security.ContextSessionKey, security.Session{UserID: "operator", Username: "operator", Scope: database.RBACScopeAll, Permissions: map[string]bool{"storage:read": true, "storage:write": write}})
	}, security.RBACMiddleware(db))
	r.GET("/api/storage/meta", sh.Meta)
	r.GET("/api/storage/status", sh.Status)
	r.POST("/api/storage/cleanup", sh.Cleanup)
	return r, db, path
}

func TestStorageManualConfirmation(t *testing.T) {
	r, db, file := storageCleanupFixture(t, true)
	get := restSemanticsRequest(r, "GET", "/api/storage/status?refresh=1")
	var status storage.Report
	if err := json.Unmarshal(get.Body.Bytes(), &status); err != nil || get.Code != 200 || status.Totals.ReclaimableUnits != 1 {
		t.Fatalf("status %d totals=%+v %v", get.Code, status.Totals, err)
	}
	for _, tc := range []struct {
		body    string
		code    int
		removed int
	}{
		{"", 200, 0},
		{`{}`, 200, 0},
		{`{"confirm":true}`, 200, 0},
		{`{"dry_run":true,"confirm":true}`, 200, 0},
		{`{"dry_run":null,"confirm":true}`, 200, 0},
		{`{"dry_run":false}`, 400, 0},
		{`{"dry_run":false,"confirm":false}`, 400, 0},
		{`{"categories":["unknown"]}`, 400, 0},
		{`{"dry_run":false,"confirm":true,"categories":["unknown"]}`, 400, 0},
		{`{"dry_run":"false","confirm":true}`, 400, 0},
		{`{"dry_run":false,"confirm":true} {}`, 400, 0},
		{`{"dry_run":false,"confirm":true} trailing`, 400, 0},
		{`{"dry_run":true,"categories":["chat_uploads"]}`, 200, 0},
		{`{"dry_run":false,"confirm":true,"categories":["chat_uploads"]}`, 200, 1},
	} {
		req := httptest.NewRequest("POST", "/api/storage/cleanup", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.code {
			t.Fatalf("unexpected response %d for %s", w.Code, tc.body)
		}
		committed := tc.removed > 0
		if w.Code == 200 {
			var rep storage.Report
			if err := json.Unmarshal(w.Body.Bytes(), &rep); err != nil || rep.DryRun == committed || rep.Totals.ReclaimableUnits != 1 || rep.Totals.RemovedUnits != tc.removed {
				t.Fatalf("unexpected confirmation outcome %s: %+v", tc.body, rep.Totals)
			}
		}
		if data, err := os.ReadFile(file); committed && !os.IsNotExist(err) || !committed && (err != nil || string(data) != "temporary document") {
			t.Fatalf("file outcome does not match confirmation %q", tc.body)
		}
		n, err := db.CountAuditLogs(database.ListAuditLogsFilter{Category: "storage"})
		if err != nil || n != int64(tc.removed) {
			t.Fatalf("audits %d for %q, %v", n, tc.body, err)
		}
	}
}

func TestStorageReadOnlyRejectsCleanup(t *testing.T) {
	r, db, file := storageCleanupFixture(t, false)
	req := httptest.NewRequest("POST", "/api/storage/cleanup", strings.NewReader(`{"dry_run":false,"confirm":true}`))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatalf("unexpected status %d", w.Code)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	if n, err := db.CountAuditLogs(database.ListAuditLogsFilter{Category: "storage"}); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

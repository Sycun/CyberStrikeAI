package audit

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/security"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func newTestAuditDB(t *testing.T) *database.DB {
	t.Helper()
	db, err := database.NewDB(filepath.Join(t.TempDir(), "audit-test.db"), zap.NewNop())
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestSanitizeDetailRedactsSecretsAndBoundsSize(t *testing.T) {
	if SanitizeDetail(nil, 1024) != nil {
		t.Fatal("expected nil detail to remain nil")
	}
	raw := map[string]interface{}{
		"username":      "alice",
		"Password":      "s3cr3t",
		"nested":        map[string]interface{}{"bearer_token": "tok-123", "safe": 42},
		"api_key_items": []interface{}{"k1", "k2"},
		"items":         []interface{}{map[string]interface{}{"client_secret": "s1", "ok": 1}},
	}
	got := SanitizeDetail(raw, 4096)
	if got["username"] != "alice" {
		t.Fatalf("safe field altered: %+v", got)
	}
	if got["Password"] != "***" || got["api_key_items"] != "***" {
		t.Fatalf("sensitive keys not redacted: %+v", got)
	}
	nested := got["nested"].(map[string]interface{})
	if nested["bearer_token"] != "***" || nested["safe"] != 42 {
		t.Fatalf("nested sanitization mismatch: %+v", nested)
	}
	arr := got["items"].([]interface{})
	item0 := arr[0].(map[string]interface{})
	if item0["client_secret"] != "***" || item0["ok"] != 1 {
		t.Fatalf("slice map sanitization mismatch: %+v", item0)
	}

	oversize := SanitizeDetail(map[string]interface{}{"payload": strings.Repeat("x", 512)}, 64)
	if oversize["_truncated"] != true {
		t.Fatalf("expected truncated marker, got %+v", oversize)
	}
	preview, _ := oversize["_preview"].(string)
	if len(preview) != 64 {
		t.Fatalf("preview length = %d, want 64", len(preview))
	}
}

func TestServiceRecordThrottlesAuthFailuresAndPurgesExpired(t *testing.T) {
	db := newTestAuditDB(t)
	cfg := &config.Config{
		Audit: config.AuditConfig{
			RetentionDays:              7,
			MaxDetailBytes:             2048,
			AuthFailureCooldownSeconds: 60,
		},
	}
	svc := NewService(db, cfg, zap.NewNop())
	if !svc.Enabled() || svc.RetentionDays() != 7 {
		t.Fatalf("unexpected service config: enabled=%v retention=%d", svc.Enabled(), svc.RetentionDays())
	}

	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	req.RemoteAddr = "198.51.100.7:54321"
	req.Header.Set("User-Agent", strings.Repeat("U", 600))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = req
	c.Set(security.ContextUsernameKey, "bob")
	c.Set(security.ContextAuthTokenKey, "raw-session-token-secret")

	// First login failure from IP should be recorded; immediate duplicate should be throttled.
	svc.RecordFail(c, "auth", "login", "incorrect password", map[string]interface{}{"password": "bad"})
	svc.RecordFail(c, "auth", "login", "incorrect password", map[string]interface{}{"password": "bad2"})

	// Non-throttled action must always record.
	svc.RecordOK(c, "project", "update", "update project", "project", "proj-1", map[string]interface{}{"name": "demo"})

	rows, err := db.ListAuditLogs(database.ListAuditLogsFilter{Limit: 20})
	if err != nil {
		t.Fatalf("ListAuditLogs: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 audit rows (1 throttled), got %d", len(rows))
	}

	var loginRow *database.AuditLog
	for _, r := range rows {
		if r.Action == "login" {
			loginRow = r
		}
	}
	if loginRow == nil {
		t.Fatal("missing login failure audit row")
	}
	if loginRow.Level != "warn" || loginRow.Actor != "bob" {
		t.Fatalf("unexpected level/actor: %+v", loginRow)
	}
	if loginRow.SessionHint == "" || strings.Contains(loginRow.SessionHint, "secret") {
		t.Fatalf("session hint leaked or empty: %q", loginRow.SessionHint)
	}
	if len(loginRow.UserAgent) != 512 {
		t.Fatalf("user agent not capped at 512 bytes: %d", len(loginRow.UserAgent))
	}
	if loginRow.Detail["password"] != "***" {
		t.Fatalf("detail secret not redacted: %+v", loginRow.Detail)
	}

	// Insert an expired row and verify PurgeExpired removes only old records.
	old := &database.AuditLog{
		ID:        "audit_expired_row",
		CreatedAt: time.Now().AddDate(0, 0, -10),
		Level:     "info",
		Category:  "system",
		Action:    "boot",
		Result:    "success",
		Actor:     "admin",
		Message:   "old boot",
	}
	if err := db.AppendAuditLog(old); err != nil {
		t.Fatalf("AppendAuditLog: %v", err)
	}
	svc.PurgeExpired()
	if _, err := db.GetAuditLogByID(old.ID); err == nil {
		t.Fatal("expected expired audit row to be purged")
	}
	remaining, err := db.CountAuditLogs(database.ListAuditLogsFilter{})
	if err != nil || remaining != 2 {
		t.Fatalf("remaining rows after purge = %d, %v; want 2", remaining, err)
	}

	// Explicit disable stops recording.
	disabled := false
	cfg.Audit.Enabled = &disabled
	svc.RecordOK(c, "project", "create", "should not be written", "project", "proj-2", nil)
	afterDisable, _ := db.CountAuditLogs(database.ListAuditLogsFilter{})
	if afterDisable != 2 {
		t.Fatalf("disabled audit service still wrote row: count=%d", afterDisable)
	}
}

func TestApplyResourceAvailability(t *testing.T) {
	db := newTestAuditDB(t)

	deletedLog := &database.AuditLog{Action: "delete", ResourceType: "conversation", ResourceID: "conv-deleted"}
	ApplyResourceAvailability(db, deletedLog)
	if deletedLog.ResourceAvailable == nil || *deletedLog.ResourceAvailable {
		t.Fatalf("delete action must mark ResourceAvailable=false, got %v", deletedLog.ResourceAvailable)
	}

	missingConv := &database.AuditLog{Action: "create", ResourceType: "conversation", ResourceID: "conv-missing-id"}
	ApplyResourceAvailability(db, missingConv)
	if missingConv.ResourceAvailable == nil || *missingConv.ResourceAvailable {
		t.Fatalf("non-existent conversation must mark ResourceAvailable=false, got %v", missingConv.ResourceAvailable)
	}
}

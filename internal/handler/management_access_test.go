package handler

import (
	"strings"
	"testing"

	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/security"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func TestManagementAccessFollowsPermission(t *testing.T) {
	db := newRESTSemanticsDB(t)
	if _, err := db.Exec(`INSERT INTO audit_logs(id,created_at,category,action,result,actor,message)
 VALUES ('a',CURRENT_TIMESTAMP,'settings','read','success','alice','personal notice'),('b',CURRENT_TIMESTAMP,'settings','read','success','bob','private notice')`); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	perms := map[string]bool{"rbac:read": true, "config:write": true, "audit:read": true}
	r.Use(func(c *gin.Context) {
		c.Set(security.ContextSessionKey, security.Session{UserID: "alice", Username: "alice", Scope: database.RBACScopeAll, Permissions: perms, PermissionScopes: map[string]string{"config:write": "assigned", "audit:read": "own", "update:apply": "own"}})
	}, security.RBACMiddleware(db))
	g := r.Group("/api")
	directory := NewRBACHandler(db, zap.NewNop())
	g.GET("/rbac/roles", directory.ListRoles)
	g.GET("/rbac/users", directory.ListUsers)
	g.POST("/rbac/roles", directory.CreateRole)
	g.POST("/rbac/users", directory.CreateUser)
	RegisterAuditRoutes(g, NewAuditHandler(db, nil, zap.NewNop()))
	// A rejected request must never invoke the operation.
	denied := func(*gin.Context) { t.Error("unexpected global write") }
	g.POST("/config/backup/export", denied)
	g.POST("/config/backup/inspect", denied)
	g.PUT("/config/operations", denied)
	g.POST("/system/update/apply", denied)
	perms["update:apply"] = true
	for _, p := range []string{"/rbac/roles", "/rbac/users"} {
		if w := restSemanticsRequest(r, "GET", "/api"+p); w.Code != 200 {
			t.Fatalf("%s read %d", p, w.Code)
		}
		if w := restSemanticsRequest(r, "POST", "/api"+p); w.Code != 403 {
			t.Fatalf("%s write %d", p, w.Code)
		}
	}
	for _, p := range []string{"/config/backup/export", "/config/backup/inspect", "/config/operations", "/system/update/apply"} {
		method := "POST"
		if p == "/config/operations" {
			method = "PUT"
		}
		if w := restSemanticsRequest(r, method, "/api"+p); w.Code != 403 {
			t.Fatalf("%s status %d", p, w.Code)
		}
	}
	for _, suffix := range []string{"", "&format=csv"} {
		w := restSemanticsRequest(r, "GET", "/api/audit/logs/export?actor=bob"+suffix)
		if w.Code != 200 || strings.Contains(w.Body.String(), "private notice") || !strings.Contains(w.Body.String(), "personal notice") {
			t.Fatalf("unexpected export scope %s", suffix)
		}
	}
	delete(perms, "rbac:read")
	delete(perms, "audit:read")
	for _, p := range []string{"/rbac/users", "/rbac/roles", "/audit/logs", "/audit/logs/export", "/audit/logs/export?format=csv", "/audit/summary", "/audit/logs/a"} {
		if w := restSemanticsRequest(r, "GET", "/api"+p); w.Code != 403 {
			t.Fatalf("revoked access: %s status %d", p, w.Code)
		}
	}
	if n, err := db.CountAuditLogs(database.ListAuditLogsFilter{}); err != nil || n != 2 {
		t.Fatal("read altered logs", n, err)
	}
}

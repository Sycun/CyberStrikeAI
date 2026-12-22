package handler

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/security"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func auditFixtureRouter(db *database.DB, name, scope string) *gin.Engine {
	h := NewAuditHandler(db, nil, zap.NewNop())
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set(security.ContextSessionKey, security.Session{UserID: name, Username: name, Scope: scope, Permissions: map[string]bool{"audit:read": true}})
	}, security.RBACMiddleware(db))
	RegisterAuditRoutes(r.Group("/api"), h)
	return r
}

func TestAuditExportBoundaries(t *testing.T) {
	db := newRESTSemanticsDB(t)
	if _, err := db.Exec(`WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n<4999)
		INSERT INTO audit_logs(id,created_at,category,action,result,actor,message,detail_json)
		SELECT printf('row-%05d',n),'2026-10-01T12:00:00Z','settings','update','success','reader','a,b','{"private_key":"***"}' FROM seq`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO audit_logs(id,created_at,category,action,result,actor,message) VALUES('other','2026-10-05T12:00:00Z','settings','update','failure','other','other-actor')`); err != nil {
		t.Fatal(err)
	}
	r := auditFixtureRouter(db, "reader", database.RBACScopeOwn)
	for _, n := range []int{4999, 5000, 5001} {
		if n > 4999 {
			if _, err := db.Exec(`INSERT INTO audit_logs(id,created_at,category,action,result,actor,message,detail_json) VALUES(?,'2026-10-01T12:00:00Z','settings','update','success','reader','a,b','{"private_key":"***"}')`, fmt.Sprintf("row-%05d", n)); err != nil {
				t.Fatal(err)
			}
		}
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			path := "/api/audit/logs/export?actor=other&page=3&page_size=1"
			w := restSemanticsRequest(r, http.MethodGet, path)
			var out struct {
				Logs       []*database.AuditLog
				ExportedAt string `json:"exported_at"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 || out.ExportedAt == "" || !strings.Contains(w.Header().Get("Content-Disposition"), "audit-logs.json") {
				t.Fatalf("invalid JSON export: %d %v", w.Code, err)
			}
			c := restSemanticsRequest(r, http.MethodGet, path+"&format=csv")
			rows, err := csv.NewReader(c.Body).ReadAll()
			if err != nil || c.Code != 200 || len(rows) == 0 || len(rows[0]) != 12 || !strings.Contains(c.Header().Get("Content-Disposition"), ".csv") {
				t.Fatalf("invalid CSV export: %d %v", c.Code, err)
			}
			want := min(5000, n)
			if len(out.Logs) != want || len(rows) != want+1 {
				t.Fatalf("JSON=%d CSV=%d want %d", len(out.Logs), len(rows)-1, want)
			}
			for i, row := range out.Logs {
				id := fmt.Sprintf("row-%05d", n-i)
				if row.ID != id || rows[i+1][0] != id || row.Actor != "reader" || rows[i+1][6] != "reader" || row.Message != rows[i+1][11] || row.Detail["private_key"] != "***" {
					t.Fatalf("unexpected record at %d: %s, %s", i, row.ID, rows[i+1][0])
				}
			}
		})
	}
}

func TestAuditHistoryAccess(t *testing.T) {
	db := newRESTSemanticsDB(t)
	if _, err := db.Exec(`WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n<103)
 INSERT INTO audit_logs(id,created_at,category,action,result,actor,message,detail_json)
 SELECT printf('note-%03d',n),'2026-10-01T23:59:59Z','settings','update','success','alice','preference','{"nested":[{"api_key":"synthetic-unmasked","name":"example"}]}' FROM seq`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO audit_logs(id,created_at,category,action,result,actor,message)
 VALUES('other','2026-10-02 00:00:00','settings','update','failure','bob','other-user')`); err != nil {
		t.Fatal(err)
	}
	own := auditFixtureRouter(db, "alice", database.RBACScopeOwn)
	all := auditFixtureRouter(db, "bob", database.RBACScopeAll)
	for _, test := range []struct {
		r                           *gin.Engine
		suffix                      string
		page, size, total, start, n int
	}{
		{own, "?actor=bob", 1, 20, 103, 103, 20},
		{own, "?page=0&page_size=no", 1, 20, 103, 103, 20},
		{own, "?page_size=100", 1, 100, 103, 103, 100},
		{own, "?page_size=101&page=2", 2, 100, 103, 3, 3},
		{all, "?actor=alice&page=2", 2, 20, 103, 83, 20},
		{all, "?until=2026-10-01T23:59:59Z&since=2026-10-01T23:59:59Z", 1, 20, 103, 103, 20},
		{all, "?page=3&page_size=100", 3, 100, 104, 0, 0},
	} {
		w := restSemanticsRequest(test.r, "GET", "/api/audit/logs"+test.suffix)
		var out struct {
			Logs        []*database.AuditLog
			Total, Page int
			Size        int `json:"page_size"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 || len(out.Logs) != test.n || out.Total != test.total || out.Page != test.page || out.Size != test.size || strings.Contains(w.Body.String(), "synthetic-unmasked") {
			t.Fatalf("list %q: %d count=%d total=%d page=%d size=%d err=%v", test.suffix, w.Code, len(out.Logs), out.Total, out.Page, out.Size, err)
		}
		for i, row := range out.Logs {
			if row.ID != fmt.Sprintf("note-%03d", test.start-i) || row.Actor != "alice" {
				t.Fatalf("order %s at %d: %s", test.suffix, i, row.ID)
			}
		}
	}
	for _, test := range []struct {
		r    *gin.Engine
		id   string
		code int
	}{
		{own, "note-001", 200}, {own, "other", 403}, {all, "other", 200}, {all, "note-001", 200}, {own, "missing", 404},
	} {
		w := restSemanticsRequest(test.r, "GET", "/api/audit/logs/"+test.id)
		if w.Code != test.code || strings.Contains(w.Body.String(), "synthetic-unmasked") || (test.code == 200 && test.id == "note-001" && (!strings.Contains(w.Body.String(), `"api_key":"***"`) || !strings.Contains(w.Body.String(), `"name":"example"`))) {
			t.Fatalf("detail %s: %d", test.id, w.Code)
		}
	}
	row, err := db.GetAuditLogByID("note-001")
	if err != nil || !strings.Contains(fmt.Sprint(row.Detail), "synthetic-unmasked") {
		t.Fatal("read modified stored evidence", err)
	}
}

func TestAuditSummaryExportScope(t *testing.T) {
	db := newRESTSemanticsDB(t)
	if _, err := db.Exec(`INSERT INTO audit_logs(id,created_at,category,action,result,actor,message,detail_json)
 VALUES('first','2020-01-01 23:59:59','settings','update','success','alice','one','{"password":"synthetic-unmasked"}'),
 ('second','2020-01-02T08:00:00+08:00','settings','update','failure','bob','two','{}')`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		scope, name, suffix string
		total, fail         int
		filtered            bool
		actors              string
	}{
		{database.RBACScopeOwn, "alice", "?actor=bob", 1, 0, false, "alice"},
		{database.RBACScopeAll, "bob", "?", 2, 1, false, "bob,alice"},
		{database.RBACScopeAll, "bob", "?actor=alice", 1, 0, false, "alice"},
		{database.RBACScopeAll, "bob", "?result=success", 1, 1, true, "alice"},
		{database.RBACScopeAll, "bob", "?since=2020-01-02T00:00:00Z&until=2020-01-02T00:00:00Z", 1, 1, true, "bob"},
	} {
		r := auditFixtureRouter(db, tc.name, tc.scope)
		w := restSemanticsRequest(r, "GET", "/api/audit/summary"+tc.suffix)
		var s struct {
			Total, Failures int
			Recent          int  `json:"recent_7d"`
			Filtered        bool `json:"has_filters"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil || w.Code != 200 || s.Total != tc.total || s.Failures != tc.fail || s.Recent != 0 || s.Filtered != tc.filtered {
			t.Fatalf("summary %q: %+v %v", tc.suffix, s, err)
		}
		path := "/api/audit/logs/export" + tc.suffix
		w = restSemanticsRequest(r, "GET", path)
		var body struct{ Logs []*database.AuditLog }
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != 200 || len(body.Logs) != tc.total || strings.Contains(w.Body.String(), "synthetic-unmasked") {
			t.Fatalf("export %q: %d, %v", tc.suffix, w.Code, err)
		}
		csvResp := restSemanticsRequest(r, "GET", path+"&format=csv")
		rows, err := csv.NewReader(csvResp.Body).ReadAll()
		if err != nil || len(rows) != tc.total+1 || csvResp.Code != 200 {
			t.Fatalf("csv %q: %v", tc.suffix, err)
		}
		for i, actor := range strings.Split(tc.actors, ",") {
			if body.Logs[i].Actor != actor || rows[i+1][6] != actor || rows[i+1][0] != body.Logs[i].ID {
				t.Fatalf("actor mismatch %s row %d", tc.suffix, i)
			}
		}
	}
	// No session, even if an embedding caller accidentally omits the authorization middleware.
	r := gin.New()
	RegisterAuditRoutes(r.Group("/api"), NewAuditHandler(db, nil, zap.NewNop()))
	for _, p := range []string{"summary", "logs", "logs/first", "logs/export", "logs/export?format=csv"} {
		if got := restSemanticsRequest(r, "GET", "/api/audit/"+p); got.Code != 403 {
			t.Fatalf("%s: %d", p, got.Code)
		}
	}
}

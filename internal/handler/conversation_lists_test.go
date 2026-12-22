package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/security"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// Both pages read the same history, but pagination and response envelopes differ.
// Use a real HTTP round trip and a single read-only SQLite connection after seeding.
func TestConversationListContracts(t *testing.T) {
	db := newRESTSemanticsDB(t)
	project, err := db.CreateProject(&database.Project{Name: "List contract"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 1; i <= 112; i++ {
		var archivedAt any
		if i > 105 {
			archivedAt = start.Add(24 * time.Hour)
		}
		_, err := db.Exec(`INSERT INTO conversations
            (id,title,project_id,created_at,updated_at,archived,archived_at,pinned)
            VALUES (?,?,?,?,?,?,?,?)`,
			fmt.Sprintf("item-%03d", i), fmt.Sprintf("Sample %03d", i), project.ID,
			start.Add(-time.Duration(i)*time.Minute), start.Add(time.Duration(i)*time.Minute), i > 105, archivedAt, i == 105)
		if err != nil {
			t.Fatal(err)
		}
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA query_only = ON"); err != nil {
		t.Fatal(err)
	}

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(security.ContextSessionKey, security.Session{UserID: "reader", Scope: database.RBACScopeAll})
	})
	RegisterConversationListRoutes(router.Group("/api"), NewConversationHandler(db, zap.NewNop()), NewProjectHandler(db, zap.NewNop()))
	server := httptest.NewServer(router)
	defer server.Close()
	const chat = "/api/conversations"
	byProject := "/api/projects/" + project.ID + "/conversations"
	for _, tc := range []struct {
		name, path                 string
		limit, offset, total, rows int
		first                      string
	}{
		{"chat default", chat, 50, 0, 105, 50, "item-105"},
		{"project default", byProject, 100, 0, 105, 100, "item-105"},
		{"chat limit cap", chat + "?limit=1001&archived=all", 1000, 0, 112, 112, "item-112"},
		{"project all", byProject + "?archived=all&offset=110", 100, 110, 112, 2, "item-002"},
		{"chat sort", chat + "?limit=2&offset=1&sort_by=created_at", 2, 1, 105, 2, "item-002"},
		{"chat search", chat + "?search=Sample+104&project_id=" + project.ID, 50, 0, 1, 1, "item-104"},
		{"project archived", byProject + "?archived=true", 100, 0, 7, 7, "item-112"},
		{"chat archive alias", chat + "?archived=%20YeS%20", 50, 0, 7, 7, "item-112"},
		{"chat empty", chat + "?search=absent&limit=-1", 50, 0, 0, 0, ""},
		{"project empty", byProject + "?offset=105", 100, 105, 105, 0, ""},
		// The project response echoes the parsed limit, even when SQLite uses its default.
		{"project invalid limit", byProject + "?limit=bad", 0, 0, 105, 100, "item-105"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := server.Client().Get(server.URL + tc.path)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			var raw map[string]json.RawMessage
			if err := json.NewDecoder(res.Body).Decode(&raw); err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != 200 {
				t.Fatalf("HTTP %d: %s", res.StatusCode, raw["error"])
			}
			want := map[string]int{"total": tc.total, "limit": tc.limit, "offset": tc.offset}
			if strings.HasPrefix(tc.path, byProject) {
				want["active_total"] = 105
				want["archived_total"] = 7
			}
			if len(raw) != len(want)+1 {
				t.Fatalf("unexpected envelope: %v", raw)
			}
			for key, value := range want {
				if string(raw[key]) != fmt.Sprint(value) {
					t.Errorf("%s = %s, want %d", key, raw[key], value)
				}
			}
			var rows []database.Conversation
			if err := json.Unmarshal(raw["conversations"], &rows); err != nil {
				t.Fatal(err)
			}
			if rows == nil || len(rows) != tc.rows {
				t.Fatalf("want array of %d rows, got %d (nil=%t)", tc.rows, len(rows), rows == nil)
			}
			if len(rows) > 0 && (rows[0].ID != tc.first || rows[0].ProjectID != project.ID) {
				t.Fatalf("first row = %+v", rows[0])
			}
			for _, row := range rows {
				if row.Archived != (row.ArchivedAt != nil) || row.Pinned != (row.ID == "item-105") || row.Title == "" || row.UpdatedAt.IsZero() || row.CreatedAt.IsZero() {
					t.Fatalf("incomplete history metadata: %+v", row)
				}
			}
		})
	}
	// Check whole pages, including boundaries where a row could be skipped or repeated.
	for _, path := range []string{chat, byProject} {
		for offset := 0; offset < 112; offset += 25 {
			w := restSemanticsRequest(router, http.MethodGet, fmt.Sprintf("%s?archived=all&limit=25&offset=%d", path, offset))
			var page struct {
				Conversations []struct{ ID string }
			}
			if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || w.Code != 200 || len(page.Conversations) != min(25, 112-offset) {
				t.Fatalf("offset %d: HTTP %d, rows %d, %v", offset, w.Code, len(page.Conversations), err)
			}
			for i, item := range page.Conversations {
				if want := fmt.Sprintf("item-%03d", 112-offset-i); item.ID != want {
					t.Fatalf("offset %d index %d: got %q, want %q", offset, i, item.ID, want)
				}
			}
		}
	}
	for _, tc := range []struct {
		path string
		code int
	}{
		{chat + "?archived=invalid", 400},
		{byProject + "?archived=invalid", 400},
		{"/api/projects/missing/conversations?archived=invalid", 404},
	} {
		w := restSemanticsRequest(router, http.MethodGet, tc.path)
		var body map[string]string
		if w.Code != tc.code || json.Unmarshal(w.Body.Bytes(), &body) != nil || body["error"] == "" {
			t.Errorf("%s: HTTP %d, %s", tc.path, w.Code, w.Body.String())
		}
	}
}

func TestConversationListRoutePermissions(t *testing.T) {
	db := newRESTSemanticsDB(t)
	p, err := db.CreateProject(&database.Project{Name: "History"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, permission string
		want             int
	}{
		{"/api/conversations", "chat:read", 200},
		{"/api/conversations", "project:read", 403},
		{"/api/projects/" + p.ID + "/conversations", "project:read", 200},
		{"/api/projects/" + p.ID + "/conversations", "chat:read", 403},
	} {
		r := gin.New()
		protected := r.Group("/api", func(c *gin.Context) {
			c.Set(security.ContextSessionKey, security.Session{
				UserID: "reader", Scope: database.RBACScopeAll,
				Permissions: map[string]bool{tc.permission: true},
			})
		}, security.RBACMiddleware(db))
		RegisterConversationListRoutes(protected, NewConversationHandler(db, zap.NewNop()), NewProjectHandler(db, zap.NewNop()))
		w := restSemanticsRequest(r, http.MethodGet, tc.path)
		if w.Code != tc.want {
			t.Errorf("%s with %s: %d %s", tc.path, tc.permission, w.Code, w.Body)
		}
	}
}

func TestConversationListOpenAPI(t *testing.T) {
	router := gin.New()
	router.GET("/api/openapi/spec", (&OpenAPIHandler{}).GetOpenAPISpec)
	w := restSemanticsRequest(router, http.MethodGet, "/api/openapi/spec")
	var spec struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
			SummaryKey  string `json:"x-i18n-summary"`
			Parameters  []struct {
				Name   string
				Schema struct {
					Default any
					Maximum int
				}
			}
			Responses map[string]struct {
				Content map[string]struct {
					Schema struct {
						Type       string
						Required   []string
						Properties map[string]struct{ Type string }
					}
				}
			}
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &spec); err != nil {
		t.Fatal(err)
	}
	op := spec.Paths["/api/conversations"]["get"]
	if op.OperationID != "listConversations" || op.SummaryKey != "listConversations" {
		t.Fatal("missing list operation or translation key")
	}
	params := map[string]bool{}
	for _, p := range op.Parameters {
		params[p.Name] = true
		if p.Name == "limit" && (p.Schema.Default != float64(50) || p.Schema.Maximum != 1000) {
			t.Errorf("unexpected pagination contract: %+v", p)
		}
	}
	for _, name := range []string{"limit", "offset", "search", "sort_by", "project_id", "archived", "group_by_project"} {
		if !params[name] {
			t.Errorf("missing parameter: %s", name)
		}
	}
	schema := op.Responses["200"].Content["application/json"].Schema
	if schema.Type != "object" || !slices.Equal(schema.Required, []string{"conversations", "total", "limit", "offset"}) {
		t.Fatalf("unexpected list schema: %+v", schema)
	}
	for key, typ := range map[string]string{"conversations": "array", "total": "integer", "limit": "integer", "offset": "integer", "projectGroups": "array"} {
		if schema.Properties[key].Type != typ {
			t.Errorf("%s should be %s", key, typ)
		}
	}
}

func TestConversationListProjectMembership(t *testing.T) {
	db, user := setupConversationRBACTest(t)
	r := gin.New()
	protected := r.Group("/api", func(c *gin.Context) {
		c.Set(security.ContextSessionKey, security.Session{
			UserID: user.ID, Scope: database.RBACScopeAssigned,
			Permissions: map[string]bool{"project:read": true},
		})
	}, security.RBACMiddleware(db))
	RegisterConversationListRoutes(protected, NewConversationHandler(db, zap.NewNop()), NewProjectHandler(db, zap.NewNop()))
	for _, assigned := range []bool{true, false} {
		p, err := db.CreateProject(&database.Project{Name: fmt.Sprintf("membership %t", assigned)})
		if err != nil {
			t.Fatal(err)
		}
		want := http.StatusForbidden
		if assigned {
			if err := db.AssignResourceToUser(user.ID, "project", p.ID); err != nil {
				t.Fatal(err)
			}
			want = http.StatusOK
		}
		w := restSemanticsRequest(r, http.MethodGet, "/api/projects/"+p.ID+"/conversations")
		if w.Code != want {
			t.Fatalf("assigned=%t got HTTP %d want %d", assigned, w.Code, want)
		}
	}
}

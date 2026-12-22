package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"cyberstrike-ai/internal/audit"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/project"
	"cyberstrike-ai/internal/security"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func archiveRequest(t *testing.T, r http.Handler, method, path string, body any, status int, dst any) {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != status {
		t.Fatalf("%s: %d want %d: %s", path, w.Code, status, w.Body.String())
	}
	if dst != nil {
		if err := json.Unmarshal(w.Body.Bytes(), dst); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPlainArchiveHTTPAndAudit(t *testing.T) {
	db := newRESTSemanticsDB(t)
	h := NewConversationHandler(db, zap.NewNop())
	h.SetAudit(audit.NewService(db, &config.Config{}, zap.NewNop()))
	makeChat := func(owner string) string {
		t.Helper()
		c, err := db.CreateConversation("notes", database.ConversationCreateMeta{})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.SetResourceOwner("conversation", c.ID, owner); err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	good, busy, denied := makeChat("one"), makeChat("one"), makeChat("two")
	if _, err := db.AddMessage(good, "user", "meeting notes", nil); err != nil {
		t.Fatal(err)
	}
	h.SetTaskStateProvider(stubTaskStateProvider{running: map[string]bool{busy: true, denied: true}})
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set(security.ContextSessionKey, security.Session{UserID: "one", Scope: database.RBACScopeOwn, Permissions: map[string]bool{"chat:write": true}})
	})
	r.PUT("/:id/archive", h.SetConversationArchived)
	r.POST("/batch", h.BatchArchiveConversations)
	read := func(id string) *database.Conversation {
		t.Helper()
		row, err := db.GetConversationLite(id)
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	start := read(good)
	archiveRequest(t, r, "PUT", "/"+good+"/archive", gin.H{}, 400, nil)
	archiveRequest(t, r, "PUT", "/"+busy+"/archive", gin.H{"archived": true}, 409, nil)
	archiveRequest(t, r, "POST", "/batch", gin.H{"ids": []string{good}, "archived": false, "summarize": true}, 400, nil)
	if read(good).Archived || read(busy).Archived {
		t.Fatal("invalid requests changed state")
	}
	var result struct {
		Succeeded []string
		Failed    []struct{ ID, Error string }
		Archived  bool
		Created   int `json:"facts_created"`
		Updated   int `json:"facts_updated"`
	}
	archiveRequest(t, r, "POST", "/batch", gin.H{"ids": []string{denied, " " + good + " ", busy, good, " "}}, 200, &result)
	if !result.Archived || !slices.Equal(result.Succeeded, []string{good}) || len(result.Failed) != 2 ||
		result.Failed[0].ID != denied || result.Failed[0].Error != "无权修改该对话" ||
		result.Failed[1].ID != busy || result.Failed[1].Error != "对话正在运行任务" || result.Created != 0 || result.Updated != 0 {
		t.Fatalf("result: %+v", result)
	}
	first := read(good)
	if !first.Archived || first.ArchivedAt == nil || read(denied).Archived || read(busy).Archived {
		t.Fatal("partial result inconsistent with stored state")
	}
	logs, err := db.ListAuditLogs(database.ListAuditLogsFilter{Category: "conversation"})
	if err != nil || len(logs) != 1 || logs[0].Action != "batch_archive" || logs[0].ResourceID != good || logs[0].Detail["count"] != float64(1) || logs[0].Detail["failed"] != float64(2) {
		t.Fatalf("unexpected audit records %v: %v", logs, err)
	}
	var reply struct {
		Archived   bool
		ArchivedAt *time.Time
	}
	archiveRequest(t, r, "PUT", "/"+good+"/archive", gin.H{"archived": true}, 200, &reply)
	if !reply.Archived || reply.ArchivedAt == nil || !reply.ArchivedAt.Equal(*first.ArchivedAt) {
		t.Fatalf("repeated archive changed timestamp: %+v", reply)
	}
	archiveRequest(t, r, "POST", "/batch", gin.H{"ids": []string{good}, "archived": false}, 200, &result)
	end := read(good)
	if result.Archived || result.Failed == nil || len(result.Failed) != 0 || end.Archived || end.ArchivedAt != nil || !end.UpdatedAt.Equal(start.UpdatedAt) || len(end.Messages) != 1 {
		t.Fatalf("restore lost history: %+v", end)
	}
}

// A transport failure after commit must not cause an implicit replay.
type lostArchiveResponse struct {
	*httptest.ResponseRecorder
	lost bool
}

func (w *lostArchiveResponse) Write([]byte) (int, error) {
	w.lost = true
	return 0, io.ErrClosedPipe
}

func TestArchiveLedgerPersistenceBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, trigger         string
		status, facts, audits int
		archived, bound       bool
	}{
		{"denied", "", 403, 0, 0, false, false},
		{"busy", "", 409, 0, 0, false, false},
		{"second row", `CREATE TRIGGER reject_note BEFORE INSERT ON project_facts
			WHEN (SELECT count(*) FROM project_facts) = 1
			BEGIN SELECT RAISE(ABORT,'rejected second note'); END`, 502, 1, 0, false, true},
		{"archive", `CREATE TRIGGER reject_archive BEFORE UPDATE OF archived ON conversations
			WHEN NEW.archived = 1 BEGIN SELECT RAISE(ABORT,'rejected archive'); END`, 502, 3, 0, false, true},
		{"response lost", "", 200, 3, 1, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newRESTSemanticsDB(t)
			p, err := db.CreateProject(&database.Project{Name: "minutes"})
			if err != nil {
				t.Fatal(err)
			}
			c, err := db.CreateConversation("notes", database.ConversationCreateMeta{})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.AddMessage(c.ID, "user", "meeting minutes", nil); err != nil {
				t.Fatal(err)
			}
			h := NewConversationHandler(db, zap.NewNop())
			h.SetAudit(audit.NewService(db, &config.Config{}, zap.NewNop()))
			h.SetTaskStateProvider(stubTaskStateProvider{running: map[string]bool{c.ID: tc.name == "busy"}})
			var items []project.LedgerProposalItem
			for _, key := range []string{"one", "two", "three"} {
				items = append(items, project.LedgerProposalItem{FactKey: "note/" + key, Category: "note", Summary: "Minutes " + key, Body: "Section " + key})
			}
			h.SetLedgerSummarizer(stubLedgerSummarizer{fn: func(context.Context, string, string, string, string) (*project.ConversationLedgerDraft, error) {
				return &project.ConversationLedgerDraft{Items: items}, nil
			}})
			r := gin.New()
			r.Use(func(ctx *gin.Context) {
				ctx.Set(security.ContextSessionKey, security.Session{UserID: "editor", Scope: database.RBACScopeAll, Permissions: map[string]bool{"chat:write": true, "chat:read": true, "project:write": tc.name != "denied"}})
			})
			r.POST("/:id/preview", h.PreviewConversationArchiveLedger)
			r.POST("/:id/commit", h.CommitConversationArchiveLedger)
			read := func(facts, audits int, archived, bound bool) {
				t.Helper()
				got, err := db.GetConversationLite(c.ID)
				if err != nil || got.Archived != archived || (got.ArchivedAt != nil) != archived || (bound && got.ProjectID != p.ID) || (!bound && got.ProjectID != "") {
					t.Fatalf("stored conversation: %+v, err=%v", got, err)
				}
				var count int
				if err := db.QueryRow(`SELECT count(*) FROM project_facts WHERE project_id=? AND source_conversation_id=?`, p.ID, c.ID).Scan(&count); err != nil || count != facts {
					t.Fatalf("got %d facts, want %d: %v", count, facts, err)
				}
				logs, err := db.ListAuditLogs(database.ListAuditLogsFilter{Category: "conversation", ResourceID: c.ID})
				if err != nil || len(logs) != audits || audits > 0 && (logs[0].Action != "summarize_archive" || logs[0].Detail["facts_created"] != float64(facts)) {
					t.Fatalf("audit rows %d, want %d: %v", len(logs), audits, err)
				}
			}
			if tc.name == "denied" {
				archiveRequest(t, r, "POST", "/"+c.ID+"/preview", gin.H{"projectId": p.ID}, 403, nil)
			} else if tc.name != "busy" {
				var preview project.ConversationLedgerPreview
				archiveRequest(t, r, "POST", "/"+c.ID+"/preview", gin.H{"projectId": p.ID}, 200, &preview)
				if len(preview.Items) != len(items) {
					t.Fatalf("got %d drafts", len(preview.Items))
				}
				items = preview.Items
			}
			read(0, 0, false, false)
			if tc.trigger != "" {
				if _, err := db.Exec(tc.trigger); err != nil {
					t.Fatal(err)
				}
			}
			body := gin.H{"projectId": p.ID, "items": items, "archive": true}
			if tc.name == "response lost" {
				payload, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				w := &lostArchiveResponse{ResponseRecorder: httptest.NewRecorder()}
				req := httptest.NewRequest("POST", "/"+c.ID+"/commit", bytes.NewReader(payload))
				req.Header.Set("Content-Type", "application/json")
				r.ServeHTTP(w, req)
				if !w.lost || w.Code != tc.status {
					t.Fatalf("lost=%v, status=%d", w.lost, w.Code)
				}
			} else {
				archiveRequest(t, r, "POST", "/"+c.ID+"/commit", body, tc.status, nil)
			}
			read(tc.facts, tc.audits, tc.archived, tc.bound)
		})
	}
}

func TestArchiveHTTPBoundaries(t *testing.T) {
	db := newRESTSemanticsDB(t)
	h := NewConversationHandler(db, zap.NewNop())
	r := gin.New()
	r.POST("/batch", h.BatchArchiveConversations)
	ids := make([]string, 101)
	for i := range ids {
		c, err := db.CreateConversation("notes", database.ConversationCreateMeta{})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = c.ID
	}
	archiveRequest(t, r, "POST", "/batch", gin.H{"ids": ids}, 400, nil)
	archiveRequest(t, r, "POST", "/batch", gin.H{"ids": ids[:21], "summarize": true}, 400, nil)
	// At the limit the request passes validation and reaches the deliberately
	// absent service. No model is attached to this test.
	archiveRequest(t, r, "POST", "/batch", gin.H{"ids": ids[:20], "summarize": true}, 503, nil)
	check := func(want int) {
		t.Helper()
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM conversations WHERE archived=1").Scan(&n); err != nil || n != want {
			t.Fatalf("got %d archived, want %d: %v", n, want, err)
		}
	}
	check(0)
	var got struct {
		Succeeded []string
		Failed    []any
	}
	archiveRequest(t, r, "POST", "/batch", gin.H{"ids": append([]string{" ", ids[1] + " "}, ids[1:]...)}, 200, &got)
	if !slices.Equal(got.Succeeded, ids[1:]) || got.Failed == nil || len(got.Failed) != 0 {
		t.Fatal("unexpected result at 100 unique ids")
	}
	check(100)
}

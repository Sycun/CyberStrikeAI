package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"cyberstrike-ai/internal/audit"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/security"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func TestProjectCleanupHTTPOutcomes(t *testing.T) {
	for _, code := range []int{200, 202, 403, 409} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			root := t.TempDir()
			db := newRESTSemanticsDB(t)
			db.SetAgentConversationDirs("", "", filepath.Join(root, "cache"), filepath.Join(root, "work"))
			db.SetChatUploadsDir(root)
			for _, id := range []string{"one", "two"} {
				if _, err := db.CreateProject(&database.Project{ID: id, Name: id}); err != nil {
					t.Fatal(err)
				}
				conv, err := db.CreateConversation("minutes "+id, database.ConversationCreateMeta{ProjectID: id})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec("INSERT INTO chat_upload_artifacts VALUES(?,?,?,CURRENT_TIMESTAMP)", id+".txt", conv.ID, "fixture"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, id+".txt"), []byte(id), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if code == 409 {
				if _, err := db.Exec(`INSERT INTO deep_assessments(id,owner_user_id,project_id,name,status,payload,updated_at) VALUES ('busy','fixture','one','history','running','{}',CURRENT_TIMESTAMP)`); err != nil {
					t.Fatal(err)
				}
			}
			one := filepath.Join(root, "one.txt")
			held := filepath.Join(root, "held")
			if code == 202 {
				if err := os.Rename(one, held); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(one, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(one, "unrelated"), []byte("protected"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			h := NewProjectHandler(db, zap.NewNop())
			h.SetAudit(audit.NewService(db, &config.Config{}, zap.NewNop()))
			r := gin.New()
			r.Use(func(c *gin.Context) {
				c.Set(security.ContextSessionKey, security.Session{UserID: "editor", Scope: database.RBACScopeAll, Permissions: map[string]bool{"project:delete": code != 403}})
			}, security.RBACMiddleware(db))
			r.DELETE("/api/projects/:id", h.DeleteProject)
			w := restSemanticsRequest(r, http.MethodDelete, "/api/projects/one")
			if w.Code != code {
				t.Fatalf("got %d, need %d: %s", w.Code, code, w.Body.String())
			}
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			deleted := code == 200 || code == 202
			_, err := db.GetProject("one")
			if (deleted && !errors.Is(err, database.ErrProjectNotFound)) || (!deleted && err != nil) {
				t.Fatalf("record state: %v", err)
			}
			if deleted && (code == 202 && body["cleanup_pending"] != true || code == 200 && body["success"] != true || len(body) != 1) {
				t.Fatalf("response %v", body)
			}
			count, err := db.CountAuditLogs(database.ListAuditLogsFilter{Category: "project", Action: "delete"})
			if err != nil || (deleted && count != 1) || (!deleted && count != 0) {
				t.Fatal("incorrect deletion audit count")
			}
			if code == 202 {
				if err := os.Rename(one, one+".retained"); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(held, one); err != nil {
					t.Fatal(err)
				}
				if _, err := db.CreateProject(&database.Project{ID: "later", Name: "later"}); err != nil {
					t.Fatal(err)
				}
				if err := db.FinishProjectDeletion("one"); err != nil {
					t.Fatal(err)
				}
				if _, err := db.GetProject("later"); err != nil {
					t.Fatal(err)
				}
				if data, err := os.ReadFile(filepath.Join(one+".retained", "unrelated")); err != nil || string(data) != "protected" {
					t.Fatal("unrelated file changed")
				}
			}
			if _, err := os.Stat(one); (deleted && !errors.Is(err, os.ErrNotExist)) || (!deleted && err != nil) {
				t.Fatalf("attachment state: %v", err)
			}
			if _, err := db.GetProject("two"); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(filepath.Join(root, "two.txt")); err != nil || string(data) != "two" {
				t.Fatal("other project affected")
			}
		})
	}
}

package handler

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/security"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func attachmentFixture(t *testing.T) (*gin.Engine, *database.DB, string, string) {
	t.Helper()
	t.Chdir(t.TempDir())
	db, user := setupConversationRBACTest(t)
	var notes []string
	for _, id := range []string{"first", "second"} {
		if _, err := db.CreateProject(&database.Project{ID: id, Name: id}); err != nil {
			t.Fatal(err)
		}
		note, err := db.CreateConversation(id+"-note", database.ConversationCreateMeta{ProjectID: id})
		if err != nil {
			t.Fatal(err)
		}
		notes = append(notes, note.ID)
	}
	if err := db.AssignResourceToUser(user.ID, "project", "first"); err != nil {
		t.Fatal(err)
	}
	h := NewChatUploadsHandler(zap.NewNop(), db)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set(security.ContextSessionKey, security.Session{Scope: database.RBACScopeAssigned, UserID: user.ID, Permissions: map[string]bool{"files:read": true}})
	}, security.RBACMiddleware(db))
	r.GET("/api/chat-uploads", h.List)
	r.GET("/api/chat-uploads/export", h.Export)
	r.GET("/api/chat-uploads/download", h.Download)
	return r, db, notes[0], notes[1]
}

func TestAttachmentReferenceVisibility(t *testing.T) {
	r, db, allowed, other := attachmentFixture(t)
	ownPath := "2026-10-01/_manual/中文 & A.txt"
	otherPath := "2026-10-01/" + other + "/other.txt"
	for name, note := range map[string]string{ownPath: allowed, otherPath: other} {
		file := filepath.Join(chatUploadsRootDirName, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("note-"+note), 0600); err != nil {
			t.Fatal(err)
		}
		if err := db.UpsertChatUploadArtifact(name, note, "original-owner"); err != nil {
			t.Fatal(err)
		}
	}
	const base = "/api/chat-uploads"
	for _, q := range []string{"?project=first&source=upload", "?conversation=" + allowed, "?source=upload"} {
		w := restSemanticsRequest(r, "GET", base+q)
		var list struct {
			Files []ChatUploadFileItem
			Total int
		}
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != 200 || list.Total != 1 || len(list.Files) != 1 || list.Files[0].ProjectID != "first" || list.Files[0].ConversationID != allowed || bytes.Contains(w.Body.Bytes(), []byte(other)) {
			t.Fatalf("wrong ownership for %s, status %d count %d", q, w.Code, list.Total)
		}
		w = restSemanticsRequest(r, "GET", base+"/export"+q)
		z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
		if w.Code != 200 || err != nil || len(z.File) != 2 {
			t.Fatalf("export %s status=%d err=%v", q, w.Code, err)
		}
		for _, entry := range z.File {
			f, err := entry.Open()
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(f)
			f.Close()
			if err != nil || !bytes.Contains(data, []byte(allowed)) || bytes.Contains(data, []byte(other)) {
				t.Fatalf("export disagrees with list: %s", entry.Name)
			}
		}
	}
	get := func(path string) int {
		return restSemanticsRequest(r, "GET", base+"/download?path="+url.QueryEscape(path)).Code
	}
	if get(ownPath) != 200 || get(otherPath) != 403 {
		t.Fatal("unexpected download visibility")
	}
	if err := os.Remove(filepath.Join(chatUploadsRootDirName, ownPath)); err != nil {
		t.Fatal(err)
	}
	if get(ownPath) != 404 || restSemanticsRequest(r, "GET", base+"/export?project=first").Code != 404 {
		t.Fatal("missing file should be unavailable")
	}
}

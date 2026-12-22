package database

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"go.uber.org/zap"
)

func TestProjectCleanupPaths(t *testing.T) {
	root := t.TempDir()
	original := []string{"shared/文件 1.txt", filepath.Join("date", "chat", "two.txt")}
	var plan projectCleanup
	if err := plan.add(root, []string{"projects/one"}, original); err != nil {
		t.Fatal(err)
	}
	entry := plan.Roots[0]
	if entry.Directories[0] != filepath.Join("projects", "one") || entry.Files[0] != filepath.Join("shared", "文件 1.txt") || entry.Files[1] != original[1] {
		t.Fatalf("unexpected native paths: %+v", entry)
	}
	if original[0] != "shared/文件 1.txt" {
		t.Fatal("plan.add changed the caller's file list")
	}
	for _, bad := range []string{"", ".", "..", "a/../b", "/absolute", "a//b", "a/./b", "a/", "a/\x00b", "C:/outside", `C:\outside`, `\\server\share`, `..\outside`} {
		if err := plan.add(root, []string{"ok"}, []string{bad}); err == nil {
			t.Errorf("unexpectedly accepted %q", bad)
		}
	}
	if len(plan.Roots) != 1 {
		t.Fatalf("invalid entries changed plan length to %d", len(plan.Roots))
	}
}

func TestProjectCleanupPreflightsStoredPaths(t *testing.T) {
	root := t.TempDir()
	keep := filepath.Join(root, "keep.txt")
	if err := os.WriteFile(keep, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, plan := range []projectCleanup{
		{Roots: []deletionRoot{{Root: "relative", Files: []string{"other.txt"}}}},
		{Roots: []deletionRoot{{Root: root + "\x00", Files: []string{"other.txt"}}}},
		{Roots: []deletionRoot{{Root: root, Directories: []string{"."}}}},
		{Roots: []deletionRoot{{Root: root, Files: []string{"not/../valid"}}}},
		{KnowledgeDB: "relative.db"},
		{KnowledgeDB: filepath.Join(root, "invalid\x00.db")},
	} {
		plan.Roots = append([]deletionRoot{{Root: root, Files: []string{"keep.txt"}}}, plan.Roots...)
		if err := plan.run(); err == nil {
			t.Fatalf("expected invalid stored path to stop the entire manifest: %+v", plan)
		}
		if data, err := os.ReadFile(keep); err != nil || string(data) != "original" {
			t.Fatalf("earlier file changed before validation completed: %v", err)
		}
	}
}

func TestProjectCleanupRetryContinuesAfterFailure(t *testing.T) {
	db := newRBACTestDB(t)
	schemaExec(t, db, `INSERT INTO project_deletion_cleanup(project_id, manifest)
		VALUES ('bad', '{"Roots":[{"Root":"relative"}]}'), ('good', '{}')`)
	if err := db.retryProjectDeletions(); !errors.Is(err, ErrProjectCleanupPending) {
		t.Fatalf("expected the invalid manifest to remain pending, got %v", err)
	}
	var count int
	var remaining string
	if err := db.QueryRow("SELECT COUNT(*), MIN(project_id) FROM project_deletion_cleanup").Scan(&count, &remaining); err != nil || count != 1 || remaining != "bad" {
		t.Fatalf("unexpected pending projects: %d %q (%v)", count, remaining, err)
	}
}

func TestKnowledgeCleanupDSN(t *testing.T) {
	cases := map[string]string{
		"C:/App Data/知识 #1%.db": "/C:/App Data/知识 #1%.db",
		"/tmp/a?b#c.db":         "/tmp/a?b#c.db",
	}
	if runtime.GOOS == "windows" {
		cases["D:\\App Data\\knowledge.db"] = "/D:/App Data/knowledge.db"
	}
	for name, want := range cases {
		u, err := url.Parse(knowledgeCleanupDSN(name))
		if err != nil {
			t.Fatal(err)
		}
		if u.Scheme != "file" || u.Host != "" || u.Fragment != "" || u.Path != want ||
			u.Query().Get("mode") != "rw" || u.Query().Get("_busy_timeout") != "5000" {
			t.Errorf("unexpected cleanup URI %s for %q", u, name)
		}
	}
}

func TestProjectCleanupKnowledgeFile(t *testing.T) {
	// A space, a percent sign and a fragment delimiter must all survive URI conversion.
	name := filepath.Join(t.TempDir(), "文档 #100%.db")
	conn, err := sql.Open("sqlite3", name)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, err = conn.Exec("CREATE TABLE knowledge_retrieval_logs(conversation_id TEXT); INSERT INTO knowledge_retrieval_logs VALUES ('one'),('two')")
	if err != nil {
		t.Fatal(err)
	}
	plan := projectCleanup{KnowledgeDB: name, Chats: []string{"one"}}
	for range 2 {
		if err := plan.run(); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	var remaining string
	if err := conn.QueryRow("SELECT COUNT(*), MIN(conversation_id) FROM knowledge_retrieval_logs").Scan(&count, &remaining); err != nil || count != 1 || remaining != "two" {
		t.Fatalf("unexpected rows after retry: %d %q (%v)", count, remaining, err)
	}
	plan.KnowledgeDB = filepath.Join(filepath.Dir(name), "missing.db")
	if err := plan.run(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(plan.KnowledgeDB); !os.IsNotExist(err) {
		t.Fatalf("missing knowledge database was recreated: %v", err)
	}
}

func TestProjectCleanupRetryProtectsReusedPath(t *testing.T) {
	db := newRBACTestDB(t)
	root := t.TempDir()
	keep := filepath.Join(root, "keep.txt")
	used := filepath.Join(root, "reused.txt")
	blocked := filepath.Join(root, "pending.txt")
	for _, path := range []string{keep, used} {
		if err := os.WriteFile(path, []byte("before"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// A nonempty directory instead of an expected file forces a partial failure.
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blocked, "owner"), []byte("protected"), 0600); err != nil {
		t.Fatal(err)
	}
	var plan projectCleanup
	if err := plan.add(root, nil, []string{"reused.txt", "pending.txt"}); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO project_deletion_cleanup(project_id,manifest) VALUES (?,?)", "fixture", string(raw)); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishProjectDeletion("fixture"); !errors.Is(err, ErrProjectCleanupPending) {
		t.Fatalf("first pass: %v", err)
	}
	if _, err := os.Stat(used); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("first file still pending")
	}
	if err := os.WriteFile(used, []byte("new owner"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(blocked, blocked+".retained"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocked, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := db.FinishProjectDeletion("fixture"); err != nil {
			t.Fatal(err)
		}
	}
	for here, want := range map[string]string{used: "new owner", keep: "before", filepath.Join(blocked+".retained", "owner"): "protected"} {
		if data, err := os.ReadFile(here); err != nil || string(data) != want {
			t.Errorf("unexpected change to %s: %v", filepath.Base(here), err)
		}
	}
	if _, err := os.Stat(blocked); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("pending file was not handled")
	}
}

func TestProjectCleanupRestartAfterQueueFailure(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "records.db")
	db, err := NewDB(path, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	file := filepath.Join(root, "one.txt")
	if err := os.WriteFile(file, []byte("obsolete"), 0600); err != nil {
		t.Fatal(err)
	}
	var plan projectCleanup
	if err := plan.add(root, nil, []string{"one.txt"}); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	schemaExec(t, db, `CREATE TRIGGER hold_queue BEFORE DELETE ON project_deletion_cleanup BEGIN SELECT RAISE(ABORT, 'preserve queue row'); END`)
	if _, err := db.Exec("INSERT INTO project_deletion_cleanup(project_id,manifest) VALUES ('demo',?)", string(raw)); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishProjectDeletion("demo"); !errors.Is(err, ErrProjectCleanupPending) {
		t.Fatal(err)
	}
	var pending string
	if err := db.QueryRow("SELECT manifest FROM project_deletion_cleanup WHERE project_id='demo'").Scan(&pending); err != nil {
		t.Fatal(err)
	}
	var remaining projectCleanup
	if err := json.Unmarshal([]byte(pending), &remaining); err != nil || remaining.remainingPaths() != 0 {
		t.Fatalf("retry still references old path: %v", err)
	}
	if err := os.WriteFile(file, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	schemaExec(t, db, `DROP TRIGGER hold_queue`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewDB(path, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err := reopened.retryProjectDeletions(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "new" {
		t.Fatal("replayed finished file removal after restart")
	}
	var count int
	if err := reopened.QueryRow("SELECT count(*) FROM project_deletion_cleanup").Scan(&count); err != nil || count != 0 {
		t.Fatal("finished queue row retained")
	}
}

package knowledge

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"cyberstrike-ai/internal/database"
	"go.uber.org/zap"
)

func fileManager(t *testing.T) *Manager {
	t.Helper()
	dir := t.TempDir()
	db, err := database.NewKnowledgeDB(filepath.Join(dir, "records.db"), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return NewManager(db.DB, filepath.Join(dir, "资料 库"), zap.NewNop())
}
func newFileItem(t *testing.T, m *Manager, title string) *KnowledgeItem {
	t.Helper()
	row, err := m.CreateItem("notes", title, "中文 & <记录>")
	if err != nil {
		t.Fatal(err)
	}
	return row
}
func checkFileItem(t *testing.T, m *Manager, item *KnowledgeItem) {
	t.Helper()
	got, err := m.GetItem(item.ID)
	if err != nil || got.FilePath != item.FilePath || got.Content != item.Content {
		t.Fatalf("reference changed: %+v %v", got, err)
	}
	data, err := os.ReadFile(item.FilePath)
	if err != nil || string(data) != item.Content {
		t.Fatalf("file changed: %q %v", data, err)
	}
}

func TestItemFilesSharedReference(t *testing.T) {
	m := fileManager(t)
	item := newFileItem(t, m, "共享 #100%")
	if _, err := m.db.Exec(`INSERT INTO knowledge_base_items(id,category,title,file_path,content,created_at,updated_at)
 SELECT 'shared',category,title,file_path,content,created_at,updated_at FROM knowledge_base_items WHERE id=?`, item.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteItem("shared"); err != nil {
		t.Fatal(err)
	}
	checkFileItem(t, m, item)
	if err := m.DeleteItem(item.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(item.FilePath); !os.IsNotExist(err) {
		t.Fatalf("unused file remains: %v", err)
	}
}

func TestItemFilesFailedChangesPreserveDocument(t *testing.T) {
	for _, op := range []string{"INSERT", "UPDATE", "DELETE"} {
		t.Run(op, func(t *testing.T) {
			m := fileManager(t)
			item := newFileItem(t, m, "original")
			if _, err := m.db.Exec("CREATE TRIGGER refuse BEFORE " + op + " ON knowledge_base_items BEGIN SELECT RAISE(ABORT,'not saved'); END"); err != nil {
				t.Fatal(err)
			}
			var err error
			switch op {
			case "INSERT":
				_, err = m.CreateItem("notes", "replacement", "changed")
			case "DELETE":
				err = m.DeleteItem(item.ID)
			case "UPDATE":
				_, err = m.UpdateItem(item.ID, "notes", "replacement", "changed")
			}
			if err == nil {
				t.Fatal("expected failure")
			}
			checkFileItem(t, m, item)
			if _, err := os.Stat(filepath.Join(m.basePath, "notes", "replacement.md")); !os.IsNotExist(err) {
				t.Error("orphan document left after failure")
			}
		})
	}
}

func TestItemFilesCollisionAndMissing(t *testing.T) {
	m := fileManager(t)
	first := newFileItem(t, m, "first")
	second := newFileItem(t, m, "second")
	if _, err := m.CreateItem("notes", "first", "should not overwrite"); err == nil {
		t.Error("duplicate create succeeded")
	}
	if _, err := m.UpdateItem(first.ID, "notes", "second", "should not replace"); err == nil {
		t.Error("conflicting rename succeeded")
	}
	checkFileItem(t, m, first)
	checkFileItem(t, m, second)
	if err := os.Remove(first.FilePath); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteItem(first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.GetItem(first.ID); err == nil {
		t.Error("missing attachment still referenced")
	}
	checkFileItem(t, m, second)
}

func TestItemFilesConcurrentCreate(t *testing.T) {
	m := fileManager(t)
	var wg sync.WaitGroup
	results := make(chan *KnowledgeItem, 2)
	for _, text := range []string{"first", "second"} {
		wg.Go(func() {
			if item, err := m.CreateItem("shared", "same", text); err == nil {
				results <- item
			}
		})
	}
	wg.Wait()
	close(results)
	if len(results) != 1 {
		t.Fatalf("expected one committed owner, got %d", len(results))
	}
	checkFileItem(t, m, <-results)
}

func TestItemFilesDeferredCommitFailure(t *testing.T) {
	for _, op := range []string{"INSERT", "UPDATE", "DELETE"} {
		t.Run(op, func(t *testing.T) {
			m := fileManager(t)
			m.db.SetMaxOpenConns(1)
			item := newFileItem(t, m, "original")
			if _, err := m.db.Exec(`PRAGMA foreign_keys=ON;
    CREATE TABLE required_doc(id INTEGER PRIMARY KEY);
    CREATE TABLE pending_doc(id INTEGER REFERENCES required_doc(id) DEFERRABLE INITIALLY DEFERRED);
    CREATE TRIGGER fail_at_commit AFTER ` + op + ` ON knowledge_base_items BEGIN INSERT INTO pending_doc VALUES(1); END`); err != nil {
				t.Fatal(err)
			}
			var err error
			switch op {
			case "INSERT":
				_, err = m.CreateItem("notes", "replacement", "changed")
			case "DELETE":
				err = m.DeleteItem(item.ID)
			case "UPDATE":
				_, err = m.UpdateItem(item.ID, "notes", "original", "changed")
			}
			if err == nil {
				t.Fatal("expected deferred constraint failure")
			}
			checkFileItem(t, m, item)
			files, err := os.ReadDir(filepath.Dir(item.FilePath))
			if err != nil || len(files) != 1 || files[0].Name() != "original.md" {
				t.Fatal("unexpected files after rollback", files, err)
			}
		})
	}
}

func TestItemFilesPreserveLocalEdits(t *testing.T) {
	m := fileManager(t)
	item := newFileItem(t, m, "本地编辑")
	if err := os.Chmod(item.FilePath, 0600); err != nil {
		t.Fatal(err)
	}
	updated, err := m.UpdateItem(item.ID, "manual", "新名称", "updated")
	if err != nil {
		t.Fatal(err)
	}
	checkFileItem(t, m, updated)
	if info, err := os.Stat(updated.FilePath); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("file mode changed", err)
	}
	if _, err := os.Stat(item.FilePath); !os.IsNotExist(err) {
		t.Fatal("old name still exists")
	}
	if err := os.WriteFile(updated.FilePath, []byte("local changes"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.UpdateItem(item.ID, "manual", "新名称", "new text"); err == nil {
		t.Fatal("replaced local edit")
	}
	if err := m.DeleteItem(item.ID); err == nil {
		t.Fatal("deleted local edit")
	}
	if data, err := os.ReadFile(updated.FilePath); err != nil || string(data) != "local changes" {
		t.Fatal("local edit lost")
	}
	if got, err := m.GetItem(item.ID); err != nil || got.Content != updated.Content {
		t.Fatal("reference changed")
	}
}

func TestItemFilesSharedRename(t *testing.T) {
	m := fileManager(t)
	item := newFileItem(t, m, "共享")
	if err := os.Chmod(item.FilePath, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(`INSERT INTO knowledge_base_items(id,category,title,file_path,content,created_at,updated_at)
 SELECT 'shared',category,title,file_path,content,created_at,updated_at FROM knowledge_base_items WHERE id=?`, item.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.UpdateItem("shared", "notes", "共享", "new"); err == nil {
		t.Fatal("edited another reference")
	}
	updated, err := m.UpdateItem("shared", "notes", "copy", "new")
	if err != nil {
		t.Fatal(err)
	}
	checkFileItem(t, m, item)
	checkFileItem(t, m, updated)
	if info, err := os.Stat(updated.FilePath); err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatal("shared copy broadened file permissions", err)
	}
	if err := m.DeleteItem(updated.ID); err != nil {
		t.Fatal(err)
	}
	checkFileItem(t, m, item)
}

func TestItemFilesIgnoredWrite(t *testing.T) {
	m := fileManager(t)
	original := newFileItem(t, m, "old")
	if _, err := m.db.Exec("CREATE TRIGGER skip BEFORE UPDATE ON knowledge_base_items BEGIN SELECT RAISE(IGNORE); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.UpdateItem(original.ID, "notes", "ignored", "invalid"); err == nil {
		t.Fatal("unexpected success")
	}
	checkFileItem(t, m, original)
}

func TestItemFilesDirectoryAliasPreservesReference(t *testing.T) {
	m := fileManager(t)
	item := newFileItem(t, m, "历史文档")
	// Some older installations scanned the same folder under two names.
	alias := filepath.Join(m.basePath, "archive")
	if err := os.Symlink("notes", alias); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(alias, filepath.Base(item.FilePath))
	if _, err := m.db.Exec(`INSERT INTO knowledge_base_items(id,category,title,file_path,content,created_at,updated_at)
 SELECT 'alias','archive',title,?,content,created_at,updated_at FROM knowledge_base_items WHERE id=?`, other, item.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteItem("alias"); err != nil {
		t.Fatal(err)
	}
	checkFileItem(t, m, item)
}

package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"cyberstrike-ai/internal/config"
	"database/sql"
	"gopkg.in/yaml.v3"
	"os"
	"path/filepath"
	"testing"
)

func TestSnapshotAndOfflineRestore(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	dbPath := filepath.Join(dir, "data", "conversations.db")
	os.MkdirAll(filepath.Dir(dbPath), 0700)
	db, _ := sql.Open("sqlite3", dbPath)
	db.Exec(`CREATE TABLE sample(v TEXT); INSERT INTO sample VALUES('before'); CREATE TABLE deep_assessments(status TEXT,payload TEXT); INSERT INTO deep_assessments VALUES('running','{"status":"running","auto_resume":true}')`)
	cfg := &config.Config{}
	cfg.Database.Path = dbPath
	cfg.AgentRuntime.SessionDir = filepath.Join(dir, "data", "pi-sessions")
	os.MkdirAll(cfg.AgentRuntime.SessionDir, 0700)
	os.WriteFile(filepath.Join(cfg.AgentRuntime.SessionDir, "fixture.jsonl"), []byte("session"), 0600)
	cp := filepath.Join(dir, "config.yaml")
	raw, _ := yaml.Marshal(cfg)
	os.WriteFile(cp, raw, 0600)
	var out bytes.Buffer
	manifest, e := Export(context.Background(), cfg, cp, &out)
	if e != nil {
		t.Fatal(e)
	}
	if len(manifest.Entries) < 3 {
		t.Fatal(manifest)
	}
	db.Exec(`UPDATE sample SET v='after'`)
	db.Close()
	archive := filepath.Join(dir, "backup.tar.gz")
	os.WriteFile(archive, out.Bytes(), 0600)
	extra := filepath.Join(dir, "data", "extra.txt")
	os.WriteFile(extra, []byte("after snapshot"), 0600)
	if e = Restore(context.Background(), cfg, cp, archive); e != nil {
		t.Fatal(e)
	}
	if _, err := os.Stat(extra); !os.IsNotExist(err) {
		t.Fatal("post-snapshot file survived restore")
	}
	db, _ = sql.Open("sqlite3", dbPath)
	defer db.Close()
	var value, status string
	db.QueryRow(`SELECT v FROM sample`).Scan(&value)
	db.QueryRow(`SELECT status FROM deep_assessments`).Scan(&status)
	if value != "before" || status != "paused" {
		t.Fatal(value, status)
	}
}
func TestStageRejectsTraversalAndLinks(t *testing.T) {
	for _, h := range []*tar.Header{{Name: "../outside", Size: 1, Mode: 0600, Typeflag: tar.TypeReg}, {Name: "data/link", Linkname: "/etc", Typeflag: tar.TypeSymlink}} {
		var out bytes.Buffer
		gz := gzip.NewWriter(&out)
		tw := tar.NewWriter(gz)
		tw.WriteHeader(h)
		if h.Size > 0 {
			tw.Write([]byte("x"))
		}
		tw.Close()
		gz.Close()
		if _, e := Stage(context.Background(), &out, t.TempDir()); e == nil {
			t.Fatal("unsafe archive accepted")
		}
	}
}
func TestInterruptedRestoreRollsBack(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{}
	cfg.Database.Path = filepath.Join(dir, "data", "conversations.db")
	os.MkdirAll(filepath.Dir(cfg.Database.Path), 0700)
	cp := filepath.Join(dir, "config.yaml")
	oldDir := filepath.Join(dir, "data", ".restore-previous-fixture")
	os.MkdirAll(oldDir, 0700)
	old := filepath.Join(oldDir, "old")
	os.WriteFile(old, []byte("original"), 0600)
	os.WriteFile(cfg.Database.Path, []byte("partial"), 0600)
	if e := saveJournal(cp, []restoreMove{{Dest: cfg.Database.Path, Old: old, Existed: true}}); e != nil {
		t.Fatal(e)
	}
	if e := RecoverInterrupted(cfg, cp); e != nil {
		t.Fatal(e)
	}
	raw, _ := os.ReadFile(cfg.Database.Path)
	if string(raw) != "original" {
		t.Fatal(string(raw))
	}
}

func TestRestoreRejectsDestinationSymlinkEscape(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{}
	cfg.Database.Path = filepath.Join(dir, "data", "conversations.db")
	os.MkdirAll(filepath.Dir(cfg.Database.Path), 0700)
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "victim"), []byte("keep"), 0600)
	os.Symlink(outside, filepath.Join(dir, "data", "escape"))
	cp := filepath.Join(dir, "config.yaml")
	old := filepath.Join(dir, "data", ".restore-previous-fixture", "old")
	os.MkdirAll(filepath.Dir(old), 0700)
	os.WriteFile(old, []byte("old"), 0600)
	saveJournal(cp, []restoreMove{{Dest: filepath.Join(dir, "data", "escape", "victim"), Old: old, Existed: true}})
	if e := RecoverInterrupted(cfg, cp); e == nil {
		t.Fatal("symlink escape allowed")
	}
	raw, _ := os.ReadFile(filepath.Join(outside, "victim"))
	if string(raw) != "keep" {
		t.Fatal("external file modified")
	}
}

func TestRelocateMovesOperationalPathsNotHistoricalEvidence(t *testing.T) {
	from := map[string]string{"data": "/old/data", "sessions": "/old/data/pi", "workspace": "/old/work"}
	to := map[string]string{"data": "/new/data", "sessions": "/new/pi", "workspace": "/new/work"}
	if got := relocatePath("/old/data/pi/session.jsonl", from, to); got != "/new/pi/session.jsonl" {
		t.Fatal(got)
	}
	if got := relocatePath("/outside/secret", from, to); got != "" {
		t.Fatal("unbacked absolute path retained")
	}
	path := filepath.Join(t.TempDir(), "session.jsonl")
	history := "{\"type\":\"message\",\"content\":\"original /old/work/file\"}\n"
	os.WriteFile(path, []byte("{\"type\":\"session\",\"cwd\":\"/old/work\"}\n"+history), 0600)
	if e := relocateSession(path, from, to); e != nil {
		t.Fatal(e)
	}
	raw, _ := os.ReadFile(path)
	if !bytes.Contains(raw, []byte("/new/work")) || !bytes.HasSuffix(raw, []byte(history)) {
		t.Fatal(string(raw))
	}
}

func TestMigrationRemapsDatabaseNamesAndStandaloneKnowledge(t *testing.T) {
	source := t.TempDir()
	t.Chdir(source)
	cfg := &config.Config{}
	cfg.Database.Path = filepath.Join(source, "data", "original.db")
	cfg.Database.KnowledgeDBPath = filepath.Join(source, "external", "knowledge-original.db")
	cfg.Knowledge.BasePath = filepath.Join(source, "knowledge")
	os.MkdirAll(filepath.Dir(cfg.Database.Path), 0700)
	os.MkdirAll(filepath.Dir(cfg.Database.KnowledgeDBPath), 0700)
	os.MkdirAll(cfg.Knowledge.BasePath, 0700)
	db, _ := sql.Open("sqlite3", cfg.Database.Path)
	db.Exec(`CREATE TABLE sample(v TEXT); INSERT INTO sample VALUES('migrated'); CREATE TABLE pi_session_roots(path TEXT PRIMARY KEY); INSERT INTO pi_session_roots VALUES('/unsafe/old-root')`)
	db.Close()
	kb, _ := sql.Open("sqlite3", cfg.Database.KnowledgeDBPath)
	kb.Exec(`CREATE TABLE knowledge_base_items(id TEXT,file_path TEXT)`)
	kb.Exec(`INSERT INTO knowledge_base_items VALUES('doc',?)`, filepath.Join(cfg.Knowledge.BasePath, "doc.md"))
	kb.Close()
	os.WriteFile(filepath.Join(cfg.Knowledge.BasePath, "doc.md"), []byte("knowledge"), 0600)
	os.WriteFile(filepath.Join(source, "external", "unrelated-secret"), []byte("do not export"), 0600)
	cp := filepath.Join(source, "config.yaml")
	raw, _ := yaml.Marshal(cfg)
	os.WriteFile(cp, raw, 0600)
	var out bytes.Buffer
	m, e := Export(context.Background(), cfg, cp, &out)
	if e != nil {
		t.Fatal(e)
	}
	for _, entry := range m.Entries {
		if bytes.Contains([]byte(entry.Name), []byte("unrelated-secret")) {
			t.Fatal("captured unrelated external files")
		}
	}
	target := t.TempDir()
	t.Chdir(target)
	next := &config.Config{}
	next.Database.Path = filepath.Join(target, "state", "renamed.db")
	next.Database.KnowledgeDBPath = filepath.Join(target, "kb-store", "renamed-kb.db")
	next.Knowledge.BasePath = filepath.Join(target, "notes")
	next.AgentRuntime.SessionDir = filepath.Join(target, "pi")
	targetConfig := filepath.Join(target, "config.yaml")
	raw, _ = yaml.Marshal(next)
	os.WriteFile(targetConfig, raw, 0600)
	archive := filepath.Join(target, "restore.tar.gz")
	os.WriteFile(archive, out.Bytes(), 0600)
	if e = Restore(context.Background(), next, targetConfig, archive); e != nil {
		t.Fatal(e)
	}
	db, _ = sql.Open("sqlite3", next.Database.Path)
	defer db.Close()
	var root, value string
	db.QueryRow(`SELECT path FROM pi_session_roots`).Scan(&root)
	db.QueryRow(`SELECT v FROM sample`).Scan(&value)
	if root != next.AgentRuntime.SessionDir || value != "migrated" {
		t.Fatal(root, value)
	}
	kb, _ = sql.Open("sqlite3", next.Database.KnowledgeDBPath)
	defer kb.Close()
	var path string
	kb.QueryRow(`SELECT file_path FROM knowledge_base_items WHERE id='doc'`).Scan(&path)
	if path != filepath.Join(next.Knowledge.BasePath, "doc.md") {
		t.Fatal(path)
	}
	if raw, e := os.ReadFile(path); e != nil || string(raw) != "knowledge" {
		t.Fatal(e, string(raw))
	}
}

func TestRelocateDatabasePreservesUnmatchedExternalPaths(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE knowledge_base_items(id TEXT PRIMARY KEY, file_path TEXT);
		INSERT INTO knowledge_base_items VALUES('in-root','/old/kb/a.md'),('external','/opt/shared/ref.md'),('rel','notes/b.md');`); err != nil {
		t.Fatal(err)
	}
	if err := relocateDatabase(db, map[string]string{"knowledge": "/old/kb"}, map[string]string{"knowledge": "/new/kb"}); err != nil {
		t.Fatal(err)
	}
	var inRoot, external, rel string
	_ = db.QueryRow(`SELECT file_path FROM knowledge_base_items WHERE id='in-root'`).Scan(&inRoot)
	_ = db.QueryRow(`SELECT file_path FROM knowledge_base_items WHERE id='external'`).Scan(&external)
	_ = db.QueryRow(`SELECT file_path FROM knowledge_base_items WHERE id='rel'`).Scan(&rel)
	if inRoot != filepath.Join("/new/kb", "a.md") || external != "/opt/shared/ref.md" || rel != "notes/b.md" {
		t.Fatalf("unexpected relocated paths: inRoot=%q external=%q rel=%q", inRoot, external, rel)
	}
}

package app

import (
	"os"
	"path/filepath"
	"testing"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"

	"go.uber.org/zap"
)

func TestDatabaseLifecycleRecoveryOrder(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{}
	cfg.Database.Path = filepath.Join(dir, "test.db")
	cp := filepath.Join(dir, "sample.yaml")
	journal := cp + ".restore-journal.json"
	if err := os.WriteFile(journal, []byte("["), 0600); err != nil {
		t.Fatal(err)
	}
	log := zap.NewNop()
	if _, _, err := openApplicationDatabase(cfg, cp, log); err == nil {
		t.Fatal("accepted incomplete restore journal")
	}
	if _, err := os.Stat(cfg.Database.Path); !os.IsNotExist(err) {
		t.Fatalf("database opened before recovery: %v", err)
	}
	if err := os.WriteFile(journal, []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	lock, err := lockDatabaseInstance(cfg.Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer lock()
	if _, _, err := openApplicationDatabase(cfg, cp, log); err == nil {
		t.Fatal("second owner was admitted")
	}
	if _, err := os.Stat(journal); err != nil {
		t.Fatal("another owner touched the recovery journal")
	}
	lock()
	db, unlock, err := openApplicationDatabase(cfg, cp, log)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	defer db.Close()
	if _, err := os.Stat(journal); !os.IsNotExist(err) {
		t.Fatalf("journal left after successful recovery: %v", err)
	}
	knowledge, err := database.NewKnowledgeDB(filepath.Join(dir, "knowledge.db"), log)
	if err != nil {
		t.Fatal(err)
	}
	defer knowledge.Close()
	released := false
	err = closeApplicationDatabases(db, knowledge, func() {
		if db.Ping() == nil || knowledge.Ping() == nil {
			t.Error("unlocked with active connections")
		}
		released = true
		unlock()
	})
	if err != nil || !released {
		t.Fatalf("release %v: %v", released, err)
	}
	again, err := lockDatabaseInstance(cfg.Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	again()
}

func TestDatabaseLifecycleFailedOpenReleasesLock(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{}
	cfg.Database.Path = filepath.Join(dir, "bad.db")
	if err := os.WriteFile(cfg.Database.Path, []byte("invalid database"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := openApplicationDatabase(cfg, filepath.Join(dir, "sample.yaml"), zap.NewNop()); err == nil {
		t.Fatal("invalid database accepted")
	}
	lock, err := lockDatabaseInstance(cfg.Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	lock()
}

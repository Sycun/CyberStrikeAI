package app

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLockDatabaseInstanceRejectsConcurrentOwnerAndReacquiresAfterUnlock(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "data", "conversations.db")

	unlock, err := lockDatabaseInstance(dbPath)
	if err != nil {
		t.Fatalf("first lockDatabaseInstance failed: %v", err)
	}

	if _, err := lockDatabaseInstance(dbPath); err == nil || !strings.Contains(err.Error(), "another CyberStrikeAI server instance is already running") {
		t.Fatalf("expected concurrent lock to be rejected with clear message, got: %v", err)
	}

	unlock()

	unlock2, err := lockDatabaseInstance(dbPath)
	if err != nil {
		t.Fatalf("reacquiring lock after unlock failed: %v", err)
	}
	unlock2()
}

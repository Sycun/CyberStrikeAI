package app

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// lockDatabaseInstance acquires a non-blocking OS kernel lock for dbPath before
// startup recovery mutates SQLite tables (such as hitl_interrupts, messages,
// mcp_executions, or deep_assessments). If a second server process is started
// accidentally while the primary server is still bound and running tasks, the
// second process fails fast without corrupting the live server's task state.
func lockDatabaseInstance(dbPath string) (func(), error) {
	absPath, err := filepath.Abs(dbPath)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0755); err != nil {
		return nil, fmt.Errorf("failed to create database directory: %w", err)
	}
	lockPath := absPath + ".instance.lock"
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("failed to open instance lock file (%s): %w", lockPath, err)
	}
	if err := tryLockInstanceFile(f); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("another CyberStrikeAI server instance is already running and using database %s (stop the old process first, or use one-click update in system settings)", dbPath)
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			_ = f.Close()
		})
	}, nil
}

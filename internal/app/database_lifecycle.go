package app

import (
	"errors"
	"fmt"

	"cyberstrike-ai/internal/backup"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/database"

	"go.uber.org/zap"
)

func applicationDatabasePath(cfg *config.Config) string {
	if cfg.Database.Path != "" {
		return cfg.Database.Path
	}
	return "data/conversations.db"
}

// The lock must cover journal recovery as well as every open connection.
// Transfer it to the caller only when the database is ready.
func openApplicationDatabase(cfg *config.Config, configPath string, log *zap.Logger) (*database.DB, func(), error) {
	path := applicationDatabasePath(cfg)
	unlock, err := lockDatabaseInstance(path)
	if err != nil {
		return nil, nil, err
	}
	transferred := false
	defer func() {
		if !transferred {
			unlock()
		}
	}()
	if err := backup.RecoverInterrupted(cfg, configPath); err != nil {
		return nil, nil, fmt.Errorf("recover interrupted restore: %w", err)
	}
	db, err := database.NewDB(path, log)
	if err != nil {
		return nil, nil, fmt.Errorf("初始化数据库失败: %w", err)
	}
	transferred = true
	return db, unlock, nil
}

// Used on both partial startup and normal shutdown. Close stops the checkpoint
// loop, so another instance cannot race with the old writer after unlock.
func closeApplicationDatabases(db, knowledge *database.DB, unlock func()) error {
	if unlock != nil {
		defer unlock()
	}
	var err error
	if knowledge != nil && knowledge != db {
		err = knowledge.Close()
	}
	if db != nil {
		err = errors.Join(err, db.Close())
	}
	return err
}

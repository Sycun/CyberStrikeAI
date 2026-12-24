package storage

import (
	"testing"
	"time"

	"cyberstrike-ai/internal/config"
)

func TestInspectionTracksPolicyChanges(t *testing.T) {
	cfg := &config.Config{}
	c := NewCleaner(Options{Config: cfg, CacheTTL: time.Hour})
	before := c.Inspect(false)
	snapshot := cfg.StorageSnapshot()
	snapshot.Categories = map[string]config.StorageCategoryConfig{config.StorageCategoryWorkspace: {Enabled: boolPtr(false), RetentionDays: intPtr(123)}}
	cfg.PublishStorage(snapshot)
	after := c.Inspect(false)
	for _, entry := range after.Categories {
		if entry.Key == config.StorageCategoryWorkspace {
			if after == before || entry.Enabled || entry.RetentionDays != 123 {
				t.Fatalf("stale report: enabled %v retention %d", entry.Enabled, entry.RetentionDays)
			}
			return
		}
	}
	t.Fatal("missing category")
}

package config

import (
	"sync"
	"testing"
)

func TestStoragePatchDoesNotAliasSources(t *testing.T) {
	start, days, other, changed := 21, 50, 90, 6
	active, stopped := true, false
	cfg := Config{Storage: StorageConfig{AutoClean: &active, IntervalMinutes: &start, Categories: map[string]StorageCategoryConfig{
		"chat_uploads": {Enabled: &active, RetentionDays: &days}, "future": {RetentionDays: &other},
	}}}
	p := StorageConfig{Categories: map[string]StorageCategoryConfig{"chat_uploads": {Enabled: &stopped, RetentionDays: &changed}, "unknown": {Enabled: &active}}}
	next := cfg.StorageSnapshot().WithPatch(p)
	cfg.PublishStorage(next)
	*next.AutoClean = false
	*next.IntervalMinutes = 43
	*next.Categories["future"].RetentionDays = 35
	*next.Categories["chat_uploads"].RetentionDays = 66
	delete(next.Categories, "chat_uploads")
	changed = 40
	got := cfg.StorageSnapshot()
	if !active || start != 21 || other != 90 || days != 50 || !got.AutoCleanEffective() || got.IntervalMinutesEffective() != 21 ||
		got.CategoryEnabled("chat_uploads") || got.CategoryRetentionDays("chat_uploads") != 6 || *got.Categories["future"].RetentionDays != 90 {
		t.Fatal("policy retained a reference to a mutable input")
	}
	if _, ok := got.Categories["unknown"]; ok {
		t.Fatal("accepted an unknown category")
	}
	delete(got.Categories, "chat_uploads")
	if cfg.StorageSnapshot().CategoryEnabled("chat_uploads") {
		t.Fatal("reader mutated the published map")
	}
}

func TestStorageSnapshotsAreCoherent(t *testing.T) {
	var cfg Config
	var group sync.WaitGroup
	for i := 0; i < 5; i++ {
		group.Add(1)
		go func(writer bool) {
			defer group.Done()
			for n := 5; n < 250; n++ {
				if writer {
					cfg.PublishStorage(StorageConfig{IntervalMinutes: &n, Categories: map[string]StorageCategoryConfig{"chat_uploads": {RetentionDays: &n}}})
					continue
				}
				p := cfg.StorageSnapshot()
				if p.IntervalMinutes != nil && p.IntervalMinutesEffective() != p.CategoryRetentionDays("chat_uploads") {
					t.Error("inconsistent snapshot")
					return
				}
			}
		}(i == 0)
	}
	group.Wait()
}

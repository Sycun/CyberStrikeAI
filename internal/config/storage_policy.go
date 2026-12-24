package config

import "sync"

// Config is also copied by value. Keep the lock outside that struct and
// publish a complete, independently owned policy after a successful save.
var storagePolicyMu sync.RWMutex

func (cfg *Config) StorageSnapshot() StorageConfig {
	storagePolicyMu.RLock()
	defer storagePolicyMu.RUnlock()
	return cfg.Storage.clone()
}

func (cfg *Config) PublishStorage(next StorageConfig) {
	storagePolicyMu.Lock()
	defer storagePolicyMu.Unlock()
	cfg.Storage = next.clone()
}

func copyStorageValue[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func (s StorageConfig) clone() StorageConfig {
	s.AutoClean = copyStorageValue(s.AutoClean)
	s.IntervalMinutes = copyStorageValue(s.IntervalMinutes)
	s.ActiveGraceHours = copyStorageValue(s.ActiveGraceHours)
	s.OrphanGraceDays = copyStorageValue(s.OrphanGraceDays)
	if s.Categories != nil {
		categories := make(map[string]StorageCategoryConfig, len(s.Categories))
		for k, v := range s.Categories {
			categories[k] = StorageCategoryConfig{Enabled: copyStorageValue(v.Enabled), RetentionDays: copyStorageValue(v.RetentionDays)}
		}
		s.Categories = categories
	}
	return s
}

// WithPatch keeps omissions distinct from explicit false and zero. Only
// registered categories are writable through the settings API.
func (s StorageConfig) WithPatch(p StorageConfig) StorageConfig {
	next := s.clone()
	if p.AutoClean != nil {
		next.AutoClean = copyStorageValue(p.AutoClean)
	}
	if p.IntervalMinutes != nil {
		v := p.IntervalMinutesEffective()
		next.IntervalMinutes = &v
	}
	if p.OrphanGraceDays != nil {
		v := p.OrphanGraceDaysEffective()
		next.OrphanGraceDays = &v
	}
	if p.ActiveGraceHours != nil {
		v := p.ActiveGraceHoursEffective()
		next.ActiveGraceHours = &v
	}
	for _, key := range StorageCategoryOrder {
		c, ok := p.Categories[key]
		if !ok {
			continue
		}
		if next.Categories == nil {
			next.Categories = make(map[string]StorageCategoryConfig)
		}
		old := next.Categories[key]
		if c.Enabled != nil {
			old.Enabled = copyStorageValue(c.Enabled)
		}
		if c.RetentionDays != nil {
			v := p.CategoryRetentionDays(key)
			old.RetentionDays = &v
		}
		next.Categories[key] = old
	}
	return next
}

// Matches compares only the supplied baseline values. A page can update one
// field without overwriting a concurrent edit to an unrelated field.
func (s StorageConfig) Matches(base StorageConfig) bool {
	if base.AutoClean != nil && *base.AutoClean != s.AutoCleanEffective() ||
		base.IntervalMinutes != nil && *base.IntervalMinutes != s.IntervalMinutesEffective() ||
		base.ActiveGraceHours != nil && *base.ActiveGraceHours != s.ActiveGraceHoursEffective() ||
		base.OrphanGraceDays != nil && *base.OrphanGraceDays != s.OrphanGraceDaysEffective() {
		return false
	}
	for key, v := range base.Categories {
		if v.Enabled != nil && *v.Enabled != s.CategoryEnabled(key) ||
			v.RetentionDays != nil && *v.RetentionDays != s.CategoryRetentionDays(key) {
			return false
		}
	}
	return true
}

package storage

import (
	"reflect"

	"cyberstrike-ai/internal/config"
)

// Inspect includes disabled categories, but has no file removal path.
// A policy publication invalidates even an otherwise fresh cached report.
func (c *Cleaner) Inspect(refresh bool) *Report {
	st := c.storageConfig()
	c.mu.Lock()
	if !refresh && c.cacheTTL > 0 && c.cached != nil && c.now().Sub(c.cachedAt) < c.cacheTTL && reflect.DeepEqual(st, c.cachedPolicy) {
		cached := c.cached
		c.mu.Unlock()
		return cached
	}
	c.generation++
	generation := c.generation
	c.mu.Unlock()

	rep := c.preview(categories(), st, "inspect")
	c.mu.Lock()
	// An intervening cleanup or newer inspection supersedes this scan.
	if c.generation == generation {
		c.cached, c.cachedAt, c.cachedPolicy = rep, c.now(), st
	}
	c.mu.Unlock()
	return rep
}

func (c *Cleaner) invalidateCache() {
	c.mu.Lock()
	c.generation++
	c.cached = nil
	c.mu.Unlock()
}

func (c *Cleaner) preview(cats []category, st config.StorageConfig, trigger string) *Report {
	rep := &Report{DryRun: true, StartedAt: c.now(), Trigger: trigger}
	for _, cat := range cats {
		res := c.scan(cat, rep.StartedAt, st)
		rep.Categories = append(rep.Categories, res.report)
	}
	c.finishReport(rep)
	return rep
}

func (c *Cleaner) finishReport(rep *Report) {
	if rep.Categories == nil {
		rep.Categories = []CategoryReport{}
	}

	for _, cr := range rep.Categories {
		rep.Totals.Units += cr.Units
		rep.Totals.Bytes += cr.Bytes
		rep.Totals.ReclaimableUnits += cr.ReclaimableUnits
		rep.Totals.ReclaimableBytes += cr.ReclaimableBytes
		rep.Totals.RemovedUnits += cr.RemovedUnits
		rep.Totals.FreedBytes += cr.FreedBytes
		rep.Totals.SkippedActive += cr.SkippedActive
		rep.Totals.Errors += len(cr.Errors)
	}

	rep.Filesystem = c.filesystem()
	rep.DurationMS = c.now().Sub(rep.StartedAt).Milliseconds()
}

package storage

import (
	"context"
	"cyberstrike-ai/internal/maintenance"
	"errors"
	"time"

	"cyberstrike-ai/internal/config"

	"go.uber.org/zap"
)

// minSweepInterval is the floor for background cleanup, preventing continuous disk walks when interval_minutes is set very low.
const minSweepInterval = 5 * time.Minute

// sweepCheckInterval is the wake-up granularity of the background loop.
// It cannot simply sleep for the whole interval: if interval_minutes changes from 60 to 5,
// that would only take effect after the current 60-minute sleep ends. Short wake-ups plus a due check bound the delay to one interval.
const sweepCheckInterval = time.Minute

// Service drives automatic background cleanup.
type Service struct {
	cleaner *Cleaner
	cfg     *config.Config
	logger  *zap.Logger
}

// NewService creates the background cleanup service.
func NewService(cleaner *Cleaner, cfg *config.Config, logger *zap.Logger) *Service {
	return &Service{cleaner: cleaner, cfg: cfg, logger: logger}
}

// AutoCleanEnabled reports whether automatic background cleanup is enabled (off by default).
func (s *Service) AutoCleanEnabled() bool {
	if s == nil || s.cfg == nil {
		return false
	}
	return s.cfg.Storage.AutoCleanEffective()
}

// Interval returns the cleanup interval; it is re-read each round, so config changes need no restart.
func (s *Service) Interval() time.Duration {
	if s == nil || s.cfg == nil {
		return minSweepInterval
	}
	d := time.Duration(s.cfg.Storage.IntervalMinutesEffective()) * time.Minute
	if d < minSweepInterval {
		return minSweepInterval
	}
	return d
}

// PurgeExpired runs one automatic cleanup round; it returns immediately when auto cleanup is off.
func (s *Service) PurgeExpired() {
	_, release, e := maintenance.Lease(context.Background())
	if e != nil {
		return
	}
	defer release()
	if s == nil || s.cleaner == nil || !s.AutoCleanEnabled() {
		return
	}
	if _, err := s.cleaner.Clean(CleanRequest{Trigger: "schedule"}); err != nil {
		if s.logger != nil {
			// A concurrency conflict is not a failure: another round is running, so just skip.
			if errors.Is(err, ErrCleanupInProgress) {
				s.logger.Debug("storage cleanup already in progress, skipping this round")
				return
			}
			s.logger.Warn("automatic runtime storage cleanup failed", zap.Error(err))
		}
	}
}

// StartRetentionLoop periodically cleans runtime storage garbage at the configured interval.
// It wakes at sweepCheckInterval granularity and runs only when due, so changes to interval_minutes take effect within one tick.
func StartRetentionLoop(s *Service, logger *zap.Logger) {
	if s == nil || s.cleaner == nil {
		return
	}
	// Run one round right after startup so a configured cleanup does not have to wait a full interval;
	// this runs in a goroutine so the full directory walk does not block startup.
	go func() {
		s.PurgeExpired()
		last := time.Now()
		ticker := time.NewTicker(sweepCheckInterval)
		defer ticker.Stop()
		for range ticker.C {
			if time.Since(last) < s.Interval() {
				continue
			}
			last = time.Now()
			s.PurgeExpired()
			if logger != nil {
				logger.Debug("storage retention tick completed")
			}
		}
	}()
}

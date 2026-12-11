package project

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestNoiseGovernorConcurrencyAndRPS(t *testing.T) {
	gov := NewNoiseGovernor()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// quiet = 2 RPS, max 1 concurrent.
	rel1, _, err := gov.Acquire(ctx, "Target.Example.com", "quiet")
	if err != nil {
		t.Fatalf("first acquire failed: %v", err)
	}
	var secondAcquired atomic.Bool
	done := make(chan error, 1)
	go func() {
		rel2, _, err := gov.Acquire(ctx, "target.example.com", "quiet")
		if err != nil {
			done <- err
			return
		}
		secondAcquired.Store(true)
		rel2()
		done <- nil
	}()

	time.Sleep(60 * time.Millisecond)
	if secondAcquired.Load() {
		t.Fatal("second request bypassed quiet max_concurrent=1 limit")
	}
	rel1()
	if err := <-done; err != nil {
		t.Fatalf("second acquire failed: %v", err)
	}
	if !secondAcquired.Load() {
		t.Fatal("second request did not acquire after release")
	}
	snap := gov.Snapshot()
	if snap.ActiveHosts != 1 || snap.TotalThrottled == 0 {
		t.Fatalf("unexpected governor snapshot: %+v", snap)
	}
}

func TestNoiseGovernorRetryAfterBackoff(t *testing.T) {
	gov := NewNoiseGovernor()
	gov.ObserveResponse("api.example.com", 429, "1")
	snap := gov.Snapshot()
	if snap.ActiveBackoffs != 1 {
		t.Fatalf("expected 1 active backoff, got %+v", snap)
	}

	shortCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, _, err := gov.Acquire(shortCtx, "api.example.com", "off"); err == nil {
		t.Fatal("expected acquire to wait/cancel during active Retry-After backoff even when profile is off")
	}
}

func TestProjectNoiseProfileParsing(t *testing.T) {
	if got := ProjectNoiseProfile(`{"noise_profile":"quiet"}`); got != "quiet" {
		t.Fatalf("got %q, want quiet", got)
	}
	if got := ProjectNoiseProfile(`{"noise_profile":"off"}`); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
	if got := ProjectNoiseProfile(`{"noise_profile":"unknown"}`); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}

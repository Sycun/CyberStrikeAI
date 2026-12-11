package project

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	maxTrackedNoiseHosts = 1024
	maxBackoffSeconds    = 120
	maxDefaultBackoffSec = 30
)

type hostThrottleState struct {
	host                string
	profile             string
	limiter             *rate.Limiter
	inFlight            int
	maxConcurrent       int
	backoffUntil        time.Time
	consecutiveThrottle int
	throttledCount      int64
	lastUsed            time.Time
	notify              chan struct{}
}

// HostNoiseStatus summarizes live throttling/backoff state for one target host.
type HostNoiseStatus struct {
	Host           string `json:"host"`
	Profile        string `json:"profile"`
	InFlight       int    `json:"in_flight"`
	MaxConcurrent  int    `json:"max_concurrent"`
	BackoffUntil   string `json:"backoff_until,omitempty"`
	ThrottledCount int64  `json:"throttled_count"`
}

// NoiseGovernorSnapshot provides read-only runtime observability for health checks.
type NoiseGovernorSnapshot struct {
	ActiveHosts    int               `json:"active_hosts"`
	ActiveBackoffs int               `json:"active_backoffs"`
	TotalThrottled int64             `json:"total_throttled"`
	Hosts          []HostNoiseStatus `json:"hosts"`
}

// NoiseGovernor enforces shared per-host RPS, in-flight concurrency, and 429/503 Retry-After backoff
// across concurrent sessions, agents, and manual repeater requests.
type NoiseGovernor struct {
	mu    sync.Mutex
	hosts map[string]*hostThrottleState
	now   func() time.Time
}

func NewNoiseGovernor() *NoiseGovernor {
	return &NoiseGovernor{
		hosts: map[string]*hostThrottleState{},
		now:   time.Now,
	}
}

func normalizeGovernorHost(host string) string {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
		h = h[1 : len(h)-1]
	}
	return h
}

func (g *NoiseGovernor) getOrCreateLocked(host, profile string, rps, concurrent int) *hostThrottleState {
	st, ok := g.hosts[host]
	if !ok {
		if len(g.hosts) >= maxTrackedNoiseHosts {
			g.evictOldestLocked()
		}
		st = &hostThrottleState{
			host:   host,
			notify: make(chan struct{}),
		}
		g.hosts[host] = st
	}
	if st.profile != profile || st.limiter == nil {
		burst := concurrent
		if burst < 1 {
			burst = 1
		}
		st.profile = profile
		st.maxConcurrent = concurrent
		st.limiter = rate.NewLimiter(rate.Limit(rps), burst)
	}
	st.lastUsed = g.now()
	return st
}

func (g *NoiseGovernor) evictOldestLocked() {
	var oldestKey string
	var oldestTime time.Time
	for k, v := range g.hosts {
		if v.inFlight > 0 {
			continue
		}
		if oldestKey == "" || v.lastUsed.Before(oldestTime) {
			oldestKey = k
			oldestTime = v.lastUsed
		}
	}
	if oldestKey != "" {
		delete(g.hosts, oldestKey)
	}
}

// Acquire blocks until backoff expires, a per-host concurrency slot is available, and the RPS token bucket permits dispatch.
// When profile is empty or "off", it still respects any active 429/503 backoff window on that host and otherwise proceeds immediately.
func (g *NoiseGovernor) Acquire(ctx context.Context, host, profile string) (func(), time.Duration, error) {
	if g == nil {
		return func() {}, 0, nil
	}
	h := normalizeGovernorHost(host)
	if h == "" {
		return func() {}, 0, nil
	}
	start := g.now()
	rps, concurrent, activeProfile := NoiseLimits(profile)

	for {
		g.mu.Lock()
		st, exists := g.hosts[h]
		if !activeProfile {
			if !exists || !st.backoffUntil.After(g.now()) {
				g.mu.Unlock()
				return func() {}, g.now().Sub(start), nil
			}
			waitDur := st.backoffUntil.Sub(g.now())
			st.throttledCount++
			g.mu.Unlock()
			if err := sleepWithContext(ctx, waitDur); err != nil {
				return func() {}, g.now().Sub(start), err
			}
			continue
		}

		st = g.getOrCreateLocked(h, strings.ToLower(strings.TrimSpace(profile)), rps, concurrent)
		now := g.now()
		if st.backoffUntil.After(now) {
			waitDur := st.backoffUntil.Sub(now)
			st.throttledCount++
			g.mu.Unlock()
			if err := sleepWithContext(ctx, waitDur); err != nil {
				return func() {}, g.now().Sub(start), err
			}
			continue
		}
		if st.inFlight >= st.maxConcurrent {
			waitCh := st.notify
			st.throttledCount++
			g.mu.Unlock()
			select {
			case <-ctx.Done():
				return func() {}, g.now().Sub(start), ctx.Err()
			case <-waitCh:
				continue
			}
		}

		// Reserve concurrency slot before waiting on token bucket so in-flight bound stays exact.
		st.inFlight++
		limiter := st.limiter
		g.mu.Unlock()

		var once sync.Once
		release := func() {
			once.Do(func() {
				g.mu.Lock()
				if cur, ok := g.hosts[h]; ok && cur.inFlight > 0 {
					cur.inFlight--
					cur.lastUsed = g.now()
					close(cur.notify)
					cur.notify = make(chan struct{})
				}
				g.mu.Unlock()
			})
		}

		if err := limiter.Wait(ctx); err != nil {
			release()
			return func() {}, g.now().Sub(start), err
		}
		waited := g.now().Sub(start)
		if waited >= 15*time.Millisecond {
			g.mu.Lock()
			if cur, ok := g.hosts[h]; ok {
				cur.throttledCount++
			}
			g.mu.Unlock()
		}
		return release, waited, nil
	}
}

// ObserveResponse updates per-host 429/503 Retry-After cooldown windows.
func (g *NoiseGovernor) ObserveResponse(host string, statusCode int, retryAfterHeader string) {
	if g == nil {
		return
	}
	h := normalizeGovernorHost(host)
	if h == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	if statusCode == http.StatusTooManyRequests || statusCode == http.StatusServiceUnavailable {
		st, ok := g.hosts[h]
		if !ok {
			if len(g.hosts) >= maxTrackedNoiseHosts {
				g.evictOldestLocked()
			}
			st = &hostThrottleState{host: h, notify: make(chan struct{})}
			g.hosts[h] = st
		}
		st.consecutiveThrottle++
		wait := parseRetryAfter(retryAfterHeader, now)
		if wait <= 0 {
			sec := 1 << min(st.consecutiveThrottle, 5) // 2, 4, 8, 16, 32 -> clamped to 30s
			if sec > maxDefaultBackoffSec {
				sec = maxDefaultBackoffSec
			}
			wait = time.Duration(sec) * time.Second
		}
		until := now.Add(wait)
		if until.After(st.backoffUntil) {
			st.backoffUntil = until
		}
		st.lastUsed = now
		return
	}
	if statusCode >= 200 && statusCode < 400 {
		if st, ok := g.hosts[h]; ok {
			st.consecutiveThrottle = 0
			st.lastUsed = now
		}
	}
}

// Snapshot returns a sorted read-only view of currently tracked host throttlers.
func (g *NoiseGovernor) Snapshot() NoiseGovernorSnapshot {
	snap := NoiseGovernorSnapshot{Hosts: []HostNoiseStatus{}}
	if g == nil {
		return snap
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	for _, st := range g.hosts {
		entry := HostNoiseStatus{
			Host:           st.host,
			Profile:        st.profile,
			InFlight:       st.inFlight,
			MaxConcurrent:  st.maxConcurrent,
			ThrottledCount: st.throttledCount,
		}
		if st.backoffUntil.After(now) {
			entry.BackoffUntil = st.backoffUntil.UTC().Format(time.RFC3339)
			snap.ActiveBackoffs++
		}
		snap.TotalThrottled += st.throttledCount
		snap.Hosts = append(snap.Hosts, entry)
	}
	sort.Slice(snap.Hosts, func(i, j int) bool {
		return snap.Hosts[i].Host < snap.Hosts[j].Host
	})
	snap.ActiveHosts = len(snap.Hosts)
	return snap
}

func parseRetryAfter(raw string, now time.Time) time.Duration {
	v := strings.TrimSpace(raw)
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs <= 0 {
			return 0
		}
		if secs > maxBackoffSeconds {
			secs = maxBackoffSeconds
		}
		return time.Duration(secs) * time.Second
	}
	if ts, err := http.ParseTime(v); err == nil {
		d := ts.Sub(now)
		if d <= 0 {
			return 0
		}
		if d > maxBackoffSeconds*time.Second {
			d = maxBackoffSeconds * time.Second
		}
		return d
	}
	return 0
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

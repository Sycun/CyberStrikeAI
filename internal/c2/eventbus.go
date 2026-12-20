package c2

import (
	"sync"
	"sync/atomic"
	"time"
)

// Event is the event unit transported internally by EventBus, a "live projection" of database.C2Event.
// The difference is:
//   - The database table keeps the full history for auditing and paginated listing;
//   - EventBus caches only the most recent N events for real-time push to online subscribers over SSE/WS.
type Event struct {
	ID        string                 `json:"id"`
	Level     string                 `json:"level"`
	Category  string                 `json:"category"`
	SessionID string                 `json:"sessionId,omitempty"`
	TaskID    string                 `json:"taskId,omitempty"`
	Message   string                 `json:"message"`
	Data      map[string]interface{} `json:"data,omitempty"`
	CreatedAt time.Time              `json:"createdAt"`
}

// EventBus is a simple in-memory broadcast bus.
// Design points:
//   - Multiple subscribers: each subscriber has its own buffered channel, so slow consumers cannot block the publisher;
//   - Drop when full: publishing never blocks, preventing listener accept loops / beacon handlers from getting stuck;
//   - Global filtering: subscriptions can restrict SessionID/Category so frontends subscribe on demand and save CPU;
//   - Safe close: Close() closes every subscriber channel to prevent goroutine leaks.
type EventBus struct {
	mu          sync.RWMutex
	subscribers map[string]*Subscription
	closed      bool
}

// Subscription is a subscription handle
type Subscription struct {
	ID        string
	Ch        chan *Event
	SessionID string // empty means unrestricted
	Category  string // empty means unrestricted
	Levels    map[string]struct{}
	dropCount atomic.Int64
}

// NewEventBus creates a bus
func NewEventBus() *EventBus {
	return &EventBus{subscribers: make(map[string]*Subscription)}
}

// Subscribe registers a subscriber and returns a Subscription; the caller is responsible for calling Unsubscribe later.
//   - bufferSize: per-subscriber channel capacity; 64-256 is recommended;
//   - sessionFilter / categoryFilter: empty string means unrestricted;
//   - levelFilter: e.g. []string{"warn","critical"}; nil/empty means accept all.
func (b *EventBus) Subscribe(id string, bufferSize int, sessionFilter, categoryFilter string, levelFilter []string) *Subscription {
	if bufferSize <= 0 {
		bufferSize = 128
	}
	sub := &Subscription{
		ID:        id,
		Ch:        make(chan *Event, bufferSize),
		SessionID: sessionFilter,
		Category:  categoryFilter,
	}
	if len(levelFilter) > 0 {
		sub.Levels = make(map[string]struct{}, len(levelFilter))
		for _, l := range levelFilter {
			sub.Levels[l] = struct{}{}
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		close(sub.Ch)
		return sub
	}
	b.subscribers[id] = sub
	return sub
}

// Unsubscribe removes a subscriber and closes its channel
func (b *EventBus) Unsubscribe(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if sub, ok := b.subscribers[id]; ok {
		delete(b.subscribers, id)
		close(sub.Ch)
	}
}

// Publish broadcasts an event to all subscribers; non-blocking, silently drops when a channel is full
func (b *EventBus) Publish(e *Event) {
	if e == nil {
		return
	}
	b.mu.RLock()
	subs := make([]*Subscription, 0, len(b.subscribers))
	for _, s := range b.subscribers {
		if s.matches(e) {
			subs = append(subs, s)
		}
	}
	closed := b.closed
	b.mu.RUnlock()
	if closed {
		return
	}
	for _, s := range subs {
		select {
		case s.Ch <- e:
		default:
			s.dropCount.Add(1)
		}
	}
}

// Close shuts down the bus and stops all subscriptions
func (b *EventBus) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	for id, s := range b.subscribers {
		close(s.Ch)
		delete(b.subscribers, id)
	}
}

func (s *Subscription) matches(e *Event) bool {
	if s.SessionID != "" && e.SessionID != s.SessionID {
		return false
	}
	if s.Category != "" && e.Category != s.Category {
		return false
	}
	if len(s.Levels) > 0 {
		if _, ok := s.Levels[e.Level]; !ok {
			return false
		}
	}
	return true
}

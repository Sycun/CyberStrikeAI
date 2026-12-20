package c2

import (
	"strings"
	"sync"

	"cyberstrike-ai/internal/database"

	"go.uber.org/zap"
)

// Listener is the listener abstraction: every transport (TCP/HTTP/HTTPS/WS/DNS) implements this interface;
// Manager does not know implementation details and creates instances through ListenerRegistry factories.
type Listener interface {
	// Type returns the current listener's type string (e.g. "tcp_reverse")
	Type() string
	// Start starts listening; should return ErrPortInUse if the port is already occupied
	Start() error
	// Stop stops listening and releases all related goroutines (must not panic)
	Stop() error
}

// ListenerCreationCtx is the context a factory receives when initializing a listener
type ListenerCreationCtx struct {
	Listener *database.C2Listener
	Config   *ListenerConfig
	Manager  *Manager
	Logger   *zap.Logger
}

// ListenerFactory creates listener instances; the returned instance has not been started yet
type ListenerFactory func(ctx ListenerCreationCtx) (Listener, error)

// ListenerRegistry maps type -> factory; concrete implementations are registered by internal/app at startup,
// and tests can also inject mock factories to override.
type ListenerRegistry struct {
	mu        sync.RWMutex
	factories map[string]ListenerFactory
}

// NewListenerRegistry creates an empty registry
func NewListenerRegistry() *ListenerRegistry {
	return &ListenerRegistry{factories: make(map[string]ListenerFactory)}
}

// Register registers a listener factory
func (r *ListenerRegistry) Register(typeName string, f ListenerFactory) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.factories[strings.ToLower(strings.TrimSpace(typeName))] = f
}

// Get retrieves a factory; nil means not registered
func (r *ListenerRegistry) Get(typeName string) ListenerFactory {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.factories[strings.ToLower(strings.TrimSpace(typeName))]
}

// RegisteredTypes lists registered types for frontend enumeration
func (r *ListenerRegistry) RegisteredTypes() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.factories))
	for k := range r.factories {
		out = append(out, k)
	}
	return out
}

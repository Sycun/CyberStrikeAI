package maintenance

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
)

var gate sync.RWMutex
var active atomic.Bool

func Active() bool { return active.Load() }
func Begin() (func(), error) {
	if !gate.TryLock() {
		return nil, errors.New("the instance still has running or write operations; pause tasks and try again")
	}
	active.Store(true)
	return func() { active.Store(false); gate.Unlock() }, nil
}
func Lease(ctx context.Context) (context.Context, func(), error) {
	if !gate.TryRLock() {
		return ctx, nil, errors.New("the instance is being backed up or migrated; try again later")
	}
	return ctx, gate.RUnlock, nil
}

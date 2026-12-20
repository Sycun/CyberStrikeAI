package handler

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
)

// AgentTurnLoopManager serializes deferred system turns (such as ASM post-scan
// continuations) per conversation on top of AgentTaskManager without coupling
// to any specific third-party agent framework.
type AgentTurnLoopManager struct {
	ctx    context.Context
	tasks  *AgentTaskManager
	logger *zap.Logger

	mu     sync.Mutex
	queues map[string]*conversationTurnQueue
}

type conversationTurnQueue struct {
	items   []*agentTurnLoopItem
	running bool
}

type agentTurnLoopItem struct {
	id             string
	conversationID string
	requestCtx     context.Context
	execute        func(context.Context) error
	done           chan error
}

func NewAgentTurnLoopManager(ctx context.Context, tasks *AgentTaskManager, logger *zap.Logger) *AgentTurnLoopManager {
	if ctx == nil {
		ctx = context.Background()
	}
	return &AgentTurnLoopManager{
		ctx:    ctx,
		tasks:  tasks,
		logger: logger,
		queues: make(map[string]*conversationTurnQueue),
	}
}

func (m *AgentTurnLoopManager) EnqueueAndWait(
	ctx context.Context,
	conversationID, itemID string,
	execute func(context.Context) error,
) error {
	if m == nil || m.tasks == nil {
		return fmt.Errorf("Agent TurnLoop is not initialized")
	}
	conversationID = strings.TrimSpace(conversationID)
	itemID = strings.TrimSpace(itemID)
	if conversationID == "" || itemID == "" || execute == nil {
		return fmt.Errorf("Agent TurnLoop parameters are incomplete")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := m.ctx.Err(); err != nil {
		return err
	}
	item := &agentTurnLoopItem{
		id:             itemID,
		conversationID: conversationID,
		requestCtx:     ctx,
		execute:        execute,
		done:           make(chan error, 1),
	}

	m.mu.Lock()
	q := m.queues[conversationID]
	if q == nil {
		q = &conversationTurnQueue{}
		m.queues[conversationID] = q
	}
	q.items = append(q.items, item)
	startWorker := !q.running
	if startWorker {
		q.running = true
	}
	m.mu.Unlock()

	if startWorker {
		go m.drainConversation(conversationID, q)
	}

	select {
	case err := <-item.done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-m.ctx.Done():
		return m.ctx.Err()
	}
}

func (m *AgentTurnLoopManager) drainConversation(conversationID string, q *conversationTurnQueue) {
	for {
		m.mu.Lock()
		if len(q.items) == 0 {
			q.running = false
			if m.queues[conversationID] == q {
				delete(m.queues, conversationID)
			}
			m.mu.Unlock()
			return
		}
		item := q.items[0]
		q.items = q.items[1:]
		m.mu.Unlock()

		item.done <- m.runSingleItem(item)
		close(item.done)
	}
}

func (m *AgentTurnLoopManager) runSingleItem(item *agentTurnLoopItem) error {
	runCtx, cancel := mergeTurnContexts(m.ctx, item.requestCtx)
	defer cancel()

	for {
		if err := runCtx.Err(); err != nil {
			return err
		}
		if err := m.tasks.WaitConversationIdle(runCtx, item.conversationID); err != nil {
			return err
		}
		err := item.execute(runCtx)
		if err != nil && errors.Is(err, ErrTaskAlreadyRunning) {
			timer := time.NewTimer(25 * time.Millisecond)
			select {
			case <-runCtx.Done():
				timer.Stop()
				return runCtx.Err()
			case <-timer.C:
			}
			continue
		}
		return err
	}
}

func mergeTurnContexts(appCtx, reqCtx context.Context) (context.Context, context.CancelFunc) {
	if appCtx == nil {
		appCtx = context.Background()
	}
	if reqCtx == nil {
		return context.WithCancel(appCtx)
	}
	ctx, cancel := context.WithCancel(reqCtx)
	stop := context.AfterFunc(appCtx, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

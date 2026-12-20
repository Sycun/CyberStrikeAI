package c2

import "context"

type hitlRunCtxKey struct{}

// WithHITLRunContext attaches runCtx (usually the lifecycle of the whole Agent / SSE request) to the given ctx.
// The ctx received by an MCP tool handler may be a child context with a per-tool timeout that is cancelled when the tool returns;
// dangerous-task HITL should wait for human approval using runCtx via HITLUserContext.
func WithHITLRunContext(ctx, runCtx context.Context) context.Context {
	if ctx == nil || runCtx == nil {
		return ctx
	}
	return context.WithValue(ctx, hitlRunCtxKey{}, runCtx)
}

// HITLUserContext returns the context to use while waiting for HITL on C2 dangerous tasks:
// if a longer-lived runCtx was injected with WithHITLRunContext, it is returned; otherwise ctx is returned.
func HITLUserContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	if v := ctx.Value(hitlRunCtxKey{}); v != nil {
		if run, ok := v.(context.Context); ok && run != nil {
			return run
		}
	}
	return ctx
}

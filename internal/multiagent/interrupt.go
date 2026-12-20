package multiagent

import "errors"

// ErrInterruptContinue is used as a context.CancelCause: when the user chooses "interrupt and continue" and no MCP tool is currently running,
// it cancels the current reasoning/streaming output and automatically continues the next turn within the same conversation task with the user's supplemental note (similar to a Hermes-style human turn).
var ErrInterruptContinue = errors.New("agent interrupt: continue with user-supplied context")

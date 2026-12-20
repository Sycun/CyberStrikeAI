package multiagent

import (
	"strings"
	"time"

	"cyberstrike-ai/internal/config"
)

const defaultEmptyResponseContinueMaxAttempts = 5

// IsEmptyResponseResult reports whether the run ended with a "no assistant text captured" placeholder (not a real user-visible reply).
func IsEmptyResponseResult(result *RunResult) bool {
	if result == nil {
		return false
	}
	return isEmptyResponseText(result.Response)
}

func isEmptyResponseText(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	// Match the English placeholder and keep the legacy Chinese placeholder for historical records.
	return strings.Contains(s, "no assistant text was captured") ||
		strings.Contains(s, "\u672a\u6355\u83b7\u5230\u52a9\u624b\u6587\u672c\u8f93\u51fa")
}

// HasResumeTrace reports whether the trace is non-empty so a resume has context to recover.
func HasResumeTrace(result *RunResult) bool {
	if result == nil {
		return false
	}
	s := strings.TrimSpace(result.LastAgentTraceInput)
	return s != "" && s != "[]" && s != "null"
}

// EmptyResponseContinueMaxAttemptsFromConfig returns the handler-level backoff resume cap when no assistant text is produced; 0 means the default of 5.
func EmptyResponseContinueMaxAttemptsFromConfig(mw *config.AgentTuningConfig) int {
	if mw != nil && mw.EmptyResponseContinueMaxAttempts > 0 {
		return mw.EmptyResponseContinueMaxAttempts
	}
	return defaultEmptyResponseContinueMaxAttempts
}

// EmptyResponseContinueBackoff uses the same exponential backoff as run_retry (2s, 4s, 8s... capped).
func EmptyResponseContinueBackoff(attempt int, mw *config.AgentTuningConfig) time.Duration {
	maxBackoff := defaultRunRetryMaxBackoff
	if mw != nil && mw.RunRetryMaxBackoffSec > 0 {
		maxBackoff = time.Duration(mw.RunRetryMaxBackoffSec) * time.Second
	}
	return transientRetryBackoff(attempt, maxBackoff)
}

// FormatEmptyResponseContinueUserMessage is the user turn injected during automatic resume (not written to the messages table bubble).
func FormatEmptyResponseContinueUserMessage() string {
	return strings.TrimSpace(`[Auto resume]
The previous Agent session produced no visible assistant text (the stream may have been interrupted or only tool calls completed). Continue from the existing trace and tool results, and provide a progress summary; do not repeat completed steps.`)
}

package openai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"

	"cyberstrike-ai/internal/config"
)

// sessionHeaderPlaceholder is the placeholder in custom request header values that represents the "current conversation ID".
// Example configuration (config file or settings page):
//
//	headers:
//	  x-opencode-session: %session_id%
//
// It is replaced with the current conversation's conversation id when sent.
// Note: do not use {{...}} syntax; index.html is a Go template and it will be parsed as a template function.
const sessionHeaderPlaceholder = "%session_id%"

const (
	openCodeSessionHeader = config.OpenCodeSessionHeader
	openCodeUserAgent     = "CyberStrikeAI/1.0"
)

type sessionIDContextKey struct{}

// WithSessionID injects the current conversation ID into ctx. The handler injects it once when a task starts,
// so subsequent HTTP requests from the Agent ChatModel and the built-in Client can read it from the request context.
func WithSessionID(ctx context.Context, sessionID string) context.Context {
	if ctx == nil {
		return nil
	}
	id := strings.TrimSpace(sessionID)
	if id == "" {
		return ctx
	}
	return context.WithValue(ctx, sessionIDContextKey{}, id)
}

// SessionIDFromContext reads the conversation ID from ctx, returning an empty string if none was injected.
func SessionIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(sessionIDContextKey{}).(string)
	return v
}

// renderHeaderValue replaces %session_id% in value with the current conversation ID.
// The second return value is false when the header depends on a session ID that is unavailable in the context; it should be skipped
// to avoid sending the literal "%session_id%" upstream and polluting upstream data.
func renderHeaderValue(value, sessionID string) (string, bool) {
	if !strings.Contains(value, sessionHeaderPlaceholder) {
		return value, true
	}
	id := strings.TrimSpace(sessionID)
	if id == "" {
		return "", false
	}
	return strings.ReplaceAll(value, sessionHeaderPlaceholder, id), true
}

// normalizedCustomHeaders returns normalized custom request headers:
// it trims whitespace around names and drops empty names/values for safe insertion into http.Header.
func normalizedCustomHeaders(cfg *config.OpenAIConfig) map[string]string {
	if cfg == nil || len(cfg.Headers) == 0 {
		return nil
	}
	out := make(map[string]string, len(cfg.Headers))
	for name, value := range cfg.Headers {
		name = strings.TrimSpace(name)
		if name == "" || strings.TrimSpace(value) == "" {
			continue
		}
		out[name] = value
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// openCodeFallbackSessionID returns a stable identifier when an OpenCode
// endpoint is called outside a conversation (for example a background audit or
// metadata probe). The header must still be present, otherwise OpenCode Go
// rejects text requests with MissingSessionID.
func openCodeFallbackSessionID(cfg *config.OpenAIConfig) string {
	seed := ""
	if cfg != nil {
		seed = strings.TrimSpace(cfg.APIKey) + "\x00" + strings.TrimSpace(cfg.BaseURL) + "\x00" + strings.TrimSpace(cfg.Model)
	}
	if strings.Trim(seed, "\x00") == "" {
		return "cyberstrike-ai"
	}
	sum := sha256.Sum256([]byte(seed))
	return "csai-" + hex.EncodeToString(sum[:12])
}

// ResolveModelHeaders returns the complete outbound header set for a model
// request: configured custom headers plus automatic OpenCode session headers.
//
// On OpenCode Console/Go endpoints the x-opencode-session header is always
// present. It uses the current conversation ID when available, a stable
// fallback otherwise, and never overrides an explicitly configured header.
func ResolveModelHeaders(cfg *config.OpenAIConfig, sessionID string) map[string]string {
	if cfg == nil {
		return nil
	}
	isOpenCode := cfg.IsOpenCodeEndpoint()
	id := strings.TrimSpace(sessionID)
	if isOpenCode && id == "" {
		id = openCodeFallbackSessionID(cfg)
	}

	out := make(map[string]string, len(cfg.Headers)+2)
	hasOpenCodeSession := false
	hasUserAgent := false
	for name, value := range cfg.Headers {
		name = strings.TrimSpace(name)
		if name == "" || strings.TrimSpace(value) == "" {
			continue
		}
		if strings.EqualFold(name, openCodeSessionHeader) {
			hasOpenCodeSession = true
		}
		if strings.EqualFold(name, "User-Agent") {
			hasUserAgent = true
		}
		if strings.Contains(value, sessionHeaderPlaceholder) {
			if id == "" {
				// Preserve the historical behavior for non-OpenCode gateways:
				// never send the literal placeholder when there is no session.
				continue
			}
			value = strings.ReplaceAll(value, sessionHeaderPlaceholder, id)
		}
		out[name] = value
	}
	if isOpenCode {
		if !hasOpenCodeSession {
			out[openCodeSessionHeader] = id
		}
		if !hasUserAgent {
			out["User-Agent"] = openCodeUserAgent
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// applyCustomHeaders writes the channel's configured custom request headers to the request.
// Built-in headers with the same name (Authorization, Content-Type, etc.) are overridden by configured values,
// so third-party OpenAI-compatible gateways that only accept private auth headers can also be called normally.
// The %session_id% token in values is replaced with the current conversation ID from the request context;
// OpenCode endpoints automatically add a stable x-opencode-session header when it is not configured.
func applyCustomHeaders(req *http.Request, cfg *config.OpenAIConfig) {
	if req == nil || req.Header == nil {
		return
	}
	headers := ResolveModelHeaders(cfg, SessionIDFromContext(req.Context()))
	for name, value := range headers {
		req.Header.Set(name, value)
	}
}

// headersRoundTripper injects channel custom request headers into requests going through the Agent ChatModel.
type headersRoundTripper struct {
	base http.RoundTripper
	cfg  *config.OpenAIConfig
}

func (rt *headersRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	base := http.DefaultTransport
	if rt != nil && rt.base != nil {
		base = rt.base
	}
	if rt == nil || req == nil {
		return base.RoundTrip(req)
	}
	cloned := req.Clone(req.Context())
	applyCustomHeaders(cloned, rt.cfg)
	return base.RoundTrip(cloned)
}

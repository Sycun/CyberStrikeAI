package openai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/llmpolicy"

	"github.com/google/uuid"
)

// sessionHeaderPlaceholder 是自定义请求头值里代表「当前对话 ID」的占位符。
// 写入方式（配置文件或设置页）示例：
//
//	headers:
//	  x-opencode-session: "%session_id%"
//
// 实际下发时会替换为当前对话的 conversation id。
// 注意：不要使用 {{...}} 语法，index.html 是 Go 模板，会被当作模板函数解析。
const sessionHeaderPlaceholder = "%session_id%"

type sessionIDContextKey struct{}

// WithSessionID 把当前对话 ID 注入 ctx。handler 在任务开始时注入一次，
// 后续 Agent ChatModel 与内置 Client 发出的 HTTP 请求都能在请求上下文里读到。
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

// SessionIDFromContext 读取 ctx 中的对话 ID，未注入时返回空串。
func SessionIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(sessionIDContextKey{}).(string)
	return v
}

// renderHeaderValue 把值里的 %session_id% 替换为当前对话 ID。
// 第二个返回值为 false 表示该头依赖会话 ID 但上下文里取不到，应当跳过下发，
// 避免把字面量 "%session_id%" 发给上游造成脏数据。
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

// Only the official Go service gets automatic routing metadata. Model names,
// URL substrings and compatible third-party gateways are not sufficient.
func isOpenCodeGo(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil ||
		(!strings.EqualFold(u.Host, "opencode.ai") && !strings.EqualFold(u.Host, "opencode.ai:443")) {
		return false
	}
	p := path.Clean(u.Path) + "/"
	return strings.HasPrefix(p, "/inference/go/") || strings.HasPrefix(p, "/zen/go/")
}

// ProbeSessionID keeps a single probe's metadata and completion together
// without pooling independent OpenCode Go probes into one conversation.
func ProbeSessionID(baseURL, fallback string) string {
	if isOpenCodeGo(baseURL) {
		return uuid.NewString()
	}
	return fallback
}

// ModelRequestHeaders renders a fresh map for both the HTTP and Pi adapters.
// Never persist the per-request defaults or mutate a shared channel map.
func ModelRequestHeaders(baseURL string, configured map[string]string, sessionID string) map[string]string {
	return ModelRequestHeadersWithPolicy(baseURL, "", configured, sessionID, config.CacheAffinityConfig{})
}

// ModelRequestHeadersWithPolicy resolves both provider-specific Prompt Cache Affinity
// sticky session headers and user-configured request headers without mutating shared maps.
func ModelRequestHeadersWithPolicy(baseURL, provider string, configured map[string]string, sessionID string, affinity config.CacheAffinityConfig) map[string]string {
	goService := isOpenCodeGo(baseURL)
	sessionID = strings.TrimSpace(sessionID)
	cachePol := llmpolicy.Resolve(baseURL, provider, sessionID, affinity)
	if !goService && len(configured) == 0 && cachePol.SessionHeaderName == "" {
		return nil
	}
	out := make(map[string]string, len(configured)+3)
	if cachePol.SessionHeaderName != "" && cachePol.SessionHeaderValue != "" {
		out[cachePol.SessionHeaderName] = cachePol.SessionHeaderValue
	}
	if goService {
		if sessionID == "" {
			// A standalone generation has no parent conversation.
			sessionID = uuid.NewString()
		}
		// A local conversation key may include user or project identifiers.
		// Keep the routing ID stable without exporting those identifiers.
		digest := sha256.Sum256([]byte("opencode-go\x00" + sessionID))
		out["x-opencode-session"] = hex.EncodeToString(digest[:16])
		out["User-Agent"] = "CyberStrikeAI"
	}
	for name, value := range configured {
		name = strings.TrimSpace(name)
		if name == "" || strings.TrimSpace(value) == "" {
			continue
		}
		rendered, ok := renderHeaderValue(value, sessionID)
		if !ok {
			continue
		}
		// Pi merges JavaScript objects before constructing HTTP headers.
		// Match its exact key spelling so an override cannot create two values.
		switch {
		case strings.EqualFold(name, "x-opencode-session"):
			name = "x-opencode-session"
		case strings.EqualFold(name, "User-Agent"):
			name = "User-Agent"
		}
		out[name] = rendered
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// applyCustomHeaders 把渠道配置的自定义请求头写入请求。
// 同名的内置头（Authorization、Content-Type 等）会被配置值覆盖，
// 因此只接受私有鉴权头的第三方 OpenAI 兼容网关也能正常调用。
// 值中的 %session_id% 会替换为请求上下文里的当前对话 ID。
func applyCustomHeaders(req *http.Request, cfg *config.OpenAIConfig) map[string]string {
	if req == nil || req.Header == nil || req.URL == nil || cfg == nil {
		return nil
	}
	headers := ModelRequestHeadersWithPolicy(req.URL.String(), cfg.Provider, cfg.Headers, SessionIDFromContext(req.Context()), cfg.CacheAffinity)
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	return headers
}

// Do not pass header templates to the diagnostic recorder. It needs the
// values actually sent on this request in order to redact reflected data.
func (c *Client) doModelRequest(req *http.Request) (*http.Response, error) {
	cfg := *c.config
	cfg.Headers = applyCustomHeaders(req, &cfg)
	return customHeaderHTTPClient(c.httpClient, &cfg).Do(req)
}

// RedactDiagnostic masks values that a provider may echo in error messages.
// Never apply this to successful model output.
func (c *Client) RedactDiagnostic(ctx context.Context, text string) string {
	if c.config == nil || text == "" {
		return text
	}
	// Longest matches first, in one pass. Short values must not replace
	// pieces of a longer private value or of the redaction marker itself.
	var values []string
	for _, value := range c.config.Headers {
		if v, ok := renderHeaderValue(value, SessionIDFromContext(ctx)); ok && v != "" {
			values = append(values, v)
			if token, bearer := strings.CutPrefix(v, "Bearer "); bearer && token != "" {
				values = append(values, token)
			}
		}
	}
	if len(c.config.APIKey) >= 4 {
		values = append(values, c.config.APIKey)
	}
	if len(values) == 0 {
		return text
	}
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	pairs := make([]string, 0, 2*len(values))
	for _, v := range values {
		pairs = append(pairs, v, "[REDACTED]")
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

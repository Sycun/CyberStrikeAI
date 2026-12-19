package config

import (
	"net/url"
	"strings"
)

const (
	// OpenCodeSessionHeader is the session routing/prompt-cache header required
	// by OpenCode Go (and accepted by OpenCode Console inference endpoints).
	OpenCodeSessionHeader = "x-opencode-session"

	OpenCodeInferenceBaseURL   = "https://opencode.ai/inference"
	OpenCodeGoInferenceBaseURL = "https://opencode.ai/inference/go"
	OpenCodeOpenAIBaseURL      = "https://opencode.ai/inference/openai/v1"
	OpenCodeGoOpenAIBaseURL    = "https://opencode.ai/inference/go/openai/v1"
	OpenCodeAnthropicBaseURL   = "https://opencode.ai/inference/anthropic"
	OpenCodeGoAnthropicBaseURL = "https://opencode.ai/inference/go/anthropic"
	OpenCodeGoogleBaseURL      = "https://opencode.ai/inference/google/v1beta"
	OpenCodeGoogleGoBaseURL    = "https://opencode.ai/inference/go/google/v1beta"
)

func normalizedOpenCodeProviderName(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "_", "-")
	s = strings.ReplaceAll(s, " ", "-")
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	return s
}

// IsOpenCodeProviderName reports whether provider selects an OpenCode
// Console/Go inference provider (e.g. "opencode" or "opencode-go").
func IsOpenCodeProviderName(raw string) bool {
	p := normalizedOpenCodeProviderName(raw)
	return p == "opencode" || strings.HasPrefix(p, "opencode-") || strings.HasPrefix(p, "opencode/")
}

func isOpenCodeGoProviderName(raw string) bool {
	p := normalizedOpenCodeProviderName(raw)
	return p == "opencode-go" || strings.HasPrefix(p, "opencode-go-") || strings.HasPrefix(p, "opencode-go/")
}

func parseEndpointURL(raw string) *url.URL {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + strings.TrimLeft(raw, "/")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil
	}
	return u
}

func isOpenCodeHost(host string) bool {
	host = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(host), "www."))
	return host == "opencode.ai" || strings.HasSuffix(host, ".opencode.ai")
}

// IsOpenCodeEndpoint reports whether this channel targets OpenCode Console
// inference (including OpenCode Go), either through its host or provider name.
// OpenCode text-model requests require the x-opencode-session header.
func (c OpenAIConfig) IsOpenCodeEndpoint() bool {
	if IsOpenCodeProviderName(c.Provider) {
		return true
	}
	u := parseEndpointURL(c.BaseURL)
	return u != nil && isOpenCodeHost(u.Hostname())
}

// IsOpenCodeGoEndpoint reports whether this channel targets OpenCode Go.
func (c OpenAIConfig) IsOpenCodeGoEndpoint() bool {
	if isOpenCodeGoProviderName(c.Provider) {
		return true
	}
	u := parseEndpointURL(c.BaseURL)
	if u == nil || !isOpenCodeHost(u.Hostname()) {
		return false
	}
	path := strings.ToLower(strings.TrimRight(u.Path, "/"))
	return path == "/inference/go" || strings.HasPrefix(path, "/inference/go/")
}

func normalizeOpenCodeOpenAIBase(raw string, preferGo bool) string {
	u := parseEndpointURL(raw)
	if u == nil || !isOpenCodeHost(u.Hostname()) {
		return strings.TrimRight(strings.TrimSpace(raw), "/")
	}
	path := strings.TrimRight(u.Path, "/")
	switch strings.ToLower(path) {
	case "", "/", "/inference":
		if preferGo || strings.HasPrefix(strings.ToLower(path), "/inference/go") {
			path = "/inference/go/openai/v1"
		} else {
			path = "/inference/openai/v1"
		}
	case "/inference/openai":
		path = "/inference/openai/v1"
	case "/inference/go", "/inference/go/openai":
		path = "/inference/go/openai/v1"
	default:
		// Preserve already-qualified paths such as /inference/openai/v1,
		// /inference/go/openai/v1, and legacy /inference[/go]/v1 aliases.
	}
	u.Path = path
	u.RawPath = ""
	return strings.TrimRight(u.String(), "/")
}

func normalizeOpenCodeAnthropicBase(raw string, preferGo bool) string {
	u := parseEndpointURL(raw)
	if u == nil || !isOpenCodeHost(u.Hostname()) {
		return strings.TrimRight(strings.TrimSpace(raw), "/")
	}
	path := strings.TrimRight(u.Path, "/")
	lower := strings.ToLower(path)
	switch lower {
	case "", "/", "/inference":
		if preferGo {
			path = "/inference/go/anthropic"
		} else {
			path = "/inference/anthropic"
		}
	case "/inference/go":
		path = "/inference/go/anthropic"
	case "/inference/anthropic/v1":
		path = "/inference/anthropic"
	case "/inference/go/anthropic/v1":
		path = "/inference/go/anthropic"
	case "/inference/anthropic", "/inference/go/anthropic":
		// Already canonical for Anthropic SDK base URLs (SDK appends /v1/messages).
	default:
		// Preserve explicit custom paths.
	}
	u.Path = path
	u.RawPath = ""
	return strings.TrimRight(u.String(), "/")
}

func normalizeOpenCodeGoogleBase(raw string, preferGo bool) string {
	u := parseEndpointURL(raw)
	if u == nil || !isOpenCodeHost(u.Hostname()) {
		return strings.TrimRight(strings.TrimSpace(raw), "/")
	}
	path := strings.TrimRight(u.Path, "/")
	switch strings.ToLower(path) {
	case "", "/", "/inference":
		if preferGo {
			path = "/inference/go/google/v1beta"
		} else {
			path = "/inference/google/v1beta"
		}
	case "/inference/go", "/inference/go/google":
		path = "/inference/go/google/v1beta"
	case "/inference/google":
		path = "/inference/google/v1beta"
	default:
	}
	u.Path = path
	u.RawPath = ""
	return strings.TrimRight(u.String(), "/")
}

// OpenAIBaseURL returns the OpenAI-compatible base URL for this channel.
// It supplies OpenCode defaults for provider-only configurations and maps the
// documented https://opencode.ai/inference[/go] roots to their protocol paths,
// while preserving explicit versioned/custom paths.
func (c OpenAIConfig) OpenAIBaseURL() string {
	preferGo := isOpenCodeGoProviderName(c.Provider)
	raw := strings.TrimSpace(c.BaseURL)
	if raw == "" {
		if preferGo {
			return OpenCodeGoOpenAIBaseURL
		}
		if IsOpenCodeProviderName(c.Provider) {
			return OpenCodeOpenAIBaseURL
		}
		return ""
	}
	return normalizeOpenCodeOpenAIBase(raw, preferGo)
}

// AnthropicBaseURL returns the Anthropic Messages base URL for this channel.
// For OpenCode it strips the trailing /v1 because the Anthropic SDK/client
// appends /v1/messages itself.
func (c OpenAIConfig) AnthropicBaseURL() string {
	preferGo := isOpenCodeGoProviderName(c.Provider)
	raw := strings.TrimSpace(c.BaseURL)
	if raw == "" {
		if preferGo {
			return OpenCodeGoAnthropicBaseURL
		}
		if IsOpenCodeProviderName(c.Provider) {
			return OpenCodeAnthropicBaseURL
		}
		return ""
	}
	return normalizeOpenCodeAnthropicBase(raw, preferGo)
}

// GoogleBaseURL returns the Gemini-compatible base URL for this channel.
func (c OpenAIConfig) GoogleBaseURL() string {
	preferGo := isOpenCodeGoProviderName(c.Provider)
	raw := strings.TrimSpace(c.BaseURL)
	if raw == "" {
		if preferGo {
			return OpenCodeGoogleGoBaseURL
		}
		if IsOpenCodeProviderName(c.Provider) {
			return OpenCodeGoogleBaseURL
		}
		return ""
	}
	return normalizeOpenCodeGoogleBase(raw, preferGo)
}

// EffectiveAPIBaseURL returns the protocol-appropriate base URL used by the
// Pi runtime for a given API family.
func (c OpenAIConfig) EffectiveAPIBaseURL(api string) string {
	switch api {
	case "anthropic-messages":
		return c.AnthropicBaseURL()
	case "google-generative-ai":
		return c.GoogleBaseURL()
	case "openai-completions", "openai-responses":
		return c.OpenAIBaseURL()
	default:
		return strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	}
}

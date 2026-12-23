package handler

import (
	"fmt"
	"net/http"
	"strings"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/openai"
)

// resolveProbeHeaders restores only explicitly scoped, same-target secrets.
// Missing/ambiguous markers fail before any outbound HTTP request is made.
func (h *ConfigHandler) resolveProbeHeaders(req TestOpenAIRequest) (map[string]string, error) {
	if err := validateChannelHeaders(req.Headers); err != nil {
		return nil, err
	}
	needsStored := false
	for _, value := range req.Headers {
		if value == maskedSecret {
			needsStored = true
			break
		}
	}
	if !needsStored {
		return expandedProbeHeaders(req.Headers)
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.config == nil {
		return nil, fmt.Errorf("没有已保存的请求头凭据")
	}
	var stored config.OpenAIConfig
	switch {
	case req.ChannelID != "":
		ch, ok := h.config.AI.Channels[req.ChannelID]
		if !ok {
			return nil, fmt.Errorf("未知通道，无法恢复请求头凭据")
		}
		stored = ch.ToOpenAIConfig()
		if req.CredentialScope == "hitlAudit" {
			stored = h.config.Hitl.AuditModelEffective(stored)
		} else if req.CredentialScope != "" && req.CredentialScope != "openai" {
			return nil, fmt.Errorf("请求头凭据范围不匹配")
		}
	case req.CredentialScope == "hitlAudit":
		stored = h.config.Hitl.AuditModelEffective(h.config.OpenAI)
	case req.CredentialScope == "openai":
		stored = h.config.OpenAI
	default:
		return nil, fmt.Errorf("请指定通道或模型凭据范围以恢复请求头")
	}
	if !sameChannelHeaderIdentity(req.Provider, req.BaseURL, req.APIKey, stored.Provider, stored.BaseURL, stored.APIKey) {
		return nil, fmt.Errorf("模型身份或地址已改变，请重新填写请求头凭据")
	}
	out := make(map[string]string, len(req.Headers))
	for name, value := range req.Headers {
		if value == maskedSecret {
			found, err := storedHeaderValue(stored.Headers, name)
			if err != nil {
				return nil, err
			}
			value = found
		}
		out[name] = value
	}
	return expandedProbeHeaders(out)
}

func expandedProbeHeaders(headers map[string]string) (map[string]string, error) {
	expanded := config.ExpandHeaderMap(headers)
	if err := validateChannelHeaders(expanded); err != nil {
		return nil, err
	}
	return expanded, nil
}

func probeHeaderURL(provider, raw string) string {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		if probeHeaderProvider(provider) == "claude" {
			return "https://api.anthropic.com"
		}
		return "https://api.openai.com/v1"
	}
	return raw
}

// Metadata probes use the same resolved headers as connection tests. Redirects
// are disabled by the caller so provider credentials cannot change origin.
type contextProbeTransport struct {
	headers   map[string]string
	sessionID string
}

func (t contextProbeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	copy := req.Clone(req.Context())
	for key, value := range openai.ModelRequestHeaders(req.URL.String(), t.headers, t.sessionID) {
		copy.Header.Set(key, value)
	}
	return http.DefaultTransport.RoundTrip(copy)
}

func probeHeaderProvider(raw string) string {
	switch p := strings.ToLower(strings.TrimSpace(raw)); p {
	case "", "openai", "openai_compatible":
		return "openai"
	case "claude", "anthropic":
		return "claude"
	default:
		return p
	}
}

func sameChannelHeaderIdentity(providerA, urlA, keyA, providerB, urlB, keyB string) bool {
	pa := probeHeaderProvider(providerA)
	pb := probeHeaderProvider(providerB)
	return pa == pb &&
		probeHeaderURL(pa, urlA) == probeHeaderURL(pb, urlB) &&
		strings.TrimSpace(keyA) == strings.TrimSpace(keyB)
}

// Older model-list clients omit headers and expect the saved values. An
// explicit object (even {}) always describes the entire current draft.
func (h *ConfigHandler) listModelHeaders(req ListModelsRequest) (map[string]string, error) {
	if req.Headers != nil {
		return h.resolveProbeHeaders(req)
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.config == nil {
		return nil, nil
	}
	var stored config.OpenAIConfig
	switch {
	case req.ChannelID != "":
		ch, ok := h.config.AI.Channels[req.ChannelID]
		if !ok {
			return nil, nil
		}
		stored = ch.ToOpenAIConfig()
	case req.CredentialScope == "openai":
		stored = h.config.OpenAI
	default:
		return nil, nil
	}
	if !sameChannelHeaderIdentity(req.Provider, req.BaseURL, req.APIKey, stored.Provider, stored.BaseURL, stored.APIKey) {
		return nil, nil
	}
	return expandedProbeHeaders(stored.Headers)
}

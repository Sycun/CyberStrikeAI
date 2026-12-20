package config

import "strings"

// OpenAICfgEffective merges explicit embedding overrides with the connection
// settings of the selected AI channel (or the legacy openai config when no
// channels are configured). Empty provider/base_url/api_key values inherit from
// the base channel. An explicit base_url or api_key defines a custom endpoint
// boundary and does not inherit the base channel's custom request headers.
func (e EmbeddingConfig) OpenAICfgEffective(base OpenAIConfig) OpenAIConfig {
	out := base
	customEndpoint := strings.TrimSpace(e.BaseURL) != "" || strings.TrimSpace(e.APIKey) != ""
	if customEndpoint {
		out.Headers = nil
		out.ContextWindow = 0
		out.MaxTotalTokens = 0
		out.MaxCompletionTokens = 0
		out.ContextProfile = ""
	} else {
		out.Headers = ExpandHeaderMap(base.Headers)
	}
	if p := strings.TrimSpace(e.Provider); p != "" {
		out.Provider = p
	} else if customEndpoint {
		baseProvider := strings.ToLower(strings.TrimSpace(base.Provider))
		if baseProvider == "claude" || baseProvider == "anthropic" {
			out.Provider = "openai_compatible"
		}
	}
	if u := strings.TrimSpace(e.BaseURL); u != "" {
		out.BaseURL = u
	}
	if k := strings.TrimSpace(e.APIKey); k != "" {
		out.APIKey = k
	}
	// Embedding model names are independent from the chat model used by the channel.
	out.Model = strings.TrimSpace(e.Model)
	out.ImageInput = ""
	out.Reasoning = OpenAIReasoningConfig{}
	return out
}

// EmbeddingBaseOpenAI resolves the base model channel config reused for
// knowledge embeddings. When knowledge.embedding.channel_id is explicitly set
// it must match a channel in ai.channels and never silently falls back to
// another channel; when empty it follows the default AI channel (or legacy
// main openai config).
func (c *Config) EmbeddingBaseOpenAI() (OpenAIConfig, string, bool) {
	if c == nil {
		return OpenAIConfig{}, "", false
	}
	if raw := strings.TrimSpace(c.Knowledge.Embedding.ChannelID); raw != "" {
		oa, id, ok := c.AI.ResolveChannel(raw)
		return oa, id, ok
	}
	oa, id, _ := c.ResolveAIChannel("")
	return oa, id, true
}

// EmbeddingOpenAIConfig returns the effective embedding endpoint config after
// merging the selected channel with explicit embedding overrides.
func (c *Config) EmbeddingOpenAIConfig() (OpenAIConfig, bool) {
	base, _, ok := c.EmbeddingBaseOpenAI()
	if !ok {
		return OpenAIConfig{}, false
	}
	return c.Knowledge.Embedding.OpenAICfgEffective(base), true
}

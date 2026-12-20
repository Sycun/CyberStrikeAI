package config

import "strings"

// VisionConfig holds the standalone vision model and analyze_image tool parameters; registers the MCP tool analyze_image when enabled and a valid model is set.
type VisionConfig struct {
	Enabled                  bool   `yaml:"enabled" json:"enabled"`
	ChannelID                string `yaml:"channel_id,omitempty" json:"channel_id,omitempty"`
	APIKey                   string `yaml:"api_key,omitempty" json:"api_key,omitempty"`
	BaseURL                  string `yaml:"base_url,omitempty" json:"base_url,omitempty"`
	Model                    string `yaml:"model,omitempty" json:"model,omitempty"`
	Provider                 string `yaml:"provider,omitempty" json:"provider,omitempty"`
	TimeoutSeconds           int    `yaml:"timeout_seconds,omitempty" json:"timeout_seconds,omitempty"`
	MaxImageBytes            int64  `yaml:"max_image_bytes,omitempty" json:"max_image_bytes,omitempty"`
	MaxDimension             int    `yaml:"max_dimension,omitempty" json:"max_dimension,omitempty"`
	JPEGQuality              int    `yaml:"jpeg_quality,omitempty" json:"jpeg_quality,omitempty"`
	MaxPayloadBytes          int64  `yaml:"max_payload_bytes,omitempty" json:"max_payload_bytes,omitempty"`
	SkipPreprocessBelowBytes int64  `yaml:"skip_preprocess_below_bytes,omitempty" json:"skip_preprocess_below_bytes,omitempty"` // 0=always compress; default 2MB, pass original image through when the long edge is already <=max_dimension
	Detail                   string `yaml:"detail,omitempty" json:"detail,omitempty"`                                           // low | high | auto
}

func (v VisionConfig) TimeoutSecondsEffective() int {
	if v.TimeoutSeconds <= 0 {
		return 60
	}
	return v.TimeoutSeconds
}

func (v VisionConfig) MaxImageBytesEffective() int64 {
	if v.MaxImageBytes <= 0 {
		return 5 * 1024 * 1024
	}
	return v.MaxImageBytes
}

func (v VisionConfig) MaxDimensionEffective() int {
	if v.MaxDimension <= 0 {
		return 2048
	}
	return v.MaxDimension
}

func (v VisionConfig) JPEGQualityEffective() int {
	if v.JPEGQuality <= 0 || v.JPEGQuality > 100 {
		return 82
	}
	return v.JPEGQuality
}

func (v VisionConfig) MaxPayloadBytesEffective() int64 {
	if v.MaxPayloadBytes <= 0 {
		return 512 * 1024
	}
	return v.MaxPayloadBytes
}

// SkipPreprocessBelowBytesEffective: pass the original image through when below this byte size, the long edge is <=max_dimension, and it is <=max_payload; 0 means always compress.
func (v VisionConfig) SkipPreprocessBelowBytesEffective() int64 {
	if v.SkipPreprocessBelowBytes < 0 {
		return 0
	}
	return v.SkipPreprocessBelowBytes
}

func (v VisionConfig) DetailEffective() string {
	d := strings.ToLower(strings.TrimSpace(v.Detail))
	switch d {
	case "high", "low", "auto":
		return d
	default:
		return "low"
	}
}

// OpenAICfgEffective merges the selected channel (or default openai) config with vision overrides for use by the VL ChatModel.
// When vision.api_key / base_url / provider / model are empty or omitted, the corresponding base fields are used;
// explicitly overriding provider / base_url / api_key is treated as an independent endpoint identity and does not inherit the base channel custom Headers or context budget.
func (v VisionConfig) OpenAICfgEffective(base OpenAIConfig) OpenAIConfig {
	out := base
	customIdentity := strings.TrimSpace(v.Provider) != "" || strings.TrimSpace(v.BaseURL) != "" || strings.TrimSpace(v.APIKey) != ""
	if customIdentity {
		out.Headers = nil
		out.ContextWindow = 0
		out.MaxTotalTokens = 0
		out.MaxCompletionTokens = 0
		out.ContextProfile = ""
	} else {
		out.Headers = ExpandHeaderMap(base.Headers)
	}
	if k := strings.TrimSpace(v.APIKey); k != "" {
		out.APIKey = k
	}
	if u := strings.TrimSpace(v.BaseURL); u != "" {
		out.BaseURL = u
	}
	if m := strings.TrimSpace(v.Model); m != "" {
		if m != strings.TrimSpace(base.Model) {
			out.ContextWindow = 0
		}
		out.Model = m
	}
	if p := strings.TrimSpace(v.Provider); p != "" {
		out.Provider = p
	}
	out.ImageInput = "enabled"
	out.Reasoning = OpenAIReasoningConfig{Mode: "off"}
	return out
}

// Ready reports whether the standalone VisionConfig is itself enabled with an explicitly configured model name (no channel inheritance; use Config.VisionReady for cross-channel checks).
func (v VisionConfig) Ready() bool {
	return v.Enabled && strings.TrimSpace(v.Model) != ""
}

// VisionBaseOpenAI resolves the base model channel config reused for vision analysis.
// When vision.channel_id is explicitly set it must match a channel in ai.channels; it does not silently fall back to another channel;
// when vision.channel_id is empty it follows the default AI channel (or legacy main openai config).
func (c *Config) VisionBaseOpenAI() (OpenAIConfig, string, bool) {
	if c == nil {
		return OpenAIConfig{}, "", false
	}
	if raw := strings.TrimSpace(c.Vision.ChannelID); raw != "" {
		oa, id, ok := c.AI.ResolveChannel(raw)
		return oa, id, ok
	}
	oa, id, _ := c.ResolveAIChannel("")
	return oa, id, true
}

// VisionOpenAIConfig returns the effective vision model config after merging the channel and overrides.
func (c *Config) VisionOpenAIConfig() (OpenAIConfig, bool) {
	base, _, ok := c.VisionBaseOpenAI()
	if !ok {
		return OpenAIConfig{}, false
	}
	return c.Vision.OpenAICfgEffective(base), true
}

// VisionReady reports whether vision analysis is enabled and a valid model name can be resolved (from vision.model or the reused channel).
func (c *Config) VisionReady() bool {
	if c == nil || !c.Vision.Enabled {
		return false
	}
	oa, ok := c.VisionOpenAIConfig()
	return ok && strings.TrimSpace(oa.Model) != ""
}

package handler

import (
	"fmt"
	"maps"
	"strings"

	"cyberstrike-ai/internal/config"
)

// AIChannelUpdate creates, edits, or deletes one channel without replacing other channels.
// An empty ID selects the legacy openai configuration when there are no channels.
type AIChannelUpdate struct {
	ChannelID           string  `json:"channel_id"`
	Create              bool    `json:"create,omitempty"`
	Delete              bool    `json:"delete,omitempty"`
	MakeDefault         bool    `json:"make_default,omitempty"`
	Name                *string `json:"name,omitempty"`
	Provider            *string `json:"provider,omitempty"`
	BaseURL             *string `json:"base_url,omitempty"`
	APIKey              *string `json:"api_key,omitempty"`
	Model               *string `json:"model,omitempty"`
	ImageInput          *string `json:"image_input,omitempty"`
	ContextProfile      *string `json:"context_profile,omitempty"`
	ContextWindow       *int    `json:"context_window,omitempty"`
	MaxTotalTokens      *int    `json:"max_total_tokens,omitempty"`
	MaxCompletionTokens *int    `json:"max_completion_tokens,omitempty"`
	// Omitted leaves the current headers alone, an explicit {} clears them.
	Headers *map[string]string `json:"headers,omitempty"`
}

func (u AIChannelUpdate) merge(cfg *config.Config) (*config.AIConfig, error) {
	ai := cfg.AI
	ai.Channels = maps.Clone(ai.Channels)
	id := strings.TrimSpace(u.ChannelID)
	if u.Delete {
		if u != (AIChannelUpdate{ChannelID: u.ChannelID, Delete: true}) {
			return nil, fmt.Errorf("删除通道不能与新建、编辑或设为默认同时提交")
		}
		if _, ok := ai.Channels[id]; id == "" || !ok {
			return nil, fmt.Errorf("通道已不存在，请刷新配置后重试")
		}
		if len(ai.Channels) == 1 {
			return nil, fmt.Errorf("至少需要保留一个模型通道")
		}
		if config.NormalizeAIChannelID(id) == config.NormalizeAIChannelID(ai.DefaultChannel) {
			return nil, fmt.Errorf("请先将其他通道设为默认，再删除此通道")
		}
		for _, fallback := range cfg.MultiAgent.Runtime.ModelFailoverChannels {
			fb := strings.TrimSpace(fallback)
			if fb == "" {
				continue
			}
			if _, resolvedID, ok := ai.ResolveChannel(fb); (ok && resolvedID == id) || strings.EqualFold(fb, id) {
				return nil, fmt.Errorf("此通道已用于模型故障切换，请先将它从 model_failover_channels 中移除")
			}
		}
		if strings.TrimSpace(cfg.Vision.ChannelID) != "" && config.NormalizeAIChannelID(cfg.Vision.ChannelID) == config.NormalizeAIChannelID(id) {
			return nil, fmt.Errorf("此通道已用于视觉分析，请先在视觉分析中切换其他通道")
		}
		delete(ai.Channels, id)
		return &ai, nil
	}
	if u.Create {
		if id == "" || id != config.NormalizeAIChannelID(id) {
			return nil, fmt.Errorf("通道 ID 仅支持小写字母、数字和分隔用的单个连字符")
		}
		if u.Model == nil || strings.TrimSpace(*u.Model) == "" {
			return nil, fmt.Errorf("请填写模型名称")
		}
		// Keep the legacy main model addressable when adding its first sibling.
		ai.EnsureDefaultFromOpenAI(cfg.OpenAI)
		for existing := range ai.Channels {
			if config.NormalizeAIChannelID(existing) == id {
				return nil, fmt.Errorf("通道 ID %s 已存在", id)
			}
		}
	} else if id == "" && len(ai.Channels) == 0 {
		ai.EnsureDefaultFromOpenAI(cfg.OpenAI)
		id = ai.DefaultChannel
	}
	ch, ok := ai.Channels[id]
	if !u.Create && (!ok || id == "") {
		return nil, fmt.Errorf("通道已不存在，请刷新配置后重试")
	}
	stored := ch
	if u.ImageInput != nil {
		switch strings.TrimSpace(*u.ImageInput) {
		case "", "auto":
			ch.ImageInput = ""
		case "enabled", "disabled":
			ch.ImageInput = strings.TrimSpace(*u.ImageInput)
		default:
			return nil, fmt.Errorf("图片输入模式无效")
		}
	} else if (u.Model != nil && strings.TrimSpace(*u.Model) != ch.Model) ||
		(u.BaseURL != nil && strings.TrimSpace(*u.BaseURL) != ch.BaseURL) ||
		(u.Provider != nil && strings.TrimSpace(*u.Provider) != ch.Provider) {
		ch.ImageInput = ""
	}

	for _, field := range []struct{ target, value *string }{
		{&ch.Name, u.Name},
		{&ch.Provider, u.Provider},
		{&ch.BaseURL, u.BaseURL},
		{&ch.APIKey, u.APIKey},
		{&ch.Model, u.Model},
		{&ch.ContextProfile, u.ContextProfile},
	} {
		if field.value != nil {
			*field.target = strings.TrimSpace(*field.value)
		}
	}
	// Compare the resolved API key, including when migrating the legacy
	// openai section which has no ai.channels entry in the secret snapshot.
	if ch.APIKey == maskedSecret {
		if stored.APIKey == "" || stored.APIKey == maskedSecret {
			return nil, fmt.Errorf("通道没有已保存凭据，请填写 API Key")
		}
		ch.APIKey = stored.APIKey
	}
	sameIdentity := sameChannelHeaderIdentity(ch.Provider, ch.BaseURL, ch.APIKey, stored.Provider, stored.BaseURL, stored.APIKey)
	if u.Headers == nil {
		if !sameIdentity && len(stored.Headers) > 0 {
			return nil, fmt.Errorf("模型身份或地址已改变，请重新填写或清空请求头")
		}
	} else {
		if err := validateChannelHeaders(*u.Headers); err != nil {
			return nil, err
		}
		ch.Headers = maps.Clone(*u.Headers)
		for name, value := range ch.Headers {
			if value != maskedSecret {
				continue
			}
			if !sameIdentity {
				return nil, fmt.Errorf("模型身份或地址已改变，请重新填写或清空请求头")
			}
			restored, err := storedHeaderValue(stored.Headers, name)
			if err != nil {
				return nil, err
			}
			ch.Headers[name] = restored
		}
	}
	for _, field := range []struct {
		name          string
		target, value *int
	}{
		{"context_window", &ch.ContextWindow, u.ContextWindow},
		{"max_total_tokens", &ch.MaxTotalTokens, u.MaxTotalTokens},
		{"max_completion_tokens", &ch.MaxCompletionTokens, u.MaxCompletionTokens},
	} {
		if field.value != nil {
			if *field.value < 0 {
				return nil, fmt.Errorf("%s 不能为负数", field.name)
			}
			*field.target = *field.value
		}
	}
	if u.MakeDefault {
		ai.DefaultChannel = id
	}
	ai.Channels[id] = ch
	return &ai, nil
}

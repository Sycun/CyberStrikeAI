package config

import "testing"

func TestOpenCodeEndpointDetection(t *testing.T) {
	cases := []struct {
		name   string
		cfg    OpenAIConfig
		want   bool
		wantGo bool
	}{
		{"go host", OpenAIConfig{BaseURL: "https://opencode.ai/inference/go/openai/v1"}, true, true},
		{"payg host", OpenAIConfig{BaseURL: "https://opencode.ai/inference/openai/v1"}, true, false},
		{"legacy v1 host", OpenAIConfig{BaseURL: "https://opencode.ai/inference/v1"}, true, false},
		{"provider opencode-go", OpenAIConfig{Provider: "opencode-go", BaseURL: "http://127.0.0.1:8080/v1"}, true, true},
		{"provider alias", OpenAIConfig{Provider: "OpenCode_Go"}, true, true},
		{"provider opencode", OpenAIConfig{Provider: "opencode"}, true, false},
		{"other host", OpenAIConfig{BaseURL: "https://api.openai.com/v1"}, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cfg.IsOpenCodeEndpoint(); got != tc.want {
				t.Fatalf("IsOpenCodeEndpoint = %v, want %v", got, tc.want)
			}
			if got := tc.cfg.IsOpenCodeGoEndpoint(); got != tc.wantGo {
				t.Fatalf("IsOpenCodeGoEndpoint = %v, want %v", got, tc.wantGo)
			}
		})
	}
}

func TestOpenCodeBaseURLNormalization(t *testing.T) {
	cases := []struct {
		name     string
		provider string
		baseURL  string
		want     string
	}{
		{"go provider default", "opencode-go", "", OpenCodeGoOpenAIBaseURL},
		{"opencode provider default", "opencode", "", OpenCodeOpenAIBaseURL},
		{"go root", "openai_compatible", "https://opencode.ai/inference/go", "https://opencode.ai/inference/go/openai/v1"},
		{"go root trailing slash", "openai_compatible", "https://opencode.ai/inference/go/", "https://opencode.ai/inference/go/openai/v1"},
		{"go openai root", "openai_compatible", "https://opencode.ai/inference/go/openai", "https://opencode.ai/inference/go/openai/v1"},
		{"go canonical", "openai_compatible", "https://opencode.ai/inference/go/openai/v1", "https://opencode.ai/inference/go/openai/v1"},
		{"go legacy v1 preserved", "openai_compatible", "https://opencode.ai/inference/go/v1", "https://opencode.ai/inference/go/v1"},
		{"payg root", "openai_compatible", "https://opencode.ai/inference", "https://opencode.ai/inference/openai/v1"},
		{"payg canonical", "openai_compatible", "https://opencode.ai/inference/openai/v1", "https://opencode.ai/inference/openai/v1"},
		{"payg legacy v1 preserved", "openai_compatible", "https://opencode.ai/inference/v1", "https://opencode.ai/inference/v1"},
		{"local provider endpoint preserved", "opencode-go", "http://127.0.0.1:9999/v1", "http://127.0.0.1:9999/v1"},
		{"go provider with payg host uses go", "opencode-go", "https://opencode.ai/inference", "https://opencode.ai/inference/go/openai/v1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := OpenAIConfig{Provider: tc.provider, BaseURL: tc.baseURL}
			if got := cfg.OpenAIBaseURL(); got != tc.want {
				t.Fatalf("OpenAIBaseURL = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestOpenCodeAnthropicBaseURLNormalization(t *testing.T) {
	cases := []struct {
		name     string
		provider string
		baseURL  string
		want     string
	}{
		{"go root", "claude", "https://opencode.ai/inference/go", "https://opencode.ai/inference/go/anthropic"},
		{"go canonical strips v1", "claude", "https://opencode.ai/inference/go/anthropic/v1", "https://opencode.ai/inference/go/anthropic"},
		{"payg root", "claude", "https://opencode.ai/inference", "https://opencode.ai/inference/anthropic"},
		{"non-opencode preserved", "claude", "https://api.anthropic.com", "https://api.anthropic.com"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := OpenAIConfig{Provider: tc.provider, BaseURL: tc.baseURL}
			if got := cfg.AnthropicBaseURL(); got != tc.want {
				t.Fatalf("AnthropicBaseURL = %q, want %q", got, tc.want)
			}
		})
	}
}

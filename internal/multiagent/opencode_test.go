package multiagent

import (
	"testing"

	"cyberstrike-ai/internal/config"
)

func TestPiOpenCodeGoModelConfig(t *testing.T) {
	oa := config.OpenAIConfig{
		Provider: "opencode-go",
		BaseURL:  "https://opencode.ai/inference/go",
		APIKey:   "fixture-key",
		Model:    "fixture-model",
	}
	model := piModelConfig(oa, nil, "conv-pi-1")
	if model.BaseURL != "https://opencode.ai/inference/go/openai/v1" {
		t.Fatalf("BaseURL = %q", model.BaseURL)
	}
	if got := model.Headers["x-opencode-session"]; got != "conv-pi-1" {
		t.Fatalf("x-opencode-session = %q", got)
	}

	fallbackFirst := piModelConfig(oa, nil, "")
	fallbackSecond := piModelConfig(oa, nil, "")
	first := fallbackFirst.Headers["x-opencode-session"]
	if first == "" {
		t.Fatal("x-opencode-session missing without conversation")
	}
	if second := fallbackSecond.Headers["x-opencode-session"]; second != first {
		t.Fatalf("fallback session changed: %q -> %q", first, second)
	}
}

func TestPiOpenCodeClaudeModelConfig(t *testing.T) {
	oa := config.OpenAIConfig{
		Provider: "claude",
		BaseURL:  "https://opencode.ai/inference/go",
		APIKey:   "fixture-key",
		Model:    "claude-fixture",
	}
	model := piModelConfig(oa, nil, "conv-pi-claude")
	if model.API != "anthropic-messages" {
		t.Fatalf("API = %q", model.API)
	}
	if model.BaseURL != "https://opencode.ai/inference/go/anthropic" {
		t.Fatalf("BaseURL = %q", model.BaseURL)
	}
	if got := model.Headers["x-opencode-session"]; got != "conv-pi-claude" {
		t.Fatalf("x-opencode-session = %q", got)
	}
}

func TestPiOpenCodeProviderWithLocalEndpoint(t *testing.T) {
	oa := config.OpenAIConfig{
		Provider: "opencode-go",
		BaseURL:  "http://127.0.0.1:9999/v1",
		Model:    "fixture-model",
	}
	model := piModelConfig(oa, nil, "conv-local")
	if model.BaseURL != "http://127.0.0.1:9999/v1" {
		t.Fatalf("BaseURL = %q", model.BaseURL)
	}
	if got := model.Headers["x-opencode-session"]; got != "conv-local" {
		t.Fatalf("x-opencode-session = %q", got)
	}
}

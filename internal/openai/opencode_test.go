package openai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"cyberstrike-ai/internal/config"
)

type captureTransport struct {
	mu       sync.Mutex
	requests []*http.Request
	response string
}

func (t *captureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.mu.Lock()
	t.requests = append(t.requests, req.Clone(req.Context()))
	body := t.response
	t.mu.Unlock()
	if body == "" {
		body = `{"id":"fixture","model":"fixture","choices":[{"message":{"role":"assistant","content":"ok"}}]}`
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

func TestOpenCodeChatCompletionAutoSessionHeaderAndEndpoint(t *testing.T) {
	transport := &captureTransport{}
	cfg := &config.OpenAIConfig{
		Provider: "openai_compatible",
		BaseURL:  "https://opencode.ai/inference/go",
		APIKey:   "fixture-key",
		Model:    "fixture-model",
	}
	client := NewClient(cfg, &http.Client{Transport: transport}, nil)
	ctx := WithSessionID(context.Background(), "conv-opencode-1")
	var out map[string]any
	if err := client.ChatCompletion(ctx, map[string]any{"model": "fixture-model"}, &out); err != nil {
		t.Fatalf("ChatCompletion: %v", err)
	}
	transport.mu.Lock()
	defer transport.mu.Unlock()
	if len(transport.requests) != 1 {
		t.Fatalf("requests = %d", len(transport.requests))
	}
	req := transport.requests[0]
	if req.URL.String() != "https://opencode.ai/inference/go/openai/v1/chat/completions" {
		t.Fatalf("URL = %s", req.URL.String())
	}
	if got := req.Header.Get("x-opencode-session"); got != "conv-opencode-1" {
		t.Fatalf("x-opencode-session = %q", got)
	}
}

func TestOpenCodeProviderHeaderWithoutConversationIsStableAndPresent(t *testing.T) {
	transport := &captureTransport{}
	cfg := &config.OpenAIConfig{Provider: "opencode-go", BaseURL: "http://127.0.0.1:1/v1", APIKey: "fixture-key", Model: "fixture-model"}
	client := NewClient(cfg, &http.Client{Transport: transport}, nil)
	var out map[string]any
	if err := client.ChatCompletion(context.Background(), map[string]any{}, &out); err != nil {
		t.Fatalf("first ChatCompletion: %v", err)
	}
	if err := client.ChatCompletion(context.Background(), map[string]any{}, &out); err != nil {
		t.Fatalf("second ChatCompletion: %v", err)
	}
	transport.mu.Lock()
	defer transport.mu.Unlock()
	if len(transport.requests) != 2 {
		t.Fatalf("requests = %d", len(transport.requests))
	}
	first := transport.requests[0].Header.Get("x-opencode-session")
	if first == "" {
		t.Fatal("x-opencode-session missing")
	}
	if second := transport.requests[1].Header.Get("x-opencode-session"); second != first {
		t.Fatalf("fallback session changed: %q -> %q", first, second)
	}
}

func TestOpenCodeExplicitSessionHeaderIsPreserved(t *testing.T) {
	req, _ := http.NewRequest(http.MethodPost, "http://example.com", nil)
	cfg := &config.OpenAIConfig{
		Provider: "opencode-go",
		Headers:  map[string]string{"X-OpenCode-Session": "configured-session"},
	}
	applyCustomHeaders(req, cfg)
	if got := req.Header.Get("x-opencode-session"); got != "configured-session" {
		t.Fatalf("x-opencode-session = %q, want configured-session", got)
	}
}

func TestOpenCodePlaceholderHeaderUsesFallbackWithoutConversation(t *testing.T) {
	req, _ := http.NewRequest(http.MethodPost, "http://example.com", nil)
	cfg := &config.OpenAIConfig{
		BaseURL: "https://opencode.ai/inference/go/openai/v1",
		Headers: map[string]string{"x-opencode-session": "%session_id%"},
	}
	applyCustomHeaders(req, cfg)
	if got := req.Header.Get("x-opencode-session"); got == "" || got == "%session_id%" {
		t.Fatalf("x-opencode-session = %q", got)
	}
}

func TestOpenCodeClaudeNativeHeaderAndBaseURL(t *testing.T) {
	transport := &captureTransport{response: `{"id":"msg","model":"claude-fixture","content":[{"type":"text","text":"ok"}],"usage":{},"stop_reason":"end_turn"}`}
	cfg := &config.OpenAIConfig{
		Provider: "claude",
		BaseURL:  "https://opencode.ai/inference/go",
		APIKey:   "fixture-key",
		Model:    "claude-fixture",
	}
	client := NewClient(cfg, &http.Client{Transport: transport}, nil)
	var out map[string]any
	ctx := WithSessionID(context.Background(), "conv-claude-1")
	if err := client.ChatCompletion(ctx, map[string]any{"messages": []map[string]string{{"role": "user", "content": "hello"}}}, &out); err != nil {
		t.Fatalf("claude ChatCompletion: %v", err)
	}
	transport.mu.Lock()
	defer transport.mu.Unlock()
	if len(transport.requests) != 1 {
		t.Fatalf("requests = %d", len(transport.requests))
	}
	req := transport.requests[0]
	if req.URL.String() != "https://opencode.ai/inference/go/anthropic/v1/messages" {
		t.Fatalf("URL = %s", req.URL.String())
	}
	if got := req.Header.Get("x-opencode-session"); got != "conv-claude-1" {
		t.Fatalf("x-opencode-session = %q", got)
	}
}

func TestNonOpenCodeDoesNotGainSessionHeader(t *testing.T) {
	req, _ := http.NewRequest(http.MethodPost, "http://example.com", nil)
	applyCustomHeaders(req, &config.OpenAIConfig{BaseURL: "https://api.openai.com/v1"})
	if got := req.Header.Get("x-opencode-session"); got != "" {
		t.Fatalf("unexpected x-opencode-session = %q", got)
	}
}

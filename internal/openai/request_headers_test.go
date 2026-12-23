package openai

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cyberstrike-ai/internal/config"
)

func TestApplyCustomHeadersOverridesBuiltinAndSkipsEmpty(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "http://example.com/v1/chat/completions", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer builtin")
	applyCustomHeaders(req, &config.OpenAIConfig{Headers: map[string]string{
		"Authorization": "Bearer custom",
		"X-Api-Key":     "secret",
		"User-Agent":    "cyberstrike-ai/1.0",
		"X-Empty":       "",
		"  ":            "dropped",
	}})
	if got := req.Header.Get("Authorization"); got != "Bearer custom" {
		t.Fatalf("Authorization = %q, want custom override", got)
	}
	if got := req.Header.Get("X-Api-Key"); got != "secret" {
		t.Fatalf("X-Api-Key = %q", got)
	}
	if got := req.Header.Get("User-Agent"); got != "cyberstrike-ai/1.0" {
		t.Fatalf("User-Agent = %q", got)
	}
	if got := req.Header.Get("X-Empty"); got != "" {
		t.Fatalf("empty header value must be skipped, got %q", got)
	}
}

func TestApplyCustomHeadersNilConfigIsNoop(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "http://example.com/", nil)
	applyCustomHeaders(req, nil)
	if got := req.Header.Get("Authorization"); got != "" {
		t.Fatalf("unexpected Authorization %q", got)
	}
}

func TestNativeClientInjectsHeaders(t *testing.T) {
	var auth, provider string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		provider = r.Header.Get("X-Provider")
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	cfg := &config.OpenAIConfig{BaseURL: srv.URL, APIKey: "fixture-key", Headers: map[string]string{
		"Authorization": "Bearer from-headers",
		"X-Provider":    "opencode",
	}}
	var out interface{}
	err := NewClient(cfg, srv.Client(), nil).ChatCompletion(context.Background(), map[string]string{}, &out)
	if err != nil {
		t.Fatal(err)
	}

	if auth != "Bearer from-headers" {
		t.Fatalf("Authorization = %q", auth)
	}
	if provider != "opencode" {
		t.Fatalf("X-Provider = %q", provider)
	}
}

func TestExpandHeaderMapEnv(t *testing.T) {
	t.Setenv("TEST_CS_HEADER_TOKEN", "tok-123")
	got := config.ExpandHeaderMap(map[string]string{
		"X-Api-Key": "${TEST_CS_HEADER_TOKEN}",
		"X-Default": "${TEST_CS_MISSING_VAR:-fallback}",
	})
	if got["X-Api-Key"] != "tok-123" {
		t.Fatalf("X-Api-Key = %q", got["X-Api-Key"])
	}
	if got["X-Default"] != "fallback" {
		t.Fatalf("X-Default = %q", got["X-Default"])
	}
	if config.ExpandHeaderMap(nil) != nil {
		t.Fatalf("nil headers should stay nil")
	}
}

func TestSessionHeaderPlaceholderRendering(t *testing.T) {
	cfg := &config.OpenAIConfig{Headers: map[string]string{
		"x-opencode-session": "%session_id%",
		"X-Prefixed":         "pfx-%session_id%",
		"X-Fixed":            "static",
	}}

	ctx := WithSessionID(context.Background(), "conv-abc-123")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://example.com/v1/chat/completions", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	applyCustomHeaders(req, cfg)
	if got := req.Header.Get("x-opencode-session"); got != "conv-abc-123" {
		t.Fatalf("session header = %q, want conv-abc-123", got)
	}
	if got := req.Header.Get("X-Prefixed"); got != "pfx-conv-abc-123" {
		t.Fatalf("prefixed header = %q", got)
	}
	if got := req.Header.Get("X-Fixed"); got != "static" {
		t.Fatalf("fixed header = %q", got)
	}
}

func TestSessionHeaderSkippedWithoutSession(t *testing.T) {
	cfg := &config.OpenAIConfig{Headers: map[string]string{
		"x-opencode-session": "%session_id%",
		"X-Fixed":            "static",
	}}
	req, _ := http.NewRequest(http.MethodPost, "http://example.com/v1/chat/completions", nil)
	applyCustomHeaders(req, cfg)
	if got := req.Header.Get("x-opencode-session"); got != "" {
		t.Fatalf("placeholder must be skipped without session, got %q", got)
	}
	if got := req.Header.Get("X-Fixed"); got != "static" {
		t.Fatalf("fixed header must still be sent, got %q", got)
	}
}

func TestSessionIDContextRoundTrip(t *testing.T) {
	if got := SessionIDFromContext(context.Background()); got != "" {
		t.Fatalf("empty context should yield empty id, got %q", got)
	}
	if got := SessionIDFromContext(WithSessionID(context.Background(), "  ")); got != "" {
		t.Fatalf("blank id must be ignored, got %q", got)
	}
	ctx := WithSessionID(context.Background(), " conv-1 ")
	if got := SessionIDFromContext(ctx); got != "conv-1" {
		t.Fatalf("id = %q, want conv-1", got)
	}
}

func TestRenderHeaderValueCases(t *testing.T) {
	cases := []struct {
		value string
		sid   string
		want  string
		ok    bool
	}{
		{"static", "s1", "static", true},
		{"%session_id%", "s1", "s1", true},
		{"a-%session_id%-b", "s1", "a-s1-b", true},
		{"%session_id%", "", "", false},
	}
	for _, c := range cases {
		got, ok := renderHeaderValue(c.value, c.sid)
		if ok != c.ok || got != c.want {
			t.Fatalf("renderHeaderValue(%q,%q) = (%q,%v), want (%q,%v)", c.value, c.sid, got, ok, c.want, c.ok)
		}
	}
}

func TestOpenCodeGoHeaderScopeAndStability(t *testing.T) {
	const key = "x-opencode-session"
	const id = "private-conversation"
	known := []string{
		"https://opencode.ai/inference/go",
		"https://opencode.ai/inference/go/openai/v1/",
		"https://OPENCODE.AI:443/inference/go/anthropic/v1/messages",
		"https://opencode.ai/zen/go/v1/chat/completions",
	}
	var first string
	for _, base := range known {
		got := ModelRequestHeaders(base, nil, id)
		if got[key] == "" || got[key] == id || got["User-Agent"] != "CyberStrikeAI" {
			t.Fatalf("missing routing header or local ID exposed for %s", base)
		}
		if first != "" && got[key] != first {
			t.Fatal("routing changed for the same conversation")
		}
		first = got[key]
	}
	base := known[0]
	if first == ModelRequestHeaders(base, nil, "another-conversation")[key] {
		t.Fatal("distinct conversations must not share a routing ID")
	}
	if ModelRequestHeaders(base, nil, "")[key] == ModelRequestHeaders(base, nil, "")[key] {
		t.Fatal("unrelated standalone calls must not share a routing ID")
	}
	for _, other := range []string{
		"https://opencode.ai/zen/v1", "https://opencode.ai/inference/google",
		"https://opencode.ai/inference/go/../other", "https://opencode.ai/zen/gopher",
		"https://opencode.ai.example.test/zen/go/v1", "https://sub.opencode.ai/zen/go",
		"https://opencode.ai:8443/inference/go", "http://opencode.ai/inference/go",
		"https://opencode.ai@other.example.test/inference/go", "https://other.example.test/?next=https://opencode.ai/zen/go",
		"https://name@opencode.ai/inference/go", "://invalid",
	} {
		if got := ModelRequestHeaders(other, nil, id); len(got) != 0 {
			t.Errorf("unexpected automatic headers for %s", other)
		}
	}
}

func TestOpenCodeGoExplicitHeaderPrecedence(t *testing.T) {
	const base = "https://opencode.ai/inference/go/v1"
	headers := map[string]string{
		"X-OpenCode-Session": "custom-%session_id%", "user-agent": "ExampleClient", "X-Correlation": "%session_id%",
	}
	got := ModelRequestHeaders(base, headers, "fixture")
	if len(got) != 3 || got["x-opencode-session"] != "custom-fixture" || got["User-Agent"] != "ExampleClient" || got["X-Correlation"] != "fixture" {
		t.Fatal("custom headers must override builtins exactly once")
	}
	once := ModelRequestHeaders(base, headers, "")
	if once["X-Correlation"] == "" || once["X-Correlation"] == "%session_id%" || once["x-opencode-session"] != "custom-"+once["X-Correlation"] {
		t.Fatal("one-shot template did not resolve consistently")
	}
	if headers["X-OpenCode-Session"] != "custom-%session_id%" || len(headers) != 3 {
		t.Fatal("channel settings mutated")
	}
}

func TestOpenCodeGoNativeRequestHeaders(t *testing.T) {
	ctx := WithSessionID(context.Background(), "chat-a")
	const base = "https://opencode.ai/inference/go"
	expected := ModelRequestHeaders(base, nil, "chat-a")["x-opencode-session"]
	for _, provider := range []string{"openai", "claude"} {
		cfg := &config.OpenAIConfig{Provider: provider, BaseURL: base + "/" + provider + "/v1", APIKey: "fixture"}
		requests := 0
		client := NewClient(cfg, &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			requests++
			if req.Header.Get("User-Agent") != "CyberStrikeAI" || req.Header.Get("x-opencode-session") != expected {
				t.Error("native request omitted OpenCode Go headers")
			}
			body := `{"id":"fixture","content":[{"type":"text","text":"ok"}],"choices":[{"message":{"content":"ok"}}],"data":[{"id":"fixture"}]}`
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
		})}, nil)
		if err := client.ChatCompletion(ctx, map[string]any{"model": "fixture", "messages": []map[string]string{{"role": "user", "content": "hello"}}}, nil); err != nil {
			t.Fatal(err)
		}
		want := 1
		if provider == "openai" {
			want++
			if _, err := client.ListModels(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if requests != want || len(cfg.Headers) != 0 {
			t.Fatal("unexpected request count or mutation of the channel")
		}
	}
}

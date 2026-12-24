package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cyberstrike-ai/internal/config"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/zap"
)

func TestExternalMCPStreamableHTTP_InsecureSkipVerifyForSelfSignedTLS(t *testing.T) {
	const expectedAuth = "Bearer lf_static_mcp_key"

	upstream := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "lunafox-mcp-mock", Version: "1.0.0"}, nil)
	upstream.AddTool(&sdkmcp.Tool{
		Name:        "list_targets",
		Description: "List LunaFox targets",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
	}, func(_ context.Context, _ *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
		return &sdkmcp.CallToolResult{
			Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: `{"results":[{"name":"targets/1","displayName":"example.test"}]}`}},
		}, nil
	})
	mcpHandler := sdkmcp.NewStreamableHTTPHandler(func(_ *http.Request) *sdkmcp.Server {
		return upstream
	}, &sdkmcp.StreamableHTTPOptions{Stateless: true})

	tlsServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != expectedAuth {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mcpHandler.ServeHTTP(w, r)
	}))
	defer tlsServer.Close()

	ctx := context.Background()

	// 1. Default strict TLS verification must reject self-signed certificate.
	strictClient := newLazySDKClient(config.ExternalMCPServerConfig{
		Type:    "http",
		URL:     tlsServer.URL + "/mcp",
		Headers: map[string]string{"Authorization": expectedAuth},
	}, zap.NewNop())
	if err := strictClient.Initialize(ctx); err == nil {
		_ = strictClient.Close()
		t.Fatal("expected strict TLS client to reject self-signed certificate")
	}

	// 2. Opt-in insecure_skip_verify=true connects, lists tools, and calls tool over HTTPS.
	skipVerifyClient := newLazySDKClient(config.ExternalMCPServerConfig{
		Type:               "http",
		URL:                tlsServer.URL + "/mcp",
		Headers:            map[string]string{"Authorization": expectedAuth},
		InsecureSkipVerify: true,
	}, zap.NewNop())
	defer skipVerifyClient.Close()

	if err := skipVerifyClient.Initialize(ctx); err != nil {
		t.Fatalf("expected insecure_skip_verify client to connect to self-signed HTTPS MCP: %v", err)
	}
	tools, err := skipVerifyClient.ListTools(ctx)
	if err != nil || len(tools) != 1 || tools[0].Name != "list_targets" {
		t.Fatalf("unexpected tools from self-signed HTTPS MCP: tools=%#v err=%v", tools, err)
	}
	res, err := skipVerifyClient.CallTool(ctx, "list_targets", map[string]interface{}{})
	if err != nil || res == nil || res.IsError || len(res.Content) == 0 || !strings.Contains(res.Content[0].Text, "targets/1") {
		t.Fatalf("unexpected CallTool result: res=%#v err=%v", res, err)
	}
}

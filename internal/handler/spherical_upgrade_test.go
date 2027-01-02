package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"cyberstrike-ai/internal/audit"
	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/conversation"
	"cyberstrike-ai/internal/database"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func TestAIChannelBaseURLChangeRequiresFreshAPIKey(t *testing.T) {
	cfg := &config.Config{
		AI: config.AIConfig{
			DefaultChannel: "primary",
			Channels: map[string]config.AIChannelConfig{
				"primary": {
					Name:     "Primary",
					Provider: "openai",
					BaseURL:  "https://api.openai.com/v1",
					APIKey:   "sk-real-secret-123456",
					Model:    "gpt-test",
				},
			},
		},
	}

	newURL := "https://untrusted-gateway.example.test/v1"
	masked := maskedSecret
	if _, err := (AIChannelUpdate{
		ChannelID: "primary",
		BaseURL:   &newURL,
		APIKey:    &masked,
	}).merge(cfg); err == nil || !strings.Contains(err.Error(), "BaseURL") {
		t.Fatalf("expected BaseURL origin swap with masked APIKey to fail closed, got %v", err)
	}

	freshKey := "sk-fresh-gateway-key"
	merged, err := (AIChannelUpdate{
		ChannelID: "primary",
		BaseURL:   &newURL,
		APIKey:    &freshKey,
	}).merge(cfg)
	if err != nil {
		t.Fatalf("expected update with fresh API key to succeed, got %v", err)
	}
	if merged.Channels["primary"].APIKey != freshKey {
		t.Fatal("fresh API key not applied")
	}
}

func TestCachePolicyPreviewAndSidebarChildConversationIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 1. Cache policy preview endpoint returns platform metadata without leaking session header value.
	ch := &ConfigHandler{}
	r := gin.New()
	r.POST("/api/config/ai/cache-policy-preview", ch.PreviewCachePolicy)

	body := `{"base_url":"https://tokenhub.tencentmaas.com/v1","provider":"openai"}`
	req := httptest.NewRequest(http.MethodPost, "/api/config/ai/cache-policy-preview", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("PreviewCachePolicy status = %d, body = %s", w.Code, w.Body.String())
	}
	var preview map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview["platform"] != "tencent_tokenhub" || preview["session_header_name"] != "X-Session-ID" {
		t.Fatalf("unexpected cache policy preview: %+v", preview)
	}
	if _, leaked := preview["session_header_value"]; leaked {
		t.Fatal("preview response must never serialize session_header_value")
	}

	// 2. Sidebar ConversationLists hides triggered task child conversations while keeping top-level chats visible.
	db, err := database.NewDB(filepath.Join(t.TempDir(), "conv.db"), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	topConv, err := db.CreateConversation("Commander Dispatch Session", audit.ConversationCreateMeta("chat"))
	if err != nil {
		t.Fatal(err)
	}
	childConv, err := db.CreateConversation("Assessment Worker Step s1", audit.ConversationCreateMeta("deep_assessment"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetConversationParentTask(childConv.ID, "deep_assessment", "da-task-1"); err != nil {
		t.Fatal(err)
	}

	lists := database.ConversationLists{DB: db}
	rows, err := lists.ChatRows(conversation.ChatFilter{Scope: database.RBACScopeAll}, "updated_at", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != topConv.ID {
		t.Fatalf("expected only top-level conversation in sidebar list, got %+v", rows)
	}

	linkedChildren, err := db.ListConversationsByParentTask("deep_assessment", "da-task-1", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(linkedChildren) != 1 || linkedChildren[0].ID != childConv.ID {
		t.Fatalf("expected child conversation in ListConversationsByParentTask, got %+v", linkedChildren)
	}
}

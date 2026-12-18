package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"cyberstrike-ai/internal/config"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// Some OpenAI-compatible gateways stream when "stream" is omitted. The probe
// must request a single JSON body instead of failing on "data: " chunks.
func TestConnectionProbeRequestsNonStreamingResponse(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req map[string]any
		_ = json.Unmarshal(raw, &req)
		if stream, ok := req["stream"].(bool); !ok || stream {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"id\":\"chunk\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"delta\":{\"content\":\"Hi\"}}]}\n\ndata: [DONE]\n\n"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"completion","model":"resolved-model","choices":[{"message":{"role":"assistant","content":"Hi"}}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	body := `{"base_url":"` + srv.URL + `/v1","api_key":"fixture","model":"requested-model"}`
	c.Request = httptest.NewRequest(http.MethodPost, "/api/config/test-openai", strings.NewReader(body))
	h := &ConfigHandler{config: &config.Config{}, logger: zap.NewNop()}
	h.TestOpenAI(c)

	var result struct {
		Success bool
		Error   string
		Model   string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Success || result.Model != "resolved-model" {
		t.Fatalf("probe against default-streaming gateway failed: %s", w.Body.String())
	}
}

// The direct (non-Pi) vision probe must also ask for a single JSON body.
func TestVisionImageProbeRequestsNonStreamingResponse(t *testing.T) {
	var gotStream any = "missing"
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req map[string]any
		_ = json.Unmarshal(raw, &req)
		if v, ok := req["stream"]; ok {
			gotStream = v
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"vision-model","choices":[{"message":{"content":"NO_IMAGE"}}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/config/test-vision", nil)
	h := &ConfigHandler{config: &config.Config{}, logger: zap.NewNop()}
	// A missing worker path forces the direct OpenAI-compatible request path.
	runtime := config.AgentRuntimeConfig{WorkerPath: filepath.Join(t.TempDir(), "missing-worker.js")}
	model := config.OpenAIConfig{BaseURL: srv.URL + "/v1", APIKey: "fixture", Model: "vision-model"}
	h.runVisionImageProbe(c, runtime, model, "")

	if gotStream != false {
		t.Fatalf("vision probe stream = %v, want false (response %s)", gotStream, w.Body.String())
	}
}

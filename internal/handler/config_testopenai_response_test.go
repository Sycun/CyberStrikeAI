package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cyberstrike-ai/internal/config"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func TestConnectionProbeProviderErrorInOKResponse(t *testing.T) {
	const reply = `{"id":"completion","model":"resolved-model","choices":[{"message":{"role":"assistant","content":"Hi"}}]`
	for _, tc := range []struct {
		name      string
		body      string
		wantError string
	}{
		{"error without choices", `{"id":"generation","error":{"code":503,"message":"Provider unavailable","metadata":{"raw":"private detail"}}}`, "Provider unavailable"},
		{"error alongside choices", reply + `,"error":{"message":"Generation failed"}}`, "Generation failed"},
		{"error without message", `{"error":{"code":503}}`, "provider returned an error"},
		{"successful completion", reply + `,"error":null}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()

			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			body := `{"base_url":"` + srv.URL + `/v1","api_key":"fixture","model":"example/requested-model"}`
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
			if w.Code != http.StatusOK || result.Success != (tc.wantError == "") {
				t.Fatalf("unexpected probe result: %d %s", w.Code, w.Body.String())
			}
			if tc.wantError == "" {
				if result.Model != "resolved-model" || result.Error != "" {
					t.Fatalf("unexpected success details: %+v", result)
				}
				return
			}
			if !strings.Contains(result.Error, tc.wantError) || !strings.Contains(result.Error, "example/requested-model") || strings.Contains(w.Body.String(), "private detail") {
				t.Errorf("unexpected provider error: %s", w.Body.String())
			}
		})
	}
}

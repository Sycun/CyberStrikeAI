package telemetry

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestOTelExporterGenAISpanMetadataOnly(t *testing.T) {
	var received atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		received.Store(string(raw))
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	exp := NewExporter(srv.URL, "csai-test")
	exp.RecordToolSpan("raw-sensitive-conv-id", "assess-1", "http_request", "completed", 42)
	exp.RecordChatSpan("raw-sensitive-conv-id", "gpt-test", "completed", 120, 500, 150)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && exp.Status()["exported_spans"].(int64) < 2 {
		time.Sleep(20 * time.Millisecond)
	}
	st := exp.Status()
	if st["exported_spans"].(int64) < 2 {
		t.Fatalf("expected 2 exported OTLP spans, got %+v", st)
	}
	body, _ := received.Load().(string)
	if strings.Contains(body, "raw-sensitive-conv-id") {
		t.Fatal("OTLP payload must hash conversation ID rather than leaking raw identifier")
	}
	if !strings.Contains(body, "gen_ai.operation.name") {
		t.Fatalf("expected GenAI semantic attributes in OTLP span, got %s", body)
	}
}

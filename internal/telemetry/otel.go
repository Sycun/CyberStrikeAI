// Package telemetry provides an opt-in, lightweight OpenTelemetry GenAI OTLP/HTTP JSON
// span exporter for model turns and MCP tool executions. Payloads and raw secrets are
// never exported; spans carry timing, token counts, status, and anonymized session digests.
package telemetry

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type SpanEvent struct {
	Operation      string
	ServiceName    string
	Model          string
	ToolName       string
	ConversationID string
	AssessmentID   string
	Status         string
	DurationMS     int64
	InputTokens    int
	OutputTokens   int
	StartedAt      time.Time
}

type Exporter struct {
	mu          sync.RWMutex
	endpoint    string
	serviceName string
	client      *http.Client
	queue       chan SpanEvent
	exported    atomic.Int64
	dropped     atomic.Int64
}

var defaultExp atomic.Pointer[Exporter]

func Default() *Exporter     { return defaultExp.Load() }
func SetDefault(e *Exporter) { defaultExp.Store(e) }

func NewExporter(endpoint, serviceName string) *Exporter {
	e := &Exporter{
		client: &http.Client{Timeout: 5 * time.Second},
		queue:  make(chan SpanEvent, 512),
	}
	e.Configure(endpoint, serviceName)
	go e.worker()
	return e
}

func (e *Exporter) Configure(endpoint, serviceName string) {
	if e == nil {
		return
	}
	ep := strings.TrimSpace(endpoint)
	svc := strings.TrimSpace(serviceName)
	if svc == "" {
		svc = "cyberstrike-ai"
	}
	e.mu.Lock()
	e.endpoint = ep
	e.serviceName = svc
	e.mu.Unlock()
}

func (e *Exporter) Status() map[string]any {
	if e == nil {
		return map[string]any{"enabled": false}
	}
	e.mu.RLock()
	ep := e.endpoint
	svc := e.serviceName
	e.mu.RUnlock()
	return map[string]any{
		"enabled":        ep != "",
		"service_name":   svc,
		"exported_spans": e.exported.Load(),
		"dropped_spans":  e.dropped.Load(),
	}
}

func (e *Exporter) RecordToolSpan(conversationID, assessmentID, toolName, status string, durationMS int64) {
	if e == nil {
		return
	}
	e.enqueue(SpanEvent{
		Operation:      "execute_tool",
		ToolName:       toolName,
		ConversationID: conversationID,
		AssessmentID:   assessmentID,
		Status:         status,
		DurationMS:     durationMS,
		StartedAt:      time.Now().UTC().Add(-time.Duration(max(durationMS, 0)) * time.Millisecond),
	})
}

func (e *Exporter) RecordChatSpan(conversationID, model, status string, durationMS int64, inTok, outTok int) {
	if e == nil {
		return
	}
	e.enqueue(SpanEvent{
		Operation:      "chat",
		Model:          model,
		ConversationID: conversationID,
		Status:         status,
		DurationMS:     durationMS,
		InputTokens:    inTok,
		OutputTokens:   outTok,
		StartedAt:      time.Now().UTC().Add(-time.Duration(max(durationMS, 0)) * time.Millisecond),
	})
}

func (e *Exporter) enqueue(ev SpanEvent) {
	e.mu.RLock()
	ep := e.endpoint
	svc := e.serviceName
	e.mu.RUnlock()
	if ep == "" {
		return
	}
	ev.ServiceName = svc
	select {
	case e.queue <- ev:
	default:
		e.dropped.Add(1)
	}
}

func (e *Exporter) worker() {
	for ev := range e.queue {
		e.mu.RLock()
		ep := e.endpoint
		e.mu.RUnlock()
		if ep == "" {
			continue
		}
		e.sendOTLPJSON(ep, ev)
	}
}

func randHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func sessionDigest(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("csai-otel:" + raw))
	return hex.EncodeToString(sum[:12])
}

func (e *Exporter) sendOTLPJSON(endpoint string, ev SpanEvent) {
	endAt := ev.StartedAt.Add(time.Duration(max(ev.DurationMS, 1)) * time.Millisecond)
	attrs := []map[string]any{
		{"key": "gen_ai.system", "value": map[string]any{"stringValue": "cyberstrike-ai"}},
		{"key": "gen_ai.operation.name", "value": map[string]any{"stringValue": ev.Operation}},
	}
	if ev.Model != "" {
		attrs = append(attrs, map[string]any{"key": "gen_ai.request.model", "value": map[string]any{"stringValue": ev.Model}})
	}
	if ev.ToolName != "" {
		attrs = append(attrs, map[string]any{"key": "gen_ai.tool.name", "value": map[string]any{"stringValue": ev.ToolName}})
	}
	if ev.ConversationID != "" {
		attrs = append(attrs, map[string]any{"key": "gen_ai.conversation.id", "value": map[string]any{"stringValue": sessionDigest(ev.ConversationID)}})
	}
	if ev.AssessmentID != "" {
		attrs = append(attrs, map[string]any{"key": "csai.assessment.id", "value": map[string]any{"stringValue": ev.AssessmentID}})
	}
	if ev.InputTokens > 0 {
		attrs = append(attrs, map[string]any{"key": "gen_ai.usage.input_tokens", "value": map[string]any{"intValue": ev.InputTokens}})
	}
	if ev.OutputTokens > 0 {
		attrs = append(attrs, map[string]any{"key": "gen_ai.usage.output_tokens", "value": map[string]any{"intValue": ev.OutputTokens}})
	}
	statusCode := 1 // STATUS_CODE_OK
	if strings.EqualFold(ev.Status, "failed") || strings.EqualFold(ev.Status, "error") {
		statusCode = 2 // STATUS_CODE_ERROR
	}
	spanName := ev.Operation
	if ev.ToolName != "" {
		spanName = ev.Operation + " " + ev.ToolName
	} else if ev.Model != "" {
		spanName = ev.Operation + " " + ev.Model
	}
	payload := map[string]any{
		"resourceSpans": []map[string]any{
			{
				"resource": map[string]any{
					"attributes": []map[string]any{
						{"key": "service.name", "value": map[string]any{"stringValue": ev.ServiceName}},
					},
				},
				"scopeSpans": []map[string]any{
					{
						"scope": map[string]any{"name": "cyberstrike-ai.genai"},
						"spans": []map[string]any{
							{
								"traceId":           randHex(16),
								"spanId":            randHex(8),
								"name":              spanName,
								"kind":              3,
								"startTimeUnixNano": ev.StartedAt.UnixNano(),
								"endTimeUnixNano":   endAt.UnixNano(),
								"attributes":        attrs,
								"status":            map[string]any{"code": statusCode},
							},
						},
					},
				},
			},
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	target := strings.TrimRight(endpoint, "/")
	if !strings.HasSuffix(target, "/v1/traces") {
		target += "/v1/traces"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(raw))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		e.dropped.Add(1)
		return
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		e.exported.Add(1)
	} else {
		e.dropped.Add(1)
	}
}

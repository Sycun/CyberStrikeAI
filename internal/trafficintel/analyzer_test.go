package trafficintel

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"testing"

	"cyberstrike-ai/internal/evidence"
	_ "github.com/mattn/go-sqlite3"
)

func newTestTrafficIntel(t *testing.T) *Engine {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`
		CREATE TABLE traffic_passive_leads (
			id TEXT PRIMARY KEY, dedup_key TEXT NOT NULL UNIQUE, owner_user_id TEXT,
			project_id TEXT, conversation_id TEXT, assessment_id TEXT, kind TEXT,
			severity_hint TEXT, host TEXT, endpoint TEXT, summary TEXT,
			detail_json TEXT DEFAULT '{}', evidence_ids_json TEXT DEFAULT '[]',
			consumed_by_planner INTEGER DEFAULT 0, created_at DATETIME, updated_at DATETIME
		);
	`)
	if err != nil {
		t.Fatal(err)
	}
	return New(db, func() bool { return true }, func() int { return 3 })
}

func TestTrafficIntelPassiveSignalsAndLoginGuard(t *testing.T) {
	eng := newTestTrafficIntel(t)

	// 1. LoginGuard trips after 3 consecutive 401s on /api/login.
	for i := 0; i < 3; i++ {
		eng.ObserveExchange(evidence.Record{
			ID:       fmt.Sprintf("ev-login-%d", i),
			Identity: evidence.Identity{ProjectID: "p1", ConversationID: "c1"},
			Kind:     "http",
			Method:   http.MethodPost,
			URL:      "https://portal.example.test/api/login",
			Status:   http.StatusUnauthorized,
		}, evidence.Payload{})
	}
	if err := eng.CheckLoginGuard("p1", "https://portal.example.test/api/login", http.MethodPost); err == nil {
		t.Fatal("expected LoginGuard circuit breaker to block 4th POST /api/login")
	}

	// 2. BOLA object ID flow, AI surface, and 12-path soft-404 sweep detection.
	eng.ObserveExchange(evidence.Record{
		ID:       "ev-bola",
		Identity: evidence.Identity{ProjectID: "p1", ConversationID: "c1"},
		Kind:     "http",
		Method:   http.MethodGet,
		URL:      "https://portal.example.test/v1/chat/completions",
		Status:   http.StatusOK,
	}, evidence.Payload{
		ResponseHeaders: http.Header{"Content-Type": []string{"application/json"}},
		Response:        []byte(`{"account_id":"acct_987654","reply":"hello"}`),
	})

	for i := 0; i < 12; i++ {
		eng.ObserveExchange(evidence.Record{
			ID:       fmt.Sprintf("ev-s404-%d", i),
			Identity: evidence.Identity{ProjectID: "p1", ConversationID: "c1"},
			Kind:     "http",
			Method:   http.MethodGet,
			URL:      fmt.Sprintf("https://portal.example.test/missing-%d", i),
			Status:   http.StatusOK,
		}, evidence.Payload{
			Response: []byte(`<html><body>SPA Fallback Shell</body></html>`),
		})
	}

	leads, err := eng.ListLeads(context.Background(), "p1", "", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	for _, l := range leads {
		kinds[l.Kind] = true
	}
	for _, want := range []string{"ai_surface", "bola_object_flow", "soft404_sweep"} {
		if !kinds[want] {
			t.Fatalf("missing expected passive lead kind %q in %+v", want, leads)
		}
	}
}

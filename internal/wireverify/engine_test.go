package wireverify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"cyberstrike-ai/internal/authctx"
	"cyberstrike-ai/internal/sessionvault"
)

func TestRunAuthMatrixDetectsCrossTenantAuthorizationGap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Authorization") {
		case "Bearer token-owner", "Bearer token-other":
			// Simulates missing object-level ownership check (both authenticated users see owner's order).
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"order_id":"ord_1001","items":["enterprise_plan"],"owner":"user_a"}`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"login_required"}`))
		}
	}))
	defer srv.Close()

	vault := sessionvault.New(time.Hour)
	_, err := vault.Put("u1", sessionvault.SyncInput{
		Label:        "user_a",
		Jar:          "normal",
		AllowedHosts: []string{"127.0.0.1"},
		TokenHeaders: map[string]string{"Authorization": "Bearer token-owner"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = vault.Put("u1", sessionvault.SyncInput{
		Label:        "user_b",
		Jar:          "incognito",
		AllowedHosts: []string{"127.0.0.1"},
		TokenHeaders: map[string]string{"Authorization": "Bearer token-other"},
	})
	if err != nil {
		t.Fatal(err)
	}

	eng := NewEngine(nil, nil, vault, nil)
	ctx := authctx.WithPrincipal(context.Background(), authctx.NewPrincipal("u1", "tester", "all", map[string]bool{"agent:execute": true}))

	res, err := eng.RunAuthMatrix(ctx, "", "", RequestTemplate{
		Method: http.MethodGet,
		URL:    srv.URL + "/api/orders/ord_1001",
	}, "user_a", []string{"user_b", "anon"})
	if err != nil {
		t.Fatal(err)
	}
	rows, ok := res["comparisons"].([]map[string]any)
	if !ok || len(rows) != 2 {
		t.Fatalf("expected 2 comparison rows, got %+v", res)
	}
	if rows[0]["identity"] != "user_b" || rows[0]["status"] != http.StatusOK {
		t.Fatalf("unexpected user_b row: %+v", rows[0])
	}
	if rows[1]["identity"] != "anon" || rows[1]["status"] != http.StatusUnauthorized {
		t.Fatalf("unexpected anon row: %+v", rows[1])
	}
}

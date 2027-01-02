package sessionvault

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSessionVaultScopingAndCSRFDoubleSubmitSwap(t *testing.T) {
	v := New(time.Hour)

	meta, err := v.Put("user-1", SyncInput{
		Label:        "tenant_a",
		Jar:          "normal",
		ProjectID:    "proj-1",
		AllowedHosts: []string{"*.app.example.test", "127.0.0.1"},
		Cookies: []CookieEntry{
			{Name: "sid", Value: "secret-cookie-123", Domain: "app.example.test"},
			{Name: "XSRF-TOKEN", Value: "csrf-val%2B99", Domain: "app.example.test"},
		},
		TokenHeaders: map[string]string{
			"Authorization": "Bearer secret-jwt",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if meta.CookieCount != 2 {
		t.Fatalf("expected 2 cookies in metadata, got %d", meta.CookieCount)
	}

	// 1. Authorized HTTPS host gets Cookie, Authorization, AND auto-swapped X-XSRF-Token on POST.
	req, _ := http.NewRequest(http.MethodPost, "https://api.app.example.test/v1/orders", nil)
	if err := v.ApplyToRequest("user-1", "proj-1", "tenant_a", req); err != nil {
		t.Fatalf("ApplyToRequest failed: %v", err)
	}
	if !strings.Contains(req.Header.Get("Cookie"), "sid=secret-cookie-123") {
		t.Fatalf("missing session cookie: %q", req.Header.Get("Cookie"))
	}
	if req.Header.Get("Authorization") != "Bearer secret-jwt" {
		t.Fatalf("missing Authorization header")
	}
	if req.Header.Get("X-XSRF-Token") != "csrf-val+99" {
		t.Fatalf("expected URL-unescaped double-submit X-XSRF-Token 'csrf-val+99', got %q", req.Header.Get("X-XSRF-Token"))
	}

	// 2. Out-of-scope host must be rejected.
	badHostReq, _ := http.NewRequest(http.MethodGet, "https://other.domain.test/api", nil)
	if err := v.ApplyToRequest("user-1", "proj-1", "tenant_a", badHostReq); err == nil {
		t.Fatal("expected rejection for host outside allowed_hosts")
	}

	// 3. Reserved 'anon' identity strips all auth and CSRF headers cleanly.
	if err := v.ApplyToRequest("user-1", "proj-1", "anon", req); err != nil {
		t.Fatal(err)
	}
	if req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" || req.Header.Get("X-XSRF-Token") != "" {
		t.Fatal("anon label must strip all credential and CSRF headers")
	}

	// 4. Delete wipes RAM entry immediately.
	if !v.Delete("user-1", "tenant_a") {
		t.Fatal("expected Delete to return true")
	}
	req2, _ := http.NewRequest(http.MethodGet, "https://api.app.example.test/v1/orders", nil)
	if err := v.ApplyToRequest("user-1", "proj-1", "tenant_a", req2); err == nil {
		t.Fatal("expected error after session wipe")
	}
}

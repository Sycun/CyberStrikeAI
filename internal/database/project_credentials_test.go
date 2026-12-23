package database

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"
)

func TestProjectCredentialsLifecycleAndScopeEnforcement(t *testing.T) {
	db, err := NewDB(filepath.Join(t.TempDir(), "cred.db"), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	proj, err := db.CreateProject(&Project{Name: "VaultTest", Description: "d"})
	if err != nil {
		t.Fatal(err)
	}

	future := time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339)
	created, err := db.CreateProjectCredential(proj.ID, ProjectCredentialInput{
		Label:           "Admin Bearer",
		RoleTag:         "admin",
		AuthKind:        "bearer",
		TargetScope:     "app.example.com, 10.10.0.0/16",
		AllowedPurposes: []string{"http_auth", "idor_compare"},
		Secret:          "SuperSecretToken#9876",
		ExpiresAt:       future,
	})
	if err != nil {
		t.Fatalf("CreateProjectCredential failed: %v", err)
	}
	if created.Status != "active" || strings.Contains(created.SecretHint, "SuperSecret") || !strings.HasSuffix(created.SecretHint, "9876") {
		t.Fatalf("unexpected summary: %+v", created)
	}

	// Purpose restriction enforced.
	if _, err := db.RevealProjectCredential(proj.ID, created.ID, "https://app.example.com/api", "exfil"); err == nil {
		t.Fatal("expected disallowed purpose to be rejected")
	}
	// Target scope enforced.
	if _, err := db.RevealProjectCredential(proj.ID, created.ID, "https://other.evil.com/api", "http_auth"); err == nil {
		t.Fatal("expected out-of-scope target_url to be rejected")
	}
	// Valid target & purpose succeeds (exact subdomain & CIDR both work).
	rev, err := db.RevealProjectCredential(proj.ID, created.ID, "https://api.app.example.com/v1", "http_auth")
	if err != nil || rev.Secret != "SuperSecretToken#9876" {
		t.Fatalf("expected reveal to succeed: err=%v rev=%+v", err, rev)
	}
	if _, err := db.RevealProjectCredential(proj.ID, created.ID, "http://10.10.5.8/admin", "idor_compare"); err != nil {
		t.Fatalf("expected CIDR target match to succeed: %v", err)
	}

	// Revoke blocks future reveal immediately.
	revoked, err := db.RevokeProjectCredential(proj.ID, created.ID, "rotated after test")
	if err != nil || revoked.Status != "revoked" || revoked.RevokedReason != "rotated after test" {
		t.Fatalf("unexpected revoked state: %+v err=%v", revoked, err)
	}
	if _, err := db.RevealProjectCredential(proj.ID, created.ID, "https://app.example.com/api", "http_auth"); err == nil {
		t.Fatal("expected revoked credential to block reveal")
	}

	// Expired credential blocks reveal.
	past := time.Now().UTC().Add(-1 * time.Hour).Format(time.RFC3339)
	expired, err := db.CreateProjectCredential(proj.ID, ProjectCredentialInput{
		Label:     "Expired Key",
		AuthKind:  "api_key",
		Secret:    "old-key-1234",
		ExpiresAt: past,
	})
	if err != nil {
		t.Fatal(err)
	}
	if expired.Status != "expired" {
		t.Fatalf("expected status=expired, got %q", expired.Status)
	}
	if _, err := db.RevealProjectCredential(proj.ID, expired.ID, "", ""); err == nil {
		t.Fatal("expected expired credential to block reveal")
	}

	// Full-width semicolons/commas, target_scopes array, and URLs with query commas work cleanly.
	ssoCred, err := db.CreateProjectCredential(proj.ID, ProjectCredentialInput{
		Label:        "Unified SSO",
		AuthKind:     "cookie",
		TargetScope:  "https://sso.example.test/oauth?scope=openid,profile；mall.example.test，10.20.0.0/16",
		TargetScopes: []string{"https://api.example.test/login; mall.example.test"},
		Secret:       "SessionCookie#123456",
	})
	if err != nil {
		t.Fatalf("CreateProjectCredential multi-scope failed: %v", err)
	}
	wantScopes := []string{
		"https://api.example.test/login",
		"mall.example.test",
		"https://sso.example.test/oauth?scope=openid,profile",
		"10.20.0.0/16",
	}
	if len(ssoCred.TargetScopes) != len(wantScopes) {
		t.Fatalf("unexpected TargetScopes: got=%v want=%v", ssoCred.TargetScopes, wantScopes)
	}
	for i, w := range wantScopes {
		if ssoCred.TargetScopes[i] != w {
			t.Fatalf("TargetScopes[%d]=%q, want %q", i, ssoCred.TargetScopes[i], w)
		}
	}
	for _, okURL := range []string{
		"https://sso.example.test/user",
		"https://shop.mall.example.test/orders",
		"https://api.example.test/v1/me",
		"http://10.20.3.9/internal",
	} {
		if _, err := db.RevealProjectCredential(proj.ID, ssoCred.ID, okURL, ""); err != nil {
			t.Fatalf("expected %s to match multi-scope credential: %v", okURL, err)
		}
	}
}
